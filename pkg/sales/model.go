// Package sales is the pure domain of aeman's sales module: the companies and
// people of an account-based outreach, the touches made with them, the market
// signals around them, and the rules that derive where each person and company
// stands — what is due today, who is ready to connect, who has a reason for an
// offer, who has gone quiet, and when a company may be handed to Pipedrive.
// No I/O: the store, the HTTP surface and the Pipedrive client live elsewhere
// and all call these rules. Design: docs/design/sales.md.
package sales

import (
	"strings"
	"time"
)

// Segment is the kind of account a company is.
type Segment string

// The segments.
const (
	SegmentDream100   Segment = "dream100"
	SegmentIntegrator Segment = "integrator"
	SegmentFoundation Segment = "foundation"
	SegmentCommunity  Segment = "community"
	SegmentIndustry   Segment = "industry"
	SegmentScience    Segment = "science"
	SegmentOther      Segment = "other"
)

// Segments lists every segment in display order (the map's segmented
// control): the company-based ones first, then the person-centred ones.
var Segments = []Segment{SegmentDream100, SegmentIntegrator, SegmentIndustry, SegmentScience, SegmentFoundation, SegmentCommunity, SegmentOther}

// PersonCentred reports a segment whose people stand on their own: industry
// leaders, scientists and teachers, foundation people and community leaders
// are worked with one by one, their organisation is text and a filter, not a
// structure. The map draws each of them as a node of their own.
func (s Segment) PersonCentred() bool {
	switch s {
	case SegmentIndustry, SegmentScience, SegmentFoundation, SegmentCommunity:
		return true
	}
	return false
}

// Deals reports a segment whose companies may be handed to Pipedrive:
// foundations and communities are relationships, not deals.
func (s Segment) Deals() bool { return s != SegmentFoundation && s != SegmentCommunity }

// Valid reports whether s is a known segment.
func (s Segment) Valid() bool {
	for _, k := range Segments {
		if s == k {
			return true
		}
	}
	return false
}

// Role is a person's place in the buying centre.
type Role string

// The roles.
const (
	RoleChampion      Role = "champion"
	RoleDecisionMaker Role = "decision_maker"
	RoleTechnical     Role = "technical"
	RoleInfluencer    Role = "influencer"
	RoleUser          Role = "user"
	RoleOther         Role = "other"
)

// Roles lists every role.
var Roles = []Role{RoleChampion, RoleDecisionMaker, RoleTechnical, RoleInfluencer, RoleUser, RoleOther}

// Valid reports whether r is empty or a known role.
func (r Role) Valid() bool {
	if r == "" {
		return true
	}
	for _, k := range Roles {
		if r == k {
			return true
		}
	}
	return false
}

// PipedriveLink records the hand-over of a company to Pipedrive.
type PipedriveLink struct {
	OrgID    int64  `yaml:"org_id,omitempty" json:"org_id,omitempty"`
	DealID   int64  `yaml:"deal_id,omitempty" json:"deal_id,omitempty"`
	PushedAt string `yaml:"pushed_at,omitempty" json:"pushed_at,omitempty"`
	PushedBy string `yaml:"pushed_by,omitempty" json:"pushed_by,omitempty"`
	// What Pipedrive's webhooks said of the deal since: its pipeline,
	// stage and status, and when the stage last changed.
	PipelineID     int64  `yaml:"pipeline_id,omitempty" json:"pipeline_id,omitempty"`
	StageID        int64  `yaml:"stage_id,omitempty" json:"stage_id,omitempty"`
	Status         string `yaml:"status,omitempty" json:"status,omitempty"`
	StageChangedAt string `yaml:"stage_changed_at,omitempty" json:"stage_changed_at,omitempty"`
	// CRMDealID is the deal "Create deal" opened in aemarket's own CRM in
	// place of a Pipedrive hand-over; the company leaves the rotation the
	// same way.
	CRMDealID string `yaml:"crm_deal_id,omitempty" json:"crm_deal_id,omitempty"`
}

