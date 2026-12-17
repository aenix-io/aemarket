package pdimport

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// HTML from Pipedrive: notes and activity notes become Markdown, mail
// bodies are kept as HTML with everything active stripped and get a plain
// text twin.

var (
	spaces     = regexp.MustCompile(`[ \t\r\n\f\v\x{00a0}]+`)
	blankLines = regexp.MustCompile(`\n{3,}`)
	lineTrail  = regexp.MustCompile(`[ \t]+\n`)
	lineLead   = regexp.MustCompile(`\n[ \t]+`)
)

// skipped are the elements whose content is never shown.
var skipped = map[string]bool{"script": true, "style": true, "head": true, "title": true, "template": true,
	"noscript": true, "iframe": true, "object": true, "embed": true, "svg": true, "math": true}

// blocks are the elements that stand on lines of their own.
var blocks = map[string]bool{"p": true, "div": true, "section": true, "article": true, "header": true, "footer": true,
	"blockquote": true, "table": true, "tr": true, "pre": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "ul": true, "ol": true, "hr": true}

// mdWriter builds Markdown with paragraphs, emphasis, links and list
// indentation. Links are written into a buffer of their own, so the text
// can be wrapped in [text](href) when the link closes.
type mdWriter struct {
	bufs []*bytes.Buffer
	// pending is the whitespace owed before the next text: 0 none, 1 a
	// space, 2 a line break, 3 a paragraph break.
	pending int
	// noSpace swallows the space owed right after an opening marker.
	noSpace bool
	lists   []listState
	links   []string
	// marks are the open emphasis markers and where each ends in its
	// buffer, so an empty one can be taken back.
	marks []mark
}

type listState struct {
	ordered bool
	n       int
}

type mark struct {
	text string
	end  int
	buf  *bytes.Buffer
}

func (w *mdWriter) owe(n int) {
	if n == 1 && w.noSpace {
		return
	}
	if n > w.pending {
		w.pending = n
	}
}

// brk owes a line break, or a paragraph break after another one.
func (w *mdWriter) brk() {
	if w.pending >= 2 {
		w.owe(3)
	} else {
		w.owe(2)
	}
}

func (w *mdWriter) out() *bytes.Buffer { return w.bufs[len(w.bufs)-1] }

// write emits text, first paying the whitespace owed (nothing is owed at
// the very start).
func (w *mdWriter) write(s string) {
	o := w.out()
	if o.Len() > 0 {
		switch w.pending {
		case 1:
			o.WriteString(" ")
		case 2:
			o.WriteString("\n")
		case 3:
			o.WriteString("\n\n")
		}
	}
	w.pending, w.noSpace = 0, false
	o.WriteString(s)
}

func (w *mdWriter) open(marker string) {
	w.write(marker)
	w.marks = append(w.marks, mark{text: marker, end: w.out().Len(), buf: w.out()})
	w.noSpace = true
}

func (w *mdWriter) close(marker string) {
	if n := len(w.marks); n > 0 && w.marks[n-1].text == marker {
		m := w.marks[n-1]
		w.marks = w.marks[:n-1]
		if m.buf == w.out() && m.end == m.buf.Len() { // nothing inside: take it back
			m.buf.Truncate(m.end - len(marker))
			w.noSpace = false
			return
		}
	}
	space := w.pending == 1
	if space {
		w.pending = 0
	}
	_, _ = w.out().WriteString(marker)
	w.noSpace = false
	if space {
		w.owe(1)
	}
}

// handler receives the visible parts of an HTML document.
type handler interface {
	text(t string)
	start(tok html.Token)
	end(name string)
}

// walk feeds a document to h, leaving out the elements of hidden with
// everything inside them; whitespace runs are collapsed to one space.
func walk(s string, hidden map[string]bool, h handler) {
	z := html.NewTokenizer(strings.NewReader(s))
	skip := 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return
		}
		tok := z.Token()
		switch tt {
		case html.TextToken:
			if skip == 0 {
				h.text(spaces.ReplaceAllString(tok.Data, " "))
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			switch {
			case hidden[tok.Data]:
				if tt == html.StartTagToken {
					skip++
				}
			case skip == 0:
				h.start(tok)
			}
		case html.EndTagToken:
			switch {
			case hidden[tok.Data]:
				if skip > 0 {
					skip--
				}
			case skip == 0:
				h.end(tok.Data)
			}
		}
	}
}

// words writes a collapsed text run, keeping the spaces at its edges as
// owed whitespace.
func words(text string, owe func(int), write func(string)) {
	if strings.TrimSpace(text) == "" {
		if text != "" {
			owe(1)
		}
		return
	}
	if strings.HasPrefix(text, " ") {
		owe(1)
	}
	write(strings.TrimSpace(text))
	if strings.HasSuffix(text, " ") {
		owe(1)
	}
}

