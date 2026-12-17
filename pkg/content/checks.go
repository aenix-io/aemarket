package content

import "time"

// CheckEnv is what a variant's checks need besides the variant.
type CheckEnv struct {
	// Account is the variant's account, when one is chosen: Mastodon's
	// max_characters and X Premium come from it.
	Account *Account
	// Others are the other variants on file: X forbids near-identical posts
	// across accounts, and a pending Kubernetes blog submission holds the
	// article's other variants.
	Others []Variant
	// HoldK8s: the variant's article waits for the Kubernetes blog, which
	// takes only posts published nowhere else.
	HoldK8s bool
	// Video is the variant's video (YouTube).
	Video *Video
	Now   time.Time
}

// Run checks a variant against its destination's rules
// (docs/research/crossposting.md, "Per destination"): an error when the
// destination refuses the post, a warning when it merely reads worse.
func Run(v Variant, env CheckEnv) []Check {
	return runChecks(v, env)
}
