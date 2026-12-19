package service

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Merging duplicate companies and people (docs/design/crm.md, "Duplicates
// and merging"; the rules are pkg/sales/merge.go). A merge is one
// read-modify-write: it checks the versions the screen loaded, folds the
// merged record into the survivor, moves every link to the survivor,
// settles the pairs of possible duplicates and writes one undo entry, all
// in one commit. Reverting the entry from the Trash puts everything back.

// MergeInput is a merge: which record stays (KeepID), which one is folded
// into it (OtherID), the versions the screen loaded (a change since is a
// conflict) and the choice for each field both fill differently.
type MergeInput struct {
	Kind         string            `json:"kind" jsonschema:"company or person"`
	KeepID       string            `json:"keep_id" jsonschema:"the record that stays"`
	OtherID      string            `json:"other_id" jsonschema:"the record folded into it and removed"`
	KeepVersion  string            `json:"keep_version,omitempty"`
	OtherVersion string            `json:"other_version,omitempty"`
	Choices      map[string]string `json:"choices,omitempty" jsonschema:"field key to keep, other or both; a field left out takes its default"`
}

// MergeFieldView is a field both records fill differently, with its label
// and both values as text.
type MergeFieldView struct {
	model.MergeField
	Label     string `json:"label"`
	KeepText  string `json:"keep_text"`
	OtherText string `json:"other_text"`
}

// MergePreview is what a merge of two records would do: both records as
// they are now (with their versions), the fields to choose, the survivor
// as the default choices make it and how many records of each kind move.
type MergePreview struct {
	Kind   string           `json:"kind"`
	Keep   any              `json:"keep"`
	Other  any              `json:"other"`
	Fields []MergeFieldView `json:"fields"`
	Result any              `json:"result"`
	Moves  map[string]int   `json:"moves"`
	// Pairs are the pairs of possible duplicates the merge settles.
	Pairs int `json:"pairs"`
	// URL is the merge screen with the two records (absolute when the
	// application's address is known).
	URL string `json:"url"`
}

// MergeResult is what a merge did.
type MergeResult struct {
	ID      string         `json:"id"`
	Version string         `json:"version"`
	UndoID  string         `json:"undo_id"`
	Moves   map[string]int `json:"moves"`
}

// mergeLabels name the built-in fields on the merge screen.
var mergeLabels = map[string]string{
	"linkedin": "LinkedIn", "apollo_id": "Apollo ID", "revenue_usd": "Revenue (USD)", "company_id": "Company",
	"legal_basis": "Legal basis", "excluded": "Excluded from the work", "pending_consent": "Consent awaiting confirmation",
	"snoozed": "Snoozed", "post": "Post to comment on", "researched_at": "Researched on", "people_checked_at": "People checked on",
	"segment": "Category", "email": "Main email", "phone": "Main phone", "timezone": "Time zone", "alumni": "Left the company",
}

func mergeLabel(defs []model.FieldDef, entity model.FieldEntity, key string) string {
	if k, ok := strings.CutPrefix(key, "fields."); ok {
		for _, f := range defs {
			if f.Entity == entity && f.Key == k {
				return f.Label
			}
		}
		key = k
	}
	if l, ok := mergeLabels[key]; ok {
		return l
	}
	l := strings.ReplaceAll(key, "_", " ")
	return strings.ToUpper(l[:1]) + l[1:]
}

// mergeText writes a field's value for people: names for company ids,
// Yes/No, the parts of a record such as a consent.
func mergeText(d model.Dataset, key string, v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "Yes"
		}
		return "No"
	case string:
		if key == "company_id" {
			if c, ok := findCompany(d, x); ok {
				return c.Name
			}
		}
		return x
	case []any:
		var parts []string
		for _, e := range x {
			parts = append(parts, mergeText(d, "", e))
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			if t := mergeText(d, k, x[k]); t != "" {
				parts = append(parts, strings.ReplaceAll(k, "_", " ")+": "+t)
			}
		}
		return strings.Join(parts, "; ")
	}
	return fmt.Sprint(v)
}

