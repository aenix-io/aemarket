package sales

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// CampaignSettings are the sending rules of the newsletter service; the
// campaigns part of sales.yaml.
type CampaignSettings struct {
	// SendingDomain is the subdomain bulk mail goes from (news.aenix.io);
	// MainDomain is the domain of the people's own mail, never used for bulk.
	SendingDomain string `yaml:"sending_domain" json:"sending_domain"`
	MainDomain    string `yaml:"main_domain" json:"main_domain"`
	// ReturnPathDomain is the envelope sender's domain the relay's bounces
	// come back to (bounce.news.aenix.io); empty is the sending domain.
	ReturnPathDomain string `yaml:"return_path_domain,omitempty" json:"return_path_domain,omitempty"`
	// DKIMSelectors are the selectors the relay signs with.
	DKIMSelectors []string `yaml:"dkim_selectors,omitempty" json:"dkim_selectors,omitempty"`
	// RelaySPFInclude is the domain the SPF record must include
	// (amazonses.com for Amazon SES).
	RelaySPFInclude string `yaml:"relay_spf_include,omitempty" json:"relay_spf_include,omitempty"`
	// UnsubscribeBaseURL is where one-click unsubscribe links point, and
	// UnsubscribeMailbox the mailto: address of List-Unsubscribe.
	UnsubscribeBaseURL string `yaml:"unsubscribe_base_url,omitempty" json:"unsubscribe_base_url,omitempty"`
	// CompanyName is who the unsubscribe page names when the mail theme
	// has no company name.
	CompanyName        string       `yaml:"company_name,omitempty" json:"company_name,omitempty"`
	UnsubscribeMailbox string       `yaml:"unsubscribe_mailbox,omitempty" json:"unsubscribe_mailbox,omitempty"`
	Ramp               RampSettings `yaml:"ramp" json:"ramp"`
	// ProviderPerHour caps the messages an hour per receiving provider;
	// a missing provider has no cap.
	ProviderPerHour map[Provider]int `yaml:"provider_per_hour,omitempty" json:"provider_per_hour,omitempty"`
	// EngagedDays is how far back a reaction or a touch makes a recipient
	// engaged (sent first).
	EngagedDays int `yaml:"engaged_days" json:"engaged_days"`
	// ClickTracking rewrites links through the branded link domain; open
	// tracking does not exist (pixels hurt inbox placement).
	// ClickTracking is the default of a new campaign's click tracking
	// (Campaign.ClickTracking); ClickTrackingHost is the https origin of the
	// /c/<token> redirects, empty is the server's public URL.
	ClickTracking     bool   `yaml:"click_tracking" json:"click_tracking"`
	ClickTrackingHost string `yaml:"click_tracking_host,omitempty" json:"click_tracking_host,omitempty"`
	// PostalAddress is the company's postal address for the footer of
	// sequence emails and the default of new senders (ValidatePostalAddress).
	PostalAddress string `yaml:"postal_address,omitempty" json:"postal_address"`
	// PrivacyURL is the privacy notice the footers link to.
	PrivacyURL string `yaml:"privacy_url,omitempty" json:"privacy_url"`
	// SequenceFooter adds the opt-out line, the postal address and the
	// List-Unsubscribe headers to every sequence email; unset is on.
	SequenceFooter *bool `yaml:"sequence_footer,omitempty" json:"sequence_footer"`
	// SequenceOptOutLine is the footer's opt-out line; empty is
	// DefaultOptOutLine.
	SequenceOptOutLine string `yaml:"sequence_opt_out_line,omitempty" json:"sequence_opt_out_line"`
	// Hold are the rates that warn and that hold all sending.
	Hold HoldSettings `yaml:"hold" json:"hold"`
	// SoftBounceLimit is how many soft bounces in a row suppress an
	// address; 0 is DefaultSoftBounceLimit.
	SoftBounceLimit int `yaml:"soft_bounce_limit,omitempty" json:"soft_bounce_limit"`
	// SeedAddresses are the owner's test inboxes (Gmail, Outlook, Yahoo,
	// Microsoft 365) a seed test goes to.
	SeedAddresses []string `yaml:"seed_addresses,omitempty" json:"seed_addresses"`
	// State is the sender's hold; the server keeps it and ignores what an
	// edit of the settings sends.
	State SendingState `yaml:"state,omitempty" json:"state"`
}

