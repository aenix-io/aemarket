package content

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Finding levels: a warning is something the rules forbid or a destination
// refuses, a note is worth a look. Neither blocks anything: the owner
// decides what to change.
const (
	LevelWarning = "warning"
	LevelNote    = "note"
)

// Finding is one thing the readiness checks found in a text.
type Finding struct {
	Code    string `json:"code"`
	Level   string `json:"level"`
	Line    int    `json:"line,omitempty"`
	Text    string `json:"text,omitempty"`
	Message string `json:"message"`
	// Destinations are those the finding is about; empty for all.
	Destinations []string `json:"destinations,omitempty"`
}

var (
	headingRe     = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	inlineCodeRe  = regexp.MustCompile("`[^`\n]*`")
	linkTargetRe  = regexp.MustCompile(`\]\([^)\n]*\)`)
	bareURLRe     = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)
	htmlCommentRe = regexp.MustCompile(`<!--.*?-->`)
	calloutRe     = regexp.MustCompile(`\{\{[<%]\s*(note|caution|warning)\b`)
	headingLinkRe = regexp.MustCompile(`\[[^\]]*\]\([^)]*\)`)
	listMarkRe    = regexp.MustCompile(`^\s*(?:[-*+]|\d+\.)\s`)
	sentenceEndRe = regexp.MustCompile(`[.!?…]+(?:["»)\]]*)(?:\s+|$)`)
)

// Check runs the readiness checks on one language version of an article
// with the images on file. The findings come in the order of the text,
// one per place: a finding shared by several destinations names them all.
func Check(lang, text string, images map[string]Image) []Finding {
	var out []Finding
	lines := proseLines(text)
	titleLine := 0
	for _, l := range lines {
		if strings.TrimSpace(l.text) != "" {
			titleLine = l.no
			break
		}
	}
	title := TitleOf(text)
	dests := DestinationsFor(lang)

	// images
	for _, im := range Images(text) {
		if strings.TrimSpace(im.Alt) == "" {
			out = append(out, Finding{Code: "imageNoAlt", Level: LevelWarning, Line: im.Line, Text: im.Src,
				Message: "This image has no alt text; most destinations require it."})
		}
		if LocalImage(im.Src) {
			name := CleanImageName(im.Src)
			if _, ok := images[name]; !ok {
				out = append(out, Finding{Code: "imageMissing", Level: LevelWarning, Line: im.Line, Text: im.Src,
					Message: "No picture is stored under this name; paste or drop the picture again."})
			}
			ext := strings.TrimPrefix(strings.ToLower(path.Ext(im.Src)), ".")
			for _, d := range dests {
				if d.ImageTypes != nil && !slices.Contains(d.ImageTypes, ext) {
					out = append(out, Finding{Code: "imageType", Level: LevelWarning, Line: im.Line, Text: im.Src,
						Message: fmt.Sprintf("%s takes only %s pictures.", d.Label, strings.ToUpper(strings.Join(d.ImageTypes, " and "))), Destinations: []string{d.ID}})
				}
				if d.NoImages {
					out = append(out, Finding{Code: "imageNotTaken", Level: LevelWarning, Line: im.Line, Text: im.Src,
						Message: fmt.Sprintf("%s takes no pictures in the text; give a link instead.", d.Label), Destinations: []string{d.ID}})
				}
			}
		}
	}

	// the title
	tlen := utf8.RuneCountInString(title)
	for _, d := range dests {
		if d.TitleMax > 0 && tlen > d.TitleMax {
			out = append(out, Finding{Code: "titleTooLong", Level: LevelWarning, Line: titleLine, Text: title,
				Message: fmt.Sprintf("The title has %d characters; %s takes at most %d.", tlen, d.Label, d.TitleMax), Destinations: []string{d.ID}})
		}
	}

	// headings below the title
	levels := map[int]int{} // level -> first line
	for _, l := range lines {
		m := headingRe.FindStringSubmatch(l.text)
		if m == nil || l.no == titleLine {
			continue
		}
		lv := len(m[1])
		if _, ok := levels[lv]; !ok {
			levels[lv] = l.no
		}
		for _, d := range dests {
			switch {
			case d.NoMarkdownHeadings:
				out = append(out, Finding{Code: "headingMarkup", Level: LevelWarning, Line: l.no, Text: l.text,
					Message: fmt.Sprintf("%s has its own markup: a subheading is a line that starts with \"++ \".", d.Label), Destinations: []string{d.ID}})
			case d.NoH1 && lv == 1:
				out = append(out, Finding{Code: "headingH1", Level: LevelWarning, Line: l.no, Text: l.text,
					Message: "A level-1 heading inside the text: this site makes the title the only level-1 heading, so sections start at ##.", Destinations: []string{d.ID}})
			case d.MaxLevel > 0 && lv > d.MaxLevel:
				out = append(out, Finding{Code: "headingTooDeep", Level: LevelWarning, Line: l.no, Text: l.text,
					Message: fmt.Sprintf("A level-%d heading: this site takes headings down to level %d.", lv, d.MaxLevel), Destinations: []string{d.ID}})
			}
			if d.K8s && headingLinkRe.MatchString(m[2]) {
				out = append(out, Finding{Code: "headingLink", Level: LevelWarning, Line: l.no, Text: l.text,
					Message: "A link inside a heading: the Kubernetes blog takes none.", Destinations: []string{d.ID}})
			}
			if d.K8s && strings.EqualFold(strings.TrimSpace(m[2]), "further reading") {
				out = append(out, Finding{Code: "furtherReading", Level: LevelNote, Line: l.no, Text: l.text,
					Message: "The Kubernetes blog's editors ask to remove a \"Further reading\" section.", Destinations: []string{d.ID}})
			}
		}
	}
	used := make([]int, 0, len(levels))
	for lv := range levels {
		used = append(used, lv)
	}
	sort.Ints(used)
	for _, d := range dests {
		if d.Levels > 0 && len(used) > d.Levels {
			lv := used[d.Levels]
			out = append(out, Finding{Code: "headingLevels", Level: LevelWarning, Line: levels[lv],
				Message: fmt.Sprintf("The text uses %d heading levels; %s takes %d (sections and subsections).", len(used), d.Label, d.Levels), Destinations: []string{d.ID}})
		}
	}

	// the destinations' content rules
	for _, l := range lines {
		for _, d := range dests {
			if d.NoEmoji && hasEmoji(l.text) {
				out = append(out, Finding{Code: "emoji", Level: LevelWarning, Line: l.no, Text: strings.TrimSpace(l.text),
					Message: fmt.Sprintf("%s posts carry no emoji.", d.Label), Destinations: []string{d.ID}})
			}
			if d.K8s && calloutRe.MatchString(l.text) {
				out = append(out, Finding{Code: "callout", Level: LevelNote, Line: l.no, Text: strings.TrimSpace(l.text),
					Message: "The Kubernetes blog asks for no note, caution or warning boxes.", Destinations: []string{d.ID}})
			}
		}
	}

	// the owner's words and short sentences, in Russian prose
	if lang == "ru" {
		out = append(out, checkWords(lines)...)
		out = append(out, shortSentences(lines, titleLine)...)
	}
	return merge(out)
}

