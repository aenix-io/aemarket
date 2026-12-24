package gitdb_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

// The deployment's sidecar runs git repack -a -d in the clone and in the
// data repository when it likes, also while the server starts. These tests
// read during such repacks, made by the real git program.

// repacker runs git repack -a -d in a repository. Each run uses another
// compression level than the one before, so that it writes a pack with
// another name and deletes the previous one even when no object was added.
type repacker struct {
	git, dir string
	n        int
}

func newRepacker(t testing.TB, dir string) *repacker {
	t.Helper()
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git program to repack with")
	}
	return &repacker{git: bin, dir: dir}
}

func (r *repacker) run() error {
	r.n++
	out, err := exec.Command(r.git, "-c", "safe.directory=*", "-c", fmt.Sprintf("pack.compression=%d", 1+r.n%9),
		"-C", r.dir, "repack", "-a", "-d", "-F", "-q").CombinedOutput()
	if err != nil {
		return fmt.Errorf("repack: %w: %s", err, out)
	}
	return nil
}

func packFiles(t testing.TB, dir, ext string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "objects", "pack", "pack-*"+ext))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// replace repacks until the pack there was is gone: two neighbouring
// compression levels can write the same bytes, and so the same pack.
func (r *repacker) replace(t testing.TB) {
	t.Helper()
	before := packFiles(t, r.dir, ".pack")
	for range 9 {
		if err := r.run(); err != nil {
			t.Fatal(err)
		}
		if after := packFiles(t, r.dir, ".pack"); len(before) == 1 && len(after) == 1 && before[0] != after[0] {
			return
		}
	}
	t.Fatalf("the repacks did not replace %v", before)
}

// bigFile is over go-git's 16 KiB limit under which an object of a pack is
// read whole at once; a bigger one is read when its reader is opened.
var bigFile = func() []byte {
	b := make([]byte, 64<<10)
	_, _ = rand.New(rand.NewSource(1)).Read(b)
	return b
}()

