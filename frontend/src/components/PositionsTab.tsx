import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { MapPin, Plus } from "lucide-react";
import { deleteManualPosition, getPositions, getStoredPositions } from "../lib/api";
import type { PositionLocation, PositionRow, PositionsResponse } from "../lib/types";
import { useI18n } from "../lib/i18n";
import type { MainTabId } from "../lib/cockpit";
import { formatIsk as formatIskLib, formatNumber } from "../lib/format";
import { useGlobalToast } from "./Toast";
import { useCharacterScope } from "./character/CharacterScopeProvider";
import { AddHoldingSheet } from "./positions/AddHoldingSheet";
import { PositionRowDrawer } from "./positions/PositionRowDrawer";
import { StockLevelsCard } from "./positions/StockLevelsCard";
import { savePriceAuditItems, unlistedItemLines, unlistedQty } from "../lib/positionTools";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Card, Stat, Why } from "@/components/ui/stat";
import { EmptyState } from "@/components/EmptyState";
import { LoadingBlock } from "@/components/ui/LoadingBlock";
import { CopyPrice } from "@/components/ui/CopyPrice";
import { ItemRef } from "@/components/ui/ItemRef";
import { cn } from "@/lib/utils";

/**
 * Assets → Positions. Everything you are holding that you paid for.
 *
 * Two sources, never merged (see internal/api/positions.go): FIFO positions
 * derived from real transactions, and hand-entered holdings for the stock
 * ESI cannot see. Each row answers one question — should I sell this today —
 * so unrealized profit is stated *net of* the sell-side broker fee and sales
 * tax. A position that only looks green before fees is not green.
 *
 * Six decide columns per docs/UI_DESIGN_SYSTEM.md §4; the lot dates, fee
 * arithmetic, target price and note live in the row drawer.
 */

const formatIsk = (value: number) =>
  formatIskLib(value, undefined, {
    maxTier: "T",
    space: false,
    decimals: { t: 2, b: 2, m: 2, k: 1, unit: 0 },
  });

/**
 * Per-unit prices, which need finer resolution than totals do.
 *
 * EVE prices run from 0.01 ISK minerals to billion-ISK hulls, and the totals
 * formatter's `unit: 0` renders a Tritanium cost of 4.00 and a Jita sell of
 * 3.91 as the same "4" — the gap vanishes from the two columns whose only job
 * is to show it, while Unrealized underneath says -13%. `maximumFractionDigits`
 * does not pad, so a 850 ISK price still prints as "850".
 */
const formatUnitPrice = (value: number) =>
  formatIskLib(value, undefined, {
    maxTier: "T",
    space: false,
    decimals: { t: 2, b: 2, m: 2, k: 2, unit: 2 },
  });

type SortKey = "unrealized" | "value" | "age" | "item";

/**
 * True when there is nothing left to sell on this holding.
 *
 * Measured against tradeable quantity, not total: reserved units are the ships
 * you actually fly, held back on purpose, so a stack of six with two reserved
 * and four listed has no outstanding work and should hide with the rest. Using
 * qty here would keep every reserved holding permanently visible, which is the
 * opposite of what the filter is for.
 *
 * The fallback covers rows cached before reserved quantities existed, where
 * tradeable_qty arrives as 0 alongside a real qty -- the same reading
 * internal/engine/today.go applies for the same reason.
 */
function isFullyListed(row: PositionRow): boolean {
  return unlistedQty(row) <= 0;
}

