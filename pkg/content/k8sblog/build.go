package k8sblog

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// File is one file of the bundle. For index.md Content holds the text; for
// an image Source is the name the article uses for it (Image.Name), and the
// caller supplies the bytes.
type File struct {
	Path    string `json:"path"`
	Source  string `json:"source,omitempty"`
	Content []byte `json:"-"`
}

// Bundle is the submission as files of the blog's repository.
type Bundle struct {
	Blog  Blog   `json:"blog"`
	Title string `json:"title"`
	Slug  string `json:"slug"`
	Year  int    `json:"year"`
	// IndexPath is the Markdown file: <slug>.md, or <slug>/index.md when
	// the post has images (rule 15).
	IndexPath   string `json:"index_path"`
	FrontMatter string `json:"front_matter"`
	Body        string `json:"body"`
	// Files are index.md first, then the images.
	Files []File `json:"files"`
	// Findings are those of the build itself: what it changed and what it
	// could not do. Check adds the rules on the result.
	Findings []Finding `json:"findings"`
	// Canonical is the front matter's canonicalUrl, for mirrors only.
	Canonical string `json:"canonical,omitempty"`
}

// Index returns the full text of the Markdown file.
func (b Bundle) Index() string { return "---\n" + b.FrontMatter + "---\n\n" + b.Body }

// Tree returns the paths of the bundle's files, sorted with index first.
func (b Bundle) Tree() []string {
	out := make([]string, 0, len(b.Files))
	for _, f := range b.Files {
		out = append(out, f.Path)
	}
	return out
}

// Root is the folder of the blog's posts in its repository.
func (b Blog) Root(year int) string {
	if b == BlogContributor {
		return fmt.Sprintf("content/en/blog/%d", year)
	}
	return fmt.Sprintf("content/en/blog/_posts/%d", year)
}

// PostTitle returns the title as it goes to the front matter: in title
// case, with the release prefix for a release feature blog (rule 23).
func PostTitle(in Input) string {
	t := strings.TrimSpace(in.Title)
	if t == "" {
		if lvl, h := firstHeading(in.Body); lvl == 1 {
			t = h
		}
	}
	if in.ReleaseMinor > 0 {
		if m := releasePrefix.FindString(t); m != "" {
			return m + TitleCase(strings.TrimPrefix(t, m))
		}
		return fmt.Sprintf("Kubernetes v1.%d: ", in.ReleaseMinor) + TitleCase(t)
	}
	return TitleCase(t)
}

// PostSlug returns the slug: the given one, or one made from the title;
// with the release prefix for a release feature blog (rule 17).
func PostSlug(in Input) string {
	s := strings.TrimSpace(in.Slug)
	if s == "" {
		t := strings.TrimSpace(in.Title)
		if t == "" {
			_, t = firstHeading(in.Body)
		}
		s = Slugify(t)
	}
	if in.ReleaseMinor > 0 {
		if !strings.HasPrefix(s, "kubernetes-v1-") {
			s = fmt.Sprintf("kubernetes-v1-%d-", in.ReleaseMinor) + s
		}
	}
	return s
}

func firstHeading(body string) (int, string) {
	for _, l := range scan(body) {
		if !l.prose() || strings.TrimSpace(l.Text) == "" {
			continue
		}
		return heading(l.Text)
	}
	return 0, ""
}

// FrontMatter renders the submission's front matter (rule 18): layout,
// title, draft, slug and author, and canonicalUrl for a mirror only. It
// never has a date, evergreen or release_announcement (rule 21).
func FrontMatter(title, slug string, authors []Author, canonical string) string {
	var b strings.Builder
	b.WriteString("layout: blog\n")
	fmt.Fprintf(&b, "title: %s\n", yamlQuote(title))
	b.WriteString("draft: true\n")
	if canonical != "" {
		fmt.Fprintf(&b, "canonicalUrl: %s\n", canonical)
	}
	fmt.Fprintf(&b, "slug: %s\n", slug)
	b.WriteString("author: >\n")
	for i, a := range authors {
		sep := ","
		if i == len(authors)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "  %s%s\n", a.Line(), sep)
	}
	return b.String()
}

func yamlQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// Build makes the bundle of an article: the path, the front matter and the
// body with images as figure shortcodes, kubernetes.io links made relative,
// the title heading dropped, two blank lines before each heading and long
// prose lines wrapped at sentence ends. It reports in Findings what it
// changed (info) and what it could not do (errors).
func Build(in Input) Bundle {
	blog := in.Blog
	if !blog.Valid() {
		blog = BlogMain
	}
	b := Bundle{Blog: blog, Title: PostTitle(in), Slug: PostSlug(in), Year: in.Year, Canonical: strings.TrimSpace(in.CanonicalURL)}
	if t := strings.TrimSpace(in.Title); t != "" && b.Title != t {
		b.Findings = append(b.Findings, Finding{Code: "title_cased", Rule: 18, Level: LevelInfo,
			Message: fmt.Sprintf("The title is written in title case for the front matter: %q.", b.Title)})
	}

	names := bundleNames(in.Images)
	body, used, fs := transformBody(in, blog, b.Title, names)
	b.Findings = append(b.Findings, fs...)
	b.Body = body

	root := blog.Root(in.Year)
	if len(used) == 0 {
		b.IndexPath = root + "/" + b.Slug + ".md"
	} else {
		b.IndexPath = root + "/" + b.Slug + "/index.md"
	}
	b.FrontMatter = FrontMatter(b.Title, b.Slug, in.Authors, b.Canonical)
	b.Files = append(b.Files, File{Path: b.IndexPath, Content: []byte(b.Index())})
	for _, img := range in.Images {
		if n, ok := used[img.Name]; ok {
			b.Files = append(b.Files, File{Path: root + "/" + b.Slug + "/" + n, Source: img.Name})
			delete(used, img.Name)
		}
	}
	return b
}

// bundleNames maps each image's article path to its bare file name in the
// bundle; when two images share a base name, the folders go into the name.
func bundleNames(imgs []Image) map[string]string {
	count := map[string]int{}
	for _, img := range imgs {
		count[path.Base(img.Name)]++
	}
	out := map[string]string{}
	for _, img := range imgs {
		base := path.Base(img.Name)
		if count[base] > 1 {
			base = strings.ReplaceAll(strings.TrimPrefix(path.Clean(img.Name), "./"), "/", "-")
		}
		out[img.Name] = base
	}
	return out
}

var (
	releasePrefix = regexp.MustCompile(`^Kubernetes v1\.\d+: `)
	linkedImage   = regexp.MustCompile(`\[\s*!\[([^\]\n]*)\]\(\s*<?([^)\s>]+)>?(?:\s+"([^"]*)")?\s*\)\s*\]\(\s*<?([^)\s>]+)>?\s*\)`)
	kubernetesAbs = regexp.MustCompile(`^https?://(www\.)?kubernetes\.io(/[^\s]*)?$`)
	contribAbs    = regexp.MustCompile(`^https?://(www\.)?(kubernetes|k8s)\.dev(/[^\s]*)?$`)
	authorLine    = regexp.MustCompile(`(?i)^\s*\*\*\s*authors?\s*:?\s*\*\*`)
)

// relativeURL returns a site-relative form of a link to the blog's own
// site, or the link unchanged.
func relativeURL(blog Blog, u string) string {
	re := kubernetesAbs
	if blog == BlogContributor {
		re = contribAbs
	}
	m := re.FindStringSubmatch(u)
	if m == nil {
		return u
	}
	rest := m[len(m)-1]
	if rest == "" {
		return "/"
	}
	return rest
}

