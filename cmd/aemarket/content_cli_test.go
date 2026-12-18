package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/contentbridge"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
)

func put(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestContentImportAndSync(t *testing.T) {
	home := t.TempDir()
	put(t, filepath.Join(home, "mem", "project_a.md"), "---\nhome: ~/projects/a\n---\n")
	put(t, filepath.Join(home, "projects", "a", "BACKLOG.md"), "## Статьи\n\n- [ ] «Одна» — черновик — post/article.ru.md\n- [ ] «Вторая» — идея\n")
	put(t, filepath.Join(home, "projects", "a", "post", "article.ru.md"), "# Одна\n\n![Схема](img/01.png)\n")
	put(t, filepath.Join(home, "projects", "a", "post", "img", "01.png"), "\x89PNG\r\n\x1a\n0000000000000000")
	src := contentSources(home, "", filepath.Join(home, "mem"), "none", "none")
	if src.ProjectsDir != filepath.Join(home, "projects") || src.Registry != "" || src.State != "" {
		t.Fatalf("sources: %+v", src)
	}
	if d := contentSources("/home/x", "", "", "", ""); d.MemoryDir != "/home/x/.claude/projects/-home-x/memory" || d.Registry != "/home/x/.claude-dashboard/docs.json" || d.State != "/home/x/.claude-dashboard/state.json" {
		t.Fatalf("defaults: %+v", d)
	}

	f := salestest.New(t)
	blobs, _ := blobstore.New(filepath.Join(t.TempDir(), "files"))
	f.Svc.Files = blobs
	var out bytes.Buffer
	stdout = &out
	defer func() { stdout = os.Stdout }()
	ctx := context.Background()
	if err := importContentInto(ctx, f.Store, blobs, src, "tim", true, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(f.Store.Content().Articles) != 0 || !strings.Contains(out.String(), "Dry run") {
		t.Fatalf("a dry run writes nothing:\n%s", out.String())
	}
	out.Reset()
	if err := importContentInto(ctx, f.Store, blobs, src, "tim", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Found 2 articles: 2 new, 0 updated, 0 unchanged.") || len(f.Store.Content().Articles) != 2 {
		t.Fatalf("import:\n%s", out.String())
	}
	out.Reset()
	if err := importContentInto(ctx, f.Store, blobs, src, "tim", false, io.Discard); err != nil || !strings.Contains(out.String(), "0 new, 0 updated, 2 unchanged") {
		t.Fatalf("again: %v\n%s", err, out.String())
	}

	// sync: a version written in aemarket reaches the folder
	mux := http.NewServeMux()
	api.NewHandler(f.Svc, func(r *http.Request) (service.Visitor, error) {
		return service.Visitor{Login: "tim", CanRead: true, CanWrite: true}, nil
	}).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	var id string
	for _, a := range f.Store.Content().Articles {
		if a.HasLang("ru") {
			id = a.ID
		}
	}
	if _, err := f.Svc.PutArticleText("claude:x", id, "en", "# One\n", ""); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(t.TempDir(), "s", "state.json")
	sy := contentbridge.Syncer{Client: &contentbridge.Client{Base: srv.URL, Token: "t"}}
	out.Reset()
	if err := syncLoop(ctx, sy, state, true, time.Second, io.Discard); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "projects", "a", "post", "article.md")); string(b) != "# One\n" || !strings.Contains(out.String(), "pulled") {
		t.Fatalf("sync: %q\n%s", b, out.String())
	}
	if _, err := os.Stat(state); err != nil {
		t.Fatal("the state is kept")
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := syncLoop(cctx, sy, state, false, time.Hour, io.Discard); err != nil {
		t.Fatalf("a stopped loop ends cleanly: %v", err)
	}
}

func TestContentCommandFlags(t *testing.T) {
	env := envOf(map[string]string{})
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"content", "nope"}, "unknown content command"},
		{[]string{"content", "import"}, "no data repository"},
		{[]string{"content", "sync"}, "no aemarket address"},
		{[]string{"content", "sync", "--url", "http://x"}, "no token"},
	} {
		err := run(tc.args, env, io.Discard)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v", tc.args, err)
		}
	}
	if err := run([]string{"content", "sync", "-h"}, env, io.Discard); err != nil {
		t.Fatal(err)
	}
}
