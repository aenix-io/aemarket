package service

import (
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Talk proposals that arrive as deals become submissions of a form: chosen
// ones on request (ImportProposals), and the new ones of the pipeline a form
// names by themselves (importNewProposals, a step of the reminders loop).
// Nothing is written to Pipedrive, and the deals stay as they are. Design:
// docs/design/crm.md, "Talk proposals that arrive as deals".

// ProposalImportInput says which deals to bring into a form.
type ProposalImportInput struct {
	DealIDs    []string `json:"deal_ids,omitempty" jsonschema:"these deals"`
	PipelineID string   `json:"pipeline_id,omitempty" jsonschema:"every deal of this pipeline; without deal_ids and pipeline_id, of the form's source pipeline"`
	DryRun     bool     `json:"dry_run,omitempty" jsonschema:"only report what would be created"`
}

// What importing a deal does.
const (
	ProposalCreate = "create" // a submission of the form
	ProposalHold   = "hold"   // a submission held for review: it looks like a test or a duplicate
	ProposalSkip   = "skip"   // the deal is a submission already
)

// ProposalImportItem is what happens to one deal. It never names the
// speaker: the person who brings proposals in may score them too.
type ProposalImportItem struct {
	DealID       string   `json:"deal_id"`
	Title        string   `json:"title"`
	At           string   `json:"at,omitempty"`
	Action       string   `json:"action"`
	SubmissionID string   `json:"submission_id,omitempty"`
	Missing      []string `json:"missing,omitempty"`  // required questions without an answer
	Suspect      []string `json:"suspect,omitempty"`  // why it looks like a test or a duplicate
	Warnings     []string `json:"warnings,omitempty"` // answers that do not fit the form
}

// ProposalImport is what an import did, or with DryRun would do.
type ProposalImport struct {
	DryRun  bool                 `json:"dry_run"`
	Created int                  `json:"created"`
	Held    int                  `json:"held"`
	Skipped int                  `json:"skipped"`
	Items   []ProposalImportItem `json:"items"`
}

// ImportProposals turns deals into submissions of a form: the answers from
// the deal, its main contact and its company, by the questions' maps_to;
// the time from the deal. A deal that is a submission already is skipped,
// so a second run creates nothing. One that looks like a test or a
// duplicate is held for review. Nobody is notified and no mail goes.
func (s *Service) ImportProposals(actor, ref string, in ProposalImportInput) (ProposalImport, error) {
	s.crm.submitMu.Lock()
	defer s.crm.submitMu.Unlock()
	res := ProposalImport{DryRun: in.DryRun, Items: []ProposalImportItem{}}
	d := s.store.Data()
	f, ok := formByRef(d, ref)
	if !ok {
		return res, NotFound("form", ref)
	}
	deals, err := chosenProposals(d, f, in)
	if err != nil {
		return res, err
	}
	have := map[string]string{}
	for _, x := range d.CRM.Submissions {
		if x.DealID != "" {
			have[x.DealID] = x.ID
		}
	}
	now := s.Now()
	reader := model.NewProposalReader(f, d)
	var put []model.Submission
	for _, dl := range deals {
		if id := have[dl.ID]; id != "" {
			res.Skipped++
			res.Items = append(res.Items, ProposalImportItem{DealID: dl.ID, At: dl.CreatedAt, Action: ProposalSkip, SubmissionID: id})
			continue
		}
		p := reader.Read(dl)
		it := ProposalImportItem{DealID: dl.ID, Title: model.TalkTitle(f, blindAnswers(f, p.Submission)), At: p.Submission.At,
			Action: ProposalCreate, Missing: p.Missing, Suspect: p.Suspect, Warnings: p.Warnings}
		if p.Submission.Status == model.SubmissionHeld {
			it.Action = ProposalHold
			res.Held++
		} else {
			res.Created++
		}
		if !in.DryRun {
			x := importedSubmission(p, now)
			it.SubmissionID = x.ID
			put = append(put, x)
		}
		res.Items = append(res.Items, it)
	}
	if len(put) == 0 {
		return res, nil
	}
	ch := store.Change{CRM: store.CRMChange{Submissions: put}}
	if f.SourcePipelineID != "" {
		f.SourceKnown = knowDeals(f.SourceKnown, put)
		ch.CRM.Forms = []model.Form{f}
	}
	return res, s.store.Apply(actor, fmt.Sprintf("form %s: %s from deals", f.Slug, countOf(len(put), "proposal", "proposals")), ch)
}

// chosenProposals are the deals an import names, oldest first.
func chosenProposals(d model.Dataset, f model.Form, in ProposalImportInput) ([]model.Deal, error) {
	pipeline := in.PipelineID
	if pipeline == "" && len(in.DealIDs) == 0 {
		pipeline = f.SourcePipelineID
	}
	if pipeline == "" && len(in.DealIDs) == 0 {
		return nil, invalid("Choose the deals or the pipeline the proposals come from.")
	}
	if _, ok := d.CRM.Config.Pipeline(pipeline); pipeline != "" && !ok {
		return nil, NotFound("pipeline", pipeline)
	}
	var out []model.Deal
	left := map[string]bool{}
	for _, id := range in.DealIDs {
		left[id] = true
	}
	for _, x := range d.CRM.Deals {
		if left[x.ID] || (pipeline != "" && x.PipelineID == pipeline) {
			delete(left, x.ID)
			out = append(out, x)
		}
	}
	for id := range left {
		return nil, NotFound("deal", id)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out, nil
}

func blindAnswers(f model.Form, x model.Submission) map[string]any {
	return model.BlindSubmission(f, x).Answers
}

// importedSubmission gives a proposal its id and marks it as processed: its
// person, company and deal are on record.
func importedSubmission(p model.Proposal, now time.Time) model.Submission {
	x := p.Submission
	x.ID, x.AppliedAt = newID(now), now.UTC().Format(time.RFC3339)
	return x
}

func knowDeals(known []string, xs []model.Submission) []string {
	out := slices.Clone(known)
	for _, x := range xs {
		if !slices.Contains(out, x.DealID) {
			out = append(out, x.DealID)
		}
	}
	return out
}

// setSource keeps what a form knows of its source pipeline over an edit.
// When the pipeline is named or changed, every deal it holds now counts as
// known: those are the initial import, brought in on request and without
// notifications; only the deals that come later are new.
func setSource(d model.Dataset, old model.Form, f *model.Form) {
	f.SourcePipelineID = strings.TrimSpace(f.SourcePipelineID)
	if f.SourcePipelineID == old.SourcePipelineID {
		f.SourceKnown = old.SourceKnown
		return
	}
	f.SourceKnown = nil
	for _, x := range d.CRM.Deals {
		if f.SourcePipelineID != "" && x.PipelineID == f.SourcePipelineID {
			f.SourceKnown = append(f.SourceKnown, x.ID)
		}
	}
}

// proposalsWaiting counts the deals of the form's source pipeline that are
// no submission yet.
func proposalsWaiting(d model.Dataset, f model.Form) int {
	if f.SourcePipelineID == "" {
		return 0
	}
	have := model.SubmittedDeals(d)
	n := 0
	for _, x := range d.CRM.Deals {
		if x.PipelineID == f.SourcePipelineID && !have[x.ID] {
			n++
		}
	}
	return n
}

// ImportNewProposals brings in the deals that arrived in the forms' source
// pipelines since the last look, and tells each form's notify list of every
// one. It returns how many came in.
func (s *Service) ImportNewProposals() (int, error) {
	s.crm.submitMu.Lock()
	defer s.crm.submitMu.Unlock()
	total := 0
	for _, f := range s.store.Data().CRM.Forms {
		d := s.store.Data() // two forms may read one pipeline: the first takes the deal
		deals := model.ProposalsToImport(f, d)
		if len(deals) == 0 {
			continue
		}
		now := s.Now()
		reader := model.NewProposalReader(f, d)
		ch := store.Change{}
		for _, dl := range deals {
			p := reader.Read(dl)
			x := importedSubmission(p, now)
			x.MailPending = model.SendsMail(f) // the receipt; a held one's waits for its release
			ch.CRM.Submissions = append(ch.CRM.Submissions, x)
			ch.CRM.Notifications = append(ch.CRM.Notifications, s.proposalNotifications(d, f, x, p, now)...)
		}
		f.SourceKnown = knowDeals(f.SourceKnown, ch.CRM.Submissions)
		ch.CRM.Forms = []model.Form{f}
		if err := s.store.Apply(model.FormBy, fmt.Sprintf("form %s: %s", f.Slug, countOf(len(deals), "new proposal", "new proposals")), ch); err != nil {
			return total, err
		}
		total += len(deals)
	}
	return total, nil
}

func (s *Service) importNewProposalsQuietly() {
	if _, err := s.ImportNewProposals(); err != nil {
		slog.Warn("forms: the new proposals were not brought in; will retry", "err", err)
	}
}

// proposalNotifications tell a form's notify list of a new proposal.
func (s *Service) proposalNotifications(d model.Dataset, f model.Form, x model.Submission, p model.Proposal, now time.Time) []model.Notification {
	opening := fmt.Sprintf("A new proposal for “%s” came through Pipedrive.", f.Title)
	subject := "Form " + f.Title
	if len(p.Suspect) > 0 {
		opening += fmt.Sprintf(" It is held for review (%s). Release it from Submissions → For review, or mark it as spam.", strings.Join(p.Suspect, ", "))
		subject = "The form “" + f.Title + "”: a proposal needs review"
	}
	if len(p.Missing) > 0 {
		opening += " Without an answer: " + strings.Join(p.Missing, ", ") + "."
	}
	var b strings.Builder
	b.WriteString(opening + "\n\n")
	writeAnswers(&b, f, x)
	who := ""
	if name, people := recordNames(d, x.CompanyID, []string{x.PersonID}); len(people) > 0 {
		who = ": " + people[0]
		fmt.Fprintf(&b, "\nPerson: %s %s\n", people[0], s.link("people", x.PersonID))
		if name != "" {
			fmt.Fprintf(&b, "Company: %s %s\n", name, s.link("companies", x.CompanyID))
		}
	}
	return s.notifyForm(d, f, x, formNotice{subject: subject + who, body: b.String(), opening: opening, blindSubject: subject}, now)
}
