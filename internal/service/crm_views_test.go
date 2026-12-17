package service_test

import (
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestSavedViews(t *testing.T) {
	f := salestest.New(t)
	mine := salestest.Must[model.SavedView](t)(f.Svc.PutView("tim", model.SavedView{ID: "v1", Entity: "deal", Name: "My big deals", Layout: "table",
		State: map[string]any{"filters": []any{map[string]any{"field": "amount", "op": "gt", "values": []any{"10000"}}}}}))
	if mine.Owner != "tim" || mine.UpdatedBy != "tim" || mine.Shared {
		t.Fatalf("view %+v", mine)
	}
	if vs := salestest.Must[[]model.SavedView](t)(f.Svc.Views("kvaps", "deal")); len(vs) != 0 {
		t.Fatalf("a personal view is its owner's alone: %+v", vs)
	}
	_, err := f.Svc.PutView("kvaps", model.SavedView{ID: "v1", Entity: "deal", Name: "Taken"})
	code(t, err, "notYourView")
	code(t, f.Svc.DeleteView("kvaps", "v1"), "viewNotFound")

	// Shared: anyone edits it, the owner stays.
	salestest.Must[model.SavedView](t)(f.Svc.PutView("tim", model.SavedView{ID: "v1", Entity: "deal", Name: "Big deals", Shared: true, Layout: "table"}))
	edited := salestest.Must[model.SavedView](t)(f.Svc.PutView("kvaps", model.SavedView{ID: "v1", Entity: "deal", Name: "Big deals", Shared: true, Default: true}))
	if edited.Owner != "tim" || edited.UpdatedBy != "kvaps" {
		t.Fatalf("a shared view keeps its owner: %+v", edited)
	}
	_, err = f.Svc.PutView("kvaps", model.SavedView{ID: "v1", Entity: "deal", Name: "Mine now"})
	code(t, err, "notYourView")
	_, err = f.Svc.PutView("tim", model.SavedView{ID: "v1", Entity: "company", Name: "Moved", Shared: true})
	code(t, err, "invalid")

	// One default per list.
	salestest.Must[model.SavedView](t)(f.Svc.PutView("tim", model.SavedView{ID: "v2", Entity: "deal", Name: "Board", Shared: true, Layout: "board", Default: true}))
	vs := salestest.Must[[]model.SavedView](t)(f.Svc.Views("kvaps", "deal"))
	if len(vs) != 2 || vs[0].ID != "v1" || vs[0].Default || !vs[1].Default {
		t.Fatalf("views %+v", vs)
	}
	if _, err := f.Svc.Views("tim", "invoice"); err == nil {
		t.Fatal("an unknown list")
	}
	if _, err := f.Svc.PutView("tim", model.SavedView{ID: "bad id", Entity: "deal", Name: "x"}); err == nil {
		t.Fatal("a bad id")
	}
	if err := f.Svc.DeleteView("kvaps", "v2"); err != nil {
		t.Fatal(err)
	}
	if got := f.Store.Data().CRM.Views; len(got) != 1 || got[0].ID != "v1" {
		t.Fatalf("after delete %+v", got)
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
