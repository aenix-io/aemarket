package server

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/assistant"
)

type assistantWorld struct {
	srv *httptest.Server
	ids map[string]string
	f   *salestest.Fixture
}

// newAssistantWorld is aemarket over the test data repository with the
// demo model (or none), an editor and a viewer, served on a real socket:
// the answers stream as they do in the browser.
func newAssistantWorld(t *testing.T, connected bool) assistantWorld {
	t.Helper()
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"editor": {GitHub: "editor", Name: "Eddie Editor"}, "viewer": {GitHub: "viewer"}},
		Bindings: []access.Binding{{Role: "editor", Users: []string{"editor"}}, {Role: "viewer", Users: []string{"viewer"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	cfg := Config{PublicURL: "https://market.test", Admins: []string{"github:root"}, UI: fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}}
	cfg.Assistant = AssistantConfig{Spaces: &assistant.GitSpaces{DB: f.Store.DB()}, Dir: t.TempDir()}
	if connected {
		cfg.Assistant.Model, cfg.Assistant.ModelID = DemoAssistant(), "demo"
	}
	s := New(cfg, f.Svc)
	ids := map[string]string{}
	for _, login := range []string{"root", "editor", "viewer", "stranger"} {
		ids[login] = s.putSession(persistedSession{Principal: "github:" + login, Created: time.Now()})
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return assistantWorld{srv: srv, ids: ids, f: f}
}

func (w assistantWorld) req(t *testing.T, user, method, path string, body any) *http.Response {
	t.Helper()
	var rd *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	} else {
		rd = strings.NewReader("")
	}
	r, _ := http.NewRequest(method, w.srv.URL+path, rd)
	r.Header.Set("Origin", "https://market.test")
	r.Header.Set("Content-Type", "application/json")
	if strings.HasSuffix(path, "/ask") {
		r.Header.Set("Accept-Encoding", "gzip") // the stream must still come plain
	}
	if user != "" {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: w.ids[user]})
	}
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func (w assistantWorld) json(t *testing.T, user, method, path string, body any, want int) map[string]any {
	t.Helper()
	resp := w.req(t, user, method, path, body)
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != want {
		t.Fatalf("%s %s as %s: %d, want %d: %v", method, path, user, resp.StatusCode, want, out)
	}
	return out
}

type sseEvent struct {
	name string
	data map[string]any
}

// ask posts a question and reads the whole event stream.
func (w assistantWorld) ask(t *testing.T, user, text string) []sseEvent {
	t.Helper()
	resp := w.req(t, user, "POST", "/api/assistant/ask", map[string]any{"text": text, "route": "/crm/deals"})
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("ask as %s: %d", user, resp.StatusCode)
	}
	if ce := resp.Header.Get("Content-Encoding"); ce != "" {
		t.Fatalf("the stream is encoded %q; events must arrive as they are written", ce)
	}
	var out []sseEvent
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	name := ""
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			var d map[string]any
			_ = json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &d)
			out = append(out, sseEvent{name, d})
		}
	}
	return out
}

func find(evs []sseEvent, name string) []map[string]any {
	var out []map[string]any
	for _, e := range evs {
		if e.name == name {
			out = append(out, e.data)
		}
	}
	return out
}

func text(evs []sseEvent) string {
	var b strings.Builder
	for _, d := range find(evs, "text") {
		b.WriteString(d["delta"].(string))
	}
	return b.String()
}

// TestAssistantNotConnected: without a key the status says so, asking
// answers 503 with the reason, and the rest of the product works.
func TestAssistantNotConnected(t *testing.T) {
	w := newAssistantWorld(t, false)
	st := w.json(t, "viewer", "GET", "/api/assistant/status", nil, 200)
	if st["connected"] != false || st["product"] != "aemarket" {
		t.Fatalf("status: %v", st)
	}
	out := w.json(t, "viewer", "POST", "/api/assistant/ask", map[string]any{"text": "hi"}, 503)
	if out["code"] != "notConnected" || !strings.Contains(out["detail"].(string), "not connected") {
		t.Fatalf("the reason: %v", out)
	}
	w.json(t, "viewer", "GET", "/api/access", nil, 200)
	w.json(t, "stranger", "GET", "/api/assistant/status", nil, 403)
	w.json(t, "", "GET", "/api/assistant/status", nil, 401)
}

