import { type TranslationKey } from "../../lib/i18n";
import type { CharacterInfo } from "../../lib/types";
import { StatCard } from "./shared";
interface RiskTabProps {
  characterId?: number;
  isAllScope: boolean;
  data: CharacterInfo;
  formatIsk: (v: number) => string;
  t: (key: TranslationKey, params?: Record<string, string | number>) => string;
}

export function RiskTab({ characterId, isAllScope, data, formatIsk, t }: RiskTabProps) {
  const risk = data.risk;

  if (!risk) {
    return (
      <div className="flex flex-col items-center justify-center h-full text-fg-tertiary text-xs space-y-2">
        <div>{t("charRiskNoData")}</div>
        <div className="text-[11px] max-w-md text-center">
          {t("charRiskNoDataHint")}
        </div>
      </div>
    );
  }

  const riskLevelLabel =
    risk.risk_level === "safe"
      ? t("riskLevelSafe")
      : risk.risk_level === "balanced"
      ? t("riskLevelBalanced")
      : t("riskLevelHigh");

  const riskScore = Math.max(0, Math.min(100, risk.risk_score || 0));

  let riskColor = "bg-profit";
  if (riskScore > 70) riskColor = "bg-loss";
  else if (riskScore > 30) riskColor = "bg-warn";

  // Don't mask negative values with Math.max — show real data.
  // typical_daily_pnl and the loss metrics should be displayed as-is.
  const typicalPnl = risk.typical_daily_pnl || 0;
  const var99 = risk.var_99 || 0;
  const es99 = risk.es_99 || 0;
  const worst = risk.worst_day_loss || 0;

  return (
    <div className="space-y-4">
      {/* Header */}
      <div className="flex items-center gap-4 p-4 bg-surface-1 rounded-[10px]">
        {characterId ? (
          <img
            src={`https://images.evetech.net/characters/${characterId}/portrait?size=64`}
            alt=""
            className="w-12 h-12 rounded-md"
          />
        ) : (
          <div className="w-12 h-12 rounded-md bg-surface-2 flex items-center justify-center text-[11px] text-eve-accent font-semibold">
            ALL
          </div>
        )}
        <div className="flex-1">
          <div className="text-xs text-fg-tertiary mb-1">
            {t("charRiskTitle")}
          </div>
          <div className="flex items-baseline gap-2">
            <div className="text-lg font-bold text-fg">
              {riskLevelLabel}
            </div>
            <div className="text-xs text-fg-tertiary">
              {t("charRiskScoreLabel", { score: Math.round(riskScore) })}
            </div>
          </div>
          {isAllScope && (
            <div className="text-[11px] text-fg-tertiary mt-1">{t("charAllCharacters")}</div>
          )}
          <div className="mt-2 h-2 w-full bg-surface-2 rounded-full overflow-hidden">
            <div
              className={`h-full ${riskColor}`}
              style={{ width: `${riskScore}%` }}
            />
          </div>
        </div>
      </div>

      {/* Low sample warning */}
      {risk.low_sample && (
        <div className="rounded-[10px] bg-warn/10 px-3 py-2 text-xs text-warn">
          {t("charRiskLowSample", { days: risk.sample_days })}
        </div>
      )}

      {/* Worst-case loss + daily behaviour */}
      <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
        <StatCard
          label={t("charRiskWorstDay")}
          value={`-${formatIsk(Math.abs(worst))} ISK`}
          subvalue={t("charRiskWorstDayHint", { days: risk.sample_days })}
          color="text-loss"
        />
        <StatCard
          label={t("charRiskVar99")}
          value={
            risk.var_99_reliable === false
              ? "—"
              : `-${formatIsk(Math.abs(var99))} ISK`
          }
          subvalue={
            risk.var_99_reliable === false
              ? t("charRiskVar99Unreliable", { min: 30 })
              : t("charRiskVar99Hint")
          }
          color={risk.var_99_reliable === false ? "text-fg-tertiary" : "text-warn"}
        />
        <StatCard
          label={t("charRiskEs99")}
          value={
            risk.var_99_reliable === false
              ? "—"
              : `-${formatIsk(Math.abs(es99))} ISK`
          }
          subvalue={
            risk.var_99_reliable === false
              ? t("charRiskEs99Unreliable", { min: 30 })
              : t("charRiskEs99Hint")
          }
          color={risk.var_99_reliable === false ? "text-fg-tertiary" : "text-warn"}
        />
      </div>

      {/* Narrative explanation */}
      <div className="bg-surface-1 rounded-[10px] p-3 text-xs text-fg space-y-1">
        <div>
          {t("charRiskSentenceLoss", {
            var: formatIsk(var99),
            days: risk.window_days,
          })}
        </div>
        <div>
          {t("charRiskSentenceTail", {
            es: formatIsk(es99),
          })}
        </div>
        <div className="text-fg-tertiary text-[11px]">
          {t("charRiskSentenceTypical", {
            typical: formatIsk(typicalPnl),
          })}
        </div>
      </div>

      {/* Capacity / suggestion */}
      <div className="bg-surface-1 rounded-[10px] p-3 text-xs text-fg">
        {risk.capacity_multiplier > 1.05 ? (
          <div>
            {t("charRiskCapacityUp", {
              mult: risk.capacity_multiplier.toFixed(1),
            })}
          </div>
        ) : (
          <div>{t("charRiskCapacityMaxed")}</div>
        )}
      </div>
    </div>
  );
}