// Company is one target account.
type Company struct {
	ID string `yaml:"-" json:"id"`
	// Version is the blob hash of the record's file (store.Version), set
	// on the answers of the CRM routes; an edit names it to detect a
	// concurrent change. It is not stored.
	Version  string   `yaml:"-" json:"version,omitempty"`
	Name     string   `yaml:"name" json:"name"`
	Domain   string   `yaml:"domain,omitempty" json:"domain,omitempty"`
	LinkedIn string   `yaml:"linkedin,omitempty" json:"linkedin,omitempty"`
	Segment  Segment  `yaml:"segment" json:"segment"`
	Tier     int      `yaml:"tier,omitempty" json:"tier,omitempty"`
	Owner    string   `yaml:"owner,omitempty" json:"owner,omitempty"`
	Tags     []string `yaml:"tags,omitempty" json:"tags,omitempty"`
	Notes    string   `yaml:"notes,omitempty" json:"notes,omitempty"`
	Source   string   `yaml:"source,omitempty" json:"source,omitempty"`
	ApolloID string   `yaml:"apollo_id,omitempty" json:"apollo_id,omitempty"`
	Parked   bool     `yaml:"parked,omitempty" json:"parked,omitempty"`
	// Employees, RevenueUSD, Industry and Country come from Apollo (or by
	// hand); the size of the company's bubble on the map is read from them.
	Employees  int    `yaml:"employees,omitempty" json:"employees,omitempty"`
	RevenueUSD int64  `yaml:"revenue_usd,omitempty" json:"revenue_usd,omitempty"`
	Industry   string `yaml:"industry,omitempty" json:"industry,omitempty"`
	Country    string `yaml:"country,omitempty" json:"country,omitempty"`
	// ResearchedAt is the day of the latest research pass (an agent's),
	// PeopleCheckedAt the day of the latest manual pass over its people.
	ResearchedAt    string         `yaml:"researched_at,omitempty" json:"researched_at,omitempty"`
	ResearchNote    string         `yaml:"research_note,omitempty" json:"research_note,omitempty"`
	PeopleCheckedAt string         `yaml:"people_checked_at,omitempty" json:"people_checked_at,omitempty"`
	Pipedrive       *PipedriveLink `yaml:"pipedrive,omitempty" json:"pipedrive,omitempty"`
	CreatedAt       string         `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	CreatedBy       string         `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	// Integrators are the integrators the company bought through, as far
	// as we know.
	Integrators []IntegratorLink `yaml:"integrators,omitempty" json:"integrators,omitempty"`
	// Provenance names the enrichment each enriched field came from.
	Provenance map[string]Provenance `yaml:"provenance,omitempty" json:"provenance,omitempty"`
	// Prepared marks the company's rows of today's Actions as prepared for
	// someone; it applies only on its date.
	Prepared *Prep `yaml:"prepared,omitempty" json:"prepared,omitempty"`
	// Fields are the CRM's custom fields' values by key.
	Fields map[string]any `yaml:"fields,omitempty" json:"fields,omitempty"`
	// PipedriveID is the Pipedrive organization the company was imported
	// from or matched to.
	PipedriveID int `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	// MergedIDs are the ids of the records merged into this one and
	// PipedriveIDs their Pipedrive ids: old links and a later Pipedrive
	// sync find this record by them (merge.go).
	MergedIDs    []string `yaml:"merged_ids,omitempty" json:"merged_ids,omitempty"`
	PipedriveIDs []int    `yaml:"pipedrive_ids,omitempty" json:"pipedrive_ids,omitempty"`
	// Extra keeps the keys this version does not know, so a rewrite by an
	// older server never drops a newer writer's fields.
	Extra map[string]any `yaml:",inline" json:"-"`
}

// IntegratorLink is one integrator a company bought through: tracked
// (CompanyID) or by name, what it delivered, the source and when.
type IntegratorLink struct {
	CompanyID string `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	Name      string `yaml:"name" json:"name"`
	What      string `yaml:"what,omitempty" json:"what,omitempty"`
	URL       string `yaml:"url,omitempty" json:"url,omitempty"`
	// At is a day, a month or a year.
	At string `yaml:"at,omitempty" json:"at,omitempty"`
}

