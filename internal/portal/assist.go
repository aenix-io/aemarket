package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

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
			Summarize: func(c assistant.Caller, raw json.RawMessage) (string, error) {
				in, err := decodeInput[proposedInvitation](raw)
				if err != nil {
					return "", err
				}
				return m.sayInvitation(c, in.invitation())
			},
			Apply: func(ctx context.Context, c assistant.Caller, raw json.RawMessage) (json.RawMessage, error) {
				in, err := decodeInput[proposedInvitation](raw)
				if err != nil {
					return nil, err
				}
				x, err := m.Invite(ctx, c.Login, in.invitation())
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
				return m.sayExtension(in)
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

// proposedInvitation is what an assistant may put into an invitation: the
// fields its tool advertises. Whom guests see as their contact, the language
// and the closing of an earlier address stay with the employee, who sets
// them on the Portal tab.
type proposedInvitation struct {
	Face      portal.Face `json:"face"`
	CompanyID string      `json:"company_id"`
	PersonID  string      `json:"person_id"`
	Email     string      `json:"email"`
	Days      int         `json:"days"`
	Confirmed []string    `json:"confirmed_warnings"`
}

func (p proposedInvitation) invitation() Invitation {
	return Invitation{Face: p.Face, CompanyID: p.CompanyID, PersonID: p.PersonID, Email: p.Email, Days: p.Days, Confirmed: p.Confirmed}
}

// sayInvitation tells the employee everything that applying a proposed
// invitation does.
func (m *Module) sayInvitation(c assistant.Caller, in Invitation) (string, error) {
	x, err := m.check(in)
	if err != nil {
		return "", err
	}
	d, err := m.repo.load()
	if err != nil {
		return "", err
	}
	out := fmt.Sprintf("Invite %s (%s) of %s to the %s portal until %s, %s. The portal sends a letter to this address.",
		line(x.person.Name), x.email, line(x.company.Name), in.Face, m.Now().Add(x.term).Format("2 January 2006"), termWords(x.term, in.Days))
	contact, language, fresh := c.Login, portal.Languages[0], " This is the company's first invitation:"
	if s := m.spaceOf(d, in.Face, x.company.ID); s != nil {
		contact, language, fresh = s.Responsible, s.Language, ""
	}
	if e, err := m.crm.Employee(contact); err == nil && e.Name != "" {
		contact = line(e.Name)
	}
	spoken := map[string]string{"en": "English", "ru": "Russian"}[language]
	if fresh != "" {
		out += fmt.Sprintf("%s guests will see %s as their contact, and letters will be in %s.", fresh, contact, spoken)
	} else {
		out += fmt.Sprintf(" Guests go on seeing %s as their contact, and letters are in %s.", contact, spoken)
	}
	if len(Warnings(x.person)) > 0 {
		out += " " + addressWarning(x) + " Applying confirms it."
	}
	return out, nil
}

// sayExtension tells the employee everything that applying a proposed
// extension does.
func (m *Module) sayExtension(in extension) (string, error) {
	d, err := m.repo.load()
	if err != nil {
		return "", err
	}
	x := d.Member(in.MemberID)
	if x == nil || x.State == portal.MemberRevoked {
		return "", errors.New("there is no such open access")
	}
	s := d.Space(x.SpaceID)
	c, err := m.crm.Company(s.CompanyID)
	if err != nil {
		return "", missing(err, "This company is not on record any more.")
	}
	term, err := m.term(s.Face, s.CompanyID, in.Days)
	if err != nil {
		return "", err
	}
	who := x.Email
	if p, err := m.crm.Person(x.PersonID); err == nil {
		who = line(p.Name) + " (" + x.Email + ")"
	}
	verb := "Extend"
	if !x.Live(m.Now()) {
		verb = "Open again and extend"
	}
	return fmt.Sprintf("%s the access of %s of %s to the %s portal from %s to %s, %s.", verb, who, line(c.Name), s.Face,
		x.Expires().Format("2 January 2006"), m.Now().Add(term).Format("2 January 2006"), termWords(term, in.Days)), nil
}

// termWords says how a term is counted: a proposal may be applied days after
// it was made.
func termWords(term time.Duration, asked int) string {
	out := fmt.Sprintf("%d days from the day you apply this", int(term/(24*time.Hour)))
	if asked == 0 {
		out += " (the usual term, which is longer for a client than before a purchase)"
	}
	return out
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
