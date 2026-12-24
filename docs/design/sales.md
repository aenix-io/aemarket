# Sales: account-based outreach next to the board

aemarket is a standalone workspace for methodical account work: target
companies, their people, every touch and reaction, and market signals. It has
its own address, sign-in, access policy and MCP endpoint. Data lives in a
private Git repository; a company becomes a deal in aemarket's own CRM
([crm.md](crm.md)) only after a commercial answer. See [standalone design](standalone.md) and [deployment](../deploy.md).

## The method it encodes

1. **Collect the people.** Companies and contacts come in from Apollo (a CSV
   export, or an agent calling the `sales_import` tool with what the Apollo MCP
   returned). Nobody is messaged at this point.
2. **Warm up in public.** For weeks we comment on a person's posts, show up in
   the same threads, comment on the company's posts. Every such touch is logged
   by hand in a click; so is every reaction they give back (a like or a reply
   to our comment). Nothing here is automated: the touches are a person's own.
3. **Connect when it is earned.** A person becomes *ready to connect* once we
   have made enough public touches and they have reacted enough times
   (thresholds in `sales.yaml`, three and one by default). Only then is the
   connection request sent — and the public presence goes on after it.
4. **Speak when there is a reason.** A connected person gets an offer when a
   reason appears: their own post or talk, news from their company, or an event
   of ours coming up. The module lists those reasons per person.
5. **Invite them in.** A connected person is invited on our podcast or into our
   media (an interview, a guest article). Accepting makes them a *guest* — a
   stage of its own: a relationship strong enough for a conversation about
   their infrastructure. The module suggests the invitation a week after the
   connection when nothing else is due.
6. **A deal only after a commercial answer.** A company stays here until a
   person in it books a meeting or answers commercially. Then "Create deal"
   opens a deal in the CRM with the chosen people, in the pipeline and stage
   set for the company's category (CRM Settings → Where deals start), with
   the history pinned as a note. Before that moment the button is disabled
   and says why.
7. **People who leave stay with us.** When a person leaves a tracked company,
   they move to *Alumni* with their history, and the work with them goes on.

A weekly rhythm keeps the list fresh: every working day a batch of 20–30
companies is due (all of them once a week). An agent researches the batch —
company news, hiring, funding, leadership changes, talks, podcasts and articles
by their key people — through the MCP tools, and a person walks the same
companies' people on LinkedIn by hand.

## Storage

One private git repository (`--data-repo`, `AEMARKET_REPO`), separate from
the board's: contact data does not belong next to an open-source team's cards,
and access is governed by the application policy (see Access). Every write is one
commit authored by the person who made it; the server pushes in the background
and, on a rejected push, fetches and replays its commits onto the remote tip
(the board's `gitstore.Rebase`; a sales file is replaced whole, the last writer
wins per file).

### Writes, pushes and what a crash keeps

The server keeps a clone of the data repository on its volume
(`<data>/sales`). A write is committed to that clone under the write lock and
answered as soon as the commit is on disk: **the local commit is the
acknowledgement**. Pushing is the background sync's job (`internal/store`,
`sync.go`), and a write never waits for it:

- soon after a write, and on every tick, a sync round fetches, replays the
  local commits when the remote moved (the only part that takes the write
  lock), and pushes. Writes made while a round runs are pushed together by
  the next one;
- the round pushes `refs/aemarket/push`, a ref only the sync writes, set to
  the head when the round starts, so a push never reads the branch ref while
  a commit rewrites it;
- a failed round is retried with a backoff that doubles from one second to a
  minute; `/healthz` says "synchronization pending" meanwhile. A push that
  fails while the deployment's sidecar repacks the clone is covered by the
  same retry;
- when the server stops, the sync makes one last push (at most 15 seconds),
  and on start the server pushes whatever an earlier run acknowledged but did
  not push.

So a crash, a kill, a power loss or a remote outage loses no acknowledged
write: it is in the clone and goes out on the next start. What is not pushed
lives only on the volume until then; losing the volume itself loses it.

A power loss takes what was not synced, in any order: a file that was renamed
into place can come back empty. The engine therefore syncs in this order:

- the objects of a commit wait in memory until a ref is written. Then all of
  them are written to temporary files, the files are synced together, renamed,
  and their directories are synced together; the ref is replaced after that,
  through a synced temporary file of its own, and its directory is synced last;
- a pack and its index are synced before they get their names, and their
  directory before a ref names what is in them or the loose objects they
  replace are removed. This is the same for a fetch, a clone, the packing in
  process and a push received by a data repository on a local path;
- a replay moves the branch once, when all local commits are on top of the
  remote's tip: a crash in the middle leaves the branch as it was;
- both repositories' `config` gets `core.fsync=all` and
  `receive.unpackLimit=1`, unless set already, so that the system git of a
  sidecar or a hook syncs what it writes as well. git older than 2.36 does not
  know `core.fsync`, and no git syncs a directory: after an outside `git repack
  -d` the order of its new pack and its removals is that of the file system's
  journal (ext4, XFS and btrfs keep it).

On start the head, and every commit that was not pushed, is read whole. When
something in them does not read (an earlier version did not sync its objects;
a disk can fail), the clone is repaired in a copy: objects that read are kept,
missing ones are taken from the data repository, and the branch goes to the
damaged head if it is whole again, else to the newest commit whose files all
read, or to the data repository's branch when that is ahead. If the files of
the newest commit read but the unpushed history under it has a hole, they go
on as one commit over the hole. Whole packs are told by their checksum, so a
clone with 26 000 commits is repaired in seconds, well within the time a
liveness probe gives a start. The copy then takes the place of the clone,
which is kept next to it as `<clone>.damaged-<time>` and never written to or
deleted. An older state is never pushed over a newer one: pushes are
fast-forward only, and the clone forgets what it knew of the remote's branch,
so the next sync replays onto it. When no whole state is found, the server
refuses to start and nothing changes.

After the start the whole history of the clone, and of a data repository on a
local path, is read once in the background, a quarter of the time at work;
a failed packing asks for it again, at most once an hour. `/api/status` has
the result in its `repository` line: a repair, until the directory with the
damaged clone is removed, and objects of the history that do not read, which
would fail a repack, a backup or a new clone. `/readyz` and `/healthz` say
`"repository": "damaged"` and stay 200. A damaged data repository is reported,
not repaired.

