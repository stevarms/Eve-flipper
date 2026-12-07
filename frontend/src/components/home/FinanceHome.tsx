import { useCallback, useEffect, useMemo, useState } from "react";
import { ChevronRight, RefreshCw } from "lucide-react";
import {
  getJournalByType,
  getJournalSummary,
  getNetWorth,
  getTodayPlan,
  setNetWorthExcludedCorps,
  type JournalByTypeRow,
  type JournalSummaryResponse,
} from "@/lib/api";
import { formatIsk, formatIskSigned, formatNumber } from "@/lib/format";
import { useI18n } from "@/lib/i18n";
import type { MainTabId } from "@/lib/cockpit";
import type { NetWorth, NetWorthResponse, TodayPlan } from "@/lib/types";
import { Breakdown, Card, Segmented, Stat } from "@/components/ui/stat";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";

/**
 * Home: how am I doing? Net worth and its trend, where the ISK sits, profit
 * for the period, winners and losers, and a small "needs attention" card that
 * links to the full checklist.
 *
 * Net worth comes from /api/auth/networth, the one definition shared with the
 * backend (internal/engine/networth.go). The stored snapshot paints at once
 * and a fresh fetch replaces it, so the page never waits on ESI to show a
 * number. Profit and the item ranking come from the trade journal, which reads
 * the local archive and is quick. One period switch drives every figure.
 */

type Period = 7 | 30 | 90;
const PERIOD_KEY = "eve-flipper:home-period";

function loadPeriod(): Period {
  const raw = Number(localStorage.getItem(PERIOD_KEY));
  return raw === 7 || raw === 90 ? raw : 30;
}

const isk = (v: number) => formatIsk(v);
const iskSigned = (v: number) => (v === 0 ? "0" : formatIskSigned(v));

export interface FinanceHomeProps {
  isLoggedIn: boolean;
  onNavigate: (tab: MainTabId) => void;
}

