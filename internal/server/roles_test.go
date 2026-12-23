package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// rolesWorld is a server with an admin (root), an editor, a viewer, a
// reviewer named on one call for papers (rev), a reviewer named on none
// (idle) and a signed-in stranger without a seat.
type rolesWorld struct {
	s   *Server
	ids map[string]string
}

func newRolesWorld(t *testing.T) rolesWorld {
	t.Helper()
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"editor": {GitHub: "editor"}, "viewer": {GitHub: "viewer"}, "rev": {GitHub: "rev"}, "idle": {GitHub: "idle"}},
		Bindings: []access.Binding{{Role: "editor", Users: []string{"editor"}}, {Role: "viewer", Users: []string{"viewer"}}, {Role: "reviewer", Users: []string{"rev", "idle"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	fields := []model.FormField{
		{Key: "name", Label: "Name", Type: model.FieldText, MapsTo: "person.name"},
		{Key: "email", Label: "Email", Type: model.FieldEmail, MapsTo: "person.email"},
		{Key: "talk_title", Label: "Title", Type: model.FieldText, MapsTo: "deal.title"},
		{Key: "abstract", Label: "Abstract", Type: model.FieldTextarea},
	}
	cfp := model.Form{ID: "cfp", Slug: "cfp", Title: "CFP", Fields: fields, Review: true, Reviewers: []string{"rev"}, Active: true,
		Notify: []string{"tim@aenix.io"}, Target: model.FormTarget{Kind: model.TargetNone}}
	other := model.Form{ID: "other", Slug: "other", Title: "Other CFP", Fields: fields, Review: true, Active: true, Target: model.FormTarget{Kind: model.TargetNone}}
	subs := []model.Submission{
		{ID: "s1", FormID: "cfp", At: "2026-12-01T10:00:00Z", Status: model.SubmissionNew, PersonID: "p1",
			Answers: map[string]any{"name": "Anna Berg", "email": "anna@acme.com", "talk_title": "VMs on Kubernetes", "abstract": "How"}},
		{ID: "s2", FormID: "cfp", At: "2026-12-02T10:00:00Z", Status: model.SubmissionSpam, Answers: map[string]any{"name": "Bot"}},
		{ID: "s3", FormID: "other", At: "2026-12-02T10:00:00Z", Status: model.SubmissionNew, Answers: map[string]any{"name": "Carl", "talk_title": "Other"}},
	}
	if err := f.Store.Apply("root", "forms", store.Change{CRM: store.CRMChange{Forms: []model.Form{cfp, other}, Submissions: subs}}); err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><div id=root></div>")}}
	s := New(Config{PublicURL: "https://market.test", Admins: []string{"github:root"}, UI: ui}, f.Svc)
	ids := map[string]string{}
	for _, login := range []string{"root", "editor", "viewer", "rev", "idle", "stranger"} {
		ids[login] = s.putSession(persistedSession{Principal: "github:" + login, Created: time.Now()})
	}
	return rolesWorld{s: s, ids: ids}
}

func (w rolesWorld) call(user, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Origin", "https://market.test")
	if user != "" {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: w.ids[user]})
	}
	rec := httptest.NewRecorder()
	w.s.Handler().ServeHTTP(rec, r)
	return rec
}

