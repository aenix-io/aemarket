# Assistant prep: an assistant prepares the owner's day

The owner's request (2026-12-08): an assistant (Leonella, an editor) goes through the day's contacts every morning. She updates them, removes outdated contacts and broken accounts, and adds where each person has a fresh post to comment on. From that she builds the owner's final task list for the day, for Dream 100 and integrators. She works in the UI and through her own Claude over MCP. LinkedIn is opened by people only; aemarket stores what they found.

## 1. Excluding a person

A person can be excluded with a reason, so they leave every list without losing history.

**Model**
- `Person.Excluded *Exclusion` is stored as `yaml:"excluded,omitempty" json:"excluded,omitempty"`.
- `Exclusion` has these fields:
  - `reason`: one of `broken_account`, `wrong_person`, `not_relevant`, `duplicate`, `other`;
  - `note` (free text);
  - `by` (the principal);
  - `at` (time).

**Derive.** An excluded person is out of everything that derives work:
- Actions and Today;
- Start warming;
- sequences;
- the map;
- company reach and warmth;
- counts on category tabs.

The touch history stays.

**Import.** Apollo CSV import and enrichment never bring an excluded person back. A match by Apollo id, LinkedIn URL, email or name+company is skipped, and the skip is reported in the preview as "excluded earlier".

**REST and MCP**
- REST:
  - `POST /api/people/{id}/exclude {reason, note}`;
  - `POST /api/people/{id}/restore`.
- MCP:
  - `sales_exclude_person {person_id, reason, note}`;
  - `sales_restore_person {person_id}`.
- All of them require an editor.

**UI**
- *Person dossier.* An "Exclude" button opens a small form with the reason as radio buttons and a note. An excluded person's dossier shows the reason, who excluded them and when, and a "Restore" button.
- *People.* The table hides excluded people unless the toggle "Excluded" is on, like Alumni.
- *Actions.* In Start warming and Update data rows, a small "Exclude" action next to the row's buttons opens the same form.

`DELETE /api/people/{id}` stays, but the UI does not offer it.

## 2. The post to comment on

**Model**
- `Person.Post *PostPick` is stored as `yaml:"post,omitempty" json:"post,omitempty"`.
- `PostPick` has these fields:
  - `url` (required, http/https);
  - `about` (one line, at most 200 characters);
  - `by`;
  - `at`.

It means: comment on this post next.

**Rows.** In Start warming, Engage and any row whose action is a comment, a person with a `post` shows:
- a primary link "The post" to the URL;
- the `about` text in the reason column;
- the activity link only as a secondary link.

A person with a `post` keeps a row until the comment is logged, even after today's batch has moved on to other companies: a cold person in Start warming, anyone else in Engage, the oldest pick first. A person listed in an earlier group keeps that row, which carries the post too.

Logging a comment touch on the person clears `post`. The touch keeps the URL in its `url` field when the touch model has one; add it if it does not.

**Setting it**
- *Actions.* Each person row in those groups has an "Add post" action, a small inline form with the URL and "About".
- *Dossier.* The person dossier shows the current post and lets an editor replace or clear it.
- *API.*
  - REST: `PUT /api/people/{id}/post {url, about}`, `DELETE /api/people/{id}/post`.
  - MCP: `sales_set_post {person_id, url, about}`, `sales_clear_post {person_id}`.

## 3. Prepared for the owner

An editor marks rows of today's Actions as prepared for a given person, by default the owner of the company or "tym83" when none is set. That person can then look at only what was prepared.

**Model**
- `Prepared *Prep` goes on both Person and Company, as `yaml:"prepared,omitempty" json:"prepared,omitempty"`.
- `Prep` has these fields:
  - `for` (principal/login);
  - `date` (YYYY-MM-DD in AEMARKET_TZ);
  - `by`;
  - `at`.

A mark counts only on its date, so yesterday's marks simply stop applying and nothing has to be cleaned up. The one exception is a person with a `post`: their mark holds until the comment is logged, so a prepared person stays in "Prepared for me" on the following days.

**Actions**
- *Marking.* Every row (person rows and company rows: news, update data, act now signals tied to a company or person) gets a "Ready" toggle for editors.
- *The prepared view.* A view switch at the top: "All" or "Prepared for me". It is also settable as `?view=prepared` and remembered in the URL. "Prepared for me" shows only rows prepared today for the signed-in user, keeps the group order and keeps the category tabs (Dream 100, Integrators ...) with counts of prepared rows.
- *The header.* It shows "N prepared for <who> today" next to the to-do count.
- *Logging.* When a row in the prepared view is logged, it disappears as now.

**API**
- REST:
  - `POST /api/prepare {for, items:[{kind:"person"|"company", id}]}`;
  - `DELETE /api/prepare {items:[...]}`.
- MCP:
  - `sales_prepare {for?, person_ids?, company_ids?}`;
  - `sales_unprepare {person_ids?, company_ids?}`.

**MCP output.** `sales_actions` and `sales_today` include `prepared` and `post` on each item, and accept `view: "prepared"` and `for`.

## 4. Editing a company over MCP

`sales_update_company {company_id, ...fields}` accepts the same fields as `PATCH /api/companies/{id}`: name, segment, tier, region, sector/industry, owner, parked, notes, website, linkedin, tags, and whatever else the PATCH takes. A field left out is left unchanged. It requires an editor and returns the updated company.

## 5. Snoozing a person

