package api

import (
	"net/http"
	"strconv"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The newsletter routes (docs/design/crm.md, "REST"): campaigns for the
// writers, senders and the suppression list for the admins, the
// deliverability report for everyone.

func (h *Handler) registerCampaigns(mux *http.ServeMux) {
	h.registerCampaignRoutes(mux)
	h.registerSendingRoutes(mux)
}

// registerCampaignRoutes serves the campaigns themselves: editing, previews and sending.
func (h *Handler) registerCampaignRoutes(mux *http.ServeMux) {
	read, write := h.read, h.write
	base := Prefix + "/crm/campaigns"

	mux.HandleFunc("GET "+base, read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.CampaignList())
	}))
	mux.HandleFunc("POST "+base, write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.CampaignInput
		if decode(w, r, &in) {
			if in.Audience != nil && in.Audience.LegitimateInterest && !v.CanAdmin {
				WriteProblem(w, http.StatusForbidden, "adminRequired", "Only an admin sends a campaign to people with a legitimate interest.")
				return
			}
			c, err := h.svc.CreateCampaign(v.Login, in)
			reply(w, http.StatusCreated, c, err)
		}
	}))
	mux.HandleFunc("GET "+base+"/design", read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.CampaignDesign())
	}))
	mux.HandleFunc("POST "+base+"/audience", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		var in model.Audience
		if decode(w, r, &in) {
			p, err := h.svc.PreviewAudience("", &in)
			reply(w, http.StatusOK, p, err)
		}
	}))
	mux.HandleFunc("GET "+base+"/{id}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		c, err := h.svc.Campaign(r.PathValue("id"))
		reply(w, http.StatusOK, c, err)
	}))
	mux.HandleFunc("PATCH "+base+"/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.CampaignInput
		if decode(w, r, &in) {
			if in.Audience != nil && !v.CanAdmin {
				cur, err := h.svc.Campaign(r.PathValue("id"))
				if err == nil && in.Audience.LegitimateInterest != cur.Audience.LegitimateInterest {
					WriteProblem(w, http.StatusForbidden, "adminRequired", "Only an admin sends a campaign to people with a legitimate interest.")
					return
				}
			}
			c, err := h.svc.UpdateCampaign(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, c, err)
		}
	}))
	mux.HandleFunc("DELETE "+base+"/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteCampaign(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("PUT "+base+"/{id}/blocks", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Blocks    []model.Block `json:"blocks"`
			Subject   *string       `json:"subject,omitempty"`
			Preheader *string       `json:"preheader,omitempty"`
		}
		if decode(w, r, &in) {
			p, err := h.svc.SetCampaignBlocks(v.Login, r.PathValue("id"), in.Blocks, in.Subject, in.Preheader)
			reply(w, http.StatusOK, p, err)
		}
	}))
	mux.HandleFunc("GET "+base+"/{id}/recipients", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		p, err := h.svc.CampaignRecipients(r.PathValue("id"), q.Get("status"), offset, limit)
		reply(w, http.StatusOK, p, err)
	}))
	mux.HandleFunc("GET "+base+"/{id}/audience", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		p, err := h.svc.PreviewAudience(r.PathValue("id"), nil)
		reply(w, http.StatusOK, p, err)
	}))
	mux.HandleFunc("GET "+base+"/{id}/preview", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		p, err := h.svc.PreviewCampaign(r.PathValue("id"))
		reply(w, http.StatusOK, p, err)
	}))
	mux.HandleFunc("GET "+base+"/{id}/lint", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		c, err := h.svc.LintCampaign(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, c, err)
	}))
	mux.HandleFunc("POST "+base+"/{id}/test", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			To []string `json:"to"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.TestSendCampaign(r.Context(), v.Login, r.PathValue("id"), in.To)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("POST "+base+"/{id}/schedule", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			At string `json:"at,omitempty"`
		}
		if decode(w, r, &in) {
			c, err := h.svc.ScheduleCampaign(r.Context(), v.Login, r.PathValue("id"), in.At)
			reply(w, http.StatusOK, c, err)
		}
	}))
	mux.HandleFunc("POST "+base+"/{id}/cancel", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		c, err := h.svc.CancelCampaign(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, c, err)
	}))
}

// registerSendingRoutes serves the senders, the suppression list, the seed
// tests and the deliverability report.
func (h *Handler) registerSendingRoutes(mux *http.ServeMux) {
	read, write, admin := h.read, h.write, h.admin
	base := Prefix + "/crm/campaigns"

	mux.HandleFunc("GET "+Prefix+"/crm/senders", read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.Senders())
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/senders", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.SenderIdentity
		if decode(w, r, &in) {
			s, err := h.svc.PutSender(v.Login, in)
			reply(w, http.StatusOK, s, err)
		}
	}))
	mux.HandleFunc("PUT "+Prefix+"/crm/senders/{id}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.SenderIdentity
		if decode(w, r, &in) {
			in.ID = r.PathValue("id")
			s, err := h.svc.PutSender(v.Login, in)
			reply(w, http.StatusOK, s, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/senders/{id}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteSender(v.Login, r.PathValue("id")))
	}))

	mux.HandleFunc("GET "+Prefix+"/crm/suppressions", read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.Suppressions())
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/suppressions", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Email  string                  `json:"email"`
			Reason model.SuppressionReason `json:"reason,omitempty"`
		}
		if decode(w, r, &in) {
			s, err := h.svc.Suppress(v.Login, in.Email, in.Reason)
			reply(w, http.StatusCreated, s, err)
		}
	}))
	// Lifting a suppression needs a reason and a confirmation in the body;
	// the entry stays on the list as history.
	mux.HandleFunc("DELETE "+Prefix+"/crm/suppressions/{email}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.UnsuppressInput
		if r.ContentLength != 0 && !decode(w, r, &in) {
			return
		}
		replyEmpty(w, h.svc.Unsuppress(v.Login, r.PathValue("email"), in))
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/deliverability/resume", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Reason string `json:"reason"`
		}
		if decode(w, r, &in) {
			rep, err := h.svc.ResumeSending(r.Context(), v.Login, in.Reason)
			reply(w, http.StatusOK, rep, err)
		}
	}))
	mux.HandleFunc("POST "+base+"/{id}/seed-test", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		c, err := h.svc.SeedTestCampaign(r.Context(), v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, map[string]any{"seeds": orEmptySeeds(c.Seeds)}, err)
	}))

	mux.HandleFunc("GET "+Prefix+"/crm/deliverability", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.Deliverability(r.Context(), r.URL.Query().Get("refresh") == "1"))
	}))
}

func orEmptySeeds(xs []model.SeedResult) []model.SeedResult {
	if xs == nil {
		return []model.SeedResult{}
	}
	return xs
}
