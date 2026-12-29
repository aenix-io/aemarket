// Package service is the sales module's one set of actions, shared by the
// REST API and the MCP tools: it admits a change, writes it through the
// store and derives the views from pkg/sales.
package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/pipedrive"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Error is a refusal the caller can act on: an HTTP status, a stable code,
// a sentence for people and, for administrators, the technical details
// (Go errors, settings and environment variable names) that the sentence
// leaves out.
type Error struct {
	Status int
	Code   string
	Detail string
	Debug  string
}

func (e *Error) Error() string { return e.Detail }

// errf builds a refusal whose detail is one sentence: a capital letter
// first and a full stop at the end, whatever the format leaves out.
func errf(status int, code, format string, a ...any) error {
	return &Error{Status: status, Code: code, Detail: Sentence(fmt.Sprintf(format, a...))}
}

// Sentence makes a message a sentence: it trims it, capitalises the first
// letter unless the first word is an address, an identifier or a number,
// and ends it with a full stop unless it already ends with one, a question
// mark or an ellipsis.
func Sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	first := s
	if i := strings.IndexAny(s, " \t\n"); i >= 0 {
		first = s[:i]
	}
	if !strings.ContainsAny(first, "@/_.:0123456789") {
		r, n := utf8.DecodeRuneInString(s)
		if unicode.IsLower(r) {
			s = string(unicode.ToUpper(r)) + s[n:]
		}
	}
	last, _ := utf8.DecodeLastRuneInString(s)
	switch last {
	case '.', '?', '…', '!':
	case ':', ';', ',':
		s = strings.TrimRight(s, ":;, ") + "."
	default:
		s += "."
	}
	return s
}

var (
	ErrNotConfigured = &Error{Status: http.StatusPreconditionFailed, Code: "pipedriveNotConfigured",
		Detail: "Pipedrive is not connected to this server. An administrator needs to connect it.",
		Debug:  "set AEMARKET_PIPEDRIVE_TOKEN and AEMARKET_PIPEDRIVE_DOMAIN on the server"}
)

// NotFound is the refusal for a record that is not on file.
func NotFound(kind, id string) error {
	return &Error{Status: http.StatusNotFound, Code: kind + "NotFound",
		Detail: "This " + kind + " is not on record; it may have been deleted. Reload the page and try again.",
		Debug:  fmt.Sprintf("no %s %q", kind, id)}
}

func invalid(format string, a ...any) error {
	return errf(http.StatusBadRequest, "invalid", format, a...)
}

// Pipedrive is what the service needs of the Pipedrive client: the CRM
// connector.
type Pipedrive = connectors.CRM

// Service is the sales module's one set of actions, shared by REST and MCP.
type Service struct {
	store *store.Store
	pd    Pipedrive
	// Now is the clock; tests pin it.
	Now func() time.Time
	// Event, when set, hears what happened to the CRM's records (a deal
	// created, moved or won), for the users' alert rules.
	Event func(e Event)
	// Location is the zone "today" is read in.
	Location *time.Location

	// MergeGuard, when set, may refuse to merge two companies or people that
	// a module still keeps apart; its error says what to do first. It runs
	// under the store's write lock, so it must not write or read the policy.
	MergeGuard func(kind, keepID, otherID string) error

	// PipedriveReadOnly keeps Pipedrive to reading: the dashboard works, a
	// hand-over is refused — for a demo or staging server pointed at the
	// real account.
	PipedriveReadOnly bool

	// V3 holds the connectors and the sequence executor.
	V3 V3

	// Files is the blob store of the CRM's file bytes; nil refuses an
	// upload.
	Files *blobstore.Store

	// PublicURL is the application's address, for the links in the mail
	// it sends (reminders, form notifications); empty leaves them out.
	PublicURL string
	// StateDir holds the server's own files on the data volume: the queue
	// of form submissions the store could not take (forms_queue.go) and
	// the latest backup report (status.go). Empty keeps neither.
	StateDir string
	// Ops are the operations settings (status.go).
	Ops OpsDeps
	ops opsState
	// warmSeeded is set once the start warming queue was seeded with the
	// day's list from before the queue (warming.go).
	warmSeeded atomic.Bool
	// crm holds the reminders loop's and the form engine's state.
	crm crmState
	// Campaigns is what the newsletter service sends with; CRMMail the
	// settings of the mail inside the CRM (campaign.go, mail.go).
	Campaigns  CampaignDeps
	CRMMail    MailDeps
	campaignSt campaignState
	mail       mailState

	oauthMu sync.Mutex
	oauth   map[string]oauthState

	// Publish is what the Content section publishes with
	// (content_publish.go).
	Publish   PublishDeps
	publishSt publishState

	// views keeps the derived view per data version (view_cache.go).
	views viewCache

	reportMu  sync.Mutex
	report    *model.Report
	reportTTL time.Duration
	pushMu    sync.Mutex
}

// NewService builds the service over a store and a Pipedrive client (nil:
// not connected).
func NewService(st *store.Store, pd Pipedrive) *Service {
	return &Service{store: st, pd: pd, Now: time.Now, Location: time.Local, reportTTL: 5 * time.Minute}
}

// Today is the day key the service is working on.
func (s *Service) Today() string { return s.Now().In(s.Location).Format("2006-01-02") }

// Locale is the workspace's formatting locale.
func (s *Service) Locale() string { return s.store.Data().Settings.Normalized().Locale }

// TimeZone is the IANA name of the zone "today" and every time is read
// in; empty when the server runs in its system zone, which has no name.
func (s *Service) TimeZone() string {
	if s.Location == nil || s.Location == time.Local || s.Location.String() == "Local" {
		return ""
	}
	return s.Location.String()
}

func (s *Service) stamp() string { return s.Now().UTC().Format(time.RFC3339) }

func newID(now time.Time) string { return gitstore.NewID(now) }

// PipedriveInfo says whether Pipedrive is connected and where it lives.
func (s *Service) PipedriveInfo() (bool, string) {
	if s.pd == nil || !s.pd.Configured() {
		return false, ""
	}
	return true, s.pd.AppURL()
}

// Progress rebuilds the last weeks of a segment ("" for all).
func (s *Service) Progress(segment string, weeks int) (model.Progress, error) {
	if segment != "" && !model.Segment(segment).Valid() {
		return model.Progress{}, invalid("unknown segment \"%s\"", segment)
	}
	if weeks < 1 || weeks > 52 {
		weeks = 12
	}
	return s.progress(segment, weeks), nil
}

// ---- companies ----

