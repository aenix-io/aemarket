package gitdb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// The health of the repositories. An object that a power loss tore stays
// unnoticed while nothing reads it: the product serves the head, which is
// whole, while the history under it has a hole that breaks every repack,
// backup and new clone. So Open reads the head and the commits that were
// not pushed (recovery.go acts on what it finds), and once the product
// serves, Run reads the whole history in the background, of the clone and
// of a data repository on the local disk. What it finds is in Health, which
// the products show in their status.

// The repositories a Damage can be in.
const (
	InClone  = "clone"
	InRemote = "data repository"
)

// Damage is an object that does not read.
type Damage struct {
	// Where is InClone or InRemote.
	Where string `json:"where"`
	// Object is its hash; Path the file or directory it is, "" for a commit;
	// Commit the newest commit found to need it.
	Object string `json:"object"`
	Path   string `json:"path,omitempty"`
	Commit string `json:"commit,omitempty"`
	Err    string `json:"error"`

	cause error
}

func (d Damage) Error() string {
	what := "commit " + d.Object
	if d.Path != "" {
		what = d.Path + " (" + d.Object + ") of commit " + d.Commit
	} else if d.Commit != d.Object {
		what = "object " + d.Object
	}
	return what + ": " + d.Err
}

func (d Damage) Unwrap() error { return d.cause }

// Health is what the engine knows about its repositories.
type Health struct {
	// Recovery is set when the clone was damaged and an earlier start went
	// back to a whole state; it stays while the damaged clone is kept.
	Recovery *Recovery `json:"recovery,omitempty"`
	// Damage are objects of the history that do not read, the first
	// maxDamage of DamageCount.
	Damage      []Damage `json:"damage,omitempty"`
	DamageCount int      `json:"damage_count,omitempty"`
	// CheckedAt is when the history was last read to its end; zero before.
	CheckedAt time.Time `json:"checked_at,omitzero"`
}

// Degraded reports that something needs a person.
func (h Health) Degraded() bool { return h.Recovery != nil || h.DamageCount > 0 }

// Problems says in sentences what is wrong; nil when nothing is.
func (h Health) Problems() []string {
	var out []string
	if r := h.Recovery; r != nil {
		out = append(out, r.String())
	}
	if h.DamageCount > 0 {
		d := h.Damage[0]
		out = append(out, fmt.Sprintf("Objects of the history cannot be read: %d in all, the first in the %s: %s. "+
			"The current data is complete, but backups, repacks and new copies of this repository can fail. "+
			"Restore the objects from a backup or from another copy of the repository.", h.DamageCount, d.Where, d.Error()))
	}
	return out
}

// maxDamage bounds the damaged objects that are listed.
const maxDamage = 20

// Health is the state of the repositories as far as it is known.
func (s *DB) Health() Health {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	h := s.health
	h.Damage = append([]Damage(nil), h.Damage...)
	return h
}

// noteDamage adds damage found outside a check of the history.
func (s *DB) noteDamage(ds []Damage) {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	for _, d := range ds {
		known := false
		for _, k := range s.health.Damage {
			known = known || k.Object == d.Object && k.Where == d.Where
		}
		if known {
			continue
		}
		s.health.DamageCount++
		if len(s.health.Damage) < maxDamage {
			s.health.Damage = append(s.health.Damage, d)
		}
	}
}

// CheckHistory reads every object the head of the clone needs, back to the
// first commit, and the same in a data repository on the local disk. The
// result is in Health. It works on storers of its own, so writes and reads
// do not wait for it, and works a quarter of the time, so that it does not
// slow a small server down.
func (s *DB) CheckHistory(ctx context.Context) error {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	started := time.Now()
	var damage []Damage
	dirs := []struct{ where, dir string }{{InClone, s.repo.Dir()}, {InRemote, localRepo(s.remote.URL)}}
	for _, d := range dirs {
		if d.dir == "" {
			continue
		}
		found, err := checkRepo(ctx, d.dir, s.repo.Branch(), d.where)
		if err != nil {
			return err
		}
		damage = append(damage, found...)
	}
	s.healthMu.Lock()
	s.health.CheckedAt = time.Now()
	s.health.DamageCount = len(damage)
	s.health.Damage = damage[:min(len(damage), maxDamage)]
	s.healthMu.Unlock()
	if len(damage) > 0 {
		s.log.Error(s.name+": objects of the history cannot be read; the current data is complete, but repacks, backups and new clones can fail",
			"objects", len(damage), "where", damage[0].Where, "first", damage[0].Error())
	} else {
		s.log.Info(s.name+": the whole history reads", "took", time.Since(started).Round(time.Millisecond))
	}
	return nil
}

// checkRepo reads the history of a repository's branch.
func checkRepo(ctx context.Context, dir string, branch plumbing.ReferenceName, where string) ([]Damage, error) {
	st := &lockedStorer{refStorer: newRefStorerCache(dir, filesystem.Options{KeepDescriptors: true}, 16*cache.MiByte)}
	defer st.closePacks()
	ref, err := st.Reference(branch)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c := newChecker(ctx, st, where)
	c.rest = true
	return c.damage, c.history(ref.Hash())
}

