package service

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The submissions of the forms as each user sees them, their statuses
// (releasing a held or spam one processes it, marking a processed one spam
// may undo what it created), and the program committee: blind scores,
// abstaining, conflicts of interest, closing the review, decisions and
// their mails, the waiting list, and the speaker's edit link. Design:
// docs/design/crm.md, "Forms and submissions" and "CFP review".

// SubmissionFilter selects submissions.
type SubmissionFilter struct {
	Form string `json:"form,omitempty" jsonschema:"a form's id or slug"`
	// Conference keeps the submissions of a conference's calls for papers.
	Conference string `json:"conference,omitempty" jsonschema:"a conference's id or slug: the submissions of its calls for papers"`
	Status     string `json:"status,omitempty" jsonschema:"new, processed, held (needs review) or spam; without it every one but spam"`
	Query      string `json:"q,omitempty" jsonschema:"a substring of the answers"`
	Since      string `json:"since,omitempty" jsonschema:"the first day, YYYY-MM-DD"`
	// Sort is new (newest first, the default) or score (the highest
	// average review first; the caller's blind ones last).
	Sort  string `json:"sort,omitempty" jsonschema:"new (newest first) or score (the highest review average first)"`
	Limit int    `json:"limit,omitempty" jsonschema:"at most this many; 200 by default"`
}

// SubmissionView is a submission as one user sees it: for a form the
// committee reviews, their own review always, the others' and the
// statistics once they reviewed (blind before) or the review is closed;
// the speakers hidden while the review is blind, except from admins once
// it is closed; a talk the user has a conflict of interest with is not
// shown at all while the review is open.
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
	// SpeakersHidden: the answers that tell who submitted the talk, the
	// person, the company and where it came from are left out.
	SpeakersHidden bool `json:"speakers_hidden,omitempty"`
	// ReviewClosed: the committee's review is closed, the scores locked.
	ReviewClosed bool `json:"review_closed,omitempty"`
	// Conflicts are shown only to admins once the review is closed (with
	// the found ones); MyConflict is the viewer's own.
	MyConflict *model.Conflict `json:"my_conflict,omitempty"`
	// Receipt is where the form's mail to the sender stands: sent, waiting,
	// failed, none, or empty when the form sends none.
	Receipt string `json:"receipt,omitempty"`
	// Excluded counts the reviews left out of the statistics because
	// their reviewers have a conflict of interest.
	Excluded int `json:"excluded,omitempty"`
}

// The states of the form's mail to who sent a submission.
const (
	ReceiptSent    = "sent"
	ReceiptWaiting = "waiting" // on its way, or held with the submission
	ReceiptFailed  = "failed"
	ReceiptNone    = "none" // never sent
)

// receiptState is where the form's mail to the sender stands, "" for a form
// that sends none.
func receiptState(f model.Form, x model.Submission) string {
	switch {
	case x.MailedAt != "":
		return ReceiptSent
	case x.MailPending:
		return ReceiptWaiting
	case x.MailError != "":
		return ReceiptFailed
	case model.SendsMail(f):
		return ReceiptNone
	}
	return ""
}

// reviewScope works out conflicts and visibility for one request.
type reviewScope struct {
	s      *Service
	d      model.Dataset
	v      Visitor
	emails map[string]string
}

func (s *Service) scope(d model.Dataset, v Visitor) *reviewScope {
	return &reviewScope{s: s, d: d, v: v, emails: map[string]string{}}
}

func (r *reviewScope) email(login string) string {
	if e, ok := r.emails[login]; ok {
		return e
	}
	e := r.s.userEmail(r.d, login)
	r.emails[login] = e
	return e
}

// speakerEmails are the submission's speakers' addresses: the answers'
// and the person's on record.
func (r *reviewScope) speakerEmails(f model.Form, x model.Submission) []string {
	out := model.SpeakerEmails(f, x)
	if x.PersonID != "" {
		for _, p := range r.d.People {
			if p.ID == x.PersonID && p.Email != "" {
				out = append(out, p.Email)
			}
		}
	}
	return out
}

func (r *reviewScope) conflict(f model.Form, x model.Submission, login string) (model.Conflict, bool) {
	return model.ReviewerConflict(x, login, r.email(login), r.speakerEmails(f, x))
}

func reviewClosed(f model.Form) bool { return f.ReviewClosedAt != "" }

// speakersHidden reports a form whose review hides the speakers from v.
func speakersHidden(f model.Form, v Visitor) bool {
	return f.Review && (!reviewClosed(f) || !v.CanAdmin)
}

