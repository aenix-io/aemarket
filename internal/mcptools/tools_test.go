package mcptools_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/mcptools"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func connectMCP(t *testing.T, f *salestest.Fixture, v service.Visitor) *mcp.ClientSession {
	t.Helper()
	srv := mcp.NewServer(&mcp.Implementation{Name: "aeman", Version: "test"}, nil)
	mcptools.AddTools(srv, f.Svc, func(context.Context) (service.Visitor, error) { return v, nil })
	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(context.Background(), t1, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args any) (map[string]any, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var out map[string]any
	if res.StructuredContent != nil {
		b, _ := json.Marshal(res.StructuredContent)
		_ = json.Unmarshal(b, &out)
	}
	return out, res.IsError
}

func TestMCPResearchLoop(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme"), Domain: salestest.Str("acme.com")}))
	cs := connectMCP(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})

	batch, isErr := callTool(t, cs, "sales_research_batch", map[string]any{})
	if isErr || batch["remaining"].(float64) != 1 || !strings.Contains(batch["rules"].(string), "sales_mark_researched") {
		t.Fatalf("batch: %v", batch)
	}
	added, _ := callTool(t, cs, "sales_add_signals", map[string]any{"signals": []map[string]any{
		{"company_id": co.ID, "category": "hiring", "title": "Hiring three SREs", "url": "https://jobs/1", "relevance": 2},
	}})
	if added["added"].(float64) != 1 {
		t.Fatalf("added: %v", added)
	}
	callTool(t, cs, "sales_mark_researched", map[string]any{"companies": []map[string]any{{"company_id": co.ID, "note": "hiring SREs"}}})
	batch, _ = callTool(t, cs, "sales_research_batch", map[string]any{})
	if batch["remaining"].(float64) != 0 {
		t.Fatalf("a researched company leaves today's research: %v", batch)
	}
	today, _ := callTool(t, cs, "sales_today", map[string]any{})
	if len(today["batch"].([]any)) != 1 {
		t.Fatalf("but stays in today's batch, passed: %v", today)
	}

	ro := connectMCP(t, f, service.Visitor{Login: "ro", CanRead: true})
	if _, isErr := callTool(t, ro, "sales_log_touch", map[string]any{"kind": "like", "company_id": co.ID}); !isErr {
		t.Fatal("a reader's write tool call must fail")
	}
}

func TestMCPFeedbackContentAndActions(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	p := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), CompanyID: &co.ID}))
	salestest.Must[model.Feedback](t)(f.Svc.CreateFeedback("anna", service.FeedbackInput{Element: "map.panel", Route: "/map", Text: "Bigger buttons"}))
	cs := connectMCP(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})

	list, _ := callTool(t, cs, "sales_feedback_list", map[string]any{})
	items := list["feedback"].([]any)
	if len(items) != 1 {
		t.Fatalf("list: %v", list)
	}
	id := items[0].(map[string]any)["id"].(string)
	if out, isErr := callTool(t, cs, "sales_feedback_reply", map[string]any{"id": id, "text": "How big?"}); isErr || len(out["replies"].([]any)) != 1 {
		t.Fatalf("reply: %v", out)
	}
	if out, isErr := callTool(t, cs, "sales_feedback_close", map[string]any{"id": id, "reply": "Panel buttons are 40px now"}); isErr || out["status"] != "done" {
		t.Fatalf("close: %v", out)
	}
	if list, _ := callTool(t, cs, "sales_feedback_list", map[string]any{}); len(list["feedback"].([]any)) != 0 {
		t.Fatalf("no open ones left: %v", list)
	}
	if list, _ := callTool(t, cs, "sales_feedback_list", map[string]any{"status": "all"}); len(list["feedback"].([]any)) != 1 {
		t.Fatalf("all: %v", list)
	}

	if out, isErr := callTool(t, cs, "sales_add_content", map[string]any{"title": "For Anna", "kind": "article", "published_at": "2026-11-30", "person_ids": []string{p.ID}}); isErr || out["id"] == "" {
		t.Fatalf("add content: %v", out)
	}
	if out, _ := callTool(t, cs, "sales_content", map[string]any{"target": p.ID}); len(out["content"].([]any)) != 1 {
		t.Fatalf("content: %v", out)
	}
	acts, _ := callTool(t, cs, "sales_actions", map[string]any{})
	share := groupOf(acts, "share")
	if share["kind"] != "share" || len(share["items"].([]any)) != 1 || share["items"].([]any)[0].(map[string]any)["person"] != "Anna" {
		t.Fatalf("actions: %v", share)
	}
	if acts, _ := callTool(t, cs, "sales_actions", map[string]any{"segment": "science"}); len(groupOf(acts, "share")["items"].([]any)) != 0 {
		t.Fatal("the segment filter")
	}
	dos, _ := callTool(t, cs, "sales_dossier", map[string]any{"person_id": p.ID})
	if len(dos["history"].([]any)) != 26 || len(dos["content"].([]any)) != 1 {
		t.Fatalf("dossier: %v", dos)
	}

	// Bob, cold at a company of today's batch, is due his first comment;
	// Anna, already in the share group, is not listed twice.
	salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Bob"), CompanyID: &co.ID}))
	acts, _ = callTool(t, cs, "sales_actions", map[string]any{})
	start := groupOf(acts, "start")
	if start["kind"] != "start" || start["title"] != "Start warming" || len(start["items"].([]any)) != 1 {
		t.Fatalf("start: %v", start)
	}
	if row := start["items"].([]any)[0].(map[string]any); row["person"] != "Bob" || row["company"] != "Acme" || row["touch"] != "comment_post" {
		t.Fatalf("start row: %v", row)
	}
}

// groupOf is the action group of a kind in a sales_actions answer.
func groupOf(acts map[string]any, kind string) map[string]any {
	for _, g := range acts["groups"].([]any) {
		if m := g.(map[string]any); m["kind"] == kind {
			return m
		}
	}
	return map[string]any{"items": []any{}}
}
