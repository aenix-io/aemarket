// FieldView and FieldEditor: how a value of each field type reads and is
// edited, shared by table cells (CellEditor) and record field rows
// (crm-ux.md 4.5, 6.2). Editors commit with Enter (moving down), Tab
// (moving right), Shift+Tab (left) or a click outside; Esc cancels. A value
// that does not fit the type keeps the editor open with the reason.

import { useEffect, useRef, useState, type KeyboardEvent, type RefObject } from "react";

import { DateCalendar } from "./DatePicker";
import { formatLong } from "./dates";
import { displayText, editText, isEmpty, parseInput, type FieldEnv } from "./fields";
import { Icon } from "./icons";
import { Popover } from "./Overlay";
import { Chip } from "./primitives";
import { OptionList, toggleValue } from "./Select";
import type { FieldDef, FieldValue, Money, Option } from "./types";

export type Move = "down" | "up" | "right" | "left" | "none";

export function FieldView({ def, value, env, relative = true }: { def: Pick<FieldDef, "type" | "options" | "label">; value: FieldValue; env: FieldEnv; relative?: boolean }) {
  if (def.type === "checkbox") {
    return (
      <span className={`ui-check${value ? " ui-check-on" : ""}`} role="img" aria-label={value ? "Yes" : "No"}>
        {value ? <Icon name="check" size={12} /> : null}
      </span>
    );
  }
  if (isEmpty(value)) {
    return null;
  }
  switch (def.type) {
    case "select": {
      const o = def.options?.find((x) => x.value === value);
      return <Chip hue={o?.color ?? "gray"}>{o?.label ?? String(value)}</Chip>;
    }
    case "multiselect":
      return (
        <span className="ui-chips">
          {(value as string[]).map((v) => {
            const o = def.options?.find((x) => x.value === v);
            return (
              <Chip key={v} hue={o?.color ?? "gray"}>
                {o?.label ?? v}
              </Chip>
            );
          })}
        </span>
      );
    case "url":
      return (
        <a href={String(value)} target="_blank" rel="noreferrer noopener" className="ui-link" onClick={(e) => e.stopPropagation()}>
          {String(value).replace(/^https?:\/\/(www\.)?/, "").replace(/\/$/, "")}
        </a>
      );
    case "email":
      return (
        <a href={`mailto:${String(value)}`} className="ui-link" onClick={(e) => e.stopPropagation()}>
          {String(value)}
        </a>
      );
    case "phone":
      return (
        <a href={`tel:${String(value).replace(/[^\d+]/g, "")}`} className="ui-link" onClick={(e) => e.stopPropagation()}>
          {String(value)}
        </a>
      );
    case "company":
    case "person": {
      const kind = def.type;
      const ids = Array.isArray(value) ? value : [String(value)];
      const chip = (id: string) => {
        const ref = env.records.find((r) => r.id === id && r.kind === kind) ?? { id, name: id, kind };
        const href = env.recordHref?.(ref);
        return href ? (
          <a key={id} href={href} className="ui-chip-link" onClick={(e) => e.stopPropagation()}>
            <Chip icon={kind}>{ref.name}</Chip>
          </a>
        ) : (
          <Chip key={id} icon={kind}>
            {ref.name}
          </Chip>
        );
      };
      return ids.length === 1 ? chip(ids[0]) : <span className="ui-chips">{ids.map(chip)}</span>;
    }
    case "date":
      return (
        <span className="ui-tnum" title={formatLong(String(value))}>
          {displayText(def, value, env, relative)}
        </span>
      );
    case "money":
    case "number":
    case "percent":
      return <span className="ui-tnum">{displayText(def, value, env)}</span>;
    case "textarea":
      return <span className="ui-multiline">{String(value)}</span>;
    default:
      return <>{String(value)}</>;
  }
}

export interface FieldEditorProps {
  def: FieldDef;
  value: FieldValue;
  env: FieldEnv;
  /** anchor: the cell or row the popover editors attach to. */
  anchor: RefObject<HTMLElement | null>;
  onCommit: (v: FieldValue, move: Move) => void;
  onCancel: () => void;
  /** onCreateOption adds an option to a select and returns it. */
  onCreateOption?: (label: string) => Option;
  /** initial: a character typed on a focused cell starts the editor with it. */
  initial?: string;
}

function moveOf(e: KeyboardEvent): Move {
  if (e.key === "Tab") {
    return e.shiftKey ? "left" : "right";
  }
  return e.shiftKey ? "up" : "down";
}

/** FieldEditor picks the editor of the field's type. */
export function FieldEditor(props: FieldEditorProps) {
  const { def } = props;
  switch (def.type) {
    case "select":
    case "multiselect":
    case "company":
    case "person":
      return <ChoiceEditor {...props} />;
    case "date":
      return <DateEditor {...props} />;
    case "checkbox":
      return <CheckboxEditor {...props} />;
    default:
      return <TextEditor {...props} />;
  }
}

