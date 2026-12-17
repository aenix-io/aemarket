package pdimport

import (
	"math"
	"mime"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// The decision tables of the mapping. Each is a pure function with a
// table test.

// stageKinds is the stage kind by the Pipedrive stage's name, lower-cased
// and trimmed: "Declined" (the partner program) and "Lost" close a deal as
// lost; every other stage, "Клиент" and "Active partner" included, stays
// open, because the Pipedrive deals standing in them are still open deals
// (a won deal is closed by its status, not by its stage).
var stageKinds = map[string]sales.StageKind{
	"declined": sales.StageLost,
	"lost":     sales.StageLost,
}

// StageKind is the kind a Pipedrive stage becomes.
func StageKind(name string) sales.StageKind {
	if k, ok := stageKinds[strings.ToLower(strings.TrimSpace(name))]; ok {
		return k
	}
	return sales.StageOpen
}

// StageProbabilities reports whether a pipeline's stage probabilities are
// meaningful: the pipeline has deal probability switched on and its
// stages do not all carry Pipedrive's default of 100. Otherwise every
// stage gets 0, so the forecast does not count every open deal in full.
func StageProbabilities(p PDPipeline, stages []PDStage) bool {
	if !p.DealProbability {
		return false
	}
	for _, s := range stages {
		if s.DealProbability != 100 {
			return true
		}
	}
	return false
}

// DefaultProbabilities gives the stages of a pipeline without meaningful
// probabilities a ladder by their order: the open stages rise evenly from
// 10% to 90% in steps of 5, a won stage gets 100 and a lost one 0. A stage
// already on record keeps the probability set in aemarket; this only
// fills the stages seen for the first time, so the weighted pipeline is
// not zero from the start.
func DefaultProbabilities(stages []PDStage) map[Int]int {
	out := map[Int]int{}
	var open []PDStage
	for _, s := range stages {
		switch StageKind(s.Name) {
		case sales.StageWon:
			out[s.ID] = 100
		case sales.StageLost:
			out[s.ID] = 0
		default:
			open = append(open, s)
		}
	}
	for i, s := range open {
		p := 50
		if len(open) > 1 {
			p = 10 + int(math.Round(float64(i)*80/float64(len(open)-1)/5))*5
		}
		out[s.ID] = p
	}
	return out
}

// PartnerPipeline reports a pipeline of the partner work ("Partner
// Program", "NVIDIA Партнеры").
func PartnerPipeline(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "partner") || strings.Contains(n, "партнер") || strings.Contains(n, "партнёр")
}

// lostRules map a free-text lost reason onto the managed list, first
// match wins; the original text is kept in the deal's lost note.
var lostRules = []struct {
	re     *regexp.Regexp
	reason string
}{
	{regexp.MustCompile(`не\s+(выход(ят|ит)|идут|выйти)\s+на\s+(связь|контакт)|не\s+отвечает|no\s+response|not\s+responding`), "No response"},
	{regexp.MustCompile(`дубл|^double$|duplicate`), "Duplicate"},
	{regexp.MustCompile(`^(тест|test)([^\p{L}]|$)|тестов`), "Test"},
	{regexp.MustCompile(`нерелев(а|ан)тн|not\s+a\s+fit|irrelevant`), "Not a fit"},
	{regexp.MustCompile(`друг(ое|ого|ой)\s+(решени|провайдер)|сво[её]\s+решени|не\s+будут\s+слезать|мигрируют\s+на|остановились\s+на|внедрили|есть\s+платф|chose|competitor`), "Chose a competitor"},
	{regexp.MustCompile(`бюджет|budget`), "No budget"},
	{regexp.MustCompile(`hold|холд|не\s+(интересно|актуально)\s+на\s+данном|долгая\s+сделка|перенос|no\s+show|timing`), "Timing"},
	{regexp.MustCompile(`не\s+лид|нет\s+компании|нет\s+(клиентов|релев|подходящ)|нет\s+интереса|неактуально|не\s+интересно|скаммер|не\s+sql|nsql|ошибка`), "Not a fit"},
}

// LostReason maps a Pipedrive lost reason onto the managed list of
// sales.DefaultLists().LostReasons: "не выходят на связь", "не отвечает"
// are No response; "дубль" Duplicate; "тест" Test; "нерелеватный лид" Not
// a fit; "Declined" Partner declined in a partner pipeline and Not a fit
// elsewhere; anything else Other. Empty stays empty.
func LostReason(text string, partner bool) string {
	t := strings.ToLower(strings.TrimSpace(text))
	if t == "" {
		return ""
	}
	if t == "declined" {
		if partner {
			return "Partner declined"
		}
		return "Not a fit"
	}
	for _, r := range lostRules {
		if r.re.MatchString(t) {
			return r.reason
		}
	}
	return "Other"
}

// Source is where a deal came from, read from its pipeline's name and,
// when the pipeline says nothing, from Pipedrive's origin: Inbound…
// pipelines are inbound, Dream 100 dream100, Интеграторы integrator, the
// partner pipelines partner, Cozystack Tour and the AenixCon CFP event,
// the course training; a web form elsewhere is inbound, the rest other.
func Source(pipeline, origin string) string {
	n := strings.ToLower(strings.TrimSpace(pipeline))
	switch {
	case strings.HasPrefix(n, "inbound"):
		return "inbound"
	case strings.Contains(n, "dream 100") || strings.Contains(n, "dream100"):
		return "dream100"
	case strings.Contains(n, "интегратор") || strings.Contains(n, "integrator"):
		return "integrator"
	case PartnerPipeline(n):
		return "partner"
	case strings.Contains(n, "cozystack tour") || strings.Contains(n, "aenixcon") || strings.Contains(n, "cfp"):
		return "event"
	case strings.Contains(n, "course"):
		return "training"
	}
	if strings.EqualFold(origin, "WebForms") {
		return "inbound"
	}
	return "other"
}

