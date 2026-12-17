# CRM: deals, pipelines, fields, forms and dashboards inside aemarket

The owner's request (2026-12-17): stop paying for Pipedrive, which is slow and
locks half of its features behind higher plans, and keep the whole commercial
cycle in aemarket. Everything accumulated in Pipedrive moves over: pipelines,
deals, contacts, companies, activities, notes, mail and files. Every deal
carries the money fields good analytics needs. Companies, people and deals get
custom fields that the team adds and orders on the card itself. Our sites and
the conference CFP collect submissions through our own form engine. The
dashboards cover what Pipedrive holds today and what we start tracking now.

## What is in Pipedrive (2026-12-17)

| Object | Count | Notes |
| --- | --- | --- |
| Pipelines | 14 | 89 stages; only "Dream 100" sets stage probabilities |
| Deals | 398 | 216 open, 181 lost, 1 won; EUR 223, USD 175; 63 with a value; no deal has a probability; 3 an expected close date |
| Leads | 110 | not archived, not converted |
| People | 943 | 5 custom fields (job title, LinkedIn, summaries, country, GitHub/X) |
| Organizations | 489 | 5 custom fields (MAP link, chat link, client status, summaries, meetings summary) |
| Deal fields | 119 | 70 custom; most come from web forms (UTM, GDPR consent, workshop and CFP answers) |
| Activities | 1729 | 877 tasks, 840 calls, the rest meetings, deadlines, one email; 51 not done |
| Notes | 1691 | HTML, attached to a deal, a person and/or an organization |
| Mail threads | about 960 | 395 inbox, 559 sent, 4 drafts |
| Files | 3309 | 570 MB; 2723 are images inlined in mail; 586 real attachments (416 MB) |
| Web forms | 22 | aenix.io: discovery, demo, partner, course, six lead magnets, each in EN and DE; workshop registrations EN and RU; the AenixCon CFP |
| Users | 1 | one paid seat |

Lost reasons are free text with spelling variants ("не выходят на связь",
"не выходит на связь", "дубль", "Дубль"); the import maps them to a short
managed list and keeps the original text in the note.

## Account-based

aemarket is account-based. The company is the record everything rolls up to:
its people (the buying committee with roles), its deals, its activities,
notes, mail, signals and touches. The Dream 100 and integrator work is
account-based marketing by definition, our deals are enterprise sales to
several people at once, partners are companies too, and an analysis of "who
buys" needs the account, not the contact who happened to fill in a form.

A deal belongs to one company and names the people on it, one of them primary.
A person without a company is allowed and keeps working the way the person-centred
segments already do: a course seat, a workshop registration or a CFP
submission from an individual creates a deal (or a lead) on the person alone.
When the person's employer is known, the form engine matches or creates the
company by email domain and name, and the deal moves to the company.

## Storage

The same private git repository, new directories:

```
crm/pipelines.yaml                  pipelines and their stages
crm/fields.yaml                     custom field definitions for company, person and deal
crm/layouts.yaml                    the order and sections of fields on each card
crm/lists.yaml                      managed value lists: lost reasons, deal types, sources, products
deals/<id>.yaml                     one deal or lead
activities/<yyyy>/<mm>/<id>.yaml    one task, call, meeting or deadline
notes/<yyyy>/<mm>/<id>.yaml         one note
mail/<yyyy>/<mm>/<thread-id>.yaml   one mail thread with its messages
files/<yyyy>/<mm>/<id>.yaml         one file's metadata; the bytes live in the blob store
forms/<id>.yaml                     one form definition
submissions/<yyyy>/<mm>/<id>.yaml   one form submission
```

File bytes do not go into git. They live in a blob store addressed by SHA-256:
a directory on a volume (`AEMARKET_FILES_DIR`), served only to signed-in users
at `GET /api/files/{id}`. Pipedrive mail images inlined in messages are
stored the same way and referenced from the message body.

The scale (a few thousand deals, tens of thousands of activities and notes)
fits the in-memory model the rest of aemarket already uses; the dashboards are
derived in memory like the pipeline report.

## Model

### Pipeline and stage

A pipeline has `id`, `name`, `order`, `archived`, and its `stages` in order.
A stage has `id`, `name`, `probability` (0–100), `rotting_days` (a deal left in
the stage longer is flagged; 0 is never) and `kind`: `open` for a working
stage, `won` or `lost` for a terminal stage that closes the deal (the
Pipedrive pipelines with "Клиент", "Declined" or "Lost" stages keep them as
stages of that kind).

