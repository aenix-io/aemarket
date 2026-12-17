// Pipeline: the deals of the CRM — the headline numbers, how value sits on
// the stages, what came in, what was won and lost, what is expected to close
// when, and the deals worth a look this week. Every figure is the server's
// (GET /api/pipeline), computed from the CRM's own deals in the report
// currency.

import { useCallback, useEffect, useState, type ReactNode } from "react";

import { salesApi } from "../api";
import { BarChart, ColumnChart } from "../charts";
import { AsyncButton, Empty } from "../components";
import { Link, useSales } from "../context";
import { signedChange, type Change } from "../format";
import { HelpTip } from "../HelpTip";
import { companyHref } from "../routes";
import type { PipelineReport, ReportDeal } from "../types";
import { count, dayOf, formatDateTime, formatDay, formatDayLong, formatMoney, formatMoneyCompact, formatMonth, formatNumber, formatPercent, formatRelativeDay } from "../ui/format";

function Tile({
  label,
  help,
  value,
  exact,
  sub,
  change,
  upIsGood = true,
}: {
  label: string;
  help: string;
  value: string;
  exact?: string;
  sub?: ReactNode;
  change?: Change & { against: string };
  upIsGood?: boolean;
}) {
  const good = change && change.direction !== "flat" && (change.direction === "up") === upIsGood;
  return (
    <div className="sales-tile">
      <span className="sales-tile-label">
        {label}
        <HelpTip id={help} />
      </span>
      <span className="sales-tile-value" title={exact}>
        {value}
      </span>
      {(sub || change) && (
        <span className="sales-tile-sub">
          {sub}
          {change && (
            <span className={change.direction === "flat" ? "sales-muted" : good ? "sales-delta-good" : "sales-delta-bad"}>
              {sub ? " · " : ""}
              {change.direction === "up" ? "▲ " : change.direction === "down" ? "▼ " : ""}
              {change.text} {change.against}
            </span>
          )}
        </span>
      )}
    </div>
  );
}

function deals(n: number): string {
  return count(n, "deal");
}

/** bucketLabel: a forecast or monthly bucket in words ("Dec 2026", "Overdue"). */
function bucketLabel(bucket: string): string {
  switch (bucket) {
    case "overdue":
      return "Overdue";
    case "later":
      return "Later";
    case "undated":
      return "No date";
    default:
      return formatMonth(bucket);
  }
}

/** instantOf: the report's moments ("YYYY-MM-DD HH:MM:SS" in UTC, or a
 *  plain day) as an ISO instant or day the formatter reads. */
function instantOf(at: string): string {
  return /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/.test(at) ? `${at.replace(" ", "T")}Z` : at;
}

/** DealDay: the day of a listed moment, relative to today, in the workspace's zone. */
function DealDay({ at }: { at?: string }) {
  const { today } = useSales();
  if (!at) {
    return <span className="sales-muted">—</span>;
  }
  const day = dayOf(instantOf(at));
  return (
    <time dateTime={day} title={formatDayLong(day)}>
      {formatRelativeDay(day, today)}
    </time>
  );
}

