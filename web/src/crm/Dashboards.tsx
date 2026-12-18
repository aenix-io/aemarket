// The Dashboards screen (crm-ux.md section 10): a period with its
// comparison, filters by pipeline, owner, segment and source, and every
// block of crm.md "Dashboards" as tiles and charts. Every number and mark
// opens the deals behind it in a side list, which can filter the dashboard
// to that value or break the deals out by owner, pipeline, stage, source or
// deal type.

import { errorCode } from "./hooks";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { ColumnChart, FunnelBars, InlineBar, KpiTile, LineChart, Sparkline, StackedColumnChart, type LineSeries, type Series, type Slot } from "../charts";
import { useSales } from "../context";
import { crmHref, routeHref, type Route } from "../routes";
import { Chip, DatePicker, EmptyState, ErrorState, Icon, OptionList, PeekPanel, Popover, Select, Skeleton, Tabs, formatDate, useToast, type Option } from "../ui";
import { crmApi, SEGMENTS, type Dashboard, type DashboardQuery, type DashPipeline, type DealView } from "./api";
import {
  BOARD_LABEL,
  BOARDS,
  bucketLabel,
  chunks,
  COMPARE_LABEL,
  compareRange,
  days,
  delta,
  fxMissingText,
  monthLabels,
  moneyFormat,
  pct,
  PERIOD_LABEL,
  periodRange,
  PERIODS,
  plural,
  rangeLabel,
  ratesText,
  SEGMENT_LABEL,
  sourceLabel,
  weekLabel,
  type Board,
  type CompareMode,
  type PeriodPreset,
  type Range,
} from "./dashboard";
import { csvName, exportCsv, type CsvCell, type ExportEntity } from "./csv";
import "./crm.css";
import { formatNumber, formatPercent } from "../ui/format";
import { errorText } from "./useLoad";
import { ownerOptions, userName, userSeats } from "../users";

export type FilterKey = "pipeline" | "owner" | "segment" | "source";

export interface Filters {
  pipeline: string[];
  owner: string[];
  segment: string[];
  source: string[];
}

const FILTER_LABEL: Record<FilterKey, string> = {
  pipeline: "Pipeline",
  owner: "Owner",
  segment: "Segment",
  source: "Source",
};

/** Drill: the deals behind a number, with why they are in the list. */
export interface Drill {
  title: string;
  /** what: the mark's own description ("Stage Demo · Worldwide"). */
  what?: string;
  ids: string[];
  /** filter: the dashboard filter this mark stands for, if any. */
  filter?: { key: FilterKey; value: string; label: string };
  /** note: a line about records that are not deals (activities, companies). */
  note?: string;
}

function list(v: string | undefined): string[] {
  return v ? v.split(",").filter(Boolean) : [];
}

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

function toQuery(r: Range, f: Filters): DashboardQuery {
  return {
    from: r.from,
    to: r.to,
    pipeline_id: f.pipeline,
    owner: f.owner,
    segment: f.segment,
    source: f.source,
  };
}

// ---------------------------------------------------------------------------

export default function DashboardsScreen({ route }: { route: Route }) {
  const { state, setQuery, navigate } = useSales();
  const q = route.query;
  const today = state.today.date;
  const board = (BOARDS.includes(q.board as Board) ? q.board : "overview") as Board;
  const preset = (PERIODS.includes(q.period as PeriodPreset) ? q.period : "this_quarter") as PeriodPreset;
  const cmp = (q.cmp === "year" || q.cmp === "none" ? q.cmp : "previous") as CompareMode;
  const range = periodRange(preset, today, { from: q.from, to: q.to }, state.settings.week_start === "sunday" ? "sunday" : "monday");
  const prevRange = compareRange(range, cmp, preset);
  const filters: Filters = {
    pipeline: list(q.pipeline),
    owner: list(q.owner),
    segment: list(q.segment),
    source: list(q.source),
  };
  const filtered = filters.pipeline.length + filters.owner.length + filters.segment.length + filters.source.length > 0;
  const key = JSON.stringify([range, prevRange, filters]);

  const [dash, setDash] = useState<Dashboard | null>(null);
  const [prev, setPrev] = useState<Dashboard | null>(null);
  const [base, setBase] = useState<Dashboard | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [errorCode_, setErrorCode] = useState<string | undefined>(undefined);
  const [loading, setLoading] = useState(true);
  const [n, setN] = useState(0);
  const [drill, setDrill] = useState<Drill | null>(null);

  useEffect(() => {
    let live = true;
    setLoading(true);
    Promise.all([crmApi.dashboard(toQuery(range, filters)), prevRange ? crmApi.dashboard(toQuery(prevRange, filters)) : Promise.resolve(null)])
      .then(([cur, before]) => {
        if (!live) {
          return;
        }
        setDash(cur);
        setPrev(before);
        setError(null);
        setLoading(false);
        if (!filtered) {
          setBase(cur);
        }
      })
      .catch((e) => {
        if (live) {
          setError(errText(e));
          setErrorCode(errorCode(e));
          setLoading(false);
        }
      });
    return () => {
      live = false;
    };
  }, [key, n]);

  // The filter choices come from the unfiltered dashboard.
  useEffect(() => {
    if (!filtered || base) {
      return;
    }
    let live = true;
    crmApi
      .dashboard({ from: range.from, to: range.to })
      .then((d) => live && setBase(d))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [filtered, !!base]);

  const setFilter = (k: FilterKey, values: string[]) => setQuery({ [k]: values.length ? values.join(",") : undefined });

  return (
    <DashboardView
      dash={dash}
      prev={prev}
      base={base ?? dash}
      error={error}
      errorCode={errorCode_}
      loading={loading}
      retry={() => setN((x) => x + 1)}
      today={today}
      me={state.me}
      board={board}
      preset={preset}
      cmp={cmp}
      range={range}
      prevRange={prevRange}
      filters={filters}
      onBoard={(b) => setQuery({ board: b === "overview" ? undefined : b })}
      onPeriod={(p, custom) =>
        setQuery({
          period: p === "this_quarter" ? undefined : p,
          from: p === "custom" ? custom?.from : undefined,
          to: p === "custom" ? custom?.to : undefined,
        })
      }
      onCompare={(c) => setQuery({ cmp: c === "previous" ? undefined : c })}
      onFilter={setFilter}
      drill={drill}
      onDrill={setDrill}
      openDeal={(id) => navigate(crmHref("deals", id))}
    />
  );
}

// ---------------------------------------------------------------------------

export interface DashboardViewProps {
  dash: Dashboard | null;
  prev: Dashboard | null;
  base: Dashboard | null;
  error: string | null;
  /** errorCode: the server's code for the failure, shown under the text. */
  errorCode?: string;
  loading: boolean;
  retry: () => void;
  today: string;
  me: string;
  board: Board;
  preset: PeriodPreset;
  cmp: CompareMode;
  range: Range;
  prevRange: Range | null;
  filters: Filters;
  onBoard: (b: Board) => void;
  onPeriod: (p: PeriodPreset, custom?: Range) => void;
  onCompare: (c: CompareMode) => void;
  onFilter: (k: FilterKey, values: string[]) => void;
  drill: Drill | null;
  onDrill: (d: Drill | null) => void;
  openDeal: (id: string) => void;
}

export function DashboardView(p: DashboardViewProps) {
  const { dash, prev, base } = p;
  const options = useMemo(() => filterOptions(base, p.me), [base, p.me]);
  const periodText = p.preset === "custom" ? rangeLabel(p.range) : PERIOD_LABEL[p.preset].toLowerCase();

  const header = (
    <div className="crm-dash-head">
      <div className="crm-toolbar" role="toolbar" aria-label="Period and comparison">
        <span className="crm-dash-label">Period</span>
        <Select
          label="Period"
          value={p.preset}
          onChange={(v) => v && p.onPeriod(v as PeriodPreset, v === "custom" ? p.range : undefined)}
          options={PERIODS.map((x) => ({ value: x, label: PERIOD_LABEL[x] }))}
        />
        {p.preset === "custom" && (
          <>
            <DatePicker label="From" value={p.range.from} today={p.today} onChange={(d) => d && p.onPeriod("custom", { from: d, to: p.range.to })} />
            <span className="ui-faint">to</span>
            <DatePicker label="To" value={p.range.to} today={p.today} onChange={(d) => d && p.onPeriod("custom", { from: p.range.from, to: d })} />
          </>
        )}
        <span className="crm-dash-label">compared with</span>
        <Select
          label="Compared with"
          value={p.cmp}
          onChange={(v) => v && p.onCompare(v as CompareMode)}
          options={(Object.keys(COMPARE_LABEL) as CompareMode[]).map((c) => ({
            value: c,
            label: COMPARE_LABEL[c],
          }))}
        />
        <span className="ui-faint ui-tnum crm-dash-range">
          {rangeLabel(p.range)}
          {p.prevRange ? ` · compared with ${rangeLabel(p.prevRange)}` : ""}
        </span>
      </div>
      <div className="crm-toolbar" role="toolbar" aria-label="Filters">
        {(Object.keys(FILTER_LABEL) as FilterKey[]).map((k) => (
          <FilterButton key={k} label={FILTER_LABEL[k]} options={options[k]} value={p.filters[k]} onChange={(v) => p.onFilter(k, v)} />
        ))}
        {(Object.keys(FILTER_LABEL) as FilterKey[]).some((k) => p.filters[k].length > 0) && (
          <button type="button" className="ui-link-btn" onClick={() => (Object.keys(FILTER_LABEL) as FilterKey[]).forEach((k) => p.onFilter(k, []))}>
            Clear filters
          </button>
        )}
        {p.loading && dash && (
          <span className="ui-faint crm-dash-busy" role="status">
            <Icon name="spinner" size={14} /> Updating
          </span>
        )}
      </div>
      <Tabs label="Dashboards" idBase="crm-dash" value={p.board} onChange={(b) => p.onBoard(b as Board)} items={BOARDS.map((b) => ({ id: b, label: BOARD_LABEL[b] }))} />
    </div>
  );

  let body: ReactNode;
  if (p.error && !dash) {
    body = <ErrorState text={`The dashboard could not be loaded. ${p.error}`} code={p.errorCode} onRetry={p.retry} />;
  } else if (!dash) {
    body = (
      <div className="crm-dash-grid">
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="crm-w-6 crm-widget">
            <Skeleton shape="chart" />
          </div>
        ))}
      </div>
    );
  } else {
    const ctx: BlockCtx = {
      csv: (title, rows) => ({ title, name: csvName(title, dash.from, dash.to), rows }),
      dash,
      prev,
      periodText,
      drill: p.onDrill,
      filters: p.filters,
      cmpLabel: p.prevRange ? COMPARE_LABEL[p.cmp].toLowerCase() : "",
    };
    body = (
      <div className="crm-dash-grid" role="tabpanel" id={`crm-dash-panel-${p.board}`} aria-labelledby={`crm-dash-tab-${p.board}`}>
        {p.error && (
          <p className="crm-w-12 ui-danger-text" role="alert">
            The dashboard could not be refreshed. {p.error}{" "}
            <button type="button" className="ui-link-btn" onClick={p.retry}>
              Retry
            </button>
          </p>
        )}
        <FxNotes dash={dash} onDrill={p.onDrill} />
        <BoardBlocks board={p.board} c={ctx} />
      </div>
    );
  }

  return (
    <div className="crm-dash" data-fb="crm.dashboards">
      {header}
      {body}
      {p.drill && (
        <DrillPanel
          drill={p.drill}
          today={p.today}
          range={p.range}
          filters={p.filters}
          onClose={() => p.onDrill(null)}
          onFilter={p.onFilter}
          openDeal={p.openDeal}
          currency={dash?.currency ?? "USD"}
        />
      )}
    </div>
  );
}