// hiddenFor reports a talk v may not see: one they have a conflict with,
// while the review is open (and, closed, unless they are an admin).
func (r *reviewScope) hiddenFor(f model.Form, x model.Submission) bool {
	if !f.Review {
		return false
	}
	if reviewClosed(f) && r.v.CanAdmin {
		return false
	}
	_, c := r.conflict(f, x, r.v.Login)
	return c
}

func (r *reviewScope) view(x model.Submission) SubmissionView {
	d := r.d
	v := SubmissionView{Submission: x}
	f, _ := formByRef(d, x.FormID)
	v.Receipt = receiptState(f, x)
	v.FormSlug, v.FormTitle, v.Reviewing, v.ReviewClosed = f.Slug, f.Title, f.Review, reviewClosed(f)
	// The reviews of reviewers with a conflict of interest are left out.
	var counted []model.Review
	for _, rv := range x.Reviews {
		if _, c := r.conflict(f, x, rv.By); c && f.Review {
			v.Excluded++
			continue
		}
		counted = append(counted, rv)
	}
	mine, others, stats, blind := model.BlindReviews(counted, r.v.Login)
	if mine == nil {
		for _, rv := range x.Reviews {
			if strings.EqualFold(rv.By, r.v.Login) {
				c := rv
				mine = &c
			}
		}
	}
	if v.ReviewClosed && blind {
		// A closed review shows every score to the whole committee.
		others = slices.DeleteFunc(append([]model.Review(nil), counted...), func(rv model.Review) bool { return strings.EqualFold(rv.By, r.v.Login) })
		stats, blind = model.ReviewStatsOf(counted), false
	}
	v.MyReview, v.Stats, v.Blind = mine, stats, blind
	v.Reviews = others
	if mine != nil {
		v.Reviews = append([]model.Review{*mine}, others...)
	}
	if c, ok := r.conflict(f, x, r.v.Login); ok && f.Review {
		v.MyConflict = &c
	}
	if v.Answers == nil {
		v.Answers = map[string]any{}
	}
	if f.Review && (!v.ReviewClosed || !r.v.CanAdmin) {
		v.Conflicts = nil
	} else if f.Review {
		// The admins see the found conflicts too.
		var all []model.Conflict
		all = append(all, x.Conflicts...)
		seen := map[string]bool{}
		for _, c := range x.Conflicts {
			seen[strings.ToLower(c.By)] = true
		}
		for _, rv := range x.Reviews {
			if c, ok := r.conflict(f, x, rv.By); ok && !seen[strings.ToLower(rv.By)] {
				all = append(all, c)
			}
		}
		v.Conflicts = all
	}
	if speakersHidden(f, r.v) {
		// One redaction for every reader of a blind review (REST, MCP and
		// the UI): sales.BlindSubmission, with the scores worked out above
		// and the committee's own state kept.
		b := model.BlindSubmission(f, x)
		b.Reviews, b.Conflicts = v.Reviews, v.Conflicts
		b.Decision, b.DecisionAt, b.DecisionSent, b.DecisionSentAt = x.Decision, x.DecisionAt, x.DecisionSent, x.DecisionSentAt
		b.Confirmation, b.MailedAt, b.MailMarkedBy = x.Confirmation, x.MailedAt, x.MailMarkedBy
		v.Submission = b
		v.SpeakersHidden = true
		return v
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

// Submissions lists the submissions a filter selects, as v sees them.
func (s *Service) Submissions(v Visitor, q SubmissionFilter) ([]SubmissionView, error) {
	d := s.store.Data()
	formID := ""
	if q.Form != "" {
		f, ok := formByRef(d, q.Form)
		if !ok || (v.OnlyReviewer() && !f.ReviewedBy(v.Login)) {
			return nil, NotFound("form", q.Form)
		}
		formID = f.ID
	}
	var calls []string
	if q.Conference != "" {
		c, err := s.conferenceFor(d, v, q.Conference)
		if err != nil {
			return nil, err
		}
		calls = c.FormIDs
	}
	switch model.SubmissionStatus(q.Status) {
	case "", model.SubmissionNew, model.SubmissionProcessed, model.SubmissionSpam, model.SubmissionHeld:
	default:
		return nil, invalid("A submission is new, processed, held for review or spam; \"%s\" is not one of these.", q.Status)
	}
	if q.Since != "" && !isDay(q.Since) {
		return nil, invalid("The start date is not a date. Pick it again.")
	}
	if q.Sort != "" && q.Sort != "new" && q.Sort != "score" {
		return nil, invalid("Submissions can be sorted by date or by score.")
	}
	sc := s.scope(d, v)
	needle := strings.ToLower(strings.TrimSpace(q.Query))
	out := []SubmissionView{}
	for _, x := range d.CRM.Submissions {
		switch {
		case formID != "" && x.FormID != formID,
			q.Conference != "" && !slices.Contains(calls, x.FormID):
			continue
		case q.Status == "" && x.Status == model.SubmissionSpam:
			continue
		case q.Status != "" && string(x.Status) != q.Status:
			continue
		case q.Since != "" && x.At[:min(len(x.At), 10)] < q.Since:
			continue
		}
		f, _ := formByRef(d, x.FormID)
		if v.OnlyReviewer() && !reviewerSees(f, x, v.Login) {
			continue
		}
		if sc.hiddenFor(f, x) {
			continue
		}
		view := sc.view(x)
		if needle != "" {
			// A blind viewer searches only what they may see.
			hit := false
			for _, a := range view.Answers {
				if strings.Contains(strings.ToLower(answerText(a)), needle) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		out = append(out, view)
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

// conflicted is the error of a talk the caller has a conflict with.
func conflicted() error {
	return errf(http.StatusForbidden, "conflictOfInterest", "You declared a conflict of interest with this talk, so it is not shown to you.")
}

// Submission is one submission as v sees it.
func (s *Service) Submission(v Visitor, id string) (SubmissionView, error) {
	d := s.store.Data()
	x, err := s.submission(d, id)
	if err != nil {
		return SubmissionView{}, err
	}
	f, _ := formByRef(d, x.FormID)
	if v.OnlyReviewer() && !reviewerSees(f, x, v.Login) {
		return SubmissionView{}, errNotYourReview("submission", id)
	}
	sc := s.scope(d, v)
	if sc.hiddenFor(f, x) {
		return SubmissionView{}, conflicted()
	}
	return sc.view(x), nil
}

// processed reports a submission that went through processing (or, from
// before AppliedAt was recorded, one that is linked to records).
func processed(x model.Submission) bool {
	return x.AppliedAt != "" || x.PersonID != "" || x.CompanyID != "" || x.DealID != ""
}

// SetSubmissionStatus marks a submission new, processed or spam. A held or
// spam submission that never went through processing is processed when
// released (to new or processed): the person, company, deal, touch and
// notifications it should have made, once. Marking a processed one spam
// leaves its records unless undo is set; then what SubmissionUndo says
// may go is removed (the deal or lead it opened, the person and company it
// created, untouched since; its touch and note).
func (s *Service) SetSubmissionStatus(v Visitor, id, status string, undo bool) (SubmissionView, error) {
	st := model.SubmissionStatus(strings.TrimSpace(status))
	switch st {
	case model.SubmissionNew, model.SubmissionProcessed, model.SubmissionSpam:
	default:
		return SubmissionView{}, invalid("A submission is new, processed or spam.")
	}
	s.crm.submitMu.Lock()
	defer s.crm.submitMu.Unlock()
	d := s.store.Data()
	x, err := s.submission(d, id)
	if err != nil {
		return SubmissionView{}, err
	}
	f, _ := formByRef(d, x.FormID)
	if s.scope(d, v).hiddenFor(f, x) {
		return SubmissionView{}, conflicted()
	}
	release := st != model.SubmissionSpam && (x.Status == model.SubmissionSpam || x.Status == model.SubmissionHeld) && !processed(x)
	switch {
	case release:
		if f.ID == "" {
			return SubmissionView{}, errf(http.StatusConflict, "formGone", "The form of this submission was deleted, so the submission cannot be processed.")
		}
		x.Status = st
		ch, who, err := s.processSubmission(d, f, &x, s.Now())
		if err != nil {
			return SubmissionView{}, err
		}
		if err := s.store.Apply(v.Login, "release the submission from "+who+" of "+f.Slug, ch); err != nil {
			return SubmissionView{}, err
		}
		s.kickNotifier()
		s.confirmPending(f, ch)
	case st == model.SubmissionSpam && undo && x.Created != nil:
		u := model.PlanSubmissionUndo(d, x)
		ch := store.Change{}
		for _, it := range u.Removable() {
			switch it.Kind {
			case "deal", "lead":
				ch.CRM.DeleteDeals = append(ch.CRM.DeleteDeals, it.ID)
				x.DealID, x.Created.Deal, x.Created.DealPrint = "", false, ""
			case "person":
				ch.DeletePeople = append(ch.DeletePeople, it.ID)
				if it.ID == x.PersonID {
					x.PersonID, x.Created.Person, x.Created.PersonPrint = "", false, ""
				} else {
					x.Created.CoSpeakers = slices.DeleteFunc(x.Created.CoSpeakers, func(s string) bool { return s == it.ID })
				}
			case "company":
				ch.DeleteCompanies = append(ch.DeleteCompanies, it.ID)
				x.CompanyID, x.Created.Company, x.Created.CompanyPrint = "", false, ""
			case "touch":
				ch.DeleteTouches = append(ch.DeleteTouches, it.ID)
				x.Created.TouchID = ""
			case "note":
				ch.CRM.DeleteNotes = append(ch.CRM.DeleteNotes, it.ID)
				x.Created.NoteID = ""
			}
		}
		if x.DealID != "" && x.RepeatOf != "" && x.Created.NoteID == "" {
			// The repeat's note is gone, and with it the link to the deal.
			x.DealID = ""
		}
		x.Status = st
		if x.PersonID == "" && x.CompanyID == "" && x.DealID == "" {
			// Nothing is left: releasing it again processes it again.
			x.AppliedAt, x.Created, x.RepeatOf = "", nil, ""
		}
		ch.CRM.Submissions = []model.Submission{x}
		if err := s.store.Apply(v.Login, fmt.Sprintf("submission spam, %d records undone", len(u.Removable())), ch); err != nil {
			return SubmissionView{}, err
		}
	case x.Status != st:
		x.Status = st
		if err := s.store.Apply(v.Login, "submission "+string(st), store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}}); err != nil {
			return SubmissionView{}, err
		}
		if x.MailPending { // a proposal held on its way in: its receipt goes now
			s.kickNotifier()
		}
	}
	x, _ = s.submission(s.store.Data(), id)
	return s.scope(s.store.Data(), v).view(x), nil
}

// SubmissionUndo is what marking a processed submission spam would undo.
func (s *Service) SubmissionUndo(v Visitor, id string) (model.SubmissionUndo, error) {
	d := s.store.Data()
	x, err := s.submission(d, id)
	if err != nil {
		return model.SubmissionUndo{}, err
	}
	f, _ := formByRef(d, x.FormID)
	if s.scope(d, v).hiddenFor(f, x) {
		return model.SubmissionUndo{}, conflicted()
	}
	u := model.PlanSubmissionUndo(d, x)
	if u.Items == nil {
		u.Items = []model.UndoItem{}
	}
	if speakersHidden(f, v) {
		for i := range u.Items {
			if u.Items[i].Kind == "person" || u.Items[i].Kind == "company" {
				u.Items[i].Name = "hidden while the review is blind"
			}
		}
	}
	return u, nil
}

// DeleteSubmission removes a spam submission for good; any other is kept.
func (s *Service) DeleteSubmission(actor, id string) error {
	d := s.store.Data()
	x, err := s.submission(d, id)
	if err != nil {
		return err
	}
	if x.Status != model.SubmissionSpam {
		return errf(http.StatusConflict, "notSpam", "Only a submission marked as spam can be deleted. Mark it as spam first.")
	}
	return s.store.Apply(actor, "delete a spam submission", store.Change{CRM: store.CRMChange{DeleteSubmissions: []string{x.ID}}})
}

// ---- reviews ----

// ReviewInput is a program committee member's score.
type ReviewInput struct {
	Score   int    `json:"score,omitempty" jsonschema:"1 (reject) to 5 (must have); leave out when abstaining"`
	Comment string `json:"comment,omitempty"`
	Abstain bool   `json:"abstain,omitempty" jsonschema:"read the talk and give no score"`
}

// maxReviewComment bounds a review's comment.
const maxReviewComment = 10000

// reviewable finds a submission v may review: of a form that takes
// reviews, not spam, the review still open, no conflict of interest.
func (s *Service) reviewable(d model.Dataset, v Visitor, id string) (model.Submission, model.Form, error) {
	x, err := s.submission(d, id)
	if err != nil {
		return x, model.Form{}, err
	}
	f, ok := formByRef(d, x.FormID)
	if err := mayReview(v, f, x); err != nil {
		return x, f, err
	}
	switch {
	case !ok || !f.Review:
		return x, f, errf(http.StatusConflict, "reviewOff", "The form of this submission does not take reviews.")
	case x.Status == model.SubmissionSpam:
		return x, f, errf(http.StatusConflict, "spamSubmission", "A submission marked as spam cannot be reviewed.")
	case reviewClosed(f):
		return x, f, errf(http.StatusConflict, "reviewClosed", "The review of “%s” is closed, and its scores can no longer change.", f.Title)
	}
	if _, c := s.scope(d, v).conflict(f, x, v.Login); c {
		return x, f, conflicted()
	}
	return x, f, nil
}

// ReviewSubmission puts v's review of a submission: a score from 1 to 5,
// or an abstention; one per reviewer, a second one replaces the first. The
// answer shows the others' scores, now that v reviewed.
func (s *Service) ReviewSubmission(v Visitor, id string, in ReviewInput) (SubmissionView, error) {
	switch {
	case in.Abstain && in.Score != 0:
		return SubmissionView{}, invalid("An abstention has no score. Clear the score or the abstention.")
	case !in.Abstain && (in.Score < 1 || in.Score > 5):
		return SubmissionView{}, invalid("The score must be from 1 to 5, or choose to abstain.")
	case len(in.Comment) > maxReviewComment:
		return SubmissionView{}, invalid("A comment can be at most %d bytes long. Shorten it.", maxReviewComment)
	}
	d := s.store.Data()
	x, f, err := s.reviewable(d, v, id)
	if err != nil {
		return SubmissionView{}, err
	}
	x.Reviews = model.UpsertReview(x.Reviews, model.Review{By: v.Login, Score: in.Score, Abstain: in.Abstain, Comment: strings.TrimSpace(in.Comment), At: s.stamp()})
	what := fmt.Sprintf("review %d of %s", in.Score, f.Slug)
	if in.Abstain {
		what = "abstain on a talk of " + f.Slug
	}
	if err := s.store.Apply(v.Login, what, store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}}); err != nil {
		return SubmissionView{}, err
	}
	x, _ = s.submission(s.store.Data(), id)
	return s.scope(s.store.Data(), v).view(x), nil
}

// DeclareConflict records v's conflict of interest with a talk: the talk
// disappears from their review and their score, if any, stops counting.
func (s *Service) DeclareConflict(v Visitor, id, reason string) error {
	d := s.store.Data()
	x, f, err := s.reviewable(d, v, id)
	if err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 500 {
		return invalid("A reason can be at most 500 bytes long. Shorten it.")
	}
	x.Conflicts = append(x.Conflicts, model.Conflict{By: v.Login, Reason: reason, At: s.stamp()})
	return s.store.Apply(v.Login, "declare a conflict of interest on a talk of "+f.Slug, store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}})
}

