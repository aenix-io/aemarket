package portal

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	"github.com/aenix-io/aemarket/pkg/portal"
)

// The layout under the directory portal/ of the data repository.
const (
	root       = "portal"
	spacesDir  = root + "/spaces"
	membersDir = root + "/members"
	linksDir   = root + "/links"
	eventsDir  = root + "/events"
	ext        = ".yaml"
)

// repo keeps the module's records in the CRM's data repository. Reads come
// from a copy that is read again when the repository moved.
type repo struct {
	db *gitdb.DB

	mu   sync.Mutex
	head plumbing.Hash
	tree plumbing.Hash
	data portal.Data
}

// load is the records at the head. The caller must not change them. A file
// that does not read is an error, not a missing record: a membership that
// disappears from the list would be closed for its guest.
func (r *repo) load() (portal.Data, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	head := r.db.Head()
	if head == r.head && !head.IsZero() {
		return r.data, nil
	}
	var d portal.Data
	var tree plumbing.Hash
	err := r.db.Reindexed("read the portals", func() error {
		var err error
		d, tree, err = r.read(head)
		return err
	})
	if err != nil {
		return portal.Data{}, fmt.Errorf("the portal records do not read: %w", err)
	}
	r.head, r.tree, r.data = head, tree, d
	return d, nil
}

func (r *repo) read(head plumbing.Hash) (portal.Data, plumbing.Hash, error) {
	d := portal.Data{Links: map[portal.Face]portal.Link{}}
	if head.IsZero() {
		return d, plumbing.ZeroHash, nil
	}
	c, err := r.db.Repo().CommitObject(head)
	if err != nil {
		return d, plumbing.ZeroHash, err
	}
	all, err := c.Tree()
	if err != nil {
		return d, plumbing.ZeroHash, err
	}
	own, err := subtree(r.db, all, root)
	if err != nil || own == nil {
		return d, plumbing.ZeroHash, err
	}
	if own.Hash == r.tree {
		return r.data, r.tree, nil
	}
	for dir, add := range map[string]func(id string, f *object.File) error{
		spacesDir: func(id string, f *object.File) error {
			return decode(f, func(x portal.Space) { x.ID = id; d.Spaces = append(d.Spaces, x) })
		},
		membersDir: func(id string, f *object.File) error {
			return decode(f, func(x portal.Membership) { x.ID = id; d.Members = append(d.Members, x) })
		},
		linksDir: func(id string, f *object.File) error {
			return decode(f, func(x portal.Link) { d.Links[portal.Face(id)] = x })
		},
	} {
		t, err := subtree(r.db, own, strings.TrimPrefix(dir, root+"/"))
		if err != nil {
			return d, plumbing.ZeroHash, err
		}
		if t == nil {
			continue
		}
		err = gitdb.WalkFiles(t, func(f *object.File) error {
			if id, ok := strings.CutSuffix(f.Name, ext); ok {
				return add(id, f)
			}
			return nil
		})
		if err != nil {
			return d, plumbing.ZeroHash, fmt.Errorf("%s: %w", dir, err)
		}
	}
	return d, own.Hash, nil
}

// subtree is a directory of a tree; nil when there is none. Tree.Tree of
// go-git would call a directory it cannot read a missing one.
func subtree(db *gitdb.DB, t *object.Tree, name string) (*object.Tree, error) {
	e, err := t.FindEntry(name)
	if err != nil {
		return nil, nil //nolint:nilerr // looking up one name reads no object: it is not there
	}
	sub, err := object.GetTree(db.Repo().Storer(), e.Hash)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return sub, nil
}

func decode[T any](f *object.File, add func(T)) error {
	rd, err := f.Reader()
	if err != nil {
		return fmt.Errorf("%s: %w", f.Name, err)
	}
	raw, err := io.ReadAll(rd)
	if err = errors.Join(err, rd.Close()); err != nil {
		return fmt.Errorf("%s: %w", f.Name, err)
	}
	var x T
	if err := yamlsafe.Unmarshal(raw, &x); err != nil {
		return fmt.Errorf("%s: %w", f.Name, err)
	}
	add(x)
	return nil
}

// update changes the records in one commit by actor. fn gets a copy; an
// error from it leaves everything as it was. The commit carries a journal
// entry for every changed record and a new mark for every face it touches.
// fn runs under the repository's write lock, so it must not write to the
// CRM or read its access policy.
func (r *repo) update(actor, summary string, now time.Time, fn func(d *portal.Data) error) error {
	return r.db.Locked(func() error {
		old, err := r.load()
		if err != nil {
			return err
		}
		d := old.Clone()
		if err := fn(&d); err != nil {
			return err
		}
		writes, touched, err := changes(old, d, actor, now)
		if err != nil || len(touched) == 0 {
			return err
		}
		// Only what this change brings in is refused. A record that was
		// broken before must not keep the others from being closed.
		before := old.Problems(now)
		if fresh := slices.DeleteFunc(d.Problems(now), func(p string) bool { return slices.Contains(before, p) }); len(fresh) > 0 {
			return fmt.Errorf("the change is refused: %s", strings.Join(fresh, "; "))
		}
		for _, f := range portal.Faces {
			if !touched[f] {
				continue
			}
			l := d.Links[f]
			l.Add(portal.Mark{Revision: l.Current().Revision + 1, ID: newID()})
			w, err := write(linksDir+"/"+string(f)+ext, l)
			if err != nil {
				return err
			}
			writes = append(writes, w)
		}
		return r.db.CommitHeld(actor, "portal: "+summary, writes, nil)
	})
}

func write(name string, v any) (gitstore.FileWrite, error) {
	raw, err := yamlsafe.Marshal(v)
	if err != nil {
		return gitstore.FileWrite{}, fmt.Errorf("%s: %w", name, err)
	}
	return gitstore.FileWrite{Path: name, Data: raw}, nil
}

// changes are the files that differ between two states, with their journal
// entries, and the faces they belong to.
func changes(old, d portal.Data, actor string, now time.Time) ([]gitstore.FileWrite, map[portal.Face]bool, error) {
	var out []gitstore.FileWrite
	touched := map[portal.Face]bool{}
	at := now.UTC()
	put := func(dir, kind, id string, f portal.Face, rec any, fields []string) error {
		w, err := write(dir+"/"+id+ext, rec)
		if err != nil {
			return err
		}
		e := portal.Event{Kind: kind, Ref: id, At: at.Format(time.RFC3339), Actor: actor, Fields: fields}
		j, err := write(eventsDir+"/"+at.Format("2006/01")+"/"+newID()+ext, e)
		if err != nil {
			return err
		}
		out = append(out, w, j)
		touched[f] = true
		return nil
	}
	for _, s := range d.Spaces {
		var before portal.Space
		if x := old.Space(s.ID); x != nil {
			before = *x
		}
		if fields := changed(before, s); len(fields) > 0 {
			if err := put(spacesDir, portal.EventSpace, s.ID, s.Face, s, fields); err != nil {
				return nil, nil, err
			}
		}
	}
	for _, m := range d.Members {
		var before portal.Membership
		if x := old.Member(m.ID); x != nil {
			before = *x
		}
		s := d.Space(m.SpaceID)
		if fields := changed(before, m); len(fields) > 0 && s != nil {
			if err := put(membersDir, portal.EventMembership, m.ID, s.Face, m, fields); err != nil {
				return nil, nil, err
			}
		}
	}
	for f, l := range d.Links {
		if !slices.Equal(l.Marks, old.Links[f].Marks) {
			touched[f] = true
		}
	}
	return out, touched, nil
}
