package service_test

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// leadForm is a demo form whose submissions open a deal and notify tim.
func leadForm(t *testing.T, f *salestest.Fixture) model.Form {
	t.Helper()
	p := pipeline(t, f)
	s := salestest.Str
	salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "deal", service.FieldInput{Label: s("Seats"), Type: s("select"),
		Options: &[]model.Option{{Value: "1", Label: "1"}}}))
	salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "deal", service.FieldInput{Label: s("CoC accepted"), Type: s("select"),
		Options: &[]model.Option{{Value: "Yes", Label: "Yes"}}}))
	return salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", model.Form{Slug: "demo", Title: "Demo", Language: "en", Active: true,
		Fields: []model.FormField{
			{Key: "name", Label: "Name", Type: model.FieldText, Required: true, MapsTo: "person.name"},
			{Key: "email", Label: "Email", Type: model.FieldEmail, Required: true, MapsTo: "person.email"},
			{Key: "company", Label: "Company", Type: model.FieldText, MapsTo: "company.name"},
			{Key: "seats", Label: "Seats", Type: model.FieldSelect, MapsTo: "deal.seats", Options: []model.Option{{Value: "1"}, {Value: "2-5"}, {Value: "6-10"}}},
			{Key: "coc", Label: "I accept the CoC", Type: model.FieldConsent, MapsTo: "deal.coc_accepted"},
		},
		Target: model.FormTarget{Kind: model.TargetDeal, PipelineID: p.ID, StageID: p.Stages[0].ID, Owner: "tim"},
		Notify: []string{"tim"},
	})).Form
}

func dealOf(f *salestest.Fixture, id string) (model.Deal, bool) {
	for _, d := range f.Store.Data().CRM.Deals {
		if d.ID == id {
			return d, true
		}
	}
	return model.Deal{}, false
}

func TestHeldAndReleased(t *testing.T) {
	ctx := context.Background()
	f := salestest.New(t)
	form := leadForm(t, f)
	before := len(f.Store.Data().People)
	ans := map[string]any{"name": "Rae Fast", "email": "rae@fastco.example", "company": "FastCo"}
	held, err := f.Svc.Submit(ctx, form, ans, forms.SubmissionMeta{Signals: []string{model.SignalTooFast}})
	if err != nil {
		t.Fatal(err)
	}
	d := f.Store.Data()
	if held.Status != model.SubmissionHeld || held.SpamReason != "too fast" || len(d.People) != before || len(d.CRM.Deals) != 0 {
		t.Fatalf("a fast submission waits and creates nothing: %+v", held)
	}
	bell := f.Svc.Notifications("tim", false)
	if bell.Unseen != 1 || !strings.Contains(bell.Notifications[0].Subject, "needs review") {
		t.Fatalf("the notify login hears of it: %+v", bell)
	}
	if list := salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(vis("tim"), service.SubmissionFilter{Status: "held"})); len(list) != 1 {
		t.Fatalf("the needs-review filter: %d", len(list))
	}
	if fv := salestest.Must[service.FormView](t)(f.Svc.Form("demo")); fv.Held != 1 {
		t.Fatalf("counted: %+v", fv)
	}

	// Releasing it runs the pipeline once.
	x := salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(vis("tim"), held.ID, "new", false))
	if x.PersonID == "" || x.CompanyID == "" || x.DealID == "" || x.AppliedAt == "" || x.Status != model.SubmissionNew {
		t.Fatalf("released: %+v", x)
	}
	if b := f.Svc.Notifications("tim", false); b.Unseen != 2 {
		t.Fatalf("and notifies: %d", b.Unseen)
	}
	salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(vis("tim"), held.ID, "processed", false))
	if d := f.Store.Data(); len(d.CRM.Deals) != 1 || len(d.People) != before+1 {
		t.Fatalf("once: deals %d", len(d.CRM.Deals))
	}

	// Spam caught by the honeypot is released the same way.
	spam, _ := f.Svc.Submit(ctx, form, map[string]any{"name": "Sid Pot", "email": "sid@potco.example"}, forms.SubmissionMeta{Spam: true, SpamReason: "honeypot"})
	if spam.Status != model.SubmissionSpam {
		t.Fatal(spam.Status)
	}
	x = salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(vis("tim"), spam.ID, "new", false))
	if x.DealID == "" || len(f.Store.Data().CRM.Deals) != 2 {
		t.Fatalf("not spam after all: %+v", x)
	}

	// A disposable address is held.
	disp, _ := f.Svc.Submit(ctx, form, map[string]any{"name": "Tom Temp", "email": "tom@yopmail.com"}, forms.SubmissionMeta{})
	if disp.Status != model.SubmissionHeld || disp.SpamReason != model.SignalDisposable {
		t.Fatalf("disposable: %+v", disp)
	}
	// With the too-fast signal it is still only held; with the honeypot spam.
	both, _ := f.Svc.Submit(ctx, form, map[string]any{"name": "Tom Temp", "email": "tom@yopmail.com"}, forms.SubmissionMeta{Signals: []string{model.SignalTooFast}})
	if both.Status != model.SubmissionHeld {
		t.Fatalf("two weak signals: %+v", both)
	}
}

