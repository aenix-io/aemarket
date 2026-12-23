package sales

import (
	"fmt"
	"net/mail"
	"net/url"
	"strings"
)

// Campaigns: our own newsletter service (docs/design/crm.md, "Campaigns").
// This file holds the model; campaign_audience.go, campaign_ramp.go,
// campaign_order.go and campaign_lint.go hold the pure rules.

// CampaignStatus is where a campaign stands.
type CampaignStatus string

// The campaign statuses.
const (
	CampaignDraft     CampaignStatus = "draft"
	CampaignTest      CampaignStatus = "test"
	CampaignScheduled CampaignStatus = "scheduled"
	CampaignSending   CampaignStatus = "sending"
	CampaignSent      CampaignStatus = "sent"
	CampaignCancelled CampaignStatus = "cancelled"
)

// CampaignStatuses lists the statuses in their order.
var CampaignStatuses = []CampaignStatus{CampaignDraft, CampaignTest, CampaignScheduled, CampaignSending, CampaignSent, CampaignCancelled}

// Valid reports a known status.
func (s CampaignStatus) Valid() bool {
	for _, x := range CampaignStatuses {
		if s == x {
			return true
		}
	}
	return false
}

// Editable reports whether the campaign's content and audience may still
// change: a draft, a test send or a scheduled campaign.
func (s CampaignStatus) Editable() bool {
	return s == CampaignDraft || s == CampaignTest || s == CampaignScheduled
}

// BlockType is the kind of one content block.
type BlockType string

// The block types. A model composing a campaign returns these blocks; the
// server renders them (internal/mailrender), never the model.
const (
	BlockHeading BlockType = "heading"
	BlockText    BlockType = "text"
	BlockImage   BlockType = "image"
	BlockButton  BlockType = "button"
	BlockColumns BlockType = "columns"
	BlockQuote   BlockType = "quote"
	BlockDivider BlockType = "divider"
	BlockSpacer  BlockType = "spacer"
)

// BlockTypes lists every block type.
var BlockTypes = []BlockType{BlockHeading, BlockText, BlockImage, BlockButton, BlockColumns, BlockQuote, BlockDivider, BlockSpacer}

// Valid reports a known block type.
func (t BlockType) Valid() bool {
	for _, x := range BlockTypes {
		if t == x {
			return true
		}
	}
	return false
}

// Block is one piece of a campaign's body.
//
//   - heading: Text, Level 1–3 (0 is 1);
//   - text: Text in limited Markdown (**bold**, *italic*, [links](url),
//     "- " and "1. " lists, blank lines between paragraphs);
//   - image: URL, Alt, Width in pixels (0 is the full width), Link;
//   - button: Label, URL;
//   - columns: exactly two Columns, each a list of blocks (no nested columns);
//   - quote: Text (limited Markdown), Cite;
//   - divider: nothing;
//   - spacer: Height in pixels (0 is 24).
type Block struct {
	Type    BlockType `yaml:"type" json:"type"`
	Text    string    `yaml:"text,omitempty" json:"text,omitempty"`
	Level   int       `yaml:"level,omitempty" json:"level,omitempty"`
	URL     string    `yaml:"url,omitempty" json:"url,omitempty"`
	Alt     string    `yaml:"alt,omitempty" json:"alt,omitempty"`
	Width   int       `yaml:"width,omitempty" json:"width,omitempty"`
	Link    string    `yaml:"link,omitempty" json:"link,omitempty"`
	Label   string    `yaml:"label,omitempty" json:"label,omitempty"`
	Columns [][]Block `yaml:"columns,omitempty" json:"columns,omitempty"`
	Cite    string    `yaml:"cite,omitempty" json:"cite,omitempty"`
	Height  int       `yaml:"height,omitempty" json:"height,omitempty"`
}

// The limits of a block.
const (
	// ContentWidth is the width of the email body in pixels.
	ContentWidth = 600
	// SpacerMax is the tallest spacer.
	SpacerMax = 120
)

