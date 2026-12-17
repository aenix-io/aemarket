package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The compliance side of the mail the system sends (docs/design/crm.md,
// "Campaigns: compliance"): opaque links (unsubscribe, click tracking,
// consent confirmation), the sending hold on bounce and complaint rates,
// the seed-list test, the footer of sequence emails and the double opt-in
// of forms. Data subject requests are in compliance_dsr.go.

func loopbackURL(base string) bool {
	u, err := url.Parse(base)
	return err == nil && u.Scheme == "http" && mailsend.Loopback(u.Hostname())
}

// unsubscribeLink is the one-click unsubscribe link of an address for a
// message reference: an opaque token that names the message and a key of
// the address, never the address.
func (s *Service) unsubscribeLink(d model.Dataset, email, ref string) (string, error) {
	if len(s.Campaigns.UnsubscribeSecret) < mailsend.MinSecretLen {
		return "", errNoUnsubscribeSecret
	}
	base, err := s.unsubscribeBase(d)
	if err != nil {
		return "", invalid("%v", err)
	}
	tok, err := mailsend.OpaqueUnsubscribeToken(s.Campaigns.UnsubscribeSecret, email, ref)
	if err != nil {
		return "", err
	}
	link, err := mailsend.LinkURL(base, tok, s.Campaigns.AllowLoopbackLinks)
	if err != nil {
		return "", invalid("%v", err)
	}
	return link, nil
}

// publicBase is the server's own origin for a public route (/c, /confirm):
// https, or http on a loopback host in a local demo.
func (s *Service) publicBase(override string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(override), "/")
	if base == "" {
		base = strings.TrimRight(s.Campaigns.PublicURL, "/")
	}
	if !strings.HasPrefix(base, "https://") && !(s.Campaigns.AllowLoopbackLinks && loopbackURL(base)) {
		return "", errors.New("links need the server's https address: set AEMARKET_PUBLIC_URL")
	}
	return base, nil
}

// ---- click tracking ----

var (
	hrefRe     = regexp.MustCompile(`href="(https?://[^"]+)"`)
	textLinkRe = regexp.MustCompile(`https?://[^\s<>"')\]]+`)
)

// trackLinks sends a message's links through the click redirect: each
// http(s) link of the body becomes <host>/c?t=<token> naming the campaign,
// the address key and the target. The unsubscribe placeholder and the
// privacy notice stay as they are.
func (s *Service) trackLinks(d model.Dataset, campaignID, email, htmlBody, text string) (string, string, error) {
	st := campaignSettings(d)
	base, err := s.publicBase(st.ClickTrackingHost)
	if err != nil {
		return "", "", invalid("click tracking: %v", err)
	}
	key := mailsend.AddressKey(s.Campaigns.UnsubscribeSecret, email)
	cache := map[string]string{}
	wrap := func(target string) string {
		if target == st.PrivacyURL || strings.Contains(target, "{{") {
			return target
		}
		if x, ok := cache[target]; ok {
			return x
		}
		tok, err := mailsend.SignFields(s.Campaigns.UnsubscribeSecret, "c1", campaignID, key, target)
		if err != nil {
			return target
		}
		out := base + "/c?t=" + url.QueryEscape(tok)
		cache[target] = out
		return out
	}
	htmlBody = hrefRe.ReplaceAllStringFunc(htmlBody, func(m string) string {
		target := html.UnescapeString(hrefRe.FindStringSubmatch(m)[1])
		return `href="` + html.EscapeString(wrap(target)) + `"`
	})
	text = textLinkRe.ReplaceAllStringFunc(text, func(m string) string {
		trimmed := strings.TrimRight(m, ".,;:!?")
		return wrap(trimmed) + m[len(trimmed):]
	})
	return htmlBody, text, nil
}

