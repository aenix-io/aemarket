package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/connectors/fake"
	"github.com/aenix-io/aemarket/internal/secretbox"
	"github.com/aenix-io/aemarket/internal/sequences"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// V3 is what the service needs for connectors and sequences; every part
// may be nil (then its actions are refused with a reason).
type V3 struct {
	Reg  *connectors.Registry
	Box  *secretbox.Box
	Exec *sequences.Executor
	// FakeHub is the fake mail world of a local demo; nil otherwise.
	FakeHub *fake.Hub
}

var (
	errNoEnricher = &Error{Status: http.StatusPreconditionFailed, Code: "enricherNotConfigured",
		Detail: "No service for looking up contact details is connected. An administrator needs to connect Apollo or Clay.",
		Debug:  "set AEMARKET_APOLLO_KEY or AEMARKET_CLAY_KEY on the server"}
	errNoMail = &Error{Status: http.StatusPreconditionFailed, Code: "mailNotConfigured",
		Detail: "Mailboxes cannot be connected on this server yet. An administrator needs to set up the Google sign-in.",
		Debug:  "set AEMARKET_GOOGLE_CLIENT_ID, AEMARKET_GOOGLE_CLIENT_SECRET and AEMARKET_SECRET_KEY on the server"}
	errNoSequences = &Error{Status: http.StatusPreconditionFailed, Code: "sequencesOff", Detail: "Sequences are not running on this server. An administrator needs to switch them on.",
		Debug: "the sequence executor is not running on this server"}
)

func warmupOf(r *connectors.Registry) connectors.Warmup {
	if r == nil {
		return nil
	}
	return r.Warmup
}

// Connectors is what is switched on.
func (s *Service) Connectors() connectors.Capabilities { return s.V3.Reg.Capabilities() }

func (s *Service) enricher(name string) (connectors.Enricher, error) {
	e := s.V3.Reg.Enricher(name)
	if e == nil {
		if name != "" && s.V3.Reg.Enricher("") != nil {
			return nil, invalid("no enricher \"%s\" is connected (%s)", name, strings.Join(s.Connectors().Enrichers, ", "))
		}
		return nil, errNoEnricher
	}
	return e, nil
}

// budget refuses a spend past the month's credits.
func (s *Service) budget(d model.Dataset, cost int) error {
	st := d.Settings.Normalized()
	if ok, why := model.CreditsAllowed(st.Enrichment.MonthlyCredits, model.CreditsSpent(d.Credits, s.Today()), cost); !ok {
		return errf(http.StatusConflict, "creditBudget", "%s", why)
	}
	return nil
}

func (s *Service) credit(actor, source, what string, n int) []model.Credit {
	if n <= 0 {
		return nil
	}
	return []model.Credit{{ID: newID(s.Now()), At: s.Today(), Source: source, What: what, Credits: n, By: actor}}
}

func connErr(err error) error {
	return failed(http.StatusBadGateway, "connectorFailed", "The outside service did not answer as expected. Try again later.", err)
}

// EnrichCompanyResult is what a company enrichment did or would do.
type EnrichCompanyResult struct {
	DryRun  bool                    `json:"dry_run"`
	Source  string                  `json:"source"`
	Credits int                     `json:"credits"`
	Facts   connectors.CompanyFacts `json:"facts"`
	Filled  []string                `json:"filled"`
	Company model.Company           `json:"company"`
}

// EnrichCompany fills a company's empty fields from an enricher; a dry run
// says the cost and calls nothing.
func (s *Service) EnrichCompany(ctx context.Context, actor, companyID, source string, dryRun bool) (EnrichCompanyResult, error) {
	d := s.store.Data()
	c, err := s.company(d, companyID)
	if err != nil {
		return EnrichCompanyResult{}, err
	}
	e, err := s.enricher(source)
	if err != nil {
		return EnrichCompanyResult{}, err
	}
	res := EnrichCompanyResult{DryRun: dryRun, Source: e.Name(), Credits: e.Cost(connectors.OpEnrichCompany, 1), Filled: []string{}, Company: c}
	if c.Domain == "" {
		return res, invalid("%s has no domain to enrich by", c.Name)
	}
	if err := s.budget(d, res.Credits); err != nil || dryRun {
		return res, err
	}
	f, err := e.EnrichCompany(ctx, c.Domain)
	if err != nil {
		return res, connErr(err)
	}
	res.Facts = f
	fill := func(name string, empty bool, set func()) {
		if empty {
			set()
			res.Filled = append(res.Filled, name)
		}
	}
	fill("employees", c.Employees == 0 && f.Employees > 0, func() { c.Employees = f.Employees })
	fill("revenue_usd", c.RevenueUSD == 0 && f.RevenueUSD > 0, func() { c.RevenueUSD = f.RevenueUSD })
	fill("industry", c.Industry == "" && f.Industry != "", func() { c.Industry = f.Industry })
	fill("country", c.Country == "" && f.Country != "", func() { c.Country = f.Country })
	fill("linkedin", c.LinkedIn == "" && f.LinkedIn != "", func() { c.LinkedIn = f.LinkedIn })
	fill("apollo_id", e.Name() == "apollo" && c.ApolloID == "" && f.ExternalID != "", func() { c.ApolloID = f.ExternalID })
	c.Provenance = model.Stamp(c.Provenance, e.Name(), s.Today(), res.Filled...)
	res.Company = c
	ch := store.Change{Credits: s.credit(actor, e.Name(), "enrich company "+c.Name, res.Credits)}
	if len(res.Filled) > 0 {
		ch.Companies = []model.Company{c}
	}
	return res, s.store.Apply(actor, "enrich "+c.Name+" from "+e.Name(), ch)
}

