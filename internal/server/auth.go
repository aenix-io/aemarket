package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/aenix-io/aemarket/internal/api"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

const sessionCookie = "aemarket_session"
const stateCookie = "aemarket_oauth_state"
const sessionTTL = 14 * 24 * time.Hour

type persistedSession struct {
	Bearer      bool
	Principal   string
	Emails      []string
	Groups      []string
	Token       string
	Refresh     string
	TokenExpiry time.Time
	Created     time.Time
}
type loginState struct {
	Provider, Nonce, Verifier, Return string
	Created                           time.Time
}
type authManager struct {
	cfg      Config
	mu       sync.Mutex
	sessions map[string]persistedSession
	pending  map[string]loginState
	client   *http.Client
}

func newAuth(cfg Config) *authManager {
	a := &authManager{cfg: cfg, sessions: map[string]persistedSession{}, pending: map[string]loginState{}, client: &http.Client{Timeout: 15 * time.Second}}
	if cfg.SessionKey != "" && cfg.SessionFile != "" {
		if raw, err := os.ReadFile(cfg.SessionFile); err == nil {
			if sessions, err := decryptSessions(deriveSessionKey(cfg.SessionKey), string(raw)); err == nil {
				a.sessions = sessions
			}
		}
	}
	return a
}
func randToken() string { b := make([]byte, 32); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func (a *authManager) saveLocked() error {
	if a.cfg.SessionFile == "" || a.cfg.SessionKey == "" {
		return nil
	}
	enc, err := encryptSessions(deriveSessionKey(a.cfg.SessionKey), a.sessions)
	if err != nil {
		return errors.New("session encryption failed")
	}
	if err = os.WriteFile(a.cfg.SessionFile+".tmp", []byte(enc), 0600); err != nil {
		return errors.New("session persistence failed")
	}
	if err = os.Rename(a.cfg.SessionFile+".tmp", a.cfg.SessionFile); err != nil {
		return errors.New("session persistence failed")
	}
	return nil
}
func (a *authManager) putSession(s persistedSession) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, session := range a.sessions {
		if time.Since(session.Created) >= sessionTTL {
			delete(a.sessions, id)
		}
	}
	id := randToken()
	a.sessions[id] = s
	if err := a.saveLocked(); err != nil {
		delete(a.sessions, id)
		return ""
	}
	return id
}
func (a *authManager) session(id string) (persistedSession, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[id]
	if !ok || time.Since(s.Created) >= sessionTTL {
		delete(a.sessions, id)
		return persistedSession{}, false
	}
	return s, true
}
func (a *authManager) cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func (s *Server) sameOrigin(r *http.Request) bool {
	return s.cfg.PublicURL != "" && r.Header.Get("Origin") == strings.TrimRight(s.cfg.PublicURL, "/")
}
func (s *Server) registerAuth(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/login", s.loginPage)
	mux.HandleFunc("GET /auth/login/{provider}", s.login)
	mux.HandleFunc("GET /auth/callback/{provider}", s.callback)
	mux.HandleFunc("POST /auth/logout", s.logout)
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	s.renderLogin(w, r, false)
}

