package service

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The CRM's Companies and People screens: paged, filtered lists, one
// record with what hangs on it, bulk edits, and the configuration the
// screens draw with. Design: docs/design/crm.md, "REST".

// CRMConfigView is the CRM's configuration on its own, without the deals
// and activities GET /api/crm carries: what Settings and the record cards
// need.
type CRMConfigView struct {
	Config         model.CRMConfig                                 `json:"config"`
	Layouts        map[model.FieldEntity]model.Layout              `json:"layouts"`
	ReportCurrency string                                          `json:"report_currency"`
	Targets        map[string]model.CRMTarget                      `json:"targets"`
	Settings       model.CRMSettings                               `json:"settings"`
	Segments       []model.Segment                                 `json:"segments"`
	Owners         []string                                        `json:"owners"`
	DealCounts     map[string]map[string]int                       `json:"deal_counts"`
	FieldUse       map[model.FieldEntity]map[string]int            `json:"field_use"`
	OptionUse      map[model.FieldEntity]map[string]map[string]int `json:"option_use"`
}

// CRMConfiguration is the configuration view: pipelines, fields, the
// resolved layouts, lists, targets and mail settings; with the deals per
// pipeline and stage, the records that fill each custom field and use
// each option (what a delete or an archive would touch), and the logins
// that own anything.
func (s *Service) CRMConfiguration() CRMConfigView {
	d := s.store.Data()
	cv := model.DeriveCRM(model.Dataset{Settings: d.Settings, CRM: model.CRMData{Config: d.CRM.Config}}, d.Settings, s.dayNow())
	out := CRMConfigView{Config: cv.Config, Layouts: cv.Layouts, ReportCurrency: cv.ReportCurrency, Targets: cv.Targets,
		Settings: d.Settings.CRM, Segments: model.Segments, DealCounts: map[string]map[string]int{},
		FieldUse: map[model.FieldEntity]map[string]int{}, OptionUse: map[model.FieldEntity]map[string]map[string]int{}}
	owners := map[string]bool{}
	for _, x := range d.CRM.Deals {
		if x.PipelineID != "" {
			m := out.DealCounts[x.PipelineID]
			if m == nil {
				m = map[string]int{}
				out.DealCounts[x.PipelineID] = m
			}
			m[x.StageID]++
			m[""]++
		}
		owners[x.Owner] = true
	}
	use := func(e model.FieldEntity, fields map[string]any) {
		for k, v := range fields {
			if v == nil || v == "" {
				continue
			}
			if out.FieldUse[e] == nil {
				out.FieldUse[e] = map[string]int{}
				out.OptionUse[e] = map[string]map[string]int{}
			}
			out.FieldUse[e][k]++
			vals := []string{}
			switch x := v.(type) {
			case string:
				vals = append(vals, x)
			case []any:
				for _, e := range x {
					if s, ok := e.(string); ok {
						vals = append(vals, s)
					}
				}
			}
			for _, o := range vals {
				if out.OptionUse[e][k] == nil {
					out.OptionUse[e][k] = map[string]int{}
				}
				out.OptionUse[e][k][o]++
			}
		}
	}
	for _, c := range d.Companies {
		use(model.EntityCompany, c.Fields)
		owners[c.Owner] = true
	}
	for _, p := range d.People {
		use(model.EntityPerson, p.Fields)
		owners[p.Owner] = true
	}
	for _, x := range d.CRM.Deals {
		use(model.EntityDeal, x.Fields)
	}
	delete(owners, "")
	for o := range owners {
		out.Owners = append(out.Owners, o)
	}
	sort.Strings(out.Owners)
	if out.Owners == nil {
		out.Owners = []string{}
	}
	return out
}

// ListQuery is a list request: the filter, the sort and the page.
type ListQuery struct {
	Filter model.ListFilter
	Sort   string
	Offset int
	Limit  int
}

