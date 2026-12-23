package sales

import (
	"strings"
	"testing"
)

func TestValidatePostalAddress(t *testing.T) {
	for addr, ok := range map[string]bool{
		"Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic": true,
		"Example Inc.\n1 Main Street\nSpringfield, IL 62701\nUSA": true,
		"Beispiel GmbH\nHauptstraße 5\n10115 Berlin\nDeutschland": true,
		"x":                                false,
		"Prague":                           false,
		"Na Poříčí 1\n110 00 Prague":       false, // no country
		"Na Poříčí 1\n110 00 Prague\nMoon": false,
		"Street\nCity\nGermany":            false, // no number at all
		"Na Poříčí 1\n110 00 Prague\nCZ":   true,
	} {
		if err := ValidatePostalAddress(addr); (err == nil) != ok {
			t.Errorf("%q: %v (want ok=%v)", addr, err, ok)
		}
	}
	s := SenderIdentity{ID: "n", FromName: "N", FromEmail: "n@news.aenix.io", PostalAddress: "x"}
	if err := s.Validate("news.aenix.io"); err == nil {
		t.Fatal("any text is no postal address")
	}
}

func TestIsOptOutReply(t *testing.T) {
	yes := []string{"Please unsubscribe me", "Remove me from your list", "Do not contact me again", "Не пишите мне больше",
		"Отпишите меня, пожалуйста", "Bitte abmelden", "Merci de me désabonner", "Por favor, darme de baja", "Stop emailing me", "opt out"}
	for _, x := range yes {
		if !IsOptOutReply("Re: Cozystack", x) {
			t.Errorf("%q is an opt-out", x)
		}
		if ClassifyReply("anna@acme.com", "Re: Cozystack", x, "") != ReplyNegative {
			t.Errorf("%q is a negative reply", x)
		}
	}
	for _, x := range []string{"Sounds great, let's talk on Monday", "Can you send the pricing?", "Пишите в телеграм"} {
		if IsOptOutReply("Re: Cozystack", x) {
			t.Errorf("%q is no opt-out", x)
		}
	}
}

func TestHardRefusal(t *testing.T) {
	for detail, hard := range map[string]bool{
		"smtp 550: 5.1.1 user unknown":                                            true,
		"smtp 550: 5.1.10 recipient address rejected":                             true,
		"smtp 550: 5.2.1 mailbox disabled":                                        true,
		"smtp 550: 5.7.1 message rejected as spam":                                false,
		"smtp 554: 5.7.26 unauthenticated email":                                  false,
		"smtp 550: Requested action not taken: mailbox unavailable, user unknown": true,
		"smtp 552: message too large":                                             false,
	} {
		if HardRefusal(detail) != hard {
			t.Errorf("%q: want %v", detail, hard)
		}
	}
}

func sends(n int, status RecipientStatus, at string) []RecipientResult {
	out := make([]RecipientResult, n)
	for i := range out {
		out[i] = RecipientResult{Email: strings.Repeat("a", i+1) + "@x.io", Status: status, At: at}
	}
	return out
}

func TestHoldRates(t *testing.T) {
	h := HoldSettings{}
	c := Campaign{Recipients: append(sends(998, RecipientDelivered, "2026-12-17T10:00:00Z"), sends(2, RecipientComplained, "2026-12-17T10:00:01Z")...)}
	w := LatestSends([]Campaign{c}, "", 1000)
	if w.Sent != 1000 || w.Complained != 2 {
		t.Fatalf("%+v", w)
	}
	if lvl, why := CheckRates(w, h); lvl != LevelWarn || !strings.Contains(why, "complaints are at 0.2%") {
		t.Fatalf("0.2%% complaints warn: %v %q", lvl, why)
	}
	c.Recipients = append(c.Recipients, sends(2, RecipientComplained, "2026-12-17T10:00:02Z")...)
	if lvl, _ := CheckRates(LatestSends([]Campaign{c}, "", 1000), h); lvl != LevelHold {
		t.Fatal("0.4% complaints hold")
	}
	// The window counts only the latest sends, and none before a resume.
	if w := LatestSends([]Campaign{c}, "2026-12-17T10:00:01Z", 0); w.Sent != 2 || w.Complained != 2 {
		t.Fatalf("since the resume: %+v", w)
	}
	b := Campaign{Recipients: append(sends(97, RecipientDelivered, "2026-12-17T10:00:00Z"), sends(3, RecipientBouncedHard, "2026-12-17T10:00:00Z")...)}
	if lvl, why := CheckRates(LatestSends([]Campaign{b}, "", 0), h); lvl != LevelWarn || !strings.Contains(why, "hard bounces are at 3%") {
		t.Fatalf("3%% bounces warn: %v %q", lvl, why)
	}
	b.Recipients = append(b.Recipients, sends(3, RecipientBouncedHard, "2026-12-17T11:00:00Z")...)
	if lvl, _ := CheckRates(LatestSends([]Campaign{b}, "", 0), h); lvl != LevelHold {
		t.Fatal("6% bounces hold")
	}
	if lvl, _ := CheckRates(SendWindow{}, h); lvl != LevelOK {
		t.Fatal("nothing sent, nothing held")
	}
	n := HoldSettings{WarnComplaintRate: 0.5, HoldComplaintRate: 0.01}.Normalized()
	if n.WarnComplaintRate != 0.01 || n.WindowSends != 500 || n.HoldBounceRate != 0.05 {
		t.Fatalf("normalized: %+v", n)
	}
}

