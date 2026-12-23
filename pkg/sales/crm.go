package sales

import (
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// The CRM: pipelines and stages, deals and leads, activities, notes, mail,
// files, custom fields with their card layouts, managed lists, forms and
// their submissions. aemarket is account-based: a deal belongs to a company
// and names its people; a deal on a person alone is allowed for individuals.
// Design: docs/design/crm.md.

// StageKind says whether a stage is a working one or closes the deal.
type StageKind string

// The stage kinds.
const (
	StageOpen StageKind = "open"
	StageWon  StageKind = "won"
	StageLost StageKind = "lost"
)

// Stage is one step of a pipeline.
type Stage struct {
	ID          string    `yaml:"id" json:"id"`
	Name        string    `yaml:"name" json:"name"`
	Probability int       `yaml:"probability" json:"probability"`
	RottingDays int       `yaml:"rotting_days,omitempty" json:"rotting_days,omitempty"`
	Kind        StageKind `yaml:"kind,omitempty" json:"kind,omitempty"` // empty: open
	PipedriveID int       `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`

	// KeyFields are the deal fields that matter in this stage (at most
	// MaxKeyFields): the deal card shows them on top while the deal is here.
	KeyFields []string `yaml:"key_fields,omitempty" json:"key_fields,omitempty"`
}

// IsKind reports the stage's kind, empty counting as open.
func (s Stage) IsKind(k StageKind) bool {
	if s.Kind == "" {
		return k == StageOpen
	}
	return s.Kind == k
}

// PipelineKind is what the deals of a pipeline are.
type PipelineKind string

// PipelineCFP marks a pipeline of talk proposals; empty is sales.
const PipelineCFP PipelineKind = "cfp"

// Pipeline is one sales process: its stages in order.
type Pipeline struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	// Kind says what the pipeline holds: sales (empty) or talk proposals
	// (PipelineCFP), which the sales screens leave out (proposals.go).
	Kind        PipelineKind `yaml:"kind,omitempty" json:"kind,omitempty"`
	Order       int          `yaml:"order,omitempty" json:"order,omitempty"`
	Archived    bool         `yaml:"archived,omitempty" json:"archived,omitempty"`
	Stages      []Stage      `yaml:"stages" json:"stages"`
	PipedriveID int          `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	// PipedriveSync is what the Pipedrive import last wrote here.
	PipedriveSync *PipedriveSync `yaml:"pipedrive_sync,omitempty" json:"-"`
}

// PipedriveSync is what the Pipedrive import last wrote to a record: the
// hash of the record as written and the hash of the Pipedrive object it
// was made from. A re-run updates the record only while aemarket's copy
// still hashes to Written, so a change made in aemarket is never
// overwritten; Source tells whether Pipedrive changed the object since.
type PipedriveSync struct {
	Written string `yaml:"written" json:"written"`
	Source  string `yaml:"source,omitempty" json:"source,omitempty"`
}

// Stage finds a stage of the pipeline.
func (p Pipeline) Stage(id string) (Stage, int, bool) {
	for i, s := range p.Stages {
		if s.ID == id {
			return s, i, true
		}
	}
	return Stage{}, -1, false
}

// DealStatus is where a deal is in its life.
type DealStatus string

// The deal statuses. A lead is not qualified yet and stands outside the
// pipelines.
const (
	DealLead DealStatus = "lead"
	DealOpen DealStatus = "open"
	DealWon  DealStatus = "won"
	DealLost DealStatus = "lost"
)

// DealStatuses lists every status.
var DealStatuses = []DealStatus{DealLead, DealOpen, DealWon, DealLost}

// Billing is how a deal's amount is paid.
type Billing string

// The billings.
const (
	BillingOneTime Billing = "one_time"
	BillingMonthly Billing = "monthly"
	BillingAnnual  Billing = "annual"
)

// Forecast is the forecast category of an open deal.
type Forecast string

// The forecast categories.
const (
	ForecastOmitted  Forecast = "omitted"
	ForecastPipeline Forecast = "pipeline"
	ForecastBestCase Forecast = "best_case"
	ForecastCommit   Forecast = "commit"
)

// ForecastFor is the category a probability falls in when the owner set
// none: below 40 pipeline, 40–69 best case, 70 and up commit.
func ForecastFor(probability int) Forecast {
	switch {
	case probability >= 70:
		return ForecastCommit
	case probability >= 40:
		return ForecastBestCase
	default:
		return ForecastPipeline
	}
}

// LineItem is one product on a deal.
type LineItem struct {
	Product     string  `yaml:"product" json:"product"`
	Quantity    float64 `yaml:"quantity" json:"quantity"`
	UnitPrice   float64 `yaml:"unit_price" json:"unit_price"`
	DiscountPct float64 `yaml:"discount_pct,omitempty" json:"discount_pct,omitempty"`
	Billing     Billing `yaml:"billing,omitempty" json:"billing,omitempty"`
}

// Total is the item's value after the discount.
func (li LineItem) Total() float64 {
	return li.Quantity * li.UnitPrice * (1 - li.DiscountPct/100)
}

// UTM is the campaign a lead came from.
type UTM struct {
	Source   string `yaml:"source,omitempty" json:"source,omitempty"`
	Medium   string `yaml:"medium,omitempty" json:"medium,omitempty"`
	Campaign string `yaml:"campaign,omitempty" json:"campaign,omitempty"`
	Content  string `yaml:"content,omitempty" json:"content,omitempty"`
	Term     string `yaml:"term,omitempty" json:"term,omitempty"`
}

// Empty reports a UTM with nothing set.
func (u UTM) Empty() bool { return u == UTM{} }

// ClosedFX is one rate fixed at a deal's close: one unit of the deal's
// currency is Rate units of Report.
type ClosedFX struct {
	Report string  `yaml:"report" json:"report"`
	Rate   float64 `yaml:"rate" json:"rate"`
}

// FixFX fixes or clears a deal's close rate: a won or lost deal without
// one takes today's rate from the settings, a deal opened again loses it.
func FixFX(d *Deal, st Settings) {
	st = st.Normalized()
	if d.Status != DealWon && d.Status != DealLost {
		d.ClosedFX = nil
		return
	}
	if d.ClosedFX != nil {
		return
	}
	if d.Currency == "" || d.Currency == st.Currency {
		d.ClosedFX = &ClosedFX{Report: st.Currency, Rate: 1}
		return
	}
	if rate, ok := st.FX[d.Currency]; ok && rate > 0 {
		d.ClosedFX = &ClosedFX{Report: st.Currency, Rate: rate}
	}
}

// StageEntry is one stage a deal entered.
type StageEntry struct {
	PipelineID string `yaml:"pipeline_id,omitempty" json:"pipeline_id,omitempty"`
	StageID    string `yaml:"stage_id" json:"stage_id"`
	At         string `yaml:"at" json:"at"`
	By         string `yaml:"by,omitempty" json:"by,omitempty"`
}

// Deal is one sales opportunity, or a lead before it is qualified.
type Deal struct {
	ID string `yaml:"-" json:"id"`
	// Version is the blob hash of the record's file (store.Version), set
	// on the answers of the CRM routes; an edit names it to detect a
	// concurrent change. It is not stored.
	Version         string     `yaml:"-" json:"version,omitempty"`
	Title           string     `yaml:"title" json:"title"`
	CompanyID       string     `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	PersonIDs       []string   `yaml:"person_ids,omitempty" json:"person_ids,omitempty"`
	PrimaryPersonID string     `yaml:"primary_person_id,omitempty" json:"primary_person_id,omitempty"`
	PipelineID      string     `yaml:"pipeline_id,omitempty" json:"pipeline_id,omitempty"`
	StageID         string     `yaml:"stage_id,omitempty" json:"stage_id,omitempty"`
	Status          DealStatus `yaml:"status" json:"status"`
	Owner           string     `yaml:"owner,omitempty" json:"owner,omitempty"`
	// Money.
	Amount         float64    `yaml:"amount,omitempty" json:"amount,omitempty"`
	Currency       string     `yaml:"currency,omitempty" json:"currency,omitempty"`
	Items          []LineItem `yaml:"items,omitempty" json:"items,omitempty"`
	Billing        Billing    `yaml:"billing,omitempty" json:"billing,omitempty"`
	ContractMonths int        `yaml:"contract_months,omitempty" json:"contract_months,omitempty"`
	// Probability is the owner's own, 0–100; nil means the stage's.
	Probability   *int     `yaml:"probability,omitempty" json:"probability,omitempty"`
	Forecast      Forecast `yaml:"forecast,omitempty" json:"forecast,omitempty"`
	ExpectedClose string   `yaml:"expected_close,omitempty" json:"expected_close,omitempty"`
	// What kind of deal and where it came from.
	DealType         string   `yaml:"deal_type,omitempty" json:"deal_type,omitempty"`
	Source           string   `yaml:"source,omitempty" json:"source,omitempty"`
	SourceDetail     string   `yaml:"source_detail,omitempty" json:"source_detail,omitempty"`
	FormID           string   `yaml:"form_id,omitempty" json:"form_id,omitempty"`
	SubmissionID     string   `yaml:"submission_id,omitempty" json:"submission_id,omitempty"`
	UTM              UTM      `yaml:"utm,omitempty" json:"utm,omitempty"`
	PartnerCompanyID string   `yaml:"partner_company_id,omitempty" json:"partner_company_id,omitempty"`
	Competitors      []string `yaml:"competitors,omitempty" json:"competitors,omitempty"`
	Labels           []string `yaml:"labels,omitempty" json:"labels,omitempty"`
	// What happens next.
	NextStep   string `yaml:"next_step,omitempty" json:"next_step,omitempty"`
	NextStepAt string `yaml:"next_step_at,omitempty" json:"next_step_at,omitempty"`
	// NextStepRemindedFor is the next_step_at the owner was last reminded
	// of; a new day reminds again.
	NextStepRemindedFor string `yaml:"next_step_reminded_for,omitempty" json:"next_step_reminded_for,omitempty"`
	// The close.
	WonAt string `yaml:"won_at,omitempty" json:"won_at,omitempty"`
	// ClosedFX is the exchange rate fixed when the deal was won or lost,
	// so a closed deal's value in the report currency does not move when
	// the fx table changes later.
	ClosedFX   *ClosedFX `yaml:"closed_fx,omitempty" json:"closed_fx,omitempty"`
	LostAt     string    `yaml:"lost_at,omitempty" json:"lost_at,omitempty"`
	LostReason string    `yaml:"lost_reason,omitempty" json:"lost_reason,omitempty"`
	LostNote   string    `yaml:"lost_note,omitempty" json:"lost_note,omitempty"`
	// StageHistory is every stage entered, oldest first.
	StageHistory []StageEntry `yaml:"stage_history,omitempty" json:"stage_history,omitempty"`
	// Fields are the custom fields' values by key.
	Fields map[string]any `yaml:"fields,omitempty" json:"fields,omitempty"`

	// PersonRoles are the roles of the deal's people in the buying
	// committee, by person id (DealRoles).
	PersonRoles map[string][]string `yaml:"person_roles,omitempty" json:"person_roles,omitempty"`
	// The origin of an imported deal or lead.
	PipedriveID     int            `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	PipedriveLeadID string         `yaml:"pipedrive_lead_id,omitempty" json:"pipedrive_lead_id,omitempty"`
	PipedriveSync   *PipedriveSync `yaml:"pipedrive_sync,omitempty" json:"-"`
	CreatedAt       string         `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	CreatedBy       string         `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	UpdatedAt       string         `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
	Extra           map[string]any `yaml:",inline" json:"-"`
}

