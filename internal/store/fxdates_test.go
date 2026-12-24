package store

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/memory"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

func newRand(seed int64) *rand.Rand { return rand.New(rand.NewSource(seed)) }

// history is a line of commits whose settings file holds the given
// contents, one a day from 2026-01-01; "" is a commit without the file.
// Reads of commits are counted.
type history struct {
	storer.EncodedObjectStorer
	t       testing.TB
	commits []plumbing.Hash
	read    int
	fail    plumbing.Hash
}

func newHistory(t testing.TB) *history {
	return &history{EncodedObjectStorer: memory.NewStorage(), t: t}
}

func (h *history) EncodedObject(t plumbing.ObjectType, id plumbing.Hash) (plumbing.EncodedObject, error) {
	if t == plumbing.CommitObject {
		h.read++
	}
	if id == h.fail {
		return nil, os.ErrPermission
	}
	return h.EncodedObjectStorer.EncodedObject(t, id)
}

func (h *history) put(x interface {
	Encode(plumbing.EncodedObject) error
}) plumbing.Hash {
	h.t.Helper()
	o := h.NewEncodedObject()
	if err := x.Encode(o); err != nil {
		h.t.Fatal(err)
	}
	id, err := h.SetEncodedObject(o)
	if err != nil {
		h.t.Fatal(err)
	}
	return id
}

func blobOf(content string) plumbing.Hash {
	return plumbing.ComputeHash(plumbing.BlobObject, []byte(content))
}

// commit adds commits on top of the commit at index from (-1 for a root).
func (h *history) commit(from int, contents ...string) {
	h.t.Helper()
	for _, content := range contents {
		n := len(h.commits)
		// The other file makes every commit's tree its own.
		tr := &object.Tree{Entries: []object.TreeEntry{{Name: "n", Mode: filemode.Regular, Hash: blobOf(fmt.Sprint(n))}}}
		if content != "" {
			tr.Entries = append(tr.Entries, object.TreeEntry{Name: settingsPath, Mode: filemode.Regular, Hash: blobOf(content)})
		}
		who := object.Signature{Name: "t", Email: "t@test", When: time.Date(2026, 1, 1+n, 12, 0, 0, 0, time.UTC)}
		c := &object.Commit{Author: who, Committer: who, Message: "m", TreeHash: h.put(tr)}
		if from >= 0 {
			c.ParentHashes = []plumbing.Hash{h.commits[from]}
		}
		h.commits = append(h.commits, h.put(c))
		from = n
	}
}

func (h *history) day(at int, content string, known *settingsRun) (string, *settingsRun, int) {
	h.t.Helper()
	c, err := object.GetCommit(h, h.commits[at])
	if err != nil {
		h.t.Fatal(err)
	}
	h.read = 0
	day, run := settingsDay(c, blobOf(content), known)
	return day, run, h.read
}

func repeat(content string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = content
	}
	return out
}

// With a run kept, the day is the one a whole walk finds, and only the
// commits made since the run are read.
func TestTheSettingsDayReadsOnlyTheNewCommits(t *testing.T) {
	h := newHistory(t)
	h.commit(-1, "", "a", "b", "b")
	h.commit(3, repeat("b", 300)...)
	day, run, read := h.day(303, "b", nil)
	if day != "2026-01-03" || run == nil || read != 302 {
		t.Fatalf("the whole walk: %s, %+v, %d commits read", day, run, read)
	}
	h.commit(303, repeat("b", 10)...)
	day, run, read = h.day(313, "b", run)
	if day != "2026-01-03" || read != 10 {
		t.Fatalf("with the run: %s, %d commits read, want 10", day, read)
	}
	if day, _, read = h.day(313, "b", run); day != "2026-01-03" || read != 0 {
		t.Fatalf("again at the same head: %s, %d commits read", day, read)
	}
}

