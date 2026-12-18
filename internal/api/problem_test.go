package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/access"
)

// Problems carry a sentence for people and the technical details apart.
func TestProblemsAreSentencesWithDetailsForAdministrators(t *testing.T) {
	f := salestest.New(t)
	srv := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	_, co := call(t, srv, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100"})

	code, out := call(t, srv, "PATCH", "/api/companies/"+co["id"].(string), map[string]any{"tier": "high"})
	if code != http.StatusBadRequest || out["code"] != "badJSON" || out["detail"] != "Tier must be a whole number." ||
		!strings.Contains(out["debug"].(string), "cannot unmarshal") {
		t.Fatalf("a value of the wrong type: %d %v", code, out)
	}
	code, out = call(t, srv, "PATCH", "/api/companies/"+co["id"].(string), "not an object")
	if code != http.StatusBadRequest || out["detail"] != "Some values are not in the form this screen expects. Reload the page and try again." || out["debug"] == "" {
		t.Fatalf("a body of the wrong shape: %d %v", code, out)
	}
	code, out = call(t, srv, "GET", "/api/nowhere", nil)
	if code != http.StatusNotFound || out["code"] != "unknownRoute" || strings.Contains(out["detail"].(string), "/api") {
		t.Fatalf("an unknown route: %d %v", code, out)
	}
	code, out = call(t, srv, "PATCH", "/api/companies/nope", map[string]any{"name": "X"})
	if code != http.StatusNotFound || strings.Contains(out["detail"].(string), "nope") || !strings.Contains(out["debug"].(string), "nope") {
		t.Fatalf("an unknown record: %d %v", code, out)
	}

	reader := serve(t, f, service.Visitor{Login: "ann", CanRead: true})
	code, out = call(t, reader, "POST", "/api/companies", map[string]any{"name": "B"})
	if code != http.StatusForbidden || out["code"] != "readOnly" || strings.Contains(strings.ToLower(out["detail"].(string)), "sales") {
		t.Fatalf("a reader writes: %d %v", code, out)
	}
	nobody := serve(t, f, service.Visitor{Login: "bob"})
	code, out = call(t, nobody, "GET", "/api/state", nil)
	if code != http.StatusForbidden || out["code"] != "noSalesAccess" || strings.Contains(strings.ToLower(out["detail"].(string)), "sales") {
		t.Fatalf("no access: %d %v", code, out)
	}
}

func TestStateCarriesDisplayNames(t *testing.T) {
	f := salestest.New(t)
	pol := access.Policy{Users: map[string]access.User{"tim": {Name: "Timur Tukaev", GitHub: "tym83"}, "leo": {Emails: []string{"leo@x.io"}}}, Admins: []string{"tim"}}
	if err := f.Store.SetPolicy("tim", pol); err != nil {
		t.Fatal(err)
	}
	srv := serve(t, f, service.Visitor{Login: "tim", CanRead: true})
	_, st := call(t, srv, "GET", "/api/state", nil)
	names, ok := st["user_names"].(map[string]any)
	if !ok || names["tim"] != "Timur Tukaev" || names["leo"] != nil {
		t.Fatalf("user_names: %v", st["user_names"])
	}
}
