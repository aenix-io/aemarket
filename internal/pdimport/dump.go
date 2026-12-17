// Package pdimport moves the CRM out of Pipedrive: it reads a dump made from
// the Pipedrive API (Load), maps it onto aemarket's records against what the
// data repository already holds (Plan, pure and idempotent by Pipedrive
// ids), and makes such a dump (Dumper). It never writes to the store itself:
// the plan is applied by a writer the command line hands it to. Design:
// docs/design/crm.md, "Migration from Pipedrive".
package pdimport

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The dump's layout: one JSON array per object kind, the messages of each
// mail thread in mail/<thread-id>.json, the bytes of each file in
// blobs/<file-id>.
const (
	FileUsers          = "users.json"
	FilePipelines      = "pipelines.json"
	FileStages         = "stages.json"
	FileDealFields     = "dealFields.json"
	FilePersonFields   = "personFields.json"
	FileOrgFields      = "organizationFields.json"
	FileActivityFields = "activityFields.json"
	FileActivityTypes  = "activityTypes.json"
	FileCurrencies     = "currencies.json"
	FileLeadLabels     = "leadLabels.json"
	FileLeadSources    = "leadSources.json"
	FileFilters        = "filters.json"
	FileDeals          = "deals.json"
	FileDealsWon       = "deals_won.json"
	FileDealsLost      = "deals_lost.json"
	FilePersons        = "persons.json"
	FileOrgs           = "organizations.json"
	FileActivities     = "activities.json"
	FileNotes          = "notes.json"
	FileLeads          = "leads.json"
	FileFiles          = "files.json"
	FileMailThreads    = "mailThreads.json"
	DirMail            = "mail"
	DirBlobs           = "blobs"
)

// Int is a Pipedrive number that may come as a number, a numeric string,
// a boolean or null; zero is "none".
type Int int

// UnmarshalJSON reads any of the forms.
func (n *Int) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(bytes.TrimSpace(b)), `"`)
	switch s {
	case "", "null", "false":
		*n = 0
		return nil
	case "true":
		*n = 1
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("not a number: %s", b)
	}
	*n = Int(f)
	return nil
}

// Str is a Pipedrive string that may come as null or a number.
type Str string

// UnmarshalJSON reads any of the forms.
func (s *Str) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if string(b) == "null" {
		*s = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = Str(v)
		return nil
	}
	*s = Str(b)
	return nil
}

