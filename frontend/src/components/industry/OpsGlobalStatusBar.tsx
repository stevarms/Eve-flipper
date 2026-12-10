import { useMemo } from "react";
import { formatISK, formatISKFull } from "@/lib/format";
import { useI18n } from "@/lib/i18n";
import type { IndustryLedger, IndustryProjectSnapshot } from "@/lib/types";
import {
  deriveProjectValuation,
  deriveTaskBlockStatus,
  type IndustryTaskDependencyBoard,
} from "./industryHelpers";

/**
 * Compact single-line status strip for the Operations tab. Replaces the
 * IndustryWorkspaceStatusBoards' 3 chip-strip cards with a one-line
 * "6 tasks · 2 ready · 3 soft · 1 hard · 3 active jobs · Settings ▸".
 * Answers "how am I doing overall / am I blocked?" at a glance.
 */

interface OpsGlobalStatusBarProps {
  ledgerSnapshot: IndustryProjectSnapshot | null;
  ledgerData: IndustryLedger | null;
  taskDependencyBoard: IndustryTaskDependencyBoard;
  onOpenSettings: () => void;
  settingsOpen: boolean;
}

export function OpsGlobalStatusBar({
  ledgerSnapshot,
  ledgerData,
  taskDependencyBoard,
  onOpenSettings,
  settingsOpen,
}: OpsGlobalStatusBarProps) {
  const counts = useMemo(() => {
    if (!ledgerSnapshot) {
      return { total: 0, ready: 0, soft: 0, hard: 0, unknown: 0 };
    }
    let ready = 0;
    let soft = 0;
    let hard = 0;
    let unknown = 0;
    for (const task of ledgerSnapshot.tasks) {
      if (task.status === "completed" || task.status === "cancelled") {
        continue; // completed/cancelled tasks aren't blockers — omit from block counts
      }
      const level = deriveTaskBlockStatus(task.id, ledgerSnapshot, taskDependencyBoard.prereqs_by_task).level;
      if (level === "ready") ready++;
      else if (level === "soft") soft++;
      else if (level === "hard") hard++;
      else unknown++;
    }
    return {
      total: ledgerSnapshot.tasks.length,
      ready,
      soft,
      hard,
      unknown,
    };
  }, [ledgerSnapshot, taskDependencyBoard.prereqs_by_task]);

  const valuation = useMemo(() => deriveProjectValuation(ledgerSnapshot), [ledgerSnapshot]);

  const activeJobs = ledgerData?.active ?? 0;

  const { t } = useI18n();
  const hasValue = valuation.hasRevenueEstimate || valuation.totalCost > 0;
  const stat = (n: number, label: string, cls: string) => (
    <span className={cls}>
      <span className="tabular-nums font-semibold">{n}</span> <span className="text-fg-tertiary">{label}</span>
    </span>
  );
  const sep = <span className="text-eve-border">·</span>;

  // One strip: where the steps stand on the left, what the batch is worth
  // on the right. The step total and progress live in the batch header.
  return (
    <div className="flex items-center flex-wrap gap-x-3 gap-y-1 px-3 py-2 rounded-[10px] bg-surface-1 text-[11px]">
      {stat(counts.ready, t("industryStatusReady"), "text-profit")}
      {sep}
      {stat(counts.soft, t("industryStatusPartial"), "text-warn")}
      {sep}
      {stat(counts.hard, t("industryStatusBlocked"), "text-loss")}
      {counts.unknown > 0 && (
        <>
          {sep}
          {stat(counts.unknown, t("industryStatusUnknown"), "text-fg-secondary")}
        </>
      )}
      {sep}
      {stat(activeJobs, t("industryStatusRunningInEve"), "text-eve-accent")}

      <div className="flex-1" />

      {hasValue && (
        <div className="flex items-center flex-wrap gap-x-3 gap-y-1">
          <span className="text-fg-tertiary">
            {t("industryStatusRevenue")}{" "}
            {valuation.hasRevenueEstimate ? (
              <span className="text-fg font-semibold tabular-nums" title={`${formatISKFull(valuation.expectedRevenue)} ISK`}>
                {formatISK(valuation.expectedRevenue)}
              </span>
            ) : (
              <span className="italic">{t("industryStatusNotEstimated")}</span>
            )}
          </span>
          <span
            className="text-fg-tertiary"
            title={t("industryStatusCostTitle", {
              materials: formatISKFull(valuation.materialCost),
              fees: formatISKFull(valuation.jobCost),
            })}
          >
            {t("industryStatusCost")}{" "}
            <span className="text-fg font-semibold tabular-nums">{formatISK(valuation.totalCost)}</span>
          </span>
          {valuation.hasRevenueEstimate && (
            <span className="text-fg-tertiary">
              {t("industryStatusProfit")}{" "}
              <span
                className={`font-semibold tabular-nums ${valuation.expectedProfit >= 0 ? "text-profit" : "text-loss"}`}
                title={`${formatISKFull(valuation.expectedProfit)} ISK`}
              >
                {formatISK(valuation.expectedProfit)}
              </span>{" "}
              <span className={valuation.expectedProfit >= 0 ? "text-profit/70" : "text-loss/70"}>
                ({(valuation.marginPct * 100).toFixed(1)}%)
              </span>
            </span>
          )}
          {valuation.remainingBuyCost > 0 && (
            <span className="text-fg-tertiary" title={t("industryStatusStillToBuyTitle")}>
              {t("industryStatusStillToBuy")}{" "}
              <span className="text-warn font-semibold tabular-nums" title={`${formatISKFull(valuation.remainingBuyCost)} ISK`}>
                {formatISK(valuation.remainingBuyCost)}
              </span>
            </span>
          )}
        </div>
      )}

      <button
        type="button"
        onClick={onOpenSettings}
        className={`px-2 py-0.5 text-[11px] rounded-md transition-colors ${
          settingsOpen ? "bg-eve-accent/15 text-eve-accent" : "text-fg-tertiary hover:bg-surface-2 hover:text-fg"
        }`}
        title="Scheduler + rebalance defaults"
      >
        Settings {settingsOpen ? "▾" : "▸"}
      </button>
    </div>
  );
}
