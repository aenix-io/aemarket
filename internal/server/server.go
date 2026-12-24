// Package server serves the standalone aemarket HTTP surface.
package server

import (
	"context"
	"net/netip"
	"sync/atomic"

	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/api"

	"github.com/aenix-io/aemarket/internal/mcptools"
	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/assistant"
	"github.com/aenix-io/aemarket/pkg/platform/authn"
	"github.com/aenix-io/aemarket/pkg/platform/problem"
)

const maxBody = 16 << 20

// Config is what the server needs besides the service.
type Config struct {
	SessionKey, SessionFile                                                string
	GitHubClientID, GitHubClientSecret                                     string
	GitHubAuthorizeURL, GitHubTokenURL, GitHubAPIURL                       string
	OIDCIssuer, OIDCClientID, OIDCClientSecret, OIDCName, OIDCHostedDomain string
	Admins                                                                 []string
	AemanURL                                                               string
	// Products are the sibling products the sidebar may link to
	// (AEMARKET_PRODUCTS); their access URLs' origins join the app's
	// connect-src.
	Products []api.Product
	// CORSOrigins are the sibling products' origins whose browser UI may
	// read GET /api/access and GET /api/crm/… with the visitor's session
	// (AEMARKET_CORS_ORIGINS).
	CORSOrigins []string

	DevLogin string
	// UI is the built frontend (web/dist); nil serves a note instead.
	UI fs.FS
	// Health reports the store's last sync failure, nil when in step.
	Health func() error
	// BrokenFiles lists the data repository's files that did not decode;
	// /healthz names them.
	BrokenFiles func() []string
	// Damaged reports that objects of the repositories cannot be read or
	// that the clone was repaired after damage; the probes say so in their
	// body, /api/status says what it is.
	Damaged func() bool
	Logger  *slog.Logger
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// PublicURL is the standalone HTTPS origin used for callbacks and CSRF.
	PublicURL string
	// HookUser and HookPassword guard POST /hooks/pipedrive (Pipedrive's
	// webhook HTTP basic auth); without a password the route is off.
	HookUser     string
	HookPassword string
	// FormsKey signs the public forms' tokens (AEMARKET_FORMS_KEY); empty
	// derives it from SessionKey. TurnstileSiteKey and TurnstileSecret
	// switch on Cloudflare Turnstile in every form.
	FormsKey                          string
	TurnstileSiteKey, TurnstileSecret string
	// TrustedProxies are our proxies' networks (AEMARKET_TRUSTED_PROXIES):
	// only behind them do the forms read X-Forwarded-For.
	TrustedProxies []netip.Prefix
	// Portal is the module of the client and partner portals; nil leaves its
	// routes and tools out.
	Portal *portal.Module
	// Assistant is where the personal assistant keeps spaces, proposals and
	// alerts.
	Assistant AssistantConfig
}

// Server serves aemarket.
type Server struct {
	// draining is set when the server stops taking traffic (SIGTERM):
	// /readyz then answers 503 so the load balancer moves on.
	draining atomic.Bool
	cfg      Config
	svc      *service.Service
	handler  http.Handler
	gate     *authn.Gate
	// assistant serves the users' spaces and proposals to the UI and the
	// assistant's tools and prompts over /mcp.
	assistant *assistant.Assistant
	// patterns are the registered routes, for the MCP parity test.
	patterns []string
	// mcpFor builds the MCP server of an admitted request.
	mcpFor func(*http.Request) *mcp.Server
}

// router takes the server's routes.
type router interface {
	Handle(pattern string, handler http.Handler)
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// routes is the server's mux, which can say what is registered on it.
type routes struct {
	*http.ServeMux
	patterns []string
}

func (m *routes) Handle(pattern string, h http.Handler) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.Handle(pattern, h)
}

func (m *routes) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	m.Handle(pattern, http.HandlerFunc(h))
}

// New builds the server over the service.
func New(cfg Config, svc *service.Service) *Server {
	admins := []string{}
	for _, principal := range cfg.Admins {
		if principal = strings.ToLower(strings.TrimSpace(principal)); principal != "" {
			admins = append(admins, principal)
		}
	}
	cfg.Admins = admins
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	s := &Server{cfg: cfg, svc: svc}
	s.assistant = s.newAssistant()
	s.gate = authn.New(s.authConfig())
	mux := &routes{ServeMux: http.NewServeMux()}
	s.gate.Register(mux)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("POST /hooks/backup", s.backupHook)
	mux.HandleFunc("GET /.well-known/", http.NotFound)
	h := api.NewHandler(svc, s.visitor)
	h.PublicURL = cfg.PublicURL
	h.AemanURL = cfg.AemanURL
	h.Products = cfg.Products
	h.Register(mux)
	mux.HandleFunc("POST /hooks/pipedrive", s.pipedriveHook)
	s.registerForms(mux)
	s.registerCampaigns(mux)
	s.registerFonts(mux)
	s.registerContentBrowser(mux)
	s.registerPortal(mux)
	mux.Handle("/mcp", s.mcpHandler(mux))
	s.assistant.Register(mux, s.assistantCaller)
	s.registerUI(mux)
	s.patterns = mux.patterns
	csp := appCSP(productOrigins(cfg.Products))
	s.handler = authn.CORS(cfg.CORSOrigins, CORSPrefixes, withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		securityHeaders(w, r, csp)
		if r.Body != nil {
			limit := int64(maxBody)
			if r.Method == http.MethodPost && r.URL.Path == api.Prefix+"/files" || api.IsContentUpload(r) {
				limit = api.MaxUploadBody // a file or a picture upload
			} else if r.Method == http.MethodPost && screenshotPath(r.URL.Path) {
				limit = service.MaxScreenshot + 1 // a browser step's screenshot
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && !s.guardAPI(w, r) {
			return
		}
		mux.ServeHTTP(w, r)
	})))
	return s
}

