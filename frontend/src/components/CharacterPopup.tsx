import { useEffect, useState, useCallback } from "react";
import { Modal } from "./Modal";
import {
  cancelHostedPayment,
  getCharacterRoles,
  getHostedAccess,
  markHostedPaymentSent,
  requestHostedPayment,
  type CharacterScope,
} from "../lib/api";
import { useI18n } from "../lib/i18n";
import { trackClientTelemetry } from "../lib/telemetry";
import type { AuthCharacter, CharacterRoles, HostedAccessStatus, SecurityVaultStatus } from "../lib/types";
import { HostedAccessTab } from "./character-popup/HostedAccessTab";
import { OverviewTab } from "./character-popup/OverviewTab";
import { Segmented } from "./ui/stat";
import { ChevronDown, ChevronRight, RefreshCw, X } from "lucide-react";
import { AchievementLibraryPanel, useAchievements } from "./achievements";
import { useCharacterInfo } from "./character/CharacterScopeProvider";

/* The dialog is now about the *character*, not about trading.
 *
 * Orders, Transactions, Ledger, Industry Jobs, PI, P&L, Edge, Risk and
 * Optimizer were nine working tools with no entry point in the navigation;
 * they are workspace tabs now (see lib/cockpit.ts WORKSPACE_META and
 * components/character/CharacterTools.tsx). What is left here is what is
 * genuinely about the account: who you are logged in as, what the scope is,
 * the security vault, and achievements.
 *
 * Scope and the character payload come from the shared CharacterScopeProvider,
 * so switching character here switches it for every promoted tab too. */

interface CharacterPopupProps {
  open: boolean;
  onClose: () => void;
  characters: AuthCharacter[];
  onDeleteCharacter: (characterId: number) => Promise<void>;
  onAddCharacter: () => Promise<void>;
  onAuthRefresh: () => Promise<void>;
  securityVault?: SecurityVaultStatus;
}

type CharTab = "overview" | "achievements" | "access";
const SCOPE_COLLAPSE_KEY = "eve-character-scope-collapsed";

