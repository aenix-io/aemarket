// The activity timeline's model (crm-ux.md 7.1, 7.2): grouping into
// Upcoming, Pinned and days, collapsing bursts of system events, filtering
// by type and text, and reading a task line typed in plain words
// ("call Anna tomorrow 3pm"). Pure.

import { addDays, formatDate, parseDate } from "./dates";
import { dayOf } from "./format";
import { fold } from "./fold";

export type ItemKind = "note" | "task" | "mail" | "call" | "meeting" | "file" | "stage" | "change" | "touch" | "system";

export interface TimelineItem {
  id: string;
  kind: ItemKind;
  /** at: ISO date and time ("2026-12-17T10:42:00Z"); due for open tasks. */
  at: string;
  title: string;
  body?: string;
  by?: string;
  pinned?: boolean;
  /** done: for tasks; an open task with a due date is Upcoming. */
  done?: boolean;
  /** tags: the person or deal an item on a company belongs to. */
  tags?: string[];
  meta?: string;
  /** href: where the title leads (a file's download, a mail thread). */
  href?: string;
}

export type TimelineFilter = "all" | "notes" | "mail" | "calls" | "tasks" | "files" | "changes" | "touches";

export const FILTER_LABEL: Record<TimelineFilter, string> = { all: "All", notes: "Notes", mail: "Mail", calls: "Calls", tasks: "Tasks", files: "Files", changes: "Changes", touches: "Touches" };

const FILTER_KINDS: Record<TimelineFilter, ItemKind[] | null> = {
  all: null,
  notes: ["note"],
  mail: ["mail"],
  calls: ["call", "meeting"],
  tasks: ["task"],
  files: ["file"],
  changes: ["stage", "change", "system"],
  touches: ["touch"],
};

export type Entry = { type: "item"; item: TimelineItem } | { type: "burst"; id: string; items: TimelineItem[] };

export interface TimelineGroup {
  id: string;
  label: string;
  entries: Entry[];
}

const SYSTEM: ItemKind[] = ["change", "system"];

/** TIMELINE_PAGE: how many items the timeline shows before "Show more". */
export const TIMELINE_PAGE = 50;

/** limitGroups keeps the groups' first n items (bursts count by their
 *  items), and says how many were cut. */
export function limitGroups(groups: TimelineGroup[], n: number): { groups: TimelineGroup[]; hidden: number } {
  let left = n;
  let hidden = 0;
  const out: TimelineGroup[] = [];
  for (const g of groups) {
    const entries: Entry[] = [];
    for (const e of g.entries) {
      const size = e.type === "item" ? 1 : e.items.length;
      if (left <= 0) {
        hidden += size;
        continue;
      }
      entries.push(e);
      left -= size;
    }
    if (entries.length) {
      out.push({ ...g, entries });
    }
  }
  return { groups: out, hidden };
}

/** groupTimeline: Upcoming (open tasks, soonest first), Pinned, then one group
 *  per day, newest first; consecutive system events of a day collapse into a
 *  burst. */
export function groupTimeline(items: TimelineItem[], today: string, filter: TimelineFilter = "all", query = ""): TimelineGroup[] {
  const kinds = FILTER_KINDS[filter];
  const q = fold(query.trim());
  const pass = (i: TimelineItem) => (!kinds || kinds.includes(i.kind)) && (!q || fold(`${i.title} ${i.body ?? ""} ${(i.tags ?? []).join(" ")}`).includes(q));
  const shown = items.filter(pass);
  const upcoming = shown.filter((i) => i.kind === "task" && !i.done).sort((a, b) => a.at.localeCompare(b.at));
  const pinned = shown.filter((i) => i.pinned && !(i.kind === "task" && !i.done));
  const rest = shown.filter((i) => !i.pinned && !(i.kind === "task" && !i.done)).sort((a, b) => b.at.localeCompare(a.at));
  const out: TimelineGroup[] = [];
  if (upcoming.length) {
    out.push({ id: "upcoming", label: "Upcoming", entries: upcoming.map((item) => ({ type: "item", item })) });
  }
  if (pinned.length) {
    out.push({ id: "pinned", label: "Pinned", entries: pinned.map((item) => ({ type: "item", item })) });
  }
  const days = new Map<string, TimelineItem[]>();
  for (const i of rest) {
    const d = dayOf(i.at);
    days.set(d, [...(days.get(d) ?? []), i]);
  }
  for (const [day, list] of days) {
    const entries: Entry[] = [];
    for (const item of list) {
      const last = entries[entries.length - 1];
      if (SYSTEM.includes(item.kind) && filter !== "changes") {
        if (last?.type === "burst") {
          last.items.push(item);
          continue;
        }
        if (last?.type === "item" && SYSTEM.includes(last.item.kind)) {
          entries[entries.length - 1] = { type: "burst", id: `burst-${last.item.id}`, items: [last.item, item] };
          continue;
        }
      }
      entries.push({ type: "item", item });
    }
    out.push({ id: day, label: dayLabel(day, today), entries });
  }
  return out;
}

