package gmail

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
)

// The CRM's side of a mailbox (connectors.MailReader): the messages of the
// last 90 days and every one added since, read whole, their attachments,
// and messages composed in the CRM sent in the user's name.

var _ connectors.MailReader = (*mailbox)(nil)

// HistoryID is the mailbox's history id now: the cursor a sync starts from.
func (m *mailbox) HistoryID(ctx context.Context) (string, error) { return m.historyID(ctx) }

// ListMessages pages users.messages.list with a search query.
func (m *mailbox) ListMessages(ctx context.Context, query, pageToken string) ([]string, string, error) {
	q := url.Values{"maxResults": {"100"}}
	if query != "" {
		q.Set("q", query)
	}
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	var out struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
		NextPageToken string `json:"nextPageToken"`
	}
	if err := m.api(ctx, http.MethodGet, "/messages", q, nil, &out); err != nil {
		return nil, "", err
	}
	ids := make([]string, 0, len(out.Messages))
	for _, x := range out.Messages {
		ids = append(ids, x.ID)
	}
	return ids, out.NextPageToken, nil
}

// History lists the messages added since the cursor, in any label: what
// arrived and what the user sent from Gmail itself.
func (m *mailbox) History(ctx context.Context, cursor string) ([]string, string, error) {
	var ids []string
	seen := map[string]bool{}
	next, page := cursor, ""
	for {
		q := url.Values{"startHistoryId": {cursor}, "historyTypes": {"messageAdded"}}
		if page != "" {
			q.Set("pageToken", page)
		}
		var out struct {
			History []struct {
				MessagesAdded []struct {
					Message struct {
						ID       string   `json:"id"`
						LabelIDs []string `json:"labelIds"`
					} `json:"message"`
				} `json:"messagesAdded"`
			} `json:"history"`
			HistoryID     string `json:"historyId"`
			NextPageToken string `json:"nextPageToken"`
		}
		err := m.api(ctx, http.MethodGet, "/history", q, nil, &out)
		var ce *connectors.Error
		if errors.As(err, &ce) && ce.Status == http.StatusNotFound {
			return nil, cursor, connectors.ErrHistoryExpired
		}
		if err != nil {
			return nil, cursor, err
		}
		for _, h := range out.History {
			for _, a := range h.MessagesAdded {
				id := a.Message.ID
				if id == "" || seen[id] || has(a.Message.LabelIDs, "DRAFT") || has(a.Message.LabelIDs, "SPAM") || has(a.Message.LabelIDs, "CHAT") {
					continue
				}
				seen[id] = true
				ids = append(ids, id)
			}
		}
		if out.HistoryID != "" {
			next = out.HistoryID
		}
		if out.NextPageToken == "" {
			break
		}
		page = out.NextPageToken
	}
	return ids, next, nil
}

