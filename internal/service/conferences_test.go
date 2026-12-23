package service_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func newConference(t *testing.T, w *cfpWorld) service.ConferenceView {
	t.Helper()
	s := salestest.Str
	form := w.form
	form.Reviewers = []string{"rev", "anna"}
	w.form = salestest.Must[service.FormView](t)(w.f.Svc.UpdateForm("tim", form.ID, form)).Form
	return salestest.Must[service.ConferenceView](t)(w.f.Svc.CreateConference(w.tim, service.ConferenceInput{Name: s("Cozy Summit 2027"), Starts: s("2027-05-20"),
		Ends: s("2027-05-21"), TimeZone: s("Europe/Prague"), Place: s("Prague; hall A"), URL: s("https://aenix.io/con"), Notes: s("budget: secret"), FormIDs: sp("cfp")}))
}

// speakerTraces are what tells who the speakers of newCFP are.
var speakerTraces = []string{"Ann", "Berg", "acme", "Acme", "Bob", "Ito", "gmail", "Lin", "Wu", "beta.io", "Cy ", "Dahl", "cyco"}

func traces(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range speakerTraces {
		if strings.Contains(string(raw), s) {
			return s + " in " + string(raw)
		}
	}
	return ""
}

func TestConferenceRecord(t *testing.T) {
	w := newCFP(t)
	f := w.f
	s := salestest.Str
	c := newConference(t, w)
	if c.Slug != "cozy-summit-2027" || c.Status != model.ConferencePlanned || c.Talks != 3 || len(c.Calls) != 1 || c.Calls[0].FormID != w.form.ID {
		t.Fatalf("created: %+v", c)
	}
	if got := f.Svc.Conferences(w.tim); len(got) != 1 || got[0].ID != c.ID {
		t.Fatalf("listed: %+v", got)
	}
	for _, bad := range []service.ConferenceInput{{Name: s("")}, {Starts: s("soon")}, {Ends: s("2027-05-01")}, {TimeZone: s("Mars/Base")}, {URL: s("aenix")}, {Status: s("maybe")}} {
		_, err := f.Svc.UpdateConference(w.tim, c.ID, bad)
		code(t, err, "invalidConference")
	}
	_, err := f.Svc.UpdateConference(w.tim, c.ID, service.ConferenceInput{FormIDs: sp("nope")})
	code(t, err, "formNotFound")
	_, err = f.Svc.CreateConference(w.tim, service.ConferenceInput{Name: s("Cozy Summit 2027")})
	code(t, err, "slugTaken")
	_, err = f.Svc.CreateConference(w.tim, service.ConferenceInput{Name: s("Other"), FormIDs: sp("cfp")})
	code(t, err, "formTaken")
	upd := salestest.Must[service.ConferenceView](t)(f.Svc.UpdateConference(w.tim, "cozy-summit-2027", service.ConferenceInput{Status: s("announced")}))
	if upd.Status != model.ConferenceAnnounced || upd.Place != "Prague; hall A" || len(upd.Calls) != 1 {
		t.Fatalf("a field left out stays: %+v", upd)
	}
	// It survives a reload from the repository.
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := salestest.OpenAt(t, f.Remote).Data(); len(d.CRM.Conferences) != 1 || d.CRM.Conferences[0].Name != "Cozy Summit 2027" {
		t.Fatalf("reloaded: %+v", d.CRM.Conferences)
	}
	if err := f.Svc.DeleteConference("tim", c.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.Svc.Conferences(w.tim)) != 0 || len(f.Store.Data().CRM.Submissions) != 3 {
		t.Fatal("deleted, the talks stay")
	}
}

