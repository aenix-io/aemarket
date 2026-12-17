// The record table's model (crm-ux.md 4, 15.1, 15.3): columns, filters with
// operators per field type, multi-column sorting, saved views with a dirty
// check, the URL form of filters and sorts, footer aggregates, the virtual
// row window, row selection, the cell cursor and TSV copy and paste. Pure.

import { addDays, daysBetween, toDate, toISO } from "./dates";
import { compareValues, displayText, isEmpty, parseInput, type FieldEnv } from "./fields";
import type { FieldType, FieldValue, Money, Option } from "./types";
import { fold } from "./fold";

export interface Column {
  key: string;
  label: string;
  type: FieldType;
  options?: Option[];
  width?: number;
  /** readOnly: a derived value; the hint says where it comes from. */
  readOnly?: boolean;
  readOnlyHint?: string;
  help?: string;
}

export interface Row {
  id: string;
  values: Record<string, FieldValue>;
}

export type Op =
  | "contains"
  | "not_contains"
  | "is"
  | "is_not"
  | "eq"
  | "neq"
  | "gt"
  | "gte"
  | "lt"
  | "lte"
  | "between"
  | "before"
  | "after"
  | "today"
  | "this_week"
  | "last_30"
  | "next_month"
  | "overdue"
  | "any_of"
  | "none_of"
  | "checked"
  | "unchecked"
  | "empty"
  | "not_empty";

export const OP_LABEL: Record<Op, string> = {
  contains: "contains",
  not_contains: "does not contain",
  is: "is",
  is_not: "is not",
  eq: "=",
  neq: "≠",
  gt: ">",
  gte: "≥",
  lt: "<",
  lte: "≤",
  between: "between",
  before: "before",
  after: "after",
  today: "is today",
  this_week: "is this week",
  last_30: "in the last 30 days",
  next_month: "is next month",
  overdue: "is overdue",
  any_of: "is any of",
  none_of: "is none of",
  checked: "is checked",
  unchecked: "is not checked",
  empty: "is empty",
  not_empty: "is not empty",
};

/** OPS: the operators of each field type, the default (preselected) first. */
export function opsFor(type: FieldType): Op[] {
  switch (type) {
    case "text":
    case "textarea":
    case "url":
    case "email":
    case "phone":
      return ["contains", "not_contains", "is", "is_not", "empty", "not_empty"];
    case "number":
    case "money":
    case "percent":
      return ["eq", "neq", "gt", "gte", "lt", "lte", "between", "empty", "not_empty"];
    case "date":
      return ["between", "is", "before", "after", "today", "this_week", "last_30", "next_month", "overdue", "empty", "not_empty"];
    case "select":
    case "multiselect":
      return ["any_of", "none_of", "empty", "not_empty"];
    case "company":
    case "person":
      return ["any_of", "none_of", "empty", "not_empty"];
    case "checkbox":
      return ["checked", "unchecked"];
  }
}

/** opNeedsValue: operators that take no value (today, empty, checked…). */
export function opArity(op: Op): 0 | 1 | 2 | "list" {
  if (["today", "this_week", "last_30", "next_month", "overdue", "checked", "unchecked", "empty", "not_empty"].includes(op)) {
    return 0;
  }
  if (op === "between") {
    return 2;
  }
  if (op === "any_of" || op === "none_of") {
    return "list";
  }
  return 1;
}

export interface Filter {
  field: string;
  op: Op;
  /** values: one, two (between) or a list (any of); strings as typed. */
  values: string[];
}

export interface Sort {
  field: string;
  dir: "asc" | "desc";
}

function num(v: FieldValue): number | null {
  if (v === null || v === undefined || v === "") {
    return null;
  }
  if (typeof v === "object" && !Array.isArray(v)) {
    return (v as Money).amount;
  }
  const n = Number(v);
  return Number.isFinite(n) ? n : null;
}

function weekStart(iso: string): string {
  return addDays(iso, -((toDate(iso).getUTCDay() + 6) % 7));
}

