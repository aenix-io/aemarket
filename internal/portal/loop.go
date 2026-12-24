package portal

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/pkg/crmapi"
	"github.com/aenix-io/aemarket/pkg/portal"
)

// The rhythm of the loop.
const (
	lookEvery    = time.Second // for changes of the records
	compareEvery = time.Minute // with each portal, whatever happened
	firstRetry   = 2 * time.Second
)

// Run keeps the records and the portals in step until ctx ends: a change of
// the CRM is looked at within a second, and every portal is compared once a
// minute.
func (m *Module) Run(ctx context.Context) {
	if len(m.links) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, l := range m.links {
		wg.Go(func() { m.keep(ctx, l) })
	}
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	var version uint64
	var swept time.Time
	for {
		if v := m.crm.Version(); v != version || time.Since(swept) >= compareEvery {
			version, swept = v, time.Now()
			if err := m.sweep(); err != nil {
				m.log.Error("portal: the records were not checked; tried again in a minute", "err", err)
			}
			m.askChanged()
		}
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-tick.C:
		}
	}
}

// keep compares one portal once a minute, when asked, and soon again after
// a failure.
func (m *Module) keep(ctx context.Context, l *link) {
	wait := firstRetry
	for {
		err := m.reconcile(ctx, l)
		next := compareEvery
		if err != nil && !errors.Is(err, errStopped) {
			m.log.Warn("portal: the reconciliation failed", "face", l.face, "err", err, "again_in", wait)
			next = wait
			wait = min(2*wait, compareEvery)
		} else {
			wait = firstRetry
		}
		t := time.NewTimer(next)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-l.kick:
			t.Stop()
		case <-t.C:
		}
	}
}

// askChanged asks for a delivery to the portals that hold something else
// than they should now.
func (m *Module) askChanged() {
	d, err := m.repo.load()
	if err != nil {
		return // the sweep has reported it
	}
	for f, l := range m.links {
		want, err := desired(m.crm, d, f, m.Now())
		if err != nil || digest(want, kindOrganization)+digest(want, kindMember) != l.deliveredDigest() {
			l.ask()
		}
	}
}

// closing is an access the sweep closes, with who to tell.
type closing struct {
	member string
	why    portal.Reason
	erase  bool // the person's address goes too
}

// finding is what the sweep saw in one space.
type finding struct {
	space    portal.Space
	company  crmapi.Company
	gone     bool // the company is deleted
	moved    string
	orphaned bool
	closings []closing
	expiring []portal.Membership
}

// sweep follows the CRM: it closes the accesses of people who left, were
// excluded or deleted, moves a space with its merged company, and tells the
// employees what needs them.
func (m *Module) sweep() error {
	d, err := m.repo.load()
	if err != nil {
		return err
	}
	now := m.Now()
	var errs []error
	for _, s := range d.Spaces {
		f, err := m.look(d, s, now)
		if err == nil {
			err = m.follow(d, f, now)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("space %s: %w", s.ID, err))
		}
	}
	return errors.Join(errs...)
}

// look compares one space with the CRM.
func (m *Module) look(d portal.Data, s portal.Space, now time.Time) (finding, error) {
	f := finding{space: s}
	c, err := m.crm.Company(s.CompanyID)
	switch {
	case errors.Is(err, crmapi.ErrNotFound):
		f.gone = true
	case err != nil:
		return f, fmt.Errorf("company: %w", err)
	}
	f.company = c
	if !f.gone && c.ID != s.CompanyID && !s.Closed() && !m.taken(d, s, c.ID) {
		f.moved = c.ID
	}
	for _, x := range d.Members {
		if x.SpaceID != s.ID {
			continue
		}
		why, err := m.reasonToClose(x, c)
		if err != nil {
			return f, err
		}
		erase := why == portal.ReasonDeleted && x.Email != ""
		if (why != "" && x.State != portal.MemberRevoked) || erase {
			f.closings = append(f.closings, closing{member: x.ID, why: why, erase: erase})
			continue
		}
		if why == "" && x.Live(now) && x.RemindedFor != x.ExpiresAt && now.Add(portal.RemindBefore).After(x.Expires()) {
			f.expiring = append(f.expiring, x)
		}
	}
	if s.State == portal.SpaceOpen && s.OrphanedAt == "" {
		e, err := m.crm.Employee(s.Responsible)
		if err != nil && !errors.Is(err, crmapi.ErrNotFound) {
			return f, fmt.Errorf("employee: %w", err)
		}
		f.orphaned = err != nil || !e.Portal
	}
	return f, nil
}

// taken reports another space of the company that is not closed, under any
// of its ids. The merge guard prevents it; records changed by hand may still
// have it.
func (m *Module) taken(d portal.Data, s portal.Space, companyID string) bool {
	for _, o := range d.Spaces {
		if o.ID == s.ID || o.Face != s.Face || o.State == portal.SpaceClosed {
			continue
		}
		if c, err := m.crm.Company(o.CompanyID); o.CompanyID == companyID || err == nil && c.ID == companyID {
			return true
		}
	}
	return false
}

