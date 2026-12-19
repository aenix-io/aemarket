package mcptools_test

import (
	"context"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The tools list the possible duplicates and propose a merge without
// making it; no tool merges.
func TestMCPMergeProposes(t *testing.T) {
	f := salestest.New(t)
	f.Svc.PublicURL = "https://aemarket.example"
	if err := f.Store.Apply("seed", "seed", store.Change{
		Companies: []model.Company{{ID: "a", Name: "Carahsoft Technology Corp", Domain: "carahsoft.com", Segment: model.SegmentOther},
			{ID: "b", Name: "Carahsoft", Domain: "carahsoft.com", Segment: model.SegmentDream100}},
		People: []model.Person{{ID: "p", Name: "Ann", CompanyID: "b"}},
	}); err != nil {
		t.Fatal(err)
	}
	cs := connectMCP(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	list, isErr := callTool(t, cs, "crm_duplicates", map[string]any{"kind": "company"})
	pairs, _ := list["pairs"].([]any)
	if isErr || len(pairs) != 1 || pairs[0].(map[string]any)["reason"] != "domain" {
		t.Fatalf("duplicates: %v", list)
	}
	pv, isErr := callTool(t, cs, "crm_propose_merge", map[string]any{"kind": "company", "keep_id": "a", "other_id": "b"})
	if isErr || pv["url"] != "https://aemarket.example/crm/accounts/merge?keep=a&other=b" || pv["moves"].(map[string]any)["people"] != 1.0 {
		t.Fatalf("proposal: %v", pv)
	}
	if len(f.Store.Data().Companies) != 2 {
		t.Fatal("a proposal merged")
	}
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range tools.Tools {
		if x.Name == "crm_merge" || x.Name == "crm_dismiss_duplicates" {
			t.Fatalf("a tool changes duplicates: %s", x.Name)
		}
	}
}
