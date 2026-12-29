package server

import (
	"net/http"
	"slices"
	"strings"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/authn"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// authConfig is the shared sign-in's configuration: aemarket's cookies
// and pages, the policy in the sales repository, the sign-ins in its
// audit log.
func (s *Server) authConfig() authn.Config {
	c := authn.Config{
		Product:    "aemarket",
		SignInText: "Sign in to work with accounts, people and signals",
		SessionKey: s.cfg.SessionKey, SessionFile: s.cfg.SessionFile,
		GitHubClientID: s.cfg.GitHubClientID, GitHubClientSecret: s.cfg.GitHubClientSecret,
		GitHubAuthorizeURL: s.cfg.GitHubAuthorizeURL, GitHubTokenURL: s.cfg.GitHubTokenURL, GitHubAPIURL: s.cfg.GitHubAPIURL,
		OIDCIssuer: s.cfg.OIDCIssuer, OIDCClientID: s.cfg.OIDCClientID, OIDCClientSecret: s.cfg.OIDCClientSecret,
		OIDCName: s.cfg.OIDCName, OIDCHostedDomain: s.cfg.OIDCHostedDomain,
		Admins: s.cfg.Admins, DevLogin: s.cfg.DevLogin, PublicURL: s.cfg.PublicURL, Logger: s.cfg.Logger, Now: s.cfg.Now,
	}
	if s.svc == nil {
		return c // a server without the sales service (some tests)
	}
	c.Policy = s.svc.AccessPolicy
	c.SetPolicy = s.svc.SetAccessPolicy
	c.Audit = func(actor, kind, provider, detail string) {
		if _, err := s.svc.RecordAudit(actor, model.AuditKind(kind), provider, 0, detail); err != nil {
			s.cfg.Logger.Warn("audit", "kind", kind, "actor", actor, "err", err)
		}
	}
	return c
}

// visitorOf is the service's view of a signed-in identity.
func visitorOf(id authn.Identity) service.Visitor {
	return service.Visitor{Login: id.Login, CanRead: id.View, CanWrite: id.Edit, CanAdmin: id.Admin, Reviewer: id.Review, CanPortal: id.Portal,
		CanStrategyRead: id.StrategyRead, CanStrategyWrite: id.StrategyWrite}
}

// visitor is who calls: on /api/ a script by the bearer token it got from
// aemarket's OAuth (the one /mcp takes) or a browser by its session cookie,
// elsewhere a browser alone.
func (s *Server) visitor(r *http.Request) (service.Visitor, error) {
	who := s.gate.Visitor
	if strings.HasPrefix(r.URL.Path, api.Prefix+"/") {
		who = s.gate.Caller
	}
	id, err := who(r)
	if err != nil {
		return service.Visitor{}, err
	}
	return visitorOf(id), nil
}

// adminPath reports the routes for admins alone, whatever the handler
// checks besides. GET /api/access (the visitor's own access) is for
// everyone signed in; the policy under /api/access/ is the admins'. The
// mailboxes are each user's own: the service checks the owner, and only
// the refresh of every mailbox's warm-up is the admins'.
func adminPath(path string) bool {
	rest := strings.TrimPrefix(path, "/api/")
	part := strings.Split(rest, "/")[0]
	switch rest {
	case "access":
		return false
	case "mailboxes/refresh":
		return true
	}
	return slices.Contains([]string{"settings", "connectors", "access"}, part) || strings.HasSuffix(path, "/approve")
}

// reviewerRoute reports the routes a visitor with only the reviewer role
// reaches: their own access and rights, the state (empty for them), the forms they
// review, those forms' submissions and conferences, their scores
// and their conflicts of interest. The handlers narrow each to the forms
// that name the reviewer.
func reviewerRoute(method, path string) bool {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/"), "/"), "/")
	switch method {
	case http.MethodGet, http.MethodHead:
		switch {
		case len(parts) == 1 && (parts[0] == "access" || parts[0] == "me" || parts[0] == "state"):
			return true
		case len(parts) >= 2 && len(parts) <= 3 && parts[0] == "crm" && (parts[1] == "forms" || parts[1] == "submissions" || parts[1] == "conferences"):
			return true
		}
	case http.MethodPost:
		return len(parts) == 4 && parts[0] == "crm" && parts[1] == "submissions" && (parts[3] == "review" || parts[3] == "conflict")
	case http.MethodDelete:
		return len(parts) == 4 && parts[0] == "crm" && parts[1] == "submissions" && parts[3] == "conflict"
	}
	return false
}

// readOnlyPost reports the POST routes that change nothing: they work out a
// preview or a check of what the body holds, so view access is enough, as
// their handlers and the MCP tools for them (crm_mail_draft,
// content_checks) say.
func readOnlyPost(method, path string) bool {
	return method == http.MethodPost && slices.Contains([]string{"/api/crm/forms/preview", "/api/crm/campaigns/audience", "/api/playbooks/check",
		"/api/crm/mail/draft", "/api/content/checks"}, path)
}

// strategyPath reports the Strategy section's routes.
func strategyPath(path string) bool {
	return path == api.Prefix+"/strategy" || strings.HasPrefix(path, api.Prefix+"/strategy/")
}

func (s *Server) guardAPI(w http.ResponseWriter, r *http.Request) bool {
	v, err := s.visitor(r)
	if err != nil {
		if authn.HasBearer(r) {
			s.gate.Challenge(w)
		}
		api.WriteProblem(w, 401, "notAuthenticated", "sign-in required")
		return false
	}
	if r.URL.Path == "/api/access" && r.Method == http.MethodGet {
		return true // the visitor's own access, for anyone signed in
	}
	reviewing := !v.CanRead && v.Reviewer && reviewerRoute(r.Method, r.URL.Path)
	if !v.CanRead && !reviewing {
		api.WriteProblem(w, 403, "noAccess", "view access required")
		return false
	}
	write := r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS"
	// The same-origin check is for the cookie, which a browser sends by
	// itself; a bearer token and a call from /mcp are never sent that way.
	if write && s.cfg.DevLogin == "" && !s.gate.SameOrigin(r) && !authn.HasBearer(r) && !authn.InProcess(r) {
		api.WriteProblem(w, 403, "originRefused", "origin refused")
		return false
	}
	// A reader asks the assistant and keeps their own dashboards and
	// settings; whatever it proposes to change in the data checks the
	// write right again when applied.
	own := strings.HasPrefix(r.URL.Path, AssistantPrefix)
	// The portals have a right of their own, which their routes check.
	own = own || v.CanPortal && strings.HasPrefix(r.URL.Path, portal.Prefix)
	// So has the strategy: it holds the company's revenue figures, so the
	// view right alone does not open it, and its writes need its own right
	// rather than the right to edit the CRM.
	if strategyPath(r.URL.Path) {
		if !v.CanStrategyRead {
			api.WriteProblem(w, 403, "noStrategyAccess", "strategy access required")
			return false
		}
		if write && !v.CanStrategyWrite {
			api.WriteProblem(w, 403, "strategyReadOnly", "the right to write the strategy is required")
			return false
		}
		return true
	}
	if write && !v.CanWrite && !reviewing && !own && !readOnlyPost(r.Method, r.URL.Path) {
		api.WriteProblem(w, 403, "readOnly", "edit access required")
		return false
	}
	if adminPath(r.URL.Path) && !v.CanAdmin {
		api.WriteProblem(w, 403, "adminRequired", "admin access required")
		return false
	}
	return true
}
