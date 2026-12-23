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

// The company's own conferences: the record, its calls for papers with the
// committee's progress, the speakers and the schedule. The talks and their
// reviews are the submissions of the forms (forms_submissions.go), read
// through the same scope, so whatever the review hides there is hidden here.
// Design: docs/design/crm-ux.md 9.9.

// ConferenceInput is a conference's editable fields; nil leaves one as it is.
type ConferenceInput struct {
	Name         *string   `json:"name,omitempty"`
	Slug         *string   `json:"slug,omitempty" jsonschema:"the short name in addresses; made of the name when left out"`
	Starts       *string   `json:"starts,omitempty" jsonschema:"the first day, YYYY-MM-DD"`
	Ends         *string   `json:"ends,omitempty" jsonschema:"the last day, YYYY-MM-DD"`
	TimeZone     *string   `json:"time_zone,omitempty" jsonschema:"an IANA zone such as Europe/Prague"`
	Online       *bool     `json:"online,omitempty"`
	Place        *string   `json:"place,omitempty"`
	URL          *string   `json:"url,omitempty"`
	Status       *string   `json:"status,omitempty" jsonschema:"planned, announced, over or cancelled"`
	FormIDs      *[]string `json:"form_ids,omitempty" jsonschema:"its calls for papers, by form id or slug; replaces the list"`
	DecisionDate *string   `json:"decision_date,omitempty" jsonschema:"the day the speakers get an answer by, YYYY-MM-DD"`
	Notes        *string   `json:"notes,omitempty"`
}

// ReviewerProgress is how far one reviewer of a call for papers is.
type ReviewerProgress struct {
	Login     string `json:"login"`
	Scored    int    `json:"scored"`
	Abstained int    `json:"abstained"`
	// Left are the talks still to score; those the reviewer has a conflict
	// of interest with are not among them.
	Left int `json:"left"`
}

// ConferenceCall is a call for papers of a conference.
type ConferenceCall struct {
	FormID       string             `json:"form_id"`
	Slug         string             `json:"slug"`
	Title        string             `json:"title"`
	Language     string             `json:"language,omitempty"`
	Active       bool               `json:"active"`
	Deadline     string             `json:"deadline,omitempty"`
	Closed       bool               `json:"closed"`
	Review       bool               `json:"review"`
	ReviewClosed bool               `json:"review_closed"`
	Talks        int                `json:"talks"`
	Reviewers    []ReviewerProgress `json:"reviewers"`
	// Mine is the caller's own progress, when they score this call.
	Mine *ReviewerProgress `json:"mine,omitempty"`
	// Proposals counts the deals of the form's source pipeline that are no
	// submission yet.
	Proposals int `json:"proposals,omitempty"`
}

// ConferenceView is a conference with its calls for papers and the counts
// of its talks.
type ConferenceView struct {
	model.Conference
	Calls      []ConferenceCall `json:"calls"`
	Talks      int              `json:"talks"`
	Accepted   int              `json:"accepted"`
	Waitlisted int              `json:"waitlisted"`
	Rejected   int              `json:"rejected"`
	Confirmed  int              `json:"confirmed"`
}

func conferenceByRef(d model.Dataset, ref string) (model.Conference, bool) {
	for _, c := range d.CRM.Conferences {
		if c.ID == ref || c.Slug == ref {
			return c, true
		}
	}
	return model.Conference{}, false
}

// conferenceFor is a conference as v may see it. A visitor with only the
// reviewer role sees one whose forms name them, with those forms only and
// without the organizers' notes; any other reads like an unknown one.
func (s *Service) conferenceFor(d model.Dataset, v Visitor, ref string) (model.Conference, error) {
	c, ok := conferenceByRef(d, ref)
	if !ok {
		return c, NotFound("conference", ref)
	}
	if !v.OnlyReviewer() {
		return c, nil
	}
	var mine []string
	for _, id := range c.FormIDs {
		if f, ok := formByRef(d, id); ok && f.ReviewedBy(v.Login) {
			mine = append(mine, id)
		}
	}
	if len(mine) == 0 {
		return model.Conference{}, errNotYourReview("conference", ref)
	}
	c.FormIDs, c.Notes, c.CreatedBy, c.Schedule = mine, "", "", model.ConferenceSchedule{}
	return c, nil
}

