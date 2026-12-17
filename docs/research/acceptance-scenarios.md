# aemarket: personas, scenarios and acceptance roles

Status: research input for the pre-release pass, 2026-12-17.
Related design documents: `docs/design/crm.md` (data model, migration, campaigns, outreach, forms) and `docs/design/crm-ux.md` (layout, keyboard, lists, board, record page).

This document serves two kinds of agents. Persona agents walk the product as one of six users and try to finish concrete scenarios; each scenario has a start state, the steps in the persona's own words and a success check that a script or a screenshot can confirm. Acceptance agents then walk the whole suite as one of ten reviewer roles and tick a checklist of items that are each checkable on a running build. The scenarios and checklists are grounded in what real users of Pipedrive, HubSpot, Attio, Close, Folk, Salesforce, Apollo, Instantly, Lemlist, Mailchimp, Brevo, Typeform, Tally, Sessionize, Pretalx, Buffer and Typefully say in reviews, forums and help centres; the evidence comes first, with sources.

The suite is assumed to have these sections in the left vertical navigation: **CRM** (deals, pipelines, companies, people, activities, tasks, mail, files, dashboards), **Outreach** (sequences), **Newsletters** (campaigns, audiences, deliverability), **Forms** (lead forms, CFP), **Content** (articles, AI edits, crossposting, channels), **Dream 100** (relationship map, daily actions) and **Settings**. Scenario steps name these sections so that a walkthrough also tests whether people find their way between them.

---

## 1. Evidence: how people use these tools and where they fail

### 1.1 Sales CRM (Pipedrive, HubSpot, Attio, Close, Folk, Salesforce)

