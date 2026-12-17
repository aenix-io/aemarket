# Publishing to the Kubernetes blogs: rules and process

This document collects, from primary sources only, how an article reaches the
official Kubernetes blog (kubernetes.io/blog) and the Kubernetes contributor
blog (kubernetes.dev/blog, also k8s.dev/blog). It is the specification for the
"Kubernetes blog" publisher target.

Sources were read on 2026-12-17. The `kubernetes/website` snapshot is commit
`3b070172275083039fe503a2e8be7a33449f589c` (2026-12-17). Links below point to
`main`; if a rule looks different later, compare with that commit.

Abbreviations used for sources:

| Key | Source |
|---|---|
| [BLOG-INDEX] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/blog/_index.md (rendered: https://kubernetes.io/docs/contribute/blog/) |
| [SUBMIT] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/blog/submission.md (rendered: https://kubernetes.io/docs/contribute/blog/article-submission/) |
| [GUIDE] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/blog/guidelines.md (rendered: https://kubernetes.io/docs/contribute/blog/guidelines/) |
| [MIRROR] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/blog/mirroring.md (rendered: https://kubernetes.io/docs/contribute/blog/article-mirroring/) |
| [RELCOMMS] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/blog/release-comms.md (rendered: https://kubernetes.io/docs/contribute/blog/release-comms/) |
| [BUDDY] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/blog/buddying.md (rendered: https://kubernetes.io/docs/contribute/blog/writing-buddy/) |
| [REVIEW] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/review/reviewing-prs.md, section "Blog" |
| [APPROVERS] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/review/for-approvers.md, section "Blog issues" |
| [STYLE] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/style/style-guide.md |
| [CONTENT] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/style/content-guide.md |
| [NEWCONTENT] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/new-content/_index.md, section "Sign the CNCF CLA" |
| [OPENPR] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/new-content/open-a-pr.md |
| [PREVIEW] | https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/new-content/preview-locally.md |
| [ARCHETYPE] | https://github.com/kubernetes/website/blob/main/archetypes/blog-post.md |
| [PRTEMPLATE] | https://github.com/kubernetes/website/blob/main/.github/PULL_REQUEST_TEMPLATE.md |
| [BLOG-OWNERS] | https://github.com/kubernetes/website/blob/main/content/en/blog/OWNERS |
| [LAYOUT] | https://github.com/kubernetes/website/blob/main/layouts/blog/content.html, https://github.com/kubernetes/website/blob/main/layouts/blog/baseof.html, https://github.com/kubernetes/website/blob/main/layouts/partials/version-banner.html |
| [HUGO] | https://github.com/kubernetes/website/blob/main/hugo.toml (permalinks), https://github.com/kubernetes/website/blob/main/netlify.toml, https://github.com/kubernetes/website/blob/main/Makefile |
| [SUBPROJECT] | https://github.com/kubernetes/community/blob/master/sig-docs/blog-subproject/README.md |
| [CC-BLOG] | https://github.com/kubernetes/community/blob/master/communication/contributor-comms/blogging-resources/blog-guidelines.md |
| [AI] | https://github.com/kubernetes/community/blob/master/contributors/guide/contributing.md#ai-guidance (linked from https://www.kubernetes.dev/docs/guide/pull-requests/#ai-guidance) |
| [COMMITS] | https://github.com/kubernetes/community/blob/master/contributors/guide/pull-requests.md#commit-message-guidelines |
| [SIGREL-COMMS] | https://github.com/kubernetes/sig-release/blob/master/release-team/role-handbooks/communications/README.md |
| [CONTRIB-SITE] | https://github.com/kubernetes/contributor-site (`content/en/blog/YYYY/`, `hugo.yaml`) |

Observed practice comes from recent merged PRs in `kubernetes/website`:
#59927 and #60103 (Kueue + Karpenter, submit then schedule), #57646 and #59256
(PSI post, submit then schedule), #57555 and #58038 (Headlamp mirror), #57623
(SIG Apps spotlight mirror), #61137 (feature blog batch publish). Observed
practice is marked "(observed)" and is not a written rule.

## 1. Which blog fits which content

### 1.1 Main blog, kubernetes.io/blog

The project uses it "to communicate new features, community reports, and any
news that might be relevant to the Kubernetes community", for end users and
developers; anyone can submit [BLOG-INDEX].

Examples of fitting content [GUIDE, "Content examples"]:

- announcements about new Kubernetes capabilities;
- explanations of how to achieve an outcome using Kubernetes;
- comparisons of several software options linked to Kubernetes and cloud
  native; a link to one of them is OK only with full disclosure of the
  conflict of interest or relationship;
- stories about problems or incidents and how they were resolved;
- building a cloud native platform for specific use cases;
- opinion about good or bad points of Kubernetes;
- non-core Kubernetes such as Gateway API;
- post-release announcements; security vulnerability messages; Kubernetes
  project updates; tutorials and walkthroughs; thought leadership;
- integration points (CNI, CSI), and what is on the other end of them,
  "provided you don't write a vendor pitch".

[SUBPROJECT] also lists "Kubernetes Partner OSS integration" as requested and
"Partner updates without an integration and customer story" as unsuitable.

### 1.2 Contributor blog, kubernetes.dev/blog

Aimed at people who work **on** Kubernetes more than people who work **with**
it [BLOG-INDEX]. Fitting content [GUIDE]: testing your change to Kubernetes
code, non-code contribution, alpha features whose design is under discussion,
"Meet the team" articles about SIGs and WGs, writing secure code for
Kubernetes itself, maintainer summits. [CC-BLOG] adds: interviews with SIGs,
using existing tools and processes, collaboration tips. Kubernetes
capabilities, tutorials and technical articles belong to the main blog
[CC-BLOG]. The final choice of blog is made jointly by SIG ContribEx Comms and
the SIG Docs blog editors [CC-BLOG].

### 1.3 What is rejected

[GUIDE, "Examples of content that wouldn't be accepted"]:

- vendor pitches;
- an article published elsewhere, "even if only to your own low-traffic blog";
- large chunks of example code with minimal explanation;
- updates about an external project that works with or relies on Kubernetes
  (use that project's own blog);
- articles about using Kubernetes with a specific cloud provider;
- articles criticising specific people, groups or businesses;
- articles with important technical mistakes or misleading details.

Other hard rules [GUIDE]:

- Original content only, in English. Content "already submitted or published
  outside of the Kubernetes project" cannot be accepted, and this extends to
  promoting other LF/CNCF projects.
- Focus on upstream Kubernetes, not vendor-specific configuration. Links should
  commonly go to official Kubernetes docs; external links should be diverse,
  "a submission shouldn't contain only links back to a single company's blog".
- The author must have permission to license the content to the CNCF (check the
  employer's IP policy).
- No content that would be blocked by China's official filtering (the site has
  an ICP licence).
- Localizations go in separate PRs.

[CC-BLOG] for contributor-blog authors: "never talk about your employer, sell,
promote, or pitch"; ensure everyone mentioned in the piece reviews it; if asked
to write about your own employer, ask an impartial blogger.

### 1.4 Mirrored posts and `canonicalUrl`

Mirroring is "nearly always from the contributor blog to the main blog"
[MIRROR]. Criteria [MIRROR]:

- the mirror has the same publication date as the original (same time
  preferred; up to 12 hours later allowed for special cases);
- if the mirror PR comes after the original merged: no main-blog articles were
  published after the original, and none are scheduled between the two
  publication times (feeds must only grow at the end);
- the mirror sets `canonicalUrl` in front matter to the original URL (the URL
  can be predicted from a preview before publication);
- the PR to the other repository is made before the articles merge.

[SUBPROJECT] says the only exceptions to "original content only" are articles
posted to the CNCF blog or to the contributor blog.

(Observed) In 2026 the main blog also mirrored posts from other Kubernetes and
CNCF project blogs with `canonicalUrl`, e.g. `https://etcd.io/blog/2026/announcing-etcd-3.7/`
and `https://headlamp.dev/blog/2026/10/12/tracing-kueue-admission-with-headlamp`.
In #57555 a blog editor asked the authors to publish on the Headlamp blog first
and then set `date` and `canonicalUrl` in a separate publishing PR. This is not
written policy; for a third-party company blog the written rule (rejection)
applies.

The rendered page shows "This is a mirror of the original article" with the
link, and `baseof.html` emits the canonical link from `canonicalUrl` [LAYOUT].

### 1.5 Release feature blogs

Feature blogs about a Kubernetes release are opt-in per KEP and run by the
SIG Release Comms team [RELCOMMS], [SIGREL-COMMS]:

- Opt in during the release cycle with a draft placeholder PR against
  `kubernetes/website` **`main`** (not `dev-1.xx`), mention the KEP issue in the
  description, comment on the `kubernetes/enhancements` issue with the PR link,
  ideally tell `#release-comms` on Slack.
- Suggested front matter (from [SIGREL-COMMS]):

  ```yaml
  ---
  layout: blog
  title: 'Kubernetes v1.<minor>: <title>'
  draft: true
  slug: kubernetes-v1-<minor>-<slug>
  author: <author>
  ---
  ```

- Commits must be squashed; with `draft: true` the PR may merge any time in
  the cycle. A tech review from the owning SIG is mandatory, plus editorial
  review by the blog team [SIGREL-COMMS].
- Comms decides the schedule: first feature blog the day after the release,
  then one per weekday; publish PRs are held with `/hold` until the release
  happens [RELCOMMS], [SIGREL-COMMS]. A "feature blog freeze" week exists in
  the release calendar [SIGREL-COMMS]; exact dates are per release
  (unverified for a specific release here).

### 1.6 Editorial calendar and deadlines

- Main-blog articles are usually scheduled on weekdays (Gregorian calendar,
  USA) [SUBMIT].
- Review "can take up to **4 weeks**"; expedite via `#sig-docs-blog`
  [SUBPROJECT].
- After each release, Release Comms "take over the main blog for a period"
  [RELCOMMS], so non-release posts wait (observed in #59256: the scheduler
  checked that no posts were scheduled for the target month).
- Embargoed content (security, release) is proposed by email to
  `blog@kubernetes.io`, not in a public PR [SUBPROJECT].
- No public editorial calendar file was found; scheduling is visible only as
  dated files in `content/en/blog/_posts/YYYY/` (observed).

### 1.7 Maintenance

Articles older than one year are normally not updated; a banner says the
content may be stale unless `evergreen: true` is set, which the project uses
only when it commits to maintaining the article (always for release
announcements) [BLOG-INDEX], [APPROVERS], [LAYOUT].

## 2. Submission process, step by step

There are three routes [SUBMIT]:

1. **Recommended: pitch first.** Post the pitch in Slack
   [#sig-docs-blog](https://kubernetes.slack.com/archives/CJDHVD54J); for
   contributor-blog-only articles, alternatively
   [#sig-contribex-comms](https://kubernetes.slack.com/archives/C03KT3SUJ20).
   The team pairs the author with a blog **editor** and a **writing buddy**
   (another author whose article you review in turn) [SUBMIT], [BUDDY].
2. **Start with a PR.** Allowed but not recommended; a placeholder PR with an
   empty commit is fine [SUBMIT].
3. **Post-release comms** (section 1.5).

No Google form is in use: the submission page contains
`<!-- FIXME: or using this [form] -->` [SUBMIT]; [SUBPROJECT] still mentions
"the form", which is stale. No issue is required before the PR. Observed: PR
#59927 linked the Slack pitch thread in its description.

Then:

1. **Sign the CNCF CLA early** (EasyCLA); if writing for an employer, check
   with legal or a manager [SUBMIT], [NEWCONTENT].
2. **Draft in HackMD or Google Docs** (Markdown mode is fine), shared with
   co-authors, the writing buddy and ideally a blog team member. Bitmaps are
   acceptable at this stage [SUBMIT], [BUDDY].
3. **Open the PR** against `kubernetes/website` `main` with the Markdown file
   (section 3), `draft: true`, no `date` [SUBMIT]. The PR must be "ready for
   review", not a GitHub draft or WIP, when review is wanted (observed in
   #57646, editor comment: "`draft: true` is correct ... The pull request
   itself is marked as a work in progress ... click the Mark as ready button").
4. **Reviews.** The writing buddy reviews and adds `/lgtm` [BUDDY]. Each post
   needs an LGTM from a blog editor or approver and approval by a blog
   approver; editors usually also get a technical review from the relevant
   SIG, which may be skipped for non-technical posts [SUBPROJECT]. Approvers
   and reviewers are the `sig-docs-blog-owners` and `sig-docs-blog-reviewers`
   aliases; the directory auto-labels `area/blog` [BLOG-OWNERS]. Reviewers may
   not reword attributed quotes [REVIEW].
5. **Squash** commits once ready to merge [SUBMIT].
6. **Merge as draft.** Prow merges the PR with `draft: true`; the article is
   not published [SUBMIT].
7. **Schedule.** A contributor (author, buddy or blog team) opens a small
   follow-up PR that replaces `draft: true` with `date:`; merging it releases
   the article [SUBMIT]. Observed: #60103 and #59256 did exactly that, and
   the title "Schedule <topic> blog post" is the common form.
8. **Publication.** "On the day the article is scheduled to publish,
   automation triggers a website build" [SUBMIT]; articles must merge before
   the publication date [SUBPROJECT].

Contributor blog differences [CC-BLOG]: pitch in `#sig-contribex-comms` or at
the weekly meeting; draft in Google Docs or HackMD; when final, the assigned
**editor opens the PR** in `kubernetes/contributor-site` with the author as
`Co-authored-by:`; if mirrored, a second PR goes to `kubernetes/website`
referencing the first, and review happens mainly on the contributor-site PR.

## 3. Files, naming and front matter

### 3.1 Paths

[SUBMIT]:

- Single file: `content/en/blog/_posts/YYYY/abbreviated-post-title.md`, where
  `YYYY` is the year folder.
- With images: a folder `content/en/blog/_posts/YYYY/abbreviated-post-title/`
  with `index.md` and the other files (the doc text has a typo,
  `/content/blog/en/blog/_posts/...`; the repository uses
  `content/en/blog/_posts/YYYY/<slug>/index.md`, observed).
- "Don't put the date in the file name"; reviewers set the final name and date.

Observed in 2026: every new post follows `_posts/2026/<slug>.md` or
`_posts/2026/<slug>/index.md`, without a date prefix. Older years (2024 and
earlier) used date-prefixed names; [SIGREL-COMMS] still says the batch publish
PR renames files "to follow the date convention", but #61137 did not rename
anything. Use no date prefix.

Contributor site: `content/en/blog/YYYY/<slug>.md` or
`content/en/blog/YYYY/<slug>/index.md` in `kubernetes/contributor-site`
(no `_posts` level) [CONTRIB-SITE].

URL: both sites use the permalink `/:section/:year/:month/:day/:slug/`, i.e.
`https://kubernetes.io/blog/YYYY/MM/DD/<slug>/` and
`https://www.kubernetes.dev/blog/YYYY/MM/DD/<slug>/` [HUGO], [CONTRIB-SITE].
So `slug` and `date` define the public URL.

### 3.2 Front matter

Documented template [SUBMIT]:

```yaml
---
layout: blog
title: "Your Title Here"
draft: true # will be changed to date: YYYY-MM-DD before publication
slug: lowercase-text-for-link-goes-here-no-spaces # optional
author: >
  Author-1 (Affiliation),
  Author-2 (Affiliation),
  Author-3 (Affiliation)
---
```

- Do not set `date` or a placeholder such as `date: XXXX-XX-XX` initially;
  do set `draft: true` [SUBMIT].
- YAML front matter [SUBMIT].
- Title in title case [STYLE, "Headings and titles"].

Field usage in 2025–2026 main-blog posts (counted in the repository): `title`
171, `slug` 171, `layout` 168, `date` 166, `author` 164, `canonicalUrl` 22,
`draft` 20, `evergreen` 8, `release_announcement` 6 (release posts only).

Fields and their meaning:

| Field | Required | Notes |
|---|---|---|
| `layout: blog` | yes in practice | in all templates [SUBMIT], [ARCHETYPE] |
| `title` | yes | becomes the H1 [SUBMIT] |
| `draft: true` | yes at submission | removed (or set to `false`) when scheduled |
| `date` | only in the scheduling PR | forms seen: `2026-06-15`, `2026-05-26T09:30:00-08:00`, `2026-06-26T10:00:00-08:00` (Pacific time offset is the common pattern, observed) |
| `slug` | optional per docs, present in all observed posts | lowercase, dashes, no spaces |
| `author` | yes in practice | rendered as "By <author>" through `markdownify`, so Markdown links work [LAYOUT] |
| `canonicalUrl` | mirrors only | URL of the original [MIRROR] |
| `evergreen: true` | rare | only with blog team agreement [BLOG-INDEX] |

Note: [ARCHETYPE] still shows a `**Author:** name (org)` line in the body and
`date: {{ .Date }}`; this contradicts [SUBMIT] and is not used in current
posts. Follow [SUBMIT].

Author line format (observed): `Name (Affiliation)`, several authors separated
by commas, often with a GitHub link: `[Name](https://github.com/login) (Company)`.
Affiliations seen include company names, "LFX Mentorship 2026 Term 2", and
"Broadcom / SIG Security".

Verbatim front matters of recent posts:

`content/en/blog/_posts/2026/reconciling-unfixed-kubernetes-cves.md`
(published, original):

```yaml
---
layout: blog
title: "Reconciling the Past: Correcting Records for Unfixed Kubernetes CVEs"
date: 2026-05-26T09:30:00-08:00
slug: reconciling-unfixed-kubernetes-cves
author: >
  [Pushkar Joglekar](https://github.com/PushkarJ) (Broadcom / SIG Security),
  [Tabitha Sable](https://github.com/tabbysable) (Datadog / K8s Security Response Committee / SIG Security)
---
```

`content/en/blog/_posts/2026/open-source-maintainership-in-the-age-of-ai.md`
(mirror of a contributor-blog post):

```yaml
---
layout: blog
title: "Open source maintainership in the age of AI"
date: 2026-06-26T10:00:00-08:00
canonicalUrl: https://www.kubernetes.dev/blog/2026/06/26/open-source-maintainership-in-the-age-of-ai
slug: open-source-maintainership-in-the-age-of-ai
author: >
  Kevin Hannon (Red Hat)
---
```

`content/en/blog/_posts/2026/tinkerbell-headlamp-provisioning/index.md`
(merged, not yet scheduled, page bundle):

```yaml
---
layout: blog
title: "Follow bare metal provisioning in Headlamp with Tinkerbell"
draft: true
slug: tinkerbell-headlamp-provisioning
author: >
  [Ayushmaan Sharma](https://github.com/ayushmaan-16) (LFX Mentorship 2026 Term 2)
---
```

Release announcement `content/en/blog/_posts/2026/kubernetes-v1-38-release/index.md`
uses `draft: false`, `evergreen: true` and a `release_announcement:` block;
those are for Release Comms only.

Contributor site front matter has the same shape (`layout: blog`, `title`,
`date`, `slug`, `author`), e.g.
`content/en/blog/2026/sig-apps-spotlight.md`:

```yaml
---
layout: blog
title: "Spotlight on SIG Apps"
slug: sig-apps-spotlight
date: 2026-09-22T10:00:00-08:00
author: "Natalie Fisher (VMware by Broadcom)" 
---
```

## 4. Content and formatting

### 4.1 Headings and structure

- Top heading level in the body is `##`; never `#`, because `title` becomes
  the H1 [SUBMIT], [STYLE]. Observed fix PR #57640 "Remove initial heading".
- Body headings in sentence case; title in title case; avoid H4–H6; no links
  inside headings; no bold text as a pseudo-heading [STYLE].
- Paragraphs: try to keep under six sentences [STYLE].
- Two blank lines before `##` headings, one between other blocks [STYLE,
  "Line breaks"].
- (Observed, editor comments in #57555 and #57646) "Blog articles shouldn't
  have a Further Reading section"; avoid "us"/"we" unless there is a
  co-author or the author clearly writes on behalf of a group (also [SUBMIT]).

### 4.2 Style

- Follow the documentation style guide, with blog exceptions [SUBMIT]: own
  writing style allowed; "we" allowed for multi-author or on-behalf articles;
  **no callout shortcodes** (`note`, `caution`, `warning`); statements about
  the future allowed with care; code samples need not use `code_sample`.
  (Observed: the security post `reconciling-unfixed-kubernetes-cves.md` still
  uses `{{< note >}}`, so this is a "should".)
- Prefer timeless writing; long technical content may be better as docs
  [GUIDE, "Timelessness"].
- Inclusive language, no "just/simply/easy", define acronyms, a clear call to
  action [CC-BLOG].
- Do not alter attributed quotes [REVIEW].
- (Observed, #57646) editors reject prose that reads as generated: "it has
  that flat, 'eigenprose' style that AI agents often use".

### 4.3 Line wrapping, links, code

- Wrap paragraphs manually, e.g. at sentence ends or punctuation; a Markdown
  link or a shortcode must stay on one line [STYLE, "Line breaks"]. This is a
  recommendation; recent posts mix wrapped and long lines (observed).
- Markdown links only, descriptive text, no HTML anchors, no `target="_blank"`
  [STYLE, "Links"].
- Internal links site-relative, e.g. `/docs/concepts/workloads/controllers/job/`
  (observed, editor comment in #57555).
- Code in fenced blocks with a language; separate commands from output, no
  prompt in commands [STYLE], [ARCHETYPE].
- Tables: caption via the `table` shortcode [STYLE] (documentation rule;
  rarely used in posts).
- `glossary_tooltip` exists as a site shortcode
  (https://github.com/kubernetes/website/blob/main/content/en/docs/contribute/style/hugo-shortcodes/index.md);
  no blog rule mentions it; use is allowed technically, not required.

### 4.4 Images and diagrams

- Use the Hugo `figure` shortcode where feasible, with `alt` [GUIDE],
  [SUBMIT]:
  `{{< figure src="diagram.svg" alt="..." caption="..." >}}`.
- Diagrams and illustrations: vector, **SVG strongly preferred**; SVG also
  preferred over Mermaid (Mermaid source may be kept in a comment); raster
  diagrams may be sent back for revision [GUIDE], [SUBMIT]. No "Figure 1"
  numbering [SUBMIT].
- Photos and screenshots: raster is fine; `alt` strongly encouraged; empty
  `alt` only when assistive software should skip the image [SUBMIT].
- Images live next to `index.md` in the page bundle (observed in every 2026
  bundle) and are referenced by bare file name.
- Images must be public domain or CC licensed where they are not your own
  [CC-BLOG].
- **No size, dimension or file-format limits are written anywhere** in the
  sources above (unverified as non-existent; none found). Observed: 2026
  screenshots are PNG around 1250–1360 px wide and 70–130 KB; one bundle
  carries a 6.6 MB MP4.

## 5. Legal, AI policy, commits and the PR

### 5.1 CLA

All contributors must sign the CNCF CLA; PRs fail automated checks without it;
the git name and email must match those used for the CLA [NEWCONTENT]. The
check is **EasyCLA** (observed status name). The CLA check also runs for
co-authors [AI-related post, `open-source-maintainership-in-the-age-of-ai.md`].
DCO `Signed-off-by` is not required by these sources.

### 5.2 AI policy (binding for a tool that drafts with Claude)

[AI] states:

- AI-assisted PRs are acceptable; the author is responsible for understanding
  and explaining the change and for interacting with reviewers.
- **Disclosure in the PR description is mandatory**, e.g. "This PR was
  written in part with the assistance of generative AI".
- **Not allowed:** AI as co-author, AI co-signing, and "the `assisted-by`,
  `co-developed` or similar commit trailer".
- Large AI-generated PRs and **AI-generated commit messages are not allowed**.
- Replies to review comments must not rely solely on AI; otherwise the PR is
  closed.

Observed: #59927 and #57646 carried a disclosure paragraph in the description.

### 5.3 Commits

- First commit message must describe the post, e.g. "Add blog post on the foo
  kubernetes feature" or "blog: foobar announcement"; bad: "Add blog post",
  "draft post", "initial commit" [SUBMIT], [PRTEMPLATE].
- Squash before merge [SUBMIT].
- Subject up to 50 characters, never over 72; capitalised; no trailing period;
  imperative mood; body wrapped at 72; no GitHub keywords or @mentions in
  commit messages [COMMITS].

### 5.4 PR title, body and labels

- Base branch `main` for the English blog [PRTEMPLATE], [RELCOMMS].
- Title 50 characters or less, summarising intent [OPENPR]. Observed titles:
  "Add blog post on Kueue integration with Karpenter", "blog: add PSI
  resource-contention post", "Schedule Kueue-Karpenter blog post", "Mirror
  blog: Spotlight on SIG Apps".
- Body follows [PRTEMPLATE]: `### Description` (what and why), `### Issue`.
  Observed useful content: that the post is a draft without date, the Slack
  pitch link, links to referenced docs already merged, a technical reviewer
  `/cc`, statement that the article is original and unpublished, the AI
  disclosure.
- Labels: `area/blog` is added automatically by OWNERS [BLOG-OWNERS];
  `language/en`, `size/*` and `cncf-cla: yes` are added by bots (observed).
  `/sig docs` and `/area blog` commands are optional (observed in #57555).

## 6. Checks on a PR and local preview

Observed status checks on #59927 and #57646:

| Check | Source |
|---|---|
| `EasyCLA` | CLA |
| `deploy/netlify` | Netlify deploy preview at `https://deploy-preview-<PR>--kubernetes-io-main-staging.netlify.app` |
| `Header rules`, `Redirect rules`, `Pages changed` | Netlify |
| `tide` | Prow merge pool (needs `lgtm` and `approved`) |

The preview is built with drafts and future posts enabled (`make deploy-preview`
runs `hugo --buildDrafts --buildFuture`), so a `draft: true` post is visible in
the preview [HUGO]. Netlify uses Hugo `0.144.2` extended and Node `20.17.0`
(`netlify.toml` at the snapshot) [HUGO]. No markdown or spelling linter runs as
a required check on the website repository (none found in
`.github/workflows` or Prow config; unverified beyond that).

Local preview [PREVIEW]:

```shell
git submodule update --init --recursive --depth 1   # or: make module-init
make container-image && make container-serve        # Hugo in a container
# or, with Hugo extended installed at the netlify.toml version:
npm ci && make serve                                 # http://localhost:1313
```

`make serve` passes `--buildDrafts --buildFuture` [HUGO].

## 7. What the publisher must produce and check

Each item is a checkable rule; the source is in brackets.

### 7.1 Target selection

1. Ask which blog: `main` (kubernetes/website) or `contributor`
   (kubernetes/contributor-site). Refuse `main` for content that is about the
   contributor process only, and refuse `contributor` for tutorials and
   feature articles [GUIDE], [CC-BLOG].
2. Block submission if the article text has been published anywhere else
   (our blog, Habr, Medium, dev.to, LinkedIn, aenix.io, cozystack.io). The only
   allowed `canonicalUrl` targets are `https://www.kubernetes.dev/blog/...`,
   the CNCF blog, or (observed only, warn) another Kubernetes/CNCF project
   blog [GUIDE], [SUBPROJECT], [MIRROR].
3. Cross-posting order for our pipeline: publish to kubernetes.io first; any
   copies elsewhere only after it is live and with a canonical link back.
   (Derived from 2; the blog does not forbid later republication, but the
   CNCF licence applies [GUIDE, "Copyright and reuse"].)

### 7.2 Content checks (block on failure)

4. Language is English [GUIDE].
5. No product pitch: flag mentions of company products and calls to buy or
   contact sales; if a vendor product is compared, require a disclosure
   sentence of the author's relationship [GUIDE].
6. External links: not all to one company domain; at least one link to
   `kubernetes.io/docs` for main-blog posts (warning) [GUIDE].
7. Not about a single cloud provider; not criticising specific people,
   groups or businesses [GUIDE].
8. Body contains no `# ` H1; first heading level is `##`; no H5/H6; headings in
   sentence case; no links in headings [SUBMIT], [STYLE].
9. No callout shortcodes `note`, `caution`, `warning` (warning-level, since
   one security post uses one) [SUBMIT].
10. No "Further reading" section (warning, observed) [#57555, #57646].
11. Fenced code blocks have a language; shell blocks contain no `$ ` prompt
    [STYLE].
12. Markdown links only; no raw `<a>`; no `target=`; links to kubernetes.io
    are site-relative (`/docs/...`) [STYLE], observed.
13. Each Markdown link and each shortcode sits on a single line; prose is
    wrapped (warning if lines exceed ~100 characters; the threshold is ours,
    the rule only says "wrap") [STYLE].
14. "we/us/our" only if there are 2+ authors or the intro says the author
    writes on behalf of a group (warning) [SUBMIT], observed.

### 7.3 Files and front matter (block on failure)

15. Path for main blog: `content/en/blog/_posts/<YYYY>/<slug>.md` when there are
    no assets, else `content/en/blog/_posts/<YYYY>/<slug>/index.md` with assets
    in the same folder. `<YYYY>` is the current year. No date in names
    [SUBMIT], observed.
16. Path for contributor blog: `content/en/blog/<YYYY>/<slug>.md` or
    `content/en/blog/<YYYY>/<slug>/index.md` in `kubernetes/contributor-site`
    [CONTRIB-SITE].
17. `slug` matches `^[a-z0-9]+(-[a-z0-9]+)*$` and equals the file or folder
    name; for release feature blogs it starts with `kubernetes-v1-<minor>-`
    [SUBMIT], [SIGREL-COMMS].
18. Front matter is YAML between `---` lines and contains exactly, in the
    submission PR: `layout: blog`, `title` (title case, quoted), `draft: true`,
    `slug`, `author`. It must **not** contain `date` [SUBMIT].
19. `author` uses the folded block form `author: >` with one
    `[Name](https://github.com/<login>) (Affiliation)` per line, comma-separated
    when several (observed format; documented as `Name (Affiliation)`)
    [SUBMIT].
20. `canonicalUrl` only for mirrors; it must be an absolute https URL of the
    original; date equals the original's date, time at most 12 hours later
    [MIRROR].
21. Never emit `evergreen: true` or `release_announcement` [BLOG-INDEX].
22. No `**Author:**` line in the body (archetype leftover) [SUBMIT].
23. Release feature blogs: title `Kubernetes v1.<minor>: <title>` [SIGREL-COMMS].

### 7.4 Images

24. Every image is inserted with
    `{{< figure src="<file>" alt="<non-empty description>" >}}` (optional
    `caption=`); no Markdown `![]()` (warning) [GUIDE], [SUBMIT].
25. Diagrams and charts are SVG; a raster diagram is a warning that may block
    publication; screenshots and photos may be PNG/JPEG [GUIDE], [SUBMIT].
26. No Mermaid blocks; export to SVG and keep the Mermaid source in an HTML
    comment [SUBMIT].
27. Every `src` file exists in the bundle; no hot-linked images (observed
    practice; also our global rule that images are uploaded with the post).
28. No "Figure N" captions [SUBMIT].
29. Size limits: none documented. Our own soft limit (not upstream): warn above
    500 KB per raster image or 2000 px width.

### 7.5 Commits and PR (block on failure)

30. Base branch `main` of the fork's upstream; one squashed commit by the time
    of review-ready [SUBMIT].
31. Commit subject ≤ 50 characters (hard max 72), capitalised, imperative, no
    trailing period, e.g. `Add blog post on <topic>`; no `#123` or `@login` in
    the message [SUBMIT], [COMMITS]. The commit message is written by the human
    author, not generated [AI].
32. **No `Assisted-by`, `Co-developed-by`, `Co-authored-by: <AI>` or AI
    `Signed-off-by` trailers** [AI]. Human `Co-authored-by` is allowed (the
    contributor-site editor flow requires it) [CC-BLOG]. This overrides our
    default `Assisted-by: LLM` trailer for this target.
33. Git author name and email equal the CNCF CLA identity [NEWCONTENT].
34. PR title ≤ 50 characters, e.g. `Add blog post on <topic>` [OPENPR].
35. PR body uses the template headings `### Description` and `### Issue`, and
    includes: a one-paragraph summary; "The post is marked `draft: true` and
    has no publication date"; the Slack pitch link if any; "The article is
    original and has not been published elsewhere"; the AI disclosure sentence
    [PRTEMPLATE], [AI], observed.
36. The PR is opened as ready for review, not as a GitHub draft, unless it is
    an intentional placeholder [SUBMIT], observed #57646.

### 7.6 Pre-submission checklist (the user acts; the tool shows it)

37. CNCF CLA signed via EasyCLA with the same email as the commits [NEWCONTENT].
38. Pitch posted in `#sig-docs-blog` (or `#sig-contribex-comms` for the
    contributor blog), link saved for the PR body [SUBMIT].
39. Draft shared as Google Doc or HackMD with the writing buddy and editor
    [SUBMIT], [BUDDY].
40. Local or container preview built with `make serve` / `make container-serve`
    and the post renders at `/blog/<YYYY>/<MM>/<DD>/<slug>/` [PREVIEW].
41. After opening: `EasyCLA` and `deploy/netlify` checks pass; the Netlify
    preview URL is recorded [OPENPR].
42. Expect up to 4 weeks of review; respond to reviewers personally [SUBPROJECT],
    [AI].
43. After merge, a second PR "Schedule <topic> blog post" replaces
    `draft: true` with `date: YYYY-MM-DDTHH:MM:SS-08:00` on a weekday with no
    other post scheduled; the blog team usually does this, the tool may
    prepare it on request [SUBMIT], observed #60103, #59256.
44. Embargoed content goes by email to `blog@kubernetes.io`, never as a
    public PR [SUBPROJECT].

The tool must not open PRs, post to Slack or comment on GitHub by itself: in
this project every external action needs the owner's approval of the text.
