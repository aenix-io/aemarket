package sales

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// PersonStage is the furthest milestone a person's touches reach.
type PersonStage string

// The person stages, in order.
const (
	StageCold       PersonStage = "cold"
	StageWarming    PersonStage = "warming"
	StageReady      PersonStage = "ready"
	StageInvited    PersonStage = "invited"
	StageConnected  PersonStage = "connected"
	StageGuest      PersonStage = "guest"
	StagePitched    PersonStage = "pitched"
	StageReplied    PersonStage = "replied"
	StageCommercial PersonStage = "commercial"
)

// PersonStages lists the stages in order.
var PersonStages = []PersonStage{
	StageCold, StageWarming, StageReady, StageInvited, StageConnected, StageGuest, StagePitched, StageReplied, StageCommercial,
}

// Rank is the stage's place in the order; -1 for an unknown stage.
func (s PersonStage) Rank() int {
	for i, x := range PersonStages {
		if s == x {
			return i
		}
	}
	return -1
}

// CompanyStage is where an account stands.
type CompanyStage string

// The company stages.
const (
	CompanyResearch     CompanyStage = "research"
	CompanyWarming      CompanyStage = "warming"
	CompanyConnected    CompanyStage = "connected"
	CompanyConversation CompanyStage = "conversation"
	CompanyCommercial   CompanyStage = "commercial"
	CompanyPipedrive    CompanyStage = "pipedrive"
	CompanyParked       CompanyStage = "parked"
)

// milestone is the stage a touch kind moves a person to at least; cold for
// a kind that moves nothing (a message keeps a connection warm, no more).
func milestone(k TouchKind) PersonStage {
	switch k {
	case TouchCommentPost, TouchSameThread, TouchCommentCompanyPost, TouchLike, TouchEmail, TouchMet,
		TouchReacted, TouchEngaged, TouchProfileViewed:
		return StageWarming
	case TouchConnectSent:
		return StageInvited
	case TouchConnectAccepted:
		return StageConnected
	case TouchPodcastAccepted, TouchPodcastRecorded, TouchMediaAccepted, TouchMediaPublished:
		return StageGuest
	case TouchOffer:
		return StagePitched
	case TouchReplied:
		return StageReplied
	case TouchMeeting, TouchCommercialReply:
		return StageCommercial
	}
	return StageCold
}

// LastTouch is the latest interaction with a person or a company.
type LastTouch struct {
	At       string    `json:"at"`
	By       string    `json:"by,omitempty"`
	Kind     TouchKind `json:"kind"`
	PersonID string    `json:"person_id,omitempty"`
}

// SignalRef points at a signal.
type SignalRef struct {
	ID    string `json:"id"`
	At    string `json:"at"`
	Title string `json:"title"`
}

// PersonView is a person with everything derived about them.
type PersonView struct {
	Person
	Stage          PersonStage `json:"stage"`
	OurTouches     int         `json:"our_touches"`
	TheirReactions int         `json:"their_reactions"`
	LastTouch      *LastTouch  `json:"last_touch,omitempty"`
	QuietDays      *int        `json:"quiet_days"`
	Quiet          bool        `json:"quiet"`
	ReadyToConnect bool        `json:"ready_to_connect"`
	OfferReasons   []string    `json:"offer_reasons"`
	NextStep       string      `json:"next_step"`
	// GuestInvited says we have asked them on the podcast or into our media.
	GuestInvited bool `json:"guest_invited"`
	// ConnectedAt is the day the connection was accepted; "" before.
	ConnectedAt string `json:"connected_at,omitempty"`
	// Attention is what wants doing with them, most urgent first.
	Attention []string `json:"attention"`
	// LastPublicAt is the day of our latest public touch.
	LastPublicAt string `json:"last_public_at,omitempty"`
	// Category is the effective segment: their own, else their company's,
	// else other.
	Category Segment `json:"category"`
	// Level is the seniority (own, or inferred from the title when
	// LevelInferred).
	Level         Seniority `json:"level,omitempty"`
	LevelInferred bool      `json:"level_inferred,omitempty"`
	// The scores, 0–100: the map's axes and the node's size.
	Warmth   float64 `json:"warmth"`
	Interest float64 `json:"interest"`
	Size     float64 `json:"size"`
	// SuggestPiece: warm, loud, and no content piece made for them yet.
	SuggestPiece bool `json:"suggest_piece"`
	// SnoozedNow says the person's snooze holds today: they count in their
	// company's reach and warmth but are in no list of work.
	SnoozedNow bool `json:"snoozed_now,omitempty"`
}

