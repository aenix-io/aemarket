// Package mcptools is the sales module's MCP tool set (sales_*), served at
// /mcp and reached through aeman at /mcp. Every call is checked
// against the caller's rights on the sales repository.
package mcptools

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Who resolves an MCP caller's visitor from the call's context.
type Who func(ctx context.Context) (service.Visitor, error)

// AddTools adds the sales tools to an MCP server. Every call is checked
// against the caller's rights on the sales repository.
func AddTools(s *mcp.Server, svc *service.Service, who Who) {
	t := &tools{svc: svc, who: who}
	mcp.AddTool(s, &mcp.Tool{Name: "sales_today", Description: "The sales module's work for today: the batch of companies due for their weekly pass (with each company's people and stages), the people ready for a LinkedIn connection request, the people with a reason to receive an offer (and the reasons), and the people who have gone quiet. Start here when asked what to do in sales today. Each person carries post (the post picked to comment on) and prepared (today's mark, when prepared for someone); view prepared with for (default: the caller) keeps only what was prepared for them."}, t.today)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_research_batch", Description: "The companies due for research today, each with its domain, LinkedIn, people (name, title, LinkedIn), the URLs already on record (skip those) and recent signal titles, plus the research rules to follow. To process the batch: research each company and its key people on the web within the rules, record findings with sales_add_signals (a talk, podcast, article or interview is category appearance with format and venue, attached to person_id when the person is tracked, else person_name), check the tender platforms as the tenders field says (category tender), then close every company with sales_mark_researched — also when nothing new was found."}, t.researchBatch)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_add_signals", Description: "Record market signals, public appearances and tenders in bulk. Duplicates (same URL for the same company, or the same tender notice on the same platform) are skipped and reported, so a batch can be re-run safely. Each signal needs company_id, category, title and preferably url, a one-sentence summary of why it matters, relevance 1–3 (1 background, 2 worth a touch, 3 act now) and the day it happened (at). A person_name without person_id is linked to the tracked person of that company whose full name matches. A tender (category tender) adds deadline, buyer, platform, notice_id, value and lots; with a buyer it needs no company_id, and a deadline within 14 days makes it act now. That a tracked company or person will be at an event (sales_list_events) is a signal with event_id and presence (speaking, exhibiting, sponsoring, attending): its category is event, the title defaults to the presence and the event, and its urgency follows the event date (a tracked person speaking is act now within 30 days and worth a touch within 90; any other presence is worth a touch within 30 days, else background); sales_match_event_attendees does this for a whole programme. A person's own LinkedIn post is not a signal: record it with sales_set_post, which puts it in the person's row as the post to comment on. A signal whose url is a LinkedIn post (linkedin.com/posts/<handle>_... or /feed/update/... with person_id) of a person on record (by person_id, else by the handle, the signal's company first) goes to that person's row the same way, and the result lists it under posts_to_person_rows."}, t.addSignals)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_mark_researched", Description: "Close today's research pass for companies, each with a one-line note of what was found (or that nothing was)."}, t.markResearched)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_find", Description: "Find companies and people by name, domain, title or LinkedIn URL (case-insensitive substring). Returns ids for the other tools."}, t.find)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_dossier", Description: "Everything about one company (company_id) or one person (person_id): derived stage, scores (warmth, interest, size), coverage, next step, offer reasons, people, the content pieces made for them, the warmth and interest at the end of each of the last 26 weeks, the events they appear at, and the whole timeline of touches and signals (a company's includes its people's; each signal with its urgency)."}, t.dossier)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_import", Description: "Import companies and people — e.g. what the Apollo tools returned. Matches what is on record by Apollo id, domain, LinkedIn, email and name, only fills empty fields, never moves a person (a changed employer is reported instead). Use dry_run first to show the user what will happen."}, t.importRecords)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_log_touch", Description: "Log one interaction the user describes: what we did (comment_post, same_thread, comment_company_post, like, email, met, connect_sent, message, offer, podcast_invite, media_invite) or what they did (reacted, engaged, connect_accepted, replied, meeting, commercial_reply, podcast_accepted, media_accepted), or both (podcast_recorded, media_published — the guest track of our podcast and our media). Find the person with sales_find first. LinkedIn actions are done by the user by hand; this only records them."}, t.logTouch)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_update_person", Description: "Edit a person's fields, or record that they left their company (moved): to a tracked company (company_id) or an untracked one (employer). A person who left without joining a tracked company becomes alumni and stays in the work."}, t.updatePerson)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_add_event", Description: "Add an event we care about: one of ours (kind ours, the default) or a conference, exhibition, meetup or webinar of others, with our role (organising, speaking, exhibiting, attending, considering), the call for papers (cfp_deadline, cfp_url), the region (na, eu, me, other), the cost and the companies and people of our list there (company_ids, person_ids; what each does goes in notes). An upcoming event of ours, or one where we organise, speak or exhibit, gives connected people a reason to hear from us; a call for papers closing within 21 days is listed among the actions."}, t.addEvent)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_progress", Description: "How the outreach moves, week by week (12 weeks by default), for one segment (dream100, integrator, foundation, industry, science, other) or all: people and companies by stage as each week ended, the week's activity (touches, reactions, connections, guest invitations, offers, meetings, hand-overs), who moved up this week, and this week's pace against the weekly targets."}, t.progress)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_pipeline", Description: "The pipeline report of the CRM's own deals, in the report currency: open and weighted pipeline, new pipeline, won and lost (churn), win rate, forecast by close month, deals by stage, deals moved this week, overdue deals and the deals that came from the outreach (each with its CRM page, /crm/deals/<id>, and its company_id)."}, t.pipeline)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_actions", Description: "Today's prioritised to-do list, grouped: hand over (create the deal), the drafts to approve, the deals' activities and next steps due today or overdue (deal_id, activity_id), the deals going stale (rotting in a stage or past the expected close), write (with the reasons), connect, invite as a guest, share the piece made for them, ping the quiet, like or comment (warming people with no public touch of ours for a week, the most interested first), start warming (the first comment to up to three cold people of each company in today's batch, deciders first), react to company news, update data (today's research batch). Each row names the person or company, the reason and the touch the action records, the post picked to comment on (post) and today's mark (prepared: for whom, by whom). Optional segment filter; view prepared with for (default: the caller) keeps only the rows prepared today for them, in the same groups."}, t.actions)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_add_content", Description: "Record a content piece made for particular people or companies (an article, post, episode, webinar or video), with its URL, channel (habr, blog, linkedin, youtube, podcast), published_at and the targets' ids. Once published, the Actions list asks to share it with each person it was made for; sharing is logged as a content_shared touch with content_id, their reaction as content_engaged."}, t.addContent)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_content", Description: "List the content pieces, newest first; with target (a person's or a company's id), only those made for it."}, t.content)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_feedback_list", Description: "The sales team's comments on the interface, newest first: the element (its nearest data-fb anchor, or page, and a short CSS path below it), the screen route, the label the element showed, the quote (the text selected, when the comment is on part of a text), the text, the author, the status (open, done, wontfix) and the replies. Default: open ones. Read them to improve the UI, then close each with sales_feedback_close naming the change."}, t.feedbackList)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_feedback_reply", Description: "Reply to a comment on the interface (keeps its status)."}, t.feedbackReply)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_feedback_close", Description: "Close a comment on the interface as done (the change is made) or wontfix, with a reply naming the change or the reason."}, t.feedbackClose)
	mcp.AddTool(s, &mcp.Tool{Name: "crm_create_deal_from_company", Description: createDealFromCompanyDesc}, t.createDealFromCompany)
	mcp.AddTool(s, &mcp.Tool{Name: "sales_push_to_pipedrive", Description: "Deprecated: use crm_create_deal_from_company. " + createDealFromCompanyDesc}, t.createDealFromCompany)
	addV3(s, t)
	addV4(s, t)
	addPrep(s, t)
	addCRM(s, t)
	addForms(s, t)
	addMerge(s, t)
	addCampaigns(s, t)
	addMail(s, t)
	addContentSection(s, t)
	addPublish(s, t)
}

