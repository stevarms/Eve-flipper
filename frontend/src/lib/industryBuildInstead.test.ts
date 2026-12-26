import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ScannerAnalysisContext } from "./industryBatchCommit";
import type { IndustryProjectSnapshot } from "./types";

const analyzeIndustry = vi.hoisted(() => vi.fn());
vi.mock("@/lib/api", () => ({
  analyzeIndustry,
  getAuthIndustryCoverage: vi.fn(async () => {
    throw new Error("offline");
  }),
  getAuthIndustryOwnedBlueprints: vi.fn(),
  createAuthIndustryProject: vi.fn(),
  planAuthIndustryProject: vi.fn(),
}));

import { assignBuiltUnits, buildableComponents, planBuildInstead, planBuyInstead } from "./industryBuildInstead";

const HULL = 100;
const PART = 200;
const SUBPART = 300;

const task = (p: Record<string, unknown>) =>
  ({ status: "planned", activity: "manufacturing", constraints: { system_name: "Botane", station_id: 9 }, ...p }) as unknown as IndustryProjectSnapshot["tasks"][number];
const mat = (p: Record<string, unknown>) =>
  ({ type_name: "Part", available_qty: 0, buy_qty: 0, build_qty: 0, unit_cost_isk: 1, ...p }) as unknown as IndustryProjectSnapshot["materials"][number];
const snap = (tasks: IndustryProjectSnapshot["tasks"], materials: IndustryProjectSnapshot["materials"]) =>
  ({ project: {}, tasks, materials, jobs: [], blueprints: [], material_diff: [] }) as unknown as IndustryProjectSnapshot;

const batch = () =>
  snap(
    [task({ id: 1, product_type_id: HULL }), task({ id: 2, product_type_id: HULL + 1 }), task({ id: 3, product_type_id: HULL + 2, status: "completed" })],
    [
      mat({ task_id: 1, type_id: PART, required_qty: 30, available_qty: 10, buy_qty: 20 }),
      mat({ task_id: 2, type_id: PART, required_qty: 15, buy_qty: 15 }),
      mat({ task_id: 3, type_id: PART, required_qty: 99, buy_qty: 99 }),
    ],
  );
const bpo = { product_type_id: PART, me: 10, te: 20, is_bpo: true, available_runs: 0 };

describe("buildableComponents", () => {
  it("offers a missing component with a usable blueprint", () => {
    expect([...buildableComponents(batch(), [bpo]).keys()]).toEqual([PART]);
    expect(buildableComponents(batch(), [{ ...bpo, is_bpo: false }]).size).toBe(0);
    expect(buildableComponents(null, [bpo]).size).toBe(0);
  });

  it("does not offer one the batch already builds", () => {
    const s = batch();
    s.tasks.push(task({ id: 4, product_type_id: PART }));
    expect(buildableComponents(s, [bpo]).size).toBe(0);
  });
});

it("hands built units to open steps in order", () => {
  expect(assignBuiltUnits(batch(), PART, 25).map((m) => [m.task_id, m.build_qty, m.buy_qty, m.source])).toEqual([
    [1, 20, 0, "build"],
    [2, 5, 10, "market"],
  ]);
});

describe("planBuildInstead", () => {
  const context = { systemName: "Jita", stationID: 1, ownedBlueprints: [bpo] } as unknown as ScannerAnalysisContext;
  beforeEach(() => {
    analyzeIndustry.mockReset();
    // Two units per run.
    analyzeIndustry.mockImplementation(async (params: { runs: number }) => ({
      total_quantity: params.runs * 2,
      optimal_build_cost: params.runs * 10,
      market_buy_price: params.runs * 30,
      sell_revenue: 1_000,
      activity_plan: [{ activity: "manufacturing", product_type_id: PART, product_name: "Part", blueprint_type_id: 201, runs: params.runs, time_seconds: 60 }],
      flat_materials: [{ type_id: 34, type_name: "Tritanium", quantity: params.runs * 100, unit_price: 4 }],
    }));
  });

  it("adds a step for the shortfall, built where it is needed", async () => {
    const plan = await planBuildInstead({ snapshot: batch(), typeID: PART, blueprint: bpo, context });
    expect([plan.short, plan.runs, plan.units]).toEqual([35, 18, 36]);
    expect([plan.buildCost, plan.buyCost]).toEqual([180, 540]);
    expect(plan.patch.replace).toBe(false);
    expect(plan.patch.project_status).toBeUndefined();
    expect(plan.patch.tasks).toHaveLength(1);
    expect(plan.patch.tasks?.[0]).toMatchObject({ product_type_id: PART, target_runs: 18, expected_unit_revenue: 0, expected_output_qty: 0 });
    expect(analyzeIndustry.mock.calls[1][0]).toMatchObject({ system_name: "Botane", station_id: 9, me: 10 });
    const rows = plan.patch.materials ?? [];
    expect(rows.filter((m) => m.type_id === PART).map((m) => [m.task_id, m.build_qty])).toEqual([[1, 20], [2, 15]]);
    expect(rows.find((m) => m.type_id === 34)).toMatchObject({ task_id: -1, required_qty: 1800 });
  });

  it("stops at the runs left on a copy and keeps buying the rest", async () => {
    const copy = { ...bpo, is_bpo: false, available_runs: 5 };
    const plan = await planBuildInstead({ snapshot: batch(), typeID: PART, blueprint: copy, context });
    expect([plan.runs, plan.units, plan.short]).toEqual([5, 10, 35]);
    expect(plan.patch.materials?.filter((m) => m.type_id === PART).map((m) => [m.task_id, m.build_qty, m.buy_qty])).toEqual([[1, 10, 10]]);
  });
});

describe("planBuyInstead", () => {
  const built = () =>
    snap(
      [task({ id: 1, product_type_id: HULL }), task({ id: 2, product_type_id: PART }), task({ id: 3, product_type_id: SUBPART })],
      [
        mat({ task_id: 1, type_id: PART, required_qty: 30, available_qty: 10, build_qty: 20 }),
        mat({ task_id: 2, type_id: SUBPART, required_qty: 4, build_qty: 4 }),
      ],
    );

  it("puts the component back on the buy list and drops what only fed it", () => {
    const plan = planBuyInstead(built(), 2);
    expect(plan?.cancelTaskIDs).toEqual([2, 3]);
    expect(plan?.patch.materials?.map((m) => [m.task_id, m.buy_qty, m.build_qty])).toEqual([[1, 20, 0]]);
  });

  it("keeps a sub-step another step still uses", () => {
    const s = built();
    s.materials.push(mat({ task_id: 1, type_id: SUBPART, required_qty: 1, build_qty: 1 }));
    expect(planBuyInstead(s, 2)?.cancelTaskIDs).toEqual([2]);
  });

  it("is not offered for the final product or a running step", () => {
    expect(planBuyInstead(built(), 1)).toBeNull();
    const s = built();
    s.tasks[1].status = "active";
    expect(planBuyInstead(s, 2)).toBeNull();
  });
});
