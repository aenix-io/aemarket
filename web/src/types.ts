// The wire shapes of /api (docs/design/sales.md). The server derives
// every field below `// derived`; the client draws them and decides nothing.
// The Go side is pkg/sales (model.go, derive.go, report.go).

export type Segment = "dream100" | "integrator" | "industry" | "science" | "foundation" | "community" | "other";
export type Seniority = "c_suite" | "vp" | "head" | "director" | "manager" | "senior" | "entry";
export type Role = "champion" | "decision_maker" | "technical" | "influencer" | "user" | "other";
export type TouchKind =
  | "comment_post"
  | "same_thread"
  | "comment_company_post"
  | "like"
  | "email"
  | "met"
  | "reacted"
  | "engaged"
  | "connect_sent"
  | "connect_accepted"
  | "message"
  | "offer"
  | "replied"
  | "meeting"
  | "commercial_reply"
  // the guest track: our podcast and our media
  | "podcast_invite"
  | "podcast_accepted"
  | "podcast_recorded"
  | "media_invite"
  | "media_accepted"
  | "media_published"
  // content made for a target
  | "content_shared"
  | "content_engaged"
  // the outreach sequences' LinkedIn steps
  | "profile_view"
  | "inmail"
  | "profile_viewed";
export type SignalCategory =
  | "news"
  | "funding"
  | "hiring"
  | "leadership"
  | "product"
  | "partnership"
  | "event"
  | "post"
  | "appearance"
  | "tender"
  | "other";
export type PersonStage =
  | "cold"
  | "warming"
  | "ready"
  | "invited"
  | "connected"
  | "guest"
  | "pitched"
  | "replied"
  | "commercial";
export type CompanyStage =
  | "research"
  | "warming"
  | "connected"
  | "conversation"
  | "commercial"
  | "pipedrive"
  | "parked";

export interface PipedriveLink {
  org_id?: number;
  deal_id?: number;
  pushed_at?: string;
  pushed_by?: string;
  // what Pipedrive's webhooks said of the deal since
  pipeline_id?: number;
  stage_id?: number;
  status?: string;
  stage_changed_at?: string;
  /** crm_deal_id: the deal "Create deal" opened in aemarket's own CRM. */
  crm_deal_id?: string;
}

/** Where an enriched field came from. */
export interface Provenance {
  source: string; // apollo | clay
  at: string;
}

export interface LastTouch {
  at: string; // YYYY-MM-DD
  by?: string;
  kind: TouchKind;
  person_id?: string;
}

// What wants doing, most urgent first (pkg/sales/derive.go, Attention*).
// A person: push | write | connect | invite_guest | quiet.
// A company: push | news | coverage | research | quiet.
export type Attention = "push" | "write" | "connect" | "invite_guest" | "quiet" | "news" | "coverage" | "research";

export interface Company {
  id: string;
  name: string;
  domain?: string;
  linkedin?: string;
  segment: Segment;
  tier?: number; // 1–3
  owner?: string;
  tags?: string[];
  notes?: string;
  source?: string; // where the company was found: a URL or "apollo"
  apollo_id?: string;
  parked?: boolean;
  researched_at?: string;
  research_note?: string;
  people_checked_at?: string;
  pipedrive?: PipedriveLink;
  employees?: number;
  revenue_usd?: number;
  industry?: string;
  country?: string;
  created_at?: string;
  created_by?: string;
  // derived
  stage: CompanyStage;
  people_count: number;
  engaged_count: number;
  last_touch?: LastTouch;
  quiet_days: number | null;
  last_signal?: { id: string; at: string; title: string };
  signals_30d: number;
  due: boolean;
  can_push: boolean;
  push_blocker?: string;
  attention: Attention[];
  warmth: number; // 0–100, the map's x
  interest: number; // 0–100, the map's y
  size: number; // 0–100, the bubble's area
  covered: number; // people at warming or beyond
  coverage_target: number;
  suggest_piece: boolean;
  provenance?: Record<string, Provenance>;
  sequence?: SequenceBrief; // the company's account sequence
  integrators?: IntegratorLink[]; // the integrators it bought through
  customers?: Customer[]; // derived, an integrator's: the companies that name it
  prepared?: Prep; // its rows of today's Actions, prepared for someone
}

