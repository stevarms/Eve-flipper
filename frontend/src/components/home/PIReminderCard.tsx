import { useEffect, useState } from "react";
import { getPIAlphaTimer, getPIPlanets, setPIAlphaTimer } from "@/lib/api";
import type { PIAlphaTimer, PIPlanetsResponse } from "@/lib/types";
import { useI18n } from "@/lib/i18n";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/stat";
import { cn } from "@/lib/utils";
import { piAlphaAge, piCharacterStatuses, piDuration } from "./piReminder";

const SOON_MS = 12 * 60 * 60 * 1000;

const message = (err: unknown) => (err instanceof Error ? err.message : String(err));

/** The current time, refreshed every minute so the countdowns move. */
function useNow(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 60_000);
    return () => window.clearInterval(id);
  }, []);
  return now;
}

/**
 * Home's extractor reminder: characters logged in to the app are read from
 * ESI; the alpha accounts share one timer the user resets by hand.
 */
export function PIReminderCard({ refreshKey, onOpenPlanets }: { refreshKey: number; onOpenPlanets: () => void }) {
  const { t } = useI18n();
  return (
    <Card title={t("piTitle")}>
      <div className="grid gap-x-6 gap-y-3 lg:grid-cols-[minmax(0,1fr)_auto]">
        <LoggedInExtractors refreshKey={refreshKey} onOpen={onOpenPlanets} />
        <AlphaTimer />
      </div>
    </Card>
  );
}

function LoggedInExtractors({ refreshKey, onOpen }: { refreshKey: number; onOpen: () => void }) {
  const { t } = useI18n();
  const now = useNow();
  const [data, setData] = useState<PIPlanetsResponse | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    getPIPlanets("all", controller.signal)
      .then((resp) => {
        setData(resp);
        setError("");
      })
      .catch((err) => {
        if (!controller.signal.aborted) setError(message(err));
      });
    return () => controller.abort();
  }, [refreshKey]);

  const { characters, unread } = piCharacterStatuses(data?.planets ?? [], now);
  const problems = data?.warnings ?? [];
  const unreadCount = unread + problems.length;

  return (
    <div className="min-w-0">
      <div className="mb-1.5 text-xs text-fg-secondary">{t("piMains")}</div>
      <div className="flex flex-wrap items-center gap-1.5 text-xs">
        {characters.map((c) => {
          const left = c.nextEnd === undefined ? undefined : c.nextEnd - now;
          return (
            <button
              key={c.id}
              type="button"
              onClick={onOpen}
              title={t("piCharHint", {
                name: c.name,
                n: c.stopped,
                total: c.planets,
                time: left === undefined ? "—" : piDuration(left),
              })}
              className="rounded-md bg-surface-2 px-2 py-1 text-fg hover:bg-surface-3"
            >
              {c.name}{" "}
              <span
                className={cn(
                  "tabular-nums",
                  c.stopped > 0 ? "text-loss" : left !== undefined && left < SOON_MS ? "text-warn" : "text-fg-tertiary",
                )}
              >
                {c.stopped === 0
                  ? t("piLeft", { time: piDuration(left ?? 0) })
                  : c.stopped === c.planets
                    ? t("piStopped")
                    : t("piStoppedSome", { n: c.stopped, total: c.planets })}
              </span>
            </button>
          );
        })}
        {!data && !error && <span className="text-fg-tertiary">{t("piChecking")}</span>}
        {data && characters.length === 0 && unreadCount === 0 && <span className="text-fg-tertiary">{t("piNone")}</span>}
        {unreadCount > 0 && (
          <span className="text-warn" title={problems.join("\n") || undefined}>
            {t("piUnread", { n: unreadCount })}
          </span>
        )}
        {error && <span className="text-loss">{t("piLoadFailed", { error })}</span>}
      </div>
    </div>
  );
}

function AlphaTimer() {
  const { t } = useI18n();
  const now = useNow();
  const [timer, setTimer] = useState<PIAlphaTimer | null>(null);
  /** The reset time before the last press, kept until the page is left. */
  const [previous, setPrevious] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;
    getPIAlphaTimer()
      .then((next) => !cancelled && setTimer(next))
      .catch((err) => !cancelled && setError(message(err)));
    return () => {
      cancelled = true;
    };
  }, []);

  const save = async (resetAt?: string) => {
    setSaving(true);
    setError("");
    try {
      const before = timer?.reset_at ?? "";
      setTimer(await setPIAlphaTimer(resetAt));
      setPrevious(resetAt === undefined ? before : null);
    } catch (err) {
      setError(message(err));
    } finally {
      setSaving(false);
    }
  };

  const age = piAlphaAge(timer, now);
  return (
    <div>
      <div className="mb-1.5 text-xs text-fg-secondary">{t("piAlphas")}</div>
      <div className="flex flex-wrap items-center gap-2 text-[13.5px]">
        {timer && (
          <span className={cn("tabular-nums", age?.overdue ? "text-loss" : "text-fg")}>
            {age ? t("piSinceReset", { time: piDuration(age.ms) }) : t("piNotStarted")}
          </span>
        )}
        <Button size="sm" variant="secondary" disabled={saving || !timer} title={t("piResetHint")} onClick={() => void save()}>
          {t("piReset")}
        </Button>
        {previous !== null && (
          <Button size="sm" variant="ghost" disabled={saving} onClick={() => void save(previous)}>
            {t("piUndo")}
          </Button>
        )}
        {error && <span className="text-xs text-loss">{error}</span>}
      </div>
    </div>
  );
}

/** The Advisor's warning once the alpha timer has run past its cycle. */
export function PIAlphaAlert() {
  const { t } = useI18n();
  const now = useNow();
  const [timer, setTimer] = useState<PIAlphaTimer | null>(null);
  useEffect(() => {
    let cancelled = false;
    getPIAlphaTimer()
      .then((next) => !cancelled && setTimer(next))
      .catch(() => {
        // Home shows load errors; the Advisor only reports an overdue timer.
      });
    return () => {
      cancelled = true;
    };
  }, []);
  const age = piAlphaAge(timer, now);
  if (!timer || !age?.overdue) return null;
  return (
    <div role="status" className="rounded-md bg-warn/10 px-3 py-2 text-xs text-warn">
      {t("piAlphaOverdue", { time: piDuration(age.ms), n: timer.cycle_days })}
    </div>
  );
}
