// DataTable: the CRM record list (crm-ux.md 4): saved views as tabs with the
// dirty dot and explicit Save, filter chips, sorting by header click (Shift
// adds a secondary sort), the Fields chooser, virtualized rows with a sticky
// header and name column, inline cell editing with spreadsheet keys, row
// selection with a floating bulk action bar, J/K row navigation, footer
// aggregates, column resize and reorder, ⌘C / ⌘V as TSV.

import { useCallback, useDeferredValue, useEffect, useMemo, useReducer, useRef, useState, type ClipboardEvent, type KeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";

import { FieldEditor, FieldView, type Move } from "./FieldEditor";
import { displayText, isEmpty, type FieldEnv } from "./fields";
import { FIELD_TYPE_ICON, Icon, type IconName } from "./icons";
import { formatCompact, formatNumber } from "./money";
import { Menu, Popover, Tooltip, type MenuItem } from "./Overlay";
import { EmptyState, Skeleton } from "./primitives";
import { useShortcutDocs } from "./Shortcuts";
import { aggregate, aggregatesFor, AGG_LABEL, clickSort, filterRows, warmSearchKeys, fitWidth, GRID_START, gridReducer, isDirty, opsFor, planPaste, scrollToRow, sortRows, stateOf, toTSV, visibleRange, type Aggregate, type Column, type Row, type SavedView, type Sort, type ViewState } from "./table";
import { useToast } from "./Toast";
import { ColumnChooser, FilterBar, ViewTabs } from "./ViewBar";
import { measureTargets, useDrag } from "./useDrag";
import { reorder } from "./drag";
import type { FieldDef, FieldValue, Money, Option } from "./types";

export interface BulkAction {
  id: string;
  label: string;
  icon?: IconName;
  shortcut?: string;
  danger?: boolean;
  run: (ids: string[]) => void;
}

export interface DataTableProps {
  /** noun: the record's name for counts and messages ("deal" / "deals"). */
  noun: [string, string];
  icon: IconName;
  columns: Column[];
  rows: Row[];
  env: FieldEnv;
  views: SavedView[];
  activeView: string;
  onActiveViewChange: (id: string) => void;
  onViewsChange: (views: SavedView[]) => void;
  /** onCellChange saves one value; a rejected promise puts the old value back,
   *  outlines the cell and shows the reason with Retry. */
  onCellChange: (rowId: string, key: string, value: FieldValue) => void | Promise<void>;
  /** onOpen opens a row: in the side panel, or the full page with full. */
  onOpen?: (rowId: string, opts: { full: boolean }) => void;
  /** openRow: the row shown in the side panel, highlighted and followed by J/K. */
  openRow?: string;
  bulkActions?: BulkAction[];
  onCreateOption?: (key: string, label: string) => Option;
  onNew?: () => void;
  /** height of the scroll area in px; the table fills it. */
  height?: number;
  loading?: boolean;
  /** pinned: the name column key; sticky, always first, always shown. */
  pinned: string;
  /** renderBoard draws a board view (layout "board") from the rows its
   *  filters and search let through, in place of the grid. */
  renderBoard?: (rows: Row[]) => ReactNode;
  /** toolbarStart: controls before the filters (a pipeline switcher). */
  toolbarStart?: ReactNode;
  /** toolbarEnd: controls before the summary (a board's totals toggle). */
  toolbarEnd?: ReactNode;
  /** summary: the live summary after the count, from the shown rows; the
   *  first money column's sum by default. */
  summary?: (rows: Row[]) => string | null;
  /** summaryText replaces the whole summary (a board counts its own cards). */
  summaryText?: (rows: Row[], board: boolean) => string;
  /** onShownChange: the ids of the rows shown, in their order, whenever the
   *  filters, the search or the sort change (a side panel walks them). */
  onShownChange?: (ids: string[]) => void;
}

const CHECK_W = 36;
let viewSeq = 0;

function newViewId(): string {
  viewSeq += 1;
  return `view-${Date.now().toString(36)}-${viewSeq}`;
}

function defOf(c: Column): FieldDef {
  return { key: c.key, entity: "deal", label: c.label, type: c.type, options: c.options };
}

export function DataTable(p: DataTableProps) {
  const toastApi = useToast();
  const saved = p.views.find((v) => v.id === p.activeView) ?? p.views[0];
  const [work, setWork] = useState<ViewState>(() => stateOf(saved));
  useEffect(() => {
    setWork(stateOf(saved));
  }, [saved?.id]);
  const dirty = saved ? isDirty(saved, work) : false;
  const [search, setSearch] = useState("");
  const [grid, dispatch] = useReducer(gridReducer, GRID_START);
  const [editing, setEditing] = useState<{ row: number; col: number; initial?: string } | null>(null);
  const [failed, setFailed] = useState<Record<string, true>>({});
  const [overrides, setOverrides] = useState<Record<string, FieldValue>>({});
  const [fieldsOpen, setFieldsOpen] = useState(false);
  const [headMenu, setHeadMenu] = useState<string | null>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const scroller = useRef<HTMLDivElement>(null);
  const headRow = useRef<HTMLDivElement>(null);
  const fieldsBtn = useRef<HTMLButtonElement>(null);
  const filterBtn = useRef<HTMLButtonElement>(null);
  const cellRefs = useRef<Map<string, HTMLDivElement>>(new Map());
  const headRefs = useRef<Map<string, HTMLDivElement>>(new Map());
  const rowH = 32;
  const height = p.height ?? 480;

  useShortcutDocs("Lists and boards", [
    { keys: "j", label: "Next row" },
    { keys: "k", label: "Previous row" },
    { keys: "enter", label: "Open in the side panel" },
    { keys: "mod+enter", label: "Open the full page" },
    { keys: "x", label: "Select the row" },
    { keys: "shift+x", label: "Extend the selection" },
    { keys: "mod+a", label: "Select all matching rows" },
    { keys: "e", label: "Edit the focused cell" },
    { keys: "f", label: "Add a filter" },
    { keys: "shift+f", label: "Clear the filters" },
    { keys: "mod+c", label: "Copy the selected rows" },
    { keys: "mod+v", label: "Paste values down the column" },
    { keys: "escape", label: "Clear the selection" },
  ]);

  // the rows as shown: the server rows with pending optimistic values
  const rows = useMemo(() => {
    if (Object.keys(overrides).length === 0) {
      return p.rows;
    }
    return p.rows.map((r) => {
      const keys = Object.keys(overrides).filter((k) => k.startsWith(`${r.id}\u0000`));
      if (keys.length === 0) {
        return r;
      }
      const values = { ...r.values };
      for (const k of keys) {
        values[k.split("\u0000")[1]] = overrides[k];
      }
      return { ...r, values };
    });
  }, [p.rows, overrides]);

  const visibleCols = useMemo(() => {
    const byKey = new Map(p.columns.map((c) => [c.key, c]));
    const cols = work.columns.map((vc) => ({ col: byKey.get(vc.key), width: vc.width })).filter((x): x is { col: Column; width: number } => !!x.col);
    const pin = cols.findIndex((x) => x.col.key === p.pinned);
    if (pin > 0) {
      cols.unshift(cols.splice(pin, 1)[0]);
    }
    return cols;
  }, [p.columns, work.columns, p.pinned]);
  const cols = visibleCols.map((x) => x.col);

  // Sorted once per sort, then filtered (which keeps the order): a key press
  // in the search filters the sorted rows again without sorting them, and
  // the search lags the input rather than holding it up.
  const sorted = useMemo(() => sortRows(rows, p.columns, work.sorts, p.env), [rows, p.columns, work.sorts, p.env]);
  const deferredSearch = useDeferredValue(search);
  useEffect(() => warmSearchKeys(rows, p.columns, p.env), [rows, p.columns, p.env]);
  const shown = useMemo(() => filterRows(sorted, p.columns, work.filters, deferredSearch, p.env), [sorted, p.columns, work.filters, deferredSearch, p.env]);
  const onShownChange = p.onShownChange;
  useEffect(() => {
    onShownChange?.(shown.map((r) => r.id));
  }, [shown, onShownChange]);
  const ids = useMemo(() => shown.map((r) => r.id), [shown]);
  const range = visibleRange(scrollTop, height - rowH * 2, rowH, shown.length);
  const template = `${CHECK_W}px ${visibleCols.map((x) => `${x.width}px`).join(" ")} minmax(24px, 1fr)`;

  // focusInside: the last focus on the page was in this table
  const focusInside = useRef(false);
  useEffect(() => {
    const on = (e: FocusEvent) => {
      focusInside.current = !!scroller.current?.contains(e.target as Node);
    };
    document.addEventListener("focusin", on);
    return () => document.removeEventListener("focusin", on);
  }, []);
  // keep the cursor inside the shown rows and follow the side panel's row
  useEffect(() => {
    if (grid.row >= shown.length && shown.length > 0) {
      dispatch({ type: "focus", row: shown.length - 1, col: grid.col });
    }
    // rows that held focus went away (deleted, marked lost): keep it in the table
    requestAnimationFrame(() => {
      if (focusInside.current && document.activeElement === document.body && shown.length > 0) {
        const row = Math.min(grid.row, shown.length - 1);
        cellRefs.current.get(`${row}:${grid.col}`)?.focus({ preventScroll: true });
      }
    });
  }, [shown.length]);
  useEffect(() => {
    if (p.openRow) {
      const i = ids.indexOf(p.openRow);
      if (i >= 0 && i !== grid.row) {
        dispatch({ type: "focus", row: i, col: grid.col });
      }
    }
  }, [p.openRow]);

  const scrollIntoView = useCallback(
    (row: number) => {
      const el = scroller.current;
      if (!el) {
        return;
      }
      const next = scrollToRow(el.scrollTop, el.clientHeight, rowH, row, rowH);
      if (next !== el.scrollTop) {
        el.scrollTop = next;
      }
    },
    [rowH],
  );

  const focusCell = useCallback(
    (row: number, col: number) => {
      dispatch({ type: "focus", row, col });
      scrollIntoView(row);
      requestAnimationFrame(() => cellRefs.current.get(`${row}:${col}`)?.focus({ preventScroll: true }));
    },
    [scrollIntoView],
  );

  const patchWork = (patch: Partial<ViewState>) => setWork((w) => ({ ...w, ...patch }));

  const commit = async (rowIdx: number, colIdx: number, value: FieldValue, move: Move) => {
    setEditing(null);
    const row = shown[rowIdx];
    const col = cols[colIdx];
    if (move !== "none") {
      const dr = move === "down" ? 1 : move === "up" ? -1 : 0;
      const dc = move === "right" ? 1 : move === "left" ? -1 : 0;
      focusCell(Math.max(0, Math.min(shown.length - 1, rowIdx + dr)), Math.max(0, Math.min(cols.length - 1, colIdx + dc)));
    } else {
      requestAnimationFrame(() => cellRefs.current.get(`${rowIdx}:${colIdx}`)?.focus({ preventScroll: true }));
    }
    if (!row || !col) {
      return;
    }
    const old = row.values[col.key];
    if (JSON.stringify(old ?? null) === JSON.stringify(value ?? null)) {
      return;
    }
    const k = `${row.id}\u0000${col.key}`;
    setOverrides((o) => ({ ...o, [k]: value }));
    setFailed((f) => {
      const { [k]: _, ...rest } = f;
      return rest;
    });
    try {
      await p.onCellChange(row.id, col.key, value);
      toastApi.change(`${col.label} changed`, () => p.onCellChange(row.id, col.key, old), { toast: false });
    } catch (err) {
      setFailed((f) => ({ ...f, [k]: true }));
      toastApi.toast({
        text: `${col.label} was not saved: ${err instanceof Error ? err.message : String(err)}`,
        tone: "error",
        actions: [{ label: "Retry", run: () => void commit(rowIdx, colIdx, value, "none") }],
      });
    } finally {
      setOverrides((o) => {
        const { [k]: _, ...rest } = o;
        return rest;
      });
    }
  };

  const startEdit = (row: number, col: number, initial?: string) => {
    const c = cols[col];
    if (!c || !shown[row]) {
      return;
    }
    if (c.readOnly) {
      toastApi.toast({ text: c.readOnlyHint ?? `${c.label} is calculated and cannot be edited.`, ms: 4000 });
      return;
    }
    if (c.type === "checkbox") {
      void commit(row, col, !shown[row].values[c.key], "none");
      return;
    }
    setEditing({ row, col, initial });
  };

  const copy = () => {
    const sel = grid.selected.length ? shown.filter((r) => grid.selected.includes(r.id)) : shown[grid.row] ? [shown[grid.row]] : [];
    const which = grid.selected.length ? cols : cols.slice(grid.col, grid.col + 1);
    const text = toTSV(sel, which, p.env);
    void navigator.clipboard?.writeText(text);
    toastApi.toast({ text: `Copied ${sel.length} ${sel.length === 1 ? "row" : "rows"}.`, ms: 2500 });
  };

  const paste = async (text: string) => {
    const plan = planPaste(text, shown, cols, grid.row, grid.col, p.env);
    if (plan.errors.length) {
      toastApi.toast({ text: `${plan.errors.length} pasted ${plan.errors.length === 1 ? "value does" : "values do"} not fit: ${plan.errors[0].reason}`, tone: "error" });
    }
    if (plan.changes.length === 0) {
      return;
    }
    const before = plan.changes.map((c) => ({ ...c, value: p.rows.find((r) => r.id === c.rowId)?.values[c.key] ?? null }));
    try {
      for (const c of plan.changes) {
        await p.onCellChange(c.rowId, c.key, c.value);
      }
      toastApi.change(`Pasted ${plan.changes.length} ${plan.changes.length === 1 ? "value" : "values"}`, async () => {
        for (const c of before) {
          await p.onCellChange(c.rowId, c.key, c.value);
        }
      });
    } catch (err) {
      toastApi.toast({ text: `The paste stopped: ${err instanceof Error ? err.message : String(err)}`, tone: "error" });
    }
  };

  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    if (editing) {
      return;
    }
    const mod = e.metaKey || e.ctrlKey;
    const n = shown.length;
    const go = (row: number, col = grid.col) => {
      e.preventDefault();
      focusCell(Math.max(0, Math.min(n - 1, row)), Math.max(0, Math.min(cols.length - 1, col)));
    };
    const id = shown[grid.row]?.id;
    switch (true) {
      case e.key === "ArrowDown" && e.shiftKey:
        e.preventDefault();
        dispatch({ type: "extend", ids, to: Math.min(n - 1, grid.row + 1) });
        scrollIntoView(grid.row + 1);
        return;
      case e.key === "ArrowUp" && e.shiftKey:
        e.preventDefault();
        dispatch({ type: "extend", ids, to: Math.max(0, grid.row - 1) });
        scrollIntoView(grid.row - 1);
        return;
      case e.key === "ArrowDown" || (e.key === "j" && !mod):
        go(grid.row + 1);
        if (p.openRow && shown[grid.row + 1]) {
          p.onOpen?.(shown[grid.row + 1].id, { full: false });
        }
        return;
      case e.key === "ArrowUp" || (e.key === "k" && !mod):
        go(grid.row - 1);
        if (p.openRow && shown[grid.row - 1]) {
          p.onOpen?.(shown[grid.row - 1].id, { full: false });
        }
        return;
      case e.key === "ArrowRight":
        go(grid.row, grid.col + 1);
        return;
      case e.key === "ArrowLeft":
        go(grid.row, grid.col - 1);
        return;
      case e.key === "Home":
        go(mod ? 0 : grid.row, 0);
        return;
      case e.key === "End":
        go(mod ? n - 1 : grid.row, cols.length - 1);
        return;
      case e.key === "PageDown":
        go(grid.row + Math.floor(height / rowH) - 2);
        return;
      case e.key === "PageUp":
        go(grid.row - Math.floor(height / rowH) + 2);
        return;
      case e.key === "Enter" && mod:
        e.preventDefault();
        if (id) {
          p.onOpen?.(id, { full: true });
        }
        return;
      case e.key === "Enter" || e.key === "F2" || (e.key === "e" && !mod):
        e.preventDefault();
        if (e.key === "Enter" && grid.col === 0 && p.onOpen && id) {
          p.onOpen(id, { full: false });
          return;
        }
        startEdit(grid.row, grid.col);
        return;
      case e.key === " ":
        e.preventDefault();
        if (id) {
          p.onOpen?.(id, { full: false });
        }
        return;
      case (e.key === "x" || e.key === "X") && !mod:
        e.preventDefault();
        if (id) {
          if (e.shiftKey) {
            dispatch({ type: "extend", ids, to: grid.row });
          } else {
            dispatch({ type: "toggle", id, index: grid.row });
          }
        }
        return;
      case e.key === "a" && mod:
        e.preventDefault();
        dispatch({ type: "all", ids });
        return;
      case e.key === "c" && mod:
        e.preventDefault();
        copy();
        return;
      case e.key === "Escape":
        if (grid.selected.length) {
          e.preventDefault();
          dispatch({ type: "clear" });
        }
        return;
      case (e.key === "f" || e.key === "F") && !mod:
        e.preventDefault();
        if (e.shiftKey) {
          patchWork({ filters: [] });
        } else {
          filterBtn.current?.click();
        }
        return;
      case e.key === "Delete" || e.key === "Backspace": {
        const c = cols[grid.col];
        if (c && !c.readOnly && shown[grid.row] && !isEmpty(shown[grid.row].values[c.key])) {
          e.preventDefault();
          void commit(grid.row, grid.col, null, "none");
        }
        return;
      }
      case e.key.length === 1 && !mod && !e.altKey && /\S/.test(e.key): {
        const c = cols[grid.col];
        if (c && ["text", "textarea", "number", "money", "percent", "url", "email", "phone", "date"].includes(c.type)) {
          e.preventDefault();
          startEdit(grid.row, grid.col, e.key);
        }
        return;
      }
    }
  };

  const onPaste = (e: ClipboardEvent<HTMLDivElement>) => {
    if (editing) {
      return;
    }
    const text = e.clipboardData.getData("text/plain");
    if (text) {
      e.preventDefault();
      void paste(text);
    }
  };

  // column resize: drag the right edge; double-click fits the content
  const resizeStart = (key: string, e: ReactPointerEvent<HTMLSpanElement>) => {
    e.preventDefault();
    e.stopPropagation();
    const start = e.clientX;
    const w0 = work.columns.find((c) => c.key === key)?.width ?? 160;
    const onMove = (ev: PointerEvent) => {
      const w = Math.max(64, Math.min(640, w0 + ev.clientX - start));
      setWork((wk) => ({ ...wk, columns: wk.columns.map((c) => (c.key === key ? { ...c, width: w } : c)) }));
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  };

  // column reorder: drag a header; the click that ends a drag does not sort
  const dragged = useRef(false);
  const colDrag = useDrag({
    getTargets: (item) => measureTargets(headRow.current, item, "x"),
    onDrop: (item, hit) => {
      window.setTimeout(() => {
        dragged.current = false;
      }, 0);
      if (!hit) {
        return;
      }
      const keys = work.columns.map((c) => c.key).filter((k) => k !== p.pinned);
      const moved = reorder(keys, keys.indexOf(item), hit.index);
      const byKey = new Map(work.columns.map((c) => [c.key, c]));
      patchWork({ columns: [...(byKey.get(p.pinned) ? [byKey.get(p.pinned)!] : []), ...moved.map((k) => byKey.get(k)!)] });
    },
    onStart: () => {
      dragged.current = true;
    },
    onCancel: () => {
      dragged.current = false;
    },
    autoScroll: () => [scroller.current],
  });

  const headerMenu = (c: Column): MenuItem[] => {
    const aggs = aggregatesFor(c.type);
    return [
      { id: "asc", label: "Sort ascending", icon: "sort-asc", run: () => patchWork({ sorts: [{ field: c.key, dir: "asc" }] }) },
      { id: "desc", label: "Sort descending", icon: "sort-desc", run: () => patchWork({ sorts: [{ field: c.key, dir: "desc" }] }) },
      { id: "filter", label: "Filter by this field", icon: "filter", run: () => patchWork({ filters: [...work.filters, { field: c.key, op: opsFor(c.type)[0], values: [] }] }) },
      {
        id: "calc",
        label: "Calculate",
        icon: "chart",
        items: aggs.map((a) => ({ id: a, label: AGG_LABEL[a], checked: (work.aggregates?.[c.key] ?? "none") === a, run: () => patchWork({ aggregates: { ...(work.aggregates ?? {}), [c.key]: a } }) })),
      },
      { id: "fit", label: "Fit width to content", icon: "columns", run: () => patchWork({ columns: work.columns.map((x) => (x.key === c.key ? { ...x, width: fitWidth(c, shown, p.env) } : x)) }) },
      { id: "sep", label: "", divider: true },
      { id: "hide", label: "Hide field", icon: "eye-off", disabled: c.key === p.pinned, hint: c.key === p.pinned ? "The name column is always shown." : undefined, run: () => patchWork({ columns: work.columns.filter((x) => x.key !== c.key) }) },
    ];
  };

  const saveView = () => {
    if (!saved) {
      return;
    }
    const before = p.views;
    p.onViewsChange(p.views.map((v) => (v.id === saved.id ? { ...v, ...work } : v)));
    toastApi.change(saved.shared ? `View “${saved.name}” saved for everyone` : `View “${saved.name}” saved`, () => p.onViewsChange(before));
  };

  const selCount = grid.selected.length;
  const allMatching = selCount > 0 && selCount === shown.length;
  const board = saved?.layout === "board" && !!p.renderBoard;
  const sum = (() => {
    if (p.summary) {
      return p.summary(shown);
    }
    const money = cols.find((c) => c.type === "money");
    if (!money) {
      return null;
    }
    const total = shown.reduce((a, r) => a + ((r.values[money.key] as Money | null)?.amount ?? 0), 0);
    return formatCompact(total, p.env.currency);
  })();

  return (
    <div className="ui-datatable">
      <div className="ui-viewbar">
        {saved && (
          <ViewTabs
            views={p.views}
            active={saved.id}
            dirty={dirty}
            onSelect={p.onActiveViewChange}
            onSave={saveView}
            onReset={() => setWork(stateOf(saved))}
            onCreate={(name) => {
              const v: SavedView = { id: newViewId(), name, shared: false, layout: saved.layout, ...work };
              p.onViewsChange([...p.views, v]);
              p.onActiveViewChange(v.id);
            }}
            onRename={(id, name) => p.onViewsChange(p.views.map((v) => (v.id === id ? { ...v, name } : v)))}
            onDuplicate={(id) => {
              const src = p.views.find((v) => v.id === id);
              if (src) {
                const v = { ...src, id: newViewId(), name: `${src.name} copy`, isDefault: false };
                p.onViewsChange([...p.views, v]);
                p.onActiveViewChange(v.id);
              }
            }}
            onToggleShared={(id) => p.onViewsChange(p.views.map((v) => (v.id === id ? { ...v, shared: !v.shared } : v)))}
            onSetDefault={(id) => p.onViewsChange(p.views.map((v) => ({ ...v, isDefault: v.id === id })))}
            onDelete={(id) => {
              const before = p.views;
              const gone = p.views.find((v) => v.id === id);
              const rest = p.views.filter((v) => v.id !== id);
              p.onViewsChange(rest);
              if (id === saved.id && rest[0]) {
                p.onActiveViewChange(rest[0].id);
              }
              toastApi.change(`View “${gone?.name}” deleted`, () => p.onViewsChange(before));
            }}
          />
        )}
      </div>
      <div className="ui-toolbar">
        {p.toolbarStart}
        <FilterBar
          columns={p.columns}
          filters={work.filters}
          onChange={(filters) => patchWork({ filters })}
          today={p.env.today}
          addRef={filterBtn}
          relationOptions={(c) => p.env.records.filter((r) => r.kind === c.type).map((r) => ({ value: r.id, label: r.name }))}
        />
        <span className="ui-toolbar-gap" />
        <label className="ui-search-inline">
          <Icon name="search" size={14} />
          <input className="ui-input ui-input-bare" aria-label={`Search ${p.noun[1]}`} placeholder="Search" value={search} onChange={(e) => setSearch(e.target.value)} />
        </label>
        {!board && (
          <button ref={fieldsBtn} type="button" className="ui-btn ui-btn-small ui-btn-ghost" aria-haspopup="dialog" aria-expanded={fieldsOpen} onClick={() => setFieldsOpen(true)}>
            <Icon name="columns" size={14} />
            Fields
          </button>
        )}
        {p.toolbarEnd}
        <span className="ui-summary ui-tnum" aria-live="polite">
          {p.summaryText ? (
            p.summaryText(shown, board)
          ) : (
            <>
              {formatNumber(shown.length)} {shown.length === 1 ? p.noun[0] : p.noun[1]}
              {sum && ` · ${sum}`}
            </>
          )}
        </span>
        {p.onNew && (
          <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={p.onNew}>
            <Icon name="plus" size={14} />
            New {p.noun[0]}
          </button>
        )}
        <Popover open={fieldsOpen} onClose={() => setFieldsOpen(false)} anchor={fieldsBtn} label="Fields" align="end" width={280}>
          <ColumnChooser
            columns={p.columns}
            visible={work.columns.map((c) => c.key)}
            pinned={p.pinned}
            onChange={(keys) => {
              const old = new Map(work.columns.map((c) => [c.key, c.width]));
              patchWork({ columns: keys.map((k) => ({ key: k, width: old.get(k) ?? p.columns.find((c) => c.key === k)?.width ?? 160 })) });
            }}
          />
        </Popover>
      </div>
      {p.loading ? (
        <Skeleton shape={board ? "card" : "row"} columns={Math.min(6, cols.length)} />
      ) : board ? (
        p.renderBoard!(shown)
      ) : p.rows.length === 0 ? (
        <EmptyState icon={p.icon} text={`No ${p.noun[1]} yet. Create the first one.`} primary={p.onNew ? { label: `New ${p.noun[0]}`, run: p.onNew } : undefined} />
      ) : (
        <div
          ref={scroller}
          className="ui-grid-scroll"
          style={{ height }}
          onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}
          onKeyDown={onKey}
          onPaste={onPaste}
        >
          <div role="grid" aria-label={p.noun[1]} aria-rowcount={shown.length + 1} aria-colcount={cols.length + 1} aria-multiselectable="true" className="ui-grid" style={{ ["--grid-cols" as string]: template, minWidth: CHECK_W + visibleCols.reduce((a, x) => a + x.width, 0) + 24 }}>
            <div ref={headRow} role="row" aria-rowindex={1} className="ui-grid-head" data-drop-id="columns">
              <div role="columnheader" className="ui-gh ui-gh-check ui-sticky-0">
                <input
                  type="checkbox"
                  aria-label={allMatching ? "Clear the selection" : `Select all ${shown.length} ${p.noun[1]}`}
                  checked={allMatching}
                  ref={(el) => {
                    if (el) {
                      el.indeterminate = selCount > 0 && !allMatching;
                    }
                  }}
                  onChange={() => dispatch(allMatching ? { type: "clear" } : { type: "all", ids })}
                />
              </div>
              {visibleCols.map(({ col: c }, ci) => {
                const s = work.sorts.findIndex((x) => x.field === c.key);
                const sort: Sort | undefined = work.sorts[s];
                const pinnedCol = c.key === p.pinned;
                return (
                  <div
                    key={c.key}
                    ref={(el) => {
                      if (el) headRefs.current.set(c.key, el);
                    }}
                    role="columnheader"
                    aria-sort={sort ? (sort.dir === "asc" ? "ascending" : "descending") : "none"}
                    aria-colindex={ci + 2}
                    className={`ui-gh${pinnedCol ? " ui-sticky-1" : ""}${colDrag.state?.item === c.key ? " ui-dragging-src" : ""}${colDrag.state?.hit && !pinnedCol && colDrag.state.hit.index === ci - 1 ? " ui-drop-before" : ""}`}
                    data-drag-id={pinnedCol ? undefined : c.key}
                  >
                    <button
                      type="button"
                      className="ui-gh-label"
                      title={c.help ?? `Sort by ${c.label}. Shift-click adds a second sort.`}
                      {...(pinnedCol ? {} : colDrag.handleProps(c.key))}
                      onClick={(e) => {
                        if (dragged.current) {
                          dragged.current = false;
                          return;
                        }
                        patchWork({ sorts: clickSort(work.sorts, c.key, e.shiftKey) });
                      }}
                    >
                      <Icon name={FIELD_TYPE_ICON[c.type]} size={14} className="ui-faint" />
                      <span className="ui-ellipsis">{c.label}</span>
                      {sort && (
                        <span className="ui-gh-sort">
                          <Icon name={sort.dir === "asc" ? "arrow-up" : "arrow-down"} size={12} label={sort.dir === "asc" ? "ascending" : "descending"} />
                          {work.sorts.length > 1 && <span className="ui-tnum">{s + 1}</span>}
                        </span>
                      )}
                    </button>
                    <button type="button" className="ui-gh-menu" aria-label={`${c.label}: column menu`} aria-haspopup="menu" onClick={() => setHeadMenu(c.key)}>
                      <Icon name="chevron-down" size={12} />
                    </button>
                    <span
                      className="ui-gh-resize"
                      role="separator"
                      aria-orientation="vertical"
                      aria-label={`Resize ${c.label}`}
                      onPointerDown={(e) => resizeStart(c.key, e)}
                      onDoubleClick={() => patchWork({ columns: work.columns.map((x) => (x.key === c.key ? { ...x, width: fitWidth(c, shown, p.env) } : x)) })}
                    />
                  </div>
                );
              })}
              <div role="presentation" className="ui-gh ui-gh-fill" />
            </div>
            {shown.length === 0 ? (
              <div className="ui-grid-noresult">
                <EmptyState icon="filter" text={`No ${p.noun[1]} match these filters.`} primary={{ label: "Clear filters", run: () => { patchWork({ filters: [] }); setSearch(""); } }} />
              </div>
            ) : (
              <div className="ui-grid-body" style={{ height: shown.length * rowH, position: "relative" }}>
                {shown.slice(range.start, range.end).map((r, k) => {
                  const ri = range.start + k;
                  const sel = grid.selected.includes(r.id);
                  return (
                    <div
                      key={r.id}
                      role="row"
                      aria-rowindex={ri + 2}
                      aria-selected={sel}
                      className={`ui-gr${sel ? " ui-gr-sel" : ""}${p.openRow === r.id ? " ui-gr-open" : ""}${grid.row === ri ? " ui-gr-cursor" : ""}`}
                      style={{ transform: `translateY(${ri * rowH}px)`, height: rowH }}
                    >
                      <div role="gridcell" className="ui-gc ui-gc-check ui-sticky-0">
                        <input
                          type="checkbox"
                          aria-label={`Select ${displayText(cols[0] ?? { type: "text" }, r.values[p.pinned], p.env) || r.id}`}
                          checked={sel}
                          tabIndex={-1}
                          onClick={(e) => {
                            if (e.shiftKey) {
                              e.preventDefault();
                              dispatch({ type: "extend", ids, to: ri });
                            }
                          }}
                          onChange={() => dispatch({ type: "toggle", id: r.id, index: ri })}
                        />
                      </div>
                      {cols.map((c, ci) => {
                        const key = `${ri}:${ci}`;
                        const isCursor = grid.row === ri && grid.col === ci;
                        const isEditing = editing?.row === ri && editing.col === ci;
                        const err = failed[`${r.id}\u0000${c.key}`];
                        const anchor = { current: cellRefs.current.get(key) ?? null };
                        return (
                          <div
                            key={c.key}
                            ref={(el) => {
                              if (el) cellRefs.current.set(key, el);
                              else cellRefs.current.delete(key);
                            }}
                            role="gridcell"
                            aria-colindex={ci + 2}
                            aria-readonly={c.readOnly || undefined}
                            aria-invalid={err || undefined}
                            tabIndex={isCursor ? 0 : -1}
                            title={c.readOnly ? c.readOnlyHint : undefined}
                            className={`ui-gc${c.key === p.pinned ? " ui-sticky-1 ui-gc-name" : ""}${["number", "money", "percent"].includes(c.type) ? " ui-gc-num" : ""}${c.readOnly ? " ui-gc-ro" : ""}${isCursor ? " ui-gc-cursor" : ""}${err ? " ui-gc-error" : ""}${isEditing ? " ui-gc-editing" : ""}`}
                            onClick={(e) => {
                              dispatch({ type: "focus", row: ri, col: ci });
                              if (c.key === p.pinned && p.onOpen && !isEditing) {
                                p.onOpen(r.id, { full: e.metaKey || e.ctrlKey });
                              } else if (isCursor && !isEditing) {
                                startEdit(ri, ci);
                              }
                            }}
                            onDoubleClick={() => startEdit(ri, ci)}
                          >
                            {isEditing && ["select", "multiselect", "company", "person", "date"].includes(c.type) && <FieldView def={c} value={r.values[c.key]} env={p.env} />}
                            {isEditing ? (
                              <FieldEditor
                                def={defOf(c)}
                                value={r.values[c.key]}
                                env={p.env}
                                anchor={anchor}
                                initial={editing?.initial}
                                onCommit={(v, move) => void commit(ri, ci, v, move)}
                                onCancel={() => {
                                  setEditing(null);
                                  requestAnimationFrame(() => cellRefs.current.get(key)?.focus({ preventScroll: true }));
                                }}
                                onCreateOption={p.onCreateOption ? (label) => p.onCreateOption!(c.key, label) : undefined}
                              />
                            ) : (
                              <FieldView def={c} value={r.values[c.key]} env={p.env} />
                            )}
                          </div>
                        );
                      })}
                      <div role="presentation" className="ui-gc ui-gc-fill" />
                    </div>
                  );
                })}
              </div>
            )}
            <div role="row" className="ui-grid-foot" aria-label="Totals">
              <div role="gridcell" className="ui-gf ui-sticky-0" />
              {cols.map((c, i) => {
                const agg: Aggregate = work.aggregates?.[c.key] ?? (i === 0 ? "count" : "none");
                const v = aggregate(shown, c, agg);
                let text = "";
                if (v !== null) {
                  if (agg === "count" || agg === "empty") {
                    text = `${AGG_LABEL[agg]} ${formatNumber(v)}`;
                  } else if (c.type === "money") {
                    text = `${AGG_LABEL[agg]} ${formatCompact(v, p.env.currency)}`;
                  } else {
                    text = `${AGG_LABEL[agg]} ${formatNumber(Math.round(v * 100) / 100)}${c.type === "percent" ? "%" : ""}`;
                  }
                }
                return (
                  <div key={c.key} role="gridcell" className={`ui-gf ui-tnum${c.key === p.pinned ? " ui-sticky-1" : ""}${["number", "money", "percent"].includes(c.type) ? " ui-gc-num" : ""}`}>
                    {text}
                  </div>
                );
              })}
              <div role="presentation" className="ui-gf" />
            </div>
          </div>
        </div>
      )}
      {headMenu && (
        <Menu
          open
          onClose={() => setHeadMenu(null)}
          anchor={{ current: headRefs.current.get(headMenu) ?? null }}
          items={headerMenu(p.columns.find((c) => c.key === headMenu) as Column)}
          label="Column menu"
        />
      )}
      {colDrag.state && (
        <div className="ui-drag-ghost ui-gh-ghost" style={{ left: colDrag.state.point.x - colDrag.state.offset.x, top: colDrag.state.point.y - colDrag.state.offset.y, width: colDrag.state.size.w, height: colDrag.state.size.h }}>
          {p.columns.find((c) => c.key === colDrag.state?.item)?.label}
        </div>
      )}
      {selCount > 0 && (
        <BulkBar
          count={selCount}
          total={shown.length}
          noun={p.noun}
          actions={p.bulkActions ?? []}
          onClear={() => dispatch({ type: "clear" })}
          onRun={(a) => {
            // the bar goes away with the selection: focus moves to the
            // table first, so a dialog the action opens returns there
            const row = Math.min(grid.row, Math.max(0, shown.length - 1));
            const cell = cellRefs.current.get(`${row}:${grid.col}`) ?? scroller.current?.querySelector<HTMLElement>("[role=gridcell][tabindex]");
            cell?.focus({ preventScroll: true });
            a.run(grid.selected);
            dispatch({ type: "clear" });
          }}
          onCopy={copy}
        />
      )}
    </div>
  );
}

