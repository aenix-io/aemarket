// The Strategy dashboard, top to bottom: what is behind; the blocks of goals
// in the plan's order (money first), each goal's card with what serves it
// nested under it in the goal's colour (the bridge as a waterfall, the
// directions with their metrics, milestones and readiness, the goal's own
// matrix, the funnel by direction and by deal size, and marketing for the
// goal it feeds); resources after the block they are the means for; and the
// lead map at the bottom. Every number counted from the CRM opens its deals
// in the side panel the CRM's dashboards use.

import { useMemo, useState, type CSSProperties, type ReactNode } from "react";

import { Sparkline } from "../charts";
import { useSales } from "../context";
import { DrillPanel, type Drill } from "../crm/Dashboards";
import { crmHref } from "../routes";
import { Badge, ErrorState, Icon, Skeleton } from "../ui";
import { formatDay, formatMonth, formatPercent } from "../ui/format";
import { HelpTip } from "../HelpTip";
import { useLoad } from "../crm/useLoad";
import { moneyFormat } from "../crm/dashboard";
import { strategyApi, type BehindItem, type DirectionView, type FunnelRow, type GoalGroup, type GoalView, type MatrixView, type MetricView, type MilestoneView, type StrategyDashboard } from "./api";
import LeadMapBlock from "./LeadMap";
import { dueText, factWhen, formatValue, MILESTONE_LABEL, MILESTONE_TONE, skippedText, sparkValues, STATUS_LABEL, STATUS_TONE, STEP_LABEL, waterfall } from "./logic";
import type { TabProps } from "./Strategy";

export default function DashboardTab({ year, route, planError }: TabProps) {
  const at = route.query.at;
  const dash = useLoad(() => strategyApi.dashboard(year, at), [year, at]);
  if (dash.error && !dash.data) {
    return <ErrorState text={`The dashboard could not be loaded. ${dash.error.detail}`} code={dash.error.code} details={dash.error.debug || dash.error.raw || planError} onRetry={() => void dash.reload()} />;
  }
  if (!dash.data) {
    return <Skeleton shape="card" count={6} />;
  }
  return <StrategyDashboardView dash={dash.data} leadMap={dash.data.lead_map ? <LeadMapBlock year={year} currency={dash.data.currency} today={dash.data.at} /> : undefined} />;
}

/** StrategyDashboardView draws a dashboard; it holds only the side panel.
 *  The goals stand in their blocks (money, then the rest) in the plan's
 *  order, each with what serves it nested under its card; resources follow
 *  the block they are the means for; leadMap, when given, closes the page. */
export function StrategyDashboardView({ dash, leadMap }: { dash: StrategyDashboard; leadMap?: ReactNode }) {
  const { navigate } = useSales();
  const [drill, setDrill] = useState<Drill | null>(null);
  const fmtDay = (d: string) => formatDay(d, undefined, { year: true });
  const ctx: Ctx = { dash, drill: setDrill, fmtDay };
  const blocks = goalBlocks(dash);
  const resourcesAfter = dash.resources?.group && blocks.some((b) => b.group?.id === dash.resources?.group) ? dash.resources.group : undefined;
  return (
    <div className="st-dash">
      <BehindBlock dash={dash} />
      {dash.notes.length > 0 && (
        <section className="st-notes" aria-label="What the data lacks">
          <Icon name="info" size={14} />
          <ul>
            {dash.notes.map((n) => (
              <li key={n}>{n}</li>
            ))}
          </ul>
        </section>
      )}
      {blocks.map((b) => (
        <div key={b.group?.id ?? "rest"} className="st-tier">
          <GoalBlock group={b.group} goals={b.goals} c={ctx} />
          {dash.resources && resourcesAfter && b.group?.id === resourcesAfter && <ResourcesBlock c={ctx} />}
        </div>
      ))}
      {dash.resources && !resourcesAfter && <ResourcesBlock c={ctx} />}
      {leadMap}
      {drill && (
        <DrillPanel
          drill={drill}
          today={dash.at}
          range={{ from: dash.starts, to: dash.at < dash.ends ? dash.at : dash.ends }}
          filters={{ pipeline: [], owner: [], segment: [], source: [] }}
          onClose={() => setDrill(null)}
          onFilter={() => undefined}
          openDeal={(id) => navigate(crmHref("deals", id))}
          currency={dash.currency}
        />
      )}
    </div>
  );
}

