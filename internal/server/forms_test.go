package server_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/server"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// formWorld is a CRM with a pipeline, two custom fields, a company on
// record, a connected service mailbox and an active demo form, served by
// the whole server under a clock the test moves.
type formWorld struct {
	f     *salestest.Fixture
	srv   *httptest.Server
	now   *time.Time
	acme  model.Company
	form  service.FormView
	stage string
}

func newFormWorld(t *testing.T) *formWorld {
	t.Helper()
	ctx := context.Background()
	f := salestest.New(t)
	f.V3(t)
	s := salestest.Str
	p := salestest.Must[model.Pipeline](t)(f.Svc.CreatePipeline("tim", service.PipelineInput{Name: s("Inbound"),
		Stages: &[]service.StageInput{{Name: s("New")}, {Name: s("Won"), Kind: s("won")}}}))
	salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "deal", service.FieldInput{Label: s("Cluster size"), Type: s("select"),
		Options: &[]model.Option{{Value: "s", Label: "Small"}, {Value: "l", Label: "Large"}}}))
	salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "company", service.FieldInput{Label: s("Fleet"), Type: s("text")}))
	acme := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: s("Acme"), Domain: s("acme.io")}))
	u, _ := f.Svc.ConnectMailbox("tim", "tim@aenix.io", "http://x/cb")
	q, _ := url.Parse(u)
	mb, err := f.Svc.FinishMailbox(ctx, "tim", q.Query().Get("state"), q.Query().Get("code"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.SetCRMSettings("tim", model.CRMSettings{ServiceMailbox: mb.ID}); err != nil {
		t.Fatal(err)
	}
	form := salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", model.Form{Slug: "demo", Title: "Book a demo", Language: "en", Active: true,
		Fields: []model.FormField{
			{Key: "name", Label: "Name", Type: model.FieldText, Required: true, MapsTo: "person.name"},
			{Key: "email", Label: "Email", Type: model.FieldEmail, Required: true, MapsTo: "person.email"},
			{Key: "company", Label: "Company", Type: model.FieldText, MapsTo: "company.name"},
			{Key: "size", Label: "Cluster size", Type: model.FieldSelect, MapsTo: "deal.cluster_size",
				Options: []model.Option{{Value: "s", Label: "Small"}, {Value: "l", Label: "Large"}}},
			{Key: "fleet", Label: "Fleet", Type: model.FieldText, MapsTo: "company.fleet"},
			{Key: "consent", Label: "I agree", Type: model.FieldConsent, Required: true},
		},
		Target:         model.FormTarget{Kind: model.TargetDeal, PipelineID: p.ID, StageID: p.Stages[0].ID, Source: "inbound", Owner: "tim"},
		Notify:         []string{"tim"},
		AllowedOrigins: []string{"https://aenix.io"},
		ThankYou:       "Thanks!",
	}))
	now := salestest.Today
	w := &formWorld{f: f, now: &now, acme: acme, form: form, stage: p.Stages[0].ID}
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>aemarket</title>")}}
	w.srv = httptest.NewServer(server.New(server.Config{DevLogin: "tim", UI: ui, SessionKey: "a session key",
		Now: func() time.Time { return *w.now }}, f.Svc).Handler())
	t.Cleanup(w.srv.Close)
	return w
}

// token renders the form's page and reads its token.
func (w *formWorld) token(t *testing.T) string {
	t.Helper()
	resp, err := http.Get(w.srv.URL + "/f/demo")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	page := string(raw)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the form's page without a sign-in: %d %s", resp.StatusCode, page)
	}
	const mark = `name="_token" value="`
	i := strings.Index(page, mark)
	if i < 0 {
		t.Fatalf("no token in the page")
	}
	token, _, _ := strings.Cut(page[i+len(mark):], `"`)
	return token
}

func (w *formWorld) post(t *testing.T, vals url.Values) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", w.srv.URL+"/f/demo", strings.NewReader(vals.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", "https://aenix.io")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://aenix.io" {
		t.Fatalf("an embedded form's origin is allowed: %q", got)
	}
	return resp.StatusCode, string(raw)
}

