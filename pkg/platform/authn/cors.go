package authn

import (
	"net/http"
	"slices"
	"strings"
)

// CORS lets the browser UI of a sibling product read the given path
// prefixes with the visitor's own session: a GET or HEAD request whose
// Origin is one of origins (exact match) gets
// Access-Control-Allow-Origin: <origin> and Allow-Credentials: true, and a
// preflight (OPTIONS with Access-Control-Request-Method GET or HEAD) is
// answered 204 with Allow-Methods GET, HEAD. Other methods, origins and
// paths get no CORS headers, so a browser keeps them same-origin; every
// response on the prefixes says Vary: Origin.
func CORS(origins []string, prefixes []string, next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range origins {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			allowed[o] = true
		}
	}
	if len(allowed) == 0 {
		return next
	}
	covered := func(p string) bool {
		return slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(p, prefix) })
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !covered(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		if !allowed[origin] {
			next.ServeHTTP(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			next.ServeHTTP(w, r)
		case http.MethodOptions:
			if m := r.Header.Get("Access-Control-Request-Method"); m != http.MethodGet && m != http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Set("Access-Control-Allow-Methods", "GET, HEAD")
			h.Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
		default:
			next.ServeHTTP(w, r)
		}
	})
}
