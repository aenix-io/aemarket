package service

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The Trash and the activity log (pkg/sales/undo.go): a delete of a
// company, a person, a deal, an activity, a note, a file or a signal, and a
// bulk edit of companies or people, are written together with an undo
// entry holding the records as they were. The Trash lists the deletes for
// 30 days with Restore; the activity log lists the bulk edits for 7 days
// with Revert. Imports are undone by the import's own --undo.

// undoMeta names a reversible change.
type undoMeta struct {
	kind            model.UndoKind
	entity, id, ttl string
}

// recordsOf collects, from the data, the records of the kinds a reversible
// change covers whose ids are in want.
func recordsOf(d model.Dataset, want map[string]bool) model.RecordSet {
	var r model.RecordSet
	pick := func(id string) bool { return want[id] }
	for _, x := range d.Companies {
		if pick(x.ID) {
			r.Companies = append(r.Companies, x)
		}
	}
	for _, x := range d.People {
		if pick(x.ID) {
			r.People = append(r.People, x)
		}
	}
	for _, x := range d.Signals {
		if pick(x.ID) {
			r.Signals = append(r.Signals, x)
		}
	}
	for _, x := range d.Touches {
		if pick(x.ID) {
			r.Touches = append(r.Touches, x)
		}
	}
	for _, x := range d.CRM.Deals {
		if pick(x.ID) {
			r.Deals = append(r.Deals, x)
		}
	}
	for _, x := range d.CRM.Activities {
		if pick(x.ID) {
			r.Activities = append(r.Activities, x)
		}
	}
	for _, x := range d.CRM.Notes {
		if pick(x.ID) {
			r.Notes = append(r.Notes, x)
		}
	}
	for _, x := range d.CRM.Mail {
		if pick(x.ID) {
			r.Mail = append(r.Mail, x)
		}
	}
	for _, x := range d.CRM.Files {
		if pick(x.ID) {
			r.Files = append(r.Files, x)
		}
	}
	return r
}

// touchedIDs are the ids a change puts or removes, of the kinds covered.
func touchedIDs(ch store.Change) map[string]bool {
	ids := map[string]bool{}
	add := func(xs ...string) {
		for _, x := range xs {
			ids[x] = true
		}
	}
	for _, x := range ch.Companies {
		add(x.ID)
	}
	for _, x := range ch.People {
		add(x.ID)
	}
	for _, x := range ch.Signals {
		add(x.ID)
	}
	for _, x := range ch.Touches {
		add(x.ID)
	}
	for _, x := range ch.CRM.Deals {
		add(x.ID)
	}
	for _, x := range ch.CRM.Activities {
		add(x.ID)
	}
	for _, x := range ch.CRM.Notes {
		add(x.ID)
	}
	for _, x := range ch.CRM.Mail {
		add(x.ID)
	}
	for _, x := range ch.CRM.Files {
		add(x.ID)
	}
	add(ch.DeleteCompanies...)
	add(ch.DeletePeople...)
	add(ch.DeleteSignals...)
	add(ch.DeleteTouches...)
	add(ch.CRM.DeleteDeals...)
	add(ch.CRM.DeleteActivities...)
	add(ch.CRM.DeleteNotes...)
	add(ch.CRM.DeleteMail...)
	add(ch.CRM.DeleteFiles...)
	return ids
}

// afterOf are the records a change puts, as a record set.
func afterOf(ch store.Change) model.RecordSet {
	return model.RecordSet{Companies: ch.Companies, People: ch.People, Signals: ch.Signals, Touches: ch.Touches, Deals: ch.CRM.Deals,
		Activities: ch.CRM.Activities, Notes: ch.CRM.Notes, Mail: ch.CRM.Mail, Files: ch.CRM.Files}
}

// applyUndoable writes a change with its undo entry in the same commit.
func (s *Service) applyUndoable(actor, summary string, m undoMeta, d model.Dataset, ch store.Change) error {
	before := recordsOf(d, touchedIDs(ch))
	if before.Len() > 0 {
		e := model.UndoEntry{ID: newID(s.Now()), Kind: m.kind, Entity: m.entity, RecordID: m.id, Title: m.ttl, Summary: summary,
			At: s.stamp(), By: actor, Before: before, After: afterOf(ch), Count: before.Len()}
		if m.kind == model.UndoBulk {
			e.Count = len(ch.Companies) + len(ch.People)
		}
		ch.CRM.Undo = append(ch.CRM.Undo, e)
	}
	return s.store.Apply(actor, summary, ch)
}

