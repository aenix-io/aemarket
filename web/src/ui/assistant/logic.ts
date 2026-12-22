// The assistant's pure logic: the user's preferences applied to the shell
// and the screens, the /my routes, the formats of widget values and the
// commands that connect a Claude to the product. Every function here is
// pure and tested.

import type { Dashboard, Prefs, Space } from "./api";

/** internalHref: a link inside the product (one leading slash, no scheme),
 *  or null. */
export function internalHref(href: string): string | null {
  const h = href.trim();
  if (!h.startsWith("/") || h.startsWith("//") || /[\s\\<>"]/.test(h)) {
    return null;
  }
  return h;
}

// ---- connecting a Claude ----

/** mcpURL: the product's MCP endpoint, the server's when it knows its
 *  public address, else this page's origin. */
export function mcpURL(fromServer: string | undefined, origin: string): string {
  return fromServer && /^https?:\/\//.test(fromServer) ? fromServer : `${origin.replace(/\/+$/, "")}/mcp`;
}

/** connectorName: a short lowercase name for the connector (aemarket,
 *  aefin), safe in a shell command. */
export function connectorName(product: string): string {
  return product.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "") || "product";
}

/** claudeCodeCommand: the Claude Code command that adds the product. */
export function claudeCodeCommand(product: string, url: string): string {
  return `claude mcp add --transport http ${connectorName(product)} ${url}`;
}

// ---- proposals ----

/** proposalIcon: the icon of a proposal's kind. */
export function proposalIcon(kind: string): "chart" | "bell" | "task" | "settings" | "trash" {
  if (kind === "dashboard") return "chart";
  if (kind === "rule") return "bell";
  if (kind === "delete_dashboard" || kind === "delete_rule") return "trash";
  if (kind.startsWith("action:")) return "task";
  return "settings";
}

/** badgeCount: what the Assistant button counts: proposals waiting for the
 *  user and unread alerts. */
export function badgeCount(pending: number, unread: number): number {
  return Math.max(0, pending) + Math.max(0, unread);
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
 *  order, and "My space" lists the pinned dashboards, all dashboards, My
 *  settings and the page that connects a Claude. */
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
      { id: "claude", label: "Connect your Claude", href: `${MY_BASE}/claude` },
    ],
  });
  const top = rest.filter((s) => !s.bottom);
  const bottom = rest.filter((s) => s.bottom);
  return [...pinned, ...top, my, ...bottom];
}

/** myRoute reads /my/… paths: the dashboards list, one dashboard, the
 *  settings or the page that connects a Claude; null for other paths. */
export function myRoute(path: string): { page: "dashboards" | "dashboard" | "settings" | "claude"; id?: string } | null {
  const p = path.split("?")[0];
  if (p === `${MY_BASE}` || p === `${MY_BASE}/` || p === `${MY_BASE}/dashboards`) return { page: "dashboards" };
  if (p === `${MY_BASE}/settings`) return { page: "settings" };
  if (p === `${MY_BASE}/claude`) return { page: "claude" };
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
