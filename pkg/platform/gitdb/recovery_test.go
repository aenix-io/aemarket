package gitdb_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

// tear leaves an object's file as a power loss without a sync does: its
// first bytes, then zeros.
func tear(t *testing.T, dir, hash string) {
	t.Helper()
	p := filepath.Join(dir, "objects", hash[:2], hash[2:])
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	clear(raw[2:])
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// objectOf is the hash of rev in a repository, e.g. "HEAD:items/a".
func objectOf(t *testing.T, dir, rev string) string {
	t.Helper()
	out, err := exec.Command("git", "-c", "safe.directory=*", "--git-dir="+dir, "rev-parse", "--verify", rev).Output()
	if err != nil {
		t.Fatalf("%s in %s: %v", rev, dir, err)
	}
	return strings.TrimSpace(string(out))
}

func mustPut(t *testing.T, db *testDB, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := db.put(id); err != nil {
			t.Fatal(err)
		}
	}
}

func mustSync(t *testing.T, db *testDB) {
	t.Helper()
	if err := db.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func mustHave(t *testing.T, db *testDB, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if !db.has(id) {
			t.Fatalf("%s is missing", id)
		}
	}
}

// clean fails unless both repositories pass git fsck.
func clean(t *testing.T, dirs ...string) {
	t.Helper()
	if err := fsck(dirs...); err != nil {
		t.Fatal(err)
	}
}

func away(t *testing.T, dir string) (back func()) {
	t.Helper()
	if err := os.Rename(dir, dir+".away"); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.Rename(dir+".away", dir); err != nil {
			t.Fatal(err)
		}
	}
}

// The data repository has what the clone lost: nothing is lost, whether it
// is read as files on the disk or fetched.
func TestADamagedHeadIsRepairedFromTheDataRepository(t *testing.T) {
	for _, scheme := range []string{"", "gate://"} {
		remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
		at := gitstore.Remote{URL: scheme + remote.URL}
		db := openDB(t, dir, at)
		mustPut(t, db, "a", "b")
		mustSync(t, db)
		for _, rev := range []string{"HEAD:items/b", "HEAD^{tree}", "HEAD"} {
			tear(t, dir, objectOf(t, dir, rev))
		}
		again := openDB(t, dir, at)
		r := again.Health().Recovery
		if again.Head() != db.Head() || r == nil || r.Head != r.Damaged {
			t.Fatalf("%q: at %s with %+v; want %s repaired", scheme, again.Head(), r, db.Head())
		}
		mustHave(t, again, "a", "b")
		mustPut(t, again, "c")
		mustSync(t, again)
		clean(t, dir, remote.URL)
		// The report stays with the damaged copy.
		if h := openDB(t, dir, at).Health(); h.Recovery == nil || !h.Degraded() || len(h.Problems()) != 1 {
			t.Fatalf("after another start: %+v", h)
		}
		if err := os.RemoveAll(r.Aside); err != nil {
			t.Fatal(err)
		}
		if h := openDB(t, dir, at).Health(); h.Degraded() {
			t.Fatalf("after the damaged copy was removed: %+v", h)
		}
	}
}

// With the data repository out of reach the clone goes back to an older
// state, even one behind what was pushed. When the repository answers
// again its newer state is taken, not overwritten, and what was written
// meanwhile goes on top.
func TestAnOlderStateIsNeverPushedOverAHealthyRepository(t *testing.T) {
	remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
	db := openDB(t, dir, remote)
	mustPut(t, db, "a", "b", "c")
	mustSync(t, db)
	pushed := db.Head()
	tear(t, dir, objectOf(t, dir, "HEAD:items/c"))
	tear(t, dir, objectOf(t, dir, "HEAD~1^{tree}"))
	back := away(t, remote.URL)
	again := openDB(t, dir, remote)
	mustHave(t, again, "a")
	if again.has("b") || again.has("c") || again.Health().Recovery == nil {
		t.Fatalf("b=%v c=%v %+v", again.has("b"), again.has("c"), again.Health())
	}
	mustPut(t, again, "new")
	if err := again.Sync(t.Context()); err == nil {
		t.Fatal("a sync without the data repository")
	}
	back()
	mustSync(t, again)
	mustHave(t, again, "a", "b", "c", "new")
	fresh := openFresh(t, remote)
	mustHave(t, fresh, "a", "b", "c", "new")
	found := false
	if err := fresh.Repo().Walk(fresh.Head(), func(c *object.Commit) (bool, error) {
		found = found || c.Hash == pushed
		return !found, nil
	}); err != nil || !found {
		t.Fatalf("the pushed %s is in the new history: %v, %v", pushed, found, err)
	}
	clean(t, dir, remote.URL)
}

