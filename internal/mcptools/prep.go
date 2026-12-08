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
	mcp.AddTool(s, &mcp.Tool{Name: "sales_exclude_person", Description: "Take a person out of every list, with a reason: broken_account (the LinkedIn profile is gone or empty), wrong_person, not_relevant, duplicate or other, and a note of what was found. The person leaves Actions, Today, the sequences, the map and every count; their touches stay, and an Apollo import or enrichment never brings them back. sales_restore_person undoes it. LinkedIn is checked by a person by hand; this only records what they found."}, t.excludePerson)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_restore_person", Description: "Bring an excluded person back into the work."}, t.restorePerson)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_set_post", Description: "Record the post of a person to comment on next: its url (http or https) and about, one line of at most 200 characters on what it says. The Actions rows that ask for a comment then link to this post and show the line; logging a comment on the person uses it up. The post is found on LinkedIn by a person by hand."}, t.setPost)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_clear_post", Description: "Forget the post picked for a person to comment on."}, t.clearPost)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_prepare", Description: "Mark rows of today's Actions as prepared for someone (for: a login; by default the person's owner, else the company's, else tym83). Give person_ids for the rows about people and company_ids for the rows about companies (news, update data, act now about a company). A mark counts only today; sales_actions with view prepared and for lists what was prepared."}, t.prepare)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_unprepare", Description: "Take today's prepared mark off rows of the Actions: person_ids and company_ids."}, t.unprepare)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_update_company", Description: "Edit a company by company_id: the fields given change (name, domain, linkedin, segment, tier, owner, tags, notes, parked, employees, revenue_usd, industry, country, integrators), the rest stay; \"\" clears a text field. Returns the company."}, t.updateCompany)
}

type excludeIn struct {
	PersonID string `json:"person_id"`
	service.ExcludeInput
}

func (t *tools) excludePerson(ctx context.Context, _ *mcp.CallToolRequest, in excludeIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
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
	PersonID string `json:"person_id"`
	service.PostInput
}

func (t *tools) setPost(ctx context.Context, _ *mcp.CallToolRequest, in setPostIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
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
