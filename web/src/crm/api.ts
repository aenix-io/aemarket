// Small typed clients of the CRM's REST routes (docs/design/crm.md, "REST").
// CRM screens read through these, never through /api/state. Each screen adds
// what it needs here; keep additions additive.

import { request } from "../api";

const BASE = "/api/crm";

function qs(params: Record<string, string | string[] | number | undefined>): string {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === "") {
      continue;
    }
    if (Array.isArray(v)) {
      if (v.length) {
        u.set(k, v.join(","));
      }
    } else {
      u.set(k, String(v));
    }
  }
  const s = u.toString();
  return s ? `?${s}` : "";
}

// ---- activities and the tasks inbox ----

export type ActivityKind = "task" | "call" | "meeting" | "email" | "deadline" | "lunch";

export const ACTIVITY_KINDS: readonly ActivityKind[] = ["task", "call", "meeting", "email", "deadline", "lunch"];

export interface Activity {
  id: string;
  kind: ActivityKind;
  subject: string;
  due?: string;
  due_time?: string;
  duration_min?: number;
  done?: boolean;
  done_at?: string;
  owner?: string;
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
  note?: string;
  location?: string;
  remind_at?: string;
  reminded_at?: string;
  created_at?: string;
  created_by?: string;
  updated_at?: string;
}

export interface NamedRef {
  id: string;
  name: string;
}

export interface TaskView extends Activity {
  deal_title?: string;
  company_name?: string;
  people: NamedRef[];
  show_on?: string;
  snoozed_until?: string;
  overdue: boolean;
}

export interface NextStepView {
  deal_id: string;
  deal_title: string;
  company_id?: string;
  company_name?: string;
  owner?: string;
  subject: string;
  due?: string;
  overdue: boolean;
  stage_name?: string;
}

export interface TaskList {
  today: string;
  tasks: TaskView[];
  next_steps: NextStepView[];
  total: number;
  owners: string[];
  /** care: the open deals nothing is planned on, and the stale ones. */
  care?: DealCareView[];
}

/** DealCareView: an open deal without a next step, or left in its stage
 *  longer than the stage allows. */
export interface DealCareView {
  deal_id: string;
  deal_title: string;
  company_id?: string;
  company_name?: string;
  person_ids?: string[];
  owner?: string;
  stage_name?: string;
  amount?: number;
  currency?: string;
  no_step: boolean;
  rotting: boolean;
  days_in_stage?: number;
}

export interface TaskQuery {
  /** owner: a login, "me", or empty for everyone. */
  owner?: string;
  status?: "open" | "done";
  kinds?: string[];
  q?: string;
  limit?: number;
}

/** ActivityInput: an edit; a missing key leaves a field as it is, "" clears it. */
export interface ActivityInput {
  kind?: ActivityKind;
  subject?: string;
  due?: string;
  due_time?: string;
  duration_min?: number;
  owner?: string;
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
  note?: string;
  location?: string;
  remind_at?: string;
}

// ---- deals ----

export interface DealView {
  id: string;
  title: string;
  company_id?: string;
  person_ids?: string[];
  pipeline_id?: string;
  stage_id?: string;
  status: "lead" | "open" | "won" | "lost";
  owner?: string;
  amount?: number;
  currency?: string;
  expected_close?: string;
  deal_type?: string;
  source?: string;
  next_step?: string;
  next_step_at?: string;
  won_at?: string;
  lost_at?: string;
  lost_reason?: string;
  created_at?: string;
  pipeline_name?: string;
  stage_name?: string;
  amount_report: number;
  report_currency: string;
  fx_missing?: boolean;
  /** fx: the rate the amount converted at: fixed at the close or the table's, with its day. */
  fx?: { currency: string; report: string; rate?: number; set_on?: string; fixed?: boolean; missing?: boolean };
  weighted: number;
  effective_probability: number;
  days_in_stage?: number;
  rotting?: boolean;
  next_step_overdue?: boolean;
  past_expected_close?: boolean;
}

