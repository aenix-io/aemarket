package assistant

import (
	"fmt"
	"strings"
)

// Prompts are the prompt templates the caller may use: the platform's
// (dashboard, weekly_audit and, for administrators, company_audit) and the
// product's own. An admin-only prompt is not even listed to others.
func (a *Assistant) Prompts(c Caller) []Prompt {
	var out []Prompt
	for _, p := range append(a.platformPrompts(), a.cfg.Product.Prompts...) {
		if p.AdminOnly && !c.Admin {
			continue
		}
		out = append(out, p)
	}
	return out
}

// PromptText writes one prompt for the caller. An admin-only prompt is
// refused to anyone else, whether it was listed to them or not.
func (a *Assistant) PromptText(c Caller, name string, args map[string]string) (string, error) {
	if !c.Read {
		return "", forbidden("this account has no access")
	}
	for _, p := range append(a.platformPrompts(), a.cfg.Product.Prompts...) {
		if p.Name != name {
			continue
		}
		if p.AdminOnly && !c.Admin {
			return "", forbidden("the prompt " + name + " is for administrators only")
		}
		for _, arg := range p.Args {
			if arg.Required && strings.TrimSpace(args[arg.Name]) == "" {
				return "", badRequest("the prompt %s needs the argument %s", name, arg.Name)
			}
		}
		text, err := p.Text(c, args)
		if err != nil {
			return "", err
		}
		return text + "\n\n" + a.context(c), nil
	}
	return "", ErrNotFound
}

// context is what every prompt ends with: who the user is, how the tools
// work and what the product's data means.
func (a *Assistant) context(c Caller) string {
	p := a.cfg.Product
	role := "can read"
	switch {
	case c.Admin:
		role = "is an administrator"
	case c.Write:
		role = "can read and edit"
	}
	name := c.Name
	if name == "" {
		name = c.Login
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Context: you are connected to %s as %s (login %s), who %s there. Today is %s.\n", p.Title, name, c.Login, role, a.cfg.Now().Format("Monday, 2 January 2006"))
	b.WriteString(`- The tools of this connection run with the user's own permissions. If a tool refuses or a field is hidden, the user is not allowed to see it: say so and do not try to work around it.
- Never guess a number, a name or a date: read it with the tools. Link every record and number to its page in the product, using the routes below.
- You cannot change the user's space or the product's data directly. The assistant_propose_* tools put a proposal into the user's Assistant inbox in the product, where they press Apply or Discard. Give each proposal a reason with the evidence.
- Before proposing, read assistant_proposals: do not repeat what is pending or what the user discarded.

`)
	b.WriteString(p.About)
	return b.String()
}

func (a *Assistant) platformPrompts() []Prompt {
	title := a.cfg.Product.Title
	return []Prompt{
		{
			Name: "dashboard", Title: "Build me a dashboard",
			Description: "Your Claude builds a personal dashboard in " + title + " about a topic and proposes it for you to apply.",
			Args:        []PromptArg{{Name: "about", Description: "what the dashboard is about, e.g. my open deals by stage", Required: true}},
			Text: func(c Caller, args map[string]string) (string, error) {
				return fmt.Sprintf(`Build me a personal dashboard in %s about: %s

Steps:
1. Read assistant_my_space: my dashboards (change one of them if it already covers this), the catalogue and the tools widgets may read.
2. Read the data with the product's tools to find which tool and fields answer it.
3. Design 2 to 6 widgets (KPIs first, then a chart, then a table with links to the records) and check each with assistant_preview_widget; fix the source path or fields until the preview shows real data.
4. Propose it with assistant_propose_dashboard, with a reason, and tell me in two sentences what it shows and that it waits in my Assistant inbox.`, title, strings.TrimSpace(args["about"])), nil
			},
		},
		{
			Name: "weekly_audit", Title: "Weekly personal audit",
			Description: "Your Claude reviews how you worked in " + title + " this week and proposes improvements for you alone.",
			Text: func(c Caller, _ map[string]string) (string, error) {
				return fmt.Sprintf(`Do my weekly personal audit in %s.

1. Read what exists about my work today: assistant_my_space (my dashboards, settings, alert rules and the log of changes to my space), assistant_alerts (what my rules caught), assistant_proposals (what you proposed before, what I applied and what I discarded and why), and my own records through the product's tools (what I own, what is due, what went quiet).
2. Look for repeated manual steps, things I check every day that a dashboard or an alert would show me, and follow-ups that are missing.
3. Propose at most five improvements with the assistant_propose_* tools, each with a reason that names the evidence (which records, how many, over which period). Skip anything I discarded before.
4. Finish with a short summary: what you looked at, what you proposed, and what you noticed but did not propose.

These findings are for me only.`, title), nil
			},
		},
		{
			Name: "company_audit", Title: "Company audit (administrators)", AdminOnly: true,
			Description: "Your Claude reviews how the team works in " + title + " as a whole and proposes changes of the process; for administrators only.",
			Text: func(c Caller, _ map[string]string) (string, error) {
				last, err := a.cfg.Files.LastCompanyAudit()
				if err != nil {
					return "", err
				}
				since := "There was no company audit before."
				if last.At != "" {
					since = fmt.Sprintf("The last company audit was started on %s by %s: look at what changed since then and do not repeat its findings.", last.At, last.Login)
				}
				if err := a.cfg.Files.SetCompanyAudit(CompanyAudit{At: stamp(a.cfg.Now()), Login: c.Login}); err != nil {
					return "", err
				}
				return fmt.Sprintf(`Do the company audit of %s. %s

1. Read the team's data through the product's tools with my administrator rights: where work gets stuck, which fields nobody fills in, where the rules are bypassed, who is overloaded, which features nobody uses.
2. Work with aggregated figures; do not single out a person's private findings.
3. Write a report: each finding with its evidence (which records, how many, over which period) and a concrete change of the process. Where a finding is a change of my own space (a dashboard or an alert for me as an administrator), propose it with the assistant_propose_* tools.`, title, since), nil
			},
		},
	}
}
