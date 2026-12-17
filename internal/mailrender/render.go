// Package mailrender turns the blocks of a campaign into a responsive,
// table-based HTML email that works in Outlook, Gmail and Apple Mail, and
// into its plain-text alternative. The model composing a campaign returns
// blocks; only this package writes HTML (docs/design/crm.md, "Campaigns").
package mailrender

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// Theme is the brand of the emails: logo, colors and fonts, in light and
// dark mode.
type Theme struct {
	CompanyName string
	LogoURL     string
	LogoAlt     string
	LogoWidth   int
	LogoLink    string
	FontStack   string
	// Light mode.
	Primary    string
	OnPrimary  string
	Text       string
	Muted      string
	Background string
	Surface    string
	Border     string
	// Dark mode (prefers-color-scheme: dark and Outlook.com's dark mode).
	DarkPrimary    string
	DarkText       string
	DarkMuted      string
	DarkBackground string
	DarkSurface    string
	DarkBorder     string
}

// DefaultTheme is the Ænix brand: the blue #0971EB and Lato.
func DefaultTheme() Theme {
	return Theme{
		CompanyName:    "Ænix",
		LogoURL:        "https://aenix.io/images/logo-full-blue.png",
		LogoAlt:        "Ænix",
		LogoWidth:      120,
		LogoLink:       "https://aenix.io",
		FontStack:      "Lato, 'Helvetica Neue', Helvetica, Arial, sans-serif",
		Primary:        "#0971EB",
		OnPrimary:      "#FFFFFF",
		Text:           "#1F2937",
		Muted:          "#6B7280",
		Background:     "#F3F4F6",
		Surface:        "#FFFFFF",
		Border:         "#E5E7EB",
		DarkPrimary:    "#4D9BF5",
		DarkText:       "#F3F4F6",
		DarkMuted:      "#9CA3AF",
		DarkBackground: "#111827",
		DarkSurface:    "#1F2937",
		DarkBorder:     "#374151",
	}
}

// withDefaults fills the empty fields of a theme from the default one.
func (t Theme) withDefaults() Theme {
	d := DefaultTheme()
	fill := func(v *string, def string) {
		if strings.TrimSpace(*v) == "" {
			*v = def
		}
	}
	fill(&t.CompanyName, d.CompanyName)
	fill(&t.FontStack, d.FontStack)
	fill(&t.Primary, d.Primary)
	fill(&t.OnPrimary, d.OnPrimary)
	fill(&t.Text, d.Text)
	fill(&t.Muted, d.Muted)
	fill(&t.Background, d.Background)
	fill(&t.Surface, d.Surface)
	fill(&t.Border, d.Border)
	fill(&t.DarkPrimary, d.DarkPrimary)
	fill(&t.DarkText, d.DarkText)
	fill(&t.DarkMuted, d.DarkMuted)
	fill(&t.DarkBackground, d.DarkBackground)
	fill(&t.DarkSurface, d.DarkSurface)
	fill(&t.DarkBorder, d.DarkBorder)
	if t.LogoAlt == "" {
		t.LogoAlt = t.CompanyName
	}
	if t.LogoWidth <= 0 || t.LogoWidth > sales.ContentWidth {
		t.LogoWidth = d.LogoWidth
	}
	return t
}

var colorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// Validate checks the colors (#RRGGBB), the logo URL and the font stack,
// since they go into style attributes as they are.
func (t Theme) Validate() error {
	t = t.withDefaults()
	for name, c := range map[string]string{"primary": t.Primary, "on_primary": t.OnPrimary, "text": t.Text, "muted": t.Muted,
		"background": t.Background, "surface": t.Surface, "border": t.Border, "dark_primary": t.DarkPrimary, "dark_text": t.DarkText,
		"dark_muted": t.DarkMuted, "dark_background": t.DarkBackground, "dark_surface": t.DarkSurface, "dark_border": t.DarkBorder} {
		if !colorRe.MatchString(c) {
			return fmt.Errorf("theme color %s %q is not #RRGGBB", name, c)
		}
	}
	if t.LogoURL != "" && (!sales.ValidURL(t.LogoURL) || strings.HasPrefix(strings.ToLower(t.LogoURL), "mailto:")) {
		return fmt.Errorf("logo URL %q is not an absolute http(s) URL", t.LogoURL)
	}
	if t.LogoLink != "" && !sales.ValidURL(t.LogoLink) {
		return fmt.Errorf("logo link %q is not valid", t.LogoLink)
	}
	if strings.ContainsAny(t.FontStack, "\";<>{}") {
		return fmt.Errorf("font stack %q has characters a style attribute cannot hold", t.FontStack)
	}
	return nil
}

