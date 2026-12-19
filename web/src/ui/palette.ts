// The command palette's model (crm-ux.md 3.2): a registry of command sources
// that screens add and remove, fuzzy matching ranked by match quality and
// recency, prefixes (> commands, @ people, # companies, $ deals), context
// commands first, and nested steps. Pure.

import type { IconName } from "./icons";
import { fold } from "./fold";

export type CommandKind = "command" | "nav" | "setting" | "person" | "company" | "deal" | "form" | "campaign" | "playbook" | "article" | "view";

/** RECORD_KINDS: the kinds listed under Records and kept in Recent. */
export const RECORD_KINDS: readonly CommandKind[] = ["deal", "company", "person", "form", "campaign", "playbook", "article"];

export interface Command {
  id: string;
  label: string;
  kind?: CommandKind;
  icon?: IconName;
  /** detail: the grey text after the label (type · segment · count). */
  detail?: string;
  keywords?: string[];
  shortcut?: string;
  /** context: an action on the open record or the selection, listed first. */
  context?: boolean;
  /** run: what Enter does. ⌘Enter passes alt: true (open in the panel). */
  run?: (opts: { alt: boolean }) => void;
  /** steps: choosing the command replaces the list with these (nested step). */
  steps?: () => Command[];
  /** placeholder: the input's hint inside this command's step. */
  placeholder?: string;
  /** actions: what Tab on a record result lists, without opening it. */
  actions?: () => Command[];
  /** create: listed in the Create step that C opens. */
  create?: boolean;
  /** found: the server matched it (accents, email); it stays in the
   *  results even where the local fuzzy match does not see it. */
  found?: boolean;
}

/** RemoteSource: records found on the server per query (deals, forms,
 *  campaigns and the rest), and a way to rebuild a recent record's
 *  command from what Recent stored about it. */
export interface RemoteSource {
  search: (query: string, kinds: CommandKind[], signal: AbortSignal) => Promise<Command[]>;
  revive: (r: RecentItem) => Command | null;
}

/** RecentItem: what Recent keeps about a record between visits. */
export interface RecentItem {
  id: string;
  kind: CommandKind;
  label: string;
  detail?: string;
}

/** prefixKinds: the record kinds a query's prefix limits the search to;
 *  null searches every kind, [] none (">" lists commands only). */
export function prefixKinds(query: string): CommandKind[] | null {
  const p = query.trimStart()[0];
  if (!p || !PREFIX[p]) {
    return null;
  }
  return PREFIX[p].filter((k) => RECORD_KINDS.includes(k));
}

/** merge adds the remote results to the local commands; a local command
 *  with the same id wins. */
export function merge(local: Command[], remote: Command[]): Command[] {
  const ids = new Set(local.map((c) => c.id));
  return [...local, ...remote.filter((c) => !ids.has(c.id))];
}

export type CommandSource = () => Command[];

export class CommandRegistry {
  private sources = new Map<number, CommandSource>();
  private seq = 0;
  remote: RemoteSource | null = null;
  /** ask hands a question to the assistant (AssistantProvider sets it);
   *  with it the palette offers "Ask AI" for what was typed. */
  ask: ((text: string) => void) | null = null;

  add(src: CommandSource): () => void {
    const id = ++this.seq;
    this.sources.set(id, src);
    return () => {
      this.sources.delete(id);
    };
  }

  /** all collects every source's commands; a later source's command with the
   *  same id replaces an earlier one. */
  all(): Command[] {
    const byId = new Map<string, Command>();
    for (const src of this.sources.values()) {
      for (const c of src()) {
        byId.set(c.id, c);
      }
    }
    return [...byId.values()];
  }
}

/** fuzzyScore: higher is better, null when q is not a subsequence of text.
 *  Bonuses for a prefix match, word starts and consecutive letters. */
