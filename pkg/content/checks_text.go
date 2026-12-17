package content

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// The text units the destinations count in, and the text transforms the
// connectors need (LinkedIn's escaping, Bluesky's facets). The composer
// mirrors them in web/src/content/checks.ts with the shared vectors of
// testdata/check_vectors.json.

// URLPattern finds the links a network turns into short links: http(s)
// URLs up to whitespace, without trailing punctuation.
var URLPattern = regexp.MustCompile(`https?://[^\s<>"]+[^\s<>".,;:!?)\]}'»]`)

// MentionPattern finds @handle mentions (Bluesky handles are domains;
// Mastodon's are user@instance).
var mentionPattern = regexp.MustCompile(`(^|[\s(])(@([a-zA-Z0-9_]+(?:[.-][a-zA-Z0-9_]+)*(?:@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,})?))`)

// HashtagPattern finds #tags.
var hashtagPattern = regexp.MustCompile(`(^|\s)(#([\p{L}\p{N}_]*\p{L}[\p{L}\p{N}_]*))`)

// Graphemes counts user-perceived characters (Bluesky's unit).
func Graphemes(s string) int { return uniseg.GraphemeClusterCount(s) }

// URLs are the links of a text.
func URLs(s string) []string { return URLPattern.FindAllString(s, -1) }

// ShortURLLength is what X and Mastodon count a link as.
const ShortURLLength = 23

// xWeight is the weight of one code point in X's count (twitter-text
// config v3): 1 inside the light ranges, else 2; the limit is 280 at
// weight 1.
func xWeight(r rune) int {
	switch {
	case r <= 4351, r >= 8192 && r <= 8205, r >= 8208 && r <= 8223, r >= 8242 && r <= 8247:
		return 1
	}
	return 2
}

// isEmojiCluster reports a grapheme cluster that is an emoji (X counts any
// emoji sequence as 2).
func isEmojiCluster(c string) bool {
	for _, r := range c {
		if r == 0x200D || r == 0xFE0F || (r >= 0x1F000 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) || (r >= 0x1F1E6 && r <= 0x1F1FF) {
			return true
		}
	}
	return false
}

// XLength is X's weighted length of a text: each link 23, each emoji 2,
// CJK and other heavy characters 2, the rest 1.
func XLength(s string) int {
	n, prev := 0, 0
	for _, loc := range URLPattern.FindAllStringIndex(s, -1) {
		n += xPlain(s[prev:loc[0]]) + ShortURLLength
		prev = loc[1]
	}
	return n + xPlain(s[prev:])
}

func xPlain(s string) int {
	n := 0
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		c := g.Str()
		if isEmojiCluster(c) {
			n += 2
			continue
		}
		for _, r := range c {
			n += xWeight(r)
		}
	}
	return n
}

// MastodonLength is Mastodon's count: characters, each link 23, a mention
// only by its username part.
func MastodonLength(s string) int {
	n := 0
	locs := URLPattern.FindAllStringIndex(s, -1)
	prev := 0
	for _, loc := range locs {
		n += mastodonPlain(s[prev:loc[0]]) + ShortURLLength
		prev = loc[1]
	}
	return n + mastodonPlain(s[prev:])
}

var mastodonMention = regexp.MustCompile(`@([a-zA-Z0-9_]+)@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}`)

func mastodonPlain(s string) int {
	s = mastodonMention.ReplaceAllString(s, "@$1")
	return utf8.RuneCountInString(s)
}

// Characters is the plain count in code points (LinkedIn, Telegram after
// parsing, YouTube, Habr titles).
func Characters(s string) int { return utf8.RuneCountInString(s) }

// linkedInReserved are the characters LinkedIn's little text format
// reserves; in plain text they are backslash-escaped.
const linkedInReserved = `\|{}@[]()<>#*_~`

// EscapeLinkedIn escapes the reserved characters of a commentary, keeping
// #hashtags (a # before a word) as hashtags.
func EscapeLinkedIn(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i, r := range rs {
		if strings.ContainsRune(linkedInReserved, r) {
			if r == '#' && i+1 < len(rs) && isWordRune(rs[i+1]) && (i == 0 || !isWordRune(rs[i-1])) {
				b.WriteRune(r)
				continue
			}
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// SeeMoreCut is where LinkedIn's feed cuts a post behind "…see more":
// about 210 characters, or the third line, whichever comes first.
const SeeMoreCut = 210

// SeeMore is the part of a LinkedIn post shown before "…see more"; cut
// reports that the rest is hidden.
func SeeMore(s string) (shown string, cut bool) {
	lines := strings.SplitN(s, "\n", 4)
	if len(lines) > 3 {
		shown = strings.Join(lines[:3], "\n")
		cut = true
	} else {
		shown = s
	}
	if rs := []rune(shown); len(rs) > SeeMoreCut {
		shown, cut = string(rs[:SeeMoreCut]), true
	}
	return shown, cut
}

// Facet is a Bluesky rich-text annotation: a byte range of the UTF-8 text
// and what it is.
type Facet struct {
	// ByteStart and ByteEnd are UTF-8 byte offsets, end exclusive.
	ByteStart int `json:"byteStart"`
	ByteEnd   int `json:"byteEnd"`
	// Kind: link, mention or tag.
	Kind string `json:"kind"`
	// Value: the URI, the handle (without @) or the tag (without #).
	Value string `json:"value"`
}

// BlueskyFacets finds the links, mentions and hashtags of a post with
// their byte offsets. A mention carries the handle; the connector resolves
// it to a DID.
func BlueskyFacets(s string) []Facet {
	var out []Facet
	for _, loc := range URLPattern.FindAllStringIndex(s, -1) {
		out = append(out, Facet{ByteStart: loc[0], ByteEnd: loc[1], Kind: "link", Value: s[loc[0]:loc[1]]})
	}
	inLink := func(i int) bool {
		for _, f := range out {
			if f.Kind == "link" && i >= f.ByteStart && i < f.ByteEnd {
				return true
			}
		}
		return false
	}
	for _, m := range mentionPattern.FindAllStringSubmatchIndex(s, -1) {
		start, end := m[4], m[5]
		handle := s[m[6]:m[7]]
		if inLink(start) || !strings.Contains(handle, ".") {
			continue
		}
		out = append(out, Facet{ByteStart: start, ByteEnd: end, Kind: "mention", Value: strings.TrimSuffix(handle, ".")})
	}
	for _, m := range hashtagPattern.FindAllStringSubmatchIndex(s, -1) {
		start, end := m[4], m[5]
		if inLink(start) {
			continue
		}
		out = append(out, Facet{ByteStart: start, ByteEnd: end, Kind: "tag", Value: s[m[6]:m[7]]})
	}
	sortFacets(out)
	return out
}

func sortFacets(fs []Facet) {
	for i := 1; i < len(fs); i++ {
		for j := i; j > 0 && fs[j].ByteStart < fs[j-1].ByteStart; j-- {
			fs[j], fs[j-1] = fs[j-1], fs[j]
		}
	}
}
