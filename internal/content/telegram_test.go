package content

import (
	"bytes"
	"context"
	"encoding/json"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

const tgToken = "123456:secret-bot-token"

func tgOK(w http.ResponseWriter, result any) {
	fcJSON(w, 200, map[string]any{"ok": true, "result": result})
}

// tgForm reads a multipart body into its fields and files.
func tgForm(t *testing.T, c fcCall) (map[string]string, map[string]string) {
	t.Helper()
	_, params, err := mime.ParseMediaType(c.Header.Get("Content-Type"))
	if err != nil {
		t.Fatalf("not multipart: %v", err)
	}
	mr := multipart.NewReader(bytes.NewReader(c.Body), params["boundary"])
	fields, files := map[string]string{}, map[string]string{}
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		var b bytes.Buffer
		_, _ = b.ReadFrom(p)
		if p.FileName() != "" {
			files[p.FormName()] = b.String()
		} else {
			fields[p.FormName()] = b.String()
		}
	}
	return fields, files
}

func TestTelegramConnect(t *testing.T) {
	var memberStatus = "administrator"
	var canPost = true
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		switch r.URL.Path {
		case "/bot" + tgToken + "/getMe":
			tgOK(w, map[string]any{"id": 777, "username": "aemarket_bot", "is_bot": true})
		case "/bot" + tgToken + "/getChat":
			tgOK(w, map[string]any{"id": -1001234567890, "type": "channel", "title": "Cozystack News", "username": "cozystack_news"})
		case "/bot" + tgToken + "/getChatMember":
			tgOK(w, map[string]any{"status": memberStatus, "can_post_messages": canPost})
		default:
			fcJSON(w, 401, map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"})
		}
	})
	tg := NewTelegram(TelegramConfig{BaseURL: f.srv.URL, Now: fcClock})
	cr, id, err := tg.Connect(context.Background(), map[string]string{"bot_token": tgToken, "chat_id": "cozystack_news"})
	if err != nil {
		t.Fatal(err)
	}
	if c := f.one(t, "POST", "/bot"+tgToken+"/getChat").json(t); c["chat_id"] != "@cozystack_news" {
		t.Fatalf("getChat %v", c)
	}
	if c := f.one(t, "POST", "/bot"+tgToken+"/getChatMember").json(t); c["chat_id"] != float64(-1001234567890) || c["user_id"] != float64(777) {
		t.Fatalf("getChatMember %v", c)
	}
	if cr.Values["chat_id"] != "-1001234567890" || cr.Values["bot_token"] != tgToken {
		t.Fatalf("credentials %+v", cr)
	}
	if id.RemoteID != "-1001234567890" || id.Name != "Cozystack News" || id.Handle != "@cozystack_news" || id.URL != "https://t.me/cozystack_news" {
		t.Fatalf("identity %+v", id)
	}
	canPost = false
	_, _, err = tg.Connect(context.Background(), map[string]string{"bot_token": tgToken, "chat_id": "@cozystack_news"})
	if fl := fcFail(t, err); !strings.Contains(fl.Message, "without the right to post") {
		t.Fatalf("no post right: %v", fl)
	}
	memberStatus = "member"
	_, _, err = tg.Connect(context.Background(), map[string]string{"bot_token": tgToken, "chat_id": "@cozystack_news"})
	if fl := fcFail(t, err); !strings.Contains(fl.Message, "not an administrator") {
		t.Fatalf("not admin: %v", fl)
	}
	_, _, err = tg.Connect(context.Background(), map[string]string{"bot_token": "999:wrong-token-value", "chat_id": "@x"})
	if fl := fcFail(t, err); !fl.Expired {
		t.Fatalf("bad token: %+v", fl)
	}
	fcNoSecret(t, err, "wrong-token-value")
}

