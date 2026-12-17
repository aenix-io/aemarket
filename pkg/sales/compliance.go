package sales

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// The compliance rules of the mail the system sends: the legal basis of a
// person, the postal address of the footers, opt-out replies, hard SMTP
// refusals, the sending hold on bounce and complaint rates, soft-bounce
// counts and the opt-out line of sequence emails (docs/design/crm.md,
// "Campaigns: compliance").

// Basis is the legal ground for mailing a person.
type Basis string

// The legal bases.
const (
	// BasisConsent: the person agreed to marketing mail (a form, a
	// confirmed double opt-in, an import of a list that agreed).
	BasisConsent Basis = "consent"
	// BasisLegitimateInterest: a B2B contact we have a business
	// relationship with (an open or past deal).
	BasisLegitimateInterest Basis = "legitimate_interest"
	// BasisContract: a customer under contract.
	BasisContract Basis = "contract"
	// BasisNone: no ground; the person is never mailed.
	BasisNone Basis = "none"
)

// Bases lists the legal bases.
var Bases = []Basis{BasisConsent, BasisLegitimateInterest, BasisContract, BasisNone}

// Valid reports a known basis.
func (b Basis) Valid() bool {
	for _, x := range Bases {
		if b == x {
			return true
		}
	}
	return false
}

// LegalBasis is a person's recorded legal basis: what, from where
// ("import:<login>", "pipedrive", "manual:<login>", "form:<slug>") and when.
type LegalBasis struct {
	Basis  Basis  `yaml:"basis" json:"basis"`
	Source string `yaml:"source,omitempty" json:"source,omitempty"`
	At     string `yaml:"at,omitempty" json:"at,omitempty"`
	Note   string `yaml:"note,omitempty" json:"note,omitempty"`
}

// EffectiveBasis is the basis a person is mailed on: consent when they
// gave marketing consent, else their recorded basis, else none.
func (p Person) EffectiveBasis() Basis {
	if p.MarketingConsent() {
		return BasisConsent
	}
	if p.LegalBasis != nil && p.LegalBasis.Basis.Valid() {
		if p.LegalBasis.Basis == BasisConsent {
			// A consent basis from an import stands for the list's consent.
			return BasisConsent
		}
		return p.LegalBasis.Basis
	}
	return BasisNone
}

// HashEmail is the hex SHA-256 of a normalized address with a fixed
// prefix: what an erased person's suppression keeps instead of the
// address, so a later import or form cannot make them mailable again.
func HashEmail(email string) string {
	e := strings.ToLower(strings.TrimSpace(email))
	sum := sha256.Sum256([]byte("aemarket-suppression\x00" + e))
	return hex.EncodeToString(sum[:])
}

// ---- postal address ----

// ValidatePostalAddress checks the postal address of a mail footer: at
// least three lines (street, city with the postal code, country), the
// last a country's name or ISO code. Receivers and CAN-SPAM want a
// physical address a letter reaches.
func ValidatePostalAddress(s string) error {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) < 3 {
		return fmt.Errorf("write the address on at least three lines: street, city with the postal code, and the country")
	}
	for _, l := range lines {
		if len([]rune(l)) > 120 {
			return fmt.Errorf("the line %q is longer than 120 characters", l)
		}
	}
	if !IsCountry(lines[len(lines)-1]) {
		return fmt.Errorf("the last line %q is not a country; end the address with the country's name", lines[len(lines)-1])
	}
	if !strings.ContainsAny(lines[0], "0123456789") && !strings.ContainsAny(strings.Join(lines[:len(lines)-1], " "), "0123456789") {
		return fmt.Errorf("the address has no house number or postal code")
	}
	return nil
}

// IsCountry reports a country's English name, a common other name, or its
// ISO 3166 alpha-2 or alpha-3 code.
func IsCountry(s string) bool {
	k := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), ".")))
	_, ok := countrySet()[k]
	return ok
}

var countryIndex map[string]struct{}

