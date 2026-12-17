// Events: every event we care about — ours, and the conferences,
// exhibitions, meetups and webinars of others — the upcoming ones by month,
// each with our role, the call for papers and who of ours is there; the
// past ones folded away.

import { useEffect, useState } from "react";

import { salesApi } from "../api";
import { Chip, ConfirmButton, Empty, ExternalLink } from "../components";
import { Link, useSales } from "../context";
import { attendees, byMonth, cfpLeft, eventDates, eventKind, filterEvents, splitEvents, type Attendee } from "../events";
import { monthLabel } from "../format";
import { EventForm } from "../forms";
import { HelpLegend, HelpTip } from "../HelpTip";
import { EVENT_KINDS, EVENT_REGIONS, EVENT_ROLES, eventKindLabel, eventRegionLabel, eventRoleLabel, presenceLabel } from "../kinds";
import { companyHref, personHref } from "../routes";
import { deadlineText } from "../SignalParts";
import { deadlineTone } from "../tables";
import type { SalesEvent } from "../types";
import { formatDay } from "../ui/format";

function Who({ list, kind }: { list: Attendee[]; kind: "company" | "person" }) {
  const { companies, people } = useSales();
  return (
    <>
      {list.map((a) => {
        const name = kind === "company" ? companies.get(a.id)?.name : people.get(a.id)?.name;
        if (!name) {
          return null;
        }
        return (
          <Link key={a.id} href={kind === "company" ? companyHref(a.id) : personHref(a.id)} className="sales-person-chip">
            <span className="sales-strong">{name}</span>
            {a.presence && <span className="sales-muted"> · {presenceLabel(a.presence).toLowerCase()}</span>}
          </Link>
        );
      })}
    </>
  );
}

function EventRow({ e, marked, onEdit }: { e: SalesEvent; marked: boolean; onEdit: (e: SalesEvent) => void }) {
  const { state, canWrite, run, today } = useSales();
  const who = attendees(e, state.signals);
  const left = cfpLeft(e, today);
  return (
    <li id={`event-${e.id}`} className={`sales-event-row${marked ? " sales-event-marked" : ""}`} data-fb="events.row">
      <div className="sales-event-line">
        <span className="sales-event-date">{eventDates(e)}</span>
        <span className="sales-strong">{e.url ? <ExternalLink href={e.url}>{e.name}</ExternalLink> : e.name}</span>
        <Chip>{eventKindLabel(eventKind(e))}</Chip>
        {e.role && <Chip>{eventRoleLabel(e.role)}</Chip>}
        {(e.location || e.region) && <span className="sales-muted">{[e.location, e.region && eventRegionLabel(e.region)].filter(Boolean).join(" · ")}</span>}
        {e.cost && <span className="sales-muted">{e.cost}</span>}
        {canWrite && (
          <span className="sales-feed-actions">
            <button type="button" className="sales-icon-btn" onClick={() => onEdit(e)} title="Edit event" aria-label="Edit event">
              ✎
            </button>
            <ConfirmButton label="×" title="Delete event" onConfirm={() => run(() => salesApi.deleteEvent(e.id))} />
          </span>
        )}
      </div>
      {e.cfp_deadline && left !== undefined && (
        <div className={`sales-deadline sales-deadline-${deadlineTone(left)}`}>
          CFP {deadlineText(left)} ({formatDay(e.cfp_deadline, today)})
          {e.cfp_url && left >= 0 && (
            <>
              {" "}
              <ExternalLink href={e.cfp_url}>Submit</ExternalLink>
            </>
          )}
        </div>
      )}
      {(who.companies.length > 0 || who.people.length > 0) && (
        <div className="sales-event-who" aria-label="Ours there">
          <Who list={who.companies} kind="company" />
          <Who list={who.people} kind="person" />
        </div>
      )}
      {e.topics && e.topics.length > 0 && <div className="sales-muted">{e.topics.join(", ")}</div>}
      {e.notes && <p className="sales-feed-summary">{e.notes}</p>}
    </li>
  );
}

