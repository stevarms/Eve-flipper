import { Fragment, useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { SuggestField, SuggestHeader, loadSuggestSettings, saveSuggestSettings } from "@/components/suggest/SuggestHeader";
import { useAdvisorRun } from "@/components/suggest/useAdvisorRun";
import { CopyButton } from "@/components/ui/CopyButton";
import { CopyPrice } from "@/components/ui/CopyPrice";
import { OpenMarketButton } from "@/components/ui/OpenMarketButton";
import { TypeIcon } from "@/components/ui/TypeIcon";
import { formatISK, formatNumber } from "@/lib/format";
import { haulShoppingList } from "@/lib/hauling";
import { useI18n } from "@/lib/i18n";
import { priceStep } from "@/lib/pricing";
import { STATION_TRADING_HUBS } from "@/lib/tradeHubs";
import type { HaulSuggestRequest, HaulSuggestResult, HaulTrip } from "@/lib/types";
import { cn } from "@/lib/utils";

/**
 * Find trades → Hauling. Loads one ship between every pair of trade hubs and
 * ranks the trips by ISK per hour of flying, so the question is "is this worth
 * an evening?" rather than "which of these 2,000 rows has a margin?".
 *
 * The Regional scan stays the place to dig through every item on one route.
 */

const SETTINGS_KEY = "eve-settings:hauling";

interface Settings {
  hubs: string[];
  cargoM3: number;
  capitalM: number;
  minutesPerJump: number;
  sellDays: number;
  minPerHourM: number;
  lowSec: boolean;
}

export function HaulingTab({ defaultCargoM3 }: { defaultCargoM3?: number }) {
  const { t } = useI18n();
  const [settings, setSettings] = useState<Settings>(() =>
    loadSuggestSettings<Settings>(SETTINGS_KEY, {
      hubs: STATION_TRADING_HUBS.map((h) => h.systemName),
      cargoM3: defaultCargoM3 && defaultCargoM3 > 0 ? defaultCargoM3 : 5000,
      capitalM: 1000,
      minutesPerJump: 2,
      sellDays: 7,
      minPerHourM: 50,
      lowSec: false,
    }),
  );
  const [open, setOpen] = useState<string | null>(null);
  const sweep = useAdvisorRun<HaulSuggestResult>("routes");
  const { result } = sweep;

  const set = <K extends keyof Settings>(key: K, value: Settings[K]) =>
    setSettings((prev) => {
      const next = { ...prev, [key]: value };
      saveSuggestSettings(SETTINGS_KEY, next);
      return next;
    });

  const start = () => {
    const req: HaulSuggestRequest = {
      hubs: settings.hubs,
      cargo_m3: settings.cargoM3,
      max_capital: settings.capitalM * 1e6,
      minutes_per_jump: settings.minutesPerJump,
      sell_days: settings.sellDays,
      min_isk_per_hour: settings.minPerHourM * 1e6,
      allow_low_sec: settings.lowSec,
    };
    setOpen(null);
    void sweep.run(req);
  };

  const anyWorth = result?.rows.some((r) => r.worth_it) ?? false;

  return (
    <div className="flex-1 min-h-0 overflow-y-auto bg-surface-0 p-4 eve-scrollbar">
      <SuggestHeader
        title={t("haulTitle")}
        hint={t("haulHint")}
        runLabel={t("haulRun")}
        generatedAt={result?.generated_at}
        stale={sweep.stale}
        running={sweep.running}
        progress={sweep.progress}
        error={sweep.error}
        disabled={settings.hubs.length < 2}
        onRun={start}
        onCancel={sweep.cancel}
      >
        <div className="mt-3 flex flex-wrap items-center gap-x-5 gap-y-2">
          {STATION_TRADING_HUBS.map((h) => (
            <label key={h.key} className="flex items-center gap-1.5 font-ui text-t-caption text-fg-secondary">
              <input
                type="checkbox"
                checked={settings.hubs.includes(h.systemName)}
                onChange={(e) =>
                  set("hubs", e.target.checked ? [...settings.hubs, h.systemName] : settings.hubs.filter((x) => x !== h.systemName))
                }
                className="accent-eve-accent"
              />
              {h.shortLabel}
            </label>
          ))}
          <label className="flex items-center gap-1.5 font-ui text-t-caption text-fg-secondary">
            <input type="checkbox" checked={settings.lowSec} onChange={(e) => set("lowSec", e.target.checked)} className="accent-eve-accent" />
            {t("haulLowSec")}
          </label>
        </div>
        <div className="mt-2 flex flex-wrap items-center gap-x-5 gap-y-2">
          <SuggestField label={t("haulCargo")} value={settings.cargoM3} min={1} step={1000} onChange={(v) => set("cargoM3", v)} />
          <SuggestField label={t("haulCapital")} value={settings.capitalM} min={1} step={100} onChange={(v) => set("capitalM", v)} />
          <SuggestField label={t("haulMinutes")} value={settings.minutesPerJump} min={0.1} step={0.1} onChange={(v) => set("minutesPerJump", v)} />
          <SuggestField label={t("haulSellDays")} hint={t("haulSellDaysHint")} value={settings.sellDays} min={1} onChange={(v) => set("sellDays", v)} />
          <SuggestField label={t("haulMinPerHour")} hint={t("haulMinPerHourHint")} value={settings.minPerHourM} step={10} onChange={(v) => set("minPerHourM", v)} />
        </div>
      </SuggestHeader>

      {sweep.loading ? (
        <p className="py-8 text-center font-ui text-t-body text-fg-tertiary">{t("loading")}</p>
      ) : !result ? (
        <p className="py-8 text-center font-ui text-t-body text-fg-secondary">{t("haulNone")}</p>
      ) : (
        <>
          {result.warnings.map((w) => (
            <p key={w} className="mb-2 font-ui text-t-caption text-warn">{w}</p>
          ))}
          {result.rows.length === 0 ? (
            <p className="py-8 text-center font-ui text-t-body text-fg-secondary">{t("haulEmpty")}</p>
          ) : (
            <>
              {!anyWorth && (
                <p className="mb-2 font-ui text-t-body text-warn">
                  {t("haulNothingWorth", { isk: formatISK(result.min_isk_per_hour) })}
                </p>
              )}
              <table className="w-full">
                <thead>
                  <tr className="border-b border-eve-border/40 text-left font-ui text-t-caption text-fg-tertiary">
                    <th className="px-2 py-1.5 font-medium">{t("haulColRoute")}</th>
                    <th className="px-2 py-1.5 text-right font-medium" title={t("haulPerHourHint")}>{t("haulColPerHour")}</th>
                    <th className="px-2 py-1.5 text-right font-medium">{t("haulColProfit")}</th>
                    <th className="px-2 py-1.5 text-right font-medium">{t("haulColCost")}</th>
                    <th className="px-2 py-1.5 text-right font-medium" title={t("haulPaidHint")}>{t("haulColPaid")}</th>
                    <th className="px-2 py-1.5 text-right font-medium" title={t("haulBackHint")}>{t("haulColBack")}</th>
                  </tr>
                </thead>
                <tbody>
                  {result.rows.map((r) => {
                    const key = `${r.from}-${r.to}`;
                    return (
                      <Fragment key={key}>
                        <tr className={cn("border-b border-eve-border/30 hover:bg-surface-1", !r.worth_it && "opacity-60")}>
                          <td className="px-2 py-1.5">
                            <button
                              type="button"
                              onClick={() => setOpen(open === key ? null : key)}
                              aria-expanded={open === key}
                              className="flex items-center gap-2 text-left"
                            >
                              {open === key ? (
                                <ChevronDown className="h-3.5 w-3.5 shrink-0 text-fg-tertiary" aria-hidden="true" />
                              ) : (
                                <ChevronRight className="h-3.5 w-3.5 shrink-0 text-fg-tertiary" aria-hidden="true" />
                              )}
                              <span>
                                <span className="block font-ui text-t-body text-fg">{t("haulRoute", { from: r.from, to: r.to })}</span>
                                <span className="block font-ui text-t-caption text-fg-tertiary">
                                  {t("haulTime", { jumps: String(r.jumps), minutes: String(Math.round(r.minutes)) })}
                                  {r.passes_low_sec && <span className="text-warn"> · {t("haulPassesLow")}</span>}
                                  {r.dangerous_systems.length > 0 && (
                                    <span className="text-warn"> · {t("haulDanger", { n: String(r.dangerous_systems.length) })}</span>
                                  )}
                                </span>
                              </span>
                            </button>
                          </td>
                          <td className={cn("tnum px-2 py-1.5 text-right font-num text-t-cell", r.worth_it ? "text-profit" : "text-fg-secondary")}>
                            {formatISK(r.isk_per_hour)}
                          </td>
                          <td className="tnum px-2 py-1.5 text-right font-num text-t-cell text-fg">{formatISK(r.profit)}</td>
                          <td className="tnum px-2 py-1.5 text-right font-num text-t-cell text-fg">{formatISK(r.buy_cost)}</td>
                          <td className="tnum px-2 py-1.5 text-right font-num text-t-cell text-fg-secondary">{r.share_paid_on_arrival.toFixed(0)}%</td>
                          <td className="tnum px-2 py-1.5 text-right font-num text-t-cell text-fg-secondary">
                            {r.back_profit > 0 ? formatISK(r.back_profit) : "—"}
                          </td>
                        </tr>
                        {open === key && (
                          <tr className="border-b border-eve-border/30">
                            <td colSpan={6} className="px-2 pb-4 pt-2">
                              <HaulDetail trip={r} />
                            </td>
                          </tr>
                        )}
                      </Fragment>
                    );
                  })}
                </tbody>
              </table>
            </>
          )}
        </>
      )}
    </div>
  );
}

function HaulDetail({ trip }: { trip: HaulTrip }) {
  const { t } = useI18n();
  const facts = [
    t("haulFactRound", { isk: formatISK(trip.round_isk_per_hour) }),
    t("haulFactLoad", { m3: formatNumber(Math.round(trip.m3)), days: trip.sell_days.toFixed(1) }),
  ];
  if (trip.dangerous_systems.length > 0) facts.push(t("haulFactDanger", { systems: trip.dangerous_systems.join(", ") }));
  if (trip.bait_skipped > 0) facts.push(t("haulFactBait", { n: String(trip.bait_skipped) }));
  return (
    <div>
      <ul className="mb-3 space-y-0.5 font-ui text-t-caption text-fg-secondary">
        {facts.map((f) => <li key={f}>{f}</li>)}
      </ul>
      <div className="mb-1 flex items-center gap-1.5 font-ui text-t-caption text-fg-secondary">
        {t("haulShopping", { from: trip.from })}
        <CopyButton text={haulShoppingList(trip.lines)} label={t("haulCopy")} />
      </div>
      <table className="w-full max-w-4xl">
        <thead>
          <tr className="text-left font-ui text-t-caption text-fg-tertiary">
            <th className="py-1 pr-2 font-medium">{t("haulItem")}</th>
            <th className="px-2 py-1 text-right font-medium">{t("haulQty")}</th>
            <th className="px-2 py-1 text-right font-medium" title={t("haulPayHint")}>{t("haulPay")}</th>
            <th className="px-2 py-1 text-right font-medium">{t("haulSellFor")}</th>
            <th className="px-2 py-1 font-medium">{t("haulHow")}</th>
            <th className="py-1 pl-2 text-right font-medium">{t("haulColProfit")}</th>
          </tr>
        </thead>
        <tbody>
          {trip.lines.map((l) => (
            <tr key={`${l.type_id}-${l.sell}`} className="group/row border-t border-eve-border/20">
              <td className="py-1 pr-2">
                <span className="flex items-center gap-1.5 font-ui text-t-cell text-fg">
                  <TypeIcon typeId={l.type_id} />
                  {l.type_name}
                  <OpenMarketButton typeId={l.type_id} />
                </span>
              </td>
              <td className="tnum px-2 py-1 text-right font-num text-t-cell text-fg">{formatNumber(l.qty)}</td>
              <td className="tnum px-2 py-1 text-right font-num text-t-cell text-fg-secondary">{formatISK(l.max_buy_price)}</td>
              <td className="tnum px-2 py-1 text-right font-num text-t-cell text-fg-secondary">
                <span className="inline-flex items-center gap-1">
                  {formatISK(l.min_sell_price)}
                  <CopyPrice value={l.min_sell_price} step={priceStep(l.min_sell_price)} label={t("copyPrice")} />
                </span>
              </td>
              <td className="px-2 py-1 font-ui text-t-caption text-fg-secondary">
                {l.sell === "instant"
                  ? t(l.buyers === 1 ? "haulInstantOne" : "haulInstant", { n: String(l.buyers) })
                  : t("haulList", { days: l.sell_days.toFixed(1) })}
              </td>
              <td className="tnum py-1 pl-2 text-right font-num text-t-cell text-profit">
                {formatISK(l.profit)} <span className="text-fg-tertiary">{l.return_pct.toFixed(0)}%</span>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
