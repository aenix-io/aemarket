package k8sblog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	blog "github.com/aenix-io/aemarket/pkg/content/k8sblog"
)

// The kinds of Kubernetes blog variant: the submission PR, and the small
// second PR that sets the date once the editors agree on it (rule 43).
const (
	KindSubmit   = "submit"
	KindSchedule = "schedule"
)

// Variant is the Kubernetes blog variant as the connector needs it. The
// publisher fills it from its own variant record (see the package README
// note in the report): the article's English text and images as Input, the
// PR text and the owner's commit message as Submission, and the approval.
type Variant struct {
	ID        string `json:"id"`
	ArticleID string `json:"article_id"`
	Kind      string `json:"kind"`
	// Status must be "approved"; ApprovedHash must equal Hash(): the
	// approval is of this exact text.
	Status       string    `json:"status"`
	ApprovedBy   string    `json:"approved_by"`
	ApprovedAt   time.Time `json:"approved_at"`
	ApprovedHash string    `json:"approved_hash"`

	Input      blog.Input      `json:"input"`
	Submission blog.Submission `json:"submission"`

	// For KindSchedule: the agreed time, the original's time for a mirror,
	// and the submission PR's URL for the description.
	Date         time.Time `json:"date,omitempty"`
	OriginalDate time.Time `json:"original_date,omitempty"`
	SubmitPR     string    `json:"submit_pr,omitempty"`
}

// Hash is the hash of everything the owner approves: the kind, the
// article, the PR text, the commit message, the author and the date. The
// article's publications elsewhere are left out: they change as other
// variants go out, and the publish checks them again anyway.
func (v Variant) Hash() string {
	in := v.Input
	in.Publications = nil
	b, _ := json.Marshal(struct {
		Kind       string
		Input      blog.Input
		Submission blog.Submission
		Date       time.Time
		Original   time.Time
		SubmitPR   string
	}{v.Kind, in, v.Submission, v.Date.UTC(), v.OriginalDate.UTC(), v.SubmitPR})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Media gives the bytes of the article's images by their name in the
// article (Image.Name).
type Media interface {
	Open(ctx context.Context, name string) ([]byte, error)
}

// MediaMap is Media held in memory.
type MediaMap map[string][]byte

// Open returns the image's bytes.
func (m MediaMap) Open(_ context.Context, name string) ([]byte, error) {
	b, ok := m[name]
	if !ok {
		return nil, fmt.Errorf("k8sblog: no image %q", name)
	}
	return b, nil
}

// Result statuses: the PR is open, or the branch is pushed and the owner
// opens the PR from the prefilled link.
const (
	StatusPublished = "published"
	StatusHandedOff = "handed_off"
)

// Result is what a publish did.
type Result struct {
	Status   string         `json:"status"`
	Branch   string         `json:"branch"`
	Commit   string         `json:"commit"`
	PRURL    string         `json:"pr_url,omitempty"`
	PRNumber int            `json:"pr_number,omitempty"`
	OpenURL  string         `json:"open_url,omitempty"`
	Findings []blog.Finding `json:"findings,omitempty"`
	// Hold is the article's hold_until_k8s after this step: pending with
	// the PR after the submission. After the schedule PR, CanonicalURL is
	// the post's future address; the publisher sets Hold.PublishedURL to
	// it once that date has passed and the schedule PR is merged.
	Hold         blog.Hold `json:"hold"`
	CanonicalURL string    `json:"canonical_url,omitempty"`
}

// Connector publishes a variant. It is the interface the content
// publisher calls for every destination.
type Connector interface {
	Publish(ctx context.Context, v Variant, m Media) (Result, error)
}

// ErrNotApproved refuses a variant whose exact text the owner has not
// approved.
var ErrNotApproved = errors.New("k8sblog: the variant is not approved in its current text")

// ChecksError carries the blocking findings that stopped a publish.
type ChecksError struct{ Findings []blog.Finding }

func (e *ChecksError) Error() string {
	var msgs []string
	for _, f := range e.Findings {
		if f.Level == blog.LevelError {
			msgs = append(msgs, f.Message)
		}
	}
	return "k8sblog: the submission fails its checks: " + strings.Join(msgs, " ")
}

// Permanent reports an error that a retry will not fix: the publisher
// marks the variant failed instead of retrying.
func Permanent(err error) bool {
	var ce *ChecksError
	var ae *APIError
	switch {
	case errors.Is(err, ErrNotApproved), errors.Is(err, ErrNotFound), errors.As(err, &ce):
		return true
	case errors.As(err, &ae):
		return !ae.Temporary()
	}
	return false
}

// Publisher is the Kubernetes blog connector.
type Publisher struct {
	Repo *Repo
	// GitHub opens the PR and syncs the fork; nil leaves the PR to the
	// owner, with a prefilled link.
	GitHub PullRequests
	// Fork is "<owner>/<repo>" of the fork, e.g. "tym83/website".
	Fork string
	// SyncFork brings the fork's base branch up to upstream first.
	SyncFork bool
	Now      func() time.Time
}

var _ Connector = (*Publisher)(nil)

func (p *Publisher) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Publisher) forkOwner() string {
	owner, _, _ := strings.Cut(p.Fork, "/")
	return owner
}