// User is a Pipedrive user (v1).
type User struct {
	ID    Int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// PDPipeline is a pipeline (v1).
type PDPipeline struct {
	ID              Int    `json:"id"`
	Name            string `json:"name"`
	OrderNr         Int    `json:"order_nr"`
	Active          bool   `json:"active"`
	DealProbability bool   `json:"deal_probability"`
}

// PDStage is a stage (v1).
type PDStage struct {
	ID              Int    `json:"id"`
	Name            string `json:"name"`
	OrderNr         Int    `json:"order_nr"`
	PipelineID      Int    `json:"pipeline_id"`
	DealProbability Int    `json:"deal_probability"`
	RottenFlag      bool   `json:"rotten_flag"`
	RottenDays      Int    `json:"rotten_days"`
	ActiveFlag      bool   `json:"active_flag"`
	AddTime         string `json:"add_time"`
}

// PDOption is one choice of an enum or set field.
type PDOption struct {
	ID    Str    `json:"id"` // a number, or a word for built-in fields`
	Label string `json:"label"`
	Color string `json:"color"`
}

// PDField is a field definition of deals, persons or organizations (v1).
type PDField struct {
	ID         Int        `json:"id"`
	Key        string     `json:"key"`
	Name       string     `json:"name"`
	FieldType  string     `json:"field_type"`
	Options    []PDOption `json:"options"`
	ActiveFlag *bool      `json:"active_flag"`
	Mandatory  any        `json:"mandatory_flag"`
	AddTime    string     `json:"add_time"`
}

var customKeyRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Custom reports a field the account added (its key is a 40-digit hash).
func (f PDField) Custom() bool { return customKeyRe.MatchString(f.Key) }

// ActivityType is an activity type (v1).
type ActivityType struct {
	ID        Int    `json:"id"`
	KeyString string `json:"key_string"`
	Name      string `json:"name"`
	Custom    bool   `json:"is_custom_flag"`
}

// Currency is a currency (v1).
type Currency struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// LeadLabel is a lead label (v1).
type LeadLabel struct {
	ID   Str    `json:"id"`
	Name string `json:"name"`
}

// LeadSource is a lead source (v1).
type LeadSource struct {
	Name string `json:"name"`
}

// PDDeal is a deal (v2).
type PDDeal struct {
	ID                Int            `json:"id"`
	Title             string         `json:"title"`
	Value             float64        `json:"value"`
	Currency          string         `json:"currency"`
	PersonID          Int            `json:"person_id"`
	OrgID             Int            `json:"org_id"`
	PipelineID        Int            `json:"pipeline_id"`
	StageID           Int            `json:"stage_id"`
	Status            string         `json:"status"`
	Probability       *float64       `json:"probability"`
	LostReason        Str            `json:"lost_reason"`
	OwnerID           Int            `json:"owner_id"`
	CreatorUserID     Int            `json:"creator_user_id"`
	AddTime           string         `json:"add_time"`
	UpdateTime        string         `json:"update_time"`
	StageChangeTime   Str            `json:"stage_change_time"`
	WonTime           Str            `json:"won_time"`
	LostTime          Str            `json:"lost_time"`
	CloseTime         Str            `json:"close_time"`
	ExpectedCloseDate Str            `json:"expected_close_date"`
	LabelIDs          []Int          `json:"label_ids"`
	Origin            Str            `json:"origin"`
	OriginID          Str            `json:"origin_id"`
	Channel           Int            `json:"channel"`
	ChannelID         Str            `json:"channel_id"`
	IsDeleted         bool           `json:"is_deleted"`
	CustomFields      map[string]any `json:"custom_fields"`
}

// PDEmail is one address or phone of a person.
type PDEmail struct {
	Label   string `json:"label"`
	Value   string `json:"value"`
	Primary bool   `json:"primary"`
}

// PDPerson is a person (v2).
type PDPerson struct {
	ID           Int            `json:"id"`
	Name         string         `json:"name"`
	FirstName    string         `json:"first_name"`
	LastName     string         `json:"last_name"`
	OrgID        Int            `json:"org_id"`
	OwnerID      Int            `json:"owner_id"`
	Emails       []PDEmail      `json:"emails"`
	Phones       []PDEmail      `json:"phones"`
	AddTime      string         `json:"add_time"`
	IsDeleted    bool           `json:"is_deleted"`
	CustomFields map[string]any `json:"custom_fields"`
}

// PDOrg is an organization (v2).
type PDOrg struct {
	ID            Int             `json:"id"`
	Name          string          `json:"name"`
	Website       Str             `json:"website"`
	LinkedIn      Str             `json:"linkedin"`
	Industry      Str             `json:"industry"`
	EmployeeCount Int             `json:"employee_count"`
	Address       json.RawMessage `json:"address"`
	OwnerID       Int             `json:"owner_id"`
	AddTime       string          `json:"add_time"`
	IsDeleted     bool            `json:"is_deleted"`
	CustomFields  map[string]any  `json:"custom_fields"`
}

// Country is the organization's address country, "" without one.
func (o PDOrg) Country() string {
	var a struct {
		Country Str `json:"country"`
	}
	if len(o.Address) == 0 || json.Unmarshal(o.Address, &a) != nil {
		return ""
	}
	return strings.TrimSpace(string(a.Country))
}

// PDParticipant is a person on an activity.
type PDParticipant struct {
	PersonID Int  `json:"person_id"`
	Primary  bool `json:"primary"`
}

// PDActivity is an activity (v2).
type PDActivity struct {
	ID               Int             `json:"id"`
	Subject          string          `json:"subject"`
	Type             string          `json:"type"`
	OwnerID          Int             `json:"owner_id"`
	DealID           Int             `json:"deal_id"`
	LeadID           Str             `json:"lead_id"`
	PersonID         Int             `json:"person_id"`
	OrgID            Int             `json:"org_id"`
	DueDate          Str             `json:"due_date"`
	DueTime          Str             `json:"due_time"`
	Duration         Str             `json:"duration"`
	Done             bool            `json:"done"`
	MarkedAsDoneTime Str             `json:"marked_as_done_time"`
	Location         json.RawMessage `json:"location"`
	Participants     []PDParticipant `json:"participants"`
	Note             Str             `json:"note"`
	// Outcome and Priority are option ids of the activity fields.
	Outcome    Str    `json:"outcome"`
	Priority   Str    `json:"priority"`
	AddTime    string `json:"add_time"`
	UpdateTime string `json:"update_time"`
	IsDeleted  bool   `json:"is_deleted"`
}

// Place is the activity's location as text: v2 gives an object, older
// payloads a string.
func (a PDActivity) Place() string {
	if len(a.Location) == 0 {
		return ""
	}
	var s Str
	if json.Unmarshal(a.Location, &s) == nil && !strings.HasPrefix(string(s), "{") {
		return strings.TrimSpace(string(s))
	}
	var o struct {
		Value            Str `json:"value"`
		FormattedAddress Str `json:"formatted_address"`
	}
	if json.Unmarshal(a.Location, &o) == nil {
		if o.Value != "" {
			return strings.TrimSpace(string(o.Value))
		}
		return strings.TrimSpace(string(o.FormattedAddress))
	}
	return ""
}

// PDNote is a note (v1).
type PDNote struct {
	ID             Int    `json:"id"`
	Content        string `json:"content"`
	UserID         Int    `json:"user_id"`
	DealID         Int    `json:"deal_id"`
	PersonID       Int    `json:"person_id"`
	OrgID          Int    `json:"org_id"`
	LeadID         Str    `json:"lead_id"`
	AddTime        string `json:"add_time"`
	UpdateTime     string `json:"update_time"`
	ActiveFlag     *bool  `json:"active_flag"`
	PinnedToDeal   bool   `json:"pinned_to_deal_flag"`
	PinnedToPerson bool   `json:"pinned_to_person_flag"`
	PinnedToOrg    bool   `json:"pinned_to_organization_flag"`
	PinnedToLead   bool   `json:"pinned_to_lead_flag"`
}

// PDLeadValue is a lead's value.
type PDLeadValue struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// PDLead is a lead (v1); its custom fields come as top-level keys.
type PDLead struct {
	ID                Str          `json:"id"`
	Title             string       `json:"title"`
	OwnerID           Int          `json:"owner_id"`
	LabelIDs          []Str        `json:"label_ids"`
	Value             *PDLeadValue `json:"value"`
	ExpectedCloseDate Str          `json:"expected_close_date"`
	PersonID          Int          `json:"person_id"`
	OrganizationID    Int          `json:"organization_id"`
	IsArchived        bool         `json:"is_archived"`
	ArchiveTime       Str          `json:"archive_time"`
	SourceName        Str          `json:"source_name"`
	Origin            Str          `json:"origin"`
	ChannelID         Str          `json:"channel_id"`
	DealID            Int          `json:"deal_id"`
	AddTime           string       `json:"add_time"`
	UpdateTime        string       `json:"update_time"`
	// CustomFields are the hash-keyed top-level values.
	CustomFields map[string]any `json:"-"`
}

// UnmarshalJSON reads the lead and gathers its custom fields.
func (l *PDLead) UnmarshalJSON(b []byte) error {
	type plain PDLead
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	var all map[string]any
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	for k, v := range all {
		if customKeyRe.MatchString(k) {
			if p.CustomFields == nil {
				p.CustomFields = map[string]any{}
			}
			p.CustomFields[k] = v
		}
	}
	*l = PDLead(p)
	return nil
}

// PDFile is a file (v1).
type PDFile struct {
	ID            Int    `json:"id"`
	UserID        Int    `json:"user_id"`
	Name          string `json:"name"`
	FileName      string `json:"file_name"`
	FileSize      Int    `json:"file_size"`
	FileType      Str    `json:"file_type"`
	ActiveFlag    *bool  `json:"active_flag"`
	InlineFlag    bool   `json:"inline_flag"`
	DealID        Int    `json:"deal_id"`
	LeadID        Str    `json:"lead_id"`
	PersonID      Int    `json:"person_id"`
	OrgID         Int    `json:"org_id"`
	MailMessageID Int    `json:"mail_message_id"`
	CID           Str    `json:"cid"`
	AddTime       string `json:"add_time"`
}

// PDParty is one address on a mail thread or message.
type PDParty struct {
	EmailAddress         string `json:"email_address"`
	Name                 Str    `json:"name"`
	LinkedPersonID       Int    `json:"linked_person_id"`
	LinkedOrganizationID Int    `json:"linked_organization_id"`
}

// PDParties are a thread's addresses by role.
type PDParties struct {
	From []PDParty `json:"from"`
	To   []PDParty `json:"to"`
	Cc   []PDParty `json:"cc"`
	Bcc  []PDParty `json:"bcc"`
}

// PDMailThread is a mail thread (v1).
type PDMailThread struct {
	ID                    Int       `json:"id"`
	Subject               Str       `json:"subject"`
	Parties               PDParties `json:"parties"`
	Folders               []string  `json:"folders"`
	DealID                Int       `json:"deal_id"`
	LeadID                Str       `json:"lead_id"`
	FirstMessageTimestamp Str       `json:"first_message_timestamp"`
	LastMessageTimestamp  Str       `json:"last_message_timestamp"`
	AddTime               Str       `json:"add_time"`
	DeletedFlag           Int       `json:"deleted_flag"`
	MessageCount          Int       `json:"message_count"`
	// UserID owns the thread in Pipedrive; SharedFlag 1 shows it to the
	// whole team, 0 to its owner alone.
	UserID     Int `json:"user_id"`
	SharedFlag Int `json:"shared_flag"`
}

// PDMailMessage is one message of a thread (v1); Body is the HTML when the
// dump fetched it.
type PDMailMessage struct {
	ID          Int       `json:"id"`
	From        []PDParty `json:"from"`
	To          []PDParty `json:"to"`
	Cc          []PDParty `json:"cc"`
	Bcc         []PDParty `json:"bcc"`
	Subject     Str       `json:"subject"`
	Body        Str       `json:"body"`
	Snippet     Str       `json:"snippet"`
	MessageTime Str       `json:"message_time"`
	SentFlag    Int       `json:"sent_flag"`
	DraftFlag   Int       `json:"draft_flag"`
	DeletedFlag Int       `json:"deleted_flag"`
	ThreadID    Int       `json:"mail_thread_id"`
}

// Blob is one downloaded file's bytes: where they are and their hash.
type Blob struct {
	Path   string
	Size   int64
	SHA256 string
}

// Dump is everything a Pipedrive dump holds that the import uses.
type Dump struct {
	Dir          string
	Users        []User
	Pipelines    []PDPipeline
	Stages       []PDStage
	DealFields   []PDField
	PersonFields []PDField
	OrgFields    []PDField
	// ActivityFields name the options of an activity's outcome and
	// priority; a dump made before they were fetched has none.
	ActivityFields []PDField
	ActivityTypes  []ActivityType
	Currencies     []Currency
	LeadLabels     []LeadLabel
	LeadSources    []LeadSource
	Filters        []json.RawMessage
	// Deals are deals.json, deals_won.json and deals_lost.json merged by
	// id, in id order.
	Deals       []PDDeal
	Persons     []PDPerson
	Orgs        []PDOrg
	Activities  []PDActivity
	Notes       []PDNote
	Leads       []PDLead
	Files       []PDFile
	MailThreads []PDMailThread
	// Mail are the messages by thread id; a thread whose file is missing
	// or unreadable (still downloading) has no entry.
	Mail map[int][]PDMailMessage
	// Blobs are the downloaded files by file id.
	Blobs map[int]Blob
	// Unreadable names the mail files that could not be parsed.
	Unreadable []string
}

// ErrNotADump is a directory without the files of a Pipedrive dump.
var ErrNotADump = errors.New("not a Pipedrive dump: no pipelines.json or deals.json")

// Load reads a dump directory. A missing file is an empty list, so a dump
// still downloading its mail and files can be planned; a file that exists
// but does not parse is an error, except a mail thread's (it may be half
// written), which is reported in Unreadable.
func Load(dir string) (Dump, error) {
	d := Dump{Dir: dir, Mail: map[int][]PDMailMessage{}, Blobs: map[int]Blob{}}
	if !exists(filepath.Join(dir, FilePipelines)) && !exists(filepath.Join(dir, FileDeals)) {
		return d, ErrNotADump
	}
	read := func(name string, v any) error {
		b, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // G304: a file of the operator's own dump
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(b)) == 0 || string(bytes.TrimSpace(b)) == "null" {
			return nil
		}
		if err := json.Unmarshal(b, v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}
	var won, lost []PDDeal
	for _, f := range []struct {
		name string
		v    any
	}{
		{FileUsers, &d.Users}, {FilePipelines, &d.Pipelines}, {FileStages, &d.Stages},
		{FileDealFields, &d.DealFields}, {FilePersonFields, &d.PersonFields}, {FileOrgFields, &d.OrgFields},
		{FileActivityFields, &d.ActivityFields},
		{FileActivityTypes, &d.ActivityTypes}, {FileCurrencies, &d.Currencies}, {FileLeadLabels, &d.LeadLabels},
		{FileLeadSources, &d.LeadSources}, {FileFilters, &d.Filters},
		{FileDeals, &d.Deals}, {FileDealsWon, &won}, {FileDealsLost, &lost},
		{FilePersons, &d.Persons}, {FileOrgs, &d.Orgs}, {FileActivities, &d.Activities},
		{FileNotes, &d.Notes}, {FileLeads, &d.Leads}, {FileFiles, &d.Files}, {FileMailThreads, &d.MailThreads},
	} {
		if err := read(f.name, f.v); err != nil {
			return d, err
		}
	}
	d.Deals = mergeDeals(d.Deals, won, lost)
	for _, t := range d.MailThreads {
		name := filepath.Join(DirMail, strconv.Itoa(int(t.ID))+".json")
		b, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // G304: a file of the operator's own dump
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return d, err
		}
		var msgs []PDMailMessage
		if err := json.Unmarshal(b, &msgs); err != nil {
			d.Unreadable = append(d.Unreadable, name)
			continue
		}
		d.Mail[int(t.ID)] = msgs
	}
	for _, f := range d.Files {
		path := filepath.Join(dir, DirBlobs, strconv.Itoa(int(f.ID)))
		b, err := hashFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return d, err
		}
		d.Blobs[int(f.ID)] = b
	}
	return d, nil
}

// mergeDeals joins the deal lists by id, a later list winning (the
// won and lost lists are fetched by status and are the fresher view).
func mergeDeals(lists ...[]PDDeal) []PDDeal {
	byID := map[Int]PDDeal{}
	for _, l := range lists {
		for _, x := range l {
			byID[x.ID] = x
		}
	}
	out := make([]PDDeal, 0, len(byID))
	for _, x := range byID {
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func exists(path string) bool {
	_, err := os.Stat(filepath.Clean(path))
	return err == nil
}

func hashFile(path string) (Blob, error) {
	f, err := os.Open(path) //nolint:gosec // G304: a file of the operator's own dump
	if err != nil {
		return Blob{}, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return Blob{}, err
	}
	return Blob{Path: path, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}