/** matchFilter: whether one row value passes one filter. */
export function matchFilter(col: Column, f: Filter, v: FieldValue, env: FieldEnv): boolean {
  const empty = isEmpty(v);
  switch (f.op) {
    case "empty":
      return empty;
    case "not_empty":
      return !empty;
    case "checked":
      return !!v;
    case "unchecked":
      return !v;
  }
  if (empty) {
    return f.op === "not_contains" || f.op === "is_not" || f.op === "none_of" || f.op === "neq";
  }
  const text = fold(displayText(col, v, env));
  const q = fold(f.values[0] ?? "");
  switch (f.op) {
    case "contains":
      return text.includes(q);
    case "not_contains":
      return !text.includes(q);
    case "is":
      if (col.type === "date") {
        return String(v) === f.values[0];
      }
      return text === q;
    case "is_not":
      return text !== q;
    case "any_of":
    case "none_of": {
      const have = Array.isArray(v) ? v : [String(v)];
      const hit = have.some((x) => f.values.includes(x));
      return f.op === "any_of" ? hit : !hit;
    }
  }
  if (col.type === "date") {
    const d = String(v);
    switch (f.op) {
      case "before":
        return d < f.values[0];
      case "after":
        return d > f.values[0];
      case "between":
        return (!f.values[0] || d >= f.values[0]) && (!f.values[1] || d <= f.values[1]);
      case "today":
        return d === env.today;
      case "this_week": {
        const s = weekStart(env.today);
        return d >= s && d <= addDays(s, 6);
      }
      case "last_30":
        return daysBetween(d, env.today) >= 0 && daysBetween(d, env.today) <= 30;
      case "next_month": {
        const t = toDate(env.today);
        const first = toISO(new Date(Date.UTC(t.getUTCFullYear(), t.getUTCMonth() + 1, 1)));
        const last = toISO(new Date(Date.UTC(t.getUTCFullYear(), t.getUTCMonth() + 2, 0)));
        return d >= first && d <= last;
      }
      case "overdue":
        return d < env.today;
    }
    return true;
  }
  const n = num(v);
  const a = Number(f.values[0]);
  const b = Number(f.values[1]);
  if (n === null) {
    return false;
  }
  switch (f.op) {
    case "eq":
      return n === a;
    case "neq":
      return n !== a;
    case "gt":
      return n > a;
    case "gte":
      return n >= a;
    case "lt":
      return n < a;
    case "lte":
      return n <= a;
    case "between":
      return (f.values[0] === "" || n >= a) && (f.values[1] === "" || f.values[1] === undefined || n <= b);
  }
  return true;
}

export { fold };

// The folded text of every row, kept per column set and environment: a
// search over 25 000 rows then compares strings instead of formatting
// every cell again on each key press.
const searchKeys = new WeakMap<readonly Column[], WeakMap<FieldEnv, WeakMap<Row, string>>>();

/** searchKey: the folded text of a row's cells, the one the search reads. */
export function searchKey(row: Row, columns: readonly Column[], env: FieldEnv): string {
  let byEnv = searchKeys.get(columns);
  if (!byEnv) {
    byEnv = new WeakMap();
    searchKeys.set(columns, byEnv);
  }
  let byRow = byEnv.get(env);
  if (!byRow) {
    byRow = new WeakMap();
    byEnv.set(env, byRow);
  }
  let key = byRow.get(row);
  if (key === undefined) {
    key = fold(columns.map((c) => displayText(c, row.values[c.key], env)).join("\u0001"));
    byRow.set(row, key);
  }
  return key;
}

/** warmSearchKeys: computes the search text of the rows in small slices
 *  while the page is idle, so the first key press in the search does not
 *  format 25 000 rows at once. Returns a function that stops it. */
export function warmSearchKeys(rows: readonly Row[], columns: readonly Column[], env: FieldEnv, slice = 1000): () => void {
  let i = 0;
  let stopped = false;
  let handle: ReturnType<typeof setTimeout> | null = null;
  const step = () => {
    if (stopped) {
      return;
    }
    const end = Math.min(rows.length, i + slice);
    for (; i < end; i++) {
      searchKey(rows[i], columns, env);
    }
    if (i < rows.length) {
      handle = setTimeout(step, 0);
    }
  };
  handle = setTimeout(step, 0);
  return () => {
    stopped = true;
    if (handle !== null) {
      clearTimeout(handle);
    }
  };
}

/** filterRows: every filter must pass (AND), plus the free-text search over
 *  every text-like column; the order of the rows is kept. */
export function filterRows(rows: Row[], columns: Column[], filters: Filter[], search: string, env: FieldEnv): Row[] {
  const byKey = new Map(columns.map((c) => [c.key, c]));
  const active = filters.filter((f) => byKey.has(f.field) && (opArity(f.op) === 0 || f.values.some((v) => v !== "")));
  const q = fold(search.trim());
  if (active.length === 0 && !q) {
    return rows;
  }
  return rows.filter((r) => {
    for (const f of active) {
      const col = byKey.get(f.field) as Column;
      if (!matchFilter(col, f, r.values[f.field], env)) {
        return false;
      }
    }
    if (q) {
      return searchKey(r, columns, env).includes(q);
    }
    return true;
  });
}