// Publish pushes the branch and opens the PR of an approved variant: the
// submission, or the schedule change. It refuses anything not approved in
// its current text or failing a blocking check; it never posts to Slack.
func (p *Publisher) Publish(ctx context.Context, v Variant, m Media) (Result, error) {
	if v.Status != "approved" || v.ApprovedBy == "" || v.ApprovedHash != v.Hash() {
		return Result{}, ErrNotApproved
	}
	if p.Repo == nil || p.Fork == "" || !strings.Contains(p.Fork, "/") {
		return Result{}, errors.New("k8sblog: the connector needs the fork repository")
	}
	if p.SyncFork && p.GitHub != nil {
		if err := p.GitHub.SyncFork(ctx, p.Fork, p.Repo.cfg.BaseBranch); err != nil {
			return Result{}, fmt.Errorf("k8sblog: sync the fork: %w", err)
		}
	}
	switch v.Kind {
	case KindSubmit, "":
		return p.submit(ctx, v, m)
	case KindSchedule:
		return p.schedule(ctx, v)
	}
	return Result{}, fmt.Errorf("k8sblog: unknown variant kind %q", v.Kind)
}

// Bundle builds the bundle with the images measured from their bytes, and
// returns its checks and its files' contents. The composer's preview calls
// it too, so that the owner sees the same checks the publish runs.
func Bundle(ctx context.Context, in blog.Input, m Media) (blog.Bundle, []FileContent, error) {
	in.Images = append([]blog.Image(nil), in.Images...)
	data := map[string][]byte{}
	b := blog.Build(in)
	for _, f := range b.Files[1:] {
		bytes, err := m.Open(ctx, f.Source)
		if err != nil {
			return blog.Bundle{}, nil, err
		}
		data[f.Source] = bytes
	}
	for i, img := range in.Images {
		if d, ok := data[img.Name]; ok {
			in.Images[i] = blog.MeasureImage(img, d)
		}
	}
	b = blog.Build(in)
	b.Findings = blog.Check(in, b)
	files := []FileContent{{Path: b.IndexPath, Data: []byte(b.Index())}}
	for _, f := range b.Files[1:] {
		files = append(files, FileContent{Path: f.Path, Data: data[f.Source]})
	}
	return b, files, nil
}

func (p *Publisher) submit(ctx context.Context, v Variant, m Media) (Result, error) {
	b, files, err := Bundle(ctx, v.Input, m)
	if err != nil {
		return Result{}, err
	}
	sub := v.Submission.Resolve(v.Input, b)
	fs := append(append([]blog.Finding(nil), b.Findings...), sub.Findings()...)
	blog.SortFindings(fs)
	if blog.Blocking(fs) {
		return Result{Findings: fs}, &ChecksError{Findings: fs}
	}
	if b.Blog == blog.BlogContributor {
		// On the contributor blog the assigned editor opens the PR, with the
		// author as Co-authored-by; the owner sends the pitch and the draft.
		fs = append(fs, blog.Finding{Code: "contributor_editor_pr", Rule: 16, Level: blog.LevelInfo,
			Message: "On the contributor blog the assigned editor opens the PR; post the pitch and share the draft."})
		return Result{Status: StatusHandedOff, Findings: fs, Hold: blog.Hold{Pending: true, Blog: b.Blog}}, nil
	}
	root := b.Blog.Root(b.Year)
	ch := Change{
		Branch:  blog.Branch(b.Slug),
		Remove:  []string{root + "/" + b.Slug, root + "/" + b.Slug + ".md"},
		Files:   files,
		Message: sub.CommitMessage,
		Author:  sub.Author,
		When:    v.ApprovedAt,
	}
	res, err := p.push(ctx, b.Blog, ch, sub.PRTitle, sub.PRBody)
	res.Findings = fs
	res.Hold = blog.Hold{Pending: true, Blog: b.Blog, PR: res.PRURL}
	return res, err
}