type tools struct {
	svc *service.Service
	who Who
}

func (t *tools) visitor(ctx context.Context, write bool) (service.Visitor, error) {
	v, err := t.who(ctx)
	switch {
	case err != nil:
		return v, err
	case !v.CanRead:
		return v, errors.New("this account cannot read the sales repository")
	case write && !v.CanWrite:
		return v, errors.New("this account cannot write to the sales repository")
	}
	return v, nil
}

type empty struct{}

// brief is a person in a list.
type brief struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Title     string   `json:"title,omitempty"`
	Company   string   `json:"company,omitempty"`
	LinkedIn  string   `json:"linkedin,omitempty"`
	Stage     string   `json:"stage"`
	QuietDays *int     `json:"quiet_days,omitempty"`
	NextStep  string   `json:"next_step,omitempty"`
	Reasons   []string `json:"reasons,omitempty"`
	// Post is the post picked to comment on next; Prepared the mark of
	// today, when the person's row is prepared for someone.
	Post     *model.PostPick `json:"post,omitempty"`
	Prepared *model.Prep     `json:"prepared,omitempty"`
	// Snoozed is the snooze that holds today: the person is out of the
	// work until its date.
	Snoozed *model.Snooze `json:"snoozed,omitempty"`
}

func companyNames(v model.View) map[string]string {
	m := map[string]string{}
	for _, c := range v.Companies {
		m[c.ID] = c.Name
	}
	return m
}

