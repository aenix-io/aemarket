package mcptools_test

import (
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestMCPCRM(t *testing.T) {
	f := salestest.New(t)
	p := salestest.Must[model.Pipeline](t)(f.Svc.CreatePipeline("tim", service.PipelineInput{Name: salestest.Str("Sales"), Stages: &[]service.StageInput{
		{Name: salestest.Str("Qualified"), Probability: new(int)}, {Name: salestest.Str("Proposal")}}}))
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	anna := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), CompanyID: &co.ID}))
	cs := connectMCP(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})

	d, isErr := callTool(t, cs, "crm_create_deal", map[string]any{"title": "Acme platform", "company_id": co.ID, "person_ids": []string{anna.ID},
		"pipeline_id": p.ID, "amount": 12000, "currency": "USD", "billing": "annual"})
	if isErr || d["company"] != "Acme" || d["arr"] != 12000.0 || d["people"].([]any)[0] != "Anna" {
		t.Fatalf("create: %v", d)
	}
	id := d["id"].(string)
	if up, isErr := callTool(t, cs, "crm_update_deal", map[string]any{"deal_id": id, "next_step": "Send the proposal", "next_step_at": "2026-12-03"}); isErr || up["next_step"] != "Send the proposal" {
		t.Fatalf("update: %v", up)
	}
	if mv, isErr := callTool(t, cs, "crm_move_deal", map[string]any{"deal_id": id, "stage_id": p.Stages[1].ID}); isErr || mv["stage_name"] != "Proposal" {
		t.Fatalf("move: %v", mv)
	}
	if _, isErr := callTool(t, cs, "crm_move_deal", map[string]any{"deal_id": id, "outcome": "lost", "lost_reason": "Bored"}); !isErr {
		t.Fatal("a lost reason off the list")
	}
	if mv, isErr := callTool(t, cs, "crm_move_deal", map[string]any{"deal_id": id, "outcome": "won"}); isErr || mv["status"] != "won" {
		t.Fatalf("won: %v", mv)
	}
	a, isErr := callTool(t, cs, "crm_add_activity", map[string]any{"kind": "meeting", "subject": "Kick-off", "due": "2026-12-02", "deal_id": id, "person_ids": []string{anna.ID}})
	if isErr || a["company_id"] != co.ID {
		t.Fatalf("activity: %v", a)
	}
	if done, isErr := callTool(t, cs, "crm_complete_activity", map[string]any{"activity_id": a["id"], "note": "signed"}); isErr || done["done"] != true {
		t.Fatalf("complete: %v", done)
	}
	if n, isErr := callTool(t, cs, "crm_add_note", map[string]any{"body": "Champion: Anna", "deal_id": id}); isErr || n["company_id"] != co.ID {
		t.Fatalf("note: %v", n)
	}
	list, _ := callTool(t, cs, "crm_deals", map[string]any{"status": "won"})
	if len(list["deals"].([]any)) != 1 || len(list["pipelines"].([]any)) != 1 {
		t.Fatalf("deals: %v", list)
	}
	one, _ := callTool(t, cs, "crm_deal", map[string]any{"deal_id": id})
	// The meeting, its met touch with Anna and the note.
	if len(one["timeline"].([]any)) != 3 || one["pipeline"].(map[string]any)["name"] != "Sales" {
		t.Fatalf("deal: %v", one)
	}
	tl, _ := callTool(t, cs, "crm_timeline", map[string]any{"person_id": anna.ID})
	if len(tl["timeline"].([]any)) != 2 {
		t.Fatalf("timeline: %v", tl)
	}
	if _, isErr := callTool(t, cs, "crm_create_deal", map[string]any{"handover": true, "company_id": co.ID}); !isErr {
		t.Fatal("a hand-over before a commercial answer")
	}

	reader := connectMCP(t, f, service.Visitor{Login: "ro", CanRead: true})
	if _, isErr := callTool(t, reader, "crm_add_note", map[string]any{"body": "x", "deal_id": id}); !isErr {
		t.Fatal("a reader writes no note")
	}
	if list, isErr := callTool(t, reader, "crm_deals", map[string]any{}); isErr || len(list["deals"].([]any)) != 1 {
		t.Fatalf("a reader lists the deals: %v", list)
	}
}

// TestMCPMailPrivacy: the MCP tools read threads through the same rule as
// REST: another user's private thread is redacted on the timeline and
// cannot be drafted from.
func TestMCPMailPrivacy(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	th := model.MailThread{ID: "t1", Subject: "Our price", At: "2026-12-02T10:00:00Z", CompanyID: co.ID, Owner: "tim",
		Messages: []model.MailMessage{{From: "anna@acme.com", BodyText: "Secret terms"}}}
	if err := f.Store.Apply("tim", "mail", store.Change{CRM: store.CRMChange{Mail: []model.MailThread{th}}}); err != nil {
		t.Fatal(err)
	}
	other := connectMCP(t, f, service.Visitor{Login: "valera", CanRead: true, CanWrite: true})
	tl, isErr := callTool(t, other, "crm_timeline", map[string]any{"company_id": co.ID})
	if isErr || len(tl["timeline"].([]any)) != 1 {
		t.Fatalf("timeline: %v", tl)
	}
	m := tl["timeline"].([]any)[0].(map[string]any)["mail"].(map[string]any)
	if m["private"] != true || m["owner"] != "tim" || m["subject"] != nil && m["subject"] != "" || len(m["messages"].([]any)) != 0 {
		t.Fatalf("another user's private thread: %v", m)
	}
	if _, isErr := callTool(t, other, "crm_mail_draft", map[string]any{"thread_id": "t1"}); !isErr {
		t.Fatal("another user drafts from a private thread")
	}
	owner := connectMCP(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	if d, isErr := callTool(t, owner, "crm_mail_draft", map[string]any{"thread_id": "t1"}); isErr || d["subject"] != "Our price" {
		t.Fatalf("the owner drafts: %v", d)
	}
}
