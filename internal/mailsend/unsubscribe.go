package mailsend

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"strings"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// MinSecretLen is the shortest unsubscribe secret accepted.
const MinSecretLen = 32

// ErrBadToken is an unsubscribe token that is malformed or not ours.
var ErrBadToken = errors.New("the unsubscribe link is not valid")

var b64 = base64.RawURLEncoding

func tokenMAC(secret []byte, payload string) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("aemarket-unsubscribe-v1\x00"))
	m.Write([]byte(payload))
	return m.Sum(nil)
}

// UnsubscribeToken signs an address and a campaign id with HMAC-SHA256:
// base64url(email "\n" campaign) "." base64url(mac). The token goes into the
// one-click link and the visible unsubscribe link; the address is
// normalized to lower case.
func UnsubscribeToken(secret []byte, email, campaignID string) (string, error) {
	if len(secret) < MinSecretLen {
		return "", errors.New("the unsubscribe secret is shorter than 32 bytes")
	}
	e, ok := sales.NormalizeEmail(email)
	if !ok {
		return "", errors.New("the address is not valid")
	}
	if strings.ContainsAny(campaignID, "\n") {
		return "", errors.New("the campaign id has a line break")
	}
	payload := b64.EncodeToString([]byte(e + "\n" + campaignID))
	return payload + "." + b64.EncodeToString(tokenMAC(secret, payload)), nil
}

// VerifyUnsubscribeToken checks a token's signature in constant time and
// returns the address and the campaign id it was made for.
func VerifyUnsubscribeToken(secret []byte, token string) (email, campaignID string, err error) {
	if len(secret) < MinSecretLen {
		return "", "", errors.New("the unsubscribe secret is shorter than 32 bytes")
	}
	payload, sig, ok := strings.Cut(token, ".")
	if !ok || payload == "" || sig == "" || len(token) > 2048 {
		return "", "", ErrBadToken
	}
	got, err := b64.DecodeString(sig)
	if err != nil || !hmac.Equal(got, tokenMAC(secret, payload)) {
		return "", "", ErrBadToken
	}
	raw, err := b64.DecodeString(payload)
	if err != nil {
		return "", "", ErrBadToken
	}
	email, campaignID, ok = strings.Cut(string(raw), "\n")
	if !ok {
		return "", "", ErrBadToken
	}
	if _, valid := sales.NormalizeEmail(email); !valid {
		return "", "", ErrBadToken
	}
	return email, campaignID, nil
}

// UnsubscribeURL is the link for a token: the base URL with the token in
// the "t" query parameter. A POST to it with List-Unsubscribe=One-Click
// unsubscribes at once (RFC 8058); a GET shows a confirmation page.
func UnsubscribeURL(base, token string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("the unsubscribe base URL must be an https URL")
	}
	q := u.Query()
	q.Set("t", token)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// ---- opaque tokens ----

// AddressKey is the opaque key of an address in a link: 24 hex digits of
// an HMAC of the normalized address. A link carries the key, never the
// address, so the address stays out of proxy logs and link scanners; the
// server finds the address by matching the key against the addresses it
// sent to.
func AddressKey(secret []byte, email string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("aemarket-address-key\x00"))
	m.Write([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(m.Sum(nil))[:24]
}

// SignFields makes an opaque token of fields for a purpose ("u2" for
// unsubscribe, "c1" for a click, "k1" for a consent confirmation):
// base64url of the fields joined by line breaks, ".", base64url of an
// HMAC-SHA256 over the purpose and the payload. No field may hold a line
// break; the caller keeps addresses out of the fields (AddressKey).
func SignFields(secret []byte, purpose string, fields ...string) (string, error) {
	if len(secret) < MinSecretLen {
		return "", errors.New("the link secret is shorter than 32 bytes")
	}
	for _, f := range fields {
		if strings.ContainsAny(f, "\n\r") {
			return "", errors.New("a token field has a line break")
		}
	}
	payload := b64.EncodeToString([]byte(purpose + "\n" + strings.Join(fields, "\n")))
	return payload + "." + b64.EncodeToString(tokenMAC(secret, payload)), nil
}

// OpenFields checks a token of SignFields in constant time and returns its
// fields; the purpose and the number of fields must match.
func OpenFields(secret []byte, purpose string, n int, token string) ([]string, error) {
	if len(secret) < MinSecretLen {
		return nil, errors.New("the link secret is shorter than 32 bytes")
	}
	payload, sig, ok := strings.Cut(token, ".")
	if !ok || payload == "" || sig == "" || len(token) > 4096 {
		return nil, ErrBadToken
	}
	got, err := b64.DecodeString(sig)
	if err != nil || !hmac.Equal(got, tokenMAC(secret, payload)) {
		return nil, ErrBadToken
	}
	raw, err := b64.DecodeString(payload)
	if err != nil {
		return nil, ErrBadToken
	}
	parts := strings.Split(string(raw), "\n")
	if len(parts) != n+1 || parts[0] != purpose {
		return nil, ErrBadToken
	}
	return parts[1:], nil
}

// UnsubscribeClaim is what an unsubscribe token names: the reference of
// the message (a campaign id, "test:<campaign id>", "seed:<campaign id>"
// or "seq:<draft id>") and the address key, or the address itself for a
// token of the first version (links in mail already sent keep working).
type UnsubscribeClaim struct {
	Ref     string
	AddrKey string
	Email   string
}

// OpaqueUnsubscribeToken signs a message reference and the key of the
// address: the link names no address.
func OpaqueUnsubscribeToken(secret []byte, email, ref string) (string, error) {
	e, ok := sales.NormalizeEmail(email)
	if !ok {
		return "", errors.New("the address is not valid")
	}
	return SignFields(secret, "u2", ref, AddressKey(secret, e))
}

// ParseUnsubscribeToken reads an unsubscribe token of either version.
func ParseUnsubscribeToken(secret []byte, token string) (UnsubscribeClaim, error) {
	if f, err := OpenFields(secret, "u2", 2, token); err == nil {
		return UnsubscribeClaim{Ref: f[0], AddrKey: f[1]}, nil
	}
	email, ref, err := VerifyUnsubscribeToken(secret, token)
	if err != nil {
		return UnsubscribeClaim{}, err
	}
	return UnsubscribeClaim{Ref: ref, Email: email, AddrKey: AddressKey(secret, email)}, nil
}

// LinkURL is base with the token in its "t" parameter; base must be https,
// or http on a loopback host when allowLoopback (a local demo).
func LinkURL(base, token string, allowLoopback bool) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && (!allowLoopback || u.Scheme != "http" || !Loopback(u.Hostname()))) {
		return "", errors.New("the link base URL must be an https URL")
	}
	q := u.Query()
	q.Set("t", token)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Loopback reports a host name of this machine (127.0.0.1, ::1, localhost).
func Loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
