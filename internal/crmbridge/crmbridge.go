// Package crmbridge implements pkg/crmapi over the CRM's service: reads
// come from the store's current data, changes go through the service, so
// they pass the same checks as an employee's.
package crmbridge

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"golang.org/x/net/publicsuffix"

	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/crmapi"
	"github.com/aenix-io/aemarket/pkg/sales"
)

// sourcePartner is the source of a deal a partner brought, one of the
// default list of sources.
const sourcePartner = "partner"

// registrationPrefix starts the source detail of a deal made from a
// registration; the registration's id follows.
const registrationPrefix = "registration "

// Bridge is the CRM as a module sees it.
type Bridge struct {
	svc *service.Service
	st  *store.Store
	// mu makes the search for a registration's deal and its creation one
	// step: this process is the only one that writes the store.
	mu sync.Mutex
}

var _ crmapi.CRM = (*Bridge)(nil)

// New is a bridge over the service and the store it writes to.
func New(svc *service.Service, st *store.Store) *Bridge { return &Bridge{svc: svc, st: st} }

// Company implements crmapi.CRM.
func (b *Bridge) Company(id string) (crmapi.Company, error) {
	c, err := findCompany(b.st.Data(), id)
	return company(c), err
}

// CreateCompany implements crmapi.CRM. The company joins no outreach
// segment: a partner's customer is not a target of ours.
func (b *Bridge) CreateCompany(actor string, in crmapi.NewCompany) (crmapi.Company, error) {
	segment := string(sales.SegmentOther)
	c, err := b.svc.CreateCompany(actor, service.CompanyInput{Name: &in.Name, Domain: &in.Domain, Segment: &segment})
	if err != nil {
		return crmapi.Company{}, refusal(err)
	}
	return company(c), nil
}

// Person implements crmapi.CRM.
func (b *Bridge) Person(id string) (crmapi.Person, error) {
	ps := b.st.Data().People
	i := slices.IndexFunc(ps, func(p sales.Person) bool { return p.ID == id })
	if i < 0 && id != "" {
		i = slices.IndexFunc(ps, func(p sales.Person) bool { return slices.Contains(p.MergedIDs, id) })
	}
	if i < 0 {
		return crmapi.Person{}, fmt.Errorf("person %q: %w", id, crmapi.ErrNotFound)
	}
	return person(b.st.Data(), ps[i]), nil
}

// People implements crmapi.CRM.
func (b *Bridge) People(companyID string) ([]crmapi.Person, error) {
	d := b.st.Data()
	c, err := findCompany(d, companyID)
	if err != nil {
		return nil, err
	}
	var out []crmapi.Person
	for _, p := range d.People {
		if p.CompanyID == c.ID {
			out = append(out, person(d, p))
		}
	}
	slices.SortFunc(out, func(a, b crmapi.Person) int {
		return strings.Compare(a.Name+"\x00"+a.ID, b.Name+"\x00"+b.ID)
	})
	return out, nil
}

// Deals implements crmapi.CRM.
func (b *Bridge) Deals(companyID string) ([]crmapi.Deal, error) {
	d := b.st.Data()
	c, err := findCompany(d, companyID)
	if err != nil {
		return nil, err
	}
	var out []crmapi.Deal
	for _, x := range sales.DealsWithoutProposals(d) {
		if x.CompanyID == c.ID {
			out = append(out, deal(x))
		}
	}
	return out, nil
}

// Employee implements crmapi.CRM.
func (b *Bridge) Employee(login string) (crmapi.Employee, error) {
	x, ok := b.svc.StaffMember(login)
	if !ok {
		return crmapi.Employee{}, fmt.Errorf("employee %q: %w", login, crmapi.ErrNotFound)
	}
	return crmapi.Employee(x), nil
}

// Employees implements crmapi.CRM.
func (b *Bridge) Employees() ([]crmapi.Employee, error) {
	xs, err := b.svc.StaffMembers()
	if err != nil {
		return nil, fmt.Errorf("employees: %w", err)
	}
	out := make([]crmapi.Employee, len(xs))
	for i, x := range xs {
		out[i] = crmapi.Employee(x)
	}
	return out, nil
}

// Notify implements crmapi.CRM.
func (b *Bridge) Notify(n crmapi.Notice) error {
	return b.svc.NotifyPortal(n.Login, n.Subject, n.Body, n.CompanyID)
}

