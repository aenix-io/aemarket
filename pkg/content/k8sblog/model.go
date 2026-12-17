// Package k8sblog turns an article into a submission for the Kubernetes
// blogs and checks it against their rules (docs/research/k8s-blog.md,
// section 7, and docs/design/content.md, "Kubernetes blog").
//
// Everything here is pure: the bundle, the checks, the commit message and
// PR text rules, the Slack pitch, the scheduling change and the hold rule
// that keeps the article's other variants back while the submission is
// pending. The Git work and the connector live in internal/content/k8sblog.
package k8sblog

import (
	"fmt"
	"sort"
	"strings"
)

// Blog is which Kubernetes blog the article goes to.
type Blog string

// The blogs. Main is kubernetes.io/blog (kubernetes/website); Contributor is
// kubernetes.dev/blog (kubernetes/contributor-site).
const (
	BlogMain        Blog = "main"
	BlogContributor Blog = "contributor"
)

// Valid reports a known blog.
func (b Blog) Valid() bool { return b == BlogMain || b == BlogContributor }

// Repository is the upstream repository of the blog.
func (b Blog) Repository() string {
	if b == BlogContributor {
		return "kubernetes/contributor-site"
	}
	return "kubernetes/website"
}

// SlackChannel is where the pitch for the blog goes, with its archive URL.
func (b Blog) SlackChannel() (name, url string) {
	if b == BlogContributor {
		return "#sig-contribex-comms", "https://kubernetes.slack.com/archives/C03KT3SUJ20"
	}
	return "#sig-docs-blog", "https://kubernetes.slack.com/archives/CJDHVD54J"
}

// Site is the public origin of the blog.
func (b Blog) Site() string {
	if b == BlogContributor {
		return "https://www.kubernetes.dev"
	}
	return "https://kubernetes.io"
}

// Level is how serious a finding is: an error blocks the submission, a
// warning is shown to the owner, info only tells what the builder changed.
type Level string

// The levels.
const (
	LevelError   Level = "error"
	LevelWarning Level = "warning"
	LevelInfo    Level = "info"
)

// Finding is one result of a check. Rule is the item number of section 7 of
// the research, so the owner can look the rule up; Line is the 1-based line
// of index.md's body when the finding points at one, else 0.
type Finding struct {
	Code    string `json:"code"`
	Rule    int    `json:"rule"`
	Level   Level  `json:"level"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
}

// Blocking reports whether any finding blocks the submission.
func Blocking(fs []Finding) bool {
	for _, f := range fs {
		if f.Level == LevelError {
			return true
		}
	}
	return false
}

// SortFindings orders findings by level (errors first), then line, then code.
func SortFindings(fs []Finding) {
	rank := map[Level]int{LevelError: 0, LevelWarning: 1, LevelInfo: 2}
	sort.SliceStable(fs, func(i, j int) bool {
		if rank[fs[i].Level] != rank[fs[j].Level] {
			return rank[fs[i].Level] < rank[fs[j].Level]
		}
		if fs[i].Line != fs[j].Line {
			return fs[i].Line < fs[j].Line
		}
		return fs[i].Code < fs[j].Code
	})
}

// Author is one author of the post: the name, the GitHub login (optional,
// it turns the name into a link) and the affiliation in brackets.
type Author struct {
	Name        string `json:"name" yaml:"name"`
	GitHub      string `json:"github,omitempty" yaml:"github,omitempty"`
	Affiliation string `json:"affiliation" yaml:"affiliation"`
}

// Line is the author's line of the front matter:
// "[Name](https://github.com/login) (Affiliation)" or "Name (Affiliation)".
func (a Author) Line() string {
	name := strings.TrimSpace(a.Name)
	if login := strings.TrimSpace(a.GitHub); login != "" {
		name = fmt.Sprintf("[%s](https://github.com/%s)", name, login)
	}
	return fmt.Sprintf("%s (%s)", name, strings.TrimSpace(a.Affiliation))
}

// Image is one image the article's text refers to. Name is the path the
// Markdown uses (img/01.png); the bundle stores it by its bare file name.
// Diagram marks a drawing, chart or schema, as opposed to a screenshot or a
// photo: the blog wants those as SVG. Width is in pixels, 0 when unknown.
type Image struct {
	Name        string `json:"name"`
	Alt         string `json:"alt,omitempty"`
	Caption     string `json:"caption,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	Size        int64  `json:"size,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	Diagram     bool   `json:"diagram,omitempty"`
}

// Publication is a place where the article is already out. Text is the
// published text when known (a post in a network), so a short announcement
// that only links to the article can be told from a full copy.
type Publication struct {
	Destination string `json:"destination"`
	URL         string `json:"url,omitempty"`
	Text        string `json:"text,omitempty"`
}

// Input is the article as the Kubernetes blog submission needs it.
type Input struct {
	Blog  Blog   `json:"blog"`
	Title string `json:"title"`
	// Slug is the folder or file name and the last URL segment; empty means
	// "made from the title".
	Slug string `json:"slug,omitempty"`
	// Lang is the language of Body; the blog takes only "en".
	Lang string `json:"lang"`
	// Body is the article's Markdown as the owner writes it. A first "# "
	// line equal to the title is dropped, since the title becomes the H1.
	Body    string   `json:"body"`
	Authors []Author `json:"authors"`
	Images  []Image  `json:"images,omitempty"`
	// Publications are the article's publications in other places.
	Publications []Publication `json:"publications,omitempty"`
	// Year is the year folder, the current year.
	Year int `json:"year"`
	// CanonicalURL is set only for an allowed mirror (rule 20).
	CanonicalURL string `json:"canonical_url,omitempty"`
	// ReleaseMinor is the Kubernetes minor version of a release feature
	// blog (rule 23); 0 for any other post.
	ReleaseMinor int `json:"release_minor,omitempty"`
	// Summary is the paragraph for the PR and the pitch; empty means the
	// first paragraph of the body.
	Summary string `json:"summary,omitempty"`
	// Products are the names of products and companies the author is tied
	// to (Cozystack, Ænix…); mentions of them are shown to the owner.
	Products []string `json:"products,omitempty"`
	// PitchURL is the link to the Slack pitch thread, for the PR body.
	PitchURL string `json:"pitch_url,omitempty"`
	// DraftURL is the shared draft (Google Doc or HackMD) for the pitch.
	DraftURL string `json:"draft_url,omitempty"`
	// Embargoed content goes by email, never as a public PR (rule 44).
	Embargoed bool `json:"embargoed,omitempty"`
}
