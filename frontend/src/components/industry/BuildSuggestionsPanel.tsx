import { Fragment, useMemo, useRef, useState } from "react";
import { ChevronDown, ChevronRight, Loader2 } from "lucide-react";
import { useGlobalToast } from "@/components/Toast";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Segmented } from "@/components/ui/stat";
import { TypeIcon } from "@/components/ui/TypeIcon";
import { SuggestField, SuggestHeader, loadSuggestSettings, saveSuggestSettings } from "@/components/suggest/SuggestHeader";
import { useAdvisorRun } from "@/components/suggest/useAdvisorRun";
import { formatISK, formatNumber } from "@/lib/format";
import { useI18n, type TranslationKey } from "@/lib/i18n";
import { commitBatchToProject, type ScannerAnalysisContext } from "@/lib/industryBatchCommit";
import type { JobSplitLimits } from "@/lib/industryPlanPatch";
import { loadScannerPricingLocation } from "@/lib/industryScannerSettings";
import type { BuildSuggestion, BuildSuggestResult, BuildSuggestRequest, BuildSourcing, ProfitableScanRow } from "@/lib/types";
import { useIndustrySharedPrefs } from "@/lib/useIndustrySharedPrefs";

/**
 * Industry → Find blueprints → Suggested for you.
 *
 * The scanner ranks blueprints; this ranks whole batches: how many to build,
 * what is already in the hangar, and whether the rest is cheaper nearby or at
 * the hub. The maths is all in internal/engine/build_suggest.go.
 */

const SETTINGS_KEY = "eve-settings:build-suggest";
const DEFAULTS = {
  copies: true,
  corp: true,
  invention: true,
  reactions: false,
  nearJumps: 8,
  maxCapitalM: 3000,
  sellDays: 30,
  haul: 1,
};
type Settings = typeof DEFAULTS;
type SortKey = "best" | "cash" | "owned";

const SOURCE_LABEL: Record<BuildSourcing["source"], TranslationKey> = {
  stock: "buildSugSourceStock",
  near: "buildSugSourceNear",
  hub: "buildSugSourceHub",
};

function sortRows(rows: BuildSuggestion[], sort: SortKey): BuildSuggestion[] {
  if (sort === "best") return rows;
  return [...rows].sort((a, b) =>
    sort === "cash" ? a.cash_needed - b.cash_needed : b.owned_pct - a.owned_pct || b.profit_per_day - a.profit_per_day,
  );
}

interface Props {
  isLoggedIn: boolean;
  ownedBlueprints?: ScannerAnalysisContext["ownedBlueprints"];
  jobSplit?: JobSplitLimits;
  /** Opens the scanner, where the build system, fees and rigs are set. */
  onChangeSettings: () => void;
  onProjectCreated: (projectID: number) => void;
}

