package gdpr

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
)

// Form submissions and consents used to be stored with the visitor's IP
// address (and a submission with the browser's user agent). ScrubVisitors
// takes them out of the whole history; a record written today has neither.

var (
	submissionKeys = []string{"ip", "user_agent"}
	consentKeys    = []string{"ip", "confirm_ip"}
	// visitorDirs are the folders whose files held them; undo/ keeps whole
	// records in the Trash and the undo list.
	visitorDirs = []string{"submissions", "people", "undo"}
)

// field is a mapping's key to remove.
type field struct {
	in  *yaml.Node
	key string
}

// get is a mapping's value by key; nil when there is none.
func get(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// visitorFields finds the visitor's fields of a file by the record's
// place in it: an answer or a custom field named "ip" is not one.
func visitorFields(path string, doc *yaml.Node) []field {
	if len(doc.Content) == 0 {
		return nil
	}
	var out []field
	add := func(n *yaml.Node, keys []string) {
		for _, k := range keys {
			if get(n, k) != nil {
				out = append(out, field{n, k})
			}
		}
	}
	person := func(n *yaml.Node) {
		add(get(n, "consent"), consentKeys)
		add(get(n, "pending_consent"), consentKeys)
	}
	root := doc.Content[0]
	switch dir, _, _ := strings.Cut(path, "/"); dir {
	case "submissions":
		add(root, submissionKeys)
	case "people":
		person(root)
	case "undo":
		for _, side := range []string{"before", "after"} {
			set := get(root, side)
			if xs := get(set, "submissions"); xs != nil {
				for _, x := range xs.Content {
					add(get(x, "record"), submissionKeys)
				}
			}
			if xs := get(set, "people"); xs != nil {
				for _, x := range xs.Content {
					person(get(x, "record"))
				}
			}
		}
	}
	return out
}

// WithoutVisitor is a file of the data repository without the visitor's IP
// address and user agent. The other lines stay byte for byte.
func WithoutVisitor(path string, data []byte) ([]byte, error) {
	if dir, _, _ := strings.Cut(path, "/"); !slices.Contains(visitorDirs, dir) {
		return data, nil
	}
	// Lines are cut by where the parser sees them, so strings written wrong
	// are put right first.
	fixed, _ := yamlsafe.Repair(data)
	var doc yaml.Node
	if err := yaml.Unmarshal(fixed, &doc); err != nil {
		return data, err
	}
	fields := visitorFields(path, &doc)
	if len(fields) == 0 {
		return data, nil
	}
	data = fixed
	if out := cutLines(data, fields); out != nil {
		var check yaml.Node
		if yaml.Unmarshal(out, &check) == nil && len(visitorFields(path, &check)) == 0 {
			return out, nil
		}
	}
	// Not the layout the store writes (edited by hand, say): written anew.
	for _, f := range fields {
		for i := 0; i+1 < len(f.in.Content); i += 2 {
			if f.in.Content[i].Value == f.key {
				f.in.Content = slices.Delete(f.in.Content, i, i+2)
				break
			}
		}
	}
	return yaml.Marshal(&doc)
}

// cutLines removes the lines of the fields: each key's own and the deeper
// indented ones after it. It is nil when a key shares its line or is its
// mapping's only one.
func cutLines(data []byte, fields []field) []byte {
	lines := bytes.SplitAfter(data, []byte("\n"))
	cut := make([]bool, len(lines))
	left := map[*yaml.Node]int{}
	for _, f := range fields {
		if _, ok := left[f.in]; !ok {
			left[f.in] = len(f.in.Content) / 2
		}
		left[f.in]--
		if f.in.Style&yaml.FlowStyle != 0 || left[f.in] == 0 {
			return nil
		}
		for i := 0; i+1 < len(f.in.Content); i += 2 {
			k := f.in.Content[i]
			if k.Value != f.key {
				continue
			}
			at, indent := k.Line-1, k.Column-1
			if len(bytes.TrimLeft(lines[at], " ")) != len(lines[at])-indent {
				return nil
			}
			cut[at] = true
			for n := at + 1; n < len(lines); n++ {
				text := bytes.TrimLeft(lines[n], " ")
				if len(bytes.TrimSpace(text)) > 0 && len(lines[n])-len(text) <= indent {
					break
				}
				cut[n] = true
			}
		}
	}
	var out []byte
	for i, l := range lines {
		if !cut[i] {
			out = append(out, l...)
		}
	}
	return out
}

// VisitorResult is what ScrubVisitors did: how many versions of files it
// changed, and the files with a version that is not YAML, left as it was.
type VisitorResult struct {
	Changed int      `json:"changed"`
	Unread  []string `json:"unread,omitempty"`
}

// ScrubVisitors rewrites every ref of the repository (as Purge does)
// without the IP addresses and user agents of form visitors. dryRun only
// counts.
func ScrubVisitors(ctx context.Context, repo string, dryRun bool) (VisitorResult, error) {
	res := VisitorResult{}
	paths, err := blobPaths(ctx, repo, visitorDirs)
	if err != nil {
		return res, err
	}
	// The history is rewritten only when there is something to remove.
	run := func(dry bool) error {
		res = VisitorResult{}
		var err error
		res.Changed, err = rewrite(ctx, repo, dry, func(r io.Reader, w io.Writer) (int, error) {
			return filter(r, w, func(oid string, data []byte) []byte {
				path, ok := paths[oid]
				if !ok {
					return data
				}
				out, err := WithoutVisitor(path, data)
				if err != nil {
					if !slices.Contains(res.Unread, path) {
						res.Unread = append(res.Unread, path)
					}
					return data
				}
				return out
			}, func(string) bool { return false })
		})
		return err
	}
	if err := run(true); err != nil || dryRun || res.Changed == 0 {
		return res, err
	}
	return res, run(false)
}

// blobPaths maps the ids of every version of the files under dirs, in any
// ref, to the file's path.
func blobPaths(ctx context.Context, repo string, dirs []string) (map[string]string, error) {
	args := append([]string{"-c", "log.showSignature=false", "log", "--all", "--full-history", "-m", "--root", "--no-renames", "--raw", "--no-abbrev", "--format=", "-z", "--"}, dirs...)
	raw, err := git(ctx, repo, args...)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	parts := strings.Split(string(raw), "\x00")
	for i := 0; i+1 < len(parts); i++ {
		// :<old mode> <new mode> <old id> <new id> <status>, then the path
		f := strings.Fields(parts[i])
		if len(f) != 5 || !strings.HasPrefix(f[0], ":") {
			continue
		}
		i++
		out[f[2]], out[f[3]] = parts[i], parts[i]
	}
	return out, nil
}