/** sortRows: stable, by each sort in turn; empty values last either way. */
export function sortRows(rows: Row[], columns: Column[], sorts: Sort[], env: FieldEnv): Row[] {
  const byKey = new Map(columns.map((c) => [c.key, c]));
  const usable = sorts.filter((s) => byKey.has(s.field));
  if (usable.length === 0) {
    return rows;
  }
  return rows
    .map((r, i) => ({ r, i }))
    .sort((x, y) => {
      for (const s of usable) {
        const col = byKey.get(s.field) as Column;
        const a = x.r.values[s.field];
        const b = y.r.values[s.field];
        const ea = isEmpty(a) && col.type !== "checkbox";
        const eb = isEmpty(b) && col.type !== "checkbox";
        if (ea !== eb) {
          return ea ? 1 : -1;
        }
        if (ea && eb) {
          continue;
        }
        const c = compareValues(col, a, b, env);
        if (c !== 0) {
          return s.dir === "asc" ? c : -c;
        }
      }
      return x.i - y.i;
    })
    .map((x) => x.r);
}

/** clickSort: a header click sorts ascending, then descending, then clears;
 *  with Shift it adds or cycles a secondary sort and keeps the others. */
export function clickSort(sorts: Sort[], field: string, additive: boolean): Sort[] {
  const cur = sorts.find((s) => s.field === field);
  const next: Sort | null = !cur ? { field, dir: "asc" } : cur.dir === "asc" ? { field, dir: "desc" } : null;
  if (!additive) {
    return next ? [next] : [];
  }
  if (!cur) {
    return [...sorts, next as Sort];
  }
  return next ? sorts.map((s) => (s.field === field ? next : s)) : sorts.filter((s) => s.field !== field);
}

export type Aggregate = "none" | "count" | "empty" | "sum" | "avg" | "median" | "min" | "max";

export const AGG_LABEL: Record<Aggregate, string> = { none: "None", count: "Count", empty: "Count empty", sum: "Sum", avg: "Average", median: "Median", min: "Min", max: "Max" };

export function aggregatesFor(type: FieldType): Aggregate[] {
  return ["number", "money", "percent"].includes(type) ? ["none", "count", "empty", "sum", "avg", "median", "min", "max"] : ["none", "count", "empty"];
}

/** aggregate computes a footer value; null when there is nothing to show. */
export function aggregate(rows: Row[], col: Column, agg: Aggregate): number | null {
  if (agg === "none") {
    return null;
  }
  const vals = rows.map((r) => r.values[col.key]);
  if (agg === "count") {
    return vals.filter((v) => !isEmpty(v)).length;
  }
  if (agg === "empty") {
    return vals.filter((v) => isEmpty(v)).length;
  }
  const nums = vals.map(num).filter((n): n is number => n !== null);
  if (nums.length === 0) {
    return null;
  }
  switch (agg) {
    case "sum":
      return nums.reduce((a, b) => a + b, 0);
    case "avg":
      return nums.reduce((a, b) => a + b, 0) / nums.length;
    case "median": {
      const s = nums.slice().sort((a, b) => a - b);
      const m = Math.floor(s.length / 2);
      return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2;
    }
    case "min":
      return Math.min(...nums);
    case "max":
      return Math.max(...nums);
  }
}

export interface ViewColumn {
  key: string;
  width: number;
}

export interface SavedView {
  id: string;
  name: string;
  /** shared: everyone sees it; personal views show a lock. */
  shared: boolean;
  columns: ViewColumn[];
  filters: Filter[];
  sorts: Sort[];
  aggregates?: Record<string, Aggregate>;
  isDefault?: boolean;
  /** layout: a board view draws the filtered rows as a board (5.5). */
  layout?: "table" | "board";
}

/** viewState: the parts of a view that its working copy can change. */
export type ViewState = Pick<SavedView, "columns" | "filters" | "sorts" | "aggregates">;

export function stateOf(v: SavedView): ViewState {
  return { columns: v.columns, filters: v.filters, sorts: v.sorts, aggregates: v.aggregates ?? {} };
}