// TestAssistantEndToEnd: a viewer asks over the real tools, gets a
// dashboard proposed, applies it into their own space in the data
// repository, reads its data and undoes it; an editor's task proposal
// creates a real task and its undo removes it; a viewer cannot get one.
func TestAssistantEndToEnd(t *testing.T) {
	w := newAssistantWorld(t, true)

	evs := w.ask(t, "viewer", "Forecast by owner, please")
	if tools := find(evs, "tool"); len(tools) != 2 || tools[0]["name"] != "crm_deals" || tools[1]["status"] != "done" {
		t.Fatalf("the tool steps: %v", tools)
	}
	if got := text(evs); !strings.Contains(got, "/crm/deals?view=deals.open") {
		t.Fatalf("the answer links its numbers: %q", got)
	}
	if done := find(evs, "done"); len(done) != 1 {
		t.Fatalf("no done event: %v", evs)
	}

	evs = w.ask(t, "viewer", "Make me a dashboard of my open deals")
	props := find(evs, "proposal")
	if len(props) != 1 || props[0]["kind"] != "dashboard" || props[0]["status"] != "pending" {
		t.Fatalf("the proposal: %v", props)
	}
	conv := find(evs, "conversation")[0]["id"].(string)
	pid := props[0]["id"].(string)
	if sp := w.json(t, "viewer", "GET", "/api/assistant/space", nil, 200); len(sp["dashboards"].([]any)) != 0 {
		t.Fatalf("a proposal changed the space before Apply: %v", sp)
	}
	applied := w.json(t, "viewer", "POST", "/api/assistant/conversations/"+conv+"/proposals/"+pid+"/apply", map[string]any{}, 200)
	change := applied["change"].(map[string]any)["id"].(string)
	sp := w.json(t, "viewer", "GET", "/api/assistant/space", nil, 200)
	dash := sp["dashboards"].([]any)
	if len(dash) != 1 || dash[0].(map[string]any)["id"] != "my-open-deals" {
		t.Fatalf("the dashboard: %v", sp)
	}
	if pins := sp["prefs"].(map[string]any)["pinned"].([]any); len(pins) != 1 || pins[0] != "dashboard:my-open-deals" {
		t.Fatalf("the pin: %v", sp["prefs"])
	}
	if _, err := w.f.Store.DB().Repo().ReadFile(assistant.SpacePath("viewer")); err != nil {
		t.Fatalf("the space is not in the data repository: %v", err)
	}
	if w.json(t, "editor", "GET", "/api/assistant/space", nil, 200)["dashboards"].([]any) != nil && len(w.json(t, "editor", "GET", "/api/assistant/space", nil, 200)["dashboards"].([]any)) != 0 {
		t.Fatal("one user's dashboard shows in another's space")
	}
	data := w.json(t, "viewer", "GET", "/api/assistant/dashboards/my-open-deals/data", nil, 200)
	if ws := data["widgets"].([]any); len(ws) != 4 {
		t.Fatalf("the widgets' data: %v", data)
	}
	w.json(t, "viewer", "POST", "/api/assistant/conversations/"+conv+"/proposals/"+pid+"/apply", map[string]any{}, 409)
	w.json(t, "viewer", "POST", "/api/assistant/changes/"+change+"/undo", map[string]any{}, 200)
	if sp := w.json(t, "viewer", "GET", "/api/assistant/space", nil, 200); len(sp["dashboards"].([]any)) != 0 {
		t.Fatalf("undo left the dashboard: %v", sp)
	}

	// The viewer has no task tool; the editor's proposal creates a task.
	evs = w.ask(t, "viewer", "Add a task for me")
	if len(find(evs, "proposal")) != 0 {
		t.Fatalf("a viewer got a write proposal: %v", evs)
	}
	evs = w.ask(t, "editor", "Add a task for me")
	props = find(evs, "proposal")
	if len(props) != 1 || props[0]["kind"] != "action:create_task" {
		t.Fatalf("the task proposal: %v", evs)
	}
	conv = find(evs, "conversation")[0]["id"].(string)
	w.json(t, "viewer", "POST", "/api/assistant/conversations/"+conv+"/proposals/"+props[0]["id"].(string)+"/apply", map[string]any{}, 404)
	applied = w.json(t, "editor", "POST", "/api/assistant/conversations/"+conv+"/proposals/"+props[0]["id"].(string)+"/apply", map[string]any{}, 200)
	tasks := func() int {
		n := 0
		for _, a := range w.f.Svc.View().CRM.Activities {
			if a.Subject == "Review the pipeline before Monday" && a.Owner == "editor" {
				n++
			}
		}
		return n
	}
	if tasks() != 1 {
		t.Fatal("the applied proposal created no task")
	}
	w.json(t, "editor", "POST", "/api/assistant/changes/"+applied["change"].(map[string]any)["id"].(string)+"/undo", map[string]any{}, 200)
	if tasks() != 0 {
		t.Fatal("undo left the task")
	}

	// Conversations are the user's own.
	list := w.json(t, "editor", "GET", "/api/assistant/conversations", nil, 200)
	if n := len(list["conversations"].([]any)); n != 1 {
		t.Fatalf("the editor's conversations: %d", n)
	}
	w.json(t, "viewer", "GET", "/api/assistant/conversations/"+conv, nil, 404)
}

