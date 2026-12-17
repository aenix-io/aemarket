package content

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Hash is the editor's version mark of a text: a save names the hash it
// started from, and a different current hash refuses it.
func Hash(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])[:16]
}

var (
	frontMatterRe = regexp.MustCompile(`(?s)\A---\n(.*?)\n---\n?`)
	fmTitleRe     = regexp.MustCompile(`(?m)^title:\s*["']?(.*?)["']?\s*$`)
	headingMarkRe = regexp.MustCompile(`^#+\s*`)
)

// TitleOf is a text's title: the front matter's title, else its first line
// that is not markup, without the heading marks.
func TitleOf(text string) string {
	if m := frontMatterRe.FindStringSubmatchIndex(text); m != nil {
		fm := text[m[2]:m[3]]
		if t := fmTitleRe.FindStringSubmatch(fm); t != nil {
			return clip(t[1])
		}
		text = text[m[1]:]
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "---") || strings.HasPrefix(line, "<!--") ||
			strings.HasPrefix(line, "![") || strings.HasPrefix(line, ">") || strings.HasPrefix(line, "|") {
			continue
		}
		return clip(strings.Trim(headingMarkRe.ReplaceAllString(line, ""), "*_ "))
	}
	return ""
}

// clipRunes is the most runes a title keeps.
const clipRunes = 200

// clip cuts s to clipRunes runes.
func clip(s string) string {
	r := []rune(s)
	if len(r) > clipRunes {
		return string(r[:clipRunes])
	}
	return s
}

// ImageRef is one image in a Markdown text.
type ImageRef struct {
	Alt   string
	Src   string
	Title string
	// Line is the 1-based line it is on.
	Line int
}

var imageRe = regexp.MustCompile(`!\[([^\]\n]*)\]\(([^)\s]+)(?:\s+"([^"\n]*)")?\)`)

// Images lists the images of a text outside code blocks, in order.
func Images(text string) []ImageRef {
	var out []ImageRef
	for _, l := range proseLines(text) {
		for _, m := range imageRe.FindAllStringSubmatch(l.text, -1) {
			out = append(out, ImageRef{Alt: m[1], Src: m[2], Title: m[3], Line: l.no})
		}
	}
	return out
}

// LocalImage reports an image source that names a file next to the text,
// not an address on the web.
func LocalImage(src string) bool {
	s := strings.ToLower(src)
	return src != "" && !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") &&
		!strings.HasPrefix(s, "data:") && !strings.HasPrefix(src, "/") && !strings.HasPrefix(src, "#")
}

// CleanImageName makes a Markdown image path a safe store key: relative,
// slash-separated, at most 200 bytes, climbing at most two folders up
// (../img/a.png: the owner's older articles share a picture folder, and
// the projects dashboard serves them within the project). "" when it
// cannot be.
func CleanImageName(src string) string {
	src = strings.TrimPrefix(strings.TrimSpace(src), "./")
	if src == "" || strings.HasPrefix(src, "/") || strings.Contains(src, "\\") || len(src) > 200 {
		return ""
	}
	c := path.Clean(src)
	rest := c
	for range 2 {
		rest = strings.TrimPrefix(rest, "../")
	}
	if rest == "." || rest == ".." || strings.HasPrefix(rest, "../") {
		return ""
	}
	for _, r := range c {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	return c
}

var imgNumRe = regexp.MustCompile(`^img/(\d+)\.[A-Za-z0-9]+$`)

// NextImageName is the next free img/NN.ext for a pasted or dropped
// picture: one past the highest number on file.
func NextImageName(images map[string]Image, ext string) string {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	if ext == "" || len(ext) > 5 {
		ext = "png"
	}
	if ext == "jpeg" {
		ext = "jpg"
	}
	high := 0
	for name := range images {
		if m := imgNumRe.FindStringSubmatch(name); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n > high {
				high = n
			}
		}
	}
	return fmt.Sprintf("img/%02d.%s", high+1, ext)
}

// ImageExt is the file extension of an image's media type.
func ImageExt(mediaType string) string {
	switch mediaType {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpg"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	case "image/svg+xml":
		return "svg"
	}
	return ""
}

// SlugOf makes a URL slug of a title; Cyrillic is transliterated.
func SlugOf(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case translit[r] != "":
			b.WriteString(translit[r])
			dash = false
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			// other scripts are dropped
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 80 {
		s = strings.TrimRight(s[:80], "-")
	}
	return s
}

var translit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i",
	'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t",
	'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch", 'ы': "y", 'э': "e",
	'ю': "yu", 'я': "ya",
}

// line is one line of a text with its number.
type line struct {
	no   int
	text string
}

// proseLines are the lines outside fenced code blocks and front matter.
func proseLines(text string) []line {
	var out []line
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	fence := ""
	start := 0
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				start = i + 1
				break
			}
		}
	}
	for i := start; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:3]
			continue
		}
		out = append(out, line{no: i + 1, text: l})
	}
	return out
}
