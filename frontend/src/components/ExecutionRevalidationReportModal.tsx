import { useCallback } from "react";
import { ItemRef } from "@/components/ui/ItemRef";
import { formatISK } from "@/lib/format";
import type {
  ExecutionRevalidationReport,
  ExecutionRevalidationRow,
  ExecutionRevalidationStatus,
} from "@/lib/types";
import { Modal } from "./Modal";
import { useGlobalToast } from "./Toast";
import { useI18n } from "@/lib/i18n";

interface ExecutionRevalidationReportModalProps {
  open: boolean;
  report: ExecutionRevalidationReport | null;
  onClose: () => void;
}

function statusClass(status: ExecutionRevalidationStatus): string {
  switch (status) {
    case "SAFE":
      return "bg-profit/15 text-profit";
    case "CHANGED":
      return "bg-warn/15 text-warn";
    case "DANGER":
      return "bg-loss/15 text-loss";
    default:
      return "border-eve-border bg-surface-1 text-fg-tertiary";
  }
}

function signedIsk(value: number): string {
  const sign = value > 0 ? "+" : "";
  return `${sign}${formatISK(value)}`;
}

function finalStatus(report: ExecutionRevalidationReport): ExecutionRevalidationStatus {
  if (report.danger > 0) return "DANGER";
  if (report.changed > 0) return "CHANGED";
  return "SAFE";
}

function finalSignalText(status: ExecutionRevalidationStatus): string {
  switch (status) {
    case "SAFE":
      return "SAFE to undock from the current quote set.";
    case "CHANGED":
      return "CHANGED rows need review before undock.";
    case "DANGER":
      return "DANGER rows should be removed before undock.";
    default:
      return "Review revalidation before undock.";
  }
}

function moveClass(oldValue: number, newValue: number, higherIsBetter: boolean): string {
  if (newValue === oldValue) return "text-fg-tertiary";
  const improved = higherIsBetter ? newValue > oldValue : newValue < oldValue;
  return improved ? "text-profit" : "text-loss";
}

function copyableRows(report: ExecutionRevalidationReport): ExecutionRevalidationRow[] {
  return report.rows.filter((row) => !row.avoid && row.nowQty > 0);
}