// ValidURL reports an absolute http(s) or mailto URL, or a placeholder
// such as {{unsubscribe_url}} that the sender fills in per recipient.
func ValidURL(u string) bool {
	if isPlaceholder(u) {
		return true
	}
	if strings.ContainsAny(u, " \t\r\n\"<>") {
		return false
	}
	l := strings.ToLower(u)
	switch {
	case strings.HasPrefix(l, "https://"), strings.HasPrefix(l, "http://"):
		pu, err := url.Parse(u)
		return err == nil && pu.Host != "" && pu.User == nil
	case strings.HasPrefix(l, "mailto:"):
		_, ok := NormalizeEmail(u[len("mailto:"):])
		return ok
	}
	return false
}

func isPlaceholder(s string) bool {
	return strings.HasPrefix(s, "{{") && strings.HasSuffix(s, "}}") && len(s) > 4 && !strings.ContainsAny(s[2:len(s)-2], "{} \t\r\n")
}

// ValidateBlocks checks a body: known types, the fields each type needs,
// valid URLs, two columns without nesting. The error names the block by
// its path ("3", "2.1.0" for the first block of the second column).
func ValidateBlocks(blocks []Block) error {
	if len(blocks) == 0 {
		return fmt.Errorf("the body has no blocks")
	}
	return validateBlocks(blocks, "", false)
}

func validateBlocks(blocks []Block, prefix string, inColumn bool) error {
	for i, b := range blocks {
		path := fmt.Sprintf("%s%d", prefix, i)
		if err := validateBlock(b, path, inColumn); err != nil {
			return err
		}
	}
	return nil
}

func validateBlock(b Block, path string, inColumn bool) error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("block %s (%s): %s", path, b.Type, fmt.Sprintf(format, a...))
	}
	switch b.Type {
	case BlockHeading:
		if strings.TrimSpace(b.Text) == "" {
			return bad("the heading is empty")
		}
		if b.Level < 0 || b.Level > 3 {
			return bad("level %d is not 1–3", b.Level)
		}
	case BlockText:
		if strings.TrimSpace(b.Text) == "" {
			return bad("the text is empty")
		}
		for _, l := range MarkdownLinks(b.Text) {
			if !ValidURL(l) {
				return bad("link %q is not an absolute http(s) or mailto URL", l)
			}
		}
	case BlockQuote:
		if strings.TrimSpace(b.Text) == "" {
			return bad("the quote is empty")
		}
		for _, l := range MarkdownLinks(b.Text) {
			if !ValidURL(l) {
				return bad("link %q is not an absolute http(s) or mailto URL", l)
			}
		}
	case BlockImage:
		if !ValidURL(b.URL) || strings.HasPrefix(strings.ToLower(b.URL), "mailto:") {
			return bad("image URL %q is not an absolute http(s) URL", b.URL)
		}
		if strings.TrimSpace(b.Alt) == "" {
			return bad("the image has no alt text")
		}
		if b.Width < 0 || b.Width > ContentWidth {
			return bad("width %d is not 0–%d", b.Width, ContentWidth)
		}
		if b.Link != "" && !ValidURL(b.Link) {
			return bad("link %q is not an absolute http(s) or mailto URL", b.Link)
		}
	case BlockButton:
		if strings.TrimSpace(b.Label) == "" {
			return bad("the button has no label")
		}
		if !ValidURL(b.URL) {
			return bad("button URL %q is not an absolute http(s) or mailto URL", b.URL)
		}
	case BlockColumns:
		if inColumn {
			return bad("columns cannot be nested")
		}
		if len(b.Columns) != 2 {
			return bad("there must be exactly two columns, not %d", len(b.Columns))
		}
		for ci, col := range b.Columns {
			if len(col) == 0 {
				return bad("column %d is empty", ci+1)
			}
			if err := validateBlocks(col, fmt.Sprintf("%s.%d.", path, ci), true); err != nil {
				return err
			}
		}
	case BlockDivider:
	case BlockSpacer:
		if b.Height < 0 || b.Height > SpacerMax {
			return bad("height %d is not 0–%d", b.Height, SpacerMax)
		}
	default:
		return fmt.Errorf("block %s: unknown type %q", path, b.Type)
	}
	return nil
}

