package server_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/server"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// reply is the part of a response the tests check, taken after the body is
// read and closed.
type reply struct {
	StatusCode int
	Header     http.Header
}

func replyOf(resp *http.Response) reply {
	return reply{StatusCode: resp.StatusCode, Header: resp.Header}
}

func TestClickAndConfirmRoutes(t *testing.T) {
	f := salestest.New(t)
	secret := []byte(strings.Repeat("k", 40))
	f.Svc.Campaigns = service.CampaignDeps{UnsubscribeSecret: secret, PublicURL: "https://aemarket.test"}
	srv := httptest.NewServer(server.New(server.Config{PublicURL: "https://aemarket.test"}, f.Svc).Handler())
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, path string) (reply, string) {
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return replyOf(resp), string(b)
	}

	tok, _ := mailsend.SignFields(secret, "c1", "c1", "key", "https://cozystack.io/blog/")
	if resp, _ := do("GET", "/c?t="+url.QueryEscape(tok)); resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "https://cozystack.io/blog/" {
		t.Fatalf("redirect: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp, _ := do("GET", "/c?t=forged"); resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Location") != "" {
		t.Fatalf("no open redirect: %d", resp.StatusCode)
	}

	at := "2026-12-01T10:00:00Z"
	p := model.Person{ID: "p1", Name: "Fay", Email: "fay@example.org", Consent: &model.Consent{Source: "form:news", At: at},
		PendingConsent: &model.Consent{Source: "form:news", At: at, Marketing: true, FormID: "f1", FormVersion: "abc"}}
	if err := f.Store.Apply("tim", "seed", store.Change{People: []model.Person{p}}); err != nil {
		t.Fatal(err)
	}
	ctok, _ := mailsend.SignFields(secret, "k1", "p1", at)
	q := "/confirm?t=" + url.QueryEscape(ctok)
	if resp, body := do("GET", q); resp.StatusCode != http.StatusOK || !strings.Contains(body, "Confirm my subscription") {
		t.Fatalf("the page asks: %d %s", resp.StatusCode, body)
	}
	if f.Store.Data().People[0].MarketingConsent() {
		t.Fatal("opening the link changes nothing")
	}
	if resp, body := do("POST", q); resp.StatusCode != http.StatusOK || !strings.Contains(body, "Your subscription is confirmed") {
		t.Fatalf("confirm: %d %s", resp.StatusCode, body)
	}
	got := f.Store.Data().People[0]
	if !got.MarketingConsent() || got.Consent.ConfirmIP != "127.0.0.1" || got.Consent.FormVersion != "abc" {
		t.Fatalf("recorded: %+v", got.Consent)
	}
	if resp, _ := do("POST", "/confirm?t=forged"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("forged: %d", resp.StatusCode)
	}
	// The page speaks the form's language; a broken link the link's.
	fr := model.Form{ID: "f2", Slug: "lettre", Title: "Lettre", Language: "fr"}
	at2 := "2026-12-02T10:00:00Z"
	p2 := model.Person{ID: "p2", Name: "Léa", Email: "lea@example.fr",
		PendingConsent: &model.Consent{Source: "form:lettre", At: at2, Marketing: true, FormID: "f2", FormVersion: "v"}}
	if err := f.Store.Apply("tim", "seed fr", store.Change{People: []model.Person{p2}, CRM: store.CRMChange{Forms: []model.Form{fr}}}); err != nil {
		t.Fatal(err)
	}
	ftok, _ := mailsend.SignFields(secret, "k1", "p2", at2)
	if _, body := do("GET", "/confirm?t="+url.QueryEscape(ftok)); !strings.Contains(body, `<html lang="fr">`) || !strings.Contains(body, ">Confirmer mon abonnement</button>") {
		t.Fatalf("the French form's page: %s", body)
	}
	if _, body := do("GET", "/confirm?t=forged&lang=de"); !strings.Contains(body, "Dieser Link funktioniert nicht") {
		t.Fatalf("a broken link in German: %s", body)
	}
}
