package contentbridge_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/contentbridge"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/content"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
)

var png = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 40)...)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// tree is a made-up home: projects with roadmaps, a deleted, a closed and
// a hidden project, a folder without a memory record, recent and old
// article files no roadmap names, and the dashboard's registry and state.
func tree(t *testing.T) contentbridge.Sources {
	t.Helper()
	home := t.TempDir()
	mem := filepath.Join(home, "memory")
	pr := filepath.Join(home, "projects")
	write(t, filepath.Join(mem, "MEMORY.md"), "- [Alpha](project_alpha.md) — alpha\n- [Gone](project_gone.md) — удалено по личным причинам; не поднимать\n"+
		"- [Old](project_old.md) — ЗАКРЫТО\n")
	write(t, filepath.Join(mem, "project_alpha.md"), "---\nname: project_alpha\nhome: ~/projects/alpha\n---\nbody\n")
	write(t, filepath.Join(mem, "project_gone.md"), "---\nname: project_gone\nhome: ~/projects/gone\n---\n")
	write(t, filepath.Join(mem, "project_old.md"), "---\nname: project_old\nhome: ~/projects/old\n---\n")
	write(t, filepath.Join(mem, "project_shy.md"), "---\nname: project_shy\nhome: ~/projects/shy\n---\n")
	write(t, filepath.Join(mem, "project_beta.md"), "---\nname: project_beta\nmetadata:\n  status: active\n  home: \"~/projects/clients/beta\"\n---\n")
	write(t, filepath.Join(pr, "alpha", "BACKLOG.md"), "# Роадмап: Alpha\n\n## Дальше\n\n- [ ] Статья про edge — черновик в работе\n"+
		"- [ ] После релиза — статья о нём\n- [ ] Починить сборку\n\n## Статьи\n\n"+
		"- [ ] «Первая статья» — черновик — ~/projects/alpha/one/article.ru.md\n"+
		"- [ ] «Идея без текста» — идея, текста пока нет\n"+
		"- [ ] «Зарегистрирована» — идея\n"+
		"- [x] 2026-12-01 — «Вышла» — two/article.{en,ru}.md\n\n## Позже\n\n- [ ] «Статья в позже» — later/article.ru.md\n")
	write(t, filepath.Join(pr, "alpha", "one", "article.ru.md"), "# Первая статья\n\nТекст статьи.\n\n![Схема](img/01.png)\n![](img/missing.png)\n![Общая](../shared/x.png)\n")
	write(t, filepath.Join(pr, "alpha", "one", "img", "01.png"), string(png))
	write(t, filepath.Join(pr, "alpha", "shared", "x.png"), string(png))
	write(t, filepath.Join(pr, "alpha", "one", "opennet.md"), "Новость\nИсточник: x\n\nТекст.\n")
	write(t, filepath.Join(pr, "alpha", "two", "article.ru.md"), "# Вышла\n\nТекст.\n")
	write(t, filepath.Join(pr, "alpha", "two", "article.en.md"), "# Out\n\nText.\n")
	write(t, filepath.Join(pr, "alpha", "fresh", "article-notes.md"), "# Свежие заметки\n")
	write(t, filepath.Join(pr, "alpha", "stale", "article.ru.md"), "# Давняя\n")
	old := time.Now().Add(-30 * 24 * time.Hour)
	_ = os.Chtimes(filepath.Join(pr, "alpha", "stale", "article.ru.md"), old, old)
	for _, n := range []string{"one/article.ru.md", "two/article.ru.md", "two/article.en.md", "one/opennet.md"} {
		_ = os.Chtimes(filepath.Join(pr, "alpha", filepath.FromSlash(n)), old, old)
	}
	for _, name := range []string{"gone", "old", "shy"} {
		write(t, filepath.Join(pr, name, "BACKLOG.md"), "## Статьи\n\n- [ ] «Secret "+name+"» — ~/projects/"+name+"/a/article.ru.md\n")
		write(t, filepath.Join(pr, name, "a", "article.ru.md"), "# Secret\n")
	}
	write(t, filepath.Join(pr, "clients", "beta", "BACKLOG.md"), "## Статьи\n\n- [ ] «Beta» — готова — post/article.md\n")
	write(t, filepath.Join(pr, "clients", "beta", "post", "article.md"), "# Beta post\n\nEnglish text only.\n")
	write(t, filepath.Join(pr, "loose", "BACKLOG.md"), "## Статьи\n\n- [ ] «Loose» — идея\n")
	one := filepath.Join(pr, "alpha", "one", "article.ru.md")
	regKey := "project_alpha:" + content.BacklogItemID("«Зарегистрирована» — идея")
	reg := map[string]any{
		content.DashboardID(one): map[string]any{"id": content.DashboardID(one), "project": "project_alpha", "ru": one, "en": filepath.Join(pr, "alpha", "one", "article.md"),
			"title": "", "published": map[string]string{"habr": "https://habr.com/ru/1", "aenix": ""}, "added": 1796393452.5, "edited": 1796393460.0,
			"comments": []map[string]any{{"id": "ab12", "lang": "ru", "quote": "Текст", "before": "", "text": "поправь", "status": "sent", "at": 1796393455.0}}},
		content.DashboardID(regKey): map[string]any{"id": content.DashboardID(regKey), "project": "project_alpha", "item": regKey, "title": "Зарегистрирована", "stage": "draft"},
		"hiddenid00000000":          map[string]any{"id": "hiddenid00000000", "project": "project_alpha", "ru": "/nowhere.md", "hidden": true},
	}
	raw, _ := json.Marshal(reg)
	write(t, filepath.Join(home, "docs.json"), string(raw))
	write(t, filepath.Join(home, "state.json"), `{"hidden": {"project_shy": 1796000000.0}, "article_status": {}}`)
	return contentbridge.Sources{Home: home, ProjectsDir: pr, MemoryDir: mem, Registry: filepath.Join(home, "docs.json"), State: filepath.Join(home, "state.json")}
}

