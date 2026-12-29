// The lead map at the bottom of the Strategy dashboard: where the deals come
// from, which events they are tied to and how far they got. The filters at
// the top apply to every view below: the flow from channel through cohort to
// the highest level, the heat table of groups by level, the timeline of
// deals per week under the events, the companies two cohorts share, the
// outreach touches, and the deals whose source nobody marked. A number opens
// its deals in the side panel the CRM's dashboards use.

import { useMemo, useState } from "react";

import { useSales } from "../context";
import { DrillPanel, type Drill } from "../crm/Dashboards";
import { Seg } from "../crm/dashParts";
import { moneyFormat } from "../crm/dashboard";
import { useLoad } from "../crm/useLoad";
import { HelpTip } from "../HelpTip";
import { crmHref } from "../routes";
import { DatePicker, ErrorState, Icon, Select, Skeleton } from "../ui";
import { formatDay, formatMonth, formatPercent } from "../ui/format";
import { strategyApi, type LeadCell, type LeadGroup, type LeadMap, type LeadQuery, type LeadUnit } from "./api";
import {
  activeFilters,
  cellIds,
  channelColour,
  flowLayout,
  GROUP_LABEL,
  groupFilter,
  groupsOf,
  groupTitle,
  heat,
  KIND_LABEL,
  REASON_LABEL,
  STATUS_LABEL,
  timelineLayout,
  withFilter,
  type GroupMode,
  type LeadFilterKey,
} from "./leadmap";

/** LeadMapBlock loads the map for the filters and draws it. */
export default function LeadMapBlock({ year, currency, today }: { year: number; currency: string; today: string }) {
  const [q, setQ] = useState<LeadQuery>({ unit: "deals" });
  const key = JSON.stringify(q);
  const lm = useLoad(() => strategyApi.leadMap(year, q), [year, key]);
  return (
    <section className="st-group st-lm" aria-label="Lead map" id="st-leadmap">
      <header className="st-group-head">
        <h2 className="st-h2">Lead map</h2>
        <HelpTip id="strategy.leadmap" />
        {lm.loading && lm.data && <span className="sales-muted st-small">Updating…</span>}
      </header>
      {lm.error && !lm.data ? (
        <ErrorState text={`The lead map could not be loaded. ${lm.error.detail}`} code={lm.error.code} onRetry={() => void lm.reload()} />
      ) : !lm.data ? (
        <Skeleton shape="card" count={3} />
      ) : (
        <LeadMapView map={lm.data} q={q} onQuery={setQ} currency={currency} today={today} />
      )}
    </section>
  );
}

interface ViewCtx {
  map: LeadMap;
  q: LeadQuery;
  onQuery: (q: LeadQuery) => void;
  open: (title: string, c: LeadCell, what?: string) => void;
  month: (m: string) => string;
}

