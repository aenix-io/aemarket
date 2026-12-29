package api

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/aenix-io/aemarket/internal/connectors"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// MeResponse is GET /api/me: who the visitor is and what the server has
// switched on — what the shell needs to draw its sections and header
// before any screen loads its data.
type MeResponse struct {
	Me string `json:"me"`
	// Role is the visitor's: admin, editor, viewer or reviewer (who sees
	// only the CFP review).
	Role     string `json:"role"`
	CanAdmin bool   `json:"can_admin"`
	CanWrite bool   `json:"can_write"`
	// CanStrategyRead and CanStrategyWrite are the Strategy section's
	// rights: the section is drawn only for the first.
	CanStrategyRead  bool                    `json:"can_strategy_read,omitempty"`
	CanStrategyWrite bool                    `json:"can_strategy_write,omitempty"`
	AemanURL         string                  `json:"aeman_url,omitempty"`
	Products         []Product               `json:"products,omitempty"`
	Pipedrive        PipedriveInfo           `json:"pipedrive"`
	Connectors       connectors.Capabilities `json:"connectors"`
	// Today is the server's working day.
	Today string `json:"today"`
	// Locale, TimeZone, UserNames and Users are as in StateResponse.
	Locale    string            `json:"locale"`
	TimeZone  string            `json:"time_zone,omitempty"`
	UserNames map[string]string `json:"user_names"`
	Users     []string          `json:"users"`
	// Settings are the workspace settings the state carries too (the
	// currency, the rates, the week start), for the screens outside
	// Dream 100.
	Settings *model.Settings `json:"settings,omitempty"`
}

func (h *Handler) me(v Visitor) MeResponse {
	if v.OnlyReviewer() {
		return MeResponse{Me: v.Login, Role: v.Role(), Products: h.Products, Today: h.svc.Today(), Locale: h.svc.Locale(), TimeZone: h.svc.TimeZone()}
	}
	ok, url := h.svc.PipedriveInfo()
	set := h.svc.Settings().Normalized()
	return MeResponse{Me: v.Login, Role: v.Role(), CanAdmin: v.CanAdmin, CanWrite: v.CanWrite,
		CanStrategyRead: v.CanStrategyRead, CanStrategyWrite: v.CanStrategyWrite, AemanURL: h.AemanURL, Products: h.Products,
		Pipedrive: PipedriveInfo{Configured: ok, URL: url, ReadOnly: h.svc.PipedriveReadOnly}, Connectors: h.svc.Connectors(), Today: h.svc.Today(),
		Locale: h.svc.Locale(), TimeZone: h.svc.TimeZone(), UserNames: h.svc.UserNames(), Users: h.svc.UserSeats(), Settings: &set}
}

// encoded keeps the last encoded answers of the large cached routes, by
// ETag: the encoding and the compression of the state take longer than
// deriving it, and every open tab asks again every minute.
type encoded struct {
	mu sync.Mutex
	// by ETag: the JSON and its gzip.
	bodies map[string]encodedBody
	order  []string
}

type encodedBody struct{ raw, gz []byte }

// encodedKeep: the answers kept, a few per visitor and route.
const encodedKeep = 8

func (e *encoded) get(tag string) (encodedBody, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, ok := e.bodies[tag]
	return b, ok
}

func (e *encoded) put(tag string, b encodedBody) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.bodies == nil {
		e.bodies = map[string]encodedBody{}
	}
	if _, ok := e.bodies[tag]; ok {
		return
	}
	e.bodies[tag] = b
	e.order = append(e.order, tag)
	for len(e.order) > encodedKeep {
		delete(e.bodies, e.order[0])
		e.order = e.order[1:]
	}
}

// etagOf names an answer by the data it was built from and what else went
// into it (the visitor's rights): a weak tag, as the gzip and the plain
// body share it.
func etagOf(route, dataKey string, extra []byte) string {
	h := sha256.New()
	h.Write([]byte(route + "\x00" + dataKey + "\x00"))
	h.Write(extra)
	return `W/"` + hex.EncodeToString(h.Sum(nil)[:12]) + `"`
}