### Deal

| Field | Meaning |
| --- | --- |
| `title` | the deal's name |
| `company_id`, `person_ids`, `primary_person_id` | the account, the people on the deal, the main contact |
| `pipeline_id`, `stage_id` | where it stands; empty on a lead |
| `status` | `lead` (not qualified yet, outside the pipelines), `open`, `won`, `lost` |
| `owner` | the login responsible |
| `amount`, `currency` | the deal's value; with line items, their total |
| `items` | line items: `product` (from the products list: an edition, support, services, training, an event seat), `quantity`, `unit_price`, `discount_pct`, `recurring` |
| `billing` | `one_time`, `monthly` or `annual`: how `amount` is paid |
| `contract_months` | the term of a recurring contract |
| `probability` | the owner's own probability; empty means the stage's |
| `forecast` | `pipeline`, `best_case`, `commit`, `omitted`; empty means derived from the probability (below 40 pipeline, 40–69 best case, 70 and up commit) |
| `expected_close` | the day the owner expects to close |
| `deal_type` | `new_business`, `expansion`, `renewal`, `partner`, `services`, `training`, `event` |
| `source` | `inbound`, `outbound`, `dream100`, `integrator`, `partner`, `event`, `referral`, `community`, `other` |
| `source_detail`, `form_id`, `submission_id`, `utm` | where it came from: the form and the submission, UTM source, medium, campaign, content and term |
| `partner_company_id` | the partner or integrator the deal goes through |
| `competitors` | who else is in the deal |
| `next_step`, `next_step_at` | what happens next and when |
| `won_at`, `lost_at`, `lost_reason`, `lost_note` | the close; the reason comes from the managed list |
| `stage_history` | every stage the deal entered: `stage_id`, `at`, `by` |
| `fields` | custom field values by key |
| `pipedrive_id`, `pipedrive_lead_id` | the origin of an imported deal |
| `created_at`, `created_by`, `updated_at` | |

Derived on read, never stored: `amount_report` (in the report currency with the
`fx` table of `sales.yaml`), `weighted` (amount × probability), `mrr` and
`arr` for recurring deals, `days_in_stage`, `rotting`, `age_days`.

### Activity

`kind` (`task`, `call`, `meeting`, `email`, `deadline`, `lunch`), `subject`,
`due` (a day), `due_time`, `duration_min`, `done`, `done_at`, `owner`,
`deal_id`, `company_id`, `person_ids`, `note`, `location`, `pipedrive_id`. A done
call or meeting with a person also counts as a touch of the outreach
(`met`), so the warmth of the person reflects it.

### Note, mail, file

A note has `body` (Markdown; imported HTML is converted), `by`, `at`,
`pinned`, and the deal, company and person it is attached to. A mail thread has
`subject`, `participants`, the deal, company and people it is linked to, and
`messages` (`from`, `to`, `cc`, `at`, `subject`, `body_html`, `body_text`,
`file_ids`). A file has `name`, `size`, `type`, `sha256`, `by`, `at` and its
links.

### Custom fields and layouts

A field definition has `key` (stable, generated from the label on creation),
`entity` (`company`, `person`, `deal`), `label`, `type` (`text`, `textarea`,
`number`, `money`, `percent`, `date`, `select`, `multiselect`, `checkbox`,
`url`, `email`, `phone`, `company`, `person`), `options` (for selects: `value`,
`label`, `color`), `required`, `help`, `archived`, `pipedrive_key`. Values
live in the record's `fields` map, so adding a field never touches existing
files.

A layout is per entity: `sections`, each with a `title`, `collapsed` and an
ordered list of field keys, built-in fields (`amount`, `stage_id`, `owner`
and so on) and custom ones alike. The card renders exactly that order; an
editor moves fields by dragging them within and between sections, renames
sections and hides fields. A field missing from the layout is shown at the end
of the last section, so a new field is never invisible.

### Managed lists

`crm/lists.yaml` holds the values the analytics groups by: `lost_reasons`,
`deal_types`, `sources`, `products` (name, default price, currency, billing).
Admins edit them in Settings.

### Forms and submissions

A form has `slug`, `title`, `language`, `fields`, `target` and delivery
settings:

