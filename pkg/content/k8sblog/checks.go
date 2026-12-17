package k8sblog

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// Check runs every checkable rule of section 7 on the article and its
// built bundle and returns the findings of the build and of the rules,
// errors first.
func Check(in Input, b Bundle) []Finding {
	fs := append([]Finding(nil), b.Findings...)
	lines := scan(b.Body)
	fs = append(fs, checkTarget(in, lines)...)
	fs = append(fs, checkPublished(in)...)
	fs = append(fs, checkLanguage(in, lines)...)
	fs = append(fs, checkPromotion(in, lines)...)
	fs = append(fs, checkLinks(in, b.Blog, lines)...)
	fs = append(fs, checkProviders(lines)...)
	fs = append(fs, checkHeadings(lines, in.Products)...)
	fs = append(fs, checkBlocks(lines)...)
	fs = append(fs, checkWrapping(lines)...)
	fs = append(fs, checkVoice(in, lines)...)
	fs = append(fs, checkSlug(in, b)...)
	fs = append(fs, checkAuthors(in.Authors)...)
	fs = append(fs, checkCanonical(b.Canonical)...)
	fs = append(fs, checkImages(in, b, lines)...)
	fs = append(fs, CheckBundle(b)...)
	if in.Embargoed {
		fs = append(fs, Finding{Code: "embargoed", Rule: 44, Level: LevelError,
			Message: "Embargoed content is proposed by email to blog@kubernetes.io, never as a public pull request."})
	}
	SortFindings(fs)
	return fs
}

var contribTopic = regexp.MustCompile(`\b(meet the team|spotlight on (sig|wg)|maintainer summit|contributor summit|becoming a (reviewer|approver)|first contribution|kubernetes contributors?)\b`)

// checkTarget is rule 1: the main blog is for people who work with
// Kubernetes, the contributor blog for people who work on it.
func checkTarget(in Input, lines []mdLine) []Finding {
	if !in.Blog.Valid() {
		return []Finding{{Code: "blog_unknown", Rule: 1, Level: LevelError,
			Message: "Choose the blog: the main blog (kubernetes.io) or the contributor blog (kubernetes.dev)."}}
	}
	code := 0
	for _, l := range lines {
		if l.Open {
			code++
		}
	}
	title := strings.ToLower(in.Title)
	text := strings.ToLower(plainText(lines))
	switch in.Blog {
	case BlogMain:
		if contribTopic.MatchString(title) && code == 0 {
			return []Finding{{Code: "blog_contributor_topic", Rule: 1, Level: LevelWarning,
				Message: "The post reads as one about the contributor process; such posts belong to the contributor blog (kubernetes.dev)."}}
		}
	case BlogContributor:
		if code >= 3 || strings.Contains(title, "tutorial") || strings.HasPrefix(title, "how to") || strings.Contains(text, "in this tutorial") {
			return []Finding{{Code: "blog_tutorial_on_contributor", Rule: 1, Level: LevelError,
				Message: "Tutorials and feature articles belong to the main blog (kubernetes.io), not to the contributor blog."}}
		}
	}
	return nil
}

// Text kinds of a publication or variant compared with the article.
const (
	TextFull     = "full"
	TextLinkOnly = "link_only"
	TextUnknown  = "unknown"
)

// fullTextDestinations always carry the article's text.
var fullTextDestinations = map[string]bool{
	"devto": true, "hashnode": true, "medium": true, "habr": true, "aenix_blog": true,
	"cozystack_blog": true, "linkedin_article": true, "blog": true, "website": true,
}

// IsK8sDestination reports the Kubernetes blog destinations themselves.
func IsK8sDestination(d string) bool {
	return d == "k8s_blog" || d == "k8s_contributor_blog" || d == "kubernetes_blog"
}

// TextKind tells whether a publication or variant carries the article's
// text: always for blogs and article destinations; for a post in a network,
// when its text repeats a large share of the article word for word. A post
// in a network with no text yet is unknown.
func TextKind(destination, text, article string) string {
	if fullTextDestinations[destination] {
		return TextFull
	}
	if strings.TrimSpace(text) == "" {
		return TextUnknown
	}
	aw := normWords(plainText(scan(article)))
	vw := normWords(plainText(scan(text)))
	const n = 6
	if len(aw) < n || len(vw) < n {
		return TextLinkOnly
	}
	shingles := map[string]bool{}
	for i := 0; i+n <= len(aw); i++ {
		shingles[strings.Join(aw[i:i+n], " ")] = true
	}
	shared := 0
	seen := map[string]bool{}
	for i := 0; i+n <= len(vw); i++ {
		k := strings.Join(vw[i:i+n], " ")
		if shingles[k] && !seen[k] {
			seen[k] = true
			shared++
		}
	}
	if shared*10 >= len(shingles)*3 || shared >= 120 {
		return TextFull
	}
	return TextLinkOnly
}

