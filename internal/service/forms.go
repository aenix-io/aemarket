package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The form engine's side in the service: the forms.Backend the public
// endpoints run over (a submission becomes a person, a company, a lead or
// deal, an engaged touch and the notifications, in one commit), the forms'
// administration, the submissions and the program committee's reviews.
// Design: docs/design/crm.md, "Forms and submissions" and "Forms:
// embedding".

var _ forms.Backend = (*Service)(nil)

// FormBySlug finds a form by its slug, active or not.
func (s *Service) FormBySlug(slug string) (model.Form, bool) {
	for _, f := range s.store.Data().CRM.Forms {
		if f.Slug == slug {
			return f, true
		}
	}
	return model.Form{}, false
}

// Submit stores a submission. The guard's signals (a filled honeypot, a
// form sent faster than a person fills it in) and the answers' own (a
// disposable address) give it a spam score (sales.ScreenVerdict): spam is
// stored with status spam and creates nothing; a doubtful one is held for
// review, creates nothing yet and tells the form's notify logins that it
// waits. A normal one is processed (processSubmission) in one commit: the
// person and the company it names are found or created, the lead or deal
// of the form's target opened (or, for a repeat within the window, the
// earlier one gets a note), the engaged touch logged, the notifications
// written. A form with a deadline ahead gives every submission a private
// edit link (EditToken on the returned submission). The notifications are
// mailed from the service mailbox by the reminders loop, which this kicks.
//
// When the store cannot write (a full volume, a broken clone), the
// submission goes to a durable queue on the data volume instead and the
// visitor sees the usual thank-you; the queue is applied when writing
// works again (forms_queue.go).
func (s *Service) Submit(_ context.Context, f model.Form, answers map[string]any, meta forms.SubmissionMeta) (model.Submission, error) {
	if meta.At.IsZero() {
		meta.At = s.Now()
	}
	sub, err := s.submit(f, answers, meta, "", "")
	var we writeFailed
	if errors.As(err, &we) && s.StateDir != "" {
		if qerr := s.queueSubmission(f, answers, meta, sub.ID, sub.EditKey, we.err); qerr != nil {
			slog.Error("forms: a submission could neither be stored nor queued", "form", f.Slug, "err", err, "queue_err", qerr)
			return sub, err
		}
		return sub, nil
	}
	return sub, err
}

// writeFailed is a store write that failed, as opposed to a submission
// the rules refused.
type writeFailed struct{ err error }

func (e writeFailed) Error() string { return e.err.Error() }
func (e writeFailed) Unwrap() error { return e.err }

// submit stores a submission under id (a new one when empty), screened
// and processed by the rules above; editKey is the hash of an edit link
// already given out (a queued submission's), empty to make a new one. A
// store that cannot write is a writeFailed error, with the submission as
// it would have been stored (its EditKey and EditToken included).
func (s *Service) submit(f model.Form, answers map[string]any, meta forms.SubmissionMeta, id, editKey string) (model.Submission, error) {
	now := meta.At
	if now.IsZero() {
		now = s.Now()
	}
	if answers == nil {
		answers = map[string]any{}
	}
	if id == "" {
		id = newID(now)
	}
	sub := model.Submission{ID: id, FormID: f.ID, At: now.UTC().Format(time.RFC3339), Answers: answers, UTM: meta.UTM,
		Page: meta.Page, Referrer: meta.Referrer, Origin: meta.Origin, Note: meta.Note,
		Status: model.SubmissionNew}
	signals := append([]string(nil), meta.Signals...)
	if meta.Spam && meta.SpamReason != "" && len(signals) == 0 {
		signals = append(signals, meta.SpamReason)
	}
	signals = append(signals, model.AnswerSignals(f, answers)...)
	verdict := model.ScreenVerdict(signals)
	if meta.Spam {
		verdict = model.SubmissionSpam
	}
	sub.SpamReason = strings.Join(dedupe(signals), ", ")
	// The token itself is returned once and never kept, not even in the
	// store's cache or the queue: only its hash is. A queued submission
	// brings the hash it was given (editKey), so the link the visitor got
	// works once the queue is applied.
	token := ""
	if verdict != model.SubmissionSpam && model.FormEditable(f, now) {
		if editKey == "" {
			token = newToken()
			editKey = model.EditKey(token)
		}
		sub.EditKey = editKey
	}
	switch verdict {
	case model.SubmissionSpam:
		sub.Status = model.SubmissionSpam
		if err := s.store.Apply(model.FormBy, "form "+f.Slug+": spam", store.Change{CRM: store.CRMChange{Submissions: []model.Submission{sub}}}); err != nil {
			return sub, writeFailed{err}
		}
		return sub, nil
	case model.SubmissionHeld:
		sub.Status = model.SubmissionHeld
		ch := store.Change{CRM: store.CRMChange{Submissions: []model.Submission{sub}, Notifications: s.heldNotifications(s.store.Data(), f, sub, now)}}
		if err := s.store.Apply(model.FormBy, "form "+f.Slug+": held for review", ch); err != nil {
			sub.EditToken = token
			return sub, writeFailed{err}
		}
		s.kickNotifier()
		sub.EditToken = token
		return sub, nil
	}

	s.crm.submitMu.Lock()
	defer s.crm.submitMu.Unlock()
	ch, who, err := s.processSubmission(s.store.Data(), f, &sub, now)
	if err != nil {
		return sub, err
	}
	if err := s.store.Apply(model.FormBy, "form "+f.Slug+": submission from "+who, ch); err != nil {
		sub.EditToken = token
		return sub, writeFailed{err}
	}
	s.kickNotifier()
	s.confirmPending(f, ch)
	sub.EditToken = token
	return sub, nil
}