// WithdrawConflict takes back v's declared conflict with a talk (a found
// one, by the address's domain, stays).
func (s *Service) WithdrawConflict(v Visitor, id string) error {
	d := s.store.Data()
	x, err := s.submission(d, id)
	if err != nil {
		return err
	}
	f, _ := formByRef(d, x.FormID)
	if err := mayReview(v, f, x); err != nil {
		return err
	}
	n := len(x.Conflicts)
	x.Conflicts = slices.DeleteFunc(x.Conflicts, func(c model.Conflict) bool { return strings.EqualFold(c.By, v.Login) })
	if len(x.Conflicts) == n {
		return errf(http.StatusConflict, "noConflict", "You have not declared a conflict of interest with this talk.")
	}
	return s.store.Apply(v.Login, "withdraw a conflict of interest", store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}})
}

// CloseReview closes (or with closed false reopens) a form's review: the
// scores are locked and the admins see the speakers.
func (s *Service) CloseReview(actor, ref string, closed bool) (FormView, error) {
	d := s.store.Data()
	f, ok := formByRef(d, ref)
	if !ok {
		return FormView{}, NotFound("form", ref)
	}
	if !f.Review {
		return FormView{}, errf(http.StatusConflict, "reviewOff", "The form “%s” does not take reviews.", f.Title)
	}
	what := "close the review of " + f.Slug
	if closed {
		if reviewClosed(f) {
			return formView(d, f, s.Now()), nil
		}
		f.ReviewClosedAt, f.ReviewClosedBy = s.stamp(), actor
	} else {
		f.ReviewClosedAt, f.ReviewClosedBy = "", ""
		what = "reopen the review of " + f.Slug
	}
	if err := s.store.Apply(actor, what, store.Change{CRM: store.CRMChange{Forms: []model.Form{f}}}); err != nil {
		return FormView{}, err
	}
	return formView(s.store.Data(), f, s.Now()), nil
}