// notModified reports whether the request already holds the answer tagged
// tag (If-None-Match).
func notModified(r *http.Request, tag string) bool {
	for _, t := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		t = strings.TrimSpace(t)
		if t == "*" || strings.TrimPrefix(t, "W/") == strings.TrimPrefix(tag, "W/") {
			return true
		}
	}
	return false
}

// writeCached answers a large read that changes only with the data: 304
// when the client holds it, else the kept encoding, built once per tag.
func (h *Handler) writeCached(w http.ResponseWriter, r *http.Request, tag string, build func() (any, error)) {
	w.Header().Set("ETag", tag)
	// The browser may keep it but asks each time; the answer to that is
	// 304 when nothing changed.
	w.Header().Set("Cache-Control", "private, no-cache")
	if notModified(r, tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	b, ok := h.cache.get(tag)
	if !ok {
		v, err := build()
		if err != nil {
			writeErr(w, err)
			return
		}
		raw, err := json.Marshal(v)
		if err != nil {
			writeErr(w, err)
			return
		}
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
		_, _ = zw.Write(raw)
		_ = zw.Close()
		b = encodedBody{raw: raw, gz: buf.Bytes()}
		h.cache.put(tag, b)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Add("Vary", "Accept-Encoding")
	if acceptsGzip(r.Header.Get("Accept-Encoding")) {
		// Set before the server's compressing writer sees the header, so it
		// passes the body through as it is.
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b.gz)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b.raw)
}

// acceptsGzip reports a request that takes gzip (named, not with q=0).
func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(part, ";")
		if !strings.EqualFold(strings.TrimSpace(fields[0]), "gzip") {
			continue
		}
		for _, p := range fields[1:] {
			if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.EqualFold(k, "q") && strings.Trim(strings.TrimSpace(v), "0.") == "" {
				return false
			}
		}
		return true
	}
	return false
}

// stateView is the view as GET /api/state sends it: without the CRM part,
// which the CRM screens read from /api/crm and no Dream 100 screen reads.
func stateView(v model.View) model.View {
	v.CRM = model.CRMView{}
	return v
}

func (h *Handler) registerCached(mux Router) {
	read := h.read
	// A visitor with only the reviewer role reaches /me and /state too, and
	// gets an empty state with the CFP review (as before the cache).
	mux.HandleFunc("GET "+Prefix+"/me", h.reviewing(false, func(w http.ResponseWriter, _ *http.Request, v Visitor) {
		writeJSON(w, http.StatusOK, h.me(v))
	}))
	mux.HandleFunc("GET "+Prefix+"/state", h.reviewing(false, func(w http.ResponseWriter, r *http.Request, v Visitor) {
		if v.OnlyReviewer() {
			writeJSON(w, http.StatusOK, StateResponse{View: h.svc.ReviewerView(), Me: v.Login, Role: v.Role()})
			return
		}
		me := h.me(v)
		extra, _ := json.Marshal(me)
		if tag := etagOf("state", h.svc.DataKey(), extra); notModified(r, tag) {
			w.Header().Set("ETag", tag)
			w.Header().Set("Cache-Control", "private, no-cache")
			w.WriteHeader(http.StatusNotModified)
			return
		}
		view, key := h.svc.ViewKeyed()
		h.writeCached(w, r, etagOf("state", key, extra), func() (any, error) {
			return StateResponse{View: stateView(view), Me: me.Me, Role: me.Role, CanAdmin: me.CanAdmin, AemanURL: me.AemanURL, CanWrite: me.CanWrite, Pipedrive: me.Pipedrive,
				CanStrategyRead: me.CanStrategyRead, CanStrategyWrite: me.CanStrategyWrite, Connectors: me.Connectors, Locale: me.Locale, TimeZone: me.TimeZone, UserNames: me.UserNames, Users: me.Users}, nil
		})
	}))
	mux.HandleFunc("GET "+Prefix+"/directory", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		dir, key := h.svc.DirectoryKeyed()
		h.writeCached(w, r, etagOf("directory", key, nil), func() (any, error) { return dir, nil })
	}))
}
