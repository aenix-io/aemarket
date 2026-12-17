package service

import (
	"context"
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

// Submit stores a submission. Spam is stored with status spam and creates
// nothing else. A real one is planned by sales.PlanSubmission: the person
// and the company it names are found or created (new or changed ones are
// written, with the custom field values the answers set merged into their
// fields), the lead or deal of the form's target is opened, the engaged
// touch logged, the submission kept with the ids, and the form's notify
// logins get a notification — all in one commit. The notifications are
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
	sub, err := s.submit(f, answers, meta, "")
	var we writeFailed
	if errors.As(err, &we) && s.StateDir != "" {
		if qerr := s.queueSubmission(f, answers, meta, sub.ID, we.err); qerr != nil {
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

// submit stores a submission under id (a new one when empty).
func (s *Service) submit(f model.Form, answers map[string]any, meta forms.SubmissionMeta, id string) (model.Submission, error) {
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
		Page: meta.Page, Referrer: meta.Referrer, IP: meta.IP, UserAgent: meta.UserAgent, Origin: meta.Origin, Note: meta.Note,
		Status: model.SubmissionNew}
	if meta.Spam {
		sub.Status, sub.SpamReason = model.SubmissionSpam, meta.SpamReason
		if err := s.store.Apply(model.FormBy, "form "+f.Slug+": spam", store.Change{CRM: store.CRMChange{Submissions: []model.Submission{sub}}}); err != nil {
			return sub, writeFailed{err}
		}
		return sub, nil
	}

	s.crm.submitMu.Lock()
	defer s.crm.submitMu.Unlock()
	d := s.store.Data()
	plan := model.PlanSubmission(f, answers, meta.UTM, d, now)
	plan.Link(newID(now), newID(now), sub.ID)
	ch := store.Change{}
	who := ""
	if c := plan.Company; c != nil {
		fields := mergeFieldValues(d, model.EntityCompany, c.Fields, plan.CompanyFields)
		if plan.CompanyNew || plan.CompanyChanged || !sameFields(fields, c.Fields) {
			c.Fields = fields
			ch.Companies = append(ch.Companies, *c)
		}
		sub.CompanyID, who = c.ID, c.Name
	}
	if p := plan.Person; p != nil {
		fields := mergeFieldValues(d, model.EntityPerson, p.Fields, plan.PersonFields)
		// A checked consent field records the person's consent; a
		// marketing consent given once is never withdrawn by a later form.
		consent := model.MergeConsent(p.Consent, model.ConsentFromSubmission(f, answers, now.UTC().Format(time.RFC3339), meta.IP))
		consentChanged := consent != p.Consent
		if plan.PersonNew || plan.PersonChanged || consentChanged || !sameFields(fields, p.Fields) {
			p.Fields, p.Consent = fields, consent
			ch.People = append(ch.People, *p)
		}
		sub.PersonID, who = p.ID, p.Name
	}
	if plan.Deal != nil {
		x := *plan.Deal
		x.ID = newID(now)
		x.UpdatedAt = x.CreatedAt
		x.Fields = mergeFieldValues(d, model.EntityDeal, nil, x.Fields)
		dd := d
		dd.Companies = append(append([]model.Company(nil), d.Companies...), ch.Companies...)
		dd.People = append(append([]model.Person(nil), d.People...), ch.People...)
		if err := fitFormDeal(dd, &x); err != nil {
			return sub, err
		}
		ch.CRM.Deals = []model.Deal{x}
		sub.DealID = x.ID
	}
	if plan.Touch != nil {
		t := *plan.Touch
		t.ID = newID(now)
		ch.Touches = []model.Touch{t}
	}
	ch.CRM.Submissions = []model.Submission{sub}
	ch.CRM.Notifications = s.submissionNotifications(d, f, sub, plan, now)
	if who == "" {
		who = "someone"
	}
	if err := s.store.Apply(model.FormBy, "form "+f.Slug+": submission from "+who, ch); err != nil {
		return sub, writeFailed{err}
	}
	s.kickNotifier()
	return sub, nil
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

// mergeFieldValues sets the custom field values a submission brought on a
// record's fields: each checked and converted as a value typed on the card
// would be. A value that does not fit its field (the field was archived or
// changed since the form was made) stays on the submission only.
func mergeFieldValues(d model.Dataset, e model.FieldEntity, cur, in map[string]any) map[string]any {
	if len(in) == 0 {
		return cur
	}
	out := map[string]any{}
	for k, v := range cur {
		out[k] = v
	}
	for k, v := range in {
		var def *model.FieldDef
		for i := range d.CRM.Config.Fields {
			if f := &d.CRM.Config.Fields[i]; f.Entity == e && f.Key == k {
				def = f
			}
		}
		if def == nil || def.Archived || v == nil || v == "" {
			continue
		}
		x, err := fieldValue(d, *def, v)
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

// submissionNotifications are the bell entries of a form's notify logins:
// what was submitted and what it created, mailed when the service mailbox
// is set.
func (s *Service) submissionNotifications(d model.Dataset, f model.Form, sub model.Submission, plan model.SubmissionPlan, now time.Time) []model.Notification {
	if len(f.Notify) == 0 {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "A new submission of the form %q.\n\n", f.Title)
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
	subject := "Form " + f.Title
	if plan.Person != nil {
		subject += ": " + plan.Person.Name
	} else if plan.Company != nil {
		subject += ": " + plan.Company.Name
	}
	mail := d.Settings.CRM.ServiceMailbox != ""
	var out []model.Notification
	seen := map[string]bool{}
	for _, login := range f.Notify {
		login = strings.TrimSpace(login)
		if login == "" || seen[login] {
			continue
		}
		seen[login] = true
		n := model.Notification{ID: newID(now), Login: login, Kind: model.NotifySubmission, At: sub.At, Subject: subject,
			Body: strings.TrimSpace(b.String()), FormID: f.ID, SubmissionID: sub.ID, DealID: sub.DealID, CompanyID: sub.CompanyID, Mail: mail}
		if sub.PersonID != "" {
			n.PersonIDs = []string{sub.PersonID}
		}
		out = append(out, n)
	}
	return out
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
}

func formView(d model.Dataset, f model.Form) FormView {
	v := FormView{Form: f, Path: "/f/" + f.Slug}
	for _, x := range d.CRM.Submissions {
		if x.FormID != f.ID {
			continue
		}
		switch x.Status {
		case model.SubmissionSpam:
			v.Spam++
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
	return v
}

// Forms lists the forms by title.
func (s *Service) Forms() []FormView {
	d := s.store.Data()
	out := []FormView{}
	for _, f := range d.CRM.Forms {
		out = append(out, formView(d, f))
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
	return formView(d, f), nil
}

// checkForm validates a form against the configuration and the other
// forms' slugs.
func checkForm(d model.Dataset, f *model.Form) error {
	f.Slug = strings.TrimSpace(f.Slug)
	f.Title = strings.TrimSpace(f.Title)
	if err := model.ValidateForm(*f, d.CRM.Config); err != nil {
		return errf(http.StatusBadRequest, "invalidForm", "%s", err.Error())
	}
	for _, o := range d.CRM.Forms {
		if o.Slug == f.Slug && o.ID != f.ID {
			return errf(http.StatusConflict, "slugTaken", "the slug %q is taken by the form %q", f.Slug, o.Title)
		}
	}
	return nil
}

// CreateForm saves a new form, checked first.
func (s *Service) CreateForm(actor string, f model.Form) (FormView, error) {
	d := s.store.Data()
	f.ID = newID(s.Now())
	f.CreatedAt, f.CreatedBy = s.stamp(), actor
	if err := checkForm(d, &f); err != nil {
		return FormView{}, err
	}
	if err := s.store.Apply(actor, "add form "+f.Slug, store.Change{CRM: store.CRMChange{Forms: []model.Form{f}}}); err != nil {
		return FormView{}, err
	}
	return formView(s.store.Data(), f), nil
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
	if f.PipedriveID == "" {
		f.PipedriveID = old.PipedriveID
	}
	if err := checkForm(d, &f); err != nil {
		return FormView{}, err
	}
	if err := s.store.Apply(actor, "edit form "+f.Slug, store.Change{CRM: store.CRMChange{Forms: []model.Form{f}}}); err != nil {
		return FormView{}, err
	}
	return formView(s.store.Data(), f), nil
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
		return errf(http.StatusConflict, "formHasSubmissions", "the form %q has %s: switch it off (active: false) instead", f.Title,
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
			r.Action, r.Problem = "invalid", "the slug is loaded twice (also "+out[j].File+")"
			out = append(out, r)
			continue
		}
		bySlug[f.Slug] = len(out)
		old, exists := formByRef(d, f.Slug)
		if exists && old.Slug == f.Slug {
			f.ID, f.CreatedAt, f.CreatedBy = old.ID, old.CreatedAt, old.CreatedBy
			if f.Extra == nil {
				f.Extra = old.Extra
			}
		} else {
			exists = false
			f.ID, f.CreatedAt, f.CreatedBy = newID(s.Now()), s.stamp(), actor
		}
		if err := checkForm(d, &f); err != nil {
			r.Action, r.Problem = "invalid", err.Error()
			out = append(out, r)
			continue
		}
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

// ---- submissions ----

// SubmissionFilter selects submissions.
type SubmissionFilter struct {
	Form   string `json:"form,omitempty" jsonschema:"a form's id or slug"`
	Status string `json:"status,omitempty" jsonschema:"new, processed or spam; without it every one but spam"`
	Query  string `json:"q,omitempty" jsonschema:"a substring of the answers"`
	Since  string `json:"since,omitempty" jsonschema:"the first day, YYYY-MM-DD"`
	// Sort is new (newest first, the default) or score (the highest
	// average review first; the caller's blind ones last).
	Sort  string `json:"sort,omitempty" jsonschema:"new (newest first) or score (the highest review average first)"`
	Limit int    `json:"limit,omitempty" jsonschema:"at most this many; 200 by default"`
}

// SubmissionView is a submission as one reviewer sees it: their own review,
// the others' and the statistics only once they reviewed (blind before).
type SubmissionView struct {
	model.Submission
	FormSlug  string            `json:"form_slug,omitempty"`
	FormTitle string            `json:"form_title,omitempty"`
	MyReview  *model.Review     `json:"my_review"`
	Stats     model.ReviewStats `json:"stats"`
	Blind     bool              `json:"blind"`
	Reviewing bool              `json:"reviewing"` // the form takes reviews
	Person    string            `json:"person,omitempty"`
	Company   string            `json:"company,omitempty"`
	Deal      string            `json:"deal,omitempty"`
}

func submissionView(d model.Dataset, x model.Submission, login string) SubmissionView {
	v := SubmissionView{Submission: x}
	if f, ok := formByRef(d, x.FormID); ok {
		v.FormSlug, v.FormTitle, v.Reviewing = f.Slug, f.Title, f.Review
	}
	mine, others, stats, blind := model.BlindReviews(x.Reviews, login)
	v.MyReview, v.Stats, v.Blind = mine, stats, blind
	v.Reviews = others
	if mine != nil {
		v.Reviews = append([]model.Review{*mine}, others...)
	}
	if v.Answers == nil {
		v.Answers = map[string]any{}
	}
	for _, p := range d.People {
		if p.ID == x.PersonID {
			v.Person = p.Name
		}
	}
	for _, c := range d.Companies {
		if c.ID == x.CompanyID {
			v.Company = c.Name
		}
	}
	for _, dl := range d.CRM.Deals {
		if dl.ID == x.DealID {
			v.Deal = dl.Title
		}
	}
	return v
}

// Submissions lists the submissions a filter selects, as login sees them.
func (s *Service) Submissions(login string, q SubmissionFilter) ([]SubmissionView, error) {
	d := s.store.Data()
	formID := ""
	if q.Form != "" {
		f, ok := formByRef(d, q.Form)
		if !ok {
			return nil, NotFound("form", q.Form)
		}
		formID = f.ID
	}
	switch model.SubmissionStatus(q.Status) {
	case "", model.SubmissionNew, model.SubmissionProcessed, model.SubmissionSpam:
	default:
		return nil, invalid("unknown status %q (new, processed, spam)", q.Status)
	}
	if q.Since != "" && !isDay(q.Since) {
		return nil, invalid("since is a day, YYYY-MM-DD")
	}
	if q.Sort != "" && q.Sort != "new" && q.Sort != "score" {
		return nil, invalid("sort is new or score")
	}
	needle := strings.ToLower(strings.TrimSpace(q.Query))
	out := []SubmissionView{}
	for _, x := range d.CRM.Submissions {
		switch {
		case formID != "" && x.FormID != formID:
			continue
		case q.Status == "" && x.Status == model.SubmissionSpam:
			continue
		case q.Status != "" && string(x.Status) != q.Status:
			continue
		case q.Since != "" && x.At[:min(len(x.At), 10)] < q.Since:
			continue
		}
		if needle != "" {
			hit := false
			for _, v := range x.Answers {
				if strings.Contains(strings.ToLower(answerText(v)), needle) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		out = append(out, submissionView(d, x, login))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if q.Sort == "score" {
			a, b := out[i].Stats.Average, out[j].Stats.Average
			switch {
			case a != nil && b != nil && *a != *b:
				return *a > *b
			case (a == nil) != (b == nil):
				return a != nil
			}
		}
		return out[i].At > out[j].At || (out[i].At == out[j].At && out[i].ID > out[j].ID)
	})
	limit := q.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Service) submission(d model.Dataset, id string) (model.Submission, error) {
	for _, x := range d.CRM.Submissions {
		if x.ID == id {
			return x, nil
		}
	}
	return model.Submission{}, NotFound("submission", id)
}

// Submission is one submission as login sees it.
func (s *Service) Submission(login, id string) (SubmissionView, error) {
	d := s.store.Data()
	x, err := s.submission(d, id)
	if err != nil {
		return SubmissionView{}, err
	}
	return submissionView(d, x, login), nil
}

// SetSubmissionStatus marks a submission processed, spam or new again.
// Marking it spam removes nothing it created: the records are reviewed by
// hand.
func (s *Service) SetSubmissionStatus(actor, id, status string) (SubmissionView, error) {
	st := model.SubmissionStatus(strings.TrimSpace(status))
	switch st {
	case model.SubmissionNew, model.SubmissionProcessed, model.SubmissionSpam:
	default:
		return SubmissionView{}, invalid("the status is new, processed or spam")
	}
	d := s.store.Data()
	x, err := s.submission(d, id)
	if err != nil {
		return SubmissionView{}, err
	}
	if x.Status != st {
		x.Status = st
		if err := s.store.Apply(actor, "submission "+string(st), store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}}); err != nil {
			return SubmissionView{}, err
		}
	}
	return submissionView(s.store.Data(), x, actor), nil
}

// ReviewInput is a program committee member's score.
type ReviewInput struct {
	Score   int    `json:"score" jsonschema:"1 (reject) to 5 (must have)"`
	Comment string `json:"comment,omitempty"`
}

// maxReviewComment bounds a review's comment.
const maxReviewComment = 10000

// ReviewSubmission puts the caller's review of a submission of a form that
// takes reviews: one per reviewer, a second one replaces the first. The
// answer shows the others' scores, now that the caller reviewed.
func (s *Service) ReviewSubmission(actor, id string, in ReviewInput) (SubmissionView, error) {
	switch {
	case in.Score < 1 || in.Score > 5:
		return SubmissionView{}, invalid("the score is 1 to 5")
	case len(in.Comment) > maxReviewComment:
		return SubmissionView{}, invalid("a comment is at most %d bytes", maxReviewComment)
	}
	d := s.store.Data()
	x, err := s.submission(d, id)
	if err != nil {
		return SubmissionView{}, err
	}
	f, ok := formByRef(d, x.FormID)
	if !ok || !f.Review {
		return SubmissionView{}, errf(http.StatusConflict, "reviewOff", "the form of this submission takes no reviews")
	}
	if x.Status == model.SubmissionSpam {
		return SubmissionView{}, errf(http.StatusConflict, "spamSubmission", "a spam submission is not reviewed")
	}
	x.Reviews = model.UpsertReview(x.Reviews, model.Review{By: actor, Score: in.Score, Comment: strings.TrimSpace(in.Comment), At: s.stamp()})
	if err := s.store.Apply(actor, fmt.Sprintf("review %d of %s", in.Score, f.Slug), store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}}); err != nil {
		return SubmissionView{}, err
	}
	return submissionView(s.store.Data(), x, actor), nil
}
