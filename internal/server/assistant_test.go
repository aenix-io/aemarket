package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/assistant"
)

type assistantWorld struct {
	srv    *httptest.Server
	s      *Server
	ids    map[string]string
	tokens map[string]string
	f      *salestest.Fixture
}

// newAssistantWorld is aemarket over the test data repository with an
// administrator, an editor and a viewer, served on a real socket: the UI
// signs in with a session cookie, each user's Claude with an MCP bearer
// token, as in production.
func newAssistantWorld(t *testing.T) assistantWorld {
	t.Helper()
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"editor": {GitHub: "editor", Name: "Eddie Editor"}, "viewer": {GitHub: "viewer"}},
		Bindings: []access.Binding{{Role: "editor", Users: []string{"editor"}}, {Role: "viewer", Users: []string{"viewer"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	cfg := Config{PublicURL: "https://market.test", Admins: []string{"github:root"}, UI: fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}}
	cfg.Assistant = AssistantConfig{Spaces: &assistant.GitSpaces{DB: f.Store.DB()}, Dir: t.TempDir()}
	s := New(cfg, f.Svc)
	w := assistantWorld{s: s, ids: map[string]string{}, tokens: map[string]string{}, f: f}
	for _, login := range []string{"root", "editor", "viewer", "stranger"} {
		w.ids[login] = s.putSession(persistedSession{Principal: "github:" + login, Created: time.Now()})
		w.tokens[login] = s.gate.IssueSession("github:"+login, nil, nil, true)
	}
	w.srv = httptest.NewServer(s.Handler())
	t.Cleanup(w.srv.Close)
	return w
}

func (w assistantWorld) json(t *testing.T, user, method, path string, body any, want int) map[string]any {
	t.Helper()
	rd := strings.NewReader("")
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	r, _ := http.NewRequest(method, w.srv.URL+path, rd)
	r.Header.Set("Origin", "https://market.test")
	r.Header.Set("Content-Type", "application/json")
	if user != "" {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: w.ids[user]})
	}
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != want {
		t.Fatalf("%s %s as %s: %d, want %d: %v", method, path, user, resp.StatusCode, want, out)
	}
	return out
}

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// claude is the user's own Claude connected to /mcp with their token.
func (w assistantWorld) claude(t *testing.T, user string) *mcp.ClientSession {
	t.Helper()
	tr := &mcp.StreamableClientTransport{Endpoint: w.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer{w.tokens[user]}}}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "claude", Version: "1"}, nil).Connect(context.Background(), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (map[string]any, string) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		return nil, text
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: %q", name, text)
	}
	return out, ""
}

