package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// TestMailThreadPrivacy: a thread is its owner's unless shared. Others do
// not list or open it, see it on a timeline only as a private thread of
// its owner with its date, and cannot open its attachments; admins see
// everything; only the owner or an admin shares it.
func TestMailThreadPrivacy(t *testing.T) {
	f := salestest.New(t)
	owner := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	editor := serve(t, f, service.Visitor{Login: "valera", CanRead: true, CanWrite: true})
	viewer := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	admin := serve(t, f, service.Visitor{Login: "boss", CanRead: true, CanWrite: true, CanAdmin: true})

	_, co := call(t, owner, "POST", "/api/companies", map[string]any{"name": "Acme"})
	coID := co["id"].(string)
	threads := []model.MailThread{
		{ID: "synced", Subject: "Our price", At: "2026-12-02T10:00:00Z", Participants: []string{"anna@acme.com"}, CompanyID: coID, MailboxID: "m1",
			Messages: []model.MailMessage{{From: "anna@acme.com", At: "2026-12-02T10:00:00Z", BodyText: "Secret terms", FileIDs: []string{"att"}}}},
		{ID: "imported", Subject: "Old deal", At: "2026-11-01T10:00:00Z", CompanyID: coID, Owner: "tim", PipedriveID: 7,
			Messages: []model.MailMessage{{From: "x@acme.com", BodyText: "Imported body"}}},
		{ID: "orphan", Subject: "Nobody's", At: "2026-10-01T10:00:00Z", CompanyID: coID,
			Messages: []model.MailMessage{{From: "y@acme.com", BodyText: "Orphan body"}}},
		{ID: "team", Subject: "Shared plan", At: "2026-12-03T10:00:00Z", CompanyID: coID, MailboxID: "m1", Shared: true,
			Messages: []model.MailMessage{{From: "tim@aenix.io", BodyText: "Everyone reads this"}}},
	}
	att := model.File{ID: "att", Name: "terms.pdf", Size: 3, SHA256: "x", At: "2026-12-02", ThreadID: "synced", CompanyID: coID}
	if err := f.Store.Apply("tim", "mail", store.Change{Mailboxes: []model.Mailbox{{ID: "m1", Email: "tim@aenix.io", Owner: "tim"}},
		CRM: store.CRMChange{Mail: threads, Files: []model.File{att}}}); err != nil {
		t.Fatal(err)
	}

	count := func(who string, total float64, srvCode int, out map[string]any) {
		t.Helper()
		if srvCode != http.StatusOK || out["total"] != total {
			t.Fatalf("%s lists: %d %v", who, srvCode, out)
		}
	}
	code, out := call(t, owner, "GET", "/api/crm/mail/threads", nil)
	count("the owner", 3, code, out) // synced, imported, team
	code, out = call(t, editor, "GET", "/api/crm/mail/threads", nil)
	count("another editor", 1, code, out) // team
	code, out = call(t, viewer, "GET", "/api/crm/mail/threads?q=secret", nil)
	count("a viewer searching a private body", 0, code, out)
	code, out = call(t, admin, "GET", "/api/crm/mail/threads", nil)
	count("an admin", 4, code, out)

	for _, id := range []string{"synced", "imported", "orphan"} {
		if code, out := call(t, editor, "GET", "/api/crm/mail/threads/"+id, nil); code != http.StatusForbidden || out["code"] != "privateThread" {
			t.Fatalf("another user opens %s: %d %v", id, code, out)
		}
	}
	if code, out := call(t, owner, "GET", "/api/crm/mail/threads/synced", nil); code != http.StatusOK || out["subject"] != "Our price" || out["owner"] != "tim" {
		t.Fatalf("the owner opens it: %d %v", code, out)
	}
	if code, _ := call(t, admin, "GET", "/api/crm/mail/threads/orphan", nil); code != http.StatusOK {
		t.Fatalf("an admin opens a thread without an owner: %d", code)
	}
	if code, out := call(t, editor, "GET", "/api/files/att", nil); code != http.StatusForbidden {
		t.Fatalf("another user downloads a private attachment: %d %v", code, out)
	}
	if code, _ := call(t, editor, "POST", "/api/crm/mail/draft", map[string]any{"thread_id": "synced"}); code != http.StatusForbidden {
		t.Fatalf("another user drafts from a private thread: %d", code)
	}
	if code, _ := call(t, editor, "PATCH", "/api/crm/mail/threads/synced", map[string]any{"person_ids": []string{}}); code != http.StatusForbidden {
		t.Fatalf("another user relinks a private thread: %d", code)
	}

	// The timeline: the private threads stay, redacted, with their owner.
	code, tl := callList(t, editor, "/api/crm/timeline?company_id="+coID)
	if code != http.StatusOK {
		t.Fatalf("timeline: %d", code)
	}
	seen := map[string]map[string]any{}
	for _, x := range tl {
		e := x.(map[string]any)
		if e["kind"] == "file" {
			t.Fatalf("a private attachment on another user's timeline: %v", e)
		}
		if m, ok := e["mail"].(map[string]any); ok {
			seen[m["id"].(string)] = m
		}
	}
	if len(seen) != 4 {
		t.Fatalf("timeline threads: %v", seen)
	}
	for id, m := range seen {
		private := id != "team"
		if (m["private"] == true) != private {
			t.Fatalf("%s private=%v", id, m["private"])
		}
		if private && (m["subject"] != "" && m["subject"] != nil || len(m["messages"].([]any)) != 0 || m["participants"] != nil) {
			t.Fatalf("%s leaks: %v", id, m)
		}
	}
	if seen["synced"]["owner"] != "tim" || seen["synced"]["at"] != "2026-12-02T10:00:00Z" || seen["imported"]["owner"] != "tim" {
		t.Fatalf("redacted threads keep owner and date: %v %v", seen["synced"], seen["imported"])
	}
	code, tl = callList(t, admin, "/api/crm/timeline?company_id="+coID)
	for _, x := range tl {
		if m, ok := x.(map[string]any)["mail"].(map[string]any); ok && m["private"] == true {
			t.Fatalf("an admin sees a redacted thread: %d %v", code, m)
		}
	}

	// Sharing: not by another user, yes by the owner; then everyone reads it.
	if code, out := call(t, editor, "PATCH", "/api/crm/mail/threads/team", map[string]any{"shared": false}); code != http.StatusForbidden {
		t.Fatalf("another user unshares: %d %v", code, out)
	}
	if code, out := call(t, owner, "PATCH", "/api/crm/mail/threads/synced", map[string]any{"shared": true}); code != http.StatusOK || out["shared"] != true {
		t.Fatalf("the owner shares: %d %v", code, out)
	}
	if code, _ := call(t, editor, "GET", "/api/crm/mail/threads/synced", nil); code != http.StatusOK {
		t.Fatalf("a shared thread opens for the team: %d", code)
	}
	if code, out := call(t, admin, "PATCH", "/api/crm/mail/threads/imported", map[string]any{"shared": true}); code != http.StatusOK || out["shared"] != true {
		t.Fatalf("an admin shares: %d %v", code, out)
	}
}