func countrySet() map[string]struct{} {
	if countryIndex != nil {
		return countryIndex
	}
	m := map[string]struct{}{}
	for _, c := range countries {
		for _, n := range strings.Split(c, "|") {
			m[strings.ToLower(n)] = struct{}{}
		}
	}
	countryIndex = m
	return m
}

// countries: alpha-2|alpha-3|English name|other names.
var countries = []string{
	"AD|AND|Andorra", "AE|ARE|United Arab Emirates|UAE", "AF|AFG|Afghanistan", "AL|ALB|Albania", "AM|ARM|Armenia",
	"AO|AGO|Angola", "AR|ARG|Argentina", "AT|AUT|Austria|Österreich", "AU|AUS|Australia", "AZ|AZE|Azerbaijan",
	"BA|BIH|Bosnia and Herzegovina", "BB|BRB|Barbados", "BD|BGD|Bangladesh", "BE|BEL|Belgium|België|Belgique", "BG|BGR|Bulgaria",
	"BH|BHR|Bahrain", "BO|BOL|Bolivia", "BR|BRA|Brazil|Brasil", "BS|BHS|Bahamas", "BT|BTN|Bhutan", "BW|BWA|Botswana",
	"BY|BLR|Belarus", "BZ|BLZ|Belize", "CA|CAN|Canada", "CH|CHE|Switzerland|Schweiz|Suisse|Svizzera", "CI|CIV|Côte d'Ivoire|Ivory Coast",
	"CL|CHL|Chile", "CM|CMR|Cameroon", "CN|CHN|China", "CO|COL|Colombia", "CR|CRI|Costa Rica", "CU|CUB|Cuba",
	"CY|CYP|Cyprus", "CZ|CZE|Czech Republic|Czechia|Česko|Česká republika", "DE|DEU|Germany|Deutschland", "DK|DNK|Denmark|Danmark",
	"DO|DOM|Dominican Republic", "DZ|DZA|Algeria", "EC|ECU|Ecuador", "EE|EST|Estonia|Eesti", "EG|EGY|Egypt",
	"ES|ESP|Spain|España", "ET|ETH|Ethiopia", "FI|FIN|Finland|Suomi", "FR|FRA|France", "GB|GBR|United Kingdom|UK|Great Britain|England|Scotland|Wales|Northern Ireland",
	"GE|GEO|Georgia", "GH|GHA|Ghana", "GR|GRC|Greece", "GT|GTM|Guatemala", "HK|HKG|Hong Kong", "HN|HND|Honduras",
	"HR|HRV|Croatia|Hrvatska", "HU|HUN|Hungary|Magyarország", "ID|IDN|Indonesia", "IE|IRL|Ireland", "IL|ISR|Israel", "IN|IND|India",
	"IQ|IRQ|Iraq", "IR|IRN|Iran", "IS|ISL|Iceland", "IT|ITA|Italy|Italia", "JM|JAM|Jamaica", "JO|JOR|Jordan", "JP|JPN|Japan",
	"KE|KEN|Kenya", "KG|KGZ|Kyrgyzstan", "KH|KHM|Cambodia", "KR|KOR|South Korea|Korea", "KW|KWT|Kuwait", "KZ|KAZ|Kazakhstan",
	"LA|LAO|Laos", "LB|LBN|Lebanon", "LI|LIE|Liechtenstein", "LK|LKA|Sri Lanka", "LT|LTU|Lithuania|Lietuva", "LU|LUX|Luxembourg",
	"LV|LVA|Latvia|Latvija", "LY|LBY|Libya", "MA|MAR|Morocco", "MC|MCO|Monaco", "MD|MDA|Moldova", "ME|MNE|Montenegro",
	"MG|MDG|Madagascar", "MK|MKD|North Macedonia", "MN|MNG|Mongolia", "MO|MAC|Macao|Macau", "MT|MLT|Malta", "MU|MUS|Mauritius",
	"MX|MEX|Mexico|México", "MY|MYS|Malaysia", "MZ|MOZ|Mozambique", "NA|NAM|Namibia", "NG|NGA|Nigeria", "NI|NIC|Nicaragua",
	"NL|NLD|Netherlands|The Netherlands|Nederland|Holland", "NO|NOR|Norway|Norge", "NP|NPL|Nepal", "NZ|NZL|New Zealand", "OM|OMN|Oman",
	"PA|PAN|Panama", "PE|PER|Peru", "PH|PHL|Philippines", "PK|PAK|Pakistan", "PL|POL|Poland|Polska", "PR|PRI|Puerto Rico",
	"PT|PRT|Portugal", "PY|PRY|Paraguay", "QA|QAT|Qatar", "RO|ROU|Romania|România", "RS|SRB|Serbia|Srbija", "RU|RUS|Russia|Russian Federation",
	"RW|RWA|Rwanda", "SA|SAU|Saudi Arabia", "SE|SWE|Sweden|Sverige", "SG|SGP|Singapore", "SI|SVN|Slovenia|Slovenija",
	"SK|SVK|Slovakia|Slovensko", "SM|SMR|San Marino", "SN|SEN|Senegal", "SV|SLV|El Salvador", "SY|SYR|Syria", "TH|THA|Thailand",
	"TJ|TJK|Tajikistan", "TM|TKM|Turkmenistan", "TN|TUN|Tunisia", "TR|TUR|Turkey|Türkiye", "TW|TWN|Taiwan", "TZ|TZA|Tanzania",
	"UA|UKR|Ukraine", "UG|UGA|Uganda", "US|USA|United States|United States of America|U.S.A.|U.S.", "UY|URY|Uruguay",
	"UZ|UZB|Uzbekistan|Oʻzbekiston", "VA|VAT|Vatican City|Holy See", "VE|VEN|Venezuela", "VN|VNM|Vietnam|Viet Nam", "YE|YEM|Yemen",
	"ZA|ZAF|South Africa", "ZM|ZMB|Zambia", "ZW|ZWE|Zimbabwe",
}