export function FinanceHome({ isLoggedIn, onNavigate }: FinanceHomeProps) {
  const { t } = useI18n();
  const [period, setPeriodState] = useState<Period>(loadPeriod);
  const setPeriod = (p: Period) => {
    setPeriodState(p);
    localStorage.setItem(PERIOD_KEY, String(p));
  };

  const [nw, setNw] = useState<NetWorthResponse | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [nwError, setNwError] = useState("");
  const [journal, setJournal] = useState<JournalSummaryResponse | null>(null);
  const [byType, setByType] = useState<JournalByTypeRow[] | null>(null);
  const [journalError, setJournalError] = useState("");
  const [plan, setPlan] = useState<TodayPlan | null>(null);

  const refresh = useCallback(async () => {
    setRefreshing(true);
    setNwError("");
    try {
      setNw(await getNetWorth({ refresh: true, days: 365 }));
    } catch (err) {
      setNwError(err instanceof Error ? err.message : String(err));
    } finally {
      setRefreshing(false);
    }
  }, []);

  // Net worth: stored first, then fresh.
  useEffect(() => {
    if (!isLoggedIn) return;
    let cancelled = false;
    getNetWorth({ days: 365 })
      .then((stored) => {
        if (!cancelled) setNw((current) => current ?? stored);
      })
      .catch(() => {})
      .finally(() => {
        if (!cancelled) void refresh();
      });
    getTodayPlan()
      .then((env) => !cancelled && setPlan(env.plan))
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [isLoggedIn, refresh]);

  // Profit and winners follow the period.
  useEffect(() => {
    if (!isLoggedIn) return;
    let cancelled = false;
    setJournal(null);
    setByType(null);
    setJournalError("");
    const params = { scope: { include_all: true as const }, days: period };
    Promise.all([getJournalSummary(params), getJournalByType(params)])
      .then(([summary, types]) => {
        if (cancelled) return;
        setJournal(summary);
        setByType(types.rows ?? []);
      })
      .catch((err) => !cancelled && setJournalError(err instanceof Error ? err.message : String(err)));
    return () => {
      cancelled = true;
    };
  }, [isLoggedIn, period]);

  const toggleCorp = async (corpID: number, include: boolean) => {
    if (!nw) return;
    const next = include
      ? nw.excluded_corporation_ids.filter((id) => id !== corpID)
      : [...nw.excluded_corporation_ids, corpID];
    try {
      await setNetWorthExcludedCorps(next);
      setNw(await getNetWorth({ days: 365 }));
    } catch (err) {
      setNwError(err instanceof Error ? err.message : String(err));
    }
  };

  if (!isLoggedIn) {
    return <div className="p-8 text-sm text-fg-secondary">{t("fhLoginPrompt")}</div>;
  }

  const networth = nw?.networth;
  return (
    <div className="mx-auto max-w-7xl space-y-4 p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold text-fg">{t("fhTitle")}</h1>
        <div className="flex items-center gap-3">
          <Segmented<Period>
            ariaLabel={t("fhPeriod")}
            value={period}
            onChange={setPeriod}
            options={[
              { value: 7, label: t("fhDays", { n: 7 }) },
              { value: 30, label: t("fhDays", { n: 30 }) },
              { value: 90, label: t("fhDays", { n: 90 }) },
            ]}
          />
          <button
            type="button"
            onClick={() => void refresh()}
            disabled={refreshing}
            className="inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-xs text-fg-secondary hover:bg-surface-2 hover:text-fg disabled:opacity-60"
            title={t("fhRefreshHint")}
          >
            <RefreshCw className={cn("h-3.5 w-3.5", refreshing && "animate-spin")} />
            {refreshing ? t("fhRefreshing") : nw?.as_of ? t("fhAsOf", { time: relativeTime(nw.as_of) }) : t("fhRefresh")}
          </button>
        </div>
      </div>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <NetWorthCard nw={nw} networth={networth} period={period} refreshing={refreshing} error={nwError} />
        <WhereItSits networth={networth} />
      </div>

      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
        <Card>
          <Stat
            label={t("fhTradingPnl", { n: period })}
            value={journal ? iskSigned(journal.totals.trading_pnl) : "…"}
            tone={toneOf(journal?.totals.trading_pnl)}
            size="lg"
            onClick={() => onNavigate("trade_journal")}
            breakdown={
              journal && (
                <Breakdown
                  rows={[
                    { label: t("fhSold"), value: isk(journal.totals.sell_isk) },
                    { label: t("fhBought"), value: isk(journal.totals.buy_isk) },
                    { label: t("fhFees"), value: isk(journal.totals.fees_isk) },
                  ]}
                />
              )
            }
          />
        </Card>
        <Card>
          <Stat
            label={t("fhManufacturingPnl", { n: period })}
            value={journal ? iskSigned(journal.totals.manufacturing_pnl) : "…"}
            tone={toneOf(journal?.totals.manufacturing_pnl)}
            size="lg"
            onClick={() => onNavigate("trade_journal")}
            breakdown={
              journal && journal.totals.est_material_cost_isk > 0 ? (
                <Breakdown rows={[{ label: t("fhMaterialCost"), value: isk(journal.totals.est_material_cost_isk) }]} />
              ) : undefined
            }
          />
        </Card>
        <Card>
          <Stat
            label={t("fhCombinedPnl", { n: period })}
            value={journal ? iskSigned(journal.totals.combined_pnl) : "…"}
            tone={toneOf(journal?.totals.combined_pnl)}
            size="lg"
            onClick={() => onNavigate("trade_journal")}
            sub={journal && journal.totals.unattributed_isk > 0 ? t("fhUnattributed", { isk: isk(journal.totals.unattributed_isk) }) : undefined}
          />
        </Card>
        <AttentionCard plan={plan} onOpen={() => onNavigate("today")} onOrders={() => onNavigate("orders")} />
      </div>

      <Card title={t("fhDailyProfit", { n: period })}>
        {journalError ? (
          <div className="text-xs text-loss">{journalError}</div>
        ) : journal ? (
          <DailyProfitChart days={journal.daily_pnl} period={period} />
        ) : (
          <div className="h-40 animate-pulse rounded-md bg-surface-2/50" />
        )}
      </Card>

      <div className="grid gap-4 md:grid-cols-2">
        <MoversCard title={t("fhWinners", { n: period })} rows={byType} sign={1} onAll={() => onNavigate("trade_journal")} />
        <MoversCard title={t("fhLosers", { n: period })} rows={byType} sign={-1} onAll={() => onNavigate("trade_journal")} />
      </div>

      {networth && (
        <div className="grid gap-4 md:grid-cols-2">
          <HoldersCard networth={networth} onToggleCorp={toggleCorp} />
          <TopAssetsCard networth={networth} />
        </div>
      )}
    </div>
  );
}

function toneOf(v?: number): "profit" | "loss" | "default" {
  if (v == null || v === 0) return "default";
  return v > 0 ? "profit" : "loss";
}

function relativeTime(iso: string): string {
  const ms = Date.now() - new Date(iso).getTime();
  if (!isFinite(ms)) return iso;
  const min = Math.round(ms / 60000);
  if (min < 1) return "just now";
  if (min < 60) return `${min} min ago`;
  const h = Math.round(min / 60);
  if (h < 48) return `${h} h ago`;
  return `${Math.round(h / 24)} days ago`;
}

function NetWorthCard({
  nw,
  networth,
  period,
  refreshing,
  error,
}: {
  nw: NetWorthResponse | null;
  networth?: NetWorth;
  period: Period;
  refreshing: boolean;
  error: string;
}) {
  const { t } = useI18n();
  const history = nw?.history ?? [];
  const cutoff = new Date(Date.now() - period * 86400000).toISOString().slice(0, 10);
  const inPeriod = history.filter((p) => p.date >= cutoff);
  const first = inPeriod[0];
  const change = networth && first && inPeriod.length > 1 ? networth.total_isk - first.total_isk : undefined;
  const includedChars = networth?.holders.filter((h) => h.kind === "character").length ?? 0;
  const includedCorps = networth?.holders.filter((h) => h.kind === "corporation" && h.included).length ?? 0;

  return (
    <Card>
      {!networth ? (
        refreshing ? (
          <div className="space-y-3">
            <div className="h-4 w-40 animate-pulse rounded bg-surface-2" />
            <div className="h-10 w-64 animate-pulse rounded bg-surface-2" />
            <div className="text-xs text-fg-tertiary">{t("fhFirstFetch")}</div>
          </div>
        ) : (
          <div className="text-sm text-fg-secondary">{error || t("fhNoNetWorth")}</div>
        )
      ) : (
        <>
          <Stat
            label={`${t("fhNetWorth")} · ${t(includedChars === 1 ? "fhOneCharacter" : "fhCharacters", { n: includedChars })}${
              includedCorps > 0 ? `, ${t(includedCorps === 1 ? "fhOneCorp" : "fhCorps", { n: includedCorps })}` : ""
            }`}
            value={`${isk(networth.total_isk)} ISK`}
            size="xl"
            sub={
              change != null ? (
                <span className={change >= 0 ? "text-profit" : "text-loss"}>
                  {t("fhNetWorthChange", { isk: iskSigned(change), n: period })}
                </span>
              ) : (
                t("fhTrendStarts")
              )
            }
            breakdown={
              <Breakdown
                title={t("fhHowMade")}
                rows={[
                  { label: t("fhWallets"), value: isk(networth.breakdown.wallets_isk) },
                  { label: t("fhAssetsAtMarket"), value: isk(networth.breakdown.assets_isk) },
                  { label: t("fhSellOrders"), value: isk(networth.breakdown.sell_orders_isk) },
                  { label: t("fhBuyEscrow"), value: isk(networth.breakdown.buy_escrow_isk) },
                  {
                    label: t("fhPricedTypes"),
                    value: `${formatNumber(networth.priced_types)} / ${formatNumber(networth.priced_types + networth.unpriced_types)}`,
                    muted: true,
                  },
                ]}
                total={{ label: t("fhNetWorth"), value: isk(networth.total_isk) }}
              />
            }
          />
          <div className="mt-4">
            <NetWorthTrend points={inPeriod} />
          </div>
          {(error || (nw?.warnings?.length ?? 0) > 0) && (
            <details className="mt-3 text-xs text-fg-tertiary">
              <summary className="cursor-pointer text-warn">{t("fhSomeMissing", { n: (nw?.warnings?.length ?? 0) + (error ? 1 : 0) })}</summary>
              <ul className="mt-1 list-disc space-y-0.5 pl-5">
                {error && <li>{error}</li>}
                {nw?.warnings?.map((w) => <li key={w}>{w}</li>)}
              </ul>
            </details>
          )}
        </>
      )}
    </Card>
  );
}

/** Net worth over the period: one series, 2px line, crosshair tooltip. */
function NetWorthTrend({ points }: { points: { date: string; total_isk: number }[] }) {
  const { t } = useI18n();
  const [hover, setHover] = useState<number | null>(null);
  if (points.length < 2) {
    return <div className="flex h-24 items-center text-xs text-fg-tertiary">{t("fhTrendHint")}</div>;
  }
  const W = 600;
  const H = 96;
  const pad = 4;
  const values = points.map((p) => p.total_isk);
  const min = Math.min(...values);
  const max = Math.max(...values);
  const span = max - min || Math.abs(max) * 0.01 || 1;
  const x = (i: number) => pad + (i / (points.length - 1)) * (W - pad * 2);
  const y = (v: number) => H - pad - ((v - min) / span) * (H - pad * 2);
  const line = points.map((p, i) => `${x(i)},${y(p.total_isk)}`).join(" ");
  const h = hover != null ? points[hover] : null;

  return (
    <div className="relative">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        className="h-24 w-full"
        preserveAspectRatio="none"
        role="img"
        aria-label={t("fhTrendAria")}
        onMouseLeave={() => setHover(null)}
        onMouseMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          const i = Math.round(((e.clientX - r.left) / r.width) * (points.length - 1));
          setHover(Math.max(0, Math.min(points.length - 1, i)));
        }}
      >
        <polyline points={line} fill="none" stroke="rgb(var(--eve-accent))" strokeWidth={2} vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
        {hover != null && (
          <line x1={x(hover)} x2={x(hover)} y1={0} y2={H} stroke="rgb(var(--text-tertiary))" strokeWidth={1} vectorEffect="non-scaling-stroke" />
        )}
      </svg>
      {h && hover != null && (
        <div
          className="pointer-events-none absolute -top-2 rounded-md bg-surface-0 px-2 py-1 text-xs shadow-lg"
          style={{ left: `${(x(hover) / W) * 100}%`, transform: "translate(-50%, -100%)" }}
        >
          <div className="text-fg-tertiary">{h.date}</div>
          <div className="font-semibold tabular-nums text-fg">{isk(h.total_isk)}</div>
        </div>
      )}
      <div className="mt-1 flex justify-between text-[11px] text-fg-tertiary">
        <span>{points[0].date}</span>
        <span>{points[points.length - 1].date}</span>
      </div>
    </div>
  );
}

