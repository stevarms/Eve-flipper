import type { PositionRow, PositionStockLevel } from "./types";

/** Units of a holding that are for sale and not on the market yet. */
export function unlistedQty(row: PositionRow): number {
  const reserved = row.reserved_qty ?? 0;
  // Rows from before reserved quantities existed carry tradeable_qty 0.
  const tradeable = row.tradeable_qty === 0 && reserved === 0 ? row.qty : row.tradeable_qty;
  return Math.max(0, tradeable - row.listed_qty);
}

const clean = (name: string) => name.replace(/[\r\n\t]/g, " ");

/** Name and quantity per line, the format EVE's multibuy and Price Audit read. */
export function toItemLines(items: { name: string; qty: number }[]): string {
  return items
    .filter((i) => i.name && i.qty > 0)
    .map((i) => `${clean(i.name)}\t${Math.round(i.qty)}`)
    .join("\n");
}

/** What is for sale and unlisted, one line per item even if held in two rows. */
export function unlistedItemLines(rows: PositionRow[]): string {
  // listed_qty and reserved_qty are per type and repeat on each row, so the
  // rows of one type are added up before anything is taken off.
  const byType = new Map<number, PositionRow>();
  for (const row of rows) {
    const seen = byType.get(row.type_id);
    byType.set(row.type_id, seen ? { ...seen, qty: seen.qty + row.qty, tradeable_qty: seen.tradeable_qty + row.tradeable_qty } : row);
  }
  return toItemLines([...byType.values()].map((r) => ({ name: r.type_name, qty: unlistedQty(r) })));
}

/** What to buy to refill every stockpile, one line per item. */
export function refillLines(levels: PositionStockLevel[]): string {
  const byType = new Map<number, { name: string; qty: number }>();
  for (const l of levels) {
    if (l.short <= 0) continue;
    const seen = byType.get(l.type_id);
    byType.set(l.type_id, { name: l.type_name, qty: (seen?.qty ?? 0) + l.short });
  }
  return toItemLines([...byType.values()]);
}

// Price Audit's item box, kept for the browser session so Positions can fill it
// and a tab switch doesn't empty it.
const PRICE_AUDIT_ITEMS_KEY = "price_audit.items";

export function loadPriceAuditItems(): string {
  try {
    return sessionStorage.getItem(PRICE_AUDIT_ITEMS_KEY) ?? "";
  } catch {
    return "";
  }
}

export function savePriceAuditItems(text: string): void {
  try {
    sessionStorage.setItem(PRICE_AUDIT_ITEMS_KEY, text);
  } catch {
    // Storage blocked: the box just starts empty next time.
  }
}
