package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/mcptools"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/assistant"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// AssistantPrefix is where the personal assistant's routes live; a reader
// may write there (their own space and proposals), see guardAPI.
const AssistantPrefix = assistant.Prefix + "/"

// assistantReadTools are the MCP tools a widget may read: the ones that
// only read. The user's Claude has every tool over /mcp; widgets evaluated
// for the UI stay on these.
var assistantReadTools = []string{
	"sales_today", "sales_actions", "sales_find", "sales_dossier", "sales_progress", "sales_pipeline",
	"sales_content", "sales_sequences", "sales_sequence_plan", "sales_drafts", "sales_list_events",
	"sales_feedback_list", "sales_connectors",
	"crm_deals", "crm_deal", "crm_timeline", "crm_dashboard", "crm_forms", "crm_conferences", "crm_campaigns",
	"crm_deliverability", "crm_duplicates",
	"content_articles", "content_variants",
	"strategy_dashboard",
}

const assistantAbout = `aemarket is Ænix's sales workspace: the Dream 100 account outreach (companies, people, LinkedIn touches, signals, events, sequences), the CRM (deals in pipelines, companies, people, tasks, mail, dashboards), email campaigns, forms and content.

Links inside aemarket (use them for every record and number):
- a deal: /crm/deals/<deal id>; the deal list in one view: /crm/deals?view=deals.mine (also deals.open, deals.closing, deals.rotting, deals.won, deals.lost, deals.leads, deals.no-next-step)
- a CRM company: /crm/accounts/<company id>; a CRM person: /crm/contacts/<person id>
- a Dream 100 company: /companies/<company id>; a person of the outreach: /people/<person id>
- the outreach screens: / (actions for today), /map, /progress, /companies, /people, /signals, /events, /alumni, /pipeline (the pipeline report), /sequences, /attribution
- the CRM screens: /crm/tasks, /crm/mail, /crm/dashboards; campaigns: /campaigns; forms: /forms; conferences: /conferences/<conference id>; content: /content/articles
- the company's annual strategy and its dashboard (for those with the right to read it): /strategy, its text /strategy/document, the month's facts /strategy/facts

Facts to know: amount_report is a deal's amount in the report currency; weighted is amount_report times the effective probability; "went cold" or "gone quiet" in the outreach is what sales_today lists as quiet; a company's stage and the people's stages come from sales_find and sales_dossier. A forecast by owner groups the open deals by owner and expected close (crm_deals, crm_dashboard).

Through the assistant you propose a task (assistant_propose_create_task) and, where the installation has portals, an invitation or an extension of a guest's access (assistant_propose_portal_invite, assistant_propose_portal_extend); the product's own MCP tools write with the user's rights as usual.`

// assistantPrompts are aemarket's own prompt templates for the user's
// Claude, next to the platform's.
var assistantPrompts = []assistant.Prompt{
	{
		Name: "next_steps", Title: "Next steps for my deals",
		Description: "Your Claude finds your open deals without a next step, or with an overdue one, and proposes a task for each.",
		Text: func(c assistant.Caller, _ map[string]string) (string, error) {
			return `Go through my open deals in aemarket (crm_deals with view deals.mine, then crm_deal and crm_timeline for each that needs it). For every deal without a next step, or with a next step past its date, propose one CRM task with assistant_propose_create_task: a concrete subject, a due day within the next five working days and the deal_id, with a reason that says what the timeline shows (the last touch and when). Do not propose a task a deal already has. Finish with a table of the deals and what you proposed, each deal linked.`, nil
		},
	},
	{
		Name: "dream100_week", Title: "My Dream 100 week",
		Description: "Your Claude summarises your Dream 100 week and proposes a dashboard or an alert where you keep checking by hand.",
		Text: func(c assistant.Caller, _ map[string]string) (string, error) {
			return `Summarise my Dream 100 week in aemarket: read sales_progress (this week against the targets), sales_actions and sales_today (what is due and what went quiet). Say in a few sentences what moved, what is behind and the three companies that need me most, each linked. If I keep checking something by hand that a widget or an alert would show me, propose it with assistant_propose_dashboard or assistant_propose_rule.`, nil
		},
	},
}