Many people fit by role but post nothing on LinkedIn, and on the first day nine of fifteen were like that. Excluding them is wrong, and leaving them in Start warming fills the day with people nobody can comment on. A snoozed person is put off for a while and comes back by itself, a few a day, mixed in with the others.

**Model**
- `Person.Snoozed *Snooze` is stored as `yaml:"snoozed,omitempty" json:"snoozed,omitempty"`.
- `Snooze` has these fields:
  - `until` (a day, YYYY-MM-DD);
  - `reason`: `quiet_linkedin` or `other`;
  - `note`;
  - `by`;
  - `at`.
- `Settings.SnoozeReturnsPerDay` (`snooze_returns_per_day`) is how many snoozed people come back on one day at most; the default is 3, and 0 means no limit.

**The return date.** Snoozing for N days (14, 30, 60 or 90; 14 by default) asks for a return on base = today + N. The stored `until` is the first day on or after base on which fewer than `SnoozeReturnsPerDay` other people already have that `until`; only people still snoozed and not excluded count. A batch of 20 snoozed on one day for 14 days thus returns three a day over seven days.

**Derive.** While `until` is after today, the person is snoozed (`snoozed_now` in the view) and is out of everything that derives work:
- the Actions groups and the act-now rows about them;
- Today (ready, offers, quiet) and the batch people of `sales_today`;
- Start warming, where the next person of the company takes the free place;
- the choice of the next person in a sequence;
- the counts of rows.

Unlike an excluded person, a snoozed person still counts in the company's reach and warmth, stays in People and the company dossier, and keeps their scores. From `until` on the person is back with no action needed. Logging any touch with the person clears the snooze. Apollo import and enrichment leave it untouched.

**REST and MCP** (editor)
- REST:
  - `POST /api/people/{id}/snooze {days, reason, note}`;
  - `POST /api/people/{id}/unsnooze`.
- MCP:
  - `sales_snooze_person {person_ids, days, reason, note}`: a batch in one commit; the result lists each person's return date;
  - `sales_unsnooze_person {person_ids}`.
- `sales_today`, `sales_find` and `sales_dossier` show the snooze on a person while it holds.

**UI**
- *Actions.* Start warming rows have "Snooze" next to "Exclude"; Update data rows have "Snooze a person…" among the company's people. It opens a small form with the length (2 weeks preselected, 30, 60 or 90 days), the reason ("Quiet on LinkedIn" preselected, or "Other") and a note. After saving, the row leaves its group.
- *Person dossier.* "Snooze" opens the same form. A snoozed person's dossier shows "Snoozed until 22 Dec · Quiet on LinkedIn · by leonella", the note and "Unsnooze".
- *People.* Snoozed people stay in the table with a "Snoozed" badge; the "Snoozed" toggle keeps only them. The company dossier shows the same badge.
- *Settings.* "Snoozed people back per day".

## 6. Decisions in batches

The assistant hands her Claude a morning's decisions in bulk, so the tools that record them take many people in one call and one commit:
- `sales_snooze_person` and `sales_unsnooze_person` take `person_ids`;
- `sales_exclude_person` takes `person_ids` besides `person_id`, with one reason and note for all;
- `sales_set_post` takes `posts: [{person_id, url, about}]` besides the single form;
- `sales_prepare` and `sales_unprepare` already take any number of `person_ids` and `company_ids`.

A batch answers with `people` (each changed person, with `until` for a snooze) and `skipped` (the ids or names left out, with why: no such person, excluded, an invalid post). The single forms keep answering with the person.

## 7. A person's post goes to the person's row

A person's LinkedIn post is the post to comment on in that person's row, never company news. An assistant's Claude once recorded a person's post as a signal of the company, and it landed in React to news.

**Recording signals.** In `sales_add_signals` and `POST /api/signals`, a signal whose URL is a LinkedIn post is recorded as a person's post (`about` = the signal's title, cut to 200 characters) instead of a signal when it belongs to a person on record, who is found in this order:
- the person the call names (`person_id`, or `person_name` matched to a person);
- for `linkedin.com/posts/<handle>_...`, the person whose LinkedIn profile has that handle, in the signal's company first, then anywhere.

A `/feed/update/...` address says nothing about whose post it is, so it goes to a person only when the call names one. A company page's post (`/posts/<company>_...`) matches no person and stays a signal. The MCP result lists the moved posts as `posts_to_person_rows`; the REST call answers `200 {post}` instead of `201` with the signal. The tool descriptions say that a person's post is recorded with `sales_set_post`.

**Moving news recorded earlier.** `POST /api/signals/{id}/to-person {person_id}` sets the person's post from the signal and deletes the signal in one commit. In React to news, a row whose URL is a LinkedIn post has "To person's row": it picks a person of the company, with the one whose handle the URL names preselected.

## Help texts

New help keys (English placeholders are fine): `actions.view.prepared`, `actions.row.ready`, `actions.row.add_post`, `person.exclude`, `person.post`, `people.toggle.excluded`. The Russian texts in web/src/help.ru.ts and help-page.ru.ts are written by the owner's side, not by the implementer: add the keys with a TODO English text and list them.

## Constraints

- Code, comments, UI text and docs are in English. No explanatory banners.
- Keep the existing style: pure helpers with unit tests, smoke tests for screens (renderToStaticMarkup), and Go tests for the model, derive, import and MCP tools.
- Old YAML loads unchanged.
- `make lint`, `make test` and `make test-web` are green.