// ---- decisions ----

// SetDecision records the committee's decision on a talk (accepted,
// rejected, waitlisted, or empty to clear it); the mail goes with
// SendDecisions. Decisions are made once the review is closed.
func (s *Service) SetDecision(v Visitor, id, decision string) (SubmissionView, error) {
	dc := model.Decision(strings.TrimSpace(decision))
	if dc != "" && !dc.Valid() {
		return SubmissionView{}, invalid("A decision is accepted, rejected or on the waiting list.")
	}
	d := s.store.Data()
	x, err := s.submission(d, id)
	if err != nil {
		return SubmissionView{}, err
	}
	f, ok := formByRef(d, x.FormID)
	switch {
	case !ok || !f.Review:
		return SubmissionView{}, errf(http.StatusConflict, "reviewOff", "The form of this submission does not take reviews.")
	case !reviewClosed(f):
		return SubmissionView{}, errf(http.StatusConflict, "reviewOpen", "Close the review of “%s” before deciding.", f.Title)
	case x.Status == model.SubmissionSpam:
		return SubmissionView{}, errf(http.StatusConflict, "spamSubmission", "A submission marked as spam gets no decision.")
	case x.Status == model.SubmissionHeld && dc != "":
		return SubmissionView{}, errf(http.StatusConflict, "heldSubmission", "The submission is held for review. Release it before deciding on it.")
	}
	if x.Decision != dc {
		x.Decision, x.DecisionBy, x.DecisionAt = dc, v.Login, s.stamp()
		if dc == "" {
			x.DecisionBy, x.DecisionAt = "", ""
		}
		if dc != model.DecisionAccept {
			x.Confirmation, x.ConfirmationAt, x.ConfirmationBy = "", "", ""
		}
		if err := s.store.Apply(v.Login, fmt.Sprintf("decision %q on a talk of %s", dc, f.Slug), store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}}); err != nil {
			return SubmissionView{}, err
		}
	}
	x, _ = s.submission(s.store.Data(), id)
	return s.scope(s.store.Data(), v).view(x), nil
}

