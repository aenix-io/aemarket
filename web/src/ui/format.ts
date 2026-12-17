// The one formatter of the interface: dates, times, relative days, months,
// money, numbers, percentages and counted nouns, all written in the
// workspace's locale (Settings → Locale, en-GB by default) and time zone
// (the server's AEMARKET_TZ), never in the browser's language. The
// interface text itself stays English; the locale decides only how dates,
// clocks and numbers are written. Every screen formats through here, so
// two screens never disagree about the same instant or amount.
//
// Calendar days are ISO "YYYY-MM-DD" strings and are formatted as they are
// (a day has no time zone); instants (RFC 3339 timestamps) are converted to
// the workspace's zone before they are written or grouped by day.

export interface FormatConfig {
  /** BCP 47 tag: en-GB, en-US, de-DE. */
  locale: string;
  /** IANA zone (Europe/Prague); empty is the browser's own zone. */
  timeZone: string;
}

export const DEFAULT_LOCALE = "en-GB";

let config: FormatConfig = { locale: DEFAULT_LOCALE, timeZone: "" };
let cache = new Map<string, Intl.DateTimeFormat | Intl.NumberFormat | Intl.PluralRules>();

function validLocale(tag: string): boolean {
  try {
    return Intl.DateTimeFormat.supportedLocalesOf([tag]).length > 0;
  } catch {
    return false;
  }
}

function validZone(zone: string): boolean {
  try {
    new Intl.DateTimeFormat("en", { timeZone: zone });
    return true;
  } catch {
    return false;
  }
}

/** configureFormat sets the workspace's locale and zone; unknown values
 *  fall back to en-GB and the browser's zone. */
export function configureFormat(next: Partial<FormatConfig>): void {
  const locale = next.locale && validLocale(next.locale) ? next.locale : DEFAULT_LOCALE;
  const timeZone = next.timeZone && validZone(next.timeZone) ? next.timeZone : "";
  if (locale === config.locale && timeZone === config.timeZone) {
    return;
  }
  config = { locale, timeZone };
  cache = new Map();
}

export function formatConfig(): FormatConfig {
  return config;
}

function zoneOpt(): { timeZone?: string } {
  return config.timeZone ? { timeZone: config.timeZone } : {};
}

function dtf(key: string, opts: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
  const k = `d:${key}`;
  let f = cache.get(k) as Intl.DateTimeFormat | undefined;
  if (!f) {
    f = new Intl.DateTimeFormat(config.locale, opts);
    cache.set(k, f);
  }
  return f;
}

function nf(key: string, opts: Intl.NumberFormatOptions): Intl.NumberFormat {
  const k = `n:${key}`;
  let f = cache.get(k) as Intl.NumberFormat | undefined;
  if (!f) {
    try {
      f = new Intl.NumberFormat(config.locale, opts);
    } catch {
      // an unknown currency code: plain numbers, the code is added by the caller
      f = new Intl.NumberFormat(config.locale, { maximumFractionDigits: opts.maximumFractionDigits, notation: opts.notation, compactDisplay: opts.compactDisplay });
    }
    cache.set(k, f);
  }
  return f;
}

// ---- calendar days ----

const ISO_DAY = /^(\d{4})-(\d{2})-(\d{2})$/;

function dayDate(iso: string): Date | null {
  const m = ISO_DAY.exec(iso.slice(0, 10));
  if (!m) {
    return null;
  }
  return new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]), 12));
}

/** daysFrom: whole days from `today` to `iso` (positive in the future). */
export function daysFrom(today: string, iso: string): number {
  const a = dayDate(today);
  const b = dayDate(iso);
  if (!a || !b) {
    return 0;
  }
  return Math.round((b.getTime() - a.getTime()) / 86_400_000);
}

/** formatDay: "18 Dec" in today's year, "4 Jan 2027" otherwise (en-GB);
 *  with `year: true` always with the year. */
export function formatDay(iso: string | null | undefined, today?: string, opts: { year?: boolean; weekday?: boolean } = {}): string {
  if (!iso) {
    return "";
  }
  const d = dayDate(iso);
  if (!d) {
    return iso;
  }
  const t = today ? dayDate(today) : null;
  const withYear = opts.year || !t || t.getUTCFullYear() !== d.getUTCFullYear();
  const key = `day:${withYear}:${!!opts.weekday}`;
  return dtf(key, {
    day: "numeric",
    month: "short",
    ...(withYear ? { year: "numeric" } : {}),
    ...(opts.weekday ? { weekday: "short" } : {}),
    timeZone: "UTC",
  }).format(d);
}