/** LeadMapView draws a loaded map; it holds the grouping and the side panel. */
export function LeadMapView({ map, q, onQuery, currency, today }: { map: LeadMap; q: LeadQuery; onQuery: (q: LeadQuery) => void; currency: string; today: string }) {
  const { navigate } = useSales();
  const [drill, setDrill] = useState<Drill | null>(null);
  const [mode, setMode] = useState<GroupMode>("channels");
  const unitWord = map.query.unit === "companies" ? "companies" : "deals";
  const c: ViewCtx = {
    map,
    q,
    onQuery,
    month: (m) => formatMonth(m, true),
    open: (title, cell, what) => {
      if (map.redacted || cell.count === 0) {
        return;
      }
      const { ids, companyIds } = cellIds(map, cell);
      setDrill({ title, what, ids, companyIds });
    },
  };
  return (
    <div className="st-lm-body">
      {map.history_note && (
        <p className="st-lm-note">
          <Icon name="info" size={14} /> {map.history_note}
        </p>
      )}
      <Filters c={c} today={today} />
      <p className="st-small sales-muted ui-tnum st-lm-summary">
        {map.deals} of {map.all_deals} deals selected
        {map.query.unit === "companies" ? `, ${map.companies} companies (${map.no_company} deals without a company stay out)` : `, from ${map.companies} companies`}
        {map.first && map.last ? `; the deals were created from ${formatDay(map.first, today, { year: true })} to ${formatDay(map.last, today, { year: true })}` : ""}.
      </p>
      {map.redacted && <p className="st-small st-warn">The titles and the ids are hidden: reading them needs the right to read the CRM, so the numbers do not open.</p>}
      {map.notes.map((n) => (
        <p key={n} className="st-small st-warn">
          {n}
        </p>
      ))}
      <section className="st-lm-part" aria-label="Flow">
        <h3 className="st-h4">
          From channel through cohort to the highest level, in {unitWord} <HelpTip id="strategy.leadmap.flow" />
        </h3>
        <Flow c={c} />
      </section>
      <section className="st-lm-part" aria-label="Levels by group">
        <div className="st-lm-head">
          <h3 className="st-h4">
            How far they got <HelpTip id="strategy.leadmap.matrix" />
          </h3>
          <Seg label="Group by" value={mode} onChange={setMode} options={(Object.keys(GROUP_LABEL) as GroupMode[]).map((m) => ({ value: m, label: GROUP_LABEL[m] }))} />
        </div>
        <HeatTable c={c} mode={mode} currency={currency} />
      </section>
      <section className="st-lm-part" aria-label="Timeline">
        <h3 className="st-h4">
          Deals created per week, under the events <HelpTip id="strategy.leadmap.timeline" />
        </h3>
        <Timeline c={c} />
      </section>
      <section className="st-lm-part" aria-label="Companies two cohorts share">
        <h3 className="st-h4">
          Companies two cohorts share <HelpTip id="strategy.leadmap.overlaps" />
        </h3>
        <Overlaps c={c} />
      </section>
      <section className="st-lm-part" aria-label="Outreach touches">
        <h3 className="st-h4">
          Companies the outreach touched <HelpTip id="strategy.leadmap.touches" />
        </h3>
        <Touches c={c} />
      </section>
      <section className="st-lm-part" aria-label="Source not marked">
        <h3 className="st-h4">
          Deals whose source nobody marked <HelpTip id="strategy.leadmap.unattributed" />
        </h3>
        <Unattributed c={c} today={today} openDeal={(id) => c.open("A deal without a marked source", { count: 1, deal_ids: [id] })} />
      </section>
      {drill && (
        <DrillPanel
          drill={drill}
          today={today}
          range={{ from: map.query.from || map.first || today, to: map.query.to || map.last || today }}
          filters={{ pipeline: [], owner: [], segment: [], source: [] }}
          onClose={() => setDrill(null)}
          onFilter={() => undefined}
          openDeal={(id) => navigate(crmHref("deals", id))}
          currency={currency}
        />
      )}
    </div>
  );
}

// ---- filters ----

