package service

import (
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Deals and leads: create, edit, move between stages, win, lose, reopen,
// convert a lead, delete. Design: docs/design/crm.md, "Deal".

// DealInput is a deal's editable fields; nil leaves a field as it is and
// "" clears it. The pipeline, the stage and the status are set on
// creation only: afterwards a deal moves, is won, lost, reopened or
// converted.
type DealInput struct {
	Title           *string   `json:"title,omitempty"`
	CompanyID       *string   `json:"company_id,omitempty"`
	PersonIDs       *[]string `json:"person_ids,omitempty" jsonschema:"the people on the deal"`
	PrimaryPersonID *string   `json:"primary_person_id,omitempty" jsonschema:"the main contact, one of person_ids; the first when empty"`
	// PersonRoles replaces the roles of the deal's people.
	PersonRoles *map[string][]string `json:"person_roles,omitempty" jsonschema:"roles by person id: decision_maker, champion, technical, finance, user"`
	// On creation only.
	PipelineID string `json:"pipeline_id,omitempty" jsonschema:"on creation: the pipeline; the first pipeline when empty and the deal is open"`
	StageID    string `json:"stage_id,omitempty" jsonschema:"on creation: the stage; the pipeline's first working stage when empty"`
	Status     string `json:"status,omitempty" jsonschema:"on creation: lead (not qualified, outside the pipelines) or open; open when a pipeline is named, else lead"`

	Owner          *string           `json:"owner,omitempty" jsonschema:"the login responsible; the creator by default"`
	Amount         *float64          `json:"amount,omitempty" jsonschema:"the value; with line items it is their total"`
	Currency       *string           `json:"currency,omitempty" jsonschema:"three letters, e.g. EUR; the report currency when empty"`
	Items          *[]model.LineItem `json:"items,omitempty" jsonschema:"line items: product (from the products list), quantity, unit_price, discount_pct, billing"`
	Billing        *string           `json:"billing,omitempty" jsonschema:"one_time, monthly or annual"`
	ContractMonths *int              `json:"contract_months,omitempty"`
	Probability    *int              `json:"probability,omitempty" jsonschema:"the owner's own 0 to 100; -1 clears it (the stage's applies)"`
	Forecast       *string           `json:"forecast,omitempty" jsonschema:"pipeline, best_case, commit, omitted; empty derives it from the probability"`
	ExpectedClose  *string           `json:"expected_close,omitempty" jsonschema:"YYYY-MM-DD"`
	DealType       *string           `json:"deal_type,omitempty" jsonschema:"from the deal types list"`
	Source         *string           `json:"source,omitempty" jsonschema:"from the sources list"`
	SourceDetail   *string           `json:"source_detail,omitempty"`
	UTM            *model.UTM        `json:"utm,omitempty"`
	PartnerCompany *string           `json:"partner_company_id,omitempty" jsonschema:"the partner or integrator the deal goes through"`
	Competitors    *[]string         `json:"competitors,omitempty"`
	Labels         *[]string         `json:"labels,omitempty"`
	NextStep       *string           `json:"next_step,omitempty"`
	NextStepAt     *string           `json:"next_step_at,omitempty" jsonschema:"YYYY-MM-DD"`
	// BaseVersion is the version of the deal the edit was made on (the
	// If-Match header does the same); empty skips the check.
	BaseVersion string `json:"base_version,omitempty" jsonschema:"the deal's version the edit was made on; a field someone else changed since is a conflict"`
	// Fields sets custom field values by key; null clears one.
	Fields map[string]any `json:"fields,omitempty" jsonschema:"custom field values by key; null clears one"`
}

func (s *Service) deal(d model.Dataset, id string) (model.Deal, error) {
	for _, x := range d.CRM.Deals {
		if x.ID == id {
			return x, nil
		}
	}
	return model.Deal{}, NotFound("deal", id)
}

func cleanStrings(xs []string) []string {
	var out []string
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func (in DealInput) apply(x *model.Deal) {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&x.Title, in.Title)
	set(&x.CompanyID, in.CompanyID)
	if in.PersonIDs != nil {
		x.PersonIDs = cleanStrings(*in.PersonIDs)
	}
	set(&x.PrimaryPersonID, in.PrimaryPersonID)
	if in.PersonRoles != nil {
		x.PersonRoles = *in.PersonRoles
	}
	set(&x.Owner, in.Owner)
	if in.Amount != nil {
		x.Amount = *in.Amount
	}
	if in.Currency != nil {
		x.Currency = strings.ToUpper(strings.TrimSpace(*in.Currency))
	}
	if in.Items != nil {
		x.Items = append([]model.LineItem(nil), *in.Items...)
	}
	if in.Billing != nil {
		x.Billing = model.Billing(strings.TrimSpace(*in.Billing))
	}
	if in.ContractMonths != nil {
		x.ContractMonths = *in.ContractMonths
	}
	if in.Probability != nil {
		if *in.Probability < 0 {
			x.Probability = nil
		} else {
			p := *in.Probability
			x.Probability = &p
		}
	}
	if in.Forecast != nil {
		x.Forecast = model.Forecast(strings.TrimSpace(*in.Forecast))
	}
	set(&x.ExpectedClose, in.ExpectedClose)
	set(&x.DealType, in.DealType)
	set(&x.Source, in.Source)
	set(&x.SourceDetail, in.SourceDetail)
	if in.UTM != nil {
		x.UTM = *in.UTM
	}
	set(&x.PartnerCompanyID, in.PartnerCompany)
	if in.Competitors != nil {
		x.Competitors = cleanStrings(*in.Competitors)
	}
	if in.Labels != nil {
		x.Labels = cleanStrings(*in.Labels)
	}
	set(&x.NextStep, in.NextStep)
	set(&x.NextStepAt, in.NextStepAt)
}

// checkLineItems validates a deal's line items (trimming their product
// names) against the list of products, when there is one.
func checkLineItems(lists model.Lists, items []model.LineItem) error {
	products := map[string]bool{}
	for _, p := range lists.Products {
		products[p.Name] = true
	}
	for i := range items {
		li := &items[i]
		li.Product = strings.TrimSpace(li.Product)
		switch {
		case li.Product == "":
			return invalid("line item %d needs a product", i+1)
		case len(products) > 0 && !products[li.Product]:
			return invalid("\"%s\" is not in the list of products.", li.Product)
		case li.Quantity <= 0:
			return invalid("The quantity of %s must be above zero.", li.Product)
		case li.UnitPrice < 0:
			return invalid("The price of %s cannot be negative.", li.Product)
		case li.DiscountPct < 0 || li.DiscountPct > 100:
			return invalid("The discount on %s must be between 0 and 100 percent.", li.Product)
		case !validBilling(li.Billing):
			return invalid("The billing of %s must be one-time, monthly or annual, not \"%s\".", li.Product, li.Billing)
		}
	}
	return nil
}

// checkDeal validates a deal against the records and the lists, and
// recomputes the amount from the line items.
func checkDeal(d model.Dataset, x *model.Deal) error {
	lists := d.CRM.Config.Lists
	if x.Title == "" {
		return invalid("a deal needs a title")
	}
	if x.CompanyID == "" && len(x.PersonIDs) == 0 {
		return invalid("A deal needs a company or a person.")
	}
	if x.CompanyID != "" {
		if _, ok := findCompany(d, x.CompanyID); !ok {
			return NotFound("company", x.CompanyID)
		}
	}
	if err := knownIDs(d, nil, x.PersonIDs); err != nil {
		return err
	}
	roles, err := model.CleanPersonRoles(x.PersonRoles, x.PersonIDs)
	if err != nil {
		return invalid("%v", err)
	}
	x.PersonRoles = roles
	switch {
	case x.PrimaryPersonID == "" && len(x.PersonIDs) > 0:
		x.PrimaryPersonID = x.PersonIDs[0]
	case x.PrimaryPersonID != "" && !slices.Contains(x.PersonIDs, x.PrimaryPersonID):
		return invalid("The main contact must be one of the deal's people.")
	}
	if !slices.Contains(model.DealStatuses, x.Status) {
		return invalid("A deal is a lead, open, won or lost; \"%s\" is not one of these.", x.Status)
	}
	if x.Status == model.DealLead {
		if x.PipelineID != "" || x.StageID != "" {
			return invalid("A lead is not on a pipeline yet. Convert it into a deal to place it on one.")
		}
	} else {
		p, ok := d.CRM.Config.Pipeline(x.PipelineID)
		if !ok {
			return NotFound("pipeline", x.PipelineID)
		}
		if _, _, ok := p.Stage(x.StageID); !ok {
			return NotFound("stage", x.StageID)
		}
	}
	if err := checkLineItems(lists, x.Items); err != nil {
		return err
	}
	if t, ok := x.ItemsTotal(); ok {
		x.Amount = math.Round(t*100) / 100
	}
	switch {
	case x.Amount < 0:
		return invalid("The amount cannot be negative.")
	case x.Currency == "" && x.Amount != 0:
		x.Currency = d.Settings.Normalized().Currency
	}
	switch {
	case x.Currency != "" && !currencyRe.MatchString(x.Currency):
		return invalid("The currency must be a three-letter code such as EUR.")
	case !validBilling(x.Billing):
		return invalid("The billing must be one-time, monthly or annual, not \"%s\".", x.Billing)
	case x.ContractMonths < 0:
		return invalid("The contract term cannot be negative.")
	case x.Probability != nil && (*x.Probability < 0 || *x.Probability > 100):
		return invalid("The probability must be between 0 and 100 percent.")
	case x.Forecast != "" && !slices.Contains([]model.Forecast{model.ForecastPipeline, model.ForecastBestCase, model.ForecastCommit, model.ForecastOmitted}, x.Forecast):
		return invalid("The forecast must be pipeline, best case, commit or omitted, not \"%s\".", x.Forecast)
	case x.ExpectedClose != "" && !isDay(x.ExpectedClose):
		return invalid("The expected close date is not a date. Pick it again.")
	case x.NextStepAt != "" && !isDay(x.NextStepAt):
		return invalid("The date of the next step is not a date. Pick it again.")
	case x.DealType != "" && !slices.Contains(lists.DealTypes, x.DealType):
		return invalid("\"%s\" is not in the list of deal types (%s).", x.DealType, strings.Join(lists.DealTypes, ", "))
	case x.Source != "" && !slices.Contains(lists.Sources, x.Source):
		return invalid("\"%s\" is not in the list of sources (%s).", x.Source, strings.Join(lists.Sources, ", "))
	case x.PartnerCompanyID != "" && x.PartnerCompanyID == x.CompanyID:
		return invalid("The partner must be a different company from the customer.")
	}
	if x.PartnerCompanyID != "" {
		if _, ok := findCompany(d, x.PartnerCompanyID); !ok {
			return NotFound("company", x.PartnerCompanyID)
		}
	}
	return nil
}

// firstOpenStage is a pipeline's first working stage.
func firstOpenStage(p model.Pipeline) (model.Stage, bool) {
	for _, st := range p.Stages {
		if st.IsKind(model.StageOpen) {
			return st, true
		}
	}
	return model.Stage{}, false
}

// firstPipeline is the first live pipeline in order.
func firstPipeline(d model.Dataset) (model.Pipeline, bool) {
	ps := append([]model.Pipeline(nil), d.CRM.Config.Pipelines...)
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].Order < ps[j].Order })
	for _, p := range ps {
		if !p.Archived {
			return p, true
		}
	}
	return model.Pipeline{}, false
}

