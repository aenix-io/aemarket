package store

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/content"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The Content section's articles and Claude tasks
// (docs/design/content.md, "Model"):
//
//	content/articles/<id>/article.yaml
//	content/articles/<id>/<lang>.md
//	content/tasks/<id>.yaml
//
// The older content pieces stay at content/<id>.yaml.
const (
	articlesDir     = contentDir + "/articles"
	contentTasksDir = contentDir + "/tasks"
	articleFile     = "article.yaml"
)

func articleDir(id string) string            { return articlesDir + "/" + id }
func articlePath(id string) string           { return articleDir(id) + "/" + articleFile }
func articleTextPath(id, lang string) string { return articleDir(id) + "/" + lang + ".md" }
func contentTaskPath(id string) string       { return contentTasksDir + "/" + id + ".yaml" }
func isContentPath(name string) bool {
	return strings.HasPrefix(name, articlesDir+"/") || strings.HasPrefix(name, contentTasksDir+"/")
}
func contentTextFile(name string) (string, bool) {
	rest, ok := strings.CutPrefix(name, articlesDir+"/")
	if !ok || !strings.HasSuffix(rest, ".md") {
		return "", false
	}
	return rest, strings.Count(rest, "/") == 1
}

// ContentData is the Content section's records.
type ContentData struct {
	Articles []content.Article
	Tasks    []content.Task
}

func (c ContentData) clone() ContentData {
	out := ContentData{Articles: make([]content.Article, len(c.Articles)), Tasks: make([]content.Task, len(c.Tasks))}
	for i, a := range c.Articles {
		out.Articles[i] = a.Clone()
	}
	for i, t := range c.Tasks {
		t.Lines = append([]string(nil), t.Lines...)
		t.CommentIDs = append([]string(nil), t.CommentIDs...)
		out.Tasks[i] = t
	}
	return out
}

// TextWrite puts or removes one language version of an article.
type TextWrite struct {
	ArticleID string
	Lang      string
	Text      string
	Delete    bool
}

// ContentChange is the Content section's part of a write.
type ContentChange struct {
	// Articles are the records (article.yaml); their texts are written
	// only through Texts.
	Articles       []content.Article
	Texts          []TextWrite
	Tasks          []content.Task
	DeleteArticles []string
}

func (c ContentChange) empty() bool {
	return len(c.Articles)+len(c.Texts)+len(c.Tasks)+len(c.DeleteArticles) == 0
}

// contentLoader gathers the records while the tree is read: the texts may
// come before or after their article.
type contentLoader struct {
	articles map[string]*content.Article
	texts    map[string]map[string]string
	tasks    []content.Task
}

// loadContent decodes one Content file; handled is false for a path outside
// the layout.
func (l *contentLoader) load(name string, raw []byte) (bool, error) {
	if !isContentPath(name) {
		return false, nil
	}
	if l.articles == nil {
		l.articles, l.texts = map[string]*content.Article{}, map[string]map[string]string{}
	}
	if rest, ok := contentTextFile(name); ok {
		id, file, _ := strings.Cut(rest, "/")
		lang := strings.TrimSuffix(file, ".md")
		if !content.ValidID(id) || !content.ValidLang(lang) {
			return true, fmt.Errorf("not an article text path")
		}
		if l.texts[id] == nil {
			l.texts[id] = map[string]string{}
		}
		l.texts[id][lang] = string(raw)
		return true, nil
	}
	if rest, ok := strings.CutPrefix(name, articlesDir+"/"); ok {
		id, file, _ := strings.Cut(rest, "/")
		if file != articleFile {
			return true, nil // an unknown file next to an article is left alone
		}
		var a content.Article
		if err := yaml.Unmarshal(raw, &a); err != nil {
			return true, err
		}
		a.ID = id
		l.articles[id] = &a
		return true, nil
	}
	if !strings.HasSuffix(name, ".yaml") {
		return true, nil
	}
	var t content.Task
	if err := yaml.Unmarshal(raw, &t); err != nil {
		return true, err
	}
	t.ID = strings.TrimSuffix(strings.TrimPrefix(name, contentTasksDir+"/"), ".yaml")
	l.tasks = append(l.tasks, t)
	return true, nil
}

