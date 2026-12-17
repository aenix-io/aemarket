package content

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	model "github.com/aenix-io/aemarket/pkg/content"
)

const fbTok = "fb-page-token-secret"

func newFBFake(t *testing.T, h func(w http.ResponseWriter, r *http.Request) bool) *Facebook {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h(w, r) {
			t.Errorf("unexpected call %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return NewFacebook(FacebookConfig{AppID: "fb-app", AppSecret: "fb-secret-value", DialogURL: srv.URL, GraphURL: srv.URL, VideoURL: srv.URL, Now: bClock})
}

// fbForm reads a form body (url-encoded or multipart) and checks the
// Page token in it.
func fbForm(t *testing.T, r *http.Request) url.Values {
	t.Helper()
	if err := r.ParseMultipartForm(32 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		t.Fatal(err)
	}
	if r.PostForm.Get("access_token") != fbTok {
		t.Errorf("%s: access_token %q", r.URL.Path, r.PostForm.Get("access_token"))
	}
	return r.PostForm
}

func fbReq(v model.Variant, media bMedia, steps bSteps) Request {
	v.Result.Steps = map[string]string{}
	for k, x := range steps {
		v.Result.Steps[k] = x
	}
	return Request{Account: model.Account{RemoteID: "PAGE1"}, Credentials: Credentials{AccessToken: fbTok}, Variant: v, Media: media, Checkpoint: steps.save}
}

func TestFacebookAuthURL(t *testing.T) {
	u, err := NewFacebook(FacebookConfig{AppID: "app"}).AuthURL(context.Background(), "st", "https://app/cb", "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := url.Parse(u)
	if p.Host != "www.facebook.com" || p.Path != "/v27.0/dialog/oauth" {
		t.Errorf("dialog %s", u)
	}
	q := p.Query()
	for k, want := range map[string]string{"client_id": "app", "redirect_uri": "https://app/cb", "state": "st", "response_type": "code",
		"scope": "pages_manage_posts,pages_read_engagement,pages_show_list,publish_video"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
}

func TestFacebookExchange(t *testing.T) {
	f := newFBFake(t, func(w http.ResponseWriter, r *http.Request) bool {
		q := r.URL.Query()
		switch r.Method + " " + r.URL.Path {
		case "GET /v27.0/oauth/access_token":
			if q.Get("grant_type") == "fb_exchange_token" {
				if q.Get("fb_exchange_token") != "short-user" || q.Get("client_id") != "fb-app" || q.Get("client_secret") != "fb-secret-value" {
					t.Errorf("long-lived exchange %v", q)
				}
				bReply(w, 200, map[string]any{"access_token": "long-user", "token_type": "bearer", "expires_in": 5183944})
			} else {
				if q.Get("code") != "the-code" || q.Get("redirect_uri") != "https://app/cb" || q.Get("client_secret") != "fb-secret-value" {
					t.Errorf("code exchange %v", q)
				}
				bReply(w, 200, map[string]any{"access_token": "short-user"})
			}
		case "GET /v27.0/me/accounts":
			bHeader(t, r, "Authorization", "Bearer long-user")
			if q.Get("fields") != "id,name,access_token,link" {
				t.Errorf("fields %q", q.Get("fields"))
			}
			bReply(w, 200, map[string]any{"data": []any{
				map[string]any{"id": "P1", "name": "Other", "access_token": "tok1"},
				map[string]any{"id": "P2", "name": "Ænix", "access_token": fbTok, "link": "https://www.facebook.com/aenix"},
			}})
		default:
			return false
		}
		return true
	})
	c, id, err := f.Exchange(context.Background(), "the-code", "https://app/cb", "", "P2")
	if err != nil {
		t.Fatal(err)
	}
	if c.AccessToken != fbTok || !c.ExpiresAt.IsZero() || id.RemoteID != "P2" || id.Name != "Ænix" || id.URL != "https://www.facebook.com/aenix" {
		t.Errorf("credentials %+v identity %+v", c, id)
	}
	if _, id, _ = f.Exchange(context.Background(), "the-code", "https://app/cb", "", ""); id.RemoteID != "P1" {
		t.Errorf("without a page id the first page: %+v", id)
	}
	if _, _, err := f.Exchange(context.Background(), "the-code", "https://app/cb", "", "P9"); err == nil {
		t.Error("an unknown page must be refused")
	}
}

func TestFacebookTextLinkPostAndComment(t *testing.T) {
	comments := 0
	posts := 0
	f := newFBFake(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.Path {
		case "POST /v27.0/PAGE1/feed":
			posts++
			bHeader(t, r, "Content-Type", "application/x-www-form-urlencoded")
			form := fbForm(t, r)
			if form.Get("message") != "New release" || form.Get("link") != "https://cozystack.io/blog/x/" || form.Get("published") != "true" {
				t.Errorf("feed form %v", form)
			}
			bReply(w, 200, map[string]any{"id": "PAGE1_55"})
		case "POST /v27.0/PAGE1_55/comments":
			comments++
			if fbForm(t, r).Get("message") != "Details inside" {
				t.Error("comment message")
			}
			bReply(w, 200, map[string]any{"id": "C1"})
		default:
			return false
		}
		return true
	})
	steps := bSteps{}
	v := model.Variant{Fields: map[string]string{"link": "https://cozystack.io/blog/x/"}, Parts: []model.Part{{Text: "New release"}}, FirstComment: "Details inside"}
	p, err := f.Publish(context.Background(), fbReq(v, nil, steps))
	if err != nil {
		t.Fatal(err)
	}
	if p.RemoteID != "PAGE1_55" || p.URL != "https://www.facebook.com/PAGE1_55" || steps["comment"] != "C1" {
		t.Errorf("published %+v steps %v", p, steps)
	}
	if _, err := f.Publish(context.Background(), fbReq(v, nil, steps)); err != nil {
		t.Fatal(err)
	}
	if posts != 1 || comments != 1 {
		t.Errorf("a finished post is not repeated: posts %d comments %d", posts, comments)
	}
}

func TestFacebookPhotos(t *testing.T) {
	media := bMedia{"a": []byte("JPG-A"), "b": []byte("JPG-B")}
	uploads := 0
	f := newFBFake(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.Path {
		case "POST /v27.0/PAGE1/photos":
			form := fbForm(t, r)
			file, hdr, err := r.FormFile("source")
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(file)
			uploads++
			switch form.Get("published") {
			case "true":
				if form.Get("caption") != "One photo" || string(raw) != "JPG-A" || hdr.Filename != "a.jpg" {
					t.Errorf("single photo %v %q %s", form, raw, hdr.Filename)
				}
				bReply(w, 200, map[string]any{"id": "PH1", "post_id": "PAGE1_1"})
			case "false":
				bReply(w, 200, map[string]any{"id": "PH-" + string(raw)})
			default:
				t.Errorf("published %q", form.Get("published"))
			}
		case "POST /v27.0/PAGE1/feed":
			form := fbForm(t, r)
			if form.Get("message") != "Two photos" || form.Get("attached_media[0]") != `{"media_fbid":"PH-JPG-A"}` || form.Get("attached_media[1]") != `{"media_fbid":"PH-JPG-B"}` {
				t.Errorf("feed with photos %v", form)
			}
			bReply(w, 200, map[string]any{"id": "PAGE1_2"})
		default:
			return false
		}
		return true
	})
	v := model.Variant{Parts: []model.Part{{Text: "One photo", Media: []model.Media{{SHA: "a", Name: "a.jpg", Type: "image/jpeg"}}}}}
	p, err := f.Publish(context.Background(), fbReq(v, media, bSteps{}))
	if err != nil || p.RemoteID != "PAGE1_1" {
		t.Fatalf("%v %+v", err, p)
	}
	// The first photo was uploaded by an earlier attempt.
	steps := bSteps{"photo:a": "PH-JPG-A"}
	uploads = 0
	v = model.Variant{Parts: []model.Part{{Text: "Two photos", Media: []model.Media{{SHA: "a", Type: "image/jpeg"}, {SHA: "b", Type: "image/jpeg"}}}}}
	p, err = f.Publish(context.Background(), fbReq(v, media, steps))
	if err != nil || p.RemoteID != "PAGE1_2" {
		t.Fatalf("%v %+v", err, p)
	}
	if uploads != 1 || steps["photo:b"] != "PH-JPG-B" {
		t.Errorf("uploads %d steps %v", uploads, steps)
	}
}

func TestFacebookVideo(t *testing.T) {
	f := newFBFake(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method+" "+r.URL.Path != "POST /v27.0/PAGE1/videos" {
			return false
		}
		form := fbForm(t, r)
		if form.Get("description") != "Watch" || form.Get("title") != "Demo" {
			t.Errorf("video form %v", form)
		}
		if _, _, err := r.FormFile("source"); err != nil {
			t.Error(err)
		}
		bReply(w, 200, map[string]any{"id": "V1"})
		return true
	})
	v := model.Variant{Title: "Demo", Parts: []model.Part{{Text: "Watch", Media: []model.Media{{SHA: "v", Type: "video/mp4"}}}}}
	p, err := f.Publish(context.Background(), fbReq(v, bMedia{"v": []byte("MP4")}, bSteps{}))
	if err != nil || p.RemoteID != "V1" {
		t.Fatalf("%v %+v", err, p)
	}
}

func TestFacebookFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		header map[string]string
		body   string
		check  func(*Failure) bool
	}{
		{"expired token", 400, nil, `{"error":{"message":"Error validating access token","type":"OAuthException","code":190}}`, func(f *Failure) bool { return f.Expired && f.Code == "190" }},
		{"rate limit", 400, nil, `{"error":{"message":"Application request limit reached","code":4}}`, func(f *Failure) bool { return f.Temporary && f.RetryAfter > 0 }},
		{"server", 503, map[string]string{"Retry-After": "30"}, `{}`, func(f *Failure) bool { return f.Temporary }},
		{"bad", 400, nil, `{"error":{"message":"Invalid parameter","code":100}}`, func(f *Failure) bool { return !f.Temporary && !f.Expired }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFBFake(t, func(w http.ResponseWriter, r *http.Request) bool {
				for k, v := range tc.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
				return true
			})
			_, err := f.Publish(context.Background(), fbReq(model.Variant{Parts: []model.Part{{Text: "hi"}}}, nil, bSteps{}))
			if fl := bFailure(t, err); !tc.check(fl) {
				t.Errorf("failure %+v", fl)
			}
			bNoSecret(t, err, fbTok)
		})
	}
}
