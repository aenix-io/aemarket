package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/mcptools"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/assistant"
)

// AssistantPrefix is where the personal assistant's routes live; a reader
// may write there (their own space and conversations), see guardAPI.
const AssistantPrefix = assistant.Prefix + "/"

// assistantReadTools are the MCP tools the assistant may call: the ones
// that only read. Every write goes through a proposal the user applies.
var assistantReadTools = []assistant.ReadTool{
	{Name: "sales_today", Label: "Reading today's outreach"},
	{Name: "sales_actions", Label: "Reading the actions"},
	{Name: "sales_find", Label: "Searching companies and people"},
	{Name: "sales_dossier", Label: "Reading a dossier"},
	{Name: "sales_progress", Label: "Reading the outreach progress"},
	{Name: "sales_pipeline", Label: "Reading the pipeline report"},
	{Name: "sales_content", Label: "Reading the content library"},
	{Name: "sales_sequences", Label: "Reading the sequences"},
	{Name: "sales_sequence_plan", Label: "Reading the sequence plan"},
	{Name: "sales_drafts", Label: "Reading the drafts"},
	{Name: "sales_list_events", Label: "Reading the events"},
	{Name: "sales_feedback_list", Label: "Reading the feedback"},
	{Name: "sales_connectors", Label: "Reading the connected services"},
	{Name: "crm_deals", Label: "Reading the deals"},
	{Name: "crm_deal", Label: "Reading a deal"},
	{Name: "crm_timeline", Label: "Reading a timeline"},
	{Name: "crm_dashboard", Label: "Reading the CRM dashboard"},
	{Name: "crm_forms", Label: "Reading the forms"},
	{Name: "crm_campaigns", Label: "Reading the campaigns"},
	{Name: "crm_deliverability", Label: "Reading the sending setup"},
	{Name: "crm_duplicates", Label: "Reading possible duplicates"},
	{Name: "content_articles", Label: "Reading the articles"},
	{Name: "content_variants", Label: "Reading the article variants"},
}

const assistantAbout = `aemarket is Ænix's sales workspace: the Dream 100 account outreach (companies, people, LinkedIn touches, signals, events, sequences), the CRM (deals in pipelines, companies, people, tasks, mail, dashboards), email campaigns, forms and content.

Links inside aemarket (use them for every record and number):
- a deal: /crm/deals/<deal id>; the deal list in one view: /crm/deals?view=deals.mine (also deals.open, deals.closing, deals.rotting, deals.won, deals.lost, deals.leads, deals.no-next-step)
- a CRM company: /crm/accounts/<company id>; a CRM person: /crm/contacts/<person id>
- a Dream 100 company: /companies/<company id>; a person of the outreach: /people/<person id>
- the outreach screens: / (actions for today), /map, /progress, /companies, /people, /signals, /events, /alumni, /pipeline (the pipeline report), /sequences, /attribution
- the CRM screens: /crm/tasks, /crm/mail, /crm/dashboards; campaigns: /campaigns; forms: /forms; content: /content/articles

Facts to know: amount_report is a deal's amount in the report currency; weighted is amount_report times the effective probability; "went cold" or "gone quiet" in the outreach is what sales_today lists as quiet; a company's stage and the people's stages come from sales_find and sales_dossier. A forecast by owner groups the open deals by owner and expected close (crm_deals, crm_dashboard).

The only thing the assistant can create in the data is a task (propose_create_task); deals, companies and people are changed in the interface.`

var assistantSuggestions = []string{
	"Which Dream 100 companies went cold this month?",
	"Forecast for next quarter by owner",
	"Which of my deals have no next step?",
	"Make me a dashboard of my open deals by stage",
	"Tell me when a deal over $50k moves",
	"Open the Deals list on My deals by default",
}

var assistantCatalog = assistant.Catalog{
	Sections: []assistant.Option{
		{ID: "dream100", Label: "Dream 100"},
		{ID: "crm", Label: "CRM"},
		{ID: "outreach", Label: "Outreach"},
		{ID: "attribution", Label: "Attribution"},
		{ID: "campaigns", Label: "Email campaigns"},
		{ID: "forms", Label: "Forms"},
		{ID: "content", Label: "Content"},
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
		{ID: "/content/articles", Label: "Content › Articles"},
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

func (s *Server) assistantProduct() assistant.Product {
	return assistant.Product{
		Name:        "aemarket",
		Title:       "aemarket",
		About:       assistantAbout,
		Suggestions: assistantSuggestions,
		Catalog:     assistantCatalog,
		Tools: func(ctx context.Context, c assistant.Caller) (assistant.Toolset, error) {
			v := service.Visitor{Login: c.Login, CanRead: c.Read, CanWrite: c.Write, CanAdmin: c.Admin}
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
				out := fmt.Sprintf("Create the task “%s”", in.Subject)
				if in.Due != "" {
					out += " due " + in.Due
				}
				return out, nil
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
	name := v.Login
	if p, err := s.svc.AccessPolicy(); err == nil {
		if n := p.DisplayNames()[v.Login]; n != "" {
			name = n
		}
	}
	return assistant.Caller{Login: v.Login, Name: name, Read: v.CanRead, Write: v.CanWrite, Admin: v.CanAdmin}, nil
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
	if u, ok := p.Users[login]; ok {
		var emails []string
		for _, e := range u.Emails {
			emails = append(emails, strings.ToLower(e))
		}
		principal := ""
		if u.GitHub != "" {
			principal = "github:" + strings.ToLower(u.GitHub)
		}
		return p.Resolve(principal, emails, nil, s.cfg.Admins).View
	}
	return p.Resolve("github:"+strings.ToLower(login), nil, nil, s.cfg.Admins).View
}

// registerAssistant builds the assistant over the configured model and
// serves its routes; the service's events feed the alert rules.
func (s *Server) registerAssistant(mux *http.ServeMux) {
	c := s.cfg.Assistant
	if c.Spaces == nil {
		c.Spaces = &assistant.MemSpaces{}
	}
	if c.Dir == "" {
		c.Dir = filepath.Join(os.TempDir(), "aemarket-assistant")
	}
	a := assistant.New(assistant.Config{
		Product: s.assistantProduct(),
		Model:   c.Model,
		ModelID: c.ModelID,
		Spaces:  c.Spaces,
		Files:   &assistant.Files{Dir: c.Dir},
		Now:     s.cfg.Now,
		Log:     s.cfg.Logger,
	})
	a.Register(mux, s.assistantCaller)
	prev := s.svc.Event
	s.svc.Event = func(e service.Event) {
		if prev != nil {
			prev(e)
		}
		go a.Notify(assistant.Occurrence{Event: e.Kind, Title: e.Title, Link: e.Link, Fields: e.Fields, Actor: e.Actor}, s.canRead)
	}
}

// AssistantConfig is the personal assistant's setup: the model (nil when
// ANTHROPIC_API_KEY is not set: the panel says so), the users' spaces in
// the data repository and the folder of conversations and alerts.
type AssistantConfig struct {
	Model   assistant.Model
	ModelID string
	Spaces  assistant.Spaces
	Dir     string
}
