// The Dashboards screen's model (crm-ux.md section 10), pure: the period
// presets and the comparison period, the change of a number against it,
// labels of months, weeks and buckets, and money in the report currency.

import { addDays, addMonths, toDate } from "../ui/dates";
import type { KpiDelta } from "../charts";
import { count, formatDay, formatDayFull, formatMoney, formatMoneyCompact, formatMonth, formatNumber, formatPercent } from "../ui/format";

export type PeriodPreset = "this_week" | "this_month" | "this_quarter" | "this_year" | "last_7" | "last_30" | "last_90" | "last_month" | "last_quarter" | "custom";

export const PERIOD_LABEL: Record<PeriodPreset, string> = {
  this_week: "This week",
  this_month: "This month",
  this_quarter: "This quarter",
  this_year: "This year",
  last_7: "Last 7 days",
  last_30: "Last 30 days",
  last_90: "Last 90 days",
  last_month: "Last month",
  last_quarter: "Last quarter",
  custom: "Custom range",
};

export const PERIODS = Object.keys(PERIOD_LABEL) as PeriodPreset[];

export type CompareMode = "previous" | "year" | "none";

export const COMPARE_LABEL: Record<CompareMode, string> = {
  previous: "Previous period",
  year: "Same period last year",
  none: "No comparison",
};

export interface Range {
  from: string;
  to: string;
}

function monthStart(day: string): string {
  return `${day.slice(0, 7)}-01`;
}

function quarterStart(day: string): string {
  const m = Number(day.slice(5, 7));
  const q = Math.floor((m - 1) / 3) * 3 + 1;
  return `${day.slice(0, 4)}-${String(q).padStart(2, "0")}-01`;
}

/** periodRange: the days a preset covers on `today`, both ends included;
 *  a "this …" period ends today; this week starts on the workspace's week
 *  start. */
export function periodRange(p: PeriodPreset, today: string, custom?: Partial<Range>, weekStart: "monday" | "sunday" = "monday"): Range {
  switch (p) {
    case "this_week": {
      const wd = toDate(today).getUTCDay();
      return { from: addDays(today, -(weekStart === "sunday" ? wd : (wd + 6) % 7)), to: today };
    }
    case "this_month":
      return { from: monthStart(today), to: today };
    case "this_quarter":
      return { from: quarterStart(today), to: today };
    case "this_year":
      return { from: `${today.slice(0, 4)}-01-01`, to: today };
    case "last_7":
      return { from: addDays(today, -6), to: today };
    case "last_30":
      return { from: addDays(today, -29), to: today };
    case "last_90":
      return { from: addDays(today, -89), to: today };
    case "last_month": {
      const from = addMonths(monthStart(today), -1);
      return { from, to: addDays(monthStart(today), -1) };
    }
    case "last_quarter": {
      const from = addMonths(quarterStart(today), -3);
      return { from, to: addDays(quarterStart(today), -1) };
    }
    case "custom": {
      const from = custom?.from || addMonths(monthStart(today), -5);
      const to = custom?.to || today;
      return from <= to ? { from, to } : { from: to, to: from };
    }
  }
}

/** spanDays: how many days a range covers. */
export function spanDays(r: Range): number {
  return Math.round((toDate(r.to).getTime() - toDate(r.from).getTime()) / 86_400_000) + 1;
}

/** compareRange: the period a range is compared with: the same number of
 *  days just before it (a calendar month or quarter compares with the one
 *  before), or the same days a year earlier; none without a comparison. */
