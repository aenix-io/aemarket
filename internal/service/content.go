package service

import (
	"bufio"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/content"
	blog "github.com/aenix-io/aemarket/pkg/content/k8sblog"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	"gopkg.in/yaml.v3"
)

// The Content section's articles and Claude tasks (docs/design/content.md):
// the actions REST and MCP share. The rules live in pkg/content.

// contentMu makes each article write one read-check-commit step, so two
// saves that started from the same text never both pass the hash check.
var contentMu sync.Mutex

// MaxImageSize is the largest picture an article takes.
const MaxImageSize = 20 << 20

// ForRef is a person or a company an article is written for, by name.
type ForRef struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// TaskBrief is an article's active task: who has the article.
type TaskBrief struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Status  string `json:"status"`
	TakenBy string `json:"taken_by,omitempty"`
	Session string `json:"session,omitempty"`
	Via     string `json:"via,omitempty"`
	TakenAt string `json:"taken_at,omitempty"`
	At      string `json:"at,omitempty"`
}

// ArticleSummary is an article in the list.
type ArticleSummary struct {
	ID           string                `json:"id"`
	Title        string                `json:"title"`
	Slug         string                `json:"slug,omitempty"`
	Project      string                `json:"project,omitempty"`
	Stage        content.Stage         `json:"stage"`
	SetStage     content.Stage         `json:"set_stage,omitempty"`
	Langs        []string              `json:"langs"`
	Hash         map[string]string     `json:"hash"`
	Local        map[string]string     `json:"local,omitempty"`
	Publications []content.Publication `json:"publications"`
	For          []ForRef              `json:"for"`
	Comments     int                   `json:"comments"`
	OpenComments int                   `json:"open_comments"`
	Task         *TaskBrief            `json:"task,omitempty"`
	HoldUntilK8s *blog.Hold            `json:"hold_until_k8s,omitempty"`
	UpdatedAt    string                `json:"updated_at,omitempty"`
	CreatedAt    string                `json:"created_at,omitempty"`
}

// TextView is one language version in the editor.
type TextView struct {
	Text     string            `json:"text,omitempty"`
	Hash     string            `json:"hash"`
	Findings []content.Finding `json:"findings"`
}

// ArticleView is one article for the editor.
type ArticleView struct {
	ArticleSummary
	Note      string                   `json:"note,omitempty"`
	Canonical string                   `json:"canonical,omitempty"`
	CreatedBy string                   `json:"created_by,omitempty"`
	Images    map[string]content.Image `json:"images"`
	Comments  []content.Comment        `json:"comments"`
	Texts     map[string]TextView      `json:"texts"`
	Tasks     []content.Task           `json:"tasks"`
}

// ArticleFilter narrows the list.
type ArticleFilter struct {
	Stage   string `json:"stage,omitempty" jsonschema:"one stage: idea, draft, review, agent, ready, published"`
	Project string `json:"project,omitempty" jsonschema:"the project folder name, e.g. dream100"`
	For     string `json:"for,omitempty" jsonschema:"a person's or a company's id: only the articles written for them"`
	Q       string `json:"q,omitempty" jsonschema:"a substring of the title or slug"`
}

func (s *Service) article(id string) (content.Article, store.ContentData, error) {
	cd := s.store.Content()
	for _, a := range cd.Articles {
		if a.ID == id {
			return a, cd, nil
		}
	}
	return content.Article{}, cd, NotFound("article", id)
}

// names reads the names of the people and companies articles are for.
type names struct{ people, companies map[string]string }

func (s *Service) contentNames() names {
	d := s.store.Data()
	n := names{people: make(map[string]string, len(d.People)), companies: make(map[string]string, len(d.Companies))}
	for _, p := range d.People {
		n.people[p.ID] = p.Name
	}
	for _, c := range d.Companies {
		n.companies[c.ID] = c.Name
	}
	return n
}

func briefOf(t *content.Task) *TaskBrief {
	if t == nil {
		return nil
	}
	return &TaskBrief{ID: t.ID, Kind: t.Kind, Status: t.Status, TakenBy: t.TakenBy, Session: t.Session, Via: t.Via, TakenAt: t.TakenAt, At: t.CreatedAt}
}

func (s *Service) summary(a content.Article, tasks []content.Task, n names) ArticleSummary {
	out := ArticleSummary{ID: a.ID, Title: a.ShownTitle(), Slug: a.Slug, Project: a.Project, Stage: content.EffectiveStage(a, tasks),
		SetStage: a.Stage, Langs: append([]string{}, a.Langs...), Hash: map[string]string{}, Local: a.Local,
		Publications: append([]content.Publication{}, a.Publications...), For: []ForRef{}, Comments: len(a.Comments),
		Task: briefOf(content.ActiveTask(a.ID, tasks)), HoldUntilK8s: a.HoldUntilK8s, UpdatedAt: a.UpdatedAt, CreatedAt: a.CreatedAt}
	for k, v := range a.Hash {
		out.Hash[k] = v
	}
	for _, c := range a.Comments {
		if c.Status == content.CommentOpen {
			out.OpenComments++
		}
	}
	for _, id := range a.For.People {
		out.For = append(out.For, ForRef{ID: id, Kind: "person", Name: orID(n.people[id], id)})
	}
	for _, id := range a.For.Companies {
		out.For = append(out.For, ForRef{ID: id, Kind: "company", Name: orID(n.companies[id], id)})
	}
	return out
}

