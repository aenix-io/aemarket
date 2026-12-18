package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/salestest"
)

// The sibling products reach the shell through GET /api/me, and their
// access URLs' origins join the page's connect-src.
func TestSiblingProductsInMeAndCSP(t *testing.T) {
	f := salestest.New(t)
	products := []api.Product{
		{ID: "finance", Label: "Finance", Icon: "finance", URL: "https://aefin.test", Access: "https://aefin.test/api/access"},
		{ID: "hr", Label: "People", Icon: "people", URL: "https://hr.test/app", Access: "https://api.hr.test/api/access"},
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>aemarket</title>")}}
	s := New(Config{DevLogin: "root", UI: ui, Products: products}, f.Svc)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/me", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"products":[{"id":"finance","label":"Finance","icon":"finance","url":"https://aefin.test","access":"https://aefin.test/api/access"}`) {
		t.Fatalf("me: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/crm/deals", nil))
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "connect-src 'self' https://aefin.test https://api.hr.test;") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("csp: %s", csp)
	}
	plain := New(Config{DevLogin: "root", UI: ui}, f.Svc)
	w = httptest.NewRecorder()
	plain.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/crm/deals", nil))
	if w.Header().Get("Content-Security-Policy") != AppCSP {
		t.Fatalf("csp without products: %s", w.Header().Get("Content-Security-Policy"))
	}
	w = httptest.NewRecorder()
	plain.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/me", nil))
	var me map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &me); err != nil || me["products"] != nil {
		t.Fatalf("me without products: %s", w.Body.String())
	}
}

// A sibling product's browser UI reads the visitor's access and the CRM
// with the visitor's session; nothing else, and no writes.
func TestCORSForSiblings(t *testing.T) {
	f := salestest.New(t)
	s := New(Config{PublicURL: "https://market.test", Admins: []string{"github:root"}, CORSOrigins: []string{"https://aefin.test"}}, f.Svc)
	session := s.putSession(persistedSession{Principal: "github:root"})
	call := func(method, path, origin string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/api/access", "/api/crm/companies", "/api/crm/deals"} {
		w := call("GET", path, "https://aefin.test")
		if w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "https://aefin.test" || w.Header().Get("Access-Control-Allow-Credentials") != "true" {
			t.Fatalf("GET %s: %d %v", path, w.Code, w.Header())
		}
	}
	if w := call("GET", "/api/access", "https://evil.test"); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("another origin: %v", w.Header())
	}
	if w := call("GET", "/api/state", "https://aefin.test"); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("a route outside the prefixes: %v", w.Header())
	}
	// A write from the sibling's origin gets no CORS headers and is refused
	// by the same-origin check.
	if w := call("POST", "/api/crm/deals", "https://aefin.test"); w.Header().Get("Access-Control-Allow-Origin") != "" || w.Code != 403 {
		t.Fatalf("write: %d %v", w.Code, w.Header())
	}
	w := call("OPTIONS", "/api/crm/deals", "https://aefin.test", "Access-Control-Request-Method", "GET")
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Methods") != "GET, HEAD" || w.Header().Get("Access-Control-Allow-Origin") != "https://aefin.test" {
		t.Fatalf("preflight: %d %v", w.Code, w.Header())
	}
	if w := call("OPTIONS", "/api/crm/deals", "https://aefin.test", "Access-Control-Request-Method", "DELETE"); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("preflight for a write: %d %v", w.Code, w.Header())
	}
}