// TestConferenceStaysBlind: while the review is open nobody reads a
// speaker's identity in any view of a conference, admins included; once it
// is closed only the admins do; a reviewer by role reaches the conferences
// whose forms name them, and of those neither the speakers nor the notes.
func TestConferenceStaysBlind(t *testing.T) {
	w := newCFP(t)
	f := w.f
	c := newConference(t, w)
	rev := service.Visitor{Login: "rev", Reviewer: true}
	if v := salestest.Must[service.ConferenceView](t)(f.Svc.Conference(rev, c.ID)); v.Notes != "" || v.CreatedBy != "" || len(v.Calls) != 1 ||
		len(v.Calls[0].Reviewers) != 1 || v.Calls[0].Mine == nil || v.Calls[0].Mine.Left != 3 {
		t.Fatalf("the reviewer's own part: %+v", v)
	}
	outsider := service.Visitor{Login: "someone", Reviewer: true}
	if len(f.Svc.Conferences(outsider)) != 0 {
		t.Fatal("not named, not shown")
	}
	_, err := f.Svc.Conference(outsider, c.ID)
	code(t, err, "conferenceNotFound")
	_, err = f.Svc.Submissions(outsider, service.SubmissionFilter{Conference: c.ID})
	code(t, err, "conferenceNotFound")

	views := func(v service.Visitor) []any {
		t.Helper()
		out := []any{f.Svc.Conferences(v), salestest.Must[service.ConferenceView](t)(f.Svc.Conference(v, c.ID)),
			salestest.Must[service.ConferenceSpeakers](t)(f.Svc.ConferenceSpeakers(v, c.ID)),
			salestest.Must[service.ScheduleView](t)(f.Svc.ConferenceSchedule(v, c.ID)),
			salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(v, service.SubmissionFilter{Conference: c.ID}))}
		ics, _, err := f.Svc.ScheduleCalendar(v, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		return append(out, string(ics))
	}
	blind := func(v service.Visitor) {
		t.Helper()
		for i, x := range views(v) {
			if s := traces(t, x); s != "" {
				t.Fatalf("view %d shows %s to %s", i, s, v.Login)
			}
		}
	}
	for _, v := range []service.Visitor{w.tim, w.kv, rev} {
		blind(v)
	}
	if sp := salestest.Must[service.ConferenceSpeakers](t)(f.Svc.ConferenceSpeakers(w.tim, c.ID)); sp.Hidden != 3 || len(sp.Speakers) != 0 {
		t.Fatalf("counted, not named: %+v", sp)
	}

	// Closed, accepted and placed: the admin reads the speakers, an editor
	// and a reviewer do not.
	salestest.Must[service.FormView](t)(f.Svc.CloseReview("tim", "cfp", true))
	salestest.Must[service.SubmissionView](t)(f.Svc.SetDecision(w.tim, w.ann.ID, "accepted"))
	salestest.Must[service.SubmissionView](t)(f.Svc.SetDecision(w.tim, w.bob.ID, "accepted"))
	salestest.Must[service.ScheduleView](t)(f.Svc.SetSchedule(w.tim, c.ID, model.ConferenceSchedule{Tracks: []model.ScheduleTrack{{ID: "a", Name: "Main"}},
		Slots: []model.ScheduleSlot{{ID: "1", TrackID: "a", Day: "2027-05-20", Start: "10:00", Minutes: 30, SubmissionID: w.ann.ID}}}))
	blind(w.kv)
	blind(rev)
	sp := salestest.Must[service.ConferenceSpeakers](t)(f.Svc.ConferenceSpeakers(w.tim, c.ID))
	if len(sp.Speakers) != 4 || sp.Speakers[0].Name != "Ann Berg" || sp.Speakers[0].Company != "Acme" || sp.Speakers[0].Talks[0].Decision != model.DecisionAccept {
		t.Fatalf("one row a speaker: %+v", sp)
	}
	if v := salestest.Must[service.ScheduleView](t)(f.Svc.ConferenceSchedule(w.tim, c.ID)); v.Sessions[0].Title != "Etcd at scale" || v.Sessions[0].Speakers[0] != "Ann Berg" {
		t.Fatalf("the admin's schedule: %+v", v)
	}
	// Reopened: blind again, although a talk is placed.
	salestest.Must[service.FormView](t)(f.Svc.CloseReview("tim", "cfp", false))
	blind(w.tim)
	_, err = f.Svc.DecisionMails("cfp")
	code(t, err, "reviewOpen")
}

func TestConferenceProgress(t *testing.T) {
	w := newCFP(t)
	f := w.f
	c := newConference(t, w)
	salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(vis("anna"), w.bob.ID, service.ReviewInput{Score: 4}))
	salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(vis("anna"), w.cy.ID, service.ReviewInput{Abstain: true}))
	// petr works where Bob's co-speaker does: that talk is not his to score.
	salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(w.petr, w.ann.ID, service.ReviewInput{Score: 2}))
	got := map[string]service.ReviewerProgress{}
	for _, p := range salestest.Must[service.ConferenceView](t)(f.Svc.Conference(w.tim, c.ID)).Calls[0].Reviewers {
		got[p.Login] = p
	}
	if len(got) != 3 || got["anna"].Scored != 1 || got["anna"].Abstained != 1 || got["anna"].Left != 1 || got["rev"].Left != 3 || got["petr@beta.io"].Left != 1 {
		t.Fatalf("progress: %+v", got)
	}
	if v := salestest.Must[service.ConferenceView](t)(f.Svc.Conference(vis("anna"), c.ID)); v.Calls[0].Mine == nil || v.Calls[0].Mine.Left != 1 {
		t.Fatalf("what is left for me: %+v", v.Calls[0].Mine)
	}
}

