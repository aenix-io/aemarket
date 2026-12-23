package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// formMailTick runs a round of the form mails, as the reminders loop does.
func formMailTick(t *testing.T, f *salestest.Fixture) (sent, failed int) {
	t.Helper()
	sent, failed, err := f.Svc.FormMailTick(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return sent, failed
}

// magnetForm is a lead magnet as on aenix.io: the work email only, the
// resource on the lead, the file on the thank-you and in the mail.
func magnetForm(t *testing.T, w *campaignWorld) model.Form {
	t.Helper()
	s := salestest.Str
	salestest.Must[model.FieldDef](t)(w.f.Svc.CreateField("tim", "deal", service.FieldInput{Label: s("Resource downloaded"), Type: s("select"),
		Options: &[]model.Option{{Value: "dora-compliance-checklist", Label: "dora-compliance-checklist"}}}))
	return salestest.Must[service.FormView](t)(w.f.Svc.CreateForm("tim", model.Form{Slug: "dora", Title: "DORA checklist", Language: "en", Active: true,
		Fields: []model.FormField{
			{Key: "email", Label: "Work email", Type: model.FieldEmail, Required: true, MapsTo: "person.email"},
			{Key: "asset", Type: model.FieldHidden, Default: "dora-compliance-checklist", MapsTo: "deal.resource_downloaded"},
		},
		Target:      model.FormTarget{Kind: model.TargetLead, TitleTemplate: "{company} — Download: DORA checklist", Owner: "tim"},
		RedirectURL: "https://aenix.io/resources/dora-compliance-checklist/thank-you/",
		Download: &model.FormDownload{Title: "DORA Compliance Cloud Architecture Checklist",
			Files: []model.DownloadFile{{Label: "PDF", URL: "https://aenix.io/downloads/aenix-dora-compliance-checklist.pdf"}}},
	})).Form
}

func storedSubmission(t *testing.T, w *campaignWorld, id string) model.Submission {
	t.Helper()
	for _, x := range w.f.Store.Data().CRM.Submissions {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("no submission %s", id)
	return model.Submission{}
}

// A lead magnet's submission records the resource on the lead and mails
// the visitor the links from the sender identity; the mail is recorded on
// the submission.
func TestLeadMagnetMailsTheDownload(t *testing.T) {
	ctx := context.Background()
	w := newCampaignWorld(t)
	salestest.Must[model.SenderIdentity](t)(w.f.Svc.PutSender("tim", model.SenderIdentity{FromName: "Ænix", FromEmail: "news@news.aenix.io",
		PostalAddress: "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}))
	form := magnetForm(t, w)
	sub, err := w.f.Svc.Submit(ctx, form, map[string]any{"email": "eve@contoso.com", "asset": "dora-compliance-checklist"}, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	formMailTick(t, w.f)
	raw := body(t, mailTo(t, w, "eve@contoso.com"))
	for _, want := range []string{"Your copy: DORA Compliance Cloud Architecture Checklist", "https://aenix.io/downloads/aenix-dora-compliance-checklist.pdf",
		`<a href="https://aenix.io/downloads/aenix-dora-compliance-checklist.pdf">`, "X-Form-Mail: dora", "Hello,"} {
		if !strings.Contains(raw, want) {
			t.Fatalf("the download mail lacks %q:\n%s", want, raw)
		}
	}
	got := storedSubmission(t, w, sub.ID)
	if got.MailedAt == "" || got.MailError != "" {
		t.Fatalf("the mail is recorded on the submission: %+v", got)
	}
	d, ok := dealOfW(w, got.DealID)
	if !ok || d.Status != model.DealLead || d.Fields["resource_downloaded"] != "dora-compliance-checklist" || d.Title != "contoso.com — Download: DORA checklist" {
		t.Fatalf("the lead records the resource: %+v", d)
	}
}

func dealOfW(w *campaignWorld, id string) (model.Deal, bool) {
	for _, d := range w.f.Store.Data().CRM.Deals {
		if d.ID == id {
			return d, true
		}
	}
	return model.Deal{}, false
}

// A held submission mails nothing until it is released; without a sender
// identity the failure is recorded on the submission, and the lead stays.
func TestFormMailWaitsForReleaseAndRecordsFailure(t *testing.T) {
	ctx := context.Background()
	w := newCampaignWorld(t)
	form := magnetForm(t, w)
	sub, err := w.f.Svc.Submit(ctx, form, map[string]any{"email": "held@contoso.com"}, forms.SubmissionMeta{Signals: []string{model.SignalTooFast}})
	if err != nil {
		t.Fatal(err)
	}
	if storedSubmission(t, w, sub.ID).Status != model.SubmissionHeld {
		t.Fatal("a too fast submission is held")
	}
	for _, m := range w.relay.Mails() {
		if strings.EqualFold(m.To, "held@contoso.com") {
			t.Fatal("a held submission mails nothing")
		}
	}
	// No sender identity yet: releasing processes it and records why no mail went.
	if _, err := w.f.Svc.SetSubmissionStatus(service.Visitor{Login: "tim"}, sub.ID, "new", false); err != nil {
		t.Fatal(err)
	}
	formMailTick(t, w.f)
	got := storedSubmission(t, w, sub.ID)
	if got.DealID == "" || got.MailedAt != "" || !strings.Contains(got.MailError, "sender identity") {
		t.Fatalf("the release processes it and records the failed mail: %+v", got)
	}
	// With a sender, the next release path (a direct submission) mails.
	salestest.Must[model.SenderIdentity](t)(w.f.Svc.PutSender("tim", model.SenderIdentity{FromName: "Ænix", FromEmail: "news@news.aenix.io",
		PostalAddress: "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}))
	sub2, err := w.f.Svc.Submit(ctx, form, map[string]any{"email": "later@contoso.com"}, forms.SubmissionMeta{At: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	formMailTick(t, w.f)
	mailTo(t, w, "later@contoso.com")
	if storedSubmission(t, w, sub2.ID).MailedAt == "" {
		t.Fatal("mailed once a sender exists")
	}
}

// Answers mapped to a note land in a note on the new lead or deal, in the
// order of the form; the confirmation mail fills in answers and hidden
// values.
func TestNoteAnswersAndConfirmationMail(t *testing.T) {
	ctx := context.Background()
	w := newCampaignWorld(t)
	salestest.Must[model.SenderIdentity](t)(w.f.Svc.PutSender("tim", model.SenderIdentity{FromName: "Ænix", FromEmail: "news@news.aenix.io",
		PostalAddress: "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}))
	form := salestest.Must[service.FormView](t)(w.f.Svc.CreateForm("tim", model.Form{Slug: "contact", Title: "Send a message", Language: "en", Active: true,
		Fields: []model.FormField{
			{Key: "name", Label: "Full name", Type: model.FieldText, Required: true, MapsTo: "person.name"},
			{Key: "email", Label: "Work email", Type: model.FieldEmail, Required: true, MapsTo: "person.email"},
			{Key: "interests", Label: "I'm interested in", Type: model.FieldMultiselect, MapsTo: "note",
				Options: []model.Option{{Value: "AI"}, {Value: "Support"}, {Value: "Training"}}},
			{Key: "context", Label: "Brief context", Type: model.FieldTextarea, MapsTo: "note"},
			{Key: "place", Type: model.FieldHidden, Default: "Prague"},
		},
		Target:           model.FormTarget{Kind: model.TargetLead, Owner: "tim"},
		ConfirmationMail: &model.MailText{Subject: "We got your message, {name}", Body: "Hello {name},\n\nwe meet in {place}. You asked about: {interests}."},
	})).Form
	sub, err := w.f.Svc.Submit(ctx, form, map[string]any{"name": "Nora Note", "email": "nora@contoso.com", "interests": []string{"AI", "Training"},
		"context": "Forty hosts."}, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	got := storedSubmission(t, w, sub.ID)
	var note model.Note
	for _, n := range w.f.Store.Data().CRM.Notes {
		if got.Created != nil && n.ID == got.Created.NoteID {
			note = n
		}
	}
	if note.DealID != got.DealID || note.Body != "I'm interested in: AI, Training\nBrief context: Forty hosts." {
		t.Fatalf("the note holds the answers on the lead: %+v (submission %+v)", note, got)
	}
	formMailTick(t, w.f)
	raw := body(t, mailTo(t, w, "nora@contoso.com"))
	for _, want := range []string{"Subject: We got your message, Nora Note", "Hello Nora Note,", "we meet in Prague. You asked about: AI, Training."} {
		if !strings.Contains(raw, want) {
			t.Fatalf("the confirmation lacks %q:\n%s", want, raw)
		}
	}
}
