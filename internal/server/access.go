package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/aenix-io/aemarket/internal/access"
	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/service"
)

func (s *Server) grant(session persistedSession) (access.Grant, error) {
	p, err := s.svc.AccessPolicy()
	if err != nil {
		return access.Grant{}, err
	}
	return p.Resolve(session.Principal, session.Emails, session.Groups, s.cfg.Admins), nil
}
func (s *Server) admitted(session persistedSession) bool {
	g, err := s.grant(session)
	return err == nil && g.Admitted
}
func (s *Server) visitor(r *http.Request) (service.Visitor, error) {
	if s.cfg.DevLogin != "" {
		return service.Visitor{Login: s.cfg.DevLogin, CanRead: true, CanWrite: true, CanAdmin: true}, nil
	}
	if contentBearer(r) {
		return s.bearerVisitor(r)
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return service.Visitor{}, errors.New("sign-in required")
	}
	session, ok := s.refreshSession(r.Context(), cookie.Value)
	if !ok || session.Bearer {
		return service.Visitor{}, errors.New("sign-in required")
	}
	g, err := s.grant(session)
	if err != nil {
		return service.Visitor{}, errors.New("access unavailable")
	}
	return service.Visitor{Login: g.User, CanRead: g.View, CanWrite: g.Edit, CanAdmin: g.Admin, Reviewer: g.Review}, nil
}
func (s *Server) registerAccess(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/access/policy", s.accessPolicy)
	mux.HandleFunc("PUT /api/access/policy", s.accessPolicy)
	mux.HandleFunc("GET /api/access/review", s.accessReview)
}
func (s *Server) admin(w http.ResponseWriter, r *http.Request) (service.Visitor, bool) {
	v, err := s.visitor(r)
	if err != nil {
		api.WriteProblem(w, 401, "notAuthenticated", "sign-in required")
		return v, false
	}
	if !v.CanAdmin {
		api.WriteProblem(w, 403, "adminRequired", "admin access required")
		return v, false
	}
	return v, true
}
func (s *Server) accessPolicy(w http.ResponseWriter, r *http.Request) {
	v, ok := s.admin(w, r)
	if !ok {
		return
	}
	if r.Method == "PUT" {
		var p access.Policy
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&p) != nil {
			api.WriteProblem(w, 422, "invalidPolicy", "invalid access policy")
			return
		}
		if err := p.Validate(s.cfg.Admins); err != nil {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": http.StatusText(http.StatusUnprocessableEntity), "status": 422, "code": "invalidPolicy", "detail": err.Error(), "problems": []error{err}})
			return
		}
		if s.cfg.DevLogin == "" {
			cookie, _ := r.Cookie(sessionCookie)
			session, valid := s.refreshSession(r.Context(), cookie.Value)
			grant := p.Resolve(session.Principal, session.Emails, session.Groups, s.cfg.Admins)
			if valid && (!grant.Admin || !grant.Edit || !grant.View) && r.Header.Get("X-Confirm-Access-Loss") != "true" {
				api.WriteProblem(w, 409, "confirmAccessLoss", "This change removes your admin access. Save anyway?")
				return
			}
		}
		if err := s.svc.SetAccessPolicy(v.Login, p); err != nil {
			api.WriteProblem(w, 500, "policyFailed", "could not save access policy")
			return
		}
	}
	p, err := s.svc.AccessPolicy()
	if err != nil {
		api.WriteProblem(w, 500, "policyFailed", "could not read access policy")
		return
	}
	writeJSON(w, 200, p)
}
func (s *Server) accessReview(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	p, err := s.svc.AccessPolicy()
	if err != nil {
		api.WriteProblem(w, 500, "policyFailed", "could not read access policy")
		return
	}
	review := map[string]access.Grant{}
	for id, u := range p.Users {
		principal := "github:" + strings.ToLower(u.GitHub)
		if u.GitHub == "" && len(u.Emails) > 0 {
			principal = "oidc:" + strings.ToLower(u.Emails[0])
		}
		review[id] = p.Resolve(principal, u.Emails, nil, s.cfg.Admins)
	}
	bindings := p.Bindings
	if bindings == nil {
		bindings = []access.Binding{}
	}
	bootstrap := s.cfg.Admins
	if bootstrap == nil {
		bootstrap = []string{}
	}
	type principalRow struct {
		Principal string `json:"principal"`
		access.Grant
		Bootstrap bool `json:"bootstrap"`
	}
	rows := []principalRow{}
	seen := map[string]bool{}
	for _, u := range p.Users {
		principals := []string{}
		if u.GitHub != "" {
			principals = append(principals, "github:"+strings.ToLower(u.GitHub))
		}
		for _, email := range u.Emails {
			principals = append(principals, "oidc:"+strings.ToLower(email))
		}
		for _, principal := range principals {
			var emails []string
			if strings.HasPrefix(principal, "oidc:") {
				emails = []string{strings.TrimPrefix(principal, "oidc:")}
			}
			rows = append(rows, principalRow{principal, p.Resolve(principal, emails, nil, bootstrap), slices.Contains(bootstrap, principal)})
			seen[principal] = true
		}
	}
	for _, principal := range bootstrap {
		if !seen[principal] {
			rows = append(rows, principalRow{principal, p.Resolve(principal, nil, nil, bootstrap), true})
		}
	}
	groups := map[string]bool{}
	for _, binding := range p.Bindings {
		for _, group := range binding.Groups {
			groups[group] = true
		}
	}
	for group := range groups {
		grant := p.Resolve("", nil, []string{group}, nil)
		grant.User = "Matched users"
		rows = append(rows, principalRow{group, grant, false})
	}
	slices.SortFunc(rows, func(a, b principalRow) int { return strings.Compare(a.Principal, b.Principal) })
	writeJSON(w, 200, map[string]any{"users": review, "principals": rows, "bindings": bindings, "bootstrap_admins": bootstrap})
}

