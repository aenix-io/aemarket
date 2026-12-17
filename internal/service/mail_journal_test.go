package service_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

// restarted is a second server over the same store, mailbox and journal,
// as the next instance after a deploy or a crash.
func restarted(w *mailWorld) *service.Service {
	svc := salestest.NewService(w.f.Store, nil)
	svc.V3, svc.CRMMail, svc.Files, svc.Now = w.f.Svc.V3, w.f.Svc.CRMMail, w.f.Svc.Files, w.f.Svc.Now
	return svc
}

func waitStatus(t *testing.T, svc *service.Service, id, want string) service.PendingMail {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		p, err := svc.PendingMailStatus("tim", id)
		if err == nil && p.Status == want {
			return p
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %+v %v, want %s", id, p, err, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (g *fakeGmail) sentCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.sent)
}

// A held message survives a shutdown and a restart: the next instance
// keeps it held for the rest of its window (Undo still works there) and
// then sends it; one whose window passed during the downtime goes at once;
// one that was being sent when the server died is reported, not resent.
func TestHeldMailSurvivesRestart(t *testing.T) {
	w := newMailWorld(t)
	svc := w.f.Svc
	now := salestest.Today
	svc.Now = func() time.Time { return now }
	svc.CRMMail.JournalDir = filepath.Join(t.TempDir(), "journal")
	svc.CRMMail.UndoDelay = time.Hour
	if err := svc.SyncMail(context.Background(), "tim"); err != nil {
		t.Fatal(err)
	}
	in := service.MailSendInput{MailboxID: "mb1", To: []string{"anna@acme.com"}, Subject: "Proposal", BodyText: "Here it is"}
	keep := salestest.Must[service.PendingMail](t)(svc.SendMail("tim", in))
	undo := salestest.Must[service.PendingMail](t)(svc.SendMail("tim", in))
	sent0 := w.g.sentCount()
	// SIGTERM: nothing goes, everything stays held.
	svc.StopMail(time.Second)
	if w.g.sentCount() != sent0 {
		t.Fatal("a shutdown sent the held messages")
	}

	next := restarted(w)
	if n, err := next.RecoverMail(); err != nil || n != 2 {
		t.Fatalf("recover: %d %v", n, err)
	}
	// Undo across the deploy.
	if c, err := next.CancelMail("tim", undo.ID); err != nil || c.Status != service.MailCancelled {
		t.Fatalf("undo after a restart: %+v %v", c, err)
	}
	if p := salestest.Must[service.PendingMail](t)(next.PendingMailStatus("tim", keep.ID)); p.Status != service.MailPending {
		t.Fatalf("still held: %+v", p)
	}
	next.StopMail(time.Second)

	// The window passed while the server was down: the third instance
	// sends it at once, exactly once.
	now = now.Add(2 * time.Hour)
	third := restarted(w)
	if n, err := third.RecoverMail(); err != nil || n != 1 {
		t.Fatalf("recover: %d %v", n, err)
	}
	p := waitStatus(t, third, keep.ID, service.MailSent)
	if p.ThreadID == "" || w.g.sentCount() != sent0+1 {
		t.Fatalf("sent once: %+v, gmail got %d", p, w.g.sentCount()-sent0)
	}
	// The cancelled one was never sent, and two hours on it is forgotten.
	if _, err := third.PendingMailStatus("tim", undo.ID); err == nil {
		t.Fatal("a finished message is forgotten after ten minutes")
	}

	// A crash while Gmail had the message: the journal says sending.
	crash := filepath.Join(svc.CRMMail.JournalDir, "01CRASHEDWHILESENDING00000.json")
	if err := os.WriteFile(crash, []byte(`{"pending_id":"01CRASHEDWHILESENDING00000","status":"sending","send_at":"2026-12-01T10:00:10Z","by":"tim","message":{"mailbox_id":"mb1","to":["anna@acme.com"],"subject":"x","body_text":"x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fourth := restarted(w)
	if _, err := fourth.RecoverMail(); err != nil {
		t.Fatal(err)
	}
	c := salestest.Must[service.PendingMail](t)(fourth.PendingMailStatus("tim", "01CRASHEDWHILESENDING00000"))
	if c.Status != service.MailFailed || !strings.Contains(c.Error, "Sent folder") || w.g.sentCount() != sent0+1 {
		t.Fatalf("interrupted: %+v, gmail got %d", c, w.g.sentCount()-sent0)
	}
}

// A journal that cannot be written refuses the message: the sender is
// told, nothing is held in memory only.
func TestHeldMailNeedsTheJournal(t *testing.T) {
	w := newMailWorld(t)
	svc := w.f.Svc
	dir := filepath.Join(t.TempDir(), "ro")
	if err := os.MkdirAll(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	svc.CRMMail.JournalDir = filepath.Join(dir, "journal")
	if err := svc.SyncMail(context.Background(), "tim"); err != nil {
		t.Fatal(err)
	}
	_, err := svc.SendMail("tim", service.MailSendInput{MailboxID: "mb1", To: []string{"anna@acme.com"}, Subject: "x", BodyText: "x"})
	if err == nil || !strings.Contains(err.Error(), "nothing was sent") {
		t.Fatalf("want a refusal, got %v", err)
	}
}
