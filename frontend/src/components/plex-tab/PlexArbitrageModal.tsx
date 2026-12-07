import { useEffect } from "react";
import { formatISK } from "../../lib/format";
import { useI18n } from "../../lib/i18n";
import type { ArbitragePath } from "../../lib/types";
function getFlowSteps(arb: ArbitragePath): { label: string; sub: string; color: string }[] {
  const costStr = formatISK(arb.cost_isk);
  const revStr = formatISK(arb.revenue_isk);

  if (arb.type === "nes_sell" && arb.name.includes("Extractor")) {
    return [
      { label: "Buy PLEX", sub: `${arb.plex_cost} PLEX × market`, color: "border-eve-accent/40 bg-eve-accent/5" },
      { label: "NES Store", sub: `Spend ${arb.plex_cost} PLEX`, color: "border-warn/40 bg-warn/5" },
      { label: "Skill Extractor", sub: "Receive 1 item", color: "border-blue-500/40 bg-blue-500/5" },
      { label: "Sell on Market", sub: `${revStr} ISK`, color: "border-profit/40 bg-profit/5" },
    ];
  }
  if (arb.type === "nes_process") {
    return [
      { label: "Buy PLEX", sub: `${arb.plex_cost} PLEX × market`, color: "border-eve-accent/40 bg-eve-accent/5" },
      { label: "NES Store", sub: `Spend ${arb.plex_cost} PLEX`, color: "border-warn/40 bg-warn/5" },
      { label: "Skill Extractor", sub: "Receive 1 item", color: "border-blue-500/40 bg-blue-500/5" },
      { label: "Extract SP", sub: "500,000 SP from char", color: "border-purple-500/40 bg-purple-500/5" },
      { label: "Large Skill Injector", sub: "Created from SP", color: "border-cyan-500/40 bg-cyan-500/5" },
      { label: "Sell on Market", sub: `${revStr} ISK`, color: "border-profit/40 bg-profit/5" },
    ];
  }
  if (arb.type === "market_process") {
    return [
      { label: "Buy Extractor", sub: `${formatISK(arb.cost_isk)} ISK`, color: "border-eve-accent/40 bg-eve-accent/5" },
      { label: "Extract SP", sub: "500,000 SP from char", color: "border-purple-500/40 bg-purple-500/5" },
      { label: "Large Skill Injector", sub: "Created from SP", color: "border-cyan-500/40 bg-cyan-500/5" },
      { label: "Sell on Market", sub: `${revStr} ISK`, color: "border-profit/40 bg-profit/5" },
    ];
  }
  if (arb.type === "spread") {
    // Extract item name from arb name (e.g. "PLEX Spread ..." → "PLEX")
    const itemName = arb.name.split(" ")[0];
    return [
      { label: `Buy Order`, sub: `${costStr} ISK`, color: "border-profit/40 bg-profit/5" },
      { label: itemName, sub: "Wait for fill", color: "border-blue-500/40 bg-blue-500/5" },
      { label: `Sell Order`, sub: `${formatISK(arb.revenue_gross)} ISK`, color: "border-loss/40 bg-loss/5" },
      { label: "Profit", sub: `${formatISK(arb.profit_isk)} ISK`, color: arb.viable ? "border-profit/40 bg-profit/5" : "border-loss/40 bg-loss/5" },
    ];
  }
  // Fallback
  return [
    { label: "Cost", sub: costStr, color: "border-loss/40 bg-loss/5" },
    { label: "Revenue", sub: revStr, color: "border-profit/40 bg-profit/5" },
  ];
}

