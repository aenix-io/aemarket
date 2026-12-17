package content

import (
	"context"
	"encoding/base64"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

const xTok = "x-access-token-secret"

func newXFake(t *testing.T, h func(w http.ResponseWriter, r *http.Request) bool) (*X, *httptest.Server, *[]string) {
	calls := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, r.Method+" "+r.URL.Path)
		if r.URL.Path != "/2/oauth2/token" {
			bHeader(t, r, "Authorization", "Bearer "+xTok)
		}
		if !h(w, r) {
			t.Errorf("unexpected call %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	x := NewX(XConfig{ClientID: "x-client", ClientSecret: "x-secret-value", APIURL: srv.URL, Now: bClock,
		Sleep: func(context.Context, time.Duration) error { return nil }})
	return x, srv, calls
}

func xCount(calls *[]string, c string) int {
	n := 0
	for _, x := range *calls {
		if x == c {
			n++
		}
	}
	return n
}

func TestXAuthURL(t *testing.T) {
	x := NewX(XConfig{ClientID: "cid"})
	u, err := x.AuthURL(context.Background(), "st", "https://app/cb", "chal", "")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := url.Parse(u)
	if p.Host != "x.com" || p.Path != "/i/oauth2/authorize" {
		t.Errorf("auth URL %s", u)
	}
	q := p.Query()
	for k, want := range map[string]string{"response_type": "code", "client_id": "cid", "redirect_uri": "https://app/cb", "state": "st",
		"scope": "tweet.read tweet.write users.read offline.access media.write", "code_challenge": "chal", "code_challenge_method": "S256"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	if _, err := x.AuthURL(context.Background(), "st", "r", "", ""); err == nil {
		t.Error("a sign-in without PKCE must be refused")
	}
}

func TestXExchangeAndRefresh(t *testing.T) {
	x, _, _ := newXFake(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.Path {
		case "POST /2/oauth2/token":
			bHeader(t, r, "Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("x-client:x-secret-value")))
			bHeader(t, r, "Content-Type", "application/x-www-form-urlencoded")
			_ = r.ParseForm()
			f := r.PostForm
			switch f.Get("grant_type") {
			case "authorization_code":
				if f.Get("code") != "the-code" || f.Get("redirect_uri") != "https://app/cb" || f.Get("code_verifier") != "verif" || f.Get("client_id") != "x-client" {
					t.Errorf("exchange form %v", f)
				}
			case "refresh_token":
				if f.Get("refresh_token") != "x-refresh-1" || f.Get("client_id") != "x-client" {
					t.Errorf("refresh form %v", f)
				}
			default:
				t.Errorf("grant %q", f.Get("grant_type"))
			}
			bReply(w, 200, map[string]any{"token_type": "bearer", "access_token": xTok, "refresh_token": "x-refresh-2", "expires_in": 7200, "scope": "tweet.read tweet.write"})
		case "GET /2/users/me":
			bReply(w, 200, map[string]any{"data": map[string]any{"id": "123", "name": "Ænix", "username": "aenix_io"}})
		default:
			return false
		}
		return true
	})
	c, id, err := x.Exchange(context.Background(), "the-code", "https://app/cb", "verif", "")
	if err != nil {
		t.Fatal(err)
	}
	if id.RemoteID != "123" || id.Handle != "aenix_io" || id.URL != "https://x.com/aenix_io" {
		t.Errorf("identity %+v", id)
	}
	if c.RefreshToken != "x-refresh-2" || !c.ExpiresAt.Equal(bNow.Add(2*time.Hour)) {
		t.Errorf("credentials %+v", c)
	}
	c, err = x.Refresh(context.Background(), model.Account{}, Credentials{RefreshToken: "x-refresh-1"})
	if err != nil {
		t.Fatal(err)
	}
	if c.RefreshToken != "x-refresh-2" || c.AccessToken != xTok {
		t.Errorf("refreshed %+v", c)
	}
}

func TestXThreadWithMediaResumes(t *testing.T) {
	img := []byte("GIFDATA")
	polls := 0
	var posted []map[string]any
	x, _, calls := newXFake(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.Path {
		case "POST /2/media/upload/initialize":
			bEqualJSON(t, "initialize", bBody(t, r), `{"media_type": "image/gif", "total_bytes": 7, "media_category": "tweet_gif"}`)
			bReply(w, 200, map[string]any{"data": map[string]any{"id": "M1", "media_key": "3_M1"}})
		case "POST /2/media/upload/M1/append":
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				t.Errorf("append content type %s", r.Header.Get("Content-Type"))
			}
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatal(err)
			}
			if r.FormValue("segment_index") != "0" {
				t.Errorf("segment_index %q", r.FormValue("segment_index"))
			}
			f, _, err := r.FormFile("media")
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(f)
			if string(raw) != string(img) {
				t.Errorf("segment %q", raw)
			}
			w.WriteHeader(204)
		case "POST /2/media/upload/M1/finalize":
			bReply(w, 200, map[string]any{"data": map[string]any{"id": "M1", "processing_info": map[string]any{"state": "pending", "check_after_secs": 1}}})
		case "GET /2/media/upload":
			if r.URL.Query().Get("command") != "STATUS" || r.URL.Query().Get("media_id") != "M1" {
				t.Errorf("status query %s", r.URL.RawQuery)
			}
			polls++
			state := "in_progress"
			if polls > 1 {
				state = "succeeded"
			}
			bReply(w, 200, map[string]any{"data": map[string]any{"id": "M1", "processing_info": map[string]any{"state": state, "check_after_secs": 2}}})
		case "POST /2/media/metadata":
			bEqualJSON(t, "metadata", bBody(t, r), `{"id": "M1", "metadata": {"alt_text": {"text": "a spinning logo"}}}`)
			bReply(w, 200, map[string]any{"data": map[string]any{"associated_metadata": true}})
		case "POST /2/tweets":
			b := bBody(t, r)
			posted = append(posted, b)
			bReply(w, 201, map[string]any{"data": map[string]any{"id": "T" + strconv.Itoa(len(posted)+1), "text": b["text"]}})
		default:
			return false
		}
		return true
	})
	steps := bSteps{"part:1": "T1"}
	v := model.Variant{Destination: model.DestX, Fields: map[string]string{"reply_settings": "following"},
		Parts: []model.Part{
			{Text: "First part"},
			{Text: "Second with a logo", Media: []model.Media{{SHA: "gif", Type: "image/gif", Alt: "a spinning logo"}}},
			{Text: "Vote", Poll: &model.Poll{Options: []string{"yes", "no"}, Minutes: 60}},
		},
		FirstComment: "Link: https://cozystack.io",
		Result:       model.Result{Steps: map[string]string{"part:1": "T1"}}}
	p, err := x.Publish(context.Background(), Request{Account: model.Account{Handle: "aenix_io"}, Credentials: Credentials{AccessToken: xTok},
		Variant: v, Media: bMedia{"gif": img}, Checkpoint: steps.save})
	if err != nil {
		t.Fatal(err)
	}
	if len(posted) != 3 {
		t.Fatalf("posted %d, want parts 2 and 3 and the comment", len(posted))
	}
	bEqualJSON(t, "part 2", posted[0], `{"text": "Second with a logo", "media": {"media_ids": ["M1"]}, "reply": {"in_reply_to_tweet_id": "T1"}}`)
	bEqualJSON(t, "part 3", posted[1], `{"text": "Vote", "poll": {"options": ["yes", "no"], "duration_minutes": 60}, "reply": {"in_reply_to_tweet_id": "T2"}}`)
	bEqualJSON(t, "comment", posted[2], `{"text": "Link: https://cozystack.io", "reply": {"in_reply_to_tweet_id": "T3"}}`)
	if p.RemoteID != "T1" || p.URL != "https://x.com/aenix_io/status/T1" {
		t.Errorf("published %+v", p)
	}
	if math.Abs(p.CostUSD-(0.015*3+0.2)) > 1e-9 {
		t.Errorf("cost %v", p.CostUSD)
	}
	if steps["part:2"] != "T2" || steps["part:3"] != "T3" || steps["media:gif"] != "M1" || steps["comment"] != "T4" {
		t.Errorf("checkpoints %v", steps)
	}
	if polls != 2 || xCount(calls, "POST /2/media/upload/initialize") != 1 {
		t.Errorf("polls %d, calls %v", polls, *calls)
	}
}

