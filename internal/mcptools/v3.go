package mcptools

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// addV3 adds the connector, enrichment and sequence tools. Claude may write
// a personal paragraph into a waiting draft; approving and sending is
// sales_draft_approve, an admin's and only confirmed (rest_sales.go).
func addV3(s *mcp.Server, t *tools) {
	add(s, &mcp.Tool{Name: "sales_connectors", Description: "Which outside services are switched on: the CRM (Pipedrive, and whether its webhooks arrive), the enrichers (apollo, clay), the mailbox provider (and whether a mailbox can be connected), the warm-up service. LinkedIn is always manual. Call it before the enrichment tools to know which sources exist."}, t.connectors)
	add(s, &mcp.Tool{Name: "sales_enrich_company", Description: "Fill a company's empty fields (head count, revenue, industry, country, LinkedIn) from Apollo or Clay by its domain. Spends credits from the monthly budget: call with dry_run first to see the cost, and say it to the user. Every filled field records its source and date. Refused past the month's budget, with the numbers."}, t.enrichCompany)
	add(s, &mcp.Tool{Name: "sales_find_people", Description: "Search Apollo (or Clay) for people at a company by titles and seniorities (c_suite, vp, head, director, manager, senior, entry). Returns candidates (name, title, seniority, whether an email exists, the id on record when already tracked) and what enriching them would cost in credits. Nothing is written: show the candidates, let the user choose, then add the chosen ones with sales_import and fill their emails with sales_enrich_people."}, t.findPeople)
	add(s, &mcp.Tool{Name: "sales_enrich_people", Description: "Fill the email, LinkedIn, title and level of people on record from Apollo (bulk match, ten a call) or Clay. Only empty fields are filled; each records its source and date. Spends a credit per person: call with dry_run first and say the cost. Refused past the month's budget."}, t.enrichPeople)
	add(s, &mcp.Tool{Name: "sales_sequences", Description: "Every account sequence: the company, the playbook, the current person and step, the status (active, paused, stopped, done) with its reason, what it waits for now, the open draft or LinkedIn task, and the history of decisions with reasons (starts, drafts, sends, replies, bounces, switches, restarts)."}, t.sequences)
	add(s, &mcp.Tool{Name: "sales_sequence_plan", Description: "What the sequences will do in the coming days (7 by default) if nobody answers and each draft is approved the day it is made: emails to whom, LinkedIn tasks, switches to the next person, sequences finishing."}, t.plan)
	add(s, &mcp.Tool{Name: "sales_sequence_switch", Description: "Move a company's sequence to another person: the person named (person_id) or the next by the playbook's roles and seniority. Give the reason; it goes on the company's timeline. Open drafts to the previous person are skipped."}, t.switchSeq)
	add(s, &mcp.Tool{Name: "sales_sequence_pause", Description: "Pause a company's sequence, with a reason. Nothing is drafted or sent for it until it is resumed."}, t.pause)
	add(s, &mcp.Tool{Name: "sales_sequence_resume", Description: "Resume a paused sequence."}, t.resume)
	add(s, &mcp.Tool{Name: "sales_drafts", Description: "The sequence emails waiting for the owner's approval (status waiting; or approved, sent, skipped, failed, all): to whom, the subject, the body with {{personal}} where a personal paragraph goes, the paragraph if any, the company and the step. The owner approves and sends in the interface, or an admin asks for it here: sales_draft_approve, after they read the exact text."}, t.drafts)
	add(s, &mcp.Tool{Name: "sales_draft_propose", Description: "Write the personal paragraph of a waiting draft: two or three sentences for this person, drawn from their signals and appearances (use sales_dossier first). It is placed where {{personal}} stands. The draft still waits for the owner's approval; this tool never sends."}, t.propose)
}

func (t *tools) connectors(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	if !v.CanAdmin {
		return nil, nil, errors.New("admin access required")
	}
	return nil, t.svc.Connectors(), nil
}

type enrichCompanyIn struct {
	CompanyID string `json:"company_id"`
	Source    string `json:"source,omitempty" jsonschema:"apollo or clay; the first connected when empty"`
	DryRun    bool   `json:"dry_run,omitempty" jsonschema:"say the cost, call and write nothing"`
}

