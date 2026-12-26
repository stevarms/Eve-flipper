import { type TranslationKey } from "../../lib/i18n";
import type { CharacterInfo, CharacterOrder, CharacterRoles, SecurityVaultStatus } from "../../lib/types";
import { netWorthTotal, useNetWorth } from "../../lib/useNetWorth";
import { StatCard } from "./shared";
import { LoadingBlock } from "@/components/ui/LoadingBlock";

function vaultChip(vault?: SecurityVaultStatus) {
  const base = "inline-flex items-center gap-1.5 shrink-0 rounded px-2 py-0.5 text-[11px] font-medium";
  if (!vault?.configured) {
    return {
      label: "No vault",
      title: "Local vault is not configured",
      className: `${base} bg-surface-2 text-fg-tertiary`,
      dotClassName: "bg-fg-tertiary",
    };
  }
  if (vault.mode === "private") {
    const locked = Boolean(vault.locked);
    return {
      label: locked ? "Private locked" : "Private vault",
      title: locked ? "Private vault is locked" : "Private passphrase vault is active",
      className: `${base} ${locked ? "bg-warn/15 text-warn" : "bg-profit/15 text-profit"}`,
      dotClassName: locked ? "bg-warn" : "bg-profit",
    };
  }
  if (vault.mode === "standard") {
    return {
      label: "Standard vault",
      title: "Standard local machine vault is active",
      className: `${base} bg-eve-accent/15 text-eve-accent`,
      dotClassName: "bg-eve-accent",
    };
  }
  return {
    label: "Vault",
    title: vault.mode ? `Vault mode: ${vault.mode}` : "Local vault is configured",
    className: `${base} bg-surface-2 text-fg`,
    dotClassName: "bg-fg",
  };
}

interface OverviewTabProps {
  data: CharacterInfo;
  characterId?: number;
  isAllScope: boolean;
  securityVault?: SecurityVaultStatus;
  formatIsk: (v: number) => string;
  formatNumber: (v: number) => string;
  buyOrders: CharacterOrder[];
  sellOrders: CharacterOrder[];
  totalBuyValue: number;
  totalSellValue: number;
  totalBought: number;
  totalSold: number;
  corpRoles: CharacterRoles | null;
  corpRolesLoading: boolean;
  t: (key: TranslationKey, params?: Record<string, string | number>) => string;
}