// ---- consent versions ----

// FormConsentVersion is the version of a form's consent wording: the
// first 16 hex digits of the SHA-256 of its consent fields' keys and
// labels in order. A changed label is a new version, so a consent record
// proves which wording the person saw.
func FormConsentVersion(f Form) string {
	h := sha256.New()
	for _, ff := range f.Fields {
		if ff.Type != FieldConsent {
			continue
		}
		fmt.Fprintf(h, "%s\x00%s\x00", ff.Key, strings.TrimSpace(ff.Label))
	}
	fmt.Fprintf(h, "marketing=%t", f.Marketing)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// DoubleOptInOn reports a form whose marketing consent needs the
// confirmation link; unset is on.
func (f Form) DoubleOptInOn() bool { return f.DoubleOptIn == nil || *f.DoubleOptIn }

// ---- opt-out replies ----

// optOutPhrases are what a person writes to stop the mail, in the
// languages the team mails in. They are matched on the reply's subject and
// its first lines (the snippet), lower case.
var optOutPhrases = []string{
	// English
	"unsubscribe", "remove me", "take me off", "opt out", "opt-out", "do not contact", "don't contact", "dont contact",
	"do not email", "don't email", "stop emailing", "stop sending", "stop mailing", "no more emails", "remove my email",
	"remove my address", "delete my data", "delete my email", "stop contacting",
	// Russian
	"отпишите", "отписаться", "отпишись", "не пишите", "не писать мне", "больше не пишите", "удалите меня", "удалите мой",
	"уберите меня", "исключите меня", "прекратите рассылку", "не присылайте", "не беспокойте",
	// German
	"abmelden", "abbestellen", "austragen", "keine e-mails mehr", "keine emails mehr", "nicht mehr kontaktieren",
	"nicht mehr anschreiben", "entfernen sie mich", "löschen sie mich",
	// French
	"désabonner", "desabonner", "désinscrire", "desinscrire", "ne plus recevoir", "ne me contactez plus", "retirez-moi",
	// Spanish
	"darme de baja", "dar de baja", "no me contacten", "no me escriban", "eliminarme", "quitarme de la lista",
	// Italian
	"disiscrivi", "cancellami", "non contattatemi", "non scrivetemi",
	// Portuguese
	"descadastrar", "não me contate", "nao me contate", "remover meu e-mail",
	// Dutch
	"afmelden", "uitschrijven", "geen e-mails meer",
	// Polish
	"wypisz mnie", "nie kontaktuj", "usuńcie mnie",
	// Czech
	"odhlásit", "odhlaste mě", "nekontaktujte mě",
	// Ukrainian
	"відпишіть", "не пишіть",
}

// IsOptOutReply reports a reply that asks not to be mailed any more.
func IsOptOutReply(subject, snippet string) bool {
	text := strings.ToLower(subject + "\n" + snippet)
	for _, p := range optOutPhrases {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}

// ---- SMTP refusals ----

var enhancedCode = regexp.MustCompile(`\b5\.(\d{1,3})\.(\d{1,3})\b`)

// HardRefusal reports an SMTP refusal that means the address does not
// exist or is disabled: an enhanced status 5.1.1 (bad mailbox), 5.1.10
// (null MX), 5.2.1 (mailbox disabled), 5.1.0 or 5.1.2 (bad address or
// domain), or a 550/551/553 reply that says the user is unknown when no
// enhanced code is given. A policy refusal (5.7.x) is not one: the address
// exists.
func HardRefusal(detail string) bool {
	d := strings.ToLower(detail)
	if m := enhancedCode.FindStringSubmatch(d); m != nil {
		switch m[1] + "." + m[2] {
		case "1.0", "1.1", "1.2", "1.10", "2.1":
			return true
		}
		return false
	}
	if strings.Contains(d, "550") || strings.Contains(d, "551") || strings.Contains(d, "553") {
		for _, w := range []string{"user unknown", "unknown user", "no such user", "mailbox unavailable", "does not exist",
			"mailbox not found", "recipient rejected", "invalid recipient", "account disabled", "mailbox disabled"} {
			if strings.Contains(d, w) {
				return true
			}
		}
	}
	return false
}

// ---- the sending hold ----

// HoldSettings are the rates over the latest sends that warn and that
// hold all campaign sending until an admin resumes it.
type HoldSettings struct {
	// WindowSends is how many of the latest campaign messages the rates
	// are measured over.
	WindowSends       int     `yaml:"window_sends" json:"window_sends"`
	WarnBounceRate    float64 `yaml:"warn_bounce_rate" json:"warn_bounce_rate"`
	HoldBounceRate    float64 `yaml:"hold_bounce_rate" json:"hold_bounce_rate"`
	WarnComplaintRate float64 `yaml:"warn_complaint_rate" json:"warn_complaint_rate"`
	HoldComplaintRate float64 `yaml:"hold_complaint_rate" json:"hold_complaint_rate"`
}

// DefaultHoldSettings follow Gmail's and Yahoo's sender rules: complaints
// under 0.1% (warn) and never at 0.3% (hold); bounces under 2% (warn),
// hold at 5%; over the latest 500 sends.
func DefaultHoldSettings() HoldSettings {
	return HoldSettings{WindowSends: 500, WarnBounceRate: 0.02, HoldBounceRate: 0.05, WarnComplaintRate: 0.001, HoldComplaintRate: 0.003}
}

// Normalized fills unset or invalid values with the defaults; a warning
// level above its hold level is lowered to it.
func (h HoldSettings) Normalized() HoldSettings {
	d := DefaultHoldSettings()
	if h.WindowSends <= 0 {
		h.WindowSends = d.WindowSends
	}
	fix := func(v *float64, def float64) {
		if *v <= 0 || *v >= 1 {
			*v = def
		}
	}
	fix(&h.WarnBounceRate, d.WarnBounceRate)
	fix(&h.HoldBounceRate, d.HoldBounceRate)
	fix(&h.WarnComplaintRate, d.WarnComplaintRate)
	fix(&h.HoldComplaintRate, d.HoldComplaintRate)
	if h.WarnBounceRate > h.HoldBounceRate {
		h.WarnBounceRate = h.HoldBounceRate
	}
	if h.WarnComplaintRate > h.HoldComplaintRate {
		h.WarnComplaintRate = h.HoldComplaintRate
	}
	return h
}

// SendingState is the sender's hold: set by the sender loop when a rate
// crosses its hold level, cleared only by an admin's resume, which also
// starts a new measuring window (the sends before it no longer count).
type SendingState struct {
	HeldAt       string `yaml:"held_at,omitempty" json:"held_at,omitempty"`
	HeldReason   string `yaml:"held_reason,omitempty" json:"held_reason,omitempty"`
	ResumedAt    string `yaml:"resumed_at,omitempty" json:"resumed_at,omitempty"`
	ResumedBy    string `yaml:"resumed_by,omitempty" json:"resumed_by,omitempty"`
	ResumeReason string `yaml:"resume_reason,omitempty" json:"resume_reason,omitempty"`
	// WarnedAt is when the admins were last told of a rate over its
	// warning level, so the bell gets one entry a day at most.
	WarnedAt string `yaml:"warned_at,omitempty" json:"warned_at,omitempty"`
}

// Held reports a hold in force.
func (s SendingState) Held() bool { return s.HeldAt != "" }

// SendWindow is the latest sends and their outcomes.
type SendWindow struct {
	Sent          int     `json:"sent"`
	Bounced       int     `json:"bounced"`
	Complained    int     `json:"complained"`
	BounceRate    float64 `json:"bounce_rate"`
	ComplaintRate float64 `json:"complaint_rate"`
}

// LatestSends measures the latest n campaign messages sent after since
// (RFC 3339; empty is from the start): hard bounces (the relay's and SMTP
// refusals of unknown users) and complaints over the messages.
func LatestSends(campaigns []Campaign, since string, n int) SendWindow {
	var rs []RecipientResult
	for _, c := range campaigns {
		for _, r := range c.Recipients {
			if left(r) && r.At != "" && (since == "" || r.At > since) {
				rs = append(rs, r)
			}
		}
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].At > rs[j].At })
	if n > 0 && len(rs) > n {
		rs = rs[:n]
	}
	var w SendWindow
	for _, r := range rs {
		w.Sent++
		switch r.Status {
		case RecipientBouncedHard:
			w.Bounced++
		case RecipientComplained:
			w.Complained++
		}
	}
	if w.Sent > 0 {
		w.BounceRate = float64(w.Bounced) / float64(w.Sent)
		w.ComplaintRate = float64(w.Complained) / float64(w.Sent)
	}
	return w
}

