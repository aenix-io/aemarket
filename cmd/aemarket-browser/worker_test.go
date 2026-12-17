package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	pub "github.com/aenix-io/aemarket/pkg/content"
)

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), []byte("shot")...)

func init() {
	findTimeout, loadTimeout, loginTimeout, loginPoll = 50*time.Millisecond, 50*time.Millisecond, 100*time.Millisecond, 10*time.Millisecond
	uploadSettle = 0
}

// fakePage records what a script does. present are the selectors on the
// page, texts the buttons; url is where it is, and urls the addresses it
// goes to after each click, in order.
type fakePage struct {
	mu      sync.Mutex
	present map[string]bool
	texts   map[string]bool
	url     string
	onClick map[string]string
	calls   []string
}

func (p *fakePage) rec(s string) { p.mu.Lock(); p.calls = append(p.calls, s); p.mu.Unlock() }

func (p *fakePage) Navigate(_ context.Context, u string) error {
	p.rec("navigate " + u)
	if p.url == "" || !strings.Contains(p.url, "login") {
		p.url = u
	}
	return nil
}
func (p *fakePage) Find(_ context.Context, sels []string, _ time.Duration) (string, error) {
	for _, s := range sels {
		if p.present[s] {
			return s, nil
		}
	}
	return "", ErrNotFound
}
func (p *fakePage) Exists(ctx context.Context, sels []string) bool {
	_, err := p.Find(ctx, sels, 0)
	return err == nil
}
func (p *fakePage) Fill(_ context.Context, sel, text string) error {
	p.rec("fill " + sel + " = " + text)
	return nil
}
func (p *fakePage) Paste(_ context.Context, sel, text string) error {
	p.rec("paste " + sel + " = " + text)
	return nil
}
func (p *fakePage) InsertHTML(_ context.Context, sel, h string) error {
	p.rec("html " + sel + " = " + h)
	return nil
}
func (p *fakePage) Press(_ context.Context, sel, key string) error {
	p.rec("press " + key)
	return nil
}
func (p *fakePage) Click(_ context.Context, sel string) error { p.rec("click " + sel); return nil }
func (p *fakePage) ClickText(_ context.Context, texts []string, _ time.Duration) (string, error) {
	for _, t := range texts {
		if p.texts[t] {
			p.rec("button " + t)
			if u := p.onClick[t]; u != "" {
				p.url = u
			}
			return t, nil
		}
	}
	return "", ErrNotFound
}
func (p *fakePage) HasText(_ context.Context, texts []string) bool {
	for _, t := range texts {
		if p.texts[t] {
			return true
		}
	}
	return false
}
func (p *fakePage) Upload(_ context.Context, sel string, files []string) error {
	p.rec("upload " + strings.Join(files, ","))
	return nil
}
func (p *fakePage) URL(context.Context) (string, error)        { return p.url, nil }
func (p *fakePage) Screenshot(context.Context) ([]byte, error) { return pngBytes, nil }

func (p *fakePage) did(prefix string) bool {
	for _, c := range p.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func set(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

type fakeBrowsers struct {
	page *fakePage
	kept []bool
}

func (b *fakeBrowsers) Open(context.Context, string) (Page, func(bool), error) {
	return b.page, func(keep bool) { b.kept = append(b.kept, keep) }, nil
}

// fakeMarket is aemarket's worker routes.
type fakeMarket struct {
	mu       sync.Mutex
	jobs     []pub.BrowserJob
	shots    []string
	finished map[string]map[string]string
	files    map[string][]byte
	auth     []string
}

func (m *fakeMarket) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /hooks/content-browser/claim", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["worker"] != "w1" {
			t.Errorf("worker name %q", in["worker"])
		}
		if len(m.jobs) == 0 {
			w.WriteHeader(204)
			return
		}
		j := m.jobs[0]
		m.jobs = m.jobs[1:]
		_ = json.NewEncoder(w).Encode(j)
	})
	mux.HandleFunc("POST /hooks/content-browser/{id}/screenshot", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.Header.Get("Content-Type") != "image/png" || string(raw) != string(pngBytes) {
			t.Errorf("screenshot body %q type %q", raw, r.Header.Get("Content-Type"))
		}
		m.mu.Lock()
		m.shots = append(m.shots, r.PathValue("id")+":"+r.URL.Query().Get("step"))
		m.mu.Unlock()
		w.WriteHeader(201)
		_, _ = io.WriteString(w, `{}`)
	})
	mux.HandleFunc("POST /hooks/content-browser/{id}/finish", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		m.mu.Lock()
		m.finished[r.PathValue("id")] = in
		m.mu.Unlock()
		_, _ = io.WriteString(w, `{}`)
	})
	mux.HandleFunc("GET /hooks/content-browser/media/{sha}", func(w http.ResponseWriter, r *http.Request) {
		b, ok := m.files[r.PathValue("sha")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		m.auth = append(m.auth, r.Header.Get("Authorization"))
		m.mu.Unlock()
		mux.ServeHTTP(w, r)
	})
}