/** goalBlocks: the goals by their block in the plan's order, then the
 *  goals of no block. */
export function goalBlocks(dash: StrategyDashboard): { group?: GoalGroup; goals: GoalView[] }[] {
  const groups = dash.goal_groups ?? [];
  const out: { group?: GoalGroup; goals: GoalView[] }[] = groups.map((g) => ({ group: g, goals: dash.goals.filter((x) => x.group === g.id) }));
  const rest = dash.goals.filter((x) => !x.group || !groups.some((g) => g.id === x.group));
  if (rest.length > 0) {
    out.push({ goals: rest });
  }
  return out.filter((b) => b.goals.length > 0);
}

/** goalTone: a goal's colour, by its place in the plan. */
function goalTone(dash: StrategyDashboard, id: string): string {
  const i = Math.max(0, dash.goals.findIndex((g) => g.id === id));
  return `var(--chart-${(i % 4) + 1})`;
}

function GoalBlock({ group, goals, c }: { group?: GoalGroup; goals: GoalView[]; c: Ctx }) {
  return (
    <section className="st-group" aria-label={group?.title ?? "Other goals"} id={group ? `st-group-${group.id}` : undefined}>
      {(group || c.dash.goal_groups.length > 0) && (
        <header className="st-group-head">
          <h2 className="st-h2">{group?.title ?? "Other goals"}</h2>
          <HelpTip id="strategy.hierarchy" />
          {group?.note && <p className="sales-muted st-small st-group-note">{group.note}</p>}
        </header>
      )}
      {goals.map((g) => (
        <GoalTree key={g.id} g={g} c={c} />
      ))}
    </section>
  );
}

/** GoalTree: a goal's card and, nested under it with the goal's colour,
 *  what serves it: the bridge, the directions (those with products first,
 *  then the goal's own matrix, then the rest), the funnel and marketing. */
function GoalTree({ g, c }: { g: GoalView; c: Ctx }) {
  const dirs = c.dash.directions.filter((d) => d.goal === g.id);
  const withProducts = dirs.filter((d) => d.readiness);
  const others = dirs.filter((d) => !d.readiness);
  const tone = goalTone(c.dash, g.id);
  const serves = <ServesLine title={g.title} />;
  const funnel = c.dash.funnel_goal === g.id || (!c.dash.funnel_goal && c.dash.goals[0]?.id === g.id);
  const marketing = c.dash.marketing && (c.dash.marketing.goal === g.id || (!c.dash.marketing.goal && c.dash.goals[0]?.id === g.id));
  return (
    <div className="st-goal-tree" style={{ "--st-goal": tone } as CSSProperties}>
      <GoalCard g={g} c={c} />
      <div className="st-goal-under">
        {g.bridge && g.bridge.length > 0 && (
          <Block title={`Bridge: ${g.title}`} help="strategy.bridge" serves={serves}>
            <Waterfall g={g} />
          </Block>
        )}
        {withProducts.map((d) => (
          <DirectionBlock key={d.id} d={d} c={c} serves={serves} />
        ))}
        {g.matrix && (
          <Block title={g.title} sub={g.owner} help="strategy.matrix" serves={serves} id={`st-matrix-${g.id}`}>
            <Matrix m={g.matrix} c={c} />
            {g.metrics && g.metrics.length > 0 && <MetricTable metrics={g.metrics} c={c} />}
          </Block>
        )}
        {others.map((d) => (
          <DirectionBlock key={d.id} d={d} c={c} serves={serves} />
        ))}
        {funnel && <FunnelBlock c={c} serves={serves} />}
        {marketing && <MarketingBlock c={c} serves={<ServesLine title={g.title} verb="Feeds" />} />}
      </div>
    </div>
  );
}

function ServesLine({ title, verb = "Serves" }: { title: string; verb?: string }) {
  return (
    <p className="st-serves">
      <span className="st-serves-dot" aria-hidden="true" />
      {verb}: {title}
    </p>
  );
}

