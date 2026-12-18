package gitdb_test

import (
	"errors"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

// An empty remote gets the Init files as its first commit; every Commit
// is "<Name>: <summary>" by its actor, and History, FileAt and Version
// read them back.
func TestCommitHistoryAndVersion(t *testing.T) {
	remote := bareRemote(t)
	db := openFresh(t, remote)
	if db.Head().IsZero() {
		t.Fatal("the empty remote got no first commit")
	}
	if err := db.put("a"); err != nil {
		t.Fatal(err)
	}
	var commits []gitdb.Commit
	if err := db.History(func(c gitdb.Commit) (bool, error) { commits = append(commits, c); return true, nil }); err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || commits[0].Summary != "test: add a" || commits[0].Actor != "t" || commits[0].Parent != commits[1].Hash ||
		commits[1].Summary != "test: start the test repository" || commits[0].When.IsZero() {
		t.Fatalf("history: %+v", commits)
	}
	if ps, err := commits[0].Paths(); err != nil || len(ps) != 1 || ps[0] != "items/a" {
		t.Fatalf("paths %v %v", ps, err)
	}
	raw, ok, err := db.FileAt(commits[0].Hash, "items/a")
	if !ok || err != nil || string(raw) != "a\n" {
		t.Fatalf("file at: %q %v %v", raw, ok, err)
	}
	if _, ok, err := db.FileAt(commits[1].Hash, "items/a"); ok || err != nil {
		t.Fatalf("the item before it was added: %v %v", ok, err)
	}
	v := map[string]string{"name": "Acme"}
	enc, _ := yaml.Marshal(v)
	if got, want := gitdb.Version(v), plumbing.ComputeHash(plumbing.BlobObject, enc).String(); got != want {
		t.Fatalf("version %s, want the blob hash %s", got, want)
	}
}

// Locked holds the write lock for a read-modify-write: a failed build
// commits nothing, and CommitHeld inside it commits and mirrors.
func TestLockedReadModifyWrite(t *testing.T) {
	db := openFresh(t, bareRemote(t))
	head := db.Head()
	boom := errors.New("refused")
	if err := db.Locked(func() error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("locked: %v", err)
	}
	if db.Head() != head {
		t.Fatal("a refused build committed")
	}
	mirrored := false
	err := db.Locked(func() error {
		if db.has("b") {
			return errors.New("already there")
		}
		return db.CommitHeld("t", "add b", []gitstore.FileWrite{{Path: "items/b", Data: []byte("b\n")}}, func() { mirrored = true })
	})
	if err != nil || !mirrored || db.Head() == head {
		t.Fatalf("commit held: %v mirrored=%v", err, mirrored)
	}
	head = db.Head()
	ran := false
	if err := db.Commit("t", "nothing", nil, func() { ran = true }); err != nil || !ran || db.Head() != head {
		t.Fatalf("no files: %v ran=%v moved=%v", err, ran, db.Head() != head)
	}
}

// Load runs again after a sync brought commits from the remote.
func TestSyncReloadsWhatOthersWrote(t *testing.T) {
	remote := bareRemote(t)
	mine, theirs := openFresh(t, remote), openFresh(t, remote)
	if err := theirs.put("theirs"); err != nil {
		t.Fatal(err)
	}
	if err := theirs.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := mine.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !mine.has("theirs") || mine.Err() != nil {
		t.Fatalf("the other writer's item was not loaded (err %v)", mine.Err())
	}
}
