package service_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// remindWorld is a CRM with the fake connectors, a service mailbox and a
// clock the test moves; tim's address comes from the access policy.
func remindWorld(t *testing.T) (*salestest.Fixture, *time.Time, model.Mailbox) {
	t.Helper()
	f := salestest.New(t)
	now := salestest.Today // 10:00 UTC
	f.Svc.Now = func() time.Time { return now }
	f.V3(t)
	u, _ := f.Svc.ConnectMailbox("ops", "crm@aenix.io", "http://x/cb")
	q, _ := url.Parse(u)
	mb, err := f.Svc.FinishMailbox(context.Background(), "ops", q.Query().Get("state"), q.Query().Get("code"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Svc.SetAccessPolicy("tim", access.Policy{Users: map[string]access.User{"tim": {Emails: []string{"timur@aenix.io"}}},
		Admins: []string{"tim"}}); err != nil {
		t.Fatal(err)
	}
	return f, &now, mb
}

func TestCRMSettings(t *testing.T) {
	f, _, mb := remindWorld(t)
	if _, err := f.Svc.SetCRMSettings("tim", model.CRMSettings{ServiceMailbox: "nope"}); err == nil {
		t.Fatal("an unknown mailbox")
	}
	if _, err := f.Svc.SetCRMSettings("tim", model.CRMSettings{RemindByMail: true}); err == nil {
		t.Fatal("mailing reminders needs a mailbox")
	}
	st, err := f.Svc.SetCRMSettings("tim", model.CRMSettings{RemindByMail: true, ServiceMailbox: mb.ID})
	if err != nil || !st.CRM.RemindByMail || f.Store.Data().Settings.CRM.ServiceMailbox != mb.ID {
		t.Fatalf("%+v %v", st.CRM, err)
	}
}

func TestRemindersLoop(t *testing.T) {
	ctx := context.Background()
	f, now, mb := remindWorld(t)
	hub := f.Svc.V3.FakeHub
	p := pipeline(t, f)
	co, anna := acme(t, f)
	s := salestest.Str
	// Due today at 11:00: the reminder goes off at 09:00, already past.
	call := salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Kind: s("call"), Subject: s("Discovery"),
		Due: s("2026-12-01"), DueTime: s("11:00"), CompanyID: &co.ID, PersonIDs: sp(anna.ID), Note: s("Ask about the fleet")}))
	// Tomorrow: not yet.
	later := salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: s("Send the proposal"), Due: s("2026-12-02")}))
	// Imported long ago and never reminded: marked, not notified.
	old := salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: s("Old task"), Due: s("2026-10-01")}))
	// A deal whose next step is today, and one whose next step is next week.
	deal := salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: s("Acme"), CompanyID: &co.ID, PipelineID: p.ID,
		NextStep: s("Call the CTO"), NextStepAt: s("2026-12-01")}))
	salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: s("Acme 2"), CompanyID: &co.ID, PipelineID: p.ID,
		NextStep: s("Later"), NextStepAt: s("2026-12-08")}))

	// Mail off: the bell only.
	res, err := f.Svc.RemindTick(ctx)
	if err != nil || res.Reminded != 1 || res.NextSteps != 1 || res.Stale != 1 || res.Mailed != 0 {
		t.Fatalf("first tick: %+v %v", res, err)
	}
	bell := f.Svc.Notifications("tim", false)
	if bell.Unseen != 3 {
		t.Fatalf("the bell: %+v", bell)
	}
	kinds := map[model.NotificationKind]model.Notification{}
	var summary model.Notification
	for _, n := range bell.Notifications {
		if n.ActivityID == "" && n.DealID == "" {
			summary = n
			continue
		}
		kinds[n.Kind] = n
	}
	// The reminder two months late is not dropped without a word: one
	// summary lists what came due during the downtime.
	if summary.Subject != "1 overdue reminder was not shown on time" || !strings.Contains(summary.Body, "Task: Old task (due 2026-10-01 09:00)") {
		t.Fatalf("the summary of missed reminders: %+v", summary)
	}
	if n := kinds[model.NotifyReminder]; n.ActivityID != call.ID || n.Subject != "Call: Discovery" || n.Mail ||
		!strings.Contains(n.Body, "due Tuesday, 1 December 2026 at 11:00 UTC.") || !strings.Contains(n.Body, "Company: Acme") || !strings.Contains(n.Body, "People: Anna") {
		t.Fatalf("the activity's reminder: %+v", n)
	}
	if n := kinds[model.NotifyNextStep]; n.DealID != deal.ID || n.Subject != "Call the CTO — Acme" || !strings.HasPrefix(n.Body, "Call the CTO of the deal “Acme” is due ") || strings.Contains(n.Body, `\"`) {
		t.Fatalf("the next step's reminder: %+v", n)
	}
	d := f.Store.Data()
	for _, a := range d.CRM.Activities {
		switch a.ID {
		case call.ID, old.ID:
			if a.RemindedAt == "" {
				t.Fatalf("%s is marked reminded", a.Subject)
			}
		case later.ID:
			if a.RemindedAt != "" {
				t.Fatal("tomorrow's task waits")
			}
		}
	}
	if res, _ := f.Svc.RemindTick(ctx); res != (service.RemindResult{}) {
		t.Fatalf("nothing twice: %+v", res)
	}

	// Mail on; the next morning tomorrow's task goes off and is mailed.
	if _, err := f.Svc.SetCRMSettings("tim", model.CRMSettings{RemindByMail: true, ServiceMailbox: mb.ID}); err != nil {
		t.Fatal(err)
	}
	*now = time.Date(2026, 12, 2, 8, 59, 0, 0, time.UTC)
	if res, _ := f.Svc.RemindTick(ctx); res.Reminded != 0 {
		t.Fatalf("not before 09:00: %+v", res)
	}
	*now = time.Date(2026, 12, 2, 9, 0, 30, 0, time.UTC)
	res, err = f.Svc.RemindTick(ctx)
	if err != nil || res.Reminded != 1 || res.Mailed != 1 {
		t.Fatalf("09:00: %+v %v", res, err)
	}
	if len(hub.Sent) != 1 || hub.Sent[0].From != "crm@aenix.io" || hub.Sent[0].To != "timur@aenix.io" ||
		hub.Sent[0].Subject != "[aemarket] Task: Send the proposal" {
		t.Fatalf("one mail from the service mailbox to the owner's address: %+v", hub.Sent)
	}

	// A new next step day reminds again; a moved reminder too.
	salestest.Must[model.DealView](t)(f.Svc.UpdateDeal("tim", deal.ID, service.DealInput{NextStepAt: s("2026-12-02")}))
	salestest.Must[model.Activity](t)(f.Svc.UpdateActivity("tim", call.ID, service.ActivityInput{RemindAt: s("2026-12-02T09:00:00Z")}))
	if res, _ := f.Svc.RemindTick(ctx); res.NextSteps != 1 || res.Reminded != 1 || res.Mailed != 2 {
		t.Fatalf("a new day reminds again: %+v", res)
	}

	// The bell: seeing one, then the rest; another user's id is not found.
	bell = f.Svc.Notifications("tim", false)
	if n, err := f.Svc.SeeNotifications("tim", []string{bell.Notifications[0].ID}); err != nil || n != 1 {
		t.Fatalf("see one: %d %v", n, err)
	}
	if _, err := f.Svc.SeeNotifications("kvaps", []string{bell.Notifications[1].ID}); err == nil {
		t.Fatal("another user's notification")
	}
	if n, _ := f.Svc.SeeNotifications("tim", nil); n != len(bell.Notifications)-1 || f.Svc.Notifications("tim", false).Unseen != 0 {
		t.Fatalf("see all: %d", n)
	}
	if all := f.Svc.Notifications("tim", true); len(all.Notifications) != 6 {
		t.Fatalf("all of them: %d", len(all.Notifications))
	}

	// Idempotent across a restart: a fresh clone reminds nothing again.
	if err := f.Store.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	st2 := salestest.OpenAt(t, f.Remote)
	svc2 := salestest.NewService(st2, nil)
	svc2.Now = f.Svc.Now
	svc2.V3 = f.Svc.V3
	if res, err := svc2.RemindTick(ctx); err != nil || res != (service.RemindResult{}) {
		t.Fatalf("after a restart: %+v %v", res, err)
	}
	if len(hub.Sent) != 3 {
		t.Fatalf("no mail twice: %d", len(hub.Sent))
	}
}

