// Package deliverability checks by live DNS that a sending domain is set
// up for bulk mail: SPF with the relay, DKIM keys, a DMARC policy that
// enforces, aligned return path, MX records for replies and bounces, and a
// subdomain rather than the main domain. Each check explains what is wrong
// and gives the exact record to add (docs/design/crm.md, "Campaigns").
package deliverability

import (
	"context"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// Resolver is the DNS the checks use; *net.Resolver fits.
type Resolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
}

// Params describe the sending setup to check.
type Params struct {
	// SendingDomain is the From domain of campaigns (news.aenix.io).
	SendingDomain string
	// MainDomain is the domain of the people's own mail (aenix.io).
	MainDomain string
	// ReturnPathDomain is the envelope sender's domain (the relay's custom
	// MAIL FROM, bounce.news.aenix.io); empty is the sending domain.
	ReturnPathDomain string
	// DKIMSelectors are the selectors the relay signs with.
	DKIMSelectors []string
	// RelaySPFInclude is what the SPF record must include (amazonses.com).
	RelaySPFInclude string
	// ReturnPathMX is the relay's bounce host the return-path domain's MX
	// must point to (feedback-smtp.eu-central-1.amazonses.com); optional.
	ReturnPathMX string
	// InboundMX is the host that receives replies to the sending domain;
	// optional, used in the suggested record.
	InboundMX string
	// DMARCReportAddress receives aggregate reports; empty is
	// dmarc-reports@<main domain>.
	DMARCReportAddress string
}

// ParamsFrom takes the parameters from the campaign settings.
func ParamsFrom(s sales.CampaignSettings) Params {
	s = s.Normalized()
	return Params{SendingDomain: s.SendingDomain, MainDomain: s.MainDomain, ReturnPathDomain: s.ReturnPathDomain,
		DKIMSelectors: s.DKIMSelectors, RelaySPFInclude: s.RelaySPFInclude}
}

func (p Params) normalized() Params {
	clean := func(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")) }
	p.SendingDomain = clean(p.SendingDomain)
	p.MainDomain = clean(p.MainDomain)
	p.ReturnPathDomain = clean(p.ReturnPathDomain)
	if p.ReturnPathDomain == "" {
		p.ReturnPathDomain = p.SendingDomain
	}
	p.RelaySPFInclude = clean(p.RelaySPFInclude)
	p.ReturnPathMX = clean(p.ReturnPathMX)
	p.InboundMX = clean(p.InboundMX)
	if p.DMARCReportAddress == "" && p.MainDomain != "" {
		p.DMARCReportAddress = "dmarc-reports@" + p.MainDomain
	}
	return p
}

// Status is a check's outcome.
type Status string

// The statuses. A failed check blocks sending.
const (
	OK   Status = "ok"
	Warn Status = "warn"
	Fail Status = "fail"
)

// Record is a DNS record to add or change.
type Record struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Check is one finding.
type Check struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Status      Status  `json:"status"`
	Explanation string  `json:"explanation"`
	Record      *Record `json:"record,omitempty"`
	// Found is the record as DNS answers it now, when there is one, so the
	// setup screen can show the value next to the one it asks for.
	Found *Record `json:"found,omitempty"`
}

// Blocking reports a failed check: sending waits until it is fixed.
func Blocking(checks []Check) bool {
	for _, c := range checks {
		if c.Status == Fail {
			return true
		}
	}
	return false
}

// MaxSPFLookups is the DNS lookup limit of SPF (RFC 7208, 4.6.4).
const MaxSPFLookups = 10

func notFound(err error) bool {
	var de *net.DNSError
	return errors.As(err, &de) && de.IsNotFound
}

// txt looks up TXT records; a missing name is no records, not an error.
func txt(ctx context.Context, r Resolver, name string) ([]string, error) {
	recs, err := r.LookupTXT(ctx, name)
	if err != nil && !notFound(err) {
		return nil, err
	}
	return recs, nil
}

func mx(ctx context.Context, r Resolver, name string) ([]*net.MX, error) {
	recs, err := r.LookupMX(ctx, name)
	if err != nil && !notFound(err) {
		return nil, err
	}
	return recs, nil
}

// orgDomain is the registrable domain (aenix.io for news.aenix.io).
func orgDomain(d string) string {
	if o, err := publicsuffix.EffectiveTLDPlusOne(d); err == nil {
		return o
	}
	return d
}

