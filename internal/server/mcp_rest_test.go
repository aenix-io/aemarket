package server

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// TestMCPFormsAndSettings: an admin's Claude makes a form, changes only
// what it names, sees it, and sets the CRM's mail; an editor does not.
func TestMCPFormsAndSettings(t *testing.T) {
	w := newMCPWorld(t)
	form := map[string]any{"action": "create", "slug": "ebook", "title": "E-book", "active": true, "thank_you": "Thanks!",
		"target":        map[string]any{"kind": "lead", "source": "inbound"},
		"fields":        []any{map[string]any{"key": "email", "label": "Email", "type": "email", "required": true, "maps_to": "person.email"}},
		"decision_mail": map[string]any{}}
	w.refused("editor", "crm_form_save", form, "adminRequired")
	w.refused("viewer", "crm_form_save", form, "readOnly")
	delete(form, "decision_mail")
	made := w.ok("root", "crm_form_save", form)
	if made["id"] == "" || made["created_by"] != "root" {
		t.Fatalf("created: %v", made)
	}
	// The fields left out of an update stay.
	upd := w.ok("root", "crm_form_save", map[string]any{"action": "update", "form": "ebook", "title": "The e-book", "active": false})
	if upd["title"] != "The e-book" || upd["active"] == true || upd["thank_you"] != "Thanks!" || len(upd["fields"].([]any)) != 1 ||
		upd["target"].(map[string]any)["kind"] != "lead" || upd["id"] != made["id"] || upd["created_at"] != made["created_at"] {
		t.Fatalf("updated: %v", upd)
	}
	html := w.ok("root", "crm_form_preview", map[string]any{"slug": "draft", "title": "Draft form", "fields": form["fields"], "target": form["target"]})
	if !strings.Contains(html["html"].(string), "Draft form") {
		t.Fatalf("preview: %v", html)
	}
	w.refused("root", "crm_form_save", map[string]any{"action": "update", "title": "No form"}, "give form")
	w.refused("root", "crm_form_save", map[string]any{"action": "create", "nonsense": 1}, "nonsense")
	w.refused("editor", "crm_form_delete", map[string]any{"form": "ebook", "confirmed": true}, "adminRequired")
	w.refused("root", "crm_form_delete", map[string]any{"form": "ebook"}, "confirmed: true")
	if out := w.ok("root", "crm_form_delete", map[string]any{"form": "ebook", "confirmed": true}); out["ok"] != true {
		t.Fatalf("deleted: %v", out)
	}
	w.refused("root", "crm_forms", map[string]any{"form": "ebook"}, "not on record")

	w.refused("editor", "crm_settings_save", map[string]any{"section": "settings", "settings": map[string]any{"service_mailbox": "mb1"}}, "adminRequired")
	w.ok("root", "crm_settings_save", map[string]any{"section": "settings", "settings": map[string]any{"service_mailbox": "mb1", "form_repeat_hours": 48}})
	set := w.ok("root", "crm_settings_save", map[string]any{"section": "settings", "settings": map[string]any{"remind_by_mail": true}})
	if set["service_mailbox"] != "mb1" || set["remind_by_mail"] != true || set["form_repeat_hours"] != 48.0 {
		t.Fatalf("a setting left out stays: %v", set)
	}
	before := w.f.Store.Data().CRM.Config.Lists
	w.ok("root", "crm_settings_save", map[string]any{"section": "lists", "lists": map[string]any{"sources": []any{"inbound", "podcast"}}})
	after := w.f.Store.Data().CRM.Config.Lists
	if strings.Join(after.Sources, ",") != "inbound,podcast" || strings.Join(after.LostReasons, ",") != strings.Join(before.LostReasons, ",") {
		t.Fatalf("lists: %+v", after)
	}
	w.refused("editor", "sales_settings_save", map[string]any{"stale_days": 9}, "adminRequired")
	was := w.f.Svc.Settings()
	w.ok("root", "sales_settings_save", map[string]any{"stale_days": 9})
	if now := w.f.Svc.Settings(); now.StaleDays != 9 || now.Currency != was.Currency || now.BatchSize != was.BatchSize {
		t.Fatalf("settings: %+v", now)
	}
}