// HTMLToMarkdown converts a note's HTML to Markdown: paragraphs and line
// breaks, bold, italics, links, lists and headings are kept; every other
// tag is dropped with its text kept (scripts and styles with theirs);
// entities are decoded.
func HTMLToMarkdown(s string) string {
	if !strings.ContainsAny(s, "<&") {
		return strings.TrimSpace(s)
	}
	w := &mdWriter{bufs: []*bytes.Buffer{{}}}
	walk(s, skipped, w)
	for len(w.bufs) > 1 { // an unclosed link keeps its text
		w.closeLink()
	}
	return tidy(w.bufs[0].String())
}

func (w *mdWriter) text(t string) { words(t, w.owe, w.write) }

func (w *mdWriter) start(tok html.Token) {
	name := tok.Data
	switch name {
	case "br":
		w.brk()
	case "b", "strong":
		w.open("**")
	case "i", "em":
		w.open("_")
	case "a":
		w.write("") // the break owed before the link goes outside it
		w.links = append(w.links, attr(tok, "href"))
		w.bufs = append(w.bufs, &bytes.Buffer{})
		w.noSpace = true
	case "li":
		w.owe(2)
		indent := strings.Repeat("  ", max(len(w.lists)-1, 0))
		marker := "- "
		if n := len(w.lists); n > 0 && w.lists[n-1].ordered {
			w.lists[n-1].n++
			marker = strconv.Itoa(w.lists[n-1].n) + ". "
		}
		w.write(indent + marker)
		w.noSpace = true
	case "ul", "ol":
		w.listBreak()
		w.lists = append(w.lists, listState{ordered: name == "ol"})
	case "h1", "h2", "h3", "h4", "h5", "h6":
		w.owe(3)
		w.write(strings.Repeat("#", int(name[1]-'0')) + " ")
		w.noSpace = true
	default:
		if blocks[name] {
			w.owe(3)
		}
	}
}

func (w *mdWriter) end(name string) {
	switch name {
	case "b", "strong":
		w.close("**")
	case "i", "em":
		w.close("_")
	case "a":
		if len(w.bufs) > 1 {
			w.closeLink()
		}
	case "ul", "ol":
		if len(w.lists) > 0 {
			w.lists = w.lists[:len(w.lists)-1]
		}
		w.listBreak()
	case "li":
		w.owe(2)
	default:
		if blocks[name] {
			w.owe(3)
		}
	}
}

// listBreak is a paragraph around a top-level list, a line around a
// nested one.
func (w *mdWriter) listBreak() {
	if len(w.lists) == 0 {
		w.owe(3)
	} else {
		w.owe(2)
	}
}

// closeLink writes the innermost link into the buffer around it.
func (w *mdWriter) closeLink() {
	text := strings.TrimSpace(w.out().String())
	href := w.links[len(w.links)-1]
	w.bufs, w.links = w.bufs[:len(w.bufs)-1], w.links[:len(w.links)-1]
	space := w.pending == 1
	w.pending = 0
	switch {
	case href == "" || !safeURL(href, false):
		if text != "" {
			w.write(text)
		}
	case text == "":
		w.write("<" + href + ">")
	default:
		w.write("[" + text + "](" + href + ")")
	}
	if space {
		w.owe(1)
	}
}

