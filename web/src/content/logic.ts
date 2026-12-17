// The pure parts of the publishing screens: the queue by day, the calendar
// grid and its drag targets, the thread split, the chapters, the crop
// frames and the handoff links. Tested in logic.test.ts.

import type { IconName } from "../ui";
import { addDays, toDate, toISO } from "../ui/dates";
import type { AccountView, CalendarSlot, Chapter, Destination, Status, VariantView } from "./types";

// ---- destinations ----

export const DEST_ICON: Record<Destination, IconName> = {
  linkedin_page: "linkedin",
  linkedin_profile: "linkedin",
  linkedin_article: "linkedin",
  mastodon: "globe",
  x: "send",
  facebook_page: "people",
  youtube: "play",
  telegram: "send",
  bluesky: "globe",
  devto: "text",
  hashnode: "text",
  medium: "text",
  habr: "text",
  reddit: "link",
  hn: "link",
  opennet: "link",
  aenix_blog: "file",
  cozystack_blog: "file",
  k8s_blog: "file",
};

export const DEST_SHORT: Record<Destination, string> = {
  linkedin_page: "LinkedIn page",
  linkedin_profile: "LinkedIn",
  linkedin_article: "LinkedIn article",
  mastodon: "Mastodon",
  x: "X",
  facebook_page: "Facebook",
  youtube: "YouTube",
  telegram: "Telegram",
  bluesky: "Bluesky",
  devto: "dev.to",
  hashnode: "Hashnode",
  medium: "Medium",
  habr: "Habr",
  reddit: "Reddit",
  hn: "Hacker News",
  opennet: "OpenNet",
  aenix_blog: "aenix.io",
  cozystack_blog: "cozystack.io",
  k8s_blog: "Kubernetes blog",
};

export const STATUS_TONE: Record<Status, "neutral" | "accent" | "success" | "warning" | "danger"> = {
  draft: "neutral",
  needs_approval: "warning",
  approved: "accent",
  scheduled: "accent",
  publishing: "accent",
  published: "success",
  failed: "danger",
  handed_off: "warning",
};

// ---- the queue ----

/** localDay: the YYYY-MM-DD of an RFC 3339 time in the browser's zone. */
export function localDay(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) {
    return "";
  }
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

/** localTime: the HH:MM of an RFC 3339 time in the browser's zone. */
export function localTime(iso: string | undefined): string {
  if (!iso) {
    return "";
  }
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) {
    return "";
  }
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

/** variantDay: the day a variant sits on: scheduled, else published, else created. */
export function variantDay(v: Pick<VariantView, "day" | "scheduled_at" | "result" | "created_at">): string {
  if (v.day) {
    return v.day;
  }
  for (const s of [v.scheduled_at, v.result?.published_at, v.created_at]) {
    if (s) {
      const d = localDay(s);
      if (d) {
        return d;
      }
    }
  }
  return "";
}

/** variantTime: the time a variant is ordered by within its day. */
export function variantTime(v: Pick<VariantView, "scheduled_at" | "result" | "created_at">): string {
  return v.scheduled_at || v.result?.published_at || v.created_at || "";
}

export interface QueueGroup {
  key: string;
  label: string;
  day?: string;
  variants: VariantView[];
}

const DONE: ReadonlySet<Status> = new Set<Status>(["published"]);

/** groupQueue: the queue's groups — what needs the owner first (failed,
 *  waiting for him), then today, the upcoming days in order, the drafts
 *  without a time, then the past days newest first. Pure. */
export function groupQueue(vs: readonly VariantView[], today: string): QueueGroup[] {
  const attention: VariantView[] = [];
  const unscheduled: VariantView[] = [];
  const byDay = new Map<string, VariantView[]>();
  for (const v of vs) {
    if (v.status === "failed" || v.status === "handed_off") {
      attention.push(v);
      continue;
    }
    if (!v.scheduled_at && !DONE.has(v.status) && v.status !== "publishing") {
      unscheduled.push(v);
      continue;
    }
    const d = variantDay(v);
    const list = byDay.get(d) ?? [];
    list.push(v);
    byDay.set(d, list);
  }
  const byTime = (a: VariantView, b: VariantView) => variantTime(a).localeCompare(variantTime(b));
  const out: QueueGroup[] = [];
  if (attention.length) {
    out.push({ key: "attention", label: "Needs you", variants: attention.sort(byTime) });
  }
  const days = [...byDay.keys()].sort();
  const future = days.filter((d) => d >= today);
  const past = days.filter((d) => d < today).reverse();
  for (const d of future) {
    out.push({ key: d, day: d, label: dayLabel(d, today), variants: byDay.get(d)!.sort(byTime) });
  }
  if (unscheduled.length) {
    out.push({ key: "unscheduled", label: "Not scheduled", variants: unscheduled.sort((a, b) => b.created_at.localeCompare(a.created_at)) });
  }
  for (const d of past) {
    out.push({ key: d, day: d, label: dayLabel(d, today), variants: byDay.get(d)!.sort(byTime).reverse() });
  }
  return out;
}