func TestFormSubmissionEndToEnd(t *testing.T) {
	w := newFormWorld(t)
	f := w.f
	tok := w.token(t)
	*w.now = w.now.Add(10 * time.Second)
	code, body := w.post(t, url.Values{"_token": {tok}, "name": {"Anna Berg"}, "email": {"anna@acme.io"}, "company": {"Acme"},
		"size": {"l"}, "fleet": {"40 clusters"}, "consent": {"on"}, "_page": {"https://aenix.io/demo/?utm_source=newsletter&utm_campaign=dec"}})
	if code != http.StatusOK || !strings.Contains(body, `"thank_you":"Thanks!"`) || !strings.Contains(body, "submission_id") {
		t.Fatalf("submission: %d %s", code, body)
	}
	d := f.Store.Data()
	if len(d.CRM.Submissions) != 1 {
		t.Fatalf("submissions %+v", d.CRM.Submissions)
	}
	sub := d.CRM.Submissions[0]
	if sub.Status != model.SubmissionNew || sub.CompanyID != w.acme.ID || sub.PersonID == "" || sub.DealID == "" ||
		sub.UTM.Source != "newsletter" || sub.UTM.Campaign != "dec" || sub.Origin != "https://aenix.io" {
		t.Fatalf("the submission keeps what it created and where it came from: %+v", sub)
	}
	var anna model.Person
	for _, p := range d.People {
		if p.ID == sub.PersonID {
			anna = p
		}
	}
	if anna.Name != "Anna Berg" || anna.Email != "anna@acme.io" || anna.CompanyID != w.acme.ID {
		t.Fatalf("a new person at the company found by the email's domain: %+v", anna)
	}
	for _, c := range d.Companies {
		if c.ID == w.acme.ID && c.Fields["fleet"] != "40 clusters" {
			t.Fatalf("the company's custom field is merged: %+v", c.Fields)
		}
	}
	if len(d.Companies) != 1 {
		t.Fatalf("no second company: %+v", d.Companies)
	}
	deal := d.CRM.Deals[0]
	if deal.Status != model.DealOpen || deal.StageID != w.stage || deal.CompanyID != w.acme.ID || deal.PrimaryPersonID != anna.ID ||
		deal.Fields["cluster_size"] != "l" || deal.SubmissionID != sub.ID || deal.FormID != w.form.ID || deal.UTM.Campaign != "dec" || deal.Owner != "tim" {
		t.Fatalf("the deal: %+v", deal)
	}
	engaged := 0
	for _, x := range d.Touches {
		if x.Kind == model.TouchEngaged && x.PersonID == anna.ID && x.CompanyID == w.acme.ID {
			engaged++
		}
	}
	if engaged != 1 {
		t.Fatalf("one engaged touch: %+v", d.Touches)
	}
	bell := f.Svc.Notifications("tim", false)
	if bell.Unseen != 1 || bell.Notifications[0].SubmissionID != sub.ID || !bell.Notifications[0].Mail ||
		!strings.Contains(bell.Notifications[0].Body, "Cluster size: l") {
		t.Fatalf("the notify login's bell: %+v", bell)
	}

	// The loop mails the notification from the service mailbox, once.
	res, err := f.Svc.RemindTick(context.Background())
	if err != nil || res.Mailed != 1 {
		t.Fatalf("tick: %+v %v", res, err)
	}
	hub := f.Svc.V3.FakeHub
	if len(hub.Sent) != 1 || hub.Sent[0].To != "tim@aenix.io" || !strings.Contains(hub.Sent[0].Subject, "Book a demo: Anna Berg") {
		t.Fatalf("mail: %+v", hub.Sent)
	}
	if res, _ := f.Svc.RemindTick(context.Background()); res.Mailed != 0 || len(hub.Sent) != 1 {
		t.Fatalf("a notification is mailed once: %+v", res)
	}

	// The same person again within the repeat window: reused, no second
	// deal; the answers go to the open one as a note, and one
	// notification says so.
	tok = w.token(t)
	*w.now = w.now.Add(10 * time.Second)
	if code, body := w.post(t, url.Values{"_token": {tok}, "name": {"Anna Berg"}, "email": {"ANNA@acme.io"}, "consent": {"true"}}); code != http.StatusOK {
		t.Fatalf("again: %d %s", code, body)
	}
	d = f.Store.Data()
	if len(d.People) != 1 || len(d.CRM.Deals) != 1 || len(d.CRM.Submissions) != 2 || len(d.CRM.Notes) != 1 || d.CRM.Notes[0].DealID != deal.ID {
		t.Fatalf("the person is found by email, the deal joined: people %d deals %d notes %+v", len(d.People), len(d.CRM.Deals), d.CRM.Notes)
	}
	if b := f.Svc.Notifications("tim", false); b.Unseen != 2 || !strings.Contains(b.Notifications[0].Body, "sent the form “Book a demo” again") {
		t.Fatalf("one notification for the repeat: %+v", b.Notifications[0])
	}
	// After the window, a second deal.
	*w.now = w.now.Add(25 * time.Hour)
	tok = w.token(t)
	*w.now = w.now.Add(10 * time.Second)
	if code, body := w.post(t, url.Values{"_token": {tok}, "name": {"Anna Berg"}, "email": {"anna@acme.io"}, "consent": {"true"}}); code != http.StatusOK {
		t.Fatalf("later: %d %s", code, body)
	}
	if d = f.Store.Data(); len(d.CRM.Deals) != 2 {
		t.Fatalf("after the window a new deal: %d", len(d.CRM.Deals))
	}

	// A missing required answer is a field error with a fresh token.
	tok = w.token(t)
	*w.now = w.now.Add(10 * time.Second)
	if code, body := w.post(t, url.Values{"_token": {tok}, "name": {"Bob"}, "consent": {"true"}}); code != http.StatusUnprocessableEntity || !strings.Contains(body, `"email"`) {
		t.Fatalf("a missing email: %d %s", code, body)
	}
}

