package mcptools

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// addPrep adds the tools an assistant prepares the owner's day with:
// excluding people, the post to comment on, rows prepared for someone, and
// editing a company. Design: docs/design/assistant-prep.md.
func addPrep(s *mcp.Server, t *tools) {
	mcp.AddTool(s, &mcp.Tool{Name: "sales_exclude_person", Description: "Take people out of every list, with a reason: broken_account (the LinkedIn profile is gone or empty), wrong_person, not_relevant, duplicate or other, and a note of what was found. Give person_id for one person (the person comes back) or person_ids for a batch (one commit; the result lists who was excluded and who was skipped). The person leaves Actions, Today, the sequences, the map and every count; their touches stay, and an Apollo import or enrichment never brings them back. sales_restore_person undoes it. For someone who fits but posts nothing on LinkedIn, snooze instead (sales_snooze_person). LinkedIn is checked by a person by hand; this only records what they found."}, t.excludePerson)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_restore_person", Description: "Bring an excluded person back into the work."}, t.restorePerson)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_set_post", Description: "Put a person's LinkedIn post in the person's row as the post to comment on next; this is the way to record a post of a person (never sales_add_signals, which is for company news). Give person_id, url (http or https) and about, one line of at most 200 characters on what it says; or posts, a list of {person_id, url, about}, for a batch in one commit. The Actions rows that ask for a comment then link to this post and show the line; logging a comment on the person uses it up. The post is found on LinkedIn by a person by hand."}, t.setPost)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_clear_post", Description: "Forget the post picked for a person to comment on."}, t.clearPost)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_snooze_person", Description: "Put people off for a while: someone who fits by role but is quiet on LinkedIn leaves the day's work (Actions, Today, start warming, the sequences, the counts) without being excluded, still counts in the company's reach and warmth, and comes back by itself. Give person_ids (a batch, one commit), days (14, 30, 60 or 90; 14 by default), reason (quiet_linkedin, the default, or other) and a note. The return dates are spread so that only a few people come back on one day (the setting snooze_returns_per_day, 3 by default): the result lists each person's return date (until). Any touch logged with the person brings them back early; sales_unsnooze_person does it by hand."}, t.snooze)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_unsnooze_person", Description: "Bring snoozed people back into the work now: person_ids."}, t.unsnooze)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_prepare", Description: "Mark rows of today's Actions as prepared for someone (for: a login; by default the person's owner, else the company's, else tym83). Give person_ids for the rows about people and company_ids for the rows about companies, as many as needed (one commit) (news, update data, act now about a company). A mark counts only today; sales_actions with view prepared and for lists what was prepared."}, t.prepare)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_unprepare", Description: "Take today's prepared mark off rows of the Actions: person_ids and company_ids."}, t.unprepare)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_update_company", Description: "Edit a company by company_id: the fields given change (name, domain, linkedin, segment, tier, owner, tags, notes, parked, employees, revenue_usd, industry, country, integrators), the rest stay; \"\" clears a text field. Returns the company."}, t.updateCompany)
}

type excludeIn struct {
	PersonID  string   `json:"person_id,omitempty" jsonschema:"one person"`
	PersonIDs []string `json:"person_ids,omitempty" jsonschema:"a batch of people, excluded in one commit"`
	service.ExcludeInput
}