const WD = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const MON = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** shortDay: "30 Nov" (with the year when it differs from the year given). Pure. */
export function shortDay(d: string, year?: string): string {
  const t = toDate(d);
  return `${t.getUTCDate()} ${MON[t.getUTCMonth()]}${year && d.slice(0, 4) !== year ? ` ${d.slice(0, 4)}` : ""}`;
}

/** dayLabel: "Today", "Tomorrow", "Yesterday" or "Monday, 21 Dec". Pure. */
export function dayLabel(d: string, today: string): string {
  if (!d) {
    return "No date";
  }
  if (d === today) {
    return "Today";
  }
  if (d === addDays(today, 1)) {
    return "Tomorrow";
  }
  if (d === addDays(today, -1)) {
    return "Yesterday";
  }
  const t = toDate(d);
  const year = d.slice(0, 4) === today.slice(0, 4) ? "" : ` ${d.slice(0, 4)}`;
  return `${WD[t.getUTCDay()]}, ${t.getUTCDate()} ${MON[t.getUTCMonth()]}${year}`;
}

// ---- filters ----

export interface QueueFilter {
  destination?: string;
  account?: string;
  status?: string;
  article?: string;
  q?: string;
}

/** filterVariants: the variants that pass the filters. Pure. */
export function filterVariants(vs: readonly VariantView[], f: QueueFilter): VariantView[] {
  const q = (f.q ?? "").trim().toLowerCase();
  return vs.filter(
    (v) =>
      (!f.destination || v.destination === f.destination) &&
      (!f.account || v.account_id === f.account) &&
      (!f.status || v.status === f.status) &&
      (!f.article || v.article_id === f.article) &&
      (!q || (v.title ?? "").toLowerCase().includes(q) || v.parts.some((p) => p.text.toLowerCase().includes(q))),
  );
}

/** firstLine: the first non-empty line of a variant, for a row. Pure. */
export function firstLine(v: Pick<VariantView, "title" | "parts">, max = 120): string {
  const src = v.title?.trim() || v.parts.map((p) => p.text).join("\n");
  const line = src.split("\n").map((l) => l.trim()).find(Boolean) ?? "";
  return line.length > max ? `${line.slice(0, max - 1)}…` : line;
}

// ---- the calendar ----

/** weekStart: the Monday of the week of a day. Pure. */
export function weekStart(day: string): string {
  const wd = toDate(day).getUTCDay();
  return addDays(day, -((wd + 6) % 7));
}

/** weekDays: the seven days from the Monday of day's week. Pure. */
export function weekDays(day: string): string[] {
  const s = weekStart(day);
  return Array.from({ length: 7 }, (_, i) => addDays(s, i));
}

/** monthWeeks: the weeks (Monday first) that cover day's month. Pure. */
export function monthWeeks(day: string): string[][] {
  const first = `${day.slice(0, 7)}-01`;
  const t = toDate(first);
  const next = toISO(new Date(Date.UTC(t.getUTCFullYear(), t.getUTCMonth() + 1, 1)));
  const out: string[][] = [];
  for (let s = weekStart(first); s < next; s = addDays(s, 7)) {
    out.push(weekDays(s));
  }
  return out;
}

/** slotsOn: the posting slots of a day, by time, each with its accounts. Pure. */
export function slotsOn(day: string, slots: readonly CalendarSlot[]): { time: string; accounts: string[] }[] {
  const wd = toDate(day).getUTCDay();
  const m = new Map<string, string[]>();
  for (const s of slots) {
    if (s.weekday === wd) {
      m.set(s.time, [...(m.get(s.time) ?? []), s.account_id]);
    }
  }
  return [...m.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([time, accounts]) => ({ time, accounts }));
}

/** dropTarget ids are "day:YYYY-MM-DD" or "slot:YYYY-MM-DD:HH:MM". */
export function dropId(day: string, time?: string): string {
  return time ? `slot:${day}:${time}` : `day:${day}`;
}

