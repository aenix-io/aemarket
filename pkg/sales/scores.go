package sales

import (
	"math"
	"strings"
	"time"
	"unicode"
)

// Scores: the two axes of the map and the size of its nodes, all 0–100 and
// derived on read. Warmth is the relationship, from our touches and their
// responses; interest is their public activity about our kind of product,
// from signals only; size is a company's head count (or revenue) and a
// person's seniority. Design: docs/design/sales.md, "Scores".

// Seniority is the level of a person's role.
type Seniority string

// The seniorities, most senior first.
const (
	SeniorityCSuite   Seniority = "c_suite"
	SeniorityVP       Seniority = "vp"
	SeniorityHead     Seniority = "head"
	SeniorityDirector Seniority = "director"
	SeniorityManager  Seniority = "manager"
	SenioritySenior   Seniority = "senior"
	SeniorityEntry    Seniority = "entry"
)

// Seniorities lists the levels, most senior first.
var Seniorities = []Seniority{SeniorityCSuite, SeniorityVP, SeniorityHead, SeniorityDirector, SeniorityManager, SenioritySenior, SeniorityEntry}

// Valid reports whether s is empty or a known level.
func (s Seniority) Valid() bool {
	if s == "" {
		return true
	}
	for _, x := range Seniorities {
		if s == x {
			return true
		}
	}
	return false
}

// NormalizeSeniority reads Apollo's Seniority column (owner, founder,
// c_suite, partner, vp, head, director, manager, senior, entry, intern) or a
// level typed by hand; "" for anything else.
func NormalizeSeniority(s string) Seniority {
	k := strings.ToLower(strings.TrimSpace(s))
	k = strings.NewReplacer("-", "_", " ", "_").Replace(k)
	switch k {
	case "c_suite", "csuite", "owner", "founder":
		return SeniorityCSuite
	case "vp", "partner":
		return SeniorityVP
	case "head":
		return SeniorityHead
	case "director":
		return SeniorityDirector
	case "manager":
		return SeniorityManager
	case "senior":
		return SenioritySenior
	case "entry", "intern":
		return SeniorityEntry
	}
	return ""
}

// The title keywords, checked from the most senior level down, so "Senior
// Director" is a director. Words match whole: "Directory" is no director,
// "Doctoral" no CTO.
var seniorityWords = []struct {
	level   Seniority
	words   []string
	phrases []string
}{
	{SeniorityCSuite, []string{"ceo", "cto", "cio", "ciso", "coo", "cfo", "cpo", "cmo", "founder", "cofounder", "chief", "president"}, nil},
	{SeniorityVP, []string{"vp", "svp", "evp", "avp"}, []string{"vice president"}},
	{SeniorityHead, nil, []string{"head of"}},
	{SeniorityDirector, []string{"director"}, nil},
	{SeniorityManager, []string{"manager", "lead"}, nil},
	{SenioritySenior, []string{"principal", "senior", "staff", "sr"}, nil},
}