/** isDirty: whether the working copy differs from the saved view (the tab's
 *  dot; edits are never saved behind the user's back). */
export function isDirty(saved: SavedView, work: ViewState): boolean {
  const norm = (s: ViewState) => JSON.stringify({ c: s.columns, f: s.filters, s: s.sorts, a: Object.entries(s.aggregates ?? {}).filter(([, v]) => v !== "none").sort() });
  return norm(stateOf(saved)) !== norm(work);
}

/** serializeFilters: "stage:any_of:demo,proposal;amount:gt:1000". */
export function serializeFilters(filters: Filter[]): string {
  return filters.map((f) => [f.field, f.op, f.values.map(encodeURIComponent).join(",")].join(":")).join(";");
}

/** parseFilters reads serializeFilters; unknown operators are dropped, so an
 *  old link degrades instead of failing. */
export function parseFilters(s: string): Filter[] {
  if (!s) {
    return [];
  }
  const ops = new Set(Object.keys(OP_LABEL));
  return s
    .split(";")
    .map((part) => {
      const [field, op, vals = ""] = part.split(":");
      return { field, op: op as Op, values: vals === "" ? [] : vals.split(",").map(decodeURIComponent) };
    })
    .filter((f) => f.field && ops.has(f.op));
}

export function serializeSorts(sorts: Sort[]): string {
  return sorts.map((s) => `${s.field}:${s.dir}`).join(",");
}

export function parseSorts(s: string): Sort[] {
  if (!s) {
    return [];
  }
  return s
    .split(",")
    .map((p) => {
      const [field, dir] = p.split(":");
      return { field, dir: dir === "desc" ? ("desc" as const) : ("asc" as const) };
    })
    .filter((x) => x.field);
}

export const OVERSCAN = 10;

/** visibleRange: the rows to render for a scroll position (crm-ux.md 15.3):
 *  floor(scrollTop / h) − 10 to that + viewport / h + 10. */
export function visibleRange(scrollTop: number, viewport: number, rowH: number, count: number, overscan = OVERSCAN): { start: number; end: number } {
  const first = Math.floor(scrollTop / rowH);
  const start = Math.max(0, first - overscan);
  const end = Math.min(count, first + Math.ceil(viewport / rowH) + overscan);
  return { start, end };
}

/** scrollToRow: the scrollTop that brings a row fully into view, or the
 *  current one when it already is. */
export function scrollToRow(scrollTop: number, viewport: number, rowH: number, index: number, header = 0): number {
  const top = index * rowH;
  if (top < scrollTop) {
    return top;
  }
  if (top + rowH > scrollTop + viewport - header) {
    return top + rowH - viewport + header;
  }
  return scrollTop;
}

export interface GridState {
  /** cursor: the focused cell (row index in the shown rows, column index). */
  row: number;
  col: number;
  selected: string[];
  anchor: number | null;
}

export const GRID_START: GridState = { row: 0, col: 0, selected: [], anchor: null };

export type GridAction =
  | { type: "move"; dr: number; dc: number; rows: number; cols: number }
  | { type: "focus"; row: number; col: number }
  | { type: "toggle"; id: string; index: number }
  | { type: "extend"; ids: string[]; to: number }
  | { type: "all"; ids: string[] }
  | { type: "clear" }
  | { type: "set"; ids: string[] };

/** gridReducer: the cell cursor and the row selection. extend selects from
 *  the anchor (the last toggled row) to the target row, like Shift-click. */
export function gridReducer(s: GridState, a: GridAction): GridState {
  switch (a.type) {
    case "move":
      return {
        ...s,
        row: Math.max(0, Math.min(a.rows - 1, s.row + a.dr)),
        col: Math.max(0, Math.min(a.cols - 1, s.col + a.dc)),
      };
    case "focus":
      return { ...s, row: a.row, col: a.col };
    case "toggle":
      return { ...s, selected: s.selected.includes(a.id) ? s.selected.filter((x) => x !== a.id) : [...s.selected, a.id], anchor: a.index };
    case "extend": {
      const from = s.anchor ?? s.row;
      const [lo, hi] = from <= a.to ? [from, a.to] : [a.to, from];
      const range = a.ids.slice(lo, hi + 1);
      return { ...s, selected: [...new Set([...s.selected, ...range])], row: a.to, anchor: s.anchor ?? from };
    }
    case "all":
      return { ...s, selected: a.ids.slice() };
    case "clear":
      return { ...s, selected: [], anchor: null };
    case "set":
      return { ...s, selected: a.ids.slice() };
  }
}