/** rescheduleTo: the new scheduled time of a variant dropped on a target:
 *  a slot gives its time; a day keeps the variant's own time of day (or
 *  09:00 when it had none). Returns an RFC 3339 time in UTC. Pure but for
 *  the zone, which is the browser's. */
export function rescheduleTo(target: string, current: string | undefined): string | null {
  let day: string;
  let time: string;
  if (target.startsWith("slot:")) {
    day = target.slice(5, 15);
    time = target.slice(16);
  } else if (target.startsWith("day:")) {
    day = target.slice(4);
    time = current ? localTime(current) || "09:00" : "09:00";
  } else {
    return null;
  }
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day) || !/^\d{2}:\d{2}$/.test(time)) {
    return null;
  }
  const [y, m, d] = day.split("-").map(Number);
  const [hh, mm] = time.split(":").map(Number);
  return new Date(y, m - 1, d, hh, mm).toISOString().replace(/\.\d{3}Z$/, "Z");
}

/** movable: a variant the calendar may move (not out, not in flight). */
export function movable(v: Pick<VariantView, "status">): boolean {
  return v.status !== "published" && v.status !== "publishing";
}

// ---- threads ----

export { splitParagraphs } from "./checks";

/** splitAt: a part split in two at a caret position. Pure. */
export function splitAt(text: string, at: number): [string, string] {
  return [text.slice(0, at).trimEnd(), text.slice(at).trimStart()];
}

// ---- videos ----

/** chapterSeconds: "M:SS", "MM:SS" or "H:MM:SS" in seconds; null when it does not parse. Pure. */
export function chapterSeconds(at: string): number | null {
  const m = /^(?:(\d+):)?(\d{1,2}):(\d{2})$/.exec(at.trim());
  if (!m) {
    return null;
  }
  const h = m[1] ? Number(m[1]) : 0;
  const mm = Number(m[2]);
  const ss = Number(m[3]);
  if (ss > 59 || (m[1] && mm > 59)) {
    return null;
  }
  return h * 3600 + mm * 60 + ss;
}

/** chapterProblems: what YouTube refuses in a chapter list (the first at
 *  00:00, at least three, ascending, each at least 10 seconds), one message
 *  per problem. An empty list has none. Pure. */
export function chapterProblems(cs: readonly Chapter[], durationSec?: number): string[] {
  if (cs.length === 0) {
    return [];
  }
  const out: string[] = [];
  const secs = cs.map((c) => chapterSeconds(c.at));
  secs.forEach((s, i) => {
    if (s === null) {
      out.push(`Chapter ${i + 1}: write the start as 1:05 or 1:02:05.`);
    }
    if (!cs[i].title.trim()) {
      out.push(`Chapter ${i + 1} has no title.`);
    }
  });
  if (secs[0] !== null && secs[0] !== 0) {
    out.push("The first chapter must start at 00:00.");
  }
  if (cs.length < 3) {
    out.push("YouTube shows chapters only when there are at least three.");
  }
  for (let i = 1; i < secs.length; i++) {
    const a = secs[i - 1];
    const b = secs[i];
    if (a === null || b === null) {
      continue;
    }
    if (b <= a) {
      out.push(`Chapter ${i + 1} starts before or with chapter ${i}: put them in order.`);
    } else if (b - a < 10) {
      out.push(`Chapter ${i} is shorter than 10 seconds.`);
    }
  }
  const last = secs[secs.length - 1];
  if (durationSec && last !== null && durationSec - last < 10) {
    out.push("The last chapter is shorter than 10 seconds.");
  }
  return out;
}

/** tagsLength: YouTube's count of the tags: their lengths, quotes around a
 *  tag with a space, and a comma between tags. Pure. */
export function tagsLength(tags: readonly string[]): number {
  const ts = tags.map((t) => t.trim()).filter(Boolean);
  return ts.reduce((n, t) => n + t.length + (t.includes(" ") ? 2 : 0), 0) + Math.max(0, ts.length - 1);
}

/** parseTags: a comma-separated tag line. Pure. */
export function parseTags(s: string): string[] {
  return s.split(",").map((t) => t.trim()).filter(Boolean);
}

export const YT_CATEGORIES: readonly { value: string; label: string }[] = [
  { value: "28", label: "Science & Technology" },
  { value: "27", label: "Education" },
  { value: "22", label: "People & Blogs" },
  { value: "25", label: "News & Politics" },
  { value: "26", label: "Howto & Style" },
  { value: "24", label: "Entertainment" },
  { value: "19", label: "Travel & Events" },
  { value: "29", label: "Nonprofits & Activism" },
];

