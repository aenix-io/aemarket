package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestTasksOverHTTP(t *testing.T) {
	f := salestest.New(t)
	reader := serve(t, f, service.Visitor{Login: "tim", CanRead: true})
	salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: salestest.Str("Call"), Kind: salestest.Str("call"), Due: salestest.Str("2026-11-30")}))
	salestest.Must[model.Activity](t)(f.Svc.CreateActivity("kvaps", service.ActivityInput{Subject: salestest.Str("Theirs")}))
	code, out := call(t, reader, "GET", "/api/crm/tasks?owner=me", nil)
	tasks, _ := out["tasks"].([]any)
	if code != http.StatusOK || len(tasks) != 1 || out["today"] != "2026-12-01" {
		t.Fatalf("mine: %d %v", code, out)
	}
	if first, _ := tasks[0].(map[string]any); first["overdue"] != true || first["subject"] != "Call" {
		t.Fatalf("the task view %v", first)
	}
	if code, out := call(t, reader, "GET", "/api/crm/tasks?kind=call,task", nil); code != http.StatusOK || len(out["tasks"].([]any)) != 2 {
		t.Fatalf("everyone's calls and tasks: %d %v", code, out)
	}
	if code, out := call(t, reader, "GET", "/api/crm/tasks?status=done", nil); code != http.StatusOK || len(out["tasks"].([]any)) != 0 {
		t.Fatalf("done: %d %v", code, out)
	}
	if code, _ := call(t, reader, "GET", "/api/crm/tasks?status=later", nil); code != http.StatusBadRequest {
		t.Fatalf("a bad status: %d", code)
	}
	if code, _ := call(t, reader, "GET", "/api/crm/tasks?kind=party", nil); code != http.StatusBadRequest {
		t.Fatalf("a bad kind: %d", code)
	}
}