function filterOptions(d: Dashboard | null, me: string): Record<FilterKey, Option[]> {
  const owners = new Set<string>([me, ...userSeats()]);
  const sources = new Set<string>();
  if (d) {
    d.activity.weeks.forEach((w) => w.owner && owners.add(w.owner));
    d.activity.overdue.forEach((o) => o.owner && owners.add(o.owner));
    Object.values(d.hygiene).forEach((l) => l.deals.forEach((x) => x.owner && owners.add(x.owner)));
    d.sources.by_source.forEach((s) => sources.add(s.key));
    d.win_rate.by_source.forEach((s) => sources.add(s.key));
  }
  return {
    pipeline: (d?.pipelines ?? []).map((x) => ({ value: x.id, label: x.name })),
    owner: ownerOptions(owners),
    segment: SEGMENTS.map((s) => ({ value: s, label: SEGMENT_LABEL[s] ?? s })),
    // "No source" last, like "No segment".
    source: [...sources].sort((a, b) => Number(a === "none") - Number(b === "none") || a.localeCompare(b)).map((s) => ({ value: s, label: sourceLabel(s) })),
  };
}

function FilterButton({ label, options, value, onChange }: { label: string; options: Option[]; value: string[]; onChange: (v: string[]) => void }) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const names = value.map((v) => options.find((o) => o.value === v)?.label ?? v);
  return (
    <>
      <button
        ref={ref}
        type="button"
        className={`ui-btn ui-btn-ghost crm-filter${value.length ? " crm-filter-on" : ""}`}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
      >
        <span className="crm-filter-key">{label}:</span>
        <span className="ui-ellipsis">{value.length === 0 ? "all" : names.length > 2 ? `${names.slice(0, 2).join(", ")} +${names.length - 2}` : names.join(", ")}</span>
        <Icon name="chevron-down" size={14} />
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} label={label} width={280} role="listbox">
        <OptionList
          label={label}
          options={options}
          selected={value}
          multi
          onPick={(v) => onChange(value.includes(v) ? value.filter((x) => x !== v) : [...value, v])}
          onClose={() => setOpen(false)}
          placeholder={`Search ${label.toLowerCase()}s`}
        />
      </Popover>
    </>
  );
}

// ---------------------------------------------------------------------------
// The blocks. Each reads the dashboard and opens its deals through drill.

interface BlockCtx {
  /** csv: the export of a block, named after its title and the period. */
  csv: (title: string, rows: () => CsvCell[][]) => CsvExport;
  dash: Dashboard;
  prev: Dashboard | null;
  periodText: string;
  drill: (d: Drill) => void;
  filters: Filters;
  cmpLabel: string;
}

function BoardBlocks({ board, c }: { board: Board; c: BlockCtx }) {
  switch (board) {
    case "overview":
      return (
        <>
          <Kpis c={c} />
          <PipelineFunnel c={c} span={6} />
          <ForecastBlock c={c} span={6} />
          <ConversionBlock c={c} span={6} />
          <LostReasons c={c} span={6} />
          <HygieneTiles c={c} />
          <OwnersBlock c={c} />
        </>
      );
    case "forecast":
      return (
        <>
          <ForecastBlock c={c} span={12} />
          <OwnersBlock c={c} />
          <PipelineFunnel c={c} span={6} />
          <PipelineTable c={c} span={6} />
        </>
      );
    case "bookings":
      return (
        <>
          <Kpis c={c} only={["won", "arr", "lost", "created"]} />
          <BookingsBlock c={c} />
          <LostReasons c={c} span={12} />
        </>
      );
    case "conversion":
      return (
        <>
          <Kpis c={c} only={["rate", "cycle", "won", "lost"]} />
          <WinRateBlock c={c} />
          <ConversionBlock c={c} span={12} />
        </>
      );
    case "sources":
      return <SourcesBlock c={c} />;
    case "activity":
      return <ActivityBlock c={c} />;
    case "forms":
      return <FormsBlock c={c} />;
    case "outreach":
      return <OutreachBlock c={c} />;
    case "hygiene":
      return (
        <>
          <HygieneTiles c={c} />
          <HygieneLists c={c} />
        </>
      );
  }
}

const sum = (xs: readonly number[]) => xs.reduce((a, b) => a + b, 0);

/** cur: a money column's head in the report currency. */
const cur = (label: string, dash: Dashboard) => `${label} (${dash.currency})`;

/** pctCell: a share as a percent with one decimal, as the screen shows it. */
const pctCell = (v: number | null | undefined): CsvCell => (v === null || v === undefined ? null : Math.round(v * 1000) / 10);

type KpiId = "open" | "weighted" | "won" | "rate" | "cycle" | "arr" | "lost" | "created";

function Kpis({ c, only }: { c: BlockCtx; only?: KpiId[] }) {
  const { dash, prev } = c;
  const m = moneyFormat(dash.currency);
  const openIds = dash.pipelines.flatMap((x) => x.deal_ids);
  const openAmount = sum(dash.pipelines.map((x) => x.amount));
  const weighted = sum(dash.pipelines.map((x) => x.weighted));
  const won = dash.bookings.total;
  const wr = dash.win_rate.period;
  const lostAmount = sum(dash.lost_reasons.map((l) => l.amount));
  const lostCount = sum(dash.lost_reasons.map((l) => l.count));
  const created = sum(dash.sources.by_source.map((s) => s.deals + s.leads));
  const prevLost = prev ? sum(prev.lost_reasons.map((l) => l.amount)) : null;
  const prevCreated = prev ? sum(prev.sources.by_source.map((s) => s.deals + s.leads)) : null;
  const rates = dash.win_rate.months.map((g) => g.rate).filter((r): r is number => r !== null);
  const tiles: Record<KpiId, ReactNode> = {
    open: (
      <KpiTile
        key="open"
        label="Open pipeline"
        value={m.compact(openAmount)}
        sub={`${plural(openIds.length, "open deal")} now`}
        onOpen={() =>
          c.drill({
            title: "Open pipeline",
            what: "every open deal now",
            ids: openIds,
          })
        }
      />
    ),
    weighted: (
      <KpiTile
        key="weighted"
        label="Weighted pipeline"
        value={m.compact(weighted)}
        sub="value × probability, now"
        onOpen={() =>
          c.drill({
            title: "Weighted pipeline",
            what: "every open deal now",
            ids: openIds,
          })
        }
      />
    ),
    won: (
      <KpiTile
        key="won"
        label="Won"
        value={m.compact(won.won)}
        sub={plural(won.count, "deal")}
        delta={delta(won.won, prev?.bookings.total.won, "amount")}
        compareLabel={c.cmpLabel ? `compared with the ${c.cmpLabel}` : undefined}
        spark={dash.bookings.months.map((x) => x.won)}
        onOpen={() =>
          c.drill({
            title: "Won",
            what: `deals won ${c.periodText}`,
            ids: won.deal_ids,
          })
        }
      />
    ),
    rate: (
      <KpiTile
        key="rate"
        label="Win rate"
        value={pct(wr.rate)}
        sub={`${wr.won} won of ${wr.won + wr.lost} closed`}
        delta={delta(wr.rate, prev?.win_rate.period.rate, "rate")}
        compareLabel={c.cmpLabel ? `compared with the ${c.cmpLabel}` : undefined}
        spark={rates}
        onOpen={() =>
          c.drill({
            title: "Closed deals",
            what: `won and lost ${c.periodText}`,
            ids: wr.deal_ids,
          })
        }
      />
    ),
    cycle: (
      <KpiTile
        key="cycle"
        label="Median days to win"
        value={days(wr.median_days_to_win)}
        sub="from creation to the win"
        delta={delta(wr.median_days_to_win, prev?.win_rate.period.median_days_to_win, "days", false)}
        compareLabel={c.cmpLabel ? `compared with the ${c.cmpLabel}` : undefined}
        onOpen={() =>
          c.drill({
            title: "Won",
            what: `deals won ${c.periodText}`,
            ids: won.deal_ids,
          })
        }
      />
    ),
    arr: (
      <KpiTile
        key="arr"
        label="New ARR"
        value={m.compact(won.new_arr)}
        sub="recurring revenue won"
        delta={delta(won.new_arr, prev?.bookings.total.new_arr, "amount")}
        compareLabel={c.cmpLabel ? `compared with the ${c.cmpLabel}` : undefined}
        spark={dash.bookings.months.map((x) => x.new_arr)}
        onOpen={() =>
          c.drill({
            title: "Won",
            what: `deals won ${c.periodText}`,
            ids: won.deal_ids,
          })
        }
      />
    ),
    lost: (
      <KpiTile
        key="lost"
        label="Lost"
        value={m.compact(lostAmount)}
        sub={plural(lostCount, "deal")}
        delta={delta(lostAmount, prevLost, "amount", false)}
        compareLabel={c.cmpLabel ? `compared with the ${c.cmpLabel}` : undefined}
        onOpen={() =>
          c.drill({
            title: "Lost",
            what: `deals lost ${c.periodText}`,
            ids: dash.lost_reasons.flatMap((l) => l.deal_ids),
          })
        }
      />
    ),
    created: (
      <KpiTile
        key="created"
        label="New deals and leads"
        value={formatNumber(created)}
        sub={`created ${c.periodText}`}
        delta={delta(created, prevCreated, "count")}
        compareLabel={c.cmpLabel ? `compared with the ${c.cmpLabel}` : undefined}
        onOpen={() =>
          c.drill({
            title: "New deals and leads",
            what: `created ${c.periodText}`,
            ids: dash.sources.by_source.flatMap((s) => s.deal_ids),
          })
        }
      />
    ),
  };
  const ids: KpiId[] = only ?? ["open", "weighted", "won", "rate", "cycle", "arr", "lost", "created"];
  const rows: Record<KpiId, CsvCell[]> = {
    open: ["Open pipeline, now", openAmount, openIds.length],
    weighted: ["Weighted pipeline, now", weighted, openIds.length],
    won: ["Won", won.won, won.count],
    rate: ["Win rate, %", pctCell(wr.rate), wr.won + wr.lost],
    cycle: ["Median days to win", wr.median_days_to_win, wr.won],
    arr: ["New ARR", won.new_arr, won.count],
    lost: ["Lost", lostAmount, lostCount],
    created: ["New deals and leads", created, created],
  };
  const csv = c.csv("Key numbers", () => [["Number", `Value (${dash.currency}, percent or days)`, "Deals"], ...ids.map((id) => rows[id])]);
  return (
    <div className="crm-w-12">
      <div className="crm-kpis" role="group" aria-label="Key numbers">
        {ids.map((id) => tiles[id])}
      </div>
      <div className="crm-widget-foot">
        <CsvButton csv={csv} />
      </div>
    </div>
  );
}