export function CharacterPopup({
  open,
  onClose,
  characters,
  onDeleteCharacter,
  onAddCharacter,
  onAuthRefresh,
  securityVault,
}: CharacterPopupProps) {
  const { t } = useI18n();
  const { pendingCount: achievementPendingCount, unlockedCount: achievementUnlockedCount } = useAchievements();
  const {
    scope: selectedScope,
    selectScope,
    scopeBusy: contextScopeBusy,
    scopeError,
    data,
    loading,
    error: dataError,
    refresh,
    formatIsk,
    formatNumber,
  } = useCharacterInfo();
  const [error, setError] = useState<string | null>(null);
  const [tab, setTab] = useState<CharTab>("overview");
  const [corpRoles, setCorpRoles] = useState<CharacterRoles | null>(null);
  const [corpRolesLoading, setCorpRolesLoading] = useState(false);
  const [hostedAccess, setHostedAccess] = useState<HostedAccessStatus | null>(null);
  const [hostedAccessLoading, setHostedAccessLoading] = useState(false);
  const [hostedAccessError, setHostedAccessError] = useState<string | null>(null);
  const [hostedAccessCheckedAt, setHostedAccessCheckedAt] = useState<Date | null>(null);
  const [scopeBusy, setScopeBusy] = useState(false);
  const [deletingCharacterId, setDeletingCharacterId] = useState<number | null>(null);
  const [scopeCollapsed, setScopeCollapsed] = useState(() => {
    try {
      return localStorage.getItem(SCOPE_COLLAPSE_KEY) === "1";
    } catch {
      return false;
    }
  });

  const selectedCharacter = selectedScope === "all"
    ? null
    : characters.find((c) => c.character_id === selectedScope);
  const modalTitle = selectedScope === "all"
    ? t("charAllCharacters")
    : selectedCharacter?.character_name ?? t("charOverview");
  const hostedBillingEnabled = hostedAccess?.hosted === true;

  const loadHostedAccess = useCallback(() => {
    setHostedAccessLoading(true);
    setHostedAccessError(null);
    getHostedAccess(selectedScope)
      .then(setHostedAccess)
      .catch((e) => setHostedAccessError(e.message))
      .finally(() => {
        setHostedAccessCheckedAt(new Date());
        setHostedAccessLoading(false);
      });
  }, [selectedScope]);

  const handleHostedPaymentRequest = useCallback(async (planId: string) => {
    await requestHostedPayment(planId, selectedScope);
    loadHostedAccess();
  }, [loadHostedAccess, selectedScope]);

  const handleHostedPaymentCancel = useCallback(async () => {
    await cancelHostedPayment(selectedScope);
    loadHostedAccess();
  }, [loadHostedAccess, selectedScope]);

  const handleHostedPaymentMarkSent = useCallback(async (code: string) => {
    await markHostedPaymentSent(code, selectedScope);
    loadHostedAccess();
  }, [loadHostedAccess, selectedScope]);

  useEffect(() => {
    if (!open) return;
    loadHostedAccess();
    if (selectedScope === "all") {
      setCorpRoles(null);
      setCorpRolesLoading(false);
      return;
    }
    // Also check corp roles for selected character
    setCorpRolesLoading(true);
    getCharacterRoles(undefined, selectedScope)
      .then(setCorpRoles)
      .catch(() => setCorpRoles(null))
      .finally(() => setCorpRolesLoading(false));
  }, [open, loadHostedAccess, selectedScope]);

  useEffect(() => {
    if (!open || tab !== "access" || !hostedAccess || hostedBillingEnabled) return;
    setTab("overview");
  }, [open, tab, hostedAccess, hostedBillingEnabled]);

  // Billing telemetry used to hang off the tab-strip click handler; the tab can
  // also be reached from the plan pill, so it hangs off the tab itself now.
  useEffect(() => {
    if (!open || tab !== "access" || !hostedBillingEnabled) return;
    trackClientTelemetry({
      event_type: "billing_panel_opened",
      module: "hosted",
      character_id: typeof selectedScope === "number" ? selectedScope : undefined,
      properties: {
        plan: hostedAccess?.plan.id,
        subscription_status: hostedAccess?.status,
        scope: selectedScope,
      },
    });
    // Fires once per visit to the tab, not on every hostedAccess poll.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, tab, hostedBillingEnabled, selectedScope]);

  useEffect(() => {
    if (!open || tab !== "access" || !hostedBillingEnabled || !hostedAccess?.payment) return;
    const timer = window.setInterval(() => {
      loadHostedAccess();
    }, 60_000);
    return () => window.clearInterval(timer);
  }, [open, tab, hostedBillingEnabled, hostedAccess?.payment, loadHostedAccess]);

  // Scope switching is the provider's job now, so the rail's scope pill and
  // this dialog cannot disagree about who is selected.
  const handleSelectScope = useCallback(
    (scope: CharacterScope) => selectScope(scope),
    [selectScope],
  );

  const handleDeleteScope = useCallback(async (characterId: number) => {
    setDeletingCharacterId(characterId);
    setError(null);
    try {
      await onDeleteCharacter(characterId);
      await onAuthRefresh();
      if (selectedScope === characterId) {
        await selectScope("all");
      }
    } catch (e: any) {
      setError(e?.message || "Failed to remove character");
    } finally {
      setDeletingCharacterId(null);
    }
  }, [onDeleteCharacter, onAuthRefresh, selectedScope, selectScope]);

  const handleAdd = useCallback(async () => {
    setScopeBusy(true);
    try {
      await onAddCharacter();
    } finally {
      setScopeBusy(false);
    }
  }, [onAddCharacter]);

  const toggleScopeCollapsed = useCallback(() => {
    setScopeCollapsed((prev) => {
      const next = !prev;
      try {
        localStorage.setItem(SCOPE_COLLAPSE_KEY, next ? "1" : "0");
      } catch {
        // ignore
      }
      return next;
    });
  }, []);

  const shownError = error ?? scopeError ?? dataError;
  const busy = scopeBusy || contextScopeBusy;

  const buyOrders = data?.orders.filter((o) => o.is_buy_order) ?? [];
  const sellOrders = data?.orders.filter((o) => !o.is_buy_order) ?? [];
  const totalBuyValue = buyOrders.reduce((sum, o) => sum + o.price * o.volume_remain, 0);
  const totalSellValue = sellOrders.reduce((sum, o) => sum + o.price * o.volume_remain, 0);

  // Calculate profit from recent transactions
  const recentTxns = data?.transactions ?? [];
  const buyTxns = recentTxns.filter((t) => t.is_buy);
  const sellTxns = recentTxns.filter((t) => !t.is_buy);
  const totalBought = buyTxns.reduce((sum, t) => sum + t.unit_price * t.quantity, 0);
  const totalSold = sellTxns.reduce((sum, t) => sum + t.unit_price * t.quantity, 0);

  return (
    <Modal open={open} onClose={onClose} title={modalTitle} width="max-w-6xl" allowFullscreen>
      <div className="flex h-[calc(100dvh-5.25rem)] min-h-0 flex-col sm:h-[calc(100dvh-6rem)]">
        {/* Character selector */}
        <div className="shrink-0 border-b border-eve-border/40 px-4 py-3 space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <button
                type="button"
                onClick={toggleScopeCollapsed}
                className="inline-flex items-center gap-1 text-xs text-fg-secondary hover:text-fg transition-colors"
              >
                {scopeCollapsed ? <ChevronRight className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
                <span>{t("charSelectCharacter")}</span>
              </button>
              {scopeCollapsed && (
                <span className="text-xs text-fg-tertiary truncate">
                  {selectedScope === "all"
                    ? t("charAllCharacters")
                    : selectedCharacter?.character_name ?? t("charOverview")}
                </span>
              )}
            </div>
            {hostedBillingEnabled && (
              <button
                type="button"
                onClick={() => setTab("access")}
                className={`hidden sm:inline-flex items-center gap-1.5 h-7 px-2.5 text-xs rounded-md transition-colors ${
                  tab === "access"
                    ? "bg-eve-accent/15 text-eve-accent"
                    : "text-fg-secondary hover:bg-surface-2 hover:text-fg"
                }`}
              >
                <span>{hostedAccess?.plan.name ?? "Access"}</span>
                <span className="text-[11px] opacity-75">{hostedAccess?.status ?? "sync"}</span>
              </button>
            )}
            <button
              onClick={() => { void handleAdd(); }}
              disabled={busy}
              className="h-7 px-2.5 text-xs rounded-md text-fg-secondary hover:bg-surface-2 hover:text-fg transition-colors disabled:opacity-50"
            >
              {t("charAddCharacter")}
            </button>
          </div>
          {!scopeCollapsed && (
            <div className="flex flex-wrap gap-1.5">
            <button
              onClick={() => { void handleSelectScope("all"); }}
              className={`inline-flex h-8 items-center gap-1.5 px-2.5 rounded-md text-xs transition-colors ${
                selectedScope === "all"
                  ? "bg-eve-accent/15 text-eve-accent"
                  : "bg-surface-1 text-fg-secondary hover:bg-surface-2 hover:text-fg"
              }`}
            >
                            {t("charAllCharacters")}
            </button>
            {characters.map((character) => (
              <div
                key={character.character_id}
                className={`inline-flex h-8 items-center rounded-md overflow-hidden transition-colors ${
                  selectedScope === character.character_id
                    ? "bg-eve-accent/15"
                    : "bg-surface-1"
                }`}
              >
                <button
                  onClick={() => { void handleSelectScope(character.character_id); }}
                  className={`inline-flex h-full items-center gap-1.5 pl-1.5 pr-2 text-xs transition-colors max-w-[260px] ${
                    selectedScope === character.character_id
                      ? "text-eve-accent"
                      : "text-fg-secondary hover:text-fg"
                  }`}
                >
                  <img
                    src={`https://images.evetech.net/characters/${character.character_id}/portrait?size=32`}
                    alt=""
                    className="w-5 h-5 rounded"
                  />
                  <span className="truncate">{character.character_name}</span>
                  {character.active && (
                    <span className="inline-flex items-center gap-1 text-[11px] text-fg-tertiary">
                      <span className="w-1.5 h-1.5 rounded-full bg-profit" />
                      {t("charActive")}
                    </span>
                  )}
                </button>
                <button
                  onClick={(event) => {
                    event.stopPropagation();
                    void handleDeleteScope(character.character_id);
                  }}
                  disabled={deletingCharacterId === character.character_id}
                  className="h-full px-1.5 text-fg-tertiary hover:text-loss hover:bg-loss/10 transition-colors disabled:opacity-50"
                  title={t("charRemoveCharacter")}
                  aria-label={t("charRemoveCharacter")}
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
            ))}
            </div>
          )}
        </div>

        {/* Tabs + Refresh */}
        <div className="flex shrink-0 items-center gap-2 border-b border-eve-border/40 px-4 py-2">
          <div className="flex flex-1 overflow-x-auto scrollbar-thin">
            <Segmented<CharTab>
              value={tab}
              onChange={setTab}
              ariaLabel={t("charOverview")}
              options={[
                { value: "overview", label: t("charOverview") },
                {
                  value: "achievements",
                  label:
                    achievementPendingCount > 0
                      ? `${t("achievementsTitle")} (${achievementPendingCount} ${t("achievementNewLabel").toLowerCase()})`
                      : `${t("achievementsTitle")} (${achievementUnlockedCount})`,
                },
                ...(hostedBillingEnabled ? [{ value: "access" as CharTab, label: "Access" }] : []),
              ]}
            />
          </div>
          <button
            onClick={refresh}
            disabled={loading || busy}
            className="rounded-md p-1.5 text-fg-tertiary transition-colors hover:bg-surface-2 hover:text-fg disabled:opacity-50"
            title={t("charRefresh")}
            aria-label={t("charRefresh")}
          >
            <RefreshCw className={`h-4 w-4 ${loading ? "animate-spin" : ""}`} />
          </button>
        </div>

        {/* Content */}
        <div className="flex-1 overflow-auto p-4">
          {loading && !data && tab === "overview" && (
            <div className="flex items-center justify-center h-full text-fg-tertiary">{t("loading")}...</div>
          )}
          {shownError && !data && tab === "overview" && (
            <div className="flex items-center justify-center h-full text-loss">{shownError}</div>
          )}
          {tab === "achievements" && <AchievementLibraryPanel />}
          {hostedBillingEnabled && tab === "access" && (
            <HostedAccessTab
              access={hostedAccess}
              loading={hostedAccessLoading}
              error={hostedAccessError}
              lastCheckedAt={hostedAccessCheckedAt}
              onReload={loadHostedAccess}
              onRequestPayment={handleHostedPaymentRequest}
              onMarkPaymentSent={handleHostedPaymentMarkSent}
              onCancelPayment={handleHostedPaymentCancel}
              formatIsk={formatIsk}
            />
          )}
          {tab === "overview" && data && (
            <OverviewTab
              data={data}
              characterId={selectedScope === "all" ? undefined : selectedScope}
              isAllScope={selectedScope === "all"}
              securityVault={securityVault}
              formatIsk={formatIsk}
              formatNumber={formatNumber}
              buyOrders={buyOrders}
              sellOrders={sellOrders}
              totalBuyValue={totalBuyValue}
              totalSellValue={totalSellValue}
              totalBought={totalBought}
              totalSold={totalSold}
              corpRoles={corpRoles}
              corpRolesLoading={corpRolesLoading}
              t={t}
            />
          )}
        </div>
      </div>
    </Modal>
  );
}
