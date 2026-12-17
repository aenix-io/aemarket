// The view bar of record lists (crm-ux.md 4.2, 4.3, 4.6): ViewTabs (saved
// views with the dirty dot, Save and Reset, the tab menu), FilterBar with
// FilterChip (field · operator · value, each part clickable on its own) and
// ColumnChooser (search, checkboxes, drag to reorder, hidden fields below a
// divider).

import { useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from "react";

import { DateCalendar } from "./DatePicker";
import { formatDate } from "./dates";
import { FIELD_TYPE_ICON, Icon } from "./icons";
import { Menu, Popover, type MenuItem } from "./Overlay";
import { OptionList } from "./Select";
import { opArity, OP_LABEL, opsFor, type Column, type Filter, type SavedView } from "./table";
import { measureTargets, useDrag } from "./useDrag";
import { reorder } from "./drag";
import { Chip } from "./primitives";

export interface ViewTabsProps {
  views: SavedView[];
  active: string;
  dirty: boolean;
  onSelect: (id: string) => void;
  onSave: () => void;
  onReset: () => void;
  onCreate: (name: string) => void;
  onRename: (id: string, name: string) => void;
  onDuplicate: (id: string) => void;
  onToggleShared: (id: string) => void;
  onSetDefault: (id: string) => void;
  onDelete: (id: string) => void;
}

export function ViewTabs(p: ViewTabsProps) {
  const [menuFor, setMenuFor] = useState<string | null>(null);
  const [renaming, setRenaming] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const tabRefs = useRef<Record<string, HTMLButtonElement | null>>({});
  const moreRef = useRef<HTMLButtonElement>(null);
  const menuAnchor = { current: menuFor ? (menuFor === p.active && moreRef.current ? moreRef.current : (tabRefs.current[menuFor] ?? null)) : null };
  const menuView = p.views.find((v) => v.id === menuFor);
  const items: MenuItem[] = menuView
    ? [
        { id: "rename", label: "Rename", icon: "edit", run: () => setRenaming(menuView.id) },
        { id: "dup", label: "Duplicate", icon: "copy", run: () => p.onDuplicate(menuView.id) },
        { id: "share", label: menuView.shared ? "Make personal" : "Share with everyone", icon: menuView.shared ? "lock" : "people", run: () => p.onToggleShared(menuView.id) },
        { id: "default", label: "Set as default", icon: "star", disabled: !!menuView.isDefault, hint: menuView.isDefault ? "This is already the default view." : undefined, run: () => p.onSetDefault(menuView.id) },
        { id: "sep", label: "", divider: true },
        { id: "delete", label: "Delete view", icon: "trash", danger: true, disabled: p.views.length < 2, hint: p.views.length < 2 ? "A list keeps at least one view." : undefined, run: () => p.onDelete(menuView.id) },
      ]
    : [];
  // One tab stop for the views (roving focus, crm-ux.md 4.2): arrows move
  // between the tabs, Enter or Space opens one, Shift+F10 or the context
  // menu key opens a tab's menu; the open view's menu also has a button.
  const [focusId, setFocusId] = useState<string | null>(null);
  const tabbable = p.views.some((v) => v.id === focusId) ? focusId : p.active;
  const onTabKey = (e: KeyboardEvent<HTMLButtonElement>, i: number) => {
    const n = p.views.length;
    let j = -1;
    if (e.key === "ArrowRight") {
      j = (i + 1) % n;
    } else if (e.key === "ArrowLeft") {
      j = (i - 1 + n) % n;
    } else if (e.key === "Home") {
      j = 0;
    } else if (e.key === "End") {
      j = n - 1;
    } else if ((e.key === "F10" && e.shiftKey) || e.key === "ContextMenu") {
      e.preventDefault();
      setMenuFor(p.views[i].id);
      return;
    }
    if (j >= 0) {
      e.preventDefault();
      const id = p.views[j].id;
      setFocusId(id);
      tabRefs.current[id]?.focus();
    }
  };
  const activeView = p.views.find((v) => v.id === p.active);
  return (
    <div className="ui-viewtabs">
      <div className="ui-viewtabs-list" role="tablist" aria-label="Saved views">
        {p.views.map((v, i) => {
          const on = v.id === p.active;
          if (renaming === v.id) {
            return (
              <InlineName
                key={v.id}
                initial={v.name}
                label="View name"
                onDone={(name) => {
                  setRenaming(null);
                  if (name && name !== v.name) {
                    p.onRename(v.id, name);
                  }
                }}
              />
            );
          }
          return (
            <button
              key={v.id}
              ref={(el) => {
                tabRefs.current[v.id] = el;
              }}
              type="button"
              role="tab"
              aria-selected={on}
              tabIndex={v.id === tabbable ? 0 : -1}
              aria-keyshortcuts="Shift+F10"
              className={`ui-viewtab ui-viewtab-main${on ? " ui-viewtab-on" : ""}`}
              onClick={() => p.onSelect(v.id)}
              onFocus={() => setFocusId(v.id)}
              onKeyDown={(e) => onTabKey(e, i)}
              onDoubleClick={() => setRenaming(v.id)}
              onContextMenu={(e) => {
                e.preventDefault();
                setMenuFor(v.id);
              }}
            >
              {v.layout === "board" && <Icon name="board" size={12} label="Board" />}
              {!v.shared && <Icon name="lock" size={12} label="Personal view" />}
              {v.name}
              {on && p.dirty && <span className="ui-dirty-dot" role="img" aria-label="Changed, not saved" title="Changed, not saved" />}
            </button>
          );
        })}
      </div>
      {activeView && renaming !== activeView.id && (
        <button
          ref={moreRef}
          type="button"
          className="ui-viewtab-more"
          aria-label={`${activeView.name}: view menu`}
          aria-haspopup="menu"
          aria-expanded={menuFor === activeView.id}
          onClick={() => setMenuFor(activeView.id)}
        >
          <Icon name="more-vertical" size={14} />
        </button>
      )}
      {creating ? (
        <InlineName
          initial=""
          label="New view name"
          onDone={(name) => {
            setCreating(false);
            if (name) {
              p.onCreate(name);
            }
          }}
        />
      ) : (
        <button type="button" className="ui-icon-btn" aria-label="New view from the current filters" title="New view from the current filters" onClick={() => setCreating(true)}>
          <Icon name="plus" size={14} />
        </button>
      )}
      {p.dirty && (
        <span className="ui-view-save">
          <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={p.onReset}>
            Reset
          </button>
          <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={p.onSave}>
            Save view
          </button>
        </span>
      )}
      <Menu open={!!menuFor} onClose={() => setMenuFor(null)} anchor={menuAnchor} items={items} label="View menu" />
    </div>
  );
}

function InlineName({ initial, label, onDone }: { initial: string; label: string; onDone: (name: string) => void }) {
  const [text, setText] = useState(initial);
  const done = useRef(false);
  const finish = (v: string) => {
    if (!done.current) {
      done.current = true;
      onDone(v.trim());
    }
  };
  return (
    <input
      className="ui-input ui-inline-name"
      aria-label={label}
      autoFocus
      value={text}
      onChange={(e) => setText(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === "Enter") {
          finish(text);
        } else if (e.key === "Escape") {
          e.stopPropagation();
          finish("");
        }
      }}
      onBlur={() => finish(text)}
    />
  );
}