// Audience is who a campaign goes to: the union of the people of the
// segments, the people or companies with the tags, the people named and
// the people who submitted the forms.
type Audience struct {
	Segments  []Segment `yaml:"segments,omitempty" json:"segments,omitempty"`
	Tags      []string  `yaml:"tags,omitempty" json:"tags,omitempty"`
	PersonIDs []string  `yaml:"person_ids,omitempty" json:"person_ids,omitempty"`
	FormIDs   []string  `yaml:"form_ids,omitempty" json:"form_ids,omitempty"`
	// RequireConsent keeps people without marketing consent out; empty is
	// true. Only a campaign that is not marketing (a service notice to the
	// people of a form) turns it off.
	RequireConsent *bool `yaml:"require_consent,omitempty" json:"require_consent,omitempty"`
	// LegitimateInterest also mails the people whose legal basis is a
	// legitimate interest or a contract (B2B contacts with a deal); only an
	// admin turns it on, and their footer says why they get the mail.
	LegitimateInterest bool `yaml:"legitimate_interest,omitempty" json:"legitimate_interest,omitempty"`
}

// ConsentRequired reports whether marketing consent is required; it is
// unless switched off explicitly.
func (a Audience) ConsentRequired() bool { return a.RequireConsent == nil || *a.RequireConsent }

// Empty reports an audience that selects nobody.
func (a Audience) Empty() bool {
	return len(a.Segments) == 0 && len(a.Tags) == 0 && len(a.PersonIDs) == 0 && len(a.FormIDs) == 0
}

// RecipientStatus is what happened to one message of a campaign.
type RecipientStatus string

// The recipient statuses.
const (
	RecipientQueued       RecipientStatus = "queued"
	RecipientSent         RecipientStatus = "sent"
	RecipientDelivered    RecipientStatus = "delivered"
	RecipientBouncedHard  RecipientStatus = "bounced_hard"
	RecipientBouncedSoft  RecipientStatus = "bounced_soft"
	RecipientComplained   RecipientStatus = "complained"
	RecipientUnsubscribed RecipientStatus = "unsubscribed"
	RecipientFailed       RecipientStatus = "failed"
	// RecipientSending marks a message handed to the relay: it is
	// recorded before the relay gets it, so a crash in between never
	// sends it twice.
	RecipientSending RecipientStatus = "sending"
	// RecipientUnknown is a message that was being sent when the server
	// stopped: it may or may not have gone. It is never sent again; a
	// relay event matched by its Message-ID settles it.
	RecipientUnknown RecipientStatus = "unknown"
)

// RecipientStatuses lists every recipient status.
var RecipientStatuses = []RecipientStatus{RecipientQueued, RecipientSent, RecipientDelivered, RecipientBouncedHard,
	RecipientBouncedSoft, RecipientComplained, RecipientUnsubscribed, RecipientFailed, RecipientSending, RecipientUnknown}

// Valid reports a known status.
func (s RecipientStatus) Valid() bool {
	for _, x := range RecipientStatuses {
		if s == x {
			return true
		}
	}
	return false
}

// RecipientResult is one recipient of a campaign and what became of the
// message.
type RecipientResult struct {
	PersonID  string          `yaml:"person_id,omitempty" json:"person_id,omitempty"`
	Email     string          `yaml:"email" json:"email"`
	Status    RecipientStatus `yaml:"status" json:"status"`
	MessageID string          `yaml:"message_id,omitempty" json:"message_id,omitempty"`
	At        string          `yaml:"at,omitempty" json:"at,omitempty"`
	Clicked   bool            `yaml:"clicked,omitempty" json:"clicked,omitempty"`
	Replied   bool            `yaml:"replied,omitempty" json:"replied,omitempty"`
	Error     string          `yaml:"error,omitempty" json:"error,omitempty"`
	// Provider is the receiving provider the message went to, recorded at
	// sending so the hourly caps need no lookups later.
	Provider Provider `yaml:"provider,omitempty" json:"provider,omitempty"`
	// RelayID is the relay's id of the message (SES's), EventAt the time of
	// the latest event the relay reported about it; At stays the time it
	// was sent.
	RelayID string `yaml:"relay_id,omitempty" json:"relay_id,omitempty"`
	EventAt string `yaml:"event_at,omitempty" json:"event_at,omitempty"`
}