func tgAccount() (model.Account, Credentials) {
	return model.Account{Handle: "@cozystack_news", RemoteID: "-1001234567890"}, Credentials{Values: map[string]string{"bot_token": tgToken, "chat_id": "-1001234567890"}}
}

func TestTelegramMessageParts(t *testing.T) {
	n := 0
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		n++
		if n == 2 {
			fcJSON(w, 429, map[string]any{"ok": false, "error_code": 429, "description": "Too Many Requests: retry after 7", "parameters": map[string]any{"retry_after": 7}})
			return
		}
		tgOK(w, map[string]any{"message_id": 100 + n, "chat": map[string]any{"id": -1001234567890}})
	})
	tg := NewTelegram(TelegramConfig{BaseURL: f.srv.URL, Now: fcClock})
	a, c := tgAccount()
	v := model.Variant{Destination: model.DestTelegram, Fields: map[string]string{"mode": "message", "parse_mode": "HTML", "link_preview": "small", "silent": "yes"},
		Parts: []model.Part{{Text: "<b>One</b>"}, {Text: "Two"}}}
	steps := map[string]string{}
	_, err := tg.Publish(context.Background(), fcReq(v, a, c, fcMedia{}, steps))
	if fl := fcFail(t, err); !fl.Temporary || fl.RetryAfter != 7*time.Second {
		t.Fatalf("429: %+v", fl)
	}
	fcNoSecret(t, err, tgToken)
	p, err := tg.Publish(context.Background(), fcReq(v, a, c, fcMedia{}, steps))
	if err != nil {
		t.Fatal(err)
	}
	calls := f.find("POST", "/bot"+tgToken+"/sendMessage")
	fcEq(t, "sendMessage calls", len(calls), 3)
	var first map[string]any
	_ = json.Unmarshal(calls[0].Body, &first)
	want := `{"chat_id":"-1001234567890","disable_notification":true,"link_preview_options":{"prefer_small_media":true},"parse_mode":"HTML","text":"\u003cb\u003eOne\u003c/b\u003e"}`
	got, _ := json.Marshal(first)
	fcEq(t, "first message", string(got), want)
	if p.RemoteID != "101" || p.URL != "https://t.me/cozystack_news/101" {
		t.Fatalf("published %+v", p)
	}
	fcEq(t, "second part", steps["part:2"], "103")
}

