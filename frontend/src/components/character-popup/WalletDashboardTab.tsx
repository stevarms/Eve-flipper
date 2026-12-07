import { useEffect, useMemo, useRef, useState } from "react";
import { useI18n } from "@/lib/i18n";
import { ItemRef } from "@/components/ui/ItemRef";
import { useAchievements } from "../achievements/AchievementsProvider";
import { getEveLedgerDashboard, type CharacterScope } from "../../lib/api";
import { type TranslationKey } from "../../lib/i18n";
import type {
  EveLedgerCategory,
  EveLedgerCurvePoint,
  EveLedgerDashboard,
  EveLedgerInventoryItem,
} from "../../lib/types";
import { StatCard } from "./shared";
import { Segmented as UISegmented } from "@/components/ui/stat";
import { LoadingBlock } from "@/components/ui/LoadingBlock";

type LedgerWindow = 30 | 90 | 180 | 365;
type LedgerPeriod = "daily" | "weekly" | "monthly";
type LedgerChartMode = "capital" | "cashflow" | "pnl";
type LedgerTooltipTone = "good" | "bad" | "warn" | "info" | "dim";

interface LedgerChartTooltip {
  x: number;
  leftPct: number;
  topPct: number;
  period: string;
  subtitle: string;
  rows: Array<{ label: string; value: string; tone?: LedgerTooltipTone }>;
}

interface WalletDashboardTabProps {
  characterScope: CharacterScope;
  formatIsk: (v: number) => string;
  t: (key: TranslationKey, params?: Record<string, string | number>) => string;
  onOpenPaperTradeJournal?: () => void;
}

