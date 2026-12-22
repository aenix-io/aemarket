package forms

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// getSchema fetches a form's description as a site's script does.
func getSchema(hs *harness, slug, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "http://forms.example/f/"+slug+".json", nil)
	r.Header.Set("Accept", "application/json")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	r.RemoteAddr = "203.0.113.7:5555"
	return hs.do(r)
}

// headlessBody is what a site-rendered form posts: its own answers with
// the token the schema gave it.
func headlessBody(token string) map[string]any {
	return map[string]any{
		"name": "Anna Berg", "email": "anna@acme.com", "size": "l", "topics": []any{"vm"},
		"consent": true, "lang": "en", TokenField: token, HoneypotField: "",
		"_page": "https://aenix.io/contact?utm_source=li", "_referrer": "https://google.com/",
	}
}

func TestSchemaShape(t *testing.T) {
	hs := newHarness(t, func(c *Config) { c.Turnstile = &Turnstile{SiteKey: "site-key-1", Secret: "secret-1"} })
	f := testForm()
	f.Notify = []string{"tym83"}
	f.Reviewers = []string{"reviewer-1"}
	f.Review = true
	f.PrivacyURL = "https://aenix.io/privacy"
	f.DecisionMail = &sales.DecisionMail{}
	f.ConfirmationMail = &sales.MailText{Subject: "confirm-subject", Body: "confirm-body"}
	f.Download = &sales.FormDownload{Title: "The guide", Files: []sales.DownloadFile{{Label: "PDF", URL: "https://cdn.example/secret-guide.pdf"}}}
	f.PipedriveID = "pd-77"
	hs.b.forms["demo"] = f

	w := getSchema(hs, "demo", "https://aenix.io")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "https://aenix.io" ||
		!strings.Contains(w.Header().Get("Vary"), "Origin") {
		t.Fatalf("status %d headers %v", w.Code, w.Header())
	}
	m := decode(t, w)
	for k, want := range map[string]any{
		"ok": true, "slug": "demo", "title": "Book a demo", "language": "en", "submit_label": "Send",
		"thank_you": "Thanks, talk soon!", "privacy_url": "https://aenix.io/privacy", "closed": false,
		"endpoint": "http://forms.example/f/demo", "token_field": TokenField, "honeypot_field": HoneypotField,
	} {
		if m[k] != want {
			t.Errorf("%s = %v, want %v", k, m[k], want)
		}
	}
	if err := hs.guard.Check("demo", m["token"].(string), t0.Add(DefaultMinFill)); err != nil {
		t.Fatalf("the token is ours, issued now: %v", err)
	}
	ts := m["turnstile"].(map[string]any)
	if ts["required"] != true || ts["site_key"] != "site-key-1" || ts["response_field"] != TurnstileField {
		t.Fatalf("turnstile %v", ts)
	}
	if d := m["download"].(map[string]any); d["title"] != "The guide" || len(d) != 1 {
		t.Fatalf("the download is named, its files come after the submission: %v", d)
	}
	fields := m["fields"].([]any)
	if len(fields) != len(f.Fields) {
		t.Fatalf("fields %v", fields)
	}
	email := fields[1].(map[string]any)
	if email["key"] != "email" || email["type"] != "email" || email["required"] != true || email["help"] != "We reply here." ||
		email["input_type"] != "email" || email["autocomplete"] != "email" {
		t.Fatalf("email field %v", email)
	}
	if size := fields[2].(map[string]any); size["required"] != false || len(size["options"].([]any)) != 2 {
		t.Fatalf("select field %v", size)
	}
	if hidden := fields[6].(map[string]any); hidden["type"] != "hidden" || hidden["default"] != "en" {
		t.Fatalf("hidden field %v", hidden)
	}
	if words := m["words"].(map[string]any); words["optional"] != "optional" {
		t.Fatalf("words %v", words)
	}
	// Nothing of the server's side of the form is shown.
	body := w.Body.String()
	for _, secret := range []string{"tym83", "reviewer-1", "notify", "reviewers", "target", "maps_to", "person.email",
		"secret-guide.pdf", "secret-1", "confirm-subject", "decision_mail", "pd-77", "allowed_origins", `"id"`, "f1"} {
		if strings.Contains(body, secret) {
			t.Errorf("the schema shows %q: %s", secret, body)
		}
	}
}

func TestSchemaWithoutTurnstileAndInRussian(t *testing.T) {
	hs := newHarness(t, nil)
	m := decode(t, getSchema(hs, "redir", ""))
	if m["language"] != "ru" || m["redirect_url"] != "https://aenix.io/thanks" || m["submit_label"] != "Отправить" {
		t.Fatalf("schema %v", m)
	}
	if ts := m["turnstile"].(map[string]any); ts["required"] != false || ts["site_key"] != nil {
		t.Fatalf("turnstile off: %v", ts)
	}
}

