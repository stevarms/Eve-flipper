import { useEffect, useState, useCallback } from "react";
import { OpenMarketButton } from "@/components/ui/OpenMarketButton";
import { CopyButton } from "@/components/ui/CopyButton";
import { getHotZones, refreshDemandData, getRegionOpportunities } from "../lib/api";
import { useI18n, type TranslationKey } from "../lib/i18n";
import { formatISK as formatIskLib } from "../lib/format";
import type { DemandRegion, RegionOpportunities, TradeOpportunity } from "../lib/types";
import { EmptyState } from "./EmptyState";
import { AlertTriangle, CheckCircle2, Flame, Package, Radar, RefreshCw, Skull, TrendingUp, Users } from "lucide-react";

interface WarTrackerProps {
  onError?: (msg: string) => void;
  onOpenRegionArbitrage?: (regionName: string) => void;
}

export function WarTracker({ onError, onOpenRegionArbitrage }: WarTrackerProps) {
  const { t } = useI18n();
  const [hotZones, setHotZones] = useState<DemandRegion[]>([]);
  const [loading, setLoading] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [fromCache, setFromCache] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [selectedRegion, setSelectedRegion] = useState<DemandRegion | null>(null);
  const [refreshProgress, setRefreshProgress] = useState<string | null>(null);

  const loadData = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const resp = await getHotZones(50);
      setHotZones(resp.hot_zones || []);
      setFromCache(resp.from_cache);
    } catch (e) {
      const msg = e instanceof Error ? e.message : "Failed to load data";
      setError(msg);
      onError?.(msg);
    } finally {
      setLoading(false);
    }
  }, [onError]);

  const handleRefresh = async () => {
    setRefreshing(true);
    setRefreshProgress(null);
    setError(null);
    try {
      await refreshDemandData((msg) => setRefreshProgress(msg));
      await loadData();
    } catch (e) {
      const msg = e instanceof Error ? e.message : "Failed to refresh";
      setError(msg);
      onError?.(msg);
    } finally {
      setRefreshing(false);
      setRefreshProgress(null);
    }
  };

  // Compact ISK — kill totals in busy regions can reach 1e15 during major
  // wars, so this callsite keeps its Q tier. Defers to lib/format.ts, which
  // is also negative-safe (the previous inline copy compared on the signed
  // value and would have shown raw digits for a negative input).
  const formatISK = (value: number) => formatIskLib(value);

  const warZones = hotZones.filter(z => z.status === "war");
  const conflictZones = hotZones.filter(z => z.status === "conflict");
  const elevatedZones = hotZones.filter(z => z.status === "elevated");
  const normalZones = hotZones.filter(z => z.status === "normal");

  return (
    <div className="flex-1 flex flex-col gap-4 bg-surface-0 p-4 overflow-auto">
      {/* Header */}
      <div className="flex items-center justify-between flex-wrap gap-2">
        <div>
          <h2 className="text-sm font-semibold text-fg flex items-center gap-2">
            <Radar size={15} className="text-fg-tertiary" aria-hidden="true" />
            {t("warTrackerTitle") || "War Tracker"}
          </h2>
          <p className="text-xs text-fg-tertiary mt-1">
            {t("warTrackerDesc") || "Monitor kill activity across EVE regions to find war profit opportunities"}
          </p>
        </div>
        <div className="flex items-center gap-2">
          {fromCache && (
            <span className="text-xs text-fg-tertiary px-2 py-1 bg-surface-2 rounded-md">
              {t("fromCache") || "From cache"}
            </span>
          )}
          {refreshing && refreshProgress && (
            <span className="text-xs text-eve-accent animate-pulse max-w-[200px] truncate">
              {refreshProgress}
            </span>
          )}
          <button
            onClick={handleRefresh}
            disabled={refreshing || loading}
            className="h-7 px-3 text-xs font-semibold bg-eve-accent text-eve-on-accent rounded-md hover:opacity-90 disabled:opacity-50 disabled:cursor-not-allowed transition-opacity"
          >
            {refreshing ? t("refreshing") || "Refreshing…" : t("scan") || "Scan"}
          </button>
          <button
            onClick={loadData}
            disabled={loading}
            className="h-7 w-7 inline-flex items-center justify-center rounded-md text-fg-secondary hover:bg-surface-2 hover:text-fg disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
            aria-label={t("refresh" as TranslationKey) || "Reload"}
            title="Reload"
          >
            <RefreshCw size={14} className={loading ? "animate-spin" : ""} aria-hidden="true" />
          </button>
        </div>
      </div>

      {/* Error */}
      {error && (
        <div className="rounded-[10px] bg-loss/10 px-3 py-2 text-xs text-loss">
          {error}
        </div>
      )}

      {/* Loading (non-refresh) */}
      {loading && !refreshing && hotZones.length === 0 && (
        <div className="flex-1 flex items-center justify-center">
          <div className="text-fg-tertiary text-sm animate-pulse">
            {t("loadingRegions") || "Loading region data..."}
          </div>
        </div>
      )}

      {hotZones.length > 0 && (
        <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
          <div className="rounded-[10px] bg-loss/10 p-3">
            <div className="text-2xl font-bold tabular-nums text-loss">{warZones.length}</div>
            <div className="flex items-center gap-1 text-xs text-loss"><Flame size={12} aria-hidden="true" /> {t("warZones") || "War Zones"}</div>
          </div>
          <div className="rounded-[10px] bg-orange-400/10 p-3">
            <div className="text-2xl font-bold tabular-nums text-orange-400">{conflictZones.length}</div>
            <div className="flex items-center gap-1 text-xs text-orange-400"><AlertTriangle size={12} aria-hidden="true" /> {t("conflicts") || "Conflicts"}</div>
          </div>
          <div className="rounded-[10px] bg-warn/10 p-3">
            <div className="text-2xl font-bold tabular-nums text-warn">{elevatedZones.length}</div>
            <div className="flex items-center gap-1 text-xs text-warn"><TrendingUp size={12} aria-hidden="true" /> {t("elevated") || "Elevated"}</div>
          </div>
          <div className="rounded-[10px] bg-profit/10 p-3">
            <div className="text-2xl font-bold tabular-nums text-profit">{normalZones.length}</div>
            <div className="flex items-center gap-1 text-xs text-profit"><CheckCircle2 size={12} aria-hidden="true" /> {t("normal") || "Normal"}</div>
          </div>
        </div>
      )}

      {/* Hot Zones List */}
      {hotZones.length > 0 && (
        <div className="flex-1 flex flex-col gap-2 min-h-0 overflow-auto">
          {/* War Zones */}
          {warZones.length > 0 && (
            <div className="space-y-2">
              <h3 className="text-sm font-semibold text-loss flex items-center gap-2 sticky top-0 bg-surface-0 py-1">
                <Flame size={14} aria-hidden="true" /> {t("warZonesTitle") || "Active War Zones"} ({warZones.length})
              </h3>
              <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
                {warZones.map(zone => (
                  <RegionCard key={zone.region_id} zone={zone} formatISK={formatISK} onClick={() => setSelectedRegion(zone)} />
                ))}
              </div>
            </div>
          )}

          {/* Conflicts */}
          {conflictZones.length > 0 && (
            <div className="space-y-2">
              <h3 className="text-sm font-semibold text-orange-400 flex items-center gap-2 sticky top-0 bg-surface-0 py-1">
                <AlertTriangle size={14} aria-hidden="true" /> {t("conflictsTitle") || "Active Conflicts"} ({conflictZones.length})
              </h3>
              <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
                {conflictZones.map(zone => (
                  <RegionCard key={zone.region_id} zone={zone} formatISK={formatISK} onClick={() => setSelectedRegion(zone)} />
                ))}
              </div>
            </div>
          )}

          {/* Elevated */}
          {elevatedZones.length > 0 && (
            <div className="space-y-2">
              <h3 className="text-sm font-semibold text-warn flex items-center gap-2 sticky top-0 bg-surface-0 py-1">
                <TrendingUp size={14} aria-hidden="true" /> {t("elevatedTitle") || "Elevated Activity"} ({elevatedZones.length})
              </h3>
              <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
                {elevatedZones.map(zone => (
                  <RegionCard key={zone.region_id} zone={zone} formatISK={formatISK} onClick={() => setSelectedRegion(zone)} />
                ))}
              </div>
            </div>
          )}

          {/* Normal - collapsed by default */}
          {normalZones.length > 0 && (
            <details className="space-y-2">
              <summary className="text-sm font-semibold text-profit flex items-center gap-2 cursor-pointer sticky top-0 bg-surface-0 py-1">
                <CheckCircle2 size={14} aria-hidden="true" /> {t("normalTitle") || "Normal Activity"} ({normalZones.length})
              </summary>
              <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3 pt-2">
                {normalZones.map(zone => (
                  <RegionCard key={zone.region_id} zone={zone} formatISK={formatISK} onClick={() => setSelectedRegion(zone)} />
                ))}
              </div>
            </details>
          )}
        </div>
      )}

      {/* Region Detail Popup */}
      {selectedRegion && (
        <RegionDetailPopup
          region={selectedRegion}
          onClose={() => setSelectedRegion(null)}
          onOpenArbitrage={() => {
            onOpenRegionArbitrage?.(selectedRegion.region_name);
            setSelectedRegion(null);
          }}
          formatISK={formatISK}
        />
      )}

      {/* Empty state — hidden while refreshing */}
      {!loading && !refreshing && hotZones.length === 0 && !error && (
        <div className="flex-1 flex flex-col items-center justify-center text-fg-tertiary">
          <EmptyState reason="no_data" titleOverride={t("noDataYet") || "No data yet"} />
          <button
            onClick={handleRefresh}
            className="mt-2 h-8 px-4 text-xs font-semibold bg-eve-accent text-eve-on-accent rounded-md hover:opacity-90 transition-opacity"
          >
            {t("loadRegionData") || "Load Region Data"}
          </button>
        </div>
      )}

      {/* Refreshing state (when no data yet) */}
      {refreshing && hotZones.length === 0 && (
        <div className="flex-1 flex flex-col items-center justify-center text-fg-tertiary">
          <div className="text-4xl mb-4 animate-pulse">🛰️</div>
          <div className="text-sm animate-pulse">
            {refreshProgress || t("refreshing") || "Refreshing…"}
          </div>
        </div>
      )}
    </div>
  );
}

