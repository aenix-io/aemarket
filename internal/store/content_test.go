package store_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/content"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestArticlesAndTasksRoundTrip(t *testing.T) {
	f := salestest.New(t)
	a := content.Article{ID: "a1", Title: "T", Project: "dream100", Stage: content.StageDraft,
		Images:   map[string]content.Image{"img/01.png": {SHA256: "ab", Size: 3, Alt: "pic"}},
		Local:    map[string]string{"ru": "/p/article.ru.md"},
		For:      content.For{People: []string{"p1"}},
		Comments: []content.Comment{{ID: "c1", Lang: "ru", Quote: "q", Text: "t", Status: content.CommentOpen}},
		Extra:    map[string]any{"future": "kept"}}
	task := content.Task{ID: "t1", ArticleID: "a1", Kind: content.TaskComments, Lines: []string{"x"}, Status: content.TaskQueued, CreatedAt: "2026-12-01T10:00:00Z"}
	// an older content piece shares the content/ directory
	piece := model.Content{ID: "old", Title: "Piece", Kind: "article"}
	err := f.Store.Apply("tim", "article", store.Change{Content: []model.Content{piece}, ContentSection: store.ContentChange{
		Articles: []content.Article{a},
		Texts:    []store.TextWrite{{ArticleID: "a1", Lang: "ru", Text: "# Привет\n"}, {ArticleID: "a1", Lang: "en", Text: "# Hi\n"}},
		Tasks:    []content.Task{task},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"content/articles/a1/article.yaml", "content/articles/a1/ru.md", "content/articles/a1/en.md", "content/tasks/t1.yaml", "content/old.yaml"} {
		if _, err := f.Store.File(p); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	other := salestest.OpenAt(t, f.Remote)
	for name, st := range map[string]*store.Store{"cache": f.Store, "another clone": other} {
		c := st.Content()
		if len(c.Articles) != 1 || len(c.Tasks) != 1 {
			t.Fatalf("%s: %+v", name, c)
		}
		got := c.Articles[0]
		if got.Texts["ru"] != "# Привет\n" || !reflect.DeepEqual(got.Langs, []string{"ru", "en"}) || got.Hash["en"] != content.Hash("# Hi\n") ||
			got.Images["img/01.png"].Alt != "pic" || got.For.People[0] != "p1" || got.Extra["future"] != "kept" || got.Comments[0].Quote != "q" {
			t.Fatalf("%s: article %+v", name, got)
		}
		if c.Tasks[0].ID != "t1" || c.Tasks[0].Lines[0] != "x" {
			t.Fatalf("%s: task %+v", name, c.Tasks[0])
		}
		if d := st.Data(); len(d.Content) != 1 || d.Content[0].ID != "old" {
			t.Fatalf("%s: the older content pieces: %+v", name, d.Content)
		}
	}
	// the cache is a copy
	c := f.Store.Content()
	c.Articles[0].Texts["ru"] = "changed"
	if f.Store.Content().Articles[0].Texts["ru"] == "changed" {
		t.Fatal("Content() shares the cache")
	}
}

func TestATextKeepsItsHistory(t *testing.T) {
	f := salestest.New(t)
	put := func(actor, text string) {
		t.Helper()
		if err := f.Store.Apply(actor, "text", store.Change{ContentSection: store.ContentChange{Texts: []store.TextWrite{{ArticleID: "a1", Lang: "ru", Text: text}}}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Store.Apply("tim", "article", store.Change{ContentSection: store.ContentChange{Articles: []content.Article{{ID: "a1"}}}}); err != nil {
		t.Fatal(err)
	}
	put("tim", "one\n")
	// a commit that does not touch the text is not in its history
	if err := f.Store.Apply("tim", "other", store.Change{ContentSection: store.ContentChange{Articles: []content.Article{{ID: "a1", Title: "x"}}}}); err != nil {
		t.Fatal(err)
	}
	put("claude:s1", "two\n")
	put("tim", "three\n")
	h, err := f.Store.TextHistory("a1", "ru", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 3 || h[0].Hash != content.Hash("three\n") || h[1].Actor != "claude:s1" || h[2].Hash != content.Hash("one\n") {
		t.Fatalf("history: %+v", h)
	}
	old, err := f.Store.TextAt("a1", "ru", h[1].Commit)
	if err != nil || old != "two\n" {
		t.Fatalf("TextAt: %q %v", old, err)
	}
	if h2, _ := f.Store.TextHistory("a1", "ru", 2); len(h2) != 2 {
		t.Fatalf("limit: %d", len(h2))
	}
	// a removed version shows as removed
	if err := f.Store.Apply("tim", "drop", store.Change{ContentSection: store.ContentChange{Texts: []store.TextWrite{{ArticleID: "a1", Lang: "ru", Delete: true}}}}); err != nil {
		t.Fatal(err)
	}
	if a := f.Store.Content().Articles[0]; a.HasLang("ru") {
		t.Fatal("the version was not dropped from the cache")
	}
	h3, _ := f.Store.TextHistory("a1", "ru", 10)
	if len(h3) != 4 || !h3[0].Deleted {
		t.Fatalf("history after delete: %+v", h3)
	}
	if _, err := f.Store.TextHistory("../x", "ru", 1); err == nil {
		t.Fatal("a bad id is refused")
	}
	// deleting the article removes its files
	if err := f.Store.Apply("tim", "del", store.Change{ContentSection: store.ContentChange{DeleteArticles: []string{"a1"}}}); err != nil {
		t.Fatal(err)
	}
	if len(f.Store.Content().Articles) != 0 {
		t.Fatal("the article stays in the cache")
	}
	if _, err := f.Store.File("content/articles/a1/article.yaml"); err == nil {
		t.Fatal("the record stays on file")
	}
}

// A comment's "before" is the text just ahead of the quote: it can start
// with spaces and span lines, which yaml.v3 writes as a block scalar it
// cannot read back. The record must still reload in another clone.
func TestAwkwardCommentTextReadsBack(t *testing.T) {
	f := salestest.New(t)
	awkward := []string{"   indented\nsecond line\n\n", "\n leading newline\n", "trailing space \nline ", "tab\tinside\r\nwindows\n", "x\n   y\n"}
	var cs []content.Comment
	for i, s := range awkward {
		cs = append(cs, content.Comment{ID: string(rune('a' + i)), Lang: "ru", Quote: s, Before: s, Text: s, Reply: s, Status: content.CommentDone})
	}
	a := content.Article{ID: "a2", Title: "T", Comments: cs}
	task := content.Task{ID: "t2", ArticleID: "a2", Kind: content.TaskComments, Lines: awkward, Status: content.TaskQueued}
	if err := f.Store.Apply("tim", "awkward", store.Change{ContentSection: store.ContentChange{Articles: []content.Article{a}, Tasks: []content.Task{task}}}); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := salestest.OpenAt(t, f.Remote).Content()
	if len(c.Articles) != 1 || len(c.Tasks) != 1 {
		t.Fatalf("a record did not reload: %d articles, %d tasks", len(c.Articles), len(c.Tasks))
	}
	for i, s := range awkward {
		if got := c.Articles[0].Comments[i]; got.Before != s || got.Quote != s || got.Reply != s {
			t.Errorf("comment %d: %q", i, got.Before)
		}
		if c.Tasks[0].Lines[i] != s {
			t.Errorf("task line %d: %q", i, c.Tasks[0].Lines[i])
		}
	}
}