func TestSchemaNotFound(t *testing.T) {
	hs := newHarness(t, nil)
	for _, slug := range []string{"old", "nope", "Bad_Slug"} {
		r := httptest.NewRequest(http.MethodGet, "/f/"+slug+".json", nil)
		r.Header.Set("Origin", "https://aenix.io")
		w := hs.do(r)
		if w.Code != 404 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/problem+json") {
			t.Fatalf("%s: %d %v", slug, w.Code, w.Header())
		}
		m := decode(t, w)
		if m["code"] != "formNotFound" || m["status"] != float64(404) || m["detail"] != "This form is not available." {
			t.Fatalf("%s: %v", slug, m)
		}
		if strings.Contains(w.Body.String(), "token") || strings.Contains(w.Body.String(), "Book a demo") {
			t.Fatalf("%s: the answer says nothing of the form: %s", slug, w.Body)
		}
	}
}

func TestSchemaCORS(t *testing.T) {
	hs := newHarness(t, nil)
	for _, o := range []string{"https://evil.example", "https://aenix.io.evil.example"} {
		w := getSchema(hs, "demo", o)
		if w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" || strings.Contains(w.Body.String(), "token") {
			t.Fatalf("schema for %q: %d %v %s", o, w.Code, w.Header(), w.Body)
		}
	}
	// A server-side client sends no Origin and gets no CORS header.
	if w := getSchema(hs, "demo", ""); w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("no origin: %d %v", w.Code, w.Header())
	}
}

// TestHeadlessSubmission: a site renders the form from the schema and posts
// it with fetch(); the token from the schema passes the guard.
func TestHeadlessSubmission(t *testing.T) {
	hs := newHarness(t, nil)
	m := decode(t, getSchema(hs, "demo", "https://aenix.io"))
	token := m["token"].(string)
	hs.now = t0.Add(20 * time.Second) // the visitor fills the form in
	w := hs.do(jsonPost("demo", headlessBody(token), "https://aenix.io"))
	got := decode(t, w)
	if w.Code != 200 || got["ok"] != true || got["thank_you"] != "Thanks, talk soon!" || got["submission_id"] != "s1" ||
		w.Header().Get("Access-Control-Allow-Origin") != "https://aenix.io" {
		t.Fatalf("%d %v %v", w.Code, got, w.Header())
	}
	sub := hs.b.got[0]
	if sub.meta.Spam || sub.meta.Origin != "https://aenix.io" || sub.meta.UTM.Source != "li" || sub.answers["email"] != "anna@acme.com" {
		t.Fatalf("stored %+v", sub)
	}
}

func TestHeadlessDownloadAndRedirect(t *testing.T) {
	hs := newHarness(t, nil)
	f := testForm()
	f.Download = &sales.FormDownload{Title: "The guide", Files: []sales.DownloadFile{{Label: "PDF", URL: "https://cdn.example/guide.pdf"}}}
	hs.b.forms["demo"] = f
	token := decode(t, getSchema(hs, "demo", "https://aenix.io"))["token"].(string)
	hs.now = t0.Add(20 * time.Second)
	got := decode(t, hs.do(jsonPost("demo", headlessBody(token), "https://aenix.io")))
	d, _ := got["download"].(map[string]any)
	if d == nil || !strings.Contains(fmt.Sprint(d["files"]), "https://cdn.example/guide.pdf") || got["download_label"] != "Your download" {
		t.Fatalf("download after the submission: %v", got)
	}

	hs.now = t0
	token = decode(t, getSchema(hs, "redir", ""))["token"].(string)
	hs.now = t0.Add(20 * time.Second)
	got = decode(t, hs.do(jsonPost("redir", headlessBody(token), "https://aenix.io")))
	if got["redirect_url"] != "https://aenix.io/thanks" || got["thank_you"] != nil {
		t.Fatalf("redirect: %v", got)
	}
}

// TestHeadlessCFP: a form with a deadline tells the site so, gives each
// speaker the private edit link, and closes at the deadline.
func TestHeadlessCFP(t *testing.T) {
	hs := newHarness(t, nil)
	hs.b.forms["cfp"] = cfpForm()
	m := decode(t, getSchema(hs, "cfp", "https://aenix.io"))
	if m["editable"] != true || m["deadline"] != t0.Add(24*time.Hour).Format(time.RFC3339) || !strings.Contains(m["deadline_text"].(string), "AoE") {
		t.Fatalf("deadline: %v", m)
	}
	co := m["fields"].([]any)[7].(map[string]any)
	if co["type"] != "speakers" || co["max_items"] != float64(sales.MaxCoSpeakers) {
		t.Fatalf("speakers field %v", co)
	}
	hs.now = t0.Add(20 * time.Second)
	body := headlessBody(m["token"].(string))
	body["co"] = []any{map[string]any{"name": "Bo Li", "email": "bo@example.org", "bio": "SRE"}}
	got := decode(t, hs.do(jsonPost("cfp", body, "https://aenix.io")))
	if got["edit_url"] != "http://forms.example/f/cfp/edit/tok-cfp" || got["edit_text"] == nil || got["thank_you"] == nil {
		t.Fatalf("edit link: %v", got)
	}

	// Past the deadline the schema has no token and the POST is refused.
	hs.now = t0.Add(25 * time.Hour)
	m = decode(t, getSchema(hs, "cfp", "https://aenix.io"))
	if m["closed"] != true || !strings.Contains(m["closed_message"].(string), "This form closed on") || m["token"] != nil || m["editable"] != false {
		t.Fatalf("closed schema: %v", m)
	}
	w := hs.do(jsonPost("cfp", headlessBody(hs.guard.Token("cfp", hs.now.Add(-time.Minute))), "https://aenix.io"))
	got = decode(t, w)
	if w.Code != http.StatusGone || got["closed"] != true || got["errors"].(map[string]any)[sales.FormErrorKey] == nil ||
		w.Header().Get("Access-Control-Allow-Origin") != "https://aenix.io" || len(hs.b.got) != 1 {
		t.Fatalf("closed POST: %d %v", w.Code, got)
	}
}