// Message is what to render: the campaign's subject, preheader and blocks,
// and the footer: the sender's postal address and why the reader gets it.
type Message struct {
	Subject       string
	Preheader     string
	Blocks        []sales.Block
	PostalAddress string
	// FooterNote says why the reader gets the mail ("You subscribed on
	// aenix.io"); optional.
	FooterNote string
	// PrivacyURL is the privacy notice the footer links to; optional.
	PrivacyURL string
	// Lang is the document language; empty is "en".
	Lang string
}

// Rendered is the two parts of a rendered email.
type Rendered struct {
	HTML string
	Text string
}

// Parts converts to the content check's input.
func (r Rendered) Parts() sales.RenderedParts { return sales.RenderedParts{HTML: r.HTML, Text: r.Text} }

// The layout constants.
const (
	padX      = 32 // the body's side padding
	colGutter = 8  // half the gap between two columns
)

// Render renders a message with a theme. The unsubscribe link is the
// sales.UnsubscribePlaceholder; the sender replaces it per recipient.
func Render(m Message, t Theme) (Rendered, error) {
	if err := sales.ValidateBlocks(m.Blocks); err != nil {
		return Rendered{}, err
	}
	if err := t.Validate(); err != nil {
		return Rendered{}, err
	}
	if strings.TrimSpace(m.PostalAddress) == "" {
		return Rendered{}, fmt.Errorf("the footer needs the sender's postal address")
	}
	if m.Lang == "" {
		m.Lang = "en"
	}
	if !regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})?$`).MatchString(m.Lang) {
		return Rendered{}, fmt.Errorf("language %q is not a language tag", m.Lang)
	}
	t = t.withDefaults()
	r := renderer{t: t}
	h := r.document(m)
	if err := Validate(h); err != nil {
		return Rendered{}, fmt.Errorf("rendered HTML is broken: %w", err)
	}
	return Rendered{HTML: h, Text: PlainText(m, t)}, nil
}

type renderer struct {
	t Theme
	b strings.Builder
}

func (r *renderer) w(parts ...string) {
	for _, p := range parts {
		r.b.WriteString(p)
	}
}

func esc(s string) string { return html.EscapeString(s) }

func px(n int) string { return strconv.Itoa(n) + "px" }

func (r *renderer) font(size, line int, color, extra string) string {
	return "margin:0;font-family:" + r.t.FontStack + ";font-size:" + px(size) + ";line-height:" + px(line) + ";color:" + color + ";" + extra
}

func (r *renderer) document(m Message) string {
	t := r.t
	r.w(`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-transitional.dtd">`, "\n")
	r.w(`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:v="urn:schemas-microsoft-com:vml" xmlns:o="urn:schemas-microsoft-com:office:office" lang="`, esc(m.Lang), `">`, "\n")
	r.w("<head>\n")
	r.w(`<meta http-equiv="Content-Type" content="text/html; charset=UTF-8" />`, "\n")
	r.w(`<meta name="viewport" content="width=device-width, initial-scale=1.0" />`, "\n")
	r.w(`<meta http-equiv="X-UA-Compatible" content="IE=edge" />`, "\n")
	r.w(`<meta name="x-apple-disable-message-reformatting" />`, "\n")
	r.w(`<meta name="format-detection" content="telephone=no, date=no, address=no, email=no, url=no" />`, "\n")
	r.w(`<meta name="color-scheme" content="light dark" />`, "\n")
	r.w(`<meta name="supported-color-schemes" content="light dark" />`, "\n")
	r.w("<title>", esc(m.Subject), "</title>\n")
	r.w("<!--[if mso]><noscript><xml><o:OfficeDocumentSettings><o:AllowPNG/><o:PixelsPerInch>96</o:PixelsPerInch></o:OfficeDocumentSettings></xml></noscript><![endif]-->\n")
	r.w(`<style type="text/css">`, "\n")
	r.w(":root{color-scheme:light dark;supported-color-schemes:light dark;}\n")
	r.w("body{margin:0;padding:0;width:100%;-webkit-text-size-adjust:100%;-ms-text-size-adjust:100%;}\n")
	r.w("table,td{border-collapse:collapse;mso-table-lspace:0pt;mso-table-rspace:0pt;}\n")
	r.w("img{border:0;outline:none;text-decoration:none;-ms-interpolation-mode:bicubic;}\n")
	r.w("a[x-apple-data-detectors]{color:inherit !important;text-decoration:none !important;}\n")
	r.w("@media screen and (max-width:620px){.container{width:100% !important;}.col{display:block !important;max-width:100% !important;width:100% !important;}.px{padding-left:20px !important;padding-right:20px !important;}}\n")
	dark := ".dm-bg{background-color:" + t.DarkBackground + " !important;}.dm-surface{background-color:" + t.DarkSurface +
		" !important;}.dm-text{color:" + t.DarkText + " !important;}.dm-muted{color:" + t.DarkMuted + " !important;}.dm-link{color:" +
		t.DarkPrimary + " !important;}.dm-border{border-color:" + t.DarkBorder + " !important;}"
	r.w("@media (prefers-color-scheme: dark){", dark, "}\n")
	r.w("[data-ogsc] .dm-text{color:", t.DarkText, " !important;}[data-ogsc] .dm-muted{color:", t.DarkMuted,
		" !important;}[data-ogsc] .dm-link{color:", t.DarkPrimary, " !important;}[data-ogsb] .dm-bg{background-color:", t.DarkBackground,
		" !important;}[data-ogsb] .dm-surface{background-color:", t.DarkSurface, " !important;}\n")
	r.w("</style>\n</head>\n")
	r.w(`<body class="dm-bg" style="margin:0;padding:0;background-color:`, t.Background, `;">`, "\n")
	if pre := strings.TrimSpace(m.Preheader); pre != "" {
		r.w(`<div style="display:none;font-size:1px;line-height:1px;max-height:0;max-width:0;opacity:0;overflow:hidden;mso-hide:all;color:`, t.Background, `;">`,
			esc(pre), strings.Repeat("&#847;&zwnj;&nbsp;", 40), "</div>\n")
	}
	r.w(`<table role="presentation" class="dm-bg" width="100%" border="0" cellpadding="0" cellspacing="0" style="background-color:`, t.Background, `;">`, "\n")
	r.w(`<tr><td align="center" style="padding:24px 0;">`, "\n")
	r.w(`<!--[if mso]><table role="presentation" align="center" width="600" border="0" cellpadding="0" cellspacing="0"><tr><td><![endif]-->`, "\n")
	r.w(`<table role="presentation" class="container" width="600" border="0" cellpadding="0" cellspacing="0" style="width:600px;max-width:600px;">`, "\n")
	r.header()
	r.w(`<tr><td class="dm-surface" style="background-color:`, t.Surface, `;padding:32px 0 16px 0;border-radius:8px;">`, "\n")
	r.w(`<table role="presentation" width="100%" border="0" cellpadding="0" cellspacing="0">`, "\n")
	r.rows(m.Blocks, sales.ContentWidth-2*padX, true)
	r.w("</table>\n</td></tr>\n")
	r.footer(m)
	r.w("</table>\n")
	r.w("<!--[if mso]></td></tr></table><![endif]-->\n")
	r.w("</td></tr>\n</table>\n</body>\n</html>\n")
	return r.b.String()
}

