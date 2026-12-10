import { useMemo } from "react";
import { useI18n } from "@/lib/i18n";
import { CopyButton } from "@/components/ui/CopyButton";
import { formatISK } from "@/lib/format";
import type {
  IndustryBlueprintPoolRecord,
  IndustryProjectSnapshot,
  IndustryTaskRecord,
  IndustryTaskStatus,
} from "@/lib/types";
import {
  deriveTaskBlockStatus,
  estimateWallClockSeconds,
  formatDuration,
  sortOperationsTasks,
  splitTaskDecryptorSuffix,
  summarizeJobRuns,
  taskConstraintNumber,
  taskConstraintRecord,
  type IndustryTaskDependencyBoard,
  type TaskBlockLevel,
  type TaskBlockStatus,
} from "./industryHelpers";

/**
 * "Do this next" card at the top of Operations.
 *
 * The task list below answers "what does the whole plan look like"; this
 * answers "what do I click in EVE right now". It picks the first task in
 * canonical Operations order that isn't finished, prefers one whose
 * materials are actually on hand, and spells out every field the in-game
 * industry window asks for — blueprint, activity, runs, ME/TE, decryptor,
 * facility — each with a copy button so nothing has to be retyped.
 */

// Two genuinely different states, and conflating them is how the card ends
// up lying: either there is something to install right now, or there isn't
// but jobs are still cooking in EVE.
type NextAction =
  | {
      kind: "task";
      task: IndustryTaskRecord;
      block: TaskBlockStatus;
      stepIndex: number;
      totalSteps: number;
      doneSteps: number;
    }
  | { kind: "none"; inFlight: number; doneSteps: number; totalSteps: number };

interface OpsNextActionCardProps {
  ledgerSnapshot: IndustryProjectSnapshot | null;
  taskDependencyBoard: IndustryTaskDependencyBoard;
  handleSetLedgerTaskStatus: (taskId: number, status: IndustryTaskStatus) => Promise<void>;
  updatingLedgerTaskId: number;
  updatingLedgerTasksBulk: boolean;
  /** Parallel job slots (Settings), for the wall-clock estimate. */
  slotCount: number;
}

// EVE's own verbs for the industry window, so the card reads like the UI
// the user is about to operate.
const ACTIVITY_VERB: Record<string, string> = {
  copy: "Copy blueprint",
  invention: "Invent",
  manufacturing: "Manufacture",
  reaction: "React",
  research_material: "Research material efficiency",
  research_time: "Research time efficiency",
};

/**
 * A labelled value with a copy button.
 *
 * The whole value used to be the button, flashing a bespoke ⧉ → ✓ glyph. It
 * is now the shared CopyButton, so this card's copy affordance looks and
 * behaves like every other one in the app.
 */
function CopyField({
  label,
  value,
  mono = false,
  accent = "text-fg",
}: {
  label: string;
  value: string;
  mono?: boolean;
  accent?: string;
}) {
  const { t } = useI18n();
  return (
    <div className="group flex min-w-0 flex-col gap-0.5">
      <span className="text-[11px] text-fg-tertiary">{label}</span>
      <span className="inline-flex min-w-0 items-center gap-1">
        <span className={`truncate text-[12px] ${mono ? "tabular-nums" : ""} ${accent}`}>{value}</span>
        <CopyButton text={value} label={`${t("copyItem")}: ${label}`} reveal="hover" />
      </span>
    </div>
  );
}

