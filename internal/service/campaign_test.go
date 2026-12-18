package service_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/mailsend/smtptest"
	"github.com/aenix-io/aemarket/internal/mailsend/snstest"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// fakeDNS answers the sending domain's records and the recipients' MX.
type fakeDNS struct {
	txt   map[string][]string
	mx    map[string][]string
	calls map[string]int
}

func (f *fakeDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	f.calls["txt:"+name]++
	if r, ok := f.txt[name]; ok {
		return r, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (f *fakeDNS) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	f.calls["mx:"+name]++
	hosts, ok := f.mx[name]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	var out []*net.MX
	for _, h := range hosts {
		out = append(out, &net.MX{Host: h + ".", Pref: 10})
	}
	return out, nil
}

func goodDNS(t *testing.T) *fakeDNS {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return &fakeDNS{calls: map[string]int{},
		txt: map[string][]string{
			"bounce.news.aenix.io":        {"v=spf1 include:amazonses.com -all"},
			"amazonses.com":               {"v=spf1 ip4:199.255.192.0/22 -all"},
			"s1._domainkey.news.aenix.io": {"v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(der)},
			"_dmarc.news.aenix.io":        {"v=DMARC1; p=quarantine; rua=mailto:dmarc-reports@aenix.io; adkim=r; aspf=r"},
		},
		mx: map[string][]string{
			"news.aenix.io":        {"aspmx.l.google.com"},
			"bounce.news.aenix.io": {"feedback-smtp.eu-central-1.amazonses.com"},
			"acme.com":             {"aspmx.l.google.com"},
			"contoso.com":          {"contoso-com.mail.protection.outlook.com"},
		}}
}

var secret = []byte("an unsubscribe secret of at least thirty-two bytes")

type campaignWorld struct {
	f     *salestest.Fixture
	relay *smtptest.Server
	dns   *fakeDNS
	anna  model.Person
	bob   model.Person
	carl  model.Person
	dora  model.Person
	co    model.Company
}

func newCampaignWorld(t *testing.T) *campaignWorld {
	t.Helper()
	f := salestest.New(t)
	w := &campaignWorld{f: f, relay: smtptest.New(t), dns: goodDNS(t)}
	f.Svc.Campaigns = service.CampaignDeps{Mailer: w.relay.Sender(), Resolver: w.dns, UnsubscribeSecret: secret, PublicURL: "https://aemarket.test"}
	st := f.Svc.Settings()
	st.Campaigns.ReturnPathDomain, st.Campaigns.DKIMSelectors, st.Campaigns.UnsubscribeMailbox = "bounce.news.aenix.io", []string{"s1"}, "unsubscribe@news.aenix.io"
	if err := f.Store.Apply("tim", "settings", store.Change{Settings: &st}); err != nil {
		t.Fatal(err)
	}
	seg := "dream100"
	w.co = salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme"), Domain: salestest.Str("acme.com"), Segment: &seg}))
	mk := func(name, email string) model.Person {
		return salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: &name, Email: &email, CompanyID: &w.co.ID}))
	}
	w.anna, w.bob, w.carl, w.dora = mk("Anna", "anna@gmail.com"), mk("Bob", "bob@acme.com"), mk("Carl", "carl@acme.com"), mk("Dora", "dora@contoso.com")
	consent := &model.Consent{Source: "form:newsletter", At: "2026-11-01T10:00:00Z", Marketing: true}
	var people []model.Person
	for _, p := range []*model.Person{&w.anna, &w.bob, &w.dora} {
		p.Consent = consent
		people = append(people, *p)
	}
	sup := []model.Suppression{{Email: "dora@contoso.com", Reason: model.SuppressComplaint, At: "2026-11-02T10:00:00Z", Source: "ses"}}
	if err := f.Store.Apply("tim", "consent", store.Change{People: people, CRM: store.CRMChange{Suppressions: &sup}}); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *campaignWorld) campaign(t *testing.T) model.Campaign {
	t.Helper()
	svc := w.f.Svc
	if _, err := svc.PutSender("tim", model.SenderIdentity{FromName: "Ænix", FromEmail: "tim@aenix.io", PostalAddress: "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}); err == nil {
		t.Fatal("a sender off the sending subdomain is refused")
	}
	snd := salestest.Must[model.SenderIdentity](t)(svc.PutSender("tim", model.SenderIdentity{FromName: "Ænix", FromEmail: "News@news.aenix.io",
		ReplyTo: "tim@aenix.io", PostalAddress: "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}))
	if snd.ID != "news" || snd.FromEmail != "news@news.aenix.io" {
		t.Fatalf("sender: %+v", snd)
	}
	blocks := []model.Block{{Type: model.BlockHeading, Level: 1, Text: "Cozystack 1.9"},
		{Type: model.BlockText, Text: strings.Repeat("Cozystack 1.9 brings GPU sharing between tenants and a faster dashboard for every team. ", 4)},
		{Type: model.BlockButton, Label: "Read the notes", URL: "https://cozystack.io/blog/"}}
	segs := []model.Segment{model.SegmentDream100}
	c := salestest.Must[model.Campaign](t)(svc.CreateCampaign("tim", service.CampaignInput{Name: salestest.Str("December"), Subject: salestest.Str("Cozystack 1.9 is out"),
		Preheader: salestest.Str("GPU sharing and a faster dashboard"), Blocks: &blocks, Audience: &model.Audience{Segments: segs}}))
	if c.SenderID != "news" || c.Status != model.CampaignDraft {
		t.Fatalf("campaign: %+v", c)
	}
	return c
}

func TestCampaignFromDraftToResults(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	c := w.campaign(t)

	aud := salestest.Must[service.AudiencePreview](t)(svc.PreviewAudience(c.ID, nil))
	if aud.Total != 2 || aud.SkippedBy[model.SkipNoConsent] != 1 || aud.SkippedBy[model.SkipSuppressed] != 1 || aud.Providers[model.ProviderGmail] != 1 ||
		len(aud.Days) != 1 || aud.Days[0] != 2 {
		t.Fatalf("audience: %+v", aud)
	}
	pv := salestest.Must[service.CampaignPreview](t)(svc.PreviewCampaign(c.ID))
	if !strings.Contains(pv.HTML, "https://aemarket.test/u?t=preview") || !strings.Contains(pv.Text, "Cozystack 1.9") || pv.From != "Ænix <news@news.aenix.io>" {
		t.Fatalf("preview: %+v", pv.From)
	}
	chk := salestest.Must[service.CampaignCheck](t)(svc.LintCampaign(ctx, c.ID))
	if chk.Blocking {
		t.Fatalf("checklist: %+v", chk.Issues)
	}

	tests := salestest.Must[[]service.TestSendResult](t)(svc.TestSendCampaign(ctx, "tim", c.ID, []string{"Tim@Aenix.io"}))
	if len(tests) != 1 || tests[0].Error != "" || len(w.relay.Mails()) != 1 || !strings.Contains(w.relay.Mails()[0].Data, "[Test]") {
		t.Fatalf("test send: %+v %d", tests, len(w.relay.Mails()))
	}
	if got := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID)); got.Status != model.CampaignTest {
		t.Fatalf("a test send marks the campaign: %s", got.Status)
	}

	sched := salestest.Must[model.Campaign](t)(svc.ScheduleCampaign(ctx, "tim", c.ID, ""))
	if sched.Status != model.CampaignScheduled {
		t.Fatalf("schedule: %+v", sched)
	}
	if _, err := svc.UpdateCampaign("tim", c.ID, service.CampaignInput{Subject: salestest.Str("Still editable")}); err != nil {
		t.Fatalf("a scheduled campaign is still edited: %v", err)
	}
	if err := svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
	mails := w.relay.Mails()
	if len(mails) != 3 {
		t.Fatalf("relay got %d", len(mails))
	}
	for _, m := range mails[1:] {
		if !strings.Contains(m.Data, "List-Unsubscribe-Post: List-Unsubscribe=One-Click") || !strings.Contains(m.Data, "https://aemarket.test/u?t=") ||
			!strings.Contains(m.Data, "mailto:unsubscribe@news.aenix.io") || !strings.Contains(m.Data, "X-Campaign-ID: "+c.ID) {
			t.Fatalf("bulk headers:\n%s", m.Data)
		}
	}
	got := salestest.Must[service.RecipientPage](t)(svc.CampaignRecipients(c.ID, "sent", 0, 0))
	if got.Total != 2 {
		t.Fatalf("recipients: %+v", got)
	}
	var bobMsg string
	for _, r := range got.Recipients {
		if r.Email == "bob@acme.com" {
			bobMsg = r.MessageID
			if r.Provider != model.ProviderGmail {
				t.Fatalf("Acme's MX is Google: %+v", r)
			}
		}
	}
	if err := svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
	if cur := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID)); cur.Status != model.CampaignSent || cur.SentAt == "" || cur.Stats.Sent != 2 {
		t.Fatalf("finished: %+v", cur.Campaign)
	}
	if w.dns.calls["mx:acme.com"] != 1 || w.dns.calls["mx:gmail.com"] != 0 {
		t.Fatalf("MX is looked up once per company domain, never for consumer mail: %v", w.dns.calls)
	}
	if _, err := svc.UpdateCampaign("tim", c.ID, service.CampaignInput{Subject: salestest.Str("too late")}); err == nil {
		t.Fatal("a sent campaign does not change")
	}
	if err := svc.DeleteCampaign("tim", c.ID); err == nil {
		t.Fatal("a sent campaign keeps its results")
	}

	// The relay reports Bob's hard bounce by our Message-ID; Anna
	// unsubscribes by the link, then complains.
	n, err := svc.CampaignEvents([]mailsend.Event{{Kind: mailsend.EventBounceHard, Email: "bob@acme.com", MessageID: bobMsg, SESMessageID: "ses-1", At: "2026-12-01T10:05:00Z", Detail: "550 user unknown"},
		{Kind: mailsend.EventDelivery, Email: "anna@gmail.com", At: "2026-12-01T10:05:00Z"}})
	if err != nil || n != 2 {
		t.Fatalf("events: %d %v", n, err)
	}
	tok, _ := mailsend.UnsubscribeToken(secret, "anna@gmail.com", c.ID)
	info := salestest.Must[service.UnsubscribeInfo](t)(svc.UnsubscribeLookup(tok))
	if info.Done || info.Campaign != "December" {
		t.Fatalf("lookup changes nothing: %+v", info)
	}
	if info = salestest.Must[service.UnsubscribeInfo](t)(svc.Unsubscribe(tok)); !info.Done {
		t.Fatalf("unsubscribe: %+v", info)
	}
	if _, err := svc.CampaignEvents([]mailsend.Event{{Kind: mailsend.EventComplaint, Email: "anna@gmail.com", At: "2026-12-01T11:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	cur := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID))
	if cur.Stats.BouncedHard != 1 || cur.Stats.Complained != 1 || cur.Stats.Unsubscribed != 0 {
		t.Fatalf("stats: %+v", cur.Stats)
	}
	sup := map[string]model.SuppressionReason{}
	for _, x := range svc.Suppressions() {
		sup[x.Email] = x.Reason
	}
	if sup["bob@acme.com"] != model.SuppressHardBounce || sup["anna@gmail.com"] != model.SuppressUnsubscribed || len(sup) != 3 {
		t.Fatalf("suppressions: %v", sup)
	}
	if _, err := svc.UnsubscribeLookup("forged.token"); err == nil {
		t.Fatal("a forged token is refused")
	}
	testTok, _ := mailsend.UnsubscribeToken(secret, "tim@aenix.io", "test:"+c.ID)
	if info := salestest.Must[service.UnsubscribeInfo](t)(svc.Unsubscribe(testTok)); !info.Test || len(svc.Suppressions()) != 3 {
		t.Fatal("a test message's link suppresses nobody")
	}

	// Campaign mail is on the person's timeline, not an outreach touch.
	tl := salestest.Must[[]service.TimelineEntry](t)(svc.Timeline(service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}, "", w.bob.ID, ""))
	if len(tl) != 1 || tl[0].Kind != "campaign" || tl[0].Campaign.Status != model.RecipientBouncedHard || tl[0].Campaign.Name != "December" {
		t.Fatalf("timeline: %+v", tl)
	}
	if co := salestest.Must[[]service.TimelineEntry](t)(svc.Timeline(service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}, w.co.ID, "", "")); len(co) != 2 {
		t.Fatalf("company timeline: %+v", co)
	}
	for _, tc := range w.f.Store.Data().Touches {
		t.Fatalf("no touch is logged for campaign mail: %+v", tc)
	}
}

func TestCampaignSendingHonoursDNSRampAndProviderCaps(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	st := svc.Settings()
	st.Campaigns.Ramp.Start = 1
	if err := w.f.Store.Apply("tim", "ramp", store.Change{Settings: &st}); err != nil {
		t.Fatal(err)
	}
	c := w.campaign(t)
	// Bob replied last week: the engaged go first.
	reply := model.Touch{ID: "t1", At: "2026-11-25", Kind: model.TouchReplied, PersonID: w.bob.ID, CompanyID: w.co.ID, By: "tim"}
	if err := w.f.Store.Apply("tim", "reply", store.Change{Touches: []model.Touch{reply}}); err != nil {
		t.Fatal(err)
	}

	// A failing DNS check blocks: the checklist says so and nothing goes.
	if rep := svc.Deliverability(ctx, false); rep.Blocking {
		t.Fatalf("good DNS: %+v", rep.Checks)
	}
	delete(w.dns.txt, "_dmarc.news.aenix.io")
	chk := salestest.Must[service.CampaignCheck](t)(svc.LintCampaign(ctx, c.ID))
	if chk.Blocking {
		t.Fatal("the DNS result is cached for ten minutes")
	}
	rep := svc.Deliverability(ctx, true)
	if !rep.Blocking || !rep.Relay || rep.Allowance != 1 {
		t.Fatalf("deliverability: %+v", rep)
	}
	if rep.Ramp.Start <= 0 || rep.Ramp.Growth <= 1 || rep.Ramp.MaxBounceRate <= 0 {
		t.Fatalf("the report carries the ramp settings: %+v", rep.Ramp)
	}
	if _, err := svc.ScheduleCampaign(ctx, "tim", c.ID, ""); err == nil || !strings.Contains(err.Error(), "DNS") {
		t.Fatalf("schedule while DNS fails: %v", err)
	}
	w.dns.txt["_dmarc.news.aenix.io"] = []string{"v=DMARC1; p=reject; rua=mailto:d@aenix.io"}
	svc.Deliverability(ctx, true)
	if _, err := svc.ScheduleCampaign(ctx, "tim", c.ID, salestest.Today.Add(time.Hour).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendCampaigns(ctx); err != nil || len(w.relay.Mails()) != 0 {
		t.Fatalf("a campaign waits for its time: %v %d", err, len(w.relay.Mails()))
	}
	later := salestest.Today.Add(2 * time.Hour)
	svc.Now = func() time.Time { return later }
	if err := svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
	if len(w.relay.Mails()) != 1 {
		t.Fatalf("the day's allowance of 1: %d", len(w.relay.Mails()))
	}
	if err := svc.SendCampaigns(ctx); err != nil || len(w.relay.Mails()) != 1 {
		t.Fatalf("the allowance is used up today: %v %d", err, len(w.relay.Mails()))
	}
	cur := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID))
	if cur.Status != model.CampaignSending || cur.Stats.Queued != 1 {
		t.Fatalf("the rest waits: %+v", cur.Stats)
	}
	if to := w.relay.Mails()[0].To; !strings.Contains(to, "bob@acme.com") {
		t.Fatalf("the engaged go first: the one message went to %s", to)
	}

	// Next day: Anna, still queued, was suppressed since the start; she is
	// skipped and the campaign ends.
	next := later.Add(24 * time.Hour)
	svc.Now = func() time.Time { return next }
	if rep := svc.Deliverability(ctx, false); rep.Allowance <= 1 || rep.SentToday != 0 || len(rep.History) != 1 {
		t.Fatalf("a clean day that used its allowance grows it: %+v", rep)
	}
	if _, err := svc.Suppress("tim", "anna@gmail.com", ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
	cur = salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID))
	if cur.Status != model.CampaignSent || cur.Stats.Failed != 1 || len(w.relay.Mails()) != 1 {
		t.Fatalf("a suppression since the start holds: %+v", cur.Stats)
	}
	if _, err := svc.CancelCampaign("tim", c.ID); err == nil {
		t.Fatal("a sent campaign is not cancelled")
	}
}