// Run performs every check.
func Run(ctx context.Context, r Resolver, p Params) []Check {
	p = p.normalized()
	if p.SendingDomain == "" {
		return []Check{{ID: "sending_domain", Title: "Sending domain", Status: Fail,
			Explanation: "No sending domain is set. Campaigns go from a subdomain such as news." + orDefault(p.MainDomain, "example.com") + "."}}
	}
	checks := []Check{checkMainDomain(p)}
	checks = append(checks, checkSPF(ctx, r, p)...)
	checks = append(checks, checkDKIM(ctx, r, p)...)
	dmarc, tags := checkDMARC(ctx, r, p)
	checks = append(checks, dmarc...)
	checks = append(checks, checkAlignment(p, tags))
	checks = append(checks, checkMX(ctx, r, p)...)
	return checks
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func checkMainDomain(p Params) Check {
	c := Check{ID: "main_domain", Title: "Bulk mail off the main domain"}
	switch {
	case p.MainDomain == "":
		c.Status, c.Explanation = Warn, "The main domain is not set, so it cannot be checked that campaigns stay off it."
	case p.SendingDomain == p.MainDomain:
		c.Status = Fail
		c.Explanation = fmt.Sprintf("Campaigns would go from %s, the domain of the team's own mail. A complaint about a newsletter would hurt every personal mailbox; send from a subdomain such as news.%s.", p.MainDomain, p.MainDomain)
	case strings.HasSuffix(p.SendingDomain, "."+p.MainDomain):
		c.Status = OK
		c.Explanation = fmt.Sprintf("Campaigns go from %s, a subdomain with its own reputation, so the personal mail of %s is not at risk.", p.SendingDomain, p.MainDomain)
	default:
		c.Status = Warn
		c.Explanation = fmt.Sprintf("%s is not a subdomain of %s. That keeps the main domain safe, but readers do not see the brand in the address.", p.SendingDomain, p.MainDomain)
	}
	return c
}

func spfRecords(recs []string) []string {
	var out []string
	for _, r := range recs {
		f := strings.Fields(strings.ToLower(r))
		if len(f) > 0 && f[0] == "v=spf1" {
			out = append(out, r)
		}
	}
	return out
}

// spfWalk counts the DNS lookups of a record and its includes and
// redirects, and reports whether the relay's include is reached.
type spfWalk struct {
	ctx      context.Context
	r        Resolver
	relay    string
	lookups  int
	found    bool
	loop     bool
	errs     []string
	visiting map[string]bool
}

func (w *spfWalk) walk(record string, depth int) {
	for _, term := range strings.Fields(strings.ToLower(record))[1:] {
		mech := strings.TrimLeft(term, "+-~?")
		name, arg, _ := strings.Cut(mech, ":")
		if strings.HasPrefix(mech, "redirect=") {
			name, arg = "redirect", strings.TrimPrefix(mech, "redirect=")
		}
		if i := strings.IndexAny(name, "/"); i >= 0 {
			name = name[:i]
		}
		switch name {
		case "a", "mx", "ptr", "exists":
			w.lookups++
		case "include", "redirect":
			w.lookups++
			if arg == w.relay || strings.HasSuffix(arg, "."+w.relay) {
				w.found = true
			}
			if w.visiting[arg] || depth >= MaxSPFLookups {
				w.loop = true
				continue
			}
			if strings.Contains(arg, "%") {
				continue
			}
			recs, err := txt(w.ctx, w.r, arg)
			if err != nil {
				w.errs = append(w.errs, fmt.Sprintf("%s: %v", arg, err))
				continue
			}
			spf := spfRecords(recs)
			if len(spf) != 1 {
				w.errs = append(w.errs, fmt.Sprintf("%s has %d SPF records", arg, len(spf)))
				continue
			}
			w.visiting[arg] = true
			w.walk(spf[0], depth+1)
			delete(w.visiting, arg)
		}
	}
}

// allQualifier is the qualifier of the record's "all" term, or "" without one.
func allQualifier(record string) string {
	for _, term := range strings.Fields(strings.ToLower(record))[1:] {
		switch term {
		case "all", "+all":
			return "+"
		case "-all", "~all", "?all":
			return term[:1]
		}
	}
	return ""
}

func checkSPF(ctx context.Context, r Resolver, p Params) []Check {
	d := p.ReturnPathDomain
	relay := p.RelaySPFInclude
	suggest := "v=spf1 include:" + orDefault(relay, "<your relay>") + " ~all"
	title := "SPF of " + d
	recs, err := txt(ctx, r, d)
	if err != nil {
		return []Check{{ID: "spf", Title: title, Status: Fail, Explanation: fmt.Sprintf("The TXT records of %s could not be read: %v.", d, err)}}
	}
	spf := spfRecords(recs)
	switch len(spf) {
	case 0:
		return []Check{{ID: "spf", Title: title, Status: Fail,
			Explanation: fmt.Sprintf("%s has no SPF record, so receivers cannot tell that the relay may send for it. %s is the return-path domain, the one SPF is checked on.", d, d),
			Record:      &Record{Type: "TXT", Name: d, Value: suggest}}}
	case 1:
	default:
		return []Check{{ID: "spf", Title: title, Status: Fail,
			Explanation: fmt.Sprintf("%s has %d SPF records; SPF fails when there is more than one. Merge them into one record.", d, len(spf)),
			Record:      &Record{Type: "TXT", Name: d, Value: suggest}}}
	}
	rec := spf[0]
	found := &Record{Type: "TXT", Name: d, Value: rec}
	var out []Check
	switch allQualifier(rec) {
	case "+":
		out = append(out, Check{ID: "spf_all", Title: title + ": all", Status: Fail,
			Explanation: fmt.Sprintf("The SPF record of %s ends in +all, which lets anyone send as the domain; filters treat it as no SPF at all.", d),
			Record:      &Record{Type: "TXT", Name: d, Value: replaceAll(rec, "~all")}})
	case "?", "":
		out = append(out, Check{ID: "spf_all", Title: title + ": all", Status: Warn,
			Explanation: fmt.Sprintf("The SPF record of %s ends without ~all or -all, so mail from other servers is not marked as failing.", d),
			Record:      &Record{Type: "TXT", Name: d, Value: replaceAll(rec, "~all")}})
	default:
		out = append(out, Check{ID: "spf_all", Title: title + ": all", Status: OK,
			Explanation: fmt.Sprintf("The SPF record of %s marks mail from other servers as failing.", d)})
	}
	w := &spfWalk{ctx: ctx, r: r, relay: relay, visiting: map[string]bool{d: true}}
	w.walk(rec, 0)
	switch {
	case relay == "":
		out = append(out, Check{ID: "spf_relay", Title: title + ": relay", Status: Warn,
			Explanation: "The relay's SPF include is not set, so it cannot be checked that the relay may send for the domain."})
	case w.found:
		out = append(out, Check{ID: "spf_relay", Title: title + ": relay", Status: OK,
			Explanation: fmt.Sprintf("The SPF record of %s includes %s, so the relay may send for it.", d, relay)})
	default:
		out = append(out, Check{ID: "spf_relay", Title: title + ": relay", Status: Fail,
			Explanation: fmt.Sprintf("The SPF record of %s does not include %s, so mail sent by the relay fails SPF.", d, relay),
			Record:      &Record{Type: "TXT", Name: d, Value: addInclude(rec, relay)}})
	}
	lc := Check{ID: "spf_lookups", Title: title + ": DNS lookups"}
	switch {
	case w.lookups > MaxSPFLookups:
		lc.Status = Fail
		lc.Explanation = fmt.Sprintf("Checking the SPF record of %s takes %d DNS lookups; above %d receivers stop and SPF fails. Remove includes the domain does not send through.", d, w.lookups, MaxSPFLookups)
	case w.loop:
		lc.Status = Fail
		lc.Explanation = fmt.Sprintf("The SPF record of %s includes itself in a loop; receivers stop with an error and SPF fails.", d)
	case len(w.errs) > 0:
		lc.Status = Warn
		lc.Explanation = fmt.Sprintf("The SPF record of %s takes at least %d DNS lookups; some includes could not be followed: %s.", d, w.lookups, strings.Join(w.errs, "; "))
	default:
		lc.Status = OK
		lc.Explanation = fmt.Sprintf("Checking the SPF record of %s takes %d of the %d allowed DNS lookups.", d, w.lookups, MaxSPFLookups)
	}
	out = append(out, lc)
	for i := range out {
		out[i].Found = found
	}
	return out
}

func replaceAll(rec, with string) string {
	f := strings.Fields(rec)
	out := []string{}
	for _, t := range f {
		switch strings.ToLower(t) {
		case "all", "+all", "-all", "~all", "?all":
			continue
		}
		out = append(out, t)
	}
	return strings.Join(append(out, with), " ")
}

func addInclude(rec, relay string) string {
	f := strings.Fields(rec)
	out := []string{f[0], "include:" + relay}
	return strings.Join(append(out, f[1:]...), " ")
}

func parseTags(rec string) map[string]string {
	m := map[string]string{}
	for _, part := range strings.Split(rec, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		m[strings.ToLower(strings.TrimSpace(k))] = strings.Join(strings.Fields(v), "")
	}
	return m
}

// keyBits is the size of a DKIM public key.
func keyBits(kType, p string) (int, error) {
	der, err := base64.StdEncoding.DecodeString(p)
	if err != nil {
		return 0, fmt.Errorf("the key is not base64")
	}
	if kType == "ed25519" {
		if len(der) != ed25519.PublicKeySize {
			return 0, fmt.Errorf("an ed25519 key of %d bytes", len(der))
		}
		return 256, nil
	}
	if pub, err := x509.ParsePKIXPublicKey(der); err == nil {
		if k, ok := pub.(*rsa.PublicKey); ok {
			return k.N.BitLen(), nil
		}
		return 0, fmt.Errorf("the key is not RSA")
	}
	k, err := x509.ParsePKCS1PublicKey(der)
	if err != nil {
		return 0, fmt.Errorf("the key cannot be parsed")
	}
	return k.N.BitLen(), nil
}

func checkDKIM(ctx context.Context, r Resolver, p Params) []Check {
	if len(p.DKIMSelectors) == 0 {
		return []Check{{ID: "dkim", Title: "DKIM", Status: Fail,
			Explanation: "No DKIM selector is configured. The relay signs mail with a selector; enter the selectors it shows, so the keys can be checked."}}
	}
	var out []Check
	for _, sel := range p.DKIMSelectors {
		sel = strings.TrimSpace(sel)
		name := sel + "._domainkey." + p.SendingDomain
		c := Check{ID: "dkim:" + sel, Title: "DKIM selector " + sel}
		addRec := &Record{Type: "TXT (or the CNAME the relay gives)", Name: name, Value: "the value the relay shows for selector " + sel}
		recs, err := txt(ctx, r, name)
		if err != nil {
			c.Status, c.Explanation = Fail, fmt.Sprintf("The DKIM record %s could not be read: %v.", name, err)
			out = append(out, c)
			continue
		}
		var dkim string
		for _, rec := range recs {
			if t := parseTags(rec); t["v"] == "DKIM1" || t["p"] != "" || strings.Contains(rec, "p=") {
				dkim = rec
				break
			}
		}
		if dkim == "" {
			c.Status, c.Record = Fail, addRec
			c.Explanation = fmt.Sprintf("There is no DKIM key at %s, so the relay's signature cannot be verified and DMARC has nothing aligned to pass on.", name)
			out = append(out, c)
			continue
		}
		c.Found = &Record{Type: "TXT", Name: name, Value: dkim}
		tags := parseTags(dkim)
		k := strings.ToLower(orDefault(tags["k"], "rsa"))
		if tags["p"] == "" {
			c.Status, c.Record = Fail, addRec
			c.Explanation = fmt.Sprintf("The DKIM key at %s is empty, which means it was revoked.", name)
			out = append(out, c)
			continue
		}
		bits, err := keyBits(k, tags["p"])
		switch {
		case err != nil:
			c.Status, c.Record = Fail, addRec
			c.Explanation = fmt.Sprintf("The DKIM key at %s is broken: %v.", name, err)
		case k == "rsa" && bits < 1024:
			c.Status, c.Record = Fail, addRec
			c.Explanation = fmt.Sprintf("The DKIM key at %s has %d bits; receivers ignore RSA keys under 1024 bits. Have the relay issue a 2048-bit key.", name, bits)
		case k == "rsa" && bits < 2048:
			c.Status = Warn
			c.Explanation = fmt.Sprintf("The DKIM key at %s is a %d-bit RSA key. Receivers still accept it, but Gmail and Yahoo expect 2048 bits from bulk senders: have the relay issue a 2048-bit key at a new selector, then switch to it.", name, bits)
		default:
			c.Status = OK
			c.Explanation = fmt.Sprintf("The DKIM key at %s is a %d-bit %s key.", name, bits, strings.ToUpper(k))
		}
		out = append(out, c)
	}
	return out
}

func dmarcRecord(recs []string) string {
	for _, r := range recs {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(r)), "v=dmarc1") {
			return r
		}
	}
	return ""
}

