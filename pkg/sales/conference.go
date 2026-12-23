package sales

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// The company's own conferences: a record that ties an event to its calls
// for papers (forms), and the schedule its accepted talks are placed in.
// The committee's scores and decisions stay on the submissions. Design:
// docs/design/crm-ux.md 9.9.

// ConferenceStatus is where a conference is.
type ConferenceStatus string

// The conference statuses.
const (
	ConferencePlanned   ConferenceStatus = "planned"
	ConferenceAnnounced ConferenceStatus = "announced"
	ConferenceOver      ConferenceStatus = "over"
	ConferenceCancelled ConferenceStatus = "cancelled"
)

// ConferenceStatuses lists them.
var ConferenceStatuses = []ConferenceStatus{ConferencePlanned, ConferenceAnnounced, ConferenceOver, ConferenceCancelled}

// Conference is one of the company's own events.
type Conference struct {
	ID   string `yaml:"-" json:"id"`
	Slug string `yaml:"slug" json:"slug"`
	Name string `yaml:"name" json:"name"`
	// Starts and Ends are the first and the last day; TimeZone the IANA
	// zone the schedule's times are in.
	Starts   string `yaml:"starts,omitempty" json:"starts,omitempty"`
	Ends     string `yaml:"ends,omitempty" json:"ends,omitempty"`
	TimeZone string `yaml:"time_zone,omitempty" json:"time_zone,omitempty"`
	// Online is an event without a place, or with a stream besides it.
	Online bool             `yaml:"online,omitempty" json:"online,omitempty"`
	Place  string           `yaml:"place,omitempty" json:"place,omitempty"`
	URL    string           `yaml:"url,omitempty" json:"url,omitempty"`
	Status ConferenceStatus `yaml:"status" json:"status"`
	// FormIDs are its calls for papers.
	FormIDs []string `yaml:"form_ids,omitempty" json:"form_ids"`
	// DecisionDate is the day the speakers are promised an answer by.
	DecisionDate string             `yaml:"decision_date,omitempty" json:"decision_date,omitempty"`
	Notes        string             `yaml:"notes,omitempty" json:"notes,omitempty"`
	Schedule     ConferenceSchedule `yaml:"schedule,omitempty" json:"-"`
	CreatedAt    string             `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	CreatedBy    string             `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	Extra        map[string]any     `yaml:",inline" json:"-"`
}