interface Ctx {
  dash: StrategyDashboard;
  drill: (d: Drill) => void;
  fmtDay: (d: string) => string;
}

function Block({ title, sub, help, serves, id, children }: { title: string; sub?: ReactNode; help?: string; serves?: ReactNode; id?: string; children: ReactNode }) {
  return (
    <section className="st-block" aria-label={title} id={id}>
      <header className="st-block-head">
        <h3 className="st-block-title">{title}</h3>
        {help && <HelpTip id={help} />}
        {sub && <span className="sales-muted st-block-sub">{sub}</span>}
      </header>
      {serves}
      {children}
    </section>
  );
}

// ---- what is behind ----

function BehindBlock({ dash }: { dash: StrategyDashboard }) {
  const { metrics, milestones } = dash.behind;
  const before = dash.at < dash.starts;
  return (
    <section className={`st-behind${metrics.length + milestones.length > 0 ? " st-behind-on" : ""}`} aria-label="What is behind">
      <h2 className="st-h2">What is behind</h2>
      {before ? (
        <p className="sales-muted">The plan's year starts on {formatDay(dash.starts, undefined, { year: true })}; until then nothing is due.</p>
      ) : metrics.length + milestones.length === 0 ? (
        <p className="sales-muted">Nothing is behind the plan as of {formatDay(dash.at, undefined, { year: true })}.</p>
      ) : (
        <div className="st-behind-cols">
          {metrics.length > 0 && <BehindList title="Metrics behind the plan" items={metrics} />}
          {milestones.length > 0 && <BehindList title="Milestones past their day" items={milestones} />}
        </div>
      )}
    </section>
  );
}

function BehindList({ title, items }: { title: string; items: BehindItem[] }) {
  return (
    <div>
      <h3 className="st-h4">
        {title} <span className="ui-tnum sales-muted">{items.length}</span>
      </h3>
      <ul className="st-behind-list">
        {items.map((x) => (
          <li key={`${x.section}-${x.id}`}>
            <a href={`#st-${x.section}-${x.of ?? x.id}`} className="ui-link">
              {x.title}
            </a>
            {x.where && x.where !== x.title && <span className="sales-muted"> · {x.where}</span>}
          </li>
        ))}
      </ul>
    </div>
  );
}

// ---- goals ----

function GoalCard({ g, c }: { g: GoalView; c: Ctx }) {
  const m = g.metric;
  const progress = Math.max(0, Math.min(1, m.progress ?? 0));
  const planShare = m.plan_progress !== undefined ? Math.max(0, Math.min(1, m.plan_progress)) : undefined;
  return (
    <section className="st-goal" id={`st-goal-${g.id}`} aria-label={g.title}>
      <header className="st-goal-head">
        <h3 className="st-goal-title">{g.title}</h3>
        <Badge tone={STATUS_TONE[m.status]}>{STATUS_LABEL[m.status]}</Badge>
      </header>
      {g.owner && <p className="sales-muted st-goal-owner">{g.owner}</p>}
      <div className="st-goal-numbers">
        <Num label="Fact" value={formatValue(m.fact, m.unit)} sub={factWhen(m)} big onOpen={openOf(m, c)} />
        <Num label="Plan for today" value={formatValue(m.plan_today, m.unit)} />
        <Num label="Target for the year" value={formatValue(m.target, m.unit)} />
      </div>
      {m.target !== undefined && (
        <div className="st-progress" role="img" aria-label={`${formatPercent(m.progress ?? 0)} of the way to the target`}>
          <span className="st-progress-fill" style={{ width: `${progress * 100}%` }} />
          {planShare !== undefined && <span className="st-progress-plan" style={{ left: `${planShare * 100}%` }} title="The plan for today" />}
        </div>
      )}
      {g.why && <p className="st-goal-why">{g.why}</p>}
      {m.plan_note && <p className="sales-muted st-small">Plan: {m.plan_note}</p>}
      {m.baseline_note && <p className="sales-muted st-small">Baseline: {m.baseline_note}</p>}
      {c.dash.quarters.length > 0 && m.plan && (
        <p className="sales-muted st-small ui-tnum">
          {c.dash.quarters
            .filter((q) => m.plan?.[q.id] !== undefined)
            .map((q) => `${q.id} ${formatValue(m.plan?.[q.id], m.unit)}`)
            .join(" · ")}
        </p>
      )}
    </section>
  );
}

