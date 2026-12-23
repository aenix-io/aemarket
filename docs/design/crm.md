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
| Pipelines | 14 | 89 stages; only "Dream 100" sets stage probabilities; the import gives the other pipelines' stages a ladder from 10% to 90% by order, editable in the settings |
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
crm/views.yaml                      the saved views of the record lists, shared or personal
deals/<id>.yaml                     one deal or lead
activities/<yyyy>/<mm>/<id>.yaml    one task, call, meeting or deadline
notes/<yyyy>/<mm>/<id>.yaml         one note
mail/<yyyy>/<mm>/<thread-id>.yaml   one mail thread with its messages
files/<yyyy>/<mm>/<id>.yaml         one file's metadata; the bytes live in the blob store
forms/<id>.yaml                     one form definition
conferences/<id>.yaml               one conference of the company with its schedule
submissions/<yyyy>/<mm>/<id>.yaml   one form submission
campaigns/<id>.yaml                 one campaign without its recipients
campaigns/<id>/recipients/<xx>.yaml a campaign's recipients whose address hashes to shard xx
crm/senders.yaml                    the campaigns' sender identities
crm/suppressions.yaml               the addresses no campaign goes to
crm/mailsync.yaml                   each mailbox's sync cursor as of the last commit with mail
```

File bytes do not go into git. They live in a blob store addressed by SHA-256:
a directory on a volume (`AEMARKET_FILES_DIR`), served only to signed-in users
at `GET /api/files/{id}`. Pipedrive mail images inlined in messages are
stored the same way and referenced from the message body.

Every file is written by `pkg/platform/yamlsafe`: the YAML is read back and
compared with the record before the commit, and a file that does not hold the
record is an error for the caller. The library (yaml.v3) writes some
multi-line texts wrong: those that start with a space, a tab or an empty
line. Such texts are written in double quotes; all others keep the library's
layout. A file an earlier version wrote wrong is read repaired, listed on the
Status page and put right when its record is next written, or by
`aemarket data repair --repo <clone>` for all of them at once. The library
writes a text that starts with an empty line and then a space as if the empty
line were not there, so such a text may come back without it; the command
says how many there are. A file that does not read at all is left out of the
CRM, cannot be changed, and turns the Status page and the admins' banner red
with its name.

The scale (a few thousand deals, tens of thousands of activities and notes)
fits the in-memory model the rest of aemarket already uses; the dashboards are
derived in memory like the pipeline report.

### Concurrent edits

Every edit of a record is one read-modify-write: the service reads the
record and commits the change while it holds the store's write lock
(`store.UpdateTx`), so two people who edit different fields of a deal at the
same moment both keep their change, and a background loop (the reminders
tick, the mail sync) changes only its own fields of the record as it is at
that moment.

A record carries a version: the git blob hash of its YAML as the store
writes it (`version` in the answers of `GET /api/crm/deals/{id}`,
`GET /api/crm/companies/{id}`, `GET /api/crm/people/{id}` and of every edit).
An edit may name the version it was made on, in `If-Match` or as
`base_version` in the body. When the record changed since, the service reads
the record at that version from git, replays the edit on it to see which
fields it changes (custom fields count one by one), and compares them with
the fields changed since. Different fields merge; a field someone else
changed to another value refuses the edit with `409 recordChanged`, whose
body names who changed it (`by`), the fields (`fields`) and carries the
record as it is now (`current`, `version`). The page then offers to reload or
to keep its own value, which resends the edit on the new version. An edit
without a version is applied to the current record, as before.

## Model

### Pipeline and stage

A pipeline has `id`, `name`, `order`, `archived`, and its `stages` in order.
A stage has `id`, `name`, `probability` (0–100), `rotting_days` (a deal left in
the stage longer is flagged; 0 is never), `key_fields` (up to five deal fields
the card shows on top while a deal is in the stage) and `kind`: `open` for a working
stage, `won` or `lost` for a terminal stage that closes the deal (the
Pipedrive pipelines with "Клиент", "Declined" or "Lost" stages keep them as
stages of that kind).

### Deal

| Field | Meaning |
| --- | --- |
| `title` | the deal's name |
| `company_id`, `person_ids`, `primary_person_id` | the account, the people on the deal, the main contact |
| `person_roles` | each person's roles in the buying committee: `decision_maker`, `champion`, `technical`, `finance`, `user` |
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
`arr` for recurring deals, `days_in_stage`, `rotting`, `age_days`. A won or lost deal fixes its rate at the close (`closed_fx`: the report currency and the rate), so last quarter's bookings do not move when the table changes; reopening the deal clears it. One conversion serves the deal card, the lists, the dashboards and MCP: a closed deal at its fixed rate, the rest at the table's; a currency without a positive rate counts at par and sets `fx_missing`, never 0. The view's `fx` says which rate was used and since when (`set_on`: the day the table's rate was set, kept in `fx_dates` of `sales.yaml`, or the close day for a fixed rate). A table saved over the API replaces the one on record, so a currency left out is removed, and every rate must be above 0.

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
  `consent`, `hidden` and `speakers`, the structured co-speakers of a call
  for papers: up to four with a name, an email and a bio), `required`, `options`, `placeholder`, `help`, and
  `maps_to`: `person.name`, `person.first_name`, `person.last_name`,
  `person.email`, `person.title`, `person.linkedin`, `person.phone`,
  `company.name`, `company.website`, `company.country`, `deal.title`,
  `deal.<custom key>`, `person.<custom key>`, `company.<custom key>`,
  `note` (the answer goes into one note on the new deal or lead, as a
  "Label: answer" line in the order of the form; any number of fields may
  map there), or nothing (kept on the submission only);
- `target`: `lead` or `deal` with `pipeline_id` and `stage_id`, the `source`,
  the deal title template (`{company} — {form}`) and the `owner`;
- `redirect_url` or a thank-you message, `notify` (who hears of each
  submission: a login gets a bell entry, and a mail when the service mailbox
  is set; an email address gets the mail alone, and nothing without the
  mailbox or when a login in the list has that address; a reviewer of the
  form gets the notice without what tells who the speaker is),
  `allowed_origins` for embedding, `active`;
- `privacy_url`, a full http(s) address shown as a "Privacy policy" link
  under the button;
- `download`, the files a lead magnet hands out: a `title` and `files`,
  each a `label` and a full http(s) `url`. After a valid submission the
  thank-you lists the links (on the page, in the embed and in the JSON
  answer, also next to a `redirect_url`), and the visitor is mailed them at
  once;
- `confirmation_mail`, a `subject` and `body` mailed to the sender after a
  valid submission, with `{name}`, `{form}`, `{email}`, `{downloads}` and any
  field key as placeholders (a select shows its option's label, a hidden
  field its default). A form with a `download` and no `confirmation_mail`
  mails a standard text in its language: "Your copy: {title}" with the links.
  `{edit_link}` is a private edit link of the mail's own (only its hash is
  stored, as `mail_edit_key`); when the form gives none (no deadline ahead,
  no public address) the lines that use it are left out. `reply_to` is where
  the answers to this mail and to the decision mails go. See "The form's
  own mail" below;
- `deadline` (RFC 3339; a call for papers states it in AoE, UTC−12) and
  `closed_message`: after the deadline the page shows the message and a
  submission is refused with 410; before it, each sender gets a private edit
  link (`/f/{slug}/edit/{token}`, only the token's SHA-256 is stored) that
  changes the answers, the deal's title and fields and the co-speakers and
  notes what changed;
- for a call for papers (`review: true`), `review_closed_at` and
  `review_closed_by` (set by closing the review) and `decision_mail`, the
  subject and text of the accept, reject and waiting-list mails with
  `{name}`, `{talk}` and `{form}` (empty parts use the standard text).

A choice of the form that the target select field lacks is reported as a
warning (`FormView.warnings`); a submission with it adds the option to the
field and says so in its notification. A ticked checkbox or consent fills a
select field of a single option (a code of conduct's "Yes"). Numbers accept
thousand separators: "50,000" and, on a German form, "50.000" are 50000; the
decimal mark follows the form's language.

**The form's own mail.** Processing a submission marks its mail
`mail_pending` in the same commit; the reminders loop, woken at once, sends
it. It goes through the campaign relay from the first sender identity, as
transactional mail (no unsubscribe link, the postal address in the footer),
when the server has a relay and an identity, else from the service mailbox.
An address suppressed for a bounce, a complaint or an erasure gets none. The
hand-over is recorded before it happens (`mail_sending_at`) and the result
after (`mailed_at` or `mail_error`), so a mail interrupted by a restart is
reported, not repeated. A temporary failure is tried again after 1, 5, 30 and
120 minutes (`mail_attempts`, `mail_next_at`); a refusal is final. A held
submission's mail waits for its release, and spam gets none. An admin can
send the mail to submissions that have had none (`GET …/receipts`,
`POST …/receipts/send`). When the mail went some other way (written by hand
from a mailbox), the admin records that instead: `mailed_at` with
`mail_marked_by`, nothing sent, and the record can be taken back. The preview
warns when the CRM's mail holds a message to the same address, on the same
deal, with the subject the form gives (`already_sent_at`).

**Talk proposals that arrive as deals.** While a call for papers still runs
through a Pipedrive web form, each proposal is a deal. `POST
/api/crm/forms/{id}/import-deals` turns chosen deals, or those of a pipeline,
into submissions of a form (`sales.ProposalReader`): each question takes the
value of the CRM field it names in `maps_to`, from the deal, its main contact
or its company; the co-speakers are the deal's other people, else the lines
of a deal field keyed `co_speaker…`; the time is the deal's creation. An
option the form does not offer is kept as written and reported. The
submission is linked to the person, the company and the deal
(`from_deal: true`), creates nothing, notifies nobody and mails nobody. A
deal that a submission belongs to is skipped, whatever the form. One that
looks like a test or a duplicate (the same speaker and title) is held for
review.

A form with a `source_pipeline_id` takes the new deals of that pipeline by
itself: a step of the reminders loop, every minute, brings in the deals the
form does not know (`source_known`, those the pipeline held when it was
chosen and those brought in since), with a notification to the `notify` list
and the form's mail to the speaker. It reads the deals in our store, so it
runs after whatever brought them there. The Pipedrive import itself is not
scheduled: it is `aemarket crm import-pipedrive`, run by hand, and
`/hooks/pipedrive` only updates companies already handed over. Pipedrive is
never written to.

A pipeline of `kind: cfp` holds talk proposals (`CRMConfig.IsProposal`): the
deal list and the board, the forecast, the dashboards, the pipeline report,
the attribution, the reminders of next steps, the "deals to plan" list and
the open-deal counts leave its deals out, unless the pipeline is named, the
deals are asked for by id, company, person or title, or `proposals=1`. The
tasks someone put on such a deal stay on their list. The import from
Pipedrive keeps the kind.

A submission keeps every answer, the UTM parameters and the page it came from,
and what it created: `person_id`,
`company_id`, `deal_id`, with `created` recording which of them it made and
a print of each as it was made, and `mailed_at` or `mail_error` once the
form's mail was sent or could not be (no sender identity, no relay, a
suppressed address). Its `status` is `new`, `processed`, `held`
(waiting for a person to look at it) or `spam`. For a CFP, submissions also
hold `reviews` (`by`, `score` 1–5, `comment`, or `abstain`), the reviewers'
declared `conflicts`, and the admins' `decision` (`accepted`, `rejected`,
`waitlisted`) with `decision_sent` once its mail went.

Screening scores the signals of a submission: the honeypot weighs 3, a fill
sooner than 3 seconds 1, a disposable email domain 1. A score of 3 is spam;
anything less than that but above 0 is held. Neither spam nor a held submission creates records;
releasing either (status `new` or `processed`) runs the normal processing
once. Marking a processed submission spam may undo it (`undo: true`): the
deal or lead, the person and the company it created are removed when
nothing changed them since and nothing else refers to them (other
submissions, activities, notes, mail, files, touches); its own touch and
note always go. Spam can be deleted.

A second submission by the same person to the same form within
`form_repeat_hours` (a CRM setting, 24 by default, -1 off) joins the open
deal or lead of the first as a note and a touch, with one notification that
says so; a call for papers takes each talk as a deal of its own. Free mail
and disposable domains never create or match a company by domain, and
placeholder company names ("-", "n/a", "freelance", "self-employed",
"none", "private") create no company.

The review of a call for papers is blind: while it is open, nobody sees the
answers that tell who sent a talk (mapped to the person or company, email,
phone, co-speakers, or keyed like name, bio, links), nor the person, the
company and where it came from, in the screen, REST and MCP alike. A
reviewer may abstain (counted apart from the scores) or declare a conflict
of interest; a conflict is also found when the reviewer's email domain
(not free mail) is a speaker's. A conflicted reviewer neither sees nor
scores the talk, and their score leaves the statistics. Closing the review
locks the scores and shows the speakers and the conflicts to the admins;
the admins then decide on each talk, preview and send the decision mails
from the service mailbox (to the speaker and the co-speakers), and promote
the best scored talk from the waiting list. A held submission gets neither a
decision nor its mail, and the decision mails, which name the speakers, are
not shown while the review is open.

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

Days, months and weeks are read in the workspace's time zone (the server's
`AEMARKET_TZ`), and weeks start on `week_start` of `sales.yaml` (`monday` by
default, or `sunday`). The screen names the rates it converted at with their
days and the currencies without a rate. The source and segment filters take
`none` for the deals without one. Conversion and days in stage count only
deals whose stage history was recorded in the application: a deal imported
from Pipedrive has a history rebuilt from two dates, so it is left out and
the block says how many were. A drill-down lists exactly the deals its number
counts (a forecast bucket lists the deals left out of the forecast apart),
and every block and drill-down list exports to CSV.

## aemarket integration

- The Pipedrive hand-over becomes "Create deal": the same rule and button, a
  deal in the pipeline and stage `crm_targets` of `sales.yaml` names per
  category, without leaving the application. A graph sequence's
  `create_deal` on a meeting does the same through the executor's hook,
  with the person of the meeting; a company that already has its deal is
  left as it is. Every Dream 100 screen offers "Create deal" in place of the
  push (the dossier, the side panel, Actions → Hand over); a company with a
  deal shows "In CRM" and links the deal (`/crm/deals/<id>`), the map's
  stage and filter say "In CRM" and "Ready for a deal", and Progress counts
  "In CRM". Dream 100 Settings no longer carries Pipedrive pipeline and stage
  ids; it points to CRM Settings → Where deals start. Pipedrive stays only as
  the source of the read-only import until it is switched off.
- The company dossier shows its deals, activities, notes, mail and files;
  the person dossier the same for the person.
- Actions gets two groups: "Deals: next steps due" (overdue tasks and next
  steps of open deals) and "Deals going stale" (rotting or past the expected
  close).
- The Pipeline screen is replaced by Deals: a board per pipeline (drag a card
  to move the stage), a table with column choice and filters, and the deal
  card. The Dream 100 Pipeline tab (`GET /api/pipeline`, MCP
  `sales_pipeline`) keeps its shape and reads the CRM's own deals instead of
  Pipedrive: open and weighted pipeline, won and lost, forecast by close
  month and deals by stage, in the report currency.
- MCP: `crm_deals`, `crm_deal`, `crm_create_deal`,
  `crm_create_deal_from_company` (the hand-over: `company_id`, `person_ids`;
  the same as `crm_create_deal` with `handover` true; the old
  `sales_push_to_pipedrive` is its deprecated alias and creates nothing in
  Pipedrive), `crm_update_deal`,
  `crm_move_deal`, `crm_add_activity`, `crm_complete_activity`, `crm_add_note`,
  `crm_timeline`, `crm_dashboard`, `crm_forms`, `crm_submissions` (with
  `set_status` and `undo`), `crm_review` (with `abstain`) and `crm_cfp`
  (conflicts for reviewers; closing the review, decisions, their mails and
  the waiting list for admins), `crm_duplicates` and `crm_propose_merge`
  (below, "Duplicates and merging"). Forms, settings, mailboxes, notifications
  and every other route have tools too: [MCP and REST](mcp.md) lists them.

## Migration from Pipedrive

`aemarket crm import-pipedrive --dump <dir>` reads a dump made by
`aemarket crm dump-pipedrive` (the API token from the environment) and writes
one commit per object kind, each naming the run
(`import from Pipedrive (run 20261217T101500Z): 398 deals and leads`). It is
idempotent by `pipedrive_id`: run again, it updates what changed in Pipedrive
and adds what is new, so the switch can be rehearsed and then repeated on the
day.

A re-run never overwrites a change made in aemarket. Every record the import
writes (pipelines, deals, leads, activities, notes, mail threads, files)
carries `pipedrive_sync`: the hash of the record as written and the hash of
the Pipedrive object it came from. A re-run updates the record only while it
still hashes to what the import wrote; otherwise aemarket's version stays,
counted as "kept", and when Pipedrive changed the object as well the report
lists it as "changed in both aemarket and Pipedrive, kept aemarket's". For
records an earlier import wrote without the hash, the hash of the file at the
last import commit stands in.

`--undo` puts back every file the latest run changed (or `--run <run>`), as it
was before the run, in one commit, and deletes the copied file bytes no record
points at any more. It refuses when a later commit changed a file of the run
and lists those files; `--partial` undoes the rest and lists what it kept.

- Pipelines and stages are kept as they are, with Pipedrive ids remembered.
- Where "Create deal" opens a category's deal (`crm_targets`) is written for
  each category the settings do not name yet: Dream 100 deals start at stage
  99 "Meeting scheduled" of pipeline 17 "Dream 100", integrators' at stage 62
  "Demo scheduled" of pipeline 11 "Integrators" (their imported ids `pd-17`,
  `pd-99`, `pd-11`, `pd-62`); a target an admin set stays.
- Organizations merge into an existing company only by an exact domain with
  the same normalized name; people only by an email address with the same name
  (case and diacritics aside), never a test record ("TEST", "delete me") into a
  real one. Every other likeness (the domain under another name, the name
  alone, the address under another name, the LinkedIn profile, the name within
  the company) gives a separate record, listed in `crm/duplicates.yaml` and in
  the report for a person to merge or dismiss. Unmatched companies are created
  with segment `other`.
- A person's first address is `email` and the others `emails`; the first phone
  is `phone` and the others `phones`. A matched person gets the addresses and
  numbers they lack.
- Every custom field becomes a field definition with its label and options,
  also one without a value yet (a form or an automation may fill it); only a
  field its own label calls a leftover ("unused select — safe to delete") is
  skipped when it has no value.
- Leads become deals with status `lead`. A won or lost deal gets `closed_fx`
  from the settings' rate table at the import.
- Activities, notes (HTML to Markdown, with the edit time), mail threads (with
  Bcc) and real attachments come over with their links; inline mail images are
  stored for the mail bodies. Pipedrive's due dates and times are UTC and
  become the day and wall-clock time in `AEMARKET_TZ` (`--tz`). An activity's
  outcome and priority keep their Pipedrive labels. A thread whose messages
  are all unsent drafts is skipped.
- A mail thread's company is the company of the deal Pipedrive links it to,
  else the other side's organisation, else the company of a person or tracked
  domain among the other side's addresses; its people are the ones the other
  side is linked to and the ones on record under any of those addresses. Our
  own side (the Pipedrive users, the mailboxes, the access policy's users, the
  campaign domains, `--own-domain`) and companies named like test records
  decide nothing.
- The single Pipedrive user maps to `tym83`.

The switch: import, compare counts and sums with Pipedrive on a report, move
the site forms to the form engine, keep Pipedrive read-only for a month, then
cancel the subscription.

## Duplicates and merging

The Pipedrive import keeps apart the records it is not sure about and lists
the pairs in `crm/duplicates.yaml`. The list of possible duplicates joins
that file with a live check over the records on file: companies with the
same domain or the same name without the legal form (`NameKey`), people with
a common email address, the same LinkedIn profile or the same name at the
same company. A pair is listed once, whichever source found it, and only
while both records exist. "Not a duplicate" marks a pair as two different
records in the same file (a live pair is added there, marked), and neither
the list nor a later import offers it again. The list is in CRM settings
("Possible duplicates") and under the Companies and People lists; a record
card with possible duplicates says so, and its "Merge with…" opens the merge
with any other record of its kind.

A merge keeps one record, the survivor, and folds the other into it. A field
only one of them fills is taken from that one. A field both fill with
different values is offered side by side with a default: the survivor's,
except that Dream 100 wins over another category, the closer tier over the
farther one, the newer consent or legal basis over the older, and the notes
are joined. Tags, email addresses, phone numbers, past employers and
integrator links are joined, with the chosen address and number as the main
ones. The survivor keeps the earlier creation date, its own Pipedrive link
when it has one, and in `merged_ids` and `pipedrive_ids` the merged record's
id and Pipedrive id with those of the records merged into it before.

Every record that pointed at the merged one then points at the survivor in
the same commit: for a company, the people who work or worked there, the
deals (as the account and as the partner), tasks, notes, mail threads,
files, touches, signals, events, content, form submissions, the outreach
sequence (when both have one, the running one stays and takes in the other's
history and the people it tried) and its drafts, other companies'
integrator links and company fields; for a person, the deals (with the main
contact and the buying-committee roles), tasks, notes, mail, files, touches,
signals, events, content, submissions, sequences and drafts, and person
fields. The pairs of the two records leave the list of possible duplicates;
the merged record's pairs with a third record become the survivor's.
Attribution, the campaigns a person got and a campaign's named audience
follow from the moved records and the aliases.

The merge is one read-modify-write: the screen sends the versions it showed,
and a record changed since refuses the merge with `409 recordChanged`, the
record as it is now and who changed it. It writes one undo entry of kind
`merge`, listed in the Trash and in the activity log and kept for 30 days.
Restoring it, by its author or an admin, puts the merged record back, the
survivor as it was and every moved record where it was, except a record
someone changed since, which is named and left as it is. The merged
record's old address and its Pipedrive id keep working: the record routes,
the timeline and a later Pipedrive sync find the survivor by them.

The MCP tools list the candidates (`crm_duplicates`) and work a merge out
(`crm_propose_merge`: the fields, the defaults, what moves and the merge
screen's address). A person merges on that screen, or confirms the merge and
`crm_merge` makes it.

## Tasks and reminders

Activities are the tasks. Each has `remind_at` (a time; by default the morning
of `due` in `AEMARKET_TZ`) and `reminded_at`. The server checks every minute:
a reminder that is due shows in the header's bell for its owner, appears at the
top of Actions in "Due today", and is mailed to the owner from the service
mailbox when `crm.remind_by_mail` is on. A deal's `next_step_at` is a reminder
of its own. Activities are created from any card, from Actions, over MCP
(`crm_add_activity`) and by a sequence step.

The bell is a record kind of its own, a notification per user:
`notifications/<login>/<yyyy>/<mm>/<id>.yaml` with `login`, `kind`
(`reminder`, `next_step`, `submission`), `subject`, `body`, the activity,
deal, company, people, form and submission it is about, `seen_at`, and for
mail `mail`, `mailed_at`, `mail_error` and `mail_attempts`. The loop
(`RunReminders`, started by `serve`) works in two passes:

- An open activity whose `remind_at` passed and whose `reminded_at` is
  empty gets a `reminder` notification for its owner (else its creator), and
  `reminded_at` is set in the same commit. An open deal whose
  `next_step_at` came (09:00 of that day) and whose `next_step_reminded_for`
  is not that day gets a `next_step` notification, and
  `next_step_reminded_for` takes the day, so a new day reminds again. Both
  marks live in the records, so a restart never reminds twice. A reminder
  that went off more than 72 hours ago (an imported task, a server that was
  down) is marked without a notification, so a first run does not flood
  the bell; it stays on `GET /api/crm/reminders`, where `seen` now also
  means "already reminded".
- Every notification with `mail` and no `mailed_at` goes out through the
  service mailbox's Gmail connector, to the user's first email in the access
  policy (else the mailbox they connected, else the login when it is an
  address), one commit per mail right after it went, so a crash sends none
  twice. A send that fails is tried three times; a user without an address,
  or a service mailbox that is not set or was removed, drops the mail with
  the reason in `mail_error`, and the bell still shows it.

`crm` in `sales.yaml` holds `service_mailbox` (the id of a connected
mailbox the system mail goes from) and `remind_by_mail`. Reminders are
mailed only with both; form notifications are mailed whenever the mailbox
is set. A submission kicks the loop, so its mail leaves within seconds.

## REST

The CRM's routes live under `/api` next to the outreach's, with the same
sign-in, the same rights and the same RFC 9457 problems. A reader may call
every `GET` and the `POST` routes that only work out a preview or a check
(`crm/forms/preview`, `crm/campaigns/audience`, `crm/mail/draft`,
`playbooks/check`, `content/checks`); a writer may call the rest, except the routes marked admin,
which change the pipelines, the managed lists and the hand-over targets for
everyone. Bodies are JSON and an unknown key is refused; in an edit a missing
key leaves a field as it is and an empty string clears it.

The interface and the help call calls, meetings and to-dos "tasks"; the
REST routes and the MCP tools keep their original name "activity"
(`/api/crm/activities`, `crm_add_activity`, `crm_complete_activity`), so
existing clients keep working. A task in the interface is one activity in
the API, whatever its kind. In the same way the Companies and People
screens read the routes `/api/crm/accounts` and `/api/crm/contacts`.

A problem carries a stable `code`, a `detail` written for people and, when
the cause is technical (a decoder error, a missing server setting), a
`debug` part with the specifics. The interface maps codes to sentences that
say what to do and shows `debug` only to administrators, under "Technical
details"; environment variable names never reach the `detail`.

Dates, times, numbers and money in the interface are written in the
workspace's locale (`settings.locale`, en-GB by default; the interface text
stays English) and the server's time zone (`AEMARKET_TZ`); `GET /api/state`
returns both as `locale` and `time_zone`.

`GET /api/state` carries the CRM in `crm`: `config` (the pipelines with their
stages, the field definitions, the stored layouts and the lists), `layouts`
(each entity's card as it is drawn, every field placed), `report_currency`,
`targets`, `deals` (each with what is derived from it on read, below),
`activities` and `counts` (per company, person or deal id: notes, activities,
open activities, mail threads and files). Mail threads and files are not in
the state; a card reads them from its timeline. Actions carries the groups
`deal_due` ("Deals: next steps due") and `deal_stale` ("Deals going stale")
after "Approve and send"; their rows name `deal_id` and `activity_id`.

What a deal view adds to the stored deal: `pipeline_name`, `stage_name`,
`stage_kind`, `amount_report` and `report_currency` (converted by the `fx`
table of `sales.yaml`; a currency without a rate counts at par and sets
`fx_missing`), `effective_probability` (the deal's own, else the stage's),
`weighted`, `effective_forecast`, `mrr` and `arr` (from the line items'
billing, else the deal's), `days_in_stage`, `rotting`, `age_days`,
`next_step_due`, `next_step_overdue` and `past_expected_close`.

| Route | Who | What |
| --- | --- | --- |
| `GET /api/crm` | read | the CRM part of the state on its own |
| `POST /api/crm/pipelines` | admin | a pipeline: `name`, `order`, `archived`, `stages` (each `name`, `probability`, `rotting_days`, `kind`: `open`, `won`, `lost`) |
| `PATCH /api/crm/pipelines/{id}` | admin | edit it; `stages` replaces the stages in order (an `id` keeps a stage, none adds one, one left out is removed) |
| `DELETE /api/crm/pipelines/{id}` | admin | remove a pipeline without deals; with deals `409 pipelineHasDeals` says how many |
| `POST /api/crm/pipelines/{id}/stages` | admin | add a stage, at `position` (0-based; the end by default) |
| `PATCH /api/crm/pipelines/{id}/stages/{stage}` | admin | edit a stage |
| `DELETE /api/crm/pipelines/{id}/stages/{stage}` | admin | remove a stage; one holding deals is refused with `409 stageHasDeals` and the count |
| `PUT /api/crm/targets` | admin | where "Create deal" opens a category's deal: `{"dream100": {"pipeline_id": "…", "stage_id": "…"}}` (`crm_targets` of `sales.yaml`; no stage: the first working one) |
| `PUT /api/crm/lists` | admin | the managed lists: `lost_reasons`, `deal_types`, `sources`, `products` (`name`, `price`, `currency`, `billing`) |
| `POST /api/crm/fields/{entity}` | write | a custom field of `company`, `person` or `deal`: `label`, `type`, `options`, `required`, `help`; the key comes from the label and is unique for the entity |
| `PATCH /api/crm/fields/{entity}/{key}` | write | edit a field; a type change while records hold values (`409 fieldHasValues`) or the removal of an option in use (`409 optionInUse`) is refused |
| `DELETE /api/crm/fields/{entity}/{key}` | write | remove a field nobody filled in; otherwise archive it |
| `PUT /api/crm/layouts/{entity}` | write | the card: `sections` with `title`, `collapsed`, `fields` and `hidden`, each key once |
| `PATCH /api/crm/values/{entity}/{id}` | write | custom field values of a company, a person or a deal: `{"fields": {"budget": 5000, "region": null}}`, checked by type (options, numbers, days, emails, URLs, phones, record ids) |
| `GET /api/crm/config` | read | the configuration without deals or activities: `config`, the resolved `layouts`, `report_currency`, `targets`, the mail `settings`, `segments`, the `owners` on record, `deal_counts` per pipeline and stage (`""` is the pipeline's total), and per entity `field_use` (records filling each custom field) and `option_use` (records holding each option) |
| `GET /api/crm/views/{entity}` | read | the saved views of a list (`company`, `person`, `deal`, `task`, `submission`) the caller sees: the shared ones and their own personal ones (`crm/views.yaml`) |
| `PUT /api/crm/views/{entity}` | write | `views`: replaces what the caller sees of the list's views (each `id`, `name`, `shared`, `columns` with `key` and `width`, `filters`, `sorts`, `aggregates`, `isDefault`, `layout`: `table` or `board`); other people's personal views stay |
| `DELETE /api/crm/views/{entity}/{id}` | write | takes one view off the list: a shared one or the caller's own personal one (`404 viewNotFound` for anything else) |
| `GET /api/crm/search` | read | the command palette's search: `q` (every word must match the name, title, email, domain or slug, without regard to case or accents), optional `kind` (`deal`, `company`, `person`, `form`, `campaign`, repeated or comma-separated) and `limit` (default 20, at most 100); a list of `kind`, `id`, `label`, `detail`, best match first |
| `GET /api/crm/companies` | read | one page of company rows (`total`, `offset`, `limit`, `items`): each with its people and alumni counts, open deals and amount and won amount in the report currency, leads, the last activity (touch, done activity, note or mail on it, its people or its deals) and the next open task. Filters, each repeated or comma-separated for "any of": `q` (name, domain), `segment`, `tier` (0 is none), `owner`, `country`, `industry`, `tag`, `open_deal=1\|0`, `field.<key>=` (a custom field's value; empty asks for an empty field), `active_since=`, `inactive_since=` (days); `sort=` a column, `-` first for descending; `offset`, `limit` (5000 at most) |
| `GET /api/crm/companies/{id}` | read | a company's record page: `company`, its `row`, the buying committee `people` (rows with role and outreach stage), `alumni`, `deals` (open first) and `partner_deals` |
| `POST /api/crm/companies/bulk` | write | one edit to many companies in one commit: `ids`, `owner`, `segment`, `tier`, `add_tags`, `remove_tags`; answers `changed`; an unknown id refuses the whole edit |
| `GET /api/crm/people` | read | one page of person rows: the company's name, the effective segment, the outreach `stage`, open deals, the last activity and the `consent` state (`marketing`, `given`, `none`, or `unsubscribed`, `bounced`, `complained`, `suppressed` from the suppression list). The filters of companies (`country` matches the location) and `company_id`, `no_company=1`, `role`, `stage`, `consent`, `alumni=1\|0`, `excluded=1\|0` |
| `GET /api/crm/people/{id}` | read | a person's record page: `person`, `row`, the `company` row, `deals`, the `suppression` of their address and the `campaigns` they got |
| `POST /api/crm/people/bulk` | write | as for companies; an empty `segment` gives them their company's |
| `GET /api/crm/duplicates` | read | the possible duplicates (`items`, `total`): `kind`, `id`, `of_id`, both names, `reason` (`domain`, `name`, `email`, `linkedin`), `value`, `source` (`pipedrive` or `live`); `?kind=company\|person`, `?id=` (the pairs of one record), `?dismissed=1` (also the pairs marked as different) |
| `POST /api/crm/duplicates/dismiss` | write | `pairs` of `kind`, `id`, `of_id`: "Not a duplicate"; answers `dismissed`; a pair no longer listed is a 404 |
| `GET /api/crm/merge/preview` | read | `?kind=&keep=&other=`: both records with their versions, the `fields` both fill differently (key, label, both values and as text, the `default` choice, `both` where the texts may be joined), the survivor as the defaults make it (`result`), the records that move by kind (`moves`), the pairs it settles and the merge screen's `url` |
| `POST /api/crm/merge` | write | `kind`, `keep_id`, `other_id`, `keep_version`, `other_version`, `choices` (key → `keep`, `other`, `both`); a record changed since its version is a 409 `recordChanged`; answers the survivor's `id` and `version`, `undo_id` and `moves` |
| `GET /api/crm/deals` | read | deal views, newest first: `?status=&pipeline_id=&stage_id=&owner=&company_id=&person_id=&q=&stale=1&due=1&limit=&proposals=1`; the talk proposals only when asked for (see "Talk proposals that arrive as deals") |
| `GET /api/crm/deals/{id}` | read | one deal view |
| `POST /api/crm/deals` | write | a deal (`pipeline_id`, `stage_id`; the first pipeline's first working stage when only `status: open`) or a lead (no pipeline); the fields of the Deal table, line items make the amount |
| `PATCH /api/crm/deals/{id}` | write | edit a deal; its stage and status change only by the routes below |
| `DELETE /api/crm/deals/{id}` | write | remove a deal; its activities, notes, mail and files stay on the company and the people, and a company handed over into it comes back into the rotation |
| `POST /api/crm/deals/{id}/move` | write | `stage_id` (and `pipeline_id`); a won stage wins it, a lost stage needs `lost_reason` from the list, a working stage opens it; every move goes into `stage_history` |
| `POST /api/crm/deals/{id}/win` | write | won, into the pipeline's won stage when it has one |
| `POST /api/crm/deals/{id}/lose` | write | lost: `reason` from the list, `note`; into the lost stage when there is one |
| `POST /api/crm/deals/{id}/reopen` | write | open again, back in the working stage it was in last |
| `POST /api/crm/deals/{id}/convert` | write | a lead into an open deal: `pipeline_id`, `stage_id` (defaults as on creation) |
| `POST /api/companies/{id}/deal` | write | "Create deal" (replaces the Pipedrive hand-over): only after a commercial answer; `person_ids` (default: everyone who replied or went further), `title`, `owner`; opens in the category's target with a pinned note of the people, touches and signals; the company leaves the rotation (`pipedrive.crm_deal_id`) |
| `GET /api/crm/timeline` | read | `?company_id=`, `?person_id=` or `?deal_id=`: activities, notes, mail threads, files, touches and the campaign messages the people got (`kind: campaign`) merged, newest first |
| `GET /api/crm/reminders` | read | the signed-in user's open activities whose reminder went off or whose day came, and the next steps due of their open deals; each says `overdue` and `seen` |
| `POST /api/crm/activities` | write | an activity: `kind`, `subject`, `due`, `due_time`, `duration_min`, `owner`, `deal_id`, `company_id`, `person_ids`, `note`, `location`, `remind_at` (default 09:00 of `due` in `AEMARKET_TZ`, earlier when `due_time` is earlier) |
| `PATCH /api/crm/activities/{id}` | write | edit it; a new day moves a default reminder, a reminder set by hand stays |
| `DELETE /api/crm/activities/{id}` | write | remove it |
| `POST /api/crm/activities/{id}/complete` | write | `{"done": true, "note": "…"}`; a done call, meeting or lunch logs a `met` touch with each person, undone when it is opened again |
| `POST /api/crm/activities/{id}/reminded` | write | the reminder was seen: the bell stops showing it |
| `GET /api/crm/notifications` | read | the signed-in user's bell: `unseen` and the unseen `notifications`, newest first; `?all=1` the latest 200 seen or not |
| `POST /api/crm/notifications/seen` | write | `{"ids": […]}` marks the caller's notifications seen, every one without ids; another user's id is not found |
| `PUT /api/crm/settings` | admin | the CRM's system mail: `service_mailbox` (a connected mailbox's id, or empty) and `remind_by_mail` (needs the mailbox); `form_repeat_hours` (0 is 24, -1 off, at most 720) |
| `GET /api/crm/forms` | read, review | the forms by title, each with `path` (`/f/{slug}`), the counts `submissions`, `new`, `spam` and `held`, `warnings`, and `closed` after the deadline; a reviewer gets only the calls for papers that list them in `reviewers`, without the target, notifications, spam and held counts and warnings |
| `GET /api/crm/forms/{id}` | read | one form, by id or slug |
| `POST /api/crm/forms` | admin | a form (the fields of "Forms and submissions"), checked with `ValidateForm`; a taken slug is `409 slugTaken`, a problem `400 invalidForm` with every problem named |
| `PUT /api/crm/forms/{id}` | admin | replace a form's definition; the id and the creation stay |
| `DELETE /api/crm/forms/{id}` | admin | remove a form without submissions; with them `409 formHasSubmissions` (switch it off instead) |
| `POST /api/crm/forms/{id}/import-deals` | admin | `deal_ids`, `pipeline_id` (the form's source pipeline without both), `dry_run`; answers `created`, `held`, `skipped` and `items` of `deal_id`, `title`, `at`, `action` (create, hold, skip), `submission_id`, `missing`, `suspect` and `warnings`; never the speaker |
| `GET /api/crm/forms/{id}/receipts` | admin | the form's mail for the submissions that have had none: `submission_id`, `talk`, `to`, `subject`, `body`, `problem`, `last_error`, `already_sent_at`; without the speaker's data while the review is open; `409 noConfirmationMail` for a form that sends none |
| `POST /api/crm/forms/{id}/receipts/send` | admin | `{"ids": […]}`: puts the mail of each on its way once; answers `queued` and `skipped` |
| `POST /api/crm/forms/{id}/receipts/mark` | admin | `ids`, `date` (a day; else the date of the mail found in the CRM, else now), `undo`: records by hand that the mail went, or takes that back; sends nothing; answers `marked` and `skipped` |
| `GET /api/crm/conferences` | read, review | the conferences, each with its `calls` (the forms, the progress of each reviewer, `mine`) and the counts of its talks; a reviewer gets those whose forms name them, with those forms and their own progress only |
| `GET /api/crm/conferences/{id}` | read, review | one conference, by id or slug |
| `POST /api/crm/conferences` | admin | a conference: `name`, `slug`, `starts`, `ends`, `time_zone`, `online`, `place`, `url`, `status`, `form_ids`, `decision_date`, `notes` |
| `PATCH /api/crm/conferences/{id}` | admin | change the fields given |
| `DELETE /api/crm/conferences/{id}` | admin | remove it with its schedule; the forms and the submissions stay |
| `GET /api/crm/conferences/{id}/speakers` | read | one entry a person with their talks, the decisions and the confirmations; `hidden` counts the talks whose speakers the review hides from the caller |
| `GET /api/crm/conferences/{id}/schedule` | read | the JSON export: `tracks`, `sessions` in order (`starts_at`, `ends_at`, `title`, `speakers` unless hidden, `problem`) and `clashes` |
| `PUT /api/crm/conferences/{id}/schedule` | admin | `tracks`, `slots` and the `updated_at` it was made on (`409 scheduleChanged` when it is older); only accepted talks are placed |
| `GET /api/crm/conferences/{id}/schedule.ics` | read | the same as an iCalendar file |
| `POST /api/crm/submissions/{id}/confirmation` | admin | `{"confirmation": "confirmed" \| "declined" \| ""}`: the answer of the speakers of an accepted talk |
| `GET /api/crm/submissions` | read, review | `?form=` (id or slug), `conference=` (id or slug), `status=` (new, processed, held, spam; every one but spam by default), `q=` (in the answers the caller may see), `since=` (a day), `sort=new` or `score`, `limit=`; each with `form_slug`, `person`, `company`, `deal`, and the caller's view of the reviews. A reviewer gets only the submissions of their forms that are neither spam nor held. While a form's review is blind every caller (an admin until it is closed) gets the talk without its speakers (`BlindSubmission`, `speakers_hidden: true`), and a talk the caller has a conflict with is left out |
| `GET /api/crm/submissions/{id}` | read, review | one submission (a reviewer: `404` outside their forms; a conflict `403 conflictOfInterest`); reviews are blind: `my_review`, and the others' `reviews` and `stats` (`count`, `average`, `stdev`, `split`) only once the caller reviewed it (`blind: false`) or the review is closed; before that `stats` has the count only |
| `POST /api/crm/submissions/{id}/status` | write | `{"status": "new" \| "processed" \| "spam", "undo": false}`; releasing a held or spam submission that never went through processes it; spam with `undo: true` removes what it created and nobody changed |
| `GET /api/crm/submissions/{id}/undo` | read | what marking it spam would remove: `items` of `kind`, `id`, `name`, `remove` and `why` it stays |
| `DELETE /api/crm/submissions/{id}` | write | delete a spam submission; any other is `409 notSpam` |
| `POST /api/crm/submissions/{id}/review` | write, review | `{"score": 1–5, "comment": "…"}` or `{"abstain": true}` on a form with `review: true`: one review per reviewer, again replaces it; the answer shows the others. `split` is two or more reviews a standard deviation of 1 or more apart. A closed review is `409 reviewClosed`, a conflict `403 conflictOfInterest`; a reviewer scores only the forms naming them |
| `POST /api/crm/submissions/{id}/conflict` | write, review | `{"reason": "…"}` declares the caller's conflict of interest; `DELETE` withdraws it |
| `POST /api/crm/submissions/{id}/decision` | admin | `{"decision": "accepted" \| "rejected" \| "waitlisted" \| ""}` once the review is closed |
| `POST /api/crm/forms/{id}/review` | admin | `{"closed": true}` closes the review (locks the scores, shows the speakers to the admins); `false` reopens it |
| `GET /api/crm/forms/{id}/decisions` | admin | the decision mails not sent yet, as they will go: `to`, `subject`, `body`, or the `problem` that stops one |
| `POST /api/crm/forms/{id}/decisions/send` | admin | `{}` or `{"ids": […]}` sends them from the service mailbox, each recorded right after it went |
| `POST /api/crm/forms/{id}/waitlist/promote` | admin | accept the best scored talk on the waiting list |
| `GET /api/crm/dashboard` | read | the Dashboards screen: `from`, `to` (days), `pipeline_id`, `owner`, `segment`, `source` (repeated or comma-separated) |
| `POST /api/crm/notes` | write | a note: `body` (Markdown), `pinned`, `deal_id`, `company_id`, `person_ids` |
| `PATCH /api/crm/notes/{id}` | write | edit it |
| `DELETE /api/crm/notes/{id}` | write | remove it |
| `POST /api/files` | write | a multipart form: `file` (at most 50 MB), `deal_id`, `company_id`, `person_ids` (repeated or comma-separated); the bytes go to the blob store, the record to `files/` |
| `GET /api/files/{id}` | read | the bytes with their type, `X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'; sandbox` and `Content-Disposition: attachment` (raster images `inline` unless `?download=1`); ranges and `ETag` work |
| `DELETE /api/files/{id}` | write | remove the record; the bytes stay, as another record may share them |
| `GET /api/crm/campaigns` | read | the campaigns without their recipients, newest first |
| `POST /api/crm/campaigns` | write | a draft: `name`, `sender_id` (the first sender by default), `subject`, `preheader`, `blocks`, `audience` |
| `GET /api/crm/campaigns/design` | read | the design system an agent composes in: theme, block types, rules, an example |
| `POST /api/crm/campaigns/audience` | read | preview an audience before a campaign exists |
| `GET /api/crm/campaigns/{id}` | read | one campaign with its `stats` |
| `PATCH /api/crm/campaigns/{id}` | write | edit it while it is a draft, a test or scheduled |
| `DELETE /api/crm/campaigns/{id}` | write | remove a campaign that sent nothing |
| `PUT /api/crm/campaigns/{id}/blocks` | write | `blocks`, `subject`, `preheader`: validated, rendered and checked as safe HTML; answers the preview |
| `GET /api/crm/campaigns/{id}/audience` | read | who it goes to now, who is left out and why (`skipped_by`), the providers and the days of the ramp |
| `GET /api/crm/campaigns/{id}/preview` | read | `from`, `subject`, `preheader`, `html`, `text` with a sample unsubscribe link |
| `GET /api/crm/campaigns/{id}/lint` | read | the checklist (`issues`, `blocking`): content, sender, audience, relay, unsubscribe secret and the sending domain's DNS |
| `POST /api/crm/campaigns/{id}/test` | write | send it to one to five addresses (`to`), the subject marked `[Test]`; their unsubscribe link changes nothing |
| `POST /api/crm/campaigns/{id}/schedule` | write | `at` (RFC 3339; now by default); refused with `409 campaignNotReady` while the checklist has an error |
| `POST /api/crm/campaigns/{id}/cancel` | write | stop a scheduled or sending campaign; what was sent stays |
| `GET /api/crm/campaigns/{id}/recipients` | read | `?status=&offset=&limit=` (200 by default, at most 1000) |
| `GET /api/crm/senders` | read | the sender identities |
| `POST /api/crm/senders`, `PUT /api/crm/senders/{id}` | admin | a sender identity; the From address must be on the sending subdomain; the same address edits its identity |
| `DELETE /api/crm/senders/{id}` | admin | remove one no campaign uses |
| `GET /api/crm/suppressions` | read | the suppressed addresses, newest first |
| `POST /api/crm/suppressions` | admin | suppress `email` by hand (`reason` `manual` by default) |
| `DELETE /api/crm/suppressions/{email}` | admin | take an address off the list |
| `GET /api/crm/deliverability` | read | the DNS checks (cached 10 minutes, `?refresh=1` runs them again), `blocking`, today's `allowance` and `sent_today`, 30 days of `history`, whether the relay and the bounce hook are configured |
| `GET /api/crm/mail/mailboxes` | read | the mailboxes: `owner`, `mine`, `scopes`, `can_read`, `can_send`, `needs_reconsent`, the `sync` state (`synced_at`, `backfilled_at`, `threads`, `error`, and during the first read `backfill`: `done` of `total` messages) |
| `POST /api/crm/mail/mailboxes/{id}/reconsent` | write | the Google consent address to widen the caller's own mailbox's scopes |
| `POST /api/crm/mail/sync` | write | read the caller's mailboxes now; answers within ten seconds, a longer read goes on in the background |
| `GET /api/crm/mail/threads` | read | the threads the caller may read (see "Private threads") |
| `GET /api/crm/mail/threads/{id}` | read | a thread with its messages; someone else's private thread is `403 privateThread` |
| `PATCH /api/crm/mail/threads/{id}` | write | `deal_id` (the deal the user picked), `person_ids` to add; `shared` (true or false) only by the thread's owner or an admin |
| `POST /api/crm/exports` | write | record an export before the browser writes the CSV: `{"entity": "people", "count": 120, "view": "…"}`; the entity is people, companies, deals, submissions, recipients, accounts, tasks or dashboard (a dashboard block; its drill-down list is deals). Every export goes through it: the record lists and the dashboards, built by `web/src/crm/csv.ts`, which neutralizes formulas, starts the file with a UTF-8 byte order mark and takes a comma, semicolon or tab as the separator |
| `GET /api/crm/audit` | admin | the audit log, newest first, at most 1000: `?month=2026-12`, `kind=` (`sign_in`, `sign_out`, `export`), `actor=` |
| `POST /api/crm/mail/draft` | read | the context to write a message: `person_id`, `company_id`, `deal_id` or `thread_id`, `purpose` |
| `POST /api/crm/mail/send` | write | `mailbox_id` (the caller's own), `to`, `cc`, `subject`, `body_html` or `body_text`, `thread_id`, `in_reply_to`, `deal_id`; `202` with a `pending_id`, sent ten seconds later |
| `GET /api/crm/mail/{pending_id}` | write | what became of a held message: `pending`, `sent`, `failed`, `cancelled` |
| `POST /api/crm/mail/{pending_id}/cancel` | write | undo: take the message back before it goes |

Two routes outside `/api` serve people who are not signed in. `GET /u/{token}`
(and `GET /u?t=`) shows the unsubscribe page; opening it changes nothing,
because mail scanners open every link. `POST` to the same address
unsubscribes: the page's button, or the mailbox's one-click request of RFC
8058 (`List-Unsubscribe=One-Click`), which gets an empty `200`. `POST
/hooks/ses` takes Amazon SNS's signed posts: it confirms a subscription once
and applies bounces, complaints and deliveries; it answers `404` unless
`AEMARKET_SES_TOPIC_ARNS` names the topics.

The blob store is a directory on a volume, `--files-dir` (`AEMARKET_FILES_DIR`),
`<data>/files` by default: `<sha[:2]>/<sha>`, written once through a
temporary file, so the same bytes uploaded twice are stored once.

## Mail inside the CRM

Every user connects their own Google Workspace mailbox (the existing Gmail
connector, the scopes widened to `gmail.modify` and `gmail.compose`). The
server syncs each connected mailbox through `history.list`, keeps the threads
whose participants include a person on record (or whose address domain belongs
to a tracked company), and links each thread to the people, the company and
the company's single open deal (or the deal the user picks). Mail stays in the
user's Gmail; aemarket stores the copy it shows.

**Private threads.** A thread belongs to the owner of the mailbox it came from
(`owner`), and a thread imported from Pipedrive to its Pipedrive user, with
Pipedrive's `shared_flag`. A thread is private unless `shared`: the mailbox's
`share_threads` setting gives the default for the threads synced from it, and
the thread's owner or an admin switches each thread in the reading pane. The
owner and admins read a private thread; everyone else sees on a timeline only
"A private email thread of <owner>" with its date, without the subject, the
participants, the messages and the attachments, and the thread is missing
from their mail list, search, files, drafts and replies. The service layer
(`ReadableThread`, `pkg/sales` `ThreadVisible` and `RedactThread`) enforces
this for REST, MCP and the timelines alike. A thread stored before owners
were recorded has no owner and is read by admins only until the next
Pipedrive import fills it.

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
- consent is recorded per person (`consent`: source, text, version of the
  text, page, method, time), and people without consent for marketing are not
  in a campaign's audience;
- bounces and complaints come back by the relay's webhook (SES through SNS)
  and are matched to the recipient.

Results per campaign: delivered, bounced, unsubscribed, complained, clicked,
and replies (read from the reply-to mailbox).

## Campaigns: implementation

The newsletter engine is four self-contained parts. The store, the service,
the REST and MCP handlers and the editor wire them together; none of the
parts below touches storage or the network on its own, except the sender and
the DNS checks, which take their connection and resolver from the caller.

### Model and rules (`pkg/sales/campaign*.go`)

`Campaign` is stored as `campaigns/<id>.yaml` with its `blocks`, `audience`
(`segments`, `tags`, `person_ids`, `form_ids`, `require_consent`, which is
true unless set to false), `status`, `stats` and the per-recipient
`recipients` (`person_id`, `email`, `status`, `message_id`, `at`, `clicked`,
`replied`, `error`). Sender identities live in `crm/senders.yaml` (`id`,
`from_name`, `from_email` on the sending subdomain, `reply_to`,
`postal_address`), the suppression list in `crm/suppressions.yaml` (`email`,
`reason`: `unsubscribed`, `hard_bounce`, `complaint` or `manual`, `at`,
`source`). A person carries `consent` (`source`, `text`, `at`, `page`,
`method`: `checkbox` or `double_opt_in`, `marketing`, `form_version`,
`confirmed_at`). `CRMData` has `Campaigns`, `Senders` and `Suppressions` for the
store to fill.

The blocks are `heading` (level 1–3), `text` and `quote` in limited Markdown
(bold, italic, links, bulleted and numbered lists), `image` (URL, alt text,
width, link), `button` (label, URL), `columns` (exactly two columns of
blocks, not nested), `divider` and `spacer`. `ValidateBlocks` refuses an
image without alt text, a link that is not an absolute http(s) or mailto URL
(placeholders such as `{{unsubscribe_url}}` are allowed) and nested columns.

`BuildAudience` takes the union of the people of the segments (the person's
own segment, else the company's), the people and companies with the tags,
the named people and the people who submitted the forms, and leaves out, in
this order, excluded people, alumni, people without an address or with an
invalid one, suppressed addresses, people without marketing consent when the
audience requires it, and second copies of an address; each person left out
comes back with the reason.

`DailyAllowance` replays the days sent from the domain: the allowance starts
at `start` (50), a clean day that used at least half of it multiplies it by
`growth` (1.5), a day whose bounce rate reaches `max_bounce_rate` (2%) or
whose complaint rate reaches `max_complaint_rate` (0.1%) halves it (never
under a tenth of the start), and `max` caps it. `RampPlan` spreads a
campaign above the day's allowance over the following days.

`ProviderOf` sorts an address into Gmail, Microsoft, Yahoo or others by the
consumer domain or by the MX hosts of a company domain. `SendOrder` puts the
engaged people first (a reaction, reply or meeting within `engaged_days`,
then any touch within it) and lets the providers take turns inside each
rank; `NextBatch` takes the next batch under the hourly cap per provider.

`LintCampaign` checks the content against the rendered parts and returns
issues with a severity; an error blocks sending. Errors are an empty
subject, an image-only or textless body, a link shortener, a missing
plain-text part and a missing unsubscribe link; warnings are spam words in
the subject (English, Russian and German lists), a subject in capitals or
with several exclamation marks, a subject longer than 78 characters, fewer
than 50 words per image, more than 15 links and plain-http links; a missing
preheader is a note.

The settings are `CampaignSettings`: `sending_domain` (news.aenix.io),
`main_domain` (aenix.io), `return_path_domain`, `dkim_selectors`,
`relay_spf_include` (amazonses.com), `unsubscribe_base_url`,
`unsubscribe_mailbox`, `ramp`, `provider_per_hour` (Gmail 200, Microsoft
150, Yahoo 100), `engaged_days` (90), `click_tracking` and
`click_tracking_host`. They are meant for the `campaigns` part of
sales.yaml.

### Rendering (`internal/mailrender`)

`Render(Message, Theme)` turns the blocks into a 600-pixel table layout with
inline styles, MSO conditional comments (a ghost table for the two columns,
a VML button for Outlook), the color-scheme meta tags and dark-mode classes
(`prefers-color-scheme` and Outlook.com's `data-ogsc`), a hidden preheader,
alt texts on every image, bulletproof buttons and a footer with the company,
the postal address and the unsubscribe link placeholder; it also writes the
plain-text part, wrapped at 76 columns. `DefaultTheme` is the brand: the
logo, `#0971EB`, and a font stack starting with Lato. `Validate` checks the
result outside conditional comments: no scripts, frames, forms or event
handlers, no `javascript:` URLs, alt text on every image, elements closed in
order. Golden files in `testdata/` pin the output; `go test
./internal/mailrender -update` rewrites them.

### Sending (`internal/mailsend`)

`SMTPSender` sends through the relay in `AEMARKET_SMTP_HOST`,
`AEMARKET_SMTP_PORT` (587; 465 means implicit TLS), `AEMARKET_SMTP_USER` and
`AEMARKET_SMTP_PASSWORD`. A relay that does not offer STARTTLS is refused;
authentication is AUTH PLAIN or LOGIN. A batch goes over one connection, a
refused recipient resets the transaction and the rest go on, and `Permanent`
tells a 5xx refusal from a temporary one. `Build` writes a
multipart/alternative message (plain text, then HTML, quoted-printable
UTF-8) with a `Message-ID` on the sending domain, `List-Unsubscribe` with the
mailto and the https link, `List-Unsubscribe-Post: List-Unsubscribe=One-Click`
(RFC 8058), `Feedback-ID` and `Precedence: bulk`; `Personalize` puts the
recipient's link in place of the placeholder.

`UnsubscribeToken` signs the address and the campaign id with HMAC-SHA256
under a secret of at least 32 bytes, `VerifyUnsubscribeToken` checks it in
constant time, and `UnsubscribeURL` puts it in the `t` parameter of the
unsubscribe endpoint.

`SNSVerifier.Parse` reads what SNS posts: it accepts only the configured
topics, fetches the signing certificate only over https from SNS's own hosts
(`sns.<region>.amazonaws.com`, or `.amazonaws.com.cn`) with a path ending in
`.pem`, so an S3 bucket under amazonaws.com cannot serve a forged one (the
fetcher is injectable and the certificate cached),
checks the signature (versions 1 and 2), returns the `SubscribeURL` of a
subscription confirmation for the caller to open once, and turns SES
bounce, complaint and delivery notifications into events with the
recipient's address, the SES message id and our Message-ID; a permanent
bounce is hard, the others soft. Every refusal (an unknown topic, a certificate
from another host, a bad signature) is the same `ErrNotVerified`, so a caller
cannot tell which check failed; the server logs the reason and answers
without internal addresses.

### Deliverability (`internal/deliverability`)

`Run(ctx, resolver, Params)` checks by DNS that the main domain is not used
for bulk; that the return-path domain has one SPF record that includes the
relay (through nested includes and redirects), stays within 10 DNS lookups,
has no include loop and ends in `~all` or `-all`, never `+all`; that every
DKIM selector has a key, RSA of at least 1024 bits or Ed25519; that DMARC on
the sending domain (or the organisational domain's `sp`) is `quarantine` or
`reject` for all mail and has `rua`; that the return path aligns with the
From domain under the record's `aspf`; that the sending domain has MX for
replies; and that the return-path domain has MX pointing to the relay's
bounce host. Each check is `ok`, `warn` or `fail` with an explanation and,
where a record is missing or wrong, the exact record to publish; a `fail`
blocks sending.

### Storage, service and wiring

A campaign of ten thousand recipients changes thousands of times while it
sends and while the relay reports on it, and the store commits every change.
One file per campaign would be rewritten whole each time, and one file per
recipient would make ten thousand files and slow every clone and load. The
store therefore keeps the campaign itself in `campaigns/<id>.yaml` and its
recipients in 256 shards, `campaigns/<id>/recipients/<xx>.yaml`, where `xx`
is the first byte of the SHA-256 of the lower-cased address in hex. A batch
or an event rewrites only the shards of the addresses it touches, about forty
recipients each at ten thousand, and the shard of an address never moves. The
stats are recomputed on load and are not stored.

The sender loop (`RunCampaigns`, every minute) starts a scheduled campaign
when its time comes by freezing the audience: every recipient is stored
`queued`. Then each sending campaign sends a batch of at most 100. Nothing is
sent while a DNS check of the sending domain fails (the result is cached for
ten minutes). The day's allowance is `DailyAllowance` over the days before
today minus what went today. The MX records of the recipients' domains are
looked up (cached for a day, at most 200 new domains per round, consumer mail
domains never), and the queue is ordered by `SendOrder` and cut by
`NextBatch` under each provider's hourly cap. A queued address suppressed
since the start is marked failed. Each message gets its own signed
unsubscribe link, the `List-Unsubscribe` headers, a `Feedback-ID` and
`X-Campaign-ID`. A permanent refusal fails the recipient; a temporary one
keeps it queued for the next round. When none is left queued the campaign is
`sent`.

The relay's events match a recipient by our Message-ID, else by the address
in the campaign that last sent to it; a hard bounce and a complaint are
suppressed at once. Campaign mail is not an outreach touch: it shows on the
person's timeline as `kind: campaign`.

The unsubscribe links are signed with `AEMARKET_UNSUBSCRIBE_SECRET`, or with
a key derived from `AEMARKET_SECRET_KEY` when it is not set. They point to
`campaigns.unsubscribe_base_url` of `sales.yaml`, else to
`<AEMARKET_PUBLIC_URL>/u`. The relay is `AEMARKET_SMTP_HOST`, `_PORT`,
`_USER` and `_PASSWORD`; without it campaigns can be written and previewed
but not sent.

### Compliance and deliverability controls

The links in campaign and sequence mail carry opaque tokens: an HMAC over
the campaign (or draft) id and a keyed hash of the address, never the
address itself. Links already sent in the older format still work.

Sequence emails get a footer with the opt-out line, the company and its
postal address, and the `List-Unsubscribe` header (the one-click link and a
`mailto:` to the sending mailbox) with `List-Unsubscribe-Post`. The footer
is on by default (`campaigns.sequence_footer`); the template editor warns
when it is off and a template has no opt-out line of its own. The executor
reads the suppression list before every send and skips a draft to a
suppressed address; a reply such as "unsubscribe", "remove me" or "не
пишите" suppresses the address with the reply as evidence and ends every
sequence that involves the person.

Campaign sending holds itself when the latest sends (`campaigns.hold`,
500 by default) cross a hold level: 0.3% complaints or 5% hard bounces
(warnings at 0.1% and 2%). The admins (the policy's and those of
`AEMARKET_ADMINS`) get a bell entry, the Deliverability screen shows a
banner, the status page (`/api/status`) shows the sending item red, and
nothing is sent until an admin resumes with a reason; the window then
starts again. The hold and the suppression list are checked before a batch
is recorded as `sending`, so a held or suppressed recipient never gets a
Message-ID. An SMTP refusal of an unknown user (5.1.1, 5.1.10, 5.2.1) after
that point is recorded against the `sending` entry as a hard bounce and
suppresses the address in the same commit; soft bounces suppress after three in a row
(`campaigns.soft_bounce_limit`). Lifting an unsubscribe or complaint
suppression needs an admin, a reason and a confirmation, and the entry
stays in the list as history. DKIM keys under 2048 bits are a warning.

People carry a legal basis (`consent`, `legitimate_interest`, `contract`,
`none`) with its source and date. Imports must name one; the Pipedrive
import marks contacts with an open or past deal as legitimate interest and
the others as none, never replaces a basis recorded in aemarket on a
re-run, and gives a record kept apart as a possible duplicate no wider
basis than the record on file it may duplicate. Campaigns mail people with marketing consent; an admin
may open a campaign to legitimate interest, and those recipients get a
footer that names the business relationship instead of consent. People
with the basis `none` are never mailed. Forms with marketing consent use
double opt-in unless the form switches it off: the marketing consent waits
on the person until they confirm by the link mailed to them
(`/confirm`), and the consent records the form id and a hash of the
consent wording. The confirmation is mailed after the submission is stored,
on every path that stores one: at once, from the queue of submissions that
arrived while the store could not write, or when an editor releases a
submission the screening held; a held submission sends nothing. The mail
and the confirmation page speak the form's language (English, German,
Russian or French).

The footer of campaign mail is one footer in the campaign's language: the
note on why the reader gets the mail (consent, a business relationship or
their request), the company and its postal address, the unsubscribe link
and the privacy notice link.

Click tracking is a campaign option: the links go through `/c?t=<token>`,
which records the click on the recipient and redirects only to targets the
server signed. A seed test sends the campaign to the seed inboxes of the
settings and shows their delivery events; whether a message landed in the
inbox or in spam the owner checks in those inboxes.

### Data subject requests

An admin exports a person (`GET /api/people/{id}/export`: a zip with
`person.json` and their files) or erases them (`POST
/api/people/{id}/erase` with a reason and `confirm`). Erasing deletes the
person, their touches, submissions and drafts; removes them from notes,
activities, deals, mail threads and files that belong to others, replacing
their address in text with `[erased]`; replaces their campaign recipient
entries with a placeholder so the counts stay; deletes the entries of the
Trash and the undo list that hold them; and turns their suppressions into
hashes with an `erased` entry, so no later import or form makes the address
mailable. Private mail threads are treated like any other, whoever owns
them. Both the export and the erasure are recorded in the audit log
(`export` and `erase`, naming the person's id and, for an erasure, the
reason).

The git history of the data repository still holds the old versions.
`aemarket gdpr purge --repo <mirror>` rewrites every commit without the
erased people's files, addresses and names. Run it on a mirror clone with
the server stopped, push with `--force --mirror`, then replace every clone
(the server's `--data` directory included). Backups made before the purge
(bundles, the backup repository) still hold the erased data and must be
deleted or purged the same way.

The visitor's IP address and user agent are not stored with a submission or
a consent: the address is read only while the request is answered, by the
rate limit (in memory) and the captcha check. Older versions stored both.
Such records still read, and lose the two fields when they are next written;
`aemarket gdpr scrub-visitors --repo <mirror>` removes them from every
version of the submissions, the people and the Trash. It is run like the
purge, and `--dry-run` only counts.

### Local demo

With `--dev-fake-connectors` campaigns run end to end on the loopback
address: an in-memory relay accepts the mail and reports deliveries
(addresses starting with `bounce` are refused as unknown users,
`softbounce` and `complain` report those events), the DNS checks pass, and
the links point at the local server. `GET /api/dev/outbox` lists what the
relay accepted (admins only).

### Mail sync and sending (`internal/service/mail*.go`)

Pipedrive reads the same mailboxes, so a conversation may be on record both
imported and synced. It becomes one thread (`pkg/sales/mail_merge.go`): at the
sync, at an import, and for what is stored already by
`aemarket crm merge-mail` (`--dry-run` counts, `--undo` puts a run back).
Imported messages carry no Message-ID, so two messages are the same when they
are in the mail of one owner, have the same sender, recipients and subject
(reply marks aside) and are at most two minutes apart; when only the sender
differs, the texts must be the same too. The Gmail thread stays. It takes the
messages and files only the imported one has, the people of both, and the
imported deal and company unless a user picked the deal here (`deal_picked`).
It is shared only when both were. `merged_ids` keeps the old addresses
working, and `pipedrive_id` with `pipedrive_ids` lets a later import find the
thread: it then adds only messages the thread lacks.

A mailbox records its `owner` (who connected it) and the `scopes` Google
granted. One connected before the scopes were widened keeps sending and
shows `needs_reconsent` until its owner signs it in again. Every two minutes
each mailbox that may read is synced: the first time by
`messages.list q=newer_than:90d` (at most 5,000 messages), then by
`history.list` from the stored cursor. When Gmail no longer keeps the
cursor, the backfill runs again.

Each mailbox is read by a job of its own, so a long first read holds up
neither the other mailboxes nor "Sync now". Gmail allows a user 6,000 quota
units a minute and a whole message costs 60, so 5,000 messages take about an
hour. The client keeps each mailbox under that limit and repeats a call
refused for its rate (429, or 403 with a rate or quota reason) or answered
with a 5xx, waiting 1 to 32 seconds or what `Retry-After` says; a send is
repeated only after a rate refusal. The first read keeps the message ids
still to read and the history cursor from before the listing in
`<data>/state/mailsync/<mailbox id>.json`, outside the data repository. After
an error or a restart it goes on from there, and the history since that
cursor then brings what arrived meanwhile. The file is removed at the end.
A message that was deleted since the listing or does not decode is left out
with a line in the log.

Where a sync stands (the cursor, the time, the last error, the count of
threads) changes every round and is kept in
`<data>/state/mailsync/<mailbox id>.sync.json`. A round that brings no mail
makes no commit. `crm/mailsync.yaml` gets the state together with new threads
and at the end of a first read. A server restored without the state directory
goes on from that cursor; when Gmail no longer keeps it, a first read runs
and skips the messages on record. The reply detection of the sequences keeps
its cursor the same way in `<mailbox id>.replies.json`, and on the mailbox's
record as of the last reply found, renewed after five days at the latest,
because Gmail keeps the history for about a week. The hourly check of the
mailboxes' sign-in and warm-up commits only what changed.

A thread is kept when a participant is a person on record or has
the domain of a tracked company; a thread already kept takes every new
message. Bodies are stored as sanitized HTML (an allowlist of tags and
attributes, links opened in a new tab, inline images served from the blob
store) and as text. Attachments go to the blob store as file records linked
to the thread, its people, company and deal. The threads found are committed
after every 200 messages read.

A message written in the CRM is held for ten seconds and can be taken back.
It is then sent through `users.messages.send` from the writer's own mailbox,
in the thread with `In-Reply-To` and `References` when it answers one. The
message is added to the thread with the Message-ID Gmail gave it, so the
next sync does not add it twice, and an `email` touch is logged with each
person on record it went to.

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

**Replies.** A reply that stops a sequence (or, with `stop_all: false`, the
first reply of a person in a round) hands the executor a `reply_task`
intent: the CRM service plans a task due today, "Answer <name>'s reply",
owned by the company's owner (else whoever started the sequence), linked to
the person, the company and its deal, with the sequence and the reply in the
note. An open task for the same reply is not planned twice. The Outreach
section's Replies view lists the answers of the last 90 days, newest first:
the email replies, refusals, out-of-office answers and bounces read from the
mailboxes, and the replies logged by hand (LinkedIn) at a company while its
sequence ran (`answers` in the state, `pkg/sales/sequence_report.go`).

**Per-step report.** For every step of every playbook: the people (per
company) whose sequence reached it, and for an email step the emails sent,
the replies, the refusals and the bounces (`step_stats` in the state). The
playbook's page shows it under the flow; steps nobody reached are listed
with zeros, so the report shows where people stop.

**Enrolling a list.** `POST /api/sequences/enrol` starts a playbook at the
companies named (`company_ids`), else at every company that the CRM list's
filter in the query string selects (`?segment=dream100&tier=1&tag=…&q=…`,
read as `GET /api/crm/companies` reads it). A company parked, with a deal,
already in a sequence or with nobody the playbook would work through is left
out with the reason; at most 200 start at once; `dry_run` only counts. The
playbook's page has the form: segment, tier, tag and words, "Check the
list", then "Start N companies".

## Attribution

`GET /api/attribution?from=&to=&by=first|last` (the last 90 days by the
first touch by default; `pkg/sales/attribution.go`) says which channel,
sequence, campaign, article or form brought each meeting (a `meeting` or
`commercial_reply` touch), lead and deal (a CRM record created in the
period). Our touches with the outcome's people, and for a sequence its
company, within a year before it are the candidates:

| Channel | Touch |
| --- | --- |
| Dream 100 in LinkedIn | a comment, like, connection request, message, InMail or profile view logged by a person (detail: the company's segment) |
| Outreach sequences | the start of the company's sequence (detail: the playbook) |
| Email campaigns | a campaign message sent to the person (detail: the campaign) |
| Content | a `content_shared` or `content_engaged` touch (detail: the piece) |
| Events | a `met` touch |
| Forms, Campaign links, Deal source | the deal's own origin on the day it was made: its form, else its UTM campaign, else its source |

The outcome is credited to the first candidate (or the last, with
`by=last`); without one it is "Not attributed", with the deal's source as
the detail. The report sums meetings, leads, deals, the pipeline created
(the deals' amounts in the report currency, won and lost included) and the
value won, by channel and by channel and detail, and lists every outcome
with its first and last touch. The sidebar's Attribution section draws it,
with the period (30 or 90 days, the quarter, the year) and the model.

## Forms: embedding

The form engine serves these public endpoints without sign-in
(`internal/forms`, mounted by the server next to the API):

| Endpoint | What it returns |
| --- | --- |
| `GET /f/{slug}` | the form as a page of its own: server-rendered HTML that works without JavaScript, with labels, help texts, errors next to each field, the consent checkbox and a layout for phones; `?utm_source=…` and other `utm_*` parameters of the page address, the referring page and answers named by key (`?email=…`) are carried into the form |
| `GET /f/{slug}.js` | the embed script: vanilla JavaScript without dependencies that renders the form into every `<div data-aemarket-form="{slug}">` of the page |
| `GET /f/{slug}.json` | the form's description with a fresh token, for a site that renders the form itself and posts the answers here ([headless forms](../forms-headless.md)) |
| `POST /f/{slug}` | a submission, as JSON (`Content-Type: application/json`) or form-encoded |
| `OPTIONS /f/{slug}` | the CORS preflight of an embedded form |

An inactive or unknown form answers 404 everywhere. The page, the script and
the description are never cached, because each carries a freshly signed
token.

To put a form on one of our sites, add its origin (`https://aenix.io`, no
path) to the form's `allowed_origins` and paste:

```html
<div data-aemarket-form="demo-request"></div>
<script src="https://aemarket.example.com/f/demo-request.js" async></script>
```

The script posts to the server it was loaded from, so the snippet needs no
other settings. It sends the answers with the page address, `document.referrer`
and the `utm_*` parameters of the page, shows the errors under the fields
after a failed attempt and moves the focus to the first one, and then either
follows the form's `redirect_url` or replaces the form with its thank-you
message. Several forms, or the same form twice, may share one page.

The look follows our brand (Lato, the accent `#0971EB`) and is overridden by
CSS variables set on the container or any ancestor:

```css
.contact {
  --aemarket-form-font: Inter, sans-serif;
  --aemarket-form-accent: #c2185b;       /* the button and the focus ring */
  --aemarket-form-accent-text: #fff;
  --aemarket-form-text: #1a1f36;
  --aemarket-form-muted: #5b6275;        /* help texts, "optional" */
  --aemarket-form-bg: transparent;
  --aemarket-form-field-bg: #fff;
  --aemarket-form-border: #c9cfdb;
  --aemarket-form-error: #c62828;
  --aemarket-form-link: #0971eb;        /* the privacy and download links */
  --aemarket-form-radius: 4px;
  --aemarket-form-gap: 20px;
  --aemarket-form-max-width: 640px;
}
```

The classes (`aemarket-form`, `aemarket-form__field`, `aemarket-form__input`,
`aemarket-form__submit` and so on) are stable for finer styling.

### The submission request and its answers

A submission body holds the answers by field key and these service fields:

| Key | Meaning |
| --- | --- |
| `_token` | the signed token from the page or the script |
| `_website` | the honeypot: hidden from people, must stay empty |
| `cf-turnstile-response` | the Cloudflare Turnstile response, when Turnstile is on |
| `_page`, `_referrer` | the page the form is on and the page before it |
| `_utm_source`, `_utm_medium`, `_utm_campaign`, `_utm_content`, `_utm_term` | the campaign; without them the server reads `utm_*` from `_page` |

A multiselect is a list of values (repeated keys when form-encoded), a
checkbox or consent `true` or `false`.

| Status | Body (JSON) |
| --- | --- |
| 200 | `{"ok": true, "redirect_url": "…"}` or `{"ok": true, "thank_you": "…"}`, with `submission_id`; a form with a download adds `download` (`title`, `files` of `label` and `url`) and `download_label` |
| 422 | `{"ok": false, "errors": {"email": "…", "_form": "…"}, "token": "…"}`: messages in the form's language (English, Russian, German); `_form` is about the whole form (an expired token, a failed captcha), and `token` replaces the old one for the next attempt |
| 403 | the request came from an origin outside `allowed_origins` |
| 404 | no such active form |
| 429 | too many submissions from the address; `Retry-After` says when to try again |

A browser posting the standalone page gets HTML instead: the page again with
the errors and the visitor's answers (422), a redirect (303) or the thank-you
page. Inside a frame (`?embed=1`) a redirect is a short page that moves the
whole window (`window.top`) to the address, with a link for a browser
without JavaScript, because a 303 would load the site's thank-you page
inside the frame.

### Views: theme, title and frames

The page and the script take the same three settings:

| Page parameter | Script attribute | Effect |
| --- | --- | --- |
| `?theme=dark` or `?theme=light` | `data-theme="dark"` | the colours for a dark or light page; without it the light default. The dark colours are those of aenix.io (`#151d30` fields, `#f1f5ff` text, `#8fc8ff` links) and are overridden by the same CSS variables |
| `?title=0` | `data-title="hide"` | leaves out the form's title, when the site's card has its own heading |
| `?embed=1` | — | the page for an `<iframe>`: no page background or padding, and after each change of height it posts `{"type": "aemarket-form-height", "slug", "height"}` to the parent window |

The settings travel with the form as hidden `_embed`, `_theme` and
`_notitle`, so the page with errors and the thank-you keep them; they are
never stored as answers.

Every HTML answer carries `Content-Security-Policy: frame-ancestors 'self'`
followed by the form's allowed origins, so only our own sites can frame a
form; pages of no form (not found, an unknown edit link) allow only
`'self'`.

### Forms on aenix.io

The site embeds a form with the script, in a container that maps the site's
design tokens (`themes/aenix-v2/assets/v2/css/tokens.css`) to the form's
variables, so the form follows the site's theme switch:

```html
{{/* layouts/shortcodes/aemarket-form.html: {{< aemarket-form slug="discovery" >}} */}}
{{ $slug := .Get "slug" }}
{{ $base := site.Params.aemarket_forms | default "https://aemarket.aenix.io" }}
<div class="aemarket-site-form" data-aemarket-form="{{ $slug }}" data-theme="dark" data-title="hide">
  <noscript><a href="{{ $base }}/f/{{ $slug }}">Open the form</a></noscript>
</div>
<script src="{{ $base }}/f/{{ $slug }}.js" async></script>
```

```css
.aemarket-site-form {
  --aemarket-form-font: var(--font-sans);
  --aemarket-form-text: var(--text-heading);
  --aemarket-form-muted: var(--text-muted);
  --aemarket-form-bg: transparent;
  --aemarket-form-field-bg: var(--surface-subtle);
  --aemarket-form-border: var(--border-default);
  --aemarket-form-accent: var(--action-primary);
  --aemarket-form-accent-text: #fff;
  --aemarket-form-link: var(--text-link);
  --aemarket-form-radius: var(--radius-control);
  --aemarket-form-max-width: none;
}
```

`data-theme="dark"` matches the site's default; on the light theme the
variables above already carry the light colours, so the attribute can stay.
Without JavaScript the `<noscript>` link opens the form's own page. A site
that wants a frame instead uses
`<iframe src="{base}/f/{slug}?embed=1&theme=dark&title=0">` and sets the
frame's height from the `aemarket-form-height` message.

Which form goes where (all in English; each lists `https://aenix.io` and
`https://www.aenix.io` in `allowed_origins`):

| Page | Slug | After sending |
| --- | --- | --- |
| /contact/ ("Send a message") | `discovery` | /contact/thank-you/ |
| a solutions page, for an architecture review | `demo` | /demo/thank-you/ |
| /partners/#apply | `partner` | /partners/thank-you/ |
| /products/kubernetes-deep-dive/ | `course` | /products/kubernetes-deep-dive/thank-you/ |
| /resources/dora-compliance-checklist/ | `dora-compliance-checklist` | the resource's thank-you page; the file is also mailed |
| /resources/nis2-compliance-checklist/ | `nis2-compliance-checklist` | the same |
| /resources/vmware-migration-checklist/ | `vmware-migration-checklist` | the same |
| /resources/cloud-repatriation-tco-worksheet/ | `cloud-repatriation-tco-worksheet` | the same (PDF and CSV) |
| /resources/platform-engineering-maturity-assessment/ | `platform-engineering-maturity-assessment` | the same |
| /resources/sovereign-ai-decision-guide/ | `sovereign-ai-decision-guide` | the same |

### Spam protection

- **Honeypot.** A filled `_website` is a strong spam signal.
- **Fill time.** The token is an HMAC of the form's slug and the render time.
  A submission sooner than 3 seconds after rendering is a weak signal: alone
  it is held for review, with the honeypot it is spam; a token older
  than 24 hours, made for another form or forged is refused with a fresh
  token, so a visitor who left the tab open just sends again.
- **Rate limit.** At most 5 submissions a minute and 30 an hour from one IP
  address, and at most 20 a minute and 200 an hour to one form whatever the
  address (token buckets in memory, per replica). The address is the direct
  peer; `X-Forwarded-For` counts only on a request from a proxy in
  `AEMARKET_TRUSTED_PROXIES`, and then the rightmost entry that is not a
  trusted proxy is the client.
- **Token uses.** One rendered token carries at most 3 submissions; the
  fourth is refused with a fresh token.
- **Turnstile.** With a site key and a secret configured, the widget is added
  to every form and its response is verified with Cloudflare; when Cloudflare
  cannot be reached, the submission is accepted with a note, because a lost
  lead costs more than one spam submission.

Spam is answered like a success, so a bot learns nothing, and is stored with
status `spam` without creating a person, a company or a deal. A held
submission is answered normally and waits under "Needs review".

On a site that is not among the allowed origins, the embed script sends
nothing: it writes to the browser console which origin to add (Forms →
the form → Settings → Allowed sites) and shows "This form is not set up for
this site" in place of the form.

### What the service implements

The handler is built over an interface the CRM service implements:

```go
type Backend interface {
	FormBySlug(slug string) (sales.Form, bool)
	Submit(ctx context.Context, form sales.Form, answers map[string]any, meta forms.SubmissionMeta) (sales.Submission, error)
}
```

`Submit` receives answers already checked by `sales.NormalizeSubmission`,
stores the submission (status `spam` when `meta.Spam`, `held` when the
screening score says so), and for a real one
applies `sales.PlanSubmission`: it gives the new records ids with
`SubmissionPlan.Link`, writes the person, the company, the lead or deal and
the `engaged` touch, merges `PersonFields` and `CompanyFields` into their
custom fields, and notifies the `notify` logins. A `sales.FieldErrors` error
is shown to the visitor as field errors. A form is checked with
`sales.ValidateForm` before it is saved.

All of a real submission is one commit by `form`: the new or changed person
and company (an answer that no longer fits its custom field stays on the
submission only), the lead or deal, the touch, the submission with the ids
of what it created, and a `submission` notification for each `notify` login
(mailed when the service mailbox is set). When the form's target no longer
fits the configuration, the deal is kept rather than lost: a source or deal
type off the lists is dropped, and a deal whose pipeline or stage is gone
becomes a lead. Submissions run one at a time, so two at once never create
the same person twice.

The server mounts the handler at `/f/` with the token key
`AEMARKET_FORMS_KEY` (by default derived from `AEMARKET_SESSION_KEY` with
HKDF-SHA256), Turnstile when `AEMARKET_TURNSTILE_SITE_KEY` and
`AEMARKET_TURNSTILE_SECRET` are set, and the proxy trusted for the visitor's
address.

Forms are kept as YAML files and loaded with
`aemarket crm load-forms --dir DIR [--dry-run]`: every `*.yaml` in the
directory is checked against the pipelines, fields and lists, the valid
ones are written in one commit (a slug on record is updated in place and
keeps its id), and every problem of the others is printed; with any invalid
form the command fails after writing the rest.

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
