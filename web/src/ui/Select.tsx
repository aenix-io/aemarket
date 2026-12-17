// Select and MultiSelect with search (crm-ux.md 4.5, 14): a trigger showing
// the chosen option chips, and a popover with a filter input over a listbox;
// arrows move, Enter picks (and keeps the list open for multi-select),
// "Create …" at the end when onCreate is given. OptionList is the popover's
// body on its own, used by the table's cell editors.

import { useId, useMemo, useRef, useState, type KeyboardEvent } from "react";

import { Icon } from "./icons";
import { Popover } from "./Overlay";
import { Chip } from "./primitives";
import { fuzzyScore } from "./palette";
import type { Option } from "./types";

/** filterOptions keeps the options matching the query, best first. */
export function filterOptions(options: Option[], query: string): Option[] {
  if (!query.trim()) {
    return options;
  }
  return options
    .map((o) => ({ o, s: fuzzyScore(query, o.label) }))
    .filter((x): x is { o: Option; s: number } => x.s !== null)
    .sort((a, b) => b.s - a.s)
    .map((x) => x.o);
}

/** toggleValue adds or removes a value of a multi-select, keeping order. */
export function toggleValue(values: string[], v: string): string[] {
  return values.includes(v) ? values.filter((x) => x !== v) : [...values, v];
}

export interface OptionListProps {
  options: Option[];
  selected: string[];
  multi?: boolean;
  onPick: (value: string) => void;
  onCreate?: (label: string) => void;
  onClose: () => void;
  placeholder?: string;
  label: string;
}

export function OptionList({ options, selected, multi, onPick, onCreate, onClose, placeholder = "Search…", label }: OptionListProps) {
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const listId = useId();
  const shown = useMemo(() => filterOptions(options, query), [options, query]);
  const canCreate = !!onCreate && query.trim() !== "" && !options.some((o) => o.label.toLowerCase() === query.trim().toLowerCase());
  const count = shown.length + (canCreate ? 1 : 0);

  const pick = (i: number) => {
    if (i < shown.length) {
      onPick(shown[i].value);
      if (!multi) {
        onClose();
      }
    } else if (canCreate) {
      onCreate?.(query.trim());
      setQuery("");
      if (!multi) {
        onClose();
      }
    }
  };

  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setActive((a) => (count ? (a + 1) % count : 0));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((a) => (count ? (a - 1 + count) % count : 0));
    } else if (e.key === "Enter") {
      e.preventDefault();
      pick(active);
    } else if (e.key === "Backspace" && query === "" && multi && selected.length) {
      onPick(selected[selected.length - 1]);
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onClose();
    } else if (e.key === "Tab") {
      onClose();
    }
  };

  return (
    <div className="ui-optlist">
      <input
        className="ui-input ui-optlist-search"
        data-autofocus
        autoFocus
        role="combobox"
        aria-expanded="true"
        aria-controls={listId}
        aria-activedescendant={count ? `${listId}-${active}` : undefined}
        aria-label={label}
        placeholder={placeholder}
        value={query}
        onChange={(e) => {
          setQuery(e.target.value);
          setActive(0);
        }}
        onKeyDown={onKey}
      />
      <div id={listId} role="listbox" aria-label={label} aria-multiselectable={multi || undefined} className="ui-optlist-items">
        {shown.map((o, i) => {
          const on = selected.includes(o.value);
          return (
            <div
              key={o.value}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={on}
              className={`ui-opt${i === active ? " ui-opt-active" : ""}`}
              onPointerMove={() => setActive(i)}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => pick(i)}
            >
              {multi && <span className={`ui-check${on ? " ui-check-on" : ""}`} aria-hidden="true">{on && <Icon name="check" size={12} />}</span>}
              {o.hint ? (
                <span className="ui-opt-text">
                  <Chip hue={o.color ?? "gray"}>{o.label}</Chip>
                  <span className="ui-opt-hint">{o.hint}</span>
                </span>
              ) : (
                <Chip hue={o.color ?? "gray"}>{o.label}</Chip>
              )}
              {!multi && on && <Icon name="check" size={14} className="ui-opt-tick" />}
            </div>
          );
        })}
        {canCreate && (
          <div
            id={`${listId}-${shown.length}`}
            role="option"
            aria-selected={false}
            className={`ui-opt ui-opt-create${active === shown.length ? " ui-opt-active" : ""}`}
            onPointerMove={() => setActive(shown.length)}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => pick(shown.length)}
          >
            <Icon name="plus" size={14} />
            Create “{query.trim()}”
          </div>
        )}
        {count === 0 && <div className="ui-opt-none">No option matches “{query}”.</div>}
      </div>
    </div>
  );
}

