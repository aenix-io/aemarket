# Personal assistant

The assistant of an aemarket or aefin user is that user's own Claude: their Claude account in claude.ai, Claude Desktop or Claude Code, connected to the product over MCP and signed in as them. The products do not call a model and hold no model key. Each product gives the user's Claude its data tools, the user's personal space (dashboards, preferences, alert rules, the change log and the alert inbox) and ready-made prompts; whatever Claude wants to change in the space or in the product's data goes to the user as a proposal, which they apply or discard in the product.

The core lives in `pkg/platform/assistant` and the interface in `web/src/ui/assistant`. A product registers its read tools, its preference catalogue, its events, its write actions and its own prompts; aefin imports both parts from this repository.

## How a Claude connects

The product's MCP endpoint is `/mcp`, served with OAuth 2.1 from `pkg/platform/authn` (dynamic client registration, PKCE, the user's consent). A Claude that adds the endpoint is sent through the product's own sign-in, and the token it gets carries the user's identity. Every call is then checked with that user's rights, the same as in the UI: a viewer's Claude reads what the viewer reads, an editor's Claude may also use the product's write tools, and an administrator's Claude sees what an administrator sees. Nothing is shared between users, and there is no service account.

- Claude Code: `claude mcp add --transport http aemarket https://<host>/mcp`, then `/mcp` in Claude Code to sign in.
- claude.ai and Claude Desktop: Settings › Connectors › Add custom connector with the same address; on a Team or Enterprise plan an owner of the Claude organisation may have to add the connector first.

The "Connect your Claude" page (`/my/claude`) shows the address with a copy button, the Claude Code command, the steps for claude.ai and Claude Desktop, and the prompts the user's Claude will list. The address is the product's public URL plus `/mcp`, or the page's own origin when the server has no public URL configured.

## MCP tools of the assistant

The product's MCP server is built for each request with the caller's identity; next to the product's own tools (`sales_*`, `crm_*`, `content_*` in aemarket; aefin's finance tools) it carries the assistant's tools, all prefixed `assistant_`:

