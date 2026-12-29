// Package access adapts aeman's additive roles and bindings to one namespace.
package access

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// User maps provider identities to one stable author id.
type User struct {
	// Name is how the interface shows the person ("Timur Tukaev"); empty
	// shows the sign-in name. Plain text of at most MaxNameLen characters.
	Name   string   `json:"name,omitempty" yaml:"name,omitempty"`
	GitHub string   `json:"github,omitempty" yaml:"github,omitempty"`
	Emails []string `json:"emails,omitempty" yaml:"emails,omitempty"`
}

// Role grants verbs in the application's single namespace.
type Role struct {
	Verbs []string `json:"verbs" yaml:"verbs"`
}

// Binding grants a role to users or verified groups.
type Binding struct {
	Role   string   `json:"role" yaml:"role"`
	Users  []string `json:"users,omitempty" yaml:"users,omitempty"`
	Groups []string `json:"groups,omitempty" yaml:"groups,omitempty"`
}

// Policy is stored at access/policy.yaml in the data repository.
type Policy struct {
	Users    map[string]User `json:"users" yaml:"users"`
	Admins   []string        `json:"admins" yaml:"admins"`
	Bindings []Binding       `json:"bindings" yaml:"bindings"`
	Roles    map[string]Role `json:"roles" yaml:"roles"`
}

// Grant is the current effective access for a principal. Review is the
// reviewer role's verb: the CFP review of the forms that name the user as
// a reviewer, and nothing else of the CRM. Portal is the right to decide
// what guests of the client and partner portals see: to invite them, to
// publish and to close access. An administrator always has it.
// StrategyRead is the right to see the company's strategy and its
// dashboard, StrategyWrite to enter its monthly facts and replace its plan
// and text; both include viewing, and an administrator has both.
type Grant struct {
	User          string `json:"user"`
	Admitted      bool   `json:"admitted"`
	View          bool   `json:"view"`
	Edit          bool   `json:"edit"`
	Admin         bool   `json:"admin"`
	Review        bool   `json:"review"`
	Portal        bool   `json:"portal"`
	StrategyRead  bool   `json:"strategy_read"`
	StrategyWrite bool   `json:"strategy_write"`
}

// Role is the name of the strongest access a grant gives: admin, editor,
// viewer, reviewer, or "" for none.
func (g Grant) Role() string {
	switch {
	case g.Admin:
		return "admin"
	case g.Edit:
		return "editor"
	case g.View:
		return "viewer"
	case g.Review:
		return "reviewer"
	}
	return ""
}

// The verbs a role may hold.
var verbs = []string{"view", "edit", "admin", "review", verbPortal, VerbStrategyRead, VerbStrategyWrite}

// The verbs of the Strategy section: reading the strategy and its
// dashboard, and writing its facts, plan and text. The strategy holds the
// company's revenue figures, so no other role reaches it.
const (
	VerbStrategyRead  = "strategy:read"
	VerbStrategyWrite = "strategy:write"
)

// verbPortal is the verb of Grant.Portal; whoever decides what a guest sees
// must see it first, so it includes viewing. The built-in role of the same
// name is an editor who also has this right.
const verbPortal = "portal"

var portalVerbs = []string{"view", "edit", verbPortal}

func (p Policy) role(name string) (Role, bool) {
	switch name {
	case "viewer":
		return Role{[]string{"view"}}, true
	case "editor":
		return Role{[]string{"view", "edit"}}, true
	case "reviewer":
		return Role{[]string{"review"}}, true
	}
	r, ok := p.Roles[name]
	if !ok && name == verbPortal {
		return Role{portalVerbs}, true
	}
	return r, ok
}

// ownPortal reports a policy with a custom role called portal. The built-in
// role of that name came later than the policies, so a stored one keeps its
// meaning: otherwise an update of the program would give everybody who has
// it the right to edit and to invite guests.
func (p Policy) ownPortal() bool {
	r, ok := p.Roles[verbPortal]
	return ok && !slices.Equal(r.Verbs, portalVerbs)
}

// ValidateChange checks a policy that replaces old. A policy may go on with
// a custom role called portal, but may not start one: there the name means
// the built-in role. And the custom role may not go while somebody has it,
// because the name would then give them the built-in one.
func (p Policy) ValidateChange(old Policy, bootstrap []string) error {
	if !old.ownPortal() {
		return p.Validate(bootstrap)
	}
	if _, stays := p.Roles[verbPortal]; !stays {
		for i, b := range p.Bindings {
			had := slices.ContainsFunc(old.Bindings, func(o Binding) bool {
				return o.Role == verbPortal && (overlap(o.Users, b.Users) || overlap(o.Groups, b.Groups))
			})
			if b.Role == verbPortal && had {
				return problem(fmt.Sprintf("bindings/%d", i), "Give this person or group another role before you remove your own role “portal”: without it the name means an editor who manages the portals.")
			}
		}
		return p.Validate(bootstrap)
	}
	return p.validate(bootstrap, true)
}

