package authn

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestEncryptedSessionPersistence(t *testing.T) {
	cfg := Config{SessionKey: "secret", SessionFile: t.TempDir() + "/sessions.json"}
	a := newAuth(cfg)
	id := a.putSession(persistedSession{Principal: "github:alice", Token: "private-token", Created: time.Now()})
	raw, err := os.ReadFile(cfg.SessionFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{id, "private-token", "github:alice"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("plaintext session persisted")
		}
	}
	b := newAuth(cfg)
	if restored, ok := b.session(id); !ok || restored.Principal != "github:alice" {
		t.Fatal("session lost")
	}
	b.mu.Lock()
	v := b.sessions[id]
	v.Created = time.Now().Add(-15 * 24 * time.Hour)
	b.sessions[id] = v
	b.mu.Unlock()
	if _, ok := b.session(id); ok {
		t.Fatal("expired session accepted")
	}
	cfg.SessionKey = "wrong"
	if _, ok := newAuth(cfg).session(id); ok {
		t.Fatal("wrong key accepted")
	}
}
func TestOriginCheck(t *testing.T) {
	s := newTest(Config{PublicURL: "https://market.example"})
	for _, origin := range []string{"", "https://evil.example", "https://market.example.evil"} {
		r := httptest.NewRequest("POST", "https://market.example/api/state", nil)
		r.Header.Set("Origin", origin)
		if s.SameOrigin(r) {
			t.Errorf("accepted %q", origin)
		}
	}
	r := httptest.NewRequest("POST", "https://market.example/api/state", nil)
	r.Header.Set("Origin", "https://market.example")
	if !s.SameOrigin(r) {
		t.Fatal("same origin refused")
	}
}

func TestLogoutRevokesSession(t *testing.T) {
	s := newTest(Config{PublicURL: "https://market.test"})
	id := s.auth.putSession(persistedSession{Principal: "github:alice", Created: time.Now()})
	r := httptest.NewRequest("POST", "/auth/logout", nil)
	r.Header.Set("Origin", "https://market.test")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: id})
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != 303 {
		t.Fatal(w.Code)
	}
	if _, ok := s.auth.session(id); ok {
		t.Fatal("logout kept session")
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge != -1 {
		t.Fatal("logout did not clear cookie")
	}
}
