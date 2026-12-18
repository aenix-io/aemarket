package api

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	"github.com/aenix-io/aemarket/internal/service"
	pub "github.com/aenix-io/aemarket/pkg/content"
)

// The publishing routes of the Content section, under /api/content/
// (docs/design/content.md, "REST"): view reads, edit writes variants and
// videos, admin connects accounts. Approval needs edit and records the
// approver.

// DestinationsResponse is GET /api/content/destinations.
type DestinationsResponse struct {
	Destinations []pub.DestInfo `json:"destinations"`
	Rules        any            `json:"rules"`
	// Secrets names where the credentials are kept.
	Secrets string `json:"secrets,omitempty"`
	// BrowserView is set when the browser view is configured.
	BrowserView bool `json:"browser_view"`
	// Connectable are the destinations this server can connect.
	Connectable []pub.Destination `json:"connectable"`
}

// contentRedirect is where a destination sends the owner back after the
// sign-in.
func (h *Handler) contentRedirect(r *http.Request, d pub.Destination) string {
	base := strings.TrimSuffix(h.redirectURI(r), Prefix+"/mailboxes/callback")
	return base + Prefix + "/content/oauth/" + string(d) + "/callback"
}

var contentRange = regexp.MustCompile(`^bytes (\d+)-(\d+)/(\d+)$`)

func (h *Handler) registerPublish(mux *http.ServeMux) {
	h.registerVariantRoutes(mux)
	h.registerMediaRoutes(mux)
	h.registerAccountRoutes(mux)
}

// registerVariantRoutes serves the destinations and the variants.
func (h *Handler) registerVariantRoutes(mux *http.ServeMux) {
	read, write := h.read, h.write
	p := Prefix + "/content"

	mux.HandleFunc("GET "+p+"/destinations", read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, DestinationsResponse{Destinations: pub.Destinations, Rules: pub.RulesJSON(),
			Secrets: h.svc.SecretsWhere(), BrowserView: h.svc.Publish.BrowserViewURL != "", Connectable: h.svc.Connectable()})
	}))

	// ---- variants ----
	mux.HandleFunc("GET "+p+"/variants", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		writeJSON(w, http.StatusOK, map[string]any{"variants": h.svc.Variants(service.VariantFilter{
			ArticleID: q.Get("article_id"), VideoID: q.Get("video_id"), Destination: q.Get("destination"), AccountID: q.Get("account_id"),
			Status: q.Get("status"), From: q.Get("from"), To: q.Get("to")})})
	}))
	mux.HandleFunc("GET "+p+"/variants/{id}/k8s_preview", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		out, err := h.svc.K8sPreview(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, out, err)
	}))
	mux.HandleFunc("GET "+p+"/variants/{id}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		v, err := h.svc.Variant(r.PathValue("id"))
		reply(w, http.StatusOK, v, err)
	}))
	mux.HandleFunc("POST "+p+"/variants", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.VariantInput
		if decode(w, r, &in) {
			x, err := h.svc.CreateVariant(v.Login, in)
			reply(w, http.StatusCreated, x, err)
		}
	}))
	mux.HandleFunc("POST "+p+"/variants/batch", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.BatchInput
		if decode(w, r, &in) {
			xs, err := h.svc.CreateVariants(v.Login, in)
			reply(w, http.StatusCreated, map[string]any{"variants": xs}, err)
		}
	}))
	mux.HandleFunc("POST "+p+"/variants/write", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			ArticleID  string   `json:"article_id"`
			VariantIDs []string `json:"variant_ids"`
		}
		if decode(w, r, &in) {
			id, err := h.svc.WriteVariants(v.Login, in.ArticleID, in.VariantIDs)
			// hook tells the screens the task reached the Claude queue.
			reply(w, http.StatusCreated, map[string]any{"task_id": id, "hook": true}, err)
		}
	}))
	mux.HandleFunc("PATCH "+p+"/variants/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.VariantInput
		if decode(w, r, &in) {
			x, err := h.svc.UpdateVariant(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("DELETE "+p+"/variants/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteVariant(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+p+"/variants/{id}/{action}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		id := r.PathValue("id")
		var in struct {
			Hash        string `json:"hash"`
			ScheduledAt string `json:"scheduled_at"`
			URL         string `json:"url"`
		}
		if r.ContentLength != 0 && !decode(w, r, &in) {
			return
		}
		var x service.VariantView
		var err error
		switch r.PathValue("action") {
		case "submit":
			x, err = h.svc.SubmitVariant(v.Login, id)
		case "approve":
			x, err = h.svc.ApproveVariant(v.Login, id, in.Hash)
		case "unapprove":
			x, err = h.svc.UnapproveVariant(v.Login, id)
		case "schedule":
			x, err = h.svc.ScheduleVariant(v.Login, id, in.ScheduledAt)
		case "retry":
			x, err = h.svc.RetryVariant(v.Login, id)
		case "published":
			x, err = h.svc.MarkPublished(v.Login, id, in.URL)
		case "reset":
			x, err = h.svc.ResetVariant(v.Login, id)
		case "prepare":
			x, err = h.svc.PrepareVariant(r.Context(), v.Login, id)
		default:
			WriteProblem(w, http.StatusNotFound, "unknownRoute", "no such action: "+r.PathValue("action"))
			return
		}
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("POST "+p+"/checks", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		var in struct {
			Variant pub.Variant `json:"variant"`
		}
		if decode(w, r, &in) {
			x := h.svc.CheckVariant(in.Variant)
			writeJSON(w, http.StatusOK, map[string]any{"checks": x.Checks, "x_cost_usd": x.XCostUSD, "hash": x.Hash})
		}
	}))
	mux.HandleFunc("GET "+p+"/calendar", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		c, err := h.svc.Calendar(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
		reply(w, http.StatusOK, c, err)
	}))
}