export interface DealQuery {
  ids?: string[];
  q?: string;
  status?: string;
  owner?: string;
  limit?: number;
}

// ---- the timeline of a record ----

export interface TimelineEntry {
  kind: "activity" | "note" | "mail" | "file" | "touch" | "campaign";
  at: string;
  activity?: Activity;
  note?: { id: string; body: string; by?: string; at: string; pinned?: boolean };
  mail?: { id: string; subject: string; messages?: { from?: string; at?: string; body_text?: string }[] };
  file?: { id: string; name: string; by?: string; at: string };
  touch?: { id: string; kind: string; at: string; note?: string; by?: string };
  campaign?: { campaign_id?: string; name?: string; subject?: string; status?: string };
}

// ---- the dashboards (pkg/sales/crm_report.go) ----

export type Segment = "dream100" | "integrator" | "foundation" | "community" | "industry" | "science" | "other" | "none";

export const SEGMENTS: readonly Segment[] = ["dream100", "integrator", "foundation", "community", "industry", "science", "other", "none"];

export interface DashStage {
  id: string;
  name: string;
  probability: number;
  count: number;
  amount: number;
  weighted: number;
  deal_ids: string[];
}

export interface DashPipeline {
  id: string;
  name: string;
  count: number;
  amount: number;
  weighted: number;
  deal_ids: string[];
  stages: DashStage[];
}

export interface DashForecast {
  bucket: string;
  count: number;
  amount: number;
  weighted: number;
  pipeline: number;
  best_case: number;
  commit: number;
  omitted: number;
  /** deal_ids: the deals counted; omitted_ids those their owners left out. */
  deal_ids: string[];
  omitted_ids: string[];
}

export interface DashBooking {
  month: string;
  count: number;
  won: number;
  new_business: number;
  expansion_renewal: number;
  other: number;
  new_arr: number;
  deal_ids: string[];
}

export interface DashWinGroup {
  key: string;
  won: number;
  lost: number;
  rate: number | null;
  won_amount: number;
  median_days_to_win: number | null;
  deal_ids: string[];
}

export interface DashStageConversion {
  stage_id: string;
  name: string;
  entered: number;
  advanced: number;
  rate: number | null;
  median_days: number | null;
  deal_ids: string[];
}

export interface DashConversion {
  pipeline_id: string;
  name: string;
  stages: DashStageConversion[];
  /** excluded: deals imported from Pipedrive left out, their stage history being rebuilt. */
  excluded: number;
  excluded_ids: string[];
}

/** DashFXMissing: a currency without a rate; its deals count at par. */
export interface DashFXMissing {
  currency: string;
  deals: number;
  deal_ids: string[];
}

/** DashRate: a currency converted by the fx table's rate (set on set_on), and the closed deals at their own fixed rates. */
export interface DashRate {
  currency: string;
  rate: number;
  set_on?: string;
  table_deals: number;
  fixed_deals: number;
}

export interface DashLostReason {
  reason: string;
  count: number;
  amount: number;
  deal_ids: string[];
}

export interface DashSourceRow {
  key: string;
  name?: string;
  leads: number;
  deals: number;
  pipeline: number;
  won: number;
  deal_ids: string[];
}

export interface DashDealRef {
  id: string;
  title: string;
  owner?: string;
  pipeline_id?: string;
  stage_id?: string;
  amount: number;
  expected_close?: string;
  days?: number;
}

export interface DashHygieneList {
  count: number;
  amount: number;
  deal_ids: string[];
  deals: DashDealRef[];
}

export interface DashActivityWeek {
  week: string;
  week_start: string;
  owner: string;
  tasks: number;
  calls: number;
  meetings: number;
  other: number;
  activity_ids: string[];
  deal_ids: string[];
}

export interface DashOverdue {
  activity_id: string;
  kind: ActivityKind;
  subject: string;
  owner?: string;
  due: string;
  days_overdue: number;
  deal_ids: string[];
}

