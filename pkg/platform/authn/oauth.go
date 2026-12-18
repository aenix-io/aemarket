package authn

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

	"github.com/aenix-io/aemarket/pkg/platform/problem"
)

const maxClients = 512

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
	now           func() time.Time
}

func newOAuth(cfg Config) *oauthServer {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	o := &oauthServer{clients: map[string]oauthClient{}, codes: map[string]oauthGrant{}, consent: map[string]oauthGrant{}, now: cfg.Now}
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
func (gate *Gate) registerOAuth(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", gate.oauthMetadata)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", gate.resourceMetadata)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", gate.resourceMetadata)
	mux.HandleFunc("POST /oauth/register", gate.oauthRegister)
	mux.HandleFunc("GET /oauth/authorize", gate.oauthAuthorize)
	mux.HandleFunc("POST /oauth/token", gate.oauthToken)
	mux.HandleFunc("POST /oauth/consent", gate.oauthConsent)
}

// issuer is the public origin; in a loopback dev run without one it is the
// address the request came to, so a local MCP client gets absolute URLs.
func (gate *Gate) issuer(r *http.Request) string {
	if base := strings.TrimRight(gate.cfg.PublicURL, "/"); base != "" {
		return base
	}
	return "http://" + r.Host
}
func (gate *Gate) oauthMetadata(w http.ResponseWriter, r *http.Request) {
	base := gate.issuer(r)
	problem.JSON(w, 200, map[string]any{"issuer": base, "authorization_endpoint": base + "/oauth/authorize", "token_endpoint": base + "/oauth/token", "registration_endpoint": base + "/oauth/register", "response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code"}, "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"}})
}
func (gate *Gate) resourceMetadata(w http.ResponseWriter, r *http.Request) {
	base := gate.issuer(r)
	problem.JSON(w, 200, map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base}, "bearer_methods_supported": []string{"header"}})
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
func (gate *Gate) oauthRegister(w http.ResponseWriter, r *http.Request) {
	var in oauthClient
	if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > 10 {
		fail(w, 400, "invalid_client_metadata", "invalid redirect URIs")
		return
	}
	for _, uri := range in.RedirectURIs {
		if !validRedirect(uri) {
			fail(w, 400, "invalid_redirect_uri", "invalid redirect URI")
			return
		}
	}
	o := gate.oauth
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.now().Sub(o.window) > time.Minute {
		o.window = o.now()
		o.registrations = 0
	}
	o.registrations++
	if len(o.clients) >= maxClients || o.registrations > 30 {
		fail(w, 429, "registration_limit", "client registry limit reached")
		return
	}
	id := randToken()
	o.clients[id] = in
	if o.saveLocked() != nil {
		delete(o.clients, id)
		fail(w, 500, "registration_failed", "could not persist client")
		return
	}
	problem.JSON(w, 201, map[string]any{"client_id": id, "redirect_uris": in.RedirectURIs, "token_endpoint_auth_method": "none", "grant_types": []string{"authorization_code"}, "response_types": []string{"code"}})
}
func (gate *Gate) authorizeIdentity(r *http.Request) (persistedSession, bool) {
	if gate.cfg.DevLogin != "" {
		return persistedSession{Principal: "dev:" + gate.cfg.DevLogin, Created: gate.cfg.Now()}, true
	}
	c, err := r.Cookie(gate.sessionCookie())
	if err != nil {
		return persistedSession{}, false
	}
	session, ok := gate.refreshSession(r.Context(), c.Value)
	return session, ok && gate.admitted(session)
}
func (gate *Gate) oauthAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, redirect := q.Get("client_id"), q.Get("redirect_uri")
	o := gate.oauth
	o.mu.Lock()
	client, ok := o.clients[id]
	o.mu.Unlock()
	if !ok || !slices.Contains(client.RedirectURIs, redirect) {
		fail(w, 400, "invalid_request", "unregistered redirect URI")
		return
	}
	challenge, err := base64.RawURLEncoding.DecodeString(q.Get("code_challenge"))
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || err != nil || len(challenge) != 32 {
		fail(w, 400, "invalid_request", "authorization code with PKCE S256 required")
		return
	}
	if resource := q.Get("resource"); resource != "" && resource != strings.TrimRight(gate.cfg.PublicURL, "/")+"/mcp" {
		fail(w, 400, "invalid_target", "unknown resource")
		return
	}
	identity, ok := gate.authorizeIdentity(r)
	if !ok {
		http.Redirect(w, r, "/auth/login?return="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	grant := oauthGrant{Client: id, Redirect: redirect, Challenge: q.Get("code_challenge"), State: q.Get("state"), Identity: identity, Expires: gate.cfg.Now().Add(5 * time.Minute)}
	if loopbackRedirect(redirect) {
		gate.issueCode(w, r, grant)
		return
	}
	key := randToken()
	grant.Browser = randToken()
	o.mu.Lock()
	o.pruneLocked()
	if len(o.consent) >= 1024 {
		o.mu.Unlock()
		fail(w, 429, "busy", "too many authorization requests")
		return
	}
	o.consent[key] = grant
	o.mu.Unlock()
	gate.auth.cookie(w, gate.consentCookie(), grant.Browser, 300)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'self'; frame-ancestors 'none'")
	_ = consentPage.Execute(w, map[string]string{"Product": gate.cfg.Product, "Key": key, "Redirect": redirect, "Client": id})
}

func (o *oauthServer) pruneLocked() {
	for k, v := range o.codes {
		if o.now().After(v.Expires) {
			delete(o.codes, k)
		}
	}
	for k, v := range o.consent {
		if o.now().After(v.Expires) {
			delete(o.consent, k)
		}
	}
}
func (gate *Gate) issueCode(w http.ResponseWriter, r *http.Request, g oauthGrant) {
	code := randToken()
	o := gate.oauth
	o.mu.Lock()
	o.pruneLocked()
	if len(o.codes) >= 1024 {
		o.mu.Unlock()
		fail(w, 429, "busy", "too many authorization requests")
		return
	}
	o.codes[code] = g
	o.mu.Unlock()
	u, err := url.Parse(g.Redirect)
	if err != nil {
		fail(w, 400, "invalid_request", "invalid redirect")
		return
	}
	q := u.Query()
	q.Set("code", code)
	q.Set("state", g.State)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}
func (gate *Gate) oauthConsent(w http.ResponseWriter, r *http.Request) {
	if !gate.SameOrigin(r) {
		fail(w, 403, "originRefused", "origin refused")
		return
	}
	if r.ParseForm() != nil {
		fail(w, 400, "invalid_request", "invalid consent")
		return
	}
	key := r.Form.Get("request")
	gate.oauth.mu.Lock()
	g, ok := gate.oauth.consent[key]
	delete(gate.oauth.consent, key)
	gate.oauth.mu.Unlock()
	cookie, err := r.Cookie(gate.consentCookie())
	identity, signed := gate.authorizeIdentity(r)
	if !ok || err != nil || cookie.Value != g.Browser || gate.cfg.Now().After(g.Expires) || !signed || identity.Principal != g.Identity.Principal {
		fail(w, 400, "invalid_request", "invalid consent")
		return
	}
	gate.auth.cookie(w, gate.consentCookie(), "", -1)
	if r.Form.Get("decision") != "allow" {
		fail(w, 403, "access_denied", "authorization denied")
		return
	}
	gate.issueCode(w, r, g)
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
func (gate *Gate) oauthToken(w http.ResponseWriter, r *http.Request) {
	if r.ParseForm() != nil || r.Form.Get("grant_type") != "authorization_code" {
		fail(w, 400, "invalid_grant", "invalid authorization grant")
		return
	}
	o := gate.oauth
	o.mu.Lock()
	g, ok := o.codes[r.Form.Get("code")]
	delete(o.codes, r.Form.Get("code"))
	o.mu.Unlock()
	verifier := r.Form.Get("code_verifier")
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if !ok || gate.cfg.Now().After(g.Expires) || g.Client != r.Form.Get("client_id") || g.Redirect != r.Form.Get("redirect_uri") || !validVerifier(verifier) || subtle.ConstantTimeCompare([]byte(challenge), []byte(g.Challenge)) != 1 {
		fail(w, 400, "invalid_grant", "invalid authorization grant")
		return
	}
	if gate.cfg.DevLogin == "" && !gate.admitted(g.Identity) {
		fail(w, 403, "access_denied", "no access")
		return
	}
	g.Identity.Bearer = true
	token := gate.auth.putSession(g.Identity)
	if token == "" {
		fail(w, 500, "token_failed", "could not issue token")
		return
	}
	gate.audit(g.Identity, auditSignIn, "mcp", g.Identity.Principal)
	problem.JSON(w, 200, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": int(g.Identity.Created.Add(sessionTTL).Sub(gate.cfg.Now()).Seconds())})
}

// Bearer is the identity of a request that carries an MCP bearer token
// (Authorization: Bearer <token from /oauth/token>); with DevLogin, the dev
// user. An error means no valid token.
func (gate *Gate) Bearer(r *http.Request) (Identity, error) {
	if gate.cfg.DevLogin != "" {
		return gate.Visitor(r)
	}
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return Identity{}, errors.New("bearer token required")
	}
	session, ok := gate.refreshSession(r.Context(), token)
	if !ok || !session.Bearer {
		return Identity{}, errors.New("invalid bearer token")
	}
	g, err := gate.grant(session)
	if err != nil {
		return Identity{}, errors.New("access unavailable")
	}
	return identity(g, true), nil
}
