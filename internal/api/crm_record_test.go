package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

// A deal's page reads the deal, its company's other deals and its open
// activities, not the whole CRM.
func TestDealRecordRoute(t *testing.T) {
	f := salestest.New(t)
	admin := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	_, p := call(t, admin, "POST", "/api/crm/pipelines", map[string]any{"name": "Sales", "stages": []any{map[string]any{"name": "Qualified", "probability": 20}}})
	_, co := call(t, admin, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100"})
	_, other := call(t, admin, "POST", "/api/companies", map[string]any{"name": "Beta", "segment": "dream100"})
	deal := func(title string, company any) string {
		code, d := call(t, admin, "POST", "/api/crm/deals", map[string]any{"title": title, "company_id": company, "pipeline_id": p["id"]})
		if code != http.StatusCreated {
			t.Fatalf("deal %s: %d %v", title, code, d)
		}
		return d["id"].(string)
	}
	one, two := deal("One", co["id"]), deal("Two", co["id"])
	deal("Elsewhere", other["id"])
	call(t, admin, "POST", "/api/crm/activities", map[string]any{"kind": "call", "subject": "Open", "due": "2026-12-01", "deal_id": one})
	_, done := call(t, admin, "POST", "/api/crm/activities", map[string]any{"kind": "call", "subject": "Done", "due": "2026-11-01", "deal_id": one})
	call(t, admin, "POST", "/api/crm/activities/"+done["id"].(string)+"/complete", map[string]any{"done": true})
	call(t, admin, "POST", "/api/crm/activities", map[string]any{"kind": "call", "subject": "Other deal", "due": "2026-12-01", "deal_id": two})

	code, rec := call(t, admin, "GET", "/api/crm/deals/"+one+"/record", nil)
	if code != http.StatusOK || rec["deal"].(map[string]any)["id"] != one {
		t.Fatalf("record: %d %v", code, rec)
	}
	related := rec["related"].([]any)
	if len(related) != 1 || related[0].(map[string]any)["id"] != two {
		t.Fatalf("related deals: %v", related)
	}
	acts := rec["activities"].([]any)
	if len(acts) != 1 || acts[0].(map[string]any)["subject"] != "Open" {
		t.Fatalf("open activities of the deal: %v", acts)
	}
	if code, _ := call(t, admin, "GET", "/api/crm/deals/nope/record", nil); code != http.StatusNotFound {
		t.Fatalf("an unknown deal: %d", code)
	}
}
