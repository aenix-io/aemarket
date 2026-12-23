package gitdb_test

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

// testDB is a DB with the smallest cache a product could keep: the set of
// item ids, one file per item under items/, rebuilt by Load from the head.
type testDB struct {
	*gitdb.DB
	mu    sync.Mutex
	items map[string]bool
	loads int
}

// bareRemote is an empty bare repository in a temporary directory.
func bareRemote(t testing.TB) gitstore.Remote {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data.git")
	if _, err := git.PlainInit(dir, true); err != nil {
		t.Fatal(err)
	}
	return gitstore.Remote{URL: dir}
}

// openDB opens a clone in dir; tune adjusts the options before Open.
func openDB(t testing.TB, dir string, remote gitstore.Remote, tune ...func(*gitdb.Options)) *testDB {
	t.Helper()
	db, err := tryOpen(dir, remote, tune...)
	if err != nil {
		t.Fatalf("open %s: %v", dir, err)
	}
	return db
}

func tryOpen(dir string, remote gitstore.Remote, tune ...func(*gitdb.Options)) (*testDB, error) {
	x := &testDB{items: map[string]bool{}}
	o := gitdb.Options{
		Dir: dir, Remote: remote, Name: "test",
		Git:  gitstore.Options{Committer: gitstore.Identity{Name: "t", Email: "t@test"}},
		Log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Init: []gitstore.FileWrite{{Path: "README", Data: []byte("test data\n")}},
		Load: x.load,
	}
	for _, f := range tune {
		f(&o)
	}
	db, err := gitdb.Open(context.Background(), o)
	if err != nil {
		return nil, err
	}
	x.DB = db
	return x, nil
}

// openFresh is a fresh clone of remote.
func openFresh(t testing.TB, remote gitstore.Remote) *testDB {
	t.Helper()
	return openDB(t, filepath.Join(t.TempDir(), "clone"), remote)
}

func (x *testDB) load(repo *gitstore.Repo) error {
	items := map[string]bool{}
	if head := repo.Head(); !head.IsZero() {
		c, err := repo.CommitObject(head)
		if err != nil {
			return err
		}
		tree, err := c.Tree()
		if err != nil {
			return err
		}
		if err := gitdb.WalkFiles(tree, func(f *object.File) error {
			if id, ok := strings.CutPrefix(f.Name, "items/"); ok {
				items[id] = true
			}
			return nil
		}); err != nil {
			return err
		}
	}
	x.mu.Lock()
	x.items = items
	x.loads++
	x.mu.Unlock()
	return nil
}

// put writes one item as one commit and mirrors it in the cache.
func (x *testDB) put(id string) error {
	return x.Commit("t", "add "+id, []gitstore.FileWrite{{Path: "items/" + id, Data: []byte(id + "\n")}}, func() {
		x.mu.Lock()
		x.items[id] = true
		x.mu.Unlock()
	})
}

func (x *testDB) has(id string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.items[id]
}

func (x *testDB) count() int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return len(x.items)
}
