// The assistant's pure logic: the event stream, the chat built from it or
// from a stored conversation, the safe Markdown of answers, the user's
// preferences applied to the shell and the screens, and the formats of
// widget values. Every function here is pure and tested.

import type { AskEvent, Conversation, Dashboard, Prefs, Proposal, Space } from "./api";

// ---- server-sent events ----

export interface SSEEvent {
  event: string;
  data: unknown;
}

/** parseSSE splits a buffer into complete events and the unfinished rest. */
export function parseSSE(buf: string): { events: SSEEvent[]; rest: string } {
  const events: SSEEvent[] = [];
  const norm = buf.replace(/\r\n/g, "\n");
  const parts = norm.split("\n\n");
  const rest = parts.pop() ?? "";
  for (const part of parts) {
    let event = "message";
    const data: string[] = [];
    for (const line of part.split("\n")) {
      if (line.startsWith("event:")) {
        event = line.slice(6).trim();
      } else if (line.startsWith("data:")) {
        data.push(line.slice(5).replace(/^ /, ""));
      }
    }
    if (data.length === 0) {
      continue;
    }
    try {
      events.push({ event, data: JSON.parse(data.join("\n")) });
    } catch {
      // a broken event is skipped; the next ones still arrive
    }
  }
  return { events, rest };
}

// ---- the chat ----

export interface ToolStep {
  id: string;
  label: string;
  status: "running" | "done" | "failed";
}

export type ChatItem =
  | { kind: "user"; text: string }
  | { kind: "answer"; text: string; tools: ToolStep[]; proposals: Proposal[]; error?: string; streaming: boolean };

export interface Chat {
  conversation?: string;
  title?: string;
  items: ChatItem[];
}

export const EMPTY_CHAT: Chat = { items: [] };

/** startQuestion adds the user's question and an empty answer. */
export function startQuestion(c: Chat, text: string): Chat {
  return { ...c, items: [...c.items, { kind: "user", text }, { kind: "answer", text: "", tools: [], proposals: [], streaming: true }] };
}

function patchLast(c: Chat, f: (a: Extract<ChatItem, { kind: "answer" }>) => Extract<ChatItem, { kind: "answer" }>): Chat {
  const items = c.items.slice();
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.kind === "answer") {
      items[i] = f(it);
      return { ...c, items };
    }
  }
  return c;
}

/** onEvent folds one event of the stream into the chat. */
export function onEvent(c: Chat, e: AskEvent): Chat {
  switch (e.event) {
    case "conversation":
      return { ...c, conversation: e.data.id, title: c.title ?? e.data.title };
    case "text":
      return patchLast(c, (a) => ({ ...a, text: a.text + e.data.delta }));
    case "tool":
      return patchLast(c, (a) => {
        const i = a.tools.findIndex((t) => t.id === e.data.id);
        const step = { id: e.data.id, label: e.data.label, status: e.data.status };
        if (i < 0) {
          return { ...a, tools: [...a.tools, step] };
        }
        const tools = a.tools.slice();
        tools[i] = step;
        return { ...a, tools };
      });
    case "proposal":
      return patchLast(c, (a) => ({ ...a, proposals: [...a.proposals.filter((p) => p.id !== e.data.id), e.data] }));
    case "done":
      return patchLast(c, (a) => ({ ...a, streaming: false, text: a.text.trim() }));
    case "error":
      return patchLast(c, (a) => ({ ...a, streaming: false, error: e.data.detail }));
  }
  return c;
}

/** failLast ends the open answer with an error (the request failed). */
export function failLast(c: Chat, detail: string): Chat {
  return patchLast(c, (a) => (a.streaming ? { ...a, streaming: false, error: detail } : a));
}

/** setProposal replaces a proposal everywhere in the chat (after Apply). */
export function setProposal(c: Chat, p: Proposal): Chat {
  return {
    ...c,
    items: c.items.map((it) => (it.kind === "answer" && it.proposals.some((x) => x.id === p.id) ? { ...it, proposals: it.proposals.map((x) => (x.id === p.id ? p : x)) } : it)),
  };
}

