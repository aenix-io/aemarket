# CRM dashboards, second version

The first dashboards (crm-ux.md section 10) were drawn for a CRM that records
an amount, a probability, an expected close date and every stage change on
each deal. The CRM we run holds deals imported from Pipedrive, and on that
data most of those blocks stay empty: the forecast, bookings, win rate and
stage conversion have nothing to count. This version keeps those blocks for
the day the data is there, and puts first the blocks that answer a founder's
daily and weekly questions from what every record does have.

## What the data holds

Profiled on a copy of the workshop stand's data on 21 December 2026:

| Records | Count | Filled densely | Missing or thin |
| --- | --- | --- | --- |
| Deals | 508: 216 open, 181 lost, 110 leads, 1 won | owner, status, created, pipeline and stage on non-leads (398), stage history on 398, lost reason on every lost deal | amount on 63 (37 of the open), expected close on 3, deal type on 83, source "other" on 289 |
| Stage history | 398 deals | 260 with one entry, 138 with two: Pipedrive kept the creation stage and the last change | the stages between |
| Stage moves (later entries) | 138 | 9 to 27 a month since April | — |
| Activities | 1,729 | 1,678 done (877 tasks, 840 calls), 1,213 linked to a deal; 140 to 320 done a month | meetings 3 |
| Mail | 787 threads, 2,066 messages | sent and received, 200 to 700 messages a month since September | — |
| Notes | 1,668 | 1,272 on a deal, 1,603 on a company | — |
| Companies | 1,640 | segment on all (Dream 100 698, integrators 459, other 483), tier on 1,157, country on 1,145 | open deals' companies mostly without a country (191 of 216) |
| People | 8,439 | 405 waiting in Start warming | — |
| Outreach touches | 1 | — | outreach has not started |
| Form submissions | 0 | 39 forms defined, 10 live since 19 December | — |
| Signals | 264 | 222 companies researched | — |

All open deals belong to one owner, so a breakdown by owner says nothing yet.
Of the open deals, 117 have seen no call, task, email, note or touch for more
than 30 days, 106 have stood in their stage for over 90 days and 173 have no
next step.

## Principles

- Every widget answers one question, named below, that a founder who also
  sells asks every day or week.
- Every number and mark opens the records behind it: deals in the side panel,
  and for the outreach funnel the companies with their deals.
- A block reads only data the records have. Where a block needs data the
  deals lack, it says what to set and where, in the block's own words; the
  "What the forecast is missing" block lists those fields with the deals.
- Trends cover the 13 weeks that end with the period's last day, so the
  default period of a quarter and a one-week period both show a trend.
- The blocks of the first version stay, moved to the boards where they belong.

## Boards and widgets

### Overview

| Widget | Question |
| --- | --- |
| Key numbers: open deals, new deals and leads, moved forward, won and lost, going cold, without a next step | Is the pipeline moving, and how much needs me now? |
| Pipeline movement per week (new, moved forward, moved back, won, lost) | Is the pipeline moving week by week, or only growing and dying? |
| Open deals by last activity, with the deals going cold | Which open deals am I losing touch with? |
| Deals without a next step, with a Plan button on each | What do I plan today? The next step is set from the list. |
| Top accounts: value, furthest stage, last activity, activity in 30 days | Which accounts carry the pipeline, and are they alive? |
| Sales work per week: calls and meetings, tasks, emails and touches sent, emails and replies received | Am I doing enough sales work, and are people answering? |
| What the forecast is missing | Why are the forecast and the breakdowns empty, and which deals do I fix? |

### Pipeline

| Widget | Question |
| --- | --- |
| Open pipeline by stage (first version) | Where in the pipeline is the value? |
| Open deals by source, region or segment | Where does the open pipeline come from and sit? |
| Days in the stage: per stage the deals by 0–14, 15–30, 31–90 and over 90 days, the median and the stuck ones | Where do deals get stuck? |
| Top accounts, 25 | Which accounts matter most? |
| Forecast by expected close month (first version) | When does the money come? Empty until close dates are set, and it says so. |
| Open pipeline by pipeline (first version) | How is the pipeline split between processes? |

### Activity

Sales work per week, pipeline movement per week, and the first version's
tasks done per week and overdue tasks.

### Outreach to revenue

| Widget | Question |
| --- | --- |
| Dream 100, and integrators: from the list to deals (in work, researched, a person warmed up, connected, in conversation, commercial interest, open deal, won), with the people waiting in Start warming and the touches and replies of the period | Where do the target accounts stop on the way to a deal? |
| Outreach to revenue by segment (first version) | Which segment brings the pipeline? |

### Inbound

| Widget | Question |
| --- | --- |
| New deals and leads per week by source | How much comes in, and through which channel? |
| What brought them: the form, event or import named on each deal | Which event, form or campaign brought the deals? |
| Where deals come from, form submissions per week (first version) | What did each source and form bring? |

### Results

Won and win rate, lost reasons, conversion between stages, bookings and win
rate per month: the first version's blocks, which fill as deals close.

### Data quality

What the forecast is missing, and the first version's hygiene tiles and lists.

Links to the first version's boards open their new home: forecast → Pipeline,
bookings and conversion → Results, sources and forms → Inbound, hygiene →
Data quality.

## Definitions

- **Moved forward / moved back.** A deal moved forward in a period when the
  last stage it entered within the period stands later in its pipeline than
  the stage it stood on when the period began (its first entry if it was
  created within the period); back when earlier. A move to a won or lost
  stage, or into another pipeline, is no step: the close counts as won or
  lost. A Pipedrive history of two entries counts as one move between them.
- **Last activity** of a deal is the latest of: a done activity, a mail
  thread or a note on the deal or its company, and an outreach touch on its
  company. Stage changes do not count.
- **Going cold**: an open deal whose last activity is more than 30 days ago,
  or which has none. The list puts the furthest stage first, then the value.
- **Stuck**: an open deal that has stood in its stage longer than the stage's
  rotting days, or 90 days when the stage sets none.
- **Region** comes from the company's country, else from the last part of
  the main person's location; countries are matched by name or ISO code.
- **Outreach funnel** follows the companies in work (not parked) of the
  Dream 100 and integrator segments through the stages the outreach already
  derives from touches, then to open and won deals. It follows no filter.
- **Sales work** counts done activities by their done time, mail messages by
  their time (sent or received), notes, and outreach touches and replies; the
  owner filter applies to each by its owner or author.

## Server and screen

The blocks are derived in `pkg/sales/crm_report_motion.go` and returned with
the rest of `GET /api/crm/dashboard`; the screen draws them in
`web/src/crm/DashMotion.tsx` with the existing charts (`KpiTile`,
`StackedColumnChart`, `BarChart`, `FunnelBars`, `InlineBar`) and the drill
panel, which now lists companies when a number stands for companies.