func normWords(s string) []string {
	ws := words(s)
	for i, w := range ws {
		ws[i] = strings.ToLower(w)
	}
	return ws
}

// checkPublished is rule 2: the article must be published nowhere else,
// unless it is an allowed mirror of the original.
func checkPublished(in Input) []Finding {
	var fs []Finding
	for _, p := range in.Publications {
		if IsK8sDestination(p.Destination) {
			continue
		}
		if in.CanonicalURL != "" && sameURL(p.URL, in.CanonicalURL) && canonicalAllowed(in.CanonicalURL) != LevelError {
			continue
		}
		where := p.Destination
		if p.URL != "" {
			where += " (" + p.URL + ")"
		}
		switch TextKind(p.Destination, p.Text, in.Body) {
		case TextFull:
			fs = append(fs, Finding{Code: "published_elsewhere", Rule: 2, Level: LevelError,
				Message: "The Kubernetes blog takes only posts published nowhere else; the text is already out in " + where + "."})
		case TextUnknown:
			fs = append(fs, Finding{Code: "published_unknown", Rule: 2, Level: LevelWarning,
				Message: "The article has a publication in " + where + " whose text is not known; make sure it only links to the article and does not carry its text."})
		}
	}
	return fs
}

func sameURL(a, b string) bool {
	norm := func(s string) string { return strings.TrimSuffix(strings.TrimSpace(s), "/") }
	return a != "" && norm(a) == norm(b)
}

// englishStop are frequent English function words: an English text has a
// large share of them.
var englishStop = map[string]bool{
	"the": true, "a": true, "an": true, "and": true, "or": true, "of": true, "to": true, "in": true,
	"is": true, "are": true, "was": true, "it": true, "that": true, "this": true, "for": true, "on": true,
	"with": true, "as": true, "be": true, "by": true, "you": true, "can": true, "not": true, "from": true,
	"at": true, "your": true, "we": true, "if": true, "when": true, "which": true, "how": true, "but": true,
	"has": true, "have": true, "its": true, "into": true, "their": true, "they": true, "i": true, "all": true,
}

// checkLanguage is rule 4: English only.
func checkLanguage(in Input, lines []mdLine) []Finding {
	if l := strings.ToLower(strings.TrimSpace(in.Lang)); l != "" && l != "en" && !strings.HasPrefix(l, "en-") {
		return []Finding{{Code: "not_english", Rule: 4, Level: LevelError,
			Message: fmt.Sprintf("The Kubernetes blog takes only English; this is the %q version of the article.", in.Lang)}}
	}
	text := plainText(lines) + "\n" + in.Title
	letters, latin := 0, 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
			if unicode.Is(unicode.Latin, r) {
				latin++
			}
		}
	}
	if letters > 0 && (letters-latin)*20 > letters {
		return []Finding{{Code: "not_english", Rule: 4, Level: LevelError,
			Message: "The text has many letters outside the Latin alphabet; the Kubernetes blog takes only English."}}
	}
	ws := normWords(text)
	if len(ws) >= 40 {
		stop := 0
		for _, w := range ws {
			if englishStop[w] {
				stop++
			}
		}
		if stop*10 < len(ws) {
			return []Finding{{Code: "not_english", Rule: 4, Level: LevelError,
				Message: "The text does not read as English; the Kubernetes blog takes only English."}}
		}
	}
	return nil
}

var (
	callToAction = regexp.MustCompile(`(?i)\b(contact (our )?sales|contact us|book a demo|request a demo|schedule a demo|free trial|start (your|a) trial|sign up (now|today|for)|buy now|get a quote|pricing plans?|our (product|platform|solution|offering)s?|enterprise (edition|plan|support) (is|are) available)\b`)
	disclosure   = regexp.MustCompile(`(?i)\b(disclosure|i am (a|the|one of the) (maintainers?|co-?founders?|founders?|creators?|authors?|developers?|employees?)|i'm (a|the|one of the) (maintainers?|co-?founders?|founders?|creators?|authors?|developers?)|i work (at|for)|the author (works|is)|full disclosure|we (build|maintain|develop|created))\b`)
)