// Region Card Component
interface RegionCardProps {
  zone: DemandRegion;
  formatISK: (value: number) => string;
  onClick?: () => void;
}

function RegionCard({ zone, formatISK, onClick }: RegionCardProps) {
  const getStatusBorder = (status: string) => {
    switch (status) {
      case "war": return "ring-1 ring-inset ring-loss/40";
      case "conflict": return "ring-1 ring-inset ring-orange-400/40";
      case "elevated": return "ring-1 ring-inset ring-warn/30";
      default: return "";
    }
  };

  const hotScorePercent = Math.round((zone.hot_score - 1) * 100);
  const hotScoreDisplay = hotScorePercent >= 0 ? `+${hotScorePercent}%` : `${hotScorePercent}%`;

  return (
    <div 
      className={`p-3 bg-surface-1 rounded-[10px] hover:bg-surface-2/70 transition-colors cursor-pointer ${getStatusBorder(zone.status)}`}
      onClick={onClick}
      role="button"
      tabIndex={0}
      onKeyDown={(e) => e.key === "Enter" && onClick?.()}
    >
      <div className="flex items-start justify-between gap-2">
        <div>
          <div className="font-semibold text-fg">{zone.region_name}</div>
          <div className="text-xs text-fg-tertiary mt-0.5">
            {zone.kills_today.toLocaleString()} kills/day
            <span className={`ml-2 ${zone.hot_score >= 1.2 ? 'text-loss' : 'text-fg-tertiary'}`}>
              ({hotScoreDisplay} vs avg)
            </span>
          </div>
        </div>
        <div className={`text-lg font-bold ${
          zone.status === "war" ? "text-loss" :
          zone.status === "conflict" ? "text-orange-400" :
          zone.status === "elevated" ? "text-warn" : "text-profit"
        }`}>
          {zone.hot_score.toFixed(1)}x
        </div>
      </div>
      
      <div className="mt-2 flex flex-wrap gap-2 text-xs">
        <div className="inline-flex items-center gap-1 px-2 py-0.5 bg-surface-2 rounded-md text-fg-secondary">
          <Users size={11} aria-hidden="true" /> {zone.active_players.toLocaleString()} active
        </div>
        <div className="inline-flex items-center gap-1 px-2 py-0.5 bg-surface-2 rounded-md text-fg-secondary">
          <Skull size={11} aria-hidden="true" /> {formatISK(zone.isk_destroyed)} ISK lost
        </div>
      </div>

      {zone.top_ships && zone.top_ships.length > 0 && (
        <div className="mt-2 text-xs text-fg-tertiary">
          <span className="text-fg">Top losses:</span>{" "}
          {zone.top_ships.slice(0, 3).join(", ")}
        </div>
      )}
      
      <div className="mt-2 text-xs text-eve-accent opacity-60">
        Click for details →
      </div>
    </div>
  );
}

