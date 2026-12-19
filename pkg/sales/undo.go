package sales

import (
	"slices"
	"sort"
	"time"

	"gopkg.in/yaml.v3"
)

// Reversible changes: a delete puts what it removed (and the records it
// unlinked, as they were) in the Trash for TrashDays; a bulk edit keeps the
// records it changed, as they were, in the activity log for UndoDays.
// Reverting puts the old records back — each only while it is still as
// the change left it, so a later edit is never overwritten.

// UndoKind is what a reversible change was.
type UndoKind string

// The kinds.
const (
	UndoDelete UndoKind = "delete"
	UndoBulk   UndoKind = "bulk"
	// UndoImport is a CSV import: reverting it puts back the records it
	// filled in and removes the ones it created, each only while nobody
	// changed it or linked anything to it since.
	UndoImport UndoKind = "import"
	// UndoMerge is a merge of two companies or two people (merge.go):
	// reverting it puts the merged record back and its links where they
	// were. It is listed in the Trash and in the activity log.
	UndoMerge UndoKind = "merge"
)

// How long a change stays reversible.
const (
	TrashDays = 30
	UndoDays  = 7
)

// RecordSet is a set of records of the kinds a reversible change touches.
type RecordSet struct {
	Companies  []Company    `yaml:"companies,omitempty" json:"companies,omitempty"`
	People     []Person     `yaml:"people,omitempty" json:"people,omitempty"`
	Signals    []Signal     `yaml:"signals,omitempty" json:"signals,omitempty"`
	Touches    []Touch      `yaml:"touches,omitempty" json:"touches,omitempty"`
	Deals      []Deal       `yaml:"deals,omitempty" json:"deals,omitempty"`
	Activities []Activity   `yaml:"activities,omitempty" json:"activities,omitempty"`
	Notes      []Note       `yaml:"notes,omitempty" json:"notes,omitempty"`
	Mail       []MailThread `yaml:"mail,omitempty" json:"mail,omitempty"`
	Files      []File       `yaml:"files,omitempty" json:"files,omitempty"`
	// The kinds a merge relinks besides the ones above.
	Submissions []Submission `yaml:"submissions,omitempty" json:"submissions,omitempty"`
	Sequences   []Sequence   `yaml:"sequences,omitempty" json:"sequences,omitempty"`
	Drafts      []Draft      `yaml:"drafts,omitempty" json:"drafts,omitempty"`
	Events      []Event      `yaml:"events,omitempty" json:"events,omitempty"`
	Content     []Content    `yaml:"content,omitempty" json:"content,omitempty"`
	// Duplicates is the list of possible duplicates as it is now, given to
	// PlanRevert to revert a merge; it is never stored in an entry.
	Duplicates []Duplicate `yaml:"-" json:"-"`
}

// Len is how many records the set holds.
func (r RecordSet) Len() int {
	return len(r.Companies) + len(r.People) + len(r.Signals) + len(r.Touches) + len(r.Deals) + len(r.Activities) +
		len(r.Notes) + len(r.Mail) + len(r.Files) + len(r.Submissions) + len(r.Sequences) + len(r.Drafts) + len(r.Events) + len(r.Content)
}

// UndoEntry is one reversible change. Before holds every record the change
// removed or changed, as it was; After the changed ones as the change left
// them (a removed record is in Before only).
type UndoEntry struct {
	ID   string   `yaml:"-" json:"id"`
	Kind UndoKind `yaml:"kind" json:"kind"`
	// Entity and RecordID name what was deleted (a deal, a company...);
	// Title is its name for the list. Summary says what the change did.
	Entity     string    `yaml:"entity,omitempty" json:"entity,omitempty"`
	RecordID   string    `yaml:"record_id,omitempty" json:"record_id,omitempty"`
	Title      string    `yaml:"title,omitempty" json:"title,omitempty"`
	Summary    string    `yaml:"summary" json:"summary"`
	At         string    `yaml:"at" json:"at"`
	By         string    `yaml:"by" json:"by"`
	Before     RecordSet `yaml:"before" json:"-"`
	After      RecordSet `yaml:"after,omitempty" json:"-"`
	Count      int       `yaml:"count,omitempty" json:"count"`
	RevertedAt string    `yaml:"reverted_at,omitempty" json:"reverted_at,omitempty"`
	RevertedBy string    `yaml:"reverted_by,omitempty" json:"reverted_by,omitempty"`
	// DuplicatesBefore and DuplicatesAfter are a merge's pairs of possible
	// duplicates that it settled or moved, as they were and as it left
	// them.
	DuplicatesBefore []Duplicate    `yaml:"duplicates_before,omitempty" json:"-"`
	DuplicatesAfter  []Duplicate    `yaml:"duplicates_after,omitempty" json:"-"`
	Extra            map[string]any `yaml:",inline" json:"-"`
}