/** An integrator a company bought through: tracked (company_id) or by name. */
export interface IntegratorLink {
  company_id?: string;
  name: string;
  what?: string;
  url?: string;
  at?: string; // a day, a month or a year
}

/** A company an integrator delivered to, as the customer's record says. */
export interface Customer {
  company_id: string;
  name: string;
  what?: string;
  url?: string;
  at?: string;
}

export interface Employment {
  company_id?: string;
  company_name: string;
  title?: string;
  until?: string;
}

// ---- assistant prep (pkg/sales/prep.go) ----

export type ExclusionReason = "broken_account" | "wrong_person" | "not_relevant" | "duplicate" | "other";

/** Why a person left every list, who decided and when; their touches stay. */
export interface Exclusion {
  reason: ExclusionReason;
  note?: string;
  by?: string;
  at?: string;
}

/** The post of a person to comment on next. */
export interface PostPick {
  url: string;
  about?: string;
  by?: string;
  at?: string;
}

/** A row of today's Actions marked as prepared for someone; it counts only on its date. */
export interface Prep {
  for: string;
  date: string;
  by?: string;
  at?: string;
}

export type SnoozeReason = "quiet_linkedin" | "other";

/** A person put off until a day: out of the day's work, back by itself on the date. */
export interface Snooze {
  until: string;
  reason: SnoozeReason;
  note?: string;
  by?: string;
  at?: string;
}

export interface PrepItem {
  kind: "person" | "company";
  id: string;
}

export interface Person {
  id: string;
  name: string;
  title?: string;
  company_id?: string;
  employer?: string;
  role?: Role;
  linkedin?: string;
  email?: string;
  location?: string;
  apollo_id?: string;
  owner?: string;
  notes?: string;
  alumni?: boolean;
  history?: Employment[];
  seniority?: Seniority; // own; empty is inferred (see level)
  segment?: Segment; // own; empty is the company's (see category)
  tier?: number; // 1 watched daily, 2 weekly, 3 background
  tags?: string[];
  source?: string; // where the person was found: a URL or "apollo"
  created_at?: string;
  created_by?: string;
  excluded?: Exclusion; // out of every list (state.excluded_people)
  snoozed?: Snooze; // the snooze on record; it holds while snoozed_now
  start_queued?: string; // the day the person entered Start warming
  snoozed_now?: boolean; // out of the day's work until snoozed.until
  post?: PostPick;
  prepared?: Prep;
  // derived
  stage: PersonStage;
  our_touches: number;
  their_reactions: number;
  last_touch?: LastTouch;
  quiet_days: number | null;
  quiet: boolean;
  ready_to_connect: boolean;
  offer_reasons: string[];
  next_step: string;
  guest_invited: boolean;
  connected_at?: string;
  attention: Attention[];
  last_public_at?: string;
  category: Segment; // effective: own, else the company's
  level?: Seniority;
  level_inferred?: boolean;
  warmth: number;
  interest: number;
  size: number;
  suggest_piece: boolean;
}

export interface Touch {
  id: string;
  at: string;
  kind: TouchKind;
  person_id?: string;
  company_id?: string;
  by?: string;
  url?: string;
  note?: string;
  content_id?: string;
}

export interface Signal {
  id: string;
  at: string;
  company_id?: string;
  person_id?: string;
  person_name?: string;
  category: SignalCategory;
  format?: string; // talk | podcast | article | webinar | interview | video
  venue?: string;
  title: string;
  url?: string;
  summary?: string;
  relevance?: number; // 1–3
  source?: string; // agent | manual
  by?: string;
  created_at?: string;
  // a tender's particulars
  deadline?: string;
  buyer?: string; // the contracting authority
  platform?: string;
  notice_id?: string;
  value?: string;
  lots?: string;
  // a presence of ours at an event
  event_id?: string;
  presence?: Presence;
  // derived
  urgency?: Urgency; // relevance; act now for a tender closing within 14 days or a talk of a person of ours within 30 days
  days_left?: number; // a tender's days until the deadline
  event_days?: number; // the days until the event a presence is at
}

