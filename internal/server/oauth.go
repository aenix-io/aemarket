package server

// Adapted from aeman's MCP OAuth server: capped registration, PKCE S256,
// single-use codes and browser-bound consent for remote redirect targets.
import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

const maxClients = 512
const consentCookie = "aemarket_mcp_consent"

type oauthClient struct {
	RedirectURIs []string `json:"redirect_uris"`
}
type oauthGrant struct {
	Client, Redirect, Challenge, State string
	Identity                           persistedSession
	Expires                            time.Time
	Browser                            string
}
type oauthServer struct {
	mu            sync.Mutex
	clients       map[string]oauthClient
	codes         map[string]oauthGrant
	consent       map[string]oauthGrant
	path          string
	window        time.Time
	registrations int
}

func newOAuth(cfg Config) *oauthServer {
	o := &oauthServer{clients: map[string]oauthClient{}, codes: map[string]oauthGrant{}, consent: map[string]oauthGrant{}}
	if cfg.SessionFile != "" {
		o.path = cfg.SessionFile + ".clients"
		if raw, err := os.ReadFile(o.path); err == nil {
			var clients map[string]oauthClient
			if json.Unmarshal(raw, &clients) == nil && len(clients) <= maxClients {
				o.clients = clients
			}
		}
	}
	return o
}
func (o *oauthServer) saveLocked() error {
	if o.path == "" {
		return nil
	}
	raw, err := json.Marshal(o.clients)
	if err != nil {
		return errors.New("client persistence failed")
	}
	if os.WriteFile(o.path+".tmp", raw, 0600) != nil || os.Rename(o.path+".tmp", o.path) != nil {
		return errors.New("client persistence failed")
	}
	return nil
}
func (s *Server) registerOAuth(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.oauthMetadata)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", s.resourceMetadata)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", s.resourceMetadata)
	mux.HandleFunc("POST /oauth/register", s.oauthRegister)
	mux.HandleFunc("GET /oauth/authorize", s.oauthAuthorize)
	mux.HandleFunc("POST /oauth/token", s.oauthToken)
	mux.HandleFunc("POST /oauth/consent", s.oauthConsent)
}