func TestReminderMailFailures(t *testing.T) {
	ctx := context.Background()
	f, now, mb := remindWorld(t)
	hub := f.Svc.V3.FakeHub
	s := salestest.Str
	if _, err := f.Svc.SetCRMSettings("tim", model.CRMSettings{RemindByMail: true, ServiceMailbox: mb.ID}); err != nil {
		t.Fatal(err)
	}
	// kvaps has no address anywhere: the bell still rings, the mail is given up.
	salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: s("For kvaps"), Due: s("2026-12-01"), Owner: s("kvaps")}))
	res, err := f.Svc.RemindTick(ctx)
	if err != nil || res.Reminded != 1 || res.MailFailed != 1 || len(hub.Sent) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	n := f.Svc.Notifications("kvaps", false).Notifications[0]
	if n.Mail || !strings.Contains(n.MailError, "no address for kvaps") {
		t.Fatalf("%+v", n)
	}
	// The mailbox goes away: pending mail is dropped with the reason, not retried forever.
	salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: s("Mine"), Due: s("2026-12-02")}))
	if err := f.Svc.RemoveMailbox(ctx, "ops", mb.ID); err != nil {
		t.Fatal(err)
	}
	*now = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if res, _ := f.Svc.RemindTick(ctx); res.Reminded != 1 || res.MailFailed != 1 {
		t.Fatalf("%+v", res)
	}
	n = f.Svc.Notifications("tim", false).Notifications[0]
	if n.Mail || !strings.Contains(n.MailError, "not connected") {
		t.Fatalf("%+v", n)
	}
	if res, _ := f.Svc.RemindTick(ctx); res.MailFailed != 0 {
		t.Fatalf("given up once: %+v", res)
	}
}