// prose strips what is not prose from a line: inline code, link targets,
// addresses and HTML comments, so a word inside them is not flagged.
func prose(s string) string {
	for _, re := range []*regexp.Regexp{inlineCodeRe, linkTargetRe, bareURLRe, htmlCommentRe} {
		s = re.ReplaceAllStringFunc(s, func(m string) string { return strings.Repeat(" ", utf8.RuneCountInString(m)) })
	}
	return s
}

func checkWords(lines []line) []Finding {
	var out []Finding
	for _, l := range lines {
		t := prose(l.text)
		for _, m := range russianMatchers {
			for _, loc := range m.re.FindAllStringSubmatchIndex(t, -1) {
				out = append(out, Finding{Code: "word", Level: m.rule.Level, Line: l.no, Text: t[loc[2]:loc[3]], Message: m.rule.Message})
			}
		}
	}
	return out
}

// shortSentences lists the sentences of fewer than seven words in
// paragraphs: the rules ask to check each for its subject, predicate and
// object.
func shortSentences(lines []line, titleLine int) []Finding {
	var out []Finding
	for _, l := range lines {
		t := strings.TrimSpace(l.text)
		if t == "" || l.no == titleLine || headingRe.MatchString(t) || listMarkRe.MatchString(t) ||
			strings.HasPrefix(t, ">") || strings.HasPrefix(t, "|") || strings.HasPrefix(t, "![") ||
			strings.HasPrefix(t, "<") || strings.HasPrefix(t, "{{") || strings.HasPrefix(t, "---") {
			continue
		}
		t = prose(t)
		start := 0
		ends := sentenceEndRe.FindAllStringIndex(t, -1)
		if len(ends) == 0 || ends[len(ends)-1][1] < len(t) {
			ends = append(ends, []int{len(t), len(t)})
		}
		for _, e := range ends {
			s := strings.TrimSpace(t[start:e[1]])
			start = e[1]
			n := countWords(s)
			if n > 0 && n < 7 {
				out = append(out, Finding{Code: "shortSentence", Level: LevelNote, Line: l.no, Text: s,
					Message: fmt.Sprintf("A sentence of %d words: check that it has its subject, predicate and object.", n)})
			}
		}
	}
	return out
}

func countWords(s string) int {
	n := 0
	in := false
	for _, r := range s {
		w := unicode.IsLetter(r) || unicode.IsDigit(r)
		if w && !in {
			n++
		}
		in = w || (in && (r == '-' || r == '\''))
	}
	return n
}

func hasEmoji(s string) bool {
	for _, r := range s {
		if r >= 0x1F300 && r <= 0x1FAFF || r >= 0x2600 && r <= 0x27BF || r >= 0x1F000 && r <= 0x1F2FF {
			return true
		}
	}
	return false
}

// merge folds the findings of several destinations about the same place
// into one and orders them by line.
func merge(fs []Finding) []Finding {
	type key struct {
		code, text, msg string
		line            int
	}
	idx := map[key]int{}
	var out []Finding
	for _, f := range fs {
		msg := f.Message
		if len(f.Destinations) > 0 && f.Code != "imageType" && f.Code != "titleTooLong" && f.Code != "headingLevels" && f.Code != "emoji" {
			msg = ""
		}
		k := key{f.Code, f.Text, msg, f.Line}
		if i, ok := idx[k]; ok {
			for _, d := range f.Destinations {
				if !slices.Contains(out[i].Destinations, d) {
					out[i].Destinations = append(out[i].Destinations, d)
				}
			}
			continue
		}
		idx[k] = len(out)
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return out
}
