# Crossposting from aemarket: destinations, native formats and publisher requirements

This document is the specification input for the crossposting publisher in
aemarket (Go backend, React UI, data stored in a git repository). It collects,
from primary sources where they exist, what each destination requires so that
the service itself holds the accounts and publishes each piece in the format
that the destination treats as native, not as a pasted link.

Sources were read on 2026-12-17 unless a line says otherwise. Every fact carries
a source key from the table below. Facts marked **(secondary)** come from
third-party write-ups because the primary page was unavailable or silent; they
must be confirmed on the first live run. Nothing was signed up for and nothing
was posted while preparing this document.

## Sources

| Key | Source |
|---|---|
| [LI-POSTS] | https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/posts-api (version li-lms-2026-11, page updated 2026-05-13) |
| [LI-LITTLE] | https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/little-text-format (updated 2025-10-16) |
| [LI-IMG] | https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/images-api (updated 2026-06-24) |
| [LI-MULTI] | https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/multiimage-post-api (updated 2026-04-30) |
| [LI-VID] | https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/videos-api (updated 2026-03-02) |
| [LI-DOC] | https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/documents-api (updated 2026-06-24) |
| [LI-SCHEMA] | https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/post-api-schema |
| [LI-REVIEW] | https://learn.microsoft.com/en-us/linkedin/marketing/community-management-app-review |
| [LI-ACCESS] | https://learn.microsoft.com/en-us/linkedin/marketing/increasing-access |
| [LI-FAQ] | https://learn.microsoft.com/en-us/linkedin/marketing/lms-faq |
| [LI-REFRESH] | https://learn.microsoft.com/en-us/linkedin/shared/authentication/programmatic-refresh-tokens (updated 2025-10-08) |
| [LI-SHARE] | https://learn.microsoft.com/en-us/linkedin/consumer/integrations/self-serve/share-on-linkedin |
| [X-PRICE] | https://docs.x.com/x-api/getting-started/pricing |
| [X-CAP] | https://docs.x.com/x-api/fundamentals/post-cap |
| [X-CREATE] | https://docs.x.com/x-api/posts/create-post |
| [X-RATE] | https://docs.x.com/x-api/fundamentals/rate-limits |
| [X-MEDIA] | https://docs.x.com/x-api/media/quickstart/media-upload-chunked |
| [X-AUTO] | https://help.x.com/en/rules-and-policies/x-automation (page refused automated fetch on 2026-12-17; wording taken from search snippets of this page) |
| [MA-STATUS] | https://docs.joinmastodon.org/methods/statuses/ |
| [MA-MEDIA] | https://docs.joinmastodon.org/methods/media/ |
| [MA-POSTING] | https://docs.joinmastodon.org/user/posting/ |
| [MA-RATE] | https://docs.joinmastodon.org/api/rate-limits/ |
| [BS-LEX] | `bluesky-social/atproto` on `main`, `packages/api/lexicons/app/bsky/feed/post.json`, `embed/images.json`, `embed/video.json`, `embed/external.json` (read 2026-12-17) |
| [BS-POSTS] | https://docs.bsky.app/docs/advanced-guides/posts (now redirects to bsky.network) |
| [BS-RATE] | https://docs.bsky.app/docs/advanced-guides/rate-limits (redirect target returned no body on 2026-12-17; numbers below are secondary) |
| [FB-POSTS] | https://developers.facebook.com/docs/pages-api/posts (Graph API v27.0) |
| [FB-FEED] | https://developers.facebook.com/docs/graph-api/reference/page/feed/ (v27.0) |
| [FB-ACCESS] | https://developers.facebook.com/documentation/development/graph-api/overview/access-levels and https://developers.facebook.com/docs/development/release/tech-providers/ |
| [YT-INSERT] | https://developers.google.com/youtube/v3/docs/videos/insert |
| [YT-VIDEOS] | https://developers.google.com/youtube/v3/docs/videos (resource field limits) |
| [YT-QUOTA] | https://developers.google.com/youtube/v3/determine_quota_cost |
| [YT-AUDIT] | https://developers.google.com/youtube/v3/guides/quota_and_compliance_audits |
| [YT-REV] | https://developers.google.com/youtube/v3/revision_history |
| [YT-CHAPTERS] | https://support.google.com/youtube/answer/9884579 |
| [YT-SHORTS] | https://support.google.com/youtube/answer/15424877 |
| [G-VERIFY] | https://support.google.com/cloud/answer/13464323 (when verification is not needed) and https://support.google.com/cloud/answer/10311615 (testing status, 7-day tokens) |
| [TG-API] | https://core.telegram.org/bots/api (Bot API 10.5, 2026-11-22) |
| [TG-CHANGES] | https://core.telegram.org/bots/api-changelog |
| [TG-FAQ] | https://core.telegram.org/bots/faq |
| [FOREM] | https://developers.forem.com/api/v1 |
| [MEDIUM] | https://github.com/Medium/medium-api-docs and https://help.medium.com/hc/en-us/articles/213480228 |
| [HN-CHANGELOG] | https://hashnode.com/changelog/2026-05-13-graphql-api-paid-access and https://hashnode.com/changelog/2026-06-11-introducing-hashnode-pro |
| [HABR] | https://habr.com/en/docs/help/api |
| [REDDIT] | r/redditdev announcement "Introducing the Responsible Builder Policy", 2025-11-11 (read through a mirror; the official support page was not retrievable) |
| [HN-API] | https://github.com/HackerNews/API |
| [HN-GUIDE] | https://news.ycombinator.com/newsguidelines.html |
| [POSTIZ] | https://github.com/gitroomhq/postiz-app (README) |
| [MIXPOST] | https://mixpost.app/features and https://github.com/inovector/mixpost |
| [BUFFER] | https://buffer.com/publish, https://support.buffer.com/articles/managing-and-approving-draft-posts-57li7M8tDA, https://buffer.com/resources/new-buffer-composer/ |
| [TYPEFULLY] | https://typefully.com/changelog |
| [HOOTSUITE] | https://hootsuite.com/platform/social-media-approval-tool, https://www.hootsuite.com/whats-new/filter-by-approver-in-planner |
| [PUBLER] | https://publer.com/blog/auto-comment-share-delete-posts-by-performance/ |

