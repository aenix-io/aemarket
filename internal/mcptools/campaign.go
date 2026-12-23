package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// addCampaigns adds the newsletter tools: the agent composes a campaign in
// our design system's blocks, and the server renders, checks and sends it
// (docs/design/crm.md, "Campaigns").
func addCampaigns(s *mcp.Server, t *tools) {
	add(s, &mcp.Tool{Name: "crm_campaigns", Description: "List the newsletter campaigns, newest first, with status (draft, test, scheduled, sending, sent, cancelled), sender, subject, audience and the counts (sent, delivered, bounced, complained, unsubscribed, clicked). With campaign_id: that campaign, its blocks and the first 50 recipients with their status."}, t.crmCampaigns)
	add(s, &mcp.Tool{Name: "crm_campaign_draft", Description: "Start composing a campaign: returns our design system (the theme, the block types with their fields, the writing rules and an example), the audience preview (who gets it and who is left out and why) and the campaign to fill in. Without campaign_id a draft is created from the brief and the audience (segments, tags, person_ids, form_ids, include_no_consent never for marketing). Then write the blocks and send them with crm_campaign_set_blocks; never write HTML."}, t.crmCampaignDraft)
	add(s, &mcp.Tool{Name: "crm_campaign_set_blocks", Description: "Store a campaign's content: blocks in the design system of crm_campaign_draft, and optionally the subject and preheader. The blocks are validated and rendered by the server (logo, footer with the postal address and the unsubscribe link, dark mode, plain text); the answer is the rendered preview. A campaign that started sending no longer changes."}, t.crmCampaignSetBlocks)
	add(s, &mcp.Tool{Name: "crm_campaign_preview", Description: "A campaign as the inbox shows it: from, subject, preheader, the HTML (the phone shows the same document narrower) and the plain-text part."}, t.crmCampaignPreview)
	add(s, &mcp.Tool{Name: "crm_campaign_lint", Description: "The checklist before sending a campaign: spam words, capitals and exclamation marks in the subject, the text-to-image ratio, alt texts, links, the sender on the sending subdomain, an audience that selects someone, the relay and the sending domain's DNS. blocking is true while any error remains; scheduling is refused until then. Fix the content with crm_campaign_set_blocks."}, t.crmCampaignLint)
	add(s, &mcp.Tool{Name: "crm_deliverability", Description: "The sending setup: the DNS checks of the sending domain (SPF, DKIM, DMARC, return path, MX) with the records to publish when one fails, whether sending is blocked, today's allowance of the warm-up ramp and what was sent today, the last 30 days' sends with bounces and complaints, the size of the suppression list, and whether the relay and the bounce webhook are configured. refresh runs the DNS checks again instead of the 10-minute cache."}, t.crmDeliverability)
}

type campaignID struct {
	CampaignID string `json:"campaign_id"`
}

type crmCampaignsIn struct {
	CampaignID string `json:"campaign_id,omitempty"`
}

func (t *tools) crmCampaigns(ctx context.Context, _ *mcp.CallToolRequest, in crmCampaignsIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	if in.CampaignID == "" {
		return nil, struct {
			Campaigns []service.CampaignBrief `json:"campaigns"`
		}{t.svc.CampaignList()}, nil
	}
	c, err := t.svc.Campaign(in.CampaignID)
	if err != nil {
		return nil, nil, err
	}
	page, err := t.svc.CampaignRecipients(in.CampaignID, "", 0, 50)
	if err != nil {
		return nil, nil, err
	}
	return nil, struct {
		Campaign   service.CampaignBrief `json:"campaign"`
		Recipients service.RecipientPage `json:"recipients"`
	}{c, page}, nil
}

type campaignDraftIn struct {
	CampaignID string          `json:"campaign_id,omitempty" jsonschema:"an existing campaign; empty creates a draft"`
	Brief      string          `json:"brief" jsonschema:"what the campaign is about and what the reader should do, in the user's words"`
	Audience   *model.Audience `json:"audience,omitempty" jsonschema:"who it goes to: segments, tags, person_ids, form_ids"`
}

