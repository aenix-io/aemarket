package content

import (
	"bytes"
	"context"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

func TestMastodonConnect(t *testing.T) {
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		switch r.URL.Path {
		case "/api/v1/apps":
			fcJSON(w, 200, map[string]string{"client_id": "cid", "client_secret": "csecret"})
		case "/oauth/token":
			fcJSON(w, 200, map[string]string{"access_token": "tok-1", "scope": "read:accounts write:statuses write:media"})
		case "/api/v1/accounts/verify_credentials":
			fcJSON(w, 200, map[string]string{"id": "42", "username": "tym", "display_name": "Timur", "url": "https://m.example/@tym"})
		case "/api/v2/instance":
			fcJSON(w, 200, map[string]any{"domain": "m.example", "configuration": map[string]any{"statuses": map[string]any{"max_characters": 1000}}})
		default:
			http.NotFound(w, r)
		}
	})
	m := NewMastodon(MastodonConfig{Website: "https://aemarket.example", Now: fcClock})
	ctx := context.Background()
	u, err := m.AuthURL(ctx, "st", "https://aemarket.example/cb", "", f.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	app := f.one(t, "POST", "/api/v1/apps").json(t)
	if app["client_name"] != "aemarket" || app["redirect_uris"] != "https://aemarket.example/cb" || app["scopes"] != MastodonScopes || app["website"] != "https://aemarket.example" {
		t.Fatalf("apps body %v", app)
	}
	pu, _ := url.Parse(u)
	q := pu.Query()
	if pu.Path != "/oauth/authorize" || q.Get("response_type") != "code" || q.Get("client_id") != "cid" || q.Get("redirect_uri") != "https://aemarket.example/cb" ||
		q.Get("scope") != MastodonScopes || q.Get("state") != "st" {
		t.Fatalf("authorize URL %s", u)
	}
	// A second sign-in on the same instance reuses the registration.
	if _, err := m.AuthURL(ctx, "st2", "https://aemarket.example/cb", "", f.srv.URL); err != nil {
		t.Fatal(err)
	}
	fcEq(t, "app registrations", len(f.find("POST", "/api/v1/apps")), 1)

	cr, id, err := m.Exchange(ctx, "code-1", "https://aemarket.example/cb", "", f.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	tok := f.one(t, "POST", "/oauth/token")
	fcEq(t, "token content type", tok.Header.Get("Content-Type"), "application/x-www-form-urlencoded")
	form, _ := url.ParseQuery(string(tok.Body))
	if form.Get("grant_type") != "authorization_code" || form.Get("code") != "code-1" || form.Get("client_id") != "cid" || form.Get("client_secret") != "csecret" ||
		form.Get("redirect_uri") != "https://aemarket.example/cb" {
		t.Fatalf("token form %v", form)
	}
	fcEq(t, "verify auth", f.one(t, "GET", "/api/v1/accounts/verify_credentials").Header.Get("Authorization"), "Bearer tok-1")
	fcEq(t, "access token", cr.AccessToken, "tok-1")
	fcEq(t, "client secret kept", cr.Values["client_secret"], "csecret")
	if id.RemoteID != "42" || id.Name != "Timur" || id.Handle != "@tym@m.example" || id.MaxCharacters != 1000 || id.Instance != f.srv.URL {
		t.Fatalf("identity %+v", id)
	}
}

func TestMastodonInstance(t *testing.T) {
	for in, want := range map[string]string{"mastodon.social": "https://mastodon.social", "@tym@fosstodon.org": "https://fosstodon.org",
		"https://hachyderm.io/@x": "https://hachyderm.io", "tym@infosec.exchange": "https://infosec.exchange"} {
		got, err := MastodonInstance(in)
		if err != nil || got != want {
			t.Fatalf("%s → %s %v, want %s", in, got, err, want)
		}
	}
	if _, err := MastodonInstance(""); err == nil {
		t.Fatal("an empty instance is accepted")
	}
}

func TestMastodonThreadWithMediaAndResume(t *testing.T) {
	var statuses atomic.Int32
	var polls atomic.Int32
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		switch {
		case r.URL.Path == "/api/v2/media":
			fcJSON(w, http.StatusAccepted, map[string]any{"id": "m1", "url": nil})
		case r.URL.Path == "/api/v1/media/m1":
			if polls.Add(1) < 2 {
				fcJSON(w, http.StatusPartialContent, map[string]any{"id": "m1"})
				return
			}
			fcJSON(w, 200, map[string]any{"id": "m1", "url": "https://m.example/m1.png"})
		case r.URL.Path == "/api/v1/statuses":
			n := statuses.Add(1)
			if n == 2 {
				// The second part fails once: the retry must not post the first again.
				fcJSON(w, 503, map[string]string{"error": "down"})
				return
			}
			id := map[int32]string{1: "s1", 3: "s2"}[n]
			fcJSON(w, 200, map[string]string{"id": id, "url": "https://m.example/@tym/" + id})
		default:
			http.NotFound(w, r)
		}
	})
	m := NewMastodon(MastodonConfig{PollInterval: time.Millisecond, Now: fcClock})
	png := []byte("\x89PNG fake")
	media := fcMedia{files: map[string][]byte{"sha1": png}}
	v := model.Variant{ID: "v1", Destination: model.DestMastodon, Lang: "en", IdempotencyKey: "k",
		Fields: map[string]string{"spoiler_text": "long", "visibility": "unlisted"},
		Parts: []model.Part{{Text: "First https://cozystack.io", Media: []model.Media{{SHA: "sha1", Name: "img/01.png", Type: "image/png", Alt: "A diagram", Focus: "0.1,-0.2"}}},
			{Text: "Second"}}}
	acct := model.Account{Instance: f.srv.URL}
	cred := Credentials{AccessToken: "tok-1"}
	steps := map[string]string{}
	_, err := m.Publish(context.Background(), fcReq(v, acct, cred, media, steps))
	if fl := fcFail(t, err); !fl.Temporary {
		t.Fatalf("503 is not temporary: %+v", fl)
	}
	fcEq(t, "first part checkpoint", steps["part:1"], "s1|https://m.example/@tym/s1")
	fcEq(t, "media checkpoint", steps["media:sha1"], "m1")

	// The upload: multipart with the file, the alt text and the focus.
	up := f.one(t, "POST", "/api/v2/media")
	fcEq(t, "upload auth", up.Header.Get("Authorization"), "Bearer tok-1")
	_, params, _ := mime.ParseMediaType(up.Header.Get("Content-Type"))
	mr := multipart.NewReader(bytes.NewReader(up.Body), params["boundary"])
	got := map[string]string{}
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		var b bytes.Buffer
		_, _ = b.ReadFrom(p)
		got[p.FormName()] = b.String()
		if p.FormName() == "file" {
			fcEq(t, "file name", p.FileName(), "01.png")
			fcEq(t, "file type", p.Header.Get("Content-Type"), "image/png")
		}
	}
	if got["file"] != string(png) || got["description"] != "A diagram" || got["focus"] != "0.1,-0.2" {
		t.Fatalf("upload parts %v", got)
	}

	// The retry resumes at the second part.
	p, err := m.Publish(context.Background(), fcReq(v, acct, cred, media, steps))
	if err != nil {
		t.Fatal(err)
	}
	fcEq(t, "uploads", len(f.find("POST", "/api/v2/media")), 1)
	ss := f.find("POST", "/api/v1/statuses")
	fcEq(t, "status calls", len(ss), 3)
	first := ss[0].json(t)
	fcEq(t, "idempotency key 1", ss[0].Header.Get("Idempotency-Key"), "k:1")
	fcEq(t, "idempotency key 2", ss[2].Header.Get("Idempotency-Key"), "k:2")
	if first["status"] != "First https://cozystack.io" || first["spoiler_text"] != "long" || first["visibility"] != "unlisted" || first["language"] != "en" ||
		first["in_reply_to_id"] != nil {
		t.Fatalf("first status %v", first)
	}
	if ids, _ := first["media_ids"].([]any); len(ids) != 1 || ids[0] != "m1" {
		t.Fatalf("media ids %v", first["media_ids"])
	}
	second := ss[2].json(t)
	if second["in_reply_to_id"] != "s1" || second["status"] != "Second" {
		t.Fatalf("second status %v", second)
	}
	if p.RemoteID != "s1" || p.URL != "https://m.example/@tym/s1" {
		t.Fatalf("published %+v", p)
	}
}

