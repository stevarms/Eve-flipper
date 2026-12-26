import { analyzeIndustry } from "@/lib/api";
import {
  buildParamsForRow,
  planPatchFromPreview,
  previewBatch,
  type ScannerAnalysisContext,
} from "@/lib/industryBatchCommit";
import type {
  IndustryMaterialPlanInput,
  IndustryMaterialPlanRecord,
  IndustryPlanPatch,
  IndustryProjectSnapshot,
  IndustryTaskRecord,
  ProfitableScanRow,
} from "@/lib/types";

/**
 * Switching one component of a committed batch between buying and building.
 *
 * "Build it instead" adds a build step for what the batch is short of and marks
 * the steps that need it as fed by that step. "Buy it instead" is the way back.
 * Both only touch the component's own rows, so nothing already set on the batch
 * (statuses, tracked jobs, other steps) is disturbed.
 */

export type OwnedBlueprint = NonNullable<ScannerAnalysisContext["ownedBlueprints"]>[number];

const isOpen = (task: IndustryTaskRecord) => task.status !== "completed" && task.status !== "cancelled";
const isBuild = (task: IndustryTaskRecord) => task.activity === "manufacturing" || task.activity === "reaction";

/** What a material row still lacks: not in stock and not built in this batch. */
function rowShort(m: IndustryMaterialPlanRecord): number {
  return Math.max(0, (m.required_qty ?? 0) - Math.max(0, m.available_qty ?? 0) - Math.max(0, m.build_qty ?? 0));
}

function openTaskIDs(snapshot: IndustryProjectSnapshot): Set<number> {
  return new Set(snapshot.tasks.filter(isOpen).map((t) => t.id));
}

function openProducer(snapshot: IndustryProjectSnapshot, typeID: number): IndustryTaskRecord | undefined {
  return snapshot.tasks.find((t) => isOpen(t) && isBuild(t) && t.product_type_id === typeID);
}

/**
 * Components some open step is short of that the user has a usable blueprint for,
 * by type. One already being built in the batch is left out: its blueprint runs
 * may be spoken for, and its step can be re-run or resized instead.
 */
export function buildableComponents(
  snapshot: IndustryProjectSnapshot | null,
  owned: OwnedBlueprint[],
): Map<number, OwnedBlueprint> {
  const out = new Map<number, OwnedBlueprint>();
  if (!snapshot) return out;
  const byProduct = new Map(owned.map((b) => [b.product_type_id, b]));
  const open = openTaskIDs(snapshot);
  for (const m of snapshot.materials) {
    if (!open.has(m.task_id) || rowShort(m) <= 0 || out.has(m.type_id)) continue;
    const bp = byProduct.get(m.type_id);
    if (!bp || !(bp.is_bpo || (bp.available_runs ?? 0) > 0) || openProducer(snapshot, m.type_id)) continue;
    out.set(m.type_id, bp);
  }
  return out;
}

const toInput = (m: IndustryMaterialPlanRecord, buildQty: number): IndustryMaterialPlanInput => {
  const buy = Math.max(0, (m.required_qty ?? 0) - Math.max(0, m.available_qty ?? 0) - buildQty);
  return {
    task_id: m.task_id,
    type_id: m.type_id,
    type_name: m.type_name,
    required_qty: m.required_qty,
    available_qty: m.available_qty,
    buy_qty: buy,
    build_qty: buildQty,
    unit_cost_isk: m.unit_cost_isk,
    source: buy > 0 ? "market" : buildQty > 0 ? "build" : "stock",
  };
};

/** Hands the units a new step makes to the open steps short of them, in order. */
export function assignBuiltUnits(
  snapshot: IndustryProjectSnapshot,
  typeID: number,
  units: number,
): IndustryMaterialPlanInput[] {
  const open = openTaskIDs(snapshot);
  const out: IndustryMaterialPlanInput[] = [];
  let left = units;
  for (const m of snapshot.materials) {
    if (m.type_id !== typeID || !open.has(m.task_id)) continue;
    const take = Math.min(left, rowShort(m));
    if (take <= 0) continue;
    left -= take;
    out.push(toInput(m, Math.max(0, m.build_qty ?? 0) + take));
  }
  return out;
}

export interface BuildInsteadPlan {
  patch: IndustryPlanPatch;
  runs: number;
  units: number;
  /** Units the batch lacked; more than `units` when the copies run out first. */
  short: number;
  buildCost: number;
  buyCost: number;
}

