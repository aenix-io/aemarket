package gitdb_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

func removeLoose(t testing.TB, dir string, h plumbing.Hash) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, "objects", h.String()[:2], h.String()[2:])); err != nil {
		t.Fatal(err)
	}
}

// A directory whose object is missing fails the load and a read of a file
// in it; go-git's own iterator ends there as if there were no more files.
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
	if _, err := tryOpen(dir, remote); !errors.Is(err, plumbing.ErrObjectNotFound) || !strings.Contains(err.Error(), "directory items") {
		t.Fatalf("open: %v; want ErrObjectNotFound naming the directory", err)
	}
}