// mergePair finds the two records of a merge in d by their own ids.
func mergePair(d model.Dataset, in MergeInput) (keep, other any, entity model.FieldEntity, err error) {
	if in.KeepID == "" || in.OtherID == "" {
		return nil, nil, "", invalid("Choose the record to keep and the record to merge into it.")
	}
	if in.KeepID == in.OtherID {
		return nil, nil, "", invalid("A record cannot be merged with itself.")
	}
	switch in.Kind {
	case "company":
		k, ok1 := findCompany(d, in.KeepID)
		if !ok1 {
			return nil, nil, "", NotFound("company", in.KeepID)
		}
		o, ok2 := findCompany(d, in.OtherID)
		if !ok2 {
			return nil, nil, "", NotFound("company", in.OtherID)
		}
		return k, o, model.EntityCompany, nil
	case "person":
		var k, o *model.Person
		for i := range d.People {
			switch d.People[i].ID {
			case in.KeepID:
				k = &d.People[i]
			case in.OtherID:
				o = &d.People[i]
			}
		}
		if k == nil {
			return nil, nil, "", NotFound("person", in.KeepID)
		}
		if o == nil {
			return nil, nil, "", NotFound("person", in.OtherID)
		}
		return *k, *o, model.EntityPerson, nil
	}
	return nil, nil, "", invalid("kind is company or person")
}

// mergePlan is a merge worked out on the data: the survivor, the moves
// and the pairs list after it.
type mergePlan struct {
	keep, other, result any
	keepName, otherName string
	moves               model.MergeMoves
	dups                []model.Duplicate
}

// planMerge works a merge out on d without writing it.
func planMerge(d model.Dataset, in MergeInput) (mergePlan, error) {
	keep, other, _, err := mergePair(d, in)
	if err != nil {
		return mergePlan{}, err
	}
	p := mergePlan{keep: keep, other: other}
	switch k := keep.(type) {
	case model.Company:
		o := other.(model.Company)
		res, err := model.MergeCompany(k, o, in.Choices)
		if err != nil {
			return mergePlan{}, invalid("%s", err.Error())
		}
		d2 := d
		d2.Companies = nil
		for _, c := range d.Companies {
			switch c.ID {
			case k.ID:
				d2.Companies = append(d2.Companies, res)
			case o.ID:
			default:
				d2.Companies = append(d2.Companies, c)
			}
		}
		p.moves = model.RelinkCompany(d2, o.ID, k.ID)
		if i := slices.IndexFunc(p.moves.Companies, func(c model.Company) bool { return c.ID == k.ID }); i >= 0 {
			res = p.moves.Companies[i]
			p.moves.Companies = slices.Delete(p.moves.Companies, i, i+1)
		}
		p.result, p.keepName, p.otherName = res, k.Name, o.Name
		p.dups = model.RelinkDuplicates(d.CRM.Duplicates, "company", o.ID, k.ID, res.Name)
	case model.Person:
		o := other.(model.Person)
		res, err := model.MergePerson(k, o, in.Choices)
		if err != nil {
			return mergePlan{}, invalid("%s", err.Error())
		}
		d2 := d
		d2.People = nil
		for _, x := range d.People {
			switch x.ID {
			case k.ID:
				d2.People = append(d2.People, res)
			case o.ID:
			default:
				d2.People = append(d2.People, x)
			}
		}
		p.moves = model.RelinkPerson(d2, o.ID, k.ID)
		if i := slices.IndexFunc(p.moves.People, func(x model.Person) bool { return x.ID == k.ID }); i >= 0 {
			res = p.moves.People[i]
			p.moves.People = slices.Delete(p.moves.People, i, i+1)
		}
		p.result, p.keepName, p.otherName = res, k.Name, o.Name
		p.dups = model.RelinkDuplicates(d.CRM.Duplicates, "person", o.ID, k.ID, res.Name)
	}
	return p, nil
}

// withVersion is a record with its version set, as the CRM routes show it.
func withVersion(x any) any {
	switch r := x.(type) {
	case model.Company:
		r.Version = store.Version(r)
		return r
	case model.Person:
		r.Version = store.Version(r)
		return r
	}
	return x
}

