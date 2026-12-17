package api

import (
	"net/http"
	"strconv"

	"github.com/aenix-io/aemarket/internal/service"
)

// registerTasks serves the Tasks screen's inbox: GET /api/crm/tasks with
// owner (a login; "me" is the caller; empty is everyone), status (open or
// done), kind (repeated or comma-separated), q and limit.
func (h *Handler) registerTasks(mux *http.ServeMux) {
	mux.HandleFunc("GET "+Prefix+"/crm/tasks", h.read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		q := r.URL.Query()
		owner := q.Get("owner")
		if owner == "me" {
			owner = v.Login
		}
		status := q.Get("status")
		if status != "" && status != "open" && status != "done" {
			WriteProblem(w, http.StatusBadRequest, "invalid", "status is open or done")
			return
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		list, err := h.svc.Tasks(service.TaskFilter{Owner: owner, Done: status == "done", Kinds: service.SplitList(q["kind"]), Query: q.Get("q"), Limit: limit})
		reply(w, http.StatusOK, list, err)
	}))
}
