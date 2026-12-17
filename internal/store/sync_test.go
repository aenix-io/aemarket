package store_test

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/plumbing/transport/server"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// gate is a remote transport the tests can hold or fail: the "gate://"
// protocol serves a bare repository on disk like the file protocol, except
// that a push (receive-pack) waits while the gate is closed and fails
// while it is set to fail.
type gate struct {
	mu       sync.Mutex
	open     chan struct{} // closed while the gate is open
	fail     error
	receives atomic.Int64 // pushes that reached the remote
	attempts atomic.Int64 // pushes tried, including failed and held ones
}

var theGate = newGate()

func newGate() *gate {
	g := &gate{open: make(chan struct{})}
	close(g.open)
	return g
}

func init() { client.InstallProtocol("gate", theGate) }

// reset opens the gate and clears its failure and counters.
func (g *gate) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-g.open:
	default:
		close(g.open)
	}
	g.fail = nil
	g.receives.Store(0)
	g.attempts.Store(0)
}

func (g *gate) hold() {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-g.open:
		g.open = make(chan struct{})
	default:
	}
}

func (g *gate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-g.open:
	default:
		close(g.open)
	}
}

func (g *gate) setFail(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fail = err
}

func (g *gate) state() (chan struct{}, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.open, g.fail
}

func fileEndpoint(ep *transport.Endpoint) *transport.Endpoint {
	cp := *ep
	cp.Protocol = "file"
	return &cp
}

func (g *gate) NewUploadPackSession(ep *transport.Endpoint, auth transport.AuthMethod) (transport.UploadPackSession, error) {
	return server.DefaultServer.NewUploadPackSession(fileEndpoint(ep), auth)
}

func (g *gate) NewReceivePackSession(ep *transport.Endpoint, auth transport.AuthMethod) (transport.ReceivePackSession, error) {
	s, err := server.DefaultServer.NewReceivePackSession(fileEndpoint(ep), auth)
	if err != nil {
		return nil, err
	}
	return &gatedPush{ReceivePackSession: s, g: g}, nil
}

type gatedPush struct {
	transport.ReceivePackSession
	g *gate
}

func (p *gatedPush) ReceivePack(ctx context.Context, req *packp.ReferenceUpdateRequest) (*packp.ReportStatus, error) {
	p.g.attempts.Add(1)
	open, _ := p.g.state()
	select {
	case <-open:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if _, fail := p.g.state(); fail != nil {
		return nil, fail
	}
	p.g.receives.Add(1)
	return p.ReceivePackSession.ReceivePack(ctx, req)
}

// gated is a store over a fresh bare remote reached through the gate, and
// the remote's directory.
func gated(t *testing.T) (*store.Store, string, string) {
	t.Helper()
	theGate.reset()
	t.Cleanup(theGate.reset)
	remote := salestest.BareRemote(t)
	dir := filepath.Join(t.TempDir(), "clone")
	st := openAt(t, dir, gitstore.Remote{URL: "gate://" + remote.URL})
	return st, dir, remote.URL
}

func openAt(t *testing.T, dir string, remote gitstore.Remote) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), dir, remote,
		gitstore.Options{Committer: gitstore.Identity{Name: "t", Email: "t@test"}}, nil)
	if err != nil {
		t.Fatalf("open %s: %v", dir, err)
	}
	return st
}

func remoteHead(t *testing.T, dir string) plumbing.Hash {
	t.Helper()
	r, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := r.Reference(plumbing.NewBranchReferenceName("main"), true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		// Nothing was pushed yet: the gate may close before the first push.
		return plumbing.ZeroHash
	}
	if err != nil {
		t.Fatal(err)
	}
	return ref.Hash()
}

func putCompany(st *store.Store, id string) error {
	return st.Apply("t", "add "+id, store.Change{Companies: []model.Company{{ID: id, Name: id}}})
}

func eventually(t *testing.T, within time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("not within %s: %s", within, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func run(t *testing.T, st *store.Store) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); st.Run(ctx, time.Hour) }()
	var once sync.Once
	stop = func() { once.Do(func() { cancel(); <-done }) }
	t.Cleanup(stop)
	return stop
}

func hasCompany(st *store.Store, id string) bool {
	for _, c := range st.Data().Companies {
		if c.ID == id {
			return true
		}
	}
	return false
}

// A write is acknowledged once it is committed to the clone; it does not
// wait for the push, which happens in the background — here held at the
// remote — and the writes made meanwhile go out together.
func TestWritesDoNotWaitForThePushAndAreCoalesced(t *testing.T) {
	st, _, remote := gated(t)
	run(t, st)
	theGate.hold()
	for i := range 20 {
		start := time.Now()
		if err := putCompany(st, fmt.Sprintf("c%02d", i)); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("write %d took %s while the push was held", i, d)
		}
	}
	if remoteHead(t, remote) == st.Head() {
		t.Fatal("the remote has the writes although every push was held")
	}
	theGate.release()
	eventually(t, 10*time.Second, "the held writes reach the remote", func() bool { return remoteHead(t, remote) == st.Head() })
	// One push was in flight when the gate closed; the 20 writes behind it
	// go out in one or two more, not twenty.
	if n := st.Pushes(); n > 4 {
		t.Fatalf("%d pushes for 20 writes; they should be coalesced", n)
	}
}

