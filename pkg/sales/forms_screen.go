package sales

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"
)

// The form engine's screening and committee rules: how suspicious a
// submission is, which addresses and company names say nothing about an
// employer, how numbers are read in the form's language, which form
// options the CRM fields lack, the deadline, the speakers' identity in a
// blind review, conflicts of interest, the decision mails, and what
// marking a processed submission spam may undo. Design: docs/design/crm.md,
// "Forms and submissions" and "CFP review".

// ---- spam screening ----

// The signals the guard and the screening raise about a submission.
const (
	SignalHoneypot   = "honeypot"
	SignalTooFast    = "too fast"
	SignalDisposable = "disposable address"
)

// signalWeights are the points each signal adds to a submission's spam
// score: a filled honeypot alone is spam, a fast or disposable submission
// alone is held for review, both together are spam only with the honeypot.
var signalWeights = map[string]int{SignalHoneypot: 3, SignalTooFast: 1, SignalDisposable: 1}

// SpamThreshold is the score from which a submission is spam; any lower
// non-zero score holds it for review.
const SpamThreshold = 3

// SpamScore adds up the signals' weights; an unknown signal counts one.
func SpamScore(signals []string) int {
	n := 0
	seen := map[string]bool{}
	for _, s := range signals {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		if w, ok := signalWeights[s]; ok {
			n += w
		} else {
			n++
		}
	}
	return n
}

// ScreenVerdict is the status the signals give a submission: spam, held,
// or empty for a normal one.
func ScreenVerdict(signals []string) SubmissionStatus {
	switch n := SpamScore(signals); {
	case n >= SpamThreshold:
		return SubmissionSpam
	case n > 0:
		return SubmissionHeld
	}
	return ""
}

// AnswerSignals are the signals the answers themselves raise: an email
// answer at a disposable mail domain.
func AnswerSignals(f Form, answers map[string]any) []string {
	for _, ff := range f.Fields {
		if ff.Type != FieldEmail && ff.MapsTo != "person.email" {
			continue
		}
		if s, ok := answers[ff.Key].(string); ok && IsDisposableDomain(EmailDomain(s)) {
			return []string{SignalDisposable}
		}
	}
	return nil
}

// disposableDomains are throwaway mail services: an address there is
// accepted but the submission is held for review, and the domain never
// stands for a company.
var disposableDomains = map[string]bool{}

func init() {
	for _, d := range strings.Fields(`
		yopmail.com yopmail.fr yopmail.net cool.fr.nf jetable.fr.nf nospam.ze.tc nomail.xl.cx mega.zik.dj speed.1s.fr
		mailinator.com mailinator.net mailinator2.com mailinator.org binkmail.com bobmail.info chammy.info devnullmail.com
		letthemeatspam.com mailinater.com notmailinator.com reallymymail.com safetymail.info sendspamhere.com
		sogetthis.com spamhereplease.com streetwisemail.com suremail.info thisisnotmyrealemail.com tradermail.info
		veryrealemail.com zippymail.info guerrillamail.com guerrillamail.net guerrillamail.org guerrillamail.biz
		guerrillamail.de guerrillamailblock.com grr.la sharklasers.com spam4.me pokemail.net 10minutemail.com
		10minutemail.net 10minutemail.co.uk 10minemail.com 20minutemail.com temp-mail.org temp-mail.io tempmail.com
		tempmail.net tempmail.dev tempmailo.com tempmail.plus tempr.email tempinbox.com throwawaymail.com
		trashmail.com trashmail.de trashmail.net trashmail.io trashmail.me trash-mail.com wegwerfmail.de wegwerfmail.net
		einrot.com spamgourmet.com getnada.com nada.email dispostable.com maildrop.cc mailnesia.com mailcatch.com
		mohmal.com mintemail.com emailondeck.com fakeinbox.com fakemail.net fake-mail.net discard.email discardmail.com
		spambox.us spamfree24.org mytemp.email mytrashmail.com mailtemp.info inboxkitten.com burnermail.io
		emailfake.com email-fake.com generator.email luxusmail.org mail.tm moakt.com tmail.ws tmpmail.org tmpmail.net
		harakirimail.com incognitomail.org anonbox.net mailsac.com mailpoof.com getairmail.com airmail.cc
		33mail.com spamex.com mailexpire.com mailmetrash.com mt2015.com owlymail.com dropmail.me 1secmail.com
		1secmail.net 1secmail.org emltmp.com minuteinbox.com linshiyouxiang.net
	`) {
		disposableDomains[d] = true
	}
}

