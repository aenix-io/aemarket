package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestCRMAccountsOverHTTP(t *testing.T) {
	f := salestest.New(t)
	admin := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	writer := serve(t, f, service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true})
	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})

	_, acme := call(t, writer, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100", "tier": 1, "country": "Germany"})
	_, beta := call(t, writer, "POST", "/api/companies", map[string]any{"name": "Beta", "segment": "integrator", "owner": "kvaps"})
	_, anna := call(t, writer, "POST", "/api/people", map[string]any{"name": "Anna", "company_id": acme["id"], "role": "decision_maker", "email": "anna@acme.example"})
	_, solo := call(t, writer, "POST", "/api/people", map[string]any{"name": "Solo", "segment": "community"})
	code, field := call(t, admin, "POST", "/api/crm/fields/company", map[string]any{"label": "Client status", "type": "select",
		"options": []any{map[string]any{"value": "client", "label": "Client"}, map[string]any{"value": "prospect", "label": "Prospect"}}})
	if code != http.StatusCreated {
		t.Fatalf("field: %d %v", code, field)
	}
	if code, out := call(t, writer, "PATCH", "/api/crm/values/company/"+acme["id"].(string), map[string]any{"fields": map[string]any{"client_status": "client"}}); code != http.StatusOK {
		t.Fatalf("value: %d %v", code, out)
	}
	code, p := call(t, admin, "POST", "/api/crm/pipelines", map[string]any{"name": "Sales", "stages": []any{map[string]any{"name": "Qualified", "probability": 20}}})
	if code != http.StatusCreated {
		t.Fatalf("pipeline: %d %v", code, p)
	}
	code, deal := call(t, writer, "POST", "/api/crm/deals", map[string]any{"title": "Acme PoC", "company_id": acme["id"], "person_ids": []any{anna["id"]},
		"pipeline_id": p["id"], "amount": 1000, "currency": "USD"})
	if code != http.StatusCreated {
		t.Fatalf("deal: %d %v", code, deal)
	}

	// the list, filtered, sorted and paged
	code, page := call(t, reader, "GET", "/api/crm/companies", nil)
	if code != http.StatusOK || page["total"] != 2.0 || len(page["items"].([]any)) != 2 {
		t.Fatalf("companies: %d %v", code, page)
	}
	for q, want := range map[string]string{
		"?segment=integrator":                 "Beta",
		"?tier=1":                             "Acme",
		"?owner=kvaps":                        "Beta",
		"?country=germany":                    "Acme",
		"?open_deal=1":                        "Acme",
		"?open_deal=0":                        "Beta",
		"?field.client_status=client":         "Acme",
		"?field.client_status=":               "Beta",
		"?q=bet":                              "Beta",
		"?sort=-open_amount&limit=1":          "Acme",
		"?sort=name&offset=1":                 "Beta",
		"?segment=dream100,integrator&tier=0": "Beta",
	} {
		code, page := call(t, reader, "GET", "/api/crm/companies"+q, nil)
		items, _ := page["items"].([]any)
		if code != http.StatusOK || len(items) != 1 || items[0].(map[string]any)["name"] != want {
			t.Errorf("%s: %d %v", q, code, page)
		}
	}
	if code, out := call(t, reader, "GET", "/api/crm/companies?tier=9", nil); code != http.StatusBadRequest {
		t.Fatalf("a bad tier: %d %v", code, out)
	}
	if code, out := call(t, reader, "GET", "/api/crm/companies?active_since=yesterday", nil); code != http.StatusBadRequest {
		t.Fatalf("a bad day: %d %v", code, out)
	}
	code, page = call(t, reader, "GET", "/api/crm/people?no_company=1", nil)
	if items := page["items"].([]any); code != http.StatusOK || len(items) != 1 || items[0].(map[string]any)["id"] != solo["id"] {
		t.Fatalf("people without a company: %d %v", code, page)
	}
	code, page = call(t, reader, "GET", "/api/crm/people?role=decision_maker&open_deal=1&consent=none", nil)
	if items := page["items"].([]any); code != http.StatusOK || len(items) != 1 || items[0].(map[string]any)["company_name"] != "Acme" {
		t.Fatalf("decision makers on a deal: %d %v", code, page)
	}

	// one record
	code, acc := call(t, reader, "GET", "/api/crm/companies/"+acme["id"].(string), nil)
	if code != http.StatusOK || len(acc["people"].([]any)) != 1 || len(acc["deals"].([]any)) != 1 || acc["row"].(map[string]any)["open_deals"] != 1.0 {
		t.Fatalf("account: %d %v", code, acc)
	}
	if code, out := call(t, reader, "GET", "/api/crm/companies/nope", nil); code != http.StatusNotFound {
		t.Fatalf("an unknown company: %d %v", code, out)
	}
	code, con := call(t, reader, "GET", "/api/crm/people/"+anna["id"].(string), nil)
	if code != http.StatusOK || con["company"].(map[string]any)["name"] != "Acme" || len(con["deals"].([]any)) != 1 || con["row"].(map[string]any)["consent"] != "none" {
		t.Fatalf("contact: %d %v", code, con)
	}

	// bulk edits: writers only, one commit, an unknown id refuses all
	bulk := map[string]any{"ids": []any{acme["id"], beta["id"]}, "owner": "tim", "add_tags": []any{"gpu"}}
	if code, out := call(t, reader, "POST", "/api/crm/companies/bulk", bulk); code != http.StatusForbidden {
		t.Fatalf("a reader edits nothing: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/companies/bulk", bulk); code != http.StatusOK || out["changed"] != 2.0 {
		t.Fatalf("bulk: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/companies/bulk", bulk); code != http.StatusOK || out["changed"] != 0.0 {
		t.Fatalf("the same edit again changes nothing: %d %v", code, out)
	}
	code, page = call(t, reader, "GET", "/api/crm/companies?owner=tim&tag=gpu", nil)
	if code != http.StatusOK || page["total"] != 2.0 {
		t.Fatalf("after bulk: %d %v", code, page)
	}
	if code, out := call(t, writer, "POST", "/api/crm/companies/bulk", map[string]any{"ids": []any{acme["id"], "nope"}, "tier": 2}); code != http.StatusNotFound {
		t.Fatalf("an unknown id: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/companies/bulk", map[string]any{"ids": []any{acme["id"]}, "segment": "nonsense"}); code != http.StatusBadRequest {
		t.Fatalf("a bad segment: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/companies/bulk", map[string]any{"ids": []any{acme["id"]}}); code != http.StatusBadRequest {
		t.Fatalf("nothing to change: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/people/bulk", map[string]any{"ids": []any{anna["id"], solo["id"]}, "segment": "", "tier": 2, "remove_tags": []any{"x"}}); code != http.StatusOK || out["changed"] != 2.0 {
		t.Fatalf("people bulk: %d %v", code, out)
	}
	code, page = call(t, reader, "GET", "/api/crm/people?tier=2&segment=other", nil)
	if items := page["items"].([]any); code != http.StatusOK || len(items) != 1 || items[0].(map[string]any)["id"] != solo["id"] {
		t.Fatalf("solo's own segment cleared, other by default: %d %v", code, page)
	}
	if code, out := call(t, writer, "PATCH", "/api/people/"+anna["id"].(string), map[string]any{"phone": "+49 30 1", "tags": []any{"a", "A", "b"}}); code != http.StatusOK || out["phone"] != "+49 30 1" || len(out["tags"].([]any)) != 2 {
		t.Fatalf("a person's phone and tags: %d %v", code, out)
	}

	// the configuration on its own
	code, cfg := call(t, reader, "GET", "/api/crm/config", nil)
	if code != http.StatusOK || cfg["layouts"].(map[string]any)["company"] == nil || cfg["deal_counts"].(map[string]any)[p["id"].(string)].(map[string]any)[""] != 1.0 {
		t.Fatalf("config: %d %v", code, cfg)
	}
	if use := cfg["option_use"].(map[string]any)["company"].(map[string]any)["client_status"].(map[string]any); use["client"] != 1.0 {
		t.Fatalf("option use: %v", use)
	}
	if _, ok := cfg["deals"]; ok {
		t.Fatalf("the configuration carries no deals")
	}
}

func TestCRMViewsOverHTTP(t *testing.T) {
	f := salestest.New(t)
	tim := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	kvaps := serve(t, f, service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true})
	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	views := map[string]any{"views": []any{
		map[string]any{"id": "all", "name": "All", "shared": true, "columns": []any{map[string]any{"key": "name", "width": 240}}, "filters": []any{}, "sorts": []any{}},
		map[string]any{"id": "mine", "name": "Mine", "shared": false, "columns": []any{map[string]any{"key": "name", "width": 240}},
			"filters": []any{map[string]any{"field": "owner", "op": "any_of", "values": []any{"tim"}}}, "sorts": []any{map[string]any{"field": "name", "dir": "desc"}}, "isDefault": true},
	}}
	if code, out := call(t, reader, "PUT", "/api/crm/views/company", views); code != http.StatusForbidden {
		t.Fatalf("a reader saves no view: %d %v", code, out)
	}
	code, list := callList(t, tim, "/api/crm/views/company")
	if code != http.StatusOK || len(list) != 0 {
		t.Fatalf("no views yet: %d %v", code, list)
	}
	if code, out := call(t, tim, "PUT", "/api/crm/views/company", views); code != http.StatusOK {
		t.Fatalf("put: %d %v", code, out)
	}
	if code, list := callList(t, tim, "/api/crm/views/company"); code != http.StatusOK || len(list) != 2 || list[1].(map[string]any)["owner"] != "tim" {
		t.Fatalf("tim's views: %d %v", code, list)
	}
	if code, list := callList(t, kvaps, "/api/crm/views/company"); code != http.StatusOK || len(list) != 1 {
		t.Fatalf("kvaps sees the shared one only: %d %v", code, list)
	}
	if code, out := call(t, tim, "PUT", "/api/crm/views/company", map[string]any{"views": []any{map[string]any{"id": "x", "name": "", "columns": []any{}}}}); code != http.StatusBadRequest {
		t.Fatalf("a bad view: %d %v", code, out)
	}
	if code, out := call(t, tim, "GET", "/api/crm/views/planet", nil); code != http.StatusBadRequest {
		t.Fatalf("an unknown list: %d %v", code, out)
	}
}