// CompanyView is a company with everything derived about it.
type CompanyView struct {
	Company
	Stage        CompanyStage `json:"stage"`
	PeopleCount  int          `json:"people_count"`
	EngagedCount int          `json:"engaged_count"`
	LastTouch    *LastTouch   `json:"last_touch,omitempty"`
	QuietDays    *int         `json:"quiet_days"`
	LastSignal   *SignalRef   `json:"last_signal,omitempty"`
	Signals30d   int          `json:"signals_30d"`
	Due          bool         `json:"due"`
	CanPush      bool         `json:"can_push"`
	PushBlocker  string       `json:"push_blocker,omitempty"`
	// Attention is what wants doing with the company, most urgent first.
	Attention []string `json:"attention"`
	// The scores, 0–100.
	Warmth   float64 `json:"warmth"`
	Interest float64 `json:"interest"`
	Size     float64 `json:"size"`
	// Covered is how many of its current people are at warming or beyond,
	// of the target CoverageTarget (people_per_company).
	Covered        int `json:"covered"`
	CoverageTarget int `json:"coverage_target"`
	// SuggestPiece: warm, loud, and no content piece made for it or its
	// people yet.
	SuggestPiece bool `json:"suggest_piece"`
	// Sequence is the company's account sequence, when it is in one.
	Sequence *SequenceBrief `json:"sequence,omitempty"`
	// Customers are, for an integrator, the companies whose records say
	// they bought through it.
	Customers []Customer `json:"customers,omitempty"`
}

// Offer is a person with reasons to write to them now.
type Offer struct {
	PersonID string   `json:"person_id"`
	Reasons  []string `json:"reasons"`
}

// Today is the day's work.
type Today struct {
	Date string `json:"date"`
	// BatchSize is the effective size; Batch the companies in it, at most
	// BatchSize (those with a pass made today first, by name, then the due
	// ones, oldest pass first).
	BatchSize int      `json:"batch_size"`
	Batch     []string `json:"batch"`
	DueTotal  int      `json:"due_total"`
	// People are the day's people without a company (industry, science,
	// foundation, community), at most PeopleBatchSize: the cold ones,
	// tier 1 first, the segments taking turns within a tier.
	People []string `json:"people"`
	// Start is Start warming's queue of company people: everyone who
	// entered it on an earlier day and is still not worked, the oldest
	// first, then the day's new people (StartNew). StartNew are the day's
	// new people not yet recorded as queued (Person.StartQueued); the
	// service records them, so they stay in the queue on the next days.
	// StartLeft is how many cold people of the Dream 100 and integrator
	// companies have never entered the queue, across StartLeftCompanies
	// companies.
	Start              []string `json:"start"`
	StartNew           []string `json:"start_new"`
	StartLeft          int      `json:"start_left"`
	StartLeftCompanies int      `json:"start_left_companies"`
	Ready              []string `json:"ready"`
	Offers             []Offer  `json:"offers"`
	Quiet              []string `json:"quiet"`
}

// View is the dataset with every derived field — what the UI draws.
type View struct {
	Settings  Settings      `json:"settings"`
	Companies []CompanyView `json:"companies"`
	People    []PersonView  `json:"people"`
	Touches   []Touch       `json:"touches"`
	Signals   []SignalView  `json:"signals"`
	Events    []Event       `json:"events"`
	Content   []Content     `json:"content"`
	Feedback  []Feedback    `json:"feedback"`
	Today     Today         `json:"today"`
	// Actions is today's prioritised to-do list, grouped by kind.
	Actions []ActionGroup `json:"actions"`
	// Excluded are the people taken out of the work: in no list, count,
	// score or action, with their touches kept.
	Excluded []PersonView `json:"excluded_people"`
	// v3: the sequences, their playbooks and templates, the drafts, the
	// mailboxes and the month's enrichment credits.
	Playbooks []Playbook     `json:"playbooks"`
	Templates []Template     `json:"templates"`
	Sequences []SequenceView `json:"sequences"`
	Drafts    []Draft        `json:"drafts"`
	Mailboxes []MailboxView  `json:"mailboxes"`
	Credits   CreditsView    `json:"credits"`
	// Variants are the A/B results of the graph playbooks' email steps.
	Variants []VariantStat `json:"variants"`
	// StepStats are how each playbook step did; Answers the replies inbox
	// of the sequences.
	StepStats []StepStat `json:"step_stats"`
	Answers   []Answer   `json:"answers"`
	// Segments are the categories in display order and how each is drawn.
	Segments []SegmentInfo `json:"segments"`
	// CRM is the deals, activities and the CRM's configuration.
	CRM CRMView `json:"crm"`
}

// SegmentInfo is a category and its rules: whether its people stand on
// their own (drawn as nodes of their own) and whether its companies may be
// handed to Pipedrive.
type SegmentInfo struct {
	ID            Segment `json:"id"`
	PersonCentred bool    `json:"person_centred"`
	Deals         bool    `json:"deals"`
}

// SegmentInfos lists every segment with its rules, in display order.
func SegmentInfos() []SegmentInfo {
	out := make([]SegmentInfo, 0, len(Segments))
	for _, s := range Segments {
		out = append(out, SegmentInfo{ID: s, PersonCentred: s.PersonCentred(), Deals: s.Deals()})
	}
	return out
}