func TestMastodonPollAndFailures(t *testing.T) {
	var mode string
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		switch mode {
		case "401":
			fcJSON(w, 401, map[string]string{"error": "The access token is invalid"})
		case "422":
			fcJSON(w, 422, map[string]string{"error": "Validation failed: Text character limit of 500 exceeded"})
		case "429":
			w.Header().Set("Retry-After", "30")
			fcJSON(w, 429, map[string]string{"error": "Too many requests"})
		}
	})
	m := NewMastodon(MastodonConfig{Now: fcClock})
	v := model.Variant{Destination: model.DestMastodon, Parts: []model.Part{{Text: "x"}}}
	req := func() Request {
		return fcReq(v, model.Account{Instance: f.srv.URL}, Credentials{AccessToken: "secret-token-1"}, fcMedia{}, map[string]string{})
	}
	mode = "401"
	_, err := m.Publish(context.Background(), req())
	if fl := fcFail(t, err); !fl.Expired {
		t.Fatalf("401: %+v", fl)
	}
	fcNoSecret(t, err, "secret-token-1")
	mode = "422"
	_, err = m.Publish(context.Background(), req())
	if fl := fcFail(t, err); fl.Temporary || fl.Expired || !strings.Contains(fl.Message, "character limit") {
		t.Fatalf("422: %+v", fl)
	}
	mode = "429"
	_, err = m.Publish(context.Background(), req())
	if fl := fcFail(t, err); !fl.Temporary || fl.RetryAfter != 30*time.Second {
		t.Fatalf("429: %+v", fl)
	}
}

