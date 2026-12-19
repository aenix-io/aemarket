package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// PrefsPatch changes some preferences: a field left out stays; a screen
// set to null drops its defaults.
type PrefsPatch struct {
	Landing *string                 `json:"landing,omitempty"`
	Hidden  *[]string               `json:"hidden,omitempty"`
	Pinned  *[]string               `json:"pinned,omitempty"`
	Density *string                 `json:"density,omitempty"`
	Screens map[string]*ScreenPrefs `json:"screens,omitempty"`
}

// Apply returns the preferences with the patch applied.
func (p PrefsPatch) Apply(old Prefs) Prefs {
	out := old
	out.Hidden = slices.Clone(old.Hidden)
	out.Pinned = slices.Clone(old.Pinned)
	if p.Landing != nil {
		out.Landing = *p.Landing
	}
	if p.Hidden != nil {
		out.Hidden = *p.Hidden
	}
	if p.Pinned != nil {
		out.Pinned = *p.Pinned
	}
	if p.Density != nil {
		out.Density = *p.Density
	}
	if len(p.Screens) > 0 {
		screens := map[string]ScreenPrefs{}
		for k, v := range old.Screens {
			screens[k] = v
		}
		for k, v := range p.Screens {
			if v == nil {
				delete(screens, k)
			} else {
				screens[k] = *v
			}
		}
		out.Screens = screens
	}
	return out
}

// decodeStrict decodes JSON and refuses unknown fields, so a misspelt
// field is reported to the model instead of being dropped.
func decodeStrict(raw json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

func names(ts []Tool) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.Name)
	}
	return out
}

const widgetSchema = `{"type":"object","description":"A widget: kind kpi, chart, table or list; source {tool, args, path} names a read tool, its arguments and the dot path of the number or the list in its result; filters [{field, op, value}] with op eq, ne, gt, gte, lt, lte, contains, in, empty, notempty (value \"me\" is the user's login); group_by with agg count, sum, avg, min or max of field; for an ungrouped chart x and field; chart bar or line; columns [{field, label, format}]; sort (a field, or value for a chart), desc, limit; format number, money, percent, days, date or text; size s, m or l; link a route template with {field} holes ({key} for a group).","properties":{"id":{"type":"string"},"kind":{"type":"string","enum":["kpi","chart","table","list"]},"title":{"type":"string"},"size":{"type":"string","enum":["s","m","l"]},"source":{"type":"object","properties":{"tool":{"type":"string"},"args":{"type":"object"},"path":{"type":"string"}},"required":["tool"]},"filters":{"type":"array","items":{"type":"object"}},"group_by":{"type":"string"},"agg":{"type":"string"},"field":{"type":"string"},"chart":{"type":"string"},"x":{"type":"string"},"columns":{"type":"array","items":{"type":"object"}},"sort":{"type":"string"},"desc":{"type":"boolean"},"limit":{"type":"integer"},"format":{"type":"string"},"link":{"type":"string"}},"required":["id","kind","title","source"]}`

// ownTools are the assistant's own tools: the user's space, the widget
// preview and the proposals. A proposal is added to the conversation and
// to fresh, so the panel shows it at once.
func (a *Assistant) ownTools(c Caller, conv *Conversation, read []Tool, fresh *[]Proposal) []Tool {
	readNames := names(read)
	propose := func(kind, summary string, payload any) (any, error) {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		p := Proposal{ID: newID(), Kind: kind, Summary: summary, Payload: raw, Status: "pending", At: stamp(a.cfg.Now())}
		conv.Proposals = append(conv.Proposals, p)
		*fresh = append(*fresh, p)
		return map[string]string{"proposal_id": p.ID, "status": "shown to the user with Apply and Discard; nothing is changed until they click Apply"}, nil
	}
	tools := a.spaceTools(c, read, readNames)
	tools = append(tools, a.dashboardTools(c, readNames, propose)...)
	tools = append(tools, a.settingsTools(c, propose)...)
	return append(tools, a.actionTools(c, propose)...)
}

// proposeFunc records a proposal and returns what the model is told.
type proposeFunc func(kind, summary string, payload any) (any, error)