// tidy trims the spaces around line ends and squeezes blank lines.
func tidy(s string) string {
	s = lineTrail.ReplaceAllString(s, "\n")
	s = blankLines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

func attr(t html.Token, key string) string {
	for _, a := range t.Attr {
		if a.Key == key {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

// dropped are the elements a mail body loses with their content.
var dropped = map[string]bool{"script": true, "style": true, "head": true, "title": true, "template": true,
	"noscript": true, "iframe": true, "frame": true, "frameset": true, "object": true, "embed": true, "applet": true,
	"form": true, "button": true, "select": true, "textarea": true}

// unwrapped are the elements a mail body loses while keeping their
// content: the document's frame and the tags that load or act.
var unwrapped = map[string]bool{"html": true, "body": true, "meta": true, "link": true, "base": true, "input": true}

// urlAttrs hold addresses that must not run code.
var urlAttrs = map[string]bool{"href": true, "src": true, "action": true, "formaction": true, "background": true,
	"poster": true, "srcset": true, "xlink:href": true, "lowsrc": true, "dynsrc": true}

// SanitizeMail makes a mail body safe to show: scripts, styles, frames,
// forms and the head are removed with their content, the document frame
// and loading tags are unwrapped, event attributes (on*) and addresses with
// javascript:, vbscript: or data: other than images are dropped, comments
// go. imageSrc, when set, rewrites an image's address (an inline image
// moved into the blob store); it returns the address unchanged otherwise.
func SanitizeMail(s string, imageSrc func(src string) string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	skip := 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		tok := z.Token()
		switch tt {
		case html.CommentToken, html.DoctypeToken:
			continue
		case html.TextToken:
			if skip == 0 {
				b.WriteString(html.EscapeString(tok.Data))
			}
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			name := tok.Data
			if dropped[name] {
				switch tt {
				case html.StartTagToken:
					skip++
				case html.EndTagToken:
					if skip > 0 {
						skip--
					}
				}
				continue
			}
			if skip > 0 || unwrapped[name] {
				continue
			}
			if tt != html.EndTagToken {
				tok.Attr = cleanAttrs(tok, imageSrc)
			}
			b.WriteString(tok.String())
		}
	}
	return strings.TrimSpace(b.String())
}

func cleanAttrs(tok html.Token, imageSrc func(string) string) []html.Attribute {
	var out []html.Attribute
	for _, a := range tok.Attr {
		key := strings.ToLower(a.Key)
		if strings.HasPrefix(key, "on") || key == "formaction" || key == "action" {
			continue
		}
		if urlAttrs[key] && !safeURL(a.Val, tok.Data == "img" && key == "src") {
			continue
		}
		if tok.Data == "img" && key == "src" && imageSrc != nil {
			a.Val = imageSrc(a.Val)
		}
		if key == "style" && strings.Contains(strings.ToLower(a.Val), "expression(") {
			continue
		}
		out = append(out, a)
	}
	return out
}

// safeURL refuses script addresses; data: only for an image's source.
func safeURL(v string, image bool) bool {
	u := strings.ToLower(strings.Join(strings.Fields(v), ""))
	switch {
	case strings.HasPrefix(u, "javascript:"), strings.HasPrefix(u, "vbscript:"):
		return false
	case strings.HasPrefix(u, "data:"):
		return image && strings.HasPrefix(u, "data:image/")
	}
	return true
}

// textWriter builds the plain text of a mail body.
type textWriter struct {
	b       strings.Builder
	pending int
	hrefs   []string
	starts  []int
}

func (w *textWriter) owe(n int) {
	if n > w.pending {
		w.pending = n
	}
}

func (w *textWriter) write(t string) {
	if w.b.Len() > 0 {
		w.b.WriteString([...]string{"", " ", "\n", "\n\n"}[w.pending])
	}
	w.pending = 0
	w.b.WriteString(t)
}

func (w *textWriter) text(t string) { words(t, w.owe, w.write) }

func (w *textWriter) start(tok html.Token) {
	switch name := tok.Data; name {
	case "br":
		if w.pending >= 2 {
			w.owe(3)
		} else {
			w.owe(2)
		}
	case "li":
		w.owe(2)
		w.write("- ")
	case "td", "th":
		w.owe(1)
	case "a":
		w.hrefs = append(w.hrefs, attr(tok, "href"))
		w.starts = append(w.starts, w.b.Len())
	default:
		if blocks[name] {
			w.owe(2)
		}
	}
}

func (w *textWriter) end(name string) {
	switch name {
	case "a":
		if len(w.hrefs) == 0 {
			return
		}
		href, start := w.hrefs[len(w.hrefs)-1], w.starts[len(w.starts)-1]
		w.hrefs, w.starts = w.hrefs[:len(w.hrefs)-1], w.starts[:len(w.starts)-1]
		text := strings.TrimSpace(w.b.String()[min(start, w.b.Len()):])
		if strings.HasPrefix(href, "http") && href != text {
			w.b.WriteString(" (" + href + ")")
		}
	case "p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "table", "ul", "ol", "pre":
		w.owe(3)
	case "li", "tr", "hr":
		w.owe(2)
	}
}

// hiddenText are the elements whose content a plain text leaves out.
var hiddenText = func() map[string]bool {
	m := map[string]bool{}
	for k := range skipped {
		m[k] = true
	}
	for k := range dropped {
		m[k] = true
	}
	return m
}()

// HTMLToText is a mail body's plain text: the words of the visible
// elements, a line per block, list items with a dash, links followed by
// their address when it differs from the text.
func HTMLToText(s string) string {
	w := &textWriter{}
	walk(s, hiddenText, w)
	return tidy(lineLead.ReplaceAllString(w.b.String(), "\n"))
}
