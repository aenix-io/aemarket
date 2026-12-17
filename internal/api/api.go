// Package api serves the sales module's REST surface under /api/:
// JSON in and out, RFC 9457 problems, every route guarded by the visitor's
// rights on the sales repository.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Visitor is who calls and what they may do with the sales repository.
type Visitor = service.Visitor

// Authorizer decides a request's visitor; an error means not signed in.
type Authorizer func(r *http.Request) (Visitor, error)

// Prefix is where the routes live: aeman forwards /api/x/<name>/… unchanged.
const Prefix = "/api"

// Handler serves /api.
type Handler struct {
	svc  *service.Service
	auth Authorizer
	// PublicURL is aeman's address as visitors reach it, for the mailbox
	// sign-in's return address; empty reads it from the request.
	PublicURL string
	AemanURL  string
}

// NewHandler builds the REST surface over the service.
func NewHandler(svc *service.Service, auth Authorizer) *Handler {
	return &Handler{svc: svc, auth: auth}
}

// problem is the board's problem+json shape (RFC 9457), so one client
// reads the errors of both surfaces.
type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
	Code   string `json:"code"`
}

// WriteProblem answers an RFC 9457 problem with a stable code.
func WriteProblem(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: detail, Code: code})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	if e, ok := service.AsError(err); ok {
		WriteProblem(w, e.Status, e.Code, e.Detail)
		return
	}
	WriteProblem(w, http.StatusInternalServerError, "internal", err.Error())
}

// StateResponse is GET /api/state.
type StateResponse struct {
	model.View
	Me string `json:"me"`
	// Role is the visitor's: admin, editor, viewer or reviewer (who sees
	// only the CFP review, and an empty state).
	Role      string        `json:"role"`
	CanAdmin  bool          `json:"can_admin"`
	AemanURL  string        `json:"aeman_url,omitempty"`
	CanWrite  bool          `json:"can_write"`
	Pipedrive PipedriveInfo `json:"pipedrive"`
	// Connectors says which outside services are switched on.
	Connectors connectors.Capabilities `json:"connectors"`
}

// PipedriveInfo says whether Pipedrive is connected and where.
type PipedriveInfo struct {
	Configured bool   `json:"configured"`
	URL        string `json:"url,omitempty"`
	ReadOnly   bool   `json:"read_only,omitempty"`
}

// Register adds the routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	h.registerReads(mux)
	h.registerCompanies(mux)
	h.registerPeople(mux)
	h.registerRecords(mux)
	h.registerAdmin(mux)
	h.registerV2(mux)
	h.registerV3(mux)
	h.registerV4(mux)
	h.registerPrep(mux)
	h.registerCRM(mux)
	h.registerContent(mux)
	h.registerPublish(mux)
	h.registerOps(mux)
	h.registerAudit(mux)
	mux.HandleFunc(Prefix+"/", func(w http.ResponseWriter, r *http.Request) {
		WriteProblem(w, http.StatusNotFound, "unknownRoute", "no such route: "+r.Method+" "+r.URL.Path)
	})
}

// route is a handler that knows its visitor.
type route func(http.ResponseWriter, *http.Request, Visitor)

func (h *Handler) read(fn route) http.HandlerFunc  { return h.guard(false, fn) }
func (h *Handler) write(fn route) http.HandlerFunc { return h.guard(true, fn) }

// reviewing guards a route a visitor with only the reviewer role reaches
// too (the CFP review); the handler narrows what such a visitor sees.
func (h *Handler) reviewing(write bool, fn route) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := h.auth(r)
		switch {
		case err != nil:
			WriteProblem(w, http.StatusUnauthorized, "notAuthenticated", "not authenticated: "+err.Error())
		case v.OnlyReviewer():
			fn(w, r.WithContext(context.WithValue(r.Context(), visitorKey{}, v)), v)
		default:
			h.guard(write, fn)(w, r)
		}
	}
}

// Access is GET /api/access: what the signed-in visitor may do with
// the sales repository. aeman asks it to decide whether to draw the header
// link; it answers for anyone signed in, a visitor without a seat included,
// with their own login and role (admin, editor, viewer, reviewer or ""
// without a seat). The policy itself is the admins' (/api/access/policy).
type Access struct {
	Read  bool   `json:"read"`
	Write bool   `json:"write"`
	Login string `json:"login"`
	Role  string `json:"role"`
}