// ItemsTotal is the sum of the line items; ok is false without items.
func (d Deal) ItemsTotal() (float64, bool) {
	if len(d.Items) == 0 {
		return 0, false
	}
	t := 0.0
	for _, li := range d.Items {
		t += li.Total()
	}
	return t, true
}

// ActivityKind is what an activity is.
type ActivityKind string

// The activity kinds.
const (
	ActivityTask     ActivityKind = "task"
	ActivityCall     ActivityKind = "call"
	ActivityMeeting  ActivityKind = "meeting"
	ActivityEmail    ActivityKind = "email"
	ActivityDeadline ActivityKind = "deadline"
	ActivityLunch    ActivityKind = "lunch"
)

// ActivityKinds lists every kind.
var ActivityKinds = []ActivityKind{ActivityTask, ActivityCall, ActivityMeeting, ActivityEmail, ActivityDeadline, ActivityLunch}

// Activity is a task, call or meeting: planned, then done.
type Activity struct {
	ID string `yaml:"-" json:"id"`
	// Version is the blob hash of the record's file (store.Version), set
	// on the answers of the CRM routes; an edit names it to detect a
	// concurrent change. It is not stored.
	Version     string       `yaml:"-" json:"version,omitempty"`
	Kind        ActivityKind `yaml:"kind" json:"kind"`
	Subject     string       `yaml:"subject" json:"subject"`
	Due         string       `yaml:"due,omitempty" json:"due,omitempty"` // a day
	DueTime     string       `yaml:"due_time,omitempty" json:"due_time,omitempty"`
	DurationMin int          `yaml:"duration_min,omitempty" json:"duration_min,omitempty"`
	Done        bool         `yaml:"done,omitempty" json:"done,omitempty"`
	DoneAt      string       `yaml:"done_at,omitempty" json:"done_at,omitempty"`
	Owner       string       `yaml:"owner,omitempty" json:"owner,omitempty"`
	DealID      string       `yaml:"deal_id,omitempty" json:"deal_id,omitempty"`
	CompanyID   string       `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	PersonIDs   []string     `yaml:"person_ids,omitempty" json:"person_ids,omitempty"`
	Note        string       `yaml:"note,omitempty" json:"note,omitempty"`
	Location    string       `yaml:"location,omitempty" json:"location,omitempty"`
	// Outcome is how a done call or meeting went and Priority how urgent
	// the activity is, as Pipedrive names them.
	Outcome  string `yaml:"outcome,omitempty" json:"outcome,omitempty"`
	Priority string `yaml:"priority,omitempty" json:"priority,omitempty"`
	// RemindAt is when the owner is reminded (RFC 3339); by default the
	// morning of Due in the server's zone. RemindedAt is when the reminder
	// was seen or mailed.
	RemindAt   string `yaml:"remind_at,omitempty" json:"remind_at,omitempty"`
	RemindedAt string `yaml:"reminded_at,omitempty" json:"reminded_at,omitempty"`
	// TouchIDs are the met touches completing the activity logged, undone
	// when it is reopened.
	TouchIDs      []string       `yaml:"touch_ids,omitempty" json:"touch_ids,omitempty"`
	PipedriveID   int            `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	PipedriveSync *PipedriveSync `yaml:"pipedrive_sync,omitempty" json:"-"`
	CreatedAt     string         `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	CreatedBy     string         `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	UpdatedAt     string         `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
	Extra         map[string]any `yaml:",inline" json:"-"`
}

// Note is a note on a deal, a company or a person; the body is Markdown.
type Note struct {
	ID string `yaml:"-" json:"id"`
	// Version is the blob hash of the record's file (store.Version), set
	// on the answers of the CRM routes; an edit names it to detect a
	// concurrent change. It is not stored.
	Version   string   `yaml:"-" json:"version,omitempty"`
	Body      string   `yaml:"body" json:"body"`
	By        string   `yaml:"by,omitempty" json:"by,omitempty"`
	At        string   `yaml:"at" json:"at"`
	Pinned    bool     `yaml:"pinned,omitempty" json:"pinned,omitempty"`
	DealID    string   `yaml:"deal_id,omitempty" json:"deal_id,omitempty"`
	CompanyID string   `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	PersonIDs []string `yaml:"person_ids,omitempty" json:"person_ids,omitempty"`
	// UpdatedAt is when the note was last edited, when it was.
	UpdatedAt     string         `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
	PipedriveID   int            `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	PipedriveSync *PipedriveSync `yaml:"pipedrive_sync,omitempty" json:"-"`
	Extra         map[string]any `yaml:",inline" json:"-"`
}

