// Companies: every target company with its stage, people, last touch and the
// two weekly passes; filters in the query string.

import { useMemo, useState } from "react";

import { AttentionMark, Chip, DataTable, Empty, Quiet, RelDate, StageChip, useSort, type Column } from "../components";
import { Link, useSales } from "../context";
import { CompanyForm } from "../forms";
import { HelpTip } from "../HelpTip";
import { CategoryBar, useCategory } from "../category";
import { attentionLabel, COMPANY_ATTENTION, COMPANY_STAGES, PERSON_ATTENTION, kindLabel, segmentLabel, stageLabel } from "../kinds";
import { companyHref, routeHref } from "../routes";
import { companySortValue, filterCompanies } from "../tables";
import type { Company } from "../types";
import { count } from "../ui/format";

export function Toggle({ label, on, onChange, help }: { label: string; on: boolean; onChange: (on: boolean) => void; help?: string }) {
  return (
    <label className="sales-toggle">
      <input type="checkbox" checked={on} onChange={(e) => onChange(e.target.checked)} />
      {label}
      {help && <HelpTip id={help} />}
    </label>
  );
}

/** The attention filter: "" everything, "any" anything wanted, or one code. */
export function AttentionFilter({ value, of, onChange }: { value: string; of: "person" | "company"; onChange: (v: string) => void }) {
  const codes = of === "company" ? COMPANY_ATTENTION : PERSON_ATTENTION;
  return (
    <select aria-label="Attention" value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="">Any attention state</option>
      <option value="any">Needs attention</option>
      {codes.map((c) => (
        <option key={c} value={c}>
          {attentionLabel(c, of)}
        </option>
      ))}
    </select>
  );
}