// ClickRedirect reads a click token: it records the click on the
// recipient (or the seed) of the campaign and answers the target to
// redirect to. A token the server did not sign is refused, so the route is
// no open redirect.
func (s *Service) ClickRedirect(token string) (string, error) {
	if len(s.Campaigns.UnsubscribeSecret) < mailsend.MinSecretLen {
		return "", errNoUnsubscribeSecret
	}
	f, err := mailsend.OpenFields(s.Campaigns.UnsubscribeSecret, "c1", 3, token)
	if err != nil {
		return "", errf(http.StatusBadRequest, "badToken", "the link is not valid")
	}
	cid, key, target := f[0], f[1], f[2]
	if !model.ValidURL(target) || strings.HasPrefix(strings.ToLower(target), "mailto:") {
		return "", errf(http.StatusBadRequest, "badToken", "the link is not valid")
	}
	d := s.store.Data()
	c, err := s.campaign(d, cid)
	if err != nil {
		return target, nil
	}
	secret := s.Campaigns.UnsubscribeSecret
	for _, r := range c.Recipients {
		if !r.Clicked && mailsend.AddressKey(secret, strings.ToLower(r.Email)) == key {
			r.Clicked = true
			err := s.store.Apply("click", "a click in campaign "+c.Name,
				store.Change{CRM: store.CRMChange{CampaignResults: []store.CampaignResults{{CampaignID: c.ID, Results: []model.RecipientResult{r}}}}})
			return target, err
		}
	}
	for i, x := range c.Seeds {
		if !x.Clicked && mailsend.AddressKey(secret, strings.ToLower(x.Email)) == key {
			seeds := append([]model.SeedResult(nil), c.Seeds...)
			seeds[i].Clicked = true
			return target, s.store.Apply("click", "a click in a seed of "+c.Name,
				store.Change{CRM: store.CRMChange{EditCampaigns: map[string]func(model.Campaign) model.Campaign{c.ID: withSeeds(seeds[i : i+1])}}})
		}
	}
	return target, nil
}

// ---- the sending hold ----

// HoldReport is the hold and the rates of the latest sends.
type HoldReport struct {
	Held       bool             `json:"held"`
	HeldAt     string           `json:"held_at,omitempty"`
	Reason     string           `json:"reason,omitempty"`
	Warn       bool             `json:"warn"`
	WarnReason string           `json:"warn_reason,omitempty"`
	ResumedAt  string           `json:"resumed_at,omitempty"`
	ResumedBy  string           `json:"resumed_by,omitempty"`
	Window     model.SendWindow `json:"window"`
}

func (s *Service) holdReport(d model.Dataset) HoldReport {
	st := campaignSettings(d)
	w := model.LatestSends(d.CRM.Campaigns, st.State.ResumedAt, st.Hold.WindowSends)
	level, why := model.CheckRates(w, st.Hold)
	r := HoldReport{Held: st.State.Held(), HeldAt: st.State.HeldAt, Reason: st.State.HeldReason, ResumedAt: st.State.ResumedAt,
		ResumedBy: st.State.ResumedBy, Window: w}
	if !r.Held && level != model.LevelOK {
		r.Warn, r.WarnReason = true, why
	}
	return r
}

var errHeld = &Error{Status: http.StatusConflict, Code: "sendingHeld"}

// checkHold measures the latest sends: over a hold level it holds all
// campaign sending (once: the admins get a bell entry) and refuses; over a
// warning level it tells the admins once a day. A hold in force refuses
// until an admin resumes it.
func (s *Service) checkHold() error {
	s.campaignSt.hold.Lock()
	defer s.campaignSt.hold.Unlock()
	d := s.store.Data()
	st := campaignSettings(d)
	if st.State.Held() {
		e := *errHeld
		e.Detail = "sending is on hold: " + st.State.HeldReason + "; an admin resumes it on the Deliverability screen"
		return &e
	}
	w := model.LatestSends(d.CRM.Campaigns, st.State.ResumedAt, st.Hold.WindowSends)
	level, why := model.CheckRates(w, st.Hold)
	now := s.Now().UTC()
	switch level {
	case model.LevelHold:
		next := d.Settings
		next.Campaigns.State.HeldAt, next.Campaigns.State.HeldReason = now.Format(time.RFC3339), why
		ch := store.Change{Settings: &next}
		ch.CRM.Notifications = s.adminNotices(now, "Campaign sending is on hold",
			"All campaign sending stopped because "+why+". Find the cause (a bad list, a broken form, a complaint wave) before an admin resumes sending on the Deliverability screen.")
		if err := s.store.Apply("campaigns", "hold campaign sending: "+why, ch); err != nil {
			return err
		}
		s.campaignLog().Warn("campaigns: sending held", "why", why)
		e := *errHeld
		e.Detail = "sending is on hold: " + why
		return &e
	case model.LevelWarn:
		if last, err := time.Parse(time.RFC3339, st.State.WarnedAt); err == nil && now.Sub(last) < 24*time.Hour {
			return nil
		}
		next := d.Settings
		next.Campaigns.State.WarnedAt = now.Format(time.RFC3339)
		ch := store.Change{Settings: &next}
		ch.CRM.Notifications = s.adminNotices(now, "Campaign bounce or complaint rate is high",
			"Sending goes on, but "+why+". Clean the list before the rate reaches the hold level.")
		return s.store.Apply("campaigns", "warn of the campaign rates", ch)
	}
	return nil
}

