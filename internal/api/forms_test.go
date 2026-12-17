package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestFormsOverHTTP(t *testing.T) {
	f := salestest.New(t)
	admin := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	writer := serve(t, f, service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true})
	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	p := salestest.Must[model.Pipeline](t)(f.Svc.CreatePipeline("tim", service.PipelineInput{Name: salestest.Str("Talks"),
		Stages: &[]service.StageInput{{Name: salestest.Str("Submitted")}}}))
	form := map[string]any{"slug": "cfp", "title": "CFP", "active": true, "review": true,
		"fields": []any{
			map[string]any{"key": "name", "label": "Name", "type": "text", "required": true, "maps_to": "person.name"},
			map[string]any{"key": "email", "label": "Email", "type": "email", "required": true, "maps_to": "person.email"},
		},
		"target": map[string]any{"kind": "deal", "pipeline_id": p.ID, "stage_id": p.Stages[0].ID}}
	if code, out := call(t, writer, "POST", "/api/crm/forms", form); code != http.StatusForbidden || out["code"] != "adminRequired" {
		t.Fatalf("a writer makes no form: %d %v", code, out)
	}
	bad := map[string]any{"slug": "Bad Slug", "title": "", "fields": []any{}, "target": map[string]any{"kind": "deal"}}
	if code, out := call(t, admin, "POST", "/api/crm/forms", bad); code != http.StatusBadRequest || out["code"] != "invalidForm" {
		t.Fatalf("checked before saving: %d %v", code, out)
	}
	code, fv := call(t, admin, "POST", "/api/crm/forms", form)
	if code != http.StatusCreated || fv["path"] != "/f/cfp" {
		t.Fatalf("form: %d %v", code, fv)
	}
	if code, out := call(t, admin, "POST", "/api/crm/forms", form); code != http.StatusConflict || out["code"] != "slugTaken" {
		t.Fatalf("slug unique: %d %v", code, out)
	}
	form["title"] = "CFP 2027"
	if code, out := call(t, admin, "PUT", "/api/crm/forms/cfp", form); code != http.StatusOK || out["title"] != "CFP 2027" || out["id"] != fv["id"] {
		t.Fatalf("edit: %d %v", code, out)
	}
	if code, out := call(t, reader, "GET", "/api/crm/forms/cfp", nil); code != http.StatusOK || out["slug"] != "cfp" {
		t.Fatalf("read: %d %v", code, out)
	}

	fm, _ := f.Svc.FormBySlug("cfp")
	sub, err := f.Svc.Submit(context.Background(), fm, map[string]any{"name": "Ann", "email": "ann@example.org"}, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if code, out := call(t, admin, "DELETE", "/api/crm/forms/cfp", nil); code != http.StatusConflict || out["code"] != "formHasSubmissions" {
		t.Fatalf("a form with submissions stays: %d %v", code, out)
	}

	// Blind reviews over HTTP.
	if code, out := call(t, admin, "POST", "/api/crm/submissions/"+sub.ID+"/review", map[string]any{"score": 5}); code != http.StatusOK || out["blind"] != false {
		t.Fatalf("review: %d %v", code, out)
	}
	_, got := call(t, writer, "GET", "/api/crm/submissions/"+sub.ID, nil)
	stats := got["stats"].(map[string]any)
	if got["blind"] != true || stats["average"] != nil || stats["count"] != 1.0 || got["reviews"] != nil {
		t.Fatalf("kvaps sees no score before reviewing: %v", got)
	}
	code, got = call(t, writer, "POST", "/api/crm/submissions/"+sub.ID+"/review", map[string]any{"score": 1, "comment": "off topic"})
	stats = got["stats"].(map[string]any)
	if code != http.StatusOK || got["blind"] != false || stats["average"] != 3.0 || stats["split"] != true || len(got["reviews"].([]any)) != 2 {
		t.Fatalf("after reviewing: %d %v", code, got)
	}
	if code, _ := call(t, reader, "POST", "/api/crm/submissions/"+sub.ID+"/review", map[string]any{"score": 3}); code != http.StatusForbidden {
		t.Fatalf("a reader reviews nothing: %d", code)
	}
	if code, out := call(t, writer, "POST", "/api/crm/submissions/"+sub.ID+"/status", map[string]any{"status": "processed"}); code != http.StatusOK || out["status"] != "processed" {
		t.Fatalf("status: %d %v", code, out)
	}
	if _, list := callList(t, reader, "/api/crm/submissions?form=cfp&sort=score"); len(list) != 1 || list[0].(map[string]any)["form_slug"] != "cfp" {
		t.Fatalf("list: %v", list)
	}
	if code, _ := call(t, reader, "GET", "/api/crm/submissions?status=odd", nil); code != http.StatusBadRequest {
		t.Fatalf("an unknown status: %d", code)
	}

	// The bell of the notify logins; the dashboard; the mail settings.
	if code, out := call(t, reader, "GET", "/api/crm/dashboard?pipeline_id="+p.ID+"&from=2026-07-01", nil); code != http.StatusOK || out["from"] != "2026-07-01" {
		t.Fatalf("dashboard: %d %v", code, out)
	}
	if code, out := call(t, reader, "GET", "/api/crm/dashboard?segment=odd", nil); code != http.StatusBadRequest {
		t.Fatalf("an unknown segment: %d %v", code, out)
	}
	if code, out := call(t, writer, "PUT", "/api/crm/settings", map[string]any{"remind_by_mail": true}); code != http.StatusForbidden {
		t.Fatalf("admin only: %d %v", code, out)
	}
	if code, out := call(t, admin, "PUT", "/api/crm/settings", map[string]any{"remind_by_mail": true}); code != http.StatusBadRequest {
		t.Fatalf("a mailbox is needed: %d %v", code, out)
	}
	if code, out := call(t, admin, "PUT", "/api/crm/settings", map[string]any{"remind_by_mail": false, "service_mailbox": ""}); code != http.StatusOK || out["remind_by_mail"] != false {
		t.Fatalf("settings: %d %v", code, out)
	}
	salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: salestest.Str("Call"), Due: salestest.Str("2026-12-01")}))
	if _, err := f.Svc.RemindTick(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, bell := call(t, admin, "GET", "/api/crm/notifications", nil)
	ns := bell["notifications"].([]any)
	if bell["unseen"] != 1.0 || len(ns) != 1 {
		t.Fatalf("bell: %v", bell)
	}
	if code, out := call(t, writer, "POST", "/api/crm/notifications/seen", map[string]any{"ids": []string{ns[0].(map[string]any)["id"].(string)}}); code != http.StatusNotFound {
		t.Fatalf("another user's notification: %d %v", code, out)
	}
	if code, out := call(t, admin, "POST", "/api/crm/notifications/seen", map[string]any{}); code != http.StatusOK || out["seen"] != 1.0 {
		t.Fatalf("seen: %d %v", code, out)
	}
	if _, bell := call(t, admin, "GET", "/api/crm/notifications?all=1", nil); bell["unseen"] != 0.0 || len(bell["notifications"].([]any)) != 1 {
		t.Fatalf("all: %v", bell)
	}
}