// Employment is one company a person has left.
type Employment struct {
	CompanyID   string `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	CompanyName string `yaml:"company_name" json:"company_name"`
	Title       string `yaml:"title,omitempty" json:"title,omitempty"`
	Until       string `yaml:"until,omitempty" json:"until,omitempty"`
}

// Person is one contact.
type Person struct {
	ID string `yaml:"-" json:"id"`
	// Version is the blob hash of the record's file (store.Version), set
	// on the answers of the CRM routes; an edit names it to detect a
	// concurrent change. It is not stored.
	Version string `yaml:"-" json:"version,omitempty"`
	Name    string `yaml:"name" json:"name"`
	Title   string `yaml:"title,omitempty" json:"title,omitempty"`
	// CompanyID is the tracked company they work at now; Employer names an
	// untracked current employer instead.
	CompanyID string `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	Employer  string `yaml:"employer,omitempty" json:"employer,omitempty"`
	Role      Role   `yaml:"role,omitempty" json:"role,omitempty"`
	// Seniority is the level of the role (c_suite … entry): Apollo's, or
	// set by hand; empty is inferred from the title on read.
	Seniority Seniority `yaml:"seniority,omitempty" json:"seniority,omitempty"`
	// Segment is the person's own category; empty is their company's.
	Segment Segment `yaml:"segment,omitempty" json:"segment,omitempty"`
	// Tier is how closely the person is watched (1 daily, 2 weekly, 3
	// background); Tags are free labels (region, list membership).
	Tier     int      `yaml:"tier,omitempty" json:"tier,omitempty"`
	Tags     []string `yaml:"tags,omitempty" json:"tags,omitempty"`
	Source   string   `yaml:"source,omitempty" json:"source,omitempty"`
	LinkedIn string   `yaml:"linkedin,omitempty" json:"linkedin,omitempty"`
	Email    string   `yaml:"email,omitempty" json:"email,omitempty"`
	// Emails are the person's other addresses, Email being the main one.
	Emails []string `yaml:"emails,omitempty" json:"emails,omitempty"`
	Phone  string   `yaml:"phone,omitempty" json:"phone,omitempty"`
	// Phones are the person's other numbers, Phone being the main one.
	Phones   []string `yaml:"phones,omitempty" json:"phones,omitempty"`
	Location string   `yaml:"location,omitempty" json:"location,omitempty"`
	// Timezone is the person's IANA time zone (Europe/Berlin); empty is
	// guessed from Location where a sequence's schedule needs it.
	Timezone  string       `yaml:"timezone,omitempty" json:"timezone,omitempty"`
	ApolloID  string       `yaml:"apollo_id,omitempty" json:"apollo_id,omitempty"`
	Owner     string       `yaml:"owner,omitempty" json:"owner,omitempty"`
	Notes     string       `yaml:"notes,omitempty" json:"notes,omitempty"`
	Alumni    bool         `yaml:"alumni,omitempty" json:"alumni,omitempty"`
	History   []Employment `yaml:"history,omitempty" json:"history,omitempty"`
	CreatedAt string       `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	CreatedBy string       `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	// Provenance names the enrichment each enriched field came from.
	Provenance map[string]Provenance `yaml:"provenance,omitempty" json:"provenance,omitempty"`
	// Excluded takes the person out of every list with a reason; their
	// touches stay.
	Excluded *Exclusion `yaml:"excluded,omitempty" json:"excluded,omitempty"`
	// Post is the post of theirs to comment on next.
	Post *PostPick `yaml:"post,omitempty" json:"post,omitempty"`
	// Prepared marks the person's row of today's Actions as prepared for
	// someone; it applies only on its date.
	Prepared *Prep `yaml:"prepared,omitempty" json:"prepared,omitempty"`
	// Snoozed puts the person off until a day: out of the day's work, back
	// by itself on the date.
	Snoozed *Snooze `yaml:"snoozed,omitempty" json:"snoozed,omitempty"`
	// StartQueued is the day the person entered Start warming. From then
	// on they stay in it, day after day, until a touch is logged, they are
	// snoozed or excluded, or their company is parked.
	StartQueued string `yaml:"start_queued,omitempty" json:"start_queued,omitempty"`
	// Consent is the person's recorded consent to mail; campaigns that
	// require consent leave out people without consent for marketing.
	Consent *Consent `yaml:"consent,omitempty" json:"consent,omitempty"`
	// PendingConsent is a marketing consent given on a double opt-in form
	// and not yet confirmed by the link mailed to the person.
	PendingConsent *Consent `yaml:"pending_consent,omitempty" json:"pending_consent,omitempty"`
	// LegalBasis is why we may mail the person at all, with where it came
	// from (import, Pipedrive, a form, by hand) and when.
	LegalBasis *LegalBasis `yaml:"legal_basis,omitempty" json:"legal_basis,omitempty"`
	// Fields are the CRM's custom fields' values by key.
	Fields map[string]any `yaml:"fields,omitempty" json:"fields,omitempty"`
	// PipedriveID is the Pipedrive person the person was imported from or
	// matched to.
	PipedriveID int `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	// MergedIDs are the ids of the records merged into this one and
	// PipedriveIDs their Pipedrive ids: old links and a later Pipedrive
	// sync find this record by them (merge.go).
	MergedIDs    []string       `yaml:"merged_ids,omitempty" json:"merged_ids,omitempty"`
	PipedriveIDs []int          `yaml:"pipedrive_ids,omitempty" json:"pipedrive_ids,omitempty"`
	Extra        map[string]any `yaml:",inline" json:"-"`
}

// TouchKind is what one interaction was.
type TouchKind string

// The touch kinds; docs/design/sales.md has the table of what each counts as.
const (
	TouchCommentPost        TouchKind = "comment_post"
	TouchSameThread         TouchKind = "same_thread"
	TouchCommentCompanyPost TouchKind = "comment_company_post"
	TouchLike               TouchKind = "like"
	TouchEmail              TouchKind = "email"
	TouchMet                TouchKind = "met"
	TouchReacted            TouchKind = "reacted"
	TouchEngaged            TouchKind = "engaged"
	TouchConnectSent        TouchKind = "connect_sent"
	TouchConnectAccepted    TouchKind = "connect_accepted"
	TouchMessage            TouchKind = "message"
	TouchOffer              TouchKind = "offer"
	TouchReplied            TouchKind = "replied"
	TouchMeeting            TouchKind = "meeting"
	TouchCommercialReply    TouchKind = "commercial_reply"
	// The guest track: our podcast and our media. An invitation is ours; an
	// acceptance theirs; a recording or a publication both.
	TouchPodcastInvite   TouchKind = "podcast_invite"
	TouchPodcastAccepted TouchKind = "podcast_accepted"
	TouchPodcastRecorded TouchKind = "podcast_recorded"
	TouchMediaInvite     TouchKind = "media_invite"
	TouchMediaAccepted   TouchKind = "media_accepted"
	TouchMediaPublished  TouchKind = "media_published"
	// Content made for a target: we shared a piece made for them (or tagged
	// them in it); they reacted to, commented on or reshared it.
	TouchContentShared  TouchKind = "content_shared"
	TouchContentEngaged TouchKind = "content_engaged"
	// The outreach sequences' LinkedIn steps: we opened their profile, we
	// sent an InMail; they opened ours.
	TouchProfileView   TouchKind = "profile_view"
	TouchInMail        TouchKind = "inmail"
	TouchProfileViewed TouchKind = "profile_viewed"
)

// TouchKinds lists every kind in the order a person meets them.
var TouchKinds = []TouchKind{
	TouchCommentPost, TouchSameThread, TouchCommentCompanyPost, TouchLike, TouchEmail, TouchMet,
	TouchReacted, TouchEngaged, TouchConnectSent, TouchConnectAccepted, TouchMessage, TouchOffer,
	TouchReplied, TouchMeeting, TouchCommercialReply,
	TouchPodcastInvite, TouchPodcastAccepted, TouchPodcastRecorded, TouchMediaInvite, TouchMediaAccepted, TouchMediaPublished,
	TouchContentShared, TouchContentEngaged,
	TouchProfileView, TouchInMail, TouchProfileViewed,
}

// Valid reports whether k is a known kind.
func (k TouchKind) Valid() bool {
	for _, x := range TouchKinds {
		if k == x {
			return true
		}
	}
	return false
}

// Ours reports a touch we made (as opposed to one of theirs). A meeting in
// person is both.
func (k TouchKind) Ours() bool {
	switch k {
	case TouchCommentPost, TouchSameThread, TouchCommentCompanyPost, TouchLike, TouchEmail, TouchMet,
		TouchConnectSent, TouchMessage, TouchOffer, TouchPodcastInvite, TouchMediaInvite,
		TouchPodcastRecorded, TouchMediaPublished, TouchContentShared, TouchProfileView, TouchInMail:
		return true
	}
	return false
}

// Guest reports a touch of the guest track (our podcast, our media).
func (k TouchKind) Guest() bool {
	switch k {
	case TouchPodcastInvite, TouchPodcastAccepted, TouchPodcastRecorded, TouchMediaInvite, TouchMediaAccepted, TouchMediaPublished:
		return true
	}
	return false
}

// sent reports a direct message of ours: what answers a reason to write.
func (k TouchKind) sent() bool {
	switch k {
	case TouchMessage, TouchOffer, TouchPodcastInvite, TouchMediaInvite, TouchInMail:
		return true
	}
	return false
}

// public reports a touch that counts toward "ready to connect" on our side.
func (k TouchKind) public() bool {
	switch k {
	case TouchCommentPost, TouchSameThread, TouchCommentCompanyPost, TouchLike, TouchEmail, TouchMet, TouchContentShared:
		return true
	}
	return false
}

// reaction reports a touch that counts as their reaction.
func (k TouchKind) reaction() bool {
	switch k {
	case TouchReacted, TouchEngaged, TouchMet, TouchReplied,
		TouchPodcastAccepted, TouchPodcastRecorded, TouchMediaAccepted, TouchMediaPublished, TouchContentEngaged,
		TouchProfileViewed:
		return true
	}
	return false
}

// Touch is one interaction with a person or with a company's page.
type Touch struct {
	ID        string    `yaml:"-" json:"id"`
	At        string    `yaml:"at" json:"at"`
	Kind      TouchKind `yaml:"kind" json:"kind"`
	PersonID  string    `yaml:"person_id,omitempty" json:"person_id,omitempty"`
	CompanyID string    `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	By        string    `yaml:"by,omitempty" json:"by,omitempty"`
	URL       string    `yaml:"url,omitempty" json:"url,omitempty"`
	Note      string    `yaml:"note,omitempty" json:"note,omitempty"`
	// ContentID names the content piece a content_shared or
	// content_engaged touch is about.
	ContentID string         `yaml:"content_id,omitempty" json:"content_id,omitempty"`
	Extra     map[string]any `yaml:",inline" json:"-"`
}