export function WalletDashboardTab({ characterScope, formatIsk, t, onOpenPaperTradeJournal }: WalletDashboardTabProps) {
  const [windowDays, setWindowDays] = useState<LedgerWindow>(90);
  const [period, setPeriod] = useState<LedgerPeriod>("daily");
  const [chartMode, setChartMode] = useState<LedgerChartMode>("capital");
  const [salesTax, setSalesTax] = useState(7.5);
  const [brokerFee, setBrokerFee] = useState(1);
  const [data, setData] = useState<EveLedgerDashboard | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const { trackAchievementEvent } = useAchievements();
  const archiveAchievementKeyRef = useRef("");

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    getEveLedgerDashboard(windowDays, {
      salesTax,
      brokerFee,
      characterId: characterScope,
    })
      .then((next) => {
        if (!cancelled) setData(next);
      })
      .catch((e) => {
        if (!cancelled) setError(e instanceof Error ? e.message : "failed to fetch ledger");
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [windowDays, salesTax, brokerFee, characterScope]);

  const curve = useMemo(() => {
    if (!data) return [];
    if (period === "weekly") return data.weekly ?? [];
    if (period === "monthly") return data.monthly ?? [];
    return data.daily ?? [];
  }, [data, period]);

  useEffect(() => {
    const archive = data?.archive;
    if (!archive?.enabled) return;
    const coverageDays = Math.max(0, archive.archive_coverage_days ?? 0);
    const syncStreakDays = archive.transaction_rows > 0 && archive.journal_rows > 0 ? Math.min(30, Math.floor(coverageDays)) : 0;
    const fallbackUsed = !!archive.archive_fallback_used;
    const key = [
      Math.round(coverageDays),
      archive.transaction_rows,
      archive.journal_rows,
      Math.round(archive.transaction_turnover_isk ?? 0),
      syncStreakDays,
      fallbackUsed ? 1 : 0,
    ].join(":");
    if (archiveAchievementKeyRef.current === key) return;
    archiveAchievementKeyRef.current = key;
    void trackAchievementEvent("ledger_archive_updated", {
      archiveCoverageDays: coverageDays,
      archivedTransactions: archive.transaction_rows,
      archivedJournalEntries: archive.journal_rows,
      archiveTransactionTurnoverISK: archive.transaction_turnover_isk ?? 0,
      archiveSyncStreakDays: syncStreakDays,
      rateLimitArchiveFallback: fallbackUsed,
    });
  }, [data?.archive, trackAchievementEvent]);

  if (loading && !data) {
    return (
      <LoadingBlock label={`${t("loading")}…`} fill />
    );
  }

  if (error && !data) {
    return <div className="flex items-center justify-center h-full text-loss text-xs">{error}</div>;
  }

  if (!data) {
    return <div className="flex items-center justify-center h-full text-fg-tertiary text-xs">{t("ledgerNoCashflow")}</div>;
  }

  const summary = data.summary;
  const archive = data.archive;
  const tradingTone = summary.trading_pnl_isk >= 0 ? "text-profit" : "text-loss";
  const otherTone = summary.other_net_isk >= 0 ? "text-profit" : "text-loss";
  const mtmTone = summary.unrealized_pnl_isk >= 0 ? "text-profit" : "text-loss";
  const archiveTone = archive?.using_archive ? "text-eve-accent" : "text-fg-tertiary";

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <div className="text-sm font-semibold text-fg">Wallet / cashflow ledger</div>
          <div className="text-[11px] text-fg-tertiary/80">
            Journal categories, trading P&L, inventory mark-to-market and capital curve.
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {onOpenPaperTradeJournal && (
            <button
              type="button"
              onClick={onOpenPaperTradeJournal}
              className="h-7 rounded-md bg-surface-2 px-3 text-xs text-fg-secondary hover:text-fg"
              title="Open saved Mission Control trades"
            >
              Paper Trade Journal
            </button>
          )}
          <Segmented
            values={[30, 90, 180, 365] as const}
            active={windowDays}
            label={(v) => `${v}d`}
            onChange={setWindowDays}
          />
          <Segmented
            values={["daily", "weekly", "monthly"] as const}
            active={period}
            label={(v) => v.slice(0, 1).toUpperCase() + v.slice(1)}
            onChange={setPeriod}
          />
          <NumberControl label={t("pnlSalesTax")} value={salesTax} onChange={setSalesTax} />
          <NumberControl label={t("pnlBrokerFee")} value={brokerFee} onChange={setBrokerFee} />
        </div>
      </div>

      {data.warnings && data.warnings.length > 0 && (
        <div className="rounded-[10px] bg-warn/10 px-3 py-2 text-[11px] text-warn">
          {data.warnings.slice(0, 3).join(" / ")}
        </div>
      )}

      <div className="grid grid-cols-2 xl:grid-cols-6 gap-3">
        <StatCard label="Estimated capital" value={`${formatIsk(summary.estimated_capital_isk)} ISK`} color="text-profit" large />
        <StatCard label={t("charWallet")} value={`${formatIsk(summary.wallet_isk)} ISK`} />
        <StatCard label="Trading P&L" value={`${signed(formatIsk, summary.trading_pnl_isk)} ISK`} color={tradingTone} />
        <StatCard label="Other net" value={`${signed(formatIsk, summary.other_net_isk)} ISK`} color={otherTone} />
        <StatCard label="Inventory MTM" value={`${formatIsk(summary.inventory_mtm_isk)} ISK`} subvalue={`${summary.priced_asset_types}/${summary.asset_types} priced`} color="text-eve-accent" />
        <StatCard label="Unrealized" value={`${signed(formatIsk, summary.unrealized_pnl_isk)} ISK`} color={mtmTone} />
      </div>

      <div className="grid grid-cols-2 xl:grid-cols-4 gap-3">
        <StatCard label="Journal income" value={`${formatIsk(summary.journal_income_isk)} ISK`} color="text-profit" />
        <StatCard label="Journal outgoing" value={`${formatIsk(summary.journal_outgoing_isk)} ISK`} color="text-loss" />
        <StatCard label={t("ledgerOpenBuy")} value={`${formatIsk(summary.buy_orders_value_isk)} ISK`} color="text-warn" />
        <StatCard label={t("ledgerOpenSell")} value={`${formatIsk(summary.sell_orders_value_isk)} ISK`} color="text-eve-accent" />
      </div>

      {archive && (
        <section className="rounded-[10px] bg-surface-1 p-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="text-[11px] text-fg-tertiary">{t("walletArchiveTitle")}</div>
              <div className="text-[11px] text-fg-tertiary/80">
                {t("walletArchiveDescription")}
              </div>
            </div>
            <div className={`text-xs ${archiveTone}`}>
              {archive.source.replace("+", " + ")}
            </div>
          </div>
          <div className="grid grid-cols-2 xl:grid-cols-6 gap-2 mt-3">
            <MiniMetric label={t("walletArchiveArchivedTx")} value={archive.transaction_rows.toLocaleString()} />
            <MiniMetric label={t("walletArchiveArchivedJournal")} value={archive.journal_rows.toLocaleString()} />
            <MiniMetric label={t("walletArchiveLiveTx")} value={archive.live_transaction_rows.toLocaleString()} />
            <MiniMetric label={t("walletArchiveLiveJournal")} value={archive.live_journal_rows.toLocaleString()} />
            <MiniMetric label={t("walletArchiveCoverage")} value={archive.archive_coverage_days > 0 ? `${Math.round(archive.archive_coverage_days)}d` : t("walletArchiveNA")} />
            <MiniMetric label={t("walletArchiveLastSync")} value={shortDate(archive.last_transaction_sync || archive.last_journal_sync, t("walletArchiveNever"))} />
          </div>
          {(archive.transaction_limit_hit || archive.journal_limit_hit) && (
            <div className="mt-2 rounded-[10px] bg-warn/10 px-2 py-1.5 text-[10px] text-warn">
              {t("walletArchiveFullPageWarning")}
            </div>
          )}
        </section>
      )}

      <section className="rounded-[10px] bg-surface-1 p-3">
        <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
          <div>
            <div className="text-[11px] text-fg-tertiary">
              {chartMode === "capital" ? "Capital curve" : chartMode === "cashflow" ? "Income / outgoing" : "Trading P&L vs other income"}
            </div>
            <div className="text-[11px] text-fg-tertiary/80">
              {period} view, {curve.length} buckets{curveRange(curve)}
            </div>
          </div>
          <Segmented
            values={["capital", "cashflow", "pnl"] as const}
            active={chartMode}
            label={(v) => (v === "pnl" ? "P&L" : v.slice(0, 1).toUpperCase() + v.slice(1))}
            onChange={setChartMode}
          />
        </div>
        <LedgerCurveChart data={curve} mode={chartMode} formatIsk={formatIsk} />
      </section>

      <div className="grid grid-cols-1 xl:grid-cols-2 gap-3">
        <section className="rounded-[10px] bg-surface-1 overflow-hidden">
          <div className="px-3 py-2 bg-surface-1 text-[11px] text-fg-tertiary">
            Wallet journal categories
          </div>
          <CategoryTable categories={data.categories ?? []} formatIsk={formatIsk} />
        </section>

        <section className="rounded-[10px] bg-surface-1 overflow-hidden">
          <div className="px-3 py-2 bg-surface-1 text-[11px] text-fg-tertiary">
            Inventory mark-to-market
          </div>
          <InventoryTable items={data.inventory ?? []} formatIsk={formatIsk} />
        </section>
      </div>
    </div>
  );
}

