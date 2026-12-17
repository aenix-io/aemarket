package service

import (
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Activities (the tasks, calls and meetings), their reminders, and notes.
// Design: docs/design/crm.md, "Activity" and "Tasks and reminders".

// remindHour is the morning a reminder goes off on the due day, in the
// server's zone.
const remindHour = 9

// ActivityInput is an activity's editable fields; nil leaves a field as it
// is and "" clears it.
type ActivityInput struct {
	Kind        *string   `json:"kind,omitempty" jsonschema:"task, call, meeting, email, deadline or lunch; task by default"`
	Subject     *string   `json:"subject,omitempty"`
	Due         *string   `json:"due,omitempty" jsonschema:"the day, YYYY-MM-DD"`
	DueTime     *string   `json:"due_time,omitempty" jsonschema:"HH:MM in the server's zone"`
	DurationMin *int      `json:"duration_min,omitempty"`
	Owner       *string   `json:"owner,omitempty" jsonschema:"the login responsible; the creator by default"`
	DealID      *string   `json:"deal_id,omitempty"`
	CompanyID   *string   `json:"company_id,omitempty" jsonschema:"the company; the deal's (else the first person's) when empty"`
	PersonIDs   *[]string `json:"person_ids,omitempty"`
	Note        *string   `json:"note,omitempty"`
	Location    *string   `json:"location,omitempty"`
	// RemindAt overrides the reminder (RFC 3339); "" puts it back to the
	// morning of the due day.
	RemindAt *string `json:"remind_at,omitempty" jsonschema:"when to remind, RFC 3339; empty: 09:00 of the due day (earlier when the activity itself is earlier)"`
	// BaseVersion is the version of the record the edit was made on (the
	// If-Match header does the same); empty skips the check.
	BaseVersion string `json:"base_version,omitempty" jsonschema:"the record's version the edit was made on; a field someone else changed since is a conflict"`
}

var clockRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// DefaultRemindAt is when an activity reminds its owner: 09:00 of its day
// in loc, or its own time when that is earlier; "" without a day.
func DefaultRemindAt(due, dueTime string, loc *time.Location) string {
	day, ok := model.Day(due)
	if !ok {
		return ""
	}
	at := time.Date(day.Year(), day.Month(), day.Day(), remindHour, 0, 0, 0, loc)
	if clockRe.MatchString(dueTime) {
		t, _ := time.Parse("15:04", dueTime)
		own := time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, loc)
		if own.Before(at) {
			at = own
		}
	}
	return at.UTC().Format(time.RFC3339)
}

func (s *Service) activity(d model.Dataset, id string) (model.Activity, error) {
	for _, a := range d.CRM.Activities {
		if a.ID == id {
			return a, nil
		}
	}
	return model.Activity{}, NotFound("activity", id)
}

// links checks a record's deal, company and people, filling the company
// from the deal (else from the first person) when it is not named.
func (s *Service) links(d model.Dataset, dealID string, companyID *string, personIDs []string) error {
	if dealID != "" {
		x, err := s.deal(d, dealID)
		if err != nil {
			return err
		}
		if *companyID == "" {
			*companyID = x.CompanyID
		}
	}
	if *companyID != "" {
		if _, ok := findCompany(d, *companyID); !ok {
			return NotFound("company", *companyID)
		}
	}
	if err := knownIDs(d, nil, personIDs); err != nil {
		return err
	}
	if *companyID == "" && len(personIDs) > 0 {
		if p, err := s.person(d, personIDs[0]); err == nil {
			*companyID = p.CompanyID
		}
	}
	return nil
}