// registerMediaRoutes serves the videos, the uploads and the media.
func (h *Handler) registerMediaRoutes(mux *http.ServeMux) {
	read, write := h.read, h.write
	p := Prefix + "/content"

	// ---- videos ----
	mux.HandleFunc("GET "+p+"/videos", read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, map[string]any{"videos": h.svc.Videos()})
	}))
	mux.HandleFunc("GET "+p+"/videos/{id}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		x, err := h.svc.Video(r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("POST "+p+"/videos", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.VideoInput
		if decode(w, r, &in) {
			x, err := h.svc.CreateVideo(v.Login, in)
			reply(w, http.StatusCreated, x, err)
		}
	}))
	mux.HandleFunc("PATCH "+p+"/videos/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.VideoInput
		if decode(w, r, &in) {
			x, err := h.svc.UpdateVideo(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("DELETE "+p+"/videos/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteVideo(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+p+"/videos/{id}/publish", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			AccountID   string `json:"account_id"`
			ScheduledAt string `json:"scheduled_at"`
		}
		if decode(w, r, &in) {
			x, err := h.svc.PublishVideo(v.Login, r.PathValue("id"), in.AccountID, in.ScheduledAt)
			reply(w, http.StatusOK, x, err)
		}
	}))

	// ---- uploads and media ----
	mux.HandleFunc("POST "+p+"/uploads", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Name string `json:"name"`
			Type string `json:"type"`
			Size int64  `json:"size"`
		}
		if decode(w, r, &in) {
			x, err := h.svc.StartUpload(v.Login, in.Name, in.Type, in.Size)
			reply(w, http.StatusCreated, x, err)
		}
	}))
	mux.HandleFunc("GET "+p+"/uploads/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		x, err := h.svc.UploadOffset(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("PUT "+p+"/uploads/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		m := contentRange.FindStringSubmatch(strings.TrimSpace(r.Header.Get("Content-Range")))
		if m == nil {
			WriteProblem(w, http.StatusBadRequest, "contentRange", "send the chunk with Content-Range: bytes <first>-<last>/<total>")
			return
		}
		start, _ := strconv.ParseInt(m[1], 10, 64)
		end, _ := strconv.ParseInt(m[2], 10, 64)
		total, _ := strconv.ParseInt(m[3], 10, 64)
		if end < start || end >= total {
			WriteProblem(w, http.StatusBadRequest, "contentRange", "the Content-Range does not fit the file")
			return
		}
		x, err := h.svc.PutChunk(v.Login, r.PathValue("id"), start, total, io.LimitReader(r.Body, end-start+1))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("POST "+p+"/uploads/{id}/finish", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		x, err := h.svc.FinishUpload(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("GET "+p+"/media/{sha}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		if h.svc.Files == nil {
			WriteProblem(w, http.StatusNotFound, "fileNotFound", "no such file")
			return
		}
		f, err := h.svc.Files.Open(r.PathValue("sha"))
		if errors.Is(err, blobstore.ErrNotFound) {
			WriteProblem(w, http.StatusNotFound, "fileNotFound", "no such file")
			return
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		defer func() { _ = f.Close() }()
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; sandbox")
		if t := r.URL.Query().Get("type"); isSafeMediaType(t) {
			w.Header().Set("Content-Type", t)
		}
		st, _ := f.Stat()
		http.ServeContent(w, r, "", st.ModTime(), f)
	}))
}