// checkPromotion is rule 5: no product pitch. These are heuristics, so
// they are warnings for the owner to judge.
func checkPromotion(in Input, lines []mdLine) []Finding {
	var fs []Finding
	text := plainText(lines)
	mentioned := false
	for _, p := range in.Products {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		re := regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(p) + `($|[^\p{L}\p{N}])`)
		n := len(re.FindAllStringIndex(text, -1)) + len(re.FindAllStringIndex(in.Title, -1))
		if n == 0 {
			continue
		}
		mentioned = true
		fs = append(fs, Finding{Code: "product_mention", Rule: 5, Level: LevelWarning,
			Message: fmt.Sprintf("%q is mentioned %d time(s). The blog rejects vendor pitches; keep it to what the reader needs to follow the post.", p, n)})
	}
	for _, l := range lines {
		if !l.prose() {
			continue
		}
		if m := callToAction.FindString(maskCode(l.Text)); m != "" {
			fs = append(fs, Finding{Code: "call_to_action", Rule: 5, Level: LevelWarning, Line: l.N,
				Message: fmt.Sprintf("%q reads as a sales call to action, which the blog does not take.", m)})
		}
	}
	if mentioned && !disclosure.MatchString(text) {
		fs = append(fs, Finding{Code: "no_disclosure", Rule: 5, Level: LevelWarning,
			Message: "The post names a product the author is tied to but does not say how; add a sentence that discloses the relationship."})
	}
	return fs
}

// k8sHosts are the hosts of the project itself, which do not count as a
// company domain for rule 6.
func k8sHost(h string) bool {
	for _, s := range []string{"kubernetes.io", "k8s.io", "kubernetes.dev", "k8s.dev", "cncf.io", "linuxfoundation.org"} {
		if h == s || strings.HasSuffix(h, "."+s) {
			return true
		}
	}
	return false
}

// linkOwner is who a link points to: the host, or for GitHub the org.
func linkOwner(u *url.URL) string {
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if h == "github.com" || h == "gitlab.com" {
		if parts := strings.Split(strings.Trim(u.Path, "/"), "/"); parts[0] != "" {
			return h + "/" + strings.ToLower(parts[0])
		}
	}
	if labels := strings.Split(h, "."); len(labels) > 2 {
		h = strings.Join(labels[len(labels)-2:], ".")
	}
	return h
}

// checkLinks is rules 6 and 12: diverse external links, a link to the
// docs, Markdown links only, no target attribute, site-relative links.
func checkLinks(in Input, blog Blog, lines []mdLine) []Finding {
	var fs []Finding
	owners := map[string]int{}
	external, docs := 0, false
	for _, l := range links(lines) {
		u, err := url.Parse(l.URL)
		if err != nil {
			fs = append(fs, Finding{Code: "link_invalid", Rule: 12, Level: LevelError, Line: l.Line,
				Message: fmt.Sprintf("The link %q is not a valid URL.", l.URL)})
			continue
		}
		if u.Scheme == "" && strings.HasPrefix(u.Path, "/docs/") {
			docs = true
		}
		if u.Scheme == "http" || u.Scheme == "https" {
			if relativeURL(blog, l.URL) != l.URL {
				fs = append(fs, Finding{Code: "link_absolute", Rule: 12, Level: LevelError, Line: l.Line,
					Message: fmt.Sprintf("Links to %s are site-relative: write %q.", strings.TrimPrefix(blog.Site(), "https://"), relativeURL(blog, l.URL))})
				continue
			}
			h := strings.ToLower(u.Hostname())
			if k8sHost(h) {
				if strings.Contains(u.Path, "/docs/") {
					docs = true
				}
				continue
			}
			external++
			owners[linkOwner(u)]++
		}
	}
	if external >= 3 && len(owners) == 1 {
		for o := range owners {
			fs = append(fs, Finding{Code: "links_one_company", Rule: 6, Level: LevelError,
				Message: fmt.Sprintf("All %d external links go to %s; the blog does not take posts that only link back to one company.", external, o)})
		}
	}
	if blog == BlogMain && !docs {
		fs = append(fs, Finding{Code: "no_docs_link", Rule: 6, Level: LevelWarning,
			Message: "The post has no link to the Kubernetes documentation (/docs/…); posts commonly link to it."})
	}
	for _, l := range lines {
		if !l.prose() {
			continue
		}
		s := maskCode(l.Text)
		if htmlAnchor.MatchString(s) {
			fs = append(fs, Finding{Code: "html_link", Rule: 12, Level: LevelError, Line: l.N,
				Message: "Write links in Markdown, not as HTML <a> tags."})
		}
		if targetAttr.MatchString(s) {
			fs = append(fs, Finding{Code: "link_target", Rule: 12, Level: LevelError, Line: l.N,
				Message: "Links do not set target (such as target=\"_blank\")."})
		}
	}
	return fs
}

