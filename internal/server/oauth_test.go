package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/access"

	"github.com/aenix-io/aemarket/internal/salestest"
)

func TestMCPOAuthPKCE(t *testing.T) {
	s := New(Config{DevLogin: "dev", PublicURL: "https://market.test", SessionKey: "key", SessionFile: t.TempDir() + "/sessions"}, salestest.New(t).Svc)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if strings.HasPrefix(path, "/oauth/token") {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		if w := call("GET", path, ""); w.Code != 200 {
			t.Fatalf("metadata %d", w.Code)
		}
	}
	w := call("POST", "/oauth/register", `{"redirect_uris":["http://127.0.0.1:1234/callback"]}`)
	var client map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &client)
	id, _ := client["client_id"].(string)
	if w.Code != 201 || id == "" {
		t.Fatalf("registration %d %s", w.Code, w.Body.String())
	}
	verifier := strings.Repeat("a", 43)
	hash := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(hash[:])
	q := url.Values{"client_id": {id}, "redirect_uri": {"http://127.0.0.1:1234/callback"}, "response_type": {"code"}, "code_challenge_method": {"S256"}, "code_challenge": {challenge}, "state": {"client-state"}}
	w = call("GET", "/oauth/authorize?"+q.Encode(), "")
	if w.Code != 302 {
		t.Fatalf("authorize: %d %s", w.Code, w.Body.String())
	}
	target, _ := url.Parse(w.Header().Get("Location"))
	code := target.Query().Get("code")
	if code == "" || target.Query().Get("state") != "client-state" {
		t.Fatal("missing grant")
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {id}, "redirect_uri": {q.Get("redirect_uri")}, "code": {code}, "code_verifier": {verifier}}
	w = call("POST", "/oauth/token", form.Encode())
	if w.Code != 200 {
		t.Fatalf("token %d %s", w.Code, w.Body.String())
	}
	if w = call("POST", "/oauth/token", form.Encode()); w.Code != 400 {
		t.Fatal("replayed code")
	}
	q.Set("code_challenge_method", "plain")
	if w = call("GET", "/oauth/authorize?"+q.Encode(), ""); w.Code != 400 {
		t.Fatal("plain PKCE accepted")
	}
	if w = call("POST", "/oauth/register", `{"redirect_uris":["http://evil.example/callback"]}`); w.Code != 400 {
		t.Fatal("insecure remote redirect accepted")
	}
}

func TestMCPRequiresBearer(t *testing.T) {
	s := New(Config{PublicURL: "https://market.test"}, salestest.New(t).Svc)
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "not-a-bearer"})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 401 || !strings.Contains(w.Header().Get("WWW-Authenticate"), "resource_metadata") {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
}

func TestConsentBoundToBrowserAndClientPersistence(t *testing.T) {
	cfg := Config{DevLogin: "dev", PublicURL: "https://market.test", SessionKey: "key", SessionFile: t.TempDir() + "/sessions"}
	s := New(cfg, salestest.New(t).Svc)
	s.oauth.mu.Lock()
	s.oauth.clients["client"] = oauthClient{RedirectURIs: []string{"https://client.example/callback"}}
	err := s.oauth.saveLocked()
	s.oauth.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	restored := newOAuth(cfg)
	if len(restored.clients) != 1 {
		t.Fatal("registry lost on restart")
	}
	sum := sha256.Sum256([]byte(strings.Repeat("a", 43)))
	for _, mode := range []string{"allow", "wrong-browser", "deny", "expired"} {
		t.Run(mode, func(t *testing.T) {
			q := url.Values{"client_id": {"client"}, "redirect_uri": {"https://client.example/callback"}, "response_type": {"code"}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}}
			r := httptest.NewRequest("GET", "/oauth/authorize?"+q.Encode(), nil)
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != 200 || !strings.Contains(w.Body.String(), "Allow MCP access?") || w.Header().Get("Location") != "" {
				t.Fatalf("no consent: %d", w.Code)
			}
			var key string
			cookie := w.Result().Cookies()[0]
			s.oauth.mu.Lock()
			for k, g := range s.oauth.consent {
				if g.Browser == cookie.Value {
					key = k
					if mode == "expired" {
						g.Expires = time.Now().Add(-time.Minute)
						s.oauth.consent[k] = g
					}
				}
			}
			s.oauth.mu.Unlock()
			decision := "allow"
			if mode == "deny" {
				decision = "deny"
			}
			if mode == "wrong-browser" {
				cookie.Value = "different"
			}
			r = httptest.NewRequest("POST", "/oauth/consent", strings.NewReader(url.Values{"request": {key}, "decision": {decision}}.Encode()))
			r.Header.Set("Origin", cfg.PublicURL)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.AddCookie(cookie)
			w = httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			want := 400
			if mode == "allow" {
				want = 302
			}
			if mode == "deny" {
				want = 403
			}
			if w.Code != want {
				t.Fatalf("consent %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestBearerToolVerbs(t *testing.T) {
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"reader": {GitHub: "reader"}, "writer": {GitHub: "writer"}}, Bindings: []access.Binding{{Role: "viewer", Users: []string{"reader"}}, {Role: "editor", Users: []string{"writer"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	s := New(Config{PublicURL: "https://market.test"}, f.Svc)
	for _, tc := range []struct {
		user, tool string
		allowed    bool
	}{{"reader", "sales_today", true}, {"reader", "sales_log_touch", false}, {"reader", "sales_connectors", false}, {"writer", "sales_today", true}} {
		token := s.auth.putSession(persistedSession{Principal: "github:" + tc.user, Created: time.Now(), Bearer: true})
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tc.tool, "arguments": map[string]any{}}})
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(string(raw)))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		failed := strings.Contains(w.Body.String(), `"isError":true`) || strings.Contains(w.Body.String(), `"error":`)
		if w.Code != 200 || failed == tc.allowed {
			t.Errorf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
}
