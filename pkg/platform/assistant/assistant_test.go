package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// testProduct has three MCP tools: deals (read), salaries (read, admins
// only, refused by the tool like the real service) and wipe (a write that
// is not on the read list), and one action, create_task, for editors.
type testProduct struct {
	tasks []string
}

type empty struct{}

func (tp *testProduct) server(c Caller) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "deals", Description: "The deals."}, func(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, any, error) {
		return nil, map[string]any{"deals": []any{
			map[string]any{"id": "d1", "title": "Equinix", "amount": 50000.0, "owner": "alice", "stage": "won"},
			map[string]any{"id": "d2", "title": "Hetzner", "amount": "12000.50", "owner": "bob", "stage": "open"},
			map[string]any{"id": "d3", "title": "OVH", "amount": 8000.0, "owner": "alice", "stage": "open"},
		}, "total": 70000.5}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "salaries", Description: "Salaries."}, func(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, any, error) {
		if !c.Admin {
			return nil, nil, errors.New("salaries are visible to administrators only")
		}
		return nil, map[string]any{"people": []any{map[string]any{"name": "A", "salary": 100.0}}}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "wipe", Description: "Delete everything."}, func(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, any, error) {
		return nil, map[string]any{"wiped": true}, nil
	})
	return srv
}

func (tp *testProduct) product() Product {
	return Product{
		Name: "test", Title: "Test", About: "Deals live at /deals/<id>.",
		Tools: func(ctx context.Context, c Caller) (Toolset, error) {
			return MCPTools(ctx, tp.server(c), []string{"deals", "salaries"})
		},
		Catalog: Catalog{
			Sections: []Option{{ID: "crm", Label: "CRM"}, {ID: "sales", Label: "Dream 100"}},
			Landings: []Option{{ID: "/crm/deals", Label: "Deals"}},
			Screens: []Screen{{ID: "deals", Label: "Deals", Filters: []ScreenFilter{{ID: "owner", Label: "Owner", Values: []Option{{ID: "me", Label: "Mine"}, {ID: "all", Label: "Everyone's"}}}},
				Columns: []Option{{ID: "title"}, {ID: "amount"}}, Fields: []Option{{ID: "amount"}, {ID: "stage"}}}},
			Events: []Event{{ID: "deal.moved", Label: "A deal moves", Fields: []Option{{ID: "amount"}, {ID: "stage"}}}},
		},
		Actions: []Action{{
			Name: "create_task", Description: "Create a task.", NeedsWrite: true,
			InputSchema: schema(`{"type":"object","properties":{"subject":{"type":"string"}},"required":["subject"]}`),
			Summarize: func(c Caller, in json.RawMessage) (string, error) {
				var x struct{ Subject string }
				if err := json.Unmarshal(in, &x); err != nil || x.Subject == "" {
					return "", errors.New("a subject is required")
				}
				return "Create the task " + x.Subject, nil
			},
			Apply: func(ctx context.Context, c Caller, in json.RawMessage) (json.RawMessage, error) {
				var x struct{ Subject string }
				_ = json.Unmarshal(in, &x)
				tp.tasks = append(tp.tasks, x.Subject)
				return json.Marshal(x.Subject)
			},
			Undo: func(ctx context.Context, c Caller, undo json.RawMessage) error {
				var s string
				_ = json.Unmarshal(undo, &s)
				tp.tasks = slices.DeleteFunc(tp.tasks, func(t string) bool { return t == s })
				return nil
			},
		}},
	}
}

func newTest(t *testing.T) (*Assistant, *testProduct, *MemSpaces) {
	t.Helper()
	tp := &testProduct{}
	sp := &MemSpaces{}
	a := New(Config{Product: tp.product(), Spaces: sp, Files: &Files{Dir: t.TempDir()},
		Now: func() time.Time { return time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC) }})
	return a, tp, sp
}

var reader = Caller{Login: "bob", Read: true}
var editor = Caller{Login: "alice", Read: true, Write: true}
var admin = Caller{Login: "root", Read: true, Write: true, Admin: true}

// connect is the user's Claude: an MCP client connected to the product's
// server built for the caller, with the product's tools and the
// assistant's, as /mcp serves them.
func connect(t *testing.T, a *Assistant, tp *testProduct, c Caller) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srv := tp.server(c)
	a.AddMCP(srv, c)
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "claude", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close(); _ = ss.Close() })
	return cs
}