func briefOf(p model.PersonView, names map[string]string, today string) brief {
	co := names[p.CompanyID]
	if co == "" {
		co = p.Employer
	}
	return brief{ID: p.ID, Name: p.Name, Title: p.Title, Company: co, LinkedIn: p.LinkedIn, Stage: string(p.Stage),
		QuietDays: p.QuietDays, NextStep: p.NextStep, Reasons: p.OfferReasons, Post: p.Post, Prepared: p.Prepared.On(today),
		Snoozed: snoozedNow(p)}
}

func snoozedNow(p model.PersonView) *model.Snooze {
	if p.SnoozedNow {
		return p.Snoozed
	}
	return nil
}

func (t *tools) today(ctx context.Context, _ *mcp.CallToolRequest, in viewIn) (*mcp.CallToolResult, any, error) {
	vis, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	who, err := in.preparedFor(vis.Login)
	if err != nil {
		return nil, nil, err
	}
	v := t.svc.View()
	day := v.Today.Date
	// keep: every brief, or with the prepared view only those prepared for who.
	keep := func(b brief) bool { return who == "" || (b.Prepared != nil && b.Prepared.For == who) }
	names := companyNames(v)
	people := map[string]model.PersonView{}
	for _, p := range v.People {
		people[p.ID] = p
	}
	type batchCo struct {
		ID           string      `json:"id"`
		Name         string      `json:"name"`
		Stage        string      `json:"stage"`
		ResearchedAt string      `json:"researched_at,omitempty"`
		PeopleAt     string      `json:"people_checked_at,omitempty"`
		Prepared     *model.Prep `json:"prepared,omitempty"`
		People       []brief     `json:"people"`
	}
	out := struct {
		Date     string    `json:"date"`
		Batch    []batchCo `json:"batch"`
		DueTotal int       `json:"due_total"`
		Ready    []brief   `json:"ready_to_connect"`
		Offers   []brief   `json:"reasons_to_write"`
		Quiet    []brief   `json:"gone_quiet"`
	}{Date: v.Today.Date, DueTotal: v.Today.DueTotal, Batch: []batchCo{}, Ready: []brief{}, Offers: []brief{}, Quiet: []brief{}}
	for _, id := range v.Today.Batch {
		for _, c := range v.Companies {
			if c.ID != id {
				continue
			}
			b := batchCo{ID: c.ID, Name: c.Name, Stage: string(c.Stage), ResearchedAt: c.ResearchedAt, PeopleAt: c.PeopleCheckedAt,
				Prepared: c.Prepared.On(day), People: []brief{}}
			for _, p := range v.People {
				// A snoozed person is out of today's work.
				if x := briefOf(p, names, day); p.CompanyID == c.ID && !p.SnoozedNow && keep(x) {
					b.People = append(b.People, x)
				}
			}
			if who == "" || len(b.People) > 0 || (b.Prepared != nil && b.Prepared.For == who) {
				out.Batch = append(out.Batch, b)
			}
		}
	}
	for _, id := range v.Today.Ready {
		if x := briefOf(people[id], names, day); keep(x) {
			out.Ready = append(out.Ready, x)
		}
	}
	for _, o := range v.Today.Offers {
		if x := briefOf(people[o.PersonID], names, day); keep(x) {
			out.Offers = append(out.Offers, x)
		}
	}
	for _, id := range v.Today.Quiet {
		if len(out.Quiet) == 30 {
			break
		}
		if x := briefOf(people[id], names, day); keep(x) {
			out.Quiet = append(out.Quiet, x)
		}
	}
	return nil, out, nil
}

