package content

import model "github.com/aenix-io/aemarket/pkg/content"

// K8sBlogPublisher is the connector of the k8s_blog destination: the
// Kubernetes blog (kubernetes.io). It is implemented by its own change,
// following docs/design/content.md, "Kubernetes blog", and
// docs/research/k8s-blog.md: Prepare pushes the bundle to the owner's fork
// of kubernetes/website, Publish opens the draft pull request after the
// owner approved the PR text, and Follow watches it until it is merged.
// The destination stays registered in pkg/content; until a connector is
// registered here, the publisher refuses its variants.
type K8sBlogPublisher interface {
	Publisher
	Preparer
	Follower
}

// RegisterK8sBlog puts the Kubernetes blog connector into the registry.
func RegisterK8sBlog(r *Registry, p K8sBlogPublisher) { r.Add(p, model.DestK8sBlog) }
