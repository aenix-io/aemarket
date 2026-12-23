package pdimport

import (
	"fmt"
	"html"
	"math"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Options are the import's settings.
type Options struct {
	// UserMap maps Pipedrive user ids to logins; a user it does not name
	// is DefaultOwner.
	UserMap      map[int]string
	DefaultOwner string
	// Actor is stamped as the creator of the companies, people and field
	// definitions the import creates.
	Actor string
	// Now (RFC 3339) stamps a created field definition without a Pipedrive
	// creation time.
	Now string
	// FormFields are the deal fields a live web form fills, by Pipedrive
	// key or label: they are kept even without a value yet.
	FormFields []string
	// Targets name, by company category, the Pipedrive pipeline and stage
	// where "Create deal" opens a deal (settings crm_targets); nil is
	// DefaultTargets. The import writes a category's target only while
	// the settings have none for it.
	Targets map[string]PDTarget
	// Location is the workspace's time zone (AEMARKET_TZ): Pipedrive's
	// due times are UTC and become wall-clock times there. nil is UTC.
	Location *time.Location
	// OwnAddresses and OwnDomains are our own side of the mail (the
	// workspace's mailboxes, the users of the access policy, our
	// domains): they never decide which company or people a thread is
	// about. The Pipedrive users, the mailboxes and the campaign domains
	// of the settings are added by the plan itself.
	OwnAddresses []string
	OwnDomains   []string
	// LastWritten is, by record (HistoryKey), the hash of the record as an
	// earlier import wrote it, read from the repository's history; it
	// stands in for the hash on records an import wrote before records
	// carried one.
	LastWritten map[string]string
}

// PDTarget is a Pipedrive pipeline and one of its stages.
type PDTarget struct {
	Pipeline int
	Stage    int
}

// DefaultTargets are where a category's new deal starts in the Pipedrive
// account the CRM is imported from: Dream 100 at "Meeting scheduled" of
// the Dream 100 pipeline, integrators at "Demo scheduled" of the
// Integrators pipeline.
var DefaultTargets = map[string]PDTarget{
	string(sales.SegmentDream100):   {Pipeline: 17, Stage: 99},
	string(sales.SegmentIntegrator): {Pipeline: 11, Stage: 62},
}

// DefaultOwner is the login the single Pipedrive user maps to.
const DefaultOwner = "tym83"

// FileURL is the address a stored file is served at; inline mail images
// point there.
func FileURL(id string) string { return "/api/files/" + id }

// Kind names of the counts, in report order.
const (
	KindPipelines  = "pipelines"
	KindFields     = "fields"
	KindCompanies  = "companies"
	KindPeople     = "people"
	KindDeals      = "deals"
	KindLeads      = "leads"
	KindActivities = "activities"
	KindNotes      = "notes"
	KindMail       = "mail threads"
	KindFiles      = "files"
)

// Kinds lists the kinds in report order.
var Kinds = []string{KindPipelines, KindFields, KindCompanies, KindPeople, KindDeals, KindLeads, KindActivities,
	KindNotes, KindMail, KindFiles}

// Counts say what the import does with one kind of record.
type Counts struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Skipped   int `json:"skipped"`
	// Kept counts the imported records changed in aemarket since the
	// import last wrote them: they stay as aemarket has them.
	Kept int `json:"kept"`
}