const CONTEXT_NOTE = /^\(The user asked this on the screen /;

/** fromConversation rebuilds the chat of a stored conversation: each
 *  question with the text, the tools and the proposals of its answer. */
export function fromConversation(conv: Conversation): Chat {
  const items: ChatItem[] = [];
  const byId = new Map(conv.proposals.map((p) => [p.id, p]));
  let answer: Extract<ChatItem, { kind: "answer" }> | null = null;
  const flush = () => {
    if (answer) {
      answer.text = answer.text.trim();
      items.push(answer);
      answer = null;
    }
  };
  for (const t of conv.turns) {
    if (t.role === "user") {
      const q = t.blocks.filter((b) => b.type === "text" && !CONTEXT_NOTE.test(b.text ?? "")).map((b) => b.text ?? "");
      for (const b of t.blocks) {
        if (b.type === "tool_result" && answer) {
          const a: Extract<ChatItem, { kind: "answer" }> = answer;
          const step = a.tools.find((s) => s.id === b.id);
          if (step) {
            step.status = b.is_error ? "failed" : "done";
          }
          const m = /"proposal_id":"([0-9a-f]+)"/.exec(b.text ?? "");
          const p = m ? byId.get(m[1]) : undefined;
          if (p) {
            a.proposals.push(p);
          }
        }
      }
      if (q.length > 0) {
        flush();
        items.push({ kind: "user", text: q.join("\n") });
        answer = { kind: "answer", text: "", tools: [], proposals: [], streaming: false };
      }
      continue;
    }
    if (!answer) {
      answer = { kind: "answer", text: "", tools: [], proposals: [], streaming: false };
    }
    const a: Extract<ChatItem, { kind: "answer" }> = answer;
    for (const b of t.blocks) {
      if (b.type === "text") {
        a.text += (a.text ? "\n\n" : "") + (b.text ?? "");
      } else if (b.type === "tool_use") {
        a.tools.push({ id: b.id ?? "", label: toolLabel(b.name ?? ""), status: "running" });
      }
    }
  }
  flush();
  return { conversation: conv.id, title: conv.title, items };
}

/** toolLabel names a tool for a stored conversation (the live stream
 *  carries the product's own labels). */
export function toolLabel(name: string): string {
  if (name === "my_space") return "Reading your dashboards and settings";
  if (name === "preview_widget") return "Checking a widget";
  if (name.startsWith("propose_")) return "Preparing a proposal";
  return `Reading ${name.replace(/^[a-z]+_/, "").replace(/_/g, " ")}`;
}

// ---- Markdown of answers ----

export type Inline =
  | { t: "text"; text: string }
  | { t: "b"; parts: Inline[] }
  | { t: "i"; parts: Inline[] }
  | { t: "code"; text: string }
  | { t: "link"; text: string; href: string };

export type MdBlock =
  | { type: "p"; parts: Inline[] }
  | { type: "h"; parts: Inline[] }
  | { type: "ul" | "ol"; items: Inline[][] }
  | { type: "table"; head: Inline[][]; rows: Inline[][][]; align: ("left" | "right")[] }
  | { type: "code"; text: string };

const INLINE_RE = /(\*\*[^*\n]+\*\*|`[^`\n]+`|\[[^\]\n]+\]\([^)\s]+\)|\*[^*\s][^*\n]*\*)/g;

/** internalHref: a link inside the product (one leading slash, no scheme),
 *  or null; answers link only inside the product. */
export function internalHref(href: string): string | null {
  const h = href.trim();
  if (!h.startsWith("/") || h.startsWith("//") || /[\s\\<>"]/.test(h)) {
    return null;
  }
  return h;
}

/** inlines parses bold, italic, code and links; a link outside the
 *  product becomes its text. */
export function inlines(text: string): Inline[] {
  const out: Inline[] = [];
  let last = 0;
  for (const m of text.matchAll(INLINE_RE)) {
    const at = m.index ?? 0;
    if (at > last) out.push({ t: "text", text: text.slice(last, at) });
    const s = m[0];
    if (s.startsWith("**")) {
      out.push({ t: "b", parts: inlines(s.slice(2, -2)) });
    } else if (s.startsWith("`")) {
      out.push({ t: "code", text: s.slice(1, -1) });
    } else if (s.startsWith("[")) {
      const mid = s.indexOf("](");
      const label = s.slice(1, mid);
      const href = internalHref(s.slice(mid + 2, -1));
      out.push(href ? { t: "link", text: label, href } : { t: "text", text: label });
    } else {
      out.push({ t: "i", parts: inlines(s.slice(1, -1)) });
    }
    last = at + s.length;
  }
  if (last < text.length) out.push({ t: "text", text: text.slice(last) });
  return out;
}

