package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// registerStrategy serves the Strategy section. The server's guard lets
// only visitors with the strategy rights reach these routes, and the
// writes only those who may write the strategy (internal/server/access.go);
// the service checks the same rights again, for the tools that call it.
func (h *Handler) registerStrategy(mux Router) {
	// The view right is checked here; the strategy's own rights by the
	// guard and the service.
	strategy := h.read
	base := Prefix + "/strategy"
	year := func(w http.ResponseWriter, r *http.Request) (int, bool) {
		y, err := strconv.Atoi(r.PathValue("year"))
		if err != nil || y < 2000 || y > 2200 {
			WriteProblem(w, http.StatusNotFound, "strategyNotFound", "There is no strategy for this year.")
			return 0, false
		}
		return y, true
	}

	mux.HandleFunc("GET "+base, strategy(func(w http.ResponseWriter, _ *http.Request, v Visitor) {
		out, err := h.svc.StrategyYears(v)
		reply(w, http.StatusOK, out, err)
	}))
	mux.HandleFunc("GET "+base+"/{year}/dashboard", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		if y, ok := year(w, r); ok {
			out, err := h.svc.StrategyDashboard(v, y, r.URL.Query().Get("at"))
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("GET "+base+"/{year}/leadmap", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		y, ok := year(w, r)
		if !ok {
			return
		}
		q, err := leadMapQuery(r.URL.Query())
		if err != nil {
			WriteProblem(w, http.StatusUnprocessableEntity, "badQuery", err.Error())
			return
		}
		out, err := h.svc.StrategyLeadMap(v, y, q)
		reply(w, http.StatusOK, out, err)
	}))
	mux.HandleFunc("GET "+base+"/{year}/plan", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		if y, ok := year(w, r); ok {
			out, err := h.svc.StrategyPlan(v, y)
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("PUT "+base+"/{year}/plan", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.StrategyPlanInput
		if y, ok := year(w, r); ok && decode(w, r, &in) {
			out, err := h.svc.SetStrategyPlan(v, y, in)
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("POST "+base+"/{year}/plan/check", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.StrategyPlanInput
		if y, ok := year(w, r); ok && decode(w, r, &in) {
			probs, err := h.svc.CheckStrategyPlan(v, y, in)
			reply(w, http.StatusOK, map[string]any{"problems": probs}, err)
		}
	}))
	mux.HandleFunc("GET "+base+"/{year}/document", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		if y, ok := year(w, r); ok {
			out, err := h.svc.StrategyDocument(v, y)
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("PUT "+base+"/{year}/document", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.StrategyText
		if y, ok := year(w, r); ok && decode(w, r, &in) {
			out, err := h.svc.SetStrategyDocument(v, y, in.Text)
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("POST "+base+"/{year}/import", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.StrategyImportInput
		if y, ok := year(w, r); ok && decode(w, r, &in) {
			out, err := h.svc.ImportStrategy(v, y, in)
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("GET "+base+"/{year}/facts", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		if y, ok := year(w, r); ok {
			out, err := h.svc.StrategyFacts(v, y, r.URL.Query().Get("month"))
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("PATCH "+base+"/{year}/facts/{month}", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.StrategyFactsInput
		if y, ok := year(w, r); ok && decode(w, r, &in) {
			out, err := h.svc.SetStrategyFacts(v, y, r.PathValue("month"), in)
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("POST "+base+"/{year}/milestones/{id}", strategy(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.StrategyMarkInput
		if y, ok := year(w, r); ok && decode(w, r, &in) {
			out, err := h.svc.MarkStrategyMilestone(v, y, r.PathValue("id"), in)
			reply(w, http.StatusOK, out, err)
		}
	}))
}

// leadMapQuery reads the lead map's filters; a list takes several values
// or one with commas.
func leadMapQuery(v url.Values) (model.LeadMapQuery, error) {
	q := model.LeadMapQuery{From: v.Get("from"), To: v.Get("to"), Unit: v.Get("unit"),
		Channels: service.SplitList(v["channels"]), Cohorts: service.SplitList(v["cohorts"]), Regions: service.SplitList(v["regions"]),
		Kinds: service.SplitList(v["kinds"]), Pipelines: service.SplitList(v["pipelines"]), Statuses: service.SplitList(v["statuses"])}
	for _, l := range service.SplitList(v["levels"]) {
		n, err := strconv.Atoi(l)
		if err != nil || n < 0 {
			return q, errors.New("A level is a whole number from 0, not " + strconv.Quote(l) + ".")
		}
		q.Levels = append(q.Levels, n)
	}
	return q, nil
}

// writeStrategyInvalid answers a refused plan or facts file: a 422 problem
// with every problem found, each with its place, for the form to show
// beside the field.
func writeStrategyInvalid(w http.ResponseWriter, e *model.StrategyInvalid) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(struct {
		problem
		Problems []model.StrategyProblem `json:"problems"`
	}{
		problem:  problem{Type: "about:blank", Title: http.StatusText(http.StatusUnprocessableEntity), Status: http.StatusUnprocessableEntity, Detail: service.Sentence(e.Error()), Code: "strategyInvalid"},
		Problems: e.Problems,
	})
}
