package sales

import (
	"testing"
	"time"
)

func TestAttribution(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	d := Dataset{
		Companies: []Company{{ID: "acme", Name: "Acme", Segment: "dream100"}, {ID: "beta", Name: "Beta", Segment: "integrator"}, {ID: "gamma", Name: "Gamma"}},
		People: []Person{{ID: "ann", Name: "Ann", CompanyID: "acme"}, {ID: "bob", Name: "Bob", CompanyID: "beta"},
			{ID: "cat", Name: "Cat", CompanyID: "gamma"}, {ID: "dan", Name: "Dan", CompanyID: "gamma"}},
		Content:   []Content{{ID: "k1", Title: "Cozystack on bare metal"}},
		Playbooks: []Playbook{{ID: "multi", Name: "Multithread"}},
		Sequences: []Sequence{{CompanyID: "beta", Playbook: "multi", StartedAt: "2026-11-01"}},
		Touches: []Touch{
			{Kind: TouchCommentPost, PersonID: "ann", CompanyID: "acme", At: "2026-10-01"},
			{Kind: TouchContentShared, PersonID: "ann", CompanyID: "acme", At: "2026-11-15", ContentID: "k1"},
			{Kind: TouchMeeting, PersonID: "ann", CompanyID: "acme", At: "2026-12-01"},
			{Kind: TouchCommentPost, PersonID: "bob", At: "2026-12-05", By: "aemarket"}, // the sequence's own step
			{Kind: TouchMeeting, PersonID: "bob", At: "2026-12-06"},
			{Kind: TouchCommentPost, PersonID: "ann", At: "2026-12-20"}, // after the period
			{Kind: TouchMeeting, PersonID: "cat", At: "2026-08-01"},     // before the period
		},
		CRM: CRMData{
			Forms: []Form{{ID: "f1", Title: "Demo request"}},
			Campaigns: []Campaign{{ID: "n1", Name: "December news", Recipients: []RecipientResult{
				{PersonID: "dan", Email: "dan@gamma.io", Status: RecipientDelivered, At: "2026-12-02T10:00:00Z"},
				{PersonID: "cat", Email: "cat@gamma.io", Status: RecipientQueued}}}},
			Deals: []Deal{
				{ID: "d1", Title: "Acme — Cozystack", CompanyID: "acme", PersonIDs: []string{"ann"}, Status: DealOpen, Amount: 1000, Currency: "USD", CreatedAt: "2026-12-02T09:00:00Z"},
				{ID: "d2", Title: "Gamma", CompanyID: "gamma", PrimaryPersonID: "dan", Status: DealWon, Amount: 500, Currency: "USD", FormID: "f1", CreatedAt: "2026-12-10T09:00:00Z"},
				{ID: "d3", Title: "Lead", PersonIDs: []string{"cat"}, Status: DealLead, Source: "inbound", CreatedAt: "2026-12-11T09:00:00Z"},
				{ID: "d4", Title: "Old", CompanyID: "acme", Status: DealOpen, Amount: 9, CreatedAt: "2026-01-02T09:00:00Z"},
			},
		},
	}
	st := DefaultSettings()
	st.Currency = "USD"
	rep := Attribution(d, st, "2026-11-01", "2026-12-18", "", now)
	if rep.Model != AttrFirst || len(rep.Outcomes) != 5 {
		t.Fatalf("two meetings, two deals and a lead in the period: %+v", rep.Outcomes)
	}
	by := map[string]AttrOutcome{}
	for _, o := range rep.Outcomes {
		by[o.Kind+":"+o.PersonID+o.DealID] = o
	}
	cases := []struct {
		key         string
		first, last AttrTouch
		touches     int
	}{
		{"meeting:ann", AttrTouch{ChannelWarming, "Dream 100", "2026-10-01"}, AttrTouch{ChannelContent, "Cozystack on bare metal", "2026-11-15"}, 2},
		{"meeting:bob", AttrTouch{ChannelSequence, "Multithread", "2026-11-01"}, AttrTouch{ChannelSequence, "Multithread", "2026-11-01"}, 1},
		{"deal:annd1", AttrTouch{ChannelWarming, "Dream 100", "2026-10-01"}, AttrTouch{ChannelContent, "Cozystack on bare metal", "2026-11-15"}, 2},
		{"deal:dand2", AttrTouch{ChannelCampaign, "December news", "2026-12-02"}, AttrTouch{ChannelForm, "Demo request", "2026-12-10"}, 2},
		{"lead:catd3", AttrTouch{ChannelSource, "inbound", "2026-12-11"}, AttrTouch{ChannelSource, "inbound", "2026-12-11"}, 1},
	}
	for _, c := range cases {
		o, ok := by[c.key]
		if !ok || o.First != c.first || o.Last != c.last || o.Touches != c.touches {
			t.Fatalf("%s: %+v", c.key, o)
		}
	}
	if rep.Totals.Meetings != 2 || rep.Totals.Deals != 2 || rep.Totals.Leads != 1 || rep.Totals.Pipeline != 1500 || rep.Totals.Won != 500 {
		t.Fatalf("totals %+v", rep.Totals)
	}
	if ch := rep.Channels[0]; ch.Channel != ChannelWarming || ch.Meetings != 1 || ch.Deals != 1 || ch.Pipeline != 1000 {
		t.Fatalf("the channel that brought the most pipeline comes first: %+v", rep.Channels)
	}
	last := Attribution(d, st, "2026-11-01", "2026-12-18", AttrLast, now)
	for _, ch := range last.Channels {
		if ch.Channel == ChannelForm && (ch.Deals != 1 || ch.Won != 500) {
			t.Fatalf("by the last touch the form brought the won deal: %+v", ch)
		}
		if ch.Channel == ChannelWarming {
			t.Fatalf("by the last touch warming brought nothing: %+v", last.Channels)
		}
	}
}