func TestMarkSpamUndo(t *testing.T) {
	ctx := context.Background()
	f := salestest.New(t)
	form := leadForm(t, f)
	sub, err := f.Svc.Submit(ctx, form, map[string]any{"name": "Una Real", "email": "una@unacorp.example", "company": "UnaCorp"}, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	u := salestest.Must[model.SubmissionUndo](t)(f.Svc.SubmissionUndo(vis("tim"), sub.ID))
	kinds := []string{}
	for _, it := range u.Items {
		if !it.Remove {
			t.Fatalf("all untouched: %+v", it)
		}
		kinds = append(kinds, it.Kind)
	}
	if strings.Join(kinds, ",") != "deal,person,company,touch" {
		t.Fatalf("the undo lists what it created: %v", kinds)
	}
	// Without undo, marking spam keeps everything.
	salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(vis("tim"), sub.ID, "spam", false))
	if _, ok := dealOf(f, sub.DealID); !ok {
		t.Fatal("kept")
	}
	salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(vis("tim"), sub.ID, "new", false))
	if len(f.Store.Data().CRM.Deals) != 1 {
		t.Fatal("a processed submission is not processed again")
	}
	x := salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(vis("tim"), sub.ID, "spam", true))
	d := f.Store.Data()
	if len(d.CRM.Deals) != 0 || x.PersonID != "" || x.CompanyID != "" || x.DealID != "" || x.AppliedAt != "" {
		t.Fatalf("undone: %+v deals %d", x, len(d.CRM.Deals))
	}
	for _, p := range d.People {
		if p.Name == "Una Real" {
			t.Fatal("the person it created is gone")
		}
	}
	for _, c := range d.Companies {
		if c.Name == "UnaCorp" {
			t.Fatal("the company too")
		}
	}
	for _, tc := range d.Touches {
		if strings.Contains(tc.Note, "Form: Demo") {
			t.Fatal("and the touch")
		}
	}
	// Released again, it is processed again.
	x = salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(vis("tim"), sub.ID, "new", false))
	if x.DealID == "" || len(f.Store.Data().CRM.Deals) != 1 {
		t.Fatalf("again: %+v", x)
	}

	// Someone worked on the deal since: the deal stays, and so do the
	// person and the company on it.
	note := model.Note{ID: "n-by-tim", Body: "Called them", By: "tim", At: "2026-12-01T11:00:00Z", DealID: x.DealID}
	if err := f.Store.Apply("tim", "note", store.Change{CRM: store.CRMChange{Notes: []model.Note{note}}}); err != nil {
		t.Fatal(err)
	}
	u = salestest.Must[model.SubmissionUndo](t)(f.Svc.SubmissionUndo(vis("tim"), sub.ID))
	if u.Items[0].Remove || u.Items[0].Why != "it has a note" || u.Items[1].Remove || u.Items[2].Remove || !u.Items[3].Remove {
		t.Fatalf("worked on: %+v", u.Items)
	}
	salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(vis("tim"), sub.ID, "spam", true))
	if _, ok := dealOf(f, x.DealID); !ok {
		t.Fatal("the deal stays")
	}

	// Spam can be deleted; anything else cannot.
	if err := f.Svc.DeleteSubmission("tim", sub.ID); err != nil {
		t.Fatal(err)
	}
	other, _ := f.Svc.Submit(ctx, form, map[string]any{"name": "Vic", "email": "vic@viccorp.example"}, forms.SubmissionMeta{})
	code(t, f.Svc.DeleteSubmission("tim", other.ID), "notSpam")
}