function signed(formatIsk: (v: number) => string, value: number) {
  return `${value >= 0 ? "+" : ""}${formatIsk(value)}`;
}

function shortDate(value?: string, fallback = "never") {
  if (!value) return fallback;
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value.slice(0, 10);
  return date.toISOString().slice(0, 10);
}

function MiniMetric({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-md bg-surface-2/60 px-2 py-1.5 rounded-md">
      <div className="text-[11px] text-fg-tertiary">{label}</div>
      <div className="text-xs text-fg tabular-nums">{value}</div>
    </div>
  );
}

function NumberControl({
  label,
  value,
  onChange,
}: {
  label: string;
  value: number;
  onChange: (value: number) => void;
}) {
  return (
    <label className="flex items-center gap-1 text-[11px] text-fg-tertiary">
      <span>{label}</span>
      <input
        type="number"
        min={0}
        max={100}
        step={0.1}
        value={value}
        onChange={(e) => onChange(Number.parseFloat(e.target.value) || 0)}
        className="h-7 w-14 rounded-md border border-eve-border bg-surface-1 px-1.5 text-fg tabular-nums outline-none focus:border-eve-accent"
      />
    </label>
  );
}

function Segmented<T extends string | number>({
  values,
  active,
  label,
  onChange,
}: {
  values: readonly T[];
  active: T;
  label: (value: T) => string;
  onChange: (value: T) => void;
}) {
  return (
    <UISegmented<T>
      value={active}
      onChange={onChange}
      options={values.map((value) => ({ value, label: label(value) }))}
    />
  );
}