## Summary table

| Destination | Connector | Who holds the account | Owner action before the first post | Cost |
|---|---|---|---|---|
| LinkedIn, company page | API (Posts API, Community Management API) | OAuth token of a page administrator, stored by the service | Create a LinkedIn developer app, pass Development tier review, upgrade to Standard tier within 12 months | Free |
| LinkedIn, personal profile | API (same app, `w_member_social`) | OAuth token of the member | Authorize once; re-authorize every 60 days unless the app has refresh tokens | Free |
| LinkedIn articles and newsletters | Browser task | Service-held browser session of the member | Log in once in the service's browser profile | Free |
| Mastodon | API | Per-instance OAuth token | Authorize on each instance | Free |
| X | API (v2) | OAuth 2.0 user token with refresh | Create an X developer app, buy credits | Pay per request |
| Facebook Page | API (Graph API) | Long-lived Page access token | Create a Meta Business app; app review only if pages outside the owner's business are used | Free |
| YouTube | API (Data API v3) | Refresh token of the channel owner or manager | Create a Google Cloud project, set the consent screen to "In production" | Free within quota |
| Telegram channel | API (Bot API) | Bot token; bot is a channel administrator | Create a bot in @BotFather, add it to the channel as an administrator | Free |
| Bluesky | API (AT Protocol) | App password or OAuth session | Create an app password | Free |
| dev.to | API (Forem) | Personal API key | Generate an API key | Free |
| Medium | Browser task (Medium import) | Service-held browser session | Log in once | Free |
| Hashnode | API (GraphQL), paid | Personal access token on a Pro account | Buy Hashnode Pro, generate a token | About $5–7 per month |
| Habr | Browser task, stops at the publication settings screen | Owner's Habr session | Log in once; the owner fills hubs and tags and presses "Publish" | Free |
| Reddit | Prefilled submit link (API only after Reddit approves the app) | Owner submits by hand | None for the link; an access request for the API | Free |
| Hacker News | Prefilled submit link | Owner submits by hand | None | Free |

## LinkedIn

### Products, scopes and review

LinkedIn exposes posting through two scopes. `w_member_social` lets an app post,
comment and like on behalf of the authenticated member. `w_organization_social`
does the same for a company page, and only works when the authorizing member
holds the `ADMINISTRATOR`, `DIRECT_SPONSORED_CONTENT_POSTER` or `CONTENT_ADMIN`
role on that page [LI-POSTS]. Reading back a member's own posts requires
`r_member_social`, which is restricted to approved partners [LI-POSTS].

The self-serve product "Share on LinkedIn" grants `w_member_social` and is
enough for a personal profile [LI-SHARE]. Company pages require the Community
Management API, which LinkedIn grants after review:

- The API is available only to registered legal organizations for commercial
  use. The application needs a verified business email (personal addresses fail
  vetting), the organization's legal name, registered address, website and
  privacy policy, and the app must be verified by the LinkedIn Page of the same
  organization [LI-REVIEW].
- Development tier access can be requested only from a new developer app that
  has no other API product. A rejected app cannot re-apply; a new app must be
  created [LI-REVIEW], [LI-FAQ] (secondary for the "no other product" rule,
  which appeared in a search snippet of [LI-FAQ]).
- Development tier limits: 500 API calls per app per 24 hours, 100 calls per
  member per 24 hours, no `BATCH_GET`, no social-action webhooks [LI-ACCESS].
  That is enough for a publisher that posts a few times a day.
- The app must upgrade to Standard tier within twelve months or lose access.
  Standard tier requires a screen recording of the working app and a valid
  privacy policy [LI-FAQ], [LI-REVIEW].