func (r *renderer) header() {
	t := r.t
	r.w(`<tr><td class="px" align="left" style="padding:0 `, px(padX), ` 24px `, px(padX), `;">`)
	var inner string
	if t.LogoURL != "" {
		inner = `<img src="` + esc(t.LogoURL) + `" alt="` + esc(t.LogoAlt) + `" width="` + strconv.Itoa(t.LogoWidth) +
			`" style="display:block;width:` + px(t.LogoWidth) + `;max-width:100%;height:auto;border:0;" />`
	} else {
		inner = `<span class="dm-text" style="` + r.font(20, 28, t.Text, "font-weight:700;") + `">` + esc(t.CompanyName) + `</span>`
	}
	if t.LogoLink != "" {
		inner = `<a href="` + esc(t.LogoLink) + `" style="text-decoration:none;">` + inner + `</a>`
	}
	r.w(inner, "</td></tr>\n")
}

func (r *renderer) footer(m Message) {
	t := r.t
	style := r.font(13, 20, t.Muted, "")
	r.w(`<tr><td class="px" style="padding:24px `, px(padX), ` 0 `, px(padX), `;">`, "\n")
	if note := strings.TrimSpace(m.FooterNote); note != "" {
		r.w(`<p class="dm-muted" style="`, style, `padding-bottom:8px;">`, esc(note), "</p>\n")
	}
	addr := strings.ReplaceAll(esc(strings.TrimSpace(m.PostalAddress)), "\n", "<br />")
	r.w(`<p class="dm-muted" style="`, style, `padding-bottom:8px;">`, esc(t.CompanyName), "<br />", addr, "</p>\n")
	privacy := ""
	if u := strings.TrimSpace(m.PrivacyURL); u != "" && sales.ValidURL(u) {
		privacy = ` · <a class="dm-link" href="` + esc(u) + `" style="color:` + t.Muted + `;text-decoration:underline;">` + esc(footerOf(m.Lang).Privacy) + `</a>`
	}
	r.w(`<p class="dm-muted" style="`, style, `"><a class="dm-link" href="`, sales.UnsubscribePlaceholder, `" style="color:`, t.Muted,
		`;text-decoration:underline;">`, esc(footerOf(m.Lang).Unsubscribe), `</a>`, privacy, `</p>`, "\n")
	r.w("</td></tr>\n")
}

