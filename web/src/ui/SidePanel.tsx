// PeekPanel: a record over the list (crm-ux.md 3.1, 6.1). It keeps the list
// interactive; J/K (or the arrows in its header) walk to the next and
// previous record, ⌘↵ or the expand button opens the full page, Esc closes.
// The width is resizable from 400 to 720 px and remembered.

import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";

import { Icon } from "./icons";
import { IconButton } from "./Overlay";
import { useShortcut } from "./Shortcuts";

export const PANEL_MIN = 400;
export const PANEL_MAX = 720;
export const PANEL_DEFAULT = 480;
const PANEL_KEY = "aemarket.peek.width";

/** clampWidth keeps the panel between 400 and 720 px. */
export function clampWidth(w: number): number {
  return Math.max(PANEL_MIN, Math.min(PANEL_MAX, Math.round(w)));
}

function storedWidth(): number {
  try {
    const v = Number(window.localStorage.getItem(PANEL_KEY));
    return v ? clampWidth(v) : PANEL_DEFAULT;
  } catch {
    return PANEL_DEFAULT;
  }
}

export interface PeekPanelProps {
  title: ReactNode;
  /** label: the record's name as text, for the dialog's accessible name. */
  label: string;
  subtitle?: ReactNode;
  onClose: () => void;
  onPrev?: () => void;
  onNext?: () => void;
  onExpand?: () => void;
  /** expandLabel: the words of the button that opens the full page;
   *  without it the button is an icon. */
  expandLabel?: string;
  /** position: "3 of 42" in the header. */
  position?: string;
  actions?: ReactNode;
  children: ReactNode;
}

export function PeekPanel({ title, label, subtitle, onClose, onPrev, onNext, onExpand, expandLabel, position, actions, children }: PeekPanelProps) {
  const [width, setWidth] = useState(() => (typeof window === "undefined" ? PANEL_DEFAULT : storedWidth()));
  const ref = useRef<HTMLElement>(null);

  useShortcut("escape", onClose, { label: "Close the side panel", group: "Lists and boards", allowInInput: false });
  useShortcut("j", () => onNext?.(), { label: "Next record in the panel", group: "Lists and boards", enabled: !!onNext });
  useShortcut("k", () => onPrev?.(), { label: "Previous record in the panel", group: "Lists and boards", enabled: !!onPrev });
  useShortcut("mod+enter", () => onExpand?.(), { label: "Open the full page", group: "Lists and boards", enabled: !!onExpand });

  useEffect(() => {
    try {
      window.localStorage.setItem(PANEL_KEY, String(width));
    } catch {
      // the width is a convenience; storage may be unavailable
    }
  }, [width]);

  const startResize = (e: ReactPointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    const x0 = e.clientX;
    const w0 = width;
    const move = (ev: PointerEvent) => setWidth(clampWidth(w0 + (x0 - ev.clientX)));
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  };

  return (
    <aside ref={ref} className="ui-peek" role="dialog" aria-modal="false" aria-label={label} style={{ width }}>
      <div
        className="ui-peek-resize"
        role="separator"
        aria-orientation="vertical"
        aria-label="Resize the panel"
        aria-valuemin={PANEL_MIN}
        aria-valuemax={PANEL_MAX}
        aria-valuenow={width}
        tabIndex={0}
        onPointerDown={startResize}
        onKeyDown={(e) => {
          if (e.key === "ArrowLeft") {
            e.preventDefault();
            setWidth((w) => clampWidth(w + 16));
          } else if (e.key === "ArrowRight") {
            e.preventDefault();
            setWidth((w) => clampWidth(w - 16));
          }
        }}
      />
      <header className="ui-peek-head">
        <div className="ui-peek-nav">
          <IconButton icon="chevron-up" label="Previous record" shortcut="k" onClick={onPrev} disabled={!onPrev} />
          <IconButton icon="chevron-down" label="Next record" shortcut="j" onClick={onNext} disabled={!onNext} />
          {position && <span className="ui-faint ui-tnum ui-peek-pos">{position}</span>}
        </div>
        <span className="ui-toolbar-gap" />
        {actions}
        {onExpand && expandLabel && (
          <button type="button" className="ui-btn ui-btn-small" aria-keyshortcuts="Meta+Enter Control+Enter" onClick={onExpand}>
            <Icon name="expand" size={14} />
            {expandLabel}
          </button>
        )}
        {onExpand && !expandLabel && <IconButton icon="expand" label="Open the full page" shortcut="mod+enter" onClick={onExpand} />}
        <IconButton icon="x" label="Close" shortcut="escape" onClick={onClose} />
      </header>
      <div className="ui-peek-title">
        <h2>{title}</h2>
        {subtitle && <div className="ui-peek-sub">{subtitle}</div>}
      </div>
      <div className="ui-peek-body">{children}</div>
    </aside>
  );
}

/** peekNeighbours: previous and next ids of a record in a list. */
export function peekNeighbours(ids: string[], current: string): { prev?: string; next?: string; position: string } {
  const i = ids.indexOf(current);
  return {
    prev: i > 0 ? ids[i - 1] : undefined,
    next: i >= 0 && i < ids.length - 1 ? ids[i + 1] : undefined,
    position: i >= 0 ? `${i + 1} of ${ids.length}` : "",
  };
}
