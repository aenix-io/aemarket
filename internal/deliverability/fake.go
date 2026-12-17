package deliverability

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"net"
	"strings"
	"sync"
)

// PassingResolver is the local demo's DNS (--dev-fake-connectors): every
// sending domain has the records the checks want — SPF with the relay's
// include, a 2048-bit DKIM key at any selector, an enforcing DMARC policy
// and MX records — so campaigns can be sent end to end without a domain.
// It answers only made-up data and never queries real DNS.
type PassingResolver struct {
	// Include is the SPF include the settings name (amazonses.com).
	Include func() string
	// ReturnPath gives the return-path domain and the relay's bounce host
	// the settings name, so the return-path MX check passes too.
	ReturnPath func() (domain, mx string)

	once sync.Once
	key  string
}

func (r *PassingResolver) dkimKey() string {
	r.once.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return
		}
		der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
		if err == nil {
			r.key = base64.StdEncoding.EncodeToString(der)
		}
	})
	return r.key
}

// LookupTXT answers SPF, DKIM and DMARC records.
func (r *PassingResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	include := "amazonses.com"
	if r.Include != nil {
		if x := strings.TrimSpace(r.Include()); x != "" {
			include = strings.ToLower(x)
		}
	}
	switch {
	case strings.HasPrefix(name, "_dmarc."):
		return []string{"v=DMARC1; p=quarantine; rua=mailto:dmarc-reports@" + strings.TrimPrefix(name, "_dmarc.")}, nil
	case strings.Contains(name, "._domainkey."):
		return []string{"v=DKIM1; k=rsa; p=" + r.dkimKey()}, nil
	case name == include:
		return []string{"v=spf1 ip4:192.0.2.0/24 -all"}, nil
	}
	return []string{"v=spf1 include:" + include + " ~all"}, nil
}

// LookupMX answers a mail host under the domain itself.
func (r *PassingResolver) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	if r.ReturnPath != nil {
		if d, mx := r.ReturnPath(); mx != "" && strings.EqualFold(strings.TrimSuffix(d, "."), name) {
			return []*net.MX{{Host: strings.TrimSuffix(mx, ".") + ".", Pref: 10}}, nil
		}
	}
	return []*net.MX{{Host: "mx." + name + ".", Pref: 10}}, nil
}
