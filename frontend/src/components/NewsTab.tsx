import { useEffect, useRef, useState } from "react";
import { Star } from "lucide-react";
import { SuggestField, SuggestHeader, loadSuggestSettings, saveSuggestSettings } from "@/components/suggest/SuggestHeader";
import { useAdvisorRun } from "@/components/suggest/useAdvisorRun";
import { useGlobalToast } from "@/components/Toast";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Segmented } from "@/components/ui/stat";
import { TypeIcon } from "@/components/ui/TypeIcon";
import { addToWatchlist } from "@/lib/api";
import { formatISK, formatNumber } from "@/lib/format";
import { useI18n, type TranslationKey } from "@/lib/i18n";
import type { NewsEffect, NewsWatchResult, NewsWatchRow } from "@/lib/types";

/**
 * Intel → News. Items named in CCP's own posts, with what the price has done
 * since. The direction is read from the wording, so the page says it is a guess
 * and never offers more than "watch this".
 */

const SETTINGS_KEY = "eve-settings:news-watch";

const EFFECT: Record<NewsEffect, { label: TranslationKey; tone: "profit" | "loss" | "info" | "neutral" }> = {
  stronger: { label: "newsStronger", tone: "profit" },
  weaker: { label: "newsWeaker", tone: "loss" },
  supply: { label: "newsSupply", tone: "info" },
  new: { label: "newsNew", tone: "info" },
  changed: { label: "newsChanged", tone: "neutral" },
};

type Filter = "all" | "upcoming" | "buildable";

export function NewsTab() {
  const { t } = useI18n();
  const { addToast } = useGlobalToast();
  const [days, setDays] = useState(() => loadSuggestSettings(SETTINGS_KEY, { days: 45 }).days);
  const [filter, setFilter] = useState<Filter>("all");
  const sweep = useAdvisorRun<NewsWatchResult>("news");
  const { result, run, loading, stale, running } = sweep;

  // Reading three public feeds is cheap, so an old list refreshes itself once
  // when the page opens. Everything else here waits for the button.
  const autoRan = useRef(false);
  useEffect(() => {
    if (loading || running || autoRan.current) return;
    autoRan.current = true;
    if (!result || stale) void run({ days });
  }, [loading, running, result, stale, run, days]);

  const rows = (result?.rows ?? []).filter((r) => (filter === "upcoming" ? r.upcoming : filter === "buildable" ? r.buildable : true));

  const watch = async (row: NewsWatchRow) => {
    try {
      await addToWatchlist(row.type_id, row.name);
      addToast(t("newsWatching", { item: row.name }), "success", 2400);
    } catch (err) {
      addToast(err instanceof Error ? err.message : String(err), "error", 5000);
    }
  };

  return (
    <div className="flex-1 min-h-0 overflow-y-auto bg-surface-0 p-4 eve-scrollbar">
      <SuggestHeader
        title={t("newsTitle")}
        hint={t("newsHint")}
        runLabel={t("newsRun")}
        generatedAt={result?.generated_at}
        stale={stale}
        running={running}
        progress={sweep.progress}
        error={sweep.error}
        onRun={() => void run({ days })}
        onCancel={sweep.cancel}
      >
        <div className="mt-3 flex flex-wrap items-center gap-x-5 gap-y-2">
          <Segmented<Filter>
            ariaLabel={t("newsShow")}
            value={filter}
            options={[
              { value: "all", label: t("newsAll") },
              { value: "upcoming", label: t("newsUpcoming") },
              { value: "buildable", label: t("newsBuildable") },
            ]}
            onChange={setFilter}
          />
          <SuggestField
            label={t("newsDays")}
            value={days}
            min={1}
            onChange={(v) => {
              setDays(v);
              saveSuggestSettings(SETTINGS_KEY, { days: v });
            }}
          />
        </div>
      </SuggestHeader>

      {result?.warnings.map((w) => (
        <p key={w} className="mb-2 font-ui text-t-caption text-warn">{w}</p>
      ))}

      {result && rows.length === 0 && (
        <p className="py-8 text-center font-ui text-t-body text-fg-secondary">{t("newsEmpty")}</p>
      )}

      {rows.length > 0 && (
        <ul>
          {rows.map((r) => (
            <li key={`${r.title}-${r.name}-${r.date}`} className="flex gap-3 border-b border-eve-border/30 py-2.5">
              <TypeIcon typeId={r.type_id} size={24} className="mt-0.5" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-ui text-t-emphasis text-fg">{r.name}</span>
                  <Badge tone={EFFECT[r.effect].tone}>{t(EFFECT[r.effect].label)}</Badge>
                  {r.upcoming && <Badge tone="info">{t("newsUpcoming")}</Badge>}
                  <span className="font-ui text-t-caption text-fg-tertiary">{t("newsGuess", { guess: r.guess })}</span>
                </div>
                <ul className="mt-1 space-y-0.5 font-ui text-t-body text-fg-secondary">
                  {r.quotes.map((q) => <li key={q}>{q}</li>)}
                </ul>
                <div className="mt-1 font-ui text-t-caption text-fg-tertiary">
                  {r.date.slice(0, 10)} ·{" "}
                  {r.link ? (
                    <a href={r.link} target="_blank" rel="noopener noreferrer" className="text-eve-accent hover:underline">{r.title}</a>
                  ) : (
                    r.title
                  )}
                </div>
              </div>
              <div className="shrink-0 text-right">
                {r.priced ? (
                  <>
                    <div className="tnum font-num text-t-cell text-fg" title={t("newsMovedHint")}>
                      {formatISK(r.price_now)} ({r.moved_pct >= 0 ? "+" : ""}{r.moved_pct.toFixed(0)}%)
                    </div>
                    <div className="tnum font-num text-t-caption text-fg-tertiary">
                      {t("newsPerDay", { n: formatNumber(Math.round(r.units_per_day)) })}
                    </div>
                  </>
                ) : (
                  <div className="font-ui text-t-caption text-fg-tertiary">{t(r.type_id ? "newsNoPrice" : "newsNotInData")}</div>
                )}
                {r.type_id > 0 && (
                  <Button variant="ghost" size="sm" className="mt-1" onClick={() => void watch(r)}>
                    <Star className="h-3 w-3" aria-hidden="true" />
                    {t("newsWatch")}
                  </Button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}

      {result && result.posts.length > 0 && (
        <section className="mt-5">
          <h2 className="mb-1 font-ui text-t-body font-semibold text-fg">{t("newsPosts")}</h2>
          <ul className="space-y-0.5 font-ui text-t-body">
            {result.posts.slice(0, 20).map((p) => (
              <li key={p.link || p.title}>
                <span className="tnum mr-2 font-num text-t-caption text-fg-tertiary">{p.published.slice(0, 10)}</span>
                {p.link ? (
                  <a href={p.link} target="_blank" rel="noopener noreferrer" className="text-fg-secondary hover:text-fg hover:underline">{p.title}</a>
                ) : (
                  <span className="text-fg-secondary">{p.title}</span>
                )}
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}
