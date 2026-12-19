package assistant

import (
	"bufio"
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
		Suggestions: []string{"How are the deals?"},
		Tools: func(ctx context.Context, c Caller) (Toolset, error) {
			return MCPTools(ctx, tp.server(c), []ReadTool{{Name: "deals", Label: "Reading deals"}, {Name: "salaries", Label: "Reading salaries"}})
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

func newTest(t *testing.T, script func(req ModelRequest) ModelReply) (*Assistant, *FakeModel, *testProduct, *MemSpaces) {
	t.Helper()
	tp := &testProduct{}
	fm := &FakeModel{Reply: script}
	sp := &MemSpaces{}
	a := New(Config{Product: tp.product(), Model: fm, ModelID: "fake", Spaces: sp, Files: &Files{Dir: t.TempDir()},
		Now: func() time.Time { return time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC) }})
	return a, fm, tp, sp
}

func toolUse(id, name, input string) Block {
	return Block{Type: "tool_use", ID: id, Name: name, Input: json.RawMessage(input)}
}

type events struct{ list []string }

func (e *events) emit(ev string, data any) {
	raw, _ := json.Marshal(data)
	e.list = append(e.list, ev+" "+string(raw))
}

func (e *events) has(prefix string) bool {
	return slices.ContainsFunc(e.list, func(s string) bool { return strings.HasPrefix(s, prefix) })
}

var reader = Caller{Login: "bob", Read: true}
var editor = Caller{Login: "alice", Read: true, Write: true}
var admin = Caller{Login: "root", Read: true, Write: true, Admin: true}

func TestToolRoutingAndAllowlist(t *testing.T) {
	a, fm, _, _ := newTest(t, func(req ModelRequest) ModelReply {
		if res := LastToolResults(req); len(res) > 0 {
			return ModelReply{Blocks: []Block{{Type: "text", Text: "Open pipeline is [20,000.50](/deals)."}}}
		}
		return ModelReply{Blocks: []Block{toolUse("t1", "deals", `{}`)}}
	})
	var ev events
	if err := a.Ask(context.Background(), editor, "", "how is the pipeline?", "/crm", ev.emit); err != nil {
		t.Fatal(err)
	}
	req := fm.Requests[0]
	var tools []string
	for _, s := range req.Tools {
		tools = append(tools, s.Name)
	}
	if !slices.Contains(tools, "deals") || slices.Contains(tools, "wipe") {
		t.Fatalf("the model sees %v: deals must be offered and wipe not", tools)
	}
	if !slices.Contains(tools, "propose_create_task") || !slices.Contains(tools, "propose_dashboard") {
		t.Fatalf("an editor gets the propose tools, got %v", tools)
	}
	res := LastToolResults(fm.Requests[1])
	if len(res) != 1 || res[0].IsError || !strings.Contains(res[0].Text, "Equinix") {
		t.Fatalf("the tool result is %+v", res)
	}
	if !ev.has(`tool {"id":"t1","label":"Reading deals","name":"deals","status":"done"}`) || !ev.has("done") || !ev.has(`text {"delta":"Open `) {
		t.Fatalf("events: %v", ev.list)
	}
	if !strings.Contains(req.System, "Deals live at /deals/<id>.") || !strings.Contains(req.System, "alice") {
		t.Fatal("the system prompt carries the product's routes and the user")
	}
	if got := req.Messages[0].Blocks; len(got) != 2 || !strings.Contains(got[1].Text, "/crm") {
		t.Fatalf("the question carries the screen: %+v", got)
	}
	list, _ := a.cfg.Files.Conversations(editor.Login)
	if len(list) != 1 || list[0].Title != "how is the pipeline?" {
		t.Fatalf("history: %+v", list)
	}
	conv, _ := a.cfg.Files.Conversation(editor.Login, list[0].ID)
	if len(conv.Turns) != 4 {
		t.Fatalf("the transcript has %d turns, want question, call, result, answer", len(conv.Turns))
	}
	// A follow-up replays the transcript unchanged and appends.
	fm.Reply = func(req ModelRequest) ModelReply {
		return ModelReply{Blocks: []Block{{Type: "text", Text: "Yes."}}}
	}
	if err := a.Ask(context.Background(), editor, conv.ID, "and?", "", ev.emit); err != nil {
		t.Fatal(err)
	}
	last := fm.Requests[len(fm.Requests)-1]
	if len(last.Messages) != 5 || LastUserText(last) != "and?" {
		t.Fatalf("the follow-up sends %d messages", len(last.Messages))
	}
}

func TestPermissionsOfTheCaller(t *testing.T) {
	a, fm, _, _ := newTest(t, func(req ModelRequest) ModelReply {
		if res := LastToolResults(req); len(res) > 0 {
			return ModelReply{Blocks: []Block{{Type: "text", Text: "done"}}}
		}
		return ModelReply{Blocks: []Block{toolUse("t1", "salaries", `{}`), toolUse("t2", "wipe", `{}`), toolUse("t3", "propose_create_task", `{"subject":"x"}`)}}
	})
	if err := a.Ask(context.Background(), reader, "", "salaries?", "", func(string, any) {}); err != nil {
		t.Fatal(err)
	}
	for _, s := range fm.Requests[0].Tools {
		if s.Name == "propose_create_task" {
			t.Fatal("a reader is not offered an editor's action")
		}
	}
	res := LastToolResults(fm.Requests[1])
	if len(res) != 3 {
		t.Fatalf("results: %+v", res)
	}
	for _, r := range res {
		if !r.IsError {
			t.Fatalf("a reader's %s call must fail: %+v", r.ID, r)
		}
	}
	if !strings.Contains(res[0].Text, "administrators only") || !strings.Contains(res[1].Text, `no tool "wipe"`) {
		t.Fatalf("results: %+v", res)
	}
	// An administrator reads the salaries through the same tool.
	fm.Requests = nil
	fm.Reply = func(req ModelRequest) ModelReply {
		if res := LastToolResults(req); len(res) > 0 {
			return ModelReply{Blocks: []Block{{Type: "text", Text: "done"}}}
		}
		return ModelReply{Blocks: []Block{toolUse("t1", "salaries", `{}`)}}
	}
	if err := a.Ask(context.Background(), admin, "", "salaries?", "", func(string, any) {}); err != nil {
		t.Fatal(err)
	}
	if r := LastToolResults(fm.Requests[1]); r[0].IsError || !strings.Contains(r[0].Text, "salary") {
		t.Fatalf("an admin reads salaries: %+v", r)
	}
	if err := a.Ask(context.Background(), Caller{Login: "x"}, "", "hi", "", func(string, any) {}); err == nil {
		t.Fatal("a caller without read access is refused")
	}
}

const dashJSON = `{"dashboard":{"id":"my-pipeline","name":"My pipeline","pinned":true,"widgets":[
 {"id":"open","kind":"kpi","title":"Open","source":{"tool":"deals","path":"deals"},"filters":[{"field":"stage","op":"eq","value":"open"}],"agg":"sum","field":"amount","format":"money","link":"/deals"},
 {"id":"by-owner","kind":"chart","title":"By owner","source":{"tool":"deals","path":"deals"},"group_by":"owner","agg":"sum","field":"amount","link":"/deals?owner={key}"},
 {"id":"mine","kind":"table","title":"Mine","source":{"tool":"deals","path":"deals"},"filters":[{"field":"owner","op":"eq","value":"me"}],"columns":[{"field":"title"},{"field":"amount","format":"money"}],"sort":"amount","desc":true,"link":"/deals/{id}"}]}}`

func TestProposeThenApplyAndUndo(t *testing.T) {
	a, _, tp, sp := newTest(t, func(req ModelRequest) ModelReply {
		if res := LastToolResults(req); len(res) > 0 {
			return ModelReply{Blocks: []Block{{Type: "text", Text: "Proposed."}}}
		}
		return ModelReply{Blocks: []Block{
			toolUse("t1", "propose_dashboard", dashJSON),
			toolUse("t2", "propose_preferences", `{"patch":{"landing":"/crm/deals","screens":{"deals":{"filters":{"owner":"me"}}}},"summary":"Open on my deals"}`),
			toolUse("t3", "propose_create_task", `{"subject":"Call Equinix"}`),
			toolUse("t4", "propose_alert_rule", `{"rule":{"id":"big","name":"A deal over 50k moves","event":"deal.moved","conditions":[{"field":"amount","op":"gt","value":50000}]}}`),
		}}
	})
	var ev events
	if err := a.Ask(context.Background(), editor, "", "make me a dashboard", "", ev.emit); err != nil {
		t.Fatal(err)
	}
	if sp.Commits != 0 || len(tp.tasks) != 0 {
		t.Fatal("nothing is written before Apply")
	}
	list, _ := a.cfg.Files.Conversations(editor.Login)
	conv, _ := a.cfg.Files.Conversation(editor.Login, list[0].ID)
	if len(conv.Proposals) != 4 || strings.Count(strings.Join(ev.list, "\n"), "proposal ") != 4 {
		t.Fatalf("proposals: %+v", conv.Proposals)
	}
	for _, p := range conv.Proposals {
		if _, _, err := a.ApplyProposal(context.Background(), editor, conv.ID, p.ID); err != nil {
			t.Fatalf("apply %s: %v", p.Kind, err)
		}
	}
	if _, _, err := a.ApplyProposal(context.Background(), editor, conv.ID, conv.Proposals[0].ID); err == nil {
		t.Fatal("a proposal applies once")
	}
	s, _ := a.Space(editor)
	if len(s.Dashboards) != 1 || s.Prefs.Landing != "/crm/deals" || s.Prefs.Screens["deals"].Filters["owner"] != "me" || len(s.Rules) != 1 {
		t.Fatalf("space: %+v", s)
	}
	if !slices.Contains(s.Prefs.Pinned, "dashboard:my-pipeline") {
		t.Fatal("a pinned dashboard goes to the sidebar")
	}
	if len(tp.tasks) != 1 || len(s.Changes) != 4 {
		t.Fatalf("tasks %v changes %d", tp.tasks, len(s.Changes))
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
	if _, err := a.Undo(context.Background(), editor, s.Changes[0].ID); err == nil {
		t.Fatal("a change is undone once")
	}
	// A reader cannot apply an editor's action that was proposed to them.
	conv.Proposals = append(conv.Proposals, Proposal{ID: "p9", Kind: "action:create_task", Payload: json.RawMessage(`{"subject":"x"}`), Status: "pending"})
	_ = a.cfg.Files.SaveConversation(reader.Login, conv)
	_, _, err = a.ApplyProposal(context.Background(), reader, conv.ID, "p9")
	var p *Problem
	if !errors.As(err, &p) || p.Status != 403 {
		t.Fatalf("a reader applying a task: %v", err)
	}
}

func TestBadProposalsGoBackToTheModel(t *testing.T) {
	a, fm, _, _ := newTest(t, func(req ModelRequest) ModelReply {
		if res := LastToolResults(req); len(res) > 0 {
			return ModelReply{Blocks: []Block{{Type: "text", Text: "ok"}}}
		}
		return ModelReply{Blocks: []Block{
			toolUse("t1", "propose_dashboard", `{"dashboard":{"id":"x","name":"X","widgets":[{"id":"w","kind":"kpi","title":"W","source":{"tool":"wipe"}}]}}`),
			toolUse("t2", "propose_preferences", `{"patch":{"hidden":["nope"]},"summary":"s"}`),
			toolUse("t3", "propose_preferences", `{"patch":{"colour":"red"},"summary":"s"}`),
			toolUse("t4", "preview_widget", `{"widget":{"id":"w","kind":"kpi","title":"Total","source":{"tool":"deals","path":"total"}}}`),
		}}
	})
	if err := a.Ask(context.Background(), editor, "", "x", "", func(string, any) {}); err != nil {
		t.Fatal(err)
	}
	res := LastToolResults(fm.Requests[1])
	if !res[0].IsError || !strings.Contains(res[0].Text, "not a read tool") {
		t.Fatalf("a widget on a write tool: %+v", res[0])
	}
	if !res[1].IsError || !strings.Contains(res[1].Text, "not a section") {
		t.Fatalf("an unknown section: %+v", res[1])
	}
	if !res[2].IsError || !strings.Contains(res[2].Text, "unknown field") {
		t.Fatalf("an unknown field: %+v", res[2])
	}
	if res[3].IsError || !strings.Contains(res[3].Text, `"value":70000.5`) {
		t.Fatalf("preview: %+v", res[3])
	}
}

func TestNotConnected(t *testing.T) {
	a := New(Config{Product: (&testProduct{}).product(), Spaces: &MemSpaces{}, Files: &Files{Dir: t.TempDir()}})
	if err := a.Ask(context.Background(), editor, "", "hi", "", func(string, any) {}); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("err = %v", err)
	}
	mux := http.NewServeMux()
	a.Register(mux, func(*http.Request) (Caller, error) { return editor, nil })
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", Prefix+"/status", nil))
	if !strings.Contains(rec.Body.String(), `"connected":false`) {
		t.Fatalf("status: %s", rec.Body)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", Prefix+"/ask", strings.NewReader(`{"text":"hi"}`)))
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "not connected") {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	// The space still works without a model.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", Prefix+"/prefs", strings.NewReader(`{"prefs":{"density":"compact"}}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"density":"compact"`) {
		t.Fatalf("prefs: %d %s", rec.Code, rec.Body)
	}
}

func TestHTTPStream(t *testing.T) {
	a, _, _, _ := newTest(t, func(req ModelRequest) ModelReply {
		if res := LastToolResults(req); len(res) > 0 {
			return ModelReply{Blocks: []Block{{Type: "text", Text: "Two deals are open."}}}
		}
		return ModelReply{Blocks: []Block{toolUse("t1", "deals", `{}`)}}
	})
	mux := http.NewServeMux()
	a.Register(mux, func(*http.Request) (Caller, error) { return editor, nil })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	resp, err := http.Post(srv.URL+Prefix+"/ask", "application/json", strings.NewReader(`{"text":"open deals?"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("content type %q", resp.Header.Get("Content-Type"))
	}
	var evs []string
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if ev, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
			evs = append(evs, ev)
		}
	}
	got := strings.Join(slices.Compact(evs), ",")
	if got != "conversation,text,tool,text,done" {
		t.Fatalf("events %s", got)
	}
}

func TestAlerts(t *testing.T) {
	a, _, _, _ := newTest(t, nil)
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
	f := &Files{Dir: t.TempDir()}
	if _, err := f.Conversation("a", "../../etc"); !errors.Is(err, ErrNotFound) {
		t.Fatal("conversation ids are checked")
	}
}