// part is one node of a Gmail message's MIME tree.
type part struct {
	MimeType string `json:"mimeType"`
	Filename string `json:"filename"`
	Headers  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"headers"`
	Body struct {
		AttachmentID string `json:"attachmentId"`
		Size         int64  `json:"size"`
		Data         string `json:"data"`
	} `json:"body"`
	Parts []part `json:"parts"`
}

func (p part) header(name string) string {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

// decodeData reads a body's base64url data (padded or not).
func decodeData(s string) ([]byte, error) {
	s = strings.TrimRight(s, "=")
	return base64.RawURLEncoding.DecodeString(s)
}

// walk collects the first text and HTML bodies and every attachment. A
// large body Gmail keeps as an attachment is fetched.
func (m *mailbox) walk(ctx context.Context, messageID string, p part, msg *connectors.FullMessage) error {
	mt := strings.ToLower(p.MimeType)
	disp := strings.ToLower(p.header("Content-Disposition"))
	cid := strings.Trim(p.header("Content-ID"), "<> ")
	if strings.HasPrefix(mt, "multipart/") {
		for _, c := range p.Parts {
			if err := m.walk(ctx, messageID, c, msg); err != nil {
				return err
			}
		}
		return nil
	}
	body := func() (string, error) {
		if p.Body.Data == "" && p.Body.AttachmentID != "" {
			b, err := m.Attachment(ctx, messageID, p.Body.AttachmentID)
			return string(b), err
		}
		b, err := decodeData(p.Body.Data)
		if err != nil {
			return "", fmt.Errorf("%w: gmail: a body is not base64url: %w", connectors.ErrUnreadable, err)
		}
		return string(b), nil
	}
	isBody := p.Filename == "" && !strings.HasPrefix(disp, "attachment")
	switch {
	case isBody && mt == "text/plain":
		if msg.Text == "" {
			t, err := body()
			if err != nil {
				return err
			}
			msg.Text = t
		}
		return nil
	case isBody && mt == "text/html":
		if msg.HTML == "" {
			t, err := body()
			if err != nil {
				return err
			}
			msg.HTML = t
		}
		return nil
	case p.Filename == "" && p.Body.AttachmentID == "" && p.Body.Data == "":
		return nil
	case isBody && cid == "" && (strings.HasPrefix(mt, "text/") || strings.HasPrefix(mt, "message/")):
		// Another body kind (text/calendar, a forwarded message's headers)
		// is not a file of its own.
		return nil
	}
	a := connectors.Attachment{ID: p.Body.AttachmentID, Name: p.Filename, Type: mt, Size: p.Body.Size, ContentID: cid,
		Inline: cid != "" && !strings.HasPrefix(disp, "attachment")}
	if a.ID == "" && p.Body.Data != "" {
		if b, err := decodeData(p.Body.Data); err == nil {
			a.Data = b
		}
	}
	if a.Name == "" {
		a.Name = "attachment"
	}
	msg.Attachments = append(msg.Attachments, a)
	return nil
}

// Message reads one message whole (format=full): its headers, bodies and
// the attachments' ids.
func (m *mailbox) Message(ctx context.Context, id string) (connectors.FullMessage, error) {
	var out struct {
		ID           string   `json:"id"`
		ThreadID     string   `json:"threadId"`
		LabelIDs     []string `json:"labelIds"`
		InternalDate string   `json:"internalDate"`
		Payload      part     `json:"payload"`
	}
	if err := m.api(ctx, http.MethodGet, "/messages/"+url.PathEscape(id), url.Values{"format": {"full"}}, nil, &out); err != nil {
		return connectors.FullMessage{}, err
	}
	p := out.Payload
	msg := connectors.FullMessage{ID: out.ID, ThreadID: out.ThreadID, LabelIDs: out.LabelIDs,
		From: p.header("From"), To: p.header("To"), Cc: p.header("Cc"), Subject: decodeHeader(p.header("Subject")),
		MessageID: p.header("Message-ID"), InReplyTo: p.header("In-Reply-To"), References: p.header("References")}
	if ms, err := strconv.ParseInt(out.InternalDate, 10, 64); err == nil {
		msg.At = time.UnixMilli(ms).UTC().Format(time.RFC3339)
	}
	if err := m.walk(ctx, out.ID, p, &msg); err != nil {
		return connectors.FullMessage{}, err
	}
	return msg, nil
}

func decodeHeader(s string) string {
	d, err := new(mime.WordDecoder).DecodeHeader(s)
	if err != nil {
		return s
	}
	return d
}

// Attachment downloads an attachment's bytes.
func (m *mailbox) Attachment(ctx context.Context, messageID, attachmentID string) ([]byte, error) {
	var out struct {
		Data string `json:"data"`
	}
	path := "/messages/" + url.PathEscape(messageID) + "/attachments/" + url.PathEscape(attachmentID)
	if err := m.api(ctx, http.MethodGet, path, nil, nil, &out); err != nil {
		return nil, err
	}
	b, err := decodeData(out.Data)
	if err != nil {
		return nil, fmt.Errorf("%w: gmail: the attachment is not base64url: %w", connectors.ErrUnreadable, err)
	}
	return b, nil
}

// SendRaw sends an RFC 5322 message through users.messages.send.
func (m *mailbox) SendRaw(ctx context.Context, raw []byte, threadID string) (connectors.Sent, error) {
	body := map[string]any{"raw": base64.RawURLEncoding.EncodeToString(raw)}
	if threadID != "" {
		body["threadId"] = threadID
	}
	var out struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	}
	if err := m.api(ctx, http.MethodPost, "/messages/send", nil, body, &out); err != nil {
		return connectors.Sent{}, err
	}
	return connectors.Sent{MessageID: out.ID, ThreadID: out.ThreadID}, nil
}

// Compose is a message written in the CRM.
type Compose struct {
	From     string
	FromName string
	To       []string
	Cc       []string
	Subject  string
	Text     string
	HTML     string
	// InReplyTo and References thread a reply: the message answered and
	// the chain before it.
	InReplyTo  string
	References string
	Date       time.Time
}

func headerSafe(name, v string) error {
	if strings.ContainsAny(v, "\r\n") {
		return fmt.Errorf("%s has a line break", name)
	}
	return nil
}

func addressList(addrs []string) (string, error) {
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		p, err := mail.ParseAddress(strings.TrimSpace(a))
		if err != nil {
			return "", fmt.Errorf("address %q is not valid", a)
		}
		out = append(out, p.String())
	}
	return strings.Join(out, ", "), nil
}

// checkCompose refuses a message without a recipient or a body, or with a
// header value that could inject another header.
func checkCompose(c Compose) error {
	if len(c.To) == 0 {
		return errors.New("a message needs a recipient")
	}
	for name, v := range map[string]string{"the subject": c.Subject, "the sender name": c.FromName, "In-Reply-To": c.InReplyTo, "References": c.References} {
		if err := headerSafe(name, v); err != nil {
			return err
		}
	}
	if strings.TrimSpace(c.Text) == "" && strings.TrimSpace(c.HTML) == "" {
		return errors.New("the message has no body")
	}
	return nil
}

// BuildRaw writes a composed message as RFC 5322: multipart/alternative
// with the plain text and the HTML in quoted-printable UTF-8 (one part
// when only one body is given), a Message-ID on the sender's domain, and
// In-Reply-To and References for a reply. It returns the Message-ID.
func BuildRaw(c Compose) ([]byte, string, error) {
	if err := checkCompose(c); err != nil {
		return nil, "", err
	}
	from, err := mail.ParseAddress(c.From)
	if err != nil {
		return nil, "", fmt.Errorf("from address %q is not valid", c.From)
	}
	from.Name = c.FromName
	to, err := addressList(c.To)
	if err != nil {
		return nil, "", err
	}
	cc := ""
	if len(c.Cc) > 0 {
		if cc, err = addressList(c.Cc); err != nil {
			return nil, "", err
		}
	}
	var rb [16]byte
	if _, err := rand.Read(rb[:]); err != nil {
		return nil, "", err
	}
	domain := from.Address[strings.LastIndex(from.Address, "@")+1:]
	id := "<" + hex.EncodeToString(rb[:8]) + "." + strconv.FormatInt(time.Now().UnixNano(), 36) + "@" + domain + ">"
	date := c.Date
	if date.IsZero() {
		date = time.Now()
	}
	var b bytes.Buffer
	h := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	h("Date", date.Format(time.RFC1123Z))
	h("From", from.String())
	h("To", to)
	if cc != "" {
		h("Cc", cc)
	}
	h("Subject", mime.QEncoding.Encode("utf-8", c.Subject))
	h("Message-ID", id)
	if c.InReplyTo != "" {
		h("In-Reply-To", c.InReplyTo)
		refs := strings.TrimSpace(c.References)
		if !strings.Contains(refs, c.InReplyTo) {
			refs = strings.TrimSpace(refs + " " + c.InReplyTo)
		}
		h("References", refs)
	}
	h("MIME-Version", "1.0")
	qp := func(body string) error {
		w := quotedprintable.NewWriter(&b)
		if _, err := w.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n"))); err != nil {
			return err
		}
		return w.Close()
	}
	parts := []struct{ typ, body string }{}
	if strings.TrimSpace(c.Text) != "" {
		parts = append(parts, struct{ typ, body string }{"text/plain", c.Text})
	}
	if strings.TrimSpace(c.HTML) != "" {
		parts = append(parts, struct{ typ, body string }{"text/html", c.HTML})
	}
	if len(parts) == 1 {
		h("Content-Type", parts[0].typ+"; charset=utf-8")
		h("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		if err := qp(parts[0].body); err != nil {
			return nil, "", err
		}
		b.WriteString("\r\n")
		return b.Bytes(), id, nil
	}
	boundary := "alt-" + hex.EncodeToString(rb[8:])
	h("Content-Type", `multipart/alternative; boundary="`+boundary+`"`)
	b.WriteString("\r\n")
	for _, p := range parts {
		b.WriteString("--" + boundary + "\r\n")
		b.WriteString("Content-Type: " + p.typ + "; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
		if err := qp(p.body); err != nil {
			return nil, "", err
		}
		b.WriteString("\r\n")
	}
	b.WriteString("--" + boundary + "--\r\n")
	return b.Bytes(), id, nil
}
