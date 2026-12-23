package service_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/quotedprintable"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// body is a relayed message with its quoted-printable parts decoded.
func body(t *testing.T, raw string) string {
	t.Helper()
	b, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(raw)))
	if err != nil {
		return raw
	}
	return string(b)
}

func mailTo(t *testing.T, w *campaignWorld, to string) string {
	t.Helper()
	for _, m := range w.relay.Mails() {
		if strings.EqualFold(m.To, to) {
			return m.Data
		}
	}
	t.Fatalf("no message to %s among %d", to, len(w.relay.Mails()))
	return ""
}

var listUnsubRe = regexp.MustCompile(`<https://aemarket\.test/u\?t=([^>&]+)[^>]*>`)

func (w *campaignWorld) settings(t *testing.T, edit func(*model.CampaignSettings)) {
	t.Helper()
	st := w.f.Svc.Settings()
	edit(&st.Campaigns)
	if err := w.f.Store.Apply("tim", "settings", store.Change{Settings: &st}); err != nil {
		t.Fatal(err)
	}
}

func (w *campaignWorld) send(t *testing.T, c model.Campaign) {
	t.Helper()
	ctx := context.Background()
	if _, err := w.f.Svc.ScheduleCampaign(ctx, "tim", c.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.f.Svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestOpaqueUnsubscribeLinks(t *testing.T) {
	w := newCampaignWorld(t)
	svc := w.f.Svc
	c := w.campaign(t)
	w.send(t, c)
	raw := mailTo(t, w, "anna@gmail.com")
	m := listUnsubRe.FindStringSubmatch(strings.ReplaceAll(raw, "\r\n ", ""))
	if m == nil {
		t.Fatalf("no one-click link:\n%s", raw)
	}
	tok := m[1]
	if strings.Contains(strings.ToLower(tok), "anna") || strings.Contains(strings.ToLower(tok), "gmail") {
		t.Fatalf("the token names the address: %s", tok)
	}
	info := salestest.Must[service.UnsubscribeInfo](t)(svc.UnsubscribeLookup(tok))
	if info.Email != "anna@gmail.com" || info.Campaign != "December" || info.Done {
		t.Fatalf("lookup: %+v", info)
	}
	if info = salestest.Must[service.UnsubscribeInfo](t)(svc.Unsubscribe(tok)); !info.Done {
		t.Fatalf("unsubscribe: %+v", info)
	}
	if why, ok := model.Suppressed(w.f.Store.Data().CRM.Suppressions, "anna@gmail.com"); !ok || why != model.SuppressUnsubscribed {
		t.Fatalf("suppressed: %v %v", why, ok)
	}
	for _, x := range w.f.Store.Data().CRM.Suppressions {
		if x.Email == "anna@gmail.com" && strings.Contains(x.Source, "anna") {
			t.Fatalf("the source names no address: %+v", x)
		}
	}
	// The footer carries the postal address on separate parts of one line.
	if b := body(t, raw); !strings.Contains(b, "Na Poříčí 1") || !strings.Contains(b, "agreed to hear from") {
		t.Fatalf("footer:\n%s", b)
	}
}

func TestSendingHoldAndResume(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	c := w.campaign(t)
	w.send(t, c)
	var bobMsg string
	for _, r := range w.f.Store.Data().CRM.Campaigns[0].Recipients {
		if r.Email == "bob@acme.com" {
			bobMsg = r.MessageID
		}
	}
	// An admin named only in AEMARKET_ADMINS hears of the hold as well.
	svc.Ops.Admins = []string{"root"}
	// One complaint in two messages is far over the 0.3% hold level.
	if _, err := svc.CampaignEvents([]mailsend.Event{{Kind: mailsend.EventComplaint, Email: "bob@acme.com", MessageID: bobMsg, At: "2026-12-01T11:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	rep := svc.Deliverability(ctx, false)
	if !rep.Hold.Held || !strings.Contains(rep.Hold.Reason, "complaints are at 50%") {
		t.Fatalf("held: %+v", rep.Hold)
	}
	if bell := svc.Notifications("root", false); bell.Unseen == 0 || bell.Notifications[0].Kind != model.NotifyDeliverability {
		t.Fatalf("the bell of an AEMARKET_ADMINS admin: %+v", bell)
	}
	var item service.StatusItem
	status := svc.OpsStatus()
	for _, it := range status.Items {
		if it.Key == "sending" {
			item = it
		}
	}
	if !status.Red || item.State != service.StatusRed || !strings.Contains(item.Detail, "complaints are at 50%") {
		t.Fatalf("the status names the hold: %+v", item)
	}
	erin := "erin@acme.com"
	p := salestest.Must[model.Person](t)(svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Erin"), Email: &erin, CompanyID: &w.co.ID}))
	p.Consent = &model.Consent{Source: "form:newsletter", At: "2026-11-01T10:00:00Z", Marketing: true}
	if err := w.f.Store.Apply("tim", "consent", store.Change{People: []model.Person{p}}); err != nil {
		t.Fatal(err)
	}
	c2 := w.campaign(t)
	before := len(w.relay.Mails())
	if _, err := svc.ScheduleCampaign(ctx, "tim", c2.ID, ""); err == nil {
		t.Fatal("a held sender schedules nothing")
	}
	if err := svc.SendCampaigns(ctx); err != nil || len(w.relay.Mails()) != before {
		t.Fatalf("a hold sends nothing: %v %d", err, len(w.relay.Mails())-before)
	}
	if cur := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID)); cur.Status != model.CampaignSent {
		t.Fatalf("a campaign with nothing left is still finished: %s", cur.Status)
	}
	if _, err := svc.SeedTestCampaign(ctx, "tim", c2.ID); err == nil {
		t.Fatal("a seed test waits for the hold too")
	}
	chk := salestest.Must[service.CampaignCheck](t)(svc.LintCampaign(ctx, c2.ID))
	if !chk.Blocking {
		t.Fatal("the checklist names the hold")
	}
	code(t, func() error { _, err := svc.ResumeSending(ctx, "tim", " "); return err }(), "invalid")
	rep = salestest.Must[service.DeliverabilityReport](t)(svc.ResumeSending(ctx, "tim", "removed the bought list"))
	if rep.Hold.Held || rep.Hold.ResumedBy != "tim" {
		t.Fatalf("resumed: %+v", rep.Hold)
	}
	code(t, func() error { _, err := svc.ResumeSending(ctx, "tim", "again"); return err }(), "notHeld")
	if _, err := svc.ScheduleCampaign(ctx, "tim", c2.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendCampaigns(ctx); err != nil || len(w.relay.Mails()) != before+2 {
		t.Fatalf("after the resume Anna and Erin are mailed: %v %d", err, len(w.relay.Mails())-before)
	}
}

func TestSoftBouncesSuppressAfterTheLimit(t *testing.T) {
	w := newCampaignWorld(t)
	w.settings(t, func(c *model.CampaignSettings) { c.SoftBounceLimit = 2 })
	svc := w.f.Svc
	for i := 0; i < 2; i++ {
		c := w.campaign(t)
		w.send(t, c)
		var msg string
		for _, r := range salestest.Must[service.RecipientPage](t)(svc.CampaignRecipients(c.ID, "", 0, 0)).Recipients {
			if r.Email == "anna@gmail.com" {
				msg = r.MessageID
			}
		}
		if _, err := svc.CampaignEvents([]mailsend.Event{{Kind: mailsend.EventBounceSoft, Email: "anna@gmail.com", MessageID: msg, At: "2026-12-01T10:0" + string(rune('1'+i)) + ":00Z", Detail: "452 mailbox full"}}); err != nil {
			t.Fatal(err)
		}
		_, ok := model.Suppressed(w.f.Store.Data().CRM.Suppressions, "anna@gmail.com")
		if ok != (i == 1) {
			t.Fatalf("after %d soft bounces suppressed=%v", i+1, ok)
		}
	}
	if why, _ := model.Suppressed(w.f.Store.Data().CRM.Suppressions, "anna@gmail.com"); why != model.SuppressSoftBounce {
		t.Fatalf("reason: %v", why)
	}
}

func TestSeedsAndClickTracking(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	w.settings(t, func(c *model.CampaignSettings) { c.SeedAddresses = []string{"Seed@Gmail.com"} })
	c := w.campaign(t)
	on := true
	c = salestest.Must[model.Campaign](t)(svc.UpdateCampaign("tim", c.ID, service.CampaignInput{ClickTracking: &on}))
	seeded := salestest.Must[model.Campaign](t)(svc.SeedTestCampaign(ctx, "tim", c.ID))
	if len(seeded.Seeds) != 1 || seeded.Seeds[0].Email != "seed@gmail.com" || seeded.Seeds[0].MessageID == "" {
		t.Fatalf("seeds: %+v", seeded.Seeds)
	}
	if _, err := svc.CampaignEvents([]mailsend.Event{{Kind: mailsend.EventDelivery, Email: "seed@gmail.com", MessageID: seeded.Seeds[0].MessageID, At: "2026-12-01T10:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	cur := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID))
	if cur.Seeds[0].Status != model.RecipientDelivered || cur.Seeds[0].EventAt == "" || cur.Stats.Recipients != 0 {
		t.Fatalf("a seed's delivery is its own: %+v %+v", cur.Seeds, cur.Stats)
	}
	if _, ok := model.Suppressed(w.f.Store.Data().CRM.Suppressions, "seed@gmail.com"); ok {
		t.Fatal("seeds are never suppressed by their events")
	}

	w.send(t, c)
	b := body(t, mailTo(t, w, "anna@gmail.com"))
	if !strings.Contains(b, "https://aemarket.test/c?t=") || strings.Contains(b, `href="https://cozystack.io/blog/"`) {
		t.Fatalf("links are wrapped:\n%s", b)
	}
	link := regexp.MustCompile(`https://aemarket\.test/c\?t=([A-Za-z0-9_\-.%]+)`).FindStringSubmatch(b)
	target, err := svc.ClickRedirect(strings.ReplaceAll(link[1], "%3D", "="))
	if err != nil || target != "https://cozystack.io/blog/" {
		t.Fatalf("redirect: %q %v", target, err)
	}
	for _, r := range salestest.Must[service.RecipientPage](t)(svc.CampaignRecipients(c.ID, "", 0, 0)).Recipients {
		if r.Clicked != (r.Email == "anna@gmail.com") {
			t.Fatalf("the click is Anna's: %+v", r)
		}
	}
	if _, err := svc.ClickRedirect("forged.token"); err == nil {
		t.Fatal("an unsigned token is no open redirect")
	}
	forged, _ := mailsend.SignFields([]byte("another secret of at least thirty-two bytes"), "c1", c.ID, "k", "https://evil.example/")
	if _, err := svc.ClickRedirect(forged); err == nil {
		t.Fatal("a token of another secret is refused")
	}
}

func TestLegitimateInterestCampaigns(t *testing.T) {
	w := newCampaignWorld(t)
	svc := w.f.Svc
	if _, err := svc.UpdatePerson("tim", w.carl.ID, service.PersonInput{LegalBasis: &service.LegalBasisInput{Basis: "legitimate_interest", Note: "a customer since 2025"}}); err != nil {
		t.Fatal(err)
	}
	c := w.campaign(t)
	aud := salestest.Must[service.AudiencePreview](t)(svc.PreviewAudience(c.ID, nil))
	if aud.Total != 2 {
		t.Fatalf("by consent Carl is left out: %+v", aud)
	}
	c = salestest.Must[model.Campaign](t)(svc.UpdateCampaign("tim", c.ID, service.CampaignInput{Audience: &model.Audience{Segments: []model.Segment{model.SegmentDream100}, LegitimateInterest: true}}))
	aud = salestest.Must[service.AudiencePreview](t)(svc.PreviewAudience(c.ID, nil))
	if aud.Total != 3 {
		t.Fatalf("legitimate interest takes Carl in: %+v", aud)
	}
	w.send(t, c)
	carl, anna := body(t, mailTo(t, w, "carl@acme.com")), body(t, mailTo(t, w, "anna@gmail.com"))
	if !strings.Contains(carl, "business relationship") || strings.Contains(carl, "agreed") {
		t.Fatalf("Carl's footer says why without claiming consent:\n%s", carl)
	}
	if !strings.Contains(anna, "agreed to hear from") {
		t.Fatalf("Anna's footer:\n%s", anna)
	}
	// None is never mailed, whatever the campaign.
	if _, err := svc.UpdatePerson("tim", w.carl.ID, service.PersonInput{LegalBasis: &service.LegalBasisInput{Basis: "none"}}); err != nil {
		t.Fatal(err)
	}
	c2 := w.campaign(t)
	c2 = salestest.Must[model.Campaign](t)(svc.UpdateCampaign("tim", c2.ID, service.CampaignInput{Audience: &model.Audience{Segments: []model.Segment{model.SegmentDream100}, LegitimateInterest: true}}))
	aud = salestest.Must[service.AudiencePreview](t)(svc.PreviewAudience(c2.ID, nil))
	if aud.SkippedBy[model.SkipNoLegalBasis] != 1 {
		t.Fatalf("no basis: %+v", aud)
	}
}

func TestUnsuppressKeepsProtectedHistory(t *testing.T) {
	w := newCampaignWorld(t)
	svc := w.f.Svc
	code(t, svc.Unsuppress("tim", "dora@contoso.com", service.UnsuppressInput{Reason: "she asked", Confirm: false}), "invalid")
	if err := svc.Unsuppress("tim", "dora@contoso.com", service.UnsuppressInput{Reason: "she wrote to ask for the newsletter again", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	list := svc.Suppressions()
	if len(list) != 1 || list[0].Removed == nil || list[0].Reason != model.SuppressComplaint {
		t.Fatalf("history: %+v", list)
	}
}

func TestDoubleOptIn(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	salestest.Must[model.SenderIdentity](t)(svc.PutSender("tim", model.SenderIdentity{FromName: "Ænix", FromEmail: "news@news.aenix.io",
		PostalAddress: "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}))
	form := model.Form{Slug: "news", Title: "Newsletter", Active: true, Marketing: true, Target: model.FormTarget{Kind: model.TargetLead},
		Fields: []model.FormField{{Key: "email", Label: "Email", Type: model.FieldEmail, Required: true, MapsTo: "person.email"},
			{Key: "agree", Label: "Send me the newsletter", Type: model.FieldConsent}}}
	fv := salestest.Must[service.FormView](t)(svc.CreateForm("tim", form))
	if _, err := svc.Submit(ctx, fv.Form, map[string]any{"email": "fay@example.org", "agree": true}, forms.SubmissionMeta{Page: "https://aenix.io/news"}); err != nil {
		t.Fatal(err)
	}
	var fay model.Person
	for _, p := range w.f.Store.Data().People {
		if p.Email == "fay@example.org" {
			fay = p
		}
	}
	if fay.ID == "" || fay.MarketingConsent() || fay.PendingConsent == nil || fay.PendingConsent.FormID != fv.ID || fay.PendingConsent.FormVersion == "" {
		t.Fatalf("the consent waits for the confirmation: %+v %+v", fay.Consent, fay.PendingConsent)
	}
	raw := body(t, mailTo(t, w, "fay@example.org"))
	m := regexp.MustCompile(`https://aemarket\.test/confirm\?t=([A-Za-z0-9_\-.%]+)`).FindStringSubmatch(raw)
	if m == nil {
		t.Fatalf("no confirmation link:\n%s", raw)
	}
	tok := strings.ReplaceAll(m[1], "%3D", "=")
	if info := salestest.Must[service.ConsentInfo](t)(svc.ConsentLookup(tok)); info.Done {
		t.Fatal("opening the link changes nothing")
	}
	if info := salestest.Must[service.ConsentInfo](t)(svc.ConfirmConsent(tok)); !info.Done {
		t.Fatal("confirmed")
	}
	var p model.Person
	for _, x := range w.f.Store.Data().People {
		if x.ID == fay.ID {
			p = x
		}
	}
	if !p.MarketingConsent() || p.Consent.ConfirmedAt == "" || p.Consent.Method != model.ConsentDoubleOptIn || p.Consent.Page != "https://aenix.io/news" || p.Consent.FormVersion != fay.PendingConsent.FormVersion {
		t.Fatalf("recorded: %+v", p.Consent)
	}
	if _, err := svc.ConfirmConsent("forged"); err == nil {
		t.Fatal("a forged confirmation is refused")
	}

	// A submission the screening holds sends no confirmation; releasing
	// it does.
	held, err := svc.Submit(ctx, fv.Form, map[string]any{"email": "gus@example.org", "agree": true}, forms.SubmissionMeta{Signals: []string{model.SignalTooFast}})
	if err != nil || held.Status != model.SubmissionHeld {
		t.Fatalf("held: %v %+v", err, held)
	}
	for _, m := range w.relay.Mails() {
		if strings.EqualFold(m.To, "gus@example.org") {
			t.Fatal("a held submission sends no confirmation")
		}
	}
	salestest.Must[service.SubmissionView](t)(svc.SetSubmissionStatus(service.Visitor{Login: "tim", CanRead: true, CanWrite: true}, held.ID, "new", false))
	if raw := body(t, mailTo(t, w, "gus@example.org")); !strings.Contains(raw, "https://aemarket.test/confirm?t=") {
		t.Fatalf("the released submission is confirmed by mail:\n%s", raw)
	}
}

func TestExportAndErasePerson(t *testing.T) {
	w := newCampaignWorld(t)
	svc := w.f.Svc
	c := w.campaign(t)
	w.send(t, c)
	note := salestest.Must[model.Note](t)(svc.CreateNote("tim", service.NoteInput{Body: salestest.Str("Bob (bob@acme.com) asked for a demo"), PersonIDs: &[]string{w.bob.ID}, CompanyID: &w.co.ID}))

	// A private thread of another user's mailbox, and a deleted note in
	// the Trash, both name Bob.
	if err := w.f.Store.Apply("ann", "a private thread", store.Change{CRM: store.CRMChange{Mail: []model.MailThread{{
		ID: "01M8PRIV0000000000000000AA", Subject: "Pricing", Owner: "ann", At: "2026-12-01T10:00:00Z", CompanyID: w.co.ID,
		PersonIDs: []string{w.bob.ID}, Participants: []string{"Bob <bob@acme.com>"},
		Messages: []model.MailMessage{{From: "Bob <bob@acme.com>", To: []string{"ann@aenix.io"}, Bcc: []string{"bob@acme.com"}, At: "2026-12-01T10:00:00Z",
			Subject: "Pricing", BodyText: "Write to bob@acme.com please"}}}}}}); err != nil {
		t.Fatal(err)
	}
	trashed := salestest.Must[model.Note](t)(svc.CreateNote("tim", service.NoteInput{Body: salestest.Str("Call Bob"), PersonIDs: &[]string{w.bob.ID}}))
	if err := svc.DeleteNote("tim", trashed.ID); err != nil {
		t.Fatal(err)
	}
	if len(w.f.Store.Data().CRM.Undo) == 0 {
		t.Fatal("the deleted note is in the Trash")
	}

	zipped, name, err := svc.ExportPerson("tim", w.bob.ID)
	if err != nil || !strings.HasSuffix(name, ".zip") {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil || len(zr.File) == 0 || zr.File[0].Name != "person.json" {
		t.Fatalf("zip: %v", err)
	}
	rc, _ := zr.File[0].Open()
	var x service.PersonExport
	if err := json.NewDecoder(rc).Decode(&x); err != nil || x.Person.Email != "bob@acme.com" || len(x.Campaigns) != 1 || len(x.Notes) != 1 {
		t.Fatalf("export: %v %+v", err, x)
	}

	code(t, func() error {
		_, err := svc.ErasePerson("tim", w.bob.ID, service.EraseInput{Reason: "DSR-7"})
		return err
	}(), "invalid")
	res := salestest.Must[service.EraseResult](t)(svc.ErasePerson("tim", w.bob.ID, service.EraseInput{Reason: "DSR-7", Confirm: true}))
	if res.Recipients != 1 || res.Notes != 1 {
		t.Fatalf("erased: %+v", res)
	}
	d := w.f.Store.Data()
	for _, x := range d.People {
		if x.ID == w.bob.ID {
			t.Fatal("the person is gone")
		}
	}
	blob, _ := json.Marshal(d)
	if strings.Contains(string(blob), "bob@acme.com") {
		t.Fatal("the address is nowhere in the data")
	}
	if why, ok := model.Suppressed(d.CRM.Suppressions, "bob@acme.com"); !ok || why != model.SuppressErased {
		t.Fatalf("a later import cannot make Bob mailable: %v %v", why, ok)
	}
	cur := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID))
	if cur.Stats.Recipients != 2 {
		t.Fatalf("the campaign keeps its counts: %+v", cur.Stats)
	}
	for _, n := range d.CRM.Notes {
		if n.ID == note.ID && (len(n.PersonIDs) != 0 || !strings.Contains(n.Body, "[erased]")) {
			t.Fatalf("the note stays with the company without Bob: %+v", n)
		}
	}
	if _, err := svc.Suppress("tim", "bob@acme.com", ""); err == nil {
		t.Fatal("an erased address is suppressed already")
	}
	for _, th := range d.CRM.Mail {
		if th.ID == "01M8PRIV0000000000000000AA" && (len(th.PersonIDs) != 0 || th.Messages[0].From != "[erased]" || !strings.Contains(th.Messages[0].BodyText, "[erased]")) {
			t.Fatalf("the private thread is scrubbed like any other: %+v", th)
		}
	}
	if res.Threads != 1 || res.Undo == 0 {
		t.Fatalf("the private thread and the Trash entry count: %+v", res)
	}
	for _, u := range d.CRM.Undo {
		if strings.Contains(fmt.Sprint(u.Before, u.After), w.bob.ID) {
			t.Fatalf("the Trash keeps nothing of Bob: %+v", u)
		}
	}
	log := salestest.Must[[]model.AuditEvent](t)(svc.AuditLog(service.AuditFilter{}))
	kinds := map[model.AuditKind]string{}
	for _, e := range log {
		kinds[e.Kind] = e.Actor + " " + e.What + " " + e.Detail
	}
	if !strings.Contains(kinds[model.AuditExport], "tim person") || !strings.Contains(kinds[model.AuditErase], "DSR-7") ||
		strings.Contains(kinds[model.AuditErase], "bob@") {
		t.Fatalf("the export and the erasure are in the audit log: %v", kinds)
	}
}

// A recipient of a running campaign who loses their ground (the consent is
// withdrawn) is skipped before the next batch is marked as being sent, as
// a suppressed one is; the one already sent keeps its Message-ID.
func TestRunningCampaignRechecksTheGround(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	st := svc.Settings()
	st.Campaigns.ProviderPerHour = map[model.Provider]int{model.ProviderGmail: 1}
	if err := w.f.Store.Apply("tim", "caps", store.Change{Settings: &st}); err != nil {
		t.Fatal(err)
	}
	c := w.campaign(t)
	if _, err := svc.ScheduleCampaign(ctx, "tim", c.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendCampaigns(ctx); err != nil || len(w.relay.Mails()) != 1 {
		t.Fatalf("one Gmail message this hour: %v %d", err, len(w.relay.Mails()))
	}
	sentTo := w.relay.Mails()[0].To
	var waiting model.Person
	for _, p := range w.f.Store.Data().People {
		if (p.ID == w.anna.ID || p.ID == w.bob.ID) && !strings.EqualFold(p.Email, sentTo) {
			waiting = p
		}
	}
	waiting.Consent = nil
	if err := w.f.Store.Apply("tim", "withdraw", store.Change{People: []model.Person{waiting}}); err != nil {
		t.Fatal(err)
	}
	svc.Now = func() time.Time { return salestest.Today.Add(2 * time.Hour) }
	if err := svc.SendCampaigns(ctx); err != nil || len(w.relay.Mails()) != 1 {
		t.Fatalf("nothing more is sent: %v %d", err, len(w.relay.Mails()))
	}
	for _, r := range w.f.Store.Data().CRM.Campaigns[0].Recipients {
		if strings.EqualFold(r.Email, waiting.Email) && (r.Status != model.RecipientFailed || r.MessageID != "" || !strings.Contains(r.Error, "no longer in the audience")) {
			t.Fatalf("the recipient without a ground: %+v", r)
		}
	}
}