// rows writes one table row per block; width is the content width, top
// tells the body (side padding px) from a column (gutter padding).
func (r *renderer) rows(blocks []sales.Block, width int, top bool) {
	pad := "0 " + px(padX) + " 16px " + px(padX)
	class := ` class="px"`
	if !top {
		pad = "0 " + px(colGutter) + " 16px " + px(colGutter)
		class = ""
	}
	for _, b := range blocks {
		switch b.Type {
		case sales.BlockSpacer:
			h := b.Height
			if h == 0 {
				h = 24
			}
			r.w(`<tr><td style="height:`, px(h), `;line-height:`, px(h), `;font-size:0;">&nbsp;</td></tr>`, "\n")
			continue
		case sales.BlockColumns:
			r.w(`<tr><td`, class, ` style="padding:0 `, px(padX-colGutter), `;font-size:0;">`, "\n")
			r.columns(b, width+2*colGutter)
			r.w("</td></tr>\n")
			continue
		}
		r.w(`<tr><td`, class, ` style="padding:`, pad, `;">`)
		r.block(b, width)
		r.w("</td></tr>\n")
	}
}

func (r *renderer) columns(b sales.Block, outer int) {
	half := outer / 2
	r.w(`<!--[if mso]><table role="presentation" width="100%" border="0" cellpadding="0" cellspacing="0"><tr><td width="`, strconv.Itoa(half), `" valign="top"><![endif]-->`, "\n")
	for i, col := range b.Columns {
		if i == 1 {
			r.w(`<!--[if mso]></td><td width="`, strconv.Itoa(half), `" valign="top"><![endif]-->`, "\n")
		}
		r.w(`<div class="col" style="display:inline-block;width:100%;max-width:`, px(half), `;vertical-align:top;">`, "\n")
		r.w(`<table role="presentation" width="100%" border="0" cellpadding="0" cellspacing="0">`, "\n")
		r.rows(col, half-2*colGutter, false)
		r.w("</table>\n</div>\n")
	}
	r.w("<!--[if mso]></td></tr></table><![endif]-->\n")
}