// packedClone is a closed clone, in step with its remote, whose objects are
// all in one pack.
func packedClone(t testing.TB) (dir string, remote gitstore.Remote, r *repacker) {
	t.Helper()
	remote = bareRemote(t)
	dir = filepath.Join(t.TempDir(), "clone")
	db := openDB(t, dir, remote)
	for i := range 10 {
		if err := db.put(fmt.Sprintf("i%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Commit("t", "big", []gitstore.FileWrite{{Path: "big", Data: bigFile}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	r = newRepacker(t, dir)
	if err := r.run(); err != nil {
		t.Fatal(err)
	}
	if n := gitdb.LooseObjects(dir); n != 0 {
		t.Fatalf("%d loose objects after the repack", n)
	}
	return dir, remote, r
}

// readAll reads every file at the head, as a product's Load does, and
// returns how many there are. between runs before each object is read.
func readAll(repo *gitstore.Repo, between func()) (int, error) {
	c, err := repo.CommitObject(repo.Head())
	if err != nil {
		return 0, err
	}
	between()
	tree, err := c.Tree()
	if err != nil {
		return 0, err
	}
	n := 0
	err = gitdb.WalkFiles(tree, func(f *object.File) error {
		between()
		rd, err := f.Reader()
		if err != nil {
			return err
		}
		defer func() { _ = rd.Close() }()
		b, err := io.ReadAll(rd)
		if err != nil {
			return err
		}
		if f.Name == "big" && !bytes.Equal(b, bigFile) {
			return errors.New("the big file reads wrong")
		}
		n++
		return nil
	})
	return n, err
}

// A repack replaces the pack between the reads of the load that Open does.
func TestOpenSurvivesARepackDuringTheLoad(t *testing.T) {
	dir, remote, r := packedClone(t)
	files := 0
	_, err := tryOpen(dir, remote, func(o *gitdb.Options) {
		o.Load = func(repo *gitstore.Repo) (err error) {
			files, err = readAll(repo, func() { r.replace(t) })
			return err
		}
	})
	if err != nil {
		t.Fatalf("open during a repack: %v", err)
	}
	if files != 12 {
		t.Fatalf("the load read %d files, want 12", files)
	}
}

// Reads outside Open and outside DB.Reindexed: the history, a file at a
// commit, and an object whose content is read after the pack it was found
// in is gone.
func TestReadsOfAnOpenCloneSurviveRepacks(t *testing.T) {
	dir, remote, r := packedClone(t)
	db := openDB(t, dir, remote)
	commits := 0
	if err := db.History(func(c gitdb.Commit) (bool, error) {
		commits++
		r.replace(t)
		_, err := c.Paths()
		return true, err
	}); err != nil {
		t.Fatalf("history: %v", err)
	}
	if commits != 12 {
		t.Fatalf("the history has %d commits, want 12", commits)
	}
	r.replace(t)
	if b, ok, err := db.FileAt(db.Head().String(), "items/i03"); err != nil || !ok || string(b) != "i03\n" {
		t.Fatalf("file at the head: %q, %v, %v", b, ok, err)
	}
	st := db.Repo().Storer()
	o, err := st.EncodedObject(plumbing.BlobObject, plumbing.ComputeHash(plumbing.BlobObject, bigFile))
	if err != nil {
		t.Fatal(err)
	}
	r.replace(t)
	rd, err := o.Reader()
	if err != nil {
		t.Fatalf("read an object found before the repack: %v", err)
	}
	if b, err := io.ReadAll(rd); err != nil || !bytes.Equal(b, bigFile) {
		t.Fatalf("the object reads wrong: %d bytes, %v", len(b), err)
	}
	// Every object can be listed and read while the packs are replaced.
	iter, err := st.IterEncodedObjects(plumbing.CommitObject)
	if err != nil {
		t.Fatal(err)
	}
	listed := 0
	if err := iter.ForEach(func(plumbing.EncodedObject) error {
		listed++
		r.replace(t)
		return nil
	}); err != nil || listed != 12 {
		t.Fatalf("listed %d commits, want 12: %v", listed, err)
	}
}

func countCommits(st storage.Storer) (n int, err error) {
	iter, err := st.IterEncodedObjects(plumbing.CommitObject)
	if err != nil {
		return 0, err
	}
	err = iter.ForEach(func(plumbing.EncodedObject) error { n++; return nil })
	return n, err
}

// Opens and fresh clones while git repacks the clone and the data
// repository without a pause.
func TestOpenDuringContinuousRepacks(t *testing.T) {
	dir, remote, clone := packedClone(t)
	stop := make(chan struct{})
	done := make(chan error, 2)
	for _, r := range []*repacker{clone, newRepacker(t, remote.URL)} {
		go func() {
			for {
				select {
				case <-stop:
					done <- nil
					return
				default:
				}
				if err := r.run(); err != nil {
					done <- err
					return
				}
			}
		}()
	}
	load := func(o *gitdb.Options) {
		o.Load = func(repo *gitstore.Repo) error {
			n, err := readAll(repo, func() {})
			if err == nil && n != 12 {
				err = fmt.Errorf("read %d files, want 12", n)
			}
			return err
		}
	}
	failed := 0
	const rounds = 150
	for i := range rounds {
		if _, err := tryOpen(dir, remote, load); err != nil {
			failed++
			t.Logf("open %d: %v", i, err)
		}
		if i%10 == 0 {
			if _, err := tryOpen(filepath.Join(t.TempDir(), "fresh"), remote, load); err != nil {
				failed++
				t.Logf("fresh clone %d: %v", i, err)
			}
			// What the recovery of a clone without its branch relies on: a
			// short list there would pass for a clone without commits.
			if n, err := countCommits(gitdb.NewStorer(dir)); err != nil || n != 12 {
				failed++
				t.Logf("list %d: %d commits, want 12: %v", i, n, err)
			}
		}
	}
	close(stop)
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if failed > 0 {
		t.Fatalf("%d opens failed out of %d", failed, rounds+2*rounds/10)
	}
}

// Objects that are really gone, or a pack without its index, are an error
// on every read, never an empty repository, and nothing is deleted. While
// the data repository is out of reach a clone without its objects is refused
// and left as it is; once it answers, the clone is repaired from it. A pack
// that only lost its index is repaired from itself.
func TestADamagedCloneIsAnErrorNotAnEmptyOne(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage func(t *testing.T, dir string)
		want   string
	}{
		{"the pack is gone", func(t *testing.T, dir string) {
			for _, p := range packFiles(t, dir, "") {
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
			}
		}, "object not found"},
		{"the pack has no index", func(t *testing.T, dir string) {
			for _, p := range packFiles(t, dir, ".idx") {
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
			}
		}, "packfile not found"},
		{"the index is torn", func(t *testing.T, dir string) {
			for _, p := range packFiles(t, dir, ".idx") {
				if err := os.Chmod(p, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Truncate(p, 100); err != nil {
					t.Fatal(err)
				}
			}
		}, "EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, remote, _ := packedClone(t)
			tc.damage(t, dir)
			left := packFiles(t, dir, "")
			ref := filepath.Join(dir, "refs", "heads", "main")
			head, err := os.ReadFile(ref)
			if err != nil {
				t.Fatal(err)
			}
			// The same error again from one storer: a failed build of the
			// index must not leave a part of it behind that answers
			// "object not found".
			st := gitdb.NewStorer(dir)
			for range 3 {
				_, err := st.EncodedObject(plumbing.AnyObject, plumbing.NewHash(strings.TrimSpace(string(head))))
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("read: %v; want %q", err, tc.want)
				}
			}
			gone := gitstore.Remote{URL: filepath.Join(t.TempDir(), "gone.git")}
			if len(left) > 0 {
				// Without the branch as well, the clone is refused, not
				// taken for one that never received a commit.
				if err := os.Truncate(ref, 0); err != nil {
					t.Fatal(err)
				}
				if _, err := tryOpen(dir, remote); !errors.Is(err, gitdb.ErrUnrecoverable) {
					t.Fatalf("open without the branch: %v; want ErrUnrecoverable", err)
				}
				if err := os.WriteFile(ref, head, 0o600); err != nil {
					t.Fatal(err)
				}
				remote = gone // the pack has everything
			} else {
				_, err := tryOpen(dir, gone)
				if !errors.Is(err, gitdb.ErrUnrecoverable) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), dir) {
					t.Fatalf("open: %v; want ErrUnrecoverable, %q and %s", err, tc.want, dir)
				}
			}
			if now := packFiles(t, dir, ""); len(now) != len(left) {
				t.Fatalf("the packs changed: %v, were %v", now, left)
			}
			again, err := tryOpen(dir, remote)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			r := again.Health().Recovery
			if again.Head().String() != strings.TrimSpace(string(head)) || again.count() != 10 || r == nil {
				t.Fatalf("repaired to %s with %d items and %+v; want everything at %s", again.Head(), again.count(), r, head)
			}
			if kept := packFiles(t, r.Aside, ""); len(kept) != len(left) {
				t.Fatalf("the clone set aside holds %v, want %v", kept, left)
			}
		})
	}
}