// UndoView is an entry of the Trash or the activity log.
type UndoView struct {
	model.UndoEntry
	Expires    string `json:"expires"`
	Reversible bool   `json:"reversible"`
}

// privateIn is the owner of a private email thread an entry holds (the
// thread itself, or a file attached to it) that v may not read, or ""
// when v may read everything in it; "admins" for a private thread with no
// owner. An entry with a private thread is listed and restored only for
// the thread's owner and admins, as the thread itself is read.
func (s *Service) privateIn(v Visitor, d model.Dataset, e model.UndoEntry) (string, bool) {
	threads := map[string]model.MailThread{}
	for _, t := range d.CRM.Mail {
		threads[t.ID] = t
	}
	for _, t := range e.Before.Mail {
		threads[t.ID] = t
	}
	check := func(t model.MailThread) (string, bool) {
		owner := model.ThreadOwner(t, d.Mailboxes)
		if model.ThreadVisible(t, owner, v.Login, v.CanAdmin) {
			return "", false
		}
		return owner, true
	}
	for _, t := range e.Before.Mail {
		if o, hidden := check(t); hidden {
			return o, true
		}
	}
	for _, f := range e.Before.Files {
		tid := f.ThreadID
		if tid == "" {
			for _, t := range threads {
				for _, m := range t.Messages {
					if slices.Contains(m.FileIDs, f.ID) {
						tid = t.ID
					}
				}
			}
		}
		if t, ok := threads[tid]; ok && tid != "" {
			if o, hidden := check(t); hidden {
				return o, true
			}
		}
	}
	return "", false
}

