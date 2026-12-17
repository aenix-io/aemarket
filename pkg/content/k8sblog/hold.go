package k8sblog

// HoldMessage is the check a held variant shows (docs/design/content.md).
const HoldMessage = "the Kubernetes blog takes only posts published nowhere else"

// Hold is the article's hold_until_k8s: set while a Kubernetes blog
// submission is pending; PublishedURL is the post's kubernetes.io URL once
// it is out, which lifts the hold.
type Hold struct {
	Pending      bool   `json:"pending" yaml:"pending"`
	Blog         Blog   `json:"blog,omitempty" yaml:"blog,omitempty"`
	PR           string `json:"pr,omitempty" yaml:"pr,omitempty"`
	PublishedURL string `json:"published_url,omitempty" yaml:"published_url,omitempty"`
}

// Active reports a hold that blocks the article's other variants.
func (h Hold) Active() bool { return h.Pending && h.PublishedURL == "" }

// HoldVariant is the part of another variant of the article the rule reads.
type HoldVariant struct {
	ID          string `json:"id"`
	Destination string `json:"destination"`
	Text        string `json:"text"`
}

// HoldDecision is the rule's answer for one variant: whether it is
// blocked, with the check to show, and the canonical URL it gets once the
// Kubernetes post is out.
type HoldDecision struct {
	VariantID    string   `json:"variant_id"`
	Blocked      bool     `json:"blocked"`
	Finding      *Finding `json:"finding,omitempty"`
	CanonicalURL string   `json:"canonical_url,omitempty"`
}

// HoldUntilK8s applies the hold to the article's other variants. While
// the submission is pending, every variant that carries the article's text
// (a blog or article destination, or a post that repeats a large share of
// it) is blocked; short announcements that only link to the article are
// not, nor are posts with no text yet in a network. Once the post is out,
// nothing is blocked and every variant gets the kubernetes.io URL as its
// canonical link. The Kubernetes blog's own variants are never touched.
func HoldUntilK8s(h Hold, article string, variants []HoldVariant) []HoldDecision {
	out := make([]HoldDecision, 0, len(variants))
	for _, v := range variants {
		d := HoldDecision{VariantID: v.ID}
		switch {
		case IsK8sDestination(v.Destination):
		case h.Active():
			if TextKind(v.Destination, v.Text, article) == TextFull {
				d.Blocked = true
				d.Finding = &Finding{Code: "k8s_hold", Rule: 3, Level: LevelError,
					Message: "Held until the Kubernetes blog publishes the post: " + HoldMessage + "."}
			}
		case h.PublishedURL != "":
			d.CanonicalURL = h.PublishedURL
		}
		out = append(out, d)
	}
	return out
}