- `fields`: each with a `key`, `label`, `type` (as custom fields, plus
  `consent` and `hidden`), `required`, `options`, `placeholder`, `help`, and
  `maps_to`: `person.name`, `person.first_name`, `person.last_name`,
  `person.email`, `person.title`, `person.linkedin`, `person.phone`,
  `company.name`, `company.website`, `company.country`, `deal.title`,
  `deal.<custom key>`, `person.<custom key>`, `company.<custom key>`, or
  nothing (kept on the submission only);
- `target`: `lead` or `deal` with `pipeline_id` and `stage_id`, the `source`,
  the deal title template (`{company} — {form}`) and the `owner`;
- `redirect_url` or a thank-you message, `notify` (logins mailed on each
  submission), `allowed_origins` for embedding, `active`.

A submission keeps every answer, the UTM parameters and the page it came from,
the visitor's IP and user agent, and what it created: `person_id`,
`company_id`, `deal_id`. Its `status` is `new`, `processed` or `spam`. For a
CFP, submissions also hold `reviews`: `by`, `score` (1–5), `comment`; the
review screen shows the average and lets the program committee sort by it.

Public endpoints, without sign-in, CORS limited to the form's origins:

- `GET /f/{slug}`: the form as a page of its own;
- `GET /f/{slug}.js`: a script that renders the form into
  `<div data-aemarket-form="{slug}">` on any of our sites, styled by CSS
  variables the site can override;
- `POST /f/{slug}`: the submission (JSON or form-encoded).

Spam protection: a hidden honeypot field, a minimum fill time signed into the
rendered form, a per-IP rate limit and an optional Cloudflare Turnstile key.

Processing a submission: find the person by email (then LinkedIn, then name and
company), else create them; find the company by the email's domain or the
given name, else create it (free mail domains never create a company); create
the lead or deal in the target with the mapped fields and the UTM parameters;
log a touch `engaged` with the form's name, so the outreach sees the person
reach out; notify the owner.

## Dashboards

One Dashboards screen with a period selector, filters by pipeline, owner,
segment and source, every number linking to the deals behind it:

- the open pipeline: value, weighted value and count by stage of each
  pipeline, as a funnel;
- the forecast: weighted and committed value by expected close month, and
  best case on top;
- bookings: won value per month, new business against expansion and renewal,
  new ARR;
- win rate and sales cycle: won against closed per month, median days from
  creation to a win, per source and per segment;
- conversion: what share of deals entering each stage reaches the next, and
  the median days in each stage (from `stage_history`);
- lost reasons per period with their value;
- sources and campaigns: leads, deals, pipeline value and won value by
  source, UTM campaign and form;
- hygiene: open deals without a next step, past their expected close, rotting
  in a stage, without an amount;
- activity: tasks, calls and meetings done per week by owner, overdue tasks;
- forms: submissions per form per week and how many became deals;
- outreach to revenue: for Dream 100 and integrators, the companies with a
  deal, the pipeline and won value per segment, next to the outreach funnel.

## aemarket integration

- The Pipedrive hand-over becomes "Create deal": the same rule and button, a
  deal in the pipeline and stage `pipedrive.targets` names per category,
  without leaving the application.
- The company dossier shows its deals, activities, notes, mail and files;
  the person dossier the same for the person.
- Actions gets two groups: "Deals: next steps due" (overdue tasks and next
  steps of open deals) and "Deals going stale" (rotting or past the expected
  close).
- The Pipeline screen is replaced by Deals: a board per pipeline (drag a card
  to move the stage), a table with column choice and filters, and the deal
  card.
- MCP: `crm_deals`, `crm_deal`, `crm_create_deal`, `crm_update_deal`,
  `crm_move_deal`, `crm_add_activity`, `crm_complete_activity`, `crm_add_note`,
  `crm_dashboard`, `crm_submissions`.

## Migration from Pipedrive

`aemarket crm import-pipedrive --dump <dir>` reads a dump made by
`aemarket crm dump-pipedrive` (the API token from the environment) and writes
one commit per object kind. It is idempotent by `pipedrive_id`: run again, it
updates what changed and adds what is new, so the switch can be rehearsed and
then repeated on the day.

- Pipelines and stages are kept as they are, with Pipedrive ids remembered.
- Organizations match existing companies by domain, then by normalized name;
  unmatched ones are created with segment `other`. People match by email, then
  LinkedIn, then name within the company.
