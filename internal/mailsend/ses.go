package mailsend

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // SNS SignatureVersion 1 is SHA1withRSA
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// SNS message types.
const (
	SNSNotification             = "Notification"
	SNSSubscriptionConfirmation = "SubscriptionConfirmation"
	SNSUnsubscribeConfirmation  = "UnsubscribeConfirmation"
)

// SNSEnvelope is the JSON body Amazon SNS posts to an HTTPS subscription.
type SNSEnvelope struct {
	Type             string `json:"Type"`
	MessageID        string `json:"MessageId"`
	Token            string `json:"Token,omitempty"`
	TopicArn         string `json:"TopicArn"`
	Subject          string `json:"Subject,omitempty"`
	Message          string `json:"Message"`
	Timestamp        string `json:"Timestamp"`
	SignatureVersion string `json:"SignatureVersion"`
	Signature        string `json:"Signature"`
	SigningCertURL   string `json:"SigningCertURL"`
	SubscribeURL     string `json:"SubscribeURL,omitempty"`
	UnsubscribeURL   string `json:"UnsubscribeURL,omitempty"`
}

// stringToSign builds the canonical string SNS signs: the listed fields as
// "Name\nvalue\n" in byte order, Subject only when present.
func (e SNSEnvelope) stringToSign() (string, error) {
	var fields [][2]string
	switch e.Type {
	case SNSNotification:
		fields = [][2]string{{"Message", e.Message}, {"MessageId", e.MessageID}}
		if e.Subject != "" {
			fields = append(fields, [2]string{"Subject", e.Subject})
		}
		fields = append(fields, [][2]string{{"Timestamp", e.Timestamp}, {"TopicArn", e.TopicArn}, {"Type", e.Type}}...)
	case SNSSubscriptionConfirmation, SNSUnsubscribeConfirmation:
		fields = [][2]string{{"Message", e.Message}, {"MessageId", e.MessageID}, {"SubscribeURL", e.SubscribeURL},
			{"Timestamp", e.Timestamp}, {"Token", e.Token}, {"TopicArn", e.TopicArn}, {"Type", e.Type}}
	default:
		return "", fmt.Errorf("unknown SNS message type %q", e.Type)
	}
	var b strings.Builder
	for _, f := range fields {
		b.WriteString(f[0] + "\n" + f[1] + "\n")
	}
	return b.String(), nil
}

// CertFetcher downloads a signing certificate (PEM).
type CertFetcher func(ctx context.Context, certURL string) ([]byte, error)