// MergePreview works out a merge of two records with the default choices
// (or the ones given) without writing anything.
func (s *Service) MergePreview(in MergeInput) (MergePreview, error) {
	d := s.store.Data()
	p, err := planMerge(d, in)
	if err != nil {
		return MergePreview{}, err
	}
	entity := model.EntityCompany
	if in.Kind == "person" {
		entity = model.EntityPerson
	}
	out := MergePreview{Kind: in.Kind, Keep: withVersion(p.keep), Other: withVersion(p.other), Result: p.result,
		Moves: p.moves.Counts(), Fields: []MergeFieldView{}, URL: strings.TrimRight(s.PublicURL, "/") + mergeURL(in.Kind, in.KeepID, in.OtherID)}
	for _, f := range model.MergeConflicts(p.keep, p.other) {
		out.Fields = append(out.Fields, MergeFieldView{MergeField: f, Label: mergeLabel(d.CRM.Config.Fields, entity, f.Key),
			KeepText: mergeText(d, f.Key, f.Keep), OtherText: mergeText(d, f.Key, f.Other)})
	}
	for _, x := range d.CRM.Duplicates {
		if x.Kind == in.Kind && model.PairKey(x.Kind, x.ID, x.OfID) == model.PairKey(in.Kind, in.KeepID, in.OtherID) {
			out.Pairs++
		}
	}
	return out, nil
}

// mergeURL is the merge screen's address for two records.
func mergeURL(kind, keep, other string) string {
	tab := "accounts"
	if kind == "person" {
		tab = "contacts"
	}
	return "/crm/" + tab + "/merge?keep=" + keep + "&other=" + other
}

// Merge folds one company or person into another, moves every link to the
// survivor and writes one undo entry, in one commit. A record changed
// since the version the screen loaded is a conflict.
func (s *Service) Merge(actor string, in MergeInput) (MergeResult, error) {
	var out MergeResult
	err := s.store.UpdateTx(actor, "merge "+in.Kind, func(tx *store.Tx) (store.Change, error) {
		d := *tx.Data
		keep, other, _, err := mergePair(d, in)
		if err != nil {
			return store.Change{}, err
		}
		for _, c := range []struct {
			id, base string
			rec      any
		}{{in.KeepID, in.KeepVersion, keep}, {in.OtherID, in.OtherVersion, other}} {
			if c.base != "" && c.base != store.Version(c.rec) {
				return store.Change{}, &ConflictError{Kind: in.Kind, ID: c.id, By: changedBy(tx, in.Kind, c.id, nil),
					Version: store.Version(c.rec), Current: withVersion(c.rec)}
			}
		}
		p, err := planMerge(d, in)
		if err != nil {
			return store.Change{}, err
		}
		m := p.moves
		ch := store.Change{Companies: m.Companies, People: m.People, Touches: m.Touches, Signals: m.Signals, Events: m.Events,
			Content: m.Content, Sequences: m.Sequences, Drafts: m.Drafts, DeleteSequences: m.DeleteSequences,
			CRM: store.CRMChange{Deals: m.Deals, Activities: m.Activities, Notes: m.Notes, Mail: m.Mail, Files: m.Files, Submissions: m.Submissions}}
		after := model.RecordSet{Companies: m.Companies, People: m.People, Touches: m.Touches, Signals: m.Signals, Deals: m.Deals,
			Activities: m.Activities, Notes: m.Notes, Mail: m.Mail, Files: m.Files, Submissions: m.Submissions, Sequences: m.Sequences,
			Drafts: m.Drafts, Events: m.Events, Content: m.Content}
		switch r := p.result.(type) {
		case model.Company:
			ch.Companies = append([]model.Company{r}, ch.Companies...)
			ch.DeleteCompanies = []string{in.OtherID}
			after.Companies = append([]model.Company{r}, after.Companies...)
			out.Version = store.Version(r)
		case model.Person:
			ch.People = append([]model.Person{r}, ch.People...)
			ch.DeletePeople = []string{in.OtherID}
			after.People = append([]model.Person{r}, after.People...)
			out.Version = store.Version(r)
		}
		before := mergeBefore(d, after, in)
		dupBefore, dupAfter := pairsChanged(d.CRM.Duplicates, p.dups)
		if len(dupBefore)+len(dupAfter) > 0 {
			ch.CRM.Duplicates = &p.dups
		}
		summary := fmt.Sprintf("merge %s %s into %s", in.Kind, p.otherName, p.keepName)
		e := model.UndoEntry{ID: newID(s.Now()), Kind: model.UndoMerge, Entity: in.Kind, RecordID: in.OtherID,
			Title: p.otherName + " into " + p.keepName, Summary: summary, At: s.stamp(), By: actor,
			Before: before, After: after, Count: after.Len(), DuplicatesBefore: dupBefore, DuplicatesAfter: dupAfter}
		ch.CRM.Undo = []model.UndoEntry{e}
		tx.Summary = summary
		out.ID, out.UndoID, out.Moves = in.KeepID, e.ID, m.Counts()
		return ch, nil
	})
	if err != nil {
		return MergeResult{}, err
	}
	return out, nil
}

