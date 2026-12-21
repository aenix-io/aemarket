// The dashboard blocks of docs/design/dashboards-v2.md: each answers one
// question a founder who sells asks every day or week, from the records a
// CRM imported from Pipedrive really holds (dates of creation, stage moves,
// closes, and what was done, written and noted). Every number opens the
// deals or companies behind it.

import { useRef, useState } from "react";

import { BarChart, FunnelBars, InlineBar, KpiTile, StackedColumnChart, type BarRow } from "../charts";
import { useSales } from "../context";
import { crmHref } from "../routes";
import { Select } from "../ui";
import { formatNumber } from "../ui/format";
import type { DashContactDeal, Dashboard, GapKey } from "./api";
import { CONTACT_LABEL, delta, FUNNEL_LABEL, lastLabel, moneyFormat, plural, REGION_LABEL, SEGMENT_LABEL, sourceLabel, weekLabel } from "./dashboard";
import { CsvButton, Seg, Widget, type BlockCtx } from "./dashParts";
import type { CsvCell } from "./csv";
import { NextStepPopover } from "./NextStep";

const sum = (xs: readonly number[]) => xs.reduce((a, b) => a + b, 0);

const cur = (label: string, dash: Dashboard) => `${label} (${dash.currency})`;

/** follow: a link that moves inside the app on a plain click. */
function useFollow() {
  const { navigate } = useSales();
  return (href: string) => (e: React.MouseEvent) => {
    if (e.button === 0 && !e.metaKey && !e.ctrlKey) {
      e.preventDefault();
      navigate(href);
    }
  };
}

// ---------------------------------------------------------------------------
// Key numbers of the week.

