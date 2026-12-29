// The Strategy section's pure helpers: how a metric's value reads in its
// unit, the words and tones of the statuses, the geometry of the bridge
// waterfall, and what a month's form sends. Tested in logic.test.ts.

import { count, formatMonth, formatNumber, formatPercent } from "../ui/format";
import type { BridgeStep, FactsInput, FactsView, MetricStatus, MetricView, MilestoneState, Unit } from "./api";

const usd = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", notation: "compact", maximumFractionDigits: 2 });
const usdSmall = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", maximumFractionDigits: 0 });

/** formatValue: a metric's value in its unit; a plan's usd is dollars,
 *  shown to two places of the millions, as the plan writes them. */
export function formatValue(v: number | null | undefined, unit: Unit | undefined): string {
  if (v === null || v === undefined || Number.isNaN(v)) {
    return "—";
  }
  switch (unit) {
    case "usd":
      return Math.abs(v) < 10000 ? usdSmall.format(v) : usd.format(v);
    case "percent":
      return formatPercent(v);
    case "days":
      return count(Math.round(v * 10) / 10, "day");
    default:
      return formatNumber(v, Number.isInteger(v) ? 0 : 1);
  }
}

export const STATUS_LABEL: Record<MetricStatus, string> = {
  on_plan: "On plan",
  behind: "Behind",
  ahead: "Ahead",
  no_fact: "No fact yet",
  no_plan: "No plan",
  not_started: "Not started",
};

export type Tone = "neutral" | "accent" | "success" | "warning" | "danger";

export const STATUS_TONE: Record<MetricStatus, Tone> = {
  on_plan: "success",
  behind: "danger",
  ahead: "accent",
  no_fact: "warning",
  no_plan: "neutral",
  not_started: "neutral",
};

export const MILESTONE_LABEL: Record<MilestoneState, string> = { done: "Done", open: "Open", overdue: "Overdue" };
export const MILESTONE_TONE: Record<MilestoneState, Tone> = { done: "success", open: "neutral", overdue: "danger" };

export const STEP_LABEL: Record<string, string> = {
  entered: "Came in this year",
  open: "Open now",
  proposal: "Reached a proposal",
  won: "Won this year",
};

/** dueText: a milestone's due day as words; "ongoing" holds all year. */
export function dueText(by: string, fmt: (d: string) => string): string {
  return by === "ongoing" ? "all year" : fmt(by);
}

/** factWhen: the month a manual fact is for and how old it is. */
export function factWhen(m: Pick<MetricView, "fact_month" | "age_days">): string {
  if (!m.fact_month) {
    return "";
  }
  const month = formatMonth(m.fact_month, true);
  return m.age_days ? `${month}, ${count(m.age_days, "day")} ago` : month;
}

/** skippedText: what the deals left out of a number lack, in words. */
export function skippedText(s: { amount: number; source: number; type: number; partner: number } | undefined): string {
  if (!s) {
    return "";
  }
  const parts: string[] = [];
  if (s.type) parts.push(`${count(s.type, "deal")} without a deal type`);
  if (s.source) parts.push(`${count(s.source, "deal")} without a source`);
  if (s.amount) parts.push(`${count(s.amount, "deal")} without an amount`);
  if (s.partner) parts.push(`${count(s.partner, "deal")} without a partner company`);
  return parts.length ? `Left out: ${parts.join(", ")}.` : "";
}

/** Bar: one bar of the waterfall, in value units. */
export interface Bar {
  id: string;
  title: string;
  kind: "start" | "loss" | "gain" | "end";
  from: number;
  to: number;
  value: number;
  fact?: number;
}

/** waterfall: the bridge's bars, each step starting where the last ended,
 *  then the end it adds up to. The fact of a step is drawn over its plan. */
export function waterfall(steps: readonly BridgeStep[], endFact?: number): Bar[] {
  const out: Bar[] = [];
  let at = 0;
  for (const s of steps) {
    if (s.kind === "start") {
      out.push({ id: s.id, title: s.title, kind: "start", from: 0, to: s.planned, value: s.planned, fact: s.fact });
      at = s.planned;
      continue;
    }
    out.push({ id: s.id, title: s.title, kind: s.kind, from: at, to: at + s.planned, value: s.planned, fact: s.fact });
    at += s.planned;
  }
  if (out.length > 0) {
    out.push({ id: "end", title: "End of the year", kind: "end", from: 0, to: at, value: at, fact: endFact });
  }
  return out;
}

