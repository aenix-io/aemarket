package sales

import (
	"slices"
	"strings"
)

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
	// SkipNoLegalBasis: the person's recorded legal basis is none; they
	// are never mailed.
	SkipNoLegalBasis SkipReason = "no_legal_basis"
	SkipDuplicate    SkipReason = "duplicate"
)

// The grounds a recipient is mailed on (AudienceMember.Basis).
const (
	// GroundConsent: marketing consent.
	GroundConsent = "consent"
	// GroundLegitimateInterest: a legitimate interest or a contract, on a
	// campaign an admin opened to them.
	GroundLegitimateInterest = "legitimate_interest"
	// GroundService: a service notice (consent not required) to a person
	// who gave consent to be contacted about a request, or a customer.
	GroundService = "service"
)

// AudienceMember is one recipient of a campaign.
type AudienceMember struct {
	PersonID  string `json:"person_id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	CompanyID string `json:"company_id,omitempty"`
	// Basis is the ground the person is mailed on: consent,
	// legitimate_interest or service; the footer says it.
	Basis string `json:"basis,omitempty"`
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
	selected := audienceSelector(a, ds)
	suppressed := IndexSuppressions(ds.CRM.Suppressions)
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
		if r, ok := suppressed.Suppressed(e); ok {
			skip(SkipSuppressed, e, string(r))
			continue
		}
		ground, why := MailGround(p, a)
		if ground == "" {
			skip(why, e, "")
			continue
		}
		if seen[e] {
			skip(SkipDuplicate, e, "")
			continue
		}
		seen[e] = true
		res.Recipients = append(res.Recipients, AudienceMember{PersonID: p.ID, Name: p.Name, Email: e, CompanyID: p.CompanyID, Basis: ground})
	}
	return res
}

// audienceSelector reports whether a person belongs to the audience: named,
// a submitter of one of its forms, in one of its segments (their own or
// their company's) or with one of its tags (theirs or their company's).
func audienceSelector(a Audience, ds Dataset) func(Person) bool {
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
	hasTag := func(list []string) bool {
		for _, t := range list {
			if tags[strings.ToLower(strings.TrimSpace(t))] {
				return true
			}
		}
		return false
	}
	return func(p Person) bool {
		if named[p.ID] || submitted[p.ID] || slices.ContainsFunc(p.MergedIDs, func(id string) bool { return named[id] }) {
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
}

// MailGround is the ground a person may get a campaign of the audience on,
// or why they may not:
//
//   - marketing consent is always a ground;
//   - a recorded basis of none never is, whatever the campaign;
//   - a legitimate interest or a contract is one when an admin opened the
//     campaign to them (Audience.LegitimateInterest);
//   - a campaign that does not require consent (a service notice) also
//     reaches people who consented to be contacted about a request, and
//     customers under contract;
//   - nobody else is mailed: a person with no recorded basis has none.
func MailGround(p Person, a Audience) (string, SkipReason) {
	if p.MarketingConsent() {
		return GroundConsent, ""
	}
	basis := p.EffectiveBasis()
	switch {
	case p.LegalBasis != nil && p.LegalBasis.Basis == BasisNone:
		return "", SkipNoLegalBasis
	case basis == BasisConsent && p.LegalBasis != nil:
		return GroundConsent, ""
	case a.LegitimateInterest && (basis == BasisLegitimateInterest || basis == BasisContract):
		return GroundLegitimateInterest, ""
	case !a.ConsentRequired() && (p.Consent != nil || basis == BasisContract):
		return GroundService, ""
	}
	return "", SkipNoConsent
}