var assistantCatalog = assistant.Catalog{
	Sections: []assistant.Option{
		{ID: "dream100", Label: "Dream 100"},
		{ID: "crm", Label: "CRM"},
		{ID: "outreach", Label: "Outreach"},
		{ID: "attribution", Label: "Attribution"},
		{ID: "campaigns", Label: "Email campaigns"},
		{ID: "forms", Label: "Forms"},
		{ID: "conferences", Label: "Conferences"},
		{ID: "content", Label: "Content"},
		{ID: "strategy", Label: "Strategy"},
	},
	Landings: []assistant.Option{
		{ID: "/", Label: "Dream 100 › Actions"},
		{ID: "/map", Label: "Dream 100 › Map"},
		{ID: "/progress", Label: "Dream 100 › Progress"},
		{ID: "/companies", Label: "Dream 100 › Companies"},
		{ID: "/pipeline", Label: "Dream 100 › Pipeline"},
		{ID: "/crm/deals", Label: "CRM › Deals"},
		{ID: "/crm/tasks", Label: "CRM › Tasks"},
		{ID: "/crm/dashboards", Label: "CRM › Dashboards"},
		{ID: "/campaigns", Label: "Email campaigns"},
		{ID: "/conferences", Label: "Conferences"},
		{ID: "/content/articles", Label: "Content › Articles"},
		{ID: "/strategy", Label: "Strategy"},
	},
	Screens: []assistant.Screen{
		{
			ID: "deals", Label: "CRM › Deals",
			Filters: []assistant.ScreenFilter{{ID: "view", Label: "View opened by default", Values: []assistant.Option{
				{ID: "deals.board", Label: "Board"}, {ID: "deals.open", Label: "All open"}, {ID: "deals.mine", Label: "My deals"},
				{ID: "deals.closing", Label: "Closing this month"}, {ID: "deals.no-next-step", Label: "Without next step"},
				{ID: "deals.rotting", Label: "Rotting"}, {ID: "deals.won", Label: "Won"}, {ID: "deals.lost", Label: "Lost"}, {ID: "deals.leads", Label: "Leads"},
			}}},
			Columns: []assistant.Option{
				{ID: "title", Label: "Title"}, {ID: "company_id", Label: "Company"}, {ID: "stage_id", Label: "Stage"}, {ID: "amount", Label: "Amount"},
				{ID: "weighted", Label: "Weighted"}, {ID: "expected_close", Label: "Expected close"}, {ID: "next_step", Label: "Next step"},
				{ID: "owner", Label: "Owner"}, {ID: "probability", Label: "Probability"}, {ID: "days_in_stage", Label: "Days in stage"},
				{ID: "source", Label: "Source"}, {ID: "created_at", Label: "Created"},
			},
			Fields: []assistant.Option{
				{ID: "amount", Label: "Amount"}, {ID: "owner", Label: "Owner"}, {ID: "expected_close", Label: "Expected close"},
				{ID: "probability", Label: "Probability"}, {ID: "company_id", Label: "Company"}, {ID: "person_ids", Label: "People"},
				{ID: "source", Label: "Source"}, {ID: "deal_type", Label: "Deal type"}, {ID: "labels", Label: "Labels"},
			},
		},
		{
			ID: "tasks", Label: "CRM › Tasks",
			Filters: []assistant.ScreenFilter{
				{ID: "owner", Label: "Whose tasks", Values: []assistant.Option{{ID: "me", Label: "Mine"}, {ID: "all", Label: "Everyone's"}}},
				{ID: "view", Label: "Tasks shown", Values: []assistant.Option{{ID: "open", Label: "Open"}, {ID: "done", Label: "Done"}}},
			},
		},
	},
	Events: []assistant.Event{
		{ID: "deal.created", Label: "A deal is created", Fields: dealEventFields},
		{ID: "deal.moved", Label: "A deal moves to another stage", Fields: dealEventFields},
		{ID: "deal.won", Label: "A deal is won", Fields: dealEventFields},
	},
}