type researchIn struct {
	Limit int `json:"limit,omitempty" jsonschema:"at most this many companies; the whole remaining batch when 0"`
}

func (t *tools) researchBatch(ctx context.Context, _ *mcp.CallToolRequest, in researchIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	v := t.svc.View()
	type co struct {
		ID           string   `json:"id"`
		Name         string   `json:"name"`
		Domain       string   `json:"domain,omitempty"`
		LinkedIn     string   `json:"linkedin,omitempty"`
		Segment      string   `json:"segment"`
		Notes        string   `json:"notes,omitempty"`
		LastResearch string   `json:"last_research,omitempty"`
		People       []brief  `json:"people"`
		KnownURLs    []string `json:"known_urls"`
		Recent       []string `json:"recent_signals"`
	}
	out := struct {
		Date      string `json:"date"`
		Rules     string `json:"rules"`
		Tenders   string `json:"tenders"`
		Companies []co   `json:"companies"`
		Remaining int    `json:"remaining"`
	}{Date: v.Today.Date, Rules: v.Settings.ResearchRules, Tenders: TenderResearch, Companies: []co{}}
	names := companyNames(v)
	for _, id := range v.Today.Batch {
		for _, c := range v.Companies {
			if c.ID != id || c.ResearchedAt == v.Today.Date {
				continue
			}
			out.Remaining++
			if in.Limit > 0 && len(out.Companies) >= in.Limit {
				continue
			}
			x := co{ID: c.ID, Name: c.Name, Domain: c.Domain, LinkedIn: c.LinkedIn, Segment: string(c.Segment), Notes: c.Notes,
				LastResearch: c.ResearchedAt, People: []brief{}, KnownURLs: []string{}, Recent: []string{}}
			for _, p := range v.People {
				if p.CompanyID == c.ID {
					x.People = append(x.People, brief{ID: p.ID, Name: p.Name, Title: p.Title, LinkedIn: p.LinkedIn, Stage: string(p.Stage), Company: names[c.ID]})
				}
			}
			sigs := []model.SignalView{}
			for _, s := range v.Signals {
				if s.CompanyID == c.ID {
					sigs = append(sigs, s)
					if s.URL != "" {
						x.KnownURLs = append(x.KnownURLs, s.URL)
					}
				}
			}
			sort.Slice(sigs, func(i, j int) bool { return sigs[i].At > sigs[j].At })
			for i, s := range sigs {
				if i == 10 {
					break
				}
				x.Recent = append(x.Recent, s.At+" "+s.Title)
			}
			out.Companies = append(out.Companies, x)
		}
	}
	return nil, out, nil
}

type addSignalsIn struct {
	Signals []service.SignalInput `json:"signals"`
}

func (t *tools) addSignals(ctx context.Context, _ *mcp.CallToolRequest, in addSignalsIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.AddSignals(v.Login, "agent", in.Signals)
	if err != nil {
		return nil, nil, err
	}
	return nil, struct {
		Added   int                  `json:"added"`
		Posts   []service.PostRouted `json:"posts_to_person_rows"`
		Skipped []string             `json:"skipped"`
	}{len(res.Added), res.Posts, res.Skipped}, nil
}

type markIn struct {
	Companies []struct {
		CompanyID string `json:"company_id"`
		Note      string `json:"note,omitempty" jsonschema:"one line: what was found, or that nothing new was"`
	} `json:"companies"`
}

func (t *tools) markResearched(ctx context.Context, _ *mcp.CallToolRequest, in markIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	done, failed := []string{}, []string{}
	for _, c := range in.Companies {
		co, err := t.svc.Pass(v.Login, c.CompanyID, true, false, c.Note)
		if err != nil {
			failed = append(failed, c.CompanyID+": "+err.Error())
			continue
		}
		done = append(done, co.Name)
	}
	return nil, struct {
		Done   []string `json:"done"`
		Failed []string `json:"failed"`
	}{done, failed}, nil
}