- The Community Management API product also carries `w_member_social`,
  `r_member_postAnalytics` and organization analytics scopes [LI-ACCESS], so one
  approved app covers both the company page and the personal profile.

LinkedIn does not publish a review duration.

### Tokens

Access tokens live 60 days. Programmatic refresh tokens (365 days, fixed from
the first consent) are issued only to approved Marketing Developer Platform
partners; when the refresh token expires the member must authorize again
[LI-REFRESH]. Tokens can reach 1000 characters [LI-REFRESH]. With the self-serve
product only, the service must ask the owner to re-authorize every 60 days, so
the UI needs an expiry warning.

### Request format

All calls go to `POST https://api.linkedin.com/rest/posts` with headers
`Linkedin-Version: YYYYMM` and `X-Restli-Protocol-Version: 2.0.0`. Version
202601 sunsets on 2027-01-15, so the connector must pin a recent version and
have a yearly bump [LI-POSTS].

Organic content types available through the API: text, single image, video,
document, article (link card), multi-image (2–20 images), poll, celebration.
Carousels are sponsored-only [LI-POSTS], [LI-MULTI], [LI-SCHEMA].

| Element | Limit | Source |
|---|---|---|
| Commentary | Length limit enforced with `FIELD_LENGTH_TOO_LONG`; the LinkedIn composer allows 3,000 characters **(secondary for the number)** | [LI-POSTS] |
| Reserved characters | `| { } @ [ ] ( ) < > # \ * _ ~` must be backslash-escaped in plain text, even outside mentions | [LI-LITTLE] |
| Mention | `@[Exact Name](urn:li:organization:123)` or `urn:li:person:…`; the text must match the entity name, case-sensitive; organizations need the full name, members any part of it | [LI-POSTS], [LI-LITTLE] |
| Hashtag | `#word` or `{hashtag|\#|word}` | [LI-LITTLE] |
| Image | fewer than 36,152,320 pixels; JPG, PNG, GIF (up to 250 frames); alt text up to 4,086 characters, under 120 recommended | [LI-IMG] |
| Multi-image | 2–20 images, organic only | [LI-MULTI] |
| Video | MP4, 3 s – 30 min, 75 KB – 500 MB per the spec page, upload API accepts up to 5 GB; multipart in 4 MB parts; one English SRT caption file; optional thumbnail | [LI-VID] |
| Document | PDF, PPT, PPTX, DOC, DOCX; up to 100 MB and 300 pages | [LI-DOC] |
| Article (link card) | LinkedIn does not scrape URLs for API posts; the caller must supply `title`, `description` and a `thumbnail` image URN uploaded through the Images API | [LI-POSTS] |

### Articles and newsletters

The Posts API "article" content type is a link card to an external URL
[LI-POSTS]. No documented endpoint creates a LinkedIn long-form Article or a
newsletter edition; none appears in the Posts, Shares or Community Management
documentation read for this study. Long-form LinkedIn publishing therefore needs
a browser task.

### What a native LinkedIn post looks like

A native post is text-first: a hook in the first two lines (the feed truncates
after them), short paragraphs, a few hashtags at the end, and media uploaded to
LinkedIn rather than a link card. A PDF uploaded as a document renders as a
swipeable carousel and is the organic substitute for the sponsored-only carousel
type. The common practice is to keep the external link out of the post body and
put it in the first comment; the connector can create that comment through the
Social Actions API with the same `w_*_social` scope [LI-POSTS] (the first-comment
reach effect itself is industry folklore, not a documented rule).

### Risks

LinkedIn can revoke tokens at any time for technical or policy reasons and
expects the app to fall back to the login screen [LI-REFRESH]. Browser
automation of linkedin.com (for articles) is against LinkedIn's user agreement
and is the step most likely to trigger a session challenge; keep it to
low-frequency, owner-confirmed runs.

## Mastodon

Mastodon has no central developer program. The service registers an OAuth
application on each instance through the instance API, the owner authorizes it,
and the token carries `write:statuses` and `write:media` [MA-STATUS],
[MA-MEDIA]. Tokens do not expire by default.

| Element | Limit | Source |
|---|---|---|
| Text | 500 characters by default; instances may differ, so the connector must read `GET /api/v2/instance` → `configuration` | [MA-POSTING], [MA-MEDIA] |
| Links | every URL counts as 23 characters | [MA-POSTING] |
| Mentions | only the username part counts, not the domain | [MA-POSTING] |
| Images | PNG, JPG, HEIF, WEBP, AVIF; up to 16 MB each, 4 per post, downscaled to 8.3 MP | [MA-POSTING] |
| Video / audio | one per post, up to 99 MB | [MA-POSTING] |
| Alt text | `description` field on upload; about 1,500 characters **(secondary)** | [MA-MEDIA] |
| Content warning | `spoiler_text`; collapses the body and marks media sensitive | [MA-STATUS], [MA-POSTING] |
| Poll | up to 4 options, 25 characters each, 5 min – 7 days; not combinable with media | [MA-POSTING], [MA-STATUS] |
| Threads | `in_reply_to_id` pointing at the previous status | [MA-STATUS] |
| Scheduling | `scheduled_at` at least 5 minutes ahead | [MA-STATUS] |
| Idempotency | `Idempotency-Key` header, kept for 1 hour | [MA-STATUS] |
| Rate limits | 300 requests per 5 minutes per account; media upload 30 per 30 minutes | [MA-RATE] |