function LedgerCurveChart({
  data,
  mode,
  formatIsk,
}: {
  data: EveLedgerCurvePoint[];
  mode: LedgerChartMode;
  formatIsk: (v: number) => string;
}) {
  const [tooltip, setTooltip] = useState<LedgerChartTooltip | null>(null);

  if (data.length === 0) {
    return <div className="h-56 flex items-center justify-center text-fg-tertiary text-xs">No ledger data</div>;
  }

  const width = 900;
  const height = 270;
  const padX = 34;
  const padTop = 18;
  const padBottom = 34;
  const chartBottom = height - padBottom;
  const values =
    mode === "capital"
      ? data.map((d) => d.capital_isk)
      : mode === "cashflow"
        ? data.flatMap((d) => [d.income_isk, -d.outgoing_isk])
        : data.flatMap((d) => [d.trading_pnl_isk, d.other_net_isk]);
  const minVal = Math.min(0, ...values);
  const maxVal = Math.max(1, ...values);
  const range = maxVal - minVal || 1;
  const xStep = data.length > 1 ? (width - padX * 2) / (data.length - 1) : 0;
  const pointX = (index: number) => padX + index * xStep;
  const y = (value: number) => padTop + (1 - (value - minVal) / range) * (chartBottom - padTop);
  const zeroY = y(0);
  const barWidth = Math.max(3, Math.min(18, (width - padX * 2) / Math.max(1, data.length) - 3));
  const capitalLine = data.map((d, i) => `${pointX(i)},${y(d.capital_isk)}`).join(" ");
  const tradingLine = data.map((d, i) => `${pointX(i)},${y(d.trading_pnl_isk)}`).join(" ");
  const otherLine = data.map((d, i) => `${pointX(i)},${y(d.other_net_isk)}`).join(" ");
  const hitWidth = data.length > 1 ? Math.min(Math.max(12, xStep), width - padX * 2) : width - padX * 2;
  const clampPct = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));
  const valueWithIsk = (value: number) => `${formatIsk(value)} ISK`;
  const signedWithIsk = (value: number) => `${value >= 0 ? "+" : ""}${formatIsk(value)} ISK`;
  const tooltipSubtitle = (d: EveLedgerCurvePoint) => {
    if (d.start_date && d.end_date && d.start_date !== d.end_date) return `${d.start_date} -> ${d.end_date}`;
    return d.start_date || d.end_date || d.period;
  };
  const buildTooltip = (d: EveLedgerCurvePoint, index: number): LedgerChartTooltip => {
    let anchorY = y(d.capital_isk);
    let rows: LedgerChartTooltip["rows"];
    if (mode === "capital") {
      rows = [
        { label: "Estimated capital", value: valueWithIsk(d.capital_isk), tone: "info" },
        { label: "Net cashflow", value: signedWithIsk(d.net_cashflow_isk), tone: d.net_cashflow_isk >= 0 ? "good" : "bad" },
        { label: "Transactions", value: d.transactions.toLocaleString(), tone: "dim" },
        { label: "Journal entries", value: d.journal_entries.toLocaleString(), tone: "dim" },
      ];
    } else if (mode === "cashflow") {
      anchorY = Math.min(y(d.income_isk), y(-d.outgoing_isk), zeroY);
      rows = [
        { label: "Income", value: valueWithIsk(d.income_isk), tone: "good" },
        { label: "Outgoing", value: valueWithIsk(d.outgoing_isk), tone: "bad" },
        { label: "Net cashflow", value: signedWithIsk(d.net_cashflow_isk), tone: d.net_cashflow_isk >= 0 ? "good" : "bad" },
        { label: "Transactions", value: d.transactions.toLocaleString(), tone: "dim" },
      ];
    } else {
      anchorY = Math.min(y(d.trading_pnl_isk), y(d.other_net_isk));
      const combined = d.trading_pnl_isk + d.other_net_isk;
      rows = [
        { label: "Trading P&L", value: signedWithIsk(d.trading_pnl_isk), tone: d.trading_pnl_isk >= 0 ? "good" : "bad" },
        { label: "Other net", value: signedWithIsk(d.other_net_isk), tone: d.other_net_isk >= 0 ? "good" : "bad" },
        { label: "Combined", value: signedWithIsk(combined), tone: combined >= 0 ? "good" : "bad" },
        { label: "Journal entries", value: d.journal_entries.toLocaleString(), tone: "dim" },
      ];
    }
    const x = pointX(index);
    return {
      x,
      leftPct: clampPct((x / width) * 100, 9, 91),
      topPct: clampPct((anchorY / height) * 100, 13, 92),
      period: d.period,
      subtitle: tooltipSubtitle(d),
      rows,
    };
  };

  return (
    <div className="relative w-full overflow-visible" onMouseLeave={() => setTooltip(null)}>
      <svg viewBox={`0 0 ${width} ${height}`} className="w-full h-64">
        <line x1={padX} x2={width - padX} y1={zeroY} y2={zeroY} stroke="rgba(120,120,120,0.5)" strokeDasharray="3 4" />
        {[0.25, 0.5, 0.75].map((p) => (
          <line
            key={p}
            x1={padX}
            x2={width - padX}
            y1={padTop + p * (chartBottom - padTop)}
            y2={padTop + p * (chartBottom - padTop)}
            stroke="rgba(120,120,120,0.14)"
          />
        ))}

        {mode === "capital" && (
          <>
            <polyline points={capitalLine} fill="none" stroke="#e69500" strokeWidth="2.5" />
            {data.map((d, i) => (
              <circle key={d.period} cx={pointX(i)} cy={y(d.capital_isk)} r={2.3} fill="#e69500" />
            ))}
          </>
        )}

        {mode === "cashflow" && data.map((d, i) => {
          const x = pointX(i) - barWidth / 2;
          const incTop = y(d.income_isk);
          const outBottom = y(-d.outgoing_isk);
          return (
            <g key={d.period}>
              <rect x={x} y={incTop} width={barWidth} height={Math.max(1, zeroY - incTop)} fill="rgba(34,197,94,0.65)" />
              <rect x={x} y={zeroY} width={barWidth} height={Math.max(1, outBottom - zeroY)} fill="rgba(239,68,68,0.68)" />
            </g>
          );
        })}

        {mode === "pnl" && (
          <>
            <polyline points={tradingLine} fill="none" stroke="#22c55e" strokeWidth="2" />
            <polyline points={otherLine} fill="none" stroke="#60a5fa" strokeWidth="2" strokeDasharray="5 4" />
            {data.map((d, i) => (
              <circle key={d.period} cx={pointX(i)} cy={y(d.trading_pnl_isk)} r={2} fill="#22c55e" />
            ))}
          </>
        )}

        {tooltip && (
          <line
            x1={tooltip.x}
            x2={tooltip.x}
            y1={padTop}
            y2={chartBottom}
            stroke="rgba(230,149,0,0.45)"
            strokeDasharray="3 3"
          />
        )}

        {data.map((d, i) => {
          const x = pointX(i);
          const hitX = Math.max(padX, Math.min(width - padX - hitWidth, x - hitWidth / 2));
          return (
            <rect
              key={`${d.period}-hit`}
              x={hitX}
              y={padTop}
              width={hitWidth}
              height={chartBottom - padTop}
              fill="transparent"
              cursor="crosshair"
              onPointerEnter={() => setTooltip(buildTooltip(d, i))}
              onPointerMove={() => setTooltip(buildTooltip(d, i))}
            />
          );
        })}

        <g fill="rgba(170,170,170,0.9)" fontSize="10" fontFamily="ui-monospace, SFMono-Regular, Menlo, monospace">
          <text x={padX} y={height - 9} textAnchor="start">{data[0]?.period}</text>
          {data.length > 2 && (
            <text x={width / 2} y={height - 9} textAnchor="middle">{data[Math.floor(data.length / 2)]?.period}</text>
          )}
          <text x={width - padX} y={height - 9} textAnchor="end">{data[data.length - 1]?.period}</text>
        </g>
      </svg>
      {tooltip && (
        <div
          className="pointer-events-none absolute z-30 min-w-[210px] rounded-md bg-surface-2/60 px-3 py-2 text-[10px] shadow-[0_14px_34px_rgba(0,0,0,0.55)] backdrop-blur-sm"
          style={{
            left: `${tooltip.leftPct}%`,
            top: `${tooltip.topPct}%`,
            transform: "translate(-50%, calc(-100% - 10px))",
          }}
        >
          <div className="mb-1 flex items-start justify-between gap-3">
            <div className="tabular-nums text-[11px] text-fg">{tooltip.period}</div>
            <div className="text-right text-[11px] text-eve-accent">
              {mode === "pnl" ? "P&L" : mode}
            </div>
          </div>
          <div className="mb-2 border-b border-eve-border/40 pb-1 text-[11px] text-fg-tertiary">{tooltip.subtitle}</div>
          <div className="space-y-1">
            {tooltip.rows.map((row) => (
              <div key={row.label} className="flex items-center justify-between gap-4">
                <span className="text-fg-tertiary">{row.label}</span>
                <span className={`tabular-nums ${ledgerTooltipToneClass(row.tone)}`}>{row.value}</span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

function ledgerTooltipToneClass(tone?: LedgerTooltipTone) {
  switch (tone) {
    case "good":
      return "text-profit";
    case "bad":
      return "text-loss";
    case "warn":
      return "text-warn";
    case "info":
      return "text-eve-accent";
    case "dim":
      return "text-fg-tertiary";
    default:
      return "text-fg";
  }
}

function curveRange(data: EveLedgerCurvePoint[]) {
  if (data.length === 0) return "";
  const first = data[0]?.period || data[0]?.start_date;
  const last = data[data.length - 1]?.period || data[data.length - 1]?.end_date;
  if (!first || !last || first === last) return "";
  return ` | ${first} -> ${last}`;
}

function CategoryTable({
  categories,
  formatIsk,
}: {
  categories: EveLedgerCategory[];
  formatIsk: (v: number) => string;
}) {
  if (categories.length === 0) {
    return <div className="py-8 text-center text-xs text-fg-tertiary">No wallet journal categories</div>;
  }
  const maxAbs = Math.max(...categories.map((c) => Math.abs(c.net_isk)), 1);
  return (
    <table className="w-full text-xs">
      <thead className="bg-surface-2/60 text-fg-tertiary">
        <tr>
          <th className="px-3 py-2 text-left">Category</th>
          <th className="px-3 py-2 text-right">Income</th>
          <th className="px-3 py-2 text-right">Outgoing</th>
          <th className="px-3 py-2 text-right">Net</th>
        </tr>
      </thead>
      <tbody>
        {categories.slice(0, 14).map((category) => {
          const positive = category.net_isk >= 0;
          const width = Math.max(4, (Math.abs(category.net_isk) / maxAbs) * 100);
          return (
            <tr key={category.key} className="border-t border-eve-border/40 hover:bg-surface-2/70">
              <td className="px-3 py-2 text-fg">
                <div className="flex items-center gap-2">
                  <span className={`w-1.5 h-1.5 rounded-full ${category.is_trading ? "bg-eve-accent" : "bg-sky-400"}`} />
                  <span>{category.label}</span>
                  <span className="text-fg-tertiary">({category.entries})</span>
                </div>
              </td>
              <td className="px-3 py-2 text-right text-profit">{formatIsk(category.income_isk)}</td>
              <td className="px-3 py-2 text-right text-loss">{formatIsk(category.outgoing_isk)}</td>
              <td className={`px-3 py-2 text-right ${positive ? "text-profit" : "text-loss"}`}>
                <div className="flex items-center justify-end gap-2">
                  <div className="w-16 h-1.5 bg-surface-2 overflow-hidden rounded-full">
                    <div className={`h-full ${positive ? "bg-profit" : "bg-loss"}`} style={{ width: `${width}%` }} />
                  </div>
                  <span>{positive ? "+" : ""}{formatIsk(category.net_isk)}</span>
                </div>
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

function InventoryTable({
  items,
  formatIsk,
}: {
  items: EveLedgerInventoryItem[];
  formatIsk: (v: number) => string;
}) {
  const { t } = useI18n();
  if (items.length === 0) {
    return <div className="py-8 text-center text-xs text-fg-tertiary">No asset snapshot</div>;
  }
  return (
    <table className="w-full text-xs">
      <thead className="bg-surface-2/60 text-fg-tertiary">
        <tr>
          <th className="px-3 py-2 text-left">Item</th>
          <th className="px-3 py-2 text-right">Qty</th>
          <th className="px-3 py-2 text-right">MTM</th>
          <th className="px-3 py-2 text-right">Unrealized</th>
        </tr>
      </thead>
      <tbody>
        {items.slice(0, 16).map((item) => {
          const positive = item.unrealized_pnl >= 0;
          return (
            <tr key={item.type_id} className="group border-t border-eve-border/40 hover:bg-surface-2/70">
              <td className="max-w-[280px] px-3 py-2 text-fg">
                <span className="flex min-w-0 items-center gap-1.5">
                  <ItemRef
                    typeId={item.type_id}
                    name={item.type_name}
                    iconSize={20}
                    market
                    copyName
                    reveal="hover"
                    marketLabel={t("openMarketHint")}
                  />
                  {!item.priced && (
                    <span className="shrink-0 text-[10px] text-warn">unpriced</span>
                  )}
                </span>
              </td>
              <td className="px-3 py-2 text-right text-fg-tertiary">{item.quantity.toLocaleString()}</td>
              <td className="px-3 py-2 text-right text-eve-accent">{formatIsk(item.market_value)}</td>
              <td className={`px-3 py-2 text-right ${positive ? "text-profit" : "text-loss"}`}>
                {item.cost_basis > 0 ? `${positive ? "+" : ""}${formatIsk(item.unrealized_pnl)}` : "n/a"}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
