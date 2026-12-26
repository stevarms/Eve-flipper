import { describe, expect, it } from "vitest";
import { refillLines, unlistedItemLines, unlistedQty } from "./positionTools";
import type { PositionRow, PositionStockLevel } from "./types";

const row = (over: Partial<PositionRow>): PositionRow =>
  ({ type_id: 1, type_name: "Widget", source: "trade", qty: 10, tradeable_qty: 10, listed_qty: 0, ...over }) as PositionRow;

const level = (over: Partial<PositionStockLevel>): PositionStockLevel => ({
  stockpile_id: 1, stockpile_name: "Home", type_id: 34, type_name: "Tritanium", minimum: 100, current: 40, short: 60, ...over,
});

describe("positionTools", () => {
  it("counts only what is for sale and not listed", () => {
    expect(unlistedQty(row({ listed_qty: 4 }))).toBe(6);
    expect(unlistedQty(row({ tradeable_qty: 0 }))).toBe(10);
    expect(unlistedQty(row({ tradeable_qty: 0, reserved_qty: 10 }))).toBe(0);
    expect(unlistedQty(row({ listed_qty: 40 }))).toBe(0);
  });

  it("takes a type's listed units off once, across its rows", () => {
    const rows = [row({ listed_qty: 5 }), row({ source: "manual", listed_qty: 5 }), row({ type_id: 2, type_name: "Gone", listed_qty: 10 })];
    expect(unlistedItemLines(rows)).toBe("Widget\t15");
  });

  it("adds up what several stockpiles are short of", () => {
    expect(refillLines([level({}), level({ stockpile_id: 2, short: 15 }), level({ type_id: 35, short: 0 })])).toBe("Tritanium\t75");
  });
});