var dealEventFields = []assistant.Option{
	{ID: "amount_report", Label: "Amount in the report currency"},
	{ID: "stage", Label: "Stage"},
	{ID: "stage_kind", Label: "Stage kind"},
	{ID: "pipeline", Label: "Pipeline"},
	{ID: "owner", Label: "Owner (me for yourself)"},
	{ID: "status", Label: "Status"},
	{ID: "probability", Label: "Probability"},
	{ID: "title", Label: "Title"},
}

type taskInput struct {
	Subject   string `json:"subject"`
	Due       string `json:"due,omitempty"`
	DealID    string `json:"deal_id,omitempty"`
	CompanyID string `json:"company_id,omitempty"`
	Note      string `json:"note,omitempty"`
}

func decodeTask(raw json.RawMessage) (taskInput, error) {
	var in taskInput
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return in, fmt.Errorf("the task does not decode: %w", err)
	}
	if in.Subject = strings.TrimSpace(in.Subject); in.Subject == "" {
		return in, errors.New("a task needs a subject")
	}
	return in, nil
}

// sayTask tells the user everything a proposed task will hold.
func (s *Server) sayTask(in taskInput) (string, error) {
	out := fmt.Sprintf("Create the task “%s”", in.Subject)
	if in.Due != "" {
		out += " due " + in.Due
	}
	if in.DealID != "" {
		d, err := s.svc.Deal(in.DealID)
		if err != nil {
			return "", fmt.Errorf("the deal: %w", err)
		}
		out += fmt.Sprintf(" for the deal “%s”", d.Title)
	}
	if in.CompanyID != "" {
		cs := s.svc.View().Companies
		i := slices.IndexFunc(cs, func(c model.CompanyView) bool { return c.ID == in.CompanyID })
		if i < 0 {
			return "", fmt.Errorf("there is no company %q", in.CompanyID)
		}
		out += " about " + cs[i].Name
	}
	if in.Note != "" {
		out += ", with the note: " + in.Note
	}
	return out, nil
}

func (s *Server) assistantProduct() assistant.Product {
	p := s.salesProduct()
	if s.cfg.Portal != nil {
		p.Actions = append(p.Actions, s.cfg.Portal.Actions()...)
	}
	return p
}

func (s *Server) salesProduct() assistant.Product {
	return assistant.Product{
		Name:    "aemarket",
		Title:   "aemarket",
		About:   assistantAbout,
		Catalog: assistantCatalog,
		Prompts: assistantPrompts,
		Tools: func(ctx context.Context, c assistant.Caller) (assistant.Toolset, error) {
			v := service.Visitor{Login: c.Login, CanRead: c.Read, CanWrite: c.Write, CanAdmin: c.Admin, CanPortal: c.Portal}
			srv := mcp.NewServer(&mcp.Implementation{Name: "aemarket", Version: "1"}, nil)
			mcptools.AddTools(srv, s.svc, func(context.Context) (service.Visitor, error) { return v, nil })
			return assistant.MCPTools(ctx, srv, assistantReadTools)
		},
		Actions: []assistant.Action{{
			Name:        "create_task",
			Description: "Propose a CRM task for the user (assigned to them): subject, due day (YYYY-MM-DD, optional), the deal or the company it is about (ids, optional) and a note. The task is created when the user applies the proposal.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"subject":{"type":"string"},"due":{"type":"string","description":"YYYY-MM-DD"},"deal_id":{"type":"string"},"company_id":{"type":"string"},"note":{"type":"string"}},"required":["subject"],"additionalProperties":false}`),
			NeedsWrite:  true,
			Summarize: func(_ assistant.Caller, raw json.RawMessage) (string, error) {
				in, err := decodeTask(raw)
				if err != nil {
					return "", err
				}
				return s.sayTask(in)
			},
			Apply: func(_ context.Context, c assistant.Caller, raw json.RawMessage) (json.RawMessage, error) {
				in, err := decodeTask(raw)
				if err != nil {
					return nil, err
				}
				kind := "task"
				act := service.ActivityInput{Kind: &kind, Subject: &in.Subject}
				if in.Due != "" {
					act.Due = &in.Due
				}
				if in.DealID != "" {
					act.DealID = &in.DealID
				}
				if in.CompanyID != "" {
					act.CompanyID = &in.CompanyID
				}
				if in.Note != "" {
					act.Note = &in.Note
				}
				a, err := s.svc.CreateActivity(c.Login, act)
				if err != nil {
					return nil, err
				}
				return json.Marshal(map[string]string{"id": a.ID})
			},
			Undo: func(_ context.Context, c assistant.Caller, raw json.RawMessage) error {
				var u struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal(raw, &u); err != nil || u.ID == "" {
					return errors.New("the task to remove is unknown")
				}
				return s.svc.DeleteActivity(c.Login, u.ID)
			},
		}},
	}
}

