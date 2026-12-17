package sales

import (
	"sort"
	"strings"
	"time"
)

// The send history of the sending domain and the per-recipient events,
// read from the campaigns' recipient results.

// left reports a result whose message went out (any status but queued and
// failed).
func left(r RecipientResult) bool {
	return r.Status != "" && r.Status != RecipientQueued && r.Status != RecipientFailed
}

// SendHistory is one entry per day campaign mail went out, in date order:
// the messages sent that day (by the day of At, in UTC), and of them the
// hard bounces and the complaints. DailyAllowance replays it.
func SendHistory(campaigns []Campaign) []DaySend {
	days := map[string]*DaySend{}
	for _, c := range campaigns {
		for _, r := range c.Recipients {
			if !left(r) || len(r.At) < 10 {
				continue
			}
			day := r.At[:10]
			ds := days[day]
			if ds == nil {
				ds = &DaySend{Day: day}
				days[day] = ds
			}
			ds.Sent++
			switch r.Status {
			case RecipientBouncedHard:
				ds.Bounced++
			case RecipientComplained:
				ds.Complained++
			}
		}
	}
	out := make([]DaySend, 0, len(days))
	for _, d := range days {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out
}

// SentOn counts the campaign messages sent on a day (UTC).
func SentOn(campaigns []Campaign, day string) int {
	n := 0
	for _, c := range campaigns {
		for _, r := range c.Recipients {
			if left(r) && strings.HasPrefix(r.At, day) {
				n++
			}
		}
	}
	return n
}

// SentSince counts the messages sent at or after a moment per provider
// (the hourly caps).
func SentSince(campaigns []Campaign, since time.Time) map[Provider]int {
	m := map[Provider]int{}
	for _, c := range campaigns {
		for _, r := range c.Recipients {
			if !left(r) {
				continue
			}
			t, err := time.Parse(time.RFC3339, r.At)
			if err != nil || t.Before(since) {
				continue
			}
			p := r.Provider
			if p == "" {
				p = ProviderOf(r.Email, nil)
			}
			m[p]++
		}
	}
	return m
}

// recipientRank orders the statuses by how final they are: an event never
// replaces a later one (a delivery reported after a complaint keeps the
// complaint).
var recipientRank = map[RecipientStatus]int{
	RecipientQueued: 0, RecipientFailed: 1, RecipientSending: 1, RecipientUnknown: 1, RecipientSent: 2, RecipientBouncedSoft: 3, RecipientDelivered: 4,
	RecipientUnsubscribed: 5, RecipientBouncedHard: 6, RecipientComplained: 7,
}

// ApplyRecipientEvent sets a reported status on a result when it is more
// final than the one it has; ok is false when the event changes nothing.
func ApplyRecipientEvent(r RecipientResult, status RecipientStatus, at, detail string) (RecipientResult, bool) {
	if !status.Valid() || recipientRank[status] <= recipientRank[r.Status] {
		return r, false
	}
	r.Status, r.EventAt = status, at
	if detail != "" {
		r.Error = detail
	}
	return r, true
}

// Suppressed reports the suppression reason of an address; ok is false for
// an address that may get mail.
func Suppressed(list []Suppression, email string) (SuppressionReason, bool) {
	e, ok := NormalizeEmail(email)
	if !ok {
		return "", false
	}
	for _, s := range list {
		if s.Active() && s.Matches(e) {
			return s.Reason, true
		}
	}
	return "", false
}

// SuppressionSet answers Suppressed for many addresses at once: the
// active entries by address and by hash.
type SuppressionSet struct {
	byEmail map[string]SuppressionReason
	byHash  map[string]SuppressionReason
}

// IndexSuppressions indexes the active entries of a list.
func IndexSuppressions(list []Suppression) SuppressionSet {
	ix := SuppressionSet{byEmail: map[string]SuppressionReason{}, byHash: map[string]SuppressionReason{}}
	for _, s := range list {
		if !s.Active() {
			continue
		}
		if e, ok := NormalizeEmail(s.Email); ok {
			if _, seen := ix.byEmail[e]; !seen {
				ix.byEmail[e] = s.Reason
			}
		} else if s.Hash != "" {
			if _, seen := ix.byHash[s.Hash]; !seen {
				ix.byHash[s.Hash] = s.Reason
			}
		}
	}
	return ix
}

// Suppressed reports the reason a normalized address is suppressed.
func (ix SuppressionSet) Suppressed(email string) (SuppressionReason, bool) {
	if r, ok := ix.byEmail[email]; ok {
		return r, true
	}
	if len(ix.byHash) == 0 {
		return "", false
	}
	r, ok := ix.byHash[HashEmail(email)]
	return r, ok
}

// PersonCampaign is one campaign message a person got, for their timeline.
type PersonCampaign struct {
	CampaignID string          `json:"campaign_id"`
	Name       string          `json:"name"`
	Subject    string          `json:"subject"`
	Email      string          `json:"email"`
	Status     RecipientStatus `json:"status"`
	At         string          `json:"at"`
	EventAt    string          `json:"event_at,omitempty"`
	Clicked    bool            `json:"clicked,omitempty"`
	Replied    bool            `json:"replied,omitempty"`
}

// CampaignsOf lists the campaign messages that went to the people (by
// person id), newest first; queued messages are not yet on a timeline.
func CampaignsOf(campaigns []Campaign, personIDs map[string]bool) map[string][]PersonCampaign {
	out := map[string][]PersonCampaign{}
	for _, c := range campaigns {
		for _, r := range c.Recipients {
			if r.PersonID == "" || !personIDs[r.PersonID] || r.Status == RecipientQueued || r.At == "" {
				continue
			}
			out[r.PersonID] = append(out[r.PersonID], PersonCampaign{CampaignID: c.ID, Name: c.Name, Subject: c.Subject,
				Email: r.Email, Status: r.Status, At: r.At, EventAt: r.EventAt, Clicked: r.Clicked, Replied: r.Replied})
		}
	}
	for id := range out {
		xs := out[id]
		sort.SliceStable(xs, func(i, j int) bool { return xs[i].At > xs[j].At })
	}
	return out
}
