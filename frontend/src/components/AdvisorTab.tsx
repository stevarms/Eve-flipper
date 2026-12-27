import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Copy, MapPin, MessageSquare, Plug, RefreshCw, Send, Settings, Square, Trash2, Wrench } from "lucide-react";
import {
  advisorChat,
  startAccessTokenCreation,
  takePendingAccessToken,
  deleteAccessToken,
  getCapitalReview,
  listAccessTokens,
  listStationAIModels,
  setHoldingRule,
} from "../lib/api";
import type {
  AccessToken,
  AdvisorToolEvent,
  CapitalLocation,
  CapitalReviewResponse,
  CapitalReviewRow,
  CapitalVerdict,
} from "../lib/types";
import { useI18n, type TranslationKey } from "../lib/i18n";
import { formatIsk as formatIskLib } from "../lib/format";
import { netWorthTotal, useNetWorth } from "../lib/useNetWorth";
import { useCharacterScope } from "./character/CharacterScopeProvider";
import {
  aiProviderHasServerKey,
  loadSharedAIProviderSettings,
  renderMarkdownToNodes,
  saveSharedAIProviderSettings,
  sharedAIBaseUrlFor,
  SHARED_AI_PROVIDERS,
  syncAIServerKeys,
} from "./StationAIAssistant";
import { PIAlphaAlert } from "./home/PIReminderCard";
import { Modal } from "./Modal";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Card, Segmented, Stat } from "@/components/ui/stat";
import { LoadingBlock } from "@/components/ui/LoadingBlock";
import { cn } from "@/lib/utils";

/**
 * Money → Advisor.
 *
 * Left: the capital review — where the ISK is, what each holding costs to keep
 * against the pilot's own return rate, and a hold/sell verdict with its
 * working (internal/engine/capital_review.go).
 *
 * Right: the advisor chat. Unlike the Station AI assistant it is not handed a
 * snapshot; the model calls tools that wrap the app's own builders
 * (internal/api/advisor.go), and each call is shown as it happens so the
 * pilot can see what the answer rests on.
 */

const formatIsk = (value: number) =>
  formatIskLib(value, undefined, {
    maxTier: "T",
    space: false,
    decimals: { t: 2, b: 2, m: 1, k: 1, unit: 0 },
  });

const ADVISOR_MODEL_KEY = "advisor.model.v1";
const ADVISOR_HURDLE_KEY = "advisor.hurdle.v1";
const ADVISOR_CHAT_KEY = "advisor.chat.v1";

type ChatMessage = {
  role: "user" | "assistant";
  content: string;
  tools?: AdvisorToolEvent[];
  model?: string;
  error?: boolean;
};

const VERDICT_META: Record<CapitalVerdict, { key: TranslationKey; tone: "profit" | "loss" | "warn" | "info" | "neutral" | "accent" }> = {
  target_met: { key: "advisorVerdictTargetMet", tone: "profit" },
  decline: { key: "advisorVerdictDecline", tone: "loss" },
  sell: { key: "advisorVerdictSell", tone: "warn" },
  hold: { key: "advisorVerdictHold", tone: "info" },
  review: { key: "advisorVerdictReview", tone: "neutral" },
  no_price: { key: "advisorVerdictNoPrice", tone: "neutral" },
  kept: { key: "advisorVerdictKept", tone: "accent" },
};

const ACT_VERDICTS = new Set<CapitalVerdict>(["target_met", "decline", "sell"]);

function readLocal(key: string): string {
  try {
    return window.localStorage.getItem(key) ?? "";
  } catch {
    return "";
  }
}

function writeLocal(key: string, value: string) {
  try {
    if (value) window.localStorage.setItem(key, value);
    else window.localStorage.removeItem(key);
  } catch {
    // storage full or disabled: the setting just doesn't persist
  }
}