/** pipelinesWithDeals: the pipelines that hold open deals, the largest
 *  first, then the rest. */
function rankPipelines(ps: readonly DashPipeline[]): DashPipeline[] {
  return [...ps].sort((a, b) => b.amount - a.amount || b.count - a.count);
}

function PipelinePicker({ pipelines, value, onChange, label }: { pipelines: { id: string; name: string; hint?: string }[]; value: string; onChange: (id: string) => void; label: string }) {
  return (
    <Select
      label={label}
      value={value}
      onChange={(v) => v && onChange(v)}
      options={pipelines.map((x) => ({
        value: x.id,
        label: x.hint ? `${x.name} · ${x.hint}` : x.name,
      }))}
    />
  );
}

function PipelineFunnel({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const m = moneyFormat(dash.currency);
  const ranked = rankPipelines(dash.pipelines);
  const [pid, setPid] = useState(ranked[0]?.id ?? "");
  const pl = dash.pipelines.find((x) => x.id === pid) ?? ranked[0];
  const [measure, setMeasure] = useState<"value" | "count">(pl && pl.amount > 0 ? "value" : "count");
  useEffect(() => {
    if (pl) {
      setMeasure(pl.amount > 0 ? "value" : "count");
    }
  }, [pl?.id]);
  if (!pl) {
    return (
      <Widget span={span}>
        <EmptyState icon="pipeline" text="There are no pipelines yet." />
      </Widget>
    );
  }
  const noAmount = pl.deal_ids.filter((id) => dash.hygiene.no_amount.deal_ids.includes(id));
  const rows = pl.stages.map((s) => ({
    key: s.id,
    label: s.name,
    value: measure === "value" ? s.amount : s.count,
    inner: measure === "value" ? s.weighted : undefined,
    note: measure === "value" ? `${plural(s.count, "deal")} · ${s.probability}%` : `${m.compact(s.amount)} · ${s.probability}%`,
  }));
  const controls = (
    <span className="crm-chart-controls">
      <PipelinePicker
        label="Pipeline"
        value={pl.id}
        onChange={setPid}
        pipelines={ranked.map((x) => ({
          id: x.id,
          name: x.name,
          hint: plural(x.count, "deal"),
        }))}
      />
      <Seg
        value={measure}
        onChange={setMeasure}
        options={[
          { value: "value", label: "Value" },
          { value: "count", label: "Count" },
        ]}
        label="Measure"
      />
    </span>
  );
  const csv = c.csv("Open pipeline by stage", () => [
    ["Pipeline", "Stage", "Probability, %", "Deals", cur("Value", dash), cur("Weighted", dash)],
    ...dash.pipelines.flatMap((x) => x.stages.map((st): CsvCell[] => [x.name, st.name, st.probability, st.count, st.amount, st.weighted])),
  ]);
  return (
    <Widget span={span} csv={csv}>
      <FunnelBars
        title="Open pipeline by stage"
        subtitle={`${m.compact(pl.amount)} · ${plural(pl.count, "deal")} now`}
        rows={rows}
        format={measure === "value" ? m.compact : (v) => formatNumber(v)}
        valueLabel={measure === "value" ? "Value" : "Deals"}
        innerLabel={measure === "value" ? "Weighted" : undefined}
        controls={controls}
        empty={pl.count === 0 ? `No open deals in ${pl.name}.` : undefined}
        onPick={(i) => {
          const s = pl.stages[i];
          c.drill({
            title: s.name,
            what: `open deals in ${pl.name} now`,
            ids: s.deal_ids,
            filter: { key: "pipeline", value: pl.id, label: pl.name },
          });
        }}
        footnote={
          measure === "value" && noAmount.length > 0 ? (
            <button
              type="button"
              className="ui-link-btn"
              onClick={() =>
                c.drill({
                  title: "Without an amount",
                  what: `open deals in ${pl.name}`,
                  ids: noAmount,
                })
              }
            >
              {plural(noAmount.length, "deal")} without an amount {noAmount.length === 1 ? "is" : "are"} not counted
            </button>
          ) : undefined
        }
      />
    </Widget>
  );
}

function PipelineTable({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const m = moneyFormat(dash.currency);
  const ranked = rankPipelines(dash.pipelines);
  const max = Math.max(0, ...ranked.map((x) => x.amount));
  return (
    <Widget
      span={span}
      title="Open pipeline by pipeline"
      subtitle="now"
      csv={c.csv("Open pipeline by pipeline", () => [["Pipeline", "Deals", cur("Value", dash), cur("Weighted", dash)], ...ranked.map((x): CsvCell[] => [x.name, x.count, x.amount, x.weighted])])}
    >
      <div className="sales-table-wrap">
        <table className="sales-table sales-table-compact crm-num-table">
          <thead>
            <tr>
              <th scope="col">Pipeline</th>
              <th scope="col" className="sales-num">
                Deals
              </th>
              <th scope="col" className="sales-num">
                Value
              </th>
              <th scope="col" className="sales-num">
                Weighted
              </th>
            </tr>
          </thead>
          <tbody>
            {ranked.map((x) => (
              <tr key={x.id}>
                <th scope="row">
                  <button
                    type="button"
                    className="ui-link-btn"
                    onClick={() =>
                      c.drill({
                        title: x.name,
                        what: "open deals now",
                        ids: x.deal_ids,
                        filter: { key: "pipeline", value: x.id, label: x.name },
                      })
                    }
                  >
                    {x.name}
                  </button>
                </th>
                <td className="sales-num">{x.count}</td>
                <td className="sales-num">
                  {m.compact(x.amount)}
                  <InlineBar value={x.amount} max={max} />
                </td>
                <td className="sales-num">{m.compact(x.weighted)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Widget>
  );
}

/** OwnersBlock: each owner's pipeline, results in the period and the deals
 *  that need care, so a lead sees who is behind. */
function OwnersBlock({ c }: { c: BlockCtx }) {
  const { dash } = c;
  const m = moneyFormat(dash.currency);
  const rows = dash.owners ?? [];
  if (rows.length === 0) {
    return null;
  }
  const name = (o: string) => (o ? userName(o) : "No owner");
  return (
    <Widget
      span={12}
      title="By owner"
      subtitle="open now, won and lost in the period"
      csv={c.csv("By owner", () => [
        ["Owner", "Open deals", cur("Open value", dash), cur("Weighted", dash), "Won", cur("Won value", dash), "Lost", cur("Lost value", dash), "Win rate (%)", "Open tasks", "Overdue tasks", "Without a next step", "Rotting"],
        ...rows.map((o): CsvCell[] => [name(o.owner), o.open, o.open_amount, o.weighted, o.won, o.won_amount, o.lost, o.lost_amount, o.won + o.lost ? pctCell(o.win_rate) : null, o.open_tasks, o.overdue_tasks, o.no_next_step, o.rotting]),
      ])}
    >
      <div className="sales-table-wrap">
        <table className="sales-table sales-table-compact crm-num-table">
          <thead>
            <tr>
              <th scope="col">Owner</th>
              <th scope="col" className="sales-num">Open</th>
              <th scope="col" className="sales-num">Value</th>
              <th scope="col" className="sales-num">Weighted</th>
              <th scope="col" className="sales-num">Won</th>
              <th scope="col" className="sales-num">Lost</th>
              <th scope="col" className="sales-num">Win rate</th>
              <th scope="col" className="sales-num">Overdue tasks</th>
              <th scope="col" className="sales-num">Without a next step</th>
              <th scope="col" className="sales-num">Rotting</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((o) => (
              <tr key={o.owner || "-"}>
                <th scope="row">{name(o.owner)}</th>
                <td className="sales-num">{o.open}</td>
                <td className="sales-num">{m.compact(o.open_amount)}</td>
                <td className="sales-num">{m.compact(o.weighted)}</td>
                <td className="sales-num">
                  {o.won} · {m.compact(o.won_amount)}
                </td>
                <td className="sales-num">
                  {o.lost} · {m.compact(o.lost_amount)}
                </td>
                <td className="sales-num">{o.won + o.lost ? formatPercent(o.win_rate) : "—"}</td>
                <td className={`sales-num${o.overdue_tasks ? " ui-danger-text" : ""}`}>
                  {o.overdue_tasks} of {o.open_tasks}
                </td>
                <td className={`sales-num${o.no_next_step ? " ui-warning-text" : ""}`}>{o.no_next_step}</td>
                <td className="sales-num">{o.rotting}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Widget>
  );
}

function ForecastBlock({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const m = moneyFormat(dash.currency);
  const fc = dash.forecast;
  const many = new Set(fc.filter((b) => /^\d{4}-/.test(b.bucket)).map((b) => b.bucket.slice(0, 4))).size > 1;
  const omitted = sum(fc.map((b) => b.omitted));
  const total = sum(fc.map((b) => b.amount));
  const undated = fc.find((b) => b.bucket === "undated");
  const omittedIds = fc.flatMap((b) => b.omitted_ids ?? []);
  const csv = c.csv("Forecast by expected close month", () => [
    ["Expected close", "Deals", cur("Value", dash), cur("Weighted", dash), cur("Commit", dash), cur("Best case", dash), cur("Pipeline", dash), "Deals left out", cur("Left out", dash)],
    ...fc.map((b): CsvCell[] => [bucketLabel(b.bucket, true), b.count, b.amount, b.weighted, b.commit, b.best_case, b.pipeline, (b.omitted_ids ?? []).length, b.omitted]),
  ]);
  return (
    <Widget span={span} csv={csv}>
      <StackedColumnChart
        title="Forecast by expected close month"
        subtitle={`${m.compact(total)} open · ${m.compact(sum(fc.map((b) => b.weighted)))} weighted`}
        categories={fc.map((b) => bucketLabel(b.bucket, many))}
        keys={[
          { key: "commit", label: "Commit", className: "crm-fc-commit" },
          { key: "best", label: "Best case", className: "crm-fc-best" },
          { key: "pipeline", label: "Pipeline", className: "crm-fc-pipeline" },
        ]}
        values={fc.map((b) => [b.commit, b.best_case, b.pipeline])}
        format={m.compact}
        empty={total === 0 ? "No open deals with an amount." : undefined}
        onPick={(i) =>
          c.drill({
            title: `Expected to close: ${bucketLabel(fc[i].bucket, true)}`,
            what: "open deals now",
            ids: fc[i].deal_ids,
          })
        }
        footnote={
          <>
            {undated && undated.count > 0 && (
              <button
                type="button"
                className="ui-link-btn"
                onClick={() =>
                  c.drill({
                    title: "No expected close date",
                    what: "open deals now",
                    ids: undated.deal_ids,
                  })
                }
              >
                {plural(undated.count, "open deal")} {undated.count === 1 ? "has" : "have"} no expected close date
              </button>
            )}
            {omitted > 0 && (
              <>
                {" · "}
                <button
                  type="button"
                  className="ui-link-btn"
                  onClick={() =>
                    c.drill({
                      title: "Left out of the forecast",
                      what: "open deals their owners left out",
                      ids: omittedIds,
                    })
                  }
                >
                  {m.compact(omitted)} left out of the forecast by their owners
                </button>
              </>
            )}
          </>
        }
      />
    </Widget>
  );
}

function BookingsBlock({ c }: { c: BlockCtx }) {
  const { dash, prev } = c;
  const m = moneyFormat(dash.currency);
  const months = dash.bookings.months;
  const cats = monthLabels(months.map((x) => x.month));
  const nothing = dash.bookings.total.count === 0;
  const arrSeries: Series[] = [
    {
      key: "arr",
      label: "New ARR",
      slot: 1,
      values: months.map((x) => x.new_arr),
    },
  ];
  if (prev && prev.bookings.months.length) {
    arrSeries.push({
      key: "prev",
      label: `New ARR, ${c.cmpLabel}`,
      slot: 1,
      ghost: true,
      values: months.map((_, i) => prev.bookings.months[i]?.new_arr ?? 0),
    });
  }
  const wonSeries: Series[] = [{ key: "won", label: "Won", slot: 1, values: months.map((x) => x.won) }];
  if (prev && prev.bookings.months.length) {
    wonSeries.push({
      key: "prev",
      label: `Won, ${c.cmpLabel}`,
      slot: 1,
      ghost: true,
      values: months.map((_, i) => prev.bookings.months[i]?.won ?? 0),
    });
  }
  const empty = nothing ? `No deals were won ${c.periodText}.` : undefined;
  const bookingRows = (): CsvCell[][] => [
    ["Month", "Deals won", cur("Won", dash), cur("New business", dash), cur("Expansion and renewal", dash), cur("Other", dash), cur("New ARR", dash)],
    ...[...months, dash.bookings.total].map((x, i): CsvCell[] => [i < months.length ? x.month : "Total", x.count, x.won, x.new_business, x.expansion_renewal, x.other, x.new_arr]),
  ];
  return (
    <>
      <Widget span={6} csv={c.csv("Bookings per month by deal type", bookingRows)}>
        <StackedColumnChart
          title="Bookings per month by deal type"
          subtitle={`${m.compact(dash.bookings.total.won)} won · ${plural(dash.bookings.total.count, "deal")}`}
          categories={cats}
          keys={[
            { key: "new", label: "New business", className: "crm-c1" },
            { key: "exp", label: "Expansion and renewal", className: "crm-c2" },
            { key: "other", label: "Other", className: "crm-c3" },
          ]}
          values={months.map((x) => [x.new_business, x.expansion_renewal, x.other])}
          format={m.compact}
          empty={empty}
          onPick={(i) =>
            c.drill({
              title: `Won in ${cats[i]}`,
              what: `deals won in ${months[i].month}`,
              ids: months[i].deal_ids,
            })
          }
        />
      </Widget>
      <Widget span={6} csv={c.csv("Won per month", bookingRows)}>
        <ColumnChart
          title="Won per month"
          subtitle={prev ? `compared with ${c.cmpLabel}` : undefined}
          categories={cats}
          series={wonSeries}
          format={m.compact}
          exact={m.exact}
          extra={(i) => plural(months[i].count, "deal")}
          empty={empty}
          onPick={(i) =>
            c.drill({
              title: `Won in ${cats[i]}`,
              what: `deals won in ${months[i].month}`,
              ids: months[i].deal_ids,
            })
          }
        />
      </Widget>
      <Widget span={12} csv={c.csv("New annual recurring revenue per month", bookingRows)}>
        <ColumnChart
          title="New annual recurring revenue per month"
          subtitle="monthly contracts × 12, annual as they are"
          categories={cats}
          series={arrSeries}
          format={m.compact}
          exact={m.exact}
          empty={dash.bookings.total.new_arr === 0 ? `No recurring revenue was won ${c.periodText}.` : undefined}
          onPick={(i) =>
            c.drill({
              title: `Won in ${cats[i]}`,
              what: `deals won in ${months[i].month}`,
              ids: months[i].deal_ids,
            })
          }
          height={160}
        />
      </Widget>
    </>
  );
}

function WinRateBlock({ c }: { c: BlockCtx }) {
  const { dash, prev } = c;
  const m = moneyFormat(dash.currency);
  const months = dash.win_rate.months;
  const cats = monthLabels(months.map((x) => x.key));
  const series: LineSeries[] = [
    {
      key: "rate",
      label: "Win rate",
      slot: 1,
      values: months.map((x) => x.rate),
    },
  ];
  if (prev && prev.win_rate.months.length) {
    series.push({
      key: "prev",
      label: `Win rate, ${c.cmpLabel}`,
      slot: 1,
      ghost: true,
      values: months.map((_, i) => prev.win_rate.months[i]?.rate ?? null),
    });
  }
  const closed = sum(months.map((x) => x.won + x.lost));
  const empty = closed === 0 ? `No deals were closed ${c.periodText}.` : undefined;
  const monthRows = (): CsvCell[][] => [
    ["Month", "Won", "Lost", "Win rate, %", cur("Won value", dash), "Median days to win"],
    ...[...months, dash.win_rate.period].map((x, i): CsvCell[] => [i < months.length ? x.key : "Period", x.won, x.lost, pctCell(x.rate), x.won_amount, x.median_days_to_win]),
  ];
  return (
    <>
      <Widget span={6} csv={c.csv("Win rate per month", monthRows)}>
        <LineChart
          title="Win rate per month"
          subtitle="won of won and lost"
          categories={cats}
          series={series}
          format={(v) => formatPercent(v)}
          max={1}
          extra={(i) => `${months[i].won} won, ${months[i].lost} lost`}
          empty={empty}
          onPick={(i) =>
            c.drill({
              title: `Closed in ${cats[i]}`,
              what: "won and lost deals",
              ids: months[i].deal_ids,
            })
          }
        />
      </Widget>
      <Widget span={6} csv={c.csv("Median days to win per month", monthRows)}>
        <ColumnChart
          title="Median days to win per month"
          subtitle="from creation to the win"
          categories={cats}
          series={[
            {
              key: "days",
              label: "Median days",
              slot: 2,
              values: months.map((x) => x.median_days_to_win ?? 0),
            },
          ]}
          format={(v) => String(Math.round(v))}
          exact={(v) => days(v)}
          counts
          extra={(i) => plural(months[i].won, "deal") + " won"}
          empty={sum(months.map((x) => x.won)) === 0 ? `No deals were won ${c.periodText}.` : undefined}
          onPick={(i) =>
            c.drill({
              title: `Closed in ${cats[i]}`,
              what: "won and lost deals",
              ids: months[i].deal_ids,
            })
          }
        />
      </Widget>
      <WinTable c={c} span={6} title="Win rate by source" rows={dash.win_rate.by_source} label={sourceLabel} filterKey="source" money={m.compact} />
      <WinTable c={c} span={6} title="Win rate by segment" rows={dash.win_rate.by_segment} label={(k) => SEGMENT_LABEL[k] ?? k} filterKey="segment" money={m.compact} />
    </>
  );
}

function WinTable({
  c,
  span,
  title,
  rows,
  label,
  filterKey,
  money,
}: {
  c: BlockCtx;
  span: 6 | 12;
  title: string;
  rows: Dashboard["win_rate"]["by_source"];
  label: (k: string) => string;
  filterKey: FilterKey;
  money: (v: number) => string;
}) {
  return (
    <Widget
      span={span}
      title={title}
      subtitle={`deals closed ${c.periodText}`}
      csv={c.csv(title, () => [
        [filterKey === "source" ? "Source" : "Segment", "Win rate, %", "Won", "Lost", cur("Won value", c.dash), "Median days to win"],
        ...rows.map((r): CsvCell[] => [label(r.key), pctCell(r.rate), r.won, r.lost, r.won_amount, r.median_days_to_win]),
      ])}
    >
      {rows.length === 0 ? (
        <p className="crm-widget-empty">No deals were closed {c.periodText}.</p>
      ) : (
        <div className="sales-table-wrap">
          <table className="sales-table sales-table-compact crm-num-table">
            <thead>
              <tr>
                <th scope="col">{filterKey === "source" ? "Source" : "Segment"}</th>
                <th scope="col" className="sales-num">
                  Win rate
                </th>
                <th scope="col" className="sales-num">
                  Won
                </th>
                <th scope="col" className="sales-num">
                  Lost
                </th>
                <th scope="col" className="sales-num">
                  Won value
                </th>
                <th scope="col" className="sales-num">
                  Median days
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.key}>
                  <th scope="row">
                    <button
                      type="button"
                      className="ui-link-btn"
                      onClick={() =>
                        c.drill({
                          title: label(r.key),
                          what: `deals closed ${c.periodText}`,
                          ids: r.deal_ids,
                          filter: {
                            key: filterKey,
                            value: r.key,
                            label: label(r.key),
                          },
                        })
                      }
                    >
                      {label(r.key)}
                    </button>
                  </th>
                  <td className="sales-num">
                    {pct(r.rate)}
                    <InlineBar value={r.rate ?? 0} max={1} />
                  </td>
                  <td className="sales-num">{r.won}</td>
                  <td className="sales-num">{r.lost}</td>
                  <td className="sales-num">{money(r.won_amount)}</td>
                  <td className="sales-num">{days(r.median_days_to_win)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Widget>
  );
}

function ConversionBlock({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const ranked = [...dash.conversion].sort((a, b) => sum(b.stages.map((s) => s.entered)) - sum(a.stages.map((s) => s.entered)));
  const [pid, setPid] = useState(ranked[0]?.pipeline_id ?? "");
  const cv = dash.conversion.find((x) => x.pipeline_id === pid) ?? ranked[0];
  if (!cv) {
    return (
      <Widget span={span} title="Conversion between stages">
        <p className="crm-widget-empty">There are no pipelines yet.</p>
      </Widget>
    );
  }
  const entered = sum(cv.stages.map((s) => s.entered));
  const csv = c.csv("Conversion between stages", () => [
    ["Pipeline", "Stage", "Entered", "Moved on", "Moved on, %", "Median days in the stage", "Imported deals left out of the pipeline"],
    ...dash.conversion.flatMap((x) => x.stages.map((st): CsvCell[] => [x.name, st.name, st.entered, st.advanced, pctCell(st.rate), st.median_days, x.excluded ?? 0])),
  ]);
  const excluded = cv.excluded ?? 0;
  return (
    <Widget span={span} csv={csv}>
      <FunnelBars
        title="Conversion between stages"
        subtitle={`deals that entered a stage ${c.periodText}`}
        labelHead="Stage"
        rows={cv.stages.map((s) => ({
          key: s.stage_id,
          label: s.name,
          value: s.entered,
          inner: s.advanced,
          note: s.entered === 0 ? "none entered" : `${pct(s.rate)} moved on${s.median_days !== null && s.median_days !== undefined ? ` · median ${days(s.median_days)}` : ""}`,
        }))}
        format={(v) => formatNumber(v)}
        valueLabel="Entered"
        innerLabel="Moved on"
        controls={
          <span className="crm-chart-controls">
            <PipelinePicker
              label="Pipeline"
              value={cv.pipeline_id}
              onChange={setPid}
              pipelines={ranked.map((x) => ({
                id: x.pipeline_id,
                name: x.name,
                hint: `${sum(x.stages.map((s) => s.entered))} entered`,
              }))}
            />
          </span>
        }
        empty={entered === 0 ? `No deal entered a stage of ${cv.name} ${c.periodText}.` : undefined}
        footnote={
          excluded > 0 ? (
            <button
              type="button"
              className="ui-link-btn"
              onClick={() =>
                c.drill({
                  title: "Left out of the conversion",
                  what: `${cv.name}, ${c.periodText}`,
                  ids: cv.excluded_ids,
                  note: "These deals came from Pipedrive. Pipedrive's export keeps only when a deal was created and when it last changed stage, so their stage history is rebuilt from those two dates and would show every skipped stage as a drop-off.",
                })
              }
            >
              {plural(excluded, "deal")} imported from Pipedrive {excluded === 1 ? "is" : "are"} left out, because Pipedrive kept only two dates of {excluded === 1 ? "its" : "their"} stage history.
            </button>
          ) : undefined
        }
        onPick={(i) => {
          const s = cv.stages[i];
          c.drill({
            title: `Entered ${s.name}`,
            what: `${cv.name}, ${c.periodText}`,
            ids: s.deal_ids,
            filter: { key: "pipeline", value: cv.pipeline_id, label: cv.name },
          });
        }}
      />
    </Widget>
  );
}

function LostReasons({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const m = moneyFormat(dash.currency);
  const [measure, setMeasure] = useState<"count" | "value">("count");
  const rows = [...dash.lost_reasons]
    .sort((a, b) => (measure === "count" ? b.count - a.count || b.amount - a.amount : b.amount - a.amount || b.count - a.count))
    .map((l) => ({
      key: l.reason,
      label: l.reason === "none" ? "No reason given" : l.reason,
      value: measure === "count" ? l.count : l.amount,
      note: measure === "count" ? m.compact(l.amount) : plural(l.count, "deal"),
      ids: l.deal_ids,
    }));
  return (
    <Widget
      span={span}
      csv={c.csv("Lost reasons", () => [["Reason", "Deals", cur("Value", dash)], ...dash.lost_reasons.map((l): CsvCell[] => [l.reason === "none" ? "No reason given" : l.reason, l.count, l.amount])])}
    >
      <FunnelBars
        title="Lost reasons"
        subtitle={`deals lost ${c.periodText}`}
        labelHead="Reason"
        rows={rows}
        format={measure === "count" ? (v) => formatNumber(v) : m.compact}
        valueLabel={measure === "count" ? "Deals" : "Value"}
        controls={
          <Seg
            value={measure}
            onChange={setMeasure}
            options={[
              { value: "count", label: "Count" },
              { value: "value", label: "Value" },
            ]}
            label="Measure"
          />
        }
        empty={rows.length === 0 ? `No deals were lost ${c.periodText}.` : undefined}
        onPick={(i) =>
          c.drill({
            title: `Lost: ${rows[i].label}`,
            what: `deals lost ${c.periodText}`,
            ids: rows[i].ids,
          })
        }
      />
    </Widget>
  );
}

function SourcesBlock({ c }: { c: BlockCtx }) {
  const { dash } = c;
  const m = moneyFormat(dash.currency);
  const [by, setBy] = useState<"source" | "campaign" | "form">("source");
  const rows = by === "source" ? dash.sources.by_source : by === "campaign" ? dash.sources.by_campaign : dash.sources.by_form;
  const name = (r: (typeof rows)[number]) =>
    r.key === "none" ? (by === "source" ? "No source" : by === "campaign" ? "No campaign" : "No form") : by === "source" ? sourceLabel(r.key) : r.name || r.key;
  const maxOf = (f: (r: (typeof rows)[number]) => number) => Math.max(0, ...rows.map(f));
  const cols: {
    key: string;
    label: string;
    get: (r: (typeof rows)[number]) => number;
    fmt: (v: number) => string;
    slot: Slot;
  }[] = [
    {
      key: "leads",
      label: "Leads",
      get: (r) => r.leads,
      fmt: (v) => formatNumber(v),
      slot: 1,
    },
    {
      key: "deals",
      label: "Deals",
      get: (r) => r.deals,
      fmt: (v) => formatNumber(v),
      slot: 2,
    },
    {
      key: "pipeline",
      label: "Open value",
      get: (r) => r.pipeline,
      fmt: m.compact,
      slot: 3,
    },
    { key: "won", label: "Won", get: (r) => r.won, fmt: m.compact, slot: 4 },
  ];
  return (
    <Widget
      span={12}
      csv={c.csv("Where deals come from", () => [
        ["Grouped by", "Key", "Name", "Leads", "Deals", cur("Open value", dash), cur("Won", dash)],
        ...(
          [
            ["Source", dash.sources.by_source],
            ["UTM campaign", dash.sources.by_campaign],
            ["Form", dash.sources.by_form],
          ] as const
        ).flatMap(([g, rs]) => rs.map((r): CsvCell[] => [g, r.key, g === "Source" ? sourceLabel(r.key) : r.name || r.key, r.leads, r.deals, r.pipeline, r.won])),
      ])}
      title="Where deals come from"
      subtitle={`deals and leads created ${c.periodText}`}
      controls={
        <Seg
          value={by}
          onChange={setBy}
          options={[
            { value: "source", label: "Source" },
            { value: "campaign", label: "Campaign" },
            { value: "form", label: "Form" },
          ]}
          label="Group by"
        />
      }
    >
      {rows.length === 0 ? (
        <p className="crm-widget-empty">No deals or leads were created {c.periodText}.</p>
      ) : (
        <div className="sales-table-wrap">
          <table className="sales-table sales-table-compact crm-num-table">
            <thead>
              <tr>
                <th scope="col">{by === "source" ? "Source" : by === "campaign" ? "UTM campaign" : "Form"}</th>
                {cols.map((col) => (
                  <th key={col.key} scope="col" className="sales-num">
                    {col.label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.key}>
                  <th scope="row">
                    <button
                      type="button"
                      className="ui-link-btn"
                      onClick={() =>
                        c.drill({
                          title: name(r),
                          what: `created ${c.periodText}`,
                          ids: r.deal_ids,
                          filter: by === "source" ? { key: "source", value: r.key, label: name(r) } : undefined,
                        })
                      }
                    >
                      {name(r)}
                    </button>
                  </th>
                  {cols.map((col) => (
                    <td key={col.key} className="sales-num">
                      {col.fmt(col.get(r))}
                      <InlineBar value={col.get(r)} max={maxOf(col.get)} />
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Widget>
  );
}

function HygieneTiles({ c }: { c: BlockCtx }) {
  const h = c.dash.hygiene;
  const m = moneyFormat(c.dash.currency);
  const tiles: {
    key: keyof Dashboard["hygiene"];
    label: string;
    sub: string;
  }[] = [
    { key: "no_next_step", label: "Without a next step", sub: "open deals" },
    {
      key: "past_expected_close",
      label: "Past the expected close",
      sub: "open deals",
    },
    {
      key: "rotting",
      label: "Rotting in a stage",
      sub: "longer than the stage allows",
    },
    { key: "no_amount", label: "Without an amount", sub: "open deals" },
  ];
  const csv = c.csv("Deals that need care", () => [["List", "Deals", cur("Value", c.dash)], ...tiles.map((t): CsvCell[] => [t.label, h[t.key].count, h[t.key].amount])]);
  return (
    <div className="crm-w-12">
      <div className="crm-kpis" role="group" aria-label="Deals that need care">
        {tiles.map((t) => (
          <KpiTile
            key={t.key}
            label={t.label}
            value={formatNumber(h[t.key].count)}
            sub={t.key === "no_amount" ? t.sub : `${t.sub} · ${m.compact(h[t.key].amount)}`}
            onOpen={() =>
              c.drill({
                title: t.label,
                what: "open deals now",
                ids: h[t.key].deal_ids,
              })
            }
          />
        ))}
      </div>
      <div className="crm-widget-foot">
        <CsvButton csv={csv} />
      </div>
    </div>
  );
}

function HygieneLists({ c }: { c: BlockCtx }) {
  const { dash } = c;
  const { navigate } = useSales();
  const m = moneyFormat(dash.currency);
  const lists: {
    key: keyof Dashboard["hygiene"];
    label: string;
    days?: string;
  }[] = [
    { key: "rotting", label: "Rotting in a stage", days: "days in the stage" },
    {
      key: "past_expected_close",
      label: "Past the expected close",
      days: "days past",
    },
    { key: "no_next_step", label: "Without a next step" },
    { key: "no_amount", label: "Without an amount" },
  ];
  return (
    <>
      {lists.map((l) => {
        const hl = dash.hygiene[l.key];
        return (
          <Widget
            key={l.key}
            span={6}
            title={l.label}
            subtitle={plural(hl.count, "deal")}
            csv={c.csv(l.label, () => [
              ["Deal", "Owner", cur("Value", dash), "Expected close", ...(l.days ? [l.days.charAt(0).toUpperCase() + l.days.slice(1)] : [])],
              ...hl.deals.map((d): CsvCell[] => [d.title, d.owner, d.amount, d.expected_close, ...(l.days ? [d.days ?? 0] : [])]),
            ])}
          >
            {hl.deals.length === 0 ? (
              <p className="crm-widget-empty">Every open deal is fine here.</p>
            ) : (
              <ul className="crm-deal-list">
                {hl.deals.slice(0, 8).map((d) => (
                  <li key={d.id}>
                    <a
                      href={crmHref("deals", d.id)}
                      onClick={(e) => {
                        if (e.button === 0 && !e.metaKey && !e.ctrlKey) {
                          e.preventDefault();
                          navigate(crmHref("deals", d.id));
                        }
                      }}
                    >
                      {d.title}
                    </a>
                    <span className="ui-faint ui-tnum">{[d.amount ? m.compact(d.amount) : null, d.days && l.days ? `${d.days} ${l.days}` : null].filter(Boolean).join(" · ")}</span>
                  </li>
                ))}
                {hl.deals.length > 8 && (
                  <li>
                    <button
                      type="button"
                      className="ui-link-btn"
                      onClick={() =>
                        c.drill({
                          title: l.label,
                          what: "open deals now",
                          ids: hl.deal_ids,
                        })
                      }
                    >
                      All {hl.count}
                    </button>
                  </li>
                )}
              </ul>
            )}
          </Widget>
        );
      })}
    </>
  );
}

const KIND_KEYS = [
  { key: "tasks", label: "Tasks", className: "crm-c1" },
  { key: "calls", label: "Calls", className: "crm-c2" },
  { key: "meetings", label: "Meetings", className: "crm-c3" },
  { key: "other", label: "Other", className: "crm-c4" },
];

function ActivityBlock({ c }: { c: BlockCtx }) {
  const { dash } = c;
  const { navigate } = useSales();
  const weeks = [...new Set(dash.activity.weeks.map((w) => w.week_start))].sort();
  const owners = [...new Set(dash.activity.weeks.map((w) => w.owner))].sort();
  const cats = weeks.map(weekLabel);
  const rowsOf = (ws: string) => dash.activity.weeks.filter((w) => w.week_start === ws);
  const drillWeek = (i: number, owner?: string) => {
    const rs = rowsOf(weeks[i]).filter((w) => !owner || w.owner === owner);
    const acts = sum(rs.map((w) => w.activity_ids.length));
    const ids = [...new Set(rs.flatMap((w) => w.deal_ids))];
    c.drill({
      title: `Activity in the week of ${cats[i]}`,
      what: owner ? `done by ${userName(owner)}` : "done by everyone",
      ids,
      note: `${plural(acts, "task")} done, ${plural(ids.length, "deal")} among them.`,
      filter: owner ? { key: "owner", value: owner, label: owner } : undefined,
    });
  };
  const top = owners.slice(0, 3);
  const grouped: Series[] = [
    ...top.map((o, i) => ({
      key: o,
      label: o,
      slot: (i + 1) as Slot,
      values: weeks.map((ws) =>
        sum(
          rowsOf(ws)
            .filter((w) => w.owner === o)
            .map((w) => w.tasks + w.calls + w.meetings + w.other),
        ),
      ),
    })),
    ...(owners.length > 3
      ? [
          {
            key: "rest",
            label: "Others",
            slot: 4 as Slot,
            values: weeks.map((ws) =>
              sum(
                rowsOf(ws)
                  .filter((w) => !top.includes(w.owner))
                  .map((w) => w.tasks + w.calls + w.meetings + w.other),
              ),
            ),
          },
        ]
      : []),
  ];
  const empty = weeks.length === 0 ? `Nothing was done ${c.periodText}.` : undefined;
  const weekRows = (): CsvCell[][] => [
    ["Week", "Week starts on", "Owner", "Tasks", "Calls", "Meetings", "Other"],
    ...dash.activity.weeks.map((w): CsvCell[] => [w.week, w.week_start, w.owner, w.tasks, w.calls, w.meetings, w.other]),
  ];
  return (
    <>
      <Widget span={12} csv={c.csv("Activities done per week", weekRows)}>
        {owners.length > 1 ? (
          <ColumnChart
            title="Tasks done per week by owner"
            categories={cats}
            series={grouped}
            format={(v) => String(Math.round(v))}
            exact={(v) => plural(v, "task")}
            counts
            empty={empty}
            onPick={(i) => drillWeek(i)}
          />
        ) : (
          <StackedColumnChart
            title="Tasks done per week"
            subtitle={owners[0] ? `by ${owners[0]}` : undefined}
            categories={cats}
            keys={KIND_KEYS}
            values={weeks.map((ws) => {
              const rs = rowsOf(ws);
              return [sum(rs.map((w) => w.tasks)), sum(rs.map((w) => w.calls)), sum(rs.map((w) => w.meetings)), sum(rs.map((w) => w.other))];
            })}
            empty={empty}
            onPick={(i) => drillWeek(i, owners[0])}
          />
        )}
      </Widget>
      {owners.length > 1 && (
        <Widget span={12} csv={c.csv("Activities done per week by type", weekRows)}>
          <StackedColumnChart
            title="Tasks done per week by type"
            categories={cats}
            keys={KIND_KEYS}
            values={weeks.map((ws) => {
              const rs = rowsOf(ws);
              return [sum(rs.map((w) => w.tasks)), sum(rs.map((w) => w.calls)), sum(rs.map((w) => w.meetings)), sum(rs.map((w) => w.other))];
            })}
            onPick={(i) => drillWeek(i)}
          />
        </Widget>
      )}
      <Widget
        span={12}
        title="Overdue tasks"
        subtitle={`${dash.activity.overdue.length} now`}
        csv={c.csv("Overdue tasks", () => [
          ["Task", "Kind", "Owner", "Due", "Days overdue"],
          ...dash.activity.overdue.map((o): CsvCell[] => [o.subject, o.kind, o.owner, o.due, o.days_overdue]),
        ])}
      >
        {dash.activity.overdue.length === 0 ? (
          <p className="crm-widget-empty">No task is overdue.</p>
        ) : (
          <ul className="crm-deal-list">
            {dash.activity.overdue.slice(0, 12).map((o) => (
              <li key={o.activity_id}>
                <a
                  href={crmHref("tasks")}
                  onClick={(e) => {
                    if (e.button === 0 && !e.metaKey && !e.ctrlKey) {
                      e.preventDefault();
                      navigate(`${crmHref("tasks")}?task=${encodeURIComponent(`t:${o.activity_id}`)}${o.owner ? "&owner=all" : ""}`);
                    }
                  }}
                >
                  {o.subject}
                </a>
                <span className="ui-danger-text ui-tnum">{plural(o.days_overdue, "day")} overdue</span>
                {o.owner && <span className="ui-faint">{userName(o.owner)}</span>}
              </li>
            ))}
          </ul>
        )}
      </Widget>
    </>
  );
}

function FormsBlock({ c }: { c: BlockCtx }) {
  const { dash } = c;
  const forms = [...dash.forms].sort((a, b) => b.submissions - a.submissions || a.title.localeCompare(b.title));
  const total = sum(forms.map((f) => f.submissions));
  const weeks = [...new Set(forms.flatMap((f) => f.weeks.map((w) => w.week_start)))].sort();
  const active = forms.filter((f) => f.submissions > 0 || f.spam > 0);
  const quiet = forms.filter((f) => f.submissions === 0 && f.spam === 0);
  return (
    <Widget
      span={12}
      title="Form submissions per week"
      subtitle={`${plural(total, "submission")} ${c.periodText}, spam left out`}
      csv={c.csv("Form submissions per week", () => [
        ["Form", "Week", "Week starts on", "Submissions", "Became a deal or lead", "Spam"],
        ...forms.flatMap((f): CsvCell[][] => [
          ...f.weeks.map((w): CsvCell[] => [f.title, w.week, w.week_start, w.submissions, w.with_deal, null]),
          [f.title, "Total", null, f.submissions, f.with_deal, f.spam],
        ]),
      ])}
    >
      {forms.length === 0 ? (
        <p className="crm-widget-empty">There are no forms yet.</p>
      ) : (
        <>
          {active.length === 0 && <p className="crm-widget-empty">No form was submitted {c.periodText}.</p>}
          <ul className="crm-multiples">
            {active.map((f) => {
              const series = weeks.map((ws) => f.weeks.find((w) => w.week_start === ws)?.submissions ?? 0);
              const rate = f.submissions ? Math.round((f.with_deal / f.submissions) * 100) : null;
              return (
                <li key={f.form_id}>
                  <button
                    type="button"
                    className="crm-multiple"
                    onClick={() =>
                      c.drill({
                        title: f.title,
                        what: `deals and leads from its submissions ${c.periodText}`,
                        ids: f.deal_ids,
                        note: `${plural(f.submissions, "submission")}, ${f.with_deal} became a deal or lead${f.spam ? `, ${f.spam} spam` : ""}.`,
                      })
                    }
                    aria-label={`${f.title}: ${plural(f.submissions, "submission")}, ${f.with_deal} became deals. Show the deals`}
                  >
                    <span className="crm-multiple-title ui-ellipsis">{f.title}</span>
                    <span className="crm-multiple-num ui-tnum">{f.submissions}</span>
                    <span className="crm-multiple-spark">{series.length > 1 && sum(series) > 0 ? <Sparkline values={series} width={120} /> : <span className="ui-faint">No submissions</span>}</span>
                    <span className="ui-faint ui-tnum">{rate === null ? "—" : `${rate}% became deals`}</span>
                  </button>
                </li>
              );
            })}
          </ul>
          {quiet.length > 0 && (
            <p className="crm-quiet ui-faint">
              Without submissions {c.periodText}: {quiet.map((f) => f.title).join(", ")}.
            </p>
          )}
        </>
      )}
    </Widget>
  );
}

function OutreachBlock({ c }: { c: BlockCtx }) {
  const { dash } = c;
  const m = moneyFormat(dash.currency);
  const rows = dash.outreach.filter((o) => o.companies > 0 || o.open_deals > 0 || o.won_deals > 0);
  const maxCo = Math.max(0, ...rows.map((r) => r.companies));
  const maxPipe = Math.max(0, ...rows.map((r) => r.pipeline));
  const maxWon = Math.max(0, ...rows.map((r) => r.won));
  const outreachRows = (): CsvCell[][] => [
    ["Segment", "Companies", "With a deal", "Open deals", cur("Open value", dash), "Won deals", cur("Won value", dash)],
    ...rows.map((r): CsvCell[] => [SEGMENT_LABEL[r.segment] ?? r.segment, r.companies, r.companies_with_deal, r.open_deals, r.pipeline, r.won_deals, r.won]),
  ];
  return (
    <>
      <Widget
        span={12}
        title="Outreach to revenue by segment"
        subtitle={`companies tracked, with a deal, the open pipeline now and the value won ${c.periodText}`}
        csv={c.csv("Outreach to revenue by segment", outreachRows)}
      >
        {rows.length === 0 ? (
          <p className="crm-widget-empty">No companies are tracked yet.</p>
        ) : (
          <div className="sales-table-wrap">
            <table className="sales-table sales-table-compact crm-num-table">
              <thead>
                <tr>
                  <th scope="col">Segment</th>
                  <th scope="col" className="sales-num">
                    Companies
                  </th>
                  <th scope="col" className="sales-num">
                    With a deal
                  </th>
                  <th scope="col" className="sales-num">
                    Open deals
                  </th>
                  <th scope="col" className="sales-num">
                    Open value
                  </th>
                  <th scope="col" className="sales-num">
                    Won deals
                  </th>
                  <th scope="col" className="sales-num">
                    Won value
                  </th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => {
                  const label = SEGMENT_LABEL[r.segment] ?? r.segment;
                  const share = r.companies ? Math.round((r.companies_with_deal / r.companies) * 100) : 0;
                  return (
                    <tr key={r.segment}>
                      <th scope="row">
                        <button
                          type="button"
                          className="ui-link-btn"
                          onClick={() =>
                            c.drill({
                              title: label,
                              what: "deals of the segment's companies",
                              ids: r.deal_ids,
                              note: `${plural(r.companies, "company", "companies")} tracked, ${r.companies_with_deal} with a deal.`,
                              filter: {
                                key: "segment",
                                value: r.segment,
                                label,
                              },
                            })
                          }
                        >
                          {label}
                        </button>
                      </th>
                      <td className="sales-num">
                        {formatNumber(r.companies)}
                        <InlineBar value={r.companies} max={maxCo} />
                      </td>
                      <td className="sales-num">
                        {formatNumber(r.companies_with_deal)} <span className="ui-faint">({share}%)</span>
                      </td>
                      <td className="sales-num">{r.open_deals}</td>
                      <td className="sales-num">
                        {m.compact(r.pipeline)}
                        <InlineBar value={r.pipeline} max={maxPipe} />
                      </td>
                      <td className="sales-num">{r.won_deals}</td>
                      <td className="sales-num">
                        {m.compact(r.won)}
                        <InlineBar value={r.won} max={maxWon} />
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Widget>
      <Widget span={12} csv={c.csv("From companies to deals", outreachRows)}>
        <FunnelBars
          title="From companies to deals"
          subtitle="per segment: companies tracked, the share with a deal as the inner bar"
          labelHead="Segment"
          rows={rows.map((r) => ({
            key: r.segment,
            label: SEGMENT_LABEL[r.segment] ?? r.segment,
            value: r.companies,
            inner: r.companies_with_deal,
            note: `${r.companies_with_deal} with a deal · ${r.open_deals} open`,
          }))}
          format={(v) => formatNumber(v)}
          valueLabel="Companies"
          innerLabel="With a deal"
          empty={rows.length === 0 ? "No companies are tracked yet." : undefined}
          onPick={(i) => {
            const r = rows[i];
            const label = SEGMENT_LABEL[r.segment] ?? r.segment;
            c.drill({
              title: label,
              what: "deals of the segment's companies",
              ids: r.deal_ids,
              filter: { key: "segment", value: r.segment, label },
            });
          }}
        />
      </Widget>
    </>
  );
}

// ---------------------------------------------------------------------------

function Widget({
  span,
  title,
  subtitle,
  controls,
  csv,
  children,
}: {
  span: 3 | 4 | 6 | 12;
  title?: string;
  subtitle?: ReactNode;
  controls?: ReactNode;
  csv?: CsvExport;
  children: ReactNode;
}) {
  return (
    <section className={`crm-widget crm-w-${span}`} aria-label={title}>
      {title && (
        <header className="sales-chart-head">
          <span className="sales-chart-title">{title}</span>
          {subtitle && <span className="sales-muted">{subtitle}</span>}
          {controls}
        </header>
      )}
      {children}
      {csv && (
        <div className="crm-widget-foot">
          <CsvButton csv={csv} />
        </div>
      )}
    </section>
  );
}

/** CsvExport: one block's rows for the CSV file, built when asked;
 *  entity is what the audit log calls it ("dashboard" for a block). */
interface CsvExport {
  title: string;
  name: string;
  rows: () => CsvCell[][];
  entity?: ExportEntity;
}

/** CsvButton: exporting needs edit access and is recorded on the server
 *  (exportCsv), so a read-only visitor is not offered it. */
function CsvButton({ csv }: { csv: CsvExport }) {
  const { canWrite } = useSales();
  const toast = useToast();
  if (!canWrite) {
    return null;
  }
  const run = async () => {
    try {
      await exportCsv({ entity: csv.entity ?? "dashboard", name: csv.name, rows: csv.rows(), view: csv.title });
    } catch (e) {
      toast.toast({ tone: "error", text: `“${csv.title}” was not exported. ${errorText(e)}` });
    }
  };
  return (
    <button type="button" className="ui-link-btn crm-csv" aria-label={`Download CSV: ${csv.title}`} onClick={() => void run()}>
      Download CSV
    </button>
  );
}

/** FxNotes: the currencies without a rate, whose deals count at par, and
 *  the rates the amounts were converted at with the days they were set. */
function FxNotes({ dash, onDrill }: { dash: Dashboard; onDrill: (d: Drill) => void }) {
  const { navigate } = useSales();
  const settings = routeHref({ view: "settings", query: {} });
  const rates = ratesText(dash.rates ?? [], dash.currency);
  const missing = dash.fx_missing ?? [];
  if (!rates && missing.length === 0) {
    return null;
  }
  return (
    <div className="crm-w-12 crm-fx-notes" data-fb="crm.dashboards.fx">
      {missing.map((m) => (
        <p key={m.currency} className="ui-warning-text">
          {fxMissingText(m, dash.currency)}{" "}
          <button
            type="button"
            className="ui-link-btn"
            onClick={() =>
              onDrill({
                title: `Deals in ${m.currency} without a rate`,
                what: `counted at par with ${dash.currency}`,
                ids: m.deal_ids,
              })
            }
          >
            Show {m.deals === 1 ? "the deal" : "the deals"}
          </button>
          {" · "}
          <a
            href={settings}
            onClick={(e) => {
              if (e.button === 0 && !e.metaKey && !e.ctrlKey) {
                e.preventDefault();
                navigate(settings);
              }
            }}
          >
            Set the rate in Settings
          </a>
        </p>
      ))}
      {rates && <p className="ui-faint">{rates}</p>}
    </div>
  );
}

function Seg<T extends string>({ value, onChange, options, label }: { value: T; onChange: (v: T) => void; options: { value: T; label: string }[]; label: string }) {
  return (
    <span className="ui-seg crm-seg crm-seg-small" role="group" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" className={o.value === value ? "ui-seg-on" : ""} aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </span>
  );
}

// ---------------------------------------------------------------------------
// The deals behind a number.

type Breakout = "none" | "owner" | "pipeline" | "stage" | "source" | "deal_type" | "status";

const BREAKOUT_LABEL: Record<Breakout, string> = {
  none: "No grouping",
  owner: "Owner",
  pipeline: "Pipeline",
  stage: "Stage",
  source: "Source",
  deal_type: "Deal type",
  status: "Status",
};

function breakoutKey(d: DealView, b: Breakout): string {
  switch (b) {
    case "owner":
      return d.owner || "No owner";
    case "pipeline":
      return d.pipeline_name || "No pipeline";
    case "stage":
      return [d.pipeline_name, d.stage_name].filter(Boolean).join(" · ") || "No stage";
    case "source":
      return d.source ? sourceLabel(d.source) : "No source";
    case "deal_type":
      return d.deal_type ? d.deal_type.replace(/_/g, " ") : "No deal type";
    case "status":
      return d.status;
    default:
      return "";
  }
}

export function DrillPanel({
  drill,
  today,
  range,
  filters,
  onClose,
  onFilter,
  openDeal,
  currency,
}: {
  drill: Drill;
  today: string;
  range: Range;
  filters: Filters;
  onClose: () => void;
  onFilter: (k: FilterKey, values: string[]) => void;
  openDeal: (id: string) => void;
  currency: string;
}) {
  const [deals, setDeals] = useState<DealView[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [n, setN] = useState(0);
  const [by, setBy] = useState<Breakout>("none");
  const m = moneyFormat(currency);
  useEffect(() => {
    let live = true;
    setDeals(null);
    setErr(null);
    if (drill.ids.length === 0) {
      setDeals([]);
      return;
    }
    Promise.all(chunks(drill.ids, 120).map((ids) => crmApi.deals({ ids })))
      .then((parts) => {
        if (live) {
          const order = new Map(drill.ids.map((id, i) => [id, i]));
          setDeals(parts.flat().sort((a, b) => (order.get(a.id) ?? 0) - (order.get(b.id) ?? 0)));
        }
      })
      .catch((e) => live && setErr(errText(e)));
    return () => {
      live = false;
    };
  }, [drill, n]);

  const total = deals ? sum(deals.map((d) => d.amount_report || 0)) : 0;
  const groups = useMemo(() => {
    if (!deals) {
      return [];
    }
    if (by === "none") {
      return [{ key: "", deals }];
    }
    const g = new Map<string, DealView[]>();
    for (const d of deals) {
      const k = breakoutKey(d, by);
      g.set(k, [...(g.get(k) ?? []), d]);
    }
    return [...g.entries()].map(([key, ds]) => ({ key, deals: ds })).sort((a, b) => b.deals.length - a.deals.length);
  }, [deals, by]);

  const chips = [
    `${formatDate(range.from, today)} – ${formatDate(range.to, today)}`,
    ...(Object.keys(FILTER_LABEL) as FilterKey[])
      .filter((k) => filters[k].length > 0)
      .map((k) => `${FILTER_LABEL[k]}: ${filters[k].map((v) => (k === "source" ? sourceLabel(v) : k === "segment" ? (SEGMENT_LABEL[v] ?? v) : v)).join(", ")}`),
  ];
  const already = drill.filter ? filters[drill.filter.key].length === 1 && filters[drill.filter.key][0] === drill.filter.value : false;

  return (
    <PeekPanel
      title={drill.title}
      label={`Deals: ${drill.title}`}
      subtitle={
        <span className="crm-drill-sub">
          {drill.what && <span>{drill.what}</span>}
          <span className="ui-chips">
            {chips.map((c) => (
              <Chip key={c}>{c}</Chip>
            ))}
          </span>
        </span>
      }
      onClose={onClose}
    >
      <div className="crm-drill">
        <div className="crm-toolbar">
          <span className="ui-tnum">{deals ? `${plural(deals.length, "deal")} · ${m.exact(total)}` : plural(drill.ids.length, "deal")}</span>
          <span className="ui-toolbar-gap" />
          <Select
            label="Break out by"
            value={by}
            onChange={(v) => setBy((v as Breakout) || "none")}
            options={(Object.keys(BREAKOUT_LABEL) as Breakout[]).map((b) => ({
              value: b,
              label: b === "none" ? "No grouping" : `By ${BREAKOUT_LABEL[b].toLowerCase()}`,
            }))}
          />
          {deals && deals.length > 0 && (
            <CsvButton
              csv={{
                title: drill.title,
                entity: "deals",
                name: csvName(drill.title, range.from, range.to),
                rows: () => [
                  ["Deal", "Owner", "Status", "Pipeline", "Stage", "Amount", "Currency", `Value (${currency})`, "Rate", "Rate set on", "Rate fixed at the close", "Expected close", "Lost reason", "Deal id"],
                  ...deals.map((d): CsvCell[] => [
                    d.title,
                    d.owner,
                    d.status,
                    d.pipeline_name,
                    d.stage_name,
                    d.amount ?? 0,
                    d.currency || currency,
                    d.amount_report,
                    d.fx?.missing ? "no rate" : d.fx?.rate,
                    d.fx?.set_on,
                    d.fx?.fixed ? "yes" : "no",
                    d.expected_close,
                    d.lost_reason,
                    d.id,
                  ]),
                ],
              }}
            />
          )}
          {drill.filter && !already && (
            <button
              type="button"
              className="ui-btn"
              onClick={() => {
                onFilter(drill.filter!.key, [drill.filter!.value]);
                onClose();
              }}
            >
              <Icon name="filter" size={14} />
              Filter the dashboard to {drill.filter.label}
            </button>
          )}
        </div>
        {drill.note && <p className="ui-faint">{drill.note}</p>}
        {err ? (
          <ErrorState text={`The deals could not be loaded. ${err}`} onRetry={() => setN((x) => x + 1)} />
        ) : !deals ? (
          <Skeleton shape="row" count={6} columns={3} />
        ) : deals.length === 0 ? (
          <EmptyState icon="deal" text="No deals stand behind this number." />
        ) : (
          groups.map((g) => (
            <section key={g.key || "all"} className="crm-drill-group" aria-label={g.key || "Deals"}>
              {g.key && (
                <h3 className="crm-drill-head">
                  <span>{g.key}</span>
                  <span className="ui-faint ui-tnum">
                    {g.deals.length} · {m.compact(sum(g.deals.map((d) => d.amount_report || 0)))}
                  </span>
                </h3>
              )}
              <table className="sales-table sales-table-compact crm-drill-table">
                <thead className="ui-visually-hidden">
                  <tr>
                    <th scope="col">Deal</th>
                    <th scope="col">Stage</th>
                    <th scope="col">Value</th>
                  </tr>
                </thead>
                <tbody>
                  {g.deals.map((d) => (
                    <tr key={d.id}>
                      <th scope="row">
                        <a
                          href={crmHref("deals", d.id)}
                          onClick={(e) => {
                            if (e.button === 0 && !e.metaKey && !e.ctrlKey) {
                              e.preventDefault();
                              openDeal(d.id);
                            }
                          }}
                        >
                          {d.title}
                        </a>
                        <div className="ui-faint crm-drill-meta">
                          {[d.owner, d.status !== "open" ? d.status : null, d.lost_reason, d.expected_close ? `closes ${formatDate(d.expected_close, today)}` : null].filter(Boolean).join(" · ")}
                        </div>
                      </th>
                      <td className="ui-faint">{[d.pipeline_name, d.stage_name].filter(Boolean).join(" · ") || "Lead"}</td>
                      <td className="sales-num">{d.amount_report ? m.compact(d.amount_report) : "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </section>
          ))
        )}
      </div>
    </PeekPanel>
  );
}
