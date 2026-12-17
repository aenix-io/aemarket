package store_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// emptyBranch leaves the clone's branch ref as a crash between go-git's
// truncation of the ref file and its write does: an empty file.
func emptyBranch(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "refs", "heads", "main"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// R10-1: the branch ref is empty after a crash while writes are not yet
// pushed. The next start finds the head again from the clone's commits and
// keeps every acknowledged write; nothing is deleted or cloned again.
func TestAnEmptyBranchRefIsRecoveredWithTheUnpushedWrites(t *testing.T) {
	st, dir, remote := gated(t)
	theGate.setFail(errors.New("remote down"))
	for _, id := range []string{"a", "b", "c"} {
		if err := putCompany(st, id); err != nil {
			t.Fatal(err)
		}
	}
	head := st.Head()
	emptyBranch(t, dir)
	theGate.setFail(nil)
	again := openAt(t, dir, gitstore.Remote{URL: "gate://" + remote})
	if again.Head() != head {
		t.Fatalf("recovered head %s, want %s", again.Head(), head)
	}
	for _, id := range []string{"a", "b", "c"} {
		if !hasCompany(again, id) {
			t.Fatalf("company %s was lost", id)
		}
	}
	if remoteHead(t, remote) != head {
		t.Fatal("the recovered writes were not pushed")
	}
}

// After a replay the clone holds the commits it replaced as well; the
// recovery takes the replayed ones, which descend from the remote's tip.
func TestRecoveryAfterAReplayTakesTheReplayedCommits(t *testing.T) {
	st, dir, remote := gated(t)
	other := salestest.OpenAt(t, gitstore.Remote{URL: remote})
	theGate.setFail(errors.New("remote down"))
	if err := putCompany(st, "mine"); err != nil {
		t.Fatal(err)
	}
	if err := putCompany(other, "theirs"); err != nil {
		t.Fatal(err)
	}
	if err := other.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	theGate.setFail(nil)
	if err := st.Sync(context.Background()); err != nil { // replays "mine" onto "theirs"
		t.Fatal(err)
	}
	head := st.Head()
	emptyBranch(t, dir)
	again := openAt(t, dir, gitstore.Remote{URL: "gate://" + remote})
	if again.Head() != head || !hasCompany(again, "mine") || !hasCompany(again, "theirs") {
		t.Fatalf("recovered %s (want %s) with mine=%v theirs=%v", again.Head(), head, hasCompany(again, "mine"), hasCompany(again, "theirs"))
	}
}

// When the branch cannot be found again, the server refuses to start,
// names the directory, and deletes nothing.
func TestAnUnrecoverableCloneRefusesToStartAndIsKept(t *testing.T) {
	st, dir, remote := gated(t)
	theGate.setFail(errors.New("remote down"))
	if err := putCompany(st, "a"); err != nil {
		t.Fatal(err)
	}
	head := st.Head()
	// The newest commit's object is damaged as well as the ref.
	obj := filepath.Join(dir, "objects", head.String()[:2], head.String()[2:])
	if err := os.Chmod(obj, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(obj, []byte("not a git object"), 0o644); err != nil {
		t.Fatal(err)
	}
	emptyBranch(t, dir)
	_, err := store.Open(context.Background(), dir, gitstore.Remote{URL: "gate://" + remote},
		gitstore.Options{Committer: gitstore.Identity{Name: "t", Email: "t@test"}}, nil)
	if !errors.Is(err, store.ErrUnrecoverable) || !strings.Contains(err.Error(), dir) {
		t.Fatalf("open: %v; want ErrUnrecoverable naming %s", err, dir)
	}
	if _, err := os.Stat(obj); err != nil {
		t.Fatalf("the clone was touched: %v", err)
	}
}

// R10-4: a file that does not decode is named by BrokenFiles, and a write
// that would replace it is refused with an error naming it; other records
// are written as usual.
func TestABrokenFileIsReportedAndNeverOverwritten(t *testing.T) {
	f := salestest.New(t)
	if err := f.Store.Apply("t", "add", store.Change{Companies: []model.Company{{ID: "01KBROKEN0000000000000000A", Name: "Acme"}}}); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Someone breaks the company's file and the settings in the repository.
	repo := handClone(t, f.Remote.URL, filepath.Join(t.TempDir(), "hand"))
	if _, err := repo.Commit(gitstore.Action{Name: "hand", Summary: "break"}, []gitstore.FileWrite{
		{Path: "companies/01KBROKEN0000000000000000A.yaml", Data: []byte("name: [unclosed\n")},
		{Path: "sales.yaml", Data: []byte("stale_days: {\n")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Push(context.Background(), f.Remote); err != nil {
		t.Fatal(err)
	}
	st := salestest.OpenAt(t, f.Remote)
	got := st.BrokenFiles()
	if len(got) != 2 {
		t.Fatalf("broken files: %+v", got)
	}
	var be *store.BrokenFileError
	err := st.Apply("t", "rename", store.Change{Companies: []model.Company{{ID: "01KBROKEN0000000000000000A", Name: "Acme 2"}}})
	if !errors.As(err, &be) || be.Path != "companies/01KBROKEN0000000000000000A.yaml" || !strings.Contains(err.Error(), be.Path) {
		t.Fatalf("write to the broken company: %v", err)
	}
	settings := model.DefaultSettings()
	if err := st.Apply("t", "settings", store.Change{Settings: &settings}); !errors.As(err, &be) || be.Path != "sales.yaml" {
		t.Fatalf("write to the broken settings: %v", err)
	}
	if err := st.Apply("t", "other", store.Change{Companies: []model.Company{{ID: "01KOTHER00000000000000000B", Name: "Other"}}}); err != nil {
		t.Fatalf("a write to another record: %v", err)
	}
	// Once the file is fixed in the repository and read again, writes pass.
	if _, err := repo.Commit(gitstore.Action{Name: "hand", Summary: "fix"}, []gitstore.FileWrite{
		{Path: "companies/01KBROKEN0000000000000000A.yaml", Data: []byte("name: Acme\n")},
		{Path: "sales.yaml", Data: []byte("stale_days: 14\n")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Push(context.Background(), f.Remote); err != nil {
		t.Fatal(err)
	}
	if err := st.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.BrokenFiles()) != 0 {
		t.Fatalf("still broken after the fix: %+v", st.BrokenFiles())
	}
	if err := st.Apply("t", "rename", store.Change{Companies: []model.Company{{ID: "01KBROKEN0000000000000000A", Name: "Acme 2"}}}); err != nil {
		t.Fatalf("write after the fix: %v", err)
	}
}

// handClone is a plain gitstore clone of the remote, to write to it as a
// person editing the repository would.
func handClone(t *testing.T, url, dir string) *gitstore.Repo {
	t.Helper()
	if _, err := git.PlainClone(dir, true, &git.CloneOptions{URL: url, ReferenceName: plumbing.NewBranchReferenceName("main"), SingleBranch: true}); err != nil {
		t.Fatal(err)
	}
	r, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	repo := gitstore.Open(r.Storer, gitstore.Options{Dir: dir, Committer: gitstore.Identity{Name: "hand", Email: "hand@test"}})
	// The tracking ref gitstore pushes against.
	head, err := r.Reference(plumbing.NewBranchReferenceName("main"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Storer.SetReference(plumbing.NewHashReference(plumbing.NewRemoteReferenceName("origin", "main"), head.Hash())); err != nil {
		t.Fatal(err)
	}
	return repo
}

// The crash test: a writer process is killed with SIGKILL at a random
// moment, over and over, sometimes with its branch ref left empty as a
// crash mid-write leaves it. Every write it acknowledged (printed after
// Apply returned) is in the clone after the next start and reaches the
// remote.
func TestNoAcknowledgedWriteIsLostWhenTheProcessIsKilled(t *testing.T) {
	if testing.Short() {
		t.Skip("kills child processes")
	}
	remote := salestest.BareRemote(t)
	salestest.OpenAt(t, remote) // the first commit
	dir := filepath.Join(t.TempDir(), "clone")
	var acked []string
	rng := rand.New(rand.NewPCG(5, 7))
	for round := range 8 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCrashWriter$", "-test.v")
		cmd.Env = append(os.Environ(), "STORE_CRASH_DIR="+dir, "STORE_CRASH_REMOTE="+remote.URL, fmt.Sprintf("STORE_CRASH_ROUND=%d", round))
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = nil
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		lines := make(chan string)
		go func() {
			sc := bufio.NewScanner(out)
			for sc.Scan() {
				lines <- sc.Text()
			}
			close(lines)
		}()
		kill := time.After(time.Duration(300+rng.IntN(900)) * time.Millisecond)
	read:
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					break read
				}
				if id, ok := strings.CutPrefix(l, "ACK "); ok {
					acked = append(acked, id)
				}
			case <-kill:
				_ = cmd.Process.Signal(syscall.SIGKILL)
				kill = nil
			}
		}
		_ = cmd.Wait()
		if round%3 == 2 {
			emptyBranch(t, dir)
		}
	}
	if len(acked) == 0 {
		t.Fatal("the writer acknowledged nothing")
	}
	st := openAt(t, dir, remote)
	if err := st.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	fresh := salestest.OpenAt(t, remote)
	for _, id := range acked {
		if !hasCompany(st, id) {
			t.Fatalf("acknowledged write %s is missing from the clone (%d acknowledged)", id, len(acked))
		}
		if !hasCompany(fresh, id) {
			t.Fatalf("acknowledged write %s never reached the remote", id)
		}
	}
	t.Logf("%d acknowledged writes over 8 kills, all kept", len(acked))
}

// TestCrashWriter is the writer process of the crash test; it runs only
// when the crash test starts it.
func TestCrashWriter(t *testing.T) {
	dir := os.Getenv("STORE_CRASH_DIR")
	if dir == "" {
		t.Skip("run by TestNoAcknowledgedWriteIsLostWhenTheProcessIsKilled")
	}
	st := openAt(t, dir, gitstore.Remote{URL: os.Getenv("STORE_CRASH_REMOTE")})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go st.Run(ctx, time.Hour)
	round := os.Getenv("STORE_CRASH_ROUND")
	for i := 0; ; i++ {
		id := fmt.Sprintf("crash-%s-%04d", round, i)
		if err := putCompany(st, id); err != nil {
			fmt.Println("ERR", err)
			continue
		}
		fmt.Println("ACK " + id)
	}
}
