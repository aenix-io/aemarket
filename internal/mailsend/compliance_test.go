package mailsend

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"sync"
	"testing"
)

var testSecret = []byte("an unsubscribe secret of at least thirty-two bytes")

func TestOpaqueUnsubscribeTokens(t *testing.T) {
	tok, err := OpaqueUnsubscribeToken(testSecret, "Anna@Gmail.com", "c1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(tok), "anna") || strings.Contains(strings.ToLower(tok), "gmail") {
		t.Fatalf("the token names the address: %s", tok)
	}
	cl, err := ParseUnsubscribeToken(testSecret, tok)
	if err != nil || cl.Ref != "c1" || cl.AddrKey != AddressKey(testSecret, "anna@gmail.com") || cl.Email != "" {
		t.Fatalf("claim: %+v %v", cl, err)
	}
	if _, err := ParseUnsubscribeToken([]byte("another secret of at least thirty-two bytes"), tok); err == nil {
		t.Fatal("another secret's token is refused")
	}
	if _, err := ParseUnsubscribeToken(testSecret, tok[:len(tok)-2]+"xx"); err == nil {
		t.Fatal("a changed token is refused")
	}
	old, _ := UnsubscribeToken(testSecret, "bob@acme.com", "c1")
	if cl, err := ParseUnsubscribeToken(testSecret, old); err != nil || cl.Email != "bob@acme.com" {
		t.Fatalf("links already sent still work: %+v %v", cl, err)
	}
	click, _ := SignFields(testSecret, "c1", "a", "b")
	if _, err := OpenFields(testSecret, "u2", 2, click); err == nil {
		t.Fatal("a token of one purpose is no token of another")
	}
}

func TestLinkURL(t *testing.T) {
	if got, err := LinkURL("https://a.io/u", "t=1", false); err != nil || got != "https://a.io/u?t=t%3D1" {
		t.Fatalf("%s %v", got, err)
	}
	if _, err := LinkURL("http://127.0.0.1:8833/u", "x", false); err == nil {
		t.Fatal("http only in a local demo")
	}
	if _, err := LinkURL("http://127.0.0.1:8833/u", "x", true); err != nil {
		t.Fatal(err)
	}
	if _, err := LinkURL("http://aenix.io/u", "x", true); err == nil {
		t.Fatal("http only on the loopback")
	}
	if !Loopback("127.0.0.1") || !Loopback("::1") || !Loopback("localhost") || Loopback("aenix.io") {
		t.Fatal("loopback")
	}
}

func TestTransactionalMessages(t *testing.T) {
	m := Message{From: mail.Address{Address: "news@news.aenix.io"}, To: mail.Address{Address: "fay@example.org"}, Subject: "Confirm",
		HTML: "<p>x</p>", Text: "x", MessageIDDomain: "news.aenix.io"}
	if _, _, err := Build(m); err == nil {
		t.Fatal("a bulk message needs its unsubscribe link")
	}
	m.Transactional = true
	raw, _, err := Build(m)
	if err != nil || strings.Contains(string(raw), "List-Unsubscribe") || strings.Contains(string(raw), "Precedence: bulk") {
		t.Fatalf("a confirmation is no bulk mail: %v\n%s", err, raw)
	}
}

func TestMemoryRelay(t *testing.T) {
	var mu sync.Mutex
	var got []Event
	done := make(chan struct{})
	r := &MemoryRelay{OnEvents: func(evs []Event) { mu.Lock(); got = append(got, evs...); mu.Unlock(); close(done) }}
	msg := func(to string) Message {
		return Message{To: mail.Address{Address: to}, Subject: "s", Text: "t", MessageIDDomain: "news.aenix.io", ListUnsubscribeURL: "http://127.0.0.1/u?t=x"}
	}
	res := r.SendBatch(context.Background(), []Message{msg("ann@x.io"), msg("bounce@x.io"), msg("complain@x.io"), msg("softbounce@x.io")})
	var se *SMTPError
	if res[0].Err != nil || res[0].MessageID == "" || !errors.As(res[1].Err, &se) || se.Code != 550 || !strings.Contains(se.Msg, "5.1.1") {
		t.Fatalf("results: %+v", res)
	}
	<-done
	mu.Lock()
	defer mu.Unlock()
	kinds := map[EventKind]int{}
	for _, e := range got {
		kinds[e.Kind]++
	}
	if kinds[EventDelivery] != 2 || kinds[EventComplaint] != 1 || kinds[EventBounceSoft] != 1 {
		t.Fatalf("events: %v", kinds)
	}
	if ob := r.Outbox(); len(ob) != 3 || ob[0].To != "softbounce@x.io" {
		t.Fatalf("outbox newest first: %+v", ob)
	}
}
