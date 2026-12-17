// The form builder (crm-ux.md 9.2): the canvas is the published form, as
// the server renders /f/{slug}, with a selection layer over its fields;
// fields come from the palette (click or drag) or by typing "/" on the
// canvas; the right panel holds each field's settings and its CRM mapping.

import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import {
  FIELD_TYPE_ICON,
  Icon,
  IconButton,
  Popover,
  SandboxFrame,
  Segmented,
  Select,
  measureTargets,
  useDrag,
  useShortcutDocs,
  useToast,
  type Hit,
  type IconName,
} from "../ui";
import { formsApi, type Form, type FormField, type FormFieldType } from "./formsApi";
import type { CRMConfig } from "./types";
import { duplicate, filterPalette, insertAt, mapsToLabel, mapsToOptions, newField, PALETTE, PALETTE_GROUPS, previewDoc, type FormProblems, type PaletteItem } from "./formlogic";
import { errorText } from "./useLoad";

const TYPES: { value: FormFieldType; label: string }[] = [
  { value: "text", label: "Short text" },
  { value: "textarea", label: "Long text" },
  { value: "email", label: "Email" },
  { value: "phone", label: "Phone" },
  { value: "url", label: "Link" },
  { value: "number", label: "Number" },
  { value: "money", label: "Money" },
  { value: "percent", label: "Percent" },
  { value: "date", label: "Date" },
  { value: "select", label: "Single choice" },
  { value: "multiselect", label: "Multiple choice" },
  { value: "checkbox", label: "Yes or no" },
  { value: "consent", label: "Consent" },
  { value: "hidden", label: "Hidden value" },
  { value: "speakers", label: "Co-speakers" },
];

function typeIcon(t: FormFieldType): IconName {
  if (t === "consent") {
    return "check";
  }
  if (t === "hidden") {
    return "eye-off";
  }
  if (t === "speakers") {
    return "people";
  }
  return (FIELD_TYPE_ICON[t] as IconName | undefined) ?? "text";
}

interface Box {
  key: string;
  x: number;
  y: number;
  w: number;
  h: number;
  label?: { x: number; y: number; w: number; h: number };
}

const DEVICE_W = { desktop: undefined, phone: 375 } as const;

