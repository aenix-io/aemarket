package service_test

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/connectors/fake"
	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// flakyMail is the fake mail world whose mailboxes fail with err.
type flakyMail struct {
	fake.Mail
	err *error
}

func (m flakyMail) Open(email, token string) connectors.Mailbox {
	return flakyBox{m.Mail.Open(email, token), m.err}
}

type flakyBox struct {
	connectors.Mailbox
	err *error
}

func (b flakyBox) Send(ctx context.Context, msg connectors.Message) (connectors.Sent, error) {
	if *b.err != nil {
		return connectors.Sent{}, *b.err
	}
	return b.Mailbox.Send(ctx, msg)
}

// withReceipt gives the proposals' form a receipt with an edit link, a
// reply address and a deadline ahead.
func withReceipt(t *testing.T, w *proposalWorld) {
	t.Helper()
	form := w.form
	form.ConfirmationMail = &model.MailText{Subject: "We received “{talk}”", Body: "Hello {first},\n\nyour proposal arrived.\n\nChange it until the deadline: {edit_link}\n\nThe committee"}
	form.ReplyTo = "cfp@aenix.io"
	form.Deadline = salestest.Today.Add(48 * time.Hour).Format(time.RFC3339)
	w.form = salestest.Must[service.FormView](t)(w.f.Svc.UpdateForm("tim", form.ID, form)).Form
	w.f.Svc.PublicURL = "https://market.test/"
}