function WhereItSits({ networth }: { networth?: NetWorth }) {
  const { t } = useI18n();
  if (!networth) return <Card title={t("fhWhereItSits")}><div className="h-32 animate-pulse rounded-md bg-surface-2/50" /></Card>;
  const b = networth.breakdown;
  const rows = [
    { label: t("fhAssetsAtMarket"), value: b.assets_isk },
    { label: t("fhSellOrders"), value: b.sell_orders_isk },
    { label: t("fhWallets"), value: b.wallets_isk },
    { label: t("fhBuyEscrow"), value: b.buy_escrow_isk },
  ];
  const total = networth.total_isk || 1;
  return (
    <Card title={t("fhWhereItSits")}>
      <ul className="space-y-3">
        {rows.map((r) => {
          const share = Math.max(0, r.value / total);
          return (
            <li key={r.label}>
              <div className="flex justify-between text-sm">
                <span className="text-fg-secondary">{r.label}</span>
                <span className="tabular-nums text-fg">
                  {isk(r.value)} <span className="text-fg-tertiary">· {(share * 100).toFixed(0)}%</span>
                </span>
              </div>
              <div className="mt-1 h-1.5 rounded-full bg-surface-2">
                <div className="h-1.5 rounded-full bg-eve-accent" style={{ width: `${Math.min(100, share * 100)}%` }} />
              </div>
            </li>
          );
        })}
      </ul>
    </Card>
  );
}

