import { climbFor, climbWaitDays, LONG_HOLD_DAYS } from "@/lib/climb";
import { useI18n } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import type { ClimbProfile } from "@/lib/types";

/**
 * What a target price has meant for this item before, shown while the target
 * is being chosen: how often it rose that much, how long it took, and a plain
 * warning when that ties the ISK up. Shown before saving, because a target is
 * what turns "sell" into "hold" everywhere else.
 */
export function TargetOutlook({
  climb,
  currentPrice,
  target,
}: {
  climb: ClimbProfile | null;
  currentPrice: number;
  target: number;
}) {
  const { t } = useI18n();
  if (!climb || !(currentPrice > 0) || !(target > currentPrice)) return null;

  const rung = climbFor(climb, (target / currentPrice - 1) * 100);
  if (!rung) {
    return <p className="mb-2 font-ui text-t-caption text-warn-dim">{t("climbNoRecord")}</p>;
  }
  const wait = climbWaitDays(climb, rung);
  const long = wait > LONG_HOLD_DAYS;
  return (
    <p className={cn("mb-2 font-ui text-t-caption", long ? "text-warn-dim" : "text-fg-tertiary")}>
      {rung.hit_rate <= 0
        ? t("climbNever", { pct: rung.rise_pct, horizon: climb.horizon_days })
        : t("climbRecord", {
            pct: rung.rise_pct,
            horizon: climb.horizon_days,
            chance: Math.round(rung.hit_rate * 100),
            days: Math.round(rung.median_days),
          })}
      {long && rung.hit_rate > 0 && ` ${t("climbLongHold", { days: Math.round(wait) })}`}
    </p>
  );
}