func orID(name, id string) string {
	if name == "" {
		return id
	}
	return name
}

// ContentArticles lists the articles, newest change first.
func (s *Service) ContentArticles(f ArticleFilter) ([]ArticleSummary, error) {
	if f.Stage != "" && !content.Stage(f.Stage).Valid() {
		return nil, invalid("unknown stage %q", f.Stage)
	}
	cd := s.store.Content()
	n := s.contentNames()
	q := strings.ToLower(strings.TrimSpace(f.Q))
	out := []ArticleSummary{}
	for _, a := range cd.Articles {
		if f.Project != "" && a.Project != f.Project {
			continue
		}
		if f.For != "" && !slices.Contains(a.For.People, f.For) && !slices.Contains(a.For.Companies, f.For) {
			continue
		}
		sm := s.summary(a, cd.Tasks, n)
		if f.Stage != "" && string(sm.Stage) != f.Stage {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(sm.Title+" "+a.Slug+" "+a.Project), q) {
			continue
		}
		out = append(out, sm)
	}
	return out, nil
}

// ContentArticle is one article with its versions, their findings, the
// comments and the tasks; withText false leaves the texts out.
func (s *Service) ContentArticle(id string, withText bool) (ArticleView, error) {
	a, cd, err := s.article(id)
	if err != nil {
		return ArticleView{}, err
	}
	return s.articleView(a, cd.Tasks, withText), nil
}

func (s *Service) articleView(a content.Article, tasks []content.Task, withText bool) ArticleView {
	v := ArticleView{ArticleSummary: s.summary(a, tasks, s.contentNames()), Note: a.Note, Canonical: a.Canonical, CreatedBy: a.CreatedBy,
		Images: a.Images, Comments: append([]content.Comment{}, a.Comments...), Texts: map[string]TextView{}, Tasks: []content.Task{}}
	if v.Images == nil {
		v.Images = map[string]content.Image{}
	}
	for _, l := range a.Langs {
		tv := TextView{Hash: a.Hash[l], Findings: content.Readiness(l, a.Texts[l], a.Images)}
		if tv.Findings == nil {
			tv.Findings = []content.Finding{}
		}
		if withText {
			tv.Text = a.Texts[l]
		}
		v.Texts[l] = tv
	}
	for i := len(tasks) - 1; i >= 0; i-- {
		if tasks[i].ArticleID == a.ID {
			v.Tasks = append(v.Tasks, tasks[i])
		}
	}
	return v
}

// ArticleInput is a new article.
type ArticleInput struct {
	Title   string      `json:"title,omitempty"`
	Slug    string      `json:"slug,omitempty"`
	Project string      `json:"project,omitempty"`
	Stage   string      `json:"stage,omitempty"`
	Note    string      `json:"note,omitempty"`
	For     content.For `json:"for,omitempty"`
	// Lang and Text start the first language version.
	Lang string `json:"lang,omitempty"`
	Text string `json:"text,omitempty"`
}

func (s *Service) checkFor(f content.For) (content.For, error) {
	f = content.For{People: cleanStrings(f.People), Companies: cleanStrings(f.Companies)}
	if f.Empty() {
		return f, nil
	}
	n := s.contentNames()
	for _, id := range f.People {
		if _, ok := n.people[id]; !ok {
			return f, NotFound("person", id)
		}
	}
	for _, id := range f.Companies {
		if _, ok := n.companies[id]; !ok {
			return f, NotFound("company", id)
		}
	}
	return f, nil
}

func checkStage(st string) (content.Stage, error) {
	if st == "" {
		return "", nil
	}
	if !content.Stage(st).Settable() {
		return "", invalid("the stage %q cannot be set by hand (idea, draft, review, ready); agent follows the tasks and published the publications", st)
	}
	return content.Stage(st), nil
}

