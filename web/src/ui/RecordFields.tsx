// RecordFields: the field column of a record (crm-ux.md 6.1–6.5). Key facts
// on top, then the layout's sections; every field edits in place; the layout
// is edited on the card itself: drag fields and sections by their handles
// (or ⌥↑/⌥↓ and ⌥⇧↑/⌥⇧↓ from the keyboard), rename, collapse, hide empty
// fields, add and delete sections, hide and show fields, add a field by
// typing its name; a search over every field, hidden ones included.

import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import { FieldEditor, FieldView } from "./FieldEditor";
import { isEmpty, TYPE_LABEL, displayText, type FieldEnv } from "./fields";
import { FIELD_TYPE_ICON, Icon } from "./icons";
import { addField, addSection, deleteSection, hiddenFields, hopField, hideField, moveField, moveSection, nudgeField, optionsFromText, renameSection, showField, toggleCollapsed, type NewField } from "./layout";
import { MoneyInput } from "./MoneyInput";
import { Menu, Popover, Tooltip, type MenuItem } from "./Overlay";
import { Chip } from "./primitives";
import { useShortcut } from "./Shortcuts";
import { useToast } from "./Toast";
import { FIELD_TYPES, HUES, type FieldDef, type FieldEntity, type FieldType, type FieldValue, type Layout, type Money, type Option } from "./types";
import { measureTargets, useDrag } from "./useDrag";

export interface RecordFieldsProps {
  entity: FieldEntity;
  layout: Layout;
  /** defs: every field the layout can name, builtins included. */
  defs: FieldDef[];
  values: Record<string, FieldValue>;
  env: FieldEnv;
  canEdit: boolean;
  /** canEditLayout: editors and admins; viewers see no handles. */
  canEditLayout: boolean;
  onChange: (key: string, value: FieldValue) => void | Promise<void>;
  onLayoutChange: (layout: Layout) => void;
  /** onAddField stores a new field definition together with the layout. */
  onAddField: (def: FieldDef, layout: Layout) => void | Promise<void>;
  onCreateOption?: (key: string, label: string) => Option;
  keyFacts?: string[];
  /** keyFactsAction: a control in the Key facts header (choose them). */
  keyFactsAction?: ReactNode;
  /** readOnly: fields shown but not edited here, each with the hint that
   *  says where its value comes from or where it changes. */
  readOnly?: Record<string, string>;
  /** noSearch: no field search (a second RecordFields on the same record,
   *  such as the key facts above the sections). */
  noSearch?: boolean;
  /** edit opens a field's editor from outside (the record's O, A and E
   *  keys); n changes on every request. */
  edit?: { key: string; n: number } | null;
}

/** rowHelp: what a screen reader says after a field row's name. */
export function rowHelp(editable: boolean, layout: boolean, readOnly?: string): string | undefined {
  const parts: string[] = [];
  if (readOnly) {
    parts.push(readOnly);
  } else if (editable) {
    parts.push("Enter edits the value.");
  }
  if (layout) {
    parts.push("Shift F10 opens the field menu, Alt with an arrow moves the field.");
  }
  return parts.length ? parts.join(" ") : undefined;
}

