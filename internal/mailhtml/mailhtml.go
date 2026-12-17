// Package mailhtml makes the HTML of a synced or composed email safe to
// show inside the CRM: an allowlist of elements and attributes, links only
// to http(s) and mailto, images only over https or from the CRM's own file
// store (a cid: reference is mapped to the stored inline image), and no
// scripts, styles, frames, forms or event handlers. It also turns HTML
// into plain text and plain text into HTML.
package mailhtml

import (
	"errors"
	"html"
	"io"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// allowed are the elements kept, with the attributes each may keep.
var allowed = map[atom.Atom][]string{
	atom.A: {"href", "title"}, atom.Abbr: {"title"}, atom.B: nil, atom.Blockquote: nil, atom.Br: nil, atom.Caption: nil,
	atom.Center: nil, atom.Code: nil, atom.Col: {"span"}, atom.Colgroup: {"span"}, atom.Dd: nil, atom.Del: nil, atom.Div: {"dir"},
	atom.Dl: nil, atom.Dt: nil, atom.Em: nil, atom.Font: nil, atom.H1: nil, atom.H2: nil, atom.H3: nil, atom.H4: nil, atom.H5: nil,
	atom.H6: nil, atom.Hr: nil, atom.I: nil, atom.Img: {"src", "alt", "title", "width", "height"}, atom.Ins: nil, atom.Li: nil,
	atom.Ol: {"start"}, atom.P: {"dir"}, atom.Pre: nil, atom.Q: nil, atom.S: nil, atom.Small: nil, atom.Span: {"dir"}, atom.Strike: nil,
	atom.Strong: nil, atom.Sub: nil, atom.Sup: nil, atom.Table: {"width", "border", "cellpadding", "cellspacing"}, atom.Tbody: nil,
	atom.Td: {"colspan", "rowspan", "width", "align", "valign"}, atom.Tfoot: nil, atom.Th: {"colspan", "rowspan", "width", "align", "valign"},
	atom.Thead: nil, atom.Tr: nil, atom.U: nil, atom.Ul: nil,
}

// dropped are the elements removed with everything inside them.
var dropped = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Iframe: true, atom.Object: true, atom.Embed: true, atom.Applet: true,
	atom.Form: true, atom.Textarea: true, atom.Select: true, atom.Button: true, atom.Title: true, atom.Head: true,
	atom.Noscript: true, atom.Template: true, atom.Svg: true, atom.Math: true, atom.Frameset: true, atom.Frame: true,
	atom.Audio: true, atom.Video: true, atom.Canvas: true,
}

func safeLink(u string) bool {
	l := strings.ToLower(strings.TrimSpace(u))
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "mailto:")
}

// Sanitize keeps the allowed elements and attributes of an email's HTML.
// A link opens in a new tab without the referrer; cid maps an inline
// image's Content-ID to its address in the CRM ("" drops the image); an
// image elsewhere must be https.
func Sanitize(doc string, cid func(contentID string) string) string {
	z := xhtml.NewTokenizer(strings.NewReader(doc))
	var b strings.Builder
	skip := 0 // depth inside a dropped element
	var skipTag atom.Atom
	var open []atom.Atom
	for {
		tt := z.Next()
		switch tt {
		case xhtml.ErrorToken:
			if errors.Is(z.Err(), io.EOF) {
				for i := len(open) - 1; i >= 0; i-- {
					b.WriteString("</" + open[i].String() + ">")
				}
				return b.String()
			}
			return b.String()
		case xhtml.TextToken:
			if skip == 0 {
				b.WriteString(html.EscapeString(string(z.Text())))
			}
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			t := z.Token()
			if skip > 0 {
				if t.DataAtom == skipTag && tt == xhtml.StartTagToken {
					skip++
				}
				continue
			}
			if dropped[t.DataAtom] {
				if tt == xhtml.StartTagToken && !void(t.DataAtom) {
					skip, skipTag = 1, t.DataAtom
				}
				continue
			}
			attrs, ok := allowed[t.DataAtom]
			if !ok {
				continue
			}
			out, keep := startTag(t, attrs, cid)
			if !keep {
				continue
			}
			if t.DataAtom == atom.A {
				out += ` target="_blank" rel="noopener noreferrer nofollow"`
			}
			out += ">"
			b.WriteString(out)
			if !void(t.DataAtom) && tt == xhtml.StartTagToken {
				open = append(open, t.DataAtom)
			}
		case xhtml.EndTagToken:
			t := z.Token()
			if skip > 0 {
				if t.DataAtom == skipTag {
					skip--
				}
				continue
			}
			// Close the element if it is open, and what was opened inside it.
			for i := len(open) - 1; i >= 0; i-- {
				if open[i] == t.DataAtom {
					for j := len(open) - 1; j >= i; j-- {
						b.WriteString("</" + open[j].String() + ">")
					}
					open = open[:i]
					break
				}
			}
		}
	}
}