export function PositionsTab({ onNavigate }: { onNavigate: (tab: MainTabId) => void }) {
  const { t, locale } = useI18n();
  const { scope } = useCharacterScope();
  const { addToast } = useGlobalToast();

  const [data, setData] = useState<PositionsResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [inspected, setInspected] = useState<PositionRow | null>(null);
  const [adding, setAdding] = useState(false);
  const [sortKey, setSortKey] = useState<SortKey>("unrealized");
  const [hideFullyListed, setHideFullyListed] = useState(false);

  // Only the newest request may write: switching character or editing twice
  // must not let a slower, older answer land last.
  const requestRef = useRef(0);
  const load = useCallback(async () => {
    const request = ++requestRef.current;
    setLoading(true);
    setError(null);
    try {
      const fresh = await getPositions(scope);
      if (requestRef.current === request) setData(fresh);
    } catch (e: unknown) {
      if (requestRef.current === request) setError(e instanceof Error ? e.message : String(e));
    } finally {
      if (requestRef.current === request) setLoading(false);
    }
  }, [scope]);

  // Last time's rows paint at once; the fresh fetch replaces them.
  useEffect(() => {
    let settled = false;
    setData(null);
    getStoredPositions(scope)
      .then((stored) => {
        if (!settled && stored) setData((current) => current ?? stored);
      })
      .catch(() => {});
    void load();
    return () => {
      settled = true;
      requestRef.current++;
    };
  }, [load, scope]);

  const priceAtHubs = useCallback(
    (list: PositionRow[]) => {
      const lines = unlistedItemLines(list);
      if (!lines) {
        addToast(t("positionsNothingUnlisted"), "info", 3000);
        return;
      }
      savePriceAuditItems(lines);
      onNavigate("price_audit");
    },
    [addToast, onNavigate, t],
  );

  const rows = useMemo(() => {
    let list = [...(data?.rows ?? [])];
    if (hideFullyListed) list = list.filter((r) => !isFullyListed(r));
    list.sort((a, b) => {
      switch (sortKey) {
        case "value":
          return b.market_value - a.market_value;
        case "age":
          return b.days_held - a.days_held;
        case "item":
          return (a.type_name || "").localeCompare(b.type_name || "");
        default:
          return Math.abs(b.unrealized_isk) - Math.abs(a.unrealized_isk);
      }
    });
    return list;
  }, [data, hideFullyListed, sortKey]);

  // Stated on the toggle: a filter you cannot see the effect of reads as a
  // bug the first time a holding you expected is absent.
  const hiddenFullyListed = useMemo(
    () => (data?.rows ?? []).filter(isFullyListed).length,
    [data],
  );

  const removeManual = useCallback(
    async (manualID: number) => {
      try {
        await deleteManualPosition(manualID);
        setInspected(null);
        await load();
      } catch (e: unknown) {
        addToast(e instanceof Error ? e.message : String(e), "error", 4000);
      }
    },
    [addToast, load],
  );

  return (
    <div className="flex h-full min-h-0 flex-col gap-3 bg-surface-0 p-4">
      {/* Toolbar. The page header names the page; this line states the model
          in one sentence, with the full version under "Why?". */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="min-w-0 text-[13px] text-fg-tertiary">
          {t("positionsSubtitleShort")}
          <Why>{t("positionsSubtitle")}</Why>
        </p>
        <div className="flex shrink-0 items-center gap-2">
          <select
            value={sortKey}
            onChange={(e) => setSortKey(e.target.value as SortKey)}
            className="h-8 rounded-md border border-eve-border bg-surface-1 px-2 text-[13px] text-fg"
            aria-label={t("positionsSortBy")}
          >
            <option value="unrealized">{t("positionsColUnrealized")}</option>
            <option value="value">{t("positionsKpiValue")}</option>
            <option value="age">{t("positionsColAge")}</option>
            <option value="item">{t("colItem")}</option>
          </select>
          <label className="inline-flex h-8 cursor-pointer select-none items-center gap-1.5 rounded-md border border-eve-border bg-surface-1 px-2 text-[13px] text-fg-secondary hover:text-fg">
            <input
              id="positions-hide-fully-listed"
              type="checkbox"
              checked={hideFullyListed}
              onChange={(e) => setHideFullyListed(e.target.checked)}
              className="accent-eve-accent"
            />
            {t("positionsHideFullyListed")}
            {hideFullyListed && hiddenFullyListed > 0 && (
              <span className="tabular-nums text-xs text-fg-tertiary">({hiddenFullyListed})</span>
            )}
          </label>
          <Button
            variant="outline"
            size="md"
            onClick={() => priceAtHubs(rows)}
            disabled={rows.length === 0}
            title={t("positionsPriceAtHubsHint")}
          >
            {t("positionsPriceAtHubs")}
          </Button>
          <Button variant="primary" size="md" onClick={() => setAdding(true)}>
            <Plus className="mr-1 h-3.5 w-3.5" />
            {t("positionsAdd")}
          </Button>
          <Button
            variant="outline"
            size="md"
            onClick={() => void load()}
            disabled={loading}
            title={data?.generated_at ? t("positionsAsOf", { time: new Date(data.generated_at).toLocaleString(locale) }) : undefined}
          >
            {loading ? t("positionsRefreshing") : t("positionsRefresh")}
          </Button>
        </div>
      </div>

      {error && <div className="rounded-lg bg-loss/10 px-3 py-2 text-[13px] text-loss">{error}</div>}
      {/* Read failures are warnings: the numbers below are incomplete. */}
      {(data?.assets_failed || data?.pricing_failed || data?.orders_failed) && (
        <div className="space-y-0.5 rounded-lg bg-warn/10 px-3 py-2 text-[13px] text-warn">
          {data?.assets_failed && <div>{t("positionsAssetsFailed")}</div>}
          {data?.pricing_failed && <div>{t("positionsPricingFailed")}</div>}
          {data?.orders_failed && <div>{t("positionsOrdersFailed")}</div>}
        </div>
      )}

      {data && rows.length > 0 && (
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
          <Card>
            <Stat label={t("positionsKpiPositions")} value={String(rows.length)} size="lg" />
          </Card>
          <Card>
            <Stat label={t("positionsKpiCost")} value={`${formatIsk(data.total_cost_basis)} ISK`} size="lg" />
          </Card>
          <Card>
            <Stat label={t("positionsKpiValue")} value={`${formatIsk(data.total_market_value)} ISK`} size="lg" />
          </Card>
          <Card>
            <Stat
              label={t("positionsKpiUnrealized")}
              value={`${data.total_unrealized >= 0 ? "+" : ""}${formatIsk(data.total_unrealized)} ISK`}
              tone={data.total_unrealized >= 0 ? "profit" : "loss"}
              size="lg"
              sub={t("positionsNetOfFees")}
            />
          </Card>
        </div>
      )}

      <StockLevelsCard levels={data?.stock_levels ?? []} onOpen={() => onNavigate("stockpiles")} t={t} />

      {/* Withheld and corrected stock, stated in one line each. Dropping rows
          silently would be the same mistake as showing them: the ledger and the
          hangars disagree by a knowable amount. */}
      {((data?.phantom_count ?? 0) > 0 || (data?.reconciled_count ?? 0) > 0) && (
        <div className="flex flex-wrap gap-x-6 gap-y-1 text-[13px] text-fg-tertiary">
          {(data?.phantom_count ?? 0) > 0 && (
            <span>
              {t("positionsPhantomShort", {
                count: String(data?.phantom_count ?? 0),
                isk: formatIsk(data?.phantom_cost_basis ?? 0),
              })}
              <Why>
                {t("positionsPhantomWithheld", {
                  count: String(data?.phantom_count ?? 0),
                  isk: formatIsk(data?.phantom_cost_basis ?? 0),
                })}
              </Why>
            </span>
          )}
          {(data?.reconciled_count ?? 0) > 0 && (
            <span>
              {t("positionsReconciledShort", {
                count: String(data?.reconciled_count ?? 0),
                isk: formatIsk(data?.reconciled_write_off_isk ?? 0),
              })}
              <Why>
                {t("positionsReconciledSummary", {
                  count: String(data?.reconciled_count ?? 0),
                  isk: formatIsk(data?.reconciled_write_off_isk ?? 0),
                })}
              </Why>
            </span>
          )}
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-auto rounded-[10px] bg-surface-1">
        {loading && !data && <LoadingBlock label={t("positionsLoading")} />}
        {!loading && rows.length === 0 && (
          <EmptyState reason="no_data" hints={[t("positionsEmptyHint")]} />
        )}
        {rows.length > 0 && (
          <table className="w-full">
            <thead className="sticky top-0 z-10 bg-surface-1">
              <tr className="border-b border-eve-border text-xs text-fg-tertiary">
                <th className="px-3 py-2 text-left font-medium">{t("colItem")}</th>
                <th className="px-3 py-2 text-right font-medium">{t("positionsColQty")}</th>
                <th className="px-3 py-2 text-right font-medium">{t("positionsColAvgCost")}</th>
                <th className="px-3 py-2 text-right font-medium">{t("positionsColNow")}</th>
                <th className="px-3 py-2 text-right font-medium">{t("positionsColUnrealized")}</th>
                <th className="px-3 py-2 text-right font-medium">{t("positionsColAge")}</th>
                <th className="w-px px-2 py-1.5" />
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <Row
                  key={`${row.source}-${row.manual_id ?? 0}-${row.type_id}`}
                  row={row}
                  onInspect={setInspected}
                  assetsFailed={!!data?.assets_failed}
                  t={t}
                />
              ))}
            </tbody>
          </table>
        )}
      </div>

      <PositionRowDrawer
        row={inspected}
        salesTaxPercent={data?.sales_tax_percent ?? 0}
        brokerFeePercent={data?.broker_fee_percent ?? 0}
        onClose={() => setInspected(null)}
        onDelete={(id) => void removeManual(id)}
        onRuleSaved={() => void load()}
        stockLevels={data?.stock_levels ?? []}
        onPriceAtHubs={(row) => priceAtHubs((data?.rows ?? []).filter((r) => r.type_id === row.type_id))}
        t={t}
        locale={locale}
      />

      <AddHoldingSheet
        open={adding}
        onClose={() => setAdding(false)}
        onSaved={() => void load()}
        t={t}
      />
    </div>
  );
}

