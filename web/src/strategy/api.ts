// The typed client of the Strategy section's routes (internal/api/strategy.go)
// and the shapes of pkg/sales/strategy*.go.

import { request } from "../api";

const enc = encodeURIComponent;

export type Unit = "usd" | "percent" | "count" | "days";
export type MetricStatus = "on_plan" | "behind" | "ahead" | "no_plan" | "no_fact" | "not_started";
export type MilestoneState = "done" | "open" | "overdue";

export interface CrmQuery {
  rule?: string;
  rules?: string[];
  count?: string;
  stage?: string;
  min_amount?: number;
}

export interface Metric {
  id: string;
  title?: string;
  group?: string;
  unit?: Unit;
  per?: string;
  source?: "crm" | "manual" | "matrix";
  crm?: CrmQuery;
  matrix?: string;
  limit?: "at_least" | "at_most";
  baseline?: number;
  baseline_note?: string;
  target?: number;
  plan?: Record<string, number>;
  plan_note?: string;
}

export interface Skipped {
  amount: number;
  source: number;
  type: number;
  partner: number;
  deal_ids: string[];
}

export interface Point {
  month: string;
  value: number | null;
  plan?: number;
}

export interface MetricView extends Metric {
  plan_today?: number;
  plan_at_fact?: number;
  fact?: number;
  fact_month?: string;
  age_days?: number;
  fact_note?: string;
  fact_by?: string;
  status: MetricStatus;
  progress?: number;
  plan_progress?: number;
  series: Point[];
  deal_ids?: string[];
  company_ids?: string[];
  skipped?: Skipped;
}

export interface Milestone {
  id: string;
  title: string;
  by: string;
}

export interface MilestoneFact {
  done: boolean;
  date?: string;
  evidence?: string;
  note?: string;
  by?: string;
  at?: string;
}

export interface MilestoneView extends Milestone {
  state: MilestoneState;
  fact?: MilestoneFact;
  month?: string;
}

export interface BridgeStep {
  id: string;
  title: string;
  kind: "start" | "loss" | "gain";
  planned: number;
  fact?: number;
  fact_month?: string;
}

export interface MatrixCell {
  criterion: string;
  optional?: boolean;
  milestone?: MilestoneView;
}

export interface MatrixProduct {
  id: string;
  title: string;
  by: string;
  cells: MatrixCell[];
  done: number;
  needed: number;
  ready: boolean;
  overdue: boolean;
}

export interface MatrixView {
  criteria: { id: string; title: string }[];
  products: MatrixProduct[];
}

export interface GoalGroup {
  id: string;
  title: string;
  note?: string;
}

export interface GoalView {
  id: string;
  title: string;
  owner?: string;
  why?: string;
  group?: string;
  metric: MetricView;
  bridge?: BridgeStep[];
  metrics?: MetricView[];
  matrix?: MatrixView;
}

export interface ProductView {
  id: string;
  title: string;
  kind: string;
  by: string;
  criteria: MilestoneView[];
  done: number;
  ready: boolean;
  overdue: boolean;
}

export interface DirectionView {
  id: string;
  goal: string;
  title: string;
  owner?: string;
  note?: string;
  candidates?: string[];
  metrics: MetricView[];
  milestones: MilestoneView[];
  readiness?: { criteria: Record<string, string[]>; products: ProductView[] };
}

export interface FunnelCell {
  count: number;
  amount: number;
  no_amount: number;
  conversion?: number;
  deal_ids: string[];
}

export interface FunnelRow {
  id: string;
  title?: string;
  min?: number;
  cells: Record<string, FunnelCell>;
}

export interface Funnel {
  steps: string[];
  rows: FunnelRow[];
  sizes: FunnelRow[];
  skipped: Skipped;
}

export interface Hire {
  id: string;
  title: string;
  by?: string;
  target?: number;
  trigger?: string;
  hired?: MetricView;
  milestone?: MilestoneView;
  due?: number;
}

export interface BehindItem {
  id: string;
  title: string;
  where: string;
  section: string;
  of?: string;
}

export interface StrategyDashboard {
  year: number;
  starts: string;
  ends: string;
  at: string;
  quarter?: string;
  months: string[];
  quarters: { id: string; end: string }[];
  currency: string;
  fact_months: string[];
  behind: { metrics: BehindItem[]; milestones: BehindItem[] };
  goal_groups: GoalGroup[];
  goals: GoalView[];
  directions: DirectionView[];
  funnel: Funnel;
  funnel_goal?: string;
  lead_map: boolean;
  marketing?: { owner?: string; goal?: string; source_doc?: string; groups: { group: string; metrics: MetricView[] }[]; milestones: MilestoneView[] };
  resources?: { owner?: string; group?: string; arr?: number; new_arr?: number; arr_month?: string; hiring: Hire[]; milestones: MilestoneView[] };
  notes: string[];
}

export interface YearInfo {
  year: number;
  starts?: string;
  ends?: string;
  plan: boolean;
  plan_error?: string;
  text: boolean;
  fact_months: string[];
}

export interface Problem {
  path: string;
  line?: number;
  detail: string;
}

export interface PlanView {
  year: number;
  yaml: string;
  problems: Problem[];
  version?: string;
}

export interface FactMetric extends Metric {
  section: string;
  of?: string;
  where?: string;
  previous?: number;
  previous_month?: string;
}

export interface FactMilestone extends Milestone {
  section: string;
  of?: string;
  where?: string;
  before?: MilestoneFact;
}

export interface MetricFact {
  value: number;
  note?: string;
  by?: string;
  at?: string;
}

