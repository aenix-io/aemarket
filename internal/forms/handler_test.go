package forms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/sales"
)

type submitted struct {
	form    sales.Form
	answers map[string]any
	meta    SubmissionMeta
}

type fakeBackend struct {
	mu    sync.Mutex
	forms map[string]sales.Form
	got   []submitted
	err   error
	// edits are the submissions by edit token; edited the answers saved.
	edits  map[string]sales.Submission
	edited []map[string]any
}

func (b *fakeBackend) EditableSubmission(_ sales.Form, token string) (sales.Submission, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	x, ok := b.edits[token]
	return x, ok
}

func (b *fakeBackend) EditSubmission(_ context.Context, _ sales.Form, token string, answers map[string]any) (sales.Submission, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	x := b.edits[token]
	x.Answers = answers
	b.edits[token] = x
	b.edited = append(b.edited, answers)
	return x, nil
}

func (b *fakeBackend) FormBySlug(slug string) (sales.Form, bool) {
	f, ok := b.forms[slug]
	return f, ok
}

func (b *fakeBackend) Submit(_ context.Context, f sales.Form, answers map[string]any, meta SubmissionMeta) (sales.Submission, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return sales.Submission{}, b.err
	}
	b.got = append(b.got, submitted{f, answers, meta})
	sub := sales.Submission{ID: "s1", FormID: f.ID, Answers: answers}
	if sales.FormEditable(f, meta.At) && !meta.Spam {
		sub.EditToken = "tok-" + f.Slug
		if b.edits == nil {
			b.edits = map[string]sales.Submission{}
		}
		b.edits[sub.EditToken] = sub
	}
	return sub, nil
}

func testForm() sales.Form {
	return sales.Form{
		ID: "f1", Slug: "demo", Title: "Book a demo", Description: "We will show <b>Cozystack</b>.", Language: "en", Active: true,
		Fields: []sales.FormField{
			{Key: "name", Label: "Your name", Type: sales.FieldText, Required: true, MapsTo: "person.name"},
			{Key: "email", Label: "Work email", Type: sales.FieldEmail, Required: true, MapsTo: "person.email", Help: "We reply here."},
			{Key: "size", Label: "Cluster size", Type: sales.FieldSelect, Options: []sales.Option{{Value: "s", Label: "Small"}, {Value: "l", Label: "Large"}}},
			{Key: "topics", Label: "Topics", Type: sales.FieldMultiselect, Options: []sales.Option{{Value: "vm", Label: "VMs"}, {Value: "db", Label: "Databases"}}},
			{Key: "message", Label: "Message", Type: sales.FieldTextarea, Placeholder: "Tell us more"},
			{Key: "consent", Label: "I agree to the privacy policy", Type: sales.FieldConsent, Required: true},
			{Key: "lang", Type: sales.FieldHidden, Default: "en"},
		},
		Target:         sales.FormTarget{Kind: sales.TargetLead},
		ThankYou:       "Thanks, talk soon!",
		AllowedOrigins: []string{"https://aenix.io"},
	}
}

type harness struct {
	h       *Handler
	b       *fakeBackend
	now     time.Time
	guard   *Guard
	limiter *RateLimiter
	renders int
}

func newHarness(t *testing.T, mutate func(*Config)) *harness {
	t.Helper()
	inactive := testForm()
	inactive.Slug, inactive.Active = "old", false
	redirect := testForm()
	redirect.Slug, redirect.RedirectURL, redirect.Language = "redir", "https://aenix.io/thanks", "ru"
	hs := &harness{b: &fakeBackend{forms: map[string]sales.Form{"demo": testForm(), "old": inactive, "redir": redirect}}, now: t0}
	hs.guard = NewGuard([]byte("k"))
	hs.limiter = NewRateLimiter()
	c := Config{Backend: hs.b, Guard: hs.guard, Limiter: hs.limiter, Now: func() time.Time { return hs.now }}
	if mutate != nil {
		mutate(&c)
	}
	hs.h = NewHandler(c)
	return hs
}

func (hs *harness) do(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	hs.h.ServeHTTP(w, r)
	return w
}

// validJSON is a good submission made with a token of its own, rendered
// about 10 s ago.
func (hs *harness) validJSON(slug string) map[string]any {
	hs.renders++
	return map[string]any{
		"name": "Anna Berg", "email": "anna@acme.com", "size": "l", "topics": []any{"vm", "db"},
		"message": "Hi", "consent": true, TokenField: hs.guard.Token(slug, hs.now.Add(-10*time.Second-time.Duration(hs.renders)*time.Millisecond)),
		HoneypotField: "", "_page": "https://aenix.io/demo?utm_source=li&utm_campaign=q1", "_referrer": "https://google.com/",
	}
}