// spaceTools read the user's space and preview a widget.
func (a *Assistant) spaceTools(c Caller, read []Tool, readNames []string) []Tool {
	return []Tool{
		{
			Name: "my_space", Label: "Reading your dashboards and settings",
			Description: "The user's own dashboards and views (with their widgets), preferences and alert rules, and what can be personalised in this product: sections, landing screens, screens with their default filters, columns and fields, and the events alert rules can watch.",
			InputSchema: schema(`{"type":"object","properties":{}}`),
			Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
				s, err := a.cfg.Spaces.Get(c.Login)
				if err != nil {
					return nil, err
				}
				return map[string]any{"dashboards": s.Dashboards, "prefs": s.Prefs, "rules": s.Rules, "catalog": a.cfg.Product.Catalog, "read_tools": readNames}, nil
			},
		},
		{
			Name: "preview_widget", Label: "Checking a widget",
			Description: "Evaluate a widget as the user would see it, without saving it: the value, the points or the first rows, or the error. Use it to check a widget's source path and fields before proposing a dashboard.",
			InputSchema: schema(`{"type":"object","properties":{"widget":` + widgetSchema + `},"required":["widget"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					Widget Widget `json:"widget"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				if !slices.Contains(readNames, x.Widget.Source.Tool) {
					return nil, fmt.Errorf("%q is not a read tool; use one of %s", x.Widget.Source.Tool, strings.Join(readNames, ", "))
				}
				d := a.evaluate(ctx, c, read, Dashboard{Widgets: []Widget{x.Widget}})
				w := d[0]
				if len(w.Rows) > 10 {
					w.Rows = w.Rows[:10]
				}
				return w, nil
			},
		},
	}
}

