// Package content holds the pure rules of the Content section: the
// publication variants, the videos, the connected accounts and the checks
// of every destination. Design: docs/design/content.md; the destinations:
// docs/research/crossposting.md, "What our publisher must support".
package content

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Status is where a variant is in its life.
type Status string

// The variant statuses.
const (
	StatusDraft         Status = "draft"
	StatusNeedsApproval Status = "needs_approval"
	StatusApproved      Status = "approved"
	StatusScheduled     Status = "scheduled"
	StatusPublishing    Status = "publishing"
	StatusPublished     Status = "published"
	StatusFailed        Status = "failed"
	// StatusHandedOff: waiting for the owner to post by hand or to finish
	// in the browser view.
	StatusHandedOff Status = "handed_off"
)

// Valid reports a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusNeedsApproval, StatusApproved, StatusScheduled, StatusPublishing, StatusPublished, StatusFailed, StatusHandedOff:
		return true
	}
	return false
}

// Media is one image, video or document of a part, kept in the blob store.
type Media struct {
	SHA  string `yaml:"sha" json:"sha"`
	Name string `yaml:"name,omitempty" json:"name,omitempty"`
	// Type is the MIME type, e.g. image/png.
	Type string `yaml:"type" json:"type"`
	Size int64  `yaml:"size,omitempty" json:"size,omitempty"`
	Alt  string `yaml:"alt,omitempty" json:"alt,omitempty"`
	// Width and Height in pixels (images and videos), for the crop
	// previews and the pixel limits.
	Width  int `yaml:"width,omitempty" json:"width,omitempty"`
	Height int `yaml:"height,omitempty" json:"height,omitempty"`
	// Duration of a video in seconds.
	Duration float64 `yaml:"duration,omitempty" json:"duration,omitempty"`
	// Pages of a document.
	Pages int `yaml:"pages,omitempty" json:"pages,omitempty"`
	// Focus is the focal point "x,y" in -1..1 (Mastodon).
	Focus string `yaml:"focus,omitempty" json:"focus,omitempty"`
}

// IsImage reports an image.
func (m Media) IsImage() bool { return strings.HasPrefix(m.Type, "image/") }

// IsVideo reports a video.
func (m Media) IsVideo() bool { return strings.HasPrefix(m.Type, "video/") }

// IsGIF reports an animated or still GIF.
func (m Media) IsGIF() bool { return m.Type == "image/gif" }

// Poll is a poll of a part (X, Mastodon, LinkedIn).
type Poll struct {
	Options []string `yaml:"options" json:"options"`
	// Minutes the poll is open.
	Minutes int `yaml:"minutes" json:"minutes"`
}

// Part is one post of a thread, or the whole text of a single post.
type Part struct {
	Text  string  `yaml:"text" json:"text"`
	Media []Media `yaml:"media,omitempty" json:"media,omitempty"`
	Poll  *Poll   `yaml:"poll,omitempty" json:"poll,omitempty"`
}

// Check is the result of one rule of a destination.
type Check struct {
	// Level: error blocks the publication, warning does not.
	Level string `yaml:"level" json:"level"`
	// Code is stable, for tests and the UI.
	Code    string `yaml:"code" json:"code"`
	Message string `yaml:"message" json:"message"`
	// Part is the 1-based part the check is about; 0 is the whole variant.
	Part int `yaml:"part,omitempty" json:"part,omitempty"`
}

// The check levels.
const (
	LevelError   = "error"
	LevelWarning = "warning"
)

// Result is what the publication did: the remote ids and URL, and the
// last attempt.
type Result struct {
	RemoteID    string `yaml:"remote_id,omitempty" json:"remote_id,omitempty"`
	URL         string `yaml:"url,omitempty" json:"url,omitempty"`
	PublishedAt string `yaml:"published_at,omitempty" json:"published_at,omitempty"`
	// Steps are the remote side effects done so far, by step key (a
	// thread part "part:2", an upload "media:<sha>", "comment", "pr"): a
	// retry after a crash resumes from them instead of posting twice.
	Steps map[string]string `yaml:"steps,omitempty" json:"steps,omitempty"`
	// Error of the last attempt, in plain words; ErrorCode the
	// destination's own code, when it gave one.
	Error     string `yaml:"error,omitempty" json:"error,omitempty"`
	ErrorCode string `yaml:"error_code,omitempty" json:"error_code,omitempty"`
	Attempts  int    `yaml:"attempts,omitempty" json:"attempts,omitempty"`
	// NextAttemptAt is when a temporary failure is tried again.
	NextAttemptAt string `yaml:"next_attempt_at,omitempty" json:"next_attempt_at,omitempty"`
	// LastAttemptAt is when the last attempt started.
	LastAttemptAt string `yaml:"last_attempt_at,omitempty" json:"last_attempt_at,omitempty"`
	// Handoff is the prefilled link the owner opens (Reddit, Hacker News)
	// or the browser view where the owner finishes (Habr, OpenNet).
	Handoff string `yaml:"handoff,omitempty" json:"handoff,omitempty"`
	// Screenshots of a browser job, blob SHA-256 by step.
	Screenshots []Screenshot `yaml:"screenshots,omitempty" json:"screenshots,omitempty"`
	// CostUSD is what the publication cost (X).
	CostUSD float64 `yaml:"cost_usd,omitempty" json:"cost_usd,omitempty"`
}