// SignalCategory is what a signal is about.
type SignalCategory string

// The categories.
const (
	SignalNews        SignalCategory = "news"
	SignalFunding     SignalCategory = "funding"
	SignalHiring      SignalCategory = "hiring"
	SignalLeadership  SignalCategory = "leadership"
	SignalProduct     SignalCategory = "product"
	SignalPartnership SignalCategory = "partnership"
	SignalEvent       SignalCategory = "event"
	SignalPost        SignalCategory = "post"
	SignalAppearance  SignalCategory = "appearance"
	SignalTender      SignalCategory = "tender"
	SignalOther       SignalCategory = "other"
)

// SignalCategories lists every category.
var SignalCategories = []SignalCategory{
	SignalNews, SignalFunding, SignalHiring, SignalLeadership, SignalProduct,
	SignalPartnership, SignalEvent, SignalPost, SignalAppearance, SignalTender, SignalOther,
}

// Valid reports whether c is a known category.
func (c SignalCategory) Valid() bool {
	for _, x := range SignalCategories {
		if c == x {
			return true
		}
	}
	return false
}

// AppearanceFormats are the formats of a public appearance.
var AppearanceFormats = []string{"talk", "podcast", "article", "webinar", "interview", "video"}

// Signal is a market signal about a company or a public appearance by one of
// its people.
type Signal struct {
	ID string `yaml:"-" json:"id"`
	At string `yaml:"at" json:"at"`
	// CompanyID is empty for a signal about a person without a tracked
	// company (the person-centred segments).
	CompanyID  string         `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	PersonID   string         `yaml:"person_id,omitempty" json:"person_id,omitempty"`
	PersonName string         `yaml:"person_name,omitempty" json:"person_name,omitempty"`
	Category   SignalCategory `yaml:"category" json:"category"`
	Format     string         `yaml:"format,omitempty" json:"format,omitempty"`
	Venue      string         `yaml:"venue,omitempty" json:"venue,omitempty"`
	Title      string         `yaml:"title" json:"title"`
	URL        string         `yaml:"url,omitempty" json:"url,omitempty"`
	Summary    string         `yaml:"summary,omitempty" json:"summary,omitempty"`
	Relevance  int            `yaml:"relevance,omitempty" json:"relevance,omitempty"`
	Source     string         `yaml:"source,omitempty" json:"source,omitempty"`
	By         string         `yaml:"by,omitempty" json:"by,omitempty"`
	CreatedAt  string         `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	// A tender's particulars. A tender may name no tracked company: the
	// buyer (the contracting authority) is then its only party.
	Deadline string `yaml:"deadline,omitempty" json:"deadline,omitempty"`
	Buyer    string `yaml:"buyer,omitempty" json:"buyer,omitempty"`
	Platform string `yaml:"platform,omitempty" json:"platform,omitempty"`
	NoticeID string `yaml:"notice_id,omitempty" json:"notice_id,omitempty"`
	Value    string `yaml:"value,omitempty" json:"value,omitempty"`
	Lots     string `yaml:"lots,omitempty" json:"lots,omitempty"`
	// EventID is the event a company or a person of ours will be at, and
	// Presence what they do there (speaking, exhibiting, sponsoring,
	// attending).
	EventID  string         `yaml:"event_id,omitempty" json:"event_id,omitempty"`
	Presence string         `yaml:"presence,omitempty" json:"presence,omitempty"`
	Extra    map[string]any `yaml:",inline" json:"-"`
}

// The presences at an event.
const (
	PresenceSpeaking   = "speaking"
	PresenceExhibiting = "exhibiting"
	PresenceSponsoring = "sponsoring"
	PresenceAttending  = "attending"
)

// Presences lists what a company or a person may do at an event.
var Presences = []string{PresenceSpeaking, PresenceExhibiting, PresenceSponsoring, PresenceAttending}

// TenderPlatform is a public procurement platform watched for tenders, with
// the country it serves ("" for a supranational one).
type TenderPlatform struct {
	Name    string `json:"name"`
	Country string `json:"country,omitempty"`
}

