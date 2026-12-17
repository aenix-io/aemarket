// Package mailsend sends campaign mail through an SMTP relay (Amazon SES or
// any other) from the sending subdomain, with the headers bulk senders must
// carry (one-click List-Unsubscribe, Feedback-ID, Precedence), signs and
// verifies unsubscribe links, and reads the relay's bounce and complaint
// notifications (SES through SNS). docs/design/crm.md, "Campaigns".
package mailsend

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// Message is one campaign message to one recipient.
type Message struct {
	From mail.Address
	To   mail.Address
	// ReplyTo is where answers go (a person's mailbox on the main domain).
	ReplyTo string
	// EnvelopeFrom is the return-path address on the bounce domain; empty is
	// the From address.
	EnvelopeFrom string
	Subject      string
	HTML         string
	Text         string
	// MessageIDDomain is the domain of the Message-ID: the sending domain.
	MessageIDDomain string
	// MessageID is the message's Message-ID with angle brackets, recorded
	// before the message is handed to the relay (StableMessageID); empty
	// makes a random one on MessageIDDomain.
	MessageID string
	// ListUnsubscribeURL is the recipient's signed https one-click link;
	// ListUnsubscribeMailto an optional mailto: URL for clients without
	// one-click.
	ListUnsubscribeURL    string
	ListUnsubscribeMailto string
	// FeedbackID identifies the campaign in Gmail's feedback loop:
	// "<campaign>:<sender>:<kind>:<our id>".
	FeedbackID string
	Date       time.Time
	// Headers are extra headers (X-Campaign-ID); their names must start
	// with "X-".
	Headers map[string]string
	// Transactional marks a message the person asked for (the double
	// opt-in confirmation): no unsubscribe link, no bulk headers.
	Transactional bool
}

// Personalize puts the recipient's unsubscribe URL where the renderer left
// sales.UnsubscribePlaceholder: escaped in the HTML, as is in the text.
func Personalize(htmlBody, text, unsubscribeURL string) (string, string) {
	return strings.ReplaceAll(htmlBody, sales.UnsubscribePlaceholder, html.EscapeString(unsubscribeURL)),
		strings.ReplaceAll(text, sales.UnsubscribePlaceholder, unsubscribeURL)
}

func noBreak(name, v string) error {
	if strings.ContainsAny(v, "\r\n") {
		return fmt.Errorf("%s has a line break", name)
	}
	return nil
}

// NewMessageID makes a Message-ID on the domain, with angle brackets.
func NewMessageID(domain string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("<%s.%d@%s>", hex.EncodeToString(b[:]), time.Now().UnixNano(), domain), nil
}

// StableMessageID is the Message-ID of a campaign's message to an
// address: the same every time, so the id is recorded before the relay
// gets the message and a relay event names the message even when the
// server stopped before it recorded the send.
func StableMessageID(campaignID, email, domain string) string {
	sum := sha256.Sum256([]byte(campaignID + "\x00" + strings.ToLower(strings.TrimSpace(email))))
	return "<" + campaignID + "." + hex.EncodeToString(sum[:12]) + "@" + domain + ">"
}

