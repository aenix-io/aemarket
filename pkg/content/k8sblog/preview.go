package k8sblog

import (
	"bytes"
	"image"
	_ "image/gif"  // decoders for MeasureImage
	_ "image/jpeg" // decoders for MeasureImage
	_ "image/png"  // decoders for MeasureImage
	"net/http"
	"path"
	"strings"
)

// Preview is everything the composer's Kubernetes blog panel shows, in one
// JSON document: the checks, the bundle (file tree, front matter, body),
// the PR text, the commit message with its checks, the Slack pitch and the
// owner's checklist.
type Preview struct {
	Blog           Blog            `json:"blog"`
	Repository     string          `json:"repository"`
	Branch         string          `json:"branch"`
	IndexPath      string          `json:"index_path"`
	Tree           []string        `json:"tree"`
	FrontMatter    string          `json:"front_matter"`
	Body           string          `json:"body"`
	Findings       []Finding       `json:"findings"`
	Blocked        bool            `json:"blocked"`
	PRTitle        string          `json:"pr_title"`
	PRBody         string          `json:"pr_body"`
	PRFindings     []Finding       `json:"pr_findings"`
	CommitMessage  string          `json:"commit_message"`
	CommitFindings []Finding       `json:"commit_findings"`
	PitchChannel   string          `json:"pitch_channel"`
	PitchURL       string          `json:"pitch_url"`
	Pitch          string          `json:"pitch"`
	Checklist      []ChecklistItem `json:"checklist"`
}

// Branch is the name of the submission branch in the owner's fork.
func Branch(slug string) string { return "blog-" + slug }

// ScheduleBranch is the name of the schedule PR's branch.
func ScheduleBranch(slug string) string { return "schedule-blog-" + slug }

// Submission is the text of the PR the owner approves; empty fields take
// the generated text.
type Submission struct {
	CommitMessage string   `json:"commit_message"`
	PRTitle       string   `json:"pr_title,omitempty"`
	PRBody        string   `json:"pr_body,omitempty"`
	Author        Identity `json:"author"`
	CLAEmail      string   `json:"cla_email,omitempty"`
}

// Resolve fills the PR title and body that the owner left empty.
func (s Submission) Resolve(in Input, b Bundle) Submission {
	if strings.TrimSpace(s.PRTitle) == "" {
		s.PRTitle = PRTitle(b)
	}
	if strings.TrimSpace(s.PRBody) == "" {
		s.PRBody = PRBody(in, b)
	}
	return s
}

// Findings are all the checks of the submission text: commit, identity and PR.
func (s Submission) Findings() []Finding {
	fs := CheckCommitMessage(s.CommitMessage)
	fs = append(fs, CheckIdentity(s.Author, s.CLAEmail)...)
	fs = append(fs, CheckPR(s.PRTitle, s.PRBody)...)
	SortFindings(fs)
	return fs
}

// NewPreview builds the bundle and runs every check for the panel.
func NewPreview(in Input, sub Submission) Preview {
	b := Build(in)
	sub = sub.Resolve(in, b)
	ch, chURL := b.Blog.SlackChannel()
	fs := Check(in, b)
	commit := CheckCommitMessage(sub.CommitMessage)
	commit = append(commit, CheckIdentity(sub.Author, sub.CLAEmail)...)
	SortFindings(commit)
	pr := CheckPR(sub.PRTitle, sub.PRBody)
	return Preview{
		Blog: b.Blog, Repository: b.Blog.Repository(), Branch: Branch(b.Slug), IndexPath: b.IndexPath,
		Tree: b.Tree(), FrontMatter: b.FrontMatter, Body: b.Body, Findings: fs,
		Blocked: Blocking(fs) || Blocking(commit) || Blocking(pr),
		PRTitle: sub.PRTitle, PRBody: sub.PRBody, PRFindings: pr,
		CommitMessage: sub.CommitMessage, CommitFindings: commit,
		PitchChannel: ch, PitchURL: chURL, Pitch: Pitch(in, b),
		Checklist: Checklist(b.Blog),
	}
}

// MeasureImage fills an image's type, size and dimensions from its bytes.
func MeasureImage(img Image, data []byte) Image {
	img.Size = int64(len(data))
	if img.ContentType == "" {
		img.ContentType = http.DetectContentType(data)
		if strings.EqualFold(path.Ext(img.Name), ".svg") {
			img.ContentType = "image/svg+xml"
		}
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		img.Width, img.Height = cfg.Width, cfg.Height
	}
	return img
}