/** filterSummary: the value part of a chip as text. */
export function filterSummary(col: Column, f: Filter, today: string): string {
  const arity = opArity(f.op);
  if (arity === 0) {
    return "";
  }
  const label = (v: string) => (col.type === "date" && v ? formatDate(v, today) : (col.options?.find((o) => o.value === v)?.label ?? v));
  if (arity === 2) {
    const [a, b] = f.values;
    if (a && b) {
      return `${label(a)} – ${label(b)}`;
    }
    return a ? `from ${label(a)}` : b ? `to ${label(b)}` : "…";
  }
  if (f.values.length === 0) {
    return "…";
  }
  if (arity === "list" && f.values.length > 2) {
    return `${label(f.values[0])}, ${label(f.values[1])} +${f.values.length - 2}`;
  }
  return f.values.map(label).join(", ");
}

export interface FilterBarProps {
  columns: Column[];
  filters: Filter[];
  onChange: (filters: Filter[]) => void;
  today: string;
  /** relationOptions: the records relation columns filter by. */
  relationOptions?: (col: Column) => { value: string; label: string }[];
  addRef?: RefObject<HTMLButtonElement | null>;
}

export function FilterBar({ columns, filters, onChange, today, relationOptions, addRef }: FilterBarProps) {
  const own = useRef<HTMLButtonElement>(null);
  const addBtn = addRef ?? own;
  const [adding, setAdding] = useState(false);
  const [openValue, setOpenValue] = useState<number | null>(null);
  const set = (i: number, f: Filter) => onChange(filters.map((x, j) => (j === i ? f : x)));
  return (
    <div className="ui-filterbar" role="group" aria-label="Filters">
      {filters.map((f, i) => {
        const col = columns.find((c) => c.key === f.field);
        if (!col) {
          return null;
        }
        return (
          <FilterChip
            key={`${f.field}-${i}`}
            col={col}
            columns={columns}
            filter={f}
            today={today}
            openValue={openValue === i}
            onOpenValue={(o) => setOpenValue(o ? i : null)}
            relationOptions={relationOptions}
            onChange={(nf) => set(i, nf)}
            onRemove={() => onChange(filters.filter((_, j) => j !== i))}
          />
        );
      })}
      <button ref={addBtn} type="button" className="ui-btn ui-btn-small ui-btn-ghost" aria-haspopup="dialog" aria-expanded={adding} onClick={() => setAdding(true)}>
        <Icon name="filter" size={14} />
        {filters.length ? "Add filter" : "Filter"}
      </button>
      {filters.length > 0 && (
        <button type="button" className="ui-btn ui-btn-small ui-btn-ghost ui-faint" onClick={() => onChange([])}>
          Clear
        </button>
      )}
      <Popover open={adding} onClose={() => setAdding(false)} anchor={addBtn} label="Filter by field" width={240}>
        <OptionList
          label="Filter by field"
          placeholder="Filter by…"
          options={columns.map((c) => ({ value: c.key, label: c.label }))}
          selected={[]}
          onPick={(key) => {
            const col = columns.find((c) => c.key === key) as Column;
            const op = opsFor(col.type)[0];
            onChange([...filters, { field: key, op, values: [] }]);
            if (opArity(op) !== 0) {
              setOpenValue(filters.length);
            }
          }}
          onClose={() => setAdding(false)}
        />
      </Popover>
    </div>
  );
}

