package sales

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func consented(p Person) Person {
	p.Consent = &Consent{Source: "form:newsletter", Text: "Send me the newsletter", At: "2026-11-01T10:00:00Z", IP: "192.0.2.1", Marketing: true}
	return p
}

func withEmail(p Person, e string) Person { p.Email = e; return p }

func TestCampaignRoundTripsAndConsentOnPerson(t *testing.T) {
	no := false
	c := Campaign{Name: "December news", SenderID: "news", Subject: "What is new", Status: CampaignDraft,
		Blocks:   []Block{{Type: BlockHeading, Text: "Hi"}, {Type: BlockColumns, Columns: [][]Block{{{Type: BlockText, Text: "a"}}, {{Type: BlockDivider}}}}},
		Audience: Audience{Segments: []Segment{SegmentDream100}, RequireConsent: &no}}
	out, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var back Campaign
	if err := yaml.Unmarshal(out, &back); err != nil || !reflect.DeepEqual(back.Blocks, c.Blocks) || back.Audience.ConsentRequired() || len(back.Extra) != 0 {
		t.Fatalf("round trip: %+v %v\n%s", back, err, out)
	}
	if !(Audience{}).ConsentRequired() {
		t.Fatal("consent is required unless switched off")
	}
	var p Person
	if err := yaml.Unmarshal([]byte("name: Anna\nconsent: {source: form, at: '2026-12-01', marketing: true, ip: 192.0.2.1}\n"), &p); err != nil || !p.MarketingConsent() || len(p.Extra) != 0 {
		t.Fatalf("consent: %+v %v", p, err)
	}
	if (Person{}).MarketingConsent() || (Person{Consent: &Consent{Marketing: false}}).MarketingConsent() {
		t.Fatal("no consent, or consent to the request only, is not marketing consent")
	}
	if !CampaignSent.Valid() || CampaignStatus("x").Valid() || !CampaignScheduled.Editable() || CampaignSending.Editable() {
		t.Fatal("statuses")
	}
	if !RecipientBouncedHard.Valid() || RecipientStatus("x").Valid() || !BlockSpacer.Valid() || BlockType("x").Valid() {
		t.Fatal("recipient statuses and block types")
	}
}

func TestValidateBlocks(t *testing.T) {
	ok := []Block{
		{Type: BlockHeading, Text: "Hello", Level: 2},
		{Type: BlockText, Text: "Read **this** [post](https://aenix.io/blog) or write to [us](mailto:hi@aenix.io)."},
		{Type: BlockImage, URL: "https://aenix.io/a.png", Alt: "A chart", Width: 300, Link: "https://aenix.io"},
		{Type: BlockButton, Label: "Read", URL: "https://aenix.io"},
		{Type: BlockColumns, Columns: [][]Block{{{Type: BlockText, Text: "left"}}, {{Type: BlockQuote, Text: "right", Cite: "Anna"}}}},
		{Type: BlockDivider}, {Type: BlockSpacer, Height: 40},
		{Type: BlockButton, Label: "Leave", URL: UnsubscribePlaceholder},
	}
	if err := ValidateBlocks(ok); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		b    []Block
		want string
	}{
		{nil, "no blocks"},
		{[]Block{{Type: "video"}}, "unknown type"},
		{[]Block{{Type: BlockHeading}}, "heading is empty"},
		{[]Block{{Type: BlockHeading, Text: "x", Level: 4}}, "level 4"},
		{[]Block{{Type: BlockText, Text: "[x](javascript:alert(1))"}}, "not an absolute"},
		{[]Block{{Type: BlockImage, URL: "https://a.io/x.png"}}, "no alt"},
		{[]Block{{Type: BlockImage, URL: "/x.png", Alt: "x"}}, "image URL"},
		{[]Block{{Type: BlockImage, URL: "https://a.io/x.png", Alt: "x", Width: 900}}, "width 900"},
		{[]Block{{Type: BlockButton, Label: "Go", URL: "ftp://a.io"}}, "button URL"},
		{[]Block{{Type: BlockButton, URL: "https://a.io"}}, "no label"},
		{[]Block{{Type: BlockColumns, Columns: [][]Block{{{Type: BlockDivider}}}}}, "exactly two"},
		{[]Block{{Type: BlockColumns, Columns: [][]Block{{{Type: BlockDivider}}, {{Type: BlockColumns}}}}}, "nested"},
		{[]Block{{Type: BlockColumns, Columns: [][]Block{{{Type: BlockDivider}}, {}}}}, "column 2 is empty"},
		{[]Block{{Type: BlockSpacer, Height: 500}}, "height 500"},
		{[]Block{{Type: BlockDivider}, {Type: BlockColumns, Columns: [][]Block{{{Type: BlockDivider}}, {{Type: BlockHeading}}}}}, "block 1.1.0"},
	}
	for _, c := range cases {
		if err := ValidateBlocks(c.b); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.b, err, c.want)
		}
	}
}