// reasonToClose is why the CRM no longer lets a person in; "" for no reason.
func (m *Module) reasonToClose(x portal.Membership, c crmapi.Company) (portal.Reason, error) {
	p, err := m.crm.Person(x.PersonID)
	switch {
	case errors.Is(err, crmapi.ErrNotFound):
		return portal.ReasonDeleted, nil
	case err != nil:
		return "", fmt.Errorf("person: %w", err)
	case c.ID == "":
		return portal.ReasonCompanyDeleted, nil
	case p.Excluded:
		return portal.ReasonExcluded, nil
	case p.CompanyID != c.ID:
		return portal.ReasonLeft, nil
	}
	return "", nil
}

// follow writes what look found, then tells the employees.
func (m *Module) follow(d portal.Data, f finding, now time.Time) error {
	if f.gone && !f.space.Closed() || f.moved != "" || len(f.closings) > 0 {
		err := m.repo.update(actorModule, "follow the CRM's records", now, func(d *portal.Data) error {
			s := d.Space(f.space.ID)
			for _, c := range f.closings {
				x := d.Member(c.member)
				x.Revoke(actorModule, c.why, now)
				if c.erase {
					x.Email = ""
				}
			}
			switch {
			case f.gone:
				closeSpace(d, s, actorModule, portal.ReasonCompanyDeleted, now)
			case f.moved != "":
				s.CompanyID = f.moved
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return errors.Join(m.tellClosed(d, f), m.askToExtend(f, now), m.askForResponsible(f, now))
}

var reasonWords = map[portal.Reason]string{
	portal.ReasonLeft:           "no longer works there",
	portal.ReasonExcluded:       "was excluded in the CRM",
	portal.ReasonDeleted:        "was deleted from the CRM",
	portal.ReasonCompanyDeleted: "belonged to a company that was deleted",
}

// tellClosed notifies the responsible employee of the accesses that closed
// by themselves.
func (m *Module) tellClosed(d portal.Data, f finding) error {
	var errs []error
	for _, c := range f.closings {
		x := d.Member(c.member)
		if x.State == portal.MemberRevoked {
			continue // only the address was erased
		}
		who := "A guest"
		if p, err := m.crm.Person(x.PersonID); err == nil {
			who = p.Name
		}
		company := f.company.Name
		if company == "" {
			company = "a deleted company"
		}
		errs = append(errs, m.crm.Notify(crmapi.Notice{
			Login: f.space.Responsible, CompanyID: f.company.ID,
			Subject: fmt.Sprintf("Access to the %s portal is closed: %s, %s", f.space.Face, who, company),
			Body:    fmt.Sprintf("%s %s, so the access to the portal was closed.", who, reasonWords[c.why]),
		}))
	}
	return errors.Join(errs...)
}

// askToExtend plans a task for every access that ends soon, once a term.
func (m *Module) askToExtend(f finding, now time.Time) error {
	var errs []error
	for _, x := range f.expiring {
		p, err := m.crm.Person(x.PersonID)
		if err == nil {
			err = m.crm.PlanTask(crmapi.Task{
				Owner: f.space.Responsible, Actor: actorModule, CompanyID: f.company.ID, PersonIDs: []string{p.ID},
				Subject: fmt.Sprintf("Extend the access of %s to the %s portal", p.Name, f.space.Face),
				Note:    "The access ends on this day. Extend it on the company's Portal tab, or let it end.",
				Due:     x.Expires().UTC().Format(time.DateOnly),
			})
		}
		if err == nil {
			err = m.repo.update(actorModule, "a guest's access ends soon", now, func(d *portal.Data) error {
				d.Member(x.ID).RemindedFor = x.ExpiresAt
				return nil
			})
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// askForResponsible asks the administrators to name another employee for a
// space whose own may not manage portals any more. Its guests keep their
// access.
func (m *Module) askForResponsible(f finding, now time.Time) error {
	if !f.orphaned || f.gone {
		return nil
	}
	staff, err := m.crm.Employees()
	if err != nil {
		return fmt.Errorf("employees: %w", err)
	}
	asked := false
	for _, e := range staff {
		if !e.Admin {
			continue
		}
		err := m.crm.PlanTask(crmapi.Task{
			Owner: e.Login, Actor: actorModule, CompanyID: f.company.ID, Due: now.UTC().Format(time.DateOnly),
			Subject: fmt.Sprintf("Name who answers for the %s portal of %s", f.space.Face, f.company.Name),
			Note:    fmt.Sprintf("%s may not manage portals any more. Choose another employee on the company's Portal tab; until then nobody new can be invited.", f.space.Responsible),
		})
		if err != nil {
			return err
		}
		asked = true
	}
	if !asked {
		m.log.Warn("portal: a space has no responsible employee, and the access policy names no administrator to ask", "space", f.space.ID)
	}
	return m.repo.update(actorModule, "ask for another responsible employee", now, func(d *portal.Data) error {
		d.Space(f.space.ID).OrphanedAt = stamp(now)
		return nil
	})
}