func (h *Handler) registerReads(mux *http.ServeMux) {
	read := h.read

	mux.HandleFunc("GET "+Prefix+"/access", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.auth(r)
		if err != nil {
			WriteProblem(w, http.StatusUnauthorized, "notAuthenticated", "not authenticated: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, Access{Read: v.CanRead, Write: v.CanRead && v.CanWrite, Login: v.Login, Role: v.Role()})
	})

	mux.HandleFunc("GET "+Prefix+"/state", h.reviewing(false, func(w http.ResponseWriter, _ *http.Request, v Visitor) {
		if v.OnlyReviewer() {
			writeJSON(w, http.StatusOK, StateResponse{View: h.svc.ReviewerView(), Me: v.Login, Role: v.Role()})
			return
		}
		ok, url := h.svc.PipedriveInfo()
		writeJSON(w, http.StatusOK, StateResponse{View: h.svc.View(), Me: v.Login, Role: v.Role(), CanAdmin: v.CanAdmin, AemanURL: h.AemanURL, CanWrite: v.CanWrite, Pipedrive: PipedriveInfo{Configured: ok, URL: url, ReadOnly: h.svc.PipedriveReadOnly},
			Connectors: h.svc.Connectors()})
	}))
	mux.HandleFunc("GET "+Prefix+"/progress", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		weeks, _ := strconv.Atoi(r.URL.Query().Get("weeks"))
		p, err := h.svc.Progress(r.URL.Query().Get("segment"), weeks)
		reply(w, http.StatusOK, p, err)
	}))
	mux.HandleFunc("GET "+Prefix+"/pipeline", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		rep, err := h.svc.Report(r.Context(), r.URL.Query().Get("refresh") != "")
		reply(w, http.StatusOK, rep, err)
	}))
}

func (h *Handler) registerCompanies(mux *http.ServeMux) {
	write := h.write

	mux.HandleFunc("POST "+Prefix+"/companies", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.CompanyInput
		if decode(w, r, &in) {
			c, err := h.svc.CreateCompany(v.Login, in)
			reply(w, http.StatusCreated, c, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/companies/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.CompanyInput
		if decode(w, r, &in) {
			c, err := h.svc.UpdateCompany(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, c, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/companies/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteCompany(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+Prefix+"/companies/{id}/pass", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Research bool   `json:"research"`
			People   bool   `json:"people"`
			Note     string `json:"note"`
		}
		if decode(w, r, &in) {
			c, err := h.svc.Pass(v.Login, r.PathValue("id"), in.Research, in.People, in.Note)
			reply(w, http.StatusOK, c, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/companies/{id}/push", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			PersonIDs []string `json:"person_ids"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.Push(r.Context(), v.Login, r.PathValue("id"), in.PersonIDs)
			reply(w, http.StatusOK, res, err)
		}
	}))
}

func (h *Handler) registerPeople(mux *http.ServeMux) {
	write := h.write

	mux.HandleFunc("POST "+Prefix+"/people", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.PersonInput
		if decode(w, r, &in) {
			p, err := h.svc.CreatePerson(v.Login, in)
			reply(w, http.StatusCreated, p, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/people/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.PersonInput
		if decode(w, r, &in) {
			p, err := h.svc.UpdatePerson(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, p, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/people/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeletePerson(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+Prefix+"/people/{id}/move", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.MoveInput
		if decode(w, r, &in) {
			p, err := h.svc.MovePerson(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, p, err)
		}
	}))
}

func (h *Handler) registerRecords(mux *http.ServeMux) {
	write := h.write

	mux.HandleFunc("POST "+Prefix+"/touches", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.TouchInput
		if decode(w, r, &in) {
			t, err := h.svc.LogTouch(v.Login, in)
			reply(w, http.StatusCreated, t, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/touches/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteTouch(v.Login, r.PathValue("id")))
	}))

	mux.HandleFunc("POST "+Prefix+"/signals", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.SignalInput
		if !decode(w, r, &in) {
			return
		}
		res, err := h.svc.AddSignals(v.Login, "manual", []service.SignalInput{in})
		switch {
		case err != nil:
			writeErr(w, err)
		case len(res.Posts) > 0:
			// A person's LinkedIn post went to the person's row.
			writeJSON(w, http.StatusOK, map[string]any{"post": res.Posts[0]})
		case len(res.Added) == 0:
			detail := "not recorded"
			if len(res.Skipped) > 0 {
				detail = res.Skipped[0]
			}
			WriteProblem(w, http.StatusConflict, "signalRefused", detail)
		default:
			writeJSON(w, http.StatusCreated, res.Added[0])
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/signals/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.SignalInput
		if decode(w, r, &in) {
			x, err := h.svc.UpdateSignal(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/signals/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteSignal(v.Login, r.PathValue("id")))
	}))

	mux.HandleFunc("POST "+Prefix+"/events", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.EventInput
		if decode(w, r, &in) {
			e, err := h.svc.CreateEvent(v.Login, in)
			reply(w, http.StatusCreated, e, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/events/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.EventPatch
		if decode(w, r, &in) {
			e, err := h.svc.UpdateEvent(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, e, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/events/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteEvent(v.Login, r.PathValue("id")))
	}))
}

func (h *Handler) registerAdmin(mux *http.ServeMux) {
	write := h.write

	// The body is laid over the settings on record, except the fx table: a
	// table given replaces the one on record (a currency left out or set to
	// null is removed), and fx_dates are the service's to stamp.
	mux.HandleFunc("PATCH "+Prefix+"/settings", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		in := struct {
			model.Settings
			FX      map[string]*float64 `json:"fx"`
			FXDates json.RawMessage     `json:"fx_dates"`
		}{Settings: h.svc.Settings()}
		if decode(w, r, &in) {
			st := in.Settings
			st.FX = nil
			if in.FX != nil {
				st.FX = map[string]float64{}
				for code, rate := range in.FX {
					if rate != nil {
						st.FX[code] = *rate
					}
				}
			}
			out, err := h.svc.UpdateSettings(v.Login, st)
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/import", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			CSV     string `json:"csv"`
			Segment string `json:"segment"`
			Tier    int    `json:"tier"`
			DryRun  bool   `json:"dry_run"`
		}
		if decode(w, r, &in) {
			plan, err := h.svc.ImportCSV(v.Login, in.CSV, in.Segment, in.Tier, in.DryRun)
			reply(w, http.StatusOK, plan, err)
		}
	}))
}

// guard admits a visitor who may read (and, for a write, write) the sales
// repository.
func (h *Handler) guard(write bool, fn route) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := h.auth(r)
		switch {
		case err != nil:
			WriteProblem(w, http.StatusUnauthorized, "notAuthenticated", "not authenticated: "+err.Error())
		case !v.CanRead:
			WriteProblem(w, http.StatusForbidden, "noSalesAccess", "this account cannot read the sales repository")
		case write && !v.CanWrite:
			WriteProblem(w, http.StatusForbidden, "readOnly", "this account can read the sales repository but not write to it")
		default:
			fn(w, r.WithContext(context.WithValue(r.Context(), visitorKey{}, v)), v)
		}
	}
}

type visitorKey struct{}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			WriteProblem(w, http.StatusRequestEntityTooLarge, "tooLarge", "the body is too large")
			return false
		}
		WriteProblem(w, http.StatusBadRequest, "badJSON", "the body is not the JSON this route takes: "+err.Error())
		return false
	}
	return true
}

