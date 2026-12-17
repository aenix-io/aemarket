// The pipeline charts in plain SVG: columns (one series, or a group of two
// with a legend) and horizontal bars. Thin marks from one baseline, hairline
// grid, a tooltip on hover and keyboard focus, and a table view of the same
// numbers behind every chart.

import { useEffect, useRef, useState, type ReactNode } from "react";

import { HelpTip } from "./HelpTip";
import { bandLayout, columnPath, countTicks, hbarPath, labelEvery, linePath, shortLabel, sparkPoints, stack, ticks } from "./chartgeom";

function useWidth(fallback: number): [React.RefObject<HTMLDivElement | null>, number] {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(fallback);
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === "undefined") {
      return;
    }
    const ro = new ResizeObserver(([entry]) => {
      const w = Math.floor(entry.contentRect.width);
      if (w > 0) {
        setWidth(w);
      }
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, width];
}

export interface Series {
  key: string;
  label: string;
  /** slot: the categorical colour slot (1–4), fixed per series meaning. */
  slot: Slot;
  values: number[];
  /** ghost: the comparison period, drawn in the same hue at 30%. */
  ghost?: boolean;
}

/** Slot: a categorical colour, in the fixed order of crm-ux.md 2.4. */
export type Slot = 1 | 2 | 3 | 4;

/** pickProps: what makes a chart's hit area open its records on click,
 *  Enter or Space. */
function pickProps(onPick: ((i: number) => void) | undefined, i: number) {
  if (!onPick) {
    // a focusable point that reads its value; the chart is a group of them
    return { role: "img" };
  }
  return {
    role: "button",
    className: "sales-hit sales-hit-pick",
    onClick: () => onPick(i),
    onKeyDown: (e: React.KeyboardEvent) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        onPick(i);
      }
    },
  };
}

function Legend({ series }: { series: readonly Series[] }) {
  if (series.length < 2) {
    return null;
  }
  return (
    <ul className="sales-legend">
      {series.map((s) => (
        <li key={s.key}>
          <span className={`sales-swatch sales-fill-${s.slot}${s.ghost ? " sales-ghost" : ""}`} aria-hidden="true" />
          {s.label}
        </li>
      ))}
    </ul>
  );
}

export function ChartFrame({
  title,
  help,
  subtitle,
  legend,
  controls,
  table,
  footnote,
  empty,
  children,
}: {
  title: string;
  help?: string;
  subtitle?: ReactNode;
  legend?: ReactNode;
  controls?: ReactNode;
  table: ReactNode;
  /** footnote: a line under the chart, such as what a sum leaves out. */
  footnote?: ReactNode;
  /** empty: the sentence shown over the frame when there is no data. */
  empty?: string;
  children: ReactNode;
}) {
  const [showTable, setShowTable] = useState(false);
  return (
    <figure className="sales-chart">
      <figcaption className="sales-chart-head">
        <span className="sales-chart-title">{title}</span>
        {help && <HelpTip id={help} />}
        {subtitle && <span className="sales-muted">{subtitle}</span>}
        {controls}
        <button type="button" className="sales-link-btn" aria-pressed={showTable} onClick={() => setShowTable((v) => !v)}>
          {showTable ? "Chart" : "Table"}
        </button>
      </figcaption>
      {!empty && legend}
      <div className="sales-chart-body">
        {showTable ? (
          table
        ) : empty ? (
          <div className="sales-chart-blank" aria-hidden="true" inert>
            {children}
          </div>
        ) : (
          children
        )}
        {empty && !showTable && <p className="sales-chart-empty">{empty}</p>}
      </div>
      {footnote && <div className="sales-chart-foot">{footnote}</div>}
    </figure>
  );
}

const H_PAD = { top: 12, right: 8, bottom: 22, left: 48 };

