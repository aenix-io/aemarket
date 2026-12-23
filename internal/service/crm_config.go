package service

import (
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The CRM's configuration: pipelines and their stages, custom field
// definitions, card layouts and the managed lists. Design:
// docs/design/crm.md, "Model".

// CRM is the CRM's view as it stands today.
func (s *Service) CRM() model.CRMView {
	d := s.store.Data()
	return model.DeriveCRM(d, d.Settings, s.dayNow())
}

// dayNow is today at midnight UTC, the moment the derivations count days
// from.
func (s *Service) dayNow() time.Time {
	t, _ := model.Day(s.Today())
	return t
}

// ---- pipelines and stages ----

// StageInput is a stage's editable fields; nil leaves a field as it is.
type StageInput struct {
	ID          string  `json:"id,omitempty" jsonschema:"the stage's id: empty for a new stage"`
	Name        *string `json:"name,omitempty"`
	Probability *int    `json:"probability,omitempty" jsonschema:"0 to 100"`
	RottingDays *int    `json:"rotting_days,omitempty" jsonschema:"a deal left in the stage longer is flagged; 0 is never"`
	Kind        *string `json:"kind,omitempty" jsonschema:"open (a working stage), won or lost (closes the deal)"`
	// KeyFields replaces the deal fields shown on top in this stage.
	KeyFields *[]string `json:"key_fields,omitempty" jsonschema:"up to five deal field keys shown on top of a deal in this stage"`
}

// PipelineInput is a pipeline's editable fields; Stages, when given,
// replaces the stages in that order (a stage with an id is kept and
// edited, one without is added, one left out is removed).
type PipelineInput struct {
	Name     *string       `json:"name,omitempty"`
	Order    *int          `json:"order,omitempty"`
	Archived *bool         `json:"archived,omitempty"`
	Kind     *string       `json:"kind,omitempty" jsonschema:"sales, or cfp for a pipeline of talk proposals, which the board, the forecast, the reports, the reminders and the counts then leave out"`
	Stages   *[]StageInput `json:"stages,omitempty"`
}

// applyKind sets the kind of a pipeline; sales is stored as none.
func (in PipelineInput) applyKind(p *model.Pipeline) error {
	if in.Kind == nil {
		return nil
	}
	k := model.PipelineKind(strings.TrimSpace(*in.Kind))
	if k == "sales" {
		k = ""
	}
	if !k.Valid() {
		return invalid("A pipeline is for sales or for talk proposals (cfp), not \"%s\".", *in.Kind)
	}
	p.Kind = k
	return nil
}

func (in StageInput) apply(st *model.Stage) error {
	if in.Name != nil {
		st.Name = strings.TrimSpace(*in.Name)
	}
	if in.Probability != nil {
		st.Probability = *in.Probability
	}
	if in.RottingDays != nil {
		st.RottingDays = *in.RottingDays
	}
	if in.KeyFields != nil {
		keys, err := model.CleanKeyFields(*in.KeyFields)
		if err != nil {
			return invalid("%v", err)
		}
		st.KeyFields = keys
	}
	if in.Kind != nil {
		st.Kind = model.StageKind(strings.TrimSpace(*in.Kind))
	}
	// An imported stage may carry "open" itself; empty is how open is kept.
	if st.Kind == model.StageOpen {
		st.Kind = ""
	}
	switch {
	case st.Name == "":
		return invalid("a stage needs a name")
	case st.Probability < 0 || st.Probability > 100:
		return invalid("A stage's probability must be between 0 and 100 percent.")
	case st.RottingDays < 0:
		return invalid("The number of days before a deal is rotting cannot be negative.")
	case st.Kind != "" && st.Kind != model.StageWon && st.Kind != model.StageLost:
		return invalid("A stage is for open, won or lost deals, not \"%s\".", st.Kind)
	}
	return nil
}

// countOf says a count with its noun: "1 deal", "2 deals".
func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// dealsIn counts the deals in a pipeline, or in one of its stages.
func dealsIn(d model.Dataset, pipelineID, stageID string) int {
	n := 0
	for _, x := range d.CRM.Deals {
		if x.PipelineID == pipelineID && (stageID == "" || x.StageID == stageID) {
			n++
		}
	}
	return n
}

func pipelineIndex(d model.Dataset, id string) (int, error) {
	for i, p := range d.CRM.Config.Pipelines {
		if p.ID == id {
			return i, nil
		}
	}
	return -1, NotFound("pipeline", id)
}

// applyStages replaces a pipeline's stages; a removed stage that holds
// deals is refused with the count.
func (s *Service) applyStages(d model.Dataset, p *model.Pipeline, ins []StageInput) error {
	if len(ins) == 0 {
		return invalid("a pipeline needs at least one stage")
	}
	have := map[string]model.Stage{}
	for _, st := range p.Stages {
		have[st.ID] = st
	}
	var out []model.Stage
	kept := map[string]bool{}
	for _, in := range ins {
		st := model.Stage{ID: newID(s.Now())}
		if in.ID != "" {
			old, ok := have[in.ID]
			if !ok {
				return NotFound("stage", in.ID)
			}
			if kept[in.ID] {
				return invalid("stage \"%s\" is listed twice", in.ID)
			}
			st = old
		}
		if err := in.apply(&st); err != nil {
			return err
		}
		kept[st.ID] = true
		out = append(out, st)
	}
	for _, st := range p.Stages {
		if !kept[st.ID] {
			if n := dealsIn(d, p.ID, st.ID); n > 0 {
				return errf(http.StatusConflict, "stageHasDeals", "The stage %s still holds %s. Move them to another stage first.", st.Name, countOf(n, "deal", "deals"))
			}
		}
	}
	p.Stages = out
	return nil
}

func (s *Service) putPipelines(actor, summary string, ps []model.Pipeline) error {
	return s.store.Apply(actor, summary, store.Change{CRM: store.CRMChange{Pipelines: &ps}})
}

// CreatePipeline adds a pipeline with its stages.
func (s *Service) CreatePipeline(actor string, in PipelineInput) (model.Pipeline, error) {
	d := s.store.Data()
	p := model.Pipeline{ID: newID(s.Now()), Order: len(d.CRM.Config.Pipelines) + 1}
	if in.Name != nil {
		p.Name = strings.TrimSpace(*in.Name)
	}
	if in.Order != nil {
		p.Order = *in.Order
	}
	if in.Archived != nil {
		p.Archived = *in.Archived
	}
	if err := in.applyKind(&p); err != nil {
		return p, err
	}
	if p.Name == "" {
		return p, invalid("a pipeline needs a name")
	}
	if in.Stages == nil {
		return p, invalid("a pipeline needs at least one stage")
	}
	if err := s.applyStages(d, &p, *in.Stages); err != nil {
		return p, err
	}
	ps := append(slices.Clip(d.CRM.Config.Pipelines), p)
	return p, s.putPipelines(actor, "add pipeline "+p.Name, ps)
}

// UpdatePipeline edits a pipeline and, when given, its stages.
func (s *Service) UpdatePipeline(actor, id string, in PipelineInput) (model.Pipeline, error) {
	d := s.store.Data()
	i, err := pipelineIndex(d, id)
	if err != nil {
		return model.Pipeline{}, err
	}
	p := d.CRM.Config.Pipelines[i]
	p.Stages = append([]model.Stage(nil), p.Stages...)
	if in.Name != nil {
		if p.Name = strings.TrimSpace(*in.Name); p.Name == "" {
			return p, invalid("a pipeline needs a name")
		}
	}
	if in.Order != nil {
		p.Order = *in.Order
	}
	if in.Archived != nil {
		p.Archived = *in.Archived
	}
	if err := in.applyKind(&p); err != nil {
		return p, err
	}
	if in.Stages != nil {
		if err := s.applyStages(d, &p, *in.Stages); err != nil {
			return p, err
		}
	}
	ps := d.CRM.Config.Pipelines
	ps[i] = p
	return p, s.putPipelines(actor, "edit pipeline "+p.Name, ps)
}

// DeletePipeline removes an empty pipeline; one with deals is refused with
// the count (archive it instead).
func (s *Service) DeletePipeline(actor, id string) error {
	d := s.store.Data()
	i, err := pipelineIndex(d, id)
	if err != nil {
		return err
	}
	p := d.CRM.Config.Pipelines[i]
	if n := dealsIn(d, id, ""); n > 0 {
		return errf(http.StatusConflict, "pipelineHasDeals", "The pipeline %s still holds %s. Move them or archive the pipeline.", p.Name, countOf(n, "deal", "deals"))
	}
	ps := slices.Delete(d.CRM.Config.Pipelines, i, i+1)
	return s.putPipelines(actor, "delete pipeline "+p.Name, ps)
}

// AddStage adds a stage to a pipeline at a position (0-based; past the
// end or negative appends).
func (s *Service) AddStage(actor, pipelineID string, in StageInput, position int) (model.Stage, error) {
	d := s.store.Data()
	i, err := pipelineIndex(d, pipelineID)
	if err != nil {
		return model.Stage{}, err
	}
	p := d.CRM.Config.Pipelines[i]
	st := model.Stage{ID: newID(s.Now())}
	in.ID = ""
	if err := in.apply(&st); err != nil {
		return st, err
	}
	stages := append([]model.Stage(nil), p.Stages...)
	if position < 0 || position > len(stages) {
		position = len(stages)
	}
	p.Stages = slices.Insert(stages, position, st)
	ps := d.CRM.Config.Pipelines
	ps[i] = p
	return st, s.putPipelines(actor, "add stage "+st.Name+" to "+p.Name, ps)
}

// UpdateStage edits one stage.
func (s *Service) UpdateStage(actor, pipelineID, stageID string, in StageInput) (model.Stage, error) {
	d := s.store.Data()
	i, err := pipelineIndex(d, pipelineID)
	if err != nil {
		return model.Stage{}, err
	}
	p := d.CRM.Config.Pipelines[i]
	_, j, ok := p.Stage(stageID)
	if !ok {
		return model.Stage{}, NotFound("stage", stageID)
	}
	p.Stages = append([]model.Stage(nil), p.Stages...)
	st := p.Stages[j]
	if err := in.apply(&st); err != nil {
		return st, err
	}
	p.Stages[j] = st
	ps := d.CRM.Config.Pipelines
	ps[i] = p
	return st, s.putPipelines(actor, "edit stage "+st.Name+" of "+p.Name, ps)
}

// DeleteStage removes a stage without deals; one with deals is refused with
// the count.
func (s *Service) DeleteStage(actor, pipelineID, stageID string) error {
	d := s.store.Data()
	i, err := pipelineIndex(d, pipelineID)
	if err != nil {
		return err
	}
	p := d.CRM.Config.Pipelines[i]
	st, j, ok := p.Stage(stageID)
	if !ok {
		return NotFound("stage", stageID)
	}
	if n := dealsIn(d, pipelineID, stageID); n > 0 {
		return errf(http.StatusConflict, "stageHasDeals", "The stage %s still holds %s. Move them to another stage first.", st.Name, countOf(n, "deal", "deals"))
	}
	if len(p.Stages) == 1 {
		return invalid("a pipeline keeps at least one stage")
	}
	p.Stages = slices.Delete(append([]model.Stage(nil), p.Stages...), j, j+1)
	ps := d.CRM.Config.Pipelines
	ps[i] = p
	return s.putPipelines(actor, "delete stage "+st.Name+" of "+p.Name, ps)
}

// ---- custom fields ----

// FieldInput is a field definition's editable fields; nil leaves a field
// as it is.
type FieldInput struct {
	Label    *string         `json:"label,omitempty"`
	Type     *string         `json:"type,omitempty" jsonschema:"text, textarea, number, money, percent, date, select, multiselect, checkbox, url, email, phone, company, person"`
	Options  *[]model.Option `json:"options,omitempty" jsonschema:"the choices of a select or multiselect"`
	Required *bool           `json:"required,omitempty"`
	Help     *string         `json:"help,omitempty"`
	Archived *bool           `json:"archived,omitempty"`
}

func validEntity(e string) (model.FieldEntity, error) {
	for _, x := range model.FieldEntities {
		if string(x) == e {
			return x, nil
		}
	}
	return "", invalid("Fields belong to companies, people or deals, not \"%s\".", e)
}

func (in FieldInput) apply(f *model.FieldDef) error {
	if in.Label != nil {
		f.Label = strings.TrimSpace(*in.Label)
	}
	if in.Type != nil {
		f.Type = model.FieldType(strings.TrimSpace(*in.Type))
	}
	if in.Options != nil {
		f.Options = nil
		seen := map[string]bool{}
		for _, o := range *in.Options {
			o.Label = strings.TrimSpace(o.Label)
			o.Value = strings.TrimSpace(o.Value)
			if o.Value == "" {
				o.Value = model.FieldKey(o.Label)
			}
			if o.Label == "" {
				o.Label = o.Value
			}
			if seen[o.Value] {
				return invalid("option \"%s\" is listed twice", o.Value)
			}
			seen[o.Value] = true
			f.Options = append(f.Options, o)
		}
	}
	if in.Required != nil {
		f.Required = *in.Required
	}
	if in.Help != nil {
		f.Help = strings.TrimSpace(*in.Help)
	}
	if in.Archived != nil {
		f.Archived = *in.Archived
	}
	switch {
	case f.Label == "":
		return invalid("a field needs a label")
	case !slices.Contains(model.FieldTypes, f.Type):
		return invalid("unknown field type \"%s\"", f.Type)
	case (f.Type == model.FieldSelect || f.Type == model.FieldMultiselect) && len(f.Options) == 0:
		return invalid("a %s field needs options", f.Type)
	case f.Type != model.FieldSelect && f.Type != model.FieldMultiselect && len(f.Options) > 0:
		return invalid("Only a list field has options.")
	}
	return nil
}

// fieldValues is every value of a field on the records of its entity.
func fieldValues(d model.Dataset, e model.FieldEntity, key string) []any {
	var out []any
	add := func(m map[string]any) {
		if v, ok := m[key]; ok && v != nil {
			out = append(out, v)
		}
	}
	switch e {
	case model.EntityCompany:
		for _, x := range d.Companies {
			add(x.Fields)
		}
	case model.EntityPerson:
		for _, x := range d.People {
			add(x.Fields)
		}
	case model.EntityDeal:
		for _, x := range d.CRM.Deals {
			add(x.Fields)
		}
	}
	return out
}

func fieldIndex(d model.Dataset, e model.FieldEntity, key string) (int, error) {
	for i, f := range d.CRM.Config.Fields {
		if f.Entity == e && f.Key == key {
			return i, nil
		}
	}
	return -1, NotFound("field", string(e)+"."+key)
}

func (s *Service) putFields(actor, summary string, fs []model.FieldDef) error {
	return s.store.Apply(actor, summary, store.Change{CRM: store.CRMChange{Fields: &fs}})
}

// CreateField adds a custom field; its key comes from the label and is
// unique for the entity (a builtin field's name included).
func (s *Service) CreateField(actor, entity string, in FieldInput) (model.FieldDef, error) {
	e, err := validEntity(entity)
	if err != nil {
		return model.FieldDef{}, err
	}
	d := s.store.Data()
	f := model.FieldDef{Entity: e, CreatedAt: s.stamp(), CreatedBy: actor}
	if err := in.apply(&f); err != nil {
		return f, err
	}
	taken := map[string]bool{}
	for _, k := range model.BuiltinFields[e] {
		taken[k] = true
	}
	for _, x := range d.CRM.Config.Fields {
		if x.Entity == e {
			taken[x.Key] = true
		}
	}
	base := model.FieldKey(f.Label)
	f.Key = base
	for n := 2; taken[f.Key]; n++ {
		f.Key = fmt.Sprintf("%s_%d", base, n)
	}
	fs := append(slices.Clip(d.CRM.Config.Fields), f)
	return f, s.putFields(actor, "add "+string(e)+" field "+f.Label, fs)
}

// UpdateField edits a field. Its type does not change while a record holds
// a value, and an option in use is not removed.
func (s *Service) UpdateField(actor, entity, key string, in FieldInput) (model.FieldDef, error) {
	e, err := validEntity(entity)
	if err != nil {
		return model.FieldDef{}, err
	}
	d := s.store.Data()
	i, err := fieldIndex(d, e, key)
	if err != nil {
		return model.FieldDef{}, err
	}
	old := d.CRM.Config.Fields[i]
	f := old
	if err := in.apply(&f); err != nil {
		return f, err
	}
	values := fieldValues(d, e, key)
	if f.Type != old.Type && len(values) > 0 {
		return f, errf(http.StatusConflict, "fieldHasValues", "%s have a value in %s, so its type cannot change.", countOf(len(values), "record", "records"), f.Label)
	}
	if in.Options != nil {
		kept := map[string]bool{}
		for _, o := range f.Options {
			kept[o.Value] = true
		}
		used := map[string]int{}
		for _, v := range values {
			for _, x := range valueStrings(v) {
				if !kept[x] {
					used[x]++
				}
			}
		}
		for opt, n := range used {
			return f, errf(http.StatusConflict, "optionInUse", "The option \"%s\" of %s is used by %s.", opt, f.Label, countOf(n, "record", "records"))
		}
	}
	fs := d.CRM.Config.Fields
	fs[i] = f
	return f, s.putFields(actor, "edit "+string(e)+" field "+f.Label, fs)
}

// DeleteField removes a field no record holds a value of; one with values
// is refused (archive it instead).
func (s *Service) DeleteField(actor, entity, key string) error {
	e, err := validEntity(entity)
	if err != nil {
		return err
	}
	d := s.store.Data()
	i, err := fieldIndex(d, e, key)
	if err != nil {
		return err
	}
	f := d.CRM.Config.Fields[i]
	if n := len(fieldValues(d, e, key)); n > 0 {
		return errf(http.StatusConflict, "fieldHasValues", "%s have a value in %s, so it cannot be deleted. Archive the field instead.", countOf(n, "record", "records"), f.Label)
	}
	fs := slices.Delete(d.CRM.Config.Fields, i, i+1)
	return s.putFields(actor, "delete "+string(e)+" field "+f.Label, fs)
}

// valueStrings reads a select's or a multiselect's value.
func valueStrings(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []string:
		return x
	case []any:
		var out []string
		for _, y := range x {
			if s, ok := y.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

var phoneRe = regexp.MustCompile(`^\+?[0-9][0-9 ()\-.]{3,24}$`)

// fieldValue checks one value against its definition and returns it as
// stored.
func fieldValue(d model.Dataset, f model.FieldDef, v any) (any, error) {
	bad := func(want string) error { return invalid("%s must be %s.", f.Label, want) }
	switch f.Type {
	case model.FieldNumber, model.FieldMoney, model.FieldPercent:
		return numberFieldValue(f, v, bad)
	case model.FieldSelect:
		s, err := textOf(v, bad)
		if err != nil {
			return nil, err
		}
		for _, o := range f.Options {
			if o.Value == s {
				return s, nil
			}
		}
		return nil, invalid("\"%s\" is not an option of %s", s, f.Label)
	case model.FieldMultiselect:
		return multiselectFieldValue(f, v, bad)
	case model.FieldCheckbox:
		b, ok := v.(bool)
		if !ok {
			return nil, bad("yes or no")
		}
		return b, nil
	case model.FieldCompany, model.FieldPerson:
		return referenceFieldValue(d, f, v, bad)
	case model.FieldText, model.FieldTextarea, model.FieldDate, model.FieldURL, model.FieldEmail, model.FieldPhone:
		return textFieldValue(f, v, bad)
	}
	return nil, invalid("%s has an unknown type \"%s\"", f.Label, f.Type)
}

// textOf reads a text value, trimmed.
func textOf(v any, bad func(string) error) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", bad("text")
	}
	return strings.TrimSpace(s), nil
}

// textFieldValue checks a value of a field stored as text: text, a date,
// a web or email address, a phone number.
func textFieldValue(f model.FieldDef, v any, bad func(string) error) (any, error) {
	s, err := textOf(v, bad)
	switch f.Type {
	case model.FieldDate:
		if err != nil || !isDay(s) {
			return nil, bad("a date")
		}
		return s, nil
	case model.FieldPhone:
		if err != nil || !phoneRe.MatchString(s) {
			return nil, bad("a phone number")
		}
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	switch f.Type {
	case model.FieldURL:
		u, perr := url.Parse(s)
		if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, bad("a web address starting with http:// or https://")
		}
	case model.FieldEmail:
		a, perr := mail.ParseAddress(s)
		if perr != nil || a.Address != s {
			return nil, bad("an email address")
		}
	default:
		if f.Type == model.FieldText && strings.ContainsAny(s, "\r\n") {
			return nil, bad("on one line")
		}
		if len(s) > 20000 {
			return nil, bad("at most 20000 characters")
		}
	}
	return s, nil
}

// numberFieldValue checks a number, money or percent value.
func numberFieldValue(f model.FieldDef, v any, bad func(string) error) (any, error) {
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case float32:
		n = float64(x)
	case int:
		n = float64(x)
	case int64:
		n = float64(x)
	default:
		return nil, bad("a number")
	}
	if f.Type == model.FieldPercent && (n < 0 || n > 100) {
		return nil, bad("a percentage from 0 to 100")
	}
	return n, nil
}