func (r *renderer) block(b sales.Block, width int) {
	t := r.t
	switch b.Type {
	case sales.BlockHeading:
		level := b.Level
		if level == 0 {
			level = 1
		}
		sizes := map[int][2]int{1: {28, 36}, 2: {22, 30}, 3: {18, 26}}[level]
		size, line := sizes[0], sizes[1]
		tag := "h" + strconv.Itoa(level)
		r.w("<", tag, ` class="dm-text" style="`, r.font(size, line, t.Text, "font-weight:700;"), `">`, r.inline(b.Text), "</", tag, ">")
	case sales.BlockText:
		r.markdown(b.Text, r.font(16, 24, t.Text, ""))
	case sales.BlockQuote:
		r.w(`<table role="presentation" width="100%" border="0" cellpadding="0" cellspacing="0"><tr><td class="dm-border" style="border-left:4px solid `,
			t.Primary, `;padding:4px 0 4px 16px;">`)
		r.markdown(b.Text, r.font(18, 28, t.Text, "font-style:italic;"))
		if c := strings.TrimSpace(b.Cite); c != "" {
			r.w(`<p class="dm-muted" style="`, r.font(14, 20, t.Muted, ""), `">&mdash; `, esc(c), "</p>")
		}
		r.w("</td></tr></table>")
	case sales.BlockImage:
		w := b.Width
		if w == 0 || w > width {
			w = width
		}
		img := `<img src="` + esc(b.URL) + `" alt="` + esc(b.Alt) + `" width="` + strconv.Itoa(w) +
			`" style="display:block;width:100%;max-width:` + px(w) + `;height:auto;border:0;outline:none;text-decoration:none;" />`
		if b.Link != "" {
			img = `<a href="` + esc(b.Link) + `" style="text-decoration:none;">` + img + `</a>`
		}
		r.w(img)
	case sales.BlockButton:
		label := esc(b.Label)
		href := esc(b.URL)
		vw := len([]rune(b.Label))*10 + 56
		if vw < 160 {
			vw = 160
		}
		if vw > width {
			vw = width
		}
		r.w(`<table role="presentation" border="0" cellpadding="0" cellspacing="0"><tr><td align="center" bgcolor="`, t.Primary,
			`" style="border-radius:6px;background-color:`, t.Primary, `;">`)
		r.w(`<!--[if mso]><v:roundrect xmlns:v="urn:schemas-microsoft-com:vml" xmlns:w="urn:schemas-microsoft-com:office:word" href="`, href,
			`" style="height:44px;v-text-anchor:middle;width:`, px(vw), `;" arcsize="14%" stroke="f" fillcolor="`, t.Primary,
			`"><w:anchorlock/><center style="color:`, t.OnPrimary, `;font-family:Arial,sans-serif;font-size:16px;font-weight:bold;">`, label,
			`</center></v:roundrect><![endif]-->`)
		r.w(`<!--[if !mso]><!--><a href="`, href, `" style="display:inline-block;padding:12px 28px;font-family:`, t.FontStack,
			`;font-size:16px;line-height:20px;font-weight:700;color:`, t.OnPrimary, `;text-decoration:none;border-radius:6px;background-color:`,
			t.Primary, `;mso-hide:all;">`, label, `</a><!--<![endif]-->`)
		r.w("</td></tr></table>")
	case sales.BlockDivider:
		r.w(`<table role="presentation" width="100%" border="0" cellpadding="0" cellspacing="0"><tr><td class="dm-border" style="border-top:1px solid `,
			t.Border, `;font-size:0;line-height:0;height:1px;">&nbsp;</td></tr></table>`)
	}
}

// lineKind classifies a line of limited Markdown.
type lineKind int

const (
	lineBlank lineKind = iota
	linePlain
	lineBullet
	lineOrdered
)

var orderedRe = regexp.MustCompile(`^\d{1,3}[.)]\s+`)

func classify(line string) (lineKind, string) {
	s := strings.TrimSpace(line)
	switch {
	case s == "":
		return lineBlank, ""
	case strings.HasPrefix(s, "- "), strings.HasPrefix(s, "* "), strings.HasPrefix(s, "• "):
		_, rest, _ := strings.Cut(s, " ")
		return lineBullet, strings.TrimSpace(rest)
	case orderedRe.MatchString(s):
		return lineOrdered, orderedRe.ReplaceAllString(s, "")
	}
	return linePlain, s
}

// group is a run of lines of one kind.
type group struct {
	kind  lineKind
	lines []string
}