Large media are processed asynchronously: the upload returns 202 and the client
polls `GET /api/v1/media/:id` until it returns 200 [MA-MEDIA].

Native format on Mastodon means plain text without markup, hashtags in
CamelCase (screen readers read them word by word), alt text on every image, a
content warning only where the community expects one, and a thread rather than
a truncated post for longer material. Each instance fetches link previews
itself, so the link card is built from the page's Open Graph tags. Instance
rules differ; automated accounts are usually expected to set the "bot" flag,
which does not apply to a person posting through a scheduler.

## X (Twitter)

### Access and cost

X sells API access on a pay-per-use basis with no subscription: credits are
bought in advance and deducted per request [X-PRICE]. The prices published on
2026-12-17:

| Operation | Price | Source |
|---|---|---|
| Create a post | $0.015 | [X-PRICE] |
| Create a post that contains a URL | $0.200 | [X-PRICE] |
| Read a post | $0.005 per post returned | [X-PRICE] |
| Own reads (own posts, followers) | $0.001 per resource | [X-PRICE] |

The page states no free tier; new paying users may receive $20 in credits
after the first purchase [X-PRICE]. Reads are capped at 3 million per monthly
billing cycle; no posting cap is stated [X-CAP]. Legacy Basic ($200/month) and
Pro tiers are closed to new sign-ups **(secondary)**. Quote posts require an
Enterprise plan [X-CREATE].

A thread of eight posts without links costs $0.12; the same thread with a link
in every post costs $1.60. The link therefore belongs in one post only.

### Auth and limits

Posting uses an OAuth 2.0 user token with scopes `tweet.read`, `tweet.write`,
`users.read`, plus `offline.access` for a refresh token and `media` for uploads
[X-CREATE]. The service holds the refresh token and rotates access tokens.

| Element | Limit | Source |
|---|---|---|
| Text | 280 characters unless the account has X Premium (long posts up to 25,000 characters for Premium **(secondary)**) | [X-CREATE] |
| Media per post | the API accepts 1–20 media IDs: up to 20 photos, or 1 GIF, or 1 video (the 20-photo figure is new and must be verified on the first live post) | [X-CREATE] |
| Image | 5 MB | [X-MEDIA] |
| GIF | 15 MB chunked | [X-MEDIA] |
| Video | 20 min / 512 MB; Premium 6 h / 16 GB; chunked upload in 8 MB parts via `/2/media/upload/initialize`, `/append`, `/finalize`, then poll status | [X-MEDIA] |
| Subtitles | 1 MB | [X-MEDIA] |
| Alt text | `POST /2/media/metadata`, 1,000 characters | [X-MEDIA], [X-RATE] |
| Poll | 2–4 options of 1–25 characters, 5–10,080 minutes | [X-CREATE] |
| Threads | `reply.in_reply_to_tweet_id` on each following post | [X-CREATE] |
| Rate limits | `POST /2/tweets`: 100 per 15 min per user, 10,000 per 24 h per app; media upload 500 per 15 min per user | [X-RATE] |

### Native format and risks

A native X post is short, has no link in the first post of a thread, and
carries uploaded media. Long material becomes a thread or, on Premium, a long
post. X's automation rules forbid posting duplicative or substantially similar
content on one account or across several accounts the user operates, and the
penalty ranges from search filtering to suspension [X-AUTO]. Scheduling posts
is allowed; posting the same text from the company and the personal account is
not, so the variants for the two accounts must differ in substance.

## Facebook Page

### App, permissions and review

Publishing goes through the Graph API (v27.0 on 2026-12-17) with a Page access
token obtained through Facebook Login by someone who can perform
`CREATE_CONTENT`, `MANAGE` and `MODERATE` tasks on the Page [FB-POSTS]. The
reference lists `pages_manage_posts`, `pages_read_engagement` and
`pages_show_list` as required [FB-FEED]; video needs `publish_video`
[FB-POSTS].

Business apps receive Standard Access to all permissions automatically, and
Standard Access works for people who have a role on the app. Advanced Access,
needed when people without a role on the app grant permissions, requires App
Review and Business Verification [FB-ACCESS]. For aemarket, which posts only to
Ænix's own pages with the owner as app administrator, Standard Access should be
sufficient; this has to be confirmed in the app dashboard because Meta does not
state it for `pages_manage_posts` explicitly. A Page token derived from a
long-lived user token does not expire (Meta access-token guide; **secondary**,
not re-read for this study).

### Request format

