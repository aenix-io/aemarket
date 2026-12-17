// Geometry of the pipeline charts, pure: bar paths (square at the baseline,
// 4px rounded at the data end), band layout (bars capped at 24px, 2px apart
// in a group), axis ticks, label thinning.

import { niceMax } from "./format";

const R = 4;
const MAX_BAR = 24;
const GAP = 2;

const n = (v: number) => String(Math.round(v * 100) / 100);

/** columnPath: a column from the baseline (y + h) up to y. */
export function columnPath(x: number, y: number, w: number, h: number): string {
  if (h <= 0 || w <= 0) {
    return "";
  }
  const r = Math.min(R, w / 2, h);
  const base = y + h;
  return `M${n(x)},${n(base)}V${n(y + r)}Q${n(x)},${n(y)} ${n(x + r)},${n(y)}H${n(x + w - r)}Q${n(x + w)},${n(y)} ${n(x + w)},${n(y + r)}V${n(base)}Z`;
}

/** hbarPath: a bar from the baseline at x rightwards by w. */
export function hbarPath(x: number, y: number, w: number, h: number): string {
  if (w <= 0 || h <= 0) {
    return "";
  }
  const r = Math.min(R, h / 2, w);
  return `M${n(x)},${n(y)}H${n(x + w - r)}Q${n(x + w)},${n(y)} ${n(x + w)},${n(y + r)}V${n(y + h - r)}Q${n(x + w)},${n(y + h)} ${n(x + w - r)},${n(y + h)}H${n(x)}Z`;
}

export interface BandLayout {
  band: number;
  bar: number;
  /** offset: the left edge of series s's bar in category i. */
  offset: (i: number, s: number) => number;
}

export function bandLayout(width: number, count: number, series: number): BandLayout {
  const band = count > 0 ? width / count : width;
  const room = band * 0.7 - GAP * (series - 1);
  const bar = Math.max(1, Math.min(MAX_BAR, room / series));
  const group = bar * series + GAP * (series - 1);
  return {
    band,
    bar,
    offset: (i, s) => i * band + (band - group) / 2 + s * (bar + GAP),
  };
}

/** ticks: zero to a nice axis top in `steps` even steps. */
export function ticks(max: number, steps: number): number[] {
  const top = niceMax(max);
  const out: number[] = [];
  for (let i = 0; i <= steps; i++) {
    out.push((top / steps) * i);
  }
  return out;
}

/** labelEvery: label every k-th category so labels at least `minPx` apart never collide. */
export function labelEvery(band: number, minPx: number): number {
  return Math.max(1, Math.ceil(minPx / Math.max(band, 1)));
}

/** countTicks: ticks for whole counts — never a fractional step: up to
 *  `steps` even steps of a nice top, or every integer when the top is small. */
export function countTicks(max: number, steps: number): number[] {
  const top = Math.max(1, Math.ceil(niceMax(Math.max(max, 1))));
  if (top <= steps) {
    return Array.from({ length: top + 1 }, (_, i) => i);
  }
  const step = Math.max(1, Math.ceil(niceMax(max / steps)));
  const out: number[] = [];
  for (let v = 0; v < top + step; v += step) {
    out.push(v);
    if (v >= max) {
      break;
    }
  }
  return out;
}

/** stack: the cumulative bottoms and tops of one column's segments, in order. */
export function stack(values: readonly number[]): { y0: number; y1: number }[] {
  let acc = 0;
  return values.map((v) => {
    const y0 = acc;
    acc += Math.max(0, v);
    return { y0, y1: acc };
  });
}

/** linePath: an SVG path through the points, broken where a point is
 *  missing (a month without the data to compute it). */
export function linePath(points: readonly ({ x: number; y: number } | null)[]): string {
  let d = "";
  let pen = false;
  for (const p of points) {
    if (!p) {
      pen = false;
      continue;
    }
    d += `${pen ? "L" : "M"}${n(p.x)},${n(p.y)}`;
    pen = true;
  }
  return d;
}

/** sparkPoints: the points of a sparkline of `values` in a w×h box, the
 *  lowest value at the bottom; a flat series lies in the middle. */
export function sparkPoints(values: readonly number[], w: number, h: number, pad = 2): { x: number; y: number }[] {
  if (values.length === 0) {
    return [];
  }
  const lo = Math.min(...values);
  const hi = Math.max(...values);
  const step = values.length > 1 ? (w - pad * 2) / (values.length - 1) : 0;
  return values.map((v, i) => ({
    x: pad + i * step,
    y: hi === lo ? h / 2 : pad + (h - pad * 2) * (1 - (v - lo) / (hi - lo)),
  }));
}

/** shortLabel: a label cut to max characters in the middle, so two long
 *  names that start alike stay apart ("Договор на…равлен" and "Договор
 *  по…дписан", not "Догово…" twice); the full name goes into a tooltip. */
export function shortLabel(label: string, max: number): string {
  if (label.length <= max) {
    return label;
  }
  const tail = Math.max(3, Math.floor((max - 1) * 0.4));
  const head = max - 1 - tail;
  return `${label.slice(0, head).trimEnd()}…${label.slice(label.length - tail).trimStart()}`;
}