// adminNotices is one bell entry for each admin of the access policy.
func (s *Service) adminNotices(now time.Time, subject, body string) []model.Notification {
	p, err := s.store.Policy()
	if err != nil {
		return nil
	}
	var out []model.Notification
	seen := map[string]bool{}
	for _, login := range p.Admins {
		if login == "" || seen[login] {
			continue
		}
		seen[login] = true
		out = append(out, model.Notification{ID: newID(now), Login: login, Kind: model.NotifyDeliverability,
			At: now.Format(time.RFC3339), Subject: subject, Body: body})
	}
	return out
}

// ResumeSending lifts the hold: an admin's explicit action with a reason.
// The measuring window starts again from now, so the sends that caused the
// hold no longer count.
func (s *Service) ResumeSending(ctx context.Context, actor, reason string) (DeliverabilityReport, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return DeliverabilityReport{}, invalid("say what was done about the bounces or complaints before sending resumes")
	}
	d := s.store.Data()
	if !d.Settings.Campaigns.State.Held() {
		return DeliverabilityReport{}, errf(http.StatusConflict, "notHeld", "sending is not on hold")
	}
	next := d.Settings
	next.Campaigns.State = model.SendingState{ResumedAt: s.stamp(), ResumedBy: actor, ResumeReason: reason}
	if err := s.store.Apply(actor, "resume campaign sending: "+reason, store.Change{Settings: &next}); err != nil {
		return DeliverabilityReport{}, err
	}
	return s.Deliverability(ctx, false), nil
}

// ---- seed tests ----

// SeedTestCampaign sends the campaign as it is to the seed addresses of
// the settings (the owner's test inboxes at Gmail, Outlook, Yahoo and
// Microsoft 365) and records each message; the relay's events then mark
// them delivered or bounced. Whether a message landed in the inbox or in
// spam only the inbox shows: the owner opens the seeds.
func (s *Service) SeedTestCampaign(ctx context.Context, actor, id string) (model.Campaign, error) {
	d := s.store.Data()
	c, err := s.campaign(d, id)
	if err != nil {
		return c, err
	}
	st := campaignSettings(d)
	if len(st.SeedAddresses) == 0 {
		return c, errf(http.StatusBadRequest, "noSeeds", "no seed addresses are set: add your test inboxes in Sending settings")
	}
	if s.Campaigns.Mailer == nil {
		return c, errNoRelay
	}
	if st.State.Held() {
		return c, errf(http.StatusConflict, "sendingHeld", "sending is on hold: %s", st.State.HeldReason)
	}
	r, snd, err := s.render(d, c)
	if err != nil {
		return c, err
	}
	var addrs []string
	for _, a := range st.SeedAddresses {
		if e, ok := model.NormalizeEmail(a); ok {
			addrs = append(addrs, e)
		}
	}
	msgs := make([]mailsend.Message, 0, len(addrs))
	for _, e := range addrs {
		m, err := s.message(d, c, r, snd, model.AudienceMember{Email: e}, "seed:"+c.ID)
		if err != nil {
			return c, err
		}
		msgs = append(msgs, m)
	}
	res := s.Campaigns.Mailer.SendBatch(ctx, msgs)
	at := s.stamp()
	seeds := make([]model.SeedResult, len(addrs))
	for i, e := range addrs {
		x := model.SeedResult{Email: e, SentAt: at, Status: model.RecipientSent}
		if res[i].Err != nil {
			x.Status, x.Error = model.RecipientFailed, res[i].Err.Error()
		} else {
			x.MessageID = res[i].MessageID
		}
		seeds[i] = x
	}
	// The campaign may have changed while the relay took the messages: the
	// seeds go onto it as it is then.
	set := func(cur model.Campaign) model.Campaign { cur.Seeds = seeds; return cur }
	if err := s.store.Apply(actor, "seed test of campaign "+c.Name, store.Change{CRM: store.CRMChange{EditCampaigns: map[string]func(model.Campaign) model.Campaign{c.ID: set}}}); err != nil {
		return c, err
	}
	return s.campaign(s.store.Data(), c.ID)
}

