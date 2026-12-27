import { describe, expect, it } from "vitest";
import type { IndustryProjectSnapshot } from "@/lib/types";
import {
  deriveProjectValuation,
  deriveTaskBlockStatus,
  estimateWallClockSeconds,
  inferTaskPrerequisites,
  materialDiffToCoverageRows,
  sortOperationsTasks,
  splitTaskDecryptorSuffix,
  summarizeJobRuns,
  taskStages,
} from "./industryHelpers";

// Fixtures are partial-by-design: deriveProjectValuation only reads the
// handful of fields asserted below, and spelling out every column of four
// record types would bury the thing under test.
function snapshot(parts: Partial<IndustryProjectSnapshot>): IndustryProjectSnapshot {
  return {
    project: {} as IndustryProjectSnapshot["project"],
    tasks: [],
    jobs: [],
    materials: [],
    blueprints: [],
    material_diff: [],
    ...parts,
  };
}

const task = (p: Record<string, unknown>) => p as unknown as IndustryProjectSnapshot["tasks"][number];
const job = (p: Record<string, unknown>) => p as unknown as IndustryProjectSnapshot["jobs"][number];
const mat = (p: Record<string, unknown>) => p as unknown as IndustryProjectSnapshot["materials"][number];
const diff = (p: Record<string, unknown>) => p as unknown as IndustryProjectSnapshot["material_diff"][number];

describe("deriveProjectValuation", () => {
  it("returns an empty, un-estimated rollup for no snapshot", () => {
    const v = deriveProjectValuation(null);
    expect(v.hasRevenueEstimate).toBe(false);
    expect(v.expectedRevenue).toBe(0);
    expect(v.totalCost).toBe(0);
  });

  it("sums revenue only from tasks carrying expected value", () => {
    const v = deriveProjectValuation(
      snapshot({
        tasks: [
          // Intermediate component — zeros, must not contribute.
          task({ id: 1, status: "planned", expected_unit_revenue: 0, expected_output_qty: 0 }),
          task({ id: 2, status: "planned", expected_unit_revenue: 1_000_000, expected_output_qty: 5 }),
          task({ id: 3, status: "planned", expected_unit_revenue: 250_000, expected_output_qty: 2 }),
        ],
      }),
    );
    expect(v.expectedRevenue).toBe(5_500_000);
    expect(v.hasRevenueEstimate).toBe(true);
  });

  it("ignores cancelled tasks and cancelled/failed jobs", () => {
    const v = deriveProjectValuation(
      snapshot({
        tasks: [
          task({ id: 1, status: "cancelled", expected_unit_revenue: 9_000_000, expected_output_qty: 10 }),
          task({ id: 2, status: "planned", expected_unit_revenue: 1_000, expected_output_qty: 1 }),
        ],
        jobs: [
          job({ id: 1, status: "planned", cost_isk: 100 }),
          job({ id: 2, status: "cancelled", cost_isk: 5_000 }),
          job({ id: 3, status: "failed", cost_isk: 7_000 }),
        ],
      }),
    );
    expect(v.expectedRevenue).toBe(1_000);
    expect(v.jobCost).toBe(100);
  });

  it("computes material cost, total cost, profit and margin", () => {
    const v = deriveProjectValuation(
      snapshot({
        tasks: [task({ id: 1, status: "planned", expected_unit_revenue: 100, expected_output_qty: 100 })],
        materials: [
          mat({ task_id: 1, type_id: 34, required_qty: 1_000, unit_cost_isk: 5 }),
          mat({ task_id: 1, type_id: 35, required_qty: 200, unit_cost_isk: 10 }),
        ],
        jobs: [job({ id: 1, status: "planned", cost_isk: 1_000 })],
      }),
    );
    expect(v.materialCost).toBe(7_000);
    expect(v.jobCost).toBe(1_000);
    expect(v.totalCost).toBe(8_000);
    expect(v.expectedProfit).toBe(2_000);
    expect(v.marginPct).toBeCloseTo(0.2, 10);
  });

  it("prices the shortfall using the highest quoted unit cost per type", () => {
    const v = deriveProjectValuation(
      snapshot({
        materials: [
          mat({ task_id: 1, type_id: 34, required_qty: 100, unit_cost_isk: 5 }),
          mat({ task_id: 2, type_id: 34, required_qty: 100, unit_cost_isk: 8 }),
        ],
        material_diff: [
          diff({ type_id: 34, required_qty: 200, available_qty: 50, missing_qty: 150 }),
          // Covered material contributes nothing.
          diff({ type_id: 35, required_qty: 10, available_qty: 10, missing_qty: 0 }),
        ],
      }),
    );
    expect(v.remainingBuyCost).toBe(150 * 8);
  });

  it("reports costs but no revenue estimate for legacy pre-capture projects", () => {
    const v = deriveProjectValuation(
      snapshot({
        tasks: [task({ id: 1, status: "planned", expected_unit_revenue: 0, expected_output_qty: 0 })],
        materials: [mat({ task_id: 1, type_id: 34, required_qty: 10, unit_cost_isk: 3 })],
      }),
    );
    expect(v.hasRevenueEstimate).toBe(false);
    expect(v.materialCost).toBe(30);
    // Profit is meaningless without revenue; the UI hides it on this flag.
    expect(v.marginPct).toBe(0);
  });
});