func (s *Service) applyActivity(d model.Dataset, a *model.Activity, in ActivityInput) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	oldDue, oldTime, oldRemind := a.Due, a.DueTime, a.RemindAt
	explicit := oldRemind != "" && oldRemind != DefaultRemindAt(oldDue, oldTime, s.Location)
	if in.Kind != nil {
		a.Kind = model.ActivityKind(strings.TrimSpace(*in.Kind))
	}
	set(&a.Subject, in.Subject)
	set(&a.Due, in.Due)
	set(&a.DueTime, in.DueTime)
	if in.DurationMin != nil {
		a.DurationMin = *in.DurationMin
	}
	set(&a.Owner, in.Owner)
	set(&a.DealID, in.DealID)
	set(&a.CompanyID, in.CompanyID)
	if in.PersonIDs != nil {
		a.PersonIDs = cleanStrings(*in.PersonIDs)
	}
	set(&a.Note, in.Note)
	set(&a.Location, in.Location)
	switch {
	case !slices.Contains(model.ActivityKinds, a.Kind):
		return invalid("A task is a task, call, meeting, email, deadline or lunch; \"%s\" is not one of these.", a.Kind)
	case a.Subject == "":
		return invalid("A task needs a subject.")
	case a.Due != "" && !isDay(a.Due):
		return invalid("The due date is not a date. Pick it again.")
	case a.DueTime != "" && !clockRe.MatchString(a.DueTime):
		return invalid("The due time is not a time of day. Pick it again.")
	case a.DueTime != "" && a.Due == "":
		return invalid("A time needs a date. Pick the date too.")
	case a.DurationMin < 0:
		return invalid("The duration cannot be negative.")
	}
	if err := s.links(d, a.DealID, &a.CompanyID, a.PersonIDs); err != nil {
		return err
	}
	switch {
	case in.RemindAt != nil && strings.TrimSpace(*in.RemindAt) != "":
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*in.RemindAt))
		if err != nil {
			return invalid("The reminder time is not a date and time. Pick it again.")
		}
		a.RemindAt = t.UTC().Format(time.RFC3339)
	case in.RemindAt != nil || !explicit:
		a.RemindAt = DefaultRemindAt(a.Due, a.DueTime, s.Location)
	}
	if a.RemindAt != oldRemind {
		a.RemindedAt = ""
	}
	return nil
}

// CreateActivity plans a task, a call or a meeting.
func (s *Service) CreateActivity(actor string, in ActivityInput) (model.Activity, error) {
	d := s.store.Data()
	a := model.Activity{ID: newID(s.Now()), Kind: model.ActivityTask, Owner: actor, CreatedAt: s.stamp(), CreatedBy: actor}
	if err := s.applyActivity(d, &a, in); err != nil {
		return a, err
	}
	a.UpdatedAt = a.CreatedAt
	return a, s.store.Apply(actor, "plan "+string(a.Kind)+" "+a.Subject, store.Change{CRM: store.CRMChange{Activities: []model.Activity{a}}})
}

// UpdateActivity edits an activity; a new day or time moves its reminder
// unless one was set by hand. An edit made on an older version
// (in.BaseVersion) is merged field by field or refused with a conflict.
func (s *Service) UpdateActivity(actor, id string, in ActivityInput) (model.Activity, error) {
	a, _, err := editRecord(s, actor, recordEdit[model.Activity]{Kind: store.KindActivity, ID: id, Base: in.BaseVersion, Find: s.activity,
		Apply: func(d model.Dataset, a *model.Activity) (store.Change, string, error) {
			if err := s.applyActivity(d, a, in); err != nil {
				return store.Change{}, "", err
			}
			a.UpdatedAt = s.stamp()
			return store.Change{CRM: store.CRMChange{Activities: []model.Activity{*a}}}, "edit " + string(a.Kind) + " " + a.Subject, nil
		}})
	a.Version = store.Version(a)
	return a, err
}

// metKinds are the activities that, done with people, count as meeting
// them.
var metKinds = []model.ActivityKind{model.ActivityCall, model.ActivityMeeting, model.ActivityLunch}

// CompleteActivity marks an activity done (or open again). A done call or
// meeting with people logs a met touch with each of them, so their warmth
// reflects it; opening it again removes those touches.
func (s *Service) CompleteActivity(actor, id string, done bool, note string) (model.Activity, error) {
	a, _, err := editRecord(s, actor, recordEdit[model.Activity]{Kind: store.KindActivity, ID: id, Find: s.activity,
		Apply: func(d model.Dataset, a *model.Activity) (store.Change, string, error) {
			if a.Done == done {
				return store.Change{}, "", nil
			}
			ch := store.Change{}
			if note := strings.TrimSpace(note); note != "" {
				if a.Note != "" {
					a.Note += "\n\n"
				}
				a.Note += note
			}
			a.Done = done
			if done {
				a.DoneAt = s.stamp()
				if slices.Contains(metKinds, a.Kind) {
					a.TouchIDs = slices.Clone(a.TouchIDs)
					for _, pid := range a.PersonIDs {
						p, err := s.person(d, pid)
						if err != nil {
							continue
						}
						t := model.Touch{ID: newID(s.Now()), At: s.Today(), Kind: model.TouchMet, PersonID: p.ID, CompanyID: p.CompanyID, By: actor,
							Note: trimTo(string(a.Kind)+": "+a.Subject, 300)}
						ch.Touches = append(ch.Touches, t)
						a.TouchIDs = append(a.TouchIDs, t.ID)
						if p.Snoozed != nil {
							p.Snoozed = nil
							ch.People = append(ch.People, p)
						}
					}
				}
			} else {
				a.DoneAt = ""
				for _, tid := range a.TouchIDs {
					for _, t := range d.Touches {
						if t.ID == tid {
							ch.DeleteTouches = append(ch.DeleteTouches, tid)
						}
					}
				}
				a.TouchIDs = nil
			}
			a.UpdatedAt = s.stamp()
			ch.CRM.Activities = []model.Activity{*a}
			verb := "done: "
			if !done {
				verb = "not done: "
			}
			return ch, verb + string(a.Kind) + " " + a.Subject, nil
		}})
	a.Version = store.Version(a)
	return a, err
}