export interface DashFormWeek {
  week: string;
  week_start: string;
  submissions: number;
  with_deal: number;
  deal_ids: string[];
}

export interface DashForm {
  form_id: string;
  title: string;
  submissions: number;
  with_deal: number;
  spam: number;
  deal_ids: string[];
  weeks: DashFormWeek[];
}

export interface DashOutreachLine {
  segment: Segment;
  companies: number;
  companies_with_deal: number;
  open_deals: number;
  pipeline: number;
  won_deals: number;
  won: number;
  company_ids: string[];
  deal_ids: string[];
}

export interface Dashboard {
  generated_at: string;
  currency: string;
  from: string;
  to: string;
  time_zone: string;
  week_start: string;
  unconverted_currencies: string[];
  fx_missing: DashFXMissing[];
  rates: DashRate[];
  pipelines: DashPipeline[];
  forecast: DashForecast[];
  bookings: { months: DashBooking[]; total: DashBooking };
  win_rate: { period: DashWinGroup; months: DashWinGroup[]; by_source: DashWinGroup[]; by_segment: DashWinGroup[] };
  conversion: DashConversion[];
  lost_reasons: DashLostReason[];
  sources: { by_source: DashSourceRow[]; by_campaign: DashSourceRow[]; by_form: DashSourceRow[]; by_detail?: DashSourceRow[] };
  hygiene: { no_next_step: DashHygieneList; past_expected_close: DashHygieneList; rotting: DashHygieneList; no_amount: DashHygieneList };
  activity: { weeks: DashActivityWeek[]; overdue: DashOverdue[] };
  forms: DashForm[];
  outreach: DashOutreachLine[];
  owners?: DashOwner[];
  // The blocks of docs/design/dashboards-v2.md (crm_report_motion.go).
  movement: DashMovement;
  contact: DashContact;
  aging: DashAging[];
  work: DashWorkWeek[];
  funnel: DashFunnel[];
  gaps: DashGap[];
  accounts: DashAccount[];
  breakdown: { by_source: DashBreakRow[]; by_region: DashBreakRow[]; by_segment: DashBreakRow[] };
  inbound: DashInboundWeek[];
}

export interface DashMoveList {
  count: number;
  amount: number;
  deal_ids: string[];
}

export interface DashMoveWeek {
  week: string;
  week_start: string;
  created: number;
  advanced: number;
  slipped: number;
  won: number;
  lost: number;
  deal_ids: string[];
}

/** DashMovement: what happened to the deals in the period and per week. */
export interface DashMovement {
  created: DashMoveList;
  advanced: DashMoveList;
  slipped: DashMoveList;
  won: DashMoveList;
  lost: DashMoveList;
  weeks: DashMoveWeek[];
}

export type ContactBucket = "week" | "month" | "quarter" | "older" | "never";

export interface DashContactDeal {
  id: string;
  title: string;
  owner?: string;
  pipeline?: string;
  stage?: string;
  stage_rank: number;
  amount: number;
  last?: string;
  last_kind?: string;
  /** days: since the last activity; null when nothing is recorded. */
  days: number | null;
  no_next_step?: boolean;
}

/** DashContact: open deals by the days since their last activity. */
export interface DashContact {
  buckets: { key: ContactBucket; count: number; amount: number; deal_ids: string[] }[];
  cold: DashContactDeal[];
  plan: DashContactDeal[];
}

export interface DashAgingStage {
  stage_id: string;
  name: string;
  count: number;
  amount: number;
  median_days: number | null;
  buckets: { key: string; count: number; deal_ids: string[] }[];
  stuck: number;
  stuck_ids: string[];
  limit: number;
}

export interface DashAging {
  pipeline_id: string;
  name: string;
  count: number;
  stuck: number;
  stages: DashAgingStage[];
}

