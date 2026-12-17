package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestCRMSearchOverHTTP(t *testing.T) {
	f := salestest.New(t)
	admin := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})

	_, acme := call(t, admin, "POST", "/api/companies", map[string]any{"name": "Müller Acme", "segment": "dream100"})
	call(t, admin, "POST", "/api/people", map[string]any{"name": "Anna", "company_id": acme["id"], "email": "anna@acme.example"})
	_, p := call(t, admin, "POST", "/api/crm/pipelines", map[string]any{"name": "Sales", "stages": []any{map[string]any{"name": "Qualified", "probability": 20}}})
	if code, d := call(t, admin, "POST", "/api/crm/deals", map[string]any{"title": "Muller PoC", "company_id": acme["id"], "pipeline_id": p["id"]}); code != http.StatusCreated {
		t.Fatalf("deal: %d %v", code, d)
	}

	code, out := search(t, reader, "/api/crm/search?q=muller")
	if code != http.StatusOK || len(out) != 3 {
		t.Fatalf("search: %d %v", code, out)
	}
	kinds := map[string]bool{}
	for _, h := range out {
		kinds[h["kind"].(string)] = true
	}
	if !kinds["deal"] || !kinds["company"] || !kinds["person"] || out[0]["kind"] != "deal" {
		t.Fatalf("kinds: %v", out)
	}
	if code, out := search(t, reader, "/api/crm/search?q=muller&kind=deal"); code != http.StatusOK || len(out) != 1 || out[0]["label"] != "Muller PoC" {
		t.Fatalf("deal only: %d %v", code, out)
	}
	if code, out := search(t, reader, "/api/crm/search?q=anna@acme"); code != http.StatusOK || len(out) != 1 || out[0]["kind"] != "person" {
		t.Fatalf("email: %d %v", code, out)
	}
	if code, out := search(t, reader, "/api/crm/search?q="); code != http.StatusOK || len(out) != 0 {
		t.Fatalf("empty: %d %v", code, out)
	}
	if code, _ := call(t, reader, "GET", "/api/crm/search?q=a&kind=nope", nil); code != http.StatusBadRequest {
		t.Fatalf("bad kind: %d", code)
	}
	if code, _ := call(t, reader, "GET", "/api/crm/search?q=a&limit=x", nil); code != http.StatusBadRequest {
		t.Fatalf("bad limit: %d", code)
	}
}

func search(t *testing.T, srv *httptest.Server, path string) (int, []map[string]any) {
	t.Helper()
	code, raw := callList(t, srv, path)
	out := make([]map[string]any, 0, len(raw))
	for _, x := range raw {
		out = append(out, x.(map[string]any))
	}
	return code, out
}