// transformBody does the body changes of Build and returns the image names
// the body uses (article path → bundle name).
func transformBody(in Input, blog Blog, title string, names map[string]string) (string, map[string]string, []Finding) {
	var fs []Finding
	used := map[string]string{}
	imgs := map[string]Image{}
	for _, img := range in.Images {
		imgs[img.Name] = img
	}
	lines := scan(strings.TrimRight(strings.ReplaceAll(in.Body, "\r\n", "\n"), "\n"))

	// Drop a leading "# Title": the title is the page's H1.
	for i, l := range lines {
		if strings.TrimSpace(l.Text) == "" {
			continue
		}
		if lvl, _ := heading(l.Text); lvl == 1 && l.prose() {
			lines = append(lines[:i:i], lines[i+1:]...)
			fs = append(fs, Finding{Code: "title_heading_dropped", Rule: 8, Level: LevelInfo,
				Message: "The first line was the title as a heading; it is dropped, since the title is the page heading."})
		}
		break
	}

	relinked := 0
	var out []string
	for _, l := range lines {
		if !l.prose() {
			out = append(out, l.Text)
			continue
		}
		t := l.Text
		// Images: Markdown and HTML to the figure shortcode, each on its own line.
		figs := 0
		conv := func(alt, src, caption, href string) string {
			figs++
			if isRemote(src) {
				return figure(src, alt, caption, href)
			}
			key := src
			if _, ok := names[key]; !ok {
				key = strings.TrimPrefix(path.Clean(src), "./")
			}
			n, ok := names[key]
			if !ok {
				return figure(src, alt, caption, href) // the check reports the missing file
			}
			used[key] = n
			if strings.TrimSpace(alt) == "" {
				alt = imgs[key].Alt
			}
			if caption == "" {
				caption = imgs[key].Caption
			}
			return figure(n, alt, caption, href)
		}
		t = linkedImage.ReplaceAllStringFunc(t, func(m string) string {
			sm := linkedImage.FindStringSubmatch(m)
			return "\n" + conv(sm[1], sm[2], sm[3], relativeURL(blog, sm[4])) + "\n"
		})
		t = mdImage.ReplaceAllStringFunc(t, func(m string) string {
			sm := mdImage.FindStringSubmatch(m)
			return "\n" + conv(sm[1], sm[2], sm[3], "") + "\n"
		})
		t = htmlImg.ReplaceAllStringFunc(t, func(m string) string {
			attrs := map[string]string{}
			for _, a := range htmlAttr.FindAllStringSubmatch(m, -1) {
				attrs[strings.ToLower(a[1])] = a[3] + a[4]
			}
			return "\n" + conv(attrs["alt"], attrs["src"], attrs["title"], "") + "\n"
		})
		// Figures already written as shortcodes: map their src to the bundle name.
		if strings.Contains(t, "{{< figure") && figs == 0 {
			t = figureSrc.ReplaceAllStringFunc(t, func(m string) string {
				src := figureSrc.FindStringSubmatch(m)[1]
				key := strings.TrimPrefix(path.Clean(src), "./")
				if n, ok := names[key]; ok {
					used[key] = n
					return `src="` + n + `"`
				}
				if n, ok := names[src]; ok {
					used[src] = n
					return `src="` + n + `"`
				}
				return m
			})
		}
		// Links to the blog's own site become site-relative.
		t = mdLink.ReplaceAllStringFunc(t, func(m string) string {
			sm := mdLink.FindStringSubmatch(m)
			rel := relativeURL(blog, sm[3])
			if rel == sm[3] {
				return m
			}
			relinked++
			return strings.Replace(m, "("+sm[3], "("+rel, 1)
		})
		if sm := mdRefDef.FindStringSubmatch(t); sm != nil {
			if rel := relativeURL(blog, sm[2]); rel != sm[2] {
				relinked++
				t = strings.Replace(t, sm[2], rel, 1)
			}
		}
		for _, part := range strings.Split(t, "\n") {
			if figs > 0 && strings.TrimSpace(part) == "" {
				continue
			}
			if figs > 0 && len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
				out = append(out, "")
			}
			out = append(out, wrapProse(part)...)
			if figs > 0 {
				out = append(out, "")
			}
		}
	}
	if relinked > 0 {
		fs = append(fs, Finding{Code: "links_relative", Rule: 12, Level: LevelInfo,
			Message: fmt.Sprintf("%d link(s) to %s are made site-relative.", relinked, strings.TrimPrefix(blog.Site(), "https://"))})
	}
	return spaceHeadings(out), used, fs
}

func isRemote(src string) bool {
	u, err := url.Parse(src)
	return err == nil && u.Scheme != "" || strings.HasPrefix(src, "//")
}

// figure renders the figure shortcode on one line.
func figure(src, alt, caption, href string) string {
	q := func(s string) string {
		s = strings.Join(strings.Fields(s), " ")
		return strings.ReplaceAll(s, `"`, "&quot;")
	}
	s := fmt.Sprintf(`{{< figure src="%s" alt="%s"`, q(src), q(alt))
	if c := q(caption); c != "" {
		s += fmt.Sprintf(` caption="%s"`, c)
	}
	if href != "" {
		s += fmt.Sprintf(` link="%s"`, q(href))
	}
	return s + " >}}"
}

// spaceHeadings puts two blank lines before each heading after the first
// block and collapses other runs of blank lines to one, outside code.
func spaceHeadings(lines []string) string {
	sc := scan(strings.Join(lines, "\n"))
	var out []string
	blank := 0
	for _, l := range sc {
		if strings.TrimSpace(l.Text) == "" && !l.Code {
			blank++
			continue
		}
		if len(out) > 0 {
			n := 1
			if lvl, _ := heading(l.Text); lvl >= 2 && l.prose() {
				n = 2
			}
			if blank > 0 || n == 2 {
				for i := 0; i < n; i++ {
					out = append(out, "")
				}
			}
		}
		blank = 0
		out = append(out, l.Text)
	}
	return strings.Join(out, "\n") + "\n"
}

// MaxLine is the line length above which prose is wrapped and reported.
// The threshold is ours; the style guide only says "wrap" (rule 13).
const MaxLine = 100