export function ArbitrageModal({ arb, onClose }: { arb: ArbitragePath; onClose: () => void }) {
  const { t } = useI18n();
  const steps = getFlowSteps(arb);

  // Close on Escape key
  useEffect(() => {
    const handler = (e: KeyboardEvent) => { if (e.key === "Escape") onClose(); };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, [onClose]);

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4" onClick={onClose}>
      {/* Backdrop */}
      <div className="absolute inset-0 bg-black/70 backdrop-blur-sm" />

      {/* Modal */}
      <div
        className="relative bg-surface-1 border border-eve-border rounded-[10px] shadow-2xl w-full max-w-2xl max-h-[95vh] sm:max-h-[90vh] mx-2 sm:mx-0 overflow-y-auto"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center justify-between p-4 border-b border-eve-border">
          <div className="flex items-center gap-2">
            <span className={`w-2.5 h-2.5 rounded-full ${arb.viable ? "bg-profit" : "bg-loss"}`} />
            <h2 className="text-sm font-semibold text-fg">{arb.name}</h2>
          </div>
          <button onClick={onClose} className="text-fg-tertiary hover:text-fg transition-colors text-lg leading-none px-1">&times;</button>
        </div>

        {/* Flow diagram */}
        <div className="p-4">
          <h3 className="text-[11px] text-fg-tertiary font-medium mb-3">{t("plexArbFlow")}</h3>
          <div className="flex items-stretch gap-0 overflow-x-auto pb-2">
            {steps.map((step, i) => (
              <div key={i} className="flex items-center shrink-0">
                {/* Step box */}
                <div className={`border rounded-md px-2 py-2 sm:px-3 sm:py-2.5 min-w-[80px] sm:min-w-[110px] text-center ${step.color}`}>
                  <div className="text-xs font-semibold text-fg whitespace-nowrap">{step.label}</div>
                  <div className="text-[11px] text-fg-tertiary mt-0.5 whitespace-nowrap">{step.sub}</div>
                </div>
                {/* Arrow */}
                {i < steps.length - 1 && (
                  <div className="flex items-center px-1 text-fg-tertiary shrink-0">
                    <svg width="20" height="12" viewBox="0 0 20 12" fill="none" className="text-fg-tertiary">
                      <path d="M0 6H16M16 6L11 1M16 6L11 11" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
                    </svg>
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>

        {/* Financial breakdown */}
        <div className="px-4 pb-4">
          <h3 className="text-[11px] text-fg-tertiary font-medium mb-3">{t("plexArbBreakdown")}</h3>
          <div className="grid grid-cols-2 gap-3">
            {/* Cost side */}
            <div className="border border-loss/20 bg-loss/5 rounded-md p-3">
              <div className="text-[10px] text-loss font-medium mb-2">{t("plexCost")}</div>
              <div className="space-y-1.5 text-xs">
                {arb.type === "spread" ? (
                  <>
                    <div className="flex justify-between">
                      <span className="text-fg-tertiary">{t("plexArbBuyOrderBroker")}</span>
                      <span className="tabular-nums text-fg">{formatISK(arb.cost_isk)}</span>
                    </div>
                  </>
                ) : (
                  <>
                    <div className="flex justify-between">
                      <span className="text-fg-tertiary">{t("plexArbPlexNeeded")}</span>
                      <span className="tabular-nums text-fg">{arb.plex_cost}</span>
                    </div>
                    <div className="flex justify-between">
                      <span className="text-fg-tertiary">{arb.type === "market_process" ? t("mmMarketBuyCost") : t("plexArbPlexCostMarket")}</span>
                      <span className="tabular-nums text-fg">{formatISK(arb.cost_isk)}</span>
                    </div>
                  </>
                )}
                {(arb.type === "nes_process" || arb.type === "market_process") && (
                  <div className="flex justify-between">
                    <span className="text-fg-tertiary">{t("mmRequiresSP")}</span>
                    <span className="tabular-nums text-fg">&ge; 5.5M SP</span>
                  </div>
                )}
              </div>
            </div>

            {/* Revenue side */}
            <div className="border border-profit/20 bg-profit/5 rounded-md p-3">
              <div className="text-[10px] text-profit font-medium mb-2">{t("plexRevenue")}</div>
              <div className="space-y-1.5 text-xs">
                <div className="flex justify-between">
                  <span className="text-fg-tertiary">{t("plexArbSellPriceJita")}</span>
                  <span className="tabular-nums text-fg">{formatISK(arb.revenue_gross)}</span>
                </div>
                <div className="flex justify-between">
                  <span className="text-fg-tertiary">{t("mmAfterFees")}</span>
                  <span className="tabular-nums text-fg">{formatISK(arb.revenue_isk)}</span>
                </div>
              </div>
            </div>
          </div>

          {/* Result */}
          <div className={`mt-3 border rounded-md p-3 ${arb.viable ? "border-profit/30 bg-profit/5" : "border-loss/30 bg-loss/5"}`}>
            <div className="flex items-center justify-between">
              <div>
                <div className="text-[11px] text-fg-tertiary font-medium mb-1">{t("plexProfit")}</div>
                <div className={`text-xl tabular-nums font-bold ${arb.viable ? "text-profit" : "text-loss"}`}>
                  {arb.profit_isk >= 0 ? "+" : ""}{formatISK(arb.profit_isk)}
                </div>
                {arb.slippage_pct !== 0 && (
                  <div className="text-[10px] text-warn mt-0.5">
                    {t("plexAdjustedProfit")}: {arb.adjusted_profit_isk >= 0 ? "+" : ""}{formatISK(arb.adjusted_profit_isk)}
                    <span className="ml-1">({arb.slippage_pct.toFixed(2)}% {t("plexSlippage").toLowerCase()})</span>
                  </div>
                )}
              </div>
              <div className="text-right">
                <div className="text-[11px] text-fg-tertiary font-medium mb-1">ROI</div>
                <div className={`text-xl tabular-nums font-bold ${arb.viable ? "text-profit" : "text-loss"}`}>
                  {arb.roi >= 0 ? "+" : ""}{arb.roi.toFixed(1)}%
                </div>
                {arb.isk_per_hour > 0 && (
                  <div className="text-[11px] text-fg-tertiary mt-0.5">
                    {formatISK(arb.isk_per_hour)}/{t("plexISKPerHour").split("/")[1] || "hr"}
                  </div>
                )}
              </div>
            </div>
          </div>

          {/* Tips */}
          <div className="mt-3 text-[11px] text-fg-tertiary leading-relaxed space-y-1">
            <div className="text-[11px] text-fg-tertiary font-medium mb-1">{t("plexArbTips")}</div>
            {arb.type === "nes_sell" && arb.name.includes("Extractor") && (
              <>
                <p>• {t("plexTipExtractor1")}</p>
                <p>• {t("plexTipExtractor2")}</p>
              </>
            )}
            {arb.type === "nes_process" && (
              <>
                <p>• {t("plexTipSPChain1")}</p>
                <p>• {t("plexTipSPChain2")}</p>
                <p>• {t("plexTipSPChain3")}</p>
              </>
            )}
            {arb.type === "market_process" && (
              <>
                <p>• {t("plexTipMarket1")}</p>
                <p>• {t("plexTipSPChain1")}</p>
                <p>• {t("plexTipSPChain3")}</p>
              </>
            )}
            {arb.type === "spread" && (
              <>
                <p>• {t("plexTipSpread1")}</p>
                <p>• {t("plexTipSpread2")}</p>
                <p>• {t("plexTipSpread3")}</p>
              </>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