func (p *Publisher) schedule(ctx context.Context, v Variant) (Result, error) {
	b := blog.Build(v.Input)
	date := v.Date.In(blog.Pacific)
	dirs := []string{b.IndexPath, b.Blog.Root(date.Year())}
	if date.Year() != b.Year {
		dirs = append(dirs, b.Blog.Root(b.Year))
	}
	files, err := p.Repo.ReadBase(ctx, dirs...)
	if err != nil {
		return Result{}, err
	}
	index, ok := files[b.IndexPath]
	if !ok {
		return Result{}, fmt.Errorf("%w: %s is not merged yet", ErrNotFound, b.IndexPath)
	}
	var taken []time.Time
	for name, data := range files {
		if name == b.IndexPath || path.Ext(name) != ".md" {
			continue
		}
		if d, ok := blog.PostDate(string(data)); ok {
			taken = append(taken, d)
		}
	}
	sr := blog.Schedule(blog.ScheduleInput{Index: string(index), Date: v.Date, Now: p.now(), Taken: taken, OriginalDate: v.OriginalDate})
	title := v.Submission.PRTitle
	if strings.TrimSpace(title) == "" {
		title = blog.ScheduleTitle(b.Title)
	}
	body := v.Submission.PRBody
	if strings.TrimSpace(body) == "" {
		body = blog.ScheduleBody(b.Title, sr.Date, v.SubmitPR)
	}
	fs := append(slices.Clone(sr.Findings), blog.CheckCommitMessage(v.Submission.CommitMessage)...)
	fs = append(fs, blog.CheckIdentity(v.Submission.Author, v.Submission.CLAEmail)...)
	if n := len([]rune(title)); n == 0 || n > blog.PRTitleMax {
		fs = append(fs, blog.Finding{Code: "pr_title", Rule: 34, Level: blog.LevelError, Message: fmt.Sprintf("The PR title needs 1 to %d characters.", blog.PRTitleMax)})
	}
	blog.SortFindings(fs)
	if blog.Blocking(fs) {
		return Result{Findings: fs}, &ChecksError{Findings: fs}
	}
	ch := Change{
		Branch:  blog.ScheduleBranch(b.Slug),
		Files:   []FileContent{{Path: b.IndexPath, Data: []byte(sr.Index)}},
		Message: v.Submission.CommitMessage,
		Author:  v.Submission.Author,
		When:    v.ApprovedAt,
	}
	res, err := p.push(ctx, b.Blog, ch, title, body)
	res.Findings = fs
	res.CanonicalURL = blog.CanonicalURL(b.Blog, b.Slug, date)
	res.Hold = blog.Hold{Pending: true, Blog: b.Blog, PR: res.PRURL}
	return res, err
}

// push commits, pushes and opens (or finds) the PR, or hands it off.
func (p *Publisher) push(ctx context.Context, bl blog.Blog, ch Change, title, body string) (Result, error) {
	prep, err := p.Repo.Prepare(ctx, ch)
	if err != nil {
		return Result{}, err
	}
	res := Result{Branch: prep.Branch, Commit: prep.Commit}
	if err := p.Repo.Push(ctx, prep.Branch); err != nil {
		return res, err
	}
	upstream := bl.Repository()
	head := p.forkOwner() + ":" + prep.Branch
	if p.GitHub == nil {
		res.Status = StatusHandedOff
		res.OpenURL = CompareURL(upstream, p.Repo.cfg.BaseBranch, p.forkOwner(), prep.Branch, title, body)
		return res, nil
	}
	pr, found, err := p.GitHub.FindPR(ctx, upstream, head)
	if err != nil {
		return res, err
	}
	if !found {
		if pr, err = p.GitHub.OpenPR(ctx, upstream, NewPR{Title: title, Body: body, Head: head, Base: p.Repo.cfg.BaseBranch}); err != nil {
			return res, err
		}
	}
	res.Status, res.PRURL, res.PRNumber = StatusPublished, pr.URL, pr.Number
	return res, nil
}
