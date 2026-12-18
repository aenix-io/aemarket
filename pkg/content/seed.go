package content

import (
	"regexp"
	"strings"
)

// SeedInput is what the first draft of a post is made from: the article
// text in Markdown, the address where the article is already out (the
// link the posts point to) and the article's pictures by file name.
type SeedInput struct {
	Original string
	Link     string
	Images   map[string]Image
}

// Seed is the first draft of a variant, written in its destination's
// native format so the composer and the preview start from a post that
// could go out, not from the article pasted whole: a network gets the
// title as the hook, the lead paragraph in plain text (no Markdown), the
// article's first picture uploaded as media and the link where the
// network wants it (X and Bluesky in the last part of a short thread,
// LinkedIn in the first comment, Facebook and Bluesky as the link card);
// a blog gets the whole article with the title moved into its title
// field.
type Seed struct {
	Title        string
	Parts        []Part
	Fields       map[string]string
	FirstComment string
}

// SeedFor writes the draft; a destination it has no rule for gets the text
// as it is.
func SeedFor(d Destination, in SeedInput) Seed {
	info, _ := Info(d)
	title, body := splitTitle(in.Original)
	img := firstImage(body, in.Images)
	if info.Long || info.Group == GroupVideo || info.Group == GroupByHand {
		s := Seed{Parts: []Part{{Text: strings.TrimSpace(body)}}, Fields: map[string]string{}}
		if strings.TrimSpace(body) == "" {
			s.Parts[0].Text = title
		}
		if hasField(info, "title") {
			s.Fields["title"] = title
		} else {
			s.Title = title
		}
		if in.Link != "" {
			for _, k := range []string{"canonical_url", "original_url", "url"} {
				if hasField(info, k) && d != DestK8sBlog {
					s.Fields[k] = in.Link
				}
			}
		}
		if len(s.Fields) == 0 {
			s.Fields = nil
		}
		return s
	}
	paras := proseParagraphs(body)
	var media []Media
	if img != nil {
		media = []Media{*img}
	}
	switch d {
	case DestX, DestBluesky:
		return seedThread(d, title, paras, media, in.Link)
	case DestMastodon:
		return Seed{Parts: []Part{{Text: fitJoin(d, title, paras, in.Link), Media: media}}, Fields: map[string]string{"visibility": "public"}}
	case DestLinkedInPage, DestLinkedInProfile:
		s := Seed{Parts: []Part{{Text: fitJoin(d, title, paras, ""), Media: media}}}
		if media != nil {
			s.Fields = map[string]string{"content": "image"}
		}
		if in.Link != "" {
			s.FirstComment = "The whole article: " + in.Link
		}
		return s
	case DestFacebookPage:
		s := Seed{Parts: []Part{{Text: fitJoin(d, title, paras, ""), Media: media}}}
		if in.Link != "" {
			s.Fields = map[string]string{"link": in.Link}
			// A link post shows the page's own preview; a photo would
			// replace it.
			s.Parts[0].Media = nil
		}
		return s
	case DestTelegram:
		return Seed{Parts: []Part{{Text: fitJoin(d, title, paras, in.Link)}},
			Fields: map[string]string{"mode": "message", "parse_mode": "plain", "link_preview": "large"}}
	}
	return Seed{Parts: []Part{{Text: strings.TrimSpace(in.Original)}}}
}

func hasField(info DestInfo, k string) bool {
	for _, f := range info.Fields {
		if f.Key == k {
			return true
		}
	}
	return false
}

// seedThread: the hook with the picture, then the lead paragraphs while
// each fits a post, then the link alone in the last post (X charges more
// for a post with a link, and a link in one part only reads best).
func seedThread(d Destination, title string, paras []string, media []Media, link string) Seed {
	s := Seed{}
	first := title
	if len(paras) > 0 {
		if j := title + "\n\n" + paras[0]; fits(d, j) {
			first, paras = j, paras[1:]
		}
	}
	s.Parts = append(s.Parts, Part{Text: cut(d, first), Media: media})
	for _, p := range paras {
		if len(s.Parts) >= 3 || !fits(d, p) {
			break
		}
		s.Parts = append(s.Parts, Part{Text: p})
	}
	if len(s.Parts) == 1 && len(paras) > 0 {
		s.Parts = append(s.Parts, Part{Text: cut(d, paras[0])})
	}
	if link != "" {
		s.Parts = append(s.Parts, Part{Text: "The whole article: " + link})
		if d == DestBluesky {
			s.Fields = map[string]string{"card_url": link, "card_title": title}
		}
	}
	return s
}

// fitJoin is the title, as many lead paragraphs as fit and the link, within
// the destination's limit; a lead that does not fit is cut at a sentence.
func fitJoin(d Destination, title string, paras []string, link string) string {
	tail := ""
	if link != "" {
		tail = "\n\n" + link
	}
	text := title
	for i, p := range paras {
		if i >= 3 {
			break
		}
		next := text + "\n\n" + p
		if !fits(d, next+tail) {
			if i == 0 {
				text = cutWith(d, next, tail)
			}
			break
		}
		text = next
	}
	return strings.TrimSpace(text + tail)
}

