package mcptools

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// listArgs are the filters of the CRM's Companies and People lists.
type listArgs struct {
	Q             string              `json:"q,omitempty" jsonschema:"a substring of the name, the domain, the email"`
	Segment       []string            `json:"segment,omitempty" jsonschema:"dream100, integrator, industry, science, foundation, community, other"`
	Tier          []int               `json:"tier,omitempty" jsonschema:"1 to 3, 0 for none"`
	Owner         []string            `json:"owner,omitempty"`
	Country       []string            `json:"country,omitempty"`
	Industry      []string            `json:"industry,omitempty"`
	Tag           []string            `json:"tag,omitempty"`
	OpenDeal      *bool               `json:"open_deal,omitempty" jsonschema:"with (true) or without (false) an open deal"`
	ActiveSince   string              `json:"active_since,omitempty" jsonschema:"a day, YYYY-MM-DD"`
	InactiveSince string              `json:"inactive_since,omitempty" jsonschema:"a day, YYYY-MM-DD"`
	CompanyID     string              `json:"company_id,omitempty" jsonschema:"people: of this company"`
	NoCompany     bool                `json:"no_company,omitempty" jsonschema:"people: without a company"`
	Role          []string            `json:"role,omitempty" jsonschema:"people: champion, decision_maker, technical, influencer, user, other"`
	Stage         []string            `json:"stage,omitempty" jsonschema:"people: the outreach stage"`
	Consent       []string            `json:"consent,omitempty" jsonschema:"people: the marketing consent"`
	Alumni        *bool               `json:"alumni,omitempty" jsonschema:"people: only (true) or never (false) those who left"`
	Excluded      *bool               `json:"excluded,omitempty" jsonschema:"people: only (true) or never (false) the excluded"`
	Field         map[string][]string `json:"field,omitempty" jsonschema:"custom fields by key, each with the values to match; an empty value finds the empty field"`
}

var listFilter = []string{"q", "segment", "tier", "owner", "country", "industry", "tag", "open_deal?", "active_since", "inactive_since",
	"company_id", "no_company", "role", "stage", "consent", "alumni?", "excluded?", "field.*"}

var listPage = append(append([]string{}, listFilter...), "sort", "offset", "limit")