/** Daily combined profit: bars above zero for profit, below for loss, so the
 *  sign reads from position as well as colour. Hover a day for its split. */
function DailyProfitChart({ days: traded, period }: { days: JournalSummaryResponse["daily_pnl"]; period: number }) {
  const { t } = useI18n();
  const [hover, setHover] = useState<number | null>(null);
  // One bar slot per calendar day, so the axis is time; days without trades are empty.
  const days = useMemo(() => {
    const byDate = new Map(traded.map((d) => [d.date.slice(0, 10), d]));
    const out: JournalSummaryResponse["daily_pnl"] = [];
    const today = new Date();
    for (let i = period - 1; i >= 0; i--) {
      const date = new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate() - i)).toISOString().slice(0, 10);
      out.push(byDate.get(date) ?? { date, trading_pnl: 0, manufacturing_pnl: 0, combined_pnl: 0, buy_isk: 0, sell_isk: 0, fees_isk: 0, transactions: 0 });
    }
    return out;
  }, [traded, period]);
  if (traded.length === 0) return <div className="py-10 text-center text-xs text-fg-tertiary">{t("fhNoTrades")}</div>;
  const H = 160;
  const values = days.map((d) => d.combined_pnl);
  const maxUp = Math.max(0, ...values);
  const maxDown = Math.max(0, ...values.map((v) => -v));
  const span = maxUp + maxDown || 1;
  const zero = (maxUp / span) * H;
  const h = hover != null ? days[hover] : null;

  return (
    <div className="relative">
      <div className="relative flex h-40 items-stretch gap-[2px]" onMouseLeave={() => setHover(null)}>
        <div className="pointer-events-none absolute inset-x-0 border-t border-eve-border" style={{ top: zero }} />
        {days.map((d, i) => {
          const v = d.combined_pnl;
          const size = (Math.abs(v) / span) * H;
          return (
            <div key={d.date} className="relative flex-1 cursor-default" onMouseEnter={() => setHover(i)}>
              {v !== 0 && (
                <div
                  className={cn("absolute inset-x-0", v > 0 ? "rounded-t bg-profit" : "rounded-b bg-loss", hover === i && "opacity-80")}
                  style={v > 0 ? { top: zero - size, height: Math.max(1, size) } : { top: zero, height: Math.max(1, size) }}
                />
              )}
            </div>
          );
        })}
      </div>
      {h && hover != null && (
        <div
          className="pointer-events-none absolute top-0 z-10 rounded-md bg-surface-0 px-2 py-1.5 text-xs shadow-lg"
          style={{ left: `${((hover + 0.5) / days.length) * 100}%`, transform: "translate(-50%, -105%)" }}
        >
          <div className="mb-1 text-fg-tertiary">{h.date}</div>
          <Breakdown
            rows={[
              { label: t("fhTrading"), value: iskSigned(h.trading_pnl) },
              { label: t("fhManufacturing"), value: iskSigned(h.manufacturing_pnl) },
              { label: t("fhTransactions"), value: formatNumber(h.transactions), muted: true },
            ]}
            total={{ label: t("fhProfit"), value: iskSigned(h.combined_pnl) }}
          />
        </div>
      )}
      <div className="mt-1 flex justify-between text-[11px] text-fg-tertiary">
        <span>{days[0].date}</span>
        <span>{days[days.length - 1].date}</span>
      </div>
    </div>
  );
}

