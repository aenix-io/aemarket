package sales

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The CRM's lists of companies (accounts) and people (contacts): one row per
// record with what the tables show and filter by, derived from the dataset
// on read. Design: docs/design/crm.md, "Account-based", and crm-ux.md 4.

// AccountRow is a company as the CRM's Companies table shows it.
type AccountRow struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Domain      string         `json:"domain,omitempty"`
	LinkedIn    string         `json:"linkedin,omitempty"`
	Segment     Segment        `json:"segment"`
	Tier        int            `json:"tier,omitempty"`
	Owner       string         `json:"owner,omitempty"`
	Tags        []string       `json:"tags"`
	Industry    string         `json:"industry,omitempty"`
	Country     string         `json:"country,omitempty"`
	Employees   int            `json:"employees,omitempty"`
	RevenueUSD  int64          `json:"revenue_usd,omitempty"`
	Source      string         `json:"source,omitempty"`
	Parked      bool           `json:"parked,omitempty"`
	Fields      map[string]any `json:"fields,omitempty"`
	PipedriveID int            `json:"pipedrive_id,omitempty"`
	CreatedAt   string         `json:"created_at,omitempty"`
	// People counts the company's current people; Alumni those who left.
	People int `json:"people"`
	Alumni int `json:"alumni"`
	// OpenDeals and OpenAmount (in the report currency) are its open deals;
	// Leads its unqualified ones; WonAmount what it bought.
	OpenDeals  int     `json:"open_deals"`
	OpenAmount float64 `json:"open_amount"`
	Leads      int     `json:"leads"`
	WonDeals   int     `json:"won_deals"`
	WonAmount  float64 `json:"won_amount"`
	// LastActivity is the newest touch, done activity, note or mail on the
	// company, its people or its deals (a day or a moment).
	LastActivity string `json:"last_activity,omitempty"`
	// NextTask is the earliest open activity's due day; NextTaskSubject its subject.
	NextTask        string `json:"next_task,omitempty"`
	NextTaskSubject string `json:"next_task_subject,omitempty"`
}

// ConsentState is where a person stands for campaign mail.
type ConsentState string

// The consent states, from the person's consent and the suppression list.
const (
	ConsentMarketing    ConsentState = "marketing"    // agreed to marketing mail
	ConsentGiven        ConsentState = "given"        // a consent on record without marketing
	ConsentNone         ConsentState = "none"         // nothing on record
	ConsentUnsubscribed ConsentState = "unsubscribed" // the address is suppressed: unsubscribed
	ConsentBounced      ConsentState = "bounced"      // suppressed: a hard bounce
	ConsentComplained   ConsentState = "complained"   // suppressed: a complaint
	ConsentSuppressed   ConsentState = "suppressed"   // suppressed by hand
)

// ContactRow is a person as the CRM's People table shows them.
type ContactRow struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	CompanyID   string         `json:"company_id,omitempty"`
	CompanyName string         `json:"company_name,omitempty"`
	Employer    string         `json:"employer,omitempty"`
	Role        Role           `json:"role,omitempty"`
	Seniority   Seniority      `json:"seniority,omitempty"`
	OwnSegment  Segment        `json:"own_segment,omitempty"`
	Segment     Segment        `json:"segment"` // effective: their own, else the company's, else other
	Tier        int            `json:"tier,omitempty"`
	Owner       string         `json:"owner,omitempty"`
	Tags        []string       `json:"tags"`
	Email       string         `json:"email,omitempty"`
	Phone       string         `json:"phone,omitempty"`
	LinkedIn    string         `json:"linkedin,omitempty"`
	Location    string         `json:"location,omitempty"`
	Source      string         `json:"source,omitempty"`
	Alumni      bool           `json:"alumni,omitempty"`
	Excluded    bool           `json:"excluded,omitempty"`
	Fields      map[string]any `json:"fields,omitempty"`
	PipedriveID int            `json:"pipedrive_id,omitempty"`
	CreatedAt   string         `json:"created_at,omitempty"`
	// Stage is the outreach stage their touches reach.
	Stage        PersonStage  `json:"stage"`
	OpenDeals    int          `json:"open_deals"`
	LastActivity string       `json:"last_activity,omitempty"`
	Consent      ConsentState `json:"consent"`
}

// newer keeps the later of two moments written as days or RFC 3339 times.
func newer(a, b string) string {
	if dayKey(b) > dayKey(a) || (dayKey(b) == dayKey(a) && b > a) {
		return b
	}
	return a
}