func checkDMARC(ctx context.Context, r Resolver, p Params) ([]Check, map[string]string) {
	name := "_dmarc." + p.SendingDomain
	suggest := fmt.Sprintf("v=DMARC1; p=quarantine; rua=mailto:%s; adkim=r; aspf=r", orDefault(p.DMARCReportAddress, "dmarc-reports@"+orgDomain(p.SendingDomain)))
	c := Check{ID: "dmarc", Title: "DMARC of " + p.SendingDomain}
	recs, err := txt(ctx, r, name)
	if err != nil {
		c.Status, c.Explanation = Fail, fmt.Sprintf("The DMARC record %s could not be read: %v.", name, err)
		return []Check{c}, nil
	}
	rec, from, policyTag := dmarcRecord(recs), name, "p"
	if rec == "" {
		org := orgDomain(p.SendingDomain)
		if org != p.SendingDomain {
			orecs, err := txt(ctx, r, "_dmarc."+org)
			if err != nil {
				c.Status, c.Explanation = Fail, fmt.Sprintf("The DMARC record _dmarc.%s could not be read: %v.", org, err)
				return []Check{c}, nil
			}
			if rec = dmarcRecord(orecs); rec != "" {
				from, policyTag = "_dmarc."+org, "sp"
			}
		}
	}
	if rec == "" {
		c.Status, c.Record = Fail, &Record{Type: "TXT", Name: name, Value: suggest}
		c.Explanation = fmt.Sprintf("%s has no DMARC policy. Gmail and Yahoo require one from bulk senders, and without it anyone can send as the domain.", p.SendingDomain)
		return []Check{c}, nil
	}
	c.Found = &Record{Type: "TXT", Name: from, Value: rec}
	tags := parseTags(rec)
	policy := strings.ToLower(tags[policyTag])
	if policy == "" {
		policy = strings.ToLower(tags["p"])
	}
	switch policy {
	case "quarantine", "reject":
		c.Status = OK
		c.Explanation = fmt.Sprintf("%s applies the DMARC policy p=%s (from %s): mail that fails is not delivered to the inbox.", p.SendingDomain, policy, from)
	default:
		c.Status, c.Record = Fail, &Record{Type: "TXT", Name: name, Value: suggest}
		c.Explanation = fmt.Sprintf("The DMARC policy of %s is %q (from %s), which asks receivers to do nothing with forged mail. Set p=quarantine at least.", p.SendingDomain, orDefault(policy, "missing"), from)
	}
	if pct := tags["pct"]; c.Status == OK && pct != "" && pct != "100" {
		c.Status = Warn
		c.Explanation += fmt.Sprintf(" The policy covers only %s%% of the mail (pct=%s); set pct=100 or remove pct.", pct, pct)
	}
	rua := Check{ID: "dmarc_rua", Title: "DMARC reports", Found: c.Found}
	if tags["rua"] == "" {
		rua.Status = Warn
		rua.Explanation = fmt.Sprintf("The DMARC record at %s has no rua address, so nobody receives the reports that show who sends as the domain and whether our mail passes.", from)
		rua.Record = &Record{Type: "TXT", Name: from, Value: strings.TrimRight(strings.TrimSpace(rec), ";") + "; rua=mailto:" + orDefault(p.DMARCReportAddress, "dmarc-reports@"+orgDomain(p.SendingDomain))}
	} else {
		rua.Status = OK
		rua.Explanation = fmt.Sprintf("DMARC reports go to %s.", tags["rua"])
	}
	return []Check{c, rua}, tags
}