// Region Detail Popup Component
interface RegionDetailPopupProps {
  region: DemandRegion;
  onClose: () => void;
  onOpenArbitrage: () => void;
  formatISK: (value: number) => string;
}

function RegionDetailPopup({ region, onClose, onOpenArbitrage, formatISK }: RegionDetailPopupProps) {
  const { t } = useI18n();
  const [opportunities, setOpportunities] = useState<RegionOpportunities | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  
  useEffect(() => {
    const loadOpportunities = async () => {
      setLoading(true);
      setError(null);
      try {
        const data = await getRegionOpportunities(region.region_id);
        setOpportunities(data);
      } catch (e) {
        setError(e instanceof Error ? e.message : "Failed to load opportunities");
      } finally {
        setLoading(false);
      }
    };
    loadOpportunities();
  }, [region.region_id]);

  const hotScorePercent = Math.round((region.hot_score - 1) * 100);
  const hotScoreDisplay = hotScorePercent >= 0 ? `+${hotScorePercent}%` : `${hotScorePercent}%`;

  const getStatusInfo = (status: string) => {
    switch (status) {
      case "war": return { icon: <Flame size={22} aria-hidden="true" />, label: t("statusWar") || "Active War", color: "text-loss", bg: "bg-loss/10" };
      case "conflict": return { icon: <AlertTriangle size={22} aria-hidden="true" />, label: t("statusConflict") || "Conflict Zone", color: "text-orange-400", bg: "bg-orange-400/10" };
      case "elevated": return { icon: <TrendingUp size={22} aria-hidden="true" />, label: t("statusElevated") || "Elevated Activity", color: "text-warn", bg: "bg-warn/10" };
      default: return { icon: <CheckCircle2 size={22} aria-hidden="true" />, label: t("statusNormal") || "Normal Activity", color: "text-profit", bg: "bg-profit/10" };
    }
  };

  const statusInfo = getStatusInfo(region.status);

  const formatPrice = (value: number) => {
    if (value >= 1e9) return `${(value / 1e9).toFixed(1)}B`;
    if (value >= 1e6) return `${(value / 1e6).toFixed(1)}M`;
    if (value >= 1e3) return `${(value / 1e3).toFixed(1)}K`;
    return value.toFixed(0);
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/70" onClick={onClose}>
      <div 
        className="bg-surface-1 rounded-[10px] max-w-3xl w-full mx-2 sm:mx-0 max-h-[95vh] sm:max-h-[90vh] flex flex-col shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header - fixed at top */}
        <div className="shrink-0 bg-surface-1 border-b border-eve-border p-4 flex items-start justify-between">
          <div>
            <div className="flex items-center gap-2">
              <span className={statusInfo.color}>{statusInfo.icon}</span>
              <h2 className="text-xl font-bold text-fg">{region.region_name}</h2>
            </div>
            <div className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-xs mt-2 ${statusInfo.bg} ${statusInfo.color}`}>
              {statusInfo.label}
            </div>
            {/* Security and distance info */}
            {opportunities && (
              <div className="flex items-center gap-3 mt-2 text-xs">
                {/* Security blocks */}
                <div className="flex items-center gap-1">
                  {opportunities.security_blocks?.map((block, i) => (
                    <span
                      key={i}
                      className={`w-3 h-3 rounded-md ${
                        block === "high" ? "bg-profit" :
                        block === "low" ? "bg-warn" : "bg-loss"
                      }`}
                      title={block === "high" ? "Highsec" : block === "low" ? "Lowsec" : "Nullsec"}
                    />
                  ))}
                  <span className="text-fg-tertiary ml-1">
                    {opportunities.security_class === "highsec" ? "Highsec" :
                     opportunities.security_class === "lowsec" ? "Lowsec" : "Nullsec"}
                  </span>
                </div>
                {/* Distance from Jita */}
                {opportunities.jumps_from_jita > 0 && (
                  <div className="flex items-center gap-1 text-fg-tertiary">
                    <span>•</span>
                    <span className="text-eve-accent font-medium">{opportunities.jumps_from_jita}</span>
                    <span>{t("jumpsFromJita") || "jumps from Jita"}</span>
                    {opportunities.main_system && (
                      <span className="text-fg">→ {opportunities.main_system}</span>
                    )}
                  </div>
                )}
              </div>
            )}
          </div>
          <button
            onClick={onClose}
            className="p-2 hover:bg-surface-2/70 rounded-md transition-colors text-fg-tertiary hover:text-fg"
          >
            ✕
          </button>
        </div>

        {/* Content - scrollable */}
        <div className="flex-1 overflow-auto p-4 space-y-4">
          {/* Stats Grid */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
            <div className="p-3 bg-surface-2/50 rounded-md">
              <div className={`text-2xl font-bold ${statusInfo.color}`}>{region.hot_score.toFixed(1)}x</div>
              <div className="text-xs text-fg-tertiary">{t("activityIndex") || "Activity Index"}</div>
            </div>
            <div className="p-3 bg-surface-2/50 rounded-md">
              <div className="text-2xl font-bold text-fg">{region.kills_today.toLocaleString()}</div>
              <div className="text-xs text-fg-tertiary">{t("killsPerDay") || "Kills/Day"}</div>
            </div>
            <div className="p-3 bg-surface-2/50 rounded-md">
              <div className="text-2xl font-bold text-fg">{region.active_players.toLocaleString()}</div>
              <div className="text-xs text-fg-tertiary">{t("activePlayers") || "Active Players"}</div>
            </div>
            <div className="p-3 bg-surface-2/50 rounded-md">
              <div className="text-2xl font-bold text-eve-accent">{hotScoreDisplay}</div>
              <div className="text-xs text-fg-tertiary">{t("vsBaseline") || "vs Average"}</div>
            </div>
          </div>

          {/* Loading/Error States */}
          {loading && (
            <div className="text-center p-8 text-fg-tertiary">
              <div className="animate-pulse">{t("loadingOpportunities") || "Loading trade opportunities..."}</div>
            </div>
          )}

          {error && (
            <div className="text-center rounded-[10px] bg-loss/10 p-4 text-xs text-loss">
              {error}
            </div>
          )}

          {/* Trade Opportunities */}
          {opportunities && !loading && (
            <>
              {/* Total Potential */}
              {opportunities.total_potential > 0 && (
                <div className="p-4 bg-profit/10 rounded-[10px]">
                  <div className="flex items-center justify-between">
                    <div>
                      <h3 className="text-sm font-semibold text-profit flex items-center gap-2">
                        💰 {t("dailyProfitPotential") || "Daily Profit Potential"}
                      </h3>
                      <p className="text-xs text-fg-tertiary mt-1">
                        {opportunities.ships?.[0]?.data_source === "killmail"
                          ? (t("basedOnKillmailData") || "Based on real killmail fitting data")
                          : (t("basedOnDestroyedShips") || "Based on destroyed ships and demand")}
                      </p>
                    </div>
                    <div className="text-2xl font-bold text-profit">
                      {formatISK(opportunities.total_potential)} ISK
                    </div>
                  </div>
                </div>
              )}

              {/* Ships Opportunities */}
              {opportunities.ships && opportunities.ships.length > 0 && (
                <div className="space-y-2">
                  <h3 className="text-sm font-semibold text-fg flex items-center gap-2">
                    🚀 {t("shipOpportunities") || "Ship Opportunities"}
                    <span className="text-xs text-fg-tertiary font-normal">({opportunities.ships.length})</span>
                  </h3>
                  <div className="space-y-2">
                    {opportunities.ships.slice(0, 5).map((opp, i) => (
                      <OpportunityCard key={i} opportunity={opp} formatPrice={formatPrice} t={t} />
                    ))}
                  </div>
                </div>
              )}

              {/* Modules Opportunities */}
              {opportunities.modules && opportunities.modules.length > 0 && (
                <div className="space-y-2">
                  <h3 className="text-sm font-semibold text-fg flex items-center gap-2">
                    🔧 {t("moduleOpportunities") || "Module Opportunities"}
                    <span className="text-xs text-fg-tertiary font-normal">({opportunities.modules.length})</span>
                  </h3>
                  <div className="space-y-2">
                    {opportunities.modules.slice(0, 5).map((opp, i) => (
                      <OpportunityCard key={i} opportunity={opp} formatPrice={formatPrice} t={t} />
                    ))}
                  </div>
                </div>
              )}

              {/* Ammo Opportunities */}
              {opportunities.ammo && opportunities.ammo.length > 0 && (
                <div className="space-y-2">
                  <h3 className="text-sm font-semibold text-fg flex items-center gap-2">
                    <Package size={14} className="inline -mt-0.5 mr-1" aria-hidden="true" />{t("ammoOpportunities") || "Ammo & Consumables"}
                    <span className="text-xs text-fg-tertiary font-normal">({opportunities.ammo.length})</span>
                  </h3>
                  <div className="space-y-2">
                    {opportunities.ammo.slice(0, 5).map((opp, i) => (
                      <OpportunityCard key={i} opportunity={opp} formatPrice={formatPrice} t={t} />
                    ))}
                  </div>
                </div>
              )}

              {/* No opportunities found */}
              {(!opportunities.ships || opportunities.ships.length === 0) &&
               (!opportunities.modules || opportunities.modules.length === 0) &&
               (!opportunities.ammo || opportunities.ammo.length === 0) && (
                <div className="text-center p-4 bg-surface-2/30 rounded-md text-fg-tertiary text-sm">
                  {t("noOpportunities") || "No significant trade opportunities found. Prices may be similar to Jita."}
                </div>
              )}
            </>
          )}

        </div>

        {/* Footer - fixed at bottom with stats and actions */}
        <div className="shrink-0 bg-surface-1 border-t border-eve-border">
          {/* Top Destroyed Ships + Total ISK in one row */}
          <div className="p-3 border-b border-eve-border/40 flex items-center justify-between gap-4">
            {/* Top Ships */}
            {region.top_ships && region.top_ships.length > 0 && (
              <div className="flex items-center gap-2 flex-1 min-w-0">
                <Skull size={12} className="shrink-0 text-fg-tertiary" aria-hidden="true" />
                <div className="flex flex-wrap gap-1">
                  {region.top_ships.slice(0, 5).map((ship, i) => (
                    <span key={i} className="px-1.5 py-0.5 bg-surface-2 rounded-md text-[11px] text-fg">
                      {ship}
                    </span>
                  ))}
                </div>
              </div>
            )}
            {/* Total ISK */}
            <div className="text-right shrink-0">
              <div className="text-[11px] text-fg-tertiary">{t("totalIskDestroyed") || "ISK Destroyed"}</div>
              <div className="text-sm font-bold text-eve-accent">{formatISK(region.isk_destroyed)}</div>
            </div>
          </div>
          
          {/* Action buttons */}
          <div className="p-3 flex flex-wrap gap-2">
            <button
              onClick={onOpenArbitrage}
              className="flex-1 h-8 px-4 bg-eve-accent text-eve-on-accent font-semibold rounded-md hover:opacity-90 transition-opacity text-xs"
            >
              🔍 {t("findArbitrageOpportunities") || "Find Arbitrage in Region"}
            </button>
            <a
              href={`https://zkillboard.com/region/${region.region_id}/`}
              target="_blank"
              rel="noopener noreferrer"
              className="h-8 px-4 bg-surface-2 text-fg-secondary rounded-md hover:text-fg transition-colors text-xs"
            >
              📊 Zkillboard
            </a>
            <a
              href={`https://evemaps.dotlan.net/map/${region.region_name.replace(/ /g, "_")}`}
              target="_blank"
              rel="noopener noreferrer"
              className="h-8 px-4 bg-surface-2 text-fg-secondary rounded-md hover:text-fg transition-colors text-xs"
            >
              🗺️ Dotlan
            </a>
          </div>
        </div>
      </div>
    </div>
  );
}