// CreateArticle starts an article.
func (s *Service) CreateArticle(actor string, in ArticleInput) (ArticleView, error) {
	contentMu.Lock()
	defer contentMu.Unlock()
	stage, err := checkStage(in.Stage)
	if err != nil {
		return ArticleView{}, err
	}
	f, err := s.checkFor(in.For)
	if err != nil {
		return ArticleView{}, err
	}
	lang := strings.TrimSpace(in.Lang)
	if lang == "" {
		lang = "ru"
	}
	if !content.ValidLang(lang) {
		return ArticleView{}, invalid("%q is not a language code", lang)
	}
	if strings.TrimSpace(in.Title) == "" && strings.TrimSpace(in.Text) == "" {
		return ArticleView{}, invalid("an article needs a title or a text")
	}
	now := s.stamp()
	a := content.Article{ID: newID(s.Now()), Title: trimTo(strings.TrimSpace(in.Title), 300), Project: strings.TrimSpace(in.Project), Stage: stage,
		Note: strings.TrimSpace(in.Note), For: f, CreatedAt: now, CreatedBy: actor, UpdatedAt: now}
	a.Slug = content.SlugOf(strings.TrimSpace(in.Slug))
	if a.Slug == "" {
		a.Slug = content.SlugOf(a.ShownTitle())
	}
	ch := store.ContentChange{Articles: []content.Article{a}}
	text := in.Text
	if text == "" && a.Title != "" {
		text = "# " + a.Title + "\n"
	}
	ch.Texts = []store.TextWrite{{ArticleID: a.ID, Lang: lang, Text: text}}
	if err := s.store.Apply(actor, "add article "+a.ShownTitle(), store.Change{ContentSection: ch}); err != nil {
		return ArticleView{}, err
	}
	return s.ContentArticle(a.ID, true)
}

// ArticlePatch edits an article's fields; nil leaves one as it is.
type ArticlePatch struct {
	Title     *string      `json:"title,omitempty"`
	Slug      *string      `json:"slug,omitempty"`
	Project   *string      `json:"project,omitempty"`
	Stage     *string      `json:"stage,omitempty"`
	Note      *string      `json:"note,omitempty"`
	Canonical *string      `json:"canonical,omitempty"`
	For       *content.For `json:"for,omitempty"`
	// Local sets the mirrored file of a language; "" removes it.
	Local map[string]string `json:"local,omitempty"`
}

// UpdateArticle edits an article.
func (s *Service) UpdateArticle(actor, id string, p ArticlePatch) (ArticleView, error) {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, cd, err := s.article(id)
	if err != nil {
		return ArticleView{}, err
	}
	set := func(dst *string, v *string, n int) {
		if v != nil {
			*dst = trimTo(strings.TrimSpace(*v), n)
		}
	}
	set(&a.Title, p.Title, 300)
	set(&a.Project, p.Project, 200)
	set(&a.Note, p.Note, 4000)
	set(&a.Canonical, p.Canonical, 200)
	if p.Slug != nil {
		a.Slug = content.SlugOf(*p.Slug)
	}
	if p.Stage != nil {
		st, err := checkStage(*p.Stage)
		if err != nil {
			return ArticleView{}, err
		}
		a.Stage = st
	}
	if p.For != nil {
		f, err := s.checkFor(*p.For)
		if err != nil {
			return ArticleView{}, err
		}
		a.For = f
	}
	for lang, file := range p.Local {
		if !content.ValidLang(lang) {
			return ArticleView{}, invalid("%q is not a language code", lang)
		}
		if a.Local == nil {
			a.Local = map[string]string{}
		}
		if file = strings.TrimSpace(file); file == "" {
			delete(a.Local, lang)
		} else {
			a.Local[lang] = file
		}
	}
	a.UpdatedAt = s.stamp()
	if err := s.store.Apply(actor, "edit article "+a.ShownTitle(), store.Change{ContentSection: store.ContentChange{Articles: []content.Article{a}}}); err != nil {
		return ArticleView{}, err
	}
	return s.articleView(s.mustArticle(id, a), cd.Tasks, false), nil
}

// mustArticle is the stored article after a write, else the one written.
func (s *Service) mustArticle(id string, fallback content.Article) content.Article {
	if a, _, err := s.article(id); err == nil {
		return a
	}
	return fallback
}

// DeleteArticle removes an article, its versions and its open tasks.
func (s *Service) DeleteArticle(actor, id string) error {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, cd, err := s.article(id)
	if err != nil {
		return err
	}
	ch := store.ContentChange{DeleteArticles: []string{id}}
	for _, t := range cd.Tasks {
		if t.ArticleID == id && t.Active() {
			t.Status, t.DoneAt, t.Note = content.TaskCancelled, s.stamp(), "the article was deleted"
			ch.Tasks = append(ch.Tasks, t)
		}
	}
	return s.store.Apply(actor, "delete article "+a.ShownTitle(), store.Change{ContentSection: ch})
}

// TextResult is a saved version.
type TextResult struct {
	Hash     string            `json:"hash"`
	Changed  bool              `json:"changed"`
	Stage    content.Stage     `json:"stage"`
	Findings []content.Finding `json:"findings"`
}

// ErrTextChanged refuses a save that did not start from the current text.
func errTextChanged(lang, current string) error {
	return errf(http.StatusConflict, "textChanged", "the %s text changed since this edit started (now %s): read it again and redo the edit there", lang, current)
}