// isTalk reports a submission the committee works on.
func isTalk(x model.Submission) bool {
	return x.Status != model.SubmissionSpam && x.Status != model.SubmissionHeld
}

func (s *Service) conferenceView(d model.Dataset, v Visitor, c model.Conference) ConferenceView {
	if c.FormIDs == nil {
		c.FormIDs = []string{}
	}
	out := ConferenceView{Conference: c, Calls: []ConferenceCall{}}
	sc := s.scope(d, v)
	for _, id := range c.FormIDs {
		f, ok := formByRef(d, id)
		if !ok {
			continue // deleted since
		}
		var talks []model.Submission
		for _, x := range d.CRM.Submissions {
			if x.FormID != f.ID || !isTalk(x) || sc.hiddenFor(f, x) {
				continue
			}
			talks = append(talks, x)
			switch x.Decision {
			case model.DecisionAccept:
				out.Accepted++
			case model.DecisionWaitlist:
				out.Waitlisted++
			case model.DecisionReject:
				out.Rejected++
			}
			if x.Confirmation == model.ConfirmationYes {
				out.Confirmed++
			}
		}
		out.Talks += len(talks)
		out.Calls = append(out.Calls, s.conferenceCall(d, sc, f, talks))
	}
	return out
}

// conferenceCall sums up a form with the progress of its committee: the
// reviewers it names and whoever else scored. A visitor with only the
// reviewer role sees their own progress alone.
func (s *Service) conferenceCall(d model.Dataset, sc *reviewScope, f model.Form, talks []model.Submission) ConferenceCall {
	v := sc.v
	out := ConferenceCall{FormID: f.ID, Slug: f.Slug, Title: f.Title, Language: f.Language, Active: f.Active, Deadline: f.Deadline,
		Closed: model.FormClosed(f, s.Now()), Review: f.Review, ReviewClosed: reviewClosed(f), Talks: len(talks), Reviewers: []ReviewerProgress{}}
	if !f.Review {
		return out
	}
	logins := slices.Clone(f.Reviewers)
	for _, x := range talks {
		for _, r := range x.Reviews {
			if !slices.Contains(logins, r.By) {
				logins = append(logins, r.By)
			}
		}
	}
	sort.Strings(logins)
	for _, login := range logins {
		if v.OnlyReviewer() && login != v.Login {
			continue
		}
		p := ReviewerProgress{Login: login}
		for _, x := range talks {
			if _, conflict := sc.conflict(f, x, login); conflict {
				continue
			}
			i := slices.IndexFunc(x.Reviews, func(r model.Review) bool { return strings.EqualFold(r.By, login) })
			switch {
			case i < 0:
				p.Left++
			case x.Reviews[i].Abstain:
				p.Abstained++
			default:
				p.Scored++
			}
		}
		out.Reviewers = append(out.Reviewers, p)
		if login == v.Login {
			mine := p
			out.Mine = &mine
		}
	}
	if !v.OnlyReviewer() {
		out.Proposals = proposalsWaiting(d, f)
	}
	return out
}

// Conferences lists the conferences v may see, the latest first and those
// without a date on top.
func (s *Service) Conferences(v Visitor) []ConferenceView {
	d := s.store.Data()
	out := []ConferenceView{}
	for _, c := range d.CRM.Conferences {
		if c, err := s.conferenceFor(d, v, c.ID); err == nil {
			out = append(out, s.conferenceView(d, v, c))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Starts == "") != (b.Starts == "") {
			return a.Starts == ""
		}
		if a.Starts != b.Starts {
			return a.Starts > b.Starts
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return out
}

// Conference is one conference by id or slug as v may see it.
func (s *Service) Conference(v Visitor, ref string) (ConferenceView, error) {
	d := s.store.Data()
	c, err := s.conferenceFor(d, v, ref)
	if err != nil {
		return ConferenceView{}, err
	}
	return s.conferenceView(d, v, c), nil
}

func (in ConferenceInput) apply(d model.Dataset, c *model.Conference) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&c.Name, in.Name)
	set(&c.Slug, in.Slug)
	set(&c.Starts, in.Starts)
	set(&c.Ends, in.Ends)
	set(&c.TimeZone, in.TimeZone)
	set(&c.Place, in.Place)
	set(&c.URL, in.URL)
	set(&c.DecisionDate, in.DecisionDate)
	set(&c.Notes, in.Notes)
	if in.Online != nil {
		c.Online = *in.Online
	}
	if in.Status != nil {
		c.Status = model.ConferenceStatus(strings.TrimSpace(*in.Status))
	}
	if c.Status == "" {
		c.Status = model.ConferencePlanned
	}
	if in.FormIDs != nil {
		c.FormIDs = nil
		for _, ref := range cleanStrings(*in.FormIDs) {
			f, ok := formByRef(d, ref)
			if !ok {
				return NotFound("form", ref)
			}
			if !slices.Contains(c.FormIDs, f.ID) {
				c.FormIDs = append(c.FormIDs, f.ID)
			}
		}
	}
	return nil
}