// After a failed push the rounds back off instead of retrying at once; a
// write during the backoff does not start a round; the error is reported
// until a push succeeds.
func TestFailedPushesBackOffAndRecover(t *testing.T) {
	st, _, remote := gated(t)
	st.SetBackoff(20*time.Millisecond, 80*time.Millisecond)
	theGate.setFail(errors.New("remote down"))
	run(t, st)
	if err := putCompany(st, "a"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)
	for i := range 10 { // writes during the backoff wait for its timer
		if err := putCompany(st, fmt.Sprintf("b%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	// 20+40+80+80… ms: about 10 rounds in 700 ms, never hundreds.
	if n := theGate.attempts.Load(); n < 3 || n > 20 {
		t.Fatalf("%d push attempts in 700 ms; want a backed-off handful", n)
	}
	if st.Err() == nil {
		t.Fatal("the failing push is not reported")
	}
	theGate.setFail(nil)
	eventually(t, 5*time.Second, "the writes are pushed once the remote is back", func() bool { return remoteHead(t, remote) == st.Head() })
	eventually(t, time.Second, "the error clears", func() bool { return st.Err() == nil })
}

// When the server stops, Run makes one last push.
func TestRunPushesWhenItStops(t *testing.T) {
	st, _, remote := gated(t)
	st.SetBackoff(time.Hour, time.Hour)
	theGate.setFail(errors.New("remote down"))
	stop := run(t, st)
	if err := putCompany(st, "a"); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the first push fails", func() bool { return st.Err() != nil })
	theGate.setFail(nil)
	stop()
	if remoteHead(t, remote) != st.Head() {
		t.Fatal("the last push on stop did not happen")
	}
}

// Commits acknowledged but not pushed before a stop are pushed on the next
// start.
func TestStartPushesWhatWasNotPushed(t *testing.T) {
	st, dir, remote := gated(t)
	theGate.setFail(errors.New("remote down"))
	for _, id := range []string{"a", "b", "c"} {
		if err := putCompany(st, id); err != nil {
			t.Fatal(err)
		}
	}
	head := st.Head()
	theGate.setFail(nil)
	again := openAt(t, dir, gitstore.Remote{URL: "gate://" + remote})
	if again.Head() != head || remoteHead(t, remote) != head {
		t.Fatalf("head %s, remote %s; want both at %s", again.Head(), remoteHead(t, remote), head)
	}
}

// Once loose objects pass the threshold, the sync packs them after a push
// — in process, without the git program — and the data stays readable,
// writable and pushable, also with writes running meanwhile.
func TestLooseObjectsArePackedInProcess(t *testing.T) {
	t.Setenv("PATH", "")
	st, dir, remote := gated(t)
	st.SetPackThresholds(60, 1000)
	run(t, st)
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 15 {
				if err := putCompany(st, fmt.Sprintf("w%d-%02d", w, i)); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	eventually(t, 10*time.Second, "the loose objects are packed", func() bool { return st.Repacks() > 0 })
	if err := putCompany(st, "after"); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the remote catches up", func() bool { return remoteHead(t, remote) == st.Head() })
	if n := store.LooseObjects(dir); n >= 60 {
		t.Fatalf("%d loose objects left after packing", n)
	}
	fresh := salestest.OpenAt(t, gitstore.Remote{URL: remote})
	if got := len(fresh.Data().Companies); got != 61 {
		t.Fatalf("a fresh clone reads %d companies, want 61", got)
	}
	// The clone itself reads every record from its packs after a restart.
	reopened := openAt(t, dir, gitstore.Remote{URL: remote})
	if got := len(reopened.Data().Companies); got != 61 {
		t.Fatalf("the reopened clone reads %d companies, want 61", got)
	}
}

// An outside git repack -a -d (the deployment's sidecar) deletes the packs
// go-git indexed; pushes that fail on it are retried and catch up.
func TestPushesCatchUpAfterOutsideRepacks(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git program to repack with")
	}
	st, dir, remote := gated(t)
	st.SetBackoff(10*time.Millisecond, 50*time.Millisecond)
	run(t, st)
	stop := make(chan struct{})
	repacked := make(chan int)
	go func() {
		n := 0
		defer func() { repacked <- n }()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if out, err := exec.Command(gitBin, "-c", "safe.directory=*", "-C", dir, "repack", "-a", "-d", "-q").CombinedOutput(); err == nil {
				n++
			} else if !strings.Contains(string(out), "lock") {
				t.Logf("repack: %v: %s", err, out)
			}
		}
	}()
	for i := range 40 {
		if err := putCompany(st, fmt.Sprintf("r%02d", i)); err != nil {
			t.Fatalf("write %d during the repacks: %v", i, err)
		}
	}
	close(stop)
	if n := <-repacked; n == 0 {
		t.Fatal("no repack ran during the writes")
	}
	eventually(t, 15*time.Second, "the pushes catch up after the repacks", func() bool { return remoteHead(t, remote) == st.Head() })
}
