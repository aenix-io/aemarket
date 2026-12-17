package service

import (
	"context"
	"errors"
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
	if !strings.HasPrefix(base, "https://") && (!s.Campaigns.AllowLoopbackLinks || !loopbackURL(base)) {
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
		return "", "", invalid("A link in the campaign cannot be tracked: %v.", err)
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
		return "", errf(http.StatusBadRequest, "badToken", "The link is not valid.")
	}
	cid, key, target := f[0], f[1], f[2]
	if !model.ValidURL(target) || strings.HasPrefix(strings.ToLower(target), "mailto:") {
		return "", errf(http.StatusBadRequest, "badToken", "The link is not valid.")
	}
	c, found := s.clickedCampaign(cid)
	if !found {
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

// clickedCampaign finds the campaign a click token names; a click on a
// campaign that is gone still redirects, it only records nothing.
func (s *Service) clickedCampaign(id string) (model.Campaign, bool) {
	c, err := s.campaign(s.store.Data(), id)
	return c, err == nil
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
		e.Detail = "Sending is on hold because " + st.State.HeldReason + ". An admin resumes it on the Deliverability screen."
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
	var out []model.Notification
	// The admins named in AEMARKET_ADMINS hear of it as well as the
	// policy's.
	for _, login := range s.adminLogins() {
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
		return DeliverabilityReport{}, invalid("Say what was done about the bounces or complaints before sending resumes.")
	}
	d := s.store.Data()
	if !d.Settings.Campaigns.State.Held() {
		return DeliverabilityReport{}, errf(http.StatusConflict, "notHeld", "Sending is not on hold.")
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
		return c, errf(http.StatusBadRequest, "noSeeds", "No seed inboxes are set. An admin adds the test inboxes in Sending settings.")
	}
	if s.Campaigns.Mailer == nil {
		return c, errNoRelay
	}
	if st.State.Held() {
		return c, errf(http.StatusConflict, "sendingHeld", "Sending is on hold because %s. An admin resumes it on the Deliverability screen.", st.State.HeldReason)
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
	w := ConsentWordsOf(f.Language)
	link := base + "/confirm?t=" + url.QueryEscape(tok) + "&lang=" + w.Lang
	co := s.companyName(d)
	if co == "" {
		co = w.Us
	}
	title := f.Title
	if title == "" {
		title = co
	}
	fill := strings.NewReplacer("%[1]s", co, "%[2]s", title)
	ask, ignore := fill.Replace(w.MailAsk), w.MailIgnore
	addr := strings.TrimSpace(snd.PostalAddress)
	text := w.MailHello + "\n\n" + ask + "\n\n" + w.Button + ": " + link + "\n\n" + ignore + "\n\n--\n" + co + "\n" + addr + "\n"
	body := `<p>` + html.EscapeString(w.MailHello) + `</p><p>` + html.EscapeString(ask) + `</p><p><a href="` + html.EscapeString(link) + `">` +
		html.EscapeString(w.Button) + `</a></p><p>` + html.EscapeString(ignore) + `</p><p style="color:#6b7280">` + html.EscapeString(co) + `<br>` +
		strings.ReplaceAll(html.EscapeString(addr), "\n", "<br>") + `</p>`
	m := mailsend.Message{From: mail.Address{Name: snd.FromName, Address: snd.FromEmail}, To: mail.Address{Name: p.Name, Address: p.Email},
		ReplyTo: snd.ReplyTo, Subject: fill.Replace(w.MailSubject), HTML: body, Text: text,
		MessageIDDomain: campaignSettings(d).SendingDomain, Date: s.Now(), Headers: map[string]string{"X-Consent-Confirmation": f.Slug},
		Transactional: true}
	res := s.Campaigns.Mailer.SendBatch(ctx, []mailsend.Message{m})
	if len(res) > 0 && res[0].Err != nil {
		return res[0].Err
	}
	return nil
}

// companyName is who the mail and the public pages name: the mail
// theme's company, else campaigns.company_name.
func (s *Service) companyName(d model.Dataset) string {
	if co := strings.TrimSpace(s.theme().CompanyName); co != "" {
		return co
	}
	return strings.TrimSpace(campaignSettings(d).CompanyName)
}

// ConsentWords are the double opt-in confirmation's mail and page in one
// language. In the sentences %[1]s is the company and %[2]s the form.
type ConsentWords struct {
	Lang                             string
	Us                               string
	MailSubject, MailHello, MailAsk  string
	MailIgnore, Button               string
	Title, Heading, Body             string
	DoneTitle, DoneHeading, DoneBody string
	ErrorHeading, ErrorBody          string
}

var consentWords = map[string]ConsentWords{
	"en": {Lang: "en", Us: "us",
		MailSubject: "Confirm your subscription to %[1]s", MailHello: "Hello,",
		MailAsk:    "Please confirm that you want to get email from %[1]s. You asked for it on the form “%[2]s”.",
		MailIgnore: "If it was not you, ignore this message: without the confirmation we will not send you any newsletter.",
		Button:     "Confirm my subscription",
		Title:      "Confirm your subscription", Heading: "Confirm your subscription", Body: "Press the button to start getting email from %[1]s.",
		DoneTitle: "Subscription confirmed", DoneHeading: "Your subscription is confirmed", DoneBody: "You will get email from %[1]s. Every message has a link to unsubscribe.",
		ErrorHeading: "This link does not work", ErrorBody: "The link is broken, expired or was not made by us. Fill in the form again and we will send a new one."},
	"de": {Lang: "de", Us: "uns",
		MailSubject: "Bestätigen Sie Ihr Abonnement bei %[1]s", MailHello: "Hallo,",
		MailAsk:    "Bitte bestätigen Sie, dass Sie E-Mails von %[1]s erhalten möchten. Sie haben sie über das Formular „%[2]s“ angefordert.",
		MailIgnore: "Wenn Sie das nicht waren, ignorieren Sie diese Nachricht: Ohne Bestätigung schicken wir Ihnen keinen Newsletter.",
		Button:     "Abonnement bestätigen",
		Title:      "Abonnement bestätigen", Heading: "Bestätigen Sie Ihr Abonnement", Body: "Klicken Sie auf die Schaltfläche, um E-Mails von %[1]s zu erhalten.",
		DoneTitle: "Abonnement bestätigt", DoneHeading: "Ihr Abonnement ist bestätigt", DoneBody: "Sie erhalten E-Mails von %[1]s. Jede Nachricht enthält einen Link zum Abmelden.",
		ErrorHeading: "Dieser Link funktioniert nicht", ErrorBody: "Der Link ist beschädigt, abgelaufen oder stammt nicht von uns. Füllen Sie das Formular erneut aus, und wir schicken Ihnen einen neuen."},
	"ru": {Lang: "ru", Us: "нас",
		MailSubject: "Подтвердите подписку на письма %[1]s", MailHello: "Здравствуйте!",
		MailAsk:    "Подтвердите, пожалуйста, что хотите получать письма от %[1]s. Вы подписались через форму «%[2]s».",
		MailIgnore: "Если вы не подписывались, просто не отвечайте на это письмо: без подтверждения мы не будем присылать вам рассылку.",
		Button:     "Подтвердить подписку",
		Title:      "Подтверждение подписки", Heading: "Подтвердите подписку", Body: "Нажмите кнопку, чтобы получать письма от %[1]s.",
		DoneTitle: "Подписка подтверждена", DoneHeading: "Подписка подтверждена", DoneBody: "Вы будете получать письма от %[1]s. В каждом письме есть ссылка, чтобы отписаться.",
		ErrorHeading: "Ссылка не работает", ErrorBody: "Ссылка повреждена, устарела или создана не нами. Заполните форму ещё раз, и мы пришлём новую."},
	"fr": {Lang: "fr", Us: "nous",
		MailSubject: "Confirmez votre abonnement à %[1]s", MailHello: "Bonjour,",
		MailAsk:    "Merci de confirmer que vous souhaitez recevoir des e-mails de %[1]s. Vous l'avez demandé via le formulaire « %[2]s ».",
		MailIgnore: "Si ce n'était pas vous, ignorez ce message : sans confirmation, nous ne vous enverrons aucune lettre d'information.",
		Button:     "Confirmer mon abonnement",
		Title:      "Confirmez votre abonnement", Heading: "Confirmez votre abonnement", Body: "Cliquez sur le bouton pour recevoir les e-mails de %[1]s.",
		DoneTitle: "Abonnement confirmé", DoneHeading: "Votre abonnement est confirmé", DoneBody: "Vous recevrez les e-mails de %[1]s. Chaque message contient un lien de désabonnement.",
		ErrorHeading: "Ce lien ne fonctionne pas", ErrorBody: "Le lien est endommagé, expiré ou ne vient pas de nous. Remplissez à nouveau le formulaire et nous vous en enverrons un nouveau."},
}

// ConsentWordsOf is the confirmation in a language tag's base language,
// English when it has none.
func ConsentWordsOf(tag string) ConsentWords {
	base := strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(base, "-_"); i >= 0 {
		base = base[:i]
	}
	if w, ok := consentWords[base]; ok {
		return w
	}
	return consentWords["en"]
}

// ConsentInfo is what the confirmation page shows.
type ConsentInfo struct {
	Company string `json:"company"`
	Done    bool   `json:"done"`
	// Language is the form's, which the page speaks.
	Language string `json:"language,omitempty"`
}

func (s *Service) consentClaim(token string) (string, string, error) {
	if len(s.Campaigns.UnsubscribeSecret) < mailsend.MinSecretLen {
		return "", "", errNoUnsubscribeSecret
	}
	f, err := mailsend.OpenFields(s.Campaigns.UnsubscribeSecret, "k1", 2, token)
	if err != nil {
		return "", "", errf(http.StatusBadRequest, "badToken", "The confirmation link is not valid.")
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
	d := s.store.Data()
	info := ConsentInfo{Company: s.companyName(d)}
	p, err := s.person(d, pid)
	if err != nil {
		return info, errf(http.StatusBadRequest, "badToken", "The confirmation link is no longer valid.")
	}
	formID := ""
	if p.PendingConsent != nil {
		formID = p.PendingConsent.FormID
	} else if p.Consent != nil {
		formID = p.Consent.FormID
	}
	if f, ok := formByRef(d, formID); ok && formID != "" {
		info.Language = ConsentWordsOf(f.Language).Lang
	}
	info.Done = p.PendingConsent == nil && p.Consent != nil && p.Consent.Marketing && p.Consent.At == at
	if !info.Done && (p.PendingConsent == nil || p.PendingConsent.At != at) {
		return info, errf(http.StatusBadRequest, "badToken", "The confirmation link is no longer valid.")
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
		return nil, errf(http.StatusNotFound, "unknownRoute", "The outbox exists only in a local demo started with --dev-fake-connectors.")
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

// campaignWrite is the change that stores a campaign read and changed by
// the caller. It is an edit on the campaign as the store holds it when it
// writes: the seed results stay as they are there, since the relay's
// events update them from another goroutine.
func campaignWrite(c model.Campaign) store.CRMChange {
	return store.CRMChange{EditCampaigns: map[string]func(model.Campaign) model.Campaign{c.ID: func(cur model.Campaign) model.Campaign {
		c.Seeds = cur.Seeds
		return c
	}}}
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
