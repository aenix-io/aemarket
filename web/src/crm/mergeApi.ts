// The possible duplicates and the merge of two companies or two people
// (docs/design/crm.md, "Duplicates and merging"): the typed client of
// GET /api/crm/duplicates, POST /api/crm/duplicates/dismiss,
// GET /api/crm/merge/preview and POST /api/crm/merge, and the pure rules
// the merge screen draws from.

import { request } from "../api";
import { crmHref } from "../routes";
import { count, formatNumber } from "../ui/format";

export type MergeKind = "company" | "person";
export type MergeChoice = "keep" | "other" | "both";

/** DuplicateCandidate is a pair of records that may be the same one. */
export interface DuplicateCandidate {
  kind: MergeKind;
  id: string;
  of_id: string;
  name: string;
  of_name: string;
  reason: "domain" | "name" | "email" | "linkedin" | string;
  value?: string;
  source: "pipedrive" | "live" | string;
  dismissed?: boolean;
}

export interface DuplicateList {
  items: DuplicateCandidate[];
  total: number;
}

/** MergeRecord is a company or a person as the preview carries it. */
export type MergeRecord = { id: string; name: string; version?: string } & Record<string, unknown>;

/** MergeField is a field both records fill with different values. */
export interface MergeField {
  key: string;
  label: string;
  keep: unknown;
  other: unknown;
  keep_text: string;
  other_text: string;
  default: MergeChoice;
  both?: boolean;
}

export interface MergePreview {
  kind: MergeKind;
  keep: MergeRecord;
  other: MergeRecord;
  fields: MergeField[];
  result: MergeRecord;
  moves: Record<string, number>;
  pairs: number;
  url: string;
}

export interface MergeInput {
  kind: MergeKind;
  keep_id: string;
  other_id: string;
  keep_version?: string;
  other_version?: string;
  choices: Record<string, MergeChoice>;
}

export interface MergeResult {
  id: string;
  version: string;
  undo_id: string;
  moves: Record<string, number>;
}

export interface PairRef {
  kind: MergeKind;
  id: string;
  of_id: string;
}

const enc = encodeURIComponent;

export const mergeApi = {
  duplicates: (q: { kind?: MergeKind; id?: string; dismissed?: boolean } = {}) => {
    const p = new URLSearchParams();
    if (q.kind) {
      p.set("kind", q.kind);
    }
    if (q.id) {
      p.set("id", q.id);
    }
    if (q.dismissed) {
      p.set("dismissed", "1");
    }
    const s = p.toString();
    return request<DuplicateList>("GET", `/api/crm/duplicates${s ? `?${s}` : ""}`).then((d) => ({ items: d?.items ?? [], total: d?.total ?? 0 }));
  },
  dismiss: (pairs: PairRef[]) => request<{ dismissed: number }>("POST", "/api/crm/duplicates/dismiss", { pairs }),
  preview: (kind: MergeKind, keep: string, other: string) => request<MergePreview>("GET", `/api/crm/merge/preview?kind=${enc(kind)}&keep=${enc(keep)}&other=${enc(other)}`),
  merge: (b: MergeInput) => request<MergeResult>("POST", "/api/crm/merge", b),
};

/** TAB_OF: the CRM tab a kind of record lives in. */
export const TAB_OF = { company: "accounts", person: "contacts" } as const;

/** NOUN: the words for one record and for many. */
export const NOUN: Record<MergeKind, [string, string]> = { company: ["company", "companies"], person: ["person", "people"] };

/** mergeHref: the merge screen with the record that stays and the one
 *  folded into it (the form the server's preview url uses). */
export function mergeHref(kind: MergeKind, keep: string, other: string): string {
  return `${crmHref(TAB_OF[kind], "merge")}?keep=${enc(keep)}&other=${enc(other)}`;
}

/** duplicatesHref: the possible duplicates of one kind, or of one record. */
export function duplicatesHref(kind: MergeKind, record?: string): string {
  return `${crmHref(TAB_OF[kind], "duplicates")}${record ? `?record=${enc(record)}` : ""}`;
}

/** defaultChoices: the choice the server would make for each field. */
export function defaultChoices(fields: readonly MergeField[]): Record<string, MergeChoice> {
  return Object.fromEntries(fields.map((f) => [f.key, f.default]));
}