// mergeBefore are the records a merge changes or removes, as they are in
// d: the two records and the originals of every record it relinks.
func mergeBefore(d model.Dataset, after model.RecordSet, in MergeInput) model.RecordSet {
	want := map[string]bool{in.KeepID: true, in.OtherID: true}
	mark := func(ids ...string) {
		for _, id := range ids {
			want[id] = true
		}
	}
	for _, x := range after.Companies {
		mark(x.ID)
	}
	for _, x := range after.People {
		mark(x.ID)
	}
	for _, x := range after.Touches {
		mark(x.ID)
	}
	for _, x := range after.Signals {
		mark(x.ID)
	}
	for _, x := range after.Deals {
		mark(x.ID)
	}
	for _, x := range after.Activities {
		mark(x.ID)
	}
	for _, x := range after.Notes {
		mark(x.ID)
	}
	for _, x := range after.Mail {
		mark(x.ID)
	}
	for _, x := range after.Files {
		mark(x.ID)
	}
	r := recordsOf(d, want)
	// The two records: only the kind merged (ids of other kinds may
	// collide with them).
	if in.Kind == "company" {
		r.People = slices.DeleteFunc(r.People, func(p model.Person) bool {
			return !slices.ContainsFunc(after.People, func(a model.Person) bool { return a.ID == p.ID })
		})
	} else {
		r.Companies = slices.DeleteFunc(r.Companies, func(c model.Company) bool {
			return !slices.ContainsFunc(after.Companies, func(a model.Company) bool { return a.ID == c.ID })
		})
	}
	ids := func(n int, id func(int) string) map[string]bool {
		m := map[string]bool{}
		for i := 0; i < n; i++ {
			m[id(i)] = true
		}
		return m
	}
	subs := ids(len(after.Submissions), func(i int) string { return after.Submissions[i].ID })
	for _, x := range d.CRM.Submissions {
		if subs[x.ID] {
			r.Submissions = append(r.Submissions, x)
		}
	}
	seqs := ids(len(after.Sequences), func(i int) string { return after.Sequences[i].CompanyID })
	if in.Kind == "company" {
		seqs[in.OtherID] = true
	}
	for _, x := range d.Sequences {
		if seqs[x.CompanyID] {
			r.Sequences = append(r.Sequences, x)
		}
	}
	drafts := ids(len(after.Drafts), func(i int) string { return after.Drafts[i].ID })
	for _, x := range d.Drafts {
		if drafts[x.ID] {
			r.Drafts = append(r.Drafts, x)
		}
	}
	events := ids(len(after.Events), func(i int) string { return after.Events[i].ID })
	for _, x := range d.Events {
		if events[x.ID] {
			r.Events = append(r.Events, x)
		}
	}
	content := ids(len(after.Content), func(i int) string { return after.Content[i].ID })
	for _, x := range d.Content {
		if content[x.ID] {
			r.Content = append(r.Content, x)
		}
	}
	return r
}

