package service

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The reminders loop and the bell. Every minute the server records the
// reminders that went off (an activity's remind_at, an open deal's next
// step on the morning of its day) as notifications of their owner, marks
// them reminded (reminded_at, next_step_reminded_for) in the same commit so
// a restart never reminds twice, and mails the notifications that are to
// be mailed from the service mailbox (crm.service_mailbox of sales.yaml):
// the reminders when crm.remind_by_mail is on, the form notifications
// whenever the mailbox is set. Design: docs/design/crm.md, "Tasks and
// reminders".

// RemindActor is who the loop's commits are by.
const RemindActor = "aemarket"

// staleReminder is how late a reminder may go off and still notify: one
// that went off longer ago (an imported task, a server that was down for
// days) is marked reminded without a notification or a mail, so a first
// run never floods the bell. It stays on the reminders list.
const staleReminder = 72 * time.Hour

// mailAttempts is how often a notification's mail is tried.
const mailAttempts = 3

// mailTimeout bounds one send.
const mailTimeout = 30 * time.Second

// crmState is the service's state for the form engine and the loop.
type crmState struct {
	// submitMu keeps two submissions from creating the same person.
	submitMu sync.Mutex
	// remindMu single-flights a tick.
	remindMu sync.Mutex
	// formMailMu keeps two rounds from sending one form mail twice.
	formMailMu sync.Mutex
	kickOnce   sync.Once
	kick       chan struct{}
}

func (s *Service) kicker() chan struct{} {
	s.crm.kickOnce.Do(func() { s.crm.kick = make(chan struct{}, 1) })
	return s.crm.kick
}

// kickNotifier asks the loop to run now (a submission's mail), without
// waiting for it.
func (s *Service) kickNotifier() {
	select {
	case s.kicker() <- struct{}{}:
	default:
	}
}

// RemindResult is what one tick did.
type RemindResult struct {
	Reminded   int `json:"reminded"`   // activities whose reminder went off
	NextSteps  int `json:"next_steps"` // deals whose next step came
	Stale      int `json:"stale"`      // marked reminded without a notification
	Mailed     int `json:"mailed"`
	MailFailed int `json:"mail_failed"`
}

