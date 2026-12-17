package content

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	model "github.com/aenix-io/aemarket/pkg/content"
)

func bsJWT(exp int64) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"ES256K"}`))
	p := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, exp)))
	return h + "." + p + ".sig"
}

func TestBlueskyConnectAndRefresh(t *testing.T) {
	access := bsJWT(fcNow.Add(2 * 3600e9).Unix())
	var refreshFails atomic.Bool
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		switch r.URL.Path {
		case "/xrpc/com.atproto.server.createSession":
			var in map[string]string
			_ = json.Unmarshal(body, &in)
			if in["password"] != "app-pass-1234" {
				fcJSON(w, 401, map[string]string{"error": "AuthenticationRequired", "message": "Invalid identifier or password"})
				return
			}
			fcJSON(w, 200, map[string]string{"did": "did:plc:abc", "handle": "tym.bsky.social", "accessJwt": access, "refreshJwt": "refresh-1"})
		case "/xrpc/com.atproto.server.refreshSession":
			if refreshFails.Load() {
				fcJSON(w, 400, map[string]string{"error": "ExpiredToken", "message": "Token has expired"})
				return
			}
			fcJSON(w, 200, map[string]string{"did": "did:plc:abc", "handle": "tym.bsky.social", "accessJwt": "access-2", "refreshJwt": "refresh-2"})
		}
	})
	b := NewBluesky(BlueskyConfig{Service: f.srv.URL, Now: fcClock})
	cr, id, err := b.Connect(context.Background(), map[string]string{"handle": "@tym.bsky.social", "app_password": "app-pass-1234"})
	if err != nil {
		t.Fatal(err)
	}
	if in := f.one(t, "POST", "/xrpc/com.atproto.server.createSession").json(t); in["identifier"] != "tym.bsky.social" || in["password"] != "app-pass-1234" {
		t.Fatalf("createSession %v", in)
	}
	if cr.AccessToken != access || cr.RefreshToken != "refresh-1" || cr.Value("did") != "did:plc:abc" || !cr.ExpiresAt.Equal(fcNow.Add(2*3600e9)) || !cr.RefreshExpiresAt.IsZero() {
		t.Fatalf("credentials %+v", cr)
	}
	if id.RemoteID != "did:plc:abc" || id.Handle != "@tym.bsky.social" || id.URL != "https://bsky.app/profile/tym.bsky.social" {
		t.Fatalf("identity %+v", id)
	}
	cr2, err := b.Refresh(context.Background(), model.Account{}, cr)
	if err != nil || cr2.AccessToken != "access-2" || cr2.RefreshToken != "refresh-2" {
		t.Fatalf("refresh %+v %v", cr2, err)
	}
	fcEq(t, "refresh auth", f.one(t, "POST", "/xrpc/com.atproto.server.refreshSession").Header.Get("Authorization"), "Bearer refresh-1")
	// A refresh token that is no longer accepted falls back to the app password.
	refreshFails.Store(true)
	cr3, err := b.Refresh(context.Background(), model.Account{}, cr2)
	if err != nil || cr3.RefreshToken != "refresh-1" {
		t.Fatalf("fallback %+v %v", cr3, err)
	}
	// A revoked app password needs the owner.
	cr3.Values["app_password"] = "revoked-pass-9"
	_, err = b.Refresh(context.Background(), model.Account{}, cr3)
	if fl := fcFail(t, err); !fl.Expired {
		t.Fatalf("revoked: %+v", fl)
	}
	fcNoSecret(t, err, "revoked-pass-9")
}

func TestBlueskyThreadFacetsImagesCardAndComment(t *testing.T) {
	var posts atomic.Int32
	expireOnce := atomic.Bool{}
	expireOnce.Store(true)
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		switch r.URL.Path {
		case "/xrpc/com.atproto.repo.uploadBlob":
			if expireOnce.Swap(false) {
				fcJSON(w, 400, map[string]string{"error": "ExpiredToken", "message": "Token has expired"})
				return
			}
			fcJSON(w, 200, map[string]any{"blob": map[string]any{"$type": "blob", "ref": map[string]string{"$link": "bafyimg"}, "mimeType": r.Header.Get("Content-Type"), "size": len(body)}})
		case "/xrpc/com.atproto.server.refreshSession":
			fcJSON(w, 200, map[string]string{"did": "did:plc:abc", "handle": "tym.bsky.social", "accessJwt": "access-2", "refreshJwt": "refresh-2"})
		case "/xrpc/com.atproto.identity.resolveHandle":
			if r.URL.Query().Get("handle") == "kvaps.bsky.social" {
				fcJSON(w, 200, map[string]string{"did": "did:plc:kvaps"})
				return
			}
			fcJSON(w, 400, map[string]string{"error": "InvalidRequest", "message": "Unable to resolve handle"})
		case "/xrpc/com.atproto.repo.createRecord":
			n := posts.Add(1)
			if n == 2 {
				fcJSON(w, 502, map[string]string{"error": "UpstreamFailure"})
				return
			}
			fcJSON(w, 200, map[string]string{"uri": fmt.Sprintf("at://did:plc:abc/app.bsky.feed.post/rk%d", n), "cid": fmt.Sprintf("cid%d", n)})
		}
	})
	b := NewBluesky(BlueskyConfig{Now: fcClock})
	media := fcMedia{files: map[string][]byte{"img": []byte("PNGDATA")}}
	text1 := "Привет @kvaps.bsky.social and @nobody.example see https://cozystack.io/blog/ #Kubernetes"
	v := model.Variant{Destination: model.DestBluesky, Lang: "ru", FirstComment: "Link in the post",
		Fields: map[string]string{"langs": "en, ru"},
		Parts:  []model.Part{{Text: text1, Media: []model.Media{{SHA: "img", Type: "image/png", Alt: "A diagram", Width: 1200, Height: 630}}}, {Text: "Second"}}}
	acct := model.Account{Handle: "@tym.bsky.social"}
	cred := Credentials{AccessToken: "access-1", RefreshToken: "refresh-1", Values: map[string]string{"service": f.srv.URL, "did": "did:plc:abc", "handle": "tym.bsky.social", "app_password": "pw-secret-77"}}
	steps := map[string]string{}
	_, err := b.Publish(context.Background(), fcReq(v, acct, cred, media, steps))
	if fl := fcFail(t, err); !fl.Temporary {
		t.Fatalf("502: %+v", fl)
	}
	fcNoSecret(t, err, "access-1", "refresh-1", "pw-secret-77")
	if steps["part:1"] != "at://did:plc:abc/app.bsky.feed.post/rk1|cid1" {
		t.Fatalf("steps %v", steps)
	}
	// The expired token was refreshed once and the upload repeated with the new one.
	ups := f.find("POST", "/xrpc/com.atproto.repo.uploadBlob")
	if len(ups) != 2 || ups[0].Header.Get("Authorization") != "Bearer access-1" || ups[1].Header.Get("Authorization") != "Bearer access-2" ||
		ups[1].Header.Get("Content-Type") != "image/png" || string(ups[1].Body) != "PNGDATA" {
		t.Fatalf("uploads %+v", ups)
	}
	p, err := b.Publish(context.Background(), fcReq(v, acct, cred, media, steps))
	if err != nil {
		t.Fatal(err)
	}
	recs := f.find("POST", "/xrpc/com.atproto.repo.createRecord")
	fcEq(t, "records", len(recs), 4)
	first := recs[0].json(t)
	if first["repo"] != "did:plc:abc" || first["collection"] != "app.bsky.feed.post" {
		t.Fatalf("createRecord %v", first)
	}
	rec := first["record"].(map[string]any)
	if rec["$type"] != "app.bsky.feed.post" || rec["text"] != text1 || rec["createdAt"] != "2026-12-17T10:00:00.000Z" || rec["reply"] != nil {
		t.Fatalf("record %v", rec)
	}
	if l := rec["langs"].([]any); len(l) != 2 || l[0] != "en" {
		t.Fatalf("langs %v", l)
	}
	facets, _ := json.Marshal(rec["facets"])
	mention := strings.Index(text1, "@kvaps")
	link := strings.Index(text1, "https://")
	tag := strings.Index(text1, "#Kubernetes")
	want := fmt.Sprintf(`[{"features":[{"$type":"app.bsky.richtext.facet#mention","did":"did:plc:kvaps"}],"index":{"byteEnd":%d,"byteStart":%d}},`+
		`{"features":[{"$type":"app.bsky.richtext.facet#link","uri":"https://cozystack.io/blog/"}],"index":{"byteEnd":%d,"byteStart":%d}},`+
		`{"features":[{"$type":"app.bsky.richtext.facet#tag","tag":"Kubernetes"}],"index":{"byteEnd":%d,"byteStart":%d}}]`,
		mention+len("@kvaps.bsky.social"), mention, link+len("https://cozystack.io/blog/"), link, tag+len("#Kubernetes"), tag)
	fcEq(t, "facets", string(facets), want)
	embed, _ := json.Marshal(rec["embed"])
	fcEq(t, "embed", string(embed), `{"$type":"app.bsky.embed.images","images":[{"alt":"A diagram","aspectRatio":{"height":630,"width":1200},"image":{"$type":"blob","mimeType":"image/png","ref":{"$link":"bafyimg"},"size":7}}]}`)
	// The second part (after the failed attempt) replies to the first; the comment too.
	second := recs[2].json(t)["record"].(map[string]any)
	reply, _ := json.Marshal(second["reply"])
	fcEq(t, "reply", string(reply), `{"parent":{"cid":"cid1","uri":"at://did:plc:abc/app.bsky.feed.post/rk1"},"root":{"cid":"cid1","uri":"at://did:plc:abc/app.bsky.feed.post/rk1"}}`)
	comment := recs[3].json(t)["record"].(map[string]any)
	if comment["text"] != "Link in the post" || comment["reply"] == nil {
		t.Fatalf("comment %v", comment)
	}
	fcEq(t, "uploads in all", len(f.find("POST", "/xrpc/com.atproto.repo.uploadBlob")), 2)
	if p.URL != "https://bsky.app/profile/tym.bsky.social/post/rk1" || p.RemoteID != "at://did:plc:abc/app.bsky.feed.post/rk1" {
		t.Fatalf("published %+v", p)
	}
}

func TestBlueskyLinkCard(t *testing.T) {
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		switch r.URL.Path {
		case "/xrpc/com.atproto.repo.uploadBlob":
			fcJSON(w, 200, map[string]any{"blob": map[string]any{"$type": "blob", "ref": map[string]string{"$link": "thumb"}, "mimeType": "image/jpeg", "size": 3}})
		case "/xrpc/com.atproto.repo.createRecord":
			fcJSON(w, 200, map[string]string{"uri": "at://did:plc:abc/app.bsky.feed.post/x1", "cid": "c"})
		}
	})
	b := NewBluesky(BlueskyConfig{Service: f.srv.URL, Now: fcClock})
	v := model.Variant{Destination: model.DestBluesky,
		Fields: map[string]string{"card_url": "https://cozystack.io/blog/a/", "card_title": "A post", "card_description": "What it is"},
		Parts:  []model.Part{{Text: "New post", Media: []model.Media{{SHA: "t", Type: "image/jpeg"}}}}}
	cred := Credentials{AccessToken: "a", Values: map[string]string{"did": "did:plc:abc", "handle": "h.bsky.social"}}
	if _, err := b.Publish(context.Background(), fcReq(v, model.Account{}, cred, fcMedia{files: map[string][]byte{"t": []byte("jpg")}}, map[string]string{})); err != nil {
		t.Fatal(err)
	}
	rec := f.one(t, "POST", "/xrpc/com.atproto.repo.createRecord").json(t)["record"].(map[string]any)
	embed, _ := json.Marshal(rec["embed"])
	fcEq(t, "card", string(embed), `{"$type":"app.bsky.embed.external","external":{"description":"What it is","thumb":{"$type":"blob","mimeType":"image/jpeg","ref":{"$link":"thumb"},"size":3},"title":"A post","uri":"https://cozystack.io/blog/a/"}}`)
	// A post refused by the PDS is permanent.
	f2 := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		fcJSON(w, 400, map[string]string{"error": "InvalidRequest", "message": "Record/text must not be longer than 300 graphemes"})
	})
	b2 := NewBluesky(BlueskyConfig{Service: f2.srv.URL})
	_, err := b2.Publish(context.Background(), fcReq(model.Variant{Destination: model.DestBluesky, Parts: []model.Part{{Text: "x"}}}, model.Account{}, Credentials{AccessToken: "a", Values: map[string]string{"did": "d"}}, fcMedia{}, map[string]string{}))
	if fl := fcFail(t, err); fl.Temporary || fl.Expired || fl.Code != "InvalidRequest" || !strings.Contains(fl.Message, "300 graphemes") {
		t.Fatalf("400: %+v", fl)
	}
}
