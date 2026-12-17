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

func TestDevToConnect(t *testing.T) {
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		if r.Header.Get("Api-Key") != "devto-key-123" {
			fcJSON(w, 401, map[string]any{"error": "unauthorized", "status": 401})
			return
		}
		fcJSON(w, 200, map[string]any{"id": 7, "username": "tym83", "name": "Timur Tukaev"})
	})
	d := NewDevTo(DevToConfig{BaseURL: f.srv.URL})
	cr, id, err := d.Connect(context.Background(), map[string]string{"api_key": "devto-key-123"})
	if err != nil {
		t.Fatal(err)
	}
	c := f.one(t, "GET", "/api/users/me")
	fcEq(t, "accept", c.Header.Get("Accept"), "application/vnd.forem.api-v1+json")
	if cr.Value("api_key") != "devto-key-123" || id.RemoteID != "7" || id.Handle != "@tym83" || id.Name != "Timur Tukaev" || id.URL != f.srv.URL+"/tym83" {
		t.Fatalf("%+v %+v", cr, id)
	}
	_, _, err = d.Connect(context.Background(), map[string]string{"api_key": "wrong-key-456"})
	if fl := fcFail(t, err); !fl.Expired {
		t.Fatalf("401: %+v", fl)
	}
	fcNoSecret(t, err, "wrong-key-456")
}

func TestDevToPublishAndUpdate(t *testing.T) {
	var n atomic.Int32
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		if n.Add(1) == 1 {
			fcJSON(w, 201, map[string]any{"id": 555, "url": "https://dev.to/tym83/a-post-1abc"})
			return
		}
		fcJSON(w, 200, map[string]any{"id": 555, "url": "https://dev.to/tym83/a-post-1abc"})
	})
	d := NewDevTo(DevToConfig{BaseURL: f.srv.URL})
	media := fcMedia{files: map[string][]byte{"s1": []byte("x"), "s2": []byte("y")}, public: "https://aemarket.example/content-media"}
	v := model.Variant{Destination: model.DestDevTo, Title: "A post",
		Fields: map[string]string{"tags": "Kubernetes, #cloud ,go", "canonical_url": "https://aenix.io/blog/a/", "description": "Short", "series": "How to", "organization_id": "12", "published": "yes"},
		Parts:  []model.Part{{Text: "Intro\n\n![A diagram](img/01.png)\n", Media: []model.Media{{SHA: "s1", Name: "img/01.png", Type: "image/png"}, {SHA: "s2", Name: "img/cover.png", Type: "image/png"}}}}}
	steps := map[string]string{}
	a := model.Account{}
	c := Credentials{Values: map[string]string{"api_key": "devto-key-123"}}
	p, err := d.Publish(context.Background(), fcReq(v, a, c, media, steps))
	if err != nil {
		t.Fatal(err)
	}
	post := f.one(t, "POST", "/api/articles")
	fcEq(t, "api-key", post.Header.Get("Api-Key"), "devto-key-123")
	fcEq(t, "accept", post.Header.Get("Accept"), "application/vnd.forem.api-v1+json")
	got, _ := json.Marshal(post.json(t))
	want := `{"article":{"body_markdown":"Intro\n\n![A diagram](https://aemarket.example/content-media/s1/img/01.png)\n","canonical_url":"https://aenix.io/blog/a/",` +
		`"description":"Short","main_image":"https://aemarket.example/content-media/s2/img/cover.png","organization_id":12,"published":true,"series":"How to","tags":"kubernetes, cloud, go","title":"A post"}}`
	fcEq(t, "article", string(got), want)
	if p.RemoteID != "555" || p.URL != "https://dev.to/tym83/a-post-1abc" || steps["article"] != "555" {
		t.Fatalf("%+v %v", p, steps)
	}
	// A retry updates the same article.
	if _, err := d.Publish(context.Background(), fcReq(v, a, c, media, steps)); err != nil {
		t.Fatal(err)
	}
	fcEq(t, "posts", len(f.find("POST", "/api/articles")), 1)
	f.one(t, "PUT", "/api/articles/555")

	// Without a public address the images cannot go.
	_, err = d.Publish(context.Background(), fcReq(v, a, c, fcMedia{files: media.files}, map[string]string{}))
	if fl := fcFail(t, err); fl.Temporary || !strings.Contains(fl.Message, "AEMARKET_PUBLIC_URL") {
		t.Fatalf("no public URL: %+v", fl)
	}
}

func TestDevToRefused(t *testing.T) {
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		fcJSON(w, 422, map[string]any{"error": "Tag list exceed the maximum of 4 tags", "status": 422})
	})
	d := NewDevTo(DevToConfig{BaseURL: f.srv.URL})
	_, err := d.Publish(context.Background(), fcReq(model.Variant{Destination: model.DestDevTo, Title: "x", Parts: []model.Part{{Text: "y"}}}, model.Account{},
		Credentials{Values: map[string]string{"api_key": "devto-key-123"}}, fcMedia{}, map[string]string{}))
	if fl := fcFail(t, err); fl.Temporary || fl.Expired || !strings.Contains(fl.Message, "maximum of 4 tags") {
		t.Fatalf("422: %+v", fl)
	}
	fcNoSecret(t, err, "devto-key-123")
}
