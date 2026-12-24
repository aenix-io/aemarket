package mail

import (
	"net/mail"
	"strings"
)

// Normalize returns the address in lower case; ok is false for anything
// that is not a single plain address with a dotted domain.
func Normalize(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 254 || strings.ContainsAny(s, " \t\r\n<>,;\"") {
		return "", false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || a.Name != "" {
		return "", false
	}
	at := strings.LastIndex(s, "@")
	if at < 1 {
		return "", false
	}
	d := s[at+1:]
	if !strings.Contains(d, ".") || strings.HasPrefix(d, "[") {
		return "", false
	}
	for label := range strings.SplitSeq(d, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", false
		}
	}
	return strings.ToLower(s), true
}
