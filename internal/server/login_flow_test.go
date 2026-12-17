package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
)

func TestGitHubSignInFlowAdmissionAndNoSecretLogs(t *testing.T) {
	fail := false
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"private-token client-secret cookie-secret"}`))
			return
		}
		switch r.URL.Path {
		case "/token":
			writeJSON(w, 200, map[string]any{"access_token": "private-token", "token_type": "Bearer"})
		case "/user":
			writeJSON(w, 200, map[string]string{"login": "alice"})
		case "/user/emails":
			writeJSON(w, 200, []any{map[string]any{"email": "alice@example.com", "verified": true}})
		}
	}))
	defer provider.Close()
	var logs bytes.Buffer
	cfg := Config{PublicURL: "https://market.test", GitHubClientID: "client", GitHubClientSecret: "client-secret", GitHubAuthorizeURL: provider.URL + "/authorize", GitHubTokenURL: provider.URL + "/token", GitHubAPIURL: provider.URL, Admins: []string{"github:alice"}, Logger: slog.New(slog.NewTextHandler(&logs, nil))}
	for _, mode := range []string{"accepted", "unmapped", "wrong-state", "provider-error"} {
		t.Run(mode, func(t *testing.T) {
			c := cfg
			if mode == "unmapped" {
				c.Admins = nil
			}
			fail = mode == "provider-error"
			f := salestest.New(t)
			s := New(c, f.Svc)
			r := httptest.NewRequest("GET", "/auth/login/github", nil)
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			location, _ := url.Parse(w.Header().Get("Location"))
			if location.Query().Get("scope") != "read:user user:email" || location.Query().Get("code_challenge_method") != "S256" {
				t.Fatal("wrong provider grant")
			}
			cookies := w.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatal("missing browser state")
			}
			state := location.Query().Get("state")
			if mode == "wrong-state" {
				state = "wrong"
			}
			r = httptest.NewRequest("GET", "/auth/callback/github?code=code&state="+state, nil)
			r.AddCookie(cookies[0])
			w = httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if mode == "accepted" {
				if w.Code != 302 || len(s.auth.sessions) != 1 {
					t.Fatalf("callback %d %s", w.Code, w.Body.String())
				}
				if log := f.Store.Data().CRM.Audit; len(log) != 1 || log[0].Kind != "sign_in" || log[0].Actor != "alice" || log[0].Detail != "github:alice" || log[0].What != "github" {
					t.Fatalf("the sign-in is audited: %+v", log)
				}
				for _, cookie := range w.Result().Cookies() {
					if cookie.Name == sessionCookie && (!cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 1209600) {
						t.Fatal("unsafe session cookie")
					}
				}
			} else if w.Code < 400 || len(s.auth.sessions) != 0 {
				t.Fatalf("refusal %d", w.Code)
			}
			if log := f.Store.Data().CRM.Audit; mode == "unmapped" && (len(log) != 1 || !strings.HasPrefix(log[0].Detail, "refused:")) {
				t.Fatalf("a refused sign-in is audited: %+v", log)
			}
			for _, secret := range []string{"private-token", "client-secret", "cookie-secret", cookies[0].Value} {
				if strings.Contains(logs.String()+w.Body.String(), secret) {
					t.Fatal("secret leaked into log or error")
				}
			}
		})
	}
}
