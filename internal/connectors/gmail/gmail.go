// Package gmail is the sales module's mailbox provider: Google Workspace
// mailboxes signed in through OAuth (an internal Workspace app with the
// gmail.modify and gmail.compose scopes; mailboxes signed in earlier with
// gmail.send and gmail.readonly keep working), sending through the Gmail
// API, reading replies with history.list, and reading whole threads for the
// CRM (reader.go). The client secret, refresh tokens and access tokens are
// redacted from every error.
package gmail

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/aenix-io/aemarket/internal/connectors"
)

// Google's endpoints.
const (
	DefaultAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	DefaultTokenURL = "https://oauth2.googleapis.com/token" //nolint:gosec // an endpoint, not a credential
	DefaultAPIBase  = "https://gmail.googleapis.com/gmail/v1/users/me"
)

// Scopes are what a mailbox is asked to grant: read and label the mail
// (gmail.modify, which includes reading), write and send it in the user's
// name (gmail.compose, which includes sending), and who it is. The
// consent page keeps the scopes granted before (include_granted_scopes),
// so a mailbox connected with gmail.send and gmail.readonly widens its
// grant by signing in again.
var Scopes = []string{"https://www.googleapis.com/auth/gmail.modify", "https://www.googleapis.com/auth/gmail.compose", "openid", "email"}

// Provider is the OAuth app.
type Provider struct {
	ClientID     string
	ClientSecret string
	AuthBase     string
	TokenURL     string
	APIBase      string
	HTTP         *http.Client
	Now          func() time.Time
	// Pace keeps each mailbox under Gmail's quota (limits.go); the zero
	// value is Google's published limit with a margin.
	Pace Pace

	paceMu   sync.Mutex
	limiters map[string]*rate.Limiter // by address
}

// New is the provider for an OAuth client.
func New(clientID, clientSecret string) *Provider {
	return &Provider{ClientID: clientID, ClientSecret: clientSecret, AuthBase: DefaultAuthURL, TokenURL: DefaultTokenURL,
		APIBase: DefaultAPIBase, HTTP: &http.Client{Timeout: 30 * time.Second}, Now: time.Now}
}

// Name is the provider's name.
func (p *Provider) Name() string { return "gmail" }

// AuthURL is the consent page: offline access (a refresh token), consent
// forced so the token is issued again on a second sign-in.
func (p *Provider) AuthURL(state, redirectURI, loginHint string) string {
	q := url.Values{
		"client_id": {p.ClientID}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {strings.Join(Scopes, " ")}, "access_type": {"offline"}, "prompt": {"consent"},
		"include_granted_scopes": {"true"}, "state": {state},
	}
	if loginHint != "" {
		q.Set("login_hint", loginHint)
	}
	return p.AuthBase + "?" + q.Encode()
}

type tokenAnswer struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
}

func (p *Provider) token(ctx context.Context, form url.Values, secrets ...string) (tokenAnswer, error) {
	form.Set("client_id", p.ClientID)
	form.Set("client_secret", p.ClientSecret)
	var out tokenAnswer
	err := connectors.Call(ctx, p.HTTP, connectors.Request{Service: "gmail", Method: http.MethodPost, URL: p.TokenURL, Form: form,
		Secrets: append([]string{p.ClientSecret}, secrets...)}, &out)
	return out, err
}

// Exchange trades the consent's code for the refresh token and reads the
// mailbox's address.
func (p *Provider) Exchange(ctx context.Context, code, redirectURI string) (connectors.Grant, error) {
	tok, err := p.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI}}, code)
	if err != nil {
		return connectors.Grant{}, err
	}
	if tok.RefreshToken == "" {
		return connectors.Grant{}, errors.New("gmail: Google gave no refresh token; remove the app's access in the Google account and sign in again")
	}
	m := &mailbox{p: p, refresh: tok.RefreshToken, access: tok.AccessToken, expires: p.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)}
	var prof struct {
		EmailAddress string `json:"emailAddress"`
	}
	if err := m.api(ctx, http.MethodGet, "/profile", nil, nil, &prof); err != nil {
		return connectors.Grant{}, err
	}
	return connectors.Grant{Email: strings.ToLower(prof.EmailAddress), RefreshToken: tok.RefreshToken, Scopes: strings.Fields(tok.Scope)}, nil
}

// Open is a signed-in mailbox.
func (p *Provider) Open(email, refreshToken string) connectors.Mailbox {
	return &mailbox{p: p, email: email, refresh: refreshToken}
}

type mailbox struct {
	p       *Provider
	email   string
	refresh string

	mu      sync.Mutex
	access  string
	expires time.Time
}

func (m *mailbox) accessToken(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.access != "" && m.p.Now().Before(m.expires.Add(-time.Minute)) {
		return m.access, nil
	}
	var tok tokenAnswer
	err := m.p.retry(ctx, true, func() (err error) {
		tok, err = m.p.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {m.refresh}}, m.refresh)
		return err
	})
	if err != nil {
		return "", err
	}
	m.access, m.expires = tok.AccessToken, m.p.Now().Add(time.Duration(tok.ExpiresIn)*time.Second)
	return m.access, nil
}

