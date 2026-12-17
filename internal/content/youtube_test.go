package content

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

const ytTok = "yt-access-token-secret"

// ytFake is the Data API with a resumable session that keeps what it got.
type ytFake struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	got      []byte
	total    int64
	ranges   []string
	sessions int
	polls    int
	thumb    []byte
	captions []string
	playlist string
	// keepShort makes the session keep only the first n bytes of the next
	// chunk.
	keepShort int
	other     func(w http.ResponseWriter, r *http.Request) bool
}

func newYTFake(t *testing.T) *ytFake {
	f := &ytFake{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *ytFake) conn() *YouTube {
	return NewYouTube(YouTubeConfig{ClientID: "yt-client", ClientSecret: "yt-secret-value", TokenURL: f.srv.URL + "/token", APIURL: f.srv.URL,
		ChunkSize: 256 * 1024, Now: bClock, Sleep: func(context.Context, time.Duration) error { return nil }})
}

func (f *ytFake) serve(w http.ResponseWriter, r *http.Request) {
	t := f.t
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.other != nil && f.other(w, r) {
		return
	}
	if r.URL.Path != "/token" {
		bHeader(t, r, "Authorization", "Bearer "+ytTok)
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /upload/youtube/v3/videos":
		q := r.URL.Query()
		if q.Get("uploadType") != "resumable" || q.Get("part") != "snippet,status" {
			t.Errorf("insert query %s", r.URL.RawQuery)
		}
		bHeader(t, r, "Content-Type", "application/json; charset=UTF-8")
		bHeader(t, r, "X-Upload-Content-Type", "video/mp4")
		f.total, _ = strconv.ParseInt(r.Header.Get("X-Upload-Content-Length"), 10, 64)
		bEqualJSON(t, "video resource", bBody(t, r), `{
			"snippet": {"title": "Cozystack in 10 minutes", "description": "How it works\n\n00:00 Intro\n01:30 Install\n12:05 Done",
				"tags": ["kubernetes", "cozystack"], "categoryId": "28", "defaultLanguage": "en", "defaultAudioLanguage": "en"},
			"status": {"privacyStatus": "private", "publishAt": "2026-12-20T10:00:00Z", "selfDeclaredMadeForKids": false, "containsSyntheticMedia": true}}`)
		f.sessions++
		w.Header().Set("Location", f.srv.URL+"/session/1")
		w.WriteHeader(200)
	case "PUT /session/1":
		cr := r.Header.Get("Content-Range")
		f.ranges = append(f.ranges, cr)
		raw, _ := io.ReadAll(r.Body)
		if strings.HasPrefix(cr, "bytes */") {
			if len(raw) != 0 {
				t.Error("a status query carries no bytes")
			}
		} else {
			var a, b, total int64
			if _, err := fmt.Sscanf(cr, "bytes %d-%d/%d", &a, &b, &total); err != nil {
				t.Fatalf("Content-Range %q", cr)
			}
			if a != int64(len(f.got)) || b-a+1 != int64(len(raw)) || total != f.total {
				t.Errorf("chunk %q with %d bytes after %d", cr, len(raw), len(f.got))
			}
			if b != total-1 && len(raw)%(256*1024) != 0 {
				t.Errorf("a middle chunk of %d bytes is not a multiple of 256 KiB", len(raw))
			}
			if f.keepShort > 0 {
				raw = raw[:f.keepShort]
				f.keepShort = 0
			}
			f.got = append(f.got, raw...)
		}
		if int64(len(f.got)) == f.total {
			bReply(w, 200, map[string]any{"id": "VID1", "kind": "youtube#video"})
			return
		}
		if len(f.got) > 0 {
			w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(f.got)-1))
		}
		w.WriteHeader(http.StatusPermanentRedirect)
	case "GET /youtube/v3/videos":
		if q := r.URL.Query(); q.Get("part") != "processingDetails,status" || q.Get("id") != "VID1" {
			t.Errorf("videos.list %s", r.URL.RawQuery)
		}
		f.polls++
		st := "processing"
		if f.polls > 1 {
			st = "succeeded"
		}
		bReply(w, 200, map[string]any{"items": []any{map[string]any{"id": "VID1", "processingDetails": map[string]any{"processingStatus": st}}}})
	case "POST /upload/youtube/v3/thumbnails/set":
		if q := r.URL.Query(); q.Get("videoId") != "VID1" {
			t.Errorf("thumbnail query %s", r.URL.RawQuery)
		}
		bHeader(t, r, "Content-Type", "image/png")
		f.thumb, _ = io.ReadAll(r.Body)
		bReply(w, 200, map[string]any{"items": []any{}})
	case "POST /upload/youtube/v3/captions":
		if q := r.URL.Query(); q.Get("uploadType") != "multipart" || q.Get("part") != "snippet" {
			t.Errorf("captions query %s", r.URL.RawQuery)
		}
		mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "multipart/related" {
			t.Fatalf("captions content type %q", r.Header.Get("Content-Type"))
		}
		mr := multipart.NewReader(r.Body, params["boundary"])
		p1, _ := mr.NextPart()
		if p1.Header.Get("Content-Type") != "application/json; charset=UTF-8" {
			t.Errorf("metadata part type %q", p1.Header.Get("Content-Type"))
		}
		var meta map[string]any
		_ = json.NewDecoder(p1).Decode(&meta)
		p2, _ := mr.NextPart()
		body, _ := io.ReadAll(p2)
		sn := meta["snippet"].(map[string]any)
		f.captions = append(f.captions, fmt.Sprintf("%s|%s|%s|%v|%s|%s", sn["videoId"], sn["language"], sn["name"], sn["isDraft"], p2.Header.Get("Content-Type"), body))
		bReply(w, 200, map[string]any{"id": "CAP-" + sn["language"].(string)})
	case "POST /youtube/v3/playlistItems":
		if r.URL.Query().Get("part") != "snippet" {
			t.Errorf("playlist query %s", r.URL.RawQuery)
		}
		bEqualJSON(t, "playlist item", bBody(t, r), `{"snippet": {"playlistId": "PL1", "resourceId": {"kind": "youtube#video", "videoId": "VID1"}}}`)
		f.playlist = "PL1"
		bReply(w, 200, map[string]any{"id": "PLI1"})
	default:
		t.Errorf("unexpected call %s %s", r.Method, r.URL)
		w.WriteHeader(404)
	}
}