function Filters({ c, today }: { c: ViewCtx; today: string }) {
  const { map, q, onQuery } = c;
  const one = (k: LeadFilterKey) => (q[k] && q[k]!.length > 0 ? String(q[k]![0]) : null);
  const sel = (k: LeadFilterKey, label: string, options: { value: string; label: string }[]) => (
    <Select label={label} placeholder={`Every ${label.toLowerCase()}`} value={one(k)} clearable onChange={(v) => onQuery(withFilter(q, k, v))} options={options} />
  );
  const n = activeFilters(q);
  return (
    <div className="st-lm-filters" role="group" aria-label="Filters of the lead map">
      <span className="st-lm-filter">
        <span className="sales-muted st-small">Created from</span>
        <DatePicker label="Created from" value={q.from ?? ""} placeholder="The start" today={today} onChange={(v) => onQuery({ ...q, from: v || undefined })} />
        <span className="sales-muted st-small">to</span>
        <DatePicker label="Created to" value={q.to ?? ""} placeholder="Today" today={today} onChange={(v) => onQuery({ ...q, to: v || undefined })} />
      </span>
      {sel(
        "channels",
        "Channel",
        map.channels.map((x) => ({ value: x.id, label: x.title })),
      )}
      {sel("cohorts", "Cohort", [...map.cohorts.map((x) => ({ value: x.id, label: x.title })), { value: "none", label: "In no cohort" }])}
      {sel("regions", "Region", [...map.regions.map((x) => ({ value: x, label: x })), { value: "none", label: "No event" }])}
      {sel(
        "kinds",
        "Kind",
        ["conference", "workshop", "none"].map((x) => ({ value: x, label: KIND_LABEL[x] })),
      )}
      {sel("pipelines", "Pipeline", [...map.pipelines.map((x) => ({ value: x.id, label: x.name })), { value: "none", label: "No pipeline" }])}
      {sel(
        "statuses",
        "Status",
        Object.keys(STATUS_LABEL).map((x) => ({ value: x, label: STATUS_LABEL[x] })),
      )}
      {sel(
        "levels",
        "Level reached",
        map.levels.map((l) => ({ value: String(l.level), label: l.title })),
      )}
      <Seg<LeadUnit>
        label="Count"
        value={q.unit}
        onChange={(u) => onQuery({ ...q, unit: u })}
        options={[
          { value: "deals", label: "Deals" },
          { value: "companies", label: "Companies" },
        ]}
      />
      {n > 0 && (
        <button type="button" className="ui-btn" onClick={() => onQuery({ unit: q.unit })}>
          <Icon name="x" size={14} /> Clear {n === 1 ? "the filter" : `${n} filters`}
        </button>
      )}
    </div>
  );
}

// ---- the flow ----

function Flow({ c }: { c: ViewCtx }) {
  const { map, q, onQuery } = c;
  const lay = useMemo(() => flowLayout(map), [map]);
  if (lay.bands.length === 0) {
    return <p className="sales-muted">No deals match the filters.</p>;
  }
  const levelTitle = (id: string) => map.levels.find((l) => String(l.level) === id)?.title ?? id;
  const pickBand = (b: (typeof lay.bands)[number]) =>
    b.link.from_kind === "channel" ? onQuery(withFilter(withFilter(q, "channels", b.link.from), "cohorts", b.link.to)) : onQuery(withFilter(withFilter(q, "cohorts", b.link.from), "levels", b.link.to));
  const pickNode = (n: (typeof lay.nodes)[number]) => onQuery(withFilter(q, n.kind === "channel" ? "channels" : n.kind === "cohort" ? "cohorts" : "levels", n.id));
  const keys = (fn: () => void) => (e: React.KeyboardEvent) => {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      fn();
    }
  };
  const label = (n: (typeof lay.nodes)[number]) => (n.kind === "level" ? levelTitle(n.id) : n.title);
  return (
    <div className="st-lm-flow">
      <svg viewBox={`-4 0 ${lay.width + 8} ${lay.height}`} role="group" aria-label="The flow of deals from channel through cohort to the highest level; a band filters the map to it">
        {lay.bands.map((b) => {
          const title = `${b.from.kind === "level" ? levelTitle(b.from.id) : b.from.title} → ${b.to.kind === "level" ? levelTitle(b.to.id) : b.to.title}: ${b.link.count}`;
          return (
            <path
              key={`${b.from.key}-${b.to.key}`}
              d={b.path}
              className="st-lm-band"
              style={{ stroke: b.link.from_kind === "channel" ? channelColour(map, b.link.from) : "var(--fg-faint)", strokeWidth: b.w }}
              role="button"
              tabIndex={0}
              aria-label={`${title}. Filter to it`}
              onClick={() => pickBand(b)}
              onKeyDown={keys(() => pickBand(b))}
            >
              <title>{title}</title>
            </path>
          );
        })}
        {lay.nodes.map((n) => (
          <g key={n.key}>
            <rect
              x={n.x}
              y={n.y}
              width={lay.nodeWidth}
              height={n.h}
              rx={2}
              className="st-lm-node"
              style={{ fill: n.kind === "channel" ? channelColour(map, n.id) : undefined }}
              role="button"
              tabIndex={0}
              aria-label={`${label(n)}: ${n.count}. Filter to it`}
              onClick={() => pickNode(n)}
              onKeyDown={keys(() => pickNode(n))}
            />
            <text
              x={n.col === 2 ? n.x - 6 : n.x + lay.nodeWidth + 6}
              y={n.y + n.h / 2}
              dominantBaseline="middle"
              textAnchor={n.col === 2 ? "end" : "start"}
              className="st-lm-label"
            >
              {short(label(n), 38)} <tspan className="st-lm-label-n">{n.count}</tspan>
            </text>
          </g>
        ))}
      </svg>
    </div>
  );
}