func names(t *testing.T, cs *mcp.ClientSession) (tools, prompts []string) {
	t.Helper()
	tl, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range tl.Tools {
		tools = append(tools, x.Name)
	}
	pl, err := cs.ListPrompts(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range pl.Prompts {
		prompts = append(prompts, x.Name)
	}
	return tools, prompts
}

var openDeals = map[string]any{"dashboard": map[string]any{
	"id": "my-open-deals", "name": "My open deals", "pinned": true,
	"widgets": []map[string]any{
		{"id": "count", "kind": "kpi", "title": "Open deals", "source": map[string]any{"tool": "crm_deals", "args": map[string]any{"status": "open"}, "path": "deals"}, "filters": []map[string]any{{"field": "owner", "op": "eq", "value": "me"}}, "agg": "count", "link": "/crm/deals?view=deals.mine"},
		{"id": "list", "kind": "table", "title": "Deals", "size": "l", "source": map[string]any{"tool": "crm_deals", "args": map[string]any{"status": "open"}, "path": "deals"}, "columns": []map[string]any{{"field": "title"}, {"field": "amount_report", "label": "Amount", "format": "money"}}, "link": "/crm/deals/{id}"},
	},
}, "reason": "You open the Deals list filtered to your deals every day."}

// TestAssistantStatus: the UI learns the MCP address, the prompts and the
// pending count; a stranger and an anonymous visitor are refused.
func TestAssistantStatus(t *testing.T) {
	w := newAssistantWorld(t)
	st := w.json(t, "viewer", "GET", "/api/assistant/status", nil, 200)
	if st["product"] != "aemarket" || st["mcp_url"] != "https://market.test/mcp" || st["pending"].(float64) != 0 || st["admin"] != false {
		t.Fatalf("status: %v", st)
	}
	var prompts []string
	for _, p := range st["prompts"].([]any) {
		prompts = append(prompts, p.(map[string]any)["name"].(string))
	}
	if !slices.Contains(prompts, "next_steps") || slices.Contains(prompts, "company_audit") {
		t.Fatalf("a viewer's prompts: %v", prompts)
	}
	w.json(t, "stranger", "GET", "/api/assistant/status", nil, 403)
	w.json(t, "", "GET", "/api/assistant/status", nil, 401)
	w.json(t, "viewer", "POST", "/api/assistant/ask", map[string]any{"text": "hi"}, 404)
}

// TestAssistantEndToEnd: a viewer's Claude reads over /mcp with the
// viewer's rights, previews and proposes a dashboard; the viewer applies it
// in the UI into their own space in the data repository, reads its data
// and undoes it. An editor's Claude proposes a task that only the editor
// can apply. Prompts follow the rights.
func TestAssistantEndToEnd(t *testing.T) {
	w := newAssistantWorld(t)
	viewer := w.claude(t, "viewer")
	tools, prompts := names(t, viewer)
	for _, want := range []string{"crm_deals", "assistant_my_space", "assistant_preview_widget", "assistant_propose_dashboard", "assistant_proposals"} {
		if !slices.Contains(tools, want) {
			t.Fatalf("%s missing from the viewer's tools", want)
		}
	}
	if slices.Contains(tools, "assistant_propose_create_task") || slices.Contains(prompts, "company_audit") {
		t.Fatalf("a viewer's Claude got an editor's or an admin's tools: %v %v", tools, prompts)
	}
	if _, fail := callTool(t, viewer, "assistant_preview_widget", map[string]any{"widget": openDeals["dashboard"].(map[string]any)["widgets"].([]map[string]any)[0]}); fail != "" {
		t.Fatal(fail)
	}
	out, fail := callTool(t, viewer, "assistant_propose_dashboard", openDeals)
	if fail != "" {
		t.Fatal(fail)
	}
	pid := out["proposal_id"].(string)
	if sp := w.json(t, "viewer", "GET", "/api/assistant/space", nil, 200); len(sp["dashboards"].([]any)) != 0 {
		t.Fatalf("a proposal changed the space before Apply: %v", sp)
	}
	inbox := w.json(t, "viewer", "GET", "/api/assistant/proposals?status=pending", nil, 200)["proposals"].([]any)
	if len(inbox) != 1 || inbox[0].(map[string]any)["reason"] == "" {
		t.Fatalf("the inbox: %v", inbox)
	}
	if len(w.json(t, "editor", "GET", "/api/assistant/proposals", nil, 200)["proposals"].([]any)) != 0 {
		t.Fatal("one user's proposal shows in another's inbox")
	}
	// The assistant holds a token with the viewer's rights and can send any
	// header, a forged Origin and the viewer's cookie included; the decision
	// stays the viewer's.
	for _, cookie := range []bool{false, true} {
		r, _ := http.NewRequest("POST", w.srv.URL+"/api/assistant/proposals/"+pid+"/apply", strings.NewReader("{}"))
		r.Header.Set("Origin", "https://market.test")
		r.Header.Set("Content-Type", "application/json")
		if cookie {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: w.ids["viewer"]})
		}
		resp, err := bearer{w.tokens["viewer"]}.RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("a bearer token applied its own proposal (cookie %v): %d", cookie, resp.StatusCode)
		}
	}
	w.json(t, "editor", "POST", "/api/assistant/proposals/"+pid+"/apply", map[string]any{}, 404)
	applied := w.json(t, "viewer", "POST", "/api/assistant/proposals/"+pid+"/apply", map[string]any{}, 200)
	change := applied["change"].(map[string]any)["id"].(string)
	sp := w.json(t, "viewer", "GET", "/api/assistant/space", nil, 200)
	if dash := sp["dashboards"].([]any); len(dash) != 1 || dash[0].(map[string]any)["id"] != "my-open-deals" {
		t.Fatalf("the dashboard: %v", sp)
	}
	if _, err := w.f.Store.DB().Repo().ReadFile(assistant.SpacePath("viewer")); err != nil {
		t.Fatalf("the space is not in the data repository: %v", err)
	}
	if ws := w.json(t, "viewer", "GET", "/api/assistant/dashboards/my-open-deals/data", nil, 200)["widgets"].([]any); len(ws) != 2 {
		t.Fatalf("the widgets' data: %v", ws)
	}
	w.json(t, "viewer", "POST", "/api/assistant/proposals/"+pid+"/apply", map[string]any{}, 409)
	// Claude sees what the user did with its proposal and the change log.
	space, _ := callTool(t, viewer, "assistant_my_space", map[string]any{})
	if len(space["changes"].([]any)) != 1 {
		t.Fatalf("the change log over MCP: %v", space)
	}
	w.json(t, "viewer", "POST", "/api/assistant/changes/"+change+"/undo", map[string]any{}, 200)
	if sp := w.json(t, "viewer", "GET", "/api/assistant/space", nil, 200); len(sp["dashboards"].([]any)) != 0 {
		t.Fatalf("undo left the dashboard: %v", sp)
	}

	// The editor's Claude proposes a task; only the editor applies it.
	editor := w.claude(t, "editor")
	out, fail = callTool(t, editor, "assistant_propose_create_task", map[string]any{"input": map[string]any{"subject": "Review the pipeline before Monday"}})
	if fail != "" {
		t.Fatal(fail)
	}
	tid := out["proposal_id"].(string)
	w.json(t, "viewer", "POST", "/api/assistant/proposals/"+tid+"/apply", map[string]any{}, 404)
	applied = w.json(t, "editor", "POST", "/api/assistant/proposals/"+tid+"/apply", map[string]any{}, 200)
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

	// Discard with a reason, which the Claude reads back.
	out, _ = callTool(t, editor, "assistant_propose_rule", map[string]any{"rule": map[string]any{"id": "big", "name": "Big deal moves", "event": "deal.moved"}})
	w.json(t, "editor", "POST", "/api/assistant/proposals/"+out["proposal_id"].(string)+"/discard", map[string]any{"reason": "too noisy"}, 200)
	hist, _ := callTool(t, editor, "assistant_proposals", map[string]any{"status": "discarded"})
	if l := hist["proposals"].([]any); len(l) != 1 || l[0].(map[string]any)["note"] != "too noisy" {
		t.Fatalf("the discarded proposal: %v", hist)
	}

	// The company audit is the administrators'.
	if _, err := viewer.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "company_audit"}); err == nil {
		t.Fatal("a viewer got the company audit")
	}
	res, err := w.claude(t, "root").GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "company_audit"})
	if err != nil || !strings.Contains(res.Messages[0].Content.(*mcp.TextContent).Text, "company audit of aemarket") {
		t.Fatalf("the admin's company audit: %v", err)
	}
}