| Element | Detail | Source |
|---|---|---|
| Text or link post | `POST /{page-id}/feed` with `message` and/or `link` | [FB-FEED] |
| Photo | `POST /{page-id}/photos` with `url` (or multipart) | [FB-POSTS] |
| Multi-link post | `child_attachments`, 2–5 items (up to 10 with `multi_share_optimized`) | [FB-FEED] |
| Scheduling | `published=false` plus `scheduled_publish_time`; the guide says 10 min – 30 days, the reference says 10 min – 75 days | [FB-POSTS], [FB-FEED] |
| Link preview override | `name`, `description`, `picture` or `thumbnail` only for links the Page owns; check `ownership_permissions{can_customize_link_posts}` first | [FB-FEED] |
| Video | separate Video API, `publish_video` | [FB-POSTS] |

Native format on Facebook is a text post with uploaded photos or a native
video; link posts render a preview from the page's Open Graph tags, which can
be overridden only for domains owned by the Page.

## YouTube

### How the service holds the channel

The channel is authorized once by its owner or a manager (for a Brand Account,
a manager of the Brand Account) through a Google Cloud OAuth client owned by the
service. The service stores the refresh token, so the channel belongs to the
crossposting service and not to any particular agent session. Uploads need the
`youtube.upload` scope (or `youtube`, `youtube.force-ssl`) [YT-INSERT];
captions need `youtube.force-ssl`.

Consent screen status matters:

- In "Testing" status, authorizations and refresh tokens expire after seven
  days, and the app is limited to 100 test users [G-VERIFY].
- Verification is not mandatory for apps used by fewer than 100 users, for
  internal apps of a Google Workspace organization, or for personal-mode apps
  [G-VERIFY]. aemarket qualifies; the owner will see the "unverified app" warning
  during consent, once.
- Since 2026-11-02, videos uploaded through `videos.insert` from unverified API
  projects are no longer restricted to private viewing; the 2020 rule is
  reversed [YT-REV], [YT-AUDIT]. An unset `status.privacyStatus` now defaults to
  `public` for most accounts [YT-REV].

### Quota

Since 2026-06-01 `videos.insert` and `search.list` have their own quota
buckets, each 100 calls per day at 1 unit per call; all other methods share
10,000 units per day [YT-REV], [YT-QUOTA], [YT-INSERT]. More quota requires the
audit and quota extension form, with no stated turnaround [YT-AUDIT].

| Call | Cost (units) | Source |
|---|---|---|
| `videos.insert` | 1 (separate bucket, 100/day) | [YT-QUOTA] |
| `videos.update` | 50 | [YT-QUOTA] |
| `thumbnails.set` | 50 | [YT-QUOTA] |
| `captions.insert` | 400 | [YT-QUOTA] |
| `captions.update` | 450 | [YT-QUOTA] |

A full publication (upload, thumbnail, two caption tracks, one metadata
update) costs about 900 units of the 10,000 pool.

### Native format

| Element | Limit | Source |
|---|---|---|
| File | `video/*`, up to 256 GiB | [YT-INSERT] |
| Title | 100 characters, no `<` or `>` | [YT-VIDEOS] |
| Description | 5,000 characters, no `<` or `>`; clickable links need channel verification or Advanced Features | [YT-VIDEOS] |
| Tags | 500 characters in total, tags with spaces count with quotes | [YT-VIDEOS] |
| Chapters | timestamps in the description, first `00:00`, at least three, ascending, each at least 10 seconds | [YT-CHAPTERS], [YT-VIDEOS] |
| Scheduling | `status.publishAt` only with `privacyStatus=private` on a never-published video | [YT-VIDEOS] |
| Disclosures | `status.selfDeclaredMadeForKids`, `status.containsSyntheticMedia` | [YT-VIDEOS] |
| Thumbnail | up to 50 MB since 2026-09-14; Shorts accept custom thumbnails through the API since 2026-11-03 | [YT-REV] |
| Shorts | square or vertical, up to three minutes; there is no separate Shorts endpoint | [YT-SHORTS] |

Processing is asynchronous; the video may not be watchable for minutes after
the upload succeeds, so the connector polls `videos.list` for
`processingDetails` before setting the thumbnail.

## Telegram channel

A bot created in @BotFather holds the channel: it is added to the channel as an
administrator with the right to post, and the service stores the bot token.
No review is involved.

| Element | Limit | Source |
|---|---|---|
| Text message | 1–4,096 characters after entity parsing | [TG-API] |
| Caption | 0–1,024 characters | [TG-API] |
| Album | `sendMediaGroup`, 2–10 items | [TG-API] |
| Upload size | photos 10 MB, other files 50 MB (by URL: 5 MB photos, 20 MB other) | [TG-API] |
| Formatting | `parse_mode` HTML or MarkdownV2; entities include bold, italic, underline, strikethrough, spoiler, blockquote, expandable blockquote, code, pre, text link | [TG-API] |
| Link preview | `link_preview_options` (disable, choose URL, small or large media, above or below text) | [TG-API] |
| Rate | about 1 message per second per chat, 20 per minute per group, 30 per second overall; paid broadcast up to 1,000/s at 0.1 Stars per message | [TG-FAQ], [TG-API] |

