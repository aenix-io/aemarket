package pdimport

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// fakeHistory is a linear history, newest first, with each commit's
// changed files and the files at each commit.
type fakeHistory struct {
	commits []Commit
	files   map[string]map[string]string // commit → path → content
}

func (h fakeHistory) Commits(fn func(Commit) (bool, error)) error {
	for _, c := range h.commits {
		if more, err := fn(c); err != nil || !more {
			return err
		}
	}
	return nil
}

func (h fakeHistory) FileAt(hash, p string) ([]byte, bool, error) {
	v, ok := h.files[hash][p]
	return []byte(v), ok, nil
}

func commit(hash, parent, summary string, paths ...string) Commit {
	return Commit{Hash: hash, Parent: parent, Summary: summary, Paths: func() ([]string, error) { return paths, nil }}
}

func TestPlanUndo(t *testing.T) {
	h := fakeHistory{
		commits: []Commit{
			commit("c6", "c5", "sales: edit deal", "deals/D2.yaml"),
			commit("c5", "c4", "sales: "+CommitSummary("R2", "2 deals and leads"), "deals/D1.yaml", "deals/D2.yaml"),
			commit("c4", "c3", "sales: "+CommitSummary("R2", "1 files"), "files/2026/05/F1.yaml"),
			commit("c3", "c2", "sales: add touch", "touches/T.yaml"),
			commit("c2", "c1", "sales: import from Pipedrive: 1 deals and leads", "deals/D0.yaml"),
			commit("c1", "", "sales: start"),
		},
		files: map[string]map[string]string{
			"c4": {"deals/D1.yaml": "title: before\n"},
			"c6": {"files/2026/05/F1.yaml": "name: a\nsha256: abc\n"},
		},
	}
	u, err := PlanUndo(h, "")
	if err != nil {
		t.Fatal(err)
	}
	if u.Run != "R2" || len(u.Commits) != 2 {
		t.Fatalf("the latest run: %+v", u)
	}
	want := []Restore{{Path: "deals/D1.yaml", Data: []byte("title: before\n")}, {Path: "files/2026/05/F1.yaml", Data: []byte{}, Delete: true}}
	if !reflect.DeepEqual(u.Restore, want) {
		t.Errorf("restore: %+v", u.Restore)
	}
	if !reflect.DeepEqual(u.Blocked, []Blocked{{Path: "deals/D2.yaml", By: "sales: edit deal"}}) {
		t.Errorf("blocked: %+v", u.Blocked)
	}
	if !reflect.DeepEqual(u.Blobs, []string{"abc"}) {
		t.Errorf("blobs: %v", u.Blobs)
	}
	if txt := u.Text(); !strings.Contains(txt, "Not undone, changed after the import (1)") || !strings.Contains(txt, "Files to remove (created by the import): 1") {
		t.Error(txt)
	}

	// A run before runs were named is a block of import commits; once
	// undone, the next undo takes the one before.
	h.commits = append([]Commit{commit("c7", "c6", "sales: "+UndoSummary("R2", 2), "deals/D1.yaml")}, h.commits...)
	u, err = PlanUndo(h, "")
	if err != nil || u.Run != "legacy-c2" || len(u.Commits) != 1 {
		t.Fatalf("legacy run: %+v %v", u, err)
	}
	if _, err := PlanUndo(h, "R2"); err == nil || !strings.Contains(err.Error(), "undone already") {
		t.Errorf("undoing a run twice: %v", err)
	}
	if _, err := PlanUndo(h, "nope"); err == nil {
		t.Error("an unknown run")
	}
	// A run whose first commit has no parent in this clone cannot be undone.
	h.commits[5] = commit("c2", "", "sales: import from Pipedrive: 1 deals and leads", "deals/D0.yaml")
	if _, err := PlanUndo(h, "legacy-c2"); err == nil {
		t.Error("a shallow history: no error")
	}
	if _, err := PlanUndo(fakeHistory{commits: []Commit{commit("x", "", "sales: start")}}, ""); !errors.Is(err, ErrNoRun) {
		t.Errorf("nothing to undo: %v", err)
	}
}