function Num({ label, value, sub, big, onOpen }: { label: string; value: string; sub?: string; big?: boolean; onOpen?: () => void }) {
  const v = <span className={`st-num-value${big ? " st-num-big" : ""} ui-tnum`}>{value}</span>;
  return (
    <span className="st-num">
      <span className="st-num-label">{label}</span>
      {onOpen ? (
        <button type="button" className="ui-link-btn st-num-open" onClick={onOpen} aria-label={`${label}: ${value}. Show the deals`}>
          {v}
        </button>
      ) : (
        v
      )}
      {sub && <span className="st-num-sub sales-muted">{sub}</span>}
    </span>
  );
}

function openOf(m: MetricView, c: Ctx): (() => void) | undefined {
  if (m.source !== "crm") {
    return undefined;
  }
  return () =>
    c.drill({
      title: m.title ?? m.id,
      what: [m.per === "month" ? "This month so far" : `Since ${formatDay(c.dash.starts, undefined, { year: true })}`, skippedText(m.skipped)].filter(Boolean).join(". "),
      ids: m.deal_ids ?? [],
      companyIds: m.company_ids && m.company_ids.length > 0 && (m.deal_ids ?? []).length === 0 ? m.company_ids : undefined,
    });
}

// ---- the bridge ----

function Waterfall({ g }: { g: GoalView }) {
  const unit = g.metric.unit;
  const bars = waterfall(g.bridge ?? [], g.metric.fact);
  const top = Math.max(1, ...bars.map((b) => Math.max(b.from, b.to, b.fact !== undefined && b.kind !== "start" && b.kind !== "end" ? b.from + b.fact : (b.fact ?? 0))));
  const W = 640;
  const H = 220;
  const padL = 8;
  const padB = 44;
  const slot = (W - padL * 2) / bars.length;
  const bw = Math.min(72, slot * 0.6);
  const y = (v: number) => H - padB - (Math.max(0, v) / top) * (H - padB - 16);
  return (
    <figure className="st-waterfall">
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`The bridge of ${g.title}: ${bars.map((b) => `${b.title} ${formatValue(b.value, unit)}`).join(", ")}`}>
        <line x1={padL} x2={W - padL} y1={y(0)} y2={y(0)} className="st-axis" />
        {bars.map((b, i) => {
          const x = padL + slot * i + (slot - bw) / 2;
          const y1 = y(Math.max(b.from, b.to));
          const y2 = y(Math.min(b.from, b.to));
          const fact = b.fact;
          const factTo = fact === undefined ? undefined : b.kind === "start" || b.kind === "end" ? fact : b.from + fact;
          return (
            <g key={b.id}>
              <rect x={x} y={y1} width={bw} height={Math.max(1, y2 - y1)} className={`st-wf st-wf-${b.kind}`} rx={2} />
              {factTo !== undefined && (
                <line x1={x - 4} x2={x + bw + 4} y1={y(factTo)} y2={y(factTo)} className="st-wf-fact" />
              )}
              {i < bars.length - 1 && b.kind !== "end" && <line x1={x + bw} x2={x + slot} y1={y(b.to)} y2={y(b.to)} className="st-wf-link" />}
              <text x={x + bw / 2} y={y1 - 4} textAnchor="middle" className="st-wf-value">
                {b.kind === "gain" ? "+" : ""}
                {formatValue(b.value, unit)}
              </text>
              <text x={x + bw / 2} y={H - padB + 16} textAnchor="middle" className="st-wf-label">
                {short(b.title)}
              </text>
              {fact !== undefined && (
                <text x={x + bw / 2} y={H - padB + 32} textAnchor="middle" className="st-wf-label st-wf-label-fact">
                  fact {formatValue(fact, unit)}
                </text>
              )}
            </g>
          );
        })}
      </svg>
      <figcaption className="sales-muted st-small">The bars are the plan, and the line across a bar marks the fact entered for the latest month. The facts of the steps are entered in Monthly facts.</figcaption>
    </figure>
  );
}