export default function FormBuilder({ draft, setDraft, config, problems, readOnly }: { draft: Form; setDraft: (fn: (f: Form) => Form) => void; config?: CRMConfig; problems: FormProblems | null; readOnly: boolean }) {
  const toast = useToast();
  const [selected, setSelected] = useState<string | null>(null);
  const [device, setDevice] = useState<"desktop" | "phone">("desktop");
  const [dark, setDark] = useState(false);
  const [html, setHtml] = useState<string>("");
  const [previewErr, setPreviewErr] = useState("");
  const [boxes, setBoxes] = useState<Box[]>([]);
  const [editing, setEditing] = useState<string | null>(null);
  const [slash, setSlash] = useState<string | null>(null);
  const canvasRef = useRef<HTMLDivElement>(null);
  const slashRef = useRef<HTMLInputElement>(null);
  const fields = draft.fields;
  const sel = fields.find((f) => f.key === selected) ?? null;

  // The canvas: the server's rendering of the draft, 150 ms after a change.
  useEffect(() => {
    const t = window.setTimeout(() => {
      formsApi.previewForm(draft)
        .then((r) => {
          setHtml(r.html);
          setPreviewErr("");
        })
        .catch((e) => setPreviewErr(errorText(e)));
    }, 150);
    return () => window.clearTimeout(t);
  }, [draft]);

  const layout = useCallback(
    (d: Document) => {
      const out: Box[] = [];
      for (const f of draft.fields) {
        if (f.type === "hidden") {
          continue;
        }
        const id = `aemarket-${draft.slug}-${f.key}`;
        const input = d.getElementById(id) ?? d.getElementById(`${id}-0`) ?? d.getElementById(`${id}-0-name`);
        const wrap = input?.closest(".aemarket-form__field") as HTMLElement | null;
        if (!wrap) {
          continue;
        }
        const r = wrap.getBoundingClientRect();
        const lab = wrap.querySelector(".aemarket-form__label, .aemarket-form__check span") as HTMLElement | null;
        const lr = lab?.getBoundingClientRect();
        out.push({ key: f.key, x: r.left - 6, y: r.top - 6, w: r.width + 12, h: r.height + 12, label: lr ? { x: lr.left, y: lr.top, w: Math.max(lr.width, 160), h: lr.height } : undefined });
      }
      setBoxes((prev) => (JSON.stringify(prev) === JSON.stringify(out) ? prev : out));
    },
    [draft.fields, draft.slug],
  );

  const update = (key: string, patch: Partial<FormField>) => setDraft((f) => ({ ...f, fields: f.fields.map((x) => (x.key === key ? clean({ ...x, ...patch }) : x)) }));

  const insert = (item: PaletteItem, at?: number) => {
    if (readOnly) {
      return;
    }
    const nf = newField(item, fields);
    const after = at !== undefined ? at - 1 : selected ? fields.findIndex((f) => f.key === selected) : fields.length - 1;
    setDraft((f) => ({ ...f, fields: insertAt(f.fields, nf, after) }));
    setSelected(nf.key);
  };

  const remove = (key: string) => {
    const i = fields.findIndex((f) => f.key === key);
    if (i < 0 || readOnly) {
      return;
    }
    const gone = fields[i];
    setDraft((f) => ({ ...f, fields: f.fields.filter((x) => x.key !== key) }));
    setSelected(fields[i + 1]?.key ?? fields[i - 1]?.key ?? null);
    toast.change(`Field "${gone.label || gone.key}" removed`, () => setDraft((f) => ({ ...f, fields: insertAt(f.fields, gone, i - 1) })));
  };

  const move = (key: string, delta: number) => {
    const i = fields.findIndex((f) => f.key === key);
    const j = i + delta;
    if (i < 0 || j < 0 || j >= fields.length || readOnly) {
      return;
    }
    setDraft((f) => {
      const xs = [...f.fields];
      const [x] = xs.splice(i, 1);
      xs.splice(j, 0, x);
      return { ...f, fields: xs };
    });
  };

  const dup = (key: string) => {
    const i = fields.findIndex((f) => f.key === key);
    if (i < 0 || readOnly) {
      return;
    }
    const next = duplicate(fields, i);
    setDraft((f) => ({ ...f, fields: next }));
    setSelected(next[i + 1].key);
  };

  useShortcutDocs("Form builder", [
    { keys: "/", label: "Add a field" },
    { keys: "alt+arrowup", label: "Move the field up" },
    { keys: "alt+arrowdown", label: "Move the field down" },
    { keys: "mod+d", label: "Duplicate the field" },
    { keys: "backspace", label: "Remove the field" },
    { keys: "arrowup", label: "Previous field" },
    { keys: "arrowdown", label: "Next field" },
    { keys: "escape", label: "Clear the selection" },
  ]);

  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const tgt = e.target as HTMLElement;
    if (tgt.tagName === "INPUT" || tgt.tagName === "TEXTAREA" || tgt.isContentEditable) {
      return;
    }
    const i = selected ? fields.findIndex((f) => f.key === selected) : -1;
    const mod = e.metaKey || e.ctrlKey;
    if (e.key === "/" && !mod) {
      e.preventDefault();
      setSlash("/");
      requestAnimationFrame(() => slashRef.current?.focus());
    } else if (e.altKey && (e.key === "ArrowUp" || e.key === "ArrowDown") && selected) {
      e.preventDefault();
      move(selected, e.key === "ArrowUp" ? -1 : 1);
    } else if (mod && e.key.toLowerCase() === "d" && selected) {
      e.preventDefault();
      dup(selected);
    } else if ((e.key === "Delete" || e.key === "Backspace") && selected) {
      e.preventDefault();
      remove(selected);
    } else if (e.key === "ArrowDown" && !e.altKey) {
      e.preventDefault();
      setSelected(fields[Math.min(i + 1, fields.length - 1)]?.key ?? null);
    } else if (e.key === "ArrowUp" && !e.altKey) {
      e.preventDefault();
      setSelected(fields[Math.max(i - 1, 0)]?.key ?? null);
    } else if (e.key === "Escape" && selected) {
      e.preventDefault();
      setSelected(null);
    } else if (e.key === "Enter" && selected) {
      e.preventDefault();
      setEditing(selected);
    }
  };

  // Drag: canvas fields reorder; palette items drop in at a place.
  const visibleKeys = boxes.map((b) => b.key);
  const drag = useDrag({
    getTargets: (item) => measureTargets(canvasRef.current, item, "y"),
    onClick: (item) => {
      if (item.startsWith("palette:")) {
        const it = PALETTE.find((p) => `palette:${p.id}` === item);
        if (it) {
          insert(it);
        }
      } else {
        setSelected(item);
      }
    },
    onDrop: (item, hit: Hit | null) => {
      if (!hit || readOnly) {
        return;
      }
      const rest = visibleKeys.filter((k) => k !== item);
      const anchor = rest[hit.index];
      if (item.startsWith("palette:")) {
        const it = PALETTE.find((p) => `palette:${p.id}` === item);
        if (it) {
          const at = anchor ? fields.findIndex((f) => f.key === anchor) : fields.length;
          insert(it, at);
        }
        return;
      }
      setDraft((f) => {
        const xs = f.fields.filter((x) => x.key !== item);
        const moved = f.fields.find((x) => x.key === item);
        if (!moved) {
          return f;
        }
        const at = anchor ? xs.findIndex((x) => x.key === anchor) : xs.length;
        xs.splice(at < 0 ? xs.length : at, 0, moved);
        return { ...f, fields: xs };
      });
      setSelected(item);
    },
  });

  const dropY = useMemo(() => {
    const hit = drag.state?.hit;
    if (!hit) {
      return null;
    }
    const rest = boxes.filter((b) => b.key !== drag.state?.item);
    const b = rest[hit.index];
    if (b) {
      return b.y - 2;
    }
    const last = rest[rest.length - 1];
    return last ? last.y + last.h + 2 : 8;
  }, [drag.state, boxes]);

  const hidden = fields.filter((f) => f.type === "hidden");
  const fp = problems?.fields ?? {};

  return (
    <div className="fb">
      <aside className="fb-palette" aria-label="Fields to add">
        <PaletteList onPick={(it) => insert(it)} handleProps={drag.handleProps} readOnly={readOnly} />
      </aside>

      <section className="fb-center" aria-label="Form canvas">
        <div className="fb-toolbar">
          <Segmented
            label="Preview size"
            value={device}
            onChange={setDevice}
            items={[
              { id: "desktop", label: "Desktop" },
              { id: "phone", label: "Phone" },
            ]}
          />
          <Segmented
            label="Preview scheme"
            value={dark ? "dark" : "light"}
            onChange={(v) => setDark(v === "dark")}
            items={[
              { id: "light", label: "Light" },
              { id: "dark", label: "Dark" },
            ]}
          />
          <span className="ui-toolbar-gap" />
          {previewErr && <span className="ui-danger-text fb-perr">The preview could not be drawn: {previewErr}</span>}
        </div>
        <div className="fb-stage" data-dark={dark || undefined}>
          {/* eslint-disable-next-line jsx-a11y/no-static-element-interactions */}
          <div
            className="fb-canvas"
            ref={canvasRef}
            role="group"
            tabIndex={0}
            onKeyDown={onKey}
            aria-label="Form fields"
            aria-description="Arrow keys select a field, Alt with an arrow moves it, / adds a field."
            aria-keyshortcuts="ArrowUp ArrowDown Alt+ArrowUp Alt+ArrowDown /"
            style={{ width: DEVICE_W[device] ? `${DEVICE_W[device]}px` : undefined }}>
            {html ? <SandboxFrame doc={previewDoc(html, dark)} title="The form as visitors see it" width={DEVICE_W[device]} minHeight={320} onLayout={layout} /> : <div className="fb-wait" />}
            <div className="fb-layer" data-drop-id="canvas">
              {boxes.map((b) => {
                const f = fields.find((x) => x.key === b.key);
                const n = fp[b.key]?.length ?? 0;
                return (
                  <div
                    key={b.key}
                    data-drag-id={b.key}
                    className={`fb-box${selected === b.key ? " fb-box-on" : ""}${n ? " fb-box-bad" : ""}${drag.state?.item === b.key ? " fb-box-ghost" : ""}`}
                    style={{ left: b.x, top: b.y, width: b.w, height: b.h }}
                    onDoubleClick={() => !readOnly && setEditing(b.key)}
                  >
                    <button
                      type="button"
                      className="fb-box-hit"
                      aria-label={`${f?.label || b.key}${f?.required ? ", required" : ""}${n ? `, ${n} problem${n > 1 ? "s" : ""}` : ""}`}
                      aria-pressed={selected === b.key}
                      onClick={() => setSelected(b.key)}
                      onFocus={() => setSelected(b.key)}
                    />
                    {!readOnly && (
                      <span className="fb-handle" aria-hidden="true" {...drag.handleProps(b.key)} title="Drag to move (⌥↑ ⌥↓)">
                        <Icon name="drag" size={14} />
                      </span>
                    )}
                    {f?.maps_to && <span className="fb-map">{mapsToLabel(f.maps_to, config?.fields ?? [])}</span>}
                    {n > 0 && (
                      <span className="fb-bad" title={fp[b.key].join(" ")}>
                        <Icon name="alert" size={12} /> {n}
                      </span>
                    )}
                    {!readOnly && selected === b.key && (
                      <span className="fb-actions">
                        <IconButton icon="arrow-up" label="Move the field up" shortcut="alt+up" disabled={fields[0]?.key === b.key} onClick={() => move(b.key, -1)} size={14} />
                        <IconButton icon="arrow-down" label="Move the field down" shortcut="alt+down" disabled={fields[fields.length - 1]?.key === b.key} onClick={() => move(b.key, 1)} size={14} />
                        <IconButton icon="copy" label="Duplicate the field" shortcut="mod+d" onClick={() => dup(b.key)} size={14} />
                        <IconButton icon="trash" label="Remove the field" shortcut="backspace" onClick={() => remove(b.key)} size={14} />
                      </span>
                    )}
                  </div>
                );
              })}
              {dropY !== null && <div className="fb-drop" style={{ top: dropY }} />}
              {editing && (
                <InlineLabel
                  box={boxes.find((b) => b.key === editing)}
                  value={fields.find((f) => f.key === editing)?.label ?? ""}
                  onDone={(v) => {
                    if (v !== null) {
                      update(editing, { label: v });
                    }
                    setEditing(null);
                    canvasRef.current?.focus();
                  }}
                />
              )}
            </div>
          </div>
        </div>
        {hidden.length > 0 && (
          <div className="fb-hidden" aria-label="Hidden values">
            <span className="ui-micro">Hidden values</span>
            {hidden.map((f) => (
              <button key={f.key} type="button" className={`fb-hidden-chip${selected === f.key ? " fb-box-on" : ""}${fp[f.key] ? " fb-box-bad" : ""}`} onClick={() => setSelected(f.key)}>
                <Icon name="eye-off" size={12} /> {f.key}
                {f.default ? ` = ${f.default}` : ""}
              </button>
            ))}
          </div>
        )}
        {!readOnly && <SlashInsert inputRef={slashRef} value={slash} setValue={setSlash} onPick={(it) => insert(it)} />}
        {drag.state && (
          <div className="fb-drag-ghost" style={{ left: drag.state.point.x - drag.state.offset.x, top: drag.state.point.y - drag.state.offset.y }}>
            {drag.state.item.startsWith("palette:") ? PALETTE.find((p) => `palette:${p.id}` === drag.state?.item)?.label : fields.find((f) => f.key === drag.state?.item)?.label}
          </div>
        )}
      </section>

      <aside className="fb-panel" aria-label={sel ? `Field: ${sel.label || sel.key}` : "The form"}>
        {sel ? (
          <FieldPanel key={sel.key} field={sel} fields={fields} draft={draft} config={config} problems={fp[sel.key] ?? []} readOnly={readOnly} update={(p) => update(sel.key, p)} rename={(k) => {
            update(sel.key, { key: k });
            setSelected(k);
          }} onRemove={() => remove(sel.key)} />
        ) : (
          <FormPanel draft={draft} setDraft={setDraft} readOnly={readOnly} />
        )}
      </aside>
    </div>
  );
}