// TestAssistantAlertOnDealMove: a rule the user's Claude proposed and the
// user applied alerts them when someone else moves a matching deal.
func TestAssistantAlertOnDealMove(t *testing.T) {
	w := newAssistantWorld(t)
	out, fail := callTool(t, w.claude(t, "viewer"), "assistant_propose_rule", map[string]any{"rule": map[string]any{
		"id": "big-deal-moves", "name": "A deal over 50,000 moves", "event": "deal.moved",
		"conditions": []map[string]any{{"field": "amount_report", "op": "gt", "value": 50000}},
	}})
	if fail != "" {
		t.Fatal(fail)
	}
	w.json(t, "viewer", "POST", "/api/assistant/proposals/"+out["proposal_id"].(string)+"/apply", map[string]any{}, 200)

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

// TestProposedTaskSaysEverything: the deal, the company and the note of a
// proposed task are in the words the user decides by.
func TestProposedTaskSaysEverything(t *testing.T) {
	w := newAssistantWorld(t)
	co, err := w.f.Svc.CreateCompany("root", service.CompanyInput{Name: salestest.Str("Acme")})
	if err != nil {
		t.Fatal(err)
	}
	p, err := w.f.Svc.CreatePipeline("root", service.PipelineInput{Name: salestest.Str("Sales"), Stages: &[]service.StageInput{{Name: salestest.Str("Open")}}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := w.f.Svc.CreateDeal("editor", service.DealInput{Title: salestest.Str("Platform"), CompanyID: &co.ID, PipelineID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	editor := w.claude(t, "editor")
	in := map[string]any{"subject": "Call them", "due": "2026-12-28", "deal_id": d.ID, "company_id": co.ID, "note": "Ask about the budget."}
	out, fail := callTool(t, editor, "assistant_propose_create_task", map[string]any{"input": in})
	if fail != "" {
		t.Fatal(fail)
	}
	list := w.json(t, "editor", "GET", "/api/assistant/proposals?status=pending", nil, 200)["proposals"].([]any)
	want := "Create the task “Call them” due 2026-12-28 for the deal “Platform” about Acme, with the note: Ask about the budget."
	if got := list[0].(map[string]any)["summary"]; got != want {
		t.Errorf("the summary is %q, want %q", got, want)
	}
	w.json(t, "editor", "POST", "/api/assistant/proposals/"+out["proposal_id"].(string)+"/discard", map[string]any{}, 200)
	for field, v := range map[string]any{"deal_id": "ghost", "company_id": "ghost", "owner": "viewer", "Note": "hidden"} {
		if out, fail := callTool(t, editor, "assistant_propose_create_task", map[string]any{"input": map[string]any{"subject": "x", field: v}}); fail == "" {
			t.Errorf("%s=%v was accepted: %v", field, v, out)
		}
	}
}
