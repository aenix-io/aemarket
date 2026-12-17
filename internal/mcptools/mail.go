package mcptools

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
)

// addMail adds the tools to write mail from the CRM: the context for a
// draft, and the send that needs the user's confirmation.
func addMail(s *mcp.Server, t *tools) {
	mcp.AddTool(s, &mcp.Tool{Name: "crm_mail_draft", Description: "Gather what is needed to write an email for the user: the people (person_id, a company_id's people, a deal_id's people or a thread_id's), the company, the deal, the last messages of the thread, recent touches and signals, the templates, the user's own mailboxes that can send, and how to write. Write the draft from it and show it to the user; nothing is sent."}, t.crmMailDraft)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_mail_send", Description: "Send an email from one of the caller's own mailboxes (mailbox_id from crm_mail_draft): to, cc, subject, body_text or body_html, thread_id to reply in a thread (In-Reply-To and References are set), deal_id. Only after the user read the exact text and agreed: confirmed must be true. The message is held 10 seconds (pending_id; the user may undo it in the CRM), then sent through their Gmail, added to the thread and logged as an email touch with each person it went to."}, t.crmMailSend)
}

func (t *tools) crmMailDraft(ctx context.Context, _ *mcp.CallToolRequest, in service.MailDraftInput) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	c, err := t.svc.MailDraft(v.Login, in)
	if err != nil {
		return nil, nil, err
	}
	return nil, c, nil
}

type mailSendIn struct {
	service.MailSendInput
	Confirmed bool `json:"confirmed,omitempty" jsonschema:"true only after the user approved this exact message"`
}

func (t *tools) crmMailSend(ctx context.Context, _ *mcp.CallToolRequest, in mailSendIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	if !in.Confirmed {
		return nil, nil, errors.New("show the user the exact message first; send it with confirmed: true only after they agree")
	}
	p, err := t.svc.SendMail(v.Login, in.MailSendInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, p, nil
}
