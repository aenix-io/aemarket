package mcptools_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestMCPCampaignsAndMail(t *testing.T) {
	f := salestest.New(t)
	f.Svc.Campaigns = service.CampaignDeps{UnsubscribeSecret: []byte(strings.Repeat("s", 40)), PublicURL: "https://aemarket.test"}
	if _, err := f.Svc.PutSender("tim", model.SenderIdentity{FromName: "Ænix", FromEmail: "news@news.aenix.io", PostalAddress: "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}); err != nil {
		t.Fatal(err)
	}
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	anna := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), Email: salestest.Str("anna@acme.com"), CompanyID: &co.ID}))
	cs := connectMCP(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	ro := connectMCP(t, f, service.Visitor{Login: "ro", CanRead: true})

	if _, isErr := callTool(t, ro, "crm_campaign_draft", map[string]any{"brief": "x"}); !isErr {
		t.Fatal("a reader starts no campaign")
	}
	d, isErr := callTool(t, cs, "crm_campaign_draft", map[string]any{"brief": "Announce Cozystack 1.9 to the Dream 100", "audience": map[string]any{"segments": []string{"dream100"}}})
	if isErr {
		t.Fatalf("draft: %v", d)
	}
	c := d["campaign"].(map[string]any)
	id := c["id"].(string)
	design := d["design"].(map[string]any)
	if c["sender_id"] != "news" || len(design["blocks"].([]any)) != 8 || d["audience"] == nil {
		t.Fatalf("draft: %v", d)
	}
	if out, isErr := callTool(t, cs, "crm_campaign_set_blocks", map[string]any{"campaign_id": id, "blocks": []any{map[string]any{"type": "image", "url": "https://x.io/a.png"}}}); !isErr {
		t.Fatalf("an image without alt text: %v", out)
	}
	pv, isErr := callTool(t, cs, "crm_campaign_set_blocks", map[string]any{"campaign_id": id, "subject": "Cozystack 1.9", "blocks": design["example"]})
	if isErr || !strings.Contains(pv["html"].(string), "GPU sharing") {
		t.Fatalf("set blocks: %v", pv)
	}
	if pv, isErr := callTool(t, ro, "crm_campaign_preview", map[string]any{"campaign_id": id}); isErr || pv["subject"] != "Cozystack 1.9" {
		t.Fatalf("preview: %v", pv)
	}
	lint, isErr := callTool(t, ro, "crm_campaign_lint", map[string]any{"campaign_id": id})
	if isErr || lint["blocking"] != true {
		t.Fatalf("no consent and no relay block: %v", lint)
	}
	if list, _ := callTool(t, ro, "crm_campaigns", nil); len(list["campaigns"].([]any)) != 1 {
		t.Fatalf("campaigns: %v", list)
	}
	if one, isErr := callTool(t, ro, "crm_campaigns", map[string]any{"campaign_id": id}); isErr || one["campaign"] == nil {
		t.Fatalf("campaign: %v", one)
	}
	if rep, isErr := callTool(t, ro, "crm_deliverability", nil); isErr || rep["relay"] != false {
		t.Fatalf("deliverability: %v", rep)
	}

	if dr, isErr := callTool(t, ro, "crm_mail_draft", map[string]any{"person_id": anna.ID, "purpose": "invite to the webinar"}); isErr || len(dr["people"].([]any)) != 1 {
		t.Fatalf("mail draft: %v", dr)
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "crm_mail_send",
		Arguments: map[string]any{"mailbox_id": "mb1", "to": []string{"anna@acme.com"}, "subject": "Hi", "body_text": "Hi"}})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "confirmed: true") {
		t.Fatalf("a send needs confirmation: %v %s", err, res.Content[0].(*mcp.TextContent).Text)
	}
}
