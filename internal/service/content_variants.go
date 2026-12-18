package service

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	content "github.com/aenix-io/aemarket/internal/content"
	"github.com/aenix-io/aemarket/internal/store"
	pub "github.com/aenix-io/aemarket/pkg/content"
)

// VariantView is a variant with what is derived from it for the composer
// and the queue.
type VariantView struct {
	pub.Variant
	// Checks are run now; the stored checks are those of the last save.
	Checks      []pub.Check `json:"checks"`
	AccountName string      `json:"account_name,omitempty"`
	XCostUSD    float64     `json:"x_cost_usd,omitempty"`
	// Stale: the article changed since the variant was written from it.
	Stale bool   `json:"stale,omitempty"`
	Day   string `json:"day,omitempty"`
	// Hash is the hash the approval must name.
	Hash string `json:"hash"`
}

// VariantFilter narrows the variants list.
type VariantFilter struct {
	ArticleID   string `json:"article_id,omitempty"`
	VideoID     string `json:"video_id,omitempty"`
	Destination string `json:"destination,omitempty"`
	AccountID   string `json:"account_id,omitempty"`
	Status      string `json:"status,omitempty"`
	// From and To bound the day (YYYY-MM-DD or RFC 3339), inclusive.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// VariantInput is a variant's editable fields; nil leaves one as it is.
type VariantInput struct {
	ArticleID    *string            `json:"article_id,omitempty"`
	VideoID      *string            `json:"video_id,omitempty"`
	Destination  *string            `json:"destination,omitempty" jsonschema:"one of the destinations: linkedin_page, linkedin_profile, linkedin_article, mastodon, x, facebook_page, youtube, telegram, bluesky, devto, hashnode, medium, habr, reddit, hn, opennet, aenix_blog, cozystack_blog, k8s_blog"`
	AccountID    *string            `json:"account_id,omitempty"`
	Lang         *string            `json:"lang,omitempty"`
	Title        *string            `json:"title,omitempty"`
	Parts        *[]pub.Part        `json:"parts,omitempty" jsonschema:"the text: one part for a single post, several for a thread; each with text and media (sha from an upload, alt text)"`
	Fields       *map[string]string `json:"fields,omitempty" jsonschema:"the destination's own fields (GET /api/content/destinations)"`
	FirstComment *string            `json:"first_comment,omitempty"`
	ScheduledAt  *string            `json:"scheduled_at,omitempty" jsonschema:"RFC 3339; empty: publish when approved"`
	Original     *string            `json:"original,omitempty"`
	SourceHash   *string            `json:"source_hash,omitempty"`
}

func trimPtr(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// apply puts the input on the variant; it reports whether the text the
// approval covers changed.
func (in VariantInput) apply(v *pub.Variant) error {
	if in.ArticleID != nil {
		v.ArticleID = trimPtr(in.ArticleID)
	}
	if in.VideoID != nil {
		v.VideoID = trimPtr(in.VideoID)
	}
	if in.Destination != nil {
		d := pub.Destination(trimPtr(in.Destination))
		if !d.Valid() {
			return invalid("Posts cannot be published to \"%s\".", d)
		}
		v.Destination = d
	}
	if in.AccountID != nil {
		v.AccountID = trimPtr(in.AccountID)
	}
	if in.Lang != nil {
		v.Lang = trimPtr(in.Lang)
	}
	if in.Title != nil {
		v.Title = strings.TrimSpace(*in.Title)
	}
	if in.Parts != nil {
		parts := make([]pub.Part, 0, len(*in.Parts))
		for _, p := range *in.Parts {
			p.Text = strings.TrimRight(p.Text, " \n\t")
			parts = append(parts, p)
		}
		v.Parts = parts
	}
	if in.Fields != nil {
		f := map[string]string{}
		for k, x := range *in.Fields {
			if x = strings.TrimSpace(x); x != "" {
				f[k] = x
			}
		}
		v.Fields = f
	}
	if in.FirstComment != nil {
		v.FirstComment = strings.TrimSpace(*in.FirstComment)
	}
	if in.ScheduledAt != nil {
		at := trimPtr(in.ScheduledAt)
		if at != "" {
			t, err := time.Parse(time.RFC3339, at)
			if err != nil {
				return invalid("The publishing time \"%s\" is not a date and time. Pick it again.", at)
			}
			at = t.UTC().Format(time.RFC3339)
		}
		v.ScheduledAt = at
	}
	if in.Original != nil {
		v.Original = *in.Original
	}
	if in.SourceHash != nil {
		v.SourceHash = trimPtr(in.SourceHash)
	}
	return nil
}

// checkEnv is what the checks of a variant need from the records.
func (s *Service) checkEnv(p store.PublishData, v pub.Variant) pub.CheckEnv {
	env := pub.CheckEnv{Now: s.Now(), Others: p.Variants}
	if a, ok := findAccount(p.Accounts, v.AccountID); ok {
		env.Account = &a
	}
	if v.VideoID != "" {
		if x, ok := findVideo(p.Videos, v.VideoID); ok {
			env.Video = &x
		}
	}
	env.HoldK8s = s.k8sHoldFor(p, v).Blocked
	return env
}

// view derives a variant's view.
func (s *Service) viewVariant(p store.PublishData, v pub.Variant) VariantView {
	out := VariantView{Variant: v, Checks: s.runChecks(p, v), Day: v.Day(s.Location), Hash: v.Hash()}
	if out.Checks == nil {
		out.Checks = []pub.Check{}
	}
	if a, ok := findAccount(p.Accounts, v.AccountID); ok {
		out.AccountName = a.Name
	}
	if v.Destination == pub.DestX {
		out.XCostUSD = pub.XCost(v)
	}
	if v.ArticleID != "" && v.SourceHash != "" && s.Publish.Articles.Text != nil {
		if _, hash, ok := s.Publish.Articles.Text(v.ArticleID, v.Lang); ok && hash != "" && hash != v.SourceHash {
			out.Stale = true
		}
	}
	return out
}

// dayBound reads a filter bound as a day key.
func dayBound(s string, loc *time.Location) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(loc).Format("2006-01-02")
	}
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

// Variants lists the variants, newest day first, with their views.
func (s *Service) Variants(f VariantFilter) []VariantView {
	p := s.store.Publishing()
	from, to := dayBound(f.From, s.Location), dayBound(f.To, s.Location)
	out := []VariantView{}
	for _, v := range p.Variants {
		switch {
		case f.ArticleID != "" && v.ArticleID != f.ArticleID,
			f.VideoID != "" && v.VideoID != f.VideoID,
			f.Destination != "" && string(v.Destination) != f.Destination,
			f.AccountID != "" && v.AccountID != f.AccountID,
			f.Status != "" && string(v.Status) != f.Status:
			continue
		}
		day := v.Day(s.Location)
		if (from != "" && day < from) || (to != "" && day > to) {
			continue
		}
		out = append(out, s.viewVariant(p, v))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Day != out[j].Day {
			return out[i].Day > out[j].Day
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// Variant is one variant's view.
func (s *Service) Variant(id string) (VariantView, error) {
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return VariantView{}, contentNotFound("post", id)
	}
	return s.viewVariant(p, v), nil
}

// newVariant is a fresh draft.
func (s *Service) newVariant(actor string) pub.Variant {
	now := s.Now()
	id := newID(now)
	return pub.Variant{ID: id, Status: pub.StatusDraft, CreatedBy: actor, CreatedAt: now.UTC().Format(time.RFC3339), Fields: map[string]string{}}
}

// derive fills an empty variant from its original: a thread destination
// split by paragraph, any other one part.
func (s *Service) derive(v *pub.Variant) {
	if len(v.Parts) > 0 || strings.TrimSpace(v.Original) == "" {
		return
	}
	s.seed(v)
}

// seed writes a variant's first draft from its original in the
// destination's native format (pub.SeedFor); the fields set by hand stay.
func (s *Service) seed(v *pub.Variant) {
	in := pub.SeedInput{Original: v.Original}
	if v.ArticleID != "" && s.Publish.Articles.Seed != nil {
		in.Link, in.Images = s.Publish.Articles.Seed(v.ArticleID)
	}
	sd := pub.SeedFor(v.Destination, in)
	v.Parts = sd.Parts
	if v.Title == "" {
		v.Title = sd.Title
	}
	if v.FirstComment == "" {
		v.FirstComment = sd.FirstComment
	}
	for k, x := range sd.Fields {
		if v.Fields == nil {
			v.Fields = map[string]string{}
		}
		if strings.TrimSpace(v.Fields[k]) == "" {
			v.Fields[k] = x
		}
	}
}

// validAccount checks that an account fits the variant's destination.
func validAccount(p store.PublishData, v pub.Variant) error {
	if v.AccountID == "" {
		return nil
	}
	a, ok := findAccount(p.Accounts, v.AccountID)
	if !ok {
		return invalid("The account \"%s\" is not connected. Choose another account or connect it in Channels.", v.AccountID)
	}
	if a.Destination != v.Destination {
		return invalid("The account %s publishes to %s, not to %s.", a.Name, a.Destination, v.Destination)
	}
	return nil
}

// defaultAccount picks the only usable account of a destination.
func defaultAccount(p store.PublishData, d pub.Destination, now time.Time) string {
	id := ""
	for _, a := range p.Accounts {
		if a.Destination == d && a.Usable(now) {
			if id != "" {
				return ""
			}
			id = a.ID
		}
	}
	return id
}

// CreateVariant files a new post in draft.
func (s *Service) CreateVariant(actor string, in VariantInput) (VariantView, error) {
	if in.Destination == nil {
		return VariantView{}, invalid("Choose where the post goes.")
	}
	p := s.store.Publishing()
	v := s.newVariant(actor)
	if err := in.apply(&v); err != nil {
		return VariantView{}, err
	}
	if v.AccountID == "" {
		v.AccountID = defaultAccount(p, v.Destination, s.Now())
	}
	if err := validAccount(p, v); err != nil {
		return VariantView{}, err
	}
	s.derive(&v)
	v.IdempotencyKey = pub.NewIdempotencyKey(v.ID, v.Destination)
	v.Checks = s.runChecks(p, v)
	if err := s.store.Apply(actor, fmt.Sprintf("content: draft a %s post", v.Destination), store.Change{Publish: store.PublishChange{Variants: []pub.Variant{v}}}); err != nil {
		return VariantView{}, err
	}
	p.Variants = append(p.Variants, v)
	return s.viewVariant(p, v), nil
}

// BatchTarget is one destination of the publish panel.
type BatchTarget struct {
	Destination string `json:"destination"`
	AccountID   string `json:"account_id,omitempty"`
}

// BatchInput is the publish panel's request: one draft per destination.
type BatchInput struct {
	ArticleID  string        `json:"article_id,omitempty"`
	VideoID    string        `json:"video_id,omitempty"`
	Lang       string        `json:"lang,omitempty"`
	Title      string        `json:"title,omitempty"`
	Original   string        `json:"original,omitempty"`
	SourceHash string        `json:"source_hash,omitempty"`
	Targets    []BatchTarget `json:"targets"`
}

// CreateVariants files one draft per destination in one commit.
func (s *Service) CreateVariants(actor string, in BatchInput) ([]VariantView, error) {
	if len(in.Targets) == 0 {
		return nil, invalid("Choose at least one place to publish to.")
	}
	p := s.store.Publishing()
	if in.ArticleID != "" && in.Original == "" && s.Publish.Articles.Text != nil {
		if text, hash, ok := s.Publish.Articles.Text(in.ArticleID, in.Lang); ok {
			in.Original, in.SourceHash = text, hash
		}
	}
	var vs []pub.Variant
	now := s.Now()
	for i, t := range in.Targets {
		d := pub.Destination(strings.TrimSpace(t.Destination))
		if !d.Valid() {
			return nil, invalid("Posts cannot be published to \"%s\".", t.Destination)
		}
		v := s.newVariant(actor)
		// Ids made in one instant differ by their position.
		v.ID = newID(now.Add(time.Duration(i) * time.Millisecond))
		v.ArticleID, v.VideoID, v.Lang, v.Destination, v.AccountID = in.ArticleID, in.VideoID, in.Lang, d, strings.TrimSpace(t.AccountID)
		v.Title, v.Original, v.SourceHash = strings.TrimSpace(in.Title), in.Original, in.SourceHash
		if v.AccountID == "" {
			v.AccountID = defaultAccount(p, d, now)
		}
		if err := validAccount(p, v); err != nil {
			return nil, err
		}
		s.derive(&v)
		v.IdempotencyKey = pub.NewIdempotencyKey(v.ID, v.Destination)
		vs = append(vs, v)
	}
	for i := range vs {
		vs[i].Checks = s.runChecks(p, vs[i])
	}
	if err := s.store.Apply(actor, fmt.Sprintf("content: draft %d posts", len(vs)), store.Change{Publish: store.PublishChange{Variants: vs}}); err != nil {
		return nil, err
	}
	p.Variants = append(p.Variants, vs...)
	out := make([]VariantView, len(vs))
	for i, v := range vs {
		out[i] = s.viewVariant(p, v)
	}
	return out, nil
}

// saveVariant commits a changed variant with fresh checks and the approval
// in line with its text.
func (s *Service) saveVariant(actor, summary string, p store.PublishData, v pub.Variant) (VariantView, error) {
	v.Settle()
	v.UpdatedBy, v.UpdatedAt = actor, s.stamp()
	v.Checks = s.runChecks(p, v)
	if err := s.store.Apply(actor, summary, store.Change{Publish: store.PublishChange{Variants: []pub.Variant{v}}}); err != nil {
		return VariantView{}, err
	}
	for i := range p.Variants {
		if p.Variants[i].ID == v.ID {
			p.Variants[i] = v
		}
	}
	return s.viewVariant(p, v), nil
}

// UpdateVariant edits a post. Any change of the text the approval covers
// returns an approved post to needs_approval.
func (s *Service) UpdateVariant(actor, id string, in VariantInput) (VariantView, error) {
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return VariantView{}, contentNotFound("post", id)
	}
	if !v.Editable() {
		return VariantView{}, errf(http.StatusConflict, "postLocked", "This post is %s and can no longer be edited.", words(v.Status))
	}
	if in.Destination != nil && pub.Destination(trimPtr(in.Destination)) != v.Destination {
		return VariantView{}, invalid("A post cannot move to another site. Make a new post for %s.", trimPtr(in.Destination))
	}
	before := v.Hash()
	if err := in.apply(&v); err != nil {
		return VariantView{}, err
	}
	if err := validAccount(p, v); err != nil {
		return VariantView{}, err
	}
	if v.Hash() != before && (in.Parts != nil || in.Title != nil || in.FirstComment != nil || in.Fields != nil) {
		v.Edited = true
	}
	if v.Status == pub.StatusFailed && v.Hash() != before {
		// A fixed post goes back for approval.
		v.Status = pub.StatusNeedsApproval
	}
	return s.saveVariant(actor, fmt.Sprintf("content: edit the %s post %s", v.Destination, v.ID), p, v)
}

// DeleteVariant removes a post that is not out.
func (s *Service) DeleteVariant(actor, id string) error {
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return contentNotFound("post", id)
	}
	if v.Status == pub.StatusPublishing || v.Status == pub.StatusPublished {
		return errf(http.StatusConflict, "postLocked", "This post is %s, so it stays on record.", words(v.Status))
	}
	return s.store.Apply(actor, fmt.Sprintf("content: delete the %s post %s", v.Destination, id), store.Change{Publish: store.PublishChange{DeleteVariants: []string{id}}})
}

// SubmitVariant asks for the owner's approval.
func (s *Service) SubmitVariant(actor, id string) (VariantView, error) {
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return VariantView{}, contentNotFound("post", id)
	}
	if v.Status != pub.StatusDraft && v.Status != pub.StatusFailed {
		return VariantView{}, errf(http.StatusConflict, "wrongStatus", "Only a draft or a post that failed can go for approval; this one is %s.", words(v.Status))
	}
	v.Status = pub.StatusNeedsApproval
	return s.saveVariant(actor, "content: ask to approve the post "+id, p, v)
}