/** formatDayLong: "Friday, 15 January 2027", for tooltips. */
/** formatDayFull: a day for a sentence, the month written out and no
 *  weekday: "9 April 2026" (en-GB). */
export function formatDayFull(iso: string | null | undefined): string {
  const d = iso ? dayDate(iso) : null;
  if (!iso || !d) {
    return iso ?? "";
  }
  return dtf("dayfull", { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" }).format(d);
}

export function formatDayLong(iso: string | null | undefined): string {
  if (!iso) {
    return "";
  }
  const d = dayDate(iso);
  if (!d) {
    return iso;
  }
  return dtf("daylong", { weekday: "long", day: "numeric", month: "long", year: "numeric", timeZone: "UTC" }).format(d);
}

/** formatRelativeDay: "today", "tomorrow", "yesterday", "in 3 days",
 *  "3 days ago" within a week, the date otherwise. */
export function formatRelativeDay(iso: string | null | undefined, today: string): string {
  if (!iso || !dayDate(iso)) {
    return iso ?? "";
  }
  const n = daysFrom(today, iso);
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
  return formatDay(iso, today);
}

/** formatDayRange: "27–28 Apr 2027" style, written by the locale. */
export function formatDayRange(from: string, to: string | undefined, today?: string): string {
  if (!to || to === from) {
    return formatDay(from, today);
  }
  const a = dayDate(from);
  const b = dayDate(to);
  if (!a || !b) {
    return `${from} – ${to}`;
  }
  const t = today ? dayDate(today) : null;
  const withYear = !t || t.getUTCFullYear() !== a.getUTCFullYear() || a.getUTCFullYear() !== b.getUTCFullYear();
  const f = dtf(`range:${withYear}`, { day: "numeric", month: "short", ...(withYear ? { year: "numeric" } : {}), timeZone: "UTC" });
  return typeof f.formatRange === "function" ? f.formatRange(a, b) : `${f.format(a)} – ${f.format(b)}`;
}

/** formatMonth: a "YYYY-MM" bucket as "Dec 2026"; `long` gives "December 2026". */
export function formatMonth(month: string, long = false): string {
  const m = /^(\d{4})-(\d{2})/.exec(month);
  if (!m) {
    return month;
  }
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, 15));
  return dtf(`month:${long}`, { month: long ? "long" : "short", year: "numeric", timeZone: "UTC" }).format(d);
}

/** formatPartialDay: a day, a month ("2026-12") or a year as it is written. */
export function formatPartialDay(value: string | null | undefined, today?: string): string {
  if (!value) {
    return "";
  }
  if (ISO_DAY.test(value.slice(0, 10))) {
    return formatDay(value, today);
  }
  if (/^\d{4}-\d{2}$/.test(value)) {
    return formatMonth(value, true);
  }
  return value;
}

// ---- instants ----

/** wallClock: "2026-12-18T09:00" or "…T09:00:00" without a zone is a time
 *  already in the workspace's zone (a task's due time); its day and clock
 *  time are read as they are, never converted. */
const WALL = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})(?::\d{2}(?:\.\d+)?)?$/;

function instant(at: string | number | Date | null | undefined): Date | null {
  if (at === null || at === undefined || at === "") {
    return null;
  }
  const d = at instanceof Date ? at : new Date(at);
  return Number.isNaN(d.getTime()) ? null : d;
}

/** dayOf: the workspace's calendar day of an instant, "YYYY-MM-DD"; a bare
 *  day is returned as it is. */
export function dayOf(at: string | null | undefined): string {
  if (!at) {
    return "";
  }
  if (ISO_DAY.test(at)) {
    return at;
  }
  const wall = WALL.exec(at);
  if (wall) {
    return wall[1];
  }
  const d = instant(at);
  if (!d) {
    return at.slice(0, 10);
  }
  const parts = dtf("ymd", { year: "numeric", month: "2-digit", day: "2-digit", ...zoneOpt() }).formatToParts(d);
  const get = (t: string) => parts.find((p) => p.type === t)?.value ?? "";
  return `${get("year")}-${get("month")}-${get("day")}`;
}

/** clockOpts: "09:00" where the locale has a 24-hour clock, "9:00 AM"
 *  where it has a 12-hour one. */