// PlanTask implements crmapi.CRM.
func (b *Bridge) PlanTask(t crmapi.Task) error {
	in := service.ActivityInput{Subject: &t.Subject, Note: &t.Note, Due: &t.Due, Owner: &t.Owner, CompanyID: &t.CompanyID, PersonIDs: &t.PersonIDs}
	if _, err := b.svc.CreateActivity(t.Actor, in); err != nil {
		return refusal(err)
	}
	return nil
}

// Version implements crmapi.CRM.
func (b *Bridge) Version() uint64 { return b.st.Version() }

// Deal implements crmapi.CRM.
func (b *Bridge) Deal(id string) (crmapi.Deal, error) {
	x, err := findDeal(b.st.Data(), id)
	return deal(x), err
}

// Overlaps implements crmapi.CRM.
func (b *Bridge) Overlaps(q crmapi.Customer) ([]crmapi.Overlap, error) {
	name, domain, contact := sales.NameKey(q.Name), registrable(q.Domain), ""
	if d := sales.EmailDomain(q.ContactEmail); d != "" && !sales.IsFreeMailDomain(d) {
		contact = registrable(d)
	}
	if name == "" && domain == "" && contact == "" {
		return nil, fmt.Errorf("%w: a customer needs a name or a domain", crmapi.ErrInvalid)
	}
	d := b.st.Data()
	deals := sales.DealsWithoutProposals(d)
	var out []crmapi.Overlap
	for _, c := range d.Companies {
		var why []crmapi.OverlapReason
		own := registrable(c.Domain)
		if own != "" && own == domain {
			why = append(why, crmapi.OverlapDomain)
		}
		if own != "" && own == contact {
			why = append(why, crmapi.OverlapContact)
		}
		if name != "" && sales.NameKey(c.Name) == name {
			why = append(why, crmapi.OverlapName)
		}
		if len(why) == 0 {
			continue
		}
		o := crmapi.Overlap{Company: company(c), Reasons: why}
		for _, x := range deals {
			if x.CompanyID == c.ID && x.Status != sales.DealLost {
				o.Deals = append(o.Deals, deal(x))
			}
		}
		out = append(out, o)
	}
	return out, nil
}