var providers = map[string]*regexp.Regexp{
	"AWS":          regexp.MustCompile(`\b(AWS|Amazon EKS|EKS|Amazon Web Services)\b`),
	"Google Cloud": regexp.MustCompile(`\b(GCP|GKE|Google Cloud|Google Kubernetes Engine)\b`),
	"Azure":        regexp.MustCompile(`\b(Azure|AKS)\b`),
	"Alibaba":      regexp.MustCompile(`\b(Alibaba Cloud|ACK)\b`),
	"IBM Cloud":    regexp.MustCompile(`\b(IBM Cloud|IKS)\b`),
	"Oracle":       regexp.MustCompile(`\b(OCI|Oracle Cloud|OKE)\b`),
	"DigitalOcean": regexp.MustCompile(`\b(DigitalOcean|DOKS)\b`),
}

// checkProviders is rule 7: not about one cloud provider.
func checkProviders(lines []mdLine) []Finding {
	text := plainText(lines)
	var only string
	count := 0
	for name, re := range providers {
		if n := len(re.FindAllString(text, -1)); n > 0 {
			count++
			if n >= 3 {
				only = name
			}
		}
	}
	if count == 1 && only != "" {
		return []Finding{{Code: "single_cloud", Rule: 7, Level: LevelWarning,
			Message: fmt.Sprintf("The post is mostly about %s; the blog does not take posts about using Kubernetes with one cloud provider.", only)}}
	}
	return nil
}

var (
	headingLink = regexp.MustCompile(`\]\(|<a\s|https?://`)
	boldLine    = regexp.MustCompile(`^\s*(\*\*|__)[^*_]+(\*\*|__)\s*:?\s*$`)
)

// properWords are names that keep their capital inside a sentence-case
// heading.
var properWords = map[string]bool{
	"Kubernetes": true, "Linux": true, "Windows": true, "Gateway": true, "API": true, "Helm": true,
	"Cilium": true, "Prometheus": true, "Grafana": true, "Docker": true, "GitHub": true, "Git": true,
	"Pod": true, "Pods": true, "Service": true, "Deployment": true, "StatefulSet": true, "DaemonSet": true,
	"Job": true, "CronJob": true, "Node": true, "Nodes": true, "Namespace": true, "Secret": true,
	"ConfigMap": true, "Ingress": true, "PersistentVolume": true, "CustomResourceDefinition": true,
	"SIG": true, "KEP": true, "CNCF": true, "I": true, "Talos": true, "KubeVirt": true, "Flux": true,
}

// checkHeadings is rules 8 and 22: no H1, the first heading is ##, no
// H5/H6, sentence case, no links in headings, no bold pseudo-headings,
// no "**Author:**" line.
func checkHeadings(lines []mdLine, products []string) []Finding {
	var fs []Finding
	first := true
	proper := map[string]bool{}
	for _, p := range products {
		for _, w := range strings.Fields(p) {
			proper[w] = true
		}
	}
	for _, l := range lines {
		if !l.prose() {
			continue
		}
		if authorLine.MatchString(l.Text) {
			fs = append(fs, Finding{Code: "author_in_body", Rule: 22, Level: LevelError, Line: l.N,
				Message: "Remove the author line from the body: the author goes to the front matter."})
		}
		if boldLine.MatchString(l.Text) {
			fs = append(fs, Finding{Code: "bold_heading", Rule: 8, Level: LevelWarning, Line: l.N,
				Message: "A bold line works as a heading here; use a ## or ### heading instead."})
		}
		lvl, text := heading(l.Text)
		if lvl == 0 {
			continue
		}
		switch {
		case lvl == 1:
			fs = append(fs, Finding{Code: "heading_h1", Rule: 8, Level: LevelError, Line: l.N,
				Message: "The body has a # heading; the title is the page's only H1, so body headings start at ##."})
		case first && lvl != 2:
			fs = append(fs, Finding{Code: "heading_first_level", Rule: 8, Level: LevelError, Line: l.N,
				Message: "The first heading of the body must be ##."})
		case lvl >= 5:
			fs = append(fs, Finding{Code: "heading_deep", Rule: 8, Level: LevelError, Line: l.N,
				Message: "Headings go no deeper than ####; restructure this ##### or ###### heading."})
		case lvl == 4:
			fs = append(fs, Finding{Code: "heading_h4", Rule: 8, Level: LevelWarning, Line: l.N,
				Message: "The style guide asks to avoid #### headings."})
		}
		first = false
		if headingLink.MatchString(text) {
			fs = append(fs, Finding{Code: "heading_link", Rule: 8, Level: LevelError, Line: l.N,
				Message: "Headings carry no links."})
		}
		if furtherReading.MatchString(text) {
			fs = append(fs, Finding{Code: "further_reading", Rule: 10, Level: LevelWarning, Line: l.N,
				Message: "Blog editors ask not to have a \"Further reading\" section; work the links into the text."})
		}
		if titleCased(text, proper) {
			fs = append(fs, Finding{Code: "heading_case", Rule: 8, Level: LevelWarning, Line: l.N,
				Message: fmt.Sprintf("Body headings are in sentence case: %q looks like title case.", text)})
		}
	}
	return fs
}