func jsonPost(slug string, body map[string]any, origin string) *http.Request {
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "http://forms.example/f/"+slug, strings.NewReader(string(b)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	r.RemoteAddr = "203.0.113.7:5555"
	return r
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	return m
}

func TestGetPage(t *testing.T) {
	hs := newHarness(t, func(c *Config) { c.Turnstile = &Turnstile{SiteKey: "site-key-1", Secret: "s"} })
	r := httptest.NewRequest(http.MethodGet, "/f/demo?utm_source=news&utm_campaign=dec&email=anna@acme.com", nil)
	r.Header.Set("Referer", "https://aenix.io/blog")
	w := hs.do(r)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d headers %v", w.Code, w.Header())
	}
	body := w.Body.String()
	for _, want := range []string{
		`<html lang="en">`, `name="viewport"`, `<title>Book a demo</title>`,
		`We will show &lt;b&gt;Cozystack&lt;/b&gt;.`, // escaped, never markup
		`<label class="aemarket-form__label" for="aemarket-demo-name">Your name</label>`,
		`aria-required="true"`, `autocomplete="email"`, `value="anna@acme.com"`, `aria-describedby="aemarket-demo-email-help"`,
		`<span class="aemarket-form__optional">(optional)</span>`,
		`<option value="l">Large</option>`, `<legend class="aemarket-form__label">Topics`,
		`placeholder="Tell us more"`, `I agree to the privacy policy`,
		`<input type="hidden" name="lang" value="en">`,
		`name="` + HoneypotField + `" tabindex="-1"`, `name="_utm_source" value="news"`, `name="_utm_campaign" value="dec"`,
		`name="_referrer" value="https://aenix.io/blog"`,
		`class="cf-turnstile" data-sitekey="site-key-1"`, `challenges.cloudflare.com/turnstile`,
		`--aemarket-form-accent,#0971EB`, `--aemarket-form-font,Lato`, `--aemarket-form-radius`,
		`action="/f/demo"`, `>Send</button>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	tok := between(body, `name="`+TokenField+`" value="`, `"`)
	if err := hs.guard.Check("demo", tok, t0.Add(5*time.Second)); err != nil {
		t.Fatalf("page token %q: %v", tok, err)
	}
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	j := strings.Index(s, b)
	if j < 0 {
		return ""
	}
	return s[:j]
}

func TestNotFound(t *testing.T) {
	hs := newHarness(t, nil)
	for _, path := range []string{"/f/old", "/f/nope", "/f/old.js", "/f/Bad%20Slug"} {
		if w := hs.do(httptest.NewRequest(http.MethodGet, path, nil)); w.Code != 404 {
			t.Errorf("GET %s = %d", path, w.Code)
		}
	}
	w := hs.do(jsonPost("old", hs.validJSON("old"), ""))
	if w.Code != 404 || decode(t, w)["ok"] != false {
		t.Fatalf("POST inactive = %d %s", w.Code, w.Body)
	}
	if len(hs.b.got) != 0 {
		t.Fatal("an inactive form took a submission")
	}
	if w := hs.do(httptest.NewRequest(http.MethodGet, "/f/old", nil)); !strings.Contains(w.Body.String(), "This form is not available.") {
		t.Fatalf("404 page: %s", w.Body)
	}
}

func TestScript(t *testing.T) {
	hs := newHarness(t, nil)
	w := hs.do(httptest.NewRequest(http.MethodGet, "/f/demo.js", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/javascript; charset=utf-8" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d headers %v", w.Code, w.Header())
	}
	js := w.Body.String()
	for _, want := range []string{`data-aemarket-form`, `"slug":"demo"`, `"token_field":"_token"`, `"honeypot":"_website"`,
		`document.currentScript`, `utm_`, `document.referrer`, `"Accept": "application/json"`, `--aemarket-form-accent`,
		`"thanks":"Thanks, talk soon!"`, `\u003cb\u003eCozystack`} {
		if !strings.Contains(js, want) {
			t.Errorf("script lacks %q", want)
		}
	}
	if strings.Contains(js, "<b>") || strings.Contains(js, "innerHTML") {
		t.Fatal("the script carries raw markup or writes HTML")
	}
	tok := between(js, `"token":"`, `"`)
	if err := hs.guard.Check("demo", tok, t0.Add(5*time.Second)); err != nil {
		t.Fatalf("script token: %v", err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed: the syntax check is skipped")
	}
	f := filepath.Join(t.TempDir(), "form.js")
	if err := os.WriteFile(f, w.Body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--check", f).CombinedOutput(); err != nil {
		t.Fatalf("node --check: %v\n%s", err, out)
	}
}

func TestSubmitJSON(t *testing.T) {
	hs := newHarness(t, nil)
	hs.now = t0.Add(time.Hour)
	w := hs.do(jsonPost("demo", hs.validJSON("demo"), "https://aenix.io"))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	m := decode(t, w)
	if m["ok"] != true || m["thank_you"] != "Thanks, talk soon!" || m["submission_id"] != "s1" || m["redirect_url"] != nil {
		t.Fatalf("body %v", m)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "https://aenix.io" || !strings.Contains(w.Header().Get("Vary"), "Origin") {
		t.Fatalf("CORS headers %v", w.Header())
	}
	if len(hs.b.got) != 1 {
		t.Fatalf("submitted %d", len(hs.b.got))
	}
	s := hs.b.got[0]
	if s.answers["email"] != "anna@acme.com" || s.answers["consent"] != true || s.answers["lang"] != "en" || len(s.answers["topics"].([]string)) != 2 {
		t.Fatalf("answers %v", s.answers)
	}
	if _, ok := s.answers[TokenField]; ok {
		t.Fatal("the token is kept as an answer")
	}
	mt := s.meta
	if mt.Spam || mt.IP != "203.0.113.7" || mt.Page != "https://aenix.io/demo?utm_source=li&utm_campaign=q1" || mt.Referrer != "https://google.com/" ||
		mt.UTM != (sales.UTM{Source: "li", Campaign: "q1"}) || mt.Origin != "https://aenix.io" || !mt.At.Equal(hs.now) {
		t.Fatalf("meta %+v", mt)
	}
}

func TestSubmitRedirectAndExplicitUTM(t *testing.T) {
	hs := newHarness(t, nil)
	body := hs.validJSON("redir")
	body["_utm_source"], body["_utm_medium"] = "newsletter", "email"
	w := hs.do(jsonPost("redir", body, ""))
	m := decode(t, w)
	if w.Code != 200 || m["redirect_url"] != "https://aenix.io/thanks" || m["thank_you"] != nil {
		t.Fatalf("%d %v", w.Code, m)
	}
	if u := hs.b.got[0].meta.UTM; u != (sales.UTM{Source: "newsletter", Medium: "email"}) {
		t.Fatalf("utm %+v", u)
	}
}

func TestSubmitFieldErrors(t *testing.T) {
	hs := newHarness(t, nil)
	body := hs.validJSON("redir") // a Russian form
	body["email"], body["consent"] = "not-an-email", false
	w := hs.do(jsonPost("redir", body, ""))
	if w.Code != 422 {
		t.Fatalf("status %d", w.Code)
	}
	m := decode(t, w)
	errs := m["errors"].(map[string]any)
	if errs["email"] != "Введите правильный адрес почты." || errs["consent"] != "Чтобы продолжить, дайте согласие." || len(errs) != 2 {
		t.Fatalf("errors %v", errs)
	}
	if err := hs.guard.Check("redir", m["token"].(string), t0.Add(5*time.Second)); err != nil {
		t.Fatalf("fresh token: %v", err)
	}
	if len(hs.b.got) != 0 {
		t.Fatal("an invalid submission was stored")
	}
}

func TestSubmitBackendErrors(t *testing.T) {
	hs := newHarness(t, nil)
	hs.b.err = sales.FieldErrors{"email": "already registered"}
	w := hs.do(jsonPost("demo", hs.validJSON("demo"), ""))
	if w.Code != 422 || decode(t, w)["errors"].(map[string]any)["email"] != "already registered" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	hs.b.err = errors.New("git is down")
	w = hs.do(jsonPost("demo", hs.validJSON("demo"), ""))
	if w.Code != 500 || strings.Contains(w.Body.String(), "git") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestSubmitSpam(t *testing.T) {
	fast := func(hs *harness, b map[string]any) { b[TokenField] = hs.guard.Token("demo", hs.now.Add(-time.Second)) }
	honeypot := func(_ *harness, b map[string]any) { b[HoneypotField] = "http://spam.example" }
	cases := []struct {
		name, reason string
		spam         bool
		change       func(hs *harness, b map[string]any)
	}{
		{"honeypot", "honeypot", true, honeypot},
		{"honeypot and too fast", "honeypot, too fast", true, func(hs *harness, b map[string]any) { honeypot(hs, b); fast(hs, b) }},
		{"honeypot with invalid answers", "honeypot", true, func(hs *harness, b map[string]any) { honeypot(hs, b); b["email"] = "x" }},
		// Too fast alone is a browser's autofill as often as a bot: the
		// service holds it for review.
		{"too fast", "", false, fast},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hs := newHarness(t, nil)
			body := hs.validJSON("demo")
			c.change(hs, body)
			w := hs.do(jsonPost("demo", body, ""))
			m := decode(t, w)
			if w.Code != 200 || m["ok"] != true || (c.spam && m["submission_id"] != nil) {
				t.Fatalf("%d %v", w.Code, m)
			}
			if len(hs.b.got) != 1 || hs.b.got[0].meta.Spam != c.spam || hs.b.got[0].meta.SpamReason != c.reason {
				t.Fatalf("stored %+v", hs.b.got)
			}
			if !c.spam && (len(hs.b.got[0].meta.Signals) != 1 || hs.b.got[0].meta.Signals[0] != sales.SignalTooFast) {
				t.Fatalf("the signal goes to the service: %+v", hs.b.got[0].meta)
			}
		})
	}
	t.Run("too fast with invalid answers", func(t *testing.T) {
		hs := newHarness(t, nil)
		body := hs.validJSON("demo")
		fast(hs, body)
		body["email"] = "x"
		if w := hs.do(jsonPost("demo", body, "")); w.Code != http.StatusUnprocessableEntity || len(hs.b.got) != 0 {
			t.Fatalf("a person may be fast: the errors are shown: %d %s", w.Code, w.Body)
		}
	})
}

func TestSubmitBadToken(t *testing.T) {
	for name, tok := range map[string]func(g *Guard) string{
		"missing":      func(*Guard) string { return "" },
		"expired":      func(g *Guard) string { return g.Token("demo", t0.Add(-25*time.Hour)) },
		"another form": func(g *Guard) string { return g.Token("redir", t0.Add(-time.Minute)) },
	} {
		t.Run(name, func(t *testing.T) {
			hs := newHarness(t, nil)
			body := hs.validJSON("demo")
			body[TokenField] = tok(hs.guard)
			w := hs.do(jsonPost("demo", body, ""))
			m := decode(t, w)
			if w.Code != 422 || m["errors"].(map[string]any)[sales.FormErrorKey] != sales.FormMessage("en", sales.MsgExpired) || m["token"] == "" {
				t.Fatalf("%d %v", w.Code, m)
			}
			if len(hs.b.got) != 0 {
				t.Fatal("stored")
			}
		})
	}
}

func TestSubmitTurnstile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.PostForm.Get("response") == "pass" && r.PostForm.Get("remoteip") == "203.0.113.7" {
			_, _ = io.WriteString(w, `{"success":true}`)
			return
		}
		_, _ = io.WriteString(w, `{"success":false}`)
	}))
	defer srv.Close()
	hs := newHarness(t, func(c *Config) {
		c.Turnstile = &Turnstile{SiteKey: "site", Secret: "s", Endpoint: srv.URL, Client: srv.Client()}
	})
	body := hs.validJSON("demo")
	w := hs.do(jsonPost("demo", body, ""))
	if w.Code != 422 || decode(t, w)["errors"].(map[string]any)[sales.FormErrorKey] != sales.FormMessage("en", sales.MsgCaptcha) {
		t.Fatalf("without captcha: %d %s", w.Code, w.Body)
	}
	body[TurnstileField] = "pass"
	if w := hs.do(jsonPost("demo", body, "")); w.Code != 200 {
		t.Fatalf("with captcha: %d %s", w.Code, w.Body)
	}
	// Cloudflare unreachable: the submission goes through with a note.
	hs2 := newHarness(t, func(c *Config) { c.Turnstile = &Turnstile{Secret: "s", Endpoint: "http://127.0.0.1:1"} })
	body2 := hs2.validJSON("demo")
	body2[TurnstileField] = "pass"
	if w := hs2.do(jsonPost("demo", body2, "")); w.Code != 200 || !strings.HasPrefix(hs2.b.got[0].meta.Note, "captcha not verified") {
		t.Fatalf("unreachable: %d %+v", w.Code, hs2.b.got)
	}
}

func TestRateLimit(t *testing.T) {
	hs := newHarness(t, nil)
	for i := 0; i < 5; i++ {
		if w := hs.do(jsonPost("demo", hs.validJSON("demo"), "")); w.Code != 200 {
			t.Fatalf("submission %d: %d", i+1, w.Code)
		}
	}
	w := hs.do(jsonPost("demo", hs.validJSON("demo"), ""))
	if w.Code != 429 || w.Header().Get("Retry-After") != "12" {
		t.Fatalf("sixth: %d %v", w.Code, w.Header())
	}
	// Another visitor is not limited.
	r := jsonPost("demo", hs.validJSON("demo"), "")
	r.RemoteAddr = "198.51.100.1:1"
	if w := hs.do(r); w.Code != 200 {
		t.Fatalf("another IP: %d", w.Code)
	}
}

// ingress is the trusted proxies' network of the tests; jsonPost's peer
// 203.0.113.7 is in it.
var ingress = []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("10.244.0.0/16")}

func TestClientIPBehindProxy(t *testing.T) {
	for _, tc := range []struct {
		name    string
		proxies []netip.Prefix
		peer    string
		xff     []string
		want    string
	}{
		{"no proxy is trusted by default", nil, "203.0.113.7:1", []string{"6.6.6.6"}, "203.0.113.7"},
		{"a peer outside the proxies sends any header", ingress, "198.51.100.1:1", []string{"6.6.6.6"}, "198.51.100.1"},
		{"the hop our ingress appended", ingress, "203.0.113.7:1", []string{"6.6.6.6, 192.0.2.10"}, "192.0.2.10"},
		{"our own hops are skipped", ingress, "203.0.113.7:1", []string{"192.0.2.10, 10.244.1.5"}, "192.0.2.10"},
		{"several headers read as one list", ingress, "203.0.113.7:1", []string{"6.6.6.6", "192.0.2.10"}, "192.0.2.10"},
		{"garbage stops at the proxy that appended it", ingress, "203.0.113.7:1", []string{"192.0.2.10, nonsense"}, "203.0.113.7"},
		{"no header behind a proxy", ingress, "203.0.113.7:1", nil, "203.0.113.7"},
		{"IPv6", ingress, "203.0.113.7:1", []string{"2001:db8::1"}, "2001:db8::1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs := newHarness(t, func(c *Config) { c.TrustedProxies = tc.proxies })
			r := jsonPost("demo", hs.validJSON("demo"), "")
			r.RemoteAddr = tc.peer
			for _, v := range tc.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if w := hs.do(r); w.Code != 200 {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			if got := hs.b.got[0].meta.IP; got != tc.want {
				t.Fatalf("ip %q, want %q", got, tc.want)
			}
		})
	}
}

// TestForgedForwardedForIsLimited: rotating X-Forwarded-For from a peer
// that is not our proxy changes nothing, so the per-IP limit holds.
func TestForgedForwardedForIsLimited(t *testing.T) {
	hs := newHarness(t, nil)
	codes := []int{}
	for i := 0; i < 8; i++ {
		r := jsonPost("demo", hs.validJSON("demo"), "")
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("10.8.0.%d", i+1))
		codes = append(codes, hs.do(r).Code)
	}
	if fmt.Sprint(codes) != "[200 200 200 200 200 429 429 429]" {
		t.Fatalf("codes %v", codes)
	}
}

// TestTokenUses: one rendered form sends at most MaxUses submissions.
func TestTokenUses(t *testing.T) {
	hs := newHarness(t, nil)
	body := hs.validJSON("demo")
	codes := []int{}
	for i := 0; i < 5; i++ {
		r := jsonPost("demo", body, "")
		r.RemoteAddr = fmt.Sprintf("198.51.100.%d:1", i+1)
		codes = append(codes, hs.do(r).Code)
	}
	if fmt.Sprint(codes) != "[200 200 200 422 422]" || len(hs.b.got) != 3 {
		t.Fatalf("codes %v, stored %d", codes, len(hs.b.got))
	}
	// A token is forgotten once it has expired.
	g := NewGuard([]byte("k"))
	for i := 0; i < 3; i++ {
		if err := g.Use("t", t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Use("t", t0); !errors.Is(err, ErrUsedUp) {
		t.Fatalf("fourth use: %v", err)
	}
	if err := g.Use("t", t0.Add(DefaultMaxAge+time.Hour)); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
}

// TestFormLimit: a form takes a bounded number of submissions from all
// addresses together.
func TestFormLimit(t *testing.T) {
	hs := newHarness(t, func(c *Config) { c.FormLimiter = NewRateLimiter(Rate{Limit: 4, Per: time.Minute}) })
	codes := []int{}
	for i := 0; i < 6; i++ {
		r := jsonPost("demo", hs.validJSON("demo"), "")
		r.RemoteAddr = fmt.Sprintf("198.51.100.%d:1", i+1)
		codes = append(codes, hs.do(r).Code)
	}
	if fmt.Sprint(codes) != "[200 200 200 200 429 429]" {
		t.Fatalf("codes %v", codes)
	}
	// Another form has its own budget.
	r := jsonPost("redir", hs.validJSON("redir"), "")
	r.RemoteAddr = "198.51.100.99:1"
	if w := hs.do(r); w.Code != 200 {
		t.Fatalf("another form: %d", w.Code)
	}
}

func TestCORS(t *testing.T) {
	hs := newHarness(t, func(c *Config) { c.TrustedProxies = ingress })
	preflight := func(origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodOptions, "http://forms.example/f/demo", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.Header.Set("Access-Control-Request-Method", "POST")
		r.Header.Set("Access-Control-Request-Headers", "content-type")
		return hs.do(r)
	}
	w := preflight("https://aenix.io")
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "https://aenix.io" ||
		w.Header().Get("Access-Control-Allow-Methods") != "POST" || !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "Content-Type") {
		t.Fatalf("allowed preflight: %d %v", w.Code, w.Header())
	}
	for _, o := range []string{"https://evil.example", "https://aenix.io.evil.example", ""} {
		if w := preflight(o); w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("preflight from %q: %d %v", o, w.Code, w.Header())
		}
	}
	r := httptest.NewRequest(http.MethodOptions, "/f/old", nil)
	r.Header.Set("Origin", "https://aenix.io")
	if w := hs.do(r); w.Code != 404 {
		t.Fatalf("preflight of an inactive form: %d", w.Code)
	}
	// A POST from a foreign origin is refused and stores nothing.
	w = hs.do(jsonPost("demo", hs.validJSON("demo"), "https://evil.example"))
	if w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" || len(hs.b.got) != 0 {
		t.Fatalf("foreign POST: %d %v", w.Code, w.Header())
	}
	// The form's own page posts from the same origin, also behind the proxy.
	r = jsonPost("demo", hs.validJSON("demo"), "https://forms.aenix.io")
	r.Header.Set("X-Forwarded-Host", "forms.aenix.io")
	r.Header.Set("X-Forwarded-Proto", "https")
	if w := hs.do(r); w.Code != 200 || hs.b.got[0].meta.Origin != "" {
		t.Fatalf("same-origin POST: %d %+v", w.Code, hs.b.got)
	}
	// No Origin at all (a server-side client) is accepted without CORS headers.
	if w := hs.do(jsonPost("demo", hs.validJSON("demo"), "")); w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("no origin: %d %v", w.Code, w.Header())
	}
}

func formPost(hs *harness, slug string, v url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "http://forms.example/f/"+slug, strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://forms.example")
	r.Header.Set("Referer", "http://forms.example/f/"+slug+"?utm_source=x")
	r.RemoteAddr = "203.0.113.9:1"
	return r
}

func TestSubmitFormEncoded(t *testing.T) {
	hs := newHarness(t, nil)
	good := url.Values{"name": {"Bo"}, "email": {"bo@beta.io"}, "topics": {"vm", "db"}, "consent": {"true"},
		TokenField: {hs.guard.Token("demo", t0.Add(-time.Minute))}, HoneypotField: {""}}
	w := hs.do(formPost(hs, "demo", good))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Thanks, talk soon!") || !strings.Contains(w.Body.String(), `role="status"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	s := hs.b.got[0]
	if len(s.answers["topics"].([]string)) != 2 || s.meta.Page != "http://forms.example/f/demo?utm_source=x" || s.meta.UTM.Source != "x" {
		t.Fatalf("stored %+v", s)
	}
	// Errors re-render the page with the values and the messages.
	bad := url.Values{"name": {"Bo <script>"}, "email": {"nope"}, "topics": {"db"}, "_utm_source": {"news"},
		TokenField: {hs.guard.Token("demo", t0.Add(-time.Minute))}}
	w = hs.do(formPost(hs, "demo", bad))
	body := w.Body.String()
	for _, want := range []string{`value="Bo &lt;script&gt;"`, `value="nope"`, `aria-invalid="true"`,
		`Please enter a valid email address.`, `Please give your consent to continue.`, `value="db" checked`,
		`name="_utm_source" value="news"`, `data-invalid`,
		// the error summary takes focus and links to each field; the title says it failed
		`id="aemarket-form-summary" role="alert" tabindex="-1" autofocus`, `fields need attention:`, `<a href="#aemarket-demo-email">`, `<title>Error: `} {
		if !strings.Contains(body, want) {
			t.Errorf("re-rendered page lacks %q", want)
		}
	}
	if w.Code != 422 || strings.Contains(body, "<script>") {
		t.Fatalf("status %d", w.Code)
	}
	// A redirect form answers 303.
	good[TokenField] = []string{hs.guard.Token("redir", t0.Add(-time.Minute))}
	w = hs.do(formPost(hs, "redir", good))
	if w.Code != 303 || w.Header().Get("Location") != "https://aenix.io/thanks" {
		t.Fatalf("redirect: %d %v", w.Code, w.Header())
	}
}

func TestBadBodies(t *testing.T) {
	hs := newHarness(t, nil)
	r := httptest.NewRequest(http.MethodPost, "/f/demo", strings.NewReader("{not json"))
	r.Header.Set("Content-Type", "application/json")
	if w := hs.do(r); w.Code != 400 {
		t.Fatalf("broken JSON: %d", w.Code)
	}
	r = httptest.NewRequest(http.MethodPost, "/f/demo", strings.NewReader("x"))
	r.Header.Set("Content-Type", "text/csv")
	if w := hs.do(r); w.Code != 400 {
		t.Fatalf("csv: %d", w.Code)
	}
	r = httptest.NewRequest(http.MethodPost, "/f/demo", strings.NewReader(`{"message":"`+strings.Repeat("a", maxBody)+`"}`))
	r.Header.Set("Content-Type", "application/json")
	if w := hs.do(r); w.Code != 400 {
		t.Fatalf("huge body: %d", w.Code)
	}
}

func TestRegisterOnSharedMux(t *testing.T) {
	hs := newHarness(t, nil)
	mux := http.NewServeMux()
	hs.h.Register(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/f/demo.js", nil))
	if w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
}

func TestNewHandlerNeedsGuard(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("no panic without a guard")
		}
	}()
	NewHandler(Config{Backend: &fakeBackend{}})
}