func reply(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, status, v)
}

func replyEmpty(w http.ResponseWriter, err error) {
	if err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// registerV2 adds the score history, the content made for targets and the
// feedback on the interface.
func (h *Handler) registerV2(mux *http.ServeMux) {
	read, write := h.read, h.write

	mux.HandleFunc("GET "+Prefix+"/history", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		weeks, _ := strconv.Atoi(q.Get("weeks"))
		hist, err := h.svc.History(q.Get("company_id"), q.Get("person_id"), weeks)
		reply(w, http.StatusOK, hist, err)
	}))

	mux.HandleFunc("GET "+Prefix+"/content", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.ContentFor(r.URL.Query().Get("target")))
	}))
	mux.HandleFunc("POST "+Prefix+"/content", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ContentInput
		if decode(w, r, &in) {
			c, err := h.svc.CreateContent(v.Login, in)
			reply(w, http.StatusCreated, c, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/content/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ContentInput
		if decode(w, r, &in) {
			c, err := h.svc.UpdateContent(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, c, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/content/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteContent(v.Login, r.PathValue("id")))
	}))

	mux.HandleFunc("GET "+Prefix+"/feedback", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		list, err := h.svc.FeedbackList(r.URL.Query().Get("status"))
		reply(w, http.StatusOK, list, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/feedback", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.FeedbackInput
		if decode(w, r, &in) {
			f, err := h.svc.CreateFeedback(v.Login, in)
			reply(w, http.StatusCreated, f, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/feedback/{id}/replies", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Text string `json:"text"`
		}
		if decode(w, r, &in) {
			f, err := h.svc.ReplyFeedback(v.Login, r.PathValue("id"), in.Text)
			reply(w, http.StatusOK, f, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/feedback/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Status string `json:"status"`
			Reply  string `json:"reply"`
		}
		if decode(w, r, &in) {
			f, err := h.svc.SetFeedbackStatus(v.Login, r.PathValue("id"), in.Status, in.Reply)
			reply(w, http.StatusOK, f, err)
		}
	}))
}