function clean(f: FormField): FormField {
  const out = { ...f };
  for (const k of Object.keys(out) as (keyof FormField)[]) {
    if (out[k] === "" || out[k] === undefined || out[k] === false) {
      delete out[k];
    }
  }
  if (out.type !== "select" && out.type !== "multiselect") {
    delete out.options;
  }
  if (out.type !== "hidden") {
    delete out.default;
  }
  out.label = f.label ?? "";
  return out;
}

function InlineLabel({ box, value, onDone }: { box?: Box; value: string; onDone: (v: string | null) => void }) {
  const [v, setV] = useState(value);
  if (!box?.label) {
    return null;
  }
  return (
    <input
      className="ui-input fb-inline"
      autoFocus
      value={v}
      aria-label="Label"
      style={{ left: box.label.x - 4, top: box.label.y - 5, width: Math.min(box.label.w + 40, box.w - 8) }}
      onChange={(e) => setV(e.target.value)}
      onBlur={() => onDone(v)}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.key === "Enter") {
          onDone(v);
        } else if (e.key === "Escape") {
          onDone(null);
        }
      }}
    />
  );
}

function PaletteList({ onPick, handleProps, readOnly }: { onPick: (it: PaletteItem) => void; handleProps: (item: string) => object; readOnly: boolean }) {
  const [q, setQ] = useState("");
  const items = filterPalette(q);
  return (
    <>
      <label className="ui-search-inline fb-psearch">
        <Icon name="search" size={14} />
        <input className="ui-input-bare" placeholder="Find a field" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Find a field" />
      </label>
      {PALETTE_GROUPS.map((g) => {
        const xs = items.filter((it) => it.group === g);
        if (xs.length === 0) {
          return null;
        }
        return (
          <div key={g} className="fb-pgroup">
            <h3 className="ui-micro">{g}</h3>
            {xs.map((it) => (
              <button key={it.id} type="button" className="fb-pitem" disabled={readOnly} onClick={(e) => e.detail === 0 && onPick(it)} {...(readOnly ? {} : handleProps(`palette:${it.id}`))} title="Click to add after the selected field, or drag onto the form">
                <Icon name={it.icon} size={14} />
                {it.label}
              </button>
            ))}
          </div>
        );
      })}
    </>
  );
}

