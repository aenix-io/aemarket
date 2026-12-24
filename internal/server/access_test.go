package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/pkg/platform/access"
)

func TestRESTAccessAndRevocation(t *testing.T) {
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"reader": {GitHub: "reader"}, "editor": {GitHub: "editor"}}, Bindings: []access.Binding{{Role: "viewer", Users: []string{"reader"}}, {Role: "editor", Users: []string{"editor"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	s := New(Config{PublicURL: "https://market.test", Admins: []string{"github:root"}}, f.Svc)
	ids := map[string]string{}
	for _, login := range []string{"reader", "editor", "root"} {
		ids[login] = s.putSession(persistedSession{Principal: "github:" + login, Created: time.Now()})
	}
	for _, tc := range []struct {
		user, method, path string
		want               int
	}{
		{"", "GET", "/api/state", 401}, {"reader", "GET", "/api/state", 200}, {"reader", "POST", "/api/companies", 403},
		{"editor", "GET", "/api/access/policy", 403}, {"editor", "GET", "/api/connectors", 403}, {"editor", "PATCH", "/api/settings", 403},
		{"root", "GET", "/api/access/review", 200}, {"root", "GET", "/api/access/policy", 200},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
		r.Header.Set("Origin", "https://market.test")
		if tc.user != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: ids[tc.user]})
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
	p.Bindings = nil
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/state", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: ids["reader"]})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("revocation: %d", w.Code)
	}
}

func TestPolicyProblemsAndUnifiedAuthors(t *testing.T) {
	f := salestest.New(t)
	policy := access.Policy{Users: map[string]access.User{"person": {GitHub: "alice", Emails: []string{"alice@example.com"}}}, Admins: []string{"person"}}
	if err := f.Store.SetPolicy("person", policy); err != nil {
		t.Fatal(err)
	}
	s := New(Config{PublicURL: "https://market.test"}, f.Svc)
	github := s.putSession(persistedSession{Principal: "github:alice", Created: time.Now()})
	oidc := s.putSession(persistedSession{Principal: "oidc:alice@example.com", Emails: []string{"alice@example.com"}, Created: time.Now()})
	call := func(method, path, id, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", "https://market.test")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: id})
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	for _, body := range []string{
		`{"users":{"person":{"github":"alice"}},"admins":[]}`,
		`{"users":{"person":{"github":"alice"}},"admins":["person"],"bindings":[{"role":"unknown","users":["person"]}]}`,
		`{"users":{"person":{"github":"alice"},"other":{"github":"ALICE"}},"admins":["person"]}`,
	} {
		w := call("PUT", "/api/access/policy", github, body)
		if w.Code != 422 || w.Header().Get("Content-Type") != "application/problem+json" {
			t.Fatalf("policy validation: %d %s", w.Code, w.Body.String())
		}
	}
	w := call("POST", "/api/companies", github, `{"name":"Acme"}`)
	if w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	var company map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &company)
	for _, id := range []string{github, oidc} {
		raw, _ := json.Marshal(map[string]any{"kind": "like", "company_id": company["id"]})
		w = call("POST", "/api/touches", id, string(raw))
		if w.Code != 201 {
			t.Fatal(w.Body.String())
		}
		var touch map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &touch)
		if touch["by"] != "person" {
			t.Fatal("provider identity escaped into author history")
		}
	}
}

func TestEmptyPolicyAndReviewJSON(t *testing.T) {
	s := New(Config{DevLogin: "root"}, salestest.New(t).Svc)
	for _, path := range []string{"/api/access/policy", "/api/access/review"} {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || strings.Contains(w.Body.String(), "null") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
}

func TestAccessLossConfirmationAndProblemLocation(t *testing.T) {
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"alice": {GitHub: "alice"}, "bob": {GitHub: "bob"}}, Admins: []string{"alice", "bob"}}
	if err := f.Store.SetPolicy("alice", p); err != nil {
		t.Fatal(err)
	}
	s := New(Config{PublicURL: "https://market.test"}, f.Svc)
	session := s.putSession(persistedSession{Principal: "github:alice", Created: time.Now()})
	call := func(body string, confirm bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PUT", "/api/access/policy", strings.NewReader(body))
		r.Header.Set("Origin", "https://market.test")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		if confirm {
			r.Header.Set("X-Confirm-Access-Loss", "true")
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	bad := `{"users":{"alice":{"github":"alice"}},"admins":["alice"],"bindings":[{"role":"missing","users":["alice"]}]}`
	w := call(bad, false)
	if w.Code != 422 || !strings.Contains(w.Body.String(), `"path":"bindings/0"`) {
		t.Fatalf("location: %d %s", w.Code, w.Body.String())
	}
	p.Admins = []string{"bob"}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	w = call(string(raw), false)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "confirmAccessLoss") {
		t.Fatalf("confirmation: %d %s", w.Code, w.Body.String())
	}
	stored, err := f.Svc.AccessPolicy()
	if err != nil || len(stored.Admins) != 2 {
		t.Fatal("unconfirmed policy was saved")
	}
	w = call(string(raw), true)
	if w.Code != 200 {
		t.Fatalf("confirmed: %d %s", w.Code, w.Body.String())
	}
	w = call(string(raw), true)
	if w.Code != 403 {
		t.Fatalf("revoked admin can still save: %d", w.Code)
	}
}

func TestReviewPrincipalsBootstrapAndGroups(t *testing.T) {
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"alice": {GitHub: "alice", Emails: []string{"alice@test.com"}}}, Bindings: []access.Binding{{Role: "editor", Groups: []string{"domain:test.com"}}, {Role: "viewer", Groups: []string{"github-org:team"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	s := New(Config{DevLogin: "root", Admins: []string{"github:bootstrap"}}, f.Svc)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/access/review", nil))
	for _, want := range []string{`"principal":"github:alice"`, `"principal":"oidc:alice@test.com"`, `"principal":"github:bootstrap"`, `"bootstrap":true`, `"principal":"domain:test.com"`, `"principal":"github-org:team"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("missing %s in %s", want, w.Body.String())
		}
	}
}

// TestPolicyWithOwnPortalRole: an installation whose own role is called
// portal still saves its policy, and saving widens nobody's access.
func TestPolicyWithOwnPortalRole(t *testing.T) {
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"root": {GitHub: "root"}, "u": {GitHub: "u"}}, Admins: []string{"root"},
		Roles: map[string]access.Role{"portal": {Verbs: []string{"view"}}}, Bindings: []access.Binding{{Role: "portal", Users: []string{"u"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	s := New(Config{PublicURL: "https://market.test"}, f.Svc)
	root := s.putSession(persistedSession{Principal: "github:root", Created: time.Now()})
	put := func(p access.Policy) *httptest.ResponseRecorder {
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("PUT", "/api/access/policy", strings.NewReader(string(raw)))
		r.Header.Set("Origin", "https://market.test")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: root})
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	p.Users["new"] = access.User{GitHub: "new"}
	if w := put(p); w.Code != http.StatusOK {
		t.Errorf("a new person: %d %s", w.Code, w.Body)
	}
	p.Roles = nil
	if w := put(p); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "another role before") {
		t.Errorf("the role goes while somebody has it: %d %s", w.Code, w.Body)
	}
	now, err := f.Svc.AccessPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if g := now.GrantOf("u", nil); g.Edit || g.Portal || !g.View {
		t.Errorf("saving gave %+v", g)
	}
}