export interface SelectProps {
  options: Option[];
  value: string | null;
  onChange: (value: string | null) => void;
  label: string;
  placeholder?: string;
  onCreate?: (label: string) => void;
  disabled?: boolean;
  /** clearable: offer "Clear" (an empty value). */
  clearable?: boolean;
}

export function Select({ options, value, onChange, label, placeholder = "Choose…", onCreate, disabled, clearable }: SelectProps) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const cur = options.find((o) => o.value === value);
  return (
    <span className="ui-select">
      <button
        ref={ref}
        type="button"
        className="ui-select-trigger"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={`${label}: ${cur?.label ?? (placeholder || "empty")}`}
        disabled={disabled}
        onClick={() => setOpen((o) => !o)}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown" || (e.key.length === 1 && /\S/.test(e.key))) {
            setOpen(true);
          }
        }}
      >
        {cur ? <Chip hue={cur.color ?? "gray"}>{cur.label}</Chip> : <span className="ui-placeholder">{placeholder}</span>}
        <Icon name="chevron-down" size={14} className="ui-select-caret" />
      </button>
      {clearable && cur && !disabled && (
        <button type="button" className="ui-icon-btn ui-select-clear" aria-label={`Clear ${label}`} onClick={() => onChange(null)}>
          <Icon name="x" size={12} />
        </button>
      )}
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} role="dialog" label={label} className="ui-select-pop" width={options.some((o) => o.hint) ? 360 : 240}>
        <OptionList options={options} selected={value ? [value] : []} onPick={(v) => onChange(v)} onCreate={onCreate} onClose={() => setOpen(false)} label={label} />
      </Popover>
    </span>
  );
}

export interface MultiSelectProps {
  options: Option[];
  value: string[];
  onChange: (value: string[]) => void;
  label: string;
  placeholder?: string;
  onCreate?: (label: string) => void;
  disabled?: boolean;
}

export function MultiSelect({ options, value, onChange, label, placeholder = "Add…", onCreate, disabled }: MultiSelectProps) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const chosen = value.map((v) => options.find((o) => o.value === v) ?? { value: v, label: v });
  return (
    <span className="ui-select ui-multiselect">
      {chosen.map((o) => (
        <Chip key={o.value} hue={o.color ?? "gray"} onRemove={disabled ? undefined : () => onChange(value.filter((v) => v !== o.value))} removeLabel={`Remove ${o.label}`}>
          {o.label}
        </Chip>
      ))}
      {!disabled && (
        <button ref={ref} type="button" className="ui-select-add" aria-haspopup="listbox" aria-expanded={open} aria-label={`${label}: add`} onClick={() => setOpen((o) => !o)}>
          {chosen.length === 0 ? <span className="ui-placeholder">{placeholder}</span> : <Icon name="plus" size={14} />}
        </button>
      )}
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} role="dialog" label={label} className="ui-select-pop" width={260}>
        <OptionList options={options} selected={value} multi onPick={(v) => onChange(toggleValue(value, v))} onCreate={onCreate} onClose={() => setOpen(false)} label={label} />
      </Popover>
    </span>
  );
}
