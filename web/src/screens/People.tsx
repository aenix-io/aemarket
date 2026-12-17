// People: everyone tracked, filtered and sorted; and Alumni, the people who
// left a tracked company and stay with us.

import { useState } from "react";

import {
  AttentionMark,
  Chip,
  DataTable,
  Empty,
  LinkedInIcon,
  Quiet,
  RelDate,
  StageChip,
  TouchCount,
  useSort,
  type Column,
} from "../components";
import { Link, useSales } from "../context";
import { absoluteDate } from "../format";
import { PersonForm } from "../forms";
import { HelpTip } from "../HelpTip";
import { CategoryBar, useCategory } from "../category";
import { PERSON_STAGES, ROLES, kindLabel, roleLabel, segmentLabel, stageLabel } from "../kinds";
import { snoozeLine } from "../prep";
import { QuickLog } from "../QuickLog";
import { companyHref, personHref, routeHref } from "../routes";
import { companyName, filterPeople, lastLeft, pageParam, personSortValue, sortRows } from "../tables";
import type { Person } from "../types";
import { AttentionFilter, Toggle } from "./Companies";
import { datesInText, formatMonth } from "../ui/format";

function CompanyCell({ p }: { p: Person }) {
  const { companies } = useSales();
  const co = p.company_id ? companies.get(p.company_id) : undefined;
  if (co) {
    return <Link href={companyHref(co.id)}>{co.name}</Link>;
  }
  return <span className="sales-muted">{p.employer ?? "—"}</span>;
}

function LastTouchCell({ p }: { p: Person }) {
  if (!p.last_touch) {
    return <span className="sales-muted">—</span>;
  }
  return (
    <span title={kindLabel(p.last_touch.kind)}>
      <RelDate at={p.last_touch.at} />
      {p.last_touch.by && <span className="sales-muted"> · {p.last_touch.by}</span>}
    </span>
  );
}

/** PEOPLE_PAGE: the rows People draws at once; the whole list (thousands) made the page slow and its checks time out. */
export const PEOPLE_PAGE = 100;