// Candidate is a person found at a company, and whether they are on
// record already.
type Candidate struct {
	connectors.Candidate
	OnRecord string `json:"on_record,omitempty"` // the person's id
	// Excluded says the person on record was excluded from the work: an
	// import skips them.
	Excluded bool `json:"excluded,omitempty"`
}

// FindPeopleResult is a search at a company: nothing is written.
type FindPeopleResult struct {
	Source     string      `json:"source"`
	Credits    int         `json:"credits"`
	EnrichCost int         `json:"enrich_cost"` // what enriching all of them would spend
	Candidates []Candidate `json:"candidates"`
}

// FindPeople searches an enricher for people at a company by titles and
// seniorities. Nothing is written: the chosen ones go through Import.
func (s *Service) FindPeople(ctx context.Context, actor, companyID, source string, titles, seniorities []string, limit int) (FindPeopleResult, error) {
	d := s.store.Data()
	c, err := s.company(d, companyID)
	if err != nil {
		return FindPeopleResult{}, err
	}
	e, err := s.enricher(source)
	if err != nil {
		return FindPeopleResult{}, err
	}
	res := FindPeopleResult{Source: e.Name(), Credits: e.Cost(connectors.OpSearch, 1), Candidates: []Candidate{}}
	if err := s.budget(d, res.Credits); err != nil {
		return res, err
	}
	found, err := e.SearchPeople(ctx, connectors.Search{Domain: c.Domain, Company: c.Name, Titles: titles, Seniorities: seniorities, Limit: limit})
	if err != nil {
		return res, connErr(err)
	}
	for _, x := range found {
		cand := Candidate{Candidate: x}
		for _, p := range d.People {
			if (x.ExternalID != "" && p.ApolloID == x.ExternalID) || (x.LinkedIn != "" && model.LinkedInKey(p.LinkedIn) == model.LinkedInKey(x.LinkedIn)) ||
				(p.CompanyID == c.ID && model.NameKey(p.Name) == model.NameKey(x.Name)) {
				cand.OnRecord, cand.Excluded = p.ID, p.Excluded != nil
			}
		}
		res.Candidates = append(res.Candidates, cand)
	}
	res.EnrichCost = e.Cost(connectors.OpEnrichPerson, len(found))
	if res.Credits > 0 {
		err = s.store.Apply(actor, "search people at "+c.Name, store.Change{Credits: s.credit(actor, e.Name(), "search people at "+c.Name, res.Credits)})
	}
	return res, err
}

// Enriched is one person an enrichment filled.
type Enriched struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Filled []string `json:"filled"`
}

// EnrichPeopleResult is what an enrichment of people did or would do.
type EnrichPeopleResult struct {
	DryRun    bool       `json:"dry_run"`
	Source    string     `json:"source"`
	Credits   int        `json:"credits"`
	People    []Enriched `json:"people"`
	Unmatched []string   `json:"unmatched"`
	// Skipped are the people left alone: "<name>: excluded earlier".
	Skipped []string `json:"skipped"`
}

// EnrichPeople fills the email, LinkedIn, title and level of people on
// record, each filled field stamped with its source; a dry run says the
// cost and calls nothing.
func (s *Service) EnrichPeople(ctx context.Context, actor string, personIDs []string, source string, dryRun bool) (EnrichPeopleResult, error) {
	d := s.store.Data()
	e, err := s.enricher(source)
	if err != nil {
		return EnrichPeopleResult{}, err
	}
	var people []model.Person
	var qs []connectors.PersonQuery
	var skipped []string
	for _, id := range personIDs {
		p, err := s.person(d, id)
		if err != nil {
			return EnrichPeopleResult{}, err
		}
		if p.Excluded != nil {
			skipped = append(skipped, p.Name+": "+model.ReasonExcludedEarlier)
			continue
		}
		domain := ""
		if c, err := s.company(d, p.CompanyID); err == nil {
			domain = c.Domain
		}
		people = append(people, p)
		qs = append(qs, connectors.PersonQuery{ExternalID: p.ApolloID, Email: p.Email, LinkedIn: p.LinkedIn, Name: p.Name, Domain: domain})
	}
	res := EnrichPeopleResult{DryRun: dryRun, Source: e.Name(), Credits: e.Cost(connectors.OpEnrichPerson, len(people)), People: []Enriched{}, Unmatched: []string{}, Skipped: orEmptyStrings(skipped)}
	if len(people) == 0 && len(skipped) > 0 {
		return res, nil
	}
	if len(people) == 0 {
		return res, invalid("give the people to enrich")
	}
	if err := s.budget(d, res.Credits); err != nil || dryRun {
		return res, err
	}
	got, err := e.EnrichPeople(ctx, qs)
	if err != nil {
		return res, connErr(err)
	}
	var ch store.Change
	for i, p := range people {
		if i >= len(got) || (got[i].Email == "" && got[i].LinkedIn == "" && got[i].Title == "") {
			res.Unmatched = append(res.Unmatched, p.Name)
			continue
		}
		x, filled := got[i], []string{}
		set := func(name string, dst *string, v string) {
			if *dst == "" && strings.TrimSpace(v) != "" {
				*dst = strings.TrimSpace(v)
				filled = append(filled, name)
			}
		}
		set("email", &p.Email, x.Email)
		set("linkedin", &p.LinkedIn, x.LinkedIn)
		set("title", &p.Title, x.Title)
		set("location", &p.Location, x.Location)
		if e.Name() == "apollo" {
			set("apollo_id", &p.ApolloID, x.ExternalID)
		}
		if p.Seniority == "" {
			if lv := model.NormalizeSeniority(x.Seniority); lv != "" {
				p.Seniority = lv
				filled = append(filled, "seniority")
			}
		}
		res.People = append(res.People, Enriched{ID: p.ID, Name: p.Name, Filled: filled})
		if len(filled) > 0 {
			p.Provenance = model.Stamp(p.Provenance, e.Name(), s.Today(), filled...)
			ch.People = append(ch.People, p)
		}
	}
	ch.Credits = s.credit(actor, e.Name(), fmt.Sprintf("enrich %d people", len(people)), res.Credits)
	return res, s.store.Apply(actor, fmt.Sprintf("enrich %d people from %s", len(people), e.Name()), ch)
}

