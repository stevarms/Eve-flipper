const SUFFIX: Record<string, number> = { "": 1, k: 1e3, m: 1e6, b: 1e9 };

/**
 * Reads an ISK amount the way people type one: "202500000", "202,500,000",
 * "202.5m", "1.2b". Returns null for anything else, including negatives.
 */
export function parseIsk(input: string): number | null {
  const s = input.trim().toLowerCase().replace(/\s*isk$/, "").replace(/[\s_]/g, "");
  const m = /^(\d+|\d{1,3}(?:,\d{3})+)(\.\d+)?([kmb]?)$/.exec(s);
  if (!m) return null;
  return Number(m[1].replace(/,/g, "") + (m[2] ?? "")) * SUFFIX[m[3]];
}