// Day parses the day part of a date or timestamp ("2026-12-01",
// "2026-12-01T10:00:00Z", "2026-12-01 10:00:00").
func Day(s string) (time.Time, bool) {
	if len(s) < 10 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s[:10])
	return t, err == nil
}

// dayKey is the comparable day part of a date or timestamp; "" when none.
func dayKey(s string) string {
	if _, ok := Day(s); !ok {
		return ""
	}
	return s[:10]
}

// daysBetween counts whole days from a to b (b later is positive).
func daysBetween(a, b time.Time) int {
	return int(math.Round(b.Sub(a).Hours() / 24))
}

// addDays shifts a day key.
func addDays(today time.Time, n int) string {
	return today.AddDate(0, 0, n).Format("2006-01-02")
}

// Derive computes the view of a dataset on a given day ("YYYY-MM-DD").
func Derive(d Dataset, today string) View {
	v, now := deriveCore(d, today)
	today = now.Format("2006-01-02")
	v.Signals = deriveSignals(d.Signals, d.Events, now)
	v.Events = orEmpty(d.Events)
	v.Content = orEmpty(d.Content)
	v.Feedback = orEmpty(d.Feedback)
	v.Today = deriveToday(v.Companies, v.People, v.Settings, now)
	deriveV3(&v, d, v.Settings, today, now)
	v.CRM = DeriveCRM(d, v.Settings, now)
	v.Actions = BuildActions(v, now)
	v.Segments = SegmentInfos()
	return v
}

// deriveCore derives the people and the companies, with the settings,
// the sorted touches and the excluded people: what the weekly history of
// Progress and the score lines read, without the lists of the day, the
// actions and the CRM, which they would only throw away.
func deriveCore(d Dataset, today string) (View, time.Time) {
	st := d.Settings.Normalized()
	now, ok := Day(today)
	if !ok {
		now = time.Now().UTC().Truncate(24 * time.Hour)
		today = now.Format("2006-01-02")
	}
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
	byCompany := map[string][]Touch{}
	sigByPerson := map[string][]Signal{}
	for _, x := range d.Signals {
		if x.PersonID != "" {
			sigByPerson[x.PersonID] = append(sigByPerson[x.PersonID], x)
		}
	}
	for _, t := range touches {
		if t.PersonID != "" {
			byPerson[t.PersonID] = append(byPerson[t.PersonID], t)
		}
		if t.CompanyID != "" {
			byCompany[t.CompanyID] = append(byCompany[t.CompanyID], t)
		}
	}
	var events []Event
	for _, e := range d.Events {
		k := dayKey(e.Date)
		if e.Voiced() && k != "" && k >= today && k <= addDays(now, st.EventLookaheadDays) {
			events = append(events, e)
		}
	}

	sigs := indexSignals(d.Signals)
	targets := newTargetSet(d.Content)

	people := make([]PersonView, 0, len(d.People))
	excluded := []PersonView{}
	for _, p := range d.People {
		pv := derivePerson(p, byPerson[p.ID], st, now)
		if p.Excluded != nil {
			excluded = append(excluded, excludedView(pv, companies[p.CompanyID]))
			continue
		}
		var co *Company
		if p.CompanyID != "" {
			co = companies[p.CompanyID]
		}
		parked := co != nil && co.Parked
		if parked {
			pv.Quiet = false
		}
		if !parked {
			pv.OfferReasons = offerReasons(pv, co, byPerson[p.ID], sigs.forPerson(d.Signals, p.ID, co), events, st, now)
		}
		pv.NextStep = nextStep(pv, co, st)
		pv.Attention = personAttention(pv, co, now)
		pv.Category = p.Segment
		if pv.Category == "" && co != nil {
			pv.Category = co.Segment
		}
		if !pv.Category.Valid() {
			pv.Category = SegmentOther
		}
		pv.Level, pv.LevelInferred = PersonLevel(p)
		pv.Size = SenioritySize(pv.Level)
		pv.Warmth = PersonWarmth(pv.Stage, pv.OurTouches, pv.TheirReactions, pv.QuietDays, st.StaleDays, co != nil && co.Pipedrive != nil)
		pv.Interest = Interest(sigByPerson[p.ID], now)
		pv.SuggestPiece = pv.Warmth >= suggestWarmth && pv.Interest >= suggestInterest && !targets.any(p.ID)
		if p.Snoozed.Active(today) {
			snoozedView(&pv)
		}
		people = append(people, pv)
	}

	views := make([]CompanyView, 0, len(d.Companies))
	customers := customersOf(d.Companies)
	staff := map[string][]PersonView{}
	for _, p := range people {
		if p.CompanyID != "" {
			staff[p.CompanyID] = append(staff[p.CompanyID], p)
		}
	}
	for _, c := range d.Companies {
		cv := deriveCompany(c, staff[c.ID], byCompany[c.ID], sigs.forCompany(d.Signals, c.ID, staff[c.ID]), sigs.ofCompany(d.Signals, c.ID), targets, st, now)
		cv.Customers = customers[c.ID]
		views = append(views, cv)
	}

	return View{
		Settings:  st,
		Companies: views,
		People:    people,
		Touches:   orEmpty(touches),
		Excluded:  excluded,
	}, now
}

