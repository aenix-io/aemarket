package gitdb_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

// The clone's storer keeps the packs open between reads. These tests count
// the descriptors of the process that lead into a clone while the git
// program replaces its packs.

// openFiles lists the open files of this process under dir, those already
// deleted included.
func openFiles(t testing.TB, dir string) []string {
	t.Helper()
	const fds = "/proc/self/fd"
	entries, err := os.ReadDir(fds)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("no /proc to count the open files in")
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if to, err := os.Readlink(filepath.Join(fds, e.Name())); err == nil && strings.HasPrefix(to, dir+"/") {
			out = append(out, to)
		}
	}
	return out
}

// The load reads through one descriptor per pack and leaves none behind; a
// pack deleted since is let go by the next sync round, or as soon as a read
// finds that the packs have changed.
func TestOpenPacksAreClosedAfterALoadAndASync(t *testing.T) {
	dir, remote, r := packedClone(t)
	during := 0
	db := openDB(t, dir, remote, func(o *gitdb.Options) {
		load := o.Load
		o.Load = func(repo *gitstore.Repo) error {
			if err := load(repo); err != nil {
				return err
			}
			if _, err := readAll(repo, func() {}); err != nil {
				return err
			}
			during = len(openFiles(t, dir))
			return nil
		}
	})
	if during != 1 {
		t.Fatalf("%d files open during the load, want the one pack", during)
	}
	if left := openFiles(t, dir); len(left) != 0 {
		t.Fatalf("open after the load: %v", left)
	}
	read := func() {
		t.Helper()
		if _, err := readAll(db.Repo(), func() {}); err != nil {
			t.Fatal(err)
		}
	}
	read()
	r.replace(t)
	if left := openFiles(t, dir); len(left) != 1 || !strings.HasSuffix(left[0], " (deleted)") {
		t.Fatalf("open after a repack: %v; want the deleted pack", left)
	}
	if err := db.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := openFiles(t, dir); len(left) != 0 {
		t.Fatalf("open after a sync: %v", left)
	}
	read()
	if err := db.put("new"); err != nil {
		t.Fatal(err)
	}
	r.replace(t) // the new objects were loose, and now are in another pack
	if _, err := readAll(db.Repo(), func() {}); err != nil {
		t.Fatal(err)
	}
	for _, f := range openFiles(t, dir) {
		if strings.HasSuffix(f, " (deleted)") {
			t.Fatalf("a deleted pack stays open after the packs were listed again: %s", f)
		}
	}
}

// Loads, reads, writes and syncs all at once while git repacks the clone
// without a pause: nothing fails, no write is lost, and the number of open
// files does not grow with the number of repacks.
func TestLoadsReadsAndWritesDuringContinuousRepacks(t *testing.T) {
	dir, remote, r := packedClone(t)
	db := openDB(t, dir, remote)
	const writes = 120
	stop := make(chan struct{})
	var background, writer sync.WaitGroup
	loop := func(what string, f func() error) {
		background.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := f(); err != nil {
					t.Errorf("%s: %v", what, err)
					return
				}
			}
		})
	}
	repacks, most := 0, 0
	loop("repack", func() error {
		repacks++
		return r.run()
	})
	loop("read", func() error {
		_, err := readAll(db.Repo(), func() {})
		return err
	})
	loop("history", func() error {
		return db.History(func(c gitdb.Commit) (bool, error) {
			_, err := c.Paths()
			return true, err
		})
	})
	loop("load", db.Reload)
	loop("sync", func() error { return db.Sync(t.Context()) })
	loop("count", func() error {
		most = max(most, len(openFiles(t, dir)))
		time.Sleep(time.Millisecond)
		return nil
	})
	writer.Go(func() {
		for i := range writes {
			if err := db.put(fmt.Sprintf("w%03d", i)); err != nil {
				t.Errorf("write %d: %v", i, err)
			}
		}
	})
	writer.Wait()
	close(stop)
	background.Wait()
	if repacks < 5 {
		t.Fatalf("only %d repacks ran", repacks)
	}
	t.Logf("%d repacks, at most %d files open at a time", repacks, most)
	// A pack, the index being read, a loose object or two, a ref: whatever a
	// moment needs, and never one more per repack.
	if most > 20 {
		t.Errorf("%d files of the clone were open at a time", most)
	}
	if err := db.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := openFiles(t, dir); len(left) != 0 {
		t.Errorf("open at the end: %v", left)
	}
	fresh := openFresh(t, remote)
	for i := range writes {
		if id := fmt.Sprintf("w%03d", i); !fresh.has(id) {
			t.Errorf("the remote lacks %s", id)
		}
	}
}
