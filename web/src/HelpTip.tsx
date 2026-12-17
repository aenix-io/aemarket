// The help mark: a small circled "?" next to an element that shows a short
// explanation from help.ts (the English texts) on hover, on keyboard focus and on click.
// Hover and focus show it while they last; a click pins it open until a
// second click, Escape or a click elsewhere. A key without text draws
// nothing, so a mark can be placed before its text is written.
//
// The trigger is a span with role="button", not a <button>: marks sit inside
// <label>s (where a button would become the label's control) and next to
// sort buttons in table headers. Its accessible name is the short "Help" and
// the text is its description, so a heading or a label that holds a mark is
// not read out with the whole explanation. The target is 24 px square (WCAG
// 2.5.8) around a smaller drawn circle.

import { useEffect, useId, useLayoutEffect, useReducer, useRef, useState, type KeyboardEvent, type MouseEvent } from "react";
import { createPortal } from "react-dom";

import { HELP } from "./help";

/** helpText: the text of a key, trimmed; "" when the key is missing or empty. Pure. */
export function helpText(id: string, table: Readonly<Record<string, string>> = HELP): string {
  return (table[id] ?? "").trim();
}

/** helpParagraphs: a text split into paragraphs on blank lines. Pure. */
export function helpParagraphs(text: string): string[] {
  return text
    .split(/\n\s*\n/)
    .map((p) => p.trim())
    .filter(Boolean);
}

/** The popover's state: open, and whether a click pinned it open. */
export interface TipState {
  open: boolean;
  pinned: boolean;
}

export type TipEvent = "enter" | "leave" | "focus" | "blur" | "click" | "escape" | "outside";

export const TIP_CLOSED: TipState = { open: false, pinned: false };

/** tipReducer: hover and focus open it while they last, a click pins or unpins it, Escape and an outside click close it. Pure. */
export function tipReducer(s: TipState, e: TipEvent): TipState {
  switch (e) {
    case "enter":
    case "focus":
      return s.open ? s : { open: true, pinned: s.pinned };
    case "leave":
    case "blur":
      return s.pinned ? s : TIP_CLOSED;
    case "click":
      return s.pinned ? TIP_CLOSED : { open: true, pinned: true };
    case "escape":
    case "outside":
      return TIP_CLOSED;
  }
  return s;
}

export interface Box {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

/** HELP_NAME: the accessible name of every mark; the text itself is the mark's description. */
export const HELP_NAME = "Help";

/** TIP_GAP: the space between the mark and the popover, and the popover and the viewport's edge. */
export const TIP_GAP = 8;

/** placeTip: where the popover goes — below the mark, or above when it does not fit below and fits better above;
 *  centred on the mark and kept inside the viewport. Pure. */
export function placeTip(anchor: Box, size: { w: number; h: number }, viewport: { w: number; h: number }, gap = TIP_GAP): { left: number; top: number; above: boolean } {
  const below = viewport.h - anchor.bottom - gap;
  const aboveRoom = anchor.top - gap;
  const above = size.h + gap > below && aboveRoom > below;
  const centre = (anchor.left + anchor.right) / 2;
  const left = Math.max(gap, Math.min(viewport.w - size.w - gap, centre - size.w / 2));
  const rawTop = above ? anchor.top - gap - size.h : anchor.bottom + gap;
  const top = Math.max(gap, Math.min(viewport.h - size.h - gap, rawTop));
  return { left: Math.max(gap, left), top, above };
}

/** HelpLegend: a line of named marks that explain the parts of the rows below it (one mark per part, not per row);
 *  the parts without text are left out, and the line with them. */
export function HelpLegend({ items, fb, table = HELP }: { items: readonly { id: string; label: string }[]; fb?: string; table?: Readonly<Record<string, string>> }) {
  const shown = items.filter((x) => helpText(x.id, table));
  if (shown.length === 0) {
    return null;
  }
  return (
    <div className="help-legend" data-fb={fb}>
      {shown.map((x) => (
        <span key={x.id}>
          {x.label}
          <HelpTip id={x.id} table={table} />
        </span>
      ))}
    </div>
  );
}

export function HelpTip({ id, table = HELP, className }: { id: string; table?: Readonly<Record<string, string>>; className?: string }) {
  const text = helpText(id, table);
  const [state, dispatch] = useReducer(tipReducer, TIP_CLOSED);
  const trigger = useRef<HTMLSpanElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState<{ left: number; top: number } | null>(null);
  const popId = `help-${useId().replace(/:/g, "")}`;
  const descId = `${popId}-d`;

  // Escape and a click elsewhere close it; Escape is taken before the
  // screen's own handlers (the side panel closes on Escape too).
  useEffect(() => {
    if (!state.open) {
      return;
    }
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        dispatch("escape");
      }
    };
    const onDown = (e: Event) => {
      const t = e.target as Node | null;
      if (t && !trigger.current?.contains(t) && !pop.current?.contains(t)) {
        dispatch("outside");
      }
    };
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("mousedown", onDown, true);
    document.addEventListener("touchstart", onDown, true);
    return () => {
      document.removeEventListener("keydown", onKey, true);
      document.removeEventListener("mousedown", onDown, true);
      document.removeEventListener("touchstart", onDown, true);
    };
  }, [state.open]);

  // Placed once it is drawn and measured, and again on scroll and resize.
  useLayoutEffect(() => {
    if (!state.open) {
      setAt(null);
      return;
    }
    const place = () => {
      const a = trigger.current?.getBoundingClientRect();
      const p = pop.current?.getBoundingClientRect();
      if (!a || !p) {
        return;
      }
      const spot = placeTip(a, { w: p.width, h: p.height }, { w: window.innerWidth, h: window.innerHeight });
      setAt({ left: spot.left, top: spot.top });
    };
    place();
    window.addEventListener("scroll", place, true);
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("scroll", place, true);
      window.removeEventListener("resize", place);
    };
  }, [state.open]);

  if (!text) {
    return null;
  }
  const paragraphs = helpParagraphs(text);
  const click = (e: MouseEvent) => {
    // Inside a <label> the click would focus the label's control; in a table
    // header or a row it would sort or open the row.
    e.preventDefault();
    e.stopPropagation();
    dispatch("click");
  };
  const key = (e: KeyboardEvent) => {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      e.stopPropagation();
      dispatch("click");
    }
  };
  const popover =
    state.open && typeof document !== "undefined"
      ? createPortal(
          <div
            ref={pop}
            id={popId}
            role="tooltip"
            className={`help-pop${state.pinned ? " help-pop-pinned" : ""}`}
            style={at ? { left: at.left, top: at.top } : { left: -9999, top: 0, visibility: "hidden" }}
          >
            {paragraphs.map((p, i) => (
              <p key={i}>{p}</p>
            ))}
          </div>,
          document.body,
        )
      : null;
  return (
    <>
      <span
        ref={trigger}
        role="button"
        tabIndex={0}
        className={`help-tip${state.open ? " help-tip-on" : ""}${className ? ` ${className}` : ""}`}
        aria-label={HELP_NAME}
        aria-expanded={state.open}
        aria-describedby={descId}
        data-help={id}
        onClick={click}
        onKeyDown={key}
        onMouseEnter={() => dispatch("enter")}
        onMouseLeave={() => dispatch("leave")}
        onFocus={() => dispatch("focus")}
        onBlur={() => dispatch("blur")}
      >
        ?
      </span>
      <span id={descId} hidden>
        {paragraphs.join(" ")}
      </span>
      {popover}
    </>
  );
}