export function compareRange(r: Range, mode: CompareMode, preset?: PeriodPreset): Range | null {
  if (mode === "none") {
    return null;
  }
  if (mode === "year") {
    return { from: addMonths(r.from, -12), to: addMonths(r.to, -12) };
  }
  if (preset === "this_month" || preset === "last_month") {
    const from = addMonths(r.from, -1);
    // A month so far compares with the same days of the month before.
    const to = preset === "this_month" ? minDay(addMonths(r.to, -1), addDays(r.from, -1)) : addDays(r.from, -1);
    return { from, to };
  }
  if (preset === "this_quarter" || preset === "last_quarter") {
    const from = addMonths(r.from, -3);
    const to = preset === "this_quarter" ? minDay(addMonths(r.to, -3), addDays(r.from, -1)) : addDays(r.from, -1);
    return { from, to };
  }
  if (preset === "this_year") {
    return { from: addMonths(r.from, -12), to: addMonths(r.to, -12) };
  }
  const n = spanDays(r);
  return { from: addDays(r.from, -n), to: addDays(r.from, -1) };
}

function minDay(a: string, b: string): string {
  return a < b ? a : b;
}

/** delta: the change of a number against the comparison: percent for
 *  amounts and counts, points for rates; the tone says whether the change
 *  is good, which depends on the metric (more lost value is bad). */
export function delta(cur: number | null | undefined, prev: number | null | undefined, kind: "amount" | "count" | "rate" | "days", upIsGood = true): KpiDelta | null {
  if (cur === null || cur === undefined || prev === null || prev === undefined) {
    return null;
  }
  const diff = cur - prev;
  const tone = (d: number): KpiDelta["tone"] => (Math.abs(d) < 1e-9 ? "flat" : d > 0 === upIsGood ? "good" : "bad");
  if (kind === "rate") {
    const pts = Math.round(diff * 1000) / 10;
    return { text: pts === 0 ? "No change" : `${pts > 0 ? "▲" : "▼"} ${Math.abs(pts)} pts`, tone: tone(pts) };
  }
  if (kind === "days") {
    const d = Math.round(diff);
    return { text: d === 0 ? "No change" : `${d > 0 ? "▲" : "▼"} ${count(Math.abs(d), "day")}`, tone: tone(d) };
  }
  if (prev === 0) {
    if (cur === 0) {
      return { text: "No change", tone: "flat" };
    }
    return { text: "▲ up from 0", tone: tone(diff) };
  }
  const pct = Math.round((diff / Math.abs(prev)) * 100);
  return { text: pct === 0 ? "No change" : `${pct > 0 ? "▲" : "▼"} ${Math.abs(pct)}%`, tone: tone(pct) };
}

/** monthLabel: "May" for "2026-05", with the full year when the months
 *  span more than one ("May 2026", never "May 26", which reads as a day). */
export function monthLabel(month: string, withYear = false): string {
  const m = Number(month.slice(5, 7));
  if (!m) {
    return month;
  }
  return withYear ? formatMonth(month) : formatMonth(month).replace(/\s*\d{4}\s*$/, "").replace(/^\d{4}\s*/, "");
}

/** monthLabels: the labels of a run of months, with the year when the
 *  months cross a year. */
export function monthLabels(months: readonly string[]): string[] {
  const years = new Set(months.map((m) => m.slice(0, 4)));
  return months.map((m) => monthLabel(m, years.size > 1));
}

/** bucketLabel: a forecast bucket as the axis shows it. */
export function bucketLabel(bucket: string, many = false): string {
  if (bucket === "overdue") {
    return "Overdue";
  }
  if (bucket === "later") {
    return "Later";
  }
  if (bucket === "undated") {
    return "No date";
  }
  return monthLabel(bucket, many);
}

/** weekLabel: "13 Apr" for a week starting on 2026-04-13. */
export function weekLabel(weekStart: string): string {
  return formatDay(weekStart, weekStart);
}

/** rangeLabel: "1 Jul – 17 Dec 2026". */
export function rangeLabel(r: Range): string {
  return `${formatDay(r.from, r.to)} – ${formatDay(r.to, undefined, { year: true })}`;
}

/** moneyFormat: a compact and an exact formatter in a currency. */
export function moneyFormat(currency: string): { compact: (v: number) => string; exact: (v: number) => string } {
  const code = /^[A-Z]{3}$/.test(currency) ? currency : "USD";
  return { compact: (v) => formatMoneyCompact(v, code), exact: (v) => formatMoney(v, code) };
}