// Individual opportunity card component
interface OpportunityCardProps {
  opportunity: TradeOpportunity;
  formatPrice: (value: number) => string;
  t: (key: TranslationKey) => string;
}

function OpportunityCard({ opportunity, formatPrice, t }: OpportunityCardProps) {
  const noSupply = opportunity.region_price <= 0;
  const profitColor = opportunity.profit_percent >= 50 ? "text-profit" : 
                      opportunity.profit_percent >= 20 ? "text-warn" : "text-eve-accent";
  
  // Рекомендуемая цена если нет предложения (Jita + 30%)
  const suggestedPrice = noSupply ? opportunity.jita_price * 1.3 : opportunity.region_price;
  
  return (
    <div className={`group p-3 rounded-md transition-colors ${
      noSupply ? "bg-profit/10" : "bg-surface-2/50 hover:bg-surface-2"
    }`}>
      <div className="flex items-start justify-between gap-4">
        <div className="flex-1 min-w-0">
          <div className="flex items-center gap-2">
            <span className="font-medium text-fg truncate" title={opportunity.type_name}>
              {opportunity.type_name || `Type #${opportunity.type_id}`}
            </span>
            <OpenMarketButton
              typeId={opportunity.type_id}
              reveal="hover"
              label={t("openMarketHint")}
            />
            {opportunity.type_name && (
              <CopyButton text={opportunity.type_name} label={t("copyItem")} reveal="hover" />
            )}
            {opportunity.data_source === "killmail" && (
              <span className="px-1.5 py-0.5 bg-sky-500/15 text-sky-300 text-[11px] rounded-md font-medium shrink-0">
                LIVE
              </span>
            )}
            {noSupply && (
              <span className="px-1.5 py-0.5 bg-profit/15 text-profit text-[11px] rounded-md font-medium shrink-0">
                {t("noCompetition") || "NO COMPETITION"}
              </span>
            )}
          </div>
          <div className="flex items-center gap-3 mt-1 text-xs">
            <span className="text-fg-tertiary">
              Jita: <span className="text-fg">{formatPrice(opportunity.jita_price)}</span>
            </span>
            <span className="text-fg-tertiary">→</span>
            {noSupply ? (
              <span className="text-profit">
                {t("sellFor") || "Sell for"}: <span className="font-medium">{formatPrice(suggestedPrice)}+</span>
              </span>
            ) : (
              <span className="text-fg-tertiary">
                {t("region") || "Region"}: <span className="text-fg">{formatPrice(opportunity.region_price)}</span>
              </span>
            )}
          </div>
        </div>
        <div className="text-right shrink-0">
          <div className={`font-bold ${profitColor}`}>
            +{opportunity.profit_percent.toFixed(0)}%
          </div>
          <div className="text-xs text-fg-tertiary">
            +{formatPrice(opportunity.profit_per_unit)}/unit
          </div>
        </div>
      </div>
      <div className="flex items-center justify-between mt-2 pt-2 border-t border-eve-border/40 text-xs">
        <span className="text-fg-tertiary">
          {t("demand") || "Demand"}: <span className="text-fg">{opportunity.kills_per_day}/day</span>
        </span>
        <span className="text-profit font-medium">
          ≈ {formatPrice(opportunity.daily_profit)} ISK/day
        </span>
      </div>
    </div>
  );
}