var furtherReading = regexp.MustCompile(`(?i)^(further|additional|more) (reading|resources)$`)

// titleCased reports a heading where most words after the first are
// capitalised ordinary words.
func titleCased(text string, proper map[string]bool) bool {
	ws := strings.Fields(maskCode(text))
	if len(ws) < 3 {
		return false
	}
	caps, eligible := 0, 0
	for _, w := range ws[1:] {
		w = strings.Trim(w, ".,:;!?()\"'")
		if runeLen(w) < 4 || proper[w] || properWords[w] || hasInnerCapOrDigit(w) || strings.ToUpper(w) == w {
			continue
		}
		eligible++
		if upperFirst(w) {
			caps++
		}
	}
	return caps >= 2 && caps*2 >= eligible
}

var (
	callout      = regexp.MustCompile(`\{\{[<%]\s*(note|caution|warning)\s*[%>]\}\}`)
	ghCallout    = regexp.MustCompile(`^\s*>\s*\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]`)
	promptLine   = regexp.MustCompile(`^\s*\$ `)
	shellLangs   = map[string]bool{"shell": true, "sh": true, "bash": true, "zsh": true, "console": true, "terminal": true}
	figureNumber = regexp.MustCompile(`(?i)\b(figure|fig\.)\s*\d+`)
)

// checkBlocks is rules 9, 11, 26 and the line rules of 13: callouts, code
// fences with a language and no prompt, no Mermaid, links and shortcodes on
// one line.
func checkBlocks(lines []mdLine) []Finding {
	var fs []Finding
	lang := ""
	for i, l := range lines {
		if l.Open {
			lang = strings.ToLower(l.Lang)
			switch {
			case lang == "":
				fs = append(fs, Finding{Code: "code_no_lang", Rule: 11, Level: LevelError, Line: l.N,
					Message: "Give the code block a language (```shell, ```yaml…)."})
			case lang == "mermaid":
				fs = append(fs, Finding{Code: "mermaid", Rule: 26, Level: LevelError, Line: l.N,
					Message: "Export the Mermaid diagram to SVG and keep its source in an HTML comment."})
			}
			continue
		}
		if l.Code {
			if !l.Fence && shellLangs[lang] && promptLine.MatchString(l.Text) {
				fs = append(fs, Finding{Code: "shell_prompt", Rule: 11, Level: LevelError, Line: l.N,
					Message: "Commands carry no \"$ \" prompt; put the output in a separate block."})
			}
			continue
		}
		if l.Comment {
			continue
		}
		s := maskCode(l.Text)
		if m := callout.FindStringSubmatch(s); m != nil {
			fs = append(fs, Finding{Code: "callout", Rule: 9, Level: LevelWarning, Line: l.N,
				Message: fmt.Sprintf("Blog posts do not use the %s shortcode; write it as a paragraph.", m[1])})
		}
		if m := ghCallout.FindStringSubmatch(s); m != nil {
			fs = append(fs, Finding{Code: "callout", Rule: 9, Level: LevelWarning, Line: l.N,
				Message: fmt.Sprintf("Blog posts do not use %s boxes; write it as a paragraph.", strings.ToLower(m[1]))})
		}
		if strings.Count(s, "{{<")+strings.Count(s, "{{%") > strings.Count(s, ">}}")+strings.Count(s, "%}}") {
			fs = append(fs, Finding{Code: "shortcode_split", Rule: 13, Level: LevelError, Line: l.N,
				Message: "A shortcode stays on one line."})
		}
		if open := strings.LastIndex(s, "["); open >= 0 && !strings.Contains(s[open:], "]") && i+1 < len(lines) {
			next := maskCode(lines[i+1].Text)
			if close := strings.Index(next, "]("); close >= 0 && !strings.Contains(next[:close], "[") {
				fs = append(fs, Finding{Code: "link_split", Rule: 13, Level: LevelError, Line: l.N,
					Message: "A Markdown link stays on one line."})
			}
		}
		if open := strings.LastIndex(s, "]("); open >= 0 && !strings.Contains(s[open:], ")") {
			fs = append(fs, Finding{Code: "link_split", Rule: 13, Level: LevelError, Line: l.N,
				Message: "A Markdown link stays on one line."})
		}
	}
	return fs
}