// checkConference validates a conference against the others: a short name
// of its own, and forms no other conference has.
func checkConference(d model.Dataset, c model.Conference) error {
	if err := model.ValidateConference(c); err != nil {
		return errf(http.StatusBadRequest, "invalidConference", "%s", err.Error())
	}
	for _, o := range d.CRM.Conferences {
		if o.ID == c.ID {
			continue
		}
		if o.Slug == c.Slug {
			return errf(http.StatusConflict, "slugTaken", "The short name \"%s\" is already used by the conference \"%s\". Choose another one.", c.Slug, o.Name)
		}
		for _, id := range c.FormIDs {
			if slices.Contains(o.FormIDs, id) {
				f, _ := formByRef(d, id)
				return errf(http.StatusConflict, "formTaken", "The call for papers \"%s\" already belongs to the conference \"%s\".", f.Title, o.Name)
			}
		}
	}
	// The slots already placed must stay within the days.
	if err := model.ValidateSchedule(c, c.Schedule); err != nil {
		return errf(http.StatusConflict, "scheduleOutside", "The schedule does not fit the conference: %s", err.Error())
	}
	return nil
}

func (s *Service) putConference(actor, what string, c model.Conference) error {
	return s.store.Apply(actor, what+" "+c.Slug, store.Change{CRM: store.CRMChange{Conferences: []model.Conference{c}}})
}

// CreateConference adds a conference.
func (s *Service) CreateConference(v Visitor, in ConferenceInput) (ConferenceView, error) {
	d := s.store.Data()
	c := model.Conference{ID: newID(s.Now()), CreatedAt: s.stamp(), CreatedBy: v.Login}
	if err := in.apply(d, &c); err != nil {
		return ConferenceView{}, err
	}
	if c.Slug == "" {
		c.Slug = strings.ReplaceAll(model.FieldKey(c.Name), "_", "-")
	}
	if err := checkConference(d, c); err != nil {
		return ConferenceView{}, err
	}
	if err := s.putConference(v.Login, "add conference", c); err != nil {
		return ConferenceView{}, err
	}
	return s.Conference(v, c.ID)
}

// UpdateConference changes the given fields of a conference.
func (s *Service) UpdateConference(v Visitor, ref string, in ConferenceInput) (ConferenceView, error) {
	d := s.store.Data()
	c, ok := conferenceByRef(d, ref)
	if !ok {
		return ConferenceView{}, NotFound("conference", ref)
	}
	if err := in.apply(d, &c); err != nil {
		return ConferenceView{}, err
	}
	if err := checkConference(d, c); err != nil {
		return ConferenceView{}, err
	}
	if err := s.putConference(v.Login, "edit conference", c); err != nil {
		return ConferenceView{}, err
	}
	return s.Conference(v, c.ID)
}

// DeleteConference removes a conference with its schedule; its forms, their
// submissions, scores and decisions stay.
func (s *Service) DeleteConference(actor, ref string) error {
	c, ok := conferenceByRef(s.store.Data(), ref)
	if !ok {
		return NotFound("conference", ref)
	}
	return s.store.Apply(actor, "delete conference "+c.Slug, store.Change{CRM: store.CRMChange{DeleteConferences: []string{c.ID}}})
}

// ---- speakers ----

// ConferenceSpeaker is one person who submitted or gives talks.
type ConferenceSpeaker struct {
	PersonID string        `json:"person_id,omitempty"`
	Name     string        `json:"name"`
	Email    string        `json:"email,omitempty"`
	Company  string        `json:"company,omitempty"`
	Talks    []SpeakerTalk `json:"talks"`
}