func (t *tools) excludePerson(ctx context.Context, _ *mcp.CallToolRequest, in excludeIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	if len(in.PersonIDs) > 0 {
		ids := in.PersonIDs
		if in.PersonID != "" {
			ids = append([]string{in.PersonID}, ids...)
		}
		res, err := t.svc.ExcludePeople(v.Login, ids, in.ExcludeInput)
		if err != nil {
			return nil, nil, err
		}
		return nil, res, nil
	}
	p, err := t.svc.ExcludePerson(v.Login, in.PersonID, in.ExcludeInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, p, nil
}

type personIDIn struct {
	PersonID string `json:"person_id"`
}

func (t *tools) restorePerson(ctx context.Context, _ *mcp.CallToolRequest, in personIDIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	p, err := t.svc.RestorePerson(v.Login, in.PersonID)
	if err != nil {
		return nil, nil, err
	}
	return nil, p, nil
}

type setPostIn struct {
	PersonID string `json:"person_id,omitempty" jsonschema:"one person, with url and about"`
	service.PostInput
	Posts []service.PostItem `json:"posts,omitempty" jsonschema:"a batch: person_id, url and about each, recorded in one commit"`
}

func (t *tools) setPost(ctx context.Context, _ *mcp.CallToolRequest, in setPostIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	if len(in.Posts) > 0 {
		items := in.Posts
		if in.PersonID != "" {
			items = append([]service.PostItem{{PersonID: in.PersonID, PostInput: in.PostInput}}, items...)
		}
		res, err := t.svc.SetPosts(v.Login, items)
		if err != nil {
			return nil, nil, err
		}
		return nil, res, nil
	}
	p, err := t.svc.SetPost(v.Login, in.PersonID, in.PostInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, p, nil
}

func (t *tools) clearPost(ctx context.Context, _ *mcp.CallToolRequest, in personIDIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	p, err := t.svc.ClearPost(v.Login, in.PersonID)
	if err != nil {
		return nil, nil, err
	}
	return nil, p, nil
}

type snoozeIn struct {
	PersonIDs []string `json:"person_ids"`
	service.SnoozeInput
}

func (t *tools) snooze(ctx context.Context, _ *mcp.CallToolRequest, in snoozeIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.SnoozePeople(v.Login, in.PersonIDs, in.SnoozeInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

type personIDsIn struct {
	PersonIDs []string `json:"person_ids"`
}

func (t *tools) unsnooze(ctx context.Context, _ *mcp.CallToolRequest, in personIDsIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.UnsnoozePeople(v.Login, in.PersonIDs)
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

type prepareIn struct {
	For        string   `json:"for,omitempty" jsonschema:"the login the rows are prepared for; by default the person's owner, else the company's, else tym83"`
	PersonIDs  []string `json:"person_ids,omitempty"`
	CompanyIDs []string `json:"company_ids,omitempty"`
}

func prepItems(people, companies []string) []service.PrepItem {
	out := []service.PrepItem{}
	for _, id := range people {
		out = append(out, service.PrepItem{Kind: "person", ID: id})
	}
	for _, id := range companies {
		out = append(out, service.PrepItem{Kind: "company", ID: id})
	}
	return out
}

func (t *tools) prepare(ctx context.Context, _ *mcp.CallToolRequest, in prepareIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.Prepare(v.Login, in.For, prepItems(in.PersonIDs, in.CompanyIDs))
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

type unprepareIn struct {
	PersonIDs  []string `json:"person_ids,omitempty"`
	CompanyIDs []string `json:"company_ids,omitempty"`
}

func (t *tools) unprepare(ctx context.Context, _ *mcp.CallToolRequest, in unprepareIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.Unprepare(v.Login, prepItems(in.PersonIDs, in.CompanyIDs))
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

type updateCompanyIn struct {
	CompanyID string `json:"company_id"`
	service.CompanyInput
}

func (t *tools) updateCompany(ctx context.Context, _ *mcp.CallToolRequest, in updateCompanyIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	if in.CompanyID == "" {
		return nil, nil, errors.New("give the company's company_id")
	}
	c, err := t.svc.UpdateCompany(v.Login, in.CompanyID, in.CompanyInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, c, nil
}

// viewIn is how sales_today and sales_actions narrow to the prepared rows.
type viewIn struct {
	View string `json:"view,omitempty" jsonschema:"prepared: only the rows prepared today for 'for'; all rows when empty"`
	For  string `json:"for,omitempty" jsonschema:"with view prepared: whose rows; the caller's login when empty"`
}

// preparedFor is whose prepared rows a call asks for; "" for every row.
func (in viewIn) preparedFor(login string) (string, error) {
	switch in.View {
	case "", "all":
		return "", nil
	case model.ViewPrepared:
		if in.For != "" {
			return in.For, nil
		}
		return login, nil
	}
	return "", errors.New("view is prepared, or empty for every row")
}