// Screenshot is one step of a browser job.
type Screenshot struct {
	Step string `yaml:"step" json:"step"`
	SHA  string `yaml:"sha" json:"sha"`
	At   string `yaml:"at" json:"at"`
}

// Variant is one post for one destination
// (content/posts/<yyyy>/<mm>/<id>.yaml).
type Variant struct {
	ID string `yaml:"-" json:"id"`
	// ArticleID is optional: a post can stand alone.
	ArticleID string `yaml:"article_id,omitempty" json:"article_id,omitempty"`
	// VideoID: the variant is a video's upload (YouTube) or announces one.
	VideoID     string      `yaml:"video_id,omitempty" json:"video_id,omitempty"`
	Destination Destination `yaml:"destination" json:"destination"`
	AccountID   string      `yaml:"account_id,omitempty" json:"account_id,omitempty"`
	Lang        string      `yaml:"lang,omitempty" json:"lang,omitempty"`
	// Title is the variant's title where the destination has one.
	Title string `yaml:"title,omitempty" json:"title,omitempty"`
	Parts []Part `yaml:"parts" json:"parts"`
	// Fields are the destination's own fields (DestInfo.Fields).
	Fields       map[string]string `yaml:"fields,omitempty" json:"fields,omitempty"`
	FirstComment string            `yaml:"first_comment,omitempty" json:"first_comment,omitempty"`
	Status       Status            `yaml:"status" json:"status"`
	// ScheduledAt is when to publish (RFC 3339); empty: when approved.
	ScheduledAt  string  `yaml:"scheduled_at,omitempty" json:"scheduled_at,omitempty"`
	ApprovedBy   string  `yaml:"approved_by,omitempty" json:"approved_by,omitempty"`
	ApprovedAt   string  `yaml:"approved_at,omitempty" json:"approved_at,omitempty"`
	ApprovedHash string  `yaml:"approved_hash,omitempty" json:"approved_hash,omitempty"`
	Checks       []Check `yaml:"checks,omitempty" json:"checks,omitempty"`
	Result       Result  `yaml:"result,omitempty" json:"result,omitempty"`
	// IdempotencyKey is fixed at creation: the same publish is never done
	// twice, even after a retry or a restart.
	IdempotencyKey string `yaml:"idempotency_key" json:"idempotency_key"`
	// SourceHash is the hash of the article text the variant was written
	// from; Original is that text (the composer's left side).
	SourceHash string `yaml:"source_hash,omitempty" json:"source_hash,omitempty"`
	Original   string `yaml:"original,omitempty" json:"original,omitempty"`
	// Edited: the variant was changed by hand after it was derived, so
	// "reset from the original" asks first.
	Edited    bool   `yaml:"edited,omitempty" json:"edited,omitempty"`
	CreatedBy string `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	CreatedAt string `yaml:"created_at" json:"created_at"`
	UpdatedBy string `yaml:"updated_by,omitempty" json:"updated_by,omitempty"`
	UpdatedAt string `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
	// Notified marks that the owner was told about this failure (the
	// bell), so the loop tells once.
	Notified string         `yaml:"notified,omitempty" json:"notified,omitempty"`
	Extra    map[string]any `yaml:",inline" json:"-"`
}

// Text is the whole text of the variant, parts joined by blank lines.
func (v Variant) Text() string {
	ts := make([]string, len(v.Parts))
	for i, p := range v.Parts {
		ts[i] = p.Text
	}
	return strings.Join(ts, "\n\n")
}

// Field reads a destination field.
func (v Variant) Field(k string) string { return strings.TrimSpace(v.Fields[k]) }

