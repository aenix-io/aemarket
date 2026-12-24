// Package portal is the CRM's module of the client and partner portals: it
// keeps the spaces and memberships (pkg/portal), closes an access when the
// person leaves, and brings each portal up to the records. The portal never
// calls the CRM; every connection starts here.
//
// The module reaches the CRM only through pkg/crmapi. What a guest sees is
// decided by a person in the browser: the REST layer lets no token through
// to Invite, Extend, SetSpace and Confirm.
package portal

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/crmapi"
	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
	"github.com/aenix-io/aemarket/pkg/platform/mail"
	"github.com/aenix-io/aemarket/pkg/portal"
)

// actorModule signs what the module does by itself.
const actorModule = "portal"

// Error is a refusal in words for the employee.
type Error struct {
	Status int
	Code   string
	Detail string
	// Warnings are what the employee has to confirm about an address.
	Warnings []string
	// Cause is the technical part, for administrators.
	Cause error
}

func (e *Error) Error() string { return e.Detail }
func (e *Error) Unwrap() error { return e.Cause }

func refuse(status int, code, format string, a ...any) error {
	return &Error{Status: status, Code: code, Detail: fmt.Sprintf(format, a...)}
}

func notConnected(f portal.Face) error {
	return refuse(http.StatusConflict, "portalNotConnected", "This installation has no %s portal.", f)
}

func unreachable(err error) error {
	return &Error{Status: http.StatusBadGateway, Code: "portalUnreachable", Detail: "The portal does not answer. Try again in a minute.", Cause: err}
}

// Config is what the module works with.
type Config struct {
	CRM   crmapi.CRM
	DB    *gitdb.DB
	Links map[portal.Face]LinkConfig
	Now   func() time.Time
	Log   *slog.Logger
}

// Module is the portals inside the CRM.
type Module struct {
	Now func() time.Time

	crm   crmapi.CRM
	repo  *repo
	links map[portal.Face]*link
	log   *slog.Logger
}

// New makes the module. Without links it keeps its records and answers that
// no portal is connected.
func New(c Config) (*Module, error) {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Log == nil {
		c.Log = slog.Default()
	}
	m := &Module{Now: c.Now, crm: c.CRM, repo: &repo{db: c.DB}, links: map[portal.Face]*link{}, log: c.Log}
	for f, conf := range c.Links {
		l, err := newLink(f, conf)
		if err != nil {
			return nil, fmt.Errorf("%s portal: %w", f, err)
		}
		m.links[f] = l
	}
	return m, nil
}

// Invitation asks to let a person of a company in.
type Invitation struct {
	Face      portal.Face `json:"face" jsonschema:"client or partner"`
	CompanyID string      `json:"company_id"`
	PersonID  string      `json:"person_id"`
	// Email is the address the decision is about. The card may have changed
	// since it was read, and then the invitation is refused.
	Email string `json:"email" jsonschema:"the person's address the invitation is for, as it was shown"`
	// Days is the term; 0 is the usual one: 90 days before a purchase, a
	// year for a client and a partner.
	Days int `json:"days,omitempty" jsonschema:"how long the access lasts; the usual term when left out"`
	// Responsible, Title and Language set up the space with its first
	// member and change it later; empty keeps what it has.
	Responsible string `json:"responsible,omitempty" jsonschema:"login of the employee guests see as their contact"`
	Title       string `json:"title,omitempty" jsonschema:"that employee's position as guests see it"`
	Language    string `json:"language,omitempty" jsonschema:"language of the letters: en or ru"`
	// Confirmed are the warnings about the address the employee accepted.
	Confirmed []string `json:"confirmed_warnings,omitempty" jsonschema:"warnings about the address that a person accepted"`
	// Replace closes the person's access under an earlier address.
	Replace bool `json:"replace,omitempty" jsonschema:"close the person's access under their earlier address"`
}

// The warnings about an address.
const (
	WarnFreeMail    = "free_mail"    // anybody can open a mailbox there
	WarnOtherDomain = "other_domain" // not the company's domain, or none is on record
)

// Warnings are what to think about before inviting a person's address.
func Warnings(p crmapi.Person) []string {
	out := []string{}
	if p.FreeMail {
		out = append(out, WarnFreeMail)
	}
	if p.OtherDomain {
		out = append(out, WarnOtherDomain)
	}
	return out
}

// maxDays is the longest term.
const maxDays = int(portal.ClientTerm / (24 * time.Hour))

// term is how long an access of a company lasts.
func (m *Module) term(f portal.Face, companyID string, days int) (time.Duration, error) {
	if days < 0 || days > maxDays {
		return 0, refuse(http.StatusUnprocessableEntity, "badTerm", "An access lasts from 1 to %d days.", maxDays)
	}
	if days > 0 {
		return time.Duration(days) * 24 * time.Hour, nil
	}
	phase, err := phaseOf(m.crm, f, companyID)
	if err != nil {
		return 0, err
	}
	if phase == phaseSale {
		return portal.TrialTerm, nil
	}
	return portal.ClientTerm, nil
}