/**
 * Where a holding is, in one line.
 *
 * Renders nothing when locations are absent, which means no asset coverage -- a
 * manual row, or a character whose assets would not read -- rather than an
 * empty hangar. A stack inside a container names it, because "in Jita" and "in
 * Jita, in the can" are different errands. The rest of the breakdown is in the
 * row drawer; a row is scanned, not studied, and four stations inline would
 * push the numbers off the line.
 */
function PositionWhere({
  locations,
  assetsFailed,
  source,
  t,
}: {
  locations?: PositionLocation[];
  assetsFailed: boolean;
  source: string;
  t: ReturnType<typeof useI18n>["t"];
}) {
  if (!locations || locations.length === 0) {
    // Three different situations, and only one of them is worth flagging.
    // A manual row was typed in by hand and never claimed to be in a hangar,
    // and an unreadable hangar proves nothing either way -- saying "not in
    // your assets" in either case would be an accusation we cannot support.
    if (source === "manual" || assetsFailed) return null;
    return (
      <div
        className="mt-0.5 flex min-w-0 items-center gap-1 font-ui text-t-caption text-warn-dim"
        title={t("positionsNotInAssetsHint")}
      >
        <MapPin className="h-3 w-3 shrink-0" aria-hidden="true" />
        <span className="truncate">{t("positionsNotInAssets")}</span>
      </div>
    );
  }
  const [first, ...rest] = locations;
  return (
    <div
      className="mt-0.5 flex min-w-0 items-center gap-1 font-ui text-t-caption text-fg-tertiary"
      title={locations.map(describeLocation).join("\n")}
    >
      <MapPin className="h-3 w-3 shrink-0" aria-hidden="true" />
      <span className="truncate">
        {shortLocationName(first.location_name)}
        {first.container_name && (
          <span className="text-fg-secondary"> · {first.container_name}</span>
        )}
        {first.flag && <span className="text-warn-dim"> · {first.flag}</span>}
      </span>
      {rest.length > 0 && (
        <span className="shrink-0">
          {t("positionsMoreLocations", { count: String(rest.length) })}
        </span>
      )}
    </div>
  );
}

