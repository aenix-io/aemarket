package mcptools

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The hints a client reads before it lets a tool run: whether the tool only
// reads, whether it may destroy something, and whether it reaches outside
// aemarket (mail, publishing, Pipedrive, the enrichers).
var (
	yes, no = true, false

	reads        = &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: &no, OpenWorldHint: &no, IdempotentHint: true}
	readsOutside = &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: &no, OpenWorldHint: &yes, IdempotentHint: true}
	writes       = &mcp.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &no}
	writesOut    = &mcp.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &yes}
	destroys     = &mcp.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no}
	// sends is what cannot be taken back: a mail, a post, a deal elsewhere.
	sends = &mcp.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &yes}
)

// hints are the annotations of the tools written by hand; the tools made of
// REST operations carry their own.
var hints = map[string]*mcp.ToolAnnotations{
	"sales_today":                  reads,
	"sales_research_batch":         reads,
	"sales_find":                   reads,
	"sales_dossier":                reads,
	"sales_progress":               reads,
	"sales_pipeline":               reads,
	"sales_actions":                reads,
	"sales_content":                reads,
	"sales_feedback_list":          reads,
	"sales_connectors":             reads,
	"sales_sequences":              reads,
	"sales_sequence_plan":          reads,
	"sales_drafts":                 reads,
	"sales_list_events":            reads,
	"sales_add_signals":            writes,
	"sales_mark_researched":        writes,
	"sales_import":                 writes,
	"sales_log_touch":              writes,
	"sales_update_person":          writes,
	"sales_update_company":         writes,
	"sales_add_event":              writes,
	"sales_update_event":           writes,
	"sales_add_content":            writes,
	"sales_feedback_reply":         writes,
	"sales_feedback_close":         writes,
	"sales_push_to_pipedrive":      writes,
	"sales_sequence_switch":        writes,
	"sales_sequence_pause":         writes,
	"sales_sequence_resume":        writes,
	"sales_draft_propose":          writes,
	"sales_add_integrator_links":   writes,
	"sales_match_event_attendees":  writes,
	"sales_exclude_person":         writes,
	"sales_restore_person":         writes,
	"sales_set_post":               writes,
	"sales_clear_post":             writes,
	"sales_snooze_person":          writes,
	"sales_unsnooze_person":        writes,
	"sales_prepare":                writes,
	"sales_unprepare":              writes,
	"sales_enrich_company":         writesOut,
	"sales_enrich_people":          writesOut,
	"sales_find_people":            readsOutside,
	"crm_deals":                    reads,
	"crm_deal":                     reads,
	"crm_timeline":                 reads,
	"crm_forms":                    reads,
	"crm_dashboard":                reads,
	"crm_duplicates":               reads,
	"crm_propose_merge":            reads,
	"crm_campaigns":                reads,
	"crm_campaign_preview":         reads,
	"crm_campaign_lint":            readsOutside,
	"crm_deliverability":           readsOutside,
	"crm_mail_draft":               reads,
	"crm_create_deal":              writes,
	"crm_create_deal_from_company": writes,
	"crm_update_deal":              writes,
	"crm_move_deal":                writes,
	"crm_add_activity":             writes,
	"crm_complete_activity":        writes,
	"crm_add_note":                 writes,
	"crm_review":                   writes,
	"crm_campaign_draft":           writes,
	"crm_campaign_set_blocks":      writes,
	// undo with set_status spam removes the records a submission made.
	"crm_submissions": destroys,
	// send_decisions mails the speakers.
	"crm_cfp":             sends,
	"crm_mail_send":       sends,
	"content_articles":    reads,
	"content_get":         reads,
	"content_tasks":       reads,
	"content_variants":    reads,
	"content_checks":      reads,
	"content_put":         writes,
	"content_comment":     writes,
	"content_resolve":     writes,
	"content_take":        writes,
	"content_done":        writes,
	"content_variant_put": writes,
	"content_video_put":   writes,
}

// add adds a tool written by hand with its hints; one without hints is a
// programming error a test run shows at once.
func add[In any](s *mcp.Server, t *mcp.Tool, h mcp.ToolHandlerFor[In, any]) {
	if t.Annotations = hints[t.Name]; t.Annotations == nil {
		panic("mcptools: no annotations for the tool " + t.Name)
	}
	mcp.AddTool(s, t, h)
}