// MailMessage is one message of a thread.
type MailMessage struct {
	From        string   `yaml:"from" json:"from"`
	To          []string `yaml:"to,omitempty" json:"to,omitempty"`
	Cc          []string `yaml:"cc,omitempty" json:"cc,omitempty"`
	Bcc         []string `yaml:"bcc,omitempty" json:"bcc,omitempty"`
	At          string   `yaml:"at" json:"at"`
	Subject     string   `yaml:"subject,omitempty" json:"subject,omitempty"`
	BodyHTML    string   `yaml:"body_html,omitempty" json:"body_html,omitempty"`
	BodyText    string   `yaml:"body_text,omitempty" json:"body_text,omitempty"`
	FileIDs     []string `yaml:"file_ids,omitempty" json:"file_ids,omitempty"`
	Sent        bool     `yaml:"sent,omitempty" json:"sent,omitempty"` // ours, not theirs
	PipedriveID int      `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	// GmailID is the message's id in the mailbox it was synced from or
	// sent through; MessageID its Message-ID header, for replies.
	GmailID   string `yaml:"gmail_id,omitempty" json:"gmail_id,omitempty"`
	MessageID string `yaml:"message_id,omitempty" json:"message_id,omitempty"`
}

// MailThread is one conversation by mail, linked to the records it is about.
type MailThread struct {
	ID           string        `yaml:"-" json:"id"`
	Subject      string        `yaml:"subject" json:"subject"`
	Participants []string      `yaml:"participants,omitempty" json:"participants,omitempty"`
	DealID       string        `yaml:"deal_id,omitempty" json:"deal_id,omitempty"`
	CompanyID    string        `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	PersonIDs    []string      `yaml:"person_ids,omitempty" json:"person_ids,omitempty"`
	At           string        `yaml:"at" json:"at"` // the latest message
	Messages     []MailMessage `yaml:"messages" json:"messages"`
	PipedriveID  int           `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	// MergedIDs are the ids of the threads merged into this one, so that
	// their addresses still work; PipedriveIDs the Pipedrive ids of the
	// second and later ones (mail_merge.go).
	MergedIDs    []string `yaml:"merged_ids,omitempty" json:"merged_ids,omitempty"`
	PipedriveIDs []int    `yaml:"pipedrive_ids,omitempty" json:"-"`
	// DealPicked: a user chose the thread's deal, or that it has none.
	DealPicked bool `yaml:"deal_picked,omitempty" json:"-"`
	// PipedriveSync is what the Pipedrive import last wrote here.
	PipedriveSync *PipedriveSync `yaml:"pipedrive_sync,omitempty" json:"-"`
	// MailboxID and GmailThreadID name the mailbox the thread lives in and
	// its thread there; a reply goes from that mailbox.
	MailboxID     string `yaml:"mailbox_id,omitempty" json:"mailbox_id,omitempty"`
	GmailThreadID string `yaml:"gmail_thread_id,omitempty" json:"gmail_thread_id,omitempty"`
	// Owner is the login whose correspondence it is (the mailbox's owner,
	// or the Pipedrive user who owned it); empty on a thread of a mailbox
	// takes the mailbox's owner (ThreadOwner). Shared opens the thread to
	// the whole team; without it only its owner and admins read it
	// (ThreadVisible).
	Owner  string `yaml:"owner,omitempty" json:"owner,omitempty"`
	Shared bool   `yaml:"shared,omitempty" json:"shared"`
	// Private marks a thread shown to someone who may not read it: only
	// its owner, its date and the records it is on are left
	// (RedactThread). Never stored.
	Private bool           `yaml:"-" json:"private,omitempty"`
	Extra   map[string]any `yaml:",inline" json:"-"`
}

// File is one file's metadata; the bytes live in the blob store by SHA256.
type File struct {
	ID          string   `yaml:"-" json:"id"`
	Name        string   `yaml:"name" json:"name"`
	Size        int64    `yaml:"size" json:"size"`
	Type        string   `yaml:"type,omitempty" json:"type,omitempty"` // MIME type
	SHA256      string   `yaml:"sha256" json:"sha256"`
	Inline      bool     `yaml:"inline,omitempty" json:"inline,omitempty"` // an image inside a mail body
	By          string   `yaml:"by,omitempty" json:"by,omitempty"`
	At          string   `yaml:"at" json:"at"`
	DealID      string   `yaml:"deal_id,omitempty" json:"deal_id,omitempty"`
	CompanyID   string   `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	PersonIDs   []string `yaml:"person_ids,omitempty" json:"person_ids,omitempty"`
	ThreadID    string   `yaml:"thread_id,omitempty" json:"thread_id,omitempty"`
	PipedriveID int      `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	// MergedIDs and PipedriveIDs are those of the other records of the same
	// bytes that went when their threads were merged (mail_merge.go).
	MergedIDs     []string       `yaml:"merged_ids,omitempty" json:"merged_ids,omitempty"`
	PipedriveIDs  []int          `yaml:"pipedrive_ids,omitempty" json:"-"`
	PipedriveSync *PipedriveSync `yaml:"pipedrive_sync,omitempty" json:"-"`
	Extra         map[string]any `yaml:",inline" json:"-"`
}

// FieldEntity is the kind of record a custom field belongs to.
type FieldEntity string

// The entities with custom fields.
const (
	EntityCompany FieldEntity = "company"
	EntityPerson  FieldEntity = "person"
	EntityDeal    FieldEntity = "deal"
)

// FieldEntities lists them.
var FieldEntities = []FieldEntity{EntityCompany, EntityPerson, EntityDeal}

// FieldType is how a field's value is kept and edited.
type FieldType string

// The field types. Consent and hidden are for forms only.
const (
	FieldText        FieldType = "text"
	FieldTextarea    FieldType = "textarea"
	FieldNumber      FieldType = "number"
	FieldMoney       FieldType = "money"
	FieldPercent     FieldType = "percent"
	FieldDate        FieldType = "date"
	FieldSelect      FieldType = "select"
	FieldMultiselect FieldType = "multiselect"
	FieldCheckbox    FieldType = "checkbox"
	FieldURL         FieldType = "url"
	FieldEmail       FieldType = "email"
	FieldPhone       FieldType = "phone"
	FieldCompany     FieldType = "company"
	FieldPerson      FieldType = "person"
	FieldConsent     FieldType = "consent"
	FieldHidden      FieldType = "hidden"
	// FieldSpeakers is a form-only field: the co-speakers of a talk, each
	// with a name, an email and a bio (CoSpeaker).
	FieldSpeakers FieldType = "speakers"
)

// FieldTypes lists the types of custom fields (not the form-only ones).
var FieldTypes = []FieldType{FieldText, FieldTextarea, FieldNumber, FieldMoney, FieldPercent, FieldDate, FieldSelect,
	FieldMultiselect, FieldCheckbox, FieldURL, FieldEmail, FieldPhone, FieldCompany, FieldPerson}

// Option is one choice of a select.
type Option struct {
	Value string `yaml:"value" json:"value"`
	Label string `yaml:"label" json:"label"`
	Color string `yaml:"color,omitempty" json:"color,omitempty"`
}

// FieldDef defines one custom field.
type FieldDef struct {
	Key          string      `yaml:"key" json:"key"`
	Entity       FieldEntity `yaml:"entity" json:"entity"`
	Label        string      `yaml:"label" json:"label"`
	Type         FieldType   `yaml:"type" json:"type"`
	Options      []Option    `yaml:"options,omitempty" json:"options,omitempty"`
	Required     bool        `yaml:"required,omitempty" json:"required,omitempty"`
	Help         string      `yaml:"help,omitempty" json:"help,omitempty"`
	Archived     bool        `yaml:"archived,omitempty" json:"archived,omitempty"`
	PipedriveKey string      `yaml:"pipedrive_key,omitempty" json:"pipedrive_key,omitempty"`
	CreatedAt    string      `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	CreatedBy    string      `yaml:"created_by,omitempty" json:"created_by,omitempty"`
}

