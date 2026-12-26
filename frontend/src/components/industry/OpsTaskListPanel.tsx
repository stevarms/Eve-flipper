import { Fragment, useEffect, useMemo, useRef, useState, type Dispatch, type SetStateAction } from "react";
import { ItemRef } from "@/components/ui/ItemRef";
import { useI18n } from "@/lib/i18n";
import { planBuyInstead } from "@/lib/industryBuildInstead";
import type { IndustryTrackingState } from "@/lib/useIndustryTracking";
import { StepTrackingLine, StepTrackingSection } from "./IndustryTrackingParts";
import type {
  IndustryBlueprintPoolRecord,
  IndustryJobStatus,
  IndustryLedger,
  IndustryLedgerEntry,
  IndustryMaterialPlanRecord,
  IndustryProjectSnapshot,
  IndustryTaskRecord,
  IndustryTaskStatus,
} from "@/lib/types";
import {
  deriveTaskBlockStatus,
  sortOperationsTasks,
  splitTaskDecryptorSuffix,
  taskConstraintNumber,
  type IndustryTaskDependencyBoard,
  type TaskBlockLevel,
} from "./industryHelpers";

/**
 * Combined task + jobs view for Operations. Replaces IndustryTaskBoardPanel +
 * IndustryOperationsJobsPanel. Each task row shows a block-status pill
 * (ready/soft/hard/unknown) derived from per-task material coverage +
 * parent-task completion state, and expanding a task reveals the jobs
 * bound to it (via `job.task_id`) with the same status-transition
 * controls the old jobs panel had.
 *
 * Default sort: taskDependencyBoard.depth_by_task ascending → priority
 * descending → id ascending. Users can flip to priority-only by clicking
 * the priority column header.
 */

interface OpsTaskListPanelProps {
  ledgerSnapshot: IndustryProjectSnapshot | null;
  ledgerData: IndustryLedger | null;
  taskDependencyBoard: IndustryTaskDependencyBoard;
  // Task-side actions
  selectedLedgerTaskIDs: number[];
  bulkLedgerTaskPriority: number;
  setBulkLedgerTaskPriority: Dispatch<SetStateAction<number>>;
  handleBulkSetLedgerTaskPriority: (priority: number) => Promise<void>;
  updatingLedgerTasksBulk: boolean;
  handleBulkSetLedgerTaskStatus: (status: IndustryTaskStatus) => Promise<void>;
  setSelectedLedgerTaskIDs: Dispatch<SetStateAction<number[]>>;
  allVisibleLedgerTasksSelected: boolean;
  handleSelectAllVisibleLedgerTasks: (selected: boolean) => void;
  selectedLedgerTaskIDSet: Set<number>;
  toggleLedgerTaskSelection: (taskId: number, selected: boolean) => void;
  industryTaskStatusClass: (status: string) => string;
  industryJobStatusClass: (status: string) => string;
  formatUtcShort: (value: string) => string;
  formatISK: (value: number) => string;
  handleSetLedgerTaskPriority: (taskId: number, priority: number) => Promise<void>;
  updatingLedgerTaskId: number;
  handleSetLedgerTaskStatus: (taskId: number, status: IndustryTaskStatus) => Promise<void>;
  // Job-side actions (surfaced inside the task expansion)
  handleSetLedgerJobStatus: (jobId: number, status: IndustryJobStatus) => Promise<void>;
  updatingLedgerJobId: number;
  updatingLedgerJobsBulk: boolean;
  /** Which tasks to list. "open" = still to do (anything not completed or
   *  cancelled), "done" = completed or cancelled. Omitted = every task.
   *  The batch page renders the panel twice, once per section. */
  show?: "open" | "done";
  /** Text shown instead of the table when the filter leaves nothing. */
  emptyMessage?: string;
  /** Missing components the user has a usable blueprint for, by type. A step
   *  short on one offers to build it instead of buying it. */
  buildableTypeIDs?: ReadonlyMap<number, unknown>;
  /** The switch in progress ("build:<type>" / "buy:<step>"), or "". */
  switchingComponent?: string;
  onBuildInstead?: (typeID: number) => void;
  onBuyInstead?: (taskID: number) => void;
  /** EVE job tracking for this batch; omitted = no tracking UI. */
  tracking?: IndustryTrackingState;
}

// Task names are stored as "<activity> <product>"; read them with EVE's verbs.
const ACTIVITY_PREFIX_VERB: Array<[string, string]> = [
  ["manufacturing ", "Build "],
  ["invention ", "Invent "],
  ["reaction ", "React "],
  ["copy ", "Copy "],
  ["research_material ", "Research ME "],
  ["research_time ", "Research TE "],
];