export function fuzzyScore(q: string, text: string): number | null {
  const query = fold(q.trim());
  if (!query) {
    return 0;
  }
  const t = fold(text);
  if (t.startsWith(query)) {
    return 1000 - t.length;
  }
  const at = t.indexOf(query);
  if (at >= 0) {
    const wordStart = at === 0 || /[\s\-_.@/·—]/.test(t[at - 1]);
    return (wordStart ? 800 : 600) - at - t.length / 10;
  }
  let score = 0;
  let ti = 0;
  let prev = -2;
  for (const ch of query) {
    if (ch === " ") {
      continue;
    }
    const found = t.indexOf(ch, ti);
    if (found < 0) {
      return null;
    }
    score += found === prev + 1 ? 15 : 1;
    if (found === 0 || /[\s\-_.@/·—]/.test(t[found - 1])) {
      score += 10;
    }
    prev = found;
    ti = found + 1;
  }
  return score - t.length / 20;
}

const PREFIX: Record<string, CommandKind[]> = {
  ">": ["command", "nav", "setting", "view"],
  "@": ["person"],
  "#": ["company"],
  $: ["deal"],
};

export const GROUP_ORDER = ["Context", "Recent", "Records", "Actions", "Go to", "Settings"] as const;
export type GroupName = (typeof GROUP_ORDER)[number];

export function groupOf(c: Command): GroupName {
  if (c.context) {
    return "Context";
  }
  switch (c.kind) {
    case "person":
    case "company":
    case "deal":
    case "form":
    case "campaign":
    case "playbook":
    case "article":
      return "Records";
    case "nav":
    case "view":
      return "Go to";
    case "setting":
      return "Settings";
    default:
      return "Actions";
  }
}

/** KIND_BONUS: among records matching alike, a deal comes before a
 *  company or a person of the same name (one searches for the deal far
 *  more often than for its company). */
const KIND_BONUS: Partial<Record<CommandKind, number>> = { deal: 40, company: 10, person: 10 };

/** KIND_WORD: the kind a record result shows next to its name. */
export const KIND_WORD: Partial<Record<CommandKind, string>> = { deal: "Deal", company: "Company", person: "Person", form: "Form", campaign: "Campaign", playbook: "Playbook", article: "Article" };

export interface Ranked {
  group: string;
  items: Command[];
}

/** rank filters and orders commands for a query. Empty query: context
 *  commands, the recent records and views (up to 8), then the five most used
 *  commands. With a query: each group ordered by score plus a recency bonus,
 *  context first, at most 8 items per group. */
export function rank(all: Command[], rawQuery: string, recent: string[], usage: Record<string, number> = {}): Ranked[] {
  let query = rawQuery.trimStart();
  let kinds: CommandKind[] | null = null;
  const p = query[0];
  if (p && PREFIX[p]) {
    kinds = PREFIX[p];
    query = query.slice(1);
  }
  const pool = kinds ? all.filter((c) => kinds?.includes(c.kind ?? "command")) : all;
  const byId = new Map(pool.map((c) => [c.id, c]));
  if (!query.trim()) {
    const out: Ranked[] = [];
    const ctx = pool.filter((c) => c.context);
    if (ctx.length) {
      out.push({ group: "Context", items: ctx });
    }
    const rec = recent.map((id) => byId.get(id)).filter((c): c is Command => !!c && !c.context).slice(0, 8);
    if (rec.length) {
      out.push({ group: "Recent", items: rec });
    }
    const used = new Set(rec.map((c) => c.id));
    const top = pool
      .filter((c) => !c.context && !used.has(c.id) && (c.kind ?? "command") === "command")
      .sort((a, b) => (usage[b.id] ?? 0) - (usage[a.id] ?? 0) || a.label.localeCompare(b.label))
      .slice(0, 5);
    if (top.length) {
      out.push({ group: "Actions", items: top });
    }
    if (kinds && out.length === 0) {
      out.push({ group: groupOf(pool[0] ?? { id: "", label: "" }), items: pool.slice(0, 8) });
    }
    return out;
  }
  const scored: { c: Command; s: number }[] = [];
  for (const c of pool) {
    let best: number | null = fuzzyScore(query, c.label);
    for (const k of c.keywords ?? []) {
      const s = fuzzyScore(query, k);
      if (s !== null && (best === null || s - 50 > best)) {
        best = s - 50;
      }
    }
    if (best === null && c.found) {
      best = 400;
    }
    if (best === null) {
      continue;
    }
    const r = recent.indexOf(c.id);
    const bonus = (r >= 0 ? 100 - r * 10 : 0) + Math.min(50, (usage[c.id] ?? 0) * 5) + (KIND_BONUS[c.kind ?? "command"] ?? 0);
    scored.push({ c, s: best + bonus });
  }
  scored.sort((a, b) => b.s - a.s || a.c.label.localeCompare(b.c.label));
  const groups = new Map<GroupName, Command[]>();
  for (const { c } of scored) {
    const g = groupOf(c);
    const list = groups.get(g) ?? [];
    if (list.length < 8) {
      list.push(c);
      groups.set(g, list);
    }
  }
  // groups come in the order of their best match, so a report found by its
  // name is not pushed below people whose titles merely contain the word
  return [...groups.entries()].map(([group, items]) => ({ group, items }));
}

