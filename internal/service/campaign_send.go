package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/internal/deliverability"
	"github.com/aenix-io/aemarket/internal/mailrender"
	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The sender loop: every tick it starts the campaigns whose time came,
// and sends the next batch of each under the day's allowance of the ramp
// and the hourly cap of each receiving provider, engaged people first. It
// sends nothing while a DNS check of the sending domain fails.

// The sender's limits.
const (
	// campaignBatch is the most messages one tick sends per campaign.
	campaignBatch = 100
	// mxPerTick bounds the MX lookups of new domains in one tick; the
	// rest are looked up on the next ticks (their recipients wait).
	mxPerTick = 200
	// mxParallel is how many MX lookups run at once.
	mxParallel = 8
)

// unsubscribeBase is where the unsubscribe links point: the settings'
// base, else <public URL>/u; it must be https.
func (s *Service) unsubscribeBase(d model.Dataset) (string, error) {
	base := strings.TrimSpace(campaignSettings(d).UnsubscribeBaseURL)
	if base == "" && s.Campaigns.PublicURL != "" {
		base = strings.TrimRight(s.Campaigns.PublicURL, "/") + "/u"
	}
	if !strings.HasPrefix(base, "https://") && (!s.Campaigns.AllowLoopbackLinks || !loopbackURL(base)) {
		return "", errNoPublicURL
	}
	return base, nil
}

// message is one recipient's message: the rendered parts with their own
// unsubscribe link (an opaque token: no address in the link), the links
// through the click redirect when the campaign tracks clicks, the bulk
// headers and the feedback id.
func (s *Service) message(d model.Dataset, c model.Campaign, r mailrender.Rendered, snd model.SenderIdentity, to model.AudienceMember, tokenCampaign string) (mailsend.Message, error) {
	link, err := s.unsubscribeLink(d, to.Email, tokenCampaign)
	if err != nil {
		return mailsend.Message{}, err
	}
	link = withLanguage(link, c.Language)
	st := campaignSettings(d)
	html, text := r.HTML, r.Text
	if c.ClickTracking && !strings.HasPrefix(tokenCampaign, "test:") {
		if html, text, err = s.trackLinks(d, c.ID, to.Email, html, text); err != nil {
			return mailsend.Message{}, err
		}
	}
	h, t := mailsend.Personalize(html, text, link)
	m := mailsend.Message{From: mail.Address{Name: snd.FromName, Address: snd.FromEmail}, To: mail.Address{Name: to.Name, Address: to.Email},
		ReplyTo: snd.ReplyTo, Subject: c.Subject, HTML: h, Text: t, MessageIDDomain: st.SendingDomain, ListUnsubscribeURL: link,
		FeedbackID: c.ID + ":" + snd.ID + ":campaign:aemarket", Date: s.Now(), Headers: map[string]string{"X-Campaign-ID": c.ID}}
	if mb := strings.TrimSpace(st.UnsubscribeMailbox); mb != "" {
		m.ListUnsubscribeMailto = "mailto:" + mb + "?subject=unsubscribe"
	}
	return m, nil
}

// cachedMX is the MX hosts known for the domains, without looking any up.
func (s *Service) cachedMX(domains []string) map[string][]string {
	st := &s.campaignSt
	st.mu.Lock()
	defer st.mu.Unlock()
	out := map[string][]string{}
	for _, dm := range domains {
		if e, ok := st.mx[dm]; ok {
			out[dm] = e.hosts
		}
	}
	return out
}

// lookupMX answers the MX hosts of the domains from the cache of a day,
// looking up at most mxPerTick new ones; ok lists the domains answered.
func (s *Service) lookupMX(ctx context.Context, domains []string) (map[string][]string, map[string]bool) {
	st := &s.campaignSt
	now := s.Now()
	out := map[string][]string{}
	known := map[string]bool{}
	var todo []string
	st.mu.Lock()
	for _, dm := range domains {
		if _, consumer := consumerProvider(dm); consumer {
			known[dm] = true
			continue
		}
		if e, ok := st.mx[dm]; ok && now.Sub(e.at) < mxTTL {
			out[dm], known[dm] = e.hosts, true
			continue
		}
		if len(todo) < mxPerTick {
			todo = append(todo, dm)
		}
	}
	st.mu.Unlock()
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, mxParallel)
	for _, dm := range todo {
		wg.Add(1)
		sem <- struct{}{}
		go func(dm string) {
			defer wg.Done()
			defer func() { <-sem }()
			lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			recs, err := s.resolver().LookupMX(lctx, dm)
			var hosts []string
			for _, r := range recs {
				hosts = append(hosts, strings.ToLower(strings.TrimSuffix(r.Host, ".")))
			}
			if err != nil && len(hosts) == 0 && ctx.Err() != nil {
				return
			}
			mu.Lock()
			out[dm], known[dm] = hosts, true
			mu.Unlock()
			st.mu.Lock()
			if st.mx == nil {
				st.mx = map[string]mxEntry{}
			}
			st.mx[dm] = mxEntry{hosts: hosts, at: now}
			st.mu.Unlock()
		}(dm)
	}
	wg.Wait()
	return out, known
}