// checked is an invitation after everything that needs the CRM.
type checked struct {
	Invitation
	company crmapi.Company
	person  crmapi.Person
	email   string
	term    time.Duration
}

func (m *Module) check(in Invitation) (checked, error) {
	x := checked{Invitation: in}
	if m.links[in.Face] == nil {
		return x, notConnected(in.Face)
	}
	var err error
	if x.company, err = m.crm.Company(in.CompanyID); err != nil {
		return x, missing(err, "This company is not on record any more.")
	}
	if x.person, err = m.crm.Person(in.PersonID); err != nil {
		return x, missing(err, "This person is not on record any more.")
	}
	switch {
	case x.person.CompanyID != x.company.ID:
		return x, refuse(http.StatusConflict, "personElsewhere", "%s does not work at %s.", x.person.Name, x.company.Name)
	case x.person.Excluded:
		return x, refuse(http.StatusConflict, "personExcluded", "%s is excluded in the CRM. Restore the person before you invite them.", x.person.Name)
	}
	email, ok := mail.Normalize(x.person.Email)
	if !ok {
		return x, refuse(http.StatusConflict, "noAddress", "%s has no email address to sign in with. Add it to the person's record.", x.person.Name)
	}
	x.email = email
	if !sameAddress(in.Email, email) {
		return x, refuse(http.StatusConflict, "addressMoved", "The address of %s on the card is %s now. Look at it again before you invite.", x.person.Name, email)
	}
	if in.Language != "" && !slices.Contains(portal.Languages, in.Language) {
		return x, refuse(http.StatusUnprocessableEntity, "badLanguage", "The portal writes in English or Russian.")
	}
	if len(x.Title) > 100 || strings.ContainsAny(x.Title, "\r\n<>") {
		return x, refuse(http.StatusUnprocessableEntity, "badTitle", "A position is one line of at most 100 characters.")
	}
	for _, w := range Warnings(x.person) {
		if !slices.Contains(in.Confirmed, w) {
			return x, &Error{Status: http.StatusConflict, Code: "confirmAddress", Warnings: Warnings(x.person), Detail: addressWarning(x)}
		}
	}
	x.term, err = m.term(in.Face, x.company.ID, in.Days)
	return x, err
}

func addressWarning(x checked) string {
	switch {
	case x.person.FreeMail:
		return fmt.Sprintf("%s is at a public mail provider, so it does not prove that %s works at %s. Confirm that this is their address.", x.email, x.person.Name, x.company.Name)
	case x.company.Domain == "":
		return fmt.Sprintf("%s has no domain on record, so %s cannot be compared with it. Confirm that this is the right address.", x.company.Name, x.email)
	}
	return fmt.Sprintf("%s is not at %s, the domain of %s. Confirm that this is the right address.", x.email, x.company.Domain, x.company.Name)
}

func missing(err error, detail string) error {
	if errors.Is(err, crmapi.ErrNotFound) {
		return &Error{Status: http.StatusNotFound, Code: "notFound", Detail: detail, Cause: err}
	}
	return err
}

// responsible checks who will answer for a space: someone the access policy
// names and lets decide what guests see.
func (m *Module) responsible(login string) error {
	e, err := m.crm.Employee(login)
	if err != nil && !errors.Is(err, crmapi.ErrNotFound) {
		return fmt.Errorf("employee: %w", err)
	}
	if err != nil || !e.Portal {
		return refuse(http.StatusConflict, "noResponsible", "%s cannot answer for a portal: the access settings do not give this person the right to manage portals. Choose another employee.", login)
	}
	return nil
}