// confirmPending mails the double opt-in link to the people a processed
// submission left with a pending marketing consent. It runs after the
// commit, on every path that processes a submission (at once, from the
// queue, or when a held one is released), so a held submission sends no
// confirmation until an editor releases it.
func (s *Service) confirmPending(f model.Form, ch store.Change) {
	for _, p := range ch.People {
		if p.PendingConsent == nil || p.PendingConsent.ConfirmedAt != "" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := s.sendConsentConfirmation(ctx, f, p)
		cancel()
		if err != nil {
			slog.Warn("forms: the double opt-in confirmation was not mailed; the consent stays pending", "form", f.Slug, "err", err)
		}
	}
}

func dedupe(xs []string) []string {
	var out []string
	for _, x := range xs {
		if x != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// newToken is a random edit link token.
func newToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// processSubmission is what a submission creates, planned by
// sales.PlanSubmission: the change to write (with sub filled in: its
// records' ids, what it created and their fingerprints, AppliedAt and the
// submission itself), and the name of whom it is from. The custom field
// answers are merged into the records; an answer that is not yet an
// option of its select field adds the option.
func (s *Service) processSubmission(d model.Dataset, f model.Form, sub *model.Submission, now time.Time) (store.Change, string, error) {
	plan := model.PlanSubmission(f, sub.Answers, sub.UTM, d, now)
	plan.Link(newID(now), newID(now), sub.ID)
	ch := store.Change{}
	m := newFieldMerger(d)
	created := &model.SubmissionCreated{}
	who := ""
	if c := plan.Company; c != nil {
		fields := m.merge(model.EntityCompany, c.Fields, plan.CompanyFields)
		if plan.CompanyNew || plan.CompanyChanged || !sameFields(fields, c.Fields) {
			c.Fields = fields
			ch.Companies = append(ch.Companies, *c)
		}
		sub.CompanyID, who = c.ID, c.Name
		if plan.CompanyNew {
			created.Company, created.CompanyPrint = true, model.RecordPrint(*c)
		}
	}
	if p := plan.Person; p != nil {
		who = submissionPerson(f, sub, p, &plan, m, now, &ch, created)
	}
	var speakerIDs []string
	for i := range plan.CoSpeakers {
		cp := &plan.CoSpeakers[i]
		if cp.New {
			cp.Person.ID = newID(now)
			ch.People = append(ch.People, cp.Person)
			created.CoSpeakers = append(created.CoSpeakers, cp.Person.ID)
		}
		if !slices.Contains(speakerIDs, cp.Person.ID) {
			speakerIDs = append(speakerIDs, cp.Person.ID)
		}
	}
	withPeople := func() model.Dataset {
		dd := d
		dd.Companies = append(append([]model.Company(nil), d.Companies...), ch.Companies...)
		dd.People = append(append([]model.Person(nil), d.People...), ch.People...)
		return dd
	}
	if plan.Deal != nil {
		x := *plan.Deal
		x.ID = newID(now)
		x.UpdatedAt = x.CreatedAt
		x.Fields = m.merge(model.EntityDeal, nil, x.Fields)
		for _, id := range speakerIDs {
			if !slices.Contains(x.PersonIDs, id) {
				x.PersonIDs = append(x.PersonIDs, id)
			}
		}
		if err := fitFormDeal(withPeople(), &x); err != nil {
			return ch, who, err
		}
		ch.CRM.Deals = []model.Deal{x}
		sub.DealID = x.ID
		created.Deal, created.DealPrint = true, model.RecordPrint(x)
	}
	if r := plan.Repeat; r != nil {
		submissionRepeat(f, sub, r, plan.RepeatOf, speakerIDs, now, &ch, created)
	} else if body := model.NoteAnswers(f, sub.Answers); body != "" && (sub.DealID != "" || sub.PersonID != "" || sub.CompanyID != "") {
		// The answers that map to a note (Pipedrive filed "Brief context"
		// and the like as a note) go on the new lead or deal, else on the
		// person or the company.
		n := model.Note{ID: newID(now), Body: body, By: model.FormBy, At: sub.At, DealID: sub.DealID, CompanyID: sub.CompanyID}
		if sub.PersonID != "" {
			n.PersonIDs = []string{sub.PersonID}
		}
		ch.CRM.Notes = append(ch.CRM.Notes, n)
		created.NoteID = n.ID
	}
	if plan.Touch != nil {
		t := *plan.Touch
		t.ID = newID(now)
		if plan.Repeat != nil {
			t.Note += " (again)"
		}
		ch.Touches = []model.Touch{t}
		created.TouchID = t.ID
	}
	if fs, added := m.result(); len(added) > 0 {
		ch.CRM.Fields = &fs
		created.Options = added
	}
	sub.AppliedAt = now.UTC().Format(time.RFC3339)
	sub.MailPending = model.SendsMail(f) // sent by the reminders loop, which the caller wakes
	sub.Created = created
	ch.CRM.Submissions = []model.Submission{*sub}
	ch.CRM.Notifications = s.submissionNotifications(d, f, *sub, plan, now)
	if who == "" {
		who = "someone"
	}
	return ch, who, nil
}

// submissionPerson merges the submission into its person p (their fields
// and consent) and answers the person's name.
func submissionPerson(f model.Form, sub *model.Submission, p *model.Person, plan *model.SubmissionPlan, m *fieldMerger, now time.Time,
	ch *store.Change, created *model.SubmissionCreated) string {
	fields := m.merge(model.EntityPerson, p.Fields, plan.PersonFields)
	// A checked consent field records the person's consent; a
	// marketing consent given once is never withdrawn by a later form.
	given := model.ConsentFromSubmission(f, sub.Answers, now.UTC().Format(time.RFC3339), sub.Page)
	// On a double opt-in form the marketing part waits for the link
	// mailed to the person (confirmPending, after the commit); the
	// consent to be contacted counts now.
	given, pending := model.SplitForDoubleOptIn(f, given)
	if pending != nil && p.MarketingConsent() {
		pending = nil
	}
	consent := model.MergeConsent(p.Consent, given)
	consentChanged := consent != p.Consent || pending != nil
	if plan.PersonNew || plan.PersonChanged || consentChanged || !sameFields(fields, p.Fields) {
		p.Fields, p.Consent = fields, consent
		if pending != nil {
			p.PendingConsent = pending
		}
		ch.People = append(ch.People, *p)
	}
	sub.PersonID = p.ID
	if plan.PersonNew {
		created.Person, created.PersonPrint = true, model.RecordPrint(*p)
	}
	return p.Name
}

// submissionRepeat files a repeated submission under the deal r it
// repeats: a note, and the co-speakers added to the deal.
func submissionRepeat(f model.Form, sub *model.Submission, r *model.Deal, repeatOf string, speakerIDs []string, now time.Time,
	ch *store.Change, created *model.SubmissionCreated) {
	sub.DealID, sub.RepeatOf = r.ID, repeatOf
	n := model.Note{ID: newID(now), Body: repeatNote(f, *sub), By: model.FormBy, At: sub.At, DealID: r.ID, CompanyID: r.CompanyID}
	if sub.PersonID != "" {
		n.PersonIDs = []string{sub.PersonID}
	}
	ch.CRM.Notes = []model.Note{n}
	created.NoteID = n.ID
	added := false
	for _, id := range speakerIDs {
		if !slices.Contains(r.PersonIDs, id) {
			r.PersonIDs = append(r.PersonIDs, id)
			added = true
		}
	}
	if added {
		r.UpdatedAt = sub.At
		ch.CRM.Deals = append(ch.CRM.Deals, *r)
	}
}

// repeatNote is the note a repeat submission leaves on the deal it joins.
func repeatNote(f model.Form, sub model.Submission) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Sent the form “%s” again.\n\n", f.Title)
	for _, ff := range f.Fields {
		v, ok := sub.Answers[ff.Key]
		if !ok || ff.Type == model.FieldHidden {
			continue
		}
		label := ff.Label
		if label == "" {
			label = ff.Key
		}
		fmt.Fprintf(&b, "%s: %s\n", label, answerText(v))
	}
	return strings.TrimSpace(b.String())
}

// fitFormDeal checks a deal a form opens and, when the form's target no
// longer fits the configuration (a pipeline or stage removed since, a
// source or deal type taken off the lists), keeps the deal rather than
// losing the lead: the values not in the lists are dropped, and a deal
// whose place is gone becomes a lead.
func fitFormDeal(d model.Dataset, x *model.Deal) error {
	if checkDeal(d, x) == nil {
		return nil
	}
	lists := d.CRM.Config.Lists
	if x.Source != "" && !slices.Contains(lists.Sources, x.Source) {
		x.Source = ""
	}
	if x.DealType != "" && !slices.Contains(lists.DealTypes, x.DealType) {
		x.DealType = ""
	}
	if checkDeal(d, x) == nil {
		return nil
	}
	x.Status, x.PipelineID, x.StageID, x.StageHistory = model.DealLead, "", "", nil
	return checkDeal(d, x)
}

// fieldMerger merges the custom field values of submissions into records,
// over a copy of the field definitions to which it adds the options the
// answers bring.
type fieldMerger struct {
	d      model.Dataset
	fields []model.FieldDef
	added  []string
}

func newFieldMerger(d model.Dataset) *fieldMerger {
	return &fieldMerger{d: d, fields: append([]model.FieldDef(nil), d.CRM.Config.Fields...)}
}

// result is the field definitions with the added options, and those
// options as "entity.key: value".
func (m *fieldMerger) result() ([]model.FieldDef, []string) { return m.fields, m.added }

// merge sets the custom field values a submission brought on a record's
// fields, each checked and converted as a value typed on the card would
// be: a ticked box fills a single-option select (sales.TickValue), an
// answer not yet among a select's options adds it. A value that still
// does not fit its field (the field was archived or changed since the form
// was made) stays on the submission only.
func (m *fieldMerger) merge(e model.FieldEntity, cur, in map[string]any) map[string]any {
	if len(in) == 0 {
		return cur
	}
	out := map[string]any{}
	for k, v := range cur {
		out[k] = v
	}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := in[k]
		idx := -1
		for i := range m.fields {
			if f := &m.fields[i]; f.Entity == e && f.Key == k {
				idx = i
			}
		}
		if idx < 0 || m.fields[idx].Archived || v == nil || v == "" {
			continue
		}
		def := &m.fields[idx]
		if _, isBool := v.(bool); isBool && (def.Type == model.FieldSelect || def.Type == model.FieldMultiselect) {
			tv, ok := model.TickValue(*def, v)
			if !ok {
				continue
			}
			v = tv
		}
		for _, o := range model.MissingOptions(*def, v) {
			def.Options = append(append([]model.Option(nil), def.Options...), model.Option{Value: o, Label: o})
			m.added = append(m.added, fmt.Sprintf("%s.%s: %s", e, k, o))
		}
		dd := m.d
		dd.CRM.Config.Fields = m.fields
		x, err := fieldValue(dd, *def, v)
		if err != nil {
			slog.Warn("forms: an answer does not fit its field; kept on the submission only", "entity", e, "field", k, "err", err)
			continue
		}
		out[k] = x
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sameFields(a, b map[string]any) bool {
	return fmt.Sprint(a) == fmt.Sprint(b)
}

// heldNotifications tell a form's notify list that a submission waits
// for review.
func (s *Service) heldNotifications(d model.Dataset, f model.Form, sub model.Submission, now time.Time) []model.Notification {
	var b strings.Builder
	opening := fmt.Sprintf("Someone has filled in the form “%s” at %s. The submission is held for review (%s), so it has created nothing yet. Release it from Submissions → For review, or mark it as spam.", f.Title, s.mailMoment(now), sub.SpamReason)
	b.WriteString(opening + "\n\n")
	writeAnswers(&b, f, sub)
	subject := "The form “" + f.Title + "”: a submission needs review"
	return s.notifyForm(d, f, sub, formNotice{subject: subject, body: b.String(), blindSubject: subject, opening: opening}, now)
}

// writeAnswers lists the visible answers of a submission, one per line.
func writeAnswers(b *strings.Builder, f model.Form, sub model.Submission) {
	for _, ff := range f.Fields {
		v, ok := sub.Answers[ff.Key]
		if !ok || ff.Type == model.FieldHidden {
			continue
		}
		label := ff.Label
		if label == "" {
			label = ff.Key
		}
		fmt.Fprintf(b, "%s: %s\n", label, answerText(v))
	}
}

// formNotice is what a form's notify list is told of a submission. A
// reviewer of the form gets the blind version: the opening and the answers
// that do not tell who the speaker is.
type formNotice struct {
	subject, body         string
	blindSubject, opening string
}

// notifyForm is one notification per entry of the form's notify list. A
// login gets it in their bell, and by mail when the service mailbox is set;
// an address gets the mail alone, so nothing without a service mailbox, nor
// when it is the address of a login in the list.
func (s *Service) notifyForm(d model.Dataset, f model.Form, sub model.Submission, msg formNotice, now time.Time) []model.Notification {
	mail := d.Settings.CRM.ServiceMailbox != ""
	reviewers := map[string]bool{}
	for _, login := range f.Reviewers {
		reviewers[login] = true
		if e := strings.ToLower(s.userEmail(d, login)); e != "" {
			reviewers[e] = true
		}
	}
	var logins, addresses []string
	mailed := map[string]bool{}
	for _, entry := range cleanStrings(f.Notify) {
		if s.notifyAddress(entry) {
			addresses = append(addresses, entry)
			continue
		}
		logins = append(logins, entry)
		mailed[strings.ToLower(s.userEmail(d, entry))] = true
	}
	at := sub.At
	if sub.FromDeal { // sent days ago perhaps, but heard of now
		at = now.UTC().Format(time.RFC3339)
	}
	var out []model.Notification
	add := func(to string, only bool) {
		n := model.Notification{ID: newID(now), Login: to, Kind: model.NotifySubmission, At: at, FormID: f.ID, SubmissionID: sub.ID,
			Mail: mail, MailOnly: only}
		if f.Review && reviewers[to] {
			var b strings.Builder
			b.WriteString(msg.opening + "\n\n")
			writeAnswers(&b, f, model.BlindSubmission(f, sub))
			n.Subject, n.Body = msg.blindSubject, strings.TrimSpace(b.String())
		} else {
			n.Subject, n.Body = msg.subject, strings.TrimSpace(msg.body)
			n.DealID, n.CompanyID = sub.DealID, sub.CompanyID
			if sub.PersonID != "" {
				n.PersonIDs = []string{sub.PersonID}
			}
		}
		out = append(out, n)
	}
	for _, l := range logins {
		add(l, false)
	}
	for _, a := range addresses {
		if mail && !mailed[strings.ToLower(a)] {
			add(a, true)
		}
	}
	return out
}

// notifyAddress reports an entry of a notify list that is an address and
// not the login of a user (who may sign in with an address).
func (s *Service) notifyAddress(entry string) bool {
	if !strings.Contains(entry, "@") || strings.HasPrefix(entry, "oidc:") {
		return false
	}
	if p, err := s.store.Policy(); err == nil {
		if _, ok := p.Users[entry]; ok {
			return false
		}
	}
	return true
}

// submissionNotifications are what a form's notify list gets:
// what was submitted and what it created (for a repeat, the deal it was
// added to; the options it added to fields), mailed when the service
// mailbox is set.
func (s *Service) submissionNotifications(d model.Dataset, f model.Form, sub model.Submission, plan model.SubmissionPlan, now time.Time) []model.Notification {
	if len(f.Notify) == 0 {
		return nil
	}
	var b strings.Builder
	if plan.Repeat != nil {
		w := d.Settings.CRM.RepeatWindow()
		fmt.Fprintf(&b, "The same person sent the form “%s” again within %s. The answers were added as a note to the open %s “%s”, and no new one was opened.\n\n",
			f.Title, hoursText(w), strings.ToLower(dealWord(plan.Repeat.Status)), plan.Repeat.Title)
	} else {
		fmt.Fprintf(&b, "Someone has filled in the form “%s” at %s.\n\n", f.Title, s.mailMoment(now))
	}
	writeAnswers(&b, f, sub)
	if !sub.UTM.Empty() {
		fmt.Fprintf(&b, "\nCampaign: %s / %s / %s\n", sub.UTM.Source, sub.UTM.Medium, sub.UTM.Campaign)
	}
	if sub.Page != "" {
		fmt.Fprintf(&b, "Page: %s\n", sub.Page)
	}
	b.WriteString("\n")
	if p := plan.Person; p != nil {
		state := "on record"
		if plan.PersonNew {
			state = "new"
		}
		fmt.Fprintf(&b, "Person (%s): %s %s\n", state, p.Name, s.link("people", p.ID))
	}
	for _, cp := range plan.CoSpeakers {
		state := "on record"
		if cp.New {
			state = "new"
		}
		fmt.Fprintf(&b, "Co-speaker (%s): %s %s\n", state, cp.Person.Name, s.link("people", cp.Person.ID))
	}
	if c := plan.Company; c != nil {
		state := "on record"
		if plan.CompanyNew {
			state = "new"
		}
		fmt.Fprintf(&b, "Company (%s): %s %s\n", state, c.Name, s.link("companies", c.ID))
	}
	if sub.DealID != "" && plan.Deal != nil {
		fmt.Fprintf(&b, "%s: %s\n", dealWord(plan.Deal.Status), plan.Deal.Title)
	}
	if sub.Created != nil && len(sub.Created.Options) > 0 {
		fmt.Fprintf(&b, "\nNew options added to the fields for these answers: %s\n", strings.Join(sub.Created.Options, "; "))
	}
	subject := "Form " + f.Title
	if plan.Repeat != nil {
		subject += " (again)"
	}
	blind := subject
	if plan.Person != nil {
		subject += ": " + plan.Person.Name
	} else if plan.Company != nil {
		subject += ": " + plan.Company.Name
	}
	opening := fmt.Sprintf("Someone has filled in the form “%s” at %s.", f.Title, s.mailMoment(now))
	return s.notifyForm(d, f, sub, formNotice{subject: subject, body: b.String(), blindSubject: blind, opening: opening}, now)
}

func hoursText(w time.Duration) string {
	h := int(w.Hours())
	if h == 1 {
		return "1 hour"
	}
	return fmt.Sprintf("%d hours", h)
}

func dealWord(st model.DealStatus) string {
	if st == model.DealLead {
		return "Lead"
	}
	return "Deal"
}

// answerText is an answer as a line of text.
func answerText(v any) string {
	switch x := v.(type) {
	case []string:
		return strings.Join(x, ", ")
	case []any:
		parts := make([]string, 0, len(x))
		for _, y := range x {
			parts = append(parts, fmt.Sprint(y))
		}
		return strings.Join(parts, ", ")
	case bool:
		if x {
			return "yes"
		}
		return "no"
	case nil:
		return ""
	}
	return strings.ReplaceAll(fmt.Sprint(v), "\n", " ")
}

// link is the address of a record's page in the application, "" without a
// public address.
func (s *Service) link(kind, id string) string {
	if s.PublicURL == "" || id == "" {
		return ""
	}
	return strings.TrimRight(s.PublicURL, "/") + "/" + kind + "/" + id
}

// ---- forms ----

// FormView is a form with the counts of its submissions and its public
// address.
type FormView struct {
	model.Form
	// Path is the form's own page (and with .js, its embed script).
	Path        string `json:"path"`
	Submissions int    `json:"submissions"`
	New         int    `json:"new"`
	Spam        int    `json:"spam"`
	// Held counts the submissions that wait for review.
	Held int `json:"held"`
	// Warnings are the form's problems that do not stop it
	// (sales.FormWarnings): select options its CRM fields lack.
	Warnings []string `json:"warnings"`
	// Closed: the deadline has passed.
	Closed bool `json:"closed"`
	// Proposals counts the deals of the source pipeline that are no
	// submission yet.
	Proposals int `json:"proposals"`
}

func formView(d model.Dataset, f model.Form, now time.Time) FormView {
	v := FormView{Form: f, Path: "/f/" + f.Slug}
	for _, x := range d.CRM.Submissions {
		if x.FormID != f.ID {
			continue
		}
		switch x.Status {
		case model.SubmissionSpam:
			v.Spam++
		case model.SubmissionHeld:
			v.Held++
			v.Submissions++
		case model.SubmissionNew:
			v.New++
			v.Submissions++
		default:
			v.Submissions++
		}
	}
	if v.Fields == nil {
		v.Fields = []model.FormField{}
	}
	v.Warnings = model.FormWarnings(f, d.CRM.Config)
	if v.Warnings == nil {
		v.Warnings = []string{}
	}
	v.Closed = model.FormClosed(f, now)
	v.Proposals = proposalsWaiting(d, f)
	return v
}

// Forms lists the forms by title.
func (s *Service) Forms() []FormView {
	d := s.store.Data()
	out := []FormView{}
	for _, f := range d.CRM.Forms {
		out = append(out, formView(d, f, s.Now()))
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

// formByRef finds a form by id or slug.
func formByRef(d model.Dataset, ref string) (model.Form, bool) {
	for _, f := range d.CRM.Forms {
		if f.ID == ref || f.Slug == ref {
			return f, true
		}
	}
	return model.Form{}, false
}

// Form is one form by id or slug.
func (s *Service) Form(ref string) (FormView, error) {
	d := s.store.Data()
	f, ok := formByRef(d, ref)
	if !ok {
		return FormView{}, NotFound("form", ref)
	}
	return formView(d, f, s.Now()), nil
}

// checkForm validates a form against the configuration and the other
// forms' slugs.
func checkForm(d model.Dataset, f *model.Form) error {
	f.Slug = strings.TrimSpace(f.Slug)
	f.Title = strings.TrimSpace(f.Title)
	f.Reviewers = cleanStrings(f.Reviewers)
	f.Notify = cleanStrings(f.Notify)
	f.ReplyTo = strings.TrimSpace(f.ReplyTo)
	if err := model.ValidateForm(*f, d.CRM.Config); err != nil {
		return errf(http.StatusBadRequest, "invalidForm", "%s", err.Error())
	}
	for _, o := range d.CRM.Forms {
		if o.Slug == f.Slug && o.ID != f.ID {
			return errf(http.StatusConflict, "slugTaken", "The address \"%s\" is already used by the form \"%s\". Choose another address.", f.Slug, o.Title)
		}
	}
	return nil
}

// CreateForm saves a new form, checked first.
func (s *Service) CreateForm(actor string, f model.Form) (FormView, error) {
	d := s.store.Data()
	f.ID = newID(s.Now())
	f.CreatedAt, f.CreatedBy = s.stamp(), actor
	setSource(d, model.Form{}, &f)
	if err := checkForm(d, &f); err != nil {
		return FormView{}, err
	}
	if err := s.store.Apply(actor, "add form "+f.Slug, store.Change{CRM: store.CRMChange{Forms: []model.Form{f}}}); err != nil {
		return FormView{}, err
	}
	return formView(s.store.Data(), f, s.Now()), nil
}

// UpdateForm replaces a form's definition; its id, creation and the keys
// this version does not know stay.
func (s *Service) UpdateForm(actor, ref string, f model.Form) (FormView, error) {
	d := s.store.Data()
	old, ok := formByRef(d, ref)
	if !ok {
		return FormView{}, NotFound("form", ref)
	}
	f.ID, f.CreatedAt, f.CreatedBy, f.Extra = old.ID, old.CreatedAt, old.CreatedBy, old.Extra
	// Closing the review has its own route (CloseReview).
	f.ReviewClosedAt, f.ReviewClosedBy = old.ReviewClosedAt, old.ReviewClosedBy
	setSource(d, old, &f)
	if f.PipedriveID == "" {
		f.PipedriveID = old.PipedriveID
	}
	if err := checkForm(d, &f); err != nil {
		return FormView{}, err
	}
	if err := s.store.Apply(actor, "edit form "+f.Slug, store.Change{CRM: store.CRMChange{Forms: []model.Form{f}}}); err != nil {
		return FormView{}, err
	}
	return formView(s.store.Data(), f, s.Now()), nil
}

// DeleteForm removes a form that has no submissions; one with submissions
// is switched off instead (active: false), so they keep their form.
func (s *Service) DeleteForm(actor, ref string) error {
	d := s.store.Data()
	f, ok := formByRef(d, ref)
	if !ok {
		return NotFound("form", ref)
	}
	n := 0
	for _, x := range d.CRM.Submissions {
		if x.FormID == f.ID {
			n++
		}
	}
	if n > 0 {
		return errf(http.StatusConflict, "formHasSubmissions", "The form \"%s\" has %s, so it cannot be deleted. Switch the form off instead.", f.Title,
			countOf(n, "submission", "submissions"))
	}
	return s.store.Apply(actor, "delete form "+f.Slug, store.Change{CRM: store.CRMChange{DeleteForms: []string{f.ID}}})
}

// FormLoad is what loading one form definition did.
type FormLoad struct {
	File    string `json:"file,omitempty"`
	Slug    string `json:"slug"`
	Action  string `json:"action"` // created, updated, unchanged or invalid
	Problem string `json:"problem,omitempty"`
	// Warnings do not stop the form (sales.FormWarnings).
	Warnings []string `json:"warnings,omitempty"`
}

// LoadForms upserts form definitions by slug, each checked against the
// configuration: the valid ones are written in one commit (an existing
// form keeps its id and creation), the invalid ones are reported and
// skipped. files names each form's source for the report.
func (s *Service) LoadForms(actor string, fs []model.Form, files []string, dryRun bool) ([]FormLoad, error) {
	d := s.store.Data()
	var out []FormLoad
	var put []model.Form
	bySlug := map[string]int{}
	for i, f := range fs {
		r := FormLoad{Slug: f.Slug}
		if i < len(files) {
			r.File = files[i]
		}
		if j, dup := bySlug[f.Slug]; dup && f.Slug != "" {
			r.Action, r.Problem = "invalid", "Another form in "+out[j].File+" has the same address."
			out = append(out, r)
			continue
		}
		bySlug[f.Slug] = len(out)
		old, exists := formByRef(d, f.Slug)
		if exists && old.Slug == f.Slug {
			f.ID, f.CreatedAt, f.CreatedBy = old.ID, old.CreatedAt, old.CreatedBy
			f.ReviewClosedAt, f.ReviewClosedBy = old.ReviewClosedAt, old.ReviewClosedBy
			if f.Extra == nil {
				f.Extra = old.Extra
			}
		} else {
			exists, old = false, model.Form{}
			f.ID, f.CreatedAt, f.CreatedBy = newID(s.Now()), s.stamp(), actor
		}
		setSource(d, old, &f)
		if err := checkForm(d, &f); err != nil {
			r.Action, r.Problem = "invalid", err.Error()
			out = append(out, r)
			continue
		}
		r.Warnings = model.FormWarnings(f, d.CRM.Config)
		switch {
		case !exists:
			r.Action = "created"
		case fmt.Sprintf("%+v", old) == fmt.Sprintf("%+v", f):
			r.Action = "unchanged"
			out = append(out, r)
			continue
		default:
			r.Action = "updated"
		}
		put = append(put, f)
		out = append(out, r)
	}
	if dryRun || len(put) == 0 {
		return out, nil
	}
	return out, s.store.Apply(actor, fmt.Sprintf("load %s", countOf(len(put), "form", "forms")), store.Change{CRM: store.CRMChange{Forms: put}})
}

// ---- the reviewer role ----

// errNotYourReview refuses a reviewer a form, or a submission of a form,
// that does not name them; it reads like an unknown one.
func errNotYourReview(kind, ref string) error { return NotFound(kind, ref) }

// ReviewerView is the state a visitor with only the reviewer role gets:
// the day, and nothing of the CRM's records.
func (s *Service) ReviewerView() model.View {
	return model.View{Today: model.Today{Date: s.Today()}, Segments: model.SegmentInfos()}
}

// reviewerForm is a form as its reviewer sees it: the questions and the
// settings of the review, not where its answers go or who is notified.
func reviewerForm(d model.Dataset, f model.Form, now time.Time) FormView {
	v := formView(d, f, now)
	v.Form = model.Form{ID: f.ID, Slug: f.Slug, Title: f.Title, Description: f.Description, Language: f.Language,
		Fields: v.Fields, Active: f.Active, Review: f.Review, Reviewers: f.Reviewers, Deadline: f.Deadline,
		ReviewClosedAt: f.ReviewClosedAt}
	v.Spam, v.Held, v.Proposals, v.Warnings = 0, 0, 0, []string{}
	return v
}

// FormsFor lists the forms a visitor sees: every form for whoever reads
// the CRM; for a reviewer only, the calls for papers naming them.
func (s *Service) FormsFor(v Visitor) []FormView {
	if !v.OnlyReviewer() {
		return s.Forms()
	}
	d := s.store.Data()
	out := []FormView{}
	for _, f := range d.CRM.Forms {
		if f.ReviewedBy(v.Login) {
			out = append(out, reviewerForm(d, f, s.Now()))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

// FormFor is one form as the visitor sees it (FormsFor).
func (s *Service) FormFor(v Visitor, ref string) (FormView, error) {
	if !v.OnlyReviewer() {
		return s.Form(ref)
	}
	d := s.store.Data()
	f, ok := formByRef(d, ref)
	if !ok || !f.ReviewedBy(v.Login) {
		return FormView{}, errNotYourReview("form", ref)
	}
	return reviewerForm(d, f, s.Now()), nil
}

// reviewerSees reports a submission a reviewer (by role, not by edit
// access) may see: of a form naming them, neither spam nor held for the
// spam check.
func reviewerSees(f model.Form, x model.Submission, login string) bool {
	return f.ReviewedBy(login) && x.Status != model.SubmissionSpam && x.Status != model.SubmissionHeld
}

// mayReview is who may score, abstain on or declare a conflict with a
// talk: whoever may write the CRM, any form that takes reviews; a
// reviewer, only the forms naming them (any other reads like an unknown
// submission).
func mayReview(v Visitor, f model.Form, x model.Submission) error {
	switch {
	case v.CanWrite:
		return nil
	case v.Reviewer && reviewerSees(f, x, v.Login):
		return nil
	case v.Reviewer:
		return errNotYourReview("submission", x.ID)
	}
	return errf(http.StatusForbidden, "readOnly", "edit access required")
}
