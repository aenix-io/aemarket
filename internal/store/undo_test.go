package store_test

import (
	"context"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// A reversible change is stored under undo/<yyyy>/<mm>/ with the records
// it holds, ids included, read back by a fresh clone and removed by id.
func TestUndoEntriesRoundTrip(t *testing.T) {
	f := salestest.New(t)
	e := model.UndoEntry{ID: "01UNDO", Kind: model.UndoDelete, Entity: "deal", RecordID: "d1", Title: "Acme", Summary: "delete deal Acme",
		At: "2026-12-01T10:00:00Z", By: "tim", Count: 1, Before: model.RecordSet{Deals: []model.Deal{{ID: "d1", Title: "Acme"}}}}
	if err := f.Store.Apply("tim", "trash", store.Change{CRM: store.CRMChange{Undo: []model.UndoEntry{e}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.File("undo/2026/12/01UNDO.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := salestest.OpenAt(t, f.Remote)
	got := st.Data().CRM.Undo
	if len(got) != 1 || got[0].ID != "01UNDO" || got[0].Before.Deals[0].ID != "d1" {
		t.Fatalf("%+v", got)
	}
	if err := st.Apply("tim", "expire", store.Change{CRM: store.CRMChange{DeleteUndo: []string{"01UNDO"}}}); err != nil {
		t.Fatal(err)
	}
	if len(st.Data().CRM.Undo) != 0 {
		t.Fatal("removed")
	}
	if _, err := st.File("undo/2026/12/01UNDO.yaml"); err == nil {
		t.Fatal("the file is gone")
	}
}