func byID(t *testing.T, f *salestest.Fixture, id string) model.Submission {
	t.Helper()
	for _, x := range f.Store.Data().CRM.Submissions {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("no submission %s", id)
	return model.Submission{}
}

var talkAnswers = map[string]any{"first": "Eva", "last": "Roe", "email": "eva@roe.dev", "talk": "Flux", "abstract": "GitOps."}

// Without a relay the receipt goes from the service mailbox, once, with the
// reply address and an edit link of its own whose token is stored nowhere.
func TestReceiptFromTheServiceMailbox(t *testing.T) {
	ctx := context.Background()
	w := newProposals(t)
	f := w.f
	withReceipt(t, w)
	connectServiceBox(t, f)
	sub, err := f.Svc.Submit(ctx, w.form, talkAnswers, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if v := salestest.Must[service.SubmissionView](t)(f.Svc.Submission(w.tim(), sub.ID)); v.Receipt != service.ReceiptWaiting {
		t.Fatalf("on its way: %+v", v)
	}
	if sent, failed := formMailTick(t, f); sent != 1 || failed != 0 {
		t.Fatalf("sent %d, failed %d", sent, failed)
	}
	hub := f.Svc.V3.FakeHub
	m := hub.Sent[0]
	if m.From != "pc@aenix.io" || m.To != "eva@roe.dev" || m.Subject != "We received “Flux”" || m.Headers["Reply-To"] != "cfp@aenix.io" || !strings.HasPrefix(m.Body, "Hello Eva,") {
		t.Fatalf("the receipt: %+v", m)
	}
	link := regexp.MustCompile(`https://market\.test/f/cfp/edit/(\S+)`).FindStringSubmatch(m.Body)
	if link == nil {
		t.Fatalf("the edit link: %s", m.Body)
	}
	for _, token := range []string{link[1], sub.EditToken} {
		if x, ok := f.Svc.EditableSubmission(w.form, token); !ok || x.ID != sub.ID {
			t.Fatal("both the link shown and the one mailed open the submission")
		}
	}
	got := byID(t, f, sub.ID)
	if got.MailedAt == "" || got.MailPending || got.MailError != "" || got.MailEditKey == "" || strings.Contains(got.MailEditKey, link[1]) {
		t.Fatalf("recorded, only the hash kept: %+v", got)
	}
	if sent, failed := formMailTick(t, f); sent+failed != 0 || len(hub.Sent) != 1 {
		t.Fatal("once")
	}
	// Past the deadline there is no link, and no line about it.
	f.Svc.Now = func() time.Time { return salestest.Today.Add(72 * time.Hour) }
	if _, err := f.Svc.Submit(ctx, w.form, map[string]any{"first": "Ida", "last": "Orr", "email": "ida@orr.dev", "talk": "Late"}, forms.SubmissionMeta{}); err != nil {
		t.Fatal(err)
	}
	formMailTick(t, f)
	if b := hub.Sent[1].Body; strings.Contains(b, "deadline") || !strings.Contains(b, "arrived.\n\nThe committee") {
		t.Fatalf("the line is dropped: %q", b)
	}
}

func (w *proposalWorld) tim() service.Visitor { return adminVis("tim") }

// A temporary failure is tried again later, a refusal is not; one
// interrupted by a restart is not sent again, a suppressed address gets
// nothing, and without a mailbox the reason is recorded.
func TestReceiptRetriesAndGivesUp(t *testing.T) {
	ctx := context.Background()
	w := newProposals(t)
	f := w.f
	withReceipt(t, w)
	now := salestest.Today
	f.Svc.Now = func() time.Time { return now }
	send := func(email string) string {
		t.Helper()
		a := map[string]any{"first": "Eva", "last": "Roe", "email": email, "talk": "Talk of " + email}
		x, err := f.Svc.Submit(ctx, w.form, a, forms.SubmissionMeta{})
		if err != nil {
			t.Fatal(err)
		}
		return x.ID
	}
	none := send("none@roe.dev")
	formMailTick(t, f)
	if x := byID(t, f, none); x.MailPending || !strings.Contains(x.MailError, "service mailbox") {
		t.Fatalf("no way to mail: %+v", x)
	}
	connectServiceBox(t, f)
	var fail error
	f.Svc.V3.Reg.Mail = flakyMail{fake.Mail{Hub: f.Svc.V3.FakeHub}, &fail}
	hub := f.Svc.V3.FakeHub

	fail = &connectors.Error{Service: "gmail", Status: http.StatusServiceUnavailable, Message: "busy"}
	id := send("later@roe.dev")
	formMailTick(t, f)
	if x := byID(t, f, id); !x.MailPending || x.MailAttempts != 1 || x.MailNextAt == "" || x.MailSendingAt != "" || !strings.Contains(x.MailError, "busy") {
		t.Fatalf("waits for the next try: %+v", x)
	}
	fail = nil
	if sent, _ := formMailTick(t, f); sent != 0 {
		t.Fatal("not before its time")
	}
	now = now.Add(2 * time.Minute)
	if sent, _ := formMailTick(t, f); sent != 1 || byID(t, f, id).MailError != "" || byID(t, f, id).MailedAt == "" {
		t.Fatalf("then it goes: %+v", byID(t, f, id))
	}

	fail = errors.New("connection reset")
	id = send("never@roe.dev")
	for range 10 {
		formMailTick(t, f)
		now = now.Add(3 * time.Hour)
	}
	if x := byID(t, f, id); x.MailPending || x.MailAttempts != 4 {
		t.Fatalf("given up after a few tries: %+v", x)
	}
	fail = &connectors.Error{Service: "gmail", Status: http.StatusBadRequest, Message: "invalid To"}
	id = send("refused@roe.dev")
	formMailTick(t, f)
	if x := byID(t, f, id); x.MailPending || x.MailError == "" {
		t.Fatalf("a refusal is final: %+v", x)
	}
	fail = nil

	id = send("crash@roe.dev")
	x := byID(t, f, id)
	x.MailSendingAt = now.Format(time.RFC3339)
	setSubmission(t, f, x)
	formMailTick(t, f)
	if x := byID(t, f, id); x.MailPending || !strings.Contains(x.MailError, "may have gone") {
		t.Fatalf("interrupted: %+v", x)
	}
	salestest.Must[model.Suppression](t)(f.Svc.Suppress("tim", "bounced@roe.dev", model.SuppressHardBounce))
	id = send("bounced@roe.dev")
	formMailTick(t, f)
	if x := byID(t, f, id); x.MailPending || !strings.Contains(x.MailError, "suppressed") {
		t.Fatalf("suppressed: %+v", x)
	}
	if len(hub.Sent) != 1 {
		t.Fatalf("one mail in all: %d", len(hub.Sent))
	}
}

// The initial import mails nobody; an admin then previews and sends the
// receipt to chosen talks. A new proposal gets it by itself, a held one on
// its release; spam and tests never.
func TestReceiptsOfImportedProposals(t *testing.T) {
	w := newProposals(t)
	f := w.f
	withReceipt(t, w)
	connectServiceBox(t, f)
	hub := f.Svc.V3.FakeHub
	salestest.Must[service.ProposalImport](t)(f.Svc.ImportProposals("tim", "cfp", service.ProposalImportInput{}))
	if sent, failed := formMailTick(t, f); sent+failed != 0 {
		t.Fatal("the import mails nobody")
	}
	subs := w.submissions()
	list := salestest.Must[[]service.ReceiptView](t)(f.Svc.Receipts(w.tim(), "cfp", nil))
	if len(list) != 2 || len(hub.Sent) != 0 {
		t.Fatalf("the two talks, not the test and the duplicate: %+v", list)
	}
	for _, r := range list {
		if s := r.To + r.Subject + r.Body + r.Talk; !r.SpeakersHidden || r.To != "" || strings.Contains(s, "Ann") || strings.Contains(s, "Cy") ||
			!strings.Contains(s, "Hello (First name),") || !strings.Contains(s, "(the private edit link)") {
			t.Fatalf("the preview stays blind: %+v", r)
		}
	}
	_, err := f.Svc.SendReceipts("tim", "cfp", nil)
	code(t, err, "invalid")
	res := salestest.Must[service.ReceiptResult](t)(f.Svc.SendReceipts("tim", "cfp", []string{subs["d1"].ID, subs["d3"].ID, subs["d4"].ID}))
	if res.Queued != 1 || res.Skipped != 2 {
		t.Fatalf("the talk goes, the held ones do not: %+v", res)
	}
	formMailTick(t, f)
	if len(hub.Sent) != 1 || hub.Sent[0].To != "ann@orbital.dev" || !strings.Contains(hub.Sent[0].Body, "/f/cfp/edit/") {
		t.Fatalf("sent: %+v", hub.Sent)
	}
	if res = salestest.Must[service.ReceiptResult](t)(f.Svc.SendReceipts("tim", "cfp", []string{subs["d1"].ID})); res.Queued != 0 {
		t.Fatalf("once: %+v", res)
	}
	if v := salestest.Must[service.SubmissionView](t)(f.Svc.Submission(w.tim(), subs["d1"].ID)); v.Receipt != service.ReceiptSent || v.MailedAt == "" || !v.SpeakersHidden {
		t.Fatalf("shown on the talk: %+v", v)
	}
	if v := salestest.Must[service.SubmissionView](t)(f.Svc.Submission(w.tim(), subs["d2"].ID)); v.Receipt != service.ReceiptNone {
		t.Fatalf("none yet: %+v", v)
	}

	// New ones.
	if err := f.Store.Apply("tim", "import from Pipedrive", store.Change{CRM: store.CRMChange{Deals: []model.Deal{
		proposalDeal("d5", "KubeVirt day two", "p2", "2026-11-30T09:00:00Z", nil), proposalDeal("d6", "Etcd at scale", "p1", "2026-11-30T10:00:00Z", nil)}}}); err != nil {
		t.Fatal(err)
	}
	salestest.Must[int](t)(f.Svc.ImportNewProposals())
	if sent, _ := formMailTick(t, f); sent != 1 || hub.Sent[1].To != "cy@cyco.dev" {
		t.Fatalf("the new talk, not the held duplicate: %+v", hub.Sent)
	}
	held := w.submissions()["d6"]
	if held.Status != model.SubmissionHeld {
		t.Fatalf("held: %+v", held)
	}
	salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(w.tim(), held.ID, "spam", false))
	formMailTick(t, f)
	if len(hub.Sent) != 2 {
		t.Fatal("spam gets no mail")
	}
	salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(w.tim(), held.ID, "new", false))
	if sent, _ := formMailTick(t, f); sent != 1 || hub.Sent[2].To != "ann@orbital.dev" {
		t.Fatalf("a released one does: %+v", hub.Sent)
	}

	// Neither a decision nor its mail goes to a held submission.
	salestest.Must[service.FormView](t)(f.Svc.CloseReview("tim", "cfp", true))
	_, err = f.Svc.SetDecision(w.tim(), subs["d3"].ID, "accepted")
	code(t, err, "heldSubmission")
	salestest.Must[service.SubmissionView](t)(f.Svc.SetDecision(w.tim(), subs["d1"].ID, "accepted"))
	x := byID(t, f, subs["d3"].ID)
	x.Decision = model.DecisionReject
	setSubmission(t, f, x)
	if mails := salestest.Must[[]service.DecisionMailView](t)(f.Svc.DecisionMails("cfp")); len(mails) != 1 || mails[0].SubmissionID != subs["d1"].ID {
		t.Fatalf("decision mails: %+v", mails)
	}
	if list := salestest.Must[[]service.ReceiptView](t)(f.Svc.Receipts(w.tim(), "cfp", nil)); len(list) != 1 || list[0].To != "cy@cyco.dev" {
		t.Fatalf("closed, the admin sees the address: %+v", list)
	}
}