func overlap(a, b []string) bool {
	return slices.ContainsFunc(a, func(x string) bool { return slices.Contains(b, x) })
}
func fallback(principal string) string {
	if strings.HasPrefix(principal, "github:") {
		return strings.TrimPrefix(principal, "github:")
	}
	email := strings.TrimPrefix(principal, "oidc:")
	local, _, _ := strings.Cut(email, "@")
	return "oidc:" + local
}

// Resolve recomputes admission and additive verbs from the current policy.
func (p Policy) Resolve(principal string, emails, groups, bootstrap []string) Grant {
	g := Grant{}
	for id, u := range p.Users {
		if u.GitHub != "" && principal == "github:"+strings.ToLower(u.GitHub) {
			g.User = id
			g.Admitted = true
		}
		for _, email := range u.Emails {
			if slices.Contains(emails, strings.ToLower(email)) {
				g.User = id
				g.Admitted = true
			}
		}
	}
	if principal != "" && slices.Contains(bootstrap, principal) {
		g.Admitted = true
		g.Admin = true
	}
	if g.User != "" && slices.Contains(p.Admins, g.User) {
		g.Admin = true
	}
	fullAdmin := g.Admin
	matched := append([]string(nil), groups...)
	for _, email := range emails {
		_, domain, ok := strings.Cut(email, "@")
		if ok {
			matched = append(matched, "domain:"+strings.ToLower(domain))
		}
	}
	for _, b := range p.Bindings {
		applies := g.User != "" && slices.Contains(b.Users, g.User)
		for _, group := range b.Groups {
			if slices.Contains(matched, group) {
				applies = true
				g.Admitted = true
			}
		}
		if !applies {
			continue
		}
		role, ok := p.role(b.Role)
		if !ok {
			continue
		}
		for _, verb := range role.Verbs {
			switch verb {
			case "view":
				g.View = true
			case "edit":
				g.View = true
				g.Edit = true
			case "admin":
				g.Admin = true
			case "review":
				g.Review = true
			case verbPortal:
				g.View = true
				g.Portal = true
			case VerbStrategyRead:
				g.View = true
				g.StrategyRead = true
			case VerbStrategyWrite:
				g.View = true
				g.StrategyRead = true
				g.StrategyWrite = true
			}
		}
	}
	if !g.Admitted {
		return Grant{}
	}
	if g.User == "" {
		g.User = fallback(principal)
	}
	if fullAdmin {
		g.View = true
		g.Edit = true
	}
	g.Portal = g.Portal || g.Admin
	g.StrategyRead = g.StrategyRead || g.Admin
	g.StrategyWrite = g.StrategyWrite || g.Admin
	return g
}

// GrantOf is the access of a user known by id: the policy's user with their
// GitHub account and addresses, else the GitHub account of that name. The
// rights someone has only through a GitHub organization cannot be told
// without their sign-in, so they are missing here.
func (p Policy) GrantOf(id string, bootstrap []string) Grant {
	u, ok := p.Users[id]
	if !ok {
		return p.Resolve("github:"+strings.ToLower(id), nil, nil, bootstrap)
	}
	emails := make([]string, len(u.Emails))
	for i, e := range u.Emails {
		emails[i] = strings.ToLower(e)
	}
	principal := ""
	switch {
	case u.GitHub != "":
		principal = "github:" + strings.ToLower(u.GitHub)
	case len(emails) > 0:
		principal = "oidc:" + emails[0]
	}
	return p.Resolve(principal, emails, nil, bootstrap)
}

// MaxNameLen is the longest display name a user may have, in characters.
const MaxNameLen = 80

// DisplayNames maps each user id to its display name, for the users that
// have one.
func (p Policy) DisplayNames() map[string]string {
	out := map[string]string{}
	for id, u := range p.Users {
		if n := strings.TrimSpace(u.Name); n != "" {
			out[id] = n
		}
	}
	return out
}