// ConsentOf is a person's consent state: a suppression of their address
// first, then their recorded consent.
func ConsentOf(p Person, suppressed map[string]Suppression) ConsentState {
	if e, ok := NormalizeEmail(p.Email); ok {
		if s, ok := suppressed[e]; ok {
			switch s.Reason {
			case SuppressUnsubscribed:
				return ConsentUnsubscribed
			case SuppressHardBounce:
				return ConsentBounced
			case SuppressComplaint:
				return ConsentComplained
			}
			return ConsentSuppressed
		}
	}
	switch {
	case p.Consent == nil:
		return ConsentNone
	case p.Consent.Marketing:
		return ConsentMarketing
	}
	return ConsentGiven
}

// SuppressionIndex maps each suppressed address to its active
// suppression; lifted entries are history and suppress nothing.
func SuppressionIndex(xs []Suppression) map[string]Suppression {
	out := make(map[string]Suppression, len(xs))
	for _, s := range xs {
		if !s.Active() {
			continue
		}
		if e, ok := NormalizeEmail(s.Email); ok {
			out[e] = s
		}
	}
	return out
}

// lastIndex holds the newest dated thing on each company and person: touches,
// done activities, notes, mail threads.
type lastIndex struct {
	company map[string]string
	person  map[string]string
}

func buildLastIndex(d Dataset) lastIndex {
	ix := lastIndex{company: map[string]string{}, person: map[string]string{}}
	dealCompany := map[string]string{}
	for _, x := range d.CRM.Deals {
		dealCompany[x.ID] = x.CompanyID
	}
	mark := func(companyID, dealID string, people []string, at string) {
		if at == "" {
			return
		}
		if companyID == "" && dealID != "" {
			companyID = dealCompany[dealID]
		}
		if companyID != "" {
			ix.company[companyID] = newer(ix.company[companyID], at)
		}
		for _, p := range people {
			ix.person[p] = newer(ix.person[p], at)
		}
	}
	for _, t := range d.Touches {
		var ps []string
		if t.PersonID != "" {
			ps = []string{t.PersonID}
		}
		mark(t.CompanyID, "", ps, t.At)
	}
	for _, a := range d.CRM.Activities {
		if a.Done {
			mark(a.CompanyID, a.DealID, a.PersonIDs, ActivityAt(a))
		}
	}
	for _, n := range d.CRM.Notes {
		mark(n.CompanyID, n.DealID, n.PersonIDs, n.At)
	}
	for _, m := range d.CRM.Mail {
		mark(m.CompanyID, m.DealID, m.PersonIDs, m.At)
	}
	return ix
}

// AccountRows lists every company with what the CRM derives about it,
// sorted by name. Pure.
func AccountRows(d Dataset) []AccountRow {
	st := d.Settings.Normalized()
	last := buildLastIndex(d)
	rows := make([]AccountRow, 0, len(d.Companies))
	at := map[string]int{}
	for _, c := range d.Companies {
		at[c.ID] = len(rows)
		rows = append(rows, AccountRow{ID: c.ID, Name: c.Name, Domain: c.Domain, LinkedIn: c.LinkedIn, Segment: c.Segment, Tier: c.Tier,
			Owner: c.Owner, Tags: orEmpty(c.Tags), Industry: c.Industry, Country: c.Country, Employees: c.Employees, RevenueUSD: c.RevenueUSD,
			Source: c.Source, Parked: c.Parked, Fields: c.Fields, PipedriveID: c.PipedriveID, CreatedAt: c.CreatedAt,
			LastActivity: last.company[c.ID]})
	}
	for _, p := range d.People {
		if i, ok := at[p.CompanyID]; ok && p.CompanyID != "" {
			if p.Alumni {
				rows[i].Alumni++
			} else {
				rows[i].People++
			}
		}
		for _, h := range p.History {
			if i, ok := at[h.CompanyID]; ok && h.CompanyID != "" && h.CompanyID != p.CompanyID {
				rows[i].Alumni++
			}
		}
	}
	for _, x := range d.CRM.Deals {
		i, ok := at[x.CompanyID]
		if !ok || x.CompanyID == "" {
			continue
		}
		amount, _ := ToReport(x.Amount, x.Currency, st)
		switch x.Status {
		case DealOpen:
			rows[i].OpenDeals++
			rows[i].OpenAmount = round2(rows[i].OpenAmount + amount)
		case DealLead:
			rows[i].Leads++
		case DealWon:
			rows[i].WonDeals++
			rows[i].WonAmount = round2(rows[i].WonAmount + amount)
		}
	}
	dealCompany := map[string]string{}
	for _, x := range d.CRM.Deals {
		dealCompany[x.ID] = x.CompanyID
	}
	for _, a := range d.CRM.Activities {
		if a.Done || a.Due == "" {
			continue
		}
		cid := a.CompanyID
		if cid == "" {
			cid = dealCompany[a.DealID]
		}
		if i, ok := at[cid]; ok && cid != "" && (rows[i].NextTask == "" || a.Due < rows[i].NextTask) {
			rows[i].NextTask, rows[i].NextTaskSubject = a.Due, a.Subject
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return lessName(rows[i].Name, rows[j].Name) })
	return rows
}

