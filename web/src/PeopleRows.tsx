// The compact people table shared by Today's batch and the company dossier.

import type { ReactNode } from "react";

import { Chip, DataTable, LinkedInIcon, Quiet, StageChip, TouchCount, type Column } from "./components";
import { Link, useSales } from "./context";
import { roleLabel, stageLabel } from "./kinds";
import { QuickLog } from "./QuickLog";
import { snoozeLine } from "./prep";
import { personHref } from "./routes";
import type { Person } from "./types";
import { count, datesInText } from "./ui/format";

export function PeopleRows({
  people,
  showRole,
  extra,
  empty,
  help,
}: {
  people: readonly Person[];
  showRole?: boolean;
  /** help: the help-key prefix of the column headers' marks ("company.people"); none without. */
  help?: string;
  extra?: (p: Person) => ReactNode;
  empty?: ReactNode;
}) {
  const { navigate, state } = useSales();
  const columns: Column<Person>[] = [
    {
      key: "name",
      label: "Name",
      title: (p) => p.name,
      render: (p) => (
        <>
          <Link href={personHref(p.id)} className="sales-strong" title={p.name}>
            {p.name}
          </Link>
          {p.snoozed_now && <Chip title={snoozeLine(p, state.today.date)}>Snoozed</Chip>}
        </>
      ),
    },
    { key: "title", label: "Title", title: (p) => p.title, className: "sales-ellipsis", render: (p) => <span title={p.title}>{p.title}</span> },
    ...(showRole ? [{ key: "role", label: "Role", title: (p: Person) => roleLabel(p.role), render: (p: Person) => roleLabel(p.role) }] : []),
    { key: "stage", label: "Stage", title: (p) => stageLabel(p.stage), render: (p) => <StageChip stage={p.stage} /> },
    {
      key: "touches",
      label: "Ours / theirs",
      title: (p) => `${p.our_touches} / ${p.their_reactions}`,
      numeric: true,
      render: (p) => <TouchCount ours={p.our_touches} theirs={p.their_reactions} />,
    },
    { key: "next", label: "Next step", title: (p) => datesInText(p.next_step), className: "sales-next", render: (p) => datesInText(p.next_step) },
    { key: "quiet", label: "Days quiet", title: (p) => p.quiet_days == null ? "—" : count(p.quiet_days, "day"), numeric: true, render: (p) => <Quiet days={p.quiet_days} /> },
    {
      key: "act",
      label: "",
      className: "sales-actions",
      render: (p) => (
        <>
          <QuickLog personId={p.id} companyId={p.company_id} name={p.name} />
          <LinkedInIcon href={p.linkedin} />
          {extra?.(p)}
        </>
      ),
    },
  ];
  const helped = new Set(["role", "stage", "touches", "next", "quiet", "act"]);
  const fixed = columns.map((c) => ({
    ...c,
    className: `sales-col-${c.key} ${c.className ?? ""}`.trim(),
    help: help && helped.has(c.key) ? `${help}.col.${c.key}` : undefined,
  }));
  return (
    <div className="sales-people-rows">
      <DataTable
        rows={people}
        columns={fixed}
        rowKey={(p) => p.id}
        onRowClick={(p) => navigate(personHref(p.id))}
        empty={empty}
      />
    </div>
  );
}
