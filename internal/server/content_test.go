package server

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/pkg/platform/access"
)

// The projects dashboard and the sync bridge call the Content routes with
// the bearer token of aemarket's OAuth, as every other route of the API takes
// it (TestRESTBearer); the pages still want the session cookie, and a bearer
// without the edit right writes nothing.
func TestContentRoutesTakeTheBearerToken(t *testing.T) {
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"reader": {GitHub: "reader"}, "writer": {GitHub: "writer"}},
		Bindings: []access.Binding{{Role: "viewer", Users: []string{"reader"}}, {Role: "editor", Users: []string{"writer"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	s := New(Config{PublicURL: "https://market.test"}, f.Svc)
	token := func(user string) string {
		return s.putSession(persistedSession{Principal: "github:" + user, Created: time.Now(), Bearer: true})
	}
	do := func(method, path, tok, body string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Code
	}
	writer, reader := token("writer"), token("reader")
	if c := do("GET", "/api/content/tasks?status=queued", reader, ""); c != 200 {
		t.Fatalf("a reader's bearer lists the queue: %d", c)
	}
	if c := do("POST", "/api/content/articles", writer, `{"title":"From the bridge"}`); c != 201 {
		t.Fatalf("a writer's bearer writes without an Origin: %d", c)
	}
	if c := do("POST", "/api/content/articles", reader, `{"title":"x"}`); c != 403 {
		t.Fatalf("a reader's bearer writes nothing: %d", c)
	}
	if c := do("GET", "/api/content/tasks", "not-a-token", ""); c != 401 {
		t.Fatalf("a bad token: %d", c)
	}
	if c := do("GET", "/api/state", writer, ""); c != 200 {
		t.Fatalf("the other API routes take the token too: %d", c)
	}
	if c := do("GET", "/content/articles", writer, ""); c != 302 {
		t.Fatalf("a page wants the session cookie: %d", c)
	}
	if c := do("POST", "/api/content/articles", "", `{"title":"x"}`); c != 401 {
		t.Fatalf("no credentials: %d", c)
	}
}
