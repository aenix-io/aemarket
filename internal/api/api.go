// Package api serves the sales module's REST surface under /api/:
// JSON in and out, RFC 9457 problems, every route guarded by the visitor's
// rights on the sales repository.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/service"
	pproblem "github.com/aenix-io/aemarket/pkg/platform/problem"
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
	// Products are the sibling products the shell may list in the sidebar
	// (AEMARKET_PRODUCTS).
	Products []Product
	// cache keeps the encoded answers of the large reads (state_cache.go).
	cache encoded
}

// Product is a sibling product on the same sign-in, such as the finance
// portal. The shell lists it in the sidebar when GET Access, asked with the
// visitor's cookies, answers 200 with a role.
type Product struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Icon is a name of the UI kit's icon set.
	Icon string `json:"icon"`
	// URL is the product's UI; Access its GET /api/access.
	URL    string `json:"url"`
	Access string `json:"access"`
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
	// Debug keeps what the detail leaves out for people: the Go error,
	// the setting or environment variable to set, the raw value. The
	// interface shows it to administrators only.
	Debug string `json:"debug,omitempty"`
}

// WriteProblem answers an RFC 9457 problem with a stable code; the detail
// is made a sentence.
func WriteProblem(w http.ResponseWriter, status int, code, detail string) {
	WriteProblemDebug(w, status, code, detail, "")
}

// WriteProblemDebug answers a problem with technical details for
// administrators besides the sentence for people.
func WriteProblemDebug(w http.ResponseWriter, status int, code, detail, debug string) {
	pproblem.WriteDebug(w, status, code, service.Sentence(detail), debug)
}

// internalDetail is what people read when the server fails unexpectedly.
const internalDetail = "Something went wrong on the server. Try again; if it keeps happening, tell an administrator."

func writeJSON(w http.ResponseWriter, status int, v any) { pproblem.JSON(w, status, v) }

func writeErr(w http.ResponseWriter, err error) {
	if e, ok := model.AsStrategyInvalid(err); ok {
		writeStrategyInvalid(w, e)
		return
	}
	if c, ok := service.AsConflict(err); ok {
		writeConflict(w, c)
		return
	}
	if e, ok := service.AsError(err); ok {
		WriteProblemDebug(w, e.Status, e.Code, e.Detail, e.Debug)
		return
	}
	WriteProblemDebug(w, http.StatusInternalServerError, "internal", internalDetail, err.Error())
}

// conflictProblem is the 409 an edit made on an older version gets: the
// problem, who changed the record, the fields both changed and the record
// as it is now, so the client can show it or resend on its version.
type conflictProblem struct {
	problem
	By      string   `json:"by,omitempty"`
	Fields  []string `json:"fields,omitempty"`
	Version string   `json:"version"`
	Current any      `json:"current"`
}

func writeConflict(w http.ResponseWriter, c *service.ConflictError) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(conflictProblem{
		problem: problem{Type: "about:blank", Title: http.StatusText(http.StatusConflict), Status: http.StatusConflict, Detail: c.Error(), Code: "recordChanged"},
		By:      c.By, Fields: c.Fields, Version: c.Version, Current: c.Current,
	})
}

// StateResponse is GET /api/state.
type StateResponse struct {
	model.View
	Me string `json:"me"`
	// Role is the visitor's: admin, editor, viewer or reviewer (who sees
	// only the CFP review, and an empty state).
	Role     string `json:"role"`
	CanAdmin bool   `json:"can_admin"`
	AemanURL string `json:"aeman_url,omitempty"`
	CanWrite bool   `json:"can_write"`
	// CanStrategyRead and CanStrategyWrite are the Strategy section's rights.
	CanStrategyRead  bool          `json:"can_strategy_read,omitempty"`
	CanStrategyWrite bool          `json:"can_strategy_write,omitempty"`
	Pipedrive        PipedriveInfo `json:"pipedrive"`
	// Locale and TimeZone are what the interface writes dates, times,
	// numbers and money in: the workspace's settings and the server's
	// AEMARKET_TZ (empty when the server runs in its system zone).
	Locale   string `json:"locale"`
	TimeZone string `json:"time_zone,omitempty"`
	// Connectors says which outside services are switched on.
	Connectors connectors.Capabilities `json:"connectors"`
	// UserNames maps a login to the display name the access policy gives
	// it; a login without one is shown as is.
	UserNames map[string]string `json:"user_names"`
	// Users are the logins who can work on the data, for the owner
	// filters and "Prepared for" before any task is theirs.
	Users []string `json:"users"`
}

// PipedriveInfo says whether Pipedrive is connected and where.
type PipedriveInfo struct {
	Configured bool   `json:"configured"`
	URL        string `json:"url,omitempty"`
	ReadOnly   bool   `json:"read_only,omitempty"`
}

// Router takes routes: an *http.ServeMux, or one that also lists them.
type Router interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// ActionRoutes are the values of {action} each route that ends in it
// serves. The routes refuse any other, so the list is complete; the MCP
// parity test expands the routes with it.
var ActionRoutes = map[string][]string{
	"POST " + Prefix + "/sequences/{company}/{action}":   {"start", "pause", "resume", "switch", "task-done"},
	"POST " + Prefix + "/content/variants/{id}/{action}": {"submit", "approve", "unapprove", "schedule", "retry", "published", "reset", "prepare"},
	"POST " + Prefix + "/content/accounts/{id}/{action}": {"refresh", "login"},
}

// listed refuses an action ActionRoutes does not name.
func listed(fn route) route {
	return func(w http.ResponseWriter, r *http.Request, v Visitor) {
		if !slices.Contains(ActionRoutes[r.Pattern], r.PathValue("action")) {
			WriteProblem(w, http.StatusNotFound, "unknownRoute", "no such action: "+r.PathValue("action"))
			return
		}
		fn(w, r, v)
	}
}

