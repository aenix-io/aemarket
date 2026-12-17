package service

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// What an assistant prepares for the owner's day: excluding people, the post
// to comment on next, and today's rows marked as prepared for someone.
// Design: docs/design/assistant-prep.md.

// ---- excluding a person ----

// ExcludeInput is why a person leaves every list.
type ExcludeInput struct {
	Reason string `json:"reason" jsonschema:"broken_account, wrong_person, not_relevant, duplicate or other"`
	Note   string `json:"note,omitempty" jsonschema:"free text: what was found"`
}

// ExcludePerson takes a person out of every list, with the reason; their
// touches stay. Excluding an excluded person again replaces the reason.
func (s *Service) ExcludePerson(actor, id string, in ExcludeInput) (model.Person, error) {
	p, err := s.person(s.store.Data(), id)
	if err != nil {
		return p, err
	}
	reason := model.ExclusionReason(strings.TrimSpace(in.Reason))
	if !reason.Valid() {
		return p, invalid("The reason is a broken account, the wrong person, not relevant, a duplicate or other, not \"%s\".", in.Reason)
	}
	p.Excluded = &model.Exclusion{Reason: reason, Note: strings.TrimSpace(in.Note), By: actor, At: s.stamp()}
	p.Prepared = nil
	return p, s.store.Apply(actor, fmt.Sprintf("exclude person %s (%s)", p.Name, reason), store.Change{People: []model.Person{p}})
}

// RestorePerson brings an excluded person back into the work.
func (s *Service) RestorePerson(actor, id string) (model.Person, error) {
	p, err := s.person(s.store.Data(), id)
	if err != nil {
		return p, err
	}
	if p.Excluded == nil {
		return p, errf(http.StatusConflict, "notExcluded", "%s is not excluded", p.Name)
	}
	p.Excluded = nil
	return p, s.store.Apply(actor, "restore person "+p.Name, store.Change{People: []model.Person{p}})
}

// ---- the post to comment on ----

// PostInput is the post of a person to comment on next.
type PostInput struct {
	URL   string `json:"url,omitempty" jsonschema:"the post's address, http or https"`
	About string `json:"about,omitempty" jsonschema:"one line, at most 200 characters: what the post is about"`
}

// SetPost records the post of a person to comment on next, replacing the
// one on record.
func (s *Service) SetPost(actor, id string, in PostInput) (model.Person, error) {
	p, err := s.person(s.store.Data(), id)
	if err != nil {
		return p, err
	}
	u, about := strings.TrimSpace(in.URL), strings.TrimSpace(in.About)
	switch {
	case !model.ValidPostURL(u):
		return p, invalid("The post's address must start with http:// or https://.")
	case !model.ValidPostAbout(about):
		return p, invalid("The note about the post is one line of at most %d characters.", model.PostAboutMax)
	}
	p.Post = &model.PostPick{URL: u, About: about, By: actor, At: s.stamp()}
	return p, s.store.Apply(actor, "post to comment for "+p.Name, store.Change{People: []model.Person{p}})
}

// ClearPost forgets the post picked for a person.
func (s *Service) ClearPost(actor, id string) (model.Person, error) {
	p, err := s.person(s.store.Data(), id)
	if err != nil {
		return p, err
	}
	if p.Post == nil {
		return p, nil
	}
	p.Post = nil
	return p, s.store.Apply(actor, "clear the post to comment for "+p.Name, store.Change{People: []model.Person{p}})
}

// ---- prepared for the owner ----

// PrepItem is one row of the Actions: a person's or a company's.
type PrepItem struct {
	Kind string `json:"kind" jsonschema:"person or company"`
	ID   string `json:"id"`
}

// PrepResult says which rows were marked (or unmarked) and for whom.
type PrepResult struct {
	Date     string   `json:"date"`
	Prepared []string `json:"prepared"` // "<name> for <who>", or "<name>" when unmarked
	Skipped  []string `json:"skipped"`  // "<id>: <why>"
}

// Prepare marks rows of today's Actions as prepared for someone: who, or by
// default the person's owner, else the company's, else the default owner.
func (s *Service) Prepare(actor, who string, items []PrepItem) (PrepResult, error) {
	return s.prepare(actor, strings.TrimSpace(who), items, true)
}

// Unprepare takes today's mark off rows.
func (s *Service) Unprepare(actor string, items []PrepItem) (PrepResult, error) {
	return s.prepare(actor, "", items, false)
}

func (s *Service) prepare(actor, who string, items []PrepItem, mark bool) (PrepResult, error) {
	d := s.store.Data()
	today := s.Today()
	res := PrepResult{Date: today, Prepared: []string{}, Skipped: []string{}}
	if len(items) == 0 {
		return res, invalid("Choose the people or companies.")
	}
	people, companies := map[string]int{}, map[string]int{}
	ch := store.Change{}
	owner := func(companyID string) string {
		if c, ok := findCompany(d, companyID); ok {
			return c.Owner
		}
		return ""
	}
	stamp := func(p **model.Prep, defaultFor string) string {
		if !mark {
			*p = nil
			return ""
		}
		f := who
		if f == "" {
			f = defaultFor
		}
		*p = &model.Prep{For: f, Date: today, By: actor, At: s.stamp()}
		return f
	}
	for _, it := range items {
		switch it.Kind {
		case "person":
			p, err := s.person(d, it.ID)
			if err != nil {
				res.Skipped = append(res.Skipped, it.ID+": no such person")
				continue
			}
			if p.Excluded != nil && mark {
				res.Skipped = append(res.Skipped, p.Name+": excluded")
				continue
			}
			if i, ok := people[p.ID]; ok {
				p = ch.People[i]
			}
			f := stamp(&p.Prepared, model.PrepFor(p.Owner, owner(p.CompanyID)))
			if i, ok := people[p.ID]; ok {
				ch.People[i] = p
			} else {
				people[p.ID] = len(ch.People)
				ch.People = append(ch.People, p)
			}
			res.Prepared = append(res.Prepared, label(p.Name, f))
		case "company":
			c, ok := findCompany(d, it.ID)
			if !ok {
				res.Skipped = append(res.Skipped, it.ID+": no such company")
				continue
			}
			if i, ok := companies[c.ID]; ok {
				c = ch.Companies[i]
			}
			f := stamp(&c.Prepared, model.PrepFor("", c.Owner))
			if i, ok := companies[c.ID]; ok {
				ch.Companies[i] = c
			} else {
				companies[c.ID] = len(ch.Companies)
				ch.Companies = append(ch.Companies, c)
			}
			res.Prepared = append(res.Prepared, label(c.Name, f))
		default:
			res.Skipped = append(res.Skipped, it.ID+": kind is person or company")
		}
	}
	if len(ch.People)+len(ch.Companies) == 0 {
		return res, nil
	}
	verb := "prepare"
	if !mark {
		verb = "unprepare"
	}
	return res, s.store.Apply(actor, fmt.Sprintf("%s %d row(s) for %s", verb, len(res.Prepared), today), ch)
}

func label(name, who string) string {
	if who == "" {
		return name
	}
	return name + " for " + who
}