// Seats lists the users who can work on the data: the administrators and
// the users a role with the edit or admin verb is bound to, by id. They are
// the people a row can be prepared for and an owner filter offers, before
// any task is theirs. Users who only view or review are left out.
func (p Policy) Seats() []string {
	seat := map[string]bool{}
	for _, id := range p.Admins {
		if _, ok := p.Users[id]; ok {
			seat[id] = true
		}
	}
	for _, b := range p.Bindings {
		role, ok := p.role(b.Role)
		if !ok || (!slices.Contains(role.Verbs, "edit") && !slices.Contains(role.Verbs, "admin")) {
			continue
		}
		for _, id := range b.Users {
			if _, ok := p.Users[id]; ok {
				seat[id] = true
			}
		}
	}
	out := make([]string, 0, len(seat))
	for id := range seat {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// validName says whether a display name is plain text of a sensible length:
// no control characters, no markup brackets.
func validName(s string) bool {
	if utf8.RuneCountInString(s) > MaxNameLen {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '<' || r == '>' {
			return false
		}
	}
	return true
}

// Validate rejects unknown references, ambiguous identities and admin lockout.
func (p Policy) Validate(bootstrap []string) error { return p.validate(bootstrap, false) }

func (p Policy) validate(bootstrap []string, ownPortal bool) error {
	identities := map[string]bool{}
	for id, u := range p.Users {
		if id == "" || strings.ContainsAny(id, " /\\\n\r") {
			return problem("users/"+id, "A sign-in name cannot be empty or contain spaces or slashes.")
		}
		if !validName(u.Name) {
			return problem("users/"+id, fmt.Sprintf("A name is plain text of at most %d characters.", MaxNameLen))
		}
		ids := []string{}
		if u.GitHub != "" {
			ids = append(ids, "github:"+strings.ToLower(u.GitHub))
		}
		for _, email := range u.Emails {
			if !strings.Contains(email, "@") {
				return problem("users/"+id, "This email address is not valid.")
			}
			ids = append(ids, "email:"+strings.ToLower(email))
		}
		if len(ids) == 0 {
			return problem("users/"+id, "Add a GitHub login or an email address the person signs in with.")
		}
		for _, identity := range ids {
			if identities[identity] {
				return problem("users/"+id, "Another person already signs in with this GitHub login or email address.")
			}
			identities[identity] = true
		}
	}
	for _, id := range p.Admins {
		if _, ok := p.Users[id]; !ok {
			return problem("users/"+id, "This administrator is not in the list of people.")
		}
	}
	if len(p.Admins) == 0 && len(bootstrap) == 0 {
		return problem("", "Keep at least one administrator: make someone an administrator before saving.")
	}
	for name, r := range p.Roles {
		for _, v := range r.Verbs {
			if !slices.Contains(verbs, v) {
				return problem("roles/"+name, "A role can only allow viewing, editing, administering, reviewing, managing the portals, and reading or writing the strategy.")
			}
		}
		if name == "viewer" && !slices.Equal(r.Verbs, []string{"view"}) {
			return problem("roles/"+name, "The viewer role is built in and cannot be changed.")
		}
		if name == "editor" && !slices.Equal(r.Verbs, []string{"view", "edit"}) {
			return problem("roles/"+name, "The editor role is built in and cannot be changed.")
		}
		if name == "reviewer" && !slices.Equal(r.Verbs, []string{"review"}) {
			return problem("roles/"+name, "cannot redefine reviewer")
		}
		if name == verbPortal && !ownPortal && !slices.Equal(r.Verbs, portalVerbs) {
			return problem("roles/"+name, "The portal role is built in and cannot be changed.")
		}
	}
	for i, b := range p.Bindings {
		if _, ok := p.role(b.Role); !ok {
			return problem(fmt.Sprintf("bindings/%d", i), "This role does not exist.")
		}
		for _, id := range b.Users {
			if _, ok := p.Users[id]; !ok {
				return problem(fmt.Sprintf("bindings/%d", i), "This person is not in the list of people.")
			}
		}
		for _, g := range b.Groups {
			prefix, value, ok := strings.Cut(g, ":")
			if !ok || value == "" || (prefix != "domain" && prefix != "github-org") {
				return problem(fmt.Sprintf("bindings/%d", i), "A group is an email domain or a GitHub organization.")
			}
		}
	}
	return nil
}

// Problem locates a validation error in the policy editor.
type Problem struct {
	Path   string `json:"path"`
	Detail string `json:"detail"`
}

func (p Problem) Error() string         { return p.Detail }
func problem(path, detail string) error { return Problem{Path: path, Detail: detail} }

// MarshalJSON keeps empty policy collections usable by clients.
func (p Policy) MarshalJSON() ([]byte, error) {
	type plain Policy
	if p.Users == nil {
		p.Users = map[string]User{}
	}
	if p.Admins == nil {
		p.Admins = []string{}
	}
	if p.Bindings == nil {
		p.Bindings = []Binding{}
	}
	roles := map[string]Role{}
	for name, role := range p.Roles {
		if role.Verbs == nil {
			role.Verbs = []string{}
		}
		roles[name] = role
	}
	p.Roles = roles
	return json.Marshal(plain(p))
}
