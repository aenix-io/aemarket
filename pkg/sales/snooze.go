package sales

import (
	"time"
)

// Snoozing puts a person off for a while: someone who fits by role but posts
// nothing on LinkedIn leaves the day's work without being excluded, and comes
// back by itself on a date, a few a day mixed with the others. Design:
// docs/design/assistant-prep.md, section 5.

// SnoozeReason is why a person was put off.
type SnoozeReason string

// The snooze reasons.
const (
	SnoozeQuietLinkedIn SnoozeReason = "quiet_linkedin"
	SnoozeOther         SnoozeReason = "other"
)

// Valid reports whether r is a known reason.
func (r SnoozeReason) Valid() bool { return r == SnoozeQuietLinkedIn || r == SnoozeOther }

// SnoozeDays are the lengths a person can be snoozed for; the first is the
// default.
var SnoozeDays = []int{14, 30, 60, 90}

// ValidSnoozeDays reports one of SnoozeDays.
func ValidSnoozeDays(n int) bool {
	for _, d := range SnoozeDays {
		if n == d {
			return true
		}
	}
	return false
}

// DefaultSnoozeReturnsPerDay is how many snoozed people come back on one
// day when the settings say nothing.
const DefaultSnoozeReturnsPerDay = 3

// Snooze records that a person is put off until a day: why, who decided and
// when. From Until on the person is back.
type Snooze struct {
	Until  string       `yaml:"until" json:"until"`
	Reason SnoozeReason `yaml:"reason" json:"reason"`
	Note   string       `yaml:"note,omitempty" json:"note,omitempty"`
	By     string       `yaml:"by,omitempty" json:"by,omitempty"`
	At     string       `yaml:"at,omitempty" json:"at,omitempty"`
}

// Active reports a snooze that still holds on a day: its date is after it.
func (z *Snooze) Active(today string) bool {
	return z != nil && z.Until > today
}

// SnoozeUntil is the day a person snoozed with a return asked for on base
// comes back: the first day on or after base on which fewer than perDay
// other people still snoozed (and not excluded) come back. perDay 0 or less
// is no limit. self is the person being snoozed, left out of the count.
// Pure.
func SnoozeUntil(people []Person, self, base string, perDay int) string {
	if perDay <= 0 {
		return base
	}
	day, ok := Day(base)
	if !ok {
		return base
	}
	taken := map[string]int{}
	for _, p := range people {
		if p.ID != self && p.Excluded == nil && p.Snoozed != nil {
			taken[p.Snoozed.Until]++
		}
	}
	for {
		k := day.Format("2006-01-02")
		if taken[k] < perDay {
			return k
		}
		day = day.Add(24 * time.Hour)
	}
}