// RunReminders ticks until ctx ends: every interval, and at once when a
// submission asks for its mail.
func (s *Service) RunReminders(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	kick := s.kicker()
	for {
		s.drainFormQueueQuietly()
		s.importNewProposalsQuietly()
		s.formMailTickQuietly(ctx)
		s.pruneUndo()
		s.keepStartQueueQuietly()
		if _, err := s.RemindTick(ctx); err != nil {
			slog.Warn("crm: reminders tick failed; will retry", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-kick:
		}
	}
}

// RemindTick records the reminders due and mails what is to be mailed.
func (s *Service) RemindTick(ctx context.Context) (RemindResult, error) {
	s.crm.remindMu.Lock()
	defer s.crm.remindMu.Unlock()
	var res RemindResult
	// One read-modify-write: the activities and deals are read under the
	// write lock and only their reminder marks change, so an edit made
	// meanwhile is never written over (R10-2).
	err := s.store.UpdateTx(RemindActor, "reminders", func(tx *store.Tx) (store.Change, error) {
		res = RemindResult{}
		d := *tx.Data
		now := s.Now().UTC()
		stamp := now.Format(time.RFC3339)
		mailOn := d.Settings.CRM.RemindByMail && d.Settings.CRM.ServiceMailbox != ""
		deals := map[string]model.Deal{}
		for _, x := range d.CRM.Deals {
			deals[x.ID] = x
		}
		ch := store.Change{}
		missed := missedReminders{}
		for _, a := range d.CRM.Activities {
			if a.Done || a.RemindedAt != "" {
				continue
			}
			at, err := time.Parse(time.RFC3339, a.RemindAt)
			if err != nil || at.After(now) {
				continue
			}
			a.RemindedAt = stamp
			ch.CRM.Activities = append(ch.CRM.Activities, a)
			owner := a.Owner
			if owner == "" {
				owner = a.CreatedBy
			}
			if owner == "" || now.Sub(at) > staleReminder {
				res.Stale++
				missed.add(owner, activityTitle(a), at)
				continue
			}
			res.Reminded++
			ch.CRM.Notifications = append(ch.CRM.Notifications, model.Notification{ID: newID(now), Login: owner, Kind: model.NotifyReminder,
				At: stamp, Subject: activityTitle(a), Body: s.activityBody(d, a, deals[a.DealID]), ActivityID: a.ID, DealID: a.DealID,
				CompanyID: a.CompanyID, PersonIDs: a.PersonIDs, Mail: mailOn})
		}
		for _, x := range d.CRM.Deals {
			if x.Status != model.DealOpen || d.CRM.Config.IsProposal(x) || x.NextStepAt == "" || x.NextStepRemindedFor == x.NextStepAt {
				continue
			}
			at, err := time.Parse(time.RFC3339, DefaultRemindAt(x.NextStepAt, "", s.Location))
			if err != nil || at.After(now) {
				continue
			}
			x.NextStepRemindedFor = x.NextStepAt
			ch.CRM.Deals = append(ch.CRM.Deals, x)
			owner := x.Owner
			if owner == "" {
				owner = x.CreatedBy
			}
			if owner == "" || owner == model.FormBy || now.Sub(at) > staleReminder {
				res.Stale++
				if owner != model.FormBy {
					missed.add(owner, x.NextStep+" — "+x.Title, at)
				}
				continue
			}
			res.NextSteps++
			step := x.NextStep
			if step == "" {
				step = "Next step"
			}
			ch.CRM.Notifications = append(ch.CRM.Notifications, model.Notification{ID: newID(now), Login: owner, Kind: model.NotifyNextStep,
				At: stamp, Subject: step + " — " + x.Title, Body: s.nextStepBody(d, x), DealID: x.ID, CompanyID: x.CompanyID,
				PersonIDs: x.PersonIDs, Mail: mailOn})
		}
		if len(ch.CRM.Activities)+len(ch.CRM.Deals) == 0 {
			return store.Change{}, nil
		}
		ch.CRM.Notifications = append(ch.CRM.Notifications, missed.notifications(now, mailOn, s.PublicURL)...)
		tx.Summary = fmt.Sprintf("reminders: %d activities, %d next steps", len(ch.CRM.Activities), len(ch.CRM.Deals))
		return ch, nil
	})
	if err != nil {
		return res, err
	}
	mailed, failed, err := s.mailPending(ctx)
	res.Mailed, res.MailFailed = mailed, failed
	return res, err
}

// missedReminders gathers, per owner, the reminders that came due longer
// than staleReminder ago (a long downtime, an import): instead of one
// notification each, the owner gets one that lists them.
type missedReminders map[string][]missedReminder

type missedReminder struct {
	title string
	at    time.Time
}

func (m missedReminders) add(owner, title string, at time.Time) {
	if owner == "" {
		return
	}
	m[owner] = append(m[owner], missedReminder{title: strings.TrimSpace(strings.TrimPrefix(title, " — ")), at: at})
}

// maxMissedListed bounds the reminders a summary lists by name.
const maxMissedListed = 30

// notifications are the summaries, one per owner, in login order.
func (m missedReminders) notifications(now time.Time, mail bool, publicURL string) []model.Notification {
	logins := make([]string, 0, len(m))
	for l := range m {
		logins = append(logins, l)
	}
	sort.Strings(logins)
	stamp := now.Format(time.RFC3339)
	var out []model.Notification
	for _, login := range logins {
		xs := m[login]
		sort.SliceStable(xs, func(i, j int) bool { return xs[i].at.Before(xs[j].at) })
		var b strings.Builder
		fmt.Fprintf(&b, "These reminders came due more than %d hours ago and were not shown one by one:\n", int(staleReminder.Hours()))
		for i, x := range xs {
			if i == maxMissedListed {
				fmt.Fprintf(&b, "…and %d more.\n", len(xs)-maxMissedListed)
				break
			}
			fmt.Fprintf(&b, "- %s (due %s)\n", x.title, x.at.Format("2006-01-02 15:04"))
		}
		b.WriteString("They stay on your task list.")
		if publicURL != "" {
			b.WriteString(" " + strings.TrimRight(publicURL, "/") + "/crm/tasks")
		}
		subject := "1 overdue reminder was not shown on time"
		if len(xs) > 1 {
			subject = fmt.Sprintf("%d overdue reminders were not shown on time", len(xs))
		}
		out = append(out, model.Notification{ID: newID(now), Login: login, Kind: model.NotifyReminder, At: stamp,
			Subject: subject, Body: b.String(), Mail: mail})
	}
	return out
}

func activityTitle(a model.Activity) string {
	k := string(a.Kind)
	if k == "" {
		k = "task"
	}
	return strings.ToUpper(k[:1]) + k[1:] + ": " + a.Subject
}

// recordNames are the company's and the people's names, for a mail.
func recordNames(d model.Dataset, companyID string, personIDs []string) (string, []string) {
	company := ""
	for _, c := range d.Companies {
		if c.ID == companyID {
			company = c.Name
		}
	}
	var people []string
	for _, id := range personIDs {
		for _, p := range d.People {
			if p.ID == id {
				people = append(people, p.Name)
			}
		}
	}
	return company, people
}

func (s *Service) activityBody(d model.Dataset, a model.Activity, deal model.Deal) string {
	var b strings.Builder
	when := s.mailDay(a.Due)
	if a.DueTime != "" && when != "" {
		when += " at " + s.mailTime(a.DueTime)
	}
	if when != "" {
		fmt.Fprintf(&b, "%s is due %s.\n", activityTitle(a), when)
	} else {
		fmt.Fprintf(&b, "%s.\n", activityTitle(a))
	}
	company, people := recordNames(d, a.CompanyID, a.PersonIDs)
	if deal.ID != "" {
		fmt.Fprintf(&b, "Deal: %s\n", deal.Title)
	}
	if company != "" {
		fmt.Fprintf(&b, "Company: %s %s\n", company, s.link("companies", a.CompanyID))
	}
	if len(people) > 0 {
		fmt.Fprintf(&b, "People: %s\n", strings.Join(people, ", "))
	}
	if a.Location != "" {
		fmt.Fprintf(&b, "Where: %s\n", a.Location)
	}
	if a.Note != "" {
		fmt.Fprintf(&b, "\n%s\n", a.Note)
	}
	return strings.TrimSpace(b.String())
}

func (s *Service) nextStepBody(d model.Dataset, x model.Deal) string {
	var b strings.Builder
	step := x.NextStep
	if step == "" {
		step = "The next step"
	}
	if when := s.mailDay(x.NextStepAt); when != "" {
		fmt.Fprintf(&b, "%s of the deal “%s” is due %s.\n", step, x.Title, when)
	} else {
		fmt.Fprintf(&b, "%s of the deal “%s” is due.\n", step, x.Title)
	}
	company, people := recordNames(d, x.CompanyID, x.PersonIDs)
	if company != "" {
		fmt.Fprintf(&b, "Company: %s %s\n", company, s.link("companies", x.CompanyID))
	}
	if len(people) > 0 {
		fmt.Fprintf(&b, "People: %s\n", strings.Join(people, ", "))
	}
	return strings.TrimSpace(b.String())
}

// userEmails are the addresses the system mail reaches each login at: the
// access policy's first email of the user, else the mailbox they
// connected, else the login itself when it is an address.
func (s *Service) userEmail(d model.Dataset, login string) string {
	if p, err := s.store.Policy(); err == nil {
		if u, ok := p.Users[login]; ok {
			for _, e := range u.Emails {
				if e = strings.TrimSpace(e); strings.Contains(e, "@") {
					return e
				}
			}
		}
	}
	for _, mb := range d.Mailboxes {
		if mb.ConnectedBy == login && mb.Email != "" {
			return mb.Email
		}
	}
	if e := strings.TrimPrefix(login, "oidc:"); strings.Contains(e, "@") && !strings.ContainsAny(e, " <>") {
		return e
	}
	return ""
}

// serviceBox opens the service mailbox; why says what is missing when it
// cannot be, and retry whether trying again later may help.
func (s *Service) serviceBox(d model.Dataset) (box connectors.Mailbox, token, why string, retry bool) {
	id := d.Settings.CRM.ServiceMailbox
	if id == "" {
		return nil, "", "no service mailbox is set (crm.service_mailbox)", false
	}
	var mb model.Mailbox
	for _, m := range d.Mailboxes {
		if m.ID == id {
			mb = m
		}
	}
	switch {
	case mb.ID == "":
		return nil, "", "the service mailbox " + id + " is not connected", false
	case s.V3.Reg == nil || s.V3.Reg.Mail == nil || s.V3.Box == nil:
		return nil, "", "mail is not configured on this server", false
	}
	tok, err := s.V3.Box.Open(mb.Token)
	if err != nil {
		return nil, "", "the service mailbox " + mb.Email + " must be signed in again", true
	}
	return s.V3.Reg.Mail.Open(mb.Email, tok), tok, "", true
}

// mailInterrupted is the error a notification gets whose mail was being
// sent when the server stopped.
const mailInterrupted = "the server stopped while this mail was being sent; it may have gone and is not sent again"

// mailPending sends the notifications still to be mailed. Each is marked
// as being sent in a commit before the mailbox gets it, and recorded as
// mailed in another right after, so a crash sends none twice: one found
// marked but not mailed (the server stopped in between; the reminders
// tick holds remindMu, so none is in flight here) is settled as
// interrupted instead of being mailed again.
func (s *Service) mailPending(ctx context.Context) (mailed, failed int, err error) {
	d := s.store.Data()
	var pending, stuck []model.Notification
	for _, n := range d.CRM.Notifications {
		switch {
		case n.MailInterrupted():
			n.Mail, n.MailError = false, mailInterrupted
			stuck = append(stuck, n)
		case n.MailPending(mailAttempts):
			pending = append(pending, n)
		}
	}
	if len(stuck) > 0 {
		slog.Warn("crm: notification mails were being sent when the server stopped; not sent again", "count", len(stuck))
		if err := s.store.Apply(RemindActor, fmt.Sprintf("notifications: %d mails interrupted", len(stuck)),
			store.Change{CRM: store.CRMChange{Notifications: stuck}}); err != nil {
			return 0, len(stuck), err
		}
		failed += len(stuck)
	}
	if len(pending) == 0 {
		return 0, failed, nil
	}
	sort.SliceStable(pending, func(i, j int) bool { return pending[i].ID < pending[j].ID })
	box, token, why, retry := s.serviceBox(d)
	if box == nil {
		for i := range pending {
			if retry {
				pending[i].MailAttempts++
			} else {
				pending[i].Mail = false
			}
			pending[i].MailError = why
		}
		failed += len(pending)
		return 0, failed, s.store.Apply(RemindActor, fmt.Sprintf("notifications: %d not mailed", failed),
			store.Change{CRM: store.CRMChange{Notifications: pending}})
	}
	for _, n := range pending {
		to := s.userEmail(d, n.Login)
		if to == "" {
			n.Mail, n.MailError = false, "no address for "+n.Login+": add the user's email to the access policy"
			failed++
		} else {
			body := n.Body
			if s.PublicURL != "" {
				body += "\n\n" + strings.TrimRight(s.PublicURL, "/") + "/"
			}
			n.MailSendingAt = s.Now().UTC().Format(time.RFC3339)
			if err := s.store.Apply(RemindActor, "notification mailing to "+n.Login, store.Change{CRM: store.CRMChange{Notifications: []model.Notification{n}}}); err != nil {
				return mailed, failed, err
			}
			sctx, cancel := context.WithTimeout(ctx, mailTimeout)
			_, serr := box.Send(sctx, connectors.Message{FromName: "aemarket", To: to, Subject: "[aemarket] " + n.Subject, Body: body})
			cancel()
			if serr != nil {
				n.MailSendingAt = ""
				n.MailAttempts++
				n.MailError = connectors.Redact(serr.Error(), token)
				failed++
				slog.Warn("crm: a notification was not mailed", "login", n.Login, "attempt", n.MailAttempts, "err", n.MailError)
			} else {
				n.MailedAt, n.MailError = s.Now().UTC().Format(time.RFC3339), ""
				mailed++
			}
		}
		if err := s.store.Apply(RemindActor, "notification mailed to "+n.Login, store.Change{CRM: store.CRMChange{Notifications: []model.Notification{n}}}); err != nil {
			return mailed, failed, err
		}
	}
	return mailed, failed, nil
}

// ---- the bell ----

// Bell is a user's notifications, newest first, and how many are unseen.
type Bell struct {
	Unseen        int                  `json:"unseen"`
	Notifications []model.Notification `json:"notifications"`
}

// maxBell is how many notifications the bell lists.
const maxBell = 200

// Notifications are the login's notifications: the unseen ones, or with
// all the latest ones seen or not.
func (s *Service) Notifications(login string, all bool) Bell {
	out := Bell{Notifications: []model.Notification{}}
	for _, n := range s.store.Data().CRM.Notifications {
		if n.Login != login || n.MailOnly {
			continue
		}
		if n.SeenAt == "" {
			out.Unseen++
		}
		if all || n.SeenAt == "" {
			out.Notifications = append(out.Notifications, n)
		}
	}
	sort.SliceStable(out.Notifications, func(i, j int) bool {
		a, b := out.Notifications[i], out.Notifications[j]
		if a.At != b.At {
			return a.At > b.At
		}
		return a.ID > b.ID
	})
	if len(out.Notifications) > maxBell {
		out.Notifications = out.Notifications[:maxBell]
	}
	return out
}

// SeeNotifications marks the login's notifications seen: the ids named,
// or every one when none is named. Another user's id is not found.
func (s *Service) SeeNotifications(login string, ids []string) (int, error) {
	d := s.store.Data()
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var put []model.Notification
	found := map[string]bool{}
	for _, n := range d.CRM.Notifications {
		if n.Login != login || (len(ids) > 0 && !want[n.ID]) {
			continue
		}
		found[n.ID] = true
		if n.SeenAt == "" {
			n.SeenAt = s.stamp()
			put = append(put, n)
		}
	}
	for _, id := range ids {
		if !found[id] {
			return 0, NotFound("notification", id)
		}
	}
	if len(put) == 0 {
		return 0, nil
	}
	return len(put), s.store.Apply(login, fmt.Sprintf("seen %s", countOf(len(put), "notification", "notifications")),
		store.Change{CRM: store.CRMChange{Notifications: put}})
}

// SetCRMSettings sets the CRM's system mail: the service mailbox (one of
// the connected mailboxes, or "" for none) and whether reminders are
// mailed (which needs the mailbox).
func (s *Service) SetCRMSettings(actor string, in model.CRMSettings) (model.Settings, error) {
	d := s.store.Data()
	in.ServiceMailbox = strings.TrimSpace(in.ServiceMailbox)
	if in.ServiceMailbox != "" {
		if _, err := s.mailbox(d, in.ServiceMailbox); err != nil {
			return model.Settings{}, err
		}
	}
	if in.RemindByMail && in.ServiceMailbox == "" {
		return model.Settings{}, invalid("mailing reminders needs a service mailbox")
	}
	if in.FormRepeatHours < -1 || in.FormRepeatHours > 24*30 {
		return model.Settings{}, invalid("the repeat window is 0 to 720 hours, or -1 to treat every submission as new")
	}
	st := d.Settings
	st.CRM = in
	return st, s.store.Apply(actor, "edit the CRM's mail settings", store.Change{Settings: &st})
}

// mailDay writes a day of a reminder for people: "Friday, 18 December
// 2026". A value that is not a day is kept as it is.
func (s *Service) mailDay(day string) string {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(day))
	if err != nil {
		return strings.TrimSpace(day)
	}
	return t.Format("Monday, 2 January 2006")
}

