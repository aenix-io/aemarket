package api

import (
	"net/http"
	"strconv"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The routes of the forms, their submissions and reviews, the dashboards,
// the bell and the CRM's mail settings; docs/design/crm.md, "REST".
func (h *Handler) registerForms(mux Router) {
	h.registerFormRoutes(mux)
	h.registerSubmissionRoutes(mux)
	h.registerProposalRoutes(mux)
	h.registerCRMHomeRoutes(mux)
}

// registerFormRoutes serves the forms and their live preview.
func (h *Handler) registerFormRoutes(mux Router) {
	read, admin := h.read, h.admin
	// The routes of the CFP review serve a reviewer too, narrowed by the
	// service to the forms naming them.
	review := func(fn route) http.HandlerFunc { return h.reviewing(false, fn) }

	mux.HandleFunc("GET "+Prefix+"/crm/forms", review(func(w http.ResponseWriter, _ *http.Request, v Visitor) {
		writeJSON(w, http.StatusOK, h.svc.FormsFor(v))
	}))
	// The form builder's live preview: the public page of a form as given,
	// saved or not, rendered by the same code as GET /f/{slug}.
	mux.HandleFunc("POST "+Prefix+"/crm/forms/preview", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		var in model.Form
		if !decode(w, r, &in) {
			return
		}
		page, err := forms.RenderPreview(in)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"html": string(page)})
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/forms/{id}", review(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		f, err := h.svc.FormFor(v, r.PathValue("id"))
		reply(w, http.StatusOK, f, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/forms", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.Form
		if decode(w, r, &in) {
			f, err := h.svc.CreateForm(v.Login, in)
			reply(w, http.StatusCreated, f, err)
		}
	}))
	mux.HandleFunc("PUT "+Prefix+"/crm/forms/{id}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.Form
		if decode(w, r, &in) {
			f, err := h.svc.UpdateForm(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, f, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/forms/{id}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteForm(v.Login, r.PathValue("id")))
	}))
}

// registerSubmissionRoutes serves the submissions, the CFP review and the
// decisions.
func (h *Handler) registerSubmissionRoutes(mux Router) {
	read, write, admin := h.read, h.write, h.admin
	// The routes of the CFP review serve a reviewer too, narrowed by the
	// service to the forms naming them.
	review := func(fn route) http.HandlerFunc { return h.reviewing(false, fn) }
	scoring := func(fn route) http.HandlerFunc { return h.reviewing(true, fn) }

	mux.HandleFunc("GET "+Prefix+"/crm/submissions", review(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		form := q.Get("form")
		if form == "" {
			form = q.Get("form_id")
		}
		list, err := h.svc.Submissions(v, service.SubmissionFilter{Form: form, Conference: q.Get("conference"), Status: q.Get("status"), Query: q.Get("q"),
			Since: q.Get("since"), Sort: q.Get("sort"), Limit: limit})
		reply(w, http.StatusOK, list, err)
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/submissions/{id}", review(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		x, err := h.svc.Submission(v, r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/submissions/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteSubmission(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/submissions/{id}/status", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Status string `json:"status"`
			// Undo removes what the submission created when it is
			// marked spam (GET …/undo lists it).
			Undo bool `json:"undo,omitempty"`
		}
		if decode(w, r, &in) {
			x, err := h.svc.SetSubmissionStatus(v, r.PathValue("id"), in.Status, in.Undo)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/submissions/{id}/undo", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		u, err := h.svc.SubmissionUndo(v, r.PathValue("id"))
		reply(w, http.StatusOK, u, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/submissions/{id}/review", scoring(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ReviewInput
		if decode(w, r, &in) {
			x, err := h.svc.ReviewSubmission(v, r.PathValue("id"), in)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/submissions/{id}/conflict", scoring(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Reason string `json:"reason"`
		}
		if decode(w, r, &in) {
			replyEmpty(w, h.svc.DeclareConflict(v, r.PathValue("id"), in.Reason))
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/submissions/{id}/conflict", scoring(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.WithdrawConflict(v, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/submissions/{id}/decision", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Decision string `json:"decision"`
		}
		if decode(w, r, &in) {
			x, err := h.svc.SetDecision(v, r.PathValue("id"), in.Decision)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/forms/{id}/review", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Closed bool `json:"closed"`
		}
		if decode(w, r, &in) {
			f, err := h.svc.CloseReview(v.Login, r.PathValue("id"), in.Closed)
			reply(w, http.StatusOK, f, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/submissions/{id}/confirmation", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Confirmation string `json:"confirmation"`
		}
		if decode(w, r, &in) {
			x, err := h.svc.SetConfirmation(v, r.PathValue("id"), in.Confirmation)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/forms/{id}/decisions", admin(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		list, err := h.svc.DecisionMails(r.PathValue("id"))
		reply(w, http.StatusOK, list, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/forms/{id}/decisions/send", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			IDs []string `json:"ids,omitempty"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.SendDecisions(r.Context(), v.Login, r.PathValue("id"), in.IDs)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/forms/{id}/waitlist/promote", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		x, err := h.svc.PromoteWaitlist(v, r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
}

// registerProposalRoutes brings proposals in from deals and sends, or
// records, the mail that tells the speakers their proposal arrived.
func (h *Handler) registerProposalRoutes(mux Router) {
	admin := h.admin

	mux.HandleFunc("POST "+Prefix+"/crm/forms/{id}/import-deals", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ProposalImportInput
		if decode(w, r, &in) {
			res, err := h.svc.ImportProposals(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/forms/{id}/receipts", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		list, err := h.svc.Receipts(v, r.PathValue("id"), service.SplitList(r.URL.Query()["ids"]))
		reply(w, http.StatusOK, list, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/forms/{id}/receipts/send", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			IDs []string `json:"ids"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.SendReceipts(v.Login, r.PathValue("id"), in.IDs)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/forms/{id}/receipts/mark", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ReceiptMarkInput
		if decode(w, r, &in) {
			res, err := h.svc.MarkReceipts(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, res, err)
		}
	}))
}

// registerCRMHomeRoutes serves the dashboard, the notifications and the
// settings.
func (h *Handler) registerCRMHomeRoutes(mux Router) {
	read, write, admin := h.read, h.write, h.admin

	mux.HandleFunc("GET "+Prefix+"/crm/dashboard", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		dq := model.DashboardQuery{From: q.Get("from"), To: q.Get("to"), PipelineIDs: service.SplitList(q["pipeline_id"]),
			Owners: service.SplitList(q["owner"]), Sources: service.SplitList(q["source"])}
		for _, sg := range service.SplitList(q["segment"]) {
			dq.Segments = append(dq.Segments, model.Segment(sg))
		}
		out, err := h.svc.Dashboard(dq)
		reply(w, http.StatusOK, out, err)
	}))

	mux.HandleFunc("GET "+Prefix+"/crm/notifications", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		writeJSON(w, http.StatusOK, h.svc.Notifications(v.Login, r.URL.Query().Get("all") != ""))
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/notifications/seen", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			IDs []string `json:"ids"`
		}
		if decode(w, r, &in) {
			n, err := h.svc.SeeNotifications(v.Login, in.IDs)
			reply(w, http.StatusOK, map[string]int{"seen": n}, err)
		}
	}))
	mux.HandleFunc("PUT "+Prefix+"/crm/settings", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.CRMSettings
		if decode(w, r, &in) {
			st, err := h.svc.SetCRMSettings(v.Login, in)
			reply(w, http.StatusOK, st.CRM, err)
		}
	}))
}