export function stepDisplayName(name: string): string {
  for (const [prefix, verb] of ACTIVITY_PREFIX_VERB) {
    if (name.startsWith(prefix)) return verb + name.slice(prefix.length);
  }
  return name;
}

function compactQty(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(n >= 10_000_000 ? 0 : 1)}M`;
  if (n >= 10_000) return `${Math.round(n / 1000)}k`;
  return n.toLocaleString();
}

const DONE_TASK_STATUSES = new Set(["completed", "cancelled"]);

const BLOCK_PILL_CLASSES: Record<TaskBlockLevel, string> = {
  ready: "text-profit bg-profit/15",
  soft: "text-warn bg-warn/15",
  hard: "text-loss bg-loss/15",
  unknown: "text-fg-tertiary bg-surface-2",
};

// Internal type names kept as ready/soft/hard for continuity; display
// labels use the user-facing vocabulary: READY / PARTIAL / BLOCKED.
const BLOCK_PILL_LABELS: Record<TaskBlockLevel, string> = {
  ready: "READY",
  soft: "PARTIAL",
  hard: "BLOCKED",
  unknown: "—",
};

export function OpsTaskListPanel(props: OpsTaskListPanelProps) {
  const { t } = useI18n();
  const {
    ledgerSnapshot,
    ledgerData,
    taskDependencyBoard,
    selectedLedgerTaskIDs,
    bulkLedgerTaskPriority,
    setBulkLedgerTaskPriority,
    handleBulkSetLedgerTaskPriority,
    updatingLedgerTasksBulk,
    handleBulkSetLedgerTaskStatus,
    setSelectedLedgerTaskIDs,
    allVisibleLedgerTasksSelected,
    handleSelectAllVisibleLedgerTasks,
    selectedLedgerTaskIDSet,
    toggleLedgerTaskSelection,
    industryTaskStatusClass,
    industryJobStatusClass,
    formatUtcShort,
    formatISK,
    handleSetLedgerTaskPriority,
    updatingLedgerTaskId,
    handleSetLedgerTaskStatus,
    handleSetLedgerJobStatus,
    updatingLedgerJobId,
    updatingLedgerJobsBulk,
    show,
    emptyMessage,
    buildableTypeIDs,
    switchingComponent = "",
    onBuildInstead,
    onBuyInstead,
    tracking,
  } = props;

  const [menuTaskID, setMenuTaskID] = useState(0);
  const menuRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (!menuTaskID) return;
    const onDown = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) setMenuTaskID(0);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setMenuTaskID(0);
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [menuTaskID]);

  const [expanded, setExpanded] = useState<Set<number>>(new Set());
  const toggleExpanded = (id: number) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  // Group jobs by task_id for O(1) lookup during row expansion.
  const jobsByTaskID = useMemo(() => {
    const map = new Map<number, IndustryLedgerEntry[]>();
    for (const entry of ledgerData?.entries ?? []) {
      const list = map.get(entry.task_id) ?? [];
      list.push(entry);
      map.set(entry.task_id, list);
    }
    return map;
  }, [ledgerData]);

  // Per-task material rows (tagged after the task_id-threading fix landed).
  // Legacy plans without per-task tagging fall back to an empty list —
  // the expansion just shows no per-task material section for those.
  const materialsByTaskID = useMemo(() => {
    const map = new Map<number, IndustryMaterialPlanRecord[]>();
    for (const m of ledgerSnapshot?.materials ?? []) {
      const list = map.get(m.task_id) ?? [];
      list.push(m);
      map.set(m.task_id, list);
    }
    return map;
  }, [ledgerSnapshot]);

  // Look up any blueprint by its type_id — used to render the "blueprint
  // required" row inside a task expansion (task.constraints tells us the
  // BP type; the snapshot tells us if it's a BPO/BPC, ME/TE, runs left).
  const blueprintByTypeID = useMemo(() => {
    const map = new Map<number, IndustryBlueprintPoolRecord>();
    for (const bp of ledgerSnapshot?.blueprints ?? []) {
      map.set(bp.blueprint_type_id, bp);
    }
    return map;
  }, [ledgerSnapshot]);

  // Compute block status per task once; reused for the row pill.
  const blockByTask = useMemo(() => {
    const map = new Map<number, ReturnType<typeof deriveTaskBlockStatus>>();
    if (!ledgerSnapshot) return map;
    for (const task of ledgerSnapshot.tasks) {
      map.set(task.id, deriveTaskBlockStatus(task.id, ledgerSnapshot, taskDependencyBoard.prereqs_by_task));
    }
    return map;
  }, [ledgerSnapshot, taskDependencyBoard.prereqs_by_task]);

  // Shared with the "Do this next" card so its "step N of M" always points
  // at the same row here.
  const sortedTasks: IndustryTaskRecord[] = useMemo(() => {
    if (!ledgerSnapshot) return [];
    const all = sortOperationsTasks(ledgerSnapshot.tasks, taskDependencyBoard.depth_by_task);
    if (show === "open") return all.filter((task) => !DONE_TASK_STATUSES.has(task.status));
    if (show === "done") return all.filter((task) => DONE_TASK_STATUSES.has(task.status));
    return all;
  }, [ledgerSnapshot, taskDependencyBoard.depth_by_task, show]);

  // With a filter, "select all" covers only the rows this panel shows, so
  // ticking it in Steps doesn't also select finished tasks in Done.
  const shownTaskIDs = useMemo(() => sortedTasks.map((task) => task.id), [sortedTasks]);
  const allShownSelected = show
    ? shownTaskIDs.length > 0 && shownTaskIDs.every((id) => selectedLedgerTaskIDSet.has(id))
    : allVisibleLedgerTasksSelected;
  const handleSelectAllShown = (selected: boolean) => {
    if (!show) {
      handleSelectAllVisibleLedgerTasks(selected);
      return;
    }
    const shown = new Set(shownTaskIDs);
    const others = selectedLedgerTaskIDs.filter((id) => !shown.has(id));
    setSelectedLedgerTaskIDs(selected ? [...others, ...shownTaskIDs] : others);
  };

  if (!ledgerSnapshot) {
    return (
      <div className="mt-2 rounded-[10px] bg-surface-1 p-3 text-xs text-fg-tertiary">
        Select a project to see its committed tasks.
      </div>
    );
  }

  if (show && sortedTasks.length === 0) {
    return (
      <div className="rounded-[10px] bg-surface-1 px-4 py-3 text-xs text-fg-tertiary">
        {emptyMessage ?? "Nothing here."}
      </div>
    );
  }

  const nameByTaskID = new Map<number, string>();
  for (const task of ledgerSnapshot.tasks) nameByTaskID.set(task.id, task.name || `Step ${task.id}`);

  // Plain-language "why is this step not ready": the materials it is short on
  // by name (worst first), then what it is waiting for.
  const whyStuck = (task: IndustryTaskRecord, block: ReturnType<typeof deriveTaskBlockStatus> | undefined) => {
    const parts: string[] = [];
    const short = (materialsByTaskID.get(task.id) ?? [])
      .filter((m) => (m.required_qty ?? 0) > (m.available_qty ?? 0) && (m.build_qty ?? 0) <= 0)
      .sort((a, b) => (a.available_qty ?? 0) / (a.required_qty || 1) - (b.available_qty ?? 0) / (b.required_qty || 1));
    if (short.length > 0) {
      const named = short.slice(0, 2).map(
        (m) => `${m.type_name || `Type ${m.type_id}`} (${t("industryStepHaveOf", { have: compactQty(Math.max(0, m.available_qty ?? 0)), need: compactQty(m.required_qty ?? 0) })})`,
      );
      const more = short.length - named.length;
      parts.push(
        t("industryStepShort", { items: named.join(", ") }) + (more > 0 ? " " + t("industryStepMoreCount", { n: more }) : ""),
      );
    }
    const waiting = block?.parentBlocking ?? [];
    if (waiting.length > 0) {
      const names = waiting.slice(0, 2).map((id) => stepDisplayName(nameByTaskID.get(id) ?? `Step ${id}`));
      parts.push(
        t("industryStepWaitingOn", { items: names.join(", ") }) +
          (waiting.length > 2 ? " " + t("industryStepMoreCount", { n: waiting.length - 2 }) : ""),
      );
    }
    if (parts.length === 0 && block && block.level !== "ready") parts.push(block.reason);
    return { text: parts.join(" · "), buildable: short.filter((m) => buildableTypeIDs?.has(m.type_id)) };
  };

  const buildButton = (typeID: number, name: string) => (
    <button
      key={`build-${typeID}`}
      type="button"
      onClick={() => onBuildInstead?.(typeID)}
      disabled={switchingComponent !== ""}
      title={t("industryBuildInsteadHint")}
      className="text-eve-accent hover:underline disabled:opacity-50"
    >
      {switchingComponent === `build:${typeID}`
        ? t("industryBuildInsteadBusy")
        : t("industryBuildInstead", { name: name || `Type ${typeID}` })}
    </button>
  );

  // Lifecycle state is folded into the status pill now.
  void industryTaskStatusClass;

  const quietBtn =
    "px-2 py-0.5 text-[11px] rounded-md text-fg-secondary hover:bg-surface-2 hover:text-fg disabled:opacity-50";
  const COLS = 6;
  let lastDepth = 0;

  return (
    <div className={show ? "rounded-[10px] bg-surface-1" : "mt-2 border border-eve-border/40 rounded-md bg-surface-2/20"}>
      {/* Bulk actions appear only once something is ticked. */}
      {selectedLedgerTaskIDs.length > 0 && (
        <div className="flex flex-wrap items-center gap-1 px-3 py-1.5 border-b border-eve-border/40 text-[11px] bg-eve-accent/5 rounded-t-[10px]">
          <span className="text-fg-secondary mr-1">
            {t("industryLedgerSelected")}: <span className="tabular-nums text-fg">{selectedLedgerTaskIDs.length}</span>
          </span>
          <button type="button" onClick={() => { void handleBulkSetLedgerTaskStatus("active"); }} disabled={updatingLedgerTasksBulk} className={quietBtn}>
            {t("industryStepStarted")}
          </button>
          <button type="button" onClick={() => { void handleBulkSetLedgerTaskStatus("completed"); }} disabled={updatingLedgerTasksBulk} className="px-2 py-0.5 text-[11px] rounded-md text-profit hover:bg-profit/10 disabled:opacity-50">
            {t("industryStepMarkDone")}
          </button>
          <button type="button" onClick={() => { void handleBulkSetLedgerTaskStatus("paused"); }} disabled={updatingLedgerTasksBulk} className={quietBtn}>
            {t("industryLedgerTaskBoardFreeze")}
          </button>
          <span className="mx-1 text-eve-border">|</span>
          <span className="text-fg-tertiary">{t("industryLedgerTaskBoardPriority")}</span>
          <input
            type="number"
            value={bulkLedgerTaskPriority}
            onChange={(e) => setBulkLedgerTaskPriority(Math.round(Number(e.target.value) || 0))}
            className="w-16 px-1.5 py-0.5 bg-surface-0 border border-eve-border rounded-md text-[11px] text-fg tabular-nums"
            title={t("industryLedgerTaskBoardBulkPriorityTitle")}
          />
          <button type="button" onClick={() => { void handleBulkSetLedgerTaskPriority(bulkLedgerTaskPriority); }} disabled={updatingLedgerTasksBulk} className={quietBtn}>
            {t("industryStepSetPriority")}
          </button>
          <div className="flex-1" />
          <button type="button" onClick={() => setSelectedLedgerTaskIDs([])} className={quietBtn}>
            {t("industryLedgerClearSelection")}
          </button>
        </div>
      )}

      <div>
        <table className="w-full text-[12px]">
          <thead>
            <tr className="text-fg-tertiary border-b border-eve-border/40 text-[11px]">
              <th className="px-2 py-1.5 text-left w-6">
                <input
                  type="checkbox"
                  checked={allShownSelected}
                  onChange={(e) => handleSelectAllShown(e.target.checked)}
                  className="accent-eve-accent"
                  aria-label="Select all"
                />
              </th>
              <th className="py-1.5 w-4" />
              <th className="px-2 py-1.5 text-left font-normal">{t("industryStepColStep")}</th>
              <th className="px-2 py-1.5 text-right font-normal w-16">{t("industryLedgerRuns")}</th>
              <th className="px-2 py-1.5 text-left font-normal">{t("industryStepColStatus")}</th>
              <th className="px-2 py-1.5 w-40" />
            </tr>
          </thead>
          <tbody>
            {sortedTasks.map((task) => {
              const block = blockByTask.get(task.id);
              const level: TaskBlockLevel = block?.level ?? "unknown";
              const isExpanded = expanded.has(task.id);
              const taskJobs = jobsByTaskID.get(task.id) ?? [];
              const taskMaterials = materialsByTaskID.get(task.id) ?? [];
              const bpTypeID = taskConstraintNumber(task.constraints, "blueprint_type_id");
              const bpRecord = bpTypeID > 0 ? blueprintByTypeID.get(bpTypeID) : undefined;
              const bpME = taskConstraintNumber(task.constraints, "me");
              const bpTE = taskConstraintNumber(task.constraints, "te");
              const tracked = tracking?.byTask.get(task.id);
              const hasExpandable = !!tracking || taskJobs.length > 0 || taskMaterials.length > 0 || bpTypeID > 0;
              const parentID = taskDependencyBoard.parent_by_task[task.id] ?? 0;
              const depth = taskDependencyBoard.depth_by_task[task.id] ?? 1;
              const isCP = taskDependencyBoard.critical_task_ids.has(task.id);
              const busy = updatingLedgerTaskId === task.id || updatingLedgerTasksBulk;
              const isDone = DONE_TASK_STATUSES.has(task.status);
              const { base, decryptor } = splitTaskDecryptorSuffix(task.name || "", task.activity);
              const why = isDone ? { text: "", buildable: [] } : whyStuck(task, block);
              const showStage = show !== "done" && depth !== lastDepth;
              lastDepth = depth;

              const pillLabel = isDone
                ? task.status === "cancelled" ? t("industryStepCancelled") : t("industryStepDone")
                : task.status === "active"
                  ? t("industryStepRunning")
                  : task.status === "paused"
                    ? t("industryStepFrozen")
                    : level === "soft" && (block?.prereqPending ?? 0) > 0
                      ? t("industryStepWaiting")
                      : BLOCK_PILL_LABELS[level];
              const pillClass = isDone
                ? "text-fg-tertiary bg-surface-2"
                : task.status === "active"
                  ? "text-eve-accent bg-eve-accent/15"
                  : task.status === "paused"
                    ? "text-fg-tertiary bg-surface-2"
                    : BLOCK_PILL_CLASSES[level];

              // One obvious next move per step; everything else in the menu.
              const primary = isDone
                ? null
                : task.status === "active"
                  ? { label: t("industryStepMarkDone"), status: "completed" as IndustryTaskStatus, done: true }
                  : task.status === "paused"
                    ? { label: t("industryLedgerTaskBoardUnfreeze"), status: "ready" as IndustryTaskStatus, done: false }
                    : { label: t("industryStepStarted"), status: "active" as IndustryTaskStatus, done: false };

              return (
                <Fragment key={`task-${task.id}`}>
                  {showStage && (
                    <tr>
                      <td colSpan={COLS} className="px-3 pt-3 pb-1 text-[11px] text-fg-tertiary">
                        <span className="text-fg-secondary font-medium">{t("industryStepStage", { n: depth })}</span>
                        <span className="ml-2">{depth <= 1 ? t("industryStepStageFirst") : t("industryStepStageAfter", { n: depth - 1 })}</span>
                      </td>
                    </tr>
                  )}
                  <tr className="border-t border-eve-border/30 hover:bg-surface-2/40 align-top">
                    <td className="px-2 py-2">
                      <input
                        type="checkbox"
                        checked={selectedLedgerTaskIDSet.has(task.id)}
                        onChange={(e) => toggleLedgerTaskSelection(task.id, e.target.checked)}
                        className="accent-eve-accent"
                        aria-label={`Select ${base}`}
                      />
                    </td>
                    <td className="py-2">
                      <button
                        type="button"
                        onClick={() => toggleExpanded(task.id)}
                        disabled={!hasExpandable}
                        className="text-fg-tertiary hover:text-eve-accent disabled:opacity-30 disabled:cursor-not-allowed transition-colors"
                        aria-label={isExpanded ? "Hide details" : "Show details"}
                        title={
                          !hasExpandable
                            ? "No requirements or jobs bound to this task"
                            : `${taskMaterials.length} material${taskMaterials.length === 1 ? "" : "s"}, ${taskJobs.length} job${taskJobs.length === 1 ? "" : "s"}`
                        }
                      >
                        {isExpanded ? "▾" : "▸"}
                      </button>
                    </td>
                    <td className="px-2 py-2 text-fg">
                      <div style={{ paddingLeft: show === "done" ? 0 : (depth - 1) * 16 }}>
                        <div className="flex items-center gap-1.5 min-w-0">
                          {depth > 1 && show !== "done" && <span className="text-fg-tertiary" aria-hidden>↳</span>}
                          <span className="truncate">{stepDisplayName(base)}</span>
                          {decryptor && <span className="text-eve-accent text-[11px] shrink-0">· {decryptor}</span>}
                          {isCP && !isDone && (
                            <span
                              className="shrink-0 px-1 rounded bg-eve-accent/15 text-eve-accent text-[10px]"
                              title={t("industryStepCriticalTitle")}
                            >
                              {t("industryStepCritical")}
                            </span>
                          )}
                        </div>
                        {parentID > 0 && show !== "done" && (
                          <div className={`text-[11px] ${taskDependencyBoard.parent_missing_by_task[task.id] ? "text-warn" : "text-fg-tertiary"}`}>
                            {t("industryStepAfter", { name: stepDisplayName(splitTaskDecryptorSuffix(nameByTaskID.get(parentID) ?? "", "").base) })}
                          </div>
                        )}
                      </div>
                    </td>
                    <td className="px-2 py-2 text-right text-eve-accent tabular-nums">{task.target_runs || 0}</td>
                    <td className="px-2 py-2 max-w-[28rem]">
                      <span className={`inline-block px-1.5 py-0.5 text-[10px] rounded-md font-bold ${pillClass}`}>
                        {pillLabel}
                      </span>
                      {why.text && (
                        <div className="mt-0.5 text-[11px] text-fg-tertiary leading-snug" title={why.text}>
                          {why.text}
                        </div>
                      )}
                      {onBuildInstead && why.buildable.length > 0 && (
                        <div className="mt-0.5 flex flex-wrap gap-x-3 text-[11px] leading-snug">
                          {why.buildable.slice(0, 2).map((m) => buildButton(m.type_id, m.type_name))}
                          {why.buildable.length > 2 && (
                            <span className="text-fg-tertiary">{t("industryStepMoreCount", { n: why.buildable.length - 2 })}</span>
                          )}
                        </div>
                      )}
                      <StepTrackingLine task={task} tracked={tracked} />
                    </td>
                    <td className="px-2 py-2 text-right whitespace-nowrap">
                      <div className="relative inline-flex items-center gap-1">
                        {primary && (
                          <button
                            type="button"
                            onClick={() => { void handleSetLedgerTaskStatus(task.id, primary.status); }}
                            disabled={busy}
                            className={
                              primary.done
                                ? "px-2 py-0.5 text-[11px] rounded-md text-profit border border-profit/40 hover:bg-profit/10 disabled:opacity-50"
                                : "px-2 py-0.5 text-[11px] rounded-md text-fg border border-eve-border hover:bg-surface-2 disabled:opacity-50"
                            }
                          >
                            {primary.label}
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => setMenuTaskID((cur) => (cur === task.id ? 0 : task.id))}
                          className="px-1.5 py-0.5 rounded-md text-fg-tertiary hover:bg-surface-2 hover:text-fg"
                          aria-haspopup="menu"
                          aria-expanded={menuTaskID === task.id}
                          aria-label={t("industryStepMore")}
                        >
                          ⋯
                        </button>
                        {menuTaskID === task.id && (
                          <div
                            ref={menuRef}
                            role="menu"
                            className="absolute right-0 top-full z-20 mt-1 w-44 rounded-md border border-eve-border bg-surface-1 py-1 text-left shadow-xl"
                          >
                            {[
                              !isDone && task.status !== "active" && { label: t("industryStepMarkDone"), run: () => handleSetLedgerTaskStatus(task.id, "completed") },
                              !isDone && task.status !== "paused" && { label: t("industryLedgerTaskBoardFreeze"), run: () => handleSetLedgerTaskStatus(task.id, "paused") },
                              isDone && { label: t("industryStepReopen"), run: () => handleSetLedgerTaskStatus(task.id, "ready") },
                              tracking && tracked?.tracking === "manual" && { label: t("industryTrackResume"), run: () => tracking.setMode(task.id, "auto") },
                              onBuyInstead && planBuyInstead(ledgerSnapshot, task.id) && { label: t("industryBuyInstead"), run: async () => onBuyInstead(task.id) },
                              { label: t("industryStepPriorityUp"), run: () => handleSetLedgerTaskPriority(task.id, (task.priority || 0) + 10) },
                              { label: t("industryStepPriorityDown"), run: () => handleSetLedgerTaskPriority(task.id, (task.priority || 0) - 10) },
                              !isDone && { label: t("industryStepCancel"), run: () => handleSetLedgerTaskStatus(task.id, "cancelled"), danger: true },
                            ]
                              .filter(Boolean)
                              .map((item) => {
                                const it = item as { label: string; run: () => Promise<void>; danger?: boolean };
                                return (
                                  <button
                                    key={it.label}
                                    type="button"
                                    role="menuitem"
                                    disabled={busy}
                                    onClick={() => {
                                      setMenuTaskID(0);
                                      void it.run();
                                    }}
                                    className={`block w-full px-3 py-1.5 text-left text-[12px] hover:bg-surface-2 disabled:opacity-50 ${it.danger ? "text-loss" : "text-fg"}`}
                                  >
                                    {it.label}
                                  </button>
                                );
                              })}
                          </div>
                        )}
                      </div>
                    </td>
                  </tr>
                  {isExpanded && hasExpandable && (
                    <tr className="border-b border-eve-border/40 bg-surface-2/40">
                      <td colSpan={COLS} className="px-3 py-2 space-y-3">
                        {tracking && <StepTrackingSection task={task} tracked={tracked} tracking={tracking} />}
                        {/* Blueprint required — comes from task.constraints */}
                        {bpTypeID > 0 && (
                          <section>
                            <div className="text-[11px] text-fg-tertiary mb-1">
                              Blueprint required
                            </div>
                            <div className="text-[11px] flex items-center flex-wrap gap-x-3 gap-y-1">
                              <span className="text-fg">
                                {bpRecord?.blueprint_name || `Type ${bpTypeID}`}
                              </span>
                              <span className={`px-1 py-0.5 text-[11px] rounded ${
                                bpRecord?.is_bpo
                                  ? "text-profit"
                                  : "border-warn/60 text-warn"
                              }`}>
                                {bpRecord ? (bpRecord.is_bpo ? "BPO" : "BPC") : "unknown"}
                              </span>
                              <span className="text-fg-tertiary">
                                ME <span className="tabular-nums text-fg">{bpME}</span>
                                {" · "}
                                TE <span className="tabular-nums text-fg">{bpTE}</span>
                              </span>
                              {bpRecord && !bpRecord.is_bpo && (
                                <span className="text-fg-tertiary">
                                  runs left <span className="tabular-nums text-fg">{bpRecord.available_runs}</span>
                                </span>
                              )}
                              {bpRecord?.quantity !== undefined && (
                                <span className="text-fg-tertiary">
                                  qty <span className="tabular-nums text-fg">{bpRecord.quantity}</span>
                                </span>
                              )}
                              {!bpRecord && (
                                <span className="text-loss text-[10px]">
                                  not in pool — sync BP or add manually
                                </span>
                              )}
                            </div>
                          </section>
                        )}

                        {/* Task-scoped materials */}
                        {taskMaterials.length > 0 && (
                          <section>
                            <div className="text-[11px] text-fg-tertiary mb-1">
                              Materials · {taskMaterials.length}
                            </div>
                            {/*
                              table-fixed with an explicit width on every real
                              column plus a trailing spacer. Without the spacer
                              the name column absorbs all the slack of a very
                              wide row and throws the numbers to the far right
                              edge, yards away from the material they describe.
                              Everything is left-aligned and packed against the
                              name; tabular-nums keeps the digits in line.
                            */}
                            <table className="w-full text-[10px] table-fixed">
                              <thead className="text-fg-tertiary">
                                <tr>
                                  <th className="px-1.5 py-0.5 text-left w-56">Material</th>
                                  <th className="px-1.5 py-0.5 text-left w-24">Need</th>
                                  <th className="px-1.5 py-0.5 text-left w-24">Have</th>
                                  <th className="px-1.5 py-0.5 text-left w-24">Missing</th>
                                  <th className="px-1.5 py-0.5 text-left w-20">Status</th>
                                  <th className="px-1.5 py-0.5" />
                                </tr>
                              </thead>
                              <tbody>
                                {taskMaterials.map((m) => {
                                  const need = Math.max(0, m.required_qty ?? 0);
                                  const have = Math.max(0, m.available_qty ?? 0);
                                  // Same in-stock semantic as the footer:
                                  // covered = fully stocked; partial = some
                                  // in stock; missing = zero on hand.
                                  const status =
                                    have >= need ? "COVERED" : have > 0 ? "PARTIAL" : "MISSING";
                                  const statusClass =
                                    status === "COVERED"
                                      ? "text-profit"
                                      : status === "PARTIAL"
                                        ? "text-warn"
                                        : "text-loss";
                                  const missing = Math.max(0, need - have);
                                  return (
                                    <tr key={`tm-${task.id}-${m.type_id}`} className="group border-t border-eve-border/40">
                                      {/* title so a truncated name is still
                                          readable on hover — table-fixed means
                                          truncate now actually bites. */}
                                      <td className="px-1.5 py-0.5 text-fg">
                                        <ItemRef
                                          typeId={m.type_id}
                                          name={m.type_name}
                                          iconSize={14}
                                          market
                                          copyName
                                          reveal="hover"
                                          marketLabel={t("openMarketHint")}
                                        />
                                      </td>
                                      <td className="px-1.5 py-0.5 tabular-nums">{need.toLocaleString()}</td>
                                      <td className="px-1.5 py-0.5 tabular-nums text-fg-tertiary">{have.toLocaleString()}</td>
                                      <td className={`px-1.5 py-0.5 tabular-nums ${missing > 0 ? "text-loss" : "text-fg-tertiary"}`}>
                                        {missing > 0 ? missing.toLocaleString() : "—"}
                                      </td>
                                      <td className={`px-1.5 py-0.5 text-[10px] ${statusClass}`}>
                                        {status}
                                      </td>
                                      <td className="px-1.5 py-0.5">
                                        {!isDone && onBuildInstead && missing > 0 && buildableTypeIDs?.has(m.type_id) &&
                                          buildButton(m.type_id, m.type_name)}
                                      </td>
                                    </tr>
                                  );
                                })}
                              </tbody>
                            </table>
                          </section>
                        )}

                        {/* Bound EVE jobs (task_id-linked) */}
                        {taskJobs.length > 0 && (
                          <section>
                            <div className="text-[11px] text-fg-tertiary mb-1">
                              Jobs · {taskJobs.length}
                            </div>
                            <table className="w-full text-[10px]">
                              <thead className="text-fg-tertiary">
                                <tr>
                                  {/* Same packing as the materials table above:
                                      widths on the real columns, a w-full
                                      spacer at the end to eat the slack. */}
                                  <th className="px-1.5 py-0.5 text-left w-24">{t("industryLedgerJob")}</th>
                                  <th className="px-1.5 py-0.5 text-left w-16">{t("industryLedgerRuns")}</th>
                                  <th className="px-1.5 py-0.5 text-left w-24">{t("industryLedgerCost")}</th>
                                  <th className="px-1.5 py-0.5 text-left w-24">{t("industryLedgerStatus")}</th>
                                  <th className="px-1.5 py-0.5 text-left w-28">{t("industryLedgerUpdated")}</th>
                                  <th className="px-1.5 py-0.5 text-left">{t("industryLedgerActions")}</th>
                                  <th className="px-1.5 py-0.5 w-full" />
                                </tr>
                              </thead>
                              <tbody>
                                {taskJobs.map((entry) => (
                              <tr key={`job-${entry.job_id}`} className="border-t border-eve-border/40">
                                <td className="px-1.5 py-0.5 text-fg-tertiary">#{entry.job_id}</td>
                                <td className="px-1.5 py-0.5 text-eve-accent tabular-nums">{entry.runs}</td>
                                <td className="px-1.5 py-0.5 text-fg-tertiary tabular-nums">{formatISK(entry.cost_isk || 0)}</td>
                                <td className="px-1.5 py-0.5">
                                  <span className={`px-1.5 py-0.5 text-[10px] rounded ${industryJobStatusClass(entry.status)}`}>
                                    {entry.status}
                                  </span>
                                </td>
                                <td className="px-1.5 py-0.5 text-fg-tertiary whitespace-nowrap">{formatUtcShort(entry.updated_at)}</td>
                                <td className="px-1.5 py-0.5">
                                  <div className="inline-flex gap-1">
                                    {entry.status !== "active" && entry.status !== "completed" && entry.status !== "cancelled" && (
                                      <button
                                        type="button"
                                        onClick={() => { void handleSetLedgerJobStatus(entry.job_id, "active"); }}
                                        disabled={updatingLedgerJobId === entry.job_id || updatingLedgerJobsBulk}
                                        className="px-1.5 py-0.5 text-[10px] rounded-md text-fg-secondary hover:bg-surface-2 hover:text-fg disabled:opacity-50"
                                      >
                                        {t("industryLedgerSetActive")}
                                      </button>
                                    )}
                                    {entry.status === "paused" ? (
                                      <button
                                        type="button"
                                        onClick={() => { void handleSetLedgerJobStatus(entry.job_id, "queued"); }}
                                        disabled={updatingLedgerJobId === entry.job_id || updatingLedgerJobsBulk}
                                        className="px-1.5 py-0.5 text-[10px] rounded-md text-fg-secondary hover:bg-surface-2 hover:text-fg disabled:opacity-50"
                                      >
                                        {t("industryLedgerResume")}
                                      </button>
                                    ) : (
                                      entry.status !== "completed" && entry.status !== "cancelled" && (
                                        <button
                                          type="button"
                                          onClick={() => { void handleSetLedgerJobStatus(entry.job_id, "paused"); }}
                                          disabled={updatingLedgerJobId === entry.job_id || updatingLedgerJobsBulk}
                                          className="px-1.5 py-0.5 text-[10px] rounded-md text-fg-secondary hover:bg-surface-2 hover:text-fg disabled:opacity-50"
                                        >
                                          {t("industryLedgerPause")}
                                        </button>
                                      )
                                    )}
                                    {entry.status !== "completed" && entry.status !== "cancelled" && (
                                      <button
                                        type="button"
                                        onClick={() => { void handleSetLedgerJobStatus(entry.job_id, "completed"); }}
                                        disabled={updatingLedgerJobId === entry.job_id || updatingLedgerJobsBulk}
                                        className="px-1.5 py-0.5 text-[10px] border text-profit rounded-md hover:bg-profit/10 disabled:opacity-50"
                                      >
                                        {t("industryLedgerSetCompleted")}
                                      </button>
                                    )}
                                  </div>
                                </td>
                                <td />
                              </tr>
                            ))}
                              </tbody>
                            </table>
                          </section>
                        )}
                      </td>
                    </tr>
                  )}
                </Fragment>
              );
            })}
            {sortedTasks.length === 0 && (
              <tr>
                <td colSpan={COLS} className="px-2 py-4 text-center text-fg-tertiary text-xs">
                  {t("industryLedgerTaskBoardNoTasks")}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