// ---- sequence emails ----

// SequenceFooter is the footer and the headers of a sequence email: the
// opt-out line with the person's unsubscribe link, the company and its
// postal address, and List-Unsubscribe (the link and a mailto to the
// sending mailbox, whose "unsubscribe" reply the executor acts on) with
// List-Unsubscribe-Post for one click. With the footer switched off in
// the settings nothing is added.
func (h sequenceHooks) SequenceFooter(d model.Dataset, dr model.Draft, mailbox string) (string, map[string]string) {
	s := h.s
	st := campaignSettings(d)
	if !st.SequenceFooterOn() {
		return "", nil
	}
	link, err := s.unsubscribeLink(d, dr.To, "seq:"+dr.ID)
	if err != nil {
		link = ""
	}
	postal := strings.TrimSpace(st.PostalAddress)
	if postal == "" && len(d.CRM.Senders) > 0 {
		postal = d.CRM.Senders[0].PostalAddress
	}
	footer := model.SequenceFooter(st.SequenceOptOutLine, link, s.theme().CompanyName, postal)
	if u := strings.TrimSpace(st.PrivacyURL); u != "" {
		footer += "\nPrivacy notice: " + u
	}
	var lu []string
	if link != "" {
		lu = append(lu, "<"+link+">")
	}
	if mailbox != "" {
		lu = append(lu, "<mailto:"+mailbox+"?subject=unsubscribe>")
	}
	headers := map[string]string{}
	if len(lu) > 0 {
		headers["List-Unsubscribe"] = strings.Join(lu, ", ")
	}
	if link != "" {
		headers["List-Unsubscribe-Post"] = "List-Unsubscribe=One-Click"
	}
	return footer, headers
}

// ---- double opt-in ----

// sendConsentConfirmation mails the person of a double opt-in form the
// link that confirms their marketing consent, from the first sender
// identity through the relay. Without a relay, a sender or a public
// address it is logged, and the consent stays pending.
func (s *Service) sendConsentConfirmation(ctx context.Context, f model.Form, p model.Person) error {
	if p.PendingConsent == nil {
		return nil
	}
	d := s.store.Data()
	if s.Campaigns.Mailer == nil {
		return errNoRelay
	}
	if len(d.CRM.Senders) == 0 {
		return errors.New("no sender identity to mail the confirmation from")
	}
	snd := d.CRM.Senders[0]
	base, err := s.publicBase("")
	if err != nil {
		return err
	}
	tok, err := mailsend.SignFields(s.Campaigns.UnsubscribeSecret, "k1", p.ID, p.PendingConsent.At)
	if err != nil {
		return err
	}
	link := base + "/confirm?t=" + url.QueryEscape(tok)
	co := s.theme().CompanyName
	title := f.Title
	if title == "" {
		title = co
	}
	text := fmt.Sprintf("Hello,\n\nPlease confirm that you want to get email from %s. You asked for it on the form %q.\n\nConfirm: %s\n\nIf it was not you, ignore this message: without the confirmation we will not send you any newsletter.\n\n--\n%s\n%s\n",
		co, title, link, co, strings.TrimSpace(snd.PostalAddress))
	body := fmt.Sprintf(`<p>Hello,</p><p>Please confirm that you want to get email from %s. You asked for it on the form “%s”.</p><p><a href="%s">Confirm my subscription</a></p><p>If it was not you, ignore this message: without the confirmation we will not send you any newsletter.</p><p style="color:#6b7280">%s<br>%s</p>`,
		html.EscapeString(co), html.EscapeString(title), html.EscapeString(link), html.EscapeString(co), strings.ReplaceAll(html.EscapeString(strings.TrimSpace(snd.PostalAddress)), "\n", "<br>"))
	m := mailsend.Message{From: mail.Address{Name: snd.FromName, Address: snd.FromEmail}, To: mail.Address{Name: p.Name, Address: p.Email},
		ReplyTo: snd.ReplyTo, Subject: "Confirm your subscription to " + co, HTML: body, Text: text,
		MessageIDDomain: campaignSettings(d).SendingDomain, Date: s.Now(), Headers: map[string]string{"X-Consent-Confirmation": f.Slug}, Transactional: true}
	res := s.Campaigns.Mailer.SendBatch(ctx, []mailsend.Message{m})
	if len(res) > 0 && res[0].Err != nil {
		return res[0].Err
	}
	return nil
}