// dashboardTools propose a dashboard or its deletion.
func (a *Assistant) dashboardTools(c Caller, readNames []string, propose proposeFunc) []Tool {
	return []Tool{
		{
			Name: "propose_dashboard", Label: "Preparing a dashboard",
			Description: "Propose a personal dashboard or saved view for the user: a new one (a new id) or a changed one (the id of an existing dashboard; the whole dashboard replaces it). pinned puts it in the sidebar. filters apply to every widget whose rows carry the field. The user applies or discards it.",
			InputSchema: schema(`{"type":"object","properties":{"dashboard":{"type":"object","properties":{"id":{"type":"string","description":"lowercase letters, digits and dashes"},"name":{"type":"string"},"pinned":{"type":"boolean"},"filters":{"type":"array","items":{"type":"object"}},"widgets":{"type":"array","items":` + widgetSchema + `}},"required":["id","name","widgets"]}},"required":["dashboard"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					Dashboard Dashboard `json:"dashboard"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				d := x.Dashboard
				d.By = "assistant"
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
				return propose("dashboard", fmt.Sprintf("%s the dashboard “%s” with %d widgets", verb, d.Name, len(d.Widgets)), d)
			},
		},
		{
			Name: "propose_delete_dashboard", Label: "Preparing a change",
			Description: "Propose deleting one of the user's dashboards by id.",
			InputSchema: schema(`{"type":"object","properties":{"dashboard_id":{"type":"string"}},"required":["dashboard_id"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					ID string `json:"dashboard_id"`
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
				return propose("delete_dashboard", fmt.Sprintf("Delete the dashboard “%s”", d.Name), x)
			},
		},
	}
}

// settingsTools propose preferences and alert rules.
func (a *Assistant) settingsTools(c Caller, propose proposeFunc) []Tool {
	return []Tool{
		{
			Name: "propose_preferences", Label: "Preparing your settings",
			Description: "Propose a change of the user's own preferences (never anyone else's, never global settings): landing (a route from the catalogue's landings, or /my/dashboards/<id>), hidden and pinned sidebar sections (ids from the catalogue; dashboard:<id> pins a dashboard), density (comfortable or compact) and per screen id the default filters (filter id to value id), columns and field order. Fields left out stay; a screen set to null drops its defaults. Read my_space first for the catalogue.",
			InputSchema: schema(`{"type":"object","properties":{"patch":{"type":"object","properties":{"landing":{"type":"string"},"hidden":{"type":"array","items":{"type":"string"}},"pinned":{"type":"array","items":{"type":"string"}},"density":{"type":"string","enum":["comfortable","compact"]},"screens":{"type":"object"}}},"summary":{"type":"string","description":"one sentence in the user's language saying what changes"}},"required":["patch","summary"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					Patch   PrefsPatch `json:"patch"`
					Summary string     `json:"summary"`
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
				sum := strings.TrimSpace(x.Summary)
				if sum == "" {
					sum = "Change your settings"
				}
				return propose("prefs", sum, x.Patch)
			},
		},
		{
			Name: "propose_alert_rule", Label: "Preparing an alert",
			Description: "Propose an alert rule for the user: when an event of the catalogue happens and its fields match every condition, the user gets an alert. A rule with the id of an existing rule replaces it.",
			InputSchema: schema(`{"type":"object","properties":{"rule":{"type":"object","properties":{"id":{"type":"string"},"name":{"type":"string"},"event":{"type":"string"},"conditions":{"type":"array","items":{"type":"object","properties":{"field":{"type":"string"},"op":{"type":"string"},"value":{}},"required":["field","op"]}}},"required":["id","name","event"]}},"required":["rule"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					Rule Rule `json:"rule"`
				}
				if err := decodeStrict(in, &x); err != nil {
					return nil, err
				}
				if probs := ValidateRule(x.Rule, a.cfg.Product.Catalog); len(probs) > 0 {
					return nil, errors.New(strings.Join(probs, "; "))
				}
				return propose("rule", fmt.Sprintf("Alert me: %s", x.Rule.Name), x.Rule)
			},
		},
		{
			Name: "propose_delete_alert_rule", Label: "Preparing a change",
			Description: "Propose removing one of the user's alert rules by id.",
			InputSchema: schema(`{"type":"object","properties":{"rule_id":{"type":"string"}},"required":["rule_id"]}`),
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				var x struct {
					ID string `json:"rule_id"`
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
				return propose("delete_rule", fmt.Sprintf("Stop the alert “%s”", s.Rules[i].Name), x)
			},
		},
	}
}

// actionTools propose the product's actions the caller may apply.
func (a *Assistant) actionTools(c Caller, propose proposeFunc) []Tool {
	var tools []Tool
	for _, act := range a.cfg.Product.Actions {
		if act.NeedsWrite && !c.Write {
			continue
		}
		act := act
		tools = append(tools, Tool{
			Name: "propose_" + act.Name, Label: "Preparing a change", Description: act.Description + " It is only proposed: the user applies it.",
			InputSchema: act.InputSchema,
			Run: func(ctx context.Context, in json.RawMessage) (any, error) {
				sum, err := act.Summarize(c, in)
				if err != nil {
					return nil, err
				}
				return propose("action:"+act.Name, sum, in)
			},
		})
	}
	return tools
}

// evaluate runs a dashboard's widgets for the caller; a tool called with
// the same arguments twice is called once.
func (a *Assistant) evaluate(ctx context.Context, c Caller, read []Tool, d Dashboard) []WidgetData {
	cache := map[string]any{}
	errs := map[string]error{}
	out := make([]WidgetData, 0, len(d.Widgets))
	for _, w := range d.Widgets {
		key, _ := json.Marshal([]any{w.Source.Tool, w.Source.Args})
		k := string(key)
		if _, done := cache[k]; !done && errs[k] == nil {
			i := slices.IndexFunc(read, func(t Tool) bool { return t.Name == w.Source.Tool })
			if i < 0 {
				errs[k] = fmt.Errorf("%s is not available to this account", w.Source.Tool)
			} else {
				args, _ := json.Marshal(w.Source.Args)
				if w.Source.Args == nil {
					args = []byte("{}")
				}
				v, err := read[i].Run(ctx, args)
				if err != nil {
					errs[k] = err
				} else {
					cache[k] = v
				}
			}
		}
		if err := errs[k]; err != nil {
			out = append(out, WidgetData{ID: w.ID, Kind: w.Kind, Title: w.Title, Size: w.Size, Error: err.Error()})
			continue
		}
		out = append(out, Evaluate(w, cache[k], d.Filters, c.Login))
	}
	return out
}

// DashboardData evaluates one of the caller's dashboards.
func (a *Assistant) DashboardData(ctx context.Context, c Caller, id string) ([]WidgetData, error) {
	s, err := a.cfg.Spaces.Get(c.Login)
	if err != nil {
		return nil, err
	}
	_, d := s.dashboard(id)
	if d == nil {
		return nil, ErrNotFound
	}
	set, err := a.cfg.Product.Tools(ctx, c)
	if err != nil {
		return nil, err
	}
	defer set.Close()
	return a.evaluate(ctx, c, set.Tools, *d), nil
}

// ReadToolNames are the read tools the caller has.
func (a *Assistant) ReadToolNames(ctx context.Context, c Caller) ([]string, error) {
	set, err := a.cfg.Product.Tools(ctx, c)
	if err != nil {
		return nil, err
	}
	defer set.Close()
	return names(set.Tools), nil
}

// reshape round-trips a stored Before value (decoded from YAML as maps)
// into its type.
func reshape(v any, into any) error {
	raw, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(raw, into)
}