func TestSoftBouncesInARow(t *testing.T) {
	c := []Campaign{
		{Recipients: []RecipientResult{{Email: "a@x.io", Status: RecipientDelivered, At: "2026-12-01T10:00:00Z"}}},
		{Recipients: []RecipientResult{{Email: "a@x.io", Status: RecipientBouncedSoft, At: "2026-12-02T10:00:00Z"}}},
		{Recipients: []RecipientResult{{Email: "A@x.io", Status: RecipientBouncedSoft, At: "2026-12-03T10:00:00Z"}}},
		{Recipients: []RecipientResult{{Email: "a@x.io", Status: RecipientQueued}}},
	}
	if n := SoftBouncesInARow(c, "a@x.io"); n != 2 {
		t.Fatalf("two in a row after a delivery: %d", n)
	}
	if DefaultCampaignSettings().Normalized().SoftBounceLimit != 3 {
		t.Fatal("the default limit is 3")
	}
}

func TestSuppressionHistoryAndHashes(t *testing.T) {
	list, ok := AddSuppression(nil, Suppression{Email: "Anna@Acme.com", Reason: SuppressUnsubscribed, At: "1"})
	if !ok || list[0].Email != "anna@acme.com" {
		t.Fatal(list)
	}
	if _, again := AddSuppression(list, Suppression{Email: "anna@acme.com", Reason: SuppressComplaint}); again {
		t.Fatal("an active entry is kept once")
	}
	list[0].Removed = &SuppressionRemoval{By: "tim", At: "2", Reason: "asked to come back"}
	if _, sup := Suppressed(list, "anna@acme.com"); sup {
		t.Fatal("a lifted entry suppresses nothing")
	}
	list, ok = AddSuppression(list, Suppression{Email: "anna@acme.com", Reason: SuppressComplaint, At: "3"})
	if !ok || len(list) != 2 || list[0].Removed == nil {
		t.Fatal("a new entry joins the history")
	}
	h := HashEmail("eve@acme.com")
	list, _ = AddSuppression(list, Suppression{Hash: h, Reason: SuppressErased, Source: "erase:p1"})
	if why, sup := Suppressed(list, "Eve@Acme.com"); !sup || why != SuppressErased {
		t.Fatal("an erased address is matched by its hash")
	}
	ix := IndexSuppressions(list)
	if why, sup := ix.Suppressed("eve@acme.com"); !sup || why != SuppressErased {
		t.Fatal("the index matches hashes")
	}
	if why, sup := ix.Suppressed("anna@acme.com"); !sup || why != SuppressComplaint {
		t.Fatal("the index skips lifted entries")
	}
	if !SuppressUnsubscribed.Protected() || !SuppressComplaint.Protected() || SuppressManual.Protected() {
		t.Fatal("protected reasons")
	}
	if strings.Contains(h, "eve") || len(h) != 64 {
		t.Fatal("the hash names no address")
	}
}

func TestMailGround(t *testing.T) {
	mk := func(c *Consent, b Basis) Person {
		p := Person{ID: "p", Email: "p@x.io", Consent: c}
		if b != "" {
			p.LegalBasis = &LegalBasis{Basis: b, Source: "import:tim"}
		}
		return p
	}
	mkt := &Consent{Source: "form:news", Marketing: true}
	req := &Consent{Source: "form:contact"}
	no := false
	cases := []struct {
		name   string
		p      Person
		a      Audience
		ground string
		skip   SkipReason
	}{
		{"marketing consent", mk(mkt, ""), Audience{}, GroundConsent, ""},
		{"no basis at all", mk(nil, ""), Audience{}, "", SkipNoConsent},
		{"none is never mailed", mk(nil, BasisNone), Audience{LegitimateInterest: true, RequireConsent: &no}, "", SkipNoLegalBasis},
		{"consent overrides none", mk(mkt, BasisNone), Audience{}, GroundConsent, ""},
		{"imported consent", mk(nil, BasisConsent), Audience{}, GroundConsent, ""},
		{"legitimate interest needs the admin's option", mk(nil, BasisLegitimateInterest), Audience{}, "", SkipNoConsent},
		{"legitimate interest with the option", mk(nil, BasisLegitimateInterest), Audience{LegitimateInterest: true}, GroundLegitimateInterest, ""},
		{"contract with the option", mk(nil, BasisContract), Audience{LegitimateInterest: true}, GroundLegitimateInterest, ""},
		{"service notice to a request", mk(req, ""), Audience{RequireConsent: &no}, GroundService, ""},
		{"service notice to nobody else", mk(nil, ""), Audience{RequireConsent: &no}, "", SkipNoConsent},
	}
	for _, c := range cases {
		g, skip := MailGround(c.p, c.a)
		if g != c.ground || skip != c.skip {
			t.Errorf("%s: %q %q", c.name, g, skip)
		}
	}
}

