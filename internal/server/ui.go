package server

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/api"
)

// uiBase is where the UI lives; the SPA is built with this base.
const uiBase = "/"

// registerUI serves build assets and the SPA fallback at the origin root.
func (s *Server) registerUI(mux *http.ServeMux) {
	mux.HandleFunc(uiBase, s.serveUI)
}

func (s *Server) serveUI(w http.ResponseWriter, r *http.Request) {
	// A page requires the same view permission as the REST API.
	if r.Method != "GET" && r.Method != "HEAD" {
		http.NotFound(w, r)
		return
	}
	v, err := s.visitor(r)
	if err != nil {
		http.Redirect(w, r, "/auth/login?return="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	if !v.CanRead && !v.Reviewer {
		api.WriteProblem(w, 403, "noAccess", "view access required")
		return
	}
	if s.cfg.UI == nil {
		http.Error(w, "this binary was built without the UI (make frontend)", http.StatusNotFound)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, uiBase)
	if rel != "" && !strings.HasSuffix(rel, "/") {
		if data, err := fs.ReadFile(s.cfg.UI, path.Clean(rel)); err == nil {
			if strings.HasPrefix(rel, "assets/") {
				// Vite names a built asset by its content hash.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeContent(w, r, rel, time.Time{}, bytes.NewReader(data))
			return
		}
		if strings.HasPrefix(rel, "assets/") {
			http.NotFound(w, r)
			return
		}
	}
	data, err := fs.ReadFile(s.cfg.UI, "index.html")
	if err != nil {
		http.Error(w, "this binary was built without the UI (make frontend)", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}
