package sequences_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/connectors/fake"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/secretbox"
	"github.com/aenix-io/aemarket/internal/sequences"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

const token = "1//refresh-s3cr3t-token"

type world struct {
	f    *salestest.Fixture
	hub  *fake.Hub
	exec *sequences.Executor
	logs *bytes.Buffer
}

func setup(t *testing.T, mail connectors.MailProvider, auto bool) *world {
	t.Helper()
	f := salestest.New(t)
	hub := fake.NewHub()
	if mail == nil {
		mail = fake.Mail{Hub: hub}
	}
	box, err := secretbox.New("a test key that is long enough for the box")
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := box.Seal(token)
	yes := true
	ch := store.Change{
		Companies: []model.Company{{ID: "c1", Name: "Acme", Segment: model.SegmentDream100}, {ID: "c2", Name: "Idle", Segment: model.SegmentDream100}},
		People: []model.Person{
			{ID: "p1", Name: "Ann Berg", CompanyID: "c1", Role: model.RoleChampion, Email: "ann@acme.com"},
			{ID: "p2", Name: "Bob Ito", CompanyID: "c1", Role: model.RoleTechnical, Email: "bob@acme.com"},
		},
		Playbooks: []model.Playbook{{ID: "warm", Name: "Warm intro", AppliesTo: model.AppliesTo{Segment: model.SegmentDream100},
			Roles: []model.Role{model.RoleChampion, model.RoleTechnical},
			Steps: []model.Step{
				{ID: "intro", Send: model.StepEmail, Template: "intro", Auto: auto},
				{ID: "wait1", Wait: "5d"},
				{ID: "switch", Switch: "next_role", When: &model.Condition{Any: []model.Condition{{NoReplyAfter: "10d"}, {Bounced: &yes}}}},
			},
			On: model.Reactions{Replied: &model.Reaction{Stop: true}}}},
		Templates: []model.Template{{ID: "intro", Subject: "{{company}} and Cozystack", Body: "Hi {{first_name}},\n{{personal}}\nTim", ApprovedBy: "tim", ApprovedAt: "2026-11-30"}},
		Mailboxes: []model.Mailbox{{ID: "m1", Email: "tim@aenix.io", Provider: "gmail", Token: sealed, ConnectedAt: "2026-11-01"}},
	}
	if err := f.Store.Apply("tim", "seed", ch); err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	exec := sequences.New(f.Store, &connectors.Registry{Mail: mail, SecretKey: true}, box)
	exec.Now, exec.Location, exec.Log = func() time.Time { return salestest.Today }, time.UTC, slog.New(slog.NewTextHandler(logs, nil))
	return &world{f: f, hub: hub, exec: exec, logs: logs}
}

