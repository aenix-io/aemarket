package sales

import (
	"sort"
	"strings"
	"time"
)

// Attribution: which channel, sequence, campaign, article or form brought
// each meeting, lead and deal. A meeting is a meeting touch (or a commercial
// answer); a lead or a deal is a CRM record created in the period. Each is credited to
// the first of our touches with its people (or its company, for a sequence)
// within a year before it, and the last one is shown next to it; the deal's
// own origin (its form, its UTM campaign, its source) is its last touch.

// The channels a meeting or a deal is credited to.
const (
	ChannelWarming   = "Dream 100 in LinkedIn"
	ChannelSequence  = "Outreach sequences"
	ChannelCampaign  = "Email campaigns"
	ChannelContent   = "Content"
	ChannelEvent     = "Events"
	ChannelForm      = "Forms"
	ChannelUTM       = "Campaign links"
	ChannelSource    = "Deal source"
	ChannelUntracked = "Not attributed"
)

// attributionLookback is how far before a meeting or a deal a touch still
// counts.
const attributionLookback = 365

// AttrTouch is a touch a meeting or a deal is credited to.
type AttrTouch struct {
	Channel string `json:"channel"`
	Detail  string `json:"detail,omitempty"`
	At      string `json:"at,omitempty"`
}

// AttrOutcome is one meeting or deal with what brought it.
type AttrOutcome struct {
	Kind      string    `json:"kind"` // meeting, lead or deal
	At        string    `json:"at"`
	CompanyID string    `json:"company_id,omitempty"`
	PersonID  string    `json:"person_id,omitempty"`
	DealID    string    `json:"deal_id,omitempty"`
	Title     string    `json:"title"`
	Status    string    `json:"status,omitempty"`
	Amount    float64   `json:"amount"`
	First     AttrTouch `json:"first"`
	Last      AttrTouch `json:"last"`
	Touches   int       `json:"touches"`
}

// AttrRow is what one channel (or one sequence, campaign, article or form
// of it) brought in the period.
type AttrRow struct {
	Channel  string  `json:"channel"`
	Detail   string  `json:"detail,omitempty"`
	Meetings int     `json:"meetings"`
	Leads    int     `json:"leads"`
	Deals    int     `json:"deals"`
	Pipeline float64 `json:"pipeline"`
	Won      float64 `json:"won"`
}

// AttributionReport is the marketing report of a period.
type AttributionReport struct {
	From     string        `json:"from"`
	To       string        `json:"to"`
	Model    string        `json:"model"` // first or last
	Currency string        `json:"currency"`
	Channels []AttrRow     `json:"channels"`
	Details  []AttrRow     `json:"details"`
	Outcomes []AttrOutcome `json:"outcomes"`
	Totals   AttrRow       `json:"totals"`
}

// The attribution models.
const (
	AttrFirst = "first"
	AttrLast  = "last"
)

// warmingTouch reports our own LinkedIn touches of the Dream 100 method.
func warmingTouch(k TouchKind) bool {
	switch k {
	case TouchCommentPost, TouchSameThread, TouchCommentCompanyPost, TouchLike, TouchConnectSent, TouchMessage, TouchInMail, TouchProfileView:
		return true
	}
	return false
}

// attrIndex holds the touches of ours by person and company, built once.
type attrIndex struct {
	byPerson  map[string][]AttrTouch
	byCompany map[string][]AttrTouch
}

func buildAttrIndex(d Dataset) attrIndex {
	ix := attrIndex{byPerson: map[string][]AttrTouch{}, byCompany: map[string][]AttrTouch{}}
	content := map[string]string{}
	for _, c := range d.Content {
		content[c.ID] = c.Title
	}
	segment := map[string]Segment{}
	for _, c := range d.Companies {
		segment[c.ID] = c.Segment
	}
	personCompany := map[string]string{}
	for _, p := range d.People {
		personCompany[p.ID] = p.CompanyID
	}
	for _, t := range d.Touches {
		var a AttrTouch
		switch {
		case warmingTouch(t.Kind):
			if t.By == "aemarket" {
				continue // a sequence's LinkedIn step counts as the sequence
			}
			c := t.CompanyID
			if c == "" {
				c = personCompany[t.PersonID]
			}
			a = AttrTouch{Channel: ChannelWarming, Detail: segmentWord(segment[c])}
		case t.Kind == TouchContentShared || t.Kind == TouchContentEngaged:
			title := content[t.ContentID]
			if title == "" {
				title = "a piece of content"
			}
			a = AttrTouch{Channel: ChannelContent, Detail: title}
		case t.Kind == TouchMet:
			a = AttrTouch{Channel: ChannelEvent, Detail: firstLine(t.Note)}
		default:
			continue
		}
		a.At = dayKey(t.At)
		if t.PersonID != "" {
			ix.byPerson[t.PersonID] = append(ix.byPerson[t.PersonID], a)
		} else if t.CompanyID != "" {
			ix.byCompany[t.CompanyID] = append(ix.byCompany[t.CompanyID], a)
		}
	}
	books := map[string]string{}
	for _, p := range d.Playbooks {
		books[p.ID] = p.Name
	}
	for _, q := range d.Sequences {
		if q.StartedAt == "" {
			continue
		}
		name := books[q.Playbook]
		if name == "" {
			name = q.Playbook
		}
		ix.byCompany[q.CompanyID] = append(ix.byCompany[q.CompanyID], AttrTouch{Channel: ChannelSequence, Detail: name, At: q.StartedAt})
	}
	for _, c := range d.CRM.Campaigns {
		for _, r := range c.Recipients {
			if r.PersonID == "" || r.At == "" || r.Status == RecipientQueued || r.Status == RecipientFailed {
				continue
			}
			name := c.Name
			if name == "" {
				name = c.Subject
			}
			ix.byPerson[r.PersonID] = append(ix.byPerson[r.PersonID], AttrTouch{Channel: ChannelCampaign, Detail: name, At: dayKey(r.At)})
		}
	}
	return ix
}

