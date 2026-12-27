import { describe, expect, it } from "vitest";
import { netWorthIsStale, netWorthTotal } from "./useNetWorth";
import type { NetWorthHolder, NetWorthResponse } from "./types";

const holder = (over: Partial<NetWorthHolder>): NetWorthHolder => ({
  kind: "character", id: 1, name: "A", included: true, wallet_isk: 0, assets_isk: 0,
  sell_orders_isk: 0, buy_escrow_isk: 0, total_isk: 0, priced_types: 0, unpriced_types: 0, ...over,
});

const resp: NetWorthResponse = {
  status: "stored",
  as_of: "2026-12-26T12:00:00Z",
  history: [],
  excluded_corporation_ids: [],
  networth: {
    total_isk: 900,
    breakdown: { wallets_isk: 0, assets_isk: 0, sell_orders_isk: 0, buy_escrow_isk: 0 },
    holders: [holder({ id: 7, total_isk: 400 }), holder({ kind: "corporation", id: 8, total_isk: 500 })],
    top_assets: [], priced_types: 0, unpriced_types: 0,
  },
};

describe("net worth", () => {
  it("gives the shared total, or one character's share", () => {
    expect(netWorthTotal(resp)).toBe(900);
    expect(netWorthTotal(resp, 7)).toBe(400);
    expect(netWorthTotal(resp, 8)).toBeUndefined();
    expect(netWorthTotal(null)).toBeUndefined();
  });

  it("refreshes a missing or old figure", () => {
    expect(netWorthIsStale(resp, Date.parse("2026-12-26T13:00:00Z"))).toBe(false);
    expect(netWorthIsStale(resp, Date.parse("2026-12-26T19:00:00Z"))).toBe(true);
    expect(netWorthIsStale({ ...resp, networth: undefined })).toBe(true);
  });
});