func TestNormalizeEmailAndValidURL(t *testing.T) {
	for _, c := range []struct{ in, want string }{{"Anna@Example.COM", "anna@example.com"}, {" a.b+c@x.io ", "a.b+c@x.io"}} {
		in, want := c.in, c.want
		if got, ok := NormalizeEmail(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "anna", "anna@", "anna@localhost", "Anna <a@x.io>", "a@x..io", "a@-x.io", "a b@x.io", "a@x.io,b@x.io", "a@[1.2.3.4]", "a@x.io."} {
		if _, ok := NormalizeEmail(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	for u, want := range map[string]bool{"https://a.io/x?y=1": true, "http://a.io": true, "mailto:a@b.io": true, "{{unsubscribe_url}}": true,
		"https://": false, "javascript:x": false, "//a.io": false, "https://a.io/ x": false, "mailto:nope": false, "{{a b}}": false, "https://u:p@a.io": false} {
		if ValidURL(u) != want {
			t.Errorf("%q: want %v", u, want)
		}
	}
	if EmailDomain("a@News.Aenix.io") != "news.aenix.io" || EmailDomain("x") != "" {
		t.Fatal("domain")
	}
}

func TestSenderIdentityValidate(t *testing.T) {
	good := SenderIdentity{ID: "news", FromName: "Ænix", FromEmail: "news@news.aenix.io", ReplyTo: "hello@aenix.io", PostalAddress: "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}
	if err := good.Validate("news.aenix.io"); err != nil {
		t.Fatal(err)
	}
	sub := good
	sub.FromEmail = "a@eu.news.aenix.io"
	if err := sub.Validate("news.aenix.io"); err != nil {
		t.Fatal("below the sending domain is fine:", err)
	}
	cases := map[string]func(*SenderIdentity){
		"no name":                func(s *SenderIdentity) { s.FromName = "" },
		"line break":             func(s *SenderIdentity) { s.FromName = "A\r\nBcc: x" },
		"not valid":              func(s *SenderIdentity) { s.FromEmail = "x" },
		"not on the sending":     func(s *SenderIdentity) { s.FromEmail = "tim@aenix.io" },
		"reply-to":               func(s *SenderIdentity) { s.ReplyTo = "nope" },
		"no postal address":      func(s *SenderIdentity) { s.PostalAddress = " " },
		"not on the sending dom": func(s *SenderIdentity) { s.FromEmail = "a@evilnews.aenix.io" },
	}
	for want, mutate := range cases {
		s := good
		mutate(&s)
		if err := s.Validate("news.aenix.io"); err == nil || !strings.Contains(err.Error(), strings.TrimSuffix(want, " dom")) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if err := good.Validate(""); err == nil {
		t.Fatal("a sending domain is required")
	}
}

func TestSuppressionsAndStats(t *testing.T) {
	var list []Suppression
	list, ch := AddSuppression(list, Suppression{Email: "A@x.io", Reason: SuppressHardBounce, At: "2026-12-01", Source: "ses"})
	if !ch || list[0].Email != "a@x.io" {
		t.Fatalf("%+v", list)
	}
	if _, ch = AddSuppression(list, Suppression{Email: "a@X.io", Reason: SuppressComplaint}); ch {
		t.Fatal("an address is suppressed once")
	}
	if _, ch = AddSuppression(list, Suppression{Email: "bad"}); ch {
		t.Fatal("an invalid address is not added")
	}
	for st, want := range map[RecipientStatus]SuppressionReason{RecipientBouncedHard: SuppressHardBounce, RecipientComplained: SuppressComplaint, RecipientUnsubscribed: SuppressUnsubscribed} {
		if r, ok := SuppressionFor(st); !ok || r != want || !r.Valid() {
			t.Errorf("%s", st)
		}
	}
	if _, ok := SuppressionFor(RecipientBouncedSoft); ok {
		t.Fatal("a soft bounce does not suppress")
	}
	s := StatsOf([]RecipientResult{
		{Status: RecipientQueued}, {Status: RecipientSent}, {Status: RecipientDelivered, Clicked: true, Replied: true},
		{Status: RecipientBouncedHard}, {Status: RecipientBouncedSoft}, {Status: RecipientComplained},
		{Status: RecipientUnsubscribed, Clicked: true}, {Status: RecipientFailed},
	})
	want := CampaignStats{Recipients: 8, Queued: 1, Sent: 6, Delivered: 3, BouncedHard: 1, BouncedSoft: 1, Complained: 1, Unsubscribed: 1, Failed: 1, Clicked: 2, Replied: 1}
	if s != want {
		t.Fatalf("%+v", s)
	}
}

func TestBuildAudience(t *testing.T) {
	co := company("acme")
	conf := Company{ID: "conf", Name: "Conf", Segment: SegmentIndustry, Tags: []string{"KubeCon"}}
	sci := Company{ID: "uni", Name: "Uni", Segment: SegmentScience}
	excluded := consented(withEmail(person("ex", "acme"), "ex@acme.io"))
	excluded.Excluded = &Exclusion{Reason: ExcludedWrongPerson}
	alum := consented(withEmail(person("alum", "acme"), "alum@acme.io"))
	alum.Alumni = true
	ownSeg := consented(withEmail(person("own", "acme"), "own@acme.io"))
	ownSeg.Segment = SegmentCommunity
	tagged := consented(withEmail(person("tag", "uni"), "tag@uni.edu"))
	tagged.Tags = []string{"kubecon"}
	ds := Dataset{
		Companies: []Company{co, sci, conf},
		People: []Person{
			consented(withEmail(person("a", "acme"), "A@Acme.io")),
			requestOnly(withEmail(person("noconsent", "acme"), "nc@acme.io")),
			excluded, alum,
			consented(person("noemail", "acme")),
			consented(withEmail(person("bad", "acme"), "bad@")),
			consented(withEmail(person("supp", "acme"), "supp@acme.io")),
			consented(withEmail(person("dup", "acme"), "a@acme.io")),
			ownSeg,
			tagged,
			consented(withEmail(person("cotag", "conf"), "cotag@conf.io")),
			consented(withEmail(person("form", ""), "form@x.io")),
			consented(withEmail(person("named", "uni"), "named@uni.edu")),
			consented(withEmail(person("outside", "uni"), "out@uni.edu")),
		},
		CRM: CRMData{
			Submissions:  []Submission{{FormID: "f1", PersonID: "form"}, {FormID: "f2", PersonID: "outside"}},
			Suppressions: []Suppression{{Email: "SUPP@acme.io", Reason: SuppressComplaint}},
		},
	}
	c := Campaign{Audience: Audience{Segments: []Segment{SegmentDream100}, Tags: []string{"KUBECON "}, PersonIDs: []string{"named"}, FormIDs: []string{"f1"}}}
	res := BuildAudience(c, ds)
	var got []string
	for _, r := range res.Recipients {
		got = append(got, r.PersonID+"="+r.Email)
	}
	want := []string{"a=a@acme.io", "tag=tag@uni.edu", "cotag=cotag@conf.io", "form=form@x.io", "named=named@uni.edu"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("recipients %v", got)
	}
	skips := map[string]SkipReason{}
	for _, s := range res.Skipped {
		skips[s.PersonID] = s.Reason
	}
	wantSkips := map[string]SkipReason{"noconsent": SkipNoConsent, "ex": SkipExcluded, "alum": SkipAlumni, "noemail": SkipNoEmail,
		"bad": SkipInvalidEmail, "supp": SkipSuppressed, "dup": SkipDuplicate}
	if !reflect.DeepEqual(skips, wantSkips) {
		t.Fatalf("skips %v", skips)
	}
	if res.SkippedBy()[SkipSuppressed] != 1 || res.Skipped[5].Detail != string(SuppressComplaint) {
		t.Fatalf("%+v", res.Skipped)
	}
	no := false
	c.Audience.RequireConsent = &no
	res = BuildAudience(c, ds)
	if len(res.Recipients) != 6 || res.Recipients[1].PersonID != "noconsent" || res.Recipients[1].Basis != GroundService {
		t.Fatalf("without the consent rule: %+v", res.Recipients)
	}
	if r := BuildAudience(Campaign{}, ds); len(r.Recipients) != 0 || len(r.Skipped) != 0 {
		t.Fatal("an empty audience selects nobody")
	}
}

func TestDailyAllowance(t *testing.T) {
	r := RampSettings{}
	cases := []struct {
		name string
		h    []DaySend
		want int
	}{
		{"new domain", nil, 50},
		{"one clean day", []DaySend{{Day: "2026-12-01", Sent: 50}}, 75},
		{"three clean days, out of order", []DaySend{{Day: "2026-12-03", Sent: 113}, {Day: "2026-12-01", Sent: 50}, {Day: "2026-12-02", Sent: 75}}, 170},
		{"a small day proves nothing", []DaySend{{Day: "2026-12-01", Sent: 10}}, 50},
		{"a day off changes nothing", []DaySend{{Day: "2026-12-01", Sent: 50}, {Day: "2026-12-02"}}, 75},
		{"bounces at 2% halve", []DaySend{{Day: "2026-12-01", Sent: 50}, {Day: "2026-12-02", Sent: 75, Bounced: 2}}, 37},
		{"one complaint in 75 halves", []DaySend{{Day: "2026-12-01", Sent: 50}, {Day: "2026-12-02", Sent: 75, Complained: 1}}, 37},
		{"never under a tenth of the start", []DaySend{{Day: "1", Sent: 50, Bounced: 10}, {Day: "2", Sent: 25, Bounced: 10}, {Day: "3", Sent: 12, Bounced: 10}, {Day: "4", Sent: 6, Bounced: 6}, {Day: "5", Sent: 5, Bounced: 5}}, 5},
		{"recovers after a breach", []DaySend{{Day: "1", Sent: 50, Bounced: 5}, {Day: "2", Sent: 25}}, 38},
	}
	for _, c := range cases {
		if got := DailyAllowance(c.h, r); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	if got := DailyAllowance([]DaySend{{Day: "1", Sent: 100}, {Day: "2", Sent: 200}}, RampSettings{Start: 100, Growth: 2, Max: 300}); got != 300 {
		t.Fatalf("capped: %d", got)
	}
	if (DaySend{Sent: 1000, Bounced: 19, Complained: 0}).Breach(r) || !(DaySend{Sent: 1000, Complained: 1}).Breach(r) {
		t.Fatal("bounce under 2% is clean; 0.1% complaints is a breach")
	}
	if got := RampPlan(300, 50, r); !reflect.DeepEqual(got, []int{50, 75, 113, 62}) {
		t.Fatalf("plan %v", got)
	}
	if RampPlan(0, 50, r) != nil || !reflect.DeepEqual(RampPlan(10, 0, r), []int{10}) {
		t.Fatal("empty and default plans")
	}
	s := (CampaignSettings{}).Normalized()
	if s.SendingDomain != "news.aenix.io" || s.ReturnPathDomain != "news.aenix.io" || s.Ramp.Start != 50 || s.EngagedDays != 90 || s.ProviderPerHour[ProviderGmail] == 0 {
		t.Fatalf("%+v", s)
	}
}

func TestProviderOfAndSendOrder(t *testing.T) {
	cases := map[string]struct {
		mx   []string
		want Provider
	}{
		"a@gmail.com":       {nil, ProviderGmail},
		"a@googlemail.com":  {nil, ProviderGmail},
		"a@hotmail.de":      {nil, ProviderMicrosoft},
		"a@outlook.com":     {nil, ProviderMicrosoft},
		"a@yahoo.co.uk":     {nil, ProviderYahoo},
		"a@aol.com":         {nil, ProviderYahoo},
		"a@acme.io":         {[]string{"aspmx.l.google.com."}, ProviderGmail},
		"a@corp.de":         {[]string{"corp-de.mail.protection.outlook.com"}, ProviderMicrosoft},
		"a@small.biz":       {[]string{"mta5.am0.yahoodns.net"}, ProviderYahoo},
		"a@aenix.io":        {[]string{"mx.example.net"}, ProviderOther},
		"a@unknown.example": {nil, ProviderOther},
	}
	for e, c := range cases {
		if got := ProviderOf(e, c.mx); got != c.want {
			t.Errorf("%s: %s, want %s", e, got, c.want)
		}
	}
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	rec := []AudienceMember{
		{PersonID: "g1", Email: "g1@gmail.com"}, {PersonID: "g2", Email: "g2@gmail.com"}, {PersonID: "g3", Email: "g3@gmail.com"},
		{PersonID: "m1", Email: "m1@corp.de"}, {PersonID: "o1", Email: "o1@aenix.io"},
		{PersonID: "warm", Email: "warm@gmail.com"}, {PersonID: "hot", Email: "hot@corp.de"}, {PersonID: "old", Email: "old@aenix.io"},
	}
	touches := []Touch{
		{PersonID: "warm", Kind: TouchCommentPost, At: "2026-12-10"},
		{PersonID: "hot", Kind: TouchReplied, At: "2026-12-01T10:00:00Z"},
		{PersonID: "old", Kind: TouchReplied, At: "2026-01-01"},
	}
	mx := map[string][]string{"corp.de": {"corp-de.mail.protection.outlook.com"}}
	if Engagement("hot", touches, now, 90) != 2 || Engagement("warm", touches, now, 90) != 1 || Engagement("old", touches, now, 0) != 0 {
		t.Fatal("engagement")
	}
	var got []string
	for _, r := range SendOrder(rec, touches, mx, now, 90) {
		got = append(got, r.PersonID)
	}
	want := []string{"hot", "warm", "g1", "m1", "o1", "g2", "old", "g3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("order %v", got)
	}
	order := SendOrder(rec, touches, mx, now, 90)
	batch, rest := NextBatch(order, 10, map[Provider]int{ProviderGmail: 2}, map[Provider]int{ProviderGmail: 1}, mx)
	var b, r []string
	for _, x := range batch {
		b = append(b, x.PersonID)
	}
	for _, x := range rest {
		r = append(r, x.PersonID)
	}
	if !reflect.DeepEqual(b, []string{"hot", "warm", "m1", "o1", "old"}) || !reflect.DeepEqual(r, []string{"g1", "g2", "g3"}) {
		t.Fatalf("batch %v rest %v", b, r)
	}
	if batch, _ := NextBatch(order, 3, nil, nil, mx); len(batch) != 3 {
		t.Fatal("n caps the batch")
	}
	if pc := ProviderCounts(rec, mx); pc[ProviderGmail] != 4 || pc[ProviderMicrosoft] != 2 || pc[ProviderOther] != 2 {
		t.Fatalf("%v", pc)
	}
	if d := SortedDomains(rec); !reflect.DeepEqual(d, []string{"aenix.io", "corp.de", "gmail.com"}) {
		t.Fatalf("%v", d)
	}
}

func lintCodes(issues []LintIssue) map[string]LintSeverity {
	m := map[string]LintSeverity{}
	for _, i := range issues {
		m[i.Code] = i.Severity
	}
	return m
}

func TestLintCampaign(t *testing.T) {
	words := strings.Repeat("Cozystack builds clouds on Kubernetes for providers. ", 12)
	good := Campaign{Subject: "Cozystack 1.9: GPU sharing and faster backups", Preheader: "What changed this month",
		Blocks: []Block{{Type: BlockHeading, Text: "News"}, {Type: BlockText, Text: words + "[Read](https://cozystack.io/blog)"},
			{Type: BlockImage, URL: "https://cozystack.io/a.png", Alt: "Dashboard"}}}
	parts := RenderedParts{HTML: "<a href=\"" + UnsubscribePlaceholder + "\">x</a>", Text: "Unsubscribe: " + UnsubscribePlaceholder}
	if issues := LintCampaign(good, parts); len(issues) != 0 {
		t.Fatalf("clean campaign: %+v", issues)
	}
	links := []Block{{Type: BlockHeading, Text: "x"}}
	for i := 0; i < 16; i++ {
		links = append(links, Block{Type: BlockButton, Label: "go", URL: "https://a.io"})
	}
	cases := []struct {
		name  string
		c     Campaign
		parts RenderedParts
		want  map[string]LintSeverity
	}{
		{"spam words EN", Campaign{Subject: "Act now: FREE upgrade, guaranteed", Preheader: "p", Blocks: good.Blocks}, parts,
			map[string]LintSeverity{"subject_spam_words": LintWarning}},
		{"spam words RU and DE", Campaign{Subject: "Срочно! Kostenlos", Preheader: "p", Blocks: good.Blocks}, parts,
			map[string]LintSeverity{"subject_spam_words": LintWarning}},
		{"words inside other words do not count", Campaign{Subject: "Freedom of cashflow analysis", Preheader: "p", Blocks: good.Blocks}, parts,
			map[string]LintSeverity{}},
		{"caps and exclamations", Campaign{Subject: "BIG NEWS FROM US!!!", Preheader: "p", Blocks: good.Blocks}, parts,
			map[string]LintSeverity{"subject_caps": LintWarning, "subject_exclamations": LintWarning}},
		{"empty subject, no preheader", Campaign{Blocks: good.Blocks}, parts,
			map[string]LintSeverity{"subject_empty": LintError, "preheader_empty": LintInfo}},
		{"long subject", Campaign{Subject: strings.Repeat("word ", 20), Preheader: "p", Blocks: good.Blocks}, parts,
			map[string]LintSeverity{"subject_long": LintWarning}},
		{"image only", Campaign{Subject: "Hi", Preheader: "p", Blocks: []Block{{Type: BlockImage, URL: "https://a.io/x.png", Alt: "x"}}}, parts,
			map[string]LintSeverity{"image_only": LintError}},
		{"low text ratio", Campaign{Subject: "Hi", Preheader: "p", Blocks: []Block{{Type: BlockText, Text: "Short note."}, {Type: BlockImage, URL: "https://a.io/x.png", Alt: "x"}}}, parts,
			map[string]LintSeverity{"low_text_ratio": LintWarning}},
		{"too many links", Campaign{Subject: "Hi", Preheader: "p", Blocks: links}, parts,
			map[string]LintSeverity{"too_many_links": LintWarning}},
		{"shortener and http", Campaign{Subject: "Hi", Preheader: "p", Blocks: []Block{{Type: BlockText, Text: "See [x](https://bit.ly/abc) and http://a.io/x"}}}, parts,
			map[string]LintSeverity{"url_shortener": LintError, "http_links": LintWarning}},
		{"no plain text, no unsubscribe", good, RenderedParts{HTML: "<p>x</p>"},
			map[string]LintSeverity{"no_plain_text": LintError, "no_unsubscribe": LintError}},
		{"invalid blocks", Campaign{Subject: "Hi", Preheader: "p", Blocks: []Block{{Type: BlockText, Text: "x"}, {Type: "video"}}}, parts,
			map[string]LintSeverity{"blocks_invalid": LintError}},
	}
	for _, c := range cases {
		got := lintCodes(LintCampaign(c.c, c.parts))
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if !LintBlocking([]LintIssue{{Severity: LintWarning}, {Severity: LintError}}) || LintBlocking([]LintIssue{{Severity: LintWarning}}) {
		t.Fatal("blocking")
	}
	if l := MarkdownLinks("[a](https://a.io) and https://b.io/x."); !reflect.DeepEqual(l, []string{"https://a.io", "https://b.io/x"}) {
		t.Fatalf("%v", l)
	}
}

func requestOnly(p Person) Person {
	p.Consent = &Consent{Source: "form:contact", At: "2026-12-01T10:00:00Z"}
	return p
}