export function pct(v: number | null | undefined): string {
  return formatPercent(v);
}

export function days(v: number | null | undefined): string {
  return v === null || v === undefined ? "—" : count(Math.round(v), "day");
}

export function plural(n: number, one: string, many = `${one}s`): string {
  return count(n, one, many);
}

/** chunks: ids split for query strings of a sane length. */
export function chunks<T>(xs: readonly T[], size: number): T[][] {
  const out: T[][] = [];
  for (let i = 0; i < xs.length; i += size) {
    out.push(xs.slice(i, i + size));
  }
  return out;
}

export const SEGMENT_LABEL: Record<string, string> = {
  dream100: "Dream 100",
  integrator: "Integrators",
  foundation: "Foundations",
  community: "Community",
  industry: "Industry",
  science: "Science",
  other: "Other",
  none: "No segment",
};

const SOURCE_LABEL: Record<string, string> = {
  inbound: "Inbound",
  outbound: "Outbound",
  dream100: "Dream 100",
  integrator: "Integrator",
  partner: "Partner",
  event: "Event",
  referral: "Referral",
  community: "Community",
  training: "Training",
  other: "Other",
  none: "No source",
};

/** sourceLabel: a source key as people read it. */
export function sourceLabel(key: string): string {
  return SOURCE_LABEL[key] ?? key.charAt(0).toUpperCase() + key.slice(1).replace(/_/g, " ");
}

/** The shipped dashboards (docs/design/dashboards-v2.md): each answers
 *  the questions of one moment of the week. */
export type Board = "overview" | "pipeline" | "activity" | "outreach" | "inbound" | "results" | "quality";

export const BOARD_LABEL: Record<Board, string> = {
  overview: "Overview",
  pipeline: "Pipeline",
  activity: "Activity",
  outreach: "Outreach to revenue",
  inbound: "Inbound",
  results: "Results",
  quality: "Data quality",
};

/** BOARD_KEYWORDS: the words the palette finds a board by, the names of
 *  the first version's boards among them. */
export const BOARD_KEYWORDS: Record<Board, string[]> = {
  overview: ["overview", "movement", "going cold", "next step"],
  pipeline: ["forecast", "stuck deals", "days in stage", "top accounts"],
  activity: ["tasks done", "work per week"],
  outreach: ["dream 100 funnel", "integrators funnel"],
  inbound: ["sources", "forms", "campaigns", "new leads"],
  results: ["bookings", "win rate", "conversion", "lost reasons"],
  quality: ["hygiene", "data gaps", "missing fields"],
};

/** LEGACY_BOARD: the boards of the first version, which links may still
 *  name, and the board that now holds their blocks. */
export const LEGACY_BOARD: Record<string, Board> = {
  forecast: "pipeline",
  bookings: "results",
  conversion: "results",
  sources: "inbound",
  forms: "inbound",
  hygiene: "quality",
};

/** boardOf: the board a ?board= value names, the overview for none. */
export function boardOf(v: string | undefined): Board {
  if (v && (Object.keys(BOARD_LABEL) as string[]).includes(v)) {
    return v as Board;
  }
  return (v && LEGACY_BOARD[v]) || "overview";
}

export const BOARDS = Object.keys(BOARD_LABEL) as Board[];

/** The parts of a conversion the texts below read (FxUse, DashRate). */
interface FxLike {
  currency: string;
  report: string;
  rate?: number;
  set_on?: string;
  fixed?: boolean;
  missing?: boolean;
}

/** longDay: "9 April 2026" for 2026-04-09. */
function longDay(day: string): string {
  return formatDayFull(day);
}

/** rateNumber: a rate as it was set, without trailing zeros. */
export function rateNumber(rate: number): string {
  return formatNumber(rate, 6);
}