// HoldLevel is what the rates call for.
type HoldLevel string

// The levels.
const (
	LevelOK   HoldLevel = ""
	LevelWarn HoldLevel = "warn"
	LevelHold HoldLevel = "hold"
)

// CheckRates says whether the window's rates warn or hold, and why in
// words.
func CheckRates(w SendWindow, h HoldSettings) (HoldLevel, string) {
	h = h.Normalized()
	if w.Sent == 0 {
		return LevelOK, ""
	}
	pct := func(x float64) string {
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", x*100), "0"), ".") + "%"
	}
	var holds, warns []string
	switch {
	case w.ComplaintRate >= h.HoldComplaintRate:
		holds = append(holds, fmt.Sprintf("complaints are at %s of the latest %d messages (the hold level is %s)", pct(w.ComplaintRate), w.Sent, pct(h.HoldComplaintRate)))
	case w.ComplaintRate >= h.WarnComplaintRate:
		warns = append(warns, fmt.Sprintf("complaints are at %s of the latest %d messages (keep them under %s)", pct(w.ComplaintRate), w.Sent, pct(h.WarnComplaintRate)))
	}
	switch {
	case w.BounceRate >= h.HoldBounceRate:
		holds = append(holds, fmt.Sprintf("hard bounces are at %s of the latest %d messages (the hold level is %s)", pct(w.BounceRate), w.Sent, pct(h.HoldBounceRate)))
	case w.BounceRate >= h.WarnBounceRate:
		warns = append(warns, fmt.Sprintf("hard bounces are at %s of the latest %d messages (keep them under %s)", pct(w.BounceRate), w.Sent, pct(h.WarnBounceRate)))
	}
	if len(holds) > 0 {
		return LevelHold, strings.Join(append(holds, warns...), "; ")
	}
	if len(warns) > 0 {
		return LevelWarn, strings.Join(warns, "; ")
	}
	return LevelOK, ""
}

