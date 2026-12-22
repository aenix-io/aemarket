package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// AddMCP adds the assistant's tools and prompts for the caller to the
// product's MCP server: the server the product builds for every request to
// /mcp, signed in as the employee whose Claude calls. A caller without read
// access gets none.
func (a *Assistant) AddMCP(srv *mcp.Server, c Caller) {
	if !c.Read {
		return
	}
	for _, t := range a.Tools(c) {
		t := t
		tool := &mcp.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema}
		if t.ReadOnly {
			tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
		}
		srv.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			in := req.Params.Arguments
			if len(in) == 0 {
				in = json.RawMessage("{}")
			}
			v, err := t.Run(ctx, in)
			if err != nil {
				return toolError(err), nil
			}
			raw, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, nil
		})
	}
	for _, p := range a.Prompts(c) {
		p := p
		mp := &mcp.Prompt{Name: p.Name, Title: p.Title, Description: p.Description}
		for _, arg := range p.Args {
			mp.Arguments = append(mp.Arguments, &mcp.PromptArgument{Name: arg.Name, Description: arg.Description, Required: arg.Required})
		}
		srv.AddPrompt(mp, func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			text, err := a.PromptText(c, p.Name, req.Params.Arguments)
			if err != nil {
				return nil, err
			}
			return &mcp.GetPromptResult{Description: p.Description, Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}}}, nil
		})
	}
}

const widgetSchema = `{"type":"object","description":"A widget: kind kpi, chart, table or list; source {tool, args, path} names a read tool of the product, its arguments and the dot path of the number or the list in its result; filters [{field, op, value}] with op eq, ne, gt, gte, lt, lte, contains, in, empty, notempty (value \"me\" is the user's login); group_by with agg count, sum, avg, min or max of field; for an ungrouped chart x and field; chart bar or line; columns [{field, label, format}]; sort (a field, or value for a chart), desc, limit; format number, money, percent, days, date or text; size s, m or l; link a route template with {field} holes ({key} for a group).","properties":{"id":{"type":"string"},"kind":{"type":"string","enum":["kpi","chart","table","list"]},"title":{"type":"string"},"size":{"type":"string","enum":["s","m","l"]},"source":{"type":"object","properties":{"tool":{"type":"string"},"args":{"type":"object"},"path":{"type":"string"}},"required":["tool"]},"filters":{"type":"array","items":{"type":"object"}},"group_by":{"type":"string"},"agg":{"type":"string"},"field":{"type":"string"},"chart":{"type":"string"},"x":{"type":"string"},"columns":{"type":"array","items":{"type":"object"}},"sort":{"type":"string"},"desc":{"type":"boolean"},"limit":{"type":"integer"},"format":{"type":"string"},"link":{"type":"string"}},"required":["id","kind","title","source"]}`

// reasonProp is the optional reason every propose tool takes.
const reasonProp = `"reason":{"type":"string","description":"why you propose it, with the evidence: what you saw in the data or the change log, how often, over which period; the user reads it next to Apply"}`

// proposed is what Claude is told after a proposal is stored.
func (a *Assistant) proposed(p Proposal) any {
	return map[string]string{
		"proposal_id": p.ID,
		"status":      fmt.Sprintf("waiting in the user's Assistant inbox in %s; nothing changes until they press Apply there. Tell the user it waits for them.", a.cfg.Product.Title),
	}
}

// Tools are the assistant's MCP tools for the caller: reading their space,
// previewing a widget, proposing changes and managing the proposals.
func (a *Assistant) Tools(c Caller) []Tool {
	tools := a.spaceTools(c)
	tools = append(tools, a.dashboardTools(c)...)
	tools = append(tools, a.settingsTools(c)...)
	tools = append(tools, a.actionTools(c)...)
	return append(tools, a.proposalTools(c)...)
}

// widgetTools are the product's read tools for the caller, the ones a
// widget may read; the caller closes the set.
func (a *Assistant) widgetTools(ctx context.Context, c Caller) (Toolset, error) {
	return a.cfg.Product.Tools(ctx, c)
}