// PutArticleText saves one language version whole. base is the hash the
// edit started from; it must be the current one, or "" for a new version.
func (s *Service) PutArticleText(actor, id, lang, text, base string) (TextResult, error) {
	contentMu.Lock()
	defer contentMu.Unlock()
	if !content.ValidLang(lang) {
		return TextResult{}, invalid("%q is not a language code", lang)
	}
	if len(text) > 2<<20 {
		return TextResult{}, errf(http.StatusRequestEntityTooLarge, "tooLarge", "a text is at most 2 MB")
	}
	a, cd, err := s.article(id)
	if err != nil {
		return TextResult{}, err
	}
	if cur, ok := a.Hash[lang]; ok && a.HasLang(lang) && cur != base {
		if a.Texts[lang] == text {
			return s.textResult(a, cd.Tasks, lang, false), nil
		}
		return TextResult{}, errTextChanged(lang, cur)
	}
	if !a.HasLang(lang) && base != "" {
		return TextResult{}, errf(http.StatusConflict, "textChanged", "the %s text was removed since this edit started", lang)
	}
	if a.HasLang(lang) && a.Texts[lang] == text {
		return s.textResult(a, cd.Tasks, lang, false), nil
	}
	a.UpdatedAt = s.stamp()
	if a.Stage == content.StageIdea && strings.TrimSpace(text) != "" && lang != content.LangOpenNet {
		a.Stage = "" // a written text is no longer an idea
	}
	ch := store.ContentChange{Articles: []content.Article{a}, Texts: []store.TextWrite{{ArticleID: id, Lang: lang, Text: text}}}
	if err := s.store.Apply(actor, "save "+lang+" text of "+a.ShownTitle(), store.Change{ContentSection: ch}); err != nil {
		return TextResult{}, err
	}
	a, cd, _ = s.article(id)
	return s.textResult(a, cd.Tasks, lang, true), nil
}

func (s *Service) textResult(a content.Article, tasks []content.Task, lang string, changed bool) TextResult {
	f := content.Readiness(lang, a.Texts[lang], a.Images)
	if f == nil {
		f = []content.Finding{}
	}
	return TextResult{Hash: a.Hash[lang], Changed: changed, Stage: content.EffectiveStage(a, tasks), Findings: f}
}

// DeleteArticleText removes a language version that is still base.
func (s *Service) DeleteArticleText(actor, id, lang, base string) error {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, _, err := s.article(id)
	if err != nil {
		return err
	}
	if !a.HasLang(lang) {
		return NotFound("text", lang)
	}
	if a.Hash[lang] != base {
		return errTextChanged(lang, a.Hash[lang])
	}
	if len(a.Langs) == 1 {
		return invalid("the only version of an article cannot be removed; delete the article instead")
	}
	a.UpdatedAt = s.stamp()
	ch := store.ContentChange{Articles: []content.Article{a}, Texts: []store.TextWrite{{ArticleID: id, Lang: lang, Delete: true}}}
	return s.store.Apply(actor, "remove the "+lang+" text of "+a.ShownTitle(), store.Change{ContentSection: ch})
}

// CommentInput is a comment on a fragment.
type CommentInput struct {
	Lang   string `json:"lang"`
	Quote  string `json:"quote"`
	Before string `json:"before,omitempty"`
	Text   string `json:"text"`
}

// AddArticleComment adds a comment on a fragment of a version.
func (s *Service) AddArticleComment(actor, id string, in CommentInput) (content.Comment, error) {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, _, err := s.article(id)
	if err != nil {
		return content.Comment{}, err
	}
	if !a.HasLang(in.Lang) {
		return content.Comment{}, invalid("the article has no %q version", in.Lang)
	}
	if strings.TrimSpace(in.Quote) == "" || strings.TrimSpace(in.Text) == "" {
		return content.Comment{}, invalid("a comment needs the fragment it is about and its text")
	}
	before := []rune(in.Before)
	if len(before) > 80 {
		before = before[len(before)-80:]
	}
	c := content.Comment{ID: newID(s.Now()), Lang: in.Lang, Quote: trimTo(in.Quote, 2000), Before: string(before),
		Text: trimTo(strings.TrimSpace(in.Text), 4000), Author: actor, At: s.stamp(), Status: content.CommentOpen}
	a.Comments = append(a.Comments, c)
	a.UpdatedAt = c.At
	return c, s.store.Apply(actor, "comment on "+a.ShownTitle(), store.Change{ContentSection: store.ContentChange{Articles: []content.Article{a}}})
}

// DeleteArticleComment removes a comment.
func (s *Service) DeleteArticleComment(actor, id, cid string) error {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, _, err := s.article(id)
	if err != nil {
		return err
	}
	if _, ok := a.Comment(cid); !ok {
		return NotFound("comment", cid)
	}
	a.Comments = slices.DeleteFunc(a.Comments, func(c content.Comment) bool { return c.ID == cid })
	return s.store.Apply(actor, "delete a comment on "+a.ShownTitle(), store.Change{ContentSection: store.ContentChange{Articles: []content.Article{a}}})
}

