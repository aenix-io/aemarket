package server

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/service"
)

// AppCSP is the Content-Security-Policy of the application's pages. The
// SPA loads only its own scripts; styles may be inline (React's style
// attributes and the mail bodies shown in sandboxed srcdoc frames, which
// inherit this policy); images may come from any HTTPS host because mail
// and newsletters show remote images; the only frames are our own (the
// browser view, srcdoc previews); nobody may frame the application.
const AppCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob: https:; font-src 'self' data:; connect-src 'self'; media-src 'self' blob:; " +
	"frame-src 'self'; worker-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"

// appCSP is AppCSP with the sibling products' origins added to
// connect-src: the shell asks each product's access URL whether to list it.
func appCSP(origins []string) string {
	if len(origins) == 0 {
		return AppCSP
	}
	return strings.Replace(AppCSP, "connect-src 'self';", "connect-src 'self' "+strings.Join(origins, " ")+";", 1)
}

// productOrigins are the origins of the products' access URLs, sorted and
// without repeats.
func productOrigins(products []api.Product) []string {
	var out []string
	for _, p := range products {
		if u, err := url.Parse(p.Access); err == nil && u.Scheme != "" && u.Host != "" {
			out = append(out, u.Scheme+"://"+u.Host)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// browserViewCSP keeps the proxied noVNC page's own resources working and
// only lets the application frame it.
const browserViewCSP = "frame-ancestors 'self'"

// securityHeaders sets the headers every response of the application
// carries, by where it goes:
//
//   - the public forms (/f/) are embedded in our sites by a script and
//     opened as pages of their own: their handler sets its headers;
//   - the signed media links (/content-media/) are fetched by outside
//     services: they keep their own headers;
//   - the browser view is framed by the application, so only by us;
//   - everything else (the SPA, the sign-in pages, the API, MCP, the
//     hooks) may not be framed and sends no referrer to other sites.
func securityHeaders(w http.ResponseWriter, r *http.Request, appCSP string) {
	p := r.URL.Path
	h := w.Header()
	switch {
	case strings.HasPrefix(p, "/f/"), strings.HasPrefix(p, "/content-media/"):
		return
	case strings.HasPrefix(p, service.BrowserViewPath):
		h.Set("Content-Security-Policy", browserViewCSP)
		h.Set("X-Frame-Options", "SAMEORIGIN")
	default:
		// A handler with a stricter policy (a file download, the OAuth
		// pages) sets its own over this one.
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", appCSP)
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
}
