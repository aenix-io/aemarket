package mcptools

import (
	"github.com/aenix-io/aemarket/internal/service"
)

// The company's own conferences and the proposals that arrive as deals. The
// talks themselves, their scores and the decisions are crm_submissions,
// crm_review and crm_cfp.
var restConferenceTools = []restTool{
	{
		Name: "crm_import_proposals", Hints: writes,
		Doc: "Turn deals that hold talk proposals (a call for papers that arrives through Pipedrive) into submissions of a form, with the answers from the deal, its person and company by the form's maps_to. Run it with dry_run first and show the user what would be created, which required answers are missing and what looks like a test or a duplicate (held for review). A deal that is a submission already is skipped. Nobody is notified, no mail goes, and nothing is changed in Pipedrive or on the deals.",
		Args: struct {
			Form string `json:"form" jsonschema:"the form's id or slug"`
			service.ProposalImportInput
		}{},
		Ops: []op{{Route: "POST /crm/forms/{form}/import-deals", Body: "*", Admin: true}},
	},
}