// CompanyInput is a company's editable fields; nil leaves a field as it is
// and "" clears it.
type CompanyInput struct {
	Name     *string   `json:"name,omitempty"`
	Domain   *string   `json:"domain,omitempty"`
	LinkedIn *string   `json:"linkedin,omitempty"`
	Segment  *string   `json:"segment,omitempty" jsonschema:"dream100, integrator, industry, science, foundation, community or other"`
	Tier     *int      `json:"tier,omitempty" jsonschema:"1 (top) to 3; 0 clears"`
	Owner    *string   `json:"owner,omitempty"`
	Tags     *[]string `json:"tags,omitempty"`
	Notes    *string   `json:"notes,omitempty"`
	Parked   *bool     `json:"parked,omitempty"`
	// The company's size and place, as Apollo has them.
	Employees  *int    `json:"employees,omitempty" jsonschema:"head count; 0 clears"`
	RevenueUSD *int64  `json:"revenue_usd,omitempty" jsonschema:"annual revenue in USD; 0 clears"`
	Industry   *string `json:"industry,omitempty"`
	Country    *string `json:"country,omitempty"`
	// Integrators replaces the integrators the company bought through.
	Integrators *[]model.IntegratorLink `json:"integrators,omitempty" jsonschema:"the integrators the company bought through; the list replaces the one on record"`
	// BaseVersion is the version of the record the edit was made on (the
	// If-Match header does the same); empty skips the check.
	BaseVersion string `json:"base_version,omitempty" jsonschema:"the record's version the edit was made on; a field someone else changed since is a conflict"`
}

func (in CompanyInput) apply(c *model.Company) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&c.Name, in.Name)
	if in.Domain != nil {
		c.Domain = model.NormalizeDomain(*in.Domain)
	}
	set(&c.LinkedIn, in.LinkedIn)
	if in.Segment != nil {
		c.Segment = model.Segment(*in.Segment)
	}
	if in.Tier != nil {
		c.Tier = *in.Tier
	}
	set(&c.Owner, in.Owner)
	if in.Tags != nil {
		c.Tags = *in.Tags
	}
	set(&c.Notes, in.Notes)
	if in.Parked != nil {
		c.Parked = *in.Parked
	}
	if in.Employees != nil {
		c.Employees = *in.Employees
	}
	if in.RevenueUSD != nil {
		c.RevenueUSD = *in.RevenueUSD
	}
	set(&c.Industry, in.Industry)
	set(&c.Country, in.Country)
	if in.Integrators != nil {
		c.Integrators = *in.Integrators
	}
	switch {
	case c.Name == "":
		return invalid("a company needs a name")
	case !c.Segment.Valid():
		return invalid("unknown segment \"%s\" (dream100, integrator, industry, science, foundation, community, other)", c.Segment)
	case c.Tier < 0 || c.Tier > 3:
		return invalid("The tier is 1, 2 or 3, or none.")
	case c.Employees < 0 || c.RevenueUSD < 0:
		return invalid("The head count and the revenue cannot be negative.")
	}
	return nil
}

func (s *Service) company(d model.Dataset, id string) (model.Company, error) {
	for _, c := range d.Companies {
		if c.ID == id {
			return c, nil
		}
	}
	return model.Company{}, NotFound("company", id)
}

// CreateCompany adds a company; a domain already on record is refused.
func (s *Service) CreateCompany(actor string, in CompanyInput) (model.Company, error) {
	d := s.store.Data()
	c := model.Company{ID: newID(s.Now()), Segment: model.SegmentDream100, CreatedAt: s.stamp(), CreatedBy: actor}
	if err := in.apply(&c); err != nil {
		return c, err
	}
	if err := checkIntegrators(d, &c); err != nil {
		return c, err
	}
	for _, x := range d.Companies {
		if (c.Domain != "" && x.Domain == c.Domain) || model.NameKey(x.Name) == model.NameKey(c.Name) {
			return c, errf(http.StatusConflict, "duplicate", "%s is already on record", x.Name)
		}
	}
	return c, s.store.Apply(actor, "add company "+c.Name, store.Change{Companies: []model.Company{c}})
}

// UpdateCompany edits a company. An edit made on an older version
// (in.BaseVersion) is merged field by field or refused with a conflict.
func (s *Service) UpdateCompany(actor, id string, in CompanyInput) (model.Company, error) {
	c, _, err := editRecord(s, actor, recordEdit[model.Company]{Kind: store.KindCompany, ID: id, Base: in.BaseVersion, Find: s.company,
		Apply: func(d model.Dataset, c *model.Company) (store.Change, string, error) {
			if err := in.apply(c); err != nil {
				return store.Change{}, "", err
			}
			if err := checkIntegrators(d, c); err != nil {
				return store.Change{}, "", err
			}
			return store.Change{Companies: []model.Company{*c}}, "edit company " + c.Name, nil
		}})
	c.Version = store.Version(c)
	return c, err
}

// DeleteCompany removes a company with its touches and signals; its people
// stay, with the company named as their employer.
func (s *Service) DeleteCompany(actor, id string) error {
	d := s.store.Data()
	c, err := s.company(d, id)
	if err != nil {
		return err
	}
	ch := store.Change{DeleteCompanies: []string{id}}
	for _, p := range d.People {
		if p.CompanyID == id {
			p.CompanyID, p.Employer = "", c.Name
			ch.People = append(ch.People, p)
		}
		for i := range p.History {
			if p.History[i].CompanyID == id {
				p.History[i].CompanyID = ""
				ch.People = append(ch.People, p)
			}
		}
	}
	for _, t := range d.Touches {
		if t.CompanyID == id {
			ch.DeleteTouches = append(ch.DeleteTouches, t.ID)
		}
	}
	for _, x := range d.Signals {
		if x.CompanyID == id {
			ch.DeleteSignals = append(ch.DeleteSignals, x.ID)
		}
	}
	return s.applyUndoable(actor, "delete company "+c.Name, undoMeta{model.UndoDelete, "company", id, c.Name}, d, ch)
}

// Pass records today's pass over a company: the research (an agent's) or
// the manual check of its people.
func (s *Service) Pass(actor, id string, research, people bool, note string) (model.Company, error) {
	c, err := s.company(s.store.Data(), id)
	if err != nil {
		return c, err
	}
	if !research && !people {
		return c, invalid("Choose which pass to close: research or people.")
	}
	today := s.Today()
	if research {
		c.ResearchedAt = today
		if note = strings.TrimSpace(note); note != "" {
			c.ResearchNote = note
		}
	}
	if people {
		c.PeopleCheckedAt = today
	}
	return c, s.store.Apply(actor, "pass over "+c.Name, store.Change{Companies: []model.Company{c}})
}