// IsDisposableDomain reports a throwaway mail service's domain.
func IsDisposableDomain(domain string) bool {
	return disposableDomains[strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))]
}

// placeholderCompanyNames are what people type in a required company
// field when they have none; letters and digits only, lower-cased.
var placeholderCompanyNames = map[string]bool{
	"na": true, "nа": true, "none": true, "no": true, "nope": true, "nil": true, "null": true, "x": true, "xx": true, "xxx": true,
	"notapplicable": true, "nocompany": true, "noorganization": true, "noorganisation": true, "notyet": true,
	"freelance": true, "freelancer": true, "freelancing": true, "selfemployed": true, "self": true, "myself": true, "me": true,
	"private": true, "privateperson": true, "personal": true, "individual": true, "independent": true, "independentconsultant": true,
	"student": true, "unemployed": true, "retired": true, "home": true, "homelab": true, "nothing": true, "unknown": true,
	"нет": true, "фриланс": true, "фрилансер": true, "частноелицо": true, "самозанятый": true, "ип": true,
	"keine": true, "keins": true, "selbststandig": true, "selbstständig": true, "privat": true, "freiberufler": true,
}

// IsPlaceholderCompany reports a typed company name that names no
// organisation: empty, punctuation only ("-", "..."), or a placeholder
// such as "n/a", "none", "freelance", "self-employed" or "private".
func IsPlaceholderCompany(name string) bool {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	k := b.String()
	return k == "" || placeholderCompanyNames[k]
}

// ---- numbers ----

// commaDecimalLanguages write decimals with a comma (3,5) and group
// thousands with a dot or a space (50.000).
var commaDecimalLanguages = map[string]bool{
	"de": true, "ru": true, "fr": true, "es": true, "it": true, "nl": true, "pl": true, "pt": true, "uk": true, "cs": true,
	"sk": true, "da": true, "sv": true, "fi": true, "nb": true, "no": true, "tr": true, "be": true, "kk": true, "uz": true,
	"ro": true, "hu": true, "bg": true, "hr": true, "sl": true, "sr": true, "lt": true, "lv": true, "et": true, "el": true,
	"id": true, "vi": true,
}