/** swapChoice: a choice seen from the other side, after the two records
 *  trade places ("both" stays). */
export function swapChoice(c: MergeChoice): MergeChoice {
  return c === "keep" ? "other" : c === "other" ? "keep" : c;
}

/** swapChoices turns every choice to follow the values, not the sides. */
export function swapChoices(choices: Record<string, MergeChoice>): Record<string, MergeChoice> {
  return Object.fromEntries(Object.entries(choices).map(([k, v]) => [k, swapChoice(v)]));
}

/** carryChoices: the choices made so far, for the fields a fresh preview
 *  still lists; a new field takes its default. */
export function carryChoices(fields: readonly MergeField[], made: Record<string, MergeChoice>): Record<string, MergeChoice> {
  return Object.fromEntries(fields.map((f) => [f.key, made[f.key] && (made[f.key] !== "both" || f.both) ? made[f.key] : f.default]));
}

/** mergeBody: what POST /api/crm/merge gets: both versions and a choice
 *  for every field the preview listed. */
export function mergeBody(p: MergePreview, choices: Record<string, MergeChoice>): MergeInput {
  return {
    kind: p.kind,
    keep_id: p.keep.id,
    other_id: p.other.id,
    keep_version: p.keep.version,
    other_version: p.other.version,
    choices: carryChoices(p.fields, choices),
  };
}

/** MOVE_WORDS: what each kind of moved record is called. */
const MOVE_WORDS: [string, string, string][] = [
  ["deals", "deal", "deals"],
  ["people", "person", "people"],
  ["companies", "company", "companies"],
  ["activities", "task or meeting", "tasks and meetings"],
  ["notes", "note", "notes"],
  ["mail", "email thread", "email threads"],
  ["files", "file", "files"],
  ["touches", "outreach touch", "outreach touches"],
  ["signals", "signal", "signals"],
  ["events", "event", "events"],
  ["content", "content item", "content items"],
  ["submissions", "form submission", "form submissions"],
  ["sequences", "sequence", "sequences"],
  ["drafts", "draft", "drafts"],
];

/** movesList: the moved records as words, in a fixed order ("3 deals",
 *  "9 notes"); a kind the server added later is named by its key. */
export function movesList(moves: Record<string, number>): string[] {
  const known = new Set(MOVE_WORDS.map((w) => w[0]));
  const out: string[] = [];
  for (const [k, one, many] of MOVE_WORDS) {
    if (moves[k] > 0) {
      out.push(count(moves[k], one, many));
    }
  }
  for (const [k, n] of Object.entries(moves)) {
    if (!known.has(k) && n > 0) {
      out.push(`${formatNumber(n)} ${k}`);
    }
  }
  return out;
}

/** joinWords: "a", "a and b", "a, b and c". */
export function joinWords(xs: readonly string[]): string {
  if (xs.length <= 1) {
    return xs[0] ?? "";
  }
  return `${xs.slice(0, -1).join(", ")} and ${xs[xs.length - 1]}`;
}

/** movesText: the sentence on what moves to the record that stays. */
export function movesText(moves: Record<string, number>, keepName: string): string {
  const xs = movesList(moves);
  if (xs.length === 0) {
    return `No deals, notes, emails or other records are linked to it, so nothing else moves to ${keepName}.`;
  }
  const n = Object.values(moves).reduce((a, b) => a + (b > 0 ? b : 0), 0);
  return `${joinWords(xs)} ${n === 1 ? "moves" : "move"} to ${keepName}.`;
}

/** REASON: what the two records share, as a phrase. */
export const REASON: Record<string, string> = { domain: "Same domain", name: "Same name", email: "Same email", linkedin: "Same LinkedIn profile" };

/** SOURCE: who found the pair. */
export const SOURCE: Record<string, string> = { pipedrive: "Pipedrive import", live: "Matching here" };

/** reasonText: "Same domain: elastx.se". */
export function reasonText(d: Pick<DuplicateCandidate, "reason" | "value">): string {
  const r = REASON[d.reason] ?? `Same ${d.reason}`;
  return d.value ? `${r}: ${d.value}` : r;
}

// ---- the fields a merge takes without a choice ----