// place resolves a pipeline and a stage for an open deal: the first live
// pipeline and its first working stage by default.
func place(d model.Dataset, pipelineID, stageID string) (model.Pipeline, model.Stage, error) {
	var p model.Pipeline
	var ok bool
	if pipelineID == "" {
		if p, ok = firstPipeline(d); !ok {
			return p, model.Stage{}, errf(http.StatusPreconditionFailed, "noPipeline", "There is no pipeline yet. An administrator can add one in Settings.")
		}
	} else if p, ok = d.CRM.Config.Pipeline(pipelineID); !ok {
		return p, model.Stage{}, NotFound("pipeline", pipelineID)
	}
	if stageID == "" {
		st, ok := firstOpenStage(p)
		if !ok {
			return p, st, invalid("The pipeline %s has no stage for deals in progress.", p.Name)
		}
		return p, st, nil
	}
	st, _, ok := p.Stage(stageID)
	if !ok {
		return p, st, NotFound("stage", stageID)
	}
	return p, st, nil
}

// enter puts a deal into a stage: its history, and the status the stage's
// kind gives.
func (s *Service) enter(x *model.Deal, p model.Pipeline, st model.Stage, actor string) {
	now := s.stamp()
	x.PipelineID, x.StageID = p.ID, st.ID
	x.StageHistory = append(x.StageHistory, model.StageEntry{PipelineID: p.ID, StageID: st.ID, At: now, By: actor})
	switch {
	case st.IsKind(model.StageWon):
		x.Status, x.WonAt = model.DealWon, now
		x.LostAt, x.LostReason, x.LostNote = "", "", ""
	case st.IsKind(model.StageLost):
		x.Status, x.LostAt = model.DealLost, now
		x.WonAt = ""
	default:
		x.Status = model.DealOpen
		x.WonAt, x.LostAt, x.LostReason, x.LostNote = "", "", "", ""
	}
}

