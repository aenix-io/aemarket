# CRM UX specification

This document tells the UI agents how every CRM surface of aemarket looks and
behaves. The scope and the data model live in [crm.md](crm.md) and
[sales.md](sales.md); this file covers only the interface: layout, interaction,
states, keyboard and visual language. Every pattern names the product it comes
from and the reason we take it, and every section lists the mistakes of other
products that we deliberately avoid.

The stack stays as it is: React 19, Vite, plain CSS with custom properties, no
UI library. Drag and drop uses native pointer events, charts are our own SVG
(`web/src/charts.tsx`, `chartgeom.ts`), icons are inline SVG components in one
file. No new runtime dependency is needed for anything below; where a
dependency would be tempting (a rich-text editor, a graph layout library, a
virtual list), the section says how to build the small version we need.

Research date: 2026-12-17. Sources are listed at the end of each section.

## Contents

1. [Principles](#1-principles)
2. [Visual language](#2-visual-language)
3. [Global layout, navigation, command palette, keyboard](#3-global-layout-navigation-command-palette-keyboard)
4. [Record lists: tables and saved views](#4-record-lists-tables-and-saved-views)
5. [Pipeline board](#5-pipeline-board)
6. [Record page: deal, company, person](#6-record-page-deal-company-person)
7. [Activity timeline, composer and mail](#7-activity-timeline-composer-and-mail)
8. [Tasks and reminders inbox](#8-tasks-and-reminders-inbox)
9. [Form builder, submissions and CFP review](#9-form-builder-submissions-and-cfp-review)
10. [Dashboards](#10-dashboards)
11. [Campaign editor and deliverability setup](#11-campaign-editor-and-deliverability-setup)
12. [Sequence builder](#12-sequence-builder)
13. [System states: empty, loading, errors, undo](#13-system-states-empty-loading-errors-undo)
14. [Shared components to build](#14-shared-components-to-build)
15. [Implementation notes](#15-implementation-notes)
16. [Top decisions](#16-top-decisions)

---

## 1. Principles

These rules decide every case the sections below do not cover.

1. **Speed is the feature.** The owner leaves Pipedrive because it is slow.
   Every view renders from the in-memory model the server already holds; a
   click that changes data updates the screen at once (optimistic update) and
   reconciles with the server response, rolling back with a toast on failure.
   Budgets: a route change paints in under 100 ms with cached data, a filter
   change re-renders a 1 000-row table in under 50 ms, the command palette
   opens in under 30 ms. The bar is Linear.
2. **Everything is reachable from the keyboard**, and the mouse path is never
   longer than three clicks. Each frequent action has a single-key shortcut
   shown in its tooltip and in the command palette, so the user learns
   shortcuts by using the mouse.
3. **Edit where you read.** A value is edited in place: in the table cell, on
   the board card, in the record's field list. Modal forms appear only when
   something is created with several required fields at once (a deal from
   scratch, a form, a campaign).
4. **The URL is the state.** The open record, the view, filters, sorting,
   grouping, the open tab and the opened side panel live in the URL, so a link
   pasted into Slack opens exactly what the sender saw, and Back works.
5. **One record, three depths.** A record shows as a row or card (glance), as a
   side panel over the list (peek, without losing the list) and as a full page
   (work). The same components render all three.
6. **The account is the centre.** A person or deal always shows its company,
   and a company shows its people, deals, mail and touches in one place,
   because aemarket is account-based (crm.md, "Account-based").
7. **The interface explains itself.** No explanatory banners, no "this screen
   shows…" texts and no framed boxes around paragraphs of advice (owner's
   rule). Labels, empty states with one action, and tooltips on hover do the
   explaining. Help stays in the existing `HelpTip` marks.
8. **Nothing is lost.** Every destructive or bulk action shows an undo toast
   for eight seconds and is in the record's history; deletion of records is
   archival, restored from the history.
9. **Density by default, air where reading happens.** Tables and boards are
   dense (32 px rows); record pages, the mail reader and the campaign editor
   give text room to breathe.
10. **UI copy is plain English** with full sentences in messages: what
    happened and what to do. Never "silently", never "vs" in labels (write
    "compared with"), never jargon where a verb works.

---

## 2. Visual language

### 2.1 Typeface

Lato 2.0, self-hosted as WOFF2 from `web/public/fonts/` (the Lato 2.0 family
from latofonts.com, OFL). Use Lato 2.0, not the Google Fonts build: the Google
build is version 1 and has no Cyrillic, while our data has Russian names and
lost reasons. Ship four files: Regular 400, Italic 400, Semibold 600, Bold 700,
subset to Latin, Latin Extended and Cyrillic, with `font-display: swap`.
Fallback stack: `Lato, -apple-system, BlinkMacSystemFont, "Segoe UI", "Noto
Sans", sans-serif`. Code, DNS records and IDs use `ui-monospace, "SF Mono",
Menlo, Consolas, monospace`.

Numbers in tables, board totals, money and charts use
`font-variant-numeric: tabular-nums` so columns align (Lato 2.0 has `tnum`).

### 2.2 Type scale

Lato runs small and light compared with system fonts, so the base is 14 px
for reading and 13 px for dense data.

| Token | Size / line height | Weight | Use |
| --- | --- | --- | --- |
| `--t-display` | 28 / 34 | 700 | dashboard KPI numbers |
| `--t-h1` | 22 / 28 | 700 | record name in the page header |
| `--t-h2` | 17 / 24 | 700 | section titles, dialog titles |
| `--t-h3` | 14 / 20 | 700 | group headers, card titles |
| `--t-body` | 14 / 21 | 400 | notes, mail bodies, descriptions |
| `--t-ui` | 13 / 18 | 400 | tables, fields, buttons, menus |
| `--t-small` | 12 / 16 | 400 | metadata, timestamps, chips |
| `--t-micro` | 11 / 14 | 600, +0.02em, uppercase | column headers, section labels |

Field labels are `--t-small` in `--fg-muted`; values are `--t-ui` in `--fg`.
Never use weights below 400; Lato Light disappears on dark backgrounds.

### 2.3 Spacing and sizing

A 4 px grid: `--s-1: 4px`, `--s-2: 8px`, `--s-3: 12px`, `--s-4: 16px`,
`--s-5: 20px`, `--s-6: 24px`, `--s-8: 32px`, `--s-10: 40px`.

| Element | Size |
| --- | --- |
| Table row | 32 px (compact), 40 px (comfortable, user setting) |
| Input, button, select | 28 px in toolbars and tables, 32 px in forms |
| Icon | 16 px in UI, 14 px inline with `--t-small`, 20 px in the sidebar |
| Sidebar | 232 px, collapsible to 52 px (icons only) |
| Side panel (peek) | 480 px, resizable 400–720 px, remembered per user |
| Board column | 272 px |
| Record page left column | 360 px, resizable 300–480 px |
| Radius | `--r-1: 4px` (chips, inputs), `--r-2: 6px` (buttons, cards), `--r-3: 10px` (panels, dialogs, popovers) |

### 2.4 Color tokens

The brand accent is `#0971EB`. It has 4.59:1 contrast on white, enough for
white text on an accent button and for accent text on pure white, but only
4.27:1 on tinted backgrounds, so links and accent text use the darker
`--accent-fg`. All pairs below were checked against WCAG AA.

These tokens replace the GitHub-derived values in `base.css`; the existing
variable names (`--fg`, `--muted`, `--line`, `--bg`, `--accent`,
`--accent-emphasis`, `--danger`…) stay as aliases so current screens keep
working, and new CRM code uses the new names.

| Token | Light | Dark | Use |
| --- | --- | --- | --- |
| `--bg` | `#FFFFFF` | `#0F1115` | page |
| `--bg-subtle` | `#F7F8FA` | `#171A21` | sidebar, table header, board background |
| `--bg-raised` | `#FFFFFF` | `#1C2029` | cards, popovers, dialogs, side panel |
| `--bg-hover` | `#F1F3F6` | `#222733` | row and item hover |
| `--bg-selected` | `#E8F1FD` | `#16263D` | selected rows, active nav item |
| `--fg` | `#1A1D23` (16.9:1) | `#E6E8EC` (15.4:1) | text |
| `--fg-muted` | `#5B6270` (6.1:1) | `#9BA3B0` (7.4:1) | labels, metadata |
| `--fg-faint` | `#767D89` (4.2:1, large or non-text only) | `#7E8694` (5.2:1) | placeholders, disabled, icons |
| `--line` | `#DDE1E7` | `#2A303B` | borders, dividers |
| `--line-strong` | `#C5CBD4` | `#3A4250` | input borders, focus-free outlines |
| `--accent` | `#0971EB` | `#3B8CF0` | primary buttons, focus ring, selection, drop indicators |
| `--accent-fg` | `#0B5FC4` (6.1:1) | `#5AA2F7` (7.2:1) | links and accent text |
| `--accent-soft` | `#E8F1FD` | `#16263D` | accent backgrounds: selected chip, active filter |
| `--on-accent` | `#FFFFFF` | `#FFFFFF` | text on accent fill |
| `--success` | `#17803F` (5.0:1) | `#3FBF77` (8.0:1) | won, passed checks, DNS verified |
| `--warning` | `#B35C00` (4.7:1) | `#F0A040` (8.8:1) | rotting, due today, pending DNS |
| `--danger` | `#C9372C` (5.2:1) | `#F26B5E` (6.3:1) | lost, overdue, failed checks, destructive actions |
| `--success-soft` / `--warning-soft` / `--danger-soft` | 10% tint of the colour on `--bg` | 18% tint on `--bg` | status backgrounds |
| `--focus` | `0 0 0 2px var(--bg), 0 0 0 4px var(--accent)` | same | focus ring |

**Option colors** for select fields, stages and tags: eight hues (gray, blue,
teal, green, yellow, orange, red, purple), each as a pair: a soft background
and a text color that passes 4.5:1 on it, in light and dark. Chips always show
the text label; color never carries meaning alone (the existing palettes
`vivid` and `marine` keep working by remapping these eight pairs).

**Chart colors**: series 1 is `--accent`, the rest come from the option
palette in the order blue, teal, orange, purple, green, red, yellow, gray;
won is always `--success`, lost always `--danger`, weighted or forecast
values use the same hue at 45% opacity with a 1 px solid outline.

### 2.5 Elevation and density

Three levels only: flat (tables, board background), raised (cards: 1 px
`--line` border, no shadow), floating (popovers, menus, palette, toasts, side
panel: `0 8px 24px rgba(15,17,21,.12), 0 1px 2px rgba(15,17,21,.08)` in
light; in dark a 1 px `--line-strong` border plus `0 8px 24px rgba(0,0,0,.5)`).
Cards lift to floating only while dragged.

A density switch in Settings → Appearance toggles `data-density="compact |
comfortable"` on `<html>`; tokens for row height, paddings and the table font
size switch on it. Compact is the default.

### 2.6 Light and dark

The existing `data-theme` (`light | dark`, system by default) and
`data-palette` axes in `theme.ts` stay. Dark mode is designed, not inverted:
surfaces get lighter as they rise (page `#0F1115`, raised `#1C2029`), borders
replace shadows, saturated colors are lightened (table above). Mail bodies and
campaign previews render on a white sheet in both themes, because the HTML of
a letter is authored for white; the campaign editor has its own "preview in
dark mail clients" toggle (section 11).

### 2.7 Icons

One file, `web/src/icons.tsx`, exporting small components:
`<Icon name="deal" size={16} />` renders an inline SVG with a 24×24 viewBox,
`stroke="currentColor"`, `stroke-width="1.75"`, `fill="none"`, round caps and
joins (the Lucide drawing style, redrawn or copied with their ISC licence
noted in the file header). No icon font, no sprite request, no dependency.

The set (about 60): navigation (`home`, `inbox`, `deal`, `company`, `person`,
`pipeline`, `table`, `board`, `chart`, `form`, `mail`, `send`, `sequence`,
`settings`, `search`, `bell`), objects (`task`, `call`, `meeting`, `note`,
`file`, `link`, `linkedin`, `calendar`, `clock`, `flag`, `star`, `tag`,
`money`, `globe`, `phone`), actions (`plus`, `edit`, `trash`, `archive`,
`copy`, `check`, `x`, `more`, `drag`, `filter`, `sort`, `group`, `eye`,
`eye-off`, `undo`, `snooze`, `reply`, `forward`, `attach`, `sparkle` for the
AI, `play`, `pause`, `branch`, `split`), states (`alert`, `info`, `lock`,
`spinner`, `dot`, `chevron-*`, `arrow-*`). Brand marks (LinkedIn, Gmail) keep
their own glyphs in their colors.

Icons are never the only label of an action outside toolbars; in toolbars an
icon button has an `aria-label` and a tooltip with the shortcut.

### 2.8 Motion

Motion explains where something went; it never decorates.

| What | Duration | Easing |
| --- | --- | --- |
| Hover, focus, color changes | 80 ms | linear |
| Popover, menu, tooltip in | 120 ms (opacity + 4 px translate) | `cubic-bezier(.2,.8,.2,1)` |
| Side panel, dialog in | 180 ms (panel slides 24 px; dialog scales from .98) | same |
| Out (any) | 100 ms | `ease-in` |
| Drag: lift | 120 ms to 2° rotation and floating shadow | same |
| Drop: settle | 160 ms to the target slot (FLIP) | same |
| Reorder of siblings while dragging | 150 ms translate | same |
| Toast in / out | 160 / 120 ms from the bottom | same |

`prefers-reduced-motion: reduce` turns every transform into an instant change
and keeps only opacity fades of 80 ms. Nothing animates on first paint; lists
never stagger in.

### Sources

- Lato 2.0 and its Cyrillic coverage: https://www.latofonts.com/lato-free-fonts/
- Lucide icon style (ISC): https://lucide.dev/license
- WCAG contrast: https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum.html
- Linear display options and density as a reference: https://linear.app/docs/display-options

---

## 3. Global layout, navigation, command palette, keyboard

### 3.1 Layout

Owner's decision (17.12.2026): the sidebar holds top-level sections only, and
each section's screens are horizontal tabs in the header.

```
┌──┬─────────────────────────────────────────────────────────────────────────┐
│◆ │ Deals · Companies · People · Tasks · Mail · Dashboards   [⌘K Search] 🔔 ⋯ │ ← header 44px
│★ ├─────────────────────────────────────────────────────────────────────────┤
│$ │ view tabs:  Board · All open · My deals · Closing this month +          │ ← view bar 40px
│  │ [Filter ▾] [Sort ▾] [Group ▾] [Fields ▾]          12 deals · €84k [+ New]│
│  ├─────────────────────────────────────────────────────────────────────────┤
│  │                                                                         │
│  │                        content                    ┌───────────────────┐ │
│✉ │                                                   │ peek side panel   │ │
│⤓ │                                                   │ (record, 480px)   │ │
│⚙ │                                                   └───────────────────┘ │
│🔒│                                                                         │
│ⓘ │                                                                         │
└──┴─────────────────────────────────────────────────────────────────────────┘
```

**Sidebar**: a slide-out panel. By default it is a 52 px rail of section
icons with tooltips; hovering it for 250 ms slides it out to 232 px with
labels over the content, and its toggle, `[` or `⌘\` keep it open and push
the content aside (remembered in localStorage). Below 900 px it is a drawer
over the content that closes on `Esc` or a press outside. It moves with
`transform` and does not animate under `prefers-reduced-motion`.

- Top, in this order (owner's decision, 17.12.2026, which moved Campaigns
  and Forms out of CRM into sections of their own):
  - **Dream 100**: the existing outreach screens (Actions, Map, Progress,
    Companies, People, Signals, Events, Alumni, Pipeline, Sequences,
    Feedback).
  - **CRM**: Deals, Companies, People, Tasks, Mail, Dashboards.
  - **Outreach**: account outreach and sequences, added by its own change.
  - **Email campaigns**: Campaigns (the list and the editor), Deliverability
    (senders, the sending subdomain's DNS records, the warm-up) and
    Suppressions (admins only).
  - **Forms**: Forms (the list and the builder), Submissions (of one form or
    of every form) and CFP review.
  - **Content**: articles and cross-posting, added by its own change.
- Bottom, by permission: Mailboxes, Import, Settings, Access, Help.

**Header** (44 px): the active section's screens as tabs, then the button
that opens the command palette, the reminders bell and the account menu
(feedback mode, aeman, sign out). The Dream 100 screens keep their current
paths (`/map`, `/companies/:id`, …); CRM screens live under `/crm/<tab>`
(`/crm/deals`, `/crm/deals/:id`, `/crm/tasks`, …). Email campaigns live under
`/campaigns/<tab>` and Forms under `/forms/<tab>`, where the first tab is
left out of the address and a record opens at the section's root
(`/campaigns`, `/campaigns/deliverability`, `/campaigns/:id`, `/forms`,
`/forms/submissions`, `/forms/review`, `/forms/:id`). The old addresses
`/crm/forms…` and `/crm/campaigns…` open the same screens and are replaced
by the new ones in the address bar. `G` chords jump to sections and
screens (`G N` Email campaigns, `G F` Forms). The UI kit's review page is `/ui` (admins only, in no
section).

**View bar** (40 px) on list-like screens: saved views as tabs on the left,
then the toolbar (Filter, Sort, Group, Fields, layout switch table/board), a
live summary (count and sum of the amount in the report currency) and the
primary "New" button on the right.

**Side panel (peek)**: opening a record from a list or board opens it in a
480 px panel on the right; the list stays interactive and keeps its scroll.
`↑`/`↓` (or `J`/`K`) in the list moves the panel to the next record. `⌘↵` or
the expand button opens the full page; `Esc` closes. This is the Attio and
Linear pattern; Pipedrive and HubSpot navigate away to a full page and lose
the list position, which is the most frequent complaint about clicking
around in them.

### 3.2 Command palette

`⌘K` (`Ctrl K` on Linux and Windows) and `/` open a centred palette
(640 px wide, top 15% of the viewport).

```
┌────────────────────────────────────────────────────────────┐
│ 🔍 acme                                              Esc │
├────────────────────────────────────────────────────────────┤
│ RECORDS                                                     │
│ ▣ Acme GmbH            company · Dream 100 · 4 people    ↵ │
│ $ Acme — Cozystack PoC deal · Demo · €24 000            │
│ ☺ Anna Schmidt         person · CTO, Acme GmbH          │
│ ACTIONS                                                     │
│ + Create deal for Acme GmbH                           D │
│ ✓ Add task to Acme GmbH                               T │
│ GO TO                                                       │
│ ▤ Dashboards › Forecast                              G A │
├────────────────────────────────────────────────────────────┤
│ ↑↓ move · ↵ open · ⌘↵ open in panel · Tab act on record     │
└────────────────────────────────────────────────────────────┘
```

Behaviour:

- Empty query shows *Recent* (last 8 opened records and views) and the five
  most used commands.
- The query matches records (fuzzy on name, email, domain, deal title),
  commands ("create deal", "log call", "snooze"), navigation ("go to
  forecast") and settings, ranked by match quality and recency. The search is
  client-side over the loaded index, so results appear per keystroke.
- **Context commands first:** with a record open or rows selected, the
  palette lists actions on them on top ("Move 3 deals to stage…", "Change
  owner…", "Add to sequence…"). This is Linear's command menu: the palette is
  how every action is reached, not only search.
- **Nested steps:** choosing "Move to stage…" replaces the list with stages
  (breadcrumb chip in the input: `Move to stage ›`); `Backspace` on an empty
  input goes back.
- `Tab` on a record result opens its action list without opening the record.
- Prefixes: `>` commands only, `@` people, `#` companies, `$` deals.

### 3.3 Keyboard map

Single keys work when focus is not in a text field. `?` opens a sheet with all
shortcuts, grouped as below (Close and Linear both make `?` the entry point).
Each shortcut also appears in the tooltip of its button. Single keys and `G`
chords can be turned off in the account menu (WCAG 2.1.4); `⌘K` and the other
shortcuts with a modifier stay on.

| Scope | Keys | Action |
| --- | --- | --- |
| Global | `⌘K`, `/` | command palette |
| | `?` | shortcut sheet |
| | `G` then `T` / `I` / `D` / `C` / `P` / `A` / `M` / `S` / `F` | go to Today, Tasks (inbox), Deals, Companies, People, Dashboards (analytics), Campaigns (mail), Sequences, Forms |
| | `G` then `O` / `N` / `W` / `H` | go to Outreach, the Campaigns section, Content, Help |
| | `C` | create: the palette's Create step (deal, company, person, task, and what the open screen or record adds: note, call, form, campaign, email) |
| | `[`, `⌘\` | collapse or expand the sidebar |
| | `⌘Z` | undo the last change (section 13) |
| Lists and boards | `J` / `K` or `↓` / `↑` | next / previous row or card |
| | `←` / `→` on the board | previous / next column |
| | `↵` | open in the side panel; `⌘↵` full page |
| | `X` | select row; `Shift X` or `Shift ↓` extends; `⌘A` all |
| | `F` | add filter; `Shift F` clear filters |
| | `E` | edit the focused cell |
| | `Esc` | clear selection, close panel |
| Record (page or panel) | `E` | edit the first empty key field |
| | `S` | change stage; `O` owner; `A` amount; `L` lost (with reason); `W` won |
| | `N` | new note; `T` new task; `M` new mail; `Shift C` log call |
| | `1`…`6` | switch tab (Activity, Mail, Tasks, Notes, Files, Fields) |
| | `.` | more actions menu |
| Field rows | `↵` | edit the value; `Shift F10` field menu (Move up, Move down, Hide); `⌥↑` / `⌥↓` move the field |
| Tasks inbox | `D` or `Space` | done |
| | `H` | snooze (opens the snooze menu) |
| | `R` | reschedule (date picker) |

### 3.4 Interactions and states

- **Focus** is always visible (`--focus` ring) when navigating by keyboard
  (`:focus-visible`), never on mouse click.
- **Hover-revealed actions** (row actions, drag handles) also appear on
  keyboard focus of the row.
- **Bell**: a popover listing reminders due, replies to our mail, mentions in
  notes and failed sends, each with the record and a one-key action (done,
  snooze, open). The badge counts unseen items; opening marks them seen.
- **Offline or server unreachable**: a thin `--warning` bar under the top bar,
  "Not connected. Changes are kept and will be sent when the connection is
  back." Optimistic changes queue and replay.

### 3.5 Anti-patterns

- Top navigation with nested menus inside menus (HubSpot): reviewers name it
  as the main barrier for new users. We keep one sidebar level plus saved
  views.
- Navigating to a full page for every record (Pipedrive, HubSpot): it loses
  the list position and costs a round trip; we peek in a panel.
- Shortcuts that exist but are not shown anywhere: they stay undiscovered. We
  show them in every tooltip and in the palette.
- A palette that only searches (most CRMs): we route every action through it.

### Sources

- Linear command menu: https://linear.app/changelog/2019-12-18-new-command-menu
- Linear shortcuts help: https://linear.app/changelog/2021-03-25-keyboard-shortcuts-help
- Close keyboard shortcuts (`?`, `j`/`k`, Enter, Smart View actions): https://help.close.com/docs/keyboard-shortcuts
- Attio record pages and saved views in the sidebar: https://attio.com/help/reference/managing-your-data/records/configure-record-pages
- HubSpot reviews about nested menus and clicks: https://www.capterra.com/p/152373/HubSpot-CRM/reviews/
- Twenty views: https://docs.twenty.com/user-guide/views-pipelines/capabilities/kanban-views.md

---

## 4. Record lists: tables and saved views

Deals, Companies, People, Tasks, Submissions and Campaign recipients all use
one `RecordTable` component.

### 4.1 Layout

```
 Board · All open · My deals · Closing this month · + 
 [Stage is Demo, Proposal ×] [Owner is me ×] [+ Filter]   Sort: Expected close ↑   Group: none
┌──┬────────────────────────┬──────────────┬─────────┬───────────┬──────────┬─────────┐
│☐ │ Deal                 ⋮ │ Company      │ Stage   │ Amount    │ Close    │ Owner   │
├──┼────────────────────────┼──────────────┼─────────┼───────────┼──────────┼─────────┤
│☐ │ Acme — Cozystack PoC   │ ▣ Acme GmbH  │ ● Demo  │  €24 000  │ 15 Jan   │ TT      │
│☐ │ Northwind support      │ ▣ Northwind  │ ● Prop. │  $60 000  │ ⚠ 2 Dec  │ TT      │
│☐ │ Globex training        │ ▣ Globex     │ ● Demo  │      —    │ —        │ TT      │
├──┴────────────────────────┴──────────────┴─────────┼───────────┼──────────┴─────────┤
│ 3 deals                                            │ Sum €79k  │                    │
└────────────────────────────────────────────────────┴───────────┴────────────────────┘
```

- Sticky header and a sticky first column (the record name), so wide tables
  scroll horizontally without losing the name.
- A footer row with an aggregate per column, chosen from the column menu:
  count, count empty, sum, average, median, min, max (Notion and Twenty show
  calculations in the footer; Twenty also on kanban columns).
- Numbers right-aligned with tabular figures; money in the record's currency
  with the report-currency equivalent in the tooltip; dates relative when
  within a week ("in 3 days", "yesterday"), absolute otherwise, the full date
  and time in the tooltip.
- Links to related records render as chips with the object icon; clicking one
  peeks that record.

### 4.2 Saved views

A view stores: layout (table or board), visible columns and their widths and
order, filters, sorting, grouping, the board's card fields, and the
aggregates. Views are *shared* (everyone) or *personal*; a personal view shows
a lock icon.

- Tabs in the view bar; `+` creates a view from the current state.
- Changing filters or columns on a saved view marks the tab with a dot and
  shows "Save" and "Reset" in the view bar (Attio, Airtable): edits are never
  saved behind the user's back, and nothing is lost by playing with filters.
- Right-click or `⋮` on a tab: rename, duplicate, make personal or shared,
  delete (with undo), set as default.
- Shipped views per object: Deals: *Board* (default), *All open*, *My deals*,
  *Closing this month*, *Without next step*, *Rotting*, *Won*, *Lost*.
  Companies: *All*, *Dream 100*, *Integrators*, *With open deals*.
  People: *All*, *Decision makers*, *No company*.

### 4.3 Filters

The Linear and Attio pattern: filters are chips in a row, each chip is
`field · operator · value` and each part is clickable on its own.

- `+ Filter` (or `F`) opens a field list with search; picking a field opens
  the value picker straight away with the most common operator preselected
  ("is" for selects, "contains" for text, "between" for dates), so the common
  filter takes two clicks.
- Operators by type: text (contains, does not contain, is, is empty, is not
  empty); number and money (=, ≠, >, ≥, <, ≤, between, empty); date (is,
  before, after, between, relative: today, this week, last 30 days, next
  month, overdue, empty); select (is any of, is none of, empty); relation
  (is any of, has any, has none); checkbox.
- Multiple chips combine with AND; an "Advanced" switch turns the row into a
  grouped AND/OR builder for the rare case. Advanced is a second level, so
  the common case never shows the tree.
- A filter on a relation can reach into the related record ("Company ·
  Segment · is Dream 100"), shown as a two-part field name.
- Text search in the view bar (`⌘F` while the list has focus) filters rows by
  any text column, highlighted.

### 4.4 Sorting and grouping

- Clicking a header sorts ascending, again descending, a third time clears.
  `Shift`-click adds a secondary sort. The Sort menu lists all sorts and
  allows dragging them into order.
- Group by any select, owner, stage, pipeline, date bucket (week, month,
  quarter) or relation. Groups are collapsible sections with their own count
  and sums in the header.

### 4.5 Inline edit

- Click on a cell (or `E`, or `↵` on a focused cell) opens its editor in place:
  text becomes an input, select opens the option list under the cell with
  type-to-filter, date opens the date picker with natural input ("next fri",
  "+2w", "15.01"), relation opens a record search with "Create …" at the end.
- `↵` saves and moves down (spreadsheet behaviour), `Tab` saves and moves
  right, `Esc` cancels. Clicking outside saves.
- A save shows nothing except the new value. A failed save puts the old value
  back, outlines the cell in `--danger` and shows a toast with the reason and
  "Retry".
- Read-only cells (derived values: weighted amount, days in stage) show a
  `not-allowed` cursor and a tooltip explaining where the value comes from.
- Cells are navigable with arrow keys once one is focused, like a
  spreadsheet; `Space` on a row opens the peek panel.
- Copy and paste: `⌘C` on selected cells copies TSV; `⌘V` into a column
  pastes values down (validated per type, with a single undo).

### 4.6 Columns

- `Fields ▾` lists all fields with checkboxes and drag handles; the list is
  searchable. Hidden fields are below a divider.
- Dragging a header reorders columns; dragging its right edge resizes;
  double-click on the edge fits the content.
- The header menu: sort, filter by this field, calculate, hide, freeze up to
  here, edit field (admins), insert field left or right (creates a custom
  field, section 6.5).

### 4.7 Bulk actions

Selecting rows (checkbox, `X`, `Shift`-click, drag over the checkboxes)
replaces the view bar with a floating action bar at the bottom centre:

```
            ┌──────────────────────────────────────────────────────────────────┐
            │ 3 selected  ×   Edit field ▾  Move stage ▾  Owner ▾  Add to sequence  Task  ⋯ │
            └──────────────────────────────────────────────────────────────────┘
```

Actions: edit any field (one value for all), move stage, change owner, add to
sequence or campaign audience, create a task for each, export CSV, merge (two
companies or two people: a side-by-side dialog choosing the surviving value
per field), archive. Every bulk action finishes with a toast "3 deals moved to
Demo · Undo". `⌘A` selects all rows that match the filter (not only the
visible ones), and the bar says "All 216 matching deals selected".

### 4.8 States

- Loading: the table header and eight skeleton rows with grey bars of varied
  width; never a spinner over an empty area.
- Empty view (no records at all): the object icon, one sentence and one
  button ("No deals yet. Import them from Pipedrive or create the first one."
  [Import] [New deal]).
- Empty result (filters exclude everything): "No deals match these filters."
  with [Clear filters], and the filter chips stay visible.
- Large lists: rows are virtualized (section 15.3) above 200 rows.

### 4.9 Anti-patterns

- Saving view changes automatically into a shared view: one person's
  filter breaks the team's view. We mark the view as changed and ask to save.
- A full edit form to change one value (classic Salesforce, Pipedrive's
  detail edit mode): we edit cells in place.
- Filter builders that always show the AND/OR tree (Salesforce list view
  filters): the simple case becomes slow.

### Sources

- Linear display options and custom views: https://linear.app/docs/display-options, https://linear.app/docs/custom-views
- Twenty views with filters, sorting, visibility and grouping per view: https://docs.twenty.com/user-guide/views-pipelines/capabilities/kanban-views.md
- Notion property visibility and calculations: https://www.notion.com/help/database-properties
- Close Smart Views and bulk actions: https://help.close.com/docs/keyboard-shortcuts
- Affinity sheet view of lists: https://www.affinity.co/comparison/affinity-vs-copper

---

## 5. Pipeline board

### 5.1 Layout

```
 Pipeline: [Dream 100 ▾]   Board · All open · +          [Filter] [Owner: all ▾]   Weighted ◉ Total ○
┌─────────────────────┬─────────────────────┬─────────────────────┬─────────────────────┬───────┐
│ Qualified       ⋯   │ Demo            ⋯   │ Proposal        ⋯   │ Negotiation     ⋯   │ Won / │
│ 6 · €42k · w €8k    │ 4 · €58k · w €23k   │ 2 · €84k · w €50k   │ 1 · €30k · w €24k   │ Lost  │
│ ▬▬▬▬▬▬░░░░ 20%      │ ▬▬▬▬▬▬▬▬░░ 40%      │                     │                     │ drop  │
├─────────────────────┼─────────────────────┼─────────────────────┼─────────────────────┤ zones │
│┌───────────────────┐│┌───────────────────┐│                     │                     │       │
││Acme — PoC         │││Northwind support ⚠││                     │                     │       │
││▣ Acme GmbH        │││▣ Northwind        ││                     │                     │       │
││€24 000 · 15 Jan   │││$60 000 · 2 Dec    ││                     │                     │       │
││☐ Call CTO · today │││⚠ 21 d in stage    ││                     │                     │       │
││AS  TT        ●●○  │││No next step       ││                     │                     │       │
│└───────────────────┘│└───────────────────┘│                     │                     │       │
│ + Add deal          │ + Add deal          │                     │                     │       │
└─────────────────────┴─────────────────────┴─────────────────────┴─────────────────────┴───────┘
```

- **Pipeline switcher** at the left of the view bar (a select with search; the
  14 pipelines are many) and `⌘⇧P` to switch.
- **Column header**: stage name, a menu (rename, probability, rotting days,
  collapse, sort cards by), then a stats line: count, total amount in the
  report currency, weighted amount; a thin bar shows the stage's probability.
  The toggle in the view bar chooses which total is shown large. Pipedrive
  shows deal count and value per stage; Twenty lets a column aggregate any
  field; we show both totals because the forecast needs weighted values.
- **Terminal stages** (`won`, `lost`) are not columns. While a card is
  dragged, two drop zones appear at the right edge, "Won" and "Lost"
  (Pipedrive shows them at the bottom of the screen; on wide screens the
  right edge is closer to the drag path). Dropping on Lost opens the lost
  reason popover (managed list plus a note); dropping on Won asks for the
  final amount if empty.
- **Columns collapse** to a 40 px vertical strip with the name and count
  rotated, for stages the user does not work in.

### 5.2 Card

The card is 256 px wide and shows, in order:

1. title (two lines max, then ellipsis);
2. company chip;
3. amount and expected close (close in `--danger` when past);
4. the next open task with its due date, or "No next step" in `--warning`
   (the most useful line on the card: Pipedrive shows a grey or red activity
   icon for this; we show the task text, which says what to do);
5. avatars of the people on the deal (up to three, then `+2`) and the owner;
6. markers on the right of the title: rotting `⚠` with "21 days in Demo" in
   the tooltip, stars for the deal's priority if set.

The fields shown on cards are chosen per view (`Fields ▾`), like Twenty's
kanban field visibility; a *compact* toggle reduces the card to title,
company and amount.

**Rotting**: a deal whose `days_in_stage` exceeds the stage's `rotting_days`
gets a 3 px `--warning` left border and the marker; above twice the limit the
border turns `--danger`. Pipedrive colors the whole card red, which turns a
busy board into a red wall and hides the difference between "a bit late" and
"forgotten". Pipedrive also ignores future activities when rotting; we keep
that rule (crm.md counts days in stage) but show the planned next step on the
card, so the user sees that the deal is late but planned.

### 5.3 Drag and drop

Built on pointer events (section 15.2):

- Pressing on a card and moving 4 px starts the drag; a plain click opens the
  peek panel. Touch: long press of 250 ms.
- The card lifts (floating shadow, 2° rotation), a placeholder of the same
  height stays in the origin, and a 2 px `--accent` line shows the insertion
  point in the target column; the target column's background turns
  `--accent-soft`.
- Near the left or right edge of the board it auto-scrolls horizontally, near
  the top or bottom of a column vertically, with speed proportional to the
  distance into the 48 px edge zone.
- `Esc` during the drag cancels and the card flies back (160 ms).
- On drop the column totals update at once; the server call follows. If the
  stage requires fields (crm.md: a stage may require an amount or expected
  close), a popover anchored to the dropped card asks for them; cancelling it
  moves the card back.
- Keyboard drag: `Space` on a focused card picks it up, arrows move it between
  columns and positions, `Space` drops, `Esc` cancels; a live region announces
  "Acme — PoC, moved to Demo, position 2 of 5".
- Moving several selected cards at once is allowed (they stack under the
  pointer with a count badge).

### 5.4 Quick add

`+ Add deal` at the bottom of a column (or `C` then `D` with a column
focused) opens an inline card editor in that column: title, company (search
or create), amount. `↵` creates and opens a fresh inline editor below for the
next deal; `⌘↵` creates and opens the full deal in the panel. Pipedrive opens
a large modal for the same action.

### 5.5 Board header summary and filters

The view bar shows the pipeline totals: open deals, total and weighted
amount. Filters apply to the board the same way as to the table (it is the
same view with `layout: board`). Group rows (swimlanes) by owner or by deal
type are available in `Group` (Linear's swimlanes).

### 5.6 States

- Empty pipeline: columns render with their headers; the first column holds
  the quick-add editor already open.
- Empty column: a dashed outline area "Drop deals here" visible only while
  dragging.
- A failed move: the card returns to its origin with a shake of 2 px (none
  under reduced motion) and a toast with the reason.

### 5.7 Anti-patterns

- Whole-card red for rotting (Pipedrive): no gradation and visual noise.
- Totals that show only the raw sum: the forecast needs the weighted sum
  next to it, on the column itself.
- Modal on quick add (Pipedrive, HubSpot).
- A drag that also opens the card on mouse up (several open-source kanbans):
  the 4 px threshold separates them.

### Sources

- Pipedrive rotting feature: https://support.pipedrive.com/en/article/the-rotting-feature
- Pipedrive stage statistics (third-party description): https://zeeg.me/en/blog/post/pipedrive-pipeline
- Twenty kanban fields, compact view and column totals: https://docs.twenty.com/user-guide/views-pipelines/capabilities/kanban-views.md
- Linear board layout and swimlanes: https://linear.app/docs/board-layout, https://linear.app/changelog/2024-04-03-swimlanes

---

## 6. Record page: deal, company, person

One layout for the three objects, used full-page and (narrowed to one column)
in the peek panel.

### 6.1 Layout (full page)

```
┌──────────────────────────────────────────────────────────────────────────────────────┐
│ ‹ Deals   Acme — Cozystack PoC                          ★  ⋯   [Won] [Lost]  [✉ Write]│
│           ▣ Acme GmbH · €24 000 · owner TT · created 3 Nov                           │
│  ●───────●───────◉───────○───────○        Qualified › Demo › Proposal › Negot. › Won  │
│  Demo for 12 days · next: Call CTO today 15:00                                        │
├───────────────────────────┬──────────────────────────────────────────────────────────┤
│ KEY FACTS                 │ Activity · Mail 3 · Tasks 2 · Notes 5 · Files 4           │
│ Amount      €24 000       │ ┌──────────────────────────────────────────────────────┐ │
│ Close       15 Jan 2027   │ │ [Note] [Task] [Mail] [Call] [Meeting]                 │ │
│ Probability 40% (stage)   │ │ Write a note… (Markdown, @ to mention)                │ │
│ Next step   Call CTO      │ └──────────────────────────────────────────────────────┘ │
│                           │ UPCOMING                                                  │
│ ▾ DEAL                    │ ☐ Call CTO about the PoC scope        today 15:00  TT     │
│ ⋮⋮ Type      New business │ ────────────────────────────────────────────────────────  │
│ ⋮⋮ Source    Dream 100    │ TODAY                                                      │
│ ⋮⋮ Partner   —            │ ✉ Re: PoC scope — Anna Schmidt                    10:42   │
│ ▾ BILLING                 │   "Thanks, we can start on Monday if…"   [Reply]           │
│ ⋮⋮ Billing   Annual       │ 3 DEC                                                      │
│ ⋮⋮ Term      12 months    │ ⇄ Stage changed Qualified → Demo                  by TT   │
│ ▸ FORMS (6 fields)        │ ☎ Call with Anna, 25 min: agreed on a demo …              │
│ + Add field               │ ✎ Note: Their cluster runs on…                    pinned   │
│                           │                                                            │
│ PEOPLE (3)           +    │                                                            │
│ AS Anna Schmidt CTO ★     │                                                            │
│ MB Max Bauer  Eng. lead   │                                                            │
│ COMPANY                   │                                                            │
│ ▣ Acme GmbH · Dream 100   │                                                            │
│ OTHER DEALS (1)           │                                                            │
└───────────────────────────┴──────────────────────────────────────────────────────────┘
```

**Header.** Back link to the list the user came from (with its view), the
record name (editable in place by click), the star (favorite), the more menu,
the object's primary actions (deal: Won, Lost; company and person: Create
deal) and the main communication action (Write). Below the name, a line of
key facts as links: company, amount, owner, age. Attio's 2026 redesign moved
the headline and primary actions to the top left beside the name for the
same reason: the first glance answers "what is this and what can I do".

**Stage path (deals).** Salesforce's Path: a horizontal stepper of the
pipeline's stages; the current stage is filled, past ones are done. Clicking
a stage moves the deal (with the same required-fields popover as on the
board). Under the path: "Demo for 12 days" (in `--warning` when rotting) and
the next step with its time. Salesforce also shows "key fields and guidance
for success" per stage; we take the key fields part: each stage may list up to
five fields that appear in *Key facts* while the deal is in that stage, so the
fields that matter now are on top.

**Left column (360 px, resizable): fields.** Attio moved its detail panel to
the left in 2026 so attributes are the first thing users see; we do the same.
It contains:

1. *Key facts*: up to six fields chosen per object (and per stage for deals),
   always expanded.
2. *Sections* from the layout (`crm/layouts.yaml`): collapsible, each field a
   row `label · value`.
3. *Related records*: for a deal: people (primary marked with a star, roles
   as chips), company, other deals of the company; for a company: people
   grouped by role (the buying committee), deals (open first, with stage and
   amount), partners; for a person: company (and past companies, alumni),
   deals, sequences they are in.
4. `+ Add field` at the end of the fields.

**Right column: tabs.** Activity (all), Mail, Tasks, Notes, Files, plus
object-specific tabs: company: People (table), Deals (table), Signals,
Touches; person: Sequences, Touches. Tab counts are shown. `1`–`6` switch.

**Peek panel version.** One column: header (name, path condensed to the
current stage chip with a menu), key facts, then the tabs; field sections
move into a "Fields" tab.

### 6.2 Field rows

```
  Type          New business  ▾          ← hover: background --bg-hover, ⋮⋮ appears at the left
⋮⋮ Source       Dream 100                 ← drag handle visible on hover/focus
  Competitors   + Add                     ← empty value shows a faint "+ Add" (or "—" when read-only)
```

- Label 120 px wide (truncated with tooltip), value fills the rest. The whole
  row is the click target for editing.
- Editors are the same as in table cells (section 4.5). Multiline text grows
  in place and saves on blur or `⌘↵`.
- Empty fields: a section has "Hide empty fields" in its menu (Notion's "Hide
  when empty"); hidden empties are reachable through "Show 4 empty".
- A field's `help` shows as a tooltip on the label.
- Changes write immediately; the timeline logs them as "Amount changed from
  — to €24 000" (grouped when several fields change within a minute).

### 6.3 Reordering fields and sections

There is no separate layout editor mode. The layout is edited on the card
itself, as crm.md asks:

- Hovering a field row reveals a `⋮⋮` handle at its left; dragging it moves
  the field within and between sections. An `--accent` 2 px line shows the
  insertion point; sections expand while hovered during a drag (after 400 ms).
- Section headers have their own handle to reorder sections, and a menu:
  rename (also by double-click on the title), collapse by default, hide empty
  fields, delete section (its fields move to the section above).
- `+ Add section` appears between sections on hover of the gap.
- Field row menu (`⋯` on hover): hide from layout, move to section…, edit
  field (admins), copy value.
- The layout is shared by everyone (one layout per object in `layouts.yaml`),
  so a change shows a toast: "Layout updated for everyone · Undo". Only
  editors and admins can change it; viewers see no handles.
- Keyboard: focus a row, `⌥↑`/`⌥↓` moves it, `⌥⇧↑`/`⌥⇧↓` moves it to the
  previous or next section.

Attio requires an explicit "Save changes" at the bottom of its record page
configuration; Twenty sends the user into a layout customization mode
through the command menu. Both separate "using" from "arranging"; for a team
of a few people, arranging where you use is faster, and the undo toast makes
it safe.

### 6.4 Attribute search

A search icon at the top of the field column (`⌘⇧F` on the record) filters
the field list by label and value, and lists hidden fields too, with "Show in
layout". Attio added the same search over all attributes in 2026; with 70
deal fields imported from Pipedrive forms, scrolling is not an option.

### 6.5 Add-field flow

`+ Add field` (at the end of a section, in the column header menu of a table,
or the command "Add field to deals"):

```
┌─────────────────────────────────────────┐
│ New field on Deal                        │
│ Name   [Contract signed by        ]      │
│ Type   [Aa Text ▾]                       │  ← list with icons: Text, Long text, Number, Money,
│                                          │    Percent, Date, Select, Multi-select, Checkbox,
│ ── when Select ──                        │    URL, Email, Phone, Company, Person
│ Options  ● Legal   ● CFO   + Add option  │  ← colour dot from the 8 hues, drag to reorder,
│          (paste lines to add many)       │    paste of several lines creates several options
│ Section  [Deal ▾]                        │
│ Help text (optional) [               ]   │
│ ☐ Required when moving to [stage ▾]      │
│                       [Cancel] [Create]  │
└─────────────────────────────────────────┘
```

- A popover anchored to the button, not a full dialog; `↵` in the name field
  with the default type (Text) creates at once, so the fastest path is "type
  the name, press Enter", as in Notion.
- The type list is filterable by typing; each type has an icon used later in
  column headers and field rows.
- The new field appears in the chosen section at the position of the button,
  and its editor opens on the current record, so the user fills the first
  value straight away.
- Changing the type later (field menu → Edit field) shows how many values
  will convert and how many cannot ("12 values will become numbers, 3 will be
  cleared"), and requires confirmation; Notion converts without saying what
  is lost.
- Archiving a field hides it everywhere and keeps the values; restore from
  Settings → Fields.

### 6.6 Related records

- People on a deal: each with avatar, name, title, role chips (decision
  maker, champion, technical, finance, user), the primary contact star and a
  hover card (email, phone, LinkedIn, last touch). `+` opens a search across
  the company's people first, then everyone, then "Create person".
- Company people grouped by role in a mini org view: a compact list grouped by
  role with warmth dots (from the outreach model), so the buying committee
  coverage is visible (Affinity shows relationship strength per contact;
  we reuse our warmth and attention marks from `components.tsx`).
- Deals on a company: mini table with stage chip, amount, close; won and lost
  under a collapsed "Closed (3)".

### 6.7 States

- Loading a record: header skeleton and field skeletons, the timeline loads
  separately (it is the heaviest) with its own skeleton.
- Not found or archived: "This deal was archived on 3 Dec by TT." with
  [Restore] and a link to the history.
- No permission to edit: values render as text, no hover affordances, and a
  lock icon with "View only" in the header.

### 6.8 Anti-patterns

- Two separate places for the same field (HubSpot's "About" card plus the
  full properties page): one field list, searchable.
- Layout editing hidden in admin settings (HubSpot record customization,
  Salesforce Lightning App Builder): we edit on the card.
- Edit modes with Save and Cancel per block of fields (Pipedrive's detail
  sidebar sections, classic Salesforce edit pages): each field saves on its
  own.
- Hundreds of empty fields rendered (Pipedrive with 70 form fields): empty
  fields collapse per section.

### Sources

- Attio record page redesign (detail panel left, resizable sections, attribute search): https://attio.com/changelog/2026/record-page-redesign
- Attio record page configuration (sections, Save changes): https://attio.com/help/reference/managing-your-data/records/configure-record-pages
- Salesforce Path with key fields and guidance: https://trailhead.salesforce.com/content/learn/modules/sales_admin_optimize_salesforce_for_selling/sales_admin_optimize_for_selling_unit_1
- Twenty record page layout via command menu: https://docs.twenty.com/user-guide/layout/overview
- Notion property menu and "Hide when empty": https://www.notion.com/help/database-properties
- HubSpot default record layout: https://knowledge.hubspot.com/records/understand-the-default-record-layout
- Affinity relationship strength: https://www.affinity.co/comparison/affinity-vs-copper

---

## 7. Activity timeline, composer and mail

### 7.1 Composer

A tabbed composer sits on top of the timeline: Note, Task, Mail, Call,
Meeting. HubSpot and Pipedrive put these as tabs above the history; it is
the right place, because the user writes while looking at what happened.

- **Note**: a Markdown textarea that grows to 40% of the viewport; `@`
  mentions a user (they get a bell item), `#` links a record, `/` inserts a
  checklist, heading or a template. Toolbar of five buttons (bold, italic,
  list, link, attach) shown on focus only. `⌘↵` saves. Drafts survive a
  reload (stored per record in `localStorage`).
- **Task**: one line for the subject with natural-language parsing ("call
  Anna tomorrow 3pm" fills kind, due, time and person; the parsed parts are
  highlighted as chips the user can remove), then due date, time, owner,
  reminder (default "morning of the due day"), linked people. `↵` creates.
- **Mail**: section 7.4.
- **Call** and **Meeting**: log a done activity: when (default now), duration,
  outcome (connected, no answer, left voicemail, meeting held, no-show),
  people, note. "Create follow-up task" checkbox opens the task fields below.
- The composer collapses to a single line "Write a note…" when not in use.

### 7.2 Timeline

```
 Filter: [All ▾]  Notes · Mail · Calls · Tasks · Changes · Touches        ⌕
 UPCOMING
 ☐ Call CTO about the PoC scope                         today 15:00 · TT   ⋯
 PINNED
 ✎ Their cluster runs on Talos, 3 sites…               Note · 2 Dec · TT   📌
 TODAY
 ✉ Re: PoC scope                                       10:42 · 3 messages
   Anna Schmidt: "Thanks, we can start on Monday if the…"      [Reply] [Open]
 3 DEC
 ⇄ Stage changed Qualified → Demo                       by TT · 14:02
 ☎ Call with Anna Schmidt · 25 min · connected          by TT · 11:30
   Agreed on a demo next week; she will bring the platform team.
 ⊕ Max Bauer added to the deal                          by TT
 ◌ 4 field changes                                       ▸ expand
```

- Grouped by day with sticky day headers; *Upcoming* (open tasks, scheduled
  sends, sequence steps due) and *Pinned* on top.
- One icon and one line per item, details on expand. Mail shows the last
  message's sender and a one-line excerpt; calls show the outcome and the
  note's first lines.
- System events (field changes, sequence steps, automations) are collapsed
  into one line per burst ("4 field changes") by default. Attio's 2026
  redesign collapses automation events by default for the same reason: they
  drown human activity.
- On a company the timeline aggregates everything from its people and deals,
  each item tagged with the person or deal (a chip), with a filter by
  person. This is the account-based view; on a person or deal the timeline
  shows only their own items.
- Filter chips by type and a search box over the timeline text.
- Every item has a hover menu: edit (own notes and logged activities), pin,
  copy link, delete (with undo).
- Infinite scroll with a 50-item page, loaded as the user approaches the end.

### 7.3 Mail threads in the record

The Mail tab lists threads like an inbox (participants, subject, excerpt,
date, unread dot, attachment icon). Opening a thread shows it in the right
column, replacing the list (back arrow to return), as a conversation:

```
 ‹ Threads   Re: PoC scope                                   Linked: Acme — PoC ▾  ⋯
 ──────────────────────────────────────────────────────────────────────────────
 ▸ Timur Tukaev → Anna Schmidt            2 Dec      "Hi Anna, following our…"   (collapsed)
 ▾ Anna Schmidt → Timur Tukaev            today 10:42
   Thanks, we can start on Monday if the cluster…
   ▸ quoted text
   📎 requirements.pdf (240 KB)
 ──────────────────────────────────────────────────────────────────────────────
 [Reply] [Reply all] [Forward]
```

- Older messages are collapsed to one line, the last two are expanded (the
  Gmail convention, which every user already knows).
- Quoted history is folded behind "▸ quoted text".
- The message body renders in a sandboxed iframe (`sandbox` without
  scripts, CSP blocking remote images until "Show images" is clicked), on a
  white sheet in both themes, with the iframe height fitted to the content.
- "Linked:" shows which deal the thread belongs to; changing it re-links the
  thread (crm.md: the single open deal by default, or the user's choice).
- A thread can be marked "Not related" to unlink it from the record.

### 7.4 Mail composer

Opens inline in the record (not a floating window) when replying, and as a
docked panel at the bottom right (520 × 560 px, can be maximised) when
writing new mail from a list or the palette, so the user can keep browsing,
like Gmail.

```
┌──────────────────────────────────────────────────────────────┐
│ New message                                        ‒  ⤢  ×    │
│ From  [timur@aenix.io ▾]                                      │
│ To    [Anna Schmidt ×] [Max Bauer ×]                    Cc Bcc │
│ Subj  [PoC scope and next steps                         ]     │
│ ──────────────────────────────────────────────────────────── │
│ Hi {first_name},                                              │
│ …                                                             │
│ ──────────────────────────────────────────────────────────── │
│ [Template ▾] [✦ Ask Claude] [📎]   Send later ▾  [Send ⌘↵]    │
└──────────────────────────────────────────────────────────────┘
```

- *From* lists only the current user's connected mailboxes; if none is
  connected the composer shows "Connect your Google mailbox to send from
  aemarket." with [Connect] in place of the From field.
- *To* suggests the record's people first; unknown addresses become chips
  with a dashed border and "Add as person" in their menu.
- Placeholders (`{first_name}`, `{company}`) render as chips in the text and
  are filled per recipient; a recipient with a missing value is flagged
  before sending ("Max Bauer has no first name").
- **Ask Claude** opens a small panel above the text: a one-line instruction
  ("short follow-up after yesterday's call, offer two slots") and [Draft]. The
  draft streams into the editor as a suggestion with a light `--accent-soft`
  background and [Keep] [Try again] [Discard]; nothing is sent without the
  user pressing Send. The instruction field remembers the last five prompts.
- *Send later* offers tomorrow 9:00, Monday 9:00, a custom time, and "when
  they are likely to read" (the person's time zone, 9:00).
- After send: an undo toast for 10 seconds ("Message sent · Undo") during which
  the server holds the message; then it goes through the Gmail API. This is
  Gmail's own undo send, and our users expect it.

### 7.5 Anti-patterns

- Mail opened in a separate module away from the record (Pipedrive Mail tab,
  Salesforce Inbox): the context is lost. Mail lives in the record.
- Automation noise in the timeline (HubSpot's property-change entries one per
  line): collapsed.
- A composer that is a modal blocking the record (Pipedrive's email
  composer): inline or docked.
- AI that sends or inserts without review (several outreach tools'
  "auto-personalize and send"): Claude drafts, the person sends.

### Sources

- Attio record page: activity section, comments sidebar, collapsed automation events: https://attio.com/changelog/2026/record-page-redesign
- Copper as Gmail-native CRM (mail as the centre of the record): https://chromewebstore.google.com/detail/copper-crm-for-gmail-and/hpfmedbkgaakgagknibnonpkimkibkla
- Close inbox and next-lead navigation: https://help.close.com/docs/inbox
- HubSpot reviews about clicks and clutter: https://www.capterra.com/p/152373/HubSpot-CRM/reviews/

---

## 8. Tasks and reminders inbox

The *Tasks* screen (`G I`) is the daily inbox of everything the user has to
do: CRM tasks and reminders, deal next steps, manual sequence steps (LinkedIn
touches, calls) and replies that need an answer. The existing *Today*
(Actions) screen keeps the outreach groups and gains the CRM groups
(crm.md: "Deals: next steps due", "Deals going stale").

### 8.1 Layout

```
 Tasks                                    [Mine ▾]  [All types ▾]        [+ Task]
 ┌─ Overdue · 3 ─────────────────────────────────────────────────────────────────┐
 │ ☐ ☎ Call Anna Schmidt about PoC      ▣ Acme · $ Acme PoC     2 days ago   ⋯  │
 │ ☐ in Comment on Max Bauer's post     ▣ Northwind · seq. Dream100 · step 2    │
 └───────────────────────────────────────────────────────────────────────────────┘
 ┌─ Today · 5 ───────────────────────────────────────────────────────────────────┐
 │ ☐ ✉ Reply: "Re: pricing" from Lee     ▣ Globex                  10:42        │
 │ ☐ ✓ Send proposal                     $ Northwind support        15:00        │
 └───────────────────────────────────────────────────────────────────────────────┘
 ▸ Tomorrow · 4     ▸ This week · 9     ▸ Later · 12     ▸ No date · 2     ▸ Done today · 6
```

- Two panes on wide screens: the list on the left (560 px), the selected
  task's record on the right (the peek panel, opened with the record and the
  task highlighted in Upcoming). This is Close's inbox pattern: work through
  the queue without leaving it; "Done" moves the focus to the next task.
- Groups by due bucket; the `Group` menu also offers by record, by type, by
  sequence.
- Each row: checkbox, type icon, subject, record chips, due (relative; red
  when overdue), owner avatar when the filter is not "Mine".
- LinkedIn sequence steps show the prepared text and two buttons inline:
  [Open profile] (opens LinkedIn in a new tab) and [Done, log touch]. This
  is Apollo's manual LinkedIn task, with Apollo's "Manually complete", minus
  its auto-execution: our LinkedIn steps stay manual by decision.

### 8.2 Interactions

- `D` or `Space`: done. The row strikes through, stays for 1.5 s, then
  collapses into "Done today"; an undo toast appears.
- `H` snooze menu: Later today (+3 h), Tomorrow 9:00, Monday 9:00, Next week,
  In a month, Pick date… Each option shows the resulting date and time. The
  snoozed task disappears from the current bucket with a toast "Snoozed to
  Mon 9:00 · Undo". Snoozing moves `remind_at`, not `due`, unless the user
  picks "Move the due date too" in the menu (a deal's expected work date and
  the reminder are different things, and Gmail's snooze trains users to
  expect the reminder to move).
- `R` reschedule: date picker with natural input.
- Selecting several rows allows done, snooze and reassign in bulk.
- Creating: `+ Task` or `C` then `T` opens the inline task line at the top of
  Today with natural-language parsing (section 7.1).

### 8.3 Reminders

- When a reminder comes due, the bell badge increments and a toast appears at
  the bottom right if the app is open: "Call Anna Schmidt · Acme — PoC"
  [Done] [Snooze ▾] [Open]. Toasts for reminders stay until acted on, up to
  three stacked; more collapse into "+4 more reminders".
- With browser notifications allowed (asked once, from the bell's menu, never
  on first load), the same reminder appears as a system notification.
- Mail reminders (crm.md) link back to the task with one-click done and
  snooze links that work without sign-in through a signed token.

### 8.4 States

- Inbox zero: "Nothing due. The next task is tomorrow at 9:00: Send proposal
  to Northwind." The next task is a link. No illustrations, no
  congratulations copy.
- Error loading: the list area shows the error sentence and [Retry]; the
  groups that loaded stay.

### 8.5 Anti-patterns

- Activities scattered over a calendar and a list with different filters
  (Pipedrive Activities): one inbox with buckets.
- LinkedIn steps that block the whole sequence with no visible queue (Apollo
  holds the contact at the step until the task is completed or skipped; that
  is right, but the queue must be where the user works daily, not in a
  separate Tasks area per tool).
- Snooze options without the resulting time ("Later"): we always show the
  date.

### Sources

- Close inbox and next-lead flow: https://help.close.com/docs/inbox
- Apollo LinkedIn tasks, manual completion and blocking: https://knowledge.apollo.io/hc/en-us/articles/5646233248269-Add-and-Complete-LinkedIn-Tasks-in-a-Sequence
- Apollo tasks overview: https://knowledge.apollo.io/hc/en-us/articles/28705458602125-Tasks-Overview
- Outreach LinkedIn tasks: https://support.outreach.io/hc/en-us/articles/360008328033-How-To-Manage-Outreach-LinkedIn-Tasks

---

## 9. Form builder, submissions and CFP review

### 9.1 Forms list

A table of forms: name, language, status (Active, Draft, Closed), submissions
this week with a 12-week sparkline, conversion to deals, last submission.
Language variants of the same form (EN and DE of the aenix.io forms) are
grouped under one row with chips per language.

### 9.2 Builder layout

```
┌─────────────────────────────────────────────────────────────────────────────────────┐
│ ‹ Forms   Discovery call (EN) ▾      Build · Logic · Settings · Share · Submissions 42 │
│                                                  ● Saved      [Preview ↗]  [Publish] │
├───────────────┬─────────────────────────────────────────────┬───────────────────────┤
│ FIELDS        │                                             │ FIELD: Work email      │
│ ⌕ search      │   Book a discovery call                     │ Label  [Work email   ] │
│ Contact       │   ───────────────────────────               │ Type   Email ▾         │
│  Aa Name      │   Name *                                    │ Placeholder [        ] │
│  @  Email     │   [                           ]             │ Help   [             ] │
│  ☏  Phone     │   Work email *          ◀ selected          │ ☑ Required             │
│  in LinkedIn  │   [                           ]             │ Maps to                │
│ Company       │   Company                                   │ [person.email     ▾]   │
│  ▣ Company    │   [                           ]             │ Validation             │
│  ⌂ Website    │   ┌ + ───────────────────────┐              │ ☐ Block free domains   │
│ Choice        │   │ Type / to add a field     │              │ Logic                  │
│  ◉ Single     │   └───────────────────────────┘              │ Shown when: always     │
│  ☑ Multiple   │   [ I agree to the privacy policy ]         │ [+ Add condition]      │
│ Text          │   [        Book a call        ]             │                        │
│  ¶ Long text  │                                             │                        │
│ Special       │          Desktop ◉  Phone ○  Dark ○         │                        │
│  ✓ Consent    │                                             │                        │
│  ◌ Hidden     │                                             │                        │
│  ⇢ Page break │                                             │                        │
└───────────────┴─────────────────────────────────────────────┴───────────────────────┘
```

- **The canvas is the live form**, rendered by the same code that renders the
  public form (`/f/{slug}.js`), with the site's CSS variables. What you see is
  what is published. Tally's document-like builder (type on the canvas, `/`
  to insert) is the fastest way to build a form; we combine it with a
  palette on the left for discoverability and a property panel on the right
  for the mapping, which Tally does not have and our CRM needs.
- Insert a field: drag from the palette, click a palette item (appends after
  the selected field), or type `/` on the canvas ("/email", "/consent").
- Edit labels and help in place on the canvas; other settings in the right
  panel.
- Reorder by dragging fields on the canvas (handle on hover) or `⌥↑`/`⌥↓`.
- `⌘D` duplicates, `Delete` removes (with undo).
- **Maps to** is the CRM-specific part: a select of person, company and deal
  fields, including custom ones, with "Create a new deal field…" at the
  end. The palette's *Contact* and *Company* groups come pre-mapped. A field
  without a mapping shows a small "kept on submission only" label in the
  panel, so the choice is visible.
- *Phone*, *Desktop*, *Dark* toggles resize the canvas to 375 px, full width
  and the site's dark scheme.
- Autosave every change (indicator "● Saved" / "Saving…"); *Publish* makes
  the current version live, and the page shows "Unpublished changes" until
  then. Live forms are never changed by an accidental edit.

### 9.3 Logic

Two ways to the same rules, as in Typeform:

- *Per field* in the right panel: "Shown when … [field] [is] [value]" with
  AND/OR groups (Fillout's condition groups). Hidden fields show on the
  canvas with a dashed outline and an eye-off icon, so the author sees they
  are conditional.
- *Logic tab*: the list of all rules in reading order, each as a sentence
  ("Show *Company size* when *Role* is *Engineering lead*"), editable in
  place, plus page jumps for multi-page forms ("After page 1, go to page 3
  when *Interest* is *Training*") and endings (different thank-you messages
  or redirects). Typeform's visual logic map exists for this, but its own
  community advises editing through the branching list because it is faster;
  our forms are short, so the list is enough.
- Actions available: show or hide a field, require a field, jump to a page,
  choose the ending, set a hidden field's value (for routing: "pipeline =
  Training"). Tally's set (show/hide, require, jump, calculate, redirect) is
  the reference.

### 9.4 Settings tab

Target (lead or deal, pipeline and stage, deal title template with
placeholder chips, owner, source), notifications (users to notify), the
thank-you message or redirect URL, allowed origins, spam protection (honeypot
and minimum fill time always on; Turnstile key optional), close date and
"closed" message (for the CFP), language.

### 9.5 Share tab (embed)

```
 Link        https://aemarket.aenix.io/f/discovery-en              [Copy]
 Embed       <div data-aemarket-form="discovery-en"></div>
             <script src="https://aemarket.aenix.io/f/discovery-en.js" async></script>   [Copy]
 Styling     --af-accent  --af-font  --af-radius  --af-bg   (table with defaults)    [Copy CSS]
 Hidden fields via URL  ?utm_source=…&ref=…  are captured automatically
 Status      ● Seen on aenix.io/contact 12 min ago
```

- Each snippet in a monospace block with a Copy button that turns into
  "Copied ✓" for 1.5 s.
- *Status* lists the origins where the script loaded recently, so the author
  knows the embed works.

### 9.6 Submissions table

The `RecordTable` with one column per field plus: submitted at, status (New,
Processed, Spam), created records (person, company, deal chips), source page,
UTM. Bulk: mark processed, mark spam (adds to the spam training), create
deals for selected, export CSV. Opening a submission peeks it: the answers in
form order, what was created, and a "Re-run processing" action for failed
ones.

### 9.7 CFP review

The AenixCon CFP is a form with a review flow on its submissions. Three
screens: *Setup*, *Review* (for reviewers) and *Results* (for the program
committee chair).

**Setup** (in Settings of a CFP form): reviewers (users), the scoring scale
(1–5 stars by default; optional criteria such as relevance, novelty,
speaker; Sessionize allows multi-criteria stars and warns that it slows
reviewing, so it is off by default), *blind review* (on by default: speaker
name, company, photo, email and links are hidden from reviewers and replaced
by "Speaker 17"; Sessionize's anonymous mode does the same per reviewer),
*reviewers see others' scores* (off until the reviewer has scored, as in
pretalx's review phases), the aggregation (mean or median, pretalx offers
both), the review deadline, and the phase: *Collecting*, *Reviewing*,
*Selecting*, *Notified*.

**Review screen** (one submission at a time, keyboard first):

```
 AenixCon CFP · Review                     17 of 64 · 23 scored by you   [Skip ⇥]
 ┌──────────────────────────────────────────────────────────┬───────────────────────┐
 │ Running Postgres at 200 clusters with Cozystack           │ YOUR SCORE             │
 │ Talk · 30 min · Intermediate · Track: Databases           │ ☆ ☆ ☆ ☆ ☆   (1–5)      │
 │                                                           │ Comment for committee  │
 │ ABSTRACT                                                  │ [                    ] │
 │ We moved 200 Postgres clusters from …                     │ ☐ Flag conflict of     │
 │                                                           │   interest             │
 │ OUTLINE                                                   │                        │
 │ 1. …                                                      │ [← Prev]  [Save & next →]│
 │                                                           │                        │
 │ Speaker: Speaker 17 (hidden for blind review)             │ Others: hidden until   │
 │                                                           │ you score              │
 └──────────────────────────────────────────────────────────┴───────────────────────┘
```

- Keys `1`–`5` set the score, `C` focuses the comment, `↵` (outside the
  comment) or `⌘↵` saves and opens the next unscored submission, `←`/`→`
  previous and next, `S` skip, `F` flag conflict of interest (the submission
  is then excluded from this reviewer).
- The order is shuffled per reviewer so early submissions do not get all
  the attention.
- Progress is always visible; finishing shows "You scored all 64
  submissions."

**Results** (chair): a table sorted by the aggregate score with columns:
title, track, mean or median, number of scores, spread (min–max, flagged
when the scores disagree by 3 points or more), each reviewer's score in a
narrow column, status (Accepted, Waitlist, Rejected, Undecided). The chair
sets status with `A`, `W`, `R` on the focused row, filters by track and sees
a counter of accepted talks against the slots per track. "Reveal speakers"
toggles blind mode off for the chair only. *Notify* sends the acceptance and
rejection mails by templates, through the campaign engine.

### 9.8 Anti-patterns

- A builder whose canvas is not the real form (classic HubSpot forms with a
  separate preview): we render the real form.
- Logic only as a node map (Typeform's logic map for long forms is slower to
  edit than the list, by their own community).
- Mapping to CRM fields hidden in a separate integration screen (Typeform and
  Tally need an integration to reach a CRM): mapping is a field property.
- Reviewer scores visible before one's own (biases the review).
- Comparison-style ranking that cannot be revised (Sessionize's comparison
  mode): our scores stay editable until the phase ends.

### 9.9 Conferences

A section of its own in the sidebar for the company's events, so a call for
papers is worked on where its conference is and not inside Forms. A
conference is a record: name, days, time zone, place or online, site, status,
its calls for papers, the day the speakers hear from us, notes.

- **Talks**: every submission of its calls in the record table (4), with the
  track, format and topics as columns, the state, the average, the number
  of scores, their spread and the receipt; a talk opens in the side panel; a
  selection is accepted, rejected or put on the waiting list once the review
  is closed. "Bring in proposals" shows a dry run first and leaves tests
  and duplicates unticked.
- **Evaluation**: the review screen of 9.7 with the progress of each
  reviewer above it. The tab counts what is left for the visitor.
- **Decisions**: the results of 9.7, with the preview and the sending of the
  decision mails.
- **Speakers**: one row a person with their talks and whether they
  confirmed; an admin records the answers.
- **Schedule**: a day at a time, tracks as columns, the accepted talks
  without a place in a list beside them. "Place" proposes the talk's own
  track, the end of its last slot and the length its format names. Clashes
  are listed, never refused. Exports: iCalendar and JSON.

The review hides the speakers here as everywhere: the server leaves them out
of every answer until it is closed, and shows them to the admins only. A
reviewer by role sees the conferences whose forms name them, with Talks and
Evaluation.

### Sources

- Tally conditional logic and actions: https://tally.so/help/conditional-form-logic
- Tally keyboard shortcuts and slash commands: https://tally.so/help/keyboard-shortcuts
- Typeform logic map and branching: https://help.typeform.com/hc/en-us/articles/5514792640916-Use-the-Logic-Map-to-add-Logic-to-your-forms
- Typeform community on the branching modal being quicker: https://community.typeform.com/questions/8921
- Fillout page logic and condition groups: https://www.fillout.com/help/page-logic, https://fillout.com/help/condition-logic-groups
- HubSpot forms (reference for CRM mapping): https://knowledge.hubspot.com/forms
- Sessionize evaluation modes and anonymous mode: https://sessionize.com/playbook/evaluation-modes-explained, https://sessionize.com/playbook/anonymous-mode
- pretalx review phases, score categories, mean or median: https://docs.pretalx.org/user/review/

---

## 10. Dashboards

### 10.1 Layout

```
 Dashboards: [Sales overview ▾]   Period: [This quarter ▾] compared with [Previous period ▾]
 Filters: [Pipeline: all] [Owner: all] [Segment: all] [Source: all]           [Edit layout]
┌───────────────┬───────────────┬───────────────┬───────────────┐
│ Open pipeline │ Weighted      │ Won this qtr. │ Win rate      │   ← KPI tiles, 1 row
│ €842k         │ €318k         │ €96k          │ 24%           │
│ ▲ 12% on prev │ ▲ 4%          │ ▼ 30%         │ ▲ 3 pts       │
│ ▁▂▃▅▆▇ 12 wk  │ ▁▂▂▃▄▅        │ ▇▅▃▁▂▁        │               │
├───────────────┴───────────────┼───────────────┴───────────────┤
│ Pipeline by stage (funnel)    │ Forecast by close month        │   ← 2 per row
│ ████████████ Qualified €420k  │ ▇ ▇ ▅ ▃   commit/best/pipeline │
│ ████████ Demo €230k           │                                 │
│ ████ Proposal €140k           │                                 │
├───────────────────────────────┼─────────────────────────────────┤
│ Conversion between stages     │ Lost reasons                    │
├───────────────────────────────┴─────────────────────────────────┤
│ Hygiene: 14 without next step · 6 past close · 9 rotting · 21 without amount │
└─────────────────────────────────────────────────────────────────────────────┘
```

- A 12-column grid; widgets snap to 3, 4, 6 or 12 columns and to row heights
  of 1, 2 or 3 units (120 px). *Edit layout* turns on drag handles and resize
  corners (pointer events, snapping to the grid, other widgets reflow
  downward). Outside edit mode nothing moves under the cursor.
- Shipped dashboards: *Overview*, *Pipeline*, *Activity*, *Outreach to
  revenue*, *Inbound*, *Results* and *Data quality*; their widgets and the
  questions they answer are in dashboards-v2.md, which replaced the first
  set (*Sales overview*, *Forecast*, *Bookings*, *Conversion and cycle*,
  *Sources and campaigns*, *Forms*, *Hygiene*) because on imported data most
  of it stayed empty. Users duplicate and edit them; a new widget comes from
  a picker of the metrics in crm.md.

### 10.2 Period and comparison

- Period presets: this week, this month, this quarter, this year, last 7, 30,
  90 days, last month, last quarter, custom range. Comparison: previous
  period, same period last year, none.
- KPI tiles show the value, the change compared with the comparison period
  (absolute points for rates, percent for amounts; `--success` or `--danger`
  by whether the change is good, which depends on the metric: more overdue
  tasks is red), and a 12-bucket sparkline. Pipedrive reviewers miss exactly
  this: trends and percent change and side-by-side years.
- Charts show the comparison period as a ghost series (same hue at 30%
  opacity, dashed outline for lines).

### 10.3 Chart type per metric

| Metric | Chart | Why |
| --- | --- | --- |
| Open pipeline by stage | horizontal funnel bars (value, count, weighted as an inner bar) | stage order matters, labels are long |
| Forecast by close month | stacked columns: commit, best case, pipeline; target line if set | parts of a whole over time |
| Bookings per month | stacked columns by deal type; line for new ARR on a secondary axis only if asked | composition over time |
| Win rate and cycle | line (win rate %) with a dot per month; median cycle days as a second small chart, not a second axis | two axes mislead |
| Stage conversion | horizontal bars per stage transition with % and median days | Attio's funnel counts records that were ever in a stage; we do the same from `stage_history` |
| Lost reasons | horizontal bars sorted by value, count in the label | categorical, ranked |
| Sources and campaigns | table with inline bars (leads, deals, pipeline, won) | many columns per row |
| Activity per week by owner | grouped columns | few owners |
| Forms | small multiples: one sparkline per form with the deal conversion | many forms, one scale each |
| Outreach to revenue | the existing outreach funnel next to deal stages, aligned | continuity with the Map |
| Hygiene | number tiles, each a link to the filtered deal list | the action is to fix records |

Never pie charts for more than three parts, never 3D, never dual axes by
default. Charts use `charts.tsx` (`ColumnChart`, `BarChart`,
`StackedColumnChart`), extended with `LineChart`, `FunnelBars`,
`Sparkline` and `KpiTile` in the same file and style; follow the `dataviz`
conventions already used there (direct labels where they fit, a legend only
for more than one series, gridlines at `--line` 50%).

### 10.4 Drill-down

Every number and every mark is clickable, as crm.md requires:

- Hover shows a tooltip with the exact value, the comparison value and the
  count of records. Linear Insights highlights the matching rows of the table
  under the chart on hover; our widgets that have a table do the same.
- Click opens a popover menu (Metabase's drill-through): *See these deals*
  (opens the deal table in the side panel, filtered exactly to the mark; "Open
  as view" turns it into a saved view), *Break out by* (owner, source,
  segment, deal type: replaces the widget's breakdown in place, with a
  breadcrumb to return), *Filter dashboard to this* (adds the value to the
  dashboard filters).
- The filtered list in the panel keeps the period and filters as chips, so
  the user sees why these deals are in it.

### 10.5 Widget editor

A side panel when a widget is added or edited: metric (from the list),
measure (count, sum of amount, weighted, median days), slice (x-axis: stage,
month, owner, source…), segment (color: deal type, pipeline…), filters of
its own, chart type (limited to the types valid for the chosen slice), title.
This is Linear Insights' measure, slice and segment model, which keeps the
editor to four choices.

### 10.6 States

- No data in the period: the widget keeps its frame and axes and says "No
  deals closed this quarter." with the period name; KPI tiles show "—" and no
  change arrow.
- Loading: each widget has its own skeleton shaped like its chart.
- Partial data (a deal without amount excluded from a sum): a footnote line
  under the widget "4 deals without an amount are not counted" linking to
  them, so no record leaves a sum without the user seeing it.

### 10.7 Anti-patterns

- Reports gated behind plans and a separate "Insights" module (Pipedrive):
  every dashboard is available and numbers link to records.
- Report building that takes many clicks (HubSpot reviewers): four choices
  per widget.
- Numbers without a way to see the records behind them (Pipedrive goal charts
  list deals on column click, but many report tiles do not).
- Funnels that count only records currently in a stage (Attio documents the
  difference and offers both; we use the "ever entered" funnel for
  conversion and the current state for the open pipeline, and name them so).

### Sources

- Metabase drill-through menu: https://www.metabase.com/docs/latest/questions/visualizations/drill-through
- Linear Insights measure, slice, segment and hover highlighting: https://linear.app/docs/insights
- Attio funnel and insight reports: https://attio.com/help/reference/managing-your-data/dashboard-and-reports/set-up-a-funnel-report
- Pipedrive Insights, goals and conversion reports: https://support.pipedrive.com/en/article/insights-feature, https://support.pipedrive.com/en/article/insights-reports-deal-conversion
- Pipedrive reporting complaints on G2: https://www.g2.com/products/pipedrive/reviews
- HubSpot reporting clicks: https://www.capterra.com/p/152373/HubSpot-CRM/reviews/

---

## 11. Campaign editor and deliverability setup

### 11.1 Campaign list

Table: name, status chip (Draft, Scheduled, Sending, Sent, Cancelled),
audience and its size, scheduled or sent time, delivered, clicked, replied,
unsubscribed, complaints (red when above 0.1%). A Sending row shows a
progress bar and the day's allowance ("1 240 of 3 000 today; the rest
tomorrow" when the ramp-up spreads it).

### 11.2 Editor layout

```
┌───────────────────────────────────────────────────────────────────────────────────────┐
│ ‹ Campaigns  December newsletter     Draft ●Saved     Write · Audience · Review   [Send…]│
├─────────────────────────────────────────────────────┬─────────────────────────────────┤
│ From     Timur at Ænix <news@news.aenix.io> ▾        │ ✦ COMPOSE WITH CLAUDE           │
│ Subject  [Cozystack 1.9: GPU sharing and …   ] 48/60 │ Brief                           │
│ Preview  [What changed in December, in 3 min…]       │ [Release news for 1.9, the     ]│
│ ─────────────────────────────────────────────────── │ [webinar on 15 Jan, one case… ]│
│  ┌─────────────────────────────────────────────┐    │ Tone  [Plain, technical ▾]      │
│  │ [logo]                                       │    │ Length [Short ▾]                │
│  │ ## Cozystack 1.9 is out           ← heading  │    │ [Draft the whole email]         │
│  │ Text block with **markdown**…    ← text      │    │ ─────────────────────────────── │
│  │ [ image 600×300 ]  alt: "…"      ← image     │    │ On selected block:              │
│  │ [ Read the release notes ]       ← button    │    │ [Shorten] [Rewrite] [Translate] │
│  │ ┌──────────┬──────────┐          ← columns   │    │ [Suggest subject lines]         │
│  │ │ …        │ …        │                      │    │                                 │
│  │ └──────────┴──────────┘                      │    │ History                         │
│  │ ── footer: address · unsubscribe ──          │    │ 14:02 Drafted from brief  ↺     │
│  └─────────────────────────────────────────────┘    │ 14:05 Shortened block 3   ↺     │
│        Desktop ◉  Phone ○   Light ◉ Dark ○  Images off ○                                │
└─────────────────────────────────────────────────────┴─────────────────────────────────┘
```

**Blocks.** The body is a list of blocks (crm.md: heading, text, image,
button, two columns, quote, divider, footer). The editor shows them rendered
as the email (the server's renderer output in an iframe, refreshed per
change with a 150 ms debounce), with a block overlay on hover: drag handle,
block type, `⋯` (duplicate, delete, move up/down, ask Claude about this
block). Clicking a block selects it and makes its text editable in place
(a `contenteditable` limited to bold, italic, link and lists; Markdown typed
shortcuts `**`, `_`, `- `, `1. ` convert). `/` on an empty line opens the
block menu: Resend Broadcasts and beehiiv both insert blocks by a slash
menu, and Resend includes an unsubscribe footer block. The footer block is
fixed and cannot be deleted (it holds the address and the unsubscribe link
the law and the inbox providers require).

**Style.** No per-block color or font pickers: the design system (logo,
colors, fonts, footer) is set once in Settings → Mail design, and the blocks
inherit it. This keeps every email on brand and keeps the agent's output
valid; Mailchimp's per-block styling is where emails stop looking like the
brand.

**AI compose panel** (right, 320 px, collapsible with `⌘J`):

- *Brief*, tone and length, and [Draft the whole email]: calls
  `crm_campaign_draft`; the returned blocks stream into the canvas, each new
  block with a soft accent background until the user accepts the draft
  ([Keep] [Discard] on top of the canvas). Accepting creates a history entry.
- *On selected block*: shorten, rewrite (with an instruction field),
  translate (EN, DE, RU), make more concrete.
- *Suggest subject lines*: five options with character counts; click to use.
- *History*: every AI and manual milestone with restore (`↺`). Restoring is
  itself undoable.
- The agent never writes HTML; it returns blocks (crm.md). If it returns an
  invalid block, the panel shows "Claude returned a block the editor cannot
  use; the rest of the draft was applied." and lists it.

**Preview toggles** under the canvas: desktop (600 px email in a wide frame)
and phone (375 px frame), light and dark (dark simulates the color inversion
of Gmail and Outlook dark modes), images off (shows alt texts and how the
email reads without images). Customer.io's Design Studio has the same three:
device sizes, light, dark and forced dark, and blocked images.

### 11.3 Audience step

The audience is a segment, a saved people view, form subscribers or an
imported list. The panel shows the count and the exclusions as a short
waterfall, so the user sees why the number is what it is:

```
 Dream 100 people                      1 420
 − without marketing consent            −380
 − unsubscribed or suppressed            −42
 − bounced before                        −11
 − in an active sequence (optional) ☑    −64
 = will receive                          923     [See the list]
```

### 11.4 Review step: the pre-send checklist

```
 READY TO SEND?
 ✓ Sending domain news.aenix.io: SPF, DKIM, DMARC pass                  Deliverability ›
 ✓ Unsubscribe: one-click header and visible link present
 ✓ Postal address in the footer
 ✓ Plain-text version generated
 ⚠ Subject has 64 characters; phones show about 40                       Edit
 ⚠ 2 images without alt text                                              Fix
 ✕ Link to a URL shortener (bit.ly) in block 4                           Fix
 ✓ All 7 links resolve (checked 14:10)
 ✓ Personalization: all recipients have {first_name}, or the fallback "there"
 ✓ Volume 923 fits today's allowance of 3 000
 ─────────────────────────────────────────────────────────────────────────
 Test send to [timur@aenix.io, +]  [Send test]      Last test: 14:12 to 2 addresses
 Send   ◉ Now   ○ At [Tue 9 Jan 10:00 ▾] in the recipient's time zone ○ in Europe/Prague
                                                     [Schedule]  or  [Send to 923 people]
```

- Each check is one line: green check, warning or blocking cross, with a
  *Fix* link that jumps to the block or setting. Failing checks block the
  send button; warnings do not. Mailchimp's checklist puts "Send a test
  email" in the checklist itself; we do the same.
- The final button names the number of recipients. Confirmation is a second
  click on the same button, which turns into "Click again to send to 923
  people" for 4 seconds; no modal.
- After scheduling, the campaign is locked for editing with [Unschedule to
  edit].

### 11.5 Results

KPI tiles (delivered, clicked, replied, unsubscribed, complaints, bounced),
clicks per link on a thumbnail of the email (heat dots on the buttons and
links), a recipients table with per-person status, and replies listed with
links to the person. Open rate is not shown unless open tracking was
enabled for the campaign; when it is, it carries a tooltip that Apple Mail
privacy inflates it.

### 11.6 Deliverability setup wizard

Settings → Deliverability → *Add sending domain*. Four steps in one page,
each a collapsible card that opens when the previous is done.

```
 1 Domain           news.aenix.io   (a subdomain keeps newsletter reputation apart from aenix.io)  ✓
 2 Relay            Amazon SES · eu-central-1 · connected                                         ✓
 3 DNS records      Add these at your DNS provider                        [Check now]  auto every 30 s
 ┌──────┬──────────────────────────────┬───────────────────────────────────────┬──────────────┐
 │ Type │ Name                         │ Value                                 │ Status       │
 ├──────┼──────────────────────────────┼───────────────────────────────────────┼──────────────┤
 │ TXT  │ news.aenix.io            [⧉] │ v=spf1 include:amazonses.com ~all [⧉] │ ✓ Verified   │
 │ CNAME│ abc._domainkey.news…     [⧉] │ abc.dkim.amazonses.com            [⧉] │ ⏳ Not found │
 │ TXT  │ _dmarc.news.aenix.io     [⧉] │ v=DMARC1; p=quarantine; rua=…     [⧉] │ ✕ p=none     │
 │ MX   │ bounce.news.aenix.io     [⧉] │ 10 feedback-smtp.eu-central-1…    [⧉] │ ✓ Verified   │
 └──────┴──────────────────────────────┴───────────────────────────────────────┴──────────────┘
   ✕ DMARC: found "p=none"; set "p=quarantine" or stricter.  Found value: v=DMARC1; p=none [⧉]
   [Download zone file]  [Copy all]  [Share setup link with your DNS admin]
 4 Ramp-up          Day 3 of warm-up · today's allowance 200 · bounce 0.4% · complaints 0.00%
```

- Every Name and Value has its own copy button. Values that DNS providers
  mangle (long DKIM keys) are shown whole in monospace with soft wraps, never
  truncated.
- The status column polls live DNS every 30 seconds while the page is open
  (and on *Check now*), and each status is one of: Verified (green), Not
  found yet (amber, with "DNS changes can take up to an hour"), Wrong value
  (red, with the value found and a diff highlight of the difference).
- *Download zone file* and *Share setup link* (a public, read-only page with
  the records, valid for 7 days) come from Loops, whose setup also offers a
  zone file and a public records URL for whoever manages DNS.
- Provider hints: when the NS records point to Cloudflare, a note under the
  DKIM row says "Turn off the proxy (grey cloud) for CNAME records."
- Step 4 shows the ramp-up as a small chart: the allowance per day, the sent
  volume, and the bounce and complaint lines against their thresholds (2% and
  0.1%; Gmail's hard limit is 0.3% spam rate, we stop well before it). If a
  threshold is crossed, sending pauses and the card turns red with the reason
  and [Resume] (admins).
- The Deliverability page also shows each connected personal mailbox (for
  sequences) with its warm-up status from MailReach, daily cap and today's
  sends (Smartlead's per-mailbox caps and rotation view).

### 11.7 Anti-patterns

- Free-form HTML or per-block styling that breaks in Outlook (Mailchimp
  classic editors, custom HTML in most ESPs): blocks only, rendered by us.
- DNS instructions as prose with values to retype (many ESPs): table with
  copy buttons and live status.
- A single "Verify" button with a generic "verification failed" (several
  ESPs): per-record status with the value found.
- Open rate as the headline metric (most ESPs): it is unreliable since Apple
  Mail privacy protection; replies and clicks lead.
- AI that writes raw HTML (various "AI email generators"): blocks only.

### Sources

- Resend Broadcasts editor with slash commands and unsubscribe placeholder: https://resend.com/docs/dashboard/broadcasts/editor
- beehiiv slash menu and blocks: https://www.beehiiv.com/support/article/31326914767639-options-on-the-compose-page-drafting-your-post-content
- Customer.io Design Studio preview (devices, dark and forced dark, blocked images, link checks): https://docs.customer.io/messaging/design-studio/emails/preview-email-in-design-studio/
- Mailchimp preview, test email and checklist: https://mailchimp.com/help/preview-and-test-your-email-campaign
- Loops sending domain, verify, zone file and public records URL: https://loops.so/docs/sending-domain, https://loops.so/docs/deliverability/dns-zone-file-export
- Google sender guidelines (DMARC, one-click unsubscribe, 0.3% spam rate): https://support.google.com/a/answer/14229414
- Overview of Gmail and Yahoo bulk sender rules: https://aws.amazon.com/blogs/messaging-and-targeting/an-overview-of-bulk-sender-changes-at-yahoo-gmail/
- Smartlead mailbox caps and rotation: https://helpcenter.smartlead.ai/en/articles/63-smartleads-smart-adjusting-algorithm-for-mailbox-warmups

---

## 12. Sequence builder

The sequence is a graph (crm.md, "Outreach: branching multi-person
sequences"). The YAML stays the source of truth and is editable as text; the
visual builder edits the same structure.

### 12.1 Layout

```
┌─────────────────────────────────────────────────────────────────────────────────────────┐
│ ‹ Sequences  Dream 100 — multithread   ● Active    Flow · People 34 · Results · Settings · YAML │
├───────────────────────────────────────────────────────────────┬─────────────────────────┤
│                         ┌──────────────┐                       │ STEP: connect           │
│                         │ in View      │ 34 here · 120 passed  │ LinkedIn · Connect      │
│                         │   profile    │                       │ Wait before  [2] days ▾ │
│                         └──────┬───────┘                       │ Note (300 chars)        │
│                                │ 1 day                         │ [Hi {first_name}, …   ] │
│                         ┌──────▼───────┐                       │  {personal} ✦ Claude    │
│                         │ in Comment   │ 12                    │ Creates a task for:     │
│                         └──────┬───────┘                       │ [Owner of the account ▾]│
│                                │ 2 days                        │ ───────────────────────  │
│                         ┌──────▼───────┐                       │ 18 people reached this   │
│                         │ in Connect   │ 8                     │ step; 11 accepted (61%)  │
│                         └──────┬───────┘                       │                          │
│                      ◇ Connected?  (waits up to 5 days)        │                          │
│               yes ┌────────────┴─────────────┐ after 5 days    │                          │
│            ┌──────▼──────┐            ┌──────▼──────┐          │                          │
│            │ in Message  │            │ ✉ Email 1   │ A/B      │                          │
│            └──────┬──────┘            └──────┬──────┘          │                          │
│                   ▼                     ◇ Replied? / bounced? / 4 days                    │
│                 ● End                  ┌─────┼──────────┐      │                          │
│                                       End  ✉ switch  ✉ Email 2 (same thread)              │
│                                                          ☎ Call task                     │
│  ON ACCOUNT: anyone replied → stop all · meeting → stop all + create deal · signal ≥3 → restart at Comment │
│  [− 100% +]  [Fit]                                              │                          │
└───────────────────────────────────────────────────────────────┴─────────────────────────┘
```

**Flow canvas.** A top-down tree with branches spreading sideways, drawn as
SVG with HTML node cards over it. The layout is computed by us (section
15.4), never dragged by hand: Lemlist, HeyReach and Instantly-style builders
lay out the tree automatically and the user only adds steps, which keeps
large sequences readable. Zoom (`⌘+`/`⌘-`, `⌘0` fit) and pan (drag the
background, `Space`+drag, trackpad scroll).

- **Step nodes** (200 × 56 px): channel icon (LinkedIn, email, task), the
  step name, and the live count of people currently at the step.
- **Edges** carry the wait ("1 day", "2 days, weekdays only") as a label;
  clicking the label edits the wait in place.
- **Branch nodes** (diamonds) show the condition in words ("Connected?") and
  each outgoing edge its outcome ("yes", "after 5 days", "replied",
  "bounced"). A branch always has a timeout edge; the builder does not let a
  branch wait forever without one (crm.md checks "cycles without a wait").
- **Adding a step**: a `+` appears on every edge on hover; clicking it opens a
  menu: LinkedIn (view profile, comment on a post, connect, message, InMail),
  Email (new, reply in thread), Task (call, custom), Branch (condition), Wait,
  End, Go to step. The new node is inserted and selected.
- **Moving and deleting**: drag a node onto another edge's `+` to move it;
  `Delete` removes a step and reconnects its parent to its child (for a
  branch, asks which branch to keep).
- **Account rules** (`on_account`) are shown in a fixed strip under the
  canvas in plain sentences, editable as a list.
- **Validation** runs as the user edits: unreachable steps are greyed with a
  warning badge, an unknown template is red, a branch without a timeout is
  red; the Activate button is disabled with the count of problems, and
  clicking the count focuses the first one.
- **YAML tab**: the playbook as text in a monospace editor with line
  numbers, validated as typed (errors at their line); switching back to Flow
  re-renders. Advanced users and agents edit here.

### 12.2 Step editor (right panel, 360 px)

Per type:

- *Email*: template picker or inline subject and body with placeholders;
  variants as tabs `A · B · + variant` (Instantly's A/Z variants next to the
  subject), each with its split share; "Reply in the thread of step …";
  mailbox selection (the person's owner's warmed mailboxes, rotated);
  *Ask Claude* to draft or personalize with a per-person `{personal}` line
  that is generated per recipient and shown for approval in the People tab
  before sending (the owner's rule: messages in his name are approved).
- *LinkedIn*: action type, the note or message text with a character
  counter (300 for connection notes), who gets the task. The panel states
  that the step becomes a task in Tasks with the text ready (as a field
  description, not a banner).
- *Branch*: the condition builder with the conditions crm.md lists
  (`replied`, `bounced`, `connected`, `no_reply_after`…), combinable with
  all/any/not, and the timeout.
- *Wait*: days or business days, and "until" a weekday or time window.
- Bottom of the panel: live stats for the step (reached, done, replied,
  accepted, per variant).

### 12.3 People tab: per-person progress

```
 34 in sequence · 12 active · 8 waiting on a task · 9 finished · 5 stopped     [+ Add people]
 Company ▾  Person            Role          Current step       Since    Next              ⋯
 ▾ Acme GmbH (3 of max 3 in parallel)                                   account: active
     Anna Schmidt     CTO           ✉ Email 2         2 d      Call task in 3 d
     Max Bauer        Eng. lead     in Connect ⏳     5 d      Branch times out in 0 d
     Lee Wong         Platform      queued (stagger)  —        starts Thu
 ▸ Northwind (2)                                                       account: replied → stopped
```

- Grouped by company, since the sequence runs per account; the group header
  shows the account state and the parallel limit.
- Each person's row expands into their path: the steps they took, with dates
  and outcomes, drawn as a mini vertical timeline with the branch taken
  highlighted; the same path is highlighted on the Flow canvas when the row is
  selected (select a person, see where they are on the graph).
- Row actions: pause, resume, skip current step, move to step…, remove,
  mark as replied (for a reply that came through another channel). Bulk the
  same.
- `+ Add people` opens a picker with the sequence's parameters applied
  (roles, seniority, segment), showing who will be enrolled, who is skipped
  and why ("already in another sequence", "no email and no LinkedIn").

### 12.4 Results tab

- A funnel along the main path: enrolled → contacted → connected → replied →
  meeting → deal, with counts and rates.
- Per step: reached, completed, replied, bounced; for email steps per variant:
  sent, replies, reply rate, positive replies, with the leading variant
  marked once the difference holds over at least 30 sends per variant, and a
  [Pause variant] toggle (Instantly shows step and variant analytics with a
  pause toggle per variant and an auto-optimize setting by reply rate; we
  show the leader and let the user decide, because our volumes are small).
- Per account: which accounts reached a meeting and how many people it took
  (the multi-threading result the owner cares about).
- A week-ahead plan (crm.md): how many emails and tasks the sequence will
  produce per day for the next 7 days, per mailbox and per user, so caps are
  visible before they hit.

### 12.5 Anti-patterns

- Conditions checked the moment the previous step ran (Lemlist evaluates a
  condition with a 0-day delay immediately after the previous step): our
  branches always wait for an event or a timeout.
- Branches that trap people (HeyReach: a branching action on the "Not
  accepted yet" path stops leads from moving to "Accepted" after they
  accept): our conditions are re-evaluated while the person waits, and a
  person on the timeout path who later accepts is still recorded and the
  account rules still fire.
- Skipping steps without saying so when data is missing (Lemlist skips steps
  that cannot be executed, with their delays): we show "Skipped: no
  LinkedIn URL" on the person's path and count skips per step.
- Free-form node dragging on a canvas (generic flow builders): auto-layout.
- Variant winners chosen automatically on open rate (several tools allow
  open rate as the winning metric): replies only.

### Sources

- Lemlist conditions and the delay caveat: https://help.lemlist.com/en/articles/8290177-use-advanced-conditions-in-campaigns
- Lemlist LinkedIn network condition: https://help.lemlist.com/en/articles/13673162-build-smarter-linkedin-sequences-with-the-is-in-my-linkedin-network-condition
- HeyReach action steps and the branch pitfall: https://help.heyreach.io/en/articles/10493916-what-kind-of-action-steps-can-be-used-in-heyreach-sequence, https://help.heyreach.io/en/articles/9932860-campaign-setup-most-common-mistakes
- Instantly A/Z testing and step analytics: https://help.instantly.ai/en/articles/6661549-a-z-testing
- Apollo multichannel sequences and LinkedIn tasks: https://knowledge.apollo.io/hc/en-us/articles/27155594412173-How-to-run-multichannel-outreach-sequences-in-Apollo
- Outreach step types: https://support.outreach.io/support/solutions/articles/159000425524
- Salesloft LinkedIn steps (third-party): https://octavehq.com/post/salesloft-linkedin-sales-navigator-social-touches
- Smartlead subsequences and variants: https://www.smartlead.ai/faq/ab-testing-and-subsequences

---

## 13. System states: empty, loading, errors, undo

### 13.1 Empty states

One pattern everywhere: the object's icon in `--fg-faint` (32 px), one
sentence saying what is missing and what fills it, one primary button and at
most one secondary. No illustrations, no marketing copy, no box around it
(owner's rule). Examples:

- Deals board, no pipelines: "There are no pipelines yet. Import them from
  Pipedrive or create one." [Import from Pipedrive] [New pipeline].
- Mail tab, no mailbox: "Connect your Google mailbox to see and send mail
  from this card." [Connect Gmail].
- Results tab before any send: "Results appear after the first step runs."
  (no button).

### 13.2 Loading

- Skeletons shaped like the content (rows, cards, chart frames), in
  `--bg-hover` with a 1.2 s opacity pulse (none under reduced motion).
- Show skeletons only after 150 ms; faster loads render directly, so cached
  views never flash.
- Buttons that start a server action show an inline spinner replacing their
  icon and stay the same width (the existing `AsyncButton`).
- Long jobs (import, campaign send) show a progress line with counts and keep
  running when the user navigates away; the bell reports completion.

### 13.3 Errors

- **Field-level**: the field outline in `--danger`, the message under it in
  `--t-small`, and the focus moves to the first invalid field on submit.
- **Action failed**: a toast in `--danger` with what failed and why in a full
  sentence ("The deal was not moved: the stage Proposal requires an amount.")
  and an action ([Retry], [Open deal]). The optimistic change rolls back.
- **Page failed to load**: in place of the content, the sentence, the error
  code in `--fg-faint` monospace for support, and [Retry]. The sidebar and top
  bar stay usable.
- **Conflict** (another user changed the record): the field shows the new
  value with a 2 s highlight and a toast "Anna changed the amount to €30 000
  while you were editing. Your value was not saved." [Use mine].
- Never "Something went wrong" without the reason.

### 13.4 Undo toast

```
                                          ┌──────────────────────────────────────┐
                                          │ 3 deals moved to Demo     Undo  ⌘Z  ×│
                                          └──────────────────────────────────────┘
```

- Bottom centre, above the bulk bar, `--bg-raised` floating, 8 seconds
  (10 for mail send), paused while hovered. Up to three stack; newer on top.
- `⌘Z` undoes the most recent action even after the toast is gone, for the
  last 20 actions in the session (a client-side stack of inverse operations
  that the server applies as ordinary edits, so the history stays truthful).
- Applies to: field edits (only via `⌘Z`, no toast for single field edits),
  stage moves, bulk actions, deletions and archives, layout changes, done and
  snooze of tasks, sends during their hold time.

### 13.5 Permissions

Viewers see the same screens without edit affordances (no hover handles, no
"+ Add", values as text). A disabled control always has a tooltip saying why
("Only editors can change the layout."). The existing role model (view,
edit, admin) applies.

### Sources

- Gmail undo send as the expectation for mail: https://support.google.com/mail/answer/2819488
- Linear and Attio optimistic UI as the speed reference: https://linear.app/docs/conceptual-model

---

## 14. Shared components to build

All in `web/src/ui/`, each with a smoke test like the existing
`*.smoke.test.tsx`.

| Component | Purpose | Notes |
| --- | --- | --- |
| `Icon` | inline SVG set | section 2.7 |
| `CommandPalette` | ⌘K | fuzzy match over a client index; nested steps; context actions registry |
| `Shortcuts` | global key registry | `useShortcut(keys, handler, scope)`; ignores input focus; `G` chords with 1 s timeout; renders the `?` sheet from the registry |
| `Popover`, `Menu` | anchored floating UI | positioning with `getBoundingClientRect`, flips at viewport edges, focus trap, `Esc`, arrow keys, type-ahead |
| `Tooltip` | label + shortcut | 400 ms delay, 0 ms when moving between tooltipped items |
| `SidePanel` | peek | exists as `SidePanel.tsx`; extend with resize and next/previous |
| `RecordTable` | tables | replaces `DataTable` for CRM; virtualized rows; sticky header and first column; cell editors |
| `CellEditor` | per type | text, number, money, percent, date, select, multiselect, checkbox, url, email, phone, relation |
| `DatePicker` | natural input + calendar | parses "tomorrow", "next fri", "+2w", "15.01", "15 Jan" |
| `FilterBar`, `FilterChip` | filters | section 4.3 |
| `ViewTabs` | saved views | dirty marker, save, reset |
| `Board`, `BoardColumn`, `BoardCard` | pipeline | section 5 |
| `useDrag` | pointer-event drag | section 15.2; used by board, field layout, table columns, dashboard grid, form canvas, campaign blocks |
| `FieldList`, `FieldRow`, `AddFieldPopover` | record fields | section 6 |
| `StagePath` | deal stages stepper | section 6.1 |
| `Timeline`, `TimelineItem`, `Composer` | activity | `Timeline.tsx` exists; extend |
| `MailThread`, `MailComposer` | mail | sandboxed iframe for bodies |
| `Toast`, `useUndo` | feedback | section 13.4 |
| `Skeleton` | loading | shapes: row, card, chart, text |
| `EmptyState` | empty | section 13.1 |
| `CopyField` | value with copy button | DNS records, embed snippets |
| `StatusDot` | verified / pending / failed | with text label |
| `KpiTile`, `Sparkline`, `LineChart`, `FunnelBars` | dashboards | extend `charts.tsx` |
| `FlowCanvas`, `FlowNode`, `FlowEdge` | sequence graph | section 15.4 |
| `BlockEditor` | campaign blocks | section 11.2 |
| `FormCanvas` | form builder | renders the public form renderer |

---

## 15. Implementation notes

### 15.1 State and URL

- Routes and view state in the URL: `?view=closing&f=stage:in:demo,proposal&s=close:asc&g=owner&peek=deal:123&tab=mail`.
  Serialize filters compactly; unknown parameters are ignored, so old links
  degrade gracefully.
- One client store per object type, filled from the server and patched by
  optimistic updates; a version number per record lets the server reject
  stale writes (the conflict case of 13.3).
- Server-sent events (or a 15 s poll where SSE is not yet available) push
  changes from other users and from the reminder checker.

### 15.2 Drag and drop with pointer events

One hook serves every drag surface:

```ts
useDrag({
  onStart(e, item),          // after 4 px movement (250 ms long-press on touch)
  getTargets(): DropTarget[],// rects measured once at drag start and on scroll
  onMove(point, target, index),
  onDrop(target, index),
  onCancel(),                // Esc or pointercancel
  axis?: "x" | "y" | "both",
  autoScroll?: HTMLElement[],// containers that auto-scroll at 48 px edges
})
```

- `setPointerCapture` on `pointerdown`; `touch-action: none` on handles only
  (not whole cards, so lists still scroll on touch).
- The dragged element is a clone in a fixed-position overlay layer
  (`transform: translate3d`), the original becomes a placeholder; siblings
  shift with `transform` transitions (FLIP), never with layout-changing
  margins, to stay at 60 fps.
- Hit testing against rects cached at drag start (re-measured on scroll), not
  `elementFromPoint` per move.
- Keyboard alternative on every surface (section 5.3) and an `aria-live`
  region for announcements.

### 15.3 Virtualized rows

Fixed row height (32 or 40 px) makes virtualization trivial: a scroll
container with a spacer of `rows × height`, rendering rows
`floor(scrollTop / h) − 10` to `+ viewport / h + 10`. Group headers are rows
of the same height. No library.

### 15.4 Sequence graph layout

The flow is a tree with occasional "go to" edges. Layout:

1. Assign each node a depth (longest path from the start, ignoring go-to
   edges).
2. Lay out children left to right under their parent; a subtree's width is
   the sum of its children's widths (minimum one node width + 40 px gap);
   centre the parent over its children (the classic tidy-tree algorithm,
   about 80 lines).
3. Go-to edges are drawn as dashed curves to the target with an arrow, routed
   along the right margin.
4. Edges are cubic Béziers between node anchors; labels sit at the curve's
   midpoint on a `--bg` pill.

The canvas is an SVG for edges and a positioned `div` layer for nodes (HTML
is easier for text, focus and buttons), both under one CSS transform for
zoom and pan.

### 15.5 Email rendering in the editor

The editor never renders email HTML with React; it asks the server's
renderer (`POST /api/campaigns/{id}/render` with the blocks) and shows the
result in an iframe, so the preview is the email. Block selection uses
`data-block-id` attributes the renderer puts on each block's outer table;
the editor overlays handles by reading their rects from the iframe
(same-origin, `sandbox="allow-same-origin"` without scripts).

### 15.6 Performance budgets

- Initial JS for the CRM routes under 250 KB gzipped; heavy screens
  (sequence canvas, campaign editor, form builder, dashboards) are
  `React.lazy` chunks.
- Lists of 1 000 records filter and sort under 50 ms (in-memory, memoized
  selectors).
- No layout shift on load: skeletons match the final sizes.

### 15.7 Accessibility

- All interactive elements reachable by `Tab` in visual order; custom widgets
  follow the WAI-ARIA patterns (grid for tables, listbox for selects, dialog
  for popovers with focus trap, tree for the sequence outline view).
- The sequence canvas has an equivalent outline list (toggle "Outline"), which
  is also the keyboard way to edit it.
- Color is never the only signal (rotting has an icon and text; statuses have
  labels).

---

## 16. Top decisions

1. **Peek panel instead of page navigation** for records from any list or
   board, with `J`/`K` to walk the list (Attio, Linear), because losing the
   list position is the main cost of clicking around in Pipedrive and HubSpot.
2. **Command palette as the action hub**: ⌘K finds records and runs every
   action on the current record or selection, with nested steps (Linear).
3. **Single-key shortcuts everywhere**, shown in tooltips and in a `?` sheet
   (Linear, Close).
4. **Inline editing in tables, cards and fields**, spreadsheet keys, no edit
   modes and no Save buttons (Attio, Notion), with undo for everything.
5. **Saved views with a dirty marker and explicit Save**, filters as
   clickable chips with the common operator preselected (Linear, Attio).
6. **Board columns show count, total and weighted totals**; rotting as a
   graded left border plus days in stage, not a red card (improving on
   Pipedrive); Won and Lost as drop zones with a lost-reason popover.
7. **Record page with the field column on the left and tabs on the right**,
   a Salesforce-style stage path with per-stage key fields, and search over
   all fields (Attio 2026 redesign, Salesforce Path).
8. **Layout edited on the card itself**: drag fields and sections in place,
   add a field with "type the name, press Enter", shared layout with an undo
   toast (crm.md; faster than Attio's save-mode and Twenty's layout mode).
9. **Account-level timeline** on a company that aggregates its people and
   deals, with automation events collapsed (Attio) and mail threads read in
   place with Gmail conventions.
10. **One tasks inbox** with due buckets, a work-through-the-queue two-pane
    layout (Close), snooze with explicit resulting times, and LinkedIn steps as
    tasks with the prepared text and "Done, log touch" (Apollo, without
    automation).
11. **Form builder whose canvas is the real published form**, slash insert
    and a palette, CRM field mapping as a field property, logic as readable
    rules (Tally, Fillout; Typeform's own users prefer the list to the map).
12. **Blind CFP review by keyboard** (1–5, Enter for next), others' scores
    hidden until one's own, mean or median with a disagreement flag
    (Sessionize anonymous mode, pretalx phases).
13. **Dashboards where every number drills down** to its records through a
    Metabase-style menu, period comparison on every tile, Linear Insights'
    measure/slice/segment editor, own SVG charts.
14. **Campaign editor of brand-locked blocks** rendered by the server into the
    real email, an AI compose panel that drafts blocks (never HTML) with
    history and restore, desktop/phone/dark/images-off previews, a blocking
    pre-send checklist with test send (Resend, Customer.io, Mailchimp); and a
    **DNS wizard with copy buttons, live per-record status and the found value**,
    zone file and share link for the DNS admin (Loops), plus a ramp-up chart.
15. **Sequence builder as an auto-laid-out branching tree** with live counts
    per step, mandatory timeouts on branches, per-person paths highlighted on
    the graph, account rules in plain sentences, A/B by replies only and a
    YAML tab as the same source (Lemlist, HeyReach, Instantly, with their
    documented pitfalls avoided).