// CampaignStats are the totals of a campaign's results.
type CampaignStats struct {
	Recipients   int `yaml:"recipients" json:"recipients"`
	Queued       int `yaml:"queued" json:"queued"`
	Sent         int `yaml:"sent" json:"sent"`
	Delivered    int `yaml:"delivered" json:"delivered"`
	BouncedHard  int `yaml:"bounced_hard" json:"bounced_hard"`
	BouncedSoft  int `yaml:"bounced_soft" json:"bounced_soft"`
	Complained   int `yaml:"complained" json:"complained"`
	Unsubscribed int `yaml:"unsubscribed" json:"unsubscribed"`
	Failed       int `yaml:"failed" json:"failed"`
	// Unknown counts the messages that were being sent when the server
	// stopped (and those being sent right now): not sent again, not
	// counted as sent.
	Unknown int `yaml:"unknown,omitempty" json:"unknown"`
	Clicked int `yaml:"clicked" json:"clicked"`
	Replied int `yaml:"replied" json:"replied"`
}

// StatsOf totals the results. Sent counts every message that left
// (delivered, bounced, complained and unsubscribed ones included);
// Delivered counts the ones the receiver accepted.
func StatsOf(results []RecipientResult) CampaignStats {
	var s CampaignStats
	for _, r := range results {
		s.Recipients++
		switch r.Status {
		case RecipientQueued:
			s.Queued++
		case RecipientFailed:
			s.Failed++
		case RecipientSending, RecipientUnknown:
			s.Unknown++
		default:
			s.Sent++
		}
		switch r.Status {
		case RecipientDelivered:
			s.Delivered++
		case RecipientBouncedHard:
			s.BouncedHard++
		case RecipientBouncedSoft:
			s.BouncedSoft++
		case RecipientComplained:
			s.Complained++
			s.Delivered++
		case RecipientUnsubscribed:
			s.Unsubscribed++
			s.Delivered++
		}
		if r.Clicked {
			s.Clicked++
		}
		if r.Replied {
			s.Replied++
		}
	}
	return s
}