// PromoteWaitlist accepts the waitlisted talk of a form with the highest
// average score (the earliest submitted on a tie); its acceptance mail
// goes with the next SendDecisions.
func (s *Service) PromoteWaitlist(v Visitor, ref string) (SubmissionView, error) {
	d := s.store.Data()
	f, ok := formByRef(d, ref)
	if !ok {
		return SubmissionView{}, NotFound("form", ref)
	}
	var best *model.Submission
	bestAvg := -1.0
	for i := range d.CRM.Submissions {
		x := &d.CRM.Submissions[i]
		if x.FormID != f.ID || x.Decision != model.DecisionWaitlist {
			continue
		}
		avg, ok := x.AverageScore()
		if !ok {
			avg = 0
		}
		if best == nil || avg > bestAvg || (avg == bestAvg && x.At < best.At) {
			best, bestAvg = x, avg
		}
	}
	if best == nil {
		return SubmissionView{}, errf(http.StatusConflict, "waitlistEmpty", "No talk of “%s” is on the waiting list.", f.Title)
	}
	return s.SetDecision(v, best.ID, string(model.DecisionAccept))
}

// DecisionMailView is one decision mail as it will go.
type DecisionMailView struct {
	SubmissionID string         `json:"submission_id"`
	Decision     model.Decision `json:"decision"`
	To           []string       `json:"to"`
	Name         string         `json:"name"`
	Talk         string         `json:"talk"`
	Subject      string         `json:"subject"`
	Body         string         `json:"body"`
	// Problem says why the mail cannot go (no address).
	Problem string `json:"problem,omitempty"`
}