// Register adds the routes to mux.
func (h *Handler) Register(mux Router) {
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
	h.registerMerge(mux)
	h.registerAudit(mux)
	h.registerAttribution(mux)
	h.registerPersonDeal(mux)
	h.registerStrategy(mux)
	mux.HandleFunc(Prefix+"/", func(w http.ResponseWriter, r *http.Request) {
		WriteProblemDebug(w, http.StatusNotFound, "unknownRoute", "This address does not lead anywhere. Go back and try again.", "no such route: "+r.Method+" "+r.URL.Path)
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
	// StrategyRead and StrategyWrite are the rights of the Strategy section.
	StrategyRead  bool `json:"strategy_read,omitempty"`
	StrategyWrite bool `json:"strategy_write,omitempty"`
}

func (h *Handler) registerReads(mux Router) {
	read := h.read

	mux.HandleFunc("GET "+Prefix+"/access", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.auth(r)
		if err != nil {
			WriteProblemDebug(w, http.StatusUnauthorized, "notAuthenticated", notSignedIn, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, Access{Read: v.CanRead, Write: v.CanRead && v.CanWrite, Login: v.Login, Role: v.Role(),
			StrategyRead: v.CanStrategyRead, StrategyWrite: v.CanStrategyWrite})
	})

	h.registerCached(mux)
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

func (h *Handler) registerCompanies(mux Router) {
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
			in.BaseVersion = service.BaseVersion(r.Header.Get("If-Match"), in.BaseVersion)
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

func (h *Handler) registerPeople(mux Router) {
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
			in.BaseVersion = service.BaseVersion(r.Header.Get("If-Match"), in.BaseVersion)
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

func (h *Handler) registerRecords(mux Router) {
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

func (h *Handler) registerAdmin(mux Router) {
	write := h.write

	// The body is laid over the settings on record, except the fx table: a
	// table given replaces the one on record (a currency left out or set to
	// null is removed), and fx_dates are the service's to stamp.
	mux.HandleFunc("PATCH "+Prefix+"/settings", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		before := h.svc.Settings()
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
			// The sending settings (the newsletter's and the sequences') are
			// compliance settings: only an admin changes them.
			if !v.CanAdmin && !service.SameSendingSettings(before, st) {
				WriteProblem(w, http.StatusForbidden, "adminRequired", "Only an admin changes the sending settings of campaigns and mail.")
				return
			}
			out, err := h.svc.UpdateSettings(v.Login, st)
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/import", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			CSV        string `json:"csv"`
			Segment    string `json:"segment"`
			Tier       int    `json:"tier"`
			DryRun     bool   `json:"dry_run"`
			LegalBasis string `json:"legal_basis"`
			LegalNote  string `json:"legal_note"`
		}
		if decode(w, r, &in) {
			basis, err := service.ImportBasis(in.LegalBasis, in.LegalNote)
			if err != nil {
				reply(w, http.StatusOK, nil, err)
				return
			}
			plan, err := h.svc.ImportCSVWithBasis(v.Login, in.CSV, in.Segment, in.Tier, in.DryRun, basis)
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
			WriteProblemDebug(w, http.StatusUnauthorized, "notAuthenticated", notSignedIn, err.Error())
		case !v.CanRead:
			WriteProblem(w, http.StatusForbidden, "noSalesAccess", "Your account has no access to this workspace. Ask an administrator to give you access.")
		case write && !v.CanWrite:
			WriteProblem(w, http.StatusForbidden, "readOnly", "Your account can view this workspace but not change it. Ask an administrator for edit access.")
		default:
			fn(w, r.WithContext(context.WithValue(r.Context(), visitorKey{}, v)), v)
		}
	}
}

type visitorKey struct{}

// notSignedIn is what a visitor without a session reads.
const notSignedIn = "You are not signed in. Sign in and try again."

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			WriteProblemDebug(w, http.StatusRequestEntityTooLarge, "tooLarge", "This is more than the server takes at once. Make it shorter or send it in parts.", err.Error())
			return false
		}
		WriteProblemDebug(w, http.StatusBadRequest, "badJSON", badJSONDetail(err), err.Error())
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
func (h *Handler) registerV2(mux Router) {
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

// badJSONDetail says in words what is wrong with a body the decoder
// refused: the field and the kind of value it takes when the decoder
// names them, else that the values are not in the expected form.
func badJSONDetail(err error) string {
	var te *json.UnmarshalTypeError
	if errors.As(err, &te) && te.Field != "" {
		name := fieldWords(te.Field)
		if kind := valueKind(te.Type); kind != "" {
			return name + " must be " + kind + "."
		}
		return name + " is not in the form this screen expects. Reload the page and try again."
	}
	return "Some values are not in the form this screen expects. Reload the page and try again."
}

// fieldWords turns a JSON field path such as "line_items.0.unit_price" into
// words: "Unit price".
func fieldWords(path string) string {
	parts := strings.Split(path, ".")
	name := parts[len(parts)-1]
	for i := len(parts) - 1; i >= 0; i-- {
		if _, err := strconv.Atoi(parts[i]); err != nil {
			name = parts[i]
			break
		}
	}
	name = strings.TrimSuffix(name, "_id")
	name = strings.ReplaceAll(name, "_", " ")
	if name == "" {
		return "A value"
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// valueKind names the kind of value a Go type takes, with its article.
func valueKind(t reflect.Type) string {
	if t == nil {
		return ""
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "a whole number"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Bool:
		return "yes or no"
	case reflect.String:
		return "text"
	case reflect.Slice, reflect.Array:
		return "a list"
	case reflect.Map, reflect.Struct:
		return "a group of values"
	}
	return ""
}
