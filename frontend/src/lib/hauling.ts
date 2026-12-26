import type { HaulLine } from "./types";

/** Text for EVE's multibuy window: one line per item, however it is sold. */
export function haulShoppingList(lines: HaulLine[]): string {
  const byItem = new Map<string, number>();
  for (const l of lines) byItem.set(l.type_name, (byItem.get(l.type_name) ?? 0) + l.qty);
  return [...byItem].map(([name, qty]) => `${name}\t${qty}`).join("\n");
}