/** BulkBar floats at the bottom centre while rows are selected (4.7). */
export function BulkBar({ count, total, noun, actions, onClear, onRun, onCopy }: { count: number; total: number; noun: [string, string]; actions: BulkAction[]; onClear: () => void; onRun: (a: BulkAction) => void; onCopy?: () => void }) {
  const moreRef = useRef<HTMLButtonElement>(null);
  const [more, setMore] = useState(false);
  const first = actions.slice(0, 4);
  const rest = actions.slice(4);
  return (
    <div className="ui-bulkbar" role="toolbar" aria-label="Actions on the selection">
      <span className="ui-bulk-count ui-tnum">{count === total && total > 1 ? `All ${formatNumber(total)} matching ${noun[1]} selected` : `${formatNumber(count)} selected`}</span>
      <Tooltip label="Clear the selection" shortcut="escape">
        <button type="button" className="ui-icon-btn" aria-label="Clear the selection" onClick={onClear}>
          <Icon name="x" size={14} />
        </button>
      </Tooltip>
      <span className="ui-bulk-sep" />
      {first.map((a) => (
        <button key={a.id} type="button" className={`ui-btn ui-btn-small ui-btn-ghost${a.danger ? " ui-danger-text" : ""}`} onClick={() => onRun(a)}>
          {a.icon && <Icon name={a.icon} size={14} />}
          {a.label}
        </button>
      ))}
      {onCopy && (
        <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={onCopy}>
          <Icon name="copy" size={14} />
          Copy
        </button>
      )}
      {rest.length > 0 && (
        <>
          <button ref={moreRef} type="button" className="ui-icon-btn" aria-label="More actions" aria-haspopup="menu" onClick={() => setMore(true)}>
            <Icon name="more" />
          </button>
          <Menu open={more} onClose={() => setMore(false)} anchor={moreRef} side="top" label="More actions" items={rest.map((a) => ({ id: a.id, label: a.label, icon: a.icon, danger: a.danger, run: () => onRun(a) }))} />
        </>
      )}
    </div>
  );
}
