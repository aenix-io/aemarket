package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	content "github.com/aenix-io/aemarket/internal/content"
	"github.com/aenix-io/aemarket/internal/store"
	pub "github.com/aenix-io/aemarket/pkg/content"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The publisher loop (docs/design/content.md, "The publisher loop"). Every
// minute it renews the tokens that are about to run out, tells the owner
// about accounts that expire, publishes the approved variants whose time
// has come through their connectors, follows the handed-off ones (a pull
// request waiting for CI), and records every step as a commit.

// defaultMaxAttempts is how often a temporary failure is tried.
const defaultMaxAttempts = 5

// refreshAhead renews an access token this long before it runs out.
const refreshAhead = 15 * time.Minute

// publishTimeout bounds one publication; a video upload gets longer.
const (
	publishTimeout = 10 * time.Minute
	videoTimeout   = 3 * time.Hour
)

// ContentTickResult is what one tick did.
type ContentTickResult struct {
	Published int `json:"published"`
	HandedOff int `json:"handed_off"`
	Retrying  int `json:"retrying"`
	Failed    int `json:"failed"`
	Refreshed int `json:"refreshed"`
	Expiring  int `json:"expiring"`
	Followed  int `json:"followed"`
	Queued    int `json:"queued"`
}

// RunContent ticks until ctx ends: every interval, and at once after an
// approval of a post that is due now.
func (s *Service) RunContent(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	kick := s.publishKick()
	for {
		if _, err := s.ContentTick(ctx); err != nil {
			slog.Warn("content: publisher tick failed; will retry", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-kick:
		}
	}
}

// backoff is the wait before attempt n+1 of a temporary failure: 1, 2,
// 4, 8 … minutes, at most an hour.
func backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := time.Minute << (attempt - 1)
	if d > time.Hour || d <= 0 {
		d = time.Hour
	}
	return d
}

// ContentTick does one round of the loop.
func (s *Service) ContentTick(ctx context.Context) (ContentTickResult, error) {
	s.publishSt.tickMu.Lock()
	defer s.publishSt.tickMu.Unlock()
	var res ContentTickResult
	var errs []error
	if err := s.tickAccounts(ctx, &res); err != nil {
		errs = append(errs, err)
	}
	p := s.store.Publishing()
	now := s.Now()
	var due []pub.Variant
	for _, v := range p.Variants {
		if v.Due(now) {
			due = append(due, v)
		}
	}
	sort.SliceStable(due, func(i, j int) bool { return due[i].ScheduledAt < due[j].ScheduledAt })
	for _, v := range due {
		if ctx.Err() != nil {
			break
		}
		if err := s.publishOne(ctx, v, &res); err != nil {
			errs = append(errs, err)
		}
	}
	if err := s.followHandedOff(ctx, &res); err != nil {
		errs = append(errs, err)
	}
	if err := s.tickK8sHolds(ctx); err != nil {
		errs = append(errs, err)
	}
	return res, errors.Join(errs...)
}

// tickAccounts renews tokens and moves the accounts' states with their
// expiry, telling the owner once per change.
func (s *Service) tickAccounts(ctx context.Context, res *ContentTickResult) error {
	p := s.store.Publishing()
	now := s.Now()
	accts := append([]pub.Account(nil), p.Accounts...)
	var notes []model.Notification
	changed := false
	for i := range accts {
		a := &accts[i]
		if s.Publish.Registry != nil && a.SecretRef != "" && s.Publish.Secrets != nil && a.State != pub.AccountRevoked {
			if f, ok := s.Publish.Registry.Refreshers[a.Destination]; ok {
				if did, err := s.maybeRefresh(ctx, f, a, now); err != nil {
					slog.Warn("content: token refresh failed", "account", a.ID, "err", err)
				} else if did {
					res.Refreshed++
					changed = true
				}
			}
		}
		st := a.StateAt(now)
		if st != a.State && a.State != pub.AccountLogin {
			a.State = st
			changed = true
		}
		if (st == pub.AccountExpiring || st == pub.AccountExpired) && a.Notified != st {
			a.Notified = st
			changed = true
			res.Expiring++
			subject := fmt.Sprintf("Reconnect %s: the access expires on %s", a.Name, shortDate(a.ExpiresAt, s.Location))
			body := "Open Content → Channels and press Reconnect, so scheduled posts keep going out."
			if st == pub.AccountExpired {
				subject = fmt.Sprintf("%s is disconnected: its access expired", a.Name)
				body = "Posts to this account wait until you reconnect it in Content → Channels."
			}
			notes = append(notes, s.notifyContent(a.ConnectedBy, subject, body, "", a.ID))
		}
	}
	if !changed {
		return nil
	}
	return s.store.Apply(ContentActor, "content: account states", store.Change{
		Publish: store.PublishChange{Accounts: &accts}, CRM: store.CRMChange{Notifications: notes}})
}