describe("sortOperationsTasks", () => {
  it("orders by depth, then prerequisite activity, then priority, then id", () => {
    const tasks = [
      task({ id: 4, activity: "manufacturing", priority: 100 }),
      task({ id: 1, activity: "invention", priority: 100 }),
      task({ id: 2, activity: "copy", priority: 100 }),
      task({ id: 3, activity: "reaction", priority: 100 }),
    ];
    // No depth data — the scanner-committed norm, where prerequisite order
    // is the only thing keeping copy above invention above manufacturing.
    expect(sortOperationsTasks(tasks, {}).map((t) => t.id)).toEqual([2, 1, 3, 4]);
  });

  it("puts shallower dependency depth first regardless of activity", () => {
    const tasks = [
      task({ id: 1, activity: "manufacturing", priority: 0 }),
      task({ id: 2, activity: "copy", priority: 0 }),
    ];
    expect(sortOperationsTasks(tasks, { 1: 1, 2: 2 }).map((t) => t.id)).toEqual([1, 2]);
  });

  it("breaks activity ties on priority desc then id asc", () => {
    const tasks = [
      task({ id: 9, activity: "manufacturing", priority: 10 }),
      task({ id: 3, activity: "manufacturing", priority: 50 }),
      task({ id: 1, activity: "manufacturing", priority: 50 }),
    ];
    expect(sortOperationsTasks(tasks, {}).map((t) => t.id)).toEqual([1, 3, 9]);
  });

  it("does not mutate the input array", () => {
    const tasks = [task({ id: 2, activity: "manufacturing" }), task({ id: 1, activity: "copy" })];
    sortOperationsTasks(tasks, {});
    expect(tasks.map((t) => t.id)).toEqual([2, 1]);
  });
});

describe("splitTaskDecryptorSuffix", () => {
  it("splits the decryptor off an invention label", () => {
    expect(splitTaskDecryptorSuffix("invention Zealot Blueprint · Symmetry Decryptor", "invention")).toEqual({
      base: "invention Zealot Blueprint",
      decryptor: "Symmetry Decryptor",
    });
  });

  it("leaves non-invention labels alone even when they contain the separator", () => {
    expect(splitTaskDecryptorSuffix("manufacturing Widget · Mk II", "manufacturing")).toEqual({
      base: "manufacturing Widget · Mk II",
      decryptor: "",
    });
  });

  it("returns no decryptor when an invention label has no suffix", () => {
    expect(splitTaskDecryptorSuffix("invention Zealot Blueprint", "invention")).toEqual({
      base: "invention Zealot Blueprint",
      decryptor: "",
    });
  });
});

describe("inferTaskPrerequisites", () => {
  // Type IDs standing in for a T2 build: the T1 BPO (copied), the T2 BP
  // (invented), and the T2 item (manufactured).
  const T1_BP = 1001;
  const T2_BP = 2002;
  const T2_ITEM = 3003;

  const t2Chain = () => [
    task({ id: 10, status: "planned", activity: "copy", product_type_id: T1_BP, constraints: { blueprint_type_id: T1_BP } }),
    task({ id: 11, status: "planned", activity: "invention", product_type_id: T2_BP, constraints: { blueprint_type_id: T1_BP } }),
    task({ id: 12, status: "planned", activity: "manufacturing", product_type_id: T2_ITEM, constraints: { blueprint_type_id: T2_BP } }),
  ];

  it("returns nothing for a null snapshot", () => {
    expect(inferTaskPrerequisites(null)).toEqual({});
  });

  it("links manufacturing to the invention that produces its blueprint", () => {
    const edges = inferTaskPrerequisites(snapshot({ tasks: t2Chain() }));
    expect(edges[12]).toEqual([11]);
  });

  it("links invention to the copy that produces its source blueprint", () => {
    const edges = inferTaskPrerequisites(snapshot({ tasks: t2Chain() }));
    expect(edges[11]).toEqual([10]);
  });

  it("links manufacturing to research done on the same blueprint", () => {
    const edges = inferTaskPrerequisites(
      snapshot({
        tasks: [
          task({ id: 20, status: "planned", activity: "research_material", product_type_id: T2_BP, constraints: { blueprint_type_id: T2_BP } }),
          task({ id: 21, status: "planned", activity: "manufacturing", product_type_id: T2_ITEM, constraints: { blueprint_type_id: T2_BP } }),
        ],
      }),
    );
    expect(edges[21]).toEqual([20]);
  });

  it("never treats a cancelled task as a prerequisite", () => {
    // Cancelling the invention step is how the user says "I already have
    // that blueprint" — the mfg step must not stay blocked on it.
    const tasks = t2Chain();
    tasks[1] = task({ ...(tasks[1] as unknown as Record<string, unknown>), status: "cancelled" });
    const edges = inferTaskPrerequisites(snapshot({ tasks }));
    expect(edges[12]).toBeUndefined();
  });

  it("does not link tasks that share no blueprint", () => {
    const edges = inferTaskPrerequisites(
      snapshot({
        tasks: [
          task({ id: 30, status: "planned", activity: "invention", product_type_id: 9999, constraints: { blueprint_type_id: T1_BP } }),
          task({ id: 31, status: "planned", activity: "manufacturing", product_type_id: T2_ITEM, constraints: { blueprint_type_id: T2_BP } }),
        ],
      }),
    );
    expect(edges[31]).toBeUndefined();
  });
});