func (m *mailbox) api(ctx context.Context, method, path string, q url.Values, body, out any) error {
	tok, err := m.accessToken(ctx)
	if err != nil {
		return err
	}
	u := strings.TrimRight(m.p.APIBase, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req := connectors.Request{Service: "gmail", Method: method, URL: u, MaxBytes: maxAnswer,
		Header: http.Header{"Authorization": {"Bearer " + tok}}, JSON: body, Secrets: []string{tok, m.refresh, m.p.ClientSecret}}
	// A write is repeated only when Gmail refused it for its rate: after a
	// 5xx the message may have gone.
	err = m.p.retry(ctx, method == http.MethodGet, func() error {
		if err := m.p.pace(ctx, m.email, method, path, q); err != nil {
			return err
		}
		return connectors.Call(ctx, m.p.HTTP, req, out)
	})
	if method == http.MethodGet && strings.HasPrefix(path, "/messages/") && unreadable(err) {
		return fmt.Errorf("%w: %w", connectors.ErrUnreadable, err)
	}
	return err
}

// Raw is the RFC 5322 message Gmail sends: plain text in UTF-8, the
// subject encoded, In-Reply-To and References for a follow-up.
func Raw(from, fromName string, msg connectors.Message) string {
	var b strings.Builder
	addr := (&mail.Address{Name: fromName, Address: from}).String()
	h := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	h("From", addr)
	h("To", msg.To)
	h("Subject", mime.QEncoding.Encode("utf-8", msg.Subject))
	h("MIME-Version", "1.0")
	h("Content-Type", `text/plain; charset="UTF-8"`)
	h("Content-Transfer-Encoding", "base64")
	if msg.InReplyTo != "" {
		h("In-Reply-To", msg.InReplyTo)
		h("References", msg.InReplyTo)
	}
	keys := make([]string, 0, len(msg.Headers))
	for k := range msg.Headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := msg.Headers[k]
		if k == "" || strings.ContainsAny(k, ": \r\n") || strings.ContainsAny(v, "\r\n") {
			continue
		}
		h(k, v)
	}
	b.WriteString("\r\n")
	body := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(msg.Body, "\n", "\r\n")))
	for len(body) > 76 {
		b.WriteString(body[:76] + "\r\n")
		body = body[76:]
	}
	b.WriteString(body + "\r\n")
	return b.String()
}

// Send sends through users.messages.send, in the thread when one is given.
func (m *mailbox) Send(ctx context.Context, msg connectors.Message) (connectors.Sent, error) {
	body := map[string]any{"raw": base64.RawURLEncoding.EncodeToString([]byte(Raw(m.email, msg.FromName, msg)))}
	if msg.ThreadOf != "" {
		body["threadId"] = msg.ThreadOf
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

func (m *mailbox) historyID(ctx context.Context) (string, error) {
	var prof struct {
		HistoryID string `json:"historyId"`
	}
	err := m.api(ctx, http.MethodGet, "/profile", nil, nil, &prof)
	return prof.HistoryID, err
}

// Replies reads the inbox messages added since the cursor (a history id).
// An empty cursor, or one Gmail no longer keeps (404), starts from now.
func (m *mailbox) Replies(ctx context.Context, cursor string) ([]connectors.Incoming, string, error) {
	if cursor == "" {
		id, err := m.historyID(ctx)
		return nil, id, err
	}
	var ids []string
	next, page := cursor, ""
	for {
		q := url.Values{"startHistoryId": {cursor}, "historyTypes": {"messageAdded"}, "labelId": {"INBOX"}}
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
			id, err := m.historyID(ctx)
			return nil, id, err
		}
		if err != nil {
			return nil, cursor, err
		}
		for _, h := range out.History {
			for _, a := range h.MessagesAdded {
				if !has(a.Message.LabelIDs, "SENT") {
					ids = append(ids, a.Message.ID)
				}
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
	var res []connectors.Incoming
	for _, id := range ids {
		in, err := m.message(ctx, id)
		if err != nil {
			return res, cursor, err
		}
		res = append(res, in)
	}
	return res, next, nil
}

func has(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func (m *mailbox) message(ctx context.Context, id string) (connectors.Incoming, error) {
	var out struct {
		ID           string `json:"id"`
		ThreadID     string `json:"threadId"`
		Snippet      string `json:"snippet"`
		InternalDate string `json:"internalDate"`
		Payload      struct {
			Headers []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"headers"`
		} `json:"payload"`
	}
	q := url.Values{"format": {"metadata"}, "metadataHeaders": {"From", "Subject", "Auto-Submitted"}}
	if err := m.api(ctx, http.MethodGet, "/messages/"+url.PathEscape(id), q, nil, &out); err != nil {
		return connectors.Incoming{}, err
	}
	in := connectors.Incoming{ID: out.ID, ThreadID: out.ThreadID, Snippet: out.Snippet}
	for _, h := range out.Payload.Headers {
		switch strings.ToLower(h.Name) {
		case "from":
			in.From = h.Value
		case "subject":
			in.Subject = h.Value
		case "auto-submitted":
			in.AutoSubmitted = h.Value
		}
	}
	if ms, err := strconv.ParseInt(out.InternalDate, 10, 64); err == nil {
		in.At = time.UnixMilli(ms).UTC().Format(time.RFC3339)
	}
	return in, nil
}

// Health reads the profile: a revoked or expired grant fails here.
func (m *mailbox) Health(ctx context.Context) error {
	_, err := m.historyID(ctx)
	return err
}