// ApproveVariant records the owner's approval of the exact text he saw:
// hash must be the variant's current hash, and no check may block.
func (s *Service) ApproveVariant(actor, id, hash string) (VariantView, error) {
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return VariantView{}, contentNotFound("post", id)
	}
	switch v.Status {
	case pub.StatusDraft, pub.StatusNeedsApproval, pub.StatusFailed, pub.StatusApproved, pub.StatusScheduled:
	default:
		return VariantView{}, errf(http.StatusConflict, "wrongStatus", "This post is %s and cannot be approved.", words(v.Status))
	}
	if hash == "" || hash != v.Hash() {
		return VariantView{}, errf(http.StatusConflict, "hashChanged", "The text has changed since you opened it. Read the post again and approve what you see.")
	}
	if v.AccountID == "" {
		if info, _ := pub.Info(v.Destination); info.Auth != pub.AuthNone {
			return VariantView{}, errf(http.StatusUnprocessableEntity, "noAccount", "Choose the account to publish with before you approve the post.")
		}
	}
	if bad := pub.Blocking(s.runChecks(p, v)); len(bad) > 0 {
		return VariantView{}, errf(http.StatusUnprocessableEntity, "checksFailed", "Fix this first: %s", bad[0].Message)
	}
	v.Approve(actor, s.Now())
	v.Result.Error, v.Result.ErrorCode, v.Result.NextAttemptAt, v.Notified = "", "", "", ""
	if v.Status == pub.StatusFailed {
		v.Status = pub.StatusApproved
	}
	out, err := s.saveVariant(actor, fmt.Sprintf("content: approve the %s post %s", v.Destination, id), p, v)
	if err == nil {
		s.kickPublisher()
	}
	return out, err
}