export interface DashWorkWeek {
  week: string;
  week_start: string;
  calls: number;
  meetings: number;
  tasks: number;
  emails_sent: number;
  emails_in: number;
  notes: number;
  touches: number;
  replies: number;
  deal_ids: string[];
  activity_count: number;
}

export type FunnelStep = "listed" | "researched" | "engaged" | "connected" | "conversation" | "commercial" | "deal" | "won";

export interface DashFunnel {
  segment: Segment;
  steps: { key: FunnelStep; count: number; company_ids: string[]; deal_ids: string[] }[];
  queued: number;
  touches: number;
  replies: number;
}

export type GapKey = "amount" | "expected_close" | "probability" | "company" | "region" | "source";

export interface DashGap {
  key: GapKey;
  count: number;
  total: number;
  amount: number;
  deal_ids: string[];
}

export interface DashAccount {
  company_id: string;
  name: string;
  segment: Segment;
  open: number;
  amount: number;
  stage?: string;
  stage_rank: number;
  last?: string;
  days: number | null;
  recent: number;
  deal_ids: string[];
}

export interface DashBreakRow {
  key: string;
  count: number;
  amount: number;
  deal_ids: string[];
}

export interface DashInboundWeek {
  week: string;
  week_start: string;
  total: number;
  leads: number;
  by_source: Record<string, number>;
  deal_ids: string[];
}

/** DashOwner: one owner's open pipeline now, their won and lost in the
 *  period and the care their deals need now. */
export interface DashOwner {
  owner: string;
  open: number;
  open_amount: number;
  weighted: number;
  won: number;
  won_amount: number;
  lost: number;
  lost_amount: number;
  win_rate: number;
  open_tasks: number;
  overdue_tasks: number;
  no_next_step: number;
  rotting: number;
}

export interface DashboardQuery {
  from?: string;
  to?: string;
  pipeline_id?: string[];
  owner?: string[];
  segment?: string[];
  source?: string[];
}

export const crmApi = {
  tasks: (q: TaskQuery) => request<TaskList>("GET", `${BASE}/tasks${qs({ owner: q.owner, status: q.status, kind: q.kinds, q: q.q, limit: q.limit })}`),
  createActivity: (in_: ActivityInput) => request<Activity>("POST", `${BASE}/activities`, in_),
  updateActivity: (id: string, in_: ActivityInput) => request<Activity>("PATCH", `${BASE}/activities/${encodeURIComponent(id)}`, in_),
  deleteActivity: (id: string) => request<void>("DELETE", `${BASE}/activities/${encodeURIComponent(id)}`),
  completeActivity: (id: string, done: boolean, note?: string) =>
    request<Activity>("POST", `${BASE}/activities/${encodeURIComponent(id)}/complete`, { done, ...(note ? { note } : {}) }),
  deals: (q: DealQuery) => request<DealView[]>("GET", `${BASE}/deals${qs({ ids: q.ids, q: q.q, status: q.status, owner: q.owner, limit: q.limit })}`),
  deal: (id: string) => request<DealView>("GET", `${BASE}/deals/${encodeURIComponent(id)}`),
  updateDeal: (id: string, in_: { next_step?: string; next_step_at?: string }) => request<DealView>("PATCH", `${BASE}/deals/${encodeURIComponent(id)}`, in_),
  timeline: (ref: { deal_id?: string; company_id?: string; person_id?: string }) => request<TimelineEntry[]>("GET", `${BASE}/timeline${qs(ref)}`),
  dashboard: (q: DashboardQuery) =>
    request<Dashboard>("GET", `${BASE}/dashboard${qs({ from: q.from, to: q.to, pipeline_id: q.pipeline_id, owner: q.owner, segment: q.segment, source: q.source })}`),
  /** recordExport: the server records an export (and refuses it without
   *  edit access) before the browser builds the file. */
  recordExport: (entity: string, count: number, view?: string) => request<{ id: string }>("POST", `${BASE}/exports`, { entity, count, ...(view ? { view } : {}) }),
};
