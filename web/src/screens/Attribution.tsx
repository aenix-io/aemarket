// Attribution: which channel, sequence, campaign, article or form brought
// the meetings, leads and deals of a period, by the first or the last touch.
// Every figure is the server's (GET /api/attribution, pkg/sales/attribution.go).

import { useEffect, useMemo, useState } from "react";

import { salesApi } from "../api";
import { Empty, Segmented } from "../components";
import { Link, useSales } from "../context";
import { crmHref, personHref } from "../routes";
import type { AttrOutcome, AttrRow, AttributionReport, AttrTouch } from "../types";
import { formatDay, formatMoneyCompact } from "../ui/format";

type Period = "30" | "90" | "quarter" | "year";

const PERIODS: readonly { value: Period; label: string }[] = [
  { value: "30", label: "Last 30 days" },
  { value: "90", label: "Last 90 days" },
  { value: "quarter", label: "This quarter" },
  { value: "year", label: "This year" },
];

/** periodRange: the first and the last day of a period ending today. */
export function periodRange(p: Period, today: string): [string, string] {
  const [y, m, d] = today.split("-").map(Number);
  const day = (dt: Date) => dt.toISOString().slice(0, 10);
  switch (p) {
    case "quarter":
      return [day(new Date(Date.UTC(y, Math.floor((m - 1) / 3) * 3, 1))), today];
    case "year":
      return [`${y}-01-01`, today];
    default:
      return [day(new Date(Date.UTC(y, m - 1, d - Number(p) + 1))), today];
  }
}

/** touchWords: a credited touch in words: the channel and what of it. */
export function touchWords(t: AttrTouch): string {
  return t.detail ? `${t.channel}: ${t.detail}` : t.channel;
}

const KIND_LABEL: Record<AttrOutcome["kind"], string> = { meeting: "Meeting", lead: "Lead", deal: "Deal" };