// ContactRows lists every person, the excluded ones marked, with what the
// CRM derives about them, sorted by name. Pure.
func ContactRows(d Dataset, now time.Time) []ContactRow {
	st := d.Settings.Normalized()
	last := buildLastIndex(d)
	companies := map[string]*Company{}
	for i := range d.Companies {
		companies[d.Companies[i].ID] = &d.Companies[i]
	}
	touches := append([]Touch(nil), d.Touches...)
	sort.SliceStable(touches, func(i, j int) bool {
		a, b := dayKey(touches[i].At), dayKey(touches[j].At)
		if a != b {
			return a < b
		}
		return touches[i].ID < touches[j].ID
	})
	byPerson := map[string][]Touch{}
	for _, t := range touches {
		if t.PersonID != "" {
			byPerson[t.PersonID] = append(byPerson[t.PersonID], t)
		}
	}
	open := map[string]int{}
	for _, x := range d.CRM.Deals {
		if x.Status == DealOpen {
			for _, p := range x.PersonIDs {
				open[p]++
			}
		}
	}
	supp := SuppressionIndex(d.CRM.Suppressions)
	rows := make([]ContactRow, 0, len(d.People))
	for _, p := range d.People {
		pv := derivePerson(p, byPerson[p.ID], st, now)
		r := ContactRow{ID: p.ID, Name: p.Name, Title: p.Title, CompanyID: p.CompanyID, Employer: p.Employer, Role: p.Role,
			Seniority: p.Seniority, OwnSegment: p.Segment, Segment: p.Segment, Tier: p.Tier, Owner: p.Owner, Tags: orEmpty(p.Tags),
			Email: p.Email, Phone: p.Phone, LinkedIn: p.LinkedIn, Location: p.Location, Source: p.Source, Alumni: p.Alumni,
			Excluded: p.Excluded != nil, Fields: p.Fields, PipedriveID: p.PipedriveID, CreatedAt: p.CreatedAt, Stage: pv.Stage,
			OpenDeals: open[p.ID], LastActivity: last.person[p.ID], Consent: ConsentOf(p, supp)}
		if co := companies[p.CompanyID]; co != nil {
			r.CompanyName = co.Name
			if r.Segment == "" {
				r.Segment = co.Segment
			}
		}
		if r.Segment == "" {
			r.Segment = SegmentOther
		}
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool { return lessName(rows[i].Name, rows[j].Name) })
	return rows
}

// ListFilter is what the CRM's lists filter by; every part that is set
// must hold. Lists inside a part are "any of".
type ListFilter struct {
	// Query matches the name, domain, email, title or company name.
	Query      string
	Segments   []string
	Tiers      []int // 0 is "no tier"
	Owners     []string
	Countries  []string
	Industries []string
	Tags       []string
	// OpenDeal: true only records with an open deal, false only without.
	OpenDeal *bool
	// Fields: a custom field's key to the values any of which it holds.
	Fields map[string][]string
	// ActiveSince keeps records active on or after the day;
	// InactiveSince those with no activity since the day.
	ActiveSince   string
	InactiveSince string
	// People only.
	CompanyID string
	NoCompany bool
	Roles     []string
	Stages    []string
	Consents  []string
	Alumni    *bool
	Excluded  *bool
}

