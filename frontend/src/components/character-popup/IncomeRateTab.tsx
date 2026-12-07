import { useCallback, useEffect, useState } from "react";
import { ItemRef } from "@/components/ui/ItemRef";
import { LoadingBlock } from "@/components/ui/LoadingBlock";
import {
  getIncomeHistory,
  getIncomeRate,
  startIncomeSession,
  stopIncomeSession,
  type CharacterScope,
} from "../../lib/api";
import type { TranslationKey } from "../../lib/i18n";
import type { IncomeRateResponse, IncomeSession } from "../../lib/types";
import { StatCard } from "./shared";

/* ISK/h: income per hour for a play session.
 *
 * With a session running, the rate is the wallet change plus the market value
 * of items gained (loot, salvage) minus items used up, against the baseline
 * taken at Start. Without one, it falls back to the wallet journal over a
 * window, which misses anything not paid straight into the wallet. */

type Window = 60 | 120 | 240 | 1440;
const WINDOWS: Window[] = [60, 120, 240, 1440];
// ESI refreshes the wallet balance every couple of minutes; polling faster
// only repeats the same numbers.
const REFRESH_MS = 120_000;

interface IncomeRateTabProps {
  characterScope: CharacterScope;
  formatIsk: (v: number) => string;
  t: (key: TranslationKey, params?: Record<string, string | number>) => string;
}

function formatDuration(hours: number): string {
  const totalMin = Math.max(0, Math.floor(hours * 60));
  const h = Math.floor(totalMin / 60);
  const m = totalMin % 60;
  return h > 0 ? `${h}h ${String(m).padStart(2, "0")}m` : `${m}m`;
}

function refTypeLabel(ref: string): string {
  const s = ref.replace(/_/g, " ").trim();
  return s ? s[0].toUpperCase() + s.slice(1) : ref;
}

function tone(v: number): string {
  if (v > 0) return "text-eve-success";
  if (v < 0) return "text-eve-error";
  return "text-eve-text";
}

