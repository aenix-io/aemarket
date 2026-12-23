package mcptools

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// TenderResearch is what the research batch tells an agent about tenders.
const TenderResearch = `Check the public procurement platforms (TED, SAM.gov, CanadaBuys, simap.ch, service.bund.de, BOAMP, Contracts Finder / Find a Tender, Etimad, Tejari and the UAE portals) for tenders where the company is the buyer, and for open tenders matching private cloud, Kubernetes, VMware replacement, virtualisation, sovereign cloud and GPU or AI infrastructure. Record each with sales_add_signals as category tender, with deadline, buyer, platform, notice_id, value and lots; a tender whose buyer is not a tracked company goes without company_id, with the buyer named.`

// addV4 adds the event and integrator tools of signals v4.
func addV4(s *mcp.Server, t *tools) {
	add(s, &mcp.Tool{Name: "sales_update_event", Description: "Edit an event by id: the fields given change, the rest stay; company_ids and person_ids, when given, replace the lists on record. Use it to record our role, the call for papers, the cost, or who from our list speaks, exhibits or attends."}, t.updateEvent)
	add(s, &mcp.Tool{Name: "sales_list_events", Description: "The events on record, the earliest first: ours and the conferences, exhibitions, meetups and webinars of others, with our role, the call for papers, the region, the cost and the companies and people of our list there. Filters: from (events not over before that day), kind, region (na, eu, me, other)."}, t.listEvents)
	add(s, &mcp.Tool{Name: "sales_add_integrator_links", Description: "Record the integrators companies bought through, when a source says so (a case study, a press release, a partner page): links of company_id (the buyer), integrator_company_id when the integrator is tracked or its name (matched to a tracked integrator by name), what was delivered, the source url and when (at: a day, month or year). A link already on record (the same integrator and what) is skipped and reported. The company's dossier shows them as Delivered through, the integrator's as its customers."}, t.addIntegratorLinks)
	add(s, &mcp.Tool{Name: "sales_match_event_attendees", Description: "Match an event's programme, speaker, exhibitor or sponsor list against our list and record who of ours will be there. Give event_id (sales_list_events; add the event first with sales_add_event), names (people: name, company as the programme gives it, role there, presence) and companies (name or domain, presence); presence is speaking, exhibiting, sponsoring or attending. People are matched by full name, case- and accent-insensitively, preferring the one at the named company; companies by name or domain. Each match becomes a signal of category event with event_id and presence, shown in Signals and on the dossiers. Idempotent: a presence already on record is reported as matched with new false, never repeated. Returns matched and unmatched (with the reason)."}, t.matchAttendees)
}

type matchAttendeesIn struct {
	EventID   string                    `json:"event_id"`
	Names     []service.AttendeeName    `json:"names,omitempty"`
	Companies []service.AttendeeCompany `json:"companies,omitempty"`
}

func (t *tools) matchAttendees(ctx context.Context, _ *mcp.CallToolRequest, in matchAttendeesIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.MatchEventAttendees(v.Login, "agent", in.EventID, in.Names, in.Companies)
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

type updateEventIn struct {
	ID string `json:"id"`
	service.EventPatch
}

func (t *tools) updateEvent(ctx context.Context, _ *mcp.CallToolRequest, in updateEventIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	if in.ID == "" {
		return nil, nil, errors.New("give the event's id")
	}
	e, err := t.svc.UpdateEvent(v.Login, in.ID, in.EventPatch)
	if err != nil {
		return nil, nil, err
	}
	return nil, e, nil
}

func (t *tools) listEvents(ctx context.Context, _ *mcp.CallToolRequest, in service.EventFilter) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	list, err := t.svc.Events(in)
	if err != nil {
		return nil, nil, err
	}
	return nil, struct {
		Events []model.Event `json:"events"`
	}{list}, nil
}

type integratorLinksIn struct {
	Links []service.IntegratorLinkInput `json:"links"`
}

func (t *tools) addIntegratorLinks(ctx context.Context, _ *mcp.CallToolRequest, in integratorLinksIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.AddIntegratorLinks(v.Login, in.Links)
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

// eventsOf are the events a company or a person appears at.
func eventsOf(events []model.Event, id string) []model.Event {
	out := []model.Event{}
	for _, e := range events {
		if e.Involves(id) {
			out = append(out, e)
		}
	}
	return out
}
