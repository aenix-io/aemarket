package api

import (
	"net/http"
	"strconv"
)

// registerSearch adds GET /api/crm/search?q=&kind=&limit=, the command
// palette's search over deals, companies, people, forms and campaigns.
func (h *Handler) registerSearch(mux *http.ServeMux) {
	mux.HandleFunc("GET "+Prefix+"/crm/search", h.read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		limit := 0
		if v := q.Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				WriteProblem(w, http.StatusBadRequest, "invalid", "limit is a positive number")
				return
			}
			limit = n
		}
		x, err := h.svc.Search(q.Get("q"), multi(q, "kind"), limit)
		reply(w, http.StatusOK, x, err)
	}))
}