function FilterChip({
  col,
  columns,
  filter,
  today,
  openValue,
  onOpenValue,
  onChange,
  onRemove,
  relationOptions,
}: {
  col: Column;
  columns: Column[];
  filter: Filter;
  today: string;
  openValue: boolean;
  onOpenValue: (open: boolean) => void;
  onChange: (f: Filter) => void;
  onRemove: () => void;
  relationOptions?: (col: Column) => { value: string; label: string }[];
}) {
  const fieldRef = useRef<HTMLButtonElement>(null);
  const opRef = useRef<HTMLButtonElement>(null);
  const valRef = useRef<HTMLButtonElement>(null);
  const [fieldOpen, setFieldOpen] = useState(false);
  const [opOpen, setOpOpen] = useState(false);
  const arity = opArity(filter.op);
  const summary = filterSummary(col, filter, today);
  const opItems: MenuItem[] = opsFor(col.type).map((op) => ({
    id: op,
    label: OP_LABEL[op],
    checked: op === filter.op,
    run: () => {
      const a = opArity(op);
      onChange({ ...filter, op, values: a === 0 ? [] : a === opArity(filter.op) ? filter.values : [] });
      if (a !== 0) {
        onOpenValue(true);
      }
    },
  }));
  const fieldItems: MenuItem[] = columns.map((c) => ({
    id: c.key,
    label: c.label,
    icon: FIELD_TYPE_ICON[c.type],
    checked: c.key === col.key,
    run: () => onChange({ field: c.key, op: opsFor(c.type)[0], values: [] }),
  }));
  return (
    <span className="ui-filterchip">
      <button ref={fieldRef} type="button" className="ui-fc-part ui-fc-field" aria-haspopup="menu" onClick={() => setFieldOpen(true)}>
        {col.label}
      </button>
      <button ref={opRef} type="button" className="ui-fc-part ui-fc-op" aria-haspopup="menu" onClick={() => setOpOpen(true)}>
        {OP_LABEL[filter.op]}
      </button>
      {arity !== 0 && (
        <button ref={valRef} type="button" className="ui-fc-part ui-fc-value" aria-haspopup="dialog" aria-expanded={openValue} onClick={() => onOpenValue(true)}>
          {summary}
        </button>
      )}
      <button type="button" className="ui-fc-part ui-fc-x" aria-label={`Remove filter ${col.label} ${OP_LABEL[filter.op]} ${summary}`.trim()} onClick={onRemove}>
        <Icon name="x" size={12} />
      </button>
      <Menu open={fieldOpen} onClose={() => setFieldOpen(false)} anchor={fieldRef} items={fieldItems} label="Field" />
      <Menu open={opOpen} onClose={() => setOpOpen(false)} anchor={opRef} items={opItems} label="Operator" />
      <Popover open={openValue && arity !== 0} onClose={() => onOpenValue(false)} anchor={valRef.current ? valRef : opRef} label={`${col.label} ${OP_LABEL[filter.op]}`} width={col.type === "date" ? 280 : 260}>
        <FilterValueEditor col={col} filter={filter} today={today} onChange={onChange} onClose={() => onOpenValue(false)} relationOptions={relationOptions} />
      </Popover>
    </span>
  );
}

