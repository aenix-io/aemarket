package mailsend

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/sales"
)

func testMessage() Message {
	h, txt := Personalize(`<p>Привет</p><a href="`+sales.UnsubscribePlaceholder+`">Unsubscribe</a>`,
		"Привет\n\nUnsubscribe: "+sales.UnsubscribePlaceholder, "https://news.aenix.io/u?t=abc&x=1")
	return Message{
		From:                  mail.Address{Name: "Ænix News", Address: "news@news.aenix.io"},
		To:                    mail.Address{Name: "Anna", Address: "anna@example.com"},
		ReplyTo:               "tim@aenix.io",
		EnvelopeFrom:          "bounce@bounce.news.aenix.io",
		Subject:               "Новости Cozystack — декабрь",
		HTML:                  h,
		Text:                  txt,
		MessageIDDomain:       "news.aenix.io",
		ListUnsubscribeURL:    "https://news.aenix.io/u?t=abc",
		ListUnsubscribeMailto: "mailto:unsubscribe@news.aenix.io?subject=abc",
		FeedbackID:            "dec2026:news:newsletter:aemarket",
		Date:                  time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC),
		Headers:               map[string]string{"X-Campaign-ID": "dec2026"},
	}
}

func TestBuildMessage(t *testing.T) {
	raw, id, err := Build(testMessage())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(id, "<") || !strings.HasSuffix(id, "@news.aenix.io>") {
		t.Fatalf("message id %q", id)
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	h := m.Header
	dec := new(mime.WordDecoder)
	subj, _ := dec.DecodeHeader(h.Get("Subject"))
	for k, want := range map[string]string{
		"Message-ID":            id,
		"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		"Feedback-ID":           "dec2026:news:newsletter:aemarket",
		"Precedence":            "bulk",
		"Reply-To":              "tim@aenix.io",
		"MIME-Version":          "1.0",
		"X-Campaign-ID":         "dec2026",
		"Date":                  "Thu, 17 Dec 2026 10:00:00 +0000",
	} {
		if got := h.Get(k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	if subj != "Новости Cozystack — декабрь" {
		t.Errorf("subject %q", subj)
	}
	if lu := h.Get("List-Unsubscribe"); lu != "<mailto:unsubscribe@news.aenix.io?subject=abc>, <https://news.aenix.io/u?t=abc>" {
		t.Errorf("List-Unsubscribe %q", lu)
	}
	from, err := h.AddressList("From")
	if err != nil || from[0].Name != "Ænix News" || from[0].Address != "news@news.aenix.io" {
		t.Errorf("from %v %v", from, err)
	}
	mt, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || mt != "multipart/alternative" {
		t.Fatalf("%s %v", mt, err)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	var types, bodies []string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p) // multipart decodes quoted-printable
		types = append(types, p.Header.Get("Content-Type"))
		bodies = append(bodies, string(b))
	}
	if len(types) != 2 || types[0] != "text/plain; charset=utf-8" || types[1] != "text/html; charset=utf-8" {
		t.Fatalf("parts %v", types)
	}
	if !strings.Contains(bodies[0], "Unsubscribe: https://news.aenix.io/u?t=abc&x=1") || !strings.Contains(bodies[0], "Привет") {
		t.Errorf("text %q", bodies[0])
	}
	if !strings.Contains(bodies[1], `href="https://news.aenix.io/u?t=abc&amp;x=1"`) {
		t.Errorf("html %q", bodies[1])
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Fatal("a line longer than 998 octets")
		}
	}
}

func TestBuildRejects(t *testing.T) {
	cases := map[string]func(*Message){
		"from address":      func(m *Message) { m.From.Address = "x" },
		"recipient address": func(m *Message) { m.To.Address = "x@" },
		"line break":        func(m *Message) { m.Subject = "Hi\r\nBcc: victim@x.io" },
		"subject is empty":  func(m *Message) { m.Subject = " " },
		"both the HTML":     func(m *Message) { m.Text = "" },
		"not filled in":     func(m *Message) { m.HTML = sales.UnsubscribePlaceholder },
		"not an https":      func(m *Message) { m.ListUnsubscribeURL = "http://news.aenix.io/u" },
		"mailto:":           func(m *Message) { m.ListUnsubscribeMailto = "unsubscribe@news.aenix.io" },
		"Message-ID domain": func(m *Message) { m.MessageIDDomain = "" },
		"X- header":         func(m *Message) { m.Headers = map[string]string{"Bcc": "x@y.io"} },
		"reply-to":          func(m *Message) { m.ReplyTo = "nope" },
		"return-path":       func(m *Message) { m.EnvelopeFrom = "nope" },
	}
	for want, mutate := range cases {
		m := testMessage()
		mutate(&m)
		if _, _, err := Build(m); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
