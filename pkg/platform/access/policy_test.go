package access

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestPolicy(t *testing.T) {
	p := Policy{Users: map[string]User{"tim": {GitHub: "octocat", Emails: []string{"tim@example.com"}}, "anna": {Emails: []string{"anna@example.com"}}}, Admins: []string{"tim"}, Bindings: []Binding{{Role: "editor", Users: []string{"anna"}}, {Role: "viewer", Groups: []string{"domain:team.example"}}}}
	for _, tc := range []struct {
		principal                string
		emails                   []string
		user                     string
		admit, view, edit, admin bool
	}{
		{"github:octocat", nil, "tim", true, true, true, true},
		{"oidc:tim@example.com", []string{"tim@example.com"}, "tim", true, true, true, true},
		{"oidc:anna@example.com", []string{"anna@example.com"}, "anna", true, true, true, false},
		{"oidc:guest@team.example", []string{"guest@team.example"}, "oidc:guest", true, true, false, false},
		{"github:stranger", nil, "", false, false, false, false},
	} {
		g := p.Resolve(tc.principal, tc.emails, nil, nil)
		if g.User != tc.user || g.Admitted != tc.admit || g.View != tc.view || g.Edit != tc.edit || g.Admin != tc.admin {
			t.Errorf("%s: %+v", tc.principal, g)
		}
	}
	g := (Policy{}).Resolve("github:first", nil, nil, []string{"github:first"})
	if !g.Admin || g.User != "first" {
		t.Fatal(g)
	}
}
func TestValidation(t *testing.T) {
	for name, p := range map[string]Policy{
		"unknown role":       {Bindings: []Binding{{Role: "missing"}}},
		"duplicate identity": {Users: map[string]User{"a": {GitHub: "same"}, "b": {GitHub: "same"}}},
		"lockout":            {},
		"unknown admin":      {Admins: []string{"missing"}},
	} {
		if err := p.Validate(nil); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	if err := (Policy{}).Validate([]string{"github:root"}); err != nil {
		t.Fatal(err)
	}
}

func TestCustomAdminDoesNotImplyEdit(t *testing.T) {
	p := Policy{Users: map[string]User{"approver": {GitHub: "approver"}}, Roles: map[string]Role{"approver": {Verbs: []string{"view", "admin"}}}, Bindings: []Binding{{Role: "approver", Users: []string{"approver"}}}}
	g := p.Resolve("github:approver", nil, nil, nil)
	if !g.Admin || !g.View || g.Edit {
		t.Fatalf("admin verb must not bypass separate edit requirement: %+v", g)
	}
}

func TestEmptyCollectionsMarshal(t *testing.T) {
	p := Policy{Roles: map[string]Role{"empty": {}}}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "null") || !strings.Contains(string(raw), `"verbs":[]`) {
		t.Fatal(string(raw))
	}
	var roundTrip Policy
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if roundTrip.Users == nil || roundTrip.Admins == nil || roundTrip.Bindings == nil || roundTrip.Roles == nil {
		t.Fatal("empty collections are missing")
	}
}

func TestUserDisplayName(t *testing.T) {
	base := func(name string) Policy {
		return Policy{Users: map[string]User{"tim": {Name: name, GitHub: "tym83"}, "leo": {Emails: []string{"leo@x.io"}}}, Admins: []string{"tim"}}
	}
	for name, ok := range map[string]bool{
		"":                      true,
		"Timur Tukaev":          true,
		"Тимур Тукаев":          true,
		strings.Repeat("я", 80): true,
		strings.Repeat("я", 81): false,
		"Tim\nTukaev":           false,
		"<b>Tim</b>":            false,
		"Tim\u0007":             false,
	} {
		err := base(name).Validate(nil)
		if (err == nil) != ok {
			t.Errorf("%q: %v", name, err)
		}
		if err != nil {
			var p Problem
			if isProblem := errors.As(err, &p); !isProblem || p.Path != "users/tim" || !strings.HasSuffix(p.Detail, ".") {
				t.Errorf("%q: the problem points at the user in a sentence: %+v", name, err)
			}
		}
	}
	names := base(" Timur Tukaev ").DisplayNames()
	if len(names) != 1 || names["tim"] != "Timur Tukaev" {
		t.Fatalf("display names: %v", names)
	}
	out, _ := json.Marshal(base("Timur"))
	var back Policy
	if err := json.Unmarshal(out, &back); err != nil || back.Users["tim"].Name != "Timur" {
		t.Fatalf("the name survives the round trip: %s %v", out, err)
	}
}