// Keep is how long the entry stays reversible.
func (e UndoEntry) Keep() time.Duration {
	if e.Kind == UndoDelete || e.Kind == UndoMerge {
		return TrashDays * 24 * time.Hour
	}
	return UndoDays * 24 * time.Hour
}

// Expires is when the entry stops being reversible; zero when its time
// does not read.
func (e UndoEntry) Expires() time.Time {
	t, err := time.Parse(time.RFC3339, e.At)
	if err != nil {
		return time.Time{}
	}
	return t.Add(e.Keep())
}

// Reversible reports an entry that may still be reverted at now.
func (e UndoEntry) Reversible(now time.Time) bool {
	x := e.Expires()
	return e.RevertedAt == "" && !x.IsZero() && now.Before(x)
}

// Expired reports an entry past its time, to be removed from the
// repository.
func (e UndoEntry) Expired(now time.Time) bool {
	x := e.Expires()
	return x.IsZero() || !now.Before(x)
}

// RevertPlan is what reverting an entry puts back, and the records it
// leaves because they changed since (or, for a removed record, came back
// with the same id).
type RevertPlan struct {
	Put     RecordSet
	Skipped []string
	// RemoveCompanies and RemovePeople are the records an import created
	// that reverting it deletes.
	RemoveCompanies []string
	RemovePeople    []string
	// RemoveSequences are the sequences a merge moved to the survivor
	// that reverting it removes (the merged company's comes back).
	RemoveSequences []string
	// Duplicates is the list of possible duplicates to store, when the
	// revert changes it.
	Duplicates *[]Duplicate
}