// finish joins the texts to their articles and orders everything.
func (l *contentLoader) finish() ContentData {
	var out ContentData
	for id, a := range l.articles {
		a.Texts = map[string]string{}
		a.Hash = map[string]string{}
		var langs []string
		for lang, text := range l.texts[id] {
			a.Texts[lang] = text
			a.Hash[lang] = content.Hash(text)
			langs = append(langs, lang)
		}
		content.SortLangs(langs)
		a.Langs = langs
		out.Articles = append(out.Articles, *a)
	}
	sortArticles(out.Articles)
	out.Tasks = l.tasks
	sortTasks(out.Tasks)
	return out
}

func sortArticles(as []content.Article) {
	sort.Slice(as, func(i, j int) bool {
		if as[i].UpdatedAt != as[j].UpdatedAt {
			return as[i].UpdatedAt > as[j].UpdatedAt
		}
		return as[i].ID < as[j].ID
	})
}

func sortTasks(ts []content.Task) {
	sort.Slice(ts, func(i, j int) bool {
		if ts[i].CreatedAt != ts[j].CreatedAt {
			return ts[i].CreatedAt < ts[j].CreatedAt
		}
		return ts[i].ID < ts[j].ID
	})
}

// Content is a copy of the Content section's records.
func (s *Store) Content() ContentData {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.content.clone()
}

// marshalRecord writes a record as YAML that reads back. Comments quote
// fragments of texts, and yaml.v3 writes a multi-line string that starts
// with a space as a block scalar it cannot read again ("|4+" with the
// wrong indent). Such strings are swapped for plain tokens while the
// record is encoded, then put back double-quoted. A record that still does
// not read back is refused rather than committed.
func marshalRecord(v any) ([]byte, error) {
	swapped := map[string]string{}
	tmp := swapAwkward(reflect.ValueOf(v), swapped)
	var n yaml.Node
	if err := n.Encode(tmp.Interface()); err != nil {
		return nil, err
	}
	unswap(&n, swapped)
	data, err := yaml.Marshal(&n)
	if err != nil {
		return nil, err
	}
	var back any
	if err := yaml.Unmarshal(data, &back); err != nil {
		return nil, fmt.Errorf("content: the record does not read back: %w", err)
	}
	return data, nil
}

func awkward(s string) bool {
	if !strings.ContainsAny(s, "\n\r") {
		return false
	}
	first, last := s[0], s[len(s)-1]
	return first == ' ' || first == '\t' || first == '\n' || first == '\r' || last == ' ' || last == '\t' || strings.Contains(s, "\r")
}

// swapAwkward is a copy of v with each awkward string replaced by a token
// recorded in swapped.
func swapAwkward(v reflect.Value, swapped map[string]string) reflect.Value {
	switch v.Kind() {
	case reflect.String:
		if !awkward(v.String()) {
			return v
		}
		tok := fmt.Sprintf("aemarket-swapped-%d-%x", len(swapped), sha256.Sum256([]byte(v.String())))
		swapped[tok] = v.String()
		out := reflect.New(v.Type()).Elem()
		out.SetString(tok)
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		for i := range v.NumField() {
			if out.Field(i).CanSet() {
				out.Field(i).Set(swapAwkward(v.Field(i), swapped))
			}
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(swapAwkward(v.Index(i), swapped))
		}
		return out
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		for it := v.MapRange(); it.Next(); {
			out.SetMapIndex(it.Key(), swapAwkward(it.Value(), swapped))
		}
		return out
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		out := reflect.New(v.Type()).Elem()
		out.Set(swapAwkward(v.Elem(), swapped))
		return out
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		out := reflect.New(v.Type().Elem())
		out.Elem().Set(swapAwkward(v.Elem(), swapped))
		return out
	}
	return v
}