// CreateDeal opens a deal or a lead.
func (s *Service) CreateDeal(actor string, in DealInput) (model.DealView, error) {
	d := s.store.Data()
	x := model.Deal{ID: newID(s.Now()), Owner: actor, CreatedAt: s.stamp(), CreatedBy: actor}
	x.UpdatedAt = x.CreatedAt
	in.apply(&x)
	status := model.DealStatus(strings.TrimSpace(in.Status))
	if status == "" {
		status = model.DealOpen
		if in.PipelineID == "" && in.StageID == "" {
			status = model.DealLead
		}
	}
	switch status {
	case model.DealLead:
		x.Status = model.DealLead
	case model.DealOpen:
		p, st, err := place(d, in.PipelineID, in.StageID)
		if err != nil {
			return model.DealView{}, err
		}
		if !st.IsKind(model.StageOpen) {
			return model.DealView{}, invalid("A new deal must start in a stage for deals in progress.")
		}
		s.enter(&x, p, st, actor)
	default:
		return model.DealView{}, invalid("A new deal starts as a lead or as an open deal.")
	}
	var err error
	if x.Fields, err = applyFieldValues(d, model.EntityDeal, nil, in.Fields); err != nil {
		return model.DealView{}, err
	}
	if miss := missingRequired(d, model.EntityDeal, x.Fields); len(miss) > 0 {
		return model.DealView{}, invalid("Fill in the required fields: %s.", strings.Join(miss, ", "))
	}
	if err := checkDeal(d, &x); err != nil {
		return model.DealView{}, err
	}
	v := s.versioned(d, x)
	if err := s.store.Apply(actor, "add deal "+x.Title, store.Change{CRM: store.CRMChange{Deals: []model.Deal{x}}}); err != nil {
		return v, err
	}
	s.emit(dealEvent("deal.created", "New deal "+v.Title, actor, v))
	return v, nil
}