// UnapproveVariant takes the approval back.
func (s *Service) UnapproveVariant(actor, id string) (VariantView, error) {
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return VariantView{}, contentNotFound("post", id)
	}
	if v.Status != pub.StatusApproved && v.Status != pub.StatusScheduled {
		return VariantView{}, errf(http.StatusConflict, "wrongStatus", "This post is %s, not approved.", words(v.Status))
	}
	v.Revoke()
	return s.saveVariant(actor, "content: take back the approval of "+id, p, v)
}

// ScheduleVariant moves a post in time; the approval stays (the schedule
// is not part of the approved text).
func (s *Service) ScheduleVariant(actor, id, at string) (VariantView, error) {
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return VariantView{}, contentNotFound("post", id)
	}
	if !v.Editable() {
		return VariantView{}, errf(http.StatusConflict, "postLocked", "This post is %s and can no longer be moved.", words(v.Status))
	}
	in := VariantInput{ScheduledAt: &at}
	if err := in.apply(&v); err != nil {
		return VariantView{}, err
	}
	return s.saveVariant(actor, "content: schedule the post "+id, p, v)
}

// RetryVariant sends a failed post again, keeping its idempotency key and
// the steps already done.
func (s *Service) RetryVariant(actor, id string) (VariantView, error) {
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return VariantView{}, contentNotFound("post", id)
	}
	if v.Status != pub.StatusFailed {
		return VariantView{}, errf(http.StatusConflict, "wrongStatus", "Only a post that failed can be tried again; this one is %s.", words(v.Status))
	}
	if !v.Approved() {
		v.Status = pub.StatusNeedsApproval
		return s.saveVariant(actor, "content: back to approval "+id, p, v)
	}
	v.Status = pub.StatusApproved
	v.Result.Attempts, v.Result.NextAttemptAt, v.Result.Error, v.Result.ErrorCode, v.Notified = 0, "", "", "", ""
	out, err := s.saveVariant(actor, "content: retry the post "+id, p, v)
	if err == nil {
		s.kickPublisher()
	}
	return out, err
}

