package service

import (
	"fmt"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Presences at events: a signal that a tracked company or person will be at
// a conference or an exhibition, speaking, exhibiting, sponsoring or
// attending; and the matching of an event's programme against our list.

// fillPresence ties a signal to an event: the category is event, the
// presence attending unless said, the title and the link the event's when
// none is given.
func fillPresence(d model.Dataset, x *model.Signal, in SignalInput) error {
	x.EventID, x.Presence = strings.TrimSpace(in.EventID), strings.TrimSpace(in.Presence)
	if x.EventID == "" {
		if x.Presence != "" {
			return invalid("Choose the event first.")
		}
		return nil
	}
	e, ok := findEvent(d, x.EventID)
	if !ok {
		return NotFound("event", x.EventID)
	}
	if x.Presence == "" {
		x.Presence = model.PresenceAttending
	}
	if !oneOf(x.Presence, model.Presences) {
		return invalid("unknown presence \"%s\" (%s)", x.Presence, strings.Join(model.Presences, ", "))
	}
	x.Category = model.SignalEvent
	if x.Title == "" {
		x.Title = presenceTitle(x.Presence, e)
	}
	if x.URL == "" {
		x.URL = e.URL
	}
	return nil
}

func presenceTitle(presence string, e model.Event) string {
	return strings.ToUpper(presence[:1]) + presence[1:] + " at " + e.Name
}

func findEvent(d model.Dataset, id string) (model.Event, bool) {
	for _, e := range d.Events {
		if e.ID == id {
			return e, true
		}
	}
	return model.Event{}, false
}

// attendanceOnRecord reports the same presence at the same event of the
// same person (or company, or untracked name) already recorded.
func attendanceOnRecord(have []model.Signal, x model.Signal) bool {
	for _, h := range have {
		if h.EventID != x.EventID || h.Presence != x.Presence {
			continue
		}
		switch {
		case x.PersonID != "":
			if h.PersonID == x.PersonID {
				return true
			}
		case x.CompanyID != "":
			if h.PersonID == "" && h.CompanyID == x.CompanyID && strings.EqualFold(h.PersonName, x.PersonName) {
				return true
			}
		case h.PersonID == "" && h.CompanyID == "" && strings.EqualFold(h.PersonName, x.PersonName):
			return true
		}
	}
	return false
}

// AttendeeName is a person named on an event's programme or list.
type AttendeeName struct {
	Name     string `json:"name"`
	Company  string `json:"company,omitempty" jsonschema:"their company as the programme gives it; the tracked person there is preferred"`
	Role     string `json:"role,omitempty" jsonschema:"their role at the event, e.g. keynote speaker"`
	Presence string `json:"presence,omitempty" jsonschema:"speaking, exhibiting, sponsoring or attending (default)"`
}

// AttendeeCompany is a company named on an event's exhibitor or sponsor
// list.
type AttendeeCompany struct {
	Name     string `json:"name" jsonschema:"the company's name or domain"`
	Presence string `json:"presence,omitempty" jsonschema:"speaking, exhibiting, sponsoring or attending (default)"`
}

// AttendeeMatch is one name found on our list.
type AttendeeMatch struct {
	Name      string `json:"name"`
	PersonID  string `json:"person_id,omitempty"`
	CompanyID string `json:"company_id,omitempty"`
	Presence  string `json:"presence"`
	// New is false when the presence was already on record.
	New bool `json:"new"`
}

// AttendeesResult is what a match of an event's names found.
type AttendeesResult struct {
	Matched   []AttendeeMatch `json:"matched"`
	Unmatched []string        `json:"unmatched"` // "<name>: <why>"
}

// MatchEventAttendees records, for every name of an event's programme or
// exhibitor list that is a tracked person or company, a signal that they
// will be there. It is idempotent: a presence already on record is
// reported, not repeated.
func (s *Service) MatchEventAttendees(actor, source, eventID string, names []AttendeeName, companies []AttendeeCompany) (AttendeesResult, error) {
	d := s.store.Data()
	res := AttendeesResult{Matched: []AttendeeMatch{}, Unmatched: []string{}}
	if _, ok := findEvent(d, eventID); !ok {
		return res, NotFound("event", eventID)
	}
	var ins []SignalInput
	var matches []AttendeeMatch
	for _, n := range names {
		p, why := matchAttendee(d, n)
		if why != "" {
			res.Unmatched = append(res.Unmatched, n.Name+": "+why)
			continue
		}
		ins = append(ins, SignalInput{CompanyID: p.CompanyID, PersonID: p.ID, EventID: eventID, Presence: n.Presence, Summary: strings.TrimSpace(n.Role)})
		matches = append(matches, AttendeeMatch{Name: p.Name, PersonID: p.ID, CompanyID: p.CompanyID})
	}
	for _, c := range companies {
		co, ok := matchCompany(d, c.Name)
		if !ok {
			res.Unmatched = append(res.Unmatched, c.Name+": no one tracked company of that name or domain")
			continue
		}
		ins = append(ins, SignalInput{CompanyID: co.ID, EventID: eventID, Presence: c.Presence})
		matches = append(matches, AttendeeMatch{Name: co.Name, CompanyID: co.ID})
	}
	have := append([]model.Signal(nil), d.Signals...)
	var added []model.Signal
	for i, in := range ins {
		x, err := s.signalFrom(d, actor, source, in)
		if err != nil {
			res.Unmatched = append(res.Unmatched, fmt.Sprintf("%s: %v", matches[i].Name, err))
			continue
		}
		m := matches[i]
		m.Presence, m.New = x.Presence, !duplicate(have, x)
		if m.New {
			have = append(have, x)
			added = append(added, x)
		}
		res.Matched = append(res.Matched, m)
	}
	if len(added) == 0 {
		return res, nil
	}
	return res, s.store.Apply(actor, fmt.Sprintf("record %d presence(s) at an event", len(added)), store.Change{Signals: added})
}

// matchAttendee finds the tracked person a programme's name stands for:
// the full name compared case- and accent-insensitively, the one at the
// named company preferred when several share the name.
func matchAttendee(d model.Dataset, n AttendeeName) (model.Person, string) {
	key := model.PersonNameKey(n.Name)
	if key == "" {
		return model.Person{}, "no name"
	}
	var found []model.Person
	for _, p := range d.People {
		if model.PersonNameKey(p.Name) == key {
			found = append(found, p)
		}
	}
	if len(found) > 1 && strings.TrimSpace(n.Company) != "" {
		var there []model.Person
		for _, p := range found {
			if worksAt(d, p, n.Company) {
				there = append(there, p)
			}
		}
		if len(there) > 0 {
			found = there
		}
	}
	switch len(found) {
	case 0:
		return model.Person{}, "no tracked person of that name"
	case 1:
		return found[0], ""
	}
	return model.Person{}, "several tracked people of that name"
}

// worksAt reports a person at a company named as text: their tracked
// company's name or domain, or their untracked employer.
func worksAt(d model.Dataset, p model.Person, company string) bool {
	if p.CompanyID != "" {
		if c, ok := findCompany(d, p.CompanyID); ok {
			return sameCompany(c, company)
		}
	}
	return p.Employer != "" && model.NameKey(p.Employer) == model.NameKey(company)
}

// sameCompany reports a company named by its name or its domain.
func sameCompany(c model.Company, name string) bool {
	if k := model.NameKey(name); k != "" && model.NameKey(c.Name) == k {
		return true
	}
	dom := model.NormalizeDomain(name)
	return c.Domain != "" && strings.Contains(dom, ".") && c.Domain == dom
}

// matchCompany finds the one tracked company of a name or a domain.
func matchCompany(d model.Dataset, name string) (model.Company, bool) {
	var found []model.Company
	for _, c := range d.Companies {
		if sameCompany(c, name) {
			found = append(found, c)
		}
	}
	if len(found) != 1 {
		return model.Company{}, false
	}
	return found[0], true
}
