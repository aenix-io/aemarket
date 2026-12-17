package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/deliverability"
	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/service"
)

// campaignConfig is the newsletter's and the CRM mail's part of the
// server's configuration.
type campaignConfig struct {
	// SMTP is the relay (AEMARKET_SMTP_*); nil sends no campaign.
	SMTP *mailsend.Config
	// UnsubscribeSecret signs the unsubscribe links.
	UnsubscribeSecret []byte
	// SESTopics are the SNS topics POST /hooks/ses accepts; none switches
	// the route off.
	SESTopics []string
}

// parseCampaigns reads the relay, the unsubscribe secret and the SNS
// topics from the environment.
func parseCampaigns(env func(string) string, secretKey string) (campaignConfig, error) {
	var c campaignConfig
	smtp, err := mailsend.ConfigFromEnv(env)
	switch {
	case errors.Is(err, mailsend.ErrNotConfigured):
	case err != nil:
		return c, err
	default:
		c.SMTP = &smtp
	}
	if s := env("AEMARKET_UNSUBSCRIBE_SECRET"); s != "" {
		if len(s) < mailsend.MinSecretLen {
			return c, fmt.Errorf("AEMARKET_UNSUBSCRIBE_SECRET must be at least %d characters", mailsend.MinSecretLen)
		}
		c.UnsubscribeSecret = []byte(s)
	} else if secretKey != "" {
		// Derived, so that one secret is enough; a separate one lets the
		// links outlive a rotation of the sealing key.
		m := hmac.New(sha256.New, []byte(secretKey))
		m.Write([]byte("aemarket unsubscribe links"))
		c.UnsubscribeSecret = m.Sum(nil)
	}
	for _, t := range strings.Split(env("AEMARKET_SES_TOPIC_ARNS"), ",") {
		if t = strings.TrimSpace(t); t != "" {
			if !strings.HasPrefix(t, "arn:aws:sns:") {
				return c, fmt.Errorf("AEMARKET_SES_TOPIC_ARNS: %q is not an SNS topic ARN", t)
			}
			c.SESTopics = append(c.SESTopics, t)
		}
	}
	return c, nil
}

// wireCampaigns gives the service its relay, DNS, unsubscribe secret and
// SNS verifier. The dev fakes call no outside service: a local demo gets a
// relay in memory that reports deliveries, bounces and complaints, a DNS
// that passes every check, and links on the loopback address.
func wireCampaigns(c serveConfig, svc *service.Service, log *slog.Logger) {
	deps := service.CampaignDeps{UnsubscribeSecret: c.Campaigns.UnsubscribeSecret, PublicURL: c.PublicURL, Log: log}
	if c.Campaigns.SMTP != nil && !c.DevFakeConnectors {
		deps.Mailer = mailsend.NewSMTPSender(*c.Campaigns.SMTP)
	}
	if c.DevFakeConnectors {
		deps.Mailer = &mailsend.MemoryRelay{OnEvents: func(evs []mailsend.Event) {
			// Wait (up to a minute) for the sending round to record the
			// messages, then report their events.
			for i := 0; i < 120 && len(evs) > 0 && !svc.MessageRecorded(evs[len(evs)-1].MessageID); i++ {
				time.Sleep(500 * time.Millisecond)
			}
			if _, err := svc.CampaignEvents(evs); err != nil {
				log.Warn("dev relay: events", "err", err)
			}
		}}
		deps.Resolver = &deliverability.PassingResolver{Include: func() string { return svc.Settings().Campaigns.Normalized().RelaySPFInclude }}
		deps.DefaultDKIMSelectors = []string{"demo"}
		deps.AllowLoopbackLinks = true
		if deps.PublicURL == "" {
			deps.PublicURL = "http://" + c.Listen
		}
		if len(deps.UnsubscribeSecret) < mailsend.MinSecretLen {
			m := hmac.New(sha256.New, []byte(devKey))
			m.Write([]byte("aemarket unsubscribe links"))
			deps.UnsubscribeSecret = m.Sum(nil)
		}
	}
	if len(c.Campaigns.SESTopics) > 0 {
		deps.SNS = &mailsend.SNSVerifier{TopicARNs: c.Campaigns.SESTopics}
	}
	svc.Campaigns = deps
	svc.CRMMail = service.MailDeps{Log: log, JournalDir: filepath.Join(c.DataDir, "journal", "mail")}
	if n, err := svc.RecoverMail(); err != nil {
		log.Error("mail: the journal of held messages could not be read in full", "err", err, "scheduled", n)
	}
}

// runCampaigns starts the sender loop and the mail sync; done closes when
// both stopped.
func runCampaigns(ctx context.Context, c serveConfig, svc *service.Service) <-chan struct{} {
	done := make(chan struct{})
	sender, sync := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(sender)
		svc.RunCampaigns(ctx, time.Minute)
	}()
	go func() {
		defer close(sync)
		if c.DevFakeConnectors {
			// The fake mailboxes hold no threads to read.
			<-ctx.Done()
			return
		}
		svc.RunMailSync(ctx, service.MailSyncInterval)
	}()
	go func() {
		<-sender
		<-sync
		// Held messages stay held: the next instance sends them on time.
		svc.StopMail(30 * time.Second)
		close(done)
	}()
	return done
}
