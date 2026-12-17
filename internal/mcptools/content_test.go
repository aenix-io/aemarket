package mcptools_test

import (
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/content"
)

func TestMCPContent(t *testing.T) {
	f := salestest.New(t)
	a, err := f.Svc.CreateArticle("tim", service.ArticleInput{Lang: "ru", Text: "# Статья\n\nТекст статьи для проверки.\n", Project: "dream100"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.AddArticleComment("tim", a.ID, service.CommentInput{Lang: "ru", Quote: "Текст", Text: "поправь"}); err != nil {
		t.Fatal(err)
	}
	task, err := f.Svc.CreateContentTask("tim", a.ID, content.TaskInput{Kind: content.TaskComments})
	if err != nil {
		t.Fatal(err)
	}
	cs := connectMCP(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})

	list, isErr := callTool(t, cs, "content_articles", map[string]any{"project": "dream100"})
	if isErr || len(list["articles"].([]any)) != 1 {
		t.Fatalf("articles: %v", list)
	}
	q, _ := callTool(t, cs, "content_tasks", map[string]any{})
	if len(q["tasks"].([]any)) != 1 {
		t.Fatalf("tasks: %v", q)
	}
	took, isErr := callTool(t, cs, "content_take", map[string]any{"task_id": task.ID, "session": "abc"})
	if isErr || took["status"] != "taken" || took["session"] != "abc" || took["body"] == "" {
		t.Fatalf("take: %v", took)
	}
	if _, isErr := callTool(t, cs, "content_take", map[string]any{"task_id": task.ID}); !isErr {
		t.Fatal("a taken task is refused")
	}
	got, isErr := callTool(t, cs, "content_get", map[string]any{"article_id": a.ID, "lang": "ru"})
	if isErr || got["stage"] != "agent" {
		t.Fatalf("get: %v", got)
	}
	ru := got["texts"].(map[string]any)["ru"].(map[string]any)
	hash := ru["hash"].(string)
	if _, isErr := callTool(t, cs, "content_put", map[string]any{"article_id": a.ID, "lang": "ru", "text": "x", "hash": "stale"}); !isErr {
		t.Fatal("a stale hash is refused")
	}
	put, isErr := callTool(t, cs, "content_put", map[string]any{"article_id": a.ID, "lang": "ru", "text": "# Статья\n\nДругой текст статьи.\n", "hash": hash, "session": "abc"})
	if isErr || put["changed"] != true {
		t.Fatalf("put: %v", put)
	}
	h, _ := f.Svc.ArticleHistory(a.ID, "ru", 1)
	if h[0].Actor != "claude:abc" {
		t.Fatalf("a Claude save is recorded as claude:<session>: %+v", h[0])
	}
	if r, isErr := callTool(t, cs, "content_resolve", map[string]any{"article_id": a.ID, "note": "поправил"}); isErr || r["resolved"] != 1.0 {
		t.Fatalf("resolve: %v", r)
	}
	if c, isErr := callTool(t, cs, "content_comment", map[string]any{"article_id": a.ID, "lang": "ru", "quote": "Другой", "text": "вопрос"}); isErr || c["author"] != "claude:tim" {
		t.Fatalf("comment: %v", c)
	}
	if d, isErr := callTool(t, cs, "content_done", map[string]any{"task_id": task.ID, "note": "готово"}); isErr || d["status"] != "done" {
		t.Fatalf("done: %v", d)
	}
	reader := connectMCP(t, f, service.Visitor{Login: "ro", CanRead: true})
	if _, isErr := callTool(t, reader, "content_put", map[string]any{"article_id": a.ID, "lang": "ru", "text": "y", "hash": ""}); !isErr {
		t.Fatal("a reader writes nothing")
	}
	if _, isErr := callTool(t, reader, "content_articles", map[string]any{}); isErr {
		t.Fatal("a reader lists the articles")
	}
}