function FilterValueEditor({ col, filter, today, onChange, onClose, relationOptions }: { col: Column; filter: Filter; today: string; onChange: (f: Filter) => void; onClose: () => void; relationOptions?: (col: Column) => { value: string; label: string }[] }) {
  const arity = opArity(filter.op);
  const [which, setWhich] = useState(0);
  if (arity === "list") {
    const options = col.type === "company" || col.type === "person" ? (relationOptions?.(col) ?? []) : (col.options ?? []);
    return (
      <OptionList
        label={`${col.label} values`}
        options={options}
        selected={filter.values}
        multi
        onPick={(v) => onChange({ ...filter, values: filter.values.includes(v) ? filter.values.filter((x) => x !== v) : [...filter.values, v] })}
        onClose={onClose}
      />
    );
  }
  if (col.type === "date") {
    return (
      <div>
        {arity === 2 && (
          <div className="ui-seg" role="group" aria-label="Range end">
            <button type="button" className={which === 0 ? "ui-seg-on" : ""} aria-pressed={which === 0} onClick={() => setWhich(0)}>
              From {filter.values[0] ? formatDate(filter.values[0], today) : "…"}
            </button>
            <button type="button" className={which === 1 ? "ui-seg-on" : ""} aria-pressed={which === 1} onClick={() => setWhich(1)}>
              To {filter.values[1] ? formatDate(filter.values[1], today) : "…"}
            </button>
          </div>
        )}
        <DateCalendar
          key={which}
          label={`${col.label} ${which === 0 ? "from" : "to"}`}
          value={filter.values[which] || null}
          today={today}
          onPick={(iso) => {
            const values = [...filter.values];
            values[which] = iso ?? "";
            onChange({ ...filter, values });
            if (arity === 2 && which === 0) {
              setWhich(1);
            }
          }}
          onClose={arity === 2 && which === 0 ? undefined : onClose}
        />
      </div>
    );
  }
  const numeric = ["number", "money", "percent"].includes(col.type);
  return (
    <form
      className="ui-filter-form"
      onSubmit={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      {Array.from({ length: arity as number }, (_, i) => (
        <input
          key={i}
          className={`ui-input${numeric ? " ui-tnum" : ""}`}
          autoFocus={i === 0}
          data-autofocus={i === 0 ? true : undefined}
          aria-label={arity === 2 ? (i === 0 ? "From" : "To") : `${col.label} value`}
          placeholder={arity === 2 ? (i === 0 ? "From" : "To") : "Value"}
          inputMode={numeric ? "decimal" : undefined}
          value={filter.values[i] ?? ""}
          onChange={(e) => {
            const values = [...filter.values];
            values[i] = e.target.value;
            onChange({ ...filter, values });
          }}
        />
      ))}
      <button type="submit" className="ui-btn ui-btn-small ui-btn-primary">
        Apply
      </button>
    </form>
  );
}

export interface ColumnChooserProps {
  columns: Column[];
  visible: string[];
  onChange: (visible: string[]) => void;
  /** pinned: the name column, always first and always shown. */
  pinned?: string;
}

/** ColumnChooser: the Fields popover body. */
export function ColumnChooser({ columns, visible, onChange, pinned }: ColumnChooserProps) {
  const [q, setQ] = useState("");
  const list = useRef<HTMLDivElement>(null);
  const match = (c: Column) => c.label.toLowerCase().includes(q.trim().toLowerCase());
  const shown = visible.map((k) => columns.find((c) => c.key === k)).filter((c): c is Column => !!c);
  const hidden = columns.filter((c) => !visible.includes(c.key));
  const movable = shown.filter((c) => c.key !== pinned);
  const drag = useDrag({
    getTargets: (item) => measureTargets(list.current, item, "y"),
    onDrop: (item, hit) => {
      if (!hit) {
        return;
      }
      const keys = movable.map((c) => c.key);
      const next = reorder(keys, keys.indexOf(item), hit.index);
      onChange(pinned && visible.includes(pinned) ? [pinned, ...next] : next);
    },
  });
  const move = (key: string, delta: number) => {
    const keys = movable.map((c) => c.key);
    const i = keys.indexOf(key);
    const j = Math.max(0, Math.min(keys.length - 1, i + delta));
    const next = reorder(keys, i, j);
    onChange(pinned && visible.includes(pinned) ? [pinned, ...next] : next);
  };
  const row = (c: Column, on: boolean): ReactNode => (
    <div key={c.key} className={`ui-colrow${drag.state?.item === c.key ? " ui-dragging-src" : ""}`} data-drag-id={on && c.key !== pinned ? c.key : undefined}>
      {on && c.key !== pinned ? (
        <span className="ui-drag-handle" aria-hidden="true" {...drag.handleProps(c.key)}>
          <Icon name="drag" size={14} />
        </span>
      ) : (
        <span className="ui-drag-handle ui-drag-off" aria-hidden="true" />
      )}
      <label className="ui-colrow-label">
        <input
          type="checkbox"
          checked={on}
          disabled={c.key === pinned}
          title={c.key === pinned ? "The name column is always shown." : undefined}
          onChange={() => onChange(on ? visible.filter((k) => k !== c.key) : [...visible, c.key])}
          onKeyDown={(e) => {
            if (on && e.altKey && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
              e.preventDefault();
              move(c.key, e.key === "ArrowUp" ? -1 : 1);
            }
          }}
          aria-keyshortcuts={on ? "Alt+ArrowUp Alt+ArrowDown" : undefined}
        />
        <Icon name={FIELD_TYPE_ICON[c.type]} size={14} className="ui-faint" />
        {c.label}
      </label>
    </div>
  );
  return (
    <div className="ui-colchooser">
      <input className="ui-input" aria-label="Search fields" placeholder="Search fields" value={q} onChange={(e) => setQ(e.target.value)} data-autofocus />
      <div ref={list} data-drop-id="visible" className="ui-collist" aria-label="Shown fields">
        {shown.filter(match).map((c) => row(c, true))}
      </div>
      {hidden.filter(match).length > 0 && (
        <>
          <div className="ui-micro ui-colsep">Hidden</div>
          <div className="ui-collist" aria-label="Hidden fields">
            {hidden.filter(match).map((c) => row(c, false))}
          </div>
        </>
      )}
      {drag.state && (
        <div className="ui-drag-ghost ui-colrow" style={{ left: drag.state.point.x - drag.state.offset.x, top: drag.state.point.y - drag.state.offset.y, width: drag.state.size.w }}>
          <Chip>{columns.find((c) => c.key === drag.state?.item)?.label}</Chip>
        </div>
      )}
    </div>
  );
}
