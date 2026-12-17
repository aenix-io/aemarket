package mcptools_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestMCPPublishingWritesButNeverPublishes(t *testing.T) {
	f := salestest.New(t)
	cs := connectMCP(t, f, service.Visitor{Login: "claude", CanRead: true, CanWrite: true})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, tl := range res.Tools {
		have[tl.Name] = true
		if strings.HasPrefix(tl.Name, "content_") && (strings.Contains(tl.Name, "approve") || strings.Contains(tl.Name, "publish")) {
			t.Fatalf("no tool approves or publishes: %s", tl.Name)
		}
	}
	for _, n := range []string{"content_variants", "content_variant_put", "content_checks", "content_video_put"} {
		if !have[n] {
			t.Fatalf("missing %s", n)
		}
	}

	v, isErr := callTool(t, cs, "content_variant_put", map[string]any{"destination": "bluesky", "article_id": "a1",
		"parts": []map[string]any{{"text": "Cozystack on three Raspberry Pis: a thread."}, {"text": "Part two https://aenix.io/blog/pi/"}}})
	if isErr || v["status"] != "draft" || len(v["parts"].([]any)) != 2 {
		t.Fatalf("draft: %v", v)
	}
	id := v["id"].(string)
	up, isErr := callTool(t, cs, "content_variant_put", map[string]any{"variant_id": id, "title": "Pi"})
	if isErr || up["title"] != "Pi" || up["destination"] != "bluesky" {
		t.Fatalf("update: %v", up)
	}
	one, _ := callTool(t, cs, "content_variants", map[string]any{"variant_id": id})
	if one["rules"] == "" || one["variant"].(map[string]any)["id"] != id {
		t.Fatalf("one: %v", one)
	}
	list, _ := callTool(t, cs, "content_variants", map[string]any{"article_id": "a1"})
	if len(list["variants"].([]any)) != 1 {
		t.Fatalf("list: %v", list)
	}
	ch, isErr := callTool(t, cs, "content_checks", map[string]any{"destination": "x", "parts": []map[string]any{{"text": strings.Repeat("word ", 80)}}})
	if isErr || !strings.Contains(ch["rules"].(string), "X") {
		t.Fatalf("checks: %v", ch)
	}
	found := false
	for _, c := range ch["checks"].([]any) {
		if c.(map[string]any)["code"] == "too_long" {
			found = true
		}
	}
	if !found {
		t.Fatalf("a 400-character X post is too long: %v", ch["checks"])
	}
	vid, isErr := callTool(t, cs, "content_video_put", map[string]any{"title": "Cozystack tour", "chapters": []map[string]any{{"at": "00:00", "title": "Intro"}}})
	if isErr || vid["title"] != "Cozystack tour" {
		t.Fatalf("video: %v", vid)
	}

	reader := connectMCP(t, f, service.Visitor{Login: "ro", CanRead: true})
	if _, isErr := callTool(t, reader, "content_variant_put", map[string]any{"variant_id": id, "title": "x"}); !isErr {
		t.Fatal("a reader writes no variant")
	}
}
