package service_test

import (
	"context"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// A conversation imported from Pipedrive and then synced is one thread, and
// the address it had opens it.
func TestSyncMergesTheImportedThread(t *testing.T) {
	w := newMailWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	// The fake's messages are all of this time.
	const at = "2025-12-01T10:00:00Z"
	imported := model.MailThread{ID: "p1", PipedriveID: 11, Owner: "tim", Shared: true, Subject: "Pricing", At: at, DealID: "", PersonIDs: []string{w.anna.ID}, Messages: []model.MailMessage{
		{PipedriveID: 1, From: "anna@acme.com", To: []string{"tim@aenix.io"}, At: "2025-05-01T10:00:00Z", Subject: "Pricing", BodyText: "old"},
		{PipedriveID: 2, From: "anna@acme.com", To: []string{"tim@aenix.io"}, At: at, Subject: "Pricing", BodyText: "Our offer"},
	}}
	file := model.File{ID: "fp", Name: "a.png", SHA256: "aa", At: at, ThreadID: "p1", PipedriveID: 7}
	if err := w.f.Store.Apply("import", "import", store.Change{CRM: store.CRMChange{Mail: []model.MailThread{imported}, Files: []model.File{file}}}); err != nil {
		t.Fatal(err)
	}
	w.g.add(gmailMsg{id: "m1", thread: "t1", from: "Anna <anna@acme.com>", to: "tim@aenix.io", subject: "Re: Pricing", msgID: "<a1@acme.com>", html: "<p>Our offer</p>"})
	if err := svc.SyncMail(ctx, ""); err != nil {
		t.Fatal(err)
	}
	d := w.f.Store.Data()
	if len(d.CRM.Mail) != 1 || len(d.CRM.Mail[0].Messages) != 2 || d.CRM.Mail[0].GmailThreadID != "t1" || d.CRM.Mail[0].Shared || d.CRM.Mail[0].PipedriveID != 11 ||
		len(d.CRM.Files) != 1 || d.CRM.Files[0].ThreadID != d.CRM.Mail[0].ID {
		t.Fatalf("merged: %+v %+v", d.CRM.Mail, d.CRM.Files)
	}
	tim := service.Visitor{Login: "tim", CanRead: true, CanWrite: true}
	got := salestest.Must[service.MailThreadView](t)(svc.MailThreadWithFiles(tim, "p1"))
	if got.ID != d.CRM.Mail[0].ID || len(got.Files) != 1 {
		t.Fatalf("the old address: %+v", got)
	}
	if _, err := svc.MailThreadWithFiles(service.Visitor{Login: "kvaps", CanRead: true}, "p1"); err == nil {
		t.Fatal("the old address is as private as the thread")
	}
	if x := salestest.Must[model.MailThread](t)(svc.LinkThread(tim, "p1", service.ThreadLinkInput{DealID: salestest.Str("d1")})); x.ID != got.ID || x.DealID != "d1" || !x.DealPicked {
		t.Fatalf("linked by the old address: %+v", x)
	}
	// The sync gives a message the import brought its Gmail id, no copy.
	w.g.mu.Lock()
	w.g.msgs = nil
	w.g.mu.Unlock()
	x := w.f.Store.Data().CRM.Mail[0]
	x.Messages = append([]model.MailMessage(nil), x.Messages...)
	x.Messages[1].GmailID, x.Messages[1].MessageID = "", ""
	if err := w.f.Store.Apply("tim", "forget", store.Change{CRM: store.CRMChange{Mail: []model.MailThread{x}}}); err != nil {
		t.Fatal(err)
	}
	w.g.add(gmailMsg{id: "m1", thread: "t1", from: "Anna <anna@acme.com>", to: "tim@aenix.io", subject: "Re: Pricing", msgID: "<a1@acme.com>", html: "<p>Our offer</p>"})
	ms := w.f.Store.Data().CRM.MailSync
	ms[0].Cursor = "0"
	if err := w.f.Store.Apply("tim", "rewind", store.Change{CRM: store.CRMChange{MailSync: &ms}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncMail(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if x := w.f.Store.Data().CRM.Mail[0]; len(x.Messages) != 2 || x.Messages[1].GmailID != "m1" {
		t.Fatalf("read again: %+v", x.Messages)
	}
}