// MarkPublished records that the owner posted a handed-off post by hand,
// with its URL.
func (s *Service) MarkPublished(actor, id, url string) (VariantView, error) {
	url = strings.TrimSpace(url)
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return VariantView{}, invalid("Paste the address of the published post; it starts with https://.")
	}
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return VariantView{}, contentNotFound("post", id)
	}
	switch {
	case v.Status == pub.StatusHandedOff, v.Status == pub.StatusApproved, v.Status == pub.StatusScheduled, v.Status == pub.StatusFailed:
	// A Kubernetes blog PR is open until the editors publish the post;
	// its kubernetes.io address then lifts the article's hold.
	case v.Status == pub.StatusPublished && v.Destination == pub.DestK8sBlog:
	default:
		return VariantView{}, errf(http.StatusConflict, "wrongStatus", "Only a post waiting for you can be marked published; this one is %s.", words(v.Status))
	}
	v.Status = pub.StatusPublished
	v.Result.URL, v.Result.PublishedAt, v.Result.Error = url, s.stamp(), ""
	s.setK8sPublished(&v, url)
	out, err := s.saveVariant(actor, fmt.Sprintf("content: the %s post %s is out", v.Destination, id), p, v)
	if err == nil {
		s.recordPublication(actor, v)
	}
	return out, err
}

