# Personal assistant

Every user of aemarket and aefin can ask their own assistant about the data in plain language, have it build personal dashboards and views, and have it change how the tool behaves for them. The assistant is a platform feature: its core lives in `pkg/platform/assistant` and its interface in `web/src/ui/assistant`, and each product only registers its data tools, its preference catalogue, its events and its write actions. aefin imports both parts from this repository.

## Where the user asks

The top bar has an "Ask AI" button next to search; it opens the assistant panel on the right with the input focused. `mod+.` (Ctrl+. or ⌘.) does the same outside text fields; `mod+J` is taken by the campaign editor and by browsers. In the command palette (`mod+K`) every non-empty query also offers "Ask AI: <query>"; a query that starts with `?` or ends with `?` puts that row first, so a question typed into search goes to the assistant with Enter.

The panel keeps the conversation: answers stream in as they are written, each tool the assistant reads shows as a short step ("Reading deals"), and suggestions are offered for an empty conversation. History lists the user's earlier conversations; a conversation can be continued or deleted. On a phone (below 900 px) the panel covers the screen; on a desktop it is 440 px wide over the content.

## How an answer is grounded

The assistant has no data of its own. It reads through the product's MCP tools, run in process for the signed-in user: the product builds its MCP server with the visitor of the request, and the platform connects to it over an in-memory transport. The same service layer and permission checks apply as in the UI and in MCP, so an assistant answer never contains what the user cannot see. Only the tools the product lists as read tools are offered to the model.

The system prompt tells the model to put every number it states on a link to the record or report behind it, using the product's route patterns (for example `/crm/deals/<id>` or `/reports/runway`). The panel renders only links inside the product as links; other URLs stay text.

## Write actions: propose, then Apply

The model never writes. Its write tools only create a proposal, which the panel shows as a card with a summary and the buttons Apply and Discard. Apply runs the change as the user, records it in the change log of the user's space and offers Undo. Proposals cover:

- creating, changing and deleting a dashboard or view;
- changing the user's preferences;
- adding and removing an alert rule;
- product actions such as creating a task in aemarket (this one needs edit rights).

aefin offers no product action: closing a month and confirming a categorisation stay with the owner in the browser, and the service refuses them for an MCP caller anyway. Salaries come only through the reports, which hide them from everyone but administrators, the assistant included.

## The user's space

Each user's space is one YAML file in the data repository, `assistant/users/<login>.yaml`, written with one commit per change:

- `dashboards`: name, pinned to the sidebar, order and widgets;
- `prefs`: landing screen, hidden and pinned sidebar sections, density, and per screen default filters, columns and field order;
- `rules`: alert rules;
- `changes`: the last 50 applied changes with what they replaced, for Undo.

A widget is declarative: kind (`kpi`, `chart`, `table`, `list`), a source (a read tool, its arguments and the path of the rows in its result), filters, grouping with an aggregate, columns, sort, limit and a link template such as `/crm/deals/{id}`. The server evaluates widgets by calling the tool as the user, so a dashboard shows the same numbers as the screens and nothing more. The assistant can preview a widget before proposing it.

The user edits the space without the assistant too. "My dashboards" lists the dashboards: rename, reorder, pin or unpin, delete, and remove widgets. "My settings" shows the preferences and alert rules with a Reset for each and the change log with Undo. Global settings stay admin-only and are not reachable from the space.

## Alerts

A product emits events (aemarket: a deal created, moved or won; aefin: a statement line imported). A user's rule names an event and conditions on its fields ("a deal over 50,000 moves"); a matching event goes to the user's alert inbox, shown with a count on the Ask AI button and in the panel's Alerts tab. Events reach only users who can read the product.

## Conversations

Conversations are stored as JSON files under the product's files directory (`<files>/assistant/<login hash>/<id>.json`), not in the data repository: they are personal and change with every answer. The stored transcript is append-only and replayed unchanged, including thinking blocks, so prompt caching and the model's preserved thinking keep working.

## Model and configuration

The client is the official Go SDK (`anthropic-sdk-go/v2`), streaming, with adaptive thinking, automatic prompt caching and the server-side refusal fallback. `ANTHROPIC_API_KEY` comes from the optional Kubernetes secret `assistant`. The model is `<PRODUCT>_ASSISTANT_MODEL` (default `claude-fable-5-2`, the most capable model) and the effort `<PRODUCT>_ASSISTANT_EFFORT` (default `high`). Without a key the panel says that the assistant is not connected, and everything else works as before. The key is never logged.

## HTTP

All routes are under `/api/assistant/` and need a signed-in user with read access; personal routes write only the caller's own space.

- `GET status`; `POST ask` (a server-sent event stream: `conversation`, `text`, `tool`, `proposal`, `done`, `error`);
- `GET conversations`, `GET` and `DELETE conversations/{id}`;
- `GET space`; `PUT` and `DELETE dashboards/{id}`; `POST dashboards/order`; `GET dashboards/{id}/data`; `POST widgets/preview`;
- `PUT prefs`; `DELETE rules/{id}`;
- `POST proposals/{id}/apply`, `POST proposals/{id}/discard`, `POST changes/{id}/undo`;
- `GET alerts`, `POST alerts/read`.

## Testing

Go tests use a scripted fake model: tool routing, permissions (a reader cannot create a task, the read allowlist holds), propose then apply and undo, widget evaluation, preferences validation and alerts. An end-to-end test runs the product's real server with the fake model and drives a question through the SSE stream. Vitest covers the panel, the palette's Ask row, the dashboards and the settings page. A loopback-only `--dev-assistant-fake` flag runs the fake model for screenshots.