// Validate checks a message before it is built: addresses, no header
// injection, both bodies, an https one-click unsubscribe link, the
// unsubscribe placeholder replaced.
func (m Message) Validate() error {
	if _, ok := sales.NormalizeEmail(m.From.Address); !ok {
		return fmt.Errorf("from address %q is not valid", m.From.Address)
	}
	if _, ok := sales.NormalizeEmail(m.To.Address); !ok {
		return fmt.Errorf("recipient address %q is not valid", m.To.Address)
	}
	if m.ReplyTo != "" {
		if _, ok := sales.NormalizeEmail(m.ReplyTo); !ok {
			return fmt.Errorf("reply-to address %q is not valid", m.ReplyTo)
		}
	}
	if m.EnvelopeFrom != "" {
		if _, ok := sales.NormalizeEmail(m.EnvelopeFrom); !ok {
			return fmt.Errorf("return-path address %q is not valid", m.EnvelopeFrom)
		}
	}
	for name, v := range map[string]string{"the subject": m.Subject, "the sender name": m.From.Name, "the recipient name": m.To.Name,
		"the feedback id": m.FeedbackID, "the message id domain": m.MessageIDDomain} {
		if err := noBreak(name, v); err != nil {
			return err
		}
	}
	if strings.TrimSpace(m.Subject) == "" {
		return fmt.Errorf("the subject is empty")
	}
	if strings.TrimSpace(m.HTML) == "" || strings.TrimSpace(m.Text) == "" {
		return fmt.Errorf("a campaign message needs both the HTML and the plain-text part")
	}
	if strings.Contains(m.HTML, sales.UnsubscribePlaceholder) || strings.Contains(m.Text, sales.UnsubscribePlaceholder) {
		return fmt.Errorf("the unsubscribe link is not filled in")
	}
	if !m.Transactional {
		u, err := url.Parse(m.ListUnsubscribeURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || strings.ContainsAny(m.ListUnsubscribeURL, " <>,\r\n") {
			return fmt.Errorf("the one-click unsubscribe URL %q is not an https URL", m.ListUnsubscribeURL)
		}
	}
	if m.ListUnsubscribeMailto != "" {
		if !strings.HasPrefix(m.ListUnsubscribeMailto, "mailto:") || strings.ContainsAny(m.ListUnsubscribeMailto, " <>,\r\n") {
			return fmt.Errorf("the unsubscribe mailto %q is not a mailto: URL", m.ListUnsubscribeMailto)
		}
	}
	if m.MessageIDDomain == "" || strings.ContainsAny(m.MessageIDDomain, " <>@") {
		return fmt.Errorf("the Message-ID domain %q is not valid", m.MessageIDDomain)
	}
	if m.MessageID != "" && (!strings.HasPrefix(m.MessageID, "<") || !strings.HasSuffix(m.MessageID, ">") ||
		strings.Count(m.MessageID, "@") != 1 || strings.ContainsAny(m.MessageID, " \r\n")) {
		return fmt.Errorf("the Message-ID %q is not valid", m.MessageID)
	}
	for k, v := range m.Headers {
		if !strings.HasPrefix(k, "X-") || strings.ContainsAny(k, " :\r\n") {
			return fmt.Errorf("extra header %q must be an X- header", k)
		}
		if err := noBreak(k, v); err != nil {
			return err
		}
	}
	return nil
}

// Build writes the message as RFC 5322 with a multipart/alternative body
// (plain text first, then HTML, both quoted-printable UTF-8) and returns it
// with its Message-ID.
func Build(m Message) ([]byte, string, error) {
	if err := m.Validate(); err != nil {
		return nil, "", err
	}
	id := m.MessageID
	if id == "" {
		var err error
		if id, err = NewMessageID(m.MessageIDDomain); err != nil {
			return nil, "", err
		}
	}
	var rb [12]byte
	if _, err := rand.Read(rb[:]); err != nil {
		return nil, "", err
	}
	boundary := "alt-" + hex.EncodeToString(rb[:])
	date := m.Date
	if date.IsZero() {
		date = time.Now()
	}
	var b bytes.Buffer
	h := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	h("Date", date.Format(time.RFC1123Z))
	h("From", m.From.String())
	h("To", m.To.String())
	if m.ReplyTo != "" {
		h("Reply-To", m.ReplyTo)
	}
	h("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	h("Message-ID", id)
	h("MIME-Version", "1.0")
	if !m.Transactional {
		lu := "<" + m.ListUnsubscribeURL + ">"
		if m.ListUnsubscribeMailto != "" {
			lu = "<" + m.ListUnsubscribeMailto + ">,\r\n " + lu
		}
		h("List-Unsubscribe", lu)
		h("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	}
	if m.FeedbackID != "" {
		h("Feedback-ID", m.FeedbackID)
	}
	if !m.Transactional {
		h("Precedence", "bulk")
	}
	keys := make([]string, 0, len(m.Headers))
	for k := range m.Headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h(k, mime.QEncoding.Encode("utf-8", m.Headers[k]))
	}
	h("Content-Type", `multipart/alternative; boundary="`+boundary+`"`)
	b.WriteString("\r\n")
	for _, part := range []struct{ typ, body string }{{"text/plain", m.Text}, {"text/html", m.HTML}} {
		b.WriteString("--" + boundary + "\r\n")
		b.WriteString("Content-Type: " + part.typ + "; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
		qp := quotedprintable.NewWriter(&b)
		if _, err := qp.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(part.body, "\r\n", "\n"), "\n", "\r\n"))); err != nil {
			return nil, "", err
		}
		if err := qp.Close(); err != nil {
			return nil, "", err
		}
		b.WriteString("\r\n")
	}
	b.WriteString("--" + boundary + "--\r\n")
	return b.Bytes(), id, nil
}
