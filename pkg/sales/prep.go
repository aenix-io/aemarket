package sales

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// What an assistant prepares for the owner's day: people excluded from the
// work with a reason, the post to comment on next, and the rows of today's
// Actions marked as prepared for someone. LinkedIn is opened by people only;
// these records keep what they found. Design: docs/design/assistant-prep.md.

// ExclusionReason is why a person was taken out of the work.
type ExclusionReason string

// The exclusion reasons.
const (
	ExcludedBrokenAccount ExclusionReason = "broken_account"
	ExcludedWrongPerson   ExclusionReason = "wrong_person"
	ExcludedNotRelevant   ExclusionReason = "not_relevant"
	ExcludedDuplicate     ExclusionReason = "duplicate"
	ExcludedOther         ExclusionReason = "other"
)

// ExclusionReasons lists every reason.
var ExclusionReasons = []ExclusionReason{ExcludedBrokenAccount, ExcludedWrongPerson, ExcludedNotRelevant, ExcludedDuplicate, ExcludedOther}

// Valid reports whether r is a known reason.
func (r ExclusionReason) Valid() bool {
	for _, x := range ExclusionReasons {
		if r == x {
			return true
		}
	}
	return false
}

// Exclusion records that a person left every list: why, who decided and
// when. Their touches stay.
type Exclusion struct {
	Reason ExclusionReason `yaml:"reason" json:"reason"`
	Note   string          `yaml:"note,omitempty" json:"note,omitempty"`
	By     string          `yaml:"by,omitempty" json:"by,omitempty"`
	At     string          `yaml:"at,omitempty" json:"at,omitempty"`
}

// PostAboutMax is the longest "about" line of a post pick, in characters.
const PostAboutMax = 200

// PostPick is the post of a person to comment on next, as someone found it
// on LinkedIn by hand.
type PostPick struct {
	URL   string `yaml:"url" json:"url"`
	About string `yaml:"about,omitempty" json:"about,omitempty"`
	By    string `yaml:"by,omitempty" json:"by,omitempty"`
	At    string `yaml:"at,omitempty" json:"at,omitempty"`
}

// ValidPostURL reports an absolute http or https address.
func ValidPostURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// ValidPostAbout reports an "about" line: one line, at most PostAboutMax
// characters.
func ValidPostAbout(s string) bool {
	return !strings.ContainsAny(s, "\r\n") && utf8.RuneCountInString(s) <= PostAboutMax
}

// DefaultPrepFor is who rows are prepared for when neither the person nor
// the company names an owner.
const DefaultPrepFor = "tym83"

// Prep marks a person's or a company's row of the Actions as prepared for
// someone on a day. A mark counts only on its day: yesterday's simply stops
// applying, except on a person with a post picked, where it holds until the
// comment is logged.
type Prep struct {
	For  string `yaml:"for" json:"for"`
	Date string `yaml:"date" json:"date"`
	By   string `yaml:"by,omitempty" json:"by,omitempty"`
	At   string `yaml:"at,omitempty" json:"at,omitempty"`
}

// On is the mark when it applies on a day, else nil.
func (p *Prep) On(day string) *Prep {
	if p == nil || p.Date != day {
		return nil
	}
	return p
}

// PrepFor is who a row is prepared for by default: the person's owner, else
// the company's, else DefaultPrepFor.
func PrepFor(personOwner, companyOwner string) string {
	for _, o := range []string{personOwner, companyOwner} {
		if o = strings.TrimSpace(o); o != "" {
			return o
		}
	}
	return DefaultPrepFor
}

// CommentTouch reports a touch that comments on a person's post: logging
// one uses up the post picked for them.
func CommentTouch(k TouchKind) bool { return k == TouchCommentPost || k == TouchSameThread }

// ViewPrepared is the Actions view of only the rows prepared for someone.
const ViewPrepared = "prepared"

// PreparedFor keeps, in every group and in order, only the rows prepared
// today for who; the groups stay, empty or not. Pure.
func PreparedFor(groups []ActionGroup, who string) []ActionGroup {
	out := make([]ActionGroup, 0, len(groups))
	for _, g := range groups {
		x := ActionGroup{Kind: g.Kind, Title: g.Title, Items: []ActionItem{}}
		for _, it := range g.Items {
			if it.Prepared != nil && it.Prepared.For == who {
				x.Items = append(x.Items, it)
			}
		}
		out = append(out, x)
	}
	return out
}

// attachPrep sets each row's mark of today and, on a person's row, the post
// picked for them.
func (b *actionBuilder) attachPrep() {
	companies := map[string]*Prep{}
	for _, c := range b.v.Companies {
		companies[c.ID] = c.Prepared.On(b.today)
	}
	for kind, items := range b.groups {
		for i := range items {
			it := &items[i]
			if p, ok := b.people[it.PersonID]; ok && it.PersonID != "" {
				it.Prepared, it.Post = p.Prepared.On(b.today), p.Post
				// A mark on a person with a post holds until the comment
				// is logged, which clears the post.
				if p.Post != nil && p.Prepared != nil {
					it.Prepared = p.Prepared
				}
				continue
			}
			if it.PersonID == "" && it.CompanyID != "" {
				it.Prepared = companies[it.CompanyID]
			}
		}
		b.groups[kind] = items
	}
}