func (s *Service) dealView(d model.Dataset, x model.Deal) model.DealView {
	return model.DeriveDeal(x, d.CRM.Config, d.Settings, s.dayNow())
}

// dealEdit changes a deal as one read-modify-write (editRecord): f changes
// x and returns the commit summary, "" when there is nothing to write.
func (s *Service) dealEdit(actor, id, base string, f func(d model.Dataset, x *model.Deal) (string, error)) (model.DealView, error) {
	x, d, err := editRecord(s, actor, recordEdit[model.Deal]{Kind: store.KindDeal, ID: id, Base: base, Find: s.deal,
		Apply: func(d model.Dataset, x *model.Deal) (store.Change, string, error) {
			summary, err := f(d, x)
			if err != nil || summary == "" {
				return store.Change{}, "", err
			}
			x.UpdatedAt = s.stamp()
			model.FixFX(x, d.Settings)
			return store.Change{CRM: store.CRMChange{Deals: []model.Deal{*x}}}, summary, nil
		},
		View: func(d model.Dataset, x model.Deal) any { return s.versioned(d, x) }})
	if err != nil {
		return model.DealView{}, err
	}
	return s.versioned(d, x), nil
}

// versioned is a deal's view with its version: the answer of the routes
// that read or write one deal. Lists leave the version out, as it costs an
// encoding per deal; a page that edits a deal reads it by id.
func (s *Service) versioned(d model.Dataset, x model.Deal) model.DealView {
	x.Version = store.Version(x)
	return s.dealView(d, x)
}

// UpdateDeal edits a deal's fields. An edit made on an older version
// (in.BaseVersion) is merged field by field or refused with a conflict.
func (s *Service) UpdateDeal(actor, id string, in DealInput) (model.DealView, error) {
	return s.dealEdit(actor, id, in.BaseVersion, func(d model.Dataset, x *model.Deal) (string, error) {
		if (in.PipelineID != "" && in.PipelineID != x.PipelineID) || (in.StageID != "" && in.StageID != x.StageID) {
			return "", invalid("To change a deal's stage, move it to another stage.")
		}
		if in.Status != "" && model.DealStatus(in.Status) != x.Status {
			return "", invalid("To change a deal's status, mark it won or lost, reopen it or convert the lead.")
		}
		in.apply(x)
		var err error
		if x.Fields, err = applyFieldValues(d, model.EntityDeal, x.Fields, in.Fields); err != nil {
			return "", err
		}
		if err := checkDeal(d, x); err != nil {
			return "", err
		}
		return "edit deal " + x.Title, nil
	})
}