function loadChat(): ChatMessage[] {
  try {
    const raw = window.sessionStorage.getItem(ADVISOR_CHAT_KEY);
    const parsed = raw ? (JSON.parse(raw) as ChatMessage[]) : [];
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

// ESI location flags, in the words a pilot uses.
const FLAG_LABELS: Record<string, string> = {
  Cargo: "cargo hold",
  DroneBay: "drone bay",
  FighterBay: "fighter bay",
  ShipHangar: "ship hangar",
  FleetHangar: "fleet hangar",
  SpecializedAmmoHold: "ammo hold",
  SpecializedOreHold: "ore hold",
  Deliveries: "deliveries",
  CorpDeliveries: "corp deliveries",
  AssetSafety: "asset safety",
  Fitted: "fitted",
  Locked: "locked",
};

function flagLabel(flag: string): string {
  const sag = /^CorpSAG(\d)$/.exec(flag);
  if (sag) return `corp hangar ${sag[1]}`;
  return FLAG_LABELS[flag] ?? flag;
}

/** "cargo hold of Hauler", "in Loot can", "corp hangar 2", "". */
function whereInside(l: CapitalLocation): string {
  const flag = l.flag ? flagLabel(l.flag) : "";
  // Corp hangar stock's nearest "container" is the corp office itself, which
  // only says what the division already does.
  if (l.flag && /^CorpSAG\d$/.test(l.flag)) return flag;
  if (l.container_name && flag) return `${flag} of ${l.container_name}`;
  if (l.container_name) return `in ${l.container_name}`;
  return flag;
}

function LocationLine({ loc, showQty }: { loc: CapitalLocation; showQty?: boolean }) {
  const inside = whereInside(loc);
  return (
    <span>
      {showQty && <span className="tabular-nums text-fg">{loc.qty.toLocaleString()} · </span>}
      <span className="text-fg-secondary">{loc.location_name}</span>
      {inside && <span className="text-warn-dim"> · {inside}</span>}
      {loc.character_name && <span className="text-fg-tertiary"> · {loc.character_name}</span>}
    </span>
  );
}

export function AdvisorTab() {
  const [pendingQuestion, setPendingQuestion] = useState<string | null>(null);
  return (
    <div className="grid h-full min-h-0 grid-cols-1 gap-4 p-4 xl:grid-cols-[minmax(0,1.25fr)_minmax(380px,1fr)]">
      <CapitalReviewPanel onAsk={setPendingQuestion} />
      <AdvisorChatPanel pendingQuestion={pendingQuestion} onPendingConsumed={() => setPendingQuestion(null)} />
    </div>
  );
}

// --- Capital review --------------------------------------------------------

function CapitalReviewPanel({ onAsk }: { onAsk: (question: string) => void }) {
  const { t } = useI18n();
  const { scope } = useCharacterScope();
  // Always the whole-account figure Home shows; the review below may cover one character.
  const netWorth = netWorthTotal(useNetWorth());
  const [data, setData] = useState<CapitalReviewResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [filter, setFilter] = useState<"act" | "all" | "kept">("all");
  const [hurdleInput, setHurdleInput] = useState(() => readLocal(ADVISOR_HURDLE_KEY));
  const [expanded, setExpanded] = useState<number | null>(null);

  const hurdle = useMemo(() => {
    const v = Number.parseFloat(hurdleInput);
    return Number.isFinite(v) && v > 0 && v <= 20 ? v : undefined;
  }, [hurdleInput]);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setData(await getCapitalReview(scope, hurdle));
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
    // hurdle deliberately not a dependency: it applies on Refresh, not per keystroke
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [scope]);

  useEffect(() => {
    void load();
  }, [load]);

  const applyHurdle = useCallback(() => {
    writeLocal(ADVISOR_HURDLE_KEY, hurdle ? String(hurdle) : "");
    setLoading(true);
    setError(null);
    getCapitalReview(scope, hurdle)
      .then(setData)
      .catch((e: unknown) => setError(e instanceof Error ? e.message : String(e)))
      .finally(() => setLoading(false));
  }, [hurdle, scope]);

  const rows = useMemo(() => {
    const all = data?.rows ?? [];
    if (filter === "act") return all.filter((r) => ACT_VERDICTS.has(r.verdict));
    if (filter === "kept") return all.filter((r) => r.kept_qty > 0 || (r.in_use_qty ?? 0) > 0);
    return all;
  }, [data, filter]);

  const s = data?.summary;
  const actCount = (data?.rows ?? []).filter((r) => ACT_VERDICTS.has(r.verdict)).length;
  const keptCount = (data?.rows ?? []).filter((r) => r.kept_qty > 0 || (r.in_use_qty ?? 0) > 0).length;
  const hurdleBasisLabel =
    s?.hurdle_basis === "measured"
      ? t("advisorHurdleMeasured")
      : s?.hurdle_basis === "override"
        ? t("advisorHurdleOverride")
        : t("advisorHurdleDefault");

  return (
    <div className="flex min-h-0 flex-col gap-4 overflow-y-auto">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold text-fg">{t("advisorCapitalTitle")}</h1>
          <p className="text-xs text-fg-secondary">{t("advisorCapitalSubtitle")}</p>
        </div>
        <div className="flex items-end gap-2">
          <label className="flex flex-col gap-1 text-xs text-fg-secondary">
            {t("advisorHurdleLabel")}
            <input
              type="number"
              min={0}
              max={20}
              step={0.05}
              value={hurdleInput}
              placeholder={s ? s.hurdle_pct_day.toFixed(2) : "0.25"}
              onChange={(e) => setHurdleInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") applyHurdle();
              }}
              className="h-8 w-24 rounded-md border border-eve-border bg-surface-2 px-2 text-sm text-fg tabular-nums"
            />
          </label>
          <Button size="sm" variant="secondary" onClick={applyHurdle} disabled={loading}>
            <RefreshCw className={cn("h-3.5 w-3.5", loading && "animate-spin")} />
            {t("advisorRefresh")}
          </Button>
        </div>
      </div>

      <PIAlphaAlert />
      {error && <Card className="text-sm text-loss">{error}</Card>}
      {loading && !data && <LoadingBlock label={t("advisorCapitalLoading")} />}

      {s && (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <Card>
              <Stat
                label={t("fhNetWorth")}
                value={netWorth == null ? "—" : `${formatIsk(netWorth)} ISK`}
                size="lg"
                sub={t("advisorTotalSub", { v: formatIsk(s.total_isk) })}
                breakdown={
                  <div className="space-y-1 text-xs">
                    <div>{t("advisorWallet")}: {formatIsk(s.wallet_isk)}</div>
                    <div>{t("advisorEscrow")}: {formatIsk(s.buy_order_isk)}</div>
                    <div>{t("advisorHoldings")}: {formatIsk(s.holdings_isk)}</div>
                    {s.kept_isk > 0 && <div>{t("advisorKeptTotal")}: {formatIsk(s.kept_isk)}</div>}
                    {(s.in_use_isk ?? 0) > 0 && <div>{t("advisorInUseTotal")}: {formatIsk(s.in_use_isk ?? 0)}</div>}
                    <div className="text-fg-tertiary">{t("advisorSellOrdersNote", { v: formatIsk(s.sell_order_isk) })}</div>
                  </div>
                }
              />
            </Card>
            <Card>
              <Stat
                label={t("advisorWallet")}
                value={`${formatIsk(s.wallet_isk)} ISK`}
                size="lg"
                sub={s.total_isk > 0 ? t("advisorPctOfTotal", { pct: Math.round((s.wallet_isk / s.total_isk) * 100) }) : undefined}
              />
            </Card>
            <Card>
              <Stat
                label={t("advisorCarryPerDay")}
                value={`${formatIsk(s.carry_isk_per_day)} ISK`}
                size="lg"
                tone={s.carry_isk_per_day > 0 ? "warn" : "default"}
                sub={t("advisorCarrySub", { rate: s.hurdle_pct_day.toFixed(2), basis: hurdleBasisLabel })}
                breakdown={<div className="text-xs">{t("advisorCarryExplain")}</div>}
              />
            </Card>
            <Card>
              <Stat
                label={t("advisorFreeable")}
                value={`${formatIsk(s.freeable_isk)} ISK`}
                size="lg"
                tone={s.freeable_isk > 0 ? "profit" : "default"}
                sub={t("advisorFreeableSub", { v: formatIsk(s.freeable_carry_isk_per_day) })}
                breakdown={
                  (s.long_hold_isk ?? 0) > 0 ? (
                    <div className="text-xs text-warn">
                      {t("advisorLongHoldNote", { v: formatIsk(s.long_hold_isk ?? 0) })}
                    </div>
                  ) : undefined
                }
              />
            </Card>
          </div>

          {(data?.warnings ?? []).map((w) => (
            <div key={w} className="rounded-md bg-warn/10 px-3 py-2 text-xs text-warn">
              {w}
            </div>
          ))}

          <Card
            title={t("advisorHoldingsTitle", { n: data?.rows.length ?? 0 })}
            action={
              <Segmented
                value={filter}
                onChange={setFilter}
                options={[
                  { value: "all", label: t("advisorFilterAll") },
                  { value: "act", label: t("advisorFilterAct", { n: actCount }) },
                  { value: "kept", label: t("advisorFilterKept", { n: keptCount }) },
                ]}
              />
            }
          >
            {rows.length === 0 ? (
              <p className="py-6 text-center text-sm text-fg-tertiary">
                {filter === "act" ? t("advisorNothingToAct") : filter === "kept" ? t("advisorNothingKept") : t("advisorNoHoldings")}
              </p>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="text-left text-xs text-fg-secondary">
                      <th className="py-2 pr-3 font-medium">{t("advisorColItem")}</th>
                      <th className="py-2 pr-3 text-right font-medium">{t("advisorColValue")}</th>
                      <th className="py-2 pr-3 text-right font-medium">{t("advisorColHeld")}</th>
                      <th className="py-2 pr-3 text-right font-medium">{t("advisorColCarry")}</th>
                      <th className="py-2 pr-3 text-right font-medium">{t("advisorColExit")}</th>
                      <th className="py-2 pr-3 text-right font-medium">{t("advisorColYear")}</th>
                      <th className="py-2 font-medium">{t("advisorColVerdict")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rows.map((r) => (
                      <HoldingRow
                        key={`${r.type_id}-${r.cost_basis}`}
                        row={r}
                        open={expanded === r.type_id}
                        onToggle={() => setExpanded((cur) => (cur === r.type_id ? null : r.type_id))}
                        onAsk={() => onAsk(t("advisorAskAboutItem", { item: r.type_name }))}
                        onSaved={() => void load()}
                      />
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Card>
        </>
      )}
    </div>
  );
}

function HoldingRow({
  row,
  open,
  onToggle,
  onAsk,
  onSaved,
}: {
  row: CapitalReviewRow;
  open: boolean;
  onToggle: () => void;
  onAsk: () => void;
  onSaved: () => void;
}) {
  const { t } = useI18n();
  const meta = VERDICT_META[row.verdict] ?? VERDICT_META.review;
  const unrealizedTone = row.unrealized_isk > 0 ? "text-profit" : row.unrealized_isk < 0 ? "text-loss" : "text-fg-tertiary";
  return (
    <>
      <tr className="cursor-pointer border-t border-eve-border/60 hover:bg-surface-2/50" onClick={onToggle}>
        <td className="py-2 pr-3">
          <div className="font-medium text-fg">{row.type_name}</div>
          <div className="text-xs text-fg-tertiary">
            × {row.qty.toLocaleString()}
            {row.kept_qty > 0 && row.kept_qty < row.qty && (
              <span className="text-eve-accent"> · {t("advisorKeepingN", { n: row.kept_qty })}</span>
            )}
            {(row.in_use_qty ?? 0) > 0 && (
              <span className="text-eve-accent"> · {t("advisorInUseN", { n: row.in_use_qty ?? 0 })}</span>
            )}
            {row.listed_qty > 0 && <span className="text-info"> · {t("advisorOnMarketN", { n: row.listed_qty })}</span>}
          </div>
          {row.locations && row.locations.length > 0 && (
            <div className="flex items-center gap-1 text-xs">
              <MapPin className="h-3 w-3 shrink-0 text-fg-tertiary" />
              <span className="truncate">
                <LocationLine loc={row.locations[0]} />
                {row.locations.length > 1 && (
                  <span className="text-fg-tertiary"> {t("advisorMoreLocations", { n: row.locations.length - 1 })}</span>
                )}
              </span>
            </div>
          )}
        </td>
        <td className="py-2 pr-3 text-right tabular-nums">
          <div>{formatIsk(row.value_now_isk)}</div>
          {(row.untracked_qty ?? 0) >= row.qty ? (
            <div className="text-xs text-fg-tertiary">{t("advisorNoCostBasis")}</div>
          ) : (
            <div className={cn("text-xs", unrealizedTone)}>
              {row.unrealized_isk > 0 ? "+" : ""}
              {formatIsk(row.unrealized_isk)}
            </div>
          )}
        </td>
        <td className="py-2 pr-3 text-right tabular-nums">
          {(row.untracked_qty ?? 0) >= row.qty ? "—" : t("advisorDays", { n: row.days_held })}
        </td>
        <td className="py-2 pr-3 text-right tabular-nums">
          <div>{formatIsk(row.carry_isk_per_day)}</div>
          <div className="text-xs text-fg-tertiary">{t("advisorSoFar", { v: formatIsk(row.carry_so_far_isk) })}</div>
        </td>
        <td className={cn("py-2 pr-3 text-right tabular-nums", row.illiquid && "text-warn")}>
          {row.days_to_exit < 0 ? "—" : row.days_to_exit < 1 ? "<1d" : t("advisorDays", { n: Math.ceil(row.days_to_exit) })}
        </td>
        <td className="py-2 pr-3 text-right tabular-nums">
          {row.history_basis === "history" ? (
            <>
              <div>{t("advisorPercentile", { p: Math.round(row.price_percentile) })}</div>
              <div className={cn("text-xs", row.declining ? "text-loss" : "text-fg-tertiary")}>
                {row.trend_pct_day > 0 ? "+" : ""}
                {row.trend_pct_day.toFixed(2)}%/d
              </div>
            </>
          ) : (
            <span className="text-fg-tertiary">—</span>
          )}
        </td>
        <td className="py-2">
          <Badge tone={meta.tone}>{t(meta.key)}</Badge>
          {row.long_hold && (
            <div className="mt-0.5 text-xs text-warn">
              {t("advisorLongHold")} · {t("advisorDays", { n: Math.round(row.wait_days) })}
            </div>
          )}
        </td>
      </tr>
      {open && (
        <tr className="bg-surface-2/40">
          <td colSpan={7} className="px-3 pb-3 pt-1">
            <p className="text-sm text-fg">{row.reason}</p>
            {row.locations && row.locations.length > 0 && (
              <div className="mt-2 space-y-0.5 text-xs">
                <div className="text-fg-tertiary">{t("advisorWhereTitle")}</div>
                {row.locations.map((l, i) => (
                  <div key={`${l.location_name}-${l.container_name ?? ""}-${l.flag ?? ""}-${i}`}>
                    <LocationLine loc={l} showQty />
                  </div>
                ))}
                {row.listed_qty > 0 && (
                  <div className="text-info">{t("advisorListedLine", { n: row.listed_qty })}</div>
                )}
                {(row.untracked_qty ?? 0) > 0 && (
                  <div className="text-fg-tertiary">{t("advisorUntrackedLine", { n: row.untracked_qty ?? 0 })}</div>
                )}
              </div>
            )}
            {(row.in_use_qty ?? 0) > 0 && (
              <div className="mt-2 text-xs text-eve-accent">{t("advisorInUseLine", { n: row.in_use_qty ?? 0 })}</div>
            )}
            <div className="mt-2 grid grid-cols-2 gap-x-6 gap-y-1 text-xs text-fg-secondary sm:grid-cols-4">
              <Fact label={t("advisorFactCost")} value={formatIsk(row.cost_basis)} />
              <Fact label={t("advisorFactPrice")} value={formatIsk(row.market_price)} />
              {row.history_basis === "history" && (
                <>
                  <Fact label={t("advisorFactYearRange")} value={`${formatIsk(row.year_low_price)} – ${formatIsk(row.year_high_price)}`} />
                  <Fact label={t("advisorFactMedian")} value={formatIsk(row.year_median_price)} />
                  <Fact label={t("advisorFactVolume")} value={row.avg_daily_volume.toLocaleString(undefined, { maximumFractionDigits: 1 })} />
                  <Fact
                    label={t("advisorFactRecovery")}
                    value={
                      row.recovery_episodes > 0
                        ? t("advisorFactRecoveryValue", { n: row.recovery_episodes, d: Math.round(row.recovery_median_days) })
                        : "—"
                    }
                  />
                </>
              )}
              {row.expected_basis !== "none" && (
                <>
                  <Fact label={t("advisorFactUpside")} value={formatIsk(row.upside_isk)} />
                  {row.climb_basis === "history" && (
                    <Fact
                      label={t("advisorFactChance")}
                      value={t("advisorFactChanceValue", { pct: Math.round(row.climb_chance_pct) })}
                    />
                  )}
                  {row.wait_days > 0 && (
                    <>
                      <Fact label={t("advisorFactWait")} value={t("advisorDays", { n: Math.round(row.wait_days) })} />
                      <Fact label={t("advisorFactHoldValue")} value={formatIsk(row.hold_value_isk)} />
                    </>
                  )}
                  {row.break_even_days > 0 && (
                    <Fact
                      label={t("advisorFactBreakEven")}
                      value={t("advisorDays", { n: Math.round(row.break_even_days) })}
                    />
                  )}
                </>
              )}
            </div>
            <div className="mt-3 flex flex-wrap items-end justify-between gap-3">
              <KeepEditor row={row} onSaved={onSaved} />
              {row.verdict !== "kept" && (
                <Button size="sm" variant="ghost" onClick={onAsk}>
                  <MessageSquare className="h-3.5 w-3.5" />
                  {t("advisorAskButton")}
                </Button>
              )}
            </div>
          </td>
        </tr>
      )}
    </>
  );
}

/**
 * Keep units back from the review: the ships you fly, stock on its way to a
 * hub. Writes the same per-item reserve Positions uses, so Positions, the
 * Checklist and the order desk all stop suggesting a sale too.
 */
function KeepEditor({ row, onSaved }: { row: CapitalReviewRow; onSaved: () => void }) {
  const { t } = useI18n();
  const [qty, setQty] = useState(String(row.kept_qty));
  const [note, setNote] = useState(row.kept_note ?? "");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // The reserve is a holding rule over stock; units in use are already off
  // the market and are not the user's to keep or release here.
  const keepable = row.qty - (row.in_use_qty ?? 0);
  const save = async (keep: number) => {
    const n = Math.max(0, Math.min(keepable, Math.floor(keep)));
    setSaving(true);
    setError(null);
    try {
      await setHoldingRule(row.type_id, { reserved_qty: n, note: n > 0 ? note.trim() : "" });
      onSaved();
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };
  const parsed = Number.parseInt(qty, 10);
  const valid = Number.isFinite(parsed) && parsed >= 0 && parsed <= keepable;
  if (keepable <= 0) return null;

  return (
    <div className="flex flex-wrap items-end gap-2 text-xs" onClick={(e) => e.stopPropagation()}>
      <label className="flex flex-col gap-1 text-fg-secondary">
        {t("advisorKeepLabel", { n: keepable })}
        <input
          type="number"
          min={0}
          max={keepable}
          value={qty}
          onChange={(e) => setQty(e.target.value)}
          className="h-7 w-20 rounded-md border border-eve-border bg-surface-2 px-2 text-sm text-fg tabular-nums"
        />
      </label>
      <label className="flex flex-col gap-1 text-fg-secondary">
        {t("advisorKeepNoteLabel")}
        <input
          value={note}
          placeholder={t("advisorKeepNotePlaceholder")}
          onChange={(e) => setNote(e.target.value)}
          className="h-7 w-56 rounded-md border border-eve-border bg-surface-2 px-2 text-sm text-fg"
        />
      </label>
      <Button size="sm" variant="secondary" disabled={saving || !valid} onClick={() => void save(parsed)}>
        {t("advisorKeepSave")}
      </Button>
      {row.kept_qty < keepable && (
        <Button size="sm" variant="ghost" disabled={saving} onClick={() => void save(keepable)}>
          {t("advisorKeepAll")}
        </Button>
      )}
      {row.kept_qty > 0 && (
        <Button size="sm" variant="ghost" disabled={saving} onClick={() => void save(0)}>
          {t("advisorKeepNone")}
        </Button>
      )}
      {error && <span className="text-loss">{error}</span>}
    </div>
  );
}

function Fact({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div>
      <span className="text-fg-tertiary">{label}: </span>
      <span className="tabular-nums text-fg">{value}</span>
    </div>
  );
}

// --- Chat ------------------------------------------------------------------

const SUGGESTIONS: TranslationKey[] = [
  "advisorSuggestTiedUp",
  "advisorSuggestIdle",
  "advisorSuggestDips",
  "advisorSuggestOrders",
];

function AdvisorChatPanel({
  pendingQuestion,
  onPendingConsumed,
}: {
  pendingQuestion: string | null;
  onPendingConsumed: () => void;
}) {
  const { t } = useI18n();
  const { scope } = useCharacterScope();
  const [messages, setMessages] = useState<ChatMessage[]>(loadChat);
  const [input, setInput] = useState("");
  const [running, setRunning] = useState(false);
  const [liveTools, setLiveTools] = useState<AdvisorToolEvent[]>([]);
  const [modelOverride, setModelOverride] = useState(() => readLocal(ADVISOR_MODEL_KEY));
  const abortRef = useRef<AbortController | null>(null);
  const bottomRef = useRef<HTMLDivElement | null>(null);
  const [settingsVersion, setSettingsVersion] = useState(0);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [connectOpen, setConnectOpen] = useState(false);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const settings = useMemo(() => loadSharedAIProviderSettings(), [settingsVersion]);
  const model = modelOverride.trim() || settings.model;
  const configured = settings.local ? !!settings.baseUrl : !!settings.apiKey || settings.hasServerKey;
  useEffect(() => {
    void syncAIServerKeys().then(() => setSettingsVersion((v) => v + 1));
  }, []);

  useEffect(() => {
    try {
      window.sessionStorage.setItem(ADVISOR_CHAT_KEY, JSON.stringify(messages.slice(-40)));
    } catch {
      // ignore
    }
  }, [messages]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ block: "end" });
  }, [messages, liveTools]);

  const send = useCallback(
    async (text: string) => {
      const question = text.trim();
      if (!question || running) return;
      const history = messages
        .filter((m) => !m.error)
        .map((m) => ({ role: m.role, content: m.content }));
      setMessages((prev) => [...prev, { role: "user", content: question }]);
      setInput("");
      setRunning(true);
      setLiveTools([]);
      const controller = new AbortController();
      abortRef.current = controller;
      const tools: AdvisorToolEvent[] = [];
      try {
        const answer = await advisorChat(
          {
            provider: settings.provider,
            base_url: settings.baseUrl,
            api_key: settings.apiKey,
            model,
            temperature: Math.min(settings.temperature, 0.7),
            max_tokens: Math.max(settings.maxTokens, 1500),
            user_message: question,
            history,
            ...(scope === "all" ? { all_scope: true } : { character_id: scope }),
          },
          (ev) => {
            tools.push(ev);
            setLiveTools([...tools]);
          },
          controller.signal,
        );
        setMessages((prev) => [...prev, { role: "assistant", content: answer.content, tools, model: answer.model }]);
      } catch (e: unknown) {
        const aborted = e instanceof DOMException && e.name === "AbortError";
        setMessages((prev) => [
          ...prev,
          {
            role: "assistant",
            content: aborted ? t("advisorStopped") : e instanceof Error ? e.message : String(e),
            tools,
            error: true,
          },
        ]);
      } finally {
        setRunning(false);
        setLiveTools([]);
        abortRef.current = null;
      }
    },
    [messages, model, running, scope, settings, t],
  );

  useEffect(() => {
    if (pendingQuestion && !running && configured) {
      onPendingConsumed();
      void send(pendingQuestion);
    }
  }, [pendingQuestion, running, configured, onPendingConsumed, send]);

  return (
    <Card className="flex min-h-[520px] flex-col xl:h-full xl:min-h-0">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="text-sm font-semibold text-fg">{t("advisorChatTitle")}</h2>
          <p className="text-xs text-fg-tertiary">
            {settings.providerLabel} · <span className="font-mono">{model || t("advisorModelPlaceholder")}</span>
          </p>
        </div>
        <div className="flex items-center gap-1">
          {messages.length > 0 && (
            <Button size="sm" variant="ghost" onClick={() => setMessages([])} disabled={running}>
              {t("advisorClear")}
            </Button>
          )}
          <Button size="sm" variant="ghost" onClick={() => setConnectOpen(true)} title={t("advisorConnectTitle")}>
            <Plug className="h-4 w-4" />
          </Button>
          <Button size="sm" variant="ghost" onClick={() => setSettingsOpen(true)} disabled={running} title={t("advisorSettingsTitle")}>
            <Settings className="h-4 w-4" />
          </Button>
        </div>
      </div>
      <ConnectAgentDialog open={connectOpen} onClose={() => setConnectOpen(false)} />
      <AdvisorSettingsDialog
        open={settingsOpen}
        onOpenChange={setSettingsOpen}
        model={modelOverride}
        onSaved={(nextModel) => {
          setModelOverride(nextModel);
          writeLocal(ADVISOR_MODEL_KEY, nextModel);
          setSettingsVersion((v) => v + 1);
        }}
      />

      <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
        {!configured && (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-md bg-warn/10 px-3 py-2 text-sm text-warn">
            <span>{t("advisorNotConfigured")}</span>
            <Button size="sm" variant="secondary" onClick={() => setSettingsOpen(true)}>
              {t("advisorOpenSettings")}
            </Button>
          </div>
        )}
        {messages.length === 0 && configured && (
          <div className="space-y-2">
            <p className="text-sm text-fg-secondary">{t("advisorIntro")}</p>
            <div className="flex flex-wrap gap-2">
              {SUGGESTIONS.map((key) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => void send(t(key))}
                  className="rounded-full border border-eve-border px-3 py-1 text-xs text-fg-secondary transition-colors hover:border-eve-accent hover:text-fg"
                >
                  {t(key)}
                </button>
              ))}
            </div>
          </div>
        )}
        {messages.map((m, i) => (
          <ChatBubble key={i} message={m} />
        ))}
        {running && (
          <div className="space-y-1">
            <ToolTrail tools={liveTools} />
            <LoadingBlock label={liveTools.length ? t("advisorThinking") : t("advisorStarting")} size="sm" className="justify-start py-1" />
          </div>
        )}
        <div ref={bottomRef} />
      </div>

      <form
        className="mt-3 flex items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          void send(input);
        }}
      >
        <textarea
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              void send(input);
            }
          }}
          rows={2}
          disabled={!configured}
          placeholder={t("advisorInputPlaceholder")}
          className="min-h-[44px] flex-1 resize-none rounded-md border border-eve-border bg-surface-2 px-3 py-2 text-sm text-fg focus:border-eve-accent focus:outline-none"
        />
        {running ? (
          <Button type="button" variant="secondary" onClick={() => abortRef.current?.abort()}>
            <Square className="h-4 w-4" />
          </Button>
        ) : (
          <Button type="submit" variant="primary" disabled={!configured || !input.trim()}>
            <Send className="h-4 w-4" />
          </Button>
        )}
      </form>
    </Card>
  );
}

