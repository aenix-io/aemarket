// Package content holds the rules of the Content section's articles: the
// model of an article, its comments and its Claude tasks, the hashes the
// editor's conflict check compares, the stage rules, the task texts and the
// readiness checks. It is pure: no files, no clock, no network. Design:
// docs/design/content.md.
package content

import (
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/pkg/content/k8sblog"
)

// Stage is where an article is in its work.
type Stage string

// The stages, in the dashboard's order.
const (
	StageIdea      Stage = "idea"
	StageDraft     Stage = "draft"
	StageReview    Stage = "review"
	StageAgent     Stage = "agent"
	StageReady     Stage = "ready"
	StagePublished Stage = "published"
)

// Stages lists the stages in order.
var Stages = []Stage{StageIdea, StageDraft, StageReview, StageAgent, StageReady, StagePublished}

// Valid reports a known stage.
func (s Stage) Valid() bool { return slices.Contains(Stages, s) }

// Settable reports a stage the owner may set by hand: agent follows the
// tasks and published follows the publications.
func (s Stage) Settable() bool {
	return s == StageIdea || s == StageDraft || s == StageReview || s == StageReady
}

// Image is one picture of an article: the name in the Markdown maps to its
// bytes in the blob store.
type Image struct {
	SHA256 string `yaml:"sha256" json:"sha256"`
	Size   int64  `yaml:"size" json:"size"`
	Type   string `yaml:"type,omitempty" json:"type,omitempty"`
	Alt    string `yaml:"alt,omitempty" json:"alt,omitempty"`
}

// For names the people and companies an article is written for, by their
// Dream 100 and CRM ids.
type For struct {
	People    []string `yaml:"people,omitempty" json:"people,omitempty"`
	Companies []string `yaml:"companies,omitempty" json:"companies,omitempty"`
}

// Empty reports an article written for no one in particular.
func (f For) Empty() bool { return len(f.People)+len(f.Companies) == 0 }

// Comment statuses.
const (
	CommentOpen = "open"
	CommentSent = "sent"
	CommentDone = "done"
)

// Comment is a remark on a fragment of one language version.
type Comment struct {
	ID     string `yaml:"id" json:"id"`
	Lang   string `yaml:"lang" json:"lang"`
	Quote  string `yaml:"quote" json:"quote"`
	Before string `yaml:"before,omitempty" json:"before,omitempty"`
	Text   string `yaml:"text" json:"text"`
	Author string `yaml:"author,omitempty" json:"author,omitempty"`
	At     string `yaml:"at,omitempty" json:"at,omitempty"`
	Status string `yaml:"status" json:"status"`
	// Reply is how it was resolved, in the resolver's words.
	Reply      string `yaml:"reply,omitempty" json:"reply,omitempty"`
	ResolvedBy string `yaml:"resolved_by,omitempty" json:"resolved_by,omitempty"`
	ResolvedAt string `yaml:"resolved_at,omitempty" json:"resolved_at,omitempty"`
}

// Publication is one place where the article is out.
type Publication struct {
	Destination string `yaml:"destination" json:"destination"`
	Account     string `yaml:"account,omitempty" json:"account,omitempty"`
	URL         string `yaml:"url,omitempty" json:"url,omitempty"`
	RemoteID    string `yaml:"remote_id,omitempty" json:"remote_id,omitempty"`
	At          string `yaml:"at,omitempty" json:"at,omitempty"`
	VariantID   string `yaml:"variant_id,omitempty" json:"variant_id,omitempty"`
}