// TestMCPMailboxesAndNotifications: a user's own mailbox and bell.
func TestMCPMailboxesAndNotifications(t *testing.T) {
	w := newMCPWorld(t)
	list := w.ok("viewer", "crm_mailboxes", nil)
	if len(list["items"].([]any)) != 1 {
		t.Fatalf("mailboxes: %v", list)
	}
	// Another user's mailbox is not an editor's to change.
	if _, text, failed := w.tool("editor", "crm_mailbox_update", map[string]any{"mailbox_id": "mb1", "paused": true}); !failed {
		t.Fatalf("an editor paused the admin's mailbox: %s", text)
	}
	if m := w.ok("root", "crm_mailbox_update", map[string]any{"mailbox_id": "mb1", "paused": true, "daily_cap": 5}); m["paused"] != true || m["daily_cap"] != 5.0 {
		t.Fatalf("mailbox: %v", m)
	}
	u := w.ok("editor", "crm_mailbox_connect", map[string]any{"action": "connect", "email": "editor@aenix.io"})
	if s, _ := u["url"].(string); !strings.Contains(s, "market.test") {
		t.Fatalf("the sign-in returns to the public address: %v", u)
	}
	w.refused("editor", "crm_mail_sync", map[string]any{"what": "health"}, "adminRequired")

	w.ok("editor", "crm_notifications", map[string]any{"what": "notifications", "all": true})
	if n := w.ok("editor", "crm_notifications_seen", map[string]any{"what": "notifications"}); n["seen"] != 0.0 {
		t.Fatalf("seen: %v", n)
	}
	w.refused("viewer", "crm_notifications_seen", map[string]any{"what": "notifications"}, "readOnly")
}

