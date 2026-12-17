package mailsend

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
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
