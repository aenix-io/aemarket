// Dates for the date picker and cells (crm-ux.md 4.1, 4.5, 14): natural input
// ("tomorrow", "next fri", "+2w", "15.01", "15 Jan"), relative display within
// a week, and the month grid. Dates are ISO "YYYY-MM-DD" strings computed in
// UTC, so the result does not depend on the browser's time zone. Pure.

const DAY = 86_400_000;

const MONTHS = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"];
const MONTH_LABEL = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const MONTH_FULL = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
const WEEKDAY_LABEL = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

export function toDate(iso: string): Date {
  const [y, m, d] = iso.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d));
}

export function toISO(d: Date): string {
  return d.toISOString().slice(0, 10);
}

export function addDays(iso: string, n: number): string {
  return toISO(new Date(toDate(iso).getTime() + n * DAY));
}

/** addMonths keeps the day, clamped to the target month's length. */
export function addMonths(iso: string, n: number): string {
  const d = toDate(iso);
  const y = d.getUTCFullYear();
  const m = d.getUTCMonth() + n;
  const last = new Date(Date.UTC(y, m + 1, 0)).getUTCDate();
  return toISO(new Date(Date.UTC(y, m, Math.min(d.getUTCDate(), last))));
}

export function daysBetween(a: string, b: string): number {
  return Math.round((toDate(b).getTime() - toDate(a).getTime()) / DAY);
}

function valid(y: number, m: number, d: number): string | null {
  if (m < 1 || m > 12 || d < 1) {
    return null;
  }
  const date = new Date(Date.UTC(y, m - 1, d));
  if (date.getUTCMonth() !== m - 1) {
    return null;
  }
  return toISO(date);
}

function monthIndex(word: string): number {
  const w = word.toLowerCase().slice(0, 3);
  return MONTHS.indexOf(w);
}

const WEEKDAY_FULL = ["sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"];

/** weekdayIndex: 0–6 for a weekday name or its prefix of two letters or
 *  more ("fr", "fri", "friday"), -1 otherwise. */
function weekdayIndex(word: string): number {
  const w = word.toLowerCase();
  if (w.length < 2) {
    return -1;
  }
  return WEEKDAY_FULL.findIndex((f) => f.startsWith(w));
}

/** A date without a year means the next such date from today (a deadline is
 *  rarely in the past), unless it is within the last week. */
function nearestYear(today: string, m: number, d: number): string | null {
  const y = toDate(today).getUTCFullYear();
  const here = valid(y, m, d);
  if (here === null) {
    return valid(y + 1, m, d);
  }
  return daysBetween(today, here) < -7 ? valid(y + 1, m, d) : here;
}

/** parseDate reads natural input relative to today; null when unreadable. */
export function parseDate(input: string, today: string): string | null {
  const s = input.trim().toLowerCase().replace(/\s+/g, " ");
  if (!s) {
    return null;
  }
  if (s === "today" || s === "now" || s === "tod") {
    return today;
  }
  if (s === "tomorrow" || s === "tmr" || s === "tom") {
    return addDays(today, 1);
  }
  if (s === "yesterday") {
    return addDays(today, -1);
  }
  if (s === "next week") {
    const dow = toDate(today).getUTCDay();
    return addDays(today, ((8 - dow) % 7) || 7);
  }
  if (s === "next month") {
    const d = toDate(today);
    return toISO(new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 1)));
  }
  let m = s.match(/^(?:\+|in )(\d+) ?(d|day|days|w|wk|week|weeks|m|mo|month|months|y|year|years)$/);
  if (m) {
    const n = Number(m[1]);
    const unit = m[2][0];
    if (unit === "d") {
      return addDays(today, n);
    }
    if (unit === "w") {
      return addDays(today, n * 7);
    }
    if (unit === "m") {
      return addMonths(today, n);
    }
    return addMonths(today, n * 12);
  }
  m = s.match(/^(next |this )?([a-z]+)$/);
  if (m && weekdayIndex(m[2]) >= 0) {
    // "fri", "this fri" and "next fri" all mean the coming Friday, one to
    // seven days ahead: a task is never due "next Friday" in the past.
    const target = weekdayIndex(m[2]);
    const dow = toDate(today).getUTCDay();
    return addDays(today, (target - dow + 7) % 7 || 7);
  }
  m = s.match(/^(\d{4})-(\d{1,2})-(\d{1,2})$/);
  if (m) {
    return valid(Number(m[1]), Number(m[2]), Number(m[3]));
  }
  m = s.match(/^(\d{1,2})[./](\d{1,2})(?:[./](\d{2,4}))?$/);
  if (m) {
    const d = Number(m[1]);
    const mo = Number(m[2]);
    if (m[3]) {
      const y = m[3].length === 2 ? 2000 + Number(m[3]) : Number(m[3]);
      return valid(y, mo, d);
    }
    return nearestYear(today, mo, d);
  }
  m = s.match(/^(\d{1,2}) ([a-z]+)\.?(?: (\d{4}))?$/) ?? null;
  if (m && monthIndex(m[2]) >= 0) {
    const mo = monthIndex(m[2]) + 1;
    return m[3] ? valid(Number(m[3]), mo, Number(m[1])) : nearestYear(today, mo, Number(m[1]));
  }
  m = s.match(/^([a-z]+)\.? (\d{1,2})(?:,? (\d{4}))?$/);
  if (m && monthIndex(m[1]) >= 0) {
    const mo = monthIndex(m[1]) + 1;
    return m[3] ? valid(Number(m[3]), mo, Number(m[2])) : nearestYear(today, mo, Number(m[2]));
  }
  return null;
}

/** formatDate: "15 Jan", with the year when it differs from today's. */
export function formatDate(iso: string, today: string): string {
  const d = toDate(iso);
  const sameYear = d.getUTCFullYear() === toDate(today).getUTCFullYear();
  return `${d.getUTCDate()} ${MONTH_LABEL[d.getUTCMonth()]}${sameYear ? "" : ` ${d.getUTCFullYear()}`}`;
}

/** formatLong: "Friday, 15 January 2027", for tooltips. */
export function formatLong(iso: string): string {
  const d = toDate(iso);
  const wd = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"][d.getUTCDay()];
  return `${wd}, ${d.getUTCDate()} ${MONTH_FULL[d.getUTCMonth()]} ${d.getUTCFullYear()}`;
}

/** relativeDate: "today", "tomorrow", "in 3 days", "yesterday", "2 days ago"
 *  within a week; the absolute date otherwise. */
export function relativeDate(iso: string, today: string): string {
  const n = daysBetween(today, iso);
  if (n === 0) {
    return "today";
  }
  if (n === 1) {
    return "tomorrow";
  }
  if (n === -1) {
    return "yesterday";
  }
  if (n > 1 && n < 7) {
    return `in ${n} days`;
  }
  if (n < -1 && n > -7) {
    return `${-n} days ago`;
  }
  return formatDate(iso, today);
}

export function weekdayLabel(i: number): string {
  return WEEKDAY_LABEL[i];
}

export function monthTitle(year: number, month: number): string {
  return `${MONTH_FULL[month]} ${year}`;
}

/** monthGrid: six weeks of ISO dates starting on Monday, covering the month. */
export function monthGrid(year: number, month: number): string[][] {
  const first = new Date(Date.UTC(year, month, 1));
  const offset = (first.getUTCDay() + 6) % 7;
  const start = toISO(new Date(first.getTime() - offset * DAY));
  return Array.from({ length: 6 }, (_, w) => Array.from({ length: 7 }, (_, d) => addDays(start, w * 7 + d)));
}
