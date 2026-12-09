package store_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestAnEmptyRemoteIsStartedWithDefaultSettings(t *testing.T) {
	f := salestest.New(t)
	if got := f.Store.Data().Settings.StaleDays; got != 14 {
		t.Fatalf("stale days = %d", got)
	}
	// A second server cloning the same remote reads the same repository.
	if salestest.OpenAt(t, f.Remote).Data().Settings.ResearchRules == "" {
		t.Fatal("the settings commit was not pushed")
	}
}

// A clone that failed half-way (a crash, a remote whose HEAD names a missing
// branch) leaves an unborn repository behind; the next start clones anyway
// instead of refusing with "repository already exists".
func TestALeftoverUnbornCloneDoesNotBlockTheNextStart(t *testing.T) {
	f := salestest.New(t)
	dir := filepath.Join(t.TempDir(), "clone")
	if _, err := git.PlainInit(dir, true); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), dir, f.Remote,
		gitstore.Options{Committer: gitstore.Identity{Name: "t", Email: "t@test"}}, nil)
	if err != nil {
		t.Fatalf("open over a leftover clone: %v", err)
	}
	if st.Data().Settings.StaleDays != 14 {
		t.Fatal("the remote's settings were not read")
	}
}

// A local bare repository works without the git programs on PATH: the image
// has none.
func TestALocalRepositoryNeedsNoGitProgram(t *testing.T) {
	t.Setenv("PATH", "")
	f := salestest.New(t)
	if salestest.OpenAt(t, f.Remote).Data().Settings.StaleDays != 14 {
		t.Fatal("the second clone did not read the pushed settings")
	}
}

// The deployment repacks the live clone from outside (git repack -a -d),
// which deletes the packs go-git indexed; a write after it still succeeds.
func TestAWriteSurvivesAnOutsideRepack(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git program to repack with")
	}
	f := salestest.New(t)
	dir := filepath.Join(t.TempDir(), "clone")
	st, err := store.Open(context.Background(), dir, f.Remote,
		gitstore.Options{Committer: gitstore.Identity{Name: "t", Email: "t@test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	put := func(id string) error {
		return st.Apply("t", "add "+id, store.Change{Companies: []model.Company{{ID: id, Name: id}}})
	}
	repack := func() {
		t.Helper()
		out, err := exec.Command(gitBin, "-c", "safe.directory=*", "-C", dir, "repack", "-a", "-d").CombinedOutput()
		if err != nil {
			t.Fatalf("repack: %v: %s", err, out)
		}
	}
	// Two rounds: the first packs the loose objects of the clone, the second
	// deletes a pack go-git has read from.
	for i, id := range []string{"acme", "globex", "initech"} {
		if err := put(id); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		if err := st.Sync(context.Background()); err != nil {
			t.Fatalf("sync %d: %v", i, err)
		}
		repack()
	}
	if err := put("umbrella"); err != nil {
		t.Fatalf("a write after the repack: %v", err)
	}
	if err := st.Sync(context.Background()); err != nil {
		t.Fatalf("a sync after the repack: %v", err)
	}
	if n := len(salestest.OpenAt(t, f.Remote).Data().Companies); n != 4 {
		t.Fatalf("the remote has %d companies, want 4", n)
	}
}

// Sign-in reads the access policy at the head; after a write and an outside
// repack that read must still succeed, or every sign-in is refused.
func TestThePolicyReadsAfterAnOutsideRepack(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git program to repack with")
	}
	f := salestest.New(t)
	dir := filepath.Join(t.TempDir(), "clone")
	st, err := store.Open(context.Background(), dir, f.Remote,
		gitstore.Options{Committer: gitstore.Identity{Name: "t", Email: "t@test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Policy(); err != nil {
		t.Fatalf("policy before: %v", err)
	}
	for i, id := range []string{"acme", "globex"} {
		if err := st.Apply("t", "add "+id, store.Change{Companies: []model.Company{{ID: id, Name: id}}}); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		if err := st.Sync(context.Background()); err != nil {
			t.Fatalf("sync %d: %v", i, err)
		}
		if out, err := exec.Command(gitBin, "-c", "safe.directory=*", "-C", dir, "repack", "-a", "-d").CombinedOutput(); err != nil {
			t.Fatalf("repack: %v: %s", err, out)
		}
		if _, err := st.Policy(); err != nil {
			t.Fatalf("policy after repack %d: %v", i, err)
		}
		if _, err := st.File("sales.yaml"); err != nil {
			t.Fatalf("file after repack %d: %v", i, err)
		}
	}
}
