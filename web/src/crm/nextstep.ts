// The rules of planning a deal's next step: the kinds a step can be, the
// day choices offered, and the activity the form creates. Pure, for tests.

import { addDays, toDate } from "../ui/dates";
import type { ActivityInput, ActivityKind } from "./api";

/** STEP_KINDS: what a next step can be, in the order the form offers them. */
export const STEP_KINDS: readonly { kind: ActivityKind; label: string; subject: string }[] = [
  { kind: "call", label: "Call", subject: "Call" },
  { kind: "meeting", label: "Meeting", subject: "Meeting" },
  { kind: "email", label: "Email", subject: "Write" },
  { kind: "task", label: "Task", subject: "Follow up" },
];

export interface DayChoice {
  label: string;
  day: string;
}

/** nextWorkday: the day after, skipping Saturday and Sunday. */
export function nextWorkday(today: string): string {
  let d = addDays(today, 1);
  while ([0, 6].includes(toDate(d).getUTCDay())) {
    d = addDays(d, 1);
  }
  return d;
}

/** nextMonday: the Monday of the next week. */
export function nextMonday(today: string): string {
  const wd = toDate(today).getUTCDay(); // 0 is Sunday
  return addDays(today, wd === 0 ? 1 : 8 - wd);
}

/** addWorkdays: n working days on, skipping weekends. */
export function addWorkdays(today: string, n: number): string {
  let d = today;
  for (let i = 0; i < n; i++) {
    d = nextWorkday(d);
  }
  return d;
}

/** dayChoices: the one-click days the form offers from today, each a
 *  different day: "Tomorrow" and "In 3 days" count working days. */
export function dayChoices(today: string): DayChoice[] {
  const next = nextWorkday(today);
  return [
    { label: "Today", day: today },
    { label: next === addDays(today, 1) ? "Tomorrow" : "Monday", day: next },
    { label: "In 3 days", day: addWorkdays(today, 3) },
    { label: "In a week", day: addDays(today, 7) },
    { label: "In 2 weeks", day: addDays(today, 14) },
  ];
}

/** validTime: an empty time or HH:MM on the 24-hour clock. */
export function validTime(t: string): boolean {
  return t === "" || /^([01]\d|2[0-3]):[0-5]\d$/.test(t);
}

export interface StepDraft {
  kind: ActivityKind;
  subject: string;
  day: string;
  time: string;
}

export interface StepLinks {
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
  owner?: string;
}

/** stepError: what keeps a draft from being saved, or "" when it can be. */
export function stepError(d: StepDraft): string {
  if (!d.day) {
    return "Choose the day of the next step.";
  }
  if (!validTime(d.time)) {
    return "Type the time as HH:MM, such as 14:30, or leave it empty.";
  }
  return "";
}

/** stepActivity: the activity a draft creates; an empty subject takes the
 *  kind's own, so "Call" alone is enough. */
export function stepActivity(d: StepDraft, links: StepLinks): ActivityInput {
  const subject = d.subject.trim() || STEP_KINDS.find((k) => k.kind === d.kind)?.subject || "Follow up";
  const out: ActivityInput = { kind: d.kind, subject, due: d.day, ...links };
  if (d.time) {
    out.due_time = d.time;
  }
  if (!out.person_ids?.length) {
    delete out.person_ids;
  }
  return out;
}
