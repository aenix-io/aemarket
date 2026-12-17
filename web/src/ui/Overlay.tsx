// Floating UI: Portal, Popover (anchored, flips at viewport edges, focus trap,
// Esc, click outside), Menu (arrow keys, Home/End, type-ahead, submenus),
// Tooltip (label plus shortcut, 400 ms delay, instant between neighbours),
// Modal (dialog with focus trap) and Kbd.

import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";

import { Icon, type IconName } from "./icons";
import { formatKeys, isMac } from "./keys";
import { FOCUSABLE, place, step, trapNext, typeahead, type Align, type Rect, type Side } from "./overlay";

const useIsoLayoutEffect = typeof document === "undefined" ? useEffect : useLayoutEffect;

export function platformMac(): boolean {
  return typeof navigator !== "undefined" && isMac(navigator.platform || navigator.userAgent);
}

/** Portal renders into document.body; on the server it renders in place. */
export function Portal({ children }: { children: ReactNode }) {
  if (typeof document === "undefined") {
    return <>{children}</>;
  }
  return createPortal(children, document.body);
}

/** Kbd renders a shortcut spec as keys: "mod+k" → ⌘K or Ctrl K. */
export function Kbd({ keys, className }: { keys: string; className?: string }) {
  const steps = formatKeys(keys, platformMac());
  return (
    <span className={className ? `ui-kbd-group ${className}` : "ui-kbd-group"}>
      {steps.map((s, i) => (
        <kbd key={i} className="ui-kbd">
          {s}
        </kbd>
      ))}
    </span>
  );
}

function rectOf(el: Element): Rect {
  const r = el.getBoundingClientRect();
  return { x: r.left, y: r.top, w: r.width, h: r.height };
}

function trapTab(e: KeyboardEvent<HTMLElement>, root: HTMLElement | null) {
  if (e.key !== "Tab" || !root) {
    return;
  }
  const items = Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE));
  if (items.length === 0) {
    e.preventDefault();
    return;
  }
  const cur = items.indexOf(document.activeElement as HTMLElement);
  const next = trapNext(items.length, cur, e.shiftKey);
  e.preventDefault();
  items[next]?.focus();
}

export interface PopoverProps {
  open: boolean;
  onClose: () => void;
  anchor: RefObject<HTMLElement | null>;
  children: ReactNode;
  side?: Side;
  align?: Align;
  role?: "dialog" | "menu" | "listbox";
  label?: string;
  className?: string;
  /** trap: keep Tab inside the popover (dialog-like popovers). */
  trap?: boolean;
  /** autoFocus: focus the first focusable element when opened. */
  autoFocus?: boolean;
  width?: number;
}

/** Popover floats next to its anchor, flipping when the wanted side does not
 *  fit, and closes on Esc or a press outside; focus returns to the anchor. */
