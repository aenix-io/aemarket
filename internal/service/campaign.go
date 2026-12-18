package service

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/internal/deliverability"
	"github.com/aenix-io/aemarket/internal/mailrender"
	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Campaigns: our own newsletter service (docs/design/crm.md, "Campaigns").
// This file holds the campaigns, the senders and the suppression list as
// the team edits them, the previews and checks before sending, and the
// test send; campaign_send.go holds the sender loop, the relay's events
// and the unsubscribe.

// CampaignMailer sends a batch of campaign messages through the relay;
// *mailsend.SMTPSender is one.
type CampaignMailer interface {
	SendBatch(ctx context.Context, msgs []mailsend.Message) []mailsend.Result
}

// CampaignDeps is what the newsletter service sends with; every part may
// be missing, and what needs it is then refused with the reason.
type CampaignDeps struct {
	// Mailer is the SMTP relay (AEMARKET_SMTP_*); nil refuses sending.
	Mailer CampaignMailer
	// Resolver answers the DNS checks and the MX lookups; nil is the
	// system's.
	Resolver deliverability.Resolver
	// UnsubscribeSecret signs the unsubscribe links (at least 32 bytes).
	UnsubscribeSecret []byte
	// PublicURL is the server's https origin; the unsubscribe links go to
	// <PublicURL>/u unless the settings name another base.
	PublicURL string
	// Theme is the brand of the mail; nil is mailrender.DefaultTheme.
	Theme *mailrender.Theme
	// SNS reads the relay's bounce and complaint notifications; nil
	// switches POST /hooks/ses off.
	SNS *mailsend.SNSVerifier
	// HTTP confirms SNS subscriptions; nil is a client with a timeout.
	HTTP *http.Client
	Log  *slog.Logger
	// AllowLoopbackLinks accepts an http base on a loopback host for the
	// unsubscribe, click and confirmation links: a local demo only
	// (--dev-fake-connectors).
	AllowLoopbackLinks bool
	// DefaultDKIMSelectors are checked when the settings name none: the
	// local demo's fake DNS signs with them.
	DefaultDKIMSelectors []string
}

// campaignState is the sender's memory between ticks.
type campaignState struct {
	mu        sync.Mutex
	checks    []deliverability.Check
	checksKey string
	checkedAt time.Time
	mx        map[string]mxEntry
	tick      sync.Mutex
	// hold serializes checkHold: the sender loop and the relay's events
	// both measure the rates, and one hold must be recorded once.
	hold sync.Mutex
}

type mxEntry struct {
	hosts []string
	at    time.Time
}

// The cache lifetimes: a DNS check result is kept 10 minutes, an MX answer
// a day.
const (
	dnsCheckTTL = 10 * time.Minute
	mxTTL       = 24 * time.Hour
)

var (
	errNoRelay = &Error{Status: http.StatusPreconditionFailed, Code: "relayNotConfigured",
		Detail: "Campaign mail cannot be sent yet: the server has no outgoing mail server set up. An administrator needs to configure it.",
		Debug:  "set AEMARKET_SMTP_HOST, AEMARKET_SMTP_PORT, AEMARKET_SMTP_USER and AEMARKET_SMTP_PASSWORD on the server"}
	errNoUnsubscribeSecret = &Error{Status: http.StatusPreconditionFailed, Code: "unsubscribeNotConfigured",
		Detail: "Unsubscribe links cannot be made yet: the server has no secret key to sign them. An administrator needs to set one.",
		Debug:  "set AEMARKET_SECRET_KEY (or AEMARKET_UNSUBSCRIBE_SECRET) on the server"}
)

func (s *Service) campaignLog() *slog.Logger {
	if s.Campaigns.Log != nil {
		return s.Campaigns.Log
	}
	return slog.Default()
}

func (s *Service) resolver() deliverability.Resolver {
	if s.Campaigns.Resolver != nil {
		return s.Campaigns.Resolver
	}
	return net.DefaultResolver
}

func (s *Service) theme() mailrender.Theme {
	if s.Campaigns.Theme != nil {
		return *s.Campaigns.Theme
	}
	return mailrender.DefaultTheme()
}

// campaignLanguages are the languages a campaign is written in; empty
// reads English.
var campaignLanguages = []string{"", "en", "de", "ru"}

// campaignSettings are the sending rules with their defaults.
func campaignSettings(d model.Dataset) model.CampaignSettings {
	return d.Settings.Campaigns.Normalized()
}

func (s *Service) campaign(d model.Dataset, id string) (model.Campaign, error) {
	for _, c := range d.CRM.Campaigns {
		if c.ID == id {
			return c, nil
		}
	}
	return model.Campaign{}, NotFound("campaign", id)
}

// previewSender stands in for the sender of a campaign that has none yet,
// so its email can be read: the company on the sending subdomain with the
// postal address of the sending settings. Its id is empty, so it never
// matches a campaign that is sent.
func (s *Service) previewSender(d model.Dataset) model.SenderIdentity {
	st := campaignSettings(d)
	if strings.TrimSpace(st.PostalAddress) == "" {
		st.PostalAddress = "The postal address goes here: set it in Sending settings."
	}
	return model.SenderIdentity{FromName: s.theme().CompanyName, FromEmail: "news@" + st.SendingDomain, PostalAddress: st.PostalAddress}
}

func sender(d model.Dataset, id string) (model.SenderIdentity, bool) {
	for _, x := range d.CRM.Senders {
		if x.ID == id {
			return x, true
		}
	}
	return model.SenderIdentity{}, false
}