func checkAlignment(p Params, dmarc map[string]string) Check {
	c := Check{ID: "alignment", Title: "From and return-path alignment"}
	strict := strings.ToLower(dmarc["aspf"]) == "s"
	from, rp := p.SendingDomain, p.ReturnPathDomain
	aligned := from == rp || (!strict && orgDomain(from) == orgDomain(rp))
	if aligned {
		c.Status = OK
		mode := "relaxed"
		if strict {
			mode = "strict"
		}
		c.Explanation = fmt.Sprintf("The return path %s aligns with the From domain %s (%s alignment), so SPF counts for DMARC; DKIM signs as %s.", rp, from, mode, from)
		return c
	}
	c.Status = Fail
	if strict {
		c.Explanation = fmt.Sprintf("The DMARC record asks for strict SPF alignment (aspf=s), but the return path %s differs from the From domain %s. Set aspf=r or use %s as the return path.", rp, from, from)
	} else {
		c.Explanation = fmt.Sprintf("The return path %s is not under %s, so SPF does not count for DMARC. Set the relay's custom MAIL FROM domain to a subdomain such as bounce.%s.", rp, orgDomain(from), from)
	}
	return c
}

func mxHosts(recs []*net.MX) []string {
	var out []string
	for _, m := range recs {
		h := strings.ToLower(strings.TrimSuffix(m.Host, "."))
		if h != "" {
			out = append(out, h)
		}
	}
	sort.Strings(out)
	return out
}