// ResetVariant rewrites a post from its original (and from the article's
// current text, when the article changed since).
func (s *Service) ResetVariant(actor, id string) (VariantView, error) {
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return VariantView{}, contentNotFound("post", id)
	}
	if !v.Editable() {
		return VariantView{}, errf(http.StatusConflict, "postLocked", "This post is %s and can no longer be edited.", words(v.Status))
	}
	if v.ArticleID != "" && s.Publish.Articles.Text != nil {
		if text, hash, ok := s.Publish.Articles.Text(v.ArticleID, v.Lang); ok {
			v.Original, v.SourceHash = text, hash
		}
	}
	if strings.TrimSpace(v.Original) == "" {
		return VariantView{}, invalid("This post has no original text to go back to.")
	}
	v.Parts = nil
	s.seed(&v)
	v.Edited = false
	return s.saveVariant(actor, "content: reset the post "+id+" from the original", p, v)
}

// CheckVariant runs the checks of a variant that may not be saved yet.
func (s *Service) CheckVariant(v pub.Variant) VariantView {
	return s.viewVariant(s.store.Publishing(), v)
}

// WriteVariants sends the variants to Claude in one "variants" task, with
// the rules of each destination in the task text.
func (s *Service) WriteVariants(actor, articleID string, ids []string) (string, error) {
	if s.Publish.Articles.VariantsTask == nil {
		return "", errf(http.StatusPreconditionFailed, "tasksOff", "Claude cannot write posts on this server yet. Write them in the editor.")
	}
	p := s.store.Publishing()
	var lines []string
	for _, id := range ids {
		v, ok := findVariant(p.Variants, id)
		if !ok {
			return "", contentNotFound("post", id)
		}
		if v.ArticleID != articleID {
			return "", invalid("The post %s does not belong to the article %s.", id, articleID)
		}
		info, _ := pub.Info(v.Destination)
		acct := ""
		if a, ok := findAccount(p.Accounts, v.AccountID); ok {
			acct = " as " + a.Name
		}
		lines = append(lines, fmt.Sprintf("Write the %s post %s%s in its native format. %s", info.Label, v.ID, acct, pub.TaskRules(v.Destination)))
	}
	if len(lines) == 0 {
		return "", invalid("Choose the posts to write.")
	}
	return s.Publish.Articles.VariantsTask(actor, articleID, ids, lines)
}

