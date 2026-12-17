// Map: one category on a plane — x is our relationship (warmth, cold on the
// left), y is their public interest (loud on top). Companies are bubbles
// sized by head count, filled by stage, ringed by what they want, with a thin
// arc for how many of their people are engaged; zoomed in, their people
// appear around them, and closer still their names. In the person-centred
// categories every person is a node of their own. Overview first, zoom and
// filter, details on demand: a click opens the side panel. Every number is
// the server's; the layout (and its collision pass) is presentation.

import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent as RPointerEvent } from "react";

import { AttentionRing, StageChip } from "../components";
import { CategoryBar, useCategory } from "../category";
import { HelpTip } from "../HelpTip";
import { sequenceStatusLabel } from "../sequence";
import { useSales } from "../context";
import {
  COMPANY_ATTENTION,
  COMPANY_STAGES,
  PERSON_ATTENTION,
  PERSON_STAGES,
  attentionLabel,
  stageLabel,
} from "../kinds";
import {
  NAMES_ZOOM,
  PEOPLE_ZOOM,
  WORLD,
  arcPath,
  centreOn,
  cullLabels,
  dotRadius,
  fitTransform,
  nearestInDirection,
  ringAround,
  toScreen,
  toWorld,
  zoomAt,
  type Direction,
  type LabelBox,
  type Transform,
} from "../mapgeom";
import { REGIONS, REGION_LABEL, SECTORS, SECTOR_LABEL } from "../facets";
import { buildMapNodes, type MapNode } from "../mapnodes";
import { byAttention } from "../tables";
import type { Attention, Person } from "../types";
import { Toggle } from "./Companies";
import { count, formatNumber } from "../ui/format";

const DEFAULT_W = 1000;
/** The right column holds the zoom buttons and the overview, off the plane. */
const PAD = { l: 56, r: 200, t: 20, b: 48 };

/** viewHFor: the plane's height for a width — the plane's own proportions, within bounds. */
export function viewHFor(w: number): number {
  const plotW = w - PAD.l - PAD.r - 16;
  return Math.round(Math.max(420, Math.min(680, (plotW * WORLD.h) / WORLD.w + PAD.t + PAD.b + 16)));
}

/** tickStep: finer ticks as the view zooms in past the fit. */
export function tickStep(rel: number): number {
  return rel >= 6 ? 5 : rel >= 2.5 ? 10 : 25;
}
const MAX_RING = 24;

const reduced = () => typeof window !== "undefined" && !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;

function fitFor(w: number): Transform {
  const t = fitTransform({ x0: 0, y0: 0, x1: WORLD.w, y1: WORLD.h }, w - PAD.l - PAD.r, viewHFor(w) - PAD.t - PAD.b, 8);
  return { k: t.k, tx: t.tx + PAD.l, ty: t.ty + PAD.t };
}

function attnWords(list: readonly Attention[], of: "company" | "person"): string {
  return list.length ? list.map((a) => attentionLabel(a, of)).join(", ") : "nothing wanted now";
}

interface Dot {
  key: string;
  person: Person;
  x: number;
  y: number;
  r: number;
}

function Legend({ personCentred }: { personCentred: boolean }) {
  const stages = personCentred ? PERSON_STAGES : COMPANY_STAGES.filter((s) => s !== "parked");
  const rings = personCentred ? PERSON_ATTENTION : COMPANY_ATTENTION;
  const of = personCentred ? "person" : "company";
  return (
    <div className="sales-map-legend" aria-label="Legend" data-fb="map.legend">
      <div className="sales-map-legend-group" data-fb="map.legend.axes">
        <span className="sales-map-legend-title">Axes</span>
        <span>
          Across: our relationship
          <HelpTip id="map.axis.x" />
        </span>
        <span>
          Up: their public interest
          <HelpTip id="map.axis.y" />
        </span>
        <span>
          Quadrants
          <HelpTip id="map.quadrants" />
        </span>
      </div>
      <div className="sales-map-legend-group">
        <span className="sales-map-legend-title">
          Fill: stage
          <HelpTip id="map.legend.fill" />
        </span>
        <ul className="sales-legend sales-legend-wrap">
          {stages.map((s) => (
            <li key={s}>
              <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
                <circle className={`sales-legend-co ${personCentred ? "sales-mapst-" : "sales-mapco-"}${s}`} cx="6" cy="6" r="5" />
              </svg>
              {stageLabel(s)}
            </li>
          ))}
        </ul>
      </div>
      <div className="sales-map-legend-group">
        <span className="sales-map-legend-title">
          Ring: what it wants
          <HelpTip id="map.legend.ring" />
        </span>
        <ul className="sales-legend sales-legend-wrap">
          {rings.map((a) => (
            <li key={a}>
              <AttentionRing code={a} of={of} />
              {attentionLabel(a, of)}
            </li>
          ))}
        </ul>
      </div>
      <div className="sales-map-legend-group">
        <span className="sales-map-legend-title">
          Size
          <HelpTip id="map.legend.size" />
        </span>
        <span className="sales-muted">{personCentred ? "seniority" : "head count (people appear around a company when you zoom in)"}</span>
        {!personCentred && (
          <span className="sales-map-legend-arc">
            <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
              <circle className="sales-map-arc-track" cx="8" cy="8" r="6" />
              <path className="sales-map-arc" d={arcPath(8, 8, 6, 0.5)} />
            </svg>
            arc: people engaged of the target
          </span>
        )}
      </div>
    </div>
  );
}