export function PeopleScreen() {
  const { state, companies, route, setQuery: setRoute, canWrite, openPanel } = useSales();
  const q = route.query;
  // A new filter starts again from the first page.
  const setQuery = (patch: Record<string, string | undefined>) => setRoute({ ...patch, page: "" });
  const sort = useSort("name");
  const [adding, setAdding] = useState(false);
  const [cat, setCat] = useCategory(false);
  // The excluded are in no list unless asked for, like the alumni.
  const pool = q.excluded === "1" ? [...state.people, ...state.excluded_people] : state.people;
  const rows = filterPeople(pool, companies, { ...q, segment: cat });
  const counts = Object.fromEntries(state.segments.map((x) => [x.id, state.people.filter((p) => !p.alumni && p.category === x.id).length]));
  const sv = (key: string) => (p: Person) => personSortValue(p, key, companies);

  const columns: Column<Person>[] = [
    {
      key: "name",
      label: "Name",
      sort: sv("name"),
      render: (p) => (
        <>
          <Link href={personHref(p.id)} className="sales-strong">
            {p.name}
          </Link>
          {p.excluded && <Chip title={p.excluded.note}>Excluded</Chip>}
          {!p.excluded && p.snoozed_now && <Chip title={snoozeLine(p, state.today.date)}>Snoozed</Chip>}
        </>
      ),
    },
    { key: "company", label: "Company", sort: sv("company"), render: (p) => <CompanyCell p={p} /> },
    { key: "title", label: "Title", title: (p) => p.title, className: "sales-ellipsis", sort: sv("title"), render: (p) => <span title={p.title}>{p.title}</span> },
    { key: "role", help: "people.col.role", label: "Role", sort: sv("role"), render: (p) => roleLabel(p.role) },
    { key: "stage", help: "people.col.stage", label: "Stage", sort: sv("stage"), render: (p) => <StageChip stage={p.stage} /> },
    { key: "attention", help: "people.col.attention", label: "Attention", sort: sv("attention"), render: (p) => <AttentionMark attention={p.attention} /> },
    { key: "warmth", help: "people.col.warmth", label: "Warmth", numeric: true, sort: sv("warmth"), render: (p) => <span title="Our relationship, 0–100">{Math.round(p.warmth)}</span> },
    { key: "interest", help: "people.col.interest", label: "Interest", numeric: true, sort: sv("interest"), render: (p) => <span title="Their public interest, 0–100">{Math.round(p.interest)}</span> },
    {
      key: "touches", help: "people.col.touches",
      label: "Ours / theirs",
      numeric: true,
      sort: sv("touches"),
      render: (p) => <TouchCount ours={p.our_touches} theirs={p.their_reactions} />,
    },
    { key: "last", help: "people.col.last", label: "Last touch", sort: sv("last"), render: (p) => <LastTouchCell p={p} /> },
    { key: "quiet", help: "people.col.quiet", label: "Days quiet", numeric: true, sort: sv("quiet"), render: (p) => <Quiet days={p.quiet_days} /> },
    { key: "next", help: "people.col.next", label: "Next step", className: "sales-next", sort: sv("next"), render: (p) => datesInText(p.next_step) },
    {
      key: "act", help: "people.col.act",
      label: "",
      className: "sales-actions",
      render: (p) => (
        <>
          <QuickLog personId={p.id} companyId={p.company_id} name={p.name} />
          <LinkedInIcon href={p.linkedin} />
        </>
      ),
    },
  ];

  return (
    <div className="sales-page">
      <CategoryBar value={cat} onChange={(value) => { setCat(value); setRoute({ page: "" }); }} counts={counts} />
      <div className="sales-filters" data-fb="people.filters">
        <HelpTip id="nav.people" className="help-screen" />
        <select aria-label="Stage" value={q.stage ?? ""} onChange={(e) => setQuery({ stage: e.target.value })}>
          <option value="">All stages</option>
          {PERSON_STAGES.map((s) => (
            <option key={s} value={s}>
              {stageLabel(s)}
            </option>
          ))}
        </select>
        <HelpTip id="people.filter.stage" />
        <select aria-label="Role" value={q.role ?? ""} onChange={(e) => setQuery({ role: e.target.value })}>
          <option value="">All roles</option>
          {ROLES.map((r) => (
            <option key={r} value={r}>
              {roleLabel(r)}
            </option>
          ))}
        </select>
        <HelpTip id="people.filter.role" />
        <AttentionFilter value={q.attn ?? ""} of="person" onChange={(v) => setQuery({ attn: v })} />
        <HelpTip id="people.filter.attention" />
        <Toggle label="Gone quiet" help="people.filter.quiet" on={q.quiet === "1"} onChange={(on) => setQuery({ quiet: on ? "1" : "" })} />
        <Toggle label="Ready to connect" help="people.filter.ready" on={q.ready === "1"} onChange={(on) => setQuery({ ready: on ? "1" : "" })} />
        <Toggle label="Has reasons" help="people.filter.reasons" on={q.reasons === "1"} onChange={(on) => setQuery({ reasons: on ? "1" : "" })} />
        <Toggle label="Alumni" help="people.filter.alumni" on={q.alumni === "1"} onChange={(on) => setQuery({ alumni: on ? "1" : "" })} />
        <Toggle label="Excluded" help="people.toggle.excluded" on={q.excluded === "1"} onChange={(on) => setQuery({ excluded: on ? "1" : "" })} />
        <Toggle label="Snoozed" help="people.toggle.snoozed" on={q.snoozed === "1"} onChange={(on) => setQuery({ snoozed: on ? "1" : "" })} />
        <input
          type="search"
          className="sales-filter-text"
          placeholder="Name, title, company"
          aria-label="Filter by name, title or company"
          value={q.q ?? ""}
          onChange={(e) => setQuery({ q: e.target.value })}
        />
        <HelpTip id="people.filter.search" />
        <span className="sales-filters-end">
          <Chip>
            {rows.length} of {pool.length}
          </Chip>
          {canWrite && (
            <button type="button" className="btn btn-primary" onClick={() => setAdding(true)}>
              Add person
            </button>
          )}
          <HelpTip id="people.add" />
          {canWrite && (
            <Link href={routeHref({ view: "import", query: {} })} className="btn">
              Import CSV
            </Link>
          )}
        </span>
      </div>
      <DataTable
        rows={rows}
        columns={columns}
        rowKey={(p) => p.id}
        sort={{ ...sort, set: (key) => { sort.set(key); setRoute({ page: "" }); } }}
        className="sales-table-fit"
        page={{ index: pageParam(q.page), size: PEOPLE_PAGE, set: (i) => setRoute({ page: i > 0 ? String(i + 1) : "" }) }}
        onRowClick={(p) => openPanel("person", p.id)}
        empty={
          <Empty
            action={
              state.people.length === 0
                ? undefined
                : { label: "Clear filters", run: () => setQuery({ alumni: "", attn: "", excluded: "", q: "", quiet: "", ready: "", reasons: "", role: "", snoozed: "", stage: "", page: "" }) }
            }
          >
            {state.people.length === 0 ? "No people yet." : `No people in ${segmentLabel(cat)} match these filters.`}
          </Empty>
        }
      />
      {adding && <PersonForm onClose={() => setAdding(false)} />}
    </div>
  );
}