func TestConferenceSchedule(t *testing.T) {
	w := newCFP(t)
	f := w.f
	c := newConference(t, w)
	salestest.Must[service.FormView](t)(f.Svc.CloseReview("tim", "cfp", true))
	slot := func(id, track, start, sub string) model.ScheduleSlot {
		return model.ScheduleSlot{ID: id, TrackID: track, Day: "2027-05-20", Start: start, Minutes: 30, SubmissionID: sub}
	}
	tracks := []model.ScheduleTrack{{ID: "a", Name: "Main"}, {ID: "b", Name: "Workshops"}}
	_, err := f.Svc.SetSchedule(w.tim, c.ID, model.ConferenceSchedule{Tracks: tracks, Slots: []model.ScheduleSlot{slot("1", "a", "10:00", w.ann.ID)}})
	code(t, err, "notAccepted")
	// Ann gives both talks.
	d := f.Store.Data()
	for _, x := range d.CRM.Submissions {
		if x.ID == w.bob.ID {
			x.PersonID = w.ann.PersonID
			setSubmission(t, f, x)
		}
	}
	for _, id := range []string{w.ann.ID, w.bob.ID} {
		salestest.Must[service.SubmissionView](t)(f.Svc.SetDecision(w.tim, id, "accepted"))
	}
	lunch := model.ScheduleSlot{ID: "3", Day: "2027-05-20", Start: "10:20", Minutes: 60, Title: "Lunch, all"}
	in := model.ConferenceSchedule{Tracks: tracks, Slots: []model.ScheduleSlot{slot("2", "b", "10:15", w.bob.ID), slot("1", "a", "10:00", w.ann.ID), lunch}}
	v := salestest.Must[service.ScheduleView](t)(f.Svc.SetSchedule(w.tim, c.ID, in))
	if len(v.Sessions) != 3 || v.Sessions[0].ID != "1" || v.Sessions[0].StartsAt != "2027-05-20T10:00:00+02:00" || v.Sessions[0].End != "10:30" || v.TimeZone != "Europe/Prague" {
		t.Fatalf("in order, in the conference's zone: %+v", v)
	}
	speaker, track := 0, 0
	for _, x := range v.Clashes {
		if x.Kind == "speaker" && x.Speaker == "Ann Berg" {
			speaker++
		}
		if x.Kind == "track" {
			track++
		}
	}
	if speaker != 1 || track != 2 {
		t.Fatalf("one speaker in two slots, lunch over both tracks: %+v", v.Clashes)
	}
	// An edit made on an older schedule is refused.
	_, err = f.Svc.SetSchedule(w.tim, c.ID, in)
	code(t, err, "scheduleChanged")
	in.UpdatedAt = v.UpdatedAt
	bad := in
	bad.Slots = []model.ScheduleSlot{slot("1", "zz", "10:00", w.ann.ID)}
	_, err = f.Svc.SetSchedule(w.tim, c.ID, bad)
	code(t, err, "invalidSchedule")
	bad.Slots = []model.ScheduleSlot{{ID: "1", Day: "2027-06-20", Start: "10:00", Minutes: 30, Title: "Late"}}
	_, err = f.Svc.SetSchedule(w.tim, c.ID, bad)
	code(t, err, "invalidSchedule")

	raw, name, err := f.Svc.ScheduleCalendar(w.tim, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	ics := strings.ReplaceAll(string(raw), "\r\n ", "")
	for _, want := range []string{"BEGIN:VCALENDAR\r\n", "DTSTART:20270520T080000Z", "SUMMARY:Etcd at scale (Ann Berg)", `SUMMARY:Lunch\, all`, `LOCATION:Main\, Prague\; hall A`} {
		if !strings.Contains(ics, want) {
			t.Fatalf("the calendar lacks %q:\n%s", want, ics)
		}
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 75 {
			t.Fatalf("a line is not folded: %q", line)
		}
	}
	if name != "cozy-summit-2027.ics" {
		t.Fatal(name)
	}

	// Confirmations, and a talk that loses its place.
	_, err = f.Svc.SetConfirmation(w.tim, w.cy.ID, "confirmed")
	code(t, err, "notAccepted")
	if x := salestest.Must[service.SubmissionView](t)(f.Svc.SetConfirmation(w.tim, w.ann.ID, "confirmed")); x.Confirmation != model.ConfirmationYes {
		t.Fatalf("confirmed: %+v", x)
	}
	if cv := salestest.Must[service.ConferenceView](t)(f.Svc.Conference(w.tim, c.ID)); cv.Confirmed != 1 || cv.Accepted != 2 {
		t.Fatalf("counted: %+v", cv)
	}
	if x := salestest.Must[service.SubmissionView](t)(f.Svc.SetDecision(w.tim, w.ann.ID, "rejected")); x.Confirmation != "" {
		t.Fatalf("a confirmation goes with the acceptance: %+v", x)
	}
	if v := salestest.Must[service.ScheduleView](t)(f.Svc.ConferenceSchedule(w.tim, c.ID)); v.Sessions[0].Problem == "" {
		t.Fatalf("the placed talk is no longer accepted: %+v", v.Sessions[0])
	}
}

func setSubmission(t *testing.T, f *salestest.Fixture, x model.Submission) {
	t.Helper()
	if err := f.Store.Apply("tim", "edit", store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}}); err != nil {
		t.Fatal(err)
	}
}