// A run never gives another day than the whole walk does.
func TestAStaleSettingsRunIsNotUsed(t *testing.T) {
	h := newHistory(t)
	h.commit(-1, "a", "a", "a")
	_, run, _ := h.day(2, "a", nil)
	check := func(what string, at int, content, want string) {
		t.Helper()
		whole, _, _ := h.day(at, content, nil)
		got, _, _ := h.day(at, content, run)
		if whole != want || got != want {
			t.Errorf("%s: %s with the run, %s without, want %s", what, got, whole, want)
		}
	}
	h.commit(2, "b", "b") // 3, 4
	check("another content", 4, "b", "2026-01-04")
	h.commit(4, "a", "a") // 5, 6
	check("back to the first content", 6, "a", "2026-01-06")
	h.commit(1, "a", "a") // 7, 8: the run's head is not on this line
	check("a replay left the run's head behind", 8, "a", "2026-01-01")
	h.commit(-1, "a") // 9
	check("another repository", 9, "a", "2026-01-10")
}

// The run remembers earlier heads: a replay rewrites only the newest.
func TestASettingsRunOutlivesAReplay(t *testing.T) {
	h := newHistory(t)
	h.commit(-1, repeat("a", 50)...)
	_, run, _ := h.day(40, "a", nil)
	_, run, _ = h.day(49, "a", run)
	h.commit(45, "a") // 50, on top of 45
	if day, _, read := h.day(50, "a", run); day != "2026-01-01" || read != 6 {
		t.Fatalf("%s, %d commits read, want 6", day, read)
	}
	for range 3 * settingsRunHeads {
		h.commit(len(h.commits)-1, "a")
		_, run, _ = h.day(len(h.commits)-1, "a", run)
	}
	if len(run.Heads) != settingsRunHeads {
		t.Fatalf("%d heads kept, want %d", len(run.Heads), settingsRunHeads)
	}
}

// A commit that does not read ends the walk early; what it found so far is
// not kept, or it would stay wrong for good.
func TestABrokenWalkIsNotKept(t *testing.T) {
	h := newHistory(t)
	h.commit(-1, repeat("a", 10)...)
	h.fail = h.commits[4]
	if day, run, _ := h.day(9, "a", nil); day != "2026-01-06" || run != nil {
		t.Fatalf("%s, %+v", day, run)
	}
}

// The store keeps the run next to the clone: a restart does not read the
// history again, a lost or torn file only costs the walk, and long-running
// servers move it along.
func TestTheSettingsRunIsKeptWithTheClone(t *testing.T) {
	s := openTemp(t)
	dir := s.repo.Dir()
	file := filepath.Join(dir, settingsRunFile)
	today := time.Now().UTC().Format(time.DateOnly)
	first := readSettingsRun(dir)
	if first == nil || first.Day != today || s.Data().Settings.FXDates["EUR"] != today {
		t.Fatalf("after the first start: %+v, %v", first, s.Data().Settings.FXDates)
	}
	put := func() {
		t.Helper()
		if err := s.Apply("t", "add", Change{Companies: []model.Company{{ID: fmt.Sprint(time.Now().UnixNano()), Name: "x"}}}); err != nil {
			t.Fatal(err)
		}
	}
	for range settingsRunWrites {
		put()
	}
	if r := readSettingsRun(dir); r == nil || r.Heads[0] != s.Head().String() || r.Day != today {
		t.Fatalf("after %d writes: %+v; the head is %s", settingsRunWrites, r, s.Head())
	}
	// The day comes from the file: a forged one shows.
	r := readSettingsRun(dir)
	r.Day = "2001-02-03"
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	if l, err := load(s.repo, readSettingsRun(dir)); err != nil || l.data.Settings.FXDates["EUR"] != "2001-02-03" {
		t.Fatalf("the file is not used: %v", err)
	}
	for _, torn := range []string{"", "{", `{"blob":"x","day":"soon"}`} {
		if err := os.WriteFile(file, []byte(torn), 0o600); err != nil {
			t.Fatal(err)
		}
		if l, err := load(s.repo, readSettingsRun(dir)); err != nil || l.data.Settings.FXDates["EUR"] != today {
			t.Fatalf("with the file %q: %v", torn, err)
		}
	}
	// Settings saved with their days need no history.
	st := s.Data().Settings
	if err := s.Apply("t", "settings", Change{Settings: &st}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Reload(); err != nil {
		t.Fatal(err)
	}
	if s.fxRun != nil || s.Data().Settings.FXDates["EUR"] != today {
		t.Fatalf("after a save: %+v", s.fxRun)
	}
}