export function BuildSuggestionsPanel({ isLoggedIn, ownedBlueprints, jobSplit, onChangeSettings, onProjectCreated }: Props) {
  const { t } = useI18n();
  const { addToast } = useGlobalToast();
  const [prefs] = useIndustrySharedPrefs();
  const [settings, setSettings] = useState<Settings>(() => loadSuggestSettings(SETTINGS_KEY, DEFAULTS));
  const [sort, setSort] = useState<SortKey>("best");
  const [open, setOpen] = useState<string | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [runs, setRuns] = useState<Map<string, number>>(new Map());
  const [batchName, setBatchName] = useState("");
  const [committing, setCommitting] = useState(false);
  const [commitProgress, setCommitProgress] = useState("");
  const [commitError, setCommitError] = useState<string | null>(null);
  const commitRef = useRef<AbortController | null>(null);
  const sweep = useAdvisorRun<BuildSuggestResult>("builds", isLoggedIn);
  const { result } = sweep;

  const set = <K extends keyof Settings>(key: K, value: Settings[K]) =>
    setSettings((prev) => {
      const next = { ...prev, [key]: value };
      saveSuggestSettings(SETTINGS_KEY, next);
      return next;
    });

  const rows = useMemo(() => sortRows(result?.rows ?? [], sort), [result, sort]);
  const picked = rows.filter((r) => selected.has(r.key));

  const start = () => {
    const pricing = loadScannerPricingLocation();
    const req: BuildSuggestRequest = {
      scan: {
        scope: "all",
        default_bpc_runs: 1,
        include_corp_blueprints: settings.corp,
        build_system_name: prefs.buildSystem,
        pricing_system_name: pricing.pricingSystem,
        pricing_station_id: pricing.pricingStationID,
        facility_tax: prefs.facilityTax,
        structure_bonus: prefs.structureBonus,
        broker_fee: prefs.brokerFee,
        sales_tax_percent: prefs.salesTaxPercent,
        runs_per_job: 1,
        max_depth: 10,
        blueprint_filter: settings.copies ? "both" : "bpo",
        include_t2_invention: settings.invention,
        include_t3_invention: settings.invention,
        include_reactions: settings.reactions,
        skip_reactions: prefs.skipReactions || !settings.reactions,
        structure_rig_type_ids: prefs.structureRigTypeIDs,
        structure_type_id: prefs.structureTypeID,
        structure_job_cost_reduction: prefs.structureJobCostReduction,
        revenue_model: prefs.revenueModel,
        cost_model: prefs.costModel,
      },
      near_jumps: settings.nearJumps,
      max_capital: settings.maxCapitalM * 1e6,
      sell_days: settings.sellDays,
      haul_isk_per_m3_jump: settings.haul,
    };
    setSelected(new Set());
    setRuns(new Map());
    setOpen(null);
    void sweep.run(req);
  };

  const createBatch = async () => {
    if (picked.length === 0) return;
    const keyOf = new Map<ProfitableScanRow, string>(picked.map((r) => [r.scan, r.key]));
    const controller = new AbortController();
    commitRef.current = controller;
    setCommitting(true);
    setCommitError(null);
    try {
      const res = await commitBatchToProject({
        rows: picked.map((r) => r.scan),
        runsByKey: new Map(picked.map((r) => [r.key, runs.get(r.key) ?? r.runs])),
        rowKeyFor: (row) => keyOf.get(row) ?? `${row.blueprint_type_id}-${row.product_type_id}`,
        defaultRunsPerJob: 1,
        context: {
          systemName: prefs.buildSystem,
          stationID: prefs.buildStationID,
          facilityTax: prefs.facilityTax,
          structureBonus: prefs.structureBonus,
          brokerFee: prefs.brokerFee,
          salesTaxPercent: prefs.salesTaxPercent,
          decryptorKey: prefs.decryptor,
          decryptorCost: prefs.decryptorCost,
          buildMode: prefs.buildMode,
          maxDepth: 10,
          skipReactions: prefs.skipReactions || !settings.reactions,
          structureRigTypeIDs: prefs.structureRigTypeIDs,
          structureTypeID: prefs.structureTypeID,
          structureJobCostReduction: prefs.structureJobCostReduction,
          revenueModel: prefs.revenueModel,
          costModel: prefs.costModel,
          ownedBlueprints,
          jobSplit,
        },
        mode: "new",
        projectName: batchName.trim() || `${picked[0].product_name}${picked.length > 1 ? ` +${picked.length - 1}` : ""}`,
        strategy: "balanced",
        existingProjectID: 0,
        onProgress: setCommitProgress,
        signal: controller.signal,
      });
      if (controller.signal.aborted) return;
      for (const w of res.coverageWarnings) addToast(w, "warning", 10000);
      setSelected(new Set());
      onProjectCreated(res.projectID);
    } catch (err) {
      if (!controller.signal.aborted) setCommitError(err instanceof Error ? err.message : String(err));
    } finally {
      setCommitting(false);
      setCommitProgress("");
    }
  };

  const toggle = (key: string) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (!next.delete(key)) next.add(key);
      return next;
    });

  const chip = (key: "copies" | "corp" | "invention" | "reactions", label: string) => (
    <label className="flex items-center gap-1.5 font-ui text-t-caption text-fg-secondary">
      <input type="checkbox" checked={settings[key]} onChange={(e) => set(key, e.target.checked)} className="accent-eve-accent" />
      {label}
    </label>
  );

  return (
    <div className="p-4">
      <SuggestHeader
        title={t("buildSugTitle")}
        hint={t("buildSugHint")}
        runLabel={t("buildSugRun")}
        generatedAt={result?.generated_at}
        stale={sweep.stale}
        running={sweep.running}
        progress={sweep.progress}
        error={sweep.error}
        disabled={!isLoggedIn}
        onRun={start}
        onCancel={sweep.cancel}
      >
        <div className="mt-3 flex flex-wrap items-center gap-x-5 gap-y-2">
          <span className="font-ui text-t-caption text-fg-secondary">
            {t("buildSugWhere", { build: prefs.buildSystem || "—", hub: loadScannerPricingLocation().pricingSystem })}{" "}
            <button type="button" onClick={onChangeSettings} className="text-eve-accent hover:underline">
              {t("buildSugChange")}
            </button>
          </span>
          {chip("copies", t("buildSugCopies"))}
          {chip("corp", t("buildSugCorp"))}
          {chip("invention", t("buildSugInvention"))}
          {chip("reactions", t("buildSugReactions"))}
        </div>
        <div className="mt-2 flex flex-wrap items-center gap-x-5 gap-y-2">
          <SuggestField label={t("buildSugMaxCapital")} value={settings.maxCapitalM} min={1} step={100} onChange={(v) => set("maxCapitalM", v)} />
          <SuggestField label={t("buildSugSellDays")} hint={t("buildSugSellDaysHint")} value={settings.sellDays} min={1} onChange={(v) => set("sellDays", v)} />
          <SuggestField label={t("buildSugNearJumps")} hint={t("buildSugNearJumpsHint")} value={settings.nearJumps} min={1} onChange={(v) => set("nearJumps", v)} />
          <SuggestField label={t("suggestHaulRate")} hint={t("suggestHaulRateHint")} value={settings.haul} step={0.1} onChange={(v) => set("haul", v)} />
        </div>
      </SuggestHeader>

      {!isLoggedIn ? (
        <p className="py-8 text-center font-ui text-t-body text-fg-secondary">{t("industryScannerLoginRequired")}</p>
      ) : sweep.loading ? (
        <p className="py-8 text-center font-ui text-t-body text-fg-tertiary">{t("loading")}</p>
      ) : !result ? (
        <p className="py-8 text-center font-ui text-t-body text-fg-secondary">{t("buildSugNone")}</p>
      ) : (
        <>
          {result.warnings.map((w) => (
            <p key={w} className="mb-2 font-ui text-t-caption text-warn">{w}</p>
          ))}
          {rows.length === 0 ? (
            <p className="py-8 text-center font-ui text-t-body text-fg-secondary">
              {t("buildSugEmpty", { n: formatNumber(result.considered) })}
            </p>
          ) : (
            <>
              <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                <span className="font-ui text-t-caption text-fg-tertiary">
                  {result.near_compared
                    ? t("buildSugCompared", { near: String(result.near_jumps), hub: result.hub_system, jumps: String(result.hub_jumps) })
                    : t("buildSugNotCompared", { hub: result.hub_system || result.build_system })}
                </span>
                <Segmented<SortKey>
                  ariaLabel={t("buildSugSort")}
                  value={sort}
                  options={[
                    { value: "best", label: t("buildSugSortBest") },
                    { value: "cash", label: t("buildSugSortCash") },
                    { value: "owned", label: t("buildSugSortOwned") },
                  ]}
                  onChange={setSort}
                />
              </div>
              <div className="overflow-x-auto">
                <table className="w-full">
                  <thead>
                    <tr className="border-b border-eve-border/40 text-left font-ui text-t-caption text-fg-tertiary">
                      <th className="w-8 px-2 py-1.5" />
                      <th className="px-2 py-1.5 font-medium">{t("buildSugColItem")}</th>
                      <th className="px-2 py-1.5 text-right font-medium" title={t("buildSugRunsHint")}>{t("buildSugColRuns")}</th>
                      <th className="px-2 py-1.5 text-right font-medium" title={t("buildSugProfitHint")}>{t("buildSugColProfit")}</th>
                      <th className="px-2 py-1.5 text-right font-medium" title={t("buildSugCashHint")}>{t("buildSugColCash")}</th>
                      <th className="px-2 py-1.5 text-right font-medium">{t("buildSugColOwned")}</th>
                      <th className="px-2 py-1.5 text-right font-medium" title={t("buildSugTimeHint")}>{t("buildSugColTime")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rows.map((r) => (
                      <Fragment key={r.key}>
                        <tr className="border-b border-eve-border/30 hover:bg-surface-1">
                          <td className="px-2 py-1.5">
                            <input
                              type="checkbox"
                              aria-label={r.product_name}
                              checked={selected.has(r.key)}
                              onChange={() => toggle(r.key)}
                              className="accent-eve-accent"
                            />
                          </td>
                          <td className="px-2 py-1.5">
                            <button
                              type="button"
                              onClick={() => setOpen(open === r.key ? null : r.key)}
                              aria-expanded={open === r.key}
                              className="flex items-center gap-2 text-left"
                            >
                              {open === r.key ? (
                                <ChevronDown className="h-3.5 w-3.5 shrink-0 text-fg-tertiary" aria-hidden="true" />
                              ) : (
                                <ChevronRight className="h-3.5 w-3.5 shrink-0 text-fg-tertiary" aria-hidden="true" />
                              )}
                              <TypeIcon typeId={r.product_type_id} size={20} />
                              <span className="font-ui text-t-body text-fg">{r.product_name}</span>
                              {r.ready_now && <Badge tone="profit">{t("buildSugReady")}</Badge>}
                            </button>
                          </td>
                          <td className="px-2 py-1.5 text-right">
                            <Input
                              numeric
                              type="number"
                              min={1}
                              aria-label={`${t("buildSugColRuns")}: ${r.product_name}`}
                              value={runs.get(r.key) ?? r.runs}
                              onChange={(e) => {
                                const n = Math.floor(Number(e.target.value));
                                if (n >= 1) setRuns((prev) => new Map(prev).set(r.key, n));
                              }}
                              className="ml-auto h-7 w-20"
                            />
                          </td>
                          <td className="px-2 py-1.5 text-right">
                            <div className="tnum font-num text-t-cell text-profit">{formatISK(r.profit)}</div>
                            <div className="tnum font-num text-t-caption text-fg-tertiary">
                              {r.return_pct.toFixed(0)}% · {t("buildSugPerDay", { isk: formatISK(r.profit_per_day) })}
                            </div>
                          </td>
                          <td className="tnum px-2 py-1.5 text-right font-num text-t-cell text-fg">{formatISK(r.cash_needed)}</td>
                          <td className="tnum px-2 py-1.5 text-right font-num text-t-cell text-fg">{r.owned_pct.toFixed(0)}%</td>
                          <td className="tnum px-2 py-1.5 text-right font-num text-t-cell text-fg-secondary">
                            {t("buildSugDays", { build: r.build_days.toFixed(1), sell: r.sell_days.toFixed(1) })}
                          </td>
                        </tr>
                        {open === r.key && (
                          <tr className="border-b border-eve-border/30">
                            <td />
                            <td colSpan={6} className="px-2 pb-4 pt-2">
                              <BuildDetail row={r} result={result} />
                            </td>
                          </tr>
                        )}
                      </Fragment>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}
        </>
      )}

      {picked.length > 0 && (
        <div className="sticky bottom-0 mt-3 flex flex-wrap items-center gap-3 border-t border-eve-border/40 bg-surface-0 py-3">
          <span className="font-ui text-t-body text-fg">{t("buildSugPicked", { n: String(picked.length) })}</span>
          <Input
            value={batchName}
            onChange={(e) => setBatchName(e.target.value)}
            placeholder={t("buildSugBatchName")}
            aria-label={t("buildSugBatchName")}
            className="w-64"
          />
          <Button onClick={() => void createBatch()} disabled={committing}>
            {committing && <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />}
            {t("buildSugCreate")}
          </Button>
          {committing && (
            <Button variant="ghost" onClick={() => commitRef.current?.abort()}>{t("cancel")}</Button>
          )}
          {commitProgress && <span className="font-ui text-t-caption text-fg-tertiary" role="status">{commitProgress}</span>}
          {commitError && <span className="font-ui text-t-caption text-loss" role="alert">{commitError}</span>}
        </div>
      )}
    </div>
  );
}

/** Where the materials come from, and whether the hub trip pays. */
function BuildDetail({ row, result }: { row: BuildSuggestion; result: BuildSuggestResult }) {
  const { t } = useI18n();
  const facts: string[] = [];
  if (result.near_compared) {
    if (row.all_near_possible) facts.push(t("buildSugAllNear", { isk: formatISK(row.profit_all_near) }));
    else facts.push(t("buildSugAllNearNo"));
    if (row.all_hub_possible) facts.push(t("buildSugAllHub", { isk: formatISK(row.profit_all_hub) }));
    if (row.hub_trip_saves > 0) {
      facts.push(t("buildSugHubTrip", {
        isk: formatISK(row.hub_trip_saves),
        m3: formatNumber(Math.round(row.hub_trip_m3)),
        jumps: String(result.hub_jumps),
      }));
    }
  }
  if (row.stock_fetch_m3 > 0) facts.push(t("buildSugFetch", { m3: formatNumber(Math.round(row.stock_fetch_m3)) }));
  if (row.on_hand > 0) facts.push(t("buildSugOnHand", { n: formatNumber(row.on_hand) }));
  facts.push(t("buildSugCosts", {
    stock: formatISK(row.stock_value),
    jobs: formatISK(row.other_cost),
    haul: formatISK(row.haul_cost),
  }));

  return (
    <div>
      <ul className="mb-3 space-y-0.5 font-ui text-t-caption text-fg-secondary">
        {facts.map((f) => <li key={f}>{f}</li>)}
      </ul>
      <table className="w-full max-w-3xl">
        <thead>
          <tr className="text-left font-ui text-t-caption text-fg-tertiary">
            <th className="py-1 pr-2 font-medium">{t("buildSugMatItem")}</th>
            <th className="px-2 py-1 text-right font-medium">{t("buildSugMatOwned")}</th>
            <th className="px-2 py-1 text-right font-medium">{t("buildSugMatBuy")}</th>
            {result.near_compared && <th className="px-2 py-1 text-right font-medium">{t("buildSugMatNear")}</th>}
            <th className="px-2 py-1 text-right font-medium">{t("buildSugMatHub", { hub: result.hub_system || t("buildSugSourceHub") })}</th>
            <th className="py-1 pl-2 font-medium">{t("buildSugMatFrom")}</th>
          </tr>
        </thead>
        <tbody>
          {row.materials.map((m) => (
            <tr key={m.type_id} className="border-t border-eve-border/20">
              <td className="py-1 pr-2">
                <span className="flex items-center gap-1.5 font-ui text-t-cell text-fg">
                  <TypeIcon typeId={m.type_id} />
                  {m.type_name}
                </span>
              </td>
              <td className="tnum px-2 py-1 text-right font-num text-t-cell text-fg-secondary">{formatNumber(m.from_stock)}</td>
              <td className="tnum px-2 py-1 text-right font-num text-t-cell text-fg">{m.to_buy > 0 ? formatNumber(m.to_buy) : "—"}</td>
              {result.near_compared && (
                <td className="tnum px-2 py-1 text-right font-num text-t-cell text-fg-secondary">{m.near_cost > 0 ? formatISK(m.near_cost) : "—"}</td>
              )}
              <td className="tnum px-2 py-1 text-right font-num text-t-cell text-fg-secondary">{m.hub_cost > 0 ? formatISK(m.hub_cost) : "—"}</td>
              <td className="py-1 pl-2 font-ui text-t-cell text-fg">{t(SOURCE_LABEL[m.source])}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
