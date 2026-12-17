// People's names in place of their sign-in names: the Access page gives each
// user a display name (GET /api/state user_names), and every owner, author
// and assignee is shown by it; the login stays the value underneath.

import type { Option } from "./ui/types";

let names: Record<string, string> = {};
let seats: string[] = [];

export function setUserNames(map: Record<string, string> | undefined): void {
  names = map ?? {};
}

/** setUserSeats keeps the logins who can work on the data (GET /api/me
 *  users), so the owner filters list them before any task is theirs. */
export function setUserSeats(logins: string[] | undefined): void {
  seats = [...(logins ?? [])];
}

/** userSeats: the logins who can work on the data. */
export function userSeats(): string[] {
  return seats;
}

/** withSeats: the logins given plus every user with a seat, once each,
 *  sorted. */
export function withSeats(logins: Iterable<string | undefined>): string[] {
  const out = new Set<string>();
  for (const l of [...logins, ...seats]) {
    const v = (l ?? "").trim();
    if (v) {
      out.add(v);
    }
  }
  return [...out].sort();
}

/** userName: the display name of a login, the login itself without one. */
export function userName(login: string | undefined | null): string {
  if (!login) {
    return "";
  }
  return names[login]?.trim() || login;
}

/** ownerOptions: logins as select options labelled with their names,
 *  "(me)" after the visitor's own; sorted by the label. */
export function ownerOptions(logins: Iterable<string | undefined>, me?: string): Option[] {
  const seen = new Set<string>();
  const out: Option[] = [];
  for (const l of logins) {
    const v = (l ?? "").trim();
    if (!v || seen.has(v.toLowerCase())) {
      continue;
    }
    seen.add(v.toLowerCase());
    out.push({ value: v, label: v === me ? `${userName(v)} (me)` : userName(v) });
  }
  return out.sort((a, b) => a.label.localeCompare(b.label));
}