// SequenceFooterOn reports whether sequence emails get the footer.
func (s CampaignSettings) SequenceFooterOn() bool {
	return s.SequenceFooter == nil || *s.SequenceFooter
}

// Validate checks the settings an admin edits: the postal address when
// set, https addresses for the privacy notice and the unsubscribe base,
// valid seed addresses.
func (s CampaignSettings) Validate() error {
	if strings.TrimSpace(s.PostalAddress) != "" {
		if err := ValidatePostalAddress(s.PostalAddress); err != nil {
			return fmt.Errorf("postal address: %w", err)
		}
	}
	for name, u := range map[string]string{"privacy notice URL": s.PrivacyURL, "unsubscribe base URL": s.UnsubscribeBaseURL, "click tracking host": s.ClickTrackingHost} {
		if u = strings.TrimSpace(u); u != "" && (!strings.HasPrefix(strings.ToLower(u), "https://") || !ValidURL(u)) {
			return fmt.Errorf("the %s must be an https address", name)
		}
	}
	if len(s.SeedAddresses) > MaxSeeds {
		return fmt.Errorf("at most %d seed addresses", MaxSeeds)
	}
	for _, a := range s.SeedAddresses {
		if _, ok := NormalizeEmail(a); !ok {
			return fmt.Errorf("seed address %q is not an email address", a)
		}
	}
	for _, sel := range s.DKIMSelectors {
		if sel = strings.TrimSpace(sel); sel == "" || strings.ContainsAny(sel, " ./\\@") {
			return fmt.Errorf("DKIM selector %q is not a selector (letters, digits, dashes)", sel)
		}
	}
	if s.SoftBounceLimit < 0 {
		return fmt.Errorf("the soft-bounce limit cannot be negative")
	}
	return nil
}

// RampSettings is how a new sending domain warms up.
type RampSettings struct {
	// Start is the first day's volume.
	Start int `yaml:"start" json:"start"`
	// Growth multiplies the allowance after a clean day.
	Growth float64 `yaml:"growth" json:"growth"`
	// MaxBounceRate and MaxComplaintRate are the rates (0–1) above which a
	// day counts as a breach and halves the allowance.
	MaxBounceRate    float64 `yaml:"max_bounce_rate" json:"max_bounce_rate"`
	MaxComplaintRate float64 `yaml:"max_complaint_rate" json:"max_complaint_rate"`
	// Max caps the allowance; 0 is no cap.
	Max int `yaml:"max,omitempty" json:"max,omitempty"`
}

// DefaultRampSettings: 50 a day, ×1.5 after each clean day while bounces
// stay under 2% and complaints under 0.1%.
func DefaultRampSettings() RampSettings {
	return RampSettings{Start: 50, Growth: 1.5, MaxBounceRate: 0.02, MaxComplaintRate: 0.001}
}

// Normalized fills unset or invalid values with the defaults.
func (r RampSettings) Normalized() RampSettings {
	d := DefaultRampSettings()
	if r.Start <= 0 {
		r.Start = d.Start
	}
	if r.Growth <= 1 {
		r.Growth = d.Growth
	}
	if r.MaxBounceRate <= 0 || r.MaxBounceRate >= 1 {
		r.MaxBounceRate = d.MaxBounceRate
	}
	if r.MaxComplaintRate <= 0 || r.MaxComplaintRate >= 1 {
		r.MaxComplaintRate = d.MaxComplaintRate
	}
	if r.Max < 0 {
		r.Max = 0
	}
	return r
}

// DefaultCampaignSettings are the defaults for aenix.io.
func DefaultCampaignSettings() CampaignSettings {
	return CampaignSettings{
		SendingDomain:   "news.aenix.io",
		MainDomain:      "aenix.io",
		RelaySPFInclude: "amazonses.com",
		Ramp:            DefaultRampSettings(),
		ProviderPerHour: map[Provider]int{ProviderGmail: 200, ProviderMicrosoft: 150, ProviderYahoo: 100},
		EngagedDays:     90,
	}
}

