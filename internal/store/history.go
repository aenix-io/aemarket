package store

import (
	"errors"
	"fmt"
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
	// Summary is the first line of the message.
	Summary string
	At      time.Time
	repo    *gitstore.Repo
}

// Paths are the files the commit changed against its first parent.
func (c Commit) Paths() ([]string, error) {
	return c.repo.ChangedPaths(plumbing.NewHash(c.Parent), plumbing.NewHash(c.Hash))
}

// History visits the commits from the head back along first parents,
// newest first; fn returns false to stop.
func (s *Store) History(fn func(Commit) (bool, error)) error {
	s.writeMu.Lock()
	head := s.repo.Head()
	s.writeMu.Unlock()
	shallow := map[plumbing.Hash]bool{}
	if hs, err := s.repo.Storer().Shallow(); err == nil {
		for _, h := range hs {
			shallow[h] = true
		}
	}
	return s.repo.Walk(head, func(c *object.Commit) (bool, error) {
		x := Commit{Hash: c.Hash.String(), Summary: strings.SplitN(c.Message, "\n", 2)[0], At: c.Committer.When, repo: s.repo}
		if c.NumParents() > 0 && !shallow[c.Hash] {
			x.Parent = c.ParentHashes[0].String()
		}
		return fn(x)
	})
}

// FileAt reads a file as it was at a commit; ok is false when the file
// was not there ("" is the empty tree before the first commit).
func (s *Store) FileAt(hash, p string) ([]byte, bool, error) {
	if hash == "" {
		return nil, false, nil
	}
	c, err := s.repo.CommitObject(plumbing.NewHash(hash))
	if err != nil {
		return nil, false, err
	}
	f, err := c.File(p)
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

// WriteFiles commits files as they are given (nil data deletes one) as
// one commit by actor and reloads the cache from the new head. It is for
// restoring earlier contents verbatim, such as undoing an import; record
// writes go through Apply.
func (s *Store) WriteFiles(actor, summary string, files []gitstore.FileWrite) error {
	if len(files) == 0 {
		return nil
	}
	s.writeMu.Lock()
	err := s.reindexed("commit", func() error {
		_, err := s.repo.Commit(gitstore.Action{Name: "sales", Actor: actor, Summary: "sales: " + summary}, files)
		return err
	})
	s.writeMu.Unlock()
	if err != nil {
		return fmt.Errorf("sales: commit: %w", err)
	}
	if err := s.reload(); err != nil {
		return err
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
	return nil
}