// TestMCPRecordsAndAudit: a record is made, changed on its version, deleted
// and brought back, each under the caller's name; filters reach REST.
func TestMCPRecordsAndAudit(t *testing.T) {
	w := newMCPWorld(t)
	co := w.ok("editor", "sales_create", map[string]any{"kind": "company", "company": map[string]any{"name": "Acme", "segment": "dream100"}})
	w.ok("editor", "sales_create", map[string]any{"kind": "company", "company": map[string]any{"name": "Globex", "segment": "integrator"}})
	id := co["id"].(string)
	if l := w.ok("viewer", "crm_companies", map[string]any{"what": "list", "segment": []any{"dream100"}, "open_deal": false}); l["total"] != 1.0 {
		t.Fatalf("filtered: %v", l)
	}
	if l := w.ok("viewer", "crm_companies", map[string]any{"what": "list", "open_deal": true}); l["total"] != 0.0 {
		t.Fatalf("with a deal: %v", l)
	}
	w.refused("viewer", "crm_companies", map[string]any{"what": "record"}, "give id")
	w.refused("viewer", "crm_companies", map[string]any{"what": "record", "id": ".."}, "not valid")
	w.refused("viewer", "crm_companies", map[string]any{"what": "record", "id": "x/../" + id}, "404")

	note := w.ok("editor", "crm_add_note", map[string]any{"company_id": id, "body": "First"})
	if n := w.ok("editor", "crm_update_note", map[string]any{"note_id": note["id"], "body": "Second"}); n["body"] != "Second" {
		t.Fatalf("note: %v", n)
	}
	w.refused("viewer", "crm_delete", map[string]any{"kind": "note", "id": note["id"]}, "readOnly")
	w.ok("editor", "sales_delete", map[string]any{"kind": "company", "id": id})
	trash := w.ok("editor", "crm_trash", map[string]any{"what": "deleted"})["items"].([]any)
	entry := trash[0].(map[string]any)
	if entry["by"] != "editor" || entry["record_id"] != id {
		t.Fatalf("trash: %v", trash)
	}
	w.ok("editor", "crm_undo", map[string]any{"undo_id": entry["id"]})
	w.ok("viewer", "crm_companies", map[string]any{"what": "record", "id": id})

	// The audit log names the caller, as it does over REST.
	per := w.ok("editor", "sales_create", map[string]any{"kind": "person", "person": map[string]any{"name": "Anna", "company_id": id}})
	w.refused("editor", "crm_person_export", map[string]any{"person_id": per["id"]}, "adminRequired")
	_, text, failed := w.tool("root", "crm_person_export", map[string]any{"person_id": per["id"]})
	var res struct {
		Content []struct {
			Resource struct {
				Blob []byte `json:"blob"`
			} `json:"resource"`
		} `json:"content"`
	}
	if err := json.Unmarshal([]byte(text), &res); err != nil || failed || len(res.Content) != 2 {
		t.Fatalf("export: %v %s", err, text)
	}
	if z, err := zip.NewReader(bytes.NewReader(res.Content[1].Resource.Blob), int64(len(res.Content[1].Resource.Blob))); err != nil || z.File[0].Name != "person.json" {
		t.Fatalf("the export is not the zip: %v", err)
	}
	log := w.ok("root", "crm_audit_log", map[string]any{"kind": "export"})["items"].([]any)
	if len(log) != 1 || log[0].(map[string]any)["actor"] != "root" {
		t.Fatalf("audit: %v", log)
	}
	w.refused("root", "crm_person_erase", map[string]any{"person_id": per["id"], "reason": "DSR-1"}, "confirmed: true")
	w.ok("root", "crm_person_erase", map[string]any{"person_id": per["id"], "reason": "DSR-1", "confirmed": true})
	if l := w.ok("root", "crm_people", map[string]any{"what": "list"}); l["total"] != 0.0 {
		t.Fatalf("erased: %v", l)
	}

	parts := w.ok("viewer", "sales_state", nil)["parts"].([]any)
	if len(parts) < 10 {
		t.Fatalf("parts: %v", parts)
	}
	if st := w.ok("viewer", "sales_state", map[string]any{"parts": []any{"companies"}}); len(st) != 1 || len(st["companies"].([]any)) != 2 {
		t.Fatalf("one part: %v", st)
	}
	w.refused("viewer", "sales_state", map[string]any{"parts": []any{"nope"}}, "no part")
	// Forgetting whom to enrol must not enrol everyone.
	w.refused("editor", "sales_sequence_enrol", map[string]any{"playbook": "x"}, "give company_ids")
}

// TestMCPFiles: a file goes in and comes out, as a picture or a text.
func TestMCPFiles(t *testing.T) {
	w := newMCPWorld(t)
	blobs, err := blobstore.New(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	w.f.Svc.Files = blobs
	co := w.ok("editor", "sales_create", map[string]any{"kind": "company", "company": map[string]any{"name": "Acme"}})
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 32)
	up := map[string]any{"name": "logo.png", "company_id": co["id"], "content_base64": base64.StdEncoding.EncodeToString([]byte(png))}
	w.refused("viewer", "crm_file_upload", up, "readOnly")
	f := w.ok("editor", "crm_file_upload", up)
	if f["name"] != "logo.png" || f["company_id"] != co["id"] {
		t.Fatalf("uploaded: %v", f)
	}
	if _, text, failed := w.tool("viewer", "crm_file", map[string]any{"file_id": f["id"]}); failed || !strings.Contains(text, `"type":"image"`) || !strings.Contains(text, base64.StdEncoding.EncodeToString([]byte(png))) {
		t.Fatalf("picture: %s", text)
	}
	txt := w.ok("editor", "crm_file_upload", map[string]any{"name": "a.txt", "company_id": co["id"], "text": "hello"})
	if _, text, _ := w.tool("viewer", "crm_file", map[string]any{"file_id": txt["id"]}); !strings.Contains(text, "hello") {
		t.Fatalf("text: %s", text)
	}
}