// UndoList lists the reversible changes of a kind that v may see, newest
// first: the Trash (delete) or the activity log (bulk). Reverted entries
// stay listed until they expire, marked.
func (s *Service) UndoList(v Visitor, kind model.UndoKind) ([]UndoView, error) {
	if kind != model.UndoDelete && kind != model.UndoBulk {
		return nil, invalid("kind is delete or bulk")
	}
	// The activity log lists the imports with the bulk edits.
	// Merges are listed in both: undone from the Trash, logged as a change.
	listed := func(k model.UndoKind) bool {
		return k == kind || k == model.UndoMerge || (kind == model.UndoBulk && k == model.UndoImport)
	}
	now := s.Now()
	out := []UndoView{}
	d := s.store.Data()
	for _, e := range d.CRM.Undo {
		if !listed(e.Kind) || e.Expired(now) {
			continue
		}
		if _, hidden := s.privateIn(v, d, e); hidden {
			continue
		}
		out = append(out, UndoView{UndoEntry: e, Expires: e.Expires().UTC().Format(time.RFC3339), Reversible: e.Reversible(now)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At || (out[i].At == out[j].At && out[i].ID > out[j].ID) })
	return out, nil
}

// RevertResult says what a restore or a revert put back.
type RevertResult struct {
	Restored int      `json:"restored"`
	Skipped  []string `json:"skipped"`
}

// RevertUndo puts an entry's records back: a deleted record when it is
// still gone, a changed one when nobody edited it since. The entry is
// marked reverted in the same commit. A bulk edit is reverted by admins;
// an entry holding a private email thread by the thread's owner or an
// admin.
func (s *Service) RevertUndo(v Visitor, id string) (RevertResult, error) {
	actor := v.Login
	d := s.store.Data()
	var e model.UndoEntry
	for _, x := range d.CRM.Undo {
		if x.ID == id {
			e = x
		}
	}
	if e.ID == "" {
		return RevertResult{}, NotFound("change", id)
	}
	if owner, hidden := s.privateIn(v, d, e); hidden {
		return RevertResult{}, errf(http.StatusForbidden, "privateThread", "This change holds an email thread private to %s, so only %s or an administrator can restore it.", ownerName(owner), ownerName(owner))
	}
	if e.Kind == model.UndoBulk && !v.CanAdmin {
		return RevertResult{}, errf(http.StatusForbidden, "adminOnly", "Only an administrator can undo a change made to many records at once.")
	}
	if e.Kind == model.UndoImport && !v.CanAdmin && !strings.EqualFold(e.By, actor) {
		return RevertResult{}, errf(http.StatusForbidden, "adminOnly", "Only the person who ran this import or an administrator can undo it.")
	}
	if e.Kind == model.UndoMerge && !v.CanAdmin && !strings.EqualFold(e.By, actor) {
		return RevertResult{}, errf(http.StatusForbidden, "adminOnly", "Only the person who made this merge or an administrator can undo it.")
	}
	if e.RevertedAt != "" {
		return RevertResult{}, errf(http.StatusConflict, "alreadyReverted", "This change was already undone by %s.", e.RevertedBy)
	}
	if !e.Reversible(s.Now()) {
		return RevertResult{}, errf(http.StatusGone, "undoExpired", "This change is older than %d days and can no longer be undone.", int(e.Keep().Hours()/24))
	}
	cur := model.RecordSet{Companies: d.Companies, People: d.People, Signals: d.Signals, Touches: d.Touches, Deals: d.CRM.Deals,
		Activities: d.CRM.Activities, Notes: d.CRM.Notes, Mail: d.CRM.Mail, Files: d.CRM.Files, Submissions: d.CRM.Submissions,
		Sequences: d.Sequences, Drafts: d.Drafts, Events: d.Events, Content: d.Content, Duplicates: d.CRM.Duplicates}
	plan := model.PlanRevert(e, cur)
	p := plan.Put
	e.RevertedAt, e.RevertedBy = s.stamp(), actor
	ch := store.Change{Companies: p.Companies, People: p.People, Signals: p.Signals, Touches: p.Touches,
		Events: p.Events, Content: p.Content, Sequences: p.Sequences, Drafts: p.Drafts,
		DeleteCompanies: plan.RemoveCompanies, DeletePeople: plan.RemovePeople, DeleteSequences: plan.RemoveSequences,
		CRM: store.CRMChange{Deals: p.Deals, Activities: p.Activities, Notes: p.Notes, Mail: p.Mail, Files: p.Files,
			Submissions: p.Submissions, Duplicates: plan.Duplicates, Undo: []model.UndoEntry{e}}}
	verb := "restore"
	if e.Kind != model.UndoDelete {
		verb = "revert"
	}
	res := RevertResult{Restored: plan.Changes(), Skipped: plan.Skipped}
	if res.Skipped == nil {
		res.Skipped = []string{}
	}
	if plan.Changes() == 0 {
		return res, errf(http.StatusConflict, "nothingToRestore", "Nothing could be put back. %s", Sentence(strings.Join(plan.Skipped, "; ")))
	}
	return res, s.store.Apply(actor, fmt.Sprintf("%s: %s", verb, e.Summary), ch)
}

// pruneUndo removes the entries past their time from the repository; the
// reminders loop calls it at most once an hour.
func (s *Service) pruneUndo() {
	now := s.Now()
	s.ops.mu.Lock()
	due := now.Sub(s.ops.prunedAt) >= time.Hour
	if due {
		s.ops.prunedAt = now
	}
	s.ops.mu.Unlock()
	if !due {
		return
	}
	var gone []string
	for _, e := range s.store.Data().CRM.Undo {
		if e.Expired(now) {
			gone = append(gone, e.ID)
		}
	}
	if len(gone) == 0 {
		return
	}
	if err := s.store.Apply(RemindActor, fmt.Sprintf("trash: %s expired", countOf(len(gone), "change", "changes")),
		store.Change{CRM: store.CRMChange{DeleteUndo: gone}}); err != nil {
		slog.Warn("trash: expired entries were not removed; will retry", "err", err)
	}
}

// bulkWhat says what a bulk edit set, for its summary.
func bulkWhat(in BulkInput) string {
	var parts []string
	if in.Owner != nil {
		o := strings.TrimSpace(*in.Owner)
		if o == "" {
			o = "nobody"
		}
		parts = append(parts, "owner "+o)
	}
	if in.Segment != nil {
		parts = append(parts, "segment "+strings.TrimSpace(*in.Segment))
	}
	if in.Tier != nil {
		parts = append(parts, fmt.Sprintf("tier %d", *in.Tier))
	}
	if len(in.AddTags) > 0 {
		parts = append(parts, "tags +"+strings.Join(in.AddTags, ", +"))
	}
	if len(in.RemoveTags) > 0 {
		parts = append(parts, "tags -"+strings.Join(in.RemoveTags, ", -"))
	}
	if len(parts) == 0 {
		return ""
	}
	return ": " + strings.Join(parts, "; ")
}

// noteTitle is a note's first words, for the Trash.
func noteTitle(n model.Note) string {
	t := strings.Join(strings.Fields(n.Body), " ")
	if r := []rune(t); len(r) > 60 {
		t = string(r[:60]) + "…"
	}
	if t == "" {
		t = "Note"
	}
	return t
}