// issuer is the public origin; in a loopback dev run without one it is the
// address the request came to, so a local MCP client gets absolute URLs.
func (s *Server) issuer(r *http.Request) string {
	if base := strings.TrimRight(s.cfg.PublicURL, "/"); base != "" {
		return base
	}
	return "http://" + r.Host
}
func (s *Server) oauthMetadata(w http.ResponseWriter, r *http.Request) {
	base := s.issuer(r)
	writeJSON(w, 200, map[string]any{"issuer": base, "authorization_endpoint": base + "/oauth/authorize", "token_endpoint": base + "/oauth/token", "registration_endpoint": base + "/oauth/register", "response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code"}, "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"}})
}
func (s *Server) resourceMetadata(w http.ResponseWriter, r *http.Request) {
	base := s.issuer(r)
	writeJSON(w, 200, map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base}, "bearer_methods_supported": []string{"header"}})
}
func loopbackRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
}
func validRedirect(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && u.User == nil && u.Fragment == "" && (u.Scheme == "https" || (u.Scheme == "http" && loopbackRedirect(raw)))
}
func (s *Server) oauthRegister(w http.ResponseWriter, r *http.Request) {
	var in oauthClient
	if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > 10 {
		api.WriteProblem(w, 400, "invalid_client_metadata", "invalid redirect URIs")
		return
	}
	for _, uri := range in.RedirectURIs {
		if !validRedirect(uri) {
			api.WriteProblem(w, 400, "invalid_redirect_uri", "invalid redirect URI")
			return
		}
	}
	o := s.oauth
	o.mu.Lock()
	defer o.mu.Unlock()
	if time.Since(o.window) > time.Minute {
		o.window = time.Now()
		o.registrations = 0
	}
	o.registrations++
	if len(o.clients) >= maxClients || o.registrations > 30 {
		api.WriteProblem(w, 429, "registration_limit", "client registry limit reached")
		return
	}
	id := randToken()
	o.clients[id] = in
	if o.saveLocked() != nil {
		delete(o.clients, id)
		api.WriteProblem(w, 500, "registration_failed", "could not persist client")
		return
	}
	writeJSON(w, 201, map[string]any{"client_id": id, "redirect_uris": in.RedirectURIs, "token_endpoint_auth_method": "none", "grant_types": []string{"authorization_code"}, "response_types": []string{"code"}})
}
func (s *Server) authorizeIdentity(r *http.Request) (persistedSession, bool) {
	if s.cfg.DevLogin != "" {
		return persistedSession{Principal: "dev:" + s.cfg.DevLogin, Created: time.Now()}, true
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return persistedSession{}, false
	}
	session, ok := s.refreshSession(r.Context(), c.Value)
	return session, ok && s.admitted(session)
}
func (s *Server) oauthAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, redirect := q.Get("client_id"), q.Get("redirect_uri")
	o := s.oauth
	o.mu.Lock()
	client, ok := o.clients[id]
	o.mu.Unlock()
	if !ok || !slices.Contains(client.RedirectURIs, redirect) {
		api.WriteProblem(w, 400, "invalid_request", "unregistered redirect URI")
		return
	}
	challenge, err := base64.RawURLEncoding.DecodeString(q.Get("code_challenge"))
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || err != nil || len(challenge) != 32 {
		api.WriteProblem(w, 400, "invalid_request", "authorization code with PKCE S256 required")
		return
	}
	if resource := q.Get("resource"); resource != "" && resource != strings.TrimRight(s.cfg.PublicURL, "/")+"/mcp" {
		api.WriteProblem(w, 400, "invalid_target", "unknown resource")
		return
	}
	identity, ok := s.authorizeIdentity(r)
	if !ok {
		http.Redirect(w, r, "/auth/login?return="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	grant := oauthGrant{Client: id, Redirect: redirect, Challenge: q.Get("code_challenge"), State: q.Get("state"), Identity: identity, Expires: time.Now().Add(5 * time.Minute)}
	if loopbackRedirect(redirect) {
		s.issueCode(w, r, grant)
		return
	}
	key := randToken()
	grant.Browser = randToken()
	o.mu.Lock()
	o.pruneLocked()
	if len(o.consent) >= 1024 {
		o.mu.Unlock()
		api.WriteProblem(w, 429, "busy", "too many authorization requests")
		return
	}
	o.consent[key] = grant
	o.mu.Unlock()
	s.auth.cookie(w, consentCookie, grant.Browser, 300)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'self'; frame-ancestors 'none'")
	_ = consentPage.Execute(w, map[string]string{"Key": key, "Redirect": redirect, "Client": id})
}

func (o *oauthServer) pruneLocked() {
	for k, v := range o.codes {
		if time.Now().After(v.Expires) {
			delete(o.codes, k)
		}
	}
	for k, v := range o.consent {
		if time.Now().After(v.Expires) {
			delete(o.consent, k)
		}
	}
}
func (s *Server) issueCode(w http.ResponseWriter, r *http.Request, g oauthGrant) {
	code := randToken()
	o := s.oauth
	o.mu.Lock()
	o.pruneLocked()
	if len(o.codes) >= 1024 {
		o.mu.Unlock()
		api.WriteProblem(w, 429, "busy", "too many authorization requests")
		return
	}
	o.codes[code] = g
	o.mu.Unlock()
	u, err := url.Parse(g.Redirect)
	if err != nil {
		api.WriteProblem(w, 400, "invalid_request", "invalid redirect")
		return
	}
	q := u.Query()
	q.Set("code", code)
	q.Set("state", g.State)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}
func (s *Server) oauthConsent(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		api.WriteProblem(w, 403, "originRefused", "origin refused")
		return
	}
	if r.ParseForm() != nil {
		api.WriteProblem(w, 400, "invalid_request", "invalid consent")
		return
	}
	key := r.Form.Get("request")
	s.oauth.mu.Lock()
	g, ok := s.oauth.consent[key]
	delete(s.oauth.consent, key)
	s.oauth.mu.Unlock()
	cookie, err := r.Cookie(consentCookie)
	identity, signed := s.authorizeIdentity(r)
	if !ok || err != nil || cookie.Value != g.Browser || time.Now().After(g.Expires) || !signed || identity.Principal != g.Identity.Principal {
		api.WriteProblem(w, 400, "invalid_request", "invalid consent")
		return
	}
	s.auth.cookie(w, consentCookie, "", -1)
	if r.Form.Get("decision") != "allow" {
		api.WriteProblem(w, 403, "access_denied", "authorization denied")
		return
	}
	s.issueCode(w, r, g)
}
func validVerifier(v string) bool {
	if len(v) < 43 || len(v) > 128 {
		return false
	}
	for _, c := range v {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~", c) {
			return false
		}
	}
	return true
}
func (s *Server) oauthToken(w http.ResponseWriter, r *http.Request) {
	if r.ParseForm() != nil || r.Form.Get("grant_type") != "authorization_code" {
		api.WriteProblem(w, 400, "invalid_grant", "invalid authorization grant")
		return
	}
	o := s.oauth
	o.mu.Lock()
	g, ok := o.codes[r.Form.Get("code")]
	delete(o.codes, r.Form.Get("code"))
	o.mu.Unlock()
	verifier := r.Form.Get("code_verifier")
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if !ok || time.Now().After(g.Expires) || g.Client != r.Form.Get("client_id") || g.Redirect != r.Form.Get("redirect_uri") || !validVerifier(verifier) || subtle.ConstantTimeCompare([]byte(challenge), []byte(g.Challenge)) != 1 {
		api.WriteProblem(w, 400, "invalid_grant", "invalid authorization grant")
		return
	}
	if s.cfg.DevLogin == "" && !s.admitted(g.Identity) {
		api.WriteProblem(w, 403, "access_denied", "no access")
		return
	}
	g.Identity.Bearer = true
	token := s.auth.putSession(g.Identity)
	if token == "" {
		api.WriteProblem(w, 500, "token_failed", "could not issue token")
		return
	}
	s.audit(g.Identity, model.AuditSignIn, "mcp", g.Identity.Principal)
	writeJSON(w, 200, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": int(time.Until(g.Identity.Created.Add(sessionTTL)).Seconds())})
}
func (s *Server) bearerVisitor(r *http.Request) (service.Visitor, error) {
	if s.cfg.DevLogin != "" {
		return s.visitor(r)
	}
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return service.Visitor{}, errors.New("bearer token required")
	}
	identity, ok := s.refreshSession(r.Context(), token)
	if !ok || !identity.Bearer {
		return service.Visitor{}, errors.New("invalid bearer token")
	}
	g, err := s.grant(identity)
	if err != nil {
		return service.Visitor{}, errors.New("access unavailable")
	}
	return service.Visitor{Login: g.User, CanRead: g.View, CanWrite: g.Edit, CanAdmin: g.Admin, Reviewer: g.Review}, nil
}