func ytVideo(size int) (model.Video, bMedia) {
	data := bytes.Repeat([]byte("0123456789abcdef"), size/16+1)[:size]
	media := bMedia{"file": data, "thumb": []byte("PNG"), "en": []byte("1\n00:00:00,000 --> 00:00:01,000\nHi\n"), "ru": []byte("WEBVTT")}
	v := model.Video{File: model.Media{SHA: "file", Type: "video/mp4", Size: int64(size)}, Title: "Cozystack in 10 minutes", Description: "How it works",
		Chapters: []model.Chapter{{At: "0:00", Title: "Intro"}, {At: "1:30", Title: "Install"}, {At: "12:05", Title: "Done"}},
		Tags:     []string{"kubernetes", "cozystack"}, Lang: "en", Privacy: "public", PublishAt: "2026-12-20T10:00:00Z", Synthetic: true,
		Thumbnail: &model.Media{SHA: "thumb", Type: "image/png"},
		Captions:  []model.Caption{{Lang: "en", SHA: "en", Type: "application/x-subrip"}, {Lang: "ru", Name: "Русский", SHA: "ru", Type: "text/vtt"}},
		Playlist:  "PL1"}
	return v, media
}

func ytReq(v *model.Video, media bMedia, steps bSteps) Request {
	vr := model.Variant{Destination: model.DestYouTube, Result: model.Result{Steps: map[string]string{}}}
	for k, x := range steps {
		vr.Result.Steps[k] = x
	}
	return Request{Credentials: Credentials{AccessToken: ytTok}, Variant: vr, Video: v, Media: media, Checkpoint: steps.save}
}

