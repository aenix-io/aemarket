// The composer's counters in each destination's own unit, over the shared
// rules of checks.ts (mirrored from pkg/content with shared test vectors).

import { count, lengthChecks, mastodonLimit, seeMore as cut, telegramLimit, xCost as cost, xLimit, type Check } from "./checks";
import type { AccountView, Destination, Variant } from "./types";

export interface Count {
  n: number;
  limit: number;
  unit: string;
}

const UNIT: Record<string, string> = {
  weighted: "characters as X counts them: a link is 23, an emoji 2",
  graphemes: "characters as Bluesky counts them",
  characters: "characters",
};

/** countPart: one part's length in the destination's unit and its limit;
 *  null for destinations without a per-post limit (blogs). */
export function countPart(d: Destination, text: string, account?: Pick<AccountView, "max_characters" | "premium">, fields?: Record<string, string>): Count | null {
  const c = count(d, text, account);
  if (!c.limit) {
    return null;
  }
  const v = { destination: d, parts: [{ text }], fields };
  let limit = c.limit;
  if (d === "x") {
    limit = xLimit(v, account);
  } else if (d === "mastodon") {
    limit = mastodonLimit(account);
  } else if (d === "telegram") {
    limit = telegramLimit(v)[0];
  }
  return { n: c.n, limit, unit: d === "mastodon" ? "characters, a link is 23" : (UNIT[c.unit] ?? c.unit) };
}

/** seeMore: LinkedIn's feed cut, as the backend computes it. */
export function seeMore(text: string): { shown: string; cut: boolean } {
  return cut(text);
}

/** xCost: what X charges for the variant. */
export function xCost(v: Pick<Variant, "parts" | "first_comment" | "destination" | "fields">): number {
  return cost(v);
}

/** liveChecks: the length checks the composer runs while typing. */
export function liveChecks(v: Pick<Variant, "parts" | "first_comment" | "destination" | "fields">, account?: Pick<AccountView, "max_characters" | "premium">): Check[] {
  return lengthChecks(v, account);
}

/** titleLimit: the title limits the composer counts. */
export function titleLimit(d: Destination): number | null {
  switch (d) {
    case "habr":
      return 120;
    case "youtube":
      return 100;
    case "hn":
      return 80;
    case "reddit":
      return 300;
    default:
      return null;
  }
}