export function Popover({ open, onClose, anchor, children, side = "bottom", align = "start", role = "dialog", label, className, trap = true, autoFocus = true, width }: PopoverProps) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ x: number; y: number; side: Side } | null>(null);

  useIsoLayoutEffect(() => {
    if (!open || !anchor.current || !ref.current) {
      return;
    }
    const measure = () => {
      if (!anchor.current || !ref.current) {
        return;
      }
      const f = ref.current.getBoundingClientRect();
      setPos(place(rectOf(anchor.current), { w: f.width, h: f.height }, { w: window.innerWidth, h: window.innerHeight }, side, align));
    };
    measure();
    window.addEventListener("resize", measure);
    window.addEventListener("scroll", measure, true);
    return () => {
      window.removeEventListener("resize", measure);
      window.removeEventListener("scroll", measure, true);
    };
  }, [open, side, align]);

  useEffect(() => {
    if (!open) {
      return;
    }
    const anchorEl = anchor.current;
    if (autoFocus) {
      const first = ref.current?.querySelector<HTMLElement>("[data-autofocus]") ?? ref.current?.querySelector<HTMLElement>(FOCUSABLE);
      (first ?? ref.current)?.focus({ preventScroll: true });
    }
    const onDown = (e: PointerEvent) => {
      const t = e.target as Node;
      if (ref.current?.contains(t) || anchorEl?.contains(t)) {
        return;
      }
      onClose();
    };
    document.addEventListener("pointerdown", onDown, true);
    const pop = ref.current;
    return () => {
      document.removeEventListener("pointerdown", onDown, true);
      // The popover may already be gone from the page: focus that was in it
      // falls back to <body>, and then it returns to the anchor. Focus moved
      // elsewhere on purpose (a press outside) stays where it went.
      const at = document.activeElement;
      if (anchorEl && anchorEl.isConnected && (!at || at === document.body || pop?.contains(at) || !at.isConnected)) {
        anchorEl.focus({ preventScroll: true });
      }
    };
  }, [open]);

  if (!open) {
    return null;
  }
  // a popover never runs past a narrow window: 8 px margin on each side
  const maxWidth = "calc(100vw - 16px)";
  const style: CSSProperties = pos ? { left: pos.x, top: pos.y, width, maxWidth } : { left: -9999, top: -9999, width, maxWidth };
  return (
    <Portal>
      <div
        ref={ref}
        role={role}
        aria-label={label}
        aria-modal={role === "dialog" && trap ? true : undefined}
        tabIndex={-1}
        className={`ui-popover${className ? ` ${className}` : ""}`}
        data-side={pos?.side ?? side}
        style={style}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.stopPropagation();
            e.preventDefault();
            onClose();
            return;
          }
          if (trap) {
            trapTab(e, ref.current);
          }
        }}
      >
        {children}
      </div>
    </Portal>
  );
}

export interface MenuItem {
  id: string;
  label: string;
  icon?: IconName;
  shortcut?: string;
  danger?: boolean;
  disabled?: boolean;
  /** hint: why the item is disabled, or extra detail shown on the right. */
  hint?: string;
  checked?: boolean;
  run?: () => void;
  items?: MenuItem[];
  divider?: boolean;
}

export interface MenuProps {
  open: boolean;
  onClose: () => void;
  anchor: RefObject<HTMLElement | null>;
  items: MenuItem[];
  label: string;
  side?: Side;
  align?: Align;
}

/** Menu: a popover with role="menu"; arrows move, Home/End jump, typing a
 *  letter jumps by label, Enter/Space run, → opens a submenu, ← closes it. */