// TestAssistantAlertOnDealMove: a rule applied through the assistant
// alerts its owner when someone else moves a matching deal.
func TestAssistantAlertOnDealMove(t *testing.T) {
	w := newAssistantWorld(t, true)
	evs := w.ask(t, "viewer", "Tell me when a big deal moves")
	props := find(evs, "proposal")
	if len(props) != 1 || props[0]["kind"] != "rule" {
		t.Fatalf("the rule proposal: %v", evs)
	}
	conv := find(evs, "conversation")[0]["id"].(string)
	w.json(t, "viewer", "POST", "/api/assistant/conversations/"+conv+"/proposals/"+props[0]["id"].(string)+"/apply", map[string]any{}, 200)

	three := 3
	p, err := w.f.Svc.CreatePipeline("root", service.PipelineInput{Name: salestest.Str("Sales"), Stages: &[]service.StageInput{
		{Name: salestest.Str("Qualified")}, {Name: salestest.Str("Proposal"), RottingDays: &three},
	}})
	if err != nil {
		t.Fatal(err)
	}
	co, err := w.f.Svc.CreateCompany("root", service.CompanyInput{Name: salestest.Str("Acme")})
	if err != nil {
		t.Fatal(err)
	}
	amount := 80000.0
	cur := "USD"
	small := 100.0
	big, err := w.f.Svc.CreateDeal("editor", service.DealInput{Title: salestest.Str("Big one"), CompanyID: &co.ID, PipelineID: p.ID, Amount: &amount, Currency: &cur})
	if err != nil {
		t.Fatal(err)
	}
	tiny, err := w.f.Svc.CreateDeal("editor", service.DealInput{Title: salestest.Str("Tiny"), CompanyID: &co.ID, PipelineID: p.ID, Amount: &small, Currency: &cur})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{big.ID, tiny.ID} {
		if _, err := w.f.Svc.MoveDeal("editor", id, service.DealMoveInput{StageID: p.Stages[1].ID}); err != nil {
			t.Fatal(err)
		}
	}
	var alerts []any
	for i := 0; i < 100; i++ {
		alerts = w.json(t, "viewer", "GET", "/api/assistant/alerts", nil, 200)["alerts"].([]any)
		if len(alerts) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(alerts) != 1 || !strings.Contains(alerts[0].(map[string]any)["link"].(string), big.ID) {
		t.Fatalf("the alerts: %v", alerts)
	}
}