// TestReviewerRole: a reviewer reaches only the CFP review of the forms
// naming them, blind, and nothing else of the CRM.
func TestReviewerRole(t *testing.T) {
	w := newRolesWorld(t)
	for _, tc := range []struct {
		user, method, path string
		want               int
	}{
		{"rev", "GET", "/api/crm/forms", 200}, {"rev", "GET", "/api/crm/forms/cfp", 200}, {"rev", "GET", "/api/crm/forms/other", 404},
		{"rev", "GET", "/api/crm/submissions?form=cfp", 200}, {"rev", "GET", "/api/crm/submissions?form=other", 404},
		{"rev", "GET", "/api/crm/submissions/s1", 200}, {"rev", "GET", "/api/crm/submissions/s2", 404}, {"rev", "GET", "/api/crm/submissions/s3", 404},
		{"rev", "POST", "/api/crm/submissions/s3/review", 404}, {"rev", "POST", "/api/crm/submissions/s1/status", 403},
		{"rev", "GET", "/api/me", 200}, {"rev", "POST", "/api/crm/submissions/s1/conflict", 204}, {"rev", "DELETE", "/api/crm/submissions/s1/conflict", 204},
		{"rev", "POST", "/api/crm/submissions/s3/conflict", 404}, {"rev", "POST", "/api/crm/submissions/s1/confirmation", 403},
		{"rev", "GET", "/api/crm/deals", 403}, {"rev", "GET", "/api/crm/mail/threads", 403}, {"rev", "GET", "/api/crm/dashboard", 403},
		{"rev", "GET", "/api/crm/notifications", 403}, {"rev", "GET", "/api/crm/config", 403}, {"rev", "POST", "/api/companies", 403},
		{"rev", "GET", "/api/crm/timeline?company_id=x", 403}, {"rev", "GET", "/api/files/x", 403}, {"rev", "PUT", "/api/crm/forms/cfp", 403},
		{"rev", "GET", "/", 200}, {"stranger", "GET", "/", 403}, {"stranger", "GET", "/api/crm/forms", 403},
		{"idle", "GET", "/api/crm/submissions/s1", 404},
		{"viewer", "GET", "/api/crm/submissions/s3", 200}, {"viewer", "POST", "/api/crm/submissions/s1/review", 403},
	} {
		body := `{}`
		if strings.HasSuffix(tc.path, "/review") {
			body = `{"score":4}`
		}
		if rec := w.call(tc.user, tc.method, tc.path, body); rec.Code != tc.want {
			t.Errorf("%+v: %d %s", tc, rec.Code, rec.Body.String())
		}
	}

	var forms []map[string]any
	_ = json.Unmarshal(w.call("rev", "GET", "/api/crm/forms", "").Body.Bytes(), &forms)
	if len(forms) != 1 || forms[0]["id"] != "cfp" || forms[0]["notify"] != nil || forms[0]["target"] != nil && forms[0]["target"].(map[string]any)["kind"] != "" {
		t.Fatalf("the reviewer's forms: %v", forms)
	}
	var subs []map[string]any
	_ = json.Unmarshal(w.call("rev", "GET", "/api/crm/submissions?form=cfp", "").Body.Bytes(), &subs)
	if len(subs) != 1 || subs[0]["id"] != "s1" {
		t.Fatalf("the reviewer's submissions (no spam): %v", subs)
	}
	one := subs[0]
	answers := one["answers"].(map[string]any)
	if answers["name"] != nil || answers["email"] != nil || answers["talk_title"] != "VMs on Kubernetes" || one["ip"] != nil || one["person_id"] != nil {
		t.Fatalf("the speaker is hidden: %v", one)
	}
	if body := w.call("rev", "GET", "/api/crm/submissions?form=cfp&q=anna", "").Body.String(); strings.Contains(body, "s1") {
		t.Fatalf("a search finds the speaker through hidden answers: %s", body)
	}
	rec := w.call("rev", "POST", "/api/crm/submissions/s1/review", `{"score":4,"comment":"good"}`)
	var scored map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &scored)
	if rec.Code != 200 || scored["my_review"].(map[string]any)["score"] != 4.0 || scored["answers"].(map[string]any)["email"] != nil {
		t.Fatalf("the reviewer scores: %d %v", rec.Code, scored)
	}
	var st map[string]any
	_ = json.Unmarshal(w.call("rev", "GET", "/api/state", "").Body.Bytes(), &st)
	if st["role"] != "reviewer" || st["me"] != "rev" || st["companies"] != nil || st["can_write"] != false {
		t.Fatalf("the reviewer's state: %v", st)
	}
}

// TestOwnAccess: GET /api/access answers everyone signed in with their
// own login and role; the policy stays the admins'.
func TestOwnAccess(t *testing.T) {
	w := newRolesWorld(t)
	for user, want := range map[string]string{"root": "admin", "editor": "editor", "viewer": "viewer", "rev": "reviewer", "stranger": ""} {
		rec := w.call(user, "GET", "/api/access", "")
		var a map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &a)
		if rec.Code != 200 || a["role"] != want || (user != "stranger" && a["login"] != user) {
			t.Errorf("%s: %d %v", user, rec.Code, a)
		}
		if code := w.call(user, "GET", "/api/access/policy", "").Code; (user == "root") != (code == 200) {
			t.Errorf("%s reads the policy: %d", user, code)
		}
	}
	if code := w.call("", "GET", "/api/access", "").Code; code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
}

