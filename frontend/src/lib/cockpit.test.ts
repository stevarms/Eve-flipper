import { describe, expect, it } from "vitest";
import {
  MAIN_TAB_IDS,
  WORKSPACE_IDS,
  WORKSPACE_META,
  sanitizeCockpitPreferences,
  visibleTabsForWorkspace,
  workspaceForTab,
} from "./cockpit";
import type { MainTabId } from "./cockpit";

/** A stored preference from before the IA rewrite: the seven original tabs,
 *  none of the ten that were promoted out of the character modal. */
const LEGACY_ORDER: MainTabId[] = [
  "station",
  "radius",
  "region",
  "route",
  "contracts",
  "industry",
  "demand",
];

describe("sanitizeCockpitPreferences tab order", () => {
  it("keeps every tab exactly once", () => {
    const { mainTabOrder } = sanitizeCockpitPreferences({ mainTabOrder: LEGACY_ORDER });
    expect([...mainTabOrder].sort()).toEqual([...MAIN_TAB_IDS].sort());
  });

  it("orders a page's modes by the page, not by a stored tab order", () => {
    const prefs = sanitizeCockpitPreferences({ mainTabOrder: LEGACY_ORDER });
    expect(visibleTabsForWorkspace(prefs, "find_trades")).toEqual(["radius", "region", "station", "contracts", "accumulate", "hauling"]);
    expect(visibleTabsForWorkspace(prefs, "ledger")).toEqual(["trade_journal", "transactions", "wallet"]);
  });

  it("ignores a stored hidden-tab list, which nothing can undo any more", () => {
    const prefs = sanitizeCockpitPreferences({ hiddenMainTabs: ["stockpiles"] });
    expect(visibleTabsForWorkspace(prefs, "positions")).toEqual(["positions", "stockpiles", "price_audit"]);
  });

  it("puts every tab on exactly one page", () => {
    const owners = new Map<MainTabId, string[]>();
    for (const ws of WORKSPACE_IDS) {
      for (const tab of WORKSPACE_META[ws].tabs) owners.set(tab, [...(owners.get(tab) ?? []), ws]);
    }
    for (const tab of MAIN_TAB_IDS) {
      expect(owners.get(tab), tab).toHaveLength(1);
      expect(workspaceForTab(tab)).toBe(owners.get(tab)![0]);
    }
  });
});