// ResolveArticleComments closes comments (all open and sent ones when ids
// is empty) with a note of how they were resolved.
func (s *Service) ResolveArticleComments(actor, id string, ids []string, note string) (int, error) {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, _, err := s.article(id)
	if err != nil {
		return 0, err
	}
	ids = cleanStrings(ids)
	for _, cid := range ids {
		if _, ok := a.Comment(cid); !ok {
			return 0, NotFound("comment", cid)
		}
	}
	var n int
	a.Comments, n = content.Resolve(a.Comments, ids, trimTo(strings.TrimSpace(note), 2000), actor, s.stamp())
	if n == 0 {
		return 0, nil
	}
	return n, s.store.Apply(actor, "resolve comments on "+a.ShownTitle(), store.Change{ContentSection: store.ContentChange{Articles: []content.Article{a}}})
}

// PublicationInput records where an article is out; an empty URL removes
// the destination's publication.
type PublicationInput struct {
	Destination string `json:"destination"`
	URL         string `json:"url"`
	Account     string `json:"account,omitempty"`
}

// SetArticlePublication records or removes a publication by hand.
func (s *Service) SetArticlePublication(actor, id string, in PublicationInput) (ArticleView, error) {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, cd, err := s.article(id)
	if err != nil {
		return ArticleView{}, err
	}
	dest := strings.TrimSpace(in.Destination)
	if dest == "" {
		return ArticleView{}, invalid("a publication names its destination")
	}
	url := strings.TrimSpace(in.URL)
	if url != "" && !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return ArticleView{}, invalid("the address of a publication starts with https://")
	}
	a.Publications = slices.DeleteFunc(a.Publications, func(p content.Publication) bool { return p.Destination == dest })
	if url != "" {
		a.Publications = append(a.Publications, content.Publication{Destination: dest, URL: url, Account: strings.TrimSpace(in.Account), At: s.stamp()})
	}
	a.UpdatedAt = s.stamp()
	if err := s.store.Apply(actor, "record the "+dest+" publication of "+a.ShownTitle(), store.Change{ContentSection: store.ContentChange{Articles: []content.Article{a}}}); err != nil {
		return ArticleView{}, err
	}
	return s.articleView(s.mustArticle(id, a), cd.Tasks, false), nil
}

// ---- tasks ----

// ContentTaskView is a task with its article's name and mirror.
type ContentTaskView struct {
	content.Task
	Title   string            `json:"title"`
	Project string            `json:"project,omitempty"`
	Local   map[string]string `json:"local,omitempty"`
	// Body is the task as one document, as the session reads it.
	Body string `json:"body,omitempty"`
}

func (s *Service) taskView(t content.Task, cd store.ContentData, withBody bool) ContentTaskView {
	v := ContentTaskView{Task: t}
	for _, a := range cd.Articles {
		if a.ID == t.ArticleID {
			v.Title, v.Project, v.Local = a.ShownTitle(), a.Project, a.Local
		}
	}
	if withBody {
		v.Body = t.Text()
	}
	return v
}

// CreateContentTask queues a task for Claude from an editor's button.
func (s *Service) CreateContentTask(actor, id string, in content.TaskInput) (ContentTaskView, error) {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, cd, err := s.article(id)
	if err != nil {
		return ContentTaskView{}, err
	}
	if t := content.ActiveTask(id, cd.Tasks); t != nil {
		// More posts join a variants task Claude has not taken yet.
		if in.Kind == content.TaskVariants {
			if joined, ok := content.AddPosts(*t, in.Posts); ok {
				ch := store.ContentChange{Tasks: []content.Task{joined}}
				if err := s.store.Apply(actor, "add posts to the variants task for "+a.ShownTitle(), store.Change{ContentSection: ch}); err != nil {
					return ContentTaskView{}, err
				}
				return s.taskView(joined, s.store.Content(), true), nil
			}
		}
		who := "is waiting for Claude"
		if t.Status == content.TaskTaken {
			who = "is with " + orID(t.Session, t.TakenBy)
		}
		return ContentTaskView{}, errf(http.StatusConflict, "taskActive", "the previous task on this article (%s) %s; wait for it or cancel it", t.Kind, who)
	}
	tid := newID(s.Now())
	lines, ids, err := content.BuildTask(a, tid, in)
	if err != nil {
		return ContentTaskView{}, invalid("%s", err.Error())
	}
	t := content.Task{ID: tid, ArticleID: id, Kind: in.Kind, To: in.To, Lines: lines, CommentIDs: ids, Status: content.TaskQueued, CreatedBy: actor, CreatedAt: s.stamp()}
	a.Comments = content.MarkSent(a.Comments, ids)
	a.Tasks = append(a.Tasks, tid)
	a.UpdatedAt = t.CreatedAt
	ch := store.ContentChange{Articles: []content.Article{a}, Tasks: []content.Task{t}}
	if err := s.store.Apply(actor, "queue a "+t.Kind+" task for "+a.ShownTitle(), store.Change{ContentSection: ch}); err != nil {
		return ContentTaskView{}, err
	}
	return s.taskView(t, s.store.Content(), true), nil
}

