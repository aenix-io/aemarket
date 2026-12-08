// What an assistant prepares for the owner's day, as the interface reads it:
// the reasons a person is excluded, the rows that ask for a comment (and so
// show the post picked for them), and today's rows prepared for someone.
// Pure. Design: docs/design/assistant-prep.md.

import type { ActionGroup, ActionItem, ActionKind, ExclusionReason, PrepItem } from "./types";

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