func TestReviewerRole(t *testing.T) {
	p := Policy{Users: map[string]User{"rev": {GitHub: "rev"}, "both": {GitHub: "both"}, "root": {GitHub: "root"}}, Admins: []string{"root"},
		Bindings: []Binding{{Role: "reviewer", Users: []string{"rev", "both"}}, {Role: "viewer", Users: []string{"both"}}}}
	if err := p.Validate(nil); err != nil {
		t.Fatal(err)
	}
	g := p.Resolve("github:rev", nil, nil, nil)
	if !g.Admitted || !g.Review || g.View || g.Edit || g.Admin || g.Role() != "reviewer" || g.User != "rev" {
		t.Fatalf("reviewer: %+v %s", g, g.Role())
	}
	if g := p.Resolve("github:both", nil, nil, nil); !g.View || !g.Review || g.Role() != "viewer" {
		t.Fatalf("a viewer who also reviews: %+v", g)
	}
	if g := p.Resolve("github:root", nil, nil, nil); g.Role() != "admin" {
		t.Fatalf("admin: %+v", g)
	}
	if (Grant{}).Role() != "" {
		t.Fatal("no grant, no role")
	}
	bad := p
	bad.Roles = map[string]Role{"reviewer": {Verbs: []string{"view"}}}
	if err := bad.Validate(nil); err == nil {
		t.Fatal("reviewer redefined")
	}
	custom := p
	custom.Roles = map[string]Role{"committee": {Verbs: []string{"review", "view"}}}
	if err := custom.Validate(nil); err != nil {
		t.Fatalf("a custom role with review: %v", err)
	}
}

func TestSeatsAreTheUsersWhoCanWork(t *testing.T) {
	p := Policy{
		Users:  map[string]User{"tim": {GitHub: "tim"}, "olya": {GitHub: "olya"}, "max": {GitHub: "max"}, "petra": {GitHub: "petra"}, "ops": {GitHub: "ops"}, "ann": {GitHub: "ann"}},
		Admins: []string{"tim", "ghost"},
		Bindings: []Binding{
			{Role: "editor", Users: []string{"olya"}},
			{Role: "viewer", Users: []string{"max"}},
			{Role: "reviewer", Users: []string{"petra"}},
			{Role: "operator", Users: []string{"ops"}},
			{Role: "editor", Groups: []string{"domain:aenix.io"}},
			{Role: "nosuchrole", Users: []string{"ann"}},
		},
		Roles: map[string]Role{"operator": {Verbs: []string{"view", "admin"}}},
	}
	if got := p.Seats(); !slices.Equal(got, []string{"olya", "ops", "tim"}) {
		t.Fatalf("seats: %v", got)
	}
}

