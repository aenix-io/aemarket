package sales

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Fold makes a text comparable the way people type a search: without case
// and without the accents of Latin letters, so "Julich" finds "Jülich",
// "munchen" finds "München" and "yazili" finds "Yazılı". Letters that are
// not a Latin letter with a mark keep their identity apart from case:
// Cyrillic "й" and "ё" stay themselves.
func Fold(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if x, ok := foldSpecial[r]; ok {
			b.WriteString(x)
			continue
		}
		if r < 0x80 {
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		if !unicode.Is(unicode.Latin, r) {
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		// A Latin letter: decompose it and drop the marks.
		for _, d := range norm.NFKD.String(string(r)) {
			if unicode.Is(unicode.Mn, d) {
				continue
			}
			if x, ok := foldSpecial[d]; ok {
				b.WriteString(x)
				continue
			}
			b.WriteRune(unicode.ToLower(d))
		}
	}
	return b.String()
}

// foldSpecial are the letters that do not decompose into a base letter and
// a mark, and the Turkish dotted and dotless i, whose lower case is not
// the plain i.
var foldSpecial = map[rune]string{
	'ß': "ss", 'ẞ': "ss",
	'ø': "o", 'Ø': "o",
	'ł': "l", 'Ł': "l",
	'ı': "i", 'İ': "i",
	'đ': "d", 'Đ': "d",
	'æ': "ae", 'Æ': "ae",
	'œ': "oe", 'Œ': "oe",
	'þ': "th", 'Þ': "th",
	'ð': "d", 'Ð': "d",
}

// FoldContains says whether text holds the query, both folded.
func FoldContains(text, query string) bool {
	return strings.Contains(Fold(text), Fold(query))
}