// PrepareVariant does the part safe before approval (a Git site's branch).
func (s *Service) PrepareVariant(ctx context.Context, actor, id string) (VariantView, error) {
	reg := s.Publish.Registry
	if reg == nil {
		return VariantView{}, errNoRegistry
	}
	p := s.store.Publishing()
	v, ok := findVariant(p.Variants, id)
	if !ok {
		return VariantView{}, contentNotFound("post", id)
	}
	prep, ok := reg.Preparers[v.Destination]
	if !ok {
		return VariantView{}, invalid("Posts for %s need no preparation before approval.", v.Destination)
	}
	a, ok := findAccount(p.Accounts, v.AccountID)
	if !ok {
		return VariantView{}, errf(http.StatusUnprocessableEntity, "noAccount", "Choose the account to publish with first.")
	}
	cred, err := s.credentials(ctx, a)
	if err != nil {
		return VariantView{}, errf(http.StatusPreconditionFailed, "noCredentials", "%v", err)
	}
	if v.Result.Steps == nil {
		v.Result.Steps = map[string]string{}
	}
	req := content.Request{Account: a, Credentials: cred, Variant: v, Media: s.Publish.Media}
	res, err := prep.Prepare(ctx, req)
	v = req.Variant
	if err != nil {
		v.Result.Error = err.Error()
	} else {
		v.Result.Error = ""
		if res.Handoff != "" {
			v.Result.Handoff = res.Handoff
		}
	}
	out, serr := s.saveVariant(actor, "content: prepare the post "+id, p, v)
	if serr != nil {
		return out, serr
	}
	if err != nil {
		return out, failed(http.StatusBadGateway, "prepareFailed", "The post could not be prepared. Try again; if it keeps failing, tell an administrator.", err)
	}
	return out, nil
}

