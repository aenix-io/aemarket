package mailrender

import (
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// TextWidth is the column plain-text paragraphs wrap at.
const TextWidth = 76

// PlainText renders the plain-text alternative: headings underlined,
// paragraphs wrapped, links as "text (url)", lists with "-" and numbers,
// images as their alt text, buttons as "Label: url", quotes with "> ",
// and the footer with the postal address and the unsubscribe link.
func PlainText(m Message, t Theme) string {
	t = t.withDefaults()
	var parts []string
	parts = append(parts, textBlocks(m.Blocks)...)
	var footer []string
	footer = append(footer, "--")
	if note := strings.TrimSpace(m.FooterNote); note != "" {
		footer = append(footer, wrap(note, TextWidth))
	}
	footer = append(footer, t.CompanyName)
	for _, l := range strings.Split(strings.TrimSpace(m.PostalAddress), "\n") {
		footer = append(footer, strings.TrimSpace(l))
	}
	footer = append(footer, "", strings.TrimSuffix(footerOf(m.Lang).Unsubscribe, ".")+": "+sales.UnsubscribePlaceholder)
	if u := strings.TrimSpace(m.PrivacyURL); u != "" && sales.ValidURL(u) {
		footer = append(footer, footerOf(m.Lang).Privacy+": "+u)
	}
	parts = append(parts, strings.Join(footer, "\n"))
	return strings.Join(parts, "\n\n") + "\n"
}

func textBlocks(blocks []sales.Block) []string {
	var out []string
	for _, b := range blocks {
		switch b.Type {
		case sales.BlockHeading:
			h := plainInline(b.Text)
			under := "="
			if b.Level >= 2 {
				under = "-"
			}
			out = append(out, h+"\n"+strings.Repeat(under, len([]rune(h))))
		case sales.BlockText:
			out = append(out, textMarkdown(b.Text, ""))
		case sales.BlockQuote:
			q := textMarkdown(b.Text, "> ")
			if c := strings.TrimSpace(b.Cite); c != "" {
				q += "\n> -- " + c
			}
			out = append(out, q)
		case sales.BlockImage:
			s := "[" + strings.TrimSpace(b.Alt) + "]"
			if b.Link != "" {
				s += " (" + b.Link + ")"
			}
			out = append(out, s)
		case sales.BlockButton:
			out = append(out, strings.TrimSpace(b.Label)+": "+b.URL)
		case sales.BlockColumns:
			for _, col := range b.Columns {
				out = append(out, textBlocks(col)...)
			}
		case sales.BlockDivider:
			out = append(out, strings.Repeat("-", 20))
		case sales.BlockSpacer:
		}
	}
	return out
}

func textMarkdown(text, prefix string) string {
	var paras []string
	for _, g := range groups(text) {
		switch g.kind {
		case linePlain:
			lines := make([]string, len(g.lines))
			for i, l := range g.lines {
				lines[i] = plainInline(l)
			}
			paras = append(paras, wrapPrefixed(strings.Join(lines, "\n"), prefix))
		case lineBullet, lineOrdered:
			var items []string
			for i, l := range g.lines {
				mark := "- "
				if g.kind == lineOrdered {
					mark = strconv.Itoa(i+1) + ". "
				}
				items = append(items, prefix+mark+plainInline(l))
			}
			paras = append(paras, strings.Join(items, "\n"))
		}
	}
	sep := "\n\n"
	if prefix != "" {
		sep = "\n" + strings.TrimRight(prefix, " ") + "\n"
	}
	return strings.Join(paras, sep)
}

// plainInline turns a line of limited Markdown into text: links become
// "text (url)" (just the URL when the text is the URL), emphasis marks go.
func plainInline(s string) string {
	s = mdLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := mdLinkRe.FindStringSubmatch(m)
		text, target := strings.TrimSpace(sub[1]), sub[2]
		if text == "" || text == target {
			return target
		}
		return text + " (" + target + ")"
	})
	s = boldStar.ReplaceAllString(s, "$1")
	s = boldLine.ReplaceAllString(s, "$1$2$3")
	for i := 0; i < 2; i++ {
		s = italicRe.ReplaceAllString(s, "$1$2$3")
	}
	return s
}

func wrapPrefixed(s, prefix string) string {
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		for _, w := range strings.Split(wrap(l, TextWidth-len(prefix)), "\n") {
			lines = append(lines, prefix+w)
		}
	}
	return strings.Join(lines, "\n")
}

// wrap breaks a line on spaces at width; a word longer than the width (a
// URL) stays whole on its own line.
func wrap(s string, width int) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return ""
	}
	var b strings.Builder
	n := 0
	for i, w := range words {
		l := len([]rune(w))
		if i > 0 {
			if n+1+l > width {
				b.WriteString("\n")
				n = 0
			} else {
				b.WriteString(" ")
				n++
			}
		}
		b.WriteString(w)
		n += l
	}
	return b.String()
}
