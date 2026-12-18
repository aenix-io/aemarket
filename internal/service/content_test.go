package service_test

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/content"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// pngBytes is the smallest PNG header http.DetectContentType knows.
var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)

func contentFixture(t *testing.T) *salestest.Fixture {
	t.Helper()
	f := salestest.New(t)
	bs, err := blobstore.New(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = bs
	if err := f.Store.Apply("tim", "seed", store.Change{
		Companies: []model.Company{{ID: "c1", Name: "Acme", Segment: "dream100"}},
		People:    []model.Person{{ID: "p1", Name: "Anna", CompanyID: "c1"}},
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func errCode(err error) string {
	if e, ok := service.AsError(err); ok {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestArticleTextSavesWithTheHashCheck(t *testing.T) {
	f := contentFixture(t)
	svc := f.Svc
	a, err := svc.CreateArticle("tim", service.ArticleInput{Title: "Облако на Pi", Project: "cozyroot", For: content.For{People: []string{"p1"}, Companies: []string{"c1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Slug != "oblako-na-pi" || a.Texts["ru"].Text != "# Облако на Pi\n" || a.Stage != content.StageDraft || len(a.For) != 2 || a.For[0].Name != "Anna" {
		t.Fatalf("created: %+v", a)
	}
	base := a.Texts["ru"].Hash
	r, err := svc.PutArticleText("tim", a.ID, "ru", "# Облако на Pi\n\nТекст молча.\n", base)
	if err != nil || !r.Changed || r.Hash == base {
		t.Fatalf("save: %+v %v", r, err)
	}
	if !strings.Contains(fmtFindings(r.Findings), "word") {
		t.Errorf("the findings come back with the save: %+v", r.Findings)
	}
	// a second editor that started from the old text is refused
	if _, err := svc.PutArticleText("claude:s1", a.ID, "ru", "другое", base); errCode(err) != "textChanged" {
		t.Fatalf("stale save: %v", err)
	}
	// the same text again is no change, whatever the base
	if r2, err := svc.PutArticleText("claude:s1", a.ID, "ru", "# Облако на Pi\n\nТекст молча.\n", base); err != nil || r2.Changed {
		t.Fatalf("same text: %+v %v", r2, err)
	}
	// a new language starts from an empty base
	if _, err := svc.PutArticleText("tim", a.ID, "en", "# Cloud\n", "x"); errCode(err) != "textChanged" {
		t.Fatalf("a new version with a base: %v", err)
	}
	if _, err := svc.PutArticleText("tim", a.ID, "en", "# Cloud\n", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PutArticleText("tim", a.ID, "../x", "x", ""); errCode(err) != "invalid" {
		t.Fatalf("bad lang: %v", err)
	}
	h, err := svc.ArticleHistory(a.ID, "ru", 0)
	if err != nil || len(h) != 2 {
		t.Fatalf("history: %+v %v", h, err)
	}
	old, err := svc.ArticleVersionText(a.ID, "ru", h[1].Commit)
	if err != nil || old != "# Облако на Pi\n" {
		t.Fatalf("old version: %q %v", old, err)
	}
	if _, err := svc.ArticleVersionText(a.ID, "ru", strings.Repeat("0", 40)); errCode(err) != "versionNotFound" {
		t.Fatalf("missing version: %v", err)
	}
	// removing a version needs its current hash; the last one stays
	v, _ := svc.ContentArticle(a.ID, false)
	if err := svc.DeleteArticleText("tim", a.ID, "en", "nope"); errCode(err) != "textChanged" {
		t.Fatalf("delete with a stale hash: %v", err)
	}
	if err := svc.DeleteArticleText("tim", a.ID, "en", v.Texts["en"].Hash); err != nil {
		t.Fatal(err)
	}
	v, _ = svc.ContentArticle(a.ID, false)
	if err := svc.DeleteArticleText("tim", a.ID, "ru", v.Texts["ru"].Hash); errCode(err) != "invalid" {
		t.Fatalf("the only version: %v", err)
	}
	if _, err := svc.CreateArticle("tim", service.ArticleInput{For: content.For{People: []string{"ghost"}}, Title: "x"}); errCode(err) != "personNotFound" {
		t.Fatalf("unknown person: %v", err)
	}
	if _, err := svc.CreateArticle("tim", service.ArticleInput{}); errCode(err) != "invalid" {
		t.Fatalf("empty article: %v", err)
	}
}

func fmtFindings(fs []content.Finding) string {
	var b strings.Builder
	for _, f := range fs {
		b.WriteString(f.Code + " ")
	}
	return b.String()
}

func TestCommentsTasksAndWhoHasTheArticle(t *testing.T) {
	f := contentFixture(t)
	svc := f.Svc
	a, _ := svc.CreateArticle("tim", service.ArticleInput{Lang: "ru", Text: "# T\n\nПервый абзац текста статьи.\n"})
	c1, err := svc.AddArticleComment("tim", a.ID, service.CommentInput{Lang: "ru", Quote: "Первый", Before: strings.Repeat("x", 100), Text: "убери"})
	if err != nil || len(c1.Before) != 80 || c1.Status != content.CommentOpen {
		t.Fatalf("comment: %+v %v", c1, err)
	}
	if _, err := svc.AddArticleComment("tim", a.ID, service.CommentInput{Lang: "en", Quote: "x", Text: "y"}); errCode(err) != "invalid" {
		t.Fatalf("a comment on a missing version: %v", err)
	}
	c2, _ := svc.AddArticleComment("tim", a.ID, service.CommentInput{Lang: "ru", Quote: "абзац", Text: "ещё"})
	if v, _ := svc.ContentArticle(a.ID, false); v.Stage != content.StageReview || v.OpenComments != 2 {
		t.Fatalf("comments put it under review: %+v", v.ArticleSummary)
	}
	task, err := svc.CreateContentTask("tim", a.ID, content.TaskInput{Kind: content.TaskComments})
	if err != nil || task.Status != content.TaskQueued || len(task.CommentIDs) != 2 || !strings.Contains(task.Body, "убери") {
		t.Fatalf("task: %+v %v", task, err)
	}
	if _, err := svc.CreateContentTask("tim", a.ID, content.TaskInput{Kind: content.TaskTranslate, To: "en"}); errCode(err) != "taskActive" {
		t.Fatalf("one task at a time: %v", err)
	}
	if _, err := svc.CreateContentTask("tim", a.ID, content.TaskInput{Kind: content.TaskVariants, Posts: []string{"Write the X post."}}); errCode(err) != "taskActive" {
		t.Fatalf("posts join only a queued variants task: %v", err)
	}
	if v, _ := svc.ContentArticle(a.ID, false); v.Comments[0].Status != content.CommentSent || v.Task == nil || v.Task.Status != content.TaskQueued {
		t.Fatalf("sent: %+v", v)
	}
	queued, _ := svc.ContentTasks(content.TaskQueued, "")
	if len(queued) != 1 || queued[0].Title != "T" || queued[0].Body != "" {
		t.Fatalf("queue: %+v", queued)
	}
	taken, err := svc.TakeContentTask("tim", task.ID, "session-1", "dashboard")
	if err != nil || taken.Status != content.TaskTaken || taken.Session != "session-1" || taken.Via != "dashboard" {
		t.Fatalf("take: %+v %v", taken, err)
	}
	if _, err := svc.TakeContentTask("tim", task.ID, "other", ""); errCode(err) != "taskTaken" {
		t.Fatalf("the first to take wins: %v", err)
	}
	v, _ := svc.ContentArticle(a.ID, false)
	if v.Stage != content.StageAgent || v.Task.Session != "session-1" || v.Task.TakenBy != "tim" {
		t.Fatalf("who has it: %+v", v.ArticleSummary)
	}
	// the owner keeps editing while Claude has the article
	if _, err := svc.PutArticleText("tim", a.ID, "ru", "# T\n\nИной абзац.\n", v.Hash["ru"]); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReleaseContentTask("tim", task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TakeContentTask("tim", task.ID, "s2", ""); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.ResolveArticleComments("claude:s2", a.ID, []string{c1.ID}, "убрал"); err != nil || n != 1 {
		t.Fatalf("resolve: %d %v", n, err)
	}
	if _, err := svc.ResolveArticleComments("claude:s2", a.ID, []string{"ghost"}, ""); errCode(err) != "commentNotFound" {
		t.Fatalf("resolve unknown: %v", err)
	}
	done, err := svc.DoneContentTask("tim", task.ID, "готово")
	if err != nil || done.Status != content.TaskDone || done.Note != "готово" {
		t.Fatalf("done: %+v %v", done, err)
	}
	if _, err := svc.DoneContentTask("tim", task.ID, ""); errCode(err) != "taskClosed" {
		t.Fatalf("done twice: %v", err)
	}
	v, _ = svc.ContentArticle(a.ID, false)
	if v.Stage == content.StageAgent || v.Task != nil || v.Comments[0].Reply != "убрал" || v.Comments[0].ResolvedBy != "claude:s2" || len(v.Tasks) != 1 {
		t.Fatalf("after done: %+v", v)
	}
	// a cancelled task gives its comments back
	t2, err := svc.CreateContentTask("tim", a.ID, content.TaskInput{Kind: content.TaskComments, CommentIDs: []string{c2.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelContentTask("tim", t2.ID, "not now"); err != nil {
		t.Fatal(err)
	}
	if v, _ = svc.ContentArticle(a.ID, false); v.Comments[1].Status != content.CommentOpen {
		t.Fatalf("reopened: %+v", v.Comments)
	}
	all, _ := svc.ContentTasks("all", a.ID)
	if len(all) != 2 {
		t.Fatalf("all tasks: %d", len(all))
	}
	if _, err := svc.ContentTasks("bogus", ""); errCode(err) != "invalid" {
		t.Fatalf("bad status: %v", err)
	}
	if _, err := svc.CreateContentTask("tim", a.ID, content.TaskInput{Kind: "publish"}); errCode(err) != "invalid" {
		t.Fatalf("unknown kind: %v", err)
	}
	if err := svc.DeleteArticleComment("tim", a.ID, c2.ID); err != nil {
		t.Fatal(err)
	}
	// deleting the article cancels its open task
	t3, _ := svc.CreateContentTask("tim", a.ID, content.TaskInput{Kind: content.TaskDraft})
	if err := svc.DeleteArticle("tim", a.ID); err != nil {
		t.Fatal(err)
	}
	if tv, _ := svc.ContentTask(t3.ID); tv.Status != content.TaskCancelled {
		t.Fatalf("task of a deleted article: %+v", tv)
	}
}

func TestArticleImagesPublicationsAndTheList(t *testing.T) {
	f := contentFixture(t)
	svc := f.Svc
	a, _ := svc.CreateArticle("tim", service.ArticleInput{Title: "Pics", Project: "x"})
	name, im, err := svc.AddArticleImage("tim", a.ID, "", "a diagram", bytes.NewReader(pngBytes))
	if err != nil || name != "img/01.png" || im.Type != "image/png" || im.Alt != "a diagram" {
		t.Fatalf("image: %s %+v %v", name, im, err)
	}
	if n2, _, _ := svc.AddArticleImage("tim", a.ID, "", "", bytes.NewReader(append(pngBytes, 1))); n2 != "img/02.png" {
		t.Fatalf("next name: %s", n2)
	}
	if n3, _, err := svc.AddArticleImage("tim", a.ID, "img-en/01.png", "", bytes.NewReader(pngBytes)); err != nil || n3 != "img-en/01.png" {
		t.Fatalf("named: %s %v", n3, err)
	}
	if _, _, err := svc.AddArticleImage("tim", a.ID, "../../../x.png", "", bytes.NewReader(pngBytes)); errCode(err) != "invalid" {
		t.Fatalf("escaping name: %v", err)
	}
	if _, _, err := svc.AddArticleImage("tim", a.ID, "", "", strings.NewReader("hello, not a picture")); errCode(err) != "notAnImage" {
		t.Fatalf("not an image: %v", err)
	}
	if _, err := svc.SetArticleImageAlt("tim", a.ID, "img/02.png", "second"); err != nil {
		t.Fatal(err)
	}
	got, file, err := svc.OpenArticleImage(a.ID, "img/01.png")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(file)
	_ = file.Close()
	if !bytes.Equal(raw, pngBytes) || got.Alt != "a diagram" {
		t.Fatal("image bytes")
	}
	if _, _, err := svc.OpenArticleImage(a.ID, "img/09.png"); errCode(err) != "pictureNotFound" {
		t.Fatalf("missing picture: %v", err)
	}
	v, err := svc.SetArticlePublication("tim", a.ID, service.PublicationInput{Destination: "habr", URL: "https://habr.com/1"})
	if err != nil || v.Stage != content.StagePublished || len(v.Publications) != 1 {
		t.Fatalf("publication: %+v %v", v.ArticleSummary, err)
	}
	if _, err := svc.SetArticlePublication("tim", a.ID, service.PublicationInput{Destination: "habr", URL: "ftp://x"}); errCode(err) != "invalid" {
		t.Fatalf("bad url: %v", err)
	}
	if v, _ = svc.SetArticlePublication("tim", a.ID, service.PublicationInput{Destination: "habr"}); len(v.Publications) != 0 || v.Stage == content.StagePublished {
		t.Fatalf("removed: %+v", v.ArticleSummary)
	}
	if v, err = svc.UpdateArticle("tim", a.ID, service.ArticlePatch{Stage: salestest.Str("ready"), For: &content.For{Companies: []string{"c1"}}, Local: map[string]string{"ru": "/p/a.ru.md"}}); err != nil || v.Stage != content.StageReady || v.Local["ru"] != "/p/a.ru.md" {
		t.Fatalf("update: %+v %v", v.ArticleSummary, err)
	}
	if _, err := svc.UpdateArticle("tim", a.ID, service.ArticlePatch{Stage: salestest.Str("agent")}); errCode(err) != "invalid" {
		t.Fatalf("agent by hand: %v", err)
	}
	b, _ := svc.CreateArticle("tim", service.ArticleInput{Title: "Other", Project: "y"})
	for _, c := range []struct {
		f    service.ArticleFilter
		want int
	}{{service.ArticleFilter{}, 2}, {service.ArticleFilter{Project: "x"}, 1}, {service.ArticleFilter{For: "c1"}, 1}, {service.ArticleFilter{Stage: "ready"}, 1}, {service.ArticleFilter{Q: "oth"}, 1}} {
		list, err := svc.ContentArticles(c.f)
		if err != nil || len(list) != c.want {
			t.Errorf("%+v: %d %v", c.f, len(list), err)
		}
	}
	if _, err := svc.ContentArticles(service.ArticleFilter{Stage: "nope"}); errCode(err) != "invalid" {
		t.Fatalf("bad stage: %v", err)
	}
	_ = b
}

func TestImportIsIdempotentAndKeepsWhatWasEdited(t *testing.T) {
	f := contentFixture(t)
	svc := f.Svc
	x := content.Article{ID: "d0c5a1", Title: "Imported", Project: "dream100", Local: map[string]string{"ru": "/p/article.ru.md"},
		Comments:     []content.Comment{{ID: "k1", Lang: "ru", Quote: "q", Text: "t", Status: content.CommentOpen}},
		Publications: []content.Publication{{Destination: "habr", URL: "https://habr.com/1"}}}
	x.SetText("ru", "# Imported\n")
	rep, err := svc.ImportArticles("tim", []content.Article{x}, true)
	if err != nil || len(rep.Created) != 1 {
		t.Fatalf("dry run: %+v %v", rep, err)
	}
	if list, _ := svc.ContentArticles(service.ArticleFilter{}); len(list) != 0 {
		t.Fatal("a dry run writes nothing")
	}
	if rep, err = svc.ImportArticles("tim", []content.Article{x}, false); err != nil || len(rep.Created) != 1 {
		t.Fatalf("import: %+v %v", rep, err)
	}
	if rep, _ = svc.ImportArticles("tim", []content.Article{x}, false); len(rep.Same) != 1 {
		t.Fatalf("again: %+v", rep)
	}
	v, _ := svc.ContentArticle("d0c5a1", true)
	if _, err := svc.PutArticleText("tim", v.ID, "ru", "# Edited in aemarket\n", v.Texts["ru"].Hash); err != nil {
		t.Fatal(err)
	}
	y := x.Clone()
	y.SetText("ru", "# Changed on disk\n")
	y.SetText("en", "# English\n")
	y.Comments = append(y.Comments, content.Comment{ID: "k2", Lang: "ru", Quote: "q2", Text: "t2", Status: content.CommentOpen})
	if rep, _ = svc.ImportArticles("tim", []content.Article{y}, false); len(rep.Updated) != 1 {
		t.Fatalf("update: %+v", rep)
	}
	v, _ = svc.ContentArticle("d0c5a1", true)
	if v.Texts["ru"].Text != "# Edited in aemarket\n" || v.Texts["en"].Text != "# English\n" || len(v.Comments) != 2 {
		t.Fatalf("merged: %+v", v)
	}
	if _, err := svc.ImportArticles("tim", []content.Article{{ID: "../x"}}, false); errCode(err) != "invalid" {
		t.Fatalf("bad id: %v", err)
	}
}

func TestImportFillsAnArticleWhoseFileMoved(t *testing.T) {
	f := contentFixture(t)
	svc := f.Svc
	// The first import found no file: only the path is kept.
	stale := content.Article{ID: "d0c5a2", Title: "Moved", Local: map[string]string{"en": "/p/old/article.md", "ru": "/p/old/article.ru.md"}}
	if _, err := svc.ImportArticles("tim", []content.Article{stale}, false); err != nil {
		t.Fatal(err)
	}
	// Run again after the folder moved: the text is read from the new place.
	moved := content.Article{ID: "d0c5a2", Local: map[string]string{"en": "/p/group/old/article.md", "ru": "/p/old/article.ru.md"}}
	moved.SetText("en", "# Moved\n\nBody.\n")
	if rep, err := svc.ImportArticles("tim", []content.Article{moved}, false); err != nil || len(rep.Updated) != 1 {
		t.Fatalf("update: %+v %v", rep, err)
	}
	v, _ := svc.ContentArticle("d0c5a2", true)
	if v.Texts["en"].Text != "# Moved\n\nBody.\n" {
		t.Fatalf("text: %+v", v.Texts)
	}
	if v.Local["en"] != "/p/group/old/article.md" || v.Local["ru"] != "/p/old/article.ru.md" {
		t.Fatalf("local: %+v", v.Local)
	}
	// A version aemarket has keeps its path even when the import names another.
	other := moved.Clone()
	other.Local = map[string]string{"en": "/elsewhere/article.md"}
	if _, err := svc.ImportArticles("tim", []content.Article{other}, false); err != nil {
		t.Fatal(err)
	}
	if v, _ = svc.ContentArticle("d0c5a2", true); v.Local["en"] != "/p/group/old/article.md" {
		t.Fatalf("kept: %+v", v.Local)
	}
}