describe("component steps", () => {
  it("makes a step wait on the step that builds its component", () => {
    const snap = snapshot({
      tasks: [
        task({ id: 1, status: "planned", activity: "manufacturing", product_type_id: 50 }),
        task({ id: 2, status: "planned", activity: "manufacturing", product_type_id: 60 }),
      ],
      materials: [mat({ task_id: 1, type_id: 60, required_qty: 5, build_qty: 5 }), mat({ task_id: 1, type_id: 34, required_qty: 5, buy_qty: 5 })],
    });
    const edges = inferTaskPrerequisites(snap);
    expect(edges).toEqual({ 1: [2] });
    expect(taskStages([1, 2], edges)).toEqual({ 1: 2, 2: 1 });
  });

  it("survives a loop in the data", () => {
    expect(taskStages([1, 2], { 1: [2], 2: [1] })).toEqual({ 1: 2, 2: 1 });
  });
});

describe("deriveTaskBlockStatus prerequisites", () => {
  // Materials all in stock, so materials never colour the result — the only
  // thing under test is what a pending prerequisite does.
  const stocked = (taskID: number) => mat({ task_id: taskID, type_id: 34, required_qty: 10, available_qty: 10 });

  const twoStep = (inventionStatus: string) =>
    snapshot({
      tasks: [
        task({ id: 1, name: "Invent Quake XL BP", status: inventionStatus, activity: "invention", product_type_id: 2002, constraints: {} }),
        task({ id: 2, name: "Manufacturing Quake XL", status: "planned", activity: "manufacturing", product_type_id: 3003, constraints: {} }),
      ],
      materials: [stocked(1), stocked(2)],
    });

  it("is amber, not blocked, while a prerequisite is outstanding", () => {
    // The user's call: an inferred edge shouldn't refuse to offer the job.
    const status = deriveTaskBlockStatus(2, twoStep("planned"), { 2: [1] });
    expect(status.level).toBe("soft");
    expect(status.prereqPending).toBe(1);
    expect(status.parentBlocking).toEqual([1]);
  });

  it("names the blocking task so the reason is actionable", () => {
    const status = deriveTaskBlockStatus(2, twoStep("planned"), { 2: [1] });
    expect(status.reason).toContain("Invent Quake XL BP");
  });

  it("goes ready once the prerequisite completes", () => {
    const status = deriveTaskBlockStatus(2, twoStep("completed"), { 2: [1] });
    expect(status.level).toBe("ready");
    expect(status.prereqPending).toBe(0);
  });

  it("treats a cancelled prerequisite as satisfied", () => {
    const status = deriveTaskBlockStatus(2, twoStep("cancelled"), { 2: [1] });
    expect(status.level).toBe("ready");
  });

  it("walks transitively — a pending copy blocks the manufacturing step", () => {
    const snap = snapshot({
      tasks: [
        task({ id: 1, name: "Copy Quake BPO", status: "planned", activity: "copy", product_type_id: 1001, constraints: {} }),
        task({ id: 2, name: "Invent Quake XL BP", status: "planned", activity: "invention", product_type_id: 2002, constraints: {} }),
        task({ id: 3, name: "Manufacturing Quake XL", status: "planned", activity: "manufacturing", product_type_id: 3003, constraints: {} }),
      ],
      materials: [stocked(3)],
    });
    const status = deriveTaskBlockStatus(3, snap, { 3: [2], 2: [1] });
    expect(status.level).toBe("soft");
    expect(status.parentBlocking.sort()).toEqual([1, 2]);
  });

  it("still reports hard when a material is genuinely absent", () => {
    // A pending prerequisite softens nothing — an empty hangar is still hard.
    const snap = snapshot({
      tasks: [
        task({ id: 1, name: "Invent Quake XL BP", status: "planned", activity: "invention", product_type_id: 2002, constraints: {} }),
        task({ id: 2, name: "Manufacturing Quake XL", status: "planned", activity: "manufacturing", product_type_id: 3003, constraints: {} }),
      ],
      materials: [mat({ task_id: 2, type_id: 34, required_qty: 10, available_qty: 0 })],
    });
    const status = deriveTaskBlockStatus(2, snap, { 2: [1] });
    expect(status.level).toBe("hard");
    expect(status.prereqPending).toBe(1);
  });

  it("does not block a copy step on its own downstream consumers", () => {
    const snap = snapshot({
      tasks: [task({ id: 1, name: "Copy Quake BPO", status: "planned", activity: "copy", product_type_id: 1001, constraints: {} })],
      materials: [],
    });
    expect(deriveTaskBlockStatus(1, snap, {}).level).toBe("ready");
  });
});