// call calls a tool and returns its JSON result, or the error text.
func call(t *testing.T, cs *mcp.ClientSession, name, args string) (out map[string]any, failed string) {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(args), &m); err != nil {
		t.Fatalf("args of %s: %v", name, err)
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: m})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		return nil, text
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s returned %q", name, text)
	}
	return out, ""
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range list.Tools {
		out = append(out, x.Name)
	}
	return out
}

func TestToolsOverMCP(t *testing.T) {
	a, tp, _ := newTest(t)
	got := toolNames(t, connect(t, a, tp, editor))
	for _, want := range []string{"deals", "assistant_my_space", "assistant_alerts", "assistant_preview_widget", "assistant_propose_dashboard", "assistant_propose_delete_dashboard", "assistant_propose_prefs", "assistant_propose_rule", "assistant_propose_delete_rule", "assistant_propose_create_task", "assistant_proposals", "assistant_withdraw_proposal"} {
		if !slices.Contains(got, want) {
			t.Fatalf("%s missing from %v", want, got)
		}
	}
	// A reader is not offered an action that needs edit rights.
	if slices.Contains(toolNames(t, connect(t, a, tp, reader)), "assistant_propose_create_task") {
		t.Fatal("a reader cannot propose a task")
	}
	// No read access, no assistant tools.
	if slices.ContainsFunc(toolNames(t, connect(t, a, tp, Caller{Login: "x"})), func(s string) bool { return strings.HasPrefix(s, "assistant_") }) {
		t.Fatal("no access, no assistant tools")
	}
}

func TestPreviewWidgetAsTheUser(t *testing.T) {
	a, tp, _ := newTest(t)
	cs := connect(t, a, tp, editor)
	out, fail := call(t, cs, "assistant_preview_widget", `{"widget":{"id":"w","kind":"kpi","title":"Open","source":{"tool":"deals","path":"deals"},"agg":"sum","field":"amount"}}`)
	if fail != "" || out["value"].(float64) != 70000.5 {
		t.Fatalf("preview: %v %s", out, fail)
	}
	if _, fail := call(t, cs, "assistant_preview_widget", `{"widget":{"id":"w","kind":"kpi","title":"x","source":{"tool":"wipe"}}}`); !strings.Contains(fail, "not a tool widgets can read") {
		t.Fatalf("a write tool is not a widget source: %s", fail)
	}
	out, _ = call(t, cs, "assistant_preview_widget", `{"widget":{"id":"w","kind":"table","title":"Pay","source":{"tool":"salaries","path":"people"}}}`)
	if !strings.Contains(out["error"].(string), "administrators only") {
		t.Fatalf("a widget reads with the user's rights: %v", out)
	}
}

const dashJSON = `{"dashboard":{"id":"my-pipeline","name":"My pipeline","pinned":true,"widgets":[
 {"id":"open","kind":"kpi","title":"Open","source":{"tool":"deals","path":"deals"},"filters":[{"field":"stage","op":"eq","value":"open"}],"agg":"sum","field":"amount","format":"money","link":"/deals"},
 {"id":"by-owner","kind":"chart","title":"By owner","source":{"tool":"deals","path":"deals"},"group_by":"owner","agg":"sum","field":"amount","link":"/deals?owner={key}"},
 {"id":"mine","kind":"table","title":"Mine","source":{"tool":"deals","path":"deals"},"filters":[{"field":"owner","op":"eq","value":"me"}],"columns":[{"field":"title"},{"field":"amount","format":"money"}],"sort":"amount","desc":true,"link":"/deals/{id}"}]}}`