// ---- mailboxes ----

type oauthState struct {
	actor, redirect string
	expires         time.Time
	// admin may sign in again a mailbox someone else owns.
	admin bool
}

// ConnectMailbox starts a mailbox's sign-in: the consent page's address.
// The actor becomes the owner of a new mailbox; a known one they may sign
// in again only when it is theirs (ConnectMailboxAs lets admins sign in
// anyone's).
func (s *Service) ConnectMailbox(actor, loginHint, redirectURI string) (string, error) {
	return s.connectMailbox(actor, false, loginHint, redirectURI)
}

// ConnectMailboxAs starts a mailbox's sign-in for a visitor: an editor
// connects their own mailbox, an admin any.
func (s *Service) ConnectMailboxAs(v Visitor, loginHint, redirectURI string) (string, error) {
	if !v.CanWrite {
		return "", errf(http.StatusForbidden, "readOnly", "edit access required")
	}
	return s.connectMailbox(v.Login, v.CanAdmin, loginHint, redirectURI)
}

func (s *Service) connectMailbox(actor string, admin bool, loginHint, redirectURI string) (string, error) {
	if s.V3.Reg == nil || s.V3.Reg.Mail == nil || s.V3.Box == nil {
		return "", errNoMail
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	state := hex.EncodeToString(b)
	s.oauthMu.Lock()
	if s.oauth == nil {
		s.oauth = map[string]oauthState{}
	}
	now := s.Now()
	for k, v := range s.oauth {
		if now.After(v.expires) {
			delete(s.oauth, k)
		}
	}
	s.oauth[state] = oauthState{actor: actor, admin: admin, redirect: redirectURI, expires: now.Add(10 * time.Minute)}
	s.oauthMu.Unlock()
	return s.V3.Reg.Mail.AuthURL(state, redirectURI, strings.TrimSpace(loginHint)), nil
}

// FinishMailbox completes a sign-in: the code is exchanged, the refresh
// token sealed and the mailbox stored (a known address is replaced), and
// registered for warm-up.
func (s *Service) FinishMailbox(ctx context.Context, actor, state, code string) (model.Mailbox, error) {
	s.oauthMu.Lock()
	st, ok := s.oauth[state]
	delete(s.oauth, state)
	s.oauthMu.Unlock()
	if !ok || s.Now().After(st.expires) || st.actor != actor {
		return model.Mailbox{}, errf(http.StatusBadRequest, "oauthState", "This sign-in has expired or was started by someone else. Start it again from the Mailboxes screen.")
	}
	if s.V3.Reg == nil || s.V3.Reg.Mail == nil || s.V3.Box == nil {
		return model.Mailbox{}, errNoMail
	}
	g, err := s.V3.Reg.Mail.Exchange(ctx, code, st.redirect)
	if err != nil {
		return model.Mailbox{}, connErr(err)
	}
	sealed, err := s.V3.Box.Seal(g.RefreshToken)
	if err != nil {
		return model.Mailbox{}, err
	}
	d := s.store.Data()
	m := model.Mailbox{ID: newID(s.Now()), Email: g.Email, Provider: s.V3.Reg.Mail.Name(), ConnectedAt: s.stamp(), ConnectedBy: actor}
	for _, x := range d.Mailboxes {
		if strings.EqualFold(x.Email, g.Email) {
			m = x
		}
	}
	// A user who signs in an address someone else already connected
	// would take over their token: only the owner or an admin may.
	if owner := model.MailboxOwner(m); owner != "" && owner != actor && !st.admin {
		return model.Mailbox{}, errf(http.StatusForbidden, "notYourMailbox", "%s is connected by %s: only they or an admin sign it in again", m.Email, owner)
	}
	m.Token, m.HealthError = sealed, ""
	// Each user connects their own mailbox; a sign-in again (to widen the
	// scopes) keeps the owner and records what was granted now.
	if m.Owner == "" {
		m.Owner = actor
	}
	if len(g.Scopes) > 0 {
		m.Scopes = g.Scopes
	}
	if w := s.V3.Reg.Warmup; w != nil && m.WarmupID == "" {
		if id, err := w.Register(ctx, m.Email); err != nil {
			m.WarmupState = "not registered: " + err.Error()
		} else {
			m.WarmupID, m.WarmupState = id, "warming"
			if score, state, err := w.Score(ctx, id); err == nil {
				m.WarmupScore, m.WarmupState, m.WarmupAt = &score, state, s.stamp()
			}
		}
	}
	return m, s.store.Apply(actor, "connect mailbox "+m.Email, store.Change{Mailboxes: []model.Mailbox{m}})
}

func (s *Service) mailbox(d model.Dataset, id string) (model.Mailbox, error) {
	for _, m := range d.Mailboxes {
		if m.ID == id {
			return m, nil
		}
	}
	return model.Mailbox{}, NotFound("mailbox", id)
}

// MailboxInput is a mailbox's editable fields.
type MailboxInput struct {
	Paused   *bool   `json:"paused,omitempty"`
	DailyCap *int    `json:"daily_cap,omitempty" jsonschema:"emails a day; 0 is the settings' cap"`
	Name     *string `json:"name,omitempty"`
	// ShareThreads is the default of the threads synced from now on:
	// shared with the team or private to the owner.
	ShareThreads *bool `json:"share_threads,omitempty"`
}

// ownMailbox is a mailbox the visitor manages: their own, or any for an
// admin.
func (s *Service) ownMailbox(v Visitor, id string) error {
	m, err := s.mailbox(s.store.Data(), id)
	if err != nil {
		return err
	}
	if !v.CanWrite {
		return errf(http.StatusForbidden, "readOnly", "edit access required")
	}
	if owner := model.MailboxOwner(m); !v.CanAdmin && owner != v.Login {
		return errf(http.StatusForbidden, "notYourMailbox", "%s belongs to %s: only they or an admin manage it", m.Email, owner)
	}
	return nil
}

// UpdateMailboxAs edits a mailbox the visitor manages (ownMailbox).
func (s *Service) UpdateMailboxAs(ctx context.Context, v Visitor, id string, in MailboxInput) (model.Mailbox, error) {
	if err := s.ownMailbox(v, id); err != nil {
		return model.Mailbox{}, err
	}
	return s.UpdateMailbox(ctx, v.Login, id, in)
}

// RemoveMailboxAs removes a mailbox the visitor manages (ownMailbox).
func (s *Service) RemoveMailboxAs(ctx context.Context, v Visitor, id string) error {
	if err := s.ownMailbox(v, id); err != nil {
		return err
	}
	return s.RemoveMailbox(ctx, v.Login, id)
}

// UpdateMailbox pauses or resumes a mailbox (its warm-up too) or sets its cap.
func (s *Service) UpdateMailbox(ctx context.Context, actor, id string, in MailboxInput) (model.Mailbox, error) {
	m, err := s.mailbox(s.store.Data(), id)
	if err != nil {
		return m, err
	}
	if in.DailyCap != nil {
		if *in.DailyCap < 0 || *in.DailyCap > 500 {
			return m, invalid("A daily limit is from 1 to 500, or 0 to use the limit in Settings.")
		}
		m.DailyCap = *in.DailyCap
	}
	if in.Name != nil {
		m.Name = strings.TrimSpace(*in.Name)
	}
	if in.ShareThreads != nil {
		m.ShareThreads = *in.ShareThreads
	}
	if in.Paused != nil && *in.Paused != m.Paused {
		m.Paused = *in.Paused
		if w := warmupOf(s.V3.Reg); w != nil && m.WarmupID != "" {
			op, state := w.Resume, "warming"
			if m.Paused {
				op, state = w.Pause, "suspended"
			}
			if err := op(ctx, m.WarmupID); err != nil {
				return m, connErr(err)
			}
			m.WarmupState = state
		}
	}
	return m, s.store.Apply(actor, "edit mailbox "+m.Email, store.Change{Mailboxes: []model.Mailbox{m}})
}

// RemoveMailbox forgets a mailbox and its token; its warm-up is paused.
func (s *Service) RemoveMailbox(ctx context.Context, actor, id string) error {
	m, err := s.mailbox(s.store.Data(), id)
	if err != nil {
		return err
	}
	if w := warmupOf(s.V3.Reg); w != nil && m.WarmupID != "" {
		_ = w.Pause(ctx, m.WarmupID) // the mailbox goes either way
	}
	if err := s.store.Apply(actor, "remove mailbox "+m.Email, store.Change{DeleteMailboxes: []string{id}}); err != nil {
		return err
	}
	s.forgetSync(id)
	return nil
}

// ---- playbooks and templates ----

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// PlaybookCheck is a playbook read from YAML, or what is wrong with it:
// Problem is the first problem in words, Problems all of them with their
// lines.
type PlaybookCheck struct {
	Playbook *model.Playbook         `json:"playbook,omitempty"`
	Problem  string                  `json:"problem,omitempty"`
	Problems []model.PlaybookProblem `json:"problems,omitempty"`
	YAML     string                  `json:"yaml"`
}

// CheckPlaybook reads and validates a playbook's YAML without storing it:
// a linear playbook (v3) or a graph one (version 2).
func (s *Service) CheckPlaybook(id, text string) PlaybookCheck {
	pb, problems := model.CheckPlaybookText(id, text, templateMap(s.store.Data().Templates))
	chk := PlaybookCheck{Playbook: pb, Problems: problems, YAML: text}
	if len(problems) > 0 {
		chk.Problem = problems[0].String()
	}
	return chk
}

func templateMap(ts []model.Template) map[string]model.Template {
	m := map[string]model.Template{}
	for _, t := range ts {
		m[t.ID] = t
	}
	return m
}

// PlaybookYAML is a stored playbook as YAML for the editor.
func (s *Service) PlaybookYAML(id string) (PlaybookCheck, error) {
	for _, p := range s.store.Data().Playbooks {
		if p.ID == id {
			raw, err := yamlsafe.Encode(p)
			if err != nil {
				return PlaybookCheck{}, err
			}
			return PlaybookCheck{Playbook: &p, YAML: string(raw)}, nil
		}
	}
	return PlaybookCheck{}, NotFound("playbook", id)
}

// SavePlaybook stores a playbook from its YAML once it is sound.
func (s *Service) SavePlaybook(actor, id, text string) (model.Playbook, error) {
	if !idPattern.MatchString(id) {
		return model.Playbook{}, invalid("A playbook's short name may contain only lower-case letters, digits and dashes.")
	}
	chk := s.CheckPlaybook(id, text)
	if chk.Problem != "" {
		return model.Playbook{}, invalid("%s", chk.Problem)
	}
	return *chk.Playbook, s.store.Apply(actor, "save playbook "+id, store.Change{Playbooks: []model.Playbook{*chk.Playbook}})
}

// DeletePlaybook removes a playbook no running sequence uses.
func (s *Service) DeletePlaybook(actor, id string) error {
	d := s.store.Data()
	found := false
	for _, p := range d.Playbooks {
		found = found || p.ID == id
	}
	if !found {
		return NotFound("playbook", id)
	}
	for _, q := range d.Sequences {
		if q.Playbook == id && (q.Status == model.SeqActive || q.Status == model.SeqPaused) {
			return errf(http.StatusConflict, "playbookInUse", "a sequence runs on this playbook: stop or move it first")
		}
	}
	return s.store.Apply(actor, "delete playbook "+id, store.Change{DeletePlaybooks: []string{id}})
}

// TemplateInput is a template's text.
type TemplateInput struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// SaveTemplate stores a template; a changed text needs approval again.
func (s *Service) SaveTemplate(actor, id string, in TemplateInput) (model.Template, error) {
	if !idPattern.MatchString(id) {
		return model.Template{}, invalid("A template's short name may contain only lower-case letters, digits and dashes.")
	}
	t := model.Template{ID: id}
	for _, x := range s.store.Data().Templates {
		if x.ID == id {
			t = x
		}
	}
	subject, body := strings.TrimSpace(in.Subject), strings.TrimSpace(in.Body)+"\n"
	if subject == "" || strings.TrimSpace(body) == "" {
		return t, invalid("a template needs a subject and a body")
	}
	if subject != t.Subject || body != t.Body {
		t.ApprovedBy, t.ApprovedAt = "", ""
	}
	t.Subject, t.Body = subject, body
	return t, s.store.Apply(actor, "save template "+id, store.Change{Templates: []model.Template{t}})
}

// ApproveTemplate marks a template's text approved: its auto steps may
// send unedited fills without the queue.
func (s *Service) ApproveTemplate(actor, id string) (model.Template, error) {
	for _, t := range s.store.Data().Templates {
		if t.ID == id {
			t.ApprovedBy, t.ApprovedAt = actor, s.Today()
			return t, s.store.Apply(actor, "approve template "+id, store.Change{Templates: []model.Template{t}})
		}
	}
	return model.Template{}, NotFound("template", id)
}

// DeleteTemplate removes a template no playbook names.
func (s *Service) DeleteTemplate(actor, id string) error {
	d := s.store.Data()
	for _, p := range d.Playbooks {
		for _, st := range p.Steps {
			if st.Template == id {
				return errf(http.StatusConflict, "templateInUse", "the playbook \"%s\" uses this template", p.Name)
			}
		}
	}
	for _, t := range d.Templates {
		if t.ID == id {
			return s.store.Apply(actor, "delete template "+id, store.Change{DeleteTemplates: []string{id}})
		}
	}
	return NotFound("template", id)
}

// ---- sequences ----

func (s *Service) sequence(d model.Dataset, companyID string) (model.Sequence, bool) {
	for _, q := range d.Sequences {
		if q.CompanyID == companyID {
			return q, true
		}
	}
	return model.Sequence{}, false
}

func (s *Service) advance(companyID string) error {
	if s.V3.Exec == nil {
		return nil
	}
	return s.V3.Exec.Advance(companyID)
}

// StartSequence starts (or starts again) a company's sequence on a playbook.
func (s *Service) StartSequence(actor, companyID, playbookID string) (model.Sequence, error) {
	d := s.store.Data()
	c, err := s.company(d, companyID)
	if err != nil {
		return model.Sequence{}, err
	}
	var pb *model.Playbook
	for i := range d.Playbooks {
		if d.Playbooks[i].ID == playbookID {
			pb = &d.Playbooks[i]
		}
	}
	if pb == nil {
		return model.Sequence{}, NotFound("playbook", playbookID)
	}
	old, has := s.sequence(d, companyID)
	if has && (old.Status == model.SeqActive || old.Status == model.SeqPaused) {
		return old, errf(http.StatusConflict, "sequenceRunning", "%s is already in a sequence: pause, switch or stop it", c.Name)
	}
	q := model.Sequence{CompanyID: companyID, Playbook: playbookID, Round: old.Round + 1, History: old.History}
	q.History = append(q.History, model.SeqEvent{At: s.Today(), Kind: "manual", Reason: "started on " + pb.Name + " by hand", By: actor})
	if has {
		q.Tried, q.Declined, q.Bounced = old.Tried, old.Declined, old.Bounced
	}
	if pb.IsGraph() {
		q.CompanyID, q.Tried, q.Declined, q.Bounced = companyID, nil, old.Declined, old.Bounced
		started, ok := model.StartGraph(model.SeqInput{Today: s.Today(), Playbook: *pb, State: q, Company: c, People: s.View().People})
		if !ok {
			return q, errf(http.StatusConflict, "nobody", "%s has nobody left to work through.", c.Name)
		}
		if err := s.store.Apply(actor, "start a sequence at "+c.Name, store.Change{Sequences: []model.Sequence{started}}); err != nil {
			return started, err
		}
		return started, s.advance(companyID)
	}
	r := model.Advance(model.SeqInput{Today: s.Today(), Playbook: *pb, State: model.Sequence{}, Company: c, People: s.View().People})
	if r.State.PersonID == "" {
		return q, errf(http.StatusConflict, "nobody", "%s has nobody left to work through.", c.Name)
	}
	q.PersonID, q.Step, q.StepSince, q.Status = r.State.PersonID, pb.Steps[0].ID, s.Today(), model.SeqActive
	q.StartedAt, q.RoundSince = s.Today(), s.Today()
	if err := s.store.Apply(actor, "start a sequence at "+c.Name, store.Change{Sequences: []model.Sequence{q}}); err != nil {
		return q, err
	}
	return q, s.advance(companyID)
}

// SetSequencePaused pauses or resumes a company's sequence, with a reason.
func (s *Service) SetSequencePaused(actor, companyID string, paused bool, reason string) (model.Sequence, error) {
	q, ok := s.sequence(s.store.Data(), companyID)
	if !ok {
		return q, NotFound("sequence", companyID)
	}
	reason = strings.TrimSpace(reason)
	switch {
	case paused && q.Status != model.SeqActive:
		return q, errf(http.StatusConflict, "notActive", "The sequence is %s, not running.", words(q.Status))
	case !paused && q.Status != model.SeqPaused:
		return q, errf(http.StatusConflict, "notPaused", "The sequence is %s, not paused.", words(q.Status))
	}
	kind := "resume"
	if paused {
		kind = "pause"
		q.Status, q.StatusReason = model.SeqPaused, reason
	} else {
		q.Status, q.StatusReason = model.SeqActive, ""
	}
	q.History = append(q.History, model.SeqEvent{At: s.Today(), Kind: kind, PersonID: q.PersonID, Reason: reason, By: actor})
	if err := s.store.Apply(actor, kind+" the sequence of "+companyID, store.Change{Sequences: []model.Sequence{q}}); err != nil {
		return q, err
	}
	return q, s.advance(companyID)
}

// SwitchSequence moves a sequence to another person by hand: the one named,
// else the next in the playbook's order. The open drafts to the person
// before are skipped.
func (s *Service) SwitchSequence(actor, companyID, personID, reason string) (model.Sequence, error) {
	d := s.store.Data()
	q, ok := s.sequence(d, companyID)
	if !ok {
		return q, NotFound("sequence", companyID)
	}
	if strings.TrimSpace(reason) == "" {
		return q, invalid("say why you switch: it goes on the company's timeline")
	}
	var pb model.Playbook
	for _, p := range d.Playbooks {
		if p.ID == q.Playbook {
			pb = p
		}
	}
	if len(pb.Steps) == 0 {
		return q, NotFound("playbook", q.Playbook)
	}
	people := s.View().People
	if pb.IsGraph() {
		c, err := s.company(d, companyID)
		if err != nil {
			return q, err
		}
		next, gone, msg := model.GraphSwitch(model.SeqInput{Today: s.Today(), Playbook: pb, State: q, Company: c, People: people},
			personID, strings.TrimSpace(reason), actor)
		if msg != "" {
			return q, errf(http.StatusConflict, "nobody", "%s", msg)
		}
		ch := store.Change{Sequences: []model.Sequence{next}}
		for _, dr := range d.Drafts {
			if dr.CompanyID == companyID && dr.PersonID == gone && dr.Open() {
				dr.Status, dr.DecidedBy, dr.DecidedAt = model.DraftSkipped, actor, s.stamp()
				ch.Drafts = append(ch.Drafts, dr)
			}
		}
		if err := s.store.Apply(actor, "switch the sequence of "+companyID, ch); err != nil {
			return next, err
		}
		return next, s.advance(companyID)
	}
	order := model.SwitchOrder(pb.Roles, people, companyID, q.Tried, q.Declined, q.Bounced, []string{q.PersonID})
	var next *model.PersonView
	for i := range order {
		if personID == "" || order[i].ID == personID {
			next = &order[i]
			break
		}
	}
	if next == nil && personID != "" {
		for i := range people {
			if people[i].ID == personID && people[i].CompanyID == companyID && !people[i].Alumni {
				next = &people[i]
			}
		}
	}
	if next == nil {
		return q, errf(http.StatusConflict, "nobody", "There is nobody else at this company to switch to.")
	}
	if next.ID == q.PersonID {
		return q, invalid("%s is the current person already", next.Name)
	}
	var ch store.Change
	for _, dr := range d.Drafts {
		if dr.CompanyID == companyID && dr.PersonID == q.PersonID && dr.Open() {
			dr.Status, dr.DecidedBy, dr.DecidedAt = model.DraftSkipped, actor, s.stamp()
			ch.Drafts = append(ch.Drafts, dr)
		}
	}
	if q.PersonID != "" && !has(q.Tried, q.PersonID) {
		q.Tried = append(q.Tried, q.PersonID)
	}
	q.PersonID, q.Step, q.StepSince, q.LastSentAt = next.ID, pb.Steps[0].ID, s.Today(), ""
	q.Round++
	q.RoundSince = s.Today()
	if q.Status == model.SeqDone || q.Status == model.SeqStopped {
		q.Status, q.StatusReason = model.SeqActive, ""
	}
	q.History = append(q.History, model.SeqEvent{At: s.Today(), Kind: "switch", Step: q.Step, PersonID: next.ID,
		Reason: "switched by hand to " + next.Name + ": " + strings.TrimSpace(reason), By: actor})
	ch.Sequences = []model.Sequence{q}
	if err := s.store.Apply(actor, "switch the sequence of "+companyID, ch); err != nil {
		return q, err
	}
	return q, s.advance(companyID)
}

func has(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// TaskDone records a sequence's manual step as done (its touch, when the
// step logs one) and moves the sequence on. A graph sequence names the
// person whose task it is; "" is the first one with a task open.
func (s *Service) TaskDone(actor, companyID, personID string) (model.Touch, error) {
	for _, q := range s.View().Sequences {
		if q.CompanyID != companyID {
			continue
		}
		if q.Graph {
			return s.graphTaskDone(actor, q, personID)
		}
		if q.Task == "" {
			return model.Touch{}, errf(http.StatusConflict, "noTask", "this sequence has no LinkedIn task open")
		}
		t, err := s.LogTouch(actor, TouchInput{Kind: string(q.TaskTouch), PersonID: q.PersonID, Note: "Sequence task: " + q.Task})
		if err != nil {
			return t, err
		}
		return t, s.advance(companyID)
	}
	return model.Touch{}, NotFound("sequence", companyID)
}

func (s *Service) graphTaskDone(actor string, q model.SequenceView, personID string) (model.Touch, error) {
	var task *model.SeqTask
	for i := range q.Tasks {
		if personID == "" || q.Tasks[i].PersonID == personID {
			task = &q.Tasks[i]
			break
		}
	}
	if task == nil {
		return model.Touch{}, errf(http.StatusConflict, "noTask", "this sequence has no task open for that person")
	}
	var t model.Touch
	if task.Touch != "" {
		var err error
		t, err = s.LogTouch(actor, TouchInput{Kind: string(task.Touch), PersonID: task.PersonID, Note: "Sequence task: " + task.Label})
		if err != nil {
			return t, err
		}
	}
	st, ok := s.sequence(s.store.Data(), q.CompanyID)
	if !ok {
		return t, NotFound("sequence", q.CompanyID)
	}
	marked, ok := model.MarkTaskDone(st, task.PersonID)
	if !ok {
		return t, errf(http.StatusConflict, "noTask", "the person is no longer in the work")
	}
	marked.History = append(marked.History, model.SeqEvent{At: s.Today(), Kind: "task", Step: task.Step, PersonID: task.PersonID,
		Reason: task.Label + ": done by hand", By: actor})
	if err := s.store.Apply(actor, "sequence task done at "+q.CompanyID, store.Change{Sequences: []model.Sequence{marked}}); err != nil {
		return t, err
	}
	return t, s.advance(q.CompanyID)
}

// Plan is what the sequences will do in the coming days.
func (s *Service) Plan(days int) []model.PlanItem {
	if days < 1 || days > 31 {
		days = 7
	}
	return model.PlanWeek(s.store.Data(), s.Today(), days)
}

// RefreshMailboxes reads the warm-up scores and the mailboxes' health now.
func (s *Service) RefreshMailboxes(ctx context.Context) error {
	if s.V3.Exec == nil {
		return errNoSequences
	}
	if err := s.V3.Exec.RefreshMailboxes(ctx); err != nil {
		return connErr(err)
	}
	return nil
}

// Tick runs the executor once now.
func (s *Service) Tick(ctx context.Context) (sequences.Result, error) {
	if s.V3.Exec == nil {
		return sequences.Result{}, errNoSequences
	}
	return s.V3.Exec.Tick(ctx)
}

// ---- drafts ----

func (s *Service) draft(d model.Dataset, id string) (model.Draft, error) {
	for _, x := range d.Drafts {
		if x.ID == id {
			return x, nil
		}
	}
	return model.Draft{}, NotFound("draft", id)
}

// DraftInput is a draft's editable text; nil leaves a field as it is.
type DraftInput struct {
	Subject  *string `json:"subject,omitempty"`
	Body     *string `json:"body,omitempty"`
	Personal *string `json:"personal,omitempty" jsonschema:"the paragraph written for this person, placed where {{personal}} stands"`
}

func (in DraftInput) apply(x *model.Draft) {
	if in.Subject != nil && strings.TrimSpace(*in.Subject) != x.Subject {
		x.Subject, x.Edited = strings.TrimSpace(*in.Subject), true
	}
	if in.Body != nil && *in.Body != x.Body {
		x.Body, x.Edited = *in.Body, true
	}
	if in.Personal != nil {
		x.Personal = strings.TrimSpace(*in.Personal)
	}
}

// EditDraft changes a waiting draft's text; an edited draft always goes
// through approval.
func (s *Service) EditDraft(actor, id string, in DraftInput) (model.Draft, error) {
	x, err := s.draft(s.store.Data(), id)
	if err != nil {
		return x, err
	}
	if x.Status != model.DraftWaiting {
		return x, errf(http.StatusConflict, "draftDecided", "This draft is already %s.", words(x.Status))
	}
	in.apply(&x)
	return x, s.store.Apply(actor, "edit draft "+x.Subject, store.Change{Drafts: []model.Draft{x}})
}

// SendResult says whether an approved draft went, and why not.
type SendResult struct {
	Draft   model.Draft `json:"draft"`
	Sent    bool        `json:"sent"`
	Waiting string      `json:"waiting,omitempty"`
}

// ApproveDraft approves a draft (with last edits) and sends it now when
// its mailbox's cap allows; otherwise it goes on a later run.
func (s *Service) ApproveDraft(ctx context.Context, actor, id string, in DraftInput) (SendResult, error) {
	if s.V3.Exec == nil {
		return SendResult{}, errNoSequences
	}
	x, err := s.draft(s.store.Data(), id)
	if err != nil {
		return SendResult{Draft: x}, err
	}
	if x.Status != model.DraftWaiting && x.Status != model.DraftFailed {
		return SendResult{Draft: x}, errf(http.StatusConflict, "draftDecided", "This draft is already %s.", words(x.Status))
	}
	if len(x.Missing) > 0 && in.Body == nil {
		if slices.Contains(x.Missing, "sender_name") {
			return SendResult{Draft: x}, invalid("The email has no sender name to sign with. Set it once in Settings → Mail → Sender name, or edit the text of this email.")
		}
		return SendResult{Draft: x}, invalid("fill in %s before sending", strings.Join(x.Missing, ", "))
	}
	in.apply(&x)
	x.Status, x.DecidedBy, x.DecidedAt, x.Error = model.DraftApproved, actor, s.stamp(), ""
	if err := s.store.Apply(actor, "approve "+x.Subject, store.Change{Drafts: []model.Draft{x}}); err != nil {
		return SendResult{Draft: x}, err
	}
	sent, why, err := s.V3.Exec.Send(ctx, id)
	if err != nil {
		return SendResult{Draft: x}, err
	}
	x, _ = s.draft(s.store.Data(), id)
	if x.Status == model.DraftFailed {
		return SendResult{Draft: x}, errf(http.StatusBadGateway, "sendFailed", "%s", x.Error)
	}
	return SendResult{Draft: x, Sent: sent, Waiting: why}, nil
}

// SkipDraft drops a draft; the sequence moves past its step.
func (s *Service) SkipDraft(actor, id string) (model.Draft, error) {
	x, err := s.draft(s.store.Data(), id)
	if err != nil {
		return x, err
	}
	if !x.Open() && x.Status != model.DraftFailed {
		return x, errf(http.StatusConflict, "draftDecided", "This draft is already %s.", words(x.Status))
	}
	x.Status, x.DecidedBy, x.DecidedAt = model.DraftSkipped, actor, s.stamp()
	if err := s.store.Apply(actor, "skip "+x.Subject, store.Change{Drafts: []model.Draft{x}}); err != nil {
		return x, err
	}
	return x, s.advance(x.CompanyID)
}

// Drafts lists drafts by status ("" the open ones), newest first.
func (s *Service) Drafts(status string) []model.Draft {
	out := []model.Draft{}
	for _, x := range s.View().Drafts {
		if (status == "" && x.Open()) || x.Status == status || status == "all" {
			out = append(out, x)
		}
	}
	return out
}

// ---- Pipedrive webhooks ----

// pdHook is a Pipedrive webhook: v2 (meta.entity, data, previous) or v1
// (meta.object, current, previous).
type pdHook struct {
	Meta struct {
		Action string `json:"action"`
		Entity string `json:"entity"`
		Object string `json:"object"`
		ID     any    `json:"entity_id"`
	} `json:"meta"`
	Data     *pdDeal `json:"data"`
	Current  *pdDeal `json:"current"`
	Previous *pdDeal `json:"previous"`
}

type pdDeal struct {
	ID         int64  `json:"id"`
	StageID    int64  `json:"stage_id"`
	PipelineID int64  `json:"pipeline_id"`
	Status     string `json:"status"`
}

// PipedriveWebhook learns a deal's stage change from Pipedrive: the deal of
// a company handed over gets its pipeline, stage and status, and the
// pipeline report is read again. Other deals and events are ignored.
func (s *Service) PipedriveWebhook(raw []byte) (bool, error) {
	var h pdHook
	if err := json.Unmarshal(raw, &h); err != nil {
		return false, invalid("the webhook body is not Pipedrive's JSON")
	}
	entity := h.Meta.Entity
	if entity == "" {
		entity = h.Meta.Object
	}
	cur := h.Data
	if cur == nil {
		cur = h.Current
	}
	if entity != "deal" || cur == nil {
		return false, nil
	}
	if cur.ID == 0 {
		if id, err := strconv.ParseInt(fmt.Sprint(h.Meta.ID), 10, 64); err == nil {
			cur.ID = id
		}
	}
	d := s.store.Data()
	for _, c := range d.Companies {
		if c.Pipedrive == nil || c.Pipedrive.DealID != cur.ID {
			continue
		}
		link := *c.Pipedrive
		changed := link.StageID != cur.StageID || link.Status != cur.Status || link.PipelineID != cur.PipelineID
		if !changed {
			return false, nil
		}
		if link.StageID != cur.StageID || (h.Previous != nil && h.Previous.StageID != cur.StageID) {
			link.StageChangedAt = s.stamp()
		}
		link.StageID, link.Status, link.PipelineID = cur.StageID, cur.Status, cur.PipelineID
		c.Pipedrive = &link
		s.reportMu.Lock()
		s.report = nil
		s.reportMu.Unlock()
		return true, s.store.Apply("pipedrive", fmt.Sprintf("%s: deal at stage %d (%s)", c.Name, cur.StageID, cur.Status), store.Change{Companies: []model.Company{c}})
	}
	return false, nil
}

// ---- the local demo ----

// FakeReply drops an answer to a sent draft into the fake mail world and
// runs the executor: a demo of reply detection. Refused unless the dev
// fakes are on.
func (s *Service) FakeReply(ctx context.Context, draftID, kind, text string) (sequences.Result, error) {
	if s.V3.FakeHub == nil {
		return sequences.Result{}, errf(http.StatusNotFound, "unknownRoute", "This address does not lead anywhere.")
	}
	d := s.store.Data()
	x, err := s.draft(d, draftID)
	if err != nil {
		return sequences.Result{}, err
	}
	m, err := s.mailbox(d, x.MailboxID)
	if err != nil || x.Status != model.DraftSent {
		return sequences.Result{}, invalid("only a sent draft can be answered")
	}
	in := connectors.Incoming{ThreadID: x.ThreadID, From: x.To, Subject: "Re: " + x.Subject, Snippet: text}
	switch kind {
	case model.ReplyBounce:
		in.From, in.Subject = "Mail Delivery Subsystem <mailer-daemon@googlemail.com>", "Delivery Status Notification (Failure)"
	case model.ReplyOutOfOffice:
		in.Subject, in.AutoSubmitted = "Automatic reply: "+x.Subject, "auto-replied"
	}
	s.V3.FakeHub.Deliver(m.Email, in)
	return s.Tick(ctx)
}

func orEmptyStrings(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}
