package forms

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// magnetHarness is the harness with a lead magnet: a download, a privacy
// notice, and a variant without a redirect.
func magnetHarness(t *testing.T) *harness {
	t.Helper()
	hs := newHarness(t, nil)
	m := testForm()
	m.Slug, m.ThankYou, m.PrivacyURL = "magnet", "", "https://aenix.io/privacy-policy/"
	m.Download = &sales.FormDownload{Title: "DORA Checklist", Files: []sales.DownloadFile{{Label: "PDF", URL: "https://aenix.io/a.pdf"}, {Label: "CSV", URL: "https://aenix.io/a.csv"}}}
	hs.b.forms["magnet"] = m
	r := m
	r.Slug, r.RedirectURL = "magnet-redir", "https://aenix.io/resources/dora/thank-you/"
	hs.b.forms["magnet-redir"] = r
	return hs
}

func encodedPost(slug string, v url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "http://forms.example/f/"+slug, strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "203.0.113.9:5555"
	return r
}

func (hs *harness) validForm(slug string, extra map[string]string) url.Values {
	hs.renders++
	v := url.Values{"name": {"Anna Berg"}, "email": {"anna@acme.com"}, "consent": {"true"},
		TokenField: {hs.guard.Token(slug, hs.now.Add(-10*time.Second-time.Duration(hs.renders)*time.Millisecond))}}
	for k, x := range extra {
		v.Set(k, x)
	}
	return v
}

// The thank-you of a lead magnet hands out its files: in the JSON for the
// embed and on the form's own page.
func TestDownloadOnTheThankYou(t *testing.T) {
	hs := magnetHarness(t)
	m := decode(t, hs.do(jsonPost("magnet", hs.validJSON("magnet"), "https://aenix.io")))
	dl, _ := m["download"].(map[string]any)
	if m["ok"] != true || dl == nil || dl["title"] != "DORA Checklist" || len(dl["files"].([]any)) != 2 || m["download_label"] != "Your download" {
		t.Fatalf("the JSON carries the download: %v", m)
	}
	m = decode(t, hs.do(jsonPost("magnet-redir", hs.validJSON("magnet-redir"), "https://aenix.io")))
	if m["redirect_url"] != "https://aenix.io/resources/dora/thank-you/" || m["download"] == nil {
		t.Fatalf("with a redirect the download still comes along: %v", m)
	}
	w := hs.do(encodedPost("magnet", hs.validForm("magnet", nil)))
	page := w.Body.String()
	for _, want := range []string{`<a class="aemarket-form__download" href="https://aenix.io/a.pdf" target="_blank" rel="noopener" download>PDF</a>`,
		`href="https://aenix.io/a.csv"`, "Your download: DORA Checklist"} {
		if w.Code != 200 || !strings.Contains(page, want) {
			t.Fatalf("the thank-you page lacks %q (%d):\n%s", want, w.Code, page)
		}
	}
}

