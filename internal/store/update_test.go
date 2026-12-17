package store_test

import (
	"errors"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// TestUpdateVersionsAndHistory: a record's version is the blob the store
// wrote, its older versions read back from git, and its history names who
// changed it.
func TestUpdateVersionsAndHistory(t *testing.T) {
	st := salestest.OpenAt(t, salestest.BareRemote(t))
	deal := model.Deal{ID: "d1", Title: "One", Status: model.DealLead}
	if err := st.Apply("tim", "add", store.Change{CRM: store.CRMChange{Deals: []model.Deal{deal}}}); err != nil {
		t.Fatal(err)
	}
	v1 := store.Version(deal)
	deal.Title = "Two"
	if err := st.Update("kate", "edit", func(d *model.Dataset) (store.Change, error) {
		if d.CRM.Deals[0].Title != "One" {
			t.Fatalf("build reads the cache: %+v", d.CRM.Deals)
		}
		return store.Change{CRM: store.CRMChange{Deals: []model.Deal{deal}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	if err := st.Update("kate", "nothing", func(*model.Dataset) (store.Change, error) { return store.Change{}, refused }); !errors.Is(err, refused) {
		t.Fatalf("build's error comes back: %v", err)
	}
	err := st.UpdateTx("x", "read", func(tx *store.Tx) (store.Change, error) {
		raw, ok := tx.At(v1)
		if !ok || string(raw) == "" {
			t.Fatal("the old version reads back")
		}
		if _, ok := tx.At("0123456789012345678901234567890123456789"); ok {
			t.Fatal("an unknown version")
		}
		h := tx.History(store.KindDeal, "d1")
		if len(h) != 2 || h[0].Actor != "kate" || h[0].Version != store.Version(deal) || h[1].Actor != "tim" || h[1].Version != v1 {
			t.Fatalf("history %+v", h)
		}
		tx.Summary = "nothing to write"
		return store.Change{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