func unswap(n *yaml.Node, swapped map[string]string) {
	if n.Kind == yaml.ScalarNode {
		if s, ok := swapped[n.Value]; ok {
			n.Value, n.Style = s, yaml.DoubleQuotedStyle
		}
	}
	for _, c := range n.Content {
		unswap(c, swapped)
	}
}

// writesContent are the files of a Content change. An article's record is
// written without its texts; Langs and Hash follow the files.
func (s *Store) writesContent(c ContentChange) ([]gitstore.FileWrite, error) {
	var writes []gitstore.FileWrite
	for _, a := range c.Articles {
		if !content.ValidID(a.ID) {
			return nil, fmt.Errorf("content: bad article id %q", a.ID)
		}
		rec := a
		rec.Langs, rec.Hash, rec.Texts = nil, nil, nil
		data, err := marshalRecord(rec)
		if err != nil {
			return nil, err
		}
		writes = append(writes, gitstore.FileWrite{Path: articlePath(a.ID), Data: data})
	}
	for _, t := range c.Texts {
		if !content.ValidID(t.ArticleID) || !content.ValidLang(t.Lang) {
			return nil, fmt.Errorf("content: bad text %q/%q", t.ArticleID, t.Lang)
		}
		w := gitstore.FileWrite{Path: articleTextPath(t.ArticleID, t.Lang)}
		if !t.Delete {
			w.Data = []byte(t.Text)
			if len(w.Data) == 0 {
				// git keeps an empty file; the version stays on file
				w.Data = []byte{}
			}
		}
		writes = append(writes, w)
	}
	for _, t := range c.Tasks {
		if !content.ValidID(t.ID) {
			return nil, fmt.Errorf("content: bad task id %q", t.ID)
		}
		data, err := marshalRecord(t)
		if err != nil {
			return nil, err
		}
		writes = append(writes, gitstore.FileWrite{Path: contentTaskPath(t.ID), Data: data})
	}
	for _, id := range c.DeleteArticles {
		writes = append(writes, gitstore.FileWrite{Path: articlePath(id)})
		for _, a := range s.content.Articles {
			if a.ID == id {
				for _, lang := range a.Langs {
					writes = append(writes, gitstore.FileWrite{Path: articleTextPath(id, lang)})
				}
			}
		}
	}
	return writes, nil
}

// applyContent mirrors a committed Content change in the cache.
func (s *Store) applyContent(c ContentChange) {
	d := &s.content
	byID := map[string]int{}
	for i, a := range d.Articles {
		byID[a.ID] = i
	}
	for _, a := range c.Articles {
		a = a.Clone()
		if i, ok := byID[a.ID]; ok {
			a.Texts, a.Hash, a.Langs = d.Articles[i].Texts, d.Articles[i].Hash, d.Articles[i].Langs
			d.Articles[i] = a
			continue
		}
		a.Texts, a.Hash, a.Langs = map[string]string{}, map[string]string{}, nil
		byID[a.ID] = len(d.Articles)
		d.Articles = append(d.Articles, a)
	}
	for _, t := range c.Texts {
		i, ok := byID[t.ArticleID]
		if !ok {
			byID[t.ArticleID] = len(d.Articles)
			d.Articles = append(d.Articles, content.Article{ID: t.ArticleID, Texts: map[string]string{}, Hash: map[string]string{}})
			i = byID[t.ArticleID]
		}
		if t.Delete {
			d.Articles[i].DropText(t.Lang)
		} else {
			d.Articles[i].SetText(t.Lang, t.Text)
		}
	}
	if len(c.DeleteArticles) > 0 {
		gone := map[string]bool{}
		for _, id := range c.DeleteArticles {
			gone[id] = true
		}
		kept := d.Articles[:0]
		for _, a := range d.Articles {
			if !gone[a.ID] {
				kept = append(kept, a)
			}
		}
		d.Articles = kept
	}
	sortArticles(d.Articles)
	d.Tasks = upsert(d.Tasks, c.Tasks, func(t content.Task) string { return t.ID }, nil)
	sortTasks(d.Tasks)
}