// TenderPlatforms are the platforms the research looks at.
var TenderPlatforms = []TenderPlatform{
	{"TED", ""},
	{"SAM.gov", "United States"},
	{"CanadaBuys", "Canada"},
	{"simap.ch", "Switzerland"},
	{"service.bund.de", "Germany"},
	{"BOAMP", "France"},
	{"Contracts Finder", "United Kingdom"},
	{"Find a Tender", "United Kingdom"},
	{"Etimad", "Saudi Arabia"},
	{"Tejari", "United Arab Emirates"},
}

// PlatformCountry is the country a tender platform serves; "" when the
// platform is unknown or supranational.
func PlatformCountry(platform string) string {
	p := strings.ToLower(strings.TrimSpace(platform))
	if p == "" {
		return ""
	}
	for _, x := range TenderPlatforms {
		if x.Country != "" && strings.Contains(p, strings.ToLower(x.Name)) {
			return x.Country
		}
	}
	if strings.Contains(p, "uae") || strings.Contains(p, "emirates") || strings.Contains(p, "dubai") || strings.Contains(p, "abu dhabi") {
		return "United Arab Emirates"
	}
	return ""
}

// The kinds of an event: ours, or one of others we care about.
const (
	EventOurs       = "ours"
	EventConference = "conference"
	EventExhibition = "exhibition"
	EventMeetup     = "meetup"
	EventWebinar    = "webinar"
)

// EventKinds lists every event kind.
var EventKinds = []string{EventOurs, EventConference, EventExhibition, EventMeetup, EventWebinar}

// Our roles at an event.
const (
	EventOrganising  = "organising"
	EventSpeaking    = "speaking"
	EventExhibiting  = "exhibiting"
	EventAttending   = "attending"
	EventConsidering = "considering"
)

// EventRoles lists every role of ours at an event.
var EventRoles = []string{EventOrganising, EventSpeaking, EventExhibiting, EventAttending, EventConsidering}

// EventRegions are the regions an event is in: North America, Europe, the
// Middle East, elsewhere.
var EventRegions = []string{"na", "eu", "me", "other"}