// snoozedView is a snoozed person: their scores stay, as their company's
// reach and warmth count them, and nothing is to be done with them until
// the date.
func snoozedView(pv *PersonView) {
	pv.SnoozedNow = true
	pv.Quiet, pv.ReadyToConnect, pv.SuggestPiece = false, false, false
	pv.OfferReasons = []string{}
	pv.Attention = []string{}
	pv.NextStep = "Snoozed until " + pv.Snoozed.Until
}

// excludedView is an excluded person as their dossier shows them: their
// stage and touches, nothing to do.
func excludedView(pv PersonView, co *Company) PersonView {
	pv.Quiet, pv.ReadyToConnect = false, false
	pv.NextStep = "Excluded"
	pv.Attention = []string{}
	pv.Category = pv.Segment
	if pv.Category == "" && co != nil {
		pv.Category = co.Segment
	}
	if !pv.Category.Valid() {
		pv.Category = SegmentOther
	}
	pv.Level, pv.LevelInferred = PersonLevel(pv.Person)
	pv.Size = SenioritySize(pv.Level)
	return pv
}

// A piece is suggested for a target warm enough to be past the connection
// request and loud enough in public that a piece will land.
const (
	suggestWarmth   = 40
	suggestInterest = 50
)

// targetSet holds every person and company id a content piece was made
// for, so a check is one lookup rather than a scan of all the content.
type targetSet map[string]bool

func newTargetSet(content []Content) targetSet {
	t := targetSet{}
	for _, c := range content {
		for _, id := range c.PersonIDs {
			t[id] = true
		}
		for _, id := range c.CompanyIDs {
			t[id] = true
		}
	}
	return t
}

// any reports a content piece made for one of the ids.
func (t targetSet) any(ids ...string) bool {
	for _, id := range ids {
		if t[id] {
			return true
		}
	}
	return false
}

// signalIndex groups the signals by whom they are about, as positions in
// the dataset's list, so each person and company reads only its own
// signals and keeps their order in the list. Derive was quadratic without
// it: every company walked every person and every signal.
type signalIndex struct {
	// byPerson: every signal about the person.
	byPerson map[string][]int
	// byCompany: every signal filed under the company.
	byCompany map[string][]int
	// companyNews: a company's signals about no one in particular.
	companyNews map[string][]int
	// loose: a person's signals filed under no company.
	loose map[string][]int
}

func indexSignals(signals []Signal) signalIndex {
	ix := signalIndex{byPerson: map[string][]int{}, byCompany: map[string][]int{}, companyNews: map[string][]int{}, loose: map[string][]int{}}
	for i, s := range signals {
		if s.PersonID != "" {
			ix.byPerson[s.PersonID] = append(ix.byPerson[s.PersonID], i)
		}
		if s.CompanyID != "" {
			ix.byCompany[s.CompanyID] = append(ix.byCompany[s.CompanyID], i)
			if s.PersonID == "" {
				ix.companyNews[s.CompanyID] = append(ix.companyNews[s.CompanyID], i)
			}
		} else if s.PersonID != "" {
			ix.loose[s.PersonID] = append(ix.loose[s.PersonID], i)
		}
	}
	return ix
}

// pick returns the signals at the positions, in the list's order.
func pick(signals []Signal, at ...[]int) []Signal {
	var all []int
	for _, a := range at {
		all = append(all, a...)
	}
	sort.Ints(all)
	out := make([]Signal, 0, len(all))
	for i, x := range all {
		if i > 0 && all[i-1] == x {
			continue
		}
		out = append(out, signals[x])
	}
	return out
}

// forPerson is what an offer to the person may build on: their own
// signals and their company's news.
func (ix signalIndex) forPerson(signals []Signal, personID string, co *Company) []Signal {
	if co == nil {
		return pick(signals, ix.byPerson[personID])
	}
	return pick(signals, ix.byPerson[personID], ix.companyNews[co.ID])
}

// forCompany is every signal that counts for a company: those filed under
// it and those of its people filed under no company.
func (ix signalIndex) forCompany(signals []Signal, companyID string, staff []PersonView) []Signal {
	at := [][]int{ix.byCompany[companyID]}
	for _, p := range staff {
		at = append(at, ix.loose[p.ID])
	}
	return pick(signals, at...)
}

// ofCompany is the signals filed under the company.
func (ix signalIndex) ofCompany(signals []Signal, companyID string) []Signal {
	return pick(signals, ix.byCompany[companyID])
}

