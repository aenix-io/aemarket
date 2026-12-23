package mcptools

import (
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Mail: the mailboxes, the threads, the templates, and the campaigns with
// their senders and the suppression list.
var restMailTools = []restTool{
	{
		Name: "crm_mailboxes", Hints: reads,
		Doc:  "The connected mailboxes with their ids, owners, what each may do (read, send), daily cap, pause, health and where the sync stands; the caller's own first.",
		Args: struct{}{},
		Ops:  []op{{Route: "GET /crm/mail/mailboxes"}},
	},
	{
		Name: "crm_mailbox_connect", Hints: writesOut,
		Doc: "Connect a mailbox: returns the address of Google's sign-in page, and the user opens it in a browser where they are signed in to aemarket as the same user and grants access; the mailbox is then listed in crm_mailboxes. Nothing is connected until they do.",
		Args: struct {
			Email     string `json:"email,omitempty" jsonschema:"the mailbox's address"`
			MailboxID string `json:"mailbox_id,omitempty"`
		}{},
		Ops: []op{
			{Name: "connect", Route: "POST /mailboxes/connect", Need: []string{"email"}, Body: "*", Doc: "a new mailbox by its address"},
			{Name: "reconsent", Route: "POST /crm/mail/mailboxes/{mailbox_id}/reconsent", Doc: "ask again for the access a connected mailbox lacks or lost"},
		},
	},
	{
		Name: "crm_mailbox_update", Hints: writes,
		Doc: "Change a mailbox the caller manages: pause or resume it, its daily cap, the sender name, whether its threads are shared with the team. The mailbox system mail goes from is set with crm_settings_save.",
		Args: struct {
			MailboxID string `json:"mailbox_id"`
			service.MailboxInput
		}{},
		Ops: []op{{Route: "PATCH /mailboxes/{mailbox_id}", Body: "*"}},
	},
	{
		Name: "crm_mailbox_remove", Hints: sends,
		Doc: "Disconnect a mailbox the caller manages and forget its access to Google. Sequences and system mail no longer go from it.",
		Args: struct {
			MailboxID string `json:"mailbox_id"`
		}{},
		Ops: []op{{Route: "DELETE /mailboxes/{mailbox_id}", Confirm: true}},
	},
	{
		Name: "crm_mail_sync", Hints: writesOut,
		Doc:  "Read the mail providers now instead of at the next round.",
		By:   "what",
		Args: struct{}{},
		Ops: []op{
			{Name: "mail", Route: "POST /crm/mail/sync", Doc: "new messages of the caller's mailboxes; a first read goes on in the background, its progress in sync.backfill"},
			{Name: "health", Route: "POST /mailboxes/refresh", Admin: true, Doc: "the warm-up scores and the health of every mailbox"},
		},
	},
	{
		Name: "crm_mail_threads", Hints: reads,
		Doc: "The email threads the caller may read, newest first, or one thread with its messages and files.",
		By:  "what",
		Args: struct {
			service.MailThreadFilter
			ThreadID string `json:"thread_id,omitempty"`
		}{},
		Ops: []op{
			{Name: "list", Route: "GET /crm/mail/threads", Query: []string{"q", "deal_id", "company_id", "person_id", "mailbox_id", "mine", "link", "offset", "limit"}, Doc: "the threads that match the filters (link: linked or unlinked to a deal)"},
			{Name: "thread", Route: "GET /crm/mail/threads/{thread_id}", Doc: "one thread"},
		},
	},
	{
		Name: "crm_mail_link", Hints: writes,
		Doc: "Link an email thread to a deal or people, or share it with the team.",
		Args: struct {
			ThreadID string `json:"thread_id"`
			service.ThreadLinkInput
		}{},
		Ops: []op{{Route: "PATCH /crm/mail/threads/{thread_id}", Body: "*"}},
	},
	{
		Name: "crm_mail_pending", Hints: reads,
		Doc: "What became of a message sent with crm_mail_send: still held, sent, failed or cancelled.",
		Args: struct {
			PendingID string `json:"pending_id"`
		}{},
		Ops: []op{{Route: "GET /crm/mail/{pending_id}"}},
	},
	{
		Name: "crm_mail_cancel", Hints: writes,
		Doc: "Stop a message of crm_mail_send while it is held (10 seconds).",
		Args: struct {
			PendingID string `json:"pending_id"`
		}{},
		Ops: []op{{Route: "POST /crm/mail/{pending_id}/cancel"}},
	},
	{
		Name: "crm_mail_templates", Hints: reads,
		Doc:  "The templates of one-to-one email with their merge fields.",
		Args: struct{}{},
		Ops:  []op{{Route: "GET /crm/mail-templates"}},
	},
	{
		Name: "crm_mail_template_save", Hints: writes,
		Doc: "Write a template of one-to-one email.",
		Args: struct {
			TemplateID string `json:"template_id,omitempty"`
			Name       string `json:"name"`
			Subject    string `json:"subject,omitempty"`
			Body       string `json:"body"`
		}{},
		Ops: []op{
			{Name: "create", Route: "POST /crm/mail-templates", Need: []string{"name", "body"}, Body: "*", Doc: "a new template"},
			{Name: "update", Route: "PUT /crm/mail-templates/{template_id}", Need: []string{"name", "body"}, Body: "*", Doc: "replace a template whole: name, subject and body"},
		},
	},
	{
		Name: "crm_campaign_info", Hints: reads,
		Doc: "What surrounds a campaign.",
		By:  "what",
		Args: struct {
			CampaignID string          `json:"campaign_id,omitempty"`
			Audience   *model.Audience `json:"audience,omitempty"`
			Status     string          `json:"status,omitempty" jsonschema:"recipients: only with this status"`
			Offset     int             `json:"offset,omitempty"`
			Limit      int             `json:"limit,omitempty"`
		}{},
		Ops: []op{
			{Name: "recipients", Route: "GET /crm/campaigns/{campaign_id}/recipients", Query: []string{"status", "offset", "limit"}, Doc: "every recipient with their status, by page"},
			{Name: "audience", Route: "GET /crm/campaigns/{campaign_id}/audience", Doc: "who the campaign would go to now, and who is left out and why"},
			{Name: "audience_preview", Route: "POST /crm/campaigns/audience", Body: "audience", Doc: "the same for an audience that is not saved"},
			{Name: "design", Route: "GET /crm/campaigns/design", Doc: "the design system the blocks are written in"},
		},
	},
	{
		Name: "crm_campaign_save", Hints: writes,
		Doc: "Create a campaign or change its fields: name, sender_id, subject, preheader, language, audience, blocks, click_tracking. Only the fields given change. An audience with legitimate_interest is an admin's decision.",
		Args: struct {
			CampaignID string `json:"campaign_id,omitempty"`
			service.CampaignInput
		}{},
		Ops: []op{
			{Name: "create", Route: "POST /crm/campaigns", Body: "*", Doc: "a new draft"},
			{Name: "update", Route: "PATCH /crm/campaigns/{campaign_id}", Body: "*", Doc: "change one that has not started sending"},
		},
	},
	{
		Name: "crm_campaign_send", Hints: sends,
		Doc: "Send a campaign, for real: these mails reach people outside. Show the user the preview, the lint and the audience first.",
		Args: struct {
			CampaignID string   `json:"campaign_id"`
			To         []string `json:"to,omitempty" jsonschema:"test: the addresses the test goes to"`
			At         string   `json:"at,omitempty" jsonschema:"schedule: when, RFC 3339; now when empty"`
		}{},
		Ops: []op{
			{Name: "test", Route: "POST /crm/campaigns/{campaign_id}/test", Need: []string{"to"}, Body: "*", Confirm: true, Doc: "one test mail to each address in to"},
			{Name: "seed_test", Route: "POST /crm/campaigns/{campaign_id}/seed-test", Confirm: true, Doc: "a copy to the seed inboxes of the settings"},
			{Name: "schedule", Route: "POST /crm/campaigns/{campaign_id}/schedule", Body: "*", Confirm: true, Doc: "to the whole audience, at the time given or now"},
		},
	},
	{
		Name: "crm_campaign_cancel", Hints: writes,
		Doc: "Stop a campaign that is scheduled or sending; what has gone out stays sent.",
		Args: struct {
			CampaignID string `json:"campaign_id"`
		}{},
		Ops: []op{{Route: "POST /crm/campaigns/{campaign_id}/cancel"}},
	},
	{
		Name: "crm_sending", Hints: reads,
		Doc:  "The sending setup of the campaigns.",
		By:   "what",
		Args: struct{}{},
		Ops: []op{
			{Name: "senders", Route: "GET /crm/senders", Doc: "the sender identities"},
			{Name: "suppressions", Route: "GET /crm/suppressions", Doc: "the addresses that get no mail, and why"},
		},
	},
	{
		Name: "crm_sender_save", Hints: writes,
		Doc: "A campaign sender: from_name, from_email, reply_to, postal_address.",
		Args: struct {
			SenderID      string `json:"sender_id,omitempty"`
			FromName      string `json:"from_name"`
			FromEmail     string `json:"from_email"`
			ReplyTo       string `json:"reply_to,omitempty"`
			PostalAddress string `json:"postal_address"`
		}{},
		Ops: []op{
			{Name: "create", Route: "POST /crm/senders", Need: []string{"from_name", "from_email"}, Body: "*", Admin: true, Doc: "a new sender"},
			{Name: "update", Route: "PUT /crm/senders/{sender_id}", Need: []string{"from_name", "from_email"}, Body: "*", Admin: true, Doc: "replace a sender whole"},
		},
	},
	{
		Name: "crm_suppress", Hints: writes,
		Doc: "Put an address on the suppression list: it gets no campaign and no sequence mail.",
		Args: struct {
			Email  string `json:"email"`
			Reason string `json:"reason,omitempty"`
		}{},
		Ops: []op{{Route: "POST /crm/suppressions", Need: []string{"email"}, Body: "*", Admin: true}},
	},
	{
		Name: "crm_unsuppress", Hints: destroys,
		Doc: "Lift a suppression, so the address may be mailed again; only with the person's own consent. The entry stays as history.",
		Args: struct {
			Email  string `json:"email"`
			Reason string `json:"reason"`
		}{},
		Ops: []op{{Route: "DELETE /crm/suppressions/{email}", Need: []string{"reason"}, Build: reasonAndConfirm, Admin: true, Confirm: true}},
	},
	{
		Name: "crm_sending_resume", Hints: sends,
		Doc: "Lift the hold bounces or complaints put on sending, with the reason; scheduled campaigns go out again.",
		Args: struct {
			Reason string `json:"reason"`
		}{},
		Ops: []op{{Route: "POST /crm/deliverability/resume", Need: []string{"reason"}, Body: "*", Admin: true, Confirm: true}},
	},
}
