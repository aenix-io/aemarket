package server

import (
	"fmt"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/assistant"
)

// DemoAssistant is the scripted model of --dev-assistant-fake: it calls
// aemarket's real tools over the demo data, so the panel, the proposals,
// the dashboards and the settings can be shown and tested without the
// Claude API. It is never used with a real key.
func DemoAssistant() assistant.Model {
	return assistant.NewDemoModel([]assistant.DemoRule{
		{
			Match: []string{"cold", "quiet"},
			Calls: []assistant.DemoCall{{Tool: "sales_today", Input: map[string]any{}}},
			Answer: func(r []string) string {
				m, _ := assistant.DemoValue(r[0]).(map[string]any)
				quiet, _ := m["gone_quiet"].([]any)
				if len(quiet) == 0 {
					return "Nobody in the outreach has gone quiet: every person was touched within the quiet window. See [today's actions](/)."
				}
				var b strings.Builder
				fmt.Fprintf(&b, "**%d people** in the outreach have gone quiet ([today's actions](/)):\n\n", len(quiet))
				for i, x := range quiet {
					if i == 8 {
						fmt.Fprintf(&b, "- and %d more\n", len(quiet)-8)
						break
					}
					p, _ := x.(map[string]any)
					days := ""
					if d, ok := p["quiet_days"].(float64); ok {
						days = fmt.Sprintf(", quiet for %.0f days", d)
					}
					fmt.Fprintf(&b, "- [%v](/people/%v) at %v%s\n", p["name"], p["id"], p["company"], days)
				}
				b.WriteString("\nI counted a person as quiet the way the Actions screen does.")
				return b.String()
			},
		},
		{
			Match: []string{"forecast", "by owner"},
			Calls: []assistant.DemoCall{{Tool: "crm_deals", Input: map[string]any{"status": "open"}}},
			Answer: func(r []string) string {
				m, _ := assistant.DemoValue(r[0]).(map[string]any)
				deals, _ := m["deals"].([]any)
				cur, _ := m["report_currency"].(string)
				total := map[string]float64{}
				weighted := map[string]float64{}
				for _, x := range deals {
					d, _ := x.(map[string]any)
					o, _ := d["owner"].(string)
					if o == "" {
						o = "nobody"
					}
					a, _ := d["amount_report"].(float64)
					w, _ := d["weighted"].(float64)
					total[o] += a
					weighted[o] += w
				}
				owners := make([]string, 0, len(total))
				for o := range total {
					owners = append(owners, o)
				}
				sort.Slice(owners, func(i, j int) bool { return weighted[owners[i]] > weighted[owners[j]] })
				var b strings.Builder
				fmt.Fprintf(&b, "The open pipeline by owner, from [%d open deals](/crm/deals?view=deals.open), in %s:\n\n| Owner | Open | Weighted |\n|---|--:|--:|\n", len(deals), cur)
				for _, o := range owners {
					fmt.Fprintf(&b, "| %s | %.0f | %.0f |\n", o, total[o], weighted[o])
				}
				b.WriteString("\nWeighted is each deal's amount times its probability; I took every open deal, whatever its expected close.")
				return b.String()
			},
		},
		{
			Match: []string{"dashboard"},
			Calls: []assistant.DemoCall{{Tool: "propose_dashboard", Input: map[string]any{"dashboard": map[string]any{
				"id": "my-open-deals", "name": "My open deals", "pinned": true,
				"widgets": []map[string]any{
					{"id": "count", "kind": "kpi", "title": "Open deals", "source": map[string]any{"tool": "crm_deals", "args": map[string]any{"status": "open"}, "path": "deals"}, "filters": []map[string]any{{"field": "owner", "op": "eq", "value": "me"}}, "agg": "count", "link": "/crm/deals?view=deals.mine"},
					{"id": "weighted", "kind": "kpi", "title": "Weighted pipeline", "source": map[string]any{"tool": "crm_deals", "args": map[string]any{"status": "open"}, "path": "deals"}, "filters": []map[string]any{{"field": "owner", "op": "eq", "value": "me"}}, "agg": "sum", "field": "weighted", "format": "money", "link": "/crm/deals?view=deals.mine"},
					{"id": "by-stage", "kind": "chart", "title": "By stage", "size": "m", "chart": "bar", "source": map[string]any{"tool": "crm_deals", "args": map[string]any{"status": "open"}, "path": "deals"}, "filters": []map[string]any{{"field": "owner", "op": "eq", "value": "me"}}, "group_by": "stage_name", "agg": "sum", "field": "amount_report", "format": "money"},
					{"id": "list", "kind": "table", "title": "Deals", "size": "l", "source": map[string]any{"tool": "crm_deals", "args": map[string]any{"status": "open"}, "path": "deals"}, "filters": []map[string]any{{"field": "owner", "op": "eq", "value": "me"}}, "columns": []map[string]any{{"field": "title"}, {"field": "company"}, {"field": "stage_name", "label": "Stage"}, {"field": "amount_report", "label": "Amount", "format": "money"}, {"field": "expected_close"}}, "sort": "amount_report", "desc": true, "limit": 20, "link": "/crm/deals/{id}"},
				},
			}}}},
			Answer: func(r []string) string {
				return "I prepared the dashboard **My open deals**: the count and the weighted value of your open deals, the amounts by stage and the list of deals. Apply it to save it under My dashboards and pin it to the sidebar."
			},
		},
		{
			Match: []string{"tell me when", "notify", "alert"},
			Calls: []assistant.DemoCall{{Tool: "propose_alert_rule", Input: map[string]any{"rule": map[string]any{
				"id": "big-deal-moves", "name": "A deal over 50,000 moves", "event": "deal.moved",
				"conditions": []map[string]any{{"field": "amount_report", "op": "gt", "value": 50000}},
			}}}},
			Answer: func(r []string) string {
				return "I prepared the rule: when a deal worth more than 50,000 in the report currency moves to another stage, you get an alert in the assistant's Alerts tab. Apply it to switch it on."
			},
		},
		{
			Match: []string{"by default", "landing", "open the", "only my"},
			Calls: []assistant.DemoCall{{Tool: "propose_preferences", Input: map[string]any{
				"summary": "Open CRM › Deals on My deals by default",
				"patch":   map[string]any{"screens": map[string]any{"deals": map[string]any{"filters": map[string]any{"view": "deals.mine"}}}},
			}}},
			Answer: func(r []string) string {
				return "I prepared the change: the Deals list will open on **My deals**. Apply it; you can undo it in My settings."
			},
		},
		{
			Match: []string{"task", "remind me"},
			Calls: []assistant.DemoCall{{Tool: "propose_create_task", Input: map[string]any{"subject": "Review the pipeline before Monday"}}},
			Answer: func(r []string) string {
				return "I prepared the task **Review the pipeline before Monday**. Apply it to create it in your Tasks."
			},
		},
		{
			Match: []string{"deal", "pipeline", "won"},
			Calls: []assistant.DemoCall{{Tool: "sales_pipeline", Input: map[string]any{}}},
			Answer: func(r []string) string {
				return "Here is the pipeline report as the [Pipeline screen](/pipeline) shows it; open it for the stages, the forecast and the overdue deals."
			},
		},
	}, "This is the demo model of a local run: it knows a few scripted questions (who went cold, forecast by owner, make a dashboard, tell me when a deal moves, open Deals on My deals by default, add a task). Connect the Claude API key for real answers.")
}
