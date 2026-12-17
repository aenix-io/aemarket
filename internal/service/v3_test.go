package service_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

var ctx = context.Background()

func co(t *testing.T, f *salestest.Fixture, name, domain string) model.Company {
	return salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str(name), Domain: salestest.Str(domain)}))
}

func person(t *testing.T, f *salestest.Fixture, name, company, role, email string) model.Person {
	return salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str(name), CompanyID: salestest.Str(company),
		Role: salestest.Str(role), Email: salestest.Str(email)}))
}

func TestEnrichmentCostsProvenanceAndBudget(t *testing.T) {
	f := salestest.New(t)
	if _, err := f.Svc.EnrichCompany(ctx, "tim", "x", "", true); err == nil {
		t.Fatal("an unknown company")
	}
	c := co(t, f, "Acme", "acme.com")
	if _, err := f.Svc.EnrichCompany(ctx, "tim", c.ID, "", false); err == nil || strings.Contains(err.Error(), "AEMARKET_") {
		t.Fatalf("without an enricher the refusal is a sentence without settings: %v", err)
	} else if e, ok := service.AsError(err); !ok || e.Code != "enricherNotConfigured" || !strings.Contains(e.Debug, "AEMARKET_APOLLO_KEY") {
		t.Fatalf("the administrator's details name what to set: %+v", e)
	}
	f.V3(t)

	dry, err := f.Svc.EnrichCompany(ctx, "tim", c.ID, "", true)
	if err != nil || dry.Credits != 1 || len(f.Store.Data().Credits) != 0 {
		t.Fatalf("a dry run says the cost and spends nothing: %+v %v", dry, err)
	}
	res, err := f.Svc.EnrichCompany(ctx, "tim", c.ID, "apollo", false)
	if err != nil || res.Company.Employees != 850 || res.Company.Provenance["employees"].Source != "apollo" || res.Company.Provenance["employees"].At != "2026-12-01" {
		t.Fatalf("filled with provenance: %+v %v", res, err)
	}

	found, err := f.Svc.FindPeople(ctx, "tim", c.ID, "", []string{"VP"}, nil, 10)
	if err != nil || len(found.Candidates) != 3 || found.Credits != 0 || found.EnrichCost != 3 {
		t.Fatalf("a search costs nothing and says what enriching would: %+v %v", found, err)
	}
	if len(f.Store.Data().People) != 0 {
		t.Fatal("a search writes nobody")
	}

	p := person(t, f, "Maria Keller", c.ID, "champion", "")
	enr, err := f.Svc.EnrichPeople(ctx, "tim", []string{p.ID}, "clay", false)
	if err != nil || len(enr.People) != 1 {
		t.Fatalf("%+v %v", enr, err)
	}
	got := f.Store.Data().People[0]
	if got.Email != "maria.keller@acme.com" || got.Provenance["email"].Source != "clay" || got.Provenance["linkedin"].Source != "clay" {
		t.Fatalf("email and LinkedIn filled, each stamped: %+v", got)
	}
	if v := f.Svc.View(); v.Credits.Spent != 2 {
		t.Fatalf("the ledger counts the month's spend: %+v", v.Credits)
	}

	st := f.Svc.Settings()
	st.Enrichment.MonthlyCredits = 2
	if _, err := f.Svc.UpdateSettings("tim", st); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.EnrichPeople(ctx, "tim", []string{p.ID}, "", false); err == nil || !strings.Contains(err.Error(), "0 of the month's 2 are left") {
		t.Fatalf("past the budget the tools refuse and say so: %v", err)
	}
}

