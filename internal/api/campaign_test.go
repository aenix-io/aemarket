package api_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/mail/smtptest"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

type dnsFake map[string][]string

func (d dnsFake) LookupTXT(_ context.Context, name string) ([]string, error) {
	if r, ok := d[name]; ok {
		return r, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (d dnsFake) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if r, ok := d["mx:"+name]; ok {
		return []*net.MX{{Host: r[0] + ".", Pref: 10}}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func cleanDNS(t *testing.T) dnsFake {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return dnsFake{
		"bounce.news.aenix.io":        {"v=spf1 include:amazonses.com -all"},
		"amazonses.com":               {"v=spf1 ip4:199.255.192.0/22 -all"},
		"s1._domainkey.news.aenix.io": {"v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(der)},
		"_dmarc.news.aenix.io":        {"v=DMARC1; p=quarantine; rua=mailto:d@aenix.io"},
		"mx:news.aenix.io":            {"aspmx.l.google.com"},
		"mx:bounce.news.aenix.io":     {"feedback-smtp.eu-central-1.amazonses.com"},
		"mx:acme.com":                 {"aspmx.l.google.com"},
	}
}

func TestCampaignsOverHTTP(t *testing.T) {
	f := salestest.New(t)
	relay := smtptest.New(t)
	f.Svc.Campaigns = service.CampaignDeps{Mailer: relay.Sender(), Resolver: cleanDNS(t), UnsubscribeSecret: []byte(strings.Repeat("s", 40)), PublicURL: "https://aemarket.test"}
	st := f.Svc.Settings()
	st.Campaigns.ReturnPathDomain, st.Campaigns.DKIMSelectors = "bounce.news.aenix.io", []string{"s1"}
	if err := f.Store.Apply("tim", "settings", store.Change{Settings: &st}); err != nil {
		t.Fatal(err)
	}
	admin := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	writer := serve(t, f, service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true})
	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})

	_, co := call(t, writer, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100", "domain": "acme.com"})
	_, p := call(t, writer, "POST", "/api/people", map[string]any{"name": "Bob", "email": "bob@acme.com", "company_id": co["id"]})
	ps := f.Store.Data().People
	for i := range ps {
		if ps[i].ID == p["id"] {
			ps[i].Consent = &model.Consent{Source: "form:x", At: "2026-11-01T10:00:00Z", Marketing: true}
		}
	}
	if err := f.Store.Apply("tim", "consent", store.Change{People: ps}); err != nil {
		t.Fatal(err)
	}

	sender := map[string]any{"from_name": "Ænix", "from_email": "news@news.aenix.io", "postal_address": "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}
	if code, out := call(t, writer, "POST", "/api/crm/senders", sender); code != http.StatusForbidden {
		t.Fatalf("a writer adds no sender: %d %v", code, out)
	}
	if code, out := call(t, admin, "POST", "/api/crm/senders", sender); code != http.StatusOK || out["id"] != "news" {
		t.Fatalf("sender: %d %v", code, out)
	}
	code, c := call(t, writer, "POST", "/api/crm/campaigns", map[string]any{"name": "December", "subject": "Cozystack 1.9 is out", "audience": map[string]any{"segments": []string{"dream100"}}})
	if code != http.StatusCreated || c["sender_id"] != "news" {
		t.Fatalf("campaign: %d %v", code, c)
	}
	id := c["id"].(string)
	if code, out := call(t, reader, "PATCH", "/api/crm/campaigns/"+id, map[string]any{"name": "x"}); code != http.StatusForbidden {
		t.Fatalf("a reader edits no campaign: %d %v", code, out)
	}
	_, design := call(t, reader, "GET", "/api/crm/campaigns/design", nil)
	blocks := design["example"]
	if code, out := call(t, writer, "PUT", "/api/crm/campaigns/"+id+"/blocks", map[string]any{"blocks": blocks}); code != http.StatusOK || !strings.Contains(out["html"].(string), "GPU sharing") {
		t.Fatalf("blocks: %d %v", code, out["detail"])
	}
	if code, out := call(t, reader, "GET", "/api/crm/campaigns/"+id+"/audience", nil); code != http.StatusOK || out["total"] != 1.0 {
		t.Fatalf("audience: %d %v", code, out)
	}
	if code, out := call(t, reader, "GET", "/api/crm/campaigns/"+id+"/lint", nil); code != http.StatusOK || out["blocking"] != false {
		t.Fatalf("lint: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/campaigns/"+id+"/test", map[string]any{"to": []string{"tim@aenix.io"}}); code != http.StatusOK || len(relay.Mails()) != 1 {
		t.Fatalf("test: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/campaigns/"+id+"/schedule", map[string]any{}); code != http.StatusOK || out["status"] != "scheduled" {
		t.Fatalf("schedule: %d %v", code, out)
	}
	if err := f.Svc.SendCampaigns(context.Background()); err != nil {
		t.Fatal(err)
	}
	if code, out := call(t, reader, "GET", "/api/crm/campaigns/"+id+"/recipients?status=sent", nil); code != http.StatusOK || out["total"] != 1.0 {
		t.Fatalf("recipients: %d %v", code, out)
	}
	if code, out := call(t, writer, "DELETE", "/api/crm/campaigns/"+id, nil); code != http.StatusConflict {
		t.Fatalf("a sent campaign stays: %d %v", code, out)
	}
	if code, list := callList(t, reader, "/api/crm/campaigns"); code != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["recipients"] != nil {
		t.Fatalf("list: %d %v", code, list)
	}
	if code, out := call(t, admin, "POST", "/api/crm/suppressions", map[string]any{"email": "x@acme.com"}); code != http.StatusCreated || out["reason"] != "manual" {
		t.Fatalf("suppress: %d %v", code, out)
	}
	if code, _ := call(t, admin, "DELETE", "/api/crm/suppressions/x@acme.com", nil); code != http.StatusBadRequest {
		t.Fatalf("unsuppress without a reason: %d", code)
	}
	if code, _ := call(t, writer, "DELETE", "/api/crm/suppressions/x@acme.com", map[string]any{"reason": "typo", "confirm": true}); code != http.StatusForbidden {
		t.Fatalf("an editor lifts no suppression: %d", code)
	}
	if code, _ := call(t, admin, "DELETE", "/api/crm/suppressions/x@acme.com", map[string]any{"reason": "typo", "confirm": true}); code != http.StatusNoContent {
		t.Fatalf("unsuppress: %d", code)
	}
	if code, out := call(t, reader, "GET", "/api/crm/deliverability", nil); code != http.StatusOK || out["blocking"] != false || out["relay"] != true {
		t.Fatalf("deliverability: %d %v", code, out)
	}
	if code, out := call(t, writer, "GET", "/api/crm/mail/mailboxes", nil); code != http.StatusOK {
		t.Fatalf("mailboxes: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/mail/send", map[string]any{"mailbox_id": "nope", "to": []string{"bob@acme.com"}, "subject": "x", "body_text": "x"}); code != http.StatusNotFound {
		t.Fatalf("send from an unknown mailbox: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/mail/nope/cancel", nil); code != http.StatusNotFound {
		t.Fatalf("cancel unknown: %d %v", code, out)
	}
}