func TestRunRemindersStops(t *testing.T) {
	f, _, _ := remindWorld(t)
	s := salestest.Str
	salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: s("Now"), Due: s("2026-12-01")}))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.Svc.RunReminders(ctx, time.Hour)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for f.Svc.Notifications("tim", false).Unseen == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the loop runs at once")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

// Reminder mail writes days and times for people, with the zone.
func TestReminderWordsDaysTimesAndZones(t *testing.T) {
	f := salestest.New(t)
	prague, err := time.LoadLocation("Europe/Prague")
	if err != nil {
		t.Skip("no zone database")
	}
	for _, c := range []struct {
		loc  *time.Location
		want string
	}{
		{time.UTC, "Friday, 18 December 2026 at 09:00 UTC"},
		{prague, "Friday, 18 December 2026 at 09:00 Prague time"},
	} {
		f.Svc.Location = c.loc
		if got := service.MailMomentForTest(f.Svc, time.Date(2026, 12, 18, 9, 0, 0, 0, c.loc)); got != c.want {
			t.Errorf("%s: %q, want %q", c.loc, got, c.want)
		}
	}
	if ny, err := time.LoadLocation("America/New_York"); err == nil {
		f.Svc.Location = ny
		if got := service.MailMomentForTest(f.Svc, time.Date(2026, 12, 18, 9, 0, 0, 0, ny)); got != "Friday, 18 December 2026 at 09:00 New York time" {
			t.Errorf("New York: %q", got)
		}
	}
}

// A notification whose mail was handed to the mailbox when the server
// stopped (marked sending, never marked mailed) is not mailed again after
// the restart; it says why.
func TestReminderMailInterrupted(t *testing.T) {
	ctx := context.Background()
	f, now, mb := remindWorld(t)
	hub := f.Svc.V3.FakeHub
	if _, err := f.Svc.SetCRMSettings("tim", model.CRMSettings{RemindByMail: true, ServiceMailbox: mb.ID}); err != nil {
		t.Fatal(err)
	}
	stamp := now.UTC().Format(time.RFC3339)
	n := model.Notification{ID: "01M8RGR080AAAAAAAAAAAAAAAA", Login: "tim", Kind: model.NotifyReminder, At: stamp, Subject: "Call",
		Mail: true, MailSendingAt: stamp}
	if err := f.Store.Apply("t", "an interrupted mail", store.Change{CRM: store.CRMChange{Notifications: []model.Notification{n}}}); err != nil {
		t.Fatal(err)
	}
	res, err := f.Svc.RemindTick(ctx)
	if err != nil || res.Mailed != 0 || res.MailFailed != 1 || len(hub.Sent) != 0 {
		t.Fatalf("%+v %v, sent %d", res, err, len(hub.Sent))
	}
	got := f.Svc.Notifications("tim", false).Notifications[0]
	if got.Mail || got.MailedAt != "" || !strings.Contains(got.MailError, "may have gone") {
		t.Fatalf("%+v", got)
	}
	if res, _ := f.Svc.RemindTick(ctx); res != (service.RemindResult{}) || len(hub.Sent) != 0 {
		t.Fatalf("settled once: %+v", res)
	}
	// A normal one is marked sending, then mailed: both stamps stay.
	salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: salestest.Str("Mine"), Due: salestest.Str("2026-12-01")}))
	if res, _ := f.Svc.RemindTick(ctx); res.Mailed != 1 || len(hub.Sent) != 1 {
		t.Fatalf("%+v", res)
	}
	for _, x := range f.Store.Data().CRM.Notifications {
		if x.Subject == "Task: Mine" && (x.MailSendingAt == "" || x.MailedAt == "") {
			t.Fatalf("%+v", x)
		}
	}
}