// Hash is the hash of everything the approval covers: the destination, the
// account, the title, the parts with their media and alt text, the fields
// and the first comment. The schedule is not part of it: moving a post in
// the calendar keeps its approval.
func (v Variant) Hash() string {
	keys := make([]string, 0, len(v.Fields))
	for k := range v.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fields := make([][2]string, 0, len(keys))
	for _, k := range keys {
		fields = append(fields, [2]string{k, v.Fields[k]})
	}
	raw, _ := json.Marshal(struct {
		D Destination
		A string
		T string
		P []Part
		F [][2]string
		C string
	}{v.Destination, v.AccountID, v.Title, v.Parts, fields, v.FirstComment})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Approved reports a variant whose approval covers its current text.
func (v Variant) Approved() bool {
	return v.ApprovedHash != "" && v.ApprovedHash == v.Hash()
}

// Approve records the owner's approval of the exact text, at now.
func (v *Variant) Approve(by string, now time.Time) {
	v.ApprovedBy, v.ApprovedAt, v.ApprovedHash = by, now.UTC().Format(time.RFC3339), v.Hash()
	if v.ScheduledAt != "" {
		v.Status = StatusScheduled
	} else {
		v.Status = StatusApproved
	}
}

// Revoke drops the approval: any edit after it returns the variant to
// needs_approval.
func (v *Variant) Revoke() {
	if v.ApprovedHash == "" {
		return
	}
	v.ApprovedBy, v.ApprovedAt, v.ApprovedHash = "", "", ""
	if v.Status == StatusApproved || v.Status == StatusScheduled {
		v.Status = StatusNeedsApproval
	}
}

// Settle puts the status in line with the approval after an edit: an
// approved variant whose text changed needs approval again. It reports
// whether the approval was dropped.
func (v *Variant) Settle() bool {
	if v.ApprovedHash != "" && !v.Approved() {
		v.Revoke()
		return true
	}
	if v.Approved() {
		switch v.Status {
		case StatusApproved, StatusScheduled:
			if v.ScheduledAt != "" {
				v.Status = StatusScheduled
			} else {
				v.Status = StatusApproved
			}
		}
	}
	return false
}

// Editable reports a variant whose text may still change: not while it is
// publishing or after it is out.
func (v Variant) Editable() bool {
	switch v.Status {
	case StatusPublishing, StatusPublished:
		return false
	}
	return true
}

// Due reports an approved variant whose time has come at now, or a failed
// one whose retry is due.
func (v Variant) Due(now time.Time) bool {
	switch v.Status {
	case StatusApproved, StatusScheduled:
	case StatusPublishing:
		// An attempt cut short by a restart resumes.
	default:
		return false
	}
	if !v.Approved() {
		return false
	}
	if v.ScheduledAt != "" {
		at, err := time.Parse(time.RFC3339, v.ScheduledAt)
		if err != nil || at.After(now) {
			return false
		}
	}
	if v.Result.NextAttemptAt != "" {
		at, err := time.Parse(time.RFC3339, v.Result.NextAttemptAt)
		if err == nil && at.After(now) {
			return false
		}
	}
	return true
}

// Blocking reports the error-level checks.
func Blocking(cs []Check) []Check {
	var out []Check
	for _, c := range cs {
		if c.Level == LevelError {
			out = append(out, c)
		}
	}
	return out
}

// NewIdempotencyKey is a variant's key: its id and destination, hashed,
// so it stays the same for the variant's life and differs between
// variants.
func NewIdempotencyKey(id string, d Destination) string {
	sum := sha256.Sum256([]byte("aemarket-content:" + string(d) + ":" + id))
	return hex.EncodeToString(sum[:16])
}

// Day is the day a variant sits on in the queue and the calendar: its
// scheduled time, else its publish time, else its creation, in loc.
func (v Variant) Day(loc *time.Location) string {
	for _, s := range []string{v.ScheduledAt, v.Result.PublishedAt, v.CreatedAt} {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.In(loc).Format("2006-01-02")
		}
	}
	return ""
}

// SplitParagraphs splits a text into thread parts by blank lines, or at a
// line that holds only "---" (the composer's manual split marker).
func SplitParagraphs(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out []string
	var cur []string
	flush := func() {
		s := strings.TrimSpace(strings.Join(cur, "\n"))
		if s != "" {
			out = append(out, s)
		}
		cur = nil
	}
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || t == "---" {
			flush()
			continue
		}
		cur = append(cur, line)
	}
	flush()
	return out
}
