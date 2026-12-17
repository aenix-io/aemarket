// Pure helpers of the floating UI: placement against the viewport with
// flipping, list navigation that skips disabled items, type-ahead, and the
// focus trap's next element. The components in Overlay.tsx call these.

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

export type Side = "bottom" | "top" | "right" | "left";
export type Align = "start" | "center" | "end";

export interface Placement {
  x: number;
  y: number;
  side: Side;
}

const OPPOSITE: Record<Side, Side> = { bottom: "top", top: "bottom", right: "left", left: "right" };

function fits(side: Side, a: Rect, f: { w: number; h: number }, view: { w: number; h: number }, gap: number): boolean {
  switch (side) {
    case "bottom":
      return a.y + a.h + gap + f.h <= view.h;
    case "top":
      return a.y - gap - f.h >= 0;
    case "right":
      return a.x + a.w + gap + f.w <= view.w;
    case "left":
      return a.x - gap - f.w >= 0;
  }
}

function clamp(v: number, lo: number, hi: number): number {
  return Math.max(lo, Math.min(hi, v));
}

/** place positions a floating box of size f next to the anchor a: on the
 *  wanted side, or the opposite one when it does not fit there and fits on
 *  the opposite; aligned along the other axis and clamped into the viewport
 *  with a margin. */
export function place(a: Rect, f: { w: number; h: number }, view: { w: number; h: number }, side: Side = "bottom", align: Align = "start", gap = 4, margin = 8): Placement {
  let s = side;
  if (!fits(s, a, f, view, gap) && fits(OPPOSITE[s], a, f, view, gap)) {
    s = OPPOSITE[s];
  }
  let x: number;
  let y: number;
  if (s === "bottom" || s === "top") {
    y = s === "bottom" ? a.y + a.h + gap : a.y - gap - f.h;
    x = align === "start" ? a.x : align === "end" ? a.x + a.w - f.w : a.x + (a.w - f.w) / 2;
  } else {
    x = s === "right" ? a.x + a.w + gap : a.x - gap - f.w;
    y = align === "start" ? a.y : align === "end" ? a.y + a.h - f.h : a.y + (a.h - f.h) / 2;
  }
  x = clamp(x, margin, Math.max(margin, view.w - f.w - margin));
  y = clamp(y, margin, Math.max(margin, view.h - f.h - margin));
  return { x: Math.round(x), y: Math.round(y), side: s };
}

/** step moves an index through n items by delta, skipping disabled ones and
 *  wrapping around; -1 when every item is disabled. */
export function step(n: number, from: number, delta: number, disabled: (i: number) => boolean = () => false): number {
  if (n === 0) {
    return -1;
  }
  let i = from;
  for (let k = 0; k < n; k++) {
    i = (((i + delta) % n) + n) % n;
    if (!disabled(i)) {
      return i;
    }
  }
  return -1;
}

/** typeahead finds the next item after from whose label starts with the
 *  typed buffer (case-insensitive); a buffer of one repeated letter cycles
 *  through the items starting with it. -1 when nothing matches. */
export function typeahead(labels: string[], buffer: string, from: number, disabled: (i: number) => boolean = () => false): number {
  const q = buffer.toLowerCase();
  if (!q) {
    return -1;
  }
  const same = q.split("").every((ch) => ch === q[0]);
  const needle = same ? q[0] : q;
  const n = labels.length;
  const start = same || q.length === 1 ? from + 1 : from;
  for (let k = 0; k < n; k++) {
    const i = (((start + k) % n) + n) % n;
    if (!disabled(i) && labels[i].toLowerCase().startsWith(needle)) {
      return i;
    }
  }
  return -1;
}

/** trapNext is the element index Tab moves to inside a focus trap of n
 *  elements: forward wraps from the last to the first, Shift+Tab back. */
export function trapNext(n: number, current: number, back: boolean): number {
  if (n === 0) {
    return -1;
  }
  if (current < 0) {
    return back ? n - 1 : 0;
  }
  return back ? (current - 1 + n) % n : (current + 1) % n;
}

/** FOCUSABLE selects what Tab can reach inside a container. */
export const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"]), [contenteditable="true"]';