func (a *Assistant) spaceTools(c Caller) []Tool {
	return []Tool{
		{
			Name: "assistant_my_space", ReadOnly: true,
			Description: "The user's personal space in " + a.cfg.Product.Title + ": their dashboards and saved views (with widgets), preferences, alert rules and the log of changes applied to the space (newest last, with whether each can still be undone); and what can be personalised: sidebar sections, landing screens, screens with their default filters, columns and fields, the events alert rules can watch, and the read tools widgets may use.",
			InputSchema: schema(`{"type":"object","properties":{}}`),
			Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
				s, err := a.Space(c)
				if err != nil {
					return nil, err
				}
				readNames, err := a.ReadToolNames(ctx, c)
				if err != nil {
					return nil, err
				}
				s = spaceOut(s)
				return map[string]any{"dashboards": s.Dashboards, "prefs": s.Prefs, "rules": s.Rules, "changes": s.Changes, "catalog": a.cfg.Product.Catalog, "widget_tools": readNames}, nil
			},
		},
		{
			Name: "assistant_alerts", ReadOnly: true,
			Description: "The user's alert inbox: what their alert rules caught, newest first, with whether they have read each.",
			InputSchema: schema(`{"type":"object","properties":{}}`),
			Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
				list, err := a.Alerts(c)
				if err != nil {
					return nil, err
				}
				return map[string]any{"alerts": list}, nil
			},
		},
		{
			Name: "assistant_preview_widget", ReadOnly: true,
			Description: "Evaluate a widget as the user would see it, without saving it: the value, the points or the first ten rows, or the error. Check a widget's source path and fields with it before proposing a dashboard.",
			InputSchema: schema(`{"type":"object","properties":{"widget":` + widgetSchema + `},"required":["widget"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					Widget Widget `json:"widget"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				set, err := a.widgetTools(ctx, c)
				if err != nil {
					return nil, err
				}
				defer set.Close()
				readNames := names(set.Tools)
				if !slices.Contains(readNames, x.Widget.Source.Tool) {
					return nil, fmt.Errorf("%q is not a tool widgets can read; use one of %s", x.Widget.Source.Tool, strings.Join(readNames, ", "))
				}
				w := a.evaluate(ctx, c, set.Tools, Dashboard{Widgets: []Widget{x.Widget}})[0]
				if len(w.Rows) > 10 {
					w.Rows = w.Rows[:10]
				}
				return w, nil
			},
		},
	}
}

func widgetTitles(d Dashboard) []string {
	out := make([]string, 0, len(d.Widgets))
	for _, w := range d.Widgets {
		out = append(out, fmt.Sprintf("%s (%s)", w.Title, w.Kind))
	}
	return out
}