export type Presence = "speaking" | "exhibiting" | "sponsoring" | "attending";

/** 3 act now, 2 worth a touch, 1 background. */
export type Urgency = 1 | 2 | 3;

export type EventKind = "ours" | "conference" | "exhibition" | "meetup" | "webinar";
export type EventRole = "organising" | "speaking" | "exhibiting" | "attending" | "considering";
export type EventRegion = "na" | "eu" | "me" | "other";

export interface SalesEvent {
  id: string;
  name: string;
  date: string;
  end_date?: string;
  location?: string;
  url?: string;
  topics?: string[];
  notes?: string;
  kind?: EventKind; // empty: ours
  role?: EventRole;
  cfp_deadline?: string;
  cfp_url?: string;
  region?: EventRegion;
  cost?: string;
  company_ids?: string[];
  person_ids?: string[];
  created_at?: string;
}

export interface Settings {
  stale_days: number;
  connect_after_touches: number;
  connect_after_reactions: number;
  batch_size: number; // 0 = automatic
  research_cycle_days: number;
  offer_window_days: number;
  event_lookahead_days: number;
  research_rules: string;
  currency: string;
  /** locale: the BCP 47 tag dates, times, numbers and money are written in; en-GB by default. */
  locale?: string;
  fx?: Record<string, number>;
  /** fx_dates: the day each rate was set, stamped by the server. */
  fx_dates?: Record<string, string>;
  /** week_start: the day the dashboards' weeks begin on. */
  week_start?: "monday" | "sunday";
  pipedrive: {
    pipeline_id?: number;
    stage_id?: number;
    deal_title_suffix?: string;
    targets?: Record<string, { pipeline_id?: number; stage_id?: number }>;
  };
  weekly_targets: { touches: number; connections: number; guest_invites: number; offers: number; meetings: number };
  people_per_company: number;
  snooze_returns_per_day?: number; // snoozed people back on one day at most; 0 no limit
  people_batch_size?: number; // people without a company in the day's Start warming
  warm_per_day?: number; // new people of the companies joining Start warming each day
  mail: { daily_cap: number; ramp_start: number; ramp_per_day: number; warmup_floor: number; sender_name?: string };
  enrichment: { monthly_credits: number; clay_people_routine?: string; clay_company_routine?: string };
  /** campaigns: the sending rules of campaigns and of sequence email; only
   *  the sequence footer switch is read outside the Email campaigns section. */
  campaigns?: { sequence_footer?: boolean | null };
  /** k8s_blog: the owner's details for Kubernetes blog submissions. */
  k8s_blog?: {
    authors?: { name: string; github?: string; affiliation: string }[];
    git_name?: string;
    git_email?: string;
    cla_email?: string;
    products?: string[];
    fork?: string;
  };
}

export type ContentKind = "article" | "post" | "episode" | "webinar" | "video";
export interface ContentPiece {
  id: string;
  title: string;
  kind: ContentKind;
  url?: string;
  published_at?: string;
  channel?: string; // habr | blog | linkedin | youtube | podcast
  person_ids?: string[];
  company_ids?: string[];
  notes?: string;
  created_at?: string;
  created_by?: string;
}
export interface ContentInput {
  title?: string;
  kind?: ContentKind;
  url?: string;
  published_at?: string;
  channel?: string;
  person_ids?: string[];
  company_ids?: string[];
  notes?: string;
}