export function dayLabel(day: string, today: string): string {
  if (day === today) {
    return "Today";
  }
  if (day === addDays(today, -1)) {
    return "Yesterday";
  }
  return formatDate(day, today);
}

export interface ParsedTask {
  subject: string;
  due?: string;
  time?: string;
  kind?: "call" | "mail" | "meeting" | "linkedin";
  /** parts: the recognised pieces, shown as removable chips. */
  parts: { kind: "due" | "time" | "type"; text: string }[];
}

const TIME = /\b(?:at )?(\d{1,2})(?::(\d{2}))? ?(am|pm)\b|\b(?:at )?([01]?\d|2[0-3]):([0-5]\d)\b/i;
const DATE_WORDS = /\b(today|tomorrow|tmr|(?:next |this )?(?:mon|tue|tues|wed|thu|thur|thurs|fri|sat|sun)(?:day|nesday|sday|urday)?|next week|next month|in \d+ (?:days?|weeks?|months?)|\+\d+[dwm]|\d{1,2}[./]\d{1,2}(?:[./]\d{2,4})?|\d{1,2} (?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*)\b/i;

/** parseTaskLine reads "call Anna tomorrow 3pm": the date and time words
 *  become the due date and time, the first verb the task type; the subject
 *  keeps the rest. */
export function parseTaskLine(text: string, today: string): ParsedTask {
  let subject = text;
  const parts: ParsedTask["parts"] = [];
  const out: ParsedTask = { subject: "", parts };
  const t = subject.match(TIME);
  if (t) {
    let h: number;
    let m: number;
    if (t[1]) {
      h = Number(t[1]) % 12 + (t[3].toLowerCase() === "pm" ? 12 : 0);
      m = Number(t[2] ?? 0);
    } else {
      h = Number(t[4]);
      m = Number(t[5]);
    }
    if (h < 24 && m < 60) {
      out.time = `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}`;
      parts.push({ kind: "time", text: t[0].trim() });
      subject = subject.replace(t[0], " ");
    }
  }
  const d = subject.match(DATE_WORDS);
  if (d) {
    const iso = parseDate(d[0], today);
    if (iso) {
      out.due = iso;
      parts.push({ kind: "due", text: d[0] });
      subject = subject.replace(d[0], " ");
    }
  }
  const verb = subject.trim().match(/^(call|ring|phone|email|mail|write to|meet|meeting with|linkedin|comment on)\b/i);
  if (verb) {
    const v = verb[1].toLowerCase();
    out.kind = v === "call" || v === "ring" || v === "phone" ? "call" : v === "email" || v === "mail" || v === "write to" ? "mail" : v.startsWith("meet") ? "meeting" : "linkedin";
    parts.push({ kind: "type", text: verb[1] });
  }
  out.subject = subject.replace(/\s+/g, " ").trim();
  return out;
}

const KIND_NAME: Partial<Record<ItemKind, string>> = { note: "Note", task: "Task", call: "Call", meeting: "Meeting", file: "File", mail: "Mail" };

/** itemName: how a toast names a timeline entry ("Task “f/up”"). */
export function itemName(i: Pick<TimelineItem, "kind" | "title">): string {
  const kind = KIND_NAME[i.kind] ?? "Entry";
  const t = i.title.trim();
  if (!t) {
    return kind;
  }
  return `${kind} “${t.length > 40 ? `${t.slice(0, 39)}…` : t}”`;
}
