// The CRM's one CSV module: every export (the record lists, the dashboard
// blocks and their drill-down lists) builds its file here and records it
// on the server first.
//
// Cells are neutralized against CSV injection (OWASP): a text cell that
// starts with = + - @, a tab or a carriage return is read by Excel and
// Google Sheets as a formula, so a name typed into a public form could run
// when the owner opens the file. Such a cell gets a leading single quote,
// which the spreadsheet shows as text. Numbers stay numbers, negative ones
// included.

import { csvSeparator } from "../ui/format";
import { crmApi } from "./api";

export type CsvCell = string | number | null | undefined;

/** The separators a file may use: a comma (RFC 4180), a semicolon (the
 *  default of spreadsheets in locales with a decimal comma) or a tab. */
export type CsvSeparator = "," | ";" | "\t";

export interface CsvOptions {
  /** separator: the one the workspace's locale expects in a spreadsheet
   *  (ui/format.ts csvSeparator: ";" where it writes a decimal comma)
   *  unless chosen. */
  separator?: CsvSeparator;
}

const FORMULA_START = /^[=+\-@\t\r]/;

/** neutralize: the text as a cell a spreadsheet does not evaluate. */
export function neutralize(s: string): string {
  return FORMULA_START.test(s) ? `'${s}` : s;
}

/** csvCell: one value, neutralized and quoted when it holds the separator,
 *  a quote, a tab or a line break; a number keeps at most two decimals,
 *  without grouping, and a decimal comma where the separator is ";". */
export function csvCell(v: CsvCell, separator: CsvSeparator = ","): string {
  if (v === null || v === undefined) {
    return "";
  }
  const n = typeof v === "number" ? (Number.isFinite(v) ? String(Math.round(v * 100) / 100) : "") : "";
  const s = typeof v === "number" ? (separator === ";" ? n.replace(".", ",") : n) : neutralize(v);
  return s.includes(separator) || /["\r\n\t]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

/** toCsv: rows to a CSV text with CRLF line ends, as RFC 4180 has it. */
export function toCsv(rows: readonly (readonly CsvCell[])[], opts: CsvOptions = {}): string {
  const sep = opts.separator ?? csvSeparator();
  return rows.map((r) => r.map((c) => csvCell(c, sep)).join(sep)).join("\r\n") + "\r\n";
}

/** csvName: a file name from a title and the period. */
export function csvName(title: string, from?: string, to?: string): string {
  const slug =
    title
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "") || "export";
  return `${[slug, from, to].filter(Boolean).join("_")}.csv`;
}

/** BOM: the byte order mark that lets spreadsheets read the file as UTF-8. */
export const BOM = "\ufeff";

/** csvFile: the file's text, the byte order mark first. */
export function csvFile(rows: readonly (readonly CsvCell[])[], opts: CsvOptions = {}): string {
  return BOM + toCsv(rows, opts);
}

/** downloadCsv: saves the rows as a file. Use exportCsv, which records the
 *  export first; this is its last step. */
export function downloadCsv(name: string, rows: readonly (readonly CsvCell[])[], opts: CsvOptions = {}): void {
  const blob = new Blob([csvFile(rows, opts)], { type: "text/csv;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

/** What the audit log calls the list an export took (the server's
 *  exportEntities). */
export type ExportEntity = "people" | "companies" | "deals" | "submissions" | "recipients" | "accounts" | "tasks" | "dashboard";

export interface CsvExportInput extends CsvOptions {
  entity: ExportEntity;
  /** name: the file name; rows: the header first, then the data. */
  name: string;
  rows: readonly (readonly CsvCell[])[];
  /** view: the saved view, block or filter exported, for the audit log. */
  view?: string;
}

/** exportCsv: records the export on the server (it needs edit access and
 *  is audited), then saves the file. A refusal throws and saves nothing. */
export async function exportCsv(input: CsvExportInput): Promise<void> {
  const count = Math.max(0, input.rows.length - 1);
  await crmApi.recordExport(input.entity, count, input.view);
  downloadCsv(input.name, input.rows, { separator: input.separator });
}