export function ColumnChart({
  title,
  help,
  subtitle,
  categories,
  series,
  format,
  exact,
  extra,
  extraLabel = "Deals",
  counts,
  height = 180,
  onPick,
  empty,
  footnote,
  controls,
}: {
  title: string;
  /** help: the key of the title's help mark (help.ru.ts). */
  help?: string;
  subtitle?: ReactNode;
  categories: readonly string[];
  series: readonly Series[];
  /** onPick: a click on category i opens what is behind it. */
  onPick?: (i: number) => void;
  empty?: string;
  footnote?: ReactNode;
  controls?: ReactNode;
  format: (v: number) => string;
  exact: (v: number) => string;
  /** extra: one more line in the tooltip and the table per category (counts). */
  extra?: (i: number) => string;
  extraLabel?: string;
  /** counts: whole numbers — the axis steps by integers. */
  counts?: boolean;
  height?: number;
}) {
  const [ref, width] = useWidth(560);
  const [active, setActive] = useState<number | null>(null);
  const plotW = Math.max(40, width - H_PAD.left - H_PAD.right);
  const plotH = height - H_PAD.top - H_PAD.bottom;
  const max = Math.max(0, ...series.flatMap((s) => s.values));
  const tk = counts ? countTicks(max, height < 150 ? 2 : 4) : ticks(max, 4);
  const top = tk[tk.length - 1];
  const layout = bandLayout(plotW, categories.length, series.length);
  const every = labelEvery(layout.band, 52);
  const y = (v: number) => H_PAD.top + plotH - (v / top) * plotH;
  // The one direct label: the largest value of the first series.
  const first = series[0]?.values ?? [];
  const peak = first.length ? first.indexOf(Math.max(...first)) : -1;

  const table = (
    <div className="sales-table-wrap">
      <table className="sales-table sales-table-compact">
        <thead>
          <tr>
            <th scope="col"> </th>
            {series.map((s) => (
              <th key={s.key} scope="col" className="sales-num">
                {s.label}
              </th>
            ))}
            {extra && <th scope="col" className="sales-num">{extraLabel}</th>}
          </tr>
        </thead>
        <tbody>
          {categories.map((c, i) => (
            <tr key={c}>
              <th scope="row">{c}</th>
              {series.map((s) => (
                <td key={s.key} className="sales-num" title={exact(s.values[i] ?? 0)}>
                  {format(s.values[i] ?? 0)}
                </td>
              ))}
              {extra && <td className="sales-num">{extra(i)}</td>}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );

  return (
    <ChartFrame title={title} help={help} subtitle={subtitle} legend={<Legend series={series} />} table={table} empty={empty} footnote={footnote} controls={controls}>
      <div ref={ref} className="sales-chart-plot" onMouseLeave={() => setActive(null)}>
        <svg width={width} height={height} role="group" aria-label={title}>
          {tk.map((t) => (
            <g key={t}>
              <line className={t === 0 ? "sales-axis" : "sales-grid"} x1={H_PAD.left} x2={H_PAD.left + plotW} y1={y(t)} y2={y(t)} />
              <text className="sales-tick" x={H_PAD.left - 6} y={y(t)} dy="0.32em" textAnchor="end">
                {format(t)}
              </text>
            </g>
          ))}
          {categories.map((c, i) => (
            <g key={c} className={active !== null && active !== i ? "sales-mark-dim" : undefined}>
              {series.map((s, si) => {
                const v = s.values[i] ?? 0;
                const x = H_PAD.left + layout.offset(i, si);
                return <path key={s.key} className={`sales-fill-${s.slot}${s.ghost ? " sales-ghost" : ""}`} d={columnPath(x, y(v), layout.bar, y(0) - y(v))} />;
              })}
              {i % every === 0 && (
                <text className="sales-tick" x={H_PAD.left + layout.band * (i + 0.5)} y={height - 6} textAnchor="middle">
                  {c}
                </text>
              )}
              {i === peak && first[i] > 0 && (
                <text
                  className="sales-value-label"
                  x={H_PAD.left + layout.offset(i, 0) + layout.bar / 2}
                  y={y(first[i]) - 4}
                  textAnchor="middle"
                >
                  {format(first[i])}
                </text>
              )}
              <rect
                className="sales-hit"
                x={H_PAD.left + layout.band * i}
                y={H_PAD.top}
                width={layout.band}
                height={plotH}
                tabIndex={0}
                aria-label={`${c}: ${series.map((s) => `${s.label} ${exact(s.values[i] ?? 0)}`).join(", ")}${extra ? `, ${extra(i)}` : ""}`}
                {...pickProps(onPick, i)}
                onMouseEnter={() => setActive(i)}
                onFocus={() => setActive(i)}
                onBlur={() => setActive(null)}
              />
            </g>
          ))}
        </svg>
        {active !== null && (
          <div
            className="sales-tooltip"
            style={{
              left: Math.min(width - 160, Math.max(0, H_PAD.left + layout.band * (active + 0.5) - 80)),
              top: 0,
            }}
            role="presentation"
          >
            <div className="sales-tooltip-title">{categories[active]}</div>
            {series.map((s) => (
              <div key={s.key} className="sales-tooltip-row">
                <span className={`sales-key sales-stroke-${s.slot}${s.ghost ? " sales-ghost" : ""}`} aria-hidden="true" />
                <strong title={exact(s.values[active] ?? 0)}>{format(s.values[active] ?? 0)}</strong>
                <span className="sales-muted">{s.label}</span>
              </div>
            ))}
            {extra && <div className="sales-muted">{extra(active)}</div>}
          </div>
        )}
      </div>
    </ChartFrame>
  );
}

export interface BarRow {
  key: string;
  label: string;
  value: number;
  note: string;
  detail?: string;
}

const ROW_H = 28;
const BAR_H = 16;

export function BarChart({
  title,
  help,
  subtitle,
  rows,
  format,
  exact,
  onPick,
  controls,
  empty,
  footnote,
  labelHead = "Stage",
  noteHead = "Deals",
}: {
  title: string;
  /** help: the key of the title's help mark (help.ru.ts). */
  help?: string;
  subtitle?: ReactNode;
  rows: readonly BarRow[];
  format: (v: number) => string;
  exact: (v: number) => string;
  onPick?: (i: number) => void;
  controls?: ReactNode;
  empty?: string;
  footnote?: ReactNode;
  /** labelHead, noteHead: the table view's column titles. */
  labelHead?: string;
  noteHead?: string;
}) {
  const [ref, width] = useWidth(560);
  const [active, setActive] = useState<number | null>(null);
  const labelW = Math.min(160, Math.max(90, width * 0.28));
  const valueW = 96;
  const plotW = Math.max(20, width - labelW - valueW);
  const max = Math.max(0, ...rows.map((r) => r.value));
  const scale = (v: number) => (max > 0 ? (v / max) * plotW : 0);
  const height = rows.length * ROW_H + 4;

  const table = (
    <div className="sales-table-wrap">
      <table className="sales-table sales-table-compact">
        <thead>
          <tr>
            <th scope="col">{labelHead}</th>
            <th scope="col" className="sales-num">Value</th>
            <th scope="col" className="sales-num">{noteHead}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.key}>
              <th scope="row">{r.label}</th>
              <td className="sales-num" title={exact(r.value)}>
                {format(r.value)}
              </td>
              <td className="sales-num">{r.note}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );

  return (
    <ChartFrame title={title} help={help} subtitle={subtitle} table={table} controls={controls} empty={empty} footnote={footnote}>
      <div ref={ref} className="sales-chart-plot" onMouseLeave={() => setActive(null)}>
        <svg width={width} height={height} role="group" aria-label={title}>
          <line className="sales-axis" x1={labelW} x2={labelW} y1={0} y2={height} />
          {rows.map((r, i) => {
            const yTop = i * ROW_H + (ROW_H - BAR_H) / 2 + 2;
            const w = scale(r.value);
            return (
              <g key={r.key} className={active !== null && active !== i ? "sales-mark-dim" : undefined}>
                <text className="sales-tick sales-bar-label" x={labelW - 8} y={yTop + BAR_H / 2} dy="0.32em" textAnchor="end">
                  {shortLabel(r.label, 22)}
                  {r.label.length > 22 && <title>{r.label}</title>}
                </text>
                <path className="sales-fill-1" d={hbarPath(labelW, yTop, w, BAR_H)} />
                <text className="sales-value-label" x={labelW + w + 6} y={yTop + BAR_H / 2} dy="0.32em">
                  {format(r.value)} <tspan className="sales-tick">· {r.note}</tspan>
                </text>
                <rect
                  className="sales-hit"
                  x={0}
                  y={i * ROW_H}
                  width={width}
                  height={ROW_H}
                  tabIndex={0}
                  aria-label={`${r.label}: ${exact(r.value)}, ${r.note}${r.detail ? `, ${r.detail}` : ""}`}
                  {...pickProps(onPick, i)}
                  onMouseEnter={() => setActive(i)}
                  onFocus={() => setActive(i)}
                  onBlur={() => setActive(null)}
                />
              </g>
            );
          })}
        </svg>
        {active !== null && rows[active] && (
          <div
            className="sales-tooltip"
            style={{ left: Math.min(width - 180, labelW + 8), top: active * ROW_H + ROW_H }}
            role="presentation"
          >
            <div className="sales-tooltip-title">{rows[active].label}</div>
            <div className="sales-tooltip-row">
              <strong>{exact(rows[active].value)}</strong>
              <span className="sales-muted">{rows[active].note}</span>
            </div>
            {rows[active].detail && <div className="sales-muted">{rows[active].detail}</div>}
          </div>
        )}
      </div>
    </ChartFrame>
  );
}

// ---- stacked columns: one column per category, its segments in a fixed
// order, each segment's colour from a CSS class (the stage palette) ----

export interface StackKey {
  key: string;
  label: string;
  /** className: the class that colours the segment and its swatch. */
  className: string;
}

const S_PAD = { top: 12, right: 8, bottom: 22, left: 40 };
const SEG_GAP = 1.5;

export function StackedColumnChart({
  title,
  help,
  subtitle,
  categories,
  keys,
  values,
  controls,
  height = 240,
  format = String,
  onPick,
  empty,
  footnote,
}: {
  title: string;
  /** help: the key of the title's help mark (help.ru.ts). */
  help?: string;
  subtitle?: ReactNode;
  categories: readonly string[];
  keys: readonly StackKey[];
  /** values[i][k]: category i, key k (in `keys` order). */
  values: readonly (readonly number[])[];
  controls?: ReactNode;
  height?: number;
  /** format: how a value reads (counts by default). */
  format?: (v: number) => string;
  onPick?: (i: number) => void;
  empty?: string;
  footnote?: ReactNode;
}) {
  const [ref, width] = useWidth(560);
  const [active, setActive] = useState<number | null>(null);
  const padL = format === String ? S_PAD.left : 56;
  const plotW = Math.max(40, width - padL - S_PAD.right);
  const plotH = height - S_PAD.top - S_PAD.bottom;
  const totals = values.map((row) => row.reduce((a, v) => a + Math.max(0, v), 0));
  const tk = format === String ? countTicks(Math.max(0, ...totals), 4) : ticks(Math.max(0, ...totals), 4);
  const top = tk[tk.length - 1] || 1;
  const layout = bandLayout(plotW, categories.length, 1);
  const bar = Math.min(layout.band * 0.7, 40);
  const every = labelEvery(layout.band, 52);
  const y = (v: number) => S_PAD.top + plotH - (v / top) * plotH;

  const legend = (
    <ul className="sales-legend sales-legend-wrap">
      {keys.map((k) => (
        <li key={k.key}>
          <span className={`sales-swatch ${k.className}`} aria-hidden="true" />
          {k.label}
        </li>
      ))}
    </ul>
  );

  const table = (
    <div className="sales-table-wrap">
      <table className="sales-table sales-table-compact">
        <thead>
          <tr>
            <th scope="col"> </th>
            {keys.map((k) => (
              <th key={k.key} scope="col" className="sales-num">
                {k.label}
              </th>
            ))}
            <th scope="col" className="sales-num">
              Total
            </th>
          </tr>
        </thead>
        <tbody>
          {categories.map((c, i) => (
            <tr key={c}>
              <th scope="row">{c}</th>
              {keys.map((k, ki) => (
                <td key={k.key} className="sales-num">
                  {format(values[i]?.[ki] ?? 0)}
                </td>
              ))}
              <td className="sales-num">{format(totals[i])}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );

  return (
    <ChartFrame title={title} help={help} subtitle={subtitle} legend={legend} controls={controls} table={table} empty={empty} footnote={footnote}>
      <div ref={ref} className="sales-chart-plot" onMouseLeave={() => setActive(null)}>
        <svg width={width} height={height} role="group" aria-label={title}>
          {tk.map((t) => (
            <g key={t}>
              <line className={t === 0 ? "sales-axis" : "sales-grid"} x1={padL} x2={padL + plotW} y1={y(t)} y2={y(t)} />
              <text className="sales-tick" x={padL - 6} y={y(t)} dy="0.32em" textAnchor="end">
                {format(t)}
              </text>
            </g>
          ))}
          {categories.map((c, i) => {
            const x = padL + layout.band * i + (layout.band - bar) / 2;
            const segs = stack(values[i] ?? []);
            // The topmost non-empty segment gets the rounded end.
            let last = -1;
            segs.forEach((s, si) => {
              if (s.y1 > s.y0) {
                last = si;
              }
            });
            return (
              <g key={c} className={active !== null && active !== i ? "sales-mark-dim" : undefined}>
                {segs.map((s, si) => {
                  if (s.y1 <= s.y0) {
                    return null;
                  }
                  const yTop = y(s.y1);
                  // A thin surface gap between neighbouring segments.
                  const h = Math.max(0.5, y(s.y0) - yTop - (si === 0 ? 0 : SEG_GAP));
                  return si === last ? (
                    <path key={keys[si]?.key ?? si} className={keys[si]?.className} d={columnPath(x, yTop, bar, h)} />
                  ) : (
                    <rect key={keys[si]?.key ?? si} className={keys[si]?.className} x={x} y={yTop} width={bar} height={h} />
                  );
                })}
                {i % every === 0 && (
                  <text className="sales-tick" x={padL + layout.band * (i + 0.5)} y={height - 6} textAnchor="middle">
                    {c}
                  </text>
                )}
                {i === categories.length - 1 && totals[i] > 0 && (
                  <text className="sales-value-label" x={x + bar / 2} y={y(totals[i]) - 4} textAnchor="middle">
                    {format(totals[i])}
                  </text>
                )}
                <rect
                  className="sales-hit"
                  x={padL + layout.band * i}
                  y={S_PAD.top}
                  width={layout.band}
                  height={plotH}
                  tabIndex={0}
                  aria-label={`${c}: ${keys.map((k, ki) => `${k.label} ${format(values[i]?.[ki] ?? 0)}`).join(", ")}, total ${format(totals[i])}`}
                  {...pickProps(onPick, i)}
                  onMouseEnter={() => setActive(i)}
                  onFocus={() => setActive(i)}
                  onBlur={() => setActive(null)}
                />
              </g>
            );
          })}
        </svg>
        {active !== null && (
          <div
            className="sales-tooltip"
            style={{
              left: Math.min(width - 170, Math.max(0, padL + layout.band * (active + 0.5) + (active > categories.length / 2 ? -190 : 20))),
              top: 0,
            }}
            role="presentation"
          >
            <div className="sales-tooltip-title">
              {categories[active]} · {format(totals[active])} in all
            </div>
            {[...keys].reverse().map((k) => {
              const ki = keys.indexOf(k);
              return (
                <div key={k.key} className="sales-tooltip-row">
                  <span className={`sales-swatch ${k.className}`} aria-hidden="true" />
                  <strong className="sales-tooltip-num">{format(values[active]?.[ki] ?? 0)}</strong>
                  <span className="sales-muted">{k.label}</span>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </ChartFrame>
  );
}

// ---- lines: a value per category (a rate per month), dots at each value,
// gaps where a value is missing; the comparison period dashed ----

export interface LineSeries {
  key: string;
  label: string;
  slot: Slot;
  values: readonly (number | null)[];
  ghost?: boolean;
}

const L_PAD = { top: 14, right: 12, bottom: 22, left: 44 };

export function LineChart({
  title,
  subtitle,
  categories,
  series,
  format,
  height = 180,
  max,
  onPick,
  extra,
  controls,
  empty,
  footnote,
}: {
  title: string;
  subtitle?: ReactNode;
  categories: readonly string[];
  series: readonly LineSeries[];
  format: (v: number) => string;
  height?: number;
  /** max: a fixed top of the axis (1 for a rate); the data's otherwise. */
  max?: number;
  onPick?: (i: number) => void;
  /** extra: one more line in the tooltip and the table per category. */
  extra?: (i: number) => string;
  controls?: ReactNode;
  empty?: string;
  footnote?: ReactNode;
}) {
  const [ref, width] = useWidth(560);
  const [active, setActive] = useState<number | null>(null);
  const plotW = Math.max(40, width - L_PAD.left - L_PAD.right);
  const plotH = height - L_PAD.top - L_PAD.bottom;
  const seen = series.flatMap((s) => s.values.filter((v): v is number => v !== null));
  const tk = ticks(max ?? Math.max(0, ...seen), 4);
  const top = tk[tk.length - 1] || 1;
  const band = categories.length > 0 ? plotW / categories.length : plotW;
  const every = labelEvery(band, 52);
  const x = (i: number) => L_PAD.left + band * (i + 0.5);
  const y = (v: number) => L_PAD.top + plotH - (v / top) * plotH;
  // Draw the comparison first, under the current period.
  const ordered = [...series].sort((a, b) => Number(!!b.ghost) - Number(!!a.ghost));
  const lastOf = (s: LineSeries) => {
    for (let i = s.values.length - 1; i >= 0; i--) {
      if (s.values[i] !== null) {
        return i;
      }
    }
    return -1;
  };

  const table = (
    <div className="sales-table-wrap">
      <table className="sales-table sales-table-compact">
        <thead>
          <tr>
            <th scope="col"> </th>
            {series.map((s) => (
              <th key={s.key} scope="col" className="sales-num">
                {s.label}
              </th>
            ))}
            {extra && <th scope="col" className="sales-num">Deals</th>}
          </tr>
        </thead>
        <tbody>
          {categories.map((c, i) => (
            <tr key={c}>
              <th scope="row">{c}</th>
              {series.map((s) => (
                <td key={s.key} className="sales-num">
                  {s.values[i] === null || s.values[i] === undefined ? "—" : format(s.values[i] as number)}
                </td>
              ))}
              {extra && <td className="sales-num">{extra(i)}</td>}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );

  return (
    <ChartFrame title={title} subtitle={subtitle} legend={<Legend series={series.map((s) => ({ ...s, values: [] }))} />} table={table} controls={controls} empty={empty} footnote={footnote}>
      <div ref={ref} className="sales-chart-plot" onMouseLeave={() => setActive(null)}>
        <svg width={width} height={height} role="group" aria-label={title}>
          {tk.map((t) => (
            <g key={t}>
              <line className={t === 0 ? "sales-axis" : "sales-grid"} x1={L_PAD.left} x2={L_PAD.left + plotW} y1={y(t)} y2={y(t)} />
              <text className="sales-tick" x={L_PAD.left - 6} y={y(t)} dy="0.32em" textAnchor="end">
                {format(t)}
              </text>
            </g>
          ))}
          {categories.map((c, i) =>
            i % every === 0 ? (
              <text key={c} className="sales-tick" x={x(i)} y={height - 6} textAnchor="middle">
                {c}
              </text>
            ) : null,
          )}
          {active !== null && <line className="sales-crosshair" x1={x(active)} x2={x(active)} y1={L_PAD.top} y2={L_PAD.top + plotH} />}
          {ordered.map((s) => {
            const pts = s.values.map((v, i) => (v === null || v === undefined ? null : { x: x(i), y: y(v) }));
            const last = lastOf(s);
            return (
              <g key={s.key} className={s.ghost ? "sales-ghost" : undefined}>
                <path className={`sales-line sales-stroke-line-${s.slot}${s.ghost ? " sales-line-ghost" : ""}`} d={linePath(pts)} />
                {!s.ghost &&
                  pts.map((p, i) =>
                    p ? <circle key={i} className={`sales-dot sales-fill-${s.slot}`} cx={p.x} cy={p.y} r={active === i ? 5 : 4} /> : null,
                  )}
                {!s.ghost && last >= 0 && (
                  <text className="sales-value-label" x={x(last)} y={y(s.values[last] as number) - 9} textAnchor="middle">
                    {format(s.values[last] as number)}
                  </text>
                )}
              </g>
            );
          })}
          {categories.map((c, i) => (
            <rect
              key={c}
              className="sales-hit"
              x={L_PAD.left + band * i}
              y={L_PAD.top}
              width={band}
              height={plotH}
              tabIndex={0}
              aria-label={`${c}: ${series.map((s) => `${s.label} ${s.values[i] === null || s.values[i] === undefined ? "no data" : format(s.values[i] as number)}`).join(", ")}${extra ? `, ${extra(i)}` : ""}`}
              {...pickProps(onPick, i)}
              onMouseEnter={() => setActive(i)}
              onFocus={() => setActive(i)}
              onBlur={() => setActive(null)}
            />
          ))}
        </svg>
        {active !== null && (
          <div className="sales-tooltip" style={{ left: Math.min(width - 170, Math.max(0, x(active) + (active > categories.length / 2 ? -180 : 12))), top: 0 }} role="presentation">
            <div className="sales-tooltip-title">{categories[active]}</div>
            {series.map((s) => (
              <div key={s.key} className="sales-tooltip-row">
                <span className={`sales-key sales-stroke-${s.slot}${s.ghost ? " sales-ghost" : ""}`} aria-hidden="true" />
                <strong className="sales-tooltip-num">{s.values[active] === null || s.values[active] === undefined ? "—" : format(s.values[active] as number)}</strong>
                <span className="sales-muted">{s.label}</span>
              </div>
            ))}
            {extra && <div className="sales-muted">{extra(active)}</div>}
          </div>
        )}
      </div>
    </ChartFrame>
  );
}

// ---- funnel bars: one bar per stage in stage order, the value as a light
// bar and the weighted value as a solid inner bar, the count in the label ----

export interface FunnelRow {
  key: string;
  label: string;
  /** value: the outer bar (the open value, or the count entered). */
  value: number;
  /** inner: the inner bar (weighted value, or the count that advanced). */
  inner?: number;
  /** note: the text after the value ("12 deals", "48% · 21 days"). */
  note: string;
}

const F_ROW = 30;
const F_BAR = 18;

export function FunnelBars({
  title,
  subtitle,
  rows,
  format,
  valueLabel,
  innerLabel,
  onPick,
  controls,
  empty,
  footnote,
  labelHead = "Stage",
}: {
  title: string;
  subtitle?: ReactNode;
  rows: readonly FunnelRow[];
  format: (v: number) => string;
  valueLabel: string;
  innerLabel?: string;
  onPick?: (i: number) => void;
  controls?: ReactNode;
  empty?: string;
  footnote?: ReactNode;
  labelHead?: string;
}) {
  const [ref, width] = useWidth(560);
  const [active, setActive] = useState<number | null>(null);
  const labelW = Math.min(190, Math.max(96, width * 0.32));
  const noteW = Math.max(150, Math.min(250, width * 0.3));
  // About 6.5px per character at the tick size.
  const maxChars = Math.max(8, Math.floor((labelW - 12) / 6.5));
  const plotW = Math.max(20, width - labelW - noteW);
  const max = Math.max(0, ...rows.map((r) => r.value));
  const scale = (v: number) => (max > 0 ? (v / max) * plotW : 0);
  const height = Math.max(1, rows.length) * F_ROW + 2;
  const legend = innerLabel ? (
    <ul className="sales-legend">
      <li>
        <span className="sales-swatch sales-fill-1 sales-outer" aria-hidden="true" />
        {valueLabel}
      </li>
      <li>
        <span className="sales-swatch sales-fill-1" aria-hidden="true" />
        {innerLabel}
      </li>
    </ul>
  ) : null;
  const table = (
    <div className="sales-table-wrap">
      <table className="sales-table sales-table-compact">
        <thead>
          <tr>
            <th scope="col">{labelHead}</th>
            <th scope="col" className="sales-num">{valueLabel}</th>
            {innerLabel && <th scope="col" className="sales-num">{innerLabel}</th>}
            <th scope="col"> </th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.key}>
              <th scope="row">{r.label}</th>
              <td className="sales-num">{format(r.value)}</td>
              {innerLabel && <td className="sales-num">{format(r.inner ?? 0)}</td>}
              <td>{r.note}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
  return (
    <ChartFrame title={title} subtitle={subtitle} legend={legend} table={table} controls={controls} empty={empty} footnote={footnote}>
      <div ref={ref} className="sales-chart-plot" onMouseLeave={() => setActive(null)}>
        <svg width={width} height={height} role="group" aria-label={title}>
          <line className="sales-axis" x1={labelW} x2={labelW} y1={0} y2={height} />
          {rows.map((r, i) => {
            const yTop = i * F_ROW + (F_ROW - F_BAR) / 2;
            const w = scale(r.value);
            const wi = scale(Math.min(r.inner ?? 0, r.value));
            return (
              <g key={r.key} className={active !== null && active !== i ? "sales-mark-dim" : undefined}>
                <text className="sales-tick sales-bar-label" x={labelW - 8} y={yTop + F_BAR / 2} dy="0.32em" textAnchor="end">
                  {shortLabel(r.label, maxChars)}
                  {r.label.length > maxChars && <title>{r.label}</title>}
                </text>
                {innerLabel ? <path className="sales-fill-1 sales-outer" d={hbarPath(labelW, yTop, w, F_BAR)} /> : <path className="sales-fill-1" d={hbarPath(labelW, yTop, w, F_BAR)} />}
                {innerLabel && wi > 0 && <path className="sales-fill-1" d={hbarPath(labelW, yTop + 4, wi, F_BAR - 8)} />}
                <text className="sales-value-label" x={labelW + w + 6} y={yTop + F_BAR / 2} dy="0.32em">
                  {format(r.value)} <tspan className="sales-tick">· {r.note}</tspan>
                </text>
                <rect
                  className="sales-hit"
                  x={0}
                  y={i * F_ROW}
                  width={width}
                  height={F_ROW}
                  tabIndex={0}
                  aria-label={`${r.label}: ${valueLabel} ${format(r.value)}${innerLabel ? `, ${innerLabel} ${format(r.inner ?? 0)}` : ""}, ${r.note}`}
                  {...pickProps(onPick, i)}
                  onMouseEnter={() => setActive(i)}
                  onFocus={() => setActive(i)}
                  onBlur={() => setActive(null)}
                />
              </g>
            );
          })}
        </svg>
        {active !== null && rows[active] && (
          <div className="sales-tooltip" style={{ left: Math.min(width - 190, labelW + 8), top: active * F_ROW + F_ROW }} role="presentation">
            <div className="sales-tooltip-title">{rows[active].label}</div>
            <div className="sales-tooltip-row">
              <strong className="sales-tooltip-num">{format(rows[active].value)}</strong>
              <span className="sales-muted">{valueLabel}</span>
            </div>
            {innerLabel && (
              <div className="sales-tooltip-row">
                <strong className="sales-tooltip-num">{format(rows[active].inner ?? 0)}</strong>
                <span className="sales-muted">{innerLabel}</span>
              </div>
            )}
            <div className="sales-muted">{rows[active].note}</div>
          </div>
        )}
      </div>
    </ChartFrame>
  );
}

// ---- sparkline, KPI tile and the inline bar of a table cell ----

/** Sparkline: the shape of a series in a small box, the last value marked;
 *  decorative next to the number it belongs to. */
export function Sparkline({ values, width = 96, height = 24, label }: { values: readonly number[]; width?: number; height?: number; label?: string }) {
  if (values.length < 2) {
    return null;
  }
  const pts = sparkPoints(values, width, height, 3);
  const last = pts[pts.length - 1];
  return (
    <svg className="sales-spark" width={width} height={height} role={label ? "img" : undefined} aria-label={label} aria-hidden={label ? undefined : true}>
      <path className="sales-line sales-stroke-line-1" d={linePath(pts)} />
      <circle className="sales-fill-1" cx={last.x} cy={last.y} r={2.5} />
    </svg>
  );
}

export interface KpiDelta {
  /** text: "▲ 12%" or "▼ 3 pts". */
  text: string;
  tone: "good" | "bad" | "flat";
}

/** KpiTile: a number with its change against the comparison period and a
 *  sparkline; a click opens the records behind it. */
export function KpiTile({
  label,
  value,
  sub,
  delta,
  compareLabel,
  spark,
  onOpen,
}: {
  label: string;
  value: string;
  /** sub: a line under the number ("214 deals"). */
  sub?: string;
  delta?: KpiDelta | null;
  compareLabel?: string;
  spark?: readonly number[];
  onOpen?: () => void;
}) {
  const body = (
    <>
      <span className="sales-kpi-label">{label}</span>
      <span className="sales-kpi-value">{value}</span>
      {sub && <span className="sales-kpi-sub">{sub}</span>}
      <span className="sales-kpi-foot">
        {delta ? (
          <span className={`sales-kpi-delta sales-kpi-${delta.tone}`}>
            {delta.text}
            {compareLabel && <span className="sales-kpi-cmp"> {compareLabel}</span>}
          </span>
        ) : (
          <span className="sales-kpi-cmp"> </span>
        )}
        {spark && <Sparkline values={spark} />}
      </span>
    </>
  );
  return onOpen ? (
    <button type="button" className="sales-kpi sales-kpi-open" onClick={onOpen}>
      {body}
      <span className="ui-visually-hidden"> Show the deals</span>
    </button>
  ) : (
    <div className="sales-kpi">{body}</div>
  );
}

/** InlineBar: a bar inside a table cell, its length the share of the
 *  column's largest value; the number stays as text beside it. */
export function InlineBar({ value, max, slot = 1 }: { value: number; max: number; slot?: Slot }) {
  const pct = max > 0 ? Math.max(0, Math.min(1, value / max)) : 0;
  return (
    <span className="sales-inline-bar" aria-hidden="true">
      <span className={`sales-inline-fill sales-bg-${slot}`} style={{ width: `${pct * 100}%` }} />
    </span>
  );
}