func TestDiscoverFindsArticlesAsTheDashboardDoes(t *testing.T) {
	src := tree(t)
	ps, err := src.Projects()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range ps {
		names = append(names, p.ID+"="+p.Name)
	}
	if !slices.Equal(names, []string{"project_alpha=alpha", "project_beta=clients/beta"}) {
		t.Fatalf("projects: %v", names)
	}
	found, warns, err := src.Discover()
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]content.Article{}
	var titles []string
	for _, f := range found {
		by[f.Article.ShownTitle()] = f.Article
		titles = append(titles, f.Article.ShownTitle())
	}
	slices.Sort(titles)
	if want := []string{"Beta post", "Зарегистрирована", "Идея без текста", "Первая статья", "Свежие заметки", "Статья про edge"}; !slices.Equal(titles, want) {
		t.Fatalf("found %q, want %q", titles, want)
	}
	one := by["Первая статья"]
	onePath := filepath.Join(src.ProjectsDir, "alpha", "one", "article.ru.md")
	if one.ID != content.DashboardID(onePath) || one.Project != "alpha" || one.Local["ru"] != onePath || !strings.HasSuffix(one.Local["en"], "one/article.md") ||
		one.Texts[content.LangOpenNet] == "" || one.Local[content.LangOpenNet] == "" {
		t.Errorf("first: %+v", one)
	}
	if one.Images["img/01.png"].Alt != "Схема" || one.Images["../shared/x.png"].Alt != "Общая" || len(one.Images) != 2 {
		t.Errorf("pictures: %+v", one.Images)
	}
	if len(one.Publications) != 1 || one.Publications[0].Destination != "habr" || one.Comments[0].Status != content.CommentOpen || one.Comments[0].At == "" {
		t.Errorf("registry: %+v %+v", one.Publications, one.Comments)
	}
	if !strings.Contains(warnText(warns), "img/missing.png") {
		t.Errorf("a missing picture is reported: %v", warns)
	}
	idea := by["Идея без текста"]
	if idea.Stage != content.StageIdea || len(idea.Langs) != 0 || idea.Title != "Идея без текста" ||
		idea.ID != content.DashboardID("project_alpha:"+content.BacklogItemID("«Идея без текста» — идея, текста пока нет")) {
		t.Errorf("idea: %+v", idea)
	}
	if r := by["Зарегистрирована"]; r.Stage != content.StageDraft {
		t.Errorf("the registry's entry wins over its roadmap line: %+v", r)
	}
	if e := by["Статья про edge"]; e.Stage != content.StageIdea || e.Note != "Статья про edge — черновик в работе" {
		t.Errorf("a step of Дальше that names an article: %+v", e)
	}
	if beta := by["Beta post"]; beta.Stage != content.StageReady || beta.Project != "clients/beta" || !beta.HasLang("en") || beta.HasLang("ru") {
		t.Errorf("beta: %+v", beta)
	}
	if fresh := by["Свежие заметки"]; fresh.Stage != content.StageIdea || !strings.HasPrefix(fresh.Note, "Найдена в папке проекта: ~/projects/alpha/fresh") {
		t.Errorf("a recent file no roadmap names: %+v", fresh)
	}
	bs, _ := blobstore.New(filepath.Join(t.TempDir(), "files"))
	if w := contentbridge.StorePictures(found, bs); len(w) != 0 {
		t.Fatal(w)
	}
	for _, f := range found {
		if im, ok := f.Article.Images["img/01.png"]; ok && (im.SHA256 == "" || im.Type != "image/png" || im.Alt != "Схема" || !bs.Has(im.SHA256)) {
			t.Fatalf("stored picture: %+v", im)
		}
	}
}

