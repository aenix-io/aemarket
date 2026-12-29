// The lead map's pure helpers: the filters, the layout of the flow (a Sankey
// of channel → cohort → highest level), the weeks of the timeline and the
// shade of a heat cell. The component (LeadMap.tsx) only draws them.

import type { LeadCell, LeadGroup, LeadLink, LeadMap, LeadQuery } from "./api";

export type LeadFilterKey = "channels" | "cohorts" | "regions" | "kinds" | "pipelines" | "statuses" | "levels";

export type GroupMode = "channels" | "cohorts" | "months" | "regions" | "kinds";

export const GROUP_LABEL: Record<GroupMode, string> = {
  channels: "Channels",
  cohorts: "Cohorts",
  months: "Months",
  regions: "Regions",
  kinds: "Kinds of event",
};

export const KIND_LABEL: Record<string, string> = { conference: "Conference", workshop: "Workshop", none: "No event" };

export const REASON_LABEL: Record<string, string> = {
  person_tag: "a person's tag",
  deal_label: "a deal label",
  form: "the form",
  utm: "the UTM campaign",
  note: "a note",
  title: "the title",
};

export const STATUS_LABEL: Record<string, string> = { lead: "Lead", open: "Open", won: "Won", lost: "Lost" };

const PALETTE = ["var(--opt-blue)", "var(--opt-teal)", "var(--opt-orange)", "var(--opt-purple)", "var(--opt-green)", "var(--opt-red)", "var(--opt-yellow)"];

/** channelColour: a channel's colour by its place in the plan; the channel
 *  of unmarked deals is grey. */
export function channelColour(map: Pick<LeadMap, "channels">, id: string): string {
  const ch = map.channels.find((c) => c.id === id);
  if (!ch || ch.fallback) {
    return "var(--opt-gray)";
  }
  const i = map.channels.filter((c) => !c.fallback).findIndex((c) => c.id === id);
  return PALETTE[i % PALETTE.length];
}

/** groupsOf: the groups of a mode. */
export function groupsOf(map: LeadMap, mode: GroupMode): LeadGroup[] {
  switch (mode) {
    case "cohorts":
      return map.by_cohort;
    case "months":
      return map.by_month;
    case "regions":
      return map.by_region;
    case "kinds":
      return map.by_kind;
  }
  return map.by_channel;
}

/** groupTitle: a group's title as the map shows it. */
export function groupTitle(g: LeadGroup, mode: GroupMode, month: (m: string) => string): string {
  if (g.id === "none") {
    return mode === "cohorts" ? "In no cohort" : mode === "months" ? "No date" : "No event";
  }
  if (mode === "months") {
    return month(g.id);
  }
  if (mode === "kinds") {
    return KIND_LABEL[g.id] ?? g.id;
  }
  return g.title || g.id;
}

/** withFilter: the query with one filter set to a value, or cleared. */
export function withFilter(q: LeadQuery, key: LeadFilterKey, value: string | number | null): LeadQuery {
  const next = { ...q };
  if (value === null || value === "") {
    delete next[key];
    return next;
  }
  if (key === "levels") {
    next.levels = [Number(value)];
  } else {
    next[key] = [String(value)];
  }
  return next;
}

/** activeFilters counts the filters set besides the unit. */
export function activeFilters(q: LeadQuery): number {
  let n = q.from || q.to ? 1 : 0;
  for (const k of ["channels", "cohorts", "regions", "kinds", "pipelines", "statuses", "levels"] as const) {
    n += (q[k]?.length ?? 0) > 0 ? 1 : 0;
  }
  return n;
}

/** groupFilter: the filter a group's row sets. */
export function groupFilter(q: LeadQuery, mode: GroupMode, id: string): LeadQuery {
  switch (mode) {
    case "channels":
      return withFilter(q, "channels", id);
    case "cohorts":
      return withFilter(q, "cohorts", id);
    case "regions":
      return withFilter(q, "regions", id);
    case "kinds":
      return withFilter(q, "kinds", id);
  }
  if (id === "none" || !/^\d{4}-\d{2}$/.test(id)) {
    return q;
  }
  const [y, m] = id.split("-").map(Number);
  const last = new Date(Date.UTC(y, m, 0)).getUTCDate();
  return { ...q, from: `${id}-01`, to: `${id}-${String(last).padStart(2, "0")}` };
}

/** cellIds: the deal ids of a cell, and its companies' deals among the rows
 *  for a cell that counts companies. */
