// Package fake holds stand-ins for every outside service, for a local demo
// (--dev-fake-connectors, refused off loopback) and for tests: nothing here
// talks to the network. The mail hub keeps what was sent and lets a demo
// drop a reply into a mailbox.
package fake

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Enricher answers from the domain alone: three people at every company.
type Enricher struct{ Source string }

// Name is the provenance it stamps.
func (e Enricher) Name() string {
	if e.Source == "" {
		return "apollo"
	}
	return e.Source
}

// Cost is Apollo's: the search free, the rest a credit each.
func (e Enricher) Cost(op string, n int) int {
	if op == connectors.OpSearch {
		return 0
	}
	return n
}

var demoPeople = []struct{ first, last, title, seniority string }{
	{"Maria", "Keller", "VP Infrastructure", "vp"},
	{"Jonas", "Weber", "Head of Platform Engineering", "head"},
	{"Lea", "Fischer", "Senior SRE", "senior"},
}

func company(domain string) string {
	name := strings.SplitN(domain, ".", 2)[0]
	if name == "" {
		return "Example"
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// SearchPeople returns the three demo people at the domain.
func (e Enricher) SearchPeople(_ context.Context, q connectors.Search) ([]connectors.Candidate, error) {
	var out []connectors.Candidate
	for i, p := range demoPeople {
		if q.Limit > 0 && i >= q.Limit {
			break
		}
		out = append(out, connectors.Candidate{ExternalID: fmt.Sprintf("fake-%s-%d", q.Domain, i), Name: p.first + " " + p.last[:1] + "***",
			Title: p.title, Seniority: p.seniority, HasEmail: true, Company: company(q.Domain), Domain: q.Domain, Source: e.Name()})
	}
	return out, nil
}

// EnrichPeople fills an address and a profile from the name.
func (e Enricher) EnrichPeople(_ context.Context, qs []connectors.PersonQuery) ([]connectors.Candidate, error) {
	var out []connectors.Candidate
	for _, q := range qs {
		name, domain := q.Name, q.Domain
		if q.ExternalID != "" && strings.HasPrefix(q.ExternalID, "fake-") {
			parts := strings.Split(q.ExternalID, "-")
			i, _ := strconv.Atoi(parts[len(parts)-1])
			domain = strings.Join(parts[1:len(parts)-1], "-")
			p := demoPeople[i%len(demoPeople)]
			name = p.first + " " + p.last
		}
		slug := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(name), " ", "."))
		if domain == "" {
			domain = "example.com"
		}
		out = append(out, connectors.Candidate{ExternalID: q.ExternalID, Name: name, Email: slug + "@" + domain, HasEmail: true,
			LinkedIn: "https://www.linkedin.com/in/" + strings.ReplaceAll(slug, ".", "-"), Domain: domain, Source: e.Name()})
	}
	return out, nil
}

// EnrichCompany gives a mid-sized company.
func (e Enricher) EnrichCompany(_ context.Context, domain string) (connectors.CompanyFacts, error) {
	return connectors.CompanyFacts{Name: company(domain), Domain: domain, Industry: "information technology & services",
		Country: "Germany", Employees: 850, RevenueUSD: 120_000_000, Source: e.Name()}, nil
}

// Hub is the fake mail world: what each mailbox sent and what arrived.
type Hub struct {
	mu   sync.Mutex
	seq  int
	Sent []SentMail
	// Raw is every RFC 5322 message the CRM sent through a fake mailbox.
	Raw    []RawMail
	inbox  map[string][]item // by mailbox address
	Scores map[string]float64
	paused map[string]bool
}

// SentMail is one message a fake mailbox sent.
type SentMail struct {
	From string
	connectors.Message
	connectors.Sent
}

type item struct {
	n  int
	in connectors.Incoming
}

// NewHub is an empty fake mail world.
func NewHub() *Hub {
	return &Hub{inbox: map[string][]item{}, Scores: map[string]float64{}, paused: map[string]bool{}}
}

// Deliver drops a message into a mailbox, as if someone answered.
func (h *Hub) Deliver(mailbox string, in connectors.Incoming) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	if in.ID == "" {
		in.ID = "in-" + strconv.Itoa(h.seq)
	}
	if in.At == "" {
		in.At = time.Now().UTC().Format(time.RFC3339)
	}
	h.inbox[strings.ToLower(mailbox)] = append(h.inbox[strings.ToLower(mailbox)], item{n: h.seq, in: in})
}

// Mail is the fake provider over a hub.
type Mail struct{ Hub *Hub }

// Name is the provider's name.
func (m Mail) Name() string { return "gmail" }

// AuthURL skips Google: it goes straight back to the callback with a code
// naming the mailbox.
func (m Mail) AuthURL(state, redirectURI, loginHint string) string {
	if loginHint == "" {
		loginHint = "demo@aenix.io"
	}
	return redirectURI + "?" + url.Values{"code": {"fake:" + loginHint}, "state": {state}}.Encode()
}