// ---- people ----

// PersonInput is a person's editable fields; nil leaves a field as it is.
type PersonInput struct {
	Name      *string   `json:"name,omitempty"`
	Title     *string   `json:"title,omitempty"`
	CompanyID *string   `json:"company_id,omitempty" jsonschema:"a tracked company's id"`
	Employer  *string   `json:"employer,omitempty" jsonschema:"an untracked current employer"`
	Role      *string   `json:"role,omitempty" jsonschema:"champion, decision_maker, technical, influencer, user, other"`
	LinkedIn  *string   `json:"linkedin,omitempty"`
	Email     *string   `json:"email,omitempty"`
	Location  *string   `json:"location,omitempty"`
	Owner     *string   `json:"owner,omitempty"`
	Notes     *string   `json:"notes,omitempty"`
	Seniority *string   `json:"seniority,omitempty" jsonschema:"c_suite, vp, head, director, manager, senior, entry; empty infers it from the title"`
	Segment   *string   `json:"segment,omitempty" jsonschema:"the person's own category (dream100, integrator, industry, science, foundation, community, other); empty is their company's"`
	Phone     *string   `json:"phone,omitempty"`
	Tier      *int      `json:"tier,omitempty" jsonschema:"how closely they are watched: 1 daily, 2 weekly, 3 background; 0 clears"`
	Tags      *[]string `json:"tags,omitempty"`
	// BaseVersion is the version of the record the edit was made on (the
	// If-Match header does the same); empty skips the check.
	BaseVersion string `json:"base_version,omitempty" jsonschema:"the record's version the edit was made on; a field someone else changed since is a conflict"`
	// LegalBasis records why the person may be mailed; the server stamps
	// the source (manual:<login>) and the time.
	LegalBasis *LegalBasisInput `json:"legal_basis,omitempty" jsonschema:"consent, legitimate_interest, contract or none, with a note"`
}

// setLegalBasis records a legal basis set by hand, stamped with who and
// when; nil changes nothing.
func (s *Service) setLegalBasis(p *model.Person, in *LegalBasisInput, actor string) error {
	if in == nil {
		return nil
	}
	b := model.Basis(strings.TrimSpace(in.Basis))
	if !b.Valid() {
		return invalid("Choose a legal basis: consent, legitimate interest, contract or none (\"%s\" is not one of them).", in.Basis)
	}
	p.LegalBasis = &model.LegalBasis{Basis: b, Source: "manual:" + actor, At: s.stamp(), Note: strings.TrimSpace(in.Note)}
	return nil
}

// LegalBasisInput is a legal basis set by hand.
type LegalBasisInput struct {
	Basis string `json:"basis"`
	Note  string `json:"note,omitempty"`
}

func (in PersonInput) apply(p *model.Person, d model.Dataset) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&p.Name, in.Name)
	set(&p.Title, in.Title)
	set(&p.CompanyID, in.CompanyID)
	set(&p.Employer, in.Employer)
	if in.Role != nil {
		p.Role = model.Role(*in.Role)
	}
	set(&p.LinkedIn, in.LinkedIn)
	set(&p.Email, in.Email)
	set(&p.Location, in.Location)
	set(&p.Owner, in.Owner)
	set(&p.Notes, in.Notes)
	if in.Seniority != nil {
		p.Seniority = model.Seniority(strings.TrimSpace(*in.Seniority))
		if n := model.NormalizeSeniority(string(p.Seniority)); n != "" {
			p.Seniority = n
		}
	}
	if in.Segment != nil {
		p.Segment = model.Segment(strings.TrimSpace(*in.Segment))
	}
	set(&p.Phone, in.Phone)
	if in.Tier != nil {
		p.Tier = *in.Tier
	}
	if in.Tags != nil {
		p.Tags = model.ApplyTags(*in.Tags, nil, nil)
		if len(p.Tags) == 0 {
			p.Tags = nil
		}
	}
	if p.Tier < 0 || p.Tier > 3 {
		return invalid("The tier is 1, 2 or 3, or none.")
	}
	if p.Name == "" {
		return invalid("a person needs a name")
	}
	if !p.Seniority.Valid() {
		return invalid("unknown seniority \"%s\" (c_suite, vp, head, director, manager, senior, entry)", p.Seniority)
	}
	if p.Segment != "" && !p.Segment.Valid() {
		return invalid("unknown segment \"%s\"", p.Segment)
	}
	if !p.Role.Valid() {
		return invalid("unknown role \"%s\"", p.Role)
	}
	if p.CompanyID != "" {
		found := false
		for _, c := range d.Companies {
			if c.ID == p.CompanyID {
				found = true
			}
		}
		if !found {
			return NotFound("company", p.CompanyID)
		}
		p.Employer = ""
	}
	return nil
}

func (s *Service) person(d model.Dataset, id string) (model.Person, error) {
	for _, p := range d.People {
		if p.ID == id {
			return p, nil
		}
	}
	return model.Person{}, NotFound("person", id)
}

// CreatePerson adds a person; one with a LinkedIn profile already on record
// is refused.
func (s *Service) CreatePerson(actor string, in PersonInput) (model.Person, error) {
	d := s.store.Data()
	p := model.Person{ID: newID(s.Now()), CreatedAt: s.stamp(), CreatedBy: actor}
	if err := in.apply(&p, d); err != nil {
		return p, err
	}
	if err := s.setLegalBasis(&p, in.LegalBasis, actor); err != nil {
		return p, err
	}
	if k := model.LinkedInKey(p.LinkedIn); k != "" {
		for _, x := range d.People {
			if model.LinkedInKey(x.LinkedIn) == k {
				return p, errf(http.StatusConflict, "duplicate", "%s is already on record", x.Name)
			}
		}
	}
	return p, s.store.Apply(actor, "add person "+p.Name, store.Change{People: []model.Person{p}})
}