/** One location as a line of plain text, for tooltips and the drawer. */
export function describeLocation(l: PositionLocation): string {
  return [
    `${l.qty.toLocaleString()} × ${l.location_name}`,
    l.container_name ? `(${l.container_name})` : "",
    l.flag ? `[${l.flag}]` : "",
    l.character_name ? `— ${l.character_name}` : "",
  ]
    .filter(Boolean)
    .join(" ");
}

/**
 * Station names are long and the front identifies them: "Jita IV - Moon 4 -
 * Caldari Navy Assembly Plant" is Jita IV-4 to anyone who plays. Trim the
 * owner-corporation tail, never the system.
 */
function shortLocationName(name: string): string {
  if (!name) return "";
  const parts = name.split(" - ");
  return parts.length <= 2 ? name : parts.slice(0, 2).join(" - ");
}

function Row({
  row,
  onInspect,
  assetsFailed,
  t,
}: {
  row: PositionRow;
  onInspect: (row: PositionRow) => void;
  assetsFailed: boolean;
  t: ReturnType<typeof useI18n>["t"];
}) {
  const priced = row.market_price > 0;
  return (
    <tr
      className="h-row cursor-pointer border-b border-eve-border/40 transition-colors hover:bg-surface-2/70"
      onClick={(e) => {
        if ((e.target as HTMLElement).closest("button, a")) return;
        onInspect(row);
      }}
    >
      <td className="max-w-[320px] px-2 py-1">
        <ItemRef
          typeId={row.type_id}
          name={row.type_name}
          tone="emphasis"
          market
          copyName
          marketLabel={t("positionsListHint")}
          subtitle={row.source === "manual" ? t("positionsSourceManual") : undefined}
        />
        <PositionWhere locations={row.locations} assetsFailed={assetsFailed} source={row.source} t={t} />
      </td>
      <td className="px-3 py-1.5 text-right font-num tnum text-t-cell text-fg-secondary">
        {row.reconciled && row.ledger_qty ? (
          <span
            className="mr-1 text-t-caption text-warn-dim line-through"
            title={t("positionsReconciledHint", {
              ledger: formatNumber(row.ledger_qty),
              held: formatNumber(row.qty),
            })}
          >
            {formatNumber(row.ledger_qty)}
          </span>
        ) : null}
        {formatNumber(row.qty)}
      </td>
      <td className="px-3 py-1.5 text-right font-num tnum text-t-cell text-fg-secondary">
        {formatUnitPrice(row.avg_unit_cost)}
      </td>
      <td className="px-3 py-1.5 text-right font-num tnum text-t-cell text-fg">
        {priced ? (
          <span className="inline-flex items-center justify-end gap-1">
            {formatUnitPrice(row.market_price)}
            <CopyPrice value={row.market_price} label={t("copyPrice")} />
          </span>
        ) : (
          <span className="cursor-help text-warn" title={t("positionsNoPrice")}>
            —
          </span>
        )}
      </td>
      <td className="px-3 py-1.5 text-right">
        {priced ? (
          <div className="leading-tight">
            <div
              className={cn(
                "font-num tnum text-t-cell",
                row.unrealized_isk >= 0 ? "text-profit" : "text-loss",
              )}
            >
              {row.unrealized_isk >= 0 ? "+" : ""}
              {formatIsk(row.unrealized_isk)}
            </div>
            <div className="font-num tnum text-t-caption text-fg-tertiary">
              {row.unrealized_pct >= 0 ? "+" : ""}
              {row.unrealized_pct.toFixed(1)}%
            </div>
          </div>
        ) : (
          <span className="text-fg-tertiary">—</span>
        )}
      </td>
      <td className="px-3 py-1.5 text-right font-num tnum text-t-cell text-fg-secondary">
        {t("positionsAgeDays", { n: row.days_held })}
      </td>
      <td className="px-3 py-1.5 text-right">
        {/* Status, most decision-relevant first. A holding behind a target is
            the reason it is absent from Today's queue, so it has to be legible
            here rather than only inside the drawer. */}
        <span className="inline-flex flex-wrap items-center justify-end gap-1">
          {row.target_price ? (
            row.target_met ? (
              <Badge tone="profit">{t("holdingRuleTargetMet")}</Badge>
            ) : (
              <Badge tone="info" title={t("holdingRuleTargetHint")}>
                {t("holdingRuleWaiting", { price: formatIsk(row.target_price) })}
              </Badge>
            )
          ) : null}
          {row.reserved_qty ? (
            <Badge tone="neutral" title={t("holdingRuleReservedHint")}>
              {t("holdingRuleTradeable", {
                n: formatNumber(row.tradeable_qty),
                total: formatNumber(row.qty),
              })}
            </Badge>
          ) : null}
          {row.listed_qty > 0 ? (
            <Badge tone="accent" title={t("positionsListedHint")}>
              {t("positionsListed", { n: formatNumber(row.listed_qty) })}
            </Badge>
          ) : null}
          {!row.target_price && !row.reserved_qty && row.listed_qty <= 0 && (
            <span className="text-fg-tertiary">—</span>
          )}
        </span>
      </td>
    </tr>
  );
}
