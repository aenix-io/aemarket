// Package crmapi is the narrow door through which a module reaches the
// CRM's companies, people and deals. A module (the portals first) imports
// this package and neither pkg/sales nor internal/service, so the CRM can
// change inside without the module knowing; the linter refuses the other
// two imports (.golangci.yaml, depguard).
//
// The types carry only what a module needs. What must not leave the CRM
// (the owner, the probability, stages, notes, custom fields) is not here,
// so a module cannot pass it on by mistake.
//
// internal/crmbridge implements CRM over the existing service.
package crmapi

import "errors"

// The refusals of a CRM; errors.Is tells them apart, and the error's text
// says what to do in words for the employee.
var (
	// ErrNotFound is an id that names no record.
	ErrNotFound = errors.New("not found")
	// ErrInvalid is an input the CRM's rules refuse.
	ErrInvalid = errors.New("invalid")
	// ErrConflict is a change that contradicts the record as it is now.
	ErrConflict = errors.New("conflict")
)

// CRM is what a module may ask of the CRM. The actor of a change is the
// login of the employee who decided it. An id of a record merged into
// another one finds the surviving record, whose ID then differs from the
// one asked for.
type CRM interface {
	// Company finds a company.
	Company(id string) (Company, error)
	// CreateCompany adds a company a partner brought; ErrConflict when one
	// with the domain or the name is on record.
	CreateCompany(actor string, in NewCompany) (Company, error)

	// Person finds a person.
	Person(id string) (Person, error)
	// People are the people who work at a company now, by name.
	People(companyID string) ([]Person, error)

	// Deals are the deals and leads of a company as the customer, without
	// the talk proposals.
	Deals(companyID string) ([]Deal, error)
	// Deal finds a deal.
	Deal(id string) (Deal, error)
	// Overlaps are the companies on record that may be the customer a
	// partner names, with their deals that are not lost.
	Overlaps(q Customer) ([]Overlap, error)
	// CreatePartnerDeal opens a deal brought by a partner. Repeating it
	// with the same Registration returns the deal made the first time.
	CreatePartnerDeal(actor string, in PartnerDeal) (Deal, error)
	// LinkPartner names the partner of a deal in progress; ErrConflict when
	// the deal is closed or has another partner.
	LinkPartner(actor, dealID, partnerCompanyID string) (Deal, error)

	// Employee finds who works in the CRM by login.
	Employee(login string) (Employee, error)
	// Employees are the employees the access policy names, by login.
	Employees() ([]Employee, error)
	// Notify tells an employee something in their bell.
	Notify(n Notice) error
	// PlanTask gives an employee a task.
	PlanTask(t Task) error

	// Version is a number that moves whenever the records do, so a module
	// can wait for a change without comparing them.
	Version() uint64
}

// Company is a company on record.
type Company struct {
	ID     string
	Name   string
	Domain string
}

// NewCompany is a company to add.
type NewCompany struct {
	Name   string
	Domain string
}

// Person is a contact.
type Person struct {
	ID    string
	Name  string
	Title string
	// Email is the main address; FreeMail is set when it is at a public
	// mail provider, so it does not prove where the person works.
	Email    string
	FreeMail bool
	// OtherDomain is set when the address is at neither a public provider
	// nor the registrable domain of their company, or when the company has
	// no domain on record to compare with.
	OtherDomain bool
	// CompanyID is where they work now; empty after they left for a
	// company that is not on record.
	CompanyID string
	// Excluded is set when the person was taken out of every list.
	Excluded bool
}

// Employee is someone who works in the CRM.
type Employee struct {
	Login string
	// Name is how the interface shows them, Email where mail reaches them;
	// empty when nobody gave one.
	Name  string
	Email string
	// Portal is the right to decide what guests of the portals see, Admin
	// the administrator's; both are as the access policy stands now.
	Portal, Admin bool
}

// Notice is an entry of an employee's bell.
type Notice struct {
	Login     string
	Subject   string
	Body      string
	CompanyID string
}

// Task is a task for an employee.
type Task struct {
	// Owner is the login of the employee, Actor who or what plans it.
	Owner, Actor string
	Subject      string
	Note         string
	// Due is a day, YYYY-MM-DD.
	Due       string
	CompanyID string
	PersonIDs []string
}

// DealStatus is how far a deal is.
type DealStatus string

// The deal statuses.
const (
	// DealLead is an opportunity not qualified yet.
	DealLead DealStatus = "lead"
	// DealOpen is a deal in progress.
	DealOpen DealStatus = "open"
	// DealWon is a deal closed as won.
	DealWon DealStatus = "won"
	// DealLost is a deal closed as lost.
	DealLost DealStatus = "lost"
)

// Deal is a deal or a lead.
type Deal struct {
	ID               string
	Title            string
	CompanyID        string
	PartnerCompanyID string
	Status           DealStatus
	// ClosedAt is when it was won or lost (RFC 3339); empty before.
	ClosedAt string
}

// Customer is the customer a partner names.
type Customer struct {
	Name   string
	Domain string
	// ContactEmail is the address of the partner's contact there; its
	// domain counts unless it is a public mail provider's.
	ContactEmail string
}

// OverlapReason is what a company on record shares with a customer.
type OverlapReason string

// The overlap reasons, the strongest first.
const (
	// OverlapDomain is the same registrable domain.
	OverlapDomain OverlapReason = "domain"
	// OverlapContact is the domain of the contact's address.
	OverlapContact OverlapReason = "contact"
	// OverlapName is the same name without the legal form.
	OverlapName OverlapReason = "name"
)

// Overlap is a company on record that may be the named customer.
type Overlap struct {
	Company Company
	Reasons []OverlapReason
	// Deals are its deals that are not lost.
	Deals []Deal
}

// PartnerDeal is a deal a partner registered and an employee approved.
type PartnerDeal struct {
	// Registration is the id of the registration, the key against a second
	// deal for it.
	Registration     string
	Title            string
	CompanyID        string
	PartnerCompanyID string
	// Amount is the expected value and Currency its code; zero and empty
	// when the partner named none.
	Amount   float64
	Currency string
	// ExpectedClose is a day, YYYY-MM-DD, or empty.
	ExpectedClose string
}