function RowsTable({ caption, rows, currency, detail }: { caption: string; rows: readonly AttrRow[]; currency: string; detail?: boolean }) {
  return (
    <div className="sales-table-wrap">
      <table className="sales-table sales-attr-table">
        <caption>{caption}</caption>
        <thead>
          <tr>
            <th scope="col">Channel</th>
            {detail && <th scope="col">Sequence, campaign, article or form</th>}
            <th scope="col">Meetings</th>
            <th scope="col">Leads</th>
            <th scope="col">Deals</th>
            <th scope="col">Pipeline created</th>
            <th scope="col">Won</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={`${r.channel}|${r.detail ?? ""}`}>
              <th scope="row">{r.channel}</th>
              {detail && <td>{r.detail || <span className="sales-muted">—</span>}</td>}
              <td>{r.meetings}</td>
              <td>{r.leads}</td>
              <td>{r.deals}</td>
              <td>{formatMoneyCompact(r.pipeline, currency)}</td>
              <td>{formatMoneyCompact(r.won, currency)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function OutcomeTitle({ o }: { o: AttrOutcome }) {
  if (o.deal_id) {
    return <Link href={crmHref("deals", o.deal_id)}>{o.title}</Link>;
  }
  if (o.person_id) {
    return <Link href={personHref(o.person_id)}>{o.title}</Link>;
  }
  return <>{o.title}</>;
}

export function AttributionScreen() {
  const { today } = useSales();
  const [period, setPeriod] = useState<Period>("90");
  const [by, setBy] = useState<"first" | "last">("first");
  const [kind, setKind] = useState<"all" | AttrOutcome["kind"]>("all");
  const [rep, setRep] = useState<AttributionReport | null>(null);
  const [error, setError] = useState("");
  const [from, to] = useMemo(() => periodRange(period, today), [period, today]);
  useEffect(() => {
    let live = true;
    setError("");
    salesApi
      .attribution(from, to, by)
      .then((r) => live && setRep(r))
      .catch((e: unknown) => live && setError(e instanceof Error ? e.message : String(e)));
    return () => {
      live = false;
    };
  }, [from, to, by]);
  const shown = (rep?.outcomes ?? []).filter((o) => kind === "all" || o.kind === kind);
  return (
    <div className="sales-page sales-attribution" data-fb="attribution">
      <div className="sales-filters">
        <Segmented label="Period" value={period} options={PERIODS} onChange={setPeriod} />
        <Segmented
          label="Credit"
          value={by}
          options={[
            { value: "first", label: "First touch" },
            { value: "last", label: "Last touch" },
          ]}
          onChange={setBy}
        />
        <span className="sales-muted">
          {formatDay(from, today, { year: true })} – {formatDay(to, today, { year: true })}
        </span>
      </div>
      {error && (
        <p className="sales-pb-problem" role="alert">
          The report did not load: {error}. Reload the page to try again.
        </p>
      )}
      {!rep && !error && <p className="sales-muted">Counting…</p>}
      {rep && (
        <>
          <div className="sales-tiles">
            {[
              ["Meetings", String(rep.totals.meetings)],
              ["Leads", String(rep.totals.leads)],
              ["Deals", String(rep.totals.deals)],
              ["Pipeline created", formatMoneyCompact(rep.totals.pipeline, rep.currency)],
              ["Won", formatMoneyCompact(rep.totals.won, rep.currency)],
            ].map(([label, value]) => (
              <div className="sales-tile" key={label}>
                <span className="sales-tile-label">{label}</span>
                <span className="sales-tile-value">{value}</span>
              </div>
            ))}
          </div>
          {rep.outcomes.length === 0 ? (
            <Empty>No meeting, lead or deal in this period.</Empty>
          ) : (
            <>
              <RowsTable caption={`By channel, credited to the ${by} touch`} rows={rep.channels} currency={rep.currency} />
              <RowsTable caption="By sequence, campaign, article and form" rows={rep.details} currency={rep.currency} detail />
              <section aria-label="Meetings and deals">
                <div className="sales-filters">
                  <h2 className="sales-h3">Each meeting and deal</h2>
                  <Segmented
                    label="Show"
                    value={kind}
                    options={[
                      { value: "all", label: "All" },
                      { value: "meeting", label: "Meetings" },
                      { value: "lead", label: "Leads" },
                      { value: "deal", label: "Deals" },
                    ]}
                    onChange={setKind}
                  />
                </div>
                <div className="sales-table-wrap">
                  <table className="sales-table sales-attr-table">
                    <thead>
                      <tr>
                        <th scope="col">Day</th>
                        <th scope="col">What</th>
                        <th scope="col">Who or which deal</th>
                        <th scope="col">First touch</th>
                        <th scope="col">Last touch</th>
                        <th scope="col">Amount</th>
                      </tr>
                    </thead>
                    <tbody>
                      {shown.slice(0, 300).map((o) => (
                        <tr key={`${o.kind}-${o.deal_id ?? o.person_id}-${o.at}`}>
                          <td>{formatDay(o.at, today)}</td>
                          <td>
                            {KIND_LABEL[o.kind]}
                            {o.status && o.kind === "deal" && o.status !== "open" && <span className="sales-muted"> · {o.status}</span>}
                          </td>
                          <td>
                            <OutcomeTitle o={o} />
                          </td>
                          <td>
                            {touchWords(o.first)}
                            {o.first.at && <div className="sales-muted">{formatDay(o.first.at, today)}</div>}
                          </td>
                          <td>
                            {touchWords(o.last)}
                            {o.touches > 1 && <div className="sales-muted">{o.touches} touches in all</div>}
                          </td>
                          <td>{o.kind === "meeting" ? "—" : formatMoneyCompact(o.amount, rep.currency)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
                {shown.length > 300 && <p className="sales-muted">The newest 300 of {shown.length} are listed.</p>}
              </section>
            </>
          )}
        </>
      )}
    </div>
  );
}