func fits(d Destination, s string) bool {
	n, limit := Count(d, s, nil)
	return limit == 0 || n <= limit
}

// cut shortens a text to the destination's limit at the last sentence end
// that fits, else at a word, with an ellipsis.
func cut(d Destination, s string) string { return cutWith(d, s, "") }

// cutWith shortens s so that s and the tail after it fit.
func cutWith(d Destination, s, tail string) string {
	if fits(d, s+tail) {
		return s
	}
	rs := []rune(s)
	lo, hi := 0, len(rs)
	for lo < hi { // the longest prefix that fits with the ellipsis
		mid := (lo + hi + 1) / 2
		if fits(d, string(rs[:mid])+"…"+tail) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	prefix := string(rs[:lo])
	if i := strings.LastIndexAny(prefix, ".!?"); i > len(prefix)/2 {
		return prefix[:i+1]
	}
	if i := strings.LastIndexAny(prefix, " \n"); i > 0 {
		prefix = prefix[:i]
	}
	return strings.TrimRight(prefix, " ,;:—-") + "…"
}

// splitTitle takes the first line as the title (without a leading # or
// the bold and italic markers) and returns the rest as the body.
func splitTitle(text string) (string, string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "---") && i == 0 { // front matter: not a title
			break
		}
		return Plain(strings.TrimLeft(t, "# ")), strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
	}
	return "", strings.TrimSpace(text)
}

var (
	seedImage  = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	mdLink     = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	mdBold     = regexp.MustCompile(`(\*\*|__)([^*_\n]+?)(\*\*|__)`)
	mdItalic   = regexp.MustCompile(`(^|[\s(«"])[*_]([^*_\s][^*_\n]*?)[*_]([\s).,;:!?»"]|$)`)
	mdCode     = regexp.MustCompile("`([^`]+)`")
	mdHTMLTag  = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
	spaceRunRe = regexp.MustCompile(`[ \t]+`)
)

// Plain is a Markdown fragment as a network shows text: no markup, link
// texts without their addresses, no pictures, no HTML tags.
func Plain(s string) string {
	s = seedImage.ReplaceAllString(s, "")
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdBold.ReplaceAllString(s, "$2")
	for i := 0; i < 2; i++ {
		s = mdItalic.ReplaceAllString(s, "$1$2$3")
	}
	s = mdCode.ReplaceAllString(s, "$1")
	s = mdHTMLTag.ReplaceAllString(s, "")
	var out []string
	for _, l := range strings.Split(s, "\n") {
		out = append(out, strings.TrimSpace(spaceRunRe.ReplaceAllString(l, " ")))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// proseParagraphs are the body's paragraphs of running text, in plain
// text: headings, pictures, code, quotes, tables, lists and HTML blocks
// are left out, because a post retells, it does not copy the layout.
func proseParagraphs(body string) []string {
	var out []string
	inCode := false
	for _, p := range SplitParagraphs(body) {
		t := strings.TrimSpace(p)
		if strings.HasPrefix(t, "```") {
			if strings.Count(t, "```")%2 == 1 {
				inCode = !inCode
			}
			continue
		}
		if inCode {
			if strings.Contains(t, "```") {
				inCode = false
			}
			continue
		}
		switch {
		case t == "", strings.HasPrefix(t, "#"), strings.HasPrefix(t, "!["), strings.HasPrefix(t, "<"),
			strings.HasPrefix(t, ">"), strings.HasPrefix(t, "|"), strings.HasPrefix(t, "- "),
			strings.HasPrefix(t, "* "), strings.HasPrefix(t, "{{"), strings.HasPrefix(t, "    "):
			continue
		}
		if s := Plain(t); s != "" {
			out = append(out, strings.ReplaceAll(s, "\n", " "))
		}
	}
	return out
}

// firstImage is the body's first picture that is among the article's
// images, as post media with its alt text.
func firstImage(body string, images map[string]Image) *Media {
	for _, m := range seedImage.FindAllStringSubmatch(body, -1) {
		name := strings.TrimPrefix(m[2], "./")
		img, ok := images[name]
		if !ok {
			continue
		}
		alt := strings.TrimSpace(img.Alt)
		if alt == "" {
			alt = strings.TrimSpace(m[1])
		}
		return &Media{SHA: img.SHA256, Name: name, Type: img.Type, Size: img.Size, Alt: alt}
	}
	return nil
}

// ArticleLink is the address the posts of an article point to: its
// canonical address, else the first blog or site that carries it (the
// owner's own sites first), else any publication with an address.
func ArticleLink(a Article) string {
	if u := strings.TrimSpace(a.Canonical); u != "" {
		return u
	}
	for _, d := range []Destination{DestK8sBlog, DestAenixBlog, DestCozystackBlog, DestHabr, DestDevTo, DestHashnode, DestMedium, DestLinkedInArticle} {
		for _, p := range a.Publications {
			if p.Destination == string(d) && strings.TrimSpace(p.URL) != "" {
				return strings.TrimSpace(p.URL)
			}
		}
	}
	for _, p := range a.Publications {
		if strings.HasPrefix(p.URL, "http") {
			return strings.TrimSpace(p.URL)
		}
	}
	return ""
}