func (a *Assistant) dashboardTools(c Caller) []Tool {
	return []Tool{
		{
			Name:        "assistant_propose_dashboard",
			Description: "Propose a personal dashboard or saved view: a new one (a new id) or a changed one (the id of an existing dashboard; the whole dashboard replaces it). pinned puts it in the sidebar. filters apply to every widget whose rows carry the field. It goes to the user's inbox; they apply or discard it in the product.",
			InputSchema: schema(`{"type":"object","properties":{"dashboard":{"type":"object","properties":{"id":{"type":"string","description":"lowercase letters, digits and dashes"},"name":{"type":"string"},"pinned":{"type":"boolean"},"filters":{"type":"array","items":{"type":"object"}},"widgets":{"type":"array","items":` + widgetSchema + `}},"required":["id","name","widgets"]},` + reasonProp + `},"required":["dashboard"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					Dashboard Dashboard `json:"dashboard"`
					Reason    string    `json:"reason"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				d := x.Dashboard
				d.By = "assistant"
				readNames, err := a.ReadToolNames(ctx, c)
				if err != nil {
					return nil, err
				}
				if probs := ValidateDashboard(d, readNames); len(probs) > 0 {
					return nil, errors.New(strings.Join(probs, "; "))
				}
				s, err := a.cfg.Spaces.Get(c.Login)
				if err != nil {
					return nil, err
				}
				verb := "Create"
				if _, old := s.dashboard(d.ID); old != nil {
					verb = "Change"
				}
				p, err := a.propose(c, "dashboard", fmt.Sprintf("%s the dashboard “%s” with %d widgets", verb, d.Name, len(d.Widgets)), x.Reason, widgetTitles(d), d)
				if err != nil {
					return nil, err
				}
				return a.proposed(p), nil
			},
		},
		{
			Name:        "assistant_propose_delete_dashboard",
			Description: "Propose deleting one of the user's dashboards by id.",
			InputSchema: schema(`{"type":"object","properties":{"dashboard_id":{"type":"string"},` + reasonProp + `},"required":["dashboard_id"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					ID     string `json:"dashboard_id"`
					Reason string `json:"reason"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				s, err := a.cfg.Spaces.Get(c.Login)
				if err != nil {
					return nil, err
				}
				_, d := s.dashboard(x.ID)
				if d == nil {
					return nil, fmt.Errorf("the user has no dashboard %q", x.ID)
				}
				p, err := a.propose(c, "delete_dashboard", fmt.Sprintf("Delete the dashboard “%s”", d.Name), x.Reason, nil, map[string]string{"dashboard_id": x.ID})
				if err != nil {
					return nil, err
				}
				return a.proposed(p), nil
			},
		},
	}
}

func (a *Assistant) settingsTools(c Caller) []Tool {
	return []Tool{
		{
			Name:        "assistant_propose_prefs",
			Description: "Propose a change of the user's own preferences (never anyone else's, never global settings): landing (a route from the catalogue's landings, or /my/dashboards/<id>), hidden and pinned sidebar sections (ids from the catalogue; dashboard:<id> pins a dashboard), density (comfortable or compact) and per screen id the default filters (filter id to value id), columns and field order. Fields left out stay; a screen set to null drops its defaults. Read assistant_my_space first for the catalogue.",
			InputSchema: schema(`{"type":"object","properties":{"patch":{"type":"object","properties":{"landing":{"type":"string"},"hidden":{"type":"array","items":{"type":"string"}},"pinned":{"type":"array","items":{"type":"string"}},"density":{"type":"string","enum":["comfortable","compact"]},"screens":{"type":"object"}}},"summary":{"type":"string","description":"one sentence in the user's language saying what changes"},` + reasonProp + `},"required":["patch","summary"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					Patch   PrefsPatch `json:"patch"`
					Summary string     `json:"summary"`
					Reason  string     `json:"reason"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				s, err := a.cfg.Spaces.Get(c.Login)
				if err != nil {
					return nil, err
				}
				if probs := ValidatePrefs(x.Patch.Apply(s.Prefs), a.cfg.Product.Catalog, s.Dashboards); len(probs) > 0 {
					return nil, errors.New(strings.Join(probs, "; "))
				}
				sum := clip(x.Summary, 200)
				if sum == "" {
					sum = "Change your settings"
				}
				p, err := a.propose(c, "prefs", sum, x.Reason, nil, x.Patch)
				if err != nil {
					return nil, err
				}
				return a.proposed(p), nil
			},
		},
		{
			Name:        "assistant_propose_rule",
			Description: "Propose an alert rule: when an event of the catalogue happens and its fields match every condition, the user gets an alert in the product. A rule with the id of an existing rule replaces it.",
			InputSchema: schema(`{"type":"object","properties":{"rule":{"type":"object","properties":{"id":{"type":"string"},"name":{"type":"string"},"event":{"type":"string"},"conditions":{"type":"array","items":{"type":"object","properties":{"field":{"type":"string"},"op":{"type":"string"},"value":{}},"required":["field","op"]}}},"required":["id","name","event"]},` + reasonProp + `},"required":["rule"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					Rule   Rule   `json:"rule"`
					Reason string `json:"reason"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				if probs := ValidateRule(x.Rule, a.cfg.Product.Catalog); len(probs) > 0 {
					return nil, errors.New(strings.Join(probs, "; "))
				}
				var details []string
				for _, f := range x.Rule.Conditions {
					details = append(details, fmt.Sprintf("%s %s %v", f.Field, f.Op, f.Value))
				}
				p, err := a.propose(c, "rule", fmt.Sprintf("Alert me: %s", x.Rule.Name), x.Reason, details, x.Rule)
				if err != nil {
					return nil, err
				}
				return a.proposed(p), nil
			},
		},
		{
			Name:        "assistant_propose_delete_rule",
			Description: "Propose removing one of the user's alert rules by id.",
			InputSchema: schema(`{"type":"object","properties":{"rule_id":{"type":"string"},` + reasonProp + `},"required":["rule_id"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					ID     string `json:"rule_id"`
					Reason string `json:"reason"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				s, err := a.cfg.Spaces.Get(c.Login)
				if err != nil {
					return nil, err
				}
				i := slices.IndexFunc(s.Rules, func(r Rule) bool { return r.ID == x.ID })
				if i < 0 {
					return nil, fmt.Errorf("the user has no rule %q", x.ID)
				}
				p, err := a.propose(c, "delete_rule", fmt.Sprintf("Stop the alert “%s”", s.Rules[i].Name), x.Reason, nil, map[string]string{"rule_id": x.ID})
				if err != nil {
					return nil, err
				}
				return a.proposed(p), nil
			},
		},
	}
}