Bot API 10.1 (2026-06-11) added **rich messages** through `sendRichMessage`:
headings, lists, tables, media, block quotations, collapsible blocks,
footnotes and formulas, written in Markdown-style or HTML-style markup or as
explicit blocks. Limits: 32,768 UTF-8 characters, 500 blocks, 16 nesting
levels, 50 media attachments, 20 table columns [TG-API], [TG-CHANGES]. This
lets the publisher post a full article natively into the channel instead of a
teaser with a link; the owner's existing Telegram post format (plain text,
`━━━━` separators, `•` bullets, 4,096-character limit) remains the default for
announcements.

## Bluesky

The service logs in with an app password created by the owner, or through
AT Protocol OAuth, and writes `app.bsky.feed.post` records with
`com.atproto.repo.createRecord` [BS-POSTS]. No developer registration is needed.

| Element | Limit | Source |
|---|---|---|
| Text | 300 graphemes (3,000 bytes) | [BS-LEX] |
| Facets | mentions, links and hashtags are annotated with UTF-8 byte offsets; plain URLs are not linked without a facet | [BS-POSTS] |
| Languages | up to 3 `langs` | [BS-LEX] |
| Extra tags | up to 8, 64 graphemes each | [BS-LEX] |
| Images | up to 4, up to 2 MB each (formerly 1 MB), `alt` field required (may be empty), `aspectRatio` | [BS-LEX] |
| Video | MP4 up to 300 MB (formerly 100 MB), up to 20 VTT caption tracks of 20 KB, `alt` | [BS-LEX] |
| Link card | `app.bsky.embed.external` with `uri`, `title`, `description` and a thumbnail blob up to 1 MB; the client must fetch the page's Open Graph data and upload the thumbnail itself | [BS-LEX], [BS-POSTS] |
| Threads | each reply carries `reply.root` and `reply.parent` strong references | [BS-POSTS] |
| Rate limits | 5,000 points per hour and 35,000 per day per account, create = 3 points **(secondary)** | [BS-RATE] |

Without an explicit link card the post shows a bare URL, so the connector must
build the card. Bluesky readers expect a thread for longer material, alt text
on images and the link card in the first post.

## dev.to (Forem)

The owner generates an API key in dev.to settings; the service sends it in the
`api-key` header [FOREM]. `POST /api/articles` accepts an `article` object with
`title`, `body_markdown` (front matter allowed), `published` (false creates a
draft), `series`, `main_image` (absolute URL), `canonical_url`, `description`,
`tags` (up to 4, comma-separated) and `organization_id` [FOREM]. The API has no
image upload endpoint [FOREM]; images in the body and the cover are referenced
by URL.

Native format: Markdown with Liquid tags for embeds, four lowercase tags, a
cover image of 1000×420 (dev.to editor default, **secondary**), and a
`canonical_url` pointing to the original so search engines credit the source.
Because the global rule is to upload images into the destination itself, the
publisher should create the article as a draft through the API and either let
dev.to fetch images from public URLs or run a browser task that uploads them
through the editor; which of the two keeps images on dev.to's own storage must
be checked on the first draft.

## Medium

Medium no longer issues integration tokens and does not allow new
integrations; existing tokens keep working [MEDIUM]. The API repository states
the API is unsupported [MEDIUM]. Publishing therefore needs a browser task: the
"Import a story" tool on Medium takes the original URL and creates a draft with
a canonical link to the source (**secondary**, to confirm on the first run),
after which the task adds tags and publishes or leaves the draft for the owner.

## Hashnode

Hashnode retired free GraphQL API access on 2026-05-13 and moved the API to the
paid Hashnode Pro plan launched on 2026-06-11 [HN-CHANGELOG]. Third-party
sources give the price as $5 per month per seat or $7 per month **(secondary)**.
With Pro, the service calls `publishPost` on `gql.hashnode.com` with a personal
access token in the `Authorization` header; the input carries `title`,
`contentMarkdown`, `publicationId`, `tags`, `coverImageOptions`, `subtitle`
and `originalArticleURL` for the canonical link. The schema has no scheduling
parameter, and a 2026-02-14 bug report describes `publishPost` taking several
minutes **(secondary)**. Authenticated requests are limited to 500 per minute
**(secondary)**.

## Habr

Habr's public API is "closed for reconstruction", and Habr promises to announce
when it returns [HABR]. Publishing therefore needs a browser task in the
owner's logged-in session. The owner's standing rules apply: the task fills
the editor up to the publication settings screen and stops; hubs, tags and the
"Publish" button stay with the owner. The source markup is the Habr variant
(title without `#`, sections `#`, subsections `##`), images are PNG or GIF and
are uploaded through the editor, and the title is at most 120 characters.

## Reddit

On 2025-11-11 Reddit introduced the Responsible Builder Policy: self-service
API credentials closed, and every new OAuth token now requires approval through
a request form. Reddit aims for a seven-day turnaround, existing bots were not
affected, bots must identify themselves, and Reddit staff said many use cases
will be refused [REDDIT]. A promotional crossposting tool is the kind of use
case likely to be refused. Subreddit rules on self-promotion also vary.