function short(s: string): string {
  return s.length > 22 ? `${s.slice(0, 21)}…` : s;
}

// ---- metrics and milestones ----

function MetricTable({ metrics, c }: { metrics: MetricView[]; c: Ctx }) {
  return (
    <table className="sales-table sales-table-compact st-metrics">
      <thead>
        <tr>
          <th scope="col">Metric</th>
          <th scope="col" className="st-r">
            Fact
          </th>
          <th scope="col" className="st-r">
            Plan for today
          </th>
          <th scope="col" className="st-r">
            Target
          </th>
          <th scope="col">Status</th>
          <th scope="col">By month</th>
        </tr>
      </thead>
      <tbody>
        {metrics.map((m) => (
          <MetricRow key={m.id} m={m} c={c} />
        ))}
      </tbody>
    </table>
  );
}

function MetricRow({ m, c }: { m: MetricView; c: Ctx }) {
  const open = openOf(m, c);
  const fact = formatValue(m.fact, m.unit);
  const spark = sparkValues(m);
  const target = m.target === undefined ? "—" : `${m.limit === "at_most" ? "≤ " : m.limit === "at_least" ? "≥ " : ""}${formatValue(m.target, m.unit)}`;
  return (
    <tr id={`st-metric-${m.id}`}>
      <th scope="row" className="st-metric-name">
        <span>{m.title ?? m.id}</span>
        <span className="st-small sales-muted">
          {m.source === "crm" ? "from the CRM" : m.source === "matrix" ? "from the matrix" : "entered monthly"}
          {m.per === "month" ? " · this month" : ""}
          {m.fact_month ? ` · ${factWhen(m)}` : ""}
        </span>
        {m.skipped && <span className="st-small st-warn">{skippedText(m.skipped)}</span>}
      </th>
      <td className="st-r ui-tnum">
        {open ? (
          <button type="button" className="ui-link-btn" onClick={open} aria-label={`${m.title ?? m.id}: ${fact}. Show the deals`}>
            {fact}
          </button>
        ) : (
          fact
        )}
      </td>
      <td className="st-r ui-tnum">{formatValue(m.plan_today, m.unit)}</td>
      <td className="st-r ui-tnum">{target}</td>
      <td>
        <Badge tone={STATUS_TONE[m.status]}>{STATUS_LABEL[m.status]}</Badge>
      </td>
      <td>{spark.length > 1 ? <Sparkline values={spark} label={`${m.title ?? m.id} by month`} /> : <span className="sales-muted">—</span>}</td>
    </tr>
  );
}

function Milestones({ items, c }: { items: MilestoneView[]; c: Ctx }) {
  return (
    <ul className="st-milestones">
      {items.map((m) => (
        <li key={m.id} id={`st-milestone-${m.id}`} className={`st-ms st-ms-${m.state}`}>
          <Icon name={m.state === "done" ? "check" : m.state === "overdue" ? "alert" : "flag"} size={14} />
          <span className="st-ms-title">{m.title}</span>
          <span className="sales-muted st-small">due {dueText(m.by, c.fmtDay)}</span>
          <Badge tone={MILESTONE_TONE[m.state]}>{MILESTONE_LABEL[m.state]}</Badge>
          {m.fact?.date && <span className="st-small sales-muted">met {c.fmtDay(m.fact.date)}</span>}
          {m.fact?.evidence && (
            <a href={m.fact.evidence} target="_blank" rel="noopener noreferrer" className="ui-link st-small">
              evidence
            </a>
          )}
          {m.fact?.note && <span className="st-small sales-muted">{m.fact.note}</span>}
        </li>
      ))}
    </ul>
  );
}