// adminPath reports the routes for admins alone, whatever the handler
// checks besides. GET /api/access (the visitor's own access) is for
// everyone signed in; the policy under /api/access/ is the admins'. The
// mailboxes are each user's own: the service checks the owner, and only
// the refresh of every mailbox's warm-up is the admins'.
func adminPath(path string) bool {
	rest := strings.TrimPrefix(path, "/api/")
	part := strings.Split(rest, "/")[0]
	switch {
	case rest == "access":
		return false
	case rest == "mailboxes/refresh":
		return true
	}
	return slices.Contains([]string{"settings", "connectors", "access"}, part) || strings.HasSuffix(path, "/approve")
}

// reviewerRoute reports the routes a visitor with only the reviewer role
// reaches: their own access, the state (empty for them), the forms they
// review, those forms' submissions, and their scores. The handlers narrow
// each to the forms that name the reviewer.
func reviewerRoute(method, path string) bool {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/"), "/"), "/")
	switch method {
	case http.MethodGet, http.MethodHead:
		switch {
		case len(parts) == 1 && (parts[0] == "access" || parts[0] == "state"):
			return true
		case len(parts) >= 2 && len(parts) <= 3 && parts[0] == "crm" && (parts[1] == "forms" || parts[1] == "submissions"):
			return true
		}
	case http.MethodPost:
		return len(parts) == 4 && parts[0] == "crm" && parts[1] == "submissions" && parts[3] == "review"
	}
	return false
}

func (s *Server) guardAPI(w http.ResponseWriter, r *http.Request) bool {
	v, err := s.visitor(r)
	if err != nil {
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
	if write && s.cfg.DevLogin == "" && !s.sameOrigin(r) && !contentBearer(r) {
		api.WriteProblem(w, 403, "originRefused", "origin refused")
		return false
	}
	if write && !v.CanWrite && !reviewing {
		api.WriteProblem(w, 403, "readOnly", "edit access required")
		return false
	}
	if adminPath(r.URL.Path) && !v.CanAdmin {
		api.WriteProblem(w, 403, "adminRequired", "admin access required")
		return false
	}
	return true
}

// contentBearer reports a request to the Content section's routes that
// carries a bearer token: the projects dashboard and the sync bridge call
// them with the token they got through aemarket's OAuth, as MCP clients
// do. A browser never sends that header on its own, so such a request
// needs no same-origin check.
func contentBearer(r *http.Request) bool {
	scheme, _, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	return ok && strings.EqualFold(scheme, "Bearer") && strings.HasPrefix(r.URL.Path, api.ContentPrefix)
}
