import { useCallback, useEffect, useRef, useState } from "react";
import { ItemRef } from "@/components/ui/ItemRef";
import { LoadingBlock } from "@/components/ui/LoadingBlock";
import {
  getIncomeHistory,
  getIncomeOnline,
  getIncomeRate,
  startIncomeSession,
  stopIncomeSession,
  type CharacterScope,
} from "../../lib/api";
import type { TranslationKey } from "../../lib/i18n";
import type { IncomeOnlineCharacter, IncomeRateResponse, IncomeSession } from "../../lib/types";
import { StatCard } from "./shared";

/* ISK/h: income per hour for a play session.
 *
 * With a session running, the rate is the wallet change plus the market value
 * of items gained (loot, salvage) minus items used up, against the baseline
 * taken at Start. Without one, it falls back to the wallet journal over a
 * window, which misses anything not paid straight into the wallet.
 *
 * Auto mode watches whether the characters are logged in to the game. It
 * starts a session when all of them are online and stops it once all have
 * logged off, timed to the last logout. The stop waits until ESI has rebuilt
 * the asset lists after that logout (up to an hour), or the last loot picked
 * up would be missing from the result. */

type Window = 60 | 120 | 240 | 1440;
const WINDOWS: Window[] = [60, 120, 240, 1440];
// ESI refreshes the wallet balance every couple of minutes; polling faster
// only repeats the same numbers.
const REFRESH_MS = 120_000;
// ESI caches online status for about a minute.
const ONLINE_POLL_MS = 60_000;
const AUTO_STORAGE_KEY = "eve-flipper-income-auto:v1";
// ESI rebuilds asset lists at most an hour apart. Used when it sends no
// Last-Modified, and to estimate when the wait for one ends.
const ASSET_CACHE_MS = 60 * 60_000;

function readAuto(): boolean {
  try {
    return localStorage.getItem(AUTO_STORAGE_KEY) === "1";
  } catch {
    return false;
  }
}

function formatClock(ms: number): string {
  return new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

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
  const [auto, setAuto] = useState(readAuto);
  const [online, setOnline] = useState<IncomeOnlineCharacter[]>([]);
  // Auto start fires when "everyone online" becomes true, not while it stays
  // true, so a manual Stop mid-play is not undone by the next poll.
  const prevAllOnline = useRef(false);
  const autoBusy = useRef(false);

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

  const loadOnline = useCallback(async () => {
    try {
      setOnline(await getIncomeOnline(characterScope));
    } catch {
      // Keep the last known state; the next poll tries again.
    }
  }, [characterScope]);

  useEffect(() => {
    void loadOnline();
    const id = window.setInterval(() => void loadOnline(), ONLINE_POLL_MS);
    return () => window.clearInterval(id);
  }, [loadOnline]);

  useEffect(() => {
    if (!session) return;
    const poll = window.setInterval(() => void load(), REFRESH_MS);
    const tick = window.setInterval(() => setNow(Date.now()), 1000);
    return () => {
      window.clearInterval(poll);
      window.clearInterval(tick);
    };
  }, [session, load]);

  const run = useCallback(
    async (fn: () => Promise<IncomeRateResponse>) => {
      setBusy(true);
      autoBusy.current = true;
      try {
        const next = await fn();
        setData(next);
        setError(null);
        setHistory(await getIncomeHistory());
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
      } finally {
        autoBusy.current = false;
        setBusy(false);
        void loadOnline();
      }
    },
    [loadOnline],
  );

  const toggleAuto = (next: boolean) => {
    setAuto(next);
    try {
      localStorage.setItem(AUTO_STORAGE_KEY, next ? "1" : "0");
    } catch {
      // ignore
    }
  };

  const allOnline = online.length > 0 && online.every((c) => c.status === "online");
  const allOffline = online.length > 0 && online.every((c) => c.status === "offline");
  const sessionStart = session ? Date.parse(session.started_at) : 0;
  const lastLogoutMs = allOffline
    ? Math.max(...online.map((c) => (c.last_logout ? Date.parse(c.last_logout) : 0)))
    : 0;
  // Only a logout during the session ends it; a session started while
  // everyone was already offline keeps running.
  const loggedOffDuringSession = session != null && lastLogoutMs > sessionStart;
  const assetsAsOfMs = data?.assets_as_of ? Date.parse(data.assets_as_of) : 0;
  const assetsCaughtUp = assetsAsOfMs
    ? assetsAsOfMs >= lastLogoutMs
    : now >= lastLogoutMs + ASSET_CACHE_MS;
  const assetsExpectedBy = assetsAsOfMs ? assetsAsOfMs + ASSET_CACHE_MS : lastLogoutMs + ASSET_CACHE_MS;

  // Auto start: everyone just came online and nothing is running. Wait for
  // the first load so an existing session is never replaced unseen.
  useEffect(() => {
    if (data === null || autoBusy.current) return;
    if (auto && !session && allOnline && !prevAllOnline.current) {
      void run(() => startIncomeSession(characterScope));
    }
    prevAllOnline.current = allOnline;
  }, [auto, allOnline, session, data, characterScope, run]);

  // Auto stop: everyone logged off during the session and ESI has rebuilt
  // the asset lists since, so the result includes the last loot.
  useEffect(() => {
    if (!auto || !session || autoBusy.current) return;
    if (loggedOffDuringSession && assetsCaughtUp) {
      void run(() => stopIncomeSession(new Date(lastLogoutMs).toISOString()));
    }
  }, [auto, session, loggedOffDuringSession, assetsCaughtUp, lastLogoutMs, run]);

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
              onClick={() => void run(() => stopIncomeSession())}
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

      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs">
        <label className="inline-flex items-center gap-2 text-eve-text cursor-pointer" title={t("incomeAutoHint")}>
          <input type="checkbox" checked={auto} onChange={(e) => toggleAuto(e.target.checked)} />
          {t("incomeAuto")}
        </label>
        {online.map((c) => {
          const dot =
            c.status === "online"
              ? "bg-eve-success"
              : c.status === "offline"
                ? "bg-eve-dim/60"
                : c.status === "missing_scope"
                  ? "bg-eve-warning"
                  : "bg-eve-border";
          const title =
            c.status === "missing_scope"
              ? t("incomeOnlineMissingScope")
              : c.status === "unknown"
                ? t("incomeOnlineUnknown")
                : c.status === "online" && c.last_login
                  ? t("incomeOnlineSince", { time: new Date(c.last_login).toLocaleString() })
                  : c.last_logout
                    ? t("incomeOfflineSince", { time: new Date(c.last_logout).toLocaleString() })
                    : "";
          return (
            <span key={c.character_id} className="inline-flex items-center gap-1.5 text-eve-text" title={title}>
              <span className={`h-2 w-2 rounded-full ${dot}`} />
              {c.character_name}
            </span>
          );
        })}
      </div>

      {auto && session && loggedOffDuringSession && !assetsCaughtUp && (
        <div className="text-xs text-eve-warning">
          {t("incomeWaitingAssets", { logout: formatClock(lastLogoutMs), by: formatClock(assetsExpectedBy) })}
        </div>
      )}

      <p className="text-xs text-eve-dim">
        {session ? t("incomeSessionHint") : t("incomeJournalHint")}
        {session && assetsAsOfMs > 0 && <> {t("incomeAssetsAsOf", { time: formatClock(assetsAsOfMs) })}</>}
      </p>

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