The practical connector is a prefilled submit link
(`https://www.reddit.com/submit?url=…&title=…`) that the owner opens and
submits by hand; the API path can be added if Reddit approves an access request.

## Hacker News

The official API is read-only: it documents items, users and live lists and
offers no way to submit [HN-API]. The guidelines say: "Please don't put
generated text in HN posts. Write your text yourself… For the same reason,
please don't automate posting", and ask users not to use HN primarily for
promotion, to submit the original source, and not to dress titles up with
capitals, exclamation marks or the site name [HN-GUIDE].

The connector is a prefilled submit link
(`https://news.ycombinator.com/submitlink?u=…&t=…`) with a title validator for
those rules; the owner submits by hand.

## Crossposting tools: what to copy

### Composer with per-network versions

All the tools studied start from one source text and derive a version per
network. Mixpost calls them "versions": platform-specific variants of one post
with their own text length, hashtags and media [MIXPOST]. Buffer's rebuilt
composer has separate fields per selected channel, and each platform version
becomes its own post in that channel's queue and calendar, so it can be edited
or rescheduled independently [BUFFER]. Publer offers custom captions and
swapped images per network [PUBLER] (secondary comparison source).
**Copy:** an "original" plus one version per destination, each with its own
status; a version starts as a derived copy and becomes independent after the
first manual edit, with a "reset from original" action.

### Live previews

Typefully shows a live, high-fidelity preview while typing and a side-by-side
preview of LinkedIn posts, including where the feed truncates [TYPEFULLY].
**Copy:** a preview per destination that renders the actual limits (LinkedIn
"see more" cut, X thread split, Bluesky grapheme counter, Telegram caption
limit), using the same validator the backend runs before publishing.

### Thread builder

Typefully splits long text into a thread automatically, shows a character
count per post and offers a "thread finisher" [TYPEFULLY]. **Copy:**
auto-split by paragraph with manual split markers, per-part counters measured
in each network's unit (characters for X, graphemes for Bluesky, characters
with 23-character URLs for Mastodon).

### First comment and follow-ups

Buffer schedules a first comment on paid plans [BUFFER]; Publer schedules
several follow-up comments with delays [PUBLER]; Mixpost and Typefully add
first comments for links and hashtags on LinkedIn [MIXPOST], [TYPEFULLY].
**Copy:** an optional first-comment field on LinkedIn, Facebook, X and Bluesky
versions, posted right after the main post.

### Queue, calendar and slots

Mixpost publishes queued content into the next free time slot of a posting
schedule and shows a drag-to-reschedule calendar [MIXPOST]; Buffer opens the
composer from a calendar double-click [BUFFER]. **Copy:** a calendar of all
versions by destination, per-destination posting slots, drag to reschedule.

### Approvals

Hootsuite lets creators pick an approver inside the composer, supports ordered
approver chains and, since 2026-06-10, filters the planner by approver
[HOOTSUITE]. Buffer has an approvals view with a comment thread and
approve/reject actions [BUFFER]. Mixpost offers multi-level approval chains
with revision history [MIXPOST]. **Copy:** a single approval step by the owner
for every version that leaves the service, with comments on the version and a
revision history; in aemarket the history comes free from git.

### Analytics and media library

Postiz, Mixpost and Buffer collect per-post analytics through the same
connected accounts and keep a reusable media library [POSTIZ], [MIXPOST].
**Copy:** store the remote post ID and URL for every publication, pull basic
metrics where the scope allows it, and keep media in the content repository
with per-destination renditions.

### Architecture notes from the open-source tools

Postiz (AGPL-3.0; Next.js, NestJS, Prisma on PostgreSQL, Temporal for
workflows) ships a public API with webhooks, an MCP server and a CLI, and
supports 14 providers including LinkedIn, X, Mastodon, Bluesky, YouTube,
Reddit and Facebook [POSTIZ]. It notes that self-hosters must obtain each
provider's approval themselves [POSTIZ]. Mixpost Lite is MIT-licensed Laravel;
approvals and other team features are in the paid editions [MIXPOST]. Neither
can be embedded in a Go service, but Postiz's provider code is a useful
reference for request shapes; its AGPL license rules out copying code into a
non-AGPL service.

## What our publisher must support

### Common model

Every publication starts from a source item in the content repository (an
article, an announcement or a video) and produces one **variant** per
destination. A variant has: destination and account, status (draft, needs
approval, approved, scheduled, publishing, published, failed, handed off),
scheduled time, the destination-specific fields below, attached media with
alt text, an optional first comment, and after publishing the remote ID, URL
and publish time. Variants are stored as files in the git repository so that
the owner's edits, the assistant's edits and the approval are visible in
history.

Three connector types are needed:

1. **API connector**: the backend publishes directly with stored credentials,
   with retries keyed by an idempotency key per variant.
