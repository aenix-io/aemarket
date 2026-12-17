// The tasks inbox's model (crm-ux.md section 8), pure: due buckets, the
// grouping of tasks and deal next steps, the snooze choices with the moment
// each one lands on, and the outcome note of a finished call or meeting.

import { addDays, addMonths, toDate } from "../ui/dates";
import type { ActivityKind, NextStepView, TaskView } from "./api";

export type Bucket = "overdue" | "today" | "tomorrow" | "week" | "later" | "none";

export const BUCKETS: readonly Bucket[] = ["overdue", "today", "tomorrow", "week", "later", "none"];

export const BUCKET_LABEL: Record<Bucket, string> = {
  overdue: "Overdue",
  today: "Today",
  tomorrow: "Tomorrow",
  week: "This week",
  later: "Later",
  none: "No date",
};

/** endOfWeek: the Sunday of the ISO week of `day`. */
export function endOfWeek(day: string): string {
  const wd = toDate(day).getUTCDay(); // 0 is Sunday
  return addDays(day, wd === 0 ? 0 : 7 - wd);
}

/** bucketOf: the due bucket of a day compared with today. */
export function bucketOf(day: string | undefined, today: string): Bucket {
  if (!day) {
    return "none";
  }
  if (day < today) {
    return "overdue";
  }
  if (day === today) {
    return "today";
  }
  if (day === addDays(today, 1)) {
    return "tomorrow";
  }
  return day <= endOfWeek(today) ? "week" : "later";
}

/** Item: one row of the inbox, a task or a deal's next step. */
export type Item = { type: "task"; key: string; task: TaskView } | { type: "step"; key: string; step: NextStepView };

export function taskItem(task: TaskView): Item {
  return { type: "task", key: `t:${task.id}`, task };
}

export function stepItem(step: NextStepView): Item {
  return { type: "step", key: `s:${step.deal_id}`, step };
}

/** itemDay: the day an item is listed on. */
export function itemDay(it: Item): string | undefined {
  return it.type === "task" ? it.task.show_on : it.step.due;
}

export function itemSubject(it: Item): string {
  return it.type === "task" ? it.task.subject : it.step.subject;
}

export function itemOwner(it: Item): string | undefined {
  return it.type === "task" ? it.task.owner || it.task.created_by : it.step.owner;
}

/** itemRecord: the record an item opens, most specific first: its deal,
 *  else its company, else its first person. */
export function itemRecord(it: Item): { kind: "deal" | "company" | "person"; id: string; name: string } | null {
  if (it.type === "step") {
    return { kind: "deal", id: it.step.deal_id, name: it.step.deal_title };
  }
  const t = it.task;
  if (t.deal_id) {
    return { kind: "deal", id: t.deal_id, name: t.deal_title || "Deal" };
  }
  if (t.company_id) {
    return { kind: "company", id: t.company_id, name: t.company_name || "Company" };
  }
  if (t.people[0]) {
    return { kind: "person", id: t.people[0].id, name: t.people[0].name };
  }
  return null;
}

export type GroupBy = "due" | "record" | "kind";

export const GROUP_LABEL: Record<GroupBy, string> = { due: "Due date", record: "Record", kind: "Type" };

export interface Group {
  id: string;
  label: string;
  items: Item[];
  /** tone: overdue groups read in --danger. */
  tone?: "danger";
}

const KIND_LABEL: Record<ActivityKind | "next_step", string> = {
  task: "Tasks",
  call: "Calls",
  meeting: "Meetings",
  email: "Emails",
  deadline: "Deadlines",
  lunch: "Lunches",
  next_step: "Deal next steps",
};

function byDay(a: Item, b: Item): number {
  const da = itemDay(a) ?? "9999";
  const db = itemDay(b) ?? "9999";
  if (da !== db) {
    return da < db ? -1 : 1;
  }
  const ta = a.type === "task" ? (a.task.due_time ?? "") : "";
  const tb = b.type === "task" ? (b.task.due_time ?? "") : "";
  if (ta !== tb) {
    return ta < tb ? -1 : 1;
  }
  return itemSubject(a).localeCompare(itemSubject(b));
}

/** groupInbox: the items in groups, empty groups left out; by due date the
 *  buckets keep their fixed order, by record and by type the groups go by
 *  their earliest item. */
export function groupInbox(items: readonly Item[], today: string, by: GroupBy = "due"): Group[] {
  const sorted = [...items].sort(byDay);
  if (by === "due") {
    return BUCKETS.map((b) => ({
      id: b,
      label: BUCKET_LABEL[b],
      items: sorted.filter((it) => bucketOf(itemDay(it), today) === b),
      tone: b === "overdue" ? ("danger" as const) : undefined,
    })).filter((g) => g.items.length > 0);
  }
  const groups = new Map<string, Group>();
  for (const it of sorted) {
    let id: string;
    let label: string;
    if (by === "kind") {
      id = it.type === "step" ? "next_step" : it.task.kind;
      label = KIND_LABEL[id as ActivityKind | "next_step"] ?? id;
    } else {
      const r = itemRecord(it);
      id = r ? `${r.kind}:${r.id}` : "none";
      label = r ? r.name : "Not linked to a record";
    }
    const g = groups.get(id) ?? { id, label, items: [] };
    g.items.push(it);
    groups.set(id, g);
  }
  return [...groups.values()];
}

/** defaultOpen: which groups start expanded: Overdue and Today, or the
 *  first group when neither has anything. */
export function defaultOpen(groups: readonly Group[]): Set<string> {
  const open = new Set(groups.filter((g) => g.id === "overdue" || g.id === "today").map((g) => g.id));
  if (open.size === 0 && groups[0]) {
    open.add(groups[0].id);
  }
  return open;
}