// Exchange reads the address from the code.
func (m Mail) Exchange(_ context.Context, code, _ string) (connectors.Grant, error) {
	email, ok := strings.CutPrefix(code, "fake:")
	if !ok || !strings.Contains(email, "@") {
		return connectors.Grant{}, fmt.Errorf("gmail: the consent was refused")
	}
	// The fake grants what the real consent screen asks for, so a demo
	// mailbox does not look as if it needed a second sign-in.
	return connectors.Grant{Email: strings.ToLower(email), RefreshToken: "fake-refresh-" + strings.ToLower(email),
		Scopes: []string{model.ScopeGmailModify, model.ScopeGmailCompose, "openid", "email"}}, nil
}

// Open is a fake mailbox.
func (m Mail) Open(email, _ string) connectors.Mailbox {
	return &mailbox{hub: m.Hub, email: strings.ToLower(email)}
}

type mailbox struct {
	hub   *Hub
	email string
}

func (b *mailbox) Send(_ context.Context, msg connectors.Message) (connectors.Sent, error) {
	b.hub.mu.Lock()
	defer b.hub.mu.Unlock()
	b.hub.seq++
	thread := msg.ThreadOf
	if thread == "" {
		thread = "thread-" + strconv.Itoa(b.hub.seq)
	}
	s := connectors.Sent{MessageID: "msg-" + strconv.Itoa(b.hub.seq), ThreadID: thread}
	b.hub.Sent = append(b.hub.Sent, SentMail{From: b.email, Message: msg, Sent: s})
	return s, nil
}

func (b *mailbox) Replies(_ context.Context, cursor string) ([]connectors.Incoming, string, error) {
	b.hub.mu.Lock()
	defer b.hub.mu.Unlock()
	from, _ := strconv.Atoi(cursor)
	var out []connectors.Incoming
	for _, it := range b.hub.inbox[b.email] {
		if it.n > from {
			out = append(out, it.in)
		}
	}
	return out, strconv.Itoa(b.hub.seq), nil
}

func (b *mailbox) Health(context.Context) error { return nil }

// RawMail is one message the CRM sent whole through a fake mailbox.
type RawMail struct {
	From     string
	Raw      []byte
	ThreadID string
	connectors.Sent
}

// errNoMessage is a fake mailbox asked for a message it does not keep.
var errNoMessage = errors.New("gmail: the fake mailbox keeps no messages to read")

// The fake mailbox is also a connectors.MailReader for the CRM's mail: it
// holds nothing to read, and it takes what the CRM sends.

func (b *mailbox) HistoryID(context.Context) (string, error) {
	b.hub.mu.Lock()
	defer b.hub.mu.Unlock()
	return strconv.Itoa(b.hub.seq), nil
}

func (b *mailbox) ListMessages(context.Context, string, string) ([]string, string, error) {
	return nil, "", nil
}

func (b *mailbox) History(ctx context.Context, _ string) ([]string, string, error) {
	next, err := b.HistoryID(ctx)
	return nil, next, err
}

func (b *mailbox) Message(context.Context, string) (connectors.FullMessage, error) {
	return connectors.FullMessage{}, errNoMessage
}

func (b *mailbox) Attachment(context.Context, string, string) ([]byte, error) {
	return nil, errNoMessage
}

func (b *mailbox) SendRaw(_ context.Context, raw []byte, threadID string) (connectors.Sent, error) {
	b.hub.mu.Lock()
	defer b.hub.mu.Unlock()
	b.hub.seq++
	thread := threadID
	if thread == "" {
		thread = "thread-" + strconv.Itoa(b.hub.seq)
	}
	s := connectors.Sent{MessageID: "msg-" + strconv.Itoa(b.hub.seq), ThreadID: thread}
	b.hub.Raw = append(b.hub.Raw, RawMail{From: b.email, Raw: append([]byte(nil), raw...), ThreadID: threadID, Sent: s})
	return s, nil
}

// Warmup is the fake MailReach: a registered mailbox scores 82.
type Warmup struct{ Hub *Hub }

// Name is the service's name.
func (w Warmup) Name() string { return "mailreach" }

// Register gives the mailbox an id and a score.
func (w Warmup) Register(_ context.Context, email string) (string, error) {
	w.Hub.mu.Lock()
	defer w.Hub.mu.Unlock()
	id := "mr-" + strings.ToLower(email)
	if _, ok := w.Hub.Scores[id]; !ok {
		w.Hub.Scores[id] = 82
	}
	return id, nil
}

// Pause marks it suspended.
func (w Warmup) Pause(_ context.Context, id string) error {
	w.Hub.mu.Lock()
	defer w.Hub.mu.Unlock()
	w.Hub.paused[id] = true
	return nil
}

// Resume marks it warming.
func (w Warmup) Resume(_ context.Context, id string) error {
	w.Hub.mu.Lock()
	defer w.Hub.mu.Unlock()
	delete(w.Hub.paused, id)
	return nil
}

// Score is its score and state.
func (w Warmup) Score(_ context.Context, id string) (float64, string, error) {
	w.Hub.mu.Lock()
	defer w.Hub.mu.Unlock()
	state := "warming"
	if w.Hub.paused[id] {
		state = "suspended"
	}
	return w.Hub.Scores[id], state, nil
}