// multiselectFieldValue checks a list of options and drops repeats.
func multiselectFieldValue(f model.FieldDef, v any, bad func(string) error) (any, error) {
	var list []string
	switch x := v.(type) {
	case []string:
		list = x
	case []any:
		for _, y := range x {
			s, ok := y.(string)
			if !ok {
				return nil, bad("a list of options")
			}
			list = append(list, s)
		}
	default:
		return nil, bad("a list of options")
	}
	out := []string{}
	for _, s := range list {
		ok := false
		for _, o := range f.Options {
			ok = ok || o.Value == s
		}
		if !ok {
			return nil, invalid("\"%s\" is not an option of %s", s, f.Label)
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out, nil
}

// referenceFieldValue checks the id of a company or a person that exists.
func referenceFieldValue(d model.Dataset, f model.FieldDef, v any, bad func(string) error) (any, error) {
	s, err := textOf(v, bad)
	if err != nil {
		return nil, err
	}
	if f.Type == model.FieldCompany {
		if _, ok := findCompany(d, s); !ok {
			return nil, NotFound("company", s)
		}
		return s, nil
	}
	for _, p := range d.People {
		if p.ID == s {
			return s, nil
		}
	}
	return nil, NotFound("person", s)
}

// applyFieldValues sets custom field values on a record's map: a nil value
// clears one (refused for a required field), an unknown or archived field
// is refused.
func applyFieldValues(d model.Dataset, e model.FieldEntity, cur map[string]any, in map[string]any) (map[string]any, error) {
	if len(in) == 0 {
		return cur, nil
	}
	out := map[string]any{}
	for k, v := range cur {
		out[k] = v
	}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		v := in[k]
		var def *model.FieldDef
		for i := range d.CRM.Config.Fields {
			if f := &d.CRM.Config.Fields[i]; f.Entity == e && f.Key == k {
				def = f
			}
		}
		switch {
		case def == nil:
			return nil, invalid("no %s field \"%s\"", e, k)
		case def.Archived:
			return nil, invalid("field %s is archived", def.Label)
		case v == nil || v == "":
			if def.Required {
				return nil, invalid("%s is required", def.Label)
			}
			delete(out, k)
		default:
			x, err := fieldValue(d, *def, v)
			if err != nil {
				return nil, err
			}
			out[k] = x
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// missingRequired names the required live fields of an entity a record
// has no value for.
func missingRequired(d model.Dataset, e model.FieldEntity, values map[string]any) []string {
	var out []string
	for _, f := range d.CRM.Config.Fields {
		if f.Entity == e && f.Required && !f.Archived {
			if v, ok := values[f.Key]; !ok || v == nil || v == "" {
				out = append(out, f.Label)
			}
		}
	}
	return out
}

// SetFields sets custom field values on a company, a person or a deal.
func (s *Service) SetFields(actor, entity, id string, values map[string]any) (map[string]any, error) {
	vals, _, err := s.SetFieldsAt(actor, entity, id, "", values)
	return vals, err
}

// SetFieldsAt is SetFields on the version base of the record: a value
// someone else changed since is a conflict (editRecord). It returns the
// values and the record's new version.
func (s *Service) SetFieldsAt(actor, entity, id, base string, values map[string]any) (map[string]any, string, error) {
	e, err := validEntity(entity)
	if err != nil {
		return nil, "", err
	}
	switch e {
	case model.EntityCompany:
		c, _, err := editRecord(s, actor, recordEdit[model.Company]{Kind: store.KindCompany, ID: id, Base: base, Find: s.company,
			Apply: func(d model.Dataset, c *model.Company) (store.Change, string, error) {
				var err error
				if c.Fields, err = applyFieldValues(d, e, c.Fields, values); err != nil {
					return store.Change{}, "", err
				}
				return store.Change{Companies: []model.Company{*c}}, "set fields of " + c.Name, nil
			}})
		return orMap(c.Fields), store.Version(c), err
	case model.EntityPerson:
		p, _, err := editRecord(s, actor, recordEdit[model.Person]{Kind: store.KindPerson, ID: id, Base: base, Find: s.person,
			Apply: func(d model.Dataset, p *model.Person) (store.Change, string, error) {
				var err error
				if p.Fields, err = applyFieldValues(d, e, p.Fields, values); err != nil {
					return store.Change{}, "", err
				}
				return store.Change{People: []model.Person{*p}}, "set fields of " + p.Name, nil
			}})
		return orMap(p.Fields), store.Version(p), err
	default:
		x, err := s.dealEdit(actor, id, base, func(d model.Dataset, x *model.Deal) (string, error) {
			var err error
			if x.Fields, err = applyFieldValues(d, e, x.Fields, values); err != nil {
				return "", err
			}
			return "set fields of deal " + x.Title, nil
		})
		return orMap(x.Fields), x.Version, err
	}
}

func orMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// ---- layouts ----

// PutLayout replaces an entity's card layout. Every key names a builtin
// or a custom field of the entity, once.
func (s *Service) PutLayout(actor string, l model.Layout) (model.Layout, error) {
	if _, err := validEntity(string(l.Entity)); err != nil {
		return l, err
	}
	d := s.store.Data()
	if len(l.Sections) == 0 {
		return l, invalid("a layout has at least one section")
	}
	known := map[string]bool{}
	for _, k := range model.BuiltinFields[l.Entity] {
		known[k] = true
	}
	for _, f := range d.CRM.Config.Fields {
		if f.Entity == l.Entity {
			known[f.Key] = true
		}
	}
	placed := map[string]bool{}
	for i := range l.Sections {
		sec := &l.Sections[i]
		if sec.Title = strings.TrimSpace(sec.Title); sec.Title == "" {
			return l, invalid("Section %d needs a title.", i+1)
		}
		if sec.Fields == nil {
			sec.Fields = []string{}
		}
		for _, k := range append(append([]string(nil), sec.Fields...), sec.Hidden...) {
			if !known[k] {
				return l, invalid("no %s field \"%s\"", l.Entity, k)
			}
			if placed[k] {
				return l, invalid("field \"%s\" is placed twice", k)
			}
			placed[k] = true
		}
	}
	// What a card draws is the resolved layout; it must keep every section.
	if r := model.ResolveLayout(l.Entity, &l, d.CRM.Config.Fields); len(r.Sections) != len(l.Sections) {
		return l, invalid("The layout refers to fields that do not exist. Reload the page and try again.")
	}
	var ls []model.Layout
	for _, x := range d.CRM.Config.Layouts {
		if x.Entity != l.Entity {
			ls = append(ls, x)
		}
	}
	ls = append(ls, l)
	return l, s.store.Apply(actor, "edit the "+string(l.Entity)+" card", store.Change{CRM: store.CRMChange{Layouts: &ls}})
}

// ---- lists ----

func cleanList(name string, xs []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, x := range xs {
		x = strings.TrimSpace(x)
		if x == "" {
			return nil, invalid("%s: an empty value", name)
		}
		if seen[strings.ToLower(x)] {
			return nil, invalid("%s: \"%s\" is listed twice", name, x)
		}
		seen[strings.ToLower(x)] = true
		out = append(out, x)
	}
	return out, nil
}

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

func validBilling(b model.Billing) bool {
	return b == "" || b == model.BillingOneTime || b == model.BillingMonthly || b == model.BillingAnnual
}

// PutLists replaces the managed lists.
func (s *Service) PutLists(actor string, l model.Lists) (model.Lists, error) {
	var err error
	if l.LostReasons, err = cleanList("lost reasons", l.LostReasons); err != nil {
		return l, err
	}
	if l.DealTypes, err = cleanList("deal types", l.DealTypes); err != nil {
		return l, err
	}
	if l.Sources, err = cleanList("sources", l.Sources); err != nil {
		return l, err
	}
	seen := map[string]bool{}
	products := []model.Product{}
	for _, p := range l.Products {
		p.Name = strings.TrimSpace(p.Name)
		p.Currency = strings.ToUpper(strings.TrimSpace(p.Currency))
		switch {
		case p.Name == "":
			return l, invalid("products: a product needs a name")
		case seen[strings.ToLower(p.Name)]:
			return l, invalid("products: \"%s\" is listed twice", p.Name)
		case p.Price < 0:
			return l, invalid("products: %s has a negative price", p.Name)
		case p.Currency != "" && !currencyRe.MatchString(p.Currency):
			return l, invalid("products: %s has a currency that is not a three-letter code", p.Name)
		case !validBilling(p.Billing):
			return l, invalid("products: %s has an unknown billing \"%s\"", p.Name, p.Billing)
		}
		seen[strings.ToLower(p.Name)] = true
		products = append(products, p)
	}
	l.Products = products
	return l, s.store.Apply(actor, "edit the CRM lists", store.Change{CRM: store.CRMChange{Lists: &l}})
}

// SetCRMTargets replaces the pipeline and stage each category's "Create
// deal" opens in; every pipeline and stage named must exist.
func (s *Service) SetCRMTargets(actor string, targets map[string]model.CRMTarget) (model.Settings, error) {
	d := s.store.Data()
	for seg, t := range targets {
		if !model.Segment(seg).Valid() {
			return d.Settings, invalid("unknown category \"%s\"", seg)
		}
		p, ok := d.CRM.Config.Pipeline(t.PipelineID)
		if !ok {
			return d.Settings, NotFound("pipeline", t.PipelineID)
		}
		if t.StageID != "" {
			if _, _, ok := p.Stage(t.StageID); !ok {
				return d.Settings, NotFound("stage", t.StageID)
			}
		}
	}
	st := d.Settings
	st.CRMTargets = targets
	return st, s.store.Apply(actor, "edit the CRM targets", store.Change{Settings: &st})
}