export function Menu({ open, onClose, anchor, items, label, side, align }: MenuProps) {
  const [path, setPath] = useState<MenuItem[]>([]);
  const list = path.length ? (path[path.length - 1].items ?? []) : items;
  const actionable = list.filter((i) => !i.divider);
  const [active, setActive] = useState(0);
  const buffer = useRef({ text: "", at: 0 });
  const refs = useRef<(HTMLButtonElement | null)[]>([]);

  useEffect(() => {
    if (open) {
      setPath([]);
      setActive(step(items.filter((i) => !i.divider).length, -1, 1, (i) => !!items.filter((x) => !x.divider)[i]?.disabled));
    }
  }, [open]);

  useEffect(() => {
    refs.current[active]?.focus({ preventScroll: true });
  }, [active, path, open]);

  const run = (it: MenuItem) => {
    if (it.disabled) {
      return;
    }
    if (it.items) {
      setPath([...path, it]);
      setActive(0);
      return;
    }
    it.run?.();
    onClose();
  };

  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const dis = (i: number) => !!actionable[i]?.disabled;
    switch (e.key) {
      case "ArrowDown":
        e.preventDefault();
        setActive((a) => step(actionable.length, a, 1, dis));
        return;
      case "ArrowUp":
        e.preventDefault();
        setActive((a) => step(actionable.length, a, -1, dis));
        return;
      case "Home":
        e.preventDefault();
        setActive(step(actionable.length, -1, 1, dis));
        return;
      case "End":
        e.preventDefault();
        setActive(step(actionable.length, actionable.length, -1, dis));
        return;
      case "ArrowRight":
        if (actionable[active]?.items) {
          e.preventDefault();
          run(actionable[active]);
        }
        return;
      case "ArrowLeft":
      case "Backspace":
        if (path.length) {
          e.preventDefault();
          setPath(path.slice(0, -1));
          setActive(0);
        }
        return;
      case "Enter":
      case " ":
        e.preventDefault();
        if (actionable[active]) {
          run(actionable[active]);
        }
        return;
      case "Tab":
        e.preventDefault();
        onClose();
        return;
    }
    if (e.key.length === 1 && !e.metaKey && !e.ctrlKey && !e.altKey) {
      const now = Date.now();
      buffer.current = { text: now - buffer.current.at > 500 ? e.key : buffer.current.text + e.key, at: now };
      const i = typeahead(
        actionable.map((x) => x.label),
        buffer.current.text,
        active,
        dis,
      );
      if (i >= 0) {
        setActive(i);
      }
    }
  };

  let n = -1;
  return (
    <Popover open={open} onClose={onClose} anchor={anchor} role="menu" label={label} side={side} align={align} trap={false} autoFocus={false} className="ui-menu">
      <div onKeyDown={onKey}>
        {path.length > 0 && (
          <button type="button" className="ui-menu-back" onClick={() => setPath(path.slice(0, -1))} tabIndex={-1}>
            <Icon name="chevron-left" size={14} />
            {path[path.length - 1].label}
          </button>
        )}
        {list.map((it) => {
          if (it.divider) {
            return <div key={it.id} role="separator" className="ui-menu-sep" />;
          }
          const idx = ++n;
          return (
            <button
              key={it.id}
              ref={(el) => {
                refs.current[idx] = el;
              }}
              type="button"
              role={it.checked === undefined ? "menuitem" : "menuitemcheckbox"}
              aria-checked={it.checked}
              aria-disabled={it.disabled || undefined}
              aria-haspopup={it.items ? "menu" : undefined}
              title={it.disabled ? it.hint : undefined}
              tabIndex={idx === active ? 0 : -1}
              className={`ui-menu-item${it.danger ? " ui-menu-danger" : ""}${idx === active ? " ui-menu-active" : ""}`}
              onMouseEnter={() => !it.disabled && setActive(idx)}
              onClick={() => run(it)}
            >
              <span className="ui-menu-icon">{it.checked ? <Icon name="check" size={14} /> : it.icon ? <Icon name={it.icon} size={14} /> : null}</span>
              <span className="ui-menu-label">{it.label}</span>
              {it.hint && !it.disabled && <span className="ui-menu-hint">{it.hint}</span>}
              {it.shortcut && <Kbd keys={it.shortcut} />}
              {it.items && <Icon name="chevron-right" size={14} className="ui-menu-sub" />}
            </button>
          );
        })}
      </div>
    </Popover>
  );
}

/** MenuButton: a button that opens a Menu under itself. */
export function MenuButton({ label, items, children, className, icon, side, align }: { label: string; items: MenuItem[]; children?: ReactNode; className?: string; icon?: IconName; side?: Side; align?: Align }) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        ref={ref}
        type="button"
        className={className ?? "ui-btn ui-btn-ghost"}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={children ? undefined : label}
        onClick={() => setOpen((o) => !o)}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setOpen(true);
          }
        }}
      >
        {icon && <Icon name={icon} />}
        {children}
      </button>
      <Menu open={open} onClose={() => setOpen(false)} anchor={ref} items={items} label={label} side={side} align={align} />
    </>
  );
}

// Tooltips share one clock: when one closed within 300 ms, the next opens at
// once, so moving along a toolbar does not wait 400 ms per button.
let lastTipClose = 0;
export const TIP_DELAY = 400;
export const TIP_WARM = 300;

/** tipDelay: how long a tooltip waits before it shows. */
export function tipDelay(now: number, lastClose: number): number {
  return now - lastClose < TIP_WARM ? 0 : TIP_DELAY;
}