function ChatBubble({ message }: { message: ChatMessage }) {
  if (message.role === "user") {
    return (
      <div className="ml-8 rounded-lg bg-eve-accent/10 px-3 py-2 text-sm text-fg whitespace-pre-wrap">{message.content}</div>
    );
  }
  return (
    <div className="space-y-1">
      {message.tools && message.tools.length > 0 && <ToolTrail tools={message.tools} />}
      <div className={cn("text-sm leading-relaxed", message.error ? "text-loss" : "text-fg")}>
        {message.error ? message.content : renderMarkdownToNodes(message.content)}
      </div>
      {message.model && <div className="text-[11px] text-fg-tertiary">{message.model}</div>}
    </div>
  );
}

function ToolTrail({ tools }: { tools: AdvisorToolEvent[] }) {
  if (tools.length === 0) return null;
  return (
    <ul className="space-y-0.5">
      {tools.map((tool, i) => (
        <li key={i} className="flex items-start gap-1.5 text-xs text-fg-tertiary">
          <Wrench className="mt-0.5 h-3 w-3 shrink-0" />
          <span>
            <span className="font-mono text-fg-secondary">{tool.name}</span>
            {tool.args ? <span className="font-mono"> {tool.args}</span> : null} — {tool.summary}
          </span>
        </li>
      ))}
    </ul>
  );
}