export type FeedbackStatus = "open" | "done" | "wontfix";
export interface Feedback {
  id: string;
  element: string; // "<nearest data-fb or page> > <short CSS path>"
  route: string;
  label?: string;
  quote?: string; // the text selected
  text: string;
  author: string;
  at: string;
  status: FeedbackStatus;
  replies: { by: string; at: string; text: string }[];
}
export interface FeedbackInput {
  element: string;
  route: string;
  label?: string;
  quote?: string;
  text: string;
}

export type ActionKind =
  | "act_now"
  | "cfp"
  | "push"
  | "approve"
  | "linkedin_task"
  | "sequence_task"
  | "write"
  | "connect"
  | "invite_guest"
  | "share"
  | "ping"
  | "engage"
  | "start"
  | "news"
  | "update";
export interface ActionItem {
  person_id?: string;
  company_id?: string;
  category: Segment | ""; // "": an event's or a buyer's row, of no category
  owner?: string;
  reasons: string[];
  touch?: TouchKind; // what the do-button logs; none: the row opens
  content_id?: string;
  url?: string;
  signal?: { id: string; at: string; title: string };
  warmth: number;
  interest: number;
  quiet_days?: number | null;
  research?: boolean;
  people?: boolean;
  draft_id?: string; // an approve row's draft
  sequence?: string; // a task row's company
  step_kind?: "linkedin" | "task"; // a graph sequence's manual step
  action?: string; // view_profile … inmail, or call, meeting, other
  text?: string; // the text ready to paste
  event_id?: string; // a CFP row's event
  prepared?: Prep; // today's mark: the person's, else the company's
  post?: PostPick; // the post picked for the row's person
}
export interface ActionGroup {
  kind: ActionKind;
  title: string;
  items: ActionItem[];
  note?: string; // a line under the title, such as Start warming's pool running out
}
export interface SegmentInfo {
  id: Segment;
  person_centred: boolean;
  deals: boolean;
}

/** One week of a dossier's score lines (GET /api/history). */
export interface ScorePoint {
  week_start: string;
  week_end: string;
  warmth: number;
  interest: number;
  touches: string[];
  signals: string[];
}

export interface Today {
  date: string;
  batch_size: number;
  batch: string[]; // company ids
  due_total: number;
  people?: string[]; // person ids: the day's people without a company
  start?: string[]; // person ids: Start warming's queue of company people, the oldest first
  start_new?: string[]; // person ids: the day's new people of the queue
  start_left?: number; // cold people never queued yet
  start_left_companies?: number;
  ready: string[]; // person ids
  offers: { person_id: string; reasons: string[] }[];
  quiet: string[]; // person ids, quietest first
}

export interface SalesState {
  settings: Settings;
  companies: Company[];
  people: Person[];
  excluded_people: Person[]; // out of every list, kept for their dossier and the People toggle
  touches: Touch[];
  signals: Signal[];
  events: SalesEvent[];
  content: ContentPiece[];
  feedback: Feedback[];
  actions: ActionGroup[];
  segments: SegmentInfo[];
  today: Today;
  me: string; // the visitor's login
  /** locale and time_zone: what dates, times and numbers are written in (ui/format.ts). */
  locale?: string;
  time_zone?: string;
  /** user_names: the display name of each login that has one (Access screen). */
  user_names?: Record<string, string>;
  /** users: the logins who can work on the data (editors and admins). */
  users?: string[];
  /** role: admin, editor, viewer, or reviewer (sees only the CFP review of the forms naming them; the state is empty). */
  role?: string;
  can_write: boolean;
 can_admin?: boolean;
  /** can_strategy_read, can_strategy_write: the Strategy section's rights. */
  can_strategy_read?: boolean;
  can_strategy_write?: boolean;
 aeman_url?: string;
  pipedrive: { configured: boolean; url?: string; read_only?: boolean }; // url: https://<domain>.pipedrive.com; read_only: the hand-over is refused on this server
  // v3
  playbooks: Playbook[];
  templates: Template[];
  sequences: SequenceView[];
  drafts: Draft[];
  mailboxes: MailboxView[];
  credits: { budget: number; spent: number; left: number };
  variants?: VariantStat[]; // the A/B results of the graph playbooks' email steps
  step_stats?: StepStat[]; // how each playbook step did
  answers?: Answer[]; // the replies inbox of the sequences
  connectors: Connectors;
}