func shortDate(rfc string, loc *time.Location) string {
	if t, err := time.Parse(time.RFC3339, rfc); err == nil {
		return t.In(loc).Format("2 Jan 2006")
	}
	return "soon"
}

// maybeRefresh renews an access token that runs out within refreshAhead.
func (s *Service) maybeRefresh(ctx context.Context, f content.Refresher, a *pub.Account, now time.Time) (bool, error) {
	cred, err := s.Publish.Secrets.Get(ctx, a.SecretRef)
	if err != nil {
		return false, err
	}
	if cred.RefreshToken == "" || cred.ExpiresAt.IsZero() || cred.ExpiresAt.Sub(now) > refreshAhead {
		return false, nil
	}
	fresh, err := f.Refresh(ctx, *a, cred)
	if err != nil {
		if fl, ok := content.AsFailure(err); ok && fl.Expired {
			a.State, a.StateNote = pub.AccountExpired, fl.Message
			return true, nil
		}
		return false, err
	}
	if err := s.Publish.Secrets.Put(ctx, a.SecretRef, fresh); err != nil {
		return false, err
	}
	if exp := content.Expiry(fresh); !exp.IsZero() {
		a.ExpiresAt = exp.UTC().Format(time.RFC3339)
	}
	if a.State == pub.AccountExpired {
		a.State = pub.AccountOK
	}
	return true, nil
}

// failVariant stops a variant with a reason and tells the owner once.
func (s *Service) failVariant(v *pub.Variant, msg, code string) model.Notification {
	v.Status = pub.StatusFailed
	v.Result.Error, v.Result.ErrorCode, v.Result.NextAttemptAt = msg, code, ""
	to := v.ApprovedBy
	if to == "" {
		to = v.CreatedBy
	}
	info, _ := pub.Info(v.Destination)
	v.Notified = s.stamp()
	return s.notifyContent(to, fmt.Sprintf("The %s post was not published", info.Label), msg+" Open the post to fix it and press Retry.", v.ID, v.AccountID)
}