// checker reads objects and collects those that do not read.
type checker struct {
	ctx    context.Context
	st     storer.EncodedObjectStorer
	where  string
	seen   map[plumbing.Hash]bool
	damage []Damage
	// first makes the walk stop at the first damage.
	first bool
	// rest makes the walk sleep three times as long as it works.
	rest    bool
	n       int
	working time.Time
}

func newChecker(ctx context.Context, st storer.EncodedObjectStorer, where string) *checker {
	return &checker{ctx: ctx, st: st, where: where, seen: map[plumbing.Hash]bool{}, working: time.Now()}
}

func (c *checker) done() bool { return c.first && len(c.damage) > 0 }

// turn is called for each object.
func (c *checker) turn() error {
	if c.n++; c.n%256 != 0 {
		return nil
	}
	if err := c.ctx.Err(); err != nil {
		return err
	}
	if c.rest {
		select {
		case <-c.ctx.Done():
			return c.ctx.Err()
		case <-time.After(min(3*time.Since(c.working), time.Second)):
		}
		c.working = time.Now()
	}
	return nil
}

func (c *checker) found(h plumbing.Hash, path string, commit plumbing.Hash, err error) {
	c.damage = append(c.damage, Damage{Where: c.where, Object: h.String(), Path: path, Commit: commit.String(), Err: err.Error(), cause: err})
}

// history reads everything the commit from needs.
func (c *checker) history(from plumbing.Hash) error {
	shallow := map[plumbing.Hash]bool{}
	if s, ok := c.st.(storer.ShallowStorer); ok {
		hs, err := s.Shallow()
		if err != nil {
			return err
		}
		for _, h := range hs {
			shallow[h] = true
		}
	}
	next := []plumbing.Hash{from}
	for len(next) > 0 && !c.done() {
		h := next[0]
		next = next[1:]
		if c.seen[h] {
			continue
		}
		commit, err := c.commit(h)
		if err != nil {
			return err
		}
		if commit != nil && !shallow[h] {
			next = append(next, commit.ParentHashes...)
		}
	}
	return nil
}

// commit reads a commit and its tree; nil when the commit does not read.
// The error is only that of the context.
func (c *checker) commit(h plumbing.Hash) (*object.Commit, error) {
	c.seen[h] = true
	if err := c.turn(); err != nil {
		return nil, err
	}
	o, err := readWhole(c.st, h, plumbing.CommitObject)
	if err != nil {
		c.found(h, "", h, err)
		return nil, nil //nolint:nilnil // the damage is noted
	}
	commit, err := object.DecodeCommit(c.st, o)
	if err != nil {
		c.found(h, "", h, err)
		return nil, nil //nolint:nilnil // the damage is noted
	}
	return commit, c.tree(commit.TreeHash, "", h)
}

func (c *checker) tree(h plumbing.Hash, path string, commit plumbing.Hash) error {
	if c.seen[h] || c.done() {
		return nil
	}
	c.seen[h] = true
	if err := c.turn(); err != nil {
		return err
	}
	name := path
	if name == "" {
		name = "/"
	}
	o, err := readWhole(c.st, h, plumbing.TreeObject)
	if err != nil {
		c.found(h, name, commit, err)
		return nil
	}
	t := &object.Tree{}
	if err := t.Decode(o); err != nil {
		c.found(h, name, commit, err)
		return nil
	}
	for _, e := range t.Entries {
		p := e.Name
		if path != "" {
			p = path + "/" + e.Name
		}
		switch {
		case e.Mode == filemode.Submodule || c.seen[e.Hash]:
		case e.Mode == filemode.Dir:
			if err := c.tree(e.Hash, p, commit); err != nil {
				return err
			}
		default:
			c.seen[e.Hash] = true
			if err := c.turn(); err != nil {
				return err
			}
			if _, err := readWhole(c.st, e.Hash, plumbing.BlobObject); err != nil {
				c.found(e.Hash, p, commit, err)
			}
		}
		if c.done() {
			return nil
		}
	}
	return nil
}

// readWhole reads an object to its end and compares its content with its
// hash: go-git trusts the name of the file.
func readWhole(st storer.EncodedObjectStorer, h plumbing.Hash, t plumbing.ObjectType) (o plumbing.EncodedObject, err error) {
	defer func() {
		// go-git's readers have panicked on a torn pack.
		if p := recover(); p != nil {
			o, err = nil, fmt.Errorf("reading it failed inside go-git: %v", p)
		}
	}()
	o, err = st.EncodedObject(t, h)
	if err != nil {
		return nil, err
	}
	return o, checkContent(o, h)
}

func checkContent(o plumbing.EncodedObject, h plumbing.Hash) error {
	r, err := o.Reader()
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	hash := plumbing.NewHasher(o.Type(), o.Size())
	if _, err := io.Copy(hash, r); err != nil {
		return err
	}
	if got := hash.Sum(); got != h {
		return fmt.Errorf("the content is that of %s", got)
	}
	return nil
}
