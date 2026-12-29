package sales

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// The lead map of the Strategy section: where the deals come from (the
// channel), which events they are tied to (the cohorts), and how far each
// got along a ladder of levels that every pipeline's stages map to. The
// plan's lead_map section says all of it; this file is its schema and its
// validation, strategy_leadmap_compute.go the map itself.

// The kinds of a cohort's event.
const (
	CohortConference = "conference"
	CohortWorkshop   = "workshop"
)

var cohortKinds = []string{CohortConference, CohortWorkshop}

// StrategyLeadMap is the plan's lead_map section.
type StrategyLeadMap struct {
	// HistoryNote is shown with the map: what the CRM's history lacks.
	HistoryNote string `yaml:"history_note,omitempty" json:"history_note,omitempty"`
	// Levels are the ladder, from 0 up; each lists the stage ids of every
	// pipeline that count as the level.
	Levels []StrategyLeadLevel `yaml:"levels" json:"levels"`
	// Channels are tried in order; the first that matches a deal is its
	// channel.
	Channels []StrategyLeadChannel `yaml:"channels" json:"channels"`
	Cohorts  []StrategyLeadCohort  `yaml:"cohorts,omitempty" json:"cohorts"`
	// TimeTo are the levels the map reports the median time to: from the
	// deal's creation, or from the end of the event for a cohort's deals.
	TimeTo []int `yaml:"time_to,omitempty" json:"time_to,omitempty"`
}

// StrategyLeadLevel is a step of the ladder.
type StrategyLeadLevel struct {
	Level  int      `yaml:"level" json:"level"`
	Title  string   `yaml:"title" json:"title"`
	Stages []string `yaml:"stages,omitempty" json:"stages,omitempty"`
}

// StrategyLeadChannel is where deals come from. A deal matches when any
// of the match's conditions holds.
type StrategyLeadChannel struct {
	ID    string           `yaml:"id" json:"id"`
	Title string           `yaml:"title" json:"title"`
	Match StrategyLeadRule `yaml:"match" json:"match"`
}

// StrategyLeadRule is how a channel takes a deal: by the deal's source or
// pipeline, a tag of any person on it, a label of the deal, its being in
// any cohort, or, for the last channel, every deal left (fallback).
type StrategyLeadRule struct {
	Sources    []string `yaml:"sources,omitempty" json:"sources,omitempty"`
	Pipelines  []string `yaml:"pipelines,omitempty" json:"pipelines,omitempty"`
	PersonTags []string `yaml:"person_tags,omitempty" json:"person_tags,omitempty"`
	DealLabels []string `yaml:"deal_labels,omitempty" json:"deal_labels,omitempty"`
	AnyCohort  bool     `yaml:"any_cohort,omitempty" json:"any_cohort,omitempty"`
	Fallback   bool     `yaml:"fallback,omitempty" json:"fallback,omitempty"`
}

func (r StrategyLeadRule) empty() bool {
	return len(r.Sources)+len(r.Pipelines)+len(r.PersonTags)+len(r.DealLabels) == 0 && !r.AnyCohort && !r.Fallback
}

// StrategyLeadCohort is an event whose deals the map follows.
type StrategyLeadCohort struct {
	ID     string             `yaml:"id" json:"id"`
	Title  string             `yaml:"title" json:"title"`
	Kind   string             `yaml:"kind" json:"kind"`
	Region string             `yaml:"region" json:"region"`
	Starts string             `yaml:"starts" json:"starts"`
	Ends   string             `yaml:"ends" json:"ends"`
	URL    string             `yaml:"url,omitempty" json:"url,omitempty"`
	Match  StrategyCohortRule `yaml:"match" json:"match"`
}