// same compares two records by their YAML, as they are stored.
func same(a, b any) bool {
	x, err1 := yaml.Marshal(a)
	y, err2 := yaml.Marshal(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

// revertKind plans one kind: before and after as recorded, current the
// records now, label names a record in Skipped.
func revertKind[T any](before, after, current []T, id func(T) string, label func(T) string, put *[]T, skipped *[]string) {
	now := map[string]T{}
	for _, x := range current {
		now[id(x)] = x
	}
	left := map[string]T{}
	for _, x := range after {
		left[id(x)] = x
	}
	for _, b := range before {
		cur, exists := now[id(b)]
		a, changed := left[id(b)]
		switch {
		case !changed && !exists: // removed and still gone
			*put = append(*put, b)
		case !changed: // removed, and a record with its id came back
			*skipped = append(*skipped, label(b)+" exists again")
		case !exists: // changed, then removed since
			*skipped = append(*skipped, label(b)+" was deleted since")
		case same(cur, a):
			*put = append(*put, b)
		default:
			*skipped = append(*skipped, label(b)+" was edited since")
		}
	}
}

// PlanRevert plans putting an entry's records back over the records now.
// Pure.
func PlanRevert(e UndoEntry, cur RecordSet) RevertPlan {
	var p RevertPlan
	sk := &p.Skipped
	revertKind(e.Before.Companies, e.After.Companies, cur.Companies, func(x Company) string { return x.ID }, func(x Company) string { return "company " + x.Name }, &p.Put.Companies, sk)
	revertKind(e.Before.People, e.After.People, cur.People, func(x Person) string { return x.ID }, func(x Person) string { return "person " + x.Name }, &p.Put.People, sk)
	revertKind(e.Before.Signals, e.After.Signals, cur.Signals, func(x Signal) string { return x.ID }, func(x Signal) string { return "signal " + x.Title }, &p.Put.Signals, sk)
	revertKind(e.Before.Touches, e.After.Touches, cur.Touches, func(x Touch) string { return x.ID }, func(x Touch) string { return "touch " + x.ID }, &p.Put.Touches, sk)
	revertKind(e.Before.Deals, e.After.Deals, cur.Deals, func(x Deal) string { return x.ID }, func(x Deal) string { return "deal " + x.Title }, &p.Put.Deals, sk)
	revertKind(e.Before.Activities, e.After.Activities, cur.Activities, func(x Activity) string { return x.ID }, func(x Activity) string { return "activity " + x.Subject }, &p.Put.Activities, sk)
	revertKind(e.Before.Notes, e.After.Notes, cur.Notes, func(x Note) string { return x.ID }, func(x Note) string { return "note " + x.ID }, &p.Put.Notes, sk)
	revertKind(e.Before.Mail, e.After.Mail, cur.Mail, func(x MailThread) string { return x.ID }, func(x MailThread) string { return "email thread " + x.Subject }, &p.Put.Mail, sk)
	revertKind(e.Before.Files, e.After.Files, cur.Files, func(x File) string { return x.ID }, func(x File) string { return "file " + x.Name }, &p.Put.Files, sk)
	revertKind(e.Before.Submissions, e.After.Submissions, cur.Submissions, func(x Submission) string { return x.ID }, func(x Submission) string { return "form submission " + x.ID }, &p.Put.Submissions, sk)
	revertKind(e.Before.Sequences, e.After.Sequences, cur.Sequences, func(x Sequence) string { return x.CompanyID }, func(x Sequence) string { return "sequence of " + x.CompanyID }, &p.Put.Sequences, sk)
	revertKind(e.Before.Drafts, e.After.Drafts, cur.Drafts, func(x Draft) string { return x.ID }, func(x Draft) string { return "draft " + x.Subject }, &p.Put.Drafts, sk)
	revertKind(e.Before.Events, e.After.Events, cur.Events, func(x Event) string { return x.ID }, func(x Event) string { return "event " + x.Name }, &p.Put.Events, sk)
	revertKind(e.Before.Content, e.After.Content, cur.Content, func(x Content) string { return x.ID }, func(x Content) string { return "content " + x.Title }, &p.Put.Content, sk)
	if e.Kind == UndoImport {
		planImportRemovals(e, cur, &p)
	}
	if e.Kind == UndoMerge {
		planMergeRevert(e, cur, &p)
	}
	sort.Strings(p.Skipped)
	return p
}

// planImportRemovals plans removing what an import created: the records
// in After but not in Before. One is removed only while it is as the
// import left it and nothing links to it (a touch, a signal, a deal, a
// task, a note, an email, a file, or a person not created by the import).
func planImportRemovals(e UndoEntry, cur RecordSet, p *RevertPlan) {
	before := map[string]bool{}
	for _, x := range e.Before.Companies {
		before[x.ID] = true
	}
	for _, x := range e.Before.People {
		before[x.ID] = true
	}
	linked := map[string]bool{}
	link := func(ids ...string) {
		for _, id := range ids {
			if id != "" {
				linked[id] = true
			}
		}
	}
	for _, x := range cur.Touches {
		link(x.PersonID, x.CompanyID)
	}
	for _, x := range cur.Signals {
		link(x.PersonID, x.CompanyID)
	}
	for _, x := range cur.Deals {
		link(append([]string{x.CompanyID, x.PrimaryPersonID, x.PartnerCompanyID}, x.PersonIDs...)...)
	}
	for _, x := range cur.Activities {
		link(append([]string{x.CompanyID}, x.PersonIDs...)...)
	}
	for _, x := range cur.Notes {
		link(append([]string{x.CompanyID}, x.PersonIDs...)...)
	}
	for _, x := range cur.Mail {
		link(append([]string{x.CompanyID}, x.PersonIDs...)...)
	}
	for _, x := range cur.Files {
		link(append([]string{x.CompanyID}, x.PersonIDs...)...)
	}
	people := map[string]Person{}
	for _, x := range cur.People {
		people[x.ID] = x
	}
	companies := map[string]Company{}
	for _, x := range cur.Companies {
		companies[x.ID] = x
	}
	removed := map[string]bool{}
	for _, a := range e.After.People {
		now, ok := people[a.ID]
		switch {
		case before[a.ID] || !ok:
			continue
		case !same(now, a):
			p.Skipped = append(p.Skipped, "person "+a.Name+" was edited since")
		case linked[a.ID]:
			p.Skipped = append(p.Skipped, "person "+a.Name+" has activity since")
		default:
			p.RemovePeople = append(p.RemovePeople, a.ID)
			removed[a.ID] = true
		}
	}
	for _, x := range cur.People {
		if !removed[x.ID] {
			link(x.CompanyID)
		}
	}
	for _, a := range e.After.Companies {
		now, ok := companies[a.ID]
		switch {
		case before[a.ID] || !ok:
			continue
		case !same(now, a):
			p.Skipped = append(p.Skipped, "company "+a.Name+" was edited since")
		case linked[a.ID]:
			p.Skipped = append(p.Skipped, "company "+a.Name+" has people or activity since")
		default:
			p.RemoveCompanies = append(p.RemoveCompanies, a.ID)
		}
	}
}

// Changes is how many records the plan writes or removes.
func (p RevertPlan) Changes() int {
	return p.Put.Len() + len(p.RemoveCompanies) + len(p.RemovePeople) + len(p.RemoveSequences)
}

// The records keep their ids out of their YAML (the file name is the id),
// so a record set is stored as lists of {id, record}.
type withID[T any] struct {
	ID  string `yaml:"id"`
	Rec T      `yaml:"record"`
}

type recordSetFile struct {
	Companies   []withID[Company]    `yaml:"companies,omitempty"`
	People      []withID[Person]     `yaml:"people,omitempty"`
	Signals     []withID[Signal]     `yaml:"signals,omitempty"`
	Touches     []withID[Touch]      `yaml:"touches,omitempty"`
	Deals       []withID[Deal]       `yaml:"deals,omitempty"`
	Activities  []withID[Activity]   `yaml:"activities,omitempty"`
	Notes       []withID[Note]       `yaml:"notes,omitempty"`
	Mail        []withID[MailThread] `yaml:"mail,omitempty"`
	Files       []withID[File]       `yaml:"files,omitempty"`
	Submissions []withID[Submission] `yaml:"submissions,omitempty"`
	Sequences   []withID[Sequence]   `yaml:"sequences,omitempty"`
	Drafts      []withID[Draft]      `yaml:"drafts,omitempty"`
	Events      []withID[Event]      `yaml:"events,omitempty"`
	Content     []withID[Content]    `yaml:"content,omitempty"`
}

func wrap[T any](xs []T, id func(T) string) []withID[T] {
	var out []withID[T]
	for _, x := range xs {
		out = append(out, withID[T]{ID: id(x), Rec: x})
	}
	return out
}

func unwrap[T any](ws []withID[T], set func(*T, string)) []T {
	var out []T
	for _, w := range ws {
		x := w.Rec
		set(&x, w.ID)
		out = append(out, x)
	}
	return out
}

// MarshalYAML stores the set with the ids.
func (r RecordSet) MarshalYAML() (any, error) {
	return recordSetFile{
		Companies:   wrap(r.Companies, func(x Company) string { return x.ID }),
		People:      wrap(r.People, func(x Person) string { return x.ID }),
		Signals:     wrap(r.Signals, func(x Signal) string { return x.ID }),
		Touches:     wrap(r.Touches, func(x Touch) string { return x.ID }),
		Deals:       wrap(r.Deals, func(x Deal) string { return x.ID }),
		Activities:  wrap(r.Activities, func(x Activity) string { return x.ID }),
		Notes:       wrap(r.Notes, func(x Note) string { return x.ID }),
		Mail:        wrap(r.Mail, func(x MailThread) string { return x.ID }),
		Files:       wrap(r.Files, func(x File) string { return x.ID }),
		Submissions: wrap(r.Submissions, func(x Submission) string { return x.ID }),
		Sequences:   wrap(r.Sequences, func(x Sequence) string { return x.CompanyID }),
		Drafts:      wrap(r.Drafts, func(x Draft) string { return x.ID }),
		Events:      wrap(r.Events, func(x Event) string { return x.ID }),
		Content:     wrap(r.Content, func(x Content) string { return x.ID }),
	}, nil
}

// UnmarshalYAML reads it back.
func (r *RecordSet) UnmarshalYAML(n *yaml.Node) error {
	var f recordSetFile
	if err := n.Decode(&f); err != nil {
		return err
	}
	*r = RecordSet{
		Companies:   unwrap(f.Companies, func(x *Company, id string) { x.ID = id }),
		People:      unwrap(f.People, func(x *Person, id string) { x.ID = id }),
		Signals:     unwrap(f.Signals, func(x *Signal, id string) { x.ID = id }),
		Touches:     unwrap(f.Touches, func(x *Touch, id string) { x.ID = id }),
		Deals:       unwrap(f.Deals, func(x *Deal, id string) { x.ID = id }),
		Activities:  unwrap(f.Activities, func(x *Activity, id string) { x.ID = id }),
		Notes:       unwrap(f.Notes, func(x *Note, id string) { x.ID = id }),
		Mail:        unwrap(f.Mail, func(x *MailThread, id string) { x.ID = id }),
		Files:       unwrap(f.Files, func(x *File, id string) { x.ID = id }),
		Submissions: unwrap(f.Submissions, func(x *Submission, id string) { x.ID = id }),
		Sequences:   unwrap(f.Sequences, func(x *Sequence, id string) { x.CompanyID = id }),
		Drafts:      unwrap(f.Drafts, func(x *Draft, id string) { x.ID = id }),
		Events:      unwrap(f.Events, func(x *Event, id string) { x.ID = id }),
		Content:     unwrap(f.Content, func(x *Content, id string) { x.ID = id }),
	}
	return nil
}

// planMergeRevert plans the rest of reverting a merge: the sequences the
// merge moved to the survivor are removed while they are as it left them
// (the merged company's own comes back from Before), and the pairs of
// possible duplicates it settled or moved are put back as they were.
func planMergeRevert(e UndoEntry, cur RecordSet, p *RevertPlan) {
	before := map[string]bool{}
	for _, x := range e.Before.Sequences {
		before[x.CompanyID] = true
	}
	now := map[string]Sequence{}
	for _, x := range cur.Sequences {
		now[x.CompanyID] = x
	}
	for _, a := range e.After.Sequences {
		if before[a.CompanyID] {
			continue
		}
		x, ok := now[a.CompanyID]
		switch {
		case !ok:
		case same(x, a):
			p.RemoveSequences = append(p.RemoveSequences, a.CompanyID)
		default:
			p.Skipped = append(p.Skipped, "sequence of "+a.CompanyID+" was edited since")
		}
	}
	if len(e.DuplicatesBefore)+len(e.DuplicatesAfter) == 0 {
		return
	}
	key := func(x Duplicate) string { return PairKey(x.Kind, x.ID, x.OfID) }
	moved := map[string]bool{}
	for _, x := range e.DuplicatesAfter {
		moved[key(x)] = true
	}
	var list []Duplicate
	for _, x := range cur.Duplicates {
		if !moved[key(x)] {
			list = append(list, x)
		}
	}
	for _, x := range e.DuplicatesBefore {
		if !slices.ContainsFunc(list, func(y Duplicate) bool { return key(y) == key(x) }) {
			list = append(list, x)
		}
	}
	p.Duplicates = &list
}