func TestYouTubeAuthURL(t *testing.T) {
	u, err := NewYouTube(YouTubeConfig{ClientID: "cid"}).AuthURL(context.Background(), "st", "https://app/cb", "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := url.Parse(u)
	if p.Host != "accounts.google.com" || p.Path != "/o/oauth2/v2/auth" {
		t.Errorf("auth %s", u)
	}
	q := p.Query()
	for k, want := range map[string]string{"client_id": "cid", "redirect_uri": "https://app/cb", "response_type": "code", "access_type": "offline", "prompt": "consent", "state": "st",
		"scope": "https://www.googleapis.com/auth/youtube.upload https://www.googleapis.com/auth/youtube.force-ssl"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
}

func TestYouTubeExchangeAndRefresh(t *testing.T) {
	f := newYTFake(t)
	f.other = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.Path {
		case "POST /token":
			_ = r.ParseForm()
			fm := r.PostForm
			if fm.Get("client_id") != "yt-client" || fm.Get("client_secret") != "yt-secret-value" {
				t.Errorf("client %v", fm)
			}
			switch fm.Get("grant_type") {
			case "authorization_code":
				if fm.Get("code") != "the-code" || fm.Get("redirect_uri") != "https://app/cb" {
					t.Errorf("exchange %v", fm)
				}
				bReply(w, 200, map[string]any{"access_token": ytTok, "refresh_token": "yt-refresh", "expires_in": 3599, "scope": "https://www.googleapis.com/auth/youtube.upload"})
			case "refresh_token":
				if fm.Get("refresh_token") != "yt-refresh" {
					t.Errorf("refresh %v", fm)
				}
				bReply(w, 200, map[string]any{"access_token": ytTok, "expires_in": 3599})
			}
			return true
		case "GET /youtube/v3/channels":
			bHeader(t, r, "Authorization", "Bearer "+ytTok)
			if q := r.URL.Query(); q.Get("part") != "snippet" || q.Get("mine") != "true" {
				t.Errorf("channels %s", r.URL.RawQuery)
			}
			bReply(w, 200, map[string]any{"items": []any{map[string]any{"id": "UC1", "snippet": map[string]any{"title": "Cozystack", "customUrl": "@cozystack"}}}})
			return true
		}
		return false
	}
	y := f.conn()
	c, id, err := y.Exchange(context.Background(), "the-code", "https://app/cb", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if id.RemoteID != "UC1" || id.URL != "https://www.youtube.com/@cozystack" || c.RefreshToken != "yt-refresh" || !c.ExpiresAt.Equal(bNow.Add(3599*time.Second)) {
		t.Errorf("credentials %+v identity %+v", c, id)
	}
	c, err = y.Refresh(context.Background(), model.Account{}, c)
	if err != nil || c.RefreshToken != "yt-refresh" {
		t.Errorf("refresh kept the refresh token: %+v %v", c, err)
	}
}

func TestYouTubeFullUpload(t *testing.T) {
	f := newYTFake(t)
	v, media := ytVideo(600 * 1024)
	steps := bSteps{}
	p, err := f.conn().Publish(context.Background(), ytReq(&v, media, steps))
	if err != nil {
		t.Fatal(err)
	}
	if p.RemoteID != "VID1" || p.URL != "https://www.youtube.com/watch?v=VID1" {
		t.Errorf("published %+v", p)
	}
	if !bytes.Equal(f.got, media["file"]) {
		t.Error("the uploaded bytes differ from the file")
	}
	want := []string{"bytes 0-262143/614400", "bytes 262144-524287/614400", "bytes 524288-614399/614400"}
	if strings.Join(f.ranges, ",") != strings.Join(want, ",") {
		t.Errorf("ranges %v", f.ranges)
	}
	if f.polls != 2 || string(f.thumb) != "PNG" || f.playlist != "PL1" {
		t.Errorf("polls %d thumb %q playlist %q", f.polls, f.thumb, f.playlist)
	}
	wantCaps := []string{"VID1|en|en|false|application/x-subrip|" + string(media["en"]), "VID1|ru|Русский|false|text/vtt|WEBVTT"}
	if strings.Join(f.captions, "\n") != strings.Join(wantCaps, "\n") {
		t.Errorf("captions %q", f.captions)
	}
	for _, k := range []string{"upload_session", "video", "thumbnail", "caption:en", "caption:ru", "playlist"} {
		if steps[k] == "" {
			t.Errorf("no checkpoint %s in %v", k, steps)
		}
	}
}

func TestYouTubeResumesSession(t *testing.T) {
	f := newYTFake(t)
	v, media := ytVideo(600 * 1024)
	v.Thumbnail, v.Captions, v.Playlist = nil, nil, ""
	// An earlier attempt opened the session and sent the first chunk.
	f.total = 600 * 1024
	f.got = append([]byte(nil), media["file"][:256*1024]...)
	steps := bSteps{"upload_session": f.srv.URL + "/session/1"}
	if _, err := f.conn().Publish(context.Background(), ytReq(&v, media, steps)); err != nil {
		t.Fatal(err)
	}
	if f.sessions != 0 {
		t.Error("a new session was opened instead of resuming")
	}
	if f.ranges[0] != "bytes */614400" || f.ranges[1] != "bytes 262144-524287/614400" {
		t.Errorf("ranges %v", f.ranges)
	}
	if !bytes.Equal(f.got, media["file"]) {
		t.Error("the resumed upload differs from the file")
	}
}

func TestYouTubePartialChunkIsResent(t *testing.T) {
	f := newYTFake(t)
	v, media := ytVideo(300 * 1024)
	v.Thumbnail, v.Captions, v.Playlist = nil, nil, ""
	f.keepShort = 1000
	if _, err := f.conn().Publish(context.Background(), ytReq(&v, media, bSteps{})); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(f.got, media["file"]) {
		t.Error("the upload differs from the file after a partial chunk")
	}
	if f.ranges[1] != "bytes 1000-263143/307200" {
		t.Errorf("ranges %v", f.ranges)
	}
}

func TestYouTubeVideoDoneIsNotUploadedAgain(t *testing.T) {
	f := newYTFake(t)
	v, media := ytVideo(1000)
	v.Thumbnail, v.Captions = nil, nil
	v.Shorts = true
	steps := bSteps{"video": "VID1"}
	p, err := f.conn().Publish(context.Background(), ytReq(&v, media, steps))
	if err != nil {
		t.Fatal(err)
	}
	if f.sessions != 0 || len(f.ranges) != 0 || f.playlist != "PL1" || p.URL != "https://www.youtube.com/shorts/VID1" {
		t.Errorf("sessions %d ranges %v playlist %q url %s", f.sessions, f.ranges, f.playlist, p.URL)
	}
}

func TestYouTubeFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		check  func(*Failure) bool
	}{
		{"quota", 403, `{"error":{"code":403,"message":"quota","errors":[{"reason":"quotaExceeded","domain":"youtube.quota"}]}}`, func(f *Failure) bool {
			// 10:00 UTC on 2026-12-17 is 02:00 Pacific; the quota resets
			// at 00:05 Pacific on the 18th, 22h05m later.
			return f.Temporary && f.Code == "quotaExceeded" && f.RetryAfter == 22*time.Hour+5*time.Minute
		}},
		{"upload limit", 400, `{"error":{"errors":[{"reason":"uploadLimitExceeded"}]}}`, func(f *Failure) bool { return f.Temporary && f.RetryAfter > 0 }},
		{"expired", 401, `{"error":{"errors":[{"reason":"authError"}],"message":"Invalid Credentials ` + ytTok + `"}}`, func(f *Failure) bool { return f.Expired }},
		{"bad", 400, `{"error":{"errors":[{"reason":"invalidTitle"}]}}`, func(f *Failure) bool { return !f.Temporary && !f.Expired }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newYTFake(t)
			f.other = func(w http.ResponseWriter, r *http.Request) bool {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
				return true
			}
			v, media := ytVideo(100)
			_, err := f.conn().Publish(context.Background(), ytReq(&v, media, bSteps{}))
			if fl := bFailure(t, err); !tc.check(fl) {
				t.Errorf("failure %+v", fl)
			}
			bNoSecret(t, err, ytTok)
		})
	}
}