// CreatePartnerDeal implements crmapi.CRM.
func (b *Bridge) CreatePartnerDeal(actor string, in crmapi.PartnerDeal) (crmapi.Deal, error) {
	if in.Registration == "" || in.CompanyID == "" || in.PartnerCompanyID == "" {
		return crmapi.Deal{}, fmt.Errorf("%w: a partner's deal needs a registration, a customer and a partner", crmapi.ErrInvalid)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.st.Data()
	customer, err := findCompany(d, in.CompanyID)
	if err != nil {
		return crmapi.Deal{}, err
	}
	partner, err := findCompany(d, in.PartnerCompanyID)
	if err != nil {
		return crmapi.Deal{}, err
	}
	source, detail := sourcePartner, registrationPrefix+in.Registration
	for _, x := range d.CRM.Deals {
		if x.Source != source || x.SourceDetail != detail {
			continue
		}
		if x.PartnerCompanyID != partner.ID {
			return crmapi.Deal{}, fmt.Errorf("%w: the deal of registration %s has another partner", crmapi.ErrConflict, in.Registration)
		}
		return deal(x), nil
	}
	pipeline, err := salesPipeline(d)
	if err != nil {
		return crmapi.Deal{}, err
	}
	input := service.DealInput{
		Title: &in.Title, CompanyID: &customer.ID, PartnerCompany: &partner.ID, PipelineID: pipeline,
		Source: &source, SourceDetail: &detail, ExpectedClose: &in.ExpectedClose,
	}
	if in.Amount != 0 || in.Currency != "" {
		input.Amount, input.Currency = &in.Amount, &in.Currency
	}
	v, err := b.svc.CreateDeal(actor, input)
	if err != nil {
		return crmapi.Deal{}, refusal(err)
	}
	return deal(v.Deal), nil
}

// LinkPartner implements crmapi.CRM.
func (b *Bridge) LinkPartner(actor, dealID, partnerCompanyID string) (crmapi.Deal, error) {
	d := b.st.Data()
	x, err := findDeal(d, dealID)
	if err != nil {
		return crmapi.Deal{}, err
	}
	partner, err := findCompany(d, partnerCompanyID)
	if err != nil {
		return crmapi.Deal{}, err
	}
	switch {
	case x.Status != sales.DealOpen && x.Status != sales.DealLead:
		return crmapi.Deal{}, fmt.Errorf("%w: the deal %q is closed", crmapi.ErrConflict, x.Title)
	case x.PartnerCompanyID == partner.ID:
		return deal(x), nil
	case x.PartnerCompanyID != "":
		return crmapi.Deal{}, fmt.Errorf("%w: the deal %q already has another partner", crmapi.ErrConflict, x.Title)
	}
	// The version makes the service refuse the edit if someone names
	// another partner after the check above.
	v, err := b.svc.UpdateDeal(actor, x.ID, service.DealInput{PartnerCompany: &partner.ID, BaseVersion: store.Version(x)})
	if err != nil {
		return crmapi.Deal{}, refusal(err)
	}
	return deal(v.Deal), nil
}

func findCompany(d sales.Dataset, id string) (sales.Company, error) {
	i := slices.IndexFunc(d.Companies, func(c sales.Company) bool { return c.ID == id })
	if i < 0 && id != "" {
		i = slices.IndexFunc(d.Companies, func(c sales.Company) bool { return slices.Contains(c.MergedIDs, id) })
	}
	if i < 0 {
		return sales.Company{}, fmt.Errorf("company %q: %w", id, crmapi.ErrNotFound)
	}
	return d.Companies[i], nil
}

func findDeal(d sales.Dataset, id string) (sales.Deal, error) {
	i := slices.IndexFunc(d.CRM.Deals, func(x sales.Deal) bool { return x.ID == id })
	if i < 0 {
		return sales.Deal{}, fmt.Errorf("deal %q: %w", id, crmapi.ErrNotFound)
	}
	return d.CRM.Deals[i], nil
}

// salesPipeline is the first live pipeline of sales; talk proposals live on
// pipelines of their own.
func salesPipeline(d sales.Dataset) (string, error) {
	first := sales.Pipeline{}
	for _, p := range d.CRM.Config.Pipelines {
		if !p.Archived && p.Kind != sales.PipelineCFP && (first.ID == "" || p.Order < first.Order) {
			first = p
		}
	}
	if first.ID == "" {
		return "", fmt.Errorf("%w: there is no sales pipeline yet; an administrator can add one in Settings", crmapi.ErrInvalid)
	}
	return first.ID, nil
}

func company(c sales.Company) crmapi.Company {
	return crmapi.Company{ID: c.ID, Name: c.Name, Domain: c.Domain}
}

func person(d sales.Dataset, p sales.Person) crmapi.Person {
	at := sales.EmailDomain(p.Email)
	free := sales.IsFreeMailDomain(at)
	own := ""
	if c, err := findCompany(d, p.CompanyID); err == nil {
		own = registrable(c.Domain)
	}
	return crmapi.Person{
		ID: p.ID, Name: p.Name, Title: p.Title, Email: p.Email, FreeMail: free,
		OtherDomain: at != "" && !free && (own == "" || registrable(at) != own),
		CompanyID:   p.CompanyID, Excluded: p.Excluded != nil,
	}
}

func deal(x sales.Deal) crmapi.Deal {
	at := x.WonAt
	if x.Status == sales.DealLost {
		at = x.LostAt
	}
	return crmapi.Deal{ID: x.ID, Title: x.Title, CompanyID: x.CompanyID, PartnerCompanyID: x.PartnerCompanyID,
		Status: crmapi.DealStatus(x.Status), ClosedAt: at}
}

// registrable is the domain someone registered: "app.acme.co.uk" is
// "acme.co.uk". A host without a public suffix stays as it is.
func registrable(s string) string {
	h := sales.NormalizeDomain(s)
	if o, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
		return o
	}
	return h
}

// refusal gives a refusal of the service its kind and keeps its words;
// anything else is a failure and passes as it is.
func refusal(err error) error {
	if _, ok := service.AsConflict(err); ok {
		return fmt.Errorf("%w: %w", crmapi.ErrConflict, err)
	}
	e, ok := service.AsError(err)
	if !ok {
		return err
	}
	kind := crmapi.ErrInvalid
	switch e.Status {
	case http.StatusNotFound:
		kind = crmapi.ErrNotFound
	case http.StatusConflict:
		kind = crmapi.ErrConflict
	}
	return fmt.Errorf("%w: %w", kind, err)
}