// mxFound is a domain's MX records as one record, "10 a, 20 b"; nil
// without any.
func mxFound(name string, recs []*net.MX) *Record {
	var vs []string
	for _, m := range recs {
		if h := strings.ToLower(strings.TrimSuffix(m.Host, ".")); h != "" {
			vs = append(vs, fmt.Sprintf("%d %s", m.Pref, h))
		}
	}
	if len(vs) == 0 {
		return nil
	}
	sort.Strings(vs)
	return &Record{Type: "MX", Name: name, Value: strings.Join(vs, ", ")}
}

func checkMX(ctx context.Context, r Resolver, p Params) []Check {
	var out []Check
	sd := Check{ID: "mx_sending", Title: "MX of " + p.SendingDomain}
	recs, err := mx(ctx, r, p.SendingDomain)
	hosts := mxHosts(recs)
	sd.Found = mxFound(p.SendingDomain, recs)
	switch {
	case err != nil:
		sd.Status, sd.Explanation = Fail, fmt.Sprintf("The MX records of %s could not be read: %v.", p.SendingDomain, err)
	case len(hosts) == 0:
		sd.Status = Fail
		sd.Explanation = fmt.Sprintf("%s has no MX record, so replies and bounces sent to the From address are lost, and some receivers refuse mail from a domain that cannot receive.", p.SendingDomain)
		sd.Record = &Record{Type: "MX", Name: p.SendingDomain, Value: "10 " + orDefault(p.InboundMX, "<the host that receives mail for "+p.SendingDomain+">")}
	default:
		sd.Status = OK
		sd.Explanation = fmt.Sprintf("%s receives mail at %s.", p.SendingDomain, strings.Join(hosts, ", "))
	}
	out = append(out, sd)
	if p.ReturnPathDomain == p.SendingDomain {
		return out
	}
	rc := Check{ID: "mx_return_path", Title: "MX of " + p.ReturnPathDomain}
	recs, err = mx(ctx, r, p.ReturnPathDomain)
	hosts = mxHosts(recs)
	rc.Found = mxFound(p.ReturnPathDomain, recs)
	want := orDefault(p.ReturnPathMX, "<the relay's bounce host>")
	switch {
	case err != nil:
		rc.Status, rc.Explanation = Fail, fmt.Sprintf("The MX records of %s could not be read: %v.", p.ReturnPathDomain, err)
	case len(hosts) == 0:
		rc.Status = Fail
		rc.Explanation = fmt.Sprintf("The return-path domain %s has no MX record, so bounces cannot reach the relay and it falls back to its own domain, which breaks alignment.", p.ReturnPathDomain)
		rc.Record = &Record{Type: "MX", Name: p.ReturnPathDomain, Value: "10 " + want}
	case p.ReturnPathMX != "" && !contains(hosts, p.ReturnPathMX):
		rc.Status = Warn
		rc.Explanation = fmt.Sprintf("The return-path domain %s receives mail at %s, not at the relay's bounce host %s, so the relay does not see the bounces.", p.ReturnPathDomain, strings.Join(hosts, ", "), p.ReturnPathMX)
		rc.Record = &Record{Type: "MX", Name: p.ReturnPathDomain, Value: "10 " + p.ReturnPathMX}
	default:
		rc.Status = OK
		rc.Explanation = fmt.Sprintf("Bounces to %s go to %s.", p.ReturnPathDomain, strings.Join(hosts, ", "))
	}
	return append(out, rc)
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
