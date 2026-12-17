package content

import (
	"context"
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

const liToken = "li-access-token-secret"

// liFake is LinkedIn's API: it checks the headers every REST call must
// carry and records the calls.
type liFake struct {
	t     *testing.T
	srv   *httptest.Server
	mu    sync.Mutex
	calls []string
	h     func(w http.ResponseWriter, r *http.Request) bool
}

func newLIFake(t *testing.T, h func(w http.ResponseWriter, r *http.Request) bool) *liFake {
	f := &liFake{t: t, h: h}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path)
		f.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/rest/") {
			bHeader(t, r, "Linkedin-Version", "202611")
			bHeader(t, r, "X-Restli-Protocol-Version", "2.0.0")
		}
		if r.URL.Path != "/oauth/v2/accessToken" {
			bHeader(t, r, "Authorization", "Bearer "+liToken)
		}
		if !f.h(w, r) {
			t.Errorf("unexpected call %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *liFake) conn() *LinkedIn {
	return NewLinkedIn(LinkedInConfig{ClientID: "li-client", ClientSecret: "li-secret-value", AuthURL: f.srv.URL + "/oauth/v2", APIURL: f.srv.URL, Now: bClock})
}

func (f *liFake) count(call string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == call {
			n++
		}
	}
	return n
}

func liRequest(dest model.Destination, v model.Variant, media bMedia, steps bSteps) Request {
	v.Destination = dest
	author := "urn:li:person:abc"
	if dest == model.DestLinkedInPage {
		author = "urn:li:organization:42"
	}
	v.Result.Steps = map[string]string{}
	for k, x := range steps {
		v.Result.Steps[k] = x
	}
	return Request{Account: model.Account{Destination: dest, RemoteID: author}, Credentials: Credentials{AccessToken: liToken},
		Variant: v, Media: media, Checkpoint: steps.save}
}

func TestLinkedInAuthURL(t *testing.T) {
	l := NewLinkedIn(LinkedInConfig{ClientID: "cid", ClientSecret: "s"})
	for _, tc := range []struct {
		instance, scope string
	}{
		{"", "openid profile w_member_social"},
		{"page", "openid profile w_member_social w_organization_social r_organization_admin"},
	} {
		u, err := l.AuthURL(context.Background(), "st", "https://app/cb", "", tc.instance)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := url.Parse(u)
		if p.Host != "www.linkedin.com" || p.Path != "/oauth/v2/authorization" {
			t.Errorf("auth URL %s", u)
		}
		q := p.Query()
		for k, want := range map[string]string{"response_type": "code", "client_id": "cid", "redirect_uri": "https://app/cb", "state": "st", "scope": tc.scope} {
			if q.Get(k) != want {
				t.Errorf("%s = %q, want %q", k, q.Get(k), want)
			}
		}
	}
	if _, err := NewLinkedIn(LinkedInConfig{}).AuthURL(context.Background(), "s", "r", "", ""); err == nil {
		t.Error("an unconfigured app must refuse")
	}
}

func liTokenHandler(t *testing.T, w http.ResponseWriter, r *http.Request, want url.Values) {
	t.Helper()
	bHeader(t, r, "Content-Type", "application/x-www-form-urlencoded")
	_ = r.ParseForm()
	for k := range want {
		if r.PostForm.Get(k) != want.Get(k) {
			t.Errorf("token form %s = %q, want %q", k, r.PostForm.Get(k), want.Get(k))
		}
	}
	bReply(w, 200, map[string]any{"access_token": liToken, "expires_in": 5184000, "refresh_token": "li-refresh-new", "refresh_token_expires_in": 31536000, "scope": "openid,profile,w_member_social"})
}