/** HIDDEN: keys the screen never lists: ids, versions, the history and the
 *  merge's own bookkeeping. */
const HIDDEN = new Set(["id", "version", "created_at", "created_by", "updated_at", "updated_by", "pipedrive_id", "pipedrive_ids", "merged_ids", "history", "provenance", "prepared", "pipedrive", "fields"]);

/** LABELS: the built-in fields' names where the key does not say it. */
const LABELS: Record<string, string> = {
  linkedin: "LinkedIn",
  apollo_id: "Apollo ID",
  revenue_usd: "Revenue (USD)",
  company_id: "Company",
  legal_basis: "Legal basis",
  past_companies: "Past employers",
  integrators: "Integrators",
  emails: "Other emails",
  phones: "Phones",
  hq: "Headquarters",
  url: "Website",
  crunchbase: "Crunchbase",
  github: "GitHub",
};

/** keyLabel: a field's name from its key ("research_note" → "Research note"). */
export function keyLabel(key: string, custom: Record<string, string> = {}): string {
  if (key.startsWith("fields.")) {
    const k = key.slice(7);
    return custom[k] ?? keyLabel(k);
  }
  if (LABELS[key]) {
    return LABELS[key];
  }
  const s = key.replace(/_/g, " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/** empty: whether a value counts as not filled. */
export function isEmpty(v: unknown): boolean {
  return v === undefined || v === null || v === "" || v === false || v === 0 || (Array.isArray(v) && v.length === 0) || (typeof v === "object" && !Array.isArray(v) && Object.keys(v as object).length === 0);
}

/** flat: a record's values with the custom fields spread into their own
 *  keys ("fields.<key>"), as the server lists them. */
function flat(r: MergeRecord): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(r)) {
    if (k === "fields" && v && typeof v === "object" && !Array.isArray(v)) {
      for (const [fk, fv] of Object.entries(v as Record<string, unknown>)) {
        out[`fields.${fk}`] = fv;
      }
    } else {
      out[k] = v;
    }
  }
  return out;
}

/** AutoField is a field the merge takes without asking: one only the
 *  merged record fills ("other"), or a list both fill that it joins. */
export interface AutoField {
  key: string;
  how: "other" | "joined";
  value: unknown;
}

/** autoFields: what the record that stays gains without a choice, from
 *  the two records and the result the preview made. */
export function autoFields(p: Pick<MergePreview, "keep" | "other" | "result" | "fields">): AutoField[] {
  const keep = flat(p.keep);
  const other = flat(p.other);
  const result = flat(p.result);
  const chosen = new Set(p.fields.map((f) => f.key));
  const out: AutoField[] = [];
  for (const k of Object.keys(other).sort()) {
    if (HIDDEN.has(k) || chosen.has(k) || isEmpty(other[k])) {
      continue;
    }
    const v = result[k] ?? other[k];
    if (isEmpty(keep[k])) {
      out.push({ key: k, how: "other", value: v });
    } else if (Array.isArray(keep[k]) && JSON.stringify(keep[k]) !== JSON.stringify(v)) {
      out.push({ key: k, how: "joined", value: v });
    }
  }
  return out;
}

/** valueText: a value as one line of text; null for a structure that has
 *  no short form (the screen names the field alone). */
export function valueText(v: unknown, names: (id: string) => string | undefined = () => undefined): string | null {
  if (typeof v === "string") {
    return names(v) ?? v;
  }
  if (typeof v === "number") {
    return formatNumber(v);
  }
  if (typeof v === "boolean") {
    return v ? "Yes" : "No";
  }
  if (Array.isArray(v)) {
    const xs = v.map((x) => valueText(x, names));
    return xs.every((x) => x !== null) ? xs.join(", ") : null;
  }
  return null;
}

/** changedKeys: the keys whose values differ between two versions of a
 *  record (a 409 says which record changed; this says what). */
export function changedKeys(before: Record<string, unknown>, after: Record<string, unknown>): string[] {
  const a = flat(before as MergeRecord);
  const b = flat(after as MergeRecord);
  const keys = new Set([...Object.keys(a), ...Object.keys(b)]);
  return [...keys].filter((k) => !HIDDEN.has(k) && JSON.stringify(a[k] ?? null) !== JSON.stringify(b[k] ?? null)).sort();
}