// UpdatePerson edits a person. Changing the company here corrects a
// mistake; a person who left goes through MovePerson, which keeps history.
// An edit made on an older version (in.BaseVersion) is merged field by
// field or refused with a conflict.
func (s *Service) UpdatePerson(actor, id string, in PersonInput) (model.Person, error) {
	p, _, err := editRecord(s, actor, recordEdit[model.Person]{Kind: store.KindPerson, ID: id, Base: in.BaseVersion, Find: s.person,
		Apply: func(d model.Dataset, p *model.Person) (store.Change, string, error) {
			if err := in.apply(p, d); err != nil {
				return store.Change{}, "", err
			}
			if err := s.setLegalBasis(p, in.LegalBasis, actor); err != nil {
				return store.Change{}, "", err
			}
			return store.Change{People: []model.Person{*p}}, "edit person " + p.Name, nil
		}})
	p.Version = store.Version(p)
	return p, err
}

// DeletePerson removes a person and their touches; signals naming them keep
// the name as text.
func (s *Service) DeletePerson(actor, id string) error {
	d := s.store.Data()
	p, err := s.person(d, id)
	if err != nil {
		return err
	}
	ch := store.Change{DeletePeople: []string{id}}
	for _, t := range d.Touches {
		if t.PersonID == id {
			ch.DeleteTouches = append(ch.DeleteTouches, t.ID)
		}
	}
	for _, x := range d.Signals {
		if x.PersonID == id {
			x.PersonID, x.PersonName = "", p.Name
			ch.Signals = append(ch.Signals, x)
		}
	}
	return s.applyUndoable(actor, "delete person "+p.Name, undoMeta{model.UndoDelete, "person", id, p.Name}, d, ch)
}

// MoveInput says where a person went.
type MoveInput struct {
	CompanyID string `json:"company_id,omitempty" jsonschema:"the tracked company they joined"`
	Employer  string `json:"employer,omitempty" jsonschema:"the untracked company they joined"`
	Title     string `json:"title,omitempty" jsonschema:"their new title"`
}

// MovePerson records that a person left their company: the old one goes to
// their history, and without a tracked new company they become alumni —
// still worked with, never dropped.
func (s *Service) MovePerson(actor, id string, in MoveInput) (model.Person, error) {
	d := s.store.Data()
	p, err := s.person(d, id)
	if err != nil {
		return p, err
	}
	if in.CompanyID != "" {
		if _, err := s.company(d, in.CompanyID); err != nil {
			return p, err
		}
		if in.CompanyID == p.CompanyID {
			return p, invalid("%s already works there", p.Name)
		}
	}
	left := model.Employment{CompanyID: p.CompanyID, CompanyName: p.Employer, Title: p.Title, Until: s.Today()}
	if p.CompanyID != "" {
		if c, err := s.company(d, p.CompanyID); err == nil {
			left.CompanyName = c.Name
		}
	}
	if left.CompanyName != "" {
		p.History = append(p.History, left)
	}
	p.CompanyID, p.Employer = in.CompanyID, strings.TrimSpace(in.Employer)
	if t := strings.TrimSpace(in.Title); t != "" {
		p.Title = t
	}
	p.Alumni = in.CompanyID == ""
	return p, s.store.Apply(actor, "move person "+p.Name, store.Change{People: []model.Person{p}})
}

// ---- touches ----

// TouchInput is one interaction to log.
type TouchInput struct {
	Kind      string `json:"kind" jsonschema:"comment_post, same_thread, comment_company_post, like, email, met, reacted, engaged, connect_sent, connect_accepted, message, offer, replied, meeting, commercial_reply, podcast_invite, podcast_accepted, podcast_recorded, media_invite, media_accepted, media_published, content_shared, content_engaged"`
	PersonID  string `json:"person_id,omitempty"`
	CompanyID string `json:"company_id,omitempty" jsonschema:"needed only for a company-page touch with no person"`
	At        string `json:"at,omitempty" jsonschema:"YYYY-MM-DD; today when empty"`
	URL       string `json:"url,omitempty"`
	Note      string `json:"note,omitempty"`
	ContentID string `json:"content_id,omitempty" jsonschema:"for content_shared and content_engaged: the content piece"`
}

// LogTouch records an interaction; the company is the person's own at the
// time, so the company's history keeps it after the person leaves.
func (s *Service) LogTouch(actor string, in TouchInput) (model.Touch, error) {
	d := s.store.Data()
	t := model.Touch{ID: newID(s.Now()), Kind: model.TouchKind(in.Kind), By: actor, URL: strings.TrimSpace(in.URL), Note: strings.TrimSpace(in.Note)}
	if !t.Kind.Valid() {
		return t, invalid("unknown touch kind \"%s\"", in.Kind)
	}
	t.At = s.Today()
	if in.At != "" {
		if _, ok := model.Day(in.At); !ok {
			return t, invalid("The date is not a date. Pick it again.")
		}
		t.At = in.At[:10]
	}
	label := ""
	ch := store.Change{}
	switch {
	case in.PersonID != "":
		p, err := s.person(d, in.PersonID)
		if err != nil {
			return t, err
		}
		t.PersonID, t.CompanyID, label = p.ID, p.CompanyID, p.Name
		changed := false
		// A comment uses up the post picked for them; the touch keeps its
		// address.
		if model.CommentTouch(t.Kind) && p.Post != nil {
			if t.URL == "" {
				t.URL = p.Post.URL
			}
			p.Post, changed = nil, true
		}
		// Any touch with a snoozed person brings them back.
		if p.Snoozed != nil {
			p.Snoozed, changed = nil, true
		}
		if changed {
			ch.People = []model.Person{p}
		}
	case in.CompanyID != "":
		c, err := s.company(d, in.CompanyID)
		if err != nil {
			return t, err
		}
		t.CompanyID, label = c.ID, c.Name
	default:
		return t, invalid("a touch names a person or a company")
	}
	if in.ContentID != "" {
		if t.Kind != model.TouchContentShared && t.Kind != model.TouchContentEngaged {
			return t, invalid("Only a shared piece of content or a reaction to it names a piece of content.")
		}
		if _, err := s.content(d, in.ContentID); err != nil {
			return t, err
		}
		t.ContentID = in.ContentID
	}
	ch.Touches = []model.Touch{t}
	return t, s.store.Apply(actor, fmt.Sprintf("%s: %s", label, t.Kind), ch)
}

// DeleteTouch undoes a touch logged by mistake.
func (s *Service) DeleteTouch(actor, id string) error {
	for _, t := range s.store.Data().Touches {
		if t.ID == id {
			return s.store.Apply(actor, "undo touch "+string(t.Kind), store.Change{DeleteTouches: []string{id}})
		}
	}
	return NotFound("touch", id)
}

// ---- signals ----

