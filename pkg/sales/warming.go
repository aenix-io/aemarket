package sales

import (
	"hash/fnv"
	"sort"
	"time"
)

// Start warming's queue. A person of a company enters the queue on a day
// and stays in it on every following day until a touch is logged, they are
// snoozed or excluded, or their company is parked: no rotation of the
// research batch and no new day takes them out. Each day adds up to
// Settings.WarmPerDay new people on top of everyone still waiting, so the
// list grows by the day's new people and shrinks only by the people worked.
// Design: docs/design/sales.md, "Start warming".

// warmSegment reports the segments whose companies feed new people into
// the queue.
func warmSegment(s Segment) bool { return s == SegmentDream100 || s == SegmentIntegrator }

// startEligible reports a person who may stand in the queue today: of an
// active company that is not person-centred, cold, with no touch of any
// kind, not snoozed and not alumni. Excluded people are not in the view's
// people at all.
func startEligible(p PersonView, active map[string]CompanyView) bool {
	c, ok := active[p.CompanyID]
	return ok && !c.Parked && !p.Alumni && !p.SnoozedNow && p.Stage == StageCold && p.LastTouch == nil
}

// startQueue derives the day's queue: the people queued on earlier days and
// still eligible, the oldest entry first, then the day's new people. New
// people are picked once a day: when nobody has entered the queue today
// yet, up to perDay of them from the Dream 100 and integrator companies,
// at most startPerCompany a company, the companies by tier, those with
// nobody waiting in the queue first, then those nobody has warmed yet, in
// a rotation that changes by the day; inside a company the deciders first
// (StartPick). left and leftCompanies count the cold people never queued,
// after the day's picks. Pure.
func startQueue(companies []CompanyView, people []PersonView, perDay int, now time.Time) (queue, fresh []string, left, leftCompanies int) {
	today := now.Format("2006-01-02")
	queue, fresh = []string{}, []string{}
	active := map[string]CompanyView{}
	for _, c := range companies {
		if !c.Parked && !c.Segment.PersonCentred() {
			active[c.ID] = c
		}
	}
	filledToday := false
	warmed := map[string]bool{}
	waiting := map[string]int{}
	var carried []PersonView
	pool := map[string][]PersonView{}
	for _, p := range people {
		if dayKey(p.StartQueued) == today {
			filledToday = true
		}
		if p.CompanyID != "" && (p.LastTouch != nil || p.Stage != StageCold) {
			warmed[p.CompanyID] = true
		}
		if !startEligible(p, active) {
			continue
		}
		if p.StartQueued != "" {
			carried = append(carried, p)
			waiting[p.CompanyID]++
			continue
		}
		// A person with a post picked is listed already, until the
		// comment (actions.go, posted): not a new person of the day.
		if p.Post == nil && warmSegment(active[p.CompanyID].Segment) {
			pool[p.CompanyID] = append(pool[p.CompanyID], p)
		}
	}
	ids := make([]string, 0, len(pool))
	for id := range pool {
		ids = append(ids, id)
	}
	sort.SliceStable(ids, func(i, j int) bool {
		a, b := active[ids[i]], active[ids[j]]
		if x, y := tierRank(a.Tier), tierRank(b.Tier); x != y {
			return x < y
		}
		if x, y := waiting[a.ID] > 0, waiting[b.ID] > 0; x != y {
			return !x
		}
		if x, y := warmed[a.ID], warmed[b.ID]; x != y {
			return !x
		}
		if x, y := dayTurn(today, a.ID), dayTurn(today, b.ID); x != y {
			return x < y
		}
		return a.ID < b.ID
	})
	picked := map[string]int{}
	if !filledToday {
		for _, id := range ids {
			if len(fresh) >= perDay {
				break
			}
			for i, p := range StartPick(pool[id]) {
				if i == startPerCompany || len(fresh) >= perDay {
					break
				}
				fresh = append(fresh, p.ID)
				p.StartQueued = today
				carried = append(carried, p)
				picked[id]++
			}
		}
	}
	// The list: the oldest entry first; a day's entries by tier, then by
	// the day's turn of their companies, then in each company's pick
	// order. The day's new people take the place they keep once written
	// down, so the order holds through the day and the days after.
	sort.SliceStable(carried, func(i, j int) bool {
		a, b := carried[i], carried[j]
		if x, y := dayKey(a.StartQueued), dayKey(b.StartQueued); x != y {
			return x < y
		}
		if a.CompanyID != b.CompanyID {
			ca, cb := active[a.CompanyID], active[b.CompanyID]
			if x, y := tierRank(ca.Tier), tierRank(cb.Tier); x != y {
				return x < y
			}
			day := dayKey(a.StartQueued)
			if x, y := dayTurn(day, a.CompanyID), dayTurn(day, b.CompanyID); x != y {
				return x < y
			}
			return a.CompanyID < b.CompanyID
		}
		return startPickLess(a, b)
	})
	for _, p := range carried {
		queue = append(queue, p.ID)
	}
	for _, id := range ids {
		if n := len(pool[id]) - picked[id]; n > 0 {
			left += n
			leftCompanies++
		}
	}
	return queue, fresh, left, leftCompanies
}

// dayTurn is a company's turn on a day: a stable order that changes from
// day to day.
func dayTurn(day, companyID string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(day + "|" + companyID)) // a hash never fails to write
	return h.Sum32()
}

// startPickLess is StartPick's order of two people.
func startPickLess(a, c PersonView) bool {
	if r, s := startRoleRank(a.Role), startRoleRank(c.Role); r != s {
		return r < s
	}
	if r, s := tierRank(a.Tier), tierRank(c.Tier); r != s {
		return r < s
	}
	if r, s := levelRank(a.Level), levelRank(c.Level); r != s {
		return r < s
	}
	return lessName(a.Name, c.Name)
}

// BatchStartPeople is who Start warming listed from the companies before the
// queue existed: the cold people of today's research batch, at most
// startPerCompany a company. The service queues them once, when the queue is
// first recorded, so nobody shown today drops out. Pure.
func BatchStartPeople(v View) []string {
	active := map[string]CompanyView{}
	for _, c := range v.Companies {
		if !c.Parked && !c.Segment.PersonCentred() {
			active[c.ID] = c
		}
	}
	byCompany := map[string][]PersonView{}
	for _, p := range v.People {
		if startEligible(p, active) {
			byCompany[p.CompanyID] = append(byCompany[p.CompanyID], p)
		}
	}
	out := []string{}
	for _, id := range v.Today.Batch {
		for i, p := range StartPick(byCompany[id]) {
			if i == startPerCompany {
				break
			}
			out = append(out, p.ID)
		}
	}
	return out
}
