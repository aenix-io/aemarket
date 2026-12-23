package gitdb

import (
	"errors"
	"io"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Commit is one commit of the data repository as History reads it.
type Commit struct {
	Hash string
	// Parent is the first parent, "" for a root or a shallow boundary.
	Parent string
	// Actor is who made it (the commit's actor trailer); "" when unknown.
	Actor string
	// Summary is the first line of the message.
	Summary string
	// When is the committer's time.
	When time.Time
	repo *gitstore.Repo
}

// Paths are the files the commit changed against its first parent.
func (c Commit) Paths() ([]string, error) {
	return c.repo.ChangedPaths(plumbing.NewHash(c.Parent), plumbing.NewHash(c.Hash))
}

// History visits the commits from the head back along first parents,
// newest first; fn returns false to stop.
func (d *DB) History(fn func(Commit) (bool, error)) error {
	d.writeMu.Lock()
	head := d.repo.Head()
	d.writeMu.Unlock()
	shallow := map[plumbing.Hash]bool{}
	if hs, err := d.repo.Storer().Shallow(); err == nil {
		for _, h := range hs {
			shallow[h] = true
		}
	}
	return d.repo.Walk(head, func(c *object.Commit) (bool, error) {
		x := Commit{Hash: c.Hash.String(), Actor: gitstore.ParseTrailers(c.Message).Actor,
			Summary: strings.SplitN(c.Message, "\n", 2)[0], When: c.Committer.When, repo: d.repo}
		if c.NumParents() > 0 && !shallow[c.Hash] {
			x.Parent = c.ParentHashes[0].String()
		}
		return fn(x)
	})
}

// FileAt reads a file as it was at a commit; ok is false when the file
// was not there ("" is the empty tree before the first commit).
func (d *DB) FileAt(hash, p string) ([]byte, bool, error) {
	if hash == "" {
		return nil, false, nil
	}
	c, err := d.repo.CommitObject(plumbing.NewHash(hash))
	if err != nil {
		return nil, false, err
	}
	f, err := File(c, p)
	if errors.Is(err, object.ErrFileNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	rd, err := f.Reader()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rd.Close() }()
	b, err := io.ReadAll(rd)
	return b, err == nil, err
}