// actionTools propose the product's actions the caller may apply. The
// action's own input goes under input.
func (a *Assistant) actionTools(c Caller) []Tool {
	var tools []Tool
	for _, act := range a.cfg.Product.Actions {
		if act.NeedsWrite && !c.Write {
			continue
		}
		act := act
		tools = append(tools, Tool{
			Name:        "assistant_propose_" + act.Name,
			Description: act.Description + " It is only proposed: the user applies it in the product.",
			InputSchema: schema(`{"type":"object","properties":{"input":` + string(act.InputSchema) + `,` + reasonProp + `},"required":["input"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					Input  json.RawMessage `json:"input"`
					Reason string          `json:"reason"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				sum, err := act.Summarize(c, x.Input)
				if err != nil {
					return nil, err
				}
				p, err := a.propose(c, "action:"+act.Name, sum, x.Reason, nil, x.Input)
				if err != nil {
					return nil, err
				}
				return a.proposed(p), nil
			},
		})
	}
	return tools
}

func (a *Assistant) proposalTools(c Caller) []Tool {
	return []Tool{
		{
			Name: "assistant_proposals", ReadOnly: true,
			Description: "The proposals you (the user's Claude) made, newest first: pending ones wait in the user's inbox; applied, discarded (with the user's reason when given) and withdrawn ones are history. Read it before proposing so you do not repeat what the user discarded.",
			InputSchema: schema(`{"type":"object","properties":{"status":{"type":"string","enum":["pending","applied","discarded","withdrawn"]}}}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					Status string `json:"status"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				list, err := a.Proposals(c, x.Status)
				if err != nil {
					return nil, err
				}
				return map[string]any{"proposals": list}, nil
			},
		},
		{
			Name:        "assistant_withdraw_proposal",
			Description: "Withdraw one of your pending proposals (it is wrong, outdated or replaced by a newer one); it leaves the user's inbox.",
			InputSchema: schema(`{"type":"object","properties":{"proposal_id":{"type":"string"},"reason":{"type":"string"}},"required":["proposal_id"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					ID     string `json:"proposal_id"`
					Reason string `json:"reason"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				p, err := a.WithdrawProposal(c, x.ID, x.Reason)
				if errors.Is(err, ErrNotFound) {
					return nil, fmt.Errorf("the user has no proposal %q", x.ID)
				}
				if err != nil {
					return nil, err
				}
				return map[string]any{"proposal": p}, nil
			},
		},
	}
}

// toolError is a refusal or a mistake in the input, returned to Claude as
// the tool's result so it can correct the call, not as a protocol error.
func toolError(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
}