// Normalized fills unset values with the defaults.
func (s CampaignSettings) Normalized() CampaignSettings {
	d := DefaultCampaignSettings()
	if s.SendingDomain == "" {
		s.SendingDomain = d.SendingDomain
	}
	if s.MainDomain == "" {
		s.MainDomain = d.MainDomain
	}
	if s.RelaySPFInclude == "" {
		s.RelaySPFInclude = d.RelaySPFInclude
	}
	if s.ReturnPathDomain == "" {
		s.ReturnPathDomain = s.SendingDomain
	}
	if s.ProviderPerHour == nil {
		s.ProviderPerHour = d.ProviderPerHour
	}
	if s.EngagedDays <= 0 {
		s.EngagedDays = d.EngagedDays
	}
	s.Ramp = s.Ramp.Normalized()
	s.Hold = s.Hold.Normalized()
	if s.SoftBounceLimit <= 0 {
		s.SoftBounceLimit = DefaultSoftBounceLimit
	}
	if strings.TrimSpace(s.SequenceOptOutLine) == "" {
		s.SequenceOptOutLine = DefaultOptOutLine
	}
	return s
}

// DaySend is one day of campaign mail from the sending domain.
type DaySend struct {
	Day        string `yaml:"day" json:"day"`
	Sent       int    `yaml:"sent" json:"sent"`
	Bounced    int    `yaml:"bounced" json:"bounced"`
	Complained int    `yaml:"complained" json:"complained"`
}

// BounceRate is the day's bounces over sends.
func (d DaySend) BounceRate() float64 {
	if d.Sent == 0 {
		return 0
	}
	return float64(d.Bounced) / float64(d.Sent)
}

// ComplaintRate is the day's complaints over sends.
func (d DaySend) ComplaintRate() float64 {
	if d.Sent == 0 {
		return 0
	}
	return float64(d.Complained) / float64(d.Sent)
}

// Breach reports a day whose bounce or complaint rate reached the limit.
func (d DaySend) Breach(r RampSettings) bool {
	r = r.Normalized()
	return d.Sent > 0 && (d.BounceRate() >= r.MaxBounceRate || d.ComplaintRate() >= r.MaxComplaintRate)
}

// DailyAllowance is how many campaign messages the sending domain may send
// today, replaying the days sent so far in date order: the allowance starts
// at Start; a breached day halves it (never under a tenth of Start); a clean
// day that used at least half of its allowance multiplies it by Growth (a
// day of a handful of messages proves nothing); a day without sends leaves
// it as it is. Max caps the result.
func DailyAllowance(history []DaySend, r RampSettings) int {
	r = r.Normalized()
	days := append([]DaySend(nil), history...)
	sort.SliceStable(days, func(i, j int) bool { return days[i].Day < days[j].Day })
	floor := int(math.Ceil(float64(r.Start) / 10))
	allowance := r.Start
	for _, d := range days {
		switch {
		case d.Sent == 0:
		case d.Breach(r):
			allowance /= 2
			if allowance < floor {
				allowance = floor
			}
		case d.Sent*2 >= allowance:
			allowance = int(math.Ceil(float64(allowance) * r.Growth))
		}
		if r.Max > 0 && allowance > r.Max {
			allowance = r.Max
		}
	}
	return allowance
}

// RampPlan spreads total messages over days starting with today's
// allowance and growing it as clean days would; each entry is one day's
// volume. A campaign above the day's allowance is sent this way.
func RampPlan(total, todayAllowance int, r RampSettings) []int {
	r = r.Normalized()
	if total <= 0 {
		return nil
	}
	if todayAllowance <= 0 {
		todayAllowance = r.Start
	}
	var plan []int
	a := todayAllowance
	for total > 0 {
		n := a
		if n > total {
			n = total
		}
		plan = append(plan, n)
		total -= n
		if n*2 >= a {
			a = int(math.Ceil(float64(a) * r.Growth))
		}
		if r.Max > 0 && a > r.Max {
			a = r.Max
		}
	}
	return plan
}
