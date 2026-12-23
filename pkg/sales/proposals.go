package sales

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Talk proposals that arrive as deals (a Pipedrive web form opens one per
// proposal): a pipeline of kind PipelineCFP holds them apart from the sales,
// and PlanProposal reads one as a submission of a form. The service writes
// the submissions (internal/service/proposals.go). Design:
// docs/design/crm.md, "Talk proposals that arrive as deals".

// Valid reports a known pipeline kind.
func (k PipelineKind) Valid() bool { return k == "" || k == PipelineCFP }

// IsProposal reports a deal that stands on a pipeline of talk proposals.
func (c CRMConfig) IsProposal(d Deal) bool {
	if d.PipelineID == "" {
		return false
	}
	p, ok := c.Pipeline(d.PipelineID)
	return ok && p.Kind == PipelineCFP
}

// DealsWithoutProposals are the deals without the talk proposals: what the board, the
// forecast, the reports, the reminders and the counts read. Pure.
func DealsWithoutProposals(d Dataset) []Deal {
	out := make([]Deal, 0, len(d.CRM.Deals))
	for _, x := range d.CRM.Deals {
		if !d.CRM.Config.IsProposal(x) {
			out = append(out, x)
		}
	}
	return out
}

// Proposal is a deal read as a submission of a form, with what a person
// should look at before it is brought in.
type Proposal struct {
	Submission Submission
	// Missing are the labels of the required questions without an answer.
	Missing []string
	// Suspect says why it looks like a test or a duplicate; such a
	// submission is held for review.
	Suspect []string
	// Warnings are the answers that do not fit the form: an option it does
	// not offer, a deal field it has no question for.
	Warnings []string
}

// ProposalReader reads deals as submissions of one form.
type ProposalReader struct {
	f         Form
	cfg       CRMConfig
	people    map[string]Person
	companies map[string]Company
	defs      map[string]FieldDef
	talks     map[string]string // speaker and title of a talk → its title
}

// NewProposalReader prepares the reading of deals as submissions of f; the
// form's submissions on record are what a duplicate is found by.
func NewProposalReader(f Form, d Dataset) *ProposalReader {
	r := &ProposalReader{f: f, cfg: d.CRM.Config, people: map[string]Person{}, companies: map[string]Company{},
		defs: map[string]FieldDef{}, talks: map[string]string{}}
	for _, p := range d.People {
		r.people[p.ID] = p
	}
	for _, c := range d.Companies {
		r.companies[c.ID] = c
	}
	for _, x := range d.CRM.Config.Fields {
		r.defs[string(x.Entity)+"."+x.Key] = x
	}
	for _, x := range d.CRM.Submissions {
		if x.FormID == f.ID && x.Status != SubmissionSpam {
			r.remember(x)
		}
	}
	return r
}

// talkKeys identify a talk by its title together with its speaker's record
// and address; nil without a title.
func (r *ProposalReader) talkKeys(x Submission) []string {
	title := Fold(TalkTitle(r.f, x.Answers))
	if title == "" {
		return nil
	}
	var out []string
	if x.PersonID != "" {
		out = append(out, x.PersonID+"\x00"+title)
	}
	for _, ff := range r.f.Fields {
		if s, ok := x.Answers[ff.Key].(string); ok && ff.MapsTo == "person.email" && s != "" {
			out = append(out, strings.ToLower(s)+"\x00"+title)
		}
	}
	return out
}

func (r *ProposalReader) remember(x Submission) {
	for _, k := range r.talkKeys(x) {
		r.talks[k] = TalkTitle(r.f, x.Answers)
	}
}

// TalkTitle is the title of a submitted talk: the answer that fills the
// deal's title, else the one of a question keyed like a title; "" without
// either. Pure.
func TalkTitle(f Form, answers map[string]any) string {
	byKey := ""
	for _, ff := range f.Fields {
		s, _ := answers[ff.Key].(string)
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		if ff.MapsTo == "deal.title" {
			return s
		}
		if byKey == "" && strings.Contains(ff.Key, "title") && !strings.Contains(ff.Key, "job") {
			byKey = s
		}
	}
	return byKey
}

// Read reads a deal as a submission of the form: every question that names
// a CRM field takes that field's value from the deal, its main contact or
// its company; the submission has no id yet. A second deal with the same
// speaker and title is found as a duplicate of the first.
func (r *ProposalReader) Read(dl Deal) Proposal {
	person, company := r.sender(dl)
	p := Proposal{Submission: Submission{FormID: r.f.ID, At: proposalTime(dl), Answers: map[string]any{}, UTM: dl.UTM,
		Status: SubmissionNew, PersonID: person.ID, CompanyID: company.ID, DealID: dl.ID, FromDeal: true}}
	taken := map[string]bool{}
	for _, ff := range r.f.Fields {
		v, warn := r.answer(ff, dl, person, company, taken)
		if warn != "" {
			p.Warnings = append(p.Warnings, warn)
		}
		if v != nil {
			p.Submission.Answers[ff.Key] = v
		} else if ff.Required && ff.Type != FieldHidden {
			p.Missing = append(p.Missing, fieldLabel(ff))
		}
	}
	p.Warnings = append(p.Warnings, r.unread(dl, taken)...)
	p.Suspect = r.suspect(dl, person, company, p.Submission)
	r.remember(p.Submission)
	if len(p.Suspect) > 0 {
		p.Submission.Status, p.Submission.SpamReason = SubmissionHeld, strings.Join(p.Suspect, "; ")
	}
	return p
}

// proposalTime is when a proposal was sent: the deal's creation.
func proposalTime(dl Deal) string {
	if t, err := time.Parse(time.RFC3339, dl.CreatedAt); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return dl.CreatedAt
}

// sender is the deal's main contact and company; a deal without a company
// takes the one its contact works at.
func (r *ProposalReader) sender(dl Deal) (Person, Company) {
	id := dl.PrimaryPersonID
	if id == "" && len(dl.PersonIDs) > 0 {
		id = dl.PersonIDs[0]
	}
	p := r.people[id]
	cid := dl.CompanyID
	if cid == "" {
		cid = p.CompanyID
	}
	return p, r.companies[cid]
}

func fieldLabel(ff FormField) string {
	if l := strings.TrimSpace(ff.Label); l != "" {
		return l
	}
	return ff.Key
}

// answer is the answer to one question, nil without one, and what is wrong
// with it. taken collects the deal fields that were read.
func (r *ProposalReader) answer(ff FormField, dl Deal, p Person, c Company, taken map[string]bool) (any, string) {
	if ff.Type == FieldSpeakers {
		return r.coSpeakers(dl, p, taken), ""
	}
	var v any
	entity, key, _ := strings.Cut(ff.MapsTo, ".")
	switch {
	case ff.MapsTo == "" || ff.MapsTo == MapsToNote:
	case builtinMapsTo[ff.MapsTo]:
		v = builtinAnswer(ff.MapsTo, dl, p, c)
	case entity == string(EntityDeal):
		v = dl.Fields[key]
		taken[key] = true
	case entity == string(EntityPerson):
		v = p.Fields[key]
	case entity == string(EntityCompany):
		v = c.Fields[key]
	}
	if v == nil && ff.Type == FieldHidden && ff.Default != "" {
		v = ff.Default
	}
	return shapeAnswer(ff, r.defs[ff.MapsTo], v)
}

// builtinAnswer is the value of a built-in target (builtinMapsTo), nil when
// it is empty.
func builtinAnswer(target string, dl Deal, p Person, c Company) any {
	first, last, _ := strings.Cut(strings.Join(strings.Fields(p.Name), " "), " ")
	s := ""
	switch target {
	case "person.name":
		s = p.Name
	case "person.first_name":
		s = first
	case "person.last_name":
		s = last
	case "person.email":
		s = p.Email
	case "person.title":
		s = p.Title
	case "person.linkedin":
		s = p.LinkedIn
	case "person.phone":
		s = p.Phone
	case "company.name":
		if s = c.Name; s == "" {
			s = p.Employer
		}
	case "company.website":
		if c.Domain != "" {
			s = "https://" + c.Domain
		}
	case "company.country":
		s = c.Country
	case "deal.title":
		s = dl.Title
	}
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return s
}

// shapeAnswer turns a CRM value into the type the question's answers have.
// A choice the form does not offer is kept as it was written, with a
// warning, so no answer is lost.
func shapeAnswer(ff FormField, def FieldDef, v any) (any, string) {
	vals := rawValues(v)
	if len(vals) == 0 {
		return nil, ""
	}
	// A CRM option may be stored under a value and shown under a label.
	for i, s := range vals {
		for _, o := range def.Options {
			if o.Value == s && o.Label != "" && !hasOption(ff.Options, s) {
				vals[i] = o.Label
			}
		}
	}
	text := strings.Join(vals, ", ")
	switch ff.Type {
	case FieldSelect, FieldMultiselect:
		var odd []string
		for i, s := range vals {
			if o, ok := offered(ff.Options, s); ok {
				vals[i] = o
			} else {
				odd = append(odd, "“"+s+"”")
			}
		}
		warn := ""
		if len(odd) > 0 {
			warn = fmt.Sprintf("%s: the form does not offer %s", fieldLabel(ff), strings.Join(odd, ", "))
		}
		if ff.Type == FieldMultiselect {
			return vals, warn
		}
		return strings.Join(vals, ", "), warn
	case FieldCheckbox, FieldConsent:
		if b, ok := parseBool(text); ok {
			return b, ""
		}
		return true, "" // the single option of a tick box was chosen
	case FieldNumber, FieldMoney, FieldPercent:
		if n, ok := v.(float64); ok {
			return n, ""
		}
		if n, ok := ParseFormNumber(text, "en"); ok {
			return n, ""
		}
		return text, fmt.Sprintf("%s: “%s” is not a number", fieldLabel(ff), text)
	}
	return text, ""
}

// offered finds the option a value names, by its value or its label,
// whatever the case.
func offered(opts []Option, s string) (string, bool) {
	for _, o := range opts {
		if o.Value == s {
			return o.Value, true
		}
	}
	for _, o := range opts {
		if strings.EqualFold(o.Value, s) || strings.EqualFold(o.Label, s) {
			return o.Value, true
		}
	}
	return "", false
}

var coSpeakerKey = regexp.MustCompile(`^co_?speaker`)

// coSpeakers are the deal's people besides the main contact, else what a
// deal field keyed like co-speakers says, one per line. nil without any.
func (r *ProposalReader) coSpeakers(dl Deal, main Person, taken map[string]bool) any {
	var out []CoSpeaker
	for _, id := range dl.PersonIDs {
		if p, ok := r.people[id]; ok && id != main.ID {
			out = append(out, CoSpeaker{Name: p.Name, Email: p.Email})
		}
	}
	for k, v := range dl.Fields {
		if !coSpeakerKey.MatchString(k) {
			continue
		}
		var typed []CoSpeaker
		for _, line := range strings.FieldsFunc(strings.Join(rawValues(v), "\n"), func(c rune) bool { return c == '\n' || c == ';' }) {
			line = strings.TrimSpace(line)
			if !IsPlaceholderCompany(line) && len([]rune(line)) <= maxTextLen {
				typed = append(typed, CoSpeaker{Name: line})
			}
		}
		if len(typed) > MaxCoSpeakers {
			continue // a text, not a list of names: reported as unread
		}
		taken[k] = true
		if len(out) == 0 {
			out = typed
		}
	}
	if len(out) == 0 {
		return nil
	}
	return coSpeakersAnswer(out)
}

// unread are the filled deal fields the form has no question for.
func (r *ProposalReader) unread(dl Deal, taken map[string]bool) []string {
	var out []string
	for _, def := range r.cfg.Fields {
		if def.Entity != EntityDeal || taken[def.Key] || len(rawValues(dl.Fields[def.Key])) == 0 {
			continue
		}
		out = append(out, fmt.Sprintf("%s: the form has no question for it", def.Label))
	}
	return out
}

var (
	testWords = regexp.MustCompile(`(?i)(^|[^\pL\pN])(test|тест)([^\pL\pN]|$)|delete\s*me|удалить`)
	// testTitle is a title that is nothing but the word; a talk may well be
	// about tests.
	testTitle = regexp.MustCompile(`(?i)^\W*(test|тест|asdf|qwerty)[\W\d]*$|delete\s*me|удалить`)
	// testMail is an address of a test: test@, test1@, or a domain reserved
	// for examples.
	testMail = regexp.MustCompile(`(?i)^(test|тест)[\d+._-]*@|@(.+\.)?(test|invalid)$|@example\.(com|org|net)$`)
)

// suspect says why a proposal looks like a test or a duplicate. The
// reasons never name the speaker: they are shown while the review is
// blind.
func (r *ProposalReader) suspect(dl Deal, p Person, c Company, x Submission) []string {
	var out []string
	title := TalkTitle(r.f, x.Answers)
	switch {
	case testTitle.MatchString(title) || testWords.MatchString(p.Name) || testWords.MatchString(c.Name) || testMail.MatchString(p.Email),
		strings.EqualFold(dl.LostReason, "Test"):
		out = append(out, "looks like a test")
	case IsDisposableDomain(EmailDomain(p.Email)):
		out = append(out, SignalDisposable)
	}
	dup := strings.EqualFold(dl.LostReason, "Duplicate")
	for _, k := range r.talkKeys(x) {
		if _, ok := r.talks[k]; ok {
			dup = true
		}
	}
	if dup {
		out = append(out, "looks like a duplicate")
	}
	return out
}

// ProposalsToImport are the deals of a form's source pipeline that arrived
// since the pipeline was named and are no submission yet: not known to the
// form, not opened by a form of ours, not linked to a submission. Oldest
// first. Pure.
func ProposalsToImport(f Form, d Dataset) []Deal {
	if f.SourcePipelineID == "" {
		return nil
	}
	have := SubmittedDeals(d)
	var out []Deal
	for _, x := range d.CRM.Deals {
		if x.PipelineID == f.SourcePipelineID && x.SubmissionID == "" && !have[x.ID] && !slices.Contains(f.SourceKnown, x.ID) {
			out = append(out, x)
		}
	}
	slices.SortStableFunc(out, func(a, b Deal) int { return strings.Compare(a.CreatedAt, b.CreatedAt) })
	return out
}

// SubmittedDeals are the deals that a submission belongs to.
func SubmittedDeals(d Dataset) map[string]bool {
	have := map[string]bool{}
	for _, x := range d.CRM.Submissions {
		if x.DealID != "" {
			have[x.DealID] = true
		}
	}
	return have
}