// pairsChanged are the pairs of the old list a merge changed or removed,
// and the pairs of the new list it changed or added.
func pairsChanged(old, now []model.Duplicate) (before, after []model.Duplicate) {
	has := func(list []model.Duplicate, x model.Duplicate) bool {
		return slices.ContainsFunc(list, func(y model.Duplicate) bool { return reflect.DeepEqual(x, y) })
	}
	for _, x := range old {
		if !has(now, x) {
			before = append(before, x)
		}
	}
	for _, x := range now {
		if !has(old, x) {
			after = append(after, x)
		}
	}
	return before, after
}

// DuplicatesQuery filters the possible duplicates: of one kind, of one
// record, with or without the dismissed pairs.
type DuplicatesQuery struct {
	Kind      string
	ID        string
	Dismissed bool
}

// Duplicates lists the possible duplicates: the pairs on file and those
// the live check finds, companies first. Dismissed pairs are left out
// unless asked for.
func (s *Service) Duplicates(q DuplicatesQuery) ([]model.DuplicateCandidate, error) {
	kinds := []string{"company", "person"}
	switch q.Kind {
	case "":
	case "company", "person":
		kinds = []string{q.Kind}
	default:
		return nil, invalid("kind is company or person")
	}
	d := s.store.Data()
	out := []model.DuplicateCandidate{}
	for _, k := range kinds {
		for _, c := range model.FindDuplicates(d, k) {
			if (c.Dismissed && !q.Dismissed) || (q.ID != "" && c.ID != q.ID && c.OfID != q.ID) {
				continue
			}
			out = append(out, c)
		}
	}
	return out, nil
}

// DismissInput names the pairs that are different records.
type DismissInput struct {
	Pairs []struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
		OfID string `json:"of_id"`
	} `json:"pairs"`
}

// DismissDuplicates marks pairs as different records: they leave the
// lists of possible duplicates and the live check does not offer them
// again. Each pair must be one the lists show.
func (s *Service) DismissDuplicates(actor string, in DismissInput) (int, error) {
	if len(in.Pairs) == 0 {
		return 0, invalid("Choose the pairs that are different records.")
	}
	n := 0
	err := s.store.UpdateTx(actor, "dismiss possible duplicates", func(tx *store.Tx) (store.Change, error) {
		d := *tx.Data
		found := map[string]model.DuplicateCandidate{}
		for _, k := range []string{"company", "person"} {
			for _, c := range model.FindDuplicates(d, k) {
				found[model.PairKey(k, c.ID, c.OfID)] = c
			}
		}
		var pairs []model.DuplicateCandidate
		for _, p := range in.Pairs {
			c, ok := found[model.PairKey(p.Kind, p.ID, p.OfID)]
			if !ok {
				return store.Change{}, errf(http.StatusNotFound, "pairNotFound",
					"The pair %s and %s is no longer a possible duplicate: one of them was merged or deleted. Reload the list.", p.ID, p.OfID)
			}
			pairs = append(pairs, c)
		}
		list, k := model.DismissDuplicates(d.CRM.Duplicates, pairs, s.stamp())
		n = k
		if k == 0 {
			return store.Change{}, nil
		}
		tx.Summary = fmt.Sprintf("dismiss %s", countOf(k, "possible duplicate", "possible duplicates"))
		return store.Change{CRM: store.CRMChange{Duplicates: &list}}, nil
	})
	return n, err
}

// resolveCompanyID is the id of the company an id names: its own, or the
// survivor's when the id is of a company merged into it.
func resolveCompanyID(d model.Dataset, id string) string {
	if _, ok := findCompany(d, id); ok || id == "" {
		return id
	}
	for _, c := range d.Companies {
		if slices.Contains(c.MergedIDs, id) {
			return c.ID
		}
	}
	return id
}

// resolvePersonID is resolveCompanyID for people.
func resolvePersonID(d model.Dataset, id string) string {
	if id == "" {
		return id
	}
	for _, p := range d.People {
		if p.ID == id {
			return id
		}
	}
	for _, p := range d.People {
		if slices.Contains(p.MergedIDs, id) {
			return p.ID
		}
	}
	return id
}