// BlobCopy is one file's bytes to put into the blob store.
type BlobCopy struct {
	FileID      string `json:"file_id"`
	PipedriveID int    `json:"pipedrive_id"`
	Path        string `json:"path"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
}

// Check compares a total of the dump with the same total of the plan.
type Check struct {
	Name string `json:"name"`
	Want string `json:"want"`
	Got  string `json:"got"`
	OK   bool   `json:"ok"`
}

// FieldMapping is one Pipedrive field and where it goes.
type FieldMapping struct {
	Entity       sales.FieldEntity `json:"entity"`
	Label        string            `json:"label"`
	PipedriveKey string            `json:"pipedrive_key"`
	// Key is the custom field's key, or the built-in field it fills
	// ("title", "utm.source").
	Key     string          `json:"key"`
	Type    sales.FieldType `json:"type,omitempty"`
	Builtin bool            `json:"builtin,omitempty"`
	Values  int             `json:"values"`
	// Adopted says an existing definition without a Pipedrive key (a
	// form's seed) was taken over by its key.
	Adopted bool `json:"adopted,omitempty"`
}

// SkippedField is one Pipedrive field left behind and why.
type SkippedField struct {
	Entity sales.FieldEntity `json:"entity"`
	Label  string            `json:"label"`
	Reason string            `json:"reason"`
}

// Report is what the import tells the person running it.
type Report struct {
	CompaniesMatched map[string]int `json:"companies_matched"` // by pipedrive_id, domain, name
	PeopleMatched    map[string]int `json:"people_matched"`    // by pipedrive_id, email, linkedin, name
	Fields           []FieldMapping `json:"fields"`
	SkippedFields    []SkippedField `json:"skipped_fields"`
	UnknownTypes     map[string]int `json:"unknown_field_types,omitempty"`
	// LostReasons counts the deals per managed reason; Unmapped the
	// original texts that fell to Other.
	LostReasons         map[string]int `json:"lost_reasons"`
	UnmappedLostReasons map[string]int `json:"unmapped_lost_reasons"`
	CustomActivityTypes map[string]int `json:"custom_activity_types,omitempty"`
	ThreadsNoMessages   int            `json:"threads_without_messages"`
	UnreadableMail      []string       `json:"unreadable_mail,omitempty"`
	FilesNoBytes        int            `json:"files_without_bytes"`
	InlineImages        int            `json:"inline_images_rewritten"`
	// DraftOnlyThreads are the threads whose every message is an unsent
	// draft or deleted: there is no correspondence to keep.
	DraftOnlyThreads int `json:"draft_only_threads"`
	// Conflicts are the records changed both in aemarket and in Pipedrive
	// since the last import; aemarket's version was kept.
	Conflicts []Conflict `json:"conflicts,omitempty"`
	// Duplicates are the companies and people this run kept apart from a
	// record they may be the same as.
	Duplicates []sales.Duplicate `json:"duplicates,omitempty"`
	Notes      []string          `json:"notes,omitempty"`
}

// Conflict is an imported record changed in aemarket and in Pipedrive.
type Conflict struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	PipedriveID string `json:"pipedrive_id"`
	Name        string `json:"name"`
}

// Result is the plan: the records to write (created and changed ones),
// the blobs to copy, the counts, the checks and the report.
type Result struct {
	Pipelines  []sales.Pipeline   `json:"pipelines"`
	Fields     []sales.FieldDef   `json:"fields"`
	Companies  []sales.Company    `json:"companies"`
	People     []sales.Person     `json:"people"`
	Deals      []sales.Deal       `json:"deals"`
	Activities []sales.Activity   `json:"activities"`
	Notes      []sales.Note       `json:"notes"`
	Mail       []sales.MailThread `json:"mail"`
	Files      []sales.File       `json:"files"`
	// Targets are the crm_targets the settings lack, by category.
	Targets map[string]sales.CRMTarget `json:"targets,omitempty"`
	// Duplicates is the whole list of possible duplicates to store when
	// this run added to it; nil leaves it as it is.
	Duplicates *[]sales.Duplicate `json:"duplicates,omitempty"`
	Blobs      []BlobCopy         `json:"blobs"`
	Counts     map[string]Counts  `json:"counts"`
	Checks     []Check            `json:"checks"`
	Report     Report             `json:"report"`
}

// OK reports whether every check passed.
func (r Result) OK() bool {
	for _, c := range r.Checks {
		if !c.OK {
			return false
		}
	}
	return true
}

// Writes is the number of records the plan writes.
func (r Result) Writes() int {
	return len(r.Pipelines) + len(r.Fields) + len(r.Companies) + len(r.People) + len(r.Deals) + len(r.Activities) +
		len(r.Notes) + len(r.Mail) + len(r.Files) + len(r.Targets) + dupWrites(r.Duplicates)
}

func dupWrites(d *[]sales.Duplicate) int {
	if d == nil {
		return 0
	}
	return 1
}

// fieldInfo is one imported field: its definition and how to read its
// Pipedrive values.
type fieldInfo struct {
	def     sales.FieldDef
	pd      PDField
	options map[string]string // option id → label
}

// planner carries one plan.
type planner struct {
	d    Dump
	ex   sales.Dataset
	o    Options
	res  Result
	rep  *Report
	base time.Time

	pipelineName map[int]string    // Pipedrive pipeline id → name
	stageOf      map[int][2]string // Pipedrive stage id → pipeline id, stage id
	firstStage   map[int][2]string // Pipedrive pipeline id → its first stage

	fields  map[sales.FieldEntity][]*fieldInfo
	builtin map[sales.FieldEntity]map[string]string // Pipedrive key → built-in target
	labels  map[string]string                       // deal label option id → label

	companies []sales.Company
	people    []sales.Person
	origCo    int
	origPe    int
	coByPD    map[int]int
	coByDom   map[string]int
	coByName  map[string]int
	peByPD    map[int]int
	peByEmail map[string][]int // every person with the address, in order
	peByLI    map[string]int
	peByName  map[string]int
	touchedCo map[int]bool
	touchedPe map[int]bool

	orgMap    map[int]string
	personMap map[int]string
	dealMap   map[int]string
	leadMap   map[string]string
	threadMap map[int]string // Pipedrive thread id → thread id
	msgThread map[int]int    // Pipedrive message id → Pipedrive thread id
	msgFiles  map[int][]msgFile

	planned []sales.Deal // every deal the dump maps to, for the checks
	// dealCompany is each deal's company as the data will hold it.
	dealCompany map[string]string

	own        map[string]bool // our own addresses
	ownDomains []string
	testCo     map[string]bool // companies named like test records
	dups       []sales.Duplicate
	actOptions map[string]map[string]string // activity field key → option id → label
	// mailData are the people and companies a thread's addresses are
	// matched against, in id order, so a shared address finds the same
	// record whatever order the repository lists them in.
	mailData sales.Dataset
}

type msgFile struct {
	id       string
	cid      string
	fileName string
}

// Plan maps the dump onto aemarket's records against what the repository
// holds. It is pure and idempotent by Pipedrive ids: a second plan against
// the dataset with the first one's records written plans no writes.
// Companies and people are shared with the outreach, so a match only gets
// its empty fields filled; the CRM records the import made are brought up
// to date with Pipedrive, keeping whatever aemarket added to them.
func Plan(d Dump, existing sales.Dataset, o Options) (Result, error) {
	if o.DefaultOwner == "" {
		o.DefaultOwner = DefaultOwner
	}
	if o.Actor == "" {
		o.Actor = o.DefaultOwner
	}
	if o.Now == "" {
		o.Now = time.Unix(0, 0).UTC().Format(time.RFC3339)
	}
	pl := &planner{
		d: d, ex: existing, o: o,
		res: Result{Counts: map[string]Counts{}, Report: Report{
			CompaniesMatched: map[string]int{}, PeopleMatched: map[string]int{}, LostReasons: map[string]int{},
			UnmappedLostReasons: map[string]int{}, CustomActivityTypes: map[string]int{}, UnknownTypes: map[string]int{},
			UnreadableMail: d.Unreadable,
		}},
		base:         time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		pipelineName: map[int]string{}, stageOf: map[int][2]string{}, firstStage: map[int][2]string{},
		fields: map[sales.FieldEntity][]*fieldInfo{}, builtin: map[sales.FieldEntity]map[string]string{},
		labels: map[string]string{},
		coByPD: map[int]int{}, coByDom: map[string]int{}, coByName: map[string]int{},
		peByPD: map[int]int{}, peByEmail: map[string][]int{}, peByLI: map[string]int{}, peByName: map[string]int{},
		touchedCo: map[int]bool{}, touchedPe: map[int]bool{},
		orgMap: map[int]string{}, personMap: map[int]string{}, dealMap: map[int]string{}, leadMap: map[string]string{},
		threadMap: map[int]string{}, msgThread: map[int]int{}, msgFiles: map[int][]msgFile{},
		dealCompany: map[string]string{}, own: map[string]bool{}, testCo: map[string]bool{},
		actOptions: map[string]map[string]string{},
	}
	pl.rep = &pl.res.Report
	pl.ownSide()
	pl.pipelines()
	pl.targets()
	pl.fieldDefs()
	pl.orgs()
	pl.persons()
	pl.deals()
	pl.leads()
	pl.activities()
	pl.notes()
	pl.threadIDs()
	pl.files()
	pl.mail()
	pl.legalBases()
	pl.finishShared()
	pl.duplicates()
	pl.checks()
	return pl.res, nil
}

// derive mints the deterministic id of an imported record: the moment is
// the record's creation in Pipedrive, so it files where it belongs.
func (pl *planner) derive(at, ns, key string) string {
	t, ok := parseTime(at)
	if !ok {
		t = pl.base
	}
	return gitstore.DeriveID(t, ns, key)
}

func (pl *planner) login(id Int) string {
	if l, ok := pl.o.UserMap[int(id)]; ok && l != "" {
		return l
	}
	return pl.o.DefaultOwner
}

// same compares two records as they would be written.
func same(a, b any) bool {
	x, err1 := yaml.Marshal(a)
	y, err2 := yaml.Marshal(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

func (pl *planner) count(kind string, created, changed bool) {
	c := pl.res.Counts[kind]
	switch {
	case created:
		c.Created++
	case changed:
		c.Updated++
	default:
		c.Unchanged++
	}
	pl.res.Counts[kind] = c
}

// keep counts an imported record left as aemarket has it.
func (pl *planner) keep(kind string) {
	c := pl.res.Counts[kind]
	c.Kept++
	pl.res.Counts[kind] = c
}

func (pl *planner) skip(kind string) {
	c := pl.res.Counts[kind]
	c.Skipped++
	pl.res.Counts[kind] = c
}

func (pl *planner) note(format string, args ...any) {
	pl.rep.Notes = append(pl.rep.Notes, fmt.Sprintf(format, args...))
}

// --- pipelines -------------------------------------------------------

func (pl *planner) pipelines() {
	used := map[Int]bool{}
	for _, x := range pl.d.Deals {
		used[x.StageID] = true
	}
	pipes := append([]PDPipeline(nil), pl.d.Pipelines...)
	sort.SliceStable(pipes, func(i, j int) bool {
		if pipes[i].OrderNr != pipes[j].OrderNr {
			return pipes[i].OrderNr < pipes[j].OrderNr
		}
		return pipes[i].ID < pipes[j].ID
	})
	for _, p := range pipes {
		pl.pipelineName[int(p.ID)] = strings.TrimSpace(p.Name)
		var stages []PDStage
		for _, s := range pl.d.Stages {
			if s.PipelineID == p.ID && (s.ActiveFlag || used[s.ID]) {
				stages = append(stages, s)
			}
		}
		sort.SliceStable(stages, func(i, j int) bool {
			if stages[i].OrderNr != stages[j].OrderNr {
				return stages[i].OrderNr < stages[j].OrderNr
			}
			return stages[i].ID < stages[j].ID
		})
		probs := StageProbabilities(p, stages)
		ladder := DefaultProbabilities(stages)
		var old *sales.Pipeline
		for i := range pl.ex.CRM.Config.Pipelines {
			x := &pl.ex.CRM.Config.Pipelines[i]
			if x.PipedriveID == int(p.ID) || (x.PipedriveID == 0 && x.ID == "pd-"+strconv.Itoa(int(p.ID))) {
				old = x
				break
			}
		}
		np := sales.Pipeline{ID: "pd-" + strconv.Itoa(int(p.ID))}
		oldStage := map[int]sales.Stage{}
		if old != nil {
			np = *old
			np.Stages = nil
			for _, s := range old.Stages {
				if s.PipedriveID != 0 {
					oldStage[s.PipedriveID] = s
				}
			}
		}
		np.Name, np.Order, np.Archived, np.PipedriveID = strings.TrimSpace(p.Name), int(p.OrderNr), !p.Active, int(p.ID)
		for _, s := range stages {
			st := sales.Stage{ID: "pd-" + strconv.Itoa(int(s.ID))}
			if o, ok := oldStage[int(s.ID)]; ok {
				st = o
			}
			_, had := oldStage[int(s.ID)]
			st.Name, st.PipedriveID = strings.TrimSpace(s.Name), int(s.ID)
			switch {
			case probs:
				st.Probability = min(max(int(s.DealProbability), 0), 100)
			case !had:
				st.Probability = ladder[s.ID]
			}
			st.RottingDays = 0
			if s.RottenFlag && s.RottenDays > 0 {
				st.RottingDays = int(s.RottenDays)
			}
			st.Kind = StageKind(s.Name)
			np.Stages = append(np.Stages, st)
			pl.stageOf[int(s.ID)] = [2]string{np.ID, st.ID}
		}
		if old != nil { // stages added in aemarket stay, after Pipedrive's
			for _, s := range old.Stages {
				if s.PipedriveID == 0 {
					np.Stages = append(np.Stages, s)
				}
			}
		}
		if len(np.Stages) > 0 {
			pl.firstStage[int(p.ID)] = [2]string{np.ID, np.Stages[0].ID}
		}
		src := sourceHash(p, stages)
		if old != nil && pl.changedInAemarket("", old.PipedriveSync, pipelineHash(*old)) {
			pl.kept(KindPipelines, old.ID, strconv.Itoa(int(p.ID)), old.Name, old.PipedriveSync, src, pipelineHash(*old) != pipelineHash(np))
			continue
		}
		np.PipedriveSync = stamped(pipelineHash(np), src)
		changed := old == nil || !same(*old, np)
		pl.count(KindPipelines, old == nil, changed)
		if changed {
			pl.res.Pipelines = append(pl.res.Pipelines, np)
		}
	}
}

// targets fills the categories' crm_targets the settings lack with the
// imported pipeline and stage of Options.Targets.
func (pl *planner) targets() {
	want := pl.o.Targets
	if want == nil {
		want = DefaultTargets
	}
	cats := make([]string, 0, len(want))
	for c := range want {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	for _, c := range cats {
		if _, set := pl.ex.Settings.CRMTargets[c]; set {
			continue
		}
		t := want[c]
		at, ok := pl.stageOf[t.Stage]
		if !ok || at[0] != pl.pipelineID(t.Pipeline) {
			pl.note("no target for %s deals: stage %d of pipeline %d is not in the dump", c, t.Stage, t.Pipeline)
			continue
		}
		if pl.res.Targets == nil {
			pl.res.Targets = map[string]sales.CRMTarget{}
		}
		pl.res.Targets[c] = sales.CRMTarget{PipelineID: at[0], StageID: at[1]}
	}
}

// pipelineID is the id the import gives a Pipedrive pipeline.
func (pl *planner) pipelineID(pd int) string {
	for _, p := range pl.ex.CRM.Config.Pipelines {
		if p.PipedriveID == pd {
			return p.ID
		}
	}
	return "pd-" + strconv.Itoa(pd)
}

// --- fields ----------------------------------------------------------

// personBuiltins are the person fields that fill a built-in field, by
// lower-cased label.
var personBuiltins = map[string]string{"job title": "title", "linkedin": "linkedin", "country": "location"}

// utmFields are the deal fields that fill the UTM, by lower-cased label.
var utmFields = map[string]string{"utm source": "utm.source", "utm medium": "utm.medium", "utm campaign": "utm.campaign",
	"utm content": "utm.content", "utm term": "utm.term"}

func (pl *planner) fieldDefs() {
	var dealVals, leadVals, personVals, orgVals []map[string]any
	for _, x := range pl.d.Deals {
		dealVals = append(dealVals, x.CustomFields)
	}
	for _, x := range pl.d.Leads {
		leadVals = append(leadVals, x.CustomFields)
	}
	for _, x := range pl.d.Persons {
		personVals = append(personVals, x.CustomFields)
	}
	for _, x := range pl.d.Orgs {
		orgVals = append(orgVals, x.CustomFields)
	}
	for _, f := range pl.d.DealFields {
		if f.Key == "label" {
			for _, o := range f.Options {
				pl.labels[string(o.ID)] = html.UnescapeString(strings.TrimSpace(o.Label))
			}
		}
	}
	pl.entityFields(sales.EntityDeal, pl.d.DealFields, append(dealVals, leadVals...))
	pl.entityFields(sales.EntityPerson, pl.d.PersonFields, personVals)
	pl.entityFields(sales.EntityCompany, pl.d.OrgFields, orgVals)
	for _, f := range pl.d.ActivityFields {
		if f.Key != "outcome" && f.Key != "priority" {
			continue
		}
		opts := map[string]string{}
		for _, o := range f.Options {
			if l := html.UnescapeString(strings.TrimSpace(o.Label)); l != "" {
				opts[optionKey(string(o.ID))] = l
			}
		}
		pl.actOptions[f.Key] = opts
	}
}

// activityOption is the label of an activity's outcome or priority, the
// Pipedrive option id when the dump has no labels for it.
func (pl *planner) activityOption(key string, id Str) string {
	v := strings.TrimSpace(string(id))
	if v == "" {
		return ""
	}
	if l, ok := pl.actOptions[key][optionKey(v)]; ok {
		return l
	}
	return v
}

func (pl *planner) formField(f PDField, label string) bool {
	for _, x := range pl.o.FormFields {
		x = strings.TrimSpace(x)
		if x == f.Key || strings.EqualFold(x, label) {
			return true
		}
	}
	return false
}

func (pl *planner) entityFields(e sales.FieldEntity, defs []PDField, values []map[string]any) {
	pl.builtin[e] = map[string]string{}
	custom := make([]PDField, 0, len(defs))
	for _, f := range defs {
		if f.Custom() {
			custom = append(custom, f)
		}
	}
	sort.SliceStable(custom, func(i, j int) bool { return custom[i].ID < custom[j].ID })
	for _, f := range custom {
		label := html.UnescapeString(strings.TrimSpace(f.Name))
		n := 0
		for _, v := range values {
			if !emptyValue(v[f.Key]) {
				n++
			}
		}
		low := strings.ToLower(label)
		if e == sales.EntityDeal {
			if t, ok := utmFields[low]; ok {
				pl.builtin[e][f.Key] = t
				pl.rep.Fields = append(pl.rep.Fields, FieldMapping{Entity: e, Label: label, PipedriveKey: f.Key, Key: t, Builtin: true, Values: n})
				continue
			}
		}
		if e == sales.EntityPerson {
			if t, ok := personBuiltins[low]; ok {
				pl.builtin[e][f.Key] = t
				pl.rep.Fields = append(pl.rep.Fields, FieldMapping{Entity: e, Label: label, PipedriveKey: f.Key, Key: t, Builtin: true, Values: n})
				continue
			}
		}
		// A field without a value yet is created all the same (a form or
		// an automation may fill it after the switch), except one its own
		// label calls a leftover.
		if n == 0 && !pl.formField(f, label) && (strings.Contains(low, "safe to delete") || strings.Contains(low, "unused")) {
			pl.rep.SkippedFields = append(pl.rep.SkippedFields, SkippedField{Entity: e, Label: label, Reason: "unused leftover without a value"})
			continue
		}
		pl.addField(e, f, n)
	}
}

// addField plans one field definition: an existing one with the same
// Pipedrive key, else an existing one without a Pipedrive key whose key
// the label makes (a form's seed), else a new one with a key unique within
// the entity.
func (pl *planner) addField(e sales.FieldEntity, f PDField, values int) {
	label := html.UnescapeString(strings.TrimSpace(f.Name))
	ft, ok := FieldType(f.FieldType)
	if !ok {
		pl.rep.UnknownTypes[f.FieldType]++
	}
	var opts []sales.Option
	optLabel := map[string]string{}
	if ft == sales.FieldSelect || ft == sales.FieldMultiselect {
		for _, o := range f.Options {
			l := html.UnescapeString(strings.TrimSpace(o.Label))
			optLabel[string(o.ID)] = l
			opts = append(opts, sales.Option{Value: l, Label: l, Color: o.Color})
		}
	}
	taken := map[string]bool{}
	for _, k := range sales.BuiltinFields[e] {
		taken[k] = true
	}
	var old *sales.FieldDef
	adopted := false
	for i := range pl.ex.CRM.Config.Fields {
		x := &pl.ex.CRM.Config.Fields[i]
		if x.Entity != e {
			continue
		}
		taken[x.Key] = true
		if x.PipedriveKey == f.Key && old == nil {
			old = x
		}
	}
	for _, fi := range pl.fields[e] {
		taken[fi.def.Key] = true
	}
	if old == nil {
		base := sales.FieldKey(label)
		for i := range pl.ex.CRM.Config.Fields {
			x := &pl.ex.CRM.Config.Fields[i]
			if x.Entity == e && x.PipedriveKey == "" && x.Key == base && !pl.claimed(e, x.Key) {
				old, adopted = x, true
				break
			}
		}
	}
	var def sales.FieldDef
	if old != nil {
		def = *old
		def.PipedriveKey = f.Key
		if def.Label == "" {
			def.Label = label
		}
		if def.Type == "" {
			def.Type = ft
		}
		def.Options = mergeOptions(opts, old.Options)
	} else {
		base := sales.FieldKey(label)
		key := base
		for n := 2; taken[key]; n++ {
			key = base + "_" + strconv.Itoa(n)
		}
		created := Stamp(f.AddTime)
		if created == "" {
			created = pl.o.Now
		}
		def = sales.FieldDef{Key: key, Entity: e, Label: label, Type: ft, Options: opts, PipedriveKey: f.Key,
			CreatedAt: created, CreatedBy: pl.o.Actor}
	}
	pl.fields[e] = append(pl.fields[e], &fieldInfo{def: def, pd: f, options: optLabel})
	pl.rep.Fields = append(pl.rep.Fields, FieldMapping{Entity: e, Label: label, PipedriveKey: f.Key, Key: def.Key, Type: def.Type,
		Values: values, Adopted: adopted})
	changed := old == nil || !same(*old, def)
	pl.count(KindFields, old == nil, changed)
	if changed {
		pl.res.Fields = append(pl.res.Fields, def)
	}
}

// claimed reports a key an earlier field of this import already took.
func (pl *planner) claimed(e sales.FieldEntity, key string) bool {
	for _, fi := range pl.fields[e] {
		if fi.def.Key == key {
			return true
		}
	}
	return false
}

// mergeOptions is Pipedrive's options, then the ones aemarket added.
func mergeOptions(pd, old []sales.Option) []sales.Option {
	seen := map[string]bool{}
	out := make([]sales.Option, 0, len(pd)+len(old))
	for _, o := range pd {
		seen[o.Value] = true
		for _, x := range old { // a color set in aemarket wins
			if x.Value == o.Value && x.Color != "" {
				o.Color = x.Color
			}
		}
		out = append(out, o)
	}
	for _, o := range old {
		if !seen[o.Value] {
			out = append(out, o)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func emptyValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		if val, ok := x["value"]; ok {
			return emptyValue(val)
		}
		return len(x) == 0
	}
	return false
}

// value reads one Pipedrive value as the field keeps it; ok is false for
// an empty one.
func (pl *planner) value(fi *fieldInfo, raw any) (any, bool) {
	if emptyValue(raw) {
		return nil, false
	}
	if m, ok := raw.(map[string]any); ok {
		switch {
		case m["formatted_address"] != nil && fi.def.Type == sales.FieldTextarea:
			raw = m["formatted_address"]
		case m["value"] != nil:
			raw = m["value"]
		}
	}
	switch fi.def.Type {
	case sales.FieldSelect:
		if l, ok := fi.options[optionKey(raw)]; ok {
			return l, true
		}
		return strings.TrimSpace(fmt.Sprint(raw)), true
	case sales.FieldMultiselect:
		var ids []any
		switch x := raw.(type) {
		case []any:
			ids = x
		case string:
			for _, p := range strings.Split(x, ",") {
				ids = append(ids, strings.TrimSpace(p))
			}
		default:
			ids = []any{x}
		}
		var out []string
		for _, id := range ids {
			if l, ok := fi.options[optionKey(id)]; ok {
				out = append(out, l)
				continue
			}
			if s := strings.TrimSpace(fmt.Sprint(id)); s != "" {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	case sales.FieldNumber, sales.FieldMoney, sales.FieldPercent:
		if n, ok := number(raw); ok {
			return n, true
		}
		return nil, false
	case sales.FieldDate:
		if s := Day(fmt.Sprint(raw)); s != "" {
			return s, true
		}
		return nil, false
	case sales.FieldCheckbox:
		switch x := raw.(type) {
		case bool:
			return x, true
		default:
			s := strings.ToLower(strings.TrimSpace(fmt.Sprint(x)))
			return s == "true" || s == "1" || s == "yes", true
		}
	case sales.FieldCompany:
		if n, ok := number(raw); ok {
			if id, ok := pl.orgMap[int(n)]; ok {
				return id, true
			}
		}
		return nil, false
	case sales.FieldPerson:
		if n, ok := number(raw); ok {
			if id, ok := pl.personMap[int(n)]; ok {
				return id, true
			}
		}
		return nil, false
	}
	if fi.pd.FieldType == "user" {
		if n, ok := number(raw); ok {
			return pl.login(Int(n)), true
		}
	}
	s := strings.TrimSpace(fmt.Sprint(raw))
	if s == "" {
		return nil, false
	}
	return s, true
}

// optionKey is an option id as the options map keys it.
func optionKey(v any) string {
	if n, ok := number(v); ok && n == math.Trunc(n) {
		return strconv.Itoa(int(n))
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// number reads a JSON number or a numeric string.
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

// customValues reads a record's custom fields of an entity into fields:
// every imported field is set or, when Pipedrive has no value, removed;
// with fill only empty keys are set (a shared record).
func (pl *planner) customValues(e sales.FieldEntity, raw map[string]any, fields map[string]any, fill bool) map[string]any {
	for _, fi := range pl.fields[e] {
		v, ok := pl.value(fi, raw[fi.pd.Key])
		if fill {
			if _, has := fields[fi.def.Key]; has || !ok {
				continue
			}
		}
		if !ok {
			delete(fields, fi.def.Key)
			continue
		}
		if fields == nil {
			fields = map[string]any{}
		}
		fields[fi.def.Key] = v
	}
	if len(fields) == 0 {
		return nil
	}
	return fields
}

// builtinValue is the text a field mapped onto a built-in field holds.
func (pl *planner) builtinValue(e sales.FieldEntity, raw map[string]any, target string) string {
	for k, t := range pl.builtin[e] {
		if t == target && !emptyValue(raw[k]) {
			v := raw[k]
			if m, ok := v.(map[string]any); ok {
				v = m["value"]
			}
			return strings.TrimSpace(fmt.Sprint(v))
		}
	}
	return ""
}

// --- companies and people ---------------------------------------------

func (pl *planner) indexCompany(i int) {
	c := pl.companies[i]
	put := func(m map[string]int, k string) {
		if _, ok := m[k]; k != "" && !ok {
			m[k] = i
		}
	}
	// A company merged into this one brings its Pipedrive id along.
	for _, pd := range append([]int{c.PipedriveID}, c.PipedriveIDs...) {
		if _, ok := pl.coByPD[pd]; pd != 0 && !ok {
			pl.coByPD[pd] = i
		}
	}
	put(pl.coByDom, sales.NormalizeDomain(c.Domain))
	put(pl.coByName, sales.NameKey(c.Name))
}

func (pl *planner) indexPerson(i int) {
	p := pl.people[i]
	put := func(m map[string]int, k string) {
		if _, ok := m[k]; k != "" && !ok {
			m[k] = i
		}
	}
	for _, pd := range append([]int{p.PipedriveID}, p.PipedriveIDs...) {
		if _, ok := pl.peByPD[pd]; pd != 0 && !ok {
			pl.peByPD[pd] = i
		}
	}
	for _, e := range append([]string{p.Email}, p.Emails...) {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" && !slices.Contains(pl.peByEmail[e], i) {
			pl.peByEmail[e] = append(pl.peByEmail[e], i)
		}
	}
	put(pl.peByLI, sales.LinkedInKey(p.LinkedIn))
	if p.CompanyID != "" {
		put(pl.peByName, strings.ToLower(strings.TrimSpace(p.Name))+"|"+p.CompanyID)
	}
}

// websiteDomain is the company domain of a website; a social profile is
// not one.
func websiteDomain(w string) string {
	d := sales.NormalizeDomain(w)
	for _, social := range []string{"linkedin.com", "facebook.com", "twitter.com", "x.com", "github.com", "t.me"} {
		if d == social || strings.HasSuffix(d, "."+social) {
			return ""
		}
	}
	return d
}

func fillStr(dst *string, v string) {
	if *dst == "" && v != "" {
		*dst = v
	}
}

func (pl *planner) orgs() {
	pl.companies = append([]sales.Company(nil), pl.ex.Companies...)
	pl.origCo = len(pl.companies)
	for i := range pl.companies {
		pl.indexCompany(i)
	}
	orgs := append([]PDOrg(nil), pl.d.Orgs...)
	sort.SliceStable(orgs, func(i, j int) bool { return orgs[i].ID < orgs[j].ID })
	for _, o := range orgs {
		name := strings.TrimSpace(o.Name)
		if o.IsDeleted || name == "" {
			pl.skip(KindCompanies)
			continue
		}
		dom := websiteDomain(string(o.Website))
		key := sales.NameKey(name)
		i, how := -1, ""
		var dup *sales.Duplicate
		if j, ok := pl.coByPD[int(o.ID)]; ok {
			i, how = j, "pipedrive_id"
		} else if j, ok := pl.coByDom[dom]; ok && dom != "" {
			// The same domain merges only with the same name; another name
			// at the domain (a subsidiary, a reseller) is kept apart.
			if key != "" && sales.NameKey(pl.companies[j].Name) == key {
				i, how = j, "domain"
			} else {
				dup = &sales.Duplicate{Kind: "company", OfID: pl.companies[j].ID, OfName: pl.companies[j].Name, Reason: "domain", Value: dom}
			}
		} else if j, ok := pl.coByName[key]; ok && key != "" {
			dup = &sales.Duplicate{Kind: "company", OfID: pl.companies[j].ID, OfName: pl.companies[j].Name, Reason: "name", Value: name}
		}
		if i < 0 {
			c := sales.Company{ID: pl.derive(o.AddTime, "pipedrive-org", strconv.Itoa(int(o.ID))), Name: name, Domain: dom,
				Segment: sales.SegmentOther, Source: "pipedrive", CreatedAt: Stamp(o.AddTime), CreatedBy: pl.o.Actor}
			pl.companies = append(pl.companies, c)
			i, how = len(pl.companies)-1, "created"
			if dup != nil {
				dup.ID, dup.Name, dup.PipedriveID = c.ID, name, int(o.ID)
				pl.duplicate(*dup)
				pl.rep.CompaniesMatched["kept apart"]++
			}
		}
		if how != "created" {
			pl.rep.CompaniesMatched[how]++
		}
		c := &pl.companies[i]
		if c.PipedriveID == 0 {
			c.PipedriveID = int(o.ID)
		}
		fillStr(&c.Domain, dom)
		fillStr(&c.LinkedIn, strings.TrimSpace(string(o.LinkedIn)))
		fillStr(&c.Industry, strings.TrimSpace(string(o.Industry)))
		fillStr(&c.Country, o.Country())
		if c.Employees == 0 && o.EmployeeCount > 0 {
			c.Employees = int(o.EmployeeCount)
		}
		c.Fields = pl.customValues(sales.EntityCompany, o.CustomFields, c.Fields, true)
		pl.touchedCo[i] = true
		pl.indexCompany(i)
		pl.orgMap[int(o.ID)] = c.ID
	}
	for _, c := range pl.companies {
		if TestRecordName(c.Name) {
			pl.testCo[c.ID] = true
		}
	}
}

func phoneList(ps []PDEmail) []string {
	var prim, rest []string
	for _, p := range ps {
		v := strings.TrimSpace(p.Value)
		if v == "" {
			continue
		}
		if p.Primary {
			prim = append(prim, v)
		} else {
			rest = append(rest, v)
		}
	}
	return append(prim, rest...)
}

func emailList(es []PDEmail) []string {
	var prim, rest []string
	for _, e := range es {
		v := strings.ToLower(strings.TrimSpace(e.Value))
		if v == "" {
			continue
		}
		if e.Primary {
			prim = append(prim, v)
		} else {
			rest = append(rest, v)
		}
	}
	return append(prim, rest...)
}

func (pl *planner) persons() {
	pl.people = append([]sales.Person(nil), pl.ex.People...)
	pl.origPe = len(pl.people)
	for i := range pl.people {
		pl.indexPerson(i)
	}
	persons := append([]PDPerson(nil), pl.d.Persons...)
	sort.SliceStable(persons, func(i, j int) bool { return persons[i].ID < persons[j].ID })
	for _, x := range persons {
		name := strings.TrimSpace(x.Name)
		if name == "" {
			name = strings.TrimSpace(x.FirstName + " " + x.LastName)
		}
		emails := emailList(x.Emails)
		if x.IsDeleted || (name == "" && len(emails) == 0) {
			pl.skip(KindPeople)
			continue
		}
		if name == "" {
			name = emails[0]
		}
		companyID := pl.orgMap[int(x.OrgID)]
		li := pl.builtinValue(sales.EntityPerson, x.CustomFields, "linkedin")
		i, how, dup := pl.matchPerson(int(x.ID), emails, li, name, companyID)
		if i < 0 {
			p := sales.Person{ID: pl.derive(x.AddTime, "pipedrive-person", strconv.Itoa(int(x.ID))), Name: name,
				CompanyID: companyID, Source: "pipedrive", CreatedAt: Stamp(x.AddTime), CreatedBy: pl.o.Actor}
			if companyID == "" {
				p.Segment = sales.SegmentOther
			}
			pl.people = append(pl.people, p)
			i, how = len(pl.people)-1, "created"
			if dup != nil {
				dup.ID, dup.Name, dup.PipedriveID = p.ID, name, int(x.ID)
				pl.duplicate(*dup)
				pl.rep.PeopleMatched["kept apart"]++
			}
		}
		if how != "created" {
			pl.rep.PeopleMatched[how]++
		}
		p := &pl.people[i]
		if p.PipedriveID == 0 {
			p.PipedriveID = int(x.ID)
		}
		addEmails(p, emails)
		addPhones(p, phoneList(x.Phones))
		fillStr(&p.Title, pl.builtinValue(sales.EntityPerson, x.CustomFields, "title"))
		fillStr(&p.LinkedIn, li)
		fillStr(&p.Location, pl.builtinValue(sales.EntityPerson, x.CustomFields, "location"))
		if p.CompanyID == "" && p.Employer == "" && companyID != "" {
			p.CompanyID = companyID
		}
		p.Fields = pl.customValues(sales.EntityPerson, x.CustomFields, p.Fields, true)
		pl.touchedPe[i] = true
		pl.indexPerson(i)
		pl.personMap[int(x.ID)] = p.ID
	}
}

// matchPerson finds the person on record: by Pipedrive id, else by an
// email address when the name is the same too (case and diacritics
// aside) and neither is a test record; -1 when none. A record sharing an
// address, a LinkedIn profile or the name within the company without the
// rest is not merged: it comes back as the possible duplicate.
func (pl *planner) matchPerson(pdID int, emails []string, li, name, companyID string) (int, string, *sales.Duplicate) {
	if j, ok := pl.peByPD[pdID]; ok {
		return j, "pipedrive_id", nil
	}
	key := PersonNameKey(name)
	var dup *sales.Duplicate
	for _, e := range emails {
		cands := slices.Clone(pl.peByEmail[e])
		sort.SliceStable(cands, func(a, b int) bool { return pl.people[cands[a]].ID < pl.people[cands[b]].ID })
		for _, j := range cands {
			other := pl.people[j]
			if key != "" && PersonNameKey(other.Name) == key && !TestRecordName(name) && !TestRecordName(other.Name) {
				return j, "email", nil
			}
			if dup == nil {
				dup = &sales.Duplicate{Kind: "person", OfID: other.ID, OfName: other.Name, Reason: "email", Value: e}
			}
		}
	}
	if dup != nil {
		return -1, "", dup
	}
	if k := sales.LinkedInKey(li); k != "" {
		if j, ok := pl.peByLI[k]; ok {
			return -1, "", &sales.Duplicate{Kind: "person", OfID: pl.people[j].ID, OfName: pl.people[j].Name, Reason: "linkedin", Value: li}
		}
	}
	if companyID != "" {
		if j, ok := pl.peByName[strings.ToLower(name)+"|"+companyID]; ok {
			return -1, "", &sales.Duplicate{Kind: "person", OfID: pl.people[j].ID, OfName: pl.people[j].Name, Reason: "name", Value: name}
		}
	}
	return -1, "", nil
}

// addEmails gives a person Pipedrive's addresses: the first is the main
// one when the person has none, the rest are kept as other addresses.
func addEmails(p *sales.Person, emails []string) {
	for _, e := range emails {
		switch {
		case p.Email == "":
			p.Email = e
		case strings.EqualFold(p.Email, e) || hasFold(p.Emails, e):
		default:
			p.Emails = append(p.Emails, e)
		}
	}
}

// addPhones does the same with the phone numbers.
func addPhones(p *sales.Person, phones []string) {
	for _, n := range phones {
		switch {
		case p.Phone == "":
			p.Phone = n
		case samePhone(p.Phone, n):
		default:
			dup := false
			for _, x := range p.Phones {
				dup = dup || samePhone(x, n)
			}
			if !dup {
				p.Phones = append(p.Phones, n)
			}
		}
	}
}

func hasFold(xs []string, v string) bool {
	for _, x := range xs {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}

// samePhone compares numbers by their digits; what has no digits (a
// messenger handle) as written, case aside.
func samePhone(a, b string) bool {
	digits := func(s string) string {
		var out strings.Builder
		for _, r := range s {
			if r >= '0' && r <= '9' {
				out.WriteRune(r)
			}
		}
		return out.String()
	}
	da, db := digits(a), digits(b)
	if da == "" || db == "" {
		return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
	}
	return da == db
}

// finishShared puts the touched companies and people that changed into
// the result.
func (pl *planner) finishShared() {
	for i := range pl.companies {
		if !pl.touchedCo[i] {
			continue
		}
		created := i >= pl.origCo
		changed := created || !same(pl.ex.Companies[i], pl.companies[i])
		pl.count(KindCompanies, created, changed)
		if changed {
			pl.res.Companies = append(pl.res.Companies, pl.companies[i])
		}
	}
	for i := range pl.people {
		if !pl.touchedPe[i] {
			continue
		}
		created := i >= pl.origPe
		changed := created || !same(pl.ex.People[i], pl.people[i])
		pl.count(KindPeople, created, changed)
		if changed {
			pl.res.People = append(pl.res.People, pl.people[i])
		}
	}
}

// legalBases records why each imported person may be mailed, when they
// have no basis yet: a B2B contact with an open or past deal (theirs or
// their organisation's) has a legitimate interest; anyone else has none
// and is never mailed until a basis is recorded (a form's consent, an
// admin's choice).
func (pl *planner) legalBases() {
	withDeal := map[string]bool{}
	orgDeal := map[string]bool{}
	for _, x := range pl.d.Deals {
		if id, ok := pl.personMap[int(x.PersonID)]; ok && x.PersonID != 0 {
			withDeal[id] = true
		}
		if id, ok := pl.orgMap[int(x.OrgID)]; ok && x.OrgID != 0 {
			orgDeal[id] = true
		}
	}
	for i := range pl.people {
		p := &pl.people[i]
		if !pl.touchedPe[i] || p.LegalBasis != nil {
			continue
		}
		if withDeal[p.ID] || (p.CompanyID != "" && orgDeal[p.CompanyID]) {
			p.LegalBasis = &sales.LegalBasis{Basis: sales.BasisLegitimateInterest, Source: "pipedrive", At: pl.o.Now,
				Note: "a B2B contact with an open or past deal in Pipedrive"}
		} else {
			p.LegalBasis = &sales.LegalBasis{Basis: sales.BasisNone, Source: "pipedrive", At: pl.o.Now,
				Note: "no deal in Pipedrive: no basis to mail until one is recorded"}
		}
		// A record kept apart as a possible duplicate of one on file never
		// gets a wider basis than that record has: when aemarket says the
		// person is not to be mailed, a second Pipedrive record of them
		// does not open the way.
		for _, x := range pl.dups {
			if x.Kind != "person" || x.ID != p.ID {
				continue
			}
			for _, o := range pl.people {
				if o.ID == x.OfID && o.LegalBasis != nil && basisRank(o.LegalBasis.Basis) < basisRank(p.LegalBasis.Basis) {
					p.LegalBasis = &sales.LegalBasis{Basis: o.LegalBasis.Basis, Source: "pipedrive", At: pl.o.Now,
						Note: "kept apart as a possible duplicate of " + o.Name + ", whose basis it takes"}
				}
			}
		}
	}
}

// basisRank orders the legal bases from the narrowest: no basis, a
// legitimate interest, then a consent or a contract.
func basisRank(b sales.Basis) int {
	switch b {
	case sales.BasisNone:
		return 0
	case sales.BasisLegitimateInterest:
		return 1
	}
	return 2
}

// --- deals and leads --------------------------------------------------

func addID(ids []string, id string) []string {
	if id == "" {
		return ids
	}
	for _, x := range ids {
		if x == id {
			return ids
		}
	}
	return append(ids, id)
}

func (pl *planner) utm(e sales.FieldEntity, raw map[string]any) sales.UTM {
	return sales.UTM{
		Source:   pl.builtinValue(e, raw, "utm.source"),
		Medium:   pl.builtinValue(e, raw, "utm.medium"),
		Campaign: pl.builtinValue(e, raw, "utm.campaign"),
		Content:  pl.builtinValue(e, raw, "utm.content"),
		Term:     pl.builtinValue(e, raw, "utm.term"),
	}
}

// history is a deal's stage history as far as Pipedrive tells: it was
// created in its pipeline's first stage at add_time and entered its
// current stage at stage_change_time (best effort: the stages between are
// not in the API). The entries already on record are kept.
func (pl *planner) history(x PDDeal, pipelineID, stageID, by string, old []sales.StageEntry) []sales.StageEntry {
	var derived []sales.StageEntry
	first, ok := pl.firstStage[int(x.PipelineID)]
	added, changedAt := Stamp(x.AddTime), Stamp(string(x.StageChangeTime))
	switch {
	case stageID == "":
	case !ok || first[1] == stageID || changedAt == "" || changedAt == added:
		derived = []sales.StageEntry{{PipelineID: pipelineID, StageID: stageID, At: added, By: by}}
	default:
		derived = []sales.StageEntry{{PipelineID: first[0], StageID: first[1], At: added, By: by},
			{PipelineID: pipelineID, StageID: stageID, At: changedAt, By: by}}
	}
	seen := map[string]bool{}
	var out []sales.StageEntry
	for _, e := range append(append([]sales.StageEntry(nil), old...), derived...) {
		k := e.StageID + "|" + e.At
		if !seen[k] {
			seen[k] = true
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

func (pl *planner) deals() {
	old := map[int]int{}
	for i, x := range pl.ex.CRM.Deals {
		if x.PipedriveID != 0 {
			old[x.PipedriveID] = i
		}
	}
	for _, x := range pl.d.Deals {
		if x.IsDeleted || x.Status == "deleted" {
			pl.skip(KindDeals)
			continue
		}
		var d sales.Deal
		j, had := old[int(x.ID)]
		if had {
			d = cloneDeal(pl.ex.CRM.Deals[j])
		} else {
			d = sales.Deal{ID: pl.derive(x.AddTime, "pipedrive-deal", strconv.Itoa(int(x.ID)))}
		}
		ps := pl.stageOf[int(x.StageID)]
		pipeName := pl.pipelineName[int(x.PipelineID)]
		owner := pl.login(x.OwnerID)
		d.Title = strings.TrimSpace(x.Title)
		if c := pl.orgMap[int(x.OrgID)]; c != "" {
			d.CompanyID = c
		}
		linkPerson(&d, pl.personMap[int(x.PersonID)])
		d.PipelineID, d.StageID = ps[0], ps[1]
		switch x.Status {
		case "won":
			d.Status = sales.DealWon
		case "lost":
			d.Status = sales.DealLost
		default:
			d.Status = sales.DealOpen
		}
		d.Owner = owner
		d.Amount, d.Currency = x.Value, strings.ToUpper(strings.TrimSpace(x.Currency))
		if x.Probability != nil {
			p := int(math.Round(*x.Probability))
			d.Probability = &p
		}
		if day := Day(string(x.ExpectedCloseDate)); day != "" {
			d.ExpectedClose = day
		}
		fillStr(&d.DealType, DealType(pipeName))
		d.Source = Source(pipeName, string(x.Origin))
		d.SourceDetail = sourceDetail(string(x.ChannelID), string(x.Origin))
		d.UTM = pl.utm(sales.EntityDeal, x.CustomFields)
		d.Labels = nil
		for _, id := range x.LabelIDs {
			if l := pl.labels[strconv.Itoa(int(id))]; l != "" {
				d.Labels = append(d.Labels, l)
			}
		}
		pl.close(&d, x, pipeName)
		d.StageHistory = pl.history(x, d.PipelineID, d.StageID, owner, d.StageHistory)
		d.Fields = pl.customValues(sales.EntityDeal, x.CustomFields, d.Fields, false)
		d.PipedriveID = int(x.ID)
		d.CreatedAt, d.CreatedBy = Stamp(x.AddTime), owner
		d.UpdatedAt = Stamp(x.UpdateTime)
		pl.dealMap[int(x.ID)] = d.ID
		pl.planned = append(pl.planned, d)
		pl.putDeal(KindDeals, d, had, j, strconv.Itoa(int(x.ID)), sourceHash(x))
	}
}

// putDeal plans an imported deal or lead: a new one, or one on record
// that aemarket has not changed since the import wrote it; one aemarket
// changed stays as it is. A closed deal gets its exchange rate fixed at
// the settings' rate of the import.
func (pl *planner) putDeal(kind string, d sales.Deal, had bool, j int, pdID, src string) {
	if had {
		cur := pl.ex.CRM.Deals[j]
		if pl.changedInAemarket(syncDeal+"/"+cur.ID, cur.PipedriveSync, dealHash(cur)) {
			pl.dealCompany[cur.ID] = cur.CompanyID
			d.ClosedFX = cur.ClosedFX
			pl.kept(kind, cur.ID, pdID, cur.Title, cur.PipedriveSync, src, dealHash(cur) != dealHash(d))
			return
		}
	}
	if d.Status != sales.DealWon && d.Status != sales.DealLost {
		d.ClosedFX = nil
	}
	sales.FixFX(&d, pl.ex.Settings)
	d.PipedriveSync = stamped(dealHash(d), src)
	pl.dealCompany[d.ID] = d.CompanyID
	changed := !had || !same(pl.ex.CRM.Deals[j], d)
	pl.count(kind, !had, changed)
	if changed {
		pl.res.Deals = append(pl.res.Deals, d)
	}
}

// close sets a deal's won or lost fields: the moment, and for a lost one
// the managed reason with the original text in the note.
func (pl *planner) close(d *sales.Deal, x PDDeal, pipeName string) {
	d.WonAt, d.LostAt, d.LostReason, d.LostNote = "", "", "", ""
	switch d.Status {
	case sales.DealWon:
		d.WonAt = firstStamp(string(x.WonTime), string(x.CloseTime))
	case sales.DealLost:
		d.LostAt = firstStamp(string(x.LostTime), string(x.CloseTime))
		text := strings.TrimSpace(string(x.LostReason))
		d.LostReason = LostReason(text, PartnerPipeline(pipeName))
		if d.LostReason == "" {
			d.LostReason = "Other"
		}
		d.LostNote = text
		pl.rep.LostReasons[d.LostReason]++
		if d.LostReason == "Other" && text != "" {
			pl.rep.UnmappedLostReasons[text]++
		}
	}
}

// sourceDetail is the web form's name, else Pipedrive's origin unless the
// deal was made by hand.
func sourceDetail(channelID, origin string) string {
	if s := strings.TrimSpace(channelID); s != "" {
		return s
	}
	if o := strings.TrimSpace(origin); o != "" && o != "ManuallyCreated" {
		return o
	}
	return ""
}

func firstStamp(xs ...string) string {
	for _, x := range xs {
		if s := Stamp(x); s != "" {
			return s
		}
	}
	return ""
}

// linkPerson puts a person on a deal, the primary one when there is none.
func linkPerson(d *sales.Deal, p string) {
	if p == "" {
		return
	}
	d.PersonIDs = addID(d.PersonIDs, p)
	if d.PrimaryPersonID == "" {
		d.PrimaryPersonID = p
	}
}

func cloneDeal(d sales.Deal) sales.Deal {
	d.PersonIDs = append([]string(nil), d.PersonIDs...)
	if len(d.PersonIDs) == 0 {
		d.PersonIDs = nil
	}
	d.StageHistory = append([]sales.StageEntry(nil), d.StageHistory...)
	if d.Fields != nil {
		f := make(map[string]any, len(d.Fields))
		for k, v := range d.Fields {
			f[k] = v
		}
		d.Fields = f
	}
	return d
}

func (pl *planner) leads() {
	old := map[string]int{}
	for i, x := range pl.ex.CRM.Deals {
		if x.PipedriveLeadID != "" {
			old[x.PipedriveLeadID] = i
		}
	}
	labels := map[string]string{}
	for _, l := range pl.d.LeadLabels {
		labels[string(l.ID)] = strings.TrimSpace(l.Name)
	}
	converted := 0
	defer func() {
		if converted > 0 {
			pl.note("%d leads were converted to deals in Pipedrive and come over as those deals", converted)
		}
	}()
	leads := append([]PDLead(nil), pl.d.Leads...)
	sort.SliceStable(leads, func(i, j int) bool { return leads[i].AddTime < leads[j].AddTime })
	for _, x := range leads {
		if x.ID == "" {
			pl.skip(KindLeads)
			continue
		}
		if x.DealID != 0 {
			// Converted: the deal carries it.
			pl.skip(KindLeads)
			converted++
			if id := pl.dealMap[int(x.DealID)]; id != "" {
				pl.leadMap[string(x.ID)] = id
			}
			continue
		}
		var d sales.Deal
		j, had := old[string(x.ID)]
		if had {
			d = cloneDeal(pl.ex.CRM.Deals[j])
		} else {
			d = sales.Deal{ID: pl.derive(x.AddTime, "pipedrive-lead", string(x.ID))}
		}
		owner := pl.login(x.OwnerID)
		d.Title = strings.TrimSpace(x.Title)
		if c := pl.orgMap[int(x.OrganizationID)]; c != "" {
			d.CompanyID = c
		}
		linkPerson(&d, pl.personMap[int(x.PersonID)])
		d.Status = sales.DealLead
		d.LostAt, d.LostReason, d.LostNote = "", "", ""
		if x.IsArchived {
			d.Status = sales.DealLost
			d.LostAt = Stamp(string(x.ArchiveTime))
			d.LostReason, d.LostNote = "Other", "Archived as a lead in Pipedrive"
		}
		d.Owner = owner
		d.Amount, d.Currency = 0, ""
		if x.Value != nil {
			d.Amount, d.Currency = x.Value.Amount, strings.ToUpper(strings.TrimSpace(x.Value.Currency))
		}
		if day := Day(string(x.ExpectedCloseDate)); day != "" {
			d.ExpectedClose = day
		}
		d.Source = Source("", string(x.Origin))
		d.SourceDetail = sourceDetail(string(x.ChannelID), string(x.SourceName))
		d.UTM = pl.utm(sales.EntityDeal, x.CustomFields)
		d.Labels = nil
		for _, id := range x.LabelIDs {
			if l := labels[string(id)]; l != "" {
				d.Labels = append(d.Labels, l)
			}
		}
		d.Fields = pl.customValues(sales.EntityDeal, x.CustomFields, d.Fields, false)
		d.PipedriveLeadID = string(x.ID)
		d.CreatedAt, d.CreatedBy = Stamp(x.AddTime), owner
		d.UpdatedAt = Stamp(x.UpdateTime)
		pl.leadMap[string(x.ID)] = d.ID
		pl.putDeal(KindLeads, d, had, j, string(x.ID), sourceHash(x, x.CustomFields))
	}
}

// dealOf is the deal a record is attached to: the deal, else the lead.
func (pl *planner) dealOf(deal Int, lead Str) string {
	if id := pl.dealMap[int(deal)]; id != "" {
		return id
	}
	return pl.leadMap[string(lead)]
}

// --- activities and notes --------------------------------------------

func (pl *planner) activities() {
	old := map[int]int{}
	for i, x := range pl.ex.CRM.Activities {
		if x.PipedriveID != 0 {
			old[x.PipedriveID] = i
		}
	}
	acts := append([]PDActivity(nil), pl.d.Activities...)
	sort.SliceStable(acts, func(i, j int) bool { return acts[i].ID < acts[j].ID })
	for _, x := range acts {
		if x.IsDeleted {
			pl.skip(KindActivities)
			continue
		}
		kind, known := ActivityKind(x.Type)
		if !known {
			pl.rep.CustomActivityTypes[x.Type]++
		}
		var a sales.Activity
		j, had := old[int(x.ID)]
		if had {
			a = pl.ex.CRM.Activities[j]
			a.PersonIDs = append([]string(nil), a.PersonIDs...)
		} else {
			a = sales.Activity{ID: pl.derive(x.AddTime, "pipedrive-activity", strconv.Itoa(int(x.ID)))}
		}
		owner := pl.login(x.OwnerID)
		a.Kind, a.Subject = kind, strings.TrimSpace(x.Subject)
		a.Due, a.DueTime = LocalDue(string(x.DueDate), string(x.DueTime), pl.o.Location)
		a.DurationMin = minutes(string(x.Duration))
		a.Done, a.DoneAt = x.Done, ""
		if x.Done {
			a.DoneAt = Stamp(string(x.MarkedAsDoneTime))
		}
		a.Owner = owner
		a.DealID = pl.dealOf(x.DealID, x.LeadID)
		a.CompanyID = pl.orgMap[int(x.OrgID)]
		var people []string
		for _, p := range x.Participants {
			if p.Primary {
				people = addID(people, pl.personMap[int(p.PersonID)])
			}
		}
		people = addID(people, pl.personMap[int(x.PersonID)])
		for _, p := range x.Participants {
			people = addID(people, pl.personMap[int(p.PersonID)])
		}
		for _, p := range a.PersonIDs { // people added in aemarket stay
			people = addID(people, p)
		}
		a.PersonIDs = people
		a.Note = HTMLToMarkdown(string(x.Note))
		a.Location = x.Place()
		a.Outcome = pl.activityOption("outcome", x.Outcome)
		a.Priority = pl.activityOption("priority", x.Priority)
		a.PipedriveID = int(x.ID)
		a.CreatedAt, a.CreatedBy = Stamp(x.AddTime), owner
		src := sourceHash(x)
		if had {
			cur := pl.ex.CRM.Activities[j]
			if pl.changedInAemarket(syncActivity+"/"+cur.ID, cur.PipedriveSync, activityHash(cur)) {
				pl.kept(KindActivities, cur.ID, strconv.Itoa(int(x.ID)), cur.Subject, cur.PipedriveSync, src, activityHash(cur) != activityHash(a))
				continue
			}
		}
		a.PipedriveSync = stamped(activityHash(a), src)
		changed := !had || !same(pl.ex.CRM.Activities[j], a)
		pl.count(KindActivities, !had, changed)
		if changed {
			pl.res.Activities = append(pl.res.Activities, a)
		}
	}
}

func (pl *planner) notes() {
	old := map[int]int{}
	for i, x := range pl.ex.CRM.Notes {
		if x.PipedriveID != 0 {
			old[x.PipedriveID] = i
		}
	}
	notes := append([]PDNote(nil), pl.d.Notes...)
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].ID < notes[j].ID })
	for _, x := range notes {
		body := HTMLToMarkdown(x.Content)
		if (x.ActiveFlag != nil && !*x.ActiveFlag) || body == "" {
			pl.skip(KindNotes)
			continue
		}
		var n sales.Note
		j, had := old[int(x.ID)]
		if had {
			n = pl.ex.CRM.Notes[j]
			n.PersonIDs = append([]string(nil), n.PersonIDs...)
		} else {
			n = sales.Note{ID: pl.derive(x.AddTime, "pipedrive-note", strconv.Itoa(int(x.ID)))}
		}
		n.Body, n.By, n.At = body, pl.login(x.UserID), Stamp(x.AddTime)
		n.Pinned = x.PinnedToDeal || x.PinnedToPerson || x.PinnedToOrg || x.PinnedToLead
		n.DealID = pl.dealOf(x.DealID, x.LeadID)
		n.CompanyID = pl.orgMap[int(x.OrgID)]
		n.PersonIDs = addID(n.PersonIDs, pl.personMap[int(x.PersonID)])
		if len(n.PersonIDs) == 0 {
			n.PersonIDs = nil
		}
		n.UpdatedAt = ""
		if up := Stamp(x.UpdateTime); up != "" && up != n.At {
			n.UpdatedAt = up
		}
		n.PipedriveID = int(x.ID)
		src := sourceHash(x)
		if had {
			cur := pl.ex.CRM.Notes[j]
			if pl.changedInAemarket(syncNote+"/"+cur.ID, cur.PipedriveSync, noteHash(cur)) {
				pl.kept(KindNotes, cur.ID, strconv.Itoa(int(x.ID)), firstLine(cur.Body), cur.PipedriveSync, src, noteHash(cur) != noteHash(n))
				continue
			}
		}
		n.PipedriveSync = stamped(noteHash(n), src)
		changed := !had || !same(pl.ex.CRM.Notes[j], n)
		pl.count(KindNotes, !had, changed)
		if changed {
			pl.res.Notes = append(pl.res.Notes, n)
		}
	}
}

// firstLine is a note's first line, for the report.
func firstLine(s string) string {
	s = strings.TrimSpace(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0])
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60]) + "…"
	}
	return s
}

// --- mail and files ---------------------------------------------------

func (pl *planner) threadIDs() {
	old := map[int]string{}
	for _, x := range pl.ex.CRM.Mail {
		if x.PipedriveID != 0 {
			old[x.PipedriveID] = x.ID
		}
		for _, id := range x.PipedriveIDs {
			old[id] = x.ID
		}
	}
	for _, t := range pl.d.MailThreads {
		id := old[int(t.ID)]
		if id == "" {
			at := string(t.FirstMessageTimestamp)
			if at == "" {
				at = string(t.AddTime)
			}
			id = pl.derive(at, "pipedrive-mail", strconv.Itoa(int(t.ID)))
		}
		pl.threadMap[int(t.ID)] = id
	}
	for tid, msgs := range pl.d.Mail {
		for _, m := range msgs {
			pl.msgThread[int(m.ID)] = tid
		}
	}
}

func (pl *planner) files() {
	old := map[int]int{}
	merged := map[int]bool{} // on record as another file of the same bytes
	for i, x := range pl.ex.CRM.Files {
		if x.PipedriveID != 0 {
			old[x.PipedriveID] = i
		}
		for _, id := range x.PipedriveIDs {
			old[id], merged[id] = i, true
		}
	}
	files := append([]PDFile(nil), pl.d.Files...)
	sort.SliceStable(files, func(i, j int) bool { return files[i].ID < files[j].ID })
	for _, x := range files {
		if x.ActiveFlag != nil && !*x.ActiveFlag {
			pl.skip(KindFiles)
			continue
		}
		j, had := old[int(x.ID)]
		if merged[int(x.ID)] {
			pl.count(KindFiles, false, false)
			pl.msgFiles[int(x.MailMessageID)] = append(pl.msgFiles[int(x.MailMessageID)],
				msgFile{id: pl.ex.CRM.Files[j].ID, cid: strings.Trim(string(x.CID), "<> "), fileName: x.FileName})
			continue
		}
		blob, ok := pl.d.Blobs[int(x.ID)]
		if !ok {
			pl.rep.FilesNoBytes++
			pl.skip(KindFiles)
			if had && x.MailMessageID != 0 { // stored earlier: its body references stay
				f := pl.ex.CRM.Files[j]
				pl.msgFiles[int(x.MailMessageID)] = append(pl.msgFiles[int(x.MailMessageID)],
					msgFile{id: f.ID, cid: strings.Trim(string(x.CID), "<> "), fileName: x.FileName})
			}
			continue
		}
		var f sales.File
		if had {
			f = pl.ex.CRM.Files[j]
			f.PersonIDs = append([]string(nil), f.PersonIDs...)
		} else {
			f = sales.File{ID: pl.derive(x.AddTime, "pipedrive-file", strconv.Itoa(int(x.ID)))}
		}
		name := strings.TrimSpace(x.Name)
		if name == "" {
			name = strings.TrimSpace(x.FileName)
		}
		f.Name, f.Size, f.Type, f.SHA256 = name, blob.Size, MIMEType(name), blob.SHA256
		f.Inline = x.InlineFlag && x.MailMessageID != 0
		f.By, f.At = pl.login(x.UserID), Stamp(x.AddTime)
		f.DealID = pl.dealOf(x.DealID, x.LeadID)
		f.CompanyID = pl.orgMap[int(x.OrgID)]
		f.PersonIDs = addID(f.PersonIDs, pl.personMap[int(x.PersonID)])
		if len(f.PersonIDs) == 0 {
			f.PersonIDs = nil
		}
		if x.MailMessageID != 0 {
			if tid, ok := pl.msgThread[int(x.MailMessageID)]; ok {
				f.ThreadID = pl.threadMap[tid]
			}
			pl.msgFiles[int(x.MailMessageID)] = append(pl.msgFiles[int(x.MailMessageID)],
				msgFile{id: f.ID, cid: strings.Trim(string(x.CID), "<> "), fileName: x.FileName})
		}
		f.PipedriveID = int(x.ID)
		src := sourceHash(x, blob.SHA256)
		if had {
			cur := pl.ex.CRM.Files[j]
			if pl.changedInAemarket(syncFile+"/"+cur.ID, cur.PipedriveSync, fileHash(cur)) {
				pl.kept(KindFiles, cur.ID, strconv.Itoa(int(x.ID)), cur.Name, cur.PipedriveSync, src, fileHash(cur) != fileHash(f))
				continue
			}
		}
		f.PipedriveSync = stamped(fileHash(f), src)
		changed := !had || !same(pl.ex.CRM.Files[j], f)
		pl.count(KindFiles, !had, changed)
		if changed {
			pl.res.Files = append(pl.res.Files, f)
			if !had || pl.ex.CRM.Files[j].SHA256 != f.SHA256 {
				pl.res.Blobs = append(pl.res.Blobs, BlobCopy{FileID: f.ID, PipedriveID: int(x.ID), Path: blob.Path,
					SHA256: blob.SHA256, Size: blob.Size})
			}
		}
	}
}

// address is "Name <email>", or the bare address.
func address(p PDParty) string {
	e := strings.TrimSpace(p.EmailAddress)
	n := strings.TrimSpace(string(p.Name))
	if n == "" || strings.EqualFold(n, e) {
		return e
	}
	return n + " <" + e + ">"
}

func addresses(ps []PDParty) []string {
	var out []string
	for _, p := range ps {
		if strings.TrimSpace(p.EmailAddress) != "" {
			out = append(out, address(p))
		}
	}
	return out
}

// inlineSrc rewrites an image of a message to its stored file: by its
// content id (cid:…) or by the attachment name at the end of Pipedrive's
// signed storage address.
func inlineSrc(files []msgFile, count *int) func(string) string {
	return func(src string) string {
		s := strings.TrimSpace(src)
		if strings.HasPrefix(strings.ToLower(s), "cid:") {
			cid := strings.Trim(s[4:], "<> ")
			for _, f := range files {
				if f.cid != "" && f.cid == cid {
					*count++
					return FileURL(f.id)
				}
			}
			return src
		}
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return src
		}
		last := path.Base(u.Path)
		for _, f := range files {
			if f.fileName != "" && last == f.fileName {
				*count++
				return FileURL(f.id)
			}
		}
		return src
	}
}

// threadLinks gathers a thread's addresses and the people and companies
// the other side's addresses are linked to in Pipedrive. Our own
// addresses are kept as participants but link nothing: in Pipedrive the
// owner's address may be linked to any person, a test record included.
type threadLinks struct {
	pl        *planner
	parts     []string
	seen      map[string]bool
	theirs    []string // the other side's addresses, in order
	people    []string
	companies []string // the other side's linked organisations, in order
}

func (tl *threadLinks) add(ps []PDParty) {
	for _, p := range ps {
		e := strings.ToLower(strings.TrimSpace(p.EmailAddress))
		if e == "" {
			continue
		}
		first := !tl.seen[e]
		if first {
			tl.seen[e] = true
			tl.parts = append(tl.parts, e)
		}
		if tl.pl.ours(e) {
			continue
		}
		if first {
			tl.theirs = append(tl.theirs, e)
		}
		tl.people = addID(tl.people, tl.pl.personMap[int(p.LinkedPersonID)])
		tl.companies = addID(tl.companies, tl.pl.orgMap[int(p.LinkedOrganizationID)])
	}
}

// messages are a thread's messages in time order, drafts and deleted
// ones left out, bodies made safe and inline images pointed at the files.
func (pl *planner) messages(msgs []PDMailMessage, tl *threadLinks) []sales.MailMessage {
	ms := append([]PDMailMessage(nil), msgs...)
	sort.SliceStable(ms, func(a, b int) bool {
		ta, tb := Stamp(string(ms[a].MessageTime)), Stamp(string(ms[b].MessageTime))
		if ta != tb {
			return ta < tb
		}
		return ms[a].ID < ms[b].ID
	})
	out := []sales.MailMessage{}
	for _, m := range ms {
		if m.DraftFlag != 0 || m.DeletedFlag != 0 {
			continue
		}
		tl.add(m.From)
		tl.add(m.To)
		tl.add(m.Cc)
		tl.add(m.Bcc)
		files := pl.msgFiles[int(m.ID)]
		mm := sales.MailMessage{To: addresses(m.To), Cc: addresses(m.Cc), Bcc: addresses(m.Bcc), At: Stamp(string(m.MessageTime)),
			Subject: strings.TrimSpace(string(m.Subject)), Sent: m.SentFlag != 0, PipedriveID: int(m.ID)}
		if len(m.From) > 0 {
			mm.From = address(m.From[0])
		}
		if body := string(m.Body); strings.TrimSpace(body) != "" {
			mm.BodyHTML = SanitizeMail(body, inlineSrc(files, &pl.rep.InlineImages))
			mm.BodyText = HTMLToText(body)
		} else {
			mm.BodyText = strings.TrimSpace(string(m.Snippet))
		}
		for _, f := range files {
			mm.FileIDs = append(mm.FileIDs, f.id)
		}
		out = append(out, mm)
	}
	return out
}

// draftOnly reports a fetched thread whose every message is an unsent
// draft or deleted.
func draftOnly(msgs []PDMailMessage) bool {
	for _, m := range msgs {
		if m.DraftFlag == 0 && m.DeletedFlag == 0 {
			return false
		}
	}
	return true
}

// links are the people and the company a thread is about. The people are
// the ones the other side's addresses are linked to in Pipedrive and the
// ones on record under any of those addresses. The company is the deal's
// the thread is linked to in Pipedrive, else the first organisation the
// other side is linked to, else the company of a person or of a tracked
// domain among the other side's addresses; a company named like a test
// record is never taken.
func (pl *planner) links(tl *threadLinks, dealID string) ([]string, string) {
	match := sales.MatchMail(tl.theirs, nil, nil, pl.mailData)
	people := append([]string(nil), tl.people...)
	for _, id := range match.PersonIDs {
		people = addID(people, id)
	}
	if len(people) == 0 {
		people = nil
	}
	real := func(id string) bool { return id != "" && !pl.testCo[id] }
	if dealID != "" {
		if c := pl.dealCompany[dealID]; real(c) {
			return people, c
		}
	}
	for _, c := range tl.companies {
		if real(c) {
			return people, c
		}
	}
	if real(match.CompanyID) {
		return people, match.CompanyID
	}
	for _, pid := range people {
		for _, p := range pl.people {
			if p.ID == pid && real(p.CompanyID) {
				return people, p.CompanyID
			}
		}
	}
	return people, ""
}

func (pl *planner) mail() {
	old := map[int]int{}
	for i, x := range pl.ex.CRM.Mail {
		if x.PipedriveID != 0 {
			old[x.PipedriveID] = i
		}
		for _, id := range x.PipedriveIDs {
			old[id] = i
		}
	}
	gmail := map[string]sales.MailThread{}
	have := takenOver(pl.ex.CRM.Mail)
	pl.mailData = sales.Dataset{People: append([]sales.Person(nil), pl.people...), Companies: append([]sales.Company(nil), pl.companies...)}
	sort.SliceStable(pl.mailData.People, func(i, j int) bool { return pl.mailData.People[i].ID < pl.mailData.People[j].ID })
	sort.SliceStable(pl.mailData.Companies, func(i, j int) bool { return pl.mailData.Companies[i].ID < pl.mailData.Companies[j].ID })
	threads := append([]PDMailThread(nil), pl.d.MailThreads...)
	sort.SliceStable(threads, func(i, j int) bool { return threads[i].ID < threads[j].ID })
	for _, t := range threads {
		if t.DeletedFlag != 0 {
			pl.skip(KindMail)
			continue
		}
		msgs, fetched := pl.d.Mail[int(t.ID)]
		j, had := old[int(t.ID)]
		if !fetched {
			pl.rep.ThreadsNoMessages++
			if had { // keep what an earlier import stored
				pl.count(KindMail, false, false)
				continue
			}
		}
		if fetched && draftOnly(msgs) && !had {
			// Nothing was ever sent or received: there is no mail to keep.
			pl.rep.DraftOnlyThreads++
			pl.skip(KindMail)
			continue
		}
		th := sales.MailThread{ID: pl.threadMap[int(t.ID)]}
		if had {
			th = pl.ex.CRM.Mail[j]
		}
		tl := &threadLinks{pl: pl, seen: map[string]bool{}}
		if had && th.GmailThreadID != "" {
			// Merged with the Gmail record of the conversation: that one is
			// kept, and only takes messages it does not have.
			if g, ok := gmail[th.ID]; ok {
				th = g
			}
			g, added := lacking(th, strings.TrimSpace(string(t.Subject)), pl.messages(msgs, tl), have)
			gmail[th.ID] = g
			pl.count(KindMail, false, added)
			continue
		}
		tl.add(t.Parties.From)
		tl.add(t.Parties.To)
		tl.add(t.Parties.Cc)
		tl.add(t.Parties.Bcc)
		th.Subject = strings.TrimSpace(string(t.Subject))
		th.Messages = pl.messages(msgs, tl)
		th.DealID = pl.dealOf(t.DealID, t.LeadID)
		th.Participants = tl.parts
		th.PersonIDs, th.CompanyID = pl.links(tl, th.DealID)
		th.At = firstStamp(string(t.LastMessageTimestamp), string(t.AddTime))
		if n := len(th.Messages); n > 0 && th.Messages[n-1].At > th.At {
			th.At = th.Messages[n-1].At
		}
		th.PipedriveID = int(t.ID)
		// Pipedrive keeps a thread private to its owner unless shared;
		// the CRM keeps the same rule (sales.ThreadVisible).
		th.Owner, th.Shared = pl.login(t.UserID), t.SharedFlag == 1
		src := sourceHash(t, msgs)
		if had {
			cur := pl.ex.CRM.Mail[j]
			if pl.changedInAemarket(syncMail+"/"+cur.ID, cur.PipedriveSync, threadHash(cur)) {
				pl.kept(KindMail, cur.ID, strconv.Itoa(int(t.ID)), cur.Subject, cur.PipedriveSync, src, threadHash(cur) != threadHash(th))
				continue
			}
		}
		th.PipedriveSync = stamped(threadHash(th), src)
		changed := !had || !same(pl.ex.CRM.Mail[j], th)
		pl.count(KindMail, !had, changed)
		if changed {
			pl.res.Mail = append(pl.res.Mail, th)
		}
	}
	for _, x := range pl.ex.CRM.Mail {
		if g, ok := gmail[x.ID]; ok && !same(x, g) {
			pl.res.Mail = append(pl.res.Mail, g)
		}
	}
}

// takenOver are the Pipedrive messages the Gmail threads took over.
func takenOver(ts []sales.MailThread) map[int]bool {
	have := map[int]bool{}
	for _, x := range ts {
		for _, m := range x.Messages {
			if x.GmailThreadID != "" && m.PipedriveID != 0 {
				have[m.PipedriveID] = true
			}
		}
	}
	return have
}

// lacking is a merged thread with the messages of its Pipedrive record it
// does not have yet; false when it has them all.
func lacking(t sales.MailThread, subject string, msgs []sales.MailMessage, have map[int]bool) (sales.MailThread, bool) {
	n := len(t.Messages)
	for _, m := range msgs {
		if !have[m.PipedriveID] && !slices.ContainsFunc(t.Messages, func(x sales.MailMessage) bool {
			return x.PipedriveID == 0 && sales.SameMail(x, t.Subject, m, subject)
		}) {
			t.Messages = append(slices.Clone(t.Messages), m)
			t.At = max(t.At, m.At)
		}
	}
	if len(t.Messages) == n {
		return t, false
	}
	sort.SliceStable(t.Messages, func(i, j int) bool { return t.Messages[i].At < t.Messages[j].At })
	return t, true
}

// --- checks -----------------------------------------------------------

func money(m map[string]float64) string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %.2f", k, m[k]))
	}
	return strings.Join(parts, ", ")
}

func statuses(m map[string]int) string {
	var parts []string
	for _, s := range []string{"open", "won", "lost"} {
		parts = append(parts, fmt.Sprintf("%s %d", s, m[s]))
	}
	return strings.Join(parts, ", ")
}

// checks compare the dump's deal totals with the plan's: the number of
// deals by status and the amount per currency, overall and per status.
func (pl *planner) checks() {
	wantN, gotN := map[string]int{}, map[string]int{}
	wantSum, gotSum := map[string]float64{}, map[string]float64{}
	for _, x := range pl.d.Deals {
		if x.IsDeleted || x.Status == "deleted" {
			continue
		}
		s := x.Status
		if s != "won" && s != "lost" {
			s = "open"
		}
		wantN[s]++
		wantSum[strings.ToUpper(strings.TrimSpace(x.Currency))] += x.Value
	}
	for _, d := range pl.planned {
		gotN[string(d.Status)]++
		gotSum[d.Currency] += d.Amount
	}
	pl.res.Checks = append(pl.res.Checks,
		Check{Name: "deals by status", Want: statuses(wantN), Got: statuses(gotN), OK: statuses(wantN) == statuses(gotN)},
		Check{Name: "deal amount per currency", Want: money(wantSum), Got: money(gotSum), OK: money(wantSum) == money(gotSum)})
	wantLeads, gotLeads := 0, 0
	for _, x := range pl.d.Leads {
		if x.ID != "" && x.DealID == 0 {
			wantLeads++
		}
	}
	c := pl.res.Counts[KindLeads]
	gotLeads = c.Created + c.Updated + c.Unchanged
	pl.res.Checks = append(pl.res.Checks, Check{Name: "leads", Want: strconv.Itoa(wantLeads), Got: strconv.Itoa(gotLeads), OK: wantLeads == gotLeads})
}