func newTestWorker(t *testing.T, m *fakeMarket, page *fakePage) (*worker, *fakeBrowsers) {
	srv := httptest.NewServer(m.handler(t))
	t.Cleanup(srv.Close)
	b := &fakeBrowsers{page: page}
	return &worker{api: newClient(srv.URL, "tok"), browsers: b, name: "w1", every: true, tmp: t.TempDir(),
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}, b
}

var shaA = strings.Repeat("a", 64)

func habrJob() pub.BrowserJob {
	img := pub.Media{SHA: shaA, Name: "img/01.png", Type: "image/png"}
	return pub.BrowserJob{ID: "j1", AccountID: "habr1", Destination: pub.DestHabr, Script: pub.ScriptHabr,
		Input: pub.BrowserInput{Title: "Заголовок", Body: "# Раздел\n\n![схема](img/01.png)\n\nТекст.", Images: []pub.Media{img}, Cover: &img}}
}

func habrPage() *fakePage {
	s := habrSelectors
	return &fakePage{
		present: set(s.Title[1], s.Body[2], s.ImageInput[0], s.SettingsReady[1]),
		texts:   set("Далее к настройкам", "Опубликовать"),
		onClick: map[string]string{"Далее к настройкам": "https://habr.com/ru/article/edit/42/settings/"},
	}
}

func TestWorkerRunsHabrToTheSettings(t *testing.T) {
	m := &fakeMarket{jobs: []pub.BrowserJob{habrJob()}, finished: map[string]map[string]string{}, files: map[string][]byte{shaA: pngBytes}}
	page := habrPage()
	w, b := newTestWorker(t, m, page)
	found, err := w.once(context.Background())
	if err != nil || !found {
		t.Fatalf("once: %v %v", found, err)
	}
	fin := m.finished["j1"]
	if fin["status"] != "handed_off" || fin["url"] != "https://habr.com/ru/article/edit/42/settings/" || fin["error"] != "" {
		t.Fatalf("finish %+v (calls %v)", fin, page.calls)
	}
	for _, forbidden := range habrSelectors.Forbidden {
		if page.did("button " + forbidden) {
			t.Fatalf("the script pressed %q", forbidden)
		}
	}
	if !page.did("paste " + habrSelectors.Body[2] + " = # Раздел\n\nТекст.") {
		t.Errorf("the body with its image line dropped was not pasted: %v", page.calls)
	}
	if !page.did("upload ") {
		t.Errorf("the image was not uploaded: %v", page.calls)
	}
	if len(m.shots) < 5 || m.shots[0] != "j1:open the editor" {
		t.Errorf("screenshots %v", m.shots)
	}
	if len(b.kept) != 1 || !b.kept[0] {
		t.Errorf("the handed-off tab was not kept for the owner: %v", b.kept)
	}
	for _, a := range m.auth {
		if a != "Bearer tok" {
			t.Fatalf("authorization %q", a)
		}
	}
	if found, err := w.once(context.Background()); found || err != nil {
		t.Fatalf("empty queue: %v %v", found, err)
	}
}

func TestWorkerFailsAStepWithItsName(t *testing.T) {
	m := &fakeMarket{jobs: []pub.BrowserJob{habrJob()}, finished: map[string]map[string]string{}, files: map[string][]byte{shaA: pngBytes}}
	page := habrPage()
	page.present = set(habrSelectors.Title[0]) // no editor body
	w, _ := newTestWorker(t, m, page)
	if _, err := w.once(context.Background()); err != nil {
		t.Fatal(err)
	}
	fin := m.finished["j1"]
	if fin["status"] != "failed" || !strings.HasPrefix(fin["error"], "step body: the text editor is not on the page") {
		t.Fatalf("finish %+v", fin)
	}
	if m.shots[len(m.shots)-1] != "j1:body" {
		t.Fatalf("no screenshot of the failed step: %v", m.shots)
	}
}