// ParseFormNumber reads a number as a visitor of a form in the language
// typed it: spaces and apostrophes group digits, and of a dot and a comma
// the language's decimal mark is the decimal point (a dot in English, a
// comma in German or Russian), the other one groups thousands. A lone mark
// that is not the language's decimal mark groups thousands when three
// digits follow it ("50,000" in English, "50.000" in German), else it is
// the decimal point. Groups after the first must hold three digits.
func ParseFormNumber(s, lang string) (float64, bool) {
	s = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\u00a0', '\u202f', '\'', '’', '_':
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if s == "" {
		return 0, false
	}
	dec := byte('.')
	if commaDecimalLanguages[strings.ToLower(strings.SplitN(lang, "-", 2)[0])] {
		dec = ','
	}
	other := byte(',')
	if dec == ',' {
		other = '.'
	}
	hasDot, hasComma := strings.Contains(s, "."), strings.Contains(s, ",")
	var group, point byte
	switch {
	case hasDot && hasComma:
		// The mark that comes last is the decimal point.
		if strings.LastIndexByte(s, '.') > strings.LastIndexByte(s, ',') {
			group, point = ',', '.'
		} else {
			group, point = '.', ','
		}
	case hasDot || hasComma:
		m := byte('.')
		if hasComma {
			m = ','
		}
		i := strings.LastIndexByte(s, m)
		switch {
		case strings.Count(s, string(m)) > 1:
			group = m
		case m == other && len(s)-i-1 == 3 && i > 0:
			group = m
		default:
			point = m
		}
	}
	if group != 0 {
		parts := strings.Split(s, string(group))
		for i, p := range parts {
			if i == 0 {
				continue
			}
			digits := p
			if i == len(parts)-1 && point != 0 {
				digits, _, _ = strings.Cut(p, string(point))
			}
			if len(digits) != 3 {
				return 0, false
			}
		}
		s = strings.Join(parts, "")
	}
	if point == ',' {
		s = strings.Replace(s, ",", ".", 1)
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return n, true
}

// ---- form options and the CRM fields ----

// FormWarnings are the problems of a form that do not stop it from being
// saved: a select whose options the target custom field lacks. A
// submission with such an answer adds the option to the field.
func FormWarnings(f Form, cfg CRMConfig) []string {
	defs := map[string]FieldDef{}
	for _, d := range cfg.Fields {
		defs[string(d.Entity)+"."+d.Key] = d
	}
	var out []string
	for _, ff := range f.Fields {
		d, ok := defs[ff.MapsTo]
		if !ok || (d.Type != FieldSelect && d.Type != FieldMultiselect) {
			continue
		}
		var offered []string
		switch {
		case ff.Type == FieldSelect || ff.Type == FieldMultiselect:
			for _, o := range ff.Options {
				offered = append(offered, o.Value)
			}
		case ff.Type == FieldHidden && ff.Default != "":
			offered = []string{ff.Default}
		}
		var missing []string
		for _, v := range offered {
			if !hasOption(d.Options, v) {
				missing = append(missing, strconv.Quote(v))
			}
		}
		if len(missing) > 0 {
			label := d.Label
			if label == "" {
				label = d.Key
			}
			word := "options"
			if len(missing) == 1 {
				word = "option"
			}
			out = append(out, fmt.Sprintf("field %s: the %s %s %s not among the options of the CRM field %q (%s); the first answer with one adds it to the field",
				ff.Key, word, strings.Join(missing, ", "), map[bool]string{true: "is", false: "are"}[len(missing) == 1], label, ff.MapsTo))
		}
	}
	return out
}

// MissingOptions are the values of an answer for a select or multiselect
// field that the field does not offer yet.
func MissingOptions(d FieldDef, v any) []string {
	if d.Type != FieldSelect && d.Type != FieldMultiselect {
		return nil
	}
	var vals []string
	switch x := v.(type) {
	case string:
		vals = []string{x}
	case []string:
		vals = x
	case []any:
		for _, y := range x {
			if s, ok := y.(string); ok {
				vals = append(vals, s)
			}
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, s := range vals {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] && !hasOption(d.Options, s) {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// TickValue turns a ticked checkbox or consent answer into the value of a
// select or multiselect field with a single option (such as "Code of
// Conduct accepted: Yes"): the option, or for a multiselect a list of it.
// ok is false for an unticked box or a field it cannot fill.
func TickValue(d FieldDef, v any) (any, bool) {
	b, isBool := v.(bool)
	if !isBool || len(d.Options) != 1 || (d.Type != FieldSelect && d.Type != FieldMultiselect) {
		return nil, false
	}
	if !b {
		return nil, false
	}
	if d.Type == FieldMultiselect {
		return []string{d.Options[0].Value}, true
	}
	return d.Options[0].Value, true
}

// ---- deadline ----

// FormDeadline is the form's deadline; ok is false without one (or with
// one that does not parse, which ValidateForm refuses).
func FormDeadline(f Form) (time.Time, bool) {
	if strings.TrimSpace(f.Deadline) == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, f.Deadline)
	return t, err == nil
}

// FormClosed reports a form past its deadline at now.
func FormClosed(f Form, now time.Time) bool {
	t, ok := FormDeadline(f)
	return ok && !now.Before(t)
}

// FormEditable reports a form whose submitters may edit their answers
// through the private link: one with a deadline still ahead.
func FormEditable(f Form, now time.Time) bool {
	_, ok := FormDeadline(f)
	return ok && !FormClosed(f, now)
}

// aoe is Anywhere on Earth, UTC-12, the zone of conference deadlines.
var aoe = time.FixedZone("AoE", -12*3600)

// monthNames are the months as a date names them in each form language
// (Russian in the genitive: "2 января").
var monthNames = map[string][12]string{
	"en": {"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	"ru": {"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"},
	"de": {"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"},
	"fr": {"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"},
}

// DeadlineText is the deadline as a visitor reads it, in AoE, written the
// way the form's language writes a date (English for an unknown one).
// Pure.
func DeadlineText(t time.Time, lang string) string {
	t = t.In(aoe)
	lang = strings.ToLower(lang)
	months, ok := monthNames[lang]
	if !ok {
		lang, months = "en", monthNames["en"]
	}
	day, month, year, clock := t.Day(), months[t.Month()-1], t.Year(), t.Format("15:04")
	switch lang {
	case "de":
		return fmt.Sprintf("%d. %s %d, %s AoE", day, month, year, clock)
	case "fr":
		return fmt.Sprintf("%d %s %d à %s AoE", day, month, year, clock)
	}
	return fmt.Sprintf("%d %s %d, %s AoE", day, month, year, clock)
}

// closedWords are the default messages of a closed form.
var closedWords = map[string]string{
	"en": "This form closed on %s and takes no more submissions.",
	"ru": "Приём заявок закрыт %s.",
	"de": "Dieses Formular wurde am %s geschlossen und nimmt keine Einsendungen mehr an.",
	"fr": "Ce formulaire a été clos le %s et n'accepte plus de réponses.",
}

// ClosedMessage is what a closed form shows: its own message, or the
// default in its language with the deadline.
func ClosedMessage(f Form) string {
	if strings.TrimSpace(f.ClosedMessage) != "" {
		return f.ClosedMessage
	}
	t, _ := FormDeadline(f)
	w, ok := closedWords[strings.ToLower(f.Language)]
	if !ok {
		w = closedWords["en"]
	}
	return fmt.Sprintf(w, DeadlineText(t, f.Language))
}

// EditKey is the stored form of an edit link's token: its SHA-256.
func EditKey(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// ---- co-speakers ----

// MaxCoSpeakers is how many co-speakers a talk may name.
const MaxCoSpeakers = 4

const maxBioLen = 2000

// CoSpeakersOf reads a co-speakers answer: as stored ([]any of maps after
// a load, []map[string]any when fresh) or as posted.
func CoSpeakersOf(v any) []CoSpeaker {
	var out []CoSpeaker
	take := func(m map[string]any) {
		get := func(k string) string {
			s, _ := m[k].(string)
			return strings.TrimSpace(s)
		}
		c := CoSpeaker{Name: get("name"), Email: get("email"), Bio: get("bio")}
		if c.Name != "" || c.Email != "" || c.Bio != "" {
			out = append(out, c)
		}
	}
	switch x := v.(type) {
	case []map[string]any:
		for _, m := range x {
			take(m)
		}
	case []any:
		for _, e := range x {
			switch m := e.(type) {
			case map[string]any:
				take(m)
			case map[any]any:
				mm := map[string]any{}
				for k, v := range m {
					mm[fmt.Sprint(k)] = v
				}
				take(mm)
			}
		}
	case []CoSpeaker:
		out = append(out, x...)
	}
	return out
}

// coSpeakersAnswer is a list of co-speakers as an answer.
func coSpeakersAnswer(cs []CoSpeaker) []map[string]any {
	out := make([]map[string]any, 0, len(cs))
	for _, c := range cs {
		m := map[string]any{"name": c.Name}
		if c.Email != "" {
			m["email"] = c.Email
		}
		if c.Bio != "" {
			m["bio"] = c.Bio
		}
		out = append(out, m)
	}
	return out
}

// rawCoSpeakers reads the co-speakers of a submission body: a JSON list of
// objects under the key, or form-encoded key.N.name, key.N.email and
// key.N.bio for N from 0.
func rawCoSpeakers(raw map[string]any, key string) []CoSpeaker {
	if v, ok := raw[key]; ok {
		if cs := CoSpeakersOf(v); len(cs) > 0 {
			return cs
		}
	}
	var out []CoSpeaker
	for i := 0; i < MaxCoSpeakers+4; i++ {
		get := func(part string) string {
			vs := rawValues(raw[fmt.Sprintf("%s.%d.%s", key, i, part)])
			if len(vs) == 0 {
				return ""
			}
			return vs[0]
		}
		c := CoSpeaker{Name: get("name"), Email: get("email"), Bio: get("bio")}
		if c.Name != "" || c.Email != "" || c.Bio != "" {
			out = append(out, c)
		}
	}
	return out
}

// ---- the speakers in a blind review ----

// SpeakerEmails are the addresses of a submission's speakers: the
// answers to email fields and the co-speakers'.
func SpeakerEmails(f Form, x Submission) []string {
	var out []string
	for _, ff := range f.Fields {
		switch ff.Type {
		case FieldEmail:
			if s, ok := x.Answers[ff.Key].(string); ok && s != "" {
				out = append(out, s)
			}
		case FieldSpeakers:
			for _, c := range CoSpeakersOf(x.Answers[ff.Key]) {
				if c.Email != "" {
					out = append(out, c.Email)
				}
			}
		}
	}
	return out
}

// ReviewerConflict is a reviewer's conflict of interest with a talk: the
// one they declared, else one found because their address's domain is a
// speaker's (a free mail domain never counts).
func ReviewerConflict(x Submission, login, reviewerEmail string, speakerEmails []string) (Conflict, bool) {
	for _, c := range x.Conflicts {
		if strings.EqualFold(c.By, login) {
			return c, true
		}
	}
	dom := EmailDomain(reviewerEmail)
	if dom == "" || IsFreeMailDomain(dom) {
		return Conflict{}, false
	}
	for _, e := range speakerEmails {
		if strings.EqualFold(EmailDomain(e), dom) {
			return Conflict{By: login, Reason: "works at " + dom + ", like a speaker", Auto: true}, true
		}
	}
	return Conflict{}, false
}

// ---- decisions ----

// DefaultDecisionMail are the decision mails a form without its own
// sends.
func DefaultDecisionMail() DecisionMail {
	return DecisionMail{
		Accept: MailText{Subject: "{form}: your talk is accepted",
			Body: "Dear {name},\n\nthe program committee has accepted your talk \"{talk}\". Congratulations, and thank you for submitting it.\n\nWe will write to you shortly with the schedule and what we need from you before the event.\n\nThe program committee"},
		Reject: MailText{Subject: "{form}: our decision on your talk",
			Body: "Dear {name},\n\nthank you for submitting \"{talk}\". We received many more proposals than the program has room for, and the committee could not accept yours this time.\n\nWe hope to see you at the event and to read your proposals again.\n\nThe program committee"},
		Waitlist: MailText{Subject: "{form}: your talk is on the waiting list",
			Body: "Dear {name},\n\nthe program committee liked your talk \"{talk}\" and put it on the waiting list. If a slot opens, we will write to you at once.\n\nThe program committee"},
	}
}

// DecisionMailText is the subject and body of a decision's mail for a
// speaker and a talk, the form's own text where it has one.
func DecisionMailText(f Form, d Decision, name, talk string) (string, string) {
	def := DefaultDecisionMail()
	var own MailText
	var dm MailText
	switch d {
	case DecisionAccept:
		dm = def.Accept
		if f.DecisionMail != nil {
			own = f.DecisionMail.Accept
		}
	case DecisionReject:
		dm = def.Reject
		if f.DecisionMail != nil {
			own = f.DecisionMail.Reject
		}
	case DecisionWaitlist:
		dm = def.Waitlist
		if f.DecisionMail != nil {
			own = f.DecisionMail.Waitlist
		}
	}
	if strings.TrimSpace(own.Subject) != "" {
		dm.Subject = own.Subject
	}
	if strings.TrimSpace(own.Body) != "" {
		dm.Body = own.Body
	}
	if strings.TrimSpace(name) == "" {
		name = "speaker"
	}
	r := strings.NewReplacer("{name}", name, "{talk}", talk, "{form}", f.Title)
	return r.Replace(dm.Subject), r.Replace(dm.Body)
}

// ---- undoing a processed submission ----

// RecordPrint is a fingerprint of a record as stored: the SHA-256 of its
// YAML, which a reload does not change.
func RecordPrint(v any) string {
	b, err := yaml.Marshal(v)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

// UndoItem is one record a processed submission created: whether marking
// it spam may remove it, and why not when it may not.
type UndoItem struct {
	Kind   string `json:"kind"` // deal, lead, person, company, touch, note
	ID     string `json:"id"`
	Name   string `json:"name"`
	Remove bool   `json:"remove"`
	Why    string `json:"why,omitempty"`
}

// SubmissionUndo is what marking a processed submission spam may undo.
type SubmissionUndo struct {
	Items []UndoItem `json:"items"`
}

// Removable are the items the undo removes.
func (u SubmissionUndo) Removable() []UndoItem {
	var out []UndoItem
	for _, it := range u.Items {
		if it.Remove {
			out = append(out, it)
		}
	}
	return out
}

// PlanSubmissionUndo lists what a submission created and whether each may
// go: a record is removed only when the submission created it and nobody
// changed it or linked anything to it since (a note, a task, a mail, a
// file, another submission, another touch, another deal or person). The
// touch and the note the submission wrote always go.
func PlanSubmissionUndo(d Dataset, x Submission) SubmissionUndo {
	c := x.Created
	if c == nil {
		return SubmissionUndo{}
	}
	p := &undoPlanner{d: d, x: x, c: c, people: map[string]bool{}}
	if c.Deal && x.DealID != "" {
		p.dealItems()
	}
	if c.Person && x.PersonID != "" {
		p.personItem(x.PersonID, c.PersonPrint)
	}
	for _, id := range c.CoSpeakers {
		p.personItem(id, "")
	}
	if c.Company && x.CompanyID != "" {
		p.companyItems()
	}
	u := &p.u
	if c.TouchID != "" {
		for _, t := range d.Touches {
			if t.ID == c.TouchID {
				u.Items = append(u.Items, UndoItem{Kind: "touch", ID: t.ID, Name: t.Note, Remove: true})
			}
		}
	}
	if c.NoteID != "" {
		for _, n := range d.CRM.Notes {
			if n.ID == c.NoteID {
				u.Items = append(u.Items, UndoItem{Kind: "note", ID: n.ID, Name: firstLine(n.Body), Remove: true})
			}
		}
	}
	sort.SliceStable(u.Items, func(i, j int) bool { return undoOrder[u.Items[i].Kind] < undoOrder[u.Items[j].Kind] })
	return p.u
}

// undoPlanner holds the state of PlanSubmissionUndo: the dataset, the
// submission, what it created and the items found so far.
type undoPlanner struct {
	d        Dataset
	x        Submission
	c        *SubmissionCreated
	u        SubmissionUndo
	dealGone bool
	people   map[string]bool
}

// otherSubs reports another live submission that matches.
func (p *undoPlanner) otherSubs(match func(Submission) bool) bool {
	for _, s := range p.d.CRM.Submissions {
		if s.ID != p.x.ID && s.Status != SubmissionSpam && match(s) {
			return true
		}
	}
	return false
}

// linked says why a deal, a person or a company is linked to something the
// submission did not write: an activity, a note, mail, a file or a touch;
// "" when nothing is.
func (p *undoPlanner) linked(dealID, personID, companyID string) string {
	d, c := p.d, p.c
	hits := func(recDeal string, recPeople []string, recCompany string) bool {
		return (dealID != "" && recDeal == dealID) || (personID != "" && slices.Contains(recPeople, personID)) ||
			(companyID != "" && recCompany == companyID && dealID == "" && personID == "")
	}
	for _, a := range d.CRM.Activities {
		if hits(a.DealID, a.PersonIDs, a.CompanyID) {
			return "it has an activity"
		}
	}
	for _, n := range d.CRM.Notes {
		if n.ID != c.NoteID && hits(n.DealID, n.PersonIDs, n.CompanyID) {
			return "it has a note"
		}
	}
	for _, m := range d.CRM.Mail {
		if hits(m.DealID, m.PersonIDs, m.CompanyID) {
			return "it has mail"
		}
	}
	for _, f := range d.CRM.Files {
		if hits(f.DealID, f.PersonIDs, f.CompanyID) {
			return "it has a file"
		}
	}
	for _, t := range d.Touches {
		if t.ID == c.TouchID {
			continue
		}
		if (personID != "" && t.PersonID == personID) || (companyID != "" && t.CompanyID == companyID && personID == "" && dealID == "") {
			return "it has other touches"
		}
	}
	return ""
}

// keepDeal reports a deal that stays after the undo.
func (p *undoPlanner) keepDeal(id string) bool { return !p.dealGone || id != p.x.DealID }

// dealItems lists the deal or lead the submission opened.
func (p *undoPlanner) dealItems() {
	for _, dl := range p.d.CRM.Deals {
		if dl.ID != p.x.DealID {
			continue
		}
		kind := "deal"
		if dl.Status == DealLead {
			kind = "lead"
		}
		it := UndoItem{Kind: kind, ID: dl.ID, Name: dl.Title}
		switch {
		case p.c.DealPrint != "" && RecordPrint(dl) != p.c.DealPrint:
			it.Why = "it was changed since"
		case p.otherSubs(func(s Submission) bool { return s.DealID == dl.ID }):
			it.Why = "another submission was added to it"
		default:
			it.Why = p.linked(dl.ID, "", "")
		}
		it.Remove = it.Why == ""
		p.dealGone = it.Remove
		p.u.Items = append(p.u.Items, it)
	}
}

// personItem lists a person the submission created.
func (p *undoPlanner) personItem(id string, print string) {
	for _, x := range p.d.People {
		if x.ID != id {
			continue
		}
		it := UndoItem{Kind: "person", ID: x.ID, Name: x.Name}
		switch {
		case print != "" && RecordPrint(x) != print:
			it.Why = "the person was changed since"
		case p.otherSubs(func(s Submission) bool { return s.PersonID == x.ID }):
			it.Why = "the person sent another submission"
		}
		if it.Why == "" {
			for _, dl := range p.d.CRM.Deals {
				if p.keepDeal(dl.ID) && (dl.PrimaryPersonID == x.ID || slices.Contains(dl.PersonIDs, x.ID)) {
					it.Why = "the person is on another deal"
					break
				}
			}
		}
		if it.Why == "" {
			it.Why = p.linked("", x.ID, "")
		}
		it.Remove = it.Why == ""
		p.people[x.ID] = it.Remove
		p.u.Items = append(p.u.Items, it)
	}
}

// companyItems lists the company the submission created.
func (p *undoPlanner) companyItems() {
	for _, co := range p.d.Companies {
		if co.ID != p.x.CompanyID {
			continue
		}
		it := UndoItem{Kind: "company", ID: co.ID, Name: co.Name}
		switch {
		case p.c.CompanyPrint != "" && RecordPrint(co) != p.c.CompanyPrint:
			it.Why = "the company was changed since"
		case p.otherSubs(func(s Submission) bool { return s.CompanyID == co.ID }):
			it.Why = "the company has another submission"
		}
		if it.Why == "" {
			for _, x := range p.d.People {
				if x.CompanyID == co.ID && !p.people[x.ID] {
					it.Why = "other people work there"
					break
				}
			}
		}
		if it.Why == "" {
			for _, dl := range p.d.CRM.Deals {
				if p.keepDeal(dl.ID) && dl.CompanyID == co.ID {
					it.Why = "the company has another deal"
					break
				}
			}
		}
		if it.Why == "" {
			it.Why = p.linked("", "", co.ID)
		}
		it.Remove = it.Why == ""
		p.u.Items = append(p.u.Items, it)
	}
}

var undoOrder = map[string]int{"deal": 0, "lead": 0, "person": 1, "company": 2, "touch": 3, "note": 4}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len([]rune(s)) > 80 {
		s = string([]rune(s)[:80]) + "…"
	}
	return s
}