type findIn struct {
	Query string `json:"query"`
}

func (t *tools) find(ctx context.Context, _ *mcp.CallToolRequest, in findIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	q := model.Fold(strings.TrimSpace(in.Query))
	if q == "" {
		return nil, nil, errors.New("query is empty")
	}
	match := func(xs ...string) bool {
		for _, x := range xs {
			if x != "" && strings.Contains(model.Fold(x), q) {
				return true
			}
		}
		return false
	}
	v := t.svc.View()
	names := companyNames(v)
	type coHit struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Domain  string `json:"domain,omitempty"`
		Segment string `json:"segment"`
		Stage   string `json:"stage"`
	}
	out := struct {
		Companies []coHit `json:"companies"`
		People    []brief `json:"people"`
	}{Companies: []coHit{}, People: []brief{}}
	for _, c := range v.Companies {
		if match(c.Name, c.Domain, c.LinkedIn) {
			out.Companies = append(out.Companies, coHit{c.ID, c.Name, c.Domain, string(c.Segment), string(c.Stage)})
		}
	}
	for _, p := range v.People {
		if match(p.Name, p.Title, p.LinkedIn, p.Email, p.Employer) {
			out.People = append(out.People, briefOf(p, names, v.Today.Date))
		}
	}
	return nil, out, nil
}

type dossierIn struct {
	CompanyID string `json:"company_id,omitempty"`
	PersonID  string `json:"person_id,omitempty"`
}

func (t *tools) dossier(ctx context.Context, _ *mcp.CallToolRequest, in dossierIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	v := t.svc.View()
	names := companyNames(v)
	var touches []model.Touch
	var signals []model.SignalView
	switch {
	case in.PersonID != "":
		for _, p := range append(append([]model.PersonView{}, v.People...), v.Excluded...) {
			if p.ID != in.PersonID {
				continue
			}
			for _, x := range v.Touches {
				if x.PersonID == p.ID {
					touches = append(touches, x)
				}
			}
			for _, x := range v.Signals {
				if x.PersonID == p.ID {
					signals = append(signals, x)
				}
			}
			hist, _ := t.svc.History("", p.ID, 0)
			return nil, struct {
				Person  model.PersonView   `json:"person"`
				Company string             `json:"company,omitempty"`
				Content []model.Content    `json:"content"`
				History []model.ScorePoint `json:"history"`
				Touches []model.Touch      `json:"touches"`
				Signals []model.SignalView `json:"signals"`
				Events  []model.Event      `json:"events"`
			}{p, names[p.CompanyID], t.svc.ContentFor(p.ID), hist, newestTouches(touches), newestSignals(signals), eventsOf(v.Events, p.ID)}, nil
		}
		return nil, nil, service.NotFound("person", in.PersonID)
	case in.CompanyID != "":
		for _, c := range v.Companies {
			if c.ID != in.CompanyID {
				continue
			}
			people := []brief{}
			in := map[string]bool{}
			for _, p := range v.People {
				if p.CompanyID == c.ID {
					people = append(people, briefOf(p, names, v.Today.Date))
					in[p.ID] = true
				}
			}
			for _, x := range v.Touches {
				if x.CompanyID == c.ID || in[x.PersonID] {
					touches = append(touches, x)
				}
			}
			for _, x := range v.Signals {
				if x.CompanyID == c.ID || in[x.PersonID] {
					signals = append(signals, x)
				}
			}
			hist, _ := t.svc.History(c.ID, "", 0)
			return nil, struct {
				Company model.CompanyView  `json:"company"`
				People  []brief            `json:"people"`
				Content []model.Content    `json:"content"`
				History []model.ScorePoint `json:"history"`
				Touches []model.Touch      `json:"touches"`
				Signals []model.SignalView `json:"signals"`
				Events  []model.Event      `json:"events"`
			}{c, people, t.svc.ContentFor(c.ID), hist, newestTouches(touches), newestSignals(signals), eventsOf(v.Events, c.ID)}, nil
		}
		return nil, nil, service.NotFound("company", in.CompanyID)
	}
	return nil, nil, errors.New("give company_id or person_id")
}

