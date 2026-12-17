package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
)

const (
	clientSecret = "gmail-client-s3cr3t"
	refresh      = "1//refresh-s3cr3t"
	access       = "ya29.access-s3cr3t"
)

type fakeGoogle struct {
	t        *testing.T
	sent     []map[string]any
	history  func(w http.ResponseWriter, r *http.Request)
	tokenErr bool
	refreshN int
}

func newFake(t *testing.T) (*fakeGoogle, *Provider) {
	g := &fakeGoogle{t: t}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			_ = r.ParseForm()
			if r.Form.Get("client_secret") != clientSecret {
				t.Errorf("the client secret goes in the form")
			}
			if g.tokenErr {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"Token has been expired or revoked: `+refresh+`"}`)
				return
			}
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				if r.Form.Get("code") != "the-code" || r.Form.Get("redirect_uri") != "https://aeman/cb" {
					t.Errorf("exchange form %v", r.Form)
				}
				_, _ = io.WriteString(w, `{"access_token":"`+access+`","refresh_token":"`+refresh+`","expires_in":3600}`)
			case "refresh_token":
				g.refreshN++
				if r.Form.Get("refresh_token") != refresh {
					t.Errorf("refresh form %v", r.Form)
				}
				_, _ = io.WriteString(w, `{"access_token":"`+access+`","expires_in":3600}`)
			}
			return
		case r.Header.Get("Authorization") != "Bearer "+access:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"bad token"}}`)
			return
		}
		switch r.URL.Path {
		case "/me/profile":
			_, _ = io.WriteString(w, `{"emailAddress":"Tim@Aenix.io","historyId":"100"}`)
		case "/me/messages/send":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			g.sent = append(g.sent, body)
			_, _ = io.WriteString(w, `{"id":"m1","threadId":"t1"}`)
		case "/me/history":
			g.history(w, r)
		case "/me/messages/m2":
			if r.URL.Query().Get("format") != "metadata" {
				t.Errorf("metadata only")
			}
			_, _ = io.WriteString(w, `{"id":"m2","threadId":"t1","snippet":"Sounds good","internalDate":"1764583200000","payload":{"headers":[{"name":"From","value":"Ann <ann@acme.com>"},{"name":"Subject","value":"Re: Acme"}]}}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	p := New("client-id", clientSecret)
	p.AuthBase, p.TokenURL, p.APIBase = srv.URL+"/auth", srv.URL+"/token", srv.URL+"/me"
	return g, p
}

func TestAuthURL(t *testing.T) {
	p := New("client-id", clientSecret)
	u, _ := url.Parse(p.AuthURL("st4te", "https://aeman/cb", "tim@aenix.io"))
	q := u.Query()
	if q.Get("access_type") != "offline" || q.Get("prompt") != "consent" || q.Get("state") != "st4te" ||
		!strings.Contains(q.Get("scope"), "gmail.modify") || !strings.Contains(q.Get("scope"), "gmail.compose") || q.Get("include_granted_scopes") != "true" || q.Get("login_hint") != "tim@aenix.io" {
		t.Fatalf("%v", q)
	}
	if strings.Contains(u.String(), clientSecret) {
		t.Fatal("the consent URL never carries the secret")
	}
}

func TestExchangeSendAndReplies(t *testing.T) {
	g, p := newFake(t)
	grant, err := p.Exchange(context.Background(), "the-code", "https://aeman/cb")
	if err != nil || grant.Email != "tim@aenix.io" || grant.RefreshToken != refresh {
		t.Fatalf("%+v %v", grant, err)
	}
	m := p.Open(grant.Email, grant.RefreshToken)
	sent, err := m.Send(context.Background(), connectors.Message{FromName: "Tim Tukaev", To: "ann@acme.com", Subject: "Acme и Cozystack", Body: "Hi Ann,\nhello", ThreadOf: "t0", InReplyTo: "<x@mail>"})
	if err != nil || sent.ThreadID != "t1" {
		t.Fatalf("%+v %v", sent, err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(g.sent[0]["raw"].(string))
	if g.sent[0]["threadId"] != "t0" || !strings.Contains(string(raw), "To: ann@acme.com") || !strings.Contains(string(raw), "In-Reply-To: <x@mail>") ||
		!strings.Contains(string(raw), "=?utf-8?q?") || !strings.Contains(string(raw), `From: "Tim Tukaev" <tim@aenix.io>`) {
		t.Fatalf("raw:\n%s", raw)
	}

	_, cur, err := m.Replies(context.Background(), "")
	if err != nil || cur != "100" {
		t.Fatalf("an empty cursor starts from now: %q %v", cur, err)
	}
	g.history = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("startHistoryId") != "100" {
			t.Errorf("%v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"history":[{"messagesAdded":[{"message":{"id":"m2","labelIds":["INBOX"]}},{"message":{"id":"m3","labelIds":["SENT"]}}]}],"historyId":"120"}`)
	}
	got, cur, err := m.Replies(context.Background(), "100")
	if err != nil || cur != "120" || len(got) != 1 || got[0].From != "Ann <ann@acme.com>" || got[0].ThreadID != "t1" || got[0].At != "2025-12-01T10:00:00Z" {
		t.Fatalf("%+v %q %v", got, cur, err)
	}
	g.history = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }
	_, cur, err = m.Replies(context.Background(), "5")
	if err != nil || cur != "100" {
		t.Fatalf("a cursor Gmail no longer keeps starts from now: %q %v", cur, err)
	}
	if g.refreshN != 1 {
		t.Fatalf("the access token is reused until it expires: %d refreshes", g.refreshN)
	}
	if err := m.Health(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestNoSecretInErrors(t *testing.T) {
	g, p := newFake(t)
	g.tokenErr = true
	m := p.Open("tim@aenix.io", refresh)
	err := m.Health(context.Background())
	if err == nil {
		t.Fatal("a revoked grant fails the health check")
	}
	for _, s := range []string{refresh, clientSecret, access} {
		if strings.Contains(err.Error(), s) {
			t.Fatalf("the error quotes a secret: %v", err)
		}
	}
	if !strings.Contains(err.Error(), "expired or revoked") {
		t.Fatalf("but says what happened: %v", err)
	}
	p.TokenURL = "http://127.0.0.1:1/" + clientSecret
	p.HTTP = &http.Client{Timeout: time.Second}
	if _, err := p.Exchange(context.Background(), "the-code", "x"); err == nil || strings.Contains(err.Error(), clientSecret) {
		t.Fatalf("%v", err)
	}
}