// Accounts is one page of the companies that pass the filter, sorted.
func (s *Service) Accounts(q ListQuery) model.Page[model.AccountRow] {
	rows := model.AccountRows(s.store.Data())
	out := rows[:0]
	for _, r := range rows {
		if q.Filter.MatchAccount(r) {
			out = append(out, r)
		}
	}
	model.SortAccounts(out, model.ParseSort(q.Sort))
	return model.Paginate(out, q.Offset, q.Limit)
}

// Contacts is one page of the people that pass the filter, sorted.
func (s *Service) Contacts(q ListQuery) model.Page[model.ContactRow] {
	rows := model.ContactRows(s.store.Data(), s.dayNow())
	out := rows[:0]
	for _, r := range rows {
		if q.Filter.MatchContact(r) {
			out = append(out, r)
		}
	}
	model.SortContacts(out, model.ParseSort(q.Sort))
	return model.Paginate(out, q.Offset, q.Limit)
}

// AccountDetail is a company's record page: the company, its list row,
// the buying committee (current people), the alumni, its deals (open
// first, then by creation, newest first) and the deals it is the partner
// on.
type AccountDetail struct {
	Company      model.Company      `json:"company"`
	Row          model.AccountRow   `json:"row"`
	People       []model.ContactRow `json:"people"`
	Alumni       []model.ContactRow `json:"alumni"`
	Deals        []model.DealView   `json:"deals"`
	PartnerDeals []model.DealView   `json:"partner_deals"`
}

// ContactDetail is a person's record page: the person, their list row, the
// company's row, their deals, their consent and suppression, and the
// campaign messages they got.
type ContactDetail struct {
	Person      model.Person           `json:"person"`
	Row         model.ContactRow       `json:"row"`
	Company     *model.AccountRow      `json:"company,omitempty"`
	Deals       []model.DealView       `json:"deals"`
	Suppression *model.Suppression     `json:"suppression,omitempty"`
	Campaigns   []model.PersonCampaign `json:"campaigns"`
}

func sortDeals(xs []model.DealView) {
	rank := func(s model.DealStatus) int {
		switch s {
		case model.DealOpen:
			return 0
		case model.DealLead:
			return 1
		case model.DealWon:
			return 2
		}
		return 3
	}
	sort.SliceStable(xs, func(i, j int) bool {
		if a, b := rank(xs[i].Status), rank(xs[j].Status); a != b {
			return a < b
		}
		return xs[i].CreatedAt > xs[j].CreatedAt
	})
}

// Account is one company's record page.
func (s *Service) Account(id string) (AccountDetail, error) {
	d := s.store.Data()
	id = resolveCompanyID(d, id) // a merged company's id opens the survivor
	c, err := s.company(d, id)
	if err != nil {
		return AccountDetail{}, err
	}
	c.Version = store.Version(c)
	out := AccountDetail{Company: c, People: []model.ContactRow{}, Alumni: []model.ContactRow{}, Deals: []model.DealView{}, PartnerDeals: []model.DealView{}}
	for _, r := range model.AccountRows(d) {
		if r.ID == id {
			out.Row = r
		}
	}
	left := map[string]bool{}
	for _, p := range d.People {
		for _, h := range p.History {
			if h.CompanyID == id && p.CompanyID != id {
				left[p.ID] = true
			}
		}
	}
	for _, r := range model.ContactRows(d, s.dayNow()) {
		switch {
		case r.CompanyID == id && !r.Alumni:
			out.People = append(out.People, r)
		case r.CompanyID == id || left[r.ID]:
			out.Alumni = append(out.Alumni, r)
		}
	}
	for _, x := range d.CRM.Deals {
		if x.CompanyID == id {
			out.Deals = append(out.Deals, s.dealView(d, x))
		} else if x.PartnerCompanyID == id {
			out.PartnerDeals = append(out.PartnerDeals, s.dealView(d, x))
		}
	}
	sortDeals(out.Deals)
	sortDeals(out.PartnerDeals)
	return out, nil
}