/** Product is a sibling product on the same sign-in, such as the finance
 *  portal: url is where its UI lives, access its GET /api/access. */
export interface Product {
  id: string;
  label: string;
  icon: string;
  url: string;
  access: string;
}

/** Me is GET /api/me: who the visitor is and what the server has switched
 *  on, what the shell draws before any screen loads its data. */
export interface Me {
  me: string;
  can_admin: boolean;
  can_write: boolean;
  can_strategy_read?: boolean;
  can_strategy_write?: boolean;
  aeman_url?: string;
  /** products: the sibling products (AEMARKET_PRODUCTS) the sidebar may
   *  link to; each is shown only to a visitor its access URL admits. */
  products?: Product[];
  pipedrive: SalesState["pipedrive"];
  connectors: Connectors;
  today: string;
  role?: SalesState["role"];
  locale?: string;
  time_zone?: string;
  user_names?: Record<string, string>;
  /** users: the logins who can work on the data (editors and admins). */
  users?: string[];
  /** settings: the workspace settings, as the state carries them. */
  settings?: SalesState["settings"];
}

/** Directory is GET /api/directory: every company and person by name, for
 *  the screens outside Dream 100 and the command palette. */
export interface Directory {
  companies: { id: string; name: string; domain?: string; segment?: Segment }[];
  people: { id: string; name: string; title?: string; email?: string; company_id?: string; alumni?: boolean; excluded?: boolean }[];
}

// ---- v3: connectors, mailboxes, sequences (pkg/sales/v3model.go, v3derive.go) ----

export interface Connectors {
  crm: { configured: boolean; name?: string; read_only?: boolean; webhooks: boolean };
  enrichers: string[];
  mail: { configured: boolean; provider?: string; can_connect: boolean; why?: string };
  warmup: { configured: boolean; name?: string };
  linkedin: string; // always "manual"
  fake?: boolean;
}

export interface MailboxView {
  id: string;
  email: string;
  name?: string;
  provider: string;
  daily_cap?: number; // its own; 0 is the settings'
  paused: boolean;
  connected_at: string;
  connected_by?: string;
  /** owner: whose mailbox it is; only they and admins manage it. */
  owner?: string;
  /** share_threads: the threads synced from it are shared with the team by default. */
  share_threads?: boolean;
  warmup_id?: string;
  warmup_state?: string;
  warmup_score?: number;
  warmup_at?: string;
  health_error?: string;
  health_at?: string;
  // derived
  cap_today: number;
  sent_today: number;
  ready: boolean;
  not_ready?: string;
  connected: boolean;
}

export interface Condition {
  stage_at_least?: PersonStage;
  replied?: boolean;
  no_reply_after?: string;
  bounced?: boolean;
  person_left?: boolean;
  any?: Condition[];
  all?: Condition[];
  // graph playbooks (version 2)
  connected?: boolean;
  accepted?: boolean;
  opened_profile?: boolean;
  no_change_after?: string;
  signal?: number;
  not?: Condition;
}

export interface BranchArm {
  when: Condition;
  goto: string;
}

export interface Step {
  id: string;
  send?: "email" | "linkedin_task" | "note";
  to?: string;
  template?: string;
  wait?: string;
  switch?: string;
  when?: Condition;
  unless?: Condition;
  auto?: boolean;
  task?: string;
  touch?: TouchKind;
  note?: string;
  // graph playbooks (version 2)
  linkedin?: "view_profile" | "comment_post" | "connect" | "message" | "inmail";
  email?: string;
  variants?: string[];
  thread?: string;
  branch?: BranchArm[];
  goto?: string;
  next?: string;
  after?: string;
}

