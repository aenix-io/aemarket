package sales

import (
	"sort"
	"strings"
	"time"
)

// Provider is the mailbox provider that receives a message; each has its
// own rate limits and reputation, so sending is throttled per provider.
type Provider string

// The providers.
const (
	ProviderGmail     Provider = "gmail"
	ProviderMicrosoft Provider = "microsoft"
	ProviderYahoo     Provider = "yahoo"
	ProviderOther     Provider = "other"
)

// Providers lists the providers in the order they take turns.
var Providers = []Provider{ProviderGmail, ProviderMicrosoft, ProviderYahoo, ProviderOther}

var consumerDomains = map[string]Provider{
	"gmail.com": ProviderGmail, "googlemail.com": ProviderGmail,
	"outlook.com": ProviderMicrosoft, "hotmail.com": ProviderMicrosoft, "live.com": ProviderMicrosoft,
	"msn.com": ProviderMicrosoft, "passport.com": ProviderMicrosoft,
	"yahoo.com": ProviderYahoo, "ymail.com": ProviderYahoo, "rocketmail.com": ProviderYahoo,
	"aol.com": ProviderYahoo, "aim.com": ProviderYahoo,
}

// ProviderOf classifies an address by its domain (consumer domains such as
// gmail.com, hotmail.de, yahoo.co.uk) and, for company domains, by the MX
// hosts of the domain (Google Workspace, Microsoft 365, Yahoo); mx may be
// nil when unknown.
func ProviderOf(email string, mx []string) Provider {
	d := EmailDomain(email)
	if p, ok := consumerDomains[d]; ok {
		return p
	}
	if label := strings.SplitN(d, ".", 2)[0]; strings.Contains(d, ".") {
		switch label {
		case "hotmail", "outlook", "live", "windowslive":
			return ProviderMicrosoft
		case "yahoo", "ymail":
			return ProviderYahoo
		}
	}
	for _, h := range mx {
		h = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
		switch {
		case h == "smtp.google.com" || strings.HasSuffix(h, ".google.com") || strings.HasSuffix(h, ".googlemail.com"):
			return ProviderGmail
		case strings.HasSuffix(h, ".protection.outlook.com") || strings.HasSuffix(h, ".outlook.com") ||
			strings.HasSuffix(h, ".hotmail.com"):
			return ProviderMicrosoft
		case strings.HasSuffix(h, ".yahoodns.net") || strings.HasSuffix(h, ".yahoo.com"):
			return ProviderYahoo
		}
	}
	return ProviderOther
}

// Engagement ranks how recently a person engaged with us: 2 for a reaction,
// a reply or a meeting in the window, 1 for any other touch in the window,
// 0 for none.
func Engagement(personID string, touches []Touch, now time.Time, days int) int {
	if days <= 0 {
		days = DefaultCampaignSettings().EngagedDays
	}
	since := now.AddDate(0, 0, -days).Format("2006-01-02")
	best := 0
	for _, t := range touches {
		if t.PersonID != personID || t.At < since {
			continue
		}
		switch {
		case t.Kind.reaction() || t.Kind == TouchReplied || t.Kind == TouchMeeting ||
			t.Kind == TouchCommercialReply || t.Kind == TouchConnectAccepted:
			return 2
		default:
			best = 1
		}
	}
	return best
}

// SendOrder orders the recipients for sending: engaged people first
// (Engagement 2, then 1, then 0), and within each rank the providers take
// turns (Gmail, Microsoft, Yahoo, others) so that no receiver sees a burst
// from a new domain. mx maps a domain to its MX hosts. The relative order
// of recipients of one provider and rank is kept.
func SendOrder(recipients []AudienceMember, touches []Touch, mx map[string][]string, now time.Time, engagedDays int) []AudienceMember {
	rank := make([]int, len(recipients))
	byPerson := map[string][]Touch{}
	for _, t := range touches {
		if t.PersonID != "" {
			byPerson[t.PersonID] = append(byPerson[t.PersonID], t)
		}
	}
	for i, r := range recipients {
		rank[i] = Engagement(r.PersonID, byPerson[r.PersonID], now, engagedDays)
	}
	out := make([]AudienceMember, 0, len(recipients))
	for want := 2; want >= 0; want-- {
		queues := map[Provider][]AudienceMember{}
		for i, r := range recipients {
			if rank[i] == want {
				p := ProviderOf(r.Email, mx[EmailDomain(r.Email)])
				queues[p] = append(queues[p], r)
			}
		}
		for {
			moved := false
			for _, p := range Providers {
				if q := queues[p]; len(q) > 0 {
					out = append(out, q[0])
					queues[p] = q[1:]
					moved = true
				}
			}
			if !moved {
				break
			}
		}
	}
	return out
}

// NextBatch takes from the ordered queue up to n recipients that the
// per-provider hourly caps still allow, given what was sent to each
// provider in the current hour; a provider without a cap is unlimited. The
// recipients left behind keep their order for the next hour.
func NextBatch(queue []AudienceMember, n int, perHour map[Provider]int, sentThisHour map[Provider]int, mx map[string][]string) (batch, rest []AudienceMember) {
	used := map[Provider]int{}
	for p, c := range sentThisHour {
		used[p] = c
	}
	for _, r := range queue {
		p := ProviderOf(r.Email, mx[EmailDomain(r.Email)])
		capacity, capped := perHour[p]
		if len(batch) >= n || (capped && used[p] >= capacity) {
			rest = append(rest, r)
			continue
		}
		used[p]++
		batch = append(batch, r)
	}
	return batch, rest
}

// ProviderCounts counts the recipients per provider, for the report of a
// campaign before sending.
func ProviderCounts(recipients []AudienceMember, mx map[string][]string) map[Provider]int {
	m := map[Provider]int{}
	for _, r := range recipients {
		m[ProviderOf(r.Email, mx[EmailDomain(r.Email)])]++
	}
	return m
}

// SortedDomains lists the distinct domains of the recipients, for the MX
// lookups the order needs.
func SortedDomains(recipients []AudienceMember) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range recipients {
		if d := EmailDomain(r.Email); d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}
