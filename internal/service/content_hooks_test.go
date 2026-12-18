package service_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/content"
	blog "github.com/aenix-io/aemarket/pkg/content/k8sblog"
)

func TestArticleHooksConnectThePublisher(t *testing.T) {
	f := contentFixture(t)
	svc := f.Svc
	h := svc.ArticleHooks()
	a, err := svc.CreateArticle("tim", service.ArticleInput{Title: "Cloud on Pi", Lang: "en"})
	if err != nil {
		t.Fatal(err)
	}

	// Text: the language version and its hash; none for a missing one.
	text, hash, ok := h.Text(a.ID, "en")
	if !ok || text != "# Cloud on Pi\n" || hash != a.Texts["en"].Hash {
		t.Fatalf("text %q %q %v", text, hash, ok)
	}
	if _, _, ok := h.Text(a.ID, "ru"); ok {
		t.Fatal("no Russian version yet")
	}
	if _, _, ok := h.Text("nope", "en"); ok {
		t.Fatal("an unknown article has no text")
	}

	// Published: recorded on the article, replaced on a republication,
	// and the article counts as published.
	p := service.ArticlePublication{Destination: content.DestDevTo, AccountID: "acc1", URL: "https://dev.to/x", VariantID: "v1", RemoteID: "42"}
	if err := h.Published("aemarket-publisher", a.ID, p); err != nil {
		t.Fatal(err)
	}
	p.URL = "https://dev.to/y"
	if err := h.Published("aemarket-publisher", a.ID, p); err != nil {
		t.Fatal(err)
	}
	v, _ := svc.ContentArticle(a.ID, false)
	if len(v.Publications) != 1 || v.Publications[0].URL != "https://dev.to/y" || v.Publications[0].RemoteID != "42" ||
		v.Publications[0].Account != "acc1" || v.Stage != content.StagePublished {
		t.Fatalf("publications %+v stage %s", v.Publications, v.Stage)
	}

	// Hold: none until the Kubernetes blog step sets one; an empty hold
	// removes it.
	if _, ok := h.Hold(a.ID); ok {
		t.Fatal("no hold yet")
	}
	hold := blog.Hold{Pending: true, Blog: blog.BlogMain, PR: "https://github.com/kubernetes/website/pull/1"}
	if err := h.SetHold("aemarket-publisher", a.ID, hold); err != nil {
		t.Fatal(err)
	}
	if got, ok := h.Hold(a.ID); !ok || got != hold {
		t.Fatalf("hold %+v %v", got, ok)
	}
	// it is kept in the data repository
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := salestest.OpenAt(t, f.Remote)
	var kept *blog.Hold
	for _, x := range again.Content().Articles {
		if x.ID == a.ID {
			kept = x.HoldUntilK8s
		}
	}
	if kept == nil || *kept != hold {
		t.Fatalf("reopened hold %+v", kept)
	}
	if err := h.SetHold("aemarket-publisher", a.ID, blog.Hold{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.Hold(a.ID); ok {
		t.Fatal("an empty hold is removed")
	}

	// VariantsTask: a queued "variants" task with the publisher's lines.
	id, err := h.VariantsTask("tim", a.ID, []string{"v1"}, []string{"Write the dev.to post v1 in its native format. Rules."})
	if err != nil {
		t.Fatal(err)
	}
	task, err := svc.ContentTask(id)
	if err != nil || task.Kind != content.TaskVariants || task.Status != content.TaskQueued ||
		!strings.Contains(task.Body, "1. Write the dev.to post v1") || !strings.Contains(task.Body, "content_variant_put") {
		t.Fatalf("task %+v %v", task, err)
	}
	// A second "Write the posts" joins the task Claude has not taken yet.
	id2, err := h.VariantsTask("tim", a.ID, []string{"v2"}, []string{"Write the Bluesky post v2."})
	if err != nil || id2 != id {
		t.Fatalf("more posts join the queued task: %s %v", id2, err)
	}
	if task, _ := svc.ContentTask(id); !strings.Contains(task.Body, "2. Write the Bluesky post v2.") {
		t.Fatalf("joined task %s", task.Body)
	}
	if _, err := svc.TakeContentTask("tim", id, "s", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.VariantsTask("tim", a.ID, []string{"v3"}, []string{"x"}); errCode(err) != "taskActive" {
		t.Fatalf("a taken task takes no more posts: %v", err)
	}
}
