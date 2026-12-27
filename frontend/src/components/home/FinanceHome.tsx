import { useCallback, useEffect, useMemo, useState } from "react";
import { ChevronRight, RefreshCw } from "lucide-react";
import {
  getIncomeRate,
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
import type { IncomeRate, NetWorth, NetWorthResponse, TodayPlan } from "@/lib/types";
import { Breakdown, Card, Segmented, Stat } from "@/components/ui/stat";
import { PIReminderCard } from "./PIReminderCard";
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
 *
 * Layout and look follow the overhaul mock: a darker page with lighter cards,
 * a large net worth figure over an area chart, a segmented "where it sits"
 * meter, a row of tiles, the daily profit chart, then three lists.
 */

type Period = 7 | 30 | 90;
const PERIOD_KEY = "eve-flipper:home-period";

function loadPeriod(): Period {
  const raw = Number(localStorage.getItem(PERIOD_KEY));
  return raw === 7 || raw === 90 ? raw : 30;
}

const isk = (v: number) => formatIsk(v);
const iskSigned = (v: number) => (v === 0 ? "0" : formatIskSigned(v));

type DailyRow = JournalSummaryResponse["daily_pnl"][number];

/** One row per calendar day of the period, oldest first; days without trades are zero. */
function fillDays(traded: DailyRow[], period: number): DailyRow[] {
  const byDate = new Map(traded.map((d) => [d.date.slice(0, 10), d]));
  const out: DailyRow[] = [];
  const today = new Date();
  for (let i = period - 1; i >= 0; i--) {
    const date = new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate() - i)).toISOString().slice(0, 10);
    out.push(byDate.get(date) ?? { date, trading_pnl: 0, manufacturing_pnl: 0, combined_pnl: 0, buy_isk: 0, sell_isk: 0, fees_isk: 0, transactions: 0 });
  }
  return out;
}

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
  const [piRefreshKey, setPiRefreshKey] = useState(0);
  const [nwError, setNwError] = useState("");
  const [journal, setJournal] = useState<JournalSummaryResponse | null>(null);
  const [byType, setByType] = useState<JournalByTypeRow[] | null>(null);
  const [journalError, setJournalError] = useState("");
  const [plan, setPlan] = useState<TodayPlan | null>(null);
  const [rate, setRate] = useState<IncomeRate | null | undefined>(undefined);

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

  // Net worth: stored first, then fresh. The checklist and ISK/h ride along.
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
    getIncomeRate("all", 60)
      .then((r) => !cancelled && setRate(r.rate))
      .catch(() => !cancelled && setRate(null));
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

  const days = useMemo(() => (journal ? fillDays(journal.daily_pnl, period) : null), [journal, period]);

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
    return <div className="min-h-full bg-surface-0 p-8 text-sm text-fg-secondary">{t("fhLoginPrompt")}</div>;
  }

  const networth = nw?.networth;
  return (
    <div className="min-h-full overflow-y-auto bg-surface-0">
      <div className="mx-auto max-w-[1600px] space-y-4 p-5">
        {/* The page header names the page; this row holds only its controls. */}
        <div className="flex flex-wrap items-center justify-end gap-3">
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
              onClick={() => {
                setPiRefreshKey((k) => k + 1);
                void refresh();
              }}
              disabled={refreshing}
              className="inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-xs text-fg-secondary hover:bg-surface-1 hover:text-fg disabled:opacity-60"
              title={t("fhRefreshHint")}
            >
              <RefreshCw className={cn("h-3.5 w-3.5", refreshing && "animate-spin")} />
              {refreshing ? t("fhRefreshing") : nw?.as_of ? t("fhAsOf", { time: relativeTime(nw.as_of) }) : t("fhRefresh")}
            </button>
          </div>
        </div>

        <div className="grid gap-4 lg:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)]">
          <NetWorthCard nw={nw} networth={networth} period={period} days={days} journal={journal} refreshing={refreshing} error={nwError} />
          <WhereItSits networth={networth} />
        </div>

        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <Tile
            label={t("fhTradingPnl", { n: period })}
            value={journal ? iskSigned(journal.totals.trading_pnl) : undefined}
            tone={toneOf(journal?.totals.trading_pnl)}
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
          <Tile
            label={t("fhManufacturingPnl", { n: period })}
            value={journal ? iskSigned(journal.totals.manufacturing_pnl) : undefined}
            tone={toneOf(journal?.totals.manufacturing_pnl)}
            onClick={() => onNavigate("trade_journal")}
            breakdown={
              journal && journal.totals.est_material_cost_isk > 0 ? (
                <Breakdown rows={[{ label: t("fhMaterialCost"), value: isk(journal.totals.est_material_cost_isk) }]} />
              ) : undefined
            }
          />
          <Tile
            label={t("fhCombinedPnl", { n: period })}
            value={journal ? iskSigned(journal.totals.combined_pnl) : undefined}
            tone={toneOf(journal?.totals.combined_pnl)}
            onClick={() => onNavigate("trade_journal")}
            sub={journal && journal.totals.unattributed_isk > 0 ? t("fhUnattributed", { isk: isk(journal.totals.unattributed_isk) }) : undefined}
          />
          <Tile
            label={rate?.mode === "session" ? t("fhIskHourSession") : t("fhIskHour")}
            value={rate === undefined ? undefined : rate ? isk(rate.isk_per_hour) : "—"}
            onClick={() => onNavigate("income")}
            breakdown={
              rate ? (
                <Breakdown
                  rows={[
                    { label: t("fhWalletChange"), value: iskSigned(rate.wallet_delta) },
                    { label: t("fhItemsNet"), value: iskSigned(rate.items_net) },
                  ]}
                  total={{ label: t("fhNetGain"), value: iskSigned(rate.net_isk) }}
                />
              ) : undefined
            }
          />
        </div>

        <PIReminderCard refreshKey={piRefreshKey} onOpenPlanets={() => onNavigate("pi_planets")} />

        <Card>
          <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
            <span className="text-[13px] text-fg-secondary">{t("fhDailyProfit", { n: period })}</span>
            <Legend items={[{ color: "var(--cat-1)", label: t("fhTrading") }, { color: "var(--cat-2)", label: t("fhManufacturing") }, { color: "rgb(var(--sem-loss))", label: t("fhLoss") }]} />
          </div>
          {journalError ? (
            <div className="text-xs text-loss">{journalError}</div>
          ) : days ? (
            <DailyProfitChart days={days} empty={journal?.daily_pnl.length === 0} />
          ) : (
            <div className="h-[140px] animate-pulse rounded-md bg-surface-2/50" />
          )}
        </Card>

        <div className="grid gap-4 lg:grid-cols-3">
          <MoversCard title={t("fhWinners", { n: period })} rows={byType} sign={1} onAll={() => onNavigate("trade_journal")} />
          <MoversCard title={t("fhLosers", { n: period })} rows={byType} sign={-1} onAll={() => onNavigate("trade_journal")} />
          <AttentionCard plan={plan} networth={networth} onOpen={() => onNavigate("today")} onOrders={() => onNavigate("orders")} />
        </div>

        {networth && (
          <div className="grid gap-4 lg:grid-cols-2">
            <HoldersCard networth={networth} onToggleCorp={toggleCorp} />
            <TopAssetsCard networth={networth} />
          </div>
        )}
      </div>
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

function Tile(props: {
  label: string;
  value?: string;
  tone?: "profit" | "loss" | "default";
  sub?: string;
  breakdown?: React.ReactNode;
  onClick?: () => void;
}) {
  return (
    <Card className="p-3.5">
      {props.value === undefined ? (
        <>
          <div className="text-[13px] text-fg-secondary">{props.label}</div>
          <div className="mt-1.5 h-6 w-28 animate-pulse rounded bg-surface-2" />
        </>
      ) : (
        <Stat label={props.label} value={props.value} tone={props.tone} sub={props.sub} breakdown={props.breakdown} onClick={props.onClick} size="lg" />
      )}
    </Card>
  );
}

function Legend({ items }: { items: { color: string; label: string }[] }) {
  return (
    <div className="flex flex-wrap items-center gap-3 text-xs text-fg-secondary">
      {items.map((i) => (
        <span key={i.label} className="inline-flex items-center gap-1.5">
          <span className="h-2 w-2 rounded-full" style={{ background: i.color }} />
          {i.label}
        </span>
      ))}
    </div>
  );
}

function NetWorthCard({
  nw,
  networth,
  period,
  days,
  journal,
  refreshing,
  error,
}: {
  nw: NetWorthResponse | null;
  networth?: NetWorth;
  period: Period;
  days: DailyRow[] | null;
  journal: JournalSummaryResponse | null;
  refreshing: boolean;
  error: string;
}) {
  const { t } = useI18n();
  const chars = networth?.holders.filter((h) => h.kind === "character").length ?? 0;
  const corps = networth?.holders.filter((h) => h.kind === "corporation" && h.included).length ?? 0;

  // The trend: daily snapshots once there are two in the period; until then an
  // estimate walked back from today's figure by each day's realised profit.
  const trend = useMemo(() => {
    if (!networth) return null;
    const cutoff = new Date(Date.now() - period * 86400000).toISOString().slice(0, 10);
    const snaps = (nw?.history ?? []).filter((p) => p.date >= cutoff).map((p) => ({ date: p.date, value: p.total_isk }));
    if (snaps.length >= 2) return { points: snaps, estimated: false };
    if (!days) return null;
    let value = networth.total_isk;
    const points = new Array(days.length);
    for (let i = days.length - 1; i >= 0; i--) {
      points[i] = { date: days[i].date, value };
      value -= days[i].combined_pnl;
    }
    return { points, estimated: true };
  }, [networth, nw?.history, days, period]);

  if (!networth) {
    return (
      <Card>
        {refreshing ? (
          <div className="space-y-3">
            <div className="h-4 w-40 animate-pulse rounded bg-surface-2" />
            <div className="h-10 w-64 animate-pulse rounded bg-surface-2" />
            <div className="h-[150px] animate-pulse rounded bg-surface-2/50" />
            <div className="text-xs text-fg-tertiary">{t("fhFirstFetch")}</div>
          </div>
        ) : (
          <div className="text-sm text-fg-secondary">{error || t("fhNoNetWorth")}</div>
        )}
      </Card>
    );
  }

  const realised = journal?.totals.combined_pnl;
  return (
    <Card>
      <div className="text-[13px] text-fg-secondary">
        {t("fhNetWorth")} · {t(chars === 1 ? "fhOneCharacter" : "fhCharacters", { n: chars })}
        {corps > 0 && `, ${t(corps === 1 ? "fhOneCorp" : "fhCorps", { n: corps })}`}
      </div>
      <Tooltip delayDuration={150}>
        <TooltipTrigger asChild>
          <div className="my-1 w-fit cursor-help text-[clamp(28px,3.4vw,40px)] font-semibold leading-tight tracking-[-0.02em] text-fg tabular-nums">
            {isk(networth.total_isk)} ISK
          </div>
        </TooltipTrigger>
        <TooltipContent side="bottom" align="start" className="max-w-sm">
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
        </TooltipContent>
      </Tooltip>
      <div className="text-[13px]">
        {realised != null ? (
          <>
            <span className={cn("font-medium", realised >= 0 ? "text-profit" : "text-loss")}>{iskSigned(realised)}</span>{" "}
            <span className="text-fg-secondary">{t("fhRealised", { n: period })}</span>
          </>
        ) : (
          <span className="text-fg-tertiary">…</span>
        )}
      </div>
      {trend ? <NetWorthArea points={trend.points} /> : <div className="mt-2 h-[150px] animate-pulse rounded bg-surface-2/40" />}
      {trend?.estimated && <div className="mt-1 text-[11px] text-fg-tertiary">{t("fhTrendEstimated")}</div>}
      {(error || (nw?.warnings?.length ?? 0) > 0) && (
        <details className="mt-2 text-xs text-fg-tertiary">
          <summary className="cursor-pointer text-warn">{t("fhSomeMissing", { n: (nw?.warnings?.length ?? 0) + (error ? 1 : 0) })}</summary>
          <ul className="mt-1 list-disc space-y-0.5 pl-5">
            {error && <li>{error}</li>}
            {nw?.warnings?.map((w) => <li key={w}>{w}</li>)}
          </ul>
        </details>
      )}
    </Card>
  );
}

/** Net worth area chart: 2px accent line over a fading fill, a dot on today,
 *  and a crosshair with the day's figure on hover. */
function NetWorthArea({ points }: { points: { date: string; value: number }[] }) {
  const { t } = useI18n();
  const [hover, setHover] = useState<number | null>(null);
  const W = 600;
  const H = 150;
  const values = points.map((p) => p.value);
  const lo = Math.min(...values);
  const hi = Math.max(...values);
  const pad = (hi - lo) * 0.15 || Math.abs(hi) * 0.01 || 1;
  const min = lo - pad;
  const max = hi + pad * 0.5;
  const x = (i: number) => (points.length === 1 ? W / 2 : 1 + (i / (points.length - 1)) * (W - 2));
  const y = (v: number) => H - 6 - ((v - min) / (max - min)) * (H - 16);
  const line = points.map((p, i) => `${x(i)},${y(p.value)}`).join(" ");
  const last = points.length - 1;
  const h = hover != null ? points[hover] : null;

  return (
    <div className="relative mt-2 h-[150px]">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        className="absolute inset-0 h-full w-full"
        role="img"
        aria-label={t("fhTrendAria")}
        onMouseLeave={() => setHover(null)}
        onMouseMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          const i = Math.round(((e.clientX - r.left) / r.width) * last);
          setHover(Math.max(0, Math.min(last, i)));
        }}
      >
        <defs>
          <linearGradient id="nw-fill" x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor="rgb(var(--eve-accent))" stopOpacity="0.35" />
            <stop offset="1" stopColor="rgb(var(--eve-accent))" stopOpacity="0" />
          </linearGradient>
        </defs>
        <polygon points={`1,${H} ${line} ${W - 1},${H}`} fill="url(#nw-fill)" />
        <polyline points={line} fill="none" stroke="rgb(var(--eve-accent))" strokeWidth={2} vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
        {hover != null && <line x1={x(hover)} x2={x(hover)} y1={0} y2={H} stroke="rgb(var(--eve-border-light))" strokeWidth={1} vectorEffect="non-scaling-stroke" />}
      </svg>
      {/* Dots as HTML so they stay round under the stretched viewBox. */}
      {[hover ?? last].map((i) => (
        <span
          key="dot"
          className="pointer-events-none absolute h-2 w-2 -translate-x-1/2 -translate-y-1/2 rounded-full bg-eve-accent ring-2 ring-surface-1"
          style={{ left: `${(x(i) / W) * 100}%`, top: `${(y(points[i].value) / H) * 100}%` }}
        />
      ))}
      {h && hover != null && (
        <div
          className="pointer-events-none absolute top-0 z-10 rounded-lg border border-eve-border-light bg-surface-2 px-2.5 py-1.5 text-xs shadow-[0_8px_24px_rgba(0,0,0,0.5)]"
          style={{ left: `${(x(hover) / W) * 100}%`, transform: `translate(${hover > last / 2 ? "-105%" : "5%"}, 0)` }}
        >
          <div className="text-fg-tertiary">{h.date}</div>
          <div className="font-semibold tabular-nums text-fg">{isk(h.value)}</div>
        </div>
      )}
    </div>
  );
}