// publishOne publishes one due variant.
func (s *Service) publishOne(ctx context.Context, v pub.Variant, res *ContentTickResult) error {
	p := s.store.Publishing()
	info, _ := pub.Info(v.Destination)
	apply := func(summary string, v pub.Variant, notes ...model.Notification) error {
		return s.store.Apply(ContentActor, summary, store.Change{Publish: store.PublishChange{Variants: []pub.Variant{v}}, CRM: store.CRMChange{Notifications: notes}})
	}
	// A browser job in flight moves the variant itself when it ends.
	if info.Connector == pub.ConnectorBrowser && v.Status == pub.StatusPublishing && v.Result.Steps["job"] != "" {
		return nil
	}
	a, hasAcct := findAccount(p.Accounts, v.AccountID)
	if info.Auth != pub.AuthNone {
		if !hasAcct {
			res.Failed++
			n := s.failVariant(&v, "The post has no connected account to publish with.", "noAccount")
			return apply("content: a post without an account "+v.ID, v, n)
		}
		if !a.Usable(s.Now()) {
			// Waits for the reconnect without spending attempts; the bell
			// already asked for it.
			return nil
		}
	}
	if bad := pub.Blocking(s.runChecks(p, v)); len(bad) > 0 {
		res.Failed++
		n := s.failVariant(&v, "The post no longer passes its checks: "+bad[0].Message, bad[0].Code)
		return apply("content: a post fails its checks "+v.ID, v, n)
	}
	prev := v.Status
	if prev == pub.StatusPublishing {
		prev = pub.StatusApproved
		if v.ScheduledAt != "" {
			prev = pub.StatusScheduled
		}
	}
	v.Status = pub.StatusPublishing
	v.Result.Attempts++
	v.Result.LastAttemptAt = s.stamp()
	v.Result.NextAttemptAt = ""

	if info.Connector == pub.ConnectorBrowser {
		job, err := s.enqueueBrowserJob(v, a)
		if err != nil {
			res.Failed++
			n := s.failVariant(&v, err.Error(), "browserJob")
			return apply("content: a browser job could not be made "+v.ID, v, n)
		}
		if v.Result.Steps == nil {
			v.Result.Steps = map[string]string{}
		}
		v.Result.Steps["job"] = job.ID
		res.Queued++
		return s.store.Apply(ContentActor, fmt.Sprintf("content: queue the %s post %s for the browser", v.Destination, v.ID),
			store.Change{Publish: store.PublishChange{Variants: []pub.Variant{v}, Jobs: []pub.BrowserJob{job}}})
	}

	reg := s.Publish.Registry
	var pubr content.Publisher
	if reg != nil {
		pubr = reg.Publishers[v.Destination]
	}
	if pubr == nil {
		res.Failed++
		n := s.failVariant(&v, fmt.Sprintf("Publishing to %s is not set up on this server.", info.Label), "noConnector")
		return apply("content: no connector for "+v.ID, v, n)
	}
	if err := apply(fmt.Sprintf("content: publish the %s post %s", v.Destination, v.ID), v); err != nil {
		return err
	}
	cred, err := s.credentials(ctx, a)
	if err != nil && info.Auth != pub.AuthNone {
		res.Failed++
		n := s.failVariant(&v, "The account's credentials could not be read: "+err.Error(), "noCredentials")
		return apply("content: no credentials for "+v.ID, v, n)
	}
	req, fields := s.publishRequest(p, v, a, cred)
	timeout := publishTimeout
	if v.Destination == pub.DestYouTube {
		timeout = videoTimeout
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	out, perr := pubr.Publish(pctx, *req)
	cancel()
	v = req.Variant
	v.Fields = fields
	if perr == nil {
		return s.publishSucceeded(v, req, out, res)
	}
	return s.publishFailed(p, info, a, v, prev, perr, res)
}

// publishRequest is the request a connector gets for the variant; fields
// are the variant's own fields, which the record keeps.
func (s *Service) publishRequest(p store.PublishData, v pub.Variant, a pub.Account, cred content.Credentials) (*content.Request, map[string]string) {
	if v.Result.Steps == nil {
		// One map shared by the request's copies, so the steps a connector
		// saves reach the record.
		v.Result.Steps = map[string]string{}
	}
	// Once the Kubernetes blog published the article, its other posts
	// link to it as the original; the approved text itself stays as is.
	fields := v.Fields
	if d := s.k8sHoldFor(p, v); d.CanonicalURL != "" && v.Field("canonical_url") == "" {
		v.Fields = make(map[string]string, len(fields)+1)
		for k, x := range fields {
			v.Fields[k] = x
		}
		v.Fields["canonical_url"] = d.CanonicalURL
	}
	req := &content.Request{Account: a, Credentials: cred, Variant: v, Media: s.Publish.Media}
	if v.VideoID != "" {
		if x, ok := findVideo(p.Videos, v.VideoID); ok {
			req.Video = &x
		}
	}
	req.Checkpoint = func(step, value string) error {
		cur := req.Variant
		cur.Fields = fields
		return s.store.Apply(ContentActor, fmt.Sprintf("content: %s of the post %s done", step, cur.ID),
			store.Change{Publish: store.PublishChange{Variants: []pub.Variant{cur}}})
	}
	return req, fields
}

// publishSucceeded records a post the connector published or handed off.
func (s *Service) publishSucceeded(v pub.Variant, req *content.Request, out content.Published, res *ContentTickResult) error {
	var videos []pub.Video
	v.Result.RemoteID, v.Result.URL, v.Result.Error, v.Result.ErrorCode = out.RemoteID, out.URL, "", ""
	if out.CostUSD > 0 {
		v.Result.CostUSD = out.CostUSD
	}
	if out.HandedOff {
		v.Status = pub.StatusHandedOff
		v.Result.Handoff = out.Handoff
		res.HandedOff++
	} else {
		v.Status = pub.StatusPublished
		v.Result.PublishedAt = s.stamp()
		res.Published++
	}
	if req.Video != nil && out.RemoteID != "" {
		x := *req.Video
		x.Result.VideoID, x.Result.URL = out.RemoteID, out.URL
		if x.Result.Processing == "" {
			x.Result.Processing = "processing"
		}
		videos = append(videos, x)
	}
	err := s.store.Apply(ContentActor, fmt.Sprintf("content: the %s post %s is %s", v.Destination, v.ID, v.Status),
		store.Change{Publish: store.PublishChange{Variants: []pub.Variant{v}, Videos: videos}})
	if err == nil && v.Status == pub.StatusPublished {
		s.recordPublication(ContentActor, v)
	}
	return err
}

// publishFailed records a refused publish: an expired account disconnects,
// a temporary failure retries later with the status it had (prev), and
// anything else fails the post.
func (s *Service) publishFailed(p store.PublishData, info pub.DestInfo, a pub.Account, v pub.Variant, prev pub.Status,
	perr error, res *ContentTickResult) error {
	var notes []model.Notification
	var acctChange *[]pub.Account
	fl, known := content.AsFailure(perr)
	maxAttempts := s.Publish.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}
	switch {
	case known && fl.Expired:
		res.Failed++
		notes = append(notes, s.failVariant(&v, fmt.Sprintf("%s refused the account's access; reconnect %s in Content → Channels.", info.Label, a.Name), "expired"))
		accts := append([]pub.Account(nil), p.Accounts...)
		for i := range accts {
			if accts[i].ID == a.ID {
				accts[i].State, accts[i].StateNote = pub.AccountExpired, fl.Message
				if accts[i].Notified != pub.AccountExpired {
					accts[i].Notified = pub.AccountExpired
					notes = append(notes, s.notifyContent(accts[i].ConnectedBy, fmt.Sprintf("%s is disconnected: its access expired", a.Name),
						"Posts to this account wait until you reconnect it in Content → Channels.", "", a.ID))
				}
			}
		}
		acctChange = &accts
	case (!known || fl.Temporary) && v.Result.Attempts < maxAttempts:
		res.Retrying++
		wait := backoff(v.Result.Attempts)
		if known && fl.RetryAfter > wait {
			wait = fl.RetryAfter
		}
		v.Status = prev
		v.Result.Error = perr.Error()
		if known {
			v.Result.ErrorCode = fl.Code
		}
		v.Result.NextAttemptAt = s.Now().Add(wait).UTC().Format(time.RFC3339)
	default:
		res.Failed++
		code := ""
		if known {
			code = fl.Code
		}
		msg := perr.Error()
		if known && fl.Temporary {
			msg = fmt.Sprintf("%s (tried %d times)", msg, v.Result.Attempts)
		}
		notes = append(notes, s.failVariant(&v, msg, code))
	}
	return s.store.Apply(ContentActor, fmt.Sprintf("content: the %s post %s failed", v.Destination, v.ID),
		store.Change{Publish: store.PublishChange{Variants: []pub.Variant{v}, Accounts: acctChange}, CRM: store.CRMChange{Notifications: notes}})
}