export function IncomeRateTab({ characterScope, formatIsk, t }: IncomeRateTabProps) {
  const [windowMin, setWindowMin] = useState<Window>(60);
  const [data, setData] = useState<IncomeRateResponse | null>(null);
  const [history, setHistory] = useState<IncomeSession[]>([]);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [now, setNow] = useState(() => Date.now());

  const session = data?.session && !data.session.ended_at ? data.session : null;

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [next, hist] = await Promise.all([getIncomeRate(characterScope, windowMin), getIncomeHistory()]);
      setData(next);
      setHistory(hist);
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }, [characterScope, windowMin]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (!session) return;
    const poll = window.setInterval(() => void load(), REFRESH_MS);
    const tick = window.setInterval(() => setNow(Date.now()), 1000);
    return () => {
      window.clearInterval(poll);
      window.clearInterval(tick);
    };
  }, [session, load]);

  const run = async (fn: () => Promise<IncomeRateResponse>) => {
    setBusy(true);
    try {
      const next = await fn();
      setData(next);
      setError(null);
      setHistory(await getIncomeHistory());
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const rate = data?.rate ?? null;
  const elapsedLive = session ? (now - Date.parse(session.started_at)) / 3_600_000 : rate?.elapsed_hours ?? 0;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        {session ? (
          <>
            <span className="inline-flex items-center gap-2 text-sm text-eve-text">
              <span className="h-2 w-2 rounded-full bg-eve-success animate-pulse" />
              {t("incomeSessionRunning", { time: formatDuration(elapsedLive) })}
            </span>
            <button
              type="button"
              disabled={busy}
              onClick={() => void run(stopIncomeSession)}
              className="px-3 py-1 text-xs rounded-sm border border-eve-error/60 text-eve-error hover:bg-eve-error/10 disabled:opacity-50"
            >
              {t("incomeStop")}
            </button>
          </>
        ) : (
          <>
            <button
              type="button"
              disabled={busy}
              onClick={() => void run(() => startIncomeSession(characterScope))}
              className="px-3 py-1 text-xs rounded-sm border border-eve-accent bg-eve-accent/20 text-eve-accent hover:bg-eve-accent/30 disabled:opacity-50"
            >
              {t("incomeStart")}
            </button>
            <span className="text-xs text-eve-dim">{t("incomeWindowLabel")}</span>
            {WINDOWS.map((w) => (
              <button
                key={w}
                type="button"
                onClick={() => setWindowMin(w)}
                className={`px-2 py-0.5 text-xs rounded-sm border ${
                  windowMin === w
                    ? "bg-eve-accent/20 border-eve-accent text-eve-accent"
                    : "bg-eve-panel border-eve-border text-eve-dim hover:text-eve-text"
                }`}
              >
                {w >= 1440 ? "24h" : `${w / 60}h`}
              </button>
            ))}
          </>
        )}
        <button
          type="button"
          disabled={loading || busy}
          onClick={() => void load()}
          className="ml-auto px-2 py-0.5 text-xs rounded-sm border border-eve-border text-eve-dim hover:text-eve-text disabled:opacity-50"
        >
          {t("incomeRefresh")}
        </button>
      </div>

      <p className="text-xs text-eve-dim">{session ? t("incomeSessionHint") : t("incomeJournalHint")}</p>

      {error && <div className="text-sm text-eve-error">{error}</div>}
      {data?.warnings?.map((w) => (
        <div key={w} className="text-xs text-eve-warning">
          {w}
        </div>
      ))}

      {!rate && loading && <LoadingBlock />}

      {rate && (
        <>
          <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
            <StatCard
              large
              label={t("incomeIskPerHour")}
              value={formatIsk(rate.isk_per_hour)}
              color={tone(rate.isk_per_hour)}
              subvalue={t("incomeOver", { time: formatDuration(rate.elapsed_hours) })}
            />
            <StatCard label={t("incomeNet")} value={formatIsk(rate.net_isk)} color={tone(rate.net_isk)} />
            <StatCard
              label={t("incomeWallet")}
              value={formatIsk(rate.wallet_delta)}
              color={tone(rate.wallet_delta)}
              subvalue={t("incomeJournalSplit", {
                income: formatIsk(rate.journal_income),
                spend: formatIsk(rate.journal_spend),
              })}
            />
            <StatCard
              label={t("incomeItems")}
              value={rate.mode === "session" ? formatIsk(rate.items_net) : "—"}
              color={tone(rate.items_net)}
              subvalue={
                rate.mode === "session"
                  ? t("incomeItemsSplit", { gained: formatIsk(rate.items_gained), lost: formatIsk(rate.items_lost) })
                  : t("incomeItemsNeedSession")
              }
            />
          </div>

          <div className="grid gap-4 lg:grid-cols-2">
            <section className="bg-eve-panel border border-eve-border rounded-sm">
              <h3 className="px-3 py-2 text-[10px] uppercase tracking-wider text-eve-dim border-b border-eve-border">
                {t("incomeJournalTitle")}
              </h3>
              {rate.categories.length === 0 ? (
                <div className="px-3 py-4 text-xs text-eve-dim">{t("incomeNoJournal")}</div>
              ) : (
                <table className="w-full text-xs">
                  <tbody>
                    {rate.categories.map((c) => (
                      <tr key={c.ref_type} className="border-b border-eve-border/40 last:border-0">
                        <td className="px-3 py-1.5 text-eve-text">{refTypeLabel(c.ref_type)}</td>
                        <td className="px-3 py-1.5 text-eve-dim text-right">×{c.count}</td>
                        <td className={`px-3 py-1.5 text-right font-mono ${tone(c.amount)}`}>{formatIsk(c.amount)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </section>

            {rate.mode === "session" && (
              <section className="bg-eve-panel border border-eve-border rounded-sm">
                <h3 className="px-3 py-2 text-[10px] uppercase tracking-wider text-eve-dim border-b border-eve-border">
                  {t("incomeItemsTitle")}
                  {rate.unpriced_types > 0 && (
                    <span className="ml-2 normal-case tracking-normal text-eve-warning">
                      {t("incomeUnpriced", { count: rate.unpriced_types })}
                    </span>
                  )}
                </h3>
                {rate.items.length === 0 ? (
                  <div className="px-3 py-4 text-xs text-eve-dim">{t("incomeNoItems")}</div>
                ) : (
                  <table className="w-full text-xs">
                    <tbody>
                      {rate.items.map((it) => (
                        <tr key={it.type_id} className="border-b border-eve-border/40 last:border-0">
                          <td className="px-3 py-1.5">
                            <ItemRef typeId={it.type_id} name={it.type_name} />
                          </td>
                          <td className={`px-3 py-1.5 text-right font-mono ${tone(it.delta)}`}>
                            {it.delta > 0 ? "+" : ""}
                            {it.delta.toLocaleString()}
                          </td>
                          <td className={`px-3 py-1.5 text-right font-mono ${it.priced ? tone(it.value) : "text-eve-dim"}`}>
                            {it.priced ? formatIsk(it.value) : "?"}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
                {(rate.items_truncated ?? 0) > 0 && (
                  <div className="px-3 py-1.5 text-xs text-eve-dim">
                    {t("incomeItemsMore", { count: rate.items_truncated ?? 0 })}
                  </div>
                )}
              </section>
            )}
          </div>
        </>
      )}

      {history.length > 0 && (
        <section className="bg-eve-panel border border-eve-border rounded-sm">
          <h3 className="px-3 py-2 text-[10px] uppercase tracking-wider text-eve-dim border-b border-eve-border">
            {t("incomeHistoryTitle")}
          </h3>
          <table className="w-full text-xs">
            <thead>
              <tr className="text-eve-dim">
                <th className="px-3 py-1.5 text-left font-normal">{t("incomeHistoryStarted")}</th>
                <th className="px-3 py-1.5 text-right font-normal">{t("incomeHistoryDuration")}</th>
                <th className="px-3 py-1.5 text-right font-normal">{t("incomeNet")}</th>
                <th className="px-3 py-1.5 text-right font-normal">{t("incomeIskPerHour")}</th>
              </tr>
            </thead>
            <tbody>
              {history.map((h) => (
                <tr key={h.id} className="border-t border-eve-border/40">
                  <td className="px-3 py-1.5 text-eve-text">{new Date(h.started_at).toLocaleString()}</td>
                  <td className="px-3 py-1.5 text-right text-eve-dim">
                    {h.summary ? formatDuration(h.summary.elapsed_hours) : "—"}
                  </td>
                  <td className={`px-3 py-1.5 text-right font-mono ${tone(h.summary?.net_isk ?? 0)}`}>
                    {h.summary ? formatIsk(h.summary.net_isk) : "—"}
                  </td>
                  <td className={`px-3 py-1.5 text-right font-mono ${tone(h.summary?.isk_per_hour ?? 0)}`}>
                    {h.summary ? formatIsk(h.summary.isk_per_hour) : t("incomeSuperseded")}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
    </div>
  );
}
