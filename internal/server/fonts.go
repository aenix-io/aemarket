package server

import (
	"bytes"
	"io/fs"
	"net/http"
	"regexp"
	"time"
)

// fontFile is a font the interface ships in web/public/fonts: Lato 2.0,
// whole or in its Latin, Latin Extended and Cyrillic parts (tokens.css),
// which has Cyrillic.
var fontFile = regexp.MustCompile(`^Lato-(Regular|Italic|Semibold|Bold)(-(latin|ext|cyrillic))?\.woff2$`)

// registerFonts serves the fonts without a session: the public form pages
// and the unsubscribe page use them as well as the interface.
func (s *Server) registerFonts(mux *http.ServeMux) {
	mux.HandleFunc("GET /fonts/{file}", s.serveFont)
}

func (s *Server) serveFont(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if s.cfg.UI == nil || !fontFile.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.cfg.UI, "fonts/"+name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "font/woff2")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}