func TestFormSpamCreatesNothing(t *testing.T) {
	w := newFormWorld(t)
	f := w.f
	before := f.Store.Data()
	tok := w.token(t)
	// Sent a second after the page was rendered with the honeypot filled:
	// a bot.
	*w.now = w.now.Add(time.Second)
	code, body := w.post(t, url.Values{"_token": {tok}, "_website": {"http://spam"}, "name": {"Bot"}, "email": {"bot@spam.example"}, "consent": {"true"}})
	if code != http.StatusOK || strings.Contains(body, "submission_id") {
		t.Fatalf("spam is answered like a success, without the id: %d %s", code, body)
	}
	tok = w.token(t)
	*w.now = w.now.Add(10 * time.Second)
	if code, _ := w.post(t, url.Values{"_token": {tok}, "_website": {"http://spam"}, "name": {"Bot"}, "email": {"bot@spam.example"}, "consent": {"true"}}); code != http.StatusOK {
		t.Fatalf("honeypot: %d", code)
	}
	d := f.Store.Data()
	if len(d.CRM.Submissions) != 2 {
		t.Fatalf("spam is stored: %+v", d.CRM.Submissions)
	}
	reasons := map[string]bool{}
	for _, x := range d.CRM.Submissions {
		if x.Status != model.SubmissionSpam || x.PersonID != "" || x.DealID != "" {
			t.Fatalf("spam creates nothing: %+v", x)
		}
		reasons[x.SpamReason] = true
	}
	if !reasons["honeypot, too fast"] || !reasons["honeypot"] {
		t.Fatalf("the reasons are kept: %v", reasons)
	}
	if len(d.People) != len(before.People) || len(d.Companies) != len(before.Companies) || len(d.CRM.Deals) != 0 ||
		len(d.Touches) != len(before.Touches) || len(d.CRM.Notifications) != 0 {
		t.Fatalf("spam created records: people %d companies %d deals %d notifications %d", len(d.People), len(d.Companies), len(d.CRM.Deals), len(d.CRM.Notifications))
	}
	// The submissions list hides spam unless asked.
	if list, _ := f.Svc.Submissions(vis("tim"), service.SubmissionFilter{}); len(list) != 0 {
		t.Fatalf("spam is not listed by default: %d", len(list))
	}
	if list, _ := f.Svc.Submissions(vis("tim"), service.SubmissionFilter{Status: "spam"}); len(list) != 2 {
		t.Fatalf("spam on request: %d", len(list))
	}
}

func TestFormsKey(t *testing.T) {
	a, b := server.FormsKey("", "session"), server.FormsKey("", "session")
	if string(a) != string(b) || len(a) != 32 || string(a) == "session" {
		t.Fatal("the forms key is derived from the session key, stably")
	}
	if string(server.FormsKey("own", "session")) != "own" {
		t.Fatal("AEMARKET_FORMS_KEY wins")
	}
	first, second := server.FormsKey("", ""), server.FormsKey("", "")
	if string(first) == string(second) {
		t.Fatal("without either, a random key")
	}
}

// vis is a user who reads and writes; admin also administers.
func vis(login string) service.Visitor {
	return service.Visitor{Login: login, CanRead: true, CanWrite: true}
}

func TestParseTrustedProxies(t *testing.T) {
	got, err := server.ParseTrustedProxies(" 10.244.0.0/16, 192.0.2.7 ,2001:db8::/32,")
	if err != nil || fmt.Sprint(got) != "[10.244.0.0/16 192.0.2.7/32 2001:db8::/32]" {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := server.ParseTrustedProxies(""); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	if _, err := server.ParseTrustedProxies("10.0.0.0/99"); err == nil {
		t.Fatal("a bad CIDR passed")
	}
}