export function cellIds(map: LeadMap, c: LeadCell): { ids: string[]; companyIds?: string[] } {
  if (c.company_ids && c.company_ids.length > 0) {
    const set = new Set(c.company_ids);
    return { ids: (map.rows ?? []).filter((r) => r.company_id && set.has(r.company_id)).map((r) => r.id), companyIds: c.company_ids };
  }
  return { ids: c.deal_ids ?? [] };
}

/** heat: the shade of a heat cell, 0 to 1, by its share of the largest. */
export function heat(count: number, max: number): number {
  if (count <= 0 || max <= 0) {
    return 0;
  }
  return 0.12 + 0.88 * (count / max);
}

// ---- the flow ----

export interface FlowNode {
  key: string;
  kind: "channel" | "cohort" | "level";
  id: string;
  title: string;
  /** value is the node's size, its larger side's bands; count the deals or
   *  companies it holds, each once (a deal in two cohorts makes two bands). */
  value: number;
  count: number;
  col: number;
  x: number;
  y: number;
  h: number;
}

export interface FlowBand {
  link: LeadLink;
  from: FlowNode;
  to: FlowNode;
  y0: number;
  y1: number;
  w: number;
  path: string;
}

export interface FlowLayout {
  width: number;
  height: number;
  nodeWidth: number;
  nodes: FlowNode[];
  bands: FlowBand[];
}

/** flowLayout lays out the flow: three columns of nodes, each as tall as
 *  its larger side, and the bands between them as tall as their count. */
export function flowLayout(map: LeadMap, width = 960, height = 400): FlowLayout {
  const nodeWidth = 12;
  const gap = 10;
  const top = 8;
  const keyOf = (kind: string, id: string) => `${kind}:${id}`;
  const into = new Map<string, number>();
  const outOf = new Map<string, number>();
  for (const l of map.flow) {
    const a = keyOf(l.from_kind, l.from);
    const b = keyOf(l.to_kind, l.to);
    outOf.set(a, (outOf.get(a) ?? 0) + l.count);
    into.set(b, (into.get(b) ?? 0) + l.count);
  }
  const cohortTitle = (id: string) => (id === "none" ? "In no cohort" : (map.cohorts.find((c) => c.id === id)?.title ?? id));
  const cols: { kind: FlowNode["kind"]; id: string; title: string }[][] = [
    map.channels.map((c) => ({ kind: "channel" as const, id: c.id, title: c.title })),
    [...map.cohorts.map((c) => ({ kind: "cohort" as const, id: c.id, title: c.title })), { kind: "cohort" as const, id: "none", title: cohortTitle("none") }],
    map.levels.map((l) => ({ kind: "level" as const, id: String(l.level), title: l.title })),
  ];
  const xs = [0, (width - nodeWidth) / 2, width - nodeWidth];
  const sized = cols.map((col) =>
    col
      .map((n) => ({ ...n, value: Math.max(into.get(keyOf(n.kind, n.id)) ?? 0, outOf.get(keyOf(n.kind, n.id)) ?? 0) }))
      .filter((n) => n.value > 0),
  );
  const maxTotal = Math.max(1, ...sized.map((col) => col.reduce((s, n) => s + n.value, 0)));
  const maxCount = Math.max(1, ...sized.map((col) => col.length));
  const scale = Math.max(0.0001, (height - top * 2 - gap * (maxCount - 1)) / maxTotal);
  const nodes: FlowNode[] = [];
  sized.forEach((col, ci) => {
    let y = top;
    for (const n of col) {
      const h = Math.max(2, n.value * scale);
      nodes.push({ key: keyOf(n.kind, n.id), kind: n.kind, id: n.id, title: n.title, value: n.value, count: n.value, col: ci, x: xs[ci], y, h });
      y += h + gap;
    }
  });
  const counts = new Map<string, number>([
    ...map.by_channel.map((g) => [keyOf("channel", g.id), g.reach[0]?.count ?? 0] as const),
    ...map.by_cohort.map((g) => [keyOf("cohort", g.id), g.reach[0]?.count ?? 0] as const),
    ...(map.at_level ?? []).map((c, i) => [keyOf("level", String(i)), c.count] as const),
  ]);
  for (const n of nodes) {
    n.count = counts.get(n.key) ?? n.value;
  }
  const byKey = new Map(nodes.map((n) => [n.key, n]));
  const outAt = new Map<string, number>();
  const inAt = new Map<string, number>();
  const order = (n: FlowNode | undefined) => (n ? nodes.indexOf(n) : 0);
  const links = [...map.flow].sort(
    (a, b) => order(byKey.get(keyOf(a.from_kind, a.from))) - order(byKey.get(keyOf(b.from_kind, b.from))) || order(byKey.get(keyOf(a.to_kind, a.to))) - order(byKey.get(keyOf(b.to_kind, b.to))),
  );
  const bands: FlowBand[] = [];
  for (const link of links) {
    const from = byKey.get(keyOf(link.from_kind, link.from));
    const to = byKey.get(keyOf(link.to_kind, link.to));
    if (!from || !to || link.count === 0) {
      continue;
    }
    const w = Math.max(1, link.count * scale);
    const o = outAt.get(from.key) ?? 0;
    const i = inAt.get(to.key) ?? 0;
    outAt.set(from.key, o + w);
    inAt.set(to.key, i + w);
    const y0 = from.y + o + w / 2;
    const y1 = to.y + i + w / 2;
    const x0 = from.x + nodeWidth;
    const x1 = to.x;
    const xm = (x0 + x1) / 2;
    bands.push({ link, from, to, y0, y1, w, path: `M${x0},${y0} C${xm},${y0} ${xm},${y1} ${x1},${y1}` });
  }
  return { width, height, nodeWidth, nodes, bands };
}

