package service

import (
	"slices"
	"sort"
	"strings"
	"time"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The Tasks screen's inbox (docs/design/crm-ux.md section 8): the open (or
// done) activities with the names of what they are linked to, and the next
// steps of the open deals beside them, so the screen needs no /api/state.

// TaskFilter selects the activities of the inbox.
type TaskFilter struct {
	// Owner is a login; empty is everyone.
	Owner string `json:"owner,omitempty"`
	// Done lists the completed activities, newest done first, instead of
	// the open ones.
	Done bool `json:"done,omitempty"`
	// Kinds are activity kinds; empty is every kind.
	Kinds []string `json:"kinds,omitempty"`
	// Query is a case-insensitive substring of the subject, the note or a
	// linked name.
	Query string `json:"q,omitempty"`
	// Limit caps the done list (200 by default); the open list is whole.
	Limit int `json:"limit,omitempty"`
}

// NamedRef is a linked record and its name.
type NamedRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// TaskView is an activity as the inbox shows it.
type TaskView struct {
	model.Activity
	DealTitle   string     `json:"deal_title,omitempty"`
	CompanyName string     `json:"company_name,omitempty"`
	People      []NamedRef `json:"people"`
	// ShowOn is the day the task is listed on: its due day, or the day it
	// was snoozed to when that is later; empty without either.
	ShowOn string `json:"show_on,omitempty"`
	// SnoozedUntil is the reminder moved by hand past the due morning and
	// still ahead (RFC 3339); empty otherwise.
	SnoozedUntil string `json:"snoozed_until,omitempty"`
	Overdue      bool   `json:"overdue"`
}

// NextStepView is an open deal's next step, listed next to the tasks.
type NextStepView struct {
	DealID      string `json:"deal_id"`
	DealTitle   string `json:"deal_title"`
	CompanyID   string `json:"company_id,omitempty"`
	CompanyName string `json:"company_name,omitempty"`
	Owner       string `json:"owner,omitempty"`
	Subject     string `json:"subject"`
	Due         string `json:"due,omitempty"`
	Overdue     bool   `json:"overdue"`
	StageName   string `json:"stage_name,omitempty"`
}

// TaskList is the inbox: the tasks, the deals' next steps (open lists
// only), the owners anyone may pick, and the server's today.
type TaskList struct {
	Today     string         `json:"today"`
	Tasks     []TaskView     `json:"tasks"`
	NextSteps []NextStepView `json:"next_steps"`
	// Total is how many matched before the limit.
	Total  int      `json:"total"`
	Owners []string `json:"owners"`
}

// defaultDoneLimit is how many done tasks a list carries by default.
const defaultDoneLimit = 200

// taskOwner is who an activity belongs to: its owner, else its creator.
func taskOwner(a model.Activity) string {
	if a.Owner != "" {
		return a.Owner
	}
	return a.CreatedBy
}

// snoozedUntil is the moment a task was snoozed to: a reminder set by hand
// that is later than the due morning (or on a task without a day) and has
// not come yet.
func (s *Service) snoozedUntil(a model.Activity, now time.Time) (time.Time, bool) {
	at, err := time.Parse(time.RFC3339, a.RemindAt)
	if err != nil || !at.After(now) {
		return time.Time{}, false
	}
	def := DefaultRemindAt(a.Due, a.DueTime, s.Location)
	if a.RemindAt == def {
		return time.Time{}, false
	}
	if def != "" {
		if d, err := time.Parse(time.RFC3339, def); err == nil && !at.After(d) {
			return time.Time{}, false
		}
	}
	return at, true
}

// Tasks lists the inbox.
func (s *Service) Tasks(f TaskFilter) (TaskList, error) {
	for _, k := range f.Kinds {
		if !slices.Contains(model.ActivityKinds, model.ActivityKind(k)) {
			return TaskList{}, invalid("A task is a task, call, meeting, email, deadline or lunch; \"%s\" is not one of these.", k)
		}
	}
	d := s.store.Data()
	today := s.Today()
	now := s.Now().UTC()
	q := strings.ToLower(strings.TrimSpace(f.Query))
	deals := map[string]model.Deal{}
	for _, x := range d.CRM.Deals {
		deals[x.ID] = x
	}
	companies := map[string]string{}
	for _, c := range d.Companies {
		companies[c.ID] = c.Name
	}
	people := map[string]string{}
	for _, p := range d.People {
		people[p.ID] = p.Name
	}
	owners := map[string]bool{}
	out := TaskList{Today: today, Tasks: []TaskView{}, NextSteps: []NextStepView{}}
	for _, a := range d.CRM.Activities {
		owner := taskOwner(a)
		if owner != "" {
			owners[owner] = true
		}
		if a.Done != f.Done || (f.Owner != "" && owner != f.Owner) || (len(f.Kinds) > 0 && !slices.Contains(f.Kinds, string(a.Kind))) {
			continue
		}
		v := TaskView{Activity: a, People: []NamedRef{}, ShowOn: a.Due, CompanyName: companies[a.CompanyID]}
		if x, ok := deals[a.DealID]; ok {
			v.DealTitle = x.Title
		}
		for _, pid := range a.PersonIDs {
			if n, ok := people[pid]; ok {
				v.People = append(v.People, NamedRef{ID: pid, Name: n})
			}
		}
		if !a.Done {
			if at, ok := s.snoozedUntil(a, now); ok {
				v.SnoozedUntil = at.Format(time.RFC3339)
				if day := at.In(s.Location).Format("2006-01-02"); day > v.ShowOn {
					v.ShowOn = day
				}
			}
			v.Overdue = v.ShowOn != "" && v.ShowOn < today
		}
		if q != "" && !taskMatches(v, q) {
			continue
		}
		out.Tasks = append(out.Tasks, v)
	}
	if f.Done {
		sort.SliceStable(out.Tasks, func(i, j int) bool { return out.Tasks[i].DoneAt > out.Tasks[j].DoneAt })
	} else {
		sort.SliceStable(out.Tasks, func(i, j int) bool {
			a, b := out.Tasks[i], out.Tasks[j]
			if (a.ShowOn == "") != (b.ShowOn == "") {
				return a.ShowOn != ""
			}
			if a.ShowOn+"T"+a.DueTime != b.ShowOn+"T"+b.DueTime {
				return a.ShowOn+"T"+a.DueTime < b.ShowOn+"T"+b.DueTime
			}
			return a.Subject < b.Subject
		})
	}
	out.Total = len(out.Tasks)
	if f.Done {
		limit := f.Limit
		if limit <= 0 {
			limit = defaultDoneLimit
		}
		if len(out.Tasks) > limit {
			out.Tasks = out.Tasks[:limit]
		}
	}
	for _, x := range d.CRM.Deals {
		if x.Owner != "" {
			owners[x.Owner] = true
		}
		if f.Done || x.Status != model.DealOpen || (x.NextStep == "" && x.NextStepAt == "") || (f.Owner != "" && x.Owner != f.Owner) {
			continue
		}
		subject := x.NextStep
		if subject == "" {
			subject = "Next step"
		}
		n := NextStepView{DealID: x.ID, DealTitle: x.Title, CompanyID: x.CompanyID, CompanyName: companies[x.CompanyID], Owner: x.Owner,
			Subject: subject, Due: x.NextStepAt, Overdue: x.NextStepAt != "" && x.NextStepAt < today, StageName: stageName(d, x)}
		if q != "" && !strings.Contains(strings.ToLower(n.Subject+" "+n.DealTitle+" "+n.CompanyName), q) {
			continue
		}
		out.NextSteps = append(out.NextSteps, n)
	}
	sort.SliceStable(out.NextSteps, func(i, j int) bool {
		a, b := out.NextSteps[i], out.NextSteps[j]
		if (a.Due == "") != (b.Due == "") {
			return a.Due != ""
		}
		if a.Due != b.Due {
			return a.Due < b.Due
		}
		return a.DealTitle < b.DealTitle
	})
	for o := range owners {
		out.Owners = append(out.Owners, o)
	}
	sort.Strings(out.Owners)
	if out.Owners == nil {
		out.Owners = []string{}
	}
	return out, nil
}

func taskMatches(v TaskView, q string) bool {
	parts := []string{v.Subject, v.Note, v.DealTitle, v.CompanyName}
	for _, p := range v.People {
		parts = append(parts, p.Name)
	}
	return strings.Contains(strings.ToLower(strings.Join(parts, " ")), q)
}

// stageName is the name of a deal's stage in its pipeline.
func stageName(d model.Dataset, x model.Deal) string {
	for _, p := range d.CRM.Config.Pipelines {
		if p.ID != x.PipelineID {
			continue
		}
		for _, st := range p.Stages {
			if st.ID == x.StageID {
				return st.Name
			}
		}
	}
	return ""
}
