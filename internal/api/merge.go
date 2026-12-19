package api

import (
	"net/http"

	"github.com/aenix-io/aemarket/internal/service"
)

// registerMerge: the possible duplicates and the merge of two companies or
// two people (service/merge.go; docs/design/crm.md, "Duplicates and
// merging").
func (h *Handler) registerMerge(mux *http.ServeMux) {
	read, write := h.read, h.write

	mux.HandleFunc("GET "+Prefix+"/crm/duplicates", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		items, err := h.svc.Duplicates(service.DuplicatesQuery{Kind: q.Get("kind"), ID: q.Get("id"), Dismissed: flagOn(q.Get("dismissed"))})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/duplicates/dismiss", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.DismissInput
		if decode(w, r, &in) {
			n, err := h.svc.DismissDuplicates(v.Login, in)
			reply(w, http.StatusOK, map[string]int{"dismissed": n}, err)
		}
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/merge/preview", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		x, err := h.svc.MergePreview(service.MergeInput{Kind: q.Get("kind"), KeepID: q.Get("keep"), OtherID: q.Get("other")})
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/merge", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.MergeInput
		if decode(w, r, &in) {
			x, err := h.svc.Merge(v.Login, in)
			reply(w, http.StatusOK, x, err)
		}
	}))
}

// flagOn reads a yes parameter: 1, true or yes.
func flagOn(s string) bool { return s == "1" || s == "true" || s == "yes" }
