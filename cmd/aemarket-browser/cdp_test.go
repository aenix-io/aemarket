package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const smokePage = `<!doctype html><html><body>
<input id="title" oninput="document.getElementById('seen').textContent = this.value">
<div id="seen"></div>
<div id="editor" contenteditable="true" style="min-height:40px"></div>
<input type="file" id="file" style="display:none" onchange="document.getElementById('picked').textContent = this.files[0].name">
<div id="picked"></div>
<button onclick="location.hash = 'next'">Далее к настройкам</button>
</body></html>`

// TestCDPPage drives a real headless Chromium through the page helpers;
// it runs only where a Chromium is installed.
func TestCDPPage(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	var chrome string
	// Google Chrome first: CI runners carry a maintained Chrome next to a
	// Chromium snapshot.
	for _, c := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(c); err == nil {
			chrome = p
			break
		}
	}
	if chrome == "" {
		t.Skip("no Chromium here")
	}
	t.Logf("browser: %s", chrome)
	// The fake-page tests shorten the timeouts to milliseconds (init in
	// worker_test.go); a real browser on a busy runner needs the real ones.
	find, load := findTimeout, loadTimeout
	findTimeout, loadTimeout = 30*time.Second, 90*time.Second
	t.Cleanup(func() { findTimeout, loadTimeout = find, load })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, smokePage) }))
	defer srv.Close()
	out := &lockedBuffer{}
	b := &cdpBrowsers{profiles: t.TempDir(), chrome: chrome, headless: true, log: slog.New(slog.NewTextHandler(io.Discard, nil)), output: out}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the browser's output:\n%s", out.String())
		}
	})
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p, release, err := b.Open(ctx, "acct")
	if err != nil {
		t.Fatal(err)
	}
	defer release(false)
	if err := p.Navigate(ctx, srv.URL+"/"); err != nil {
		state, serr := p.(*cdpPage).eval(ctx, `navigator.userAgent + " | " + location.href + " | " + document.readyState`)
		t.Fatalf("navigate to %s: %v (the tab: %s %v)", srv.URL, err, state, serr)
	}
	if _, err := p.Find(ctx, []string{"#nothing", "#title"}, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := p.Fill(ctx, "#title", "Заголовок"); err != nil {
		t.Fatal(err)
	}
	if err := p.Paste(ctx, "#editor", "line one"); err != nil {
		t.Fatal(err)
	}
	if err := p.InsertHTML(ctx, "#editor", "<b>bold</b>"); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "pic.png")
	_ = os.WriteFile(f, []byte("x"), 0o600)
	if err := p.Upload(ctx, "#file", []string{f}); err != nil {
		t.Fatal(err)
	}
	cp := p.(*cdpPage)
	got, _ := cp.eval(ctx, `document.getElementById('seen').textContent + "|" + document.getElementById('editor').innerHTML + "|" + document.getElementById('picked').textContent`)
	if got != "Заголовок|line one<b>bold</b>|pic.png" {
		t.Fatalf("page state %q", got)
	}
	if !p.HasText(ctx, []string{"Далее к настройкам"}) || p.HasText(ctx, []string{"Опубликовать"}) {
		t.Fatal("HasText")
	}
	if _, err := p.ClickText(ctx, []string{"Далее"}, time.Second); err != nil {
		t.Fatal(err)
	}
	u, _ := p.URL(ctx)
	if !strings.HasSuffix(u, "#next") {
		t.Fatalf("url %q", u)
	}
	png, err := p.Screenshot(ctx)
	if err != nil || !strings.HasPrefix(string(png), "\x89PNG") {
		t.Fatalf("screenshot: %v", err)
	}
}

// lockedBuffer collects the browser's output, written from its own
// goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
