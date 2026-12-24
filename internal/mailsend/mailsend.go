// Package mailsend is what campaign mail needs besides the plain sending of
// pkg/platform/mail: signed unsubscribe links, message ids known before the
// send, and the relay's bounce and complaint notifications (SES through
// SNS). docs/design/crm.md, "Campaigns".
package mailsend

import (
	"crypto/sha256"
	"encoding/hex"
	"html"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/mail"
	"github.com/aenix-io/aemarket/pkg/sales"
)

// The relay and its messages, by the names the campaigns know them under.
type (
	// Config is the SMTP relay.
	Config = mail.Config
	// Message is one message to one recipient.
	Message = mail.Message
	// Result is what became of one message of a batch.
	Result = mail.Result
	// SMTPError is a refusal by the relay.
	SMTPError = mail.SMTPError
	// SMTPSender sends through the relay.
	SMTPSender = mail.SMTPSender
)

// envSMTP starts the environment variables of the relay.
const envSMTP = "AEMARKET_SMTP_"

// ErrNotConfigured means no relay host is set.
var ErrNotConfigured = mail.ErrNotConfigured

// ConfigFromEnv reads the relay from AEMARKET_SMTP_HOST, _PORT, _USER and
// _PASSWORD.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	return mail.ConfigFromEnv(envSMTP, getenv)
}

// NewSMTPSender makes a sender for the relay.
func NewSMTPSender(cfg Config) *SMTPSender { return mail.NewSMTPSender(cfg) }

// Permanent reports a 5xx refusal: retrying the same message will not help.
func Permanent(err error) bool { return mail.Permanent(err) }

// NewMessageID makes a Message-ID on the domain, with angle brackets.
func NewMessageID(domain string) (string, error) { return mail.NewMessageID(domain) }

// Build writes a message as RFC 5322 and returns it with its Message-ID.
func Build(m Message) ([]byte, string, error) { return mail.Build(m) }

// Personalize puts the recipient's unsubscribe URL where the renderer left
// sales.UnsubscribePlaceholder: escaped in the HTML, as is in the text.
func Personalize(htmlBody, text, unsubscribeURL string) (string, string) {
	return strings.ReplaceAll(htmlBody, sales.UnsubscribePlaceholder, html.EscapeString(unsubscribeURL)),
		strings.ReplaceAll(text, sales.UnsubscribePlaceholder, unsubscribeURL)
}

// StableMessageID is the Message-ID of a campaign's message to an
// address: the same every time, so the id is recorded before the relay
// gets the message and a relay event names the message even when the
// server stopped before it recorded the send.
func StableMessageID(campaignID, email, domain string) string {
	sum := sha256.Sum256([]byte(campaignID + "\x00" + strings.ToLower(strings.TrimSpace(email))))
	return "<" + campaignID + "." + hex.EncodeToString(sum[:12]) + "@" + domain + ">"
}