// --- Settings --------------------------------------------------------------

/**
 * Provider, address and key are shared with the Station AI assistant (one key
 * to manage); the model is the advisor's own, because the assistant runs fine
 * on a small model and the advisor's tool calling does not.
 */
function AdvisorSettingsDialog({
  open,
  onOpenChange,
  model,
  onSaved,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  model: string;
  onSaved: (model: string) => void;
}) {
  const { t } = useI18n();
  // Re-read on each open: the Station AI editor may have changed them.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const initial = useMemo(() => loadSharedAIProviderSettings(), [open]);
  const [provider, setProvider] = useState(initial.provider);
  const [baseUrl, setBaseUrl] = useState(initial.baseUrl);
  const [apiKey, setApiKey] = useState(initial.apiKey);
  const [modelInput, setModelInput] = useState(model || initial.model);
  const [models, setModels] = useState<string[]>([]);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; text: string } | null>(null);
  const [typeModel, setTypeModel] = useState(false);
  const loadSeq = useRef(0);

  useEffect(() => {
    if (!open) return;
    setProvider(initial.provider);
    setBaseUrl(initial.baseUrl);
    setApiKey(initial.apiKey);
    setModelInput(model || initial.model);
    setModels([]);
    setTestResult(null);
    setTypeModel(false);
  }, [open, initial, model]);

  const changeProvider = (id: string) => {
    const next = SHARED_AI_PROVIDERS.find((p) => p.id === id) ?? SHARED_AI_PROVIDERS[0];
    setProvider(next.id);
    setBaseUrl(sharedAIBaseUrlFor(next.id));
    setModels([]);
    setTestResult(null);
  };

  // Ask the provider which models it serves. A newer request supersedes an
  // older one, so a slow reply for a half-typed address never wins.
  const loadModels = useCallback(
    async (quiet: boolean) => {
      const seq = ++loadSeq.current;
      setTesting(true);
      if (!quiet) setTestResult(null);
      try {
        const res = await listStationAIModels({ provider, base_url: baseUrl.trim(), api_key: apiKey.trim() });
        if (seq !== loadSeq.current) return;
        const list = [...res.models].sort((a, b) => a.localeCompare(b, undefined, { sensitivity: "base" }));
        setModels(list);
        // Snap a hand-typed name onto the server's spelling (names are case-sensitive).
        setModelInput((cur) => {
          const want = cur.trim();
          if (!want || list.includes(want)) return cur;
          return list.find((m) => m.toLowerCase() === want.toLowerCase()) ?? cur;
        });
        setTestResult({ ok: true, text: t("advisorSettingsModelsFound", { n: list.length }) });
      } catch (e: unknown) {
        if (seq !== loadSeq.current) return;
        setModels([]);
        setTestResult({ ok: false, text: e instanceof Error ? e.message : String(e) });
      } finally {
        if (seq === loadSeq.current) setTesting(false);
      }
    },
    [provider, baseUrl, apiKey, t],
  );

  const option = SHARED_AI_PROVIDERS.find((p) => p.id === provider) ?? SHARED_AI_PROVIDERS[0];
  const canLoad = option.local ? baseUrl.trim() !== "" : apiKey.trim() !== "" || aiProviderHasServerKey(provider);

  // Load the list on open and whenever the address or key settles.
  useEffect(() => {
    if (!open || !canLoad) return;
    const timer = setTimeout(() => void loadModels(true), 600);
    return () => clearTimeout(timer);
  }, [open, canLoad, loadModels]);

  const test = () => void loadModels(false);

  const save = () => {
    saveSharedAIProviderSettings({ provider, baseUrl, apiKey });
    onSaved(modelInput.trim());
    onOpenChange(false);
  };

  const inputClass =
    "h-8 w-full rounded-md border border-eve-border bg-surface-2 px-2 text-sm text-fg focus:border-eve-accent focus:outline-none";

  return (
    <Modal open={open} onClose={() => onOpenChange(false)} title={t("advisorSettingsTitle")} width="max-w-lg">
        <div className="space-y-3 p-4 text-sm">
          <label className="block space-y-1">
            <span className="text-xs text-fg-secondary">{t("advisorSettingsProvider")}</span>
            <select value={provider} onChange={(e) => changeProvider(e.target.value)} className={inputClass}>
              {SHARED_AI_PROVIDERS.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.label}
                </option>
              ))}
            </select>
          </label>
          {option.local ? (
            <label className="block space-y-1">
              <span className="text-xs text-fg-secondary">{t("advisorSettingsBaseUrl")}</span>
              <input
                value={baseUrl}
                placeholder={option.defaultBaseUrl || "http://192.168.1.10:1234/v1"}
                onChange={(e) => setBaseUrl(e.target.value)}
                className={inputClass}
              />
              <span className="block text-xs text-fg-tertiary">{t("advisorSettingsLocalHint")}</span>
            </label>
          ) : (
            <label className="block space-y-1">
              <span className="text-xs text-fg-secondary">{t("advisorSettingsApiKey")}</span>
              <input type="password" value={apiKey} onChange={(e) => setApiKey(e.target.value)} className={inputClass} autoComplete="off" placeholder={aiProviderHasServerKey(provider) ? t("aiApiKeySavedPlaceholder") : undefined} />
              <span className="block text-xs text-fg-tertiary">{t("advisorSettingsKeyHint")}</span>
            </label>
          )}
          <label className="block space-y-1">
            <span className="text-xs text-fg-secondary">{t("advisorSettingsModel")}</span>
            {models.length > 0 && !typeModel ? (
              <select value={modelInput} onChange={(e) => setModelInput(e.target.value)} className={inputClass}>
                <option value="">{t("advisorSettingsChooseModel")}</option>
                {modelInput.trim() !== "" && !models.includes(modelInput) && (
                  <option value={modelInput}>{t("advisorSettingsNotOnServer", { model: modelInput })}</option>
                )}
                {models.map((m) => (
                  <option key={m} value={m}>
                    {m}
                  </option>
                ))}
              </select>
            ) : (
              <input
                value={modelInput}
                placeholder={option.local ? "qwen3-30b-a3b" : "anthropic/claude-sonnet-4"}
                onChange={(e) => setModelInput(e.target.value)}
                className={inputClass}
              />
            )}
            {models.length > 0 && (
              <button
                type="button"
                onClick={() => setTypeModel((v) => !v)}
                className="text-xs text-eve-accent hover:underline"
              >
                {typeModel ? t("advisorSettingsPickFromList") : t("advisorSettingsTypeName")}
              </button>
            )}
            <span className="block text-xs text-fg-tertiary">{t("advisorSettingsModelHint")}</span>
          </label>
          {testResult && (
            <div className={cn("rounded-md px-3 py-2 text-xs", testResult.ok ? "bg-profit/10 text-profit" : "bg-loss/10 text-loss")}>
              {testResult.text}
            </div>
          )}
          <div className="flex justify-between gap-2 pt-1">
            <Button variant="secondary" size="sm" onClick={test} disabled={testing || !canLoad}>
              {testing ? t("advisorSettingsTesting") : t("advisorSettingsTest")}
            </Button>
            <Button variant="primary" size="sm" onClick={save} disabled={!modelInput.trim()}>
              {t("advisorSettingsSave")}
            </Button>
          </div>
        </div>
    </Modal>
  );
}