// SpeakerTalk is one talk of a speaker.
type SpeakerTalk struct {
	SubmissionID string             `json:"submission_id"`
	Title        string             `json:"title"`
	CoSpeaker    bool               `json:"co_speaker,omitempty"`
	Decision     model.Decision     `json:"decision,omitempty"`
	DecisionSent model.Decision     `json:"decision_sent,omitempty"`
	Confirmation model.Confirmation `json:"confirmation,omitempty"`
}

// ConferenceSpeakers are the speakers of a conference; Hidden counts the
// talks whose speakers the review still hides from the caller.
type ConferenceSpeakers struct {
	Speakers []ConferenceSpeaker `json:"speakers"`
	Hidden   int                 `json:"hidden"`
}

// talkSpeaker is a speaker of one talk; key is what makes two the same
// person: the record, else the address, else the name.
type talkSpeaker struct {
	key, personID, name, email, company string
	co                                  bool
}

// directory finds the people and companies of a dataset.
type directory struct {
	people    map[string]model.Person
	byEmail   map[string]string
	companies map[string]string
}

func newDirectory(d model.Dataset) directory {
	dir := directory{people: map[string]model.Person{}, byEmail: map[string]string{}, companies: map[string]string{}}
	for _, c := range d.Companies {
		dir.companies[c.ID] = c.Name
	}
	for _, p := range d.People {
		dir.people[p.ID] = p
		if p.Email != "" {
			dir.byEmail[strings.ToLower(p.Email)] = p.ID
		}
	}
	return dir
}

// speakers are the sender of a talk and its co-speakers. The caller checks
// first that the review does not hide them.
func (dir directory) speakers(f model.Form, x model.Submission) []talkSpeaker {
	person := func(id string, name, email string) talkSpeaker {
		if id == "" {
			id = dir.byEmail[strings.ToLower(email)]
		}
		t := talkSpeaker{personID: id, name: name, email: email}
		if p, ok := dir.people[id]; ok {
			t.name, t.company = p.Name, dir.companies[p.CompanyID]
			if t.email == "" {
				t.email = p.Email
			}
			if t.company == "" {
				t.company = p.Employer
			}
		}
		switch {
		case id != "":
			t.key = "p:" + id
		case email != "":
			t.key = "e:" + strings.ToLower(email)
		default:
			t.key = "n:" + model.PersonNameKey(t.name)
		}
		return t
	}
	name, email, first, last := "", "", "", ""
	var out []talkSpeaker
	for _, ff := range f.Fields {
		a, _ := x.Answers[ff.Key].(string)
		switch ff.MapsTo {
		case "person.name":
			name = a
		case "person.first_name":
			first = a
		case "person.last_name":
			last = a
		case "person.email":
			email = a
		}
		if ff.Type == model.FieldSpeakers {
			for _, c := range model.CoSpeakersOf(x.Answers[ff.Key]) {
				t := person("", c.Name, c.Email)
				t.co = true
				out = append(out, t)
			}
		}
	}
	if name == "" {
		name = strings.TrimSpace(first + " " + last)
	}
	if x.PersonID == "" && name == "" && email == "" {
		return out
	}
	return append([]talkSpeaker{person(x.PersonID, name, email)}, out...)
}

// ConferenceSpeakers lists who submitted the conference's talks, one row a
// person, by name. While a form's review hides its speakers from v, its
// talks are only counted.
func (s *Service) ConferenceSpeakers(v Visitor, ref string) (ConferenceSpeakers, error) {
	d := s.store.Data()
	out := ConferenceSpeakers{Speakers: []ConferenceSpeaker{}}
	c, err := s.conferenceFor(d, v, ref)
	if err != nil {
		return out, err
	}
	sc, dir := s.scope(d, v), newDirectory(d)
	at := map[string]int{}
	for _, x := range d.CRM.Submissions {
		f, ok := formByRef(d, x.FormID)
		if !ok || !slices.Contains(c.FormIDs, f.ID) || !isTalk(x) || sc.hiddenFor(f, x) {
			continue
		}
		if speakersHidden(f, v) {
			out.Hidden++
			continue
		}
		for _, t := range dir.speakers(f, x) {
			i, ok := at[t.key]
			if !ok {
				i = len(out.Speakers)
				at[t.key] = i
				out.Speakers = append(out.Speakers, ConferenceSpeaker{PersonID: t.personID, Name: t.name, Email: t.email, Company: t.company})
			}
			out.Speakers[i].Talks = append(out.Speakers[i].Talks, SpeakerTalk{SubmissionID: x.ID, Title: model.TalkTitle(f, x.Answers), CoSpeaker: t.co,
				Decision: x.Decision, DecisionSent: x.DecisionSent, Confirmation: x.Confirmation})
		}
	}
	sort.SliceStable(out.Speakers, func(i, j int) bool {
		return strings.ToLower(out.Speakers[i].Name) < strings.ToLower(out.Speakers[j].Name)
	})
	return out, nil
}