func TestLinkedInExchangeProfileAndPage(t *testing.T) {
	f := newLIFake(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.Path {
		case "POST /oauth/v2/accessToken":
			liTokenHandler(t, w, r, url.Values{"grant_type": {"authorization_code"}, "code": {"the-code"}, "redirect_uri": {"https://app/cb"},
				"client_id": {"li-client"}, "client_secret": {"li-secret-value"}})
		case "GET /v2/userinfo":
			bReply(w, 200, map[string]any{"sub": "abc", "name": "Timur Tukaev"})
		case "GET /rest/organizationAcls":
			q := r.URL.Query()
			if q.Get("q") != "roleAssignee" || q.Get("role") != "ADMINISTRATOR" || q.Get("state") != "APPROVED" {
				t.Errorf("acls query %s", r.URL.RawQuery)
			}
			bReply(w, 200, map[string]any{"elements": []any{
				map[string]any{"organization": "urn:li:organization:7", "role": "ADMINISTRATOR"},
				map[string]any{"organization": "urn:li:organization:42", "role": "ADMINISTRATOR"},
			}})
		case "GET /rest/organizations/42":
			bReply(w, 200, map[string]any{"localizedName": "Ænix", "vanityName": "aenix"})
		default:
			return false
		}
		return true
	})
	l := f.conn()
	c, id, err := l.Exchange(context.Background(), "the-code", "https://app/cb", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if id.RemoteID != "urn:li:person:abc" || id.Name != "Timur Tukaev" {
		t.Errorf("profile identity %+v", id)
	}
	if c.AccessToken != liToken || c.RefreshToken != "li-refresh-new" || !c.ExpiresAt.Equal(bNow.Add(60*24*time.Hour)) ||
		!c.RefreshExpiresAt.Equal(bNow.Add(365*24*time.Hour)) {
		t.Errorf("credentials %+v", c)
	}
	_, id, err = l.Exchange(context.Background(), "the-code", "https://app/cb", "", "urn:li:organization:42")
	if err != nil {
		t.Fatal(err)
	}
	if id.RemoteID != "urn:li:organization:42" || id.Name != "Ænix" || id.URL != "https://www.linkedin.com/company/aenix/" {
		t.Errorf("page identity %+v", id)
	}
	if _, _, err := l.Exchange(context.Background(), "the-code", "https://app/cb", "", "999"); err == nil {
		t.Error("a page the member does not administer must be refused")
	}
}

func TestLinkedInRefresh(t *testing.T) {
	f := newLIFake(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/oauth/v2/accessToken" {
			return false
		}
		liTokenHandler(t, w, r, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"li-refresh-old"}, "client_id": {"li-client"}, "client_secret": {"li-secret-value"}})
		return true
	})
	c, err := f.conn().Refresh(context.Background(), model.Account{}, Credentials{AccessToken: "old", RefreshToken: "li-refresh-old"})
	if err != nil {
		t.Fatal(err)
	}
	if c.AccessToken != liToken || c.RefreshToken != "li-refresh-new" {
		t.Errorf("refreshed %+v", c)
	}
	_, err = f.conn().Refresh(context.Background(), model.Account{}, Credentials{AccessToken: "old"})
	if fl := bFailure(t, err); !fl.Expired {
		t.Error("without a refresh token the account must be reconnected")
	}
}

func TestLinkedInTextPostWithFirstComment(t *testing.T) {
	var comments int
	f := newLIFake(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.EscapedPath() {
		case "POST /rest/posts":
			bHeader(t, r, "Content-Type", "application/json")
			bEqualJSON(t, "post", bBody(t, r), `{
				"author": "urn:li:organization:42",
				"commentary": "Cozystack 1.0 \\(finally\\) is out \\@ #KubeCon",
				"visibility": "PUBLIC",
				"distribution": {"feedDistribution": "MAIN_FEED", "targetEntities": [], "thirdPartyDistributionChannels": []},
				"lifecycleState": "PUBLISHED",
				"isReshareDisabledByAuthor": false}`)
			w.Header().Set("x-restli-id", "urn:li:share:7001")
			w.WriteHeader(http.StatusCreated)
		case "POST /rest/socialActions/urn%3Ali%3Ashare%3A7001/comments":
			comments++
			bEqualJSON(t, "comment", bBody(t, r), `{"actor": "urn:li:organization:42", "object": "urn:li:share:7001", "message": {"text": "Read it: https://cozystack.io/blog/x"}}`)
			w.Header().Set("x-restli-id", "urn:li:comment:(urn:li:share:7001,1)")
			w.WriteHeader(http.StatusCreated)
		default:
			return false
		}
		return true
	})
	steps := bSteps{}
	v := model.Variant{Parts: []model.Part{{Text: "Cozystack 1.0 (finally) is out @ #KubeCon"}}, FirstComment: "Read it: https://cozystack.io/blog/x"}
	p, err := f.conn().Publish(context.Background(), liRequest(model.DestLinkedInPage, v, nil, steps))
	if err != nil {
		t.Fatal(err)
	}
	if p.RemoteID != "urn:li:share:7001" || p.URL != "https://www.linkedin.com/feed/update/urn:li:share:7001/" {
		t.Errorf("published %+v", p)
	}
	if steps["post"] != "urn:li:share:7001" || steps["comment"] == "" {
		t.Errorf("checkpoints %v", steps)
	}
	// A retry after the comment failed posts only the comment.
	delete(steps, "comment")
	if _, err := f.conn().Publish(context.Background(), liRequest(model.DestLinkedInPage, v, nil, steps)); err != nil {
		t.Fatal(err)
	}
	if n := f.count("POST /rest/posts"); n != 1 {
		t.Errorf("the post was created %d times", n)
	}
	if comments != 2 {
		t.Errorf("comments %d", comments)
	}
}