// TextVersion is one commit that changed a language version.
type TextVersion struct {
	Commit  string `json:"commit"`
	At      string `json:"at"`
	Actor   string `json:"actor"`
	Summary string `json:"summary"`
	Hash    string `json:"hash"`
	// Deleted marks the commit that removed the version.
	Deleted bool `json:"deleted,omitempty"`
}

// maxHistoryWalk bounds how many commits a text's history reads back.
const maxHistoryWalk = 20000

// TextHistory lists the commits that changed an article's language
// version, newest first, at most limit.
func (s *Store) TextHistory(id, lang string, limit int) ([]TextVersion, error) {
	if !content.ValidID(id) || !content.ValidLang(lang) {
		return nil, errors.New("content: bad article or language")
	}
	p := articleTextPath(id, lang)
	s.writeMu.Lock()
	head := s.repo.Head()
	s.writeMu.Unlock()
	var out []TextVersion
	var prev *TextVersion // the newer commit, whose blob differs from its parent's
	var prevBlob plumbing.Hash
	walked := 0
	err := s.reindexed("history", func() error {
		out, prev, prevBlob, walked = nil, nil, plumbing.ZeroHash, 0
		return s.repo.Walk(head, func(c *object.Commit) (bool, error) {
			walked++
			blob, err := blobAt(c, p)
			if err != nil {
				return false, err
			}
			if prev != nil && blob != prevBlob {
				out = append(out, *prev)
				if len(out) >= limit {
					return false, nil
				}
			}
			v := versionOf(c)
			if blob.IsZero() {
				v.Deleted = true
			} else {
				v.Hash = blob.String()
			}
			prev, prevBlob = &v, blob
			return walked < maxHistoryWalk, nil
		})
	})
	if err != nil {
		return nil, err
	}
	// the oldest commit walked created the version when it holds it
	if prev != nil && !prevBlob.IsZero() && len(out) < limit && walked < maxHistoryWalk {
		out = append(out, *prev)
	}
	// the hashes shown are the editor's, of the text, not git's
	for i := range out {
		if out[i].Deleted {
			continue
		}
		text, err := s.TextAt(id, lang, out[i].Commit)
		if err != nil {
			return nil, err
		}
		out[i].Hash = content.Hash(text)
	}
	return out, nil
}

func versionOf(c *object.Commit) TextVersion {
	summary := strings.SplitN(c.Message, "\n", 2)[0]
	actor := c.Author.Name
	for _, l := range strings.Split(c.Message, "\n") {
		if a, ok := strings.CutPrefix(l, "Aeman-Actor: "); ok {
			actor = a
		}
	}
	return TextVersion{Commit: c.Hash.String(), At: c.Author.When.UTC().Format(time.RFC3339), Actor: actor, Summary: summary}
}

// blobAt is the blob of a path in a commit's tree, zero when absent.
func blobAt(c *object.Commit, p string) (plumbing.Hash, error) {
	tree, err := c.Tree()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	e, err := tree.FindEntry(p)
	if errors.Is(err, object.ErrEntryNotFound) || errors.Is(err, object.ErrDirectoryNotFound) {
		return plumbing.ZeroHash, nil
	}
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return e.Hash, nil
}

// TextAt is a language version as it was at a commit.
func (s *Store) TextAt(id, lang, commit string) (string, error) {
	if !content.ValidID(id) || !content.ValidLang(lang) || !plumbing.IsHash(commit) {
		return "", errors.New("content: bad article, language or commit")
	}
	c, err := s.repo.CommitObject(plumbing.NewHash(commit))
	if err != nil {
		return "", err // a commit that is not in the clone is not a broken index
	}
	var text string
	err = s.reindexed("text at", func() error {
		tree, err := c.Tree()
		if err != nil {
			return err
		}
		f, err := tree.File(articleTextPath(id, lang))
		if err != nil {
			return err
		}
		rd, err := f.Reader()
		if err != nil {
			return err
		}
		defer func() { _ = rd.Close() }()
		raw, err := io.ReadAll(rd)
		text = string(raw)
		return err
	})
	return text, err
}