// segmentWords are the segments as the screens name them.
var segmentWords = map[Segment]string{"dream100": "Dream 100", "integrator": "Integrators", "industry": "Industry", "science": "Science",
	"foundation": "Foundations", "community": "Community", "other": "Other"}

func segmentWord(s Segment) string { return segmentWords[s] }

// touchesFor are our touches with the people or the company within the
// lookback before the day, oldest first.
func (ix attrIndex) touchesFor(people []string, company, day string) []AttrTouch {
	t, ok := Day(day)
	if !ok {
		return nil
	}
	since := t.AddDate(0, 0, -attributionLookback).Format("2006-01-02")
	var out []AttrTouch
	add := func(xs []AttrTouch) {
		for _, a := range xs {
			if a.At != "" && a.At >= since && a.At <= day {
				out = append(out, a)
			}
		}
	}
	for _, p := range people {
		add(ix.byPerson[p])
	}
	if company != "" {
		add(ix.byCompany[company])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

// dealOrigin is the deal's own origin as a touch on the day it was made:
// its form, its UTM campaign, else its source.
func dealOrigin(d Deal, forms map[string]string, day string) (AttrTouch, bool) {
	switch {
	case d.FormID != "":
		name := forms[d.FormID]
		if name == "" {
			name = d.FormID
		}
		return AttrTouch{Channel: ChannelForm, Detail: name, At: day}, true
	case d.UTM.Campaign != "":
		return AttrTouch{Channel: ChannelUTM, Detail: d.UTM.Campaign, At: day}, true
	case d.Source != "" && d.Source != "other" && d.Source != "dream100":
		return AttrTouch{Channel: ChannelSource, Detail: d.Source, At: day}, true
	}
	return AttrTouch{}, false
}

// Attribution builds the report of the meetings and the deals between from
// and to (days, inclusive), crediting each by the model (first or last
// touch).
func Attribution(d Dataset, st Settings, from, to, model string, now time.Time) AttributionReport {
	if model != AttrLast {
		model = AttrFirst
	}
	st = st.Normalized()
	rep := AttributionReport{From: from, To: to, Model: model, Currency: st.Currency, Channels: []AttrRow{}, Details: []AttrRow{}, Outcomes: []AttrOutcome{}}
	in := func(day string) bool { return day != "" && day >= from && day <= to }
	ix := buildAttrIndex(d)
	rep.Outcomes = append(rep.Outcomes, attrMeetings(d, ix, in)...)
	rep.Outcomes = append(rep.Outcomes, attrDeals(d, st, ix, in, now)...)
	sort.SliceStable(rep.Outcomes, func(i, j int) bool {
		if rep.Outcomes[i].At != rep.Outcomes[j].At {
			return rep.Outcomes[i].At > rep.Outcomes[j].At
		}
		return rep.Outcomes[i].Title < rep.Outcomes[j].Title
	})
	rep.Channels, rep.Details, rep.Totals = attrSum(rep.Outcomes, model)
	return rep
}

// attrCredit sets an outcome's first and last touch from its touches,
// oldest first.
func attrCredit(o *AttrOutcome, ts []AttrTouch) {
	o.Touches = len(ts)
	if len(ts) == 0 {
		o.First, o.Last = AttrTouch{Channel: ChannelUntracked}, AttrTouch{Channel: ChannelUntracked}
		return
	}
	o.First, o.Last = ts[0], ts[len(ts)-1]
}

// attrMeetings are the meetings and commercial replies on the days in.
func attrMeetings(d Dataset, ix attrIndex, in func(string) bool) []AttrOutcome {
	names, personCompany, companies := map[string]string{}, map[string]string{}, map[string]string{}
	for _, p := range d.People {
		names[p.ID], personCompany[p.ID] = p.Name, p.CompanyID
	}
	for _, c := range d.Companies {
		companies[c.ID] = c.Name
	}
	var out []AttrOutcome
	for _, t := range d.Touches {
		day := dayKey(t.At)
		if (t.Kind != TouchMeeting && t.Kind != TouchCommercialReply) || !in(day) {
			continue
		}
		c := t.CompanyID
		if c == "" {
			c = personCompany[t.PersonID]
		}
		title := names[t.PersonID]
		if companies[c] != "" {
			title += " · " + companies[c]
		}
		o := AttrOutcome{Kind: "meeting", At: day, CompanyID: c, PersonID: t.PersonID, Title: strings.TrimPrefix(title, " · ")}
		attrCredit(&o, ix.touchesFor([]string{t.PersonID}, c, day))
		out = append(out, o)
	}
	return out
}

// attrDeals are the CRM deals and leads created on the days in.
func attrDeals(d Dataset, st Settings, ix attrIndex, in func(string) bool, now time.Time) []AttrOutcome {
	forms := map[string]string{}
	for _, f := range d.CRM.Forms {
		forms[f.ID] = f.Title
	}
	var out []AttrOutcome
	for _, x := range DealsWithoutProposals(d) {
		day := dayKey(x.CreatedAt)
		if !in(day) {
			continue
		}
		v := DeriveDeal(x, d.CRM.Config, st, now)
		people := x.PersonIDs
		if x.PrimaryPersonID != "" && !containsString(people, x.PrimaryPersonID) {
			people = append([]string{x.PrimaryPersonID}, people...)
		}
		kind := "deal"
		if x.Status == DealLead {
			kind = "lead"
		}
		o := AttrOutcome{Kind: kind, At: day, CompanyID: x.CompanyID, DealID: x.ID, Title: x.Title, Status: string(x.Status), Amount: v.AmountReport}
		if len(people) > 0 {
			o.PersonID = people[0]
		}
		ts := ix.touchesFor(people, x.CompanyID, day)
		if origin, ok := dealOrigin(x, forms, day); ok {
			ts = append(ts, origin)
		}
		attrCredit(&o, ts)
		if o.First.Channel == ChannelUntracked && x.Source != "" {
			o.First.Detail, o.Last.Detail = x.Source, x.Source
		}
		out = append(out, o)
	}
	return out
}

// add counts one outcome into a row.
func (row *AttrRow) add(o AttrOutcome) {
	switch o.Kind {
	case "meeting":
		row.Meetings++
		return
	case "lead":
		row.Leads++
		return
	}
	row.Deals++
	switch DealStatus(o.Status) {
	case DealWon:
		row.Won += o.Amount
		row.Pipeline += o.Amount
	case DealOpen, DealLost:
		row.Pipeline += o.Amount
	}
}

// attrSum sums the outcomes per channel and per channel and detail, by the
// model's touch, biggest pipeline first.
func attrSum(outcomes []AttrOutcome, model string) (channels, details []AttrRow, totals AttrRow) {
	byChannel, byDetail := map[string]*AttrRow{}, map[[2]string]*AttrRow{}
	var chOrder []string
	var detOrder [][2]string
	for _, o := range outcomes {
		a := o.First
		if model == AttrLast {
			a = o.Last
		}
		r := byChannel[a.Channel]
		if r == nil {
			r = &AttrRow{Channel: a.Channel}
			byChannel[a.Channel] = r
			chOrder = append(chOrder, a.Channel)
		}
		k := [2]string{a.Channel, a.Detail}
		dr := byDetail[k]
		if dr == nil {
			dr = &AttrRow{Channel: a.Channel, Detail: a.Detail}
			byDetail[k] = dr
			detOrder = append(detOrder, k)
		}
		r.add(o)
		dr.add(o)
		totals.add(o)
	}
	channels, details = []AttrRow{}, []AttrRow{}
	for _, c := range chOrder {
		channels = append(channels, *byChannel[c])
	}
	for _, k := range detOrder {
		details = append(details, *byDetail[k])
	}
	less := func(a, b AttrRow) bool {
		if a.Pipeline != b.Pipeline {
			return a.Pipeline > b.Pipeline
		}
		if a.Meetings+a.Leads+a.Deals != b.Meetings+b.Leads+b.Deals {
			return a.Meetings+a.Leads+a.Deals > b.Meetings+b.Leads+b.Deals
		}
		return a.Channel+a.Detail < b.Channel+b.Detail
	}
	sort.SliceStable(channels, func(i, j int) bool { return less(channels[i], channels[j]) })
	sort.SliceStable(details, func(i, j int) bool { return less(details[i], details[j]) })
	return channels, details, totals
}

func containsString(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