// assistantCaller is the signed-in visitor as the assistant's caller.
func (s *Server) assistantCaller(r *http.Request) (assistant.Caller, error) {
	v, err := s.visitor(r)
	if err != nil {
		return assistant.Caller{}, err
	}
	if !v.CanRead {
		return assistant.Caller{}, errors.New("view access required")
	}
	return s.callerOf(v), nil
}

// canRead reports whether a login still has view access, for alerts: the
// policy's user by that id (its GitHub account and addresses), else the
// GitHub account of that name. A login known only through a group of the
// identity provider cannot be resolved here and gets no alerts.
func (s *Server) canRead(login string) bool {
	if s.cfg.DevLogin != "" && login == s.cfg.DevLogin {
		return true
	}
	p, err := s.svc.AccessPolicy()
	if err != nil {
		return false
	}
	return p.GrantOf(login, s.cfg.Admins).View
}

// newAssistant builds the assistant side of aemarket: the users' spaces,
// proposals and alerts; the service's events feed the alert rules.
func (s *Server) newAssistant() *assistant.Assistant {
	c := s.cfg.Assistant
	if c.Spaces == nil {
		c.Spaces = &assistant.MemSpaces{}
	}
	if c.Dir == "" {
		c.Dir = filepath.Join(os.TempDir(), "aemarket-assistant")
	}
	mcpURL := ""
	if s.cfg.PublicURL != "" {
		mcpURL = strings.TrimRight(s.cfg.PublicURL, "/") + "/mcp"
	}
	a := assistant.New(assistant.Config{
		Product: s.assistantProduct(),
		Spaces:  c.Spaces,
		Files:   &assistant.Files{Dir: c.Dir},
		MCPURL:  mcpURL,
		Now:     s.cfg.Now,
		Log:     s.cfg.Logger,
	})
	prev := s.svc.Event
	s.svc.Event = func(e service.Event) {
		if prev != nil {
			prev(e)
		}
		go a.Notify(assistant.Occurrence{Event: e.Kind, Title: e.Title, Link: e.Link, Fields: e.Fields, Actor: e.Actor}, s.canRead)
	}
	return a
}

// callerOf is a visitor as the assistant's caller, with the display name
// from the access policy.
func (s *Server) callerOf(v service.Visitor) assistant.Caller {
	name := v.Login
	if p, err := s.svc.AccessPolicy(); err == nil {
		if n := p.DisplayNames()[v.Login]; n != "" {
			name = n
		}
	}
	return assistant.Caller{Login: v.Login, Name: name, Read: v.CanRead, Write: v.CanWrite, Admin: v.CanAdmin, Portal: v.CanPortal}
}

// AssistantConfig is the assistant's setup: the users' spaces in the data
// repository and the folder of proposals and alerts.
type AssistantConfig struct {
	Spaces assistant.Spaces
	Dir    string
}