// SignalInput is one signal to record.
type SignalInput struct {
	CompanyID  string `json:"company_id,omitempty" jsonschema:"the company's id; may be empty for a tracked person (then their company, if any)"`
	PersonID   string `json:"person_id,omitempty" jsonschema:"a tracked person this is about"`
	PersonName string `json:"person_name,omitempty" jsonschema:"a key person by name: linked to the tracked person of that company (or, without a company, of the person-centred segments) whose full name matches, else kept as text"`
	Category   string `json:"category" jsonschema:"news, funding, hiring, leadership, product, partnership, event, post, appearance, tender, other"`
	Format     string `json:"format,omitempty" jsonschema:"for an appearance: talk, podcast, article, webinar, interview, video"`
	Venue      string `json:"venue,omitempty" jsonschema:"conference, podcast or publication"`
	Title      string `json:"title"`
	URL        string `json:"url,omitempty"`
	Summary    string `json:"summary,omitempty" jsonschema:"one sentence: why it matters for us"`
	Relevance  int    `json:"relevance,omitempty" jsonschema:"1 background, 2 worth a touch, 3 act now (a reason to write today)"`
	At         string `json:"at,omitempty" jsonschema:"YYYY-MM-DD the thing happened (a tender: published); today when empty"`
	// A tender's particulars.
	Deadline string `json:"deadline,omitempty" jsonschema:"a tender's deadline for offers, YYYY-MM-DD; within 14 days it counts as act now"`
	Buyer    string `json:"buyer,omitempty" jsonschema:"a tender's contracting authority; a tender with a buyer needs no company_id"`
	Platform string `json:"platform,omitempty" jsonschema:"where the tender is published: TED, SAM.gov, CanadaBuys, simap.ch, service.bund.de, BOAMP, Contracts Finder, Find a Tender, Etimad, Tejari or another portal"`
	NoticeID string `json:"notice_id,omitempty" jsonschema:"the tender's notice number on the platform"`
	Value    string `json:"value,omitempty" jsonschema:"the tender's estimated value, free text with the currency"`
	Lots     string `json:"lots,omitempty" jsonschema:"the tender's lots, free text"`
	// A presence at an event.
	EventID  string `json:"event_id,omitempty" jsonschema:"the event (sales_list_events) the company or person will be at; the category is then event and the urgency follows the event's date"`
	Presence string `json:"presence,omitempty" jsonschema:"with event_id: speaking, exhibiting, sponsoring or attending"`
}

func (s *Service) signalFrom(d model.Dataset, actor, source string, in SignalInput) (model.Signal, error) {
	x := model.Signal{ID: newID(s.Now()), CompanyID: in.CompanyID, PersonID: in.PersonID, PersonName: strings.TrimSpace(in.PersonName),
		Category: model.SignalCategory(in.Category), Format: in.Format, Venue: strings.TrimSpace(in.Venue), Title: strings.TrimSpace(in.Title),
		URL: strings.TrimSpace(in.URL), Summary: strings.TrimSpace(in.Summary), Relevance: in.Relevance, Source: source, By: actor,
		CreatedAt: s.stamp(), At: s.Today()}
	if in.At != "" {
		if _, ok := model.Day(in.At); !ok {
			return x, invalid("The date is not a date. Pick it again.")
		}
		x.At = in.At[:10]
	}
	if err := fillTender(&x, in); err != nil {
		return x, err
	}
	if err := fillPresence(d, &x, in); err != nil {
		return x, err
	}
	linkPersonByName(d, &x)
	if x.PersonID != "" {
		p, err := s.person(d, x.PersonID)
		if err != nil {
			return x, err
		}
		if x.CompanyID == "" {
			x.CompanyID = p.CompanyID
		}
	}
	if x.CompanyID == "" && x.PersonID == "" && x.Buyer == "" {
		return x, invalid("a signal names a company, a tracked person or (a tender) a buyer")
	}
	if x.CompanyID != "" {
		if _, err := s.company(d, x.CompanyID); err != nil {
			return x, err
		}
	}
	switch {
	case x.Title == "":
		return x, invalid("a signal needs a title")
	case !x.Category.Valid():
		return x, invalid("unknown category \"%s\"", x.Category)
	case x.Relevance < 0 || x.Relevance > 3:
		return x, invalid("relevance is 1 to 3")
	}
	if x.Category == model.SignalAppearance && x.Format == "" {
		x.Format = "talk"
	}
	return x, nil
}

// duplicate reports a signal already on record: the same URL for the same
// company, or the same title on the same day when there is no URL.
func duplicate(have []model.Signal, x model.Signal) bool {
	if x.EventID != "" {
		return attendanceOnRecord(have, x)
	}
	for _, h := range have {
		if sameTender(h, x) {
			return true
		}
		if h.CompanyID != x.CompanyID || (x.CompanyID == "" && h.PersonID != x.PersonID) {
			continue
		}
		if x.URL != "" && strings.EqualFold(strings.TrimRight(h.URL, "/"), strings.TrimRight(x.URL, "/")) {
			return true
		}
		if x.URL == "" && h.At == x.At && strings.EqualFold(h.Title, x.Title) {
			return true
		}
	}
	return false
}

// SignalResult says what happened to each signal of a batch. Posts are the
// LinkedIn posts of people on record: each went to the person's row as the
// post to comment on, not among the signals.
type SignalResult struct {
	Added   []model.Signal `json:"added"`
	Posts   []PostRouted   `json:"posts"`
	Skipped []string       `json:"skipped"` // "<title>: <why>"
}

// AddSignals records signals in one commit; duplicates and invalid ones are
// skipped with the reason, so an agent may re-run a batch.
func (s *Service) AddSignals(actor, source string, ins []SignalInput) (SignalResult, error) {
	d := s.store.Data()
	res := SignalResult{Added: []model.Signal{}, Posts: []PostRouted{}, Skipped: []string{}}
	have := append([]model.Signal(nil), d.Signals...)
	posted := map[string]int{} // person id → index in ch.People
	ch := store.Change{}
	for _, in := range ins {
		x, err := s.signalFrom(d, actor, source, in)
		if err != nil {
			res.Skipped = append(res.Skipped, fmt.Sprintf("%s: %v", in.Title, err))
			continue
		}
		// A person's LinkedIn post is the post to comment on in their row,
		// never company news.
		if i := postOwner(d.People, x); i >= 0 {
			p := d.People[i]
			if j, ok := posted[p.ID]; ok {
				p = ch.People[j]
			}
			pick, err := postPick(x.URL, aboutLine(x.Title), actor, s.stamp())
			if err != nil {
				res.Skipped = append(res.Skipped, fmt.Sprintf("%s: %v", x.Title, err))
				continue
			}
			p.Post = pick
			if j, ok := posted[p.ID]; ok {
				ch.People[j] = p
			} else {
				posted[p.ID] = len(ch.People)
				ch.People = append(ch.People, p)
			}
			res.Posts = append(res.Posts, PostRouted{PersonID: p.ID, Name: p.Name, URL: pick.URL, About: pick.About})
			continue
		}
		if duplicate(have, x) {
			res.Skipped = append(res.Skipped, x.Title+": already on record")
			continue
		}
		have = append(have, x)
		res.Added = append(res.Added, x)
	}
	if len(res.Added)+len(res.Posts) == 0 {
		return res, nil
	}
	ch.Signals = res.Added
	what := fmt.Sprintf("record %d signal(s)", len(res.Added))
	if len(res.Posts) > 0 {
		what += fmt.Sprintf(", %d post(s) to comment on", len(res.Posts))
	}
	return res, s.store.Apply(actor, what, ch)
}