func TestWorkerMissingFileAndUnknownScript(t *testing.T) {
	j := habrJob()
	unknown := pub.BrowserJob{ID: "j2", AccountID: "a", Script: "fax"}
	m := &fakeMarket{jobs: []pub.BrowserJob{j, unknown}, finished: map[string]map[string]string{}, files: map[string][]byte{}}
	w, _ := newTestWorker(t, m, habrPage())
	_, _ = w.once(context.Background())
	_, _ = w.once(context.Background())
	if f := m.finished["j1"]; f["status"] != "failed" || !strings.Contains(f["error"], "download the files") {
		t.Errorf("missing file: %+v", f)
	}
	if f := m.finished["j2"]; f["status"] != "failed" || !strings.Contains(f["error"], `no script "fax"`) {
		t.Errorf("unknown script: %+v", f)
	}
}

func TestOpenNetStopsBeforeSending(t *testing.T) {
	s := openNetSelectors
	page := &fakePage{present: set(s.Title[0], s.Text[0], s.Link[0], s.Captcha[0]), texts: set(s.Submit...)}
	job := pub.BrowserJob{ID: "o", Script: pub.ScriptOpenNet, Input: pub.BrowserInput{Title: "T", Body: "B", OriginalURL: "https://cozystack.io/"}}
	out, err := runOpenNet(context.Background(), page, &Steps{Page: page}, job, Files{})
	if err != nil || out.Status != pub.JobHandedOff || out.URL != s.Form {
		t.Fatalf("%+v %v", out, err)
	}
	if page.did("button ") {
		t.Fatalf("a button was pressed: %v", page.calls)
	}
	if !page.did("fill "+s.Link[0]+" = https://cozystack.io/") || !page.did("click "+s.Captcha[0]) {
		t.Fatalf("calls %v", page.calls)
	}
}

func TestMediumDraftAndPublish(t *testing.T) {
	s := mediumSelectors
	newPage := func() *fakePage {
		return &fakePage{present: set(s.URLInput[0], s.TagInput[1]), texts: set("Import", "See your story", "Publish", "Publish now"),
			onClick: map[string]string{"See your story": "https://medium.com/p/0123abcd/edit", "Publish now": "https://medium.com/@tim/cozystack-0123abcd4567"}}
	}
	job := pub.BrowserJob{ID: "m", Script: pub.ScriptMediumImport, Input: pub.BrowserInput{OriginalURL: "https://aenix.io/blog/x/", Tags: []string{"a", "b", "c", "d", "e", "f"}}}
	page := newPage()
	out, err := runMedium(context.Background(), page, &Steps{Page: page}, job, Files{})
	if err != nil || out.Status != pub.JobHandedOff || out.URL != "https://medium.com/p/0123abcd/edit" || page.did("button Publish now") {
		t.Fatalf("draft: %+v %v %v", out, err, page.calls)
	}
	presses := 0
	for _, c := range page.calls {
		if c == "press Enter" {
			presses++
		}
	}
	if presses != 5 {
		t.Fatalf("Medium takes five topics, the script entered %d", presses)
	}
	job.Input.Publish = true
	page = newPage()
	out, err = runMedium(context.Background(), page, &Steps{Page: page}, job, Files{})
	if err != nil || out.Status != pub.JobDone || out.URL != "https://medium.com/@tim/cozystack-0123abcd4567" {
		t.Fatalf("publish: %+v %v", out, err)
	}
	if _, err := runMedium(context.Background(), page, &Steps{Page: page}, pub.BrowserJob{}, Files{}); err == nil {
		t.Fatal("an import without the original URL")
	}
}