// DealMoveInput is where a deal moves; a lost stage needs a lost reason.
type DealMoveInput struct {
	PipelineID string `json:"pipeline_id,omitempty" jsonschema:"the pipeline; the deal's own when empty"`
	StageID    string `json:"stage_id"`
	LostReason string `json:"lost_reason,omitempty" jsonschema:"for a lost stage: from the lost reasons list"`
	LostNote   string `json:"lost_note,omitempty"`
}

func checkLostReason(d model.Dataset, reason string) error {
	if !slices.Contains(d.CRM.Config.Lists.LostReasons, reason) {
		return invalid("Choose the reason for the loss from the list: %s.", strings.Join(d.CRM.Config.Lists.LostReasons, ", "))
	}
	return nil
}

// MoveDeal moves a deal to a stage; a won or lost stage closes it, a
// working one opens it again. A lead moved into a pipeline is converted.
func (s *Service) MoveDeal(actor, id string, in DealMoveInput) (model.DealView, error) {
	moved := false
	v, err := s.dealEdit(actor, id, "", func(d model.Dataset, x *model.Deal) (string, error) {
		pid := in.PipelineID
		if pid == "" {
			pid = x.PipelineID
		}
		if in.StageID == "" {
			return "", invalid("Choose the stage to move the deal to.")
		}
		p, st, err := place(d, pid, in.StageID)
		if err != nil {
			return "", err
		}
		if p.ID == x.PipelineID && st.ID == x.StageID {
			return "", nil
		}
		if st.IsKind(model.StageLost) {
			if err := checkLostReason(d, in.LostReason); err != nil {
				return "", err
			}
		}
		s.enter(x, p, st, actor)
		if st.IsKind(model.StageLost) {
			x.LostReason, x.LostNote = in.LostReason, strings.TrimSpace(in.LostNote)
		}
		moved = true
		return "move deal " + x.Title + " to " + st.Name, nil
	})
	if err == nil && moved {
		s.emit(dealEvent("deal.moved", v.Title+" moved to "+v.StageName, actor, v))
		if v.Status == model.DealWon {
			s.emit(dealEvent("deal.won", v.Title+" won", actor, v))
		}
	}
	return v, err
}

// terminal finds a pipeline's first stage of a kind.
func terminal(p model.Pipeline, k model.StageKind) (model.Stage, bool) {
	for _, st := range p.Stages {
		if st.IsKind(k) {
			return st, true
		}
	}
	return model.Stage{}, false
}

// WinDeal closes an open deal as won; a pipeline with a won stage takes it
// there.
func (s *Service) WinDeal(actor, id string) (model.DealView, error) {
	return s.dealEdit(actor, id, "", func(d model.Dataset, x *model.Deal) (string, error) {
		if x.Status != model.DealOpen {
			return "", errf(http.StatusConflict, "dealNotOpen", "Only an open deal can be marked won; this one is %s.", dealState(x.Status))
		}
		p, _ := d.CRM.Config.Pipeline(x.PipelineID)
		if st, ok := terminal(p, model.StageWon); ok {
			s.enter(x, p, st, actor)
		} else {
			x.Status, x.WonAt = model.DealWon, s.stamp()
		}
		return "win deal " + x.Title, nil
	})
}

// LoseInput is why a deal was lost.
type LoseInput struct {
	Reason string `json:"reason" jsonschema:"from the lost reasons list"`
	Note   string `json:"note,omitempty"`
}

