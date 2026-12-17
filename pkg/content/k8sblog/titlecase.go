package k8sblog

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// smallWords stay lower case inside a title (articles, conjunctions and
// short prepositions), as in the style guides the Kubernetes style guide
// follows for titles.
var smallWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "but": true, "or": true, "nor": true,
	"for": true, "so": true, "yet": true, "as": true, "at": true, "by": true, "in": true,
	"of": true, "off": true, "on": true, "per": true, "to": true, "up": true, "via": true,
	"vs": true, "vs.": true, "from": true, "into": true, "with": true, "over": true,
}

// lowerNames are names that are written in lower case even at the start of
// a title: commands and components of Kubernetes and Linux.
var lowerNames = map[string]bool{
	"kubectl": true, "kubelet": true, "kubeadm": true, "kube-proxy": true, "kube-apiserver": true,
	"kube-scheduler": true, "kube-controller-manager": true, "etcd": true, "containerd": true,
	"cri-o": true, "iptables": true, "nftables": true, "ipvs": true, "systemd": true, "cgroups": true,
	"k3s": true, "k0s": true, "minikube": true, "kustomize": true, "crictl": true, "runc": true,
	"gvisor": true,
}

// TitleCase returns a title in title case: every word capitalised except
// the small words inside the title, and words that already carry capitals,
// digits, code or a lower-case command name left as they are.
func TitleCase(title string) string {
	fields := strings.Fields(title)
	for i, f := range fields {
		first := i == 0 || strings.HasSuffix(fields[i-1], ":")
		last := i == len(fields)-1
		fields[i] = titleWord(f, first || last)
	}
	return strings.Join(fields, " ")
}

func titleWord(w string, edge bool) string {
	if inner := strings.TrimRight(w, ".,:;!?"); strings.ContainsAny(inner, "`/_.@") && strings.ToLower(inner) != "vs" {
		return w
	}
	// Hyphenated words are cased part by part.
	if strings.Contains(w, "-") && !lowerNames[strings.ToLower(w)] {
		parts := strings.Split(w, "-")
		for i, p := range parts {
			parts[i] = titleWord(p, edge || i > 0)
		}
		return strings.Join(parts, "-")
	}
	core := strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if core == "" {
		return w
	}
	lower := strings.ToLower(core)
	if lowerNames[lower] || hasInnerCapOrDigit(core) {
		return w
	}
	if core != lower {
		return w // already capitalised, or an acronym
	}
	if !edge && smallWords[lower] {
		return w
	}
	idx := strings.Index(w, core)
	r, size := utf8.DecodeRuneInString(core)
	return w[:idx] + string(unicode.ToUpper(r)) + core[size:] + w[idx+len(core):]
}

func hasInnerCapOrDigit(s string) bool {
	for i, r := range s {
		if unicode.IsDigit(r) || (i > 0 && unicode.IsUpper(r)) {
			return true
		}
	}
	return false
}

// SlugPattern is the rule for a slug (rule 17).
var SlugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

var slugJunk = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify makes a slug from a title: lower case, ASCII letters and digits,
// words joined by dashes, small words dropped, at most eight words.
func Slugify(title string) string {
	s := strings.ToLower(title)
	s = strings.NewReplacer("+", " plus ", "&", " and ", "'", "", "’", "").Replace(s)
	s = slugJunk.ReplaceAllString(s, " ")
	var keep []string
	for _, w := range strings.Fields(s) {
		if smallWords[w] && len(keep) > 0 {
			continue
		}
		keep = append(keep, w)
		if len(keep) == 8 {
			break
		}
	}
	return strings.Join(keep, "-")
}
