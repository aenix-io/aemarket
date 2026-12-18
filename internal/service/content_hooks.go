package service

import (
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/content"
	blog "github.com/aenix-io/aemarket/pkg/content/k8sblog"
)

// ArticleHooks connects the publisher to the article store: the variants
// read the article texts, record their publications on the article, keep
// the Kubernetes blog hold on it and send their posts to Claude as a
// "variants" task of the article.
func (s *Service) ArticleHooks() ArticleHooks {
	return ArticleHooks{
		Text:         s.articleTextHook,
		Published:    s.articlePublishedHook,
		Hold:         s.articleHoldHook,
		SetHold:      s.articleSetHoldHook,
		VariantsTask: s.articleVariantsHook,
		Seed:         s.articleSeedHook,
	}
}

func (s *Service) articleTextHook(articleID, lang string) (string, string, bool) {
	a, _, err := s.article(articleID)
	if err != nil {
		return "", "", false
	}
	text, ok := a.Texts[lang]
	if !ok || strings.TrimSpace(text) == "" {
		return "", "", false
	}
	h := a.Hash[lang]
	if h == "" {
		h = content.Hash(text)
	}
	return text, h, true
}

// articlePublishedHook records a variant's publication. One destination
// and account keep one entry: a republication replaces the earlier one.
func (s *Service) articlePublishedHook(actor, articleID string, p ArticlePublication) error {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, _, err := s.article(articleID)
	if err != nil {
		return err
	}
	dest := string(p.Destination)
	at := p.At
	if at == "" {
		at = s.stamp()
	}
	kept := a.Publications[:0]
	for _, q := range a.Publications {
		if q.Destination == dest && (q.Account == p.AccountID || q.VariantID == p.VariantID || q.Account == "") {
			continue
		}
		kept = append(kept, q)
	}
	kept = append(kept, content.Publication{Destination: dest, Account: p.AccountID, URL: p.URL,
		RemoteID: p.RemoteID, At: at, VariantID: p.VariantID})
	a.Publications = kept
	a.UpdatedAt = s.stamp()
	return s.store.Apply(actor, "record the "+dest+" publication of "+a.ShownTitle(),
		store.Change{ContentSection: store.ContentChange{Articles: []content.Article{a}}})
}

func (s *Service) articleHoldHook(articleID string) (blog.Hold, bool) {
	a, _, err := s.article(articleID)
	if err != nil || a.HoldUntilK8s == nil {
		return blog.Hold{}, false
	}
	return *a.HoldUntilK8s, true
}

// articleSetHoldHook stores the hold; a hold with nothing in it is
// removed.
func (s *Service) articleSetHoldHook(actor, articleID string, h blog.Hold) error {
	contentMu.Lock()
	defer contentMu.Unlock()
	a, _, err := s.article(articleID)
	if err != nil {
		return err
	}
	if h == (blog.Hold{}) {
		if a.HoldUntilK8s == nil {
			return nil
		}
		a.HoldUntilK8s = nil
	} else {
		if a.HoldUntilK8s != nil && *a.HoldUntilK8s == h {
			return nil
		}
		a.HoldUntilK8s = &h
	}
	a.UpdatedAt = s.stamp()
	return s.store.Apply(actor, "keep the Kubernetes blog hold of "+a.ShownTitle(),
		store.Change{ContentSection: store.ContentChange{Articles: []content.Article{a}}})
}

// articleVariantsHook queues the "variants" task with the publisher's
// line for each post.
func (s *Service) articleVariantsHook(actor, articleID string, _ []string, lines []string) (string, error) {
	t, err := s.CreateContentTask(actor, articleID, content.TaskInput{Kind: content.TaskVariants, Posts: lines})
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// articleSeedHook gives a first draft the address the article is out at
// (its canonical address, else the first blog or site that carries it,
// else any publication) and the article's pictures.
func (s *Service) articleSeedHook(articleID string) (string, map[string]content.Image) {
	a, _, err := s.article(articleID)
	if err != nil {
		return "", nil
	}
	return content.ArticleLink(a), a.Images
}
