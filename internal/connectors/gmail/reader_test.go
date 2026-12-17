package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/connectors"
)

func b64(s string) string { return base64.URLEncoding.EncodeToString([]byte(s)) }

func readerFake(t *testing.T) (*Provider, *[]map[string]any) {
	sent := &[]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_ = r.ParseForm()
			rt := ""
			if r.Form.Get("grant_type") == "authorization_code" {
				rt = `"refresh_token":"` + refresh + `",`
			}
			_, _ = io.WriteString(w, `{"access_token":"`+access+`",`+rt+`"expires_in":3600,"scope":"https://www.googleapis.com/auth/gmail.modify https://www.googleapis.com/auth/gmail.compose openid"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+access {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/me/profile":
			_, _ = io.WriteString(w, `{"emailAddress":"tim@aenix.io","historyId":"500"}`)
		case "/me/messages":
			if q.Get("q") != "newer_than:90d" {
				t.Errorf("query %v", q)
			}
			if q.Get("pageToken") == "" {
				_, _ = io.WriteString(w, `{"messages":[{"id":"m1"}],"nextPageToken":"p2"}`)
				return
			}
			_, _ = io.WriteString(w, `{"messages":[{"id":"m2"}]}`)
		case "/me/history":
			if q.Get("startHistoryId") == "1" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":{"message":"Requested entity was not found."}}`)
				return
			}
			if q.Get("labelId") != "" {
				t.Errorf("the CRM reads every label: %v", q)
			}
			_, _ = io.WriteString(w, `{"history":[{"messagesAdded":[{"message":{"id":"m1","labelIds":["INBOX"]}},{"message":{"id":"m2","labelIds":["SENT"]}},
				{"message":{"id":"d1","labelIds":["DRAFT"]}},{"message":{"id":"m1","labelIds":["INBOX"]}}]}],"historyId":"510"}`)
		case "/me/messages/m1":
			if q.Get("format") != "full" {
				t.Errorf("full format: %v", q)
			}
			_, _ = io.WriteString(w, `{"id":"m1","threadId":"t1","labelIds":["INBOX"],"internalDate":"1764583200000","payload":{
				"mimeType":"multipart/mixed","headers":[{"name":"From","value":"Anna <anna@acme.com>"},{"name":"To","value":"tim@aenix.io"},
				{"name":"Cc","value":"bob@acme.com"},{"name":"Subject","value":"=?utf-8?q?=D0=9F=D1=80=D0=B8=D0=B2=D0=B5=D1=82?="},
				{"name":"Message-ID","value":"<a1@acme.com>"},{"name":"In-Reply-To","value":"<t0@aenix.io>"}],
				"parts":[{"mimeType":"multipart/alternative","parts":[
					{"mimeType":"text/plain","body":{"data":"`+b64("Hello Tim")+`"}},
					{"mimeType":"text/html","body":{"attachmentId":"bigbody","size":9000}}]},
				{"mimeType":"image/png","filename":"logo.png","headers":[{"name":"Content-ID","value":"<logo1>"},{"name":"Content-Disposition","value":"inline"}],"body":{"attachmentId":"att1","size":3}},
				{"mimeType":"application/pdf","filename":"offer.pdf","headers":[{"name":"Content-Disposition","value":"attachment"}],"body":{"attachmentId":"att2","size":4}}]}}`)
		case "/me/messages/m1/attachments/bigbody":
			_, _ = io.WriteString(w, `{"data":"`+b64(`<p>Hello <b>Tim</b><img src="cid:logo1"></p>`)+`"}`)
		case "/me/messages/m1/attachments/att2":
			_, _ = io.WriteString(w, `{"data":"`+strings.TrimRight(b64("%PDF"), "=")+`"}`)
		case "/me/messages/send":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			*sent = append(*sent, body)
			_, _ = io.WriteString(w, `{"id":"s1","threadId":"t1"}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	p := New("client-id", clientSecret)
	p.TokenURL, p.APIBase = srv.URL+"/token", srv.URL+"/me"
	return p, sent
}

func TestReaderListsHistoryMessagesAndAttachments(t *testing.T) {
	p, _ := readerFake(t)
	r := p.Open("tim@aenix.io", refresh).(connectors.MailReader)
	ctx := context.Background()
	if id, err := r.HistoryID(ctx); err != nil || id != "500" {
		t.Fatalf("history id %q %v", id, err)
	}
	ids, next, err := r.ListMessages(ctx, "newer_than:90d", "")
	if err != nil || len(ids) != 1 || next != "p2" {
		t.Fatalf("page 1: %v %q %v", ids, next, err)
	}
	ids, next, err = r.ListMessages(ctx, "newer_than:90d", next)
	if err != nil || len(ids) != 1 || ids[0] != "m2" || next != "" {
		t.Fatalf("page 2: %v %q %v", ids, next, err)
	}
	ids, cur, err := r.History(ctx, "500")
	if err != nil || cur != "510" || strings.Join(ids, ",") != "m1,m2" {
		t.Fatalf("history: sent and received once each, no drafts: %v %q %v", ids, cur, err)
	}
	if _, _, err := r.History(ctx, "1"); !errors.Is(err, connectors.ErrHistoryExpired) {
		t.Fatalf("an old cursor: %v", err)
	}
	m, err := r.Message(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if m.ThreadID != "t1" || m.Subject != "Привет" || m.From != "Anna <anna@acme.com>" || m.Cc != "bob@acme.com" || m.MessageID != "<a1@acme.com>" ||
		m.InReplyTo != "<t0@aenix.io>" || m.Text != "Hello Tim" || !strings.Contains(m.HTML, "<b>Tim</b>") || m.At != "2025-12-01T10:00:00Z" {
		t.Fatalf("message: %+v", m)
	}
	if len(m.Attachments) != 2 || !m.Attachments[0].Inline || m.Attachments[0].ContentID != "logo1" || m.Attachments[1].Inline || m.Attachments[1].Name != "offer.pdf" {
		t.Fatalf("attachments: %+v", m.Attachments)
	}
	b, err := r.Attachment(ctx, "m1", "att2")
	if err != nil || string(b) != "%PDF" {
		t.Fatalf("attachment %q %v", b, err)
	}
}

func TestExchangeRecordsTheScopes(t *testing.T) {
	p, _ := readerFake(t)
	g, err := p.Exchange(context.Background(), "code", "https://x/cb")
	if err != nil || strings.Join(g.Scopes, " ") != "https://www.googleapis.com/auth/gmail.modify https://www.googleapis.com/auth/gmail.compose openid" {
		t.Fatalf("the granted scopes: %+v %v", g, err)
	}
	_, f := newFake(t)
	g, err = f.Exchange(context.Background(), "the-code", "https://aeman/cb")
	if err != nil || len(g.Scopes) != 0 {
		t.Fatalf("an answer without scopes records none: %+v %v", g, err)
	}
}

func TestBuildRawAndSendRaw(t *testing.T) {
	raw, id, err := BuildRaw(Compose{From: "tim@aenix.io", FromName: "Tim Tukaev", To: []string{"Anna <anna@acme.com>"}, Cc: []string{"bob@acme.com"},
		Subject: "Re: Привет", Text: "Hi Anna\nthanks", HTML: "<p>Hi Anna</p>", InReplyTo: "<a1@acme.com>", References: "<t0@aenix.io>"})
	if err != nil || !strings.HasSuffix(id, "@aenix.io>") {
		t.Fatalf("%v %q", err, id)
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	h := msg.Header
	if h.Get("Message-ID") != id || h.Get("In-Reply-To") != "<a1@acme.com>" || h.Get("References") != "<t0@aenix.io> <a1@acme.com>" ||
		h.Get("Cc") != "<bob@acme.com>" || h.Get("From") != `"Tim Tukaev" <tim@aenix.io>` {
		t.Fatalf("headers: %v", h)
	}
	if subj, _ := new(mime.WordDecoder).DecodeHeader(h.Get("Subject")); subj != "Re: Привет" {
		t.Fatalf("subject %q", subj)
	}
	mt, params, _ := mime.ParseMediaType(h.Get("Content-Type"))
	if mt != "multipart/alternative" {
		t.Fatalf("type %s", mt)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	var types []string
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		types = append(types, p.Header.Get("Content-Type"))
	}
	if strings.Join(types, ",") != "text/plain; charset=utf-8,text/html; charset=utf-8" {
		t.Fatalf("parts %v", types)
	}
	one, _, err := BuildRaw(Compose{From: "tim@aenix.io", To: []string{"anna@acme.com"}, Subject: "Hi", Text: "only text"})
	if err != nil || !strings.Contains(string(one), "Content-Type: text/plain; charset=utf-8") || strings.Contains(string(one), "multipart") {
		t.Fatalf("one part: %v\n%s", err, one)
	}
	for _, bad := range []Compose{{From: "tim@aenix.io", Subject: "x", Text: "y"}, {From: "tim@aenix.io", To: []string{"a@b.c"}, Subject: "x\r\nBcc: evil@x.y", Text: "y"},
		{From: "tim@aenix.io", To: []string{"a@b.c"}, Subject: "x"}, {From: "tim@aenix.io", To: []string{"not an address"}, Subject: "x", Text: "y"}} {
		if _, _, err := BuildRaw(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}

	p, sent := readerFake(t)
	r := p.Open("tim@aenix.io", refresh).(connectors.MailReader)
	s, err := r.SendRaw(context.Background(), raw, "t1")
	if err != nil || s.MessageID != "s1" || len(*sent) != 1 || (*sent)[0]["threadId"] != "t1" {
		t.Fatalf("send: %+v %v %v", s, err, *sent)
	}
	got, _ := base64.RawURLEncoding.DecodeString((*sent)[0]["raw"].(string))
	if string(got) != string(raw) {
		t.Fatal("the raw message goes as built")
	}
}
