// Package yamlsafe writes and reads the YAML files of the data repository.
//
// gopkg.in/yaml.v3 (v3.0.1) writes some multi-line strings so that they do
// not read back, or read back as another string: it writes a string with a
// line break as a literal block ("|"), and
//
//   - when the string starts with a space or a line break, it states the
//     block's indentation as 4 whatever it is; under a list it is 2, so the
//     file does not parse;
//   - when the string starts with a line break, that line break is lost;
//   - when the string starts with a tab, it does not state the indentation
//     at all, and the file does not parse.
//
// Marshal keeps yaml.v3's output wherever it reads back and writes the
// strings it gets wrong in double quotes; it never returns a file that does
// not hold the value it was given. Repair (repair.go) recovers the files
// written before.
package yamlsafe

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// ErrRoundTrip is a value that does not read back from its YAML as it was.
var ErrRoundTrip = errors.New("the YAML does not read back as it was written")

// Marshal is v as YAML, read back and compared with v before it is
// returned.
func Marshal(v any) ([]byte, error) {
	data, err := yaml.Marshal(v)
	if err != nil {
		return nil, err
	}
	first := check(data, v)
	if first == nil {
		return data, nil
	}
	for _, pick := range []func(string) bool{awkward, multiline} {
		if data, err = quoting(v, pick); err != nil {
			return nil, err
		}
		if check(data, v) == nil {
			return data, nil
		}
	}
	return nil, first
}

// Encode is the bytes Marshal writes for v, read back only when they hold
// something yaml.v3 may have got wrong: for versions and copies, which are
// made for every record shown. A caller that stores them uses Marshal.
func Encode(v any) ([]byte, error) {
	data, err := yaml.Marshal(v)
	if err != nil || !suspicious(data) {
		return data, err
	}
	return Marshal(v)
}

// Unmarshal reads YAML into v, repairing first what yaml.v3 wrote wrong.
func Unmarshal(data []byte, v any) error {
	fixed, _ := Repair(data)
	return yaml.Unmarshal(fixed, v)
}

// Copy converts from into to through YAML.
func Copy(from, to any) error {
	data, err := Encode(from)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(data, to)
}

// Valid reports why a file must not be written: it does not parse, or it
// has the marks of a string written wrong.
func Valid(data []byte) error {
	if _, r := Repair(data); r.Strings > 0 {
		return ErrRoundTrip
	}
	var n yaml.Node
	return yaml.Unmarshal(data, &n)
}

// suspicious reports YAML that may hold a string yaml.v3 writes wrong: a
// stated indentation, a tab where a line's text starts, a Unicode line or
// paragraph separator.
func suspicious(data []byte) bool {
	if bytes.Contains(data, []byte("|4")) || bytes.Contains(data, []byte("\u2028")) || bytes.Contains(data, []byte("\u2029")) {
		return true
	}
	for i := 0; ; {
		j := bytes.IndexByte(data[i:], '\t')
		if j < 0 {
			return false
		}
		i += j
		if t := bytes.TrimRight(data[:i], " "); len(t) < i && (len(t) == 0 || t[len(t)-1] == '\n') {
			return true
		}
		i++
	}
}

func isBreak(r rune) bool {
	return r == '\n' || r == '\r' || r == '\u0085' || r == '\u2028' || r == '\u2029'
}

// multiline reports a string that yaml.v3 may write over several lines.
func multiline(s string) bool { return strings.IndexFunc(s, isBreak) >= 0 }

// awkward reports a string that yaml.v3 may write wrong.
func awkward(s string) bool {
	if !multiline(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return r == ' ' || r == '\t' || isBreak(r)
}

// quote is a string in double quotes, on one line.
func quote(s string) (string, error) {
	raw, err := yaml.Marshal(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: s})
	if err != nil {
		return "", err
	}
	out := strings.TrimSuffix(string(raw), "\n")
	var back string
	if err := yaml.Unmarshal(raw, &back); err != nil || back != s || strings.Contains(out, "\n") {
		return "", fmt.Errorf("%w: a string of %d bytes", ErrRoundTrip, len(s))
	}
	return out, nil
}

// quoting is v as YAML with the strings pick chooses in double quotes. They
// are swapped for plain tokens while v is encoded, so the rest is written
// as always.
func quoting(v any, pick func(string) bool) ([]byte, error) {
	sw := &swapper{pick: pick, tokens: map[string]string{}}
	data, err := yaml.Marshal(sw.value(reflect.ValueOf(v)).Interface())
	if err != nil {
		return nil, err
	}
	pairs := make([]string, 0, 2*len(sw.tokens))
	for s, tok := range sw.tokens {
		q, err := quote(s)
		if err != nil {
			return nil, err
		}
		pairs = append(pairs, tok, q)
	}
	return []byte(strings.NewReplacer(pairs...).Replace(string(data))), nil
}

type swapper struct {
	pick   func(string) bool
	tokens map[string]string // by string
}

func (sw *swapper) token(s string) string {
	tok, ok := sw.tokens[s]
	if !ok {
		h := sha256.Sum256([]byte(s))
		// Ends with a letter, so that no token starts another; long, so
		// that a map's key is written in the form a long key needs.
		tok = "yamlsafe-" + hex.EncodeToString(h[:]) + strings.Repeat("-", 64) + strconv.Itoa(len(sw.tokens)) + "z"
		sw.tokens[s] = tok
	}
	return tok
}