func TestXReplySettingsOnFirstPart(t *testing.T) {
	var body map[string]any
	x, _, _ := newXFake(t, func(w http.ResponseWriter, r *http.Request) bool {
		body = bBody(t, r)
		bReply(w, 201, map[string]any{"data": map[string]any{"id": "T9"}})
		return r.URL.Path == "/2/tweets"
	})
	v := model.Variant{Fields: map[string]string{"reply_settings": "following"}, Parts: []model.Part{{Text: "hi"}}}
	if _, err := x.Publish(context.Background(), Request{Credentials: Credentials{AccessToken: xTok}, Variant: v}); err != nil {
		t.Fatal(err)
	}
	bEqualJSON(t, "post", body, `{"text": "hi", "reply_settings": "following"}`)
}

func TestXFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		header map[string]string
		body   string
		check  func(*Failure) bool
	}{
		{"duplicate", 403, nil, `{"detail":"You are not allowed to create a Tweet with duplicate content.","type":"about:blank","title":"Forbidden","status":403}`,
			func(f *Failure) bool { return !f.Temporary && f.Message == "X refused a duplicate post" }},
		{"rate limit", 429, map[string]string{"x-rate-limit-reset": strconv.FormatInt(bNow.Add(90*time.Second).Unix(), 10)}, `{"title":"Too Many Requests"}`,
			func(f *Failure) bool { return f.Temporary && f.RetryAfter == 90*time.Second }},
		{"expired", 401, nil, `{"title":"Unauthorized","detail":"token ` + xTok + `"}`, func(f *Failure) bool { return f.Expired }},
		{"credits", 402, nil, `{"title":"Payment Required"}`, func(f *Failure) bool { return !f.Temporary && f.Code == "credits" }},
		{"bad", 400, nil, `{"title":"Invalid Request"}`, func(f *Failure) bool { return !f.Temporary && !f.Expired }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x, _, _ := newXFake(t, func(w http.ResponseWriter, r *http.Request) bool {
				for k, v := range tc.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
				return true
			})
			_, err := x.Publish(context.Background(), Request{Credentials: Credentials{AccessToken: xTok}, Variant: model.Variant{Parts: []model.Part{{Text: "hi"}}}})
			if f := bFailure(t, err); !tc.check(f) {
				t.Errorf("failure %+v", f)
			}
			bNoSecret(t, err, xTok)
		})
	}
}

func TestXCost(t *testing.T) {
	v := model.Variant{Parts: []model.Part{{Text: "a"}, {Text: "b https://x.io/a"}}}
	if c := model.XCost(v); math.Abs(c-0.215) > 1e-9 {
		t.Errorf("cost %v", c)
	}
}
