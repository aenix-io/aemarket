package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aenix-io/aemarket/internal/gdpr"
	"github.com/aenix-io/aemarket/internal/pdimport"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	sales "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

func dupCount(d *[]sales.Duplicate) int {
	if d == nil {
		return 0
	}
	return max(len(*d), 1)
}

// storeHistory reads the data repository's history for an undo.
type storeHistory struct{ st *store.Store }

func (h storeHistory) Commits(fn func(pdimport.Commit) (bool, error)) error {
	return h.st.History(func(c store.Commit) (bool, error) {
		return fn(pdimport.Commit{Hash: c.Hash, Parent: c.Parent, Summary: c.Summary, Paths: c.Paths})
	})
}

func (h storeHistory) FileAt(hash, p string) ([]byte, bool, error) { return h.st.FileAt(hash, p) }

// errUndoBlocked refuses an undo some of whose files changed later.
var errUndoBlocked = errors.New("files of the run were changed after it: nothing undone (--partial undoes the rest)")

// undoImport undoes an import run: every file its commits changed goes
// back to how it was before the run, in one commit; the bytes of files no
// record points at any more leave the blob store.
func undoImport(ctx context.Context, st *store.Store, c importConfig, filesDir string) error {
	u, err := pdimport.PlanUndo(storeHistory{st}, c.Run)
	if err != nil {
		return err
	}
	return applyUndo(ctx, st, c, u, pdimport.UndoSummary, filesDir)
}

// applyUndo writes a planned undo.
func applyUndo(ctx context.Context, st *store.Store, c importConfig, u pdimport.Undo, summary func(run string, n int) string, filesDir string) error {
	_, _ = fmt.Fprint(stdout, u.Text())
	if len(u.Blocked) > 0 && !c.Partial {
		return errUndoBlocked
	}
	if c.DryRun {
		_, _ = fmt.Fprintln(stdout, "\nDry run: nothing written.")
		return nil
	}
	writes := make([]gitstore.FileWrite, 0, len(u.Restore))
	for _, r := range u.Restore {
		w := gitstore.FileWrite{Path: r.Path}
		if !r.Delete {
			// An old version may hold what is no longer stored.
			var err error
			if w.Data, err = gdpr.WithoutVisitor(r.Path, r.Data); err != nil {
				return fmt.Errorf("%s: %w", r.Path, err)
			}
		}
		writes = append(writes, w)
	}
	if err := st.WriteFiles(c.Options.Actor, summary(u.Run, len(writes)), writes); err != nil {
		return err
	}
	removed := 0
	if len(u.Blobs) > 0 {
		blobs, err := blobstore.New(filesDir)
		if err != nil {
			return err
		}
		used := map[string]bool{}
		for _, f := range st.Data().CRM.Files {
			used[f.SHA256] = true
		}
		for _, sha := range u.Blobs {
			if used[sha] || !blobs.Has(sha) {
				continue
			}
			if err := blobs.Remove(sha); err != nil {
				return err
			}
			used[sha] = true
			removed++
		}
	}
	if err := st.Sync(ctx); err != nil {
		return fmt.Errorf("undone, but the push failed (the commit stays in the clone): %w", err)
	}
	_, _ = fmt.Fprintf(stdout, "\nUndone: %d files put back, %d stored files removed.\n", len(writes), removed)
	if len(u.Blocked) > 0 {
		_, _ = fmt.Fprintf(stdout, "Kept, changed after the run: %d files (listed above).\n", len(u.Blocked))
	}
	return nil
}

// lastWritten reads from the history what earlier imports wrote to the
// imported records that carry no hash of their own (written before records
// carried one): by record, the hash of the file at the latest import commit
// that changed it.
func lastWritten(st *store.Store) (map[string]string, error) {
	d := st.Data()
	need := map[string]bool{}
	for _, x := range d.CRM.Deals {
		if (x.PipedriveID != 0 || x.PipedriveLeadID != "") && x.PipedriveSync == nil {
			need["deals/"+x.ID] = true
		}
	}
	for _, x := range d.CRM.Activities {
		if x.PipedriveID != 0 && x.PipedriveSync == nil {
			need["activities/"+x.ID] = true
		}
	}
	for _, x := range d.CRM.Notes {
		if x.PipedriveID != 0 && x.PipedriveSync == nil {
			need["notes/"+x.ID] = true
		}
	}
	for _, x := range d.CRM.Mail {
		if x.PipedriveID != 0 && x.PipedriveSync == nil {
			need["mail/"+x.ID] = true
		}
	}
	for _, x := range d.CRM.Files {
		if x.PipedriveID != 0 && x.PipedriveSync == nil {
			need["files/"+x.ID] = true
		}
	}
	out := map[string]string{}
	if len(need) == 0 {
		return out, nil
	}
	err := st.History(func(c store.Commit) (bool, error) {
		if !strings.Contains(c.Summary, "import from Pipedrive") || strings.Contains(c.Summary, "undo import") {
			return true, nil
		}
		ps, err := c.Paths()
		if err != nil {
			return false, err
		}
		for _, p := range ps {
			key, ok := pdimport.HistoryKey(p)
			if !ok || !need[key] {
				continue
			}
			if _, done := out[key]; done { // a newer import commit wrote it
				continue
			}
			raw, ok, err := st.FileAt(c.Hash, p)
			if err != nil {
				return false, err
			}
			if !ok {
				continue
			}
			h, err := pdimport.RecordHash(p, raw)
			if err != nil {
				return false, err
			}
			out[key] = h
		}
		return len(out) < len(need), nil
	})
	return out, err
}