type listIn struct {
	listArgs
	Sort   string `json:"sort,omitempty" jsonschema:"a column key, -key for descending"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// The CRM: forms, pipelines and fields, records, files, merging.
var restCRMTools = []restTool{
	{
		Name: "crm_form_save", Hints: writes,
		Doc: "Create or change a web form: slug, title, language, fields (key, label, type, required, options, maps_to), target (kind lead, deal or none, with pipeline_id and stage_id for a deal), notify (logins, who get a bell entry and a mail, and email addresses, which get the mail alone), allowed_origins for embedding, active, review and reviewers for a call for papers, source_pipeline_id (a pipeline whose new deals become submissions by themselves), marketing and double_opt_in for consent, deadline, confirmation_mail (subject and body mailed to the sender, with {name}, {form}, {edit_link} and the field keys), reply_to, download. Returns the form with its id and embed address /f/{slug}. An active form takes submissions from the public at once. Look at it with crm_form_preview before saving.",
		Args: struct {
			Ref string `json:"form,omitempty" jsonschema:"update: the form's id or slug"`
			model.Form
		}{},
		Ops: []op{
			{Name: "create", Route: "POST /crm/forms", Body: "*", Admin: true, Doc: "a new form with the fields given"},
			{Name: "update", Route: "PUT /crm/forms/{form}", Body: "*", Merge: "self", Admin: true, Doc: "change the fields given, the rest stays; fields, when given, replaces the whole list"},
		},
	},
	{
		Name: "crm_form_preview", Hints: reads,
		Doc:  "Render a form as given, saved or not: the HTML of its public page, or what is wrong with it. Nothing is saved.",
		Args: model.Form{},
		Ops:  []op{{Route: "POST /crm/forms/preview", Body: "*"}},
	},
	{
		Name: "crm_form_delete", Hints: destroys,
		Doc: "Delete a form that has no submissions, for good. One with submissions is refused: switch it off with crm_form_save (active false).",
		Args: struct {
			Form string `json:"form" jsonschema:"the form's id or slug"`
		}{},
		Ops: []op{{Route: "DELETE /crm/forms/{form}", Confirm: true, Admin: true}},
	},
	{
		Name: "crm_submission_undo_preview", Hints: reads,
		Doc: "What marking a submission spam with undo (crm_submissions, set_status spam, undo true) would remove: the person, company, deal and touch it created that nobody changed since.",
		Args: struct {
			SubmissionID string `json:"submission_id"`
		}{},
		Ops: []op{{Route: "GET /crm/submissions/{submission_id}/undo"}},
	},
	{
		Name: "crm_pipeline_save", Hints: writes,
		Doc: "Create or change a pipeline and its stages.",
		Args: struct {
			PipelineID string `json:"pipeline_id,omitempty"`
			service.PipelineInput
			StageID  string              `json:"stage_id,omitempty"`
			Stage    *service.StageInput `json:"stage,omitempty" jsonschema:"update_stage: the stage's fields to change"`
			NewStage *struct {
				service.StageInput
				Position *int `json:"position,omitempty" jsonschema:"0 is the first; at the end of the working stages when left out"`
			} `json:"new_stage,omitempty" jsonschema:"add_stage: the stage"`
		}{},
		Ops: []op{
			{Name: "create", Route: "POST /crm/pipelines", Body: "*", Admin: true, Doc: "a pipeline with name and stages"},
			{Name: "update", Route: "PATCH /crm/pipelines/{pipeline_id}", Body: "*", Admin: true, Doc: "name, order, archived, kind, or stages (the whole list, with ids for those that stay)"},
			{Name: "add_stage", Route: "POST /crm/pipelines/{pipeline_id}/stages", Body: "new_stage", Admin: true, Doc: "one stage, from new_stage"},
			{Name: "update_stage", Route: "PATCH /crm/pipelines/{pipeline_id}/stages/{stage_id}", Body: "stage", Admin: true, Doc: "one stage's fields, from stage"},
		},
	},
	{
		Name: "crm_pipeline_delete", Hints: destroys,
		Doc: "Delete a pipeline or a stage without deals; one with deals is refused (archive the pipeline instead).",
		By:  "kind",
		Args: struct {
			PipelineID string `json:"pipeline_id"`
			StageID    string `json:"stage_id,omitempty"`
		}{},
		Ops: []op{
			{Name: "pipeline", Route: "DELETE /crm/pipelines/{pipeline_id}", Confirm: true, Admin: true, Doc: "the pipeline"},
			{Name: "stage", Route: "DELETE /crm/pipelines/{pipeline_id}/stages/{stage_id}", Confirm: true, Admin: true, Doc: "one stage"},
		},
	},
	{
		Name: "crm_field_save", Hints: writes,
		Doc: "The custom fields of deals, companies and people, and the layout of their cards.",
		Args: struct {
			Entity string `json:"entity" jsonschema:"deal, company or person"`
			Key    string `json:"key,omitempty" jsonschema:"update: the field's key"`
			service.FieldInput
			Sections []model.LayoutSection `json:"sections,omitempty" jsonschema:"layout: the card's sections in order; replaces the layout"`
		}{},
		Ops: []op{
			{Name: "create", Route: "POST /crm/fields/{entity}", Body: "*", Doc: "a field with label and type; its key comes from the label"},
			{Name: "update", Route: "PATCH /crm/fields/{entity}/{key}", Body: "*", Doc: "change a field, or archive it"},
			{Name: "layout", Route: "PUT /crm/layouts/{entity}", Need: []string{"sections"}, Body: "*", Doc: "the sections of the card"},
		},
	},
	{
		Name: "crm_set_fields", Hints: writes,
		Doc: "Set custom field values of one record by key; null clears a field.",
		Args: struct {
			Entity      string         `json:"entity" jsonschema:"deal, company or person"`
			ID          string         `json:"id"`
			Fields      map[string]any `json:"fields"`
			BaseVersion string         `json:"base_version,omitempty" jsonschema:"the version the edit was made on; a field changed since is a conflict"`
		}{},
		Ops: []op{{Route: "PATCH /crm/values/{entity}/{id}", Need: []string{"fields"}, Body: "*"}},
	},
	{
		Name: "crm_views", Hints: reads,
		Doc: "The saved views of a list: the shared ones and the caller's own.",
		Args: struct {
			Entity string `json:"entity" jsonschema:"the list, such as deals, companies, people"`
		}{},
		Ops: []op{{Route: "GET /crm/views/{entity}"}},
	},
	{
		Name: "crm_views_save", Hints: destroys,
		Doc: "Replace the saved views of a list, the shared ones and the caller's own, with the list given: read crm_views first and send every view that stays. A view left out is removed.",
		Args: struct {
			Entity string            `json:"entity"`
			Views  []model.SavedView `json:"views"`
		}{},
		Ops: []op{{Route: "PUT /crm/views/{entity}", Body: "*"}},
	},
	{
		Name: "crm_companies", Hints: reads,
		Doc: "The CRM's companies, filtered, sorted and paged, with their deals and activity; or one company's whole record.",
		By:  "what",
		Args: struct {
			listIn
			ID string `json:"id,omitempty" jsonschema:"record: the company"`
		}{},
		Ops: []op{
			{Name: "list", Route: "GET /crm/companies", Query: listPage, Doc: "the companies that match the filters"},
			{Name: "record", Route: "GET /crm/companies/{id}", Doc: "one company"},
		},
	},
	{
		Name: "crm_people", Hints: reads,
		Doc: "The CRM's people, filtered, sorted and paged; or one person's whole record.",
		By:  "what",
		Args: struct {
			listIn
			ID string `json:"id,omitempty" jsonschema:"record: the person"`
		}{},
		Ops: []op{
			{Name: "list", Route: "GET /crm/people", Query: listPage, Doc: "the people that match the filters"},
			{Name: "record", Route: "GET /crm/people/{id}", Doc: "one person"},
		},
	},
	{
		Name: "crm_bulk_edit", Hints: writes,
		Doc:  "Set the owner, category, tier or tags of many companies or people in one commit (crm_undo reverts it).",
		By:   "kind",
		Args: service.BulkInput{},
		Ops: []op{
			{Name: "companies", Route: "POST /crm/companies/bulk", Need: []string{"ids"}, Body: "*", Doc: "companies by ids"},
			{Name: "people", Route: "POST /crm/people/bulk", Need: []string{"ids"}, Body: "*", Doc: "people by ids"},
		},
	},
	{
		Name: "crm_search", Hints: reads,
		Doc: "Search deals, companies, people, forms, campaigns, playbooks and articles by a few words.",
		Args: struct {
			Q     string   `json:"q"`
			Kind  []string `json:"kind,omitempty" jsonschema:"deal, company, person, form, campaign, playbook, article; all when empty"`
			Limit int      `json:"limit,omitempty" jsonschema:"20 by default, 100 at most"`
		}{},
		Ops: []op{{Route: "GET /crm/search", Need: []string{"q"}, Query: []string{"q", "kind", "limit"}}},
	},
	{
		Name: "crm_tasks", Hints: reads,
		Doc: "The CRM's tasks, calls and meetings, as the Tasks screen lists them.",
		Args: struct {
			Owner  string   `json:"owner,omitempty" jsonschema:"a login, or me; everyone when empty"`
			Status string   `json:"status,omitempty" jsonschema:"open (default) or done"`
			Kind   []string `json:"kind,omitempty" jsonschema:"task, call, meeting, email, deadline, lunch"`
			Q      string   `json:"q,omitempty"`
			Limit  int      `json:"limit,omitempty"`
		}{},
		Ops: []op{{Route: "GET /crm/tasks", Query: []string{"owner", "status", "kind", "q", "limit"}}},
	},
	{
		Name: "crm_deal_record", Hints: reads,
		Doc: "One deal's record as its page shows it: the deal, its company, people, open tasks and version (for base_version of an edit).",
		Args: struct {
			DealID string `json:"deal_id"`
		}{},
		Ops: []op{{Route: "GET /crm/deals/{deal_id}/record"}},
	},
	{
		Name: "crm_create_deal_from_person", Hints: writes,
		Doc: "'Create deal' for a person of the outreach without a tracked company, under the same rule as crm_create_deal_from_company. Confirm with the user before calling.",
		Args: struct {
			PersonID string `json:"person_id"`
			service.HandoverInput
		}{},
		Ops: []op{{Route: "POST /people/{person_id}/deal", Body: "*"}},
	},
	{
		Name: "crm_update_activity", Hints: writes,
		Doc: "Edit a task, call, meeting or other activity: only the fields given change (complete it with crm_complete_activity).",
		Args: struct {
			ActivityID string `json:"activity_id"`
			service.ActivityInput
		}{},
		Ops: []op{{Route: "PATCH /crm/activities/{activity_id}", Body: "*"}},
	},
	{
		Name: "crm_update_note", Hints: writes,
		Doc: "Edit a note: its body, pin or the records it is on; only the fields given change.",
		Args: struct {
			NoteID string `json:"note_id"`
			service.NoteInput
		}{},
		Ops: []op{{Route: "PATCH /crm/notes/{note_id}", Body: "*"}},
	},
	{
		Name: "crm_delete", Hints: destroys,
		Doc: "Delete one record of the CRM. Confirm with the user first. Deals, activities, notes and files can be brought back for a while with crm_trash and crm_undo; the rest is gone for good.",
		By:  "kind",
		Args: struct {
			ID     string `json:"id"`
			Entity string `json:"entity,omitempty" jsonschema:"kinds field and view: the entity or the list it belongs to"`
		}{},
		Ops: []op{
			{Name: "deal", Route: "DELETE /crm/deals/{id}", Doc: "a deal; its activities, notes, mail and files stay on the company and people"},
			{Name: "activity", Route: "DELETE /crm/activities/{id}", Doc: "a task, call or meeting"},
			{Name: "note", Route: "DELETE /crm/notes/{id}", Doc: "a note"},
			{Name: "file", Route: "DELETE /files/{id}", Doc: "a file"},
			{Name: "submission", Route: "DELETE /crm/submissions/{id}", Confirm: true, Doc: "a spam submission, for good; any other is refused"},
			{Name: "campaign", Route: "DELETE /crm/campaigns/{id}", Confirm: true, Doc: "an email campaign"},
			{Name: "mail_template", Route: "DELETE /crm/mail-templates/{id}", Confirm: true, Doc: "an email template"},
			{Name: "sender", Route: "DELETE /crm/senders/{id}", Confirm: true, Admin: true, Doc: "a campaign sender"},
			{Name: "field", Route: "DELETE /crm/fields/{entity}/{id}", Confirm: true, Doc: "a custom field (id is its key) no record has a value of"},
			{Name: "view", Route: "DELETE /crm/views/{entity}/{id}", Confirm: true, Doc: "a saved view"},
		},
	},
	{
		Name: "crm_file", Hints: reads,
		Doc: "Read a file of the CRM (the timeline and the records list their ids): a picture or a text as it is, any other file as a blob; at most 10 MB.",
		Args: struct {
			FileID string `json:"file_id"`
		}{},
		Ops: []op{{Route: "GET /files/{file_id}", File: true}},
	},
	{
		Name: "crm_file_upload", Hints: writes,
		Doc: "Attach a file to a deal, a company or people. For a file over about 10 MB use POST /api/files with the same token.",
		Args: struct {
			Name          string   `json:"name" jsonschema:"the file's name with its extension"`
			ContentBase64 string   `json:"content_base64,omitempty"`
			Text          string   `json:"text,omitempty" jsonschema:"instead of content_base64, for a text file"`
			DealID        string   `json:"deal_id,omitempty"`
			CompanyID     string   `json:"company_id,omitempty"`
			PersonIDs     []string `json:"person_ids,omitempty"`
		}{},
		Ops: []op{{Route: "POST /files", Need: []string{"name"}, Build: multipartFile("deal_id", "company_id", "person_ids")}},
	},
	{
		Name: "crm_dismiss_duplicates", Hints: writes,
		Doc:  "Mark pairs of crm_duplicates as different records, so they are not suggested again.",
		Args: service.DismissInput{},
		Ops:  []op{{Route: "POST /crm/duplicates/dismiss", Need: []string{"pairs"}, Body: "*"}},
	},
	{
		Name: "crm_merge", Hints: destroys,
		Doc:  "Merge two companies or two people: other_id is folded into keep_id and removed, and its deals, people, tasks, notes, mail and touches move. Run crm_propose_merge first and show the user the choices; crm_undo reverts a merge for a while.",
		Args: service.MergeInput{},
		Ops:  []op{{Route: "POST /crm/merge", Need: []string{"kind", "keep_id", "other_id"}, Body: "*", Confirm: true}},
	},
	{
		Name: "crm_person_export", Hints: writes,
		Doc: "Answer a data subject's request: everything on record about a person as a zip with person.json and their files. The export is written to the audit log.",
		Args: struct {
			PersonID string `json:"person_id"`
		}{},
		Ops: []op{{Route: "GET /people/{person_id}/export", File: true, Admin: true}},
	},
	{
		Name: "crm_person_erase", Hints: destroys,
		Doc: "Erase a person on a data subject's request: their record, touches, submissions, mail and files. It cannot be undone.",
		Args: struct {
			PersonID string `json:"person_id"`
			Reason   string `json:"reason" jsonschema:"the request's reference"`
		}{},
		Ops: []op{{Route: "POST /people/{person_id}/erase", Need: []string{"reason"}, Build: reasonAndConfirm, Admin: true, Confirm: true}},
	},
	{
		Name: "crm_import_pipedrive", Hints: writesOut,
		Doc:  "Bring records from Pipedrive; nothing is changed there.",
		By:   "what",
		Args: struct{}{},
		Ops: []op{
			{Name: "mail_templates", Route: "POST /crm/mail-templates/import-pipedrive", Admin: true, Doc: "its email templates"},
			{Name: "labels", Route: "POST /crm/labels/import-pipedrive", Admin: true, Doc: "the labels of its organizations and people, as tags"},
		},
	},
}

// reasonAndConfirm is the body of the routes that ask for a reason and a
// confirmation; the tool has checked confirmed.
func reasonAndConfirm(in args) ([]byte, string, http.Header, error) {
	body := bytes.Join([][]byte{[]byte(`{"confirm":true,"reason":`), in["reason"], []byte("}")}, nil)
	delete(in, "reason")
	return body, "application/json", nil, nil
}

// multipartFile builds an upload's form: the file and the named fields.
func multipartFile(fields ...string) func(args) ([]byte, string, http.Header, error) {
	return func(in args) ([]byte, string, http.Header, error) {
		data, err := takeFile(in)
		if err != nil {
			return nil, "", nil, err
		}
		name := in.text("name")
		if name == "" {
			return nil, "", nil, errors.New("give the file's name")
		}
		delete(in, "name")
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("name", name)
		for _, f := range fields {
			for _, v := range in.texts(f) {
				_ = w.WriteField(f, v)
			}
			delete(in, f)
		}
		part, err := w.CreateFormFile("file", name)
		if err != nil {
			return nil, "", nil, err
		}
		_, _ = part.Write(data)
		if err := w.Close(); err != nil {
			return nil, "", nil, err
		}
		return buf.Bytes(), w.FormDataContentType(), nil, nil
	}
}