/** MotionKpis: is the pipeline moving, and what needs me now. */
export function MotionKpis({ c }: { c: BlockCtx }) {
  const { dash, prev } = c;
  const m = moneyFormat(dash.currency);
  const mv = dash.movement;
  const pm = prev?.movement;
  const open = dash.pipelines.flatMap((p) => p.deal_ids);
  const openAmount = sum(dash.pipelines.map((p) => p.amount));
  const priced = open.length - dash.hygiene.no_amount.count;
  const cold = dash.contact.cold;
  const coldAmount = sum(cold.map((d) => d.amount));
  const overdue = dash.activity.overdue;
  const spark = (k: "created" | "advanced" | "lost") => mv.weeks.map((w) => w[k]);
  const rows: CsvCell[][] = [
    ["Number", "Deals", cur("Value", dash)],
    ["Open deals, now", open.length, openAmount],
    ["New deals and leads", mv.created.count, mv.created.amount],
    ["Moved to a later stage", mv.advanced.count, mv.advanced.amount],
    ["Moved back", mv.slipped.count, mv.slipped.amount],
    ["Won", mv.won.count, mv.won.amount],
    ["Lost", mv.lost.count, mv.lost.amount],
    ["Going cold, now", cold.length, coldAmount],
    ["Without a next step, now", dash.contact.plan.length, sum(dash.contact.plan.map((d) => d.amount))],
    ["Overdue tasks, now", overdue.length, null],
  ];
  return (
    <div className="crm-w-12">
      <div className="crm-kpis" data-cols="6" role="group" aria-label="Key numbers">
        <KpiTile
          label="Open deals"
          value={formatNumber(open.length)}
          sub={priced > 0 ? `${m.compact(openAmount)} on ${plural(priced, "deal")} with an amount` : "none has an amount yet"}
          onOpen={() => c.drill({ title: "Open deals", what: "every open deal now", ids: open })}
        />
        <KpiTile
          label="New deals and leads"
          value={formatNumber(mv.created.count)}
          sub={`created ${c.periodText}`}
          delta={delta(mv.created.count, pm?.created.count, "count")}
          spark={spark("created")}
          onOpen={() => c.drill({ title: "New deals and leads", what: `created ${c.periodText}`, ids: mv.created.deal_ids })}
        />
        <KpiTile
          label="Moved forward"
          value={formatNumber(mv.advanced.count)}
          sub={mv.slipped.count ? `${plural(mv.slipped.count, "deal")} moved back` : `deals on a later stage ${c.periodText}`}
          delta={delta(mv.advanced.count, pm?.advanced.count, "count")}
          spark={spark("advanced")}
          onOpen={() => c.drill({ title: "Moved forward", what: `deals that ended ${c.periodText} on a later stage`, ids: mv.advanced.deal_ids })}
        />
        <KpiTile
          label="Won and lost"
          value={`${mv.won.count} · ${mv.lost.count}`}
          sub={mv.won.count ? `${m.compact(mv.won.amount)} won ${c.periodText}` : `closed ${c.periodText}`}
          delta={delta(mv.lost.count, pm?.lost.count, "count", false)}
          compareLabel={c.cmpLabel ? "lost" : undefined}
          spark={spark("lost")}
          onOpen={() => c.drill({ title: "Won and lost", what: `closed ${c.periodText}`, ids: [...mv.won.deal_ids, ...mv.lost.deal_ids] })}
        />
        <KpiTile
          label="Going cold"
          value={formatNumber(cold.length)}
          sub={`open, nothing done for over 30 days${coldAmount ? ` · ${m.compact(coldAmount)}` : ""}`}
          onOpen={() => c.drill({ title: "Going cold", what: "open deals with nothing done, written or noted for over 30 days", ids: cold.map((d) => d.id) })}
        />
        <KpiTile
          label="Without a next step"
          value={formatNumber(dash.contact.plan.length)}
          sub={overdue.length ? `${plural(overdue.length, "task")} overdue` : "no task is overdue"}
          onOpen={() => c.drill({ title: "Without a next step", what: "open deals with no next step and no open task", ids: dash.contact.plan.map((d) => d.id) })}
        />
      </div>
      <div className="crm-widget-foot">
        <CsvButton csv={c.csv("Key numbers", () => rows)} />
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Movement.

const MOVE_KEYS = [
  { key: "created", label: "New", className: "crm-mv-created" },
  { key: "advanced", label: "Moved forward", className: "crm-mv-advanced" },
  { key: "slipped", label: "Moved back", className: "crm-mv-slipped" },
  { key: "won", label: "Won", className: "crm-mv-won" },
  { key: "lost", label: "Lost", className: "crm-mv-lost" },
] as const;

/** MovementBlock: is the pipeline moving, week by week. */
export function MovementBlock({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const ws = dash.movement.weeks;
  const cats = ws.map((w) => weekLabel(w.week_start));
  const total = sum(ws.map((w) => w.created + w.advanced + w.slipped + w.won + w.lost));
  return (
    <Widget
      span={span}
      csv={c.csv("Pipeline movement per week", () => [
        ["Week", "Week starts on", "New", "Moved forward", "Moved back", "Won", "Lost"],
        ...ws.map((w): CsvCell[] => [w.week, w.week_start, w.created, w.advanced, w.slipped, w.won, w.lost]),
      ])}
    >
      <StackedColumnChart
        title="Pipeline movement per week"
        subtitle={`the last ${ws.length} weeks`}
        categories={cats}
        keys={MOVE_KEYS}
        values={ws.map((w) => [w.created, w.advanced, w.slipped, w.won, w.lost])}
        empty={total === 0 ? "No deal was created, moved or closed in these weeks." : undefined}
        onPick={(i) =>
          c.drill({
            title: `Movement in the week of ${cats[i]}`,
            what: "deals created, moved or closed that week",
            ids: ws[i].deal_ids,
            note: `${ws[i].created} new, ${ws[i].advanced} moved forward, ${ws[i].slipped} moved back, ${ws[i].won} won, ${ws[i].lost} lost.`,
          })
        }
      />
    </Widget>
  );
}

// ---------------------------------------------------------------------------
// Contact.

/** ContactBlock: which open deals am I losing touch with. */
export function ContactBlock({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const m = moneyFormat(dash.currency);
  const follow = useFollow();
  const bs = dash.contact.buckets;
  const rows: BarRow[] = bs.map((b) => ({
    key: b.key,
    label: CONTACT_LABEL[b.key] ?? b.key,
    value: b.count,
    note: b.amount ? m.compact(b.amount) : "",
  }));
  const cold = dash.contact.cold;
  return (
    <Widget
      span={span}
      csv={c.csv("Open deals by last activity", () => [
        ["Deal", "Pipeline", "Stage", cur("Value", dash), "Last activity", "Kind", "Days since"],
        ...cold.map((d): CsvCell[] => [d.title, d.pipeline, d.stage, d.amount, d.last, d.last_kind, d.days]),
      ])}
    >
      <BarChart
        title="Open deals by last activity"
        subtitle="a call, task, email, note or touch on the deal or its company"
        rows={rows}
        labelHead="Last activity"
        format={(v) => formatNumber(v)}
        exact={(v) => plural(v, "deal")}
        empty={sum(bs.map((b) => b.count)) === 0 ? "There are no open deals." : undefined}
        onPick={(i) => c.drill({ title: `Last activity: ${rows[i].label.toLowerCase()}`, what: "open deals now", ids: bs[i].deal_ids })}
      />
      {cold.length > 0 && (
        <>
          <h3 className="crm-sub-head">Going cold, the furthest stage first</h3>
          <ul className="crm-deal-list">
            {cold.slice(0, 6).map((d) => (
              <li key={d.id}>
                <a href={crmHref("deals", d.id)} onClick={follow(crmHref("deals", d.id))}>
                  {d.title}
                </a>
                <span className="ui-faint">{[d.stage, d.amount ? m.compact(d.amount) : null].filter(Boolean).join(" · ")}</span>
                <span className={d.days === null ? "ui-danger-text" : "ui-warning-text"}>{lastLabel(d.days, d.last_kind)}</span>
              </li>
            ))}
            {cold.length > 6 && (
              <li>
                <button type="button" className="ui-link-btn" onClick={() => c.drill({ title: "Going cold", what: "open deals with nothing done for over 30 days", ids: cold.map((d) => d.id) })}>
                  All {cold.length}
                </button>
              </li>
            )}
          </ul>
        </>
      )}
    </Widget>
  );
}

// ---------------------------------------------------------------------------
// Next steps.

/** PlanBlock: which deals have no next step, and plan one from here. */
export function PlanBlock({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const { state, canWrite } = useSales();
  const m = moneyFormat(dash.currency);
  const follow = useFollow();
  const [done, setDone] = useState<Set<string>>(new Set());
  const list = dash.contact.plan.filter((d) => !done.has(d.id));
  const shown = list.slice(0, 8);
  return (
    <Widget
      span={span}
      title="Deals without a next step"
      subtitle={list.length ? `${plural(list.length, "open deal")}, the furthest stage first` : undefined}
      csv={c.csv("Deals without a next step", () => [
        ["Deal", "Pipeline", "Stage", cur("Value", dash), "Last activity", "Days since"],
        ...list.map((d): CsvCell[] => [d.title, d.pipeline, d.stage, d.amount, d.last, d.days]),
      ])}
    >
      {list.length === 0 ? (
        <p className="crm-widget-empty">Every open deal has a next step or an open task.</p>
      ) : (
        <ul className="crm-deal-list crm-plan-list">
          {shown.map((d) => (
            <PlanRow
              key={d.id}
              d={d}
              today={state.today.date}
              canWrite={canWrite}
              meta={[d.stage, d.amount ? m.compact(d.amount) : null, `last ${lastLabel(d.days, d.last_kind)}`].filter(Boolean).join(" · ")}
              onFollow={follow(crmHref("deals", d.id))}
              onPlanned={() => setDone((s) => new Set(s).add(d.id))}
            />
          ))}
          {list.length > shown.length && (
            <li>
              <button type="button" className="ui-link-btn" onClick={() => c.drill({ title: "Without a next step", what: "open deals now", ids: list.map((d) => d.id) })}>
                All {list.length}
              </button>
            </li>
          )}
        </ul>
      )}
    </Widget>
  );
}

function PlanRow({ d, today, canWrite, meta, onFollow, onPlanned }: { d: DashContactDeal; today: string; canWrite: boolean; meta: string; onFollow: (e: React.MouseEvent) => void; onPlanned: () => void }) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  return (
    <li>
      <span className="crm-plan-main">
        <a href={crmHref("deals", d.id)} onClick={onFollow}>
          {d.title}
        </a>
        <span className="ui-faint crm-drill-meta">{meta}</span>
      </span>
      {canWrite && (
        <>
          <button ref={ref} type="button" className="ui-btn ui-btn-small" aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
            Plan
            <span className="ui-visually-hidden"> the next step for {d.title}</span>
          </button>
          <NextStepPopover open={open} anchor={ref} title={d.title} today={today} links={{ deal_id: d.id, owner: d.owner }} onClose={() => setOpen(false)} onSaved={onPlanned} />
        </>
      )}
    </li>
  );
}

// ---------------------------------------------------------------------------
// Accounts.

/** AccountsBlock: which accounts carry the pipeline, and are they alive. */
export function AccountsBlock({ c, span, limit = 10 }: { c: BlockCtx; span: 6 | 12; limit?: number }) {
  const { dash } = c;
  const m = moneyFormat(dash.currency);
  const follow = useFollow();
  const rows = dash.accounts.slice(0, limit);
  const max = Math.max(0, ...rows.map((a) => a.amount));
  return (
    <Widget
      span={span}
      title="Top accounts"
      subtitle={`${plural(dash.accounts.length, "company", "companies")} with open deals, the largest value first`}
      csv={c.csv("Top accounts", () => [
        ["Company", "Segment", "Open deals", cur("Value", dash), "Furthest stage", "Last activity", "Days since", "Activities in 30 days"],
        ...dash.accounts.map((a): CsvCell[] => [a.name, SEGMENT_LABEL[a.segment] ?? a.segment, a.open, a.amount, a.stage, a.last, a.days, a.recent]),
      ])}
    >
      {rows.length === 0 ? (
        <p className="crm-widget-empty">No company has an open deal.</p>
      ) : (
        <div className="sales-table-wrap">
          <table className="sales-table sales-table-compact crm-num-table">
            <thead>
              <tr>
                <th scope="col">Company</th>
                <th scope="col" className="sales-num">
                  Value
                </th>
                <th scope="col">Furthest stage</th>
                <th scope="col" className="sales-num">
                  Last activity
                </th>
                <th scope="col" className="sales-num">
                  In 30 days
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((a) => (
                <tr key={a.company_id}>
                  <th scope="row">
                    <a href={crmHref("accounts", a.company_id)} onClick={follow(crmHref("accounts", a.company_id))}>
                      {a.name}
                    </a>
                    {a.open > 1 && (
                      <button type="button" className="ui-link-btn crm-drill-meta" onClick={() => c.drill({ title: a.name, what: "open deals of the company", ids: a.deal_ids })}>
                        {" "}
                        {plural(a.open, "deal")}
                      </button>
                    )}
                  </th>
                  <td className="sales-num">
                    {a.amount ? m.compact(a.amount) : "—"}
                    <InlineBar value={a.amount} max={max} />
                  </td>
                  <td className="ui-faint">{a.stage ?? "—"}</td>
                  <td className={`sales-num${a.days === null || a.days > 30 ? " ui-warning-text" : ""}`}>{lastLabel(a.days)}</td>
                  <td className="sales-num">{a.recent || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Widget>
  );
}

// ---------------------------------------------------------------------------
// Work.

const WORK_KEYS = [
  { key: "talk", label: "Calls and meetings", className: "crm-c1" },
  { key: "tasks", label: "Tasks", className: "crm-c2" },
  { key: "sent", label: "Emails and touches sent", className: "crm-c3" },
  { key: "in", label: "Emails and replies received", className: "crm-c4" },
] as const;

/** WorkBlock: am I doing enough sales work, and are people answering. */
export function WorkBlock({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const ws = dash.work;
  const cats = ws.map((w) => weekLabel(w.week_start));
  const vals = ws.map((w) => [w.calls + w.meetings, w.tasks, w.emails_sent + w.touches, w.emails_in + w.replies]);
  const total = sum(vals.flat());
  const last = ws[ws.length - 1];
  return (
    <Widget
      span={span}
      csv={c.csv("Sales work per week", () => [
        ["Week", "Week starts on", "Calls", "Meetings", "Tasks", "Emails sent", "Emails received", "Notes", "Outreach touches", "Outreach replies", "Deals worked on"],
        ...ws.map((w): CsvCell[] => [w.week, w.week_start, w.calls, w.meetings, w.tasks, w.emails_sent, w.emails_in, w.notes, w.touches, w.replies, w.deal_ids.length]),
      ])}
    >
      <StackedColumnChart
        title="Sales work per week"
        subtitle={last ? `the last ${ws.length} weeks; in the week of ${weekLabel(last.week_start)} ${plural(last.deal_ids.length, "deal")} worked on` : undefined}
        categories={cats}
        keys={WORK_KEYS}
        values={vals}
        empty={total === 0 ? "Nothing was done, sent or received in these weeks." : undefined}
        onPick={(i) =>
          c.drill({
            title: `Work in the week of ${cats[i]}`,
            what: "deals something was done on that week",
            ids: ws[i].deal_ids,
            note: `${plural(ws[i].calls, "call")}, ${plural(ws[i].meetings, "meeting")}, ${plural(ws[i].tasks, "task")}, ${plural(ws[i].emails_sent, "email")} sent and ${ws[i].emails_in} received, ${plural(ws[i].notes, "note")}, ${plural(ws[i].touches, "outreach touch", "outreach touches")} and ${plural(ws[i].replies, "reply", "replies")}.`,
          })
        }
      />
    </Widget>
  );
}

// ---------------------------------------------------------------------------
// Aging.

/** AgingBlock: where do deals get stuck. */
export function AgingBlock({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const aging = dash.aging;
  const [pid, setPid] = useState(aging[0]?.pipeline_id ?? "");
  const p = aging.find((a) => a.pipeline_id === pid) ?? aging[0];
  const csv = c.csv("Days in the stage", () => [
    ["Pipeline", "Stage", "Open deals", "0–14 days", "15–30 days", "31–90 days", "Over 90 days", "Median days", "Stuck", "Stuck after, days"],
    ...aging.flatMap((a) => a.stages.map((s): CsvCell[] => [a.name, s.name, s.count, ...s.buckets.map((b) => b.count), s.median_days, s.stuck, s.limit])),
  ]);
  if (!p) {
    return (
      <Widget span={span} title="Days in the stage" csv={csv}>
        <p className="crm-widget-empty">There are no open deals.</p>
      </Widget>
    );
  }
  const max = Math.max(0, ...p.stages.flatMap((s) => s.buckets.map((b) => b.count)));
  const heads = ["0–14", "15–30", "31–90", "90+"];
  return (
    <Widget
      span={span}
      title="Days in the stage"
      subtitle={`${plural(p.stuck, "deal")} of ${p.count} stuck in ${p.name}`}
      controls={
        <span className="crm-chart-controls">
          <Select
            label="Pipeline"
            value={p.pipeline_id}
            onChange={(v) => v && setPid(v)}
            options={aging.map((a) => ({ value: a.pipeline_id, label: `${a.name} · ${a.stuck} of ${a.count} stuck` }))}
          />
        </span>
      }
      csv={csv}
    >
      <div className="sales-table-wrap">
        <table className="sales-table sales-table-compact crm-num-table crm-aging">
          <thead>
            <tr>
              <th scope="col">Stage</th>
              {heads.map((h) => (
                <th key={h} scope="col" className="sales-num">
                  {h} days
                </th>
              ))}
              <th scope="col" className="sales-num">
                Median
              </th>
              <th scope="col" className="sales-num">
                Stuck
              </th>
            </tr>
          </thead>
          <tbody>
            {p.stages.map((s) => (
              <tr key={s.stage_id}>
                <th scope="row">{s.name}</th>
                {s.buckets.map((b, i) => (
                  <td key={b.key} className="sales-num">
                    {b.count ? (
                      <button
                        type="button"
                        className={`ui-link-btn crm-heat crm-heat-${b.count === 0 ? 0 : Math.max(1, Math.ceil((b.count / Math.max(1, max)) * 4))}${i === 3 ? " crm-heat-late" : ""}`}
                        onClick={() => c.drill({ title: `${s.name}: ${heads[i]} days`, what: `open deals in ${p.name} by days in the stage`, ids: b.deal_ids })}
                      >
                        {b.count}
                      </button>
                    ) : (
                      <span className="ui-faint">·</span>
                    )}
                  </td>
                ))}
                <td className="sales-num">{s.median_days === null ? "—" : Math.round(s.median_days)}</td>
                <td className="sales-num">
                  {s.stuck ? (
                    <button type="button" className="ui-link-btn ui-warning-text" onClick={() => c.drill({ title: `Stuck in ${s.name}`, what: `open deals in the stage for over ${s.limit} days`, ids: s.stuck_ids })}>
                      {s.stuck}
                    </button>
                  ) : (
                    "—"
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Widget>
  );
}

// ---------------------------------------------------------------------------
// Breakdown.

type BreakBy = "source" | "region" | "segment";

/** BreakdownBlock: where does the open pipeline come from and sit. */
export function BreakdownBlock({ c, span }: { c: BlockCtx; span: 6 | 12 }) {
  const { dash } = c;
  const m = moneyFormat(dash.currency);
  const [by, setBy] = useState<BreakBy>("source");
  const src = by === "source" ? dash.breakdown.by_source : by === "region" ? dash.breakdown.by_region : dash.breakdown.by_segment;
  const label = (k: string) => (by === "source" ? sourceLabel(k) : by === "region" ? (REGION_LABEL[k] ?? k) : (SEGMENT_LABEL[k] ?? k));
  const rows: BarRow[] = src.map((r) => ({ key: r.key, label: label(r.key), value: r.count, note: r.amount ? m.compact(r.amount) : "" }));
  const filterKey = by === "source" ? "source" : by === "segment" ? "segment" : undefined;
  return (
    <Widget
      span={span}
      csv={c.csv("Open deals by source, region and segment", () => [
        ["Breakdown", "Value", "Open deals", cur("Amount", dash)],
        ...dash.breakdown.by_source.map((r): CsvCell[] => ["Source", sourceLabel(r.key), r.count, r.amount]),
        ...dash.breakdown.by_region.map((r): CsvCell[] => ["Region", REGION_LABEL[r.key] ?? r.key, r.count, r.amount]),
        ...dash.breakdown.by_segment.map((r): CsvCell[] => ["Segment", SEGMENT_LABEL[r.key] ?? r.key, r.count, r.amount]),
      ])}
    >
      <BarChart
        title="Open deals by where they come from"
        subtitle="now"
        rows={rows}
        labelHead={by === "source" ? "Source" : by === "region" ? "Region" : "Segment"}
        format={(v) => formatNumber(v)}
        exact={(v) => plural(v, "deal")}
        controls={
          <Seg
            value={by}
            onChange={setBy}
            label="Break down by"
            options={[
              { value: "source", label: "Source" },
              { value: "region", label: "Region" },
              { value: "segment", label: "Segment" },
            ]}
          />
        }
        empty={rows.length === 0 ? "There are no open deals." : undefined}
        onPick={(i) => {
          const r = src[i];
          c.drill({
            title: label(r.key),
            what: `open deals by ${by}`,
            ids: r.deal_ids,
            filter: filterKey ? { key: filterKey, value: r.key, label: label(r.key) } : undefined,
          });
        }}
      />
    </Widget>
  );
}

// ---------------------------------------------------------------------------
// Outreach funnel.

/** FunnelBlock: where do Dream 100 and the integrators stop on the way to
 *  a deal. */
export function FunnelBlock({ c }: { c: BlockCtx }) {
  const { dash } = c;
  return (
    <>
      {dash.funnel.map((f) => {
        const name = SEGMENT_LABEL[f.segment] ?? f.segment;
        const first = f.steps[0]?.count ?? 0;
        // The step where most companies stop: the largest drop between two
        // steps with companies before it.
        let stop = -1;
        let drop = 0;
        for (let i = 1; i < f.steps.length; i++) {
          const d = f.steps[i - 1].count - f.steps[i].count;
          if (f.steps[i - 1].count > 0 && d > drop) {
            drop = d;
            stop = i;
          }
        }
        return (
          <Widget
            key={f.segment}
            span={6}
            csv={c.csv(`${name}: from the list to deals`, () => [
              ["Step", "Companies", "Deals"],
              ...f.steps.map((s): CsvCell[] => [FUNNEL_LABEL[s.key] ?? s.key, s.count, s.deal_ids.length]),
              ["People waiting in Start warming", f.queued, null],
              [`Outreach touches ${c.periodText}`, f.touches, null],
              [`Replies ${c.periodText}`, f.replies, null],
            ])}
          >
            <FunnelBars
              title={`${name}: from the list to deals`}
              subtitle={`${plural(f.queued, "person", "people")} waiting in Start warming · ${plural(f.touches, "touch", "touches")} and ${plural(f.replies, "reply", "replies")} ${c.periodText}`}
              labelHead="Step"
              rows={f.steps.map((s) => ({
                key: s.key,
                label: FUNNEL_LABEL[s.key] ?? s.key,
                value: s.count,
                note: `${first ? Math.round((s.count / first) * 100) : 0}%${s.deal_ids.length ? ` · ${plural(s.deal_ids.length, "deal")}` : ""}`,
              }))}
              format={(v) => formatNumber(v)}
              valueLabel="Companies"
              empty={first === 0 ? `No ${name} companies are in work.` : undefined}
              footnote={
                stop > 0 ? (
                  <span>
                    {drop === f.steps[stop - 1].count
                      ? `Every company stops before “${FUNNEL_LABEL[f.steps[stop].key]}”: none of the ${formatNumber(drop)} has got there yet.`
                      : `Most companies stop before “${FUNNEL_LABEL[f.steps[stop].key]}”: ${plural(drop, "company", "companies")} of ${f.steps[stop - 1].count} have not got there yet.`}
                  </span>
                ) : undefined
              }
              onPick={(i) => {
                const s = f.steps[i];
                c.drill({
                  title: `${name}: ${FUNNEL_LABEL[s.key] ?? s.key}`,
                  what: "companies at this step or beyond",
                  ids: s.deal_ids,
                  companyIds: s.company_ids,
                });
              }}
            />
          </Widget>
        );
      })}
    </>
  );
}

// ---------------------------------------------------------------------------
// Inbound.

/** InboundBlock: how many new deals and leads come in, and from where. */
export function InboundBlock({ c }: { c: BlockCtx }) {
  const { dash } = c;
  const ws = dash.inbound;
  const totals = new Map<string, number>();
  ws.forEach((w) => Object.entries(w.by_source).forEach(([k, v]) => totals.set(k, (totals.get(k) ?? 0) + v)));
  const top = [...totals.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([k]) => k);
  const main = top.slice(0, 3);
  const keys = [
    ...main.map((k, i) => ({ key: k, label: sourceLabel(k), className: `crm-c${i + 1}` })),
    ...(top.length > 3 ? [{ key: "rest", label: "Other sources", className: "crm-c4" }] : []),
  ];
  const values = ws.map((w) => [...main.map((k) => w.by_source[k] ?? 0), ...(top.length > 3 ? [sum(top.slice(3).map((k) => w.by_source[k] ?? 0))] : [])]);
  const cats = ws.map((w) => weekLabel(w.week_start));
  const details = (dash.sources.by_detail ?? []).filter((r) => r.key !== "none").sort((a, b) => b.deals + b.leads - (a.deals + a.leads) || a.key.localeCompare(b.key));
  const none = (dash.sources.by_detail ?? []).find((r) => r.key === "none");
  const max = Math.max(0, ...details.map((r) => r.deals + r.leads));
  return (
    <>
      <Widget
        span={12}
        csv={c.csv("New deals and leads per week", () => [
          ["Week", "Week starts on", "New", "Leads among them", ...top.map(sourceLabel)],
          ...ws.map((w): CsvCell[] => [w.week, w.week_start, w.total, w.leads, ...top.map((k) => w.by_source[k] ?? 0)]),
        ])}
      >
        <StackedColumnChart
          title="New deals and leads per week"
          subtitle={`by source, the last ${ws.length} weeks`}
          categories={cats}
          keys={keys}
          values={values}
          empty={sum(ws.map((w) => w.total)) === 0 ? "No deal or lead was created in these weeks." : undefined}
          onPick={(i) => c.drill({ title: `New in the week of ${cats[i]}`, what: "deals and leads created that week", ids: ws[i].deal_ids })}
        />
      </Widget>
      <Widget
        span={12}
        title="What brought them"
        subtitle={`the form, event or import named on deals and leads created ${c.periodText}`}
        csv={c.csv("What brought them", () => [
          ["Origin", "Leads", "Deals", cur("Open value", dash), cur("Won", dash)],
          ...(dash.sources.by_detail ?? []).map((r): CsvCell[] => [r.key === "none" ? "Not named" : r.key, r.leads, r.deals, r.pipeline, r.won]),
        ])}
      >
        {details.length === 0 ? (
          <p className="crm-widget-empty">No deal or lead created {c.periodText} names the form, event or import it came from.</p>
        ) : (
          <div className="sales-table-wrap">
            <table className="sales-table sales-table-compact crm-num-table">
              <thead>
                <tr>
                  <th scope="col">Origin</th>
                  <th scope="col" className="sales-num">
                    Leads
                  </th>
                  <th scope="col" className="sales-num">
                    Deals
                  </th>
                </tr>
              </thead>
              <tbody>
                {details.slice(0, 12).map((r) => (
                  <tr key={r.key}>
                    <th scope="row">
                      <button type="button" className="ui-link-btn" onClick={() => c.drill({ title: r.key, what: `deals and leads created ${c.periodText}`, ids: r.deal_ids })}>
                        {r.key}
                      </button>
                    </th>
                    <td className="sales-num">{r.leads}</td>
                    <td className="sales-num">
                      {r.deals}
                      <InlineBar value={r.deals + r.leads} max={max} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {none && none.deals + none.leads > 0 && (
          <p className="ui-faint">
            <button type="button" className="ui-link-btn" onClick={() => c.drill({ title: "Origin not named", what: `deals and leads created ${c.periodText}`, ids: none.deal_ids })}>
              {plural(none.deals + none.leads, "deal or lead", "deals and leads")}
            </button>{" "}
            name no origin.
          </p>
        )}
      </Widget>
    </>
  );
}

// ---------------------------------------------------------------------------
// Data gaps.

const GAP_TEXT: Record<GapKey, { label: string; blocks: string; fix: string }> = {
  amount: { label: "Amount", blocks: "the pipeline value, the weighted pipeline and the forecast", fix: "Set the expected deal size on the deal, even a rough one." },
  expected_close: { label: "Expected close date", blocks: "the forecast by month", fix: "Set the month the deal should close; a guess is better than none." },
  probability: { label: "Stage probability", blocks: "the weighted pipeline", fix: "An administrator sets a probability on each stage in Settings → Pipelines." },
  company: { label: "Company", blocks: "the accounts, the region and the outreach funnel", fix: "Link the deal to its company." },
  region: { label: "Country", blocks: "the breakdown by region", fix: "Set the company's country, or the main person's location." },
  source: { label: "Source", blocks: "the attribution of deals to channels", fix: "Choose where the deal came from instead of “Other”." },
};

/** GapsBlock: what keeps the forecast and the breakdowns empty, and which
 *  deals to fix. */
export function GapsBlock({ c }: { c: BlockCtx }) {
  const { dash } = c;
  const gaps = dash.gaps;
  const total = gaps[0]?.total ?? 0;
  return (
    <Widget
      span={12}
      title="What the forecast is missing"
      subtitle={`fields not set on the ${plural(total, "open deal")}`}
      csv={c.csv("What the forecast is missing", () => [["Field", "Open deals without it", "Open deals", "Needed for", "How to fill it"], ...gaps.map((g): CsvCell[] => [GAP_TEXT[g.key]?.label ?? g.key, g.count, g.total, GAP_TEXT[g.key]?.blocks, GAP_TEXT[g.key]?.fix])])}
    >
      <ul className="crm-gaps">
        {gaps.map((g) => {
          const t = GAP_TEXT[g.key];
          const share = g.total ? g.count / g.total : 0;
          return (
            <li key={g.key} className={g.count === 0 ? "crm-gap-ok" : share > 0.5 ? "crm-gap-bad" : "crm-gap-some"}>
              <span className="crm-gap-label">{t?.label ?? g.key}</span>
              <span className="crm-gap-bar" aria-hidden="true">
                <span style={{ width: `${Math.round((1 - share) * 100)}%` }} />
              </span>
              <span className="ui-tnum crm-gap-num">
                {g.count === 0 ? (
                  "set on every deal"
                ) : (
                  <button type="button" className="ui-link-btn" onClick={() => c.drill({ title: `Without: ${(t?.label ?? g.key).toLowerCase()}`, what: `open deals; ${t?.fix ?? ""}`, ids: g.deal_ids })}>
                    {formatNumber(g.count)} of {formatNumber(g.total)} missing
                  </button>
                )}
              </span>
              {g.count > 0 && t && (
                <span className="ui-faint crm-gap-why">
                  Needed for {t.blocks}. {t.fix}
                </span>
              )}
            </li>
          );
        })}
      </ul>
    </Widget>
  );
}