export interface AccountReaction {
  stop_all?: boolean;
  create_deal?: boolean;
  relevance_at_least?: number;
  restart_at?: string;
  reason?: string;
}

export interface Reaction {
  stop?: boolean;
  log?: string;
  relevance_at_least?: number;
  restart_at?: string;
  reason?: string;
}

export interface Playbook {
  id: string;
  name: string;
  applies_to: { segment?: Segment; tier?: number; manual?: boolean };
  roles: Role[];
  steps: Step[];
  on: { replied?: Reaction; meeting?: Reaction; signal?: Reaction };
  version?: number;
  people?: { roles?: Role[]; max_parallel?: number; stagger?: string; min_seniority?: Seniority };
  schedule?: { days?: string[]; window?: string; mailbox_cap?: number };
  on_account?: { replied?: AccountReaction; meeting?: AccountReaction; signal?: AccountReaction };
}

export interface PlaybookCheck {
  playbook?: Playbook;
  problem?: string;
  problems?: { line?: number; message: string }[];
  yaml: string;
}

export interface Template {
  id: string;
  subject: string;
  body: string;
  approved_by?: string;
  approved_at?: string;
}

export type SequenceStatus = "active" | "paused" | "stopped" | "done";

export interface SeqEvent {
  at: string;
  kind: string;
  step?: string;
  person_id?: string;
  draft_id?: string;
  reason?: string;
  by?: string;
}

export interface SequenceView {
  company_id: string;
  playbook: string;
  person_id?: string;
  step?: string;
  step_since?: string;
  status: SequenceStatus;
  status_reason?: string;
  started_at?: string;
  round: number;
  history: SeqEvent[];
  // derived
  playbook_name: string;
  person_name?: string;
  step_kind?: string;
  step_label?: string;
  waiting?: string;
  task?: string;
  task_touch?: TouchKind;
  draft_id?: string;
  // graph playbooks: each person's position and the manual steps waiting
  graph?: boolean;
  positions?: SeqPersonView[];
  tasks?: SeqTask[];
}

export type SeqPersonStatus = "scheduled" | "active" | "done" | "switched" | "stopped" | "bounced" | "left" | "declined";

export interface SeqTask {
  person_id: string;
  step: string;
  kind: "linkedin" | "task";
  action: string;
  label: string;
  text: string;
  touch?: TouchKind;
  missing?: string[];
}

export interface SeqPersonView {
  person_id: string;
  status: SeqPersonStatus;
  reason?: string;
  start_at?: string;
  started_at?: string;
  step?: string;
  step_since?: string;
  visit: number;
  last_sent_at?: string;
  variants?: Record<string, string>;
  // derived
  name: string;
  role?: Role;
  step_kind?: string;
  step_label?: string;
  waiting?: string;
  task?: SeqTask;
}

export interface VariantStat {
  playbook: string;
  step: string;
  variant: string;
  sent: number;
  replied: number;
  rate: number;
}

/** StepStat: how one playbook step did over every sequence that ran it. */
export interface StepStat {
  playbook: string;
  step: string;
  reached: number;
  sent: number;
  replied: number;
  negative: number;
  bounced: number;
}

/** Answer: one answer a sequence got, read from a mailbox or logged by hand. */
export interface Answer {
  at: string;
  kind: "reply" | "negative" | "out_of_office" | "bounce" | "logged";
  company_id: string;
  person_id: string;
  playbook: string;
  step?: string;
  text?: string;
  draft_id?: string;
  touch_id?: string;
}

/** AttrTouch: the touch a meeting, lead or deal is credited to. */
export interface AttrTouch {
  channel: string;
  detail?: string;
  at?: string;
}

/** AttrOutcome: one meeting, lead or deal with what brought it. */
export interface AttrOutcome {
  kind: "meeting" | "lead" | "deal";
  at: string;
  company_id?: string;
  person_id?: string;
  deal_id?: string;
  title: string;
  status?: string;
  amount: number;
  first: AttrTouch;
  last: AttrTouch;
  touches: number;
}

