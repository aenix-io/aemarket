package store

import (
	"io"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"gopkg.in/yaml.v3"

	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Optimistic concurrency (docs/design/crm.md, "Concurrent edits").
//
// A record's version is the git blob hash of its YAML as the store writes
// it. A client that loaded a record at one version sends it back with its
// edit; the service reads the record at that version from git (every
// version the store wrote is a blob in the clone), sees which fields
// changed since, and merges the edit field by field or refuses it.
//
// Update and UpdateTx make a read-modify-write atomic: they hold the write
// lock from the read to the commit, so no other write lands in between.

// Record kinds that carry a version.
const (
	KindDeal     = "deal"
	KindCompany  = "company"
	KindPerson   = "person"
	KindActivity = "activity"
	KindNote     = "note"
)

// Version is a record's version: the blob hash of the YAML the store writes
// for it. Two records with the same fields have the same version.
func Version(v any) string {
	raw, err := yaml.Marshal(v)
	if err != nil {
		return ""
	}
	return plumbing.ComputeHash(plumbing.BlobObject, raw).String()
}

// Tx is the view a read-modify-write gets: the current data, read only, and
// the record history it needs to merge.
type Tx struct {
	s *Store
	// Data is the current cache. Read it, never change it: build a Change.
	Data *model.Dataset
	// Summary, when build sets it, replaces the commit summary given to
	// UpdateTx: the summary often names the record build reads.
	Summary string
}

// Update runs build on the current data and commits the change it returns,
// with the write lock held from the read to the commit. build must not
// change d; an error from it aborts the write and is returned as is.
func (s *Store) Update(actor, summary string, build func(d *model.Dataset) (Change, error)) error {
	return s.UpdateTx(actor, summary, func(tx *Tx) (Change, error) { return build(tx.Data) })
}

// UpdateTx is Update with access to record versions and history. An error
// from build is the caller's answer and is returned as is; a failed commit
// is logged, as Apply does.
func (s *Store) UpdateTx(actor, summary string, build func(tx *Tx) (Change, error)) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	// Every writer of the cache holds writeMu, so the cache read here stays
	// as it is until applyHeld below. s.mu is not held during build: build
	// may call Data(), and a read lock taken twice can deadlock.
	s.mu.RLock()
	d := s.data
	s.mu.RUnlock()
	tx := &Tx{s: s, Data: &d}
	c, err := build(tx)
	if err != nil {
		return err
	}
	if tx.Summary != "" {
		summary = tx.Summary
	}
	if err := s.applyHeld(actor, summary, c); err != nil {
		s.log.Warn("sales: a write failed", "summary", summary, "actor", actor, "err", err)
		return err
	}
	return nil
}

// RecordPath is where a record of a kind lives in the repository; "" when
// the store does not know it.
func (tx *Tx) RecordPath(kind, id string) string {
	switch kind {
	case KindDeal:
		return dealPath(id)
	case KindCompany:
		return companyPath(id)
	case KindPerson:
		return personPath(id)
	case KindActivity:
		return tx.s.paths[pathKey(activitiesDir, id)]
	case KindNote:
		return tx.s.paths[pathKey(notesDir, id)]
	}
	return ""
}

// At reads the YAML of a record version: the blob of that hash. ok is false
// when the clone has no such blob, e.g. a version from before a hand edit.
func (tx *Tx) At(version string) ([]byte, bool) {
	if len(version) != 40 {
		return nil, false
	}
	h := plumbing.NewHash(version)
	o, err := tx.s.repo.Storer().EncodedObject(plumbing.BlobObject, h)
	if err != nil {
		return nil, false
	}
	rd, err := o.Reader()
	if err != nil {
		return nil, false
	}
	defer rd.Close()
	raw, err := io.ReadAll(rd)
	if err != nil {
		return nil, false
	}
	return raw, true
}

// lastChangeDepth bounds the walk back through a record's history: the
// edit that conflicts is a recent one.
const lastChangeDepth = 200

// RecordChange is one commit that changed a record's file: who made it and the
// version it left. A deletion leaves the version empty.
type RecordChange struct {
	Actor   string
	Version string
}

// History lists the commits that changed a record's file, newest first,
// among the last commits of the branch.
func (tx *Tx) History(kind, id string) []RecordChange {
	p := tx.RecordPath(kind, id)
	if p == "" {
		return nil
	}
	var out []RecordChange
	h := tx.s.repo.Head()
	for i := 0; i < lastChangeDepth && !h.IsZero(); i++ {
		c, err := tx.s.repo.CommitObject(h)
		if err != nil {
			return out
		}
		cur := recordBlobAt(c, p)
		var parent *object.Commit
		if c.NumParents() > 0 {
			if parent, err = c.Parent(0); err != nil {
				parent = nil
			}
		}
		if (parent == nil && !cur.IsZero()) || (parent != nil && recordBlobAt(parent, p) != cur) {
			v := ""
			if !cur.IsZero() {
				v = cur.String()
			}
			out = append(out, RecordChange{Actor: gitstore.ParseTrailers(c.Message).Actor, Version: v})
		}
		if parent == nil {
			return out
		}
		h = parent.Hash
	}
	return out
}

// recordBlobAt is the blob hash of a path in a commit's tree; zero when absent.
func recordBlobAt(c *object.Commit, p string) plumbing.Hash {
	t, err := c.Tree()
	if err != nil {
		return plumbing.ZeroHash
	}
	e, err := t.FindEntry(p)
	if err != nil {
		return plumbing.ZeroHash
	}
	return e.Hash
}
