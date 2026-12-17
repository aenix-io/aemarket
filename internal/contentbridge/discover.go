// Package contentbridge keeps the owner's project folders and aemarket's
// articles together (docs/design/content.md, "Syncing with the projects
// folders"): the import finds the articles the way the projects dashboard
// does, and the sync mirrors their texts and pictures both ways over REST.
package contentbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/content"
)

// Sources says where the owner's projects and the dashboard's registry are.
type Sources struct {
	// Home is the owner's home folder: "~" in paths means it.
	Home string
	// ProjectsDir holds the project folders (~/projects).
	ProjectsDir string
	// MemoryDir holds the project records (project_*.md with home:) and
	// their index MEMORY.md.
	MemoryDir string
	// Registry is the dashboard's docs.json; "" skips it.
	Registry string
	// State is the dashboard's state.json, for the hidden project cards;
	// "" skips it.
	State string
	// Now is the time the recent article files are measured from; zero
	// means now.
	Now time.Time
}

// Project is a project folder with its roadmap.
type Project struct {
	// ID is the dashboard's project id: the memory record's name.
	ID string
	// Name is the folder relative to ProjectsDir: the article's project.
	Name    string
	Home    string
	Backlog string
}

// Found is one article found, with the picture files to store.
type Found struct {
	Article content.Article
	// Pictures maps an image's name in the Markdown to its file.
	Pictures map[string]string
	// From says where it was found, for the report.
	From string
}

// Warning is a problem the import reports and goes on.
type Warning struct {
	Where string
	What  string
}

var notArticles = map[string]bool{"README.MD": true, "README.RU.MD": true, "DESIGN.MD": true, "DESIGN.RU.MD": true, "CLAUDE.MD": true,
	"BACKLOG.MD": true, "AGENTS.MD": true, "SESSION_LOG.MD": true, "HANDOFF.MD": true, "CHANGELOG.MD": true}

var notesFileRe = regexp.MustCompile(`(?i)notes|idea|plan`)

// Projects lists the projects as the projects dashboard does: the memory
// records with a home: folder that has a BACKLOG.md, leaving out the
// records the index marks as deleted, the closed ones (status: closed, or
// the index says ЗАКРЫТО) and the ones whose card is hidden on the
// dashboard.
func (src Sources) Projects() ([]Project, error) {
	hooks := map[string]string{}
	if idx, err := os.ReadFile(filepath.Join(src.MemoryDir, "MEMORY.md")); err == nil {
		re := regexp.MustCompile(`\]\((project_[\w.-]+)\.md\)([^\n]*)`)
		for _, m := range re.FindAllStringSubmatch(string(idx), -1) {
			hooks[m[1]] = m[2]
		}
	}
	hidden, err := src.hiddenProjects()
	if err != nil {
		return nil, err
	}
	recs, err := filepath.Glob(filepath.Join(src.MemoryDir, "project_*.md"))
	if err != nil {
		return nil, err
	}
	sort.Strings(recs)
	var out []Project
	for _, rec := range recs {
		id := strings.TrimSuffix(filepath.Base(rec), ".md")
		hook := hooks[id]
		if strings.Contains(hook, "не поднимать") || strings.Contains(hook, "удалено по личным причинам") || hidden[id] {
			continue
		}
		raw, err := os.ReadFile(rec) //nolint:gosec // G304: the owner's own memory records
		if err != nil {
			continue
		}
		front := frontMatter(string(raw))
		closed := front["status"] == "closed"
		if front["status"] == "" {
			closed = closedHookRe.MatchString(hook)
		}
		if front["home"] == "" || closed {
			continue
		}
		home := src.expand(front["home"])
		if home == src.Home {
			continue
		}
		if p := src.project(id, home); p.Backlog != "" {
			out = append(out, p)
		}
	}
	return out, nil
}

var frontLineRe = regexp.MustCompile(`^\s*([A-Za-z_]+):\s*(.*)`)

// frontMatter reads a memory record's front matter as the dashboard does:
// every "key: value" line at any depth, the last one winning, so a home:
// nested under metadata: counts.
func frontMatter(text string) map[string]string {
	out := map[string]string{}
	if !strings.HasPrefix(text, "---") {
		return out
	}
	end := strings.Index(text[3:], "\n---")
	if end < 0 {
		return out
	}
	for _, line := range strings.Split(text[3:3+end], "\n") {
		if m := frontLineRe.FindStringSubmatch(line); m != nil && m[2] != "" {
			out[m[1]] = strings.Trim(strings.TrimSpace(m[2]), `"`)
		}
	}
	return out
}

