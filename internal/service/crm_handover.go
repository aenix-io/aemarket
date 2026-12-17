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

// "Create deal": the hand-over of a company that answered commercially,
// into aemarket's own CRM in place of Pipedrive. The same rule as the
// push admits it; the company leaves the rotation the same way. Design:
// docs/design/crm.md, "aemarket integration".

// handoverPeople are the people a hand-over takes: the chosen ones, or
// everyone of the company who replied or went further; the furthest first,
// as the deal's contact.
func handoverPeople(v model.View, cv model.CompanyView, personIDs []string) ([]model.PersonView, error) {
	chosen := map[string]bool{}
	for _, id := range personIDs {
		chosen[id] = true
	}
	var people []model.PersonView
	for _, p := range v.People {
		if p.CompanyID == cv.ID && (chosen[p.ID] || (len(personIDs) == 0 && p.Stage.Rank() >= model.StageReplied.Rank())) {
			people = append(people, p)
		}
	}
	for id := range chosen {
		found := false
		for _, p := range people {
			found = found || p.ID == id
		}
		if !found {
			return nil, invalid("person \"%s\" does not work at %s", id, cv.Name)
		}
	}
	sort.SliceStable(people, func(i, j int) bool { return people[i].Stage.Rank() > people[j].Stage.Rank() })
	return people, nil
}

// handoverPlace is the pipeline and stage a category's deal opens in: the
// category's target, else the first live pipeline's first working stage.
func handoverPlace(d model.Dataset, segment model.Segment) (model.Pipeline, model.Stage, error) {
	if t, ok := d.Settings.CRMTargets[string(segment)]; ok && t.PipelineID != "" {
		if p, ok := d.CRM.Config.Pipeline(t.PipelineID); ok && !p.Archived {
			if t.StageID == "" {
				if st, ok := firstOpenStage(p); ok {
					return p, st, nil
				}
			} else if st, _, ok := p.Stage(t.StageID); ok && st.IsKind(model.StageOpen) {
				return p, st, nil
			}
		}
	}
	return place(d, "", "")
}

// HandoverInput is what "Create deal" may override.
type HandoverInput struct {
	PersonIDs []string `json:"person_ids,omitempty" jsonschema:"the people on the deal; everyone who replied or went further when empty"`
	Title     string   `json:"title,omitempty" jsonschema:"the deal's title; '<company> — <deal title suffix>' when empty"`
	Owner     string   `json:"owner,omitempty" jsonschema:"the login responsible; the company's owner, else the caller"`
}

