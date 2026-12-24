package sales

import (
	"math"
	"sort"
	"strings"
)

// NotificationKind is what a notification tells.
type NotificationKind string

// The notification kinds.
const (
	// NotifyReminder: an activity's reminder went off.
	NotifyReminder NotificationKind = "reminder"
	// NotifyNextStep: an open deal's next step is due.
	NotifyNextStep NotificationKind = "next_step"
	// NotifySubmission: a form the user is notified of was submitted.
	NotifySubmission NotificationKind = "submission"
	// NotifyContent: a publication failed, or a connected account of the
	// Content section expires or expired (docs/design/content.md).
	NotifyContent NotificationKind = "content"
	// NotifyDeliverability: campaign sending was held, or a bounce or
	// complaint rate passed its warning level.
	NotifyDeliverability NotificationKind = "deliverability"
	// NotifyPortal: a guest of a portal lost access, or a portal needs an
	// employee's decision.
	NotifyPortal NotificationKind = "portal"
	// NotifySystem: the server's own operations need an admin (a backup
	// failed).
	NotifySystem NotificationKind = "system"
)

// Notification is one entry of a user's bell
// (notifications/<login>/<yyyy>/<mm>/<id>.yaml). The reminders loop writes
// them for activities and next steps, the form engine for submissions.
// Mail marks one that also goes out by mail from the service mailbox;
// MailedAt is when it did, MailError why it did not (yet).
type Notification struct {
	ID           string           `yaml:"-" json:"id"`
	Login        string           `yaml:"login" json:"login"`
	Kind         NotificationKind `yaml:"kind" json:"kind"`
	At           string           `yaml:"at" json:"at"`
	Subject      string           `yaml:"subject" json:"subject"`
	Body         string           `yaml:"body,omitempty" json:"body,omitempty"`
	ActivityID   string           `yaml:"activity_id,omitempty" json:"activity_id,omitempty"`
	DealID       string           `yaml:"deal_id,omitempty" json:"deal_id,omitempty"`
	CompanyID    string           `yaml:"company_id,omitempty" json:"company_id,omitempty"`
	PersonIDs    []string         `yaml:"person_ids,omitempty" json:"person_ids,omitempty"`
	FormID       string           `yaml:"form_id,omitempty" json:"form_id,omitempty"`
	SubmissionID string           `yaml:"submission_id,omitempty" json:"submission_id,omitempty"`
	// VariantID and ContentAccountID: a NotifyContent notification's
	// post or account.
	VariantID        string `yaml:"variant_id,omitempty" json:"variant_id,omitempty"`
	ContentAccountID string `yaml:"content_account_id,omitempty" json:"content_account_id,omitempty"`
	SeenAt           string `yaml:"seen_at,omitempty" json:"seen_at,omitempty"`
	Mail             bool   `yaml:"mail,omitempty" json:"mail,omitempty"`
	// MailOnly is a notification for an address nobody signs in with (a
	// shared mailbox in a form's notify list): Login holds the address, and
	// no bell shows it.
	MailOnly     bool   `yaml:"mail_only,omitempty" json:"mail_only,omitempty"`
	MailedAt     string `yaml:"mailed_at,omitempty" json:"mailed_at,omitempty"`
	MailError    string `yaml:"mail_error,omitempty" json:"mail_error,omitempty"`
	MailAttempts int    `yaml:"mail_attempts,omitempty" json:"mail_attempts,omitempty"`
	// MailSendingAt is when the mail was handed to the mailbox, recorded
	// before it was: one left without MailedAt was interrupted and is not
	// mailed again (it may have gone).
	MailSendingAt string         `yaml:"mail_sending_at,omitempty" json:"mail_sending_at,omitempty"`
	Extra         map[string]any `yaml:",inline" json:"-"`
}

// MailPending reports a notification still to be mailed.
func (n Notification) MailPending(maxAttempts int) bool {
	return n.Mail && n.MailedAt == "" && n.MailSendingAt == "" && n.MailAttempts < maxAttempts
}

// MailInterrupted reports a notification whose mail was being sent when
// the server stopped: it may have gone, so it is not mailed again.
func (n Notification) MailInterrupted() bool {
	return n.Mail && n.MailedAt == "" && n.MailSendingAt != ""
}

// ReviewStats are the scores of a submission's reviews: the count, the
// mean and the population standard deviation, and whether the committee
// is split (two or more reviews a standard deviation of 1 or more apart).
// Average and Stdev are nil without reviews.
type ReviewStats struct {
	Count   int      `json:"count"`
	Average *float64 `json:"average"`
	Stdev   *float64 `json:"stdev"`
	// Median is the middle score (the mean of the two middle ones for an
	// even count), for a program committee that ranks by it.
	Median *float64 `json:"median"`
	Split  bool     `json:"split"`
	// Abstained counts the reviewers who abstained; Count holds scores
	// only.
	Abstained int `json:"abstained"`
}

// SplitStdev is the standard deviation from which reviewers disagree.
const SplitStdev = 1.0

// ReviewStatsOf derives the review statistics, rounded to two decimals. Pure.
func ReviewStatsOf(all []Review) ReviewStats {
	var rs []Review
	abstained := 0
	for _, r := range all {
		if r.Abstain {
			abstained++
		} else {
			rs = append(rs, r)
		}
	}
	st := ReviewStats{Count: len(rs), Abstained: abstained}
	if len(rs) == 0 {
		return st
	}
	sum := 0.0
	for _, r := range rs {
		sum += float64(r.Score)
	}
	mean := sum / float64(len(rs))
	v := 0.0
	for _, r := range rs {
		d := float64(r.Score) - mean
		v += d * d
	}
	sd := math.Sqrt(v / float64(len(rs)))
	round := func(x float64) *float64 { y := math.Round(x*100) / 100; return &y }
	scores := make([]float64, len(rs))
	for i, r := range rs {
		scores[i] = float64(r.Score)
	}
	sort.Float64s(scores)
	med := scores[len(scores)/2]
	if len(scores)%2 == 0 {
		med = (scores[len(scores)/2-1] + scores[len(scores)/2]) / 2
	}
	st.Average, st.Stdev, st.Median = round(mean), round(sd), round(med)
	st.Split = len(rs) >= 2 && sd >= SplitStdev
	return st
}

// BlindReviews is what a reviewer may see of a submission's reviews: their
// own always; the others' and the statistics only once they reviewed
// themselves, so nobody scores under the influence of the rest. Blind is
// true while the others are hidden; Stats then carries the count only.
// Pure.
func BlindReviews(rs []Review, login string) (mine *Review, others []Review, stats ReviewStats, blind bool) {
	others = []Review{}
	for i := range rs {
		if strings.EqualFold(rs[i].By, login) {
			r := rs[i]
			mine = &r
		} else {
			others = append(others, rs[i])
		}
	}
	if mine == nil {
		st := ReviewStatsOf(rs)
		return nil, []Review{}, ReviewStats{Count: st.Count, Abstained: st.Abstained}, true
	}
	sort.SliceStable(others, func(i, j int) bool { return others[i].At < others[j].At })
	return mine, others, ReviewStatsOf(rs), false
}

// UpsertReview puts a reviewer's score: one review per reviewer, a second
// one replaces the first. Pure.
func UpsertReview(rs []Review, r Review) []Review {
	out := make([]Review, 0, len(rs)+1)
	replaced := false
	for _, x := range rs {
		if strings.EqualFold(x.By, r.By) {
			if !replaced {
				out = append(out, r)
				replaced = true
			}
			continue
		}
		out = append(out, x)
	}
	if !replaced {
		out = append(out, r)
	}
	return out
}
