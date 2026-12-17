package mailsend

import (
	"context"
	"strings"
	"sync"
	"time"
)

// MemoryRelay is the local demo's relay (--dev-fake-connectors): it sends
// nothing anywhere, keeps the messages it accepted for the outbox page, and
// reports events the way the real relay's notifications would. The local
// part of an address picks the outcome, so every path can be shown:
//
//   - bounce…@ is refused at once with 550 5.1.1 (an unknown user);
//   - softbounce…@ is accepted and reported as a soft bounce;
//   - complain…@ is accepted, delivered and reported as a complaint;
//   - anything else is accepted and reported as delivered.
type MemoryRelay struct {
	// OnEvents receives the events of each batch (the service's
	// CampaignEvents); nil drops them.
	OnEvents func([]Event)
	// Now stamps the messages; nil is time.Now.
	Now func() time.Time

	mu   sync.Mutex
	sent []OutboxMail
}

// OutboxMail is one message the memory relay accepted.
type OutboxMail struct {
	To        string `json:"to"`
	From      string `json:"from"`
	Subject   string `json:"subject"`
	At        string `json:"at"`
	MessageID string `json:"message_id"`
	Text      string `json:"text"`
	// ListUnsubscribe is the one-click link the message carried.
	ListUnsubscribe string `json:"list_unsubscribe,omitempty"`
}

// MaxOutbox is how many messages the memory relay keeps.
const MaxOutbox = 500

func (m *MemoryRelay) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// SendBatch accepts or refuses each message as its address says, then
// hands the events over.
func (m *MemoryRelay) SendBatch(_ context.Context, msgs []Message) []Result {
	out := make([]Result, len(msgs))
	var events []Event
	at := m.now().UTC().Format(time.RFC3339)
	m.mu.Lock()
	for i, msg := range msgs {
		to := strings.ToLower(msg.To.Address)
		local := to
		if k := strings.IndexByte(to, '@'); k >= 0 {
			local = to[:k]
		}
		if strings.HasPrefix(local, "bounce") {
			out[i].Err = &SMTPError{Code: 550, Msg: "5.1.1 <" + to + ">: user unknown"}
			continue
		}
		id, err := NewMessageID(orDomain(msg.MessageIDDomain))
		if err != nil {
			out[i].Err = err
			continue
		}
		out[i].MessageID = id
		m.sent = append(m.sent, OutboxMail{To: to, From: msg.From.Address, Subject: msg.Subject, At: at, MessageID: id,
			Text: msg.Text, ListUnsubscribe: msg.ListUnsubscribeURL})
		if len(m.sent) > MaxOutbox {
			m.sent = m.sent[len(m.sent)-MaxOutbox:]
		}
		switch {
		case strings.HasPrefix(local, "softbounce"):
			events = append(events, Event{Kind: EventBounceSoft, Email: to, MessageID: id, At: at, Detail: "Transient/MailboxFull: 452 4.2.2 mailbox full"})
		case strings.HasPrefix(local, "complain"):
			events = append(events, Event{Kind: EventDelivery, Email: to, MessageID: id, At: at},
				Event{Kind: EventComplaint, Email: to, MessageID: id, At: at, Detail: "abuse"})
		default:
			events = append(events, Event{Kind: EventDelivery, Email: to, MessageID: id, At: at})
		}
	}
	m.mu.Unlock()
	if m.OnEvents != nil && len(events) > 0 {
		// Asynchronous like the real notifications, so the sender's own
		// commit of the batch comes first.
		go func() {
			time.Sleep(500 * time.Millisecond)
			m.OnEvents(events)
		}()
	}
	return out
}

func orDomain(d string) string {
	if d == "" {
		return "localhost"
	}
	return d
}

// Outbox is the accepted messages, newest first.
func (m *MemoryRelay) Outbox() []OutboxMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]OutboxMail, len(m.sent))
	for i, x := range m.sent {
		out[len(m.sent)-1-i] = x
	}
	return out
}