function DirectionBlock({ d, c, serves }: { d: DirectionView; c: Ctx; serves?: ReactNode }) {
  return (
    <section className="st-block" id={`st-direction-${d.id}`} aria-label={d.title}>
      <header className="st-block-head">
        <h3 className="st-block-title">{d.title}</h3>
        {d.owner && <span className="sales-muted st-block-sub">{d.owner}</span>}
      </header>
      {serves}
      {d.note && <p className="st-dir-note">{d.note}</p>}
      {d.candidates && d.candidates.length > 0 && <p className="st-small sales-muted">Accounts: {d.candidates.join(", ")}</p>}
      {d.readiness && <Readiness r={d.readiness} c={c} />}
      {d.metrics.length > 0 && <MetricTable metrics={d.metrics} c={c} />}
      {d.milestones.length > 0 && <Milestones items={d.milestones} c={c} />}
    </section>
  );
}

// ---- the matrices ----

function Cell({ m, c }: { m: MilestoneView; c: Ctx }) {
  const label = `${m.title}: ${MILESTONE_LABEL[m.state].toLowerCase()}${m.fact?.date ? `, met ${c.fmtDay(m.fact.date)}` : ""}`;
  return (
    <td className={`st-cell st-cell-${m.state}`} title={[label, m.fact?.note].filter(Boolean).join(". ")}>
      <Icon name={m.state === "done" ? "check" : m.state === "overdue" ? "alert" : "dot"} size={14} />
      <span className="ui-visually-hidden">{label}</span>
      {m.fact?.evidence && (
        <a href={m.fact.evidence} target="_blank" rel="noopener noreferrer" className="st-cell-link" aria-label={`Evidence: ${m.title}`}>
          <Icon name="link" size={12} />
        </a>
      )}
    </td>
  );
}

