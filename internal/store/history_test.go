package store_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The possible duplicates live in crm/duplicates.yaml; the history reads
// commits and files as they were, and WriteFiles commits contents
// verbatim and reloads.
func TestDuplicatesHistoryAndWriteFiles(t *testing.T) {
	remote := salestest.BareRemote(t)
	st := salestest.OpenAt(t, remote)
	dups := []model.Duplicate{{Kind: "person", ID: "p2", OfID: "p1", Reason: "email", Value: "a@b.c", Source: "pipedrive", PipedriveID: 7}}
	if err := st.Apply("tim", "import from Pipedrive (run R): 1 possible duplicates", store.Change{CRM: store.CRMChange{Duplicates: &dups}}); err != nil {
		t.Fatal(err)
	}
	if err := st.Apply("tim", "add deal", store.Change{CRM: store.CRMChange{Deals: []model.Deal{{ID: "d1", Title: "x", Status: model.DealOpen}}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := salestest.OpenAt(t, remote)
	if !reflect.DeepEqual(again.Data().CRM.Duplicates, dups) {
		t.Fatalf("duplicates read back: %+v", again.Data().CRM.Duplicates)
	}

	var commits []store.Commit
	if err := st.History(func(c store.Commit) (bool, error) { commits = append(commits, c); return true, nil }); err != nil {
		t.Fatal(err)
	}
	if len(commits) < 3 || commits[0].Summary != "sales: add deal" || commits[1].Summary != "sales: import from Pipedrive (run R): 1 possible duplicates" ||
		commits[0].Parent != commits[1].Hash {
		t.Fatalf("history: %+v", commits)
	}
	if ps, err := commits[1].Paths(); err != nil || !reflect.DeepEqual(ps, []string{"crm/duplicates.yaml"}) {
		t.Fatalf("paths %v %v", ps, err)
	}
	if _, ok, err := st.FileAt(commits[1].Hash, "deals/d1.yaml"); ok || err != nil {
		t.Fatalf("the deal before it was added: %v %v", ok, err)
	}
	raw, ok, err := st.FileAt(commits[0].Hash, "deals/d1.yaml")
	if !ok || err != nil || len(raw) == 0 {
		t.Fatalf("the deal: %v %v", ok, err)
	}
	if err := st.WriteFiles("tim", "undo", []gitstore.FileWrite{{Path: "deals/d1.yaml"}, {Path: "crm/duplicates.yaml"}}); err != nil {
		t.Fatal(err)
	}
	if d := st.Data(); len(d.CRM.Deals) != 0 || len(d.CRM.Duplicates) != 0 {
		t.Fatalf("reloaded: %+v", d.CRM)
	}
}