describe("materialDiffToCoverageRows in-project builds", () => {
  it("labels a wholly in-project component build, not missing", () => {
    // The reported confusion: the components the plan manufactures sat in the
    // materials list next to the things to actually buy, reading as missing
    // inventory. They are never in the hangar — the plan is what creates them.
    const [row] = materialDiffToCoverageRows([
      { type_id: 11557, type_name: "Linear Shield Emitter", required_qty: 48, available_qty: 0, buy_qty: 0, build_qty: 48, missing_qty: 0 },
    ]);
    expect(row.status).toBe("build");
    expect(row.missing_qty).toBe(0);
  });

  it("still reports a short in-project build as missing", () => {
    // Building 30 of 48 with none on the shelf leaves 18 to procure, so this
    // is genuinely short and must keep saying so.
    const [row] = materialDiffToCoverageRows([
      { type_id: 11557, type_name: "Linear Shield Emitter", required_qty: 48, available_qty: 0, buy_qty: 18, build_qty: 30, missing_qty: 18 },
    ]);
    expect(row.status).toBe("missing");
    expect(row.missing_qty).toBe(18);
  });

  it("prefers covered when the stockpile alone is enough", () => {
    // Stock beats an in-project build for the "can I start right now?"
    // question, so a fully-stocked row keeps reading covered.
    const [row] = materialDiffToCoverageRows([
      { type_id: 34, type_name: "Tritanium", required_qty: 200, available_qty: 500, buy_qty: 0, build_qty: 200, missing_qty: 0 },
    ]);
    expect(row.status).toBe("covered");
  });

  it("counts a planned market buy as still to acquire", () => {
    // The backend's missing_qty treats the plan's buy_qty as covered, so a
    // straight market buy arrives with missing_qty 0. The shopping list must
    // still show it — it is exactly what the user has to go and buy.
    const [row] = materialDiffToCoverageRows([
      { type_id: 37, type_name: "Isogen", required_qty: 1_164_240, available_qty: 186_554, buy_qty: 977_686, build_qty: 0, missing_qty: 0 },
    ]);
    expect(row.status).toBe("partial");
    expect(row.missing_qty).toBe(977_686);
  });

  it("leaves an ordinary market buy untouched", () => {
    const [row] = materialDiffToCoverageRows([
      { type_id: 34, type_name: "Tritanium", required_qty: 200, available_qty: 0, buy_qty: 200, build_qty: 0, missing_qty: 200 },
    ]);
    expect(row.status).toBe("missing");
    expect(row.missing_qty).toBe(200);
  });
});

describe("summarizeJobRuns", () => {
  it("groups identical installs", () => {
    expect(summarizeJobRuns(new Array(107).fill(1))).toBe("107 jobs × 1 run");
  });
  it("lists mixed sizes largest first", () => {
    expect(summarizeJobRuns([12, 40, 40, 40])).toBe("3 jobs × 40 runs + 1 job × 12 runs");
  });
});

describe("estimateWallClockSeconds", () => {
  it("spreads jobs across slots", () => {
    expect(estimateWallClockSeconds([10, 10, 10, 10], 2)).toBe(20);
  });
  it("is never shorter than the longest job", () => {
    expect(estimateWallClockSeconds([100, 1, 1], 10)).toBe(100);
  });
  it("treats a bad slot count as one slot", () => {
    expect(estimateWallClockSeconds([5, 5], 0)).toBe(10);
  });
});