func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, denied bool) {
	type button struct{ Name, URL, Mark string }
	var buttons []button
	ret := safeReturn(r.URL.Query().Get("return"))
	if s.cfg.GitHubClientID != "" {
		buttons = append(buttons, button{"GitHub", "/auth/login/github?return=" + url.QueryEscape(ret), "github"})
	}
	if s.cfg.OIDCClientID != "" {
		name := s.cfg.OIDCName
		if name == "" {
			name = "Google"
		}
		mark := ""
		if strings.TrimSuffix(s.cfg.OIDCIssuer, "/") == "https://accounts.google.com" {
			mark = "google"
		}
		buttons = append(buttons, button{name, "/auth/login/oidc?return=" + url.QueryEscape(ret), mark})
	}
	if len(buttons) == 1 && !denied {
		http.Redirect(w, r, buttons[0].URL, http.StatusFound)
		return
	}
	if len(buttons) == 0 {
		api.WriteProblem(w, 503, "notConfigured", "sign-in is not configured")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if denied {
		w.WriteHeader(http.StatusForbidden)
	}
	_ = signInPage.Execute(w, struct {
		Buttons []button
		Error   bool
	}{buttons, denied})
}
func safeReturn(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n") {
		return "/"
	}
	return p
}
func (s *Server) provider(ctx context.Context, name string) (*oauth2.Config, *oidc.Provider, error) {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.auth.client)
	redirect := strings.TrimRight(s.cfg.PublicURL, "/") + "/auth/callback/" + name
	switch name {
	case "github":
		if s.cfg.GitHubClientID == "" {
			break
		}
		auth, token := s.cfg.GitHubAuthorizeURL, s.cfg.GitHubTokenURL
		if auth == "" {
			auth = "https://github.com/login/oauth/authorize"
		}
		if token == "" {
			token = githubTokenEndpoint()
		}
		return &oauth2.Config{ClientID: s.cfg.GitHubClientID, ClientSecret: s.cfg.GitHubClientSecret, RedirectURL: redirect, Scopes: []string{"read:user", "user:email"}, Endpoint: oauth2.Endpoint{AuthURL: auth, TokenURL: token, AuthStyle: oauth2.AuthStyleInParams}}, nil, nil
	case "oidc":
		if s.cfg.OIDCClientID == "" {
			break
		}
		p, err := oidc.NewProvider(ctx, s.cfg.OIDCIssuer)
		if err != nil {
			return nil, nil, errors.New("identity provider unavailable")
		}
		return &oauth2.Config{ClientID: s.cfg.OIDCClientID, ClientSecret: s.cfg.OIDCClientSecret, RedirectURL: redirect, Scopes: []string{oidc.ScopeOpenID, "email", "profile"}, Endpoint: p.Endpoint()}, p, nil
	}
	return nil, nil, errors.New("unknown identity provider")
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("provider")
	cfg, _, err := s.provider(r.Context(), name)
	if err != nil {
		api.WriteProblem(w, 503, "providerUnavailable", "identity provider unavailable")
		return
	}
	state := randToken()
	p := loginState{Provider: name, Nonce: randToken(), Verifier: oauth2.GenerateVerifier(), Return: safeReturn(r.URL.Query().Get("return")), Created: time.Now()}
	s.auth.mu.Lock()
	for k, v := range s.auth.pending {
		if time.Since(v.Created) > 10*time.Minute {
			delete(s.auth.pending, k)
		}
	}
	if len(s.auth.pending) >= 1024 {
		s.auth.mu.Unlock()
		api.WriteProblem(w, 429, "busy", "too many sign-in attempts")
		return
	}
	s.auth.pending[state] = p
	s.auth.mu.Unlock()
	s.auth.cookie(w, stateCookie, state, 600)
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(p.Verifier), oidc.Nonce(p.Nonce)}
	if name == "oidc" && s.cfg.OIDCHostedDomain != "" {
		opts = append(opts, oauth2.SetAuthURLParam("hd", s.cfg.OIDCHostedDomain))
	}
	// The endpoint is operator-configured or discovered from the configured issuer;
	// visitor input appears only in the escaped OAuth query parameters.
	http.Redirect(w, r, cfg.AuthCodeURL(state, opts...), http.StatusFound) //nolint:gosec // G710: redirect target is the configured identity provider.
}
func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(stateCookie)
	if err != nil || state == "" || cookie.Value != state {
		api.WriteProblem(w, 400, "invalidState", "invalid sign-in state")
		return
	}
	s.auth.mu.Lock()
	p, ok := s.auth.pending[state]
	delete(s.auth.pending, state)
	s.auth.mu.Unlock()
	s.auth.cookie(w, stateCookie, "", -1)
	if !ok || time.Since(p.Created) > 10*time.Minute || p.Provider != r.PathValue("provider") {
		api.WriteProblem(w, 400, "invalidState", "invalid sign-in state")
		return
	}
	cfg, provider, err := s.provider(r.Context(), p.Provider)
	if err != nil {
		api.WriteProblem(w, 502, "providerUnavailable", "identity provider unavailable")
		return
	}
	token, err := cfg.Exchange(context.WithValue(r.Context(), oauth2.HTTPClient, s.auth.client), r.URL.Query().Get("code"), oauth2.VerifierOption(p.Verifier))
	if err != nil {
		api.WriteProblem(w, 502, "signInFailed", "sign-in failed")
		return
	}
	session, err := s.identify(r.Context(), p, provider, token)
	if err != nil {
		api.WriteProblem(w, 403, "signInRefused", "sign-in refused")
		return
	}
	if !s.admitted(session) {
		s.audit(session, model.AuditSignIn, p.Provider, "refused: "+session.Principal)
		s.renderLogin(w, r, true)
		return
	}
	id := s.auth.putSession(session)
	if id == "" {
		api.WriteProblem(w, 500, "sessionFailed", "could not save session")
		return
	}
	s.audit(session, model.AuditSignIn, p.Provider, session.Principal)
	s.auth.cookie(w, sessionCookie, id, int(sessionTTL/time.Second))
	http.Redirect(w, r, p.Return, http.StatusFound)
}
func (s *Server) identify(ctx context.Context, p loginState, provider *oidc.Provider, token *oauth2.Token) (persistedSession, error) {
	session := persistedSession{Token: token.AccessToken, Refresh: token.RefreshToken, TokenExpiry: token.Expiry, Created: time.Now()}
	if p.Provider == "github" {
		return s.githubIdentity(ctx, session)
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := provider.Verifier(&oidc.Config{ClientID: s.cfg.OIDCClientID}).Verify(ctx, raw)
	if err != nil {
		return session, errors.New("invalid identity")
	}
	var claims struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
		HD       string `json:"hd"`
	}
	if err = id.Claims(&claims); err != nil || id.Nonce != p.Nonce || !claims.Verified || !strings.Contains(claims.Email, "@") || (s.cfg.OIDCHostedDomain != "" && claims.HD != s.cfg.OIDCHostedDomain) {
		return session, errors.New("invalid identity")
	}
	email := strings.ToLower(claims.Email)
	session.Principal = "oidc:" + email
	session.Emails = []string{email}
	return session, nil
}
func (s *Server) githubJSON(ctx context.Context, token, path string, out any) error {
	base := s.cfg.GitHubAPIURL
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+path, nil)
	if err != nil {
		return errors.New("identity lookup failed")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := s.auth.client.Do(req)
	if err != nil {
		return errors.New("identity lookup failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(out) != nil {
		return errors.New("identity lookup failed")
	}
	return nil
}
func (s *Server) githubIdentity(ctx context.Context, session persistedSession) (persistedSession, error) {
	var user struct {
		Login string `json:"login"`
	}
	if err := s.githubJSON(ctx, session.Token, "/user", &user); err != nil || user.Login == "" {
		return session, errors.New("identity lookup failed")
	}
	var emails []struct {
		Email    string `json:"email"`
		Verified bool   `json:"verified"`
	}
	if err := s.githubJSON(ctx, session.Token, "/user/emails", &emails); err != nil {
		return session, err
	}
	session.Principal = "github:" + strings.ToLower(user.Login)
	if err := s.githubGroups(ctx, &session); err != nil {
		return session, err
	}
	for _, e := range emails {
		if e.Verified {
			session.Emails = append(session.Emails, strings.ToLower(e.Email))
		}
	}
	return session, nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		api.WriteProblem(w, 403, "originRefused", "origin refused")
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.auth.mu.Lock()
		if session, ok := s.auth.sessions[c.Value]; ok {
			defer s.audit(session, model.AuditSignOut, "", session.Principal)
		}
		delete(s.auth.sessions, c.Value)
		_ = s.auth.saveLocked()
		s.auth.mu.Unlock()
	}
	s.auth.cookie(w, sessionCookie, "", -1)
	http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
}

