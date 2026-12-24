package portal

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/aenix-io/aemarket/pkg/crmapi"
	"github.com/aenix-io/aemarket/pkg/portal"
)

// MemberView is a membership as employees see it.
type MemberView struct {
	portal.Membership
	// State replaces the stored one: an access past its term is expired.
	State portal.MemberState `json:"state"`
	Name  string             `json:"name"`
	// CardEmail is the address on the person's card when it is no longer
	// the one they sign in with.
	CardEmail string `json:"card_email,omitempty"`
	// Unconfirmed is set while the portal has not answered that a closed
	// access is closed.
	Unconfirmed bool `json:"unconfirmed"`
}

// SpaceView is a space with its people.
type SpaceView struct {
	portal.Space
	Company     string        `json:"company"`
	Phase       string        `json:"phase"`
	Contact     *EmployeeView `json:"contact"`
	Members     []MemberView  `json:"members"`
	NeedsPerson bool          `json:"needs_responsible"`
}

// EmployeeView is an employee as the Portal tab shows them.
type EmployeeView struct {
	Login string `json:"login"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
}

// CandidateView is a person of the company who can be invited.
type CandidateView struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Title    string   `json:"title,omitempty"`
	Email    string   `json:"email,omitempty"`
	Warnings []string `json:"warnings"`
}

// CompanyView is the Portal tab of a company.
type CompanyView struct {
	Links     []LinkState     `json:"links"`
	Spaces    []SpaceView     `json:"spaces"`
	People    []CandidateView `json:"people"`
	Employees []EmployeeView  `json:"employees"`
	// Days are the usual terms by face.
	Days map[portal.Face]int `json:"days"`
}

// Links are the states of the connected portals.
func (m *Module) Links() []LinkState {
	out := []LinkState{}
	for _, f := range portal.Faces {
		if l := m.links[f]; l != nil {
			out = append(out, l.snapshot(m.Now()))
		}
	}
	return out
}

// Spaces are all the spaces, the newest first.
func (m *Module) Spaces() ([]SpaceView, error) {
	d, err := m.repo.load()
	if err != nil {
		return nil, err
	}
	out := []SpaceView{}
	for _, s := range d.Spaces {
		v, err := m.view(d, s)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b SpaceView) int { return compareStrings(b.CreatedAt, a.CreatedAt, a.ID, b.ID) })
	return out, nil
}

// Company is everything the Portal tab of a company shows.
func (m *Module) Company(id string) (CompanyView, error) {
	out := CompanyView{Links: m.Links(), Spaces: []SpaceView{}, People: []CandidateView{}, Employees: []EmployeeView{}, Days: map[portal.Face]int{}}
	c, err := m.crm.Company(id)
	if err != nil {
		return out, missing(err, "This company is not on record any more.")
	}
	all, err := m.Spaces()
	if err != nil {
		return out, err
	}
	for _, s := range all {
		if s.CompanyID == c.ID {
			out.Spaces = append(out.Spaces, s)
		}
	}
	people, err := m.crm.People(c.ID)
	if err != nil {
		return out, err
	}
	for _, p := range people {
		if !p.Excluded {
			out.People = append(out.People, CandidateView{ID: p.ID, Name: p.Name, Title: p.Title, Email: p.Email, Warnings: Warnings(p)})
		}
	}
	staff, err := m.crm.Employees()
	if err != nil {
		return out, err
	}
	for _, e := range staff {
		if e.Portal {
			out.Employees = append(out.Employees, EmployeeView{Login: e.Login, Name: e.Name, Email: e.Email})
		}
	}
	for _, f := range portal.Faces {
		t, err := m.term(f, c.ID, 0)
		if err != nil {
			return out, err
		}
		out.Days[f] = int(t / (24 * time.Hour))
	}
	return out, nil
}

func (m *Module) view(d portal.Data, s portal.Space) (SpaceView, error) {
	v := SpaceView{Space: s, Members: []MemberView{}}
	c, err := m.crm.Company(s.CompanyID)
	if err != nil && !errors.Is(err, crmapi.ErrNotFound) {
		return v, err
	}
	if err == nil {
		v.CompanyID, v.Company = c.ID, c.Name
		if v.Phase, err = phaseOf(m.crm, s.Face, c.ID); err != nil {
			return v, err
		}
	}
	if e, err := m.crm.Employee(s.Responsible); err == nil {
		v.Contact = &EmployeeView{Login: e.Login, Name: e.Name, Email: e.Email}
		v.NeedsPerson = !e.Portal && !s.Closed()
	} else {
		v.NeedsPerson = !s.Closed()
	}
	for _, x := range d.Members {
		if x.SpaceID != s.ID {
			continue
		}
		mv := MemberView{Membership: x, State: x.StateAt(m.Now()), Unconfirmed: x.State == portal.MemberRevoked && x.ConfirmedAt == ""}
		if p, err := m.crm.Person(x.PersonID); err == nil {
			// The card may have been merged into another one since.
			mv.PersonID, mv.Name = p.ID, p.Name
			if x.State != portal.MemberRevoked && !sameAddress(p.Email, x.Email) {
				mv.CardEmail = p.Email
			}
		}
		v.Members = append(v.Members, mv)
	}
	slices.SortFunc(v.Members, func(a, b MemberView) int { return compareStrings(b.InvitedAt, a.InvitedAt, a.ID, b.ID) })
	return v, nil
}

// Space is one space with its people.
func (m *Module) Space(id string) (SpaceView, error) {
	d, err := m.repo.load()
	if err != nil {
		return SpaceView{}, err
	}
	s := d.Space(id)
	if s == nil {
		return SpaceView{}, refuse(http.StatusNotFound, "notFound", "There is no such space.")
	}
	return m.view(d, *s)
}