function SlashInsert({ inputRef, value, setValue, onPick }: { inputRef: React.RefObject<HTMLInputElement | null>; value: string | null; setValue: (v: string | null) => void; onPick: (it: PaletteItem) => void }) {
  const [cur, setCur] = useState(0);
  const anchor = useRef<HTMLDivElement>(null);
  const open = value !== null && value.startsWith("/");
  const items = open ? filterPalette(value ?? "") : [];
  useEffect(() => setCur(0), [value]);
  const pick = (it?: PaletteItem) => {
    if (it) {
      onPick(it);
    }
    setValue(null);
  };
  return (
    <div className="fb-slash" ref={anchor}>
      <Icon name="plus" size={14} />
      <input
        ref={inputRef}
        className="ui-input-bare"
        placeholder="Type / to add a field"
        value={value ?? ""}
        aria-label="Add a field: type / and its name"
        aria-expanded={open}
        aria-controls="fb-slash-list"
        role="combobox"
        onChange={(e) => setValue(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setCur((c) => Math.min(c + 1, items.length - 1));
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setCur((c) => Math.max(c - 1, 0));
          } else if (e.key === "Enter") {
            e.preventDefault();
            pick(items[cur]);
          } else if (e.key === "Escape") {
            setValue(null);
          }
        }}
      />
      <Popover open={open && items.length > 0} onClose={() => setValue(null)} anchor={anchor} role="listbox" label="Fields" trap={false} autoFocus={false} width={260}>
        <ul className="fb-slash-list" id="fb-slash-list" role="listbox">
          {items.map((it, i) => (
            <li key={it.id} role="option" aria-selected={i === cur} className={i === cur ? "fb-slash-on" : undefined} onMouseEnter={() => setCur(i)} onMouseDown={(e) => {
              e.preventDefault();
              pick(it);
            }}>
              <Icon name={it.icon} size={14} /> {it.label} <span className="ui-faint">{it.group}</span>
            </li>
          ))}
        </ul>
      </Popover>
    </div>
  );
}

