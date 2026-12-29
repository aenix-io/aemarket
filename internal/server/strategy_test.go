package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/access"
)

// strategyWorld is the MCP world with two more people: a planner who may
// read the strategy and an author who may write it.
func strategyWorld(t *testing.T) *mcpWorld {
	t.Helper()
	w := newMCPWorld(t)
	p, err := w.f.Store.Policy()
	if err != nil {
		t.Fatal(err)
	}
	p.Users["planner"] = access.User{GitHub: "planner"}
	p.Users["author"] = access.User{GitHub: "author"}
	if p.Roles == nil {
		p.Roles = map[string]access.Role{}
	}
	p.Roles["strategy-reader"] = access.Role{Verbs: []string{access.VerbStrategyRead}}
	p.Roles["strategy-writer"] = access.Role{Verbs: []string{access.VerbStrategyWrite}}
	p.Bindings = append(p.Bindings,
		access.Binding{Role: "viewer", Users: []string{"planner", "author"}},
		access.Binding{Role: "strategy-reader", Users: []string{"planner"}},
		access.Binding{Role: "strategy-writer", Users: []string{"author"}})
	if err := w.f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	for _, login := range []string{"planner", "author"} {
		w.tokens[login] = w.s.putSession(persistedSession{Principal: "github:" + login, Bearer: true, Created: time.Now()})
	}
	return w
}

func strategyFixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../pkg/sales/testdata/strategy/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func jsonBody(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestStrategyRights(t *testing.T) {
	w := strategyWorld(t)
	plan := strategyFixture(t)
	if rec := w.rest(w.tokens["root"], "POST", "/api/strategy/2027/import", jsonBody(t, map[string]string{"plan": plan, "text": "# Strategy\n\n| a | b |\n|---|---|\n| 1 | 2 |\n"})); rec.Code != http.StatusOK {
		t.Fatalf("import as the admin: %d %s", rec.Code, rec.Body)
	}
	facts := jsonBody(t, map[string]any{"metrics": map[string]any{"arr": map[string]any{"value": 1234567}}})

	cases := []struct {
		user, method, path, body string
		code                     int
		with                     string
	}{
		{"viewer", "GET", "/api/strategy", "", 403, "noStrategyAccess"},
		{"viewer", "GET", "/api/strategy/2027/dashboard", "", 403, "noStrategyAccess"},
		{"editor", "GET", "/api/strategy/2027/document", "", 403, "noStrategyAccess"},
		{"editor", "PATCH", "/api/strategy/2027/facts/2027-03", facts, 403, "noStrategyAccess"},
		{"planner", "GET", "/api/strategy", "", 200, ""},
		{"planner", "GET", "/api/strategy/2027/dashboard?at=2027-03-15", "", 200, ""},
		{"planner", "GET", "/api/strategy/2027/document", "", 200, "| a | b |"},
		{"viewer", "GET", "/api/strategy/2027/leadmap", "", 403, "noStrategyAccess"},
		{"planner", "GET", "/api/strategy/2027/leadmap?unit=companies&cohorts=expo-eu,none&levels=0", "", 200, `"unit":"companies"`},
		{"planner", "GET", "/api/strategy/2027/leadmap?levels=high", "", 422, "badQuery"},
		{"planner", "PATCH", "/api/strategy/2027/facts/2027-03", facts, 403, "strategyReadOnly"},
		{"planner", "PUT", "/api/strategy/2027/plan", jsonBody(t, map[string]string{"yaml": plan}), 403, "strategyReadOnly"},
		{"author", "PATCH", "/api/strategy/2027/facts/2027-03", facts, 200, ""},
		{"author", "PATCH", "/api/strategy/2027/facts/2027-03", jsonBody(t, map[string]any{"metrics": map[string]any{"inbound_created": map[string]any{"value": 3}}}), 422, "counted from the CRM"},
		{"author", "PATCH", "/api/strategy/2027/facts/2027-03", jsonBody(t, map[string]any{"metrics": map[string]any{"no_such_metric": map[string]any{"value": 3}}}), 422, "no metric"},
		{"author", "POST", "/api/strategy/2027/milestones/engineering.alpha.install", jsonBody(t, map[string]any{"done": true, "date": "2027-03-10", "month": "2027-03"}), 200, ""},
		{"author", "PUT", "/api/strategy/2027/plan", jsonBody(t, map[string]string{"yaml": strings.Replace(plan, "year: 2027", "year: 2027\ncolour: blue", 1)}), 422, "colour"},
		{"root", "GET", "/api/strategy/2027/facts?month=2027-03", "", 200, "1234567"},
	}
	for _, c := range cases {
		rec := w.rest(w.tokens[c.user], c.method, c.path, c.body)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.with) {
			t.Errorf("%s %s as %s: %d %s, want %d with %q", c.method, c.path, c.user, rec.Code, rec.Body, c.code, c.with)
		}
		if rec.Code == 403 && strings.Contains(rec.Body.String(), "1234567") {
			t.Errorf("%s %s as %s: a refusal shows a figure", c.method, c.path, c.user)
		}
	}

	// Signed out, the routes say nothing of the strategy.
	r, _ := http.NewRequest("GET", "/api/strategy/2027/dashboard", nil)
	rec := httptest.NewRecorder()
	w.s.Handler().ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "Recurring revenue") {
		t.Errorf("signed out: %d %s", rec.Code, rec.Body)
	}

	// The commits name the change, not the figures.
	actors := map[string]bool{}
	if err := w.f.Store.History(func(c store.Commit) (bool, error) {
		if strings.Contains(c.Summary, ": strategy 2027") {
			actors[c.Actor] = true
			if strings.Contains(c.Summary, "1234567") || strings.Contains(c.Summary, "1000000") {
				t.Errorf("a commit message shows a figure: %s", c.Summary)
			}
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if !actors["root"] || !actors["author"] {
		t.Errorf("the strategy's commits are by %v, want the admin and the author", actors)
	}

	// MCP follows REST.
	w.refused("viewer", "strategy_dashboard", map[string]any{"what": "list"}, "noStrategyAccess")
	if out := w.ok("planner", "strategy_dashboard", map[string]any{"what": "dashboard", "year": 2027, "at": "2027-03-15"}); out == nil {
		t.Error("the planner reads no dashboard over MCP")
	}
	if out := w.ok("planner", "strategy_dashboard", map[string]any{"what": "lead_map", "year": 2027, "unit": "companies", "cohorts": []string{"expo-eu"}}); out == nil {
		t.Error("the planner reads no lead map over MCP")
	}
	w.refused("viewer", "strategy_dashboard", map[string]any{"what": "lead_map", "year": 2027}, "noStrategyAccess")
	w.refused("planner", "strategy_facts_save", map[string]any{"year": 2027, "month": "2027-04", "metrics": map[string]any{"arr": map[string]any{"value": 1}}}, "strategyReadOnly")
	w.ok("author", "strategy_facts_save", map[string]any{"year": 2027, "month": "2027-04", "metrics": map[string]any{"arr": map[string]any{"value": 1300000}}})
	w.ok("author", "strategy_milestone_mark", map[string]any{"year": 2027, "milestone": "newsletter", "done": true, "month": "2027-04"})
	w.refused("author", "strategy_plan_save", map[string]any{"action": "set_plan", "year": 2027, "yaml": "year: 2027\n"}, "422")
}