export function ExecutionRevalidationReportModal({
  open,
  report,
  onClose,
}: ExecutionRevalidationReportModalProps) {
  const { t } = useI18n();
  const { addToast } = useGlobalToast();

  const copyReport = useCallback(async () => {
    if (!report) return;
    const lines: string[] = [];
    const signal = finalStatus(report);
    lines.push(`Revalidate before undock - ${new Date(report.createdAt).toLocaleString()}`);
    lines.push(`Final signal: ${signal}`);
    lines.push(`Safe: ${report.safe}, changed: ${report.changed}, danger: ${report.danger}`);
    lines.push(`Old profit: ${Math.round(report.totalOldProfit).toLocaleString()} ISK`);
    lines.push(`Now profit: ${Math.round(report.totalNowProfit).toLocaleString()} ISK`);
    lines.push(`Delta: ${Math.round(report.totalDeltaProfit).toLocaleString()} ISK`);
    lines.push("");
    for (const row of report.rows) {
      lines.push(
        `${row.status}\t${row.avoid ? "AVOID" : "OK"}\t${row.row.TypeName}\tqty ${row.oldQty}->${row.nowQty}\tbuy ${Math.round(row.oldBuy).toLocaleString()}->${Math.round(row.nowBuy).toLocaleString()}\tsell ${Math.round(row.oldSell).toLocaleString()}->${Math.round(row.nowSell).toLocaleString()}\tprofit ${Math.round(row.oldProfit).toLocaleString()}->${Math.round(row.nowProfit).toLocaleString()} ISK\t${row.reasons.join(", ")}`,
      );
    }
    await navigator.clipboard.writeText(lines.join("\n"));
    addToast("Revalidation report copied", "success", 2200);
  }, [addToast, report]);

  const copyMultibuy = useCallback(async () => {
    if (!report) return;
    const byName = new Map<string, number>();
    for (const row of copyableRows(report)) {
      const itemName = String(row.row.TypeName ?? "").replace(/\s+/g, " ").trim();
      const qty = Math.floor(row.nowQty);
      if (!itemName || qty <= 0) continue;
      byName.set(itemName, (byName.get(itemName) ?? 0) + qty);
    }
    const lines = Array.from(byName.entries()).map(([name, qty]) => `${name}\t${qty}`);
    if (lines.length === 0) {
      addToast("No executable rows to copy", "info", 2200);
      return;
    }
    await navigator.clipboard.writeText(lines.join("\n"));
    addToast(`Copied ${lines.length} executable rows`, "success", 2200);
  }, [addToast, report]);

  if (!report) return null;

  const executableRows = copyableRows(report);
  const signal = finalStatus(report);

  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Revalidate before undock"
      width="max-w-7xl"
      allowFullscreen
      defaultFullscreen
    >
      <div className="p-4 flex flex-col gap-4">
        <div className={`rounded-[10px] p-3 ${statusClass(signal)}`}>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="text-[11px] opacity-80">Final signal</div>
              <div className="tabular-nums text-lg">{signal}</div>
            </div>
            <div className="text-sm">{finalSignalText(signal)}</div>
          </div>
        </div>

        <div className="grid grid-cols-2 md:grid-cols-6 gap-2 text-xs">
          <div className="rounded-[10px] bg-profit/10 p-3">
            <div className="text-fg-tertiary">Safe</div>
            <div className="text-profit tabular-nums text-xl">{report.safe}</div>
          </div>
          <div className="rounded-[10px] bg-warn/10 p-3">
            <div className="text-fg-tertiary">Changed</div>
            <div className="text-warn tabular-nums text-xl">{report.changed}</div>
          </div>
          <div className="rounded-[10px] bg-loss/10 p-3">
            <div className="text-fg-tertiary">Danger</div>
            <div className="text-loss tabular-nums text-xl">{report.danger}</div>
          </div>
          <div className="rounded-[10px] bg-surface-1 p-3">
            <div className="text-fg-tertiary">Old profit</div>
            <div className="text-fg tabular-nums">{formatISK(report.totalOldProfit)}</div>
          </div>
          <div className="rounded-[10px] bg-surface-1 p-3">
            <div className="text-fg-tertiary">Now profit</div>
            <div className="text-fg tabular-nums">{formatISK(report.totalNowProfit)}</div>
          </div>
          <div className="rounded-[10px] bg-surface-1 p-3">
            <div className="text-fg-tertiary">Delta</div>
            <div
              className={`tabular-nums ${report.totalDeltaProfit >= 0 ? "text-profit" : "text-loss"}`}
            >
              {signedIsk(report.totalDeltaProfit)}
            </div>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => void copyMultibuy()}
            disabled={executableRows.length === 0}
            className="px-3 py-1.5 rounded-md bg-eve-accent text-eve-on-accent hover:opacity-90 transition-colors disabled:opacity-50 disabled:cursor-not-allowed text-xs font-semibold"
          >
            Copy non-danger multibuy
          </button>
          <button
            type="button"
            onClick={() => void copyReport()}
            className="px-3 py-1.5 rounded-md text-fg-secondary hover:bg-surface-2 hover:text-fg transition-colors text-xs font-semibold"
          >
            Copy report
          </button>
          <span className="text-xs text-fg-tertiary">
            Recomputed against the current market order cache/ESI state. ESI can still cache market data.
          </span>
        </div>

        <div className="rounded-[10px] bg-surface-1 overflow-auto">
          <table className="w-full min-w-[1280px] text-xs">
            <thead className="bg-surface-1 border-b border-eve-border text-fg-tertiary">
              <tr>
                <th className="text-left px-2 py-2">Status</th>
                <th className="text-left px-2 py-2">Action</th>
                <th className="text-left px-2 py-2">Item</th>
                <th className="text-right px-2 py-2">Qty</th>
                <th className="text-right px-2 py-2">{t("execRevalidationBuyScanQuote")}</th>
                <th className="text-right px-2 py-2">{t("execRevalidationSellScanQuote")}</th>
                <th className="text-right px-2 py-2">Old profit</th>
                <th className="text-right px-2 py-2">Now profit</th>
                <th className="text-right px-2 py-2">Delta</th>
                <th className="text-left px-2 py-2">Warnings</th>
              </tr>
            </thead>
            <tbody>
              {report.rows.map((row) => (
                <tr key={row.key} className="group border-b border-eve-border/40 last:border-b-0">
                  <td className="px-2 py-2">
                    <span
                      className={`inline-flex items-center px-2 py-0.5 rounded-md tabular-nums text-[11px] ${statusClass(row.status)}`}
                    >
                      {row.status}
                    </span>
                  </td>
                  <td className="px-2 py-2">
                    <span
                      className={`inline-flex items-center px-2 py-0.5 rounded-md tabular-nums text-[11px] ${
                        row.avoid
                          ? "bg-loss/15 text-loss"
                          : "bg-profit/15 text-profit"
                      }`}
                    >
                      {row.avoid ? "AVOID" : "OK"}
                    </span>
                  </td>
                  <td className="max-w-[280px] px-2 py-2 text-fg">
                    <ItemRef
                      typeId={row.row.TypeID}
                      name={row.row.TypeName}
                      iconSize={16}
                      market
                      copyName
                      reveal="hover"
                      marketLabel={t("openMarketHint")}
                      subtitle={`${row.row.BuyStation} -> ${row.row.SellStation}`}
                    />
                  </td>
                  <td className="px-2 py-2 text-right tabular-nums text-fg">
                    <div
                      className={row.qtyChanged ? "text-warn" : "text-fg"}
                    >
                      {row.oldQty.toLocaleString()} -&gt; {row.nowQty.toLocaleString()}
                    </div>
                    {row.qtyChanged && (
                      <div className="text-[10px] text-warn/80">changed</div>
                    )}
                  </td>
                  <td className="px-2 py-2 text-right tabular-nums">
                    <div className="text-fg-tertiary">{formatISK(row.oldBuy)}</div>
                    <div className={moveClass(row.oldBuy, row.nowBuy, false)}>
                      {formatISK(row.nowBuy)}
                    </div>
                  </td>
                  <td className="px-2 py-2 text-right tabular-nums">
                    <div className="text-fg-tertiary">{formatISK(row.oldSell)}</div>
                    <div className={moveClass(row.oldSell, row.nowSell, true)}>
                      {formatISK(row.nowSell)}
                    </div>
                  </td>
                  <td className="px-2 py-2 text-right tabular-nums text-fg-tertiary">
                    {formatISK(row.oldProfit)}
                  </td>
                  <td className="px-2 py-2 text-right tabular-nums text-fg">
                    {formatISK(row.nowProfit)}
                  </td>
                  <td
                    className={`px-2 py-2 text-right tabular-nums ${
                      row.deltaProfit >= 0 ? "text-profit" : "text-loss"
                    }`}
                  >
                    {signedIsk(row.deltaProfit)}
                  </td>
                  <td className="px-2 py-2 text-fg-tertiary max-w-[320px]">
                    {row.reasons.join(", ")}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </Modal>
  );
}
