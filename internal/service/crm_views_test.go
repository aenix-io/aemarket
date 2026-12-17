package service_test

import (
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The deals' views use the lists' one model: a board layout, shared or
// personal, and one view taken off by its id.
func TestDealViews(t *testing.T) {
	f := salestest.New(t)
	cols := []model.ViewColumn{{Key: "title", Width: 280}}
	views := []model.SavedView{
		{ID: "deals.board", Name: "Board", Shared: true, Layout: "board", Columns: cols, Default: true},
		{ID: "mine", Name: "My big deals", Columns: cols, Filters: []model.ViewFilter{{Field: "amount", Op: "gt", Values: []string{"10000"}}}},
	}
	got := salestest.Must[[]model.SavedView](t)(f.Svc.PutViews("tim", "deal", views))
	if len(got) != 2 || got[0].Layout != "board" || got[1].Owner != "tim" {
		t.Fatalf("views %+v", got)
	}
	_, err := f.Svc.PutViews("tim", "deal", []model.SavedView{{ID: "x", Name: "X", Columns: cols, Layout: "gallery"}})
	code(t, err, "invalid")
	if vs := salestest.Must[[]model.SavedView](t)(f.Svc.Views("deal", "kvaps")); len(vs) != 1 {
		t.Fatalf("a personal view is its owner's alone: %+v", vs)
	}
	code(t, f.Svc.DeleteView("kvaps", "deal", "mine"), "viewNotFound")
	code(t, f.Svc.DeleteView("tim", "planet", "mine"), "invalid")
	if err := f.Svc.DeleteView("kvaps", "deal", "deals.board"); err != nil {
		t.Fatal(err)
	}
	if err := f.Svc.DeleteView("tim", "deal", "mine"); err != nil {
		t.Fatal(err)
	}
	if n := len(f.Store.Data().CRM.Views); n != 0 {
		t.Fatalf("%d views left", n)
	}
}

func TestDealPersonRoles(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	co, anna := acme(t, f)
	max := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Max"), CompanyID: &co.ID}))
	roles := map[string][]string{anna.ID: {"champion", "decision_maker"}, max.ID: {"technical"}}
	x := salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("Acme"), CompanyID: &co.ID, PipelineID: p.ID,
		PersonIDs: sp(anna.ID, max.ID), PersonRoles: &roles}))
	if len(x.PersonRoles) != 2 || x.PersonRoles[anna.ID][1] != "decision_maker" {
		t.Fatalf("roles %+v", x.PersonRoles)
	}
	// Max leaves the deal: his roles go with him.
	x = salestest.Must[model.DealView](t)(f.Svc.UpdateDeal("tim", x.ID, service.DealInput{PersonIDs: sp(anna.ID)}))
	if _, ok := x.PersonRoles[max.ID]; ok || len(x.PersonRoles) != 1 {
		t.Fatalf("roles after leaving %+v", x.PersonRoles)
	}
	bad := map[string][]string{anna.ID: {"boss"}}
	_, err := f.Svc.UpdateDeal("tim", x.ID, service.DealInput{PersonRoles: &bad})
	code(t, err, "invalid")
}

func TestStageKeyFields(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	keys := []string{"amount", "expected_close", "amount"}
	st := salestest.Must[model.Stage](t)(f.Svc.UpdateStage("tim", p.ID, p.Stages[0].ID, service.StageInput{KeyFields: &keys}))
	if len(st.KeyFields) != 2 || st.KeyFields[1] != "expected_close" {
		t.Fatalf("key fields %v", st.KeyFields)
	}
	six := []string{"a", "b", "c", "d", "e", "f"}
	_, err := f.Svc.UpdateStage("tim", p.ID, p.Stages[0].ID, service.StageInput{KeyFields: &six})
	code(t, err, "invalid")
	if got := f.Store.Data().CRM.Config.Pipelines[0].Stages[0].KeyFields; len(got) != 2 {
		t.Fatalf("stored %v", got)
	}
}

// An imported stage that says "open" in so many words still takes edits.
func TestStageOpenKindEdits(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	ps := f.Store.Data().CRM.Config.Pipelines
	ps[0].Stages[0].Kind = model.StageOpen
	if err := f.Store.Apply("tim", "imported", store.Change{CRM: store.CRMChange{Pipelines: &ps}}); err != nil {
		t.Fatal(err)
	}
	keys := []string{"amount"}
	st := salestest.Must[model.Stage](t)(f.Svc.UpdateStage("tim", p.ID, p.Stages[0].ID, service.StageInput{KeyFields: &keys}))
	if st.Kind != "" || len(st.KeyFields) != 1 {
		t.Fatalf("stage %+v", st)
	}
}