// derivePerson counts a person's touches and finds their stage.
func derivePerson(p Person, touches []Touch, st Settings, now time.Time) PersonView {
	pv := PersonView{Person: p, Stage: StageCold, OfferReasons: []string{}}
	for _, t := range touches {
		if t.Kind.public() {
			pv.OurTouches++
			if k := dayKey(t.At); k > pv.LastPublicAt {
				pv.LastPublicAt = k
			}
		}
		if t.Kind.reaction() {
			pv.TheirReactions++
		}
		if m := milestone(t.Kind); m.Rank() > pv.Stage.Rank() {
			pv.Stage = m
		}
		if t.Kind.Guest() {
			pv.GuestInvited = true
		}
		if t.Kind == TouchConnectAccepted && pv.ConnectedAt == "" {
			pv.ConnectedAt = dayKey(t.At)
		}
		if pv.LastTouch == nil || later(t, *pv.LastTouch) {
			pv.LastTouch = &LastTouch{At: dayKey(t.At), By: t.By, Kind: t.Kind, PersonID: t.PersonID}
		}
	}
	if pv.Stage == StageWarming && pv.OurTouches >= st.ConnectAfterTouches && pv.TheirReactions >= st.ConnectAfterReactions {
		pv.Stage = StageReady
	}
	pv.ReadyToConnect = pv.Stage == StageReady
	if pv.LastTouch != nil {
		if at, ok := Day(pv.LastTouch.At); ok {
			q := daysBetween(at, now)
			if q < 0 {
				q = 0
			}
			pv.QuietDays = &q
			pv.Quiet = q >= st.StaleDays
		}
	}
	return pv
}

// later reports a touch at least as new as the last one seen. Touches are
// walked in (day, id) order — ids are ULIDs and sort by creation — so of two
// touches on one day the one logged later wins.
func later(t Touch, last LastTouch) bool {
	return dayKey(t.At) >= last.At
}

// offerReasons lists why a connected person may be written to now.
func offerReasons(pv PersonView, co *Company, touches []Touch, signals []Signal, events []Event, st Settings, now time.Time) []string {
	reasons := []string{}
	switch pv.Stage {
	case StageConnected, StageGuest, StagePitched, StageReplied:
	default:
		return reasons
	}
	lastSent := ""
	for _, t := range touches {
		if t.Kind.sent() {
			if k := dayKey(t.At); k > lastSent {
				lastSent = k
			}
		}
	}
	from := addDays(now, -st.OfferWindowDays)
	sigs := append([]Signal(nil), signals...)
	sort.SliceStable(sigs, func(i, j int) bool { return dayKey(sigs[i].At) > dayKey(sigs[j].At) })
	for _, s := range sigs {
		k := dayKey(s.At)
		if k == "" || k < from || k <= lastSent {
			continue
		}
		switch {
		case s.PersonID == pv.ID:
			what := string(s.Category)
			if s.Format != "" {
				what = s.Format
			}
			reasons = append(reasons, fmt.Sprintf("Their %s: %s", what, s.Title))
		case co != nil && s.CompanyID == co.ID && s.PersonID == "" && s.Relevance >= 2:
			reasons = append(reasons, "Company news: "+s.Title)
		}
	}
	for _, e := range events {
		added := dayKey(e.CreatedAt)
		if lastSent == "" || (added != "" && lastSent < added) {
			reasons = append(reasons, fmt.Sprintf("Upcoming: %s on %s", e.Name, dayKey(e.Date)))
		}
	}
	return reasons
}

