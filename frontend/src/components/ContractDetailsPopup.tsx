import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, Check, ExternalLink } from "lucide-react";
import { CopyButton } from "@/components/ui/CopyButton";
import { OpenMarketButton } from "@/components/ui/OpenMarketButton";
import { TypeIcon } from "@/components/ui/TypeIcon";
import { Modal } from "./Modal";
import { getContractDetails, openContractInGame } from "../lib/api";
import type { ContractDetails, ContractItem } from "../lib/types";
import { useI18n } from "../lib/i18n";
import { formatISK } from "../lib/format";
import { useGlobalToast } from "./Toast";
import { handleEveUIError } from "../lib/handleEveUIError";

interface ContractDetailsPopupProps {
  open: boolean;
  contractID: number;
  contractTitle: string;
  contractPrice: number;
  contractMarketValue?: number;
  contractProfit?: number;
  excludedRigValue?: number;
  excludedRigQty?: number;
  excludedRigRows?: number;
  excludeRigPriceIfShip?: boolean;
  pickupStationName?: string;
  pickupSystemName?: string;
  pickupRegionName?: string;
  liquidationSystemName?: string;
  liquidationRegionName?: string;
  liquidationJumps?: number;
  totalJumps?: number;
  isLoggedIn?: boolean;
  onClose: () => void;
}

function formatLocation(parts: Array<string | undefined>): string {
  const normalized = parts
    .map((part) => (part ?? "").trim())
    .filter((part) => part.length > 0);
  return normalized.length > 0 ? normalized.join(" • ") : "\u2014";
}

function isShipItem(item: ContractItem): boolean {
  return item.is_ship === true || item.category_id === 6;
}

function isRigItem(item: ContractItem): boolean {
  if (item.is_rig === true) return true;
  const groupName = (item.group_name ?? "").trim().toLowerCase();
  return item.category_id === 7 && groupName.startsWith("rig");
}

function formatSignedISK(value: number): string {
  if (value > 0) return `+${formatISK(value)}`;
  return formatISK(value);
}