export function RecordFields(p: RecordFieldsProps) {
  const toastApi = useToast();
  const defs = useMemo(() => new Map(p.defs.map((d) => [d.key, d])), [p.defs]);
  const [editing, setEditing] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const [searching, setSearching] = useState(false);
  const [hideEmpty, setHideEmpty] = useState<Record<number, boolean>>({});
  const [showEmpty, setShowEmpty] = useState<Record<number, boolean>>({});
  const [renaming, setRenaming] = useState<number | null>(null);
  const [menu, setMenu] = useState<{ kind: "section"; i: number } | { kind: "field"; key: string } | null>(null);
  const [adding, setAdding] = useState<number | null>(null);
  const [failed, setFailed] = useState<Record<string, string>>({});
  const rootRef = useRef<HTMLDivElement>(null);
  const rowRefs = useRef<Map<string, HTMLDivElement>>(new Map());
  const sectionMenuRefs = useRef<Map<number, HTMLButtonElement>>(new Map());
  const fieldMenuRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
  const addRefs = useRef<Map<number, HTMLButtonElement>>(new Map());
  const [overrides, setOverrides] = useState<Record<string, FieldValue>>({});
  const values = { ...p.values, ...overrides };
  useShortcut("mod+shift+f", () => setSearching(true), { label: "Search the record's fields", group: "Record", allowInInput: true, enabled: !p.noSearch });

  const changeLayout = (next: Layout, label: string) => {
    const before = p.layout;
    p.onLayoutChange(next);
    toastApi.change(`${label} · Layout updated for everyone`, () => p.onLayoutChange(before));
  };

  const save = async (key: string, v: FieldValue) => {
    setEditing(null);
    const old = p.values[key];
    if (JSON.stringify(old ?? null) === JSON.stringify(v ?? null)) {
      return;
    }
    setOverrides((o) => ({ ...o, [key]: v }));
    setFailed(({ [key]: _, ...rest }) => rest);
    try {
      await p.onChange(key, v);
      toastApi.change(`${defs.get(key)?.label ?? key} changed`, () => p.onChange(key, old), { toast: false });
    } catch (err) {
      const reason = err instanceof Error ? err.message : String(err);
      setFailed((f) => ({ ...f, [key]: reason }));
      toastApi.toast({ text: `${defs.get(key)?.label ?? key} was not saved: ${reason}`, tone: "error", actions: [{ label: "Retry", run: () => void save(key, v) }] });
    } finally {
      setOverrides(({ [key]: _, ...rest }) => rest);
    }
  };

  // field drag: targets are section bodies; items are field rows
  const fieldDrag = useDrag({
    getTargets: (item) => measureTargets(rootRef.current, item, "y", "data-drop-section", "data-drag-id"),
    onDrop: (item, hit) => {
      if (!hit) {
        return;
      }
      const section = Number(hit.target);
      changeLayout(moveField(p.layout, item, section, hit.index), `${defs.get(item)?.label ?? item} moved`);
    },
  });
  // section drag: one target (the column), items are the sections
  const sectionDrag = useDrag({
    getTargets: (item) => measureTargets(rootRef.current, item, "y", "data-drop-sections", "data-drag-section"),
    onDrop: (item, hit) => {
      if (!hit) {
        return;
      }
      const from = Number(item.replace("section-", ""));
      changeLayout(moveSection(p.layout, from, hit.index), `Section “${p.layout.sections[from]?.title}” moved`);
    },
  });

  const q = query.trim().toLowerCase();
  const matches = (key: string) => {
    if (!q) {
      return true;
    }
    const d = defs.get(key);
    return (d?.label ?? key).toLowerCase().includes(q) || displayText(d ?? { type: "text" }, values[key], p.env).toLowerCase().includes(q);
  };

  const onRowKey = (e: KeyboardEvent<HTMLDivElement>, key: string) => {
    if (editing) {
      return;
    }
    if (p.canEditLayout && e.altKey && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
      e.preventDefault();
      const delta = e.key === "ArrowUp" ? -1 : 1;
      const next = e.shiftKey ? hopField(p.layout, key, delta) : nudgeField(p.layout, key, delta);
      if (next !== p.layout) {
        changeLayout(next, `${defs.get(key)?.label ?? key} moved`);
        requestAnimationFrame(() => rowRefs.current.get(key)?.focus());
      }
      return;
    }
    if (p.canEditLayout && ((e.key === "F10" && e.shiftKey) || e.key === "ContextMenu")) {
      e.preventDefault();
      setMenu({ kind: "field", key });
      return;
    }
    if (e.target !== e.currentTarget) {
      // keys from the row's own buttons stay theirs
      return;
    }
    if ((e.key === "Enter" || e.key === "e") && p.canEdit) {
      e.preventDefault();
      startEdit(key);
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const rows = Array.from(rootRef.current?.querySelectorAll<HTMLElement>("[data-field-row]") ?? []);
      const i = rows.indexOf(e.currentTarget);
      rows[i + (e.key === "ArrowDown" ? 1 : -1)]?.focus();
    }
  };

  const startEdit = (key: string) => {
    const d = defs.get(key);
    if (!d || !p.canEdit) {
      return;
    }
    if (p.readOnly?.[key]) {
      toastApi.toast({ text: p.readOnly[key], ms: 4000 });
      return;
    }
    if (d.type === "checkbox") {
      void save(key, !values[key]);
      return;
    }
    setEditing(key);
  };

  useEffect(() => {
    if (!p.edit) {
      return;
    }
    const row = rowRefs.current.get(p.edit.key);
    row?.scrollIntoView?.({ block: "nearest" });
    row?.focus({ preventScroll: true });
    startEdit(p.edit.key);
  }, [p.edit?.n]);

  const fieldRow = (key: string, opts: { draggable: boolean }): ReactNode => {
    const d = defs.get(key);
    if (!d) {
      return null;
    }
    const v = values[key];
    const isEditing = editing === key;
    const ro = p.readOnly?.[key];
    const anchor = { current: rowRefs.current.get(key) ?? null };
    return (
      <div
        key={key}
        ref={(el) => {
          if (el) rowRefs.current.set(key, el);
          else rowRefs.current.delete(key);
        }}
        data-drag-id={opts.draggable ? key : undefined}
        data-field-row=""
        tabIndex={0}
        role="group"
        aria-label={`${d.label}: ${displayText(d, v, p.env) || "empty"}`}
        aria-description={rowHelp(p.canEdit && !ro, !!p.canEditLayout, ro)}
        aria-keyshortcuts={[p.canEdit && !ro ? "Enter" : "", p.canEditLayout ? "Shift+F10 Alt+ArrowUp Alt+ArrowDown" : ""].filter(Boolean).join(" ") || undefined}
        className={`ui-frow${fieldDrag.state?.item === key ? " ui-dragging-src" : ""}${failed[key] ? " ui-frow-error" : ""}${p.canEdit && !ro ? " ui-frow-editable" : ""}${ro ? " ui-frow-ro" : ""}`}
        title={ro}
        onKeyDown={(e) => onRowKey(e, key)}
        onClick={() => !isEditing && startEdit(key)}
      >
        {p.canEditLayout && opts.draggable ? (
          <span className="ui-drag-handle" aria-hidden="true" title="Drag to move" {...fieldDrag.handleProps(key)} onClick={(e) => e.stopPropagation()}>
            <Icon name="drag" size={14} />
          </span>
        ) : (
          <span className="ui-drag-handle ui-drag-off" />
        )}
        <span className="ui-frow-label" title={d.help ?? d.label}>
          {d.label}
          {d.required && <span className="ui-required" aria-label="required"> *</span>}
        </span>
        <span className="ui-frow-value">
          {isEditing && d.type === "money" ? (
            <span onClick={(e) => e.stopPropagation()}>
              <MoneyInput
                label={d.label}
                autoFocus
                value={(v as Money | null) ?? { amount: null, currency: p.env.currency }}
                onChange={(m) => void save(key, m.amount === null ? null : m)}
                onCancel={() => setEditing(null)}
              />
            </span>
          ) : isEditing ? (
            <>
              {["select", "multiselect", "company", "person", "date"].includes(d.type) && <FieldView def={d} value={v} env={p.env} />}
              <span onClick={(e) => e.stopPropagation()}>
                <FieldEditor
                  def={d}
                  value={v}
                  env={p.env}
                  anchor={anchor}
                  onCommit={(nv) => {
                    void save(key, nv);
                    requestAnimationFrame(() => rowRefs.current.get(key)?.focus());
                  }}
                  onCancel={() => {
                    setEditing(null);
                    requestAnimationFrame(() => rowRefs.current.get(key)?.focus());
                  }}
                  onCreateOption={p.onCreateOption ? (label) => p.onCreateOption!(key, label) : undefined}
                />
              </span>
            </>
          ) : isEmpty(v) && d.type !== "checkbox" ? (
            <span className="ui-faint">{p.canEdit && !ro ? "+ Add" : "—"}</span>
          ) : (
            <FieldView def={d} value={v} env={p.env} relative={false} />
          )}
        </span>
        {p.canEditLayout && (
          <button
            ref={(el) => {
              if (el) fieldMenuRefs.current.set(key, el);
            }}
            type="button"
            className="ui-frow-more"
            tabIndex={-1}
            aria-label={`${d.label}: field menu`}
            aria-haspopup="menu"
            onKeyDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              e.stopPropagation();
              setMenu({ kind: "field", key });
            }}
          >
            <Icon name="more" size={14} />
          </button>
        )}
      </div>
    );
  };

  const keyFacts = (p.keyFacts ?? []).filter((k) => defs.has(k));
  const hidden = hiddenFields(p.layout);

  const sectionItems = (i: number): MenuItem[] => {
    const s = p.layout.sections[i];
    return [
      { id: "rename", label: "Rename", icon: "edit", run: () => setRenaming(i) },
      { id: "collapse", label: s.collapsed ? "Expand by default" : "Collapse by default", icon: s.collapsed ? "chevron-down" : "chevron-right", run: () => changeLayout(toggleCollapsed(p.layout, i), `Section “${s.title}” ${s.collapsed ? "expanded" : "collapsed"}`) },
      { id: "empty", label: hideEmpty[i] ? "Show empty fields" : "Hide empty fields", icon: hideEmpty[i] ? "eye" : "eye-off", run: () => setHideEmpty((h) => ({ ...h, [i]: !h[i] })) },
      { id: "up", label: "Move section up", icon: "arrow-up", disabled: i === 0, run: () => changeLayout(moveSection(p.layout, i, i - 1), `Section “${s.title}” moved`) },
      { id: "down", label: "Move section down", icon: "arrow-down", disabled: i === p.layout.sections.length - 1, run: () => changeLayout(moveSection(p.layout, i, i + 1), `Section “${s.title}” moved`) },
      { id: "add", label: "Add section below", icon: "plus", run: () => changeLayout(addSection(p.layout, i + 1, "New section"), "Section added") },
      { id: "sep", label: "", divider: true },
      {
        id: "delete",
        label: "Delete section",
        icon: "trash",
        danger: true,
        disabled: p.layout.sections.length < 2,
        hint: p.layout.sections.length < 2 ? "A card keeps at least one section." : undefined,
        run: () => changeLayout(deleteSection(p.layout, i), `Section “${s.title}” deleted, its fields moved ${i === 0 ? "down" : "up"}`),
      },
    ];
  };

  const fieldItems = (key: string): MenuItem[] => {
    const d = defs.get(key);
    return [
      { id: "edit", label: "Edit value", icon: "edit", disabled: !p.canEdit || !!p.readOnly?.[key], hint: p.readOnly?.[key], run: () => startEdit(key) },
      { id: "copy", label: "Copy value", icon: "copy", run: () => void navigator.clipboard?.writeText(displayText(d ?? { type: "text" }, values[key], p.env)) },
      {
        id: "move",
        label: "Move to section",
        icon: "arrow-right",
        items: p.layout.sections.map((s, i) => ({ id: `s${i}`, label: s.title, run: () => changeLayout(moveField(p.layout, key, i, s.fields.length), `${d?.label ?? key} moved to ${s.title}`) })),
      },
      {
        id: "up",
        label: "Move up",
        icon: "arrow-up",
        shortcut: "alt+up",
        disabled: nudgeField(p.layout, key, -1) === p.layout,
        run: () => {
          changeLayout(nudgeField(p.layout, key, -1), `${d?.label ?? key} moved`);
          requestAnimationFrame(() => rowRefs.current.get(key)?.focus());
        },
      },
      {
        id: "down",
        label: "Move down",
        icon: "arrow-down",
        shortcut: "alt+down",
        disabled: nudgeField(p.layout, key, 1) === p.layout,
        run: () => {
          changeLayout(nudgeField(p.layout, key, 1), `${d?.label ?? key} moved`);
          requestAnimationFrame(() => rowRefs.current.get(key)?.focus());
        },
      },
      { id: "hide", label: "Hide from layout", icon: "eye-off", run: () => changeLayout(hideField(p.layout, key), `${d?.label ?? key} hidden`) },
    ];
  };

  return (
    <div ref={rootRef} className="ui-fields" aria-label="Fields">
      {!p.noSearch && (
        <div className="ui-fields-search">
          {searching ? (
            <label className="ui-search-inline">
              <Icon name="search" size={14} />
              <input
                className="ui-input ui-input-bare"
                autoFocus
                aria-label="Search fields"
                placeholder="Search fields and values"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Escape") {
                    e.stopPropagation();
                    setQuery("");
                    setSearching(false);
                  }
                }}
              />
            </label>
          ) : (
            <Tooltip label="Search fields" shortcut="mod+shift+f">
              <button type="button" className="ui-icon-btn" aria-label="Search fields" onClick={() => setSearching(true)}>
                <Icon name="search" size={14} />
              </button>
            </Tooltip>
          )}
        </div>
      )}
      {keyFacts.length > 0 && !q && (
        <section className="ui-fsection ui-keyfacts" aria-label="Key facts">
          <div className="ui-keyfacts-head">
            <h3 className="ui-micro">Key facts</h3>
            {p.keyFactsAction}
          </div>
          {keyFacts.map((k) => fieldRow(k, { draggable: false }))}
        </section>
      )}
      <div data-drop-sections="all">
        {p.layout.sections.map((s, i) => {
          const empties = s.fields.filter((k) => isEmpty(values[k]) && defs.get(k)?.type !== "checkbox");
          const rows = s.fields.filter((k) => !keyFacts.includes(k) || !!q).filter(matches);
          const visible = hideEmpty[i] && !showEmpty[i] && !q ? rows.filter((k) => !empties.includes(k)) : rows;
          const open = !s.collapsed || !!q || !!fieldDrag.state;
          if (q && rows.length === 0) {
            return null;
          }
          return (
            <section key={`${s.title}-${i}`} className={`ui-fsection${sectionDrag.state?.item === `section-${i}` ? " ui-dragging-src" : ""}`} data-drag-section={`section-${i}`} aria-label={s.title}>
              <div className="ui-fsection-head">
                {p.canEditLayout && (
                  <span className="ui-drag-handle" aria-hidden="true" title="Drag to move the section" {...sectionDrag.handleProps(`section-${i}`)}>
                    <Icon name="drag" size={14} />
                  </span>
                )}
                <button type="button" className="ui-fsection-toggle" aria-expanded={open} aria-label={s.title} onClick={() => p.canEditLayout && changeLayout(toggleCollapsed(p.layout, i), `Section “${s.title}” ${s.collapsed ? "expanded" : "collapsed"}`)}>
                  <Icon name={open ? "chevron-down" : "chevron-right"} size={14} />
                </button>
                {renaming === i ? (
                  <input
                    className="ui-input ui-inline-name"
                    autoFocus
                    aria-label="Section name"
                    defaultValue={s.title}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        const t = e.currentTarget.value.trim();
                        setRenaming(null);
                        if (t && t !== s.title) {
                          changeLayout(renameSection(p.layout, i, t), `Section renamed to “${t}”`);
                        }
                      } else if (e.key === "Escape") {
                        e.stopPropagation();
                        setRenaming(null);
                      }
                    }}
                    onBlur={(e) => {
                      const t = e.currentTarget.value.trim();
                      setRenaming(null);
                      if (t && t !== s.title) {
                        changeLayout(renameSection(p.layout, i, t), `Section renamed to “${t}”`);
                      }
                    }}
                  />
                ) : (
                  <h3 className="ui-micro ui-fsection-title" onDoubleClick={() => p.canEditLayout && setRenaming(i)}>
                    {s.title}
                    {!open && <span className="ui-faint"> ({s.fields.length} fields)</span>}
                  </h3>
                )}
                {p.canEditLayout && (
                  <button
                    ref={(el) => {
                      if (el) sectionMenuRefs.current.set(i, el);
                    }}
                    type="button"
                    className="ui-icon-btn ui-fsection-more"
                    aria-label={`${s.title}: section menu`}
                    aria-haspopup="menu"
                    onClick={() => setMenu({ kind: "section", i })}
                  >
                    <Icon name="more" size={14} />
                  </button>
                )}
              </div>
              {open && (
                <div className="ui-fsection-body" data-drop-section={String(i)}>
                  {visible.map((k) => fieldRow(k, { draggable: !q }))}
                  {visible.length === 0 && fieldDrag.state && <div className="ui-bcol-empty">Drop fields here</div>}
                  {hideEmpty[i] && !q && empties.length > 0 && (
                    <button type="button" className="ui-link-btn" onClick={() => setShowEmpty((x) => ({ ...x, [i]: !x[i] }))}>
                      {showEmpty[i] ? "Hide empty fields" : `Show ${empties.length} empty`}
                    </button>
                  )}
                  {p.canEditLayout && !q && (
                    <>
                      <button
                        ref={(el) => {
                          if (el) addRefs.current.set(i, el);
                        }}
                        type="button"
                        className="ui-link-btn ui-add-field"
                        aria-haspopup="dialog"
                        aria-expanded={adding === i}
                        onClick={() => setAdding(i)}
                      >
                        <Icon name="plus" size={14} />
                        Add field
                      </button>
                      <Popover open={adding === i} onClose={() => setAdding(null)} anchor={{ current: addRefs.current.get(i) ?? null }} label={`New field on ${p.entity}`} width={340}>
                        <AddFieldForm
                          entity={p.entity}
                          sections={p.layout.sections.map((x) => x.title)}
                          section={i}
                          onCancel={() => setAdding(null)}
                          onCreate={async (nf) => {
                            const { layout, def } = addField(p.layout, p.defs, p.entity, nf);
                            setAdding(null);
                            try {
                              await p.onAddField(def, layout);
                              toastApi.toast({ text: `Field “${def.label}” added for everyone.`, tone: "success" });
                              requestAnimationFrame(() => startEditAfterAdd(def));
                            } catch (err) {
                              toastApi.toast({ text: `The field was not added: ${err instanceof Error ? err.message : String(err)}`, tone: "error" });
                            }
                          }}
                        />
                      </Popover>
                    </>
                  )}
                </div>
              )}
            </section>
          );
        })}
      </div>
      {(q ? hidden.filter(matches) : hidden).length > 0 && (
        <details className="ui-fsection ui-hidden-fields" open={!!q}>
          <summary className="ui-micro">Hidden ({hidden.length})</summary>
          {(q ? hidden.filter(matches) : hidden).map((k) => (
            <div key={k} className="ui-frow ui-frow-hidden">
              <span className="ui-drag-handle ui-drag-off" />
              <span className="ui-frow-label">{defs.get(k)?.label ?? k}</span>
              <span className="ui-frow-value">
                <FieldView def={defs.get(k) ?? { type: "text", label: k }} value={values[k]} env={p.env} relative={false} />
              </span>
              {p.canEditLayout && (
                <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" onClick={() => changeLayout(showField(p.layout, k), `${defs.get(k)?.label ?? k} shown`)}>
                  Show in layout
                </button>
              )}
            </div>
          ))}
        </details>
      )}
      {fieldDrag.state && (
        <div className="ui-drag-ghost ui-frow ui-frow-ghost" style={{ left: fieldDrag.state.point.x - fieldDrag.state.offset.x, top: fieldDrag.state.point.y - fieldDrag.state.offset.y, width: fieldDrag.state.size.w }}>
          <Icon name="drag" size={14} />
          {defs.get(fieldDrag.state.item)?.label}
        </div>
      )}
      {sectionDrag.state && (
        <div className="ui-drag-ghost ui-fsection-ghost" style={{ left: sectionDrag.state.point.x - sectionDrag.state.offset.x, top: sectionDrag.state.point.y - sectionDrag.state.offset.y, width: sectionDrag.state.size.w }}>
          {p.layout.sections[Number(sectionDrag.state.item.replace("section-", ""))]?.title}
        </div>
      )}
      {menu?.kind === "section" && <Menu open onClose={() => setMenu(null)} anchor={{ current: sectionMenuRefs.current.get(menu.i) ?? null }} items={sectionItems(menu.i)} label="Section menu" />}
      {menu?.kind === "field" && (
        <Menu
          open
          onClose={() => {
            const key = menu.key;
            setMenu(null);
            // the menu button is not a tab stop: focus goes back to its row
            requestAnimationFrame(() => {
              if (document.activeElement === fieldMenuRefs.current.get(key) || document.activeElement === document.body) {
                rowRefs.current.get(key)?.focus();
              }
            });
          }}
          anchor={{ current: fieldMenuRefs.current.get(menu.key) ?? null }} items={fieldItems(menu.key)}
          label="Field menu"
        />
      )}
    </div>
  );

  function startEditAfterAdd(def: FieldDef) {
    if (def.type === "checkbox") {
      return;
    }
    setEditing(def.key);
  }
}