func TestTelegramPhotoAlbumRich(t *testing.T) {
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		if strings.HasSuffix(r.URL.Path, "/sendMediaGroup") {
			tgOK(w, []map[string]any{{"message_id": 5}, {"message_id": 6}})
			return
		}
		tgOK(w, map[string]any{"message_id": 9})
	})
	tg := NewTelegram(TelegramConfig{BaseURL: f.srv.URL, Now: fcClock})
	a := model.Account{RemoteID: "-1009"}
	c := Credentials{Values: map[string]string{"bot_token": tgToken, "chat_id": "-1009"}}
	media := fcMedia{files: map[string][]byte{"a": []byte("AAA"), "b": []byte("BBB")}}
	imgs := []model.Media{{SHA: "a", Name: "img/01.png", Type: "image/png"}, {SHA: "b", Name: "img/02.png", Type: "image/png"}}

	// Photo: the file and the caption.
	v := model.Variant{Destination: model.DestTelegram, Fields: map[string]string{"mode": "photo"}, Parts: []model.Part{{Text: "Caption", Media: imgs[:1]}}}
	p, err := tg.Publish(context.Background(), fcReq(v, a, c, media, map[string]string{}))
	if err != nil {
		t.Fatal(err)
	}
	fields, files := tgForm(t, f.one(t, "POST", "/bot"+tgToken+"/sendPhoto"))
	if fields["chat_id"] != "-1009" || fields["caption"] != "Caption" || files["photo"] != "AAA" {
		t.Fatalf("sendPhoto %v %v", fields, files)
	}
	fcEq(t, "private channel URL", p.URL, "https://t.me/c/9/9")

	// Album: attach:// names, the caption on the first item.
	v = model.Variant{Destination: model.DestTelegram, Fields: map[string]string{"mode": "album"}, Parts: []model.Part{{Text: "Two pictures", Media: imgs}}}
	if _, err := tg.Publish(context.Background(), fcReq(v, a, c, media, map[string]string{})); err != nil {
		t.Fatal(err)
	}
	fields, files = tgForm(t, f.one(t, "POST", "/bot"+tgToken+"/sendMediaGroup"))
	fcEq(t, "album media", fields["media"], `[{"caption":"Two pictures","media":"attach://file0","type":"photo"},{"media":"attach://file1","type":"photo"}]`)
	if files["file0"] != "AAA" || files["file1"] != "BBB" {
		t.Fatalf("album files %v", files)
	}

	// Rich: the article's Markdown with its images as tg://photo links.
	v = model.Variant{Destination: model.DestTelegram, Fields: map[string]string{"mode": "rich"},
		Parts: []model.Part{{Text: "# Title\n\nText ![A diagram](img/01.png \"Fig. 1\") and ![](https://x.example/y.png)", Media: imgs[:1]}}}
	if _, err := tg.Publish(context.Background(), fcReq(v, a, c, media, map[string]string{})); err != nil {
		t.Fatal(err)
	}
	fields, files = tgForm(t, f.one(t, "POST", "/bot"+tgToken+"/sendRichMessage"))
	fcEq(t, "rich message", fields["rich_message"],
		`{"markdown":"# Title\n\nText ![A diagram](tg://photo?id=m1 \"Fig. 1\") and ![](https://x.example/y.png)","media":[{"id":"m1","media":{"media":"attach://m1","type":"photo"}}]}`)
	fcEq(t, "rich file", files["m1"], "AAA")

	// A rich message without images is JSON.
	f2 := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) { tgOK(w, map[string]any{"message_id": 1}) })
	tg2 := NewTelegram(TelegramConfig{BaseURL: f2.srv.URL})
	v = model.Variant{Destination: model.DestTelegram, Fields: map[string]string{"mode": "rich", "parse_mode": "HTML"}, Parts: []model.Part{{Text: "<h1>T</h1>"}}}
	if _, err := tg2.Publish(context.Background(), fcReq(v, a, c, media, map[string]string{})); err != nil {
		t.Fatal(err)
	}
	fcEq(t, "rich JSON", string(bytes.TrimSpace(f2.one(t, "POST", "/bot"+tgToken+"/sendRichMessage").Body)), `{"chat_id":"-1009","rich_message":{"html":"\u003ch1\u003eT\u003c/h1\u003e"}}`)

	// An album of one is refused without a call.
	v = model.Variant{Destination: model.DestTelegram, Fields: map[string]string{"mode": "album"}, Parts: []model.Part{{Text: "x", Media: imgs[:1]}}}
	if fl := fcFail(t, func() error {
		_, err := tg2.Publish(context.Background(), fcReq(v, a, c, media, map[string]string{}))
		return err
	}()); fl.Temporary {
		t.Fatal("album of one is temporary")
	}
}

func TestTelegramBotRemoved(t *testing.T) {
	f := newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		fcJSON(w, 403, map[string]any{"ok": false, "error_code": 403, "description": "Forbidden: bot is not a member of the channel chat"})
	})
	tg := NewTelegram(TelegramConfig{BaseURL: f.srv.URL})
	a, c := tgAccount()
	_, err := tg.Publish(context.Background(), fcReq(model.Variant{Destination: model.DestTelegram, Parts: []model.Part{{Text: "x"}}}, a, c, fcMedia{}, map[string]string{}))
	fl := fcFail(t, err)
	if !fl.Expired || !strings.Contains(fl.Message, "not a member") {
		t.Fatalf("403: %+v", fl)
	}
	fcNoSecret(t, err, tgToken)
}