function Filter({
  label,
  help,
  value,
  options,
  onChange,
}: {
  label: string;
  help: string;
  value: string;
  options: readonly { value: string; label: string }[];
  onChange: (v: string) => void;
}) {
  return (
    <>
      <select aria-label={label} value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">{label}: any</option>
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
      <HelpTip id={help} />
    </>
  );
}

export function EventsScreen() {
  const { state, route, setQuery, canWrite, today } = useSales();
  const q = route.query;
  const [editing, setEditing] = useState<null | "new" | SalesEvent>(null);
  const { upcoming, past } = splitEvents(filterEvents(state.events, q), today);
  const marked = q.e ?? "";
  const pastOpen = q.past === "open" || past.some((e) => e.id === marked);

  useEffect(() => {
    if (marked) {
      document.getElementById(`event-${marked}`)?.scrollIntoView({ block: "center" });
    }
  }, [marked]);

  return (
    <div className="sales-page" data-fb="events">
      <div className="sales-filters" data-fb="events.filters">
        <HelpTip id="nav.events" className="help-screen" />
        <Filter label="Kind" help="events.kind" value={q.kind ?? ""} options={EVENT_KINDS.map((k) => ({ value: k, label: eventKindLabel(k) }))} onChange={(v) => setQuery({ kind: v })} />
        <Filter label="Our role" help="events.role" value={q.role ?? ""} options={EVENT_ROLES.map((r) => ({ value: r, label: eventRoleLabel(r) }))} onChange={(v) => setQuery({ role: v })} />
        <Filter label="Region" help="events.region" value={q.region ?? ""} options={EVENT_REGIONS.map((r) => ({ value: r, label: eventRegionLabel(r) }))} onChange={(v) => setQuery({ region: v })} />
        <span className="sales-filters-end">
          <Chip>{upcoming.length} upcoming</Chip>
          {canWrite && (
            <button type="button" className="btn btn-primary" onClick={() => setEditing("new")}>
              Add event
            </button>
          )}
          <HelpTip id="events.add" />
        </span>
      </div>

      <HelpLegend
        fb="events.legend"
        items={[
          { id: "events.row.cfp", label: "Call for papers" },
          { id: "events.row.presence", label: "Ours there" },
        ]}
      />
      {upcoming.length === 0 ? (
        <Empty>{state.events.length === 0 ? "No events on record yet." : "No upcoming events match these filters."}</Empty>
      ) : (
        byMonth(upcoming).map((g) => (
          <section key={g.month} className="sales-section" aria-label={monthLabel(g.month)} data-fb="events.month">
            <h2 className="sales-h2">{monthLabel(g.month)}</h2>
            <ul className="sales-event-list">
              {g.events.map((e) => (
                <EventRow key={e.id} e={e} marked={e.id === marked} onEdit={setEditing} />
              ))}
            </ul>
          </section>
        ))
      )}

      {past.length > 0 && (
        <section className="sales-section" aria-label="Past" data-fb="events.past">
          <h2 className="sales-act-head">
            <button type="button" aria-expanded={pastOpen} onClick={() => setQuery({ past: pastOpen ? "" : "open" })}>
              <span className="sales-act-caret" aria-hidden="true">
                {pastOpen ? "▾" : "▸"}
              </span>
              Past <span className="sales-count">{past.length}</span>
            </button>
            <HelpTip id="events.past" />
          </h2>
          {pastOpen && (
            <ul className="sales-event-list sales-event-past">
              {past.map((e) => (
                <EventRow key={e.id} e={e} marked={e.id === marked} onEdit={setEditing} />
              ))}
            </ul>
          )}
        </section>
      )}

      {editing && <EventForm event={editing === "new" ? undefined : editing} onClose={() => setEditing(null)} />}
    </div>
  );
}