// A receipt sent by hand is found in the CRM's mail by its deal, address and
// subject, recorded without sending anything, and taken back.
func TestReceiptsRecordedByHand(t *testing.T) {
	w := newProposals(t)
	f := w.f
	withReceipt(t, w)
	connectServiceBox(t, f)
	hub := f.Svc.V3.FakeHub
	salestest.Must[service.ProposalImport](t)(f.Svc.ImportProposals("tim", "cfp", service.ProposalImportInput{}))
	subs := w.submissions()
	d1, d2 := subs["d1"].ID, subs["d2"].ID
	thread := func(id, deal, to, subject string) model.MailThread {
		return model.MailThread{ID: id, Subject: subject, DealID: deal, At: "2026-11-20T09:00:00Z",
			Messages: []model.MailMessage{{From: "tim@aenix.io", To: []string{to}, Subject: subject, At: "2026-11-20T09:00:00Z", Sent: true}}}
	}
	if err := f.Store.Apply("tim", "mail", store.Change{CRM: store.CRMChange{Mail: []model.MailThread{
		thread("m1", "d1", "Ann Berg <Ann@orbital.dev>", "We received “Etcd at scale”"),
		thread("m2", "d2", "cy@cyco.dev", "Another matter"), thread("m3", "d4", "cy@cyco.dev", "We received “Cilium in anger”"),
		thread("m4", "d2", "someone@else.dev", "We received “Cilium in anger”")}}}); err != nil {
		t.Fatal(err)
	}
	for _, r := range salestest.Must[[]service.ReceiptView](t)(f.Svc.Receipts(w.tim(), "cfp", nil)) {
		if want := map[string]string{d1: "2026-11-20T09:00:00Z"}[r.SubmissionID]; r.AlreadySentAt != want {
			t.Fatalf("only the same address, deal and subject: %+v", r)
		}
	}
	for _, bad := range []service.ReceiptMarkInput{{}, {IDs: []string{d1}, Date: "soon"}, {IDs: []string{d1}, Date: "2027-01-01"}} {
		_, err := f.Svc.MarkReceipts("tim", "cfp", bad)
		code(t, err, "invalid")
	}
	res := salestest.Must[service.ReceiptMarkResult](t)(f.Svc.MarkReceipts("tim", "cfp", service.ReceiptMarkInput{IDs: []string{d1, subs["d3"].ID}}))
	if x := byID(t, f, d1); res.Marked != 1 || res.Skipped != 1 || x.MailedAt != "2026-11-20T09:00:00Z" || x.MailMarkedBy != "tim" {
		t.Fatalf("the date of the mail found, the held test left out: %+v %+v", res, x)
	}
	salestest.Must[service.ReceiptMarkResult](t)(f.Svc.MarkReceipts("tim", "cfp", service.ReceiptMarkInput{IDs: []string{d2}, Date: "2026-11-21"}))
	if v := salestest.Must[service.SubmissionView](t)(f.Svc.Submission(w.tim(), d2)); v.Receipt != service.ReceiptSent || v.MailedAt != "2026-11-21" || v.MailMarkedBy != "tim" || !v.SpeakersHidden {
		t.Fatalf("shown as sent, by whom: %+v", v)
	}
	if res := salestest.Must[service.ReceiptResult](t)(f.Svc.SendReceipts("tim", "cfp", []string{d1, d2})); res.Queued != 0 {
		t.Fatalf("not sent again: %+v", res)
	}
	formMailTick(t, f)
	if len(hub.Sent) != 0 {
		t.Fatal("nothing goes")
	}
	// Taken back, it can be sent; a mail that went stays recorded.
	undo := service.ReceiptMarkInput{IDs: []string{d2}, Undo: true}
	if res := salestest.Must[service.ReceiptMarkResult](t)(f.Svc.MarkReceipts("tim", "cfp", undo)); res.Marked != 1 || byID(t, f, d2).MailedAt != "" {
		t.Fatalf("undone: %+v", res)
	}
	salestest.Must[service.ReceiptResult](t)(f.Svc.SendReceipts("tim", "cfp", []string{d2}))
	formMailTick(t, f)
	if res := salestest.Must[service.ReceiptMarkResult](t)(f.Svc.MarkReceipts("tim", "cfp", undo)); res.Marked != 0 || byID(t, f, d2).MailedAt == "" || len(hub.Sent) != 1 {
		t.Fatalf("a real one stays: %+v", res)
	}
}
