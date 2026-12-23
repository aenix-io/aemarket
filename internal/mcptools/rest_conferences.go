package mcptools

import (
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The company's own conferences and the proposals that arrive as deals. The
// talks themselves, their scores and the decisions are crm_submissions,
// crm_review and crm_cfp.
var restConferenceTools = []restTool{
	{
		Name: "crm_conferences", Hints: reads,
		Doc: "The company's own conferences: dates, place, status, their calls for papers (forms) with the committee's progress, the speakers and the schedule. The talks of one are crm_submissions with conference; score them with crm_review, decide with crm_cfp. While a call's review is open its speakers are hidden here as well.",
		By:  "what",
		Args: struct {
			Conference string `json:"conference,omitempty" jsonschema:"a conference's id or slug"`
		}{},
		Ops: []op{
			{Name: "list", Route: "GET /crm/conferences", Doc: "every conference with its calls and the counts of its talks"},
			{Name: "conference", Route: "GET /crm/conferences/{conference}", Doc: "one conference"},
			{Name: "speakers", Route: "GET /crm/conferences/{conference}/speakers", Doc: "who submitted, one entry a person, with their talks, the decisions and whether they confirmed; hidden counts the talks whose speakers the review hides"},
			{Name: "schedule", Route: "GET /crm/conferences/{conference}/schedule", Doc: "the tracks and the sessions in order, and the clashes: two sessions at once in a track, or a speaker due in two"},
			{Name: "calendar", Route: "GET /crm/conferences/{conference}/schedule.ics", File: true, Doc: "the schedule as an iCalendar file"},
		},
	},
	{
		Name: "crm_conference_save", Hints: writes,
		Doc: "Create or change a conference of the company.",
		Args: struct {
			Conference string `json:"conference,omitempty" jsonschema:"the conference's id or slug"`
			service.ConferenceInput
			Schedule     *model.ConferenceSchedule `json:"schedule,omitempty" jsonschema:"set_schedule: the whole schedule, with updated_at as crm_conferences gave it"`
			SubmissionID string                    `json:"submission_id,omitempty" jsonschema:"set_confirmation: the accepted talk"`
			Confirmation string                    `json:"confirmation,omitempty" jsonschema:"set_confirmation: confirmed, declined, or empty to clear"`
		}{},
		Ops: []op{
			{Name: "create", Route: "POST /crm/conferences", Need: []string{"name"}, Body: "*", Admin: true, Doc: "a conference with the fields given"},
			{Name: "update", Route: "PATCH /crm/conferences/{conference}", Body: "*", Admin: true, Doc: "change the fields given"},
			{Name: "set_schedule", Route: "PUT /crm/conferences/{conference}/schedule", Body: "schedule", Admin: true, Doc: "replace the tracks and the slots; only accepted talks are placed"},
			{Name: "set_confirmation", Route: "POST /crm/submissions/{submission_id}/confirmation", Body: "*", Admin: true, Doc: "record whether the speakers of an accepted talk confirmed"},
		},
	},
	{
		Name: "crm_conference_delete", Hints: destroys,
		Doc: "Delete a conference with its schedule, for good. Its forms, their submissions, the scores and the decisions stay.",
		Args: struct {
			Conference string `json:"conference" jsonschema:"the conference's id or slug"`
		}{},
		Ops: []op{{Route: "DELETE /crm/conferences/{conference}", Confirm: true, Admin: true}},
	},
	{
		Name: "crm_import_proposals", Hints: writes,
		Doc: "Turn deals that hold talk proposals (a call for papers that arrives through Pipedrive) into submissions of a form, with the answers from the deal, its person and company by the form's maps_to. Run it with dry_run first and show the user what would be created, which required answers are missing and what looks like a test or a duplicate (held for review). A deal that is a submission already is skipped. Nobody is notified, no mail goes (crm_receipts_send mails the speakers afterwards), and nothing is changed in Pipedrive or on the deals.",
		Args: struct {
			Form string `json:"form" jsonschema:"the form's id or slug"`
			service.ProposalImportInput
		}{},
		Ops: []op{{Route: "POST /crm/forms/{form}/import-deals", Body: "*", Admin: true}},
	},
	{
		Name: "crm_receipts", Hints: reads,
		Doc: "Preview the form's own mail to the people who sent submissions and have had none (proposals brought in from deals, a mail that failed): the address, the subject and the text of each, and already_sent_at when the CRM's mail holds this mail to the same address on the same deal: do not send it again, record it with crm_receipts_mark. While a review is open the speakers are not named. The state of each submission's mail is receipt in crm_submissions.",
		Args: struct {
			Form string   `json:"form" jsonschema:"the form's id or slug"`
			IDs  []string `json:"ids,omitempty" jsonschema:"only these submissions"`
		}{},
		Ops: []op{{Route: "GET /crm/forms/{form}/receipts", Query: []string{"ids"}, Admin: true}},
	},
	{
		Name: "crm_receipts_send", Hints: sends,
		Doc: "Mail the form's confirmation to chosen submissions that have had none; read them with crm_receipts first. The mails go in the background, each once; spam and held submissions get none.",
		Args: struct {
			Form string   `json:"form" jsonschema:"the form's id or slug"`
			IDs  []string `json:"ids" jsonschema:"the submissions"`
		}{},
		Ops: []op{{Route: "POST /crm/forms/{form}/receipts/send", Need: []string{"ids"}, Body: "*", Admin: true, Confirm: true}},
	},
	{
		Name: "crm_receipts_mark", Hints: writes,
		Doc: "Record that chosen submissions have had the form's mail some other way (sent by hand from a mailbox), with the date and the caller's name, and send nothing; undo: true takes such a record back. crm_receipts tells which have it in the CRM's mail already (already_sent_at).",
		Args: struct {
			Form string `json:"form" jsonschema:"the form's id or slug"`
			service.ReceiptMarkInput
		}{},
		Ops: []op{{Route: "POST /crm/forms/{form}/receipts/mark", Need: []string{"ids"}, Body: "*", Admin: true}},
	},
}