export function MapScreen() {
  const { state, route, setQuery, openPanel } = useSales();
  const [cat, setCat] = useCategory(false);
  const q = route.query;
  const attentionOnly = q.attn === "any";
  const { personCentred, nodes, regionCounts, sectorCounts } = useMemo(
    () => buildMapNodes(state, cat, { attn: q.attn, stage: q.stage, owner: q.owner, region: q.region, sector: q.sector }),
    [state, cat, q.attn, q.stage, q.owner, q.region, q.sector],
  );
  const owners = useMemo(
    () => [...new Set([...state.companies, ...state.people].map((x) => x.owner).filter((o): o is string => !!o))].sort(),
    [state.companies, state.people],
  );
  const counts = useMemo(() => {
    const out: Record<string, number> = {};
    for (const s of state.segments) {
      out[s.id] = s.person_centred
        ? state.people.filter((p) => p.category === s.id && !p.alumni).length + state.companies.filter((c) => c.segment === s.id && !c.parked).length
        : state.companies.filter((c) => c.segment === s.id && !c.parked).length;
    }
    return out;
  }, [state]);
  const wanting = nodes.filter((n) => n.attention.length > 0).length;
  const shown = nodes.length;
  const codes = personCentred ? PERSON_ATTENTION : COMPANY_ATTENTION;
  const stages = personCentred ? PERSON_STAGES : COMPANY_STAGES.filter((s) => s !== "parked");

  return (
    <div className="sales-page sales-map-page" data-fb="map">
      <CategoryBar
        value={cat}
        onChange={(c) => {
          setCat(c);
          setQuery({ stage: "", sector: "" });
        }}
        counts={counts}
      />
      <div className="sales-filters" data-fb="map.filters">
        <HelpTip id="nav.map" className="help-screen" />
        <select aria-label="Attention" value={q.attn ?? ""} onChange={(e) => setQuery({ attn: e.target.value })}>
          <option value="">Any attention state</option>
          <option value="any">Needs attention</option>
          {codes.map((c) => (
            <option key={c} value={c}>
              {attentionLabel(c, personCentred ? "person" : "company")}
            </option>
          ))}
        </select>
        <HelpTip id="map.filter.attention" />
        <select aria-label="Stage" value={q.stage ?? ""} onChange={(e) => setQuery({ stage: e.target.value })}>
          <option value="">Every stage</option>
          {stages.map((s) => (
            <option key={s} value={s}>
              {stageLabel(s)}
            </option>
          ))}
        </select>
        <HelpTip id="map.filter.stage" />
        <select aria-label="Owner" value={q.owner ?? ""} onChange={(e) => setQuery({ owner: e.target.value })}>
          <option value="">Every owner</option>
          {owners.map((o) => (
            <option key={o} value={o}>
              {o}
            </option>
          ))}
        </select>
        <HelpTip id="map.filter.owner" />
        <Toggle label="Needs attention only" help="map.filter.attention_only" on={attentionOnly} onChange={(on) => setQuery({ attn: on ? "any" : "" })} />
        <span className="sales-filters-end sales-muted">
          {personCentred ? count(shown, "node") : count(shown, "company", "companies")} · {formatNumber(wanting)} {wanting === 1 ? "needs" : "need"} attention
        </span>
      </div>
      <div className="sales-filters sales-map-facets" data-fb="map.facets">
        <FacetBar
          label="Region"
          help="map.region"
          value={q.region ?? ""}
          options={REGIONS.map((r) => ({ id: r, label: REGION_LABEL[r], count: regionCounts[r] }))}
          onChange={(v) => setQuery({ region: v })}
        />
        {!personCentred && (
          <FacetBar
            label="Sector"
            help="map.sector"
            value={q.sector ?? ""}
            options={SECTORS.map((x) => ({ id: x, label: SECTOR_LABEL[x], count: sectorCounts[x] }))}
            onChange={(v) => setQuery({ sector: v })}
          />
        )}
      </div>
      <MapPlane
        nodes={nodes}
        personCentred={personCentred}
        selected={q.panel}
        onOpen={(n) => openPanel(n.kind, n.id)}
        onOpenPerson={(id) => openPanel("person", id)}
      />
      <Legend personCentred={personCentred} />
    </div>
  );
}