// ---- campaigns ----

// CampaignInput is a campaign's editable fields; nil leaves one as it is.
type CampaignInput struct {
	Name      *string         `json:"name,omitempty"`
	SenderID  *string         `json:"sender_id,omitempty" jsonschema:"the sender identity (crm/senders.yaml)"`
	Subject   *string         `json:"subject,omitempty"`
	Preheader *string         `json:"preheader,omitempty" jsonschema:"the line inboxes show after the subject"`
	Language  *string         `json:"language,omitempty" jsonschema:"the campaign's language: en, de or ru (empty is en); the footer and the unsubscribe page speak it"`
	Blocks    *[]model.Block  `json:"blocks,omitempty"`
	Audience  *model.Audience `json:"audience,omitempty"`
	// ClickTracking sends the links through /c/<token> and records clicks.
	ClickTracking *bool `json:"click_tracking,omitempty"`
}

func (in CampaignInput) apply(d model.Dataset, c *model.Campaign) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&c.Name, in.Name)
	set(&c.SenderID, in.SenderID)
	set(&c.Subject, in.Subject)
	set(&c.Preheader, in.Preheader)
	if in.Language != nil {
		c.Language = strings.ToLower(strings.TrimSpace(*in.Language))
	}
	if in.Blocks != nil {
		c.Blocks = *in.Blocks
	}
	if in.Audience != nil {
		c.Audience = *in.Audience
	}
	if in.ClickTracking != nil {
		c.ClickTracking = *in.ClickTracking
	}
	switch {
	case c.Name == "":
		return invalid("a campaign needs a name")
	case !slices.Contains(campaignLanguages, c.Language):
		return invalid("A campaign is written in English, German or Russian.")
	case strings.ContainsAny(c.Subject, "\r\n") || strings.ContainsAny(c.Preheader, "\r\n"):
		return invalid("The subject and the preview text must each fit on one line.")
	}
	if c.SenderID != "" {
		if _, ok := sender(d, c.SenderID); !ok {
			return NotFound("sender", c.SenderID)
		}
	}
	if len(c.Blocks) > 0 {
		if err := model.ValidateBlocks(c.Blocks); err != nil {
			return invalid("%v", err)
		}
	}
	for _, sg := range c.Audience.Segments {
		if !sg.Valid() {
			names := make([]string, len(model.Segments))
			for i, x := range model.Segments {
				names[i] = string(x)
			}
			return invalid("unknown segment \"%s\" (%s)", sg, strings.Join(names, ", "))
		}
	}
	for _, id := range c.Audience.PersonIDs {
		found := false
		for _, p := range d.People {
			found = found || p.ID == id
		}
		if !found {
			return NotFound("person", id)
		}
	}
	for _, id := range c.Audience.FormIDs {
		found := false
		for _, f := range d.CRM.Forms {
			found = found || f.ID == id
		}
		if !found {
			return NotFound("form", id)
		}
	}
	return nil
}

// CreateCampaign starts a campaign as a draft.
func (s *Service) CreateCampaign(actor string, in CampaignInput) (model.Campaign, error) {
	d := s.store.Data()
	c := model.Campaign{ID: newID(s.Now()), Status: model.CampaignDraft, Blocks: []model.Block{}, CreatedAt: s.stamp(), CreatedBy: actor, UpdatedAt: s.stamp(),
		ClickTracking: campaignSettings(d).ClickTracking}
	if in.SenderID == nil && len(d.CRM.Senders) > 0 {
		c.SenderID = d.CRM.Senders[0].ID
	}
	if err := in.apply(d, &c); err != nil {
		return c, err
	}
	return c, s.store.Apply(actor, "create campaign "+c.Name, store.Change{CRM: store.CRMChange{Campaigns: []model.Campaign{c}}})
}

// UpdateCampaign edits a campaign that has not started sending.
func (s *Service) UpdateCampaign(actor, id string, in CampaignInput) (model.Campaign, error) {
	d := s.store.Data()
	c, err := s.campaign(d, id)
	if err != nil {
		return c, err
	}
	if !c.Status.Editable() {
		return c, errf(http.StatusConflict, "campaignLocked", "The campaign can no longer be changed: it is %s.", words(c.Status))
	}
	if err := in.apply(d, &c); err != nil {
		return c, err
	}
	c.UpdatedAt = s.stamp()
	return c, s.store.Apply(actor, "edit campaign "+c.Name, store.Change{CRM: campaignWrite(c)})
}

// DeleteCampaign removes a campaign nobody got mail from.
func (s *Service) DeleteCampaign(actor, id string) error {
	c, err := s.campaign(s.store.Data(), id)
	if err != nil {
		return err
	}
	if c.Stats.Sent > 0 || c.Status == model.CampaignSending {
		return errf(http.StatusConflict, "campaignSent", "The campaign has already gone to %s, so its results stay on record. Cancel it instead.", countOf(c.Stats.Sent, "person", "people"))
	}
	return s.store.Apply(actor, "delete campaign "+c.Name, store.Change{CRM: store.CRMChange{DeleteCampaigns: []string{id}}})
}

// CampaignBrief is a campaign without its recipients, for lists.
type CampaignBrief struct {
	model.Campaign
	SenderName string `json:"sender_name,omitempty"`
}

