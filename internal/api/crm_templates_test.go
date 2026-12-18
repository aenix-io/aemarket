package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestMailTemplatesOverHTTP(t *testing.T) {
	f := salestest.New(t)
	reader := serve(t, f, service.Visitor{Login: "ann", CanRead: true})
	writer := serve(t, f, service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true})
	admin := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})

	if code, _ := call(t, reader, "POST", "/api/crm/mail-templates", map[string]any{"name": "x", "body": "y"}); code != http.StatusForbidden {
		t.Fatalf("a reader writes no template: %d", code)
	}
	code, tpl := call(t, writer, "POST", "/api/crm/mail-templates", map[string]any{"id": "mine", "name": "Recap", "subject": "Recap", "body": "Hi {{first_name}}"})
	if code != http.StatusCreated || tpl["id"] == "mine" || tpl["created_by"] != "kvaps" {
		t.Fatalf("create: %d %v", code, tpl)
	}
	id := tpl["id"].(string)
	if code, _ := call(t, writer, "POST", "/api/crm/mail-templates", map[string]any{"name": "No body"}); code != http.StatusBadRequest {
		t.Fatalf("a template without a body: %d", code)
	}
	if code, out := call(t, writer, "PUT", "/api/crm/mail-templates/"+id, map[string]any{"name": "Recap", "body": "Hello"}); code != http.StatusOK || out["body"] != "Hello" {
		t.Fatalf("edit: %d %v", code, out)
	}
	if code, list := callList(t, reader, "/api/crm/mail-templates"); code != http.StatusOK || len(list) != 1 {
		t.Fatalf("list: %d %v", code, list)
	}
	if code, _ := call(t, writer, "POST", "/api/crm/mail-templates/import-pipedrive", nil); code != http.StatusForbidden {
		t.Fatalf("only an administrator brings templates from Pipedrive: %d", code)
	}
	if code, out := call(t, admin, "POST", "/api/crm/mail-templates/import-pipedrive", nil); code != http.StatusOK || out["added"] != float64(2) {
		t.Fatalf("import: %d %v", code, out)
	}
	if code, _ := call(t, writer, "DELETE", "/api/crm/mail-templates/"+id, nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code, list := callList(t, reader, "/api/crm/mail-templates"); code != http.StatusOK || len(list) != 2 {
		t.Fatalf("after delete: %d %v", code, list)
	}
}