func (t *tools) enrichCompany(ctx context.Context, _ *mcp.CallToolRequest, in enrichCompanyIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.EnrichCompany(ctx, v.Login, in.CompanyID, in.Source, in.DryRun)
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

type findPeopleIn struct {
	CompanyID   string   `json:"company_id"`
	Titles      []string `json:"titles,omitempty" jsonschema:"job titles to look for, e.g. CTO, Head of Platform"`
	Seniorities []string `json:"seniorities,omitempty" jsonschema:"c_suite, vp, head, director, manager, senior, entry"`
	Limit       int      `json:"limit,omitempty" jsonschema:"at most this many candidates, 25 by default"`
	Source      string   `json:"source,omitempty" jsonschema:"apollo or clay"`
}

func (t *tools) findPeople(ctx context.Context, _ *mcp.CallToolRequest, in findPeopleIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.FindPeople(ctx, v.Login, in.CompanyID, in.Source, in.Titles, in.Seniorities, in.Limit)
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

type enrichPeopleIn struct {
	PersonIDs []string `json:"person_ids"`
	Source    string   `json:"source,omitempty" jsonschema:"apollo or clay"`
	DryRun    bool     `json:"dry_run,omitempty" jsonschema:"say the cost, call and write nothing"`
}

func (t *tools) enrichPeople(ctx context.Context, _ *mcp.CallToolRequest, in enrichPeopleIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.EnrichPeople(ctx, v.Login, in.PersonIDs, in.Source, in.DryRun)
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

func (t *tools) sequences(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	v := t.svc.View()
	names := companyNames(v)
	type row struct {
		model.SequenceView
		Company string `json:"company"`
	}
	out := struct {
		Sequences []row `json:"sequences"`
	}{Sequences: []row{}}
	for _, s := range v.Sequences {
		out.Sequences = append(out.Sequences, row{SequenceView: s, Company: names[s.CompanyID]})
	}
	return nil, out, nil
}

type planIn struct {
	Days int `json:"days,omitempty" jsonschema:"how many days ahead, 7 by default"`
}

func (t *tools) plan(ctx context.Context, _ *mcp.CallToolRequest, in planIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	v := t.svc.View()
	names := companyNames(v)
	people := map[string]string{}
	for _, p := range v.People {
		people[p.ID] = p.Name
	}
	type row struct {
		model.PlanItem
		Company string `json:"company"`
		Person  string `json:"person,omitempty"`
	}
	out := struct {
		Plan []row `json:"plan"`
	}{Plan: []row{}}
	for _, p := range t.svc.Plan(in.Days) {
		out.Plan = append(out.Plan, row{PlanItem: p, Company: names[p.CompanyID], Person: people[p.PersonID]})
	}
	return nil, out, nil
}

type switchIn struct {
	CompanyID string `json:"company_id"`
	PersonID  string `json:"person_id,omitempty" jsonschema:"the person to switch to; the next by the playbook's order when empty"`
	Reason    string `json:"reason" jsonschema:"why, for the company's timeline"`
}

func (t *tools) switchSeq(ctx context.Context, _ *mcp.CallToolRequest, in switchIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	q, err := t.svc.SwitchSequence(v.Login, in.CompanyID, in.PersonID, in.Reason)
	if err != nil {
		return nil, nil, err
	}
	return nil, q, nil
}

type pauseIn struct {
	CompanyID string `json:"company_id"`
	Reason    string `json:"reason,omitempty"`
}

func (t *tools) pause(ctx context.Context, _ *mcp.CallToolRequest, in pauseIn) (*mcp.CallToolResult, any, error) {
	return t.setPaused(ctx, in, true)
}

func (t *tools) resume(ctx context.Context, _ *mcp.CallToolRequest, in pauseIn) (*mcp.CallToolResult, any, error) {
	return t.setPaused(ctx, in, false)
}

func (t *tools) setPaused(ctx context.Context, in pauseIn, paused bool) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	q, err := t.svc.SetSequencePaused(v.Login, in.CompanyID, paused, in.Reason)
	if err != nil {
		return nil, nil, err
	}
	return nil, q, nil
}

type draftsIn struct {
	Status string `json:"status,omitempty" jsonschema:"waiting (default: the open ones), approved, sent, skipped, failed or all"`
}

func (t *tools) drafts(ctx context.Context, _ *mcp.CallToolRequest, in draftsIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	status := in.Status
	if status == model.DraftWaiting {
		status = ""
	}
	return nil, struct {
		Drafts []model.Draft `json:"drafts"`
	}{t.svc.Drafts(status)}, nil
}

type proposeIn struct {
	DraftID  string `json:"draft_id"`
	Personal string `json:"personal" jsonschema:"the paragraph for this person, two or three sentences, no greeting or signature"`
}

func (t *tools) propose(ctx context.Context, _ *mcp.CallToolRequest, in proposeIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	if in.Personal == "" {
		return nil, nil, errors.New("give the paragraph")
	}
	d, err := t.svc.EditDraft(v.Login, in.DraftID, service.DraftInput{Personal: &in.Personal})
	if err != nil {
		return nil, nil, err
	}
	return nil, d, nil
}