// checkWrapping is the length part of rule 13: prose lines over MaxLine.
func checkWrapping(lines []mdLine) []Finding {
	var long []int
	for _, l := range lines {
		if !l.prose() || runeLen(l.Text) <= MaxLine {
			continue
		}
		t := strings.TrimSpace(l.Text)
		if strings.HasPrefix(t, "|") || strings.HasPrefix(t, "{{") || strings.HasPrefix(t, "<") || mdRefDef.MatchString(l.Text) {
			continue
		}
		long = append(long, l.N)
	}
	if len(long) == 0 {
		return nil
	}
	return []Finding{{Code: "long_lines", Rule: 13, Level: LevelWarning, Line: long[0],
		Message: fmt.Sprintf("%d prose line(s) are longer than %d characters and could not be wrapped at a sentence end or comma; wrap them by hand.", len(long), MaxLine)}}
}

var (
	firstPersonPlural = regexp.MustCompile(`(?i)\b(we|us|our|ours|we've|we're|we'll)\b`)
	onBehalf          = regexp.MustCompile(`(?i)\b(on behalf of|as (the|a) (team|maintainers?|sig|wg|group|project))\b`)
)

// checkVoice is rule 14: "we" only for several authors or on behalf of a group.
func checkVoice(in Input, lines []mdLine) []Finding {
	if len(in.Authors) >= 2 {
		return nil
	}
	text := plainText(lines)
	n := len(firstPersonPlural.FindAllString(text, -1))
	if n == 0 {
		return nil
	}
	para := text
	if i := strings.Index(strings.TrimSpace(text), "\n\n"); i > 0 {
		para = strings.TrimSpace(text)[:i]
	}
	if onBehalf.MatchString(para) {
		return nil
	}
	return []Finding{{Code: "we_single_author", Rule: 14, Level: LevelWarning,
		Message: fmt.Sprintf("The post has one author but says \"we\" or \"our\" %d time(s); use \"I\", or say in the introduction on whose behalf you write.", n)}}
}

// checkSlug is rule 17.
func checkSlug(in Input, b Bundle) []Finding {
	var fs []Finding
	if !SlugPattern.MatchString(b.Slug) {
		fs = append(fs, Finding{Code: "slug_invalid", Rule: 17, Level: LevelError,
			Message: fmt.Sprintf("The slug %q must be lower-case letters and digits joined by single dashes.", b.Slug)})
	}
	if in.ReleaseMinor > 0 {
		if p := fmt.Sprintf("kubernetes-v1-%d-", in.ReleaseMinor); !strings.HasPrefix(b.Slug, p) {
			fs = append(fs, Finding{Code: "release_slug", Rule: 17, Level: LevelError,
				Message: fmt.Sprintf("A release feature blog's slug starts with %q.", p)})
		}
		if p := fmt.Sprintf("Kubernetes v1.%d: ", in.ReleaseMinor); !strings.HasPrefix(b.Title, p) {
			fs = append(fs, Finding{Code: "release_title", Rule: 23, Level: LevelError,
				Message: fmt.Sprintf("A release feature blog's title starts with %q.", p)})
		}
	}
	return fs
}

