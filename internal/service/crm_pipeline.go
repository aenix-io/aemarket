package service

import (
	"context"
	"sort"
	"time"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The Dream 100 Pipeline screen (GET /api/pipeline, the MCP tool
// sales_pipeline): the deals of aemarket's own CRM, in the report currency
// — open and weighted pipeline, new pipeline, won and lost, win rate,
// forecast by close month, deals by stage, and the deals that came from the
// outreach. Pipedrive is no longer read here: after the migration it is only
// the source of the one-off import. The CRM's records are mapped onto the
// report's inputs and model.BuildReport derives the rest, so the screen and
// the tool keep their shape; each listed deal's url is the deal's page in
// the CRM.

// Report derives the pipeline report from the CRM's deals as they stand.
// It never fails: an empty CRM gives a report of zeros. refresh is kept for
// the route's ?refresh and does nothing, as nothing is cached.
func (s *Service) Report(_ context.Context, _ bool) (model.Report, error) {
	return crmPipelineReport(s.store.Data(), s.Now().UTC()), nil
}

// crmDealPath is a CRM deal's page in the interface.
func crmDealPath(id string) string { return "/crm/deals/" + id }

// crmPipelineReport maps the CRM's pipelines, stages and deals onto the
// report's inputs. Leads stand outside the pipelines and are left out; an
// archived pipeline shows only while open deals stand on it; a closed deal
// is valued at the rate fixed at its close, an open one at today's rate.
func crmPipelineReport(d model.Dataset, now time.Time) model.Report {
	st := d.Settings.Normalized()
	cur := st.Currency
	unknown := map[string]bool{}

	var deals []model.Deal
	openOn := map[string]bool{}
	for _, x := range model.DealsWithoutProposals(d) {
		if x.Status == model.DealLead {
			continue
		}
		deals = append(deals, x)
		if x.Status == model.DealOpen {
			openOn[x.PipelineID] = true
		}
	}
	sort.SliceStable(deals, func(i, j int) bool { return deals[i].ID < deals[j].ID })

	pdPipes, pdStages, pipeID, stageID := reportPipelines(d, openOn)

	companies := map[string]string{}
	for _, c := range d.Companies {
		companies[c.ID] = c.Name
	}
	pdDeals := make([]model.PDDeal, 0, len(deals))
	ids := make([]string, 0, len(deals))
	byID := map[string]int64{}
	byPipedrive := map[int]int64{}
	for i, x := range deals {
		n := int64(i + 1)
		ids = append(ids, x.ID)
		byID[x.ID] = n
		if x.PipedriveID != 0 {
			byPipedrive[x.PipedriveID] = n
		}
		raw := x.Amount
		if t, ok := x.ItemsTotal(); ok {
			raw = t
		}
		pd := model.PDDeal{
			ID: n, Title: x.Title, Value: dealValue(raw, x, st, unknown), Currency: cur, Status: string(x.Status),
			PipelineID: pipeID[x.PipelineID], StageID: stageID[x.PipelineID+"\x00"+x.StageID],
			AddTime: pdMoment(x.CreatedAt), WonTime: pdMoment(x.WonAt), LostTime: pdMoment(x.LostAt),
			ExpectedCloseDate: pdDay(x.ExpectedClose), LostReason: x.LostReason, OrgName: companies[x.CompanyID], OwnerName: x.Owner,
		}
		if x.Probability != nil {
			p := float64(*x.Probability)
			pd.Probability = &p
		}
		pd.StageChangeTime = pd.AddTime
		if k := len(x.StageHistory); k > 0 {
			if m := pdMoment(x.StageHistory[k-1].At); m != "" {
				pd.StageChangeTime = m
			}
		}
		pdDeals = append(pdDeals, pd)
	}

	// The deals that came from the outreach: opened by "Create deal", or
	// handed to Pipedrive before the move and imported since.
	from := map[int64]string{}
	for _, c := range d.Companies {
		if c.Pipedrive == nil {
			continue
		}
		if n, ok := byID[c.Pipedrive.CRMDealID]; ok && c.Pipedrive.CRMDealID != "" {
			from[n] = c.ID
		} else if n, ok := byPipedrive[int(c.Pipedrive.DealID)]; ok && c.Pipedrive.DealID != 0 {
			from[n] = c.ID
		}
	}
	url := func(n int64) string {
		if n < 1 || int(n) > len(ids) {
			return ""
		}
		return crmDealPath(ids[n-1])
	}
	r := model.BuildReport(pdPipes, pdStages, pdDeals, st, now, from, url)
	for c := range unknown {
		r.UnknownCurrencies = append(r.UnknownCurrencies, c)
	}
	sort.Strings(r.UnknownCurrencies)
	return r
}

// dealValue is a deal's amount in the report currency: a closed deal at the
// rate fixed at its close, else at today's rate, at par and flagged without
// one.
func dealValue(raw float64, x model.Deal, st model.Settings, unknown map[string]bool) float64 {
	if x.Currency == "" || x.Currency == st.Currency {
		return raw
	}
	if f := x.ClosedFX; f != nil && f.Report == st.Currency && f.Rate > 0 && (x.Status == model.DealWon || x.Status == model.DealLost) {
		return raw * f.Rate
	}
	if rate, ok := st.FX[x.Currency]; ok && rate > 0 {
		return raw * rate
	}
	unknown[x.Currency] = true
	return raw
}

// pdMoment writes a CRM moment — RFC 3339 as the application stamps it,
// "YYYY-MM-DD HH:MM:SS" as imported, or a plain day — the way the report
// reads it, in UTC; empty when unset or unreadable.
func pdMoment(s string) string {
	const layout = "2006-01-02 15:04:05"
	if s == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format(layout)
	}
	if _, err := time.Parse(layout, s); err == nil {
		return s
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format(layout)
	}
	return ""
}

// pdDay is a plain day, or empty.
func pdDay(s string) string {
	if len(s) >= 10 {
		if _, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return s[:10]
		}
	}
	return ""
}

// reportPipelines maps the pipelines (archived ones only when they still
// hold open deals) and their open stages to the report's numbered ones;
// stageID is keyed by the pipeline and the stage id, NUL-separated.
func reportPipelines(d model.Dataset, openOn map[string]bool) (pdPipes []model.PDPipeline, pdStages []model.PDStage,
	pipeID, stageID map[string]int64) {
	pipes := append([]model.Pipeline(nil), d.CRM.Config.Pipelines...)
	sort.SliceStable(pipes, func(i, j int) bool { return pipes[i].Order < pipes[j].Order })
	pipeID, stageID = map[string]int64{}, map[string]int64{}
	var nextStage int64
	for _, p := range pipes {
		if p.Kind == model.PipelineCFP || p.Archived && !openOn[p.ID] {
			continue
		}
		id := int64(len(pdPipes) + 1)
		pipeID[p.ID] = id
		pdPipes = append(pdPipes, model.PDPipeline{ID: id, Name: p.Name})
		for i, sg := range p.Stages {
			if !sg.IsKind(model.StageOpen) {
				continue
			}
			nextStage++
			stageID[p.ID+"\x00"+sg.ID] = nextStage
			pdStages = append(pdStages, model.PDStage{ID: nextStage, PipelineID: id, Name: sg.Name, Order: i, Probability: float64(sg.Probability)})
		}
	}
	return pdPipes, pdStages, pipeID, stageID
}
