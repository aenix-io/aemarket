package service

import (
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// v4: tenders, the person a signal names, events of others, and the
// integrators a company bought through. Design: docs/design/signals-v4.md.

// ---- signals: tenders and the person named ----

// fillTender copies a tender's particulars; a deadline is a day.
func fillTender(x *model.Signal, in SignalInput) error {
	x.Deadline, x.Buyer, x.Platform = strings.TrimSpace(in.Deadline), strings.TrimSpace(in.Buyer), strings.TrimSpace(in.Platform)
	x.NoticeID, x.Value, x.Lots = strings.TrimSpace(in.NoticeID), strings.TrimSpace(in.Value), strings.TrimSpace(in.Lots)
	if x.Deadline != "" {
		if _, ok := model.Day(x.Deadline); !ok {
			return invalid("The deadline is not a date. Pick it again.")
		}
		x.Deadline = x.Deadline[:10]
	}
	return nil
}

// linkPersonByName links a signal naming a person by name to the one
// tracked person that name stands for.
func linkPersonByName(d model.Dataset, x *model.Signal) {
	if x.PersonID != "" || x.PersonName == "" {
		return
	}
	if p, ok := model.MatchPerson(d.People, x.CompanyID, x.PersonName); ok {
		x.PersonID, x.PersonName = p.ID, ""
	}
}

// sameTender reports one tender recorded twice: the same notice on the same
// platform.
func sameTender(h, x model.Signal) bool {
	return x.NoticeID != "" && strings.EqualFold(h.NoticeID, x.NoticeID) && strings.EqualFold(h.Platform, x.Platform)
}

func (s *Service) signal(d model.Dataset, id string) (model.Signal, error) {
	for _, x := range d.Signals {
		if x.ID == id {
			return x, nil
		}
	}
	return model.Signal{}, NotFound("signal", id)
}

// LinkSignalPerson ties a signal to a tracked person; a signal without a
// company takes the person's.
func (s *Service) LinkSignalPerson(actor, id, personID string) (model.Signal, error) {
	d := s.store.Data()
	x, err := s.signal(d, id)
	if err != nil {
		return x, err
	}
	p, err := s.person(d, personID)
	if err != nil {
		return x, err
	}
	x.PersonID, x.PersonName = p.ID, ""
	if x.CompanyID == "" {
		x.CompanyID = p.CompanyID
	}
	return x, s.store.Apply(actor, "link signal "+x.Title+" to "+p.Name, store.Change{Signals: []model.Signal{x}})
}

// TenderBuyerResult is the company a tender's buyer became and the tender
// linked to it.
type TenderBuyerResult struct {
	Company model.Company `json:"company"`
	Signal  model.Signal  `json:"signal"`
	Created bool          `json:"created"`
}

// AddTenderBuyer makes a tender's buyer a tracked company (Dream 100, tier
// 2, in the platform's country when known) and links the tender to it; a
// company of that name already on record is linked instead.
func (s *Service) AddTenderBuyer(actor, id string) (TenderBuyerResult, error) {
	d := s.store.Data()
	x, err := s.signal(d, id)
	if err != nil {
		return TenderBuyerResult{}, err
	}
	if x.CompanyID != "" {
		return TenderBuyerResult{}, errf(http.StatusConflict, "linked", "the signal is already about a company")
	}
	if x.Buyer == "" {
		return TenderBuyerResult{}, invalid("the signal names no buyer")
	}
	res := TenderBuyerResult{}
	for _, c := range d.Companies {
		if model.NameKey(c.Name) == model.NameKey(x.Buyer) {
			res.Company = c
		}
	}
	ch := store.Change{}
	if res.Company.ID == "" {
		res.Created = true
		res.Company = model.Company{ID: newID(s.Now()), Name: x.Buyer, Segment: model.SegmentDream100, Tier: 2,
			Country: model.PlatformCountry(x.Platform), Source: x.URL, CreatedAt: s.stamp(), CreatedBy: actor}
		ch.Companies = []model.Company{res.Company}
	}
	x.CompanyID = res.Company.ID
	res.Signal = x
	ch.Signals = []model.Signal{x}
	return res, s.store.Apply(actor, "add tender buyer "+x.Buyer, ch)
}

// ---- events ----

// EventInput is an event to add: one of ours, or one of others we care
// about.
type EventInput struct {
	Name        string   `json:"name"`
	Date        string   `json:"date" jsonschema:"YYYY-MM-DD"`
	EndDate     string   `json:"end_date,omitempty"`
	Location    string   `json:"location,omitempty"`
	URL         string   `json:"url,omitempty"`
	Topics      []string `json:"topics,omitempty"`
	Notes       string   `json:"notes,omitempty" jsonschema:"free text, including what each company or person of ours does there"`
	Kind        string   `json:"kind,omitempty" jsonschema:"ours (default), conference, exhibition, meetup or webinar"`
	Role        string   `json:"role,omitempty" jsonschema:"our role: organising, speaking, exhibiting, attending or considering"`
	CFPDeadline string   `json:"cfp_deadline,omitempty" jsonschema:"the call for papers closes, YYYY-MM-DD"`
	CFPURL      string   `json:"cfp_url,omitempty"`
	Region      string   `json:"region,omitempty" jsonschema:"na, eu, me or other"`
	Cost        string   `json:"cost,omitempty" jsonschema:"free text: tickets, booth, travel"`
	CompanyIDs  []string `json:"company_ids,omitempty" jsonschema:"companies of our list that speak, exhibit or attend"`
	PersonIDs   []string `json:"person_ids,omitempty" jsonschema:"people of our list who speak, exhibit or attend"`
}

// EventPatch is an event's editable fields; nil leaves a field as it is,
// "" clears it, and a list given replaces the one on record.
type EventPatch struct {
	Name        *string   `json:"name,omitempty"`
	Date        *string   `json:"date,omitempty" jsonschema:"YYYY-MM-DD"`
	EndDate     *string   `json:"end_date,omitempty"`
	Location    *string   `json:"location,omitempty"`
	URL         *string   `json:"url,omitempty"`
	Topics      *[]string `json:"topics,omitempty"`
	Notes       *string   `json:"notes,omitempty"`
	Kind        *string   `json:"kind,omitempty" jsonschema:"ours, conference, exhibition, meetup or webinar"`
	Role        *string   `json:"role,omitempty" jsonschema:"organising, speaking, exhibiting, attending or considering"`
	CFPDeadline *string   `json:"cfp_deadline,omitempty" jsonschema:"YYYY-MM-DD"`
	CFPURL      *string   `json:"cfp_url,omitempty"`
	Region      *string   `json:"region,omitempty" jsonschema:"na, eu, me or other"`
	Cost        *string   `json:"cost,omitempty"`
	CompanyIDs  *[]string `json:"company_ids,omitempty"`
	PersonIDs   *[]string `json:"person_ids,omitempty"`
}

func (in EventInput) patch() EventPatch {
	return EventPatch{Name: &in.Name, Date: &in.Date, EndDate: &in.EndDate, Location: &in.Location, URL: &in.URL, Topics: &in.Topics,
		Notes: &in.Notes, Kind: &in.Kind, Role: &in.Role, CFPDeadline: &in.CFPDeadline, CFPURL: &in.CFPURL, Region: &in.Region,
		Cost: &in.Cost, CompanyIDs: &in.CompanyIDs, PersonIDs: &in.PersonIDs}
}

func (in EventPatch) apply(e *model.Event, d model.Dataset) error {
	for _, f := range []struct {
		dst *string
		v   *string
	}{
		{&e.Name, in.Name}, {&e.Date, in.Date}, {&e.EndDate, in.EndDate}, {&e.Location, in.Location}, {&e.URL, in.URL},
		{&e.Notes, in.Notes}, {&e.Kind, in.Kind}, {&e.Role, in.Role}, {&e.CFPDeadline, in.CFPDeadline}, {&e.CFPURL, in.CFPURL},
		{&e.Region, in.Region}, {&e.Cost, in.Cost},
	} {
		if f.v != nil {
			*f.dst = strings.TrimSpace(*f.v)
		}
	}
	if in.Topics != nil {
		e.Topics = *in.Topics
	}
	if in.CompanyIDs != nil {
		e.CompanyIDs = *in.CompanyIDs
	}
	if in.PersonIDs != nil {
		e.PersonIDs = *in.PersonIDs
	}
	if e.Kind == model.EventOurs {
		e.Kind = ""
	}
	return checkEvent(*e, d)
}

func checkEvent(e model.Event, d model.Dataset) error {
	switch {
	case e.Name == "":
		return invalid("an event needs a name")
	case !isDay(e.Date):
		return invalid("The event date is not a date. Pick it again.")
	case e.EndDate != "" && !isDay(e.EndDate):
		return invalid("The end date is not a date. Pick it again.")
	case e.CFPDeadline != "" && !isDay(e.CFPDeadline):
		return invalid("The deadline of the call for papers is not a date. Pick it again.")
	case !oneOf(e.EffectiveKind(), model.EventKinds):
		return invalid("unknown kind \"%s\" (%s)", e.Kind, strings.Join(model.EventKinds, ", "))
	case e.Role != "" && !oneOf(e.Role, model.EventRoles):
		return invalid("unknown role \"%s\" (%s)", e.Role, strings.Join(model.EventRoles, ", "))
	case e.Region != "" && !oneOf(e.Region, model.EventRegions):
		return invalid("unknown region \"%s\" (%s)", e.Region, strings.Join(model.EventRegions, ", "))
	}
	return knownIDs(d, e.CompanyIDs, e.PersonIDs)
}

func isDay(s string) bool {
	_, ok := model.Day(s)
	return ok && len(s) == 10
}

func oneOf(s string, list []string) bool { return slices.Contains(list, s) }

// knownIDs refuses an id that is not a tracked company or person.
func knownIDs(d model.Dataset, companyIDs, personIDs []string) error {
	companies, people := map[string]bool{}, map[string]bool{}
	for _, c := range d.Companies {
		companies[c.ID] = true
	}
	for _, p := range d.People {
		people[p.ID] = true
	}
	for _, id := range companyIDs {
		if !companies[id] {
			return NotFound("company", id)
		}
	}
	for _, id := range personIDs {
		if !people[id] {
			return NotFound("person", id)
		}
	}
	return nil
}

// EventFilter narrows the list of events: those not over before From, of a
// kind and in a region ("" any).
type EventFilter struct {
	From   string `json:"from,omitempty" jsonschema:"YYYY-MM-DD: events not over before this day; all when empty"`
	Kind   string `json:"kind,omitempty" jsonschema:"ours, conference, exhibition, meetup or webinar"`
	Region string `json:"region,omitempty" jsonschema:"na, eu, me or other"`
}

// Events lists the events, the earliest first.
func (s *Service) Events(f EventFilter) ([]model.Event, error) {
	if f.From != "" && !isDay(f.From) {
		return nil, invalid("The start date is not a date. Pick it again.")
	}
	out := []model.Event{}
	for _, e := range s.store.Data().Events {
		end := e.EndDate
		if end == "" {
			end = e.Date
		}
		if (f.From != "" && end < f.From) || (f.Kind != "" && e.EffectiveKind() != f.Kind) || (f.Region != "" && e.Region != f.Region) {
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

// ---- integrators a company bought through ----

// checkIntegrators cleans a company's integrator links: a tracked
// integrator's name is its record's, a name alone is matched to a tracked
// integrator, and a link names something.
func checkIntegrators(d model.Dataset, c *model.Company) error {
	for i := range c.Integrators {
		l := &c.Integrators[i]
		l.CompanyID, l.Name, l.What = strings.TrimSpace(l.CompanyID), strings.TrimSpace(l.Name), strings.TrimSpace(l.What)
		l.URL, l.At = strings.TrimSpace(l.URL), strings.TrimSpace(l.At)
		switch {
		case l.CompanyID == c.ID && c.ID != "":
			return invalid("a company does not buy through itself")
		case l.CompanyID != "":
			ic, ok := findCompany(d, l.CompanyID)
			if !ok {
				return NotFound("company", l.CompanyID)
			}
			l.Name = ic.Name
		case l.Name == "":
			return invalid("Choose the integrator.")
		default:
			if ic, ok := model.FindIntegrator(d.Companies, l.Name); ok && ic.ID != c.ID {
				l.CompanyID, l.Name = ic.ID, ic.Name
			}
		}
	}
	return nil
}

func findCompany(d model.Dataset, id string) (model.Company, bool) {
	for _, c := range d.Companies {
		if c.ID == id {
			return c, true
		}
	}
	return model.Company{}, false
}

// IntegratorLinkInput is one integrator a company bought through.
type IntegratorLinkInput struct {
	CompanyID           string `json:"company_id" jsonschema:"the company that bought"`
	IntegratorCompanyID string `json:"integrator_company_id,omitempty" jsonschema:"the integrator, when tracked; else give name"`
	Name                string `json:"name,omitempty" jsonschema:"the integrator's name; matched to a tracked integrator when one has it"`
	What                string `json:"what,omitempty" jsonschema:"what was delivered, e.g. OpenShift rollout 2024"`
	URL                 string `json:"url,omitempty" jsonschema:"the source"`
	At                  string `json:"at,omitempty" jsonschema:"when: YYYY-MM-DD, YYYY-MM or YYYY"`
}

// IntegratorLinksResult says what happened to each link of a batch.
type IntegratorLinksResult struct {
	Added   []string `json:"added"`   // "<company> ← <integrator>"
	Skipped []string `json:"skipped"` // "<company> ← <integrator>: <why>"
}

// AddIntegratorLinks records integrators companies bought through, in one
// commit; a link already on record (the same integrator and what) and an
// invalid one are skipped with the reason.
func (s *Service) AddIntegratorLinks(actor string, links []IntegratorLinkInput) (IntegratorLinksResult, error) {
	d := s.store.Data()
	res := IntegratorLinksResult{Added: []string{}, Skipped: []string{}}
	changed := map[string]*model.Company{}
	var order []string
	for _, in := range links {
		label := in.CompanyID + " ← " + firstOf(in.Name, in.IntegratorCompanyID)
		c, ok := changed[in.CompanyID]
		if !ok {
			co, found := findCompany(d, in.CompanyID)
			if !found {
				res.Skipped = append(res.Skipped, label+": no such company")
				continue
			}
			c = &co
		}
		label = c.Name + " ← " + firstOf(in.Name, in.IntegratorCompanyID)
		l := model.IntegratorLink{CompanyID: in.IntegratorCompanyID, Name: in.Name, What: in.What, URL: in.URL, At: in.At}
		probe := model.Company{ID: c.ID, Integrators: []model.IntegratorLink{l}}
		if err := checkIntegrators(d, &probe); err != nil {
			res.Skipped = append(res.Skipped, fmt.Sprintf("%s: %v", label, err))
			continue
		}
		l = probe.Integrators[0]
		if hasLink(c.Integrators, l) {
			res.Skipped = append(res.Skipped, label+": already on record")
			continue
		}
		c.Integrators = append(c.Integrators, l)
		if !ok {
			changed[c.ID] = c
			order = append(order, c.ID)
		}
		res.Added = append(res.Added, c.Name+" ← "+l.Name)
	}
	if len(res.Added) == 0 {
		return res, nil
	}
	ch := store.Change{}
	for _, id := range order {
		ch.Companies = append(ch.Companies, *changed[id])
	}
	return res, s.store.Apply(actor, fmt.Sprintf("record %d integrator link(s)", len(res.Added)), ch)
}

func hasLink(have []model.IntegratorLink, l model.IntegratorLink) bool {
	for _, h := range have {
		same := (l.CompanyID != "" && h.CompanyID == l.CompanyID) || (l.CompanyID == "" && model.NameKey(h.Name) == model.NameKey(l.Name))
		if same && strings.EqualFold(h.What, l.What) {
			return true
		}
	}
	return false
}

func firstOf(xs ...string) string {
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			return x
		}
	}
	return ""
}
