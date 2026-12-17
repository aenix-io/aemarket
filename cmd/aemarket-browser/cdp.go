package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// cdpBrowsers keeps one Chromium per account, each with its persistent
// profile <profiles>/<account id>, in a visible window on the X display, so
// the browser view shows what the scripts do and the owner can log in or
// finish a handed-off post there. A browser stays open between jobs.
type cdpBrowsers struct {
	profiles string
	chrome   string
	headless bool
	// noSandbox runs Chromium without its sandbox (a container without
	// user namespaces).
	noSandbox bool
	log       *slog.Logger
	// output, when set, receives Chromium's own stdout and stderr.
	output io.Writer

	mu       sync.Mutex
	browsers map[string]*cdpBrowser
}

type cdpBrowser struct {
	ctx    context.Context
	cancel context.CancelFunc
	// kept are the tabs left open for the owner, oldest first.
	kept []context.CancelFunc
}

// maxKept bounds the tabs a browser keeps open for the owner.
const maxKept = 5

func (b *cdpBrowsers) start(accountID string) (*cdpBrowser, error) {
	dir := filepath.Join(b.profiles, safe(accountID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.UserDataDir(dir),
		chromedp.NoFirstRun,
		chromedp.WindowSize(1440, 1000),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("lang", "ru-RU,en-US"),
	)
	if !b.headless {
		opts = append(opts, chromedp.VisibleWindow)
	}
	if b.noSandbox {
		opts = append(opts, chromedp.NoSandbox)
	}
	if b.chrome != "" {
		opts = append(opts, chromedp.ExecPath(b.chrome))
	}
	if b.output != nil {
		opts = append(opts, chromedp.CombinedOutput(b.output))
	}
	actx, acancel := chromedp.NewExecAllocator(context.Background(), opts...)
	bctx, bcancel := chromedp.NewContext(actx)
	// The first run starts the browser; it must not carry a timeout.
	if err := chromedp.Do(bctx); err != nil {
		bcancel()
		acancel()
		return nil, fmt.Errorf("start Chromium for %s: %w", accountID, err)
	}
	return &cdpBrowser{ctx: bctx, cancel: func() { bcancel(); acancel() }}, nil
}

// Open is a new tab in the account's browser, started on first use and
// started again when it was closed.
func (b *cdpBrowsers) Open(_ context.Context, accountID string) (Page, func(bool), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.browsers == nil {
		b.browsers = map[string]*cdpBrowser{}
	}
	for attempt := 0; attempt < 2; attempt++ {
		br := b.browsers[accountID]
		if br == nil || br.ctx.Err() != nil {
			nb, err := b.start(accountID)
			if err != nil {
				return nil, nil, err
			}
			br, b.browsers[accountID] = nb, nb
		}
		tctx, tcancel := chromedp.NewContext(br.ctx)
		if err := chromedp.Do(tctx); err != nil {
			tcancel()
			b.log.Warn("the browser of the account does not answer; starting it again", "account", accountID, "err", err)
			br.cancel()
			delete(b.browsers, accountID)
			continue
		}
		release := func(keep bool) {
			if !keep {
				tcancel()
				return
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			br.kept = append(br.kept, tcancel)
			for len(br.kept) > maxKept {
				br.kept[0]()
				br.kept = br.kept[1:]
			}
		}
		return &cdpPage{tab: tctx}, release, nil
	}
	return nil, nil, fmt.Errorf("the browser of %s does not start", accountID)
}

// Close stops every browser.
func (b *cdpBrowsers) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, br := range b.browsers {
		br.cancel()
	}
	b.browsers = nil
}

// cdpPage is a tab driven through the DevTools protocol.
type cdpPage struct{ tab context.Context }

// bound runs an action on the tab, ended by ctx or the timeout.
func (p *cdpPage) bound(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	tctx, cancel := context.WithTimeout(p.tab, timeout)
	stop := context.AfterFunc(ctx, cancel)
	return tctx, func() { stop(); cancel() }
}

func js(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func (p *cdpPage) eval(ctx context.Context, expr string) (string, error) {
	c, cancel := p.bound(ctx, 30*time.Second)
	defer cancel()
	return chromedp.Run(c, chromedp.Evaluate[string](expr, chromedp.EvalAwaitPromise))
}

func (p *cdpPage) Navigate(ctx context.Context, url string) error {
	c, cancel := p.bound(ctx, loadTimeout)
	defer cancel()
	return chromedp.Do(c, chromedp.Navigate(url))
}

const findJS = `(() => {
  const sels = %s;
  for (const s of sels) {
    let e = null;
    try { e = document.querySelector(s); } catch (_) { continue; }
    if (e && (e.type === "file" || e.getClientRects().length > 0)) return s;
  }
  return "";
})()`

func (p *cdpPage) Find(ctx context.Context, sels []string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	for {
		if s, err := p.eval(ctx, fmt.Sprintf(findJS, js(sels))); err == nil && s != "" {
			return s, nil
		}
		if time.Now().After(deadline) {
			return "", ErrNotFound
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (p *cdpPage) Exists(ctx context.Context, sels []string) bool {
	s, err := p.eval(ctx, fmt.Sprintf(findJS, js(sels)))
	return err == nil && s != ""
}

// fillJS sets a value the way typing would, so the page's framework sees
// it: the native setter and an input event for fields, insertText for an
// editor.
const fillJS = `(() => {
  const e = document.querySelector(%s), text = %s;
  if (!e) return "missing";
  e.scrollIntoView({block: "center"});
  e.focus();
  if (e instanceof HTMLInputElement || e instanceof HTMLTextAreaElement) {
    const proto = e instanceof HTMLInputElement ? HTMLInputElement.prototype : HTMLTextAreaElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value").set.call(e, text);
    e.dispatchEvent(new Event("input", {bubbles: true}));
    e.dispatchEvent(new Event("change", {bubbles: true}));
    return "ok";
  }
  document.execCommand("selectAll", false);
  document.execCommand("insertText", false, text);
  return "ok";
})()`

func (p *cdpPage) Fill(ctx context.Context, sel, text string) error {
	r, err := p.eval(ctx, fmt.Sprintf(fillJS, js(sel), js(text)))
	if err == nil && r != "ok" {
		err = ErrNotFound
	}
	return err
}

// pasteJS pastes plain text as the clipboard would; an editor that does
// not take the paste event gets the text inserted.
const pasteJS = `(() => {
  const e = document.querySelector(%s), text = %s;
  if (!e) return "missing";
  e.scrollIntoView({block: "center"});
  e.focus();
  if (e instanceof HTMLInputElement || e instanceof HTMLTextAreaElement) return "field";
  const dt = new DataTransfer();
  dt.setData("text/plain", text);
  const ev = new ClipboardEvent("paste", {clipboardData: dt, bubbles: true, cancelable: true});
  if (e.dispatchEvent(ev)) document.execCommand("insertText", false, text);
  return "ok";
})()`

func (p *cdpPage) Paste(ctx context.Context, sel, text string) error {
	r, err := p.eval(ctx, fmt.Sprintf(pasteJS, js(sel), js(text)))
	switch {
	case err != nil:
		return err
	case r == "field":
		return p.Fill(ctx, sel, text)
	case r != "ok":
		return ErrNotFound
	}
	return nil
}

const insertHTMLJS = `(() => {
  const e = document.querySelector(%s);
  if (!e) return "missing";
  e.scrollIntoView({block: "center"});
  e.focus();
  document.execCommand("insertHTML", false, %s);
  return "ok";
})()`

func (p *cdpPage) InsertHTML(ctx context.Context, sel, html string) error {
	r, err := p.eval(ctx, fmt.Sprintf(insertHTMLJS, js(sel), js(html)))
	if err == nil && r != "ok" {
		err = ErrNotFound
	}
	return err
}

func (p *cdpPage) Press(ctx context.Context, sel, key string) error {
	keys := map[string]string{"Enter": kb.Enter, "Tab": kb.Tab, "Escape": kb.Escape}[key]
	if keys == "" {
		keys = key
	}
	c, cancel := p.bound(ctx, findTimeout)
	defer cancel()
	return chromedp.Do(c, chromedp.Focus(chromedp.CSS(sel)), chromedp.KeyEvent(keys))
}

func (p *cdpPage) Click(ctx context.Context, sel string) error {
	c, cancel := p.bound(ctx, findTimeout)
	defer cancel()
	return chromedp.Do(c, chromedp.ScrollIntoView(chromedp.CSS(sel)), chromedp.Click(chromedp.CSS(sel)))
}

// markTextJS marks the first visible button or link whose text is one of
// texts (exactly, else at its start) and returns the text it matched.
const markTextJS = `(() => {
  const texts = %s, mark = %s;
  const els = [...document.querySelectorAll('button, a, [role="button"], [role="menuitem"], [role="option"], label, li')]
    .filter(e => e.getClientRects().length > 0 && !e.disabled);
  const norm = s => (s || "").replace(/\s+/g, " ").trim();
  for (const pass of [0, 1]) {
    for (const t of texts) {
      const e = els.find(e => pass === 0 ? norm(e.innerText) === t || e.getAttribute("aria-label") === t : norm(e.innerText).startsWith(t));
      if (e) { e.setAttribute("data-aemarket-click", mark); return t; }
    }
  }
  return "";
})()`

func (p *cdpPage) ClickText(ctx context.Context, texts []string, timeout time.Duration) (string, error) {
	mark := fmt.Sprintf("m%d", time.Now().UnixNano())
	deadline := time.Now().Add(timeout)
	for {
		t, err := p.eval(ctx, fmt.Sprintf(markTextJS, js(texts), js(mark)))
		if err == nil && t != "" {
			return t, p.Click(ctx, `[data-aemarket-click="`+mark+`"]`)
		}
		if time.Now().After(deadline) {
			return "", ErrNotFound
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (p *cdpPage) HasText(ctx context.Context, texts []string) bool {
	t, err := p.eval(ctx, fmt.Sprintf(markTextJS, js(texts), js("probe")))
	return err == nil && t != ""
}

func (p *cdpPage) Upload(ctx context.Context, sel string, files []string) error {
	c, cancel := p.bound(ctx, findTimeout)
	defer cancel()
	return chromedp.Do(c, chromedp.SetUploadFiles(chromedp.CSS(sel), files))
}

func (p *cdpPage) URL(ctx context.Context) (string, error) {
	c, cancel := p.bound(ctx, 10*time.Second)
	defer cancel()
	return chromedp.Run(c, chromedp.Location())
}

func (p *cdpPage) Screenshot(ctx context.Context) ([]byte, error) {
	c, cancel := p.bound(ctx, 30*time.Second)
	defer cancel()
	return chromedp.Run(c, chromedp.FullScreenshot(100))
}
