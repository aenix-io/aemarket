package deliverability

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"math/big"
	"net"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

type fakeDNS struct {
	txt  map[string][]string
	mx   map[string][]string
	fail map[string]bool
}

func (f fakeDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	if f.fail[name] {
		return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
	}
	if r, ok := f.txt[name]; ok {
		return r, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (f fakeDNS) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if f.fail["mx:"+name] {
		return nil, errors.New("servfail")
	}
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

func rsaKey(t *testing.T, bits int) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return base64.StdEncoding.EncodeToString(der)
}

func goodDNS(t *testing.T) fakeDNS {
	return fakeDNS{
		txt: map[string][]string{
			"bounce.news.aenix.io":               {"v=spf1 include:amazonses.com -all"},
			"amazonses.com":                      {"v=spf1 ip4:199.255.192.0/22 ip4:199.127.232.0/22 -all"},
			"s1._domainkey.news.aenix.io":        {"v=DKIM1; k=rsa; p=" + rsaKey(t, 2048)},
			"_dmarc.news.aenix.io":               {"v=DMARC1; p=quarantine; rua=mailto:dmarc-reports@aenix.io; adkim=r; aspf=r"},
			"news.aenix.io":                      {"google-site-verification=x"},
			"_dmarc.aenix.io":                    {"v=DMARC1; p=none"},
			"s2._domainkey.news.aenix.io":        {"v=DKIM1; k=ed25519; p=" + base64.StdEncoding.EncodeToString(make([]byte, ed25519.PublicKeySize))},
			"unrelated._domainkey.news.aenix.io": {"hello"},
		},
		mx: map[string][]string{
			"news.aenix.io":        {"aspmx.l.google.com"},
			"bounce.news.aenix.io": {"feedback-smtp.eu-central-1.amazonses.com"},
		},
		fail: map[string]bool{},
	}
}

func params() Params {
	return Params{SendingDomain: "News.Aenix.io.", MainDomain: "aenix.io", ReturnPathDomain: "bounce.news.aenix.io",
		DKIMSelectors: []string{"s1", "s2"}, RelaySPFInclude: "amazonses.com", ReturnPathMX: "feedback-smtp.eu-central-1.amazonses.com"}
}

func byID(checks []Check) map[string]Check {
	m := map[string]Check{}
	for _, c := range checks {
		m[c.ID] = c
	}
	return m
}

func TestAllGood(t *testing.T) {
	checks := Run(context.Background(), goodDNS(t), params())
	for _, c := range checks {
		if c.Status != OK {
			t.Errorf("%s: %s — %s", c.ID, c.Status, c.Explanation)
		}
		if c.Explanation == "" || c.Title == "" {
			t.Errorf("%s has no explanation", c.ID)
		}
	}
	ids := byID(checks)
	for _, id := range []string{"main_domain", "spf_all", "spf_relay", "spf_lookups", "dkim:s1", "dkim:s2", "dmarc", "dmarc_rua", "alignment", "mx_sending", "mx_return_path"} {
		if _, ok := ids[id]; !ok {
			t.Errorf("missing check %s", id)
		}
	}
	if Blocking(checks) {
		t.Fatal("nothing blocks")
	}
	if !strings.Contains(ids["spf_lookups"].Explanation, "1 of the 10") {
		t.Fatal(ids["spf_lookups"].Explanation)
	}
}

func TestFailures(t *testing.T) {
	type tc struct {
		name   string
		mutate func(*fakeDNS, *Params)
		id     string
		status Status
		record string // a substring of the suggested record value
	}
	weak := rsaKey(t, 1024)
	cases := []tc{
		{"main domain", func(_ *fakeDNS, p *Params) { p.SendingDomain = "aenix.io" }, "main_domain", Fail, ""},
		{"other domain", func(_ *fakeDNS, p *Params) { p.SendingDomain = "aenix-news.com" }, "main_domain", Warn, ""},
		{"no spf", func(d *fakeDNS, _ *Params) { delete(d.txt, "bounce.news.aenix.io") }, "spf", Fail, "v=spf1 include:amazonses.com ~all"},
		{"two spf", func(d *fakeDNS, _ *Params) {
			d.txt["bounce.news.aenix.io"] = []string{"v=spf1 -all", "v=spf1 include:amazonses.com -all"}
		}, "spf", Fail, ""},
		{"+all", func(d *fakeDNS, _ *Params) {
			d.txt["bounce.news.aenix.io"] = []string{"v=spf1 include:amazonses.com +all"}
		}, "spf_all", Fail, "v=spf1 include:amazonses.com ~all"},
		{"bare all", func(d *fakeDNS, _ *Params) {
			d.txt["bounce.news.aenix.io"] = []string{"v=spf1 include:amazonses.com all"}
		}, "spf_all", Fail, ""},
		{"?all", func(d *fakeDNS, _ *Params) {
			d.txt["bounce.news.aenix.io"] = []string{"v=spf1 include:amazonses.com ?all"}
		}, "spf_all", Warn, ""},
		{"relay missing", func(d *fakeDNS, _ *Params) {
			d.txt["bounce.news.aenix.io"] = []string{"v=spf1 include:_spf.google.com -all"}
		}, "spf_relay", Fail, "v=spf1 include:amazonses.com include:_spf.google.com -all"},
		{"relay through a nested include", func(d *fakeDNS, _ *Params) {
			d.txt["bounce.news.aenix.io"] = []string{"v=spf1 include:_spf.aenix.io -all"}
			d.txt["_spf.aenix.io"] = []string{"v=spf1 include:amazonses.com -all"}
		}, "spf_relay", OK, ""},
		{"redirect", func(d *fakeDNS, _ *Params) {
			d.txt["bounce.news.aenix.io"] = []string{"v=spf1 redirect=_spf.aenix.io"}
			d.txt["_spf.aenix.io"] = []string{"v=spf1 include:amazonses.com -all"}
		}, "spf_relay", OK, ""},
		{"too many lookups", func(d *fakeDNS, _ *Params) {
			d.txt["bounce.news.aenix.io"] = []string{"v=spf1 include:amazonses.com include:big.example a mx ptr -all"}
			d.txt["big.example"] = []string{"v=spf1 a mx a:x.example mx:y.example exists:z.example include:more.example -all"}
			d.txt["more.example"] = []string{"v=spf1 a mx a:q.example -all"}
		}, "spf_lookups", Fail, ""},
		{"include loop", func(d *fakeDNS, _ *Params) {
			d.txt["bounce.news.aenix.io"] = []string{"v=spf1 include:amazonses.com include:loop.example -all"}
			d.txt["loop.example"] = []string{"v=spf1 include:loop.example -all"}
		}, "spf_lookups", Fail, ""},
		{"include unreadable", func(d *fakeDNS, _ *Params) {
			d.txt["bounce.news.aenix.io"] = []string{"v=spf1 include:amazonses.com include:down.example -all"}
			d.fail["down.example"] = true
		}, "spf_lookups", Warn, ""},
		{"spf timeout", func(d *fakeDNS, _ *Params) { d.fail["bounce.news.aenix.io"] = true }, "spf", Fail, ""},
		{"no selectors", func(_ *fakeDNS, p *Params) { p.DKIMSelectors = nil }, "dkim", Fail, ""},
		{"dkim missing", func(d *fakeDNS, _ *Params) { delete(d.txt, "s1._domainkey.news.aenix.io") }, "dkim:s1", Fail, "selector s1"},
		{"dkim not a key", func(_ *fakeDNS, p *Params) { p.DKIMSelectors = []string{"unrelated"} }, "dkim:unrelated", Fail, ""},
		{"dkim revoked", func(d *fakeDNS, _ *Params) { d.txt["s1._domainkey.news.aenix.io"] = []string{"v=DKIM1; p="} }, "dkim:s1", Fail, ""},
		{"dkim 512", func(d *fakeDNS, _ *Params) {
			n := new(big.Int).Lsh(big.NewInt(1), 511)
			n.Add(n, big.NewInt(12345))
			der, err := x509.MarshalPKIXPublicKey(&rsa.PublicKey{N: n, E: 65537})
			if err != nil {
				t.Fatal(err)
			}
			d.txt["s1._domainkey.news.aenix.io"] = []string{"v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(der)}
		}, "dkim:s1", Fail, ""},
		{"dkim 1024 is a warning", func(d *fakeDNS, _ *Params) {
			d.txt["s1._domainkey.news.aenix.io"] = []string{"v=DKIM1; k=rsa; p=" + weak}
		}, "dkim:s1", Warn, ""},
		{"dkim garbage", func(d *fakeDNS, _ *Params) { d.txt["s1._domainkey.news.aenix.io"] = []string{"v=DKIM1; p=!!!"} }, "dkim:s1", Fail, ""},
		{"no dmarc anywhere", func(d *fakeDNS, _ *Params) {
			delete(d.txt, "_dmarc.news.aenix.io")
			delete(d.txt, "_dmarc.aenix.io")
		}, "dmarc", Fail, "v=DMARC1; p=quarantine; rua=mailto:dmarc-reports@aenix.io"},
		{"dmarc none", func(d *fakeDNS, _ *Params) {
			d.txt["_dmarc.news.aenix.io"] = []string{"v=DMARC1; p=none; rua=mailto:x@aenix.io"}
		}, "dmarc", Fail, "p=quarantine"},
		{"org dmarc none", func(d *fakeDNS, _ *Params) { delete(d.txt, "_dmarc.news.aenix.io") }, "dmarc", Fail, ""},
		{"org dmarc with sp=reject", func(d *fakeDNS, _ *Params) {
			delete(d.txt, "_dmarc.news.aenix.io")
			d.txt["_dmarc.aenix.io"] = []string{"v=DMARC1; p=none; sp=reject; rua=mailto:x@aenix.io"}
		}, "dmarc", OK, ""},
		{"dmarc pct", func(d *fakeDNS, _ *Params) {
			d.txt["_dmarc.news.aenix.io"] = []string{"v=DMARC1; p=reject; pct=20; rua=mailto:x@aenix.io"}
		}, "dmarc", Warn, ""},
		{"no rua", func(d *fakeDNS, _ *Params) { d.txt["_dmarc.news.aenix.io"] = []string{"v=DMARC1; p=reject"} }, "dmarc_rua", Warn, "v=DMARC1; p=reject; rua=mailto:dmarc-reports@aenix.io"},
		{"return path elsewhere", func(d *fakeDNS, p *Params) {
			p.ReturnPathDomain = "amazonses.com"
		}, "alignment", Fail, ""},
		{"strict alignment", func(d *fakeDNS, _ *Params) {
			d.txt["_dmarc.news.aenix.io"] = []string{"v=DMARC1; p=reject; rua=mailto:x@aenix.io; aspf=s"}
		}, "alignment", Fail, ""},
		{"no mx on the sending domain", func(d *fakeDNS, p *Params) {
			delete(d.mx, "news.aenix.io")
			p.InboundMX = "aspmx.l.google.com"
		}, "mx_sending", Fail, "10 aspmx.l.google.com"},
		{"mx lookup fails", func(d *fakeDNS, _ *Params) { d.fail["mx:news.aenix.io"] = true }, "mx_sending", Fail, ""},
		{"no mx on the return path", func(d *fakeDNS, _ *Params) { delete(d.mx, "bounce.news.aenix.io") }, "mx_return_path", Fail, "10 feedback-smtp.eu-central-1.amazonses.com"},
		{"return path mx elsewhere", func(d *fakeDNS, _ *Params) { d.mx["bounce.news.aenix.io"] = []string{"mx.example.net"} }, "mx_return_path", Warn, ""},
	}
	for _, c := range cases {
		d := goodDNS(t)
		p := params()
		c.mutate(&d, &p)
		got, ok := byID(Run(context.Background(), d, p))[c.id]
		if !ok {
			t.Errorf("%s: no check %s", c.name, c.id)
			continue
		}
		if got.Status != c.status {
			t.Errorf("%s: %s %s — %s", c.name, c.id, got.Status, got.Explanation)
		}
		if c.name == "dkim 512" && !strings.Contains(got.Explanation, "512 bits") {
			t.Errorf("a short key is named by its size: %s", got.Explanation)
		}
		if c.record != "" && (got.Record == nil || !strings.Contains(got.Record.Value, c.record)) {
			t.Errorf("%s: record %+v, want %q", c.name, got.Record, c.record)
		}
		if got.Status == Fail && !Blocking([]Check{got}) {
			t.Errorf("%s: a failure blocks", c.name)
		}
	}
}

func TestDefaultsAndParams(t *testing.T) {
	if c := Run(context.Background(), goodDNS(t), Params{}); len(c) != 1 || c[0].Status != Fail {
		t.Fatalf("%+v", c)
	}
	p := ParamsFrom(sales.CampaignSettings{DKIMSelectors: []string{"s1"}})
	if p.SendingDomain != "news.aenix.io" || p.ReturnPathDomain != "news.aenix.io" || p.RelaySPFInclude != "amazonses.com" {
		t.Fatalf("%+v", p)
	}
	d := goodDNS(t)
	d.txt["news.aenix.io"] = []string{"v=spf1 include:amazonses.com -all"}
	checks := byID(Run(context.Background(), d, p))
	if checks["alignment"].Status != OK || checks["spf_relay"].Status != OK {
		t.Fatalf("the sending domain as its own return path: %+v", checks)
	}
	if _, ok := checks["mx_return_path"]; ok {
		t.Fatal("no separate return-path MX check")
	}
	if orgDomain("news.example.co.uk") != "example.co.uk" {
		t.Fatal("public suffix")
	}
}

func TestFoundRecords(t *testing.T) {
	ids := byID(Run(context.Background(), goodDNS(t), params()))
	for id, want := range map[string]Record{
		"spf_relay":      {Type: "TXT", Name: "bounce.news.aenix.io", Value: "v=spf1 include:amazonses.com -all"},
		"dmarc":          {Type: "TXT", Name: "_dmarc.news.aenix.io", Value: "v=DMARC1; p=quarantine; rua=mailto:dmarc-reports@aenix.io; adkim=r; aspf=r"},
		"mx_sending":     {Type: "MX", Name: "news.aenix.io", Value: "10 aspmx.l.google.com"},
		"mx_return_path": {Type: "MX", Name: "bounce.news.aenix.io", Value: "10 feedback-smtp.eu-central-1.amazonses.com"},
	} {
		got := ids[id].Found
		if got == nil || *got != want {
			t.Errorf("%s found %+v, want %+v", id, got, want)
		}
	}
	if f := ids["dkim:s1"].Found; f == nil || !strings.HasPrefix(f.Value, "v=DKIM1; k=rsa; p=") {
		t.Errorf("dkim found %+v", f)
	}
	// Nothing in DNS: nothing found, and the record to add is given.
	none := fakeDNS{txt: map[string][]string{}, mx: map[string][]string{}, fail: map[string]bool{}}
	empty := byID(Run(context.Background(), none, params()))
	for _, id := range []string{"spf", "dkim:s1", "dmarc", "mx_sending"} {
		if empty[id].Found != nil || empty[id].Record == nil {
			t.Errorf("%s: found %+v, record %+v", id, empty[id].Found, empty[id].Record)
		}
	}
	// The policy of the organisation's domain is what was found.
	weak := goodDNS(t)
	delete(weak.txt, "_dmarc.news.aenix.io")
	if f := byID(Run(context.Background(), weak, params()))["dmarc"].Found; f == nil || f.Name != "_dmarc.aenix.io" || f.Value != "v=DMARC1; p=none" {
		t.Errorf("inherited dmarc found %+v", f)
	}
}

func TestPassingResolver(t *testing.T) {
	p := params()
	r := &PassingResolver{ReturnPath: func() (string, string) { return p.ReturnPathDomain, p.ReturnPathMX }}
	for _, c := range Run(context.Background(), r, p) {
		if c.Status != OK {
			t.Errorf("the demo DNS passes every check: %s %s — %s", c.ID, c.Status, c.Explanation)
		}
	}
}