// LoseDeal closes an open deal or a lead as lost, with a reason from the
// list; a pipeline with a lost stage takes it there.
func (s *Service) LoseDeal(actor, id string, in LoseInput) (model.DealView, error) {
	return s.dealEdit(actor, id, "", func(d model.Dataset, x *model.Deal) (string, error) {
		if x.Status != model.DealOpen && x.Status != model.DealLead {
			return "", errf(http.StatusConflict, "dealNotOpen", "Only an open deal or a lead can be marked lost; this one is %s.", dealState(x.Status))
		}
		if err := checkLostReason(d, in.Reason); err != nil {
			return "", err
		}
		p, ok := d.CRM.Config.Pipeline(x.PipelineID)
		if st, has := terminal(p, model.StageLost); ok && has {
			s.enter(x, p, st, actor)
		} else {
			x.Status, x.LostAt, x.WonAt = model.DealLost, s.stamp(), ""
		}
		x.LostReason, x.LostNote = in.Reason, strings.TrimSpace(in.Note)
		return "lose deal " + x.Title, nil
	})
}

// ReopenDeal opens a won or lost deal again: back to the working stage it
// was in last (else the pipeline's first); a lost lead becomes a lead.
func (s *Service) ReopenDeal(actor, id string) (model.DealView, error) {
	return s.dealEdit(actor, id, "", func(d model.Dataset, x *model.Deal) (string, error) {
		if x.Status != model.DealWon && x.Status != model.DealLost {
			return "", errf(http.StatusConflict, "dealNotClosed", "Only a won or lost deal can be reopened; this one is %s.", dealState(x.Status))
		}
		p, ok := d.CRM.Config.Pipeline(x.PipelineID)
		if !ok {
			x.Status, x.PipelineID, x.StageID = model.DealLead, "", ""
			x.WonAt, x.LostAt, x.LostReason, x.LostNote = "", "", "", ""
			return "reopen lead " + x.Title, nil
		}
		if cur, _, ok := p.Stage(x.StageID); ok && cur.IsKind(model.StageOpen) {
			x.Status = model.DealOpen
			x.WonAt, x.LostAt, x.LostReason, x.LostNote = "", "", "", ""
			return "reopen deal " + x.Title, nil
		}
		target, found := model.Stage{}, false
		for i := len(x.StageHistory) - 1; i >= 0 && !found; i-- {
			h := x.StageHistory[i]
			if h.PipelineID != "" && h.PipelineID != p.ID {
				continue
			}
			if st, _, ok := p.Stage(h.StageID); ok && st.IsKind(model.StageOpen) {
				target, found = st, true
			}
		}
		if !found {
			if target, found = firstOpenStage(p); !found {
				return "", invalid("The pipeline %s has no stage for deals in progress.", p.Name)
			}
		}
		s.enter(x, p, target, actor)
		return "reopen deal " + x.Title, nil
	})
}

// ConvertLead qualifies a lead into an open deal in a pipeline and stage
// (the first pipeline's first working stage by default).
func (s *Service) ConvertLead(actor, id, pipelineID, stageID string) (model.DealView, error) {
	return s.dealEdit(actor, id, "", func(d model.Dataset, x *model.Deal) (string, error) {
		if x.Status != model.DealLead {
			return "", errf(http.StatusConflict, "notALead", "Only a lead can be converted into a deal; this one is %s.", dealState(x.Status))
		}
		p, st, err := place(d, pipelineID, stageID)
		if err != nil {
			return "", err
		}
		if !st.IsKind(model.StageOpen) {
			return "", invalid("A lead must be converted into a stage for deals in progress.")
		}
		s.enter(x, p, st, actor)
		return "convert lead " + x.Title, nil
	})
}

// DeleteDeal removes a deal. Its activities, notes, mail and files stay on
// the company and the people; a company handed over into this deal comes
// back into the rotation.
func (s *Service) DeleteDeal(actor, id string) error {
	d := s.store.Data()
	x, err := s.deal(d, id)
	if err != nil {
		return err
	}
	ch := store.Change{CRM: store.CRMChange{DeleteDeals: []string{id}}}
	for _, a := range d.CRM.Activities {
		if a.DealID == id {
			a.DealID = ""
			ch.CRM.Activities = append(ch.CRM.Activities, a)
		}
	}
	for _, n := range d.CRM.Notes {
		if n.DealID == id {
			n.DealID = ""
			if n.CompanyID == "" && len(n.PersonIDs) == 0 {
				n.CompanyID, n.PersonIDs = x.CompanyID, x.PersonIDs
			}
			ch.CRM.Notes = append(ch.CRM.Notes, n)
		}
	}
	for _, m := range d.CRM.Mail {
		if m.DealID == id {
			m.DealID = ""
			ch.CRM.Mail = append(ch.CRM.Mail, m)
		}
	}
	for _, f := range d.CRM.Files {
		if f.DealID == id {
			f.DealID = ""
			if f.CompanyID == "" && len(f.PersonIDs) == 0 {
				f.CompanyID, f.PersonIDs = x.CompanyID, x.PersonIDs
			}
			ch.CRM.Files = append(ch.CRM.Files, f)
		}
	}
	for _, c := range d.Companies {
		if c.Pipedrive != nil && c.Pipedrive.CRMDealID == id {
			if c.Pipedrive.DealID == 0 && c.Pipedrive.OrgID == 0 {
				c.Pipedrive = nil
			} else {
				l := *c.Pipedrive
				l.CRMDealID = ""
				c.Pipedrive = &l
			}
			ch.Companies = append(ch.Companies, c)
		}
	}
	return s.applyUndoable(actor, "delete deal "+x.Title, undoMeta{model.UndoDelete, "deal", id, x.Title}, d, ch)
}

