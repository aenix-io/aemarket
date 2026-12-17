package store

import (
	"sort"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// ChangedFiles lists the paths the commits after since changed: for tests.
func (s *Store) ChangedFiles(t testing.TB, since plumbing.Hash) []string {
	t.Helper()
	tree := func(h plumbing.Hash) *object.Tree {
		c, err := s.repo.CommitObject(h)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := c.Tree()
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	changes, err := object.DiffTree(tree(since), tree(s.repo.Head()))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range changes {
		name := c.To.Name
		if name == "" {
			name = c.From.Name
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
