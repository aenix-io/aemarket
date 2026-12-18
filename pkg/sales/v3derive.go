package sales

import (
	"sort"
	"strings"
	"time"
)

// What v3 adds to the derived view: each sequence with where it stands and
// what it waits for (a dry Advance), each mailbox with today's cap and use,
// the drafts, the credit budget, and the week ahead.

// SequenceView is a sequence as the UI draws it.
type SequenceView struct {
	Sequence
	PlaybookName string `json:"playbook_name"`
	PersonName   string `json:"person_name,omitempty"`
	// StepKind and StepLabel say what the current step does.
	StepKind  string `json:"step_kind,omitempty"`
	StepLabel string `json:"step_label,omitempty"`
	// Waiting is what the sequence waits for now, in words.
	Waiting string `json:"waiting,omitempty"`
	// Task is the open LinkedIn task's text, with the touch its button logs.
	Task      string    `json:"task,omitempty"`
	TaskTouch TouchKind `json:"task_touch,omitempty"`
	// DraftID is the draft of the current step, when there is one open.
	DraftID string `json:"draft_id,omitempty"`
	// Graph playbooks: each person's position and the manual steps
	// waiting, with their text ready.
	Graph     bool            `json:"graph,omitempty"`
	Positions []SeqPersonView `json:"positions,omitempty"`
	Tasks     []SeqTask       `json:"tasks,omitempty"`
}

// SeqPersonView is one person's position in a graph sequence as the UI
// draws it.
type SeqPersonView struct {
	SeqPerson
	Name      string   `json:"name"`
	Role      Role     `json:"role,omitempty"`
	StepKind  string   `json:"step_kind,omitempty"`
	StepLabel string   `json:"step_label,omitempty"`
	Waiting   string   `json:"waiting,omitempty"`
	Task      *SeqTask `json:"task,omitempty"`
}

// SequenceBrief is what a company's row and the map show of its sequence.
type SequenceBrief struct {
	Playbook  string `json:"playbook"`
	Status    string `json:"status"`
	StepLabel string `json:"step_label,omitempty"`
	PersonID  string `json:"person_id,omitempty"`
	Waiting   string `json:"waiting,omitempty"`
}

// MailboxView is a mailbox with today's numbers.
type MailboxView struct {
	Mailbox
	CapToday  int    `json:"cap_today"`
	SentToday int    `json:"sent_today"`
	Ready     bool   `json:"ready"`
	NotReady  string `json:"not_ready,omitempty"`
	Connected bool   `json:"connected"`
}

// CreditsView is the month's enrichment budget.
type CreditsView struct {
	Budget int `json:"budget"`
	Spent  int `json:"spent"`
	Left   int `json:"left"`
}

// StepLabel says a step in words.
func StepLabel(s Step) string {
	switch s.Kind() {
	case StepWait:
		return "Wait " + s.Wait
	case StepSwitch:
		return "Switch to the next person"
	case StepNote:
		return "Note"
	case StepLinkedInTask:
		if s.Task != "" {
			return "LinkedIn: " + s.Task
		}
		return "LinkedIn task"
	}
	return "Email: " + s.Template
}

func templateMap(ts []Template) map[string]Template {
	m := map[string]Template{}
	for _, t := range ts {
		m[t.ID] = t
	}
	return m
}

// seqVars are the template values that are not the person's.
func seqVars(st Settings) map[string]string {
	return map[string]string{"sender_name": st.Mail.SenderName}
}

