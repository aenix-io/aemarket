package portal

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aenix-io/aemarket/pkg/crmapi"
	"github.com/aenix-io/aemarket/pkg/platform/mail"
	"github.com/aenix-io/aemarket/pkg/portal"
)

// The kinds of projections this module delivers.
const (
	kindOrganization = "organization"
	kindMember       = "member"
)

// organizationRecord is what a guest may know of their own organization and
// of the employee who answers for it. projections.yaml lists the fields.
type organizationRecord struct {
	Name         string `json:"name"`
	Phase        string `json:"phase"`
	Language     string `json:"language"`
	ContactName  string `json:"contact_name"`
	ContactTitle string `json:"contact_title"`
	ContactEmail string `json:"contact_email"`
}

// memberRecord is what the portal needs to let a guest in.
type memberRecord struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	ExpiresAt string `json:"expires_at"`
	State     string `json:"state"`
}

// The phases of a space, as the guest's organization stands with us.
const (
	phaseSale    = "sale"
	phaseProject = "project"
	phasePartner = "partner"
)

// phaseOf is the phase of a company on a face: a client is one with a deal
// that was won.
func phaseOf(crm crmapi.CRM, f portal.Face, companyID string) (string, error) {
	if f == portal.Partner {
		return phasePartner, nil
	}
	deals, err := crm.Deals(companyID)
	if err != nil {
		return "", fmt.Errorf("deals: %w", err)
	}
	if slices.ContainsFunc(deals, func(x crmapi.Deal) bool { return x.Status == crmapi.DealWon }) {
		return phaseProject, nil
	}
	return phaseSale, nil
}

// projection is a record as it is delivered. The organization is the key of
// the space.
type projection struct {
	Kind         string          `json:"kind"`
	Key          string          `json:"key"`
	Organization string          `json:"organization"`
	Version      int64           `json:"version"`
	Hash         string          `json:"hash"`
	Record       json.RawMessage `json:"record"`
}

// maxText is the longest name or title the portal takes, in characters.
const maxText = 300

// line is a text as the portal takes it: one line without control
// characters, no longer than maxText. The CRM's own records are not that
// strict, and a name pasted with a line break must not cost the guest the
// access.
func line(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD")))
	if utf8.RuneCountInString(s) > maxText {
		s = strings.TrimSpace(string([]rune(s)[:maxText]))
	}
	return s
}

// contactAddress is an employee's address if the portal takes it, or none:
// the guest then sees the name alone.
func contactAddress(s string) string {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	if a, ok := mail.Normalize(low); !ok || a != low {
		return ""
	}
	return s
}

func project(kind, key, organization string, version int64, record any) (projection, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return projection{}, fmt.Errorf("%s %s: %w", kind, key, err)
	}
	sum := sha256.Sum256(raw)
	return projection{Kind: kind, Key: key, Organization: organization, Version: version, Hash: hex.EncodeToString(sum[:]), Record: raw}, nil
}

// desired are the projections a face must hold now: the live memberships
// and the organizations that have one.
func desired(crm crmapi.CRM, d portal.Data, f portal.Face, now time.Time) ([]projection, error) {
	var out []projection
	for _, s := range d.Spaces {
		if s.Face != f || s.State != portal.SpaceOpen {
			continue
		}
		var members []projection
		for _, m := range d.Members {
			if m.SpaceID != s.ID || !m.Live(now) {
				continue
			}
			p, err := crm.Person(m.PersonID)
			if errors.Is(err, crmapi.ErrNotFound) {
				continue // deleted a moment ago: the sweep closes it
			}
			if err != nil {
				return nil, fmt.Errorf("person: %w", err)
			}
			x, err := project(kindMember, m.ID, s.ID, m.Version, memberRecord{
				Name: line(p.Name), Email: m.Email, Role: m.Role, ExpiresAt: m.ExpiresAt, State: string(m.StateAt(now)),
			})
			if err != nil {
				return nil, err
			}
			members = append(members, x)
		}
		if len(members) == 0 {
			continue
		}
		org, err := organizationOf(crm, s)
		if errors.Is(err, crmapi.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(append(out, org), members...)
	}
	return out, nil
}

func organizationOf(crm crmapi.CRM, s portal.Space) (projection, error) {
	c, err := crm.Company(s.CompanyID)
	if err != nil {
		return projection{}, fmt.Errorf("company: %w", err)
	}
	phase, err := phaseOf(crm, s.Face, c.ID)
	if err != nil {
		return projection{}, err
	}
	rec := organizationRecord{Name: cmp.Or(line(c.Name), line(c.Domain)), Phase: phase, Language: s.Language}
	// An employee who left the company is no contact any more; the guest
	// then sees that a new one is being named.
	e, err := crm.Employee(s.Responsible)
	if err != nil && !errors.Is(err, crmapi.ErrNotFound) {
		return projection{}, fmt.Errorf("employee: %w", err)
	}
	if err == nil {
		rec.ContactName, rec.ContactTitle, rec.ContactEmail = line(e.Name), line(s.Title), contactAddress(e.Email)
	}
	return project(kindOrganization, s.ID, s.ID, 0, rec)
}

// digest sums up what a face holds of a kind, so that both sides can tell
// that nothing is missing and nothing is left over. The portal computes the
// same: the lines "key, version, hash" by key.
func digest(ps []projection, kind string) string {
	var own []projection
	for _, p := range ps {
		if p.Kind == kind {
			own = append(own, p)
		}
	}
	slices.SortFunc(own, func(a, b projection) int { return cmp.Compare(a.Key, b.Key) })
	var b strings.Builder
	for _, p := range own {
		fmt.Fprintf(&b, "%s\t%d\t%s\n", p.Key, p.Version, p.Hash)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