func TestTemplateOptOutAndFooter(t *testing.T) {
	if TemplateOptOutMissing("Hi {{first_name}}", true) {
		t.Fatal("the footer covers it")
	}
	if !TemplateOptOutMissing("Hi {{first_name}}, let's talk.", false) {
		t.Fatal("no footer, no opt-out line")
	}
	for _, b := range []string{"Reply stop to opt out.", "Unsubscribe: {{unsubscribe_url}}", "Если не хотите получать письма, ответьте «отписаться»."} {
		if TemplateOptOutMissing(b, false) {
			t.Errorf("%q has an opt-out line", b)
		}
	}
	f := SequenceFooter("", "https://a.io/u?t=x", "Ænix", "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic")
	if !strings.Contains(f, "reply \"unsubscribe\" or open https://a.io/u?t=x") || !strings.Contains(f, "Na Poříčí 1, 110 00 Prague, Czech Republic") {
		t.Fatalf("footer: %q", f)
	}
	if f := SequenceFooter("", "", "Ænix", "A 1\nB\nCZ"); strings.Contains(f, "{{") || !strings.Contains(f, "reply \"unsubscribe\"") {
		t.Fatalf("without a link: %q", f)
	}
}

func TestConsentVersionAndDoubleOptIn(t *testing.T) {
	f := Form{ID: "f1", Slug: "news", Marketing: true, Fields: []FormField{{Key: "email", Type: FieldEmail, Label: "Email"},
		{Key: "agree", Type: FieldConsent, Label: "I agree to get the newsletter"}}}
	c := ConsentFromSubmission(f, map[string]any{"agree": true}, "2026-12-17T10:00:00Z", "https://a.io/news")
	v1 := FormConsentVersion(f)
	if c.FormID != "f1" || c.FormVersion != v1 || len(v1) != 16 {
		t.Fatalf("%+v", c)
	}
	f2 := f
	f2.Fields = append([]FormField(nil), f.Fields...)
	f2.Fields[1].Label = "I agree to get the newsletter and offers"
	if FormConsentVersion(f2) == v1 {
		t.Fatal("a new wording is a new version")
	}
	now, pending := SplitForDoubleOptIn(f, c)
	if now.Marketing || pending == nil || !pending.Marketing {
		t.Fatal("double opt-in is on by default")
	}
	off := false
	f.DoubleOptIn = &off
	if now, pending := SplitForDoubleOptIn(f, c); !now.Marketing || pending != nil {
		t.Fatal("double opt-in switched off")
	}
	p := Person{ID: "p", Consent: &Consent{Source: "form:news", At: c.At}, PendingConsent: pending}
	if p.MarketingConsent() {
		t.Fatal("a pending consent is not consent")
	}
	f.DoubleOptIn = nil
	_, pending = SplitForDoubleOptIn(f, c)
	p.PendingConsent = pending
	p, ok := ConfirmConsent(p, "2026-12-17T10:05:00Z")
	if !ok || !p.MarketingConsent() || p.PendingConsent != nil || p.Consent.ConfirmedAt == "" || p.Consent.Method != ConsentDoubleOptIn || p.Consent.Page != "https://a.io/news" {
		t.Fatalf("confirmed: %+v", p.Consent)
	}
}

func TestCampaignSettingsValidate(t *testing.T) {
	ok := CampaignSettings{PostalAddress: "A s.r.o.\nStreet 1\n110 00 Prague\nCzech Republic", PrivacyURL: "https://aenix.io/privacy",
		SeedAddresses: []string{"seed@gmail.com"}, DKIMSelectors: []string{"s1"}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []CampaignSettings{{PostalAddress: "x"}, {PrivacyURL: "http://aenix.io/privacy"}, {SeedAddresses: []string{"nope"}},
		{DKIMSelectors: []string{"a b"}}, {UnsubscribeBaseURL: "ftp://x"}} {
		if bad.Validate() == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	if !(CampaignSettings{}).SequenceFooterOn() {
		t.Fatal("the footer is on by default")
	}
}