var closedHookRe = regexp.MustCompile(`ЗАКРЫТО|закрыт полностью|РЕАЛИЗОВАН .*хвостов нет`)

// hiddenProjects are the projects whose cards the owner hid on the
// dashboard (its state.json); their articles are not on its list either.
func (src Sources) hiddenProjects() (map[string]bool, error) {
	out := map[string]bool{}
	if src.State == "" {
		return out, nil
	}
	raw, err := os.ReadFile(src.State)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var st struct {
		Hidden map[string]any `json:"hidden"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("%s: %w", src.State, err)
	}
	for k := range st.Hidden {
		out[k] = true
	}
	return out, nil
}

func (src Sources) project(id, home string) Project {
	p := Project{ID: id, Home: home, Name: filepath.Base(home)}
	if rel, err := filepath.Rel(src.ProjectsDir, home); err == nil && !strings.HasPrefix(rel, "..") {
		p.Name = filepath.ToSlash(rel)
	}
	if st, err := os.Stat(filepath.Join(home, "BACKLOG.md")); err == nil && st.Mode().IsRegular() {
		p.Backlog = filepath.Join(home, "BACKLOG.md")
	}
	return p
}

func (src Sources) expand(p string) string {
	if p == "~" {
		return src.Home
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(src.Home, rest)
	}
	return p
}

// mainFile is the article file of a path: the file itself, or the article
// file inside a folder (docs.py main_file).
func mainFile(p string) string {
	st, err := os.Stat(p)
	if err != nil {
		return ""
	}
	if st.Mode().IsRegular() {
		if strings.HasSuffix(p, ".md") && !notArticles[strings.ToUpper(filepath.Base(p))] {
			return p
		}
		return ""
	}
	if !st.IsDir() {
		return ""
	}
	for _, n := range []string{"article.ru.md", "article.md", "index.ru.md", "index.md", "README.ru.md"} {
		if isFile(filepath.Join(p, n)) {
			return filepath.Join(p, n)
		}
	}
	mds, _ := filepath.Glob(filepath.Join(p, "*.md"))
	var pool, ru []string
	for _, m := range mds {
		if notArticles[strings.ToUpper(filepath.Base(m))] {
			continue
		}
		pool = append(pool, m)
		if strings.HasSuffix(m, ".ru.md") {
			ru = append(ru, m)
		}
	}
	if len(ru) > 0 {
		pool = ru
	}
	best, size := "", int64(-1)
	for _, m := range pool {
		if st, err := os.Stat(m); err == nil && st.Size() > size {
			best, size = m, st.Size()
		}
	}
	return best
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// pairPaths are the Russian and English files of an article file; the
// missing one is where its translation goes (docs.py pair_paths).
func pairPaths(p string) (string, string) {
	name, dir := filepath.Base(p), filepath.Dir(p)
	if filepath.Base(dir) == "en" && isFile(filepath.Join(filepath.Dir(dir), name)) {
		return filepath.Join(filepath.Dir(dir), name), p
	}
	if isFile(filepath.Join(dir, "en", name)) {
		return p, filepath.Join(dir, "en", name)
	}
	if base, ok := strings.CutSuffix(name, ".ru.md"); ok {
		for _, n := range []string{base + ".md", base + ".en.md"} {
			if isFile(filepath.Join(dir, n)) {
				return p, filepath.Join(dir, n)
			}
		}
		return p, filepath.Join(dir, base+".md")
	}
	if base, ok := strings.CutSuffix(name, ".en.md"); ok {
		for _, n := range []string{base + ".ru.md", base + ".md"} {
			if isFile(filepath.Join(dir, n)) {
				return filepath.Join(dir, n), p
			}
		}
		return filepath.Join(dir, base+".ru.md"), p
	}
	base := strings.TrimSuffix(name, ".md")
	raw, _ := os.ReadFile(p) //nolint:gosec // G304: a file the owner's roadmap names
	if content.IsRussian(string(raw)) {
		return p, filepath.Join(dir, base+".en.md")
	}
	return filepath.Join(dir, base+".ru.md"), p
}

// findPath is the article file a roadmap line names (docs.py find_path).
func (src Sources) findPath(text, home string) string {
	if content.NoTextYet(text) {
		return ""
	}
	for _, raw := range content.PathCandidates(text) {
		var cands []string
		if strings.HasPrefix(raw, "~") {
			cands = []string{src.expand(raw)}
		} else {
			if home != "" {
				cands = append(cands, filepath.Join(home, raw))
				if subs, err := os.ReadDir(home); err == nil {
					for _, s := range subs {
						if s.IsDir() {
							cands = append(cands, filepath.Join(home, s.Name(), raw))
						}
					}
				}
			}
			cands = append(cands, filepath.Join(src.ProjectsDir, raw))
		}
		for _, c := range cands {
			if f := mainFile(c); f != "" {
				return f
			}
		}
	}
	return ""
}

// registryEntry is one article of the dashboard's docs.json.
type registryEntry struct {
	ID        string            `json:"id"`
	Project   string            `json:"project"`
	Ru        string            `json:"ru"`
	En        string            `json:"en"`
	Title     string            `json:"title"`
	Item      string            `json:"item"`
	Note      string            `json:"note"`
	Stage     string            `json:"stage"`
	Canonical string            `json:"canonical"`
	Hidden    bool              `json:"hidden"`
	Edited    float64           `json:"edited"`
	Added     float64           `json:"added"`
	Published map[string]string `json:"published"`
	Comments  []struct {
		ID     string  `json:"id"`
		Lang   string  `json:"lang"`
		Quote  string  `json:"quote"`
		Before string  `json:"before"`
		Text   string  `json:"text"`
		Status string  `json:"status"`
		At     float64 `json:"at"`
		Reply  string  `json:"reply"`
	} `json:"comments"`
	StatusHint string `json:"status_hint"`
}

func epoch(f float64) string {
	if f <= 0 {
		return ""
	}
	sec, frac := math.Modf(f)
	return time.Unix(int64(sec), int64(frac*1e9)).UTC().Format(time.RFC3339)
}

// candidate is an article before its files are read.
type candidate struct {
	id, project, ru, en, title, note, hint, stage, canonical, from, added string
	edited                                                                bool
	published                                                             map[string]string
	comments                                                              []content.Comment
}

var (
	articleWordsRe = regexp.MustCompile(`(?i)стать[яиюей]|лонгрид|анонс|(?:^|[^\p{L}\p{N}_])article`)
	afterRe        = regexp.MustCompile(`(?i)^[^\p{L}\p{N}_]*после(?:[^\p{L}\p{N}_]|$)`)
	articleFileRe  = regexp.MustCompile(`(?i)^article[\w.-]*\.md$`)
	skipDirs       = map[string]bool{"node_modules": true, "dist": true, "build": true, "vendor": true, "wt": true, "worktrees": true, "tmp": true,
		"_site": true, "public": true}
)

// RecentDays is how fresh an article file must be for the dashboard to
// show it without a roadmap line.
const RecentDays = 7

// roadmapArticle reports a roadmap item the dashboard lists as an article:
// an open item of the "Статьи" section, or of "Дальше" and "Ждёт" when its
// first words name an article (and it is not a step "после …").
func roadmapArticle(it content.BacklogItem) bool {
	if it.Done {
		return false
	}
	if it.Kind == "articles" {
		return true
	}
	if it.Kind != "next" && it.Kind != "waiting" {
		return false
	}
	head := []rune(it.Text)
	if len(head) > 45 {
		head = head[:45]
	}
	return articleWordsRe.MatchString(string(head)) && !afterRe.MatchString(it.Text)
}

// Discover finds the articles the projects dashboard lists: those in its
// registry, then the articles of the roadmaps it has not registered yet,
// then the article files written in the last RecentDays days that no
// roadmap names.
func (src Sources) Discover() ([]Found, []Warning, error) {
	projects, err := src.Projects()
	if err != nil {
		return nil, nil, err
	}
	byID := map[string]Project{}
	for _, p := range projects {
		byID[p.ID] = p
	}
	cands := map[string]*candidate{}
	var order []string
	add := func(c *candidate) {
		if _, ok := cands[c.id]; ok {
			return
		}
		order = append(order, c.id)
		cands[c.id] = c
	}
	projectName := func(pid string) string {
		if p, ok := byID[pid]; ok {
			return p.Name
		}
		return strings.TrimPrefix(pid, "project_")
	}
	knownFile, knownItem := map[string]bool{}, map[string]bool{}
	var warns []Warning
	reg, err := src.registry()
	if err != nil {
		return nil, nil, err
	}
	keys := make([]string, 0, len(reg))
	for k := range reg {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		e := reg[k]
		if e.ID == "" {
			e.ID = k
		}
		knownFile[e.Ru], knownFile[e.En], knownItem[e.Item] = true, true, true
		if e.Hidden {
			continue
		}
		add(src.registryCandidate(e, projectName(e.Project)))
	}
	delete(knownFile, "")
	delete(knownItem, "")
	roadmaps := map[string]string{}
	for _, p := range projects {
		raw, err := os.ReadFile(p.Backlog)
		if err != nil {
			warns = append(warns, Warning{p.Backlog, err.Error()})
			continue
		}
		roadmaps[p.ID] = string(raw)
		for _, it := range content.ParseBacklog(string(raw)) {
			if !roadmapArticle(it) {
				continue
			}
			key := p.ID + ":" + it.ID
			c := &candidate{project: p.Name, note: it.Text, hint: content.ArticleHint(it.Text, it.Kind), title: content.ItemTitle(it.Text), from: p.Backlog}
			if f := src.findPath(it.Text, p.Home); f != "" {
				c.ru, c.en = pairPaths(f)
				if knownFile[c.ru] || knownFile[c.en] {
					continue
				}
			}
			if knownItem[key] {
				continue
			}
			c.id = content.DashboardID(firstNonEmpty(c.ru, key))
			add(c)
		}
	}
	for _, p := range projects {
		for _, c := range src.recentFiles(p, roadmaps[p.ID], knownFile, cands) {
			add(c)
		}
	}
	var out []Found
	for _, id := range order {
		f, w := src.read(cands[id])
		warns = append(warns, w...)
		out = append(out, f)
	}
	return out, warns, nil
}

// registryCandidate is the article a registry entry describes, with its
// comments.
func (src Sources) registryCandidate(e registryEntry, project string) *candidate {
	c := &candidate{id: e.ID, project: project, ru: e.Ru, en: e.En, title: e.Title, note: e.Note, stage: e.Stage,
		canonical: e.Canonical, hint: e.StatusHint, published: e.Published, edited: e.Edited > 0, added: epoch(e.Added), from: src.Registry}
	for _, x := range e.Comments {
		st := x.Status
		if st != content.CommentDone {
			st = content.CommentOpen // a comment sent to the dashboard's job is sent again from aemarket
		}
		c.comments = append(c.comments, content.Comment{ID: x.ID, Lang: x.Lang, Quote: x.Quote, Before: x.Before, Text: x.Text,
			Status: st, At: epoch(x.At), Reply: x.Reply, Author: "dashboard"})
	}
	return c
}

func (src Sources) registry() (map[string]registryEntry, error) {
	if src.Registry == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(src.Registry)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var reg map[string]registryEntry
	if err := json.Unmarshal(raw, &reg); err != nil {
		return nil, fmt.Errorf("%s: %w", src.Registry, err)
	}
	return reg, nil
}

// recentFiles are the article files of a project written in the last
// RecentDays days that neither the registry nor the roadmap names, one per
// folder (docs.py scan_files).
func (src Sources) recentFiles(p Project, roadmap string, known map[string]bool, have map[string]*candidate) []*candidate {
	now := src.Now
	if now.IsZero() {
		now = time.Now()
	}
	var out []*candidate
	_ = filepath.WalkDir(p.Home, func(dir string, d fs.DirEntry, err error) error {
		if err != nil {
			// An unreadable folder holds nothing we can list: pass it by.
			return filepath.SkipDir
		}
		if !d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(p.Home, dir)
		depth := 0
		if rel != "." {
			depth = len(strings.Split(rel, string(filepath.Separator)))
			if skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
		}
		if depth > 5 {
			return filepath.SkipDir
		}
		if d.Name() == "en" && rel != "." {
			return nil // a translation next to its Russian original
		}
		ents, _ := os.ReadDir(dir)
		var paths []string
		newest := time.Time{}
		for _, e := range ents {
			if e.Type().IsRegular() && articleFileRe.MatchString(e.Name()) {
				f := filepath.Join(dir, e.Name())
				paths = append(paths, f)
				if st, err := os.Stat(f); err == nil && st.ModTime().After(newest) {
					newest = st.ModTime()
				}
			}
		}
		if len(paths) == 0 {
			return nil
		}
		for _, f := range paths {
			if known[f] {
				return nil
			}
		}
		if now.Sub(newest) > RecentDays*24*time.Hour {
			return nil
		}
		short := dir
		if r, err := filepath.Rel(src.Home, dir); err == nil && !strings.HasPrefix(r, "..") {
			short = "~/" + filepath.ToSlash(r)
		}
		if strings.Contains(roadmap, short) || (rel != "." && strings.Contains(roadmap, filepath.ToSlash(rel))) {
			return nil // the roadmap names it, e.g. as published
		}
		f := ""
		for _, n := range []string{"article.ru.md", "article.md"} {
			if isFile(filepath.Join(dir, n)) {
				f = filepath.Join(dir, n)
				break
			}
		}
		if f == "" {
			var size int64 = -1
			for _, x := range paths {
				if st, err := os.Stat(x); err == nil && st.Size() > size {
					f, size = x, st.Size()
				}
			}
		}
		ru, en := pairPaths(f)
		id := content.DashboardID(ru)
		if _, ok := have[id]; ok {
			return nil
		}
		c := &candidate{id: id, project: p.Name, ru: ru, en: en, note: "Найдена в папке проекта: " + short, from: dir}
		if notesFileRe.MatchString(filepath.Base(f)) {
			c.stage = string(content.StageIdea)
		}
		out = append(out, c)
		return nil
	})
	return out
}

// read turns a candidate into an article: its texts, pictures, stage and
// mirror paths.
func (src Sources) read(c *candidate) (Found, []Warning) {
	a := content.Article{ID: c.id, Project: c.project, Note: c.note, Canonical: content.DashboardSite(c.canonical), CreatedAt: c.added,
		Local: map[string]string{}, Comments: c.comments}
	found := Found{Article: a, Pictures: map[string]string{}, From: c.from}
	var warns []Warning
	files := map[string]string{}
	if c.ru != "" {
		files["ru"] = c.ru
	}
	if c.en != "" {
		files["en"] = c.en
	}
	if base := firstNonEmpty(c.ru, c.en); base != "" {
		files[content.LangOpenNet] = filepath.Join(filepath.Dir(base), "opennet.md")
	}
	for lang, p := range files {
		if moved := Relocate(src.ProjectsDir, p); moved != "" {
			p = moved // the project folder moved into a group folder
		}
		raw, err := os.ReadFile(p) //nolint:gosec // G304: a file the owner's roadmap or registry names
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if lang != content.LangOpenNet {
				a.Local[lang] = p // where the translation goes
			}
			continue
		case err != nil:
			warns = append(warns, Warning{p, err.Error()})
			continue
		}
		a.Local[lang] = p
		a.SetText(lang, string(raw))
		for _, im := range content.Images(string(raw)) {
			if !content.LocalImage(im.Src) {
				continue
			}
			name := content.CleanImageName(im.Src)
			if name == "" {
				warns = append(warns, Warning{p, "a picture outside the article's folder is left out: " + im.Src})
				continue
			}
			file := filepath.Join(filepath.Dir(p), filepath.FromSlash(name))
			st, err := os.Stat(file)
			if err != nil || !st.Mode().IsRegular() {
				warns = append(warns, Warning{p, "a picture is not on disk: " + im.Src})
				continue
			}
			if _, ok := found.Pictures[name]; !ok {
				found.Pictures[name] = file
				if a.Images == nil {
					a.Images = map[string]content.Image{}
				}
				a.Images[name] = content.Image{Alt: im.Alt}
			}
		}
	}
	if len(a.Local) == 0 {
		a.Local = nil
	}
	a.Title = c.title
	if a.Title == "" || (a.MainLang() != "" && content.TitleOf(a.Texts[a.MainLang()]) != "") {
		a.Title = "" // the text's own first line is the title
	}
	for site, url := range c.published {
		if strings.TrimSpace(url) == "" {
			continue
		}
		a.Publications = append(a.Publications, content.Publication{Destination: content.DashboardSite(site), URL: url})
	}
	sort.Slice(a.Publications, func(i, j int) bool { return a.Publications[i].Destination < a.Publications[j].Destination })
	a.Stage = stageOf(c, a)
	a.Slug = content.SlugOf(firstNonEmpty(c.title, a.ShownTitle()))
	if len(a.Comments) == 0 {
		a.Comments = nil
	}
	found.Article = a
	return found, warns
}

// stageOf is the dashboard's stage of an imported article (docs.py stage),
// left empty where aemarket derives the same from the article.
func stageOf(c *candidate, a content.Article) content.Stage {
	switch {
	case len(a.Publications) > 0:
		return ""
	case content.Stage(c.stage).Settable():
		return content.Stage(c.stage)
	}
	hasText := a.Texts["ru"] != "" || a.Texts["en"] != ""
	switch {
	case !hasText && c.hint == "ready":
		return content.StageReady
	case !hasText:
		return content.StageIdea
	case c.hint == "ready":
		return content.StageReady
	case c.hint == "planned" && notesFileRe.MatchString(filepath.Base(firstNonEmpty(c.ru, c.en))):
		return content.StageIdea
	case c.edited:
		return content.StageReview
	}
	return ""
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