function DealTable({
  title,
  help,
  rows,
  currency,
  dateLabel,
  reason,
  empty,
}: {
  title: string;
  help: string;
  rows: readonly ReportDeal[];
  currency: string;
  dateLabel: string;
  reason?: boolean;
  empty: string;
}) {
  return (
    <section className="sales-deal-list" aria-label={title} data-fb={`pipeline.list.${title}`}>
      <h2 className="sales-h3">
        {title} <span className="sales-count">{rows.length}</span>
        <HelpTip id={help} />
      </h2>
      {rows.length === 0 ? (
        <Empty>{empty}</Empty>
      ) : (
        <div className="sales-table-wrap">
          <table className="sales-table sales-table-compact">
            <thead>
              <tr>
                <th scope="col">Deal</th>
                <th scope="col">Stage</th>
                {reason && <th scope="col">Reason</th>}
                <th scope="col" className="sales-num">
                  Value
                </th>
                <th scope="col">{dateLabel}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((d) => (
                <tr key={d.id}>
                  <td className="sales-ellipsis">
                    {d.url ? (
                      <Link href={d.url} className="sales-strong">
                        {d.title}
                      </Link>
                    ) : (
                      d.title
                    )}
                    {d.org &&
                      (d.company_id ? (
                        <>
                          {" · "}
                          <Link href={companyHref(d.company_id)}>{d.org}</Link>
                        </>
                      ) : (
                        <span className="sales-muted"> · {d.org}</span>
                      ))}
                  </td>
                  <td>
                    {d.stage ?? "—"}
                    {d.status !== "open" && <span className="sales-muted"> · {d.status}</span>}
                  </td>
                  {reason && <td className="sales-ellipsis">{d.lost_reason || <span className="sales-muted">—</span>}</td>}
                  <td className="sales-num" title={formatMoney(d.value, currency)}>
                    {formatMoneyCompact(d.value, currency)}
                  </td>
                  <td>
                    <DealDay at={d.at} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

export function PipelineView({ report }: { report: PipelineReport }) {
  const cur = report.currency;
  const { today } = useSales();
  const fm = (v: number) => formatMoneyCompact(v, cur);
  const fx = (v: number) => formatMoney(v, cur);
  const t = report.totals;
  return (
    <>
      <div className="sales-tiles" data-fb="pipeline.tiles">
        <Tile
          label="Open pipeline" help="pipeline.tile.open"
          value={fm(t.open_value)}
          exact={fx(t.open_value)}
          sub={deals(t.open_count)}
          change={{ ...signedChange(t.open_value, t.open_value_30d_ago), against: "since 30 days ago" }}
        />
        <Tile label="Weighted forecast" help="pipeline.tile.weighted" value={fm(t.weighted_value)} exact={fx(t.weighted_value)} />
        <Tile
          label="New pipeline, last 30 days" help="pipeline.tile.new_30d"
          value={fm(t.new_30d_value)}
          exact={fx(t.new_30d_value)}
          sub={deals(t.new_30d_count)}
          change={{ ...signedChange(t.new_30d_value, t.new_prev_30d_value), against: "on the 30 days before" }}
        />
        <Tile label="Won, last 30 days" help="pipeline.tile.won_30d" value={fm(t.won_30d_value)} exact={fx(t.won_30d_value)} sub={deals(t.won_30d_count)} />
        <Tile label="Lost, last 30 days" help="pipeline.tile.lost_30d" value={fm(t.lost_30d_value)} exact={fx(t.lost_30d_value)} sub={deals(t.lost_30d_count)} />
        <Tile label="Win rate, last 90 days" help="pipeline.tile.win_rate" value={formatPercent(t.win_rate_90d)} />
        <Tile label="Days to win" help="pipeline.tile.days_to_win" value={t.avg_days_to_win === null ? "—" : formatNumber(Math.round(t.avg_days_to_win))} sub="average" />
        <Tile label="Overdue" help="pipeline.tile.overdue" value={formatNumber(t.overdue_count)} sub={<span title={fx(t.overdue_value)}>{fm(t.overdue_value)}</span>} />
      </div>
      {report.unknown_currencies && report.unknown_currencies.length > 0 && (
        <p className="sales-muted sales-fx-note">
          Amounts in {report.unknown_currencies.join(", ")} are counted one to one, because the FX table in Settings has no rate for them.
        </p>
      )}

      <div className="sales-charts">
        {report.pipelines.map((p) => (
          <BarChart
            key={p.id}
            title={p.name}
            help="pipeline.stages"
            subtitle={
              <span title={fx(p.open_value)}>
                {fm(p.open_value)} open · {deals(p.open_count)}
              </span>
            }
            rows={p.stages.map((s) => ({
              key: String(s.id),
              label: s.name,
              value: s.value,
              note: deals(s.count),
              detail: `weighted ${fx(s.weighted)} at ${formatPercent(s.probability / 100)}`,
            }))}
            format={fm}
            exact={fx}
          />
        ))}
        <ColumnChart
          title="New pipeline per week"
          help="pipeline.weekly_new"
          categories={report.weekly_new.map((w) => formatDay(w.week_start, today))}
          series={[{ key: "value", label: "New value", slot: 1, values: report.weekly_new.map((w) => w.value) }]}
          extra={(i) => deals(report.weekly_new[i]?.count ?? 0)}
          format={fm}
          exact={fx}
        />
        <ColumnChart
          title="Won and lost per month"
          help="pipeline.monthly"
          categories={report.monthly.map((m) => formatMonth(m.month))}
          series={[
            { key: "won", label: "Won", slot: 1, values: report.monthly.map((m) => m.won_value) },
            { key: "lost", label: "Lost", slot: 2, values: report.monthly.map((m) => m.lost_value) },
          ]}
          extra={(i) => `${formatNumber(report.monthly[i]?.won_count ?? 0)} won, ${formatNumber(report.monthly[i]?.lost_count ?? 0)} lost`}
          format={fm}
          exact={fx}
        />
        <ColumnChart
          title="Forecast by close month"
          help="pipeline.forecast"
          categories={report.forecast.map((f) => bucketLabel(f.bucket))}
          series={[
            { key: "value", label: "Value", slot: 1, values: report.forecast.map((f) => f.value) },
            { key: "weighted", label: "Weighted", slot: 2, values: report.forecast.map((f) => f.weighted) },
          ]}
          extra={(i) => deals(report.forecast[i]?.count ?? 0)}
          format={fm}
          exact={fx}
        />
      </div>

      <div className="sales-deal-lists">
        <DealTable title="Moved this week" help="pipeline.list.moved" rows={report.moved} currency={cur} dateLabel="Moved" empty="No deal changed stage this week." />
        <DealTable title="Lost recently" help="pipeline.list.lost" rows={report.lost_recent} currency={cur} dateLabel="Lost" reason empty="No deals lost in the last 30 days." />
        <DealTable title="Overdue" help="pipeline.list.overdue" rows={report.overdue} currency={cur} dateLabel="Expected close" empty="No open deal is past its close date." />
        <DealTable title="From the outreach" help="pipeline.list.from_sales" rows={report.from_sales} currency={cur} dateLabel="Opened" empty="No deal has come from the outreach yet." />
      </div>
    </>
  );
}

type Load = { kind: "loading" } | { kind: "error"; detail: string } | { kind: "ok"; report: PipelineReport };

export function PipelineScreen() {
  const { toast, today } = useSales();
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  const fetchReport = useCallback(
    async (refresh: boolean) => {
      try {
        const report = await salesApi.pipeline(refresh);
        setLoad({ kind: "ok", report });
      } catch (e) {
        const detail = e instanceof Error ? `The pipeline report could not be loaded (${e.message.replace(/\.$/, "")}). Try Refresh in a minute.` : "The pipeline report could not be loaded. Try Refresh in a minute.";
        setLoad((prev) => (prev.kind === "ok" ? prev : { kind: "error", detail }));
        toast({ text: detail, tone: "error" });
      }
    },
    [toast],
  );
  useEffect(() => {
    void fetchReport(false);
  }, [fetchReport]);

  return (
    <div className="sales-page" data-fb="pipeline">
      <div className="sales-filters" data-fb="pipeline.filters">
        <h1 className="sales-h2">Pipeline</h1>
        <HelpTip id="nav.pipeline" className="help-screen" />
        <span className="sales-filters-end">
          {load.kind === "ok" && (
            <span className="sales-muted">Updated {formatDateTime(load.report.generated_at, today)}</span>
          )}
          <AsyncButton onClick={() => fetchReport(true)} pendingText="Refreshing…">
            Refresh
          </AsyncButton>
          <HelpTip id="pipeline.refresh" />
        </span>
      </div>
      {load.kind === "loading" && <p className="sales-muted">Loading the report…</p>}
      {load.kind === "error" && <Empty>{load.detail}</Empty>}
      {load.kind === "ok" && <PipelineView report={load.report} />}
    </div>
  );
}
