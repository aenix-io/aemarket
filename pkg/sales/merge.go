package sales

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Merging duplicate companies and people (docs/design/crm.md, "Duplicates
// and merging"). A merge keeps one record (the survivor) and folds the
// other into it: a field only one of them fills is taken from that one; a
// field both fill with different values is taken from the record the
// person chose; lists (tags, addresses, past employers) are joined. Every
// record that pointed at the merged one then points at the survivor, and
// the survivor keeps the merged record's id and Pipedrive id as aliases.
// The rules here are pure; internal/service/merge.go writes them.

// The choices of a field both records fill.
const (
	MergeKeep  = "keep"
	MergeOther = "other"
	// MergeBoth joins two texts (the notes) one after the other.
	MergeBoth = "both"
)

// MergeField is a field both records fill with different values: the
// survivor's value (Keep), the merged record's (Other) and the choice a
// merge makes unless told otherwise. Key is the field's YAML key; a custom
// field is "fields.<key>".
type MergeField struct {
	Key     string `json:"key"`
	Keep    any    `json:"keep"`
	Other   any    `json:"other"`
	Default string `json:"default"`
	// Both says the two values may also be joined.
	Both bool `json:"both,omitempty"`
}

// fixedKeys are the fields a merge sets by its own rule, never by a
// choice.
var fixedKeys = map[string]bool{
	"created_at": true, "created_by": true, "pipedrive_id": true, "pipedrive_ids": true, "merged_ids": true,
	"prepared": true, "pipedrive": true, "tags": true, "provenance": true, "integrators": true,
	"emails": true, "phones": true, "history": true,
}

// textKeys are the free texts a merge may join.
var textKeys = map[string]bool{"notes": true, "research_note": true}

// flatYAML is a record's YAML keys and values, the custom field values
// under "fields" spread into keys of their own ("fields.<key>").
func flatYAML(x any) map[string]any {
	raw, err := yaml.Marshal(x)
	if err != nil {
		return map[string]any{}
	}
	m := map[string]any{}
	if yaml.Unmarshal(raw, &m) != nil {
		return map[string]any{}
	}
	if f, ok := m["fields"].(map[string]any); ok {
		delete(m, "fields")
		for k, v := range f {
			m["fields."+k] = v
		}
	}
	return m
}

// fromFlat reads a flat map back into a record.
func fromFlat(m map[string]any, out any) error {
	nested := map[string]any{}
	fields := map[string]any{}
	for k, v := range m {
		if key, ok := strings.CutPrefix(k, "fields."); ok {
			fields[key] = v
			continue
		}
		nested[k] = v
	}
	if len(fields) > 0 {
		nested["fields"] = fields
	}
	raw, err := yaml.Marshal(nested)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(raw, out)
}

// blank reports a value that holds nothing: absent, an empty text, zero, or
// an empty list or map. False is a value (a choice between yes and no).
func blank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case int:
		return x == 0
	case int64:
		return x == 0
	case float64:
		return x == 0
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// boolish reports a yes/no field, whose absence means no.
func boolish(a, b any) bool {
	_, x := a.(bool)
	_, y := b.(bool)
	return x || y
}

// mergeDefault is the choice a merge makes for a field both fill: the
// survivor's, except where the merged record's value is the stronger one
// (Dream 100 over another category, the closer tier, the newer consent),
// and both texts for notes.
func mergeDefault(key string, keep, other any) string {
	switch key {
	case "segment":
		if other == string(SegmentDream100) {
			return MergeOther
		}
	case "tier":
		k, _ := keep.(int)
		o, _ := other.(int)
		if o > 0 && (k == 0 || o < k) {
			return MergeOther
		}
	}
	if textKeys[key] {
		return MergeBoth
	}
	km, ok1 := keep.(map[string]any)
	om, ok2 := other.(map[string]any)
	if ok1 && ok2 {
		ka, _ := km["at"].(string)
		oa, _ := om["at"].(string)
		if oa > ka {
			return MergeOther
		}
	}
	return MergeKeep
}

// MergeConflicts lists the fields keep and other both fill differently,
// in key order. Both are records of the same type (Company or Person).
func MergeConflicts(keep, other any) []MergeField {
	km, om := flatYAML(keep), flatYAML(other)
	keys := map[string]bool{}
	for k := range km {
		keys[k] = true
	}
	for k := range om {
		keys[k] = true
	}
	out := []MergeField{}
	for k := range keys {
		if fixedKeys[k] {
			continue
		}
		kv, ov := km[k], om[k]
		if boolish(kv, ov) {
			kb, _ := kv.(bool)
			ob, _ := ov.(bool)
			if kb != ob {
				out = append(out, MergeField{Key: k, Keep: kb, Other: ob, Default: MergeKeep})
			}
			continue
		}
		if blank(kv) || blank(ov) || reflect.DeepEqual(kv, ov) {
			continue
		}
		_, text := ov.(string)
		out = append(out, MergeField{Key: k, Keep: kv, Other: ov, Default: mergeDefault(k, kv, ov), Both: textKeys[k] && text})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// mergeFlat folds other into keep, field by field, by the choices (a key
// without one takes its default). It refuses a choice that names no
// conflicting field or is not keep, other or both where both is allowed.
func mergeFlat(keep, other any, choices map[string]string, out any) error {
	km, om := flatYAML(keep), flatYAML(other)
	conflicts := map[string]MergeField{}
	for _, f := range MergeConflicts(keep, other) {
		conflicts[f.Key] = f
	}
	for k, c := range choices {
		f, ok := conflicts[k]
		if !ok {
			if c == MergeKeep || c == "" {
				continue // the field agrees now: nothing to choose
			}
			return fmt.Errorf("field %q is not one both records fill differently", k)
		}
		if c != MergeKeep && c != MergeOther && (c != MergeBoth || !f.Both) {
			return fmt.Errorf("the choice for %q is %s", k, map[bool]string{true: "keep, other or both", false: "keep or other"}[f.Both])
		}
	}
	res := map[string]any{}
	for k, v := range km {
		res[k] = v
	}
	for k, ov := range om {
		if fixedKeys[k] {
			continue
		}
		if f, ok := conflicts[k]; ok {
			c := choices[k]
			if c == "" {
				c = f.Default
			}
			switch c {
			case MergeOther:
				res[k] = ov
			case MergeBoth:
				res[k] = strings.TrimSpace(fmt.Sprint(km[k])) + "\n\n" + strings.TrimSpace(fmt.Sprint(ov))
			}
			continue
		}
		if blank(km[k]) && !blank(ov) {
			res[k] = ov
		}
	}
	return fromFlat(res, out)
}

// joinStrings joins two lists, the first's order first, without blanks or
// repeats (compared by key).
func joinStrings(key func(string) string, lists ...[]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range lists {
		for _, s := range l {
			k := key(strings.TrimSpace(s))
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func joinIDs(lists ...[]string) []string {
	return joinStrings(func(s string) string { return s }, lists...)
}

func joinInts(skip int, lists ...[]int) []int {
	var out []int
	for _, l := range lists {
		for _, x := range l {
			if x != 0 && x != skip && !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
	}
	return out
}

func joinProvenance(keep, other map[string]Provenance) map[string]Provenance {
	if len(keep)+len(other) == 0 {
		return nil
	}
	out := map[string]Provenance{}
	for k, v := range other {
		out[k] = v
	}
	for k, v := range keep {
		out[k] = v
	}
	return out
}

// earlier is the earlier of two creation stamps, with its author.
func earlier(at1, by1, at2, by2 string) (string, string) {
	if at1 == "" || (at2 != "" && at2 < at1) {
		return at2, by2
	}
	return at1, by1
}

// MergeCompany folds other into keep by the choices: the record the
// survivor becomes. Tags and integrators are joined, the merged company's
// id and Pipedrive id become the survivor's aliases.
func MergeCompany(keep, other Company, choices map[string]string) (Company, error) {
	var out Company
	if err := mergeFlat(keep, other, choices, &out); err != nil {
		return Company{}, err
	}
	out.ID, out.Version = keep.ID, ""
	out.Tags = joinStrings(strings.ToLower, keep.Tags, other.Tags)
	out.Integrators = nil
	seen := map[string]bool{}
	for _, l := range append(append([]IntegratorLink(nil), keep.Integrators...), other.Integrators...) {
		if l.CompanyID == other.ID {
			l.CompanyID = keep.ID
		}
		if l.CompanyID == keep.ID {
			continue // a company does not buy through itself
		}
		k := l.CompanyID
		if k == "" {
			k = "name:" + Fold(l.Name)
		}
		if !seen[k] {
			seen[k] = true
			out.Integrators = append(out.Integrators, l)
		}
	}
	out.Provenance = joinProvenance(keep.Provenance, other.Provenance)
	out.CreatedAt, out.CreatedBy = earlier(keep.CreatedAt, keep.CreatedBy, other.CreatedAt, other.CreatedBy)
	out.Prepared = keep.Prepared
	out.Pipedrive, out.PipedriveID = keep.Pipedrive, keep.PipedriveID
	if out.PipedriveID == 0 {
		out.PipedriveID = other.PipedriveID
	}
	if out.Pipedrive == nil {
		out.Pipedrive = other.Pipedrive
	}
	out.MergedIDs = joinIDs(keep.MergedIDs, []string{other.ID}, other.MergedIDs)
	out.PipedriveIDs = joinInts(out.PipedriveID, keep.PipedriveIDs, []int{keep.PipedriveID, other.PipedriveID}, other.PipedriveIDs)
	return out, nil
}

// MergePerson folds other into keep by the choices: the record the
// survivor becomes. Every address and number of both stays (the chosen
// ones as the main ones), as do the tags and past employers; the merged
// person's id and Pipedrive id become the survivor's aliases.
func MergePerson(keep, other Person, choices map[string]string) (Person, error) {
	var out Person
	if err := mergeFlat(keep, other, choices, &out); err != nil {
		return Person{}, err
	}
	out.ID, out.Version = keep.ID, ""
	out.Tags = joinStrings(strings.ToLower, keep.Tags, other.Tags)
	out.Emails = joinStrings(strings.ToLower, []string{keep.Email, other.Email}, keep.Emails, other.Emails)
	out.Emails = slices.DeleteFunc(out.Emails, func(s string) bool { return strings.EqualFold(s, strings.TrimSpace(out.Email)) })
	digits := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			if r >= '0' && r <= '9' {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	out.Phones = joinStrings(digits, []string{keep.Phone, other.Phone}, keep.Phones, other.Phones)
	out.Phones = slices.DeleteFunc(out.Phones, func(s string) bool { return digits(s) == digits(out.Phone) })
	out.History = nil
	for _, h := range append(append([]Employment(nil), keep.History...), other.History...) {
		if !slices.ContainsFunc(out.History, func(x Employment) bool { return reflect.DeepEqual(x, h) }) {
			out.History = append(out.History, h)
		}
	}
	out.Provenance = joinProvenance(keep.Provenance, other.Provenance)
	out.CreatedAt, out.CreatedBy = earlier(keep.CreatedAt, keep.CreatedBy, other.CreatedAt, other.CreatedBy)
	out.Prepared = keep.Prepared
	out.PipedriveID = keep.PipedriveID
	if out.PipedriveID == 0 {
		out.PipedriveID = other.PipedriveID
	}
	out.MergedIDs = joinIDs(keep.MergedIDs, []string{other.ID}, other.MergedIDs)
	out.PipedriveIDs = joinInts(out.PipedriveID, keep.PipedriveIDs, []int{keep.PipedriveID, other.PipedriveID}, other.PipedriveIDs)
	return out, nil
}

// MergeMoves are the records a merge changes besides the survivor: each
// changed record as it becomes, and the sequences it removes (a sequence
// is stored by its company's id, so moving one removes the old file).
type MergeMoves struct {
	Companies   []Company
	People      []Person
	Deals       []Deal
	Activities  []Activity
	Notes       []Note
	Mail        []MailThread
	Files       []File
	Touches     []Touch
	Signals     []Signal
	Events      []Event
	Content     []Content
	Submissions []Submission
	Sequences   []Sequence
	Drafts      []Draft
	// DeleteSequences are the merged company's sequence, moved or folded
	// into the survivor's.
	DeleteSequences []string
}

// Counts are how many records of each kind move, for the preview; a kind
// nothing moves in is left out.
func (m MergeMoves) Counts() map[string]int {
	out := map[string]int{}
	put := func(k string, n int) {
		if n > 0 {
			out[k] = n
		}
	}
	put("companies", len(m.Companies))
	put("people", len(m.People))
	put("deals", len(m.Deals))
	put("activities", len(m.Activities))
	put("notes", len(m.Notes))
	put("mail", len(m.Mail))
	put("files", len(m.Files))
	put("touches", len(m.Touches))
	put("signals", len(m.Signals))
	put("events", len(m.Events))
	put("content", len(m.Content))
	put("submissions", len(m.Submissions))
	put("sequences", len(m.Sequences))
	put("drafts", len(m.Drafts))
	return out
}

// swapIDs replaces from with to in a list, without repeating to; ok is
// false when from was not in it.
func swapIDs(ids []string, from, to string) ([]string, bool) {
	if !slices.Contains(ids, from) {
		return ids, false
	}
	var out []string
	for _, x := range ids {
		if x == from {
			x = to
		}
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out, true
}

// swapID replaces from with to in one link.
func swapID(id *string, from, to string) bool {
	if *id == from && from != "" {
		*id = to
		return true
	}
	return false
}

// refKeys are the keys of an entity's custom fields that hold a company
// (or a person).
func refKeys(defs []FieldDef, entity FieldEntity, t FieldType) []string {
	var out []string
	for _, f := range defs {
		if f.Entity == entity && f.Type == t {
			out = append(out, f.Key)
		}
	}
	return out
}

// swapFields replaces from with to in the reference fields of a record's
// custom field values; the map is copied before it is changed.
func swapFields(fields *map[string]any, keys []string, from, to string) bool {
	changed := false
	var out map[string]any
	for _, k := range keys {
		v, ok := (*fields)[k]
		if !ok {
			continue
		}
		var nv any
		switch x := v.(type) {
		case string:
			if x == from {
				nv = to
			}
		case []any:
			var ids []string
			hit := false
			for _, e := range x {
				s := fmt.Sprint(e)
				hit = hit || s == from
				ids = append(ids, s)
			}
			if hit {
				ids, _ = swapIDs(ids, from, to)
				l := make([]any, len(ids))
				for i, s := range ids {
					l[i] = s
				}
				nv = l
			}
		}
		if nv == nil {
			continue
		}
		if out == nil {
			out = make(map[string]any, len(*fields))
			for k2, v2 := range *fields {
				out[k2] = v2
			}
		}
		out[k] = nv
		changed = true
	}
	if changed {
		*fields = out
	}
	return changed
}

// RelinkCompany moves every link to company from onto company to: the
// people who work or worked there, the deals (as the account or the
// partner), tasks, notes, mail, files, touches, signals, events, content,
// form submissions, the outreach sequence and its drafts, integrator
// links and company fields. d holds the survivor as it is after the
// merge; from itself is left out (it is deleted).
func RelinkCompany(d Dataset, from, to string) MergeMoves {
	var m MergeMoves
	defs := d.CRM.Config.Fields
	coKeys := func(e FieldEntity) []string { return refKeys(defs, e, FieldCompany) }
	for _, x := range d.Companies {
		if x.ID == from {
			continue
		}
		hit := false
		if len(x.Integrators) > 0 {
			ls := append([]IntegratorLink(nil), x.Integrators...)
			for i := range ls {
				hit = swapID(&ls[i].CompanyID, from, to) || hit
			}
			x.Integrators = ls
		}
		hit = swapFields(&x.Fields, coKeys(EntityCompany), from, to) || hit
		if hit {
			m.Companies = append(m.Companies, x)
		}
	}
	for _, x := range d.People {
		hit := swapID(&x.CompanyID, from, to)
		if len(x.History) > 0 {
			hs := append([]Employment(nil), x.History...)
			for i := range hs {
				hit = swapID(&hs[i].CompanyID, from, to) || hit
			}
			x.History = hs
		}
		hit = swapFields(&x.Fields, coKeys(EntityPerson), from, to) || hit
		if hit {
			m.People = append(m.People, x)
		}
	}
	for _, x := range d.CRM.Deals {
		hit := swapID(&x.CompanyID, from, to)
		hit = swapID(&x.PartnerCompanyID, from, to) || hit
		hit = swapFields(&x.Fields, coKeys(EntityDeal), from, to) || hit
		if hit {
			m.Deals = append(m.Deals, x)
		}
	}
	for _, x := range d.CRM.Activities {
		if swapID(&x.CompanyID, from, to) {
			m.Activities = append(m.Activities, x)
		}
	}
	for _, x := range d.CRM.Notes {
		if swapID(&x.CompanyID, from, to) {
			m.Notes = append(m.Notes, x)
		}
	}
	for _, x := range d.CRM.Mail {
		if swapID(&x.CompanyID, from, to) {
			m.Mail = append(m.Mail, x)
		}
	}
	for _, x := range d.CRM.Files {
		if swapID(&x.CompanyID, from, to) {
			m.Files = append(m.Files, x)
		}
	}
	for _, x := range d.Touches {
		if swapID(&x.CompanyID, from, to) {
			m.Touches = append(m.Touches, x)
		}
	}
	for _, x := range d.Signals {
		if swapID(&x.CompanyID, from, to) {
			m.Signals = append(m.Signals, x)
		}
	}
	for _, x := range d.Events {
		if ids, ok := swapIDs(x.CompanyIDs, from, to); ok {
			x.CompanyIDs = ids
			m.Events = append(m.Events, x)
		}
	}
	for _, x := range d.Content {
		if ids, ok := swapIDs(x.CompanyIDs, from, to); ok {
			x.CompanyIDs = ids
			m.Content = append(m.Content, x)
		}
	}
	for _, x := range d.CRM.Submissions {
		if swapID(&x.CompanyID, from, to) {
			m.Submissions = append(m.Submissions, x)
		}
	}
	for _, x := range d.Drafts {
		if swapID(&x.CompanyID, from, to) {
			m.Drafts = append(m.Drafts, x)
		}
	}
	relinkSequence(d, from, to, &m)
	return m
}

// relinkSequence moves the merged company's outreach sequence to the
// survivor. When both have one, the live one stays (the survivor's when
// both or neither are live) and takes in the other's history and the
// people it tried, who declined or bounced.
func relinkSequence(d Dataset, from, to string, m *MergeMoves) {
	var old, cur *Sequence
	for i := range d.Sequences {
		switch d.Sequences[i].CompanyID {
		case from:
			old = &d.Sequences[i]
		case to:
			cur = &d.Sequences[i]
		}
	}
	if old == nil {
		return
	}
	m.DeleteSequences = append(m.DeleteSequences, from)
	if cur == nil {
		s := *old
		s.CompanyID = to
		m.Sequences = append(m.Sequences, s)
		return
	}
	kept, folded := *cur, *old
	if folded.Status == SeqActive && kept.Status != SeqActive {
		kept, folded = folded, kept
	}
	kept.CompanyID = to
	kept.Tried = joinIDs(kept.Tried, folded.Tried)
	kept.Declined = joinIDs(kept.Declined, folded.Declined)
	kept.Bounced = joinIDs(kept.Bounced, folded.Bounced)
	kept.History = append(append([]SeqEvent(nil), kept.History...), folded.History...)
	sort.SliceStable(kept.History, func(i, j int) bool { return kept.History[i].At < kept.History[j].At })
	m.Sequences = append(m.Sequences, kept)
}

// RelinkPerson moves every link to person from onto person to: the deals
// (as a person on it, the main contact and the roles), tasks, notes,
// mail, files, touches, signals, events, content, form submissions,
// outreach sequences and their drafts, and person fields. d holds the
// survivor as it is after the merge; from itself is left out.
func RelinkPerson(d Dataset, from, to string) MergeMoves {
	var m MergeMoves
	defs := d.CRM.Config.Fields
	peKeys := func(e FieldEntity) []string { return refKeys(defs, e, FieldPerson) }
	for _, x := range d.Companies {
		if swapFields(&x.Fields, peKeys(EntityCompany), from, to) {
			m.Companies = append(m.Companies, x)
		}
	}
	for _, x := range d.People {
		if x.ID != from && swapFields(&x.Fields, peKeys(EntityPerson), from, to) {
			m.People = append(m.People, x)
		}
	}
	relinkPersonDeals(d, peKeys(EntityDeal), from, to, &m)
	for _, x := range d.CRM.Activities {
		if ids, ok := swapIDs(x.PersonIDs, from, to); ok {
			x.PersonIDs = ids
			m.Activities = append(m.Activities, x)
		}
	}
	for _, x := range d.CRM.Notes {
		if ids, ok := swapIDs(x.PersonIDs, from, to); ok {
			x.PersonIDs = ids
			m.Notes = append(m.Notes, x)
		}
	}
	for _, x := range d.CRM.Mail {
		if ids, ok := swapIDs(x.PersonIDs, from, to); ok {
			x.PersonIDs = ids
			m.Mail = append(m.Mail, x)
		}
	}
	for _, x := range d.CRM.Files {
		if ids, ok := swapIDs(x.PersonIDs, from, to); ok {
			x.PersonIDs = ids
			m.Files = append(m.Files, x)
		}
	}
	for _, x := range d.Touches {
		if swapID(&x.PersonID, from, to) {
			m.Touches = append(m.Touches, x)
		}
	}
	for _, x := range d.Signals {
		if swapID(&x.PersonID, from, to) {
			m.Signals = append(m.Signals, x)
		}
	}
	for _, x := range d.Events {
		if ids, ok := swapIDs(x.PersonIDs, from, to); ok {
			x.PersonIDs = ids
			m.Events = append(m.Events, x)
		}
	}
	for _, x := range d.Content {
		if ids, ok := swapIDs(x.PersonIDs, from, to); ok {
			x.PersonIDs = ids
			m.Content = append(m.Content, x)
		}
	}
	for _, x := range d.CRM.Submissions {
		if swapID(&x.PersonID, from, to) {
			m.Submissions = append(m.Submissions, x)
		}
	}
	for _, x := range d.Drafts {
		if swapID(&x.PersonID, from, to) {
			m.Drafts = append(m.Drafts, x)
		}
	}
	relinkPersonSequences(d, from, to, &m)
	return m
}

// relinkPersonDeals moves a person's places on the deals: on the deal,
// as the main contact, their roles and the deal fields naming them.
func relinkPersonDeals(d Dataset, keys []string, from, to string, m *MergeMoves) {
	for _, x := range d.CRM.Deals {
		ids, hit := swapIDs(x.PersonIDs, from, to)
		x.PersonIDs = ids
		hit = swapID(&x.PrimaryPersonID, from, to) || hit
		if roles, ok := x.PersonRoles[from]; ok {
			rs := make(map[string][]string, len(x.PersonRoles))
			for k, v := range x.PersonRoles {
				rs[k] = v
			}
			delete(rs, from)
			rs[to] = joinIDs(rs[to], roles)
			x.PersonRoles = rs
			hit = true
		}
		hit = swapFields(&x.Fields, keys, from, to) || hit
		if hit {
			m.Deals = append(m.Deals, x)
		}
	}
}

// relinkPersonSequences moves a person's places in the outreach
// sequences: the current person, the people tried, declined or bounced,
// the history and a graph playbook's positions.
func relinkPersonSequences(d Dataset, from, to string, m *MergeMoves) {
	for _, x := range d.Sequences {
		hit := swapID(&x.PersonID, from, to)
		for _, l := range []*[]string{&x.Tried, &x.Declined, &x.Bounced} {
			if ids, ok := swapIDs(*l, from, to); ok {
				*l, hit = ids, true
			}
		}
		if len(x.History) > 0 {
			hs := append([]SeqEvent(nil), x.History...)
			for i := range hs {
				hit = swapID(&hs[i].PersonID, from, to) || hit
			}
			x.History = hs
		}
		if slices.ContainsFunc(x.People, func(p SeqPerson) bool { return p.PersonID == from }) {
			// The survivor keeps their own position; the merged person's
			// becomes theirs only when they had none.
			has := slices.ContainsFunc(x.People, func(p SeqPerson) bool { return p.PersonID == to })
			var ps []SeqPerson
			for _, p := range x.People {
				if p.PersonID == from {
					if has {
						continue
					}
					p.PersonID = to
				}
				ps = append(ps, p)
			}
			x.People, hit = ps, true
		}
		if hit {
			m.Sequences = append(m.Sequences, x)
		}
	}
}

// RelinkDuplicates is the list of possible duplicates after merging from
// into to: the pairs of the two are settled and leave the list; a pair of
// from with a third record becomes the survivor's, unless the survivor
// already has a pair with it.
func RelinkDuplicates(list []Duplicate, kind, from, to, toName string) []Duplicate {
	out := []Duplicate{}
	has := func(a, b string) bool {
		return slices.ContainsFunc(out, func(x Duplicate) bool {
			return x.Kind == kind && ((x.ID == a && x.OfID == b) || (x.ID == b && x.OfID == a))
		})
	}
	for _, x := range list {
		if x.Kind == kind {
			if x.ID == from {
				x.ID, x.Name, x.PipedriveID = to, toName, 0
			}
			if x.OfID == from {
				x.OfID, x.OfName = to, toName
			}
			if x.ID == x.OfID || has(x.ID, x.OfID) {
				continue
			}
		}
		out = append(out, x)
	}
	return out
}

// DuplicateCandidate is a pair of records that may be the same: from the
// list on file (an import kept them apart) or found by the live check.
type DuplicateCandidate struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	OfID   string `json:"of_id"`
	Name   string `json:"name"`
	OfName string `json:"of_name"`
	// Reason is what they share: domain, name, email or linkedin; Value
	// the shared value.
	Reason string `json:"reason"`
	Value  string `json:"value,omitempty"`
	// Source is "pipedrive" for a pair the import listed, "live" for one
	// the check found.
	Source    string `json:"source"`
	Dismissed bool   `json:"dismissed,omitempty"`
}

// PairKey names a pair whatever its order.
func PairKey(kind, a, b string) string {
	if b < a {
		a, b = b, a
	}
	return kind + "|" + a + "|" + b
}

// personNameKey is the comparable form of a person's name.
func personNameKey(s string) string { return strings.Join(strings.Fields(Fold(s)), " ") }

// FindDuplicates lists the pairs of companies (kind "company") or people
// ("person") that may be the same record: the pairs on file whose records
// both exist, then the pairs the live check finds (companies with the same
// domain or the same name without the legal form; people with a common
// address, the same LinkedIn profile, or the same name at the same
// company). A pair is listed once; a dismissed pair is marked.
func FindDuplicates(d Dataset, kind string) []DuplicateCandidate {
	names := map[string]string{}
	switch kind {
	case "company":
		for _, c := range d.Companies {
			names[c.ID] = c.Name
		}
	case "person":
		for _, p := range d.People {
			names[p.ID] = p.Name
		}
	default:
		return nil
	}
	out := []DuplicateCandidate{}
	at := map[string]int{}
	add := func(c DuplicateCandidate) {
		_, ok1 := names[c.ID]
		_, ok2 := names[c.OfID]
		if !ok1 || !ok2 || c.ID == c.OfID {
			return
		}
		k := PairKey(kind, c.ID, c.OfID)
		if i, ok := at[k]; ok {
			out[i].Dismissed = out[i].Dismissed || c.Dismissed
			return
		}
		c.Kind, c.Name, c.OfName = kind, names[c.ID], names[c.OfID]
		at[k] = len(out)
		out = append(out, c)
	}
	for _, x := range d.CRM.Duplicates {
		if x.Kind != kind {
			continue
		}
		src := x.Source
		if src == "" {
			src = "pipedrive"
		}
		add(DuplicateCandidate{ID: x.ID, OfID: x.OfID, Reason: x.Reason, Value: x.Value, Source: src, Dismissed: x.Dismissed})
	}
	// groups pairs every record of a key with the first one of it.
	groups := func(reason string, keys map[string][]string, value map[string]string) {
		ks := make([]string, 0, len(keys))
		for k := range keys {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			ids := keys[k]
			for _, id := range ids[1:] {
				add(DuplicateCandidate{ID: id, OfID: ids[0], Reason: reason, Value: value[k], Source: "live"})
			}
		}
	}
	collect := func(m map[string][]string, val map[string]string, key, shown, id string) {
		if key == "" || slices.Contains(m[key], id) {
			return
		}
		m[key] = append(m[key], id)
		if _, ok := val[key]; !ok {
			val[key] = shown
		}
	}
	if kind == "company" {
		byDom, byName, val := map[string][]string{}, map[string][]string{}, map[string]string{}
		for _, c := range d.Companies {
			collect(byDom, val, NormalizeDomain(c.Domain), NormalizeDomain(c.Domain), c.ID)
			if k := NameKey(c.Name); k != "" {
				collect(byName, val, "name:"+k, c.Name, c.ID)
			}
		}
		groups("domain", byDom, val)
		groups("name", byName, val)
	} else {
		byEmail, byLI, byName, val := map[string][]string{}, map[string][]string{}, map[string][]string{}, map[string]string{}
		for _, p := range d.People {
			for _, e := range append([]string{p.Email}, p.Emails...) {
				if n, ok := NormalizeEmail(strings.ToLower(e)); ok {
					collect(byEmail, val, n, n, p.ID)
				}
			}
			if k := LinkedInKey(p.LinkedIn); k != "" {
				collect(byLI, val, "li:"+k, p.LinkedIn, p.ID)
			}
			if k := personNameKey(p.Name); k != "" && strings.Contains(k, " ") {
				collect(byName, val, "name:"+k+"|"+p.CompanyID, p.Name, p.ID)
			}
		}
		groups("email", byEmail, val)
		groups("linkedin", byLI, val)
		groups("name", byName, val)
	}
	return out
}

// DismissDuplicates marks the pairs as different records in the list on
// file, adding the pairs the live check found. It reports how many pairs
// it marked.
func DismissDuplicates(list []Duplicate, pairs []DuplicateCandidate, at string) ([]Duplicate, int) {
	out := append([]Duplicate(nil), list...)
	n := 0
	for _, p := range pairs {
		k := PairKey(p.Kind, p.ID, p.OfID)
		found := false
		for i := range out {
			if PairKey(out[i].Kind, out[i].ID, out[i].OfID) == k {
				found = true
				if !out[i].Dismissed {
					out[i].Dismissed = true
					n++
				}
			}
		}
		if !found {
			out = append(out, Duplicate{Kind: p.Kind, ID: p.ID, OfID: p.OfID, Name: p.Name, OfName: p.OfName,
				Reason: p.Reason, Value: p.Value, Source: "live", At: at, Dismissed: true})
			n++
		}
	}
	return out, n
}
