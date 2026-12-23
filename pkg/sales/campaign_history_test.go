package sales

import (
	"reflect"
	"testing"
	"time"
)

func TestSendHistoryAndCounts(t *testing.T) {
	cs := []Campaign{
		{ID: "a", Recipients: []RecipientResult{
			{Email: "a@gmail.com", Status: RecipientDelivered, At: "2026-12-01T09:00:00Z", Provider: ProviderGmail},
			{Email: "b@x.com", Status: RecipientBouncedHard, At: "2026-12-01T09:01:00Z"},
			{Email: "c@x.com", Status: RecipientQueued},
			{Email: "d@x.com", Status: RecipientFailed, At: "2026-12-01T09:02:00Z"},
		}},
		{ID: "b", Recipients: []RecipientResult{
			{Email: "e@outlook.com", Status: RecipientComplained, At: "2026-12-02T10:30:00Z", Provider: ProviderMicrosoft},
			{Email: "f@gmail.com", Status: RecipientSent, At: "2026-12-02T10:45:00Z"},
		}},
	}
	want := []DaySend{{Day: "2026-12-01", Sent: 2, Bounced: 1}, {Day: "2026-12-02", Sent: 2, Complained: 1}}
	if got := SendHistory(cs); !reflect.DeepEqual(got, want) {
		t.Fatalf("history: %+v", got)
	}
	if SentOn(cs, "2026-12-01") != 2 || SentOn(cs, "2026-12-03") != 0 {
		t.Fatal("sent on a day counts what left, not the queued or failed")
	}
	hour := SentSince(cs, time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
	// The provider recorded at sending, else the address's own.
	if !reflect.DeepEqual(hour, map[Provider]int{ProviderMicrosoft: 1, ProviderGmail: 1}) {
		t.Fatalf("this hour: %v", hour)
	}
}

func TestApplyRecipientEvent(t *testing.T) {
	cases := []struct {
		from, to RecipientStatus
		changes  bool
	}{
		{RecipientSent, RecipientDelivered, true},
		{RecipientSent, RecipientBouncedSoft, true},
		{RecipientBouncedSoft, RecipientDelivered, true},
		{RecipientDelivered, RecipientComplained, true},
		{RecipientDelivered, RecipientUnsubscribed, true},
		{RecipientComplained, RecipientDelivered, false},
		{RecipientBouncedHard, RecipientDelivered, false},
		{RecipientUnsubscribed, RecipientComplained, true},
		{RecipientDelivered, RecipientDelivered, false},
		{RecipientSent, "nonsense", false},
	}
	for _, c := range cases {
		got, ok := ApplyRecipientEvent(RecipientResult{Email: "a@x.com", Status: c.from, At: "t0"}, c.to, "t1", "why")
		if ok != c.changes {
			t.Errorf("%s → %s: changed %v", c.from, c.to, ok)
		}
		if ok && (got.Status != c.to || got.EventAt != "t1" || got.At != "t0" || got.Error != "why") {
			t.Errorf("%s → %s: %+v", c.from, c.to, got)
		}
	}
}

func TestSuppressedAndCampaignsOf(t *testing.T) {
	list := []Suppression{{Email: "gone@x.com", Reason: SuppressComplaint}}
	if r, ok := Suppressed(list, "Gone@X.com"); !ok || r != SuppressComplaint {
		t.Fatal("an address is suppressed whatever its case")
	}
	if _, ok := Suppressed(list, "here@x.com"); ok {
		t.Fatal("another address is not")
	}
	cs := []Campaign{
		{ID: "old", Name: "Nov", Subject: "News", Recipients: []RecipientResult{{PersonID: "p1", Email: "a@x.com", Status: RecipientDelivered, At: "2026-11-01T09:00:00Z"}}},
		{ID: "new", Name: "Dec", Subject: "More", Recipients: []RecipientResult{
			{PersonID: "p1", Email: "a@x.com", Status: RecipientSent, At: "2026-12-01T09:00:00Z"},
			{PersonID: "p2", Email: "b@x.com", Status: RecipientDelivered, At: "2026-12-01T09:00:00Z"},
			{PersonID: "p1", Email: "a2@x.com", Status: RecipientQueued}}},
	}
	got := CampaignsOf(cs, map[string]bool{"p1": true})
	if len(got) != 1 || len(got["p1"]) != 2 || got["p1"][0].CampaignID != "new" || got["p1"][1].Name != "Nov" {
		t.Fatalf("campaigns of p1: %+v", got)
	}
}

func TestConsentFromSubmission(t *testing.T) {
	newsletter := Form{Slug: "newsletter", Marketing: true, Fields: []FormField{
		{Key: "email", Type: FieldEmail}, {Key: "gdpr", Label: "I agree to get the newsletter", Type: FieldConsent}}}
	demo := Form{Slug: "demo", Fields: []FormField{
		{Key: "gdpr", Label: "Contact me about this request", Type: FieldConsent},
		{Key: MarketingConsentKey, Label: "Send me news", Type: FieldConsent}}}
	cases := []struct {
		name      string
		form      Form
		answers   map[string]any
		nilWant   bool
		marketing bool
		text      string
	}{
		{"marketing form, checked", newsletter, map[string]any{"gdpr": true}, false, true, "I agree to get the newsletter"},
		{"marketing form, unchecked", newsletter, map[string]any{"gdpr": false}, true, false, ""},
		{"request only", demo, map[string]any{"gdpr": true, MarketingConsentKey: false}, false, false, "Contact me about this request"},
		{"both", demo, map[string]any{"gdpr": true, MarketingConsentKey: "on"}, false, true, "Contact me about this request\nSend me news"},
		{"nothing", demo, map[string]any{}, true, false, ""},
	}
	for _, c := range cases {
		got := ConsentFromSubmission(c.form, c.answers, "2026-12-01T10:00:00Z", "https://a.io/x")
		if c.nilWant {
			if got != nil {
				t.Errorf("%s: %+v", c.name, got)
			}
			continue
		}
		if got == nil || got.Marketing != c.marketing || got.Text != c.text || got.Source != "form:"+c.form.Slug || got.Page != "https://a.io/x" {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	mk := &Consent{Source: "form:newsletter", Marketing: true}
	req := &Consent{Source: "form:demo"}
	if MergeConsent(mk, req) != mk || MergeConsent(nil, req).Source != "form:demo" || MergeConsent(req, mk).Marketing != true || MergeConsent(req, nil) != req {
		t.Fatal("request-only consent never replaces marketing consent; a new one replaces the rest")
	}
}