// UpdateSignal replaces a signal's fields.
func (s *Service) UpdateSignal(actor, id string, in SignalInput) (model.Signal, error) {
	d := s.store.Data()
	for _, old := range d.Signals {
		if old.ID != id {
			continue
		}
		if in.CompanyID == "" {
			in.CompanyID = old.CompanyID
		}
		if in.At == "" {
			in.At = old.At
		}
		x, err := s.signalFrom(d, old.By, old.Source, in)
		if err != nil {
			return x, err
		}
		x.ID, x.CreatedAt = old.ID, old.CreatedAt
		// The file keeps its path even when the day moves to another month:
		// the month directory only spreads files out.
		return x, s.store.Apply(actor, "edit signal "+x.Title, store.Change{Signals: []model.Signal{x}})
	}
	return model.Signal{}, NotFound("signal", id)
}

// DeleteSignal removes a signal.
func (s *Service) DeleteSignal(actor, id string) error {
	d := s.store.Data()
	for _, x := range d.Signals {
		if x.ID == id {
			return s.applyUndoable(actor, "delete signal "+x.Title, undoMeta{model.UndoDelete, "signal", id, x.Title}, d, store.Change{DeleteSignals: []string{id}})
		}
	}
	return NotFound("signal", id)
}

// ---- events ----

// CreateEvent adds an event: one of ours, or a conference, an exhibition,
// a meetup or a webinar of others.
func (s *Service) CreateEvent(actor string, in EventInput) (model.Event, error) {
	e := model.Event{ID: newID(s.Now()), CreatedAt: s.stamp()}
	if err := in.patch().apply(&e, s.store.Data()); err != nil {
		return e, err
	}
	return e, s.store.Apply(actor, "add event "+e.Name, store.Change{Events: []model.Event{e}})
}

// UpdateEvent edits an event: the fields given change, the rest stay; an
// id list given replaces the one on record.
func (s *Service) UpdateEvent(actor, id string, in EventPatch) (model.Event, error) {
	d := s.store.Data()
	for _, e := range d.Events {
		if e.ID == id {
			if err := in.apply(&e, d); err != nil {
				return e, err
			}
			return e, s.store.Apply(actor, "edit event "+e.Name, store.Change{Events: []model.Event{e}})
		}
	}
	return model.Event{}, NotFound("event", id)
}

// DeleteEvent removes an event.
func (s *Service) DeleteEvent(actor, id string) error {
	for _, e := range s.store.Data().Events {
		if e.ID == id {
			return s.store.Apply(actor, "delete event "+e.Name, store.Change{DeleteEvents: []string{id}})
		}
	}
	return NotFound("event", id)
}

// ---- settings ----

// UpdateSettings replaces the settings; zero values fall back to defaults.
// A nil FX keeps the table on record as it is; any other FX (an empty one
// too) replaces it whole, so a currency left out is removed. Every rate must be above 0. The days the
// rates were set are the service's: a rate that changes, or a new one,
// takes today; an unchanged one keeps its day.
func (s *Service) UpdateSettings(actor string, st model.Settings) (model.Settings, error) {
	old := s.store.Data().Settings
	st.Extra = old.Extra
	if st.WeekStart != "" && st.WeekStart != model.WeekMonday && st.WeekStart != model.WeekSunday {
		return st, invalid("week_start is monday or sunday, not %q", st.WeekStart)
	}
	if st.FX == nil {
		st.FX, st.FXDates = old.FX, old.FXDates
	} else {
		fx, dates, err := s.fxTable(st.FX, old)
		if err != nil {
			return st, err
		}
		st.FX, st.FXDates = fx, dates
	}
	// The sending hold is the server's: only the sender loop and an admin's
	// resume change it.
	st.Campaigns.State = old.Campaigns.State
	if err := st.Campaigns.Validate(); err != nil {
		return st, invalid("%v", err)
	}
	st = st.Normalized()
	return st, s.store.Apply(actor, "edit settings", store.Change{Settings: &st})
}