// DecisionMails are the decision mails of a form not sent yet: each talk
// whose decision differs from the one mailed.
func (s *Service) DecisionMails(ref string) ([]DecisionMailView, error) {
	d := s.store.Data()
	f, ok := formByRef(d, ref)
	if !ok {
		return nil, NotFound("form", ref)
	}
	out := []DecisionMailView{}
	for _, x := range d.CRM.Submissions {
		if x.FormID != f.ID || x.Decision == "" || x.Decision == x.DecisionSent || !isTalk(x) {
			continue
		}
		out = append(out, decisionMail(d, f, x))
	}
	// The mails name the speakers, whom an open review hides.
	if len(out) > 0 && f.Review && !reviewClosed(f) {
		return nil, errf(http.StatusConflict, "reviewOpen", "Close the review of “%s” before reading the decision mails.", f.Title)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Decision != out[j].Decision {
			return decisionOrder[out[i].Decision] < decisionOrder[out[j].Decision]
		}
		return out[i].Talk < out[j].Talk
	})
	return out, nil
}

var decisionOrder = map[model.Decision]int{model.DecisionAccept: 0, model.DecisionWaitlist: 1, model.DecisionReject: 2}

// decisionMail is the mail of a talk's decision: to the speaker and the
// co-speakers with an address.
func decisionMail(d model.Dataset, f model.Form, x model.Submission) DecisionMailView {
	m := DecisionMailView{SubmissionID: x.ID, Decision: x.Decision}
	email, name := "", ""
	for _, p := range d.People {
		if p.ID == x.PersonID {
			email, name = p.Email, p.Name
		}
	}
	first, last := "", ""
	for _, ff := range f.Fields {
		a, _ := x.Answers[ff.Key].(string)
		switch ff.MapsTo {
		case "person.email":
			if email == "" {
				email = a
			}
		case "person.name":
			if name == "" {
				name = a
			}
		case "person.first_name":
			first = a
		case "person.last_name":
			last = a
		case "deal.title":
			m.Talk = a
		}
		if ff.Type == model.FieldSpeakers {
			for _, c := range model.CoSpeakersOf(x.Answers[ff.Key]) {
				if c.Email != "" {
					m.To = append(m.To, c.Email)
				}
			}
		}
	}
	if first != "" {
		name = first // a mail opens with the first name
	} else if name == "" {
		name = strings.TrimSpace(first + " " + last)
	}
	if m.Talk == "" {
		for _, dl := range d.CRM.Deals {
			if dl.ID == x.DealID {
				m.Talk = dl.Title
			}
		}
	}
	if email != "" {
		m.To = append([]string{email}, m.To...)
	}
	m.Name = name
	m.Subject, m.Body = model.DecisionMailText(f, x.Decision, name, m.Talk)
	if len(m.To) == 0 {
		m.Problem = "no address for the speaker"
	}
	return m
}