function cells(line: string): string[] {
  return line.trim().replace(/^\|/, "").replace(/\|$/, "").split("|").map((c) => c.trim());
}

/** markdown parses the subset the assistant writes: paragraphs, headings,
 *  lists, tables and code blocks. */
export function markdown(text: string): MdBlock[] {
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  const out: MdBlock[] = [];
  let para: string[] = [];
  const endPara = () => {
    if (para.length) {
      out.push({ type: "p", parts: inlines(para.join(" ")) });
      para = [];
    }
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (line.trim().startsWith("```")) {
      endPara();
      const body: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith("```")) body.push(lines[i++]);
      out.push({ type: "code", text: body.join("\n") });
      continue;
    }
    if (!line.trim()) {
      endPara();
      continue;
    }
    const h = /^#{1,6}\s+(.*)$/.exec(line);
    if (h) {
      endPara();
      out.push({ type: "h", parts: inlines(h[1]) });
      continue;
    }
    if (line.trim().startsWith("|") && i + 1 < lines.length && /^\s*\|?\s*:?-{2,}/.test(lines[i + 1])) {
      endPara();
      const head = cells(line);
      const align = cells(lines[i + 1]).map((c) => (c.endsWith(":") ? "right" : "left") as "left" | "right");
      i += 2;
      const rows: Inline[][][] = [];
      while (i < lines.length && lines[i].trim().startsWith("|")) {
        rows.push(cells(lines[i]).map(inlines));
        i++;
      }
      i--;
      out.push({ type: "table", head: head.map(inlines), rows, align });
      continue;
    }
    const li = /^\s*(?:[-*•]|(\d+)[.)])\s+(.*)$/.exec(line);
    if (li) {
      endPara();
      const type = li[1] ? "ol" : "ul";
      const prev = out[out.length - 1];
      if (prev && prev.type === type) {
        prev.items.push(inlines(li[2]));
      } else {
        out.push({ type, items: [inlines(li[2])] });
      }
      continue;
    }
    para.push(line.trim());
  }
  endPara();
  return out;
}

// ---- preferences ----

export interface ShellSectionLike {
  id: string;
  label: string;
  href: string;
  bottom?: boolean;
  tabs: { id: string; label: string; href: string }[];
}

export const MY_BASE = "/my";

export function dashboardHref(id: string): string {
  return `${MY_BASE}/dashboards/${encodeURIComponent(id)}`;
}

/** personalSections applies the user's preferences to the sidebar: hidden
 *  sections go (never the active one), pinned ones come first in their
 *  order, and "My space" lists the pinned dashboards, all dashboards and
 *  My settings. */
export function personalSections<S extends ShellSectionLike>(sections: S[], prefs: Prefs, dashboards: Dashboard[], active: string | null, make: (s: ShellSectionLike) => S): S[] {
  const hidden = new Set(prefs.hidden);
  const kept = sections.filter((s) => s.bottom || !hidden.has(s.id) || s.id === active);
  const pins = prefs.pinned.filter((p) => !p.startsWith("dashboard:"));
  const pinned = pins.map((id) => kept.find((s) => s.id === id && !s.bottom)).filter((s): s is S => !!s);
  const rest = kept.filter((s) => !pinned.includes(s));
  const pinnedDash = prefs.pinned
    .filter((p) => p.startsWith("dashboard:"))
    .map((p) => dashboards.find((d) => `dashboard:${d.id}` === p))
    .filter((d): d is Dashboard => !!d);
  const my = make({
    id: "my",
    label: "My space",
    href: `${MY_BASE}/dashboards`,
    tabs: [
      ...pinnedDash.map((d) => ({ id: `dashboard:${d.id}`, label: d.name, href: dashboardHref(d.id) })),
      { id: "dashboards", label: "My dashboards", href: `${MY_BASE}/dashboards` },
      { id: "settings", label: "My settings", href: `${MY_BASE}/settings` },
    ],
  });
  const top = rest.filter((s) => !s.bottom);
  const bottom = rest.filter((s) => s.bottom);
  return [...pinned, ...top, my, ...bottom];
}