var listMarker = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])\s+`)

// wrapProse splits a long prose line at sentence ends, and a sentence that
// is still too long at commas, never inside a link, code or shortcode.
func wrapProse(line string) []string {
	if runeLen(line) <= MaxLine {
		return []string{line}
	}
	trim := strings.TrimLeft(line, " \t")
	if lvl, _ := heading(line); lvl > 0 || strings.HasPrefix(trim, "|") || strings.HasPrefix(trim, "<") ||
		strings.HasPrefix(trim, "{{") || mdRefDef.MatchString(line) {
		return []string{line}
	}
	prefix, cont := "", ""
	if m := listMarker.FindString(line); m != "" {
		prefix, cont = m, strings.Repeat(" ", len(m))
	} else if strings.HasPrefix(trim, "> ") {
		prefix = line[:len(line)-len(trim)] + "> "
		cont = prefix
	} else if trim != line {
		return []string{line} // indented: code or a continuation we leave alone
	}
	text := line[len(prefix):]
	parts := splitAt(text, true)
	var out []string
	for _, p := range parts {
		if runeLen(p)+len(cont) <= MaxLine {
			out = append(out, p)
			continue
		}
		for _, q := range splitAt(p, false) {
			if runeLen(q)+len(cont) <= MaxLine {
				out = append(out, q)
			} else {
				out = append(out, splitSpaces(q, MaxLine-len(cont))...)
			}
		}
	}
	for i := range out {
		if i == 0 {
			out[i] = prefix + out[i]
		} else {
			out[i] = cont + out[i]
		}
	}
	return out
}

var abbreviations = map[string]bool{"e.g": true, "i.e": true, "etc": true, "vs": true, "approx": true, "cf": true, "mr": true, "dr": true, "no": true, "fig": true}

// splitAt cuts text after sentence ends (sentences true) or after commas,
// semicolons and colons, outside brackets, code spans and shortcodes.
func splitAt(text string, sentences bool) []string {
	var out []string
	depthSq, depthPar, start := 0, 0, 0
	inCode, inShort := false, false
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '`':
			inCode = !inCode
		case inCode:
		case r == '{' && i+1 < len(rs) && rs[i+1] == '{':
			inShort = true
		case r == '}' && i+1 < len(rs) && rs[i+1] == '}':
			inShort = false
		case inShort:
		case r == '[':
			depthSq++
		case r == ']':
			if depthSq > 0 {
				depthSq--
			}
		case r == '(':
			depthPar++
		case r == ')':
			if depthPar > 0 {
				depthPar--
			}
		}
		if inCode || inShort || depthSq > 0 || depthPar > 0 || i+2 >= len(rs) || rs[i+1] != ' ' {
			continue
		}
		var cut bool
		if sentences {
			cut = (r == '.' || r == '?' || r == '!') && startsSentence(rs[i+2]) && !abbrevBefore(rs[start:i])
		} else {
			cut = (r == ',' || r == ';' || r == ':') && i-start > 30
		}
		if cut {
			out = append(out, string(rs[start:i+1]))
			start = i + 2
		}
	}
	return append(out, string(rs[start:]))
}

// splitSpaces fills lines up to max characters, breaking at spaces outside
// brackets, code spans and shortcodes; a word longer than max stays whole.
func splitSpaces(text string, max int) []string {
	var out []string
	depthSq, depthPar, start, lastCut := 0, 0, 0, -1
	inCode, inShort := false, false
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '`':
			inCode = !inCode
		case inCode:
		case r == '{' && i+1 < len(rs) && rs[i+1] == '{':
			inShort = true
		case r == '}' && i+1 < len(rs) && rs[i+1] == '}':
			inShort = false
		case inShort:
		case r == '[':
			depthSq++
		case r == ']':
			if depthSq > 0 {
				depthSq--
			}
		case r == '(':
			depthPar++
		case r == ')':
			if depthPar > 0 {
				depthPar--
			}
		case r == ' ' && depthSq == 0 && depthPar == 0:
			if i-start > max && lastCut > start {
				out = append(out, string(rs[start:lastCut]))
				start = lastCut + 1
			}
			lastCut = i
		}
	}
	if len(rs)-start > max && lastCut > start {
		out = append(out, string(rs[start:lastCut]))
		start = lastCut + 1
	}
	return append(out, string(rs[start:]))
}

func startsSentence(r rune) bool {
	return upperFirst(string(r)) || r == '`' || r == '[' || r == '*' || r == '"' || r == '(' || (r >= '0' && r <= '9')
}

func abbrevBefore(rs []rune) bool {
	s := string(rs)
	i := strings.LastIndexAny(s, " (")
	w := strings.ToLower(s[i+1:])
	return abbreviations[w] || runeLen(w) == 1
}
