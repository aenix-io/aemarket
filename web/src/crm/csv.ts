// CSV export of the dashboards' blocks and drill-down lists: built in the
// browser from what the screen already holds, so the file holds the same
// numbers as the screen.

export type CsvCell = string | number | null | undefined;

/** csvCell: one value, quoted when it holds a separator, a quote or a line
 *  break; a number keeps at most two decimals. */
export function csvCell(v: CsvCell): string {
  if (v === null || v === undefined) {
    return "";
  }
  const s = typeof v === "number" ? (Number.isFinite(v) ? String(Math.round(v * 100) / 100) : "") : v;
  // A leading =, +, - or @ would run as a formula in a spreadsheet.
  const safe = typeof v === "string" && /^[=+\-@]/.test(s) ? `'${s}` : s;
  return /[",\r\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
}

/** toCsv: rows to a CSV text with CRLF line ends, as RFC 4180 has it. */
export function toCsv(rows: readonly (readonly CsvCell[])[]): string {
  return rows.map((r) => r.map(csvCell).join(",")).join("\r\n") + "\r\n";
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

/** downloadCsv: saves the rows as a file; a byte order mark lets
 *  spreadsheets read the text as UTF-8. */
export function downloadCsv(name: string, rows: readonly (readonly CsvCell[])[]): void {
  const blob = new Blob(["\ufeff", toCsv(rows)], { type: "text/csv;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}