func TestMastodonPoll(t *testing.T) {
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		switch r.URL.Path {
		case "/api/v2/media":
			fcJSON(w, http.StatusAccepted, map[string]any{"id": "m9"})
		case "/api/v1/statuses":
			if bytes.Contains(body, []byte(`"poll"`)) {
				fcJSON(w, 200, map[string]string{"id": "s1", "url": "u"})
			}
		default:
			fcJSON(w, http.StatusPartialContent, map[string]any{"id": "m9"})
		}
	})
	// A poll goes as options and seconds.
	m := NewMastodon(MastodonConfig{Now: fcClock})
	v := model.Variant{Destination: model.DestMastodon, Parts: []model.Part{{Text: "Which?", Poll: &model.Poll{Options: []string{"a", "b"}, Minutes: 60}}}}
	if _, err := m.Publish(context.Background(), fcReq(v, model.Account{Instance: f.srv.URL}, Credentials{AccessToken: "t"}, fcMedia{}, map[string]string{})); err != nil {
		t.Fatal(err)
	}
	poll := f.one(t, "POST", "/api/v1/statuses").json(t)["poll"].(map[string]any)
	if poll["expires_in"] != float64(3600) || len(poll["options"].([]any)) != 2 {
		t.Fatalf("poll %v", poll)
	}
	// An attachment the instance never finishes is a temporary failure.
	m = NewMastodon(MastodonConfig{Now: time.Now, PollInterval: time.Millisecond, PollTimeout: 20 * time.Millisecond})
	v = model.Variant{Destination: model.DestMastodon, Parts: []model.Part{{Text: "x", Media: []model.Media{{SHA: "s", Type: "video/mp4"}}}}}
	_, err := m.Publish(context.Background(), fcReq(v, model.Account{Instance: f.srv.URL}, Credentials{AccessToken: "t"}, fcMedia{files: map[string][]byte{"s": []byte("v")}}, map[string]string{}))
	if fl := fcFail(t, err); !fl.Temporary {
		t.Fatalf("stuck processing: %+v", fl)
	}
}
