package service

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Snoozing people, decisions in batches (an assistant hands her Claude a
// day's decisions at once), and a person's LinkedIn post kept in the
// person's row rather than as company news. Design:
// docs/design/assistant-prep.md, sections 5–7.

// ---- snoozing ----

// SnoozeInput is how long a person is put off and why.
type SnoozeInput struct {
	Days   int    `json:"days,omitempty" jsonschema:"14, 30, 60 or 90; 14 when empty"`
	Reason string `json:"reason,omitempty" jsonschema:"quiet_linkedin (fits by role but posts nothing on LinkedIn) or other; quiet_linkedin when empty"`
	Note   string `json:"note,omitempty" jsonschema:"free text: what was found"`
}

// PersonDone is one person a batch changed; Until is the return date of a
// snoozed person.
type PersonDone struct {
	PersonID string `json:"person_id"`
	Name     string `json:"name"`
	Until    string `json:"until,omitempty"`
}

// BatchResult says which people a batch changed and which it skipped.
type BatchResult struct {
	People  []PersonDone `json:"people"`
	Skipped []string     `json:"skipped"` // "<id or name>: <why>"
}

func newBatch() BatchResult { return BatchResult{People: []PersonDone{}, Skipped: []string{}} }

// batch walks the people a call names, once each, over a working copy of
// the people so that each change sees the ones before it; do changes a
// person or says why it skips them. The changed people come back in order.
func (s *Service) batch(ids []string, do func(people []model.Person, p *model.Person) (string, error)) ([]model.Person, BatchResult) {
	res := newBatch()
	people := s.store.Data().People
	idx := map[string]int{}
	for i, p := range people {
		idx[p.ID] = i
	}
	var changed []model.Person
	seen := map[string]bool{}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		i, ok := idx[id]
		switch {
		case !ok:
			res.Skipped = append(res.Skipped, id+": no such person")
			continue
		case seen[id]:
			continue
		}
		seen[id] = true
		p := people[i]
		until, err := do(people, &p)
		if err != nil {
			res.Skipped = append(res.Skipped, p.Name+": "+err.Error())
			continue
		}
		people[i] = p
		changed = append(changed, p)
		res.People = append(res.People, PersonDone{PersonID: p.ID, Name: p.Name, Until: until})
	}
	return changed, res
}

// summary names one person, or counts many.
func summary(verb string, res BatchResult, tail string) string {
	if len(res.People) == 1 {
		return verb + " person " + res.People[0].Name + tail
	}
	return fmt.Sprintf("%s %d people%s", verb, len(res.People), tail)
}

// SnoozePeople puts people off: each comes back on the first day on or after
// today + days on which fewer than the settings' returns per day come back,
// so a batch returns a few a day. One commit.
func (s *Service) SnoozePeople(actor string, ids []string, in SnoozeInput) (BatchResult, error) {
	days := in.Days
	if days == 0 {
		days = model.SnoozeDays[0]
	}
	if !model.ValidSnoozeDays(days) {
		return newBatch(), invalid("Snooze for 14, 30, 60 or 90 days.")
	}
	reason := model.SnoozeReason(strings.TrimSpace(in.Reason))
	if reason == "" {
		reason = model.SnoozeQuietLinkedIn
	}
	if !reason.Valid() {
		return newBatch(), invalid("The reason is a quiet LinkedIn or other, not \"%s\".", in.Reason)
	}
	if len(ids) == 0 {
		return newBatch(), invalid("Choose the people.")
	}
	today, _ := model.Day(s.Today())
	base := today.Add(time.Duration(days) * 24 * time.Hour).Format("2006-01-02")
	perDay := s.store.Data().Settings.Normalized().SnoozeReturnsPerDay
	note, at := strings.TrimSpace(in.Note), s.stamp()
	changed, res := s.batch(ids, func(people []model.Person, p *model.Person) (string, error) {
		if p.Excluded != nil {
			return "", fmt.Errorf("excluded")
		}
		until := model.SnoozeUntil(people, p.ID, base, perDay)
		p.Snoozed = &model.Snooze{Until: until, Reason: reason, Note: note, By: actor, At: at}
		p.Prepared = nil
		return until, nil
	})
	if len(changed) == 0 {
		return res, nil
	}
	return res, s.store.Apply(actor, summary("snooze", res, fmt.Sprintf(" for %d days", days)), store.Change{People: changed})
}