// ---- soft bounces ----

// DefaultSoftBounceLimit is how many soft bounces in a row suppress an
// address.
const DefaultSoftBounceLimit = 3

// SoftBouncesInARow counts the latest campaign messages to an address that
// bounced softly, newest first, until one that did not.
func SoftBouncesInARow(campaigns []Campaign, email string) int {
	var rs []RecipientResult
	for _, c := range campaigns {
		for _, r := range c.Recipients {
			if strings.EqualFold(r.Email, email) && left(r) {
				rs = append(rs, r)
			}
		}
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].At > rs[j].At })
	n := 0
	for _, r := range rs {
		if r.Status != RecipientBouncedSoft {
			break
		}
		n++
	}
	return n
}

// ---- sequence emails ----

// DefaultOptOutLine is the opt-out line of sequence emails; the server
// puts the person's unsubscribe link for {{unsubscribe_url}}.
const DefaultOptOutLine = "If you would rather not hear from us, reply \"unsubscribe\" or open " + UnsubscribePlaceholder + "."

var optOutMarkers = []string{UnsubscribePlaceholder, "{{ unsubscribe_url }}", "unsubscribe", "opt out", "opt-out",
	"reply stop", "reply \"stop\"", "rather not hear", "no longer hear", "stop hearing", "отписаться", "отпишитесь", "отписка",
	"не хотите получать", "abmelden", "abbestellen"}