// Event is an event we care about: one of ours, or a conference, an
// exhibition, a meetup or a webinar of others, with our role there.
type Event struct {
	ID       string   `yaml:"-" json:"id"`
	Name     string   `yaml:"name" json:"name"`
	Date     string   `yaml:"date" json:"date"`
	EndDate  string   `yaml:"end_date,omitempty" json:"end_date,omitempty"`
	Location string   `yaml:"location,omitempty" json:"location,omitempty"`
	URL      string   `yaml:"url,omitempty" json:"url,omitempty"`
	Topics   []string `yaml:"topics,omitempty" json:"topics,omitempty"`
	Notes    string   `yaml:"notes,omitempty" json:"notes,omitempty"`
	// Kind is empty for the events of older data: ours.
	Kind        string `yaml:"kind,omitempty" json:"kind,omitempty"`
	Role        string `yaml:"role,omitempty" json:"role,omitempty"`
	CFPDeadline string `yaml:"cfp_deadline,omitempty" json:"cfp_deadline,omitempty"`
	CFPURL      string `yaml:"cfp_url,omitempty" json:"cfp_url,omitempty"`
	Region      string `yaml:"region,omitempty" json:"region,omitempty"`
	Cost        string `yaml:"cost,omitempty" json:"cost,omitempty"`
	// CompanyIDs and PersonIDs are who from our list speaks, exhibits or
	// attends; what each does there goes in Notes.
	CompanyIDs []string       `yaml:"company_ids,omitempty" json:"company_ids,omitempty"`
	PersonIDs  []string       `yaml:"person_ids,omitempty" json:"person_ids,omitempty"`
	CreatedAt  string         `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	Extra      map[string]any `yaml:",inline" json:"-"`
}

// EffectiveKind is the event's kind, ours when unset.
func (e Event) EffectiveKind() string {
	if e.Kind == "" {
		return EventOurs
	}
	return e.Kind
}

// Voiced reports an event we have a voice at: one of ours, or one where we
// organise, speak or exhibit. Only these give people a reason to hear from
// us.
func (e Event) Voiced() bool {
	switch {
	case e.EffectiveKind() == EventOurs:
		return true
	case e.Role == EventOrganising, e.Role == EventSpeaking, e.Role == EventExhibiting:
		return true
	}
	return false
}

// Involves reports a company or a person named at the event.
func (e Event) Involves(id string) bool {
	for _, x := range e.CompanyIDs {
		if x == id {
			return true
		}
	}
	for _, x := range e.PersonIDs {
		if x == id {
			return true
		}
	}
	return false
}

// PipedriveTarget is a pipeline and its stage.
type PipedriveTarget struct {
	PipelineID int64 `yaml:"pipeline_id,omitempty" json:"pipeline_id,omitempty"`
	StageID    int64 `yaml:"stage_id,omitempty" json:"stage_id,omitempty"`
}

// PipedriveSettings names where a pushed deal lands: the target of the
// company's segment, else the general pipeline and stage, else Pipedrive's
// default.
type PipedriveSettings struct {
	PipelineID      int64                      `yaml:"pipeline_id,omitempty" json:"pipeline_id,omitempty"`
	StageID         int64                      `yaml:"stage_id,omitempty" json:"stage_id,omitempty"`
	DealTitleSuffix string                     `yaml:"deal_title_suffix,omitempty" json:"deal_title_suffix,omitempty"`
	Targets         map[string]PipedriveTarget `yaml:"targets,omitempty" json:"targets,omitempty"`
}

// Target is where a deal of a segment lands.
func (p PipedriveSettings) Target(segment Segment) PipedriveTarget {
	if t, ok := p.Targets[string(segment)]; ok && t.PipelineID != 0 {
		return t
	}
	return PipedriveTarget{PipelineID: p.PipelineID, StageID: p.StageID}
}

// DefaultPipedriveTargets are the pipelines Dream 100 and integrators land
// in: "Dream 100" at "Встреча назначена" (a meeting is booked), and
// "Интеграторы" at "Демонстрация запланирована" (a demo is planned).
func DefaultPipedriveTargets() map[string]PipedriveTarget {
	return map[string]PipedriveTarget{
		string(SegmentDream100):   {PipelineID: 17, StageID: 99},
		string(SegmentIntegrator): {PipelineID: 11, StageID: 62},
	}
}

// Settings are the module's thresholds and rules, kept in sales.yaml.
type Settings struct {
	StaleDays             int `yaml:"stale_days" json:"stale_days"`
	ConnectAfterTouches   int `yaml:"connect_after_touches" json:"connect_after_touches"`
	ConnectAfterReactions int `yaml:"connect_after_reactions" json:"connect_after_reactions"`
	// BatchSize is the companies due per day; 0 is automatic (a fifth of
	// the active companies, between 20 and 30).
	BatchSize          int    `yaml:"batch_size" json:"batch_size"`
	ResearchCycleDays  int    `yaml:"research_cycle_days" json:"research_cycle_days"`
	OfferWindowDays    int    `yaml:"offer_window_days" json:"offer_window_days"`
	EventLookaheadDays int    `yaml:"event_lookahead_days" json:"event_lookahead_days"`
	ResearchRules      string `yaml:"research_rules" json:"research_rules"`
	Currency           string `yaml:"currency" json:"currency"`
	// Locale is the BCP 47 tag dates, times, numbers and money are written
	// in across the interface (en-GB, en-US, de-DE); the interface text
	// stays English. Empty is DefaultLocale.
	Locale string             `yaml:"locale,omitempty" json:"locale,omitempty"`
	FX     map[string]float64 `yaml:"fx,omitempty" json:"fx,omitempty"`
	// FXDates are the days (YYYY-MM-DD) each rate of FX was set, by
	// currency; the service stamps them when a rate changes, and a table
	// saved before they existed takes the day sales.yaml last changed.
	FXDates map[string]string `yaml:"fx_dates,omitempty" json:"fx_dates,omitempty"`
	// WeekStart is the day the workspace's weeks begin on in the
	// dashboards: "monday" (the default) or "sunday".
	WeekStart string            `yaml:"week_start,omitempty" json:"week_start"`
	Pipedrive PipedriveSettings `yaml:"pipedrive" json:"pipedrive"`
	// CRMTargets name the pipeline and stage "Create deal" opens a
	// company's deal in, by its category; without one, the first pipeline's
	// first working stage.
	CRMTargets map[string]CRMTarget `yaml:"crm_targets,omitempty" json:"crm_targets,omitempty"`
	// WeeklyTargets are what a week of outreach should add up to; the
	// progress tab measures the pace against them. Zero is no target.
	WeeklyTargets WeeklyTargets `yaml:"weekly_targets" json:"weekly_targets"`
	// PeoplePerCompany is how many people of a company the method works
	// on; coverage is measured against it.
	PeoplePerCompany int `yaml:"people_per_company" json:"people_per_company"`
	// SnoozeReturnsPerDay is how many snoozed people come back on one day
	// at most, so a batch snoozed together returns a few a day; 0 is no
	// limit.
	SnoozeReturnsPerDay int `yaml:"snooze_returns_per_day" json:"snooze_returns_per_day"`
	// PeopleBatchSize is how many people of the person-centred segments
	// (industry, science, foundation, community), who have no company of
	// their own, the day's Start warming takes besides the company batch.
	PeopleBatchSize int `yaml:"people_batch_size" json:"people_batch_size"`
	// WarmPerDay is how many new people of the Dream 100 and integrator
	// companies join Start warming each day. It never caps the list: the
	// people who joined earlier and are not worked yet stay on top of it.
	WarmPerDay int `yaml:"warm_per_day" json:"warm_per_day"`
	// Mail are the sending rules of the sequences; Enrichment the credit
	// budget and the Clay routines.
	Mail       MailSettings       `yaml:"mail" json:"mail"`
	Enrichment EnrichmentSettings `yaml:"enrichment" json:"enrichment"`
	// CRM are the CRM's system mail settings.
	CRM CRMSettings `yaml:"crm,omitempty" json:"crm"`
	// Campaigns are the sending rules of the newsletter service.
	Campaigns CampaignSettings `yaml:"campaigns" json:"campaigns"`
	// K8sBlog are the owner's details for Kubernetes blog submissions.
	K8sBlog K8sBlogSettings `yaml:"k8s_blog,omitempty" json:"k8s_blog"`
	Extra   map[string]any  `yaml:",inline" json:"-"`
}

// CRMSettings say how the CRM mails its users: ServiceMailbox is the id of
// a connected mailbox the system mail (reminders, form notifications) goes
// from; RemindByMail mails each reminder besides the bell.
type CRMSettings struct {
	RemindByMail   bool   `yaml:"remind_by_mail,omitempty" json:"remind_by_mail"`
	ServiceMailbox string `yaml:"service_mailbox,omitempty" json:"service_mailbox"`
	// FormRepeatHours is the window in which a person's second submission
	// of the same form joins the open deal or lead the first one opened,
	// instead of opening another: 0 means DefaultFormRepeatHours, a
	// negative number switches the joining off.
	FormRepeatHours int `yaml:"form_repeat_hours,omitempty" json:"form_repeat_hours"`
}

// DefaultFormRepeatHours is the repeat window of a form submission.
const DefaultFormRepeatHours = 24

// RepeatWindow is the repeat window of form submissions; zero when off.
func (c CRMSettings) RepeatWindow() time.Duration {
	switch {
	case c.FormRepeatHours < 0:
		return 0
	case c.FormRepeatHours == 0:
		return DefaultFormRepeatHours * time.Hour
	}
	return time.Duration(c.FormRepeatHours) * time.Hour
}

// WeeklyTargets are a week's goals for the outreach.
type WeeklyTargets struct {
	Touches      int `yaml:"touches" json:"touches"`
	Connections  int `yaml:"connections" json:"connections"`
	GuestInvites int `yaml:"guest_invites" json:"guest_invites"`
	Offers       int `yaml:"offers" json:"offers"`
	Meetings     int `yaml:"meetings" json:"meetings"`
}

// DefaultResearchRules is what an agent is told to look for when sales.yaml
// says nothing else.
const DefaultResearchRules = `For each company, look at the last 30 days only and record what is new since the URLs already on record:
- company news: product launches, partnerships, acquisitions, funding, layoffs, new regions or data centres;
- infrastructure signals: VMware exit or Broadcom licensing, Kubernetes, OpenStack, private or sovereign cloud, GPU and AI infrastructure, managed databases;
- hiring for platform, cloud, Kubernetes, SRE or infrastructure roles;
- leadership changes in IT, infrastructure, cloud or platform;
- talks, podcasts, articles, webinars and interviews by the company's key people, and by every person on record for it (category appearance, with format and venue).
Give each signal a one-sentence summary saying why it matters for selling a Kubernetes-based cloud platform, and a relevance from 1 (background) to 3 (a reason to write today).
Record nothing you cannot link to a source. Close every company with sales_mark_researched, with a one-line note, even when nothing new was found.`

// DefaultPeopleBatchSize is the day's share of people without a company.
const DefaultPeopleBatchSize = 20

// DefaultWarmPerDay is the day's new people of the companies in Start
// warming: the forty companies of a research batch at three people each,
// which is what the list started from.
const DefaultWarmPerDay = 120

// DefaultLocale is the locale of a workspace that has not chosen one.
const DefaultLocale = "en-GB"

// ValidLocale says whether tag looks like a BCP 47 language tag the
// interface can format with: a language of two or three letters and
// optional subtags of two to eight letters or digits.
func ValidLocale(tag string) bool {
	parts := strings.Split(tag, "-")
	if len(parts[0]) < 2 || len(parts[0]) > 3 {
		return false
	}
	for i, p := range parts {
		if len(p) < 2 || len(p) > 8 {
			return false
		}
		for _, r := range p {
			letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
			if !letter && (i == 0 || r < '0' || r > '9') {
				return false
			}
		}
	}
	return true
}

// DefaultSettings are the settings of a fresh sales repository.
func DefaultSettings() Settings {
	return Settings{
		StaleDays:             14,
		ConnectAfterTouches:   3,
		ConnectAfterReactions: 1,
		BatchSize:             0,
		ResearchCycleDays:     7,
		OfferWindowDays:       14,
		EventLookaheadDays:    30,
		ResearchRules:         DefaultResearchRules,
		Currency:              "USD",
		Locale:                DefaultLocale,
		WeekStart:             WeekMonday,
		FX:                    map[string]float64{"EUR": 1.08, "GBP": 1.27, "CHF": 1.12},
		Pipedrive:             PipedriveSettings{DealTitleSuffix: "Cozystack", Targets: DefaultPipedriveTargets()},
		WeeklyTargets:         WeeklyTargets{Touches: 60, Connections: 5, GuestInvites: 2, Offers: 3, Meetings: 1},
		PeoplePerCompany:      4,
		SnoozeReturnsPerDay:   DefaultSnoozeReturnsPerDay,
		PeopleBatchSize:       DefaultPeopleBatchSize,
		WarmPerDay:            DefaultWarmPerDay,
		Mail:                  MailDefaults(),
		Enrichment:            EnrichmentSettings{MonthlyCredits: 500},
		Campaigns:             DefaultCampaignSettings(),
	}
}

// The days a week may start on (Settings.WeekStart).
const (
	WeekMonday = "monday"
	WeekSunday = "sunday"
)

// Rate is the fx table's rate of a currency into the report currency and
// the day it was set; ok is false without a positive rate.
func (s Settings) Rate(currency string) (rate float64, setOn string, ok bool) {
	rate, ok = s.FX[currency]
	if !ok || !(rate > 0) {
		return 0, "", false
	}
	return rate, s.FXDates[currency], true
}

// Normalized fills the zero values a hand-edited sales.yaml may leave.
func (s Settings) Normalized() Settings {
	d := DefaultSettings()
	if s.StaleDays <= 0 {
		s.StaleDays = d.StaleDays
	}
	if !ValidLocale(s.Locale) {
		s.Locale = d.Locale
	}
	if s.ConnectAfterTouches < 0 {
		s.ConnectAfterTouches = d.ConnectAfterTouches
	}
	if s.ConnectAfterReactions < 0 {
		s.ConnectAfterReactions = d.ConnectAfterReactions
	}
	if s.BatchSize < 0 {
		s.BatchSize = 0
	}
	if s.SnoozeReturnsPerDay < 0 {
		s.SnoozeReturnsPerDay = d.SnoozeReturnsPerDay
	}
	if s.ResearchCycleDays <= 0 {
		s.ResearchCycleDays = d.ResearchCycleDays
	}
	if s.OfferWindowDays <= 0 {
		s.OfferWindowDays = d.OfferWindowDays
	}
	if s.EventLookaheadDays <= 0 {
		s.EventLookaheadDays = d.EventLookaheadDays
	}
	if strings.TrimSpace(s.ResearchRules) == "" {
		s.ResearchRules = d.ResearchRules
	}
	if s.Currency == "" {
		s.Currency = d.Currency
	}
	if s.WeekStart != WeekSunday {
		s.WeekStart = WeekMonday
	}
	if s.Pipedrive.DealTitleSuffix == "" {
		s.Pipedrive.DealTitleSuffix = d.Pipedrive.DealTitleSuffix
	}
	if s.Pipedrive.Targets == nil {
		s.Pipedrive.Targets = d.Pipedrive.Targets
	}
	if s.PeoplePerCompany <= 0 {
		s.PeoplePerCompany = d.PeoplePerCompany
	}
	if s.PeopleBatchSize <= 0 {
		s.PeopleBatchSize = d.PeopleBatchSize
	}
	if s.WarmPerDay <= 0 {
		s.WarmPerDay = d.WarmPerDay
	}
	if s.Mail.DailyCap <= 0 {
		s.Mail.DailyCap = d.Mail.DailyCap
	}
	if s.Mail.RampStart < 0 {
		s.Mail.RampStart = 0
	}
	if s.Mail.RampPerDay < 0 {
		s.Mail.RampPerDay = 0
	}
	if s.Mail.WarmupFloor < 0 || s.Mail.WarmupFloor > 100 {
		s.Mail.WarmupFloor = d.Mail.WarmupFloor
	}
	if s.Enrichment.MonthlyCredits < 0 {
		s.Enrichment.MonthlyCredits = 0
	}
	return s
}

// Dataset is everything the sales repository holds.
type Dataset struct {
	Settings  Settings
	Companies []Company
	People    []Person
	Touches   []Touch
	Signals   []Signal
	Events    []Event
	Content   []Content
	Feedback  []Feedback
	// v3: the sequences and what they need.
	Playbooks []Playbook
	Templates []Template
	Sequences []Sequence
	Drafts    []Draft
	Mailboxes []Mailbox
	Credits   []Credit
	// The CRM: docs/design/crm.md.
	CRM CRMData
}

// ContentKind is what a content piece is.
type ContentKind string

// The content kinds.
var ContentKinds = []ContentKind{"article", "post", "episode", "webinar", "video"}

// ContentChannels are where a piece is published.
var ContentChannels = []string{"habr", "blog", "linkedin", "youtube", "podcast"}

// Content is a piece written or recorded for particular people or
// companies and shared in our own posts, so that it cannot pass them by.
type Content struct {
	ID          string         `yaml:"-" json:"id"`
	Title       string         `yaml:"title" json:"title"`
	Kind        ContentKind    `yaml:"kind" json:"kind"`
	URL         string         `yaml:"url,omitempty" json:"url,omitempty"`
	PublishedAt string         `yaml:"published_at,omitempty" json:"published_at,omitempty"`
	Channel     string         `yaml:"channel,omitempty" json:"channel,omitempty"`
	PersonIDs   []string       `yaml:"person_ids,omitempty" json:"person_ids,omitempty"`
	CompanyIDs  []string       `yaml:"company_ids,omitempty" json:"company_ids,omitempty"`
	Notes       string         `yaml:"notes,omitempty" json:"notes,omitempty"`
	CreatedAt   string         `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	CreatedBy   string         `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	Extra       map[string]any `yaml:",inline" json:"-"`
}

// Targets reports whether the piece was made for a person or a company.
func (c Content) Targets(id string) bool {
	for _, x := range c.PersonIDs {
		if x == id {
			return true
		}
	}
	for _, x := range c.CompanyIDs {
		if x == id {
			return true
		}
	}
	return false
}

// Feedback statuses.
const (
	FeedbackOpen    = "open"
	FeedbackDone    = "done"
	FeedbackWontfix = "wontfix"
)

// FeedbackReply is one answer in a feedback thread.
type FeedbackReply struct {
	By   string `yaml:"by" json:"by"`
	At   string `yaml:"at" json:"at"`
	Text string `yaml:"text" json:"text"`
}

// Feedback is a comment of the sales team on one element of the
// interface: the element's id (its nearest data-fb anchor, or "page", and
// a short CSS path below it), the screen it was on, the label it showed and
// the text selected on it, if any. No screenshot is taken.
type Feedback struct {
	ID      string `yaml:"-" json:"id"`
	Element string `yaml:"element" json:"element"`
	Route   string `yaml:"route" json:"route"`
	Label   string `yaml:"label,omitempty" json:"label,omitempty"`
	// Quote is the text selected on screen (up to 300 characters).
	Quote   string          `yaml:"quote,omitempty" json:"quote,omitempty"`
	Text    string          `yaml:"text" json:"text"`
	Author  string          `yaml:"author" json:"author"`
	At      string          `yaml:"at" json:"at"`
	Status  string          `yaml:"status" json:"status"`
	Replies []FeedbackReply `yaml:"replies,omitempty" json:"replies"`
	Extra   map[string]any  `yaml:",inline" json:"-"`
}

// K8sBlogSettings are what a Kubernetes blog submission takes from the
// owner rather than from the article: the authors' line, the Git identity
// of the commit (the name and email of the CNCF CLA), and the products the
// author is tied to, which the checks point out in the text.
type K8sBlogSettings struct {
	Authors []K8sBlogAuthor `yaml:"authors,omitempty" json:"authors"`
	// GitName and GitEmail sign the commit; CLAEmail is the email of the
	// CNCF CLA signature, which GitEmail must match.
	GitName  string `yaml:"git_name,omitempty" json:"git_name"`
	GitEmail string `yaml:"git_email,omitempty" json:"git_email"`
	CLAEmail string `yaml:"cla_email,omitempty" json:"cla_email"`
	// Products are the products and companies the author is tied to.
	Products []string `yaml:"products,omitempty" json:"products"`
	// Fork is owner/name of the fork of kubernetes/website; empty is the
	// connected account's login with "website".
	Fork string `yaml:"fork,omitempty" json:"fork"`
}

// K8sBlogAuthor is one author of a Kubernetes blog post.
type K8sBlogAuthor struct {
	Name        string `yaml:"name" json:"name"`
	GitHub      string `yaml:"github,omitempty" json:"github"`
	Affiliation string `yaml:"affiliation" json:"affiliation"`
}
