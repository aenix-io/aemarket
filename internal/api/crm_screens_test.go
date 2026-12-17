package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The routes the Forms and Mail screens read: the configuration alone, the
// form builder's preview and the thread list.
func TestCRMScreenRoutes(t *testing.T) {
	f := salestest.New(t)
	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	tim := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})

	code, cfg := call(t, reader, "GET", "/api/crm/config", nil)
	if code != http.StatusOK || cfg["lists"] == nil {
		t.Fatalf("config: %d %v", code, cfg)
	}
	if _, ok := cfg["deals"]; ok {
		t.Fatal("the configuration carries no deals")
	}

	form := map[string]any{"slug": "contact", "title": "Talk to us", "language": "de", "target": map[string]any{"kind": "none"},
		"fields": []any{map[string]any{"key": "email", "label": "Work <email>", "type": "email", "required": true, "help": "We answer in a day"}}}
	code, out := call(t, reader, "POST", "/api/crm/forms/preview", form)
	html, _ := out["html"].(string)
	if code != http.StatusOK || !strings.Contains(html, `class="aemarket-form__title">Talk to us<`) || !strings.Contains(html, "Work &lt;email&gt;") ||
		!strings.Contains(html, "We answer in a day") || !strings.Contains(html, `lang="de"`) {
		t.Fatalf("preview: %d %s", code, html)
	}
	if strings.Contains(html, "_token") {
		t.Fatal("a preview carries no guard token")
	}
	if code, _ := call(t, reader, "POST", "/api/crm/forms/preview", map[string]any{"slug": "x", "path": "/f/x"}); code != http.StatusBadRequest {
		t.Fatalf("an unknown key is refused: %d", code)
	}

	_, co := call(t, tim, "POST", "/api/companies", map[string]any{"name": "Acme"})
	_, anna := call(t, tim, "POST", "/api/people", map[string]any{"name": "Anna", "company_id": co["id"]})
	threads := []model.MailThread{
		{ID: "t1", Subject: "PoC scope", At: "2026-12-02T10:00:00Z", Participants: []string{"anna@acme.com"}, CompanyID: co["id"].(string),
			PersonIDs: []string{anna["id"].(string)}, DealID: "d1", MailboxID: "m1",
			Messages: []model.MailMessage{{From: "tim@aenix.io", At: "2026-12-01T10:00:00Z", BodyText: "Hi", Sent: true},
				{From: "anna@acme.com", At: "2026-12-02T10:00:00Z", BodyText: "Thanks,   we can\nstart on Monday \u034f\u200c\ufeff \u00ad", FileIDs: []string{"f1", "f2"}}}},
		{ID: "t2", Subject: "Invoice", At: "2026-12-03T10:00:00Z", Participants: []string{"bob@other.org"}, MailboxID: "m2",
			Messages: []model.MailMessage{{From: "bob@other.org", At: "2026-12-03T10:00:00Z", BodyText: "Please pay"}}},
	}
	deal := model.Deal{ID: "d1", Title: "Acme PoC", Status: model.DealOpen, CompanyID: co["id"].(string)}
	if err := f.Store.Apply("tim", "mail", store.Change{Mailboxes: []model.Mailbox{{ID: "m1", Email: "tim@aenix.io", Owner: "tim"}, {ID: "m2", Email: "k@aenix.io", Owner: "kvaps"}},
		CRM: store.CRMChange{Mail: threads, Deals: []model.Deal{deal}}}); err != nil {
		t.Fatal(err)
	}
	list := func(q string) map[string]any {
		t.Helper()
		code, out := call(t, tim, "GET", "/api/crm/mail/threads"+q, nil)
		if code != http.StatusOK {
			t.Fatalf("threads%s: %d %v", q, code, out)
		}
		return out
	}
	ids := func(out map[string]any) string {
		var xs []string
		for _, x := range out["threads"].([]any) {
			xs = append(xs, x.(map[string]any)["id"].(string))
		}
		return strings.Join(xs, ",")
	}
	all := list("")
	if all["total"] != 2.0 || ids(all) != "t2,t1" {
		t.Fatalf("newest first: %v", all)
	}
	first := all["threads"].([]any)[1].(map[string]any)
	if first["deal"] != "Acme PoC" || first["company"] != "Acme" || first["people"].([]any)[0] != "Anna" || first["messages"] != 2.0 ||
		first["attachments"] != 2.0 || first["excerpt"] != "Thanks, we can start on Monday" || first["from"] != "anna@acme.com" {
		t.Fatalf("brief: %v", first)
	}
	if _, ok := first["body_html"]; ok {
		t.Fatal("a brief carries no bodies")
	}
	for q, want := range map[string]string{
		"?link=unlinked": "t2", "?link=linked": "t1", "?deal_id=d1": "t1", "?mine=1": "t1", "?mailbox_id=m2": "t2",
		"?q=monday": "t1", "?q=OTHER.ORG": "t2", "?q=invoice": "t2", "?person_id=" + anna["id"].(string): "t1", "?limit=1&offset=1": "t1",
	} {
		if got := ids(list(q)); got != want {
			t.Errorf("%s: %s, want %s", q, got, want)
		}
	}
	pdf := model.File{ID: "f1", Name: "requirements.pdf", Size: 240, SHA256: "x", At: "2026-12-02", ThreadID: "t1"}
	if err := f.Store.Apply("tim", "file", store.Change{CRM: store.CRMChange{Files: []model.File{pdf}}}); err != nil {
		t.Fatal(err)
	}
	code, th := call(t, tim, "GET", "/api/crm/mail/threads/t1", nil)
	if code != http.StatusOK || len(th["messages"].([]any)) != 2 || len(th["files"].([]any)) != 1 || th["files"].([]any)[0].(map[string]any)["name"] != "requirements.pdf" {
		t.Fatalf("thread with files: %d %v", code, th)
	}
	if th["deal"] != "Acme PoC" || th["company"] != "Acme" || th["people"].([]any)[0] != "Anna" {
		t.Fatalf("thread names: %v", th)
	}
	if code, _ := call(t, tim, "GET", "/api/crm/mail/threads?link=maybe", nil); code != http.StatusBadRequest {
		t.Fatalf("an unknown link filter: %d", code)
	}
}