// TestMCPAccessPolicy: the policy is an admin's, needs confirmation, and
// the check that an admin does not lock themselves out holds over MCP.
func TestMCPAccessPolicy(t *testing.T) {
	w := newMCPWorld(t)
	w.refused("editor", "crm_access", map[string]any{"what": "policy"}, "adminRequired")
	p := w.ok("root", "crm_access", map[string]any{"what": "policy"})
	users := p["users"].(map[string]any)
	users["boss"] = map[string]any{"github": "boss"}
	p["admins"] = []any{"boss"}
	w.refused("root", "crm_access_policy_save", map[string]any{"policy": p}, "confirmed: true")
	w.ok("root", "crm_access_policy_save", map[string]any{"policy": p, "confirmed": true})
	w.tokens["boss"] = w.s.putSession(persistedSession{Principal: "github:boss", Bearer: true, Created: time.Now()})
	p["admins"] = []any{}
	w.refused("boss", "crm_access_policy_save", map[string]any{"policy": p, "confirmed": true}, "confirmAccessLoss")
	w.ok("boss", "crm_access_policy_save", map[string]any{"policy": p, "confirmed": true, "confirm_access_loss": true})
	w.refused("boss", "crm_whoami", map[string]any{"what": "me"}, "")
}

// TestMCPNeverMoreThanREST: the tools written by hand that let an editor or
// a viewer do what REST refuses them.
func TestMCPNeverMoreThanREST(t *testing.T) {
	w := newMCPWorld(t)
	legit := map[string]any{"legitimate_interest": true}
	w.refused("editor", "crm_campaign_draft", map[string]any{"brief": "News", "audience": legit}, "only an admin")
	c := w.ok("editor", "crm_campaign_draft", map[string]any{"brief": "News"})["campaign"].(map[string]any)
	w.refused("editor", "crm_campaign_draft", map[string]any{"campaign_id": c["id"], "brief": "News", "audience": legit}, "only an admin")
	w.refused("editor", "crm_campaign_save", map[string]any{"action": "update", "campaign_id": c["id"], "audience": legit}, "adminRequired")
	w.ok("root", "crm_campaign_draft", map[string]any{"campaign_id": c["id"], "brief": "News", "audience": legit})
	w.refused("viewer", "sales_import", map[string]any{"segment": "dream100", "dry_run": true, "companies": []any{}}, "cannot write")
	// What only reads is a viewer's on both sides.
	for _, path := range []string{"/api/content/checks", "/api/crm/mail/draft", "/api/crm/campaigns/audience", "/api/crm/forms/preview"} {
		if rec := w.rest(w.tokens["viewer"], "POST", path, "{}"); rec.Code == http.StatusForbidden {
			t.Errorf("a viewer's %s: %s", path, rec.Body)
		}
	}
}