// HTTPCertFetcher downloads the certificate over HTTPS with a timeout and a
// size limit.
func HTTPCertFetcher(client *http.Client) CertFetcher {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return func(ctx context.Context, certURL string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, certURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("signing certificate: HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	}
}

// snsHost is the host of SNS's own endpoints in a region,
// sns.<region>.amazonaws.com (amazonaws.com.cn in China). Any other host
// under amazonaws.com, an S3 bucket among them, can be anyone's.
var snsHost = regexp.MustCompile(`^sns\.[a-z0-9-]+\.amazonaws\.com(\.cn)?$`)

// ValidCertURL reports a signing certificate URL SNS can have: https on
// SNS's regional host, a .pem path, no credentials, port or query.
func ValidCertURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return snsHost.MatchString(u.Hostname()) && strings.HasSuffix(u.Path, ".pem")
}

// ErrNotVerified is the one answer to a notification that fails the
// checks: an unknown topic, a certificate from elsewhere, a certificate
// that cannot be fetched and a signature that does not match read the
// same, so a caller learns neither which topics exist nor anything about
// our network. Unwrap gives the reason, for the server's log.
var ErrNotVerified = errors.New("the SNS notification could not be verified")

type verifyError struct{ cause error }

func (e verifyError) Error() string        { return ErrNotVerified.Error() }
func (e verifyError) Is(target error) bool { return target == ErrNotVerified }
func (e verifyError) Unwrap() error        { return e.cause }

// Verify checks an envelope's signature against its certificate, which
// must come from SNS's own host, and the topic against the allowed list.
// Every failure is ErrNotVerified; errors.Unwrap names the reason.
func (v *SNSVerifier) Verify(ctx context.Context, e SNSEnvelope) error {
	if err := v.verify(ctx, e); err != nil {
		return verifyError{err}
	}
	return nil
}

// SNSVerifier checks SNS messages and reads SES notifications from them.
type SNSVerifier struct {
	// Fetch downloads signing certificates; nil is HTTPCertFetcher(nil).
	Fetch CertFetcher
	// TopicARNs, when set, are the only topics accepted.
	TopicARNs []string

	mu    sync.Mutex
	certs map[string]*x509.Certificate
}

func (v *SNSVerifier) cert(ctx context.Context, certURL string) (*x509.Certificate, error) {
	v.mu.Lock()
	c := v.certs[certURL]
	v.mu.Unlock()
	if c != nil {
		return c, nil
	}
	fetch := v.Fetch
	if fetch == nil {
		fetch = HTTPCertFetcher(nil)
	}
	raw, err := fetch(ctx, certURL)
	if err != nil {
		return nil, fmt.Errorf("fetch the SNS signing certificate: %w", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("the SNS signing certificate is not a PEM certificate")
	}
	c, err = x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse the SNS signing certificate: %w", err)
	}
	now := time.Now()
	if now.Before(c.NotBefore) || now.After(c.NotAfter) {
		return nil, errors.New("the SNS signing certificate is not valid now")
	}
	v.mu.Lock()
	if v.certs == nil {
		v.certs = map[string]*x509.Certificate{}
	}
	v.certs[certURL] = c
	v.mu.Unlock()
	return c, nil
}

func (v *SNSVerifier) verify(ctx context.Context, e SNSEnvelope) error {
	if len(v.TopicARNs) > 0 {
		ok := false
		for _, t := range v.TopicARNs {
			if t == e.TopicArn {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("SNS topic %q is not accepted", e.TopicArn)
		}
	}
	if !ValidCertURL(e.SigningCertURL) {
		return fmt.Errorf("SNS signing certificate URL %q is not on an SNS host", e.SigningCertURL)
	}
	s, err := e.stringToSign()
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(e.Signature)
	if err != nil {
		return errors.New("the SNS signature is not base64")
	}
	c, err := v.cert(ctx, e.SigningCertURL)
	if err != nil {
		return err
	}
	pub, ok := c.PublicKey.(*rsa.PublicKey)
	if !ok {
		return errors.New("the SNS signing certificate has no RSA key")
	}
	var h crypto.Hash
	var sum []byte
	switch e.SignatureVersion {
	case "1":
		d := sha1.Sum([]byte(s)) //nolint:gosec // SNS SignatureVersion 1
		h, sum = crypto.SHA1, d[:]
	case "2":
		d := sha256.Sum256([]byte(s))
		h, sum = crypto.SHA256, d[:]
	default:
		return fmt.Errorf("SNS signature version %q is not supported", e.SignatureVersion)
	}
	if err := rsa.VerifyPKCS1v15(pub, h, sum, sig); err != nil {
		return errors.New("the SNS signature does not match")
	}
	return nil
}

// EventKind is what the relay reports about a message.
type EventKind string

// The event kinds.
const (
	EventDelivery   EventKind = "delivery"
	EventBounceHard EventKind = "bounce_hard"
	EventBounceSoft EventKind = "bounce_soft"
	EventComplaint  EventKind = "complaint"
)

// Status is the recipient status the event sets.
func (k EventKind) Status() sales.RecipientStatus {
	switch k {
	case EventDelivery:
		return sales.RecipientDelivered
	case EventBounceHard:
		return sales.RecipientBouncedHard
	case EventBounceSoft:
		return sales.RecipientBouncedSoft
	case EventComplaint:
		return sales.RecipientComplained
	}
	return ""
}

// Event is one recipient's outcome reported by the relay.
type Event struct {
	Kind  EventKind `json:"kind"`
	Email string    `json:"email"`
	// SESMessageID is the relay's id of the message; MessageID our
	// Message-ID header when the notification carries the headers.
	SESMessageID string `json:"ses_message_id"`
	MessageID    string `json:"message_id,omitempty"`
	At           string `json:"at"`
	// Detail is the bounce type and diagnostic, or the complaint type.
	Detail string `json:"detail,omitempty"`
}

// Notification is a verified SNS message: a subscription to confirm (the
// caller GETs SubscribeURL once) or SES events.
type Notification struct {
	Type         string
	TopicARN     string
	SubscribeURL string
	Events       []Event
}

// Parse verifies an SNS POST body and reads it. A subscription
// confirmation returns its SubscribeURL (on amazonaws.com); a
// notification returns the SES bounce, complaint and delivery events with
// the recipient addresses. Other SES event types give no events.
func (v *SNSVerifier) Parse(ctx context.Context, body []byte) (Notification, error) {
	var e SNSEnvelope
	if err := json.Unmarshal(body, &e); err != nil {
		return Notification{}, fmt.Errorf("the SNS body is not JSON: %w", err)
	}
	if err := v.Verify(ctx, e); err != nil {
		return Notification{}, err
	}
	n := Notification{Type: e.Type, TopicARN: e.TopicArn}
	switch e.Type {
	case SNSSubscriptionConfirmation, SNSUnsubscribeConfirmation:
		u, err := url.Parse(e.SubscribeURL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !snsHost.MatchString(u.Hostname()) {
			return Notification{}, fmt.Errorf("SNS SubscribeURL %q is not on an SNS host", e.SubscribeURL)
		}
		n.SubscribeURL = e.SubscribeURL
		return n, nil
	}
	evs, err := ParseSESMessage([]byte(e.Message))
	if err != nil {
		return Notification{}, err
	}
	n.Events = evs
	return n, nil
}

type sesMessage struct {
	NotificationType string `json:"notificationType"`
	EventType        string `json:"eventType"`
	Mail             struct {
		MessageID     string `json:"messageId"`
		Timestamp     string `json:"timestamp"`
		Headers       []struct{ Name, Value string }
		CommonHeaders struct {
			MessageID string `json:"messageId"`
		} `json:"commonHeaders"`
	} `json:"mail"`
	Bounce *struct {
		BounceType        string `json:"bounceType"`
		BounceSubType     string `json:"bounceSubType"`
		Timestamp         string `json:"timestamp"`
		BouncedRecipients []struct {
			EmailAddress   string `json:"emailAddress"`
			Status         string `json:"status"`
			DiagnosticCode string `json:"diagnosticCode"`
		} `json:"bouncedRecipients"`
	} `json:"bounce"`
	Complaint *struct {
		Timestamp             string `json:"timestamp"`
		ComplaintFeedbackType string `json:"complaintFeedbackType"`
		ComplainedRecipients  []struct {
			EmailAddress string `json:"emailAddress"`
		} `json:"complainedRecipients"`
	} `json:"complaint"`
	Delivery *struct {
		Timestamp  string   `json:"timestamp"`
		Recipients []string `json:"recipients"`
	} `json:"delivery"`
}

// ParseSESMessage reads an SES notification (notificationType) or an SES
// event (eventType) into recipient events. A permanent bounce is hard;
// transient and undetermined ones are soft.
func ParseSESMessage(raw []byte) ([]Event, error) {
	var m sesMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("the SES message is not JSON: %w", err)
	}
	kind := m.NotificationType
	if kind == "" {
		kind = m.EventType
	}
	header := m.Mail.CommonHeaders.MessageID
	if header == "" {
		for _, h := range m.Mail.Headers {
			if strings.EqualFold(h.Name, "Message-ID") {
				header = h.Value
				break
			}
		}
	}
	base := Event{SESMessageID: m.Mail.MessageID, MessageID: header}
	addr := func(s string) (string, bool) {
		if a, err := parseAddr(s); err == nil {
			return a, true
		}
		return "", false
	}
	var out []Event
	switch kind {
	case "Bounce":
		if m.Bounce == nil {
			return nil, errors.New("an SES bounce without the bounce object")
		}
		k := EventBounceSoft
		if m.Bounce.BounceType == "Permanent" {
			k = EventBounceHard
		}
		for _, r := range m.Bounce.BouncedRecipients {
			e, ok := addr(r.EmailAddress)
			if !ok {
				continue
			}
			ev := base
			ev.Kind, ev.Email, ev.At = k, e, m.Bounce.Timestamp
			ev.Detail = strings.TrimSpace(strings.Join(nonEmpty(m.Bounce.BounceType, m.Bounce.BounceSubType, r.Status, r.DiagnosticCode), " "))
			out = append(out, ev)
		}
	case "Complaint":
		if m.Complaint == nil {
			return nil, errors.New("an SES complaint without the complaint object")
		}
		for _, r := range m.Complaint.ComplainedRecipients {
			e, ok := addr(r.EmailAddress)
			if !ok {
				continue
			}
			ev := base
			ev.Kind, ev.Email, ev.At, ev.Detail = EventComplaint, e, m.Complaint.Timestamp, m.Complaint.ComplaintFeedbackType
			out = append(out, ev)
		}
	case "Delivery":
		if m.Delivery == nil {
			return nil, errors.New("an SES delivery without the delivery object")
		}
		for _, r := range m.Delivery.Recipients {
			e, ok := addr(r)
			if !ok {
				continue
			}
			ev := base
			ev.Kind, ev.Email, ev.At = EventDelivery, e, m.Delivery.Timestamp
			out = append(out, ev)
		}
	case "":
		return nil, errors.New("the SES message has no notificationType or eventType")
	}
	return out, nil
}

// parseAddr takes "a@b.io" or "Name <a@b.io>" and returns the normalized
// address.
func parseAddr(s string) (string, error) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "<"); i >= 0 && strings.HasSuffix(s, ">") {
		s = s[i+1 : len(s)-1]
	}
	if e, ok := sales.NormalizeEmail(s); ok {
		return e, nil
	}
	return "", fmt.Errorf("%q is not an address", s)
}

func nonEmpty(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return out
}
