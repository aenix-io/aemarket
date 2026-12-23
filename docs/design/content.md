# Content: articles, the AI editor queue and crossposting

Status: accepted design, 2026-12-17. Research behind it:
`docs/research/crossposting.md` (destinations, APIs, the UX of Buffer,
Typefully, Postiz and Mixpost) and `docs/research/k8s-blog.md` (the
Kubernetes blog's rules).

## Why

The owner writes the articles himself, has Claude edit and translate them,
and publishes each one in many places. Until now the editor was a tab of the
local projects dashboard (`~/projects/claude-dashboard`, `docs.py` and
`static/docs.js`), and publishing was a set of instructions for whichever
Claude session got the task. Three things go wrong with that:

- The accounts belong to whichever session publishes, so nothing remembers a
  channel, a token or a published post.
- Each network gets the same text pasted in, instead of a post written in that
  network's own format.
- The articles, the people they were written for and the deals they helped
  are kept apart, although the sales model is built on articles written for a
  person or a company.

Content becomes a section of aemarket. Articles live in aemarket. The
accounts and channels (LinkedIn, Mastodon, X, Facebook, YouTube, Telegram and
the rest) are connected to the service, not to any Claude session. Every
publication is a variant written for its destination. The owner's own Claude
still does the editing: it gets the tasks through the aemarket MCP or through
the projects dashboard.

## The section

Content is a top-level section of the left sidebar. Its horizontal tabs are:

- **Articles.** All articles, with their stage, language versions and
  publications.
- **Editor.** Opened from an article.
- **Posts.** Every publication variant, as a queue and as a calendar.
- **Videos.** YouTube uploads.
- **Channels.** Connected accounts. The tab is for admins.

The other sections are Dream 100, CRM, Outreach, Email campaigns and Forms.

## Model

All of the following are stored in the data repository, one file per record,
as in the rest of aemarket (`store.Change`, one commit per write). Binary
files go to the blob store (`AEMARKET_FILES_DIR`), and the records keep their
SHA-256.

### Article

`content/articles/<id>/article.yaml`:

| Field | Meaning |
|---|---|
| `id`, `title`, `slug` | `title` is taken from the first line of the main text when empty |
| `project` | the owner's project it belongs to (dream100, cozystack-articles…), for the link back to its roadmap |
| `stage` | `idea`, `draft`, `review`, `agent` (with Claude), `ready`, `published` (the dashboard's stages) |
| `langs` | the language versions: `ru`, `en`, and any other; each is a file next to the record, `<lang>.md` |
| `images` | file name in the Markdown (`img/01.png`) → blob SHA-256, size, type, alt text |
| `local` | the paths of the files in the owner's project folder, if the article came from there (`~/projects/x/y/article.ru.md`) — the sync bridge mirrors them |
| `for` | the people and companies the article is written for (ids from Dream 100 and the CRM); the article then appears on their record and in their actions as a reason to write |
| `comments` | comments on fragments: id, lang, quoted text, the text before it, comment text, author, time, resolved by and how |
| `tasks` | the Claude tasks of this article (below) |
| `publications` | one entry per destination where it is out: destination, account, URL, remote id, time, variant id |
| `hold_until_k8s` | set while a Kubernetes blog submission is pending; see "Kubernetes blog" |
| `updated_at`, `hash` per language | the hash of each text, for the editor's conflict check |

Each language text is `content/articles/<id>/<lang>.md`, Markdown as the
owner writes it. The editor saves the whole file. A save carries the hash the
editor started from. When the file has changed since then, the save is
refused with `409 textChanged`, and the editor shows the two versions side by
side so that nothing is overwritten unseen. Every save is a commit, so the
history of a text is the git log, and any earlier version can be shown and
restored.

### Variant (a post for one destination)

`content/posts/<yyyy>/<mm>/<id>.yaml`:

| Field | Meaning |
|---|---|
| `article_id` | optional: a post can stand alone (an announcement, a short note) |
| `destination`, `account_id` | `linkedin_page`, `linkedin_profile`, `linkedin_article`, `mastodon`, `x`, `facebook_page`, `youtube`, `telegram`, `bluesky`, `devto`, `hashnode`, `medium`, `habr`, `reddit`, `hn`, `opennet`, `aenix_blog`, `cozystack_blog`, `k8s_blog` |
| `lang` | the version of the article it is made from |
| `parts` | the text: one part for a single post, several for a thread; each part has text, media (blob, alt text), and for X at most one link |
| `fields` | the destination's own fields (table in "Destinations") |
| `first_comment` | where the destination allows it |
| `status` | `draft`, `needs_approval`, `approved`, `scheduled`, `publishing`, `published`, `failed`, `handed_off` (waiting for the owner to post by hand or finish in the browser) |
| `scheduled_at` | the time to publish; empty means "when approved" |
| `approved_by`, `approved_at`, `approved_hash` | the approval is of this exact text: any edit after it returns the variant to `needs_approval` |
| `checks` | the result of the destination's checks, each with `level` (`error` blocks, `warning` does not) and a message |
| `result` | remote id, URL, publish time, the error of the last attempt, attempts |
| `idempotency_key` | the same publish is never done twice, even after a retry or a restart |

A variant made from an article keeps `source_hash`. When the article changes
afterwards, the variant shows "the article changed since this was written"
with the action "rewrite from the article".

### Video

`content/videos/<id>.yaml`: the file (blob), title, description, chapters,
tags, category, language, privacy, `publish_at`, made for kids, the synthetic
media flag, thumbnail (blob), caption files per language (blobs), playlist,
Shorts, and the result (video id, URL, processing state). A video gets
variants like an article: its YouTube upload is one, and its announcement
posts in other networks are others.

### Account

`content/accounts.yaml`: id, destination, display name, handle and URL, the
owner login who connected it, scopes, token expiry, state (`ok`, `expiring`
within 7 days, `expired`, `revoked`), and a reference to the secret. Tokens,
app passwords, bot tokens and API keys never go to the data repository. They
are kept in the cluster secret `aemarket-content`, which the service writes
through the Kubernetes API with the same rights it already has. Locally they
are kept in a file next to the data, mode 600. A connector that needs a
browser instead of an API keeps its browser profile on the `aemarket-browser`
volume.

### Claude tasks

`content/tasks/<id>.yaml`: article, kind, lines (what to do, in the owner's
words or generated from the comments), the comment ids it covers, status
(`queued`, `taken`, `done`, `cancelled`), who took it, the session or agent
name, the time, and the answer note.

The kinds are those of the dashboard, kept as they are:

- `comments`: apply the comments.
- `translate`: to a language, or retake an existing translation.
- `draft`: write a draft from wishes.
- `opennet`: an OpenNet news item.
- `announce`.
- `variants`: write the posts for chosen destinations.
- `video_meta`: title, description and chapters from a transcript.
- `sync_local`: copy the versions kept only in the owner's files into
  aemarket ("Sync from the folder" in the editor), finding a file whose
  project folder moved into a group folder.

A task is delivered in two ways, and the first one to take it wins:

1. **MCP.** The owner's Claude, wherever it runs with the aemarket MCP
   connected, sees the queue with `content_tasks`. It takes a task with
   `content_take`, reads with `content_get`, writes with `content_put` (with
   the hash, so a parallel edit by the owner is never overwritten), answers
   comments with `content_resolve`, and closes with `content_done`.
2. **The projects dashboard.** The dashboard (`claude-dashboard` on the
   owner's machine) polls `GET /api/content/tasks?status=queued` with a
   token. It sends a task into the project's Claude session exactly as it
   does today, a file plus one line, and marks it taken. The session then
   works through the same MCP tools, or on the local mirror files, which the
   bridge syncs back.

While a task is taken, the article's stage is `agent`. The editor shows who
has it, and the owner can keep editing. A text written by Claude arrives as
an ordinary save with its own commit, by `claude:<session>`, so the owner can
see the change as a diff and undo it.

## The editor

The editor is a port of the dashboard's editor, with what the owner chose
there kept:

- **Raw Markdown, as in Sublime.** Every service character is shown and
  nothing is formatted. Images are the one exception: they are shown at once
  under their line.
- **Saving.** The text saves itself a moment after typing stops. A save that
  meets a newer text is refused, as above.
- **Versions.** The language versions sit side by side or one at a time.
- **Comments.** The owner selects a fragment, writes a comment, and sends
  some or all of the comments to Claude in one task. Resolved comments show
  how they were resolved.
- **Buttons.** Send comments, Translate, Draft, OpenNet news, Write the posts,
  Publish. Each one creates a task or opens the publish panel.
- **Images.** The owner pastes or drops them, and each goes to the blob store
  under the next free `img/NN.ext`. Alt text is asked for on the spot,
  because most destinations require it.
- **Readiness.** The owner's text rules that a program can check are listed
  under the text as findings, not fixes: an image without alt text, a
  heading level the destination does not take, a title longer than a
  destination allows, the words the global rules forbid. The owner decides
  what to change.

## Publishing

The publish panel of an article lists the destinations with a checkbox each,
grouped as Networks, Blogs and sites, Video, and By hand. For each chosen
destination it creates a variant in `draft`. "Write the posts" sends one
`variants` task, so Claude writes every variant in the native format of its
destination. The rules of each destination go into the task text from the
same table the checks use.

### The composer

The composer is modelled on Typefully and Buffer:

- **Original and versions.** The original text sits on the left, with a tab
  per destination. "Reset from the original" rewrites a version from the
  original.
- **Preview.** A live preview draws each destination's look: LinkedIn's
  "…see more" cut at about 210 characters, the X and Bluesky thread cards,
  the Telegram message, the YouTube page.
- **Counters.** They count in each destination's own units: X counts a URL as
  23, Bluesky counts graphemes, Mastodon uses the instance's
  `max_characters`. The backend checks with the same rules, which live in one
  Go package.
- **Threads.** Splitting is manual or by paragraph, and each part shows its
  own count.
- **Media.** Each image or video carries alt text and a per-destination crop
  preview: 1.91:1 and 4:5 for LinkedIn, 16:9 for X.
- **Other fields.** The first comment, the time, and the account.
- **Approval.** The owner reviews the exact text and presses Approve.
  Publishing in the owner's name is allowed only after he approves the text.
  An approved variant publishes at its time.
- **Cost.** X charges per post, so the composer shows the X price before
  approval.
- **Duplicates.** When two variants for different X accounts are too similar,
  the check names it, because X forbids near-identical posts across accounts.

The **Posts** tab shows every variant in two views:

- a queue grouped by day;
- a week and month calendar with the posting slots, where dragging a variant
  reschedules it.

Filters work by destination, account, status and article. A failed variant
shows the destination's error in plain words and offers Retry. An expired
account shows Reconnect.

### The publisher loop

`RunContent` runs every minute. It works through approved variants whose time
has come, publishes each through its connector with its idempotency key,
records the result, and adds the URL to the article's publications. Every
step is a commit.

Retries are kept within limits:

- A temporary error (network, 5xx, rate limit) is retried with backoff,
  following `Retry-After`, up to 5 times.
- A permanent error (4xx, a rejected media file, an expired token) stops the
  variant as `failed`, with the reason.
- An expired token also marks the account `expired`, and the bell tells the
  owner.

Seven days before a token expires, the bell and the Channels tab ask for a
reconnect. LinkedIn tokens without a refresh token last 60 days.

### Connectors

There are three types of connector, as the research recommends.

1. **API.** The backend publishes with the stored credentials:
   - LinkedIn posts for the page and the profile;
   - Mastodon, X, Facebook Page, YouTube, Telegram, Bluesky, dev.to and
     Hashnode;
   - the Git sites below.
2. **Browser.** A Chromium controlled by Playwright runs in its own
   deployment, `aemarket-browser`, in the stand's namespace, with a
   persistent profile per account on a volume. It publishes in the
   destination's own editor and records a screenshot of every step.
   - The owner logs in once per account through a view of that browser
     (noVNC behind aemarket's own sign-in, admins only). The session then
     stays with the service.
   - The destinations are LinkedIn articles and newsletters, Medium through
     its import tool, Habr, and OpenNet.
   - Habr stops at the publication settings screen. The variant becomes
     `handed_off`, and the owner chooses hubs and tags and presses "Publish"
     himself in the same browser view; this follows his rule for Habr.
   - OpenNet stops before sending the form, and the owner sends it.
3. **Handoff.** For Reddit (its API needs approval) and Hacker News (its
   rules forbid automated posting), the service prepares the final text and a
   prefilled submit link. The owner posts by hand and pastes the URL back,
   which marks the variant published.

### Git sites

The aenix.io and cozystack.io blogs are Hugo sites in Git. Their variant
holds a page bundle: `index.md` with the front matter of the site's
`CLAUDE.md` rules, plus the images.

- **aenix.io** (`aenix-io/aenix.io`, our own repository): the connector
  pushes a branch with the bundle and opens a PR. It merges after CI is
  green, the same rule as for our own repositories.
- **cozystack.io** (`cozystack/website`, an upstream repository): the
  connector prepares the branch in the owner's fork. It opens the PR only
  after the owner approves the PR text in the composer, since the PR text is
  part of the variant.

The Git credential for these is a GitHub App or token kept in
`aemarket-content`, with access only to these repositories.

### Kubernetes blog

The `k8s_blog` destination follows `docs/research/k8s-blog.md`. Its variant
produces:

- **The bundle.** `content/en/blog/_posts/<YYYY>/<slug>/index.md` and its
  images, with front matter `layout: blog`, `title` in title case,
  `draft: true`, `slug`, and `author: >` as `[Name](github link)
  (Company)`. It has no `date`, and no `canonicalUrl` unless the post is an
  allowed mirror.
- **The checks.** All the checkable rules of the research's last section:
  - the post is in English and published nowhere else;
  - it promotes no product;
  - headings start at `##`;
  - no note or caution boxes;
  - images through `figure` with alt text;
  - relative kubernetes.io links;
  - no "Further reading" section;
  - and the rest.
- **The PR text.** Written by their template, stating that AI tools helped
  prepare the text, as the Kubernetes AI policy requires. The commit carries
  no AI trailer, as that policy forbids, and its message is the owner's own:
  the composer asks him to write it.
- **The pitch.** A draft message for the #sig-docs-blog Slack channel, for the
  owner to post himself.

The connector pushes the branch to the owner's fork of `kubernetes/website`
and opens the draft PR only after the owner approves. After merge, a second
small PR sets the `date`; the composer prepares it when the editors agree on
the date.

While a Kubernetes blog submission is pending, the article has
`hold_until_k8s`. Every other variant of the article that carries its text is
blocked with the check "the Kubernetes blog takes only posts published
nowhere else". Short announcements that only link to the article are not
blocked. When the post is out on kubernetes.io, the hold is lifted, and the
other variants of the article get the canonical URL of the kubernetes.io
post.

### Destinations

The variant fields, the limits and the owner's one-time actions per
destination are those of `docs/research/crossposting.md`, "What our
publisher must support", and are implemented from that table. The checks
there are errors when the destination refuses the post. They are warnings
when the post merely reads worse: a LinkedIn post without a line before "see
more", or a link in more than one part of an X thread.

## Syncing with the projects folders

The owner's rule says every article lives in its project folder and is
listed in the project's roadmap. The bridge keeps both worlds:

- **Import.** `aemarket content import` reads the "Статьи" sections of
  `~/projects/*/BACKLOG.md` and the dashboard registry
  (`~/.claude-dashboard/docs.json`). It brings in every article with its
  versions, images, comments and publications, and records `local` paths. It
  is idempotent.
- **Sync.** The projects dashboard runs `aemarket content sync` every
  minute. A text changed in aemarket is written to the local file. A local
  file changed since the last sync is saved to aemarket with the base hash.
  When both changed, the local one is kept as `<file>.local-<time>.md`, and
  the article gets a comment that names the conflict. Nothing is lost.
- **The dashboard.** Its "Статьи" tab opens the aemarket editor for an
  article that is already in aemarket.

## MCP

The tools:

- `content_articles`, `content_get`, `content_put`, `content_comment`,
  `content_resolve`;
- `content_tasks`, `content_take`, `content_done`;
- `content_variants`, `content_variant_put`, `content_checks`;
- `content_video_put`.

The section's other operations have tools too, listed in
[MCP and REST](mcp.md). Publishing is `content_variant_publish`: approving needs
an admin and the hash of the exact text they read, and every outward step runs
only with `confirmed: true`, after the user agreed.

## REST

Everything is under `/api/content/`:

- articles and their versions;
- comments, tasks, variants, the approval, the calendar, videos and accounts;
- the OAuth connect and callback for each API destination;
- the browser-view session.

The rights are those of aemarket: `view` reads, `edit` writes articles and
variants, `admin` connects accounts. Approval needs `edit`, and the approver
is recorded.

## Not in this design

- **Analytics.** Likes, views and reposts are read back where the API gives
  them, through the stored remote id. This is a later step.
- **Generated images.** Not included.