// deriveSequences previews every sequence: a dry Advance says what it
// waits for; nothing is written.
func deriveSequences(d Dataset, people []PersonView, today string) []SequenceView {
	books := map[string]Playbook{}
	for _, p := range d.Playbooks {
		books[p.ID] = p
	}
	companies := map[string]Company{}
	for _, c := range d.Companies {
		companies[c.ID] = c
	}
	tpls := templateMap(d.Templates)
	out := make([]SequenceView, 0, len(d.Sequences))
	for _, s := range d.Sequences {
		pb, ok := books[s.Playbook]
		v := SequenceView{Sequence: s, PlaybookName: s.Playbook}
		if v.History == nil {
			v.History = []SeqEvent{}
		}
		if !ok {
			v.Waiting = "the playbook " + s.Playbook + " is gone"
			out = append(out, v)
			continue
		}
		v.PlaybookName = pb.Name
		r := Advance(SeqInput{Today: today, Playbook: pb, State: s, Company: companies[s.CompanyID], People: people,
			Touches: d.Touches, Signals: d.Signals, Drafts: d.Drafts, Templates: tpls, Vars: seqVars(d.Settings)})
		if pb.IsGraph() {
			out = append(out, graphView(v, pb, r, people))
			continue
		}
		v.Waiting = r.Waiting
		if r.Draft != nil {
			v.Waiting = "a draft to " + nameOf(people, r.Draft.PersonID) + " is made on the next run"
		}
		if r.State.Status != s.Status && s.Status == SeqActive {
			v.Waiting = "on the next run: " + r.State.StatusReason
		}
		v.PersonName = nameOf(people, s.PersonID)
		if _, step := pb.step(s.Step); step != nil {
			v.StepKind, v.StepLabel = step.Kind(), StepLabel(*step)
			if step.Kind() == StepLinkedInTask && s.Status == SeqActive && r.State.Step == s.Step && r.Draft == nil {
				v.Task, v.TaskTouch = step.Task, step.Touch
				if v.Task == "" {
					v.Task = "Write to them on LinkedIn"
				}
				if v.TaskTouch == "" {
					v.TaskTouch = TouchMessage
				}
			}
		}
		for _, dr := range d.Drafts {
			if dr.CompanyID == s.CompanyID && dr.Open() && dr.Round == s.Round && dr.Step == s.Step {
				v.DraftID = dr.ID
			}
		}
		out = append(out, v)
	}
	return out
}

// graphView fills a graph sequence's view from a dry Advance: each
// person's position, what they wait for and their open task.
func graphView(v SequenceView, pb Playbook, r SeqResult, people []PersonView) SequenceView {
	s := v.Sequence
	v.Graph = true
	v.Waiting = r.Waiting
	if r.State.Status != s.Status && s.Status == SeqActive {
		v.Waiting = "on the next run: " + r.State.StatusReason
	}
	v.PersonName = nameOf(people, s.PersonID)
	if _, step := pb.step(s.Step); step != nil {
		v.StepKind, v.StepLabel = step.GraphKind(), GraphStepLabel(*step)
	}
	drafted := map[string]bool{}
	for _, dr := range r.Drafts {
		drafted[dr.PersonID] = true
	}
	tasks := map[string]SeqTask{}
	if s.Status == SeqActive && r.State.Status == SeqActive {
		for _, t := range r.Tasks {
			// Only a task of the step the person stands at now: a dry run
			// that moved them on shows nothing to do yet.
			for _, p := range s.People {
				if p.PersonID == t.PersonID && p.Step == t.Step {
					tasks[t.PersonID] = t
					v.Tasks = append(v.Tasks, t)
				}
			}
		}
	}
	v.Positions = []SeqPersonView{}
	for _, p := range s.People {
		pv := SeqPersonView{SeqPerson: p, Name: nameOf(people, p.PersonID)}
		if x, ok := personView(people, p.PersonID); ok {
			pv.Role = x.Role
		}
		if _, step := pb.step(p.Step); step != nil {
			pv.StepKind, pv.StepLabel = step.GraphKind(), GraphStepLabel(*step)
		}
		if p.Live() {
			pv.Waiting = r.PersonWaiting[p.PersonID]
			if drafted[p.PersonID] {
				pv.Waiting = "a draft to " + pv.Name + " is made on the next run"
			}
		} else {
			pv.Waiting = p.Reason
		}
		if t, ok := tasks[p.PersonID]; ok {
			pv.Task = &t
		}
		v.Positions = append(v.Positions, pv)
	}
	return v
}

