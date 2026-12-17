package k8sblog

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// mdLine is one line of a Markdown body with what the scanner knows of it.
type mdLine struct {
	Text    string
	N       int    // 1-based
	Code    bool   // inside a fenced block, the fences included
	Fence   bool   // an opening or closing fence
	Open    bool   // the opening fence
	Lang    string // the info string's first word, on the opening fence
	Comment bool   // inside an HTML comment
}

// scan splits a body into lines and marks fenced code and HTML comments.
func scan(body string) []mdLine {
	raw := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	out := make([]mdLine, 0, len(raw))
	var fenceChar byte
	fenceLen := 0
	inComment := false
	for i, t := range raw {
		l := mdLine{Text: t, N: i + 1}
		trim := strings.TrimLeft(t, " ")
		indent := len(t) - len(trim)
		switch {
		case fenceLen > 0:
			l.Code = true
			if indent < 4 && strings.HasPrefix(trim, strings.Repeat(string(fenceChar), fenceLen)) && strings.Trim(trim, string(fenceChar)+" \t") == "" {
				l.Fence = true
				fenceLen = 0
			}
		case inComment:
			l.Comment = true
			if strings.Contains(t, "-->") {
				inComment = false
			}
		default:
			if c, n := fenceOf(trim); n > 0 && indent < 4 {
				l.Code, l.Fence, l.Open = true, true, true
				fenceChar, fenceLen = c, n
				info := strings.TrimSpace(trim[n:])
				if f := strings.Fields(info); len(f) > 0 {
					l.Lang = strings.Trim(f[0], "{}.")
				}
			} else if strings.HasPrefix(trim, "<!--") {
				l.Comment = true
				inComment = !strings.Contains(trim[4:], "-->")
			}
		}
		out = append(out, l)
	}
	return out
}

// fenceOf returns the fence character and length when s opens a fence.
func fenceOf(s string) (byte, int) {
	for _, c := range []byte{'`', '~'} {
		n := 0
		for n < len(s) && s[n] == c {
			n++
		}
		if n >= 3 {
			if c == '`' && strings.Contains(s[n:], "`") {
				return 0, 0
			}
			return c, n
		}
	}
	return 0, 0
}

// prose reports a line whose inline content the checks read.
func (l mdLine) prose() bool { return !l.Code && !l.Comment }

// heading returns the level and text of an ATX heading line, or 0.
func heading(s string) (int, string) {
	t := strings.TrimLeft(s, " ")
	if len(s)-len(t) > 3 {
		return 0, ""
	}
	n := 0
	for n < len(t) && t[n] == '#' {
		n++
	}
	if n == 0 || n > 6 || (n < len(t) && t[n] != ' ' && t[n] != '\t') {
		return 0, ""
	}
	text := strings.TrimSpace(t[n:])
	text = strings.TrimSpace(strings.TrimRight(text, "#"))
	return n, text
}

var codeSpan = regexp.MustCompile("`+[^`\n]*`+")

// maskCode blanks inline code spans, keeping offsets, so the link and word
// rules do not read code as prose.
func maskCode(s string) string {
	return codeSpan.ReplaceAllStringFunc(s, func(m string) string { return strings.Repeat(" ", len(m)) })
}

// The inline Markdown forms the builder and the checks read.
var (
	mdImage      = regexp.MustCompile(`!\[([^\]\n]*)\]\(\s*<?([^)\s>]+)>?(?:\s+"([^"]*)")?\s*\)`)
	mdLink       = regexp.MustCompile(`(^|[^!])\[([^\]\n]*)\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	mdRefDef     = regexp.MustCompile(`^\s{0,3}\[([^\]]+)\]:\s*<?(\S+?)>?(\s.*)?$`)
	htmlImg      = regexp.MustCompile(`(?i)<img\s[^>]*>`)
	htmlAttr     = regexp.MustCompile(`(?i)\b(src|alt|title)\s*=\s*("([^"]*)"|'([^']*)')`)
	htmlAnchor   = regexp.MustCompile(`(?i)<a\s`)
	targetAttr   = regexp.MustCompile(`(?i)\btarget\s*=`)
	shortcode    = regexp.MustCompile(`\{\{[<%]\s*/?\s*([a-zA-Z_][\w-]*)`)
	figureAlt    = regexp.MustCompile(`\balt="([^"]*)"`)
	figureSrc    = regexp.MustCompile(`\bsrc="([^"]*)"`)
	figureCap    = regexp.MustCompile(`\bcaption="([^"]*)"`)
	wordRE       = regexp.MustCompile(`[\p{L}][\p{L}\p{M}'’-]*`)
	shortcodeAll = regexp.MustCompile(`\{\{[<%].*?[%>]\}\}`)
	htmlTag      = regexp.MustCompile(`<[^>]+>`)
	bareURL      = regexp.MustCompile(`https?://\S+`)
)

// link is one Markdown link of the body.
type link struct {
	Text, URL string
	Line      int
}

// links returns the Markdown links (not images) and reference definitions
// of the prose lines.
func links(lines []mdLine) []link {
	var out []link
	for _, l := range lines {
		if !l.prose() {
			continue
		}
		s := maskCode(l.Text)
		if m := mdRefDef.FindStringSubmatch(s); m != nil {
			out = append(out, link{Text: m[1], URL: m[2], Line: l.N})
			continue
		}
		for _, m := range mdLink.FindAllStringSubmatch(s, -1) {
			out = append(out, link{Text: m[2], URL: m[3], Line: l.N})
		}
	}
	return out
}

// plainText returns the prose of the body without code, comments, URLs,
// shortcodes and Markdown syntax, for the language and wording rules.
func plainText(lines []mdLine) string {
	var b strings.Builder
	for _, l := range lines {
		if !l.prose() {
			continue
		}
		s := maskCode(l.Text)
		s = mdImage.ReplaceAllString(s, " ")
		s = mdLink.ReplaceAllString(s, "$1$2")
		if mdRefDef.MatchString(s) {
			continue
		}
		s = shortcodeAll.ReplaceAllString(s, " ")
		s = htmlTag.ReplaceAllString(s, " ")
		s = bareURL.ReplaceAllString(s, " ")
		b.WriteString(s)
		b.WriteByte('\n')
	}
	return b.String()
}

// words returns the words of a text.
func words(s string) []string { return wordRE.FindAllString(s, -1) }

// runeLen is the length of s in characters.
func runeLen(s string) int { return utf8.RuneCountInString(s) }

// upperFirst reports a word that starts with an upper-case letter.
func upperFirst(w string) bool {
	r, _ := utf8.DecodeRuneInString(w)
	return unicode.IsUpper(r)
}
