package mcptools

import (
	"context"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// addForms adds the tools of the forms, their submissions and reviews, and
// the dashboards. Design: docs/design/crm.md.
func addForms(s *mcp.Server, t *tools) {
	add(s, &mcp.Tool{Name: "crm_forms", Description: "The web forms of our sites and events (the form engine at /f/{slug}): each form's slug, title, language, fields (key, label, type, required, options, maps_to: where the answer goes on the person, the company or the deal), target (lead, deal with pipeline_id and stage_id, or none; source, deal type, title template, owner), notify logins and addresses, allowed_origins for embedding, active, review (the program committee scores it, a CFP) and the counts of its submissions (new, spam). With form (an id or a slug), only that form. Embed a form with <div data-aemarket-form=\"{slug}\"></div> and <script src=\"{server}/f/{slug}.js\" async></script>."}, t.crmForms)
	add(s, &mcp.Tool{Name: "crm_submissions", Description: "The submissions of the forms, newest first (sort score: the highest review average first): the answers by field key, the UTM campaign, the page, and what each created (person, company, deal). Filters: form (id or slug), conference (id or slug: the talks of its calls for papers), status (new, processed, held: waits for review because the spam guard was unsure, spam; without it every one but spam), q (a substring of the answers), since (a day), limit. With submission_id, only that one; add set_status (new, processed or spam) to change its status: releasing a held or spam submission processes it once (person, company, deal, touch, notification); marking a processed one spam with undo: true removes what it created when nobody changed it since. Reviews are blind: the caller sees the other reviewers' scores, the average, the standard deviation and whether the committee is split only after reviewing the submission themselves (crm_review). While a form's review is open the speakers are hidden (identity answers, person, company, page); once it is closed the admins see them. A talk the caller has a conflict of interest with is not listed."}, t.crmSubmissions)
	add(s, &mcp.Tool{Name: "crm_review", Description: "Score a submission of a form that takes reviews (a call for papers) as the caller: score 1 (reject) to 5 (must have), or abstain: true with no score, and an optional comment. One review per reviewer; reviewing again replaces it. The answer shows the other reviewers' scores, the average, the standard deviation and whether the committee is split. Refused once the review is closed or when the caller has a conflict of interest with the talk."}, t.crmReview)
	add(s, &mcp.Tool{Name: "crm_cfp", Description: "The program committee's actions on a call for papers. action: declare_conflict (submission_id, reason: the caller has a conflict of interest with the talk, which then disappears from their review and their score stops counting), withdraw_conflict (submission_id); admins only: close_review or reopen_review (form: locks the scores and lets the admins see the speakers), decide (submission_id, decision: accepted, rejected, waitlisted or empty; the review must be closed), promote_waitlist (form: accepts the waitlisted talk with the best average), preview_decisions (form: the decision mails not sent yet, as they will go), send_decisions (form, optional submission_ids: mails them from the service mailbox)."}, t.crmCFP)
	add(s, &mcp.Tool{Name: "crm_dashboard", Description: "The CRM dashboards for a period (from and to, days; the last six months by default) and filters (pipeline_ids, owners, segments, sources; none selects the deals without a segment or a source): the open pipeline by stage, the forecast by close month, bookings per month (new business, expansion, renewal, new ARR), win rate and sales cycle per month, source and segment, stage conversion and days in stage, lost reasons, sources, UTM campaigns and forms, hygiene (open deals without a next step, past their expected close, rotting, without an amount), activity per week and owner with overdue tasks, form submissions per week, and the outreach next to its revenue. Every number carries the ids of the deals behind it (a forecast bucket lists the deals its owners left out apart, in omitted_ids). Amounts are in the report currency: a won or lost deal at the rate fixed at its close, the rest at the fx table's rate; rates lists each currency's rate and the day it was set, fx_missing the currencies without a rate, whose deals count at par. Conversion leaves out deals imported from Pipedrive, whose stage history is rebuilt (excluded, excluded_ids). Days and weeks follow the workspace's time zone and week start (time_zone, week_start)."}, t.crmDashboard)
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
	Undo         bool   `json:"undo,omitempty" jsonschema:"with set_status spam: remove what the submission created, when nobody changed it since"`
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
		x, err := t.svc.SetSubmissionStatus(v, in.SubmissionID, in.SetStatus, in.Undo)
		if err != nil {
			return nil, nil, err
		}
		return nil, out{[]service.SubmissionView{x}}, nil
	case in.SubmissionID != "":
		x, err := t.svc.Submission(v, in.SubmissionID)
		if err != nil {
			return nil, nil, err
		}
		return nil, out{[]service.SubmissionView{x}}, nil
	}
	list, err := t.svc.Submissions(v, in.SubmissionFilter)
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
	x, err := t.svc.ReviewSubmission(v, in.SubmissionID, in.ReviewInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, x, nil
}

type crmCFPIn struct {
	Action        string   `json:"action" jsonschema:"declare_conflict, withdraw_conflict, close_review, reopen_review, decide, promote_waitlist, preview_decisions or send_decisions"`
	SubmissionID  string   `json:"submission_id,omitempty"`
	Form          string   `json:"form,omitempty" jsonschema:"a form's id or slug"`
	Reason        string   `json:"reason,omitempty" jsonschema:"declare_conflict: why"`
	Decision      string   `json:"decision,omitempty" jsonschema:"decide: accepted, rejected, waitlisted, or empty to clear"`
	SubmissionIDs []string `json:"submission_ids,omitempty" jsonschema:"send_decisions: only these talks"`
}

func (t *tools) crmCFP(ctx context.Context, _ *mcp.CallToolRequest, in crmCFPIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	adminOnly := map[string]bool{"close_review": true, "reopen_review": true, "decide": true, "promote_waitlist": true, "preview_decisions": true, "send_decisions": true}
	if adminOnly[in.Action] && !v.CanAdmin {
		return nil, nil, errors.New("only an admin can " + strings.ReplaceAll(in.Action, "_", " "))
	}
	ok := struct {
		OK bool `json:"ok"`
	}{true}
	switch in.Action {
	case "declare_conflict":
		return nil, ok, t.svc.DeclareConflict(v, in.SubmissionID, in.Reason)
	case "withdraw_conflict":
		return nil, ok, t.svc.WithdrawConflict(v, in.SubmissionID)
	case "close_review", "reopen_review":
		f, err := t.svc.CloseReview(v.Login, in.Form, in.Action == "close_review")
		if err != nil {
			return nil, nil, err
		}
		return nil, f, nil
	case "decide":
		x, err := t.svc.SetDecision(v, in.SubmissionID, in.Decision)
		if err != nil {
			return nil, nil, err
		}
		return nil, x, nil
	case "promote_waitlist":
		x, err := t.svc.PromoteWaitlist(v, in.Form)
		if err != nil {
			return nil, nil, err
		}
		return nil, x, nil
	case "preview_decisions":
		list, err := t.svc.DecisionMails(in.Form)
		if err != nil {
			return nil, nil, err
		}
		return nil, struct {
			Mails []service.DecisionMailView `json:"mails"`
		}{list}, nil
	case "send_decisions":
		res, err := t.svc.SendDecisions(ctx, v.Login, in.Form, in.SubmissionIDs)
		if err != nil {
			return nil, nil, err
		}
		return nil, res, nil
	}
	return nil, nil, errors.New("unknown action " + in.Action)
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