- Custom fields with at least one value, and every field a live web form fills,
  become field definitions with their labels and options; empty leftovers
  ("unused select — safe to delete") are skipped.
- Leads become deals with status `lead`.
- Activities, notes (HTML to Markdown), mail threads and real attachments come
  over with their links; inline mail images are stored for the mail bodies.
- The single Pipedrive user maps to `tym83`.

The switch: import, compare counts and sums with Pipedrive on a report, move
the site forms to the form engine, keep Pipedrive read-only for a month, then
cancel the subscription.

## Tasks and reminders

Activities are the tasks. Each has `remind_at` (a time; by default the morning
of `due` in `AEMARKET_TZ`) and `reminded_at`. The server checks every minute:
a reminder that is due shows in the header's bell for its owner, appears at the
top of Actions in "Due today", and is mailed to the owner from the service
mailbox when `crm.remind_by_mail` is on. A deal's `next_step_at` is a reminder
of its own. Activities are created from any card, from Actions, over MCP
(`crm_add_activity`) and by a sequence step.

## Mail inside the CRM

Every user connects their own Google Workspace mailbox (the existing Gmail
connector, the scopes widened to `gmail.modify` and `gmail.compose`). The
server syncs each connected mailbox through `history.list`, keeps the threads
whose participants include a person on record (or whose address domain belongs
to a tracked company), and links each thread to the people, the company and
the company's single open deal (or the deal the user picks). Mail stays in the
user's Gmail; aemarket stores the copy it shows.

From any person, company or deal card, "Write" opens a composer: from one of
the user's mailboxes, to the people of the record, with templates, the
placeholders and an optional "Ask Claude" that drafts the text over MCP. The
message is sent through the Gmail API in the user's own name, appears in their
Sent folder, and is logged as an `email` touch and on the thread. A reply in
the thread is answered from the same mailbox.

## Campaigns: our own newsletter service

A campaign is a mailing to a list: a segment, a saved filter of people, the
subscribers of a form, or an imported list. Its fields are `name`, `from`
(a sender identity), `subject`, `preheader`, `body` (structured blocks
rendered to responsive HTML and a plain-text part), `audience`,
`scheduled_at`, `status` (`draft`, `test`, `scheduled`, `sending`, `sent`,
`cancelled`) and per-recipient results.

**Composing with Claude.** `crm_campaign_draft` gives an agent the brief, the
audience and our design system (logo, colors, fonts, the footer); the agent
returns blocks (heading, text, image, button, two columns, quote, divider,
footer). The server, not the agent, renders the blocks into tested
table-based HTML that works in Outlook, Gmail and Apple Mail, with dark-mode
colors, inlined CSS, alt texts and a plain-text alternative, so a model never
writes raw HTML that breaks in a client. The editor shows a desktop and a
phone preview and a checklist before sending.

**Not burning the domain.** Bulk mail never goes through the people's Gmail
mailboxes and never from the main domain:

- campaigns go from a sending subdomain (`news.aenix.io` by default) through
  an SMTP relay with its own reputation (any relay works; Amazon SES is the
  cheapest), so a complaint against a newsletter cannot hurt the personal mail
  of `aenix.io`;
- the Deliverability screen checks the subdomain's SPF, DKIM, DMARC
  (`p=quarantine` at least), the return-path alignment, MX and the relay's
  bounce domain by live DNS lookups, and blocks sending while one fails;
- every message has `List-Unsubscribe` with one-click unsubscribe (RFC 8058),
  a visible unsubscribe link and the postal address; an unsubscribe, a hard
  bounce and a complaint go to the suppression list at once and are honoured
  by every campaign and sequence;
- a new sending domain ramps up: a daily volume that starts at 50 and grows
  only while the bounce rate stays under 2% and complaints under 0.1%; a
  campaign above the day's allowance is spread over days;
- sending is throttled per receiving provider (Gmail, Microsoft, others) and
  sorted so engaged recipients go first;
- open tracking is off by default (pixels hurt the inbox placement and Apple
  hides them anyway); click tracking is on a branded link domain or off;
- the content check before sending flags spam words in the subject, an
  image-only body, a missing plain-text part, too many links and links to
  shorteners;