// ConsentInfo is what the confirmation page shows.
type ConsentInfo struct {
	Company string `json:"company"`
	Done    bool   `json:"done"`
}

func (s *Service) consentClaim(token string) (string, string, error) {
	if len(s.Campaigns.UnsubscribeSecret) < mailsend.MinSecretLen {
		return "", "", errNoUnsubscribeSecret
	}
	f, err := mailsend.OpenFields(s.Campaigns.UnsubscribeSecret, "k1", 2, token)
	if err != nil {
		return "", "", errf(http.StatusBadRequest, "badToken", "the confirmation link is not valid")
	}
	return f[0], f[1], nil
}

// ConsentLookup reads a confirmation token for the page, changing
// nothing (mail scanners open links).
func (s *Service) ConsentLookup(token string) (ConsentInfo, error) {
	pid, at, err := s.consentClaim(token)
	if err != nil {
		return ConsentInfo{}, err
	}
	info := ConsentInfo{Company: s.theme().CompanyName}
	p, err := s.person(s.store.Data(), pid)
	if err != nil {
		return info, errf(http.StatusBadRequest, "badToken", "the confirmation link is no longer valid")
	}
	info.Done = p.PendingConsent == nil && p.Consent != nil && p.Consent.Marketing && p.Consent.At == at
	if !info.Done && (p.PendingConsent == nil || p.PendingConsent.At != at) {
		return info, errf(http.StatusBadRequest, "badToken", "the confirmation link is no longer valid")
	}
	return info, nil
}

// ConfirmConsent records the confirmation click: the pending marketing
// consent becomes the person's, with the time and the address of the
// click.
func (s *Service) ConfirmConsent(token, ip string) (ConsentInfo, error) {
	info, err := s.ConsentLookup(token)
	if err != nil || info.Done {
		return info, err
	}
	pid, _, _ := s.consentClaim(token)
	p, err := s.person(s.store.Data(), pid)
	if err != nil {
		return info, err
	}
	p, _ = model.ConfirmConsent(p, s.stamp(), ip)
	if err := s.store.Apply(model.FormBy, "confirm the marketing consent of "+p.ID, store.Change{People: []model.Person{p}}); err != nil {
		return info, err
	}
	info.Done = true
	return info, nil
}

// DevOutbox is what the local demo's relay accepted, newest first; the
// route answers only while the dev fakes are on.
func (s *Service) DevOutbox() ([]mailsend.OutboxMail, error) {
	ob, ok := s.Campaigns.Mailer.(interface{ Outbox() []mailsend.OutboxMail })
	if !ok {
		return nil, errf(http.StatusNotFound, "unknownRoute", "the outbox exists only in a local demo (--dev-fake-connectors)")
	}
	return ob.Outbox(), nil
}

// MessageRecorded reports a Message-ID the store already holds on a
// campaign recipient or seed: the local demo's relay waits for it before
// it reports the message's events, as a real relay's notifications come
// after the sending round has recorded the message.
func (s *Service) MessageRecorded(id string) bool {
	id = bareID(id)
	for _, c := range s.store.Data().CRM.Campaigns {
		for _, r := range c.Recipients {
			if r.MessageID != "" && bareID(r.MessageID) == id {
				return true
			}
		}
		for _, x := range c.Seeds {
			if x.MessageID != "" && bareID(x.MessageID) == id {
				return true
			}
		}
	}
	return false
}

// withSeeds is an edit that puts seed results on the campaign as it is
// when the store writes it, matched by Message-ID; a seed test sent since
// (other message ids) is left alone.
func withSeeds(seeds []model.SeedResult) func(model.Campaign) model.Campaign {
	byID := map[string]model.SeedResult{}
	for _, x := range seeds {
		if x.MessageID != "" {
			byID[x.MessageID] = x
		}
	}
	return func(c model.Campaign) model.Campaign {
		c.Seeds = append([]model.SeedResult(nil), c.Seeds...)
		for i, x := range c.Seeds {
			if y, ok := byID[x.MessageID]; ok && x.MessageID != "" {
				c.Seeds[i] = y
			}
		}
		return c
	}
}