// mailTime writes a time of day of a reminder with its zone: "09:00
// Prague time", "09:00 UTC".
func (s *Service) mailTime(hhmm string) string {
	return strings.TrimSpace(hhmm) + " " + s.zoneWords()
}

// zoneWords names the zone times are read in: the city of its IANA name
// ("Prague time"), "UTC", or for the server's unnamed system zone its
// abbreviation.
func (s *Service) zoneWords() string {
	loc := s.Location
	if loc == nil || loc == time.Local || loc.String() == "Local" {
		abbr, _ := s.Now().In(time.Local).Zone()
		if abbr == "" {
			return "UTC"
		}
		return abbr
	}
	name := loc.String()
	if name == "UTC" || name == "Etc/UTC" || name == "Etc/GMT" || name == "GMT" {
		return "UTC"
	}
	city := name[strings.LastIndex(name, "/")+1:]
	return strings.ReplaceAll(city, "_", " ") + " time"
}

// mailMoment writes a moment for people in the zone times are read in:
// "Friday, 18 December 2026 at 09:00 Prague time".
func (s *Service) mailMoment(t time.Time) string {
	loc := s.Location
	if loc == nil {
		loc = time.Local
	}
	t = t.In(loc)
	return t.Format("Monday, 2 January 2006") + " at " + s.mailTime(t.Format("15:04"))
}

// UserSeats lists the logins who can work on the data (access.Policy.Seats).
func (s *Service) UserSeats() []string {
	p, err := s.store.Policy()
	if err != nil {
		return []string{}
	}
	return p.Seats()
}

// UserNames maps each login to the display name the access policy gives
// it, for the logins that have one.
func (s *Service) UserNames() map[string]string {
	p, err := s.store.Policy()
	if err != nil {
		return map[string]string{}
	}
	return p.DisplayNames()
}