// Article is content/articles/<id>/article.yaml; its language versions are
// the files <lang>.md next to it, kept in Texts.
type Article struct {
	ID      string `yaml:"-" json:"id"`
	Title   string `yaml:"title,omitempty" json:"title,omitempty"`
	Slug    string `yaml:"slug,omitempty" json:"slug,omitempty"`
	Project string `yaml:"project,omitempty" json:"project,omitempty"`
	// Stage is the stage set by hand; the shown one is EffectiveStage.
	Stage Stage `yaml:"stage,omitempty" json:"stage,omitempty"`
	// Langs are the language versions on file, in order.
	Langs  []string         `yaml:"langs,omitempty" json:"langs"`
	Images map[string]Image `yaml:"images,omitempty" json:"images,omitempty"`
	// Local maps a language to the file in the owner's project folder that
	// the sync bridge mirrors.
	Local        map[string]string `yaml:"local,omitempty" json:"local,omitempty"`
	For          For               `yaml:"for,omitempty" json:"for"`
	Comments     []Comment         `yaml:"comments,omitempty" json:"comments"`
	Tasks        []string          `yaml:"tasks,omitempty" json:"tasks,omitempty"`
	Publications []Publication     `yaml:"publications,omitempty" json:"publications"`
	// HoldUntilK8s is set while a Kubernetes blog submission is pending:
	// the article's other variants that carry its text wait for it.
	HoldUntilK8s *k8sblog.Hold `yaml:"hold_until_k8s,omitempty" json:"hold_until_k8s,omitempty"`
	// Note is the roadmap line the article came from.
	Note      string            `yaml:"note,omitempty" json:"note,omitempty"`
	Canonical string            `yaml:"canonical,omitempty" json:"canonical,omitempty"`
	CreatedAt string            `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	CreatedBy string            `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	UpdatedAt string            `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
	Hash      map[string]string `yaml:"hash,omitempty" json:"hash,omitempty"`
	Extra     map[string]any    `yaml:",inline" json:"-"`

	// Texts are the language versions' Markdown, read from and written to
	// <lang>.md.
	Texts map[string]string `yaml:"-" json:"-"`
}

// Clone is a deep copy: the store hands copies out.
func (a Article) Clone() Article {
	b := a
	b.Langs = slices.Clone(a.Langs)
	b.Tasks = slices.Clone(a.Tasks)
	b.Comments = slices.Clone(a.Comments)
	b.Publications = slices.Clone(a.Publications)
	b.For = For{People: slices.Clone(a.For.People), Companies: slices.Clone(a.For.Companies)}
	b.Images = cloneMap(a.Images)
	b.Local = cloneMap(a.Local)
	if a.HoldUntilK8s != nil {
		h := *a.HoldUntilK8s
		b.HoldUntilK8s = &h
	}
	b.Hash = cloneMap(a.Hash)
	b.Texts = cloneMap(a.Texts)
	return b
}

func cloneMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return nil
	}
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// HasLang reports a language version on file.
func (a Article) HasLang(lang string) bool { return slices.Contains(a.Langs, lang) }

// SetText puts a language version and its hash, keeping Langs in order.
func (a *Article) SetText(lang, text string) {
	if a.Texts == nil {
		a.Texts = map[string]string{}
	}
	if a.Hash == nil {
		a.Hash = map[string]string{}
	}
	a.Texts[lang] = text
	a.Hash[lang] = Hash(text)
	if !a.HasLang(lang) {
		a.Langs = append(a.Langs, lang)
	}
	SortLangs(a.Langs)
}

// DropText removes a language version.
func (a *Article) DropText(lang string) {
	delete(a.Texts, lang)
	delete(a.Hash, lang)
	a.Langs = slices.DeleteFunc(a.Langs, func(l string) bool { return l == lang })
}

// MainLang is the version the title comes from: Russian, then English, then
// the first on file.
func (a Article) MainLang() string {
	for _, l := range []string{"ru", "en"} {
		if a.HasLang(l) {
			return l
		}
	}
	for _, l := range a.Langs {
		if l != LangOpenNet {
			return l
		}
	}
	return ""
}

// ShownTitle is the title, else the first line of the main text.
func (a Article) ShownTitle() string {
	if strings.TrimSpace(a.Title) != "" {
		return a.Title
	}
	if t := TitleOf(a.Texts[a.MainLang()]); t != "" {
		return t
	}
	return "Untitled"
}

// Comment finds a comment by id.
func (a Article) Comment(id string) (Comment, bool) {
	for _, c := range a.Comments {
		if c.ID == id {
			return c, true
		}
	}
	return Comment{}, false
}

// OpenComments are the comments not yet sent to Claude.
func (a Article) OpenComments() []Comment {
	var out []Comment
	for _, c := range a.Comments {
		if c.Status == CommentOpen {
			out = append(out, c)
		}
	}
	return out
}

// LangOpenNet is the OpenNet news item kept as a language version: it is
// written from the article for OpenNet's own form.
const LangOpenNet = "opennet"

var langRe = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8})?$`)