// ---- the speakers' answers ----

// SetConfirmation records whether the speakers of an accepted talk confirmed
// that they come: confirmed, declined, or empty to clear it.
func (s *Service) SetConfirmation(v Visitor, id, answer string) (SubmissionView, error) {
	c := model.Confirmation(strings.TrimSpace(answer))
	if c != "" && c != model.ConfirmationYes && c != model.ConfirmationNo {
		return SubmissionView{}, invalid("A speaker has confirmed or declined; \"%s\" is neither.", answer)
	}
	d := s.store.Data()
	x, err := s.submission(d, id)
	if err != nil {
		return SubmissionView{}, err
	}
	if x.Decision != model.DecisionAccept && c != "" {
		return SubmissionView{}, errf(http.StatusConflict, "notAccepted", "Only the speakers of an accepted talk confirm. Accept the talk first.")
	}
	if x.Confirmation != c {
		x.Confirmation, x.ConfirmationAt, x.ConfirmationBy = c, s.stamp(), v.Login
		if c == "" {
			x.ConfirmationAt, x.ConfirmationBy = "", ""
		}
		if err := s.store.Apply(v.Login, fmt.Sprintf("speakers' answer %q", c), store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}}); err != nil {
			return SubmissionView{}, err
		}
	}
	return s.scope(s.store.Data(), v).view(x), nil
}

// ---- schedule ----

// ScheduleSession is a slot of the schedule with what stands in it.
type ScheduleSession struct {
	model.ScheduleSlot
	Track string `json:"track,omitempty"`
	End   string `json:"end"`
	// StartsAt and EndsAt are the moments, with the conference's offset.
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
	// Speakers are left out while a review hides them from the caller.
	Speakers       []string `json:"speakers,omitempty"`
	SpeakersHidden bool     `json:"speakers_hidden,omitempty"`
	// Problem says why a placed talk cannot stand: it is no longer accepted,
	// or it is gone.
	Problem string `json:"problem,omitempty"`
}

// ScheduleView is a conference's schedule, in order, with its clashes. It
// is also the JSON export.
type ScheduleView struct {
	Conference string                `json:"conference"`
	TimeZone   string                `json:"time_zone"`
	Starts     string                `json:"starts,omitempty"`
	Ends       string                `json:"ends,omitempty"`
	Place      string                `json:"place,omitempty"`
	URL        string                `json:"url,omitempty"`
	UpdatedAt  string                `json:"updated_at,omitempty"`
	Tracks     []model.ScheduleTrack `json:"tracks"`
	Sessions   []ScheduleSession     `json:"sessions"`
	Clashes    []model.ScheduleClash `json:"clashes"`
}

// ConferenceSchedule is the schedule as v may see it: the talks' titles,
// and their speakers unless a review hides them.
func (s *Service) ConferenceSchedule(v Visitor, ref string) (ScheduleView, error) {
	d := s.store.Data()
	c, err := s.conferenceFor(d, v, ref)
	if err != nil {
		return ScheduleView{}, err
	}
	loc := c.Zone()
	out := ScheduleView{Conference: c.Name, TimeZone: loc.String(), Starts: c.Starts, Ends: c.Ends, Place: c.Place, URL: c.URL,
		UpdatedAt: c.Schedule.UpdatedAt, Tracks: append([]model.ScheduleTrack{}, c.Schedule.Tracks...), Sessions: []ScheduleSession{}}
	tracks := map[string]string{}
	for _, t := range c.Schedule.Tracks {
		tracks[t.ID] = t.Name
	}
	talks := map[string]model.Submission{}
	for _, x := range d.CRM.Submissions {
		talks[x.ID] = x
	}
	sc, dir := s.scope(d, v), newDirectory(d)
	who := map[string]map[string]string{}
	for _, slot := range c.Schedule.Slots {
		from, to, ok := slot.Span(loc)
		if !ok {
			continue
		}
		ses := ScheduleSession{ScheduleSlot: slot, Track: tracks[slot.TrackID], End: to.Format("15:04"),
			StartsAt: from.Format("2006-01-02T15:04:05Z07:00"), EndsAt: to.Format("2006-01-02T15:04:05Z07:00")}
		if slot.SubmissionID != "" {
			who[slot.SubmissionID] = sc.placeTalk(dir, talks, &ses)
		}
		out.Sessions = append(out.Sessions, ses)
	}
	sort.SliceStable(out.Sessions, func(i, j int) bool {
		a, b := out.Sessions[i], out.Sessions[j]
		return a.Day+a.Start+a.Track < b.Day+b.Start+b.Track
	})
	out.Clashes = model.ScheduleClashes(c.Schedule.Slots, who)
	return out, nil
}