/** myRoute reads /my/… paths: the dashboards list, one dashboard or the
 *  settings; null for other paths. */
export function myRoute(path: string): { page: "dashboards" | "dashboard" | "settings"; id?: string } | null {
  const p = path.split("?")[0];
  if (p === `${MY_BASE}` || p === `${MY_BASE}/` || p === `${MY_BASE}/dashboards`) return { page: "dashboards" };
  if (p === `${MY_BASE}/settings`) return { page: "settings" };
  const m = /^\/my\/dashboards\/([^/]+)$/.exec(p);
  return m ? { page: "dashboard", id: decodeURIComponent(m[1]) } : null;
}

/** myTab: the "My space" tab of a /my path. */
export function myTab(path: string): string | null {
  const r = myRoute(path);
  if (!r) return null;
  return r.page === "dashboard" ? `dashboard:${r.id}` : r.page;
}

/** screenPrefs: one screen's defaults for the user. */
export function screenPrefs(space: Space | null, screen: string): { filters: Record<string, string>; columns: string[]; fieldOrder: string[] } {
  const s = space?.prefs.screens?.[screen];
  return { filters: s?.filters ?? {}, columns: s?.columns ?? [], fieldOrder: s?.field_order ?? [] };
}

/** landingTarget: where "/" sends the user on the first load, or null. */
export function landingTarget(prefs: Prefs, path: string, home = "/"): string | null {
  const land = prefs.landing?.trim();
  if (!land || path !== home || land === home || !internalHref(land)) return null;
  return land;
}

/** orderFields puts the user's fields first, in their order, keeping the
 *  rest after them in their own order. */
export function orderFields<T>(items: readonly T[], keyOf: (t: T) => string, order: readonly string[]): T[] {
  if (order.length === 0) return items.slice();
  const rank = new Map(order.map((k, i) => [k, i]));
  return items
    .map((it, i) => ({ it, i, r: rank.get(keyOf(it)) }))
    .sort((a, b) => (a.r ?? order.length + a.i) - (b.r ?? order.length + b.i))
    .map((x) => x.it);
}

// ---- values ----

/** formatValue writes a widget value in its format. */
export function formatValue(v: unknown, format?: string): string {
  if (v === null || v === undefined || v === "") return "—";
  const n = typeof v === "number" ? v : typeof v === "string" && /^-?\d+(\.\d+)?$/.test(v.trim()) ? Number(v) : NaN;
  if (format === "text" || (Number.isNaN(n) && typeof v !== "number")) {
    if (Array.isArray(v)) return v.map((x) => formatValue(x, "text")).join(", ");
    if (typeof v === "object") return JSON.stringify(v);
    if (typeof v === "boolean") return v ? "Yes" : "No";
    return String(v);
  }
  switch (format) {
    case "money":
      return Math.abs(n) >= 100000 ? n.toLocaleString("en-US", { maximumFractionDigits: 0 }) : n.toLocaleString("en-US", { minimumFractionDigits: 0, maximumFractionDigits: 2 });
    case "percent":
      return `${(Math.abs(n) <= 1 ? n * 100 : n).toLocaleString("en-US", { maximumFractionDigits: 1 })}%`;
    case "days":
      return `${Math.round(n)} d`;
    case "date":
      return String(v);
    default:
      return n.toLocaleString("en-US", { maximumFractionDigits: 2 });
  }
}

/** columnLabel: a field as a heading ("amount_report" → "Amount report"). */
export function columnLabel(field: string, label?: string): string {
  if (label) return label;
  const last = field.split(".").pop() ?? field;
  const s = last.replace(/_/g, " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/** moveItem moves an id one place up or down in a list. */
export function moveItem(ids: string[], id: string, delta: -1 | 1): string[] {
  const i = ids.indexOf(id);
  const j = i + delta;
  if (i < 0 || j < 0 || j >= ids.length) return ids;
  const out = ids.slice();
  [out[i], out[j]] = [out[j], out[i]];
  return out;
}

/** pendingCount: the proposals still waiting in a chat. */
export function pendingCount(c: Chat): number {
  return c.items.reduce((n, it) => n + (it.kind === "answer" ? it.proposals.filter((p) => p.status === "pending").length : 0), 0);
}