func TestCampaignProviderCapAndCancel(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	st := svc.Settings()
	st.Campaigns.ProviderPerHour = map[model.Provider]int{model.ProviderGmail: 1}
	if err := w.f.Store.Apply("tim", "caps", store.Change{Settings: &st}); err != nil {
		t.Fatal(err)
	}
	c := w.campaign(t)
	// Anna (gmail.com) and Bob (acme.com on Google) share the Gmail cap.
	if _, err := svc.ScheduleCampaign(ctx, "tim", c.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendCampaigns(ctx); err != nil || len(w.relay.Mails()) != 1 {
		t.Fatalf("one Gmail message this hour: %v %d", err, len(w.relay.Mails()))
	}
	if err := svc.SendCampaigns(ctx); err != nil || len(w.relay.Mails()) != 1 {
		t.Fatalf("still the same hour: %v %d", err, len(w.relay.Mails()))
	}
	got := salestest.Must[model.Campaign](t)(svc.CancelCampaign("tim", c.ID))
	if got.Status != model.CampaignCancelled {
		t.Fatalf("cancel: %+v", got)
	}
	svc.Now = func() time.Time { return salestest.Today.Add(2 * time.Hour) }
	if err := svc.SendCampaigns(ctx); err != nil || len(w.relay.Mails()) != 1 {
		t.Fatalf("a cancelled campaign sends nothing more: %v %d", err, len(w.relay.Mails()))
	}
	// A temporary refusal keeps the recipient queued; a permanent one fails it.
	c2 := w.campaign(t)
	w.relay.SetReject("anna@gmail.com", "452 4.2.2 mailbox full")
	w.relay.SetReject("bob@acme.com", "550 5.1.1 no such user")
	st.Campaigns.ProviderPerHour = map[model.Provider]int{}
	if err := w.f.Store.Apply("tim", "caps", store.Change{Settings: &st}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ScheduleCampaign(ctx, "tim", c2.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
	cur := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c2.ID))
	// 550 5.1.1 is an unknown user: a hard bounce, suppressed at once.
	if cur.Stats.Queued != 1 || cur.Stats.BouncedHard != 1 || cur.Stats.Failed != 0 || cur.Status != model.CampaignSending {
		t.Fatalf("refusals: %+v", cur.Stats)
	}
	if why, ok := model.Suppressed(w.f.Store.Data().CRM.Suppressions, "bob@acme.com"); !ok || why != model.SuppressHardBounce {
		t.Fatalf("an unknown user is suppressed as a hard bounce: %v %v", why, ok)
	}
}

func TestSendersSuppressionsAndDesign(t *testing.T) {
	w := newCampaignWorld(t)
	svc := w.f.Svc
	c := w.campaign(t)
	if err := svc.DeleteSender("tim", "news"); err == nil {
		t.Fatal("a sender in use stays")
	}
	if _, err := svc.Suppress("tim", "dora@contoso.com", ""); err == nil {
		t.Fatal("an address is suppressed once")
	}
	if _, err := svc.Suppress("tim", "not-an-address", ""); err == nil {
		t.Fatal("a bad address is refused")
	}
	if err := svc.Unsuppress("tim", "Dora@Contoso.com", service.UnsuppressInput{}); err == nil {
		t.Fatal("lifting a suppression needs a reason and a confirmation")
	}
	if err := svc.Unsuppress("tim", "Dora@Contoso.com", service.UnsuppressInput{Reason: "added by mistake", Confirm: true}); err != nil {
		t.Fatalf("unsuppress: %v", err)
	}
	if list := svc.Suppressions(); len(list) != 1 || list[0].Removed == nil || list[0].Removed.Reason != "added by mistake" || list[0].Removed.By != "tim" {
		t.Fatalf("the lifted entry stays as history: %+v", list)
	}
	if _, ok := model.Suppressed(w.f.Store.Data().CRM.Suppressions, "dora@contoso.com"); ok {
		t.Fatal("a lifted entry suppresses nothing")
	}
	ds := svc.CampaignDesign()
	if ds.Theme.Primary != "#0971EB" || len(ds.Blocks) != 8 || model.ValidateBlocks(ds.Example) != nil {
		t.Fatalf("design: %+v", ds.Theme)
	}
	bad := []model.Block{{Type: model.BlockImage, URL: "https://x.io/a.png"}}
	if _, err := svc.SetCampaignBlocks("tim", c.ID, bad, nil, nil); err == nil {
		t.Fatal("an image without alt text is refused")
	}
	pv, err := svc.SetCampaignBlocks("tim", c.ID, ds.Example, salestest.Str("Cozystack 1.9"), nil)
	if err != nil || !strings.Contains(pv.HTML, "GPU sharing") || pv.Subject != "Cozystack 1.9" {
		t.Fatalf("set blocks: %v", err)
	}
	if err := svc.DeleteCampaign("tim", c.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSender("tim", "news"); err != nil || len(svc.Senders()) != 0 {
		t.Fatalf("delete sender: %v", err)
	}
	if _, err := svc.CreateCampaign("tim", service.CampaignInput{Name: salestest.Str("x"), Audience: &model.Audience{Segments: []model.Segment{"nope"}}}); err == nil || !strings.Contains(err.Error(), "integrator") {
		t.Fatalf("an unknown segment is refused with the known ones named: %v", err)
	}
	// Without any sender the email can still be written and read.
	c2 := salestest.Must[model.Campaign](t)(svc.CreateCampaign("tim", service.CampaignInput{Name: salestest.Str("no sender")}))
	pv, err = svc.SetCampaignBlocks("tim", c2.ID, ds.Example, salestest.Str("Cozystack 1.9"), nil)
	if err != nil || !strings.Contains(pv.HTML, "GPU sharing") || pv.Text == "" {
		t.Fatalf("blocks without a sender render the preview: %v %q", err, pv.From)
	}
	if pv2, err := svc.PreviewCampaign(c2.ID); err != nil || !strings.Contains(pv2.From, "@news.") {
		t.Fatalf("preview without a sender: %v %+v", err, pv2.From)
	}
}

func TestSESNotifications(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	if _, err := svc.HandleSNS(ctx, []byte("{}")); !errors.Is(err, service.ErrSESOff) {
		t.Fatalf("off without topics: %v", err)
	}
	signer := snstest.New(t)
	const topic = "arn:aws:sns:eu-central-1:1:ses-news"
	svc.Campaigns.SNS = signer.Verifier(topic)
	confirmed := 0
	confirmURL := "https://sns.eu-central-1.amazonaws.com/?Action=ConfirmSubscription&Token=tok"
	svc.Campaigns.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != confirmURL {
			t.Errorf("confirmed at %s", r.URL)
		}
		confirmed++
		rec := httptest.NewRecorder()
		rec.WriteHeader(http.StatusOK)
		return rec.Result(), nil
	})}

	sub := signer.Sign(t, mailsend.SNSEnvelope{Type: mailsend.SNSSubscriptionConfirmation, MessageID: "s1", Token: "tok", TopicArn: topic,
		Message: "confirm", Timestamp: "2026-12-01T10:00:00.000Z", SubscribeURL: confirmURL})
	if what, err := svc.HandleSNS(ctx, sub); err != nil || confirmed != 1 || what != "subscription confirmed" {
		t.Fatalf("confirm: %q %v %d", what, err, confirmed)
	}

	c := w.campaign(t)
	if _, err := svc.ScheduleCampaign(ctx, "tim", c.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
	var bobMsg string
	for _, r := range salestest.Must[service.RecipientPage](t)(svc.CampaignRecipients(c.ID, "", 0, 0)).Recipients {
		if r.Email == "bob@acme.com" {
			bobMsg = r.MessageID
		}
	}
	complaint := `{"notificationType":"Complaint","complaint":{"complainedRecipients":[{"emailAddress":"bob@acme.com"}],"timestamp":"2026-12-01T10:30:00.000Z","complaintFeedbackType":"abuse"},
"mail":{"timestamp":"2026-12-01T10:00:00.000Z","messageId":"ses-7","source":"news@news.aenix.io","commonHeaders":{"messageId":"` + bobMsg + `"}}}`
	n := signer.Sign(t, mailsend.SNSEnvelope{Type: mailsend.SNSNotification, MessageID: "n1", TopicArn: topic, Message: complaint, Timestamp: "2026-12-01T10:30:01.000Z"})
	if what, err := svc.HandleSNS(ctx, n); err != nil || what != "1 events, 1 recipients changed" {
		t.Fatalf("complaint: %q %v", what, err)
	}
	if cur := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID)); cur.Stats.Complained != 1 {
		t.Fatalf("stats: %+v", cur.Stats)
	}
	if _, ok := model.Suppressed(w.f.Store.Data().CRM.Suppressions, "bob@acme.com"); !ok {
		t.Fatal("a complaint suppresses")
	}
	tampered := strings.Replace(string(n), "abuse", "other", 1)
	if _, err := svc.HandleSNS(ctx, []byte(tampered)); err == nil {
		t.Fatal("a forged notification is refused")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Readiness checks that only an administrator can fix say so in words; the
// settings to make go in the hint, never in the message.
func TestCampaignChecksKeepSettingsForAdministrators(t *testing.T) {
	w := newCampaignWorld(t)
	c := w.campaign(t)
	w.f.Svc.Campaigns = service.CampaignDeps{Resolver: w.dns}
	chk := salestest.Must[service.CampaignCheck](t)(w.f.Svc.LintCampaign(context.Background(), c.ID))
	hints := map[string]string{}
	for _, is := range chk.Issues {
		if strings.Contains(is.Message, "AEMARKET_") || strings.Contains(is.Message, "sales.yaml") {
			t.Errorf("%s names a setting: %s", is.Code, is.Message)
		}
		hints[is.Code] = is.Hint
	}
	for code, want := range map[string]string{"no_relay": "AEMARKET_SMTP_HOST", "no_unsubscribe_secret": "AEMARKET_SECRET_KEY", "no_unsubscribe_url": "AEMARKET_PUBLIC_URL"} {
		if !strings.Contains(hints[code], want) {
			t.Errorf("%s: hint %q, want %s", code, hints[code], want)
		}
	}
}

// A campaign in German ends with a German footer, and its unsubscribe link
// asks the page for German.
func TestCampaignLanguageReachesFooterAndLink(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	c := w.campaign(t)
	if _, err := svc.UpdateCampaign("tim", c.ID, service.CampaignInput{Language: salestest.Str("fr")}); err == nil {
		t.Fatal("a language without a footer is refused")
	}
	c = salestest.Must[model.Campaign](t)(svc.UpdateCampaign("tim", c.ID, service.CampaignInput{Language: salestest.Str("de")}))
	pv := salestest.Must[service.CampaignPreview](t)(svc.PreviewCampaign(c.ID))
	if !strings.Contains(pv.HTML, `lang="de"`) || !strings.Contains(pv.HTML, "Von diesen E-Mails abmelden.") || !strings.Contains(pv.Text, "Von diesen E-Mails abmelden: ") ||
		!strings.Contains(pv.HTML, "Sie erhalten diese E-Mail") {
		t.Fatalf("the German footer: %s", pv.Text)
	}
	res := salestest.Must[[]service.TestSendResult](t)(svc.TestSendCampaign(ctx, "tim", c.ID, []string{"tim@aenix.io"}))
	if len(res) != 1 || res[0].Error != "" {
		t.Fatalf("test send: %+v", res)
	}
	mails := w.relay.Mails()
	if data := mails[len(mails)-1].Data; !strings.Contains(data, "lang=de") && !strings.Contains(data, "lang=3Dde") {
		t.Fatal("the unsubscribe link carries the campaign's language")
	}
}