export function ContractDetailsPopup({
  open,
  contractID,
  contractTitle,
  contractPrice,
  contractMarketValue,
  contractProfit,
  excludedRigValue = 0,
  excludedRigQty = 0,
  excludedRigRows = 0,
  excludeRigPriceIfShip = true,
  pickupStationName,
  pickupSystemName,
  pickupRegionName,
  liquidationSystemName,
  liquidationRegionName,
  liquidationJumps,
  totalJumps,
  isLoggedIn = false,
  onClose,
}: ContractDetailsPopupProps) {
  const { t } = useI18n();
  const { addToast } = useGlobalToast();
  const [details, setDetails] = useState<ContractDetails | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const pickupLocation = formatLocation([pickupStationName, pickupSystemName, pickupRegionName]);
  const liquidationLocation = formatLocation([liquidationSystemName, liquidationRegionName]);
  const hasLiquidationPoint = liquidationLocation !== "\u2014";

  useEffect(() => {
    if (!open) return;
    setLoading(true);
    setError(null);
    getContractDetails(contractID)
      .then((data) => {
        setDetails(data);
        setLoading(false);
      })
      .catch((err) => {
        setError(err.message || "Failed to load contract details");
        setLoading(false);
      });
  }, [contractID, open]);

  const displayedTitle = useMemo(() => {
    if (!details || !Array.isArray(details.items) || details.items.length === 0) {
      return contractTitle;
    }
    const includedNames = details.items
      .filter((item) => item.is_included && item.quantity > 0)
      .map((item) => item.type_name?.trim() || `Type ${item.type_id}`)
      .filter((name) => name.length > 0);
    if (includedNames.length === 0) {
      return contractTitle;
    }
    if (includedNames.length <= 3) {
      return includedNames.join(", ");
    }
    return `${includedNames.slice(0, 2).join(", ")} + ${includedNames.length - 2} more`;
  }, [contractTitle, details]);

  // Keep raw rows to preserve risk signals (damage/fitted-like markers/BP params).
  const includedItems = details?.items.filter((item) => item.is_included) || [];
  const requestedItems = details?.items.filter((item) => !item.is_included) || [];
  const hasShipInContract = includedItems.some(isShipItem);
  const rigItemsInContract = includedItems.filter(isRigItem);
  const rigItemsTotalQty = rigItemsInContract.reduce((sum, item) => sum + item.quantity, 0);
  const rigExclusionApplied =
    excludeRigPriceIfShip &&
    hasShipInContract &&
    (rigItemsInContract.length > 0 || excludedRigRows > 0 || excludedRigQty > 0);
  const excludedRigValueSafe = Math.max(0, excludedRigValue || 0);
  const rawModelValue = typeof contractMarketValue === "number" ? contractMarketValue + excludedRigValueSafe : null;
  const scanSpread = typeof contractMarketValue === "number" ? contractMarketValue - contractPrice : null;
  const handleOpenContract = async () => {
    try {
      await openContractInGame(contractID);
      addToast(t("actionSuccess"), "success", 2000);
    } catch (err: any) {
      const { messageKey, duration } = handleEveUIError(err);
      addToast(t(messageKey), "error", duration);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title={`${t("contractDetails")} #${contractID}`}>
      <div className="p-4 flex flex-col gap-4">
        {/* Contract info */}
        <div className="rounded-[10px] p-3 bg-surface-1">
          <div className="flex items-start justify-between gap-3">
            <div className="text-sm text-fg flex-1">
              <span className="text-fg-tertiary">{t("colTitle")}:</span> {displayedTitle}
            </div>
            {isLoggedIn && (
              <button
                onClick={handleOpenContract}
                className="h-7 px-2 rounded-md text-fg-secondary hover:bg-surface-2 hover:text-fg transition-colors text-xs whitespace-nowrap"
              >
                <ExternalLink aria-hidden="true" className="mr-1 inline h-3 w-3" />
                {t("openContract")}
              </button>
            )}
          </div>
          <div className="text-sm text-eve-accent tabular-nums mt-1">
            <span className="text-fg-tertiary">{t("iskPrice")}:</span> {formatISK(contractPrice)}
          </div>
          <div className="mt-3 grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
            <div>
              <div className="text-fg-tertiary">{t("contractPickupPoint")}</div>
              <div className="text-fg mt-1">{pickupLocation}</div>
            </div>
            <div>
              <div className="text-fg-tertiary">{t("contractLiquidationPoint")}</div>
              <div className={`mt-1 ${hasLiquidationPoint ? "text-profit" : "text-fg-tertiary"}`}>
                {liquidationLocation}
              </div>
            </div>
          </div>
          {hasLiquidationPoint && (
            <div className="mt-3 flex flex-wrap items-center gap-2 text-xs">
              <span className="px-2 py-0.5 rounded-md bg-surface-2 text-fg-secondary tabular-nums">
                {t("contractRouteLabel")}: {(pickupSystemName || pickupStationName || "\u2014")} {"\u2192"} {liquidationSystemName}
              </span>
              <span className="px-2 py-0.5 rounded-md bg-surface-2 text-fg-secondary tabular-nums">
                {t("contractLiqJumps")}: {typeof liquidationJumps === "number" ? liquidationJumps : "\u2014"}
              </span>
              <span className="px-2 py-0.5 rounded-md bg-surface-2 text-fg-secondary tabular-nums">
                {t("colContractJumps")}: {typeof totalJumps === "number" ? totalJumps : "\u2014"}
              </span>
            </div>
          )}
        </div>

        {/* Warning about damage and fitted items */}
        <div className="bg-warn/10 rounded-[10px] p-3">
          <div className="flex items-start gap-2">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-warn" aria-hidden />
            <div className="flex-1 text-xs text-warn">
              <div className="font-semibold mb-1">{t("contractDetailsWarningTitle")}</div>
              <div className="text-fg-secondary">
                • {t("contractDetailsWarningDamage")}
                <br />
                • {t("contractDetailsWarningFitted")}
              </div>
            </div>
          </div>
        </div>

        {loading && (
          <div className="flex items-center justify-center h-40">
            <div className="text-fg-tertiary">{t("loading")}...</div>
          </div>
        )}

        {error && (
          <div className="text-loss bg-loss/10 rounded-[10px] p-3 text-sm">
            {error}
          </div>
        )}

        {!loading && !error && details && (
          <>
            {excludeRigPriceIfShip && (
              <div className="bg-warn/10 rounded-[10px] p-3">
                <div className="text-xs font-semibold text-warn">
                  {t("contractRigCheckoutTitle")}
                </div>
                <div className="text-xs text-fg-secondary mt-1">
                  {rigExclusionApplied ? t("contractRigCheckoutAppliedHint") : t("contractRigCheckoutNoRigHint")}
                </div>
                <div className="mt-3 grid grid-cols-1 md:grid-cols-4 gap-3">
                  <div>
                    <div className="text-[11px] text-fg-tertiary">{t("iskPrice")}</div>
                    <div className="mt-1 text-sm tabular-nums text-fg">{formatISK(contractPrice)}</div>
                  </div>
                  <div>
                    <div className="text-[11px] text-fg-tertiary">
                      {t("contractRigCheckoutRawValueLabel")}
                    </div>
                    <div className="mt-1 text-sm tabular-nums text-fg-tertiary">
                      {rawModelValue != null && rawModelValue > 0 ? formatISK(rawModelValue) : "\u2014"}
                    </div>
                  </div>
                  <div>
                    <div className="text-[11px] text-fg-tertiary">
                      {t("contractRigCheckoutValueLabel")}
                    </div>
                    <div className="mt-1 text-sm tabular-nums text-profit">
                      {typeof contractMarketValue === "number" ? formatISK(contractMarketValue) : "\u2014"}
                    </div>
                  </div>
                  <div>
                    <div className="text-[11px] text-fg-tertiary">
                      {t("contractRigCheckoutSpreadLabel")}
                    </div>
                    <div className={`mt-1 text-sm tabular-nums ${scanSpread != null && scanSpread >= 0 ? "text-profit" : "text-loss"}`}>
                      {scanSpread != null ? formatSignedISK(scanSpread) : "\u2014"}
                    </div>
                  </div>
                </div>
                <div className="mt-2 text-[11px] text-fg-tertiary">
                  {t("contractRigDetectedRows")}: {Math.max(rigItemsInContract.length, excludedRigRows).toLocaleString()} ·{" "}
                  {t("contractRigDetectedQty")}: {Math.max(rigItemsTotalQty, excludedRigQty).toLocaleString()}
                  {excludedRigValueSafe > 0 && (
                    <> · {t("contractRigExcludedValueLabel")}: {formatISK(excludedRigValueSafe)}</>
                  )}
                  {typeof contractProfit === "number" && (
                    <> · {t("colContractProfit")}: {formatSignedISK(contractProfit)}</>
                  )}
                </div>
              </div>
            )}

            {/* Items included (seller provides) */}
            {includedItems.length > 0 && (
              <div className="rounded-[10px] bg-surface-1 overflow-hidden">
                <div className="flex items-center gap-1.5 px-3 py-2 border-b border-eve-border/40 text-xs font-semibold text-profit">
                  <Check className="h-3.5 w-3.5" aria-hidden /> {t("itemsIncluded")} ({includedItems.length})
                </div>
                <table className="w-full text-sm">
                  <thead className="border-b border-eve-border/40">
                    <tr>
                      <th className="text-left px-3 py-1.5 text-xs text-fg-tertiary">{t("colItem")}</th>
                      <th className="text-right px-3 py-1.5 text-xs text-fg-tertiary">{t("execPlanQuantity")}</th>
                      <th className="text-left px-3 py-1.5 text-xs text-fg-tertiary">{t("colType")}</th>
                    </tr>
                  </thead>
                  <tbody className="text-fg">
                    {includedItems.map((item, idx) => (
                      <ItemRow
                        key={`${item.record_id}-${item.item_id}-${idx}`}
                        item={item}
                        highlightRig={rigExclusionApplied && isRigItem(item)}
                      />
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {/* Items requested (buyer must provide) */}
            {requestedItems.length > 0 && (
              <div className="rounded-[10px] bg-surface-1 overflow-hidden">
                <div className="flex items-center gap-1.5 px-3 py-2 border-b border-eve-border/40 text-xs font-semibold text-warn">
                  <AlertTriangle className="h-3.5 w-3.5" aria-hidden /> {t("itemsRequested")} ({requestedItems.length})
                </div>
                <table className="w-full text-sm">
                  <thead className="border-b border-eve-border/40">
                    <tr>
                      <th className="text-left px-3 py-1.5 text-xs text-fg-tertiary">{t("colItem")}</th>
                      <th className="text-right px-3 py-1.5 text-xs text-fg-tertiary">{t("execPlanQuantity")}</th>
                      <th className="text-left px-3 py-1.5 text-xs text-fg-tertiary">{t("colType")}</th>
                    </tr>
                  </thead>
                  <tbody className="text-fg">
                    {requestedItems.map((item, idx) => (
                      <ItemRow key={`${item.record_id}-${item.item_id}-${idx}`} item={item} />
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </>
        )}
      </div>
    </Modal>
  );
}

function ItemRow({ item, highlightRig = false }: { item: ContractItem; highlightRig?: boolean }) {
  const { t } = useI18n();

  let typeLabel = t("colItem");
  if (item.is_blueprint_copy) {
    typeLabel = `${t("blueprintCopy")} (${item.runs || 0} ${t("runs")})`;
  } else if (item.material_efficiency !== undefined || item.time_efficiency !== undefined) {
    typeLabel = `${t("blueprint")} (ME: ${item.material_efficiency || 0}, TE: ${item.time_efficiency || 0})`;
  } else if (item.flag !== undefined && item.flag >= 46 && item.flag <= 53) {
    typeLabel = `Fitted (Rig Slot ${item.flag - 46})`;
  } else if (item.singleton) {
    typeLabel = "Likely fitted/singleton";
  }

  const damagePercent = item.damage ? Math.round(item.damage * 100) : 0;

  return (
    <tr className={`group border-b border-eve-border/40 last:border-b-0 hover:bg-surface-2/70 ${highlightRig ? "bg-warn/10" : ""}`}>
      <td className="px-3 py-1.5">
        <div className="flex items-center gap-2">
          <TypeIcon typeId={item.type_id} size={32} />
          <div className="flex-1">
            <div className="text-fg flex items-center gap-2">
              <span>{item.type_name || `Type ${item.type_id}`}</span>
              {/* A contract lists items you cannot buy from it — checking the
                  market price of each is the whole point of opening this. */}
              <OpenMarketButton
                typeId={item.type_id}
                reveal="hover"
                label={t("openMarketHint")}
              />
              {item.type_name && (
                <CopyButton text={item.type_name} label={t("copyItem")} reveal="hover" />
              )}
              {highlightRig && (
                <span className="px-1.5 py-0.5 rounded bg-warn/15 text-[10px] font-medium text-warn">
                  {t("contractRigExcludedTag")}
                </span>
              )}
              {item.is_contraband && (
                <span
                  title="Contraband item: hauling through empire space can trigger faction/security penalties."
                  className="px-1.5 py-0.5 rounded bg-loss/15 text-[10px] font-medium text-loss"
                >
                  Contraband
                </span>
              )}
            </div>
            <div className="text-[11px] text-fg-tertiary/80 tabular-nums">type_id: {item.type_id}</div>
            {damagePercent > 0 && (
              <div className="flex items-center gap-1 text-xs text-loss"><AlertTriangle className="h-3 w-3" aria-hidden /> Damaged {damagePercent}%</div>
            )}
          </div>
        </div>
      </td>
      <td className="px-3 py-1.5 text-right tabular-nums text-eve-accent">
        {item.quantity.toLocaleString()}
      </td>
      <td className="px-3 py-1.5 text-xs text-fg-tertiary">{typeLabel}</td>
    </tr>
  );
}