// Invite lets a person in and tells the portal. The delivery may come later
// when the portal does not answer; the space shows it.
func (m *Module) Invite(ctx context.Context, actor string, in Invitation) (portal.Membership, error) {
	x, err := m.check(in)
	if err != nil {
		return portal.Membership{}, err
	}
	d, err := m.repo.load()
	if err != nil {
		return portal.Membership{}, err
	}
	who := x.Responsible
	if who == "" {
		who = actor
		if s := m.spaceOf(d, in.Face, x.company.ID); s != nil {
			who = s.Responsible
		}
	}
	if err := m.responsible(who); err != nil {
		return portal.Membership{}, err
	}
	now := m.Now()
	made := portal.Membership{
		ID: newID(), PersonID: x.person.ID, Email: x.email, Role: portal.RoleMember, State: portal.MemberInvited, Version: 1,
		ExpiresAt: stamp(now.Add(x.term)), InvitedAt: stamp(now), InvitedBy: actor,
	}
	err = m.repo.update(actor, "invite a guest to the "+string(in.Face)+" portal", now, func(d *portal.Data) error {
		s := m.spaceOf(*d, in.Face, x.company.ID)
		if s == nil {
			d.Spaces = append(d.Spaces, portal.Space{ID: newID(), Face: in.Face, CompanyID: x.company.ID, State: portal.SpaceOpen,
				Language: portal.Languages[0], CreatedAt: stamp(now), CreatedBy: actor})
			s = &d.Spaces[len(d.Spaces)-1]
		}
		if s.State == portal.SpaceClosing {
			return refuse(http.StatusConflict, "spaceClosing", "The portal of this company is being closed. Invite again once it is closed.")
		}
		if s.Responsible != who {
			s.Responsible, s.OrphanedAt = who, ""
		}
		if x.Title != "" {
			s.Title = x.Title
		}
		if x.Language != "" {
			s.Language = x.Language
		}
		made.SpaceID = s.ID
		return m.admit(d, made, x, actor, now)
	})
	if err != nil {
		return portal.Membership{}, err
	}
	m.deliverNow(ctx, in.Face)
	return made, nil
}

// samePerson compares two people as the CRM knows them now: an access
// keeps the id of the card it was made for, also after that card was merged
// into another one.
func (m *Module) samePerson(a, b string) (bool, error) {
	if a == b {
		return true, nil
	}
	x, err := m.crm.Person(a)
	if errors.Is(err, crmapi.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("person: %w", err)
	}
	return x.ID == b, nil
}

// admit adds a membership beside those of its space. made has the id of a
// person as the CRM knows them now.
func (m *Module) admit(d *portal.Data, made portal.Membership, x checked, actor string, now time.Time) error {
	for i := range d.Members {
		o := &d.Members[i]
		if o.SpaceID != made.SpaceID || o.State == portal.MemberRevoked {
			continue
		}
		same, err := m.samePerson(o.PersonID, made.PersonID)
		if err != nil {
			return err
		}
		switch {
		case same && o.Email == made.Email:
			return refuse(http.StatusConflict, "alreadyMember", "%s already has access under this address. Extend it instead.", x.person.Name)
		case same && !x.Replace:
			return refuse(http.StatusConflict, "addressChanged", "%s was invited as %s. A new address needs a new invitation, which closes the access under the old one.", x.person.Name, o.Email)
		case same:
			o.Revoke(actor, portal.ReasonReplaced, now)
		case o.Email == made.Email && o.Live(now):
			return refuse(http.StatusConflict, "addressTaken", "Another person of this company already signs in as %s.", made.Email)
		}
	}
	d.Members = append(d.Members, made)
	return nil
}

// spaceOf is the space of a company that is not closed; a merged company
// is found under any of its ids.
func (m *Module) spaceOf(d portal.Data, f portal.Face, companyID string) *portal.Space {
	for i := range d.Spaces {
		s := &d.Spaces[i]
		if s.Face != f || s.State == portal.SpaceClosed {
			continue
		}
		if s.CompanyID == companyID {
			return s
		}
		if c, err := m.crm.Company(s.CompanyID); err == nil && c.ID == companyID {
			return s
		}
	}
	return nil
}

// Extend gives a membership a new term from today.
func (m *Module) Extend(ctx context.Context, actor, id string, days int) (portal.Membership, error) {
	d, err := m.repo.load()
	if err != nil {
		return portal.Membership{}, err
	}
	x := d.Member(id)
	if x == nil {
		return portal.Membership{}, refuse(http.StatusNotFound, "notFound", "There is no such access.")
	}
	s := d.Space(x.SpaceID)
	term, err := m.term(s.Face, s.CompanyID, days)
	if err != nil {
		return portal.Membership{}, missing(err, "This company is not on record any more.")
	}
	now := m.Now()
	var out portal.Membership
	err = m.repo.update(actor, "extend a guest's access", now, func(d *portal.Data) error {
		x := d.Member(id)
		if x.State == portal.MemberRevoked {
			return refuse(http.StatusConflict, "accessClosed", "This access is closed. Send a new invitation instead.")
		}
		until := now.Add(term)
		if !until.After(x.Expires()) {
			return refuse(http.StatusConflict, "notLonger", "This access already lasts longer, until %s.", x.Expires().Format("2 January 2006"))
		}
		x.ExpiresAt = stamp(until)
		x.Bump()
		out = *x
		return nil
	})
	if err != nil {
		return portal.Membership{}, err
	}
	m.deliverNow(ctx, s.Face)
	return out, nil
}

