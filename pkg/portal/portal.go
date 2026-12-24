// Package portal is the model of the client and partner portals inside the
// CRM: the spaces the company shares with one organization each, and the
// memberships that let a person of it in. The records live in the directory
// portal/ of the data repository; internal/portal keeps them and delivers
// what guests may see. The package knows the CRM's records by their ids
// alone.
package portal

import (
	"fmt"
	"math"
	"slices"
	"time"
)

// Face is one of the two portals.
type Face string

// The faces.
const (
	Client  Face = "client"
	Partner Face = "partner"
)

// Faces lists the faces.
var Faces = []Face{Client, Partner}

// Languages are the languages a portal writes to its guests in.
var Languages = []string{"en", "ru"}

// The terms of access. Before a purchase it is short; a client and a
// partner get a year.
const (
	TrialTerm  = 90 * 24 * time.Hour
	ClientTerm = 365 * 24 * time.Hour
	// RemindBefore is how long before the end the employee is asked to
	// extend an access.
	RemindBefore = 14 * 24 * time.Hour
)

// SpaceState is how far a space is.
type SpaceState string

// The states of a space. A space is closing until the portal confirmed that
// nobody of the organization can enter.
const (
	SpaceOpen    SpaceState = "open"
	SpaceClosing SpaceState = "closing"
	SpaceClosed  SpaceState = "closed"
)

// Space is everything the company shares with one organization on one face.
// Its id is the organization's key in the addresses guests see, so it is
// random and says nothing about the CRM.
type Space struct {
	ID        string     `yaml:"-" json:"id"`
	Face      Face       `yaml:"face" json:"face"`
	CompanyID string     `yaml:"company_id" json:"company_id"`
	State     SpaceState `yaml:"state" json:"state"`
	// Responsible is the login of the employee guests see as their contact,
	// Title the position shown beside the name.
	Responsible string `yaml:"responsible" json:"responsible"`
	Title       string `yaml:"title,omitempty" json:"title,omitempty"`
	Language    string `yaml:"language" json:"language"`
	CreatedAt   string `yaml:"created_at" json:"created_at"`
	CreatedBy   string `yaml:"created_by" json:"created_by"`
	ClosedAt    string `yaml:"closed_at,omitempty" json:"closed_at,omitempty"`
	ClosedBy    string `yaml:"closed_by,omitempty" json:"closed_by,omitempty"`
	// OrphanedAt is when the administrators were asked to name another
	// responsible employee, because this one lost the right.
	OrphanedAt string `yaml:"orphaned_at,omitempty" json:"orphaned_at,omitempty"`
}

// Closed reports a space that takes no new members.
func (s Space) Closed() bool { return s.State != SpaceOpen }

// MemberState is what a membership allows.
type MemberState string

// The states of a membership. Expired is never stored: it follows from the
// term.
const (
	MemberInvited MemberState = "invited"
	MemberActive  MemberState = "active"
	MemberExpired MemberState = "expired"
	MemberRevoked MemberState = "revoked"
)

// RoleMember is the only role so far.
const RoleMember = "member"

// Reason is why a membership was closed.
type Reason string

// The reasons.
const (
	ReasonEmployee       Reason = "employee"        // an employee closed it
	ReasonLeft           Reason = "left"            // the person left the company
	ReasonExcluded       Reason = "excluded"        // the person was excluded in the CRM
	ReasonDeleted        Reason = "deleted"         // the person was deleted
	ReasonCompanyDeleted Reason = "company_deleted" // the company was deleted
	ReasonReplaced       Reason = "replaced"        // a new invitation to another address
	ReasonSpaceClosed    Reason = "space_closed"    // the whole space was closed
	ReasonRestored       Reason = "restored"        // the portal had it closed when the CRM came back from a backup
)

// Membership lets one person of the organization in. The address is the one
// of the invitation: a later change of the person's card does not move it,
// because whoever can edit a card could otherwise sign in as the guest.
type Membership struct {
	ID       string      `yaml:"-" json:"id"`
	SpaceID  string      `yaml:"space_id" json:"space_id"`
	PersonID string      `yaml:"person_id" json:"person_id"`
	Email    string      `yaml:"email" json:"email"`
	Role     string      `yaml:"role" json:"role"`
	State    MemberState `yaml:"state" json:"state"`
	// Version grows with every change of the access. The portal never goes
	// back to a lower one.
	Version   int64  `yaml:"version" json:"version"`
	ExpiresAt string `yaml:"expires_at" json:"expires_at"`
	InvitedAt string `yaml:"invited_at" json:"invited_at"`
	InvitedBy string `yaml:"invited_by" json:"invited_by"`
	// JoinedAt is the first sign-in, as the portal reported it.
	JoinedAt  string `yaml:"joined_at,omitempty" json:"joined_at,omitempty"`
	RevokedAt string `yaml:"revoked_at,omitempty" json:"revoked_at,omitempty"`
	RevokedBy string `yaml:"revoked_by,omitempty" json:"revoked_by,omitempty"`
	Reason    Reason `yaml:"reason,omitempty" json:"reason,omitempty"`
	// ConfirmedAt is when the portal answered that the access is closed.
	ConfirmedAt string `yaml:"confirmed_at,omitempty" json:"confirmed_at,omitempty"`
	// RemindedFor is the end of the term the employee was reminded of.
	RemindedFor string `yaml:"reminded_for,omitempty" json:"-"`
}

// Expires is the end of the term; the zero time when it does not read, so
// a damaged record lets nobody in.
func (m Membership) Expires() time.Time {
	t, err := time.Parse(time.RFC3339, m.ExpiresAt)
	if err != nil {
		return time.Time{}
	}
	return t
}

