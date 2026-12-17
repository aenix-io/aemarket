package mcptools

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// addForms adds the tools of the forms, their submissions and reviews, and
// the dashboards. Design: docs/design/crm.md.
func addForms(s *mcp.Server, t *tools) {
	mcp.AddTool(s, &mcp.Tool{Name: "crm_forms", Description: "The web forms of our sites and events (the form engine at /f/{slug}): each form's slug, title, language, fields (key, label, type, required, options, maps_to: where the answer goes on the person, the company or the deal), target (lead, deal with pipeline_id and stage_id, or none; source, deal type, title template, owner), notify logins, allowed_origins for embedding, active, review (the program committee scores it, a CFP) and the counts of its submissions (new, spam). With form (an id or a slug), only that form. Embed a form with <div data-aemarket-form=\"{slug}\"></div> and <script src=\"{server}/f/{slug}.js\" async></script>."}, t.crmForms)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_submissions", Description: "The submissions of the forms, newest first (sort score: the highest review average first): the answers by field key, the UTM campaign, the page, and what each created (person, company, deal). Filters: form (id or slug), status (new, processed, spam; without it every one but spam), q (a substring of the answers), since (a day), limit. With submission_id, only that one; add set_status (new, processed or spam) to change its status. Reviews are blind: the caller sees the other reviewers' scores, the average, the standard deviation and whether the committee is split only after reviewing the submission themselves (crm_review)."}, t.crmSubmissions)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_review", Description: "Score a submission of a form that takes reviews (a call for papers) as the caller: score 1 (reject) to 5 (must have) and an optional comment. One review per reviewer; reviewing again replaces it. The answer shows the other reviewers' scores, the average, the standard deviation and whether the committee is split."}, t.crmReview)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_dashboard", Description: "The CRM dashboards for a period (from and to, days; the last six months by default) and filters (pipeline_ids, owners, segments, sources; none selects the deals without a segment or a source): the open pipeline by stage, the forecast by close month, bookings per month (new business, expansion, renewal, new ARR), win rate and sales cycle per month, source and segment, stage conversion and days in stage, lost reasons, sources, UTM campaigns and forms, hygiene (open deals without a next step, past their expected close, rotting, without an amount), activity per week and owner with overdue tasks, form submissions per week, and the outreach next to its revenue. Every number carries the ids of the deals behind it (a forecast bucket lists the deals its owners left out apart, in omitted_ids). Amounts are in the report currency: a won or lost deal at the rate fixed at its close, the rest at the fx table's rate; rates lists each currency's rate and the day it was set, fx_missing the currencies without a rate, whose deals count at par. Conversion leaves out deals imported from Pipedrive, whose stage history is rebuilt (excluded, excluded_ids). Days and weeks follow the workspace's time zone and week start (time_zone, week_start)."}, t.crmDashboard)
}

type crmFormsIn struct {
	Form string `json:"form,omitempty" jsonschema:"a form's id or slug; every form when empty"`
}

func (t *tools) crmForms(ctx context.Context, _ *mcp.CallToolRequest, in crmFormsIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	if in.Form != "" {
		f, err := t.svc.Form(in.Form)
		if err != nil {
			return nil, nil, err
		}
		return nil, struct {
			Forms []service.FormView `json:"forms"`
		}{[]service.FormView{f}}, nil
	}
	return nil, struct {
		Forms []service.FormView `json:"forms"`
	}{t.svc.Forms()}, nil
}

type crmSubmissionsIn struct {
	service.SubmissionFilter
	SubmissionID string `json:"submission_id,omitempty" jsonschema:"one submission"`
	SetStatus    string `json:"set_status,omitempty" jsonschema:"with submission_id: new, processed or spam"`
}

func (t *tools) crmSubmissions(ctx context.Context, _ *mcp.CallToolRequest, in crmSubmissionsIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, in.SetStatus != "")
	if err != nil {
		return nil, nil, err
	}
	type out struct {
		Submissions []service.SubmissionView `json:"submissions"`
	}
	switch {
	case in.SetStatus != "" && in.SubmissionID == "":
		return nil, nil, errors.New("set_status needs the submission_id")
	case in.SetStatus != "":
		x, err := t.svc.SetSubmissionStatus(v.Login, in.SubmissionID, in.SetStatus)
		if err != nil {
			return nil, nil, err
		}
		return nil, out{[]service.SubmissionView{x}}, nil
	case in.SubmissionID != "":
		x, err := t.svc.Submission(v.Login, in.SubmissionID)
		if err != nil {
			return nil, nil, err
		}
		return nil, out{[]service.SubmissionView{x}}, nil
	}
	list, err := t.svc.Submissions(v.Login, in.SubmissionFilter)
	if err != nil {
		return nil, nil, err
	}
	return nil, out{list}, nil
}

type crmReviewIn struct {
	SubmissionID string `json:"submission_id"`
	service.ReviewInput
}

func (t *tools) crmReview(ctx context.Context, _ *mcp.CallToolRequest, in crmReviewIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	x, err := t.svc.ReviewSubmission(v.Login, in.SubmissionID, in.ReviewInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, x, nil
}

func (t *tools) crmDashboard(ctx context.Context, _ *mcp.CallToolRequest, in model.DashboardQuery) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	out, err := t.svc.Dashboard(in)
	if err != nil {
		return nil, nil, err
	}
	return nil, out, nil
}
