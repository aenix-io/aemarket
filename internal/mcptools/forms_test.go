package mcptools_test

import (
	"context"
	"testing"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestMCPForms(t *testing.T) {
	f := salestest.New(t)
	p := salestest.Must[model.Pipeline](t)(f.Svc.CreatePipeline("tim", service.PipelineInput{Name: salestest.Str("Talks"),
		Stages: &[]service.StageInput{{Name: salestest.Str("Submitted")}}}))
	fv := salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", model.Form{Slug: "cfp", Title: "CFP", Active: true, Review: true,
		Fields: []model.FormField{{Key: "email", Label: "Email", Type: model.FieldEmail, Required: true, MapsTo: "person.email"}},
		Target: model.FormTarget{Kind: model.TargetDeal, PipelineID: p.ID, StageID: p.Stages[0].ID}}))
	sub, err := f.Svc.Submit(context.Background(), fv.Form, map[string]any{"email": "ann@example.org"}, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(vis("tim"), sub.ID, service.ReviewInput{Score: 4}))
	cs := connectMCP(t, f, service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true})

	out, isErr := callTool(t, cs, "crm_forms", map[string]any{"form": "cfp"})
	if isErr || len(out["forms"].([]any)) != 1 || out["forms"].([]any)[0].(map[string]any)["submissions"] != 1.0 {
		t.Fatalf("forms: %v", out)
	}
	if _, isErr := callTool(t, cs, "crm_forms", map[string]any{"form": "nope"}); !isErr {
		t.Fatal("an unknown form")
	}
	out, _ = callTool(t, cs, "crm_submissions", map[string]any{"form": "cfp"})
	s0 := out["submissions"].([]any)[0].(map[string]any)
	if s0["blind"] != true || s0["stats"].(map[string]any)["average"] != nil {
		t.Fatalf("blind before reviewing: %v", s0)
	}
	r, isErr := callTool(t, cs, "crm_review", map[string]any{"submission_id": sub.ID, "score": 2, "comment": "meh"})
	if isErr || r["blind"] != false || r["stats"].(map[string]any)["average"] != 3.0 {
		t.Fatalf("review: %v", r)
	}
	out, isErr = callTool(t, cs, "crm_submissions", map[string]any{"submission_id": sub.ID, "set_status": "processed"})
	if isErr || out["submissions"].([]any)[0].(map[string]any)["status"] != "processed" {
		t.Fatalf("set status: %v", out)
	}
	if _, isErr := callTool(t, cs, "crm_submissions", map[string]any{"set_status": "processed"}); !isErr {
		t.Fatal("set_status needs an id")
	}
	d, isErr := callTool(t, cs, "crm_dashboard", map[string]any{"pipeline_ids": []string{p.ID}})
	if isErr || len(d["pipelines"].([]any)) != 1 || len(d["forms"].([]any)) != 1 {
		t.Fatalf("dashboard: %v", d)
	}
	// The committee: a conflict, then the admin closes the review and decides.
	if _, isErr := callTool(t, cs, "crm_cfp", map[string]any{"action": "declare_conflict", "submission_id": sub.ID, "reason": "a friend"}); isErr {
		t.Fatal("declare")
	}
	if _, isErr := callTool(t, cs, "crm_review", map[string]any{"submission_id": sub.ID, "abstain": true}); !isErr {
		t.Fatal("a conflicted reviewer does not review")
	}
	if _, isErr := callTool(t, cs, "crm_cfp", map[string]any{"action": "withdraw_conflict", "submission_id": sub.ID}); isErr {
		t.Fatal("withdraw")
	}
	if _, isErr := callTool(t, cs, "crm_cfp", map[string]any{"action": "close_review", "form": "cfp"}); !isErr {
		t.Fatal("admins only")
	}
	adm := connectMCP(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	if out, isErr := callTool(t, adm, "crm_cfp", map[string]any{"action": "close_review", "form": "cfp"}); isErr || out["review_closed_at"] == "" {
		t.Fatalf("close: %v", out)
	}
	if out, isErr := callTool(t, adm, "crm_cfp", map[string]any{"action": "decide", "submission_id": sub.ID, "decision": "accepted"}); isErr || out["decision"] != "accepted" {
		t.Fatalf("decide: %v", out)
	}
	if out, isErr := callTool(t, adm, "crm_cfp", map[string]any{"action": "preview_decisions", "form": "cfp"}); isErr || len(out["mails"].([]any)) != 1 {
		t.Fatalf("preview: %v", out)
	}
	if _, isErr := callTool(t, adm, "crm_cfp", map[string]any{"action": "send_decisions", "form": "cfp"}); !isErr {
		t.Fatal("no service mailbox")
	}
	if _, isErr := callTool(t, adm, "crm_cfp", map[string]any{"action": "dance"}); !isErr {
		t.Fatal("unknown action")
	}
	ro := connectMCP(t, f, service.Visitor{Login: "ro", CanRead: true})
	if _, isErr := callTool(t, ro, "crm_review", map[string]any{"submission_id": sub.ID, "score": 3}); !isErr {
		t.Fatal("a reader reviews nothing")
	}
}

// vis is a user who reads and writes; admin also administers.
func vis(login string) service.Visitor {
	return service.Visitor{Login: login, CanRead: true, CanWrite: true}
}
