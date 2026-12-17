// useDrag wires DragSession to the DOM (crm-ux.md 15.2): pointer capture on
// the pressed element, window listeners for move/up/cancel, Esc cancels,
// auto-scroll of the given containers at their 48 px edges, and target rects
// re-measured after every scroll. The dragged element is rendered by the
// caller as a clone in a fixed overlay from `state`.

import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";

import { DragSession, scrollSpeed, type Axis, type DropTarget, type Hit, type Point } from "./drag";

export interface DragState {
  item: string;
  point: Point;
  /** offset: where inside the element the pointer pressed. */
  offset: Point;
  size: { w: number; h: number };
  hit: Hit | null;
}

export interface UseDragOptions {
  /** getTargets measures the drop targets for the dragged item. */
  getTargets: (item: string) => DropTarget[];
  onDrop: (item: string, hit: Hit | null) => void;
  onClick?: (item: string) => void;
  onStart?: (item: string) => void;
  onCancel?: (item: string) => void;
  autoScroll?: () => (HTMLElement | null)[];
}

export function useDrag(opts: UseDragOptions) {
  const optsRef = useRef(opts);
  optsRef.current = opts;
  const [state, setState] = useState<DragState | null>(null);
  const session = useRef<DragSession | null>(null);
  const meta = useRef<{ offset: Point; size: { w: number; h: number } }>({ offset: { x: 0, y: 0 }, size: { w: 0, h: 0 } });
  const cleanup = useRef<(() => void) | null>(null);

  const end = useCallback(() => {
    cleanup.current?.();
    cleanup.current = null;
    session.current = null;
    setState(null);
  }, []);

  useEffect(() => () => cleanup.current?.(), []);

  const onPointerDown = useCallback(
    (item: string, e: ReactPointerEvent<HTMLElement>) => {
      if (e.button !== 0 || session.current) {
        return;
      }
      const el = e.currentTarget;
      const dragEl = (el.closest("[data-drag-id], [data-drag-section]") as HTMLElement | null) ?? el;
      const r = dragEl.getBoundingClientRect();
      meta.current = { offset: { x: e.clientX - r.left, y: e.clientY - r.top }, size: { w: r.width, h: r.height } };
      const s = new DragSession(item, () => optsRef.current.getTargets(item));
      session.current = s;
      s.down({ x: e.clientX, y: e.clientY, t: performance.now(), pointerType: e.pointerType });
      try {
        el.setPointerCapture?.(e.pointerId);
      } catch {
        // capture is best effort (synthetic events in tests have no pointer)
      }
      let raf = 0;
      const publish = () =>
        setState({ item, point: s.point, offset: meta.current.offset, size: meta.current.size, hit: s.hit });
      const loop = () => {
        const containers = optsRef.current.autoScroll?.() ?? [];
        let scrolled = false;
        for (const c of containers) {
          if (!c) {
            continue;
          }
          const cr = c.getBoundingClientRect();
          const v = scrollSpeed({ x: cr.left, y: cr.top, w: cr.width, h: cr.height }, s.point);
          if (v.x || v.y) {
            c.scrollBy(v.x, v.y);
            scrolled = true;
          }
        }
        if (scrolled) {
          s.remeasure();
          s.move({ x: s.point.x, y: s.point.y, t: performance.now() });
          publish();
        }
        raf = requestAnimationFrame(loop);
      };
      const holdTimer = window.setTimeout(() => {
        if (s.hold(performance.now()).kind === "start") {
          optsRef.current.onStart?.(item);
          publish();
          raf = requestAnimationFrame(loop);
        }
      }, 260);
      const onMove = (ev: PointerEvent) => {
        const was = s.phase;
        const out = s.move({ x: ev.clientX, y: ev.clientY, t: performance.now() });
        if (out.kind === "cancel") {
          end();
          return;
        }
        if (out.kind === "start") {
          optsRef.current.onStart?.(item);
          raf = requestAnimationFrame(loop);
        }
        if (s.phase === "dragging") {
          ev.preventDefault();
          publish();
        } else if (was === "idle") {
          end();
        }
      };
      const onUp = (ev: PointerEvent) => {
        const out = s.up({ x: ev.clientX, y: ev.clientY, t: performance.now() });
        end();
        if (out.kind === "click") {
          optsRef.current.onClick?.(item);
        } else if (out.kind === "drop") {
          optsRef.current.onDrop(item, out.hit);
        }
      };
      const onCancel = () => {
        const out = s.cancel();
        end();
        if (out.kind === "cancel") {
          optsRef.current.onCancel?.(item);
        }
      };
      const onKey = (ev: KeyboardEvent) => {
        if (ev.key === "Escape" && s.phase !== "idle") {
          ev.preventDefault();
          ev.stopPropagation();
          onCancel();
        }
      };
      const onScroll = () => {
        if (s.phase === "dragging") {
          s.remeasure();
        }
      };
      window.addEventListener("pointermove", onMove);
      window.addEventListener("pointerup", onUp);
      window.addEventListener("pointercancel", onCancel);
      window.addEventListener("keydown", onKey, true);
      window.addEventListener("scroll", onScroll, true);
      cleanup.current = () => {
        window.clearTimeout(holdTimer);
        cancelAnimationFrame(raf);
        window.removeEventListener("pointermove", onMove);
        window.removeEventListener("pointerup", onUp);
        window.removeEventListener("pointercancel", onCancel);
        window.removeEventListener("keydown", onKey, true);
        window.removeEventListener("scroll", onScroll, true);
      };
    },
    [end],
  );

  /** handleProps: spread on the element that starts a drag of item. */
  const handleProps = useCallback(
    (item: string) => ({
      onPointerDown: (e: ReactPointerEvent<HTMLElement>) => onPointerDown(item, e),
    }),
    [onPointerDown],
  );

  return { state, handleProps };
}

/** measureTargets reads drop targets from the DOM: every element with the
 *  target attribute (data-drop-id) under root is a target; its items are the
 *  descendants with the item attribute (data-drag-id), except the dragged
 *  one, whose nearest target is this one. */
export function measureTargets(root: HTMLElement | null, dragged: string, axis: Axis, targetAttr = "data-drop-id", itemAttr = "data-drag-id"): DropTarget[] {
  if (!root) {
    return [];
  }
  const rect = (el: Element) => {
    const r = el.getBoundingClientRect();
    return { x: r.left, y: r.top, w: r.width, h: r.height };
  };
  const tsel = `[${targetAttr}]`;
  return Array.from(root.querySelectorAll<HTMLElement>(tsel)).map((t) => ({
    id: t.getAttribute(targetAttr) ?? "",
    rect: rect(t),
    axis,
    items: Array.from(t.querySelectorAll<HTMLElement>(`[${itemAttr}]`))
      .filter((el) => el.closest(tsel) === t && el.getAttribute(itemAttr) !== dragged)
      .map(rect),
  }));
}
