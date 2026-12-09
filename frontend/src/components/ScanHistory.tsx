import { useEffect, useState } from "react";
import { ItemRef } from "@/components/ui/ItemRef";
import { getScanHistory, deleteScanHistory, clearScanHistory, getScanHistoryResults } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { formatISK, formatMargin } from "@/lib/format";
import { useConfirmDialog } from "./ConfirmDialog";
import { useGlobalToast } from "./Toast";
import type { ScanRecord, FlipResult, ContractResult, StationTrade, RouteResult } from "@/lib/types";

interface ScanHistoryProps {
  onLoadResults?: (tab: string, results: unknown[], params: Record<string, unknown>) => void;
}

export function ScanHistory({ onLoadResults }: ScanHistoryProps) {
  const { t } = useI18n();
  const { confirm, prompt, DialogComponent } = useConfirmDialog();
  const { addToast } = useGlobalToast();
  const [history, setHistory] = useState<ScanRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [viewingResults, setViewingResults] = useState<{
    scan: ScanRecord;
    results: FlipResult[] | ContractResult[] | StationTrade[] | RouteResult[];
  } | null>(null);
  const [loadingResults, setLoadingResults] = useState(false);
  const [statusMessage, setStatusMessage] = useState<string | null>(null);

  const loadHistory = async () => {
    try {
      const data = await getScanHistory(100);
      setHistory(data);
    } catch {
      addToast(t("historyLoadError"), "error");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadHistory();
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const handleDelete = async (id: number, e: React.MouseEvent) => {
    e.stopPropagation();
    const confirmed = await confirm({
      title: t("historyDelete"),
      message: t("confirmDeleteScan"),
      confirmText: t("dialogDelete"),
      cancelText: t("dialogCancel"),
      variant: "danger",
    });
    if (!confirmed) return;
    try {
      await deleteScanHistory(id);
      setHistory((h) => h.filter((r) => r.id !== id));
      if (selectedId === id) setSelectedId(null);
      if (viewingResults?.scan.id === id) setViewingResults(null);
    } catch {
      addToast(t("historyDeleteError"), "error");
    }
  };

  const handleClearOld = async () => {
    const days = await prompt({
      title: t("clearOld"),
      message: t("clearOlderThanDays"),
      confirmText: t("dialogConfirm"),
      cancelText: t("dialogCancel"),
      inputType: "number",
      inputDefaultValue: "7",
      inputPlaceholder: "7",
    });
    if (!days) return;
    const d = parseInt(days, 10);
    if (isNaN(d) || d < 1) return;
    try {
      const result = await clearScanHistory(d);
      setStatusMessage(t("clearedScans", { count: result.deleted }));
      setTimeout(() => setStatusMessage(null), 3000);
      loadHistory();
    } catch {
      addToast(t("historyDeleteError"), "error");
    }
  };

  const handleViewResults = async (record: ScanRecord) => {
    setLoadingResults(true);
    try {
      const data = await getScanHistoryResults(record.id);
      setViewingResults({
        scan: data.scan,
        results: data.results as FlipResult[] | ContractResult[] | StationTrade[] | RouteResult[],
      });
    } catch {
      addToast(t("failedToLoadResults"), "error");
    } finally {
      setLoadingResults(false);
    }
  };

  const handleLoadToTab = () => {
    if (!viewingResults || !onLoadResults) return;
    onLoadResults(viewingResults.scan.tab, viewingResults.results, viewingResults.scan.params);
    addToast(t("historyResultsLoaded"), "success");
    setViewingResults(null);
  };

  const getTabIcon = (tab: string) => {
    switch (tab) {
      case "radius": return "🔄";
      case "region": return "🌍";
      case "contracts": return "📜";
      case "station": return "🏪";
      case "route": return "🛤️";
      default: return "📊";
    }
  };

  const getTabLabel = (tab: string) => {
    switch (tab) {
      case "radius": return t("radiusScan");
      case "region": return t("regionArbitrage");
      case "contracts": return t("historyContracts");
      case "station": return t("historyStationTrading");
      case "route": return t("historyRouteBuilder");
      default: return tab;
    }
  };

  const formatDuration = (ms: number) => {
    if (ms < 1000) return `${ms}ms`;
    if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`;
    return `${(ms / 60000).toFixed(1)}m`;
  };

  const formatDate = (timestamp: string) => {
    const date = new Date(timestamp);
    const now = new Date();
    const diff = now.getTime() - date.getTime();
    const days = Math.floor(diff / (1000 * 60 * 60 * 24));

    if (days === 0) {
      return date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
    } else if (days === 1) {
      return t("yesterday") + " " + date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
    } else if (days < 7) {
      return t("historyDaysAgo", { days });
    }
    return date.toLocaleDateString();
  };

  if (loading) {
    return (
      <div className="flex items-center justify-center h-64 text-fg-tertiary">
        {t("loading")}...
      </div>
    );
  }

  // Results viewer modal
  if (viewingResults) {
    const resultTab = viewingResults.scan.tab;
    return (
      <div className="flex flex-col h-full">
        <div className="flex items-center justify-between p-4 border-b border-eve-border">
          <div>
            <h2 className="text-lg font-medium text-fg">
              {getTabIcon(resultTab)} {getTabLabel(resultTab)}
            </h2>
            <p className="text-sm text-fg-tertiary">
              {viewingResults.scan.system} — {formatDate(viewingResults.scan.timestamp)}
            </p>
          </div>
          <div className="flex gap-2">
            {onLoadResults && (
              <button
                onClick={handleLoadToTab}
                className="px-3 py-1.5 text-sm bg-eve-accent text-eve-on-accent rounded hover:bg-eve-accent/80"
              >
                {t("loadToTab")}
              </button>
            )}
            <button
              onClick={() => setViewingResults(null)}
              className="px-3 py-1.5 text-sm bg-surface-1 border border-eve-border rounded hover:bg-eve-border/50"
            >
              {t("historyBack")}
            </button>
          </div>
        </div>

        <div className="flex-1 overflow-auto p-4">
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 sm:gap-4 mb-4">
            <div className="bg-surface-1 p-3 rounded border border-eve-border">
              <div className="text-xs text-fg-tertiary">{t("historyResults")}</div>
              <div className="text-xl tabular-nums text-fg">{viewingResults.scan.count}</div>
            </div>
            <div className="bg-surface-1 p-3 rounded border border-eve-border">
              <div className="text-xs text-fg-tertiary">{t("historyTopProfit")}</div>
              <div className="text-xl tabular-nums text-profit">{formatISK(viewingResults.scan.top_profit)}</div>
            </div>
            <div className="bg-surface-1 p-3 rounded border border-eve-border">
              <div className="text-xs text-fg-tertiary">{t("historyTotalProfit")}</div>
              <div className="text-xl tabular-nums text-profit">{formatISK(viewingResults.scan.total_profit)}</div>
            </div>
            <div className="bg-surface-1 p-3 rounded border border-eve-border">
              <div className="text-xs text-fg-tertiary">{t("historyDuration")}</div>
              <div className="text-xl tabular-nums text-fg">{formatDuration(viewingResults.scan.duration_ms)}</div>
            </div>
          </div>

          {/* Params */}
          {viewingResults.scan.params && Object.keys(viewingResults.scan.params).length > 0 && (
            <details className="mb-4">
              <summary className="cursor-pointer text-sm text-fg-tertiary hover:text-fg">
                {t("scanParameters")}
              </summary>
              <pre className="mt-2 p-3 bg-eve-bg rounded text-xs text-fg-tertiary overflow-auto">
                {JSON.stringify(viewingResults.scan.params, null, 2)}
              </pre>
            </details>
          )}

          {/* Tab-specific results preview */}
          <div className="text-sm text-fg-tertiary mb-2">
            {t("resultsPreview")} ({(viewingResults.results || []).length} {t("historyItems")})
          </div>
          <div className="overflow-auto max-h-96 border border-eve-border rounded">
            {renderResultsTable(resultTab, viewingResults.results || [], t)}
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="flex flex-col h-full">
      {DialogComponent}
      
      {/* Status message */}
      {statusMessage && (
        <div className="absolute top-4 right-4 px-4 py-2 bg-eve-accent/20 border border-eve-accent/30 rounded-md text-sm text-eve-accent z-50">
          {statusMessage}
        </div>
      )}
      
      {/* Header */}
      <div className="flex items-center justify-between p-4 border-b border-eve-border">
        <h2 className="text-lg font-medium text-fg">{t("scanHistory")}</h2>
        <div className="flex gap-2">
          <button
            onClick={loadHistory}
            className="px-3 py-1.5 text-sm bg-surface-1 border border-eve-border rounded hover:bg-eve-border/50"
          >
            {t("historyRefresh")}
          </button>
          <button
            onClick={handleClearOld}
            className="px-3 py-1.5 text-sm bg-surface-1 border border-eve-border rounded hover:bg-loss/20 text-loss"
          >
            {t("clearOld")}
          </button>
        </div>
      </div>

      {/* History list */}
      {history.length === 0 ? (
        <div className="flex-1 flex items-center justify-center text-fg-tertiary">
          {t("noScanHistory")}
        </div>
      ) : (
        <div className="flex-1 overflow-auto">
          <table className="w-full text-sm">
            <thead className="bg-surface-1 sticky top-0">
              <tr>
                <th className="text-left p-3 border-b border-eve-border">{t("historyType")}</th>
                <th className="text-left p-3 border-b border-eve-border">{t("historyLocation")}</th>
                <th className="text-right p-3 border-b border-eve-border">{t("historyResults")}</th>
                <th className="text-right p-3 border-b border-eve-border">{t("historyTopProfit")}</th>
                <th className="text-right p-3 border-b border-eve-border">{t("historyTotalProfit")}</th>
                <th className="text-right p-3 border-b border-eve-border">{t("historyDuration")}</th>
                <th className="text-left p-3 border-b border-eve-border">{t("historyTime")}</th>
                <th className="p-3 border-b border-eve-border w-24"></th>
              </tr>
            </thead>
            <tbody>
              {history.map((record) => (
                <tr
                  key={record.id}
                  className={`hover:bg-eve-accent/5 cursor-pointer ${
                    selectedId === record.id ? "bg-eve-accent/10" : ""
                  }`}
                  onClick={() => setSelectedId(selectedId === record.id ? null : record.id)}
                >
                  <td className="p-3 border-b border-eve-border/40">
                    <span className="mr-2">{getTabIcon(record.tab)}</span>
                    {getTabLabel(record.tab)}
                  </td>
                  <td className="p-3 border-b border-eve-border/40 text-fg">
                    {record.system}
                  </td>
                  <td className="p-3 border-b border-eve-border/40 text-right tabular-nums">
                    {record.count}
                  </td>
                  <td className="p-3 border-b border-eve-border/40 text-right tabular-nums text-profit">
                    {formatISK(record.top_profit)}
                  </td>
                  <td className="p-3 border-b border-eve-border/40 text-right tabular-nums text-profit">
                    {formatISK(record.total_profit || 0)}
                  </td>
                  <td className="p-3 border-b border-eve-border/40 text-right tabular-nums text-fg-tertiary">
                    {formatDuration(record.duration_ms || 0)}
                  </td>
                  <td className="p-3 border-b border-eve-border/40 text-fg-tertiary">
                    {formatDate(record.timestamp)}
                  </td>
                  <td className="p-3 border-b border-eve-border/40">
                    <div className="flex gap-1 justify-end">
                      <button
                        onClick={(e) => {
                          e.stopPropagation();
                          handleViewResults(record);
                        }}
                        disabled={loadingResults}
                        className="px-2 py-1 text-xs bg-eve-accent/20 text-eve-accent rounded hover:bg-eve-accent/30"
                        title={t("viewResults")}
                      >
                        {loadingResults ? "..." : t("historyView")}
                      </button>
                      <button
                        onClick={(e) => handleDelete(record.id, e)}
                        className="px-2 py-1 text-xs bg-loss/20 text-loss rounded hover:bg-loss/30"
                        title={t("historyDelete")}
                      >
                        ✕
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

/* ---------- Tab-specific result preview tables ---------- */

type TFn = (key: any, params?: Record<string, any>) => string;

function renderResultsTable(
  tab: string,
  results: unknown[],
  t: TFn,
) {
  const items = results.slice(0, 50);
  const moreCount = results.length - 50;

  switch (tab) {
    case "station":
      return <StationPreview items={items as StationTrade[]} more={moreCount} t={t} />;
    case "route":
      return <RoutePreview items={items as RouteResult[]} more={moreCount} t={t} />;
    case "contracts":
      return <ContractPreview items={items as ContractResult[]} more={moreCount} t={t} />;
    default:
      return <FlipPreview items={items as FlipResult[]} more={moreCount} t={t} />;
  }
}

function FlipPreview({ items, more, t }: { items: FlipResult[]; more: number; t: TFn }) {
  return (
    <table className="w-full text-xs">
      <thead className="bg-surface-1 sticky top-0">
        <tr>
          <th className="text-left p-2 border-b border-eve-border">{t("colItemName")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyProfit")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyMargin")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyJumps")}</th>
        </tr>
      </thead>
      <tbody>
        {items.map((r, i) => (
          <tr key={i} className="group hover:bg-eve-accent/5">
            <td className="max-w-[220px] p-2 border-b border-eve-border/40">
              <ItemRef
                typeId={r.TypeID}
                name={r.TypeName}
                iconSize={16}
                market
                copyName
                reveal="hover"
                marketLabel={t("openMarketHint")}
              />
            </td>
            <td className="p-2 border-b border-eve-border/40 text-right text-profit tabular-nums">{formatISK(r.TotalProfit)}</td>
            <td className="p-2 border-b border-eve-border/40 text-right tabular-nums">{formatMargin(r.MarginPercent)}</td>
            <td className="p-2 border-b border-eve-border/40 text-right tabular-nums text-fg-tertiary">{r.TotalJumps ?? "—"}</td>
          </tr>
        ))}
      </tbody>
      {more > 0 && <MoreRow colSpan={4} count={more} t={t} />}
    </table>
  );
}

function StationPreview({ items, more, t }: { items: StationTrade[]; more: number; t: TFn }) {
  return (
    <table className="w-full text-xs">
      <thead className="bg-surface-1 sticky top-0">
        <tr>
          <th className="text-left p-2 border-b border-eve-border">{t("colItemName")}</th>
          <th className="text-left p-2 border-b border-eve-border">{t("historyStation")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyCTS")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyProfit")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyMargin")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historySDS")}</th>
        </tr>
      </thead>
      <tbody>
        {items.map((r, i) => (
          <tr key={i} className="group hover:bg-eve-accent/5">
            <td className="max-w-[220px] p-2 border-b border-eve-border/40">
              <ItemRef
                typeId={r.TypeID}
                name={r.TypeName}
                iconSize={16}
                market
                copyName
                reveal="hover"
                marketLabel={t("openMarketHint")}
              />
            </td>
            <td className="p-2 border-b border-eve-border/40 text-fg-tertiary truncate max-w-[150px]">{r.StationName}</td>
            <td className="p-2 border-b border-eve-border/40 text-right tabular-nums text-eve-accent">{r.CTS?.toFixed(1) ?? "—"}</td>
            <td className="p-2 border-b border-eve-border/40 text-right text-profit tabular-nums">{formatISK(r.TotalProfit)}</td>
            <td className="p-2 border-b border-eve-border/40 text-right tabular-nums">{formatMargin(r.MarginPercent)}</td>
            <td className="p-2 border-b border-eve-border/40 text-right tabular-nums">{r.SDS ?? "—"}</td>
          </tr>
        ))}
      </tbody>
      {more > 0 && <MoreRow colSpan={6} count={more} t={t} />}
    </table>
  );
}

function ContractPreview({ items, more, t }: { items: ContractResult[]; more: number; t: TFn }) {
  return (
    <table className="w-full text-xs">
      <thead className="bg-surface-1 sticky top-0">
        <tr>
          <th className="text-left p-2 border-b border-eve-border">{t("colItemName")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyProfit")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyMargin")}</th>
          <th className="text-left p-2 border-b border-eve-border">{t("historyStation")}</th>
        </tr>
      </thead>
      <tbody>
        {items.map((r, i) => (
          <tr key={i} className="hover:bg-eve-accent/5">
            <td className="p-2 border-b border-eve-border/40">{r.Title || "Unknown"}</td>
            <td className="p-2 border-b border-eve-border/40 text-right text-profit tabular-nums">{formatISK(r.Profit)}</td>
            <td className="p-2 border-b border-eve-border/40 text-right tabular-nums">{formatMargin(r.MarginPercent)}</td>
            <td className="p-2 border-b border-eve-border/40 text-fg-tertiary truncate max-w-[150px]">{r.StationName}</td>
          </tr>
        ))}
      </tbody>
      {more > 0 && <MoreRow colSpan={4} count={more} t={t} />}
    </table>
  );
}

function RoutePreview({ items, more, t }: { items: RouteResult[]; more: number; t: TFn }) {
  return (
    <table className="w-full text-xs">
      <thead className="bg-surface-1 sticky top-0">
        <tr>
          <th className="text-left p-2 border-b border-eve-border">{t("historyRoute")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyHops")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyJumps")}</th>
          <th className="text-right p-2 border-b border-eve-border">{t("historyProfit")}</th>
          <th className="text-right p-2 border-b border-eve-border">ISK/{t("historyJumps")}</th>
        </tr>
      </thead>
      <tbody>
        {items.map((r, i) => {
          const label = r.Hops?.length > 0
            ? `${r.Hops[0].SystemName} → ${r.Hops[r.Hops.length - 1].DestSystemName || r.Hops[r.Hops.length - 1].SystemName}`
            : `Route #${i + 1}`;
          return (
            <tr key={i} className="hover:bg-eve-accent/5">
              <td className="p-2 border-b border-eve-border/40">{label}</td>
              <td className="p-2 border-b border-eve-border/40 text-right tabular-nums">{r.HopCount}</td>
              <td className="p-2 border-b border-eve-border/40 text-right tabular-nums">{r.TotalJumps}</td>
              <td className="p-2 border-b border-eve-border/40 text-right text-profit tabular-nums">{formatISK(r.TotalProfit)}</td>
              <td className="p-2 border-b border-eve-border/40 text-right tabular-nums text-fg-tertiary">{formatISK(r.ProfitPerJump)}</td>
            </tr>
          );
        })}
      </tbody>
      {more > 0 && <MoreRow colSpan={5} count={more} t={t} />}
    </table>
  );
}

function MoreRow({ colSpan, count, t }: { colSpan: number; count: number; t: TFn }) {
  if (count <= 0) return null;
  return (
    <tfoot>
      <tr>
        <td colSpan={colSpan} className="p-2 text-center text-xs text-fg-tertiary bg-surface-1">
          ... {t("andMore", { count })}
        </td>
      </tr>
    </tfoot>
  );
}
