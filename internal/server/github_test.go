package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/pkg/platform/access"
)

func TestGitHubIdentityAndSecretRefusal(t *testing.T) {
	fail := false
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(500)
			_, _ = w.Write([]byte("private-token secret cookie"))
			return
		}
		if r.Header.Get("Authorization") != "Bearer private-token" {
			t.Error("missing token")
		}
		switch r.URL.Path {
		case "/user":
			writeJSON(w, 200, map[string]string{"login": "Alice"})
		case "/user/emails":
			writeJSON(w, 200, []any{map[string]any{"email": "Alice@Example.com", "verified": true}, map[string]any{"email": "fake@evil.com", "verified": false}})
		}
	}))
	defer provider.Close()
	s := New(Config{GitHubAPIURL: provider.URL}, nil)
	got, err := s.githubIdentity(context.Background(), persistedSession{Token: "private-token", Created: time.Now()})
	if err != nil || got.Principal != "github:alice" || len(got.Emails) != 1 || got.Emails[0] != "alice@example.com" {
		t.Fatalf("%+v %v", got, err)
	}
	fail = true
	_, err = s.githubIdentity(context.Background(), persistedSession{Token: "private-token"})
	if err == nil {
		t.Fatal("provider failure accepted")
	}
	for _, secret := range []string{"private-token", "secret", "cookie"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatal("secret in error")
		}
	}
}

func TestGitHubRefreshSingleUse(t *testing.T) {
	calls := 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.ParseForm() != nil || r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "refresh-old" {
			t.Error("invalid renewal")
		}
		writeJSON(w, 200, map[string]any{"access_token": "new-token", "token_type": "Bearer", "refresh_token": "refresh-new", "expires_in": 3600})
	}))
	defer provider.Close()
	s := New(Config{GitHubClientID: "id", GitHubClientSecret: "secret", GitHubTokenURL: provider.URL}, nil)
	id := s.auth.putSession(persistedSession{Principal: "github:alice", Token: "old-token", Refresh: "refresh-old", TokenExpiry: time.Now().Add(-time.Minute), Created: time.Now()})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			session, ok := s.refreshSession(context.Background(), id)
			if !ok || session.Token != "new-token" || session.Refresh != "refresh-new" {
				t.Error("renewal failed")
			}
		})
	}
	wg.Wait()
	if calls != 1 {
		t.Fatalf("single-use refresh exchanged %d times", calls)
	}
}

func TestGitHubPublicOrganizationAdmission(t *testing.T) {
	f := salestest.New(t)
	if err := f.Store.SetPolicy("root", access.Policy{Bindings: []access.Binding{{Role: "viewer", Groups: []string{"github-org:acme"}}}}); err != nil {
		t.Fatal(err)
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer visitor-token" {
			t.Error("organization lookup must use visitor token")
		}
		if r.URL.Path == "/orgs/acme/public_members/alice" {
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(404)
	}))
	defer provider.Close()
	s := New(Config{GitHubAPIURL: provider.URL}, f.Svc)
	identity := persistedSession{Principal: "github:alice", Token: "visitor-token"}
	if err := s.githubGroups(context.Background(), &identity); err != nil || !s.admitted(identity) {
		t.Fatalf("public member refused: %+v %v", identity, err)
	}
	identity.Principal = "github:outsider"
	identity.Groups = nil
	if err := s.githubGroups(context.Background(), &identity); err != nil || s.admitted(identity) {
		t.Fatalf("nonmember admitted: %+v %v", identity, err)
	}
}