func TestUnknownOptionsAndTicks(t *testing.T) {
	ctx := context.Background()
	f := salestest.New(t)
	form := leadForm(t, f)
	fv := salestest.Must[service.FormView](t)(f.Svc.Form("demo"))
	if len(fv.Warnings) != 1 || !strings.Contains(fv.Warnings[0], `"2-5", "6-10"`) {
		t.Fatalf("the builder hears of the missing options: %v", fv.Warnings)
	}
	sub, err := f.Svc.Submit(ctx, form, map[string]any{"name": "Wes", "email": "wes@wesco.example", "seats": "6-10", "coc": true}, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	deal, _ := dealOf(f, sub.DealID)
	if deal.Fields["seats"] != "6-10" || deal.Fields["coc_accepted"] != "Yes" {
		t.Fatalf("the answer is kept on the deal, the tick fills the select: %+v", deal.Fields)
	}
	var seats model.FieldDef
	for _, d := range f.Store.Data().CRM.Config.Fields {
		if d.Key == "seats" {
			seats = d
		}
	}
	if len(seats.Options) != 2 || seats.Options[1].Value != "6-10" {
		t.Fatalf("the option is added to the field: %+v", seats.Options)
	}
	if b := f.Svc.Notifications("tim", false); !strings.Contains(b.Notifications[0].Body, "deal.seats: 6-10") {
		t.Fatalf("and reported: %s", b.Notifications[0].Body)
	}
	if fv := salestest.Must[service.FormView](t)(f.Svc.Form("demo")); len(fv.Warnings) != 1 || strings.Contains(fv.Warnings[0], "6-10") {
		t.Fatalf("one option left to add: %v", fv.Warnings)
	}
}

// cfpWorld is a call for papers with a deadline ahead, co-speakers, and
// three talks: Ann from Acme (acme.io), Bob on gmail with a co-speaker at
// beta.io, Cy.
type cfpWorld struct {
	f             *salestest.Fixture
	form          model.Form
	ann, bob, cy  model.Submission
	annTok        string
	petr, tim, kv service.Visitor
}

func newCFP(t *testing.T) *cfpWorld {
	t.Helper()
	ctx := context.Background()
	f := salestest.New(t)
	f.V3(t)
	p := pipeline(t, f)
	form := cfpForm(p)
	form.Fields = append(form.Fields, model.FormField{Key: "co", Label: "Co-speakers", Type: model.FieldSpeakers},
		model.FormField{Key: "company", Label: "Company", Type: model.FieldText, MapsTo: "company.name"})
	form.Deadline = salestest.Today.Add(48 * time.Hour).Format(time.RFC3339)
	form = salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", form)).Form
	w := &cfpWorld{f: f, form: form, petr: vis("petr@beta.io"), tim: adminVis("tim"), kv: vis("kvaps")}
	var err error
	if w.ann, err = f.Svc.Submit(ctx, form, map[string]any{"name": "Ann Berg", "email": "ann@acme.io", "company": "Acme", "talk": "Etcd at scale"}, forms.SubmissionMeta{}); err != nil {
		t.Fatal(err)
	}
	w.annTok = w.ann.EditToken
	w.bob, _ = f.Svc.Submit(ctx, form, map[string]any{"name": "Bob Ito", "email": "bob@gmail.com", "talk": "KubeVirt",
		"co": []map[string]any{{"name": "Lin Wu", "email": "lin@beta.io", "bio": "SRE"}}}, forms.SubmissionMeta{})
	w.cy, _ = f.Svc.Submit(ctx, form, map[string]any{"name": "Cy Dahl", "email": "cy@cyco.example", "talk": "Cilium"}, forms.SubmissionMeta{})
	return w
}

func TestCFPCoSpeakersAndEditLink(t *testing.T) {
	w := newCFP(t)
	f := w.f
	if w.annTok == "" || w.ann.EditKey != model.EditKey(w.annTok) {
		t.Fatal("a submission before the deadline gets an edit link")
	}
	if strings.Contains(storeDump(f), w.annTok) {
		t.Fatal("only the token's hash is stored")
	}
	bobDeal, _ := dealOf(f, w.bob.DealID)
	if len(bobDeal.PersonIDs) != 2 {
		t.Fatalf("the co-speaker is a person of the deal: %+v", bobDeal.PersonIDs)
	}
	// The speaker edits the talk.
	if _, ok := f.Svc.EditableSubmission(w.form, w.annTok); !ok {
		t.Fatal("editable")
	}
	if _, ok := f.Svc.EditableSubmission(w.form, "wrong"); ok {
		t.Fatal("a wrong token")
	}
	ans := map[string]any{"name": "Ann Berg", "email": "ann@acme.io", "company": "Acme", "talk": "Etcd at scale, revisited",
		"co": []map[string]any{{"name": "Max Roe", "email": "max@acme.io"}}}
	x := salestest.Must[model.Submission](t)(f.Svc.EditSubmission(context.Background(), w.form, w.annTok, ans))
	deal, _ := dealOf(f, x.DealID)
	if deal.Title != "Etcd at scale, revisited" || len(deal.PersonIDs) != 2 || x.EditedAt == "" {
		t.Fatalf("the deal follows: %+v", deal)
	}
	notes := 0
	for _, n := range f.Store.Data().CRM.Notes {
		if n.DealID == deal.ID && strings.Contains(n.Body, "Talk title") {
			notes++
		}
	}
	if notes != 1 {
		t.Fatal("a note says what changed")
	}
	// After the deadline: closed.
	f.Svc.Now = func() time.Time { return salestest.Today.Add(72 * time.Hour) }
	if _, ok := f.Svc.EditableSubmission(w.form, w.annTok); ok {
		t.Fatal("closed after the deadline")
	}
}

func storeDump(f *salestest.Fixture) string {
	var b strings.Builder
	for _, x := range f.Store.Data().CRM.Submissions {
		b.WriteString(x.EditKey + " " + x.EditToken + "\n")
	}
	return b.String()
}

func TestCFPConflictsAbstainAndBlindSpeakers(t *testing.T) {
	w := newCFP(t)
	f := w.f
	// petr@beta.io works where Bob's co-speaker does: Bob's talk is hidden
	// from him and he cannot score it.
	list := salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(w.petr, service.SubmissionFilter{Form: "cfp"}))
	if len(list) != 2 || slices.ContainsFunc(list, func(v service.SubmissionView) bool { return v.ID == w.bob.ID }) {
		t.Fatalf("the found conflict hides the talk: %d", len(list))
	}
	_, err := f.Svc.ReviewSubmission(w.petr, w.bob.ID, service.ReviewInput{Score: 5})
	code(t, err, "conflictOfInterest")
	_, err = f.Svc.Submission(w.petr, w.bob.ID)
	code(t, err, "conflictOfInterest")

	// kvaps scores Cy, then declares a conflict: Cy disappears for him
	// and his score stops counting.
	salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(w.kv, w.cy.ID, service.ReviewInput{Score: 1}))
	salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(vis("anna"), w.cy.ID, service.ReviewInput{Score: 5}))
	if err := f.Svc.DeclareConflict(w.kv, w.cy.ID, "a former colleague"); err != nil {
		t.Fatal(err)
	}
	v := salestest.Must[service.SubmissionView](t)(f.Svc.Submission(vis("anna"), w.cy.ID))
	if v.Stats.Count != 1 || *v.Stats.Average != 5 || v.Excluded != 1 {
		t.Fatalf("the conflicted score is left out: %+v", v.Stats)
	}
	if _, err := f.Svc.Submission(w.kv, w.cy.ID); err == nil {
		t.Fatal("hidden from kvaps")
	}
	if err := f.Svc.WithdrawConflict(w.kv, w.cy.ID); err != nil {
		t.Fatal(err)
	}
	code(t, f.Svc.WithdrawConflict(w.kv, w.cy.ID), "noConflict")

	// Abstaining: no score, but the others are revealed.
	v = salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(w.kv, w.ann.ID, service.ReviewInput{Abstain: true}))
	if v.Blind || v.MyReview == nil || !v.MyReview.Abstain || v.Stats.Abstained != 1 || v.Stats.Count != 0 {
		t.Fatalf("abstained: %+v", v)
	}
	_, err = f.Svc.ReviewSubmission(w.kv, w.ann.ID, service.ReviewInput{Abstain: true, Score: 3})
	code(t, err, "invalid")
	_, err = f.Svc.ReviewSubmission(w.kv, w.ann.ID, service.ReviewInput{})
	code(t, err, "invalid")

	// Blind: nobody sees the speakers while the review is open, admins
	// included; the undo preview hides them too.
	for _, who := range []service.Visitor{w.tim, w.kv} {
		v := salestest.Must[service.SubmissionView](t)(f.Svc.Submission(who, w.bob.ID))
		if !v.SpeakersHidden || v.Person != "" || v.Answers["co"] != nil || v.Answers["email"] != nil || v.Answers["talk"] != "KubeVirt" {
			t.Fatalf("%s sees the speaker: %+v", who.Login, v)
		}
	}

	// Closing locks the scores and shows the speakers to the admins only.
	salestest.Must[service.FormView](t)(f.Svc.CloseReview("tim", "cfp", true))
	_, err = f.Svc.ReviewSubmission(vis("anna"), w.ann.ID, service.ReviewInput{Score: 2})
	code(t, err, "reviewClosed")
	v = salestest.Must[service.SubmissionView](t)(f.Svc.Submission(w.tim, w.bob.ID))
	if v.SpeakersHidden || v.Person != "Bob Ito" || v.Answers["co"] == nil {
		t.Fatalf("an admin sees the speakers once closed: %+v", v)
	}
	if v := salestest.Must[service.SubmissionView](t)(f.Svc.Submission(w.kv, w.bob.ID)); !v.SpeakersHidden || v.Blind {
		t.Fatalf("a reviewer still does not, but sees the scores: %+v", v)
	}
	v = salestest.Must[service.SubmissionView](t)(f.Svc.Submission(w.tim, w.cy.ID))
	if len(v.Conflicts) != 0 {
		t.Fatalf("withdrawn: %+v", v.Conflicts)
	}
	v = salestest.Must[service.SubmissionView](t)(f.Svc.Submission(w.tim, w.bob.ID))
	if v.MyConflict != nil {
		t.Fatal("tim has none")
	}
	salestest.Must[service.FormView](t)(f.Svc.CloseReview("tim", "cfp", false))
	if fv := salestest.Must[service.FormView](t)(f.Svc.Form("cfp")); fv.ReviewClosedAt != "" {
		t.Fatal("reopened")
	}
}