// TestHeadlessGuard: the schema's token is held to the same rules as the
// page's: honeypot, minimum fill time, uses, origin.
func TestHeadlessGuard(t *testing.T) {
	hs := newHarness(t, nil)
	next := func() string {
		hs.now = hs.now.Add(time.Minute)
		tok := decode(t, getSchema(hs, "demo", "https://aenix.io"))["token"].(string)
		return tok
	}
	post := func(body map[string]any, ip int) *httptest.ResponseRecorder {
		r := jsonPost("demo", body, "https://aenix.io")
		r.RemoteAddr = fmt.Sprintf("198.51.100.%d:1", ip)
		return hs.do(r)
	}

	// A filled honeypot: the visitor sees a success, the CRM gets spam.
	body := headlessBody(next())
	body[HoneypotField] = "http://spam.example"
	hs.now = hs.now.Add(20 * time.Second)
	if w := post(body, 1); w.Code != 200 || !hs.b.got[0].meta.Spam || decode(t, w)["submission_id"] != nil {
		t.Fatalf("honeypot: %d %+v", w.Code, hs.b.got)
	}

	// Sent sooner than a person fills it in: held for review, not refused.
	body = headlessBody(next())
	if w := post(body, 2); w.Code != 200 || !strings.Contains(strings.Join(hs.b.got[1].meta.Signals, ","), sales.SignalTooFast) {
		t.Fatalf("too fast: %d %+v", w.Code, hs.b.got[1].meta)
	}

	// One token sends three submissions at most.
	body = headlessBody(next())
	hs.now = hs.now.Add(20 * time.Second)
	codes := []int{}
	for i := 0; i < 4; i++ {
		codes = append(codes, post(body, 10+i).Code)
	}
	if fmt.Sprint(codes) != "[200 200 200 422]" {
		t.Fatalf("uses: %v", codes)
	}

	// A token for another form, or none, is refused with a fresh one.
	stored := len(hs.b.got)
	other := headlessBody(hs.guard.Token("redir", hs.now.Add(-time.Minute)))
	w := post(other, 20)
	got := decode(t, w)
	if w.Code != 422 || got["errors"].(map[string]any)[sales.FormErrorKey] == nil || got["token"] == nil || len(hs.b.got) != stored {
		t.Fatalf("foreign token: %d %v", w.Code, got)
	}

	// The schema's token does not open the form to a site outside
	// allowed_origins.
	r := jsonPost("demo", headlessBody(next()), "https://evil.example")
	hs.now = hs.now.Add(20 * time.Second)
	if w := hs.do(r); w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" || len(hs.b.got) != stored {
		t.Fatalf("foreign origin: %d %v", w.Code, w.Header())
	}
}

// TestHeadlessFieldErrors: a fetch() client gets 422 with a message per
// field key and a fresh token for the next attempt.
func TestHeadlessFieldErrors(t *testing.T) {
	hs := newHarness(t, nil)
	token := decode(t, getSchema(hs, "demo", "https://aenix.io"))["token"].(string)
	hs.now = t0.Add(20 * time.Second)
	body := headlessBody(token)
	body["email"], body["size"] = "nope", "xl"
	delete(body, "name")
	w := hs.do(jsonPost("demo", body, "https://aenix.io"))
	got := decode(t, w)
	errs := got["errors"].(map[string]any)
	if w.Code != 422 || w.Header().Get("Access-Control-Allow-Origin") != "https://aenix.io" || len(errs) != 3 ||
		errs["name"] == nil || errs["email"] == nil || errs["size"] == nil {
		t.Fatalf("%d %v", w.Code, got)
	}
	if err := hs.guard.Check("demo", got["token"].(string), hs.now.Add(DefaultMinFill)); err != nil {
		t.Fatalf("fresh token: %v", err)
	}
	// The corrected answers go with the fresh token.
	body = headlessBody(got["token"].(string))
	hs.now = hs.now.Add(20 * time.Second)
	if w := hs.do(jsonPost("demo", body, "https://aenix.io")); w.Code != 200 || len(hs.b.got) != 1 {
		t.Fatalf("second attempt: %d %s", w.Code, w.Body)
	}
}
