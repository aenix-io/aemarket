package mcptools

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"

	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The workspace: who the caller is, the settings and lists, access, the
// audit log, the Trash and the caller's own notifications and space.
var restAdminTools = []restTool{
	{
		Name: "crm_whoami", Hints: reads,
		Doc:  "Who the caller is and what the server has switched on.",
		By:   "what",
		Args: struct{}{},
		Ops: []op{
			{Name: "me", Route: "GET /me", Doc: "the login, the role, the rights, the connected services, the users, the locale and the workspace settings (settings; the CRM's own under settings.crm)"},
			{Name: "access", Route: "GET /access", Doc: "only the login, the role and whether it may read and write"},
			{Name: "assistant", Route: "GET /assistant/status", Doc: "the assistant: what can be personalised, the MCP address and how many proposals wait"},
		},
	},
	{
		Name: "crm_config", Hints: reads,
		Doc: "The CRM's configuration.",
		By:  "what",
		Ops: []op{
			{Name: "config", Route: "GET /crm/config", Doc: "pipelines and stages, custom fields, card layouts, lists (lost reasons, deal types, sources, products), where deals start (targets), the CRM settings, and how many deals or records use each"},
			{Name: "everything", Route: "GET /crm", Doc: "the whole CRM view with every record; large, prefer the tools that filter"},
		},
		Args: struct{}{},
	},
	{
		Name: "crm_settings_save", Hints: writes,
		Doc: "Change the CRM's settings and lists.",
		By:  "section",
		Args: struct {
			Settings *model.CRMSettings         `json:"settings,omitempty" jsonschema:"section settings: service_mailbox (the id of the connected mailbox system mail goes from, or empty for none), remind_by_mail, form_repeat_hours"`
			Lists    *model.Lists               `json:"lists,omitempty" jsonschema:"section lists: a list given replaces the one on record"`
			Targets  map[string]model.CRMTarget `json:"targets,omitempty" jsonschema:"section targets: by category, the pipeline and stage Create deal opens in; replaces the whole table"`
		}{},
		Ops: []op{
			{Name: "settings", Route: "PUT /crm/settings", Body: "settings", Merge: "/crm/config", MergeAt: "settings", Admin: true, Doc: "the service mailbox, reminders by mail and the form repeat window; fields left out stay"},
			{Name: "lists", Route: "PUT /crm/lists", Body: "lists", Merge: "/crm/config", MergeAt: "config.lists", Admin: true, Doc: "lost reasons, deal types, sources, products; lists left out stay"},
			{Name: "targets", Route: "PUT /crm/targets", Body: "targets", Admin: true, Doc: "where deals start"},
		},
	},
	{
		Name: "sales_settings_save", Hints: writes,
		Doc:  "Change the workspace settings (read them with crm_whoami, settings): the outreach method, the currency and rates, the locale, weekly targets, the sending rules of sequences (mail) and campaigns, enrichment budgets. Only the fields given change, except fx: a table given replaces the one on record.",
		Args: model.Settings{},
		Ops:  []op{{Route: "PATCH /settings", Body: "*", Admin: true}},
	},
	{
		Name: "crm_access", Hints: reads,
		Doc:  "Who may do what in the workspace.",
		By:   "what",
		Args: struct{}{},
		Ops: []op{
			{Name: "policy", Route: "GET /access/policy", Admin: true, Doc: "the access policy: users, admins, role bindings, custom roles"},
			{Name: "review", Route: "GET /access/review", Admin: true, Doc: "what the policy gives each known person and group"},
		},
	},
	{
		Name: "crm_access_policy_save", Hints: destroys,
		Doc: "Replace the access policy whole: read it with crm_access first and send it back with the change. It decides who can sign in and what they may do.",
		Args: struct {
			Policy            access.Policy `json:"policy"`
			ConfirmAccessLoss bool          `json:"confirm_access_loss,omitempty" jsonschema:"true when the caller agreed to lose their own admin access with this change"`
		}{},
		Ops: []op{{Route: "PUT /access/policy", Need: []string{"policy"}, Admin: true, Confirm: true, Build: func(in args) ([]byte, string, http.Header, error) {
			h := http.Header{}
			if in.text("confirm_access_loss") == "true" {
				h.Set("X-Confirm-Access-Loss", "true")
			}
			body := in["policy"]
			delete(in, "policy")
			delete(in, "confirm_access_loss")
			return body, "application/json", h, nil
		}}},
	},
	{
		Name: "crm_audit_log", Hints: reads,
		Doc:  "The audit log, newest first: sign-ins, sign-outs, MCP grants and exports, with who and when.",
		Args: service.AuditFilter{},
		Ops:  []op{{Route: "GET /crm/audit", Query: []string{"month", "kind", "actor"}, Admin: true}},
	},
	{
		Name: "crm_ops_status", Hints: reads,
		Doc:  "The operations status: the store's sync, the backup's age, the mailboxes, the queues and what an admin must act on.",
		Args: struct{}{},
		Ops:  []op{{Route: "GET /status", Admin: true}},
	},
	{
		Name: "crm_trash", Hints: reads,
		Doc:  "Changes that can still be undone, with the undo_id crm_undo takes.",
		By:   "what",
		Args: struct{}{},
		Ops: []op{
			{Name: "deleted", Route: "GET /crm/trash", Doc: "deleted records and merges the caller may read (needs edit access)"},
			{Name: "changes", Route: "GET /crm/activity-log", Admin: true, Doc: "bulk edits, imports and merges"},
		},
	},
	{
		Name: "crm_undo", Hints: writes,
		Doc: "Undo a deletion, a merge, a bulk edit or an import of crm_trash: the deleted records come back, a changed one is put back when nobody edited it since. A bulk edit is undone by admins.",
		Args: struct {
			UndoID string `json:"undo_id"`
		}{},
		Ops: []op{{Route: "POST /crm/undo/{undo_id}/revert"}},
	},
	{
		Name: "crm_notifications", Hints: reads,
		Doc: "The caller's own bell.",
		By:  "what",
		Args: struct {
			All bool `json:"all,omitempty" jsonschema:"notifications: the seen ones too"`
		}{},
		Ops: []op{
			{Name: "notifications", Route: "GET /crm/notifications", Query: []string{"all"}, Doc: "the unseen notifications"},
			{Name: "reminders", Route: "GET /crm/reminders", Doc: "the caller's activities due to be reminded of"},
		},
	},
	{
		Name: "crm_notifications_seen", Hints: writes,
		Doc: "Clear the caller's own bell.",
		By:  "what",
		Args: struct {
			IDs        []string `json:"ids,omitempty" jsonschema:"notifications: only these; every one when empty"`
			ActivityID string   `json:"activity_id,omitempty"`
		}{},
		Ops: []op{
			{Name: "notifications", Route: "POST /crm/notifications/seen", Body: "*", Doc: "mark notifications seen"},
			{Name: "reminder", Route: "POST /crm/activities/{activity_id}/reminded", Doc: "mark an activity's reminder shown"},
		},
	},
	{
		Name: "assistant_dashboard_data", Hints: reads,
		Doc: "The values of the widgets of one of the user's own dashboards (assistant_my_space lists them), as the user sees them.",
		Args: struct {
			DashboardID string `json:"dashboard_id"`
		}{},
		Ops: []op{{Route: "GET /assistant/dashboards/{dashboard_id}/data"}},
	},
	{
		Name: "assistant_space_update", Hints: writes,
		Doc: "Small changes of the user's own space, made at once. Dashboards, settings and alert rules are proposed with the assistant_propose_* tools instead.",
		Args: struct {
			IDs      []string `json:"ids,omitempty" jsonschema:"order_dashboards: every dashboard id in the new order; read_alerts: these alerts, all when empty"`
			ChangeID string   `json:"change_id,omitempty" jsonschema:"undo_change: a change of assistant_my_space"`
		}{},
		Ops: []op{
			{Name: "order_dashboards", Route: "POST /assistant/dashboards/order", Need: []string{"ids"}, Body: "*", Doc: "reorder the dashboards"},
			{Name: "read_alerts", Route: "POST /assistant/alerts/read", Body: "*", Doc: "mark alerts read"},
			{Name: "undo_change", Route: "POST /assistant/changes/{change_id}/undo", Doc: "undo a change applied to the space"},
		},
	},
	{
		Name: "sales_state", Hints: reads,
		Doc: "What the Dream 100 screens load, by part: settings, playbooks, templates (the sequences' email templates), alumni, excluded and every other part of the outreach. Without parts it lists their names and sizes; use it for what no other tool returns.",
		Args: struct {
			Parts []string `json:"parts,omitempty" jsonschema:"the parts to return"`
		}{},
		Ops: []op{{Route: "GET /state", Local: []string{"parts"}, Shape: stateParts}},
	},
	{
		Name: "crm_directory", Hints: reads,
		Doc:  "Every company and person by id and name, as the pickers of the interface list them. Large: use crm_search or sales_find to look one up.",
		Args: struct{}{},
		Ops:  []op{{Route: "GET /directory"}},
	},
}

// stateParts keeps the named parts of the state, or lists what there is.
func stateParts(in args, v any) (any, error) {
	state, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("the state is not an object")
	}
	parts := in.texts("parts")
	out := map[string]any{}
	for _, p := range parts {
		x, ok := state[p]
		if !ok {
			return nil, fmt.Errorf("the state has no part %q; call without parts to list them", p)
		}
		out[p] = x
	}
	if len(parts) > 0 {
		return out, nil
	}
	type part struct {
		Name  string `json:"name"`
		Bytes int    `json:"bytes"`
	}
	list := make([]part, 0, len(state))
	for name, x := range state {
		raw, err := json.Marshal(x)
		if err != nil {
			return nil, err
		}
		list = append(list, part{name, len(raw)})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return map[string]any{"parts": list}, nil
}