// ---- media ----

export interface Crop {
  label: string;
  /** ratio: width / height; 0 shows the image as it is. */
  ratio: number;
}

/** CROPS: the frames each destination cuts an image to in the feed. */
export function cropsFor(d: Destination): Crop[] {
  switch (d) {
    case "linkedin_page":
    case "linkedin_profile":
      return [
        { label: "Landscape 1.91:1", ratio: 1.91 },
        { label: "Portrait 4:5", ratio: 0.8 },
      ];
    case "x":
      return [{ label: "16:9", ratio: 16 / 9 }];
    case "facebook_page":
      return [
        { label: "1.91:1", ratio: 1.91 },
        { label: "Square", ratio: 1 },
      ];
    case "telegram":
    case "bluesky":
    case "mastodon":
      return [{ label: "As uploaded", ratio: 0 }];
    default:
      return [];
  }
}

/** cropBox: the visible part of an image of w×h in a frame of ratio, as
 *  fractions of the image (centre crop). Pure. */
export function cropBox(w: number, h: number, ratio: number): { x: number; y: number; w: number; h: number } {
  if (!w || !h || !ratio) {
    return { x: 0, y: 0, w: 1, h: 1 };
  }
  const r = w / h;
  if (r > ratio) {
    const fw = ratio / r;
    return { x: (1 - fw) / 2, y: 0, w: fw, h: 1 };
  }
  const fh = r / ratio;
  return { x: 0, y: (1 - fh) / 2, w: 1, h: fh };
}

// ---- handoff ----

/** handoffLink: the prefilled submit link of Reddit and Hacker News, as
 *  the connector builds it. Pure. */
export function handoffLink(d: Destination, fields: Record<string, string> | undefined, text: string): string {
  const f = fields ?? {};
  const e = encodeURIComponent;
  if (d === "hn") {
    return `https://news.ycombinator.com/submitlink?u=${e(f.url ?? "")}&t=${e(f.title ?? "")}`;
  }
  if (d === "reddit") {
    const sub = (f.subreddit ?? "").replace(/^\/?r\//, "");
    if (f.url) {
      return `https://www.reddit.com/r/${e(sub)}/submit?url=${e(f.url)}&title=${e(f.title ?? "")}`;
    }
    return `https://www.reddit.com/r/${e(sub)}/submit?title=${e(f.title ?? "")}&text=${e(text)}&type=TEXT`;
  }
  return "";
}

// ---- accounts ----

/** accountState: the label and tone of an account's state now. Pure. */
export function accountState(a: Pick<AccountView, "state_now" | "expires_in_days">): { label: string; tone: "success" | "warning" | "danger" | "neutral" } {
  switch (a.state_now) {
    case "ok":
      return { label: "Connected", tone: "success" };
    case "expiring":
      return { label: a.expires_in_days !== undefined ? `Expires in ${a.expires_in_days} ${a.expires_in_days === 1 ? "day" : "days"}` : "Expires soon", tone: "warning" };
    case "expired":
      return { label: "Expired", tone: "danger" };
    case "revoked":
      return { label: "Access revoked", tone: "danger" };
    case "login":
      return { label: "Waiting for login", tone: "neutral" };
  }
  return { label: a.state_now, tone: "neutral" };
}

/** needsReconnect: an account the owner must connect again. */
export function needsReconnect(a: Pick<AccountView, "state_now"> | undefined): boolean {
  return !!a && (a.state_now === "expired" || a.state_now === "revoked");
}

/** usd: a price in dollars. */
export function usd(n: number): string {
  return `$${n.toFixed(n < 1 ? 3 : 2)}`;
}

/** plainError: a destination's error as the owner reads it. */
export function plainError(err: string | undefined): string {
  if (!err) {
    return "The publication failed without a message from the destination.";
  }
  return err;
}

/** fromLocalInput / toLocalInput: <input type="datetime-local"> values. */
export function toLocalInput(iso: string | undefined): string {
  if (!iso) {
    return "";
  }
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) {
    return "";
  }
  return `${localDay(iso)}T${localTime(iso)}`;
}

export function fromLocalInput(v: string): string {
  if (!v) {
    return "";
  }
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? "" : d.toISOString().replace(/\.\d{3}Z$/, "Z");
}