func TestMailboxSignIn(t *testing.T) {
	f := salestest.New(t)
	if _, err := f.Svc.ConnectMailbox("tim", "", "http://x/cb"); err == nil {
		t.Fatal("without the provider and the key no mailbox connects")
	}
	f.V3(t)
	u, err := f.Svc.ConnectMailbox("tim", "tim@aenix.io", "http://127.0.0.1/api/mailboxes/callback")
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.Parse(u)
	state, code := q.Query().Get("state"), q.Query().Get("code")
	if _, err := f.Svc.FinishMailbox(ctx, "eve", state, code); err == nil {
		t.Fatal("a sign-in started by someone else is refused")
	}
	u, _ = f.Svc.ConnectMailbox("tim", "tim@aenix.io", "http://127.0.0.1/cb")
	q, _ = url.Parse(u)
	m, err := f.Svc.FinishMailbox(ctx, "tim", q.Query().Get("state"), q.Query().Get("code"))
	if err != nil || m.Email != "tim@aenix.io" || !strings.HasPrefix(m.Token, "v1:") || strings.Contains(m.Token, "fake-refresh") || m.WarmupID == "" || m.WarmupScore == nil {
		t.Fatalf("connected, token sealed, warm-up registered: %+v %v", m, err)
	}
	if _, err := f.Svc.FinishMailbox(ctx, "tim", q.Query().Get("state"), q.Query().Get("code")); err == nil {
		t.Fatal("a state is used once")
	}
	m2, err := f.Svc.UpdateMailbox(ctx, "tim", m.ID, service.MailboxInput{Paused: boolp(true)})
	if err != nil || !m2.Paused || m2.WarmupState != "suspended" {
		t.Fatalf("pausing pauses the warm-up too: %+v %v", m2, err)
	}
	if v := f.Svc.View(); len(v.Mailboxes) != 1 || v.Mailboxes[0].Ready || !strings.Contains(v.Mailboxes[0].NotReady, "paused") {
		t.Fatalf("%+v", v.Mailboxes)
	}
	if err := f.Svc.RemoveMailbox(ctx, "tim", m.ID); err != nil || len(f.Store.Data().Mailboxes) != 0 {
		t.Fatal("removed")
	}
}

func boolp(b bool) *bool { return &b }

const warmYAML = `name: Warm intro
applies_to: {segment: dream100}
roles: [champion, technical]
steps:
  - id: intro
    send: email
    template: intro
  - id: wait1
    wait: 5d
  - id: switch
    switch: next_role
    when: {any: [{no_reply_after: 10d}, {bounced: true}]}
on:
  replied: {stop: true}
`