func warnText(ws []contentbridge.Warning) string {
	var b strings.Builder
	for _, w := range ws {
		b.WriteString(w.Where + ": " + w.What + "\n")
	}
	return b.String()
}

func TestSyncMirrorsBothWays(t *testing.T) {
	f := salestest.New(t)
	bs, _ := blobstore.New(filepath.Join(t.TempDir(), "files"))
	f.Svc.Files = bs
	mux := http.NewServeMux()
	api.NewHandler(f.Svc, func(r *http.Request) (service.Visitor, error) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			return service.Visitor{}, http.ErrNoCookie
		}
		return service.Visitor{Login: "tim", CanRead: true, CanWrite: true}, nil
	}).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	ru, en := filepath.Join(dir, "a", "article.ru.md"), filepath.Join(dir, "a", "article.md")
	write(t, ru, "# Статья\n\nТекст.\n\n![Схема](img/01.png)\n")
	write(t, filepath.Join(dir, "a", "img", "01.png"), string(png))
	a := content.Article{ID: "art1", Local: map[string]string{"ru": ru, "en": en}}
	a.SetText("ru", "# Статья\n\nТекст.\n\n![Схема](img/01.png)\n")
	if _, err := f.Svc.ImportArticles("tim", []content.Article{a}, false); err != nil {
		t.Fatal(err)
	}
	cl := &contentbridge.Client{Base: srv.URL, Token: "tok"}
	sy := contentbridge.Syncer{Client: cl, Now: func() time.Time { return time.Date(2026, 12, 17, 21, 5, 0, 0, time.UTC) }}
	st := contentbridge.SyncState{Versions: map[string]contentbridge.Seen{}}
	ctx := context.Background()
	run := func() []contentbridge.Action {
		t.Helper()
		acts, err := sy.Run(ctx, &st)
		if err != nil {
			t.Fatal(err)
		}
		return acts
	}
	whats := func(acts []contentbridge.Action) string {
		var out []string
		for _, a := range acts {
			out = append(out, a.Lang+":"+a.What)
		}
		return strings.Join(out, ",")
	}
	if acts := run(); len(acts) != 0 {
		t.Fatalf("an imported article is in step: %v", acts)
	}
	// the picture the file names goes to aemarket with the next push
	write(t, ru, "# Статья\n\nТекст из файла.\n\n![Схема](img/01.png)\n")
	if got := whats(run()); got != ":picture pushed,ru:pushed" {
		t.Fatalf("push: %s", got)
	}
	v, _ := f.Svc.ContentArticle("art1", true)
	if v.Texts["ru"].Text != "# Статья\n\nТекст из файла.\n\n![Схема](img/01.png)\n" || v.Images["img/01.png"].SHA256 == "" {
		t.Fatalf("pushed: %+v", v)
	}
	// a translation written in aemarket lands next to the Russian file, with its picture
	if _, _, err := f.Svc.AddArticleImage("tim", "art1", "img-en/01.png", "Diagram", strings.NewReader(string(append(png, 7)))); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.PutArticleText("claude:s1", "art1", "en", "# Article\n\n![Diagram](img-en/01.png)\n", ""); err != nil {
		t.Fatal(err)
	}
	if got := whats(run()); got != "en:pulled,:picture pulled" {
		t.Fatalf("pull: %s", got)
	}
	if b, _ := os.ReadFile(en); string(b) != "# Article\n\n![Diagram](img-en/01.png)\n" {
		t.Fatalf("en file: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "a", "img-en", "01.png")); err != nil {
		t.Fatal("the picture was not pulled")
	}
	if acts := run(); len(acts) != 0 {
		t.Fatalf("a second round changes nothing: %v", acts)
	}
	// both changed: the file's version is kept aside, aemarket's wins, a comment names it
	v, _ = f.Svc.ContentArticle("art1", true)
	if _, err := f.Svc.PutArticleText("tim", "art1", "ru", "# Статья\n\nПравка в aemarket.\n", v.Texts["ru"].Hash); err != nil {
		t.Fatal(err)
	}
	write(t, ru, "# Статья\n\nПравка в файле.\n")
	acts := run()
	if whats(acts) != "ru:conflict" {
		t.Fatalf("conflict: %v", acts)
	}
	kept := filepath.Join(dir, "a", "article.ru.local-20261217-210500.md")
	if b, _ := os.ReadFile(kept); string(b) != "# Статья\n\nПравка в файле.\n" {
		t.Fatalf("kept copy: %q", b)
	}
	if b, _ := os.ReadFile(ru); string(b) != "# Статья\n\nПравка в aemarket.\n" {
		t.Fatalf("file after conflict: %q", b)
	}
	v, _ = f.Svc.ContentArticle("art1", false)
	if len(v.Comments) != 1 || !strings.Contains(v.Comments[0].Text, kept) {
		t.Fatalf("conflict comment: %+v", v.Comments)
	}
	if acts := run(); len(acts) != 0 {
		t.Fatalf("after the conflict: %v", acts)
	}
	// a removed file does not remove the text in aemarket
	_ = os.Remove(en)
	if acts := run(); len(acts) != 0 {
		t.Fatalf("removed file: %v", acts)
	}
	if v, _ = f.Svc.ContentArticle("art1", false); !slices.Contains(v.Langs, "en") {
		t.Fatal("aemarket lost the en text")
	}
	// the state survives a restart
	p := filepath.Join(t.TempDir(), "state.json")
	if err := st.Save(p); err != nil {
		t.Fatal(err)
	}
	back, err := contentbridge.LoadState(p)
	if err != nil || len(back.Versions) != len(st.Versions) {
		t.Fatalf("state: %+v %v", back, err)
	}
	// a bad token is refused
	bad := contentbridge.Syncer{Client: &contentbridge.Client{Base: srv.URL, Token: "nope"}}
	if _, err := bad.Run(ctx, &st); err == nil {
		t.Fatal("a bad token syncs")
	}
}