export function OverviewTab({
  data,
  characterId,
  isAllScope,
  securityVault,
  formatIsk,
  formatNumber,
  buyOrders,
  sellOrders,
  totalBuyValue,
  totalSellValue,
  totalBought,
  totalSold,
  corpRoles,
  corpRolesLoading,
  t,
}: OverviewTabProps) {
  // The shared figure (assets included), so this agrees with Home.
  const netWorth = netWorthTotal(useNetWorth(), isAllScope ? undefined : characterId);
  const tradingProfit = totalSold - totalBought;
  const encryptionChip = vaultChip(securityVault);

  return (
    <div className="space-y-4">
      {/* Character Header */}
      <div className="flex items-center gap-4 p-4 bg-surface-1 rounded-[10px]">
        {characterId ? (
          <img
            src={`https://images.evetech.net/characters/${characterId}/portrait?size=128`}
            alt=""
            className="w-16 h-16 rounded-lg"
          />
        ) : (
          <div className="w-16 h-16 rounded-lg bg-surface-2 flex items-center justify-center text-xs text-eve-accent font-semibold">
            ALL
          </div>
        )}
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="min-w-0 truncate text-lg font-semibold text-fg">{isAllScope ? t("charAllCharacters") : data.character_name}</h2>
            <span className={encryptionChip.className} title={encryptionChip.title}>
              <span className={`h-1.5 w-1.5 rounded-full ${encryptionChip.dotClassName}`} />
              {encryptionChip.label}
            </span>
          </div>
          {data.skills && !isAllScope && (
            <div className="text-sm text-fg-tertiary tabular-nums">{formatNumber(data.skills.total_sp)} SP</div>
          )}
        </div>
      </div>

      {/* Financial Summary */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
        <StatCard label={t("charWallet")} value={`${formatIsk(data.wallet)} ISK`} color="text-profit" />
        <StatCard label={t("charEscrow")} value={`${formatIsk(totalBuyValue)} ISK`} color="text-warn" />
        <StatCard label={t("charSellOrdersValue")} value={`${formatIsk(totalSellValue)} ISK`} color="text-eve-accent" />
        <StatCard label={t("charNetWorth")} value={netWorth == null ? "—" : `${formatIsk(netWorth)} ISK`} subvalue={t(isAllScope ? "netWorthAllNote" : "netWorthCharacterNote")} color="text-profit" large />
      </div>

      {/* Orders Summary */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
        <StatCard label={t("charBuyOrders")} value={String(buyOrders.length)} subvalue={`${formatIsk(totalBuyValue)} ISK`} />
        <StatCard label={t("charSellOrders")} value={String(sellOrders.length)} subvalue={`${formatIsk(totalSellValue)} ISK`} />
        <StatCard label={t("charTotalOrders")} value={String(data.orders.length)} subvalue={`${formatIsk(totalBuyValue + totalSellValue)} ISK`} />
        <StatCard
          label={t("charTradingProfit")}
          value={`${tradingProfit >= 0 ? "+" : ""}${formatIsk(tradingProfit)} ISK`}
          color={tradingProfit >= 0 ? "text-profit" : "text-loss"}
        />
      </div>

      {/* Recent Activity */}
      <div className="grid grid-cols-2 gap-3">
        <StatCard label={t("charRecentBuys")} value={`${formatIsk(totalBought)} ISK`} subvalue={`${data.transactions?.filter((t) => t.is_buy).length ?? 0} ${t("charTxns")}`} />
        <StatCard label={t("charRecentSales")} value={`${formatIsk(totalSold)} ISK`} subvalue={`${data.transactions?.filter((t) => !t.is_buy).length ?? 0} ${t("charTxns")}`} />
      </div>

      {/* Corp Dashboard Section */}
      {!isAllScope && (
        <div className="bg-surface-1 rounded-[10px] p-4">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-3">
              <svg className="w-5 h-5 text-eve-accent" fill="none" viewBox="0 0 24 24" stroke="currentColor" strokeWidth={2}>
                <path strokeLinecap="round" strokeLinejoin="round" d="M19 21V5a2 2 0 00-2-2H7a2 2 0 00-2 2v16m14 0h2m-2 0h-5m-9 0H3m2 0h5M9 7h1m-1 4h1m4-4h1m-1 4h1m-5 10v-5a1 1 0 011-1h2a1 1 0 011 1v5m-4 0h4" />
              </svg>
              <div>
                <div className="text-sm font-medium text-fg">{t("corpDashboard")}</div>
                {corpRolesLoading ? (
                  <LoadingBlock
                    label={t("corpRolesChecking")}
                    size="sm"
                    className="justify-start py-0"
                  />
                ) : corpRoles?.is_director ? (
                  <div className="flex items-center gap-1.5 text-xs">
                    <span className="inline-block w-1.5 h-1.5 rounded-full bg-profit" />
                    <span className="text-profit font-medium">{t("corpDirector")}</span>
                  </div>
                ) : (
                  <div className="flex items-center gap-1.5 text-xs">
                    <span className="inline-block w-1.5 h-1.5 rounded-full bg-fg-tertiary" />
                    <span className="text-fg-tertiary">{t("corpNotDirector")}</span>
                  </div>
                )}
              </div>
            </div>
            <div className="flex gap-2">
              {/* Demo button — dev mode only */}
              {import.meta.env.DEV && (
                <button
                  onClick={() => window.open("/corp/?mode=demo", "_blank", "noopener,noreferrer")}
                  className="h-7 px-3 text-xs font-medium rounded-md text-fg-secondary hover:bg-surface-2 hover:text-fg transition-colors"
                >
                  {t("corpDashboardDemo")}
                </button>
              )}
              {/* Live button — only for directors */}
              {!corpRolesLoading && corpRoles?.is_director && (
                <button
                  onClick={() => window.open("/corp/?mode=live", "_blank", "noopener,noreferrer")}
                  className="h-7 px-3 text-xs font-semibold rounded-md bg-eve-accent text-eve-on-accent hover:opacity-90 transition-colors"
                >
                  {t("corpDashboardLive")}
                </button>
              )}
            </div>
          </div>
          {!corpRolesLoading && !corpRoles?.is_director && (
            <div className="mt-2 text-[11px] text-fg-tertiary">{t("corpDemoOnly")}</div>
          )}
        </div>
      )}
    </div>
  );
}
