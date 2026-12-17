// Signals: the market signals, public appearances and tenders, the most
// urgent first (act now, worth a touch, background), the newest within; or
// by date alone. Each row names its company and the person it is tied to.

import { Icon } from "../ui/icons";
import { restoreDeleted } from "../crm/opsApi";
import { usePendingDeletes, useToast } from "../ui/Toast";
import { useMemo, useState } from "react";

import { salesApi } from "../api";
import { Chip, Empty, ExternalLink, RelDate, Segmented } from "../components";
import { Link, useSales } from "../context";
import { SignalForm } from "../forms";
import { HelpLegend, HelpTip } from "../HelpTip";
import { SIGNAL_CATEGORIES, categoryLabel, urgencyLabel, urgencyOf } from "../kinds";
import { companyHref } from "../routes";
import { AddBuyer, EventPresence, SignalPerson, TenderFacts, UrgencyMark } from "../SignalParts";
import { filterSignals, urgencyCounts } from "../tables";
import type { Signal } from "../types";
import { Toggle } from "./Companies";

type PeriodValue = "7" | "30" | "90" | "all";
type UrgencyValue = "all" | "3" | "2" | "1";

function SignalRow({ s, onEdit }: { s: Signal; onEdit: (s: Signal) => void }) {
  const { companies, canWrite, run } = useSales();
  const toast = useToast();
  const co = s.company_id ? companies.get(s.company_id) : undefined;
  return (
    <li className={`sales-feed-item sales-urg-row-${urgencyOf(s)}`}>
      <div className="sales-feed-meta">
        <UrgencyMark signal={s} />
        <RelDate at={s.at} />
        {co && (
          <Link href={companyHref(co.id)} className="sales-strong">
            {co.name}
          </Link>
        )}
        <SignalPerson signal={s} />
        <Chip>{categoryLabel(s.category)}</Chip>
        {s.category === "appearance" && (s.format || s.venue) && (
          <span className="sales-muted">{[s.format, s.venue].filter(Boolean).join(" · ")}</span>
        )}
        <span className="sales-muted">{s.source === "agent" ? "agent" : (s.by ?? "manual")}</span>
        {canWrite && (
          <span className="sales-feed-actions">
            <button type="button" className="sales-icon-btn" onClick={() => onEdit(s)} title="Edit signal" aria-label="Edit signal">
              ✎
            </button>
            <button
              type="button"
              className="sales-icon-btn"
              title="Delete signal"
              aria-label="Delete signal"
              onClick={() =>
                toast.remove({
                  name: `Signal “${s.title}”`,
                  key: `signal:${s.id}`,
                  hide: () => {},
                  restore: () => {},
                  commit: () => salesApi.deleteSignal(s.id).then(() => run(async () => undefined)),
                  serverUndo: () => restoreDeleted("signal", s.id).then(() => run(async () => undefined)).then(() => undefined),
                })
              }
            >
              <Icon name="trash" size={14} />
            </button>
          </span>
        )}
      </div>
      <div className="sales-feed-title">
        {s.event_id ? <EventPresence signal={s} /> : s.url ? <ExternalLink href={s.url}>{s.title}</ExternalLink> : s.title}
      </div>
      {s.category === "tender" && (
        <div className="sales-feed-tender">
          <TenderFacts signal={s} />
          <AddBuyer signal={s} />
        </div>
      )}
      {s.summary && <p className="sales-feed-summary">{s.summary}</p>}
    </li>
  );
}

export function SignalsScreen() {
  const { state, route, setQuery, canWrite, today } = useSales();
  const q = route.query;
  const [editing, setEditing] = useState<null | "new" | Signal>(null);
  const period = (["7", "30", "90"].includes(q.period) ? q.period : "all") as PeriodValue;
  const urgency = (["3", "2", "1"].includes(q.u) ? q.u : "all") as UrgencyValue;
  const filters = { ...q, period: period === "all" ? "" : period, u: urgency === "all" ? "" : urgency };
  const gone = usePendingDeletes();
  const rows = filterSignals(state.signals, filters, today).filter((s) => !gone.has(`signal:${s.id}`));
  const counts = urgencyCounts(state.signals, filters, today);
  const companyList = useMemo(() => [...state.companies].sort((a, b) => a.name.localeCompare(b.name)), [state.companies]);

  return (
    <div className="sales-page" data-fb="signals">
      <div className="sales-filters" data-fb="signals.filters">
        <HelpTip id="nav.signals" className="help-screen" />
        <Segmented<UrgencyValue>
          label="Urgency"
          value={urgency}
          onChange={(v) => setQuery({ u: v === "all" ? "" : v })}
          options={[
            { value: "all", label: `All ${counts["0"]}` },
            { value: "3", label: `${urgencyLabel(3)} ${counts["3"]}` },
            { value: "2", label: `${urgencyLabel(2)} ${counts["2"]}` },
            { value: "1", label: `${urgencyLabel(1)} ${counts["1"]}` },
          ]}
        />
        <HelpTip id="signals.urgency" />
        <Segmented<PeriodValue>
          label="Period"
          value={period}
          onChange={(v) => setQuery({ period: v === "all" ? "" : v })}
          options={[
            { value: "7", label: "7 d" },
            { value: "30", label: "30 d" },
            { value: "90", label: "90 d" },
            { value: "all", label: "All" },
          ]}
        />
        <HelpTip id="signals.period" />
        <select aria-label="Category" value={q.category ?? ""} onChange={(e) => setQuery({ category: e.target.value })}>
          <option value="">All categories</option>
          {SIGNAL_CATEGORIES.map((c) => (
            <option key={c} value={c}>
              {c === "tender" ? "Tenders" : categoryLabel(c)}
            </option>
          ))}
        </select>
        <HelpTip id="signals.category" />
        <select aria-label="Company" value={q.company ?? ""} onChange={(e) => setQuery({ company: e.target.value })}>
          <option value="">All companies</option>
          {companyList.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
        <HelpTip id="signals.company" />
        <Toggle label="Appearances only" help="signals.filter.appearances" on={q.appearances === "1"} onChange={(on) => setQuery({ appearances: on ? "1" : "" })} />
        <Toggle label="At events" help="signals.filter.at_events" on={q.events === "1"} onChange={(on) => setQuery({ events: on ? "1" : "" })} />
        <Toggle label="By date only" help="signals.filter.by_date" on={q.sort === "date"} onChange={(on) => setQuery({ sort: on ? "date" : "" })} />
        <span className="sales-filters-end">
          <Chip>{rows.length} signals</Chip>
          {canWrite && (
            <button type="button" className="btn btn-primary" onClick={() => setEditing("new")}>
              Add signal
            </button>
          )}
          <HelpTip id="signals.add" />
        </span>
      </div>

      <HelpLegend
        fb="signals.legend"
        items={[
          { id: "signals.row.person", label: "Person" },
          { id: "signals.row.event", label: "At an event" },
          { id: "signals.row.tender", label: "Tender" },
          { id: "signals.row.source", label: "Source" },
        ]}
      />
      {rows.length === 0 ? (
        <Empty>{state.signals.length === 0 ? "No signals recorded yet." : "No signals match these filters."}</Empty>
      ) : (
        <ol className="sales-feed" data-fb="signals.feed">
          {rows.map((s) => (
            <SignalRow key={s.id} s={s} onEdit={setEditing} />
          ))}
        </ol>
      )}

      {editing && <SignalForm signal={editing === "new" ? undefined : editing} companyId={q.company} onClose={() => setEditing(null)} />}
    </div>
  );
}
