// Package authn is the sign-in the products share: GitHub and OpenID
// Connect sign-in with server-side sessions, the OAuth 2.1 authorization
// server MCP clients use, the access policy's admin routes, and the
// identity of every request resolved against the policy
// (pkg/platform/access). A product mounts the routes with Register and
// asks Visitor, Bearer or MCP who calls.
package authn

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/problem"
)

// Config is what the sign-in needs.
type Config struct {
	// Product names the cookies (<product>_session, <product>_oauth_state,
	// <product>_mcp_consent) and is the wordmark and title of the sign-in
	// and consent pages, e.g. "aemarket" or "aefin".
	Product string
	// SignInText is the line under "Sign in".
	SignInText string

	// SessionKey encrypts SessionFile, where the sessions and the
	// registered MCP clients (SessionFile + ".clients") persist; without
	// both they live in memory only.
	SessionKey, SessionFile string

	GitHubClientID, GitHubClientSecret                                     string
	GitHubAuthorizeURL, GitHubTokenURL, GitHubAPIURL                       string
	OIDCIssuer, OIDCClientID, OIDCClientSecret, OIDCName, OIDCHostedDomain string

	// Admins are the bootstrap principals ("github:login", "oidc:email"):
	// admins whatever the policy says.
	Admins []string
	// DevLogin is the loopback dev login: every request is this user with
	// all rights. Never set it on an address others can reach.
	DevLogin string
	// PublicURL is the HTTPS origin used for callbacks and the CSRF check.
	PublicURL string
	Logger    *slog.Logger
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	// Policy reads the current access policy (cached by the caller).
	Policy func() (access.Policy, error)
	// SetPolicy saves a policy as actor (a commit); nil disables
	// PUT /api/access/policy.
	SetPolicy func(actor string, p access.Policy) error
	// Audit records sign-in ("sign_in", also refused ones and MCP tokens)
	// and sign-out ("sign_out") events; nil records nothing.
	Audit func(actor, kind, provider, detail string)
}

// Identity is who calls and what the policy lets them do.
type Identity struct {
	// Login is the policy's user id.
	Login                     string
	View, Edit, Admin, Review bool
	// Bearer is set when the identity came from an MCP bearer token.
	Bearer bool
}

// Role is the name of the strongest access: "admin", "editor", "viewer",
// "reviewer", or "" for none.
func (i Identity) Role() string {
	return access.Grant{View: i.View, Edit: i.Edit, Admin: i.Admin, Review: i.Review}.Role()
}

func identity(g access.Grant, bearer bool) Identity {
	return Identity{Login: g.User, View: g.View, Edit: g.Edit, Admin: g.Admin, Review: g.Review, Bearer: bearer}
}

// Gate signs people and MCP clients in and tells who calls.
type Gate struct {
	cfg   Config
	auth  *authManager
	oauth *oauthServer
}