/** nextKey: the key after `key` among the visible ones (the one before at
 *  the end), so the focus stays in the queue after a task leaves it. */
export function nextKey(keys: readonly string[], key: string): string | null {
  const i = keys.indexOf(key);
  if (i < 0) {
    return keys[0] ?? null;
  }
  return keys[i + 1] ?? keys[i - 1] ?? null;
}

// ---- snooze ----

export interface SnoozeChoice {
  id: string;
  label: string;
  /** at: the local moment the reminder moves to. */
  at: Date;
  /** when: the moment as the menu shows it ("Mon 21 Dec, 09:00"). */
  when: string;
}

const WD = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MON = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

const pad = (n: number) => String(n).padStart(2, "0");

/** localDay: the local calendar day of a moment, YYYY-MM-DD. */
export function localDay(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** atNine: 09:00 local time of a day. */
export function atNine(day: string): Date {
  const [y, m, d] = day.split("-").map(Number);
  return new Date(y, m - 1, d, 9, 0, 0, 0);
}

/** formatWhen: "Today 15:00", "Tomorrow 09:00", "Mon 21 Dec, 09:00". */
export function formatWhen(at: Date, now: Date): string {
  const time = `${pad(at.getHours())}:${pad(at.getMinutes())}`;
  const day = localDay(at);
  const today = localDay(now);
  if (day === today) {
    return `Today ${time}`;
  }
  if (day === addDays(today, 1)) {
    return `Tomorrow ${time}`;
  }
  const year = at.getFullYear() !== now.getFullYear() ? ` ${at.getFullYear()}` : "";
  return `${WD[at.getDay()]} ${at.getDate()} ${MON[at.getMonth()]}${year}, ${time}`;
}

/** snoozeChoices: later today (+3 h, rounded up to the quarter hour; only
 *  before 21:00), tomorrow 09:00, the coming Monday 09:00, a week from
 *  today and a month from today, each with the moment it lands on. */
export function snoozeChoices(now: Date): SnoozeChoice[] {
  const today = localDay(now);
  const out: SnoozeChoice[] = [];
  const later = new Date(now.getTime() + 3 * 3600_000);
  later.setSeconds(0, 0);
  later.setMinutes(Math.ceil(later.getMinutes() / 15) * 15);
  if (localDay(later) === today && later.getHours() < 21) {
    out.push({ id: "later", label: "Later today", at: later, when: "" });
  }
  out.push({ id: "tomorrow", label: "Tomorrow", at: atNine(addDays(today, 1)), when: "" });
  const wd = now.getDay();
  const toMonday = wd === 1 ? 7 : (8 - wd) % 7;
  out.push({ id: "monday", label: "Monday", at: atNine(addDays(today, toMonday)), when: "" });
  out.push({ id: "week", label: "Next week", at: atNine(addDays(today, 7)), when: "" });
  out.push({ id: "month", label: "In a month", at: atNine(addMonths(today, 1)), when: "" });
  // Two choices on the same moment (Monday is next week) keep the first.
  const seen = new Set<number>();
  return out
    .filter((c) => (seen.has(c.at.getTime()) ? false : (seen.add(c.at.getTime()), true)))
    .map((c) => ({ ...c, when: formatWhen(c.at, now) }));
}

/** snoozePatch: what a snooze changes. The reminder moves; the due day
 *  moves too only when asked (crm-ux.md 8.2). A deal's next step has no
 *  reminder of its own, so its day moves. */
export function snoozePatch(it: Item, at: Date, moveDue: boolean): { remind_at?: string; due?: string; next_step_at?: string } {
  if (it.type === "step") {
    return { next_step_at: localDay(at) };
  }
  const p: { remind_at?: string; due?: string } = { remind_at: at.toISOString() };
  if (moveDue || !it.task.due) {
    p.due = localDay(at);
  }
  return p;
}

// ---- completing calls and meetings ----

/** needsOutcome: a call, meeting or lunch asks what came of it. */
export function needsOutcome(kind: ActivityKind): boolean {
  return kind === "call" || kind === "meeting" || kind === "lunch";
}

export const CALL_OUTCOMES = ["Connected", "No answer", "Left voicemail"];
export const MEETING_OUTCOMES = ["Held", "Moved", "No-show"];

/** outcomeNote: the line a finished call or meeting adds to its note. */
export function outcomeNote(outcome: string, text: string): string {
  const t = text.trim();
  if (!outcome) {
    return t;
  }
  return t ? `Outcome: ${outcome}. ${t}` : `Outcome: ${outcome}.`;
}

/** relativeDue: "2 days ago", "Today 15:00", "Tomorrow", "Mon 21 Dec". */
export function relativeDue(day: string | undefined, time: string | undefined, today: string): string {
  if (!day) {
    return "No date";
  }
  const diff = Math.round((toDate(day).getTime() - toDate(today).getTime()) / 86_400_000);
  const t = time ? ` ${time}` : "";
  if (diff === 0) {
    return `Today${t}`;
  }
  if (diff === 1) {
    return `Tomorrow${t}`;
  }
  if (diff === -1) {
    return "Yesterday";
  }
  if (diff < 0) {
    return `${-diff} days ago`;
  }
  const d = toDate(day);
  const year = day.slice(0, 4) !== today.slice(0, 4) ? ` ${day.slice(0, 4)}` : "";
  return `${WD[d.getUTCDay()]} ${d.getUTCDate()} ${MON[d.getUTCMonth()]}${year}${t}`;
}
