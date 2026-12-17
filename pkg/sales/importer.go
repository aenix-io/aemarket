package sales

import (
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// Import: companies and people from Apollo (its CSV exports, or records an
// agent built from the Apollo MCP), matched against what is on record. An
// import never overwrites: a match only fills the fields that are empty, so
// a hand correction survives the next export. A person Apollo places at
// another company is not moved — the move is a deliberate act (they become
// alumni, the history is kept) — the row says so instead.

// CompanyRecord is one company to import.
type CompanyRecord struct {
	Name     string `json:"name"`
	Domain   string `json:"domain,omitempty" jsonschema:"the website or bare domain"`
	LinkedIn string `json:"linkedin,omitempty"`
	ApolloID string `json:"apollo_id,omitempty"`
	// From Apollo's "# Employees", "Annual Revenue", "Industry" and the
	// company's "Country".
	Employees  int    `json:"employees,omitempty"`
	RevenueUSD int64  `json:"revenue_usd,omitempty"`
	Industry   string `json:"industry,omitempty"`
	Country    string `json:"country,omitempty"`
	// Segment and Tier override the import's for this row; Tags are added
	// to the record's; Notes and Source fill empty fields.
	Segment string   `json:"segment,omitempty" jsonschema:"overrides the import's segment for this row"`
	Tier    int      `json:"tier,omitempty" jsonschema:"overrides the import's tier for this row"`
	Tags    []string `json:"tags,omitempty"`
	Notes   string   `json:"notes,omitempty"`
	Source  string   `json:"source,omitempty" jsonschema:"where the record was found: a URL or apollo"`
}

// PersonRecord is one person to import, with the company they work at.
type PersonRecord struct {
	Name     string `json:"name"`
	Title    string `json:"title,omitempty"`
	Email    string `json:"email,omitempty"`
	LinkedIn string `json:"linkedin,omitempty"`
	Location string `json:"location,omitempty"`
	ApolloID string `json:"apollo_id,omitempty"`
	// Seniority is Apollo's (owner, founder, c_suite, partner, vp, head,
	// director, manager, senior, entry, intern).
	Seniority string        `json:"seniority,omitempty"`
	Company   CompanyRecord `json:"company"`
	// Segment is the person's own (industry, science, foundation and
	// community people are kept without creating their employer as a
	// company); Tier, Tags, Role, Notes and Source as for a company.
	Segment string   `json:"segment,omitempty" jsonschema:"the person's own segment; overrides the import's"`
	Tier    int      `json:"tier,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Role    string   `json:"role,omitempty" jsonschema:"champion, decision_maker, technical, influencer, user or other"`
	Notes   string   `json:"notes,omitempty"`
	Source  string   `json:"source,omitempty"`
}

// ImportRow says what an import does with one record.
type ImportRow struct {
	Action  string   `json:"action"` // create, update, skip
	Kind    string   `json:"kind"`   // company, person
	Name    string   `json:"name"`
	Company string   `json:"company,omitempty"`
	Changes []string `json:"changes,omitempty"`
	Reason  string   `json:"reason,omitempty"`
}

// ImportCounts counts companies and people.
type ImportCounts struct {
	Companies int `json:"companies"`
	People    int `json:"people"`
}

// ImportPlan is the outcome of an import: the rows to show and the records
// to write.
type ImportPlan struct {
	Format  string       `json:"format"` // people, companies
	Rows    []ImportRow  `json:"rows"`
	Created ImportCounts `json:"created"`
	Updated ImportCounts `json:"updated"`
	Skipped int          `json:"skipped"`
	// UndoID names the activity-log entry that undoes an applied import;
	// empty for a dry run or an import that wrote nothing.
	UndoID string `json:"undo_id,omitempty"`
	// Companies and People are the files to write: new ones and changed ones.
	Companies []Company `json:"-"`
	People    []Person  `json:"-"`
}

// ErrUnknownCSV is a CSV whose header names neither people nor companies.
var ErrUnknownCSV = errors.New("the CSV has no column naming a person or a company")

// headerKey reduces a column title to its letters and digits, lower-cased:
// "Person Linkedin Url" and "person_linkedin_url" are one column.
func headerKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ParseCSV reads an Apollo export (people or companies) or any CSV with
// recognisable columns. It reports which of the two the file is.
func ParseCSV(data string) (format string, companies []CompanyRecord, people []PersonRecord, err error) {
	data = strings.TrimPrefix(data, "\ufeff")
	r := csv.NewReader(strings.NewReader(data))
	r.Comma = sniffDelimiter(data)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	rows, err := r.ReadAll()
	if err != nil {
		return "", nil, nil, fmt.Errorf("read CSV: %w", err)
	}
	if len(rows) == 0 {
		return "", nil, nil, ErrUnknownCSV
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		k := headerKey(h)
		if _, seen := col[k]; !seen {
			col[k] = i
		}
	}
	get := func(row []string, keys ...string) string {
		for _, k := range keys {
			if i, ok := col[k]; ok && i < len(row) {
				if v := strings.TrimSpace(row[i]); v != "" {
					return v
				}
			}
		}
		return ""
	}
	has := func(keys ...string) bool {
		for _, k := range keys {
			if _, ok := col[k]; ok {
				return true
			}
		}
		return false
	}
	companyOf := func(row []string, countryKeys []string, nameKeys ...string) CompanyRecord {
		return CompanyRecord{
			Name:       get(row, nameKeys...),
			Domain:     get(row, "website", "domain", "companydomain", "companywebsite", "companyurl"),
			LinkedIn:   get(row, "companylinkedinurl", "companylinkedin"),
			ApolloID:   get(row, "apolloaccountid", "accountid"),
			Employees:  int(parseAmount(get(row, "employees", "numberofemployees", "employeecount", "companyemployees"))),
			RevenueUSD: parseAmount(get(row, "annualrevenue", "revenue", "companyannualrevenue")),
			Industry:   get(row, "industry", "companyindustry"),
			Country:    get(row, countryKeys...),
		}
	}
	tier := func(row []string) int {
		n, _ := strconv.Atoi(strings.TrimPrefix(strings.ToLower(get(row, "tier")), "t"))
		return n
	}
	switch {
	case has("firstname", "lastname", "fullname", "personlinkedinurl", "title", "jobtitle", "apollocontactid"):
		format = "people"
		for _, row := range rows[1:] {
			name := get(row, "fullname", "name", "personname")
			if name == "" {
				name = strings.TrimSpace(get(row, "firstname") + " " + get(row, "lastname"))
			}
			loc := []string{}
			for _, k := range []string{"city", "state", "country"} {
				if v := get(row, k); v != "" {
					loc = append(loc, v)
				}
			}
			people = append(people, PersonRecord{
				Name:      name,
				Title:     get(row, "title", "jobtitle", "position"),
				Email:     get(row, "email", "workemail", "emailaddress"),
				LinkedIn:  get(row, "personlinkedinurl", "linkedin", "linkedinurl", "linkedinprofile", "linkedinprofileurl"),
				Location:  strings.Join(loc, ", "),
				ApolloID:  get(row, "apollocontactid", "contactid"),
				Seniority: get(row, "seniority"),
				Company:   companyOf(row, []string{"companycountry"}, "company", "companyname", "organization", "organizationname", "account", "accountname"),
				Segment:   strings.ToLower(get(row, "segment")),
				Tier:      tier(row),
				Tags:      SplitTags(get(row, "tags", "labels")),
				Role:      strings.ToLower(get(row, "role")),
				Notes:     get(row, "notes", "note"),
				Source:    get(row, "source"),
			})
		}
	case has("company", "companyname", "name", "organization", "accountname"):
		format = "companies"
		for _, row := range rows[1:] {
			c := companyOf(row, []string{"country", "companycountry"}, "company", "companyname", "name", "organization", "accountname")
			c.Segment, c.Tier = strings.ToLower(get(row, "segment")), tier(row)
			c.Tags, c.Notes, c.Source = SplitTags(get(row, "tags", "labels")), get(row, "notes", "note"), get(row, "source")
			companies = append(companies, c)
		}
	default:
		return "", nil, nil, ErrUnknownCSV
	}
	return format, companies, people, nil
}

// parseAmount reads a head count or a revenue as Apollo and spreadsheets
// write them: "1,200", "$45.5M", "2B", "500K", "1 000 000"; 0 when it is
// not a number.
func parseAmount(s string) int64 {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.NewReplacer("$", "", ",", "", " ", "", "\u00a0", "", "USD", "").Replace(s)
	if s == "" {
		return 0
	}
	mult := 1.0
	switch s[len(s)-1] {
	case 'K':
		mult, s = 1e3, s[:len(s)-1]
	case 'M':
		mult, s = 1e6, s[:len(s)-1]
	case 'B':
		mult, s = 1e9, s[:len(s)-1]
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0
	}
	return int64(math.Round(v * mult))
}

// sniffDelimiter picks the separator of the header line: Apollo exports
// commas, a spreadsheet in some locales semicolons, hand-made research files
// tabs or pipes. The most frequent of them outside quotes wins; a comma when
// there is none.
func sniffDelimiter(data string) rune {
	header := data
	if i := strings.IndexAny(header, "\r\n"); i >= 0 {
		header = header[:i]
	}
	counts := map[rune]int{}
	quoted := false
	for _, r := range header {
		switch {
		case r == '"':
			quoted = !quoted
		case !quoted && (r == ',' || r == ';' || r == '\t' || r == '|'):
			counts[r]++
		}
	}
	best, n := ',', 0
	for _, r := range []rune{',', ';', '\t', '|'} {
		if counts[r] > n {
			best, n = r, counts[r]
		}
	}
	return best
}

// NormalizeDomain turns a website into its bare host: "https://www.Acme.com/x"
// is "acme.com".
func NormalizeDomain(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// LinkedInKey is the comparable form of a LinkedIn URL: host and path, no
// scheme, "www.", query or trailing slash, lower-cased.
func LinkedInKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(u.Hostname(), "www.")
	if i := strings.Index(host, "linkedin.com"); i > 0 {
		host = host[i:] // de.linkedin.com is linkedin.com
	}
	return host + strings.TrimRight(u.EscapedPath(), "/")
}

// legalSuffixes are dropped when comparing company names.
var legalSuffixes = map[string]bool{
	"inc": true, "incorporated": true, "llc": true, "ltd": true, "limited": true, "gmbh": true, "ag": true,
	"sa": true, "sas": true, "srl": true, "spa": true, "sro": true, "plc": true, "corp": true, "corporation": true,
	"co": true, "bv": true, "nv": true, "ab": true, "as": true, "oy": true, "kk": true, "pjsc": true, "llp": true,
}

// NameKey is the comparable form of a company name: lower-cased words
// without punctuation or a trailing legal form.
func NameKey(s string) string {
	var words []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			words = append(words, b.String())
			b.Reset()
		}
	}
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '.':
			// "s.r.o." is one word
		default:
			flush()
		}
	}
	flush()
	for len(words) > 1 && legalSuffixes[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

// ReasonExcludedEarlier is the import's reason for skipping a person who was
// excluded from the work.
const ReasonExcludedEarlier = "excluded earlier"

// importIndex finds records on file by every key an import matches on.
type importIndex struct {
	companyByApollo, companyByDomain, companyByLinkedIn, companyByName map[string]int
	personByApollo, personByLinkedIn, personByEmail, personByName      map[string]int
}

func (ix *importIndex) addCompany(c Company, i int) {
	put := func(m map[string]int, k string) {
		if k != "" {
			if _, ok := m[k]; !ok {
				m[k] = i
			}
		}
	}
	put(ix.companyByApollo, c.ApolloID)
	put(ix.companyByDomain, NormalizeDomain(c.Domain))
	put(ix.companyByLinkedIn, LinkedInKey(c.LinkedIn))
	put(ix.companyByName, NameKey(c.Name))
}

func (ix *importIndex) addPerson(p Person, i int) {
	put := func(m map[string]int, k string) {
		if k != "" {
			if _, ok := m[k]; !ok {
				m[k] = i
			}
		}
	}
	put(ix.personByApollo, p.ApolloID)
	put(ix.personByLinkedIn, LinkedInKey(p.LinkedIn))
	put(ix.personByEmail, strings.ToLower(strings.TrimSpace(p.Email)))
	put(ix.personByName, strings.ToLower(strings.TrimSpace(p.Name))+"|"+p.CompanyID)
}

func lookup(m map[string]int, k string) (int, bool) {
	if k == "" {
		return 0, false
	}
	i, ok := m[k]
	return i, ok
}

// ImportOptions are the import's settings.
type ImportOptions struct {
	Segment Segment
	Tier    int
	By      string
	Now     string // RFC 3339, stamped on created records
	NewID   func() string
}

// planner carries one import: the records as they will stand, the indexes
// that match against them, and what has been touched.
type planner struct {
	o       ImportOptions
	plan    ImportPlan
	all     []Company
	persons []Person
	ix      *importIndex
	// Which records the import changed or created, and which companies
	// already have their row.
	touchedCompany, createdCompany, reported map[int]bool
	touchedPerson, createdPerson             map[int]bool
}

// PlanImport matches the records against the dataset and plans the writes.
func PlanImport(d Dataset, format string, companies []CompanyRecord, people []PersonRecord, o ImportOptions) ImportPlan {
	pl := &planner{
		o:       o,
		plan:    ImportPlan{Format: format, Rows: []ImportRow{}},
		all:     append([]Company(nil), d.Companies...),
		persons: append([]Person(nil), d.People...),
		ix: &importIndex{
			companyByApollo: map[string]int{}, companyByDomain: map[string]int{}, companyByLinkedIn: map[string]int{}, companyByName: map[string]int{},
			personByApollo: map[string]int{}, personByLinkedIn: map[string]int{}, personByEmail: map[string]int{}, personByName: map[string]int{},
		},
		touchedCompany: map[int]bool{}, createdCompany: map[int]bool{}, reported: map[int]bool{},
		touchedPerson: map[int]bool{}, createdPerson: map[int]bool{},
	}
	for i, c := range pl.all {
		pl.ix.addCompany(c, i)
	}
	for i, p := range pl.persons {
		pl.ix.addPerson(p, i)
	}
	for _, r := range companies {
		pl.company(r, true)
	}
	for _, r := range people {
		pl.person(r)
	}
	for i := range pl.all {
		if pl.touchedCompany[i] {
			pl.plan.Companies = append(pl.plan.Companies, pl.all[i])
		}
	}
	for i := range pl.persons {
		if pl.touchedPerson[i] {
			pl.plan.People = append(pl.plan.People, pl.persons[i])
		}
	}
	return pl.plan
}

// fillBlank sets an empty field from the import and notes the change.
func fillBlank(changes *[]string, field string, dst *string, v string) {
	if *dst == "" && v != "" {
		*dst = v
		*changes = append(*changes, field)
	}
}

// company finds or creates the company of a record; -1 when the record
// names none. row says the record is a company row of its own (a person's
// company gets a row only when it is created or changed).
func (pl *planner) company(r CompanyRecord, row bool) int {
	name := strings.TrimSpace(r.Name)
	if name == "" && r.Domain == "" {
		if row {
			pl.plan.Rows = append(pl.plan.Rows, ImportRow{Action: "skip", Kind: "company", Reason: "no name"})
			pl.plan.Skipped++
		}
		return -1
	}
	i, ok := pl.matchCompany(r)
	if !ok {
		return pl.createCompany(r, name)
	}
	c := &pl.all[i]
	var changes []string
	fillBlank(&changes, "domain", &c.Domain, NormalizeDomain(r.Domain))
	fillBlank(&changes, "linkedin", &c.LinkedIn, strings.TrimSpace(r.LinkedIn))
	fillBlank(&changes, "apollo_id", &c.ApolloID, r.ApolloID)
	fillCompanyFacts(&changes, c, r)
	if c.Tier == 0 && validTier(r.Tier) {
		c.Tier = r.Tier
		changes = append(changes, "tier")
	}
	mergeTags(&changes, &c.Tags, r.Tags)
	fillBlank(&changes, "notes", &c.Notes, strings.TrimSpace(r.Notes))
	fillBlank(&changes, "source", &c.Source, strings.TrimSpace(r.Source))
	if len(changes) > 0 {
		pl.touchedCompany[i] = true
		if !pl.createdCompany[i] && !pl.reported[i] {
			pl.plan.Updated.Companies++
		}
	}
	if pl.reported[i] {
		return i
	}
	pl.reported[i] = true
	switch {
	case len(changes) > 0:
		pl.plan.Rows = append(pl.plan.Rows, ImportRow{Action: "update", Kind: "company", Name: c.Name, Changes: changes})
	case row:
		pl.plan.Rows = append(pl.plan.Rows, ImportRow{Action: "skip", Kind: "company", Name: c.Name, Reason: "already on record"})
		pl.plan.Skipped++
	}
	return i
}

// matchCompany finds the company on record a record names: by Apollo id,
// domain, LinkedIn, then name.
func (pl *planner) matchCompany(r CompanyRecord) (int, bool) {
	ix := pl.ix
	i, ok := lookup(ix.companyByApollo, r.ApolloID)
	if !ok {
		i, ok = lookup(ix.companyByDomain, NormalizeDomain(r.Domain))
	}
	if !ok {
		i, ok = lookup(ix.companyByLinkedIn, LinkedInKey(r.LinkedIn))
	}
	if !ok {
		i, ok = lookup(ix.companyByName, NameKey(strings.TrimSpace(r.Name)))
	}
	return i, ok
}

// segmentOf is a row's segment: its own when it names a known one, else
// the import's.
func (pl *planner) segmentOf(s string) Segment {
	if seg := Segment(strings.ToLower(strings.TrimSpace(s))); seg != "" && seg.Valid() {
		return seg
	}
	return pl.o.Segment
}

func validTier(t int) bool { return t >= 1 && t <= 3 }

func (pl *planner) createCompany(r CompanyRecord, name string) int {
	if name == "" {
		name = NormalizeDomain(r.Domain)
	}
	tier := pl.o.Tier
	if validTier(r.Tier) {
		tier = r.Tier
	}
	c := Company{ID: pl.o.NewID(), Name: name, Domain: NormalizeDomain(r.Domain), LinkedIn: strings.TrimSpace(r.LinkedIn),
		ApolloID: r.ApolloID, Segment: pl.segmentOf(r.Segment), Tier: tier, CreatedAt: pl.o.Now, CreatedBy: pl.o.By,
		Employees: r.Employees, RevenueUSD: r.RevenueUSD, Industry: strings.TrimSpace(r.Industry), Country: strings.TrimSpace(r.Country),
		Tags: SplitTags(strings.Join(r.Tags, ";")), Notes: strings.TrimSpace(r.Notes), Source: strings.TrimSpace(r.Source)}
	pl.all = append(pl.all, c)
	i := len(pl.all) - 1
	pl.ix.addCompany(c, i)
	pl.createdCompany[i], pl.touchedCompany[i], pl.reported[i] = true, true, true
	pl.plan.Created.Companies++
	pl.plan.Rows = append(pl.plan.Rows, ImportRow{Action: "create", Kind: "company", Name: c.Name})
	return i
}

// person matches or creates one person record.
func (pl *planner) person(r PersonRecord) {
	name := strings.TrimSpace(r.Name)
	if name == "" {
		pl.plan.Rows = append(pl.plan.Rows, ImportRow{Action: "skip", Kind: "person", Company: r.Company.Name, Reason: "no name"})
		pl.plan.Skipped++
		return
	}
	ci, ownSeg := pl.personCompany(r)
	companyID, companyName := "", r.Company.Name
	if ci >= 0 {
		companyID, companyName = pl.all[ci].ID, pl.all[ci].Name
	}
	role := Role(strings.ToLower(strings.TrimSpace(r.Role)))
	if !role.Valid() {
		role = ""
	}
	tier := 0
	if validTier(r.Tier) {
		tier = r.Tier
	}
	ix := pl.ix
	pi, ok := lookup(ix.personByApollo, r.ApolloID)
	if !ok {
		pi, ok = lookup(ix.personByLinkedIn, LinkedInKey(r.LinkedIn))
	}
	if !ok {
		pi, ok = lookup(ix.personByEmail, strings.ToLower(strings.TrimSpace(r.Email)))
	}
	if !ok {
		pi, ok = lookup(ix.personByName, strings.ToLower(name)+"|"+companyID)
	}
	if !ok {
		p := Person{ID: pl.o.NewID(), Name: name, Title: r.Title, CompanyID: companyID, Email: strings.TrimSpace(r.Email),
			LinkedIn: strings.TrimSpace(r.LinkedIn), Location: r.Location, ApolloID: r.ApolloID, CreatedAt: pl.o.Now, CreatedBy: pl.o.By,
			Seniority: NormalizeSeniority(r.Seniority), Segment: ownSeg, Tier: tier, Role: role,
			Tags: SplitTags(strings.Join(r.Tags, ";")), Notes: strings.TrimSpace(r.Notes), Source: strings.TrimSpace(r.Source)}
		if companyID == "" {
			p.Employer = r.Company.Name
		}
		pl.persons = append(pl.persons, p)
		n := len(pl.persons) - 1
		ix.addPerson(p, n)
		pl.createdPerson[n], pl.touchedPerson[n] = true, true
		pl.plan.Created.People++
		pl.plan.Rows = append(pl.plan.Rows, ImportRow{Action: "create", Kind: "person", Name: name, Company: companyName})
		return
	}
	p := &pl.persons[pi]
	// An excluded person stays out: an import never brings them back.
	if p.Excluded != nil {
		pl.plan.Rows = append(pl.plan.Rows, ImportRow{Action: "skip", Kind: "person", Name: p.Name, Company: companyName, Reason: ReasonExcludedEarlier})
		pl.plan.Skipped++
		return
	}
	var changes []string
	fillBlank(&changes, "title", &p.Title, r.Title)
	fillBlank(&changes, "email", &p.Email, strings.TrimSpace(r.Email))
	fillBlank(&changes, "linkedin", &p.LinkedIn, strings.TrimSpace(r.LinkedIn))
	fillBlank(&changes, "location", &p.Location, r.Location)
	fillBlank(&changes, "apollo_id", &p.ApolloID, r.ApolloID)
	if lvl := NormalizeSeniority(r.Seniority); p.Seniority == "" && lvl != "" {
		p.Seniority = lvl
		changes = append(changes, "seniority")
	}
	fillPersonExtras(&changes, p, ownSeg, companyID, role, tier, r)
	row := ImportRow{Action: "skip", Kind: "person", Name: p.Name, Company: companyName}
	var warnings []string
	if companyID != "" && p.CompanyID != companyID {
		warnings = append(warnings, "Apollo places them at "+companyName+" now — record the move by hand")
	}
	if r.Title != "" && p.Title != "" && !strings.EqualFold(r.Title, p.Title) && !contains(changes, "title") {
		warnings = append(warnings, "title in Apollo: "+r.Title)
	}
	if len(changes) > 0 {
		pl.touchedPerson[pi] = true
		if !pl.createdPerson[pi] {
			pl.plan.Updated.People++
		}
		row.Action, row.Changes = "update", changes
	} else {
		pl.plan.Skipped++
		warnings = append([]string{"already on record"}, warnings...)
	}
	row.Reason = strings.Join(warnings, "; ")
	pl.plan.Rows = append(pl.plan.Rows, row)
}

// personCompany resolves a person record's company, -1 for none, and the
// segment the person keeps as their own.
func (pl *planner) personCompany(r PersonRecord) (int, Segment) {
	// A person of a person-centred segment (industry, science, foundation,
	// community) is linked to their employer only when it is on record
	// already: an employer is not made an account of its own.
	seg := pl.segmentOf(r.Segment)
	ci := -1
	if seg.PersonCentred() {
		if i, ok := pl.matchCompany(r.Company); ok && (r.Company.Name != "" || r.Company.Domain != "") {
			ci = i
		}
	} else {
		rc := r.Company
		if rc.Segment == "" {
			rc.Segment = string(seg)
		}
		ci = pl.company(rc, false)
	}
	var companySeg Segment
	if ci >= 0 {
		companySeg = pl.all[ci].Segment
	}
	// The person's own segment is kept when it differs from their company's
	// and the row names it, or when there is no company to inherit from.
	explicit := Segment(strings.ToLower(strings.TrimSpace(r.Segment))).Valid()
	ownSeg := Segment("")
	if seg != companySeg && (explicit || ci < 0) {
		ownSeg = seg
	}
	return ci, ownSeg
}

// fillPersonExtras fills a matched person's empty segment, tier, role,
// notes and source and adds the record's tags.
func fillPersonExtras(changes *[]string, p *Person, ownSeg Segment, companyID string, role Role, tier int, r PersonRecord) {
	if p.Segment == "" && ownSeg != "" && p.CompanyID == companyID {
		p.Segment = ownSeg
		*changes = append(*changes, "segment")
	}
	if p.Tier == 0 && tier > 0 {
		p.Tier = tier
		*changes = append(*changes, "tier")
	}
	if p.Role == "" && role != "" {
		p.Role = role
		*changes = append(*changes, "role")
	}
	mergeTags(changes, &p.Tags, r.Tags)
	fillBlank(changes, "notes", &p.Notes, strings.TrimSpace(r.Notes))
	fillBlank(changes, "source", &p.Source, strings.TrimSpace(r.Source))
}

// fillCompanyFacts fills a company's empty size, industry and country.
func fillCompanyFacts(changes *[]string, c *Company, r CompanyRecord) {
	if c.Employees == 0 && r.Employees > 0 {
		c.Employees = r.Employees
		*changes = append(*changes, "employees")
	}
	if c.RevenueUSD == 0 && r.RevenueUSD > 0 {
		c.RevenueUSD = r.RevenueUSD
		*changes = append(*changes, "revenue_usd")
	}
	fillBlank(changes, "industry", &c.Industry, strings.TrimSpace(r.Industry))
	fillBlank(changes, "country", &c.Country, strings.TrimSpace(r.Country))
}

func contains(xs []string, x string) bool {
	for _, s := range xs {
		if s == x {
			return true
		}
	}
	return false
}

// SplitTags reads a tag list written as "a;b", "a, b" or "a|b": trimmed,
// lower-cased, without blanks or repeats, in the order given.
func SplitTags(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == ',' || r == '|' }) {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// mergeTags adds the tags a record does not carry yet; tags are never
// removed by an import.
func mergeTags(changes *[]string, dst *[]string, add []string) {
	have := map[string]bool{}
	for _, t := range *dst {
		have[t] = true
	}
	added := false
	for _, t := range SplitTags(strings.Join(add, ";")) {
		if !have[t] {
			have[t] = true
			*dst = append(*dst, t)
			added = true
		}
	}
	if added {
		*changes = append(*changes, "tags")
	}
}
