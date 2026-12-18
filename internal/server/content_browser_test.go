package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	content "github.com/aenix-io/aemarket/internal/content"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	pub "github.com/aenix-io/aemarket/pkg/content"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
)

const browserToken = "worker-secret-token"

var shotPNG = append([]byte("\x89PNG\r\n\x1a\n"), []byte("image bytes")...)

type browserWorld struct {
	t      *testing.T
	f      *salestest.Fixture
	srv    *Server
	ts     *httptest.Server
	ids    map[string]string
	imgSHA string
}

func newBrowserWorld(t *testing.T, viewURL string) *browserWorld {
	t.Helper()
	f := salestest.New(t)
	files, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = files
	sha, _, err := files.Put(bytes.NewReader(shotPNG), 0)
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Publish.BrowserToken = browserToken
	f.Svc.Publish.BrowserViewURL = viewURL
	f.Svc.Publish.Media = content.BlobMedia{Files: files, Origin: "https://market.test", Key: []byte("media-key"), Now: func() time.Time { return salestest.Today }}
	p := access.Policy{Users: map[string]access.User{"editor": {GitHub: "editor"}}, Bindings: []access.Binding{{Role: "editor", Users: []string{"editor"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	accts := []pub.Account{{ID: "habr1", Destination: pub.DestHabr, Name: "Habr", ConnectedBy: "root", State: pub.AccountOK}}
	v := pub.Variant{ID: "v1", Destination: pub.DestHabr, AccountID: "habr1", Status: pub.StatusPublishing, CreatedBy: "root",
		Parts: []pub.Part{{Text: "Body", Media: []pub.Media{{SHA: sha, Name: "img/01.png", Type: "image/png"}}}}, CreatedAt: salestest.Today.Format(time.RFC3339)}
	j := pub.BrowserJob{ID: "j1", VariantID: "v1", AccountID: "habr1", Destination: pub.DestHabr, Script: pub.ScriptHabr, Status: pub.JobQueued,
		Input: pub.BrowserInput{Title: "T", Images: v.Parts[0].Media}, CreatedAt: salestest.Today.Format(time.RFC3339)}
	if err := f.Store.Apply("root", "seed", store.Change{Publish: store.PublishChange{Accounts: &accts, Variants: []pub.Variant{v}, Jobs: []pub.BrowserJob{j}}}); err != nil {
		t.Fatal(err)
	}
	s := New(Config{PublicURL: "https://market.test", Admins: []string{"github:root"}}, f.Svc)
	ids := map[string]string{}
	for _, login := range []string{"editor", "root"} {
		ids[login] = s.auth.putSession(persistedSession{Principal: "github:" + login, Created: time.Now()})
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return &browserWorld{t: t, f: f, srv: s, ts: ts, ids: ids, imgSHA: sha}
}

// reply is the part of a response the tests check, taken after the body is
// read and closed.
type reply struct {
	StatusCode int
	Header     http.Header
}

func (w *browserWorld) do(method, path, token, user string, body io.Reader) (reply, []byte) {
	w.t.Helper()
	req, _ := http.NewRequest(method, w.ts.URL+path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if user != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: w.ids[user]})
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return reply{StatusCode: resp.StatusCode, Header: resp.Header}, raw
}

func TestBrowserWorkerToken(t *testing.T) {
	w := newBrowserWorld(t, "")
	for _, tok := range []string{"", "wrong", browserToken + "x"} {
		if resp, _ := w.do("POST", "/hooks/content-browser/claim", tok, "root", strings.NewReader(`{}`)); resp.StatusCode != 401 {
			t.Errorf("token %q: %d", tok, resp.StatusCode)
		}
	}
	w.f.Svc.Publish.BrowserToken = ""
	if resp, _ := w.do("POST", "/hooks/content-browser/claim", browserToken, "", strings.NewReader(`{}`)); resp.StatusCode != 404 {
		t.Errorf("worker routes without a token configured: %d", resp.StatusCode)
	}
}

func TestBrowserWorkerFlow(t *testing.T) {
	w := newBrowserWorld(t, "")
	if resp, _ := w.do("GET", "/hooks/content-browser/media/"+w.imgSHA, browserToken, "", nil); resp.StatusCode != 404 {
		t.Fatalf("media of a queued job: %d", resp.StatusCode)
	}
	resp, raw := w.do("POST", "/hooks/content-browser/claim", browserToken, "", strings.NewReader(`{"worker":"w1"}`))
	var j pub.BrowserJob
	if resp.StatusCode != 200 || json.Unmarshal(raw, &j) != nil || j.ID != "j1" || j.TakenBy != "w1" {
		t.Fatalf("claim: %d %s", resp.StatusCode, raw)
	}
	if resp, _ := w.do("POST", "/hooks/content-browser/claim", browserToken, "", strings.NewReader(`{"worker":"w2"}`)); resp.StatusCode != 204 {
		t.Fatalf("empty queue: %d", resp.StatusCode)
	}
	resp, raw = w.do("GET", "/hooks/content-browser/media/"+w.imgSHA, browserToken, "", nil)
	if resp.StatusCode != 200 || !bytes.Equal(raw, shotPNG) {
		t.Fatalf("media: %d", resp.StatusCode)
	}
	if resp, _ := w.do("GET", "/hooks/content-browser/media/"+strings.Repeat("0", 64), browserToken, "", nil); resp.StatusCode != 404 {
		t.Fatalf("a file of no job: %d", resp.StatusCode)
	}
	resp, raw = w.do("POST", "/hooks/content-browser/j1/screenshot?step=title", browserToken, "", bytes.NewReader(shotPNG))
	if resp.StatusCode != 201 || !strings.Contains(string(raw), `"step":"title"`) {
		t.Fatalf("screenshot: %d %s", resp.StatusCode, raw)
	}
	if resp, _ := w.do("POST", "/hooks/content-browser/j1/screenshot?step=x", browserToken, "", strings.NewReader("GIF89a")); resp.StatusCode != 415 {
		t.Fatalf("not a PNG: %d", resp.StatusCode)
	}
	big := io.MultiReader(bytes.NewReader(shotPNG), io.LimitReader(zeros{}, 21<<20))
	if resp, _ := w.do("POST", "/hooks/content-browser/j1/screenshot?step=big", browserToken, "", big); resp.StatusCode != 413 {
		t.Fatalf("a screenshot over 20 MB: %d", resp.StatusCode)
	}
	resp, raw = w.do("POST", "/hooks/content-browser/j1/finish", browserToken, "", strings.NewReader(`{"status":"handed_off","url":"https://habr.com/ru/article/edit/9/"}`))
	if resp.StatusCode != 200 {
		t.Fatalf("finish: %d %s", resp.StatusCode, raw)
	}
	v := w.f.Store.Publishing().Variants[0]
	if v.Status != pub.StatusHandedOff || v.Result.Handoff != "https://habr.com/ru/article/edit/9/" || len(v.Result.Screenshots) != 1 {
		t.Fatalf("variant: %+v", v)
	}
	if resp, _ := w.do("POST", "/hooks/content-browser/j1/finish", browserToken, "", strings.NewReader(`{"status":"done"}`)); resp.StatusCode != 409 {
		t.Fatalf("a finished job finished again: %d", resp.StatusCode)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// upstream is a fake noVNC: a page, and a websocket handshake it answers
// with 101 and then echoes.
func upstream(t *testing.T) (*httptest.Server, chan *http.Request) {
	seen := make(chan *http.Request, 4)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Clone(r.Context())
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			conn, rw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
			_ = rw.Flush()
			buf := make([]byte, 4)
			if _, err := io.ReadFull(rw, buf); err == nil {
				_, _ = rw.Write(buf)
				_ = rw.Flush()
			}
			return
		}
		_, _ = io.WriteString(w, "<title>noVNC</title> "+r.URL.Path)
	}))
	t.Cleanup(up.Close)
	return up, seen
}

func TestBrowserViewAdminOnly(t *testing.T) {
	up, seen := upstream(t)
	w := newBrowserWorld(t, up.URL+"/")
	resp, _ := w.do("GET", "/content/browser-view/vnc.html", "", "", nil)
	if resp.StatusCode != 302 || !strings.HasPrefix(resp.Header.Get("Location"), "/auth/login?return=") {
		t.Fatalf("not signed in: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp, _ := w.do("GET", "/content/browser-view/vnc.html", "", "editor", nil); resp.StatusCode != 403 {
		t.Fatalf("an editor saw the browser: %d", resp.StatusCode)
	}
	resp, raw := w.do("GET", "/content/browser-view/vnc.html", "", "root", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "noVNC</title> /vnc.html") {
		t.Fatalf("admin: %d %s", resp.StatusCode, raw)
	}
	if r := <-seen; r.Header.Get("Cookie") != "" {
		t.Fatalf("the session cookie reached the browser worker: %q", r.Header.Get("Cookie"))
	}

	// The websocket handshake passes through, also with gzip accepted.
	u, _ := url.Parse(w.ts.URL)
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	req := "GET /content/browser-view/websockify HTTP/1.1\r\nHost: " + u.Host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\nAccept-Encoding: gzip\r\nCookie: " + sessionCookie + "=" + w.ids["root"] + "\r\n\r\n"
	if _, err := io.WriteString(conn, req); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	res, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 101 {
		t.Fatalf("upgrade: %v", res)
	}
	if r := <-seen; r.URL.Path != "/websockify" {
		t.Fatalf("upstream path %q", r.URL.Path)
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, 4)
	if _, err := io.ReadFull(br, echo); err != nil || string(echo) != "ping" {
		t.Fatalf("echo %q %v", echo, err)
	}
}

func TestBrowserViewNotConfigured(t *testing.T) {
	w := newBrowserWorld(t, "")
	resp, raw := w.do("GET", "/content/browser-view/", "", "root", nil)
	if resp.StatusCode != 503 || !strings.Contains(string(raw), "AEMARKET_BROWSER_VIEW_URL") {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
}

func TestPublicMediaSigned(t *testing.T) {
	w := newBrowserWorld(t, "")
	m := w.f.Svc.Publish.Media.(content.BlobMedia)
	link := m.PublicURL(w.imgSHA, "img/01.png")
	u, err := url.Parse(link)
	if err != nil || link == "" {
		t.Fatalf("link %q", link)
	}
	resp, raw := w.do("GET", u.RequestURI(), "", "", nil)
	if resp.StatusCode != 200 || !bytes.Equal(raw, shotPNG) || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("good link: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	forged := strings.Replace(u.RequestURI(), "sig=", "sig=0", 1)
	if resp, _ := w.do("GET", forged, "", "", nil); resp.StatusCode != 404 {
		t.Fatalf("forged: %d", resp.StatusCode)
	}
	other := strings.Replace(u.RequestURI(), w.imgSHA, strings.Repeat("0", 64), 1)
	if resp, _ := w.do("GET", other, "", "", nil); resp.StatusCode != 404 {
		t.Fatalf("another file under the same signature: %d", resp.StatusCode)
	}
	m.Now = func() time.Time { return salestest.Today.Add(31 * 24 * time.Hour) }
	w.f.Svc.Publish.Media = m
	if resp, _ := w.do("GET", u.RequestURI(), "", "", nil); resp.StatusCode != 404 {
		t.Fatalf("expired: %d", resp.StatusCode)
	}
}
