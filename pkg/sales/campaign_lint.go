package sales

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/aenix-io/aemarket/pkg/platform/mail"
)

// UnsubscribePlaceholder is where the renderer puts the unsubscribe link;
// the sender replaces it with each recipient's signed one-click URL.
const UnsubscribePlaceholder = mail.UnsubscribePlaceholder

// LintSeverity is how serious a content warning is. An error blocks
// sending; a warning and a note are shown in the checklist.
type LintSeverity string

// The severities.
const (
	LintError   LintSeverity = "error"
	LintWarning LintSeverity = "warning"
	LintInfo    LintSeverity = "info"
)

// LintIssue is one finding of the content check.
type LintIssue struct {
	Code     string       `json:"code"`
	Severity LintSeverity `json:"severity"`
	Message  string       `json:"message"`
	// Hint is for administrators: the server setting that fixes an issue
	// only they can fix. The interface does not show it to others.
	Hint string `json:"hint,omitempty"`
}

// RenderedParts are the two bodies of a rendered campaign.
type RenderedParts struct {
	HTML string
	Text string
}

// LintBlocking reports an issue that blocks sending.
func LintBlocking(issues []LintIssue) bool {
	for _, i := range issues {
		if i.Severity == LintError {
			return true
		}
	}
	return false
}

// SpamWords are phrases that spam filters weigh against a subject, in
// English, Russian and German; matched case-insensitively on word bounds.
var SpamWords = []string{
	// English
	"free", "100% free", "act now", "limited time", "urgent", "winner", "you won", "congratulations",
	"cash", "earn money", "make money", "risk-free", "risk free", "guarantee", "guaranteed", "no cost",
	"click here", "buy now", "order now", "special promotion", "exclusive deal", "best price", "cheap",
	"discount", "bonus", "prize", "credit card", "double your", "million dollars", "once in a lifetime",
	"what are you waiting for", "don't miss", "last chance", "apply now", "call now", "offer expires",
	"lowest price", "no obligation", "100%", "$$$",
	// Russian
	"бесплатно", "срочно", "только сегодня", "скидка", "акция", "выигрыш", "вы выиграли", "приз",
	"заработок", "заработать", "деньги", "гарантия", "гарантированно", "жми", "кликни", "успей",
	"последний шанс", "специальное предложение", "лучшая цена", "дёшево", "дешево", "без риска",
	"бонус", "распродажа",
	// German
	"kostenlos", "gratis", "gewinn", "gewinner", "sie haben gewonnen", "dringend", "nur heute",
	"rabatt", "sonderangebot", "jetzt kaufen", "jetzt bestellen", "letzte chance", "garantiert",
	"geld verdienen", "risikofrei", "bestpreis", "klicken sie hier", "angebot endet",
}

// URLShorteners are link shorteners that filters distrust: the target is
// hidden, so spammers use them.
var URLShorteners = []string{
	"bit.ly", "bitly.com", "tinyurl.com", "t.co", "goo.gl", "ow.ly", "is.gd", "buff.ly", "rebrand.ly",
	"cutt.ly", "shorturl.at", "tiny.cc", "rb.gy", "t.ly", "v.gd", "s.id", "clck.ru", "lnkd.in", "shorte.st",
	"adf.ly", "bl.ink", "short.io", "tiny.one",
}

// The limits of the content check.
const (
	LintMaxLinks       = 15
	LintMinWordsPerImg = 50
	LintMaxSubjectLen  = 78
)

var (
	mdLinkRe  = regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]+)\)`)
	bareURLRe = regexp.MustCompile(`https?://[^\s<>"')\]]+`)
)

// MarkdownLinks are the targets of the [text](url) links of limited
// Markdown, and of bare http(s) URLs outside them.
func MarkdownLinks(text string) []string {
	var out []string
	for _, m := range mdLinkRe.FindAllStringSubmatch(text, -1) {
		out = append(out, m[2])
	}
	rest := mdLinkRe.ReplaceAllString(text, "$1")
	for _, u := range bareURLRe.FindAllString(rest, -1) {
		out = append(out, strings.TrimRight(u, ".,;:!?"))
	}
	return out
}

// MarkdownPlain strips the limited Markdown to its words.
func MarkdownPlain(text string) string {
	t := mdLinkRe.ReplaceAllString(text, "$1")
	t = strings.NewReplacer("**", "", "__", "").Replace(t)
	return t
}

// BlockLinks lists every link of a body: text and quote links, image links
// and buttons, columns included.
func BlockLinks(blocks []Block) []string {
	var out []string
	for _, b := range blocks {
		switch b.Type {
		case BlockText, BlockQuote:
			out = append(out, MarkdownLinks(b.Text)...)
		case BlockImage:
			if b.Link != "" {
				out = append(out, b.Link)
			}
		case BlockButton:
			out = append(out, b.URL)
		case BlockColumns:
			for _, col := range b.Columns {
				out = append(out, BlockLinks(col)...)
			}
		}
	}
	return out
}

