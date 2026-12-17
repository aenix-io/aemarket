package content

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// The fc* helpers are shared by the tests of the Mastodon, Telegram,
// Bluesky, dev.to, Hashnode, handoff and Git site connectors.

var fcNow = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

func fcClock() time.Time { return fcNow }

type fcMedia struct {
	files  map[string][]byte
	public string
}

func (m fcMedia) Open(sha string) (io.ReadCloser, error) {
	b, ok := m.files[sha]
	if !ok {
		return nil, io.ErrUnexpectedEOF
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m fcMedia) PublicURL(sha, name string) string {
	if m.public == "" {
		return ""
	}
	return m.public + "/" + sha + "/" + name
}

type fcCall struct {
	Method string
	Path   string
	Query  url.Values
	Header http.Header
	Body   []byte
}

func (c fcCall) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(c.Body, &m); err != nil {
		t.Fatalf("%s %s: the body is not JSON: %v: %s", c.Method, c.Path, err, c.Body)
	}
	return m
}

type fcFake struct {
	srv   *httptest.Server
	mu    sync.Mutex
	calls []fcCall
}

func newFC(t *testing.T, h func(w http.ResponseWriter, r *http.Request, body []byte)) *fcFake {
	t.Helper()
	f := &fcFake{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.calls = append(f.calls, fcCall{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Header: r.Header.Clone(), Body: body})
		f.mu.Unlock()
		h(w, r, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fcFake) find(method, path string) []fcCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fcCall
	for _, c := range f.calls {
		if c.Method == method && c.Path == path {
			out = append(out, c)
		}
	}
	return out
}

func (f *fcFake) one(t *testing.T, method, path string) fcCall {
	t.Helper()
	cs := f.find(method, path)
	if len(cs) != 1 {
		t.Fatalf("%s %s called %d times, want once; calls: %v", method, path, len(cs), f.paths())
	}
	return cs[0]
}

func (f *fcFake) paths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		out = append(out, c.Method+" "+c.Path)
	}
	return out
}

func fcJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// fcReq is a publication request whose checkpoints land in steps; steps
// already in it are those of an earlier attempt.
func fcReq(v model.Variant, a model.Account, c Credentials, m MediaSource, steps map[string]string) Request {
	v.Result.Steps = map[string]string{}
	for k, x := range steps {
		v.Result.Steps[k] = x
	}
	if v.IdempotencyKey == "" {
		v.IdempotencyKey = "idem"
	}
	return Request{Account: a, Credentials: c, Variant: v, Media: m, Checkpoint: func(step, value string) error {
		steps[step] = value
		return nil
	}}
}

func fcFail(t *testing.T, err error) *Failure {
	t.Helper()
	if err == nil {
		t.Fatal("want a failure, got none")
	}
	f, ok := AsFailure(err)
	if !ok {
		t.Fatalf("want a *Failure, got %T %v", err, err)
	}
	return f
}

func fcNoSecret(t *testing.T, err error, secrets ...string) {
	t.Helper()
	if err == nil {
		return
	}
	for _, s := range secrets {
		if strings.Contains(err.Error(), s) {
			t.Fatalf("the error shows a secret: %v", err)
		}
	}
}

func fcEq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

func TestHandoffLinks(t *testing.T) {
	cases := []struct {
		name string
		v    model.Variant
		want string
		err  bool
	}{
		{"reddit link", model.Variant{Destination: model.DestReddit, Fields: map[string]string{"subreddit": "r/kubernetes", "title": "Cozystack 1.0", "url": "https://cozystack.io/blog/x/"}},
			"https://www.reddit.com/r/kubernetes/submit?title=Cozystack+1.0&url=https%3A%2F%2Fcozystack.io%2Fblog%2Fx%2F", false},
		{"reddit text", model.Variant{Destination: model.DestReddit, Fields: map[string]string{"subreddit": "kubernetes", "title": "Ask"}, Parts: []model.Part{{Text: "Body & more"}}},
			"https://www.reddit.com/r/kubernetes/submit?text=Body+%26+more&title=Ask&type=TEXT", false},
		{"reddit without subreddit", model.Variant{Destination: model.DestReddit, Fields: map[string]string{"title": "x"}}, "", true},
		{"hn", model.Variant{Destination: model.DestHN, Title: "Show HN: a thing", Fields: map[string]string{"url": "https://aenix.io/blog/a/"}},
			"https://news.ycombinator.com/submitlink?t=Show+HN%3A+a+thing&u=https%3A%2F%2Faenix.io%2Fblog%2Fa%2F", false},
		{"hn without link", model.Variant{Destination: model.DestHN, Title: "x"}, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := NewHandoff(c.v.Destination).Publish(context.Background(), Request{Variant: c.v})
			if c.err {
				if f := fcFail(t, err); f.Temporary {
					t.Fatal("a handoff refusal is not temporary")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !p.HandedOff || p.Handoff != c.want {
				t.Fatalf("got %+v, want handoff %s", p, c.want)
			}
		})
	}
}

func TestK8sBlogHookRegisters(t *testing.T) {
	r := NewRegistry()
	RegisterK8sBlog(r, fcK8s{})
	if r.Publishers[model.DestK8sBlog] == nil || r.Preparers[model.DestK8sBlog] == nil || r.Followers[model.DestK8sBlog] == nil {
		t.Fatalf("k8s_blog not registered: %+v", r)
	}
}

type fcK8s struct{}

func (fcK8s) Destination() model.Destination { return model.DestK8sBlog }
func (fcK8s) Publish(context.Context, Request) (Published, error) {
	return Published{}, nil
}
func (fcK8s) Prepare(context.Context, Request) (Published, error) { return Published{}, nil }
func (fcK8s) Follow(context.Context, Request) (Published, bool, error) {
	return Published{}, false, nil
}