function Readiness({ r, c }: { r: NonNullable<DirectionView["readiness"]>; c: Ctx }) {
  const kinds = Object.keys(r.criteria).filter((k) => r.products.some((p) => p.kind === k));
  return (
    <div className="st-readiness">
      <h5 className="st-h4">
        Readiness of the products <HelpTip id="strategy.readiness" />
      </h5>
      {kinds.map((kind) => {
        const crit = r.criteria[kind] ?? [];
        const products = r.products.filter((p) => p.kind === kind);
        return (
          <div className="st-matrix-wrap" key={kind}>
            <table className="sales-table sales-table-compact st-matrix">
              <caption className="st-small sales-muted">{kind === "sale" ? "Ready for sale" : kind === "mvp" ? "Ready as an MVP" : kind}</caption>
              <thead>
                <tr>
                  <th scope="col">Product</th>
                  <th scope="col">Due</th>
                  {crit.map((x) => (
                    <th scope="col" key={x} className="st-crit">
                      {x}
                    </th>
                  ))}
                  <th scope="col">State</th>
                </tr>
              </thead>
              <tbody>
                {products.map((p) => (
                  <tr key={p.id} id={`st-product-${p.id}`}>
                    <th scope="row">{p.title}</th>
                    <td className="ui-tnum">{dueText(p.by, c.fmtDay)}</td>
                    {p.criteria.map((m) => (
                      <Cell key={m.id} m={m} c={c} />
                    ))}
                    <td>
                      <Badge tone={p.ready ? "success" : p.overdue ? "danger" : "neutral"}>{p.ready ? "Ready" : p.overdue ? "Overdue" : `${p.done} of ${p.criteria.length}`}</Badge>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        );
      })}
    </div>
  );
}

function Matrix({ m, c }: { m: MatrixView; c: Ctx }) {
  return (
    <div className="st-matrix-wrap">
      <table className="sales-table sales-table-compact st-matrix">
        <thead>
          <tr>
            <th scope="col">Product</th>
            <th scope="col">Due</th>
            {m.criteria.map((x) => (
              <th scope="col" key={x.id} className="st-crit">
                {x.title}
              </th>
            ))}
            <th scope="col">State</th>
          </tr>
        </thead>
        <tbody>
          {m.products.map((p) => (
            <tr key={p.id} id={`st-matrix-${p.id}`}>
              <th scope="row">{p.title}</th>
              <td className="ui-tnum">{dueText(p.by, c.fmtDay)}</td>
              {p.cells.map((cell) =>
                cell.optional || !cell.milestone ? (
                  <td key={cell.criterion} className="st-cell st-cell-na" title="Does not apply to this product">
                    <span aria-hidden="true">n/a</span>
                    <span className="ui-visually-hidden">does not apply</span>
                  </td>
                ) : (
                  <Cell key={cell.criterion} m={cell.milestone} c={c} />
                ),
              )}
              <td>
                <Badge tone={p.ready ? "success" : p.overdue ? "danger" : "neutral"}>{p.ready ? "Ready" : p.overdue ? "Overdue" : `${p.done} of ${p.needed}`}</Badge>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// ---- the funnel ----

function FunnelBlock({ c, serves }: { c: Ctx; serves?: ReactNode }) {
  const f = c.dash.funnel;
  const m = moneyFormat(c.dash.currency);
  const skipped = skippedText(f.skipped);
  const titleOf = (r: FunnelRow, sizes: boolean) =>
    sizes ? (r.id === "no_amount" ? "No amount" : sizeTitle(r, c.dash.currency)) : r.id === "other" ? "No direction" : (r.title ?? r.id);
  const table = (rows: FunnelRow[], sizes: boolean, caption: string) => (
    <div className="st-matrix-wrap">
      <table className="sales-table sales-table-compact st-funnel">
        <caption className="st-small sales-muted">{caption}</caption>
        <thead>
          <tr>
            <th scope="col">{sizes ? "Deal size" : "Direction"}</th>
            {f.steps.map((s) => (
              <th scope="col" key={s} className="st-r">
                {STEP_LABEL[s] ?? s}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.id}>
              <th scope="row">{titleOf(r, sizes)}</th>
              {f.steps.map((s) => {
                const cell = r.cells[s];
                if (!cell || cell.count === 0) {
                  return (
                    <td key={s} className="st-r sales-muted ui-tnum">
                      0
                    </td>
                  );
                }
                const what = `${titleOf(r, sizes)} · ${STEP_LABEL[s] ?? s}`;
                return (
                  <td key={s} className="st-r ui-tnum">
                    <button
                      type="button"
                      className="ui-link-btn"
                      onClick={() =>
                        c.drill({
                          title: what,
                          what: cell.no_amount ? `${cell.no_amount} of them without an amount` : undefined,
                          ids: cell.deal_ids,
                        })
                      }
                      aria-label={`${what}: ${cell.count} deals, ${m.compact(cell.amount)}. Show the deals`}
                    >
                      {cell.count}
                    </button>
                    <span className="st-funnel-money sales-muted">{m.compact(cell.amount)}</span>
                    {cell.conversion !== undefined && <span className="st-funnel-conv sales-muted">{formatPercent(cell.conversion)}</span>}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
  return (
    <Block title="Funnel" sub={`Since ${c.fmtDay(c.dash.starts)}`} help="strategy.funnel" serves={serves}>
      {table(f.rows, false, "By direction: the deals each rule of the plan takes")}
      {f.sizes.length > 0 && table(f.sizes, true, "By deal size, in the report currency")}
      {skipped && (
        <p className="st-small st-warn">
          {skipped}{" "}
          <button type="button" className="ui-link-btn" onClick={() => c.drill({ title: "Deals the funnel cannot place", ids: f.skipped.deal_ids })}>
            Show them
          </button>
        </p>
      )}
    </Block>
  );
}

function sizeTitle(r: FunnelRow, currency: string): string {
  return r.min ? `${r.id.toUpperCase()}: from ${moneyFormat(currency).compact(r.min)}` : r.id.toUpperCase();
}

// ---- marketing and resources ----

function MarketingBlock({ c, serves }: { c: Ctx; serves?: ReactNode }) {
  const mk = c.dash.marketing!;
  return (
    <Block title="Marketing" sub={mk.owner} help="strategy.marketing" serves={serves}>
      <div className="st-matrix-wrap">
        <table className="sales-table sales-table-compact st-metrics">
          <thead>
            <tr>
              <th scope="col">Metric</th>
              <th scope="col" className="st-r">
                Baseline
              </th>
              <th scope="col" className="st-r">
                Last fact
              </th>
              <th scope="col" className="st-r">
                Target
              </th>
              <th scope="col">Status</th>
              <th scope="col">By month</th>
            </tr>
          </thead>
          {mk.groups.map((g) => (
            <tbody key={g.group}>
              <tr className="st-group-row">
                <th scope="colgroup" colSpan={6}>
                  {g.group || "Other"}
                </th>
              </tr>
              {g.metrics.map((m) => {
                const spark = sparkValues(m);
                return (
                  <tr key={m.id} id={`st-metric-${m.id}`}>
                    <th scope="row" className="st-metric-name">
                      {m.title ?? m.id}
                    </th>
                    <td className="st-r ui-tnum">{formatValue(m.baseline, m.unit)}</td>
                    <td className="st-r ui-tnum">
                      {formatValue(m.fact, m.unit)}
                      {m.fact_month && <span className="st-small sales-muted st-block-l">{factWhen(m)}</span>}
                    </td>
                    <td className="st-r ui-tnum">{formatValue(m.target, m.unit)}</td>
                    <td>
                      <Badge tone={STATUS_TONE[m.status]}>{STATUS_LABEL[m.status]}</Badge>
                    </td>
                    <td>{spark.length > 1 ? <Sparkline values={spark} label={`${m.title ?? m.id} by month`} /> : <span className="sales-muted">—</span>}</td>
                  </tr>
                );
              })}
            </tbody>
          ))}
        </table>
      </div>
      {mk.milestones.length > 0 && <Milestones items={mk.milestones} c={c} />}
    </Block>
  );
}

function ResourcesBlock({ c }: { c: Ctx }) {
  const rs = c.dash.resources!;
  const arr = useMemo(() => c.dash.goals[0]?.metric, [c.dash]);
  const means = c.dash.goals.filter((g) => rs.group && g.group === rs.group).map((g) => g.title);
  return (
    <Block title="Resources" sub={rs.owner} help="strategy.resources" serves={means.length > 0 ? <ServesLine verb="The means for" title={means.join("; ")} /> : undefined}>
      <p className="st-small">
        {rs.arr !== undefined ? (
          <>
            {arr?.title ?? "ARR"} now: <strong className="ui-tnum">{formatValue(rs.arr, arr?.unit)}</strong>
            {rs.new_arr !== undefined && <span className="ui-tnum">, gained this year {formatValue(rs.new_arr, arr?.unit)}</span>}
            {rs.arr_month && <span className="sales-muted"> ({formatMonth(rs.arr_month, true)})</span>}. The triggers of the hiring read against it.
          </>
        ) : (
          <span className="sales-muted">No ARR is entered yet, so the hiring triggers have nothing to read against.</span>
        )}
      </p>
      <table className="sales-table sales-table-compact st-metrics">
        <thead>
          <tr>
            <th scope="col">Role</th>
            <th scope="col">When</th>
            <th scope="col" className="st-r">
              Hired
            </th>
            <th scope="col" className="st-r">
              Due now
            </th>
            <th scope="col">State</th>
          </tr>
        </thead>
        <tbody>
          {rs.hiring.map((h) => (
            <tr key={h.id} id={`st-hire-${h.id}`}>
              <th scope="row">{h.title}</th>
              <td className="st-small">{[h.by ? `by ${dueText(h.by, c.fmtDay)}` : "", h.target !== undefined ? `${h.target} in all` : "", h.trigger ?? ""].filter(Boolean).join(" · ")}</td>
              <td className="st-r ui-tnum">{h.hired ? formatValue(h.hired.fact, "count") : h.milestone?.state === "done" ? "1" : "0"}</td>
              <td className="st-r ui-tnum">{h.due !== undefined ? h.due : "—"}</td>
              <td>
                {h.milestone ? (
                  <Badge tone={MILESTONE_TONE[h.milestone.state]}>{MILESTONE_LABEL[h.milestone.state]}</Badge>
                ) : h.hired ? (
                  <Badge tone={STATUS_TONE[h.hired.status]}>{STATUS_LABEL[h.hired.status]}</Badge>
                ) : null}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {rs.milestones.length > 0 && <Milestones items={rs.milestones} c={c} />}
    </Block>
  );
}
