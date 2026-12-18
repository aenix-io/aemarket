package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	"github.com/aenix-io/aemarket/internal/service"
)

// The browser connector's routes (docs/design/content.md, "Connectors"):
//
//   - the worker's job queue under /hooks/content-browser/, guarded by the
//     bearer token AEMARKET_BROWSER_TOKEN, not by a session;
//   - the browser view: the worker's noVNC page proxied at
//     /content/browser-view/ behind aemarket's own sign-in, admins only;
//   - the signed public media links /content-media/<sha>/<name>, which
//     outside services fetch a post's images from.

// screenshotPath reports the worker's screenshot upload, whose body may
// be larger than the usual limit.
func screenshotPath(p string) bool {
	return strings.HasPrefix(p, "/hooks/content-browser/") && strings.HasSuffix(p, "/screenshot")
}

func (s *Server) registerContentBrowser(mux *http.ServeMux) {
	mux.HandleFunc("POST /hooks/content-browser/claim", s.browserWorker(s.browserClaim))
	mux.HandleFunc("POST /hooks/content-browser/{id}/screenshot", s.browserWorker(s.browserScreenshot))
	mux.HandleFunc("POST /hooks/content-browser/{id}/finish", s.browserWorker(s.browserFinish))
	mux.HandleFunc("GET /hooks/content-browser/media/{sha}", s.browserWorker(s.browserMedia))
	mux.HandleFunc(service.BrowserViewPath, s.browserView)
	mux.HandleFunc("GET /content-media/{sha}/{name}", s.publicMedia)
}

// browserWorker admits the worker by its bearer token; without a token
// configured the routes do not exist.
func (s *Server) browserWorker(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		want := s.svc.Publish.BrowserToken
		if want == "" {
			api.WriteProblem(w, http.StatusNotFound, "unknownRoute", "the browser worker is not switched on")
			return
		}
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(want)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="aemarket-browser"`)
			api.WriteProblem(w, http.StatusUnauthorized, "notAuthenticated", "the browser worker's token does not match")
			return
		}
		next(w, r)
	}
}

func (s *Server) problem(w http.ResponseWriter, err error) {
	if e, ok := service.AsError(err); ok {
		api.WriteProblemDebug(w, e.Status, e.Code, e.Detail, e.Debug)
		return
	}
	s.cfg.Logger.Warn("content browser", "err", err)
	api.WriteProblem(w, http.StatusInternalServerError, "internal", err.Error())
}

func (s *Server) browserClaim(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Worker string `json:"worker"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		api.WriteProblem(w, http.StatusBadRequest, "badBody", "the body is not JSON: "+err.Error())
		return
	}
	j, err := s.svc.ClaimBrowserJob(in.Worker)
	switch {
	case err != nil:
		s.problem(w, err)
	case j == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusOK, j)
	}
}

func (s *Server) browserScreenshot(w http.ResponseWriter, r *http.Request) {
	shot, err := s.svc.BrowserJobScreenshot(r.PathValue("id"), r.URL.Query().Get("step"), r.Body)
	if err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			api.WriteProblem(w, http.StatusRequestEntityTooLarge, "tooLarge", "a screenshot may be at most 20 MB")
			return
		}
		s.problem(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, shot)
}

func (s *Server) browserFinish(w http.ResponseWriter, r *http.Request) {
	var in service.BrowserJobResult
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		api.WriteProblem(w, http.StatusBadRequest, "badBody", "the body is not JSON: "+err.Error())
		return
	}
	j, err := s.svc.FinishBrowserJob(r.PathValue("id"), in)
	if err != nil {
		s.problem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, j)
}

// browserMedia gives the worker a file of a job it holds.
func (s *Server) browserMedia(w http.ResponseWriter, r *http.Request) {
	sha := r.PathValue("sha")
	if s.svc.Files == nil || !s.svc.BrowserJobMedia(sha) {
		api.WriteProblem(w, http.StatusNotFound, "notFound", "no such file in a job the worker holds")
		return
	}
	serveBlob(w, r, s.svc.Files, sha, "")
}

func serveBlob(w http.ResponseWriter, r *http.Request, files *blobstore.Store, sha, name string) {
	f, err := files.Open(sha)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		w.Header().Set("Content-Type", t)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, time.Time{}, f)
}

// mediaVerifier is the media source that signs public links
// (content.BlobMedia).
type mediaVerifier interface {
	Verify(sha, name, exp, sig string) bool
}

// publicMedia serves a signed link; anything else is not found.
func (s *Server) publicMedia(w http.ResponseWriter, r *http.Request) {
	v, ok := s.svc.Publish.Media.(mediaVerifier)
	sha, name := r.PathValue("sha"), r.PathValue("name")
	q := r.URL.Query()
	if !ok || s.svc.Files == nil || !v.Verify(sha, name, q.Get("exp"), q.Get("sig")) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	serveBlob(w, r, s.svc.Files, sha, name)
}

// browserView proxies the worker's noVNC page and its websocket to admins.
func (s *Server) browserView(w http.ResponseWriter, r *http.Request) {
	v, err := s.visitor(r)
	if err != nil {
		if r.Method == http.MethodGet && r.Header.Get("Upgrade") == "" {
			http.Redirect(w, r, "/auth/login?return="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
			return
		}
		api.WriteProblem(w, http.StatusUnauthorized, "notAuthenticated", "sign-in required")
		return
	}
	if !v.CanAdmin {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "The browser view is open to admins only. Ask an admin to log in to the account for you.\n")
		return
	}
	target := strings.TrimSpace(s.svc.Publish.BrowserViewURL)
	u, err := url.Parse(target)
	if target == "" || err != nil || u.Host == "" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "The browser view is not set up on this server: set AEMARKET_BROWSER_VIEW_URL to the browser worker's noVNC address.\n")
		return
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(u)
			rest := strings.TrimPrefix(pr.In.URL.Path, strings.TrimSuffix(service.BrowserViewPath, "/"))
			pr.Out.URL.Path = singleJoin(u.Path, rest)
			pr.Out.URL.RawPath = ""
			pr.Out.Host = u.Host
			// The session cookie stays with aemarket.
			pr.Out.Header.Del("Cookie")
			pr.Out.Header.Del("Authorization")
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			s.cfg.Logger.Warn("browser view", "err", err)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, "The browser worker does not answer. Check that the aemarket-browser deployment is running.\n")
		},
	}
	proxy.ServeHTTP(w, r)
}

func singleJoin(a, b string) string {
	switch {
	case a == "":
		a = "/"
	case b == "":
		return a
	}
	return strings.TrimSuffix(a, "/") + "/" + strings.TrimPrefix(b, "/")
}
