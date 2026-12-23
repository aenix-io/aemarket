package yamlsafe

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// record has a string at every kind of place the records have one.
type record struct {
	First string           `yaml:"first,omitempty"`
	List  []string         `yaml:"list,omitempty"`
	Items []item           `yaml:"items,omitempty"`
	Any   map[string]any   `yaml:"any,omitempty"`
	Ptr   *item            `yaml:"ptr,omitempty"`
	Keys  map[string]item  `yaml:"keys,omitempty"`
	Deep  []map[string]any `yaml:"deep,omitempty"`
	Last  string           `yaml:"last,omitempty"`
	Extra map[string]any   `yaml:",inline"`
}

type item struct {
	Body string   `yaml:"body,omitempty"`
	Tags []string `yaml:"tags,omitempty"`
	Next string   `yaml:"next,omitempty"`
}

// everywhere is a record with s at every place.
func everywhere(s string) record {
	return record{First: s, List: []string{"x", s, s}, Items: []item{{Body: s, Tags: []string{s}, Next: "n"}, {Next: s}}, Ptr: &item{Body: s, Next: "n"},
		Any:  map[string]any{"a": s, "b": []any{s, map[string]any{"c": s, "d": []any{[]any{s}}}}, "n": 1},
		Keys: map[string]item{"k": {Body: s}}, Deep: []map[string]any{{"a": s, "z": "z"}}, Last: s, Extra: map[string]any{"zz": s}}
}

// pieces are what the random strings are made of.
var pieces = []string{" ", "  ", "    ", "\n", "\n\n", "\t", "\r\n", "\r", "\u0085", "\u2028", "\u2029", "\uFEFF", "\u00a0", "a", "word", "Ünï", "日本", "👩‍🚀",
	"\x00", "\x07", "\x1b", "\x7f", "#", "# x", "- ", "-", ": ", "k: |4-", "|4-", "|-", "|", ">", "? ", "'", "\"", "\\", "%", "@", "`", "&a", "*a", "!t", "{", "}", "[", ",", "---", "...",
	"null", "true", "~", "1", "0x1", "1e3", "2026-12-01", "<<", "=", "<p class=\"x\">", "</p>"}

func random(r *rand.Rand) string {
	var b strings.Builder
	for range r.IntN(9) {
		b.WriteString(pieces[r.IntN(len(pieces))])
	}
	return b.String()
}

var shapes = []string{"", " ", "\n", "\n\n", "\n\n\n", "a", "a\n", "a\n\n", "a\n\n\n", "\na", "\n\na", "\na\n", "\n  a\n b", "\n a", "  a\nb", " a\n", "\ta\nb", "\n\ta", "a\n\tb",
	"a\n  b\n", "a \nb", "a\r\nb", "\r\na", "a\rb", "a\u2028b", "\u2028a\nb", "a\nb\u2028c", "\u2029", "\uFEFFa\nb", "\n<html>\n  <p>x</p>\n\n</html>\n", "   \n   ", "\t\n",
	"k: |4-\n    x", "|4-\n    x\n", "\n- a: |4-\n", "a\n---\nb", "# a\nb", "\n# a", strings.Repeat("x", 5000) + "\n" + strings.Repeat("y z ", 5000), "\n" + strings.Repeat("long ", 9000)}

func TestMarshalReadsBack(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	n := 4000
	if testing.Short() {
		n = 500
	}
	for i := range len(shapes) + n {
		s := ""
		if i < len(shapes) {
			s = shapes[i]
		} else {
			s = random(r)
		}
		checkString(t, s)
	}
}

func FuzzMarshal(f *testing.F) {
	for _, s := range shapes {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { checkString(t, s) })
}

func checkString(t *testing.T, s string) {
	t.Helper()
	v := everywhere(s)
	old, err := yaml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	data, err := Marshal(v)
	if err != nil {
		t.Fatalf("%q: %v\n%s", s, err, old)
	}
	var back record
	if err := yaml.Unmarshal(data, &back); err != nil || !reflect.DeepEqual(norm(back), norm(v)) {
		t.Fatalf("%q does not read back: %v\n%s", s, err, data)
	}
	if enc, err := Encode(v); err != nil || string(enc) != string(data) {
		t.Fatalf("%q: Encode is not what Marshal writes: %v", s, err)
	}
	if err := Valid(data); err != nil {
		t.Fatalf("%q: a good file is refused: %v\n%s", s, err, data)
	}
	if got, rep := Repair(data); rep.Strings != 0 || string(got) != string(data) {
		t.Fatalf("%q: a good file is repaired:\n%s", s, data)
	}
	// Where yaml.v3 is right, not a byte changes.
	var was record
	right := yaml.Unmarshal(old, &was) == nil && reflect.DeepEqual(norm(was), norm(v))
	if right && string(old) != string(data) {
		t.Fatalf("%q: a file that was right changed", s)
	}
	// What it wrote wrong is recovered.
	fixed, rep := Repair(old)
	var got record
	if err := yaml.Unmarshal(fixed, &got); err != nil {
		t.Fatalf("%q is not recovered: %v\n%s", s, err, old)
	}
	want := v
	if strings.HasPrefix(s, "\n ") && rep.Unsure > 0 {
		// "\n a" is written as " a", and the repair says it is not sure.
		want = everywhere(s[1:])
	}
	if !reflect.DeepEqual(norm(got), norm(want)) {
		t.Fatalf("%q is recovered as another string:\n%s\n%s", s, old, fixed)
	}
	if again, rep := Repair(fixed); rep.Strings != 0 || string(again) != string(fixed) {
		t.Fatalf("%q: a second repair changes the file", s)
	}
}

// norm drops what the struct's tags leave out: empty strings.
func norm(r record) record {
	raw := r
	if len(raw.Extra) == 0 {
		raw.Extra = nil
	}
	return raw
}

type named struct {
	Skip string `yaml:"-"`
	Name string `yaml:"name"`
	N    int    `yaml:"n"`
}

func TestDiffer(t *testing.T) {
	a := named{Skip: "x", Name: "a", N: 1}
	for _, tc := range []struct {
		b    named
		want string
	}{{named{Name: "a", N: 1}, ""}, {named{Name: "b", N: 1}, ".Name."}, {named{Name: "a", N: 2}, ".N."}} {
		if got := differ(reflect.ValueOf(a), reflect.ValueOf(tc.b)); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.b, got, tc.want)
		}
	}
	if _, err := Marshal(map[string]string{"\n a": "x", "\tb\nc" + strings.Repeat("d", 300): "\n"}); err != nil {
		t.Errorf("multi-line keys: %v", err)
	}
}

func TestValid(t *testing.T) {
	for data, ok := range map[string]bool{"a: 1\n": true, "a: [\n": false, "a: |4-\n    b\n": false, "l:\n    - |4-\n        b\n": false, "a: |-\n    b\n": true, "": true} {
		if err := Valid([]byte(data)); (err == nil) != ok {
			t.Errorf("%q: %v", data, err)
		}
	}
}
