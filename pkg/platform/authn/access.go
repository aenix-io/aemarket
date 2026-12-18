package authn

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/problem"
)

// The access policy's admin routes: read and replace the policy, and
// review what it grants every known principal.

func (gate *Gate) registerAccess(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/access/policy", gate.accessPolicy)
	if gate.cfg.SetPolicy != nil {
		mux.HandleFunc("PUT /api/access/policy", gate.accessPolicy)
	}
	mux.HandleFunc("GET /api/access/review", gate.accessReview)
}
func (gate *Gate) admin(w http.ResponseWriter, r *http.Request) (Identity, bool) {
	v, err := gate.Visitor(r)
	if err != nil {
		fail(w, 401, "notAuthenticated", "sign-in required")
		return v, false
	}
	if !v.Admin {
		fail(w, 403, "adminRequired", "admin access required")
		return v, false
	}
	return v, true
}
func (gate *Gate) accessPolicy(w http.ResponseWriter, r *http.Request) {
	v, ok := gate.admin(w, r)
	if !ok {
		return
	}
	if r.Method == "PUT" {
		var p access.Policy
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&p) != nil {
			fail(w, 422, "invalidPolicy", "invalid access policy")
			return
		}
		if err := p.Validate(gate.cfg.Admins); err != nil {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": http.StatusText(http.StatusUnprocessableEntity), "status": 422, "code": "invalidPolicy", "detail": err.Error(), "problems": []error{err}})
			return
		}
		if gate.cfg.DevLogin == "" {
			var session persistedSession
			valid := false
			if cookie, err := r.Cookie(gate.sessionCookie()); err == nil {
				session, valid = gate.refreshSession(r.Context(), cookie.Value)
			}
			grant := p.Resolve(session.Principal, session.Emails, session.Groups, gate.cfg.Admins)
			if valid && (!grant.Admin || !grant.Edit || !grant.View) && r.Header.Get("X-Confirm-Access-Loss") != "true" {
				fail(w, 409, "confirmAccessLoss", "This change removes your admin access. Save anyway?")
				return
			}
		}
		if err := gate.cfg.SetPolicy(v.Login, p); err != nil {
			fail(w, 500, "policyFailed", "could not save access policy")
			return
		}
	}
	p, err := gate.policy()
	if err != nil {
		fail(w, 500, "policyFailed", "could not read access policy")
		return
	}
	problem.JSON(w, 200, p)
}
func (gate *Gate) accessReview(w http.ResponseWriter, r *http.Request) {
	if _, ok := gate.admin(w, r); !ok {
		return
	}
	p, err := gate.policy()
	if err != nil {
		fail(w, 500, "policyFailed", "could not read access policy")
		return
	}
	review := map[string]access.Grant{}
	for id, u := range p.Users {
		principal := "github:" + strings.ToLower(u.GitHub)
		if u.GitHub == "" && len(u.Emails) > 0 {
			principal = "oidc:" + strings.ToLower(u.Emails[0])
		}
		review[id] = p.Resolve(principal, u.Emails, nil, gate.cfg.Admins)
	}
	bindings := p.Bindings
	if bindings == nil {
		bindings = []access.Binding{}
	}
	bootstrap := gate.cfg.Admins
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
	problem.JSON(w, 200, map[string]any{"users": review, "principals": rows, "bindings": bindings, "bootstrap_admins": bootstrap})
}