// consumerProvider reports a consumer mail domain, which needs no lookup.
func consumerProvider(domain string) (model.Provider, bool) {
	p := model.ProviderOf("x@"+domain, nil)
	return p, p != model.ProviderOther
}

// RunCampaigns sends campaigns every interval (a minute by default) until
// ctx ends.
func (s *Service) RunCampaigns(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		err := s.SendCampaigns(ctx)
		if ctx.Err() == nil {
			s.noteCampaignRound(err)
		}
		if err != nil && ctx.Err() == nil {
			s.campaignLog().Warn("campaigns: a sending round failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// SendCampaigns runs one round of the sender: the campaigns due start, and
// each sending one sends its next batch.
func (s *Service) SendCampaigns(ctx context.Context) error {
	s.campaignSt.tick.Lock()
	defer s.campaignSt.tick.Unlock()
	if err := s.reconcileSending(s.store.Data()); err != nil {
		return err
	}
	d := s.store.Data()
	now := s.Now().UTC()
	var due []model.Campaign
	for _, c := range d.CRM.Campaigns {
		switch {
		case c.Status == model.CampaignSending:
			due = append(due, c)
		case c.Status == model.CampaignScheduled && c.ScheduledAt != "" && c.ScheduledAt <= now.Format(time.RFC3339):
			due = append(due, c)
		}
	}
	if len(due) == 0 {
		return nil
	}
	if s.Campaigns.Mailer == nil {
		return errNoRelay
	}
	if checks, _ := s.dnsChecks(ctx, false); deliverability.Blocking(checks) {
		return errors.New("the sending domain's DNS fails a check: nothing is sent until it is fixed")
	}
	d = s.store.Data()
	sort.SliceStable(due, func(i, j int) bool { return due[i].ScheduledAt < due[j].ScheduledAt })
	for _, c := range due {
		held := s.checkHold()
		d = s.store.Data()
		if cur, err := s.campaign(d, c.ID); err == nil {
			c = cur
		}
		// A hold stops every message; a campaign with nothing left to
		// send is still marked sent.
		if held != nil && (c.Status == model.CampaignScheduled || hasQueued(c)) {
			return held
		}
		if c.Status == model.CampaignScheduled {
			started, err := s.startCampaign(d, c)
			if err != nil {
				return err
			}
			c = started
			d = s.store.Data()
		}
		more, err := s.sendBatch(ctx, d, c)
		if err != nil {
			return err
		}
		d = s.store.Data()
		if !more {
			break
		}
	}
	return nil
}

// startCampaign freezes the audience: every recipient is stored queued, so
// later changes to the people do not move the list under a running
// campaign (a new suppression still holds at sending).
func (s *Service) startCampaign(d model.Dataset, c model.Campaign) (model.Campaign, error) {
	aud := model.BuildAudience(c, d)
	results := make([]model.RecipientResult, 0, len(aud.Recipients))
	for _, r := range aud.Recipients {
		results = append(results, model.RecipientResult{PersonID: r.PersonID, Email: r.Email, Status: model.RecipientQueued})
	}
	c.Status, c.UpdatedAt = model.CampaignSending, s.stamp()
	if len(results) == 0 {
		c.Status, c.SentAt = model.CampaignSent, s.stamp()
	}
	ch := campaignWrite(c)
	if len(results) > 0 {
		ch.CampaignResults = []store.CampaignResults{{CampaignID: c.ID, Results: results}}
	}
	if err := s.store.Apply("campaigns", fmt.Sprintf("start campaign %s to %d", c.Name, len(results)), store.Change{CRM: ch}); err != nil {
		return c, err
	}
	return s.campaign(s.store.Data(), c.ID)
}

// sendBatch sends a campaign's next batch; more is false when the day's
// allowance is used up and no campaign may send more today.
func (s *Service) sendBatch(ctx context.Context, d model.Dataset, c model.Campaign) (bool, error) {
	st := campaignSettings(d)
	now := s.Now().UTC()
	people := map[string]model.Person{}
	for _, p := range d.People {
		people[p.ID] = p
	}
	grounds := sendGrounds(c, people)
	queued, suppressed := partitionQueued(d, c, people, grounds, now)
	if len(queued) == 0 {
		c.Status, c.SentAt, c.UpdatedAt = model.CampaignSent, s.stamp(), s.stamp()
		ch := campaignWrite(c)
		if len(suppressed) > 0 {
			ch.CampaignResults = []store.CampaignResults{{CampaignID: c.ID, Results: suppressed}}
		}
		return true, s.store.Apply("campaigns", "campaign sent: "+c.Name, store.Change{CRM: ch})
	}
	left := s.allowanceLeft(d)
	if left <= 0 {
		if len(suppressed) > 0 {
			return false, s.store.Apply("campaigns", "campaign skips suppressed: "+c.Name,
				store.Change{CRM: store.CRMChange{CampaignResults: []store.CampaignResults{{CampaignID: c.ID, Results: suppressed}}}})
		}
		return false, nil
	}
	n := campaignBatch
	if left < n {
		n = left
	}
	mx, known := s.lookupMX(ctx, model.SortedDomains(queued))
	var ready []model.AudienceMember
	for _, q := range queued {
		if known[model.EmailDomain(q.Email)] {
			ready = append(ready, q)
		}
	}
	order := model.SendOrder(ready, d.Touches, mx, now, st.EngagedDays)
	batch, _ := model.NextBatch(order, n, st.ProviderPerHour, model.SentSince(d.CRM.Campaigns, now.Truncate(time.Hour)), mx)
	results := suppressed
	var list []model.Suppression
	listChanged := false
	if len(batch) > 0 {
		var err error
		if results, list, listChanged, err = s.sendMessages(ctx, d, c, batch, grounds, mx, suppressed); err != nil {
			return true, err
		}
	}
	if len(results) == 0 {
		return true, nil
	}
	sentN := 0
	for _, r := range results {
		if r.Status == model.RecipientSent {
			sentN++
		}
	}
	ch := store.CRMChange{CampaignResults: []store.CampaignResults{{CampaignID: c.ID, Results: results}}}
	if listChanged {
		ch.EditSuppressions = model.SuppressionAdds(list[len(d.CRM.Suppressions):])
	}
	return true, s.store.Apply("campaigns", fmt.Sprintf("campaign %s: %d sent", c.Name, sentN), store.Change{CRM: ch})
}

// sendGrounds maps each queued recipient's address to the ground they are
// mailed on, which decides their footer. Like a suppression, a ground lost
// since the campaign started (consent withdrawn, the basis set to none, the
// person erased) holds at sending: the recipient is skipped before the batch
// is marked. Other changes (a segment, a tag) do not move the frozen list.
func sendGrounds(c model.Campaign, people map[string]model.Person) map[string]string {
	grounds := map[string]string{}
	for _, r := range c.Recipients {
		if p, ok := people[r.PersonID]; ok && r.Status == model.RecipientQueued {
			if g, _ := model.MailGround(p, c.Audience); g != "" {
				grounds[strings.ToLower(r.Email)] = g
			}
		}
	}
	return grounds
}

// partitionQueued splits the queued recipients into the ones to mail and
// the ones that fail now: suppressed, or without a ground to mail them on.
func partitionQueued(d model.Dataset, c model.Campaign, people map[string]model.Person, grounds map[string]string,
	now time.Time) ([]model.AudienceMember, []model.RecipientResult) {
	var queued []model.AudienceMember
	var suppressed []model.RecipientResult
	for _, r := range c.Recipients {
		if r.Status != model.RecipientQueued {
			continue
		}
		if why, ok := model.Suppressed(d.CRM.Suppressions, r.Email); ok {
			r.Status, r.At, r.Error = model.RecipientFailed, now.Format(time.RFC3339), "suppressed: "+string(why)
			suppressed = append(suppressed, r)
			continue
		}
		if _, ok := grounds[strings.ToLower(r.Email)]; !ok {
			r.Status, r.At, r.Error = model.RecipientFailed, now.Format(time.RFC3339), "no longer in the audience: no consent or legal basis to mail"
			suppressed = append(suppressed, r)
			continue
		}
		queued = append(queued, model.AudienceMember{PersonID: r.PersonID, Email: r.Email, Name: people[r.PersonID].Name, CompanyID: people[r.PersonID].CompanyID})
	}
	return queued, suppressed
}

// sendMessages renders, marks and sends a batch and answers the recipients'
// results and, when a hard bounce suppressed an address, the new list.
func (s *Service) sendMessages(ctx context.Context, d model.Dataset, c model.Campaign, batch []model.AudienceMember,
	grounds map[string]string, mx map[string][]string, suppressed []model.RecipientResult,
) (results []model.RecipientResult, list []model.Suppression, listChanged bool, err error) {
	msgs, sending, err := s.batchMessages(d, c, batch, grounds, mx)
	if err != nil {
		return nil, nil, false, err
	}
	// The batch is recorded as being sent, with its Message-IDs, before
	// the relay gets it: a crash after this commit leaves the recipients
	// "sending", and the next round marks them unknown instead of
	// mailing them again. The suppressed ones go in the same commit.
	mark := append(append([]model.RecipientResult(nil), suppressed...), sending...)
	if err := s.store.Apply("campaigns", fmt.Sprintf("campaign %s: sending %d", c.Name, len(sending)),
		store.Change{CRM: store.CRMChange{CampaignResults: []store.CampaignResults{{CampaignID: c.ID, Results: mark}}}}); err != nil {
		return nil, nil, false, err
	}
	sent := s.Campaigns.Mailer.SendBatch(ctx, msgs)
	at := s.Now().UTC().Format(time.RFC3339)
	for i := range batch {
		res := sending[i]
		res.At = at
		switch err := sent[i].Err; {
		case err == nil:
			res.Status = model.RecipientSent
			if sent[i].MessageID != "" {
				res.MessageID = sent[i].MessageID
			}
		case mailsend.Permanent(err) && model.HardRefusal(err.Error()):
			// The receiver says the address does not exist or is
			// disabled: a hard bounce, recorded against the "sending"
			// entry, suppressed at once and counted in the bounce rate.
			res.Status, res.Error = model.RecipientBouncedHard, err.Error()
			if list == nil {
				list = append([]model.Suppression(nil), d.CRM.Suppressions...)
			}
			var added bool
			list, added = model.AddSuppression(list, model.Suppression{Email: res.Email, Reason: model.SuppressHardBounce, At: at,
				Source: c.ID, Note: err.Error()})
			listChanged = listChanged || added
		case mailsend.Permanent(err):
			res.Status, res.Error = model.RecipientFailed, err.Error()
		default:
			// A temporary refusal: the recipient goes back to the queue
			// for the next round.
			res.Status, res.MessageID, res.Provider = model.RecipientQueued, "", ""
		}
		results = append(results, res)
	}
	return results, list, listChanged, nil
}

// batchMessages renders one message per recipient of the batch (one render
// per ground) and the "sending" entries that record them.
func (s *Service) batchMessages(d model.Dataset, c model.Campaign, batch []model.AudienceMember, grounds map[string]string,
	mx map[string][]string) ([]mailsend.Message, []model.RecipientResult, error) {
	st := campaignSettings(d)
	renders := map[string]mailrender.Rendered{}
	var snd model.SenderIdentity
	msgs := make([]mailsend.Message, 0, len(batch))
	sending := make([]model.RecipientResult, 0, len(batch))
	at := s.Now().UTC().Format(time.RFC3339)
	for _, b := range batch {
		g := grounds[strings.ToLower(b.Email)]
		r, ok := renders[g]
		if !ok {
			var err error
			if r, snd, err = s.renderFor(d, c, g); err != nil {
				return nil, nil, err
			}
			renders[g] = r
		}
		m, err := s.message(d, c, r, snd, b, c.ID)
		if err != nil {
			return nil, nil, err
		}
		m.MessageID = mailsend.StableMessageID(c.ID, b.Email, st.SendingDomain)
		msgs = append(msgs, m)
		sending = append(sending, model.RecipientResult{PersonID: b.PersonID, Email: b.Email, At: at, Status: model.RecipientSending,
			MessageID: m.MessageID, Provider: model.ProviderOf(b.Email, mx[model.EmailDomain(b.Email)])})
	}
	return msgs, sending, nil
}

// reconcileSending settles the recipients a stopped server left "sending":
// the relay may or may not have taken their messages, so they are marked
// unknown and never sent again; a relay event matched by the Message-ID
// recorded with them still moves them on. Called at the start of a round,
// under the round's lock, when no batch of this process is in flight.
func (s *Service) reconcileSending(d model.Dataset) error {
	at := s.stamp()
	var ch store.CRMChange
	n := 0
	for _, c := range d.CRM.Campaigns {
		var stuck []model.RecipientResult
		for _, r := range c.Recipients {
			if r.Status != model.RecipientSending {
				continue
			}
			r.Status, r.EventAt = model.RecipientUnknown, at
			r.Error = "the server stopped while this message was being handed to the relay; it may have gone and is not sent again"
			stuck = append(stuck, r)
		}
		if len(stuck) > 0 {
			ch.CampaignResults = append(ch.CampaignResults, store.CampaignResults{CampaignID: c.ID, Results: stuck})
			n += len(stuck)
		}
	}
	if n == 0 {
		return nil
	}
	s.campaignLog().Warn("campaigns: messages were being sent when the server stopped; marked unknown, not sent again", "count", n)
	return s.store.Apply("campaigns", fmt.Sprintf("campaigns: %d messages of an interrupted batch marked unknown", n), store.Change{CRM: ch})
}

// ---- the relay's events ----

func bareID(id string) string { return strings.ToLower(strings.Trim(strings.TrimSpace(id), "<>")) }

// CampaignEvents applies the relay's events to the recipients: matched by
// our Message-ID when the notification carries it, else by the address
// in the campaign that last sent to it. A hard bounce and a complaint put
// the address on the suppression list at once. It returns how many
// recipients changed.
func (s *Service) CampaignEvents(events []mailsend.Event) (int, error) {
	if len(events) == 0 {
		return 0, nil
	}
	r := newEventRound(s, s.store.Data())
	for _, ev := range events {
		if r.applySeed(ev) {
			continue
		}
		r.applyRecipient(ev)
	}
	r.suppressSoftBounces()
	ch := r.change()
	if len(ch.CampaignResults) == 0 && ch.EditSuppressions == nil && len(ch.EditCampaigns) == 0 {
		return 0, nil
	}
	if err := s.store.Apply("ses", fmt.Sprintf("relay events: %d", len(events)), store.Change{CRM: ch}); err != nil {
		return r.n, err
	}
	// A complaint or a bounce may cross the hold level: hold now rather
	// than at the next tick.
	_ = s.checkHold()
	return r.n, nil
}

// recipientLoc is a recipient (or a seed) by its campaign's index and its
// own index in the campaign.
type recipientLoc struct{ campaign, idx int }

// eventRound applies one call's relay events to the dataset they were read
// against and collects the change to write.
type eventRound struct {
	s                   *Service
	d                   model.Dataset
	byMsgID, byEmail    map[string]recipientLoc
	seedByMsgID         map[string]recipientLoc
	seedCampaigns       map[int]model.Campaign
	changed             map[string]map[string]model.RecipientResult
	list                []model.Suppression
	suppressionsChanged bool
	n                   int
	softBounced         map[string]bool
}

func newEventRound(s *Service, d model.Dataset) *eventRound {
	r := &eventRound{s: s, d: d, byMsgID: map[string]recipientLoc{}, byEmail: map[string]recipientLoc{},
		seedByMsgID: map[string]recipientLoc{}, seedCampaigns: map[int]model.Campaign{},
		changed: map[string]map[string]model.RecipientResult{}, softBounced: map[string]bool{},
		list: append([]model.Suppression(nil), d.CRM.Suppressions...)}
	for ci, c := range d.CRM.Campaigns {
		for ri, x := range c.Recipients {
			if x.Status == model.RecipientQueued {
				continue
			}
			if x.MessageID != "" {
				r.byMsgID[bareID(x.MessageID)] = recipientLoc{ci, ri}
			}
			e := strings.ToLower(x.Email)
			if prev, ok := r.byEmail[e]; !ok || d.CRM.Campaigns[prev.campaign].Recipients[prev.idx].At < x.At {
				r.byEmail[e] = recipientLoc{ci, ri}
			}
		}
	}
	for ci, c := range d.CRM.Campaigns {
		for si, x := range c.Seeds {
			if x.MessageID != "" {
				r.seedByMsgID[bareID(x.MessageID)] = recipientLoc{ci, si}
			}
		}
	}
	return r
}

// eventAt is when the event happened, now when the relay did not say.
func (r *eventRound) eventAt(ev mailsend.Event) string {
	if ev.At == "" {
		return r.s.stamp()
	}
	return ev.At
}

// applySeed applies an event about a seed and reports whether it was one.
// A seed is the owner's own inbox: its events suppress nothing.
func (r *eventRound) applySeed(ev mailsend.Event) bool {
	sl, isSeed := r.seedByMsgID[bareID(ev.MessageID)]
	if !isSeed || ev.MessageID == "" {
		return false
	}
	c, seen := r.seedCampaigns[sl.campaign]
	if !seen {
		c = r.d.CRM.Campaigns[sl.campaign]
		c.Seeds = append([]model.SeedResult(nil), c.Seeds...)
	}
	at := r.eventAt(ev)
	x := c.Seeds[sl.idx]
	res, did := model.ApplyRecipientEvent(model.RecipientResult{Status: x.Status}, ev.Kind.Status(), at, ev.Detail)
	if did {
		x.Status, x.EventAt = res.Status, at
		if ev.Detail != "" {
			x.Error = ev.Detail
		}
		c.Seeds[sl.idx] = x
		r.seedCampaigns[sl.campaign] = c
		r.n++
	}
	return true
}

// applyRecipient applies an event about a recipient (found by Message-ID,
// else by address) and the suppression it calls for.
func (r *eventRound) applyRecipient(ev mailsend.Event) {
	d := r.d
	l, ok := r.byMsgID[bareID(ev.MessageID)]
	if !ok || ev.MessageID == "" {
		l, ok = r.byEmail[strings.ToLower(ev.Email)]
	}
	status := ev.Kind.Status()
	at := r.eventAt(ev)
	if ok {
		c := d.CRM.Campaigns[l.campaign]
		cur := c.Recipients[l.idx]
		if prev, seen := r.changed[c.ID][strings.ToLower(cur.Email)]; seen {
			cur = prev
		}
		if next, did := model.ApplyRecipientEvent(cur, status, at, ev.Detail); did {
			if ev.SESMessageID != "" {
				next.RelayID = ev.SESMessageID
			}
			if r.changed[c.ID] == nil {
				r.changed[c.ID] = map[string]model.RecipientResult{}
			}
			r.changed[c.ID][strings.ToLower(next.Email)] = next
			r.n++
		}
	}
	if reason, sup := model.SuppressionFor(status); sup {
		src := "ses"
		if ok {
			src = d.CRM.Campaigns[l.campaign].ID
		}
		var added bool
		r.list, added = model.AddSuppression(r.list, model.Suppression{Email: ev.Email, Reason: reason, At: at, Source: src, Note: ev.Detail})
		r.suppressionsChanged = r.suppressionsChanged || added
	}
	if status == model.RecipientBouncedSoft && ok {
		r.softBounced[strings.ToLower(ev.Email)] = true
	}
}

// suppressSoftBounces suppresses the addresses whose soft bounces reached
// the configured count in a row (a mailbox full for months is as dead as a
// missing one).
func (r *eventRound) suppressSoftBounces() {
	if len(r.softBounced) == 0 {
		return
	}
	d := r.d
	after := append([]model.Campaign(nil), d.CRM.Campaigns...)
	for i := range after {
		if put, has := r.changed[after[i].ID]; has {
			rs := append([]model.RecipientResult(nil), after[i].Recipients...)
			for j := range rs {
				if x, hit := put[strings.ToLower(rs[j].Email)]; hit {
					rs[j] = x
				}
			}
			after[i].Recipients = rs
		}
	}
	limit := campaignSettings(d).SoftBounceLimit
	emails := make([]string, 0, len(r.softBounced))
	for e := range r.softBounced {
		emails = append(emails, e)
	}
	sort.Strings(emails)
	for _, e := range emails {
		if k := model.SoftBouncesInARow(after, e); k >= limit {
			var added bool
			r.list, added = model.AddSuppression(r.list, model.Suppression{Email: e, Reason: model.SuppressSoftBounce, At: r.s.stamp(), Source: "ses",
				Note: fmt.Sprintf("%d soft bounces in a row", k)})
			r.suppressionsChanged = r.suppressionsChanged || added
		}
	}
}

// change is the write the round's events call for.
func (r *eventRound) change() store.CRMChange {
	ch := store.CRMChange{}
	ids := make([]string, 0, len(r.changed))
	for id := range r.changed {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		cr := store.CampaignResults{CampaignID: id}
		for _, x := range r.changed[id] {
			cr.Results = append(cr.Results, x)
		}
		ch.CampaignResults = append(ch.CampaignResults, cr)
	}
	if r.suppressionsChanged {
		ch.EditSuppressions = model.SuppressionAdds(r.list[len(r.d.CRM.Suppressions):])
	}
	for _, c := range r.seedCampaigns {
		if ch.EditCampaigns == nil {
			ch.EditCampaigns = map[string]func(model.Campaign) model.Campaign{}
		}
		ch.EditCampaigns[c.ID] = withSeeds(c.Seeds)
	}
	return ch
}

// ErrSESOff answers the SNS route when no topic is configured.
var ErrSESOff = &Error{Status: http.StatusNotFound, Code: "unknownRoute", Detail: "This address does not lead anywhere.",
	Debug: "the relay's notifications are not switched on: set AEMARKET_SES_TOPIC_ARNS"}

// errNoPublicURL refuses unsubscribe links when the server does not know
// its public https address.
var errNoPublicURL = &Error{Status: http.StatusPreconditionFailed, Code: "publicURLMissing",
	Detail: "Unsubscribe links cannot be made yet: the server does not know its public address. An administrator needs to set it.",
	Debug:  "unsubscribe links need an https address: set AEMARKET_PUBLIC_URL or campaigns.unsubscribe_base_url in sales.yaml"}

// HandleSNS reads a POST of Amazon SNS: a subscription confirmation is
// confirmed by opening its address once; a notification's bounces,
// complaints and deliveries go to the recipients. It says what it did.
func (s *Service) HandleSNS(ctx context.Context, body []byte) (string, error) {
	if s.Campaigns.SNS == nil {
		return "", ErrSESOff
	}
	n, err := s.Campaigns.SNS.Parse(ctx, body)
	if err != nil {
		// The reason goes to our log only: the answer to an
		// unauthenticated caller is the same for every failure and
		// carries nothing of our network (a resolver's address, a
		// topic's existence).
		s.campaignLog().Warn("campaigns: SNS notification refused", "err", err, "reason", errors.Unwrap(err))
		return "", errf(http.StatusBadRequest, "badNotification", "%s", mailsend.ErrNotVerified.Error())
	}
	if n.SubscribeURL != "" {
		if n.Type != mailsend.SNSSubscriptionConfirmation {
			return "unsubscribe confirmation ignored", nil
		}
		hc := s.Campaigns.HTTP
		if hc == nil {
			hc = &http.Client{Timeout: 15 * time.Second}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, n.SubscribeURL, nil)
		if err != nil {
			return "", err
		}
		resp, err := hc.Do(req)
		if err != nil {
			s.campaignLog().Warn("campaigns: SNS subscription confirmation failed", "err", err)
			return "", errf(http.StatusBadGateway, "snsConfirm", "confirming the subscription failed")
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return "", errf(http.StatusBadGateway, "snsConfirm", "confirming the subscription failed: %s", resp.Status)
		}
		s.campaignLog().Info("campaigns: SNS subscription confirmed", "topic", n.TopicARN)
		return "subscription confirmed", nil
	}
	k, err := s.CampaignEvents(n.Events)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d events, %d recipients changed", len(n.Events), k), nil
}

// ---- unsubscribe ----

// withLanguage adds the page's language to an unsubscribe link, so the
// page answers in the campaign's language.
func withLanguage(link, lang string) string {
	sep := "?"
	if strings.Contains(link, "?") {
		sep = "&"
	}
	return link + sep + "lang=" + url.QueryEscape(mailrender.BaseLanguage(lang))
}

// UnsubscribeInfo is what the unsubscribe page shows.
type UnsubscribeInfo struct {
	Email    string `json:"email"`
	Campaign string `json:"campaign,omitempty"`
	Company  string `json:"company"`
	// Language is the campaign's language (en, de or ru), for the page.
	Language string `json:"language,omitempty"`
	Test     bool   `json:"test,omitempty"`
	Done     bool   `json:"done"`
}

// UnsubscribeLookup reads a token for the confirmation page, changing
// nothing (link scanners open every link). The token names a message and
// an address key; the address is found among the addresses that message
// went to.
func (s *Service) UnsubscribeLookup(token string) (UnsubscribeInfo, error) {
	info, _, err := s.unsubscribeClaim(token)
	return info, err
}

func (s *Service) unsubscribeClaim(token string) (UnsubscribeInfo, mailsend.UnsubscribeClaim, error) {
	if len(s.Campaigns.UnsubscribeSecret) < mailsend.MinSecretLen {
		return UnsubscribeInfo{}, mailsend.UnsubscribeClaim{}, errNoUnsubscribeSecret
	}
	cl, err := mailsend.ParseUnsubscribeToken(s.Campaigns.UnsubscribeSecret, token)
	if err != nil {
		return UnsubscribeInfo{}, cl, failed(http.StatusBadRequest, "badToken", "The unsubscribe link is not valid.", err)
	}
	d := s.store.Data()
	info := UnsubscribeInfo{Company: strings.TrimSpace(s.theme().CompanyName), Test: strings.HasPrefix(cl.Ref, "test:")}
	if info.Company == "" {
		info.Company = strings.TrimSpace(campaignSettings(d).CompanyName)
	}
	info.Email = s.addressOf(d, cl)
	cid := strings.TrimPrefix(strings.TrimPrefix(cl.Ref, "test:"), "seed:")
	if c, err := s.campaign(d, cid); err == nil {
		info.Campaign = c.Name
		if c.Language != "" {
			info.Language = mailrender.BaseLanguage(c.Language)
		}
	}
	if info.Email == "" {
		// The address is no longer held (the person was erased): there is
		// nothing left to mail.
		info.Done = !info.Test
		return info, cl, nil
	}
	_, info.Done = model.Suppressed(d.CRM.Suppressions, info.Email)
	return info, cl, nil
}

// addressOf finds the address an unsubscribe claim names: the first
// version's tokens carry it; the opaque ones are matched by the address
// key among the recipients of the campaign, the seeds, the draft of a
// sequence email, and the people.
func (s *Service) addressOf(d model.Dataset, cl mailsend.UnsubscribeClaim) string {
	if cl.Email != "" {
		return cl.Email
	}
	secret := s.Campaigns.UnsubscribeSecret
	match := func(e string) bool { return e != "" && mailsend.AddressKey(secret, e) == cl.AddrKey }
	ref := cl.Ref
	switch {
	case strings.HasPrefix(ref, "seq:"):
		id := strings.TrimPrefix(ref, "seq:")
		for _, dr := range d.Drafts {
			if dr.ID == id && match(strings.ToLower(dr.To)) {
				return strings.ToLower(dr.To)
			}
		}
	case strings.HasPrefix(ref, "test:"):
		return ""
	default:
		if c, err := s.campaign(d, strings.TrimPrefix(ref, "seed:")); err == nil {
			for _, r := range c.Recipients {
				if match(strings.ToLower(r.Email)) {
					return strings.ToLower(r.Email)
				}
			}
			for _, x := range c.Seeds {
				if match(strings.ToLower(x.Email)) {
					return strings.ToLower(x.Email)
				}
			}
		}
	}
	for _, p := range d.People {
		if e, ok := model.NormalizeEmail(p.Email); ok && match(e) {
			return e
		}
	}
	return ""
}

// Unsubscribe takes an address off all campaign and sequence mail at once
// (RFC 8058 one-click, or the page's button): it goes on the suppression
// list and the campaign's recipient is marked unsubscribed. A test
// message's link changes nothing.
func (s *Service) Unsubscribe(token string) (UnsubscribeInfo, error) {
	info, cl, err := s.unsubscribeClaim(token)
	if err != nil || info.Test || info.Email == "" {
		info.Done = err == nil
		return info, err
	}
	d := s.store.Data()
	at := s.stamp()
	ch := store.CRMChange{}
	list, added := model.AddSuppression(append([]model.Suppression(nil), d.CRM.Suppressions...),
		model.Suppression{Email: info.Email, Reason: model.SuppressUnsubscribed, At: at, Source: cl.Ref})
	if added {
		ch.EditSuppressions = model.SuppressionAdds(list[len(d.CRM.Suppressions):])
	}
	if c, err := s.campaign(d, cl.Ref); err == nil {
		for _, r := range c.Recipients {
			if strings.EqualFold(r.Email, info.Email) {
				if next, did := model.ApplyRecipientEvent(r, model.RecipientUnsubscribed, at, ""); did {
					ch.CampaignResults = []store.CampaignResults{{CampaignID: c.ID, Results: []model.RecipientResult{next}}}
				}
			}
		}
	}
	info.Done = true
	if ch.EditSuppressions == nil && ch.CampaignResults == nil {
		return info, nil
	}
	return info, s.store.Apply("unsubscribe", "unsubscribe "+mailsend.AddressKey(s.Campaigns.UnsubscribeSecret, info.Email), store.Change{CRM: ch})
}

// campaignTimeline is the campaign messages the people got, as timeline
// entries; since keeps those at or after a day.
func campaignTimeline(d model.Dataset, personIDs map[string]bool, since string) []TimelineEntry {
	var out []TimelineEntry
	for _, xs := range model.CampaignsOf(d.CRM.Campaigns, personIDs) {
		for i := range xs {
			x := xs[i]
			if since != "" && x.At < since {
				continue
			}
			out = append(out, TimelineEntry{Kind: "campaign", At: x.At, Campaign: &x})
		}
	}
	return out
}

func hasQueued(c model.Campaign) bool {
	for _, r := range c.Recipients {
		if r.Status == model.RecipientQueued {
			return true
		}
	}
	return false
}
