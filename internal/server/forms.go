package server

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/netip"
	"strings"

	"github.com/aenix-io/aemarket/internal/forms"
)

// formsKeyInfo separates the form tokens' key from the session key it is
// derived from.
const formsKeyInfo = "aemarket forms token v1"

// FormsKey is the key the form tokens are signed with: AEMARKET_FORMS_KEY
// when set, else derived from the session key with HKDF-SHA256, else (a
// local demo without either) a random one, which a restart replaces: the
// open forms then ask the visitor to send again.
func FormsKey(formsKey, sessionKey string) []byte {
	if formsKey != "" {
		return []byte(formsKey)
	}
	if sessionKey != "" {
		k, err := hkdf.Key(sha256.New, []byte(sessionKey), nil, formsKeyInfo, 32)
		if err == nil {
			return k
		}
	}
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	return k
}

// ParseTrustedProxies reads AEMARKET_TRUSTED_PROXIES: comma-separated
// CIDRs (a bare address is one host). Empty trusts no proxy.
func ParseTrustedProxies(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !strings.Contains(part, "/") {
			a, err := netip.ParseAddr(part)
			if err != nil {
				return nil, fmt.Errorf("AEMARKET_TRUSTED_PROXIES: %q is not a CIDR or an address", part)
			}
			out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(part)
		if err != nil {
			return nil, fmt.Errorf("AEMARKET_TRUSTED_PROXIES: %q is not a CIDR or an address", part)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// registerForms mounts the public form endpoints at /f/: no sign-in, CORS
// limited to each form's origins, the spam guard in front.
func (s *Server) registerForms(mux *http.ServeMux) {
	c := forms.Config{
		Backend:        s.svc,
		Guard:          forms.NewGuard(FormsKey(s.cfg.FormsKey, s.cfg.SessionKey)),
		TrustedProxies: s.cfg.TrustedProxies,
		Now:            s.cfg.Now,
		Logger:         s.cfg.Logger,
	}
	if s.cfg.TurnstileSiteKey != "" && s.cfg.TurnstileSecret != "" {
		c.Turnstile = &forms.Turnstile{SiteKey: s.cfg.TurnstileSiteKey, Secret: s.cfg.TurnstileSecret}
	}
	forms.NewHandler(c).Register(mux)
}