func newestTouches(xs []model.Touch) []model.Touch {
	out := append([]model.Touch{}, xs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}

func newestSignals(xs []model.SignalView) []model.SignalView {
	out := append([]model.SignalView{}, xs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}

type importIn struct {
	Companies []model.CompanyRecord `json:"companies,omitempty"`
	People    []model.PersonRecord  `json:"people,omitempty"`
	Segment   string                `json:"segment" jsonschema:"dream100, integrator, industry, science, foundation, community or other — for companies created by this import"`
	Tier      int                   `json:"tier,omitempty"`
	DryRun    bool                  `json:"dry_run,omitempty"`
	// LegalBasis is required when people are imported.
	LegalBasis string `json:"legal_basis,omitempty" jsonschema:"for people: consent, legitimate_interest, contract or none — why they may be mailed"`
	LegalNote  string `json:"legal_note,omitempty" jsonschema:"where the list comes from and why its basis holds"`
}

func (t *tools) importRecords(ctx context.Context, _ *mcp.CallToolRequest, in importIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, !in.DryRun)
	if err != nil {
		return nil, nil, err
	}
	format := "people"
	if len(in.People) == 0 {
		format = "companies"
	}
	var basis *model.LegalBasis
	if len(in.People) > 0 {
		if basis, err = service.ImportBasis(in.LegalBasis, in.LegalNote); err != nil {
			return nil, nil, err
		}
	}
	plan, err := t.svc.ImportWithBasis(v.Login, format, in.Companies, in.People, in.Segment, in.Tier, in.DryRun, basis)
	if err != nil {
		return nil, nil, err
	}
	return nil, plan, nil
}

func (t *tools) logTouch(ctx context.Context, _ *mcp.CallToolRequest, in service.TouchInput) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	x, err := t.svc.LogTouch(v.Login, in)
	if err != nil {
		return nil, nil, err
	}
	return nil, x, nil
}

type updatePersonIn struct {
	PersonID string              `json:"person_id"`
	Update   service.PersonInput `json:"update,omitempty"`
	Moved    *service.MoveInput  `json:"moved,omitempty" jsonschema:"set when the person left their company"`
}

func (t *tools) updatePerson(ctx context.Context, _ *mcp.CallToolRequest, in updatePersonIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	var p model.Person
	if in.Moved != nil {
		if p, err = t.svc.MovePerson(v.Login, in.PersonID, *in.Moved); err != nil {
			return nil, nil, err
		}
	}
	if in.Update != (service.PersonInput{}) {
		if p, err = t.svc.UpdatePerson(v.Login, in.PersonID, in.Update); err != nil {
			return nil, nil, err
		}
	}
	if p.ID == "" {
		return nil, nil, errors.New("nothing to change: give update or moved")
	}
	return nil, p, nil
}

func (t *tools) addEvent(ctx context.Context, _ *mcp.CallToolRequest, in service.EventInput) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	e, err := t.svc.CreateEvent(v.Login, in)
	if err != nil {
		return nil, nil, err
	}
	return nil, e, nil
}

