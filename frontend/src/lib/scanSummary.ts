import type { ScanParams } from "./types";

/* The one-line summary of a scan's inputs, shown while the parameters panel
 * is folded. Most rescans reuse the same inputs, so the form stays one click
 * away and the results get the room. */

export type SummaryTab = "radius" | "region" | "contracts" | "route";

export interface SummaryChip {
  key: string;
  text: string;
}

const pct = (v: number) => `${Number(v.toFixed(2))}%`;
const num = (v: number) => v.toLocaleString("en-US");

/** Fees as the form's own "buy cost / sell cost": broker on the buy side,
 *  broker plus sales tax on the sell side. */
function feesChip(p: ScanParams): SummaryChip {
  const buy = p.split_trade_fees
    ? (p.buy_broker_fee_percent ?? p.broker_fee_percent) + (p.buy_sales_tax_percent ?? 0)
    : p.broker_fee_percent;
  const sell = p.split_trade_fees
    ? (p.sell_broker_fee_percent ?? p.broker_fee_percent) + (p.sell_sales_tax_percent ?? p.sales_tax_percent)
    : p.broker_fee_percent + p.sales_tax_percent;
  return { key: "fees", text: `Fees: buy ${pct(buy)} · sell ${pct(sell)}` };
}

/** How many optional filters narrow the scan beyond the main inputs. */
export function activeFilterCount(p: ScanParams): number {
  const positive = [
    p.min_daily_volume,
    p.max_investment,
    p.min_item_profit,
    p.min_period_roi,
    p.max_dos,
    p.min_demand_per_day,
    p.min_s2b_per_day,
    p.min_bfs_per_day,
    p.min_s2b_bfs_ratio,
    p.max_s2b_bfs_ratio,
    p.min_route_security,
  ];
  let n = positive.filter((v) => typeof v === "number" && v > 0).length;
  if ((p.category_ids?.length ?? 0) > 0) n++;
  if ((p.ignored_system_ids?.length ?? 0) > 0) n++;
  return n;
}

export function scanParamsSummary(tab: SummaryTab, p: ScanParams): SummaryChip[] {
  const chips: SummaryChip[] = [];
  const system = p.system_name?.trim();

  if (tab === "region") {
    const target = p.target_market_system?.trim();
    chips.push({ key: "target", text: target ? `To ${target}` : "No destination" });
    const sources = (p.source_regions ?? []).filter((s) => s.trim());
    chips.push({
      key: "source",
      text: sources.length > 0 ? `From ${sources.join(", ")}` : system ? `From ${system} +${p.buy_radius}j` : "No source",
    });
  } else if (tab === "route") {
    chips.push({ key: "system", text: system || "No system" });
    const min = p.route_min_hops ?? 0;
    const max = p.route_max_hops ?? 0;
    if (min || max) chips.push({ key: "hops", text: `${min}–${max} hops` });
    if (p.route_target_system_name?.trim()) chips.push({ key: "to", text: `To ${p.route_target_system_name.trim()}` });
  } else {
    chips.push({ key: "system", text: system || "No system" });
    chips.push({
      key: "radius",
      text: p.buy_radius === p.sell_radius ? `${p.buy_radius} jumps` : `Buy ${p.buy_radius}j · Sell ${p.sell_radius}j`,
    });
  }

  const cargo = tab === "route" ? p.route_cargo_capacity ?? p.cargo_capacity : p.cargo_capacity;
  if (tab !== "contracts" && cargo > 0) chips.push({ key: "cargo", text: `${num(cargo)} m³` });
  if (p.min_margin > 0) chips.push({ key: "margin", text: `Margin ≥ ${pct(p.min_margin)}` });
  chips.push(feesChip(p));

  const filters = activeFilterCount(p);
  if (filters > 0) chips.push({ key: "filters", text: filters === 1 ? "+1 filter" : `+${filters} filters` });
  return chips;
}