func TestCFPDecisions(t *testing.T) {
	ctx := context.Background()
	w := newCFP(t)
	f := w.f
	_, err := f.Svc.SetDecision(w.tim, w.ann.ID, "accepted")
	code(t, err, "reviewOpen")
	salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(vis("anna"), w.bob.ID, service.ReviewInput{Score: 4}))
	salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(vis("anna"), w.cy.ID, service.ReviewInput{Score: 2}))
	salestest.Must[service.FormView](t)(f.Svc.CloseReview("tim", "cfp", true))
	_, err = f.Svc.SetDecision(w.tim, w.ann.ID, "maybe")
	code(t, err, "invalid")
	salestest.Must[service.SubmissionView](t)(f.Svc.SetDecision(w.tim, w.ann.ID, "accepted"))
	salestest.Must[service.SubmissionView](t)(f.Svc.SetDecision(w.tim, w.bob.ID, "waitlisted"))
	salestest.Must[service.SubmissionView](t)(f.Svc.SetDecision(w.tim, w.cy.ID, "waitlisted"))

	mails := salestest.Must[[]service.DecisionMailView](t)(f.Svc.DecisionMails("cfp"))
	if len(mails) != 3 || mails[0].Decision != model.DecisionAccept || mails[0].To[0] != "ann@acme.io" || mails[0].Name != "Ann Berg" ||
		!strings.Contains(mails[0].Body, `"Etcd at scale"`) {
		t.Fatalf("the preview: %+v", mails)
	}
	var bobMail service.DecisionMailView
	for _, m := range mails {
		if m.SubmissionID == w.bob.ID {
			bobMail = m
		}
	}
	if len(bobMail.To) != 2 || bobMail.To[1] != "lin@beta.io" {
		t.Fatalf("the co-speakers get it too: %+v", bobMail)
	}

	// Without a service mailbox nothing goes.
	_, err = f.Svc.SendDecisions(ctx, "tim", "cfp", nil)
	code(t, err, "noServiceMailbox")
	u, _ := f.Svc.ConnectMailbox("tim", "pc@aenix.io", "http://x/cb")
	q, _ := url.Parse(u)
	mb := salestest.Must[model.Mailbox](t)(f.Svc.FinishMailbox(ctx, "tim", q.Query().Get("state"), q.Query().Get("code")))
	if _, err := f.Svc.SetCRMSettings("tim", model.CRMSettings{ServiceMailbox: mb.ID}); err != nil {
		t.Fatal(err)
	}
	res := salestest.Must[service.DecisionSendResult](t)(f.Svc.SendDecisions(ctx, "tim", "cfp", nil))
	hub := f.Svc.V3.FakeHub
	if res.Sent != 3 || len(hub.Sent) != 4 {
		t.Fatalf("sent: %+v, %d mails", res, len(hub.Sent))
	}
	if again := salestest.Must[[]service.DecisionMailView](t)(f.Svc.DecisionMails("cfp")); len(again) != 0 {
		t.Fatal("each goes once")
	}

	// Promoting the waiting list accepts Bob (the better average), whose
	// acceptance mail is then due.
	v := salestest.Must[service.SubmissionView](t)(f.Svc.PromoteWaitlist(w.tim, "cfp"))
	if v.ID != w.bob.ID || v.Decision != model.DecisionAccept || v.DecisionSent != model.DecisionWaitlist {
		t.Fatalf("promoted: %+v", v)
	}
	res = salestest.Must[service.DecisionSendResult](t)(f.Svc.SendDecisions(ctx, "tim", "cfp", nil))
	if res.Sent != 1 || !strings.Contains(hub.Sent[len(hub.Sent)-1].Subject, "accepted") {
		t.Fatalf("the promotion mail: %+v", res)
	}
	salestest.Must[service.SubmissionView](t)(f.Svc.PromoteWaitlist(w.tim, "cfp"))
	_, err = f.Svc.PromoteWaitlist(w.tim, "cfp")
	code(t, err, "waitlistEmpty")
}