// Contact is one person's record page.
func (s *Service) Contact(id string) (ContactDetail, error) {
	d := s.store.Data()
	id = resolvePersonID(d, id) // a merged person's id opens the survivor
	p, err := s.person(d, id)
	if err != nil {
		return ContactDetail{}, err
	}
	p.Version = store.Version(p)
	out := ContactDetail{Person: p, Deals: []model.DealView{}, Campaigns: []model.PersonCampaign{}}
	for _, r := range model.ContactRows(d, s.dayNow()) {
		if r.ID == id {
			out.Row = r
		}
	}
	if p.CompanyID != "" {
		for _, r := range model.AccountRows(d) {
			if r.ID == p.CompanyID {
				r := r
				out.Company = &r
			}
		}
	}
	for _, x := range d.CRM.Deals {
		if slices.Contains(x.PersonIDs, id) || x.PrimaryPersonID == id {
			out.Deals = append(out.Deals, s.dealView(d, x))
		}
	}
	sortDeals(out.Deals)
	if e, ok := model.NormalizeEmail(p.Email); ok {
		if x, ok := model.SuppressionIndex(d.CRM.Suppressions)[e]; ok {
			out.Suppression = &x
		}
	}
	// The campaigns went to the person under their own id and the ids of
	// the people merged into them.
	ids := map[string]bool{id: true}
	for _, a := range p.MergedIDs {
		ids[a] = true
	}
	for _, cs := range model.CampaignsOf(d.CRM.Campaigns, ids) {
		out.Campaigns = append(out.Campaigns, cs...)
	}
	sort.SliceStable(out.Campaigns, func(i, j int) bool { return out.Campaigns[i].At > out.Campaigns[j].At })
	return out, nil
}

// BulkInput is one edit applied to many companies or people at once: the
// ids, and what to set (nil leaves it), the tags to add and to remove.
type BulkInput struct {
	IDs        []string `json:"ids"`
	Owner      *string  `json:"owner,omitempty"`
	Segment    *string  `json:"segment,omitempty" jsonschema:"dream100, integrator, industry, science, foundation, community or other; for a person empty is their company's"`
	Tier       *int     `json:"tier,omitempty" jsonschema:"1 to 3, 0 for none"`
	AddTags    []string `json:"add_tags,omitempty"`
	RemoveTags []string `json:"remove_tags,omitempty"`
}

// BulkResult says how many records the edit changed.
type BulkResult struct {
	Changed int `json:"changed"`
}