// DecisionSendResult is what SendDecisions did.
type DecisionSendResult struct {
	Sent   int      `json:"sent"`
	Failed int      `json:"failed"`
	Errors []string `json:"errors,omitempty"`
}

// SendDecisions mails the decisions not sent yet from the service mailbox,
// each recorded in a commit of its own right after it went (so a crash
// sends none twice). The review must be closed. ids limits it to some
// talks; empty sends all.
func (s *Service) SendDecisions(ctx context.Context, actor, ref string, ids []string) (DecisionSendResult, error) {
	var res DecisionSendResult
	d := s.store.Data()
	f, ok := formByRef(d, ref)
	if !ok {
		return res, NotFound("form", ref)
	}
	if !reviewClosed(f) {
		return res, errf(http.StatusConflict, "reviewOpen", "Close the review of “%s” before sending the decisions.", f.Title)
	}
	mails, err := s.DecisionMails(ref)
	if err != nil {
		return res, err
	}
	if len(ids) > 0 {
		mails = slices.DeleteFunc(mails, func(m DecisionMailView) bool { return !slices.Contains(ids, m.SubmissionID) })
	}
	if len(mails) == 0 {
		return res, nil
	}
	box, token, why, _ := s.serviceBox(d)
	if box == nil {
		return res, errf(http.StatusConflict, "noServiceMailbox", "%s. Choose one in Settings → Mail.", why)
	}
	for _, m := range mails {
		x, err := s.submission(s.store.Data(), m.SubmissionID)
		if err != nil {
			continue
		}
		if m.Problem != "" {
			x.DecisionMailError = m.Problem
			res.Failed++
			res.Errors = append(res.Errors, m.Talk+": "+m.Problem)
		} else {
			var failed []string
			for _, to := range m.To {
				sctx, cancel := context.WithTimeout(ctx, mailTimeout)
				_, serr := box.Send(sctx, connectors.Message{FromName: f.Title, To: to, Subject: m.Subject, Body: m.Body, Headers: replyHeaders(f)})
				cancel()
				if serr != nil {
					failed = append(failed, to+": "+connectors.Redact(serr.Error(), token))
				}
			}
			if len(failed) == len(m.To) {
				x.DecisionMailError = strings.Join(failed, "; ")
				res.Failed++
				res.Errors = append(res.Errors, m.Talk+": "+x.DecisionMailError)
			} else {
				x.DecisionSent, x.DecisionSentAt, x.DecisionMailError = x.Decision, s.Now().UTC().Format(time.RFC3339), strings.Join(failed, "; ")
				res.Sent++
			}
		}
		if err := s.store.Apply(actor, fmt.Sprintf("decision mail %q for a talk of %s", x.Decision, f.Slug), store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}}); err != nil {
			return res, err
		}
	}
	return res, nil
}