// StrategyCohortRule is how a deal falls into a cohort: a tag of a person
// on the deal, a label of the deal, the form it came from (its source
// detail), its UTM campaign, or the text of its notes and its title. The
// patterns are regular expressions, case-insensitive. An occurrence of a
// note pattern does not count when one of NoteExcludePatterns matches at
// the same place: "cloudfest" with the exclusion "cloudfest\s*usa" finds
// the European event, and not the American one.
type StrategyCohortRule struct {
	PersonTags           []string `yaml:"person_tags,omitempty" json:"person_tags,omitempty"`
	DealLabels           []string `yaml:"deal_labels,omitempty" json:"deal_labels,omitempty"`
	SourceDetailPatterns []string `yaml:"source_detail_patterns,omitempty" json:"source_detail_patterns,omitempty"`
	UTMCampaignPatterns  []string `yaml:"utm_campaign_patterns,omitempty" json:"utm_campaign_patterns,omitempty"`
	NotePatterns         []string `yaml:"note_patterns,omitempty" json:"note_patterns,omitempty"`
	NoteExcludePatterns  []string `yaml:"note_exclude_patterns,omitempty" json:"note_exclude_patterns,omitempty"`
}

func (r StrategyCohortRule) empty() bool {
	return len(r.PersonTags)+len(r.DealLabels)+len(r.SourceDetailPatterns)+len(r.UTMCampaignPatterns)+len(r.NotePatterns) == 0
}

// compilePattern compiles a pattern of the plan, case-insensitive.
func compilePattern(p string) (*regexp.Regexp, error) {
	return regexp.Compile("(?i)" + p)
}

// compileAnchored compiles an exclusion so that it matches only where it
// starts.
func compileAnchored(p string) (*regexp.Regexp, error) {
	return regexp.Compile("(?i)^(?:" + p + ")")
}

var lookaround = regexp.MustCompile(`\(\?<?[=!]`)

// patterns checks a list of patterns.
func (c *planCheck) patterns(path string, list []string, compile func(string) (*regexp.Regexp, error)) {
	for i, p := range list {
		pp := fmt.Sprintf("%s[%d]", path, i)
		if strings.TrimSpace(p) == "" {
			c.add(pp, "The pattern is empty.")
			continue
		}
		if _, err := compile(p); err != nil {
			if lookaround.MatchString(p) {
				c.add(pp, "The pattern %q looks ahead or behind, which these regular expressions do not support; match the wider text in note_patterns and list what to leave out in note_exclude_patterns.", p)
				continue
			}
			c.add(pp, "The pattern %q is not a regular expression: %s.", p, strings.TrimPrefix(err.Error(), "error parsing regexp: "))
		}
	}
}

// leadMap checks the lead_map section.
func (c *planCheck) leadMap(m *StrategyLeadMap) {
	if m == nil {
		return
	}
	const base = "lead_map"
	if len(m.Levels) == 0 {
		c.add(base+".levels", "List the levels of the ladder, from 0 up, with the stages that count as each.")
	}
	stageAt := map[string]string{}
	for i, l := range m.Levels {
		lp := fmt.Sprintf("%s.levels[%d]", base, i)
		if l.Level != i {
			c.add(lp+".level", "The levels go up by one from 0; this one is %d.", i)
		}
		if strings.TrimSpace(l.Title) == "" {
			c.add(lp+".title", "Give the level a title.")
		}
		for j, s := range l.Stages {
			sp := fmt.Sprintf("%s.stages[%d]", lp, j)
			if strings.TrimSpace(s) == "" {
				c.add(sp, "The stage id is empty.")
				continue
			}
			if at, ok := stageAt[s]; ok {
				c.add(sp, "The stage %q is already in %s; a stage counts as one level.", s, at)
				continue
			}
			stageAt[s] = lp
		}
	}
	for i, l := range m.TimeTo {
		if l < 1 || l >= len(m.Levels) {
			c.add(fmt.Sprintf("%s.time_to[%d]", base, i), "time_to lists levels of the ladder above 0; there is no level %d.", l)
		}
	}
	c.leadChannels(base, m.Channels)
	c.leadCohorts(base, m.Cohorts)
}