func groups(text string) []group {
	var out []group
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		k, s := classify(line)
		if k == lineBlank {
			out = append(out, group{kind: lineBlank})
			continue
		}
		if n := len(out); n > 0 && out[n-1].kind == k {
			out[n-1].lines = append(out[n-1].lines, s)
			continue
		}
		out = append(out, group{kind: k, lines: []string{s}})
	}
	var clean []group
	for _, g := range out {
		if g.kind != lineBlank {
			clean = append(clean, g)
		}
	}
	return clean
}

func (r *renderer) markdown(text, style string) {
	gs := groups(text)
	for i, g := range gs {
		last := i == len(gs)-1
		gap := "padding-bottom:16px;"
		if last {
			gap = ""
		}
		switch g.kind {
		case linePlain:
			parts := make([]string, len(g.lines))
			for j, l := range g.lines {
				parts[j] = r.inline(l)
			}
			r.w(`<p class="dm-text" style="`, style, gap, `">`, strings.Join(parts, "<br />"), "</p>")
		case lineBullet, lineOrdered:
			tag := "ul"
			if g.kind == lineOrdered {
				tag = "ol"
			}
			margin := "0 0 16px 0"
			if last {
				margin = "0"
			}
			r.w("<", tag, ` style="margin:`, margin, `;padding:0 0 0 24px;">`)
			for _, l := range g.lines {
				r.w(`<li class="dm-text" style="`, style, `padding-bottom:4px;">`, r.inline(l), "</li>")
			}
			r.w("</", tag, ">")
		}
	}
}

var (
	mdLinkRe  = regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]+)\)`)
	bareURLRe = regexp.MustCompile(`https?://[^\s<>"')\]]+`)
	boldStar  = regexp.MustCompile(`\*\*([^*\s](?:[^*]*?[^*\s])?)\*\*`)
	boldLine  = regexp.MustCompile(`(^|[^\w])__([^_\s](?:[^_]*?[^_\s])?)__($|[^\w])`)
	italicRe  = regexp.MustCompile(`(^|[^\w*])[*_]([^*_\s](?:[^*_]*?[^*_\s])?)[*_]($|[^\w*])`)
)

// inline renders a line of limited Markdown: [links](url), bare URLs,
// **bold** and *italic*; everything else is escaped text.
func (r *renderer) inline(s string) string {
	var out strings.Builder
	for {
		loc := mdLinkRe.FindStringSubmatchIndex(s)
		if loc == nil {
			out.WriteString(r.autolink(s))
			return out.String()
		}
		out.WriteString(r.autolink(s[:loc[0]]))
		text, target := s[loc[2]:loc[3]], s[loc[4]:loc[5]]
		if text == "" {
			text = target
		}
		if sales.ValidURL(target) {
			out.WriteString(r.link(target, emphasis(esc(text))))
		} else {
			out.WriteString(emphasis(esc(text)))
		}
		s = s[loc[1]:]
	}
}

func (r *renderer) autolink(s string) string {
	var out strings.Builder
	for {
		loc := bareURLRe.FindStringIndex(s)
		if loc == nil {
			out.WriteString(emphasis(esc(s)))
			return out.String()
		}
		u := strings.TrimRight(s[loc[0]:loc[1]], ".,;:!?")
		end := loc[0] + len(u)
		out.WriteString(emphasis(esc(s[:loc[0]])))
		if sales.ValidURL(u) {
			out.WriteString(r.link(u, esc(u)))
		} else {
			out.WriteString(esc(u))
		}
		s = s[end:]
	}
}

func (r *renderer) link(href, inner string) string {
	return `<a class="dm-link" href="` + esc(href) + `" style="color:` + r.t.Primary + `;text-decoration:underline;">` + inner + `</a>`
}

func emphasis(escaped string) string {
	s := boldStar.ReplaceAllString(escaped, "<strong>$1</strong>")
	s = boldLine.ReplaceAllString(s, "$1<strong>$2</strong>$3")
	for i := 0; i < 2; i++ { // neighbouring matches share a delimiter
		s = italicRe.ReplaceAllString(s, "$1<em>$2</em>$3")
	}
	return s
}