export function CompaniesScreen() {
  const { state, route, setQuery, canWrite, openPanel } = useSales();
  const q = route.query;
  const [cat, setCat] = useCategory(false);
  const sort = useSort("name");
  const [adding, setAdding] = useState(false);
  const stale = state.settings.stale_days;
  const owners = useMemo(
    () => [...new Set(state.companies.map((c) => c.owner).filter((o): o is string => !!o))].sort(),
    [state.companies],
  );
  const rows = useMemo(() => filterCompanies(state.companies, { ...q, segment: cat }, stale), [state.companies, q, cat, stale]);
  const counts = useMemo(
    () => Object.fromEntries(state.segments.map((x) => [x.id, state.companies.filter((c) => c.segment === x.id).length])),
    [state.segments, state.companies],
  );

  const columns: Column<Company>[] = [
    {
      key: "name",
      label: "Company",
      title: (c) => c.name,
      sort: (c) => companySortValue(c, "name"),
      render: (c) => (
        <Link href={companyHref(c.id)} className="sales-strong" title={c.name}>
          {c.name}
        </Link>
      ),
    },
    {
      key: "attention", help: "companies.col.attention",
      label: "Attention",
      sort: (c) => companySortValue(c, "attention"),
      render: (c) => <AttentionMark attention={c.attention} of="company" />,
    },
    { key: "stage", help: "companies.col.stage", label: "Stage", sort: (c) => companySortValue(c, "stage"), render: (c) => <StageChip stage={c.stage} of="company" /> },
    {
      key: "people", help: "companies.col.people",
      label: "People",
      numeric: true,
      sort: (c) => companySortValue(c, "people"),
      render: (c) => (
        <span title={`${c.engaged_count} engaged of ${c.people_count}`}>
          {c.engaged_count}/{c.people_count}
        </span>
      ),
    },
    {
      key: "warmth", help: "companies.col.warmth",
      label: "Warmth",
      numeric: true,
      sort: (c) => companySortValue(c, "warmth"),
      render: (c) => <span title="Our relationship, 0–100">{Math.round(c.warmth)}</span>,
    },
    {
      key: "interest", help: "companies.col.interest",
      label: "Interest",
      numeric: true,
      sort: (c) => companySortValue(c, "interest"),
      render: (c) => <span title="Their public interest, 0–100">{Math.round(c.interest)}</span>,
    },
    {
      key: "coverage", help: "companies.col.coverage",
      label: "Coverage",
      numeric: true,
      sort: (c) => companySortValue(c, "coverage"),
      render: (c) => (
        <span title={`${c.covered} of ${count(c.coverage_target, "person")} engaged`} className={c.attention.includes("coverage") ? "sales-quiet-stale" : undefined}>
          {c.covered}/{c.coverage_target}
        </span>
      ),
    },
    {
      key: "last", help: "companies.col.last",
      label: "Last touch",
      sort: (c) => companySortValue(c, "last"),
      render: (c) =>
        c.last_touch ? (
          <span className="sales-last">
            <RelDate at={c.last_touch.at} />
            <span className="sales-muted">
              {" "}
              · {c.last_touch.by ?? "?"} · {kindLabel(c.last_touch.kind)}
            </span>
          </span>
        ) : (
          <span className="sales-muted">—</span>
        ),
    },
    { key: "quiet", help: "companies.col.quiet", label: "Quiet", numeric: true, sort: (c) => companySortValue(c, "quiet"), render: (c) => <Quiet days={c.quiet_days} /> },
    {
      key: "signal", help: "companies.col.signal",
      label: "Latest signal",
      title: (c) => c.last_signal ? `${c.last_signal.at} · ${c.last_signal.title}` : "—",
      className: "sales-ellipsis",
      sort: (c) => companySortValue(c, "signal"),
      render: (c) =>
        c.last_signal ? (
          <span title={c.last_signal.title}>
            <RelDate at={c.last_signal.at} /> <span className="sales-muted">· {c.last_signal.title}</span>
          </span>
        ) : (
          <span className="sales-muted">—</span>
        ),
    },
    { key: "research", help: "companies.col.research", label: "Research", sort: (c) => companySortValue(c, "research"), render: (c) => <RelDate at={c.researched_at} /> },
    {
      key: "people_pass", help: "companies.col.people_pass",
      label: "People pass",
      sort: (c) => companySortValue(c, "people_pass"),
      render: (c) => <RelDate at={c.people_checked_at} />,
    },
  ];

  const filtered = Object.keys(q).some((k) => k !== "sort" && k !== "dir" && k !== "cat" && k !== "panel");
  return (
    <div className="sales-page">
      <CategoryBar value={cat} onChange={setCat} counts={counts} />
      <div className="sales-filters" data-fb="companies.filters">
        <HelpTip id="nav.companies" className="help-screen" />
        <select aria-label="Stage" value={q.stage ?? ""} onChange={(e) => setQuery({ stage: e.target.value })}>
          <option value="">All stages</option>
          {COMPANY_STAGES.map((s) => (
            <option key={s} value={s}>
              {stageLabel(s)}
            </option>
          ))}
        </select>
        <HelpTip id="companies.filter.stage" />
        <select aria-label="Owner" value={q.owner ?? ""} onChange={(e) => setQuery({ owner: e.target.value })}>
          <option value="">All owners</option>
          {owners.map((o) => (
            <option key={o} value={o}>
              {o}
            </option>
          ))}
        </select>
        <HelpTip id="companies.filter.owner" />
        <AttentionFilter value={q.attn ?? ""} of="company" onChange={(v) => setQuery({ attn: v })} />
        <HelpTip id="companies.filter.attention" />
        <Toggle label="Due today" help="companies.filter.due" on={q.due === "1"} onChange={(on) => setQuery({ due: on ? "1" : "" })} />
        <Toggle label={`Gone quiet for ${stale}+ days`} help="companies.filter.quiet" on={q.quiet === "1"} onChange={(on) => setQuery({ quiet: on ? "1" : "" })} />
        <input
          type="search"
          className="sales-filter-text"
          placeholder="Name or domain"
          aria-label="Filter by name or domain"
          value={q.q ?? ""}
          onChange={(e) => setQuery({ q: e.target.value })}
        />
        <HelpTip id="companies.filter.search" />
        <span className="sales-filters-end">
          <Chip>
            {rows.length} of {state.companies.length}
          </Chip>
          {canWrite && (
            <button type="button" className="btn btn-primary" onClick={() => setAdding(true)}>
              Add company
            </button>
          )}
          <HelpTip id="companies.add" />
          {canWrite && (
            <Link href={routeHref({ view: "import", query: {} })} className="btn">
              Import CSV
            </Link>
          )}
        </span>
      </div>
      {state.companies.length === 0 ? (
        <div className="sales-empty-block">
          <Empty>No companies yet.</Empty>
          {canWrite && (
            <Link href={routeHref({ view: "import", query: {} })} className="btn btn-primary">
              Import from Apollo
            </Link>
          )}
        </div>
      ) : (
        <DataTable
          rows={rows}
          columns={columns}
          rowKey={(c) => c.id}
          sort={sort}
          onRowClick={(c) => openPanel("company", c.id)}
          rowClass={(c) => (c.parked ? "sales-row-dim" : undefined)}
          empty={
            <Empty action={filtered ? { label: "Clear filters", run: () => setQuery({ attn: "", due: "", owner: "", q: "", quiet: "", stage: "" }) } : undefined}>
              {filtered ? "No companies match these filters." : `No companies in ${segmentLabel(cat)}.`}
            </Empty>
          }
        />
      )}
      {adding && <CompanyForm onClose={() => setAdding(false)} />}
    </div>
  );
}