const SITS_COLORS = ["var(--cat-1)", "var(--cat-2)", "var(--cat-3)", "var(--cat-4)"];

function WhereItSits({ networth }: { networth?: NetWorth }) {
  const { t } = useI18n();
  if (!networth) {
    return (
      <Card>
        <div className="text-[13px] text-fg-secondary">{t("fhWhereItSits")}</div>
        <div className="mt-3 h-40 animate-pulse rounded-md bg-surface-2/50" />
      </Card>
    );
  }
  const b = networth.breakdown;
  const rows = [
    { label: t("fhWallets"), value: b.wallets_isk },
    { label: t("fhAssetsAtMarket"), value: b.assets_isk },
    { label: t("fhSellOrders"), value: b.sell_orders_isk },
    { label: t("fhBuyEscrow"), value: b.buy_escrow_isk },
  ];
  const total = rows.reduce((s, r) => s + Math.max(0, r.value), 0) || 1;
  return (
    <Card>
      <div className="text-[13px] text-fg-secondary">{t("fhWhereItSits")}</div>
      <div className="mb-1 mt-3 flex h-1.5 gap-[2px] overflow-hidden rounded-full">
        {rows.map((r, i) =>
          r.value > 0 ? <div key={r.label} style={{ width: `${(r.value / total) * 100}%`, background: SITS_COLORS[i] }} /> : null,
        )}
      </div>
      <ul className="mt-3 grid gap-2.5">
        {rows.map((r, i) => (
          <li key={r.label} className="flex items-baseline justify-between gap-3 text-sm">
            <span className="inline-flex items-center gap-2 text-fg">
              <span className="h-[7px] w-[7px] shrink-0 rounded-full" style={{ background: SITS_COLORS[i] }} />
              {r.label}
            </span>
            <span className="whitespace-nowrap tabular-nums text-fg">
              {isk(r.value)} <span className="text-xs text-fg-tertiary">{((Math.max(0, r.value) / total) * 100).toFixed(0)}%</span>
            </span>
          </li>
        ))}
        <li className="flex items-baseline justify-between gap-3 text-[13px] text-fg-secondary">
          <span>{t("fhPricedTypes")}</span>
          <span className="tabular-nums">
            {formatNumber(networth.priced_types)} / {formatNumber(networth.priced_types + networth.unpriced_types)}
          </span>
        </li>
      </ul>
    </Card>
  );
}