// DeleteActivity removes an activity; the touches its completion logged
// stay, as they happened.
func (s *Service) DeleteActivity(actor, id string) error {
	d := s.store.Data()
	a, err := s.activity(d, id)
	if err != nil {
		return err
	}
	return s.applyUndoable(actor, "delete "+string(a.Kind)+" "+a.Subject, undoMeta{model.UndoDelete, "activity", id, a.Subject}, d,
		store.Change{CRM: store.CRMChange{DeleteActivities: []string{id}}})
}

// MarkReminded records that the owner saw (or was mailed) an activity's
// reminder, so the bell stops showing it.
func (s *Service) MarkReminded(actor, id string) (model.Activity, error) {
	a, _, err := editRecord(s, actor, recordEdit[model.Activity]{Kind: store.KindActivity, ID: id, Find: s.activity,
		Apply: func(_ model.Dataset, a *model.Activity) (store.Change, string, error) {
			a.RemindedAt = s.stamp()
			return store.Change{CRM: store.CRMChange{Activities: []model.Activity{*a}}}, "reminded: " + a.Subject, nil
		}})
	a.Version = store.Version(a)
	return a, err
}

// Reminder is one thing due for a user: an activity or a deal's next step.
type Reminder struct {
	Kind       string   `json:"kind"` // activity or next_step
	ActivityID string   `json:"activity_id,omitempty"`
	DealID     string   `json:"deal_id,omitempty"`
	DealTitle  string   `json:"deal_title,omitempty"`
	CompanyID  string   `json:"company_id,omitempty"`
	PersonIDs  []string `json:"person_ids"`
	Subject    string   `json:"subject"`
	What       string   `json:"what,omitempty"` // the activity's kind
	Due        string   `json:"due,omitempty"`
	DueTime    string   `json:"due_time,omitempty"`
	RemindAt   string   `json:"remind_at,omitempty"`
	// Overdue is past its day; Seen a reminder the user already saw.
	Overdue bool `json:"overdue"`
	Seen    bool `json:"seen"`
}

// Reminders are a user's open activities whose reminder went off or whose
// day came, and the next steps due of their open deals: overdue first,
// then by time.
func (s *Service) Reminders(login string) []Reminder {
	d := s.store.Data()
	today := s.Today()
	now := s.Now().UTC()
	titles := map[string]model.Deal{}
	for _, x := range d.CRM.Deals {
		titles[x.ID] = x
	}
	out := []Reminder{}
	for _, a := range d.CRM.Activities {
		owner := a.Owner
		if owner == "" {
			owner = a.CreatedBy
		}
		if a.Done || owner != login {
			continue
		}
		rang := false
		if t, err := time.Parse(time.RFC3339, a.RemindAt); err == nil && !t.After(now) {
			rang = true
		}
		if !rang && (a.Due == "" || a.Due > today) {
			continue
		}
		r := Reminder{Kind: "activity", ActivityID: a.ID, DealID: a.DealID, CompanyID: a.CompanyID, PersonIDs: orEmptyStrings(a.PersonIDs),
			Subject: a.Subject, What: string(a.Kind), Due: a.Due, DueTime: a.DueTime, RemindAt: a.RemindAt,
			Overdue: a.Due != "" && a.Due < today, Seen: a.RemindedAt != "" && a.RemindedAt >= a.RemindAt}
		if x, ok := titles[a.DealID]; ok {
			r.DealTitle = x.Title
		}
		out = append(out, r)
	}
	for _, x := range d.CRM.Deals {
		if x.Status != model.DealOpen || x.Owner != login || x.NextStepAt == "" || x.NextStepAt > today {
			continue
		}
		subject := x.NextStep
		if subject == "" {
			subject = "Next step"
		}
		out = append(out, Reminder{Kind: "next_step", DealID: x.ID, DealTitle: x.Title, CompanyID: x.CompanyID, PersonIDs: orEmptyStrings(x.PersonIDs),
			Subject: subject, Due: x.NextStepAt, Overdue: x.NextStepAt < today})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Due+"T"+out[i].DueTime, out[j].Due+"T"+out[j].DueTime
		if a != b {
			return a < b
		}
		return out[i].Subject < out[j].Subject
	})
	return out
}