func (c *planCheck) leadChannels(base string, chs []StrategyLeadChannel) {
	if len(chs) == 0 {
		c.add(base+".channels", "List the channels deals come from; the first that matches a deal is its channel.")
	}
	seen := map[string]bool{}
	for i, ch := range chs {
		cp := fmt.Sprintf("%s.channels[%d]", base, i)
		if !strategyID.MatchString(ch.ID) {
			c.add(cp+".id", "Give the channel an id of small Latin letters, digits, “-” and “_”.")
		} else if seen[ch.ID] {
			c.add(cp+".id", "The channel %q is listed twice.", ch.ID)
		}
		seen[ch.ID] = true
		if strings.TrimSpace(ch.Title) == "" {
			c.add(cp+".title", "Give the channel a title.")
		}
		r := ch.Match
		switch {
		case r.empty():
			c.add(cp+".match", "Say how the channel takes a deal: sources, pipelines, person_tags, deal_labels, any_cohort: true, or fallback: true.")
		case r.Fallback && (len(r.Sources)+len(r.Pipelines)+len(r.PersonTags)+len(r.DealLabels) > 0 || r.AnyCohort):
			c.add(cp+".match", "A fallback channel takes every deal left and holds no other condition.")
		case r.Fallback && i != len(chs)-1:
			c.add(cp+".match", "The fallback channel comes last: the channels after it would take nothing.")
		}
	}
}

func (c *planCheck) leadCohorts(base string, cs []StrategyLeadCohort) {
	seen := map[string]bool{}
	for i, x := range cs {
		cp := fmt.Sprintf("%s.cohorts[%d]", base, i)
		if !strategyID.MatchString(x.ID) {
			c.add(cp+".id", "Give the cohort an id of small Latin letters, digits, “-” and “_”.")
		} else if seen[x.ID] {
			c.add(cp+".id", "The cohort %q is listed twice.", x.ID)
		}
		seen[x.ID] = true
		if strings.TrimSpace(x.Title) == "" {
			c.add(cp+".title", "Give the cohort a title.")
		}
		if !contains(cohortKinds, x.Kind) {
			c.add(cp+".kind", "The kind is %s, not %q.", strings.Join(cohortKinds, " or "), x.Kind)
		}
		if strings.TrimSpace(x.Region) == "" {
			c.add(cp+".region", "Name the cohort's region.")
		}
		s, okS := c.day(cp+".starts", x.Starts, false)
		e, okE := c.day(cp+".ends", x.Ends, false)
		if okS && okE && e.Before(s) {
			c.add(cp+".ends", "The event ends on or after the day it starts.")
		}
		if x.URL != "" {
			u, err := url.Parse(x.URL)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				c.add(cp+".url", "The url is a link starting with https://.")
			}
		}
		r := x.Match
		mp := cp + ".match"
		if r.empty() {
			c.add(mp, "Say how a deal falls into the cohort: person_tags, deal_labels, source_detail_patterns, utm_campaign_patterns or note_patterns.")
		}
		if len(r.NoteExcludePatterns) > 0 && len(r.NotePatterns) == 0 {
			c.add(mp+".note_exclude_patterns", "Exclusions narrow note_patterns; list the note patterns too.")
		}
		c.patterns(mp+".source_detail_patterns", r.SourceDetailPatterns, compilePattern)
		c.patterns(mp+".utm_campaign_patterns", r.UTMCampaignPatterns, compilePattern)
		c.patterns(mp+".note_patterns", r.NotePatterns, compilePattern)
		c.patterns(mp+".note_exclude_patterns", r.NoteExcludePatterns, compileAnchored)
	}
}

// cohortSpan is a cohort's first and last day.
func (x StrategyLeadCohort) span() (time.Time, time.Time, bool) {
	s, ok1 := Day(x.Starts)
	e, ok2 := Day(x.Ends)
	return s, e, ok1 && ok2
}

// compileAll compiles the patterns the plan's check let through.
func compileAll(ps []string, compile func(string) (*regexp.Regexp, error)) []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, len(ps))
	for _, p := range ps {
		if re, err := compile(p); err == nil {
			out = append(out, re)
		}
	}
	return out
}

// firstMatch is the first occurrence of a pattern in s that no exclusion
// matches at the same place, cut to a short snippet.
func firstMatch(ps, excludes []*regexp.Regexp, s string) (string, bool) {
	for _, p := range ps {
		for _, at := range p.FindAllStringIndex(s, -1) {
			out := false
			for _, e := range excludes {
				out = out || e.MatchString(s[at[0]:])
			}
			if !out {
				return snippet(s[at[0]:at[1]]), true
			}
		}
	}
	return "", false
}

func snippet(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		return string(r[:59]) + "…"
	}
	return s
}