function clockOpts(): Intl.DateTimeFormatOptions {
  const cycle = dtf("cycle", { hour: "numeric" }).resolvedOptions().hourCycle;
  const h24 = cycle === "h23" || cycle === "h24";
  return { hour: h24 ? "2-digit" : "numeric", minute: "2-digit" };
}

/** todayHere: the workspace's calendar day now (screens that have the
 *  server's "today" use that instead). */
export function todayHere(now: Date = new Date()): string {
  return dayOf(now.toISOString());
}

/** formatTime: the clock time of an instant, "16:53" (or "4:53 pm" where
 *  the locale uses a 12-hour clock). */
export function formatTime(at: string | number | Date | null | undefined): string {
  if (typeof at === "string") {
    if (ISO_DAY.test(at)) {
      return "";
    }
    const wall = WALL.exec(at);
    if (wall) {
      return formatClock(wall[2]);
    }
  }
  const d = instant(at);
  if (!d) {
    return "";
  }
  return dtf("time", { ...clockOpts(), ...zoneOpt() }).format(d);
}

/** formatClock: a wall-clock "HH:MM" (a task's time, which is already in
 *  the workspace's zone) written the locale's way. */
export function formatClock(hhmm: string | null | undefined): string {
  if (!hhmm) {
    return "";
  }
  const m = /^(\d{1,2}):(\d{2})/.exec(hhmm);
  if (!m) {
    return hhmm;
  }
  const d = new Date(Date.UTC(2000, 0, 1, Number(m[1]), Number(m[2])));
  return dtf("clock", { ...clockOpts(), timeZone: "UTC" }).format(d);
}

/** formatDateTime: "15 Dec, 16:53"; the year when it is not today's. */
export function formatDateTime(at: string | number | Date | null | undefined, today?: string): string {
  if (typeof at === "string" && (ISO_DAY.test(at) || WALL.test(at))) {
    const time = formatTime(at);
    return time ? `${formatDay(dayOf(at), today)}, ${time}` : formatDay(at, today);
  }
  const d = instant(at);
  if (!d) {
    return typeof at === "string" ? at : "";
  }
  const day = dayOf(d.toISOString());
  return `${formatDay(day, today)}, ${formatTime(d)}`;
}

/** formatWhen: a time today, "yesterday 16:53", or the date and time. */
export function formatWhen(at: string | null | undefined, today: string): string {
  if (!at) {
    return "";
  }
  const day = dayOf(at);
  if (!dayDate(day)) {
    return at;
  }
  const time = formatTime(at);
  const n = daysFrom(today, day);
  if (n === 0) {
    return time || "today";
  }
  if (n === -1) {
    return time ? `yesterday ${time}` : "yesterday";
  }
  return time ? `${formatDay(day, today)}, ${time}` : formatDay(day, today);
}

/** formatDue: a task's due day and optional wall-clock time, "tomorrow
 *  08:30", "18 Dec", "in 3 days 09:00". */
export function formatDue(due: string | null | undefined, time: string | null | undefined, today: string): string {
  if (!due) {
    return "";
  }
  const day = formatRelativeDay(due, today);
  return time ? `${day} ${formatClock(time)}` : day;
}

/** formatAgo: "just now", "5 minutes ago", "3 hours ago", then relative days. */
export function formatAgo(at: string | null | undefined, now: Date, today: string): string {
  const d = instant(at);
  if (!d) {
    return "";
  }
  const min = Math.round((now.getTime() - d.getTime()) / 60_000);
  if (min >= 0 && min < 1) {
    return "just now";
  }
  if (min >= 0 && min < 60) {
    return `${count(min, "minute")} ago`;
  }
  if (min >= 0 && min < 12 * 60) {
    return `${count(Math.round(min / 60), "hour")} ago`;
  }
  return formatRelativeDay(dayOf(d.toISOString()), today);
}

