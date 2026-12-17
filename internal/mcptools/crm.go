package mcptools

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// addCRM adds the CRM's tools: deals, their stages, activities, notes and
// the timeline of a record. Design: docs/design/crm.md.
func addCRM(s *mcp.Server, t *tools) {
	mcp.AddTool(s, &mcp.Tool{Name: "crm_deals", Description: "List the CRM's deals and leads, newest first, with what is derived from each: the amount in the report currency (amount_report), the effective probability (the deal's own, else its stage's), the weighted value, the forecast category, MRR and ARR, days in the stage, rotting (left in the stage longer than its rotting days), next_step_due and past_expected_close. Filters: status (lead, open, won, lost), pipeline_id, stage_id, owner, company_id (also as the partner), person_id, q (title substring), stale, due, limit. The pipelines and their stages are in the result's pipelines."}, t.crmDeals)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_deal", Description: "One deal with its derived numbers, its company and people by name, its pipeline and stages, and its timeline (activities, notes, mail, files and the touches of its people since it was created), newest first."}, t.crmDeal)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_create_deal", Description: "Open a deal or a lead. With handover true and a company_id, this is 'Create deal' for a company of the outreach: allowed only after one of its people answered commercially (a meeting booked or a proposal asked), it opens in the category's pipeline and stage with the people who replied (or person_ids) and a note of the history, and the company leaves the daily rotation; confirm with the user first. Otherwise: a title, a company_id or person_ids, and pipeline_id/stage_id for an open deal (without them it is a lead); amount and currency or line items (items: product from the products list, quantity, unit_price, discount_pct, billing), billing, contract_months, probability, forecast, expected_close, deal_type and source from the lists, next_step and next_step_at, and custom field values in fields."}, t.crmCreateDeal)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_update_deal", Description: "Edit a deal's fields (deal_id and only the fields to change; an empty string clears a field, probability -1 clears the owner's own). The stage changes with crm_move_deal, the status with crm_move_deal's outcome. Custom field values go in fields by key (null clears one)."}, t.crmUpdateDeal)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_move_deal", Description: "Move a deal to a stage (stage_id, and pipeline_id to change pipelines; a lead moved into a pipeline is converted), or close it with outcome won, lost (lost_reason from the list of lost reasons, lost_note optional) or reopen it (outcome reopen). A won or lost stage closes the deal; every move is kept in its stage history."}, t.crmMoveDeal)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_add_activity", Description: "Plan a task, call, meeting, email, deadline or lunch: subject, due (YYYY-MM-DD) and due_time (HH:MM), the deal_id, company_id and person_ids it is about, owner (the caller by default), note, location. Its owner is reminded at 09:00 of the due day (remind_at overrides it)."}, t.crmAddActivity)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_complete_activity", Description: "Mark an activity done (done false opens it again), with an optional note of the outcome. A done call, meeting or lunch with people logs a met touch with each of them."}, t.crmCompleteActivity)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_add_note", Description: "Add a note (Markdown body) to a deal, a company or people; pinned keeps it on top of the card."}, t.crmAddNote)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_timeline", Description: "The timeline of exactly one company_id, person_id or deal_id: activities, notes, mail threads, files, touches and the campaign messages its people got, newest first. A company's includes its deals' records."}, t.crmTimeline)
}

type crmDealsIn struct {
	service.DealFilter
}

type dealBrief struct {
	model.DealView
	Company string   `json:"company,omitempty"`
	People  []string `json:"people,omitempty"`
}

func (t *tools) briefDeal(v model.View, x model.DealView) dealBrief {
	names := companyNames(v)
	b := dealBrief{DealView: x, Company: names[x.CompanyID]}
	for _, id := range x.PersonIDs {
		for _, p := range v.People {
			if p.ID == id {
				b.People = append(b.People, p.Name)
			}
		}
	}
	return b
}

func (t *tools) crmDeals(ctx context.Context, _ *mcp.CallToolRequest, in crmDealsIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	list, err := t.svc.Deals(in.DealFilter)
	if err != nil {
		return nil, nil, err
	}
	v := t.svc.View()
	out := struct {
		Deals          []dealBrief      `json:"deals"`
		Pipelines      []model.Pipeline `json:"pipelines"`
		ReportCurrency string           `json:"report_currency"`
	}{Deals: []dealBrief{}, Pipelines: v.CRM.Config.Pipelines, ReportCurrency: v.CRM.ReportCurrency}
	for _, x := range list {
		out.Deals = append(out.Deals, t.briefDeal(v, x))
	}
	return nil, out, nil
}

type dealID struct {
	DealID string `json:"deal_id"`
}

func (t *tools) crmDeal(ctx context.Context, _ *mcp.CallToolRequest, in dealID) (*mcp.CallToolResult, any, error) {
	who, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	x, err := t.svc.Deal(in.DealID)
	if err != nil {
		return nil, nil, err
	}
	tl, err := t.svc.Timeline(who, "", "", in.DealID)
	if err != nil {
		return nil, nil, err
	}
	v := t.svc.View()
	p, _ := v.CRM.Config.Pipeline(x.PipelineID)
	return nil, struct {
		Deal     dealBrief               `json:"deal"`
		Pipeline model.Pipeline          `json:"pipeline"`
		Timeline []service.TimelineEntry `json:"timeline"`
	}{t.briefDeal(v, x), p, tl}, nil
}