func seqWorld(t *testing.T) (*salestest.Fixture, model.Company, model.Person, model.Person) {
	f := salestest.New(t)
	f.V3(t)
	c := co(t, f, "Acme", "acme.com")
	ann := person(t, f, "Ann Berg", c.ID, "champion", "ann@acme.com")
	bob := person(t, f, "Bob Ito", c.ID, "technical", "bob@acme.com")
	if _, err := f.Svc.SaveTemplate("tim", "intro", service.TemplateInput{Subject: "{{company}} and Cozystack", Body: "Hi {{first_name}},\n{{personal}}"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.SavePlaybook("tim", "warm", warmYAML); err != nil {
		t.Fatal(err)
	}
	u, _ := f.Svc.ConnectMailbox("tim", "tim@aenix.io", "http://x/cb")
	q, _ := url.Parse(u)
	if _, err := f.Svc.FinishMailbox(ctx, "tim", q.Query().Get("state"), q.Query().Get("code")); err != nil {
		t.Fatal(err)
	}
	return f, c, ann, bob
}

func TestPlaybooksAndTemplates(t *testing.T) {
	f, _, _, _ := seqWorld(t)
	if chk := f.Svc.CheckPlaybook("x", "name: X\nsteps:\n  - id: a\n    send: email\n    template: nope\n"); !strings.Contains(chk.Problem, `no template "nope"`) {
		t.Fatalf("%+v", chk)
	}
	if chk := f.Svc.CheckPlaybook("x", "name: X\nstepz: []\n"); !strings.Contains(chk.Problem, "does not read") {
		t.Fatalf("an unknown key is a mistake, said: %+v", chk)
	}
	if _, err := f.Svc.SavePlaybook("tim", "Bad Id", warmYAML); err == nil {
		t.Fatal("ids are slugs")
	}
	got, err := f.Svc.PlaybookYAML("warm")
	if err != nil || !strings.Contains(got.YAML, "no_reply_after: 10d") {
		t.Fatalf("%+v %v", got, err)
	}
	tpl, _ := f.Svc.ApproveTemplate("tim", "intro")
	if !tpl.Approved() {
		t.Fatal("approved")
	}
	tpl, _ = f.Svc.SaveTemplate("tim", "intro", service.TemplateInput{Subject: tpl.Subject, Body: "Changed"})
	if tpl.Approved() {
		t.Fatal("a changed text needs approval again")
	}
	if err := f.Svc.DeleteTemplate("tim", "intro"); err == nil {
		t.Fatal("a template a playbook uses stays")
	}
}

func TestApproveSendReplyAndSwitch(t *testing.T) {
	f, c, ann, bob := seqWorld(t)
	hub := f.Svc.V3.FakeHub
	if _, err := f.Svc.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	drafts := f.Svc.Drafts("")
	if len(drafts) != 1 || drafts[0].PersonID != ann.ID || len(hub.Sent) != 0 {
		t.Fatalf("a draft waits, nothing is sent: %+v", drafts)
	}
	d, err := f.Svc.EditDraft("tim", drafts[0].ID, service.DraftInput{Personal: salestest.Str("Loved your KubeCon talk.")})
	if err != nil || d.Personal == "" {
		t.Fatal(err)
	}
	res, err := f.Svc.ApproveDraft(ctx, "tim", d.ID, service.DraftInput{})
	if err != nil || !res.Sent || len(hub.Sent) != 1 || !strings.Contains(hub.Sent[0].Body, "Loved your KubeCon talk.") {
		t.Fatalf("approved and sent with the paragraph: %+v %v", res, err)
	}
	if _, err := f.Svc.ApproveDraft(ctx, "tim", d.ID, service.DraftInput{}); err == nil {
		t.Fatal("a sent draft is not sent twice")
	}

	q, err := f.Svc.SwitchSequence("tim", c.ID, "", "")
	if err == nil {
		t.Fatal("a switch by hand needs its reason")
	}
	q, err = f.Svc.SwitchSequence("tim", c.ID, "", "Ann is on leave")
	if err != nil || q.PersonID != bob.ID || !strings.Contains(q.History[len(q.History)-1].Reason, "Ann is on leave") {
		t.Fatalf("switched by hand with the reason: %+v %v", q, err)
	}
	drafts = f.Svc.Drafts("")
	if len(drafts) != 1 || drafts[0].PersonID != bob.ID {
		t.Fatalf("the next person's draft: %+v", drafts)
	}
	if _, err := f.Svc.SkipDraft("tim", drafts[0].ID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.Svc.SetSequencePaused("tim", c.ID, true, "holidays"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.SetSequencePaused("tim", c.ID, true, "again"); err == nil {
		t.Fatal("a paused one is not paused twice")
	}
	if q, _ := f.Svc.SetSequencePaused("tim", c.ID, false, ""); q.Status != model.SeqActive {
		t.Fatal("resumed")
	}

	if _, err := f.Svc.FakeReply(ctx, d.ID, model.ReplyReply, "Sure, let's talk"); err != nil {
		t.Fatal(err)
	}
	for _, s := range f.Svc.View().Sequences {
		if s.CompanyID == c.ID && (s.Status != model.SeqStopped || !strings.Contains(s.StatusReason, "Ann Berg replied")) {
			t.Fatalf("Ann's reply to the first email stops it: %+v", s)
		}
	}
	if len(f.Svc.Plan(7)) != 0 {
		t.Fatal("a stopped sequence plans nothing")
	}
}

func TestPipedriveWebhook(t *testing.T) {
	f := salestest.New(t)
	c := co(t, f, "Acme", "acme.com")
	c.Pipedrive = &model.PipedriveLink{DealID: 7, StageID: 99}
	if err := f.Store.Apply("tim", "pushed", storeChange(c)); err != nil {
		t.Fatal(err)
	}
	changed, err := f.Svc.PipedriveWebhook([]byte(`{"meta":{"action":"change","entity":"deal","entity_id":"7","version":"2.0"},"data":{"id":7,"stage_id":100,"pipeline_id":17,"status":"open"},"previous":{"stage_id":99}}`))
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	got := f.Store.Data().Companies[0].Pipedrive
	if got.StageID != 100 || got.PipelineID != 17 || got.Status != "open" || got.StageChangedAt == "" || got.DealID != 7 {
		t.Fatalf("%+v", got)
	}
	if changed, _ := f.Svc.PipedriveWebhook([]byte(`{"meta":{"object":"deal","action":"updated"},"current":{"id":8,"stage_id":1}}`)); changed {
		t.Fatal("a deal not from here is ignored")
	}
	if _, err := f.Svc.PipedriveWebhook([]byte(`not json`)); err == nil {
		t.Fatal("bad JSON is refused")
	}
}

func storeChange(c model.Company) store.Change { return store.Change{Companies: []model.Company{c}} }

// TestEditorsOwnTheirMailboxes: an editor connects and manages their own
// mailbox; another user's address they can neither sign in again (which
// would take its token) nor pause or remove; an admin manages any and
// keeps its owner; a viewer connects nothing.
func TestEditorsOwnTheirMailboxes(t *testing.T) {
	f := salestest.New(t)
	f.V3(t)
	valera := service.Visitor{Login: "valera", CanRead: true, CanWrite: true}
	tim := service.Visitor{Login: "tim", CanRead: true, CanWrite: true}
	boss := service.Visitor{Login: "boss", CanRead: true, CanWrite: true, CanAdmin: true}
	connect := func(v service.Visitor, email string) (model.Mailbox, error) {
		t.Helper()
		u, err := f.Svc.ConnectMailboxAs(v, email, "http://x/cb")
		if err != nil {
			return model.Mailbox{}, err
		}
		q, _ := url.Parse(u)
		return f.Svc.FinishMailbox(ctx, v.Login, q.Query().Get("state"), q.Query().Get("code"))
	}
	if _, err := f.Svc.ConnectMailboxAs(service.Visitor{Login: "ro", CanRead: true}, "ro@aenix.io", "http://x/cb"); err == nil {
		t.Fatal("a viewer connects a mailbox")
	}
	mine, err := connect(valera, "valera@aenix.io")
	if err != nil || mine.Owner != "valera" {
		t.Fatalf("an editor connects their own: %+v %v", mine, err)
	}
	timBox, err := connect(tim, "tim@aenix.io")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connect(valera, "tim@aenix.io"); err == nil {
		t.Fatal("an editor signs in another user's address")
	}
	if got := f.Store.Data().Mailboxes; len(got) != 2 {
		t.Fatalf("mailboxes: %+v", got)
	}
	if _, err := f.Svc.UpdateMailboxAs(ctx, valera, timBox.ID, service.MailboxInput{Paused: boolp(true)}); err == nil {
		t.Fatal("an editor pauses another user's mailbox")
	}
	if err := f.Svc.RemoveMailboxAs(ctx, valera, timBox.ID); err == nil {
		t.Fatal("an editor removes another user's mailbox")
	}
	if m, err := f.Svc.UpdateMailboxAs(ctx, valera, mine.ID, service.MailboxInput{Name: salestest.Str("Valera")}); err != nil || m.Name != "Valera" {
		t.Fatalf("an editor edits their own: %+v %v", m, err)
	}
	again, err := connect(boss, "tim@aenix.io")
	if err != nil || again.Owner != "tim" || again.ID != timBox.ID {
		t.Fatalf("an admin signs in another user's mailbox, which stays theirs: %+v %v", again, err)
	}
	if _, err := f.Svc.UpdateMailboxAs(ctx, boss, timBox.ID, service.MailboxInput{Paused: boolp(true)}); err != nil {
		t.Fatalf("an admin pauses any: %v", err)
	}
	if err := f.Svc.RemoveMailboxAs(ctx, valera, mine.ID); err != nil {
		t.Fatalf("an editor removes their own: %v", err)
	}
}
