// DatePicker (crm-ux.md 4.5, 14): a text field that reads natural input
// ("tomorrow", "next fri", "+2w", "15.01", "15 Jan") with the parsed date
// shown under it, quick picks, and a month grid navigable by keyboard
// (arrows by day and week, PageUp/PageDown by month, Enter picks).

import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";

import { addDays, addMonths, formatDate, formatLong, monthGrid, monthTitle, parseDate, toDate, weekdayLabel } from "./dates";
import { Icon } from "./icons";
import { Popover } from "./Overlay";

export interface DateCalendarProps {
  value: string | null;
  today: string;
  onPick: (iso: string | null) => void;
  onClose?: () => void;
  label: string;
}

/** DateCalendar: the picker's body without a trigger (used by cell editors). */
export function DateCalendar({ value, today, onPick, onClose, label }: DateCalendarProps) {
  const [text, setText] = useState("");
  const [cursor, setCursor] = useState(value ?? today);
  const grid = useRef<HTMLDivElement>(null);
  const hintId = useId();
  const parsed = text ? parseDate(text, today) : null;
  const cd = toDate(cursor);
  const weeks = monthGrid(cd.getUTCFullYear(), cd.getUTCMonth());
  const [gridFocus, setGridFocus] = useState(false);

  useEffect(() => {
    if (gridFocus) {
      grid.current?.querySelector<HTMLElement>(`[data-date="${cursor}"]`)?.focus();
    }
  }, [cursor, gridFocus]);

  const onText = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      if (parsed) {
        onPick(parsed);
        onClose?.();
      } else if (!text.trim()) {
        onPick(cursor);
        onClose?.();
      }
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      setGridFocus(true);
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onClose?.();
    }
  };

  const onGrid = (e: KeyboardEvent<HTMLDivElement>) => {
    const moves: Record<string, () => string> = {
      ArrowLeft: () => addDays(cursor, -1),
      ArrowRight: () => addDays(cursor, 1),
      ArrowUp: () => addDays(cursor, -7),
      ArrowDown: () => addDays(cursor, 7),
      PageUp: () => addMonths(cursor, -1),
      PageDown: () => addMonths(cursor, 1),
      Home: () => addDays(cursor, -((toDate(cursor).getUTCDay() + 6) % 7)),
      End: () => addDays(cursor, 6 - ((toDate(cursor).getUTCDay() + 6) % 7)),
    };
    if (moves[e.key]) {
      e.preventDefault();
      setCursor(moves[e.key]());
    } else if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      onPick(cursor);
      onClose?.();
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onClose?.();
    }
  };

  const quick: { label: string; iso: string }[] = [
    { label: "Today", iso: today },
    { label: "Tomorrow", iso: addDays(today, 1) },
    { label: "Next Monday", iso: parseDate("mon", today) ?? today },
    { label: "In a week", iso: addDays(today, 7) },
  ];

  return (
    <div className="ui-datepicker">
      <input
        className="ui-input"
        data-autofocus
        autoFocus
        aria-label={label}
        aria-describedby={hintId}
        placeholder="Type a date: tomorrow, next fri, +2w, 15.01"
        value={text}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={onText}
        aria-invalid={text.trim() !== "" && !parsed}
      />
      <div id={hintId} className="ui-date-hint" aria-live="polite">
        {text.trim() === "" ? (value ? formatLong(value) : "No date") : parsed ? formatLong(parsed) : "This date is not clear. Try “15 Jan” or “next fri”."}
      </div>
      <div className="ui-date-quick">
        {quick.map((q) => (
          <button
            key={q.label}
            type="button"
            className="ui-btn ui-btn-small"
            onClick={() => {
              onPick(q.iso);
              onClose?.();
            }}
          >
            {q.label}
            <span className="ui-faint"> {formatDate(q.iso, today)}</span>
          </button>
        ))}
        {value && (
          <button
            type="button"
            className="ui-btn ui-btn-small ui-btn-ghost"
            onClick={() => {
              onPick(null);
              onClose?.();
            }}
          >
            Clear
          </button>
        )}
      </div>
      <div className="ui-cal-head">
        <button type="button" className="ui-icon-btn" aria-label="Previous month" onClick={() => setCursor(addMonths(cursor, -1))}>
          <Icon name="chevron-left" />
        </button>
        <span className="ui-cal-title" aria-live="polite">
          {monthTitle(cd.getUTCFullYear(), cd.getUTCMonth())}
        </span>
        <button type="button" className="ui-icon-btn" aria-label="Next month" onClick={() => setCursor(addMonths(cursor, 1))}>
          <Icon name="chevron-right" />
        </button>
      </div>
      <div ref={grid} role="grid" aria-label={monthTitle(cd.getUTCFullYear(), cd.getUTCMonth())} className="ui-cal" onKeyDown={onGrid}>
        <div role="row" className="ui-cal-row">
          {[1, 2, 3, 4, 5, 6, 0].map((d) => (
            <span key={d} role="columnheader" className="ui-cal-wd">
              {weekdayLabel(d).slice(0, 2)}
            </span>
          ))}
        </div>
        {weeks.map((w) => (
          <div key={w[0]} role="row" className="ui-cal-row">
            {w.map((iso) => {
              const out = toDate(iso).getUTCMonth() !== cd.getUTCMonth();
              const cls = `ui-cal-day${out ? " ui-cal-out" : ""}${iso === today ? " ui-cal-today" : ""}${iso === value ? " ui-cal-on" : ""}`;
              return (
                <button
                  key={iso}
                  type="button"
                  role="gridcell"
                  data-date={iso}
                  aria-selected={iso === value}
                  aria-label={formatLong(iso)}
                  aria-current={iso === today ? "date" : undefined}
                  tabIndex={iso === cursor ? 0 : -1}
                  className={cls}
                  onFocus={() => setGridFocus(true)}
                  onClick={() => {
                    onPick(iso);
                    onClose?.();
                  }}
                >
                  {toDate(iso).getUTCDate()}
                </button>
              );
            })}
          </div>
        ))}
      </div>
    </div>
  );
}

export interface DatePickerProps {
  value: string | null;
  onChange: (iso: string | null) => void;
  today: string;
  label: string;
  placeholder?: string;
  disabled?: boolean;
  /** danger: show the value in --danger (an overdue date). */
  danger?: boolean;
}

export function DatePicker({ value, onChange, today, label, placeholder = "Set date", disabled, danger }: DatePickerProps) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        ref={ref}
        type="button"
        className={`ui-date-trigger${danger ? " ui-danger-text" : ""}`}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={`${label}: ${value ? (formatDate(value, today) === formatLong(value) ? formatLong(value) : `${formatDate(value, today)}, ${formatLong(value)}`) : placeholder || "no date"}`}
        title={value ? formatLong(value) : undefined}
        disabled={disabled}
        onClick={() => setOpen((o) => !o)}
      >
        <Icon name="calendar" size={14} />
        {value ? <span className="ui-tnum">{formatDate(value, today)}</span> : <span className="ui-placeholder">{placeholder}</span>}
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} label={label} className="ui-date-pop" width={280}>
        <DateCalendar value={value} today={today} onPick={onChange} onClose={() => setOpen(false)} label={label} />
      </Popover>
    </>
  );
}