// InferSeniority reads a level from a job title; "" when no keyword says.
func InferSeniority(title string) Seniority {
	low := strings.ToLower(title)
	words := strings.FieldsFunc(low, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	joined := " " + strings.Join(words, " ") + " "
	has := map[string]bool{}
	for _, w := range words {
		has[w] = true
	}
	for _, x := range seniorityWords {
		// "Vice President" is a VP, not a president: phrases first.
		for _, p := range x.phrases {
			if strings.Contains(joined, " "+p+" ") {
				return x.level
			}
		}
		for _, w := range x.words {
			if w == "president" && strings.Contains(joined, " vice president ") {
				continue
			}
			if has[w] {
				return x.level
			}
		}
	}
	return ""
}

// PersonLevel is a person's seniority: their own, else inferred from the
// title (inferred is true then); "" when neither says.
func PersonLevel(p Person) (Seniority, bool) {
	if p.Seniority != "" {
		return p.Seniority, false
	}
	if s := InferSeniority(p.Title); s != "" {
		return s, true
	}
	return "", false
}

// SenioritySize is a person's size on the map, from their level.
func SenioritySize(s Seniority) float64 {
	switch s {
	case SeniorityCSuite:
		return 100
	case SeniorityVP:
		return 85
	case SeniorityHead:
		return 70
	case SeniorityDirector:
		return 60
	case SeniorityManager:
		return 45
	case SenioritySenior:
		return 30
	case SeniorityEntry:
		return 15
	}
	return 25
}

// CompanySize is a company's size on the map: from the head count on a log
// scale (10 people → 10, 100 000 → 100), else from the revenue ($1M → 10,
// $10B → 100), else medium (50).
func CompanySize(c Company) float64 {
	scale := func(v, lo float64) float64 {
		f := (math.Log10(v) - lo) / 4
		return round1(10 + 90*math.Max(0, math.Min(1, f)))
	}
	switch {
	case c.Employees > 0:
		return scale(float64(c.Employees), 1)
	case c.RevenueUSD > 0:
		return scale(float64(c.RevenueUSD), 6)
	}
	return 50
}

// Warmth: the base of each stage, and the floor quiet decay never goes
// under — the base of the stage before.
const (
	warmthDecayMax     = 20
	warmthPageBonus    = 3
	warmthPeopleBonus  = 5
	warmthPageWindow   = 30
	warmthWarmingStart = 10
	warmthPerTouch     = 3
	warmthTouchCap     = 5
	warmthPerReaction  = 6
	warmthReactionCap  = 3
	warmthWarmingMax   = 39
)

var stageWarmth = map[PersonStage]float64{
	StageCold: 0, StageReady: 40, StageInvited: 45, StageConnected: 55, StageGuest: 65,
	StagePitched: 70, StageReplied: 80, StageCommercial: 92,
}

// StageBase is the warmth of a stage before any decay; warming grows with
// our public touches (3 each, five at most) and their reactions (6 each,
// three at most), and stays under ready's 40.
func StageBase(stage PersonStage, ours, reactions int) float64 {
	if stage == StageWarming {
		w := warmthWarmingStart + warmthPerTouch*min(ours, warmthTouchCap) + warmthPerReaction*min(reactions, warmthReactionCap)
		return float64(min(w, warmthWarmingMax))
	}
	return stageWarmth[stage]
}

// stageFloor is the lowest warmth quiet decay leaves a stage at: the base
// of the stage before (warming's the least of it, ten).
func stageFloor(stage PersonStage) float64 {
	r := stage.Rank()
	if r <= 1 {
		return 0
	}
	prev := PersonStages[r-1]
	if prev == StageWarming {
		return warmthWarmingStart
	}
	return stageWarmth[prev]
}

// PersonWarmth is a person's warmth: the stage's base, less one per quiet
// day from staleDays on (twenty at most, never under the previous stage's
// base); a hundred once their company is in Pipedrive and they answered
// commercially.
func PersonWarmth(stage PersonStage, ours, reactions int, quietDays *int, staleDays int, pushed bool) float64 {
	if pushed && stage == StageCommercial {
		return 100
	}
	w := StageBase(stage, ours, reactions)
	if quietDays != nil && *quietDays >= staleDays && stage != StageCold {
		decay := float64(min(*quietDays-staleDays+1, warmthDecayMax))
		w = math.Max(w-decay, stageFloor(stage))
	}
	return w
}

// CompanyWarmth is a company's: the warmest of its current people, five
// more when two or more are at warming or beyond, three more for a
// company-page touch within thirty days, at most a hundred; a hundred once
// in Pipedrive.
func CompanyWarmth(people []PersonView, pageTouch, pushed bool) float64 {
	if pushed {
		return 100
	}
	w, engaged := 0.0, 0
	for _, p := range people {
		w = math.Max(w, p.Warmth)
		if p.Stage.Rank() >= StageWarming.Rank() {
			engaged++
		}
	}
	if engaged >= 2 {
		w += warmthPeopleBonus
	}
	if pageTouch {
		w += warmthPageBonus
	}
	return math.Min(w, 100)
}

// Interest: a signal's weight by relevance, a factor by category, halved
// every 45 days; the sum is squashed into 0–100.
const (
	InterestHalfLifeDays = 45
	interestScale        = 50
)

func relevanceWeight(r int) float64 {
	switch r {
	case 2:
		return 12
	case 3:
		return 25
	}
	return 4
}

func categoryFactor(c SignalCategory) float64 {
	switch c {
	case SignalAppearance, SignalNews:
		return 1
	case SignalProduct:
		return 0.9
	case SignalPost, SignalHiring:
		return 0.8
	case SignalPartnership, SignalLeadership:
		return 0.7
	case SignalFunding, SignalEvent:
		return 0.6
	}
	return 0.5
}

// signalWeight is one signal's contribution on a day: nothing for a signal
// dated after it or undated.
func signalWeight(s Signal, now time.Time) float64 {
	at, ok := Day(s.At)
	if !ok {
		return 0
	}
	age := daysBetween(at, now)
	if age < 0 {
		return 0
	}
	return relevanceWeight(s.Relevance) * categoryFactor(s.Category) * math.Pow(0.5, float64(age)/InterestHalfLifeDays)
}

// Interest is 100 × (1 − e^(−sum/50)) over the signals' weights on a day.
func Interest(signals []Signal, now time.Time) float64 {
	sum := 0.0
	for _, s := range signals {
		sum += signalWeight(s, now)
	}
	return round1(100 * (1 - math.Exp(-sum/interestScale)))
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// ScorePoint is a company's or a person's warmth and interest at the end of
// one week (Monday first; this week ends today), with the touches and
// signals of that week — what changed them.
type ScorePoint struct {
	WeekStart string   `json:"week_start"`
	WeekEnd   string   `json:"week_end"`
	Warmth    float64  `json:"warmth"`
	Interest  float64  `json:"interest"`
	Touches   []string `json:"touches"`
	Signals   []string `json:"signals"`
}

// HistoryWeeks is how far back a dossier's score lines go.
const HistoryWeeks = 26

// ScoreHistory replays a company's (companyID) or a person's (personID)
// scores to the end of each of the last weeks, oldest first — the same
// as-of replay as the progress tab. Empty for an unknown id.
func ScoreHistory(d Dataset, today, companyID, personID string, weeks int) []ScorePoint {
	now, ok := Day(today)
	if !ok {
		now = time.Now().UTC().Truncate(24 * time.Hour)
	}
	if weeks <= 0 {
		weeks = HistoryWeeks
	}
	slice, ok := entitySlice(d, companyID, personID)
	if !ok {
		return []ScorePoint{}
	}
	first := weekStart(now).AddDate(0, 0, -7*(weeks-1))
	out := make([]ScorePoint, 0, weeks)
	for i := 0; i < weeks; i++ {
		start := first.AddDate(0, 0, 7*i)
		end := start.AddDate(0, 0, 6)
		if end.After(now) {
			end = now
		}
		from, to := start.Format("2006-01-02"), end.Format("2006-01-02")
		v := asOf(slice, end)
		p := ScorePoint{WeekStart: from, WeekEnd: to, Touches: []string{}, Signals: []string{}}
		if personID != "" {
			// An excluded person's lines are drawn as well.
			pv := append(v.People, v.Excluded...)[0]
			p.Warmth, p.Interest = pv.Warmth, pv.Interest
		} else {
			cv := v.Companies[0]
			p.Warmth, p.Interest = cv.Warmth, cv.Interest
		}
		for _, t := range slice.Touches {
			if k := dayKey(t.At); k >= from && k <= to {
				p.Touches = append(p.Touches, t.ID)
			}
		}
		for _, s := range slice.Signals {
			if k := dayKey(s.At); k >= from && k <= to {
				p.Signals = append(p.Signals, s.ID)
			}
		}
		out = append(out, p)
	}
	return out
}

// entitySlice keeps one company with its current people (or one person
// with their company) and the touches and signals about them.
func entitySlice(d Dataset, companyID, personID string) (Dataset, bool) {
	out := Dataset{Settings: d.Settings, Events: d.Events, Content: d.Content}
	if personID != "" {
		for _, p := range d.People {
			if p.ID == personID {
				out.People = []Person{p}
				companyID = p.CompanyID
			}
		}
		if len(out.People) == 0 {
			return out, false
		}
		for _, c := range d.Companies {
			if c.ID == companyID {
				out.Companies = []Company{c}
			}
		}
		for _, t := range d.Touches {
			if t.PersonID == personID {
				out.Touches = append(out.Touches, t)
			}
		}
		for _, s := range d.Signals {
			if s.PersonID == personID {
				out.Signals = append(out.Signals, s)
			}
		}
		return out, true
	}
	for _, c := range d.Companies {
		if c.ID == companyID {
			out.Companies = []Company{c}
		}
	}
	if len(out.Companies) == 0 {
		return out, false
	}
	in := map[string]bool{}
	for _, p := range d.People {
		if p.CompanyID == companyID {
			in[p.ID] = true
			out.People = append(out.People, p)
		}
	}
	for _, t := range d.Touches {
		if t.CompanyID == companyID || in[t.PersonID] {
			out.Touches = append(out.Touches, t)
		}
	}
	for _, s := range d.Signals {
		if s.CompanyID == companyID || (s.CompanyID == "" && in[s.PersonID]) {
			out.Signals = append(out.Signals, s)
		}
	}
	return out, true
}
