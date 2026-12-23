package mcptools

import (
	"errors"

	"github.com/aenix-io/aemarket/internal/service"
)

// The outreach: companies and people, signals, sequences, drafts,
// playbooks and the reports.
var restSalesTools = []restTool{
	{
		Name: "sales_create", Hints: writes,
		Doc: "Add one company or person by hand (sales_import adds many and matches what is on record; look with sales_find first).",
		By:  "kind",
		Args: struct {
			Company *service.CompanyInput `json:"company,omitempty"`
			Person  *service.PersonInput  `json:"person,omitempty"`
		}{},
		Ops: []op{
			{Name: "company", Route: "POST /companies", Body: "company", Doc: "a company, from company"},
			{Name: "person", Route: "POST /people", Body: "person", Doc: "a person, from person"},
		},
	},
	{
		Name: "sales_delete", Hints: destroys,
		Doc: "Delete one record of the outreach. Confirm with the user first. Companies, people and signals can be brought back for a while with crm_trash and crm_undo; the rest is gone for good. To take a person out of the work without deleting them use sales_exclude_person.",
		By:  "kind",
		Args: struct {
			ID string `json:"id"`
		}{},
		Ops: []op{
			{Name: "company", Route: "DELETE /companies/{id}", Doc: "a company"},
			{Name: "person", Route: "DELETE /people/{id}", Doc: "a person"},
			{Name: "touch", Route: "DELETE /touches/{id}", Confirm: true, Doc: "a logged touch"},
			{Name: "signal", Route: "DELETE /signals/{id}", Doc: "a signal"},
			{Name: "event", Route: "DELETE /events/{id}", Confirm: true, Doc: "an event"},
			{Name: "content", Route: "DELETE /content/{id}", Confirm: true, Doc: "a content piece made for people (sales_content)"},
			{Name: "playbook", Route: "DELETE /playbooks/{id}", Confirm: true, Doc: "a sequence playbook"},
			{Name: "template", Route: "DELETE /templates/{id}", Confirm: true, Doc: "a sequence email template"},
		},
	},
	{
		Name: "sales_company_pass", Hints: writes,
		Doc: "Close today's pass of one company: its research, its people check, or both, with a note.",
		Args: struct {
			CompanyID string `json:"company_id"`
			Research  bool   `json:"research,omitempty"`
			People    bool   `json:"people,omitempty"`
			Note      string `json:"note,omitempty"`
		}{},
		Ops: []op{{Route: "POST /companies/{company_id}/pass", Body: "*"}},
	},
	{
		Name: "sales_pipedrive_push", Hints: sends,
		Doc: "Create the organization, the people and a deal in Pipedrive for a company that answered commercially. Deals live in our own CRM: use crm_create_deal_from_company unless the user asks for Pipedrive by name.",
		Args: struct {
			CompanyID string   `json:"company_id"`
			PersonIDs []string `json:"person_ids,omitempty" jsonschema:"the people on the deal; those who replied when empty"`
		}{},
		Ops: []op{{Route: "POST /companies/{company_id}/push", Body: "*", Confirm: true}},
	},
	{
		Name: "sales_update_signal", Hints: writes,
		Doc: "Edit a signal or connect it.",
		Args: struct {
			SignalID string `json:"signal_id"`
			service.SignalInput
		}{},
		Ops: []op{
			{Name: "replace", Route: "PATCH /signals/{signal_id}", Need: []string{"category", "title"}, Body: "*", Doc: "write the signal's fields anew: give every field that should stay, only an empty company_id and at keep theirs"},
			{Name: "link_person", Route: "POST /signals/{signal_id}/person", Need: []string{"person_id"}, Body: "*", Doc: "say which tracked person it is about"},
			{Name: "to_person_row", Route: "POST /signals/{signal_id}/to-person", Body: "*", Doc: "move a person's own LinkedIn post to their row as the post to comment on"},
			{Name: "add_buyer", Route: "POST /signals/{signal_id}/buyer", Doc: "add a tender's buyer as a company"},
		},
	},
	{
		Name: "sales_import_csv", Hints: writes,
		Doc: "Import companies or people from a CSV file (Apollo's export or the same columns). Matches what is on record like sales_import; use dry_run first and show the user the plan.",
		Args: struct {
			CSV        string `json:"csv" jsonschema:"the file's text"`
			Segment    string `json:"segment"`
			Tier       int    `json:"tier,omitempty"`
			DryRun     bool   `json:"dry_run,omitempty"`
			LegalBasis string `json:"legal_basis,omitempty" jsonschema:"for people: consent, legitimate_interest, contract or none"`
			LegalNote  string `json:"legal_note,omitempty" jsonschema:"where the list comes from and why its basis holds"`
		}{},
		Ops: []op{{Route: "POST /import", Need: []string{"csv"}, Body: "*"}},
	},
	{
		Name: "sales_history", Hints: reads,
		Doc: "The warmth and interest of one company or person at the end of each week.",
		Args: struct {
			CompanyID string `json:"company_id,omitempty"`
			PersonID  string `json:"person_id,omitempty"`
			Weeks     int    `json:"weeks,omitempty" jsonschema:"26 by default"`
		}{},
		Ops: []op{{Route: "GET /history", Query: []string{"company_id", "person_id", "weeks"}}},
	},
	{
		Name: "sales_attribution", Hints: reads,
		Doc: "Which channel, sequence, campaign, article or form brought the meetings, leads and deals of a period.",
		Args: struct {
			From string `json:"from,omitempty" jsonschema:"a day; 90 days ago by default"`
			To   string `json:"to,omitempty"`
			By   string `json:"by,omitempty" jsonschema:"first or last touch"`
		}{},
		Ops: []op{{Route: "GET /attribution", Query: []string{"from", "to", "by"}}},
	},
	{
		Name: "sales_update_content", Hints: writes,
		Doc: "Edit a content piece made for people or companies (sales_content): only the fields given change.",
		Args: struct {
			ContentID string `json:"content_id"`
			service.ContentInput
		}{},
		Ops: []op{{Route: "PATCH /content/{content_id}", Body: "*"}},
	},
	{
		Name: "sales_feedback_save", Hints: writes,
		Doc: "Comments on the interface.",
		Args: struct {
			ID string `json:"id,omitempty"`
			service.FeedbackInput
			Status string `json:"status,omitempty" jsonschema:"open, done or wontfix"`
			Reply  string `json:"reply,omitempty"`
		}{},
		Ops: []op{
			{Name: "add", Route: "POST /feedback", Need: []string{"element", "route", "text"}, Body: "*", Doc: "a comment on an element (or page) of a screen (route)"},
			{Name: "set_status", Route: "PATCH /feedback/{id}", Need: []string{"status"}, Body: "*", Doc: "close a comment or open it again, with a reply"},
		},
	},
	{
		Name: "sales_playbook", Hints: reads,
		Doc: "The sequences' playbooks (sales_state, part playbooks, lists them).",
		Args: struct {
			ID   string `json:"id,omitempty"`
			YAML string `json:"yaml,omitempty"`
		}{},
		Ops: []op{
			{Name: "read", Route: "GET /playbooks/{id}", Doc: "a playbook's YAML"},
			{Name: "check", Route: "POST /playbooks/check", Need: []string{"yaml"}, Body: "*", Doc: "validate a playbook's YAML without saving it"},
		},
	},
	{
		Name: "sales_playbook_save", Hints: writes,
		Doc: "Save a playbook's YAML under its id, a new one or in place of the one on record. Check it with sales_playbook first.",
		Args: struct {
			ID   string `json:"id"`
			YAML string `json:"yaml"`
		}{},
		Ops: []op{{Route: "PUT /playbooks/{id}", Need: []string{"yaml"}, Body: "*"}},
	},
	{
		Name: "sales_template_save", Hints: writes,
		Doc: "The sequences' email templates (sales_state, part templates, lists them).",
		Args: struct {
			ID string `json:"id"`
			service.TemplateInput
		}{},
		Ops: []op{
			{Name: "save", Route: "PUT /templates/{id}", Need: []string{"subject", "body"}, Body: "*", Doc: "write a template; a changed text loses its approval"},
			{Name: "approve", Route: "POST /templates/{id}/approve", Admin: true, Confirm: true, Doc: "approve the text: automatic steps may then send it without the queue"},
		},
	},
	{
		Name: "sales_sequence_start", Hints: writes,
		Doc: "Put companies on a sequence, or close a manual step.",
		Args: struct {
			CompanyID string `json:"company_id,omitempty" jsonschema:"start and task_done: the company"`
			Playbook  string `json:"playbook,omitempty" jsonschema:"the playbook's id"`
			PersonID  string `json:"person_id,omitempty" jsonschema:"task_done: whose task, in a graph sequence"`
			Reason    string `json:"reason,omitempty"`
		}{},
		Ops: []op{
			{Name: "start", Route: "POST /sequences/{company_id}/start", Body: "*", Doc: "start one company's sequence, or start it again"},
			{Name: "task_done", Route: "POST /sequences/{company_id}/task-done", Body: "*", Doc: "the LinkedIn or call step was done by hand: log its touch and move on"},
		},
	},
	{
		Name: "sales_sequence_enrol", Hints: writes,
		Doc: "Start a playbook for many companies: company_ids, or every company the filters select. Use dry_run first and show the user who would start and who is skipped.",
		Args: struct {
			Playbook   string   `json:"playbook"`
			CompanyIDs []string `json:"company_ids,omitempty"`
			DryRun     bool     `json:"dry_run,omitempty"`
			Filter     bool     `json:"filter,omitempty" jsonschema:"true to enrol every company the filters below select (all of them without a filter)"`
			listArgs
		}{},
		Ops: []op{{Route: "POST /sequences/enrol", Query: listFilter, Body: "*", Local: []string{"filter"}, Check: enrolCheck}},
	},
	{
		Name: "sales_sequences_run", Hints: sends,
		Doc:  "Run the sequences now instead of at the next round: due steps make their drafts, and approved mail goes out.",
		Args: struct{}{},
		Ops:  []op{{Route: "POST /sequences/tick", Confirm: true}},
	},
	{
		Name: "sales_draft_save", Hints: writes,
		Doc: "Edit or skip a sequence email waiting for approval.",
		Args: struct {
			DraftID string `json:"draft_id"`
			service.DraftInput
		}{},
		Ops: []op{
			{Name: "edit", Route: "PATCH /drafts/{draft_id}", Body: "*", Doc: "its subject, body or personal paragraph"},
			{Name: "skip", Route: "POST /drafts/{draft_id}/skip", Doc: "do not send it; the sequence moves on"},
		},
	},
	{
		Name: "sales_draft_approve", Hints: sends,
		Doc: "Approve a sequence email and send it, with last edits if any, from the sequence's mailbox (at once, or on a later round when the day's cap is reached). Show the user the exact text and the address first.",
		Args: struct {
			DraftID string `json:"draft_id"`
			service.DraftInput
		}{},
		Ops: []op{{Route: "POST /drafts/{draft_id}/approve", Body: "*", Admin: true, Confirm: true}},
	},
}

// enrolCheck refuses the call REST reads as "every company": a tool call
// that forgot company_ids must not start hundreds of sequences.
func enrolCheck(in args) error {
	named, filter := len(in.texts("company_ids")) > 0, in.text("filter") == "true"
	if named == filter {
		return errors.New("give company_ids, or filter: true with the filters")
	}
	return nil
}
