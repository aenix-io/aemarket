package gitdb_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
	"github.com/aenix-io/aemarket/pkg/platform/internal/fstrace"
)

// A power loss keeps what was synced and any part of the rest. These tests
// record every write, sync, rename and removal of a run that uses all the
// ways the engine changes a repository, and check them on a model of the
// disk (disk_test.go).

// recordRun records the run: the first commit of an empty data repository,
// single writes, a batch, pushes, writes of another clone, a fetch with a
// replay of writes not pushed, the packing of loose objects with their
// removal, a deletion and a new clone.
func recordRun(t *testing.T) *recording {
	t.Helper()
	root := t.TempDir()
	remote := gitstore.Remote{URL: filepath.Join(root, "origin.git")}
	if _, err := git.PlainInit(remote.URL, true); err != nil {
		t.Fatal(err)
	}
	r := record(t, root)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db := openDB(t, filepath.Join(root, "clone"), remote, func(o *gitdb.Options) { o.LooseThreshold = 12 })
	put := func(id string) {
		t.Helper()
		must(db.put(id))
		r.ack(id)
	}
	put("a")
	put("b")
	var files []gitstore.FileWrite
	var ids []string
	for i := range 6 {
		id := fmt.Sprintf("batch%d", i)
		ids = append(ids, id)
		files = append(files, gitstore.FileWrite{Path: "items/" + id, Data: []byte(id)})
	}
	must(db.Commit("t", "a batch", files, nil))
	r.ack(ids...)
	must(db.Sync(t.Context()))
	put("c")
	other := openDB(t, filepath.Join(root, "other"), remote)
	must(other.put("theirs"))
	must(other.Sync(t.Context()))
	put("d")
	must(db.Sync(t.Context())) // the push of c and d is replayed onto theirs
	r.ack("theirs")
	must(gitdb.Maintain(db.DB))
	put("e")
	must(db.Commit("t", "delete", []gitstore.FileWrite{{Path: "items/batch0"}}, nil))
	put("f")
	must(db.Sync(t.Context()))
	must(gitdb.Maintain(db.DB))
	put("g")
	openDB(t, filepath.Join(root, "fresh"), remote)
	r.stop()
	if db.Repacks() == 0 || db.Pushes() < 3 {
		t.Fatalf("the run packed %d times and pushed %d", db.Repacks(), db.Pushes())
	}
	return r
}

// Whenever a ref gets its value, every object it needs is on the disk under
// its name, in the clone and in the data repository.
func TestARefIsReplacedOnlyAfterItsObjectsAreSynced(t *testing.T) {
	r := recordRun(t)
	onDisk := losses[3]
	d, refs := r.start, 0
	for i, s := range r.steps {
		if s.ack != "" {
			continue
		}
		if s.op.Kind == fstrace.Rename && strings.Contains(s.op.To, "/refs/") {
			dir, _, _ := strings.Cut(s.op.To, "/refs/")
			hash := strings.TrimSpace(string(d.find(s.op.Path).synced))
			if !plumbing.IsHash(hash) {
				t.Fatalf("step %d: %s is replaced by %q, which is not synced", i, s.op.To, hash)
			}
			to := filepath.Join(t.TempDir(), "disk")
			if err := onDisk.write(d, to); err != nil {
				t.Fatal(err)
			}
			st := gitdb.NewStorer(filepath.Join(to, dir))
			if err := reads(gitstore.Open(st, gitstore.Options{}), plumbing.NewHash(hash)); err != nil {
				t.Fatalf("step %d of %d: %s is replaced by %s before all it needs is on the disk: %v", i, len(r.steps), s.op.To, hash, err)
			}
			refs++
		}
		d.apply(s.op)
	}
	if refs < 20 {
		t.Fatalf("the run wrote %d refs", refs)
	}
	t.Logf("%d operations, %d refs written", len(r.steps), refs)
}

