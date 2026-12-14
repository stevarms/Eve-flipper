/**
 * One CSV cell, quoted when it holds a comma, quote or line break (RFC 4180).
 *
 * Text that a spreadsheet would run as a formula (=, +, -, @ at the start) is
 * prefixed with an apostrophe unless it is a plain number. Some exported text
 * is written by other players (contract titles), and Excel or Sheets would
 * otherwise execute it on open.
 */
export function csvCell(value: unknown): string {
  let s = value == null ? "" : String(value);
  if (/^[=+\-@\t\r]/.test(s) && !/^[-+]?\d[\d,]*(\.\d+)?(e[-+]?\d+)?$/i.test(s)) {
    s = `'${s}`;
  }
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

/** One CSV row from cell values. */
export function csvRow(values: unknown[]): string {
  return values.map(csvCell).join(",");
}
