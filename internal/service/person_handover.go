package service

import (
	"net/http"
	"slices"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// CreatePersonDeal is "Create deal" for a person without a company of ours
// (industry, science): after a commercial answer it opens a deal with the
// person alone, in their category's pipeline and stage, with the history
// as a pinned note. Design: docs/design/crm.md, "aemarket integration".
func (s *Service) CreatePersonDeal(actor, personID string, in HandoverInput) (model.DealView, error) {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	d := s.store.Data()
	v := model.Derive(d, s.Today())
	pv, ok, why := v.PersonCanHandOver(personID)
	if pv.ID == "" {
		return model.DealView{}, NotFound("person", personID)
	}
	if !ok {
		return model.DealView{}, errf(http.StatusConflict, "notReadyForDeal", "%s", why)
	}
	p, st, err := handoverPlace(d, pv.Category)
	if err != nil {
		return model.DealView{}, err
	}
	settings := d.Settings.Normalized()
	x := model.Deal{ID: newID(s.Now()), Title: strings.TrimSpace(in.Title), PersonIDs: []string{pv.ID}, PrimaryPersonID: pv.ID,
		Owner: strings.TrimSpace(in.Owner), CreatedAt: s.stamp(), CreatedBy: actor}
	x.UpdatedAt = x.CreatedAt
	if x.Title == "" {
		who := pv.Name
		if pv.Employer != "" {
			who = pv.Employer
		}
		x.Title = who + " — " + settings.Pipedrive.DealTitleSuffix
	}
	if x.Owner == "" {
		x.Owner = pv.Owner
	}
	if x.Owner == "" {
		x.Owner = actor
	}
	lists := d.CRM.Config.Lists
	if slices.Contains(lists.Sources, "outbound") {
		x.Source = "outbound"
	}
	if slices.Contains(lists.DealTypes, "new_business") {
		x.DealType = "new_business"
	}
	x.SourceDetail = "aemarket outreach"
	s.enter(&x, p, st, actor)
	if err := checkDeal(d, &x); err != nil {
		return model.DealView{}, err
	}
	var touches []model.Touch
	for _, t := range d.Touches {
		if t.PersonID == pv.ID {
			touches = append(touches, t)
		}
	}
	note := model.Note{ID: newID(s.Now()), Body: personHistoryMarkdown(pv, touches), By: actor, At: s.stamp(), Pinned: true,
		DealID: x.ID, PersonIDs: x.PersonIDs}
	ch := store.Change{CRM: store.CRMChange{Deals: []model.Deal{x}, Notes: []model.Note{note}}}
	if err := s.store.Apply(actor, "create deal "+x.Title, ch); err != nil {
		return model.DealView{}, err
	}
	return s.dealView(s.store.Data(), x), nil
}

// personHistoryMarkdown is the note a person's deal carries: who, and every
// touch, newest first.
func personHistoryMarkdown(p model.PersonView, touches []model.Touch) string {
	md := strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "`", "\\`", "\n", " ")
	var b strings.Builder
	b.WriteString("**From the aemarket outreach** — " + md.Replace(p.Name))
	if p.Title != "" {
		b.WriteString(", " + md.Replace(p.Title))
	}
	b.WriteString("\n")
	slices.SortStableFunc(touches, func(a, c model.Touch) int { return strings.Compare(c.At, a.At) })
	if len(touches) > 0 {
		b.WriteString("\n**Touches**\n\n")
		for _, t := range touches {
			b.WriteString("- " + md.Replace(t.At) + " — " + md.Replace(string(t.Kind)) + " by " + md.Replace(t.By))
			if t.Note != "" {
				b.WriteString(": " + md.Replace(t.Note))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}
