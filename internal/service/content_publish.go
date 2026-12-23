package service

import (
	"context"
	"net/http"
	"sync"
	"time"

	content "github.com/aenix-io/aemarket/internal/content"
	"github.com/aenix-io/aemarket/internal/store"
	pub "github.com/aenix-io/aemarket/pkg/content"
	blog "github.com/aenix-io/aemarket/pkg/content/k8sblog"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The publishing part of the Content section: the variants (a post for
// one destination), their approval, the publisher loop, the connected
// accounts, the videos and the browser jobs. Design: docs/design/content.md,
// "Publishing"; the articles and the editor are another part of the
// section and are referenced here only by id, through the hooks below.

// ContentActor is who the publisher loop's commits are by.
const ContentActor = "aemarket-publisher"

// PublishDeps is what publishing needs.
type PublishDeps struct {
	// Registry holds the connectors by destination; nil publishes nothing.
	Registry *content.Registry
	// Secrets keeps the accounts' credentials.
	Secrets content.SecretStore
	// Media opens the variants' files and signs their public links.
	Media content.MediaSource
	// Hooks of the articles part, nil until it is wired.
	Articles ArticleHooks
	// K8s sets up the Kubernetes blog destination.
	K8s K8sDeps
	// BrowserToken is the bearer token of the browser worker.
	BrowserToken string
	// BrowserViewURL is the noVNC address the server proxies behind the
	// admin sign-in; empty: no browser view.
	BrowserViewURL string
	// MaxAttempts of a temporary failure before the variant fails.
	MaxAttempts int
}

// ArticleHooks connect publishing to the articles: each may be nil.
type ArticleHooks struct {
	// Text is an article's text in a language and its hash.
	Text func(articleID, lang string) (text, hash string, ok bool)
	// Published records a publication on the article.
	Published func(actor, articleID string, p ArticlePublication) error
	// Hold is the article's hold_until_k8s; ok is false for an article
	// without one, and the publisher then reads the hold its Kubernetes
	// blog variants left.
	Hold func(articleID string) (h blog.Hold, ok bool)
	// SetHold stores the article's hold_until_k8s after a Kubernetes blog
	// step.
	SetHold func(actor, articleID string, h blog.Hold) error
	// VariantsTask creates the Claude task "variants" for an article and
	// the variants to write; it returns the task id.
	VariantsTask func(actor, articleID string, variantIDs []string, lines []string) (string, error)
	// Seed is what a first draft needs besides the text: the address the
	// article is out at and its pictures by file name.
	Seed func(articleID string) (link string, images map[string]pub.Image)
}

// ArticlePublication is one publication of an article.
type ArticlePublication struct {
	Destination pub.Destination `json:"destination"`
	AccountID   string          `json:"account_id,omitempty"`
	URL         string          `json:"url"`
	RemoteID    string          `json:"remote_id,omitempty"`
	At          string          `json:"at"`
	VariantID   string          `json:"variant_id"`
}

// publishState is the publisher's in-process state.
type publishState struct {
	// tickMu single-flights a tick of the loop.
	tickMu sync.Mutex
	// holdChecked is when each Kubernetes blog post was last looked for on
	// the blog, by variant (guarded by tickMu).
	holdChecked map[string]time.Time
	// mu guards the OAuth starts and the uploads.
	mu      sync.Mutex
	oauth   map[string]contentOAuth
	uploads map[string]*upload
	kick    chan struct{}
	once    sync.Once
}

func (s *Service) publishKick() chan struct{} {
	s.publishSt.once.Do(func() { s.publishSt.kick = make(chan struct{}, 1) })
	return s.publishSt.kick
}

// kickPublisher asks the loop to run now (an approval of a post due now).
func (s *Service) kickPublisher() {
	select {
	case s.publishKick() <- struct{}{}:
	default:
	}
}

// Publishing is the store's publishing records.
func (s *Service) Publishing() store.PublishData { return s.store.Publishing() }

// notifyContent is a bell entry about a post or an account, for login.
func (s *Service) notifyContent(login, subject, body, variantID, accountID string) model.Notification {
	now := s.Now()
	return model.Notification{ID: newID(now), Login: login, Kind: model.NotifyContent, At: now.UTC().Format(time.RFC3339),
		Subject: subject, Body: body, VariantID: variantID, ContentAccountID: accountID}
}

// contentNotFound is the refusal of an unknown post, video or account.
func contentNotFound(kind, id string) error { return NotFound(kind, id) }

// errNoRegistry refuses when no connector is wired.
var errNoRegistry = &Error{Status: http.StatusPreconditionFailed, Code: "publishingOff", Detail: "Publishing is not set up on this server yet. An administrator needs to set it up."}

// account finds an account by id.
func findAccount(as []pub.Account, id string) (pub.Account, bool) {
	for _, a := range as {
		if a.ID == id {
			return a, true
		}
	}
	return pub.Account{}, false
}

func findVariant(vs []pub.Variant, id string) (pub.Variant, bool) {
	for _, v := range vs {
		if v.ID == id {
			return v, true
		}
	}
	return pub.Variant{}, false
}

func findVideo(vs []pub.Video, id string) (pub.Video, bool) {
	for _, v := range vs {
		if v.ID == id {
			return v, true
		}
	}
	return pub.Video{}, false
}

// credentials reads an account's credentials.
func (s *Service) credentials(ctx context.Context, a pub.Account) (content.Credentials, error) {
	if s.Publish.Secrets == nil || a.SecretRef == "" {
		return content.Credentials{}, nil
	}
	return s.Publish.Secrets.Get(ctx, a.SecretRef)
}

// contentOAuth is a started OAuth sign-in of an account.
type contentOAuth struct {
	actor       string
	destination pub.Destination
	redirect    string
	verifier    string
	instance    string
	// accountID is the account a reconnect renews.
	accountID string
	expires   time.Time
}

// upload is a resumable upload in progress.
type upload struct {
	ID      string
	Name    string
	Type    string
	Size    int64
	Offset  int64
	Path    string
	Actor   string
	Started time.Time
}