func TestLinkedInImageAndMultiImage(t *testing.T) {
	media := bMedia{"sha1": []byte("PNG-one"), "sha2": []byte("PNG-two")}
	n := 0
	f := newLIFake(t, nil)
	f.h = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.Path {
		case "POST /rest/images":
			if r.URL.Query().Get("action") != "initializeUpload" {
				t.Errorf("images query %s", r.URL.RawQuery)
			}
			bEqualJSON(t, "initializeUpload", bBody(t, r), `{"initializeUploadRequest": {"owner": "urn:li:person:abc"}}`)
			n++
			bReply(w, 200, map[string]any{"value": map[string]any{"uploadUrl": f.srv.URL + "/upload/img" + string(rune('0'+n)), "image": "urn:li:image:I" + string(rune('0'+n))}})
		case "PUT /upload/img1", "PUT /upload/img2":
			raw, _ := io.ReadAll(r.Body)
			want := map[string]string{"/upload/img1": "PNG-one", "/upload/img2": "PNG-two"}[r.URL.Path]
			if string(raw) != want {
				t.Errorf("%s got %q", r.URL.Path, raw)
			}
			w.WriteHeader(http.StatusCreated)
		case "POST /rest/posts":
			body := bBody(t, r)
			if n == 1 {
				bEqualJSON(t, "image content", body["content"].(map[string]any), `{"media": {"id": "urn:li:image:I1", "altText": "the dashboard"}}`)
			} else {
				bEqualJSON(t, "multi-image content", body["content"].(map[string]any),
					`{"multiImage": {"images": [{"id": "urn:li:image:I1", "altText": "one"}, {"id": "urn:li:image:I2", "altText": "two"}]}}`)
			}
			w.Header().Set("x-restli-id", "urn:li:share:1")
			w.WriteHeader(http.StatusCreated)
		default:
			return false
		}
		return true
	}
	steps := bSteps{}
	v := model.Variant{Parts: []model.Part{{Text: "One image", Media: []model.Media{{SHA: "sha1", Type: "image/png", Alt: "the dashboard"}}}}}
	if _, err := f.conn().Publish(context.Background(), liRequest(model.DestLinkedInProfile, v, media, steps)); err != nil {
		t.Fatal(err)
	}
	if steps["media:sha1"] != "urn:li:image:I1" {
		t.Errorf("image checkpoint %v", steps)
	}
	n = 0
	v = model.Variant{Parts: []model.Part{{Text: "Two", Media: []model.Media{{SHA: "sha1", Type: "image/png", Alt: "one"}, {SHA: "sha2", Type: "image/png", Alt: "two"}}}}}
	if _, err := f.conn().Publish(context.Background(), liRequest(model.DestLinkedInProfile, v, media, bSteps{})); err != nil {
		t.Fatal(err)
	}
}

func TestLinkedInVideoInParts(t *testing.T) {
	data := []byte(strings.Repeat("v", 10))
	media := bMedia{"vid": data}
	f := newLIFake(t, nil)
	var parts []string
	f.h = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.Path {
		case "POST /rest/videos":
			switch r.URL.Query().Get("action") {
			case "initializeUpload":
				bEqualJSON(t, "video init", bBody(t, r), `{"initializeUploadRequest": {"owner": "urn:li:organization:42", "fileSizeBytes": 10, "uploadCaptions": false, "uploadThumbnail": false}}`)
				bReply(w, 200, map[string]any{"value": map[string]any{"video": "urn:li:video:V1", "uploadToken": "tok", "uploadInstructions": []any{
					map[string]any{"uploadUrl": f.srv.URL + "/vpart/1", "firstByte": 0, "lastByte": 5},
					map[string]any{"uploadUrl": f.srv.URL + "/vpart/2", "firstByte": 6, "lastByte": 9},
				}}})
			case "finalizeUpload":
				bEqualJSON(t, "finalize", bBody(t, r), `{"finalizeUploadRequest": {"video": "urn:li:video:V1", "uploadToken": "tok", "uploadedPartIds": ["etag-1", "etag-2"]}}`)
				w.WriteHeader(200)
			default:
				t.Errorf("videos action %s", r.URL.RawQuery)
			}
		case "PUT /vpart/1", "PUT /vpart/2":
			raw, _ := io.ReadAll(r.Body)
			parts = append(parts, string(raw))
			w.Header().Set("ETag", "etag-"+r.URL.Path[len("/vpart/"):])
			w.WriteHeader(200)
		case "POST /rest/posts":
			bEqualJSON(t, "video content", bBody(t, r)["content"].(map[string]any), `{"media": {"title": "Demo", "id": "urn:li:video:V1"}}`)
			w.Header().Set("x-restli-id", "urn:li:ugcPost:9")
			w.WriteHeader(http.StatusCreated)
		default:
			return false
		}
		return true
	}
	v := model.Variant{Title: "Demo", Parts: []model.Part{{Text: "Watch", Media: []model.Media{{SHA: "vid", Type: "video/mp4"}}}}}
	if _, err := f.conn().Publish(context.Background(), liRequest(model.DestLinkedInPage, v, media, bSteps{})); err != nil {
		t.Fatal(err)
	}
	if strings.Join(parts, "|") != "vvvvvv|vvvv" {
		t.Errorf("parts %v", parts)
	}
}