// ---- the timeline ----

export interface WeekBar {
  week: string;
  x: number;
  parts: { channel: string; y: number; h: number; cell: LeadCell }[];
  total: number;
}

export interface Span {
  id: string;
  title: string;
  x0: number;
  x1: number;
  row: number;
}

export interface TimelineLayout {
  width: number;
  height: number;
  barWidth: number;
  bars: WeekBar[];
  spans: Span[];
  months: { month: string; x: number }[];
  max: number;
  plotTop: number;
  plotBottom: number;
}

const DAY = 86400000;

function dayMs(iso: string): number {
  return Date.parse(`${iso.slice(0, 10)}T00:00:00Z`);
}

/** timelineLayout: weeks along the axis from the earliest deal (or event)
 *  to the latest, bars of the deals created each week stacked by channel,
 *  and the events as spans in rows that do not overlap. */
export function timelineLayout(map: LeadMap, width = 960, rowHeight = 16): TimelineLayout {
  const days = [map.first, map.last, ...map.cohorts.flatMap((c) => [c.starts, c.ends]), ...map.weeks.map((w) => w.week)].filter((d): d is string => !!d).map(dayMs);
  const start = days.length > 0 ? Math.min(...days) : Date.now();
  const end = days.length > 0 ? Math.max(...days) + 7 * DAY : start + 7 * DAY;
  const span = Math.max(DAY, end - start);
  const xOf = (ms: number) => ((ms - start) / span) * width;
  const spans: Span[] = [];
  const rowsEnd: number[] = [];
  for (const c of [...map.cohorts].sort((a, b) => a.starts.localeCompare(b.starts))) {
    const x0 = xOf(dayMs(c.starts));
    const x1 = Math.max(x0 + 3, xOf(dayMs(c.ends) + DAY));
    const labelEnd = x0 + 6.6 * c.title.length + 10;
    let row = rowsEnd.findIndex((e) => e < x0);
    if (row < 0) {
      row = rowsEnd.length;
      rowsEnd.push(0);
    }
    rowsEnd[row] = Math.max(x1, labelEnd);
    spans.push({ id: c.id, title: c.title, x0, x1, row });
  }
  const plotTop = rowsEnd.length * rowHeight + 8;
  const plotHeight = 160;
  const plotBottom = plotTop + plotHeight;
  const max = Math.max(1, ...map.weeks.map((w) => Object.values(w.channels).reduce((s, c) => s + c.count, 0)));
  const barWidth = Math.max(2, (7 * DAY * width) / span - 2);
  const bars: WeekBar[] = map.weeks.map((w) => {
    let y = plotBottom;
    const parts: WeekBar["parts"] = [];
    let total = 0;
    for (const ch of map.channels.map((c) => c.id)) {
      const cell = w.channels[ch];
      if (!cell || cell.count === 0) {
        continue;
      }
      const h = (cell.count / max) * plotHeight;
      y -= h;
      total += cell.count;
      parts.push({ channel: ch, y, h, cell });
    }
    return { week: w.week, x: xOf(dayMs(w.week)), parts, total };
  });
  const months: { month: string; x: number }[] = [];
  const d = new Date(start);
  for (let t = Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + (d.getUTCDate() > 1 ? 1 : 0), 1); t <= end; ) {
    const m = new Date(t);
    months.push({ month: `${m.getUTCFullYear()}-${String(m.getUTCMonth() + 1).padStart(2, "0")}`, x: xOf(t) });
    t = Date.UTC(m.getUTCFullYear(), m.getUTCMonth() + 1, 1);
  }
  return { width, height: plotBottom + 22, barWidth, bars, spans, months, max, plotTop, plotBottom };
}