// ---- the speaker's edit link ----

// EditableSubmission finds the submission an edit link's token opens:
// of the form, not spam, while the form is open for edits.
func (s *Service) EditableSubmission(f model.Form, token string) (model.Submission, bool) {
	if token == "" || !model.FormEditable(f, s.Now()) {
		return model.Submission{}, false
	}
	key := model.EditKey(token)
	for _, x := range s.store.Data().CRM.Submissions {
		if x.FormID == f.ID && (x.EditKey == key || x.MailEditKey == key) && x.Status != model.SubmissionSpam {
			return x, true
		}
	}
	return model.Submission{}, false
}

// EditSubmission replaces a submission's answers through its edit link
// until the deadline: the deal's title and custom fields follow the new
// answers, new co-speakers join the deal, and a note on the deal says what
// changed. The reviews stay.
func (s *Service) EditSubmission(_ context.Context, f model.Form, token string, answers map[string]any) (model.Submission, error) {
	s.crm.submitMu.Lock()
	defer s.crm.submitMu.Unlock()
	x, ok := s.EditableSubmission(f, token)
	if !ok {
		return x, NotFound("submission", "edit link")
	}
	d := s.store.Data()
	now := s.Now()
	at := now.UTC().Format(time.RFC3339)
	var changed []string
	for _, ff := range f.Fields {
		if ff.Type == model.FieldHidden {
			continue
		}
		if answerText(x.Answers[ff.Key]) != answerText(answers[ff.Key]) {
			label := ff.Label
			if label == "" {
				label = ff.Key
			}
			changed = append(changed, label)
		}
	}
	x.Answers, x.EditedAt = answers, at
	ch := store.Change{}
	if x.DealID != "" && x.RepeatOf == "" && !x.FromDeal { // a proposal's deal stays as Pipedrive has it
		for _, dl := range d.CRM.Deals {
			if dl.ID != x.DealID {
				continue
			}
			plan := model.PlanSubmission(f, answers, x.UTM, d, now)
			m := newFieldMerger(d)
			title, fields := model.DealAnswers(f, answers)
			dl.Fields = m.merge(model.EntityDeal, dl.Fields, fields)
			if title != "" {
				dl.Title = title
			}
			for _, cp := range plan.CoSpeakers {
				id := cp.Person.ID
				if cp.New {
					cp.Person.ID = newID(now)
					id = cp.Person.ID
					ch.People = append(ch.People, cp.Person)
					if x.Created == nil {
						x.Created = &model.SubmissionCreated{}
					}
					x.Created.CoSpeakers = append(x.Created.CoSpeakers, id)
				}
				if !slices.Contains(dl.PersonIDs, id) {
					dl.PersonIDs = append(dl.PersonIDs, id)
				}
			}
			dl.UpdatedAt = at
			ch.CRM.Deals = []model.Deal{dl}
			if fs, added := m.result(); len(added) > 0 {
				ch.CRM.Fields = &fs
			}
			if len(changed) > 0 {
				n := model.Note{ID: newID(now), Body: "The speaker edited the proposal through the edit link: " + strings.Join(changed, ", ") + ".",
					By: model.FormBy, At: at, DealID: dl.ID, CompanyID: dl.CompanyID}
				if x.PersonID != "" {
					n.PersonIDs = []string{x.PersonID}
				}
				ch.CRM.Notes = []model.Note{n}
			}
			if x.Created != nil && x.Created.Deal {
				// The edit is the speaker's own: undoing a spam mark may
				// still remove the deal.
				x.Created.DealPrint = model.RecordPrint(dl)
			}
		}
	}
	ch.CRM.Submissions = []model.Submission{x}
	if err := s.store.Apply(model.FormBy, "form "+f.Slug+": the speaker edited a submission", ch); err != nil {
		return x, err
	}
	return x, nil
}