// ContentTasks lists tasks, oldest first: by status ("" for the queued and
// taken ones, "all" for every task) and article.
func (s *Service) ContentTasks(status, articleID string) ([]ContentTaskView, error) {
	if status != "" && status != "all" && !slices.Contains(content.TaskStatuses, status) {
		return nil, invalid("unknown task status %q (%s or all)", status, strings.Join(content.TaskStatuses, ", "))
	}
	cd := s.store.Content()
	out := []ContentTaskView{}
	for _, t := range cd.Tasks {
		switch {
		case articleID != "" && t.ArticleID != articleID:
		case status == "" && !t.Active():
		case status != "" && status != "all" && t.Status != status:
		default:
			out = append(out, s.taskView(t, cd, false))
		}
	}
	return out, nil
}

// ContentTask is one task with its text.
func (s *Service) ContentTask(id string) (ContentTaskView, error) {
	cd := s.store.Content()
	for _, t := range cd.Tasks {
		if t.ID == id {
			return s.taskView(t, cd, true), nil
		}
	}
	return ContentTaskView{}, NotFound("task", id)
}

// moveTask changes a task under the lock: check refuses a move, apply
// changes the task and its article.
func (s *Service) moveTask(actor, id, summary string, apply func(t *content.Task, a *content.Article) error) (ContentTaskView, error) {
	contentMu.Lock()
	defer contentMu.Unlock()
	cd := s.store.Content()
	i := slices.IndexFunc(cd.Tasks, func(t content.Task) bool { return t.ID == id })
	if i < 0 {
		return ContentTaskView{}, NotFound("task", id)
	}
	t := cd.Tasks[i]
	j := slices.IndexFunc(cd.Articles, func(a content.Article) bool { return a.ID == t.ArticleID })
	var a content.Article
	if j >= 0 {
		a = cd.Articles[j]
	}
	before := a.Clone()
	if err := apply(&t, &a); err != nil {
		return ContentTaskView{}, err
	}
	ch := store.ContentChange{Tasks: []content.Task{t}}
	if j >= 0 && !slices.Equal(before.Comments, a.Comments) {
		ch.Articles = []content.Article{a}
	}
	if err := s.store.Apply(actor, summary+" "+t.Kind+" task "+t.ID, store.Change{ContentSection: ch}); err != nil {
		return ContentTaskView{}, err
	}
	return s.taskView(t, s.store.Content(), true), nil
}

// TakeContentTask takes a queued task: the first one to take it wins.
// session names the Claude session or agent, via how it was delivered.
func (s *Service) TakeContentTask(actor, id, session, via string) (ContentTaskView, error) {
	return s.moveTask(actor, id, "take", func(t *content.Task, _ *content.Article) error {
		if t.Status != content.TaskQueued {
			if t.Status == content.TaskTaken {
				return errf(http.StatusConflict, "taskTaken", "the task is already taken by %s", orID(t.Session, t.TakenBy))
			}
			return errf(http.StatusConflict, "taskClosed", "the task is %s", t.Status)
		}
		if via == "" {
			via = "mcp"
		}
		t.Status, t.TakenBy, t.Session, t.Via, t.TakenAt = content.TaskTaken, actor, trimTo(strings.TrimSpace(session), 200), trimTo(via, 40), s.stamp()
		return nil
	})
}

// ReleaseContentTask puts a taken task back in the queue, as when its
// delivery to a session failed.
func (s *Service) ReleaseContentTask(actor, id string) (ContentTaskView, error) {
	return s.moveTask(actor, id, "release", func(t *content.Task, _ *content.Article) error {
		if t.Status != content.TaskTaken {
			return errf(http.StatusConflict, "taskNotTaken", "the task is %s, not taken", t.Status)
		}
		t.Status, t.TakenBy, t.Session, t.Via, t.TakenAt = content.TaskQueued, "", "", "", ""
		return nil
	})
}

// DoneContentTask closes a task with the answer note. Its comments that
// were not resolved are open again, so the owner sees them and can send
// them once more.
func (s *Service) DoneContentTask(actor, id, note string) (ContentTaskView, error) {
	return s.moveTask(actor, id, "finish", func(t *content.Task, a *content.Article) error {
		if !t.Active() {
			return errf(http.StatusConflict, "taskClosed", "the task is already %s", t.Status)
		}
		if t.TakenBy == "" {
			t.TakenBy, t.TakenAt = actor, s.stamp()
		}
		t.Status, t.DoneAt, t.Note = content.TaskDone, s.stamp(), trimTo(strings.TrimSpace(note), 8000)
		if a.ID != "" {
			a.Comments = content.Reopen(a.Comments, t.CommentIDs)
		}
		return nil
	})
}

// CancelContentTask withdraws an active task; the comments it carried are
// open again.
func (s *Service) CancelContentTask(actor, id, note string) (ContentTaskView, error) {
	return s.moveTask(actor, id, "cancel", func(t *content.Task, a *content.Article) error {
		if !t.Active() {
			return errf(http.StatusConflict, "taskClosed", "the task is already %s", t.Status)
		}
		t.Status, t.DoneAt, t.Note = content.TaskCancelled, s.stamp(), trimTo(strings.TrimSpace(note), 2000)
		if a.ID != "" {
			a.Comments = content.Reopen(a.Comments, t.CommentIDs)
		}
		return nil
	})
}