// CORSPrefixes are the routes a sibling product's browser UI reads with the
// visitor's session: the visitor's access, and the CRM's companies and
// deals it searches.
var CORSPrefixes = []string{"/api/access", "/api/crm/"}

// Handler is the server's HTTP handler.
func (s *Server) Handler() http.Handler { return s.handler }

func writeJSON(w http.ResponseWriter, status int, v any) { problem.JSON(w, status, v) }

// healthz answers 200 whenever the server serves, so the readiness probe
// keeps it in the service; what is wrong is said in the body. A file of the
// data repository that did not decode makes the status "degraded" and is
// named in broken_files: its record or configuration is missing from the
// screens and writes to it are refused until it is fixed. So does a damaged
// repository, named in repository.
func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	out := map[string]any{"status": "ok"}
	if s.cfg.Health != nil {
		if err := s.cfg.Health(); err != nil {
			// The clone still serves; the sync retries. Said, not failed.
			out["sync"] = "synchronization pending"
		}
	}
	if s.cfg.BrokenFiles != nil {
		if files := s.cfg.BrokenFiles(); len(files) > 0 {
			out["status"] = "degraded"
			out["broken_files"] = files
		}
	}
	if s.cfg.Damaged != nil && s.cfg.Damaged() {
		out["status"] = "degraded"
		out["repository"] = "damaged"
	}
	writeJSON(w, http.StatusOK, out)
}

// SetDraining marks the server as stopping: /readyz answers 503.
func (s *Server) SetDraining() { s.draining.Store(true) }

// readyz is the readiness probe: the store is open and the journals were
// read before the server listens, so it is ready until it drains. The
// operations status (what an admin must act on) is /api/status; nothing
// in it takes the only instance out of service. A damaged repository is
// said in the body for whoever watches the probe.
func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	if s.draining.Load() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "draining"})
		return
	}
	out := map[string]string{"status": "ready"}
	if s.cfg.Damaged != nil && s.cfg.Damaged() {
		out["repository"] = "damaged"
	}
	writeJSON(w, http.StatusOK, out)
}

// mcpHandler serves stateless tools and prompts to an authenticated bearer
// principal.
func (s *Server) mcpHandler(mux http.Handler) http.Handler {
	// A server is built for each request; the tools' schemas are worked out
	// once.
	schemas := mcp.NewSchemaCache()
	s.mcpFor = func(r *http.Request) *mcp.Server { return s.mcpServer(r, mux, schemas) }
	return s.gate.MCP(mcp.NewStreamableHTTPHandler(s.mcpFor, &mcp.StreamableHTTPOptions{
		Stateless: true,
		// Every request is authenticated; the public host may reach a local proxy.
		DisableLocalhostProtection: true,
	}))
}

// mcpServer is the MCP server of the caller the gate admitted with r: the
// product's tools and the assistant's. The tools made of REST operations
// call mux through the same guard as a request from outside.
func (s *Server) mcpServer(r *http.Request, mux http.Handler, schemas *mcp.SchemaCache) *mcp.Server {
	id, _ := authn.IdentityFrom(r.Context())
	v := visitorOf(id)
	srv := mcp.NewServer(&mcp.Implementation{Name: "aemarket", Version: "1"}, &mcp.ServerOptions{SchemaCache: schemas})
	who := func(context.Context) (service.Visitor, error) { return v, nil }
	mcptools.AddTools(srv, s.svc, who)
	mcptools.AddREST(srv, who, http.HandlerFunc(func(w http.ResponseWriter, call *http.Request) {
		call = call.WithContext(authn.WithCaller(call.Context(), r.Context()))
		call.Host = r.Host
		if s.guardAPI(w, call) {
			mux.ServeHTTP(w, call)
		}
	}))
	if s.cfg.Portal != nil {
		s.cfg.Portal.AddMCP(srv, portalCaller(v))
	}
	// The employee's own Claude: their personal space, proposals and
	// prompts, with their rights.
	s.assistant.AddMCP(srv, s.callerOf(v))
	return srv
}

// ErrNotLoopback refuses a dev login on an address others can reach.
var ErrNotLoopback = errors.New("--dev-login grants read and write without a sign-in; it is refused unless --listen is a loopback address")

// IsLoopback reports whether a listen address only takes local connections.
func IsLoopback(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