// CreateCompanyDeal opens a deal for a company that answered commercially:
// in its category's pipeline and stage, with the chosen people and a note
// of the history (people, touches, signals). The company leaves the
// rotation as after a Pipedrive hand-over.
func (s *Service) CreateCompanyDeal(actor, companyID string, in HandoverInput) (model.DealView, error) {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	d := s.store.Data()
	v := model.Derive(d, s.Today())
	cv, ok, why := v.CanPush(companyID)
	if cv.ID == "" {
		return model.DealView{}, NotFound("company", companyID)
	}
	if !ok {
		return model.DealView{}, errf(http.StatusConflict, "notReadyForDeal", "%s", why)
	}
	people, err := handoverPeople(v, cv, in.PersonIDs)
	if err != nil {
		return model.DealView{}, err
	}
	p, st, err := handoverPlace(d, cv.Segment)
	if err != nil {
		return model.DealView{}, err
	}
	settings := d.Settings.Normalized()
	x := model.Deal{ID: newID(s.Now()), Title: strings.TrimSpace(in.Title), CompanyID: cv.ID, Owner: strings.TrimSpace(in.Owner),
		CreatedAt: s.stamp(), CreatedBy: actor}
	x.UpdatedAt = x.CreatedAt
	if x.Title == "" {
		x.Title = cv.Name + " — " + settings.Pipedrive.DealTitleSuffix
	}
	if x.Owner == "" {
		x.Owner = cv.Owner
	}
	if x.Owner == "" {
		x.Owner = actor
	}
	for _, pv := range people {
		x.PersonIDs = append(x.PersonIDs, pv.ID)
	}
	lists := d.CRM.Config.Lists
	source := "outbound"
	if cv.Segment == model.SegmentDream100 || cv.Segment == model.SegmentIntegrator {
		source = string(cv.Segment)
	}
	if slices.Contains(lists.Sources, source) {
		x.Source = source
	}
	if slices.Contains(lists.DealTypes, "new_business") {
		x.DealType = "new_business"
	}
	x.SourceDetail = "aemarket outreach"
	s.enter(&x, p, st, actor)
	if err := checkDeal(d, &x); err != nil {
		return model.DealView{}, err
	}
	note := model.Note{ID: newID(s.Now()), Body: historyMarkdown(cv, people, d), By: actor, At: s.stamp(), Pinned: true,
		DealID: x.ID, CompanyID: cv.ID, PersonIDs: x.PersonIDs}
	c, _ := s.company(d, companyID)
	link := model.PipedriveLink{}
	if c.Pipedrive != nil {
		link = *c.Pipedrive
	}
	link.CRMDealID, link.PushedAt, link.PushedBy = x.ID, s.stamp(), actor
	c.Pipedrive = &link
	ch := store.Change{Companies: []model.Company{c}, CRM: store.CRMChange{Deals: []model.Deal{x}, Notes: []model.Note{note}}}
	if err := s.store.Apply(actor, "create deal "+x.Title, ch); err != nil {
		return model.DealView{}, err
	}
	return s.dealView(s.store.Data(), x), nil
}

// historyMarkdown is the note a created deal carries: who we talked to,
// every touch and signal, newest first.
func historyMarkdown(c model.CompanyView, people []model.PersonView, d model.Dataset) string {
	var b strings.Builder
	md := func(s string) string {
		r := strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "`", "\\`", "\n", " ")
		return r.Replace(s)
	}
	names := map[string]string{}
	for _, p := range d.People {
		names[p.ID] = p.Name
	}
	fmt.Fprintf(&b, "**From the aemarket outreach** — %s\n", md(c.Name))
	if len(people) > 0 {
		b.WriteString("\n**People**\n\n")
		for _, p := range people {
			fmt.Fprintf(&b, "- %s, %s — %s\n", md(p.Name), md(p.Title), md(string(p.Stage)))
		}
	}
	var touches []model.Touch
	for _, t := range d.Touches {
		if t.CompanyID == c.ID {
			touches = append(touches, t)
		}
	}
	sort.SliceStable(touches, func(i, j int) bool { return touches[i].At > touches[j].At })
	if len(touches) > 0 {
		b.WriteString("\n**Touches**\n\n")
		for _, t := range touches {
			fmt.Fprintf(&b, "- %s — %s %s by %s", md(t.At), md(names[t.PersonID]), md(string(t.Kind)), md(t.By))
			if t.Note != "" {
				fmt.Fprintf(&b, ": %s", md(t.Note))
			}
			b.WriteString("\n")
		}
	}
	var sigs []model.Signal
	for _, x := range d.Signals {
		if x.CompanyID == c.ID {
			sigs = append(sigs, x)
		}
	}
	sort.SliceStable(sigs, func(i, j int) bool { return sigs[i].At > sigs[j].At })
	if len(sigs) > 0 {
		b.WriteString("\n**Signals**\n\n")
		for _, x := range sigs {
			title := md(x.Title)
			if x.URL != "" {
				title = fmt.Sprintf("[%s](<%s>)", title, strings.NewReplacer("<", "%3C", ">", "%3E", " ", "%20").Replace(x.URL))
			}
			fmt.Fprintf(&b, "- %s — %s: %s", md(x.At), md(string(x.Category)), title)
			if x.Summary != "" {
				fmt.Fprintf(&b, " — %s", md(x.Summary))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}