/** AttrRow: what one channel, or one sequence, campaign, article or form of it, brought. */
export interface AttrRow {
  channel: string;
  detail?: string;
  meetings: number;
  leads: number;
  deals: number;
  pipeline: number;
  won: number;
}

/** AttributionReport: GET /api/attribution. */
export interface AttributionReport {
  from: string;
  to: string;
  model: "first" | "last";
  currency: string;
  channels: AttrRow[];
  details: AttrRow[];
  outcomes: AttrOutcome[];
  totals: AttrRow;
}

/** EnrolResult: what enrolling a list of companies did, or would do. */
export interface EnrolResult {
  playbook: string;
  dry_run: boolean;
  started: { company_id: string; name: string }[];
  skipped: { company_id: string; name: string; reason: string }[];
  failed: { company_id: string; name: string; reason: string }[];
  counts: Record<string, number>;
}

export interface SequenceBrief {
  playbook: string;
  status: SequenceStatus;
  step_label?: string;
  person_id?: string;
  waiting?: string;
}

export type DraftStatus = "waiting" | "approved" | "sent" | "skipped" | "failed" | "sending";

export interface Draft {
  id: string;
  company_id: string;
  person_id: string;
  playbook: string;
  step: string;
  round: number;
  template: string;
  to: string;
  subject: string;
  body: string;
  personal?: string;
  missing?: string[];
  auto?: boolean;
  edited?: boolean;
  status: DraftStatus;
  mailbox_id?: string;
  thread_id?: string;
  created_at: string;
  decided_by?: string;
  decided_at?: string;
  sent_at?: string;
  reply?: string;
  reply_at?: string;
  error?: string;
}

export interface DraftInput {
  subject?: string;
  body?: string;
  personal?: string;
}

export interface SendResult {
  draft: Draft;
  sent: boolean;
  waiting?: string;
}

export interface PlanItem {
  date: string;
  company_id: string;
  person_id?: string;
  kind: string; // start | email | task | switch | skip | done | restart | note
  text: string;
}

// Request bodies.
export interface CompanyInput {
  name?: string;
  domain?: string;
  linkedin?: string;
  segment?: Segment;
  tier?: number;
  owner?: string;
  tags?: string[];
  notes?: string;
  parked?: boolean;
  employees?: number;
  revenue_usd?: number;
  industry?: string;
  country?: string;
  integrators?: IntegratorLink[];
}
export interface PersonInput {
  name?: string;
  title?: string;
  company_id?: string;
  employer?: string;
  role?: Role | "";
  linkedin?: string;
  email?: string;
  location?: string;
  owner?: string;
  notes?: string;
  seniority?: Seniority | "";
  segment?: Segment | "";
}
export interface TouchInput {
  kind: TouchKind;
  person_id?: string;
  company_id?: string; // required when person_id is absent (a company-page touch)
  at?: string; // default: today
  url?: string;
  note?: string;
  content_id?: string;
}
export interface SignalInput {
  company_id?: string;
  person_id?: string;
  person_name?: string;
  category: SignalCategory;
  format?: string;
  venue?: string;
  title: string;
  url?: string;
  summary?: string;
  relevance?: number;
  at?: string;
  deadline?: string;
  buyer?: string;
  platform?: string;
  notice_id?: string;
  value?: string;
  lots?: string;
  event_id?: string;
  presence?: Presence;
}
/** An event to add or edit: on an edit, the fields given change ("" clears), the lists given replace. */
export interface EventInput {
  name?: string;
  date?: string;
  end_date?: string;
  location?: string;
  url?: string;
  topics?: string[];
  notes?: string;
  kind?: EventKind;
  role?: EventRole | "";
  cfp_deadline?: string;
  cfp_url?: string;
  region?: EventRegion | "";
  cost?: string;
  company_ids?: string[];
  person_ids?: string[];
}
export interface MoveInput {
  company_id?: string; // a tracked company
  employer?: string; // or an untracked one; neither = left, employer unknown
  title?: string;
}
export interface PassInput {
  research?: boolean;
  people?: boolean;
  note?: string;
}
export interface ImportInput {
  csv: string;
  segment: Segment;
  tier?: number;
  dry_run: boolean;
  /** legal_basis: why the imported people may be mailed; required. */
  legal_basis?: "consent" | "legitimate_interest" | "contract" | "none";
  legal_note?: string;
}
export interface ImportRow {
  action: "create" | "update" | "skip";
  kind: "company" | "person";
  name: string;
  company?: string;
  changes?: string[]; // fields an update fills
  reason?: string; // why skipped, or a warning ("works at X now — use Move")
}
export interface ImportResult {
  format: "people" | "companies";
  rows: ImportRow[];
  created: { companies: number; people: number };
  updated: { companies: number; people: number };
  skipped: number;
  /** undo_id: the activity-log entry that undoes an applied import. */
  undo_id?: string;
}
export interface PushInput {
  person_ids: string[];
}
export interface PushResult {
  org_id: number;
  deal_id: number;
  deal_url?: string;
}

