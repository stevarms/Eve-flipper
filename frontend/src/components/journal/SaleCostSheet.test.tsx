// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const getJournalLots = vi.fn();
const setJournalSaleCosts = vi.fn(async () => {});
vi.mock("@/lib/api", () => ({
  getJournalLots: (...a: unknown[]) => getJournalLots(...a),
  setJournalSaleCosts: (...a: unknown[]) => setJournalSaleCosts(...(a as [])),
}));

import { SaleCostSheet } from "./SaleCostSheet";
import { SyncStatusBanner } from "./SyncStatusBanner";
import { I18nProvider } from "@/lib/i18n";

const sale = (id: number, qty: number, extra = {}) => ({
  source: "orphan",
  sell_date: `2026-12-2${id}T00:00:00Z`,
  sell_txn_id: id,
  type_id: 47466,
  matched_qty: qty,
  sell_unit_price: 240e6,
  sell_gross: 240e6 * qty,
  sell_fees: 10e6 * qty,
  net_profit: 0,
  ...extra,
});

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.setItem("eve-flipper-locale", "en");
});
afterEach(cleanup);

const mount = (onSaved = vi.fn()) => {
  render(
    <I18nProvider>
      <SaleCostSheet
        item={{ typeID: 47466, typeName: "Praxis" }}
        fifoMode="strict_date"
        onClose={vi.fn()}
        onSaved={onSaved}
      />
    </I18nProvider>,
  );
  return onSaved;
};

describe("SaleCostSheet", () => {
  it("prices every unmatched sale at once and leaves matched ones alone", async () => {
    getJournalLots.mockResolvedValue({
      lots: [sale(1, 10), sale(2, 5), sale(3, 4, { source: "trade", buy_unit_price: 210e6 })],
    });
    const onSaved = mount();
    const input = await screen.findByPlaceholderText("202.5m");
    expect(screen.getAllByRole("checkbox")).toHaveLength(2);
    await userEvent.type(input, "202.5m");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(setJournalSaleCosts).toHaveBeenCalledWith(47466, [2, 1], 202_500_000);
  });

  it("does not save a range, and can remove an entered price", async () => {
    getJournalLots.mockResolvedValue({
      lots: [sale(1, 10, { source: "trade", manual_cost: true, buy_unit_price: 200e6 })],
    });
    mount();
    const input = await screen.findByPlaceholderText("202.5m");
    await userEvent.clear(input);
    await userEvent.type(input, "200-205m");
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: "Remove entered price" }));
    expect(setJournalSaleCosts).toHaveBeenCalledWith(47466, [1], null);
  });
});

describe("SyncStatusBanner", () => {
  it("keeps unread build jobs apart from unsynced wallets and says why", () => {
    render(
      <I18nProvider>
        <SyncStatusBanner
          characterNames={{}}
          stale={[
            { wallet_key: "corp:98000001", kind: "industry", days_ago: 0, last_sync_at: "", reason: "role" },
          ]}
        />
      </I18nProvider>,
    );
    expect(screen.queryByText(/never been synced/)).toBeNull();
    expect(screen.getByText(/Factory Manager/)).toBeTruthy();
  });
});