// Campaign is one mailing to a list; campaigns/<id>.yaml.
type Campaign struct {
	ID        string `yaml:"-" json:"id"`
	Name      string `yaml:"name" json:"name"`
	SenderID  string `yaml:"sender_id" json:"sender_id"`
	Subject   string `yaml:"subject" json:"subject"`
	Preheader string `yaml:"preheader,omitempty" json:"preheader,omitempty"`
	// Language is what the campaign is written in (en, de or ru): the
	// footer and the unsubscribe page speak it. Empty reads English.
	Language    string            `yaml:"language,omitempty" json:"language,omitempty"`
	Blocks      []Block           `yaml:"blocks" json:"blocks"`
	Audience    Audience          `yaml:"audience" json:"audience"`
	ScheduledAt string            `yaml:"scheduled_at,omitempty" json:"scheduled_at,omitempty"`
	Status      CampaignStatus    `yaml:"status" json:"status"`
	Stats       CampaignStats     `yaml:"stats" json:"stats"`
	Recipients  []RecipientResult `yaml:"recipients,omitempty" json:"recipients,omitempty"`
	SentAt      string            `yaml:"sent_at,omitempty" json:"sent_at,omitempty"`
	CreatedAt   string            `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	CreatedBy   string            `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	UpdatedAt   string            `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
	// ClickTracking sends the links through /c/<token>, so a click is
	// recorded per recipient; off by default.
	ClickTracking bool `yaml:"click_tracking,omitempty" json:"click_tracking"`
	// Seeds are the seed-list test sends and what the relay reported.
	Seeds []SeedResult   `yaml:"seeds,omitempty" json:"seeds,omitempty"`
	Extra map[string]any `yaml:",inline" json:"-"`
}

// SenderIdentity is who a campaign is from; crm/senders.yaml. FromEmail
// is on the sending subdomain, never on the main domain, so a complaint
// about a newsletter cannot hurt the people's own mail.
type SenderIdentity struct {
	ID            string `yaml:"id" json:"id"`
	FromName      string `yaml:"from_name" json:"from_name"`
	FromEmail     string `yaml:"from_email" json:"from_email"`
	ReplyTo       string `yaml:"reply_to,omitempty" json:"reply_to,omitempty"`
	PostalAddress string `yaml:"postal_address" json:"postal_address"`
}

// Validate checks the identity against the sending subdomain: a name, a
// From address on that domain (or below it), a valid Reply-To, and the
// postal address the law and the receivers want in the footer.
func (s SenderIdentity) Validate(sendingDomain string) error {
	if strings.TrimSpace(s.FromName) == "" {
		return fmt.Errorf("the sender has no name")
	}
	if strings.ContainsAny(s.FromName, "\r\n") {
		return fmt.Errorf("the sender name has a line break")
	}
	from, ok := NormalizeEmail(s.FromEmail)
	if !ok {
		return fmt.Errorf("from address %q is not valid", s.FromEmail)
	}
	sd := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(sendingDomain), "."))
	if sd == "" {
		return fmt.Errorf("no sending domain is set")
	}
	d := EmailDomain(from)
	if d != sd && !strings.HasSuffix(d, "."+sd) {
		return fmt.Errorf("from address %s is not on the sending domain %s", from, sd)
	}
	if s.ReplyTo != "" {
		if _, ok := NormalizeEmail(s.ReplyTo); !ok {
			return fmt.Errorf("reply-to address %q is not valid", s.ReplyTo)
		}
	}
	if strings.TrimSpace(s.PostalAddress) == "" {
		return fmt.Errorf("the sender has no postal address for the footer")
	}
	if err := ValidatePostalAddress(s.PostalAddress); err != nil {
		return fmt.Errorf("the sender's postal address: %w", err)
	}
	return nil
}

// SuppressionReason is why an address gets no campaign mail.
type SuppressionReason string

// The suppression reasons.
const (
	SuppressUnsubscribed SuppressionReason = "unsubscribed"
	SuppressHardBounce   SuppressionReason = "hard_bounce"
	SuppressComplaint    SuppressionReason = "complaint"
	SuppressManual       SuppressionReason = "manual"
	// SuppressSoftBounce: the address bounced softly SoftBounceLimit times
	// in a row.
	SuppressSoftBounce SuppressionReason = "soft_bounce"
	// SuppressReplyOptOut: the person asked in a reply not to be mailed.
	SuppressReplyOptOut SuppressionReason = "reply_opt_out"
	// SuppressErased: the person was erased on a data subject request; the
	// entry keeps only the hash of the address.
	SuppressErased SuppressionReason = "erased"
)

// Valid reports a known reason.
func (r SuppressionReason) Valid() bool {
	switch r {
	case SuppressUnsubscribed, SuppressHardBounce, SuppressComplaint, SuppressManual, SuppressSoftBounce,
		SuppressReplyOptOut, SuppressErased:
		return true
	}
	return false
}

// Protected reports a reason that is the person's own word (an
// unsubscribe, a complaint, an opt-out reply): only an admin lifts it, with
// a reason, and the record stays.
func (r SuppressionReason) Protected() bool {
	return r == SuppressUnsubscribed || r == SuppressComplaint || r == SuppressReplyOptOut || r == SuppressErased
}

// Suppression is an address that gets no more campaign or sequence mail;
// crm/suppressions.yaml. Source names what put it there: a campaign id,
// "ses", "seq:<draft id>", "reply:<draft id>", "erase:<person id>" or the
// login of who added it. Entries are never deleted: lifting one sets
// Removed, so the list is also the history of opt-outs.
type Suppression struct {
	Email string `yaml:"email,omitempty" json:"email"`
	// Hash is the SHA-256 of the address (HashEmail) for an erased person,
	// whose address is not kept; Email is then empty.
	Hash   string            `yaml:"hash,omitempty" json:"hash,omitempty"`
	Reason SuppressionReason `yaml:"reason" json:"reason"`
	At     string            `yaml:"at" json:"at"`
	Source string            `yaml:"source,omitempty" json:"source,omitempty"`
	// Note is the evidence in words: the reply that asked to stop, the
	// relay's diagnostic.
	Note    string              `yaml:"note,omitempty" json:"note,omitempty"`
	Removed *SuppressionRemoval `yaml:"removed,omitempty" json:"removed,omitempty"`
}

// SuppressionRemoval records who lifted a suppression, when and why.
type SuppressionRemoval struct {
	By     string `yaml:"by" json:"by"`
	At     string `yaml:"at" json:"at"`
	Reason string `yaml:"reason" json:"reason"`
}

// Active reports an entry that still suppresses.
func (s Suppression) Active() bool { return s.Removed == nil }

// Matches reports an entry for the normalized address, by the address or
// by its hash.
func (s Suppression) Matches(email string) bool {
	if s.Email != "" {
		return strings.EqualFold(s.Email, email)
	}
	return s.Hash != "" && s.Hash == HashEmail(email)
}

// SuppressionFor turns a recipient status into the suppression it causes;
// ok is false for a status that suppresses nothing (a soft bounce, a
// delivery).
func SuppressionFor(status RecipientStatus) (SuppressionReason, bool) {
	switch status {
	case RecipientBouncedHard:
		return SuppressHardBounce, true
	case RecipientComplained:
		return SuppressComplaint, true
	case RecipientUnsubscribed:
		return SuppressUnsubscribed, true
	}
	return "", false
}

// AddSuppression adds an address to the list once: while an active entry
// for the same address exists the list keeps it; a lifted entry stays as
// history and a new one is added. An entry with only a hash is added once
// per hash. It reports whether the list changed.
func AddSuppression(list []Suppression, s Suppression) ([]Suppression, bool) {
	if s.Email == "" && s.Hash != "" {
		for _, x := range list {
			if x.Active() && (x.Hash == s.Hash || (x.Email != "" && HashEmail(x.Email) == s.Hash)) && x.Reason == s.Reason {
				return list, false
			}
		}
		return append(list, s), true
	}
	e, ok := NormalizeEmail(s.Email)
	if !ok {
		return list, false
	}
	for _, x := range list {
		if x.Active() && x.Matches(e) {
			return list, false
		}
	}
	s.Email = e
	return append(list, s), true
}

// SuppressionAdds is an edit of the suppression list that adds entries
// to the list as it is when the edit runs (the store applies it under its
// lock): writers that read the list earlier do not drop each other's
// entries.
func SuppressionAdds(xs []Suppression) func([]Suppression) []Suppression {
	adds := append([]Suppression(nil), xs...)
	return func(cur []Suppression) []Suppression {
		for _, x := range adds {
			cur, _ = AddSuppression(cur, x)
		}
		return cur
	}
}

// Consent is a person's recorded consent to mail: where and how it was
// given, the exact text they agreed to and when. Marketing false records
// consent to be contacted about the request only.
type Consent struct {
	Source    string `yaml:"source" json:"source"`
	Text      string `yaml:"text,omitempty" json:"text,omitempty"`
	At        string `yaml:"at" json:"at"`
	Marketing bool   `yaml:"marketing" json:"marketing"`
	// Page is the page the form was on, Method how the consent was given.
	Page   string        `yaml:"page,omitempty" json:"page,omitempty"`
	Method ConsentMethod `yaml:"method,omitempty" json:"method,omitempty"`
	// FormID and FormVersion name the form and the version of its consent
	// wording the person saw (FormConsentVersion).
	FormID      string `yaml:"form_id,omitempty" json:"form_id,omitempty"`
	FormVersion string `yaml:"form_version,omitempty" json:"form_version,omitempty"`
	// ConfirmedAt is the time of the double opt-in click.
	ConfirmedAt string `yaml:"confirmed_at,omitempty" json:"confirmed_at,omitempty"`
}

// ConsentMethod is how a consent was given.
type ConsentMethod string

// The methods: a ticked field of a form, and a ticked field confirmed by
// the link mailed to the person.
const (
	ConsentCheckbox    ConsentMethod = "checkbox"
	ConsentDoubleOptIn ConsentMethod = "double_opt_in"
)

// MarketingConsent reports a person who agreed to marketing mail.
func (p Person) MarketingConsent() bool { return p.Consent != nil && p.Consent.Marketing }

// NormalizeEmail returns the address in lower case; ok is false for
// anything that is not a single plain address with a dotted domain.
func NormalizeEmail(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 254 || strings.ContainsAny(s, " \t\r\n<>,;\"") {
		return "", false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || a.Name != "" {
		return "", false
	}
	at := strings.LastIndex(s, "@")
	if at < 1 {
		return "", false
	}
	d := s[at+1:]
	if !strings.Contains(d, ".") || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") ||
		strings.Contains(d, "..") || strings.HasPrefix(d, "[") {
		return "", false
	}
	for _, label := range strings.Split(d, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", false
		}
	}
	return strings.ToLower(s), true
}

// EmailDomain is the lower-case domain of an address, or "".
func EmailDomain(email string) string {
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(email[at+1:], "."))
}
