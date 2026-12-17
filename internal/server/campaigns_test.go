package server_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/mailsend/snstest"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/server"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestUnsubscribeAndSESRoutes(t *testing.T) {
	f := salestest.New(t)
	secret := []byte(strings.Repeat("k", 40))
	f.Svc.Campaigns = service.CampaignDeps{UnsubscribeSecret: secret, PublicURL: "https://aemarket.test"}
	srv := httptest.NewServer(server.New(server.Config{PublicURL: "https://aemarket.test"}, f.Svc).Handler())
	defer srv.Close()
	do := func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	suppressed := func(email string) bool {
		_, ok := model.Suppressed(f.Store.Data().CRM.Suppressions, email)
		return ok
	}

	tok, _ := mailsend.UnsubscribeToken(secret, "anna@acme.com", "c1")
	q := "/u?t=" + url.QueryEscape(tok)
	if code, body := do("GET", q, ""); code != http.StatusOK || !strings.Contains(body, "<form method=\"post\">") || suppressed("anna@acme.com") {
		t.Fatalf("opening the link only asks: %d %s", code, body)
	}
	if code, body := do("POST", q, "List-Unsubscribe=One-Click"); code != http.StatusOK || body != "" || !suppressed("anna@acme.com") {
		t.Fatalf("one-click: %d %q", code, body)
	}
	if code, body := do("GET", "/u/"+tok, ""); code != http.StatusOK || !strings.Contains(body, "You are unsubscribed") {
		t.Fatalf("already done: %d %s", code, body)
	}
	tok2, _ := mailsend.UnsubscribeToken(secret, "bob@acme.com", "c1")
	if code, body := do("POST", "/u/"+tok2, ""); code != http.StatusOK || !strings.Contains(body, "You are unsubscribed") || !suppressed("bob@acme.com") {
		t.Fatalf("the page's button: %d %s", code, body)
	}
	if code, body := do("GET", "/u?t=forged", ""); code != http.StatusBadRequest || !strings.Contains(body, "does not work") {
		t.Fatalf("a forged link: %d %s", code, body)
	}
	if code, _ := do("POST", "/u?t=forged", "List-Unsubscribe=One-Click"); code != http.StatusBadRequest {
		t.Fatalf("a forged one-click: %d", code)
	}

	if code, _ := do("POST", "/hooks/ses", "{}"); code != http.StatusNotFound {
		t.Fatalf("the SES hook is off without topics: %d", code)
	}
	signer := snstest.New(t)
	const topic = "arn:aws:sns:eu-central-1:1:ses-news"
	f.Svc.Campaigns.SNS = signer.Verifier(topic)
	bounce := `{"notificationType":"Bounce","bounce":{"bounceType":"Permanent","bouncedRecipients":[{"emailAddress":"carl@acme.com"}],"timestamp":"2026-12-01T10:00:05.000Z"},
"mail":{"timestamp":"2026-12-01T10:00:00.000Z","messageId":"ses-1","source":"news@news.aenix.io"}}`
	env := signer.Sign(t, mailsend.SNSEnvelope{Type: mailsend.SNSNotification, MessageID: "n1", TopicArn: topic, Message: bounce, Timestamp: "2026-12-01T10:00:06.000Z"})
	if code, body := do("POST", "/hooks/ses", string(env)); code != http.StatusOK || !suppressed("carl@acme.com") {
		t.Fatalf("bounce: %d %s", code, body)
	}
	if code, _ := do("POST", "/hooks/ses", strings.Replace(string(env), "carl", "dave", 1)); code != http.StatusBadRequest || suppressed("dave@acme.com") {
		t.Fatalf("a forged notification: %d", code)
	}
}