export function Tooltip({ label, shortcut, children, side = "top" }: { label: string; shortcut?: string; children: ReactNode; side?: Side }) {
  const ref = useRef<HTMLSpanElement>(null);
  const [open, setOpen] = useState(false);
  const timer = useRef<number | undefined>(undefined);
  const id = useId();
  const show = useCallback(() => {
    window.clearTimeout(timer.current);
    const d = tipDelay(Date.now(), lastTipClose);
    if (d === 0) {
      setOpen(true);
    } else {
      timer.current = window.setTimeout(() => setOpen(true), d);
    }
  }, []);
  const hide = useCallback(() => {
    window.clearTimeout(timer.current);
    setOpen((o) => {
      if (o) {
        lastTipClose = Date.now();
      }
      return false;
    });
  }, []);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  return (
    <span
      ref={ref}
      className="ui-tip-anchor"
      aria-describedby={open ? id : undefined}
      onPointerEnter={show}
      onPointerLeave={hide}
      onFocus={show}
      onBlur={hide}
      onKeyDown={(e) => e.key === "Escape" && hide()}
    >
      {children}
      {open && <TooltipBubble id={id} anchor={ref} label={label} shortcut={shortcut} side={side} />}
    </span>
  );
}

function TooltipBubble({ id, anchor, label, shortcut, side }: { id: string; anchor: RefObject<HTMLElement | null>; label: string; shortcut?: string; side: Side }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ x: number; y: number } | null>(null);
  useIsoLayoutEffect(() => {
    if (anchor.current && ref.current) {
      const f = ref.current.getBoundingClientRect();
      setPos(place(rectOf(anchor.current), { w: f.width, h: f.height }, { w: window.innerWidth, h: window.innerHeight }, side, "center", 6));
    }
  }, []);
  return (
    <Portal>
      <div ref={ref} id={id} role="tooltip" className="ui-tooltip" style={pos ? { left: pos.x, top: pos.y } : { left: -9999, top: -9999 }}>
        {label}
        {shortcut && <Kbd keys={shortcut} />}
      </div>
    </Portal>
  );
}

/** IconButton: a toolbar button with an icon, an aria-label and a tooltip
 *  that shows the shortcut (crm-ux.md 2.7). */
export function IconButton({ icon, label, shortcut, onClick, pressed, disabled, className, size = 16 }: { icon: IconName; label: string; shortcut?: string; onClick?: () => void; pressed?: boolean; disabled?: boolean; className?: string; size?: number }) {
  return (
    <Tooltip label={label} shortcut={shortcut}>
      <button type="button" className={`ui-icon-btn${className ? ` ${className}` : ""}`} aria-label={label} aria-pressed={pressed} disabled={disabled} onClick={onClick}>
        <Icon name={icon} size={size} />
      </button>
    </Tooltip>
  );
}

export interface ModalProps {
  open: boolean;
  onClose: () => void;
  title: string;
  children: ReactNode;
  footer?: ReactNode;
  width?: number;
  /** describedBy: the id of the text that explains the dialog. */
  describedBy?: string;
}

/** Modal: a centred dialog with a scrim, a focus trap, Esc to close and focus
 *  returned to where it was. Used only when several required fields are
 *  created at once (crm-ux.md principle 3) and for the shortcut sheet. */
export function Modal({ open, onClose, title, children, footer, width = 520, describedBy }: ModalProps) {
  const ref = useRef<HTMLDivElement>(null);
  const titleId = useId();
  useEffect(() => {
    if (!open) {
      return;
    }
    const prev = document.activeElement as HTMLElement | null;
    const first = ref.current?.querySelector<HTMLElement>("[data-autofocus]") ?? ref.current?.querySelector<HTMLElement>(FOCUSABLE);
    (first ?? ref.current)?.focus({ preventScroll: true });
    return () => prev?.focus?.({ preventScroll: true });
  }, [open]);
  if (!open) {
    return null;
  }
  return (
    <Portal>
      <div className="ui-scrim" onPointerDown={(e) => e.target === e.currentTarget && onClose()}>
        <div
          ref={ref}
          role="dialog"
          aria-modal="true"
          aria-labelledby={titleId}
          aria-describedby={describedBy}
          tabIndex={-1}
          className="ui-modal"
          style={{ width }}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              e.stopPropagation();
              onClose();
              return;
            }
            trapTab(e, ref.current);
          }}
        >
          <header className="ui-modal-head">
            <h2 id={titleId}>{title}</h2>
            <button type="button" className="ui-icon-btn" aria-label="Close" onClick={onClose}>
              <Icon name="x" />
            </button>
          </header>
          <div className="ui-modal-body">{children}</div>
          {footer && <footer className="ui-modal-foot">{footer}</footer>}
        </div>
      </div>
    </Portal>
  );
}