function MoversCard({
  title,
  rows,
  sign,
  onAll,
}: {
  title: string;
  rows: JournalByTypeRow[] | null;
  sign: 1 | -1;
  onAll: () => void;
}) {
  const { t } = useI18n();
  const movers = useMemo(() => {
    if (!rows) return null;
    return rows
      .filter((r) => (sign > 0 ? r.combined_profit > 0 : r.combined_profit < 0))
      .sort((a, b) => sign * (b.combined_profit - a.combined_profit))
      .slice(0, 6);
  }, [rows, sign]);

  return (
    <Card
      title={title}
      action={
        <button type="button" onClick={onAll} className="inline-flex items-center text-xs text-fg-secondary hover:text-fg">
          {t("fhAllItems")} <ChevronRight className="h-3.5 w-3.5" />
        </button>
      }
    >
      {!movers ? (
        <div className="h-32 animate-pulse rounded-md bg-surface-2/50" />
      ) : movers.length === 0 ? (
        <div className="py-6 text-center text-xs text-fg-tertiary">{sign > 0 ? t("fhNoWinners") : t("fhNoLosers")}</div>
      ) : (
        <ul className="divide-y divide-eve-border/60">
          {movers.map((r) => (
            <li key={r.type_id} className="flex items-center justify-between gap-3 py-2 text-sm">
              <span className="min-w-0 truncate text-fg">{r.type_name || `Type ${r.type_id}`}</span>
              <Tooltip delayDuration={150}>
                <TooltipTrigger asChild>
                  <span className={cn("shrink-0 cursor-help tabular-nums", r.combined_profit >= 0 ? "text-profit" : "text-loss")}>
                    {iskSigned(r.combined_profit)}
                  </span>
                </TooltipTrigger>
                <TooltipContent side="left">
                  <Breakdown
                    rows={[
                      { label: t("fhTrading"), value: iskSigned(r.trading_profit) },
                      { label: t("fhManufacturing"), value: iskSigned(r.manufacturing_profit) },
                      { label: t("fhUnitsSold"), value: formatNumber(r.sells_qty), muted: true },
                      { label: t("fhAvgSell"), value: isk(r.avg_sell_price), muted: true },
                    ]}
                  />
                </TooltipContent>
              </Tooltip>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

function AttentionCard({ plan, onOpen, onOrders }: { plan: TodayPlan | null; onOpen: () => void; onOrders: () => void }) {
  const { t } = useI18n();
  const actions = plan?.actions ?? [];
  const count = (kind: string) => actions.filter((a) => a.kind === kind).length;
  const items = [
    { n: count("reprice"), label: t("fhAttnReprice"), go: onOrders },
    { n: count("deliver"), label: t("fhAttnDeliver"), go: onOpen },
    { n: count("list"), label: t("fhAttnList"), go: onOpen },
    { n: count("pi_restart"), label: t("fhAttnPi"), go: onOpen },
  ].filter((i) => i.n > 0);
  return (
    <Card title={t("fhAttention")}>
      {!plan ? (
        <div className="text-xs text-fg-tertiary">{t("fhAttnNoPlan")}</div>
      ) : items.length === 0 ? (
        <div className="text-xs text-fg-tertiary">{t("fhAttnClear")}</div>
      ) : (
        <ul className="space-y-1.5">
          {items.map((i) => (
            <li key={i.label}>
              <button type="button" onClick={i.go} className="flex w-full justify-between text-sm text-fg-secondary hover:text-fg">
                <span>{i.label}</span>
                <span className="tabular-nums text-fg">{i.n}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      <button type="button" onClick={onOpen} className="mt-3 inline-flex items-center text-xs text-eve-accent hover:underline">
        {t("fhOpenChecklist", { n: actions.length })} <ChevronRight className="h-3.5 w-3.5" />
      </button>
    </Card>
  );
}

function HoldersCard({ networth, onToggleCorp }: { networth: NetWorth; onToggleCorp: (id: number, include: boolean) => void }) {
  const { t } = useI18n();
  return (
    <Card title={t("fhWhoHolds")}>
      <ul className="divide-y divide-eve-border/60">
        {networth.holders.map((h) => (
          <li key={`${h.kind}-${h.id}`} className={cn("flex items-center gap-3 py-2 text-sm", !h.included && "opacity-50")}>
            {h.kind === "corporation" ? (
              <input
                type="checkbox"
                checked={h.included}
                onChange={(e) => onToggleCorp(h.id, e.target.checked)}
                className="h-3.5 w-3.5 accent-eve-accent"
                aria-label={t("fhIncludeCorp", { name: h.name })}
                title={t("fhIncludeCorp", { name: h.name })}
              />
            ) : (
              <span className="w-3.5" />
            )}
            <span className="min-w-0 flex-1 truncate text-fg">
              {h.name}
              {h.kind === "corporation" && <span className="ml-1.5 text-xs text-fg-tertiary">{t("fhCorp")}</span>}
              {h.error && (
                <span className="ml-1.5 text-xs text-warn" title={h.error}>
                  {t("fhPartial")}
                </span>
              )}
            </span>
            <Tooltip delayDuration={150}>
              <TooltipTrigger asChild>
                <span className="cursor-help tabular-nums text-fg">{isk(h.total_isk)}</span>
              </TooltipTrigger>
              <TooltipContent side="left">
                <Breakdown
                  rows={[
                    { label: t("fhWallets"), value: isk(h.wallet_isk) },
                    { label: t("fhAssetsAtMarket"), value: isk(h.assets_isk) },
                    { label: t("fhSellOrders"), value: isk(h.sell_orders_isk) },
                    { label: t("fhBuyEscrow"), value: isk(h.buy_escrow_isk) },
                    ...(h.error ? [{ label: h.error, value: "", muted: true }] : []),
                  ]}
                  total={{ label: h.name, value: isk(h.total_isk) }}
                />
              </TooltipContent>
            </Tooltip>
          </li>
        ))}
      </ul>
      <p className="mt-2 text-xs text-fg-tertiary">{t("fhCorpHint")}</p>
    </Card>
  );
}

function TopAssetsCard({ networth }: { networth: NetWorth }) {
  const { t } = useI18n();
  return (
    <Card title={t("fhTopAssets")}>
      <ul className="divide-y divide-eve-border/60">
        {networth.top_assets.map((a) => (
          <li key={a.type_id} className="flex items-center justify-between gap-3 py-2 text-sm">
            <span className="min-w-0 truncate text-fg">
              {a.type_name}
              <span className="ml-1.5 text-xs text-fg-tertiary">×{formatNumber(a.quantity)}</span>
            </span>
            <span className="tabular-nums text-fg">{isk(a.value_isk)}</span>
          </li>
        ))}
      </ul>
    </Card>
  );
}