// cfpForm is a call for papers with co-speakers and a deadline a day after
// the harness's clock.
func cfpForm() sales.Form {
	f := testForm()
	f.Slug, f.Title, f.ThankYou = "cfp", "Call for papers", ""
	f.Fields = append(f.Fields, sales.FormField{Key: "co", Label: "Co-speakers", Type: sales.FieldSpeakers})
	f.Deadline = t0.Add(24 * time.Hour).Format(time.RFC3339)
	return f
}

func TestClosedForm(t *testing.T) {
	hs := newHarness(t, nil)
	f := cfpForm()
	f.Deadline = t0.Add(-time.Hour).Format(time.RFC3339)
	hs.b.forms["cfp"] = f
	w := hs.do(httptest.NewRequest(http.MethodGet, "/f/cfp", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "This form closed on") || strings.Contains(w.Body.String(), "<form") {
		t.Fatalf("a closed form shows its message, no form: %d %s", w.Code, w.Body)
	}
	w = hs.do(jsonPost("cfp", hs.validJSON("cfp"), ""))
	if w.Code != http.StatusGone || !strings.Contains(w.Body.String(), "closed") || len(hs.b.got) != 0 {
		t.Fatalf("a closed form takes nothing: %d %s", w.Code, w.Body)
	}
	w = hs.do(httptest.NewRequest(http.MethodGet, "/f/cfp.js", nil))
	if !strings.Contains(w.Body.String(), `"closed":true`) {
		t.Fatalf("the script knows: %s", w.Body)
	}
	f.ClosedMessage = "The CFP is over."
	hs.b.forms["cfp"] = f
	if w := hs.do(httptest.NewRequest(http.MethodGet, "/f/cfp", nil)); !strings.Contains(w.Body.String(), "The CFP is over.") {
		t.Fatalf("its own message: %s", w.Body)
	}
}

func TestEditLink(t *testing.T) {
	hs := newHarness(t, nil)
	hs.b.forms["cfp"] = cfpForm()
	body := hs.validJSON("cfp")
	body["co"] = []any{map[string]any{"name": "Bo Li", "email": "BO@Example.org", "bio": "SRE"}}
	w := hs.do(jsonPost("cfp", body, ""))
	m := decode(t, w)
	if w.Code != 200 || m["edit_url"] != "http://forms.example/f/cfp/edit/tok-cfp" || !strings.Contains(m["edit_text"].(string), "AoE") {
		t.Fatalf("the speaker gets the private link: %d %v", w.Code, m)
	}
	if co := hs.b.got[0].answers["co"].([]map[string]any); len(co) != 1 || co[0]["email"] != "bo@example.org" {
		t.Fatalf("co-speakers are normalized: %+v", hs.b.got[0].answers)
	}

	// The edit page is the form with the answers, posting back to the link.
	w = hs.do(httptest.NewRequest(http.MethodGet, "/f/cfp/edit/tok-cfp", nil))
	page := w.Body.String()
	for _, want := range []string{`action="/f/cfp/edit/tok-cfp"`, `value="Anna Berg"`, `name="co.0.name" value="Bo Li"`, `>Save changes</button>`, "You are changing your answers."} {
		if !strings.Contains(page, want) {
			t.Errorf("edit page lacks %q", want)
		}
	}
	if w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Error("the link does not leak through the referrer")
	}
	tok := between(page, `name="`+TokenField+`" value="`, `"`)
	form := url.Values{TokenField: {tok}, "name": {"Anna Berg"}, "email": {"anna@acme.com"}, "consent": {"true"},
		"message": {"A better abstract"}, "co.0.name": {"Bo Li"}, "co.1.name": {"Cy Tan"}, "co.1.email": {"cy@example.org"}}
	r := httptest.NewRequest(http.MethodPost, "http://forms.example/f/cfp/edit/tok-cfp", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = hs.do(r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Your changes are saved.") || len(hs.b.edited) != 1 {
		t.Fatalf("saved: %d %s", w.Code, w.Body)
	}
	if e := hs.b.edited[0]; e["message"] != "A better abstract" || len(e["co"].([]map[string]any)) != 2 {
		t.Fatalf("the edited answers: %+v", e)
	}
	// An invalid edit shows the page again.
	form.Set("email", "nope")
	r = httptest.NewRequest(http.MethodPost, "http://forms.example/f/cfp/edit/tok-cfp", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if w = hs.do(r); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "valid email") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := hs.do(httptest.NewRequest(http.MethodGet, "/f/cfp/edit/wrong", nil)); w.Code != 404 || !strings.Contains(w.Body.String(), "edit link does not work") {
		t.Fatalf("a wrong token: %d %s", w.Code, w.Body)
	}
	// After the deadline the link is closed.
	hs.now = t0.Add(25 * time.Hour)
	if w := hs.do(httptest.NewRequest(http.MethodGet, "/f/cfp/edit/tok-cfp", nil)); w.Code != http.StatusGone {
		t.Fatalf("closed: %d", w.Code)
	}
}

func TestCoSpeakersOnThePage(t *testing.T) {
	hs := newHarness(t, nil)
	hs.b.forms["cfp"] = cfpForm()
	page := hs.do(httptest.NewRequest(http.MethodGet, "/f/cfp", nil)).Body.String()
	for _, want := range []string{`<legend>Co-speaker 1</legend>`, `name="co.3.bio"`, `name="co.0.email"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	body := hs.validJSON("cfp")
	body["co"] = []any{map[string]any{"email": "x@example.org"}}
	if w := hs.do(jsonPost("cfp", body, "")); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "co-speaker a name") {
		t.Fatalf("a co-speaker needs a name: %d %s", w.Code, w.Body)
	}
}

func TestScriptRefusesOtherSites(t *testing.T) {
	hs := newHarness(t, nil)
	w := hs.do(httptest.NewRequest(http.MethodGet, "http://forms.example/f/demo.js", nil))
	js := w.Body.String()
	for _, want := range []string{`"server":"http://forms.example"`, `"allowed":["https://aenix.io"]`, `This form is not set up for this site.`,
		`is not set up for `, `console.error`, `allowedHere()`} {
		if !strings.Contains(js, want) {
			t.Errorf("script lacks %q", want)
		}
	}
}

// The edit link's text names the deadline the way the form's language
// writes a date.
func TestEditTextFollowsTheLanguage(t *testing.T) {
	for lang, want := range map[string]string{
		"en": "You can change your answers until 1 March 2027, 23:59 AoE at this private link.",
		"ru": "До 1 марта 2027, 23:59 AoE ответы можно изменить",
		"de": "Bis zum 1. März 2027, 23:59 AoE können Sie",
		"fr": "Jusqu'au 1 mars 2027 à 23:59 AoE, vous pouvez",
	} {
		got := editText(sales.Form{Deadline: "2027-03-01T23:59:00-12:00", Language: lang})
		if !strings.HasPrefix(got, want) {
			t.Errorf("%s: %q", lang, got)
		}
	}
}