export function AlumniScreen() {
  const { state, companies, openPanel } = useSales();
  const sort = useSort("left", "desc");
  const rows = state.people.filter((p) => p.alumni);
  const sv = (key: string) => (p: Person) => personSortValue(p, key, companies);
  const columns: Column<Person>[] = [
    {
      key: "name",
      label: "Name",
      sort: sv("name"),
      render: (p) => (
        <Link href={personHref(p.id)} className="sales-strong">
          {p.name}
        </Link>
      ),
    },
    {
      key: "leftco", help: "alumni.col.leftco",
      label: "Left",
      sort: (p) => lastLeft(p)?.company_name,
      render: (p) => {
        const h = lastLeft(p);
        if (!h) {
          return <span className="sales-muted">—</span>;
        }
        return h.company_id && companies.has(h.company_id) ? (
          <Link href={companyHref(h.company_id)}>{h.company_name}</Link>
        ) : (
          h.company_name
        );
      },
    },
    {
      key: "left", help: "alumni.col.left",
      label: "When",
      sort: sv("left"),
      render: (p) => {
        const until = lastLeft(p)?.until;
        return until ? <span title={absoluteDate(until)}>{formatMonth(until)}</span> : <span className="sales-muted">—</span>;
      },
    },
    { key: "now", help: "alumni.col.now", label: "Now at", sort: (p) => companyName(p, companies), render: (p) => <CompanyCell p={p} /> },
    { key: "stage", help: "alumni.col.stage", label: "Stage", sort: sv("stage"), render: (p) => <StageChip stage={p.stage} /> },
    { key: "last", help: "alumni.col.last", label: "Last touch", sort: sv("last"), render: (p) => <LastTouchCell p={p} /> },
    { key: "quiet", help: "alumni.col.quiet", label: "Days quiet", numeric: true, sort: sv("quiet"), render: (p) => <Quiet days={p.quiet_days} /> },
    {
      key: "act",
      label: "",
      className: "sales-actions",
      render: (p) => (
        <>
          <QuickLog personId={p.id} companyId={p.company_id} name={p.name} />
          <LinkedInIcon href={p.linkedin} />
        </>
      ),
    },
  ];
  return (
    <div className="sales-page">
      <div className="sales-filters" data-fb="alumni.filters">
        <HelpTip id="nav.alumni" className="help-screen" />
        <span className="sales-filters-end">
          <Chip>{rows.length} alumni</Chip>
        </span>
      </div>
      <DataTable
        rows={sortRows(rows, sv("name"), "asc")}
        columns={columns}
        rowKey={(p) => p.id}
        sort={sort}
        onRowClick={(p) => openPanel("person", p.id)}
        empty={<Empty>Nobody has left a tracked company yet.</Empty>}
      />
    </div>
  );
}
