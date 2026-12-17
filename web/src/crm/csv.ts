// CSV export cells (OWASP "CSV injection"): a cell that starts with = + -
// @, a tab or a carriage return is read by Excel and Google Sheets as a
// formula, so a name typed into a public form could run when the owner
// opens the file. Such a cell is prefixed with a single quote, which the
// spreadsheet shows as text.

const FORMULA_START = /^[=+\-@\t\r]/;

/** neutralize: the cell as text a spreadsheet does not evaluate. */
export function neutralize(s: string): string {
  return FORMULA_START.test(s) ? `'${s}` : s;
}

/** csvCell: one CSV cell, neutralized and quoted when it needs to be. */
export function csvCell(s: string): string {
  const v = neutralize(s);
  return /[",\n\r\t]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v;
}

/** csvOf: a header and rows as CSV text, every cell through csvCell. */
export function csvOf(header: readonly string[], rows: readonly (readonly string[])[]): string {
  return [header, ...rows].map((r) => r.map(csvCell).join(",")).join("\n");
}