/** toTSV: rows of the given columns as tab-separated text (⌘C). */
export function toTSV(rows: Row[], columns: Column[], env: FieldEnv): string {
  return rows.map((r) => columns.map((c) => displayText(c, r.values[c.key], env).replace(/[\t\n]/g, " ")).join("\t")).join("\n");
}

/** csvRows: rows of the given columns as cells for crm/csv.ts, the header
 *  first. Numbers stay numbers, not formatted text: a money column becomes
 *  its amount and a column of its currency; dates stay ISO days, which
 *  every spreadsheet reads as dates. */
export function csvRows(rows: Row[], columns: Column[], env: FieldEnv): (string | number | null)[][] {
  const head: string[] = [];
  for (const c of columns) {
    head.push(c.label);
    if (c.type === "money") {
      head.push(`${c.label}, currency`);
    }
  }
  const out: (string | number | null)[][] = [head];
  for (const r of rows) {
    const cells: (string | number | null)[] = [];
    for (const c of columns) {
      const v = r.values[c.key];
      if (c.type === "money") {
        const m = v && typeof v === "object" && !Array.isArray(v) ? (v as Money) : typeof v === "number" ? { amount: v, currency: env.currency } : null;
        cells.push(m && typeof m.amount === "number" && Number.isFinite(m.amount) ? m.amount : null, m ? m.currency : null);
      } else if ((c.type === "number" || c.type === "percent") && typeof v === "number") {
        cells.push(v);
      } else if (c.type === "date" && typeof v === "string") {
        cells.push(v.slice(0, 10));
      } else {
        cells.push(displayText(c, v, env));
      }
    }
    out.push(cells);
  }
  return out;
}

/** parseTSV splits pasted text into lines and cells. */
export function parseTSV(text: string): string[][] {
  return text
    .replace(/\r\n?/g, "\n")
    .replace(/\n$/, "")
    .split("\n")
    .map((l) => l.split("\t"));
}

export interface PastePlan {
  changes: { rowId: string; key: string; value: FieldValue }[];
  errors: { rowId: string; key: string; reason: string }[];
}

/** planPaste: values pasted into a column from a row down, each read by the
 *  column's type (crm-ux.md 4.5); select values match option labels. The
 *  whole plan applies as one change with one undo. */
export function planPaste(text: string, rows: Row[], columns: Column[], fromRow: number, fromCol: number, env: FieldEnv): PastePlan {
  const grid = parseTSV(text);
  const out: PastePlan = { changes: [], errors: [] };
  grid.forEach((line, i) => {
    const row = rows[fromRow + i];
    if (!row) {
      return;
    }
    line.forEach((cell, j) => {
      const col = columns[fromCol + j];
      if (!col || col.readOnly) {
        return;
      }
      if (col.type === "select" || col.type === "multiselect") {
        const labels = col.type === "multiselect" ? cell.split(/,\s*/) : [cell];
        const vals = labels.map((l) => col.options?.find((o) => o.label.toLowerCase() === l.trim().toLowerCase() || o.value === l.trim())?.value);
        if (cell.trim() !== "" && vals.some((v) => v === undefined)) {
          out.errors.push({ rowId: row.id, key: col.key, reason: `“${cell}” is not an option of ${col.label}.` });
          return;
        }
        out.changes.push({ rowId: row.id, key: col.key, value: cell.trim() === "" ? null : col.type === "multiselect" ? (vals as string[]) : (vals[0] as string) });
        return;
      }
      const p = parseInput(col.type, cell, env.today);
      if (!p.ok) {
        out.errors.push({ rowId: row.id, key: col.key, reason: p.reason });
        return;
      }
      let value = p.value;
      if (col.type === "money" && value !== null) {
        const cur = (row.values[col.key] as Money | null)?.currency ?? env.currency;
        value = { amount: value as number, currency: cur };
      }
      out.changes.push({ rowId: row.id, key: col.key, value });
    });
  });
  return out;
}

/** fitWidth: a column width that fits its longest shown text (double-click on
 *  the resize edge), between 80 and 480 px at about 7 px per character. */
export function fitWidth(col: Column, rows: Row[], env: FieldEnv): number {
  const longest = Math.max(col.label.length + 4, ...rows.slice(0, 500).map((r) => displayText(col, r.values[col.key], env).length));
  return Math.max(80, Math.min(480, Math.round(longest * 7 + 24)));
}