function Row({ label, children, htmlFor }: { label: string; children: ReactNode; htmlFor?: string }) {
  return (
    <div className="fb-prow">
      <label className="fm-label" htmlFor={htmlFor}>
        {label}
      </label>
      {children}
    </div>
  );
}

function FieldPanel({ field, fields, draft, config, problems, readOnly, update, rename, onRemove }: {
  field: FormField;
  fields: FormField[];
  draft: Form;
  config?: CRMConfig;
  problems: string[];
  readOnly: boolean;
  update: (p: Partial<FormField>) => void;
  rename: (k: string) => void;
  onRemove: () => void;
}) {
  const [key, setKey] = useState(field.key);
  const keyBad = key !== field.key && (!/^[a-z][a-z0-9_]{0,62}$/.test(key) || fields.some((f) => f.key === key));
  const opts = mapsToOptions(field.type, config?.fields ?? [], draft.target.kind, field.maps_to);
  const choice = field.type === "select" || field.type === "multiselect";
  return (
    <div className="fb-props">
      <header className="fb-props-head">
        <Icon name={typeIcon(field.type)} size={16} />
        <h2 className="fm-h2">{field.label || field.key}</h2>
      </header>
      {problems.length > 0 && (
        <ul className="fm-inline-problems" role="alert">
          {problems.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
      )}
      {field.type !== "hidden" && (
        <Row label="Label" htmlFor="fb-label">
          <input id="fb-label" className="ui-input" disabled={readOnly} value={field.label} onChange={(e) => update({ label: e.target.value })} />
        </Row>
      )}
      <Row label="Type">
        <Select label="Type" disabled={readOnly} value={field.type} options={TYPES} onChange={(v) => v && update({ type: v as FormFieldType, maps_to: undefined })} />
      </Row>
      {field.type !== "hidden" && field.type !== "consent" && field.type !== "checkbox" && (
        <Row label="Placeholder" htmlFor="fb-ph">
          <input id="fb-ph" className="ui-input" disabled={readOnly} value={field.placeholder ?? ""} onChange={(e) => update({ placeholder: e.target.value })} />
        </Row>
      )}
      {field.type !== "hidden" && (
        <Row label="Help text" htmlFor="fb-help">
          <input id="fb-help" className="ui-input" disabled={readOnly} value={field.help ?? ""} onChange={(e) => update({ help: e.target.value })} />
        </Row>
      )}
      {field.type !== "hidden" && (
        <label className="fm-check">
          <input type="checkbox" disabled={readOnly} checked={!!field.required} onChange={(e) => update({ required: e.target.checked })} />
          <span>Required</span>
        </label>
      )}
      {field.type === "hidden" && (
        <Row label="Value" htmlFor="fb-def">
          <input id="fb-def" className="ui-input" disabled={readOnly} value={field.default ?? ""} placeholder="Sent with every submission" onChange={(e) => update({ default: e.target.value })} />
          <span className="fm-hint">The page address can set it too: ?{field.key}=…</span>
        </Row>
      )}
      {choice && <OptionsEditor options={field.options ?? []} readOnly={readOnly} onChange={(options) => update({ options })} />}
      {field.type === "speakers" ? (
        <p className="fm-hint">Each co-speaker with an email becomes a person of the deal, found by that email or created. The committee does not see them while the review is open.</p>
      ) : (
      <Row label="Fills in the CRM">
        <Select label="Fills in the CRM" disabled={readOnly} clearable value={field.maps_to ?? null} placeholder="Nothing" options={opts} onChange={(v) => update({ maps_to: v ?? undefined })} />
        {!field.maps_to && <span className="fm-hint">Kept on the submission only.</span>}
        {field.maps_to?.startsWith("deal.") && draft.target.kind === "none" && <span className="ui-field-error">The form creates no deal; choose a deal or a lead in Settings.</span>}
      </Row>
      )}
      <Row label="Key" htmlFor="fb-key">
        <input
          id="fb-key"
          className={`ui-input ui-mono${keyBad ? " ui-invalid" : ""}`}
          disabled={readOnly}
          value={key}
          onChange={(e) => setKey(e.target.value)}
          onBlur={() => (keyBad || key === field.key ? setKey(field.key) : rename(key))}
          onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
        />
        {keyBad ? <span className="ui-field-error">Use lower-case letters, digits and underscores, starting with a letter, and a key no other field has.</span> : <span className="fm-hint">The name of the answer in submissions and in the page address.</span>}
      </Row>
      {!readOnly && (
        <button type="button" className="ui-btn ui-btn-ghost fb-remove" onClick={onRemove}>
          <Icon name="trash" size={14} /> Remove the field
        </button>
      )}
    </div>
  );
}

function OptionsEditor({ options, onChange, readOnly }: { options: { value: string; label: string }[]; onChange: (o: { value: string; label: string }[]) => void; readOnly: boolean }) {
  const set = (i: number, label: string) => onChange(options.map((o, j) => (j === i ? { value: label, label } : o)));
  return (
    <div className="fb-prow">
      <span className="fm-label">Options</span>
      <ol className="fb-options">
        {options.map((o, i) => (
          <li key={i}>
            <input className="ui-input" disabled={readOnly} value={o.label} aria-label={`Option ${i + 1}`} onChange={(e) => set(i, e.target.value)} />
            <IconButton icon="arrow-up" label="Move up" disabled={readOnly || i === 0} onClick={() => onChange(swap(options, i, i - 1))} size={14} />
            <IconButton icon="x" label={`Remove ${o.label}`} disabled={readOnly} onClick={() => onChange(options.filter((_, j) => j !== i))} size={14} />
          </li>
        ))}
      </ol>
      {!readOnly && (
        <button type="button" className="ui-link-btn" onClick={() => onChange([...options, { value: `Option ${options.length + 1}`, label: `Option ${options.length + 1}` }])}>
          + Add an option
        </button>
      )}
    </div>
  );
}

function swap<T>(xs: T[], i: number, j: number): T[] {
  const out = [...xs];
  [out[i], out[j]] = [out[j], out[i]];
  return out;
}

function FormPanel({ draft, setDraft, readOnly }: { draft: Form; setDraft: (fn: (f: Form) => Form) => void; readOnly: boolean }) {
  const set = (p: Partial<Form>) => setDraft((f) => ({ ...f, ...p }));
  return (
    <div className="fb-props">
      <header className="fb-props-head">
        <Icon name="form" size={16} />
        <h2 className="fm-h2">The form</h2>
      </header>
      <Row label="Title" htmlFor="fb-title">
        <input id="fb-title" className="ui-input" disabled={readOnly} value={draft.title} onChange={(e) => set({ title: e.target.value })} />
      </Row>
      <Row label="Description" htmlFor="fb-desc">
        <textarea id="fb-desc" className="ui-input fm-textarea" rows={3} disabled={readOnly} value={draft.description ?? ""} onChange={(e) => set({ description: e.target.value || undefined })} />
      </Row>
      <Row label="Button" htmlFor="fb-submit">
        <input id="fb-submit" className="ui-input" disabled={readOnly} value={draft.submit_label ?? ""} placeholder="Send" onChange={(e) => set({ submit_label: e.target.value || undefined })} />
      </Row>
      <Row label="Address" htmlFor="fb-slug">
        <span className="fm-prefixed">
          <span className="fm-prefix">/f/</span>
          <input id="fb-slug" className="ui-input ui-mono" disabled={readOnly} value={draft.slug} onChange={(e) => set({ slug: e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, "-") })} />
        </span>
        <span className="fm-hint">Changing it breaks the embed code and links already on sites.</span>
      </Row>
      <Row label="Language">
        <Segmented
          label="Language"
          value={draft.language ?? "en"}
          onChange={(v) => !readOnly && set({ language: v })}
          items={[
            { id: "en", label: "EN" },
            { id: "de", label: "DE" },
            { id: "ru", label: "RU" },
          ]}
        />
      </Row>
      <p className="fm-hint">Select a field on the form to edit it; press / on the form to add one.</p>
    </div>
  );
}