// ConferenceSchedule is a conference's program: its tracks and what stands in them.
type ConferenceSchedule struct {
	Tracks []ScheduleTrack `yaml:"tracks,omitempty" json:"tracks"`
	Slots  []ScheduleSlot  `yaml:"slots,omitempty" json:"slots"`
	// UpdatedAt tells two editors apart: a save made on an older schedule
	// is refused.
	UpdatedAt string `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
}

// ScheduleTrack is one room or stream.
type ScheduleTrack struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
}

// ScheduleSlot is a talk, or a break with a title of its own, in a track or
// (without one) for everybody.
type ScheduleSlot struct {
	ID           string `yaml:"id" json:"id" jsonschema:"any id of its own within the schedule"`
	TrackID      string `yaml:"track_id,omitempty" json:"track_id,omitempty" jsonschema:"empty for every track (a keynote, a break)"`
	Day          string `yaml:"day" json:"day" jsonschema:"YYYY-MM-DD, within the conference's days"`
	Start        string `yaml:"start" json:"start" jsonschema:"HH:MM in the conference's time zone"`
	Minutes      int    `yaml:"minutes" json:"minutes"`
	SubmissionID string `yaml:"submission_id,omitempty" json:"submission_id,omitempty" jsonschema:"an accepted talk; without it the slot needs a title"`
	Title        string `yaml:"title,omitempty" json:"title,omitempty" jsonschema:"of a slot without a talk: Lunch, Registration"`
}

var clockRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// maxSlot is the longest slot, a whole day.
const maxSlot = 24 * 60

// Span is the slot's start and end in a zone; ok is false when its day or
// time does not parse.
func (s ScheduleSlot) Span(loc *time.Location) (from, to time.Time, ok bool) {
	from, err := time.ParseInLocation("2006-01-02 15:04", s.Day+" "+s.Start, loc)
	if err != nil {
		return from, to, false
	}
	return from, from.Add(time.Duration(s.Minutes) * time.Minute), true
}

// Zone is the conference's time zone, UTC without one.
func (c Conference) Zone() *time.Location {
	if loc, err := time.LoadLocation(c.TimeZone); err == nil && c.TimeZone != "" {
		return loc
	}
	return time.UTC
}

// ValidateConference checks a conference's own fields; every problem is
// reported, joined.
func ValidateConference(c Conference) error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if c.Name == "" {
		add("The conference needs a name.")
	}
	if !ValidSlug(c.Slug) {
		add("The short name \"%s\" may contain only lower-case letters, digits and dashes, and must start with a letter or a digit.", c.Slug)
	}
	days := map[string]string{"first day": c.Starts, "last day": c.Ends, "decision date": c.DecisionDate}
	for _, what := range []string{"first day", "last day", "decision date"} {
		if d := days[what]; d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				add("The %s, \"%s\", is not a date.", what, d)
			}
		}
	}
	if c.Starts != "" && c.Ends != "" && c.Ends < c.Starts {
		add("The conference ends before it starts.")
	}
	if c.Ends != "" && c.Starts == "" {
		add("Give the first day as well as the last one.")
	}
	if c.TimeZone != "" {
		if _, err := time.LoadLocation(c.TimeZone); err != nil || c.TimeZone == "Local" {
			add("\"%s\" is not a time zone. Write it as Europe/Prague or Asia/Almaty.", c.TimeZone)
		}
	}
	if c.URL != "" && !httpURL(c.URL) {
		add("The site address, \"%s\", must be a full address starting with http:// or https://.", c.URL)
	}
	if !slices.Contains(ConferenceStatuses, c.Status) {
		add("A conference is planned, announced, over or cancelled, not \"%s\".", c.Status)
	}
	return errors.Join(errs...)
}

// ValidateSchedule checks a schedule on its own: names, days, times, and
// each talk placed once.
func ValidateSchedule(c Conference, s ConferenceSchedule) error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	tracks := map[string]bool{}
	for _, t := range s.Tracks {
		switch {
		case t.ID == "" || strings.TrimSpace(t.Name) == "":
			add("Every track needs a name.")
		case tracks[t.ID]:
			add("The track \"%s\" is listed twice.", t.Name)
		}
		tracks[t.ID] = true
	}
	last := c.Ends
	if last == "" {
		last = c.Starts
	}
	ids, talks := map[string]bool{}, map[string]bool{}
	for _, x := range s.Slots {
		name := strings.TrimSpace(x.Day + " " + x.Start)
		if x.Title != "" {
			name += " (" + x.Title + ")"
		}
		if _, _, ok := x.Span(time.UTC); !ok || !clockRe.MatchString(x.Start) {
			add("The slot %s needs a day and a time such as 09:30.", name)
			continue
		}
		switch {
		case x.ID == "" || ids[x.ID]:
			add("The slot %s needs an id of its own.", name)
		case c.Starts != "" && (x.Day < c.Starts || x.Day > last):
			add("The slot %s is outside the days of the conference.", name)
		case x.Minutes < 1 || x.Minutes > maxSlot:
			add("The slot %s needs a length in minutes.", name)
		case x.TrackID != "" && !tracks[x.TrackID]:
			add("The slot %s stands in a track that does not exist.", name)
		case x.SubmissionID == "" && strings.TrimSpace(x.Title) == "":
			add("The slot %s needs a talk or a title.", name)
		case x.SubmissionID != "" && talks[x.SubmissionID]:
			add("The talk at %s is already in another slot.", name)
		}
		ids[x.ID] = true
		if x.SubmissionID != "" {
			talks[x.SubmissionID] = true
		}
	}
	return errors.Join(errs...)
}

// ScheduleClash is two slots that cannot both happen: they overlap in one
// track, or one speaker is due in both.
type ScheduleClash struct {
	Kind    string   `json:"kind"` // track or speaker
	SlotIDs []string `json:"slot_ids"`
	// Speaker is who is due in both, for a clash of a speaker.
	Speaker string `json:"speaker,omitempty"`
}

// ScheduleClashes finds the clashes of a schedule; speakers are the talks'
// speakers by submission id, as key → name. A slot without a track
// overlaps every track. Pure.
func ScheduleClashes(slots []ScheduleSlot, speakers map[string]map[string]string) []ScheduleClash {
	out := []ScheduleClash{}
	xs := slices.Clone(slots)
	sort.SliceStable(xs, func(i, j int) bool { return xs[i].Day+xs[i].Start < xs[j].Day+xs[j].Start })
	for i, a := range xs {
		_, end, ok := a.Span(time.UTC)
		if !ok {
			continue
		}
		for _, b := range xs[i+1:] {
			from, _, ok := b.Span(time.UTC)
			if !ok {
				continue
			}
			if !from.Before(end) {
				break
			}
			if a.TrackID == b.TrackID || a.TrackID == "" || b.TrackID == "" {
				out = append(out, ScheduleClash{Kind: "track", SlotIDs: []string{a.ID, b.ID}})
			}
			both := speakers[b.SubmissionID]
			keys := make([]string, 0, len(both))
			for k := range speakers[a.SubmissionID] {
				if _, ok := both[k]; ok {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			for _, k := range keys {
				out = append(out, ScheduleClash{Kind: "speaker", SlotIDs: []string{a.ID, b.ID}, Speaker: both[k]})
			}
		}
	}
	return out
}
