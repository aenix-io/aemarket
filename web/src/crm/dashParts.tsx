// The parts every dashboard block is built from: the drill that opens the
// records behind a number, a block's frame with its CSV export, and the
// small switch of a block's measure. Dashboards.tsx and DashMotion.tsx
// share them.

import { type ReactNode } from "react";

import { useSales } from "../context";
import { useToast } from "../ui";
import type { Dashboard } from "./api";
import { exportCsv, type CsvCell, type ExportEntity } from "./csv";
import { errorText } from "./useLoad";

export type FilterKey = "pipeline" | "owner" | "segment" | "source";

export interface Filters {
  pipeline: string[];
  owner: string[];
  segment: string[];
  source: string[];
}

export const FILTER_LABEL: Record<FilterKey, string> = {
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
  /** companyIds: companies behind the number, listed with the deals. */
  companyIds?: string[];
}

/** BlockCtx: what every block reads. */
export interface BlockCtx {
  /** csv: the export of a block, named after its title and the period. */
  csv: (title: string, rows: () => CsvCell[][]) => CsvExport;
  dash: Dashboard;
  prev: Dashboard | null;
  periodText: string;
  drill: (d: Drill) => void;
  filters: Filters;
  cmpLabel: string;
}

export function Widget({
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
export interface CsvExport {
  title: string;
  name: string;
  rows: () => CsvCell[][];
  entity?: ExportEntity;
}

/** CsvButton: exporting needs edit access and is recorded on the server
 *  (exportCsv), so a read-only visitor is not offered it. */
export function CsvButton({ csv }: { csv: CsvExport }) {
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

export function Seg<T extends string>({ value, onChange, options, label }: { value: T; onChange: (v: T) => void; options: { value: T; label: string }[]; label: string }) {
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