// TemplateOptOutMissing reports a sequence template that would go out with
// no way to stop the mail: the footer is off and the body has neither the
// unsubscribe link nor an opt-out line.
func TemplateOptOutMissing(body string, footerOn bool) bool {
	if footerOn {
		return false
	}
	b := strings.ToLower(body)
	for _, m := range optOutMarkers {
		if strings.Contains(b, strings.ToLower(m)) {
			return false
		}
	}
	return true
}

// SequenceFooter is the plain-text footer of a sequence email: the
// opt-out line with the link (or without the link part when there is
// none), the company and the postal address.
func SequenceFooter(line, unsubscribeURL, company, postal string) string {
	if strings.TrimSpace(line) == "" {
		line = DefaultOptOutLine
	}
	if unsubscribeURL == "" {
		// Without a link the reply is the way out; ClassifyReply and
		// IsOptOutReply act on it.
		if strings.Contains(line, UnsubscribePlaceholder) {
			line = "If you would rather not hear from us, reply \"unsubscribe\"."
		}
	} else {
		line = strings.ReplaceAll(line, UnsubscribePlaceholder, unsubscribeURL)
	}
	parts := []string{"--", line}
	var addr []string
	if c := strings.TrimSpace(company); c != "" {
		addr = append(addr, c)
	}
	for _, l := range strings.Split(strings.TrimSpace(postal), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			addr = append(addr, l)
		}
	}
	if len(addr) > 0 {
		parts = append(parts, strings.Join(addr, ", "))
	}
	return strings.Join(parts, "\n")
}

// ---- seed tests ----

// SeedResult is one seed-list message of a campaign: sent to an inbox the
// owner checks by hand, with what the relay reported. Where the message
// landed (inbox or spam) only the inbox shows.
type SeedResult struct {
	Email     string          `yaml:"email" json:"email"`
	MessageID string          `yaml:"message_id,omitempty" json:"message_id,omitempty"`
	SentAt    string          `yaml:"sent_at" json:"sent_at"`
	Status    RecipientStatus `yaml:"status" json:"status"`
	EventAt   string          `yaml:"event_at,omitempty" json:"event_at,omitempty"`
	Error     string          `yaml:"error,omitempty" json:"error,omitempty"`
	Clicked   bool            `yaml:"clicked,omitempty" json:"clicked,omitempty"`
}

// MaxSeeds is the most seed addresses a test goes to.
const MaxSeeds = 10