- consent is recorded per person (`consent`: source, text, time, IP), and
  people without consent for marketing are not in a campaign's audience;
- bounces and complaints come back by the relay's webhook (SES through SNS)
  and are matched to the recipient.

Results per campaign: delivered, bounced, unsubscribed, complained, clicked,
and replies (read from the reply-to mailbox).

## Outreach: branching multi-person sequences

The account sequences of v3 become a graph that works on several people of a
company at once, by email and LinkedIn, with parameters:

```yaml
name: Dream 100 — multithread
applies_to: {segment: dream100, tier: 1}
people:
  roles: [decision_maker, champion, technical]
  max_parallel: 3          # people worked at the same time
  stagger: 2d              # the next person starts this much later
  min_seniority: manager
schedule:
  days: [mon, tue, wed, thu]
  window: "09:00-17:00"    # in the person's time zone when known
  mailbox_cap: 30
steps:
  - id: view
    linkedin: view_profile
  - id: comment
    linkedin: comment_post
    after: 1d
  - id: connect
    linkedin: connect
    after: 2d
    note: "{{personal}}"
  - id: branch_connect
    branch:
      - when: {connected: true}
        goto: li_message
      - when: {no_change_after: 5d}
        goto: email1
  - id: li_message
    linkedin: message
    template: li-intro
    next: end
  - id: email1
    email: intro
    variants: [intro-a, intro-b]   # A/B, the winner by replies
  - id: branch_email
    branch:
      - when: {replied: true}
        goto: end
      - when: {bounced: true}
        goto: switch
      - when: {no_reply_after: 4d}
        goto: email2
  - id: email2
    email: follow-up
    thread: email1          # in the same thread
  - id: call
    task: call
    after: 3d
on_account:
  replied: {stop_all: true}          # anyone at the company answered
  meeting: {stop_all: true, create_deal: true}
  signal: {relevance_at_least: 3, restart_at: comment}
```

The rules:

- each person in the sequence has their own position in the graph; `branch`
  takes the first condition that holds and waits while none does;
- the conditions are `replied`, `bounced`, `connected`, `accepted`,
  `opened_profile`, `no_reply_after`, `no_change_after`, `stage_at_least`,
  `signal`, `person_left` and their `any`/`all`/`not`;
- LinkedIn steps (`view_profile`, `comment_post`, `connect`, `message`,
  `inmail`) stay manual by decision: each becomes a task in Actions with the
  text ready and a button that logs the touch, and the sequence moves on when
  the touch is logged;
- email steps go through the people's warmed mailboxes under the existing
  caps and approval rules; variants split the people evenly and the report
  shows reply rates per variant;
- the account events (`on_account`) apply to everyone in the company's
  sequence: an answer of one person stops the others, a meeting creates the
  deal in the CRM and hands the account over;
- the people are chosen by the parameters, the next one starts when someone
  finishes or switches, never more than `max_parallel` at once;
- every decision is in the sequence's history, the week-ahead plan replays
  the graph, and the playbook is checked as it is typed (unknown step ids,
  unreachable steps, cycles without a wait).

### How the graph runs

A graph playbook is one with `version: 2`, `people`, `schedule`,
`on_account`, or a step with `linkedin`, `email`, `branch`, `goto`, `next`,
`after` or `thread`; anything else is a linear playbook of v3 and runs as
before. The rules are pure (`pkg/sales/sequence_graph.go`) and each edge has
a table test; the executor (`internal/sequences`) applies them.