// value is a copy of v with the picked strings swapped.
func (sw *swapper) value(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.String:
		if !sw.pick(v.String()) {
			return v
		}
		out := reflect.New(v.Type()).Elem()
		out.SetString(sw.token(v.String()))
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		for i := range v.NumField() {
			if out.Field(i).CanSet() {
				out.Field(i).Set(sw.value(v.Field(i)))
			}
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(sw.value(v.Index(i)))
		}
		return out
	case reflect.Array:
		out := reflect.New(v.Type()).Elem()
		for i := range v.Len() {
			out.Index(i).Set(sw.value(v.Index(i)))
		}
		return out
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		for it := v.MapRange(); it.Next(); {
			out.SetMapIndex(sw.value(it.Key()), sw.value(it.Value()))
		}
		return out
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		out := reflect.New(v.Type()).Elem()
		out.Set(sw.value(v.Elem()))
		return out
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		out := reflect.New(v.Type().Elem())
		out.Elem().Set(sw.value(v.Elem()))
		return out
	}
	return v
}

// check reads data back into a new value of v's type and compares.
func check(data []byte, v any) error {
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer && !rv.IsNil() {
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return nil
	}
	back := reflect.New(rv.Type())
	if err := yaml.Unmarshal(data, back.Interface()); err != nil {
		return fmt.Errorf("%w: %w", ErrRoundTrip, err)
	}
	if at := differ(rv, back.Elem()); at != "" {
		return fmt.Errorf("%w: %s differs", ErrRoundTrip, strings.TrimPrefix(at, "."))
	}
	return nil
}

var timeType = reflect.TypeFor[time.Time]()

// differ is the place of the first difference between a value and what was
// read back, "" when there is none. What YAML does not keep is no
// difference: fields it leaves out, nil and empty, the type of a number in
// an any.
func differ(a, b reflect.Value) string {
	if a.Kind() == reflect.Interface || b.Kind() == reflect.Interface {
		return differAny(a, b)
	}
	if a.Type() == timeType {
		if !a.Interface().(time.Time).Equal(b.Interface().(time.Time)) {
			return "."
		}
		return ""
	}
	switch a.Kind() {
	case reflect.String:
		if a.String() != b.String() {
			return "."
		}
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return differEmpty(a, b)
		}
		return differ(a.Elem(), b.Elem())
	case reflect.Struct:
		for i := range a.NumField() {
			f := a.Type().Field(i)
			tag := f.Tag.Get("yaml")
			if !f.IsExported() || tag == "-" {
				continue
			}
			if at := differ(a.Field(i), b.Field(i)); at != "" {
				return "." + f.Name + at
			}
		}
	case reflect.Slice, reflect.Array:
		if a.Len() != b.Len() {
			return "."
		}
		for i := range a.Len() {
			if at := differ(a.Index(i), b.Index(i)); at != "" {
				return "[" + strconv.Itoa(i) + "]" + at
			}
		}
	case reflect.Map:
		if a.Len() != b.Len() {
			return "."
		}
		for it := a.MapRange(); it.Next(); {
			v := b.MapIndex(it.Key())
			if !v.IsValid() {
				return "."
			}
			if at := differ(it.Value(), v); at != "" {
				return "." + fmt.Sprint(it.Key()) + at
			}
		}
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if !a.Equal(b) {
			return "."
		}
	}
	return ""
}

// differEmpty compares two pointers one of which is nil: a pointer to
// nothing but zero values may read back as nil, and the other way round.
func differEmpty(a, b reflect.Value) string {
	for _, p := range []reflect.Value{a, b} {
		if !p.IsNil() && !p.Elem().IsZero() {
			return "."
		}
	}
	return ""
}

// differAny compares values an any holds: the strings, wherever they are.
func differAny(a, b reflect.Value) string {
	for _, p := range []*reflect.Value{&a, &b} {
		for p.IsValid() && (p.Kind() == reflect.Interface || p.Kind() == reflect.Pointer) {
			*p = p.Elem()
		}
	}
	if !a.IsValid() || !b.IsValid() {
		if a.IsValid() && !a.IsZero() || b.IsValid() && !b.IsZero() {
			return "."
		}
		return ""
	}
	switch {
	case a.Kind() == reflect.String && b.Kind() == reflect.String:
		if a.String() != b.String() {
			return "."
		}
	case a.Kind() == reflect.String || b.Kind() == reflect.String:
		// A time or a number in an any stays what it is; a string must.
		if a.Kind() == reflect.String {
			return "."
		}
	case a.Kind() == reflect.Slice && b.Kind() == reflect.Slice:
		if a.Len() != b.Len() {
			return "."
		}
		for i := range a.Len() {
			if at := differAny(a.Index(i), b.Index(i)); at != "" {
				return "[" + strconv.Itoa(i) + "]" + at
			}
		}
	case a.Kind() == reflect.Map && b.Kind() == reflect.Map:
		if a.Len() != b.Len() {
			return "."
		}
		read := map[string]reflect.Value{}
		for it := b.MapRange(); it.Next(); {
			read[fmt.Sprint(it.Key().Interface())] = it.Value()
		}
		for it := a.MapRange(); it.Next(); {
			k := fmt.Sprint(it.Key().Interface())
			v, ok := read[k]
			if !ok {
				return "."
			}
			if at := differAny(it.Value(), v); at != "" {
				return "." + k + at
			}
		}
	}
	return ""
}