var githubLogin = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9]|-[A-Za-z0-9]){0,38}$`)

// checkAuthors is rule 19.
func checkAuthors(as []Author) []Finding {
	if len(as) == 0 {
		return []Finding{{Code: "no_author", Rule: 19, Level: LevelError, Message: "Add the author: name, GitHub login and affiliation."}}
	}
	var fs []Finding
	for i, a := range as {
		who := strings.TrimSpace(a.Name)
		if who == "" {
			who = fmt.Sprintf("author %d", i+1)
			fs = append(fs, Finding{Code: "author_name", Rule: 19, Level: LevelError, Message: fmt.Sprintf("The name of %s is empty.", who)})
		}
		if strings.TrimSpace(a.Affiliation) == "" {
			fs = append(fs, Finding{Code: "author_affiliation", Rule: 19, Level: LevelError,
				Message: fmt.Sprintf("Give the affiliation of %s, the company or group in brackets after the name.", who)})
		}
		if strings.ContainsAny(a.Name+a.Affiliation, "()[]\n") {
			fs = append(fs, Finding{Code: "author_chars", Rule: 19, Level: LevelError,
				Message: fmt.Sprintf("The name and affiliation of %s must not contain brackets or line breaks.", who)})
		}
		if l := strings.TrimSpace(a.GitHub); l != "" && !githubLogin.MatchString(l) {
			fs = append(fs, Finding{Code: "author_github", Rule: 19, Level: LevelError,
				Message: fmt.Sprintf("%q is not a GitHub login.", l)})
		} else if l == "" {
			fs = append(fs, Finding{Code: "author_no_github", Rule: 19, Level: LevelInfo,
				Message: fmt.Sprintf("%s has no GitHub login, so the name is not a link; posts usually link the author's GitHub profile.", who)})
		}
	}
	return fs
}

// canonicalAllowed is the level of a canonicalUrl target: fine for the
// contributor blog and the CNCF blog, a warning for any other https site
// (observed only for Kubernetes and CNCF project blogs), an error for a
// URL that is not absolute https.
func canonicalAllowed(raw string) Level {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return LevelError
	}
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if (h == "kubernetes.dev" || h == "k8s.dev") && strings.HasPrefix(u.Path, "/blog/") {
		return ""
	}
	if h == "cncf.io" && strings.HasPrefix(u.Path, "/blog/") {
		return ""
	}
	return LevelWarning
}

// checkCanonical is rules 2 and 20.
func checkCanonical(c string) []Finding {
	if c == "" {
		return nil
	}
	switch canonicalAllowed(c) {
	case LevelError:
		return []Finding{{Code: "canonical_invalid", Rule: 20, Level: LevelError,
			Message: "canonicalUrl must be the absolute https URL of the original."}}
	case LevelWarning:
		return []Finding{{Code: "canonical_third_party", Rule: 2, Level: LevelWarning,
			Message: "A mirror is allowed of the contributor blog and the CNCF blog; mirrors of other Kubernetes or CNCF project blogs are accepted only case by case, and a company blog is rejected."}}
	}
	return nil
}

var mdRefImage = regexp.MustCompile(`!\[[^\]\n]*\]\[[^\]\n]*\]`)

var rasterExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true}

// diagramName guesses a drawing from its file name.
var diagramName = regexp.MustCompile(`(?i)(diagram|chart|graph|schema|architecture|flow|topology|overview)`)

// The soft image limits (rule 29); ours, not upstream.
const (
	MaxImageBytes = 500 * 1024
	MaxImageWidth = 2000
)

// checkImages is rules 24 to 29.
func checkImages(in Input, b Bundle, lines []mdLine) []Finding {
	var fs []Finding
	if len(b.Files) == 0 {
		return nil
	}
	inBundle := map[string]bool{}
	for _, f := range b.Files[1:] {
		inBundle[path.Base(f.Path)] = true
	}
	for _, l := range lines {
		if !l.prose() {
			continue
		}
		s := maskCode(l.Text)
		if mdImage.MatchString(s) || htmlImg.MatchString(s) || mdRefImage.MatchString(s) {
			fs = append(fs, Finding{Code: "image_markdown", Rule: 24, Level: LevelWarning, Line: l.N,
				Message: "Insert images with the figure shortcode, not as Markdown or HTML images."})
		}
		if !strings.Contains(s, "{{< figure") {
			continue
		}
		src, alt, caption := "", "", ""
		if m := figureSrc.FindStringSubmatch(s); m != nil {
			src = m[1]
		}
		if m := figureAlt.FindStringSubmatch(s); m != nil {
			alt = m[1]
		}
		if m := figureCap.FindStringSubmatch(s); m != nil {
			caption = m[1]
		}
		switch {
		case isRemote(src):
			fs = append(fs, Finding{Code: "image_remote", Rule: 27, Level: LevelError, Line: l.N,
				Message: fmt.Sprintf("The image %s is linked from another site; images are uploaded with the post.", src)})
		case !inBundle[src]:
			fs = append(fs, Finding{Code: "image_missing", Rule: 27, Level: LevelError, Line: l.N,
				Message: fmt.Sprintf("The image %q is not among the article's images.", src)})
		}
		if strings.TrimSpace(alt) == "" {
			fs = append(fs, Finding{Code: "image_alt", Rule: 24, Level: LevelError, Line: l.N,
				Message: fmt.Sprintf("Give the image %q alt text that describes it.", src)})
		}
		if figureNumber.MatchString(caption) || figureNumber.MatchString(alt) && strings.HasPrefix(strings.ToLower(alt), "fig") {
			fs = append(fs, Finding{Code: "figure_number", Rule: 28, Level: LevelError, Line: l.N,
				Message: "Figures are not numbered; drop \"Figure N\" from the caption."})
		}
	}
	for _, l := range lines {
		if l.prose() && figureNumber.MatchString(l.Text) && strings.HasPrefix(strings.ToLower(strings.TrimLeft(l.Text, "*_ ")), "fig") {
			fs = append(fs, Finding{Code: "figure_number", Rule: 28, Level: LevelError, Line: l.N,
				Message: "Figures are not numbered; drop the \"Figure N\" line."})
		}
	}
	for _, f := range b.Files[1:] {
		var img Image
		for _, i := range in.Images {
			if i.Name == f.Source {
				img = i
			}
		}
		name := path.Base(f.Path)
		ext := strings.ToLower(path.Ext(name))
		if rasterExt[ext] && (img.Diagram || diagramName.MatchString(name)) {
			fs = append(fs, Finding{Code: "raster_diagram", Rule: 25, Level: LevelWarning,
				Message: fmt.Sprintf("%s looks like a diagram; diagrams and charts go as SVG, and a raster one may be sent back.", name)})
		}
		if img.Size > MaxImageBytes || img.Width > MaxImageWidth {
			fs = append(fs, Finding{Code: "image_large", Rule: 29, Level: LevelWarning,
				Message: fmt.Sprintf("%s is %d KB and %d px wide; keep images under %d KB and %d px.", name, img.Size/1024, img.Width, MaxImageBytes/1024, MaxImageWidth)})
		}
	}
	return fs
}

// CheckBundle checks the files themselves (rules 15, 17, 18, 19, 21): the
// path, and a front matter with exactly the submission's fields.
func CheckBundle(b Bundle) []Finding {
	var fs []Finding
	root := b.Blog.Root(b.Year)
	single := root + "/" + b.Slug + ".md"
	bundle := root + "/" + b.Slug + "/index.md"
	if b.Year < 2000 {
		fs = append(fs, Finding{Code: "path_year", Rule: 15, Level: LevelError, Message: "The year folder is missing."})
	}
	if b.IndexPath != single && b.IndexPath != bundle || (len(b.Files) > 1 && b.IndexPath != bundle) {
		fs = append(fs, Finding{Code: "path", Rule: 15, Level: LevelError,
			Message: fmt.Sprintf("The post goes to %s, or %s when it has images.", single, bundle)})
	}
	var fm map[string]any
	if err := yaml.Unmarshal([]byte(b.FrontMatter), &fm); err != nil {
		return append(fs, Finding{Code: "front_matter_yaml", Rule: 18, Level: LevelError, Message: "The front matter is not valid YAML: " + err.Error()})
	}
	want := map[string]bool{"layout": true, "title": true, "draft": true, "slug": true, "author": true}
	if b.Canonical != "" {
		want["canonicalUrl"] = true
	}
	for k := range fm {
		if !want[k] {
			fs = append(fs, Finding{Code: "front_matter_field", Rule: 18, Level: LevelError,
				Message: fmt.Sprintf("The submission's front matter has no %q field.", k)})
		}
	}
	for k := range want {
		if _, ok := fm[k]; !ok {
			fs = append(fs, Finding{Code: "front_matter_missing", Rule: 18, Level: LevelError,
				Message: fmt.Sprintf("The front matter needs %q.", k)})
		}
	}
	if fm["layout"] != nil && fm["layout"] != "blog" {
		fs = append(fs, Finding{Code: "front_matter_layout", Rule: 18, Level: LevelError, Message: "layout is \"blog\"."})
	}
	if fm["draft"] != nil && fm["draft"] != true {
		fs = append(fs, Finding{Code: "front_matter_draft", Rule: 18, Level: LevelError, Message: "The submission has draft: true."})
	}
	if t, _ := fm["title"].(string); t != "" && t != TitleCase(t) {
		fs = append(fs, Finding{Code: "title_case", Rule: 18, Level: LevelError,
			Message: fmt.Sprintf("The title is in title case: %q.", TitleCase(t))})
	} else if t == "" {
		fs = append(fs, Finding{Code: "title_empty", Rule: 18, Level: LevelError, Message: "The post needs a title."})
	}
	if s, _ := fm["slug"].(string); s != b.Slug {
		fs = append(fs, Finding{Code: "front_matter_slug", Rule: 17, Level: LevelError, Message: "The slug equals the file or folder name."})
	}
	if !strings.Contains(b.FrontMatter, "\nauthor: >\n") {
		fs = append(fs, Finding{Code: "author_form", Rule: 19, Level: LevelError, Message: "author uses the folded form \"author: >\"."})
	}
	return fs
}