/** FormState: what a month's form holds, as typed. */
export interface FormState {
  metrics: Record<string, { value: string; note: string }>;
  milestones: Record<string, { done: boolean; date: string; evidence: string; note: string }>;
}

/** formOf: the form for a month's facts. A percentage is typed in percent. */
export function formOf(v: FactsView): FormState {
  const f: FormState = { metrics: {}, milestones: {} };
  for (const m of v.metrics) {
    const x = v.facts.metrics[m.id];
    f.metrics[m.id] = { value: x ? String(m.unit === "percent" ? round(x.value * 100) : x.value) : "", note: x?.note ?? "" };
  }
  for (const m of v.milestones) {
    const x = v.facts.milestones[m.id];
    f.milestones[m.id] = { done: !!x?.done, date: x?.date ?? "", evidence: x?.evidence ?? "", note: x?.note ?? "" };
  }
  return f;
}

function round(v: number): number {
  return Math.round(v * 1e6) / 1e6;
}

/** parseNumber: a typed number with spaces, commas or a decimal comma; null
 *  for an empty field, NaN for one that is not a number. */
export function parseNumber(s: string): number | null {
  const t = s.replace(/[\s\u00a0\u202f]/g, "").replace(/[$%]/g, "");
  if (t === "") {
    return null;
  }
  const norm = /^-?\d+,\d{1,2}$/.test(t) ? t.replace(",", ".") : t.replace(/,/g, "");
  const n = Number(norm);
  return Number.isFinite(n) ? n : NaN;
}

/** changesOf: what the form changed against the month's facts, as the
 *  PATCH sends it; bad lists the fields whose number does not read. */
export function changesOf(v: FactsView, f: FormState): { input: FactsInput; bad: string[] } {
  const metrics: NonNullable<FactsInput["metrics"]> = {};
  const milestones: NonNullable<FactsInput["milestones"]> = {};
  const bad: string[] = [];
  for (const m of v.metrics) {
    const typed = f.metrics[m.id];
    if (!typed) continue;
    const n = parseNumber(typed.value);
    if (Number.isNaN(n)) {
      bad.push(m.id);
      continue;
    }
    const value = n === null ? null : m.unit === "percent" ? round(n / 100) : n;
    const old = v.facts.metrics[m.id];
    const note = typed.note.trim();
    if (value === null) {
      if (old) metrics[m.id] = null;
      continue;
    }
    if (!old || old.value !== value || (old.note ?? "") !== note) {
      metrics[m.id] = { value, note: note || undefined };
    }
  }
  for (const m of v.milestones) {
    const typed = f.milestones[m.id];
    if (!typed) continue;
    const old = v.facts.milestones[m.id];
    const next = { done: typed.done, date: typed.date.trim() || undefined, evidence: typed.evidence.trim() || undefined, note: typed.note.trim() || undefined };
    const empty = !next.done && !next.date && !next.evidence && !next.note;
    if (!old) {
      if (!empty) milestones[m.id] = next;
      continue;
    }
    if (empty) {
      milestones[m.id] = null;
      continue;
    }
    if (old.done !== next.done || (old.date || undefined) !== next.date || (old.evidence || undefined) !== next.evidence || (old.note || undefined) !== next.note) {
      milestones[m.id] = next;
    }
  }
  const input: FactsInput = {};
  if (Object.keys(metrics).length) input.metrics = metrics;
  if (Object.keys(milestones).length) input.milestones = milestones;
  return { input, bad };
}

/** sparkValues: a series' values for a sparkline; months without a value
 *  carry the last one, and the months before the first value are left out. */
export function sparkValues(m: Pick<MetricView, "series">): number[] {
  const out: number[] = [];
  let last: number | null = null;
  for (const p of m.series) {
    if (p.value !== null && p.value !== undefined) {
      last = p.value;
    }
    if (last !== null) {
      out.push(last);
    }
  }
  return out;
}