**People.** The candidates are the company's people in the switch order of
v3 (by `people.roles`, else the playbook's `roles`, the most senior first),
without the people the sequence already had, those who answered no, those
whose address bounced and those with a known level below `min_seniority`
(a person whose level is unknown stays in). The first `max_parallel` (1 when
unset) are chosen at the start; each next one starts `stagger` after the
latest start, and the sequence records "chose … starts on …". When a person
finishes, is switched, bounced, left or answered no, the next candidate takes
the free place on the same run, never more than `max_parallel` at once.
Nobody left to choose and nobody in the work finishes the sequence.

**Steps.** Each person has a step, the day they reached it and a visit
counter. `after` holds a step that many days after the person reached it;
`wait` waits that long and moves on; `next` leads to a step, to `end` (the
person is done) or to `switch` (the next person takes their place); without
`next` a step leads to the one below it, and the last one to `end`. `goto`
jumps. `when` and `unless` work as in v3.

- `branch` tries its arms in order and takes the first whose `when` holds;
  while none holds, the person waits on the branch. A person who left the
  company is ended unless an arm routes them first.
- `linkedin` and `task` steps are done by hand: each is a task in Actions
  ("LinkedIn tasks from sequences", or "Calls and tasks from sequences" for
  a task) with its text ready: the template named in `template:` or the
  `note:`, filled for the person (`{{personal}}` lines dropped), else a
  sentence for the action ("Send Anna Berg a connection request with a
  personal note."). The button logs the step's touch (`view_profile` →
  `profile_view`, `comment_post` → `comment_post`, `connect` →
  `connect_sent`, `message` → `message`, `inmail` → `inmail`, a call or a
  meeting → `met`, another task nothing; `touch:` overrides) and marks the
  step done; a touch of that kind logged elsewhere since the step began does
  the same.
- `email` makes one draft per visit through the approval queue and moves on
  when it is sent (the next step counts from the day it went) or skipped. With
  `variants`, the person gets the variant fewest people of the playbook got at
  that step (the first on a tie), recorded on the person and the draft, and
  kept on later visits. `thread: <step>` replies in the thread of the person's
  sent email of that step this round. An address that bounced ends the
  person at the next email step; a person without an address skips it.

**Conditions** read the person since they entered the sequence (or since
the latest restart): `replied`, `bounced`, `person_left` and `stage_at_least`
as in v3; `connected` (a LinkedIn connection at all), `accepted` (a
connection accepted since they entered), `opened_profile` (a
`profile_viewed` touch since they entered), `no_reply_after` (days since our
latest email to them without an answer), `no_change_after` (days since they
reached the current step), `signal: N` (company news of relevance N or more
since they entered), and `any`, `all`, `not`.

**Schedule.** On a day not in `days` (in the person's time zone: their
`timezone`, else guessed from their `location`, else the server's) a manual
step makes no task and an email step no draft; the person waits and says
why. The executor sends an approved draft only inside `window` of the
person's local time, and each mailbox sends at most `mailbox_cap` emails a
day (counting all its sends) for the playbook, on top of the mailbox caps,
the ramp and the warm-up rules of v3.

**The account.** A meeting or a commercial answer at the company since the
start stops everyone when `on_account.meeting.stop_all` holds (the default);
with `create_deal` the decision carries a `create_deal` intent, logged once,
which the executor hands to its `Hooks.CreateDeal` (a no-op until the deals
service sets it). A reply of anyone there this round stops everyone when
`on_account.replied.stop_all` holds (the default); without it the reply goes
to that person's branches. News at least `relevance_at_least` relevant,
dated after the start and the latest restart, starts a new round: the people
who finished or were switched go back to `restart_at`, up to
`max_parallel`. A stopped sequence never restarts. Without `on_account` the
playbook's `on` is read the same way.

**By hand.** Starting a sequence chooses its people at once. Switching by
hand takes the person named out of the work (or the first active one), and a
candidate named takes the place at once; their open drafts are skipped. The
task button (`POST /api/sequences/{company}/task-done` with `person_id`)
logs the touch and marks the step done.

**What the screens show.** The Sequences screen lists, under a graph
sequence, every person with their state, step, what they wait for and the
ready text of their task; the playbook editor draws the graph as a vertical
flow with each branch's arms and where each step leads, and the replies per
A/B variant (`variants` in the state: sent, replied and the rate per
playbook, step and variant). The history records every decision with the
person and the reason (start, choose, draft, branch, task done, skip, end,
switch, bounce, left, restart, create_deal). The week ahead replays graph
playbooks day by day as if each draft were approved and each task done the
day it appears.

**The checker** (`pkg/sales/sequence_check.go`) reads the YAML strictly and
reports every problem with its line: unknown keys, step ids missing, used
twice or named `end`/`switch`, a step with no kind or two, `send:` in a graph
playbook, unknown LinkedIn actions and task kinds, templates that do not
exist (also in `variants`), a `thread` that is not an email step, `goto`,
`next` and arm targets that are not steps, unreadable durations and
conditions, steps no path reaches (from the first step or `restart_at`),
and loops that never wait: a cycle must pass through a `wait`, a step with
`after`, or a branch arm that holds only after time passes
(`no_reply_after`, `no_change_after`).