func TestRelocateFindsAProjectThatMovedIntoAGroupFolder(t *testing.T) {
	pr := filepath.Join(t.TempDir(), "projects")
	moved := filepath.Join(pr, "marketing", "content", "long", "a.en.md")
	write(t, moved, "# A\n")
	write(t, filepath.Join(pr, "x", "dup", "b.md"), "# B\n")
	write(t, filepath.Join(pr, "y", "dup", "b.md"), "# B\n")
	write(t, filepath.Join(pr, "here.md"), "# Here\n")
	for _, c := range []struct{ name, in, want string }{
		{"a file in place stays", filepath.Join(pr, "here.md"), filepath.Join(pr, "here.md")},
		{"one folder deeper", filepath.Join(pr, "content", "long", "a.en.md"), moved},
		{"two matches are ambiguous", filepath.Join(pr, "dup", "b.md"), ""},
		{"no match", filepath.Join(pr, "content", "long", "none.md"), ""},
		{"outside the projects", "/elsewhere/content/long/a.en.md", ""},
		{"empty", "", ""},
	} {
		if got := contentbridge.Relocate(pr, c.in); got != c.want {
			t.Errorf("%s: Relocate(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
	if got := contentbridge.Relocate("", filepath.Join(pr, "content", "long", "a.en.md")); got != "" {
		t.Errorf("no projects folder looks nowhere: %q", got)
	}
}

func TestDiscoverAndSyncReadAMovedFile(t *testing.T) {
	src := tree(t)
	// The registry names a file under a project folder that later moved
	// into a group folder.
	old := filepath.Join(src.ProjectsDir, "alpha", "one", "article.ru.md")
	group := filepath.Join(src.ProjectsDir, "group")
	if err := os.MkdirAll(group, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(src.ProjectsDir, "alpha"), filepath.Join(group, "alpha")); err != nil {
		t.Fatal(err)
	}
	found, _, err := src.Discover()
	if err != nil {
		t.Fatal(err)
	}
	var got *content.Article
	for i := range found {
		if found[i].Article.ID == content.DashboardID(old) {
			got = &found[i].Article
		}
	}
	if got == nil {
		t.Fatal("the registry's article is not found")
	}
	if !strings.Contains(got.Texts["ru"], "Текст статьи.") || got.Local["ru"] != filepath.Join(group, "alpha", "one", "article.ru.md") {
		t.Fatalf("the moved file is read: %q %+v", got.Texts["ru"], got.Local)
	}

	// The sync finds a moved mirror file, moves the path and pushes the text.
	f := salestest.New(t)
	mux := http.NewServeMux()
	api.NewHandler(f.Svc, func(*http.Request) (service.Visitor, error) {
		return service.Visitor{Login: "tim", CanRead: true, CanWrite: true}, nil
	}).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	pr := filepath.Join(t.TempDir(), "projects")
	stale := filepath.Join(pr, "content", "long", "a.en.md")
	moved := filepath.Join(pr, "marketing", "content", "long", "a.en.md")
	write(t, moved, "# Moved\n\nText from the file.\n")
	if _, err := f.Svc.ImportArticles("tim", []content.Article{{ID: "art2", Title: "Moved", Local: map[string]string{"en": stale}}}, false); err != nil {
		t.Fatal(err)
	}
	sy := contentbridge.Syncer{Client: &contentbridge.Client{Base: srv.URL}, ProjectsDir: pr}
	st := contentbridge.SyncState{Versions: map[string]contentbridge.Seen{}}
	acts, err := sy.Run(context.Background(), &st)
	if err != nil {
		t.Fatal(err)
	}
	if len(acts) != 1 || acts[0].What != "pushed" || acts[0].File != moved {
		t.Fatalf("actions: %+v", acts)
	}
	v, _ := f.Svc.ContentArticle("art2", true)
	if v.Texts["en"].Text != "# Moved\n\nText from the file.\n" || v.Local["en"] != moved {
		t.Fatalf("article: %+v %+v", v.Texts, v.Local)
	}
}