// TestRESTBearer: REST takes the token /mcp takes, with the same identity
// and roles, needs no Origin with it, and refuses every other token.
func TestRESTBearer(t *testing.T) {
	w := newMCPWorld(t)
	for user, role := range map[string]string{"root": "admin", "editor": "editor", "viewer": "viewer", "rev": "reviewer"} {
		rec := w.rest(w.tokens[user], "GET", "/api/access", "")
		var a map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &a)
		if rec.Code != 200 || a["login"] != user || a["role"] != role {
			t.Errorf("%s: %d %v", user, rec.Code, a)
		}
	}
	for _, tc := range []struct {
		user, method, path, body string
		want                     int
	}{
		{"viewer", "GET", "/api/crm/config", "", 200},
		{"viewer", "POST", "/api/companies", `{"name":"Acme"}`, 403},
		{"viewer", "PUT", "/api/crm/settings", `{}`, 403},
		{"viewer", "POST", "/api/crm/forms", `{}`, 403},
		{"viewer", "GET", "/api/access/policy", "", 403},
		{"viewer", "GET", "/api/status", "", 403},
		{"editor", "POST", "/api/companies", `{"name":"Acme"}`, 201},
		{"editor", "PUT", "/api/crm/settings", `{}`, 403},
		{"editor", "GET", "/api/access/policy", "", 403},
		{"root", "PUT", "/api/crm/settings", `{"service_mailbox":"mb1"}`, 200},
		{"root", "GET", "/api/access/policy", "", 200},
		{"rev", "GET", "/api/crm/deals", "", 403},
		{"rev", "GET", "/api/crm/forms", "", 200},
	} {
		if rec := w.rest(w.tokens[tc.user], tc.method, tc.path, tc.body); rec.Code != tc.want {
			t.Errorf("%+v: %d %s", tc, rec.Code, rec.Body)
		}
	}
	if by := w.f.Store.Data().Companies[0].CreatedBy; by != "editor" {
		t.Errorf("the write is recorded as %q", by)
	}

	// Tokens that are not this server's, in force and for its clients.
	other := newMCPWorld(t)
	cookie := w.s.putSession(persistedSession{Principal: "github:root", Created: time.Now()})
	for name, token := range map[string]string{
		"invalid":                         "deadbeef",
		"empty":                           "",
		"another server's (audience)":     other.tokens["root"],
		"a browser session, not a client": cookie,
	} {
		for _, path := range []string{"/api/me", "/api/access", "/api/access/policy", "/api/content/articles", "/api/assistant/space"} {
			rec := w.rest(token, "GET", path, "")
			if rec.Code != 401 || !strings.Contains(rec.Header().Get("WWW-Authenticate"), "resource_metadata") {
				t.Errorf("%s token on %s: %d %v", name, path, rec.Code, rec.Header())
			}
		}
		// A bad token is not rescued by a good cookie.
		r := httptest.NewRequest("POST", "/api/companies", strings.NewReader(`{"name":"X"}`))
		r.Header.Set("Authorization", "Bearer "+token)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		rec := httptest.NewRecorder()
		w.s.Handler().ServeHTTP(rec, r)
		if rec.Code != 401 {
			t.Errorf("%s token next to a cookie: %d", name, rec.Code)
		}
	}

	// A client that asks for a token for another audience gets no code.
	rec := httptest.NewRecorder()
	w.s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/oauth/register", strings.NewReader(`{"redirect_uris":["http://127.0.0.1:1234/cb"]}`)))
	var client map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &client)
	for resource, want := range map[string]int{"https://market.test/mcp": 302, "https://finance.test/mcp": 400} {
		q := url.Values{"client_id": {client["client_id"].(string)}, "redirect_uri": {"http://127.0.0.1:1234/cb"}, "response_type": {"code"},
			"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(make([]byte, 32))}, "resource": {resource}}
		r := httptest.NewRequest("GET", "/oauth/authorize?"+q.Encode(), nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		rec := httptest.NewRecorder()
		w.s.Handler().ServeHTTP(rec, r)
		if rec.Code != want {
			t.Errorf("a token for %s: %d %s", resource, rec.Code, rec.Body)
		}
	}
	if rec := w.rest("", "GET", "/api/access", ""); rec.Code != 401 {
		t.Errorf("no token: %d", rec.Code)
	}

	// The cookie keeps its same-origin check, and a token in a cookie is no
	// session.
	for _, tc := range []struct {
		cookie, origin string
		want           int
	}{{cookie, "", 403}, {cookie, "https://evil.test", 403}, {cookie, "https://market.test", 201}, {w.tokens["root"], "https://market.test", 401}} {
		r := httptest.NewRequest("POST", "/api/companies", strings.NewReader(`{"name":"Globex"}`))
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: tc.cookie})
		rec := httptest.NewRecorder()
		w.s.Handler().ServeHTTP(rec, r)
		if rec.Code != tc.want {
			t.Errorf("cookie with origin %q: %d, want %d", tc.origin, rec.Code, tc.want)
		}
	}
	// The token opens the API, not the pages.
	if rec := w.rest(w.tokens["root"], "GET", "/crm/deals", ""); rec.Code != http.StatusFound {
		t.Errorf("a page with a token: %d", rec.Code)
	}
	// A token lives 14 days.
	for days, want := range map[int]int{13: 200, 15: 401} {
		w.ahead = time.Duration(days) * 24 * time.Hour
		if rec := w.rest(w.tokens["root"], "GET", "/api/me", ""); rec.Code != want {
			t.Errorf("a token after %d days: %d", days, rec.Code)
		}
	}
	w.ahead = 0
	// A right taken away in the policy is gone from the next request.
	if err := w.f.Store.SetPolicy("root", access.Policy{Users: map[string]access.User{"editor": {GitHub: "editor"}}}); err != nil {
		t.Fatal(err)
	}
	if rec := w.rest(w.tokens["editor"], "GET", "/api/me", ""); rec.Code != 403 {
		t.Errorf("a revoked editor: %d", rec.Code)
	}
}

