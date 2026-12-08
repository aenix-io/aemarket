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

A mark counts only on its date, so yesterday's marks simply stop applying and nothing has to be cleaned up.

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

## Help texts

New help keys (English placeholders are fine): `actions.view.prepared`, `actions.row.ready`, `actions.row.add_post`, `person.exclude`, `person.post`, `people.toggle.excluded`. The Russian texts in web/src/help.ru.ts and help-page.ru.ts are written by the owner's side, not by the implementer: add the keys with a TODO English text and list them.

## Constraints

- Code, comments, UI text and docs are in English. No explanatory banners.
- Keep the existing style: pure helpers with unit tests, smoke tests for screens (renderToStaticMarkup), and Go tests for the model, derive, import and MCP tools.
- Old YAML loads unchanged.
- `make lint`, `make test` and `make test-web` are green.
