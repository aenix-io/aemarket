package sales

import (
	"sort"
	"strings"
	"time"
)

// The outreach reports: how each step of each playbook did, and the inbox
// of the answers the sequences got. Design: docs/design/crm.md, "Outreach:
// branching multi-person sequences".

// StepStat is how one step of a playbook did over every sequence that ran
// it: the people who reached it, and for an email step the emails sent and
// what came back.
type StepStat struct {
	Playbook string `json:"playbook"`
	Step     string `json:"step"`
	// Reached counts the people (per company) whose sequence came to the
	// step: a draft, a task, a branch or a skip there.
	Reached int `json:"reached"`
	Sent    int `json:"sent"`
	Replied int `json:"replied"`
	// Negative counts the replies that said no; they are in Replied too.
	Negative int `json:"negative"`
	Bounced  int `json:"bounced"`
}

// StepReport counts, per playbook and step in the playbook's order, the
// people who reached the step and, for the emails, those sent, replied
// to and bounced. Steps nobody reached are listed with zeros, so the
// report shows where the people stop.
func StepReport(playbooks []Playbook, sequences []Sequence, drafts []Draft) []StepStat {
	type key struct{ pb, step string }
	m := map[key]*StepStat{}
	var order []key
	for _, pb := range playbooks {
		for _, s := range pb.Steps {
			k := key{pb.ID, s.ID}
			if m[k] == nil {
				m[k] = &StepStat{Playbook: pb.ID, Step: s.ID}
				order = append(order, k)
			}
		}
	}
	reached := map[key]map[string]bool{}
	for _, q := range sequences {
		for _, e := range q.History {
			k := key{q.Playbook, e.Step}
			if e.Step == "" || m[k] == nil {
				continue
			}
			if reached[k] == nil {
				reached[k] = map[string]bool{}
			}
			reached[k][q.CompanyID+"/"+e.PersonID] = true
		}
	}
	for _, d := range drafts {
		s := m[key{d.Playbook, d.Step}]
		if s == nil || d.Status != DraftSent {
			continue
		}
		s.Sent++
		switch d.Reply {
		case ReplyReply:
			s.Replied++
		case ReplyNegative:
			s.Replied++
			s.Negative++
		case ReplyBounce:
			s.Bounced++
		}
	}
	out := make([]StepStat, 0, len(order))
	for _, k := range order {
		s := m[k]
		s.Reached = len(reached[k])
		out = append(out, *s)
	}
	return out
}

// The kinds of an answer in the replies inbox.
const (
	AnswerReply       = "reply"
	AnswerNegative    = "negative"
	AnswerOutOfOffice = "out_of_office"
	AnswerBounce      = "bounce"
	AnswerLogged      = "logged"
)

// Answer is one answer a sequence got: an email reply (or a refusal, an
// out-of-office, a bounce) read from a mailbox, or a reply logged by hand
// (LinkedIn) at a company while its sequence ran.
type Answer struct {
	At        string `json:"at"`
	Kind      string `json:"kind"`
	CompanyID string `json:"company_id"`
	PersonID  string `json:"person_id"`
	Playbook  string `json:"playbook"`
	Step      string `json:"step,omitempty"`
	// Text is the subject of the email answered, or the touch's note.
	Text    string `json:"text,omitempty"`
	DraftID string `json:"draft_id,omitempty"`
	TouchID string `json:"touch_id,omitempty"`
}

// answerDays is how far back the replies inbox looks; answerCap is the
// most it shows.
const (
	answerDays = 90
	answerCap  = 300
)

// Answers is the replies inbox: the answers to the sequences of the last
// 90 days, the newest first. The replies the executor read from a mailbox
// come from the drafts; the replies logged by hand are the replied touches
// of a company's people on or after its sequence started, except those the
// executor logged itself.
func Answers(sequences []Sequence, drafts []Draft, touches []Touch, people []Person, now time.Time) []Answer {
	since := now.AddDate(0, 0, -answerDays).Format("2006-01-02")
	var out []Answer
	for _, d := range drafts {
		if d.Reply == "" || dayKey(d.ReplyAt) < since {
			continue
		}
		out = append(out, Answer{At: d.ReplyAt, Kind: d.Reply, CompanyID: d.CompanyID, PersonID: d.PersonID, Playbook: d.Playbook,
			Step: d.Step, Text: d.Subject, DraftID: d.ID})
	}
	started := map[string]Sequence{}
	for _, q := range sequences {
		if q.StartedAt != "" {
			started[q.CompanyID] = q
		}
	}
	companyOf := map[string]string{}
	for _, p := range people {
		companyOf[p.ID] = p.CompanyID
	}
	for _, t := range touches {
		if t.Kind != TouchReplied || t.By == "aemarket" || dayKey(t.At) < since {
			continue
		}
		c := t.CompanyID
		if c == "" {
			c = companyOf[t.PersonID]
		}
		q, ok := started[c]
		if !ok || dayKey(t.At) < q.StartedAt || strings.HasPrefix(t.Note, "Email reply") {
			continue
		}
		out = append(out, Answer{At: dayKey(t.At), Kind: AnswerLogged, CompanyID: c, PersonID: t.PersonID, Playbook: q.Playbook,
			Text: t.Note, TouchID: t.ID})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At > out[j].At
		}
		return out[i].DraftID+out[i].TouchID > out[j].DraftID+out[j].TouchID
	})
	if len(out) > answerCap {
		out = out[:answerCap]
	}
	return out
}