var keyJunk = regexp.MustCompile(`[^a-z0-9]+`)

// translit spells Cyrillic letters and German umlauts in Latin ones, a
// simple GOST-like table, so a Russian or German label still makes a key of
// its own; the soft and hard signs are dropped.
var translit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i",
	'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t",
	'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "",
	'э': "e", 'ю': "yu", 'я': "ya", 'і': "i", 'ї': "yi", 'є': "ye", 'ґ': "g",
	'ä': "ae", 'ö': "oe", 'ü': "ue", 'ß': "ss",
}

// Transliterate spells the Cyrillic letters and German umlauts of a
// lower-cased string in Latin; every other rune is kept.
func Transliterate(s string) string {
	var b strings.Builder
	for _, r := range s {
		if t, ok := translit[r]; ok {
			b.WriteString(t)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// FieldKey makes a stable key from a label: lower case, Cyrillic and
// umlauts transliterated, words joined by underscores, at most 40
// characters; "field" when nothing is left.
func FieldKey(label string) string {
	k := strings.Trim(keyJunk.ReplaceAllString(Transliterate(strings.ToLower(label)), "_"), "_")
	if len(k) > 40 {
		k = strings.TrimRight(k[:40], "_")
	}
	if k == "" {
		k = "field"
	}
	return k
}

// LayoutSection is one titled group of fields on a card, in order.
type LayoutSection struct {
	Title     string   `yaml:"title" json:"title"`
	Collapsed bool     `yaml:"collapsed,omitempty" json:"collapsed,omitempty"`
	Fields    []string `yaml:"fields" json:"fields"`
	Hidden    []string `yaml:"hidden,omitempty" json:"hidden,omitempty"`
}

// Layout is the card of one entity: its sections in order.
type Layout struct {
	Entity   FieldEntity     `yaml:"entity" json:"entity"`
	Sections []LayoutSection `yaml:"sections" json:"sections"`
}

// BuiltinFields are the fields of each entity that are not custom, as a
// layout names them.
var BuiltinFields = map[FieldEntity][]string{
	EntityDeal: {"title", "company_id", "person_ids", "primary_person_id", "pipeline_id", "stage_id", "status", "owner",
		"amount", "currency", "items", "billing", "contract_months", "probability", "forecast", "expected_close",
		"deal_type", "source", "source_detail", "utm", "partner_company_id", "competitors", "labels",
		"next_step", "next_step_at", "won_at", "lost_at", "lost_reason", "lost_note", "created_at"},
	EntityCompany: {"name", "domain", "linkedin", "segment", "tier", "owner", "tags", "industry", "country",
		"employees", "revenue_usd", "notes", "source"},
	EntityPerson: {"name", "title", "company_id", "employer", "role", "seniority", "segment", "tier", "email",
		"linkedin", "location", "owner", "tags", "notes", "source"},
}

// ResolveLayout is the card's order: the stored layout, every field it
// names that still exists, then every builtin and live custom field it
// does not name at the end of the last section, so a new field is never
// invisible. Without a stored layout: the builtins, then the custom fields
// in a section of their own. Pure.
func ResolveLayout(entity FieldEntity, stored *Layout, defs []FieldDef) Layout {
	known := map[string]bool{}
	var order []string
	for _, k := range BuiltinFields[entity] {
		known[k] = true
		order = append(order, k)
	}
	var custom []string
	for _, f := range defs {
		if f.Entity == entity && !f.Archived {
			known[f.Key] = true
			custom = append(custom, f.Key)
		}
	}
	if stored == nil || len(stored.Sections) == 0 {
		out := Layout{Entity: entity, Sections: []LayoutSection{{Title: "Details", Fields: order}}}
		if len(custom) > 0 {
			out.Sections = append(out.Sections, LayoutSection{Title: "More", Fields: custom})
		}
		return out
	}
	out := Layout{Entity: entity}
	placed := map[string]bool{}
	for _, s := range stored.Sections {
		ns := LayoutSection{Title: s.Title, Collapsed: s.Collapsed, Fields: []string{}}
		for _, k := range s.Fields {
			if known[k] && !placed[k] {
				placed[k] = true
				ns.Fields = append(ns.Fields, k)
			}
		}
		for _, k := range s.Hidden {
			if known[k] && !placed[k] {
				placed[k] = true
				ns.Hidden = append(ns.Hidden, k)
			}
		}
		out.Sections = append(out.Sections, ns)
	}
	last := &out.Sections[len(out.Sections)-1]
	for _, k := range append(order, custom...) {
		if !placed[k] {
			placed[k] = true
			last.Fields = append(last.Fields, k)
		}
	}
	return out
}

// Product is one thing we sell, for line items.
type Product struct {
	Name     string  `yaml:"name" json:"name"`
	Price    float64 `yaml:"price,omitempty" json:"price,omitempty"`
	Currency string  `yaml:"currency,omitempty" json:"currency,omitempty"`
	Billing  Billing `yaml:"billing,omitempty" json:"billing,omitempty"`
}

// Lists are the managed values the analytics groups by.
type Lists struct {
	LostReasons []string  `yaml:"lost_reasons" json:"lost_reasons"`
	DealTypes   []string  `yaml:"deal_types" json:"deal_types"`
	Sources     []string  `yaml:"sources" json:"sources"`
	Products    []Product `yaml:"products,omitempty" json:"products"`
}

// DefaultLists are the lists a new repository starts with.
func DefaultLists() Lists {
	return Lists{
		LostReasons: []string{"No response", "Not a fit", "Duplicate", "Test", "Chose a competitor", "No budget",
			"Timing", "Went quiet after the demo", "Partner declined", "Other"},
		DealTypes: []string{"new_business", "expansion", "renewal", "partner", "services", "training", "event"},
		Sources:   []string{"inbound", "outbound", "dream100", "integrator", "partner", "event", "referral", "community", "other"},
		Products:  []Product{},
	}
}

// FormTargetKind is what a submission creates.
type FormTargetKind string

// The targets.
const (
	TargetLead FormTargetKind = "lead"
	TargetDeal FormTargetKind = "deal"
	TargetNone FormTargetKind = "none" // kept as a submission only
)

// FormTarget is where a form's submissions go.
type FormTarget struct {
	Kind          FormTargetKind `yaml:"kind" json:"kind"`
	PipelineID    string         `yaml:"pipeline_id,omitempty" json:"pipeline_id,omitempty"`
	StageID       string         `yaml:"stage_id,omitempty" json:"stage_id,omitempty"`
	Source        string         `yaml:"source,omitempty" json:"source,omitempty"`
	DealType      string         `yaml:"deal_type,omitempty" json:"deal_type,omitempty"`
	TitleTemplate string         `yaml:"title_template,omitempty" json:"title_template,omitempty"` // {company}, {person}, {form}
	Owner         string         `yaml:"owner,omitempty" json:"owner,omitempty"`
	Segment       Segment        `yaml:"segment,omitempty" json:"segment,omitempty"` // for a company or person it creates
}

// FormField is one question of a form.
type FormField struct {
	Key         string    `yaml:"key" json:"key"`
	Label       string    `yaml:"label" json:"label"`
	Type        FieldType `yaml:"type" json:"type"`
	Required    bool      `yaml:"required,omitempty" json:"required,omitempty"`
	Options     []Option  `yaml:"options,omitempty" json:"options,omitempty"`
	Placeholder string    `yaml:"placeholder,omitempty" json:"placeholder,omitempty"`
	Help        string    `yaml:"help,omitempty" json:"help,omitempty"`
	// MapsTo is where the answer goes: person.name, person.first_name,
	// person.last_name, person.email, person.title, person.linkedin,
	// person.phone, company.name, company.website, company.country,
	// deal.title, or deal.<key>, person.<key>, company.<key> of a custom
	// field; empty keeps it on the submission only.
	MapsTo string `yaml:"maps_to,omitempty" json:"maps_to,omitempty"`
	// Default is the value of a hidden field.
	Default string `yaml:"default,omitempty" json:"default,omitempty"`
}

// Form is one form of our sites or of an event.
type Form struct {
	ID             string      `yaml:"-" json:"id"`
	Slug           string      `yaml:"slug" json:"slug"`
	Title          string      `yaml:"title" json:"title"`
	Description    string      `yaml:"description,omitempty" json:"description,omitempty"`
	Language       string      `yaml:"language,omitempty" json:"language,omitempty"`
	Fields         []FormField `yaml:"fields" json:"fields"`
	SubmitLabel    string      `yaml:"submit_label,omitempty" json:"submit_label,omitempty"`
	Target         FormTarget  `yaml:"target" json:"target"`
	RedirectURL    string      `yaml:"redirect_url,omitempty" json:"redirect_url,omitempty"`
	ThankYou       string      `yaml:"thank_you,omitempty" json:"thank_you,omitempty"`
	Notify         []string    `yaml:"notify,omitempty" json:"notify,omitempty"`
	AllowedOrigins []string    `yaml:"allowed_origins,omitempty" json:"allowed_origins,omitempty"`
	Active         bool        `yaml:"active" json:"active"`
	// Review switches on the program committee's scores (a CFP).
	Review bool `yaml:"review,omitempty" json:"review,omitempty"`
	// SourcePipelineID is a pipeline whose new deals become submissions of
	// this form by themselves: talk proposals that still arrive through
	// Pipedrive (proposals.go). SourceKnown are the deals of the pipeline
	// that are not new: those it held when it was named here, and those
	// already brought in; they come in only when someone asks for them.
	SourcePipelineID string   `yaml:"source_pipeline_id,omitempty" json:"source_pipeline_id,omitempty"`
	SourceKnown      []string `yaml:"source_known,omitempty" json:"-"`
	// Reviewers are the users (their ids in the access policy) of the
	// reviewer role who score this form's submissions; a reviewer sees
	// nothing else of the CRM.
	Reviewers []string `yaml:"reviewers,omitempty" json:"reviewers,omitempty"`
	// Marketing marks a form whose consent checkbox is consent to
	// marketing mail (a newsletter sign-up); otherwise only a consent field
	// keyed marketing_consent is (ConsentFromSubmission).
	Marketing bool `yaml:"marketing,omitempty" json:"marketing,omitempty"`
	// DoubleOptIn makes a marketing consent count only after the person
	// opens the confirmation link mailed to them; unset is on.
	DoubleOptIn *bool `yaml:"double_opt_in,omitempty" json:"double_opt_in"`
	// Deadline closes the form (RFC 3339, a call for papers states it in
	// AoE, UTC-12): after it the form shows ClosedMessage and takes no
	// submissions. Until it, every submission gets a private edit link.
	Deadline      string `yaml:"deadline,omitempty" json:"deadline,omitempty"`
	ClosedMessage string `yaml:"closed_message,omitempty" json:"closed_message,omitempty"`
	// ReviewClosedAt locks the committee's scores and lets the admins see
	// the speakers; empty while the review is open.
	ReviewClosedAt string `yaml:"review_closed_at,omitempty" json:"review_closed_at,omitempty"`
	ReviewClosedBy string `yaml:"review_closed_by,omitempty" json:"review_closed_by,omitempty"`
	// DecisionMail are the mails a call for papers sends with its
	// decisions; DefaultDecisionMail fills what is empty.
	DecisionMail *DecisionMail `yaml:"decision_mail,omitempty" json:"decision_mail,omitempty"`
	// Download is what a lead-magnet form hands out: the thank-you shows
	// its files and the visitor is mailed the links (FormMail).
	Download *FormDownload `yaml:"download,omitempty" json:"download,omitempty"`
	// ConfirmationMail is mailed to the sender of every processed
	// submission (a workshop's date and place): {name}, {form},
	// {downloads} and {<field key>} (an answer or a hidden field's value)
	// are filled in. Empty with a Download, the standard download mail
	// in the form's language goes.
	ConfirmationMail *MailText `yaml:"confirmation_mail,omitempty" json:"confirmation_mail,omitempty"`
	// ReplyTo is where the answers to the form's mails (the confirmation,
	// the download, the decisions) go; empty is whoever they are sent from.
	ReplyTo string `yaml:"reply_to,omitempty" json:"reply_to,omitempty"`
	// PrivacyURL is the privacy notice the form links under its button.
	PrivacyURL  string         `yaml:"privacy_url,omitempty" json:"privacy_url,omitempty"`
	PipedriveID string         `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	CreatedAt   string         `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	CreatedBy   string         `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	Extra       map[string]any `yaml:",inline" json:"-"`
}

// FormDownload is the resource a lead-magnet form hands out.
type FormDownload struct {
	// Title names the resource in the thank-you and the mail.
	Title string `yaml:"title" json:"title"`
	// Files are the links, each with its label ("PDF", "CSV").
	Files []DownloadFile `yaml:"files" json:"files"`
}

// DownloadFile is one file of a download.
type DownloadFile struct {
	Label string `yaml:"label" json:"label"`
	URL   string `yaml:"url" json:"url"`
}

// MailText is a mail's subject and plain-text body with placeholders.
type MailText struct {
	Subject string `yaml:"subject,omitempty" json:"subject,omitempty"`
	Body    string `yaml:"body,omitempty" json:"body,omitempty"`
}

// DecisionMail are the mails of a call for papers' decisions; {name},
// {talk} and {form} are filled in.
type DecisionMail struct {
	Accept   MailText `yaml:"accept,omitempty" json:"accept"`
	Reject   MailText `yaml:"reject,omitempty" json:"reject"`
	Waitlist MailText `yaml:"waitlist,omitempty" json:"waitlist"`
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// ValidSlug reports a form slug: lower-case letters, digits and dashes.
func ValidSlug(s string) bool { return slugRe.MatchString(s) }

// SubmissionStatus is where a submission is.
type SubmissionStatus string

// The submission statuses.
const (
	SubmissionNew       SubmissionStatus = "new"
	SubmissionProcessed SubmissionStatus = "processed"
	SubmissionSpam      SubmissionStatus = "spam"
	// SubmissionHeld is a submission the guard was unsure of (sent very
	// fast, from a disposable address): kept without creating anything
	// until someone releases it or marks it spam.
	SubmissionHeld SubmissionStatus = "held"
)

// Decision is a call for papers' verdict on a talk.
type Decision string

// The decisions.
const (
	DecisionAccept   Decision = "accepted"
	DecisionReject   Decision = "rejected"
	DecisionWaitlist Decision = "waitlisted"
)

// Valid reports a known decision.
func (d Decision) Valid() bool {
	return d == DecisionAccept || d == DecisionReject || d == DecisionWaitlist
}

// Confirmation is what the speakers of an accepted talk answered.
type Confirmation string

// The confirmations.
const (
	ConfirmationYes Confirmation = "confirmed"
	ConfirmationNo  Confirmation = "declined"
)

// CoSpeaker is one co-speaker of a talk.
type CoSpeaker struct {
	Name  string `yaml:"name" json:"name"`
	Email string `yaml:"email,omitempty" json:"email,omitempty"`
	Bio   string `yaml:"bio,omitempty" json:"bio,omitempty"`
}

// Conflict is a reviewer's conflict of interest with a talk: declared by
// them, or found because their address shares a domain with a speaker's
// (Auto, derived, never stored).
type Conflict struct {
	By     string `yaml:"by" json:"by"`
	Reason string `yaml:"reason,omitempty" json:"reason,omitempty"`
	At     string `yaml:"at,omitempty" json:"at,omitempty"`
	Auto   bool   `yaml:"-" json:"auto,omitempty"`
}

// SubmissionCreated records what processing a submission created, so
// marking it spam can offer to undo exactly that: each record with a
// fingerprint taken when it was written (RecordPrint), which tells whether
// anyone changed it since.
type SubmissionCreated struct {
	Person       bool   `yaml:"person,omitempty" json:"person,omitempty"`
	PersonPrint  string `yaml:"person_print,omitempty" json:"-"`
	Company      bool   `yaml:"company,omitempty" json:"company,omitempty"`
	CompanyPrint string `yaml:"company_print,omitempty" json:"-"`
	Deal         bool   `yaml:"deal,omitempty" json:"deal,omitempty"`
	DealPrint    string `yaml:"deal_print,omitempty" json:"-"`
	TouchID      string `yaml:"touch_id,omitempty" json:"touch_id,omitempty"`
	NoteID       string `yaml:"note_id,omitempty" json:"note_id,omitempty"`
	// CoSpeakers are the people created for the co-speakers.
	CoSpeakers []string `yaml:"co_speakers,omitempty" json:"co_speakers,omitempty"`
	// Options are the options added to custom fields for answers they
	// did not offer, as "entity.key: value".
	Options []string `yaml:"options,omitempty" json:"options,omitempty"`
}

// Review is one program committee member's score of a submission.
type Review struct {
	By      string `yaml:"by" json:"by"`
	Score   int    `yaml:"score" json:"score"` // 1–5; 0 when abstaining
	Comment string `yaml:"comment,omitempty" json:"comment,omitempty"`
	// Abstain is a reviewer who read the talk and gives no score.
	Abstain bool   `yaml:"abstain,omitempty" json:"abstain,omitempty"`
	At      string `yaml:"at" json:"at"`
}

// Submission is one filled-in form. The visitor's IP address and browser
// are not part of it: the spam guard reads the address while it answers
// the request, and the data repository would keep them in its history.
type Submission struct {
	ID        string           `yaml:"-" json:"id"`
	FormID    string           `yaml:"form_id" json:"form_id"`
	At        string           `yaml:"at" json:"at"`
	Answers   map[string]any   `yaml:"answers" json:"answers"`
	UTM       UTM              `yaml:"utm,omitempty" json:"utm,omitempty"`
	Page      string           `yaml:"page,omitempty" json:"page,omitempty"`
	Referrer  string           `yaml:"referrer,omitempty" json:"referrer,omitempty"`
	Status    SubmissionStatus `yaml:"status" json:"status"`
	PersonID  string           `yaml:"person_id,omitempty" json:"person_id,omitempty"`
	CompanyID string           `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	DealID    string           `yaml:"deal_id,omitempty" json:"deal_id,omitempty"`
	// FromDeal marks a submission made of the deal DealID (proposals.go):
	// it created nothing, and its answers are the deal's.
	FromDeal bool     `yaml:"from_deal,omitempty" json:"from_deal,omitempty"`
	Reviews  []Review `yaml:"reviews,omitempty" json:"reviews,omitempty"`
	// Origin is the site that embedded the form; SpamReason why the guard
	// caught a spam submission; Note a remark for whoever reviews it (a
	// captcha that could not be checked).
	Origin     string `yaml:"origin,omitempty" json:"origin,omitempty"`
	SpamReason string `yaml:"spam_reason,omitempty" json:"spam_reason,omitempty"`
	Note       string `yaml:"note,omitempty" json:"note,omitempty"`
	// AppliedAt is when the submission went through processing (the
	// person, company, deal, touch and notification); a held or spam one
	// is processed once, when released.
	AppliedAt string             `yaml:"applied_at,omitempty" json:"applied_at,omitempty"`
	Created   *SubmissionCreated `yaml:"created,omitempty" json:"created,omitempty"`
	// RepeatOf is the earlier submission of the same person to the same
	// form whose open deal this one was added to.
	RepeatOf string `yaml:"repeat_of,omitempty" json:"repeat_of,omitempty"`
	// EditKey is the SHA-256 of the speaker's private edit link token;
	// EditedAt the last edit through it.
	EditKey  string `yaml:"edit_key,omitempty" json:"-"`
	EditedAt string `yaml:"edited_at,omitempty" json:"edited_at,omitempty"`
	// EditToken is the edit link's token, only on the submission Submit
	// returns, never stored.
	EditToken string `yaml:"-" json:"-"`
	// Conflicts are the reviewers who declared a conflict of interest.
	Conflicts []Conflict `yaml:"conflicts,omitempty" json:"conflicts,omitempty"`
	// Decision is the committee's verdict; DecisionSent the verdict whose
	// mail went out (a waitlisted talk promoted later gets a second mail).
	Decision          Decision `yaml:"decision,omitempty" json:"decision,omitempty"`
	DecisionBy        string   `yaml:"decision_by,omitempty" json:"decision_by,omitempty"`
	DecisionAt        string   `yaml:"decision_at,omitempty" json:"decision_at,omitempty"`
	DecisionSent      Decision `yaml:"decision_sent,omitempty" json:"decision_sent,omitempty"`
	DecisionSentAt    string   `yaml:"decision_sent_at,omitempty" json:"decision_sent_at,omitempty"`
	DecisionMailError string   `yaml:"decision_mail_error,omitempty" json:"decision_mail_error,omitempty"`
	// Confirmation is the speakers' answer to an acceptance: confirmed or
	// declined, as an admin recorded it.
	Confirmation   Confirmation `yaml:"confirmation,omitempty" json:"confirmation,omitempty"`
	ConfirmationAt string       `yaml:"confirmation_at,omitempty" json:"confirmation_at,omitempty"`
	ConfirmationBy string       `yaml:"confirmation_by,omitempty" json:"confirmation_by,omitempty"`
	// MailedAt is when the form's mail to the sender (the download or the
	// confirmation, FormMail) went; MailError why it did not.
	MailedAt  string `yaml:"mailed_at,omitempty" json:"mailed_at,omitempty"`
	MailError string `yaml:"mail_error,omitempty" json:"mail_error,omitempty"`
	// MailMarkedBy is who recorded by hand that the mail had gone some other
	// way, on MailedAt (a moment or a day): aemarket sent none itself.
	MailMarkedBy string `yaml:"mail_marked_by,omitempty" json:"mail_marked_by,omitempty"`
	// MailPending marks a mail that is still to go: at once, or at
	// MailNextAt after MailAttempts temporary failures. It waits while the
	// submission is held. MailSendingAt is when it was handed over, recorded
	// before it was: one left without MailedAt was interrupted by a restart
	// and is not sent again, as it may have gone.
	MailPending   bool   `yaml:"mail_pending,omitempty" json:"mail_pending,omitempty"`
	MailAttempts  int    `yaml:"mail_attempts,omitempty" json:"mail_attempts,omitempty"`
	MailNextAt    string `yaml:"mail_next_at,omitempty" json:"mail_next_at,omitempty"`
	MailSendingAt string `yaml:"mail_sending_at,omitempty" json:"-"`
	// MailEditKey is the hash of the edit link in that mail, a link of its
	// own besides the one shown after sending (EditKey).
	MailEditKey string         `yaml:"mail_edit_key,omitempty" json:"-"`
	Extra       map[string]any `yaml:",inline" json:"-"`
}

// UnmarshalYAML reads a submission without the visitor's IP address and
// user agent, which older versions stored: Extra would write them back.
func (s *Submission) UnmarshalYAML(n *yaml.Node) error {
	type plain Submission
	if err := n.Decode((*plain)(s)); err != nil {
		return err
	}
	delete(s.Extra, "ip")
	delete(s.Extra, "user_agent")
	if len(s.Extra) == 0 {
		s.Extra = nil
	}
	return nil
}

// AverageScore is the mean review score, abstentions left out; ok is
// false without a score.
func (s Submission) AverageScore() (float64, bool) {
	t, n := 0, 0
	for _, r := range s.Reviews {
		if !r.Abstain {
			t += r.Score
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return float64(t) / float64(n), true
}

// CRMTarget is the pipeline and stage a company's deal opens in.
type CRMTarget struct {
	PipelineID string `yaml:"pipeline_id" json:"pipeline_id"`
	StageID    string `yaml:"stage_id,omitempty" json:"stage_id,omitempty"`
}

// CRMConfig is crm/pipelines.yaml, crm/fields.yaml, crm/layouts.yaml and
// crm/lists.yaml.
type CRMConfig struct {
	Pipelines []Pipeline `json:"pipelines"`
	Fields    []FieldDef `json:"fields"`
	Layouts   []Layout   `json:"layouts"`
	Lists     Lists      `json:"lists"`
}

// Pipeline finds a pipeline.
func (c CRMConfig) Pipeline(id string) (Pipeline, bool) {
	for _, p := range c.Pipelines {
		if p.ID == id {
			return p, true
		}
	}
	return Pipeline{}, false
}

// CRMData is everything of the CRM a dataset holds.
type CRMData struct {
	Config      CRMConfig
	Deals       []Deal
	Activities  []Activity
	Notes       []Note
	Mail        []MailThread
	Files       []File
	Forms       []Form
	Submissions []Submission
	// Conferences are the company's own events (conference.go).
	Conferences []Conference
	// Campaigns: the newsletter service (campaign.go).
	Campaigns    []Campaign
	Senders      []SenderIdentity
	Suppressions []Suppression
	// MailTemplates are the one-to-one email templates (crm_templates.go).
	MailTemplates []MailTemplate
	// Notifications are the users' in-app notifications (the bell).
	Notifications []Notification
	// MailSync is where the sync of each connected mailbox stands
	// (crm/mailsync.yaml).
	MailSync []MailboxSync
	// Views are the saved views of the record lists (crm/views.yaml).
	Views []SavedView
	// Undo are the reversible changes: deletes (the Trash) and bulk edits
	// (the activity log), undo/<yyyy>/<mm>/<id>.yaml (undo.go).
	Undo []UndoEntry
	// Audit is the audit log of sign-ins and exports (audit.go).
	Audit []AuditEvent
	// Duplicates are the companies and people that may be the same as
	// another record, waiting for a person to merge or dismiss them
	// (crm/duplicates.yaml).
	Duplicates []Duplicate
}

// Duplicate is a record that may be the same as another one: an import
// that was not sure enough to merge them kept both and lists them here
// for a person to decide.
type Duplicate struct {
	// Kind is "company" or "person".
	Kind string `yaml:"kind" json:"kind"`
	// ID is the record kept apart, OfID the record it may duplicate.
	ID     string `yaml:"id" json:"id"`
	OfID   string `yaml:"of_id" json:"of_id"`
	Name   string `yaml:"name,omitempty" json:"name,omitempty"`
	OfName string `yaml:"of_name,omitempty" json:"of_name,omitempty"`
	// Reason is what they share: "email", "domain", "name" or "linkedin";
	// Value is the shared address, domain, name or profile.
	Reason string `yaml:"reason" json:"reason"`
	Value  string `yaml:"value,omitempty" json:"value,omitempty"`
	// Source is what found the pair ("pipedrive") and PipedriveID the
	// Pipedrive record that ID was imported from.
	Source      string `yaml:"source,omitempty" json:"source,omitempty"`
	PipedriveID int    `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	At          string `yaml:"at,omitempty" json:"at,omitempty"`
	// Dismissed is set when a person decided the two are different.
	Dismissed bool `yaml:"dismissed,omitempty" json:"dismissed,omitempty"`
}