// UnsnoozePeople brings snoozed people back now. One commit.
func (s *Service) UnsnoozePeople(actor string, ids []string) (BatchResult, error) {
	if len(ids) == 0 {
		return newBatch(), invalid("Choose the people.")
	}
	changed, res := s.batch(ids, func(_ []model.Person, p *model.Person) (string, error) {
		if p.Snoozed == nil {
			return "", fmt.Errorf("not snoozed")
		}
		p.Snoozed = nil
		return "", nil
	})
	if len(changed) == 0 {
		return res, nil
	}
	return res, s.store.Apply(actor, summary("unsnooze", res, ""), store.Change{People: changed})
}

// SnoozePerson snoozes one person and returns them.
func (s *Service) SnoozePerson(actor, id string, in SnoozeInput) (model.Person, error) {
	return s.onePerson(id, func() (BatchResult, error) { return s.SnoozePeople(actor, []string{id}, in) })
}

// UnsnoozePerson brings one snoozed person back and returns them.
func (s *Service) UnsnoozePerson(actor, id string) (model.Person, error) {
	p, err := s.person(s.store.Data(), id)
	if err != nil {
		return p, err
	}
	if p.Snoozed == nil {
		return p, errf(http.StatusConflict, "notSnoozed", "%s is not snoozed", p.Name)
	}
	return s.onePerson(id, func() (BatchResult, error) { return s.UnsnoozePeople(actor, []string{id}) })
}

// onePerson runs a batch of one and returns the person as written, or why
// they were skipped.
func (s *Service) onePerson(id string, run func() (BatchResult, error)) (model.Person, error) {
	p, err := s.person(s.store.Data(), id)
	if err != nil {
		return p, err
	}
	res, err := run()
	if err != nil {
		return p, err
	}
	if len(res.Skipped) > 0 {
		return p, errf(http.StatusConflict, "skipped", "%s", res.Skipped[0])
	}
	return s.person(s.store.Data(), id)
}

// ---- batches of the assistant's other decisions ----

// ExcludePeople takes people out of every list with one reason. One commit.
func (s *Service) ExcludePeople(actor string, ids []string, in ExcludeInput) (BatchResult, error) {
	reason := model.ExclusionReason(strings.TrimSpace(in.Reason))
	if !reason.Valid() {
		return newBatch(), invalid("The reason is a broken account, the wrong person, not relevant, a duplicate or other, not \"%s\".", in.Reason)
	}
	if len(ids) == 0 {
		return newBatch(), invalid("Choose the people.")
	}
	note, at := strings.TrimSpace(in.Note), s.stamp()
	changed, res := s.batch(ids, func(_ []model.Person, p *model.Person) (string, error) {
		p.Excluded = &model.Exclusion{Reason: reason, Note: note, By: actor, At: at}
		p.Prepared = nil
		return "", nil
	})
	if len(changed) == 0 {
		return res, nil
	}
	return res, s.store.Apply(actor, summary("exclude", res, " ("+string(reason)+")"), store.Change{People: changed})
}

// PostItem is the post of one person to comment on next.
type PostItem struct {
	PersonID string `json:"person_id"`
	PostInput
}

// SetPosts records the posts to comment on for many people. One commit.
func (s *Service) SetPosts(actor string, items []PostItem) (BatchResult, error) {
	if len(items) == 0 {
		return newBatch(), invalid("Give each post its person, address and a note about it.")
	}
	byID := map[string]PostInput{}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		id := strings.TrimSpace(it.PersonID)
		byID[id] = it.PostInput
		ids = append(ids, id)
	}
	at := s.stamp()
	changed, res := s.batch(ids, func(_ []model.Person, p *model.Person) (string, error) {
		in := byID[p.ID]
		pick, err := postPick(in.URL, in.About, actor, at)
		if err != nil {
			return "", err
		}
		p.Post = pick
		return "", nil
	})
	if len(changed) == 0 {
		return res, nil
	}
	return res, s.store.Apply(actor, summary("post to comment for", res, ""), store.Change{People: changed})
}

// postPick checks a post's address and line.
func postPick(rawURL, rawAbout, actor, at string) (*model.PostPick, error) {
	u, about := strings.TrimSpace(rawURL), strings.TrimSpace(rawAbout)
	switch {
	case !model.ValidPostURL(u):
		return nil, invalid("The post's address must start with http:// or https://.")
	case !model.ValidPostAbout(about):
		return nil, invalid("The note about the post is one line of at most %d characters.", model.PostAboutMax)
	}
	return &model.PostPick{URL: u, About: about, By: actor, At: at}, nil
}