// New builds the gate; it reads the persisted sessions and clients.
func New(cfg Config) *Gate {
	admins := []string{}
	for _, principal := range cfg.Admins {
		if principal = strings.ToLower(strings.TrimSpace(principal)); principal != "" {
			admins = append(admins, principal)
		}
	}
	cfg.Admins = admins
	if cfg.Product == "" {
		cfg.Product = "app"
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Gate{cfg: cfg, auth: newAuth(cfg), oauth: newOAuth(cfg)}
}

func (gate *Gate) sessionCookie() string { return gate.cfg.Product + "_session" }
func (gate *Gate) stateCookie() string   { return gate.cfg.Product + "_oauth_state" }
func (gate *Gate) consentCookie() string { return gate.cfg.Product + "_mcp_consent" }

// Register mounts the sign-in (GET /auth/login, GET /auth/login/{provider},
// GET /auth/callback/{provider}, POST /auth/logout), the OAuth 2.1
// authorization server (/.well-known/oauth-authorization-server,
// /.well-known/oauth-protected-resource[/mcp], /oauth/register,
// /oauth/authorize, /oauth/token, /oauth/consent) and the admin routes
// GET and PUT /api/access/policy and GET /api/access/review.
func (gate *Gate) Register(mux *http.ServeMux) {
	gate.registerAuth(mux)
	gate.registerOAuth(mux)
	gate.registerAccess(mux)
}

// IssueSession creates a session for a principal as a completed sign-in
// does (an MCP token when bearer is set) and returns its cookie value or
// token; "" when it could not be saved. It is for tests and tools that
// sign a known principal in.
func (gate *Gate) IssueSession(principal string, emails, groups []string, bearer bool) string {
	return gate.auth.putSession(persistedSession{Principal: principal, Emails: emails, Groups: groups, Bearer: bearer, Created: gate.cfg.Now()})
}

// SessionCookie is the name of the session cookie.
func (gate *Gate) SessionCookie() string { return gate.sessionCookie() }

func (gate *Gate) policy() (access.Policy, error) {
	if gate.cfg.Policy == nil {
		return access.Policy{}, errors.New("access unavailable")
	}
	return gate.cfg.Policy()
}

func (gate *Gate) grant(session persistedSession) (access.Grant, error) {
	p, err := gate.policy()
	if err != nil {
		return access.Grant{}, err
	}
	return p.Resolve(session.Principal, session.Emails, session.Groups, gate.cfg.Admins), nil
}

func (gate *Gate) admitted(session persistedSession) bool {
	g, err := gate.grant(session)
	return err == nil && g.Admitted
}

// Visitor is the identity of a browser request: its session cookie, or the
// dev user with DevLogin. An error means not signed in.
func (gate *Gate) Visitor(r *http.Request) (Identity, error) {
	if gate.cfg.DevLogin != "" {
		return Identity{Login: gate.cfg.DevLogin, View: true, Edit: true, Admin: true}, nil
	}
	cookie, err := r.Cookie(gate.sessionCookie())
	if err != nil {
		return Identity{}, errors.New("sign-in required")
	}
	session, ok := gate.refreshSession(r.Context(), cookie.Value)
	if !ok || session.Bearer {
		return Identity{}, errors.New("sign-in required")
	}
	g, err := gate.grant(session)
	if err != nil {
		return Identity{}, errors.New("access unavailable")
	}
	return identity(g, false), nil
}

type identityKey struct{}

// IdentityFrom is the identity MCP put into a request's context.
func IdentityFrom(ctx context.Context) (Identity, bool) {
	i, ok := ctx.Value(identityKey{}).(Identity)
	return i, ok
}

// MCP wraps an MCP handler: a request without a valid bearer token gets
// 401 with WWW-Authenticate naming the protected resource's metadata;
// otherwise the Identity is put into the request's context (IdentityFrom).
func (gate *Gate) MCP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := gate.Bearer(r)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+strings.TrimRight(gate.cfg.PublicURL, "/")+`/.well-known/oauth-protected-resource/mcp"`)
			fail(w, http.StatusUnauthorized, "notAuthenticated", "bearer authentication required")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, id)))
	})
}

// fail answers a problem whose detail is made a sentence, as the products'
// APIs write theirs.
func fail(w http.ResponseWriter, status int, code, detail string) {
	problem.Write(w, status, code, sentence(detail))
}

// sentence starts a detail with a capital letter (unless its first word is
// an address, a path or a code) and ends it with a full stop.
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	first := s
	if i := strings.IndexAny(s, " \t\n"); i >= 0 {
		first = s[:i]
	}
	if !strings.ContainsAny(first, "@/_.:0123456789") {
		r, n := utf8.DecodeRuneInString(s)
		if unicode.IsLower(r) {
			s = string(unicode.ToUpper(r)) + s[n:]
		}
	}
	last, _ := utf8.DecodeLastRuneInString(s)
	switch last {
	case '.', '?', '…', '!':
	case ':', ';', ',':
		s = strings.TrimRight(s, ":;, ") + "."
	default:
		s += "."
	}
	return s
}
