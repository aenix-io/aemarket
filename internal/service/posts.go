package service

import (
	"strings"
	"unicode/utf8"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// A person's LinkedIn post is kept in the person's row as the post to
// comment on, never as company news. Design: docs/design/assistant-prep.md,
// section 7.

// ---- a person's post goes to the person's row ----

// PostRouted is a LinkedIn post of a person recorded in their row instead
// of as a signal.
type PostRouted struct {
	PersonID string `json:"person_id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	About    string `json:"about"`
}

// aboutLine makes a signal's title an "about" line: one line, cut to the
// longest allowed.
func aboutLine(title string) string {
	s := strings.Join(strings.Fields(title), " ")
	if utf8.RuneCountInString(s) <= model.PostAboutMax {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:model.PostAboutMax-1])) + "…"
}

// postOwner is the index of the person a signal's address is a LinkedIn
// post of: the person the signal names, else the person whose handle the
// address carries (of the signal's company first); -1 when the address is
// no LinkedIn post or names nobody on record. Excluded people are skipped.
func postOwner(people []model.Person, x model.Signal) int {
	if _, ok := model.LinkedInPost(x.URL); !ok {
		return -1
	}
	if x.PersonID != "" {
		for i, p := range people {
			if p.ID == x.PersonID && p.Excluded == nil {
				return i
			}
		}
		return -1
	}
	return model.PostOwner(people, x.URL, x.CompanyID)
}

// SignalToPerson moves a signal whose address is a person's LinkedIn post
// into the person's row: the post to comment on, with the signal's title as
// its line; the signal is deleted. One commit.
func (s *Service) SignalToPerson(actor, signalID, personID string) (model.Person, error) {
	d := s.store.Data()
	var sig *model.Signal
	for i := range d.Signals {
		if d.Signals[i].ID == signalID {
			sig = &d.Signals[i]
		}
	}
	if sig == nil {
		return model.Person{}, NotFound("signal", signalID)
	}
	p, err := s.person(d, personID)
	if err != nil {
		return p, err
	}
	if _, ok := model.LinkedInPost(sig.URL); !ok {
		return p, invalid("the signal's address is not a LinkedIn post")
	}
	pick, err := postPick(sig.URL, aboutLine(sig.Title), actor, s.stamp())
	if err != nil {
		return p, err
	}
	p.Post = pick
	return p, s.store.Apply(actor, "move the post "+sig.Title+" to "+p.Name+"'s row",
		store.Change{People: []model.Person{p}, DeleteSignals: []string{sig.ID}})
}