func (in BulkInput) check(person bool) error {
	switch {
	case len(in.IDs) == 0:
		return invalid("Choose at least one record.")
	case in.Owner == nil && in.Segment == nil && in.Tier == nil && len(in.AddTags) == 0 && len(in.RemoveTags) == 0:
		return invalid("Choose what to change: the owner, the category, the tier or the tags.")
	case in.Tier != nil && (*in.Tier < 0 || *in.Tier > 3):
		return invalid("The tier is 1, 2 or 3, or none.")
	}
	if in.Segment != nil {
		seg := model.Segment(strings.TrimSpace(*in.Segment))
		if (!person || seg != "") && !seg.Valid() {
			return invalid("unknown segment \"%s\" (dream100, integrator, industry, science, foundation, community, other)", seg)
		}
	}
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// BulkCompanies applies one edit to many companies in one commit; an
// unknown id refuses the whole edit.
func (s *Service) BulkCompanies(actor string, in BulkInput) (BulkResult, error) {
	if err := in.check(false); err != nil {
		return BulkResult{}, err
	}
	d := s.store.Data()
	by := map[string]model.Company{}
	for _, c := range d.Companies {
		by[c.ID] = c
	}
	var ch store.Change
	seen := map[string]bool{}
	for _, id := range in.IDs {
		c, ok := by[id]
		if !ok {
			return BulkResult{}, NotFound("company", id)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		before := fmt.Sprint(c.Owner, c.Segment, c.Tier, c.Tags)
		if in.Owner != nil {
			c.Owner = strings.TrimSpace(*in.Owner)
		}
		if in.Segment != nil {
			c.Segment = model.Segment(strings.TrimSpace(*in.Segment))
		}
		if in.Tier != nil {
			c.Tier = *in.Tier
		}
		if len(in.AddTags) > 0 || len(in.RemoveTags) > 0 {
			c.Tags = model.ApplyTags(c.Tags, in.AddTags, in.RemoveTags)
			if len(c.Tags) == 0 {
				c.Tags = nil
			}
		}
		if fmt.Sprint(c.Owner, c.Segment, c.Tier, c.Tags) != before {
			ch.Companies = append(ch.Companies, c)
		}
	}
	if len(ch.Companies) == 0 {
		return BulkResult{}, nil
	}
	return BulkResult{Changed: len(ch.Companies)}, s.applyUndoable(actor, "edit "+plural(len(ch.Companies), "company", "companies")+bulkWhat(in),
		undoMeta{kind: model.UndoBulk, entity: "company"}, d, ch)
}

// BulkPeople applies one edit to many people in one commit; an unknown id
// refuses the whole edit.
func (s *Service) BulkPeople(actor string, in BulkInput) (BulkResult, error) {
	if err := in.check(true); err != nil {
		return BulkResult{}, err
	}
	d := s.store.Data()
	by := map[string]model.Person{}
	for _, p := range d.People {
		by[p.ID] = p
	}
	var ch store.Change
	seen := map[string]bool{}
	for _, id := range in.IDs {
		p, ok := by[id]
		if !ok {
			return BulkResult{}, NotFound("person", id)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		before := fmt.Sprint(p.Owner, p.Segment, p.Tier, p.Tags)
		if in.Owner != nil {
			p.Owner = strings.TrimSpace(*in.Owner)
		}
		if in.Segment != nil {
			p.Segment = model.Segment(strings.TrimSpace(*in.Segment))
		}
		if in.Tier != nil {
			p.Tier = *in.Tier
		}
		if len(in.AddTags) > 0 || len(in.RemoveTags) > 0 {
			p.Tags = model.ApplyTags(p.Tags, in.AddTags, in.RemoveTags)
			if len(p.Tags) == 0 {
				p.Tags = nil
			}
		}
		if fmt.Sprint(p.Owner, p.Segment, p.Tier, p.Tags) != before {
			ch.People = append(ch.People, p)
		}
	}
	if len(ch.People) == 0 {
		return BulkResult{}, nil
	}
	return BulkResult{Changed: len(ch.People)}, s.applyUndoable(actor, "edit "+plural(len(ch.People), "person", "people")+bulkWhat(in),
		undoMeta{kind: model.UndoBulk, entity: "person"}, d, ch)
}

// Views are the saved views of a list the login sees: the shared ones and
// their own.
func (s *Service) Views(entity, login string) ([]model.SavedView, error) {
	if !slices.Contains(model.ViewEntities, entity) {
		return nil, invalid("There is no list \"%s\" (the lists are %s).", entity, strings.Join(model.ViewEntities, ", "))
	}
	return model.ViewsFor(s.store.Data().CRM.Views, entity, login), nil
}

// PutViews replaces what the login sees of a list's views (the shared
// ones and their own) with the given ones; other people's personal views
// stay.
func (s *Service) PutViews(actor, entity string, views []model.SavedView) ([]model.SavedView, error) {
	if problems := model.ValidateViews(entity, views); len(problems) > 0 {
		return nil, invalid("%s", strings.Join(problems, "; "))
	}
	d := s.store.Data()
	all := model.ReplaceViews(d.CRM.Views, entity, actor, views)
	if err := s.store.Apply(actor, "edit the saved views of "+entity+" lists", store.Change{CRM: store.CRMChange{Views: &all}}); err != nil {
		return nil, err
	}
	return model.ViewsFor(all, entity, actor), nil
}