export interface FactsView {
  year: number;
  month: string;
  facts: {
    month: string;
    metrics: Record<string, MetricFact>;
    milestones: Record<string, MilestoneFact>;
    updated_at?: string;
    updated_by?: string;
  };
  metrics: FactMetric[];
  milestones: FactMilestone[];
  missing: { metrics: string[]; milestones: string[] };
  months: string[];
  fact_months: string[];
}

export interface FactsInput {
  metrics?: Record<string, { value: number | null; note?: string } | null>;
  milestones?: Record<string, { done: boolean; date?: string; evidence?: string; note?: string } | null>;
  replace?: boolean;
}

// ---- the lead map (pkg/sales/strategy_leadmap_compute.go) ----

export type LeadUnit = "deals" | "companies";

export interface LeadQuery {
  from?: string;
  to?: string;
  channels?: string[];
  cohorts?: string[];
  regions?: string[];
  kinds?: string[];
  pipelines?: string[];
  statuses?: string[];
  levels?: number[];
  unit: LeadUnit;
}

export interface LeadCell {
  count: number;
  deal_ids?: string[];
  company_ids?: string[];
}

export interface LeadTime {
  level: number;
  from: "created" | "event_end";
  median_days?: number;
  deals: number;
}

export interface LeadGroup {
  id: string;
  title: string;
  kind?: string;
  region?: string;
  reach: LeadCell[];
  entry: (number | null)[];
  step: (number | null)[];
  won: LeadCell;
  open: LeadCell;
  lost: LeadCell;
  open_amount: number;
  deals: number;
  reasons?: Record<string, number>;
  elsewhere?: LeadCell;
  time_to: LeadTime[];
}

export interface LeadLink extends LeadCell {
  from_kind: "channel" | "cohort";
  from: string;
  to_kind: "cohort" | "level";
  to: string;
}

export interface LeadReason {
  kind: string;
  value: string;
}

export interface LeadRow {
  id: string;
  title: string;
  company_id?: string;
  company?: string;
  channel: string;
  cohorts: { cohort: string; reasons: LeadReason[] }[];
  level: number;
  status: string;
  amount: number;
  has_amount: boolean;
  created?: string;
  pipeline?: string;
  stage?: string;
  source?: string;
  lost_reason?: string;
}

export interface LeadCohortInfo {
  id: string;
  title: string;
  kind: string;
  region: string;
  starts: string;
  ends: string;
  url?: string;
}

export interface LeadMap {
  history_note?: string;
  query: LeadQuery;
  currency: string;
  levels: { level: number; title: string }[];
  channels: { id: string; title: string; fallback?: boolean }[];
  cohorts: LeadCohortInfo[];
  regions: string[];
  pipelines: { id: string; name: string }[];
  all_deals: number;
  deals: number;
  companies: number;
  no_company: number;
  first?: string;
  last?: string;
  by_channel: LeadGroup[];
  by_cohort: LeadGroup[];
  by_month: LeadGroup[];
  by_region: LeadGroup[];
  by_kind: LeadGroup[];
  flow: LeadLink[];
  at_level: LeadCell[];
  weeks: { week: string; channels: Record<string, LeadCell> }[];
  overlaps: { cohorts: string[]; cells: LeadCell[][] };
  unattributed: LeadCell & { channel?: string; share?: number };
  touches: { companies: LeadCell; with_deal: LeadCell; reach: LeadCell[] };
  rows?: LeadRow[];
  redacted?: boolean;
  notes: string[];
}

/** leadQueryString: the filters as the route reads them. */
export function leadQueryString(q: LeadQuery): string {
  const p = new URLSearchParams();
  if (q.from) p.set("from", q.from);
  if (q.to) p.set("to", q.to);
  if (q.unit !== "deals") p.set("unit", q.unit);
  for (const k of ["channels", "cohorts", "regions", "kinds", "pipelines", "statuses"] as const) {
    const v = q[k];
    if (v && v.length > 0) p.set(k, v.join(","));
  }
  if (q.levels && q.levels.length > 0) p.set("levels", q.levels.join(","));
  const s = p.toString();
  return s ? `?${s}` : "";
}

export const strategyApi = {
  leadMap: (year: number, q: LeadQuery) => request<LeadMap>("GET", `/api/strategy/${year}/leadmap${leadQueryString(q)}`),
  years: () => request<{ years: YearInfo[]; current?: number }>("GET", "/api/strategy"),
  dashboard: (year: number, at?: string) => request<StrategyDashboard>("GET", `/api/strategy/${year}/dashboard${at ? `?at=${enc(at)}` : ""}`),
  document: (year: number) => request<{ year: number; text: string }>("GET", `/api/strategy/${year}/document`),
  setDocument: (year: number, text: string) => request<{ year: number; text: string }>("PUT", `/api/strategy/${year}/document`, { text }),
  plan: (year: number) => request<PlanView>("GET", `/api/strategy/${year}/plan`),
  checkPlan: (year: number, yaml: string) => request<{ problems: Problem[] }>("POST", `/api/strategy/${year}/plan/check`, { yaml }),
  setPlan: (year: number, yaml: string, version?: string) => request<PlanView>("PUT", `/api/strategy/${year}/plan`, { yaml, version }),
  importStrategy: (year: number, plan: string, text?: string) => request<YearInfo>("POST", `/api/strategy/${year}/import`, { plan, text }),
  facts: (year: number, month?: string) => request<FactsView>("GET", `/api/strategy/${year}/facts${month ? `?month=${enc(month)}` : ""}`),
  setFacts: (year: number, month: string, input: FactsInput) => request<FactsView>("PATCH", `/api/strategy/${year}/facts/${enc(month)}`, input),
};
