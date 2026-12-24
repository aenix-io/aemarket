package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/crmbridge"
	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	portalmodel "github.com/aenix-io/aemarket/pkg/portal"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// portalModule is the module over the fixture. Its client portal is
// configured and does not answer.
func portalModule(t *testing.T, f *salestest.Fixture) *portal.Module {
	t.Helper()
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, []byte("client.crm.PLANTED-portal-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	gone := httptest.NewTLSServer(http.NotFoundHandler())
	gone.Close()
	m, err := portal.New(portal.Config{CRM: crmbridge.New(f.Svc, f.Store), DB: f.Store.DB(), Now: f.Svc.Now,
		Links: map[portalmodel.Face]portal.LinkConfig{portalmodel.Client: {URL: gone.URL, KeyFile: key}}})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// portalWorld adds to the MCP world a manager of the portals, one who may
// not edit the CRM, and a company with a person.
type portalWorld struct {
	*mcpWorld
	cookies map[string]string
	company model.Company
	anna    model.Person
}

func newPortalWorld(t *testing.T) *portalWorld {
	t.Helper()
	w := &portalWorld{mcpWorld: newMCPWorld(t), cookies: map[string]string{}}
	users, bindings := map[string]access.User{}, []access.Binding{}
	for login, role := range map[string]string{"editor": "editor", "viewer": "viewer", "vera": "portal", "guard": "gatekeeper"} {
		users[login] = access.User{GitHub: login}
		bindings = append(bindings, access.Binding{Role: role, Users: []string{login}})
	}
	p := access.Policy{Users: users, Bindings: bindings, Roles: map[string]access.Role{"gatekeeper": {Verbs: []string{"portal"}}}}
	if err := w.f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	for _, login := range []string{"root", "editor", "viewer", "vera", "guard"} {
		w.cookies[login] = w.s.putSession(persistedSession{Principal: "github:" + login, Created: time.Now()})
		w.tokens[login] = w.s.putSession(persistedSession{Principal: "github:" + login, Bearer: true, Created: time.Now()})
	}
	name, domain, email := "Acme", "acme.example", "anna@acme.example"
	w.company = salestest.Must[model.Company](t)(w.f.Svc.CreateCompany("root", service.CompanyInput{Name: &name, Domain: &domain}))
	person := "Anna"
	w.anna = salestest.Must[model.Person](t)(w.f.Svc.CreatePerson("root", service.PersonInput{Name: &person, Email: &email, CompanyID: &w.company.ID}))
	return w
}

// browser sends a request as a page of the CRM does; origin "" is none.
func (w *portalWorld) browser(login, origin, method, path, body string) (int, map[string]any) {
	w.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: w.s.gate.SessionCookie(), Value: w.cookies[login]})
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	w.s.Handler().ServeHTTP(rec, r)
	out := map[string]any{}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		w.t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	return rec.Code, out
}

const market = "https://market.test"

func (w *portalWorld) invitation() string {
	raw, err := json.Marshal(map[string]any{"face": "client", "person_id": w.anna.ID, "email": w.anna.Email})
	if err != nil {
		w.t.Fatal(err)
	}
	return string(raw)
}

// decisions are the routes that change what a guest sees.
func (w *portalWorld) decisions(member, space string) map[string]string {
	return map[string]string{
		"POST /api/portal/companies/" + w.company.ID + "/invitations": w.invitation(),
		"POST /api/portal/members/" + member + "/extend":              `{"days":365}`,
		"POST /api/portal/members/" + member + "/close":               `{}`,
		"PATCH /api/portal/spaces/" + space:                           `{"title":"CEO"}`,
		"POST /api/portal/spaces/" + space + "/close":                 `{}`,
		"POST /api/portal/links/client/confirm":                       `{"difference":"x"}`,
	}
}

// TestPortalDecisionsNeedBrowser: a token with every right, a page of
// another site and an account without the right decide nothing for a guest.
func TestPortalDecisionsNeedBrowser(t *testing.T) {
	w := newPortalWorld(t)
	code, made := w.browser("vera", market, "POST", "/api/portal/companies/"+w.company.ID+"/invitations", w.invitation())
	if code != http.StatusOK {
		t.Fatalf("the invitation: %d %v", code, made)
	}
	member, space := made["id"].(string), made["space_id"].(string)
	head := w.f.Store.Head()
	for route, body := range w.decisions(member, space) {
		method, path, _ := strings.Cut(route, " ")
		for _, login := range []string{"root", "vera"} {
			if rec := w.rest(w.tokens[login], method, path, body); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "browserRequired") {
				t.Errorf("%s with %s's token: %d %s", route, login, rec.Code, rec.Body)
			}
			// A program can write any Origin beside its token.
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+w.tokens[login])
			r.Header.Set("Origin", market)
			rec := httptest.NewRecorder()
			w.s.Handler().ServeHTTP(rec, r)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "browserRequired") {
				t.Errorf("%s with %s's token and our Origin: %d %s", route, login, rec.Code, rec.Body)
			}
		}
		for _, origin := range []string{"", "null", "https://evil.test", market + ".evil.test"} {
			if code, out := w.browser("vera", origin, method, path, body); code != http.StatusForbidden {
				t.Errorf("%s from %q: %d %v", route, origin, code, out)
			}
		}
		for _, login := range []string{"editor", "viewer"} {
			if code, out := w.browser(login, market, method, path, body); code != http.StatusForbidden {
				t.Errorf("%s as %s: %d %v", route, login, code, out)
			}
		}
	}
	if code, _ := w.browser("vera", market, "POST", "/api/portal/links/client/confirm", `{"difference":"x"}`); code != http.StatusForbidden {
		t.Errorf("a confirmation without the administrator's right: %d", code)
	}
	if w.f.Store.Head() != head {
		t.Error("a refused request changed the data")
	}
}