// ?embed=1, ?theme= and ?title=0 change the page, carry through a failed
// submission, and a framed redirect moves the whole page; only the form's
// sites may frame it.
func TestEmbedViewAndFraming(t *testing.T) {
	hs := magnetHarness(t)
	w := hs.do(httptest.NewRequest(http.MethodGet, "http://forms.example/f/magnet?embed=1&theme=dark&title=0", nil))
	page := w.Body.String()
	for _, want := range []string{`<html lang="en" data-theme="dark">`, `<body class="aemarket-embed">`, "aemarket-form-page--embed",
		`<div class="aemarket-form" data-theme="dark">`, `"aemarket-form-height"`, `name="_embed" value="1"`, `name="_theme" value="dark"`,
		`name="_notitle" value="0"`, `<p class="aemarket-form__privacy"><a href="https://aenix.io/privacy-policy/" target="_blank" rel="noopener">Privacy policy</a></p>`} {
		if !strings.Contains(page, want) {
			t.Fatalf("the framed page lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, `<h1 class="aemarket-form__title">`) {
		t.Fatal("title=0 leaves out the title")
	}
	if csp := w.Header().Get("Content-Security-Policy"); csp != "frame-ancestors 'self' https://aenix.io" {
		t.Fatalf("frame-ancestors: %q", csp)
	}
	plain := hs.do(httptest.NewRequest(http.MethodGet, "http://forms.example/f/magnet?theme=nonsense", nil)).Body.String()
	if !strings.Contains(plain, `<html lang="en">`) || !strings.Contains(plain, `<div class="aemarket-form">`) || strings.Contains(plain, "aemarket-form-height") || !strings.Contains(plain, `<h1 class="aemarket-form__title">`) {
		t.Fatal("the plain page has no theme, no height script and its title")
	}
	// A failed submission keeps the view.
	bad := hs.validForm("magnet", map[string]string{"_embed": "1", "_theme": "dark", "email": "nope"})
	w = hs.do(encodedPost("magnet", bad))
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), `<body class="aemarket-embed">`) || !strings.Contains(w.Body.String(), `name="_embed" value="1"`) {
		t.Fatalf("the error page keeps the view: %d\n%s", w.Code, w.Body)
	}
	// A framed form with a redirect sends the whole page there.
	w = hs.do(encodedPost("magnet-redir", hs.validForm("magnet-redir", map[string]string{"_embed": "1"})))
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `window.top.location.href = "https://aenix.io/resources/dora/thank-you/";`) ||
		!strings.Contains(body, `<a href="https://aenix.io/resources/dora/thank-you/" target="_top">Continue</a>`) {
		t.Fatalf("the framed redirect: %d\n%s", w.Code, body)
	}
	// Outside a frame the redirect stays a 303.
	w = hs.do(encodedPost("magnet-redir", hs.validForm("magnet-redir", nil)))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "https://aenix.io/resources/dora/thank-you/" {
		t.Fatalf("redirect %d %v", w.Code, w.Header())
	}
	if _, ok := hs.b.got[len(hs.b.got)-1].answers["_embed"]; ok {
		t.Fatal("the view is not an answer")
	}
	// Pages without a form of their own may not be framed by others.
	w = hs.do(httptest.NewRequest(http.MethodGet, "http://forms.example/f/nothing", nil))
	if w.Header().Get("Content-Security-Policy") != "frame-ancestors 'self'" {
		t.Fatalf("not found page: %q", w.Header().Get("Content-Security-Policy"))
	}
}

// The embed script reads the container's theme and title, links the
// privacy notice and shows the download.
func TestScriptThemeTitlePrivacyDownload(t *testing.T) {
	hs := magnetHarness(t)
	js := hs.do(httptest.NewRequest(http.MethodGet, "http://forms.example/f/magnet.js", nil)).Body.String()
	for _, want := range []string{`root.getAttribute("data-theme")`, `root.getAttribute("data-title") !== "hide"`, `"privacy_url":"https://aenix.io/privacy-policy/"`,
		`"privacy":"Privacy policy"`, "aemarket-form__download", `[data-theme=dark]`} {
		if !strings.Contains(js, want) {
			t.Fatalf("the script lacks %q", want)
		}
	}
}

// The view of a form's page comes only from known values.
func TestViewOf(t *testing.T) {
	q := url.Values{"embed": {"1"}, "theme": {"dark"}, "title": {"0"}}
	if v := viewOf(q.Get); v != (pageView{Theme: "dark", Embed: true, HideTitle: true}) {
		t.Fatalf("%+v", v)
	}
	q = url.Values{"embed": {"yes"}, "theme": {"<x>"}, "title": {"1"}}
	if v := viewOf(q.Get); v != (pageView{}) {
		t.Fatalf("%+v", v)
	}
	h := map[string]string{}
	(pageView{Theme: "light", Embed: true, HideTitle: true}).hidden(h)
	if v := viewFromFields(func(k string) string { return h[k] }); v != (pageView{Theme: "light", Embed: true, HideTitle: true}) {
		t.Fatalf("round trip %+v", v)
	}
}
