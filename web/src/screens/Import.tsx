// Import: an Apollo people or company export, previewed as a dry run, then
// applied.

import { useState } from "react";

import { salesApi } from "../api";
import { AsyncButton, Chip, Empty, Field } from "../components";
import { Link, useSales } from "../context";
import { HelpTip } from "../HelpTip";
import { SEGMENTS, segmentLabel } from "../kinds";
import { routeHref } from "../routes";
import type { ImportInput, ImportResult, Segment } from "../types";

type Basis = NonNullable<ImportInput["legal_basis"]>;

const BASES: { value: Basis; label: string }[] = [
  { value: "legitimate_interest", label: "Legitimate interest: business contacts in our market" },
  { value: "consent", label: "Consent: they agreed to hear from us" },
  { value: "contract", label: "Contract: customers and partners" },
  { value: "none", label: "None: keep them on record, never mail them" },
];

/** importReady: an import needs a legal basis and, unless it is none, a
 *  note on where the basis comes from. */
export function importReady(basis: Basis | "", note: string): boolean {
  return basis !== "" && (basis === "none" || note.trim() !== "");
}

function ResultTable({ result }: { result: ImportResult }) {
  return (
    <div className="sales-table-wrap">
      <table className="sales-table sales-table-compact">
        <thead>
          <tr>
            <th scope="col">Action</th>
            <th scope="col">Kind</th>
            <th scope="col">Name</th>
            <th scope="col">Company</th>
            <th scope="col">Changes or reason</th>
          </tr>
        </thead>
        <tbody>
          {result.rows.map((r, i) => {
            const warn = r.action !== "skip" && !!r.reason;
            return (
              <tr key={i} className={warn ? "sales-row-warn" : r.action === "skip" ? "sales-row-dim" : undefined}>
                <td>{r.action}</td>
                <td>{r.kind}</td>
                <td className="sales-strong">{r.name}</td>
                <td>{r.company ?? ""}</td>
                <td>
                  {r.changes && r.changes.length > 0 && <span>{r.changes.join(", ")}</span>}
                  {r.reason && <span className={warn ? "sales-warn-text" : "sales-muted"}>{r.changes?.length ? " · " : ""}{r.reason}</span>}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function Counts({ result }: { result: ImportResult }) {
  return (
    <div className="sales-import-counts">
      <Chip>{result.format === "people" ? "People export" : "Company export"}</Chip>
      <span>
        New: <strong>{result.created.companies}</strong> companies, <strong>{result.created.people}</strong> people
      </span>
      <span>
        Updated: <strong>{result.updated.companies}</strong> companies, <strong>{result.updated.people}</strong> people
      </span>
      <span>
        Skipped: <strong>{result.skipped}</strong>
      </span>
    </div>
  );
}

export function ImportScreen() {
  const { canWrite, run } = useSales();
  const [segment, setSegment] = useState<Segment>("dream100");
  const [tier, setTier] = useState(2);
  const [basis, setBasis] = useState<Basis | "">("");
  const [note, setNote] = useState("");
  const [csv, setCsv] = useState("");
  const [fileName, setFileName] = useState("");
  const [preview, setPreview] = useState<ImportResult | null>(null);
  const [done, setDone] = useState<ImportResult | null>(null);

  if (!canWrite) {
    return (
      <div className="sales-page" data-fb="import">
        <Empty>This account can view the lists but not change them, so it cannot import. Ask an administrator for edit access.</Empty>
      </div>
    );
  }

  const reset = () => {
    setPreview(null);
    setDone(null);
  };
  const go = async (dryRun: boolean) => {
    const res = await run(() => salesApi.importCsv({ csv, segment, tier, dry_run: dryRun, legal_basis: basis || undefined, legal_note: note.trim() || undefined }));
    if (res.ok) {
      if (dryRun) {
        setPreview(res.value);
        setDone(null);
      } else {
        setDone(res.value);
        setPreview(null);
      }
    }
  };

  return (
    <div className="sales-page sales-narrow">
      <div className="sales-filters" data-fb="import.head">
        <h1 className="sales-h2">Import from Apollo</h1>
        <HelpTip id="nav.import" className="help-screen" />
      </div>
      <div className="sales-form sales-import-form">
        <Field label="Segment" help="import.segment">
          <select
            value={segment}
            onChange={(e) => {
              setSegment(e.target.value as Segment);
              reset();
            }}
          >
            {SEGMENTS.map((s) => (
              <option key={s} value={s}>
                {segmentLabel(s)}
              </option>
            ))}
          </select>
        </Field>
        <Field label="Tier" help="import.tier">
          <select
            value={tier}
            onChange={(e) => {
              setTier(Number(e.target.value));
              reset();
            }}
          >
            {[1, 2, 3].map((t) => (
              <option key={t} value={t}>
                Tier {t}
              </option>
            ))}
          </select>
        </Field>
        <Field label="Legal basis to mail them" wide>
          <select
            value={basis}
            onChange={(e) => {
              setBasis(e.target.value as Basis | "");
              reset();
            }}
          >
            <option value="">Choose the legal basis</option>
            {BASES.map((b) => (
              <option key={b.value} value={b.value}>
                {b.label}
              </option>
            ))}
          </select>
        </Field>
        {basis && basis !== "none" && (
          <Field label="Where the basis comes from" wide>
            <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="KubeCon 2026 booth scans; Apollo search for platform teams" />
          </Field>
        )}
        <Field label="Apollo CSV export" help="import.file" wide>
          <input
            type="file"
            accept=".csv,text/csv"
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (!f) {
                return;
              }
              setFileName(f.name);
              void f.text().then((t) => {
                setCsv(t);
                reset();
              });
            }}
          />
        </Field>
        <Field label={fileName ? `Contents of ${fileName}` : "Or paste the CSV"} help="import.paste" wide>
          <textarea
            rows={8}
            className="sales-mono"
            value={csv}
            onChange={(e) => {
              setCsv(e.target.value);
              setFileName("");
              reset();
            }}
          />
        </Field>
        <div className="sales-form-actions sales-field-wide">
          <AsyncButton className="btn" disabled={!csv.trim() || !importReady(basis, note)} onClick={() => go(true)} pendingText="Checking…">
            Preview
          </AsyncButton>
          <AsyncButton className="btn btn-primary" disabled={!preview || !importReady(basis, note)} onClick={() => go(false)} pendingText="Importing…">
            Import
          </AsyncButton>
          <HelpTip id="import.preview" />
        </div>
        {csv.trim() && !importReady(basis, note) && (
          <p className="sales-muted sales-field-wide">{basis ? "Write where the legal basis comes from to import." : "Choose the legal basis to import: campaigns mail people only with one."}</p>
        )}
      </div>

      {preview && (
        <section className="sales-section" aria-label="Preview" data-fb="import.preview">
          <h2 className="sales-h2">
            Preview
            <HelpTip id="import.result" />
          </h2>
          <Counts result={preview} />
          <ResultTable result={preview} />
        </section>
      )}
      {done && (
        <section className="sales-section" aria-label="Imported" data-fb="import.result">
          <h2 className="sales-h2">Imported</h2>
          <Counts result={done} />
          <p>
            <Link href={routeHref({ view: "companies", query: {} })}>Open Companies</Link>
          </p>
          <ResultTable result={done} />
        </section>
      )}
    </div>
  );
}