// blockStats counts the words of text and the images of a body.
func blockStats(blocks []Block) (words, images int) {
	for _, b := range blocks {
		switch b.Type {
		case BlockHeading, BlockText, BlockQuote:
			words += len(strings.Fields(MarkdownPlain(b.Text)))
		case BlockButton:
			words += len(strings.Fields(b.Label))
		case BlockImage:
			images++
		case BlockColumns:
			for _, col := range b.Columns {
				w, i := blockStats(col)
				words += w
				images += i
			}
		}
	}
	return words, images
}

func containsPhrase(lower, phrase string) bool {
	for from := 0; ; {
		i := strings.Index(lower[from:], phrase)
		if i < 0 {
			return false
		}
		i += from
		before, after := rune(' '), rune(' ')
		if i > 0 {
			before = lastRune(lower[:i])
		}
		if j := i + len(phrase); j < len(lower) {
			after = []rune(lower[j:])[0]
		}
		if !isWordRune(before) && !isWordRune(after) {
			return true
		}
		from = i + len(phrase)
	}
}

func lastRune(s string) rune {
	r := []rune(s)
	return r[len(r)-1]
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// LintCampaign checks the content of a campaign before sending: the
// subject (empty, too long, spam words, capitals, exclamation marks), the
// body (image-only or too little text for its images, more than 15 links,
// link shorteners, plain-http links, images without alt text) and the
// rendered parts (a missing plain-text part, a missing unsubscribe link).
func LintCampaign(c Campaign, r RenderedParts) []LintIssue {
	var out []LintIssue
	add := func(code string, sev LintSeverity, format string, a ...any) {
		out = append(out, LintIssue{Code: code, Severity: sev, Message: fmt.Sprintf(format, a...)})
	}
	subject := strings.TrimSpace(c.Subject)
	if subject == "" {
		add("subject_empty", LintError, "The subject is empty.")
	} else {
		if n := len([]rune(subject)); n > LintMaxSubjectLen {
			add("subject_long", LintWarning, "The subject has %d characters; mail clients cut it after about %d.", n, LintMaxSubjectLen)
		}
		lower := strings.ToLower(subject)
		var hits []string
		for _, w := range SpamWords {
			if containsPhrase(lower, w) {
				hits = append(hits, w)
			}
		}
		if len(hits) > 0 {
			add("subject_spam_words", LintWarning, "The subject has words spam filters weigh against it: %s.", strings.Join(hits, ", "))
		}
		upper, letters := 0, 0
		for _, ch := range subject {
			if unicode.IsLetter(ch) {
				letters++
				if unicode.IsUpper(ch) {
					upper++
				}
			}
		}
		if letters >= 8 && upper*10 >= letters*7 {
			add("subject_caps", LintWarning, "The subject is written in capitals; filters and readers take it for shouting.")
		}
		if strings.Contains(subject, "!!") || strings.Count(subject, "!") > 1 {
			add("subject_exclamations", LintWarning, "The subject has several exclamation marks.")
		}
		if strings.Contains(subject, "$$") || strings.Contains(subject, "€€") {
			add("subject_currency", LintWarning, "The subject repeats currency signs.")
		}
	}
	if strings.TrimSpace(c.Preheader) == "" {
		add("preheader_empty", LintInfo, "There is no preheader; clients will show the first words of the body next to the subject.")
	}
	if err := ValidateBlocks(c.Blocks); err != nil {
		add("blocks_invalid", LintError, "%s.", err)
	}
	words, images := blockStats(c.Blocks)
	switch {
	case images > 0 && words == 0:
		add("image_only", LintError, "The body is images only; filters treat a mail without text as spam and readers with images off see nothing.")
	case images > 0 && words < images*LintMinWordsPerImg:
		add("low_text_ratio", LintWarning, "The body has %d words for %d images; keep at least %d words per image.", words, images, LintMinWordsPerImg)
	case words == 0:
		add("no_text", LintError, "The body has no text.")
	}
	links := BlockLinks(c.Blocks)
	if len(links) > LintMaxLinks {
		add("too_many_links", LintWarning, "The body has %d links; more than %d looks like spam.", len(links), LintMaxLinks)
	}
	var short, plain []string
	for _, l := range links {
		u, err := url.Parse(l)
		if err != nil || u.Host == "" {
			continue
		}
		host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
		for _, s := range URLShorteners {
			if host == s {
				short = append(short, l)
				break
			}
		}
		if strings.EqualFold(u.Scheme, "http") {
			plain = append(plain, l)
		}
	}
	if len(short) > 0 {
		add("url_shortener", LintError, "Links go through shorteners that filters distrust: %s. Link to the target itself.", strings.Join(short, ", "))
	}
	if len(plain) > 0 {
		add("http_links", LintWarning, "Links without https: %s.", strings.Join(plain, ", "))
	}
	if strings.TrimSpace(r.Text) == "" {
		add("no_plain_text", LintError, "The plain-text part is missing; filters expect it next to the HTML.")
	}
	if !strings.Contains(r.HTML, UnsubscribePlaceholder) || !strings.Contains(r.Text, UnsubscribePlaceholder) {
		add("no_unsubscribe", LintError, "The unsubscribe link is missing from the HTML or the plain-text part.")
	}
	return out
}