// ---- notes ----

// NoteInput is a note's editable fields; nil leaves a field as it is.
type NoteInput struct {
	Body      *string   `json:"body,omitempty" jsonschema:"Markdown"`
	Pinned    *bool     `json:"pinned,omitempty"`
	DealID    *string   `json:"deal_id,omitempty"`
	CompanyID *string   `json:"company_id,omitempty"`
	PersonIDs *[]string `json:"person_ids,omitempty"`
	// BaseVersion is the version of the record the edit was made on (the
	// If-Match header does the same); empty skips the check.
	BaseVersion string `json:"base_version,omitempty" jsonschema:"the record's version the edit was made on; a field someone else changed since is a conflict"`
}

func (s *Service) note(d model.Dataset, id string) (model.Note, error) {
	for _, n := range d.CRM.Notes {
		if n.ID == id {
			return n, nil
		}
	}
	return model.Note{}, NotFound("note", id)
}

// maxNote bounds a note's body.
const maxNote = 200_000

func (s *Service) applyNote(d model.Dataset, n *model.Note, in NoteInput) error {
	if in.Body != nil {
		n.Body = strings.TrimSpace(*in.Body)
	}
	if in.Pinned != nil {
		n.Pinned = *in.Pinned
	}
	if in.DealID != nil {
		n.DealID = strings.TrimSpace(*in.DealID)
	}
	if in.CompanyID != nil {
		n.CompanyID = strings.TrimSpace(*in.CompanyID)
	}
	if in.PersonIDs != nil {
		n.PersonIDs = cleanStrings(*in.PersonIDs)
	}
	switch {
	case n.Body == "":
		return invalid("A note needs some text.")
	case len(n.Body) > maxNote:
		return errf(http.StatusRequestEntityTooLarge, "tooLarge", "A note can be at most %d bytes long. Shorten it.", maxNote)
	case n.DealID == "" && n.CompanyID == "" && len(n.PersonIDs) == 0:
		return invalid("A note must belong to a deal, a company or a person.")
	}
	return s.links(d, n.DealID, &n.CompanyID, n.PersonIDs)
}

// CreateNote adds a note.
func (s *Service) CreateNote(actor string, in NoteInput) (model.Note, error) {
	d := s.store.Data()
	n := model.Note{ID: newID(s.Now()), By: actor, At: s.stamp()}
	if err := s.applyNote(d, &n, in); err != nil {
		return n, err
	}
	return n, s.store.Apply(actor, "add note", store.Change{CRM: store.CRMChange{Notes: []model.Note{n}}})
}

// UpdateNote edits a note. An edit made on an older version
// (in.BaseVersion) is merged field by field or refused with a conflict.
func (s *Service) UpdateNote(actor, id string, in NoteInput) (model.Note, error) {
	n, _, err := editRecord(s, actor, recordEdit[model.Note]{Kind: store.KindNote, ID: id, Base: in.BaseVersion, Find: s.note,
		Apply: func(d model.Dataset, n *model.Note) (store.Change, string, error) {
			if err := s.applyNote(d, n, in); err != nil {
				return store.Change{}, "", err
			}
			return store.Change{CRM: store.CRMChange{Notes: []model.Note{*n}}}, "edit note", nil
		}})
	n.Version = store.Version(n)
	return n, err
}

// DeleteNote removes a note.
func (s *Service) DeleteNote(actor, id string) error {
	d := s.store.Data()
	n, err := s.note(d, id)
	if err != nil {
		return err
	}
	return s.applyUndoable(actor, "delete note", undoMeta{model.UndoDelete, "note", id, noteTitle(n)}, d,
		store.Change{CRM: store.CRMChange{DeleteNotes: []string{id}}})
}
