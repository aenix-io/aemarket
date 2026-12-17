// Drag and drop on pointer events (crm-ux.md 15.2), the pure part: the
// session state machine (press, 4 px threshold or a 250 ms long press on
// touch, drag, drop, cancel), hit testing against rects measured at drag
// start, the insertion index, auto-scroll speed at 48 px edges, and list
// moves. useDrag.ts wires it to the DOM; tests drive it with synthetic
// pointer events.

import type { Rect } from "./overlay";

export interface Point {
  x: number;
  y: number;
}

export type Axis = "x" | "y";

export interface DropTarget {
  id: string;
  rect: Rect;
  /** items: the rects of the target's items in order, without the dragged one. */
  items: Rect[];
  axis: Axis;
}

export interface Hit {
  target: string;
  index: number;
}

export const DRAG_THRESHOLD = 4;
export const LONG_PRESS_MS = 250;
export const EDGE = 48;
export const MAX_SCROLL = 18;

function inside(r: Rect, p: Point): boolean {
  return p.x >= r.x && p.x <= r.x + r.w && p.y >= r.y && p.y <= r.y + r.h;
}

/** insertionIndex: the slot before the first item whose middle lies after the
 *  point along the axis; the end when there is none. */
export function insertionIndex(items: Rect[], p: Point, axis: Axis): number {
  for (let i = 0; i < items.length; i++) {
    const r = items[i];
    const mid = axis === "y" ? r.y + r.h / 2 : r.x + r.w / 2;
    if ((axis === "y" ? p.y : p.x) < mid) {
      return i;
    }
  }
  return items.length;
}

/** hitTest: the target under the point and the insertion index in it. */
export function hitTest(targets: DropTarget[], p: Point): Hit | null {
  for (const t of targets) {
    if (inside(t.rect, p)) {
      return { target: t.id, index: insertionIndex(t.items, p, t.axis) };
    }
  }
  return null;
}

/** scrollSpeed: how fast a container scrolls while the pointer is inside
 *  its 48 px edge zone, proportional to the depth into the zone; 0 outside. */
export function scrollSpeed(r: Rect, p: Point, edge = EDGE, max = MAX_SCROLL): Point {
  const along = (pos: number, start: number, size: number) => {
    if (pos < start || pos > start + size) {
      return 0;
    }
    if (pos < start + edge) {
      return -Math.ceil(((start + edge - pos) / edge) * max);
    }
    if (pos > start + size - edge) {
      return Math.ceil(((pos - (start + size - edge)) / edge) * max);
    }
    return 0;
  };
  const inX = p.y >= r.y && p.y <= r.y + r.h;
  const inY = p.x >= r.x && p.x <= r.x + r.w;
  return { x: inX ? along(p.x, r.x, r.w) : 0, y: inY ? along(p.y, r.y, r.h) : 0 };
}

export type Phase = "idle" | "pending" | "dragging";

export interface PointerLike {
  x: number;
  y: number;
  t: number;
  pointerType?: string;
}

export type DragOutcome = { kind: "none" } | { kind: "click" } | { kind: "start" } | { kind: "move"; hit: Hit | null } | { kind: "drop"; hit: Hit | null } | { kind: "cancel" };

/** DragSession is one press of one item. Mouse and pen start dragging after
 *  4 px of movement; touch needs a 250 ms press without moving, so a swipe
 *  still scrolls the list. A press that never starts a drag is a click. */
export class DragSession {
  phase: Phase = "idle";
  origin: Point = { x: 0, y: 0 };
  point: Point = { x: 0, y: 0 };
  hit: Hit | null = null;
  private downAt = 0;
  private touch = false;

  constructor(
    public item: string,
    private targets: () => DropTarget[],
    private threshold = DRAG_THRESHOLD,
    private longPress = LONG_PRESS_MS,
  ) {}

  private cached: DropTarget[] = [];

  down(e: PointerLike): DragOutcome {
    this.phase = "pending";
    this.origin = { x: e.x, y: e.y };
    this.point = this.origin;
    this.downAt = e.t;
    this.touch = e.pointerType === "touch";
    return { kind: "none" };
  }

  /** remeasure refreshes the cached target rects (after a scroll). */
  remeasure() {
    this.cached = this.targets();
  }

  move(e: PointerLike): DragOutcome {
    this.point = { x: e.x, y: e.y };
    if (this.phase === "pending") {
      const dist = Math.hypot(e.x - this.origin.x, e.y - this.origin.y);
      if (this.touch) {
        if (dist >= this.threshold) {
          if (e.t - this.downAt < this.longPress) {
            // the finger moved before the long press: it is a scroll
            this.phase = "idle";
            return { kind: "cancel" };
          }
          return this.start();
        }
        return { kind: "none" };
      }
      if (dist >= this.threshold) {
        return this.start();
      }
      return { kind: "none" };
    }
    if (this.phase === "dragging") {
      this.hit = hitTest(this.cached, this.point);
      return { kind: "move", hit: this.hit };
    }
    return { kind: "none" };
  }

  /** hold: a timer tick while pressed; on touch it starts the drag after the
   *  long-press delay. */
  hold(t: number): DragOutcome {
    if (this.phase === "pending" && this.touch && t - this.downAt >= this.longPress) {
      return this.start();
    }
    return { kind: "none" };
  }

  private start(): DragOutcome {
    this.phase = "dragging";
    this.cached = this.targets();
    this.hit = hitTest(this.cached, this.point);
    return { kind: "start" };
  }

  up(e: PointerLike): DragOutcome {
    this.point = { x: e.x, y: e.y };
    const was = this.phase;
    this.phase = "idle";
    if (was === "pending") {
      return { kind: "click" };
    }
    if (was === "dragging") {
      this.hit = hitTest(this.cached, this.point);
      return { kind: "drop", hit: this.hit };
    }
    return { kind: "none" };
  }

  cancel(): DragOutcome {
    const was = this.phase;
    this.phase = "idle";
    this.hit = null;
    return was === "idle" ? { kind: "none" } : { kind: "cancel" };
  }
}

/** reorder moves one element of a list to a new index. The index counts
 *  slots in the list without the moved element (as hitTest reports it). */
export function reorder<T>(list: readonly T[], from: number, to: number): T[] {
  const out = list.slice();
  const [x] = out.splice(from, 1);
  out.splice(Math.max(0, Math.min(to, out.length)), 0, x);
  return out;
}

/** moveBetween moves an element from one named list to another. */
export function moveBetween<T>(lists: Record<string, readonly T[]>, from: { list: string; index: number }, to: { list: string; index: number }): Record<string, T[]> {
  const out: Record<string, T[]> = {};
  for (const [k, v] of Object.entries(lists)) {
    out[k] = v.slice();
  }
  if (from.list === to.list) {
    out[from.list] = reorder(out[from.list], from.index, to.index);
    return out;
  }
  const [x] = out[from.list].splice(from.index, 1);
  const dest = out[to.list] ?? [];
  dest.splice(Math.max(0, Math.min(to.index, dest.length)), 0, x);
  out[to.list] = dest;
  return out;
}
