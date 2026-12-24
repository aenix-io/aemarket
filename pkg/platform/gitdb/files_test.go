package gitdb_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

func removeLoose(t testing.TB, dir string, h plumbing.Hash) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, "objects", h.String()[:2], h.String()[2:])); err != nil {
		t.Fatal(err)
	}
}

// A directory whose object is missing fails a read of the whole tree and of
// a file in it; go-git's own iterator ends there as if there were no more
// files. Open does not load such a tree as a smaller one either: it goes
// back to the commit before, says so, and keeps the damaged clone.
func TestAMissingDirectoryIsAnErrorNotFewerFiles(t *testing.T) {
	remote := bareRemote(t)
	dir := filepath.Join(t.TempDir(), "clone")
	db := openDB(t, dir, remote)
	for _, id := range []string{"a", "b"} {
		if err := db.put(id); err != nil {
			t.Fatal(err)
		}
	}
	c, err := db.Repo().CommitObject(db.Head())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"items/none", "none/a", "README/a", "items", "items/", "../README", ""} {
		if _, err := gitdb.File(c, p); !errors.Is(err, object.ErrFileNotFound) {
			t.Errorf("file %q: %v; want ErrFileNotFound", p, err)
		}
	}
	if f, err := gitdb.File(c, "items/b"); err != nil || f.Name != "items/b" {
		t.Fatalf("items/b: %v, %v", f, err)
	}
	tree, err := c.Tree()
	if err != nil {
		t.Fatal(err)
	}
	items, err := tree.FindEntry("items")
	if err != nil {
		t.Fatal(err)
	}
	removeLoose(t, dir, items.Hash)
	if _, ok, err := db.FileAt(db.Head().String(), "items/b"); ok || !errors.Is(err, plumbing.ErrObjectNotFound) {
		t.Fatalf("a file of the missing directory: %v, %v; want ErrObjectNotFound", ok, err)
	}
	damaged := gitstore.Open(gitdb.NewStorer(dir), gitstore.Options{Dir: dir})
	if err := (&testDB{}).load(damaged); !errors.Is(err, plumbing.ErrObjectNotFound) || !strings.Contains(err.Error(), "directory items") {
		t.Fatalf("load: %v; want ErrObjectNotFound naming the directory", err)
	}
	again, err := tryOpen(dir, remote)
	if err != nil {
		t.Fatal(err)
	}
	r := again.Health().Recovery
	if r == nil || again.Head() != c.ParentHashes[0] || r.Damaged != c.Hash.String() || !strings.Contains(r.Reason, "items") {
		t.Fatalf("opened at %s with %+v; want the parent of %s and the damage reported", again.Head(), r, c.Hash)
	}
	if !again.has("a") || again.has("b") {
		t.Fatalf("a=%v b=%v; want the state of the parent commit", again.has("a"), again.has("b"))
	}
	kept := gitstore.Open(gitdb.NewStorer(r.Aside), gitstore.Options{Dir: r.Aside})
	if kept.Head() != c.Hash {
		t.Fatalf("the clone set aside is at %s, want %s", kept.Head(), c.Hash)
	}
}