**Jobs to be done.** A small B2B team uses a CRM to see every open deal on one board, to know what to do today (activities and reminders), to keep the history of conversations with a company in one place and to forecast revenue. Pipedrive is chosen for its simple visual pipeline, and reviewers consistently praise ease of use while naming reporting as the most frequent weakness: on Capterra 39% of 180 negative reviews mention limited advanced reporting, and G2 summaries list reporting and automation limits among the top complaints ([Capterra: Pipedrive reviews](https://www.capterra.com/p/132666/pipedrive/reviews), [G2: Pipedrive reviews](https://www.g2.com/products/pipedrive/reviews?qs=hubspot), [NetHunt: top Pipedrive problems](https://nethunt.com/blog/top-pipedrive-problems-users-complain-about-and-how-to-solve-them/)). Close users value having calls, email and the pipeline in one window without switching apps, and complain about dropped calls, thin inbox management and shallow reporting ([ZoomInfo: Close review](https://pipeline.zoominfo.com/sales/close-crm-review), [G2: Close reviews](https://www.g2.com/products/close-io/reviews)). Attio is praised for flexibility and criticised for a hard start and limited reports; Folk is chosen by founders who left HubSpot because it was "too complex", and draws complaints about contact import ([Capsule: Attio alternatives](https://capsulecrm.com/blog/attio-crm-alternatives/), [G2: Attio reviews](https://www.g2.com/products/Attio/reviews), [Capterra: folk reviews](https://capterra.com/p/251534/folk/reviews/), [TechRadar: Attio review](https://www.techradar.com/pro/software-services/attio-crm-review)).

**Why reps resist a CRM.** Manual data entry is the chief complaint: an Introhive survey cited by HubSpot found about five and a half hours a week of data entry per rep and that 88% of users do not enter complete contact information; reps see the CRM as a tool for management to watch them and keep shadow spreadsheets ([HubSpot: why reps hate CRM](https://blog.hubspot.com/sales/why-your-sales-reps-hate-crm-software), [HubSpot: manual data entry](https://blog.hubspot.com/sales/manual-data-entry-is-salespeoples-chief-crm-complaint), [Nutshell: why reps quit CRMs](https://www.nutshell.com/fi/blog/reasons-why-sales-reps-quit-their-crms), [Clari](https://clari.com/blog/why-sales-reps-hate-using-crm)). The figures come from vendor blogs, but the direction is consistent: every field we force on a solutions engineer is a reason he stops logging.

**Duplicates.** Pipedrive merges imported people only when name plus organisation, phone or email match, so two people with the same name can be created; deals have no duplicate check at all; organisations are matched by address ([Pipedrive: avoid duplicates during import](https://support.pipedrive.com/en/article/how-to-avoid-duplicates-during-an-import)). Reviewers report that only admins can merge and that merges cannot be batched ([Capterra: Pipedrive reviews](https://www.capterra.com/p/132666/Pipedrive/reviews/?rating=3)).

**Currency and lost reasons.** Pipedrive converts currencies for reports through Open Exchange Rates "for statistical purposes only", and keeps reconverting won deals after they close, which users say breaks historical revenue reports ([Pipedrive: currency conversion](https://support.pipedrive.com/en/article/how-is-currency-converted-in-pipedrive), [Pipedrive community: fix conversion on won deals](https://community.pipedrive.com/discussion/3344/fix-currency-conversions-when-deals-are-won)). Lost reasons are a list curated by an admin, freeform by default in older versions ([Pipedrive: lost reasons](https://support.pipedrive.com/en/article/lost-reasons)).

**Undo and restore.** Pipedrive restores deleted deals for 30 days, singly or in bulk from Tools and apps, and the rules for who may restore differ by plan ([Pipedrive: restore deleted deals](https://support.pipedrive.com/en/article/how-can-i-restore-deleted-deals), [Pipedrive: restore data](https://support.pipedrive.com/en/article/restore-data)).

**Migration out of Pipedrive.** Exports are flat CSVs; activities, notes and files export separately; custom fields appear under internal hash IDs and must be mapped to labels; logged emails are not available through the API, so mail history has to be rebuilt from the mailbox; automations and field definitions do not transfer ([Pipedrive: exporting data](https://support.pipedrive.com/en/article/exporting-data-from-pipedrive), [Rework: exporting from Pipedrive](https://resources.rework.com/guides/data-migration/exporting-from-pipedrive), [Coupler: Pipedrive common issues](https://docs.coupler.io/sources/category/crm/pipedrive/common-issues), [HubSpot community: Pipedrive emails](https://community.hubspot.com/t/pipedrive-emails-hubspot/143483)).

**Moving from HubSpot.** People who switch from HubSpot ask what they will miss; HubSpot itself argues that its marketing, service and a single "sales workspace" with leads, tasks and deals are what Pipedrive lacks ([Pipedrive community thread](https://community.pipedrive.com/discussion/comment/38714), [HubSpot: Pipedrive vs HubSpot](https://www.hubspot.com/comparisons/pipedrive-vs-hubspot?src=bl-po)). For our new-rep persona this means they expect sequences, a task queue and contact timelines in one place.

### 1.2 Outreach (Apollo, Instantly, Lemlist, HubSpot sequences)

**Jobs to be done.** Find people who fit the ideal customer profile, enrol them in a multi-step sequence across email and LinkedIn, stop when they reply or book a meeting, and hand warm replies to the deal owner. HubSpot unenrols a contact on reply and on a meeting booked through a sequence link, and out-of-office replies usually do not unenrol; users have asked for years for finer control over this ([HubSpot: unenroll from sequence](https://knowledge.hubspot.com/sequences/unenroll-from-sequence), [HubSpot community: reply unenrollment](https://community.hubspot.com/t/turning-off-unenrollment-trigger-for-email-reply/95068)).

**Failure points.** Apollo's most common complaint is stale or wrong contact data, especially mobile numbers outside the US; people also complain of being cold-called after their personal number appeared in Apollo ([G2: Apollo reviews](https://www.g2.com/products/apollo-io/reviews), [ZoomInfo: Apollo reviews](https://pipeline.zoominfo.com/sales/apollo-reviews)). Lemlist's deliverability is praised by some users and criticised by others; Lemlist is picked over Instantly where sequences include LinkedIn steps per rep ([Reply.io: Instantly vs Lemlist](https://reply.io/blog/instantly-vs-lemlist/), [Woodpecker: Lemlist vs Instantly](https://woodpecker.co/blog/lemlist-vs-instantly/)). LinkedIn does not publish invitation limits; tools observe about 100 invitations a week for most accounts, LinkedIn's help centre forbids third-party automation, and restricted accounts recover by pausing for days and then acting manually ([PhantomBuster: LinkedIn limits](https://phantombuster.com/blog/linkedin-automation/linkedin-connection-request-limits-myth/), [DesignRush: LinkedIn invite limits](https://news.designrush.com/linkedin-connection-request-limits), [NetHunt: LinkedIn limits](https://help.nethunt.com/en/articles/9090804-linkedin-for-sales-platform-limits-and-best-practices)). Our design keeps LinkedIn steps manual for this reason.

### 1.3 Newsletters (Mailchimp, Brevo)

**Jobs to be done.** Build an audience from the CRM and forms, compose a newsletter, send it, see who opened and clicked, and keep the list healthy. Mailchimp separates "unsubscribed" (valid address, opted out) from "cleaned" (hard bounce or repeated soft bounces); cleaned contacts can be emailed again only if the person re-subscribes through a form ([GlockApps: Mailchimp cleaned](https://glockapps.com/blog/mailchimp-cleaned-email-meaning/), [Mystrika: cleaned contacts](https://blog.mystrika.com/the-complete-guide-to-understanding-cleaned-contacts-in-mailchimp/)). Reviews complain about support and billing for contacts that are not mailable ([ActiveCampaign: why users leave Mailchimp](https://www.activecampaign.com/blog/why-users-are-leaving-mailchimp), [Trustpilot: Mailchimp](https://www.trustpilot.com/review/us14.admin.mailchimp.com)). Brevo users report sudden account suspensions over bounce rates or during new-account review, with sending paused while the provider investigates ([Trustpilot: Brevo](https://trustpilot.com/review/brevo.com), [Brevo: sending status](https://help.brevo.com/hc/en-us/articles/360017299259), [Brevo community: suspended](https://community.brevo.com/t/your-account-has-been-suspended-for-non-compliance-with-our-terms-of-use/6145)).

**Rules the product must enforce.** Gmail and Yahoo require SPF, DKIM and DMARC for bulk senders, a user-reported spam rate kept below 0.1% and never at 0.3% or higher, and one-click unsubscribe by RFC 8058 (`List-Unsubscribe` plus `List-Unsubscribe-Post`) honoured within two days, alongside a visible link in the body ([Google: sender guidelines](https://support.google.com/a/answer/14229414), [Customer.io: Gmail and Yahoo requirements](https://customer.io/learn/deliverability/email-sending-requirements-gmail-yahoo.md), [Bird: Gmail and Yahoo requirements](https://bird.com/docs/knowledge-base/deliverability/gmail-yahoo-requirements)). CAN-SPAM requires a valid postal address and honouring opt-outs within 10 business days ([FTC: CAN-SPAM compliance guide](https://www.ftc.gov/business-guidance/resources/can-spam-act-compliance-guide-business)); GDPR requires that the sender can demonstrate consent (Art. 7).

### 1.4 Forms and CFP (Typeform, Tally, Sessionize, Pretalx)

**Forms.** Typeform users describe bot floods that ruin data and cost money, because both Typeform and Zapier bill per response or task; Typeform does not expose the submitter IP to filters ([Typeform community: spam robot](https://community.typeform.com/build-your-typeform-7/my-typeform-got-hit-by-a-spam-robot-1633/index2.html), [OOPSpam: Typeform spam](https://oopspam.com/blog/typeform-form-spam)). Tally offers reCAPTCHA as a block placed before submit ([Tally: reCAPTCHA](https://tally.so/help/recaptcha)). HubSpot community members treat a honeypot as a supplementary layer that bots increasingly bypass ([HubSpot: prevent spam form submissions](https://knowledge.hubspot.com/forms/prevent-spam-form-submissions), [HubSpot community: honeypot](https://community.hubspot.com/t/add-honeypot-to-form-for-spam-protection/73734)).

**CFP.** Pretalx runs one review phase at a time, hides speaker names per phase or per team, can anonymise proposal text, restricts teams to tracks, supports assigned-only visibility "to prevent conflicts of interest", lets reviewers see others' reviews only after submitting their own, and allows abstaining; it has no dedicated conflict-of-interest declaration ([Pretalx: review](https://docs.pretalx.org/user/review/)). Conferences on Pretalx rely on self-declared conflicts: reviewers click "Abstain" on proposals they helped write and tell chairs about friendships ([PyCon DE reviewer guidelines](https://pioneershub.github.io/conference/guidelines/reviewers), [SciPy reviewer guidelines](https://scipy-conference.readthedocs.io/ja/latest/manual/program/reviewer_guidelines.html), [Fedora Flock Pretalx guide](https://docs.fedoraproject.org/es/commops/flock/cfp-pretalx-reviewer-guidelines/)). Sessionize offers Stars, Yes/No and Comparison evaluation modes with statistics for organisers, and the Linux Foundation runs its CFPs there ([Sessionize: evaluation modes](https://sessionize.com/playbook/evaluation-modes-explained), [Sessionize: Linux Foundation case](https://sessionize.com/playbook/case-study-linux-foundation)).

### 1.5 Content and crossposting (Buffer, Typefully, Kubernetes blog)

**Crossposting.** Typefully publishes to X, LinkedIn, Threads, Bluesky, Mastodon and Substack Notes, auto-splits long X drafts into threads at a chosen maximum length and uses `---` for manual breaks; typical limits are X 280, LinkedIn 3000, Threads 500, Bluesky 300 and Mastodon 500, the last depending on the instance ([Typefully: where can I publish](https://support.typefully.com/en/articles/8728077-what-and-where-can-i-publish-with-typefully), [Typefully changelog: auto-split](https://typefully.com/changelog/better-thread-auto-split-for-drafts-99), [Circleboom: posts that do not fit X and Bluesky](https://circleboom.com/blog/why-your-post-wont-fit-x-and-bluesky-when-you-cross-post-and-3-fixes/)). Buffer explains that LinkedIn tokens live 60 days, that a Company Page can be refreshed only by its Super Admin, and that a refresh that fails needs the app removed from LinkedIn's permitted services ([Buffer: refreshing a channel](https://support.buffer.com/hc/en-us/articles/360038961173), [Buffer: keeping channels connected](https://support.buffer.com/hc/en-us/articles/360038655073), [Buffer: LinkedIn](https://support.buffer.com/articles/using-linkedin-with-buffer-K7tRkGD3mH)).

**Kubernetes blog.** The blog accepts only original English content not published anywhere else, even on a low-traffic personal blog; no vendor pitches, no articles about a specific cloud provider, no criticism of named people or companies, no large code dumps; content must apply broadly to upstream Kubernetes; illustrations use the Hugo `figure` shortcode with `alt`, preferably SVG; links point to official Kubernetes docs and must not lead only to one company's blog ([Kubernetes: blog guidelines](https://kubernetes.io/docs/contribute/blog/guidelines)). Authors pitch in `#sig-docs-blog`, sign the CLA, are paired with an editor and a writing buddy, and open a PR adding `content/en/blog/_posts/YYYY/<short-title>.md` (or a folder with `index.md` and assets) with front matter `layout: blog`, quoted `title`, `draft: true`, optional `slug`, and `author: >` listing "Name (Affiliation)" entries; the date is set by the blog team, headings start at `##`, commits are squashed, the draft merges first and a follow-up PR publishes it; review takes up to several weeks and is slower during release windows ([Kubernetes: article submission](https://www.kubernetes.io/docs/contribute/blog/article-submission/), [Kubernetes: contributing to blogs](https://kubernetes.io/docs/contribute/blog)).

### 1.6 Accessibility baseline

WCAG 2.2 AA adds, among others, Focus Not Obscured (focused elements not fully hidden by sticky bars), Dragging Movements (every drag has a single-pointer alternative, which matters for the pipeline board), Target Size Minimum (24 by 24 CSS pixels), Consistent Help, Redundant Entry and Accessible Authentication ([W3C: What's new in WCAG 2.2](https://www.w3.org/WAI/standards-guidelines/wcag/new-in-22/), [WebAIM: WCAG 2.2](https://webaim.org/standards/wcag/wcag22)).

### 1.7 What the evidence means for the test plan

The scenarios below put weight where real users fail: on import and duplicates, on currency and reporting correctness, on sequences that do not stop when they should, on unsubscribe and bounce handling that has legal consequences, on form spam, on reviewer anonymity and conflicts, on post length and expired social tokens, and on the amount of typing a reluctant user must do.

---

## 2. Personas

Each persona has an attention budget (how long they will try before giving up) and an irritation threshold (what makes them abandon or work around the tool). Persona agents must stop and report when either is exceeded.

### P1. Alex, technical founder who sells himself

- **Background.** Co-founder of a 12-person open-source infrastructure company; maintainer, product owner and the person who closes most enterprise deals. Sells support and subscriptions to cloud providers and telcos in the EU, the Gulf and Central Asia.
- **Comes from.** Pipedrive for four years (custom fields grown organically, several pipelines), Gmail, Apollo for prospecting, spreadsheets for the forecast, Google Docs for proposals.
- **Goals.** See in one minute which deals need him today; keep the forecast honest in USD while contracts are in EUR, CHF and USD; never lose a thread with a strategic account; run the Dream 100 programme without a separate tool.
- **Attention budget.** Two to five minutes per task, often between calls; a 30-minute block once a week for the pipeline review.
- **Irritation threshold.** Low. Leaves at the second unexplained error, any lost data, or a wizard that asks questions he has already answered. Expects keyboard shortcuts and a command palette.
- **Device.** 14-inch laptop most of the day; phone between meetings and while travelling (checks today's tasks, logs a call, reads a reply).
- **Accessibility.** Mild eye strain in the evening; uses dark mode and browser zoom at 125%.

### P2. Maria, account executive who just joined from HubSpot

- **Background.** Four years as an AE at a SaaS vendor using HubSpot Sales Hub; first week at our company; owns the "cloud providers, DACH" segment.
- **Comes from.** HubSpot (sequences, task queue, meetings links, contact timeline, deal board), LinkedIn Sales Navigator, Calendly.
- **Goals.** Understand inherited deals fast; enrol prospects in sequences without breaking anything; hit a weekly activity target; trust that replies stop sequences.
- **Attention budget.** Patient during onboarding (an hour on day one), then three minutes per task.
- **Irritation threshold.** Medium. Gets frustrated when names differ from HubSpot without explanation ("where is my task queue?"), when she cannot tell whether an email was sent, or when bulk actions cannot be undone.
- **Device.** 15-inch laptop with an external monitor; phone for LinkedIn tasks on the go.
- **Accessibility.** None declared; relies heavily on browser search (Ctrl+F) and hover tooltips.

### P3. Lena, marketing manager for newsletters, website forms and content

- **Background.** Marketing generalist with a journalism degree; runs the monthly newsletter (about 9,000 subscribers), website forms, webinar registrations and the company's social channels.
- **Comes from.** Mailchimp (moved to Brevo last year after a pricing change), Typeform and HubSpot forms, Buffer for social, Google Docs for drafts, Canva.
- **Goals.** Send a good-looking newsletter without code; keep deliverability healthy; route form leads to sales with the source attached; publish one article to every channel in its native format; get the AI to tighten copy without inventing facts.
- **Attention budget.** Long sessions (one to two hours) for composing; short checks for stats.
- **Irritation threshold.** Medium-high for composing, very low for anything that looks like it could send to the wrong list. Anxious about compliance after a Brevo sending pause.
- **Device.** Laptop; checks stats and approves social posts on a phone.
- **Accessibility.** Dyslexia: prefers clear sans-serif text, generous spacing and spell-check in every text field; avoids dense tables.

### P4. Dr. Sven, conference programme chair running a CFP

- **Background.** Principal engineer at a partner company and volunteer programme chair of the company's annual conference; reviewed for KubeCon and several community conferences.
- **Comes from.** Sessionize (Linux Foundation events) and Pretalx (community events), spreadsheets for scheduling.
- **Goals.** Open the CFP with tracks and a code of conduct; recruit 12 reviewers; run a blind review with conflicts handled; reach a balanced programme; send accept and reject emails with a waitlist; keep speaker data out of sales hands unless speakers agree.
- **Attention budget.** Evenings and weekends, 30–60 minutes at a time over six weeks.
- **Irritation threshold.** Low for anything that breaks anonymity or mis-sends a decision email; medium for UI roughness.
- **Device.** Desktop with two monitors at home; tablet for reading proposals in the evening.
- **Accessibility.** Colour vision deficiency (deuteranopia): cannot rely on red and green score colours.

### P5. Ravi, solutions engineer who hates CRMs

- **Background.** Senior Kubernetes engineer doing technical presales: demos, proof-of-concept clusters, security questionnaires, architecture calls.
- **Comes from.** Salesforce at a previous employer (forced logging, many mandatory fields), Notion, GitHub, Slack.
- **Goals.** Log a call outcome in under 30 seconds; see what the customer runs before a call; attach the PoC plan and questionnaire; be told only about deals where he is needed.
- **Attention budget.** Thirty seconds per update; leaves the tab after that.
- **Irritation threshold.** Very low. Any mandatory field he cannot answer, any modal that blocks the keyboard, any email notification storm makes him stop logging and fall back to Slack.
- **Device.** Linux laptop with a tiling window manager, Firefox, keyboard only; narrow window (about 900 px wide) beside a terminal.
- **Accessibility.** Keyboard-only by preference; needs visible focus and no drag-only actions.

### P6. Olya, part-time assistant and SDR

- **Background.** Works 20 hours a week from a different time zone (UTC+5 while the founder is in UTC+1); does LinkedIn connection and message tasks, enriches companies, enters data from business cards and conference badge scans, cleans duplicates.
- **Comes from.** Google Sheets, LinkedIn on the phone, some Apollo, no formal CRM training.
- **Goals.** Clear her daily task list for the Dream 100 accounts; copy messages to LinkedIn without errors; import a CSV of 300 conference leads cleanly; never touch deals she should not.
- **Attention budget.** Methodical, can spend long periods on repetitive work, but needs every step to be obvious.
- **Irritation threshold.** Medium; afraid of breaking something, so a missing undo or an unclear warning stops her completely.
- **Device.** Older 13-inch laptop at 1366×768 and an Android phone; often on a slow connection.
- **Accessibility.** English is her second language; relies on clear wording and browser translation; uses Russian as the browser locale.

---

## 3. Scenarios

Format for every scenario: **Start** (state of data and accounts), **Steps** (in the persona's words), **Check** (what must be true at the end, observable in the UI or by query). Scenarios marked *(edge)* come from the complaints in section 1.

### P1. Alex, technical founder

**P1-1. Morning triage in two minutes.**
Start: 140 open deals across three pipelines, 9 activities due today, 3 overdue, 2 new form leads overnight.
Steps: "I open the app and want to see what I must do today. I tick off two tasks, reschedule one overdue call to Thursday, and open the deal that has a new email from the customer."
Check: the home screen shows today's and overdue items for Alex only, ordered by due time in his time zone; completed tasks move to done with a timestamp; the rescheduled call shows Thursday at the same local time; the new email is visible on the deal timeline.

**P1-2. Migration from Pipedrive, first pass.** *(edge)*
Start: a full Pipedrive account with 4 pipelines, 1,900 deals, 6,500 people, 2,100 organisations, 48 custom fields (including hash-ID columns), activities, notes, files and lost reasons; API token available.
Steps: "I connect Pipedrive, map the custom fields, run the import, and then check that my biggest deals look the same as in Pipedrive."
Check: record counts per object match the source exactly or the gap is listed with reasons; every custom field has a human label, not a hash; deal values, currencies, stages, owners, won and lost dates and lost reasons match for a sample of 20 deals chosen by value; notes and activities sit on the right deal and person; the import report is downloadable; running the import again does not create duplicates.

**P1-3. Migration leaves logged emails behind.** *(edge)*
Start: after P1-2, deals have no email history because Pipedrive does not export logged emails.
Steps: "Connect my Gmail and pull the history for the people in my CRM."
Check: past threads with known contacts attach to the right person, company and open deal; personal or unrelated threads are not imported; the number of linked threads is shown; mail from addresses not in the CRM is not turned into contacts without asking.

**P1-4. Forecast in USD with EUR and CHF contracts.** *(edge)*
Start: 12 open deals in EUR, 5 in CHF, 9 in USD; 8 won deals from earlier quarters in EUR.
Steps: "Show me the forecast for next quarter in dollars, weighted by stage, and last year's won revenue."
Check: each deal keeps its own currency on the record; the report states the conversion date and rate source; won deals are converted at the rate of their won date and do not change when today's rate changes; the weighted total equals the sum of value × probability computed independently; changing the display currency does not modify stored values.

**P1-5. Losing a deal with a reason.** *(edge)*
Start: a deal in "Negotiation" with a telco.
Steps: "They chose a competitor. Mark it lost, pick the reason, add a note on who won."
Check: a lost reason from the managed list is required (or "Other" with text); the deal leaves the board but stays findable; the lost-reasons report counts it under that reason; reopening the deal restores its stage.

**P1-6. Duplicate company after a conference.** *(edge)*
Start: "Deutsche Telekom" and "Deutsche Telekom AG" exist as two companies with people and one deal each.
Steps: "Merge these two, keep the AG name and the domain."
Check: the merge preview shows which values win field by field; after merge, all people, deals, activities, mail and files point to the surviving company; the merged-away record redirects; undo is available or the merge is recorded in history with the losing values.

**P1-7. Dream 100 daily actions.**
Start: 100 target accounts, 37 with mapped stakeholders, a daily-actions list generated for today.
Steps: "I want to see the five accounts where I should act today and why, do two actions and skip one for a week."
Check: each suggested action names the account, the person, the reason and the channel; done actions log as activities on the account; the skipped item reappears after seven days and not before; the relationship map shows the new touch.

**P1-8. Proposal sent from inside the deal.**
Start: an open deal with a primary contact and a CC'd CTO.
Steps: "Write the proposal email from the deal, attach the PDF, schedule it for 9:00 their time tomorrow."
Check: the email goes from Alex's Gmail, appears in his Sent folder and on the deal; send time is 9:00 in the recipient's stored time zone; the file appears in the deal's files; a reply threads back to the deal.

**P1-9. Phone: log a call after a meeting.**
Start: Alex on a phone, a meeting just ended.
Steps: "Find the company, log the call with two lines of notes, create a follow-up in a week."
Check: the flow works at 390 px width without horizontal scrolling; targets are at least 24×24 px; the activity and the follow-up appear on desktop immediately.

**P1-10. Weekly pipeline review with bulk changes and undo.** *(edge)*
Start: 30 stale deals with no activity for 60 days.
Steps: "Filter deals without activity for 60 days, move 18 of them to a 'Nurture' pipeline at once, then I realise I included two I wanted to keep. Undo."
Check: the saved filter returns exactly the stale deals; bulk move reports how many changed; undo restores all 18 (or individual restore works for the two); history on each deal shows the move and the revert.

**P1-11. Handing over the segment to Maria.**
Start: 40 deals and 120 people in DACH owned by Alex.
Steps: "Reassign the DACH deals and their open activities to Maria, keep me as follower on the three biggest."
Check: ownership changes on deals and on future activities, not on completed history; Maria gets one summary notification, not 160; Alex still sees the three followed deals.

**P1-12. Review an AI-edited article before publishing.**
Start: an article draft in Content, sent to the AI for tightening.
Steps: "Show me what the AI changed, accept the cuts, reject the new paragraph it invented, then crosspost."
Check: a diff view shows every change; rejected changes do not reappear; facts not present in the original are flagged; crossposting uses the accepted version.

### P2. Maria, new AE from HubSpot

**P2-1. First login and orientation.**
Start: invited user, role "Sales", owns 0 records.
Steps: "Accept the invite, connect my Gmail and calendar, find where my tasks are, which deals are mine, and where sequences live."
Check: invite flow completes without admin help; Gmail and calendar connect by OAuth with clear scopes; the navigation exposes Tasks, Deals, Outreach; a search for "task queue" or "sequences" in the command palette leads to the right place.

**P2-2. Build a three-step sequence with a LinkedIn task.**
Start: Outreach section empty for Maria; templates exist.
Steps: "Email on day 1, LinkedIn connection request on day 3 as a task for me, follow-up email on day 6 if no reply. Business days only, 9–17 in the prospect's time zone."
Check: the sequence saves with the branch condition; the LinkedIn step creates a task with the prepared text and profile link, not an automated LinkedIn action; preview shows real send times for a prospect in Berlin and one in Dubai; weekends are skipped.

**P2-3. Enrol 40 prospects, some already in other sequences.** *(edge)*
Start: 40 people selected; 3 are in Alex's active sequence; 2 unsubscribed from marketing; 1 has a hard-bounced address.
Steps: "Enrol them all."
Check: the tool lists the 6 conflicts with reasons before enrolling and enrols 34; nobody is in two sequences at once unless explicitly allowed; unsubscribed and bounced people are excluded.

**P2-4. Reply stops the sequence; out-of-office does not.** *(edge)*
Start: 34 enrolled; one replies "interested, call me", one sends an auto-reply.
Check: the replying person is unenrolled immediately, a task "reply received" appears for Maria and the thread is on the person and company; the auto-reply is recognised and the sequence continues or pauses by policy; no further email goes to the replier, verified in the send log.

**P2-5. A meeting booked by another colleague stops outreach to the whole account.** *(edge)*
Start: two people from the same company enrolled; Alex books a meeting with a third person there.
Check: account-level rule pauses or flags both enrolments; Maria is notified once with the reason.

**P2-6. Inherited deal: understand the history fast.**
Start: a deal reassigned from Alex with 70 timeline items.
Steps: "Tell me what has happened here and what is next."
Check: timeline filters by type (mail, calls, notes, stage changes); the next scheduled activity is at the top; an AI or manual summary, if offered, cites the timeline items it used.

**P2-7. Wrong currency on a new deal.** *(edge)*
Start: Maria creates a deal and the default currency is USD; the customer is Swiss.
Steps: "I entered 120,000 but it should be CHF. Fix it."
Check: currency can be changed after creation; the value is not silently converted; reports pick up the change; history shows old and new currency.

**P2-8. Reminder across time zones.** *(edge)*
Start: Maria in Berlin, prospect in Singapore.
Steps: "Remind me to call at 10:00 Singapore time tomorrow."
Check: the reminder shows both her local time (03:00) and the contact's time, warns that it is outside her working hours, fires at the right instant, and survives a daylight-saving change between now and the reminder.

**P2-9. Bulk edit of a custom field and undo.** *(edge)*
Start: 25 deals selected by filter.
Steps: "Set 'Deployment' to 'On-prem' for all of them. Oops, three were cloud. Undo and redo it right."
Check: the confirmation states how many records will change; undo restores the previous per-record values, not a blank; audit history shows both operations.

**P2-10. Weekly activity report for her manager.**
Start: one week of activity.
Steps: "Show my calls, emails, meetings and LinkedIn tasks this week, compared with last week."
Check: counts equal the underlying activities; LinkedIn tasks count when marked done; the dashboard can be shared with the manager without giving edit rights.

**P2-11. Missing HubSpot feature: meetings link.**
Steps: "I want to send my booking link in the email."
Check: either a native booking link exists and creates a meeting activity with the deal attached, or an external link (Calendly) can be inserted and the booked meeting syncs from the calendar to the right contact.

### P3. Lena, marketing manager

**P3-1. Set up the sending domain.**
Start: newsletters section without a verified domain.
Steps: "Connect news.example.com so Gmail does not put us in spam."
Check: the setup shows the exact SPF, DKIM and DMARC records to add; verification checks DNS and reports each record's status; sending is blocked until DKIM and DMARC pass; a link explains the Gmail and Yahoo rules in one sentence each.

**P3-2. Compose the monthly newsletter with blocks and AI.**
Start: a template with header, article cards and footer.
Steps: "Add three articles from the Content section, ask the AI to write a short intro in our tone, send a test to myself and to Alex."
Check: article cards pull title, image and link; the AI intro is editable and marked as AI-drafted until edited; test emails arrive with correct images and links; dark-mode rendering in Gmail and Apple Mail is legible; the footer contains the postal address and a working unsubscribe link.

**P3-3. Choose the audience safely.** *(edge)*
Start: 9,200 contacts; 410 unsubscribed; 230 cleaned (hard bounces); 1,100 imported from a conference without newsletter consent.
Steps: "Send to everyone who subscribed, plus webinar attendees who opted in."
Check: the recipient count is shown with exclusions broken down by reason; contacts without consent are excluded by default and cannot be included without a recorded legal basis; a final confirmation names the audience and the count.

**P3-4. Unsubscribe from Gmail's one-click button.** *(edge)*
Start: newsletter sent.
Steps: (as a recipient) "Click Unsubscribe next to the sender in Gmail."
Check: the message carries `List-Unsubscribe` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click`; a POST without cookies unsubscribes the person; the CRM person shows the unsubscribe with date and source within minutes; sales emails from the CRM are unaffected unless the person opted out of all mail; the next newsletter excludes the person.

**P3-5. Bounces and a complaint after a send.** *(edge)*
Start: 9,000 sent; 1.8% hard bounces from an old list; 4 spam complaints.
Check: hard-bounced addresses become non-mailable and the person record says why; soft bounces retry and become non-mailable after the configured count; complaints suppress the address and appear in the campaign report; if bounce or complaint rates exceed thresholds, the next send is held with an explanation instead of going out.

**P3-6. Website lead form with routing.**
Start: Forms section, website on Hugo.
Steps: "Create a 'Talk to sales' form with name, work email, company, cluster size and message; embed it on the pricing page; new leads go to Alex's pipeline as a lead with source 'pricing page'."
Check: the embed snippet works on a static site; a test submission creates or updates the person and company without duplicating existing ones; the lead carries form name, page URL and UTM parameters; Alex gets one notification.

**P3-7. Spam wave on the form.** *(edge)*
Start: a bot sends 500 submissions in 10 minutes, some with links and disposable domains.
Check: honeypot, timing and rate limiting stop most; suspected spam lands in a quarantine list, not in the CRM; Lena can release a false positive with one action; nobody is notified 500 times; legitimate submissions during the wave still arrive.

**P3-8. Webinar registration with double opt-in.**
Steps: "Registration form for the January webinar; registrants who tick the newsletter box get a confirmation email first."
Check: registrants without the tick are not added to the newsletter; the consent record stores time, form version, wording shown and IP; unconfirmed registrants are not subscribed.

**P3-9. Crosspost an article to every network in its native format.** *(edge)*
Start: a 1,400-word article in Content, approved.
Steps: "Publish to our blog, LinkedIn page, Mastodon, X, Facebook, Telegram, dev.to and Habr, and record a short YouTube description."
Check: each network has its own preview: X as a thread or a short post within 280 characters per post with the link; Mastodon within the instance limit (fetched from the instance, default 500); LinkedIn up to 3,000 characters with the image uploaded, not linked; Telegram within 4,096 characters (1,024 for a media caption); dev.to with canonical URL to the original; Habr in its markup; overflow is never cut mid-word without warning; per-network scheduling and status are visible.

**P3-10. Expired LinkedIn token.** *(edge)*
Start: the LinkedIn page channel was connected 61 days ago.
Check: the channel shows "needs reconnecting" before a scheduled post fails; scheduled posts to it are held, not lost; the reconnect flow states that a page Super Admin must do it; after reconnecting, held posts can be released in one action.

**P3-11. Kubernetes blog submission package.**
Start: a vendor-neutral technical article in Content.
Steps: "Prepare it for the Kubernetes blog."
Check: the publisher runs a checklist based on the official guidelines (original, unpublished elsewhere including our blog, no vendor pitch, no specific cloud provider focus, links to official docs and diverse sources, `##` headings, figures with `alt`, SVG preferred); it generates `content/en/blog/_posts/YYYY/<slug>.md` or a bundle folder with front matter `layout: blog`, quoted `title`, `draft: true`, `slug`, `author: >` with "Name (Affiliation)", no date; it reminds about the CLA and the pitch in `#sig-docs-blog`; and it blocks crossposting of the same article to other channels until the Kubernetes post is published, because prior publication disqualifies it.

**P3-12. AI edit stays within the facts.**
Steps: "Ask Claude to shorten the article by a third for LinkedIn."
Check: the shortened version contains no numbers, names or claims absent from the source; differences are shown; the original remains unchanged.

### P4. Dr. Sven, programme chair

**P4-1. Open the CFP.**
Steps: "Create the CFP with three tracks, a 1,000-character abstract limit, speaker bio, code-of-conduct consent, and a deadline at 23:59 Anywhere on Earth."
Check: the public form shows the deadline converted to the visitor's time zone and stated in AoE; the form closes at the exact instant; CoC consent is required and stored.

**P4-2. Speakers submit and edit.**
Check: a speaker can save, return by magic link and edit until the deadline; co-speakers can be added; a second submission from the same email links to the same speaker profile; confirmation emails arrive.

**P4-3. Recruit reviewers with limited access.**
Steps: "Invite 12 reviewers, each to one or two tracks, without giving them any CRM access."
Check: reviewers see only the CFP review screen and their tracks; they cannot see CRM records, speaker emails or other forms.

**P4-4. Blind review.** *(edge)*
Check: speaker names, companies, bios and photos are hidden from reviewers; free-text fields where speakers named their employer are flagged for the chair to redact; the chair can see identities; exports for reviewers are anonymised too.

**P4-5. Conflict of interest.** *(edge)*
Start: a reviewer works at the same company as two submitters; another co-wrote a proposal.
Check: reviewers can declare conflicts and abstain; the system also flags conflicts automatically by matching reviewer and speaker email domains and co-author lists; conflicted proposals are not assigned to them and their scores, if any, are excluded and visible as excluded to the chair.

**P4-6. Reviewers do not see others' scores first.**
Check: a reviewer sees other reviews only after submitting their own (if that mode is chosen); the setting is per phase.

**P4-7. Colour-blind friendly scoring dashboard.**
Check: scores are distinguishable without colour (numbers, icons or patterns); contrast meets AA.

**P4-8. Decide and notify, with a waitlist.** *(edge)*
Steps: "Accept 24, waitlist 6, reject the rest; send emails in two batches; one accepted speaker withdraws and the first waitlisted is promoted."
Check: decision emails go only to the intended groups, verified against the send log; no reviewer comments leak into rejection emails unless chosen; the promotion sends one acceptance email and updates the programme.

**P4-9. Speakers and sales: consent.** *(edge)*
Check: speakers who did not consent to marketing are not added to newsletters or sequences; sales sees a speaker in the CRM only if the speaker agreed or is already a contact; the chair can see which speakers agreed.

**P4-10. Spam and duplicate submissions.** *(edge)*
Check: a bot submitting 50 identical proposals is quarantined; a speaker who submitted the same talk twice is flagged and can merge or withdraw one.

### P5. Ravi, solutions engineer

**P5-1. Log a call outcome in 30 seconds with the keyboard.**
Start: Ravi in a 900 px window.
Steps: "Open the command palette, find the deal, log a call 'PoC scoping done, 3 nodes, Ceph', set next step 'send PoC plan' for Friday."
Check: done with keyboard only, under 30 seconds for a practised user; no mandatory field outside call type and outcome; focus is visible and returns to a sensible place after saving.

**P5-2. Pre-call brief.**
Check: the company page shows the stack fields (Kubernetes distribution, virtualisation, storage), open deals, the last three interactions and open questions on one screen at 900 px without horizontal scroll.

**P5-3. Attach the PoC plan and a security questionnaire.**
Check: files upload by drag and by file picker (single-pointer alternative); appear on the deal and company; versions are kept when a new file with the same name is uploaded; large files (50 MB) upload with progress and can be resumed or retried.

**P5-4. Notifications only where he is needed.** *(edge)*
Check: Ravi receives notifications only for deals where he is a participant or is mentioned; he can switch email notifications to a daily digest; a stage change on 30 deals in a bulk edit does not produce 30 emails.

**P5-5. Mandatory fields at stage change.** *(edge)*
Start: moving a deal to "Technical validation" requires "PoC success criteria".
Check: the requirement is explained in place; the board drag is not silently reverted; there is a keyboard-only way to move stages (Dragging Movements); a draft value can be saved.

**P5-6. Mention a colleague.**
Steps: "@Alex in a note: customer wants a discount, I said no."
Check: Alex gets one notification linking to the note; the mention is plain text in exports.

**P5-7. Read-only for finance fields.**
Check: Ravi cannot see or edit fields marked finance-only (discount approvals); hidden fields are also absent from API responses and exports for his role.

**P5-8. Works in Firefox on Linux.**
Check: all scenarios above pass in current Firefox ESR; no feature depends on Chrome-only APIs.

### P6. Olya, assistant and SDR

**P6-1. Daily LinkedIn task list.**
Start: 25 LinkedIn tasks for Dream 100 contacts due today in her time zone.
Steps: "Open each task, copy the message, open the profile, send it in LinkedIn by hand, mark done; skip ones whose profile is gone."
Check: each task has one-click copy and an open-profile link; "done" and "cannot do (reason)" are both available; the weekly invitation count she has done is shown against a configurable safe limit (default 100 a week); nothing is sent to LinkedIn automatically.

**P6-2. Import 300 badge-scan leads from a CSV.** *(edge)*
Start: CSV in UTF-8 with Cyrillic and German names, some rows with Excel-mangled phone numbers and semicolon separators; 40 people already exist.
Check: the importer detects separator and encoding; preview shows mapping and the first rows; existing people are matched by email first and offered for merge with a diff; phone numbers are not converted to scientific notation; every created record carries the import batch ID and source "KubeCon EU booth"; the whole batch can be reverted in one action.

**P6-3. Find and merge duplicates.** *(edge)*
Check: a duplicates view groups likely duplicates by email, domain plus name, and LinkedIn URL; merge keeps both emails as additional addresses; Olya can merge if her role allows it, and if not, she can propose a merge for an admin.

**P6-4. Enrich a company.**
Check: she can paste a LinkedIn company URL or domain and fill fields; enriched values show their source and date; she cannot overwrite a field that an owner has locked.

**P6-5. Permissions: she cannot touch deals.**
Check: deal values and stages are read-only or hidden for her role; attempts via API with her token return 403; she can still create people, companies and tasks.

**P6-6. Slow connection and small screen.**
Start: 1366×768, throttled to "Slow 4G".
Check: the task list is usable without horizontal scroll; saving a task shows progress and does not double-submit on repeated clicks; a lost connection during save shows an error and keeps her input.

**P6-7. Russian browser locale and translation.**
Check: dates, numbers and currencies follow the chosen locale; English strings are short and plain enough for browser translation; no text is baked into images; translated UI does not break layout.

**P6-8. Mistake in a bulk tag and undo.** *(edge)*
Steps: "I tagged 200 people 'Dream 100' instead of 20."
Check: undo removes the tag from exactly the 200 and leaves earlier tags intact.

**P6-9. Reminder in her time zone for the founder's meeting.** *(edge)*
Check: a task Alex assigns "for tomorrow 10:00" shows in her list in her local time with Alex's time noted; due dates without a time remain all-day in both zones and do not shift to the previous day.

**P6-10. Phone: mark tasks done between other work.**
Check: on Android Chrome at 360 px the daily list, copy message and mark done work; long-press does not trigger unwanted selection; the session survives a day without re-login.

---

## 4. Acceptance reviewer roles

Each reviewer works on a release candidate loaded with the migrated Pipedrive data (or a sanitised copy of the same size) and records evidence (screenshot, query output, HAR, log line) for each item. An item passes only with evidence.

### R1. Data integrity after the Pipedrive migration

- [ ] Object counts (pipelines, stages, deals, people, organisations, activities, notes, files, products, lost reasons, users) equal the source counts from the Pipedrive API; differences are listed with reasons.
- [ ] Every Pipedrive custom field exists with its label, type, options and order; no column remains under a hash ID.
- [ ] For 50 deals sampled across value, age, status and pipeline: title, value, currency, stage, owner, probability, expected close date, won/lost time, lost reason and all custom fields match.
- [ ] Person–organisation and deal–person links match; no orphaned activities or notes.
- [ ] Notes keep formatting (HTML to the editor's format) and original timestamps and authors.
- [ ] Files are present, open, and have correct size and hash.
- [ ] Re-running the import is idempotent (source IDs stored; no new records on a second run).
- [ ] Duplicate people created by Pipedrive's matching rules are reported for review, not merged automatically.
- [ ] Users with deactivated Pipedrive accounts are mapped to a placeholder owner, not dropped.
- [ ] Gmail history backfill links threads only to known contacts and reports counts.
- [ ] A rollback (delete everything from import batch X) works on a staging copy.

### R2. Sales analytics and forecast correctness

- [ ] Weighted pipeline equals an independent SQL sum of value × stage probability for the same filter.
- [ ] Won revenue per quarter uses the exchange rate at won date and does not change on later rate updates.
- [ ] Display-currency switch changes only presentation; stored values and currency codes are untouched.
- [ ] Conversion rate source and date are visible on every money report.
- [ ] Deals moved between pipelines are counted once; stage-duration metrics handle backward moves.
- [ ] Lost-reason report totals equal the number of lost deals in the period.
- [ ] Activity reports count by completion time in the user's time zone; week boundaries follow the workspace setting.
- [ ] Dashboards respect permissions: a user never sees totals that include deals they cannot open.
- [ ] Filters with "is empty" and "is not" treat null values consistently in lists and reports.
- [ ] CSV export of a report reproduces the on-screen numbers.

### R3. UX consistency and keyboard

- [ ] The left navigation shows CRM, Outreach, Newsletters, Forms, Content, Dream 100 and Settings with the same order and icons on every page; the active section is marked.
- [ ] The command palette opens from every page and reaches every section, every record type and common actions (new deal, log call, new task).
- [ ] Every action reachable by mouse is reachable by keyboard, including stage moves on the board.
- [ ] Shortcuts are listed in a help overlay and do not fire while typing in a field.
- [ ] Every destructive or bulk action states the count of affected records and offers undo or restore.
- [ ] Empty, loading and error states exist for every list and say what to do next.
- [ ] Terms are consistent across sections (one word for deal, one for company, one for task).
- [ ] Inline edit saves on Enter and cancels on Escape everywhere.
- [ ] Unsaved changes are protected when leaving a page.
- [ ] Record pages fit at 900 px width without horizontal scroll.

### R4. Accessibility, WCAG 2.2 AA

- [ ] axe-core reports zero serious or critical issues on each main page (home, board, list, record, sequence editor, newsletter editor, form builder, CFP review, content editor, settings).
- [ ] Contrast at least 4.5:1 for text and 3:1 for UI components in light and dark themes.
- [ ] Focus is always visible and never fully hidden by sticky headers or toasts (2.4.11).
- [ ] Drag-and-drop on the board, field reorder and block editor has a single-pointer and keyboard alternative (2.5.7).
- [ ] Interactive targets are at least 24×24 CSS px or have the required spacing (2.5.8).
- [ ] Status not conveyed by colour alone (scores, stages, deliverability status).
- [ ] Screen reader (NVDA with Firefox, VoiceOver with Safari) can complete P1-1, P5-1 and P3-6; toasts are announced via live regions.
- [ ] Forms (including public lead forms and the CFP) have labels, error messages tied to fields, and do not ask for information already given (3.3.7).
- [ ] Login does not rely on cognitive tests; passkeys or OAuth allowed (3.3.8); CAPTCHA, if used, has an accessible alternative.
- [ ] Zoom to 200% and reflow at 320 px keep content usable.
- [ ] Public forms and the unsubscribe page meet the same criteria.

### R5. Performance with real data volume

- [ ] Data set: at least the migrated volume ×3 (6,000 deals, 20,000 people, 200,000 activities, 50,000 emails, 30,000 newsletter contacts).
- [ ] Board with 500 open deals renders interactively in under 2 s on a mid-range laptop; scrolling stays smooth.
- [ ] Lists with 20,000 rows paginate or virtualise; filter change returns in under 1 s at p95.
- [ ] Global search returns in under 500 ms at p95.
- [ ] Bulk edit of 1,000 records completes with progress and without timeouts.
- [ ] Newsletter send to 30,000 recipients finishes within the configured rate limits and does not slow the CRM UI.
- [ ] Gmail sync of a mailbox with 100,000 messages backfills in the background without blocking.
- [ ] Dashboard with 10 widgets loads in under 3 s.
- [ ] Slow 4G and 1366×768 (P6) remain usable; JS bundle size budget is recorded.
- [ ] No N+1 queries in record page loads (checked in query logs).

### R6. Security and permissions

- [ ] Roles (admin, sales, SE, assistant, marketing, CFP reviewer) enforce visibility and edit rights in UI, API, exports, search and notifications alike.
- [ ] CFP reviewers have no access to CRM data; speakers' emails are hidden from them.
- [ ] Field-level restrictions (finance fields) apply to API responses and CSV export.
- [ ] Object IDs are not guessable across tenants or roles (IDOR checks on deals, files, forms, submissions).
- [ ] OAuth tokens for Gmail, LinkedIn, Mastodon, X, Facebook, YouTube, Telegram, dev.to and Habr are encrypted at rest, scoped minimally and revocable; disconnecting removes them.
- [ ] Public form endpoints validate input, limit size and rate, and do not reflect HTML (XSS) into the CRM or notification emails.
- [ ] Newsletter and content editors sanitise HTML; uploaded files are served with safe content types.
- [ ] CSRF protection on all state-changing requests; one-click unsubscribe is the only cookie-less POST and changes nothing but subscription state.
- [ ] Audit log records logins, exports, permission changes, merges, bulk edits and deletions with actor and time.
- [ ] Sessions expire and can be revoked; 2FA or SSO available for admins.
- [ ] Secrets never appear in logs, error pages or front-end bundles.

### R7. Email deliverability and compliance (GDPR, CAN-SPAM, Gmail and Yahoo rules)

- [ ] Sending domain requires SPF, DKIM (2048-bit) and DMARC before bulk sends; alignment verified.
- [ ] Every newsletter has `List-Unsubscribe` with HTTPS URL and `List-Unsubscribe-Post: List-Unsubscribe=One-Click`, and a visible unsubscribe link in the body.
- [ ] One-click unsubscribe takes effect immediately and in any case within two days; CAN-SPAM opt-outs within 10 business days.
- [ ] Footer includes a valid postal address and sender identity.
- [ ] Hard bounces suppress the address at once; soft bounces after a configured count; complaints (feedback loops) suppress immediately.
- [ ] Sends are held automatically when complaint rate approaches 0.1% or bounce rate exceeds the configured threshold.
- [ ] Consent records (time, source, wording, IP, form version) exist for every subscriber; imports require a legal-basis choice.
- [ ] Double opt-in available and on by default for public forms.
- [ ] Data subject requests: export and erase a person across CRM, newsletters, forms, CFP and outreach logs; erased addresses stay in a hashed suppression list.
- [ ] Outreach sequences respect global unsubscribes and per-domain daily caps; sales mail and marketing mail suppression are distinct and documented.
- [ ] Tracking pixels and link tracking can be turned off per campaign; privacy notice link present.
- [ ] Seed test (Gmail, Outlook, Yahoo, a corporate Microsoft 365) lands in the inbox for a sample campaign; result recorded.

### R8. Forms, CFP and anti-spam

- [ ] Embed works on a static site (Hugo), in an iframe and as a script; styling follows the host page reasonably.
- [ ] Honeypot, minimum fill time, rate limit per IP and per form, disposable-domain check and optional CAPTCHA (accessible) are configurable.
- [ ] Spam goes to quarantine; release and delete work; no CRM records or notifications are created for quarantined submissions.
- [ ] Submissions create or update person and company without duplicates; UTM, referrer and page URL are stored.
- [ ] Notification routing by field value (country, cluster size) works; one notification per submission.
- [ ] File upload fields enforce type and size limits and scan files.
- [ ] CFP: deadline in AoE closes exactly; speakers edit until deadline; co-speakers; consent to CoC stored.
- [ ] CFP review: anonymity per phase and team, identifying text flagged, conflicts declared and auto-detected by domain, conflicted scores excluded, hidden peer reviews until own review submitted, abstain option.
- [ ] Decision emails go to the chosen groups only; preview and test send available; waitlist promotion works.
- [ ] Speaker data does not flow into marketing or sales without consent.

### R9. i18n, copy and content publishing formats

- [ ] UI copy follows the project style guide: plain English, full sentences in messages, no jargon, consistent terms; every error message says what happened and what to do.
- [ ] Dates, times, numbers and currencies follow the user's locale; time zone shown where ambiguity is possible (reminders, sends, deadlines).
- [ ] Names in Cyrillic, German umlauts, Turkish dotted I, Arabic (right-to-left) display and sort correctly; search is accent-insensitive.
- [ ] CSV import and export handle UTF-8 with and without BOM and both comma and semicolon separators.
- [ ] Crossposting previews per network enforce native limits and formats: X 280 per post with thread split at sentence boundaries; Mastodon limit fetched from the instance; LinkedIn 3,000; Telegram 4,096 or 1,024 for captions; Facebook link preview; YouTube title 100 and description 5,000 characters; dev.to front matter with `canonical_url`; Habr markup with headings and images uploaded to Habr.
- [ ] Images are uploaded natively to each network, not linked to a repository.
- [ ] Kubernetes blog publisher produces correct path, front matter (`layout: blog`, `title`, `draft: true`, `slug`, `author: >`), `##` headings, `figure` with `alt`, no date; runs the guideline checklist; blocks prior publication elsewhere.
- [ ] AI edits are shown as a diff; no new facts are introduced without being flagged.
- [ ] Expired or revoked channel tokens (LinkedIn every 60 days) are detected before posting, and posts are held, not lost.

### R10. Reliability and recovery

- [ ] Every send (newsletter, sequence step, crosspost) is idempotent: a worker crash and restart does not send twice; verified by killing the worker mid-send.
- [ ] Scheduled jobs (reminders, sequence steps, scheduled posts) fire after a restart and across a daylight-saving change.
- [ ] Gmail and social API rate limits and 5xx errors are retried with backoff; permanent failures are surfaced on the item with a retry action.
- [ ] Deleted records go to a restore area for at least 30 days; bulk restore works.
- [ ] Undo exists for bulk edits, merges (or merge history with restorable values) and import batches.
- [ ] Database backups run daily and a restore to a new instance has been tested; restore time recorded.
- [ ] Webhooks and form submissions accepted during a database outage are queued, not lost.
- [ ] Health and error dashboards exist; an alert fires when sending is paused or a channel is disconnected.
- [ ] Upgrading the release candidate over the previous version keeps data, settings and scheduled jobs; migrations are reversible or a tested rollback exists.
- [ ] Offline or flaky network in the browser never loses typed text in notes, emails and articles (draft autosave).

---

## 5. How to run the pass

Persona agents run one scenario per session from a clean browser profile with the persona's device, locale and viewport, three runs each, and report confusion points against the attention budget and irritation threshold together with screenshots. Acceptance agents run after the persona pass, reuse the confirmed persona findings as test cases, and fill their checklist with evidence. Every confirmed finding becomes an automated test (Playwright for UI, Go tests for services) before the release is tagged.