// registerAccountRoutes serves the accounts and the browser jobs.
func (h *Handler) registerAccountRoutes(mux *http.ServeMux) {
	read, admin := h.read, h.admin
	p := Prefix + "/content"

	// ---- accounts ----
	mux.HandleFunc("GET "+p+"/accounts", read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, map[string]any{"accounts": h.svc.ContentAccounts()})
	}))
	mux.HandleFunc("POST "+p+"/accounts/connect/{destination}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Instance  string `json:"instance"`
			AccountID string `json:"account_id"`
		}
		if r.ContentLength != 0 && !decode(w, r, &in) {
			return
		}
		d := pub.Destination(r.PathValue("destination"))
		u, err := h.svc.ConnectAccount(r.Context(), v.Login, d, h.contentRedirect(r, d), in.Instance, in.AccountID)
		reply(w, http.StatusOK, map[string]string{"url": u}, err)
	}))
	mux.HandleFunc("GET "+p+"/oauth/{destination}/callback", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		q := r.URL.Query()
		back := "/content/channels"
		if e := q.Get("error"); e != "" {
			msg := q.Get("error_description")
			if msg == "" {
				msg = e
			}
			http.Redirect(w, r, back+"?error="+url.QueryEscape("The sign-in was not completed: "+msg), http.StatusSeeOther)
			return
		}
		a, err := h.svc.FinishAccount(r.Context(), v.Login, pub.Destination(r.PathValue("destination")), q.Get("state"), q.Get("code"))
		if err != nil {
			http.Redirect(w, r, back+"?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, back+"?connected="+url.QueryEscape(a.ID), http.StatusSeeOther)
	}))
	mux.HandleFunc("POST "+p+"/accounts/token/{destination}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Values map[string]string `json:"values"`
		}
		if decode(w, r, &in) {
			a, err := h.svc.ConnectToken(r.Context(), v.Login, pub.Destination(r.PathValue("destination")), in.Values)
			reply(w, http.StatusCreated, a, err)
		}
	}))
	mux.HandleFunc("POST "+p+"/accounts/browser/{destination}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Name string `json:"name"`
		}
		if r.ContentLength != 0 && !decode(w, r, &in) {
			return
		}
		a, err := h.svc.ConnectBrowser(v.Login, pub.Destination(r.PathValue("destination")), in.Name)
		reply(w, http.StatusCreated, a, err)
	}))
	mux.HandleFunc("PATCH "+p+"/accounts/{id}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.AccountInput
		if decode(w, r, &in) {
			a, err := h.svc.UpdateAccount(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, a, err)
		}
	}))
	mux.HandleFunc("DELETE "+p+"/accounts/{id}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteAccount(r.Context(), v.Login, r.PathValue("id")))
	}))
	// One pattern for the account actions, so it stays less specific than
	// accounts/connect/{destination} and its siblings.
	mux.HandleFunc("POST "+p+"/accounts/{id}/{action}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		switch r.PathValue("action") {
		case "refresh":
			a, err := h.svc.RefreshAccount(r.Context(), v.Login, r.PathValue("id"))
			reply(w, http.StatusOK, a, err)
		case "login":
			j, err := h.svc.LoginJob(v.Login, r.PathValue("id"))
			reply(w, http.StatusCreated, j, err)
		default:
			WriteProblem(w, http.StatusNotFound, "unknownRoute", "no such action: "+r.PathValue("action"))
		}
	}))

	// ---- the browser ----
	mux.HandleFunc("GET "+p+"/browser/jobs", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, map[string]any{"jobs": h.svc.BrowserJobs(r.URL.Query().Get("variant_id"), r.URL.Query().Get("account_id"))})
	}))
	mux.HandleFunc("GET "+p+"/browser/view", admin(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		on := h.svc.Publish.BrowserViewURL != ""
		u := ""
		if on {
			u = "/content/browser-view/vnc.html?autoconnect=1&resize=scale&path=content/browser-view/websockify"
		}
		writeJSON(w, http.StatusOK, map[string]any{"available": on, "url": u})
	}))
}

// isSafeMediaType admits the types a preview may be served as.
func isSafeMediaType(t string) bool {
	switch t {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "video/mp4", "video/webm", "video/quicktime", "text/vtt", "application/pdf":
		return true
	}
	return false
}