/** Daily profit, stacked: trading then manufacturing above zero, losses below
 *  it, so the sign reads from position as well as colour. */
function DailyProfitChart({ days, empty }: { days: DailyRow[]; empty: boolean }) {
  const { t } = useI18n();
  const [hover, setHover] = useState<number | null>(null);
  if (empty) return <div className="py-10 text-center text-xs text-fg-tertiary">{t("fhNoTrades")}</div>;
  const H = 140;
  const up = days.map((d) => Math.max(0, d.trading_pnl) + Math.max(0, d.manufacturing_pnl));
  const down = days.map((d) => Math.max(0, -d.trading_pnl) + Math.max(0, -d.manufacturing_pnl));
  const maxUp = Math.max(0, ...up);
  const maxDown = Math.max(0, ...down);
  const span = maxUp + maxDown || 1;
  const zero = (maxUp / span) * H;
  const px = (v: number) => (v / span) * H;
  const h = hover != null ? days[hover] : null;

  return (
    <div className="relative">
      <div className="relative flex items-stretch" style={{ height: H }} onMouseLeave={() => setHover(null)}>
        <div className="pointer-events-none absolute inset-x-0 border-t border-eve-border-light" style={{ top: zero }} />
        {days.map((d, i) => {
          const tUp = Math.max(0, d.trading_pnl);
          const mUp = Math.max(0, d.manufacturing_pnl);
          const lossH = px(down[i]);
          return (
            <div key={d.date} className="relative flex-1" onMouseEnter={() => setHover(i)}>
              <div className={cn("absolute inset-x-[18%]", hover === i && "opacity-80")}>
                {tUp > 0 && (
                  <div className={cn("absolute inset-x-0 bg-[var(--cat-1)]", mUp > 0 ? "" : "rounded-t-[2px]")} style={{ top: zero - px(tUp), height: px(tUp) }} />
                )}
                {mUp > 0 && (
                  <div
                    className="absolute inset-x-0 rounded-t-[2px] bg-[var(--cat-2)]"
                    style={{ top: zero - px(tUp) - px(mUp) - (tUp > 0 ? 2 : 0), height: px(mUp) }}
                  />
                )}
                {lossH > 0 && <div className="absolute inset-x-0 rounded-b-[2px] bg-loss" style={{ top: zero, height: Math.max(1, lossH) }} />}
              </div>
            </div>
          );
        })}
      </div>
      {h && hover != null && (
        <div
          className="pointer-events-none absolute top-0 z-10 rounded-lg border border-eve-border-light bg-surface-2 px-3 py-2 shadow-[0_8px_24px_rgba(0,0,0,0.5)]"
          style={{ left: `${((hover + 0.5) / days.length) * 100}%`, transform: `translate(${hover > days.length / 2 ? "-105%" : "5%"}, 0)` }}
        >
          <div className="mb-1 text-xs text-fg-tertiary">{h.date}</div>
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
      <div className="mt-1.5 flex justify-between text-[11px] text-fg-tertiary">
        <span>{days[0].date}</span>
        <span>{days[days.length - 1].date}</span>
      </div>
    </div>
  );
}

function ListCard({ title, children, more }: { title: string; children: React.ReactNode; more?: { label: string; onClick: () => void } }) {
  return (
    <Card className="flex flex-col">
      <h2 className="mb-2.5 text-sm font-semibold text-fg">{title}</h2>
      <div className="flex-1">{children}</div>
      {more && (
        <button type="button" onClick={more.onClick} className="mt-2 inline-flex w-fit items-center text-[13px] text-eve-accent hover:underline">
          {more.label} <ChevronRight className="h-3.5 w-3.5" />
        </button>
      )}
    </Card>
  );
}

function MoversCard({ title, rows, sign, onAll }: { title: string; rows: JournalByTypeRow[] | null; sign: 1 | -1; onAll: () => void }) {
  const { t } = useI18n();
  const movers = useMemo(() => {
    if (!rows) return null;
    return rows
      .filter((r) => (sign > 0 ? r.combined_profit > 0 : r.combined_profit < 0))
      .sort((a, b) => sign * (b.combined_profit - a.combined_profit))
      .slice(0, 5);
  }, [rows, sign]);

  return (
    <ListCard title={title} more={{ label: t("fhAllItems"), onClick: onAll }}>
      {!movers ? (
        <div className="h-32 animate-pulse rounded-md bg-surface-2/50" />
      ) : movers.length === 0 ? (
        <div className="border-t border-eve-border py-4 text-xs text-fg-tertiary">{sign > 0 ? t("fhNoWinners") : t("fhNoLosers")}</div>
      ) : (
        <ul>
          {movers.map((r) => (
            <li key={r.type_id} className="grid grid-cols-[minmax(0,1fr)_auto] gap-2 border-t border-eve-border py-1.5 text-[13.5px]">
              <span className="truncate text-fg">{r.type_name || `Type ${r.type_id}`}</span>
              <Tooltip delayDuration={150}>
                <TooltipTrigger asChild>
                  <span className={cn("cursor-help whitespace-nowrap font-medium tabular-nums", r.combined_profit >= 0 ? "text-profit" : "text-loss")}>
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
    </ListCard>
  );
}

function AttentionCard({
  plan,
  networth,
  onOpen,
  onOrders,
}: {
  plan: TodayPlan | null;
  networth?: NetWorth;
  onOpen: () => void;
  onOrders: () => void;
}) {
  const { t } = useI18n();
  const actions = plan?.actions ?? [];
  const count = (kind: string) => actions.filter((a) => a.kind === kind).length;
  const items = [
    { n: count("reprice"), label: t("fhAttnReprice"), dot: "rgb(var(--eve-warning))", go: onOrders },
    { n: count("deliver"), label: t("fhAttnDeliver"), dot: "rgb(var(--eve-accent))", go: onOpen },
    { n: count("list"), label: t("fhAttnList"), dot: "rgb(var(--eve-accent))", go: onOpen },
    { n: count("pi_restart"), label: t("fhAttnPi"), dot: "rgb(var(--text-tertiary))", go: onOpen },
  ].filter((i) => i.n > 0);
  const idle = networth?.breakdown.wallets_isk ?? 0;
  return (
    <ListCard title={t("fhAttention")} more={{ label: t("fhOpenChecklist", { n: actions.length }), onClick: onOpen }}>
      <ul>
        {items.map((i) => (
          <li key={i.label} className="border-t border-eve-border">
            <button type="button" onClick={i.go} className="flex w-full items-center gap-2.5 py-1.5 text-left text-[13.5px] text-fg hover:text-eve-accent">
              <span className="h-[7px] w-[7px] shrink-0 rounded-full" style={{ background: i.dot }} />
              <span className="flex-1">{i.label}</span>
              <span className="tabular-nums">{i.n}</span>
            </button>
          </li>
        ))}
        {idle > 0 && (
          <li className="flex items-center gap-2.5 border-t border-eve-border py-1.5 text-[13.5px] text-fg">
            <span className="h-[7px] w-[7px] shrink-0 rounded-full bg-[rgb(var(--text-tertiary))]" />
            <span className="flex-1">{t("fhAttnIdle", { isk: isk(idle) })}</span>
          </li>
        )}
        {items.length === 0 && (
          <li className="border-t border-eve-border py-1.5 text-xs text-fg-tertiary">{plan ? t("fhAttnClear") : t("fhAttnNoPlan")}</li>
        )}
      </ul>
    </ListCard>
  );
}

function HoldersCard({ networth, onToggleCorp }: { networth: NetWorth; onToggleCorp: (id: number, include: boolean) => void }) {
  const { t } = useI18n();
  return (
    <ListCard title={t("fhWhoHolds")}>
      <ul>
        {networth.holders.map((h) => (
          <li key={`${h.kind}-${h.id}`} className={cn("flex items-center gap-3 border-t border-eve-border py-1.5 text-[13.5px]", !h.included && "opacity-50")}>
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
    </ListCard>
  );
}

function TopAssetsCard({ networth }: { networth: NetWorth }) {
  const { t } = useI18n();
  return (
    <ListCard title={t("fhTopAssets")}>
      <ul>
        {networth.top_assets.map((a) => (
          <li key={a.type_id} className="grid grid-cols-[minmax(0,1fr)_auto] gap-2 border-t border-eve-border py-1.5 text-[13.5px]">
            <span className="truncate text-fg">
              {a.type_name}
              <span className="ml-1.5 text-xs text-fg-tertiary">×{formatNumber(a.quantity)}</span>
            </span>
            <span className="tabular-nums text-fg">{isk(a.value_isk)}</span>
          </li>
        ))}
      </ul>
    </ListCard>
  );
}
