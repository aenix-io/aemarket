package main

import (
	"context"
	"crypto/sha256"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	content "github.com/aenix-io/aemarket/internal/content"
	"github.com/aenix-io/aemarket/internal/service"
	pub "github.com/aenix-io/aemarket/pkg/content"
)

// contentConfig is what the Content section's publisher needs from the
// environment: the OAuth clients of the destinations that sign in, the
// browser worker's token and the browser view's address.
type contentConfig struct {
	LinkedInID, LinkedInSecret string
	XID, XSecret               string
	FacebookID, FacebookSecret string
	YouTubeID, YouTubeSecret   string
	BrowserToken               string
	BrowserViewURL             string
	// SecretsFile is the local credentials file used outside Kubernetes.
	SecretsFile string
}

// contentUsage is the environment of the publisher, for serve -h.
const contentUsage = `  AEMARKET_LINKEDIN_CLIENT_ID, AEMARKET_LINKEDIN_CLIENT_SECRET
                            the LinkedIn app pages and profiles connect through (optional)
  AEMARKET_X_CLIENT_ID, AEMARKET_X_CLIENT_SECRET      the X app (optional)
  AEMARKET_FACEBOOK_APP_ID, AEMARKET_FACEBOOK_APP_SECRET  the Meta app of the Facebook Page (optional)
  AEMARKET_YOUTUBE_CLIENT_ID, AEMARKET_YOUTUBE_CLIENT_SECRET  the Google OAuth client of the channel (optional)
  AEMARKET_BROWSER_TOKEN       the token of the aemarket-browser worker (optional)
  AEMARKET_BROWSER_VIEW_URL    the worker's noVNC address, proxied at /content/browser-view/ for admins
  AEMARKET_CONTENT_SECRETS     the local credentials file outside Kubernetes (default <data>/content-secrets.json)
`

func parseContent(env func(string) string, dataDir string) contentConfig {
	c := contentConfig{
		LinkedInID: env("AEMARKET_LINKEDIN_CLIENT_ID"), LinkedInSecret: env("AEMARKET_LINKEDIN_CLIENT_SECRET"),
		XID: env("AEMARKET_X_CLIENT_ID"), XSecret: env("AEMARKET_X_CLIENT_SECRET"),
		FacebookID: env("AEMARKET_FACEBOOK_APP_ID"), FacebookSecret: env("AEMARKET_FACEBOOK_APP_SECRET"),
		YouTubeID: env("AEMARKET_YOUTUBE_CLIENT_ID"), YouTubeSecret: env("AEMARKET_YOUTUBE_CLIENT_SECRET"),
		BrowserToken: strings.TrimSpace(env("AEMARKET_BROWSER_TOKEN")), BrowserViewURL: strings.TrimSpace(env("AEMARKET_BROWSER_VIEW_URL")),
		SecretsFile: strings.TrimSpace(env("AEMARKET_CONTENT_SECRETS")),
	}
	if c.SecretsFile == "" {
		c.SecretsFile = filepath.Join(dataDir, "content-secrets.json")
	}
	return c
}

// contentRegistry builds the connectors: every destination with a
// connector that needs no app of ours, and the sign-in destinations whose
// client is configured. With fakes, a demo connector stands in for every
// API and Git destination.
func contentRegistry(c contentConfig, fakes bool, origin string) *content.Registry {
	reg := content.NewRegistry()
	if fakes {
		for _, d := range pub.Destinations {
			switch d.Connector {
			case pub.ConnectorAPI, pub.ConnectorGit:
				if d.ID != pub.DestK8sBlog {
					reg.Add(content.NewDemo(d.ID, origin), d.ID)
				}
			case pub.ConnectorHandoff:
				reg.Add(content.NewHandoff(d.ID), d.ID)
			}
		}
		return reg
	}
	reg.Add(content.NewMastodon(content.MastodonConfig{Website: origin}), pub.DestMastodon)
	reg.Add(content.NewTelegram(content.TelegramConfig{}), pub.DestTelegram)
	reg.Add(content.NewBluesky(content.BlueskyConfig{}), pub.DestBluesky)
	reg.Add(content.NewDevTo(content.DevToConfig{}), pub.DestDevTo)
	reg.Add(content.NewHashnode(content.HashnodeConfig{}), pub.DestHashnode)
	reg.Add(content.NewHandoff(pub.DestReddit), pub.DestReddit)
	reg.Add(content.NewHandoff(pub.DestHN), pub.DestHN)
	reg.Add(content.NewGitSite(content.AenixBlogConfig()), pub.DestAenixBlog)
	reg.Add(content.NewGitSite(content.CozystackBlogConfig()), pub.DestCozystackBlog)
	if c.LinkedInID != "" {
		reg.Add(content.NewLinkedIn(content.LinkedInConfig{ClientID: c.LinkedInID, ClientSecret: c.LinkedInSecret}), pub.DestLinkedInPage, pub.DestLinkedInProfile)
	}
	if c.XID != "" {
		reg.Add(content.NewX(content.XConfig{ClientID: c.XID, ClientSecret: c.XSecret}), pub.DestX)
	}
	if c.FacebookID != "" {
		reg.Add(content.NewFacebook(content.FacebookConfig{AppID: c.FacebookID, AppSecret: c.FacebookSecret}), pub.DestFacebookPage)
	}
	if c.YouTubeID != "" {
		reg.Add(content.NewYouTube(content.YouTubeConfig{ClientID: c.YouTubeID, ClientSecret: c.YouTubeSecret}), pub.DestYouTube)
	}
	return reg
}

// wireContent sets the publisher up on the service.
func wireContent(c serveConfig, svc *service.Service, log *slog.Logger) {
	cc := c.Content
	origin := c.PublicURL
	if origin == "" {
		origin = "http://" + c.Listen
	}
	var secrets content.SecretStore
	if k, ok := content.InCluster(); ok {
		secrets = k
	} else {
		secrets = &content.FileSecrets{Path: cc.SecretsFile}
	}
	// The media links are signed with a key of their own, derived from the
	// session key so a restart keeps them valid.
	seed := c.Auth.SessionKey
	if seed == "" {
		seed = c.SecretKey
	}
	if seed == "" {
		seed = "aemarket-dev:" + c.DataDir
	}
	key := sha256.Sum256([]byte("aemarket content media links\x00" + seed))
	svc.Publish = service.PublishDeps{
		Registry:     contentRegistry(cc, c.DevFakeConnectors, origin),
		Secrets:      secrets,
		Media:        content.BlobMedia{Files: svc.Files, Origin: c.PublicURL, Key: key[:]},
		BrowserToken: cc.BrowserToken, BrowserViewURL: cc.BrowserViewURL,
	}
	svc.Publish.Articles = svc.ArticleHooks()
	svc.Publish.K8s = service.K8sDeps{CacheDir: filepath.Join(c.DataDir, "k8s-fork")}
	if !c.DevFakeConnectors {
		// Never faked: the demo would push nowhere real anyway, and a
		// connect would call GitHub.
		svc.Publish.Registry.Add(service.NewK8sBlog(svc), pub.DestK8sBlog)
	}
	log.Info("content publisher", "credentials", secrets.Where(), "browser_view", cc.BrowserViewURL != "")
}

// runContent starts the publisher loop.
func runContent(ctx context.Context, svc *service.Service) chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunContent(ctx, time.Minute)
	}()
	return done
}