// TestMCPOutsideNeedsConfirmation: nothing is sent or published on a call
// that does not say the user agreed.
func TestMCPOutsideNeedsConfirmation(t *testing.T) {
	w := newMCPWorld(t)
	co := salestest.Must[model.Company](t)(w.f.Svc.CreateCompany("root", service.CompanyInput{Name: salestest.Str("Acme")}))
	p := salestest.Must[model.Person](t)(w.f.Svc.CreatePerson("root", service.PersonInput{Name: salestest.Str("Anna"), CompanyID: &co.ID}))
	salestest.Must[model.Touch](t)(w.f.Svc.LogTouch("root", service.TouchInput{PersonID: p.ID, Kind: "commercial_reply"}))
	push := map[string]any{"company_id": co.ID}
	w.refused("root", "sales_pipedrive_push", push, "confirmed: true")
	push["confirmed"] = false
	w.refused("root", "sales_pipedrive_push", push, "confirmed: true")
	if len(w.f.PD.SentDeals) != 0 {
		t.Fatal("pushed without confirmation")
	}
	push["confirmed"] = true
	w.refused("viewer", "sales_pipedrive_push", push, "readOnly")
	w.ok("root", "sales_pipedrive_push", push)
	if len(w.f.PD.SentDeals) != 1 {
		t.Fatalf("deals in Pipedrive: %v", w.f.PD.SentDeals)
	}
}

// TestMCPPublishing: a post is approved by an admin, confirmed, on the text
// they read; a text changed since is refused.
func TestMCPPublishing(t *testing.T) {
	w := newMCPWorld(t)
	v := w.ok("editor", "content_variant_put", map[string]any{"destination": "opennet", "title": "News", "parts": []any{map[string]any{"text": "First text"}}})
	in := map[string]any{"action": "approve", "variant_id": v["id"], "hash": v["hash"], "confirmed": true}
	w.refused("editor", "content_variant_publish", in, "adminRequired")
	w.ok("editor", "content_variant_put", map[string]any{"variant_id": v["id"], "parts": []any{map[string]any{"text": "Second text"}}})
	w.refused("root", "content_variant_publish", in, "hashChanged")
	delete(in, "confirmed")
	w.refused("root", "content_variant_publish", in, "confirmed: true")
	if x := w.ok("editor", "content_variant_move", map[string]any{"action": "submit", "variant_id": v["id"]}); x["status"] != "needs_approval" {
		t.Fatalf("submitted: %v", x)
	}
	w.ok("editor", "content_delete", map[string]any{"kind": "variant", "id": v["id"], "confirmed": true})
	w.refused("editor", "content_variants", map[string]any{"variant_id": v["id"]}, "")
}