// ---- images ----

// imageTypes are the pictures an article takes.
var imageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml"}

// AddArticleImage stores a picture and names it in the article: under name
// when given (the sync bridge keeps the file's own path), else under the
// next free img/NN.ext.
func (s *Service) AddArticleImage(actor, id, name, alt string, r io.Reader) (string, content.Image, error) {
	if s.Files == nil {
		return "", content.Image{}, ErrFilesNotConfigured
	}
	br := bufio.NewReaderSize(r, 512)
	head, _ := br.Peek(512)
	typ := http.DetectContentType(head)
	if mt, _, err := mime.ParseMediaType(typ); err == nil {
		typ = mt
	}
	if (typ == "text/xml" || typ == "text/plain") && strings.EqualFold(path.Ext(name), ".svg") {
		typ = "image/svg+xml"
	}
	if !slices.Contains(imageTypes, typ) {
		return "", content.Image{}, errf(http.StatusUnsupportedMediaType, "notAnImage", "this file is not a PNG, JPEG, GIF, WebP or SVG picture")
	}
	sha, size, err := s.Files.Put(br, MaxImageSize)
	switch {
	case errors.Is(err, blobstore.ErrTooLarge):
		return "", content.Image{}, errf(http.StatusRequestEntityTooLarge, "tooLarge", "a picture is at most %d MB", MaxImageSize>>20)
	case err != nil:
		return "", content.Image{}, err
	case size == 0:
		return "", content.Image{}, invalid("the picture is empty")
	}
	contentMu.Lock()
	defer contentMu.Unlock()
	a, _, err := s.article(id)
	if err != nil {
		return "", content.Image{}, err
	}
	if name != "" {
		if name = content.CleanImageName(name); name == "" {
			return "", content.Image{}, invalid("a picture's name is a relative path inside the article's folder")
		}
	} else {
		name = content.NextImageName(a.Images, content.ImageExt(typ))
	}
	im := content.Image{SHA256: sha, Size: size, Type: typ, Alt: trimTo(strings.TrimSpace(alt), 1000)}
	if old, ok := a.Images[name]; ok && old.SHA256 == im.SHA256 && (im.Alt == "" || old.Alt == im.Alt) {
		return name, old, nil
	}
	if im.Alt == "" {
		im.Alt = a.Images[name].Alt
	}
	if a.Images == nil {
		a.Images = map[string]content.Image{}
	}
	a.Images[name] = im
	a.UpdatedAt = s.stamp()
	return name, im, s.store.Apply(actor, "add picture "+name+" to "+a.ShownTitle(), store.Change{ContentSection: store.ContentChange{Articles: []content.Article{a}}})
}

// SetArticleImageAlt sets a picture's alt text.
func (s *Service) SetArticleImageAlt(actor, id, name, alt string) (content.Image, error) {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, _, err := s.article(id)
	if err != nil {
		return content.Image{}, err
	}
	im, ok := a.Images[name]
	if !ok {
		return content.Image{}, NotFound("picture", name)
	}
	im.Alt = trimTo(strings.TrimSpace(alt), 1000)
	a.Images[name] = im
	a.UpdatedAt = s.stamp()
	return im, s.store.Apply(actor, "describe picture "+name+" of "+a.ShownTitle(), store.Change{ContentSection: store.ContentChange{Articles: []content.Article{a}}})
}

// OpenArticleImage is a picture's record and bytes; the caller closes them.
func (s *Service) OpenArticleImage(id, name string) (content.Image, *os.File, error) {
	a, _, err := s.article(id)
	if err != nil {
		return content.Image{}, nil, err
	}
	im, ok := a.Images[content.CleanImageName(name)]
	if !ok {
		return im, nil, NotFound("picture", name)
	}
	if s.Files == nil {
		return im, nil, ErrFilesNotConfigured
	}
	f, err := s.Files.Open(im.SHA256)
	if errors.Is(err, blobstore.ErrNotFound) {
		return im, nil, errf(http.StatusNotFound, "fileBytesMissing", "the bytes of %s are not in the file store", name)
	}
	return im, f, err
}

// ---- history ----