// recordPublication tells the article where it is out.
func (s *Service) recordPublication(actor string, v pub.Variant) {
	if v.ArticleID == "" || s.Publish.Articles.Published == nil || v.Result.URL == "" {
		return
	}
	_ = s.Publish.Articles.Published(actor, v.ArticleID, ArticlePublication{Destination: v.Destination, AccountID: v.AccountID,
		URL: v.Result.URL, RemoteID: v.Result.RemoteID, At: v.Result.PublishedAt, VariantID: v.ID})
}

// CalendarDay is one day of the calendar.
type CalendarDay struct {
	Day      string        `json:"day"`
	Variants []VariantView `json:"variants"`
}

// CalendarSlot is one posting slot of an account.
type CalendarSlot struct {
	AccountID   string          `json:"account_id"`
	Destination pub.Destination `json:"destination"`
	Weekday     int             `json:"weekday"`
	Time        string          `json:"time"`
}

// Calendar is the posts of a span of days with the posting slots.
type Calendar struct {
	Days  []CalendarDay  `json:"days"`
	Slots []CalendarSlot `json:"slots"`
}

// Calendar lays the variants of [from, to] out by day.
func (s *Service) Calendar(from, to string) (Calendar, error) {
	f, err := time.ParseInLocation("2006-01-02", from, s.Location)
	if err != nil {
		return Calendar{}, invalid("The start date \"%s\" is not a date. Pick it again.", from)
	}
	t, err := time.ParseInLocation("2006-01-02", to, s.Location)
	if err != nil || t.Before(f) {
		return Calendar{}, invalid("The end date \"%s\" must be a date on or after the start date.", to)
	}
	if t.Sub(f) > 62*24*time.Hour {
		return Calendar{}, invalid("The calendar shows at most two months at once.")
	}
	byDay := map[string][]VariantView{}
	for _, v := range s.Variants(VariantFilter{From: from, To: to}) {
		byDay[v.Day] = append(byDay[v.Day], v)
	}
	out := Calendar{Days: []CalendarDay{}, Slots: []CalendarSlot{}}
	for d := f; !d.After(t); d = d.AddDate(0, 0, 1) {
		k := d.Format("2006-01-02")
		vs := byDay[k]
		sort.SliceStable(vs, func(i, j int) bool { return vs[i].ScheduledAt < vs[j].ScheduledAt })
		if vs == nil {
			vs = []VariantView{}
		}
		out.Days = append(out.Days, CalendarDay{Day: k, Variants: vs})
	}
	for _, a := range s.store.Publishing().Accounts {
		for _, sl := range a.Slots {
			out.Slots = append(out.Slots, CalendarSlot{AccountID: a.ID, Destination: a.Destination, Weekday: sl.Weekday, Time: sl.Time})
		}
	}
	return out, nil
}
