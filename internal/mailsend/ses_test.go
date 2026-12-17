package mailsend

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // SNS SignatureVersion 1
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

func TestUnsubscribeToken(t *testing.T) {
	secret := []byte(strings.Repeat("k", 32))
	tok, err := UnsubscribeToken(secret, "Anna@Example.com", "dec2026")
	if err != nil {
		t.Fatal(err)
	}
	e, c, err := VerifyUnsubscribeToken(secret, tok)
	if err != nil || e != "anna@example.com" || c != "dec2026" {
		t.Fatalf("%q %q %v", e, c, err)
	}
	other := []byte(strings.Repeat("x", 32))
	payload, sig, _ := strings.Cut(tok, ".")
	forged := base64.RawURLEncoding.EncodeToString([]byte("boss@example.com\ndec2026")) + "." + sig
	for name, bad := range map[string]string{"other secret": tok, "forged payload": forged, "no dot": payload, "empty": "", "bad b64": payload + ".!!"} {
		s := secret
		if name == "other secret" {
			s = other
		}
		if _, _, err := VerifyUnsubscribeToken(s, bad); !errors.Is(err, ErrBadToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := UnsubscribeToken([]byte("short"), "a@b.io", "c"); err == nil {
		t.Fatal("short secret")
	}
	if _, err := UnsubscribeToken(secret, "nope", "c"); err == nil {
		t.Fatal("bad address")
	}
	u, err := UnsubscribeURL("https://news.aenix.io/api/unsubscribe", tok)
	if err != nil || !strings.HasPrefix(u, "https://news.aenix.io/api/unsubscribe?t=") || !strings.Contains(u, payload) {
		t.Fatalf("%s %v", u, err)
	}
	if _, err := UnsubscribeURL("http://x.io", tok); err == nil {
		t.Fatal("http base")
	}
}

const certURL = "https://sns.eu-central-1.amazonaws.com/SimpleNotificationService-abc.pem"

func signedEnvelope(t *testing.T, key *rsa.PrivateKey, e SNSEnvelope) []byte {
	t.Helper()
	s, err := e.stringToSign()
	if err != nil {
		t.Fatal(err)
	}
	var sig []byte
	if e.SignatureVersion == "1" {
		d := sha1.Sum([]byte(s)) //nolint:gosec
		sig, err = rsa.SignPKCS1v15(nil, key, crypto.SHA1, d[:])
	} else {
		d := sha256.Sum256([]byte(s))
		sig, err = rsa.SignPKCS1v15(nil, key, crypto.SHA256, d[:])
	}
	if err != nil {
		t.Fatal(err)
	}
	e.Signature = base64.StdEncoding.EncodeToString(sig)
	b, _ := json.Marshal(e)
	return b
}

const bounceJSON = `{"notificationType":"Bounce","bounce":{"bounceType":"Permanent","bounceSubType":"General",
"bouncedRecipients":[{"emailAddress":"Gone@Example.com","action":"failed","status":"5.1.1","diagnosticCode":"smtp; 550 5.1.1 user unknown"},{"emailAddress":"not an address"}],
"timestamp":"2026-12-17T10:00:05.000Z"},"mail":{"timestamp":"2026-12-17T10:00:00.000Z","messageId":"0102-ses-id","source":"news@news.aenix.io",
"headers":[{"name":"Message-ID","value":"<abc@news.aenix.io>"}],"commonHeaders":{"messageId":"<abc@news.aenix.io>"}}}`

func TestSNSParse(t *testing.T) {
	key, _, certPEM := selfSigned(t)
	fetched := 0
	v := &SNSVerifier{Fetch: func(_ context.Context, u string) ([]byte, error) {
		if u != certURL {
			t.Fatalf("fetched %s", u)
		}
		fetched++
		return certPEM, nil
	}, TopicARNs: []string{"arn:aws:sns:eu-central-1:1:ses-news"}}
	ctx := context.Background()
	base := SNSEnvelope{Type: SNSNotification, MessageID: "m1", TopicArn: "arn:aws:sns:eu-central-1:1:ses-news", Message: bounceJSON,
		Timestamp: "2026-12-17T10:00:06.000Z", SignatureVersion: "1", SigningCertURL: certURL}
	n, err := v.Parse(ctx, signedEnvelope(t, key, base))
	if err != nil {
		t.Fatal(err)
	}
	if len(n.Events) != 1 {
		t.Fatalf("%+v", n.Events)
	}
	ev := n.Events[0]
	if ev.Kind != EventBounceHard || ev.Email != "gone@example.com" || ev.SESMessageID != "0102-ses-id" || ev.MessageID != "<abc@news.aenix.io>" ||
		ev.At != "2026-12-17T10:00:05.000Z" || !strings.Contains(ev.Detail, "5.1.1") || ev.Kind.Status() != sales.RecipientBouncedHard {
		t.Fatalf("%+v", ev)
	}
	v2 := base
	v2.SignatureVersion = "2"
	v2.Subject = "Amazon SES Email Event Notification"
	if _, err := v.Parse(ctx, signedEnvelope(t, key, v2)); err != nil {
		t.Fatal("SignatureVersion 2 with a subject:", err)
	}
	if fetched != 1 {
		t.Fatalf("the certificate is cached: fetched %d times", fetched)
	}
	conf := SNSEnvelope{Type: SNSSubscriptionConfirmation, MessageID: "m2", Token: "tok", TopicArn: base.TopicArn, Message: "confirm",
		SubscribeURL: "https://sns.eu-central-1.amazonaws.com/?Action=ConfirmSubscription&Token=tok", Timestamp: base.Timestamp,
		SignatureVersion: "1", SigningCertURL: certURL}
	n, err = v.Parse(ctx, signedEnvelope(t, key, conf))
	if err != nil || n.Type != SNSSubscriptionConfirmation || n.SubscribeURL != conf.SubscribeURL || len(n.Events) != 0 {
		t.Fatalf("%+v %v", n, err)
	}

	tampered := signedEnvelope(t, key, base)
	tampered = []byte(strings.Replace(string(tampered), "Gone@Example.com", "boss@example.com", 1))
	if _, err := v.Parse(ctx, tampered); err == nil || !strings.Contains(errors.Unwrap(err).Error(), "does not match") {
		t.Fatalf("a changed message: %v", err)
	}
	evil := base
	evil.SigningCertURL = "https://evil.example.com/cert.pem"
	if _, err := v.Parse(ctx, signedEnvelope(t, key, evil)); err == nil || !strings.Contains(errors.Unwrap(err).Error(), "SNS host") {
		t.Fatalf("a certificate outside amazonaws.com: %v", err)
	}
	// An S3 bucket is on amazonaws.com too, and anyone can own one.
	bucket := base
	bucket.SigningCertURL = "https://attacker-bucket.s3.amazonaws.com/cert.pem"
	_, bucketErr := v.Parse(ctx, signedEnvelope(t, key, bucket))
	if bucketErr == nil || !strings.Contains(errors.Unwrap(bucketErr).Error(), "SNS host") {
		t.Fatalf("a certificate from an S3 bucket: %v", bucketErr)
	}
	topic := base
	topic.TopicArn = "arn:aws:sns:eu-central-1:2:other"
	_, topicErr := v.Parse(ctx, signedEnvelope(t, key, topic))
	if topicErr == nil || !strings.Contains(errors.Unwrap(topicErr).Error(), "topic") {
		t.Fatalf("another topic: %v", topicErr)
	}
	// An unknown topic and a bad signature answer alike: the caller cannot
	// tell which topics exist.
	_, sigErr := v.Parse(ctx, tampered)
	if topicErr.Error() != sigErr.Error() || topicErr.Error() != bucketErr.Error() || !errors.Is(topicErr, ErrNotVerified) {
		t.Fatalf("the failures read differently: %q, %q, %q", topicErr, sigErr, bucketErr)
	}
	badConf := conf
	badConf.SubscribeURL = "https://evil.example.com/confirm"
	if _, err := v.Parse(ctx, signedEnvelope(t, key, badConf)); err == nil {
		t.Fatal("a SubscribeURL outside amazonaws.com")
	}
	ver := base
	ver.SignatureVersion = "3"
	if _, err := v.Parse(ctx, signedEnvelope(t, key, base)[:10]); err == nil {
		t.Fatal("broken JSON")
	}
	b, _ := json.Marshal(ver)
	if _, err := v.Parse(ctx, b); err == nil {
		t.Fatal("unknown signature version")
	}
	otherKey, _, _ := selfSigned(t)
	if _, err := v.Parse(ctx, signedEnvelope(t, otherKey, base)); err == nil {
		t.Fatal("signed by another key")
	}
}

func TestValidCertURL(t *testing.T) {
	for u, want := range map[string]bool{
		certURL: true,
		"https://sns.us-east-1.amazonaws.com/a.pem":                true,
		"http://sns.us-east-1.amazonaws.com/a.pem":                 false,
		"https://amazonaws.com/a.pem":                              false,
		"https://sns.us-east-1.amazonaws.com.evil.io/a.pem":        false,
		"https://evilamazonaws.com/a.pem":                          false,
		"https://sns.us-east-1.amazonaws.com/a.txt":                false,
		"https://sns.cn-north-1.amazonaws.com.cn/a.pem":            true,
		"https://bucket.s3.amazonaws.com/a.pem":                    false,
		"https://s3.amazonaws.com/bucket/a.pem":                    false,
		"https://sns.eu-west-1.amazonaws.com.cn.evil.io/a.pem":     false,
		"https://x.sns.eu-west-1.amazonaws.com/a.pem":              false,
		"https://sns.us-east-1.amazonaws.com:8443/a.pem":           false,
		"https://user@sns.us-east-1.amazonaws.com/a.pem":           false,
		"https://sns.us-east-1.amazonaws.com/a.pem?x=https://e.io": false,
	} {
		if ValidCertURL(u) != want {
			t.Errorf("%s: want %v", u, want)
		}
	}
}

func TestParseSESMessage(t *testing.T) {
	cases := []struct {
		raw  string
		want []EventKind
	}{
		{`{"notificationType":"Bounce","bounce":{"bounceType":"Transient","bouncedRecipients":[{"emailAddress":"a@x.io"}]},"mail":{"messageId":"1"}}`, []EventKind{EventBounceSoft}},
		{`{"eventType":"Bounce","bounce":{"bounceType":"Undetermined","bouncedRecipients":[{"emailAddress":"a@x.io"}]},"mail":{"messageId":"1"}}`, []EventKind{EventBounceSoft}},
		{`{"notificationType":"Complaint","complaint":{"complaintFeedbackType":"abuse","complainedRecipients":[{"emailAddress":"A <a@x.io>"}],"timestamp":"t"},"mail":{"messageId":"1"}}`, []EventKind{EventComplaint}},
		{`{"eventType":"Delivery","delivery":{"recipients":["a@x.io","b@x.io"],"timestamp":"t"},"mail":{"messageId":"1"}}`, []EventKind{EventDelivery, EventDelivery}},
		{`{"eventType":"Open","mail":{"messageId":"1"}}`, nil},
	}
	for _, c := range cases {
		evs, err := ParseSESMessage([]byte(c.raw))
		if err != nil {
			t.Fatalf("%s: %v", c.raw, err)
		}
		var got []EventKind
		for _, e := range evs {
			got = append(got, e.Kind)
			if e.Email != "a@x.io" && e.Email != "b@x.io" {
				t.Errorf("email %q", e.Email)
			}
		}
		if len(got) != len(c.want) || (len(got) > 0 && got[0] != c.want[0]) {
			t.Errorf("%s: %v", c.raw, got)
		}
	}
	for _, bad := range []string{`{}`, `{"notificationType":"Bounce","mail":{}}`, `{"notificationType":"Complaint"}`, `{"eventType":"Delivery"}`, `nope`} {
		if _, err := ParseSESMessage([]byte(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if EventComplaint.Status() != sales.RecipientComplained || EventDelivery.Status() != sales.RecipientDelivered || EventBounceSoft.Status() != sales.RecipientBouncedSoft || EventKind("x").Status() != "" {
		t.Fatal("statuses")
	}
}