// fxTable checks a new fx table and dates its rates against the old one.
func (s *Service) fxTable(in map[string]float64, old model.Settings) (map[string]float64, map[string]string, error) {
	fx := map[string]float64{}
	dates := map[string]string{}
	codes := make([]string, 0, len(in))
	for code := range in {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, raw := range codes {
		rate := in[raw]
		code := strings.ToUpper(strings.TrimSpace(raw))
		if !currencyCode(code) {
			return nil, nil, invalid("fx: %q is not a three-letter currency code", raw)
		}
		if _, dup := fx[code]; dup {
			return nil, nil, invalid("fx: %s is given twice", code)
		}
		if !(rate > 0) || math.IsInf(rate, 0) {
			return nil, nil, invalid("fx: the rate of %s must be a number above 0; leave the currency out to remove it", code)
		}
		fx[code] = rate
		if was, ok := old.FX[code]; ok && was == rate && old.FXDates[code] != "" {
			dates[code] = old.FXDates[code]
		} else {
			dates[code] = s.Today()
		}
	}
	if len(fx) == 0 {
		return nil, nil, nil
	}
	return fx, dates, nil
}

// currencyCode is three letters A–Z.
func currencyCode(s string) bool {
	if len(s) != 3 {
		return false
	}
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

// ---- import ----

// Import plans (and unless dryRun, writes) companies and people from Apollo.
func (s *Service) Import(actor, format string, companies []model.CompanyRecord, people []model.PersonRecord, segment string, tier int, dryRun bool) (model.ImportPlan, error) {
	return s.ImportWithBasis(actor, format, companies, people, segment, tier, dryRun, nil)
}

// ImportWithBasis is Import that records the legal basis (with the source
// "import:<actor>" and the time) on the people it creates, and on the
// people it updates who have none yet.
func (s *Service) ImportWithBasis(actor, format string, companies []model.CompanyRecord, people []model.PersonRecord, segment string, tier int, dryRun bool, basis *model.LegalBasis) (model.ImportPlan, error) {
	seg := model.Segment(segment)
	if seg == "" {
		seg = model.SegmentDream100
	}
	if !seg.Valid() {
		return model.ImportPlan{}, invalid("unknown segment \"%s\"", segment)
	}
	if tier < 0 || tier > 3 {
		return model.ImportPlan{}, invalid("The tier is 1, 2 or 3, or none.")
	}
	now := s.Now()
	plan := model.PlanImport(s.store.Data(), format, companies, people, model.ImportOptions{
		Segment: seg, Tier: tier, By: actor, Now: s.stamp(), NewID: func() string { return newID(now) },
	})
	if basis != nil {
		for i := range plan.People {
			if plan.People[i].LegalBasis == nil {
				b := *basis
				b.Source, b.At = "import:"+actor, s.stamp()
				plan.People[i].LegalBasis = &b
			}
		}
	}
	if dryRun || (len(plan.Companies) == 0 && len(plan.People) == 0) {
		return plan, nil
	}
	// The import is undoable for UndoDays from the activity log: its
	// entry keeps the records it filled in as they were, and the ones it
	// wrote, so a revert can tell which it created.
	ch := store.Change{Companies: plan.Companies, People: plan.People}
	summary := fmt.Sprintf("import %d companies and %d people", plan.Created.Companies, plan.Created.People)
	if plan.Updated.Companies+plan.Updated.People > 0 {
		summary += fmt.Sprintf(", update %d companies and %d people", plan.Updated.Companies, plan.Updated.People)
	}
	e := model.UndoEntry{ID: newID(now), Kind: model.UndoImport, Summary: summary, At: s.stamp(), By: actor,
		Before: recordsOf(s.store.Data(), touchedIDs(ch)), After: afterOf(ch), Count: len(plan.Companies) + len(plan.People)}
	ch.CRM.Undo = append(ch.CRM.Undo, e)
	if err := s.store.Apply(actor, summary, ch); err != nil {
		return plan, err
	}
	plan.UndoID = e.ID
	return plan, nil
}

// ImportCSV is Import over an Apollo CSV export.
func (s *Service) ImportCSV(actor, csv, segment string, tier int, dryRun bool) (model.ImportPlan, error) {
	return s.ImportCSVWithBasis(actor, csv, segment, tier, dryRun, nil)
}

// ImportCSVWithBasis is ImportCSV that records a legal basis on the people
// it creates and on those it updates who have none yet.
func (s *Service) ImportCSVWithBasis(actor, csv, segment string, tier int, dryRun bool, basis *model.LegalBasis) (model.ImportPlan, error) {
	format, cs, ps, err := model.ParseCSV(csv)
	if err != nil {
		return model.ImportPlan{}, invalid("%v", err)
	}
	return s.ImportWithBasis(actor, format, cs, ps, segment, tier, dryRun, basis)
}

// ImportBasis checks an import's legal basis: one of consent,
// legitimate_interest, contract or none, which every import of people
// must name; the note says where the list and its basis come from.
func ImportBasis(basis, note string) (*model.LegalBasis, error) {
	b := model.Basis(strings.TrimSpace(basis))
	if b == "" {
		return nil, invalid("Choose the legal basis of the people imported: consent, legitimate interest, contract or none.")
	}
	if !b.Valid() {
		return nil, invalid("Choose a legal basis: consent, legitimate interest, contract or none (\"%s\" is not one of them).", basis)
	}
	note = strings.TrimSpace(note)
	if b != model.BasisNone && note == "" {
		return nil, invalid("Say in the note where the list comes from and why its basis holds.")
	}
	return &model.LegalBasis{Basis: b, Note: note}, nil
}

// SameSendingSettings reports whether two settings agree on the sending
// part: the newsletter's (campaigns) and the sequences' (mail). The hold
// state is the server's and not compared.
func SameSendingSettings(a, b model.Settings) bool {
	ca, cb := a.Campaigns, b.Campaigns
	ca.State, cb.State = model.SendingState{}, model.SendingState{}
	return reflect.DeepEqual(ca.Normalized(), cb.Normalized()) && reflect.DeepEqual(a.Mail, b.Mail)
}

// ---- Pipedrive ----

// PushResult is what the hand-over created.
type PushResult struct {
	OrgID   int64  `json:"org_id"`
	DealID  int64  `json:"deal_id"`
	DealURL string `json:"deal_url,omitempty"`
}

// Push hands a company to Pipedrive: the organisation, the chosen people and
// a deal with the history as a note — only after a commercial answer.
func (s *Service) Push(ctx context.Context, actor, companyID string, personIDs []string) (PushResult, error) {
	var res PushResult
	if s.pd == nil || !s.pd.Configured() {
		return res, ErrNotConfigured
	}
	if s.PipedriveReadOnly {
		return res, errf(http.StatusConflict, "pipedriveReadOnly", "Pipedrive is connected for reading only, so nothing can be created there.")
	}
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	d := s.store.Data()
	v := model.Derive(d, s.Today())
	cv, ok, why := v.CanPush(companyID)
	if cv.ID == "" {
		return res, NotFound("company", companyID)
	}
	if !ok {
		return res, errf(http.StatusConflict, "notReadyForPipedrive", "%s", why)
	}
	people, err := handoverPeople(v, cv, personIDs)
	if err != nil {
		return res, err
	}

	orgID, err := s.pd.FindOrCreateOrg(ctx, cv.Name)
	if err != nil {
		return res, pdErr(err)
	}
	var contact int64
	for _, p := range people {
		pid, err := s.pd.CreatePerson(ctx, pipedrive.NewPerson{Name: p.Name, Email: p.Email, OrgID: orgID})
		if err != nil {
			return res, pdErr(err)
		}
		if contact == 0 {
			contact = pid
		}
	}
	st := d.Settings.Normalized()
	target := st.Pipedrive.Target(cv.Segment)
	dealID, err := s.pd.CreateDeal(ctx, pipedrive.NewDeal{Title: cv.Name + " — " + st.Pipedrive.DealTitleSuffix, OrgID: orgID, PersonID: contact,
		PipelineID: target.PipelineID, StageID: target.StageID})
	if err != nil {
		return res, pdErr(err)
	}
	if err := s.pd.AddNote(ctx, dealID, orgID, historyNote(cv, people, d)); err != nil {
		return res, pdErr(err)
	}
	c, _ := s.company(s.store.Data(), companyID)
	c.Pipedrive = &model.PipedriveLink{OrgID: orgID, DealID: dealID, PushedAt: s.stamp(), PushedBy: actor}
	if err := s.store.Apply(actor, "push "+c.Name+" to Pipedrive", store.Change{Companies: []model.Company{c}}); err != nil {
		return res, err
	}
	s.reportMu.Lock()
	s.report = nil
	s.reportMu.Unlock()
	return PushResult{OrgID: orgID, DealID: dealID, DealURL: s.pd.DealURL(dealID)}, nil
}

func pdErr(err error) error {
	return failed(http.StatusBadGateway, "pipedriveFailed", "Pipedrive did not answer as expected. Try again later.", err)
}

// historyNote is the note a pushed deal carries: who we talked to, every
// touch and signal, newest first.
func historyNote(c model.CompanyView, people []model.PersonView, d model.Dataset) string {
	var b strings.Builder
	esc := html.EscapeString
	names := map[string]string{}
	for _, p := range d.People {
		names[p.ID] = p.Name
	}
	fmt.Fprintf(&b, "<p><b>From aeman sales</b> — %s</p>", esc(c.Name))
	if len(people) > 0 {
		b.WriteString("<p><b>People</b></p><ul>")
		for _, p := range people {
			fmt.Fprintf(&b, "<li>%s, %s — %s</li>", esc(p.Name), esc(p.Title), esc(string(p.Stage)))
		}
		b.WriteString("</ul>")
	}
	var touches []model.Touch
	for _, t := range d.Touches {
		if t.CompanyID == c.ID {
			touches = append(touches, t)
		}
	}
	sort.SliceStable(touches, func(i, j int) bool { return touches[i].At > touches[j].At })
	if len(touches) > 0 {
		b.WriteString("<p><b>Touches</b></p><ul>")
		for _, t := range touches {
			fmt.Fprintf(&b, "<li>%s — %s %s by %s", esc(t.At), esc(names[t.PersonID]), esc(string(t.Kind)), esc(t.By))
			if t.Note != "" {
				fmt.Fprintf(&b, ": %s", esc(t.Note))
			}
			b.WriteString("</li>")
		}
		b.WriteString("</ul>")
	}
	var sigs []model.Signal
	for _, x := range d.Signals {
		if x.CompanyID == c.ID {
			sigs = append(sigs, x)
		}
	}
	sort.SliceStable(sigs, func(i, j int) bool { return sigs[i].At > sigs[j].At })
	if len(sigs) > 0 {
		b.WriteString("<p><b>Signals</b></p><ul>")
		for _, x := range sigs {
			title := esc(x.Title)
			if x.URL != "" {
				title = fmt.Sprintf(`<a href="%s">%s</a>`, esc(x.URL), title)
			}
			fmt.Fprintf(&b, "<li>%s — %s: %s", esc(x.At), esc(string(x.Category)), title)
			if x.Summary != "" {
				fmt.Fprintf(&b, " — %s", esc(x.Summary))
			}
			b.WriteString("</li>")
		}
		b.WriteString("</ul>")
	}
	return b.String()
}

// AsError unwraps a refusal of this package.
func AsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	// A write to a file of the data repository that did not decode: a
	// refusal the admin can act on, not a server failure.
	var b *store.BrokenFileError
	if errors.As(err, &b) {
		return &Error{Status: http.StatusConflict, Code: "brokenFile", Detail: b.Error()}, true
	}
	return nil, false
}

// Settings is the module's settings as they stand — what a partial settings
// edit starts from.
func (s *Service) Settings() model.Settings { return s.store.Data().Settings }

// Visitor is who calls and what they may do with the sales repository.
// Reviewer is the reviewer role: without CanRead it reaches only the CFP
// review of the forms that name the visitor as a reviewer.
type Visitor struct {
	Login    string
	CanRead  bool
	CanWrite bool
	CanAdmin bool
	Reviewer bool
	// CanPortal is the right to invite guests and to publish to them.
	CanPortal bool
	// CanStrategyRead is the right to see the strategy and its dashboard,
	// CanStrategyWrite to enter its facts and replace its plan and text.
	CanStrategyRead, CanStrategyWrite bool
}

// words writes a stored state such as "handed_off" as words: "handed off".
func words(v any) string {
	return strings.ReplaceAll(fmt.Sprint(v), "_", " ")
}

// dealState says what a deal is in words, for "this one is …".
func dealState(s model.DealStatus) string {
	switch s {
	case model.DealLead:
		return "a lead"
	case model.DealOpen:
		return "still open"
	}
	return words(s)
}

// failed is a refusal caused by another system: people read the sentence,
// administrators the error behind it.
func failed(status int, code, detail string, err error) error {
	return &Error{Status: status, Code: code, Detail: Sentence(detail), Debug: err.Error()}
}

// Role names the visitor's strongest access: admin, editor, viewer,
// reviewer or "".
func (v Visitor) Role() string {
	switch {
	case v.CanAdmin:
		return "admin"
	case v.CanWrite:
		return "editor"
	case v.CanRead:
		return "viewer"
	case v.Reviewer:
		return "reviewer"
	}
	return ""
}

// OnlyReviewer reports a visitor who reaches nothing but the CFP review.
func (v Visitor) OnlyReviewer() bool { return v.Reviewer && !v.CanRead }

// Event is something that happened to a record, for the alert rules of
// the personal assistant: its kind, a title, the route of the record, who
// did it and the record's fields.
type Event struct {
	Kind   string
	Title  string
	Link   string
	Actor  string
	Fields map[string]any
}

func (s *Service) emit(e Event) {
	if s.Event != nil {
		s.Event(e)
	}
}

// dealEvent is a deal's event with the fields a rule may test.
func dealEvent(kind, title, actor string, x model.DealView) Event {
	return Event{Kind: kind, Title: title, Link: "/crm/deals/" + x.ID, Actor: actor, Fields: map[string]any{
		"title": x.Title, "amount_report": x.AmountReport, "currency": x.ReportCurrency, "stage": x.StageName,
		"stage_kind": string(x.StageKind), "pipeline": x.PipelineName, "owner": x.Owner, "status": string(x.Status),
		"probability": x.EffectiveProbability,
	}}
}
