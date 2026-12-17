// Formatting for the Dream 100 screens: days relative to the server's
// "today", compact money in the report currency, percentages and axis
// tops. Everything is written through ui/format.ts, the one formatter.

import {
  formatDay,
  formatMoney as wholeMoney,
  formatMoneyCompact,
  formatMonth,
  formatNumberCompact,
  formatPercent as percent,
  formatRelativeDay,
} from "./ui/format";

const MINUS = "−";

function dayNumber(iso: string): number | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(iso);
  if (!m) {
    return null;
  }
  return Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])) / 86_400_000;
}

/** dayDiff: whole calendar days from `from` to `to` (positive when `from` is earlier). */
export function dayDiff(from: string, to: string): number {
  const a = dayNumber(from);
  const b = dayNumber(to);
  if (a === null || b === null) {
    return 0;
  }
  return Math.round(b - a);
}

/** relativeDay: "today", "yesterday", "3 days ago", "tomorrow", "in 3 days",
 *  the date beyond a week (ui/format.ts). */
export function relativeDay(iso: string | undefined, today: string): string {
  if (!iso || dayNumber(iso) === null) {
    return "";
  }
  return formatRelativeDay(iso.slice(0, 10), today);
}

/** absoluteDate: "Sat 28 Nov 2026" — the exact day behind a relative one. */
export function absoluteDate(iso: string | undefined): string {
  if (!iso) {
    return "";
  }
  if (dayNumber(iso) === null) {
    return iso;
  }
  return formatDay(iso.slice(0, 10), undefined, { year: true, weekday: true });
}

/** monthLabel: a forecast or monthly bucket in words ("Dec 2026", "Overdue"). */
export function monthLabel(bucket: string): string {
  if (/^\d{4}-\d{2}$/.test(bucket)) {
    return formatMonth(bucket);
  }
  switch (bucket) {
    case "overdue":
      return "Overdue";
    case "later":
      return "Later";
    case "undated":
      return "No date";
    default:
      return bucket;
  }
}

/** formatMoney: compact money — €950, $3.4K, $340K, €1.2M (ui/format.ts). */
export function formatMoney(value: number, currency: string): string {
  return formatMoneyCompact(value, currency);
}

/** formatMoneyExact: the whole amount, for the title attribute behind a compact one. */
export function formatMoneyExact(value: number, currency: string): string {
  return wholeMoney(value, currency);
}

/** formatPercent: a 0–1 ratio as a whole percent, a dash when there is none. */
export const formatPercent = percent;

export interface Change {
  text: string;
  direction: "up" | "down" | "flat";
}

/** signedChange: the relative change of `now` against `before`, signed. */
export function signedChange(now: number, before: number): Change {
  if (before === 0) {
    return now === 0 ? { text: "0%", direction: "flat" } : { text: "new", direction: now > 0 ? "up" : "down" };
  }
  const pct = Math.round(((now - before) / Math.abs(before)) * 100);
  if (pct === 0) {
    return { text: "0%", direction: "flat" };
  }
  return pct > 0 ? { text: `+${pct}%`, direction: "up" } : { text: `${MINUS}${-pct}%`, direction: "down" };
}

/** niceMax: an axis top at or above `v` — 1, 2, 2.5 or 5 times a power of ten. */
export function niceMax(v: number): number {
  if (!(v > 0)) {
    return 1;
  }
  const pow = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 2, 2.5, 5, 10]) {
    if (m * pow >= v - 1e-9) {
      return m * pow;
    }
  }
  return 10 * pow;
}

/** compactNumber: an axis tick in full under 10,000, compact above (10K, 2.5M). */
export function compactNumber(v: number): string {
  return formatNumberCompact(v);
}