type createDealIn struct {
	service.DealInput
	Handover bool `json:"handover,omitempty" jsonschema:"'Create deal' for an outreach company that answered commercially (company_id; title, owner and person_ids optional)"`
}

func (t *tools) crmCreateDeal(ctx context.Context, _ *mcp.CallToolRequest, in createDealIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	var x model.DealView
	if in.Handover {
		if in.CompanyID == nil || *in.CompanyID == "" {
			return nil, nil, errors.New("a hand-over names the company_id")
		}
		h := service.HandoverInput{}
		if in.Title != nil {
			h.Title = *in.Title
		}
		if in.Owner != nil {
			h.Owner = *in.Owner
		}
		if in.PersonIDs != nil {
			h.PersonIDs = *in.PersonIDs
		}
		x, err = t.svc.CreateCompanyDeal(v.Login, *in.CompanyID, h)
	} else {
		x, err = t.svc.CreateDeal(v.Login, in.DealInput)
	}
	if err != nil {
		return nil, nil, err
	}
	return nil, t.briefDeal(t.svc.View(), x), nil
}

type updateDealIn struct {
	DealID string `json:"deal_id"`
	service.DealInput
}

func (t *tools) crmUpdateDeal(ctx context.Context, _ *mcp.CallToolRequest, in updateDealIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	x, err := t.svc.UpdateDeal(v.Login, in.DealID, in.DealInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, t.briefDeal(t.svc.View(), x), nil
}

type moveDealIn struct {
	DealID     string `json:"deal_id"`
	PipelineID string `json:"pipeline_id,omitempty" jsonschema:"the pipeline to move to; the deal's own when empty"`
	StageID    string `json:"stage_id,omitempty" jsonschema:"the stage to move to; empty with an outcome"`
	Outcome    string `json:"outcome,omitempty" jsonschema:"won, lost or reopen instead of a stage"`
	LostReason string `json:"lost_reason,omitempty" jsonschema:"for a lost stage or outcome: from the list of lost reasons"`
	LostNote   string `json:"lost_note,omitempty"`
}

func (t *tools) crmMoveDeal(ctx context.Context, _ *mcp.CallToolRequest, in moveDealIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	var x model.DealView
	switch in.Outcome {
	case "":
		x, err = t.svc.MoveDeal(v.Login, in.DealID, service.DealMoveInput{PipelineID: in.PipelineID, StageID: in.StageID, LostReason: in.LostReason, LostNote: in.LostNote})
	case "won":
		x, err = t.svc.WinDeal(v.Login, in.DealID)
	case "lost":
		x, err = t.svc.LoseDeal(v.Login, in.DealID, service.LoseInput{Reason: in.LostReason, Note: in.LostNote})
	case "reopen":
		x, err = t.svc.ReopenDeal(v.Login, in.DealID)
	default:
		return nil, nil, errors.New("outcome is won, lost or reopen")
	}
	if err != nil {
		return nil, nil, err
	}
	return nil, t.briefDeal(t.svc.View(), x), nil
}

type addActivityIn struct {
	service.ActivityInput
}

func (t *tools) crmAddActivity(ctx context.Context, _ *mcp.CallToolRequest, in addActivityIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	a, err := t.svc.CreateActivity(v.Login, in.ActivityInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, a, nil
}

type completeActivityIn struct {
	ActivityID string `json:"activity_id"`
	Done       *bool  `json:"done,omitempty" jsonschema:"true by default; false opens it again"`
	Note       string `json:"note,omitempty" jsonschema:"the outcome, added to the activity's note"`
}

func (t *tools) crmCompleteActivity(ctx context.Context, _ *mcp.CallToolRequest, in completeActivityIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	a, err := t.svc.CompleteActivity(v.Login, in.ActivityID, in.Done == nil || *in.Done, in.Note)
	if err != nil {
		return nil, nil, err
	}
	return nil, a, nil
}

type addNoteIn struct {
	service.NoteInput
}

func (t *tools) crmAddNote(ctx context.Context, _ *mcp.CallToolRequest, in addNoteIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	n, err := t.svc.CreateNote(v.Login, in.NoteInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, n, nil
}

type timelineIn struct {
	CompanyID string `json:"company_id,omitempty"`
	PersonID  string `json:"person_id,omitempty"`
	DealID    string `json:"deal_id,omitempty"`
}

func (t *tools) crmTimeline(ctx context.Context, _ *mcp.CallToolRequest, in timelineIn) (*mcp.CallToolResult, any, error) {
	who, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	tl, err := t.svc.Timeline(who, in.CompanyID, in.PersonID, in.DealID)
	if err != nil {
		return nil, nil, err
	}
	return nil, struct {
		Timeline []service.TimelineEntry `json:"timeline"`
	}{tl}, nil
}