/** rankStep: the list inside a nested step; all items for an empty query,
 *  matched and ordered by score otherwise, under the step's own heading. */
export function rankStep(title: string, items: Command[], query: string): Ranked[] {
  if (!query.trim()) {
    return [{ group: title, items }];
  }
  const scored = items
    .map((c) => ({ c, s: Math.max(fuzzyScore(query, c.label) ?? -Infinity, ...(c.keywords ?? []).map((k) => (fuzzyScore(query, k) ?? -Infinity) - 50)) }))
    .filter((x) => x.s > -Infinity)
    .sort((a, b) => b.s - a.s);
  return scored.length ? [{ group: title, items: scored.map((x) => x.c) }] : [];
}

/** flatten: the ranked groups as one list, for arrow-key navigation. */
export function flatten(r: Ranked[]): Command[] {
  return r.flatMap((g) => g.items);
}

/** remember puts an id at the front of the recent list (max 8). */
export function remember(recent: string[], id: string): string[] {
  return [id, ...recent.filter((r) => r !== id)].slice(0, 8);
}

export interface PaletteState {
  query: string;
  /** stack: the nested steps entered, each with the query that was typed
   *  before entering it. */
  stack: { cmd: Command; items: Command[]; query: string }[];
  active: number;
}

export const PALETTE_START: PaletteState = { query: "", stack: [], active: 0 };

export type PaletteEvent =
  | { type: "type"; query: string }
  | { type: "move"; delta: number; count: number }
  | { type: "set"; index: number }
  | { type: "enter"; cmd: Command; items: Command[] }
  | { type: "back" }
  | { type: "reset" };

/** paletteReducer: typing resets the highlight, entering a nested step clears
 *  the query, Backspace on an empty query goes back one step. */
export function paletteReducer(s: PaletteState, e: PaletteEvent): PaletteState {
  switch (e.type) {
    case "type":
      return { ...s, query: e.query, active: 0 };
    case "move":
      if (e.count === 0) {
        return s;
      }
      return { ...s, active: (((s.active + e.delta) % e.count) + e.count) % e.count };
    case "set":
      return { ...s, active: e.index };
    case "enter":
      return { query: "", stack: [...s.stack, { cmd: e.cmd, items: e.items, query: s.query }], active: 0 };
    case "back": {
      if (s.stack.length === 0) {
        return s;
      }
      const last = s.stack[s.stack.length - 1];
      return { query: last.query, stack: s.stack.slice(0, -1), active: 0 };
    }
    case "reset":
      return PALETTE_START;
  }
}

/** withAsk adds the "Ask AI" row for a query: first when the query reads
 *  as a question (a leading or trailing "?", or five words and more),
 *  last otherwise; no row for an empty query or a record prefix. */
export function withAsk(ranked: Ranked[], query: string, ask: ((text: string) => void) | null): Ranked[] {
  if (!ask) {
    return ranked;
  }
  const raw = query.trim();
  if (!raw || /^[>@#$]/.test(raw)) {
    return ranked;
  }
  const text = raw.replace(/^\?\s*/, "");
  if (!text) {
    return ranked;
  }
  const first = raw.startsWith("?") || raw.endsWith("?") || raw.split(/\s+/).length >= 5 || ranked.length === 0;
  const row: Ranked = { group: "Assistant", items: [{ id: "assistant:ask", label: `Ask AI: ${text}`, icon: "sparkle", shortcut: undefined, run: () => ask(text) }] };
  return first ? [row, ...ranked] : [...ranked, row];
}