// followHandedOff asks the followers about the handed-off variants.
func (s *Service) followHandedOff(ctx context.Context, res *ContentTickResult) error {
	reg := s.Publish.Registry
	if reg == nil || len(reg.Followers) == 0 {
		return nil
	}
	p := s.store.Publishing()
	var errs []error
	for _, v := range p.Variants {
		if v.Status != pub.StatusHandedOff {
			continue
		}
		f, ok := reg.Followers[v.Destination]
		if !ok {
			continue
		}
		a, _ := findAccount(p.Accounts, v.AccountID)
		cred, err := s.credentials(ctx, a)
		if err != nil {
			continue
		}
		if v.Result.Steps == nil {
			v.Result.Steps = map[string]string{}
		}
		req := content.Request{Account: a, Credentials: cred, Variant: v, Media: s.Publish.Media}
		fctx, cancel := context.WithTimeout(ctx, publishTimeout)
		out, done, ferr := f.Follow(fctx, req)
		cancel()
		res.Followed++
		v = req.Variant
		var notes []model.Notification
		switch {
		case ferr != nil:
			if fl, ok := content.AsFailure(ferr); ok && fl.Temporary {
				continue
			}
			res.Failed++
			notes = append(notes, s.failVariant(&v, ferr.Error(), ""))
		case done:
			v.Status = pub.StatusPublished
			if out.URL != "" {
				v.Result.URL = out.URL
			}
			if out.RemoteID != "" {
				v.Result.RemoteID = out.RemoteID
			}
			v.Result.PublishedAt = s.stamp()
			res.Published++
		default:
			if out.Handoff != "" && out.Handoff != v.Result.Handoff {
				v.Result.Handoff = out.Handoff
			} else {
				continue
			}
		}
		err = s.store.Apply(ContentActor, fmt.Sprintf("content: the %s post %s is %s", v.Destination, v.ID, v.Status),
			store.Change{Publish: store.PublishChange{Variants: []pub.Variant{v}}, CRM: store.CRMChange{Notifications: notes}})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if v.Status == pub.StatusPublished {
			s.recordPublication(ContentActor, v)
		}
	}
	return errors.Join(errs...)
}