// The newest commit is lost and was not pushed, and the data repository
// moved on: the older write that was not pushed either is kept and goes on
// top of the others'.
func TestARecoveryKeepsTheWritesThatWereNotPushed(t *testing.T) {
	remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
	db := openDB(t, dir, remote)
	other := openFresh(t, remote)
	mustPut(t, db, "mine", "torn")
	mustPut(t, other, "theirs")
	mustSync(t, other)
	tear(t, dir, objectOf(t, dir, "HEAD"))
	again := openDB(t, dir, remote)
	mustHave(t, again, "mine", "theirs")
	if r := again.Health().Recovery; r == nil || r.Complete {
		t.Fatalf("%+v; want the lost write admitted", r)
	}
	if again.has("torn") {
		t.Fatal("a write without its commit came back")
	}
	mustSync(t, again)
	mustHave(t, openFresh(t, remote), "mine", "theirs")
	clean(t, dir, remote.URL)
}

// A hole among the commits that were not pushed would stop every push. The
// current files are whole, so they are all kept, as one commit over the
// hole, be it a file, a tree or a commit.
func TestAHoleInTheUnpushedHistoryDoesNotStopTheSync(t *testing.T) {
	for _, rev := range []string{"HEAD~1^{tree}", "HEAD~1", "HEAD~2"} {
		t.Run(rev, func(t *testing.T) {
			remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
			db := openDB(t, dir, remote)
			mustPut(t, db, "pushed")
			mustSync(t, db)
			mustPut(t, db, "b", "c", "d")
			other := openFresh(t, remote)
			mustPut(t, other, "theirs")
			mustSync(t, other)
			tear(t, dir, objectOf(t, dir, rev))
			again := openDB(t, dir, remote)
			if r := again.Health().Recovery; r == nil || !r.Complete || r.Head == r.Damaged {
				t.Fatalf("%+v; want all the current files over the hole", r)
			}
			mustSync(t, again)
			for _, x := range []*testDB{again, openFresh(t, remote)} {
				mustHave(t, x, "pushed", "b", "c", "d", "theirs")
			}
			clean(t, dir, remote.URL)
		})
	}
}