// DealFilter narrows the deal list; empty fields match everything.
type DealFilter struct {
	Status     string `json:"status,omitempty" jsonschema:"lead, open, won or lost"`
	PipelineID string `json:"pipeline_id,omitempty"`
	StageID    string `json:"stage_id,omitempty"`
	Owner      string `json:"owner,omitempty"`
	CompanyID  string `json:"company_id,omitempty"`
	PersonID   string `json:"person_id,omitempty"`
	Query      string `json:"q,omitempty" jsonschema:"a case-insensitive substring of the title"`
	Stale      bool   `json:"stale,omitempty" jsonschema:"only open deals rotting in their stage or past the expected close"`
	Due        bool   `json:"due,omitempty" jsonschema:"only open deals whose next step is due today or overdue"`
	Limit      int    `json:"limit,omitempty" jsonschema:"at most this many, newest first; 0 is all"`
	// Proposals lists the talk proposals too (deals of a pipeline of kind
	// cfp). Without it they are left out unless the filter points at
	// records: a pipeline, a stage, ids, a company, a person or a title.
	Proposals bool `json:"proposals,omitempty" jsonschema:"also the talk proposals, the deals of pipelines of kind cfp; without it they are left out unless pipeline_id, stage_id, ids, company_id, person_id or q is given"`
	// IDs keeps only these deals (a dashboard's drill-down); empty keeps all.
	IDs []string `json:"ids,omitempty" jsonschema:"only these deal ids"`
}

// Deals lists the deals with their derived numbers, newest first.
func (s *Service) Deals(f DealFilter) ([]model.DealView, error) {
	if f.Status != "" && !slices.Contains(model.DealStatuses, model.DealStatus(f.Status)) {
		return nil, invalid("A deal is a lead, open, won or lost; \"%s\" is not one of these.", f.Status)
	}
	q := model.Fold(strings.TrimSpace(f.Query))
	var only map[string]bool
	if len(f.IDs) > 0 {
		only = map[string]bool{}
		for _, id := range f.IDs {
			only[id] = true
		}
	}
	sales := !f.Proposals && f.PipelineID == "" && f.StageID == "" && f.CompanyID == "" && f.PersonID == "" && q == "" && only == nil
	out := []model.DealView{}
	for _, x := range s.CRM().Deals {
		switch {
		case sales && x.Proposal:
			continue
		case only != nil && !only[x.ID]:
			continue
		case f.Status != "" && string(x.Status) != f.Status,
			f.PipelineID != "" && x.PipelineID != f.PipelineID,
			f.StageID != "" && x.StageID != f.StageID,
			f.Owner != "" && x.Owner != f.Owner,
			f.CompanyID != "" && x.CompanyID != f.CompanyID && x.PartnerCompanyID != f.CompanyID,
			f.PersonID != "" && !slices.Contains(x.PersonIDs, f.PersonID),
			q != "" && !strings.Contains(model.Fold(x.Title), q),
			f.Stale && !x.Rotting && !x.PastExpectedClose,
			f.Due && !x.NextStepDue:
			continue
		}
		out = append(out, x)
		if f.Limit > 0 && len(out) == f.Limit {
			break
		}
	}
	return out, nil
}

// Deal is one deal with its derived numbers.
func (s *Service) Deal(id string) (model.DealView, error) {
	d := s.store.Data()
	x, err := s.deal(d, id)
	if err != nil {
		return model.DealView{}, err
	}
	return s.versioned(d, x), nil
}