// audit records a sign-in or a sign-out by the user the session resolves
// to (its principal when the policy does not know it); a failure to write
// it is logged, and the sign-in goes on.
func (s *Server) audit(session persistedSession, kind model.AuditKind, provider, detail string) {
	if s.svc == nil {
		return // a server without the sales service (some tests)
	}
	actor := session.Principal
	if g, err := s.grant(session); err == nil && g.User != "" {
		actor = g.User
	}
	if _, err := s.svc.RecordAudit(actor, kind, provider, 0, detail); err != nil {
		s.cfg.Logger.Warn("audit", "kind", kind, "actor", actor, "err", err)
	}
}

// refreshSession serializes GitHub's single-use refresh token exchange.
func (s *Server) refreshSession(ctx context.Context, id string) (persistedSession, bool) {
	a := s.auth
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[id]
	if !ok || time.Since(session.Created) >= sessionTTL {
		return persistedSession{}, false
	}
	if !strings.HasPrefix(session.Principal, "github:") || session.TokenExpiry.IsZero() || time.Until(session.TokenExpiry) > time.Minute {
		return session, true
	}
	if session.Refresh == "" {
		delete(a.sessions, id)
		_ = a.saveLocked()
		return persistedSession{}, false
	}
	cfg, _, err := s.provider(ctx, "github")
	if err != nil {
		return persistedSession{}, false
	}
	old := &oauth2.Token{AccessToken: session.Token, RefreshToken: session.Refresh, Expiry: time.Now().Add(-time.Second)}
	token, err := cfg.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, s.auth.client), old).Token()
	if err != nil {
		delete(a.sessions, id)
		_ = a.saveLocked()
		return persistedSession{}, false
	}
	session.Token, session.Refresh, session.TokenExpiry = token.AccessToken, token.RefreshToken, token.Expiry
	a.sessions[id] = session
	if err = a.saveLocked(); err != nil {
		return persistedSession{}, false
	}
	return session, true
}

func (s *Server) githubGroups(ctx context.Context, session *persistedSession) error {
	if s.svc == nil {
		return nil
	}
	policy, err := s.svc.AccessPolicy()
	if err != nil {
		return errors.New("access unavailable")
	}
	checked := map[string]bool{}
	for _, binding := range policy.Bindings {
		for _, group := range binding.Groups {
			if !strings.HasPrefix(group, "github-org:") || checked[group] {
				continue
			}
			checked[group] = true
			org := strings.TrimPrefix(group, "github-org:")
			var membership struct {
				State string `json:"state"`
			}
			if s.githubJSON(ctx, session.Token, "/user/memberships/orgs/"+url.PathEscape(org), &membership) == nil && membership.State == "active" {
				session.Groups = append(session.Groups, group)
			} else if s.githubPublicMember(ctx, session.Token, org, strings.TrimPrefix(session.Principal, "github:")) {
				session.Groups = append(session.Groups, group)
			}
		}
	}
	return nil
}

func githubTokenEndpoint() string { return "https://github.com/login/oauth/access_token" }

func (s *Server) githubPublicMember(ctx context.Context, token, org, login string) bool {
	base := s.cfg.GitHubAPIURL
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/orgs/"+url.PathEscape(org)+"/public_members/"+url.PathEscape(login), nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.auth.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusNoContent
}
