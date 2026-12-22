package gitdb_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

// readRef is the hash in a ref file, failing the test when the file holds
// none: the state a write torn by a crash leaves.
func readRef(t *testing.T, dir, name string) plumbing.Hash {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	s := strings.TrimSpace(string(raw))
	if !plumbing.IsHash(s) {
		t.Fatalf("ref %s in %s holds %q, not a hash", name, dir, s)
	}
	return plumbing.NewHash(s)
}

// A process killed while it writes a ref, after the new content is on disk
// and before it replaces the ref, leaves the ref at its old hash: for the
// data repository a push was writing (the CI failure "gitstore: fetch: ref
// file is empty"), and for the clone's branch a commit was writing.
func TestAProcessKilledWhileWritingARefLeavesItReadable(t *testing.T) {
	if testing.Short() {
		t.Skip("kills a child process")
	}
	for _, where := range []string{"remote", "clone"} {
		t.Run(where, func(t *testing.T) {
			remote := bareRemote(t)
			dir := filepath.Join(t.TempDir(), "clone")
			st := openDB(t, dir, remote)
			if err := putCompany(st, "a"); err != nil {
				t.Fatal(err)
			}
			if err := st.Sync(context.Background()); err != nil {
				t.Fatal(err)
			}
			head := st.Head()
			killed := dir
			if where == "remote" {
				killed = remote.URL
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestRefWriteKiller$")
			cmd.Env = append(os.Environ(), "REF_KILL_CLONE="+dir, "REF_KILL_REMOTE="+remote.URL, "REF_KILL_IN="+killed)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !asExit(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("the writer was not killed mid-write: %v\n%s", err, out)
			}
			if got := readRef(t, remote.URL, "refs/heads/main"); got != head {
				t.Fatalf("remote branch at %s, want the last pushed %s", got, head)
			}
			if where == "clone" {
				if got := readRef(t, dir, "refs/heads/main"); got != head {
					t.Fatalf("clone branch at %s, want %s", got, head)
				}
			}
			again := openDB(t, dir, remote)
			if err := again.Sync(context.Background()); err != nil {
				t.Fatalf("sync after the kill: %v", err)
			}
			fresh := openFresh(t, remote)
			if !hasCompany(fresh, "a") {
				t.Fatal("the pushed write was lost")
			}
			if where == "remote" && !hasCompany(fresh, "b") {
				t.Fatal("the acknowledged write b was not pushed after the restart")
			}
			if temps, _ := filepath.Glob(filepath.Join(dir, "gitdb-ref-*")); len(temps) > 0 {
				t.Fatalf("the clone keeps temporary ref files: %v", temps)
			}
		})
	}
}

func asExit(err error, target **exec.ExitError) bool {
	e, ok := err.(*exec.ExitError) //nolint:errorlint // exec returns it unwrapped
	*target = e
	return ok
}

// TestRefWriteKiller is the child of the test above: it commits "b" to the
// clone and kills itself at the first write of refs/heads/main in the
// directory REF_KILL_IN, between the synced temporary file and the rename.
func TestRefWriteKiller(t *testing.T) {
	dir := os.Getenv("REF_KILL_CLONE")
	if dir == "" {
		t.Skip("run by TestAProcessKilledWhileWritingARefLeavesItReadable")
	}
	in := os.Getenv("REF_KILL_IN")
	gitdb.SetBeforeRefRename(func(d, name string) {
		if d == in && name == "refs/heads/main" {
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
			select {}
		}
	})
	st := openDB(t, dir, gitstore.Remote{URL: os.Getenv("REF_KILL_REMOTE")})
	if err := putCompany(st, "b"); err != nil {
		t.Fatal(err)
	}
	if err := st.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Fatal("no write of refs/heads/main was killed")
}
