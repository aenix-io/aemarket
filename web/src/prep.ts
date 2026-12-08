// What an assistant prepares for the owner's day, as the interface reads it:
// the reasons a person is excluded, the rows that ask for a comment (and so
// show the post picked for them), and today's rows prepared for someone.
// Pure. Design: docs/design/assistant-prep.md.

import { absoluteDate } from "./format";
import type { ActionGroup, ActionItem, ActionKind, ExclusionReason, Person, PrepItem, SnoozeReason } from "./types";

export const EXCLUSION_REASONS: readonly { value: ExclusionReason; label: string }[] = [
  { value: "broken_account", label: "Broken account" },
  { value: "wrong_person", label: "Wrong person" },
  { value: "not_relevant", label: "Not relevant" },
  { value: "duplicate", label: "Duplicate" },
  { value: "other", label: "Other" },
];

/** exclusionLabel: a reason in words. */
export function exclusionLabel(r: ExclusionReason | string): string {
  return EXCLUSION_REASONS.find((x) => x.value === r)?.label ?? r;
}

/** POST_ABOUT_MAX: the longest "about" line of a post, as the server takes it. */
export const POST_ABOUT_MAX = 200;

/** postProblem: what is wrong with a post's address and line, "" when nothing. */
export function postProblem(url: string, about: string): string {
  let u: URL;
  try {
    u = new URL(url.trim());
  } catch {
    return "The post's address starts with https://";
  }
  if ((u.protocol !== "http:" && u.protocol !== "https:") || !u.host) {
    return "The post's address starts with https://";
  }
  if (/[\r\n]/.test(about)) {
    return "About is one line";
  }
  if ([...about.trim()].length > POST_ABOUT_MAX) {
    return `About is at most ${POST_ABOUT_MAX} characters`;
  }
  return "";
}

/** commentRow: a person's row whose action is a comment on their post — it shows the post picked for them. */
export function commentRow(kind: ActionKind, item: ActionItem): boolean {
  return !!item.person_id && (kind === "start" || kind === "engage" || item.touch === "comment_post" || item.touch === "same_thread");
}

/** prepTarget: what a row's Ready mark is set on — the person, else the company; null for a row of neither. */
export function prepTarget(item: ActionItem): PrepItem | null {
  if (item.person_id) {
    return { kind: "person", id: item.person_id };
  }
  if (item.company_id) {
    return { kind: "company", id: item.company_id };
  }
  return null;
}

/** preparedFor: the groups with only the rows prepared today for who, in order; every group stays. */
export function preparedFor(groups: readonly ActionGroup[], who: string): ActionGroup[] {
  return groups.map((g) => ({ ...g, items: g.items.filter((i) => i.prepared?.for === who) }));
}

/** preparedCounts: how many rows are prepared today for each person, most first, then by name. */
export function preparedCounts(groups: readonly ActionGroup[]): { who: string; n: number }[] {
  const n = new Map<string, number>();
  for (const g of groups) {
    for (const i of g.items) {
      if (i.prepared?.for) {
        n.set(i.prepared.for, (n.get(i.prepared.for) ?? 0) + 1);
      }
    }
  }
  return [...n.entries()].map(([who, k]) => ({ who, n: k })).sort((a, b) => b.n - a.n || a.who.localeCompare(b.who));
}

/** preparedLine: the header's words for the counts ("3 prepared for tym83 today"), "" when none. */
export function preparedLine(counts: readonly { who: string; n: number }[]): string {
  if (counts.length === 0) {
    return "";
  }
  return `${counts.map((c) => `${c.n} prepared for ${c.who}`).join(", ")} today`;
}

// ---- snoozing (docs/design/assistant-prep.md, section 5) ----

export const SNOOZE_REASONS: readonly { value: SnoozeReason; label: string }[] = [
  { value: "quiet_linkedin", label: "Quiet on LinkedIn" },
  { value: "other", label: "Other" },
];

/** SNOOZE_LENGTHS: how long a person can be snoozed for; the first is the default. */
export const SNOOZE_LENGTHS: readonly { days: number; label: string }[] = [
  { days: 14, label: "2 weeks" },
  { days: 30, label: "30 days" },
  { days: 60, label: "60 days" },
  { days: 90, label: "90 days" },
];

/** snoozeLabel: a snooze reason in words. */
export function snoozeLabel(r: SnoozeReason | string): string {
  return SNOOZE_REASONS.find((x) => x.value === r)?.label ?? r;
}

/** shortDate: "22 Dec" for a day of the current year as the server counts it, "22 Dec 2027" for another. */
export function shortDate(day: string, today: string): string {
  const full = absoluteDate(day); // "Tue, 22 Dec 2026"
  const m = /^\w+, (\d+ \w+) (\d+)$/.exec(full);
  if (!m) {
    return day;
  }
  return m[2] === today.slice(0, 4) ? m[1] : `${m[1]} ${m[2]}`;
}

/** snoozeLine: "Snoozed until 22 Dec · Quiet on LinkedIn · by leonella", "" when the person is not snoozed today. */
export function snoozeLine(p: Pick<Person, "snoozed" | "snoozed_now">, today: string): string {
  if (!p.snoozed_now || !p.snoozed) {
    return "";
  }
  return [`Snoozed until ${shortDate(p.snoozed.until, today)}`, snoozeLabel(p.snoozed.reason), p.snoozed.by && `by ${p.snoozed.by}`].filter(Boolean).join(" · ");
}

// ---- a person's post goes to the person's row (section 7) ----

function linkedInHost(host: string): boolean {
  const h = host.toLowerCase();
  return h === "linkedin.com" || h.endsWith(".linkedin.com");
}

/** linkedInPost: whether an address is a LinkedIn post, and the handle it names ("" for /feed/update/…); null when it is no post. */
export function linkedInPost(raw: string | undefined): { handle: string } | null {
  let u: URL;
  try {
    u = new URL((raw ?? "").trim());
  } catch {
    return null;
  }
  if (!linkedInHost(u.host)) {
    return null;
  }
  const parts = u.pathname.split("/").filter(Boolean);
  if (parts[0] === "posts" && parts[1]) {
    const handle = decodeURIComponent(parts[1].split("_")[0]).toLowerCase();
    return handle ? { handle } : null;
  }
  if (parts[0] === "feed" && parts[1] === "update" && parts[2]) {
    return { handle: "" };
  }
  return null;
}

/** linkedInHandle: the handle of a profile (linkedin.com/in/<handle>), lower case; "" for anything else. */
export function linkedInHandle(profile: string | undefined): string {
  const s = (profile ?? "").trim();
  if (!s) {
    return "";
  }
  let u: URL;
  try {
    u = new URL(s.includes("://") ? s : `https://${s}`);
  } catch {
    return "";
  }
  const parts = u.pathname.split("/").filter(Boolean);
  return linkedInHost(u.host) && parts[0] === "in" && parts[1] ? decodeURIComponent(parts[1]).toLowerCase() : "";
}

/** postOwnerGuess: the person among people whose handle a post's address names, "" when none. */
export function postOwnerGuess(people: readonly Person[], url: string | undefined): string {
  const post = linkedInPost(url);
  if (!post?.handle) {
    return "";
  }
  return people.find((p) => linkedInHandle(p.linkedin) === post.handle)?.id ?? "";
}