// nextStep is the one thing to do with a person, in words.
func nextStep(pv PersonView, co *Company, st Settings) string {
	if co != nil && co.Parked {
		return "Company parked"
	}
	switch pv.Stage {
	case StageCold:
		return "Comment on one of their posts"
	case StageWarming:
		var need []string
		if n := st.ConnectAfterTouches - pv.OurTouches; n > 0 {
			need = append(need, plural(n, "more public touch", "more public touches"))
		}
		if n := st.ConnectAfterReactions - pv.TheirReactions; n > 0 {
			need = append(need, plural(n, "reaction from them", "reactions from them"))
		}
		return "Keep warming: " + strings.Join(need, " and ")
	case StageReady:
		return "Send a connection request"
	case StageInvited:
		return "Wait for them to accept; stay present in comments"
	case StageConnected, StageGuest:
		if len(pv.OfferReasons) > 0 {
			return "Write with an offer: there is a reason"
		}
		if pv.Stage == StageConnected && !pv.GuestInvited {
			return "Invite them to the podcast or our media; write when a reason appears"
		}
		return "Stay present; write when a reason appears"
	case StagePitched:
		return "Wait for an answer; stay present in comments"
	case StageReplied:
		return "Turn the conversation into a meeting"
	case StageCommercial:
		if co != nil && co.Pipedrive != nil {
			return "Deal open"
		}
		return "Create a deal for the company"
	}
	return ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// deriveCompany finds a company's stage, its latest touch and signal, and
// whether it may be pushed.
//
// staff are the company's people, signals those that count for it (see
// signalIndex.forCompany) and own the ones filed under it.
func deriveCompany(c Company, staff []PersonView, touches []Touch, signals, own []Signal, targets targetSet, st Settings, now time.Time) CompanyView {
	cv := CompanyView{Company: c, Stage: CompanyResearch, CoverageTarget: st.PeoplePerCompany}
	best := StageCold
	var current []PersonView
	ids := []string{c.ID}
	for _, p := range staff {
		current = append(current, p)
		ids = append(ids, p.ID)
		cv.PeopleCount++
		if p.Stage.Rank() >= StageWarming.Rank() {
			cv.EngagedCount++
		}
		if p.Stage.Rank() > best.Rank() {
			best = p.Stage
		}
	}
	pageFrom := addDays(now, -warmthPageWindow)
	page := false
	for _, t := range touches {
		if t.PersonID == "" && best.Rank() < StageWarming.Rank() {
			best = StageWarming
		}
		if t.PersonID == "" && dayKey(t.At) >= pageFrom && dayKey(t.At) <= now.Format("2006-01-02") {
			page = true
		}
		if cv.LastTouch == nil || later(t, *cv.LastTouch) {
			cv.LastTouch = &LastTouch{At: dayKey(t.At), By: t.By, Kind: t.Kind, PersonID: t.PersonID}
		}
	}
	if cv.LastTouch != nil {
		if at, ok := Day(cv.LastTouch.At); ok {
			q := daysBetween(at, now)
			if q < 0 {
				q = 0
			}
			cv.QuietDays = &q
		}
	}
	switch {
	case c.Parked:
		cv.Stage = CompanyParked
	case c.Pipedrive != nil:
		cv.Stage = CompanyPipedrive
	case best == StageCommercial:
		cv.Stage = CompanyCommercial
	case best == StagePitched || best == StageReplied:
		cv.Stage = CompanyConversation
	case best == StageInvited || best == StageConnected || best == StageGuest:
		cv.Stage = CompanyConnected
	case best == StageWarming || best == StageReady:
		cv.Stage = CompanyWarming
	}
	from := addDays(now, -30)
	var mine []Signal
	for _, s := range signals {
		mine = append(mine, s)
		k := dayKey(s.At)
		if k >= from {
			cv.Signals30d++
		}
		if cv.LastSignal == nil || k > cv.LastSignal.At {
			cv.LastSignal = &SignalRef{ID: s.ID, At: k, Title: s.Title}
		}
	}
	// A company is due when its latest pass, research or a check of its
	// people, is missing or older than the cycle: either pass takes it out
	// of the batch for a cycle, so the batch moves on to the next.
	cv.Due = !c.Parked && passDue(latestPass(c), st, now)
	cv.CanPush, cv.PushBlocker = canPush(c, best)
	cv.Covered = cv.EngagedCount
	cv.Warmth = CompanyWarmth(current, page, c.Pipedrive != nil)
	cv.Interest = Interest(mine, now)
	cv.Size = CompanySize(c)
	cv.SuggestPiece = !c.Parked && c.Pipedrive == nil && cv.Warmth >= suggestWarmth && cv.Interest >= suggestInterest && !targets.any(ids...)
	cv.Attention = companyAttention(cv, touches, own, st, now)
	return cv
}

// minCoverage is the least number of engaged people the method wants in a
// company: below it (once anyone is engaged) the company asks for more.
const minCoverage = 3

// canPush is the hand-over rule: a company goes to Pipedrive only after a
// commercial answer from one of its people.
func canPush(c Company, best PersonStage) (bool, string) {
	switch {
	case c.Pipedrive != nil && c.Pipedrive.CRMDealID != "":
		return false, "A deal is already open"
	case c.Pipedrive != nil:
		return false, "A deal is already open"
	case !c.Segment.Deals():
		return false, "Foundations and communities are relationships, not deals"
	case best != StageCommercial:
		return false, "No commercial answer yet: someone here has to book a meeting or ask for a proposal first"
	}
	return true, ""
}

// CanPush applies the hand-over rule to a company in a view.
func (v View) CanPush(companyID string) (CompanyView, bool, string) {
	for _, c := range v.Companies {
		if c.ID == companyID {
			return c, c.CanPush, c.PushBlocker
		}
	}
	return CompanyView{}, false, "No such company"
}

// passDue reports a pass missing or older than the cycle.
func passDue(day string, st Settings, now time.Time) bool {
	k := dayKey(day)
	return k == "" || k <= addDays(now, -st.ResearchCycleDays)
}

// BatchSize is the effective daily batch for a number of active companies.
func BatchSize(st Settings, active int) int {
	if st.BatchSize > 0 {
		return st.BatchSize
	}
	n := (active + 4) / 5
	if n < 20 {
		n = 20
	}
	if n > 30 {
		n = 30
	}
	return n
}

// deriveToday builds the day's batch and lists.
func deriveToday(companies []CompanyView, people []PersonView, st Settings, now time.Time) Today {
	today := now.Format("2006-01-02")
	t := Today{Date: today, Batch: []string{}, People: []string{}, Start: []string{}, StartNew: []string{}, Ready: []string{}, Offers: []Offer{}, Quiet: []string{}}
	active := 0
	var doneToday, due []CompanyView
	for _, c := range companies {
		if c.Parked {
			continue
		}
		active++
		if dayKey(c.ResearchedAt) == today || dayKey(c.PeopleCheckedAt) == today {
			doneToday = append(doneToday, c)
			continue
		}
		if c.Due {
			due = append(due, c)
		}
	}
	t.BatchSize = BatchSize(st, active)
	t.DueTotal = len(due)
	sort.SliceStable(doneToday, func(i, j int) bool { return lessName(doneToday[i].Name, doneToday[j].Name) })
	sort.SliceStable(due, func(i, j int) bool {
		a, b := latestPass(due[i].Company), latestPass(due[j].Company)
		if a != b {
			return a < b
		}
		return lessName(due[i].Name, due[j].Name)
	})
	rotateDue(due, now, t.BatchSize)
	// The batch is capped at its size, the companies with a pass made today
	// included: a research run over more than the batch does not make the
	// day's work bigger.
	for _, c := range doneToday {
		if len(t.Batch) >= t.BatchSize {
			break
		}
		t.Batch = append(t.Batch, c.ID)
	}
	for _, c := range due {
		if len(t.Batch) >= t.BatchSize {
			break
		}
		t.Batch = append(t.Batch, c.ID)
	}

	t.People = peopleBatch(companies, people, st.PeopleBatchSize)
	t.Start, t.StartNew, t.StartLeft, t.StartLeftCompanies = startQueue(companies, people, st.WarmPerDay, now)

	ready := []PersonView{}
	quiet := []PersonView{}
	for _, p := range people {
		if p.ReadyToConnect && p.NextStep != "Company parked" {
			ready = append(ready, p)
		}
		if p.Quiet {
			quiet = append(quiet, p)
		}
		if len(p.OfferReasons) > 0 {
			t.Offers = append(t.Offers, Offer{PersonID: p.ID, Reasons: p.OfferReasons})
		}
	}
	sort.SliceStable(ready, func(i, j int) bool {
		if ready[i].TheirReactions != ready[j].TheirReactions {
			return ready[i].TheirReactions > ready[j].TheirReactions
		}
		return lessName(ready[i].Name, ready[j].Name)
	})
	sort.SliceStable(quiet, func(i, j int) bool {
		if *quiet[i].QuietDays != *quiet[j].QuietDays {
			return *quiet[i].QuietDays > *quiet[j].QuietDays
		}
		return lessName(quiet[i].Name, quiet[j].Name)
	})
	for _, p := range ready {
		t.Ready = append(t.Ready, p.ID)
	}
	for _, p := range quiet {
		t.Quiet = append(t.Quiet, p.ID)
	}
	return t
}

// rotateDue turns the due companies by a day's worth of batches when they
// outnumber the batch, so a pile nobody passes through is worked through
// over the days instead of showing its first companies by name every day.
// The never-passed ones stay ahead of the others and turn among
// themselves; the others, all overdue, turn as one run.
func rotateDue(cs []CompanyView, now time.Time, batch int) {
	if batch <= 0 {
		return
	}
	day := int(now.Unix() / 86400)
	bucket := func(c CompanyView) bool { return latestPass(c.Company) == "" }
	for i := 0; i < len(cs); {
		j := i + 1
		for j < len(cs) && bucket(cs[j]) == bucket(cs[i]) {
			j++
		}
		if n := j - i; n > batch {
			k := (day * batch) % n
			run := append([]CompanyView(nil), cs[i:j]...)
			copy(cs[i:j], append(run[k:], run[:k]...))
		}
		i = j
	}
}

// latestPass is the later of a company's two passes, research and a check
// of its people; "" (never) sorts first.
func latestPass(c Company) string {
	a, b := dayKey(c.ResearchedAt), dayKey(c.PeopleCheckedAt)
	if a > b {
		return a
	}
	return b
}

// peopleBatch picks the day's people without a company: cold, untouched,
// not snoozed or alumni, of a person-centred segment, and not working at an
// active company of the batch segments (their employer named as one), at
// most size of them. Tier 1 comes first; within a tier the segments take
// turns in display order, each segment's people by seniority, then name.
// Pure.
func peopleBatch(companies []CompanyView, people []PersonView, size int) []string {
	out := []string{}
	if size <= 0 {
		return out
	}
	active := map[string]bool{}
	for _, c := range companies {
		if !c.Parked && !c.Segment.PersonCentred() {
			if k := NameKey(c.Name); k != "" {
				active[k] = true
			}
		}
	}
	type pick struct {
		p    PersonView
		turn int
		seg  int
	}
	segOrder := map[Segment]int{}
	for i, s := range Segments {
		segOrder[s] = i
	}
	byTierSeg := map[[2]int][]PersonView{}
	for _, p := range people {
		if p.CompanyID != "" || p.Alumni || p.SnoozedNow || p.Stage != StageCold || p.LastTouch != nil || !p.Category.PersonCentred() {
			continue
		}
		if k := NameKey(p.Employer); k != "" && active[k] {
			continue
		}
		key := [2]int{tierRank(p.Tier), segOrder[p.Category]}
		byTierSeg[key] = append(byTierSeg[key], p)
	}
	picks := []pick{}
	for key, ps := range byTierSeg {
		sort.SliceStable(ps, func(i, j int) bool {
			if r, s := levelRank(ps[i].Level), levelRank(ps[j].Level); r != s {
				return r < s
			}
			return lessName(ps[i].Name, ps[j].Name)
		})
		for i, p := range ps {
			picks = append(picks, pick{p: p, turn: i, seg: key[1]})
		}
	}
	sort.SliceStable(picks, func(i, j int) bool {
		a, b := picks[i], picks[j]
		if r, s := tierRank(a.p.Tier), tierRank(b.p.Tier); r != s {
			return r < s
		}
		if a.turn != b.turn {
			return a.turn < b.turn
		}
		if a.seg != b.seg {
			return a.seg < b.seg
		}
		return lessName(a.p.Name, b.p.Name)
	})
	for _, pk := range picks {
		if len(out) >= size {
			break
		}
		out = append(out, pk.p.ID)
	}
	return out
}

// lessName orders names as people read them: folded (İnan with Igor,
// Ärzte with Arzt), the original breaking a tie.
func lessName(a, b string) bool {
	fa, fb := Fold(a), Fold(b)
	if fa != fb {
		return fa < fb
	}
	return a < b
}

// orEmpty keeps a list a list on the wire: a client maps over it.
func orEmpty[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

// The attention codes: what wants doing, for a ring on the map and a filter
// in the lists. A person's and a company's are listed most urgent first.
const (
	AttentionPush        = "push"         // a commercial answer: create the company's deal in the CRM
	AttentionWrite       = "write"        // a reason to write an offer
	AttentionConnect     = "connect"      // ready for the connection request
	AttentionInviteGuest = "invite_guest" // connected a week, never asked on the podcast or into our media
	AttentionQuiet       = "quiet"        // nothing for stale_days
	AttentionNews        = "news"         // relevant company news nobody acted on
	AttentionResearch    = "research"     // the weekly pass is due
	AttentionCoverage    = "coverage"     // fewer than three people engaged: warm up more here
)

// guestInviteAfterDays is how long a connection settles before the
// invitation to our podcast or media is suggested.
const guestInviteAfterDays = 7

// personAttention lists what wants doing with a person.
func personAttention(pv PersonView, co *Company, now time.Time) []string {
	out := []string{}
	if co != nil && co.Parked {
		return out
	}
	if pv.Stage == StageCommercial && (co == nil || co.Pipedrive == nil) && co != nil {
		out = append(out, AttentionPush)
	}
	if len(pv.OfferReasons) > 0 {
		out = append(out, AttentionWrite)
	}
	if pv.ReadyToConnect {
		out = append(out, AttentionConnect)
	}
	if pv.Stage == StageConnected && !pv.GuestInvited && len(pv.OfferReasons) == 0 && pv.ConnectedAt != "" &&
		pv.ConnectedAt <= addDays(now, -guestInviteAfterDays) {
		out = append(out, AttentionInviteGuest)
	}
	if pv.Quiet {
		out = append(out, AttentionQuiet)
	}
	return out
}

// companyAttention lists what wants doing with a company.
func companyAttention(cv CompanyView, touches []Touch, signals []Signal, st Settings, now time.Time) []string {
	out := []string{}
	if cv.Parked {
		return out
	}
	if cv.CanPush {
		out = append(out, AttentionPush)
	}
	lastTouch := ""
	for _, t := range touches {
		if k := dayKey(t.At); k > lastTouch {
			lastTouch = k
		}
	}
	from := addDays(now, -st.OfferWindowDays)
	for _, s := range signals {
		k := dayKey(s.At)
		if s.CompanyID == cv.ID && s.Relevance >= 2 && k >= from && k > lastTouch {
			out = append(out, AttentionNews)
			break
		}
	}
	if needsCoverage(cv) {
		out = append(out, AttentionCoverage)
	}
	if cv.Due {
		out = append(out, AttentionResearch)
	}
	if cv.QuietDays != nil && *cv.QuietDays >= st.StaleDays && cv.Pipedrive == nil {
		out = append(out, AttentionQuiet)
	}
	return out
}

// needsCoverage: a company of a company-based segment, not handed over, with
// someone engaged but fewer than three (or the target, when lower).
func needsCoverage(cv CompanyView) bool {
	want := min(minCoverage, cv.CoverageTarget)
	if cv.CoverageTarget <= 0 {
		want = minCoverage
	}
	return !cv.Segment.PersonCentred() && cv.Pipedrive == nil && cv.Covered >= 1 && cv.Covered < want
}