| Tool | What it does |
|---|---|
| `assistant_my_space` | The user's dashboards with their widgets, preferences, alert rules and the change log (with whether each change can still be undone); the catalogue of what can be personalised and the read tools widgets may use. Read-only. |
| `assistant_alerts` | The user's alert inbox, newest first. Read-only. |
| `assistant_preview_widget` | Evaluates a declarative widget as the user, without saving it: the value, the points or the first ten rows, or the error. Read-only. |
| `assistant_propose_dashboard` | Proposes a new dashboard or a changed one (the same id replaces it). |
| `assistant_propose_delete_dashboard` | Proposes deleting a dashboard. |
| `assistant_propose_prefs` | Proposes a patch of the user's preferences: landing screen, hidden and pinned sections, density, per-screen defaults. |
| `assistant_propose_rule` | Proposes an alert rule, or a replacement for one with the same id. |
| `assistant_propose_delete_rule` | Proposes removing an alert rule. |
| `assistant_propose_<action>` | Proposes a product action, such as `assistant_propose_create_task` in aemarket; offered only to a caller allowed to apply it (an editor for a task). Its input goes under `input`. |
| `assistant_proposals` | The proposals Claude made for this user, newest first, optionally by status: pending, applied, discarded (with the user's reason) or withdrawn. Read-only. |
| `assistant_withdraw_proposal` | Takes back a pending proposal that is wrong or replaced. |

Every propose tool validates its input the way the apply step will (a dashboard's sources must be read tools, preferences must fit the catalogue, a rule must name a known event), so a bad proposal goes back to Claude as a tool error and never reaches the inbox. The input of a product action is checked against the schema its tool shows, before the product reads it and again at Apply: a field the schema does not name is an error, so a proposal cannot carry what the user does not see. Every propose tool takes an optional `reason`: the evidence Claude saw (which records, how many times, over which period), shown to the user next to Apply. A user may have at most 50 pending proposals; the 200 latest decided ones are kept for the audits to read.

## Proposals: Claude proposes, the user applies

A proposal is stored in the user's folder of personal files (`<files>/assistant/<login>/proposals.json`), never in another user's. It holds the kind, a one-line summary, the reason, short details (a dashboard's widgets and filters, a rule's event and conditions, every preference with its new value), the payload and the status. Nothing in the space or the data changes when it is made.

In the product the top bar's Assistant button (`mod+.`) opens the inbox panel on the right: the Proposals tab lists the pending proposals, each with Apply and Discard. Apply runs the change as the user who presses it, records it in the change log of the user's space and offers Undo; the change log in My settings keeps Undo too. Discard asks for an optional reason, which the user's Claude reads back through `assistant_proposals`, so it does not propose the same thing again. Applying is looked up only among the caller's own proposals, so nobody can apply another user's, and a product action is checked again at Apply: a proposal made while the user could edit is refused once they only read. The button's badge counts the pending proposals and the unread alerts; the UI reads them again every minute and when the tab comes back into view, because the user's Claude works elsewhere.

Proposals cover:

- creating, changing and deleting a dashboard or view;
- changing the user's preferences;
- adding and removing an alert rule;
- product actions such as creating a task in aemarket (this one needs edit rights).

aefin offers no product action: closing a month and confirming a categorisation stay with the owner in the browser. Salaries come only through the reports, which hide them from everyone but administrators, and that includes their Claude.

The command palette offers "Assistant proposals", "My alerts" and "Connect your Claude".

## Prompts

The server also lists MCP prompts, the ready-made jobs a user starts from their Claude (in Claude Code as `/mcp__aemarket__<name>`). Every prompt ends with the same context: who the user is and with which rights, that the tools run with those rights, that changes go through the propose tools with a reason, that Claude reads `assistant_proposals` first, and the product's description with the routes of its records, so every number gets its link.

- `dashboard` (argument `about`): read the space and the data, design two to six widgets, check each with `assistant_preview_widget`, then propose the dashboard.
- `weekly_audit`: the personal audit as far as the data allows today. Claude reads the space, the change log, the alerts, its earlier proposals with what the user did with them, and the user's own records; it proposes at most five improvements with their evidence and skips what the user discarded. The findings are for the user only. The audit that reads a uniform action log across products comes with that log (platform-2027, "Помощник: аудит работы и предложения улучшений").
- `company_audit`, for administrators only: it is neither listed nor served to anyone else. It is run by the personal Claude of any user with administrator rights, under their own account. The product keeps the date and the administrator of the last company audit (`<files>/assistant/company-audit.json`) and puts them into the prompt, so audits by several administrators do not repeat each other.
- A product adds its own: aemarket has `next_steps` (a task proposed for every open deal without a next step) and `dream100_week` (the week's outreach, with a dashboard or an alert where the user keeps checking by hand); aefin has its own finance prompts.

## The user's space

Each user's space is one YAML file in the data repository, `assistant/users/<login>.yaml`, written with one commit per change:

- `dashboards`: name, pinned to the sidebar, order and widgets;
- `prefs`: landing screen, hidden and pinned sidebar sections, density, and per screen default filters, columns and field order;
- `rules`: alert rules;
- `changes`: the last 50 applied changes with what they replaced, for Undo; a change applied from a proposal is marked as Claude's.

A widget is declarative: kind (`kpi`, `chart`, `table`, `list`), a source (a read tool, its arguments and the path of the rows in its result), filters, grouping with an aggregate, columns, sort, limit and a link template such as `/crm/deals/{id}`. The server evaluates widgets by calling the product's read tool as the user, over an in-memory MCP connection to the product's own server, so a dashboard shows the same numbers as the screens and nothing more. Only the tools the product lists as read tools may feed a widget.

The user edits the space without Claude too. "My dashboards" lists the dashboards: rename, reorder, pin or unpin, delete, and remove widgets. "My settings" shows the preferences and alert rules with a Reset for each and the change log with Undo. Global settings stay admin-only and are not reachable from the space.

## Alerts

A product emits events (aemarket: a deal created, moved or won; aefin: a statement line imported). A user's rule names an event and conditions on its fields ("a deal over 50,000 moves"); a matching event goes to the user's alert inbox, shown in the Alerts tab of the panel, counted on the Assistant button and readable by the user's Claude through `assistant_alerts`. Events reach only users who can read the product.

## HTTP

All routes are under `/api/assistant/` and need a signed-in user with read access; personal routes act only on the caller's own space and proposals.

- `GET status`: the product, the catalogue, the caller's rights, the MCP address, the number of pending proposals and the prompts the caller's Claude will list;
- `GET proposals` (optionally `?status=`), `POST proposals/{id}/apply`, `POST proposals/{id}/discard` (`{"reason": "…"}`); applying takes the browser's session and answers a bearer token with 403, because the assistant's token carries its user's rights;
- `GET space`; `PUT` and `DELETE dashboards/{id}`; `POST dashboards/order`; `GET dashboards/{id}/data`;
- `PUT prefs`; `DELETE rules/{id}`; `POST changes/{id}/undo`;
- `GET alerts`, `POST alerts/read`.

## Configuration

The assistant needs no configuration of its own: the spaces live in the data repository and the proposals, alerts and the last company audit under the product's files directory. The MCP address shown to users is derived from the product's public URL (`AEMARKET_PUBLIC_URL`, `AEFIN_PUBLIC_URL`).

## Testing

Go tests in `pkg/platform/assistant` connect an MCP client to a test product's server for each kind of caller: the tool list by rights, widget preview with the user's rights, propose then list, apply and undo, discard with a reason and withdraw, bad proposals returned to Claude, a user who cannot apply or discard another user's proposal, a reader who cannot apply an action, the prompts (a non-admin neither lists nor gets `company_audit`; the last company audit is remembered) and the HTTP routes. In `internal/server` the end-to-end tests run aemarket's real server: a user's Claude connects to `/mcp` with an OAuth bearer token, proposes a dashboard, a task and a rule, and the user applies, undoes and discards them through the HTTP API, with the alert of the applied rule arriving. Vitest covers the Assistant button, the inbox (apply, undo, discard with a reason, the empty state), Connect your Claude, the dashboards and the settings page.