// TestPortalClosing: the portal of this test never answers, so nothing is
// said to be closed.
func TestPortalClosing(t *testing.T) {
	w := newPortalWorld(t)
	// Someone who manages the portals and may not edit the CRM.
	code, made := w.browser("guard", market, "POST", "/api/portal/companies/"+w.company.ID+"/invitations", w.invitation())
	if code != http.StatusOK {
		t.Fatalf("the invitation: %d %v", code, made)
	}
	if code, _ := w.browser("guard", market, "PATCH", "/api/companies/"+w.company.ID, `{"name":"Other"}`); code != http.StatusForbidden {
		t.Errorf("the portal right edits companies: %d", code)
	}
	code, out := w.browser("guard", market, "POST", "/api/portal/members/"+made["id"].(string)+"/close", `{}`)
	if code != http.StatusOK || out["closed"] != false || out["state"] != "revoked" || !strings.Contains(out["detail"].(string), "not confirmed") {
		t.Errorf("closing: %d %v", code, out)
	}
	_, tab := w.browser("viewer", "", "GET", "/api/portal/companies/"+w.company.ID, "")
	if tab["can_manage"] != false || len(tab["spaces"].([]any)) != 1 || len(tab["links"].([]any)) != 1 {
		t.Errorf("the tab: %v", tab)
	}
	if raw, _ := json.Marshal(tab); strings.Contains(string(raw), "PLANTED") {
		t.Errorf("the tab shows the portal's key: %s", raw)
	}
}

func TestPortalWarnings(t *testing.T) {
	w := newPortalWorld(t)
	free := "anna@gmail.com"
	if _, err := w.f.Svc.UpdatePerson("root", w.anna.ID, service.PersonInput{Email: &free}); err != nil {
		t.Fatal(err)
	}
	w.anna.Email = free
	code, out := w.browser("vera", market, "POST", "/api/portal/companies/"+w.company.ID+"/invitations", w.invitation())
	if ws, _ := out["warnings"].([]any); code != http.StatusConflict || out["code"] != "confirmAddress" || !slices.Equal(ws, []any{"free_mail"}) {
		t.Errorf("%d %v", code, out)
	}
}

// propose lets Vera's assistant propose an invitation.
func (w *portalWorld) propose(in map[string]any) (id, summary string) {
	w.t.Helper()
	w.ok("vera", "assistant_propose_portal_invite", map[string]any{"input": in, "reason": "She asked for the plan."})
	_, out := w.browser("vera", "", "GET", "/api/assistant/proposals?status=pending", "")
	p := out["proposals"].([]any)[0].(map[string]any)
	return p["id"].(string), p["summary"].(string)
}

// TestPortalAssistant: an assistant reads, closes and proposes; the
// proposal opens the access only when the user applies it in the browser.
func TestPortalAssistant(t *testing.T) {
	w := newPortalWorld(t)
	in := map[string]any{"company_id": w.company.ID, "person_id": w.anna.ID, "email": w.anna.Email, "face": "client"}
	if w.tools("editor")["assistant_propose_portal_invite"] != nil {
		t.Error("an editor without the right may propose an invitation")
	}
	id, summary := w.propose(in)
	if !strings.Contains(summary, "Invite Anna (anna@acme.example) of Acme to the client portal until") {
		t.Fatalf("the proposal: %s", summary)
	}
	spaces := func() string {
		_, text, _ := w.tool("vera", "crm_portal_space", map[string]any{"company_id": w.company.ID})
		return text
	}
	if strings.Contains(spaces(), "invited_at") {
		t.Fatal("the proposal let the person in")
	}
	apply := "/api/assistant/proposals/" + id + "/apply"
	if rec := w.rest(w.tokens["vera"], "POST", apply, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("applied with a token: %d", rec.Code)
	}
	if code, out := w.browser("vera", market, "POST", apply, ""); code != http.StatusOK {
		t.Fatalf("applying: %d %v", code, out)
	}
	_, tab := w.browser("vera", "", "GET", "/api/portal/companies/"+w.company.ID, "")
	member := tab["spaces"].([]any)[0].(map[string]any)["members"].([]any)[0].(map[string]any)["id"].(string)
	w.refused("editor", "crm_portal_revoke", map[string]any{"member_id": member}, "may not manage")
	if out := w.ok("vera", "crm_portal_revoke", map[string]any{"member_id": member}); out["state"] != "revoked" || out["closed"] != false {
		t.Errorf("closing: %v", out)
	}
}

// TestPortalProposalKeepsAddress: a card edited after the proposal was made
// does not move the invitation to the new address.
func TestPortalProposalKeepsAddress(t *testing.T) {
	w := newPortalWorld(t)
	in := map[string]any{"company_id": w.company.ID, "person_id": w.anna.ID, "email": w.anna.Email, "face": "client"}
	id, _ := w.propose(in)
	other := "mallory@acme.example"
	if _, err := w.f.Svc.UpdatePerson("editor", w.anna.ID, service.PersonInput{Email: &other}); err != nil {
		t.Fatal(err)
	}
	code, out := w.browser("vera", market, "POST", "/api/assistant/proposals/"+id+"/apply", "")
	if code == http.StatusOK || !strings.Contains(out["detail"].(string), "is mallory@acme.example now") {
		t.Errorf("applying after the card changed: %d %v", code, out)
	}
	// The proposals of the tests share a directory, which outlives them.
	if code, out := w.browser("vera", market, "POST", "/api/assistant/proposals/"+id+"/discard", `{}`); code != http.StatusOK {
		t.Errorf("discarding: %d %v", code, out)
	}
}