// startTag renders an allowed element's start tag with its allowed
// attributes, without the closing ">"; keep is false when an image's
// source is not one to show.
func startTag(t xhtml.Token, attrs []string, cid func(contentID string) string) (out string, keep bool) {
	out, keep = "<"+t.DataAtom.String(), true
	for _, a := range t.Attr {
		k := strings.ToLower(a.Key)
		if a.Namespace != "" || !has(attrs, k) {
			continue
		}
		v := a.Val
		switch k {
		case "href":
			if !safeLink(v) {
				continue
			}
		case "src":
			switch {
			case strings.HasPrefix(strings.ToLower(v), "cid:"):
				v = ""
				if cid != nil {
					v = cid(strings.Trim(a.Val[4:], "<> "))
				}
				if v == "" {
					keep = false
				}
			case !strings.HasPrefix(strings.ToLower(v), "https://"):
				keep = false
			}
		}
		out += " " + k + `="` + html.EscapeString(v) + `"`
	}
	return out, keep
}

func void(a atom.Atom) bool {
	switch a {
	case atom.Br, atom.Hr, atom.Img, atom.Col, atom.Input, atom.Meta, atom.Link, atom.Base, atom.Area, atom.Wbr, atom.Source, atom.Track, atom.Param:
		return true
	}
	return false
}

func has(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

var spaceRe = regexp.MustCompile(`\s+`)

// blocks end a line in the plain text.
var blocks = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Br: true, atom.Li: true, atom.Tr: true, atom.H1: true, atom.H2: true, atom.H3: true,
	atom.H4: true, atom.H5: true, atom.H6: true, atom.Blockquote: true, atom.Pre: true, atom.Hr: true, atom.Table: true,
	atom.Ul: true, atom.Ol: true,
}

// Text is the readable text of an HTML body: the text of the elements,
// a line break after each block, links as "text (url)", collapsed blank
// lines.
func Text(doc string) string {
	z := xhtml.NewTokenizer(strings.NewReader(doc))
	var b strings.Builder
	skip := 0
	href := ""
	for {
		tt := z.Next()
		switch tt {
		case xhtml.ErrorToken:
			return tidy(b.String())
		case xhtml.TextToken:
			if skip == 0 {
				b.WriteString(spaceRe.ReplaceAllString(string(z.Text()), " "))
			}
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			t := z.Token()
			switch {
			case t.DataAtom == atom.Script || t.DataAtom == atom.Style || t.DataAtom == atom.Head || t.DataAtom == atom.Title:
				if tt == xhtml.StartTagToken {
					skip++
				}
			case t.DataAtom == atom.A:
				href = ""
				for _, a := range t.Attr {
					if a.Key == "href" && safeLink(a.Val) {
						href = a.Val
					}
				}
			case t.DataAtom == atom.Li:
				b.WriteString("\n- ")
			case blocks[t.DataAtom]:
				b.WriteString("\n")
			}
		case xhtml.EndTagToken:
			t := z.Token()
			switch {
			case t.DataAtom == atom.Script || t.DataAtom == atom.Style || t.DataAtom == atom.Head || t.DataAtom == atom.Title:
				if skip > 0 {
					skip--
				}
			case t.DataAtom == atom.A:
				if href != "" && !strings.HasPrefix(strings.ToLower(href), "mailto:") {
					b.WriteString(" (" + href + ")")
				}
				href = ""
			case t.DataAtom == atom.Li:
			case blocks[t.DataAtom]:
				b.WriteString("\n")
			}
		}
	}
}

func tidy(s string) string {
	lines := strings.Split(s, "\n")
	var out []string
	blank := false
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			if !blank && len(out) > 0 {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// FromText is plain text as HTML: escaped, paragraphs at blank lines,
// line breaks kept.
func FromText(text string) string {
	text = strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n")
	if text == "" {
		return ""
	}
	var b strings.Builder
	for _, para := range strings.Split(text, "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		b.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(para), "\n", "<br>") + "</p>\n")
	}
	return strings.TrimSpace(b.String())
}