// Both repositories are damaged, in different places: what either has is
// used.
func TestTheCloneIsRepairedFromADamagedDataRepository(t *testing.T) {
	remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
	db := openDB(t, dir, remote)
	mustPut(t, db, "a", "b")
	mustSync(t, db)
	other := openFresh(t, remote)
	mustPut(t, other, "theirs")
	mustSync(t, other)
	mustSync(t, db)
	mustPut(t, db, "last")
	// The data repository holds packs; a torn one loses some objects.
	for _, p := range packFiles(t, remote.URL, ".pack")[:1] {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		clear(raw[len(raw)/2 : len(raw)/2+8])
		if err := os.Chmod(p, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tear(t, dir, objectOf(t, dir, "HEAD:items/last"))
	again := openDB(t, dir, remote)
	mustHave(t, again, "a", "b", "theirs")
	if again.Health().Recovery == nil {
		t.Fatal("no recovery is reported")
	}
	if err := again.CheckHistory(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h := again.Health(); h.DamageCount == 0 || h.Damage[0].Where != gitdb.InRemote {
		t.Fatalf("the damage of the data repository is not reported: %+v", h)
	}
}

// A pack of the clone is damaged and nothing else has its objects: those
// that read are kept.
func TestADamagedPackGivesUpOnlyWhatIsDamaged(t *testing.T) {
	dir, remote, _ := packedClone(t)
	db := openDB(t, dir, remote)
	mustPut(t, db, "after")
	pack := packFiles(t, dir, ".pack")[0]
	raw, err := os.ReadFile(pack)
	if err != nil {
		t.Fatal(err)
	}
	// Most of the pack is the big file, the last commit before "after".
	clear(raw[len(raw)/2 : len(raw)/2+100])
	if err := os.Chmod(pack, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pack, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	back := away(t, remote.URL)
	again := openDB(t, dir, remote)
	if again.count() != 10 || again.has("after") {
		t.Fatalf("%d items, after=%v; want the ten before the big file", again.count(), again.has("after"))
	}
	clean(t, dir)
	back()
	mustSync(t, again)
	clean(t, dir, remote.URL)
}

// The power goes during the recovery itself.
func TestARecoveryThatWasInterruptedIsDoneAgainOrFinished(t *testing.T) {
	remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
	db := openDB(t, dir, remote)
	mustPut(t, db, "a", "b")
	mustSync(t, db)
	tear(t, dir, objectOf(t, dir, "HEAD"))
	// Before the repaired copy was finished.
	if err := os.MkdirAll(filepath.Join(dir+".recovering", "objects", "aa"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := openDB(t, dir, remote).Health().Recovery
	if r == nil {
		t.Fatal("no recovery")
	}
	// Between the two renames; the program may make the directory again.
	if err := os.Rename(dir, dir+".recovering"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	again := openDB(t, dir, remote)
	if got := again.Health().Recovery; got == nil || *got != *r || again.Head() != db.Head() {
		t.Fatalf("at %s with %+v; want the finished recovery", again.Head(), got)
	}
	mustHave(t, again, "a", "b")
	if _, err := os.Stat(dir + ".recovering"); !os.IsNotExist(err) {
		t.Fatalf("the copy is still there: %v", err)
	}
}

// A damaged object under a whole head does not stop the product; the check
// that Run makes after the start reports it, for either repository, and
// takes the report back once the object is restored.
func TestDamageInTheHistoryIsReported(t *testing.T) {
	remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
	db := openDB(t, dir, remote)
	mustPut(t, db, "a", "b", "c")
	mustSync(t, db)
	old := objectOf(t, dir, "HEAD~2^{tree}")
	p := filepath.Join(dir, "objects", old[:2], old[2:])
	good, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	tear(t, dir, old)
	again := openDB(t, dir, remote)
	if h := again.Health(); h.Recovery != nil {
		t.Fatalf("a whole head was replaced: %+v", h.Recovery)
	}
	run(t, again)
	eventually(t, 10*time.Second, "the damage is reported", func() bool { return again.Health().Degraded() })
	h := again.Health()
	if h.DamageCount != 1 || h.Damage[0].Object != old || h.Damage[0].Where != gitdb.InClone || h.CheckedAt.IsZero() {
		t.Fatalf("%+v; want the tree %s", h, old)
	}
	if err := os.WriteFile(p, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := again.CheckHistory(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h := again.Health(); h.Degraded() {
		t.Fatalf("after the repair: %+v", h)
	}
}

// One damaged loose object is reported and does not keep the others from
// being packed.
func TestADamagedLooseObjectDoesNotStopThePacking(t *testing.T) {
	remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
	db := openDB(t, dir, remote, func(o *gitdb.Options) { o.LooseThreshold = 5 })
	mustPut(t, db, "a", "b", "c")
	mustSync(t, db)
	old := objectOf(t, dir, "HEAD~2^{tree}")
	tear(t, dir, old)
	db = openDB(t, dir, remote, func(o *gitdb.Options) { o.LooseThreshold = 5 })
	if err := gitdb.Maintain(db.DB); err != nil {
		t.Fatal(err)
	}
	if n := gitdb.LooseObjects(dir); n != 1 {
		t.Fatalf("%d loose objects are left, want the damaged one", n)
	}
	if h := db.Health(); h.DamageCount != 1 || h.Damage[0].Object != old {
		t.Fatalf("%+v; want %s", h, old)
	}
	mustHave(t, openDB(t, dir, remote), "a", "b", "c")
}

// A write whose objects cannot be put on the disk is refused, the branch
// stays, and the next write takes the objects along.
func TestAWriteThatDoesNotReachTheDiskIsRefused(t *testing.T) {
	remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
	db := openDB(t, dir, remote)
	mustPut(t, db, "a")
	head := db.Head()
	pack := filepath.Join(dir, "objects", "pack")
	back := away(t, pack)
	if err := os.WriteFile(pack, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := db.put("b"); err == nil || db.Head() != head || db.has("b") {
		t.Fatalf("a write without a disk: %v, head %s, was %s", err, db.Head(), head)
	}
	if err := os.Remove(pack); err != nil {
		t.Fatal(err)
	}
	back()
	mustPut(t, db, "b")
	mustSync(t, db)
	mustHave(t, openFresh(t, remote), "a", "b")
	clean(t, dir, remote.URL)
}

// System git is told to sync what it writes in both repositories; what the
// operator set stays.
func TestSystemGitIsToldToSync(t *testing.T) {
	remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
	get := func(dir, key string) string {
		out, _ := exec.Command("git", "config", "--file", filepath.Join(dir, "config"), "--get-all", key).Output()
		return strings.TrimSpace(string(out))
	}
	if err := exec.Command("git", "config", "--file", filepath.Join(remote.URL, "config"), "receive.unpackLimit", "7").Run(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		openDB(t, dir, remote)
	}
	for _, x := range []struct{ dir, key, want string }{
		{dir, "core.fsync", "all"}, {remote.URL, "core.fsync", "all"},
		{dir, "receive.unpackLimit", "1"}, {remote.URL, "receive.unpackLimit", "7"}, {remote.URL, "core.bare", "true"},
	} {
		if got := get(x.dir, x.key); got != x.want {
			t.Errorf("%s in %s is %q, want %q", x.key, x.dir, got, x.want)
		}
	}
}

// Packs past the threshold are merged by git into one, and nothing is lost.
func TestPacksAreMerged(t *testing.T) {
	remote, dir := bareRemote(t), filepath.Join(t.TempDir(), "clone")
	db := openDB(t, dir, remote, func(o *gitdb.Options) { o.LooseThreshold, o.PackThreshold = 1, 3 })
	for _, id := range []string{"a", "b", "c", "d"} {
		mustPut(t, db, id)
		mustSync(t, db)
		if err := gitdb.Maintain(db.DB); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(packFiles(t, dir, ".pack")); n >= 3 {
		t.Fatalf("%d packs are left", n)
	}
	mustPut(t, db, "e")
	mustSync(t, db)
	mustHave(t, openDB(t, dir, remote), "a", "b", "c", "d", "e")
	if err := db.CheckHistory(context.Background()); err != nil || db.Health().Degraded() {
		t.Fatalf("%v %+v", err, db.Health())
	}
	clean(t, dir, remote.URL)
}
