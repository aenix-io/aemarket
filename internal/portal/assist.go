package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/pkg/platform/assistant"
	"github.com/aenix-io/aemarket/pkg/portal"
)

// An employee's assistant reads the spaces, closes an access, since that
// only narrows what guests can do, and proposes the rest: the employee
// applies a proposal in the browser.

// AddMCP adds the module's own tool. The reading ones are made of the REST
// routes (internal/mcptools).
func (m *Module) AddMCP(srv *mcp.Server, c Caller) {
	yes, no := true, false
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "crm_portal_revoke",
		Description: "Close a guest's access to the client or partner portal at once. It cannot be opened again: the person then needs a new invitation, which only an employee can send in the browser. The answer says closed: true only when the portal confirmed it.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no, IdempotentHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in struct {
		MemberID string `json:"member_id" jsonschema:"id of the access, from crm_portal_space"`
	}) (*mcp.CallToolResult, Closing, error) {
		if !c.Portal {
			return nil, Closing{}, errors.New("this account may not manage the portals")
		}
		out, err := m.closed(m.Close(ctx, c.Login, in.MemberID))
		return nil, out, err
	})
}

// Actions are what the assistant may propose.
func (m *Module) Actions() []assistant.Action {
	return []assistant.Action{
		{
			Name:        "portal_invite",
			Description: "Propose to invite a person of a company to the client or partner portal. Read crm_portal_space first: it lists the people with the warnings about their addresses. Say every warning in the reason.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"company_id":{"type":"string"},"person_id":{"type":"string"},"email":{"type":"string","description":"the person's address, as crm_portal_space shows it"},"face":{"type":"string","enum":["client","partner"]},"days":{"type":"integer","description":"how long the access lasts; the usual term when left out"},"confirmed_warnings":{"type":"array","items":{"type":"string","enum":["free_mail","other_domain"]},"description":"the warnings about the address, which the user accepts by applying the proposal"}},"required":["company_id","person_id","email","face"],"additionalProperties":false}`),
			NeedsPortal: true,
			Summarize: func(_ assistant.Caller, raw json.RawMessage) (string, error) {
				in, err := decodeInput[Invitation](raw)
				if err != nil {
					return "", err
				}
				x, err := m.check(in)
				if err != nil {
					return "", err
				}
				until := m.Now().Add(x.term).Format("2 January 2006")
				out := fmt.Sprintf("Invite %s (%s) of %s to the %s portal until %s", x.person.Name, x.email, x.company.Name, in.Face, until)
				if w := Warnings(x.person); len(w) > 0 {
					out += ". " + addressWarning(x)
				}
				return out, nil
			},
			Apply: func(ctx context.Context, c assistant.Caller, raw json.RawMessage) (json.RawMessage, error) {
				in, err := decodeInput[Invitation](raw)
				if err != nil {
					return nil, err
				}
				x, err := m.Invite(ctx, c.Login, in)
				if err != nil {
					return nil, spoken(err)
				}
				return json.Marshal(target{x.ID})
			},
			Undo: func(ctx context.Context, c assistant.Caller, raw json.RawMessage) error {
				in, err := decodeInput[target](raw)
				if err != nil {
					return err
				}
				_, err = m.Close(ctx, c.Login, in.MemberID)
				return spoken(err)
			},
		},
		{
			Name:        "portal_extend",
			Description: "Propose to extend a guest's access to the portal, counted from today.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"member_id":{"type":"string","description":"id of the access, from crm_portal_space"},"days":{"type":"integer","description":"the usual term when left out"}},"required":["member_id"],"additionalProperties":false}`),
			NeedsPortal: true,
			Summarize: func(_ assistant.Caller, raw json.RawMessage) (string, error) {
				in, err := decodeInput[extension](raw)
				if err != nil {
					return "", err
				}
				d, err := m.repo.load()
				if err != nil {
					return "", err
				}
				x := d.Member(in.MemberID)
				if x == nil || x.State == portal.MemberRevoked {
					return "", errors.New("there is no such open access")
				}
				out := "Extend the access of " + x.Email + " to the portal"
				if in.Days > 0 {
					out += fmt.Sprintf(" to %d days from today", in.Days)
				}
				return out, nil
			},
			Apply: func(ctx context.Context, c assistant.Caller, raw json.RawMessage) (json.RawMessage, error) {
				in, err := decodeInput[extension](raw)
				if err != nil {
					return nil, err
				}
				x, err := m.Extend(ctx, c.Login, in.MemberID, in.Days)
				if err != nil {
					return nil, spoken(err)
				}
				return json.Marshal(target{x.ID})
			},
		},
	}
}

// spoken gives a refusal of the module to the assistant's page as one.
func spoken(err error) error {
	var e *Error
	if errors.As(err, &e) {
		return &assistant.Problem{Status: e.Status, Detail: e.Detail}
	}
	return err
}

type target struct {
	MemberID string `json:"member_id"`
}

type extension struct {
	MemberID string `json:"member_id"`
	Days     int    `json:"days"`
}

func decodeInput[T any](raw json.RawMessage) (T, error) {
	var in T
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return in, fmt.Errorf("the input does not read: %w", err)
	}
	return in, nil
}