// The pipeline report (GET /api/pipeline), computed from the CRM's deals; url is the deal's page in the CRM (/crm/deals/<id>).
export interface ReportDeal {
  id: number;
  title: string;
  org?: string;
  pipeline?: string;
  stage?: string;
  status: string;
  value: number;
  at?: string;
  lost_reason?: string;
  url?: string;
  company_id?: string;
}
export interface PipelineReport {
  generated_at: string;
  currency: string;
  totals: {
    open_value: number;
    open_count: number;
    weighted_value: number;
    open_value_30d_ago: number;
    new_30d_value: number;
    new_30d_count: number;
    new_prev_30d_value: number;
    new_prev_30d_count: number;
    won_30d_value: number;
    won_30d_count: number;
    lost_30d_value: number;
    lost_30d_count: number;
    win_rate_90d: number | null;
    avg_days_to_win: number | null;
    overdue_count: number;
    overdue_value: number;
  };
  pipelines: {
    id: number;
    name: string;
    open_value: number;
    open_count: number;
    stages: { id: number; name: string; probability: number; count: number; value: number; weighted: number }[];
  }[];
  weekly_new: { week_start: string; count: number; value: number }[];
  monthly: { month: string; won_value: number; won_count: number; lost_value: number; lost_count: number }[];
  forecast: { bucket: string; count: number; value: number; weighted: number }[]; // "overdue", "YYYY-MM"…, "later", "undated"
  moved: ReportDeal[];
  lost_recent: ReportDeal[];
  overdue: ReportDeal[];
  from_sales: ReportDeal[];
  unknown_currencies?: string[];
}

// Errors are problem+json: { title, status, detail, code }.

// GET /api/progress?segment=dream100&weeks=12
export interface ProgressActivity {
  our_touches: number;
  reactions: number;
  connect_sent: number;
  connected: number;
  guest_invites: number;
  guests: number;
  offers: number;
  replies: number;
  meetings: number;
  pushed: number;
}
export interface ProgressWeek {
  week_start: string; // Monday
  people: Record<PersonStage, number>; // as the week ended
  companies: Partial<Record<CompanyStage, number>>;
  activity: ProgressActivity;
  advanced: number; // people who moved up a stage in the week
}
export interface Progress {
  segment: string;
  weeks: ProgressWeek[]; // oldest first, this week last
  now: {
    companies: number;
    engaged: number;
    connected: number;
    conversation: number;
    commercial: number;
    pipedrive: number;
    on_schedule: number;
    people: number;
    guests: number;
    by_stage: Record<PersonStage, number>;
  };
  pace: { metric: "touches" | "connections" | "guest_invites" | "offers" | "meetings"; done: number; target: number; expected: number }[];
  movers: { person_id: string; from: PersonStage; to: PersonStage }[];
}