// fieldHas reports whether a custom field's value is any of the values:
// a select's value, one of a multiselect's, or a text equal ignoring case;
// the value "" stands for empty.
func fieldHas(v any, want []string) bool {
	vals := []string{}
	switch x := v.(type) {
	case nil:
	case string:
		if x != "" {
			vals = append(vals, x)
		}
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok && s != "" {
				vals = append(vals, s)
			}
		}
	case []string:
		vals = append(vals, x...)
	case bool:
		vals = append(vals, strconv.FormatBool(x))
	case int:
		vals = append(vals, strconv.Itoa(x))
	case float64:
		vals = append(vals, strconv.FormatFloat(x, 'f', -1, 64))
	default:
		return false
	}
	for _, w := range want {
		if w == "" && len(vals) == 0 {
			return true
		}
		for _, s := range vals {
			if strings.EqualFold(s, w) {
				return true
			}
		}
	}
	return false
}

func anyFold(list []string, v string) bool {
	if len(list) == 0 {
		return true
	}
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}

func anyTag(want, have []string) bool {
	if len(want) == 0 {
		return true
	}
	for _, w := range want {
		for _, h := range have {
			if strings.EqualFold(w, h) {
				return true
			}
		}
	}
	return false
}

func (f ListFilter) common(name string, texts []string, segment Segment, tier int, owner string, tags []string, fields map[string]any, open int, last string) bool {
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		hit := strings.Contains(strings.ToLower(name), q)
		for _, t := range texts {
			hit = hit || (t != "" && strings.Contains(strings.ToLower(t), q))
		}
		if !hit {
			return false
		}
	}
	if !anyFold(f.Segments, string(segment)) || !anyFold(f.Owners, owner) || !anyTag(f.Tags, tags) {
		return false
	}
	if len(f.Tiers) > 0 && !slices.Contains(f.Tiers, tier) {
		return false
	}
	if f.OpenDeal != nil && *f.OpenDeal != (open > 0) {
		return false
	}
	for k, want := range f.Fields {
		if len(want) > 0 && !fieldHas(fields[k], want) {
			return false
		}
	}
	if f.ActiveSince != "" && (last == "" || dayKey(last) < f.ActiveSince) {
		return false
	}
	if f.InactiveSince != "" && last != "" && dayKey(last) >= f.InactiveSince {
		return false
	}
	return true
}

// MatchAccount reports whether a company row passes the filter.
func (f ListFilter) MatchAccount(r AccountRow) bool {
	if !anyFold(f.Countries, r.Country) || !anyFold(f.Industries, r.Industry) {
		return false
	}
	return f.common(r.Name, []string{r.Domain}, r.Segment, r.Tier, r.Owner, r.Tags, r.Fields, r.OpenDeals, r.LastActivity)
}

// MatchContact reports whether a person row passes the filter.
func (f ListFilter) MatchContact(r ContactRow) bool {
	switch {
	case f.CompanyID != "" && r.CompanyID != f.CompanyID,
		f.NoCompany && r.CompanyID != "",
		!anyFold(f.Roles, string(r.Role)),
		!anyFold(f.Stages, string(r.Stage)),
		!anyFold(f.Consents, string(r.Consent)),
		f.Alumni != nil && *f.Alumni != r.Alumni,
		f.Excluded != nil && *f.Excluded != r.Excluded:
		return false
	}
	if len(f.Countries) > 0 {
		hit := false
		for _, c := range f.Countries {
			hit = hit || (c != "" && strings.Contains(strings.ToLower(r.Location), strings.ToLower(c)))
		}
		if !hit {
			return false
		}
	}
	return f.common(r.Name, []string{r.Email, r.Title, r.CompanyName, r.Employer}, r.Segment, r.Tier, r.Owner, r.Tags, r.Fields, r.OpenDeals, r.LastActivity)
}

// SortKey names a list's sort: a column and the direction.
type SortKey struct {
	Field string
	Desc  bool
}

// ParseSort reads "name", "-last_activity" (descending) and the like.
func ParseSort(s string) SortKey {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "-") {
		return SortKey{Field: s[1:], Desc: true}
	}
	return SortKey{Field: s}
}

// sortRows orders rows by one column: numbers by value, the rest as text
// ignoring case; empties last whatever the direction.
func sortRows[T any](rows []T, key SortKey, value func(T, string) (string, float64, bool)) {
	if key.Field == "" || key.Field == "name" && !key.Desc {
		return
	}
	sort.SliceStable(rows, func(i, j int) bool {
		as, an, aok := value(rows[i], key.Field)
		bs, bn, bok := value(rows[j], key.Field)
		aEmpty, bEmpty := !aok && as == "", !bok && bs == ""
		if aEmpty != bEmpty {
			return bEmpty
		}
		var less, greater bool
		if aok && bok {
			less, greater = an < bn, an > bn
		} else {
			al, bl := strings.ToLower(as), strings.ToLower(bs)
			less, greater = al < bl, al > bl
		}
		if key.Desc {
			return greater
		}
		return less
	})
}

