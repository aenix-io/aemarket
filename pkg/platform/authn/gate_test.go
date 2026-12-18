package authn

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/pkg/platform/access"
)

// The product names the cookies and the pages; the session resolves to the
// policy's user and its role; a session cookie is no bearer token and the
// other way round.
func TestProductCookiesVisitorAndBearer(t *testing.T) {
	host := &fakeHost{policy: access.Policy{
		Users:    map[string]access.User{"alice": {GitHub: "alice"}},
		Bindings: []access.Binding{{Role: "editor", Users: []string{"alice"}}},
	}}
	c := Config{PublicURL: "https://fin.test", SignInText: "Sign in to see the books", GitHubClientID: "gh", OIDCClientID: "oidc"}
	g := host.gate(c)
	c.Product = "aefin"
	c.Policy = g.cfg.Policy
	g = New(c)
	if g.SessionCookie() != "aefin_session" {
		t.Fatal(g.SessionCookie())
	}
	w := httptest.NewRecorder()
	g.handler().ServeHTTP(w, httptest.NewRequest("GET", "/auth/login", nil))
	if body := w.Body.String(); !strings.Contains(body, "<title>aefin</title>") || !strings.Contains(body, "Sign in to see the books") || strings.Contains(body, "aemarket") {
		t.Fatal(body)
	}
	cookie := g.IssueSession("github:alice", nil, nil, false)
	token := g.IssueSession("github:alice", nil, nil, true)
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: "aefin_session", Value: cookie})
	id, err := g.Visitor(r)
	if err != nil || id.Login != "alice" || !id.View || !id.Edit || id.Admin || id.Bearer || id.Role() != "editor" {
		t.Fatalf("%+v %v", id, err)
	}
	r = httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: "aemarket_session", Value: cookie})
	if _, err := g.Visitor(r); err == nil {
		t.Fatal("another product's cookie signed in")
	}
	r = httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: "aefin_session", Value: token})
	if _, err := g.Visitor(r); err == nil {
		t.Fatal("a bearer token served as a session cookie")
	}
	r = httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+cookie)
	if _, err := g.Bearer(r); err == nil {
		t.Fatal("a session cookie served as a bearer token")
	}
	r = httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	g.handler().ServeHTTP(w, r)
	var got Identity
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || got.Login != "alice" || !got.Bearer {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if (Identity{Review: true}).Role() != "reviewer" || (Identity{}).Role() != "" {
		t.Fatal("roles")
	}
}

// Without SetPolicy the policy can be read by admins but not replaced.
func TestPolicyReadOnlyWithoutSetPolicy(t *testing.T) {
	g := New(Config{DevLogin: "root", Policy: func() (access.Policy, error) { return access.Policy{}, nil }})
	h := g.handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/access/policy", nil))
	if w.Code != 200 {
		t.Fatalf("read %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("PUT", "/api/access/policy", strings.NewReader("{}")))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("put %d", w.Code)
	}
}

func TestCORS(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	h := CORS([]string{"https://fin.test", " https://other.test/ "}, []string{"/api/access", "/api/crm/"}, inner)
	call := func(method, path, origin string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/api/access", "/api/crm/companies?q=acme"} {
		w := call("GET", path, "https://fin.test")
		if w.Code != 299 || w.Header().Get("Access-Control-Allow-Origin") != "https://fin.test" ||
			w.Header().Get("Access-Control-Allow-Credentials") != "true" || w.Header().Get("Vary") != "Origin" {
			t.Fatalf("GET %s: %d %v", path, w.Code, w.Header())
		}
	}
	if w := call("HEAD", "/api/access", "https://other.test"); w.Header().Get("Access-Control-Allow-Origin") != "https://other.test" {
		t.Fatalf("trimmed origin: %v", w.Header())
	}
	for _, tc := range []struct{ method, path, origin string }{
		{"GET", "/api/access", "https://evil.test"},
		{"GET", "/api/access", "https://fin.test.evil.test"},
		{"GET", "/api/state", "https://fin.test"},
		{"POST", "/api/crm/deals", "https://fin.test"},
		{"PUT", "/api/access/policy", "https://fin.test"},
		{"DELETE", "/api/crm/deals/1", "https://fin.test"},
		{"GET", "/api/access", ""},
	} {
		w := call(tc.method, tc.path, tc.origin)
		if w.Code != 299 || w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Fatalf("%+v: %d %v", tc, w.Code, w.Header())
		}
	}
	w := call("OPTIONS", "/api/crm/deals", "https://fin.test", "Access-Control-Request-Method", "GET")
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "https://fin.test" || w.Header().Get("Access-Control-Allow-Methods") != "GET, HEAD" ||
		w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("preflight: %d %v", w.Code, w.Header())
	}
	for _, tc := range [][]string{{"https://fin.test", "POST"}, {"https://evil.test", "GET"}} {
		w := call("OPTIONS", "/api/crm/deals", tc[0], "Access-Control-Request-Method", tc[1])
		if w.Code != 299 || w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Access-Control-Allow-Methods") != "" {
			t.Fatalf("preflight %v: %d %v", tc, w.Code, w.Header())
		}
	}
	if CORS(nil, []string{"/api/"}, inner) == nil {
		t.Fatal("no handler")
	}
}