func (t *tools) pipeline(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	r, err := t.svc.Report(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	return nil, r, nil
}

// createDealFromCompanyDesc describes the hand-over of an outreach company
// into the CRM, the same as crm_create_deal with handover true.
const createDealFromCompanyDesc = "Create the CRM deal of an outreach company (company_id): the deal opens in the pipeline and stage set for the company's category (CRM Settings → Where deals start), with the chosen people (person_ids; by default everyone who replied or answered commercially, the furthest first as the main contact) and a pinned note of the history; the company leaves the daily rotation. Refused until a person there has answered commercially (booked a meeting or asked for a proposal), and refused when the company already has a deal. Nothing is created in Pipedrive. Confirm with the user before calling."

type dealFromCompanyIn struct {
	CompanyID string   `json:"company_id"`
	PersonIDs []string `json:"person_ids,omitempty" jsonschema:"the people on the deal; default: those who replied or answered commercially"`
}

func (t *tools) createDealFromCompany(ctx context.Context, _ *mcp.CallToolRequest, in dealFromCompanyIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	x, err := t.svc.CreateCompanyDeal(v.Login, in.CompanyID, service.HandoverInput{PersonIDs: in.PersonIDs})
	if err != nil {
		return nil, nil, err
	}
	return nil, t.briefDeal(t.svc.View(), x), nil
}

type progressIn struct {
	Segment string `json:"segment,omitempty" jsonschema:"dream100, integrator, industry, science, foundation, community or other; all segments when empty"`
	Weeks   int    `json:"weeks,omitempty" jsonschema:"how many weeks back, 12 by default"`
}

func (t *tools) progress(ctx context.Context, _ *mcp.CallToolRequest, in progressIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	p, err := t.svc.Progress(in.Segment, in.Weeks)
	if err != nil {
		return nil, nil, err
	}
	return nil, p, nil
}

type actionsIn struct {
	Segment string `json:"segment,omitempty" jsonschema:"only this category (dream100, integrator, industry, science, foundation, community, other); all when empty"`
	viewIn
}

func (t *tools) actions(ctx context.Context, _ *mcp.CallToolRequest, in actionsIn) (*mcp.CallToolResult, any, error) {
	vis, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	who, err := in.preparedFor(vis.Login)
	if err != nil {
		return nil, nil, err
	}
	v := t.svc.View()
	if who != "" {
		v.Actions = model.PreparedFor(v.Actions, who)
	}
	names := companyNames(v)
	people := map[string]string{}
	for _, p := range v.People {
		people[p.ID] = p.Name
	}
	type row struct {
		model.ActionItem
		Person  string `json:"person,omitempty"`
		Company string `json:"company,omitempty"`
	}
	type group struct {
		Kind  string `json:"kind"`
		Title string `json:"title"`
		Items []row  `json:"items"`
	}
	out := struct {
		Date   string  `json:"date"`
		Groups []group `json:"groups"`
	}{Date: v.Today.Date, Groups: []group{}}
	for _, g := range v.Actions {
		x := group{Kind: g.Kind, Title: g.Title, Items: []row{}}
		for _, it := range g.Items {
			if in.Segment != "" && string(it.Category) != in.Segment {
				continue
			}
			x.Items = append(x.Items, row{ActionItem: it, Person: people[it.PersonID], Company: names[it.CompanyID]})
		}
		out.Groups = append(out.Groups, x)
	}
	return nil, out, nil
}

type addContentIn struct {
	service.ContentInput
}

func (t *tools) addContent(ctx context.Context, _ *mcp.CallToolRequest, in addContentIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	c, err := t.svc.CreateContent(v.Login, in.ContentInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, c, nil
}

type contentIn struct {
	Target string `json:"target,omitempty" jsonschema:"a person's or a company's id"`
}

func (t *tools) content(ctx context.Context, _ *mcp.CallToolRequest, in contentIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	return nil, struct {
		Content []model.Content `json:"content"`
	}{t.svc.ContentFor(in.Target)}, nil
}

type feedbackListIn struct {
	Status string `json:"status,omitempty" jsonschema:"open (default), done, wontfix or all"`
}

func (t *tools) feedbackList(ctx context.Context, _ *mcp.CallToolRequest, in feedbackListIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	status := in.Status
	switch status {
	case "":
		status = model.FeedbackOpen
	case "all":
		status = ""
	}
	list, err := t.svc.FeedbackList(status)
	if err != nil {
		return nil, nil, err
	}
	return nil, struct {
		Feedback []model.Feedback `json:"feedback"`
	}{list}, nil
}

type feedbackReplyIn struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

func (t *tools) feedbackReply(ctx context.Context, _ *mcp.CallToolRequest, in feedbackReplyIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	f, err := t.svc.ReplyFeedback(v.Login, in.ID, in.Text)
	if err != nil {
		return nil, nil, err
	}
	return nil, f, nil
}

type feedbackCloseIn struct {
	ID     string `json:"id"`
	Status string `json:"status,omitempty" jsonschema:"done (default) or wontfix"`
	Reply  string `json:"reply" jsonschema:"the change made, or why not"`
}

func (t *tools) feedbackClose(ctx context.Context, _ *mcp.CallToolRequest, in feedbackCloseIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	status := in.Status
	if status == "" {
		status = model.FeedbackDone
	}
	if status == model.FeedbackOpen {
		return nil, nil, errors.New("close is done or wontfix")
	}
	f, err := t.svc.SetFeedbackStatus(v.Login, in.ID, status, in.Reply)
	if err != nil {
		return nil, nil, err
	}
	return nil, f, nil
}