export function OpsNextActionCard({
  ledgerSnapshot,
  taskDependencyBoard,
  handleSetLedgerTaskStatus,
  updatingLedgerTaskId,
  updatingLedgerTasksBulk,
  slotCount,
}: OpsNextActionCardProps) {
  const { t } = useI18n();
  const picked = useMemo((): NextAction | null => {
    if (!ledgerSnapshot) return null;
    const ordered = sortOperationsTasks(ledgerSnapshot.tasks, taskDependencyBoard.depth_by_task);
    const finished = (tk: IndustryTaskRecord) => tk.status === "completed" || tk.status === "cancelled";
    // "active" means the job is installed and running in EVE — hours of wall
    // clock away from needing attention. It is outstanding but it is NOT the
    // next thing to install, so it can't be the card's candidate: otherwise
    // hitting "Started it" leaves the card parked on the job you just queued,
    // which is useless when you're filling slots across nine characters.
    const installable = ordered.filter((tk) => !finished(tk) && tk.status !== "active");
    const doneSteps = ordered.filter(finished).length;
    const totalSteps = ordered.length;
    if (installable.length === 0) {
      // Everything left is already running. Distinguish that from a genuinely
      // finished project — claiming "nothing left to build" while nine jobs
      // are in the oven would be a lie.
      return { kind: "none", inFlight: totalSteps - doneSteps, doneSteps, totalSteps };
    }

    const levelOf = (tk: IndustryTaskRecord): TaskBlockLevel =>
      deriveTaskBlockStatus(tk.id, ledgerSnapshot, taskDependencyBoard.prereqs_by_task).level;

    // Prefer work that can actually start: fully-stocked first, then
    // partially-stocked (a partial build still makes progress), and only
    // then fall back to the head of the queue so the card never goes blank
    // while there's installable work.
    const byLevel = (want: TaskBlockLevel) => installable.find((tk) => levelOf(tk) === want);
    const task = byLevel("ready") ?? byLevel("soft") ?? installable[0];
    return {
      kind: "task",
      task,
      block: deriveTaskBlockStatus(task.id, ledgerSnapshot, taskDependencyBoard.prereqs_by_task),
      stepIndex: ordered.findIndex((tk) => tk.id === task.id) + 1,
      totalSteps,
      doneSteps,
    };
  }, [ledgerSnapshot, taskDependencyBoard.depth_by_task, taskDependencyBoard.prereqs_by_task]);

  // Jobs bound to the picked task. Auto-split turns one long task into
  // several install-sized jobs, and the card has to say how many separate
  // installs that is — "141 runs" is not something EVE lets you queue in
  // one go.
  const taskJobs = useMemo(() => {
    if (picked?.kind !== "task") return [];
    const taskID = picked.task.id;
    return (ledgerSnapshot?.jobs ?? []).filter(
      (j) => j.task_id === taskID && j.status !== "cancelled" && j.status !== "completed",
    );
  }, [ledgerSnapshot, picked]);

  const blueprintByTypeID = useMemo(() => {
    const map = new Map<number, IndustryBlueprintPoolRecord>();
    for (const bp of ledgerSnapshot?.blueprints ?? []) map.set(bp.blueprint_type_id, bp);
    return map;
  }, [ledgerSnapshot]);

  if (!ledgerSnapshot) return null;

  if (!picked || picked.kind === "none") {
    // Nothing installable. Either the project is genuinely done, or every
    // remaining step is already running in EVE and there's simply nothing to
    // queue until one of them pops.
    const inFlight = picked?.inFlight ?? 0;
    if (inFlight > 0) {
      return (
        <div className="mt-2 px-3 py-2 rounded-[10px] bg-eve-accent/10 text-[12px] text-eve-accent">
          <span className="tabular-nums">{inFlight}</span> job{inFlight === 1 ? "" : "s"} in flight —
          nothing new to install. Mark one complete when it pops and the next step appears here.
        </div>
      );
    }
    return (
      <div className="mt-2 px-3 py-2 border rounded-md bg-profit/15 text-[12px] text-profit">
        Every task in this project is complete. Nothing left to build.
      </div>
    );
  }

  const { task, block, stepIndex, totalSteps, doneSteps } = picked;
  const level = block.level;
  const constraints = taskConstraintRecord(task.constraints);
  const bpTypeID = taskConstraintNumber(task.constraints, "blueprint_type_id");
  const bpRecord = bpTypeID > 0 ? blueprintByTypeID.get(bpTypeID) : undefined;
  const bpName = bpRecord?.blueprint_name || (bpTypeID > 0 ? `Type ${bpTypeID}` : "");
  const me = taskConstraintNumber(task.constraints, "me");
  const te = taskConstraintNumber(task.constraints, "te");
  const systemName = typeof constraints.system_name === "string" ? constraints.system_name : "";
  const runs = task.target_runs || 0;
  const perRunSeconds = taskConstraintNumber(task.constraints, "duration_seconds_per_run");
  const perRunCost = taskConstraintNumber(task.constraints, "cost_isk_per_run");
  const { base, decryptor } = splitTaskDecryptorSuffix(task.name || "", task.activity);
  const verb = ACTIVITY_VERB[task.activity] ?? task.activity;
  const busy = updatingLedgerTaskId === task.id || updatingLedgerTasksBulk;
  // One entry per install; a task that was never split is a single job.
  const jobRuns = taskJobs.length > 0 ? taskJobs.map((j) => j.runs) : [runs];
  const slots = Math.max(1, slotCount || 1);

  // ME/TE only apply to jobs run off a blueprint's efficiency; invention and
  // copying ignore them, and showing 0/0 there just invites the user to go
  // hunting for a setting that doesn't exist.
  const showEfficiency = task.activity === "manufacturing" || task.activity === "reaction";

  const levelChrome =
    level === "ready"
      ? {
          border: "border-profit/50",
          bg: "bg-profit/10",
          text: "text-profit",
          label: "READY TO START",
        }
      : level === "soft"
        ? {
            border: "border-warn/50",
            bg: "bg-warn/10",
            text: "text-warn",
            // An unfinished upstream step is the more useful headline when
            // both apply — materials can be bought, a pending invention can't.
            label: block.prereqPending > 0 ? "PARTIAL — PREREQ PENDING" : "PARTIAL — SHORT ON MATERIALS",
          }
        : level === "hard"
          ? { border: "border-loss/50", bg: "bg-loss/10", text: "text-loss", label: "BLOCKED" }
          : {
              border: "border-transparent",
              bg: "bg-surface-2",
              text: "text-fg-secondary",
              label: "NO MATERIAL PLAN",
            };

  return (
    <div className={`mt-2 border rounded-md ${levelChrome.border} ${levelChrome.bg}`}>
      <div className="flex items-center flex-wrap gap-2 px-3 py-1.5 border-b border-eve-border/40">
        <span className="text-[11px] text-fg-tertiary">Do this next</span>
        <span
          className={`px-1.5 py-0.5 text-[10px] rounded-md border font-bold ${levelChrome.border} ${levelChrome.text}`}
        >
          {levelChrome.label}
        </span>
        <span className="text-eve-border">·</span>
        <span className="text-[11px] text-fg-tertiary">
          step <span className="tabular-nums text-fg">{stepIndex}</span> of{" "}
          <span className="tabular-nums text-fg">{totalSteps}</span>
          {doneSteps > 0 && <span className="ml-1">({doneSteps} done)</span>}
        </span>

        <div className="flex-1" />

        {task.status !== "active" && (
          <button
            type="button"
            onClick={() => {
              void handleSetLedgerTaskStatus(task.id, "active");
            }}
            disabled={busy}
            className="px-2 py-0.5 text-[10px] rounded-md text-fg-secondary hover:bg-surface-2 hover:text-fg disabled:opacity-50"
          >
            Started it
          </button>
        )}
        <button
          type="button"
          onClick={() => {
            void handleSetLedgerTaskStatus(task.id, "completed");
          }}
          disabled={busy}
          className="px-2 py-0.5 text-[10px] border text-profit rounded-md hover:bg-profit/10 disabled:opacity-50"
        >
          Done
        </button>
      </div>

      <div className="px-3 py-2">
        <div className="text-[13px] text-fg font-semibold">
          {verb}
          {base ? (
            <span className="text-fg-tertiary font-normal">
              {" — "}
              {/* The verb already says the activity; drop it from the name. */}
              {base.replace(/^(manufacturing|invention|reaction|copy|research_material|research_time)\s+/i, "")}
            </span>
          ) : null}
        </div>

        <div className="mt-2 grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-x-4 gap-y-2">
          {bpName && <CopyField label="Blueprint" value={bpName} />}
          <CopyField label="Runs" value={String(runs)} mono accent="text-eve-accent" />
          {showEfficiency && (
            <div className="flex flex-col gap-0.5">
              <span className="text-[11px] text-fg-tertiary">ME / TE</span>
              <span className="text-[12px] tabular-nums text-fg">
                {me} / {te}
              </span>
            </div>
          )}
          {decryptor && <CopyField label="Decryptor" value={decryptor} accent="text-eve-accent" />}
          {systemName && <CopyField label="System" value={systemName} />}
          <div className="flex flex-col gap-0.5">
            <span className="text-[11px] text-fg-tertiary">
              {jobRuns.length > 1 ? t("industryNextTimePerJob") : t("industryNextDuration")}
            </span>
            <span className="text-[12px] tabular-nums text-fg">
              {perRunSeconds > 0 && runs > 0 ? formatDuration(perRunSeconds * Math.max(...jobRuns)) : "—"}
            </span>
          </div>
          {jobRuns.length > 1 && perRunSeconds > 0 && (
            <div
              className="flex flex-col gap-0.5"
              title={t("industryNextAllDoneTitle")}
            >
              <span className="text-[11px] text-fg-tertiary">
                {t("industryNextAllDoneIn", { slots })}
              </span>
              <span className="text-[12px] tabular-nums text-fg">
                {formatDuration(estimateWallClockSeconds(jobRuns.map((r) => r * perRunSeconds), slots))}
              </span>
            </div>
          )}
          <div className="flex flex-col gap-0.5">
            <span className="text-[11px] text-fg-tertiary">Est. job fee</span>
            <span className="text-[12px] tabular-nums text-fg">
              {perRunCost > 0 && runs > 0 ? formatISK(perRunCost * runs) : "—"}
            </span>
          </div>
        </div>

        {taskJobs.length > 1 && (
          <div className="mt-2 text-[11px] text-fg-tertiary">
            {t("industryNextQueueAs")} <span className="tabular-nums text-eve-accent">{summarizeJobRuns(jobRuns)}</span>
          </div>
        )}

        {level !== "ready" && block.reason && (
          <div className={`mt-2 text-[11px] ${levelChrome.text}`}>{block.reason}</div>
        )}
      </div>
    </div>
  );
}