// Close closes an access. The answer has ConfirmedAt only when the portal
// said that the guest is out; until then the module keeps telling it.
func (m *Module) Close(ctx context.Context, actor, id string) (portal.Membership, error) {
	now := m.Now()
	var f portal.Face
	err := m.repo.update(actor, "close a guest's access", now, func(d *portal.Data) error {
		x := d.Member(id)
		if x == nil {
			return refuse(http.StatusNotFound, "notFound", "There is no such access.")
		}
		f = d.Space(x.SpaceID).Face
		x.Revoke(actor, portal.ReasonEmployee, now)
		return nil
	})
	if err != nil {
		return portal.Membership{}, err
	}
	m.deliverNow(ctx, f)
	d, err := m.repo.load()
	if err != nil {
		return portal.Membership{}, err
	}
	return *d.Member(id), nil
}

// CloseSpace closes the accesses of everybody in a space.
func (m *Module) CloseSpace(ctx context.Context, actor, id string) (portal.Space, error) {
	now := m.Now()
	var f portal.Face
	err := m.repo.update(actor, "close a space", now, func(d *portal.Data) error {
		s := d.Space(id)
		if s == nil {
			return refuse(http.StatusNotFound, "notFound", "There is no such space.")
		}
		f = s.Face
		closeSpace(d, s, actor, portal.ReasonSpaceClosed, now)
		return nil
	})
	if err != nil {
		return portal.Space{}, err
	}
	m.deliverNow(ctx, f)
	d, err := m.repo.load()
	if err != nil {
		return portal.Space{}, err
	}
	return *d.Space(id), nil
}

func closeSpace(d *portal.Data, s *portal.Space, actor string, why portal.Reason, now time.Time) {
	if s.Closed() {
		return
	}
	s.State, s.ClosedAt, s.ClosedBy = portal.SpaceClosing, stamp(now), actor
	for i := range d.Members {
		if d.Members[i].SpaceID == s.ID {
			d.Members[i].Revoke(actor, why, now)
		}
	}
}

// SpaceChange changes how a space presents itself; a nil field stays.
type SpaceChange struct {
	Responsible *string `json:"responsible,omitempty"`
	Title       *string `json:"title,omitempty"`
	Language    *string `json:"language,omitempty"`
}

// SetSpace changes a space's responsible employee, their position and the
// language of the letters.
func (m *Module) SetSpace(ctx context.Context, actor, id string, in SpaceChange) (portal.Space, error) {
	if in.Responsible != nil {
		if err := m.responsible(*in.Responsible); err != nil {
			return portal.Space{}, err
		}
	}
	if in.Language != nil && !slices.Contains(portal.Languages, *in.Language) {
		return portal.Space{}, refuse(http.StatusUnprocessableEntity, "badLanguage", "The portal writes in English or Russian.")
	}
	if in.Title != nil && (len(*in.Title) > 100 || strings.ContainsAny(*in.Title, "\r\n<>")) {
		return portal.Space{}, refuse(http.StatusUnprocessableEntity, "badTitle", "A position is one line of at most 100 characters.")
	}
	var out portal.Space
	err := m.repo.update(actor, "change a space", m.Now(), func(d *portal.Data) error {
		s := d.Space(id)
		if s == nil {
			return refuse(http.StatusNotFound, "notFound", "There is no such space.")
		}
		if s.Closed() {
			return refuse(http.StatusConflict, "spaceClosed", "This portal is closed.")
		}
		if in.Responsible != nil && *in.Responsible != s.Responsible {
			s.Responsible, s.OrphanedAt = *in.Responsible, ""
		}
		if in.Title != nil {
			s.Title = strings.TrimSpace(*in.Title)
		}
		if in.Language != nil {
			s.Language = *in.Language
		}
		out = *s
		return nil
	})
	if err != nil {
		return portal.Space{}, err
	}
	m.deliverNow(ctx, out.Face)
	return out, nil
}

// GuardMerge refuses to merge two companies that both have an open space on
// one face: nobody but an employee can say which of them stays.
func (m *Module) GuardMerge(kind, keepID, otherID string) error {
	if kind != "company" {
		return nil
	}
	d, err := m.repo.load()
	if err != nil {
		return err
	}
	for _, f := range portal.Faces {
		if m.spaceOf(d, f, keepID) != nil && m.spaceOf(d, f, otherID) != nil {
			return refuse(http.StatusConflict, "bothHaveSpaces", "Both companies have an open %s portal. Close one of them on its Portal tab, then merge.", f)
		}
	}
	return nil
}

// deliverWait is how long an employee's click waits for the portal.
const deliverWait = 8 * time.Second

// deliverNow tells the portal at once. A failure is not the employee's: the
// loop tries again, and the link's state shows it.
func (m *Module) deliverNow(ctx context.Context, f portal.Face) {
	l := m.links[f]
	if l == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, deliverWait)
	defer cancel()
	if err := m.reconcile(ctx, l); err != nil {
		m.log.Warn("portal: the delivery is tried again", "face", f, "err", err)
		l.ask()
	}
}