func deriveMailboxes(d Dataset, st Settings, today string) []MailboxView {
	out := make([]MailboxView, 0, len(d.Mailboxes))
	for _, m := range d.Mailboxes {
		ok, why := MailboxReady(m, st.Mail)
		out = append(out, MailboxView{Mailbox: m, CapToday: DailyCap(m, st.Mail, today), SentToday: SentToday(d.Drafts, m.ID, today),
			Ready: ok, NotReady: why, Connected: m.Token != ""})
	}
	return out
}

// draftsShown are the open drafts and the decided ones of the last 30 days,
// newest first.
func draftsShown(drafts []Draft, now time.Time) []Draft {
	since := now.AddDate(0, 0, -30).Format("2006-01-02")
	out := []Draft{}
	for _, d := range drafts {
		if d.Open() || d.Status == DraftFailed || dayKey(d.CreatedAt) >= since {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

func deriveV3(v *View, d Dataset, st Settings, today string, now time.Time) {
	v.Playbooks = orEmpty(d.Playbooks)
	v.Templates = orEmpty(d.Templates)
	v.Sequences = deriveSequences(d, v.People, today)
	v.Variants = VariantReport(d.Drafts)
	v.StepStats = StepReport(d.Playbooks, d.Sequences, d.Drafts)
	v.Answers = orEmpty(Answers(d.Sequences, d.Drafts, d.Touches, d.People, now))
	v.Drafts = draftsShown(d.Drafts, now)
	v.Mailboxes = deriveMailboxes(d, st, today)
	spent := CreditsSpent(d.Credits, today)
	v.Credits = CreditsView{Budget: st.Enrichment.MonthlyCredits, Spent: spent, Left: max(st.Enrichment.MonthlyCredits-spent, 0)}
	briefs := map[string]*SequenceBrief{}
	for _, s := range v.Sequences {
		briefs[s.CompanyID] = &SequenceBrief{Playbook: s.PlaybookName, Status: s.Status, StepLabel: s.StepLabel, PersonID: s.PersonID, Waiting: s.Waiting}
	}
	for i := range v.Companies {
		v.Companies[i].Sequence = briefs[v.Companies[i].ID]
	}
}

// PlanItem is one thing the sequences will do on a day.
type PlanItem struct {
	Date      string `json:"date"`
	CompanyID string `json:"company_id"`
	PersonID  string `json:"person_id,omitempty"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
}

// PlanWeek is what the sequences will do in the coming days if nobody
// answers and every draft is approved the day it is made (the waiting ones
// today): Advance run day
// by day over a copy. Sequences not started yet start on the first day.
func PlanWeek(d Dataset, today string, days int) []PlanItem {
	now, ok := Day(today)
	if !ok {
		return []PlanItem{}
	}
	people := Derive(Dataset{Settings: d.Settings, Companies: d.Companies, People: d.People, Touches: d.Touches}, today).People
	tpls := templateMap(d.Templates)
	books := map[string]Playbook{}
	for _, p := range d.Playbooks {
		books[p.ID] = p
	}
	states := map[string]Sequence{}
	for _, s := range d.Sequences {
		states[s.CompanyID] = s
	}
	// The drafts waiting now are approved today, like the ones to come.
	drafts := append([]Draft(nil), d.Drafts...)
	out := []PlanItem{}
	for i := range drafts {
		if drafts[i].Open() {
			drafts[i].Status, drafts[i].SentAt = DraftSent, today
			out = append(out, PlanItem{Date: today, CompanyID: drafts[i].CompanyID, PersonID: drafts[i].PersonID, Kind: "email",
				Text: drafts[i].Subject + " → " + nameOf(people, drafts[i].PersonID)})
		}
	}
	for i := range days {
		day := now.AddDate(0, 0, i).Format("2006-01-02")
		for _, c := range d.Companies {
			st, has := states[c.ID]
			pb, ok := books[st.Playbook]
			if !has {
				pb, ok = playbookFor(d.Playbooks, c)
			}
			if !ok {
				continue
			}
			r := Advance(SeqInput{Today: day, Playbook: pb, State: st, Company: c, People: people, Touches: d.Touches,
				Signals: d.Signals, Drafts: drafts, Templates: tpls, Vars: seqVars(d.Settings)})
			if pb.IsGraph() {
				out = append(out, planGraphDay(day, c, st, &r, people, &drafts)...)
				states[c.ID] = r.State
				continue
			}
			task := r.Draft == nil && strings.HasPrefix(r.Waiting, "a LinkedIn task for")
			if task && (i == 0 || r.Changed) {
				out = append(out, PlanItem{Date: day, CompanyID: c.ID, PersonID: r.State.PersonID, Kind: "task", Text: r.Waiting})
			}
			if !r.Changed && r.Draft == nil {
				continue
			}
			for _, e := range r.State.History[len(st.History):] {
				if e.Kind == "draft" {
					continue
				}
				out = append(out, PlanItem{Date: day, CompanyID: c.ID, PersonID: e.PersonID, Kind: e.Kind, Text: e.Reason})
			}
			if r.Draft != nil {
				dr := *r.Draft
				dr.ID, dr.Status, dr.SentAt, dr.CreatedAt = "plan-"+c.ID+"-"+day, DraftSent, day, day
				drafts = append(drafts, dr)
				out = append(out, PlanItem{Date: day, CompanyID: c.ID, PersonID: dr.PersonID, Kind: "email",
					Text: dr.Subject + " → " + nameOf(people, dr.PersonID)})
			}
			states[c.ID] = r.State
		}
	}
	return out
}

// planGraphDay is one day of a graph sequence in the week ahead: the
// decisions, each email (approved and sent the day it is made) and each
// task (done the day it appears).
func planGraphDay(day string, c Company, before Sequence, r *SeqResult, people []PersonView, drafts *[]Draft) []PlanItem {
	var out []PlanItem
	for _, e := range r.State.History[min(len(before.History), len(r.State.History)):] {
		if e.Kind == "draft" || e.Kind == "task" {
			continue
		}
		out = append(out, PlanItem{Date: day, CompanyID: c.ID, PersonID: e.PersonID, Kind: e.Kind, Text: e.Reason})
	}
	for _, dr := range r.Drafts {
		dr.ID, dr.Status, dr.SentAt, dr.CreatedAt = "plan-"+c.ID+"-"+day+"-"+dr.PersonID+"-"+dr.Step, DraftSent, day, day
		*drafts = append(*drafts, dr)
		out = append(out, PlanItem{Date: day, CompanyID: c.ID, PersonID: dr.PersonID, Kind: "email", Text: dr.Subject + " → " + nameOf(people, dr.PersonID)})
	}
	for _, t := range r.Tasks {
		out = append(out, PlanItem{Date: day, CompanyID: c.ID, PersonID: t.PersonID, Kind: "task", Text: t.Label + " — " + nameOf(people, t.PersonID)})
		r.State, _ = MarkTaskDone(r.State, t.PersonID)
	}
	return out
}

// playbookFor is the playbook that enrols a company on its own: the first
// by id whose applies_to matches.
func playbookFor(books []Playbook, c Company) (Playbook, bool) {
	sorted := append([]Playbook(nil), books...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	for _, p := range sorted {
		if p.Applies(c) {
			return p, true
		}
	}
	return Playbook{}, false
}

// PlaybookFor is playbookFor for the executor.
func PlaybookFor(books []Playbook, c Company) (Playbook, bool) { return playbookFor(books, c) }