// ValidLang reports a language code ("ru", "en", "pt-br") or opennet.
func ValidLang(lang string) bool { return lang == LangOpenNet || langRe.MatchString(lang) }

// SortLangs orders languages: ru, en, the others by code, opennet last.
func SortLangs(langs []string) {
	rank := func(l string) int {
		switch l {
		case "ru":
			return 0
		case "en":
			return 1
		case LangOpenNet:
			return 3
		}
		return 2
	}
	sort.SliceStable(langs, func(i, j int) bool {
		ri, rj := rank(langs[i]), rank(langs[j])
		if ri != rj {
			return ri < rj
		}
		return langs[i] < langs[j]
	})
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// ValidID reports an id safe for a path.
func ValidID(id string) bool { return idRe.MatchString(id) }

// Task kinds; the dashboard's kinds plus the publisher's.
const (
	TaskComments  = "comments"
	TaskTranslate = "translate"
	TaskDraft     = "draft"
	TaskOpenNet   = "opennet"
	TaskAnnounce  = "announce"
	TaskVariants  = "variants"
	TaskVideoMeta = "video_meta"
	// TaskSyncLocal copies the versions kept only in the owner's files
	// into aemarket, finding a file whose project folder moved.
	TaskSyncLocal = "sync_local"
)

// TaskKinds lists the kinds.
var TaskKinds = []string{TaskComments, TaskTranslate, TaskDraft, TaskOpenNet, TaskAnnounce, TaskVariants, TaskVideoMeta, TaskSyncLocal}

// Task statuses.
const (
	TaskQueued    = "queued"
	TaskTaken     = "taken"
	TaskDone      = "done"
	TaskCancelled = "cancelled"
)

// TaskStatuses lists the statuses.
var TaskStatuses = []string{TaskQueued, TaskTaken, TaskDone, TaskCancelled}

// Task is content/tasks/<id>.yaml: one job for the owner's Claude.
type Task struct {
	ID        string `yaml:"-" json:"id"`
	ArticleID string `yaml:"article_id,omitempty" json:"article_id,omitempty"`
	Kind      string `yaml:"kind" json:"kind"`
	// To is the target language of a translation.
	To string `yaml:"to,omitempty" json:"to,omitempty"`
	// Lines is what to do, in the owner's words or built from the
	// comments: the text the session reads.
	Lines      []string `yaml:"lines" json:"lines"`
	CommentIDs []string `yaml:"comment_ids,omitempty" json:"comment_ids,omitempty"`
	Status     string   `yaml:"status" json:"status"`
	CreatedBy  string   `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	CreatedAt  string   `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	// TakenBy is the login that took it; Session the Claude session or
	// agent that works on it; Via how it was delivered (mcp, dashboard).
	TakenBy string `yaml:"taken_by,omitempty" json:"taken_by,omitempty"`
	Session string `yaml:"session,omitempty" json:"session,omitempty"`
	Via     string `yaml:"via,omitempty" json:"via,omitempty"`
	TakenAt string `yaml:"taken_at,omitempty" json:"taken_at,omitempty"`
	DoneAt  string `yaml:"done_at,omitempty" json:"done_at,omitempty"`
	// Note is the answer: what was done, or why it was cancelled.
	Note  string         `yaml:"note,omitempty" json:"note,omitempty"`
	Extra map[string]any `yaml:",inline" json:"-"`
}

// Active reports a task that is queued or being worked on.
func (t Task) Active() bool { return t.Status == TaskQueued || t.Status == TaskTaken }

// Text is the task as one Markdown document.
func (t Task) Text() string { return strings.Join(t.Lines, "\n") + "\n" }
