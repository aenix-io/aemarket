package yamlsafe

import (
	"bytes"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Repaired is what Repair found in a file.
type Repaired struct {
	// Strings is how many strings were written wrong and are recovered.
	Strings int
	// Unsure is how many of them may have started with one more line break:
	// yaml.v3 writes "\n  a" and "  a" the same.
	Unsure int
}

// blockHeader is a line that opens a literal block the way yaml.v3 writes
// one: the indentation, list dashes and the marks of a long key, a key, the
// bar, the stated indentation and what to do with the last line breaks.
var blockHeader = regexp.MustCompile(
	`^( *)((?:- |\? |: )*)(|'(?:[^']|'')*': |"(?:[^"\\]|\\.)*": |(?:[^'" \-?:]|[-?:][^ ])(?:[^:]|:[^ ])*: )\|([0-9]?)([-+]?)$`)

// Repair recovers the strings yaml.v3 wrote wrong. The text of such a block
// is in the file whole, at the indentation yaml.v3 always uses at that
// place, so it is read from there and put in double quotes; everything else
// stays byte for byte. A file without the damage comes back as it is.
//
// The marks are the stated indentation 4, which is right only for a string
// that starts with a space at a place indented by 4, and a text that starts
// with a tab. Marshal leaves neither behind.
func Repair(data []byte) ([]byte, Repaired) {
	var res Repaired
	if !suspicious(data) {
		return data, res
	}
	s := string(data)
	var out strings.Builder
	from := 0
	for at := 0; at < len(s); {
		end := len(s)
		if n := strings.IndexByte(s[at:], '\n'); n >= 0 {
			end = at + n
		}
		// A string may start with a separator, which then ends the header.
		line := s[at:end]
		if i := strings.IndexAny(line, "\u2028\u2029"); i >= 0 {
			line = line[:i]
		}
		m := blockHeader.FindStringSubmatch(line)
		if m == nil {
			at = end + 1
			continue
		}
		parent, indent := place(m[1], m[2], m[3])
		text, next := blockText(s, at+len(line), indent, m[5])
		head := at + strings.LastIndexByte(line, '|')
		at = next
		stated := m[4] == "4"
		sure := true
		switch {
		case !stated && (m[4] != "" || !strings.HasPrefix(text, "\t")):
			continue // read as it was written
		case stated && s[head+len("|4")+len(m[5])] != '\n':
			// It starts with a separator, and none was lost.
		case stated && strings.HasPrefix(text, " "):
			if indent-parent == 4 {
				continue
			}
			sure = false
		case stated:
			text = "\n" + text
		}
		q, err := quote(text)
		if err != nil {
			return data, Repaired{}
		}
		out.WriteString(s[from:head] + q + "\n")
		from = next
		res.Strings++
		if !sure {
			res.Unsure++
		}
	}
	if res.Strings == 0 {
		return data, res
	}
	out.WriteString(s[from:])
	fixed := []byte(out.String())
	var n yaml.Node
	if yaml.Unmarshal(fixed, &n) != nil {
		return data, Repaired{} // something else is wrong with it
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		fixed = bytes.TrimSuffix(fixed, []byte("\n"))
	}
	return fixed, res
}

// place is the column a block belongs to and the column yaml.v3 writes its
// text at.
func place(indent, marks, key string) (parent, text int) {
	col := len(indent) + len(marks)
	if key == "" && len(marks) > 0 {
		col -= 2
		if strings.HasSuffix(marks, "- ") {
			return col, col + 2
		}
	}
	return col, 4 * ((col + 4) / 4)
}

// blockText reads the text of a block back from how yaml.v3 writes it, from
// the end of the header on: each line of it after indent spaces, empty lines
// without them. It gives the text and where the next line of the file
// starts.
func blockText(s string, at, indent int, chomp string) (string, int) {
	var b strings.Builder
	pad := strings.Repeat(" ", indent)
	if at < len(s) && s[at] == '\n' {
		at++
	}
	start := true
	for at < len(s) {
		n := 1
		if strings.HasPrefix(s[at:], "\u2028") || strings.HasPrefix(s[at:], "\u2029") {
			n = 3
		}
		if n == 3 || s[at] == '\n' {
			b.WriteString(s[at : at+n])
			at += n
			start = true
			continue
		}
		if start {
			if !strings.HasPrefix(s[at:], pad) {
				break
			}
			at += indent
			start = false
			continue
		}
		b.WriteByte(s[at])
		at++
	}
	text := b.String()
	if chomp == "-" {
		text = strings.TrimSuffix(text, "\n")
	}
	return text, at
}