// TestCFPReviewerRole: a visitor with only the reviewer role scores,
// abstains on and declares conflicts with the talks of the forms naming
// them, blind like everyone else, and reaches nothing of another form.
func TestCFPReviewerRole(t *testing.T) {
	w := newCFP(t)
	f := w.f
	other := cfpForm(pipeline(t, f))
	other.Slug, other.Title = "cfp-2", "Another call"
	other = salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", other)).Form
	elsewhere, err := f.Svc.Submit(context.Background(), other, map[string]any{"name": "Dee Fox", "email": "dee@fox.example", "talk": "Talos"}, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	form := w.form
	form.Reviewers = []string{"rev"}
	salestest.Must[service.FormView](t)(f.Svc.UpdateForm("tim", form.ID, form))
	rev := service.Visitor{Login: "rev", Reviewer: true}

	mine := f.Svc.FormsFor(rev)
	if len(mine) != 1 || mine[0].ID != form.ID {
		t.Fatalf("only the form naming the reviewer: %+v", mine)
	}
	list := salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(rev, service.SubmissionFilter{}))
	if len(list) != 3 {
		t.Fatalf("the three talks of their form: %d", len(list))
	}
	for _, v := range list {
		want := model.BlindSubmission(form, v.Submission)
		if !v.SpeakersHidden || v.Person != "" || v.DealID != "" || len(v.Answers) != len(want.Answers) || v.Answers["email"] != nil {
			t.Fatalf("the same redaction as everyone's: %+v", v)
		}
	}
	_, err = f.Svc.Submissions(rev, service.SubmissionFilter{Form: "cfp-2"})
	code(t, err, "formNotFound")
	_, err = f.Svc.Submission(rev, elsewhere.ID)
	code(t, err, "submissionNotFound")
	_, err = f.Svc.ReviewSubmission(rev, elsewhere.ID, service.ReviewInput{Score: 4})
	code(t, err, "submissionNotFound")
	code(t, f.Svc.DeclareConflict(rev, elsewhere.ID, "x"), "submissionNotFound")

	v := salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(rev, w.ann.ID, service.ReviewInput{Score: 4}))
	if v.MyReview == nil || v.MyReview.Score != 4 || !v.SpeakersHidden {
		t.Fatalf("the reviewer scores blind: %+v", v)
	}
	v = salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(rev, w.bob.ID, service.ReviewInput{Abstain: true}))
	if v.MyReview == nil || !v.MyReview.Abstain {
		t.Fatalf("the reviewer abstains: %+v", v)
	}
	if err := f.Svc.DeclareConflict(rev, w.cy.ID, "a friend"); err != nil {
		t.Fatal(err)
	}
	if list := salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(rev, service.SubmissionFilter{})); len(list) != 2 {
		t.Fatalf("the conflicted talk leaves the reviewer's list: %d", len(list))
	}
	if err := f.Svc.WithdrawConflict(rev, w.cy.ID); err != nil {
		t.Fatal(err)
	}
	// Held talks wait for the spam check and are not the committee's yet.
	held, err := f.Svc.Submit(context.Background(), form, map[string]any{"name": "Eve Ray", "email": "eve@ray.example", "talk": "Fast"},
		forms.SubmissionMeta{Signals: []string{model.SignalTooFast}})
	if err != nil || held.Status != model.SubmissionHeld {
		t.Fatalf("a held talk: %v %+v", err, held.Status)
	}
	_, err = f.Svc.Submission(rev, held.ID)
	code(t, err, "submissionNotFound")
	// Without the reviewer role nor edit access, nothing is scored.
	_, err = f.Svc.ReviewSubmission(service.Visitor{Login: "ro", CanRead: true}, w.ann.ID, service.ReviewInput{Score: 3})
	code(t, err, "readOnly")
}

// connectServiceBox connects a mailbox and makes it the service mailbox.
func connectServiceBox(t *testing.T, f *salestest.Fixture) {
	t.Helper()
	u, _ := f.Svc.ConnectMailbox("tim", "pc@aenix.io", "http://x/cb")
	q, _ := url.Parse(u)
	mb := salestest.Must[model.Mailbox](t)(f.Svc.FinishMailbox(context.Background(), "tim", q.Query().Get("state"), q.Query().Get("code")))
	if _, err := f.Svc.SetCRMSettings("tim", model.CRMSettings{ServiceMailbox: mb.ID}); err != nil {
		t.Fatal(err)
	}
}