// ArticleHistory lists the saves of a version, newest first.
func (s *Service) ArticleHistory(id, lang string, limit int) ([]store.TextVersion, error) {
	if _, _, err := s.article(id); err != nil {
		return nil, err
	}
	if !content.ValidLang(lang) {
		return nil, invalid("%q is not a language code", lang)
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	h, err := s.store.TextHistory(id, lang, limit)
	if h == nil {
		h = []store.TextVersion{}
	}
	return h, err
}

// ArticleVersionText is a version as it was at a commit.
func (s *Service) ArticleVersionText(id, lang, commit string) (string, error) {
	if _, _, err := s.article(id); err != nil {
		return "", err
	}
	text, err := s.store.TextAt(id, lang, commit)
	if err != nil {
		return "", errf(http.StatusNotFound, "versionNotFound", "no %s text of this article at %s", lang, commit)
	}
	return text, nil
}

// ---- import ----

// ImportReport says what an import did per article.
type ImportReport struct {
	Created []string `json:"created"`
	Updated []string `json:"updated"`
	Same    []string `json:"same"`
}

// ImportArticles brings articles in from the owner's project folders. A new
// article is written whole. One on file only gains what it lacks: missing
// versions, pictures, comments, publications, mirror paths and people;
// what was edited in aemarket stays. Running it again changes nothing.
func (s *Service) ImportArticles(actor string, in []content.Article, dryRun bool) (ImportReport, error) {
	contentMu.Lock()
	defer contentMu.Unlock()
	cd := s.store.Content()
	have := map[string]content.Article{}
	for _, a := range cd.Articles {
		have[a.ID] = a
	}
	rep := ImportReport{Created: []string{}, Updated: []string{}, Same: []string{}}
	var ch store.ContentChange
	now := s.stamp()
	for _, x := range in {
		if !content.ValidID(x.ID) {
			return rep, invalid("bad article id %q", x.ID)
		}
		cur, ok := have[x.ID]
		if !ok {
			a := x.Clone()
			a.Texts, a.Hash, a.Langs = nil, nil, nil
			if a.CreatedAt == "" {
				a.CreatedAt = now
			}
			a.CreatedBy, a.UpdatedAt = actor, now
			ch.Articles = append(ch.Articles, a)
			for _, l := range sortedKeys(x.Texts) {
				ch.Texts = append(ch.Texts, store.TextWrite{ArticleID: x.ID, Lang: l, Text: x.Texts[l]})
			}
			rep.Created = append(rep.Created, x.ID)
			have[x.ID] = x
			continue
		}
		a, texts := mergeImport(cur, x)
		if len(texts) == 0 && articleSame(cur, a) {
			rep.Same = append(rep.Same, x.ID)
			continue
		}
		a.UpdatedAt = now
		ch.Articles = append(ch.Articles, a)
		for _, l := range texts {
			ch.Texts = append(ch.Texts, store.TextWrite{ArticleID: x.ID, Lang: l, Text: x.Texts[l]})
		}
		rep.Updated = append(rep.Updated, x.ID)
	}
	if dryRun || len(ch.Articles)+len(ch.Texts) == 0 {
		return rep, nil
	}
	return rep, s.store.Apply(actor, "import articles from the project folders", store.Change{ContentSection: ch})
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// mergeImport adds to cur what x has and cur lacks; it returns the merged
// record and the languages to write.
func mergeImport(cur, x content.Article) (content.Article, []string) {
	a := cur.Clone()
	var texts []string
	for _, l := range sortedKeys(x.Texts) {
		if !a.HasLang(l) {
			texts = append(texts, l)
		}
	}
	fill := func(dst *string, v string) {
		if *dst == "" {
			*dst = v
		}
	}
	fill(&a.Title, x.Title)
	fill(&a.Slug, x.Slug)
	fill(&a.Project, x.Project)
	fill(&a.Note, x.Note)
	fill(&a.Canonical, x.Canonical)
	if a.Stage == "" {
		a.Stage = x.Stage
	}
	for k, v := range x.Images {
		if _, ok := a.Images[k]; !ok {
			if a.Images == nil {
				a.Images = map[string]content.Image{}
			}
			a.Images[k] = v
		}
	}
	for k, v := range x.Local {
		// A path already set stays, unless the import read the version's
		// text from another file and aemarket has none: the file moved.
		if old, ok := a.Local[k]; !ok || (old != v && x.Texts[k] != "" && !cur.HasLang(k)) {
			if a.Local == nil {
				a.Local = map[string]string{}
			}
			a.Local[k] = v
		}
	}
	for _, c := range x.Comments {
		if _, ok := a.Comment(c.ID); !ok {
			a.Comments = append(a.Comments, c)
		}
	}
	for _, p := range x.Publications {
		if !slices.ContainsFunc(a.Publications, func(q content.Publication) bool { return q.Destination == p.Destination }) {
			a.Publications = append(a.Publications, p)
		}
	}
	for _, id := range x.For.People {
		if !slices.Contains(a.For.People, id) {
			a.For.People = append(a.For.People, id)
		}
	}
	for _, id := range x.For.Companies {
		if !slices.Contains(a.For.Companies, id) {
			a.For.Companies = append(a.For.Companies, id)
		}
	}
	return a, texts
}

func articleSame(a, b content.Article) bool {
	a.Texts, b.Texts, a.Hash, b.Hash, a.Langs, b.Langs = nil, nil, nil, nil, nil, nil
	ya, errA := yaml.Marshal(a)
	yb, errB := yaml.Marshal(b)
	return errA == nil && errB == nil && string(ya) == string(yb)
}