/** FacetBar: one facet as a row of buttons with counts; a second click clears it. */
function FacetBar({
  label,
  help,
  value,
  options,
  onChange,
}: {
  label: string;
  help: string;
  value: string;
  options: { id: string; label: string; count: number }[];
  onChange: (v: string) => void;
}) {
  const total = options.reduce((a, o) => a + o.count, 0);
  return (
    <div className="sales-facet" role="group" aria-label={label}>
      <span className="sales-facet-label">
        {label}
        <HelpTip id={help} />
      </span>
      <div className="sales-seg">
        <button type="button" className={value ? "" : "sales-seg-on"} aria-pressed={!value} onClick={() => onChange("")}>
          All <span className="sales-facet-n">{total}</span>
        </button>
        {options
          .filter((o) => o.count > 0 || o.id === value)
          .map((o) => (
            <button
              key={o.id}
              type="button"
              className={value === o.id ? "sales-seg-on" : ""}
              aria-pressed={value === o.id}
              onClick={() => onChange(value === o.id ? "" : o.id)}
            >
              {o.label} <span className="sales-facet-n">{o.count}</span>
            </button>
          ))}
      </div>
    </div>
  );
}


function MapPlane({
  nodes,
  personCentred,
  onOpen,
  onOpenPerson,
  selected,
}: {
  selected?: string;
  nodes: MapNode[];
  personCentred: boolean;
  onOpen: (n: MapNode) => void;
  onOpenPerson: (id: string) => void;
}) {
  const wrap = useRef<HTMLDivElement>(null);
  const svg = useRef<SVGSVGElement>(null);
  const [width, setWidth] = useState(DEFAULT_W);
  const [t, setT] = useState<Transform>(() => fitFor(DEFAULT_W));
  const VIEW_H = viewHFor(width);
  const [hover, setHover] = useState<string | null>(null);
  const [focusKey, setFocusKey] = useState<string | null>(null);
  const drag = useRef<{ x: number; y: number; tx: number; ty: number; moved: boolean } | null>(null);
  const anim = useRef<number | null>(null);
  const tRef = useRef(t);
  tRef.current = t;
  const nodeEls = useRef(new Map<string, SVGGElement>());

  // Measure the width; refit when it changes (the plane opens fitted).
  useLayoutEffect(() => {
    const el = wrap.current;
    if (!el) {
      return;
    }
    let last = -1;
    const measure = () => {
      const w = Math.max(320, Math.round(el.getBoundingClientRect().width));
      if (w !== last) {
        last = w;
        setWidth(w);
        setT(fitFor(w));
      }
    };
    measure();
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : null;
    ro?.observe(el);
    return () => ro?.disconnect();
  }, []);

  const animateTo = (target: Transform) => {
    if (anim.current) {
      cancelAnimationFrame(anim.current);
    }
    if (reduced()) {
      setT(target);
      return;
    }
    const from = tRef.current;
    const start = performance.now();
    const step = (now: number) => {
      const f = Math.min(1, (now - start) / 180);
      const e = 1 - (1 - f) ** 3;
      setT({ k: from.k + (target.k - from.k) * e, tx: from.tx + (target.tx - from.tx) * e, ty: from.ty + (target.ty - from.ty) * e });
      anim.current = f < 1 ? requestAnimationFrame(step) : null;
    };
    anim.current = requestAnimationFrame(step);
  };
  const zoomBy = (factor: number) => animateTo(zoomAt(tRef.current, factor, (PAD.l + width - PAD.r) / 2, (PAD.t + VIEW_H - PAD.b) / 2));
  const fit = () => animateTo(fitFor(width));

  // Wheel, pinch and trackpad zoom around the pointer (a non-passive listener,
  // so the page does not scroll under the map).
  useEffect(() => {
    const el = svg.current;
    if (!el) {
      return;
    }
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const r = el.getBoundingClientRect();
      const factor = Math.exp(-Math.max(-120, Math.min(120, e.deltaY)) * (e.ctrlKey ? 0.01 : 0.0018));
      setT((cur) => zoomAt(cur, factor, e.clientX - r.left, e.clientY - r.top));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, []);

  // + / - / 0 anywhere on the map screen (not while typing).
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      const a = document.activeElement as HTMLElement | null;
      if (e.metaKey || e.ctrlKey || e.altKey || (a && (/^(INPUT|TEXTAREA|SELECT)$/.test(a.tagName) || a.isContentEditable))) {
        return;
      }
      if (e.key === "+" || e.key === "=") {
        e.preventDefault();
        zoomBy(1.5);
      } else if (e.key === "-" || e.key === "_") {
        e.preventDefault();
        zoomBy(1 / 1.5);
      } else if (e.key === "0") {
        e.preventDefault();
        fit();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const screen = useMemo(() => nodes.map((n) => ({ n, ...toScreen(t, n.x, n.y) })), [nodes, t]);
  const showPeople = !personCentred && t.k >= PEOPLE_ZOOM;
  const showNames = t.k >= NAMES_ZOOM;

  const dots: Dot[] = useMemo(() => {
    if (!showPeople) {
      return [];
    }
    const out: Dot[] = [];
    for (const s of screen) {
      const ppl = byAttention(s.n.people).slice(0, MAX_RING);
      const ring = ringAround(s.x, s.y, s.n.r + 14, ppl.length);
      ppl.forEach((p, i) => out.push({ key: `p:${p.id}`, person: p, x: ring[i].x, y: ring[i].y, r: dotRadius(p.size) }));
    }
    return out;
  }, [screen, showPeople]);

  // Labels never overlap: culled by attention, then size.
  const labels = useMemo(() => {
    const boxes: LabelBox[] = screen.map((s) => ({
      id: s.n.key,
      x: s.x + s.n.r + 4,
      y: s.y - 7,
      w: s.n.name.length * 6.4 + 4,
      h: 14,
      priority: s.n.priority,
    }));
    if (showNames) {
      for (const d of dots) {
        boxes.push({ id: d.key, x: d.x + d.r + 3, y: d.y - 6, w: d.person.name.length * 5.6 + 4, h: 12, priority: 5000 });
      }
    }
    // Every mark is an obstacle a label must not cover.
    const marks: LabelBox[] = [
      ...screen.map((s) => ({ id: `m:${s.n.key}`, x: s.x - s.n.r, y: s.y - s.n.r, w: s.n.r * 2, h: s.n.r * 2, priority: -1 })),
    ];
    const kept = cullLabels([...marks, ...boxes]);
    return new Set([...kept].filter((k) => !k.startsWith("m:")));
  }, [screen, dots, showNames]);

  const visiblePoints = useMemo(
    () => [...screen.map((s) => ({ id: s.n.key, x: s.x, y: s.y })), ...dots.map((d) => ({ id: d.key, x: d.x, y: d.y }))],
    [screen, dots],
  );

  const focusNode = (key: string) => {
    const el = nodeEls.current.get(key);
    setFocusKey(key);
    if (el) {
      el.focus({ preventScroll: true });
    }
    // Keep the focused node in view.
    const p = visiblePoints.find((v) => v.id === key);
    if (p && (p.x < PAD.l || p.x > width - PAD.r || p.y < PAD.t || p.y > VIEW_H - PAD.b)) {
      const w = toWorld(tRef.current, p.x, p.y);
      animateTo(centreOn(tRef.current, w.x, w.y, PAD.l + width - PAD.r, PAD.t + VIEW_H - PAD.b));
    }
  };

  const onNodeKey = (e: KeyboardEvent, key: string, open: () => void) => {
    const dirs: Record<string, Direction> = { ArrowLeft: "left", ArrowRight: "right", ArrowUp: "up", ArrowDown: "down" };
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      open();
    } else if (dirs[e.key]) {
      e.preventDefault();
      const next = nearestInDirection(visiblePoints, key, dirs[e.key]);
      if (next !== key) {
        focusNode(next);
      }
    }
  };

  const onDown = (e: RPointerEvent<SVGSVGElement>) => {
    if ((e.target as Element).closest(".sales-mapn, .sales-mapdot")) {
      return;
    }
    drag.current = { x: e.clientX, y: e.clientY, tx: t.tx, ty: t.ty, moved: false };
  };
  const onMove = (e: RPointerEvent<SVGSVGElement>) => {
    const d = drag.current;
    if (!d) {
      return;
    }
    const dx = e.clientX - d.x;
    const dy = e.clientY - d.y;
    if (!d.moved && Math.abs(dx) + Math.abs(dy) > 3) {
      // Capture only once it is a drag, so a click keeps its own target.
      d.moved = true;
      (e.currentTarget as Element).setPointerCapture?.(e.pointerId);
    }
    if (!d.moved) {
      return;
    }
    setT((cur) => ({ k: cur.k, tx: d.tx + dx, ty: d.ty + dy }));
  };
  const onUp = () => {
    drag.current = null;
  };

  // The axes in screen space.
  const xAt = (v: number) => toScreen(t, (v / 100) * WORLD.w, 0).x;
  const yAt = (v: number) => toScreen(t, 0, WORLD.h - (v / 100) * WORLD.h).y;
  const plot = { x0: PAD.l, x1: width - PAD.r, y0: PAD.t, y1: VIEW_H - PAD.b };
  const clipX = (v: number) => Math.max(plot.x0, Math.min(plot.x1, v));
  const clipY = (v: number) => Math.max(plot.y0, Math.min(plot.y1, v));
  const mid = { x: xAt(50), y: yAt(50) };
  const quad = (x0: number, x1: number, y0: number, y1: number) => ({
    x: clipX(Math.min(x0, x1)),
    y: clipY(Math.min(y0, y1)),
    w: Math.max(0, clipX(Math.max(x0, x1)) - clipX(Math.min(x0, x1))),
    h: Math.max(0, clipY(Math.max(y0, y1)) - clipY(Math.min(y0, y1))),
  });
  const hot = quad(xAt(0), mid.x, yAt(100), mid.y);
  const plane = quad(xAt(0), xAt(100), yAt(100), yAt(0));
  const step = tickStep(t.k / fitFor(width).k);
  const tickVals = Array.from({ length: 100 / step + 1 }, (_, i) => i * step);
  const quadrants = [
    { key: "notyet", text: "Not yet", x: xAt(0) + 8, y: yAt(0) - 8, anchor: "start" as const },
    { key: "priority", text: "Hot, we are not there yet", x: xAt(0) + 8, y: yAt(100) + 16, anchor: "start" as const },
    { key: "engaged", text: "Hot and engaged", x: xAt(100) - 8, y: yAt(100) + 16, anchor: "end" as const },
    { key: "quiet", text: "Engaged, quiet market", x: xAt(100) - 8, y: yAt(0) - 8, anchor: "end" as const },
  ];

  const hovered = hover ? (screen.find((s) => s.n.key === hover) ?? dots.find((d) => d.key === hover)) : undefined;

  // The overview inset.
  const inset = { w: 168, h: (168 * WORLD.h) / WORLD.w };
  const is = inset.w / WORLD.w;
  const vw0 = toWorld(t, plot.x0, plot.y0);
  const vw1 = toWorld(t, plot.x1, plot.y1);

  return (
    <div className="sales-map-wrap" ref={wrap}>
      <svg
        ref={svg}
        className={`sales-map-svg${drag.current?.moved ? " sales-map-dragging" : ""}`}
        width={width}
        height={VIEW_H}
        viewBox={`0 0 ${width} ${VIEW_H}`}
        role="group"
        data-fb="map.plane"
        aria-label={`Map: ${nodes.length} ${personCentred ? "nodes" : "companies"}, our relationship across, their public interest up. Arrow keys move between nodes, Enter opens one, plus and minus zoom, 0 fits.`}
        onPointerDown={onDown}
        onPointerMove={onMove}
        onPointerUp={onUp}
        onPointerCancel={onUp}
      >
        <defs>
          <clipPath id="sales-map-clip">
            <rect x={plot.x0} y={plot.y0} width={plot.x1 - plot.x0} height={plot.y1 - plot.y0} />
          </clipPath>
        </defs>
        <rect className="sales-map-outside" x={plot.x0} y={plot.y0} width={plot.x1 - plot.x0} height={plot.y1 - plot.y0} />
        <rect className="sales-map-bg" x={plane.x} y={plane.y} width={plane.w} height={plane.h} />
        <g clipPath="url(#sales-map-clip)" data-fb="map.quadrants">
          <rect className="sales-map-hot" x={hot.x} y={hot.y} width={hot.w} height={hot.h} />
          {tickVals.map((v) => (
            <g key={v}>
              <line className={v === 50 ? "sales-map-mid" : "sales-map-gridline"} x1={xAt(v)} x2={xAt(v)} y1={clipY(yAt(100))} y2={clipY(yAt(0))} />
              <line className={v === 50 ? "sales-map-mid" : "sales-map-gridline"} x1={clipX(xAt(0))} x2={clipX(xAt(100))} y1={yAt(v)} y2={yAt(v)} />
            </g>
          ))}
          {quadrants.filter((qd) => {
            const w = qd.text.length * 6.6;
            const x0 = qd.anchor === "start" ? qd.x : qd.x - w;
            return !screen.some((s) => s.x + s.n.r > x0 && s.x - s.n.r < x0 + w && s.y + s.n.r > qd.y - 12 && s.y - s.n.r < qd.y + 3);
          }).map((qd) => (
            <text key={qd.key} className={`sales-map-quad sales-map-quad-${qd.key}`} x={qd.x} y={qd.y} textAnchor={qd.anchor}>
              {qd.text}
            </text>
          ))}
        </g>
        <g className="sales-map-axis" aria-hidden="true" data-fb="map.axes">
          {tickVals.map((v) =>
            xAt(v) >= plot.x0 - 1 && xAt(v) <= plot.x1 + 1 ? (
              <text key={`x${v}`} x={xAt(v)} y={plot.y1 + 16} textAnchor="middle">
                {v}
              </text>
            ) : null,
          )}
          {tickVals.map((v) =>
            yAt(v) >= plot.y0 - 1 && yAt(v) <= plot.y1 + 1 ? (
              <text key={`y${v}`} x={plot.x0 - 8} y={yAt(v)} dy="0.32em" textAnchor="end">
                {v}
              </text>
            ) : null,
          )}
          <text className="sales-map-axis-title" x={(plot.x0 + plot.x1) / 2} y={VIEW_H - 10} textAnchor="middle" data-fb="map.axis.x">
            Our relationship →
          </text>
          <text
            className="sales-map-axis-title"
            transform={`translate(16 ${(plot.y0 + plot.y1) / 2}) rotate(-90)`}
            textAnchor="middle"
            data-fb="map.axis.y"
          >
            Their public interest →
          </text>
        </g>
        <g clipPath="url(#sales-map-clip)">
          {showPeople &&
            screen.map((s) =>
              s.n.people.length > 0 ? (
                <g key={`rays-${s.n.key}`} className="sales-map-rays">
                  {dots
                    .filter((d) => d.person.company_id === s.n.id)
                    .map((d) => (
                      <line key={d.key} className="sales-map-ray" x1={s.x} y1={s.y} x2={d.x} y2={d.y} />
                    ))}
                </g>
              ) : null,
            )}
          {screen.map((s) => {
            const n = s.n;
            const code = n.attention[0];
            const of = n.kind === "company" ? "company" : "person";
            const open = () => onOpen(n);
            const label = `${n.name}${n.subtitle ? `, ${n.subtitle}` : ""}: ${stageLabel(n.stage)}; our relationship ${Math.round(n.warmth)}, their interest ${Math.round(n.interest)}; ${attnWords(n.attention, of)}${n.target ? `; ${formatNumber(n.covered)} of ${count(n.target, "person", "people")} engaged` : ""}`;
            return (
              <g
                key={n.key}
                ref={(el) => {
                  if (el) {
                    nodeEls.current.set(n.key, el);
                  } else {
                    nodeEls.current.delete(n.key);
                  }
                }}
                className={`sales-mapn sales-mapn-${n.kind} ${n.kind === "company" ? "sales-mapco-" : "sales-mapst-"}${n.stage}${focusKey === n.key ? " sales-mapn-focus" : ""}${selected === n.key ? " sales-map-selected" : ""}`}
                role="button"
                tabIndex={0}
                aria-label={label}
                data-fb={`map.node.${n.kind}`}
                onClick={open}
                onKeyDown={(e) => onNodeKey(e, n.key, open)}
                onMouseEnter={() => setHover(n.key)}
                onMouseLeave={() => setHover((h) => (h === n.key ? null : h))}
                onFocus={() => {
                  setHover(n.key);
                  setFocusKey(n.key);
                }}
                onBlur={() => setHover((h) => (h === n.key ? null : h))}
              >
                <circle className="sales-map-hit" cx={s.x} cy={s.y} r={Math.max(12, n.r + 6)} />
                {n.target !== undefined && n.target > 0 && (
                  <>
                    <circle className="sales-map-arc-track" cx={s.x} cy={s.y} r={n.r + 3} />
                    <path className="sales-map-arc" d={arcPath(s.x, s.y, n.r + 3, (n.covered ?? 0) / n.target)} />
                  </>
                )}
                {code && <circle className={`sales-map-ring sales-attn-${of}-${code}`} cx={s.x} cy={s.y} r={n.r + (n.target ? 7 : 4)} />}
                <circle className="sales-map-disc" cx={s.x} cy={s.y} r={n.r} />
                <circle className="sales-map-focusring" cx={s.x} cy={s.y} r={n.r + (n.target ? 11 : 8)} />
                {labels.has(n.key) && (
                  <text className={`sales-map-label${code ? " sales-map-label-wants" : ""}`} x={s.x + n.r + 5} y={s.y} dy="0.32em">
                    {n.name}
                  </text>
                )}
              </g>
            );
          })}
          {dots.map((d) => {
            const a = d.person.attention[0];
            const open = () => onOpenPerson(d.person.id);
            return (
              <g
                key={d.key}
                ref={(el) => {
                  if (el) {
                    nodeEls.current.set(d.key, el);
                  } else {
                    nodeEls.current.delete(d.key);
                  }
                }}
                className={`sales-mapdot sales-mapst-${d.person.stage}${selected === d.key ? " sales-map-selected" : ""}`}
                role="button"
                tabIndex={0}
                aria-label={`${d.person.name}${d.person.title ? `, ${d.person.title}` : ""}: ${stageLabel(d.person.stage)}; our relationship ${Math.round(d.person.warmth)}, their interest ${Math.round(d.person.interest)}; ${attnWords(d.person.attention, "person")}`}
                data-fb="map.node.person"
                onClick={open}
                onKeyDown={(e) => onNodeKey(e, d.key, open)}
                onMouseEnter={() => setHover(d.key)}
                onMouseLeave={() => setHover((h) => (h === d.key ? null : h))}
                onFocus={() => setHover(d.key)}
                onBlur={() => setHover((h) => (h === d.key ? null : h))}
              >
                <circle className="sales-map-hit" cx={d.x} cy={d.y} r={d.r + 6} />
                {a && <circle className={`sales-map-ring sales-attn-person-${a}`} cx={d.x} cy={d.y} r={d.r + 3} />}
                <circle className="sales-map-dot-fill" cx={d.x} cy={d.y} r={d.r} />
                <circle className="sales-map-focusring" cx={d.x} cy={d.y} r={d.r + 6} />
                {labels.has(d.key) && (
                  <text className="sales-map-label sales-map-label-person" x={d.x + d.r + 4} y={d.y} dy="0.32em">
                    {d.person.name}
                  </text>
                )}
              </g>
            );
          })}
        </g>
      </svg>

      {hovered && <HoverCard hovered={hovered} width={width - PAD.r} viewH={VIEW_H} />}

      <div className="sales-map-zoom" data-fb="map.zoom">
        <button type="button" className="btn" aria-label="Zoom in (+)" title="Zoom in (+)" onClick={() => zoomBy(1.5)}>
          +
        </button>
        <button type="button" className="btn" aria-label="Zoom out (−)" title="Zoom out (−)" onClick={() => zoomBy(1 / 1.5)}>
          −
        </button>
        <button type="button" className="btn" aria-label="Fit everything (0)" title="Fit everything (0)" onClick={fit}>
          Fit
        </button>
        <span className="sales-muted sales-map-zoom-k">{showPeople ? (showNames ? "people and names" : "people shown") : "zoom in for people"}</span>
        <HelpTip id="map.zoom" />
      </div>

      <svg
        className="sales-map-inset"
        width={inset.w}
        height={inset.h}
        viewBox={`0 0 ${inset.w} ${inset.h}`}
        role="img"
        aria-label="Overview; click to move the view there"
        data-fb="map.overview"
        onClick={(e) => {
          const r = (e.currentTarget as SVGSVGElement).getBoundingClientRect();
          const wx = (e.clientX - r.left) / is;
          const wy = (e.clientY - r.top) / is;
          animateTo(centreOn(tRef.current, wx, wy, plot.x0 + plot.x1, plot.y0 + plot.y1));
        }}
      >
        <rect className="sales-map-inset-bg" x={0} y={0} width={inset.w} height={inset.h} />
        {nodes.map((n) => (
          <circle key={n.key} className={`sales-map-inset-dot ${n.kind === "company" ? "sales-mapco-" : "sales-mapst-"}${n.stage}`} cx={n.x * is} cy={n.y * is} r={1.8} />
        ))}
        <rect
          className="sales-map-inset-view"
          x={Math.max(0, vw0.x * is)}
          y={Math.max(0, vw0.y * is)}
          width={Math.max(2, Math.min(inset.w, vw1.x * is) - Math.max(0, vw0.x * is))}
          height={Math.max(2, Math.min(inset.h, vw1.y * is) - Math.max(0, vw0.y * is))}
        />
      </svg>
    </div>
  );
}

function HoverCard({ hovered, width, viewH }: { hovered: { n: MapNode; x: number; y: number } | Dot; width: number; viewH: number }) {
  const isDot = "person" in hovered;
  const x = hovered.x;
  const y = hovered.y;
  const r = isDot ? hovered.r : hovered.n.r;
  const name = isDot ? hovered.person.name : hovered.n.name;
  const stage = isDot ? hovered.person.stage : hovered.n.stage;
  const kind = isDot ? "person" : hovered.n.kind;
  const warmth = isDot ? hovered.person.warmth : hovered.n.warmth;
  const interest = isDot ? hovered.person.interest : hovered.n.interest;
  const attention = isDot ? hovered.person.attention : hovered.n.attention;
  const subtitle = isDot ? hovered.person.title : hovered.n.subtitle;
  const { people, companies } = useSales();
  const person = kind === "person" ? people.get(isDot ? hovered.person.id : hovered.n.id) : undefined;
  const seq = kind === "company" && !isDot ? companies.get(hovered.n.id)?.sequence : undefined;
  const left = Math.max(8, Math.min(width - 250, x + r + 12));
  const below = y < 170;
  return (
    <div
      className="sales-tooltip sales-map-card2"
      role="status"
      style={{ left, top: below ? y + r + 10 : undefined, bottom: below ? undefined : viewH - y + r + 10 }}
    >
      <div className="sales-strong">{name}</div>
      {subtitle && <div className="sales-muted">{subtitle}</div>}
      <div className="sales-map-tip-row">
        <StageChip stage={stage} of={kind === "company" ? "company" : "person"} />
      </div>
      <div className="sales-map-tip-row">
        <span>
          <strong>{Math.round(warmth)}</strong> <span className="sales-muted">our relationship</span>
        </span>
        <span>
          <strong>{Math.round(interest)}</strong> <span className="sales-muted">their interest</span>
        </span>
      </div>
      {attention.length > 0 && (
        <div className="sales-map-tip-row">
          <AttentionRing code={attention[0]} of={kind === "company" ? "company" : "person"} />
          <span>{attnWords(attention, kind === "company" ? "company" : "person")}</span>
        </div>
      )}
      {!isDot && hovered.n.target ? (
        <div className="sales-muted">
          {hovered.n.covered} of {hovered.n.target} people engaged
        </div>
      ) : null}
      {person && <div className="sales-muted">Next: {person.next_step}</div>}
      {seq && (
        <div className="sales-map-tip-seq" data-fb="map.card.sequence">
          <span className="sales-seq-status" data-status={seq.status}>
            {sequenceStatusLabel(seq.status)}
          </span>{" "}
          {seq.step_label ?? seq.playbook}
          {seq.waiting && <div className="sales-muted">{seq.waiting}</div>}
        </div>
      )}
    </div>
  );
}
