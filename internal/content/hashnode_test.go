package content

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	model "github.com/aenix-io/aemarket/pkg/content"
)

func TestHashnodeConnectAndPublish(t *testing.T) {
	var publishes atomic.Int32
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		var in struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.Unmarshal(body, &in)
		switch {
		case r.Header.Get("Authorization") != "hn-token-1":
			fcJSON(w, 200, map[string]any{"errors": []any{map[string]any{"message": "You must be logged in", "extensions": map[string]string{"code": "UNAUTHENTICATED"}}}})
		case strings.Contains(in.Query, "me {"):
			fcJSON(w, 200, map[string]any{"data": map[string]any{"me": map[string]string{"id": "u1", "username": "tym"}}})
		case strings.Contains(in.Query, "publication(id"):
			fcJSON(w, 200, map[string]any{"data": map[string]any{"publication": map[string]string{"id": "p1", "title": "Ænix blog", "url": "https://blog.example"}}})
		case strings.Contains(in.Query, "publishPost"):
			if publishes.Add(1) == 1 {
				fcJSON(w, 200, map[string]any{"errors": []any{map[string]any{"message": "Too many requests", "extensions": map[string]string{"code": "TOO_MANY_REQUESTS"}}}})
				return
			}
			fcJSON(w, 200, map[string]any{"data": map[string]any{"publishPost": map[string]any{"post": map[string]string{"id": "post1", "slug": "a-post", "url": "https://blog.example/a-post"}}}})
		}
	})
	h := NewHashnode(HashnodeConfig{Endpoint: f.srv.URL})
	cr, id, err := h.Connect(context.Background(), map[string]string{"token": "hn-token-1", "publication_id": "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if cr.Value("publication_id") != "p1" || id.RemoteID != "p1" || id.Name != "Ænix blog" || id.Handle != "@tym" {
		t.Fatalf("%+v %+v", cr, id)
	}
	_, _, err = h.Connect(context.Background(), map[string]string{"token": "bad-token-2", "publication_id": "p1"})
	if fl := fcFail(t, err); !fl.Expired {
		t.Fatalf("unauthenticated: %+v", fl)
	}
	fcNoSecret(t, err, "bad-token-2")

	v := model.Variant{Destination: model.DestHashnode, Title: "A post",
		Fields: map[string]string{"subtitle": "Sub", "tags": "Kubernetes, Cloud Native", "canonical_url": "https://aenix.io/blog/a/"},
		Parts:  []model.Part{{Text: "Body"}}}
	steps := map[string]string{}
	req := func() Request { return fcReq(v, model.Account{}, cr, fcMedia{}, steps) }
	_, err = h.Publish(context.Background(), req())
	if fl := fcFail(t, err); !fl.Temporary {
		t.Fatalf("rate limited: %+v", fl)
	}
	p, err := h.Publish(context.Background(), req())
	if err != nil {
		t.Fatal(err)
	}
	var calls []fcCall
	for _, c := range f.find("POST", "/") {
		if strings.Contains(string(c.Body), "publishPost") {
			calls = append(calls, c)
		}
	}
	fcEq(t, "publish calls", len(calls), 2)
	body := calls[1].json(t)
	fcEq(t, "mutation", body["query"].(string), hashnodePublish)
	in, _ := json.Marshal(body["variables"])
	fcEq(t, "input", string(in), `{"input":{"contentMarkdown":"Body","originalArticleURL":"https://aenix.io/blog/a/","publicationId":"p1","subtitle":"Sub",`+
		`"tags":[{"name":"Kubernetes","slug":"kubernetes"},{"name":"Cloud Native","slug":"cloud-native"}],"title":"A post"}}`)
	if p.RemoteID != "post1" || p.URL != "https://blog.example/a-post" {
		t.Fatalf("%+v", p)
	}
	// Published once: a further attempt returns the post without a call.
	if _, err := h.Publish(context.Background(), req()); err != nil {
		t.Fatal(err)
	}
	fcEq(t, "calls after", len(f.find("POST", "/")), 5)
}