// DealType is the deal type a pipeline implies, "" when it implies none.
func DealType(pipeline string) string {
	switch Source(pipeline, "") {
	case "partner":
		return "partner"
	case "event":
		return "event"
	case "training":
		return "training"
	}
	return ""
}

// ActivityKind maps a Pipedrive activity type's key onto an activity kind;
// ok is false for a custom type, which becomes a task.
func ActivityKind(key string) (sales.ActivityKind, bool) {
	k := sales.ActivityKind(strings.ToLower(strings.TrimSpace(key)))
	for _, x := range sales.ActivityKinds {
		if k == x {
			return k, true
		}
	}
	return sales.ActivityTask, false
}

// fieldTypes maps Pipedrive field types onto ours.
var fieldTypes = map[string]sales.FieldType{
	"varchar":         sales.FieldText,
	"varchar_auto":    sales.FieldText,
	"varchar_options": sales.FieldSelect,
	"text":            sales.FieldTextarea,
	"enum":            sales.FieldSelect,
	"set":             sales.FieldMultiselect,
	"date":            sales.FieldDate,
	"daterange":       sales.FieldText,
	"time":            sales.FieldText,
	"timerange":       sales.FieldText,
	"double":          sales.FieldNumber,
	"int":             sales.FieldNumber,
	"monetary":        sales.FieldMoney,
	"phone":           sales.FieldPhone,
	"address":         sales.FieldTextarea,
	"user":            sales.FieldText,
	"org":             sales.FieldCompany,
	"people":          sales.FieldPerson,
	"boolean":         sales.FieldCheckbox,
}

// FieldType maps a Pipedrive field type onto ours; ok is false for a type
// the table does not know, which becomes text.
func FieldType(t string) (sales.FieldType, bool) {
	ft, ok := fieldTypes[t]
	if !ok {
		return sales.FieldText, false
	}
	return ft, true
}

// The time formats Pipedrive writes.
var timeLayouts = []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"}

// parseTime reads any of Pipedrive's timestamps, all in UTC.
func parseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, l := range timeLayouts {
		if t, err := time.ParseInLocation(l, s, time.UTC); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// Stamp is a Pipedrive timestamp as RFC 3339 in UTC, "" when unreadable.
func Stamp(s string) string {
	t, ok := parseTime(s)
	if !ok {
		return ""
	}
	return t.Format(time.RFC3339)
}

// Day is a Pipedrive date or timestamp as YYYY-MM-DD, "" when unreadable.
func Day(s string) string {
	t, ok := parseTime(s)
	if !ok {
		return ""
	}
	return t.Format("2006-01-02")
}

// clock is "HH:MM" of a Pipedrive time ("08:00", "08:00:00"), "" if none.
func clock(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 5 && s[2] == ':' {
		return s[:5]
	}
	return ""
}

// minutes reads a duration "HH:MM" (or "HH:MM:SS") as minutes.
func minutes(s string) int {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) < 2 {
		return 0
	}
	h, m := atoi(parts[0]), atoi(parts[1])
	if h < 0 || m < 0 {
		return 0
	}
	return h*60 + m
}

func atoi(s string) int {
	n := 0
	if s == "" {
		return -1
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return -1
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// MIMEType is a file's type from its name, "application/octet-stream"
// when the extension is unknown.
func MIMEType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".pdf":
		return "application/pdf"
	case ".ics":
		return "text/calendar"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	}
	if t := mime.TypeByExtension(ext); t != "" {
		if i := strings.Index(t, ";"); i > 0 {
			t = t[:i]
		}
		return t
	}
	return "application/octet-stream"
}

// LocalDue is an activity's due day and time of day in loc. Pipedrive
// keeps due_date and due_time in UTC; aemarket keeps the wall-clock day
// and time of the workspace's zone, so a call at 23:00 UTC in summer is
// due at 01:00 the next day in Madrid. Without a time of day the date is
// a calendar day and stays as it is.
func LocalDue(date, hhmm string, loc *time.Location) (string, string) {
	day, at := Day(date), clock(hhmm)
	if day == "" || at == "" || loc == nil {
		return day, at
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", day+" "+at, time.UTC)
	if err != nil {
		return day, at
	}
	t = t.In(loc)
	return t.Format("2006-01-02"), t.Format("15:04")
}

var testWord = regexp.MustCompile(`(?i)(^|[^\pL\pN])(test|тест)([^\pL\pN]|$)|delete\s*me|удалить`)

// TestRecordName reports a name that marks a test record ("TEST Claude -
// delete me", "Test company"): such a company never decides which company
// a mail thread belongs to, and such a person is never merged into a real
// one.
func TestRecordName(name string) bool {
	return testWord.MatchString(name)
}

// PersonNameKey is the comparable form of a person's name: lower case,
// without diacritics and punctuation, words in their order.
func PersonNameKey(name string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(t, name)
	if err != nil {
		folded = name
	}
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(folded), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		words = append(words, w)
	}
	return strings.Join(words, " ")
}