// TestPortalRight: only the role, a custom role with the verb and the
// administrator's right decide what guests see.
func TestPortalRight(t *testing.T) {
	p := Policy{
		Users:    map[string]User{"adm": {GitHub: "adm"}, "vera": {GitHub: "Vera"}, "ed": {GitHub: "ed"}, "guard": {Emails: []string{"Guard@x.example"}}, "out": {GitHub: "out"}, "mailonly": {Emails: []string{"m@x.example"}}},
		Admins:   []string{"adm"},
		Bindings: []Binding{{Role: "portal", Users: []string{"vera"}}, {Role: "editor", Users: []string{"ed", "mailonly"}}, {Role: "gate", Users: []string{"guard"}}},
		Roles:    map[string]Role{"gate": {Verbs: []string{"portal"}}},
	}
	if err := p.Validate(nil); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]Grant{
		"adm": {View: true, Edit: true, Admin: true, Portal: true, StrategyRead: true, StrategyWrite: true}, "vera": {View: true, Edit: true, Portal: true},
		"ed": {View: true, Edit: true}, "guard": {View: true, Portal: true}, "out": {},
	} {
		want.User, want.Admitted = id, true
		// An empty bootstrap principal, as an unset variable gives, is nobody.
		if g := p.GrantOf(id, []string{""}); g != want {
			t.Errorf("%s: %+v, want %+v", id, g, want)
		}
	}
	if g := p.GrantOf("mailonly", []string{""}); g.Admin || g.Portal {
		t.Errorf("a user without a GitHub login became %+v", g)
	}
	if g := p.GrantOf("stranger", nil); g != (Grant{}) {
		t.Errorf("a stranger: %+v", g)
	}
	if g := p.GrantOf("boot", []string{"github:boot"}); !g.Portal {
		t.Errorf("a bootstrap administrator: %+v", g)
	}
	p.Roles["portal"] = Role{Verbs: []string{"view"}}
	if err := p.Validate(nil); err == nil {
		t.Error("the built-in role was redefined")
	}
}

// TestOwnRoleNamedPortal: a policy that had its own role of this name before
// there was a built-in one keeps what it means, in every way it is read.
func TestOwnRoleNamedPortal(t *testing.T) {
	old := Policy{
		Users:    map[string]User{"adm": {GitHub: "adm"}, "u": {GitHub: "u"}, "v": {GitHub: "v"}},
		Admins:   []string{"adm"},
		Roles:    map[string]Role{"portal": {Verbs: []string{"view"}}},
		Bindings: []Binding{{Role: "portal", Users: []string{"u"}}, {Role: "portal", Groups: []string{"domain:x.example"}}},
	}
	want := Grant{User: "u", Admitted: true, View: true}
	if g := old.GrantOf("u", nil); g != want {
		t.Errorf("the role grew into %+v", g)
	}
	if g := old.Resolve("oidc:a@x.example", []string{"a@x.example"}, nil, nil); !g.View || g.Edit || g.Portal {
		t.Errorf("the group's role grew into %+v", g)
	}
	if s := old.Seats(); !slices.Equal(s, []string{"adm"}) {
		t.Errorf("seats %v", s)
	}
	with := func(change func(*Policy)) Policy {
		p := old
		p.Roles = map[string]Role{"portal": old.Roles["portal"]}
		p.Bindings = slices.Clone(old.Bindings)
		change(&p)
		return p
	}
	builtIn := Policy{Users: old.Users, Admins: old.Admins}
	for _, c := range []struct {
		name string
		from Policy
		to   Policy
		path string // of the refusal, "" for none
	}{
		{"nothing changes", old, old, ""},
		{"the role is changed", old, with(func(p *Policy) { p.Roles["portal"] = Role{Verbs: []string{"view", "admin"}} }), ""},
		{"an unknown verb", old, with(func(p *Policy) { p.Roles["portal"] = Role{Verbs: []string{"fly"}} }), "roles/portal"},
		{"the role goes while people have it", old, with(func(p *Policy) { delete(p.Roles, "portal") }), "bindings/0"},
		{"the role goes while a group has it", old, with(func(p *Policy) { delete(p.Roles, "portal"); p.Bindings = p.Bindings[1:] }), "bindings/0"},
		{"the role goes with its people", old, with(func(p *Policy) {
			delete(p.Roles, "portal")
			p.Bindings = []Binding{{Role: "viewer", Users: []string{"u"}}, {Role: "portal", Users: []string{"v"}}}
		}), ""},
		{"a new role of this name", builtIn, old, "roles/portal"},
	} {
		err := c.to.ValidateChange(c.from, nil)
		var p Problem
		if errors.As(err, &p) != (c.path != "") || p.Path != c.path {
			t.Errorf("%s: %v at %q, want %q", c.name, err, p.Path, c.path)
		}
	}
}