// TestMailboxRoutesForEditors: the mailbox routes are no longer the
// admins' alone; the refresh of every mailbox still is.
func TestMailboxRoutesForEditors(t *testing.T) {
	w := newRolesWorld(t)
	for _, tc := range []struct {
		user, method, path string
		want               int
	}{
		// Without a mail provider the sign-in cannot start, but it is no
		// longer refused as admin-only.
		{"editor", "POST", "/api/mailboxes/connect", 412}, {"viewer", "POST", "/api/mailboxes/connect", 403},
		{"editor", "PATCH", "/api/mailboxes/none", 404}, {"editor", "POST", "/api/mailboxes/refresh", 403},
	} {
		body := `{"email":"editor@aenix.io"}`
		if tc.method == "PATCH" {
			body = `{"paused":true}`
		}
		rec := w.call(tc.user, tc.method, tc.path, body)
		if rec.Code != tc.want || strings.Contains(rec.Body.String(), "adminRequired") != (tc.want == 403 && tc.user == "editor") {
			t.Errorf("%+v: %d %s", tc, rec.Code, rec.Body.String())
		}
	}
}

// TestSecurityHeaders: the application's pages may not be framed and
// carry a content security policy; the public forms and media keep their
// own; the browser view is framed by the application only.
func TestSecurityHeaders(t *testing.T) {
	w := newRolesWorld(t)
	page := w.call("root", "GET", "/crm/deals", "")
	h := page.Header()
	if page.Code != 200 || h.Get("X-Frame-Options") != "DENY" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
		!strings.Contains(h.Get("Content-Security-Policy"), "default-src 'self'") || h.Get("Referrer-Policy") != "same-origin" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("app page: %d %v", page.Code, h)
	}
	if h := w.call("root", "GET", "/api/state", "").Header(); h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("API: %v", h)
	}
	if h := w.call("", "GET", "/auth/login", "").Header(); h.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("sign-in page: %v", h)
	}
	if h := w.call("", "GET", "/f/cfp", "").Header(); h.Get("X-Frame-Options") != "" || strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("a public form keeps its own headers: %v", h)
	}
	if h := w.call("root", "GET", "/content/browser-view/", "").Header(); h.Get("X-Frame-Options") != "SAMEORIGIN" || h.Get("Content-Security-Policy") != "frame-ancestors 'self'" {
		t.Fatalf("browser view: %v", h)
	}
}

// TestAuditLog: exports are recorded on the server and need edit access;
// sign-outs are recorded; admins read the log.
func TestAuditLog(t *testing.T) {
	w := newRolesWorld(t)
	if rec := w.call("viewer", "POST", "/api/crm/exports", `{"entity":"people","count":8412}`); rec.Code != 403 {
		t.Fatalf("a viewer exports: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call("editor", "POST", "/api/crm/exports", `{"entity":"people","count":8412,"view":"All people"}`); rec.Code != 201 {
		t.Fatalf("an editor exports: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call("editor", "POST", "/api/crm/exports", `{"entity":"secrets","count":1}`); rec.Code != 400 {
		t.Fatalf("an unknown list: %d", rec.Code)
	}
	if rec := w.call("viewer", "POST", "/auth/logout", ""); rec.Code != http.StatusSeeOther {
		t.Fatalf("logout: %d", rec.Code)
	}
	if rec := w.call("editor", "GET", "/api/crm/audit", ""); rec.Code != 403 {
		t.Fatalf("an editor reads the log: %d", rec.Code)
	}
	rec := w.call("root", "GET", "/api/crm/audit", "")
	var log []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &log)
	kinds := map[string]map[string]any{}
	for _, e := range log {
		kinds[e["kind"].(string)] = e
	}
	ex, out := kinds["export"], kinds["sign_out"]
	if rec.Code != 200 || len(log) != 2 || ex["actor"] != "editor" || ex["what"] != "people" || ex["count"] != 8412.0 || ex["detail"] != "All people" ||
		out["actor"] != "viewer" || out["detail"] != "github:viewer" {
		t.Fatalf("log: %d %v", rec.Code, log)
	}
}