The clone is never deleted while it holds a commit. go-git rewrites a ref file
in place, and a crash or a full volume between the truncation and the write
leaves it empty. On start an empty branch ref is recovered from the clone's
own commits: the newest commit that nothing else builds on and that descends
from the remote-tracking ref or the push ref (commits a replay left behind
descend from an older remote tip and are passed over). Empty tracking or push
refs are removed; the next fetch then reads the remote branch whole. If the
branch cannot be recovered, the server refuses to start and names the
directory. A clone is made again only when the directory holds no commit at
all. When the data repository is a local path with many packs, a failed clone
says to run `git repack -a -d` in it.

Every commit leaves a few loose objects, and a push slows down as they pile
up. After a push, once there are 2 000 of them, the sync packs them in process
into one new pack (go-git's pack encoder; the image has no git program) and
then removes them; this runs without the write lock. When packs exceed 50 and
the git program is present, `git repack -a` merges them under the write lock,
and the old packs are removed once the new one is on the disk.

An outside `git repack` or `git gc` may run in the clone and in the data
repository at any moment, also while the server starts. A read that finds a
pack gone, or an object missing while the packs on disk have changed, lists
the packs again and is repeated, up to six times. An object that is really
missing, or a damaged pack, is an error, never a smaller set of data. A pack stays open between
reads and is closed after the load, after every sync round and whenever the
packs are listed again, so a deleted pack does not hold its disk space for
long.

A load reads the files one after another in the order of the tree, decodes
them on all processors, a bounded number at a time, and adds them to the cache
in the order they were read. A write then changes only the lists of the kinds
it touches. An exchange rate without a day in `sales.yaml` takes the day the
file got its content, which the load looks up in the history; what it found is
kept in `aemarket-settings-day.json` in the clone's directory, so the next
start reads only the commits made since. That file is a cache: it is not
committed, and without it the history is read once more.

A file that does not decode is skipped when the clone is loaded, so the rest
of the data stays usable, but it is not hidden: `/healthz` answers
`{"status": "degraded", "broken_files": [...]}` (still 200, so the readiness
probe keeps the server in service), the admins' status banner names the
problem and Settings, Status lists the files, and
a write that would replace such a file, or a record with its id, is refused
with `409 brokenFile` naming it, so the file's content is never overwritten
with defaults. Once the file is fixed in the repository and fetched, writes
go through again.

```
sales.yaml                          settings: thresholds, batch size, research rules, locale, people per company, CRM targets (old Pipedrive ids kept for the import)
companies/<id>.yaml                 one company
people/<id>.yaml                    one person (current company, alumni flag, employment history)
touches/<yyyy>/<mm>/<id>.yaml       one interaction: ours or theirs
signals/<yyyy>/<mm>/<id>.yaml       one market signal or public appearance
events/<id>.yaml                    one event of ours (webinar, conference, meetup)
content/<id>.yaml                   one content piece made for particular people or companies
feedback/<id>.yaml                  one comment of the sales team on the interface
playbooks/<id>.yaml                 one account-sequence playbook (v3)
templates/<id>.md                   one email template: YAML front matter (subject, approval) and the body
sequences/<company-id>.yaml         the state of one company's sequence and its decisions
drafts/<id>.yaml                    one email a sequence made, waiting, approved, sent or skipped
mailboxes/<id>.yaml                 one of our mailboxes, its refresh token sealed
credits/<yyyy>/<mm>/<id>.yaml       one spend of enrichment credits
```

Ids are ULIDs. Files are YAML with snake_case keys; unknown keys are kept on
rewrite, so a newer writer's fields survive an older server. An empty remote is
initialised by the server with `sales.yaml` holding the defaults.

## Model

### Company

`name`, `domain`, `linkedin`, `segment` (`dream100`, `integrator`,
`industry`, `science`, `foundation`, `community`, `other`), `tier` (1–3), `owner` (login), `tags`, `notes`,
`employees`, `revenue_usd`, `industry`, `country` (from Apollo or by hand),
`apollo_id`, `parked` (taken out of the rotation without deleting), the two
dates of the weekly pass — `researched_at` (the agent's research, with
`research_note`) and `people_checked_at` (the manual LinkedIn pass) — and
`pipedrive` (`org_id`, `deal_id`, `pushed_at`, `pushed_by`) once handed over.

### Person

`name`, `title`, `company_id` (a tracked company) or `employer` (free text when
the current employer is not tracked), `role` in the buying centre (`champion`,
`decision_maker`, `technical`, `influencer`, `user`, `other`), `linkedin`,
`email`, `location`, `timezone` (IANA, optional: a graph sequence's schedule
guesses it from `location` when it is empty), `apollo_id`, `owner`, `notes`, `alumni`, `seniority`
(`c_suite`, `vp`, `head`, `director`, `manager`, `senior`, `entry`), their own
`segment` (empty: their company's), and `history` — the companies they left
(`company_id`, `company_name`, `title`, `until`).

### Touch

One interaction with a person (or a company page): `at` (a day), `kind`,
`person_id` (optional for company-page touches), `company_id`, `by` (login),
`url`, `note`. The kinds:

| Kind | Side | Counts as | Moves the person to |
| --- | --- | --- | --- |
| `comment_post` — commented on their post | ours | public touch | warming |
| `same_thread` — commented in the same thread | ours | public touch | warming |
| `comment_company_post` — commented on the company's post | ours | public touch (company) | warming (if a person is named) |
| `like` — liked or reposted their post | ours | public touch | warming |
| `email` — wrote an email | ours | public touch | warming |
| `met` — met in person (event, call) | both | public touch and reaction | warming |
| `reacted` — they liked or answered our comment | theirs | reaction | warming |
| `engaged` — they commented on our post, viewed the profile, followed | theirs | reaction | warming |
| `connect_sent` — connection request sent | ours | — | invited |
| `connect_accepted` — they accepted | theirs | — | connected |
| `message` — a direct message (keeping in touch) | ours | — | — |
| `offer` — a direct message with a proposal | ours | — | pitched |
| `replied` — they answered a message | theirs | reaction | replied |
| `meeting` — a meeting is booked | theirs | — | commercial |
| `commercial_reply` — asked for pricing, a proposal, a trial | theirs | — | commercial |
| `podcast_invite` / `media_invite` — invited on our podcast or into our media | ours | — (answers a reason, like a message) | — |
| `podcast_accepted` / `media_accepted` — they agreed | theirs | reaction | guest |
| `podcast_recorded` / `media_published` — the episode or piece is done | both | reaction | guest |
| `content_shared` — we shared a piece made for them, or tagged them in it (`content_id`) | ours | public touch | warming |
| `content_engaged` — they reacted to, commented on or reshared it (`content_id`) | theirs | reaction | warming |
| `profile_view` — we opened their profile (a sequence's `view_profile` step) | ours | — | — |
| `inmail` — an InMail (a sequence's `inmail` step) | ours | — (answers a reason, like a message) | — |
| `profile_viewed` — they opened our profile | theirs | reaction | warming |

### Signal

A market signal or a public appearance: `at`, `company_id` (empty for a
person without a tracked company), `person_id` (or
`person_name` for a key person we do not track), `category` (`news`, `funding`,
`hiring`, `leadership`, `product`, `partnership`, `event`, `post`,
`appearance`, `other`), `format` for appearances (`talk`, `podcast`, `article`,
`webinar`, `interview`, `video`), `venue`, `title`, `url`, `summary`,
`relevance` (1 low – 3 high), `source` (`agent` or `manual`), `by`. A signal
with a URL already on record for that company is a duplicate and is skipped —
which is what lets an agent re-run a batch safely.

### Event

An event of ours: `name`, `date`, `end_date`, `location`, `url`, `topics`,
`notes`. An upcoming event is a reason to write to connected people.

## Derived state

Nothing below is stored; the server derives it on every read, so a touch logged
by hand, by an agent or by an edit of the repository all lead to the same
picture. The client draws what the server derived and mirrors no rule.

**Person stage** is the furthest milestone the person's touches reach:
`cold` (no touch) → `warming` → `ready` → `invited` → `connected` → `guest` →
`pitched` → `replied` → `commercial`. `ready` is `warming` with at least
`connect_after_touches` public touches of ours and `connect_after_reactions`
reactions of theirs. A later milestone never goes back: a `like` after
`connect_accepted` leaves the person connected.

**Quiet days** are the days since the person's latest touch of either side;
none for a person never touched. A touched person whose quiet days reach
`stale_days` (14) is *gone quiet*, unless their company is parked.

**Offer reasons** apply to a person at `connected`, `pitched` or `replied`
(not `commercial`, not at a parked company): a signal naming them, or a signal
of their company with relevance 2 or higher, dated within `offer_window_days`
(14) and after our latest `offer` or `message` to them; or one of our events
starting within `event_lookahead_days` (30) when nothing has been sent to them
since that event was added.

**Attention** is what wants doing, most urgent first — the rings of the map
and a filter of the lists. A person: `push` (a commercial answer and the
company has no deal yet; shown as "ready for a deal"), `write` (a reason to write), `connect` (ready to
connect), `invite_guest` (connected for a week or more, never invited, no
reason pending), `quiet`. A company: `push` (ready for a deal), `news` (news of
relevance 2 or more within the offer window, newer than the company's latest
touch), `research` (a pass is due), `quiet` (its latest touch is `stale_days`
old and it has no deal). A parked company and its people want nothing.

**Company stage**: `parked` if parked; `pipedrive` (shown as "In CRM") once
its deal is open — by "Create deal", or by a Pipedrive hand-over made before
the move; otherwise the
furthest stage among its current people — `commercial`, then `conversation`
(pitched or replied), `connected` (invited or connected), `warming` (warming or
ready, or a company-page touch) — and `research` when nothing has happened yet.

**Can push**: the company is not a foundation or a community, has not been pushed, and at
least one of its current people is `commercial`. Otherwise the reason is given
in words.

**Today's batch**: a company (not parked) is *due* when its latest pass
(the later of `researched_at` and `people_checked_at`) is missing or older than
`research_cycle_days` (7): either pass takes it out of the batch for a cycle,
so a pass nobody makes never pins a company to the top. The batch is the
companies with a pass made today (by name), then the due ones, the longest
without a pass first (never first), up to `batch_size`
(default: a fifth of the active companies, at least 20 and at most 30, so the
whole list turns over in a working week).

## v2: categories, scores, the map, Actions, feedback, content

The second version follows the owner's requests of 1 December 2026. The
server derives every number below (pure Go in `pkg/sales`, with table tests
that spell out the edges); the UI draws them and re-decides nothing. The map's
layout — positions from the scores, the collision pass — is presentation and
is computed in the UI, as pure and deterministic TypeScript with its tests.

### Categories

Segments: `dream100`, `integrator`, `industry`, `science`, `foundation`,
`community`, `other`, in that display order. A person's **effective segment**
(`category` on the wire) is their own `segment`, else their company's, else
`other`. In the **person-centred** categories — industry leaders, science
(scientists, teachers, laboratories), foundation, community (KCD organisers,
CNCF TOC, user-group organisers) — people stand on their own: the map draws
each of them as a node, their organisation is text (`employer` or the company
name) and a filter, not a structure; companies of those segments are nodes
too, without rays. `GET /state` carries `segments` (`id`, `person_centred`,
`deals`) so the UI never keeps its own copy of the rule. Foundations and
communities are relationships, not deals: their companies are never pushed.

Tables, the map and Actions show **one category at a time**: a segmented
control at the top (`[` and `]` step through it), the choice in the address
(`?cat=`) and remembered for the next visit. Only Actions also offers "All
categories". The progress report of a segment counts the people whose
effective segment it is.

### Scores (`pkg/sales/scores.go`)

All scores are 0–100, derived on read.

**Warmth** (the map's x) is the relationship, from our touches and their
responses. Each stage has a base: cold 0; warming 10 + 3 per public touch of
ours (five at most) + 6 per reaction of theirs (three at most), never above
39; ready 40; invited 45; connected 55; guest 65; pitched 70; replied 80;
commercial 92; commercial at a company in Pipedrive 100. **Quiet decay**: from
`stale_days` quiet days on, minus one per day (twenty at most), never below
the previous stage's base (warming's floor is ten). A company's warmth is the
warmest of its current people, five more when two or more are at warming or
beyond, three more for a company-page touch in the last 30 days, at most 100;
100 once in Pipedrive.

**Interest** (the map's y) is their public activity about our category, not
their answers to us — from signals only. A signal weighs 4, 12 or 25 by
relevance 1, 2, 3 (none counts as 1), times a category factor (appearance and
news 1.0, product 0.9, post and hiring 0.8, partnership and leadership 0.7,
funding and event 0.6, other 0.5), halved every 45 days; a signal dated after
the day does not count. The score is 100 × (1 − e^(−sum/50)). A person's
interest is from the signals naming them; a company's from all its signals,
its people's included.

**Size**: a company's from `employees` on a log scale (10 people → 10,
100 000 → 100), else `revenue_usd` ($1M → 10, $10B → 100), else 50. A
person's from their **level**: `seniority` when set (Apollo's Seniority column
maps owner and founder to `c_suite`, partner to `vp`, intern to `entry`), else
inferred from the title by whole words, most senior first (CEO, CTO, CIO,
CISO, COO, CFO, founder, chief, president → c_suite; VP, SVP, Vice President →
vp; "Head of" → head; Director → director; Manager, Lead → manager; Principal,
Senior, Staff, Sr → senior), so "Senior Director" is a director and
"Directory" is nobody. Sizes by level: 100, 85, 70, 60, 45, 30, 15; unknown 25.

**Score history**: `GET /history?company_id=…|person_id=…` replays the
target's warmth and interest at the end of each of the last 26 weeks (this
week ends today), with the ids of the touches and signals of each week — the
same as-of replay as the progress report. The dossier and the side panel draw
the two lines on one 0–100 scale and list the weeks that moved them.

### Coverage

The method works on three to five people per company. A company shows
`covered` (its current people at warming or beyond) of `coverage_target`
(`people_per_company` in `sales.yaml`, default 4). Below three (or the target,
when lower), once at least one person is engaged, a company of a
company-based category not yet in Pipedrive gets the attention code
`coverage` ("warm up more people here"). The map draws coverage as a thin arc
round the bubble.

### Content made for a target

A content piece (`content/<id>.yaml`) has `title`, `kind` (article, post,
episode, webinar, video), `url`, `published_at`, `channel` (habr, blog,
linkedin, youtube, podcast), `person_ids` and `company_ids` — the people and
companies it was made for. Sharing it is a `content_shared` touch with its
`content_id`; their response a `content_engaged` one. The dossier lists the
pieces made for the target with the response. Writing a piece is not
automated: the company and person panels suggest it (`suggest_piece`) when
the target's warmth is 40 or more, its interest 50 or more and no piece
targets it (or, for a company, any of its people) yet.

### Actions

`GET /state` carries `actions`: today's prioritised to-do list, in groups,
each person or company once, in the most urgent group it qualifies for:

1. **Hand over** — companies ready for a deal ("Create deal…");
2. **Write** — people with reasons (the reasons are the row's text), the most
   reasons first, then the most interested;
3. **Connect** — ready to connect, the most reactions first;
4. **Invite as a guest** — the longest connected first;
5. **Share the piece made for them** — a published piece targeting a person
   with no `content_shared` touch for it;
6. **Ping** — gone quiet, the quietest first (a comment before the
   connection, a message after it);
7. **Like or comment** — warming people with no public touch of ours for
   seven days or more, the most interested first, with a link to their
   LinkedIn activity;
8. **Start warming** — the first touch, a comment on a recent post. Its
   company people are a queue kept in the data (`pkg/sales/warming.go`): a
   person's `start_queued` is the day they entered it, and they stay in it
   on every following day until a touch is logged, they are snoozed or
   excluded, or their company is parked; the oldest entries come first.
   Each day adds `warm_per_day` new people (default 120) on top of everyone
   still waiting, so the list only grows by the day's new people and only
   shrinks by the people worked. The new people come from all the active
   Dream 100 and integrator companies, not from the research batch: at most
   three a company, picked by role (decision maker, champion, technical,
   influencer, then the rest), then tier, then seniority; the companies by
   tier, those with nobody waiting first, then those nobody warmed yet, in
   a turn that changes by the day. The view picks them; the service writes
   them down once a day (`internal/service/warming.go`, from the reminders
   loop). When fewer cold people are left than a day's new ones, the group
   says how many and across how many companies. A cold person with a post
   picked is listed until the comment, before the queue. Then the day's
   people without a company (industry, science, foundation, community),
   `people_batch_size` of them (default 20): cold and untouched, not working
   at an active Dream 100 or integrator company, tier 1 first, the segments
   taking turns within a tier;
9. **React to news** — companies with news nobody acted on, with the signal;
10. **Update data** — today's research batch: the passes not yet made today.

Each row names the touch its one-click button records (`touch`), the place
to do it (`url`) and the reasons in words. In the UI Actions is the landing
tab; a done row collapses with an undo; today's batch is its last section.

### The map

A plane: x is warmth (left cold, right in active interaction), y is interest
(bottom no audible interest, top loud right now), ticks at 0/25/50/75/100,
quadrant guides "Not yet", "Hot, we are not there yet" (tinted: the priority
quadrant), "Hot and engaged", "Engaged, quiet market". Companies are bubbles
with the area by size, the fill by stage, the ring by the most urgent
attention, the coverage arc; past a zoom threshold their people appear as
dots round them, closer still their names. In the person-centred categories
every person is a node, sized by level. The map opens fitted; wheel, pinch and
trackpad zoom around the pointer, drag pans, `+`/`-`/`0` and the buttons zoom
and fit, and an overview inset shows the viewport (a click moves there).
Overlapping nodes are nudged apart by a deterministic collision pass; labels
are culled by attention, then size, so they never overlap. Every node is
focusable in attention order; arrows move to the nearest node in that
direction, Enter opens it. Hover or focus shows a card (name, stage, both
scores, what it wants, the next step); a click opens the side panel — the same
panel for a company or a person whether opened from the map, a table or
Actions (`?panel=c:<id>` or `p:<id>`): actions, scores and their lines,
coverage, the suggestion, the people, the pieces, the latest activity.
Filters: attention, stage, owner, "Needs attention only". Zoom animations
respect reduced motion.

### Feedback on the interface

A "Feedback" toggle in the header (and `Shift+F`) switches feedback mode:
hovering outlines the element under the pointer that carries a `data-fb` id
(screen regions, table column headers, buttons, chips, map layers, panel
sections), a click opens a comment box anchored to it. A comment
(`feedback/<id>.yaml`) stores the element id, the route, the element's
visible label, the text, the author, the time, a status (`open`, `done`,
`wontfix`) and replies; no screenshot is taken. The Feedback tab lists them by
screen and status; each opens its screen with the element highlighted
(`?fb=<id>`). REST `/feedback`; MCP `sales_feedback_list`,
`sales_feedback_reply`, `sales_feedback_close`, so the comments can be read,
the interface changed and each closed with a reply naming the change.

### Where a hand-over lands

The pipeline and stage a company's deal opens in, per category, is the CRM's
`crm_targets` (CRM Settings → Where deals start; see [crm.md](crm.md)). The old
`sales.yaml` → `pipedrive.pipeline_id`, `stage_id` and `targets` (Pipedrive's
numeric ids) stay in the file for the read-only Pipedrive import and are no
longer shown in Settings or used by the hand-over; `pipedrive.deal_title_suffix`
still names the deal (`<Company> — <suffix>`).

### History everywhere

Every dossier shows the full timeline of our touches and their public
activity, newest first, with filters, and the two score lines; a company's
merges its people's activity, each item labelled with the person.

## v3: connectors and account sequences

The third version follows the decisions of 1 December 2026: our own sequence
engine sends through several of our Google Workspace mailboxes, MailReach warms
them up (Warmbox has no API), LinkedIn stays manual (its steps become tasks),
and Apollo and Clay enrich, driven by Claude over MCP.

### Connectors (`internal/connectors`)

One interface per kind and a registry filled from the configuration; every
connector is optional. The registry reports its capabilities
(`GET /connectors`, `sales_connectors`, and `connectors` in `GET /state`), so a
missing connector hides its controls and the tools refuse with the setting
that is missing.

| Kind | Interface | Implementation |
| --- | --- | --- |
| CRM | push org, person, deal and note; list pipelines, stages, deals | Pipedrive (`internal/pipedrive`), plus the deal webhooks below |
| Enricher | `SearchPeople`, `EnrichPeople`, `EnrichCompany`, `Cost` | Apollo (`/mixed_people/api_search`, free; `/people/bulk_match`, ten a call, a credit each; `/organizations/enrich`), key in `x-api-key`. Clay: a routine is run (`POST /routines/{id}/run`) and its results polled, key in `clay-api-key`, the routines named in the settings |
| Mailbox | `Send`, `Replies(cursor)`, `Health`; the provider signs a mailbox in (`AuthURL`, `Exchange`) and opens it | Gmail: an internal Workspace OAuth app with `gmail.send` and `gmail.readonly`; replies through `history.list` from the mailbox's history id |
| Warm-up | `Register`, `Pause`, `Resume`, `Score` | MailReach (`X-Api-Key`; the Workspace is granted to MailReach once in its interface, so no mailbox password passes through the module) |
| LinkedIn | none | by decision: a sequence's LinkedIn steps are tasks in Actions |

Every client goes through one HTTP helper that redacts its secrets (an API
key, a client secret, an access or refresh token, also URL-escaped) from every
error; the tests of each connector run against an `httptest` server and check
that no secret reaches an error. A mailbox's refresh token is sealed with
AES-256-GCM under `AEMARKET_SECRET_KEY` (`internal/secretbox`) before it is
stored, never appears in a response (`token` is not part of the JSON), and a
failed send keeps its error with the token removed. `--dev-fake-connectors`
(loopback only) stands fakes in for every service in a local demo.

### Enrichment through Claude

`sales_enrich_company` fills a company's empty fields (head count, revenue,
industry, country, LinkedIn) by its domain; `sales_find_people` searches for
people at a company by titles and seniorities and returns candidates, each
marked when already on record, with the cost of enriching them — nothing is
written until the chosen ones go through `sales_import`; `sales_enrich_people`
fills the email, LinkedIn, title and level of people on record. Only empty
fields are filled, and each filled field records its provenance
(`provenance: {email: {source: apollo, at: 2026-12-01}}` on the person or the
company). Each spend is a record under `credits/`; the month's budget is
`enrichment.monthly_credits` (500 by default). A dry run says the cost and
calls nothing; a call past the budget is refused with the numbers ("this needs
3 credits and 1 of the month's 500 are left").

### Mailboxes and warm-up

The Mailboxes screen connects a Google Workspace mailbox: the consent opens in
a popup, returns to `GET /mailboxes/callback` (a one-time state bound to the
visitor, valid ten minutes) and the page tells the screen and closes. Each
mailbox shows its cap today and what it sent, its warm-up state and score
against the floor, and is paused, resumed or removed; pausing pauses its
warm-up.

The rules are pure (`pkg/sales/sequence.go`) and tested:

- **Daily cap**: `mail.daily_cap` (40), or the mailbox's own; a new mailbox
  ramps from `mail.ramp_start` (5) on the day it was connected, plus
  `mail.ramp_per_day` (3) each day after.
- **Ready**: not paused, signed in, and its warm-up score at least
  `mail.warmup_floor` (70) when it has one.
- **Choice**: the mailbox that wrote to the company before, so the
  conversation stays in one place — at its cap, the email waits for tomorrow
  rather than switch mailboxes; else the ready mailbox least used today, by
  address on a tie.

### Account sequences

A playbook (`playbooks/<id>.yaml`, edited in the UI as YAML that the server
checks as it is typed) is per company:

```yaml
name: Dream 100 — warm intro
applies_to: {segment: dream100}             # tier: 1, manual: true are optional
roles: [champion, technical, decision_maker] # who we work through, in order
steps:
  - id: intro
    send: email                 # email | linkedin_task | note; or wait: / switch:
    template: intro             # templates/intro.md
    when: {stage_at_least: connected}
  - id: wait1
    wait: 5d
  - id: follow
    send: email
    template: follow-up
    unless: {replied: true}
  - id: switch
    switch: next_role
    when: {any: [{no_reply_after: 10d}, {bounced: true}, {person_left: true}]}
on:
  replied: {stop: true, log: replied}
  meeting: {stop: true}
  signal: {relevance_at_least: 3, restart_at: intro, reason: "news"}
```

A template (`templates/<id>.md`) is a subject and a body with placeholders
(`{{first_name}}`, `{{name}}`, `{{title}}`, `{{company}}`, `{{domain}}`,
`{{sender_name}}`); the line with `{{personal}}` holds the paragraph written
for the person and is dropped when there is none. A placeholder the record
cannot fill is listed on the draft as missing. A template is approved by a
person; changing its text clears the approval.

`Advance` decides, given the playbook, the sequence's state
(`sequences/<company-id>.yaml`), the company's people, touches, signals and
drafts and the day; the executor (`internal/sequences`) applies its answer.
The edges, each in a table test:

- a playbook enrols the companies of its `applies_to` that are not parked and
  not in Pipedrive, on the next run; a company with nobody to work through is
  not enrolled until someone is added; a sequence can also be started by hand;
- the first person is the first in the switch order: by `roles` in order, the
  most senior first within a role (then by name), then everyone else by
  seniority; alumni, people who left, people tried before, people who answered
  no and people whose address bounced are skipped;
- paused and stopped sequences do not move;
- a meeting or a commercial answer at the company since the start stops the
  sequence (the hand-over follows); a reply of anyone there in the current
  round stops it, unless `on.replied.stop` is false;
- a running or finished sequence restarts at `on.signal.restart_at` in a new
  round when a signal of the company at least that relevant is dated after the
  start and the latest restart; a stopped one is a person's answer and never
  restarts;
- `unless` true skips a step; `when` false holds it, and the sequence says
  what it waits for;
- an email step makes one draft per round and waits for it: sent moves on
  (the next step counts from the day the email went), skipped moves on,
  waiting or approved holds; a person without an email skips the step;
- a wait moves on once its days have passed;
- a LinkedIn task holds until a touch of ours with the person is logged on or
  after the day it began (the task's button logs it);
- a person who left or whose address bounced skips straight to the next
  switch; a switch moves to the next person and back to the first step in a
  new round, and is logged with the person and the reason; nobody left
  finishes the sequence;
- past the last step the sequence is finished.

**Graph playbooks.** A playbook with `version: 2`, `people`, `schedule`,
`on_account` or a step with `linkedin`, `email`, `branch`, `goto`, `next`,
`after` or `thread` is a graph playbook: several people of the company at
once, each with their own position in a graph of steps, LinkedIn and email
mixed. Its rules, its checker and its views are in docs/design/crm.md,
"Outreach: branching multi-person sequences"; every playbook above keeps
working as written, and the checker accepts both kinds. The code is
`pkg/sales/sequence_graph.go` (the rules) and `sequence_check.go` (the
checker, which reports each problem with its line).

**Nothing is sent without approval.** A draft waits in Actions → "Approve and
send": the email as it will go, with a slot for the personal paragraph (Claude
may propose one with `sales_draft_propose`), "Approve and send", "Edit the
text" and "Skip". An approved draft goes at once when its mailbox's cap allows,
else on a later run. The one exception: a step marked `auto` whose template is
approved sends its fills without the queue, as long as nothing is missing,
nobody edited them and no paragraph was added — and still within the caps.
Every send is its own commit, with an `email` touch by the approver.

**Replies.** Every run reads each mailbox from its cursor and matches a
message to our email by its thread, else by its sender. A reply is logged as a
`replied` touch (the person's stage moves as with any touch) and stops the
sequence; a negative reply ("not interested", "unsubscribe" …) also excludes
the person from later switches; a bounce (from the mail system) and an
out-of-office (an automatic reply) are recorded on the sequence and the draft,
not as touches, so a person's stage never moves on an automatic message. A
bounce leads to the switch.

**Switching people** is explicit: the switch step, or by hand with a reason
(`sales_sequence_switch`, the Sequences screen), which skips the open drafts
to the previous person. Every decision — start, draft, skip, switch, restart,
reply, bounce, pause, resume, stop — is in the sequence's history with its
reason, shown on the Sequences screen and in the side panel.

**Map and Actions.** A company in a sequence carries `sequence` (playbook,
status, step, person, what it waits for), shown on the map's card and in the
side panel. Actions gains "Approve and send" and "LinkedIn tasks from
sequences", right after the hand-over; a person in either is not repeated in
a later group. The week ahead (`GET /sequences/plan`, `sales_sequence_plan`)
replays the coming days on a copy, as if nobody answered and each draft were
approved the day it is made.

### Pipedrive stage changes

Pipedrive's deal webhooks (v2 `change` with `data` and `previous`, or v1
`updated` with `current`) arrive at `POST /hooks/pipedrive`, with separate Basic authentication and guarded by the webhook's basic auth. For a deal handed over from
here, the company's `pipedrive` link gets `pipeline_id`, `stage_id`, `status`
and `stage_changed_at`, and the pipeline report is read again; other deals are
ignored.

## Progress

A stage is derived from touches, so any past week is re-derivable exactly:
`BuildProgress` replays the log to the end of each of the last weeks (twelve by
default) for a segment, or all of them, and gives per week the people and
companies by stage as the week ended, the week's activity (public touches,
reactions, requests sent and accepted, guest invitations and acceptances,
offers, replies, meetings, hand-overs — a hand-over counts in the week of its
`pushed_at`) and how many people moved up. With it come the segment now (the
company funnel from engaged to Pipedrive, research passes on schedule) and this
week's pace against `weekly_targets` in `sales.yaml`: what is done, the target,
and the share of it expected by today (working days begun, of five).

## Pipedrive (legacy)

Pipedrive stays only as the source of the read-only import into the CRM until
it is switched off. The interface no longer offers a push to Pipedrive and no
longer reads it for the pipeline tab; the REST push route below remains in the
code but nothing in the interface or the MCP tools calls it.

`AEMARKET_PIPEDRIVE_TOKEN` (an API token) and `AEMARKET_PIPEDRIVE_DOMAIN` (the
company subdomain, for links) switch the integration on. `AEMARKET_PIPEDRIVE_READONLY=1`
keeps it to reading — the dashboard works, the hand-over is refused — for a
demo or staging server pointed at the real account.

**Push** creates (or finds by exact name) the organisation, creates the chosen
people with their email, and a deal titled `<Company> — <deal_title_suffix>` in
the pipeline and stage of the company's category (`pipedrive.targets`), else
the general ones `sales.yaml` names (Pipedrive's default when it names none), with a note listing the company's signals and every touch. The ids are
written back to the company file; the company leaves the rotation as
`pipedrive`.

**The pipeline tab** (`GET /api/pipeline`, MCP `sales_pipeline`) reads the
CRM's own deals, not Pipedrive (`internal/service/crm_pipeline.go`): the CRM's
pipelines (an archived one only while open deals stand on it) and their working
stages, every deal except leads, each valued in the report currency (a closed
deal at the rate fixed at its close). These are mapped onto the report's inputs
and `pkg/sales` derives, pure:

- open pipeline value and count, weighted value (deal probability, else the
  stage's), and the open value thirty days ago — deals created before then that
  were still open then;
- new pipeline: value and count created in the last 30 days against the 30
  before, and per week for 12 weeks;
- won and lost per month for six months, the win rate over 90 days, the average
  days from creation to a win;
- churn: deals lost in the last 30 days with their reasons, and open deals past
  their expected close date;
- the forecast: open value and weighted value by expected close month (overdue,
  the next six months, later, undated);
- the stage of every pipeline: count, value, weighted value;
- movement: deals whose stage changed in the last seven days;
- the deals that came from the outreach ("Create deal", or a Pipedrive hand-over
  imported since) and where they stand now; every listed deal links its CRM
  page (`/crm/deals/<id>`).

Values in other currencies are converted with the `fx` table of `sales.yaml`
(units of the report currency per unit of the other); a currency missing from
it is counted at par and flagged.

## Access

GitHub and generic OIDC establish a principal. The repository's
`access/policy.yaml` maps provider identities to stable user IDs, administrators,
roles and bindings. Bootstrap administrators come from `AEMARKET_ADMINS`.
Admission requires a mapped user or a matching verified domain / GitHub
organization group. Every REST route and MCP tool enforces current view, edit
and admin permissions; approval requires admin and edit. The policy and review
are at `/api/access/policy` and `/api/access/review`. See [standalone design](standalone.md)
for the complete schema and sign-in rules. Recorded `by` values are user IDs.

Sessions are opaque cookies, encrypted at rest; state-changing API requests
with a cookie check Origin. A script calls the API with the bearer token of the
MCP sign-in instead ([MCP and REST](mcp.md)). MCP has its own OAuth server,
registration, PKCE and consent.
The service token alone accesses the data repository. No forwarded identity,
forwarded forge token or extension discovery document is used.

For local demos, `--dev-login <login>` grants admin and is loopback-only.

## HTTP surface

The UI is at `/`, REST at `/api/`, MCP at `/mcp`, health at `/healthz`.
The mailbox OAuth callback is `/api/mailboxes/callback`; the separately
Basic-authenticated Pipedrive callback stays at `/hooks/pipedrive`.

## Configuration

| Flag | Environment | What |
| --- | --- | --- |
| `--listen` | `AEMARKET_LISTEN` | the address, default `127.0.0.1:8790` |
| `--data-repo` | `AEMARKET_REPO` | the private data repository, HTTPS clone URL |
| `--data` | `AEMARKET_DATA` | where its clone lives (`<data>/sales`), default `data` |
| `--dev-login` | | a local demo without aeman (loopback only) |
| `--committer`, `--author-email` | `AEMARKET_COMMITTER`, `AEMARKET_AUTHOR_EMAIL` | the commits' committer and the authors' address (`{login}` replaced) |
| | `AEMARKET_GIT_TOKEN` | the server's credential for the data repository |
| | `AEMARKET_SESSION_KEY` | encrypts persisted sign-in sessions |
| | `AEMARKET_ADMINS` | comma-separated bootstrap principals |
| | `AEMARKET_GITHUB_CLIENT_ID/SECRET` | GitHub sign-in credentials |
| | `AEMARKET_OIDC_ISSUER`, `AEMARKET_OIDC_CLIENT_ID/SECRET` | generic OIDC sign-in |
| | `AEMARKET_OIDC_NAME`, `AEMARKET_OIDC_HOSTED_DOMAIN` | provider label and optional Google domain check |
| | `AEMARKET_AEMAN_URL` | optional header link to aeman |
| | `AEMARKET_PRODUCTS` | sibling products in the sidebar, JSON (deploy.md, "Sibling products") |
| | `AEMARKET_CORS_ORIGINS` | sibling products' origins that may read `/api/access` and `/api/crm/` |
| | `AEMARKET_PIPEDRIVE_TOKEN`, `AEMARKET_PIPEDRIVE_DOMAIN`, `AEMARKET_PIPEDRIVE_READONLY` | Pipedrive, below |
| | `AEMARKET_TZ` | the IANA time zone "today" is read in |
| `--sequence-interval` | `AEMARKET_SEQUENCE_INTERVAL` | how often the sequences run, default `5m` |
| `--dev-fake-connectors` | | fakes for every outside service: a local demo (loopback only) |
| | `AEMARKET_APOLLO_KEY`, `AEMARKET_CLAY_KEY` | the enrichers |
| | `AEMARKET_GOOGLE_CLIENT_ID`, `AEMARKET_GOOGLE_CLIENT_SECRET` | the OAuth client mailboxes sign in with |
| | `AEMARKET_SECRET_KEY` | seals the mailboxes' tokens (64 hex digits); without it no mailbox connects |
| | `AEMARKET_PUBLIC_URL` | public aemarket HTTPS origin |
| | `AEMARKET_MAILREACH_KEY` | the warm-up |
| | `AEMARKET_PIPEDRIVE_WEBHOOK_USER`, `AEMARKET_PIPEDRIVE_WEBHOOK_PASSWORD` | the basic auth of `POST /hooks/pipedrive`; without them the route is off |

## Code

`pkg/sales` is the pure domain (the touch → stage rules, quiet days, offer
reasons, the daily batch, the Pipedrive hand-over rule, the Apollo import
matcher, the progress and pipeline reports); `internal/store` the sales
layout and its cache over `pkg/platform/gitdb`, the clone and its sync;
`internal/service` the one set of actions; `internal/api` the REST
surface; `internal/mcptools` the `sales_*` tools; `internal/pipedrive` the
client; `pkg/platform/access` the access policy, and `pkg/platform/authn` the sign-in
question; `internal/connectors` the outside services and their fakes,
`internal/secretbox` the sealing of tokens, `internal/sequences` the executor; `internal/server` the routes; `web/` the UI. The server derives every
stage and list; the UI draws them and mirrors no rule, so a sales rule changes
in Go with its test and nowhere else.

## REST: `/api`

All bodies are JSON. Errors are `application/problem+json` like the board's.

| Route | What it does |
| --- | --- |
| `GET /api/access` | anyone signed in, a visitor without a seat included: what they may do and who they are, `{"read": true, "write": false, "login": "alice", "role": "viewer"}` (`role` is `admin`, `editor`, `viewer`, `reviewer` or empty); the policy itself stays admin-only (`/api/access/policy`) |
| `GET /api/state` | everything the UI draws: settings, companies, people, touches, signals, events, the derived fields and today's lists |
| `POST /api/companies`, `PATCH /api/companies/{id}`, `DELETE …` | create, edit, delete a company (delete also removes its touches and signals; its people become untracked) |
| `POST /api/companies/{id}/pass` | mark a pass made today: `{"research": true, "note": "…"}` or `{"people": true}` |
| `POST /api/companies/{id}/deal` | "Create deal": the hand-over into the CRM, `{"person_ids": […], "title": "…"}` |
| `POST /api/companies/{id}/push` | legacy hand-over to Pipedrive; the interface no longer calls it |
| `POST /api/people`, `PATCH /api/people/{id}`, `DELETE …` | create, edit, delete a person |
| `POST /api/people/{id}/move` | the person left: `{"company_id": …}` or `{"employer": "…", "title": "…"}`; without a tracked company they become alumni |
| `POST /api/touches`, `DELETE /api/touches/{id}` | log or undo a touch |
| `POST /api/signals`, `PATCH`, `DELETE /api/signals/{id}` | record, edit, delete a signal |
| `POST /api/events`, `PATCH`, `DELETE /api/events/{id}` | our events |
| `PATCH /api/settings` | thresholds, research rules, locale, report currency and FX, deal title suffix |
| `POST /api/import` | `{"csv": "…", "segment": "dream100", "tier": 1, "dry_run": true}` — Apollo company or people export; the dry run returns what would be created, updated or skipped. Optional columns `Segment`, `Tier`, `Tags` (`;`-separated), `Role`, `Notes` and `Source` override the request's segment and tier per row and fill the record's empty fields (tags are added, never removed). A person of the industry, science, foundation or community segment is linked to their employer only when it is already tracked; otherwise the employer is kept as text and no company is created |
| `GET /api/progress` | the progress report: `?segment=dream100&weeks=12` (no segment: all) |
| `GET /api/pipeline` | the pipeline report of the CRM's deals (`?refresh=1` is accepted and changes nothing: nothing is cached) |
| `GET /api/history` | `?company_id=…` or `?person_id=…` (`&weeks=26`): warmth and interest at the end of each week, with that week's touches and signals |
| `GET`, `POST /api/content`, `PATCH`, `DELETE /api/content/{id}` | content pieces made for targets (`?target=<id>` lists those made for one) |
| `GET /api/feedback`, `POST …`, `POST /api/feedback/{id}/replies`, `PATCH /api/feedback/{id}` | comments on the interface: list (`?status=`), create, reply, set the status (`{"status": "done", "reply": "…"}`) |
| `GET /api/connectors` | what is switched on |
| `POST /api/enrich/companies/{id}`, `POST …/enrich/find`, `POST …/enrich/people` | enrichment: `{"source": "apollo", "dry_run": true}`; find `{"company_id", "titles", "seniorities", "limit"}`; people `{"person_ids": […]}` |
| `POST /api/mailboxes/connect`, `GET …/mailboxes/callback` | edit: a mailbox's sign-in: `{"email": "…"}` answers the consent URL; Google returns to the callback. An editor connects a mailbox of their own (its owner is them); a mailbox already owned by someone else is refused (`403 notYourMailbox`) unless an admin connects it |
| `PATCH`, `DELETE /api/mailboxes/{id}` | edit: pause, resume, own cap, whether its synced threads are shared with the team by default (`{"paused": true, "daily_cap": 20, "share_threads": true}`), remove. An editor manages their own mailbox, an admin every one (`403 notYourMailbox` otherwise) |
| `POST /api/mailboxes/refresh` | admin: read the warm-up scores and health now |
| `GET`, `PUT`, `DELETE /api/playbooks/{id}`, `POST …/playbooks/check` | a playbook as YAML (`{"yaml": "…"}`); check validates without storing and answers `problem` (the first, as `line N: …`) and `problems` (each with its `line`) |
| `PUT`, `DELETE /api/templates/{id}`, `POST …/templates/{id}/approve` | a template (`{"subject", "body"}`) and its approval |
| `POST /api/sequences/{company}/start`, `/pause`, `/resume`, `/switch`, `/task-done` | `{"playbook"}`, `{"reason"}`, `{"person_id", "reason"}`, `{"person_id"}` (the person whose task is done in a graph sequence) |
| `GET /api/sequences/plan`, `POST …/sequences/tick` | the week ahead (`?days=7`); run the sequences now |
| `GET /api/drafts`, `PATCH …/drafts/{id}`, `POST …/drafts/{id}/approve`, `POST …/drafts/{id}/skip` | the drafts (`?status=`), edit (`{"subject", "body", "personal"}`), approve and send, skip |
| `POST /hooks/pipedrive` | Pipedrive's deal webhooks, basic auth, with separate Basic authentication |

## MCP

aemarket serves these tools at `/mcp` (stateless streamable HTTP), protected by
its own OAuth server. Each tool checks the caller's current application verbs:

- `sales_today` — today's batch and lists: who is ready to connect, who has a
  reason for an offer, who has gone quiet;
- `sales_research_batch` — the companies due for research with their people,
  the URLs already on record and the research rules from `sales.yaml`;
- `sales_add_signals` — record signals and appearances in bulk (duplicates by
  URL are skipped);
- `sales_mark_researched` — close the research pass for companies, with a note;
- `sales_find` — find companies and people by name, domain or LinkedIn;
- `sales_dossier` — one company or person with the whole timeline;
- `sales_import` — companies and people from Apollo (or anywhere) as JSON;
- `sales_log_touch` — log a touch a person describes ("I commented on X's post");
- `sales_update_person` — edit a person, or record that they left;
- `sales_progress` — how the outreach moves, week by week, and this week's pace;
- `sales_pipeline` — the pipeline report of the CRM's deals;
- `crm_create_deal_from_company` — "Create deal", the hand-over into the CRM
  under the same rule as the button (`company_id`, `person_ids`);
  `sales_push_to_pipedrive` stays as a deprecated alias that does the same and
  creates nothing in Pipedrive;
- `sales_actions` — today's prioritised to-do list (optionally one category);
- `sales_add_content`, `sales_content` — content pieces made for targets;
- `sales_feedback_list`, `sales_feedback_reply`, `sales_feedback_close` — the
  team's comments on the interface;
- `sales_connectors` — what is switched on;
- `sales_enrich_company`, `sales_find_people`, `sales_enrich_people` —
  enrichment within the monthly credit budget (dry runs first);
- `sales_sequences`, `sales_sequence_plan`, `sales_sequence_switch`,
  `sales_sequence_pause`, `sales_sequence_resume` — the sequences;
- `sales_drafts`, `sales_draft_propose` — the drafts waiting for approval, and
  the personal paragraph Claude writes into one. `sales_draft_approve` approves
  and sends one, for an admin who read the exact text and confirmed it.

The other operations of REST have tools too: [MCP and REST](mcp.md) lists them.

`sales_dossier` also returns the scores, the content pieces and the 26-week
score history.

A typical daily prompt: *"Process today's sales research batch."* The agent
calls `sales_research_batch`, searches the web for each company and its key
people within the rules, records what it finds with `sales_add_signals` and
closes each company with `sales_mark_researched`.
