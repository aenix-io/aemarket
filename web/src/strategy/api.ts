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

export interface GoalView {
  id: string;
  title: string;
  owner?: string;
  why?: string;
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
  goals: GoalView[];
  directions: DirectionView[];
  funnel: Funnel;
  marketing?: { owner?: string; source_doc?: string; groups: { group: string; metrics: MetricView[] }[]; milestones: MilestoneView[] };
  resources?: { owner?: string; arr?: number; new_arr?: number; arr_month?: string; hiring: Hire[]; milestones: MilestoneView[] };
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

export const strategyApi = {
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