func (t *tools) crmCampaignDraft(ctx context.Context, _ *mcp.CallToolRequest, in campaignDraftIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, in.CampaignID == "")
	if err != nil {
		return nil, nil, err
	}
	if err := t.mayAudience(v, in.CampaignID, in.Audience); err != nil {
		return nil, nil, err
	}
	id := in.CampaignID
	if id == "" {
		name := strings.TrimSpace(in.Brief)
		if name == "" {
			return nil, nil, errors.New("a brief is needed to start a campaign")
		}
		if r := []rune(name); len(r) > 60 {
			name = strings.TrimSpace(string(r[:60])) + "…"
		}
		c, err := t.svc.CreateCampaign(v.Login, service.CampaignInput{Name: &name, Audience: in.Audience})
		if err != nil {
			return nil, nil, err
		}
		id = c.ID
	} else if in.Audience != nil {
		if _, err := t.visitor(ctx, true); err != nil {
			return nil, nil, err
		}
		if _, err := t.svc.UpdateCampaign(v.Login, id, service.CampaignInput{Audience: in.Audience}); err != nil {
			return nil, nil, err
		}
	}
	c, err := t.svc.Campaign(id)
	if err != nil {
		return nil, nil, err
	}
	aud, err := t.svc.PreviewAudience(id, nil)
	if err != nil {
		return nil, nil, err
	}
	aud.Recipients = nil
	if len(aud.Skipped) > 20 {
		aud.Skipped = aud.Skipped[:20]
	}
	return nil, struct {
		Campaign service.CampaignBrief   `json:"campaign"`
		Brief    string                  `json:"brief,omitempty"`
		Design   service.DesignSystem    `json:"design"`
		Audience service.AudiencePreview `json:"audience"`
		Senders  []model.SenderIdentity  `json:"senders"`
		Next     string                  `json:"next"`
	}{c, in.Brief, t.svc.CampaignDesign(), aud, t.svc.Senders(),
		"Write the subject, the preheader and the blocks, then call crm_campaign_set_blocks with campaign_id " + id + "; show the user the preview and run crm_campaign_lint before they schedule it."}, nil
}

// mayAudience refuses an editor who switches a campaign to people with a
// legitimate interest, or back: that is an admin's decision over REST too.
func (t *tools) mayAudience(v service.Visitor, id string, a *model.Audience) error {
	if a == nil || v.CanAdmin {
		return nil
	}
	was := false
	if id != "" {
		c, err := t.svc.Campaign(id)
		if err != nil {
			return err
		}
		was = c.Audience.LegitimateInterest
	}
	if a.LegitimateInterest != was {
		return errors.New("only an admin sends a campaign to people with a legitimate interest")
	}
	return nil
}

// campaignBlocksIn takes the blocks as plain objects: a block's columns
// hold blocks, a cycle the tool's input schema cannot express; they are
// decoded strictly into model.Block.
type campaignBlocksIn struct {
	CampaignID string           `json:"campaign_id"`
	Blocks     []map[string]any `json:"blocks" jsonschema:"the blocks in the design system of crm_campaign_draft: each has a type (heading, text, image, button, columns, quote, divider, spacer) and that type's fields"`
	Subject    *string          `json:"subject,omitempty"`
	Preheader  *string          `json:"preheader,omitempty"`
}

func decodeBlocks(raw []map[string]any) ([]model.Block, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var out []model.Block
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("the blocks do not follow the design system: %w", err)
	}
	return out, nil
}

func (t *tools) crmCampaignSetBlocks(ctx context.Context, _ *mcp.CallToolRequest, in campaignBlocksIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	blocks, err := decodeBlocks(in.Blocks)
	if err != nil {
		return nil, nil, err
	}
	p, err := t.svc.SetCampaignBlocks(v.Login, in.CampaignID, blocks, in.Subject, in.Preheader)
	if err != nil {
		return nil, nil, err
	}
	return nil, p, nil
}

func (t *tools) crmCampaignPreview(ctx context.Context, _ *mcp.CallToolRequest, in campaignID) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	p, err := t.svc.PreviewCampaign(in.CampaignID)
	if err != nil {
		return nil, nil, err
	}
	return nil, p, nil
}

func (t *tools) crmCampaignLint(ctx context.Context, _ *mcp.CallToolRequest, in campaignID) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	c, err := t.svc.LintCampaign(ctx, in.CampaignID)
	if err != nil {
		return nil, nil, err
	}
	return nil, c, nil
}

type deliverabilityIn struct {
	Refresh bool `json:"refresh,omitempty"`
}

func (t *tools) crmDeliverability(ctx context.Context, _ *mcp.CallToolRequest, in deliverabilityIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	return nil, t.svc.Deliverability(ctx, in.Refresh), nil
}
