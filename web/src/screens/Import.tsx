// Import: people or companies from any CSV (booth scans, a spreadsheet)
// or an Apollo export. The columns are mapped to fields, the import is
// previewed as a dry run, then applied, and can be undone from the
// activity log for 7 days.

import { useMemo, useState } from "react";

import { salesApi } from "../api";
import { AsyncButton, Chip, Empty, Field, Segmented } from "../components";
import { opsApi, revertText } from "../crm/opsApi";
import { applyMapping, autoMapping, IMPORT_FIELDS, mappingProblem, parseRows, sniffDelimiter } from "../importcsv";
import { Link, useSales } from "../context";
import { HelpTip } from "../HelpTip";
import { SEGMENTS, segmentLabel } from "../kinds";
import { crmHref, routeHref } from "../routes";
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
      <Chip>{result.format === "people" ? "A list of people" : "A list of companies"}</Chip>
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

/** MATCHING: how the import treats records already on file
 *  (pkg/sales/importer.go PlanImport). */
export const MATCHING =
  "People already on file are found by their Apollo id, LinkedIn address, email, or the same name at the same company; companies by their Apollo id, website domain, LinkedIn page, or name. " +
  "A match only fills the fields that are empty and never overwrites a value, so corrections made by hand stay. " +
  "A person on file at another company is not moved: the preview says so. Someone excluded earlier stays out.";

/** UNDO_TEXT: how an import is taken back. */
export const UNDO_TEXT =
  "An import can be undone for 7 days, right after it or from the activity log in CRM Settings: undo removes the records it created and empties the fields it filled, except where someone has changed them since.";

type Source = "csv" | "apollo";

/** ColumnMap: each column of the file, an example value and the field it
 *  is read as. */
function ColumnMap({ headers, sample, mapping, onChange }: { headers: string[]; sample: string[][]; mapping: string[]; onChange: (m: string[]) => void }) {
  return (
    <div className="sales-table-wrap">
      <table className="sales-table sales-table-compact" aria-label="Columns">
        <thead>
          <tr>
            <th scope="col">Column in the file</th>
            <th scope="col">Example</th>
            <th scope="col">Imported as</th>
          </tr>
        </thead>
        <tbody>
          {headers.map((h, i) => (
            <tr key={i}>
              <td className="sales-strong">{h || `Column ${i + 1}`}</td>
              <td className="sales-muted">{sample.map((r) => r[i] ?? "").find((v) => v.trim()) ?? ""}</td>
              <td>
                <select aria-label={`Import the column ${h || i + 1} as`} value={mapping[i] ?? ""} onChange={(e) => onChange(mapping.map((m, j) => (j === i ? e.target.value : m)))}>
                  <option value="">Leave out</option>
                  {IMPORT_FIELDS.map((f) => (
                    <option key={f.key} value={f.key}>
                      {f.label}
                    </option>
                  ))}
                </select>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function ImportScreen() {
  const { canWrite, run, route, state } = useSales();
  const [source, setSource] = useState<Source>(route.query.source === "apollo" ? "apollo" : "csv");
  const [mapping, setMapping] = useState<string[]>([]);
  const [undone, setUndone] = useState("");
  const [segment, setSegment] = useState<Segment>("dream100");
  const [tier, setTier] = useState(2);
  const [basis, setBasis] = useState<Basis | "">("");
  const [note, setNote] = useState("");
  const [csv, setCsv] = useState("");
  const [fileName, setFileName] = useState("");
  const [preview, setPreview] = useState<ImportResult | null>(null);
  const [done, setDone] = useState<ImportResult | null>(null);
  const parsed = useMemo(() => {
    const { rows } = parseRows(csv, sniffDelimiter(csv), 6);
    return { headers: rows[0] ?? [], sample: rows.slice(1) };
  }, [csv]);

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
    setUndone("");
  };
  const take = (text: string) => {
    setCsv(text);
    const { rows } = parseRows(text, sniffDelimiter(text), 1);
    setMapping(autoMapping(rows[0] ?? []));
    reset();
  };
  const problem = csv.trim() && parsed.headers.length ? mappingProblem(mapping) : "";
  const go = async (dryRun: boolean) => {
    const res = await run(() => salesApi.importCsv({ csv: applyMapping(csv, mapping), segment, tier, dry_run: dryRun, legal_basis: basis || undefined, legal_note: note.trim() || undefined }));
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
        <h1 className="sales-h2">Import people and companies</h1>
        <HelpTip id="nav.import" className="help-screen" />
      </div>
      <Segmented
        label="Where the list comes from"
        value={source}
        options={[
          { value: "csv", label: "A CSV file" },
          { value: "apollo", label: "An Apollo export" },
        ]}
        onChange={setSource}
      />
      <p className="sales-muted sales-import-lead">
        {source === "csv"
          ? "Any CSV with a row of column titles: booth scans, a spreadsheet, a list from an event. After you choose the file, say what each column is."
          : "A people or company export from Apollo, saved as CSV. Apollo's columns are recognised by themselves; check them below."}
      </p>
      <section className="sales-import-rules" aria-label="How existing records are handled">
        <h2 className="sales-h3">How existing people and companies are handled</h2>
        <p>{MATCHING}</p>
        <p>{UNDO_TEXT}</p>
      </section>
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
        <Field label={source === "csv" ? "CSV file" : "Apollo CSV export"} help="import.file" wide>
          <input
            type="file"
            accept=".csv,text/csv,.tsv,text/tab-separated-values"
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (!f) {
                return;
              }
              setFileName(f.name);
              void f.text().then(take);
            }}
          />
        </Field>
        <Field label={fileName ? `Contents of ${fileName}` : "Or paste the CSV"} help="import.paste" wide>
          <textarea
            rows={8}
            className="sales-mono"
            value={csv}
            onChange={(e) => {
              take(e.target.value);
              setFileName("");
            }}
          />
        </Field>
        {parsed.headers.length > 0 && (
          <div className="sales-field-wide" data-fb="import.columns">
            <h2 className="sales-h3">Columns</h2>
            <ColumnMap
              headers={parsed.headers}
              sample={parsed.sample}
              mapping={mapping}
              onChange={(m) => {
                setMapping(m);
                reset();
              }}
            />
            {problem && <p className="sales-warn-text">{problem}</p>}
          </div>
        )}
        <div className="sales-form-actions sales-field-wide">
          <AsyncButton className="btn" disabled={!csv.trim() || !importReady(basis, note) || !!problem} onClick={() => go(true)} pendingText="Checking…">
            Preview
          </AsyncButton>
          <AsyncButton className="btn btn-primary" disabled={!preview || !importReady(basis, note) || !!problem} onClick={() => go(false)} pendingText="Importing…">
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
          <p className="sales-import-after">
            <Link href={routeHref({ view: "companies", query: {} })}>Open Companies</Link>
            {done.undo_id && !undone && (
              <AsyncButton
                className="btn"
                pendingText="Undoing…"
                onClick={async () => {
                  const r = await run(() => opsApi.revert(done.undo_id!));
                  if (r.ok) {
                    setUndone(revertText(r.value, "Undone"));
                  }
                }}
              >
                Undo this import
              </AsyncButton>
            )}
            {done.undo_id && !undone && state.can_admin && <Link href={`${crmHref("settings")}?section=activity`}>Activity log</Link>}
          </p>
          {undone && <p role="status">{undone}</p>}
          <ResultTable result={done} />
        </section>
      )}
    </div>
  );
}