function zoneParts(d: Date): number[] {
  const parts = dtf("wall", { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23", ...zoneOpt() }).formatToParts(d);
  const get = (t: string) => Number(parts.find((p) => p.type === t)?.value ?? 0);
  return [get("year"), get("month"), get("day"), get("hour") % 24, get("minute"), get("second")];
}

/** toZoneInput: an instant as the "YYYY-MM-DDTHH:MM" of a datetime-local
 *  input, in the workspace's zone (not the browser's). */
export function toZoneInput(at: string | number | Date): string {
  const d = instant(at);
  if (!d) {
    return "";
  }
  const [y, mo, da, h, mi] = zoneParts(d);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${y}-${p(mo)}-${p(da)}T${p(h)}:${p(mi)}`;
}

/** fromZoneInput: a datetime-local value read in the workspace's zone, as
 *  an RFC 3339 instant; "" when it is not a date and time. */
export function fromZoneInput(value: string): string {
  const m = WALL.exec(value);
  if (!m) {
    return "";
  }
  const [y, mo, da] = m[1].split("-").map(Number);
  const [h, mi] = m[2].split(":").map(Number);
  const wanted = Date.UTC(y, mo - 1, da, h, mi);
  let guess = wanted;
  for (let i = 0; i < 3; i++) {
    const [gy, gmo, gda, gh, gmi, gs] = zoneParts(new Date(guess));
    const shown = Date.UTC(gy, gmo - 1, gda, gh, gmi, gs);
    if (shown === wanted) {
      break;
    }
    guess += wanted - shown;
  }
  return new Date(guess).toISOString();
}

/** zoneName: the workspace's zone in words, "Prague time"; the browser's
 *  zone when the server has none. */
export function zoneName(): string {
  const zone = config.timeZone || Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  if (zone === "UTC" || zone === "Etc/UTC") {
    return "UTC";
  }
  const city = zone.split("/").pop() ?? zone;
  return `${city.replace(/_/g, " ")} time`;
}

/** zoneId: the IANA name the workspace's times are in. */
export function zoneId(): string {
  return config.timeZone || Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
}

/** withZone: "09:00" → "09:00 Prague time", for scheduled sends and timed tasks. */
export function withZone(text: string): string {
  return text ? `${text} ${zoneName()}` : text;
}

// ---- numbers and money ----

const MINUS = "\u2212";

/** formatNumber: 1,600 (en-GB), 1.600 (de-DE); whole unless `decimals`. */
export function formatNumber(n: number | null | undefined, decimals = 0): string {
  if (n === null || n === undefined || Number.isNaN(n)) {
    return "—";
  }
  return nf(`num:${decimals}`, { maximumFractionDigits: decimals, minimumFractionDigits: 0 }).format(n);
}

/** formatPercent: a 0–1 ratio as a whole percent, a dash when there is none. */
export function formatPercent(ratio: number | null | undefined): string {
  if (ratio === null || ratio === undefined || Number.isNaN(ratio)) {
    return "—";
  }
  return nf("pct", { style: "percent", maximumFractionDigits: 0 }).format(ratio);
}

/** formatPercentValue: a value already in percent (55 → "55%"). */
export function formatPercentValue(value: number | null | undefined): string {
  if (value === null || value === undefined || Number.isNaN(value)) {
    return "—";
  }
  return formatPercent(value / 100);
}

function knownCurrency(code: string): boolean {
  try {
    new Intl.NumberFormat("en", { style: "currency", currency: code });
    return /^[A-Z]{3}$/.test(code);
  } catch {
    return false;
  }
}

/** formatMoney: the whole amount with its currency, "$60,000", "€157,800";
 *  an em dash for an empty amount. */
export function formatMoney(amount: number | null | undefined, currency: string): string {
  if (amount === null || amount === undefined || Number.isNaN(amount)) {
    return "—";
  }
  if (!knownCurrency(currency)) {
    return `${currency} ${formatNumber(amount)}`.trim();
  }
  return nf(`money:${currency}`, { style: "currency", currency, currencyDisplay: "narrowSymbol", maximumFractionDigits: 0, minimumFractionDigits: 0 })
    .format(amount)
    .replace("-", MINUS);
}

/** roundCompact rounds to what a compact figure shows: one decimal of
 *  thousands or millions under ten, whole ones above, so 999,600 becomes
 *  one million rather than "999.6K" and 136,600 "137K". */
function roundCompact(n: number): number {
  const abs = Math.abs(n);
  if (abs < 1000) {
    return Math.round(n);
  }
  const e = 10 ** (Math.floor(Math.log10(abs) / 3) * 3);
  const v = abs / e;
  const r = v < 10 ? Math.round(v * 10) / 10 : Math.round(v);
  return Math.sign(n) * r * e;
}

/** formatMoneyCompact: totals and tiles, "$1.5M", "$948K", "€950". */
export function formatMoneyCompact(amount: number | null | undefined, currency: string): string {
  if (amount === null || amount === undefined || Number.isNaN(amount)) {
    return "—";
  }
  if (Math.abs(amount) < 1000) {
    return formatMoney(amount, currency);
  }
  if (!knownCurrency(currency)) {
    return `${currency} ${formatNumberCompact(amount)}`;
  }
  return nf(`cmoney:${currency}`, {
    style: "currency",
    currency,
    currencyDisplay: "narrowSymbol",
    notation: "compact",
    compactDisplay: "short",
    maximumFractionDigits: 1,
  })
    .format(roundCompact(amount))
    .replace("-", MINUS);
}

/** formatNumberCompact: axis ticks and counters, "950", "10K", "2.5M". */
export function formatNumberCompact(n: number | null | undefined): string {
  if (n === null || n === undefined || Number.isNaN(n)) {
    return "—";
  }
  if (Math.abs(n) < 10_000) {
    return formatNumber(n);
  }
  return nf("cnum", { notation: "compact", compactDisplay: "short", maximumFractionDigits: 1 }).format(roundCompact(n));
}

/** formatConverted: an amount converted to the report currency says so:
 *  "≈ $93,733 at 0.59 on 3 Dec"; without a rate or date those parts are
 *  left out. */
export function formatConverted(amount: number, report: string, rate?: number | null, fxDate?: string | null, today?: string): string {
  let s = `≈ ${formatMoney(amount, report)}`;
  if (rate && rate !== 1) {
    s += ` at ${formatNumber(rate, rate < 10 ? 4 : 2)}`;
    if (fxDate) {
      s += `, the rate of ${formatDay(dayOf(fxDate), today, { year: true })}`;
    }
  }
  return s;
}

// ---- counted nouns ----

const IRREGULAR: Record<string, string> = {
  person: "people",
  company: "companies",
  activity: "activities",
  reply: "replies",
  opportunity: "opportunities",
  entry: "entries",
  identity: "identities",
  category: "categories",
  day: "days",
  key: "keys",
  survey: "surveys",
};

/** pluralOf: the English plural of a noun ("deal" → "deals"). */
export function pluralOf(noun: string): string {
  if (IRREGULAR[noun]) {
    return IRREGULAR[noun];
  }
  if (/(s|x|z|ch|sh)$/.test(noun)) {
    return `${noun}es`;
  }
  if (/[^aeiou]y$/.test(noun)) {
    return `${noun.slice(0, -1)}ies`;
  }
  return `${noun}s`;
}

/** count: "1 person", "3 people", "1,600 companies" — the noun agrees with
 *  the number (English rules: the interface text is English), the number
 *  is written in the workspace's locale. */
export function count(n: number, one: string, other?: string): string {
  return `${formatNumber(n)} ${n === 1 ? one : (other ?? pluralOf(one))}`;
}

/** noun: the word alone, agreeing with n ("1 are sent" → "1 is sent"). */
export function noun(n: number, one: string, other?: string): string {
  return n === 1 ? one : (other ?? pluralOf(one));
}

// ---- files ----

/** csvSeparator: the list separator a spreadsheet in the locale expects:
 *  a semicolon where the decimal mark is a comma (de-DE, ru-RU), a comma
 *  otherwise. */
export function csvSeparator(locale = config.locale): "," | ";" {
  try {
    const dec = new Intl.NumberFormat(locale).formatToParts(1.5).find((p) => p.type === "decimal")?.value;
    return dec === "," ? ";" : ",";
  } catch {
    return ",";
  }
}

// ---- addresses ----

/** displayUrl: an address as people read it — without the scheme, "www."
 *  and a trailing slash, and with percent-encoded letters decoded
 *  ("linkedin.com/in/михаил-приходько"); the link itself keeps the
 *  encoded form. */
export function displayUrl(url: string): string {
  const bare = url.replace(/^https?:\/\/(www\.)?/i, "").replace(/\/$/, "");
  try {
    return decodeURI(bare);
  } catch {
    return bare;
  }
}

/** datesInText: ISO days inside a server sentence ("Snoozed until
 *  2027-01-19") written as dates ("Snoozed until 19 Jan 2027"). */
export function datesInText(text: string | undefined | null, today?: string): string {
  return (text ?? "").replace(/\b(\d{4}-\d{2}-\d{2})\b/g, (d) => formatDay(d, today));
}
