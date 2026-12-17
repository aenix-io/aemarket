package sales

import "strings"

// SkipReason is why a selected person gets no message of a campaign.
type SkipReason string

// The skip reasons, in the order they are checked.
const (
	SkipExcluded     SkipReason = "excluded"
	SkipAlumni       SkipReason = "alumni"
	SkipNoEmail      SkipReason = "no_email"
	SkipInvalidEmail SkipReason = "invalid_email"
	SkipSuppressed   SkipReason = "suppressed"
	SkipNoConsent    SkipReason = "no_consent"
	SkipDuplicate    SkipReason = "duplicate"
)

// AudienceMember is one recipient of a campaign.
type AudienceMember struct {
	PersonID  string `json:"person_id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	CompanyID string `json:"company_id,omitempty"`
}

// AudienceSkip is a selected person left out, and why.
type AudienceSkip struct {
	PersonID string     `json:"person_id"`
	Name     string     `json:"name,omitempty"`
	Email    string     `json:"email,omitempty"`
	Reason   SkipReason `json:"reason"`
	// Detail is the suppression reason for SkipSuppressed.
	Detail string `json:"detail,omitempty"`
}

// AudienceResult is who a campaign goes to and who was left out.
type AudienceResult struct {
	Recipients []AudienceMember `json:"recipients"`
	Skipped    []AudienceSkip   `json:"skipped"`
}

// SkippedBy counts the skipped people by reason.
func (r AudienceResult) SkippedBy() map[SkipReason]int {
	m := map[SkipReason]int{}
	for _, s := range r.Skipped {
		m[s.Reason]++
	}
	return m
}

// BuildAudience selects the people of a campaign from the dataset — the
// union of the audience's segments (the person's own or their company's),
// tags (the person's or their company's), named people and the people who
// submitted its forms — and leaves out, in this order, excluded people,
// alumni (their address is the old employer's), people without an address
// or with an invalid one, suppressed addresses, people without marketing
// consent when the audience requires it, and second copies of an address.
// The recipients keep the order of the dataset's people.
func BuildAudience(c Campaign, ds Dataset) AudienceResult {
	res := AudienceResult{Recipients: []AudienceMember{}, Skipped: []AudienceSkip{}}
	a := c.Audience
	if a.Empty() {
		return res
	}
	companies := make(map[string]Company, len(ds.Companies))
	for _, co := range ds.Companies {
		companies[co.ID] = co
	}
	segments := map[Segment]bool{}
	for _, s := range a.Segments {
		segments[s] = true
	}
	tags := map[string]bool{}
	for _, t := range a.Tags {
		tags[strings.ToLower(strings.TrimSpace(t))] = true
	}
	named := map[string]bool{}
	for _, id := range a.PersonIDs {
		named[id] = true
	}
	forms := map[string]bool{}
	for _, id := range a.FormIDs {
		forms[id] = true
	}
	submitted := map[string]bool{}
	if len(forms) > 0 {
		for _, s := range ds.CRM.Submissions {
			if forms[s.FormID] && s.PersonID != "" {
				submitted[s.PersonID] = true
			}
		}
	}
	suppressed := map[string]SuppressionReason{}
	for _, s := range ds.CRM.Suppressions {
		if e, ok := NormalizeEmail(s.Email); ok {
			if _, seen := suppressed[e]; !seen {
				suppressed[e] = s.Reason
			}
		}
	}
	hasTag := func(list []string) bool {
		for _, t := range list {
			if tags[strings.ToLower(strings.TrimSpace(t))] {
				return true
			}
		}
		return false
	}
	selected := func(p Person) bool {
		if named[p.ID] || submitted[p.ID] {
			return true
		}
		co, hasCo := companies[p.CompanyID]
		if len(segments) > 0 {
			if p.Segment != "" && segments[p.Segment] {
				return true
			}
			if p.Segment == "" && hasCo && segments[co.Segment] {
				return true
			}
		}
		if len(tags) > 0 && (hasTag(p.Tags) || (hasCo && hasTag(co.Tags))) {
			return true
		}
		return false
	}
	seen := map[string]bool{}
	for _, p := range ds.People {
		if !selected(p) {
			continue
		}
		skip := func(r SkipReason, email, detail string) {
			res.Skipped = append(res.Skipped, AudienceSkip{PersonID: p.ID, Name: p.Name, Email: email, Reason: r, Detail: detail})
		}
		switch {
		case p.Excluded != nil:
			skip(SkipExcluded, p.Email, "")
			continue
		case p.Alumni:
			skip(SkipAlumni, p.Email, "")
			continue
		case strings.TrimSpace(p.Email) == "":
			skip(SkipNoEmail, "", "")
			continue
		}
		e, ok := NormalizeEmail(p.Email)
		if !ok {
			skip(SkipInvalidEmail, p.Email, "")
			continue
		}
		if r, ok := suppressed[e]; ok {
			skip(SkipSuppressed, e, string(r))
			continue
		}
		if a.ConsentRequired() && !p.MarketingConsent() {
			skip(SkipNoConsent, e, "")
			continue
		}
		if seen[e] {
			skip(SkipDuplicate, e, "")
			continue
		}
		seen[e] = true
		res.Recipients = append(res.Recipients, AudienceMember{PersonID: p.ID, Name: p.Name, Email: e, CompanyID: p.CompanyID})
	}
	return res
}