func (w *world) tick(t *testing.T) sequences.Result {
	t.Helper()
	r, err := w.exec.Tick(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (w *world) seq(t *testing.T) model.Sequence {
	t.Helper()
	for _, s := range w.f.Store.Data().Sequences {
		if s.CompanyID == "c1" {
			return s
		}
	}
	t.Fatal("no sequence for Acme")
	return model.Sequence{}
}

func (w *world) draft(t *testing.T, person string) model.Draft {
	t.Helper()
	for _, d := range w.f.Store.Data().Drafts {
		if d.PersonID == person {
			return d
		}
	}
	t.Fatalf("no draft for %s", person)
	return model.Draft{}
}

func (w *world) approve(t *testing.T, id string) {
	t.Helper()
	for _, d := range w.f.Store.Data().Drafts {
		if d.ID == id {
			d.Status, d.DecidedBy = model.DraftApproved, "tim"
			if err := w.f.Store.Apply("tim", "approve", store.Change{Drafts: []model.Draft{d}}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestNothingIsSentWithoutApproval(t *testing.T) {
	w := setup(t, nil, false)
	r := w.tick(t)
	if r.Drafts != 1 || len(w.hub.Sent) != 0 {
		t.Fatalf("a tick makes a draft and sends nothing: %+v, sent %d", r, len(w.hub.Sent))
	}
	for _, s := range w.f.Store.Data().Sequences {
		if s.CompanyID == "c2" {
			t.Fatal("a company with nobody is not enrolled")
		}
	}
	d := w.draft(t, "p1")
	if d.Status != model.DraftWaiting || d.To != "ann@acme.com" {
		t.Fatalf("%+v", d)
	}
	w.tick(t)
	if len(w.hub.Sent) != 0 || len(w.f.Store.Data().Drafts) != 1 {
		t.Fatal("ticking again neither sends nor drafts twice")
	}

	w.approve(t, d.ID)
	r = w.tick(t)
	if len(r.Sent) != 1 || len(w.hub.Sent) != 1 || w.hub.Sent[0].To != "ann@acme.com" || strings.Contains(w.hub.Sent[0].Body, "{{personal}}") {
		t.Fatalf("an approved draft goes: %+v %+v", r, w.hub.Sent)
	}
	d = w.draft(t, "p1")
	if d.Status != model.DraftSent || d.MailboxID != "m1" || d.ThreadID == "" {
		t.Fatalf("%+v", d)
	}
	if s := w.seq(t); s.Step != "wait1" || s.LastSentAt != "2026-12-01" {
		t.Fatalf("the sent step moves on in the same tick: %+v", s)
	}
	var email bool
	for _, x := range w.f.Store.Data().Touches {
		email = email || (x.Kind == model.TouchEmail && x.PersonID == "p1" && x.By == "tim")
	}
	if !email {
		t.Fatal("a sent email is an email touch by the approver")
	}

	// A reply in the thread stops the sequence and is a replied touch.
	w.hub.Deliver("tim@aenix.io", connectors.Incoming{ThreadID: d.ThreadID, From: "Ann Berg <ann@acme.com>", Subject: "Re: Acme and Cozystack", Snippet: "Happy to talk"})
	r = w.tick(t)
	if s := w.seq(t); s.Status != model.SeqStopped || !strings.Contains(s.StatusReason, "Ann Berg replied") {
		t.Fatalf("a reply stops it: %+v", s)
	}
	var replied bool
	for _, x := range w.f.Store.Data().Touches {
		replied = replied || (x.Kind == model.TouchReplied && x.PersonID == "p1")
	}
	if !replied || w.draft(t, "p1").Reply != model.ReplyReply {
		t.Fatal("the reply is logged on the person and the draft")
	}
}

func TestBounceSwitchesToTheNextPerson(t *testing.T) {
	w := setup(t, nil, true) // the intro is an auto step: its fill goes at once
	r := w.tick(t)
	if len(r.Sent) != 1 || len(w.hub.Sent) != 1 {
		t.Fatalf("an unedited fill of an approved template on an auto step goes without approval: %+v", r)
	}
	sent := w.draft(t, "p1")
	w.hub.Deliver("tim@aenix.io", connectors.Incoming{ThreadID: sent.ThreadID, From: "Mail Delivery Subsystem <mailer-daemon@googlemail.com>", Subject: "Delivery Status Notification (Failure)"})
	w.tick(t)
	s := w.seq(t)
	if s.PersonID != "p2" || s.Round != 1 {
		t.Fatalf("a bounce switches to the next person: %+v", s)
	}
	var reasons []string
	for _, e := range s.History {
		reasons = append(reasons, e.Kind+": "+e.Reason)
	}
	all := strings.Join(reasons, "\n")
	if !strings.Contains(all, "bounce: the address ann@acme.com bounced") || !strings.Contains(all, "switch: switched to Bob Ito (technical): the address bounced") {
		t.Fatalf("the bounce and the switch are logged with reasons:\n%s", all)
	}
	if len(w.hub.Sent) != 2 || w.hub.Sent[1].To != "bob@acme.com" {
		t.Fatalf("the next person's intro goes (auto): %+v", w.hub.Sent)
	}
}

func TestCapsHoldApprovedDrafts(t *testing.T) {
	w := setup(t, nil, false)
	st := w.f.Store.Data().Settings
	st.Mail.DailyCap, st.Mail.RampStart = 1, 0
	mb := w.f.Store.Data().Mailboxes[0]
	if err := w.f.Store.Apply("tim", "cap", store.Change{Settings: &st, Drafts: []model.Draft{{ID: "old", CompanyID: "c9", Status: model.DraftSent, MailboxID: mb.ID, SentAt: "2026-12-01T08:00:00Z"}}}); err != nil {
		t.Fatal(err)
	}
	w.tick(t)
	d := w.draft(t, "p1")
	w.approve(t, d.ID)
	ok, why, err := w.exec.Send(context.Background(), d.ID)
	if err != nil || ok || !strings.Contains(why, "reached its cap") {
		t.Fatalf("at its cap a draft waits and says why: %v %q %v", ok, why, err)
	}
	if w.draft(t, "p1").Status != model.DraftApproved || len(w.hub.Sent) != 0 {
		t.Fatal("it stays approved for tomorrow")
	}
}

type failingMail struct{ fake.Mail }

func (f failingMail) Open(email, tok string) connectors.Mailbox { return failingBox{tok} }

type failingBox struct{ tok string }

func (b failingBox) Send(context.Context, connectors.Message) (connectors.Sent, error) {
	return connectors.Sent{}, errors.New("gmail: 401: token " + b.tok + " was revoked")
}

func (b failingBox) Replies(context.Context, string) ([]connectors.Incoming, string, error) {
	return nil, "", errors.New("gmail: history: " + b.tok)
}

func (b failingBox) Health(context.Context) error { return errors.New("revoked " + b.tok) }

func TestNoSecretInErrorsOrLogs(t *testing.T) {
	w := setup(t, failingMail{}, true)
	if _, err := w.exec.Tick(context.Background()); err != nil && strings.Contains(err.Error(), token) {
		t.Fatalf("a tick's error never holds the token: %v", err)
	}
	d := w.draft(t, "p1")
	if d.Status != model.DraftFailed || strings.Contains(d.Error, token) || !strings.Contains(d.Error, "revoked") {
		t.Fatalf("a failed send says why without the token: %+v", d)
	}
	mb := w.f.Store.Data().Mailboxes[0]
	if strings.Contains(mb.HealthError, token) || mb.HealthError == "" {
		t.Fatalf("the health error is kept, without the token: %q", mb.HealthError)
	}
	if strings.Contains(w.logs.String(), token) {
		t.Fatalf("the logs never hold the token:\n%s", w.logs.String())
	}
	raw, err := w.f.Store.File("mailboxes/m1.yaml")
	if err != nil || strings.Contains(raw, token) || !strings.Contains(raw, "token: v1:") {
		t.Fatalf("the repository holds the token sealed only:\n%s", raw)
	}
}

// crashingMail sends through the fake mailbox and then dies, as a server
// killed after Gmail took the message and before the commit.
type crashingMail struct{ fake.Mail }

func (m crashingMail) Open(email, token string) connectors.Mailbox {
	return crashingBox{m.Mail.Open(email, token)}
}

type crashingBox struct{ connectors.Mailbox }

func (b crashingBox) Send(ctx context.Context, msg connectors.Message) (connectors.Sent, error) {
	_, _ = b.Mailbox.Send(ctx, msg)
	panic("process killed after the mailbox took the email")
}

// A crash between the mailbox taking an approved draft and the commit
// that records it never sends the draft again: the restarted executor
// marks it failed with the reason, and the sequence holds on it.
func TestCrashMidSendNeverSendsTwice(t *testing.T) {
	w := setup(t, nil, false)
	w.tick(t)
	d := w.draft(t, "p1")
	w.approve(t, d.ID)
	crashed := sequences.New(w.f.Store, &connectors.Registry{Mail: crashingMail{fake.Mail{Hub: w.hub}}, SecretKey: true}, w.exec.Box)
	crashed.Now, crashed.Location, crashed.Log = w.exec.Now, w.exec.Location, w.exec.Log
	func() {
		defer func() { _ = recover() }()
		_, _ = crashed.Tick(context.Background())
	}()
	if len(w.hub.Sent) != 1 || w.draft(t, "p1").Status != model.DraftSending {
		t.Fatalf("before the restart: sent %d, draft %+v", len(w.hub.Sent), w.draft(t, "p1"))
	}
	// The restarted server: a fresh executor over the same store.
	w.tick(t)
	w.tick(t)
	if len(w.hub.Sent) != 1 {
		t.Fatalf("the email went %d times", len(w.hub.Sent))
	}
	d = w.draft(t, "p1")
	if d.Status != model.DraftFailed || !strings.Contains(d.Error, "Sent folder of tim@aenix.io") {
		t.Fatalf("%+v", d)
	}
	if s := w.seq(t); s.Step != "intro" {
		t.Fatalf("the sequence holds on the interrupted email: %+v", s)
	}
}

// Rounds that find no reply commit nothing though the mailbox moves on; a
// restart goes on from the last cursor, and a restore without the state
// directory reads again from the committed one without a second reply.
func TestQuietReplyRoundsMakeNoCommit(t *testing.T) {
	w := setup(t, nil, true)
	now := salestest.Today
	w.exec.Now = func() time.Time { return now }
	w.exec.StateDir = t.TempDir()
	commits := func() int {
		n := 0
		if err := w.f.Store.History(func(store.Commit) (bool, error) { n++; return true, nil }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	replies := func() int {
		n := 0
		for _, x := range w.f.Store.Data().Touches {
			if x.Kind == model.TouchReplied {
				n++
			}
		}
		return n
	}
	hello := connectors.Incoming{ThreadID: "other", From: "ann@acme.com", Subject: "Hello", At: now.Add(-24 * time.Hour).Format(time.RFC3339)}
	w.tick(t)
	w.tick(t)
	sent := w.draft(t, "p1")
	before := commits()
	for i := range 100 {
		now = now.Add(2 * time.Minute)
		if i%10 == 0 {
			w.hub.Deliver("tim@aenix.io", connectors.Incoming{ThreadID: "n", From: "news@random.org", Subject: "News"})
		}
		w.tick(t)
	}
	// It came before our email, so it answers nothing.
	w.hub.Deliver("tim@aenix.io", hello)
	w.tick(t)
	if n := commits(); n != before || replies() != 0 {
		t.Fatalf("%d commits, %d replies in rounds without a reply", n-before, replies())
	}
	committed := w.f.Store.Data().Mailboxes[0].Cursor
	restart := func(dir string) {
		old := w.exec
		w.exec = sequences.New(w.f.Store, old.Reg, old.Box)
		w.exec.Now, w.exec.Location, w.exec.Log, w.exec.StateDir = old.Now, old.Location, old.Log, dir
	}
	restart(w.exec.StateDir)
	w.hub.Deliver("tim@aenix.io", connectors.Incoming{ThreadID: sent.ThreadID, From: "Ann Berg <ann@acme.com>", Subject: "Re: hi", Snippet: "Happy to talk"})
	w.tick(t)
	if replies() != 1 || w.f.Store.Data().Mailboxes[0].Cursor == committed {
		t.Fatalf("a reply is committed with the cursor: %d", replies())
	}
	restart(t.TempDir())
	w.tick(t)
	if replies() != 1 {
		t.Fatalf("a restore reads no reply twice: %d", replies())
	}
	// Before Gmail forgets the committed cursor it is renewed, once.
	w.hub.Deliver("tim@aenix.io", connectors.Incoming{ThreadID: "n", From: "news@random.org", Subject: "News"})
	w.tick(t)
	committed = w.f.Store.Data().Mailboxes[0].Cursor
	now = now.Add(5 * 24 * time.Hour)
	w.tick(t)
	if w.f.Store.Data().Mailboxes[0].Cursor == committed {
		t.Fatal("an old cursor is renewed")
	}
}