2. **Browser task**: a headless browser with a persistent, service-owned
   profile performs the publication in the destination's own editor and
   records screenshots of every step; it runs on the workshop cluster, not on
   the owner's Mac.
3. **Handoff**: the service prepares a prefilled link and the final text; the
   owner submits by hand and pastes the resulting URL back.

Credentials (OAuth refresh tokens, app passwords, bot tokens, browser
profiles) live in the service's secret store, never in the content repository.
Every connector exposes token expiry so that the UI can warn before it lapses.

### Per destination

| Destination | Connector | Variant fields | Limits to validate before publishing | Owner action |
|---|---|---|---|---|
| LinkedIn company page | API, Posts API `/rest/posts` | commentary; content kind (none, image, multi-image, video, document, article card, poll); media with alt text; article card title, description, thumbnail; mentions as URN picks; first comment | escape reserved characters; commentary length (3,000); 2–20 images; image < 36,152,320 px, JPG/PNG/GIF; video MP4 3 s–30 min; document ≤100 MB, ≤300 pages; article card requires uploaded thumbnail; `Linkedin-Version` not past sunset | Create a new developer app with only the Community Management API, pass Development tier review with business email and verified Page, authorize as page admin, apply for Standard tier within 12 months |
| LinkedIn personal profile | API, same app or "Share on LinkedIn" | as above, author = person URN | as above | Authorize; re-authorize every 60 days if no refresh tokens |
| LinkedIn article or newsletter | Browser task | title, body (rich text), cover image, newsletter choice | title and cover present; images uploaded in the editor | Log in once in the service's browser profile; confirm each publication |
| Mastodon | API, per instance | text; spoiler text; visibility; language; media with alt text and focus; poll; thread parts | per-instance `max_characters` with URLs as 23; 4 images ≤16 MB or 1 video ≤99 MB; poll not with media; alt text on every image; `scheduled_at` ≥5 min ahead | Authorize the service on each instance |
| X | API v2 | thread parts; media per part with alt text; poll; reply settings; first-reply link | 280 per part (or Premium limit); media count and sizes (image 5 MB, GIF 15 MB, video 512 MB/20 min); alt text ≤1,000; at most one part with a URL; estimated cost shown before approval; no duplicate of another account's variant | Create an X developer app, buy credits, authorize the account |
| Facebook Page | API, Graph API v27 | message; link; photos; video; scheduled time | scheduling window 10 min–30 days; link preview override only for owned domains; 2–5 child attachments | Create a Meta Business app, connect the Page as app admin; App Review and Business Verification only if pages outside the owner's business are added |
| YouTube | API, Data API v3 | title; description with chapters; tags; category; privacy and `publishAt`; made-for-kids; synthetic-media flag; thumbnail; caption files per language; playlist; Shorts flag | title ≤100, description ≤5,000, no `<` `>`; tags ≤500 total; chapters start at 00:00, ≥3, ≥10 s each; Shorts ≤3 min and vertical or square; thumbnail ≤50 MB; daily quota (100 uploads, 10,000 units) | Create a Google Cloud project and OAuth client, set the consent screen to "In production", authorize the channel once as owner or manager |
| Telegram channel | API, Bot API | mode (message, photo or album with caption, rich message); text; media; link preview options; silent flag | message ≤4,096; caption ≤1,024; album 2–10; photo ≤10 MB, file ≤50 MB; rich message ≤32,768 characters, ≤500 blocks, ≤50 media; owner's post format rules | Create a bot, add it to the channel as administrator |
| Bluesky | API, AT Protocol | thread parts; facets; images with alt text; video with captions; link card; languages | 300 graphemes per part; facet byte offsets valid; 4 images ≤2 MB; video MP4 ≤300 MB; card thumbnail ≤1 MB; ≤3 languages | Create an app password (or authorize OAuth) |
| dev.to | API, Forem | title; Markdown body; tags; series; cover image; canonical URL; description; organization | ≤4 tags; canonical URL set to the original; images reachable by URL or uploaded by browser task | Generate an API key |
| Medium | Browser task, import tool | original URL; tags; publish or leave as draft | canonical link present after import; up to 5 tags (Medium editor rule, secondary) | Log in once in the service's browser profile |
| Hashnode | API, GraphQL (Pro) | title; subtitle; Markdown; tags; cover; canonical URL; publication | publish time handled by our scheduler, since the API has none | Buy Hashnode Pro, generate a personal access token |
| Habr | Browser task, stops at settings | title; body in Habr markup; images | title ≤120; PNG or GIF only; `#`/`##` headings; images uploaded in the editor | Log in once; choose hubs and tags and press "Publish" personally |
| Reddit | Handoff (API only if approved) | subreddit; title; URL or text | subreddit rules checked by the owner; title length 300 (Reddit form limit, secondary) | Submit by hand; optionally file a Reddit API access request |
| Hacker News | Handoff | title; URL | original source URL; no caps or exclamation marks; no site name in title; text written by a person | Submit by hand |