func brief(d model.Dataset, c model.Campaign) CampaignBrief {
	c.Recipients = nil
	b := CampaignBrief{Campaign: c}
	if x, ok := sender(d, c.SenderID); ok {
		b.SenderName = x.FromName + " <" + x.FromEmail + ">"
	}
	return b
}

// CampaignList is every campaign, newest first, without the recipients.
func (s *Service) CampaignList() []CampaignBrief {
	d := s.store.Data()
	out := make([]CampaignBrief, 0, len(d.CRM.Campaigns))
	for _, c := range d.CRM.Campaigns {
		out = append(out, brief(d, c))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

// Campaign is one campaign without its recipients (CampaignRecipients
// pages them).
func (s *Service) Campaign(id string) (CampaignBrief, error) {
	d := s.store.Data()
	c, err := s.campaign(d, id)
	if err != nil {
		return CampaignBrief{}, err
	}
	return brief(d, c), nil
}

// RecipientPage is a page of a campaign's recipients.
type RecipientPage struct {
	Total      int                     `json:"total"`
	Recipients []model.RecipientResult `json:"recipients"`
}

// CampaignRecipients pages a campaign's recipients, by status when one is
// given.
func (s *Service) CampaignRecipients(id, status string, offset, limit int) (RecipientPage, error) {
	c, err := s.campaign(s.store.Data(), id)
	if err != nil {
		return RecipientPage{}, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	page := RecipientPage{Recipients: []model.RecipientResult{}}
	for _, r := range c.Recipients {
		if status != "" && string(r.Status) != status {
			continue
		}
		if page.Total >= offset && len(page.Recipients) < limit {
			page.Recipients = append(page.Recipients, r)
		}
		page.Total++
	}
	return page, nil
}

// AudiencePreview is who a campaign would go to now.
type AudiencePreview struct {
	Total      int                      `json:"total"`
	Recipients []model.AudienceMember   `json:"recipients"`
	Skipped    []model.AudienceSkip     `json:"skipped"`
	SkippedBy  map[model.SkipReason]int `json:"skipped_by"`
	Providers  map[model.Provider]int   `json:"providers"`
	// Days is how the ramp spreads the campaign: messages per day.
	Days []int `json:"days"`
}

// previewLimit is how many recipients and skips a preview lists.
const previewLimit = 200

// PreviewAudience builds an audience (a campaign's, or the one given) and
// says who is left out and why, the providers they are at and the days
// the ramp spreads the campaign over.
func (s *Service) PreviewAudience(campaignID string, a *model.Audience) (AudiencePreview, error) {
	d := s.store.Data()
	c := model.Campaign{}
	if campaignID != "" {
		var err error
		if c, err = s.campaign(d, campaignID); err != nil {
			return AudiencePreview{}, err
		}
	}
	if a != nil {
		c.Audience = *a
	}
	res := model.BuildAudience(c, d)
	p := AudiencePreview{Total: len(res.Recipients), SkippedBy: res.SkippedBy(), Recipients: res.Recipients, Skipped: res.Skipped,
		Providers: model.ProviderCounts(res.Recipients, s.cachedMX(model.SortedDomains(res.Recipients)))}
	if len(p.Recipients) > previewLimit {
		p.Recipients = p.Recipients[:previewLimit]
	}
	p.Skipped = limitPerReason(p.Skipped, previewLimit)
	st := campaignSettings(d)
	left := s.allowanceLeft(d)
	if left < 0 {
		left = 0
	}
	p.Days = model.RampPlan(p.Total, left, st.Ramp)
	if p.Days == nil {
		p.Days = []int{}
	}
	return p, nil
}

// limitPerReason keeps at most n skips of each reason, so every reason the
// preview counts also has people to show.
func limitPerReason(skips []model.AudienceSkip, n int) []model.AudienceSkip {
	out := make([]model.AudienceSkip, 0, len(skips))
	seen := map[model.SkipReason]int{}
	for _, s := range skips {
		if seen[s.Reason] < n {
			seen[s.Reason]++
			out = append(out, s)
		}
	}
	return out
}

// render renders a campaign with its sender's footer, for people who
// gave marketing consent.
func (s *Service) render(d model.Dataset, c model.Campaign) (mailrender.Rendered, model.SenderIdentity, error) {
	return s.renderFor(d, c, model.GroundConsent)
}

// footerGround is the footer note's ground for the ground a recipient
// is mailed on: a legitimate interest never claims an agreement.
func footerGround(ground string) string {
	switch ground {
	case model.GroundLegitimateInterest:
		return mailrender.GroundRelationship
	case model.GroundService:
		return mailrender.GroundRequest
	}
	return mailrender.GroundConsent
}

// renderFor renders a campaign with its sender's footer for recipients
// mailed on a ground: the note, the postal address, the privacy notice.
func (s *Service) renderFor(d model.Dataset, c model.Campaign, ground string) (mailrender.Rendered, model.SenderIdentity, error) {
	snd, ok := sender(d, c.SenderID)
	if !ok {
		return mailrender.Rendered{}, snd, invalid("The campaign has no sender yet. Pick one of the sender identities.")
	}
	lang := mailrender.BaseLanguage(c.Language)
	r, err := mailrender.Render(mailrender.Message{Subject: c.Subject, Preheader: c.Preheader, Blocks: c.Blocks, Lang: lang,
		PostalAddress: snd.PostalAddress, FooterNote: mailrender.ReasonNoteFor(lang, s.theme().CompanyName, footerGround(ground)),
		PrivacyURL: campaignSettings(d).PrivacyURL}, s.theme())
	if err != nil {
		return r, snd, invalid("%v", err)
	}
	return r, snd, nil
}

// CampaignPreview is a campaign as the inbox shows it.
type CampaignPreview struct {
	From      string `json:"from"`
	ReplyTo   string `json:"reply_to,omitempty"`
	Subject   string `json:"subject"`
	Preheader string `json:"preheader,omitempty"`
	HTML      string `json:"html"`
	Text      string `json:"text"`
}

// PreviewCampaign renders a campaign: the desktop HTML (the phone layout
// is the same document in a narrow frame) and the plain text, with a
// sample unsubscribe link.
func (s *Service) PreviewCampaign(id string) (CampaignPreview, error) {
	d := s.store.Data()
	c, err := s.campaign(d, id)
	if err != nil {
		return CampaignPreview{}, err
	}
	if _, ok := sender(d, c.SenderID); !ok {
		// The email can be read before a sender is chosen: the footer
		// takes the company's postal address of the sending settings.
		c.SenderID = ""
		d.CRM.Senders = append(slices.Clone(d.CRM.Senders), s.previewSender(d))
	}
	r, snd, err := s.render(d, c)
	if err != nil {
		return CampaignPreview{}, err
	}
	base, err := s.unsubscribeBase(d)
	if err != nil {
		base = "https://example.com/u"
	}
	h, t := mailsend.Personalize(r.HTML, r.Text, base+"?t=preview")
	return CampaignPreview{From: snd.FromName + " <" + snd.FromEmail + ">", ReplyTo: snd.ReplyTo,
		Subject: c.Subject, Preheader: c.Preheader, HTML: h, Text: t}, nil
}

// CampaignCheck is the checklist before sending: the content check and
// what the sending needs.
type CampaignCheck struct {
	Issues   []model.LintIssue `json:"issues"`
	Blocking bool              `json:"blocking"`
}

// LintCampaign runs the checklist: the content (spam words, an image-only
// body, links), the sender on the sending subdomain, an audience that
// selects someone, the relay and the unsubscribe secret, and the sending
// domain's DNS (a failed check blocks).
func (s *Service) LintCampaign(ctx context.Context, id string) (CampaignCheck, error) {
	d := s.store.Data()
	c, err := s.campaign(d, id)
	if err != nil {
		return CampaignCheck{}, err
	}
	return s.lint(ctx, d, c), nil
}

func (s *Service) lint(ctx context.Context, d model.Dataset, c model.Campaign) CampaignCheck {
	var issues []model.LintIssue
	add := func(code string, sev model.LintSeverity, msg string) {
		issues = append(issues, model.LintIssue{Code: code, Severity: sev, Message: msg})
	}
	st := campaignSettings(d)
	r, snd, err := s.render(d, c)
	switch {
	case c.SenderID == "" || err != nil && snd.ID == "":
		add("no_sender", model.LintError, "Pick the sender identity the campaign goes from.")
	case err != nil:
		add("render", model.LintError, err.Error())
	default:
		issues = append(issues, model.LintCampaign(c, r.Parts())...)
		if verr := snd.Validate(st.SendingDomain); verr != nil {
			add("sender", model.LintError, "The sender is not usable: "+verr.Error()+".")
		}
	}
	if len(c.Blocks) == 0 {
		add("no_body", model.LintError, "The campaign has no content yet.")
	}
	if c.Audience.Empty() {
		add("no_audience", model.LintError, "Choose who the campaign goes to: segments, tags, people or forms.")
	} else if n := len(model.BuildAudience(c, d).Recipients); n == 0 {
		add("empty_audience", model.LintError, "Nobody in the audience can get the campaign (no address, no consent or suppressed).")
	}
	if c.Audience.LegitimateInterest {
		add("legitimate_interest", model.LintWarning, "The campaign also goes to people with a legitimate interest. Their footer says why they get it and how to stop it.")
	}
	if strings.TrimSpace(st.PrivacyURL) == "" {
		add("no_privacy_url", model.LintWarning, "The footer links no privacy notice. An admin sets its address in Sending settings.")
	}
	if held := st.State; held.Held() {
		add("sending_held", model.LintError, "Sending is on hold because "+held.HeldReason+". An admin resumes it on the Deliverability screen.")
	}
	// What only an administrator can fix goes with a hint for them: the
	// settings to make, which people do not read.
	addFix := func(code string, e *Error) {
		issues = append(issues, model.LintIssue{Code: code, Severity: model.LintError, Message: e.Detail, Hint: e.Debug})
	}
	if s.Campaigns.Mailer == nil {
		addFix("no_relay", errNoRelay)
	}
	if len(s.Campaigns.UnsubscribeSecret) < mailsend.MinSecretLen {
		addFix("no_unsubscribe_secret", errNoUnsubscribeSecret)
	}
	if _, err := s.unsubscribeBase(d); err != nil {
		if e, ok := AsError(err); ok {
			addFix("no_unsubscribe_url", e)
		} else {
			add("no_unsubscribe_url", model.LintError, err.Error())
		}
	}
	if checks, _ := s.dnsChecks(ctx, false); deliverability.Blocking(checks) {
		var failed []string
		for _, ch := range checks {
			if ch.Status == deliverability.Fail {
				failed = append(failed, ch.Title)
			}
		}
		add("deliverability", model.LintError, "The sending domain's DNS fails: "+strings.Join(failed, "; ")+". Open Deliverability for the records to publish.")
	}
	if issues == nil {
		issues = []model.LintIssue{}
	}
	return CampaignCheck{Issues: issues, Blocking: model.LintBlocking(issues)}
}

// TestSendResult is what a test send did per address.
type TestSendResult struct {
	Email     string `json:"email"`
	MessageID string `json:"message_id,omitempty"`
	Error     string `json:"error,omitempty"`
}

// TestSendCampaign sends the campaign to up to five addresses, the subject
// marked as a test; their unsubscribe link suppresses nobody. A draft
// becomes a test.
func (s *Service) TestSendCampaign(ctx context.Context, actor, id string, to []string) ([]TestSendResult, error) {
	d := s.store.Data()
	c, err := s.campaign(d, id)
	if err != nil {
		return nil, err
	}
	if len(to) == 0 || len(to) > 5 {
		return nil, invalid("A test goes to one to five addresses.")
	}
	var addrs []string
	for _, a := range to {
		e, ok := model.NormalizeEmail(a)
		if !ok {
			return nil, invalid("\"%s\" is not an email address.", a)
		}
		addrs = append(addrs, e)
	}
	if s.Campaigns.Mailer == nil {
		return nil, errNoRelay
	}
	r, snd, err := s.render(d, c)
	if err != nil {
		return nil, err
	}
	msgs := make([]mailsend.Message, 0, len(addrs))
	for _, e := range addrs {
		m, err := s.message(d, c, r, snd, model.AudienceMember{Email: e}, "test:"+c.ID)
		if err != nil {
			return nil, err
		}
		m.Subject = "[Test] " + m.Subject
		msgs = append(msgs, m)
	}
	res := s.Campaigns.Mailer.SendBatch(ctx, msgs)
	out := make([]TestSendResult, len(addrs))
	for i, e := range addrs {
		out[i] = TestSendResult{Email: e, MessageID: res[i].MessageID}
		if res[i].Err != nil {
			out[i].Error = res[i].Err.Error()
		}
	}
	if c.Status == model.CampaignDraft {
		c.Status, c.UpdatedAt = model.CampaignTest, s.stamp()
		if err := s.store.Apply(actor, "test campaign "+c.Name, store.Change{CRM: campaignWrite(c)}); err != nil {
			return out, err
		}
	}
	return out, nil
}

// ScheduleCampaign schedules a campaign for a moment (RFC 3339; empty is
// now) once the checklist has no error; the sender loop starts it then.
func (s *Service) ScheduleCampaign(ctx context.Context, actor, id, at string) (model.Campaign, error) {
	d := s.store.Data()
	c, err := s.campaign(d, id)
	if err != nil {
		return c, err
	}
	if !c.Status.Editable() {
		return c, errf(http.StatusConflict, "campaignLocked", "The campaign can no longer be changed: it is %s.", words(c.Status))
	}
	when := s.Now().UTC()
	if at = strings.TrimSpace(at); at != "" {
		t, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return c, invalid("The sending time is not a date and time. Pick it again.")
		}
		when = t.UTC()
	}
	if chk := s.lint(ctx, d, c); chk.Blocking {
		var msgs []string
		for _, i := range chk.Issues {
			if i.Severity == model.LintError {
				msgs = append(msgs, i.Message)
			}
		}
		return c, errf(http.StatusConflict, "campaignNotReady", "the campaign cannot be sent yet: %s", strings.Join(msgs, " "))
	}
	c.Status, c.ScheduledAt, c.UpdatedAt = model.CampaignScheduled, when.Format(time.RFC3339), s.stamp()
	return c, s.store.Apply(actor, "schedule campaign "+c.Name, store.Change{CRM: campaignWrite(c)})
}

// CancelCampaign stops a scheduled or sending campaign; what was sent
// stays sent, the rest is never sent.
func (s *Service) CancelCampaign(actor, id string) (model.Campaign, error) {
	c, err := s.campaign(s.store.Data(), id)
	if err != nil {
		return c, err
	}
	if c.Status != model.CampaignScheduled && c.Status != model.CampaignSending {
		return c, errf(http.StatusConflict, "campaignNotRunning", "Only a scheduled campaign or one that is being sent can be cancelled; this one is %s.", words(c.Status))
	}
	c.Status, c.UpdatedAt = model.CampaignCancelled, s.stamp()
	return c, s.store.Apply(actor, "cancel campaign "+c.Name, store.Change{CRM: campaignWrite(c)})
}

// ---- senders and suppressions ----

// Senders lists the sender identities.
func (s *Service) Senders() []model.SenderIdentity {
	out := s.store.Data().CRM.Senders
	if out == nil {
		out = []model.SenderIdentity{}
	}
	return out
}

// PutSender adds a sender identity or replaces the one with its id; the
// From address must be on the sending subdomain.
func (s *Service) PutSender(actor string, x model.SenderIdentity) (model.SenderIdentity, error) {
	d := s.store.Data()
	x.ID = strings.TrimSpace(x.ID)
	x.FromName, x.FromEmail, x.ReplyTo = strings.TrimSpace(x.FromName), strings.ToLower(strings.TrimSpace(x.FromEmail)), strings.TrimSpace(x.ReplyTo)
	x.PostalAddress = strings.TrimSpace(x.PostalAddress)
	if x.PostalAddress == "" {
		x.PostalAddress = strings.TrimSpace(campaignSettings(d).PostalAddress)
	}
	if x.ID == "" {
		// The same address edits its identity rather than adding another.
		for _, y := range d.CRM.Senders {
			if strings.EqualFold(y.FromEmail, x.FromEmail) {
				x.ID = y.ID
			}
		}
	}
	if x.ID == "" {
		x.ID = model.FieldKey(strings.SplitN(x.FromEmail, "@", 2)[0])
		for i := 2; ; i++ {
			if _, taken := sender(d, x.ID); !taken {
				break
			}
			x.ID = model.FieldKey(strings.SplitN(x.FromEmail, "@", 2)[0]) + "_" + strconv.Itoa(i)
		}
	}
	if !model.ValidSlug(strings.ReplaceAll(x.ID, "_", "-")) {
		return x, invalid("A sender's short name may contain only lower-case letters, digits, dashes and underscores.")
	}
	if err := x.Validate(campaignSettings(d).SendingDomain); err != nil {
		return x, invalid("%v", err)
	}
	list := append([]model.SenderIdentity(nil), d.CRM.Senders...)
	replaced := false
	for i := range list {
		if list[i].ID == x.ID {
			list[i], replaced = x, true
		}
	}
	if !replaced {
		list = append(list, x)
	}
	return x, s.store.Apply(actor, "sender "+x.FromEmail, store.Change{CRM: store.CRMChange{Senders: &list}})
}

// DeleteSender removes a sender identity no campaign uses.
func (s *Service) DeleteSender(actor, id string) error {
	d := s.store.Data()
	if _, ok := sender(d, id); !ok {
		return NotFound("sender", id)
	}
	n := 0
	for _, c := range d.CRM.Campaigns {
		if c.SenderID == id {
			n++
		}
	}
	if n > 0 {
		return errf(http.StatusConflict, "senderInUse", "%s use this sender, so it cannot be deleted.", countOf(n, "campaign", "campaigns"))
	}
	var list []model.SenderIdentity
	for _, x := range d.CRM.Senders {
		if x.ID != id {
			list = append(list, x)
		}
	}
	return s.store.Apply(actor, "remove sender "+id, store.Change{CRM: store.CRMChange{Senders: &list}})
}

// Suppressions lists the suppression list with its history (lifted
// entries carry Removed), newest first.
func (s *Service) Suppressions() []model.Suppression {
	out := append([]model.Suppression{}, s.store.Data().CRM.Suppressions...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}

// Suppress adds an address to the suppression list by hand.
func (s *Service) Suppress(actor, email string, reason model.SuppressionReason) (model.Suppression, error) {
	if reason == "" {
		reason = model.SuppressManual
	}
	if !reason.Valid() || reason == model.SuppressErased {
		return model.Suppression{}, invalid("Choose a reason: unsubscribed, hard bounce, soft bounce, complaint, opt-out reply or added by hand (\"%s\" is not one of them).", reason)
	}
	e, ok := model.NormalizeEmail(email)
	if !ok {
		return model.Suppression{}, invalid("\"%s\" is not an email address.", email)
	}
	x := model.Suppression{Email: e, Reason: reason, At: s.stamp(), Source: actor}
	list, changed := model.AddSuppression(append([]model.Suppression(nil), s.store.Data().CRM.Suppressions...), x)
	if !changed {
		return x, errf(http.StatusConflict, "alreadySuppressed", "%s is already on the suppression list.", e)
	}
	return x, s.store.Apply(actor, "suppress an address by hand", store.Change{CRM: store.CRMChange{EditSuppressions: model.SuppressionAdds(list[len(list)-1:])}})
}

// UnsuppressInput is why an admin lifts a suppression, confirmed.
type UnsuppressInput struct {
	Reason  string `json:"reason"`
	Confirm bool   `json:"confirm"`
}

// Unsuppress lifts the active suppression of an address: the caller is an
// admin (the API checks), gives a reason and confirms. The entry stays on
// the list with who lifted it, when and why: an unsubscribe or a complaint
// is the person's word, and its record is the proof. An erased person's
// entry is never lifted.
func (s *Service) Unsuppress(actor, email string, in UnsuppressInput) error {
	e, _ := model.NormalizeEmail(email)
	reason := strings.TrimSpace(in.Reason)
	if reason == "" || !in.Confirm {
		return invalid("Say why the address may get mail again and confirm it. The entry stays on the list as history.")
	}
	list := append([]model.Suppression(nil), s.store.Data().CRM.Suppressions...)
	found := false
	for i := range list {
		x := list[i]
		if !x.Active() || x.Email == "" || !strings.EqualFold(x.Email, e) {
			continue
		}
		if x.Reason == model.SuppressErased {
			return errf(http.StatusConflict, "erased", "The suppression of an erased person cannot be lifted.")
		}
		list[i].Removed = &model.SuppressionRemoval{By: actor, At: s.stamp(), Reason: reason}
		found = true
	}
	if !found {
		return NotFound("suppression", email)
	}
	removal := &model.SuppressionRemoval{By: actor, At: s.stamp(), Reason: reason}
	lift := func(cur []model.Suppression) []model.Suppression {
		for i := range cur {
			if cur[i].Active() && cur[i].Email != "" && strings.EqualFold(cur[i].Email, e) && cur[i].Reason != model.SuppressErased {
				cur[i].Removed = removal
			}
		}
		return cur
	}
	return s.store.Apply(actor, "lift a suppression: "+reason, store.Change{CRM: store.CRMChange{EditSuppressions: lift}})
}

// ---- deliverability ----

// dnsChecks runs the sending domain's DNS checks, answered from a cache of
// 10 minutes unless forced.
func (s *Service) dnsChecks(ctx context.Context, force bool) ([]deliverability.Check, time.Time) {
	params := deliverability.ParamsFrom(campaignSettings(s.store.Data()))
	if len(params.DKIMSelectors) == 0 {
		params.DKIMSelectors = s.Campaigns.DefaultDKIMSelectors
	}
	// The cache holds the checks of one set of parameters: a new sending
	// domain or DKIM selector in the settings is checked at once.
	key := fmt.Sprintf("%+v", params)
	st := &s.campaignSt
	st.mu.Lock()
	if !force && st.checks != nil && st.checksKey == key && s.Now().Sub(st.checkedAt) < dnsCheckTTL {
		checks, at := st.checks, st.checkedAt
		st.mu.Unlock()
		return checks, at
	}
	st.mu.Unlock()
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	checks := deliverability.Run(cctx, s.resolver(), params)
	now := s.Now()
	st.mu.Lock()
	st.checks, st.checkedAt, st.checksKey = checks, now, key
	st.mu.Unlock()
	return checks, now
}

// DeliverabilityReport is the Deliverability screen: the DNS checks, the
// ramp and the day's allowance.
type DeliverabilityReport struct {
	SendingDomain string                 `json:"sending_domain"`
	MainDomain    string                 `json:"main_domain"`
	CheckedAt     string                 `json:"checked_at"`
	Blocking      bool                   `json:"blocking"`
	Checks        []deliverability.Check `json:"checks"`
	Allowance     int                    `json:"allowance"`
	SentToday     int                    `json:"sent_today"`
	History       []model.DaySend        `json:"history"`
	Suppressed    int                    `json:"suppressed"`
	Relay         bool                   `json:"relay"`
	BounceHook    bool                   `json:"bounce_hook"`
	// Ramp is how the allowance grows, for the ramp plan of the setup
	// screen: the start, the growth per clean day, the cap and the
	// thresholds that stop it.
	Ramp model.RampSettings `json:"ramp"`
	// BlockingChecks counts the checks that block sending (DKIM included).
	BlockingChecks int `json:"blocking_checks"`
	// Hold is the sending hold and the latest sends' rates.
	Hold HoldReport `json:"hold"`
	// Settings are the sending settings with their defaults.
	Settings model.CampaignSettings `json:"settings"`
}

// Deliverability checks the sending setup (from the cache of 10 minutes
// unless refresh) and reports the ramp.
func (s *Service) Deliverability(ctx context.Context, refresh bool) DeliverabilityReport {
	checks, at := s.dnsChecks(ctx, refresh)
	d := s.store.Data()
	st := campaignSettings(d)
	hist := model.SendHistory(d.CRM.Campaigns)
	if len(hist) > 30 {
		hist = hist[len(hist)-30:]
	}
	return DeliverabilityReport{SendingDomain: st.SendingDomain, MainDomain: st.MainDomain, CheckedAt: at.UTC().Format(time.RFC3339),
		Blocking: deliverability.Blocking(checks), Checks: checks, Allowance: s.allowance(d),
		SentToday: model.SentOn(d.CRM.Campaigns, s.Now().UTC().Format("2006-01-02")), History: hist, Suppressed: len(d.CRM.Suppressions),
		Relay: s.Campaigns.Mailer != nil, BounceHook: s.Campaigns.SNS != nil, Ramp: st.Normalized().Ramp,
		BlockingChecks: blockingCount(checks), Hold: s.holdReport(d), Settings: st}
}

func blockingCount(checks []deliverability.Check) int {
	n := 0
	for _, c := range checks {
		if c.Status == deliverability.Fail {
			n++
		}
	}
	return n
}

// ---- the design system for an agent composing a campaign ----

// BlockSpec describes one block type for an agent.
type BlockSpec struct {
	Type   model.BlockType   `json:"type"`
	Fields map[string]string `json:"fields"`
	Use    string            `json:"use"`
}

// DesignSystem is what an agent composing a campaign follows: the brand,
// the blocks it may return, the rules, and an example.
type DesignSystem struct {
	Theme struct {
		Company    string `json:"company"`
		Logo       string `json:"logo"`
		Primary    string `json:"primary"`
		Text       string `json:"text"`
		Muted      string `json:"muted"`
		Background string `json:"background"`
		Font       string `json:"font"`
		Width      int    `json:"width"`
	} `json:"theme"`
	Blocks  []BlockSpec   `json:"blocks"`
	Rules   []string      `json:"rules"`
	Example []model.Block `json:"example"`
}

// CampaignDesign is the design system: the server, not the agent, renders
// the blocks into tested HTML with the logo, the footer and dark mode.
func (s *Service) CampaignDesign() DesignSystem {
	t := s.theme()
	var ds DesignSystem
	ds.Theme.Company, ds.Theme.Logo, ds.Theme.Primary, ds.Theme.Text = t.CompanyName, t.LogoURL, t.Primary, t.Text
	ds.Theme.Muted, ds.Theme.Background, ds.Theme.Font, ds.Theme.Width = t.Muted, t.Background, t.FontStack, model.ContentWidth
	md := "limited Markdown: **bold**, *italic*, [links](https://…), lines starting with \"- \" or \"1. \", blank lines between paragraphs"
	ds.Blocks = []BlockSpec{
		{Type: model.BlockHeading, Fields: map[string]string{"text": "the heading", "level": "1 (the title), 2 or 3"}, Use: "one level 1 at the top, level 2 for sections"},
		{Type: model.BlockText, Fields: map[string]string{"text": md}, Use: "the body; short paragraphs"},
		{Type: model.BlockImage, Fields: map[string]string{"url": "absolute https URL", "alt": "required: what the image shows", "width": "pixels, 0 is the full 600", "link": "optional URL"}, Use: "illustrations; never text inside an image"},
		{Type: model.BlockButton, Fields: map[string]string{"label": "the action, 2–4 words", "url": "absolute https URL"}, Use: "the one main call to action"},
		{Type: model.BlockColumns, Fields: map[string]string{"columns": "exactly two lists of blocks, no columns inside"}, Use: "two items side by side; stacks on a phone"},
		{Type: model.BlockQuote, Fields: map[string]string{"text": md, "cite": "who said it"}, Use: "a customer's or a speaker's words"},
		{Type: model.BlockDivider, Fields: map[string]string{}, Use: "between sections"},
		{Type: model.BlockSpacer, Fields: map[string]string{"height": "pixels, 0 is 24, at most 120"}, Use: "extra room"},
	}
	ds.Rules = []string{
		"Return blocks only; never HTML. The server adds the logo, the footer with the postal address and the unsubscribe link, dark mode and the plain-text part.",
		"Subject: at most 78 characters, no capitals for emphasis, at most one exclamation mark, no spam words (free, guarantee, act now, discount, бесплатно, срочно, kostenlos, gratis…).",
		"Preheader: one sentence that continues the subject, 40–100 characters.",
		"At least 50 words of text per image; every image has an alt text; at most 15 links; https links only, no link shorteners.",
		"One main button; links to our own sites. Placeholders such as {{unsubscribe_url}} are filled in by the server.",
		"Write for the audience given: say why they get it in the first lines and keep it short.",
	}
	ds.Example = []model.Block{
		{Type: model.BlockHeading, Level: 1, Text: "Cozystack 1.9: GPU sharing and a faster dashboard"},
		{Type: model.BlockText, Text: "Hi,\n\nCozystack 1.9 is out. Three changes matter most if you run a platform for other teams:\n\n- **GPU sharing** between tenants;\n- a dashboard that opens twice as fast;\n- upgrades without downtime for managed databases."},
		{Type: model.BlockButton, Label: "Read the release notes", URL: "https://cozystack.io/blog/"},
		{Type: model.BlockDivider},
		{Type: model.BlockColumns, Columns: [][]model.Block{
			{{Type: model.BlockHeading, Level: 3, Text: "Webinar"}, {Type: model.BlockText, Text: "A live tour of 1.9 on January 15. [Register](https://aenix.io/webinars/)"}},
			{{Type: model.BlockHeading, Level: 3, Text: "Workshop"}, {Type: model.BlockText, Text: "Build a cloud on Cozystack in a day. [Details](https://aenix.io/workshops/)"}}}},
		{Type: model.BlockQuote, Text: "We moved 400 virtual machines off VMware in a month.", Cite: "A Cozystack user"},
	}
	return ds
}

// SetCampaignBlocks stores blocks an agent composed, after the block rules
// and a render whose HTML passes the safety check.
func (s *Service) SetCampaignBlocks(actor, id string, blocks []model.Block, subject, preheader *string) (CampaignPreview, error) {
	d := s.store.Data()
	c, err := s.campaign(d, id)
	if err != nil {
		return CampaignPreview{}, err
	}
	if err := model.ValidateBlocks(blocks); err != nil {
		return CampaignPreview{}, invalid("%v", err)
	}
	probe := c
	probe.Blocks = blocks
	if subject != nil {
		probe.Subject = strings.TrimSpace(*subject)
	}
	snd, ok := sender(d, c.SenderID)
	if !ok {
		snd = s.previewSender(d)
	}
	{
		r, err := mailrender.Render(mailrender.Message{Subject: probe.Subject, Preheader: probe.Preheader, Blocks: blocks, PostalAddress: snd.PostalAddress}, s.theme())
		if err != nil {
			return CampaignPreview{}, invalid("%v", err)
		}
		if err := mailrender.Validate(r.HTML); err != nil {
			return CampaignPreview{}, invalid("The email's layout contains something that is not safe to send: %v", err)
		}
	}
	if _, err := s.UpdateCampaign(actor, id, CampaignInput{Blocks: &blocks, Subject: subject, Preheader: preheader}); err != nil {
		return CampaignPreview{}, err
	}
	return s.PreviewCampaign(id)
}

// allowance is today's ramp allowance: the days before today replayed
// (today's own sends do not grow it while it runs).
func (s *Service) allowance(d model.Dataset) int {
	today := s.Now().UTC().Format("2006-01-02")
	var past []model.DaySend
	for _, x := range model.SendHistory(d.CRM.Campaigns) {
		if x.Day < today {
			past = append(past, x)
		}
	}
	return model.DailyAllowance(past, campaignSettings(d).Ramp)
}

// allowanceLeft is what today's allowance has left.
func (s *Service) allowanceLeft(d model.Dataset) int {
	return s.allowance(d) - model.SentOn(d.CRM.Campaigns, s.Now().UTC().Format("2006-01-02"))
}
