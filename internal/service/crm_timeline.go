package service

import (
	"slices"
	"sort"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// TimelineEntry is one dated thing on a record's timeline; exactly one of
// the records is set, as Kind says.
type TimelineEntry struct {
	Kind     string            `json:"kind"` // activity, note, mail, file, touch, campaign
	At       string            `json:"at"`
	Activity *model.Activity   `json:"activity,omitempty"`
	Note     *model.Note       `json:"note,omitempty"`
	Mail     *model.MailThread `json:"mail,omitempty"`
	File     *model.File       `json:"file,omitempty"`
	Touch    *model.Touch      `json:"touch,omitempty"`
	// Campaign is a campaign message the person got; campaign mail is not
	// an outreach touch.
	Campaign *model.PersonCampaign `json:"campaign,omitempty"`
}

// Timeline merges what hangs on a company, a person or a deal (exactly one
// id): its activities, notes, mail threads, files (not the images inside
// mail bodies), touches and the campaign messages its people got, newest
// first. A company's includes its deals'
// records; a deal's the touches of its people since it was created.
//
// A mail thread the visitor may not read (someone else's private thread)
// stays on the timeline as "a private email thread of its owner" with its
// date only (model.RedactThread), and its attachments are left out.
func (s *Service) Timeline(v Visitor, companyID, personID, dealID string) ([]TimelineEntry, error) {
	n := 0
	for _, x := range []string{companyID, personID, dealID} {
		if x != "" {
			n++
		}
	}
	if n != 1 {
		return nil, invalid("Choose one company, one person or one deal.")
	}
	d := s.store.Data()
	companyID, personID = resolveCompanyID(d, companyID), resolvePersonID(d, personID)
	var deal model.Deal
	deals := map[string]bool{}
	switch {
	case companyID != "":
		if _, ok := findCompany(d, companyID); !ok {
			return nil, NotFound("company", companyID)
		}
		for _, x := range d.CRM.Deals {
			if x.CompanyID == companyID {
				deals[x.ID] = true
			}
		}
	case personID != "":
		if _, err := s.person(d, personID); err != nil {
			return nil, err
		}
	default:
		var err error
		if deal, err = s.deal(d, dealID); err != nil {
			return nil, err
		}
		deals[dealID] = true
	}
	on := func(dID, cID string, pIDs []string) bool {
		switch {
		case companyID != "":
			return cID == companyID || deals[dID]
		case personID != "":
			return slices.Contains(pIDs, personID)
		}
		return dID == dealID
	}
	out := []TimelineEntry{}
	for i := range d.CRM.Activities {
		a := d.CRM.Activities[i]
		if on(a.DealID, a.CompanyID, a.PersonIDs) {
			out = append(out, TimelineEntry{Kind: "activity", At: model.ActivityAt(a), Activity: &a})
		}
	}
	for i := range d.CRM.Notes {
		x := d.CRM.Notes[i]
		if on(x.DealID, x.CompanyID, x.PersonIDs) {
			out = append(out, TimelineEntry{Kind: "note", At: x.At, Note: &x})
		}
	}
	out = append(out, mailTimeline(d, v, on)...)
	for i := range d.Touches {
		t := d.Touches[i]
		var hit bool
		switch {
		case companyID != "":
			hit = t.CompanyID == companyID
		case personID != "":
			hit = t.PersonID == personID
		default:
			hit = t.PersonID != "" && slices.Contains(deal.PersonIDs, t.PersonID) && t.At >= dayOf(deal.CreatedAt)
		}
		if hit {
			out = append(out, TimelineEntry{Kind: "touch", At: t.At, Touch: &t})
		}
	}
	people, since := timelinePeople(d, companyID, personID, deal)
	out = append(out, campaignTimeline(d, people, since)...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out, nil
}

// mailTimeline is the threads and files on the timeline (on picks them);
// a thread the visitor may not read shows redacted, and its files not at
// all.
func mailTimeline(d model.Dataset, v Visitor, on func(dID, cID string, pIDs []string) bool) []TimelineEntry {
	var out []TimelineEntry
	hidden := map[string]bool{} // the threads the visitor may not read
	hiddenFiles := map[string]bool{}
	for i := range d.CRM.Mail {
		x := d.CRM.Mail[i]
		owner := model.ThreadOwner(x, d.Mailboxes)
		if !model.ThreadVisible(x, owner, v.Login, v.CanAdmin) {
			hidden[x.ID] = true
			for _, m := range x.Messages {
				for _, fid := range m.FileIDs {
					hiddenFiles[fid] = true
				}
			}
			x = model.RedactThread(x, owner)
		}
		if on(x.DealID, x.CompanyID, x.PersonIDs) {
			out = append(out, TimelineEntry{Kind: "mail", At: x.At, Mail: &x})
		}
	}
	for i := range d.CRM.Files {
		x := d.CRM.Files[i]
		if hidden[x.ThreadID] || hiddenFiles[x.ID] {
			continue
		}
		if !x.Inline && on(x.DealID, x.CompanyID, x.PersonIDs) {
			out = append(out, TimelineEntry{Kind: "file", At: x.At, File: &x})
		}
	}
	return out
}

// timelinePeople is whose campaign messages the timeline shows: the
// person's, the company's people's, or those of the deal's people since
// (a day) it was created.
func timelinePeople(d model.Dataset, companyID, personID string, deal model.Deal) (people map[string]bool, since string) {
	people = map[string]bool{}
	switch {
	case companyID != "":
		for _, p := range d.People {
			if p.CompanyID == companyID {
				people[p.ID] = true
			}
		}
	case personID != "":
		people[personID] = true
	default:
		for _, id := range deal.PersonIDs {
			people[id] = true
		}
		since = dayOf(deal.CreatedAt)
	}
	return people, since
}

// dayOf is the day part of a moment, "" when there is none.
func dayOf(at string) string {
	if isDay(at) || (len(at) > 10 && isDay(at[:10])) {
		return at[:10]
	}
	return ""
}
