import { describe, expect, it } from "vitest";
import { activeFilterCount, scanParamsSummary } from "./scanSummary";
import type { ScanParams } from "./types";

const base: ScanParams = {
  system_name: "Jita",
  cargo_capacity: 5000,
  buy_radius: 10,
  sell_radius: 10,
  min_margin: 5,
  sales_tax_percent: 8,
  broker_fee_percent: 3,
};

const texts = (tab: Parameters<typeof scanParamsSummary>[0], p: ScanParams) => scanParamsSummary(tab, p).map((c) => c.text);

describe("scanParamsSummary", () => {
  it("summarises a radius scan the way the form reads", () => {
    expect(texts("radius", base)).toEqual(["Jita", "10 jumps", "5,000 m³", "Margin ≥ 5%", "Fees: buy 3% · sell 11%"]);
  });

  it("splits unequal radii and counts extra filters", () => {
    const p = { ...base, buy_radius: 5, min_daily_volume: 10, category_ids: [6] };
    expect(texts("radius", p)).toEqual(["Jita", "Buy 5j · Sell 10j", "5,000 m³", "Margin ≥ 5%", "Fees: buy 3% · sell 11%", "+2 filters"]);
  });

  it("leads regional scans with the destination", () => {
    const p = { ...base, target_market_system: "Amarr", source_regions: ["The Forge"] };
    expect(texts("region", p).slice(0, 2)).toEqual(["To Amarr", "From The Forge"]);
  });

  it("drops cargo for contracts and shows a missing system plainly", () => {
    const p = { ...base, system_name: "" };
    expect(texts("contracts", p)).toEqual(["No system", "10 jumps", "Margin ≥ 5%", "Fees: buy 3% · sell 11%"]);
  });

  it("uses split fees when they are on", () => {
    const p = { ...base, split_trade_fees: true, buy_broker_fee_percent: 1, sell_broker_fee_percent: 1.5, sell_sales_tax_percent: 4 };
    expect(texts("radius", p)).toContain("Fees: buy 1% · sell 5.5%");
  });

  it("counts nothing when only the main inputs are set", () => {
    expect(activeFilterCount(base)).toBe(0);
  });
});