function short(s: string, n: number): string {
  return s.length > n ? `${s.slice(0, n - 1)}…` : s;
}

// ---- the heat table ----

function HeatTable({ c, mode, currency }: { c: ViewCtx; mode: GroupMode; currency: string }) {
  const { map, q, onQuery } = c;
  const groups = groupsOf(map, mode).filter((g) => g.reach[0]?.count > 0 || mode === "cohorts");
  const max = Math.max(1, ...groups.flatMap((g) => g.reach.map((x) => x.count)));
  const m = moneyFormat(currency);
  const times = map.by_channel[0]?.time_to.map((t) => t.level) ?? [];
  const levelTitle = (l: number) => map.levels.find((x) => x.level === l)?.title ?? String(l);
  const companies = map.query.unit === "companies";
  return (
    <div className="st-matrix-wrap">
      <table className="sales-table sales-table-compact st-lm-heat">
        <caption className="st-small sales-muted">
          {companies ? "Companies" : "Deals"} that reached each level or beyond; under each count the share of those that came in, and the share of the level before. A row's title filters the map to it.
        </caption>
        <thead>
          <tr>
            <th scope="col">{GROUP_LABEL[mode].replace(/s$/, "")}</th>
            {map.levels.map((l) => (
              <th scope="col" key={l.level} className="st-r">
                {l.title}
              </th>
            ))}
            <th scope="col" className="st-r">
              Lost
            </th>
            <th scope="col" className="st-r">
              Open
            </th>
            <th scope="col" className="st-r">
              Open amount
            </th>
            {times.map((l) => (
              <th scope="col" key={`t${l}`} className="st-r">
                Days to {levelTitle(l).toLowerCase()}
              </th>
            ))}
            {mode === "cohorts" && <th scope="col">Why in the cohort</th>}
          </tr>
        </thead>
        <tbody>
          {groups.map((g) => {
            const title = groupTitle(g, mode, c.month);
            return (
              <tr key={g.id}>
                <th scope="row" className="st-lm-rowhead">
                  {mode === "channels" && <span className="st-lm-swatch" style={{ background: channelColour(map, g.id) }} aria-hidden="true" />}
                  <button type="button" className="ui-link-btn" onClick={() => onQuery(groupFilter(q, mode, g.id))} aria-label={`${title}: filter the map to it`}>
                    {title}
                  </button>
                  {mode === "cohorts" && g.id !== "none" && <CohortSub map={map} g={g} />}
                  {companies && g.deals > 0 && <span className="st-small sales-muted st-block-l">{g.deals} deals of these companies</span>}
                  {g.elsewhere && g.elsewhere.count > 0 && (
                    <button type="button" className="ui-link-btn st-small st-block-l" onClick={() => c.open(`${title}: the best level reached outside the cohort`, g.elsewhere!)}>
                      {g.elsewhere.count} reached their best level through another deal
                    </button>
                  )}
                </th>
                {g.reach.map((cell, n) => (
                  <HeatCell key={n} c={c} cell={cell} max={max} entry={g.entry[n]} step={g.step[n]} first={n === 0} title={`${title} · ${levelTitle(n)}`} />
                ))}
                <StateCell c={c} cell={g.lost} title={`${title} · lost`} />
                <StateCell c={c} cell={g.open} title={`${title} · open`} />
                <td className="st-r ui-tnum">{g.open_amount > 0 ? m.compact(g.open_amount) : <span className="sales-muted">—</span>}</td>
                {g.time_to.map((t) => (
                  <td key={t.level} className="st-r ui-tnum" title={`${t.deals} deals have a dated history; counted from ${t.from === "event_end" ? "the end of the event" : "the deal's creation"}`}>
                    {t.median_days !== undefined ? `${Math.round(t.median_days)} d` : <span className="sales-muted">—</span>}
                    {t.deals > 0 && <span className="st-small sales-muted st-block-l">of {t.deals}</span>}
                  </td>
                ))}
                {mode === "cohorts" && (
                  <td className="st-small">
                    {g.reasons && Object.keys(g.reasons).length > 0
                      ? Object.entries(g.reasons)
                          .sort((a, b) => b[1] - a[1])
                          .map(([k, v]) => `${REASON_LABEL[k] ?? k} ${v}`)
                          .join(" · ")
                      : "—"}
                  </td>
                )}
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function CohortSub({ map, g }: { map: LeadMap; g: LeadGroup }) {
  const x = map.cohorts.find((y) => y.id === g.id);
  if (!x) {
    return null;
  }
  const when = x.starts === x.ends ? formatDay(x.starts, undefined, { year: true }) : `${formatDay(x.starts)} – ${formatDay(x.ends, undefined, { year: true })}`;
  return (
    <span className="st-small sales-muted st-block-l">
      {KIND_LABEL[x.kind] ?? x.kind} · {x.region} · {when}
      {x.url && (
        <>
          {" · "}
          <a href={x.url} target="_blank" rel="noopener noreferrer" className="ui-link">
            page
          </a>
        </>
      )}
    </span>
  );
}

function HeatCell({ c, cell, max, entry, step, first, title }: { c: ViewCtx; cell: LeadCell; max: number; entry: number | null; step: number | null; first: boolean; title: string }) {
  const h = heat(cell.count, max);
  const style = h > 0 ? { background: `color-mix(in srgb, var(--accent) ${Math.round(h * 38)}%, transparent)` } : undefined;
  const sub = first ? "" : `${formatPercent(entry)} · ${formatPercent(step)}`;
  const label = `${title}: ${cell.count}${first ? "" : `, ${formatPercent(entry)} of those that came in, ${formatPercent(step)} of the level before`}`;
  return (
    <td className="st-r ui-tnum st-lm-cell" style={style}>
      {cell.count > 0 && !c.map.redacted ? (
        <button type="button" className="ui-link-btn st-lm-count" onClick={() => c.open(title, cell)} aria-label={`${label}. Show them`}>
          {cell.count}
        </button>
      ) : (
        <span className={cell.count === 0 ? "sales-muted" : "st-lm-count"} aria-label={label}>
          {cell.count}
        </span>
      )}
      {sub && <span className="st-small st-lm-conv">{sub}</span>}
    </td>
  );
}

function StateCell({ c, cell, title }: { c: ViewCtx; cell: LeadCell; title: string }) {
  return (
    <td className="st-r ui-tnum">
      {cell.count > 0 && !c.map.redacted ? (
        <button type="button" className="ui-link-btn" onClick={() => c.open(title, cell)} aria-label={`${title}: ${cell.count}. Show them`}>
          {cell.count}
        </button>
      ) : (
        <span className={cell.count === 0 ? "sales-muted" : ""}>{cell.count}</span>
      )}
    </td>
  );
}

// ---- the timeline ----

function Timeline({ c }: { c: ViewCtx }) {
  const { map } = c;
  const lay = useMemo(() => timelineLayout(map), [map]);
  if (map.weeks.length === 0) {
    return <p className="sales-muted">No deal with a creation day matches the filters.</p>;
  }
  const chTitle = (id: string) => map.channels.find((x) => x.id === id)?.title ?? id;
  return (
    <figure className="st-lm-timeline">
      <svg viewBox={`0 0 ${lay.width} ${lay.height}`} role="group" aria-label="Deals created per week by channel, with the events as spans">
        {lay.spans.map((s) => (
          <g key={s.id}>
            <rect x={s.x0} y={s.row * 16} width={s.x1 - s.x0} height={lay.plotBottom - s.row * 16} className="st-lm-span" />
            <text x={s.x0 + 3} y={s.row * 16 + 11} className="st-lm-span-label">
              {s.title}
            </text>
          </g>
        ))}
        <line x1={0} x2={lay.width} y1={lay.plotBottom} y2={lay.plotBottom} className="st-axis" />
        {lay.bars.map((b) =>
          b.parts.map((p) => {
            const title = `Week of ${formatDay(b.week, undefined, { year: true })}, ${chTitle(p.channel)}: ${p.cell.count}`;
            return (
              <rect
                key={`${b.week}-${p.channel}`}
                x={b.x}
                y={p.y}
                width={lay.barWidth}
                height={Math.max(1, p.h)}
                style={{ fill: channelColour(map, p.channel) }}
                className="st-lm-bar"
                role={map.redacted ? "img" : "button"}
                tabIndex={0}
                aria-label={map.redacted ? title : `${title}. Show them`}
                onClick={() => c.open(title, p.cell)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    c.open(title, p.cell);
                  }
                }}
              >
                <title>{title}</title>
              </rect>
            );
          }),
        )}
        {lay.months.map((m) => (
          <g key={m.month}>
            <line x1={m.x} x2={m.x} y1={lay.plotBottom} y2={lay.plotBottom + 4} className="st-axis" />
            <text x={m.x + 2} y={lay.plotBottom + 16} className="st-wf-label">
              {formatMonth(m.month)}
            </text>
          </g>
        ))}
      </svg>
      <figcaption className="st-small sales-muted">The bars are the deals created each week, up to {lay.max} in the busiest one; a span marks an event from its first day to its last.</figcaption>
      <ul className="sales-legend">
        {map.channels.map((ch) => (
          <li key={ch.id}>
            <span className="st-lm-swatch" style={{ background: channelColour(map, ch.id) }} aria-hidden="true" />
            {ch.title}
          </li>
        ))}
      </ul>
    </figure>
  );
}

// ---- overlaps, touches, unattributed ----

function Overlaps({ c }: { c: ViewCtx }) {
  const { map } = c;
  const idx = map.overlaps.cohorts.map((id, i) => ({ id, i })).filter(({ i }) => (map.overlaps.cells[i]?.[i]?.count ?? 0) > 0);
  if (idx.length === 0) {
    return <p className="sales-muted">No cohort has a company among the deals selected.</p>;
  }
  const title = (id: string) => map.cohorts.find((x) => x.id === id)?.title ?? id;
  return (
    <div className="st-matrix-wrap">
      <table className="sales-table sales-table-compact st-lm-overlaps">
        <caption className="st-small sales-muted">The diagonal is a cohort's own companies; any other cell, the companies both cohorts have.</caption>
        <thead>
          <tr>
            <th scope="col">Cohort</th>
            {idx.map(({ id }) => (
              <th scope="col" key={id} className="st-r st-crit">
                {title(id)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {idx.map(({ id: a, i }) => (
            <tr key={a}>
              <th scope="row">{title(a)}</th>
              {idx.map(({ id: b, i: j }) => {
                const cell = map.overlaps.cells[i][j];
                const what = i === j ? `${title(a)}: its companies` : `${title(a)} and ${title(b)}: companies in both`;
                return (
                  <td key={b} className={`st-r ui-tnum${i === j ? " st-lm-diag" : ""}`}>
                    {cell.count > 0 && !map.redacted ? (
                      <button type="button" className="ui-link-btn" onClick={() => c.open(what, cell)} aria-label={`${what}: ${cell.count}. Show them`}>
                        {cell.count}
                      </button>
                    ) : (
                      <span className={cell.count === 0 ? "sales-muted" : ""}>{cell.count}</span>
                    )}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Touches({ c }: { c: ViewCtx }) {
  const t = c.map.touches;
  const period = c.q.from || c.q.to ? "in the period" : "in all";
  if (t.companies.count === 0) {
    return <p className="sales-muted">The outreach touched no company {period}.</p>;
  }
  return (
    <div className="st-lm-touches">
      <p className="st-small">
        {t.companies.count} companies touched {period};{" "}
        {t.with_deal.count > 0 ? (
          <button type="button" className="ui-link-btn" onClick={() => c.open("Touched companies with a deal", t.with_deal)}>
            {t.with_deal.count} of them have a deal
          </button>
        ) : (
          "none of them has a deal yet"
        )}
        . The period of the filters bounds the day of the touch.
      </p>
      {t.with_deal.count > 0 && (
        <table className="sales-table sales-table-compact">
          <thead>
            <tr>
              {c.map.levels.map((l) => (
                <th scope="col" key={l.level} className="st-r">
                  {l.title}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            <tr>
              {t.reach.map((cell, n) => (
                <StateCell key={n} c={c} cell={cell} title={`Touched companies · ${c.map.levels[n]?.title ?? n}`} />
              ))}
            </tr>
          </tbody>
        </table>
      )}
    </div>
  );
}

function Unattributed({ c, today, openDeal }: { c: ViewCtx; today: string; openDeal: (id: string) => void }) {
  const { map } = c;
  const u = map.unattributed;
  const [all, setAll] = useState(false);
  const rows = (map.rows ?? []).filter((r) => r.channel === (u.channel ?? ""));
  const shown = all ? rows : rows.slice(0, 15);
  return (
    <div>
      <p className="st-small">
        <strong className="ui-tnum">{formatPercent(u.share)}</strong> of the deals selected ({u.count} of {map.deals}) have no channel: no source, label, tag or event says where they came from. Marking them is the first task of the quarter.{" "}
        {u.count > 0 && !map.redacted && (
          <button type="button" className="ui-link-btn" onClick={() => c.open("Deals without a marked source", u)}>
            Open them in the side panel
          </button>
        )}
      </p>
      {shown.length > 0 && (
        <table className="sales-table sales-table-compact st-lm-rows">
          <thead>
            <tr>
              <th scope="col">Deal</th>
              <th scope="col">Company</th>
              <th scope="col">Created</th>
              <th scope="col">Pipeline and stage</th>
              <th scope="col">Source field</th>
              <th scope="col">Status</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((r) => (
              <tr key={r.id}>
                <th scope="row">
                  <button type="button" className="ui-link-btn" onClick={() => openDeal(r.id)}>
                    {r.title || r.id}
                  </button>
                </th>
                <td>{r.company ?? ""}</td>
                <td className="ui-tnum">{r.created ? formatDay(r.created, today, { year: true }) : "—"}</td>
                <td>{[r.pipeline, r.stage].filter(Boolean).join(" · ") || "No pipeline"}</td>
                <td>{r.source || "—"}</td>
                <td>{STATUS_LABEL[r.status] ?? r.status}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {rows.length > shown.length && (
        <button type="button" className="ui-btn" onClick={() => setAll(true)}>
          Show all {rows.length}
        </button>
      )}
    </div>
  );
}