export interface AddFieldFormProps {
  entity: FieldEntity;
  sections: string[];
  section: number;
  onCreate: (nf: NewField) => void;
  onCancel: () => void;
}

/** AddFieldForm: "type the name, press Enter" creates a text field at once;
 *  the type list filters by typing; selects take options one by one or as
 *  pasted lines (crm-ux.md 6.5). */
export function AddFieldForm({ entity, sections, section, onCreate, onCancel }: AddFieldFormProps) {
  const [label, setLabel] = useState("");
  const [type, setType] = useState<FieldType>("text");
  const [typeQuery, setTypeQuery] = useState("");
  const [typesOpen, setTypesOpen] = useState(false);
  const [options, setOptions] = useState<Option[]>([]);
  const [optText, setOptText] = useState("");
  const [sec, setSec] = useState(section);
  const [help, setHelp] = useState("");
  const [required, setRequired] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const typeBtn = useRef<HTMLButtonElement>(null);
  const typeLabelId = useId();
  const choice = type === "select" || type === "multiselect";
  const types = FIELD_TYPES.filter((t) => TYPE_LABEL[t].toLowerCase().includes(typeQuery.trim().toLowerCase()));

  const create = () => {
    if (!label.trim()) {
      setError("A field needs a name.");
      return;
    }
    if (choice && options.length === 0) {
      setError("Add at least one option, or paste several lines.");
      return;
    }
    onCreate({ label: label.trim(), type, options: choice ? options : undefined, help, required, section: sec });
  };

  return (
    <form
      className="ui-addfield"
      onSubmit={(e) => {
        e.preventDefault();
        create();
      }}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation();
          onCancel();
        }
      }}
    >
      <h3 className="ui-h3">New field on {entity}</h3>
      <label className="ui-form-row">
        <span>Name</span>
        <input className="ui-input" data-autofocus autoFocus value={label} onChange={(e) => { setLabel(e.target.value); setError(null); }} placeholder="Contract signed by" aria-invalid={!!error && !label.trim()} />
      </label>
      <div className="ui-form-row">
        <span id={typeLabelId}>Type</span>
        <button ref={typeBtn} type="button" className="ui-select-trigger" aria-labelledby={typeLabelId} aria-haspopup="listbox" aria-expanded={typesOpen} onClick={() => setTypesOpen(true)}>
          <Icon name={FIELD_TYPE_ICON[type]} size={14} />
          {TYPE_LABEL[type]}
          <Icon name="chevron-down" size={14} className="ui-select-caret" />
        </button>
        <Popover open={typesOpen} onClose={() => setTypesOpen(false)} anchor={typeBtn} label="Field type" width={220}>
          <div className="ui-optlist">
            <input className="ui-input ui-optlist-search" data-autofocus aria-label="Filter types" placeholder="Filter types" value={typeQuery} onChange={(e) => setTypeQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && types[0]) {
                  e.preventDefault();
                  setType(types[0]);
                  setTypesOpen(false);
                }
              }}
            />
            <div role="listbox" aria-label="Field type" className="ui-optlist-items">
              {types.map((t) => (
                <div key={t} role="option" aria-selected={t === type} tabIndex={-1} className={`ui-opt${t === type ? " ui-opt-active" : ""}`} onClick={() => { setType(t); setTypesOpen(false); }}>
                  <Icon name={FIELD_TYPE_ICON[t]} size={14} />
                  {TYPE_LABEL[t]}
                </div>
              ))}
            </div>
          </div>
        </Popover>
      </div>
      {choice && (
        <div className="ui-form-row ui-form-options">
          <span>Options</span>
          <div className="ui-chips">
            {options.map((o, i) => (
              <Chip
                key={o.value}
                hue={o.color}
                onClick={() => setOptions(options.map((x, j) => (j === i ? { ...x, color: HUES[(HUES.indexOf((x.color as (typeof HUES)[number]) ?? "gray") + 1) % HUES.length] } : x)))}
                onRemove={() => setOptions(options.filter((_, j) => j !== i))}
                removeLabel={`Remove option ${o.label}`}
                title="Click to change the colour"
              >
                {o.label}
              </Chip>
            ))}
            <textarea
              className="ui-input ui-opt-input"
              rows={1}
              aria-label="Add option (paste lines to add many)"
              placeholder="+ Add option (paste lines to add many)"
              value={optText}
              onChange={(e) => {
                const v = e.target.value;
                if (v.includes("\n")) {
                  setOptions(optionsFromText(v, options));
                  setOptText("");
                } else {
                  setOptText(v);
                }
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  if (optText.trim()) {
                    setOptions(optionsFromText(optText, options));
                    setOptText("");
                  }
                }
              }}
            />
          </div>
        </div>
      )}
      <label className="ui-form-row">
        <span>Section</span>
        <select className="ui-input" value={sec} onChange={(e) => setSec(Number(e.target.value))}>
          {sections.map((s, i) => (
            <option key={`${s}-${i}`} value={i}>
              {s}
            </option>
          ))}
        </select>
      </label>
      <label className="ui-form-row">
        <span>Help text</span>
        <input className="ui-input" value={help} onChange={(e) => setHelp(e.target.value)} placeholder="Optional" />
      </label>
      <label className="ui-form-check">
        <input type="checkbox" checked={required} onChange={(e) => setRequired(e.target.checked)} />
        Required
      </label>
      {error && (
        <span className="ui-field-error" role="alert">
          {error}
        </span>
      )}
      <div className="ui-form-actions">
        <button type="button" className="ui-btn ui-btn-ghost" onClick={onCancel}>
          Cancel
        </button>
        <button type="submit" className="ui-btn ui-btn-primary">
          Create
        </button>
      </div>
    </form>
  );
}