// StateAt is the state at a time.
func (m Membership) StateAt(now time.Time) MemberState {
	if m.State != MemberRevoked && !now.Before(m.Expires()) {
		return MemberExpired
	}
	return m.State
}

// Live reports a membership that lets its guest in.
func (m Membership) Live(now time.Time) bool {
	s := m.StateAt(now)
	return s == MemberInvited || s == MemberActive
}

// Revoke closes a membership for good.
func (m *Membership) Revoke(by string, why Reason, now time.Time) {
	if m.State == MemberRevoked {
		return
	}
	m.State, m.Reason, m.RevokedBy, m.RevokedAt = MemberRevoked, why, by, now.UTC().Format(time.RFC3339)
	m.Bump()
}

// Bump raises the version for a change. It stays at the end of the range
// instead of going around, and a damaged negative one starts again, so an
// access can always be closed: the portal closes it at the version it has
// or at the one it is told, whichever is higher.
func (m *Membership) Bump() {
	if m.Version < math.MaxInt64 {
		m.Version = max(m.Version, 0) + 1
	}
}

// Mark names one state of the records a face is told about. A portal keeps
// the mark it was last given, so a CRM that came back from a backup sees a
// mark it does not know and stops.
type Mark struct {
	Revision int64  `yaml:"revision" json:"revision"`
	ID       string `yaml:"id" json:"id"`
}

// maxMarks is how many marks are kept: as many changes may pass without the
// portal answering.
const maxMarks = 1000

// Link is what the records remember of a face.
type Link struct {
	Marks []Mark `yaml:"marks" json:"marks"`
}

// Current is the mark of the records as they are; zero before the first.
func (l Link) Current() Mark {
	if len(l.Marks) == 0 {
		return Mark{}
	}
	return l.Marks[len(l.Marks)-1]
}

// Knows reports a mark these records went through; a portal that was told
// nothing yet has the mark "".
func (l Link) Knows(id string) bool {
	return id == "" || slices.ContainsFunc(l.Marks, func(m Mark) bool { return m.ID == id })
}

// Add appends a mark.
func (l *Link) Add(m Mark) {
	l.Marks = append(l.Marks, m)
	if n := len(l.Marks) - maxMarks; n > 0 {
		l.Marks = slices.Clone(l.Marks[n:])
	}
}

// Event is an entry of the module's journal, written in the commit of the
// change it tells about: what changed, never the values.
type Event struct {
	ID     string   `yaml:"-" json:"id"`
	Kind   string   `yaml:"kind" json:"kind"`
	Ref    string   `yaml:"ref" json:"ref"`
	At     string   `yaml:"at" json:"at"`
	Actor  string   `yaml:"actor" json:"actor"`
	Fields []string `yaml:"fields,omitempty" json:"fields,omitempty"`
}

// EventMembership tells that a membership was made or changed, EventSpace
// that a space was.
const (
	EventMembership = "portal.membership.changed"
	EventSpace      = "portal.space.changed"
)

// Data is everything the module keeps, without the journal.
type Data struct {
	Spaces  []Space
	Members []Membership
	Links   map[Face]Link
}

// Clone copies the data, so a change that fails leaves nothing behind.
func (d Data) Clone() Data {
	out := Data{Spaces: slices.Clone(d.Spaces), Members: slices.Clone(d.Members), Links: map[Face]Link{}}
	for f, l := range d.Links {
		out.Links[f] = Link{Marks: slices.Clone(l.Marks)}
	}
	return out
}

// Space finds a space; nil when there is none.
func (d *Data) Space(id string) *Space {
	if i := slices.IndexFunc(d.Spaces, func(s Space) bool { return s.ID == id }); i >= 0 {
		return &d.Spaces[i]
	}
	return nil
}

// Member finds a membership; nil when there is none.
func (d *Data) Member(id string) *Membership {
	if i := slices.IndexFunc(d.Members, func(m Membership) bool { return m.ID == id }); i >= 0 {
		return &d.Members[i]
	}
	return nil
}

// Problems checks what holds in every state of the records and names what
// breaks it.
func (d Data) Problems(now time.Time) []string {
	var out []string
	fail := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	open := map[string]string{}
	spaces := map[string]Space{}
	for _, s := range d.Spaces {
		spaces[s.ID] = s
		if !slices.Contains(Faces, s.Face) || s.CompanyID == "" || s.Responsible == "" || !slices.Contains(Languages, s.Language) {
			fail("space %s is not complete", s.ID)
		}
		if s.State == SpaceClosed {
			continue
		}
		key := string(s.Face) + " " + s.CompanyID
		if other, taken := open[key]; taken {
			fail("spaces %s and %s belong to one company", other, s.ID)
		}
		open[key] = s.ID
	}
	people := map[string]bool{}
	for _, m := range d.Members {
		s, ok := spaces[m.SpaceID]
		switch {
		case !ok:
			fail("membership %s has no space", m.ID)
		case m.Version < 1 || m.Role != RoleMember || m.Expires().IsZero():
			fail("membership %s is not complete", m.ID)
		case m.State != MemberRevoked && s.Closed():
			fail("membership %s is open in a closed space", m.ID)
		}
		if !m.Live(now) {
			continue
		}
		key := m.SpaceID + " " + m.Email
		if m.Email == "" || people[key] {
			fail("membership %s repeats an address of its space or has none", m.ID)
		}
		people[key] = true
	}
	return out
}
