package pdimport

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
)

// An import run writes one commit per object kind, each summary naming the
// run: "sales: import from Pipedrive (run 20261217T101500Z): 398 deals and
// leads". Undoing a run puts every file those commits changed back as it
// was before the run, in one commit; a file a later commit changed as
// well is not undone, so nothing done in aemarket after the import is
// lost.

// CommitSummary is the summary of an import commit of a run.
func CommitSummary(run, what string) string {
	return fmt.Sprintf("import from Pipedrive (run %s): %s", run, what)
}

// UndoSummary is the summary of the commit that undoes a run.
func UndoSummary(run string, n int) string {
	return fmt.Sprintf("undo import from Pipedrive (run %s): %d files", run, n)
}

var (
	importRe = regexp.MustCompile(`^(?:sales: )?import from Pipedrive(?: \(run ([^)]+)\))?: `)
	undoRe   = regexp.MustCompile(`^(?:sales: )?undo import from Pipedrive \(run ([^)]+)\): `)
)

// Commit is one commit of the data repository, as an undo reads it.
type Commit struct {
	Hash    string
	Parent  string // "" for a root or the edge of a shallow clone
	Summary string
	// Paths lists the files the commit changed against its parent.
	Paths func() ([]string, error)
}

// History is the data repository as an undo reads it.
type History interface {
	// Commits visits the commits from the head back, newest first.
	Commits(fn func(Commit) (bool, error)) error
	// FileAt reads a file at a commit; ok is false when it was not there.
	FileAt(hash, path string) (data []byte, ok bool, err error)
}

// Restore is one file put back: its content before the run, or removed
// when the run created it.
type Restore struct {
	Path   string
	Data   []byte
	Delete bool
}

// Blocked is a file of the run a later commit changed too.
type Blocked struct {
	Path string
	// By is the summary of the latest commit that changed it after the
	// import.
	By string
}

// Undo is what undoing a run does.
type Undo struct {
	Run     string
	Commits []string // the run's commit summaries, newest first
	Restore []Restore
	Blocked []Blocked
	// Blobs are the file hashes of the file records the undo removes: the
	// bytes can go once no record points at them.
	Blobs []string
}

// ErrNoRun is an undo with no import run to undo.
var ErrNoRun = errors.New("no import from Pipedrive to undo")

type runCommit struct {
	Commit
	run string
}

// PlanUndo plans the undo of an import run: run names it, "" is the
// latest run not undone yet. Runs made before commits named their run are
// told apart as each block of consecutive import commits, named
// "legacy-<commit>".
func PlanUndo(h History, run string) (Undo, error) {
	var all []runCommit
	undone := map[string]bool{}
	block := ""
	err := h.Commits(func(c Commit) (bool, error) {
		rc := runCommit{Commit: c}
		switch m := importRe.FindStringSubmatch(c.Summary); {
		case m != nil && m[1] != "":
			rc.run, block = m[1], ""
		case m != nil:
			if block == "" {
				block = "legacy-" + short(c.Hash)
			}
			rc.run = block
		default:
			block = ""
			if u := undoRe.FindStringSubmatch(c.Summary); u != nil {
				undone[u[1]] = true
			}
		}
		all = append(all, rc)
		return true, nil
	})
	if err != nil {
		return Undo{}, err
	}
	if run == "" {
		for _, c := range all {
			if c.run != "" && !undone[c.run] {
				run = c.run
				break
			}
		}
		if run == "" {
			return Undo{}, ErrNoRun
		}
	} else if undone[run] {
		return Undo{}, fmt.Errorf("the import run %s is undone already", run)
	}
	u := Undo{Run: run}
	oldest := -1
	for i, c := range all {
		if c.run == run {
			oldest = i
			u.Commits = append(u.Commits, c.Summary)
		}
	}
	if oldest < 0 {
		return u, fmt.Errorf("no import run %s in the history", run)
	}
	// What the commits after the run's first one changed, other than the
	// run's own: the newest such commit per file.
	later := map[string]string{}
	for i := oldest - 1; i >= 0; i-- { // oldest to newest, so the newest wins
		if all[i].run == run {
			continue
		}
		ps, err := all[i].Paths()
		if err != nil {
			return u, err
		}
		for _, p := range ps {
			later[p] = all[i].Summary
		}
	}
	// Each file goes back to how it was before the first run commit that
	// changed it.
	before := map[string]string{}
	for i := oldest; i >= 0; i-- {
		c := all[i]
		if c.run != run {
			continue
		}
		if c.Parent == "" {
			return u, fmt.Errorf("the history of this clone does not reach before the import run %s", run)
		}
		ps, err := c.Paths()
		if err != nil {
			return u, err
		}
		for _, p := range ps {
			if _, seen := before[p]; !seen {
				before[p] = c.Parent
			}
		}
	}
	head := all[0].Hash
	paths := make([]string, 0, len(before))
	for p := range before {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if by, ok := later[p]; ok {
			u.Blocked = append(u.Blocked, Blocked{Path: p, By: by})
			continue
		}
		data, ok, err := h.FileAt(before[p], p)
		if err != nil {
			return u, err
		}
		u.Restore = append(u.Restore, Restore{Path: p, Data: data, Delete: !ok})
		if !ok && strings.HasPrefix(p, syncFile+"/") {
			if cur, ok, err := h.FileAt(head, p); err == nil && ok {
				var f struct {
					SHA256 string `yaml:"sha256"`
				}
				if yamlsafe.Unmarshal(cur, &f) == nil && f.SHA256 != "" {
					u.Blobs = append(u.Blobs, f.SHA256)
				}
			}
		}
	}
	return u, nil
}

func short(h string) string {
	if len(h) > 10 {
		return h[:10]
	}
	return h
}

// Text is the undo's report.
func (u Undo) Text() string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	p("Undo of the Pipedrive import run %s (%d commits):", u.Run, len(u.Commits))
	for _, c := range u.Commits {
		p("  %s", c)
	}
	restored, removed := 0, 0
	for _, r := range u.Restore {
		if r.Delete {
			removed++
		} else {
			restored++
		}
	}
	p("Files to remove (created by the import): %d", removed)
	p("Files to put back as they were before the import: %d", restored)
	if len(u.Blocked) > 0 {
		p("Not undone, changed after the import (%d):", len(u.Blocked))
		for _, x := range u.Blocked {
			p("  %s  (last changed by %q)", x.Path, x.By)
		}
	}
	return b.String()
}