/** fxText: how a deal's amount went into the report currency, for its money
 *  block; null when it is already in the report currency. */
export function fxText(fx: FxLike | undefined, status?: string): string | null {
  if (!fx || fx.currency === fx.report) {
    return null;
  }
  if (fx.missing) {
    return `There is no rate for ${fx.currency}, so the amount counts at par in ${fx.report}. An administrator can add the rate in Settings.`;
  }
  const rate = rateNumber(fx.rate ?? 1);
  if (fx.fixed) {
    const how = status === "won" ? "won" : status === "lost" ? "lost" : "closed";
    return fx.set_on
      ? `Converted to ${fx.report} at ${rate}, the rate fixed when the deal was ${how} on ${longDay(fx.set_on)}.`
      : `Converted to ${fx.report} at ${rate}, the rate fixed when the deal was ${how}.`;
  }
  return fx.set_on ? `Converted to ${fx.report} at ${rate}, the rate set in Settings on ${longDay(fx.set_on)}.` : `Converted to ${fx.report} at ${rate}, the rate set in Settings.`;
}

/** ratesText: the rates a dashboard converted at, with the days they were
 *  set; null when every amount was in the report currency. */
export function ratesText(rates: readonly { currency: string; rate: number; set_on?: string; table_deals: number; fixed_deals: number }[], currency: string): string | null {
  const table = rates.filter((r) => r.table_deals > 0 && r.rate > 0);
  const fixed = rates.reduce((n, r) => n + r.fixed_deals, 0);
  const parts: string[] = [];
  if (table.length > 0) {
    const list = table.map((r) => `${r.currency} at ${rateNumber(r.rate)}${r.set_on ? `, set on ${longDay(r.set_on)}` : ""}`).join("; ");
    parts.push(`Open deals are converted to ${currency} at the rates of the settings: ${list}.`);
  }
  if (fixed > 0) {
    parts.push(`${fixed === 1 ? "One closed deal is" : `${formatNumber(fixed)} closed deals are`} converted at the rate fixed when ${fixed === 1 ? "it" : "each"} closed.`);
  }
  return parts.length ? parts.join(" ") : null;
}

/** fxMissingText: the warning about one currency without a rate. */
export function fxMissingText(m: { currency: string; deals: number }, currency: string): string {
  return `${plural(m.deals, "deal")} in ${m.currency} ${m.deals === 1 ? "has" : "have"} no rate, so ${m.deals === 1 ? "its amount counts" : "their amounts count"} at par with ${currency}.`;
}

/** CONTACT_LABEL: the buckets of days since the last activity. */
export const CONTACT_LABEL: Record<string, string> = {
  week: "This week",
  month: "8–30 days ago",
  quarter: "31–90 days ago",
  older: "More than 90 days ago",
  never: "Nothing recorded",
};

/** REGION_LABEL: the regions of the breakdown. */
export const REGION_LABEL: Record<string, string> = {
  europe: "Europe",
  north_america: "North America",
  cis: "CIS and Central Asia",
  middle_east: "Middle East",
  asia_pacific: "Asia-Pacific",
  latin_america: "Latin America",
  africa: "Africa",
  unknown: "No country",
};

/** FUNNEL_LABEL: the steps of the outreach funnel. */
export const FUNNEL_LABEL: Record<string, string> = {
  listed: "In work",
  researched: "Researched",
  engaged: "A person warmed up",
  connected: "Connected",
  conversation: "In conversation",
  commercial: "Commercial interest",
  deal: "Open deal",
  won: "Won",
};

/** lastLabel: how long ago the last activity was, and what it was. */
export function lastLabel(days: number | null | undefined, kind?: string): string {
  if (days === null || days === undefined) {
    return "nothing recorded";
  }
  const when = days === 0 ? "today" : days === 1 ? "yesterday" : `${count(days, "day")} ago`;
  return kind ? `${kind} ${when}` : when;
}