func TestLinkedInArticle(t *testing.T) {
	s := linkedInSelectors
	page := &fakePage{present: set(s.Title[1], s.Body[1], s.CoverInput[2], s.ImageInput[0]), texts: set("Cozy notes", "Image", "Next", "Publish"),
		onClick: map[string]string{"Publish": "https://www.linkedin.com/pulse/cozystack-timur-tukaev-abc/?trackingId=x"}}
	cover := pub.Media{SHA: shaA, Name: "cover.png", Type: "image/png"}
	img := pub.Media{SHA: strings.Repeat("b", 64), Name: "img/02.png", Type: "image/png"}
	job := pub.BrowserJob{ID: "l", Script: pub.ScriptLinkedInArticle, Input: pub.BrowserInput{Title: "T", Newsletter: "Cozy notes",
		BodyHTML: `<h2>A</h2><figure><img src="img/02.png" alt="x"></figure><p>B</p>`, Images: []pub.Media{cover, img}, Cover: &cover}}
	files := Files{BySHA: map[string]string{shaA: "/tmp/1-cover.png", img.SHA: "/tmp/2-02.png"}}
	out, err := runLinkedIn(context.Background(), page, &Steps{Page: page}, job, files)
	if err != nil || out.Status != pub.JobDone || out.URL != "linkedin.com/pulse/cozystack-timur-tukaev-abc/" {
		t.Fatalf("%+v %v %v", out, err, page.calls)
	}
	if !page.did("html "+s.Body[1]+" = <h2>A</h2><p>B</p>") || !page.did("button Cozy notes") {
		t.Fatalf("calls %v", page.calls)
	}
	uploads := 0
	for _, c := range page.calls {
		if strings.HasPrefix(c, "upload ") {
			uploads++
		}
	}
	if uploads != 2 {
		t.Fatalf("the cover and one body image, got %d uploads: %v", uploads, page.calls)
	}
}

func TestLoginWaitsForTheOwner(t *testing.T) {
	m := loginMarkers[pub.DestLinkedInArticle]
	page := &fakePage{present: set(m.Elements[0])}
	job := pub.BrowserJob{ID: "g", Script: pub.ScriptLogin, Destination: pub.DestLinkedInArticle, Input: pub.BrowserInput{LoginURL: "https://www.linkedin.com/login"}}
	out, err := runLogin(context.Background(), page, &Steps{Page: page}, job, Files{})
	if err != nil || out.Status != pub.JobDone {
		t.Fatalf("%+v %v", out, err)
	}
	page = &fakePage{}
	_, err = runLogin(context.Background(), page, &Steps{Page: page}, job, Files{})
	var se *StepError
	if !errors.As(err, &se) || se.Step != "wait for the login" {
		t.Fatalf("timeout: %v", err)
	}
	job.Destination = pub.DestX
	if _, err := runLogin(context.Background(), page, &Steps{Page: page}, job, Files{}); err == nil {
		t.Fatal("a login for an API destination")
	}
}

func TestSelectorTablesAreFilled(t *testing.T) {
	lists := map[string][]string{
		"habr title": habrSelectors.Title, "habr body": habrSelectors.Body, "habr images": habrSelectors.ImageInput,
		"habr settings": habrSelectors.ToSettings, "habr ready": habrSelectors.SettingsReady, "habr forbidden": habrSelectors.Forbidden,
		"medium url": mediumSelectors.URLInput, "medium import": mediumSelectors.ImportBtn, "medium tags": mediumSelectors.TagInput,
		"linkedin title": linkedInSelectors.Title, "linkedin body": linkedInSelectors.Body, "linkedin publish": linkedInSelectors.Publish,
		"opennet title": openNetSelectors.Title, "opennet text": openNetSelectors.Text, "opennet captcha": openNetSelectors.Captcha,
	}
	for name, l := range lists {
		if len(l) == 0 {
			t.Errorf("%s is empty", name)
		}
		for _, x := range l {
			if strings.TrimSpace(x) == "" {
				t.Errorf("%s has an empty entry", name)
			}
		}
	}
	for _, d := range []pub.Destination{pub.DestHabr, pub.DestMedium, pub.DestLinkedInArticle} {
		if len(loginMarkers[d].Elements) == 0 {
			t.Errorf("no login marker for %s", d)
		}
	}
	for _, s := range []string{pub.ScriptHabr, pub.ScriptMediumImport, pub.ScriptLinkedInArticle, pub.ScriptOpenNet, pub.ScriptLogin} {
		if scripts[s] == nil {
			t.Errorf("no script %s", s)
		}
	}
}

func TestParse(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if _, err := parse(nil, env(map[string]string{"AEMARKET_URL": "http://a"}), io.Discard); err == nil {
		t.Error("no token")
	}
	if _, err := parse(nil, env(map[string]string{"AEMARKET_URL": "http://a", "AEMARKET_BROWSER_TOKEN": "t"}), io.Discard); err == nil {
		t.Error("no display")
	}
	c, err := parse([]string{"--poll", "3s"}, env(map[string]string{"AEMARKET_URL": "http://a", "AEMARKET_BROWSER_TOKEN": "t", "DISPLAY": ":99"}), io.Discard)
	if err != nil || c.Poll != 3*time.Second || !c.Every || c.Headless {
		t.Errorf("%+v %v", c, err)
	}
	_ = os.Stderr
}