function TextEditor({ def, value, env, onCommit, onCancel, initial }: FieldEditorProps) {
  const [text, setText] = useState(initial ?? editText(def.type, value));
  const [error, setError] = useState<string | null>(null);
  const ref = useRef<HTMLInputElement & HTMLTextAreaElement>(null);
  const done = useRef(false);
  useEffect(() => {
    const el = ref.current;
    el?.focus();
    if (el && initial === undefined) {
      el.select();
    }
  }, []);

  const commit = (move: Move): boolean => {
    const p = parseInput(def.type, text, env.today);
    if (!p.ok) {
      setError(p.reason);
      return false;
    }
    done.current = true;
    if (def.type === "money") {
      const cur = (value as Money | null)?.currency ?? env.currency;
      onCommit(p.value === null ? null : { amount: p.value as number, currency: cur }, move);
    } else {
      onCommit(p.value, move);
    }
    return true;
  };

  const onKey = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      done.current = true;
      onCancel();
      return;
    }
    const multiline = def.type === "textarea";
    if (e.key === "Tab" || (e.key === "Enter" && (!multiline || e.metaKey || e.ctrlKey))) {
      e.preventDefault();
      e.stopPropagation();
      commit(moveOf(e));
    }
  };

  const common = {
    ref,
    className: `ui-cell-input${error ? " ui-invalid" : ""}${def.type === "money" || def.type === "number" || def.type === "percent" ? " ui-tnum" : ""}`,
    value: text,
    "aria-label": def.label,
    "aria-invalid": error ? true : undefined,
    title: error ?? undefined,
    onChange: (e: { target: { value: string } }) => {
      setText(e.target.value);
      setError(null);
    },
    onKeyDown: onKey,
    onBlur: () => {
      if (!done.current && !commit("none")) {
        done.current = true;
        onCancel();
      }
    },
  };
  return (
    <span className="ui-editor">
      {def.type === "textarea" ? <textarea {...common} rows={3} /> : <input {...common} inputMode={def.type === "number" || def.type === "money" || def.type === "percent" ? "decimal" : undefined} type={def.type === "email" ? "email" : def.type === "url" ? "url" : def.type === "phone" ? "tel" : "text"} />}
      {def.type === "money" && <span className="ui-editor-suffix">{(value as Money | null)?.currency ?? env.currency}</span>}
      {def.type === "percent" && <span className="ui-editor-suffix">%</span>}
      {error && (
        <span className="ui-field-error" role="alert">
          {error}
        </span>
      )}
    </span>
  );
}

function ChoiceEditor({ def, value, env, anchor, onCommit, onCancel, onCreateOption }: FieldEditorProps) {
  const relation = def.type === "company" || def.type === "person";
  const options: Option[] = relation ? env.records.filter((r) => r.kind === def.type).map((r) => ({ value: r.id, label: r.name, color: def.type === "company" ? "blue" : "teal" })) : (def.options ?? []);
  const [opts, setOpts] = useState(options);
  const [multi, setMulti] = useState<string[]>(Array.isArray(value) ? value : []);
  const close = () => {
    if (def.type === "multiselect") {
      onCommit(multi, "none");
    } else {
      onCancel();
    }
  };
  return (
    <Popover open onClose={close} anchor={anchor} label={def.label} className="ui-select-pop" width={260}>
      <OptionList
        options={opts}
        selected={def.type === "multiselect" ? multi : value ? [String(value)] : []}
        multi={def.type === "multiselect"}
        label={def.label}
        onPick={(v) => {
          if (def.type === "multiselect") {
            setMulti((m) => toggleValue(m, v));
          } else {
            onCommit(v, "none");
          }
        }}
        onCreate={
          onCreateOption && !relation
            ? (label) => {
                const o = onCreateOption(label);
                setOpts((list) => [...list, o]);
                if (def.type === "multiselect") {
                  setMulti((m) => [...m, o.value]);
                } else {
                  onCommit(o.value, "none");
                }
              }
            : undefined
        }
        onClose={close}
      />
    </Popover>
  );
}

function DateEditor({ def, value, env, anchor, onCommit, onCancel }: FieldEditorProps) {
  return (
    <Popover open onClose={onCancel} anchor={anchor} label={def.label} className="ui-date-pop" width={280}>
      <DateCalendar value={(value as string | null) ?? null} today={env.today} label={def.label} onPick={(iso) => onCommit(iso, "none")} onClose={onCancel} />
    </Popover>
  );
}

/** A checkbox has no editor: opening it toggles the value once (the ref
 *  keeps StrictMode's double effect from toggling it back). */
function CheckboxEditor({ value, onCommit }: FieldEditorProps) {
  const once = useRef(false);
  useEffect(() => {
    if (!once.current) {
      once.current = true;
      onCommit(!value, "none");
    }
  }, []);
  return null;
}