func customValue(fields map[string]any, k string) (string, float64, bool) {
	switch x := fields[k].(type) {
	case float64:
		return "", x, true
	case int:
		return "", float64(x), true
	case string:
		return x, 0, false
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			if s, ok := e.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", "), 0, false
	case bool:
		return strconv.FormatBool(x), 0, false
	}
	return "", 0, false
}

// SortAccounts orders company rows by a column; by name when the key is
// empty or unknown.
func SortAccounts(rows []AccountRow, key SortKey) {
	sortRows(rows, key, func(r AccountRow, f string) (string, float64, bool) {
		switch f {
		case "name":
			return r.Name, 0, false
		case "domain":
			return r.Domain, 0, false
		case "segment":
			return string(r.Segment), 0, false
		case "tier":
			return "", float64(r.Tier), r.Tier > 0
		case "owner":
			return r.Owner, 0, false
		case "country":
			return r.Country, 0, false
		case "industry":
			return r.Industry, 0, false
		case "employees":
			return "", float64(r.Employees), r.Employees > 0
		case "people":
			return "", float64(r.People), true
		case "open_deals":
			return "", float64(r.OpenDeals), true
		case "open_amount":
			return "", r.OpenAmount, true
		case "won_amount":
			return "", r.WonAmount, true
		case "last_activity":
			return r.LastActivity, 0, false
		case "next_task":
			return r.NextTask, 0, false
		case "created_at":
			return r.CreatedAt, 0, false
		}
		return customValue(r.Fields, f)
	})
}

// SortContacts orders person rows by a column; by name when the key is
// empty or unknown.
func SortContacts(rows []ContactRow, key SortKey) {
	sortRows(rows, key, func(r ContactRow, f string) (string, float64, bool) {
		switch f {
		case "name":
			return r.Name, 0, false
		case "title":
			return r.Title, 0, false
		case "company":
			return r.CompanyName, 0, false
		case "segment":
			return string(r.Segment), 0, false
		case "tier":
			return "", float64(r.Tier), r.Tier > 0
		case "owner":
			return r.Owner, 0, false
		case "email":
			return r.Email, 0, false
		case "location":
			return r.Location, 0, false
		case "stage":
			return "", float64(r.Stage.Rank()), true
		case "open_deals":
			return "", float64(r.OpenDeals), true
		case "last_activity":
			return r.LastActivity, 0, false
		case "created_at":
			return r.CreatedAt, 0, false
		}
		return customValue(r.Fields, f)
	})
}

// Page is one page of a list: the rows from Offset, at most Limit, of Total.
type Page[T any] struct {
	Total  int `json:"total"`
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
	Items  []T `json:"items"`
}

// MaxPage is the largest page a list returns.
const MaxPage = 5000

// Paginate cuts one page out of the rows; a limit of 0 or above MaxPage is
// MaxPage, a negative offset 0.
func Paginate[T any](rows []T, offset, limit int) Page[T] {
	if limit <= 0 || limit > MaxPage {
		limit = MaxPage
	}
	if offset < 0 {
		offset = 0
	}
	p := Page[T]{Total: len(rows), Offset: offset, Limit: limit, Items: []T{}}
	if offset < len(rows) {
		end := min(offset+limit, len(rows))
		p.Items = rows[offset:end]
	}
	return p
}

// ApplyTags adds and removes tags, keeping the order and ignoring case
// for duplicates and removals; the result is never nil.
func ApplyTags(tags, add, remove []string) []string {
	out := []string{}
	drop := func(t string) bool {
		for _, r := range remove {
			if strings.EqualFold(strings.TrimSpace(r), t) {
				return true
			}
		}
		return false
	}
	has := func(t string) bool {
		for _, x := range out {
			if strings.EqualFold(x, t) {
				return true
			}
		}
		return false
	}
	for _, t := range append(slices.Clone(tags), add...) {
		t = strings.TrimSpace(t)
		if t != "" && !drop(t) && !has(t) {
			out = append(out, t)
		}
	}
	return out
}