// reads reads the whole history of a commit.
func reads(repo *gitstore.Repo, h plumbing.Hash) error {
	return repo.Walk(h, func(c *object.Commit) (bool, error) {
		tree, err := c.Tree()
		if err != nil {
			return false, err
		}
		return true, gitdb.WalkFiles(tree, func(f *object.File) error {
			_, err := f.Contents()
			return err
		})
	})
}

// The power goes after any operation of the run and takes what was not
// synced with it. The store opens from what is left with every write that
// was acknowledged by then, without a recovery, and both repositories are
// whole.
func TestNoAcknowledgedWriteIsLostWhenThePowerGoes(t *testing.T) {
	r := recordRun(t)
	type state struct {
		dir, what string
		acked     []string
	}
	states := make(chan state)
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := 0
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for s := range states {
				if err := survives(s.dir, s.acked); err != nil {
					mu.Lock()
					if failed++; failed <= 5 {
						t.Errorf("%s: %v", s.what, err)
					}
					mu.Unlock()
				}
				_ = os.RemoveAll(s.dir)
			}
		})
	}
	base, seen := memoryDir(t), map[string]bool{}
	d := r.start
	var acked []string
	for i := 0; i <= len(r.steps); i++ {
		for _, l := range losses {
			sum := l.sum(d) + fmt.Sprint(len(acked))
			if seen[sum] {
				continue
			}
			seen[sum] = true
			dir := filepath.Join(base, fmt.Sprint(len(seen)))
			if err := l.write(d, dir); err != nil {
				t.Fatal(err)
			}
			after := "the start"
			if i > 0 {
				after = fmt.Sprintf("%s %s %s", r.steps[i-1].op.Kind, r.steps[i-1].op.Path, r.steps[i-1].op.To)
			}
			states <- state{dir, fmt.Sprintf("after operation %d of %d (%s), %s", i, len(r.steps), after, l.name), append([]string(nil), acked...)}
		}
		if i == len(r.steps) {
			break
		}
		if s := r.steps[i]; s.ack != "" {
			acked = append(acked, s.ack)
		} else {
			d.apply(s.op)
		}
	}
	close(states)
	wg.Wait()
	if failed > 0 {
		t.Fatalf("%d of %d states after a power loss lose data or do not open", failed, len(seen))
	}
	t.Logf("%d operations, %d different states after a power loss, %d acknowledged writes", len(r.steps), len(seen), len(acked))
}

// memoryDir is a temporary directory in memory where there is one: the
// states are opened by the thousand, and each open syncs.
func memoryDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/dev/shm", "gitdb-")
	if err != nil {
		return t.TempDir()
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// survives opens the store a power loss left and looks for the writes.
func survives(root string, acked []string) error {
	remote := gitstore.Remote{URL: filepath.Join(root, "origin.git")}
	db, err := tryOpen(filepath.Join(root, "clone"), remote)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if err := db.Sync(ctx); err != nil {
		return err
	}
	fresh, err := tryOpen(filepath.Join(root, "fresh-check"), remote)
	if err != nil {
		return fmt.Errorf("clone the data repository: %w", err)
	}
	for _, id := range acked {
		if id == "batch0" {
			continue // deleted later in the run
		}
		if !db.has(id) || !fresh.has(id) {
			return fmt.Errorf("the acknowledged write %s is lost: in the clone %v, in the data repository %v", id, db.has(id), fresh.has(id))
		}
	}
	if err := db.CheckHistory(ctx); err != nil {
		return err
	}
	if h := db.Health(); h.Degraded() {
		return fmt.Errorf("degraded: %v", h.Problems())
	}
	return fsck(filepath.Join(root, "clone"), remote.URL)
}

// fsck runs git's own check, when git is here.
func fsck(dirs ...string) error {
	bin, _ := exec.LookPath("git")
	if bin == "" {
		return nil
	}
	for _, dir := range dirs {
		out, err := exec.Command(bin, "-c", "safe.directory=*", "--git-dir="+dir, "fsck", "--full", "--no-dangling").CombinedOutput()
		if err != nil {
			return fmt.Errorf("git fsck in %s: %w: %s", dir, err, out)
		}
	}
	return nil
}