// ConnectAgentDialog creates the access tokens an outside agent (Claude Code)
// uses to call this install's /api/mcp endpoint, and shows the one command that
// registers it. A token's secret is only ever shown right after creation.
function ConnectAgentDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useI18n();
  const [tokens, setTokens] = useState<AccessToken[]>([]);
  const [name, setName] = useState("Claude Code");
  const [secret, setSecret] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);

  const endpoint = `${window.location.origin}/api/mcp`;
  const command = secret
    ? `claude mcp add --transport http --scope user eve-flipper ${endpoint} --header "Authorization: Bearer ${secret}"`
    : "";

  const reload = useCallback(async () => {
    try {
      setTokens(await listAccessTokens());
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => {
    if (!open) return;
    setSecret("");
    setError("");
    setCopied(false);
    void reload();
  }, [open, reload]);

  // Creating a token needs an EVE sign-in to confirm it, in a window of its
  // own: a script in this page cannot press Authorize on EVE's login page.
  // The dialog then polls until the confirmed token is ready to collect.
  const [confirming, setConfirming] = useState(false);
  const create = async () => {
    setBusy(true);
    setError("");
    try {
      const runtime = (window as unknown as { runtime?: { BrowserOpenURL?: (url: string) => void } }).runtime;
      const desktop = typeof runtime?.BrowserOpenURL === "function";
      const { confirm_url } = await startAccessTokenCreation(name.trim() || "Claude Code", desktop);
      if (desktop) runtime!.BrowserOpenURL!(confirm_url);
      else window.open(confirm_url, "_blank", "noopener");
      setConfirming(true);
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    if (!open || !confirming) return;
    let stopped = false;
    const started = Date.now();
    const poll = async () => {
      if (stopped) return;
      if (Date.now() - started > 10 * 60_000) {
        setConfirming(false);
        setError(t("advisorConnectConfirmExpired"));
        return;
      }
      try {
        const res = await takePendingAccessToken();
        if (stopped) return;
        if (res.ready && res.secret) {
          setSecret(res.secret);
          setCopied(false);
          setConfirming(false);
          await reload();
          return;
        }
      } catch {
        // keep polling
      }
      timer = setTimeout(poll, 2000);
    };
    let timer = setTimeout(poll, 2000);
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [open, confirming, reload, t]);

  useEffect(() => {
    if (!open) setConfirming(false);
  }, [open]);

  const revoke = async (id: string) => {
    setError("");
    try {
      await deleteAccessToken(id);
      await reload();
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(command);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };

  const inputClass =
    "h-8 w-full rounded-md border border-eve-border bg-surface-2 px-2 text-sm text-fg focus:border-eve-accent focus:outline-none";

  return (
    <Modal open={open} onClose={onClose} title={t("advisorConnectTitle")} width="max-w-2xl">
      <div className="space-y-4 p-4 text-sm">
        <p className="text-fg-secondary">{t("advisorConnectIntro")}</p>

        {secret ? (
          <div className="space-y-2 rounded-md border border-eve-accent/40 bg-eve-accent/5 p-3">
            <div className="text-xs font-medium text-fg">{t("advisorConnectRunThis")}</div>
            <pre className="whitespace-pre-wrap break-all rounded bg-surface-2 p-2 font-mono text-xs text-fg">{command}</pre>
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs text-warn">{t("advisorConnectShownOnce")}</span>
              <Button size="sm" variant="secondary" onClick={() => void copy()}>
                <Copy className="mr-1 h-3.5 w-3.5" />
                {copied ? t("advisorConnectCopied") : t("advisorConnectCopy")}
              </Button>
            </div>
            <p className="text-xs text-fg-tertiary">{t("advisorConnectAfter")}</p>
          </div>
        ) : (
          <div className="flex items-end gap-2">
            <label className="block flex-1 space-y-1">
              <span className="text-xs text-fg-secondary">{t("advisorConnectName")}</span>
              <input value={name} onChange={(e) => setName(e.target.value)} className={inputClass} maxLength={80} />
            </label>
            <Button size="sm" variant="primary" onClick={() => void create()} disabled={busy || confirming}>
              {t("advisorConnectCreate")}
            </Button>
          </div>
        )}
        {confirming && !secret && (
          <div className="rounded-md border border-eve-border bg-surface-2 px-3 py-2 text-xs text-fg-secondary">
            {t("advisorConnectConfirming")}
          </div>
        )}

        <div className="text-xs text-fg-tertiary">
          {t("advisorConnectEndpoint")} <span className="font-mono text-fg-secondary">{endpoint}</span>
          {" · "}
          {t("advisorConnectLanHint")}
        </div>

        {error && <div className="rounded-md bg-loss/10 px-3 py-2 text-xs text-loss">{error}</div>}

        <div className="space-y-1">
          <div className="text-xs font-medium text-fg-secondary">{t("advisorConnectTokens")}</div>
          {tokens.length === 0 ? (
            <div className="text-xs text-fg-tertiary">{t("advisorConnectNoTokens")}</div>
          ) : (
            <ul className="divide-y divide-eve-border rounded-md border border-eve-border">
              {tokens.map((tok) => (
                <li key={tok.id} className="flex items-center justify-between gap-2 px-3 py-2">
                  <div className="min-w-0">
                    <div className="truncate text-fg">{tok.name || "—"}</div>
                    <div className="text-xs text-fg-tertiary">
                      <span className="font-mono">{tok.prefix}…</span>
                      {" · "}
                      {t("advisorConnectCreated", { date: tok.created_at.slice(0, 10) })}
                      {" · "}
                      {tok.last_used_at
                        ? t("advisorConnectLastUsed", { date: tok.last_used_at.replace("T", " ").slice(0, 16) })
                        : t("advisorConnectNeverUsed")}
                    </div>
                  </div>
                  <Button size="sm" variant="ghost" onClick={() => void revoke(tok.id)} title={t("advisorConnectRevoke")}>
                    <Trash2 className="h-4 w-4" />
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </Modal>
  );
}