// placeTalk fills a session with its talk and answers the talk's speakers
// (key → name), nil while they are hidden.
func (r *reviewScope) placeTalk(dir directory, talks map[string]model.Submission, ses *ScheduleSession) map[string]string {
	x, ok := talks[ses.SubmissionID]
	if !ok {
		ses.Title, ses.Problem = "A talk that is gone", "the submission was deleted"
		return nil
	}
	f, _ := formByRef(r.d, x.FormID)
	if r.hiddenFor(f, x) {
		ses.Title, ses.SpeakersHidden = "A talk you have a conflict of interest with", true
		return nil
	}
	ses.Title = model.TalkTitle(f, x.Answers)
	if x.Decision != model.DecisionAccept {
		ses.Problem = "the talk is no longer accepted"
	}
	if speakersHidden(f, r.v) {
		ses.SpeakersHidden = true
		return nil
	}
	who := map[string]string{}
	for _, t := range dir.speakers(f, x) {
		who[t.key] = t.name
		ses.Speakers = append(ses.Speakers, t.name)
	}
	return who
}

// SetSchedule replaces a conference's schedule. A talk placed anew must be
// an accepted one of the conference's calls. base.UpdatedAt names the
// schedule the edit was made on: when someone changed it since, the save is
// refused.
func (s *Service) SetSchedule(v Visitor, ref string, in model.ConferenceSchedule) (ScheduleView, error) {
	d := s.store.Data()
	c, ok := conferenceByRef(d, ref)
	if !ok {
		return ScheduleView{}, NotFound("conference", ref)
	}
	if in.UpdatedAt != c.Schedule.UpdatedAt {
		return ScheduleView{}, errf(http.StatusConflict, "scheduleChanged", "Someone else changed the schedule in the meantime. Reload it and make the change again.")
	}
	for i := range in.Tracks {
		in.Tracks[i].Name = strings.TrimSpace(in.Tracks[i].Name)
	}
	if err := model.ValidateSchedule(c, in); err != nil {
		return ScheduleView{}, errf(http.StatusBadRequest, "invalidSchedule", "%s", err.Error())
	}
	placed := map[string]bool{}
	for _, x := range c.Schedule.Slots {
		placed[x.SubmissionID] = true
	}
	for i := range in.Slots {
		slot := &in.Slots[i]
		if slot.SubmissionID == "" {
			slot.Title = strings.TrimSpace(slot.Title)
			continue
		}
		slot.Title = "" // the talk's own
		if placed[slot.SubmissionID] {
			continue
		}
		x, err := s.submission(d, slot.SubmissionID)
		if err != nil {
			return ScheduleView{}, err
		}
		if !slices.Contains(c.FormIDs, x.FormID) {
			return ScheduleView{}, NotFound("submission", slot.SubmissionID)
		}
		if x.Decision != model.DecisionAccept {
			return ScheduleView{}, errf(http.StatusConflict, "notAccepted", "Only an accepted talk gets a place in the schedule.")
		}
	}
	in.UpdatedAt = s.stamp()
	if in.UpdatedAt == c.Schedule.UpdatedAt { // two saves within a second
		in.UpdatedAt = nextStamp(in.UpdatedAt)
	}
	c.Schedule = in
	if err := s.putConference(v.Login, fmt.Sprintf("schedule, %s, of", countOf(len(in.Slots), "slot", "slots")), c); err != nil {
		return ScheduleView{}, err
	}
	return s.ConferenceSchedule(v, c.ID)
}
