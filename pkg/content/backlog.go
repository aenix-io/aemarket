package content

import (
	"crypto/sha1" //nolint:gosec // G505: the projects dashboard's ids, not a security hash
	"encoding/hex"
	"regexp"
	"sort"
	"strings"
)

// The import reads the owner's project roadmaps the way the projects
// dashboard does (claude-dashboard backlog.py and docs.py): the items of the
// "Статьи" sections name the articles, often with the path of their file.

// BacklogItem is one "- [ ] …" line of a roadmap.
type BacklogItem struct {
	// ID is the dashboard's item id: sha1 of the raw line text, 12 hex.
	ID   string
	Text string
	Date string
	Done bool
	// Kind is the section's kind: next, waiting, articles, courses,
	// later, done or other.
	Kind    string
	Section string
}

var (
	backlogItemRe  = regexp.MustCompile(`^(\s*[-*]\s+\[)( |x|X)(\]\s+)(.*\S)\s*$`)
	backlogDatedRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\s+[—–-]\s+(.*)$`)
	spacesRe       = regexp.MustCompile(`\s+`)
)

var sectionKinds = [][2]string{
	{"дальше", "next"}, {"ждёт", "waiting"}, {"ждет", "waiting"}, {"стать", "articles"},
	{"курс", "courses"}, {"позже", "later"}, {"сделано", "done"},
}

func sectionKind(title string) string {
	low := strings.ToLower(title)
	for _, k := range sectionKinds {
		if strings.Contains(low, k[0]) {
			return k[1]
		}
	}
	return "other"
}

// BacklogItemID is the dashboard's id of a roadmap line.
func BacklogItemID(raw string) string {
	h := sha1.Sum([]byte(spacesRe.ReplaceAllString(strings.TrimSpace(raw), " "))) //nolint:gosec // G401: an id
	return hex.EncodeToString(h[:])[:12]
}

// DashboardID is the dashboard's article id: sha1 of the Russian file's
// path, or of "<project>:<item>" for an article without a file; 16 hex.
func DashboardID(key string) string {
	h := sha1.Sum([]byte(key)) //nolint:gosec // G401: an id
	return hex.EncodeToString(h[:])[:16]
}

// ParseBacklog reads the items of a roadmap.
func ParseBacklog(text string) []BacklogItem {
	var out []BacklogItem
	section, kind, sub := "", "", ""
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "### ") && section != "" {
			sub = strings.TrimSpace(l[4:])
			continue
		}
		if strings.HasPrefix(l, "## ") {
			section, kind, sub = strings.TrimSpace(l[3:]), sectionKind(l[3:]), ""
			continue
		}
		m := backlogItemRe.FindStringSubmatch(l)
		if m == nil || section == "" {
			continue
		}
		raw := m[4]
		it := BacklogItem{ID: BacklogItemID(raw), Text: raw, Done: strings.EqualFold(m[2], "x"), Kind: kind, Section: section}
		if sub != "" {
			it.Section = section + " · " + sub
		}
		if d := backlogDatedRe.FindStringSubmatch(raw); d != nil {
			it.Date, it.Text = d[1], d[2]
		}
		out = append(out, it)
	}
	return out
}

var (
	readyWordsRe   = regexp.MustCompile(`(?i)готов[аыо]?(?:[^\p{L}]|$)|ждёт публикации|ждет публикации|на вычитке|на ревью|вычитан|свёрстан|сверстан`)
	plannedWordsRe = regexp.MustCompile(`(?i)черновика нет|ни черновика|текста нет|не начат|пишется с нуля|(?:^|[^\p{L}])идея(?:[^\p{L}]|$)|(?:^|[^\p{L}])план\s+—`)
	workWordsRe    = regexp.MustCompile(`(?i)черновик|пишется|в работе|написан|перевод|правк|дописать|доделать|часть \d`)
	noTextRe       = regexp.MustCompile(`(текста|черновика) (ещё |пока )?нет`)
	quotedTitleRe  = regexp.MustCompile(`«([^»]+)»`)
)

// ArticleHint is what a roadmap line says of its article: planned, ready
// or work (the dashboard's article_status). kind is the line's section
// kind: a step of "Дальше" is work in progress.
func ArticleHint(text, kind string) string {
	switch {
	case plannedWordsRe.MatchString(text):
		return "planned"
	case readyWordsRe.MatchString(text):
		return "ready"
	case workWordsRe.MatchString(text) || kind == "next":
		return "work"
	}
	return "planned"
}

// ItemTitle is the article's title in a roadmap line: the «quoted» part,
// else the text before " — ".
func ItemTitle(text string) string {
	if m := quotedTitleRe.FindStringSubmatch(text); m != nil {
		return clip(m[1], 200)
	}
	return clip(strings.SplitN(text, " — ", 2)[0], 200)
}

// NoTextYet reports a roadmap line that says the text does not exist yet.
func NoTextYet(text string) bool { return noTextRe.MatchString(text) }

// PathCandidates are the file paths a roadmap line names, in order, with
// brace groups expanded Russian first ("a.{en,ru}.md" gives a.ru.md, then
// a.en.md). A path right after "материал(ы)" names source material, not
// the article, and is left out; web addresses are not paths.
func PathCandidates(text string) []string {
	var out []string
	rs := []rune(text)
	sep := func(r rune) bool { return r <= ' ' || strings.ContainsRune(",;()«»\"'`", r) }
	for i := 0; i < len(rs); {
		if sep(rs[i]) {
			i++
			continue
		}
		j, depth := i, 0
		for j < len(rs) && (depth > 0 || !sep(rs[j])) {
			switch rs[j] {
			case '{':
				depth++
			case '}':
				depth--
			}
			j++
		}
		tok := strings.TrimRight(string(rs[i:j]), ".,:;")
		before := strings.TrimRight(string(rs[:i]), " —:-")
		i = j
		if tok == "" || strings.Contains(tok, "://") || strings.HasPrefix(tok, "@") {
			continue
		}
		home := strings.HasPrefix(tok, "~/") && len(tok) > 2
		rel := strings.Contains(strings.Trim(tok, "/"), "/") && !strings.HasPrefix(tok, "/")
		md := strings.HasSuffix(strings.ToLower(tok), ".md")
		if !home && !rel && !md {
			continue
		}
		if materialRe.MatchString(before) {
			continue
		}
		out = append(out, ExpandBraces(tok)...)
	}
	return out
}

var materialRe = regexp.MustCompile(`материал\p{L}*$`)

// ExpandBraces expands the first {a,b} group, Russian first.
func ExpandBraces(raw string) []string {
	i := strings.Index(raw, "{")
	j := strings.Index(raw, "}")
	if i < 0 || j < i {
		return []string{raw}
	}
	opts := strings.Split(raw[i+1:j], ",")
	sort.SliceStable(opts, func(a, b int) bool { return opts[a] == "ru" && opts[b] != "ru" })
	out := make([]string, 0, len(opts))
	for _, o := range opts {
		out = append(out, raw[:i]+o+raw[j+1:])
	}
	return out
}

// IsRussian reports a text that is mostly Cyrillic, as the dashboard
// decides which version a file is.
func IsRussian(text string) bool {
	letters, cyr := 0, 0
	for i, r := range text {
		if i > 4000 {
			break
		}
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= 0x400 && r <= 0x4FF {
			letters++
			if r >= 0x400 && r <= 0x4FF {
				cyr++
			}
		}
	}
	return letters > 0 && float64(cyr)/float64(letters) > 0.3
}
