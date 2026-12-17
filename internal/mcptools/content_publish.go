package mcptools

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
	pub "github.com/aenix-io/aemarket/pkg/content"
)

// addPublish adds the publishing tools of the Content section. There are
// no publish or approve tools: approval is the owner's action in the
// interface, so Claude writes and fixes variants but never publishes one.
// Design: docs/design/content.md, "MCP".
func addPublish(s *mcp.Server, t *tools) {
	mcp.AddTool(s, &mcp.Tool{Name: "content_variants", Description: "List the publication variants (one post for one destination: linkedin_page, linkedin_profile, linkedin_article, mastodon, x, facebook_page, youtube, telegram, bluesky, devto, hashnode, medium, habr, reddit, hn, opennet, aenix_blog, cozystack_blog, k8s_blog), newest first, each with its parts (the thread), fields, status (draft, needs_approval, approved, scheduled, publishing, published, failed, handed_off), the checks of its destination run now (level error blocks the publication, warning does not), the account, stale (the article changed since it was written) and the result (URL or the last error). Filters: article_id, video_id, destination, account_id, status, from and to (days). With variant_id, only that one, plus the destination's native-format rules in rules."}, t.contentVariants)
	mcp.AddTool(s, &mcp.Tool{Name: "content_variant_put", Description: "Write or fix one variant. Without variant_id it creates a draft for destination (with article_id or video_id when it is made from one; parts, title, fields, first_comment). With variant_id it replaces only the fields given. Write each variant in its destination's native format (content_checks with destination gives the rules): a LinkedIn post text-first with a hook in the first two lines and the link in the first comment; an X or Bluesky thread split into parts within the limit, the link in one part only; Mastodon plain text with CamelCase hashtags; Telegram in the owner's channel format; a blog variant as the whole article in Markdown. Any change of an approved variant's text returns it to needs_approval: the owner approves it again in the interface. Returns the variant with its checks."}, t.contentVariantPut)
	mcp.AddTool(s, &mcp.Tool{Name: "content_checks", Description: "The checks of a destination for a variant: give variant_id to check one on file, or destination with parts (and title, fields, account_id) to check a text before saving it. Returns each check (level error or warning, code, message, part), the X price in USD for x, and the destination's native-format rules in plain words."}, t.contentChecks)
	mcp.AddTool(s, &mcp.Tool{Name: "content_video_put", Description: "Write a video's YouTube metadata: without video_id it files a new video (the file comes from an upload in the interface); with video_id it replaces only the fields given: title (at most 100 characters, no < or >), description (at most 5,000 with the chapters), chapters (at: 00:00 first, at least three, ascending, at least 10 seconds apart; title), tags (500 characters in all), category, lang, privacy, publish_at (only with private), for_kids, synthetic, playlist, shorts. A video already on YouTube is not changed."}, t.contentVideoPut)
}

type contentVariantsIn struct {
	service.VariantFilter
	VariantID string `json:"variant_id,omitempty"`
}

func (t *tools) contentVariants(ctx context.Context, _ *mcp.CallToolRequest, in contentVariantsIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	if in.VariantID != "" {
		v, err := t.svc.Variant(in.VariantID)
		if err != nil {
			return nil, nil, err
		}
		return nil, struct {
			Variant service.VariantView `json:"variant"`
			Rules   string              `json:"rules"`
		}{v, pub.TaskRules(v.Destination)}, nil
	}
	return nil, struct {
		Variants []service.VariantView `json:"variants"`
	}{t.svc.Variants(in.VariantFilter)}, nil
}

type contentVariantPutIn struct {
	VariantID string `json:"variant_id,omitempty" jsonschema:"the variant to change; empty creates a draft"`
	service.VariantInput
}

func (t *tools) contentVariantPut(ctx context.Context, _ *mcp.CallToolRequest, in contentVariantPutIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	if in.VariantID == "" {
		x, err := t.svc.CreateVariant(v.Login, in.VariantInput)
		return nil, x, err
	}
	x, err := t.svc.UpdateVariant(v.Login, in.VariantID, in.VariantInput)
	return nil, x, err
}

type contentChecksIn struct {
	VariantID   string            `json:"variant_id,omitempty"`
	Destination string            `json:"destination,omitempty"`
	AccountID   string            `json:"account_id,omitempty"`
	VideoID     string            `json:"video_id,omitempty"`
	ArticleID   string            `json:"article_id,omitempty"`
	Title       string            `json:"title,omitempty"`
	Parts       []pub.Part        `json:"parts,omitempty"`
	Fields      map[string]string `json:"fields,omitempty"`
}

func (t *tools) contentChecks(ctx context.Context, _ *mcp.CallToolRequest, in contentChecksIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	var x service.VariantView
	if in.VariantID != "" {
		var err error
		if x, err = t.svc.Variant(in.VariantID); err != nil {
			return nil, nil, err
		}
	} else {
		d := pub.Destination(in.Destination)
		if !d.Valid() {
			return nil, nil, errors.New("give variant_id, or a known destination with parts")
		}
		x = t.svc.CheckVariant(pub.Variant{Destination: d, AccountID: in.AccountID, VideoID: in.VideoID, ArticleID: in.ArticleID,
			Title: in.Title, Parts: in.Parts, Fields: in.Fields, Status: pub.StatusDraft})
	}
	return nil, struct {
		Checks   []pub.Check `json:"checks"`
		XCostUSD float64     `json:"x_cost_usd,omitempty"`
		Rules    string      `json:"rules"`
	}{x.Checks, x.XCostUSD, pub.TaskRules(x.Destination)}, nil
}

type contentVideoPutIn struct {
	VideoID string `json:"video_id,omitempty" jsonschema:"the video to change; empty files a new one"`
	service.VideoInput
}

func (t *tools) contentVideoPut(ctx context.Context, _ *mcp.CallToolRequest, in contentVideoPutIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	if in.VideoID == "" {
		x, err := t.svc.CreateVideo(v.Login, in.VideoInput)
		return nil, x, err
	}
	x, err := t.svc.UpdateVideo(v.Login, in.VideoID, in.VideoInput)
	return nil, x, err
}