func TestProposeListApplyAndUndo(t *testing.T) {
	a, tp, sp := newTest(t)
	cs := connect(t, a, tp, editor)
	for _, x := range [][2]string{
		{"assistant_propose_dashboard", dashJSON},
		{"assistant_propose_prefs", `{"patch":{"landing":"/crm/deals","screens":{"deals":{"filters":{"owner":"me"}}}},"summary":"Open on my deals","reason":"You open Deals first every morning."}`},
		{"assistant_propose_create_task", `{"input":{"subject":"Call Equinix"}}`},
		{"assistant_propose_rule", `{"rule":{"id":"big","name":"A deal over 50k moves","event":"deal.moved","conditions":[{"field":"amount","op":"gt","value":50000}]}}`},
	} {
		if out, fail := call(t, cs, x[0], x[1]); fail != "" || out["proposal_id"] == "" {
			t.Fatalf("%s: %s", x[0], fail)
		}
	}
	if sp.Commits != 0 || len(tp.tasks) != 0 {
		t.Fatal("nothing is written before Apply")
	}
	out, _ := call(t, cs, "assistant_proposals", `{"status":"pending"}`)
	if n := len(out["proposals"].([]any)); n != 4 {
		t.Fatalf("pending %d", n)
	}
	list, _ := a.Proposals(editor, StatusPending)
	if list[0].Kind != "rule" || list[2].Reason != "You open Deals first every morning." || len(list[3].Details) != 3 {
		t.Fatalf("newest first, with reason and details: %+v", list)
	}
	if n, _ := a.PendingCount(editor); n != 4 {
		t.Fatal(n)
	}
	// Another user sees none of them and cannot apply or discard them.
	if l, _ := a.Proposals(reader, ""); len(l) != 0 {
		t.Fatal("proposals are personal")
	}
	if _, _, err := a.ApplyProposal(context.Background(), reader, list[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's proposal: %v", err)
	}
	if _, err := a.DiscardProposal(admin, list[0].ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's proposal: %v", err)
	}
	for _, p := range list {
		if _, _, err := a.ApplyProposal(context.Background(), editor, p.ID); err != nil {
			t.Fatalf("apply %s: %v", p.Kind, err)
		}
	}
	if _, _, err := a.ApplyProposal(context.Background(), editor, list[0].ID); err == nil {
		t.Fatal("a proposal applies once")
	}
	s, _ := a.Space(editor)
	if len(s.Dashboards) != 1 || s.Prefs.Landing != "/crm/deals" || s.Prefs.Screens["deals"].Filters["owner"] != "me" || len(s.Rules) != 1 {
		t.Fatalf("space: %+v", s)
	}
	if !slices.Contains(s.Prefs.Pinned, "dashboard:my-pipeline") {
		t.Fatal("a pinned dashboard goes to the sidebar")
	}
	if len(tp.tasks) != 1 || len(s.Changes) != 4 || !s.Changes[0].ByAgent {
		t.Fatalf("tasks %v changes %+v", tp.tasks, s.Changes)
	}
	applied, _ := a.Proposals(editor, StatusApplied)
	if len(applied) != 4 || applied[0].ChangeID == "" {
		t.Fatalf("applied: %+v", applied)
	}
	// The dashboard's data, evaluated as the user.
	data, err := a.DashboardData(context.Background(), editor, "my-pipeline")
	if err != nil {
		t.Fatal(err)
	}
	if *data[0].Value != 20000.5 || data[0].Link != "/deals" {
		t.Fatalf("kpi: %+v", data[0])
	}
	if len(data[1].Points) != 2 || data[1].Points[0].Link != "/deals?owner=alice" {
		t.Fatalf("chart: %+v", data[1])
	}
	if len(data[2].Rows) != 2 || data[2].Rows[0].Link != "/deals/d1" {
		t.Fatalf("table for alice: %+v", data[2])
	}
	// The space as Claude reads it: the change log too.
	out, _ = call(t, cs, "assistant_my_space", `{}`)
	if len(out["changes"].([]any)) != 4 || len(out["dashboards"].([]any)) != 1 {
		t.Fatalf("my_space: %v", out)
	}
	// Undo every change, newest first.
	for i := len(s.Changes) - 1; i >= 0; i-- {
		if _, err := a.Undo(context.Background(), editor, s.Changes[i].ID); err != nil {
			t.Fatalf("undo %s: %v", s.Changes[i].Kind, err)
		}
	}
	s, _ = a.Space(editor)
	if len(s.Dashboards) != 0 || s.Prefs.Landing != "" || len(s.Rules) != 0 || len(tp.tasks) != 0 || len(s.Prefs.Pinned) != 0 {
		t.Fatalf("after undo: %+v tasks %v", s, tp.tasks)
	}
}

func TestDiscardAndWithdraw(t *testing.T) {
	a, tp, sp := newTest(t)
	cs := connect(t, a, tp, editor)
	one, _ := call(t, cs, "assistant_propose_rule", `{"rule":{"id":"big","name":"Big","event":"deal.moved"}}`)
	two, _ := call(t, cs, "assistant_propose_dashboard", dashJSON)
	p, err := a.DiscardProposal(editor, one["proposal_id"].(string), "I get these by mail")
	if err != nil || p.Status != StatusDiscarded || p.Note != "I get these by mail" {
		t.Fatalf("discard: %+v %v", p, err)
	}
	if _, _, err := a.ApplyProposal(context.Background(), editor, p.ID); err == nil {
		t.Fatal("a discarded proposal does not apply")
	}
	if _, fail := call(t, cs, "assistant_withdraw_proposal", `{"proposal_id":"`+two["proposal_id"].(string)+`","reason":"replaced"}`); fail != "" {
		t.Fatal(fail)
	}
	if _, fail := call(t, cs, "assistant_withdraw_proposal", `{"proposal_id":"nope"}`); !strings.Contains(fail, "no proposal") {
		t.Fatal(fail)
	}
	if n, _ := a.PendingCount(editor); n != 0 || sp.Commits != 0 {
		t.Fatalf("pending %d commits %d", n, sp.Commits)
	}
	out, _ := call(t, cs, "assistant_proposals", `{}`)
	if len(out["proposals"].([]any)) != 2 {
		t.Fatalf("history: %v", out)
	}
}

func TestBadProposalsGoBackToClaude(t *testing.T) {
	a, tp, _ := newTest(t)
	cs := connect(t, a, tp, editor)
	for _, x := range [][2]string{
		{"assistant_propose_dashboard", `{"dashboard":{"id":"x","name":"X","widgets":[{"id":"w","kind":"kpi","title":"W","source":{"tool":"wipe"}}]}}`},
		{"assistant_propose_dashboard", `{"dashboard":{"id":"x"},"extra":1}`},
		{"assistant_propose_prefs", `{"patch":{"landing":"https://evil.example"},"summary":"x"}`},
		{"assistant_propose_rule", `{"rule":{"id":"r","name":"R","event":"nope"}}`},
		{"assistant_propose_create_task", `{"input":{"subject":""}}`},
		{"assistant_propose_delete_rule", `{"rule_id":"none"}`},
	} {
		if _, fail := call(t, cs, x[0], x[1]); fail == "" {
			t.Fatalf("%s %s was accepted", x[0], x[1])
		}
	}
	if n, _ := a.PendingCount(editor); n != 0 {
		t.Fatal("nothing stored")
	}
}

func TestReaderCannotApplyAnAction(t *testing.T) {
	a, tp, _ := newTest(t)
	// A task proposed while the user could edit, applied after they lost
	// edit rights.
	cs := connect(t, a, tp, Caller{Login: "bob", Read: true, Write: true})
	out, _ := call(t, cs, "assistant_propose_create_task", `{"input":{"subject":"x"}}`)
	_, _, err := a.ApplyProposal(context.Background(), reader, out["proposal_id"].(string))
	var p *Problem
	if !errors.As(err, &p) || p.Status != 403 || len(tp.tasks) != 0 {
		t.Fatalf("a reader applying a task: %v", err)
	}
}

func TestPrompts(t *testing.T) {
	a, tp, _ := newTest(t)
	ctx := context.Background()
	prompts := func(c Caller) []string {
		list, err := connect(t, a, tp, c).ListPrompts(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range list.Prompts {
			out = append(out, p.Name)
		}
		return out
	}
	if got := prompts(editor); !slices.Contains(got, "dashboard") || !slices.Contains(got, "weekly_audit") || slices.Contains(got, "company_audit") {
		t.Fatalf("an editor's prompts: %v", got)
	}
	if got := prompts(admin); !slices.Contains(got, "company_audit") {
		t.Fatalf("an admin's prompts: %v", got)
	}
	// A non-admin cannot get the company audit, listed or not.
	if _, err := connect(t, a, tp, editor).GetPrompt(ctx, &mcp.GetPromptParams{Name: "company_audit"}); err == nil {
		t.Fatal("a non-admin got the company audit")
	}
	if _, err := a.PromptText(editor, "company_audit", nil); err == nil {
		t.Fatal("a non-admin got the company audit text")
	}
	// The dashboard prompt needs its topic and carries the product's facts.
	if _, err := connect(t, a, tp, editor).GetPrompt(ctx, &mcp.GetPromptParams{Name: "dashboard"}); err == nil {
		t.Fatal("dashboard without about")
	}
	res, err := connect(t, a, tp, editor).GetPrompt(ctx, &mcp.GetPromptParams{Name: "dashboard", Arguments: map[string]string{"about": "my open deals"}})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Messages[0].Content.(*mcp.TextContent).Text
	if !strings.Contains(text, "my open deals") || !strings.Contains(text, "Deals live at /deals/<id>.") || !strings.Contains(text, "alice") {
		t.Fatal(text)
	}
	// The company audit remembers when it was last started.
	first, err := a.PromptText(admin, "company_audit", nil)
	if err != nil || !strings.Contains(first, "no company audit before") {
		t.Fatal(first, err)
	}
	second, _ := a.PromptText(admin, "company_audit", nil)
	if !strings.Contains(second, "started on 2026-12-19T10:00:00Z by root") {
		t.Fatal(second)
	}
}

func TestHTTPProposals(t *testing.T) {
	a, tp, _ := newTest(t)
	mux := http.NewServeMux()
	who := func(r *http.Request) (Caller, error) {
		switch r.Header.Get("X-User") {
		case "alice":
			return editor, nil
		case "bob":
			return reader, nil
		}
		return Caller{}, errors.New("anonymous")
	}
	a.Register(mux, who)
	do := func(user, method, path, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-User", user)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	out, _ := call(t, connect(t, a, tp, editor), "assistant_propose_rule", `{"rule":{"id":"big","name":"Big","event":"deal.moved"}}`)
	id := out["proposal_id"].(string)
	if code, st := do("alice", "GET", Prefix+"/status", ""); code != 200 || st["pending"].(float64) != 1 || len(st["prompts"].([]any)) != 2 {
		t.Fatalf("status %d %v", code, st)
	}
	if code, _ := do("", "GET", Prefix+"/proposals", ""); code != 401 {
		t.Fatal(code)
	}
	if code, l := do("alice", "GET", Prefix+"/proposals?status=pending", ""); code != 200 || len(l["proposals"].([]any)) != 1 {
		t.Fatalf("%d %v", code, l)
	}
	if code, _ := do("bob", "POST", Prefix+"/proposals/"+id+"/apply", "{}"); code != 404 {
		t.Fatalf("bob applying alice's proposal: %d", code)
	}
	if code, r := do("alice", "POST", Prefix+"/proposals/"+id+"/apply", "{}"); code != 200 || r["change"].(map[string]any)["undoable"] != true {
		t.Fatalf("apply %d %v", code, r)
	}
	if code, _ := do("alice", "POST", Prefix+"/proposals/"+id+"/discard", "{}"); code != 409 {
		t.Fatalf("discarding an applied proposal: %d", code)
	}
}

func TestAlerts(t *testing.T) {
	a, _, _ := newTest(t)
	if _, err := a.SetPrefs(editor, Prefs{}, ""); err != nil {
		t.Fatal(err)
	}
	_, _, err := a.change(editor, false, "rule", "big", "alert", func(s *Space) (any, error) {
		return putRule(s, Rule{ID: "big", Name: "Big deal moves", Event: "deal.moved", Conditions: []Filter{{Field: "amount", Op: "gt", Value: 50000}}}, a.cfg.Product.Catalog)
	})
	if err != nil {
		t.Fatal(err)
	}
	a.Notify(Occurrence{Event: "deal.moved", Title: "small", Fields: map[string]any{"amount": 100.0}, Actor: "bob"}, nil)
	a.Notify(Occurrence{Event: "deal.moved", Title: "Equinix moved to Won", Link: "/deals/d1", Fields: map[string]any{"amount": "60000"}, Actor: "bob"}, nil)
	a.Notify(Occurrence{Event: "deal.moved", Title: "own move", Fields: map[string]any{"amount": 90000.0}, Actor: "alice"}, nil)
	a.Notify(Occurrence{Event: "deal.moved", Title: "no longer allowed", Fields: map[string]any{"amount": 90000.0}}, func(string) bool { return false })
	list, _ := a.Alerts(editor)
	if len(list) != 1 || list[0].Title != "Equinix moved to Won" || list[0].Link != "/deals/d1" || list[0].Read {
		t.Fatalf("alerts: %+v", list)
	}
	_ = a.ReadAlerts(editor, nil)
	list, _ = a.Alerts(editor)
	if !list[0].Read {
		t.Fatal("read")
	}
	if subs, _ := a.cfg.Files.Subscribers(); len(subs) != 1 {
		t.Fatalf("subscribers %v", subs)
	}
}

func TestSafeNames(t *testing.T) {
	if p := SpacePath("oidc:a@b.c"); !strings.HasPrefix(p, "assistant/users/oidc_a_b.c-") || strings.Contains(p, "..") {
		t.Fatal(p)
	}
	if SpacePath("../../x") == SpacePath("x") || strings.Contains(SpacePath("../../x"), "/..") {
		t.Fatal("a login cannot leave its folder or collide")
	}
}