func TestLinkedInDocumentAndArticleCard(t *testing.T) {
	media := bMedia{"pdf": []byte("%PDF"), "thumb": []byte("JPG")}
	f := newLIFake(t, nil)
	f.h = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.Method + " " + r.URL.Path {
		case "POST /rest/documents":
			bEqualJSON(t, "document init", bBody(t, r), `{"initializeUploadRequest": {"owner": "urn:li:person:abc"}}`)
			bReply(w, 200, map[string]any{"value": map[string]any{"uploadUrl": f.srv.URL + "/up/doc", "document": "urn:li:document:D1"}})
		case "POST /rest/images":
			bReply(w, 200, map[string]any{"value": map[string]any{"uploadUrl": f.srv.URL + "/up/img", "image": "urn:li:image:T1"}})
		case "PUT /up/doc", "PUT /up/img":
			w.WriteHeader(201)
		case "POST /rest/posts":
			c := bBody(t, r)["content"].(map[string]any)
			if _, ok := c["article"]; ok {
				bEqualJSON(t, "article", c, `{"article": {"source": "https://aenix.io/blog/x/", "title": "X", "description": "About X", "thumbnail": "urn:li:image:T1"}}`)
			} else {
				bEqualJSON(t, "document", c, `{"media": {"title": "Slides", "id": "urn:li:document:D1"}}`)
			}
			w.Header().Set("x-restli-id", "urn:li:share:2")
			w.WriteHeader(201)
		default:
			return false
		}
		return true
	}
	v := model.Variant{Fields: map[string]string{"content": "document", "document_title": "Slides"}, Parts: []model.Part{{Text: "Deck", Media: []model.Media{{SHA: "pdf", Type: "application/pdf"}}}}}
	if _, err := f.conn().Publish(context.Background(), liRequest(model.DestLinkedInProfile, v, media, bSteps{})); err != nil {
		t.Fatal(err)
	}
	v = model.Variant{Fields: map[string]string{"content": "article", "article_url": "https://aenix.io/blog/x/", "article_title": "X", "article_description": "About X"},
		Parts: []model.Part{{Text: "New post", Media: []model.Media{{SHA: "thumb", Type: "image/jpeg"}}}}}
	if _, err := f.conn().Publish(context.Background(), liRequest(model.DestLinkedInProfile, v, media, bSteps{})); err != nil {
		t.Fatal(err)
	}
}

func TestLinkedInFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		header map[string]string
		body   string
		check  func(*Failure) bool
	}{
		{"rate limit", 429, map[string]string{"Retry-After": "120"}, `{"message":"Too many requests"}`, func(f *Failure) bool { return f.Temporary && f.RetryAfter == 2*time.Minute }},
		{"expired", 401, nil, `{"message":"Expired token ` + liToken + `"}`, func(f *Failure) bool { return f.Expired && !f.Temporary }},
		{"too long", 422, nil, `{"message":"ERROR :: /commentary :: FIELD_LENGTH_TOO_LONG"}`, func(f *Failure) bool {
			return !f.Temporary && !f.Expired && f.Code == "FIELD_LENGTH_TOO_LONG" && strings.Contains(f.Message, "longer than LinkedIn allows")
		}},
		{"bad request", 400, nil, `{"message":"Invalid author"}`, func(f *Failure) bool { return !f.Temporary && !f.Expired }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLIFake(t, func(w http.ResponseWriter, r *http.Request) bool {
				for k, v := range tc.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
				return true
			})
			v := model.Variant{Parts: []model.Part{{Text: "hi"}}}
			_, err := f.conn().Publish(context.Background(), liRequest(model.DestLinkedInProfile, v, nil, bSteps{}))
			if fl := bFailure(t, err); !tc.check(fl) {
				t.Errorf("failure %+v", fl)
			}
			bNoSecret(t, err, liToken)
		})
	}
}