/** Plan the build step for a missing component. Reads only; the caller applies it. */
export async function planBuildInstead(args: {
  snapshot: IndustryProjectSnapshot;
  typeID: number;
  blueprint: OwnedBlueprint;
  context: ScannerAnalysisContext;
  signal?: AbortSignal;
}): Promise<BuildInsteadPlan> {
  const { snapshot, typeID, blueprint, signal } = args;
  const open = openTaskIDs(snapshot);
  const needs = snapshot.materials.filter((m) => m.type_id === typeID && open.has(m.task_id) && rowShort(m) > 0);
  const short = needs.reduce((sum, m) => sum + rowShort(m), 0);
  if (short <= 0) throw new Error("Nothing is missing any more.");

  // Build where the step that needs it is built, whatever Settings says now.
  const site = (snapshot.tasks.find((t) => t.id === needs[0].task_id)?.constraints ?? {}) as Record<string, unknown>;
  const context: ScannerAnalysisContext = {
    ...args.context,
    ...(site.system_name ? { systemName: String(site.system_name), stationID: Number(site.station_id) || 0 } : {}),
  };

  // Only the fields the batch pipeline reads for a plain build.
  const row = {
    scan_mode: "t1_mfg",
    product_type_id: typeID,
    product_name: needs[0].type_name,
    me: blueprint.me,
    te: blueprint.te,
    is_bpo: !!blueprint.is_bpo,
    available_runs: blueprint.available_runs ?? 0,
  } as ProfitableScanRow;

  const single = await analyzeIndustry(buildParamsForRow(row, context, 1), () => {}, signal);
  const perRun = Math.max(1, Math.round(single.total_quantity || 1));
  let runs = Math.ceil(short / perRun);
  if (!blueprint.is_bpo) runs = Math.min(runs, blueprint.available_runs ?? 0);
  if (runs <= 0) throw new Error("No blueprint runs left for this.");

  let rowError = "";
  const preview = await previewBatch({
    rows: [row],
    runsByKey: new Map(),
    rowKeyFor: () => "component",
    defaultRunsPerJob: runs,
    context,
    onRowStatus: (_, s) => {
      if (s.errorMsg) rowError = s.errorMsg;
    },
    signal,
  });
  signal?.throwIfAborted();
  if (preview.analyses.length === 0) throw new Error(rowError || "Could not work out the build.");

  const { analysis } = preview.analyses[0];
  const component = planPatchFromPreview(preview, context);
  const units = runs * perRun;
  return {
    patch: {
      ...component,
      // An active batch stays active.
      project_status: undefined,
      // It feeds this batch rather than being sold, so it must not add revenue.
      tasks: component.tasks?.map((task) => ({
        ...task,
        expected_unit_revenue: 0,
        expected_unit_cost: 0,
        expected_output_qty: 0,
      })),
      materials: [...(component.materials ?? []), ...assignBuiltUnits(snapshot, typeID, units)],
    },
    runs,
    units,
    short,
    buildCost: analysis.optimal_build_cost ?? 0,
    buyCost: analysis.market_buy_price ?? 0,
  };
}

/**
 * Undo for a component step: which steps to cancel and which rows go back to
 * buying. Null when the step's product isn't used by another open step, or work
 * on it has started. Steps that only fed the cancelled one go with it.
 */
export function planBuyInstead(
  snapshot: IndustryProjectSnapshot | null,
  taskID: number,
): { cancelTaskIDs: number[]; patch: IndustryPlanPatch } | null {
  const task = snapshot?.tasks.find((t) => t.id === taskID);
  if (!snapshot || !task || !isOpen(task) || !isBuild(task) || task.status === "active") return null;
  const open = openTaskIDs(snapshot);
  const fed = snapshot.materials.filter(
    (m) => m.type_id === task.product_type_id && (m.build_qty ?? 0) > 0 && m.task_id !== taskID && open.has(m.task_id),
  );
  if (fed.length === 0) return null;

  const cancel = new Set([taskID]);
  for (let grew = true; grew; ) {
    grew = false;
    for (const t of snapshot.tasks) {
      if (cancel.has(t.id) || !isOpen(t) || !isBuild(t) || t.status === "active") continue;
      const users = snapshot.materials.filter(
        (m) => m.type_id === t.product_type_id && (m.build_qty ?? 0) > 0 && open.has(m.task_id),
      );
      if (users.length > 0 && users.every((m) => cancel.has(m.task_id))) {
        cancel.add(t.id);
        grew = true;
      }
    }
  }
  return {
    cancelTaskIDs: [...cancel],
    patch: { replace: false, tasks: [], jobs: [], blueprints: [], materials: fed.map((m) => toInput(m, 0)) },
  };
}
