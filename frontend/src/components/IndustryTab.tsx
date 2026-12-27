import { Segmented } from "@/components/ui/stat";
import { ArrowLeft, Search } from "lucide-react";
import { useState, useCallback, useRef, useMemo, useEffect, lazy, Suspense } from "react";
import { useI18n } from "@/lib/i18n";
import {
  analyzeIndustry,
  searchBuildableItems,
  getStations,
  getStructures,
  getAuthIndustryProjects,
  createAuthIndustryProject,
  getAuthIndustryProjectSnapshot,
  resplitAuthIndustryProjectJobs,
  rebalanceAuthIndustryProjectMaterials,
  syncAuthIndustryProjectBlueprintPool,
  getAuthIndustryCoverage,
  getAuthIndustryLedger,
  getAuthIndustryOwnedBlueprints,
  updateAuthIndustryTaskStatus,
  planAuthIndustryProject,
  updateAuthIndustryTaskStatusBulk,
  updateAuthIndustryTaskPriority,
  updateAuthIndustryTaskPriorityBulk,
  updateAuthIndustryJobStatus,
  updateAuthIndustryJobStatusBulk,
  priceAudit,
} from "@/lib/api";
import type {
  IndustryAnalysis,
  IndustryCoverageBlueprintNeed,
  IndustryCoverageMaterialNeed,
  IndustryCoverageResult,
  IndustryParams,
  FlatMaterial,
  BuildableItem,
  StationInfo,
  IndustryProject,
  IndustryProjectSnapshot,
  IndustryLedger,
  IndustryTaskStatus,
  IndustryJobStatus,
  IndustryPlanPatch,
  IndustryPlanPreview,
  IndustryTaskPlanInput,
  IndustryJobPlanInput,
  IndustryMaterialPlanInput,
  IndustryBlueprintPoolInput,
} from "@/lib/types";
import { formatISK } from "@/lib/format";
import {
  applyCoverageToIndustryPlanPatch,
  applyJobSplitToIndustryPlanPatch,
  buildIndustryPlanPatch,
} from "@/lib/industryPlanPatch";
import { useIndustrySharedPrefs } from "@/lib/useIndustrySharedPrefs";
import { DECRYPTORS, DECRYPTOR_ORDER, T2_BPC_BASE_ME, T2_BPC_BASE_TE, effectiveInventionParams, type DecryptorKey } from "@/lib/industryDecryptors";
import {
  TabSettingsPanel,
  SettingsField,
  SettingsNumberInput,
  SettingsGrid,
  SettingsCheckbox,
  SettingsSelect,
} from "./TabSettingsPanel";
import { SystemAutocomplete } from "./SystemAutocomplete";
import { EmptyState } from "./EmptyState";
import { useGlobalToast } from "./Toast";
import { useAchievements } from "./achievements";
import { ExecutionPlannerPopup } from "./ExecutionPlannerPopup";
import {
  formatUtcShort,
  inferTaskPrerequisites,
  taskStages,
  industryJobStatusClass,
  industryTaskStatusClass,
  taskConstraintRecord,
  taskConstraintNumber,
  type IndustryPlannerWarningEvent,
  type IndustryTaskDependencyBoard,
} from "./industry/industryHelpers";
import type { IndustryJobsWorkspaceTab } from "./industry/IndustryJobsWorkspaceNav";
import { StructureRigPicker, computeRigTotals } from "./industry/StructureRigPicker";
import { PricingHubPicker } from "./industry/PricingHubPicker";
import { getStructureRigs } from "@/lib/api";
import type { StructureRig } from "@/lib/types";

const IndustryJobsGuidePanel = lazy(async () => {
  const mod = await import("./industry/IndustryJobsGuidePanel");
  return { default: mod.IndustryJobsGuidePanel };
});
// Operations-side inline panels (eager — the parent conditional already
// gates them and they're small compared to the scanner/analysis paths).
import { IndustryBatchHeader } from "./industry/IndustryBatchHeader";
import { IndustryRecalcRemainingModal } from "./industry/IndustryRecalcRemainingModal";
import { MaterialsPreviewPanel } from "./industry/MaterialsPreviewPanel";
import { OpsGlobalStatusBar } from "./industry/OpsGlobalStatusBar";
import { OpsNextActionCard } from "./industry/OpsNextActionCard";
import { OpsSellFloorPanel } from "./industry/OpsSellFloorPanel";
import { OpsSettingsDrawer } from "./industry/OpsSettingsDrawer";
import { IndustryTrackingPanel } from "./industry/IndustryTrackingParts";
import { useIndustryTracking } from "@/lib/useIndustryTracking";
import { analysisContextFromPrefs } from "@/lib/industryBatchCommit";
import { buildableComponents, planBuildInstead, planBuyInstead } from "@/lib/industryBuildInstead";
import { OpsTaskListPanel } from "./industry/OpsTaskListPanel";
import { materialDiffToAcquireQty, materialDiffToCoverageRows } from "./industry/industryHelpers";

const IndustryAnalysisResultsPanel = lazy(async () => {
  const mod = await import("./industry/IndustryAnalysisResultsPanel");
  return { default: mod.IndustryAnalysisResultsPanel };
});

const BuildSuggestionsPanel = lazy(async () => {
  const mod = await import("./industry/BuildSuggestionsPanel");
  return { default: mod.BuildSuggestionsPanel };
});
const IndustryProfitableScannerPanel = lazy(async () => {
  const mod = await import("./industry/IndustryProfitableScannerPanel");
  return { default: mod.IndustryProfitableScannerPanel };
});


// Highlight matching text in search results
function HighlightMatch({ text, query }: { text: string; query: string }) {
  if (!query.trim()) return <>{text}</>;
  
  const lowerText = text.toLowerCase();
  const lowerQuery = query.toLowerCase().trim();
  const index = lowerText.indexOf(lowerQuery);
  
  if (index === -1) return <>{text}</>;
  
  return (
    <>
      {text.slice(0, index)}
      <span className="text-eve-accent font-medium">{text.slice(index, index + query.length)}</span>
      {text.slice(index + query.length)}
    </>
  );
}

interface Props {
  onError?: (msg: string) => void;
  isLoggedIn?: boolean;
}

// Industry section is a linear workflow-phase pipeline: land on Projects
// (home base with all your workflows), Discover (find what to build), Plan
// (per-project build setup), Operations (execution tracking). The old
// Analysis/Jobs top-level split + nested sub-tabs collapsed into one bar.
// Stockpiles moved to the Assets workspace as its own main tab — it is an
// inventory view, not an industry step. See WORKSPACE_META in lib/cockpit.ts.
// Industry is batch-first: it opens on the batch being built (the screen
// used for weeks), with Find blueprints and the list of all batches as
// places you visit from it.
type IndustryTab = "batch" | "find" | "batches";
type DiscoverSource = "search" | "scan" | "suggest";
const INDUSTRY_TAB_LS_KEY = "eve-settings:industry-tab";
const DISCOVER_SOURCE_LS_KEY = "eve-settings:industry-discover-source";
type PlanBuilderSection = "tasks" | "jobs" | "materials" | "blueprints";
type IndustryStrategyPreset = "conservative" | "balanced" | "aggressive";
type IndustryActivityMode = "auto" | "manufacturing" | "reaction" | "invention";

const INDUSTRY_LEDGER_SELECTED_PROJECT_STORAGE_KEY = "eve-flipper-industry-selected-project-id";
const INDUSTRY_SCHEDULER_DEFAULTS: Record<
  IndustryStrategyPreset,
  {
    slotCount: number;
    maxRunsPerJob: number;
    maxDurationHours: number;
    queueStatus: IndustryJobStatus;
  }
> = {
  conservative: {
    slotCount: 1,
    maxRunsPerJob: 50,
    maxDurationHours: 12,
    queueStatus: "planned",
  },
  balanced: {
    slotCount: 2,
    maxRunsPerJob: 200,
    maxDurationHours: 24,
    queueStatus: "queued",
  },
  aggressive: {
    slotCount: 4,
    maxRunsPerJob: 400,
    maxDurationHours: 72,
    queueStatus: "queued",
  },
};

function readStoredIndustryLedgerProjectID(): number {
  try {
    const raw = localStorage.getItem(INDUSTRY_LEDGER_SELECTED_PROJECT_STORAGE_KEY);
    const parsed = Number(raw);
    if (Number.isFinite(parsed) && parsed > 0) {
      return Math.round(parsed);
    }
  } catch {
    // ignore storage access errors
  }
  return 0;
}

function persistIndustryLedgerProjectID(projectID: number): void {
  try {
    if (projectID > 0) {
      localStorage.setItem(INDUSTRY_LEDGER_SELECTED_PROJECT_STORAGE_KEY, String(projectID));
      return;
    }
    localStorage.removeItem(INDUSTRY_LEDGER_SELECTED_PROJECT_STORAGE_KEY);
  } catch {
    // ignore storage access errors
  }
}

function schedulerDefaultsForStrategy(strategy?: string) {
  const normalized = (strategy ?? "").toLowerCase() as IndustryStrategyPreset;
  return INDUSTRY_SCHEDULER_DEFAULTS[normalized] ?? INDUSTRY_SCHEDULER_DEFAULTS.balanced;
}

function buildIndustryCoverageNeeds(analysis: IndustryAnalysis): {
  materials: IndustryCoverageMaterialNeed[];
  blueprints: IndustryCoverageBlueprintNeed[];
} {
  const materials = (analysis.flat_materials ?? [])
    .filter((m) => m.type_id > 0 && m.quantity > 0)
    .map((m) => ({
      type_id: m.type_id,
      type_name: m.type_name,
      required_qty: Math.ceil(m.quantity),
    }));

  const bpByID = new Map<number, IndustryCoverageBlueprintNeed>();
  for (const step of analysis.activity_plan ?? []) {
    if (!step.blueprint_type_id || step.blueprint_type_id <= 0) continue;
    const requiredRuns = Math.max(
      1,
      Math.ceil(step.activity === "invention" && step.expected_attempts ? step.expected_attempts : step.runs || 1)
    );
    const existing = bpByID.get(step.blueprint_type_id);
    bpByID.set(step.blueprint_type_id, {
      blueprint_type_id: step.blueprint_type_id,
      blueprint_name: step.blueprint_name || existing?.blueprint_name || "",
      activity: existing?.activity && existing.activity !== step.activity ? "mixed" : step.activity || existing?.activity || "",
      required_runs: (existing?.required_runs ?? 0) + requiredRuns,
    });
  }

  const rootBlueprintID = analysis.material_tree?.blueprint?.blueprint_type_id ?? 0;
  if (bpByID.size === 0 && rootBlueprintID > 0) {
    bpByID.set(rootBlueprintID, {
      blueprint_type_id: rootBlueprintID,
      blueprint_name: "",
      activity: analysis.material_tree?.blueprint?.activity || analysis.activity_mode || "manufacturing",
      required_runs: Math.max(1, Math.ceil(analysis.runs || 1)),
    });
  }

  return {
    materials,
    blueprints: Array.from(bpByID.values()),
  };
}

export function IndustryTab({ onError, isLoggedIn = false }: Props) {
  const { t } = useI18n();
  const { addToast } = useGlobalToast();
  const { trackAchievementEvent } = useAchievements();

  // Search state
  const [searchQuery, setSearchQuery] = useState("");
  const [searchResults, setSearchResults] = useState<BuildableItem[]>([]);
  const [searching, setSearching] = useState(false);
  const [showDropdown, setShowDropdown] = useState(false);
  const [highlightedIndex, setHighlightedIndex] = useState(-1);
  const searchTimeoutRef = useRef<ReturnType<typeof setTimeout>>(undefined);
  const searchAbortRef = useRef<AbortController | null>(null);
  const searchRequestSeqRef = useRef(0);
  const dropdownRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  // Selected item
  const [selectedItem, setSelectedItem] = useState<BuildableItem | null>(null);

  // Close dropdown when clicking outside
  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (dropdownRef.current && !dropdownRef.current.contains(e.target as Node) &&
          inputRef.current && !inputRef.current.contains(e.target as Node)) {
        setShowDropdown(false);
      }
    };
    document.addEventListener("mousedown", handleClickOutside);
    return () => document.removeEventListener("mousedown", handleClickOutside);
  }, []);

  // Parameters
  const [runs, setRuns] = useState(1);
  const [activityMode, setActivityMode] = useState<IndustryActivityMode>("auto");
  const [me, setME] = useState(10);
  const [te, setTE] = useState(20);
  // System / station / fees are shared with the Scanner panel via a common
  // prefs hook so users configure them once and both surfaces stay in sync.
  const [sharedPrefs, updateSharedPrefs] = useIndustrySharedPrefs();
  const systemName = sharedPrefs.buildSystem;
  const setSystemName = useCallback((v: string) => updateSharedPrefs({ buildSystem: v }), [updateSharedPrefs]);
  const facilityTax = sharedPrefs.facilityTax;
  const setFacilityTax = useCallback((v: number) => updateSharedPrefs({ facilityTax: v }), [updateSharedPrefs]);
  const structureBonus = sharedPrefs.structureBonus;
  const setStructureBonus = useCallback((v: number) => updateSharedPrefs({ structureBonus: v }), [updateSharedPrefs]);
  const brokerFee = sharedPrefs.brokerFee;
  const setBrokerFee = useCallback((v: number) => updateSharedPrefs({ brokerFee: v }), [updateSharedPrefs]);
  const salesTaxPercent = sharedPrefs.salesTaxPercent;
  const setSalesTaxPercent = useCallback((v: number) => updateSharedPrefs({ salesTaxPercent: v }), [updateSharedPrefs]);

  // Rig catalog for the rig-derived display totals under the read-only
  // Structure ME + Job Cost fields. Same module-level fetch cache as the
  // Scanner uses — this second consumer just triggers a shared hydration.
  const [analyzeRigCatalog, setAnalyzeRigCatalog] = useState<StructureRig[]>([]);
  useEffect(() => {
    let cancelled = false;
    getStructureRigs()
      .then((r) => { if (!cancelled) setAnalyzeRigCatalog(r.rigs); })
      .catch(() => { /* silent */ });
    return () => { cancelled = true; };
  }, []);
  const analyzeRigTotals = useMemo(
    () => computeRigTotals(analyzeRigCatalog, sharedPrefs.structureRigTypeIDs, 0.5, "manufacturing"),
    [analyzeRigCatalog, sharedPrefs.structureRigTypeIDs],
  );

  const [ownBlueprint, setOwnBlueprint] = useState(true);
  const [blueprintCost, setBlueprintCost] = useState(0);
  const [blueprintIsBPO, setBlueprintIsBPO] = useState(true);
  // Invention params are derived from the shared decryptor picker at
  // request-build time (see handleAnalyze). No local state needed.
  // Sub-material build-vs-buy override — comes from the shared prefs hook so
  // Analyze and Scanner surface the same current value at all times.
  const buildMode = sharedPrefs.buildMode;
  const setBuildMode = useCallback(
    (next: "auto" | "buy_all" | "build_all") => updateSharedPrefs({ buildMode: next }),
    [updateSharedPrefs],
  );

  // Station/Structure selection — station ID is part of the shared prefs so
  // picking a build station in Analyze carries over to the Scanner too.
  const [stations, setStations] = useState<StationInfo[]>([]);
  const selectedStationId = sharedPrefs.buildStationID;
  const setSelectedStationId = useCallback(
    (v: number | ((prev: number) => number)) => {
      const next = typeof v === "function" ? v(sharedPrefs.buildStationID) : v;
      updateSharedPrefs({ buildStationID: next });
    },
    [sharedPrefs.buildStationID, updateSharedPrefs],
  );
  const [loadingStations, setLoadingStations] = useState(false);
  const [systemRegionId, setSystemRegionId] = useState<number>(0);
  const [systemId, setSystemId] = useState<number>(0);
  // includeStructures is shared with the Scanner via sharedPrefs so the
  // toggle stays in sync across surfaces and survives page reloads.
  const includeStructures = sharedPrefs.includeStructures;
  const setIncludeStructures = useCallback(
    (v: boolean) => updateSharedPrefs({ includeStructures: v }),
    [updateSharedPrefs],
  );
  const [structureStations, setStructureStations] = useState<StationInfo[]>([]);
  const [loadingStructures, setLoadingStructures] = useState(false);
  const stationsAbortRef = useRef<AbortController | null>(null);
  const stationsRequestSeqRef = useRef(0);
  const structuresAbortRef = useRef<AbortController | null>(null);
  const structuresRequestSeqRef = useRef(0);
  const selectedStationLabel = useMemo(() => {
    if (selectedStationId <= 0) return "";
    const station = [...stations, ...structureStations].find((s) => s.id === selectedStationId);
    return station?.name || `Location ${selectedStationId}`;
  }, [selectedStationId, stations, structureStations]);

  // Analysis state
  const [analyzing, setAnalyzing] = useState(false);
  // When set true by the scanner's "View in Analysis" handoff, an effect
  // below triggers handleAnalyze on the next render so the analyzer sees
  // the just-applied state.
  const [pendingAutoAnalyze, setPendingAutoAnalyze] = useState(false);
  const [progress, setProgress] = useState("");
  const [result, setResult] = useState<IndustryAnalysis | null>(null);
  const [industryCoverage, setIndustryCoverage] = useState<IndustryCoverageResult | null>(null);
  const [industryCoverageLoading, setIndustryCoverageLoading] = useState(false);
  const [industryCoverageMeta, setIndustryCoverageMeta] = useState("");
  const abortRef = useRef<AbortController | null>(null);

  // View mode
  const [viewMode, setViewMode] = useState<"tree" | "shopping">("tree");

  // Execution plan popup (from shopping list)
  const [execPlanMaterial, setExecPlanMaterial] = useState<FlatMaterial | null>(null);

  // Industry ledger (M1) state
  const [ledgerProjects, setLedgerProjects] = useState<IndustryProject[]>([]);
  const [ledgerProjectsLoading, setLedgerProjectsLoading] = useState(false);
  const [ledgerLoading, setLedgerLoading] = useState(false);
  const [selectedLedgerProjectId, setSelectedLedgerProjectId] = useState(() => readStoredIndustryLedgerProjectID());
  // Bumping this triggers Projects Overview to reload its list. Incremented
  // whenever a project is created / applied / deleted / archived so the
  // dashboard stays fresh without polling.
  const [projectListRefresh, setProjectListRefresh] = useState(0);
  const bumpProjectList = useCallback(() => setProjectListRefresh((n) => n + 1), []);
  const [ledgerData, setLedgerData] = useState<IndustryLedger | null>(null);
  const [ledgerSnapshot, setLedgerSnapshot] = useState<IndustryProjectSnapshot | null>(null);
  const [ledgerSnapshotLoading, setLedgerSnapshotLoading] = useState(false);
  const [newLedgerProjectName, setNewLedgerProjectName] = useState("");
  const [newLedgerProjectStrategy, setNewLedgerProjectStrategy] = useState<"conservative" | "balanced" | "aggressive">("balanced");
  const [creatingLedgerProject, setCreatingLedgerProject] = useState(false);
  const [updatingLedgerTaskId, setUpdatingLedgerTaskId] = useState(0);
  const [updatingLedgerTasksBulk, setUpdatingLedgerTasksBulk] = useState(false);
  const [selectedLedgerTaskIDs, setSelectedLedgerTaskIDs] = useState<number[]>([]);
  const [bulkLedgerTaskPriority, setBulkLedgerTaskPriority] = useState(100);
  // Operations-tab UI state — settings drawer visibility + materials footer
  // collapse/height/tab persistence. Different sessionStorage keys from the
  // scanner-side preview so both surfaces remember their state independently.
  const [opsSettingsOpen, setOpsSettingsOpen] = useState(false);
  const [opsRecalcOpen, setOpsRecalcOpen] = useState(false);
  const [opsMaterialsTab, setOpsMaterialsTab] = useState<"full" | "shortfall">(() => {
    try {
      const raw = sessionStorage.getItem("eve-flipper:ops-materials-tab");
      if (raw === "shortfall" || raw === "full") return raw;
    } catch { /* ignore */ }
    return "full";
  });
  useEffect(() => {
    try { sessionStorage.setItem("eve-flipper:ops-materials-tab", opsMaterialsTab); } catch { /* ignore */ }
  }, [opsMaterialsTab]);
  const [updatingLedgerJobId, setUpdatingLedgerJobId] = useState(0);
  const [updatingLedgerJobsBulk, setUpdatingLedgerJobsBulk] = useState(false);
  const [selectedLedgerJobIDs, setSelectedLedgerJobIDs] = useState<number[]>([]);
  const [rebalancingLedgerMaterials, setRebalancingLedgerMaterials] = useState(false);
  const [resplittingLedgerJobs, setResplittingLedgerJobs] = useState(false);
  const [syncingLedgerBlueprintPool, setSyncingLedgerBlueprintPool] = useState(false);
  const [rebalanceInventoryScope, setRebalanceInventoryScope] = useState<"single" | "all">("single");
  const [rebalanceLookbackDays, setRebalanceLookbackDays] = useState(180);
  const [rebalanceStrategy, setRebalanceStrategy] = useState<"preserve" | "buy" | "build">("preserve");
  const [rebalanceWarehouseScope, setRebalanceWarehouseScope] = useState<"global" | "location_first" | "strict_location">("location_first");
  const [blueprintSyncDefaultBPCRuns, setBlueprintSyncDefaultBPCRuns] = useState(1);
  const [rebalanceUseSelectedStation, setRebalanceUseSelectedStation] = useState(false);
  const [coverageIncludeCorpBlueprints, setCoverageIncludeCorpBlueprints] = useState(false);
  const [applyingLedgerPlan, setApplyingLedgerPlan] = useState(false);
  const [replaceLedgerPlanOnApply, setReplaceLedgerPlanOnApply] = useState(true);
  const [lastLedgerPlanSummary, setLastLedgerPlanSummary] = useState("");
  const [previewingLedgerPlan, setPreviewingLedgerPlan] = useState(false);
  const [lastLedgerPlanPreview, setLastLedgerPlanPreview] = useState<IndustryPlanPreview | null>(null);
  const [lastLedgerPlanPreviewPatch, setLastLedgerPlanPreviewPatch] = useState<IndustryPlanPatch | null>(null);
  const [useVisualPlanBuilder, setUseVisualPlanBuilder] = useState(true);
  const [planDraftTasks, setPlanDraftTasks] = useState<IndustryTaskPlanInput[]>([]);
  const [planDraftJobs, setPlanDraftJobs] = useState<IndustryJobPlanInput[]>([]);
  const [planDraftMaterials, setPlanDraftMaterials] = useState<IndustryMaterialPlanInput[]>([]);
  const [planDraftBlueprints, setPlanDraftBlueprints] = useState<IndustryBlueprintPoolInput[]>([]);
  const [strictBlueprintBindingMode, setStrictBlueprintBindingMode] = useState(true);
  const [plannerWarnings, setPlannerWarnings] = useState<IndustryPlannerWarningEvent[]>([]);
  const plannerWarningSeqRef = useRef(1);
  const ledgerLoadSeqRef = useRef(0);
  const schedulerDefaultsProjectKeyRef = useRef("");
  // Which Industry view is open. Older stored values from the
  // Projects / Discover / Operations switch map onto the new views; anything
  // unknown opens the batch, since that's where the user spends their time.
  const [industryTab, setIndustryTabRaw] = useState<IndustryTab>(() => {
    try {
      const raw = localStorage.getItem(INDUSTRY_TAB_LS_KEY);
      if (raw === "batch" || raw === "find" || raw === "batches") return raw;
      if (raw === "discover") return "find";
    } catch { /* ignore */ }
    return "batch";
  });
  const setIndustryTab = useCallback((next: IndustryTab) => {
    setIndustryTabRaw(next);
    try {
      localStorage.setItem(INDUSTRY_TAB_LS_KEY, next);
    } catch { /* ignore */ }
  }, []);
  // Inside Discover, users toggle between item-source modes: search for one
  // item (deep-dive) or scan owned BPs (batch discovery). Scan is the default
  // since it matches the primary workflow.
  const [discoverSource, setDiscoverSourceRaw] = useState<DiscoverSource>(() => {
    try {
      const raw = localStorage.getItem(DISCOVER_SOURCE_LS_KEY);
      if (raw === "search" || raw === "scan" || raw === "suggest") return raw;
    } catch { /* ignore */ }
    return "scan";
  });
  const setDiscoverSource = useCallback((next: DiscoverSource) => {
    setDiscoverSourceRaw(next);
    try {
      localStorage.setItem(DISCOVER_SOURCE_LS_KEY, next);
    } catch { /* ignore */ }
  }, []);
  // Legacy workspace flag still read by the old operations-board props
  // (parked dead code below). "operations" while the batch page is open.
  const jobsWorkspaceTab: IndustryJobsWorkspaceTab =
    industryTab === "batch" ? "operations" : "guide";
  // Planner Visual Builder compact mode + page size are UX prefs, so they
  // persist across reloads via localStorage keyed by user (not project).
  const [planBuilderCompactMode, setPlanBuilderCompactMode] = useState<boolean>(() => {
    try {
      const raw = localStorage.getItem("eve-settings:planner-compact-mode");
      if (raw === "true") return true;
      if (raw === "false") return false;
    } catch { /* ignore */ }
    return true;
  });
  useEffect(() => {
    try {
      localStorage.setItem("eve-settings:planner-compact-mode", String(planBuilderCompactMode));
    } catch { /* ignore */ }
  }, [planBuilderCompactMode]);
  const [planBuilderPageSize, setPlanBuilderPageSize] = useState<number>(() => {
    try {
      const raw = localStorage.getItem("eve-settings:planner-page-size");
      const n = raw == null ? NaN : Number(raw);
      if (Number.isFinite(n) && n >= 1 && n <= 200) return n;
    } catch { /* ignore */ }
    return 6;
  });
  useEffect(() => {
    try {
      localStorage.setItem("eve-settings:planner-page-size", String(planBuilderPageSize));
    } catch { /* ignore */ }
  }, [planBuilderPageSize]);
  const [enablePlanScheduler, setEnablePlanScheduler] = useState(true);
  const [schedulerSlotCount, setSchedulerSlotCount] = useState(2);
  const [schedulerMaxRunsPerJob, setSchedulerMaxRunsPerJob] = useState(200);
  const [schedulerMaxDurationHours, setSchedulerMaxDurationHours] = useState(24);
  const [schedulerQueueStatus, setSchedulerQueueStatus] = useState<IndustryJobStatus>("queued");
  // Install-size limits for committed jobs. EVE installs one job per slot,
  // so a 141-run invention batch has to become N separate installs; the
  // commit path cuts jobs to these bounds so the Operations task expansion
  // lists exactly what the user will queue. Switching the scheduler off
  // leaves jobs whole.
  const jobSplitLimits = useMemo(
    () =>
      enablePlanScheduler
        ? { maxRunsPerJob: schedulerMaxRunsPerJob, maxDurationHours: schedulerMaxDurationHours }
        : undefined,
    [enablePlanScheduler, schedulerMaxRunsPerJob, schedulerMaxDurationHours],
  );
  const [planBuilderCollapsed, setPlanBuilderCollapsed] = useState<Record<PlanBuilderSection, boolean>>({
    tasks: false,
    jobs: false,
    materials: false,
    blueprints: false,
  });
  const [planBuilderPage, setPlanBuilderPage] = useState<Record<PlanBuilderSection, number>>({
    tasks: 1,
    jobs: 1,
    materials: 1,
    blueprints: 1,
  });

  useEffect(() => () => {
    clearTimeout(searchTimeoutRef.current);
    searchAbortRef.current?.abort();
    stationsAbortRef.current?.abort();
    structuresAbortRef.current?.abort();
    abortRef.current?.abort();
  }, []);

  // Load stations when system changes
  useEffect(() => {
    stationsAbortRef.current?.abort();
    stationsRequestSeqRef.current += 1;
    const reqSeq = stationsRequestSeqRef.current;
    const normalizedSystem = systemName.trim();
    if (!normalizedSystem) {
      setStations([]);
      setSystemRegionId(0);
      setSystemId(0);
      setSelectedStationId(0);
      setStructureStations([]);
      setLoadingStations(false);
      return;
    }
    const controller = new AbortController();
    stationsAbortRef.current = controller;
    setLoadingStations(true);
    setStructureStations([]);
    getStations(normalizedSystem, controller.signal)
      .then((resp) => {
        if (reqSeq !== stationsRequestSeqRef.current) return;
        setStations(resp.stations);
        setSystemRegionId(resp.region_id);
        setSystemId(resp.system_id);
        // Historically we cleared buildStationID here on every completed
        // fetch. That fires on mount + every system-name change, so a user
        // who picks a station in the Scanner while IndustryTab's initial
        // fetch is still in flight would see their pick immediately wiped.
        // The "clear if station not in current allStations" effect below
        // (line ~570) handles the legitimate case — an old station that no
        // longer belongs to the new system — without touching valid picks.
        setStructureStations([]);
      })
      .catch((e: unknown) => {
        if (reqSeq !== stationsRequestSeqRef.current) return;
        if (e instanceof Error && e.name === "AbortError") return;
        setStations([]);
        setSystemRegionId(0);
        setSystemId(0);
      })
      .finally(() => {
        if (reqSeq === stationsRequestSeqRef.current) {
          setLoadingStations(false);
        }
      });
  }, [systemName]);

  // Fetch structures when toggle is enabled
  useEffect(() => {
    structuresAbortRef.current?.abort();
    structuresRequestSeqRef.current += 1;
    const reqSeq = structuresRequestSeqRef.current;
    if (!includeStructures || !systemId || !systemRegionId) {
      setStructureStations([]);
      setLoadingStructures(false);
      return;
    }
    const controller = new AbortController();
    structuresAbortRef.current = controller;
    setLoadingStructures(true);
    getStructures(systemId, systemRegionId, controller.signal)
      .then((rows) => {
        if (reqSeq !== structuresRequestSeqRef.current) return;
        setStructureStations(rows);
      })
      .catch((e: unknown) => {
        if (reqSeq !== structuresRequestSeqRef.current) return;
        if (e instanceof Error && e.name === "AbortError") return;
        setStructureStations([]);
      })
      .finally(() => {
        if (reqSeq === structuresRequestSeqRef.current) {
          setLoadingStructures(false);
        }
      });
  }, [includeStructures, systemId, systemRegionId]);

  // Combined stations (NPC + structures when toggle is on)
  const allStations = useMemo(() => {
    if (includeStructures && structureStations.length > 0) {
      return [...stations, ...structureStations];
    }
    return stations;
  }, [stations, structureStations, includeStructures]);

  useEffect(() => {
    if (selectedStationId <= 0) return;
    // When the Scanner is the visible surface, IT owns the buildStationID
    // authoritatively via its own clear-effect. Running this effect at
    // the same time causes a race where IndustryTab's fetch may lag and
    // wrongly clear a fresh pick. Skip while Discover→Scan is active.
    if (industryTab === "find" && discoverSource === "scan") return;
    // Skip when data isn't authoritative yet:
    //   - stations still loading (allStations may be empty for a beat)
    //   - includeStructures off + non-NPC-shaped ID (another surface owns it)
    //   - includeStructures on but structures fetch not complete
    if (loadingStations) return;
    if (!includeStructures && selectedStationId > 100_000_000) return;
    if (includeStructures && loadingStructures) return;
    if (includeStructures && selectedStationId > 100_000_000 && structureStations.length === 0) return;
    const exists = allStations.some((station) => Number(station.id) === selectedStationId);
    if (!exists) {
      setSelectedStationId(0);
    }
  }, [allStations, selectedStationId, includeStructures, loadingStations, loadingStructures, structureStations.length, industryTab, discoverSource]);

  const refreshLedgerProjects = useCallback(async (preferredProjectId?: number) => {
    if (!isLoggedIn) {
      persistIndustryLedgerProjectID(0);
      setLedgerProjects([]);
      setSelectedLedgerProjectId(0);
      setLedgerData(null);
      setLedgerSnapshot(null);
      setSelectedLedgerTaskIDs([]);
      setSelectedLedgerJobIDs([]);
      return;
    }

    setLedgerProjectsLoading(true);
    try {
      const resp = await getAuthIndustryProjects({ limit: 120 });
      const projects = Array.isArray(resp.projects) ? resp.projects : [];
      const storedProjectID = readStoredIndustryLedgerProjectID();
      setLedgerProjects(projects);
      setSelectedLedgerProjectId((current) => {
        const candidates = [preferredProjectId ?? 0, current, storedProjectID];
        for (const candidate of candidates) {
          if (candidate > 0 && projects.some((p) => p.id === candidate)) {
            return candidate;
          }
        }
        return Number(projects[0]?.id ?? 0);
      });
    } catch (e: unknown) {
      console.error("Industry projects load error:", e);
      onError?.(e instanceof Error ? e.message : "Failed to load industry projects");
      persistIndustryLedgerProjectID(0);
      setLedgerProjects([]);
      setSelectedLedgerProjectId(0);
      setLedgerData(null);
      setLedgerSnapshot(null);
      setSelectedLedgerTaskIDs([]);
      setSelectedLedgerJobIDs([]);
    } finally {
      setLedgerProjectsLoading(false);
      // Signal the Projects Overview panel to reload its own list too.
      bumpProjectList();
    }
  }, [isLoggedIn, onError, bumpProjectList]);

  const refreshLedger = useCallback(async (projectId: number) => {
    if (!isLoggedIn || projectId <= 0) {
      ledgerLoadSeqRef.current += 1;
      setLedgerData(null);
      setLedgerSnapshot(null);
      setSelectedLedgerTaskIDs([]);
      setSelectedLedgerJobIDs([]);
      return;
    }

    const loadSeq = ledgerLoadSeqRef.current + 1;
    ledgerLoadSeqRef.current = loadSeq;

    setLedgerLoading(true);
    setLedgerSnapshotLoading(true);
    setLedgerData(null);
    setLedgerSnapshot(null);
    setSelectedLedgerTaskIDs([]);
    setSelectedLedgerJobIDs([]);

    try {
      const [ledgerResult, snapshotResult] = await Promise.allSettled([
        getAuthIndustryLedger({ project_id: projectId, limit: 200 }),
        getAuthIndustryProjectSnapshot(projectId),
      ]);
      if (loadSeq !== ledgerLoadSeqRef.current) {
        return;
      }

      if (ledgerResult.status !== "fulfilled") {
        throw ledgerResult.reason;
      }
      setLedgerData(ledgerResult.value);
      setSelectedLedgerTaskIDs([]);
      setSelectedLedgerJobIDs([]);

      if (snapshotResult.status === "fulfilled") {
        setLedgerSnapshot(snapshotResult.value);
      } else {
        console.error("Industry snapshot load error:", snapshotResult.reason);
        setLedgerSnapshot(null);
      }
    } catch (e: unknown) {
      if (loadSeq !== ledgerLoadSeqRef.current) {
        return;
      }
      console.error("Industry ledger load error:", e);
      onError?.(e instanceof Error ? e.message : "Failed to load industry ledger");
      setLedgerData(null);
      setLedgerSnapshot(null);
      setSelectedLedgerTaskIDs([]);
      setSelectedLedgerJobIDs([]);
    } finally {
      if (loadSeq === ledgerLoadSeqRef.current) {
        setLedgerLoading(false);
        setLedgerSnapshotLoading(false);
      }
    }
  }, [isLoggedIn, onError]);

  // Reload the batch without blanking it — for background changes (EVE job
  // tracking) where refreshLedger's loading state would make the page jump
  // and collapse every expanded step.
  const reloadLedgerQuietly = useCallback(async (projectId: number) => {
    if (!isLoggedIn || projectId <= 0) return;
    const loadSeq = ledgerLoadSeqRef.current;
    try {
      const [ledger, snapshot] = await Promise.all([
        getAuthIndustryLedger({ project_id: projectId, limit: 200 }),
        getAuthIndustryProjectSnapshot(projectId),
      ]);
      // A full reload or batch switch started meanwhile: its result wins.
      if (loadSeq !== ledgerLoadSeqRef.current) return;
      setLedgerData(ledger);
      setLedgerSnapshot(snapshot);
    } catch (e) {
      console.error("Industry quiet reload:", e);
    }
  }, [isLoggedIn]);

  const industryTracking = useIndustryTracking(
    selectedLedgerProjectId,
    isLoggedIn,
    ledgerSnapshot,
    () => { void reloadLedgerQuietly(selectedLedgerProjectId); },
    (msg) => onError?.(msg),
  );
  const ledgerProjectNames = useMemo(
    () => new Map(ledgerProjects.map((p) => [p.id, p.name] as [number, string])),
    [ledgerProjects],
  );

  useEffect(() => {
    refreshLedgerProjects();
  }, [refreshLedgerProjects]);

  useEffect(() => {
    if (!isLoggedIn || selectedLedgerProjectId <= 0) {
      ledgerLoadSeqRef.current += 1;
      setLedgerData(null);
      setLedgerSnapshot(null);
      setSelectedLedgerTaskIDs([]);
      setSelectedLedgerJobIDs([]);
      return;
    }
    refreshLedger(selectedLedgerProjectId);
  }, [isLoggedIn, selectedLedgerProjectId, refreshLedger]);

  // pushPlannerWarnings deleted — planner warnings now route through the
  // toast system directly at their source callsites (addToast(..., "warning")).

  useEffect(() => {
    if (!isLoggedIn) {
      persistIndustryLedgerProjectID(0);
      return;
    }
    persistIndustryLedgerProjectID(selectedLedgerProjectId);
  }, [isLoggedIn, selectedLedgerProjectId]);

  // Owned-blueprint index — fetched once when the user is logged in and
  // reused for every analyze call so the analyzer's sub-tree recursion
  // uses each sub-material's OWN blueprint ME/TE. Without this the
  // Analysis tab silently disagreed with the Profitable Blueprints
  // scanner (which computes the same index server-side per scan) on any
  // build whose sub-components the user owns well-researched BPOs for.
  // Cached in state; a single failure is non-fatal (analysis falls back
  // to the legacy cascade — same behavior as an anonymous caller).
  const [switchingComponent, setSwitchingComponent] = useState("");
  const [ownedBlueprints, setOwnedBlueprints] = useState<
    Array<{
      product_type_id: number;
      me: number;
      te: number;
      is_bpo?: boolean;
      available_runs?: number;
    }>
  >([]);
  useEffect(() => {
    if (!isLoggedIn) {
      setOwnedBlueprints([]);
      return;
    }
    let cancelled = false;
    void (async () => {
      try {
        const resp = await getAuthIndustryOwnedBlueprints();
        if (cancelled) return;
        setOwnedBlueprints(
          resp.blueprints.map((b) => ({
            product_type_id: b.product_type_id,
            me: b.me,
            te: b.te,
            is_bpo: b.is_bpo,
            available_runs: b.available_runs,
          })),
        );
      } catch (e) {
        // Non-fatal: analyzer falls back to the legacy cascade if the
        // list is empty. Log for diagnostics but don't surface a toast —
        // this is a silent quality improvement, not a user action.
        // eslint-disable-next-line no-console
        console.warn("owned-blueprint index fetch failed", e);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [isLoggedIn]);

  useEffect(() => {
    setSelectedLedgerTaskIDs([]);
    setSelectedLedgerJobIDs([]);
    setPlannerWarnings([]);
    setLastLedgerPlanSummary("");
    setLastLedgerPlanPreview(null);
    setLastLedgerPlanPreviewPatch(null);
    setPlanDraftTasks([]);
    setPlanDraftJobs([]);
    setPlanDraftMaterials([]);
    setPlanDraftBlueprints([]);
    setPlanBuilderPage({
      tasks: 1,
      jobs: 1,
      materials: 1,
      blueprints: 1,
    });
    // Historically this effect force-navigated to the Projects overview on
    // every project change, which clobbered the Scanner's "add to project →
    // land in Plan tab" flow. Navigation is now the caller's responsibility;
    // this effect only resets planner draft state.
  }, [selectedLedgerProjectId]);

  useEffect(() => {
    if (selectedLedgerProjectId <= 0) {
      schedulerDefaultsProjectKeyRef.current = "";
      return;
    }
    const selectedProject = ledgerProjects.find((project) => project.id === selectedLedgerProjectId);
    const strategy = selectedProject?.strategy ?? "balanced";
    const projectKey = `${selectedLedgerProjectId}:${strategy}`;
    if (schedulerDefaultsProjectKeyRef.current === projectKey) {
      return;
    }
    schedulerDefaultsProjectKeyRef.current = projectKey;
    const defaults = schedulerDefaultsForStrategy(strategy);
    setSchedulerSlotCount(defaults.slotCount);
    setSchedulerMaxRunsPerJob(defaults.maxRunsPerJob);
    setSchedulerMaxDurationHours(defaults.maxDurationHours);
    setSchedulerQueueStatus(defaults.queueStatus);
  }, [selectedLedgerProjectId, ledgerProjects]);

  const handleCreateLedgerProject = useCallback(async () => {
    if (!isLoggedIn) return;
    const name = newLedgerProjectName.trim();
    if (!name) {
      addToast(t("industryLedgerEnterProjectName"), "warning", 2000);
      return;
    }
    setCreatingLedgerProject(true);
    try {
      const created = await createAuthIndustryProject({
        name,
        strategy: newLedgerProjectStrategy,
      });
      const createdProjectID = Number(created.project?.id ?? 0);
      setNewLedgerProjectName("");
      addToast(t("industryLedgerProjectCreated"), "success", 1800);
      if (createdProjectID > 0) {
        setSelectedLedgerProjectId(createdProjectID);
      }
      await refreshLedgerProjects(createdProjectID > 0 ? createdProjectID : undefined);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to create project";
      onError?.(msg);
      addToast(msg, "error", 2400);
    } finally {
      setCreatingLedgerProject(false);
    }
  }, [isLoggedIn, newLedgerProjectName, newLedgerProjectStrategy, addToast, onError, refreshLedgerProjects, t]);

  const handleSetLedgerTaskStatus = useCallback(async (taskId: number, status: IndustryTaskStatus) => {
    if (!isLoggedIn || selectedLedgerProjectId <= 0 || taskId <= 0) return;
    setUpdatingLedgerTaskId(taskId);
    try {
      await updateAuthIndustryTaskStatus({ task_id: taskId, status });
      addToast(`Task #${taskId} -> ${status}`, "success", 1500);
      await refreshLedger(selectedLedgerProjectId);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to update task status";
      onError?.(msg);
      addToast(msg, "error", 2500);
    } finally {
      setUpdatingLedgerTaskId(0);
    }
  }, [isLoggedIn, selectedLedgerProjectId, refreshLedger, addToast, onError]);

  const handleSetLedgerTaskPriority = useCallback(async (taskId: number, priority: number) => {
    if (!isLoggedIn || selectedLedgerProjectId <= 0 || taskId <= 0) return;
    const normalizedPriority = Number.isFinite(priority) ? Math.round(priority) : 0;
    setUpdatingLedgerTaskId(taskId);
    try {
      await updateAuthIndustryTaskPriority({ task_id: taskId, priority: normalizedPriority });
      addToast(`Task #${taskId} priority -> ${normalizedPriority}`, "success", 1500);
      await refreshLedger(selectedLedgerProjectId);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to update task priority";
      onError?.(msg);
      addToast(msg, "error", 2500);
    } finally {
      setUpdatingLedgerTaskId(0);
    }
  }, [isLoggedIn, selectedLedgerProjectId, refreshLedger, addToast, onError]);

  const toggleLedgerTaskSelection = useCallback((taskId: number, selected: boolean) => {
    setSelectedLedgerTaskIDs((prev) => {
      const next = new Set(prev);
      if (selected) {
        next.add(taskId);
      } else {
        next.delete(taskId);
      }
      return Array.from(next);
    });
  }, []);

  const handleBulkSetLedgerTaskStatus = useCallback(async (status: IndustryTaskStatus) => {
    if (!isLoggedIn || selectedLedgerProjectId <= 0) return;
    if (selectedLedgerTaskIDs.length === 0) {
      addToast("Select tasks first", "warning", 2000);
      return;
    }
    setUpdatingLedgerTasksBulk(true);
    try {
      const resp = await updateAuthIndustryTaskStatusBulk({
        task_ids: selectedLedgerTaskIDs,
        status,
      });
      addToast(`Updated ${resp.updated} tasks -> ${status}`, "success", 1800);
      await refreshLedger(selectedLedgerProjectId);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to bulk update tasks";
      onError?.(msg);
      addToast(msg, "error", 2500);
    } finally {
      setUpdatingLedgerTasksBulk(false);
    }
  }, [isLoggedIn, selectedLedgerProjectId, selectedLedgerTaskIDs, addToast, refreshLedger, onError]);

  const handleBulkSetLedgerTaskPriority = useCallback(async (priority: number) => {
    if (!isLoggedIn || selectedLedgerProjectId <= 0) return;
    if (selectedLedgerTaskIDs.length === 0) {
      addToast("Select tasks first", "warning", 2000);
      return;
    }
    const normalizedPriority = Number.isFinite(priority) ? Math.round(priority) : 0;
    setUpdatingLedgerTasksBulk(true);
    try {
      const resp = await updateAuthIndustryTaskPriorityBulk({
        task_ids: selectedLedgerTaskIDs,
        priority: normalizedPriority,
      });
      addToast(`Updated ${resp.updated} task priorities -> ${normalizedPriority}`, "success", 1800);
      await refreshLedger(selectedLedgerProjectId);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to bulk update task priorities";
      onError?.(msg);
      addToast(msg, "error", 2500);
    } finally {
      setUpdatingLedgerTasksBulk(false);
    }
  }, [isLoggedIn, selectedLedgerProjectId, selectedLedgerTaskIDs, addToast, refreshLedger, onError]);

  const handleSetLedgerJobStatus = useCallback(async (jobId: number, status: IndustryJobStatus) => {
    if (!isLoggedIn || selectedLedgerProjectId <= 0 || jobId <= 0) return;
    setUpdatingLedgerJobId(jobId);
    try {
      await updateAuthIndustryJobStatus({ job_id: jobId, status });
      addToast(t("industryLedgerJobUpdated", { id: jobId, status }), "success", 1500);
      await refreshLedger(selectedLedgerProjectId);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to update job status";
      onError?.(msg);
      addToast(msg, "error", 2500);
    } finally {
      setUpdatingLedgerJobId(0);
    }
  }, [isLoggedIn, selectedLedgerProjectId, refreshLedger, addToast, onError, t]);

  const toggleLedgerJobSelection = useCallback((jobId: number, selected: boolean) => {
    setSelectedLedgerJobIDs((prev) => {
      const next = new Set(prev);
      if (selected) {
        next.add(jobId);
      } else {
        next.delete(jobId);
      }
      return Array.from(next);
    });
  }, []);

  const handleBulkSetLedgerJobStatus = useCallback(async (status: IndustryJobStatus) => {
    if (!isLoggedIn || selectedLedgerProjectId <= 0) return;
    if (selectedLedgerJobIDs.length === 0) {
      addToast(t("industryLedgerSelectJobsFirst"), "warning", 2000);
      return;
    }
    setUpdatingLedgerJobsBulk(true);
    try {
      const resp = await updateAuthIndustryJobStatusBulk({
        job_ids: selectedLedgerJobIDs,
        status,
      });
      addToast(t("industryLedgerBulkUpdated", { count: resp.updated, status }), "success", 1800);
      await refreshLedger(selectedLedgerProjectId);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to bulk update jobs";
      onError?.(msg);
      addToast(msg, "error", 2500);
    } finally {
      setUpdatingLedgerJobsBulk(false);
    }
  }, [isLoggedIn, selectedLedgerProjectId, selectedLedgerJobIDs, addToast, refreshLedger, onError, t]);

  /**
   * Apply the scheduler settings to the jobs already committed on this
   * project. Only planned and queued rows are re-cut; anything the user has
   * installed, held, delivered or written off keeps its row and its id, and
   * its runs are deducted from what gets re-planned.
   */
  const handleResplitLedgerJobs = useCallback(async () => {
    if (!isLoggedIn || selectedLedgerProjectId <= 0) return;
    setResplittingLedgerJobs(true);
    try {
      const resp = await resplitAuthIndustryProjectJobs(selectedLedgerProjectId, {
        enabled: true,
        slot_count: Math.max(1, Math.min(64, Math.round(schedulerSlotCount || 1))),
        max_job_runs: Math.max(1, Math.round(schedulerMaxRunsPerJob || 1)),
        max_job_duration_seconds: Math.max(1, Math.round(schedulerMaxDurationHours || 1)) * 3600,
        queue_status: schedulerQueueStatus,
      });
      const s = resp.summary;
      if (s.jobs_created === 0 && s.jobs_removed === 0) {
        addToast(t("industryLedgerResplitJobsNoop"), "info", 2400);
      } else {
        addToast(
          t("industryLedgerResplitJobsDone")
            .replace("{created}", String(s.jobs_created))
            .replace("{removed}", String(s.jobs_removed))
            .replace("{preserved}", String(s.jobs_preserved)),
          "success",
          2800
        );
      }
      for (const warning of s.warnings ?? []) addToast(warning, "warning", 3200);
      await refreshLedger(selectedLedgerProjectId);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to recalculate jobs";
      onError?.(msg);
      addToast(msg, "error", 2600);
    } finally {
      setResplittingLedgerJobs(false);
    }
  }, [
    isLoggedIn,
    selectedLedgerProjectId,
    schedulerSlotCount,
    schedulerMaxRunsPerJob,
    schedulerMaxDurationHours,
    schedulerQueueStatus,
    addToast,
    refreshLedger,
    onError,
    t,
  ]);

  const handleRebalanceLedgerMaterialsFromInventory = useCallback(async () => {
    if (!isLoggedIn || selectedLedgerProjectId <= 0) return;
    setRebalancingLedgerMaterials(true);
    try {
      const locationIDs = rebalanceUseSelectedStation && selectedStationId > 0
        ? [selectedStationId]
        : [];
      const resp = await rebalanceAuthIndustryProjectMaterials(selectedLedgerProjectId, {
        scope: rebalanceInventoryScope,
        lookback_days: Math.max(1, Math.min(365, Math.round(rebalanceLookbackDays || 180))),
        strategy: rebalanceStrategy,
        warehouse_scope: rebalanceWarehouseScope,
        location_ids: locationIDs,
      });
      const s = resp.summary;
      addToast(
        `Rebalanced ${s.updated} rows · stock ${s.allocated_available.toLocaleString()} · missing ${s.remaining_missing_qty.toLocaleString()}`,
        "success",
        2400
      );
      await refreshLedger(selectedLedgerProjectId);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to rebalance materials from inventory";
      onError?.(msg);
      addToast(msg, "error", 2600);
    } finally {
      setRebalancingLedgerMaterials(false);
    }
  }, [
    isLoggedIn,
    selectedLedgerProjectId,
    rebalanceUseSelectedStation,
    selectedStationId,
    rebalanceInventoryScope,
    rebalanceLookbackDays,
    rebalanceStrategy,
    rebalanceWarehouseScope,
    addToast,
    refreshLedger,
    onError,
  ]);

  const handleSyncLedgerBlueprintPoolFromAssets = useCallback(async () => {
    if (!isLoggedIn || selectedLedgerProjectId <= 0) return;
    setSyncingLedgerBlueprintPool(true);
    try {
      const locationIDs = rebalanceUseSelectedStation && selectedStationId > 0
        ? [selectedStationId]
        : [];
      const resp = await syncAuthIndustryProjectBlueprintPool(selectedLedgerProjectId, {
        scope: rebalanceInventoryScope,
        default_bpc_runs: Math.max(1, Math.min(1000, Math.round(blueprintSyncDefaultBPCRuns || 1))),
        location_ids: locationIDs,
      });
      const s = resp.summary;
      const bpChars = s.blueprints_endpoint_characters ?? 0;
      const fallbackChars = s.assets_fallback_characters ?? 0;
      const sourceNote = fallbackChars > 0
        ? ` (bp:${bpChars} fallback:${fallbackChars})`
        : bpChars > 0
          ? ` (bp:${bpChars})`
          : "";
      addToast(
        `BP sync: ${s.blueprints_upserted} upserted (${s.blueprints_detected} detected, ${s.assets_scanned} assets scanned${sourceNote})`,
        "success",
        2600
      );
      if (Array.isArray(s.warnings) && s.warnings.length > 0) {
        addToast(s.warnings.slice(0, 2).join(" | "), "warning", 3200);
      }
      await refreshLedger(selectedLedgerProjectId);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to sync owned blueprints";
      onError?.(msg);
      addToast(msg, "error", 2600);
    } finally {
      setSyncingLedgerBlueprintPool(false);
    }
  }, [
    isLoggedIn,
    selectedLedgerProjectId,
    rebalanceUseSelectedStation,
    selectedStationId,
    rebalanceInventoryScope,
    blueprintSyncDefaultBPCRuns,
    addToast,
    refreshLedger,
    onError,
  ]);

  // Materials footer exports — CSV of the full material_diff, and an EVE
  // Multi-Buy plaintext dump. Extracted from the deleted MaterialDiffPanel
  // and rewritten to operate directly on ledgerSnapshot.material_diff.
  const handleExportOpsMaterialsCSV = useCallback(() => {
    const diff = ledgerSnapshot?.material_diff ?? [];
    if (diff.length === 0) {
      addToast(t("industryLedgerMaterialNoRowsExport"), "warning", 2000);
      return;
    }
    const csvEscape = (s: string) => (/[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s);
    const header = ["type_id", "type_name", "required_qty", "stock_qty", "buy_qty", "build_qty", "missing_qty"];
    const rows = diff.map((row) => [
      String(row.type_id || 0),
      csvEscape(String(row.type_name || `Type ${row.type_id}`)),
      String(row.required_qty || 0),
      String(row.available_qty || 0),
      String(row.buy_qty || 0),
      String(row.build_qty || 0),
      String(row.missing_qty || 0),
    ]);
    const content = [header.join(","), ...rows.map((r) => r.join(","))].join("\n");
    const blob = new Blob([content], { type: "text/csv;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `industry-shopping-diff-${Date.now()}.csv`;
    document.body.appendChild(a);
    try { a.click(); } finally { a.remove(); URL.revokeObjectURL(url); }
    addToast(t("industryLedgerMaterialCSVExported", { count: diff.length }), "success", 1800);
  }, [ledgerSnapshot, addToast, t]);

  const handleExportOpsMaterialsMultibuy = useCallback(async () => {
    const diff = ledgerSnapshot?.material_diff ?? [];
    const lines = diff
      .map((row) => {
        // Only what is still to buy: need − have − built in this batch.
        const qty = materialDiffToAcquireQty(row);
        if (qty <= 0) return "";
        const name = String(row.type_name || `Type ${row.type_id}`).trim();
        return name ? `${name}\t${qty}` : "";
      })
      .filter((line) => line.length > 0);
    if (lines.length === 0) {
      addToast(t("industryLedgerMaterialNoRowsMultibuy"), "warning", 2000);
      return;
    }
    const payload = lines.join("\n");
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(payload);
        addToast(t("industryLedgerMaterialMultibuyCopied", { count: lines.length }), "success", 2000);
        return;
      }
    } catch { /* fall through to download */ }
    const blob = new Blob([payload], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `industry-multibuy-${Date.now()}.txt`;
    document.body.appendChild(a);
    try { a.click(); } finally { a.remove(); URL.revokeObjectURL(url); }
    addToast(t("industryLedgerMaterialMultibuyExported", { count: lines.length }), "success", 2000);
  }, [ledgerSnapshot, addToast, t]);

  const handleCheckCurrentIndustryCoverage = useCallback(async () => {
    if (!isLoggedIn || !result) return;
    const needs = buildIndustryCoverageNeeds(result);
    if (needs.materials.length === 0 && needs.blueprints.length === 0) {
      addToast("No material or blueprint rows to check", "warning", 2200);
      return;
    }
    setIndustryCoverageLoading(true);
    try {
      const locationIDs = rebalanceUseSelectedStation && selectedStationId > 0
        ? [selectedStationId]
        : [];
      const resp = await getAuthIndustryCoverage({
        scope: rebalanceInventoryScope,
        default_bpc_runs: Math.max(1, Math.min(1000, Math.round(blueprintSyncDefaultBPCRuns || 1))),
        location_ids: locationIDs,
        materials: needs.materials,
        blueprints: needs.blueprints,
        include_corp_blueprints: coverageIncludeCorpBlueprints,
      });
      setIndustryCoverage(resp.coverage);
      const s = resp.summary;
      setIndustryCoverageMeta(
        `${s.scope} / ${s.characters_used}/${s.characters} chars / ${s.assets_scanned} assets / ${s.blueprint_rows_scanned} bp rows`
      );
      const c = resp.coverage.summary;
      addToast(
        `Coverage: ${c.materials_covered}/${c.materials} materials, ${c.blueprints_ready}/${c.blueprints} blueprints`,
        c.can_start_now ? "success" : "warning",
        2600
      );
      const warnings = resp.coverage.warnings ?? resp.summary.warnings ?? [];
      if (warnings.length > 0) {
        addToast(warnings.slice(0, 2).join(" | "), "warning", 3200);
      }
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : "Failed to check industry coverage";
      onError?.(msg);
      addToast(msg, "error", 2600);
    } finally {
      setIndustryCoverageLoading(false);
    }
  }, [
    isLoggedIn,
    result,
    rebalanceUseSelectedStation,
    selectedStationId,
    rebalanceInventoryScope,
    blueprintSyncDefaultBPCRuns,
    coverageIncludeCorpBlueprints,
    addToast,
    onError,
  ]);

  const buildAutoPlanPatch = useCallback((): IndustryPlanPatch | null => {
    if (!result || !selectedItem) {
      return null;
    }
    const patch = buildIndustryPlanPatch({
      result,
      productTypeID: selectedItem.type_id,
      productName: selectedItem.type_name,
      runs,
      me,
      te,
      systemName,
      stationID: selectedStationId || 0,
      ownBlueprint,
      replace: replaceLedgerPlanOnApply,
    });
    const withCoverage = applyCoverageToIndustryPlanPatch(patch, industryCoverage);
    return jobSplitLimits ? applyJobSplitToIndustryPlanPatch(withCoverage, jobSplitLimits) : withCoverage;
  }, [
    result,
    selectedItem,
    runs,
    me,
    te,
    systemName,
    selectedStationId,
    ownBlueprint,
    replaceLedgerPlanOnApply,
    industryCoverage,
    jobSplitLimits,
  ]);

  const seedVisualPlanBuilderFromPatch = useCallback((patch: IndustryPlanPatch) => {
    setPlanDraftTasks(Array.isArray(patch.tasks) ? patch.tasks : []);
    setPlanDraftJobs(Array.isArray(patch.jobs) ? patch.jobs : []);
    setPlanDraftMaterials(Array.isArray(patch.materials) ? patch.materials : []);
    setPlanDraftBlueprints(Array.isArray(patch.blueprints) ? patch.blueprints : []);
  }, []);

  const seedVisualPlanBuilderFromSnapshot = useCallback((snapshot: IndustryProjectSnapshot) => {
    const tasks: IndustryTaskPlanInput[] = (snapshot.tasks ?? []).map((task) => ({
      task_id: task.id,
      parent_task_id: task.parent_task_id,
      name: task.name,
      activity: task.activity,
      product_type_id: task.product_type_id,
      target_runs: task.target_runs,
      planned_start: task.planned_start,
      planned_end: task.planned_end,
      priority: task.priority,
      status: task.status,
      constraints: task.constraints,
    }));

    const jobs: IndustryJobPlanInput[] = (snapshot.jobs ?? []).map((job) => ({
      task_id: job.task_id,
      character_id: job.character_id,
      facility_id: job.facility_id,
      activity: job.activity,
      runs: job.runs,
      duration_seconds: job.duration_seconds,
      cost_isk: job.cost_isk,
      status: job.status,
      started_at: job.started_at,
      finished_at: job.finished_at,
      external_job_id: job.external_job_id,
      notes: job.notes,
    }));

    const materials: IndustryMaterialPlanInput[] = (snapshot.materials ?? []).map((material) => ({
      task_id: material.task_id,
      type_id: material.type_id,
      type_name: material.type_name,
      required_qty: material.required_qty,
      available_qty: material.available_qty,
      buy_qty: material.buy_qty,
      build_qty: material.build_qty,
      unit_cost_isk: material.unit_cost_isk,
      source: material.source,
    }));

    const blueprints: IndustryBlueprintPoolInput[] = (snapshot.blueprints ?? []).map((bp) => ({
      blueprint_type_id: bp.blueprint_type_id,
      blueprint_name: bp.blueprint_name,
      location_id: bp.location_id,
      quantity: bp.quantity,
      me: bp.me,
      te: bp.te,
      is_bpo: bp.is_bpo,
      available_runs: bp.available_runs,
    }));

    setPlanDraftTasks(tasks);
    setPlanDraftJobs(jobs);
    setPlanDraftMaterials(materials);
    setPlanDraftBlueprints(blueprints);
  }, []);

  const buildVisualPlanPatch = useCallback((): IndustryPlanPatch => {
    const tasks = planDraftTasks
      .filter((task) => (task.name ?? "").trim().length > 0)
      .map((task) => ({
        ...task,
        name: task.name.trim(),
      }));
    const jobs = planDraftJobs.filter((job) => (job.activity ?? "").trim().length > 0);
    const materials = planDraftMaterials.filter((material) => Number(material.type_id) > 0);
    const blueprints = planDraftBlueprints.filter((bp) => Number(bp.blueprint_type_id) > 0);
    return {
      replace: replaceLedgerPlanOnApply,
      project_status: "planned",
      tasks,
      jobs,
      materials,
      blueprints,
    };
  }, [planDraftTasks, planDraftJobs, planDraftMaterials, planDraftBlueprints, replaceLedgerPlanOnApply]);

  const hasVisualPlanRows = useMemo(
    () => planDraftTasks.length > 0 || planDraftJobs.length > 0 || planDraftMaterials.length > 0 || planDraftBlueprints.length > 0,
    [planDraftTasks, planDraftJobs, planDraftMaterials, planDraftBlueprints]
  );

  const effectivePlanBuilderPageSize = Math.max(1, planBuilderPageSize);

  const planBuilderTotalPages = useMemo(
    () => ({
      tasks: Math.max(1, Math.ceil(planDraftTasks.length / effectivePlanBuilderPageSize)),
      jobs: Math.max(1, Math.ceil(planDraftJobs.length / effectivePlanBuilderPageSize)),
      materials: Math.max(1, Math.ceil(planDraftMaterials.length / effectivePlanBuilderPageSize)),
      blueprints: Math.max(1, Math.ceil(planDraftBlueprints.length / effectivePlanBuilderPageSize)),
    }),
    [
      planDraftTasks.length,
      planDraftJobs.length,
      planDraftMaterials.length,
      planDraftBlueprints.length,
      effectivePlanBuilderPageSize,
    ]
  );

  useEffect(() => {
    setPlanBuilderPage((prev) => ({
      tasks: Math.min(Math.max(1, prev.tasks || 1), planBuilderTotalPages.tasks),
      jobs: Math.min(Math.max(1, prev.jobs || 1), planBuilderTotalPages.jobs),
      materials: Math.min(Math.max(1, prev.materials || 1), planBuilderTotalPages.materials),
      blueprints: Math.min(Math.max(1, prev.blueprints || 1), planBuilderTotalPages.blueprints),
    }));
  }, [planBuilderTotalPages]);

  const taskPageStart = planBuilderCompactMode ? (planBuilderPage.tasks - 1) * effectivePlanBuilderPageSize : 0;
  const jobPageStart = planBuilderCompactMode ? (planBuilderPage.jobs - 1) * effectivePlanBuilderPageSize : 0;
  const materialPageStart = planBuilderCompactMode ? (planBuilderPage.materials - 1) * effectivePlanBuilderPageSize : 0;
  const blueprintPageStart = planBuilderCompactMode ? (planBuilderPage.blueprints - 1) * effectivePlanBuilderPageSize : 0;

  const visiblePlanDraftTasks = useMemo(
    () => (planBuilderCompactMode
      ? planDraftTasks.slice(taskPageStart, taskPageStart + effectivePlanBuilderPageSize)
      : planDraftTasks),
    [planBuilderCompactMode, planDraftTasks, taskPageStart, effectivePlanBuilderPageSize]
  );

  const visiblePlanDraftJobs = useMemo(
    () => (planBuilderCompactMode
      ? planDraftJobs.slice(jobPageStart, jobPageStart + effectivePlanBuilderPageSize)
      : planDraftJobs),
    [planBuilderCompactMode, planDraftJobs, jobPageStart, effectivePlanBuilderPageSize]
  );

  const visiblePlanDraftMaterials = useMemo(
    () => (planBuilderCompactMode
      ? planDraftMaterials.slice(materialPageStart, materialPageStart + effectivePlanBuilderPageSize)
      : planDraftMaterials),
    [planBuilderCompactMode, planDraftMaterials, materialPageStart, effectivePlanBuilderPageSize]
  );

  const visiblePlanDraftBlueprints = useMemo(
    () => (planBuilderCompactMode
      ? planDraftBlueprints.slice(blueprintPageStart, blueprintPageStart + effectivePlanBuilderPageSize)
      : planDraftBlueprints),
    [planBuilderCompactMode, planDraftBlueprints, blueprintPageStart, effectivePlanBuilderPageSize]
  );

  const planTaskBlueprintOptions = useMemo(() => (
    planDraftBlueprints
      .map((bp, idx) => {
        const blueprintTypeID = Number(bp.blueprint_type_id) || 0;
        const blueprintLocationID = Number(bp.location_id) || 0;
        if (blueprintTypeID <= 0) return null;
        const meValue = Number(bp.me) || 0;
        const teValue = Number(bp.te) || 0;
        const runsValue = Number(bp.available_runs) || 0;
        const qtyValue = Number(bp.quantity) || 0;
        const name = (bp.blueprint_name ?? "").trim();
        const labelName = name || `BP ${blueprintTypeID}`;
        const label = `${labelName} [${blueprintTypeID}] @${blueprintLocationID || "any"} ${bp.is_bpo ? "BPO" : "BPC"} runs:${runsValue} qty:${qtyValue} ME:${meValue} TE:${teValue}`;
        return {
          value: `${idx}:${blueprintTypeID}:${blueprintLocationID}`,
          label,
          blueprintTypeID,
          blueprintLocationID,
          me: meValue,
          te: teValue,
        };
      })
      .filter((row): row is {
        value: string;
        label: string;
        blueprintTypeID: number;
        blueprintLocationID: number;
        me: number;
        te: number;
      } => row !== null)
  ), [planDraftBlueprints]);

  const planTaskBlueprintOptionByPair = useMemo(() => {
    const byPair = new Map<string, string>();
    for (const option of planTaskBlueprintOptions) {
      const key = `${option.blueprintTypeID}:${option.blueprintLocationID}`;
      if (!byPair.has(key)) {
        byPair.set(key, option.value);
      }
    }
    return byPair;
  }, [planTaskBlueprintOptions]);

  const planTaskBlueprintOptionByType = useMemo(() => {
    const byType = new Map<number, string>();
    for (const option of planTaskBlueprintOptions) {
      if (!byType.has(option.blueprintTypeID)) {
        byType.set(option.blueprintTypeID, option.value);
      }
    }
    return byType;
  }, [planTaskBlueprintOptions]);

  const visualTaskBlueprintBindingStats = useMemo(() => {
    let none = 0;
    let exact = 0;
    let fallback = 0;
    let missing = 0;
    for (const task of planDraftTasks) {
      const bpTypeID = taskConstraintNumber(task.constraints, "blueprint_type_id");
      const bpLocationID = taskConstraintNumber(task.constraints, "blueprint_location_id");
      if (bpTypeID <= 0) {
        none++;
        continue;
      }
      if (planTaskBlueprintOptionByPair.has(`${bpTypeID}:${bpLocationID}`)) {
        exact++;
        continue;
      }
      if (planTaskBlueprintOptionByType.has(bpTypeID)) {
        fallback++;
        continue;
      }
      missing++;
    }
    return {
      total: planDraftTasks.length,
      none,
      exact,
      fallback,
      missing,
    };
  }, [planDraftTasks, planTaskBlueprintOptionByPair, planTaskBlueprintOptionByType]);

  const taskStatusBoard = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const task of ledgerSnapshot?.tasks ?? []) {
      const key = String(task.status || "planned");
      counts[key] = (counts[key] || 0) + 1;
    }
    return counts;
  }, [ledgerSnapshot]);

  const jobStatusBoard = useMemo(() => {
    const counts: Record<string, number> = {};
    if (ledgerSnapshot && ledgerSnapshot.jobs.length > 0) {
      for (const job of ledgerSnapshot.jobs) {
        const key = String(job.status || "planned");
        counts[key] = (counts[key] || 0) + 1;
      }
      return counts;
    }
    if (ledgerData && ledgerData.entries.length > 0) {
      for (const row of ledgerData.entries) {
        const key = String(row.status || "planned");
        counts[key] = (counts[key] || 0) + 1;
      }
      return counts;
    }
    if (ledgerData) {
      counts.planned = ledgerData.planned || 0;
      counts.active = ledgerData.active || 0;
      counts.completed = ledgerData.completed || 0;
      counts.failed = ledgerData.failed || 0;
      counts.cancelled = ledgerData.cancelled || 0;
    }
    return counts;
  }, [ledgerSnapshot, ledgerData]);

  const taskStatusTotal = useMemo(
    () => Object.values(taskStatusBoard).reduce((sum, value) => sum + (Number(value) || 0), 0),
    [taskStatusBoard]
  );
  const taskStatusDone = (taskStatusBoard.completed || 0) + (taskStatusBoard.cancelled || 0);
  const taskStatusDonePct = taskStatusTotal > 0
    ? Math.round((taskStatusDone / taskStatusTotal) * 100)
    : 0;

  const jobStatusTotal = useMemo(
    () => Object.values(jobStatusBoard).reduce((sum, value) => sum + (Number(value) || 0), 0),
    [jobStatusBoard]
  );
  const jobStatusDone = (jobStatusBoard.completed || 0) + (jobStatusBoard.cancelled || 0) + (jobStatusBoard.failed || 0);
  const jobStatusDonePct = jobStatusTotal > 0
    ? Math.round((jobStatusDone / jobStatusTotal) * 100)
    : 0;

  const materialCoverageTotals = useMemo(() => {
    let required = 0;
    let stock = 0;
    let buy = 0;
    let build = 0;
    let missing = 0;
    for (const row of ledgerSnapshot?.material_diff ?? []) {
      required += Number(row.required_qty) || 0;
      stock += Number(row.available_qty) || 0;
      buy += Number(row.buy_qty) || 0;
      build += Number(row.build_qty) || 0;
      missing += Number(row.missing_qty) || 0;
    }
    return { required, stock, buy, build, missing };
  }, [ledgerSnapshot]);

  const taskDependencyBoard = useMemo<IndustryTaskDependencyBoard>(() => {
    const tasks = ledgerSnapshot?.tasks ?? [];
    const byID = new Map<number, typeof tasks[number]>();
    for (const task of tasks) {
      byID.set(task.id, task);
    }

    const childrenByParent = new Map<number, number[]>();
    const indegreeByID = new Map<number, number>();
    const durationSecByID = new Map<number, number>();
    const predecessorByID = new Map<number, number>();
    const parentByTaskID: Record<number, number> = {};
    const parentMissingByTaskID: Record<number, boolean> = {};
    const rows: Array<{
      child_id: number;
      child_name: string;
      child_status: string;
      parent_id: number;
      parent_name: string;
      parent_status: string;
      parent_missing: boolean;
    }> = [];
    const orphanTaskIDs = new Set<number>();
    let edgeCount = 0;
    let selfLinkCount = 0;

    for (const task of tasks) {
      indegreeByID.set(task.id, 0);
      const startMs = new Date(task.planned_start || "").getTime();
      const endMs = new Date(task.planned_end || "").getTime();
      const duration = Number.isFinite(startMs) && Number.isFinite(endMs) && endMs > startMs
        ? Math.round((endMs - startMs) / 1000)
        : 0;
      durationSecByID.set(task.id, duration);
    }

    for (const task of tasks) {
      const parentID = Number(task.parent_task_id) || 0;
      if (parentID <= 0) {
        continue;
      }
      if (parentID === task.id) {
        selfLinkCount++;
        rows.push({
          child_id: task.id,
          child_name: task.name || `Task ${task.id}`,
          child_status: task.status || "planned",
          parent_id: parentID,
          parent_name: "self",
          parent_status: task.status || "planned",
          parent_missing: true,
        });
        parentByTaskID[task.id] = parentID;
        parentMissingByTaskID[task.id] = true;
        continue;
      }
      const parent = byID.get(parentID);
      if (!parent) {
        orphanTaskIDs.add(task.id);
        rows.push({
          child_id: task.id,
          child_name: task.name || `Task ${task.id}`,
          child_status: task.status || "planned",
          parent_id: parentID,
          parent_name: `Missing ${parentID}`,
          parent_status: "missing",
          parent_missing: true,
        });
        parentByTaskID[task.id] = parentID;
        parentMissingByTaskID[task.id] = true;
        continue;
      }
      const children = childrenByParent.get(parentID) ?? [];
      children.push(task.id);
      childrenByParent.set(parentID, children);
      indegreeByID.set(task.id, (indegreeByID.get(task.id) || 0) + 1);
      edgeCount++;
      parentByTaskID[task.id] = parentID;
      rows.push({
        child_id: task.id,
        child_name: task.name || `Task ${task.id}`,
        child_status: task.status || "planned",
        parent_id: parent.id,
        parent_name: parent.name || `Task ${parent.id}`,
        parent_status: parent.status || "planned",
        parent_missing: false,
      });
    }

    const rootCount = tasks.filter((task) => (indegreeByID.get(task.id) || 0) === 0).length;
    const leafCount = tasks.filter((task) => !(childrenByParent.get(task.id)?.length)).length;

    const indegreeWorking = new Map(indegreeByID);
    const queue: number[] = [];
    const depthByID = new Map<number, number>();
    const pathSecByID = new Map<number, number>();
    for (const task of tasks) {
      if ((indegreeWorking.get(task.id) || 0) === 0) {
        queue.push(task.id);
        depthByID.set(task.id, 1);
        pathSecByID.set(task.id, durationSecByID.get(task.id) || 0);
      }
    }
    let processed = 0;
    while (queue.length > 0) {
      const currentID = queue.shift() || 0;
      if (!currentID) continue;
      processed++;
      const currentDepth = depthByID.get(currentID) || 1;
      const currentPathSec = pathSecByID.get(currentID) || (durationSecByID.get(currentID) || 0);
      const children = childrenByParent.get(currentID) ?? [];
      for (const childID of children) {
        const nextDepth = Math.max(depthByID.get(childID) || 1, currentDepth + 1);
        depthByID.set(childID, nextDepth);
        const childDuration = durationSecByID.get(childID) || 0;
        const existingPath = pathSecByID.get(childID) || childDuration;
        const candidatePath = currentPathSec + childDuration;
        if (candidatePath > existingPath || (candidatePath === existingPath && !predecessorByID.has(childID))) {
          pathSecByID.set(childID, candidatePath);
          predecessorByID.set(childID, currentID);
        }
        const nextIn = (indegreeWorking.get(childID) || 0) - 1;
        indegreeWorking.set(childID, nextIn);
        if (nextIn === 0) {
          queue.push(childID);
        }
      }
    }

    const maxDepth = depthByID.size > 0
      ? Math.max(...Array.from(depthByID.values()))
      : 0;
    const criticalPathSec = pathSecByID.size > 0
      ? Math.max(...Array.from(pathSecByID.values()))
      : 0;
    let criticalEndTaskID = 0;
    for (const [taskID, pathSec] of pathSecByID.entries()) {
      if (pathSec === criticalPathSec) {
        criticalEndTaskID = taskID;
      }
    }
    const criticalTaskIDSet = new Set<number>();
    let walkID = criticalEndTaskID;
    while (walkID > 0 && !criticalTaskIDSet.has(walkID)) {
      criticalTaskIDSet.add(walkID);
      walkID = predecessorByID.get(walkID) || 0;
    }
    const cycleCount = Math.max(0, tasks.length - processed);

    rows.sort((a, b) => {
      if (a.parent_missing !== b.parent_missing) return a.parent_missing ? -1 : 1;
      return a.child_id - b.child_id;
    });

    // The real prerequisite graph: edges inferred from the committed rows
    // (which is what repairs projects committed before the planner started
    // writing parent_task_id) merged with the persisted scalar column. Kept
    // separate from parent_by_task so the Gantt / critical-path maths above
    // keeps operating on exactly the edges it always has.
    const prereqsByTaskID = inferTaskPrerequisites(ledgerSnapshot);
    for (const [childID, parentID] of Object.entries(parentByTaskID)) {
      if (parentMissingByTaskID[Number(childID)]) continue;
      const key = Number(childID);
      const list = (prereqsByTaskID[key] ??= []);
      if (!list.includes(parentID)) list.push(parentID);
    }

    return {
      total_tasks: tasks.length,
      total_edges: edgeCount,
      roots: rootCount,
      leaves: leafCount,
      max_depth: maxDepth,
      critical_path_sec: criticalPathSec,
      orphans: orphanTaskIDs.size,
      cycles: cycleCount,
      self_links: selfLinkCount,
      // Stages follow every prerequisite, so a step waiting on a component that
      // was added later doesn't sit under "can start now".
      depth_by_task: taskStages(tasks.map((task) => task.id), prereqsByTaskID),
      parent_by_task: parentByTaskID,
      prereqs_by_task: prereqsByTaskID,
      parent_missing_by_task: parentMissingByTaskID,
      critical_task_ids: criticalTaskIDSet,
      rows,
    };
  }, [ledgerSnapshot]);

  const togglePlanBuilderSection = useCallback((section: PlanBuilderSection) => {
    setPlanBuilderCollapsed((prev) => ({ ...prev, [section]: !prev[section] }));
  }, []);

  const changePlanBuilderPage = useCallback((section: PlanBuilderSection, nextPage: number) => {
    setPlanBuilderPage((prev) => ({ ...prev, [section]: Math.max(1, nextPage) }));
  }, []);

  const handleGeneratePlanDraft = useCallback(() => {
    const patch = buildAutoPlanPatch();
    if (!patch) {
      addToast(t("industryLedgerRunAnalysisFirst"), "warning", 2200);
      return;
    }
    seedVisualPlanBuilderFromPatch(patch);
    setUseVisualPlanBuilder(true);
    setLastLedgerPlanPreview(null);
    setLastLedgerPlanPreviewPatch(null);
    addToast(t("industryLedgerBuilderSeeded"), "success", 1600);
  }, [buildAutoPlanPatch, seedVisualPlanBuilderFromPatch, addToast, t]);

  const handleSeedCurrentIndustryPlanFromAnalysis = useCallback(() => {
    handleGeneratePlanDraft();
    setIndustryTab("batch");
  }, [handleGeneratePlanDraft, setIndustryTab]);

  // buildLedgerPlanPatchToSend deleted — Plan tab is gone; the scanner
  // panel builds and commits its own patch inline via commitBatchToProject.

  const visibleLedgerTaskIDs = useMemo(
    () => (ledgerSnapshot?.tasks ?? []).map((task) => task.id),
    [ledgerSnapshot]
  );

  const selectedLedgerTaskIDSet = useMemo(
    () => new Set(selectedLedgerTaskIDs),
    [selectedLedgerTaskIDs]
  );

  const allVisibleLedgerTasksSelected = useMemo(() => (
    visibleLedgerTaskIDs.length > 0 &&
    visibleLedgerTaskIDs.every((taskID) => selectedLedgerTaskIDSet.has(taskID))
  ), [visibleLedgerTaskIDs, selectedLedgerTaskIDSet]);

  const handleSelectAllVisibleLedgerTasks = useCallback((selected: boolean) => {
    if (!selected) {
      setSelectedLedgerTaskIDs([]);
      return;
    }
    setSelectedLedgerTaskIDs(visibleLedgerTaskIDs);
  }, [visibleLedgerTaskIDs]);

  const visibleLedgerJobIDs = useMemo(
    () => (ledgerData?.entries ?? []).map((entry) => entry.job_id),
    [ledgerData]
  );

  const selectedLedgerJobIDSet = useMemo(
    () => new Set(selectedLedgerJobIDs),
    [selectedLedgerJobIDs]
  );

  const allVisibleLedgerJobsSelected = useMemo(() => (
    visibleLedgerJobIDs.length > 0 &&
    visibleLedgerJobIDs.every((jobID) => selectedLedgerJobIDSet.has(jobID))
  ), [visibleLedgerJobIDs, selectedLedgerJobIDSet]);

  const handleSelectAllVisibleLedgerJobs = useCallback((selected: boolean) => {
    if (!selected) {
      setSelectedLedgerJobIDs([]);
      return;
    }
    setSelectedLedgerJobIDs(visibleLedgerJobIDs);
  }, [visibleLedgerJobIDs]);

  const handleLoadLedgerSnapshotToBuilder = useCallback(() => {
    if (!ledgerSnapshot) {
      addToast(t("industryLedgerNoSnapshot"), "warning", 2000);
      return;
    }
    seedVisualPlanBuilderFromSnapshot(ledgerSnapshot);
    setUseVisualPlanBuilder(true);
    setLastLedgerPlanPreview(null);
    setLastLedgerPlanPreviewPatch(null);
    addToast(t("industryLedgerSnapshotLoaded"), "success", 1800);
  }, [ledgerSnapshot, seedVisualPlanBuilderFromSnapshot, addToast, t]);

  // Auto-load the committed snapshot into the visual builder when the user
  // switches projects, so refreshing the page or picking a project from the
  // Overview lands them on a populated planner instead of empty tables.
  // Guarded to fire once per project switch, and only when the builder has
  // no in-flight draft (so we don't clobber unsaved edits).
  const autoSeededProjectRef = useRef<number>(0);
  useEffect(() => {
    if (selectedLedgerProjectId <= 0) {
      autoSeededProjectRef.current = 0;
      return;
    }
    if (autoSeededProjectRef.current === selectedLedgerProjectId) return;
    if (!ledgerSnapshot) return;
    if (ledgerSnapshot.project?.id !== selectedLedgerProjectId) return;
    const builderHasRows =
      planDraftTasks.length > 0 ||
      planDraftJobs.length > 0 ||
      planDraftMaterials.length > 0 ||
      planDraftBlueprints.length > 0;
    if (builderHasRows) {
      // Draft in flight — mark this project seen so we don't override later.
      autoSeededProjectRef.current = selectedLedgerProjectId;
      return;
    }
    autoSeededProjectRef.current = selectedLedgerProjectId;
    seedVisualPlanBuilderFromSnapshot(ledgerSnapshot);
    setUseVisualPlanBuilder(true);
  }, [
    ledgerSnapshot,
    selectedLedgerProjectId,
    planDraftTasks.length,
    planDraftJobs.length,
    planDraftMaterials.length,
    planDraftBlueprints.length,
    seedVisualPlanBuilderFromSnapshot,
  ]);

  // handlePreviewCurrentAnalysisToLedgerPlan deleted — Plan tab is gone;
  // pre-commit preview lives inline in Discover's MaterialsPreviewPanel.

  // handleApplyCurrentAnalysisToLedgerPlan deleted — Plan tab is gone;
  // Discover's inline commit footer is the sole apply path now.

  // handleApplyLastPreviewToLedgerPlan deleted — Plan tab is gone; the
  // preview→apply workflow it drove was moved into Discover's inline
  // commit flow (preview happens reactively; commit is one click).

  const addVisualTaskRow = useCallback(() => {
    const topBlueprintTypeID = result?.material_tree?.blueprint?.blueprint_type_id ?? 0;
    setPlanDraftTasks((prev) => [
      ...prev,
      {
        name: selectedItem ? `Build ${selectedItem.type_name}` : "New task",
        activity: "manufacturing",
        product_type_id: selectedItem?.type_id ?? 0,
        target_runs: runs,
        priority: 100,
        status: "planned",
        constraints: {
          me,
          te,
          station_id: selectedStationId || 0,
          blueprint_type_id: topBlueprintTypeID || 0,
          blueprint_location_id: selectedStationId || 0,
        },
      },
    ]);
  }, [selectedItem, runs, result, me, te, selectedStationId]);

  const addVisualJobRow = useCallback(() => {
    setPlanDraftJobs((prev) => [
      ...prev,
      {
        activity: "manufacturing",
        runs,
        duration_seconds: result?.manufacturing_time ?? 0,
        cost_isk: result?.total_job_cost ?? 0,
        status: "planned",
        notes: "",
      },
    ]);
  }, [runs, result]);

  const addVisualMaterialRow = useCallback(() => {
    setPlanDraftMaterials((prev) => [
      ...prev,
      {
        type_id: 0,
        type_name: "",
        required_qty: 0,
        available_qty: 0,
        buy_qty: 0,
        build_qty: 0,
        unit_cost_isk: 0,
        source: "market",
      },
    ]);
  }, []);

  const addVisualBlueprintRow = useCallback(() => {
    setPlanDraftBlueprints((prev) => [
      ...prev,
      {
        blueprint_type_id: 0,
        blueprint_name: "",
        location_id: selectedStationId || 0,
        quantity: 1,
        me,
        te,
        is_bpo: ownBlueprint,
        available_runs: 0,
      },
    ]);
  }, [selectedStationId, me, te, ownBlueprint]);

  const updateVisualTaskRow = useCallback((index: number, next: Partial<IndustryTaskPlanInput>) => {
    setPlanDraftTasks((prev) => prev.map((row, i) => (i === index ? { ...row, ...next } : row)));
  }, []);

  const updateVisualTaskConstraints = useCallback((index: number, patch: Record<string, number>) => {
    setPlanDraftTasks((prev) =>
      prev.map((row, i) => {
        if (i !== index) return row;
        const constraints = taskConstraintRecord(row.constraints);
        for (const [key, value] of Object.entries(patch)) {
          constraints[key] = Number.isFinite(value) ? value : 0;
        }
        return { ...row, constraints };
      })
    );
  }, []);

  const updateVisualTaskConstraint = useCallback((index: number, key: string, value: number) => {
    const normalized = Number.isFinite(value) ? value : 0;
    updateVisualTaskConstraints(index, { [key]: normalized });
  }, [updateVisualTaskConstraints]);

  // autoFixVisualTaskBlueprintBindings deleted — Plan tab visual builder gone.

  const updateVisualJobRow = useCallback((index: number, next: Partial<IndustryJobPlanInput>) => {
    setPlanDraftJobs((prev) => prev.map((row, i) => (i === index ? { ...row, ...next } : row)));
  }, []);

  const updateVisualMaterialRow = useCallback((index: number, next: Partial<IndustryMaterialPlanInput>) => {
    setPlanDraftMaterials((prev) => prev.map((row, i) => (i === index ? { ...row, ...next } : row)));
  }, []);

  const updateVisualBlueprintRow = useCallback((index: number, next: Partial<IndustryBlueprintPoolInput>) => {
    setPlanDraftBlueprints((prev) =>
      prev.map((row, i) => {
        if (i !== index) return row;
        const merged: IndustryBlueprintPoolInput = { ...row, ...next };
        if (merged.is_bpo) {
          merged.available_runs = 0;
        } else if ((merged.available_runs ?? 0) < 0) {
          merged.available_runs = 0;
        }
        return merged;
      })
    );
  }, []);

  const removeVisualTaskRow = useCallback((index: number) => {
    setPlanDraftTasks((prev) => prev.filter((_, i) => i !== index));
  }, []);

  const removeVisualJobRow = useCallback((index: number) => {
    setPlanDraftJobs((prev) => prev.filter((_, i) => i !== index));
  }, []);

  const removeVisualMaterialRow = useCallback((index: number) => {
    setPlanDraftMaterials((prev) => prev.filter((_, i) => i !== index));
  }, []);

  const removeVisualBlueprintRow = useCallback((index: number) => {
    setPlanDraftBlueprints((prev) => prev.filter((_, i) => i !== index));
  }, []);

  // clearVisualPlanBuilder deleted — Plan tab visual builder gone.

  // Search handler with debounce
  const handleSearch = useCallback((query: string) => {
    setSearchQuery(query);
    setHighlightedIndex(-1);
    // Clear previous selection when user types new query
    setSelectedItem(null);
    clearTimeout(searchTimeoutRef.current);
    searchAbortRef.current?.abort();
    searchRequestSeqRef.current += 1;
    const reqSeq = searchRequestSeqRef.current;

    if (!query.trim()) {
      setSearchResults([]);
      setShowDropdown(false);
      setSearching(false);
      return;
    }

    searchTimeoutRef.current = setTimeout(async () => {
      if (reqSeq !== searchRequestSeqRef.current) return;
      const controller = new AbortController();
      searchAbortRef.current = controller;
      setSearching(true);
      try {
        const results = await searchBuildableItems(query, 30, controller.signal);
        if (reqSeq !== searchRequestSeqRef.current) return;
        // Ensure we always have an array (API might return null)
        const safeResults = results ?? [];
        setSearchResults(safeResults);
        setShowDropdown(safeResults.length > 0);
        setHighlightedIndex(safeResults.length > 0 ? 0 : -1);
      } catch (e) {
        if (reqSeq !== searchRequestSeqRef.current) return;
        if (e instanceof Error && e.name === "AbortError") return;
        console.error("Search error:", e);
        setSearchResults([]);
        setShowDropdown(false);
      } finally {
        if (reqSeq === searchRequestSeqRef.current) {
          setSearching(false);
        }
      }
    }, 200); // Faster debounce for better UX
  }, []);

  // Select item
  const handleSelectItem = useCallback((item: BuildableItem) => {
    setSelectedItem(item);
    setSearchQuery(item.type_name);
    setShowDropdown(false);
    setHighlightedIndex(-1);
    setResult(null);
    setIndustryCoverage(null);
    setIndustryCoverageMeta("");
    // T1 items are researched BPOs that top out at ME 10 / TE 20. T2 items
    // (is_t2_bp) get their defaults from the decryptor-aware effect below —
    // handled there because those numbers also need to react to decryptor
    // changes, not just item selection.
    if (!item.is_t2_bp) {
      setME(10);
      setTE(20);
    }
  }, []);

  // T2 invention defaults — reapplied on item change, decryptor change,
  // and activity-mode change. Base T2 BPC is ME 2 / TE 4; decryptors add
  // meDelta/teDelta/outputRunsBonus on top. Runs snaps to one full BPC's
  // worth so invention amortization spreads correctly — if the user
  // wants multiple BPCs they can type over it after.
  //
  // Decryptor modifiers only apply when activityMode is "invention"
  // (that's the only mode where the invention step actually runs). In
  // Auto / Manufacturing / Reaction modes the decryptor UI is hidden
  // and its values are irrelevant, so we force "none" here to avoid
  // silently baking a decryptor's ME/TE/Runs delta into a mode that
  // doesn't consume it — surprising behavior users flagged as a bug.
  useEffect(() => {
    if (!selectedItem?.is_t2_bp) return;
    const effectiveKey = activityMode === "invention" ? sharedPrefs.decryptor : "none";
    const dec = DECRYPTORS[effectiveKey];
    if (!dec) return;
    setME(T2_BPC_BASE_ME + dec.meDelta);
    setTE(T2_BPC_BASE_TE + dec.teDelta);
    // Only snap runs to a full BPC's worth in invention mode — that's the
    // only mode where invention cost needs amortizing across the whole
    // BPC output. In Manufacturing / Reaction / Auto the user is picturing
    // "how many units do I want to build", so default to 1 to avoid
    // sticker-shock from seeing "10 × Acolyte II = 3.7M ISK" when they
    // meant to price a single unit.
    if (activityMode === "invention" && selectedItem.base_invention_runs && selectedItem.base_invention_runs > 0) {
      setRuns(selectedItem.base_invention_runs + dec.outputRunsBonus);
    } else {
      setRuns(1);
    }
  }, [selectedItem, sharedPrefs.decryptor, activityMode]);

  // Fetch decryptor market price at the configured pricing station so
  // decryptorCost reflects real prices instead of the hardcoded ballpark
  // defaults. Pricing station falls back to the build station when the
  // user hasn't explicitly picked a sell/pricing hub. Skips when the
  // decryptor is "none" (typeID 0, cost is 0 by definition). User can
  // still hand-edit the cost after the fetch — but the next decryptor
  // or station change refetches.
  useEffect(() => {
    const dec = DECRYPTORS[sharedPrefs.decryptor];
    if (!dec || dec.typeID === 0) return;
    const pricingStation = sharedPrefs.analyzePricingStationID > 0
      ? sharedPrefs.analyzePricingStationID
      : selectedStationId;
    if (!pricingStation || pricingStation <= 0) return;
    let cancelled = false;
    priceAudit({
      station_id: pricingStation,
      items: [{ type_id: dec.typeID, qty: 1 }],
    })
      .then((resp) => {
        if (cancelled) return;
        const row = resp.results?.[0];
        const price = row?.low_sell ?? row?.suggested_price;
        if (typeof price === "number" && price > 0) {
          updateSharedPrefs({ decryptorCost: Math.round(price) });
        }
      })
      .catch(() => { /* silent — user can still hand-edit */ });
    return () => { cancelled = true; };
  }, [sharedPrefs.decryptor, sharedPrefs.analyzePricingStationID, selectedStationId, updateSharedPrefs]);

  // Keyboard navigation
  const handleKeyDown = useCallback((e: React.KeyboardEvent) => {
    if (!showDropdown || !searchResults || searchResults.length === 0) return;

    switch (e.key) {
      case "ArrowDown":
        e.preventDefault();
        setHighlightedIndex(prev => 
          prev < searchResults.length - 1 ? prev + 1 : 0
        );
        break;
      case "ArrowUp":
        e.preventDefault();
        setHighlightedIndex(prev => 
          prev > 0 ? prev - 1 : searchResults.length - 1
        );
        break;
      case "Enter":
        e.preventDefault();
        if (highlightedIndex >= 0 && highlightedIndex < searchResults.length) {
          handleSelectItem(searchResults[highlightedIndex]);
        }
        break;
      case "Escape":
        setShowDropdown(false);
        setHighlightedIndex(-1);
        break;
    }
  }, [showDropdown, searchResults, highlightedIndex, handleSelectItem]);

  // Analyze
  const handleAnalyze = useCallback(async () => {
    if (!selectedItem) return;

    if (analyzing) {
      abortRef.current?.abort();
      return;
    }

    const controller = new AbortController();
    abortRef.current = controller;
    setAnalyzing(true);
    setProgress(t("scanStarting"));
    setResult(null);
    setIndustryCoverage(null);
    setIndustryCoverageMeta("");

    // Derive invention params from the shared decryptor picker. Backend
    // applies the chance multiplier against each product's SDE base — the
    // frontend doesn't need to know per-product probability. Pass the
    // per-target base BPC runs (1 for T2 ships, 10 for modules) so decryptor
    // bonuses stack on the correct base.
    const inv = effectiveInventionParams(sharedPrefs.decryptor, selectedItem.base_invention_runs);
    const params: IndustryParams = {
      type_id: selectedItem.type_id,
      runs,
      activity_mode: activityMode,
      me,
      te,
      system_name: systemName,
      station_id: selectedStationId > 0 ? selectedStationId : undefined,
      // Decoupled pricing (optional): when the user sets Sell system in
      // the fees panel, backend reads market prices from that region
      // instead of the build system's. Falls back to the build system
      // when blank so legacy analyses stay identical.
      pricing_system_name: sharedPrefs.analyzePricingSystem || undefined,
      pricing_station_id: sharedPrefs.analyzePricingStationID > 0 ? sharedPrefs.analyzePricingStationID : undefined,
      facility_tax: facilityTax,
      structure_bonus: structureBonus,
      broker_fee: brokerFee,
      sales_tax_percent: salesTaxPercent,
      max_depth: 10,
      own_blueprint: ownBlueprint,
      blueprint_cost: ownBlueprint ? 0 : blueprintCost,
      blueprint_is_bpo: blueprintIsBPO,
      invention_chance_mult: activityMode === "invention" ? inv.chanceMult : 0,
      invention_output_runs: activityMode === "invention" ? inv.outputRuns : 0,
      decryptor_cost: activityMode === "invention" ? sharedPrefs.decryptorCost : 0,
      decryptor_type_id: activityMode === "invention" && inv.decryptorTypeID > 0 ? inv.decryptorTypeID : 0,
      build_mode: buildMode,
      skip_reactions: sharedPrefs.skipReactions,
      structure_rig_type_ids: sharedPrefs.structureRigTypeIDs,
      structure_type_id: sharedPrefs.structureTypeID,
      structure_job_cost_reduction: sharedPrefs.structureJobCostReduction,
      revenue_model: sharedPrefs.revenueModel,
      cost_model: sharedPrefs.costModel,
      // Owned-BP index for per-product ME/TE during sub-tree recursion.
      // Fetched once on login; empty when not logged in (analyzer falls
      // back to legacy cascade — same behavior as before this wiring).
      owned_blueprints: ownedBlueprints.length > 0 ? ownedBlueprints : undefined,
    };

    try {
      const analysis = await analyzeIndustry(params, setProgress, controller.signal);
      setResult(analysis);
      void trackAchievementEvent("industry_analysis_run", {
        blueprintCoverageChecked: (analysis.activity_plan ?? []).some((step) => (step.blueprint_type_id ?? 0) > 0),
        materialDepthAware: (analysis.flat_materials ?? []).length > 0,
      });
      setProgress("");
    } catch (e: unknown) {
      if (e instanceof Error && e.name === "AbortError") {
        setProgress("");
      } else if (e instanceof Error) {
        setProgress(t("errorPrefix") + e.message);
        onError?.(e.message);
      }
    } finally {
      setAnalyzing(false);
    }
  }, [analyzing, selectedItem, runs, activityMode, me, te, systemName, selectedStationId, facilityTax, structureBonus, brokerFee, salesTaxPercent, ownBlueprint, blueprintCost, blueprintIsBPO, sharedPrefs, buildMode, ownedBlueprints, t, onError, trackAchievementEvent]);

  // clearPlanPreview deleted — Plan preview state removed.

  // Triggers handleAnalyze on the render AFTER the scanner handoff applied
  // its state setters, so the analyzer's closure has the up-to-date values
  // for typeID, ME, TE, runs, system, station, fees, etc.
  useEffect(() => {
    if (!pendingAutoAnalyze) return;
    if (!selectedItem || analyzing) return;
    setPendingAutoAnalyze(false);
    void handleAnalyze();
    // handleAnalyze captures the rest of the analysis state via its own deps.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pendingAutoAnalyze, selectedItem, analyzing]);

  const operationsBoardsProps = useMemo(() => ({
    ctx: {
      jobsWorkspaceTab,
      ledgerSnapshot,
      selectedLedgerProjectId,
      addToast,
      rebalanceInventoryScope,
      setRebalanceInventoryScope,
      rebalanceLookbackDays,
      setRebalanceLookbackDays,
      rebalanceStrategy,
      setRebalanceStrategy,
      rebalanceWarehouseScope,
      setRebalanceWarehouseScope,
      blueprintSyncDefaultBPCRuns,
      setBlueprintSyncDefaultBPCRuns,
      syncingLedgerBlueprintPool,
      handleSyncLedgerBlueprintPoolFromAssets,
      rebalanceUseSelectedStation,
      setRebalanceUseSelectedStation,
      handleRebalanceLedgerMaterialsFromInventory,
      rebalancingLedgerMaterials,
      selectedLedgerTaskIDs,
      bulkLedgerTaskPriority,
      setBulkLedgerTaskPriority,
      handleBulkSetLedgerTaskPriority,
      updatingLedgerTasksBulk,
      handleBulkSetLedgerTaskStatus,
      setSelectedLedgerTaskIDs,
      allVisibleLedgerTasksSelected,
      handleSelectAllVisibleLedgerTasks,
      selectedLedgerTaskIDSet,
      toggleLedgerTaskSelection,
      industryTaskStatusClass,
      formatUtcShort,
      handleSetLedgerTaskPriority,
      updatingLedgerTaskId,
      handleSetLedgerTaskStatus,
      taskDependencyBoard,
    },
  }), [
    jobsWorkspaceTab,
    ledgerSnapshot,
    selectedLedgerProjectId,
    addToast,
    rebalanceInventoryScope,
    rebalanceLookbackDays,
    rebalanceStrategy,
    rebalanceWarehouseScope,
    blueprintSyncDefaultBPCRuns,
    syncingLedgerBlueprintPool,
    handleSyncLedgerBlueprintPoolFromAssets,
    rebalanceUseSelectedStation,
    handleRebalanceLedgerMaterialsFromInventory,
    rebalancingLedgerMaterials,
    selectedLedgerTaskIDs,
    bulkLedgerTaskPriority,
    handleBulkSetLedgerTaskPriority,
    updatingLedgerTasksBulk,
    handleBulkSetLedgerTaskStatus,
    allVisibleLedgerTasksSelected,
    handleSelectAllVisibleLedgerTasks,
    selectedLedgerTaskIDSet,
    toggleLedgerTaskSelection,
    handleSetLedgerTaskPriority,
    updatingLedgerTaskId,
    handleSetLedgerTaskStatus,
    taskDependencyBoard,
  ]);

  // plannerBuilderProps deleted — Plan tab visual builder gone.

  const operationsJobsProps = useMemo(() => ({
    ctx: {
      jobsWorkspaceTab,
      ledgerData,
      formatISK,
      industryJobStatusClass,
      formatUtcShort,
      selectedLedgerJobIDs,
      updatingLedgerJobsBulk,
      handleBulkSetLedgerJobStatus,
      setSelectedLedgerJobIDs,
      allVisibleLedgerJobsSelected,
      handleSelectAllVisibleLedgerJobs,
      selectedLedgerJobIDSet,
      toggleLedgerJobSelection,
      handleSetLedgerJobStatus,
      updatingLedgerJobId,
    },
  }), [
    jobsWorkspaceTab,
    ledgerData,
    selectedLedgerJobIDs,
    updatingLedgerJobsBulk,
    handleBulkSetLedgerJobStatus,
    allVisibleLedgerJobsSelected,
    handleSelectAllVisibleLedgerJobs,
    selectedLedgerJobIDSet,
    toggleLedgerJobSelection,
    handleSetLedgerJobStatus,
    updatingLedgerJobId,
  ]);

  const currentBatch = ledgerProjects.find((p) => p.id === selectedLedgerProjectId) ?? null;
  const batchOpenTaskCount = (ledgerSnapshot?.tasks ?? []).filter(
    (task) => task.status !== "completed" && task.status !== "cancelled",
  ).length;
  const batchHasNoSteps = !!ledgerSnapshot && ledgerSnapshot.tasks.length === 0;
  const batchDoneTaskCount = (ledgerSnapshot?.tasks.length ?? 0) - batchOpenTaskCount;
  // The batch list's step counts are only as fresh as the last list load;
  // marking a step done updates the snapshot, not the list. Read the current
  // batch's progress from the snapshot so the header and its bar keep up.
  const headerProjects =
    ledgerSnapshot && ledgerSnapshot.project?.id === selectedLedgerProjectId
      ? ledgerProjects.map((p) =>
          p.id === selectedLedgerProjectId
            ? { ...p, tasks_total: ledgerSnapshot.tasks.length, tasks_done: batchDoneTaskCount }
            : p,
        )
      : ledgerProjects;
  // Missing components a step can get from the user's own blueprints.
  const buildable = useMemo(
    () => buildableComponents(ledgerSnapshot, ownedBlueprints),
    [ledgerSnapshot, ownedBlueprints],
  );

  const handleBuildInstead = async (typeID: number) => {
    const blueprint = buildable.get(typeID);
    const projectID = selectedLedgerProjectId;
    if (!ledgerSnapshot || !blueprint || projectID <= 0 || switchingComponent) return;
    setSwitchingComponent(`build:${typeID}`);
    try {
      const plan = await planBuildInstead({
        snapshot: ledgerSnapshot,
        typeID,
        blueprint,
        context: analysisContextFromPrefs(sharedPrefs, { ownedBlueprints, jobSplit: jobSplitLimits }),
      });
      await planAuthIndustryProject(projectID, plan.patch);
      const name = ledgerSnapshot.materials.find((m) => m.type_id === typeID)?.type_name ?? `Type ${typeID}`;
      const cost = plan.buildCost > 0 && plan.buyCost > 0
        ? " " + t("industryBuildInsteadCost", { build: formatISK(plan.buildCost), buy: formatISK(plan.buyCost) })
        : "";
      const rest = plan.units < plan.short
        ? " " + t("industryBuildInsteadPartial", { n: (plan.short - plan.units).toLocaleString() })
        : "";
      addToast(t("industryBuildInsteadDone", { name, runs: plan.runs.toLocaleString() }) + cost + rest, "success", 8000);
      await reloadLedgerQuietly(projectID);
    } catch (e: unknown) {
      addToast(e instanceof Error ? e.message : String(e), "error", 5000);
    } finally {
      setSwitchingComponent("");
    }
  };

  const handleBuyInstead = async (taskID: number) => {
    const plan = planBuyInstead(ledgerSnapshot, taskID);
    const projectID = selectedLedgerProjectId;
    if (!plan || projectID <= 0 || switchingComponent) return;
    setSwitchingComponent(`buy:${taskID}`);
    try {
      await planAuthIndustryProject(projectID, plan.patch);
      await updateAuthIndustryTaskStatusBulk({ task_ids: plan.cancelTaskIDs, status: "cancelled" });
      addToast(t("industryBuyInsteadDone"), "success", 4000);
    } catch (e: unknown) {
      addToast(e instanceof Error ? e.message : String(e), "error", 5000);
    } finally {
      await reloadLedgerQuietly(projectID);
      setSwitchingComponent("");
    }
  };

  // Shared by the Steps and Done task lists on the batch page.
  const batchTaskListProps = {
    ledgerSnapshot,
    ledgerData,
    taskDependencyBoard,
    selectedLedgerTaskIDs,
    bulkLedgerTaskPriority,
    setBulkLedgerTaskPriority,
    handleBulkSetLedgerTaskPriority,
    updatingLedgerTasksBulk,
    handleBulkSetLedgerTaskStatus,
    setSelectedLedgerTaskIDs,
    allVisibleLedgerTasksSelected,
    handleSelectAllVisibleLedgerTasks,
    selectedLedgerTaskIDSet,
    toggleLedgerTaskSelection,
    industryTaskStatusClass,
    industryJobStatusClass,
    formatUtcShort,
    formatISK,
    handleSetLedgerTaskPriority,
    updatingLedgerTaskId,
    handleSetLedgerTaskStatus,
    handleSetLedgerJobStatus,
    updatingLedgerJobId,
    updatingLedgerJobsBulk,
    buildableTypeIDs: buildable,
    switchingComponent,
    onBuildInstead: (typeID: number) => void handleBuildInstead(typeID),
    onBuyInstead: (taskID: number) => void handleBuyInstead(taskID),
    tracking: industryTracking,
  };

  // ── Plan-tab dead-code parking lot ─────────────────────────────────────
  // These bindings became orphaned when the Plan sub-tab was removed. They
  // are marked `void` so noUnusedLocals compiles cleanly; they carry no
  // runtime effect and the follow-up commit deletes them along with their
  // declarations. Keeping them one-lined here rather than sprinkled through
  // the file so the cleanup diff is localised.
  void applyingLedgerPlan; void setApplyingLedgerPlan;
  void setReplaceLedgerPlanOnApply;
  void lastLedgerPlanSummary;
  void previewingLedgerPlan; void setPreviewingLedgerPlan;
  void lastLedgerPlanPreview;
  void lastLedgerPlanPreviewPatch;
  void useVisualPlanBuilder;
  void strictBlueprintBindingMode; void setStrictBlueprintBindingMode;
  void plannerWarnings;
  void plannerWarningSeqRef;
  void setPlanBuilderCompactMode;
  void setPlanBuilderPageSize;
  void planBuilderCollapsed;
  void buildVisualPlanPatch;
  void hasVisualPlanRows;
  void visiblePlanDraftTasks; void visiblePlanDraftJobs;
  void visiblePlanDraftMaterials; void visiblePlanDraftBlueprints;
  void visualTaskBlueprintBindingStats;
  void togglePlanBuilderSection;
  void handleLoadLedgerSnapshotToBuilder;
  void changePlanBuilderPage;
  void updateVisualJobRow; void updateVisualMaterialRow; void updateVisualBlueprintRow;
  void updateVisualTaskRow; void updateVisualTaskConstraint;
  void removeVisualTaskRow; void removeVisualJobRow;
  void removeVisualMaterialRow; void removeVisualBlueprintRow;
  void addVisualTaskRow; void addVisualJobRow;
  void addVisualMaterialRow; void addVisualBlueprintRow;
  // Operations-tab dead code — the old summary-boards / operations-boards /
  // operations-jobs derivations are unused now that Operations renders
  // inline with the new panels. Retained until the followup deep-delete pass.
  void taskStatusDonePct; void jobStatusDonePct; void materialCoverageTotals;
  void operationsBoardsProps; void operationsJobsProps;

  const openCreatedBatch = (projectID: number) => {
    setSelectedLedgerProjectId(projectID);
    setIndustryTab("batch");
    void refreshLedgerProjects(projectID);
    void (async () => {
      try {
        const snapshot = await getAuthIndustryProjectSnapshot(projectID);
        setLedgerSnapshot(snapshot);
        seedVisualPlanBuilderFromSnapshot(snapshot);
        setUseVisualPlanBuilder(true);
        setLastLedgerPlanPreview(null);
        setLastLedgerPlanPreviewPatch(null);
      } catch (e) {
        console.error("Industry scanner snapshot seed error:", e);
        void refreshLedger(projectID);
      }
    })();
  };

  return (
    // Two-layer flex: the top sub-tab nav (Projects / Discover / Operations /
    // Stockpiles) stays pinned outside the scroll container, so it's always
    // visible even when a tab's inner content scrolls. Only the wrapper
    // below the nav takes overflow-y-auto.
    <div className="flex-1 flex flex-col min-h-0">
      {/* Header row, pinned above the scrolling content. The batch page
          shows which batch is open with its switcher; Find blueprints and
          All batches show a way back to the batch. */}
      <div className="shrink-0 border-b border-eve-border/40 px-4 py-2.5">
        {industryTab === "batch" && (
          <IndustryBatchHeader
            projects={headerProjects}
            selectedProjectID={selectedLedgerProjectId}
            onSelectProject={setSelectedLedgerProjectId}
            onOpenAllBatches={() => setIndustryTab("batches")}
            onFindBlueprints={() => setIndustryTab("find")}
            newName={newLedgerProjectName}
            setNewName={setNewLedgerProjectName}
            newStrategy={newLedgerProjectStrategy}
            setNewStrategy={setNewLedgerProjectStrategy}
            creating={creatingLedgerProject}
            onCreate={handleCreateLedgerProject}
            loading={ledgerProjectsLoading}
            syncing={ledgerProjectsLoading || ledgerLoading || ledgerSnapshotLoading}
          />
        )}
        {industryTab !== "batch" && (
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex min-w-0 items-center gap-3">
              <button
                type="button"
                onClick={() => setIndustryTab("batch")}
                className="flex min-w-0 items-center gap-1.5 rounded-md px-2 py-1 text-xs text-fg-secondary hover:bg-surface-2 hover:text-fg"
              >
                <ArrowLeft className="h-4 w-4 shrink-0" aria-hidden="true" />
                <span className="truncate">
                  {currentBatch ? t("industryBatchBack", { name: currentBatch.name }) : t("industryBatchBackPlain")}
                </span>
              </button>
              <span className="text-[15px] font-semibold text-fg">
                {industryTab === "find" ? t("industryBatchFind") : t("industryBatchAllTitle")}
              </span>
            </div>
            {industryTab === "find" && (
              <Segmented<DiscoverSource>
                ariaLabel={t("industryBatchFind")}
                value={discoverSource}
                options={[
                  { value: "suggest", label: t("industryDiscoverSourceSuggest") },
                  { value: "scan", label: t("industryDiscoverSourceScan") },
                  { value: "search", label: t("industryDiscoverSourceSearch") },
                ]}
                onChange={setDiscoverSource}
              />
            )}
          </div>
        )}
      </div>
      <div className="flex-1 min-h-0 overflow-y-auto bg-surface-0 eve-scrollbar">

      {/* The Discover source picker (Scan owned BPs / Search one item) now
          lives in the nav band above, so it no longer costs a row here. */}

      {industryTab === "find" && discoverSource === "suggest" && (
        <Suspense fallback={<div className="m-2 text-xs text-fg-tertiary">{t("loading")}</div>}>
          <BuildSuggestionsPanel
            isLoggedIn={isLoggedIn}
            ownedBlueprints={ownedBlueprints}
            jobSplit={jobSplitLimits}
            onChangeSettings={() => setDiscoverSource("scan")}
            onProjectCreated={openCreatedBatch}
          />
        </Suspense>
      )}

      {industryTab === "find" && discoverSource === "scan" && (
        <Suspense fallback={<div className="m-2 text-xs text-fg-tertiary">Loading scanner...</div>}>
          <IndustryProfitableScannerPanel
            targetProjectID={selectedLedgerProjectId}
            isLoggedIn={isLoggedIn}
            ownedBlueprints={ownedBlueprints}
            jobSplit={jobSplitLimits}
            onViewInAnalysis={(handoff) => {
              setSelectedItem({
                type_id: handoff.productTypeID,
                type_name: handoff.productName,
                has_blueprint: true,
              });
              setSearchQuery(handoff.productName);
              setRuns(handoff.runs);
              setActivityMode(handoff.activityMode);
              setME(handoff.me);
              setTE(handoff.te);
              setSystemName(handoff.systemName);
              setSelectedStationId(handoff.stationID);
              if (handoff.stationIsStructure) {
                setIncludeStructures(true);
              }
              setFacilityTax(handoff.facilityTax);
              setStructureBonus(handoff.structureBonus);
              setBrokerFee(handoff.brokerFee);
              setSalesTaxPercent(handoff.salesTaxPercent);
              setOwnBlueprint(handoff.ownBlueprint);
              setBlueprintIsBPO(handoff.blueprintIsBPO);
              setBlueprintCost(0);
              // Invention params come from shared prefs (same decryptor
              // picker Scanner uses), so no per-handoff wiring needed here.
              // Pricing region + station DOES need explicit propagation —
              // scanner defaults to Jita, Analyze tab defaults to the build
              // system's region, and without this the two panels quote
              // different sell prices for the same row and disagree on
              // profit. Write the scanner's pricing choice into shared
              // prefs so subsequent Analyze runs stay aligned.
              if (handoff.pricingSystem || handoff.pricingStationID > 0) {
                updateSharedPrefs({
                  analyzePricingSystem: handoff.pricingSystem,
                  analyzePricingStationID: handoff.pricingStationID,
                });
              }
              setResult(null);
              setIndustryCoverage(null);
              setIndustryCoverageMeta("");
              setDiscoverSource("search");
              if (handoff.autoAnalyze) {
                setPendingAutoAnalyze(true);
              }
            }}
            onProjectCreated={openCreatedBatch}
          />
        </Suspense>
      )}

      {industryTab === "find" && discoverSource === "search" && (
      <>
      {/* Settings Panel */}
      <div className="shrink-0 m-2">
        <TabSettingsPanel
          title={t("industrySettings")}
          hint={t("industrySettingsHint")}
          icon="🏭"
          defaultExpanded={true}
          persistKey="industry"
          help={{ stepKeys: ["helpIndustryStep1", "helpIndustryStep2", "helpIndustryStep3"], wikiSlug: "Industry-Chain-Optimizer" }}
        >
          {/* Item Search */}
          <div className="mb-4">
            <SettingsField label={t("industrySelectItem")}>
              <div className="relative">
                <input
                  ref={inputRef}
                  type="text"
                  value={searchQuery}
                  onChange={(e) => handleSearch(e.target.value)}
                  onFocus={() => searchResults?.length > 0 && setShowDropdown(true)}
                  onKeyDown={handleKeyDown}
                  placeholder={t("industrySearchPlaceholder")}
                  className="w-full px-3 py-1.5 bg-surface-0 border border-eve-border rounded-md text-fg text-sm
                           focus:outline-none focus:border-eve-accent focus:ring-1 focus:ring-eve-accent/30 transition-colors"
                  autoComplete="off"
                />
                {searching && (
                  <div className="absolute right-2 top-1/2 -translate-y-1/2">
                    <span className="w-4 h-4 border-2 border-eve-accent border-t-transparent rounded-full animate-spin inline-block" />
                  </div>
                )}
                {showDropdown && searchResults && searchResults.length > 0 && (
                  <div 
                    ref={dropdownRef}
                    className="absolute z-50 w-full mt-1 bg-surface-2 rounded-md shadow-lg max-h-60 overflow-auto"
                  >
                    {searchResults.map((item, index) => (
                      <button
                        key={item.type_id}
                        onClick={() => handleSelectItem(item)}
                        onMouseEnter={() => setHighlightedIndex(index)}
                        className={`w-full px-3 py-2 text-left text-sm transition-colors flex items-center justify-between ${
                          index === highlightedIndex
                            ? "bg-eve-accent/20 text-eve-accent"
                            : "text-fg hover:bg-eve-accent/10"
                        } ${!item.has_blueprint ? "opacity-60" : ""}`}
                      >
                        <span>
                          <HighlightMatch text={item.type_name} query={searchQuery} />
                        </span>
                        {item.has_blueprint ? (
                          <span className="text-[10px] px-1.5 py-0.5 bg-profit/20 text-profit rounded-md ml-2">BP</span>
                        ) : (
                          <span className="text-[10px] px-1.5 py-0.5 bg-eve-dim/20 text-fg-tertiary rounded-md ml-2">No BP</span>
                        )}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            </SettingsField>
          </div>

          {/* ==== Item & Build ==== */}
          <div className="mt-3 pt-3 border-t border-eve-border/40">
            <div className="text-[11px] text-fg-tertiary mb-2">
              {t("industrySectionItemBuild")}
            </div>
            <SettingsGrid cols={5}>
              <SettingsField label="Mode" hint={t("industryAnalyzeModeHint")}>
                <SettingsSelect
                  value={activityMode}
                  onChange={(value) => setActivityMode(value as IndustryActivityMode)}
                  options={[
                    { value: "auto", label: "Auto" },
                    { value: "manufacturing", label: "Manufacturing" },
                    { value: "reaction", label: "Reaction" },
                    { value: "invention", label: "Invention + build" },
                  ]}
                />
              </SettingsField>
              <SettingsField label={t("industryBuildMode")} hint={t("industryBuildModeHint")}>
                <SettingsSelect
                  value={buildMode}
                  onChange={(value) => setBuildMode(value as "auto" | "buy_all" | "build_all")}
                  options={[
                    { value: "auto", label: t("industryBuildModeAuto") },
                    { value: "buy_all", label: t("industryBuildModeBuyAll") },
                    { value: "build_all", label: t("industryBuildModeBuildAll") },
                  ]}
                />
              </SettingsField>
              {/* Skip Reactions is meaningless when the root activity IS a
                  reaction — the whole analysis exists to model that reaction.
                  Hide the field in that mode; the underlying preference is
                  preserved in shared prefs and reappears when the user picks
                  a different activity. */}
              {activityMode !== "reaction" && (
                <SettingsField label={t("industrySkipReactions")} hint={t("industrySkipReactionsHint")}>
                  <SettingsCheckbox
                    checked={sharedPrefs.skipReactions}
                    onChange={(v) => updateSharedPrefs({ skipReactions: v })}
                    label={t("industrySkipReactionsShort")}
                  />
                </SettingsField>
              )}
              <SettingsField label={t("industryRuns")} hint={t("industryRunsHint")}>
                <SettingsNumberInput value={runs} onChange={setRuns} min={1} max={10000} />
                {selectedItem?.is_t2_bp && selectedItem.base_invention_runs && selectedItem.base_invention_runs > 0 && (() => {
                  const effectiveKey = activityMode === "invention" ? sharedPrefs.decryptor : "none";
                  const decBonus = DECRYPTORS[effectiveKey]?.outputRunsBonus ?? 0;
                  const runsPerBPC = selectedItem.base_invention_runs + decBonus;
                  const bpcs = runs / runsPerBPC;
                  return (
                    <div className="text-[11px] text-fg-tertiary mt-1">
                      {`1 BPC = ${runsPerBPC} runs (${selectedItem.base_invention_runs} base${decBonus !== 0 ? ` ${decBonus > 0 ? "+" : ""}${decBonus} decryptor` : ""})`}
                      {runs > 0 && `  ·  ${bpcs === Math.floor(bpcs) ? bpcs.toString() : bpcs.toFixed(2)} BPC${bpcs !== 1 ? "s" : ""}`}
                    </div>
                  );
                })()}
              </SettingsField>
            </SettingsGrid>

            {/* Blueprint efficiency — split from Item & Build so the more
                blueprint-specific numbers group together and the top row
                stays focused on "what am I building". */}
            <div className="mt-3 pt-3 border-t border-eve-border/40">
              <div className="text-[11px] text-fg-tertiary mb-2">
                {t("industrySectionBlueprintEfficiency")}
              </div>
              <SettingsGrid cols={2}>
                <SettingsField label={t("industryME")} hint={t("industryMEHint")}>
                  <SettingsNumberInput value={me} onChange={setME} min={0} max={10} />
                </SettingsField>
                <SettingsField label={t("industryTE")} hint={t("industryTEHint")}>
                  <SettingsNumberInput value={te} onChange={setTE} min={0} max={20} />
                </SettingsField>
              </SettingsGrid>
            </div>

            {activityMode === "invention" && (
              <div className="mt-3">
                <div className="text-[11px] text-fg-tertiary mb-2">Invention</div>
                <SettingsGrid cols={2}>
                  <SettingsField label={t("industryScannerDecryptorLabel")} hint={t("industryDecryptorHint")}>
                    <SettingsSelect
                      value={sharedPrefs.decryptor}
                      onChange={(v) => {
                        const key = v as DecryptorKey;
                        updateSharedPrefs({
                          decryptor: key,
                          decryptorCost: DECRYPTORS[key].defaultCost,
                        });
                      }}
                      options={DECRYPTOR_ORDER.map((k) => ({ value: k, label: DECRYPTORS[k].name }))}
                    />
                  </SettingsField>
                  <SettingsField label={t("industryScannerDecryptorCostLabel")} hint={t("industryDecryptorCostHint")}>
                    <SettingsNumberInput
                      value={sharedPrefs.decryptorCost}
                      onChange={(v) => updateSharedPrefs({ decryptorCost: v })}
                      min={0}
                      max={100_000_000}
                      step={1000}
                    />
                  </SettingsField>
                </SettingsGrid>
                <div className="text-[11px] text-fg-tertiary mt-1">
                  Chance, ME/TE, and BPC-runs come from the decryptor's canonical modifiers applied to each product's SDE base.
                </div>
              </div>
            )}
          </div>

          {/* ==== Location & Fees ==== */}
          <div className="mt-3 pt-3 border-t border-eve-border/40">
            <div className="text-[11px] text-fg-tertiary mb-2">
              {t("industrySectionLocationFees")}
            </div>
            <SettingsGrid cols={3}>
              <SettingsField label={t("system")}>
                <SystemAutocomplete
                  value={systemName}
                  onChange={setSystemName}
                  isLoggedIn={isLoggedIn}
                  suppressInternalHint
                />
              </SettingsField>
              <SettingsField label={t("stationSelect")}>
                {loadingStations || loadingStructures ? (
                  <div className="h-[34px] flex items-center text-xs text-fg-tertiary">
                    {loadingStructures ? t("loadingStructures") : t("loadingStations")}
                  </div>
                ) : allStations.length === 0 ? (
                  <div className="h-[34px] flex items-center text-xs text-fg-tertiary">
                    {stations.length === 0 && !isLoggedIn
                      ? t("noNpcStationsLoginHint")
                      : stations.length === 0 && isLoggedIn && !includeStructures
                        ? t("noNpcStationsToggleHint")
                        : includeStructures
                          ? t("noStationsOrInaccessible")
                          : t("noStations")}
                  </div>
                ) : (
                  <SettingsSelect
                    value={selectedStationId}
                    onChange={(v) => setSelectedStationId(Number(v))}
                    options={[
                      { value: 0, label: t("allStations") },
                      ...allStations.map(st => ({
                        value: st.id,
                        label: st.is_structure ? `🏗️ ${st.name}` : st.name
                      }))
                    ]}
                  />
                )}
              </SettingsField>
              {isLoggedIn && (
                <SettingsField label={t("includeStructures")}>
                  <SettingsCheckbox
                    checked={includeStructures}
                    onChange={setIncludeStructures}
                  />
                </SettingsField>
              )}
            </SettingsGrid>
            {(() => {
              if (loadingStations) return <div className="mt-2 text-[11px] text-fg-tertiary">{t("loadingStations")}</div>;
              if (loadingStructures) return <div className="mt-2 text-[11px] text-fg-tertiary">{t("loadingStructures")}</div>;
              if (includeStructures) {
                return (
                  <div className="mt-2 text-[11px] text-fg-tertiary">
                    {structureStations.length > 0
                      ? `${structureStations.length} accessible structure(s) resolved for this system.`
                      : "Private/corp structures depend on ESI ACL visibility; if none appear, verify character access and scopes."}
                  </div>
                );
              }
              if (stations.length === 0 && systemName.trim()) {
                return (
                  <div className="mt-2 text-[10px] text-warn/80">
                    {!isLoggedIn ? t("noNpcStationsLoginHint") : t("noNpcStationsToggleHint")}
                  </div>
                );
              }
              return null;
            })()}

            <div className="mt-3">
              <SettingsGrid cols={4}>
                <SettingsField label={t("industryFacilityTax")} hint={t("industryFacilityTaxHint")}>
                  <SettingsNumberInput value={facilityTax} onChange={setFacilityTax} min={0} max={50} step={0.1} />
                </SettingsField>
                <SettingsField
                  label={t("industryStructureInherentMELabel")}
                  hint={t("industryStructureInherentMEHint")}
                  belowChildren={analyzeRigTotals.me > 0 ? (
                    <span title={t("industryStructureRigDerivedTooltip")}>
                      {t("industryStructureRigDerivedLabel")}: up to −{analyzeRigTotals.me.toFixed(2)}%
                    </span>
                  ) : undefined}
                >
                  <SettingsNumberInput
                    value={structureBonus}
                    onChange={setStructureBonus}
                    disabled
                    title={t("industryStructureInherentMEHint")}
                    min={-100}
                    max={100}
                    step={0.1}
                  />
                </SettingsField>
                <SettingsField
                  label={t("industryStructureInherentJobCostLabel")}
                  hint={t("industryStructureInherentJobCostHint")}
                  belowChildren={analyzeRigTotals.cost > 0 ? (
                    <span title={t("industryStructureRigDerivedTooltip")}>
                      {t("industryStructureRigDerivedLabel")}: up to −{analyzeRigTotals.cost.toFixed(2)}%
                    </span>
                  ) : undefined}
                >
                  <SettingsNumberInput
                    value={sharedPrefs.structureJobCostReduction}
                    onChange={(v) => updateSharedPrefs({ structureJobCostReduction: v })}
                    disabled
                    title={t("industryStructureInherentJobCostHint")}
                    min={0}
                    max={100}
                    step={0.1}
                  />
                </SettingsField>
                <SettingsField label={t("brokerFee")} hint={t("industryBrokerFeeHint")}>
                  <SettingsNumberInput value={brokerFee} onChange={setBrokerFee} min={0} max={10} step={0.1} />
                </SettingsField>
                <SettingsField label={t("salesTax")} hint={t("industrySalesTaxHint")}>
                  <SettingsNumberInput value={salesTaxPercent} onChange={setSalesTaxPercent} min={0} max={100} step={0.1} />
                </SettingsField>
                <SettingsField label={t("industryProductDestinationLabel")} hint={t("industryProductDestinationHint")}>
                  <SettingsSelect
                    value={sharedPrefs.revenueModel}
                    onChange={(v) => updateSharedPrefs({ revenueModel: v as "sell_to_sell" | "sell_to_buy" })}
                    options={[
                      { value: "sell_to_sell", label: t("industryOrderSideSellOrders") },
                      { value: "sell_to_buy", label: t("industryOrderSideBuyOrders") },
                    ]}
                  />
                </SettingsField>
                <SettingsField label={t("industryMaterialSourceLabel")} hint={t("industryMaterialSourceHint")}>
                  <SettingsSelect
                    value={sharedPrefs.costModel}
                    onChange={(v) => updateSharedPrefs({ costModel: v as "buy_to_sell" | "buy_to_buy" })}
                    options={[
                      { value: "buy_to_sell", label: t("industryOrderSideSellOrders") },
                      { value: "buy_to_buy", label: t("industryOrderSideBuyOrders") },
                    ]}
                  />
                </SettingsField>
              </SettingsGrid>
              {sharedPrefs.structureTypeID > 0 && (
                <div className="mt-3">
                  <StructureRigPicker
                    structureTypeID={sharedPrefs.structureTypeID}
                    selectedRigTypeIDs={sharedPrefs.structureRigTypeIDs}
                    onChange={(ids) => updateSharedPrefs({ structureRigTypeIDs: ids })}
                    systemSecurity={0.5}
                  />
                </div>
              )}

              {/* Optional sell-side decoupling. Empty system name = quote
                  from the build system's region (legacy behaviour). Uses the
                  shared PricingHubPicker so the Scanner and Analyze surfaces
                  behave identically — same hub chips, same autocomplete. */}
              <div className="mt-3">
                <div className="text-[11px] text-fg-tertiary mb-2">
                  {t("industryAnalyzeSellSystemLabel")}
                </div>
                <PricingHubPicker
                  systemName={sharedPrefs.analyzePricingSystem}
                  stationID={sharedPrefs.analyzePricingStationID}
                  onChange={(sys, stationID) =>
                    updateSharedPrefs({
                      analyzePricingSystem: sys,
                      analyzePricingStationID: stationID,
                    })
                  }
                  isLoggedIn={isLoggedIn}
                />
                <div className="mt-1 text-[11px] text-fg-tertiary">
                  {t("industryAnalyzeSellSystemHint")}
                </div>
              </div>
            </div>
          </div>

          {/* Blueprint ownership */}
          <div className="mt-3 pt-3 border-t border-eve-border/40">
            <label className="flex items-center gap-2 cursor-pointer text-xs">
              <input
                type="checkbox"
                checked={ownBlueprint}
                onChange={(e) => setOwnBlueprint(e.target.checked)}
                className="accent-eve-accent"
              />
              <span className="text-fg">{t("industryOwnBlueprint")}</span>
            </label>
            {!ownBlueprint && (
              <div className="mt-2 flex items-center gap-3 flex-wrap">
                <div className="flex items-center gap-1.5">
                  <label className="text-fg-tertiary text-xs">{t("industryBlueprintCost")}</label>
                  <input
                    type="number"
                    min="0"
                    value={blueprintCost || ""}
                    onChange={(e) => setBlueprintCost(parseFloat(e.target.value) || 0)}
                    className="w-32 px-1.5 py-0.5 bg-surface-0 border border-eve-border rounded-md text-xs text-fg tabular-nums"
                  />
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    onClick={() => setBlueprintIsBPO(true)}
                    className={`px-2 py-0.5 text-[10px] font-semibold rounded-md transition-colors ${blueprintIsBPO ? "bg-eve-accent/10 text-eve-accent" : "border-eve-border text-fg-tertiary hover:text-fg"}`}
                  >
                    {t("industryBPO")}
                  </button>
                  <button
                    onClick={() => setBlueprintIsBPO(false)}
                    className={`px-2 py-0.5 text-[10px] font-semibold rounded-md transition-colors ${!blueprintIsBPO ? "bg-eve-accent/10 text-eve-accent" : "border-eve-border text-fg-tertiary hover:text-fg"}`}
                  >
                    {t("industryBPC")}
                  </button>
                </div>
                {blueprintIsBPO && blueprintCost > 0 && runs > 0 && (
                  <span className="text-[11px] text-fg-tertiary italic">
                    ≈ {formatISK(blueprintCost / runs)} / run
                  </span>
                )}
              </div>
            )}
          </div>

          {/* Analyze Button */}
          <div className="mt-4 pt-3 border-t border-eve-border/40 flex items-center gap-4 flex-wrap">
            <button
              onClick={handleAnalyze}
              disabled={!selectedItem || (selectedItem && !selectedItem.has_blueprint)}
              className={`px-5 py-1.5 rounded-md text-xs font-semibold transition-all
                ${analyzing
                  ? "bg-loss/80 text-white hover:bg-loss"
                  : "bg-eve-accent text-eve-on-accent hover:bg-eve-accent-hover shadow-xl"
                }
                disabled:bg-surface-0 disabled:text-fg-tertiary disabled:cursor-not-allowed disabled:shadow-none`}
            >
              {analyzing ? t("stop") : t("industryAnalyze")}
            </button>
            {progress && <span className="text-xs text-fg-tertiary">{progress}</span>}
            {selectedItem && !selectedItem.has_blueprint && (
              <span className="text-xs text-warn">
                {t("industryNoBlueprint")}
              </span>
            )}
          </div>
        </TabSettingsPanel>
      </div>
      </>
      )}

      {/* All batches — every batch with progress, Open / Archive / Delete.
          Opening one returns to the batch page. */}
      {industryTab === "batches" && (
        <div className="m-2 mt-2 rounded-[10px] bg-surface-1 p-4">
          {!isLoggedIn ? (
            <div className="text-xs text-fg-tertiary">{t("industryLedgerLoginRequired")}</div>
          ) : (
            <Suspense fallback={<div className="text-xs text-fg-tertiary">{t("industryLedgerLoading")}</div>}>
              <IndustryJobsGuidePanel
                currentProjectID={selectedLedgerProjectId}
                refreshCounter={projectListRefresh}
                isLoggedIn={isLoggedIn}
                onOpen={(projectID: number) => {
                  setSelectedLedgerProjectId(projectID);
                  setIndustryTab("batch");
                }}
                onProjectDeleted={(deletedID: number) => {
                  void refreshLedgerProjects();
                  if (deletedID === selectedLedgerProjectId) {
                    setSelectedLedgerProjectId(0);
                    setLedgerSnapshot(null);
                    setLastLedgerPlanPreview(null);
                    setLastLedgerPlanPreviewPatch(null);
                  }
                }}
              />
            </Suspense>
          )}
        </div>
      )}

      {/* The batch page — the screen a batch is worked from for weeks.
          Sections follow the in-game order: what to build next (Steps),
          what to buy (Materials), and what's finished (Done). Every panel
          and action from the old Operations view is here. */}
      {industryTab === "batch" && (
        <div className="m-2 mt-2 space-y-5 pb-6">
          {!isLoggedIn ? (
            <div className="rounded-[10px] bg-surface-1 p-4 text-xs text-fg-tertiary">{t("industryLedgerLoginRequired")}</div>
          ) : !ledgerProjectsLoading && ledgerProjects.length === 0 ? (
            <div className="rounded-[10px] bg-surface-1 px-6 py-10 text-center">
              <div className="text-[15px] font-semibold text-fg">{t("industryBatchEmptyTitle")}</div>
              <p className="mx-auto mt-2 max-w-md text-xs text-fg-secondary">{t("industryBatchEmptyBody")}</p>
              <button
                type="button"
                onClick={() => setIndustryTab("find")}
                className="mt-4 inline-flex items-center gap-1.5 rounded-md bg-eve-accent px-3 py-1.5 text-xs font-semibold text-eve-on-accent hover:opacity-90"
              >
                <Search className="h-4 w-4" aria-hidden="true" />
                {t("industryBatchFind")}
              </button>
            </div>
          ) : (
            <>
              <div>
                <OpsGlobalStatusBar
                  ledgerSnapshot={ledgerSnapshot}
                  ledgerData={ledgerData}
                  taskDependencyBoard={taskDependencyBoard}
                  onOpenSettings={() => setOpsSettingsOpen((v) => !v)}
                  settingsOpen={opsSettingsOpen}
                />
                <OpsSettingsDrawer
                  open={opsSettingsOpen}
                  enablePlanScheduler={enablePlanScheduler}
                  setEnablePlanScheduler={setEnablePlanScheduler}
                  schedulerSlotCount={schedulerSlotCount}
                  setSchedulerSlotCount={setSchedulerSlotCount}
                  schedulerMaxRunsPerJob={schedulerMaxRunsPerJob}
                  setSchedulerMaxRunsPerJob={setSchedulerMaxRunsPerJob}
                  schedulerMaxDurationHours={schedulerMaxDurationHours}
                  setSchedulerMaxDurationHours={setSchedulerMaxDurationHours}
                  schedulerQueueStatus={schedulerQueueStatus}
                  setSchedulerQueueStatus={setSchedulerQueueStatus}
                  onResplitJobs={selectedLedgerProjectId > 0 ? handleResplitLedgerJobs : undefined}
                  resplitting={resplittingLedgerJobs}
                  rebalanceInventoryScope={rebalanceInventoryScope}
                  setRebalanceInventoryScope={setRebalanceInventoryScope}
                  rebalanceLookbackDays={rebalanceLookbackDays}
                  setRebalanceLookbackDays={setRebalanceLookbackDays}
                  rebalanceStrategy={rebalanceStrategy}
                  setRebalanceStrategy={setRebalanceStrategy}
                  rebalanceWarehouseScope={rebalanceWarehouseScope}
                  setRebalanceWarehouseScope={setRebalanceWarehouseScope}
                  rebalanceUseSelectedStation={rebalanceUseSelectedStation}
                  setRebalanceUseSelectedStation={setRebalanceUseSelectedStation}
                  blueprintSyncDefaultBPCRuns={blueprintSyncDefaultBPCRuns}
                  setBlueprintSyncDefaultBPCRuns={setBlueprintSyncDefaultBPCRuns}
                />
              </div>

              <section aria-label={t("industryBatchSectionSteps")}>
                <BatchSectionTitle
                  title={t("industryBatchSectionSteps")}
                  note={t("industryBatchStepsLeft", { count: batchOpenTaskCount })}
                />
                {batchHasNoSteps ? (
                  <div className="rounded-[10px] bg-surface-1 px-4 py-6 text-center">
                    <p className="text-xs text-fg-secondary">{t("industryBatchNoStepsBody")}</p>
                    <button
                      type="button"
                      onClick={() => setIndustryTab("find")}
                      className="mt-3 inline-flex items-center gap-1.5 rounded-md bg-eve-accent px-3 py-1.5 text-xs font-semibold text-eve-on-accent hover:opacity-90"
                    >
                      <Search className="h-4 w-4" aria-hidden="true" />
                      {t("industryBatchFind")}
                    </button>
                  </div>
                ) : (
                <div className="space-y-2">
                  <OpsNextActionCard
                    ledgerSnapshot={ledgerSnapshot}
                    taskDependencyBoard={taskDependencyBoard}
                    handleSetLedgerTaskStatus={handleSetLedgerTaskStatus}
                    updatingLedgerTaskId={updatingLedgerTaskId}
                    updatingLedgerTasksBulk={updatingLedgerTasksBulk}
                    slotCount={schedulerSlotCount}
                  />
                  <IndustryTrackingPanel
                    tracking={industryTracking}
                    tasks={ledgerSnapshot?.tasks ?? []}
                    projectNames={ledgerProjectNames}
                  />
                  <OpsTaskListPanel
                    {...batchTaskListProps}
                    show="open"
                    emptyMessage={t("industryBatchNoOpenSteps")}
                  />
                </div>
                )}
              </section>

              <section aria-label={t("industryBatchSectionMaterials")}>
                <BatchSectionTitle title={t("industryBatchSectionMaterials")} />
                {(() => {
                  // Highest quoted unit cost per type, same as the valuation's
                  // shortfall estimate, so the two figures agree.
                  const unitCost = new Map<number, number>();
                  for (const m of ledgerSnapshot?.materials ?? []) {
                    const u = m.unit_cost_isk ?? 0;
                    if (u > (unitCost.get(m.type_id) ?? 0)) unitCost.set(m.type_id, u);
                  }
                  const rows = ledgerSnapshot ? materialDiffToCoverageRows(ledgerSnapshot.material_diff, unitCost) : [];
                  // Shortfall = anything not already in stock: materials the
                  // plan intends to BUY or BUILD, plus anything it can't
                  // source. "Covered" (already stocked) is the only exclusion.
                  const shortfall = rows.filter((m) => (m.missing_qty ?? 0) > 0);
                  return (
                    <MaterialsPreviewPanel
                      inline
                      materials={rows}
                      shortfall={shortfall}
                      collapsed={false}
                      onToggleCollapse={() => {}}
                      activeTab={opsMaterialsTab}
                      onTabChange={setOpsMaterialsTab}
                      heightVh={30}
                      onHeightChange={() => {}}
                      title={t("industryBatchSectionMaterials")}
                      emptyFullMessage="No materials in this batch."
                      emptyShortMessage="Everything is covered — the batch can start."
                      emptyPreloadMessage={ledgerSnapshot ? t("industryBatchNoMaterials") : t("industryLedgerLoading")}
                      emptyHeaderNote={ledgerSnapshot ? t("industryBatchNoMaterialsShort") : ""}
                      headerActions={
                        <>
                          <button
                            type="button"
                            onClick={() => { void handleRebalanceLedgerMaterialsFromInventory(); }}
                            disabled={rebalancingLedgerMaterials || !ledgerSnapshot}
                            className="rounded-md px-2 py-1 text-[11px] text-fg-secondary hover:bg-surface-2 hover:text-fg disabled:opacity-40"
                            title="Rebalance material sourcing from current inventory"
                          >
                            Rebalance
                          </button>
                          <button
                            type="button"
                            onClick={() => setOpsRecalcOpen(true)}
                            disabled={selectedLedgerProjectId <= 0}
                            className="rounded-md px-2 py-1 text-[11px] text-fg-secondary hover:bg-surface-2 hover:text-fg disabled:opacity-40"
                          >
                            Recalc
                          </button>
                          <button
                            type="button"
                            onClick={() => { void handleSyncLedgerBlueprintPoolFromAssets(); }}
                            disabled={syncingLedgerBlueprintPool}
                            className="rounded-md px-2 py-1 text-[11px] text-fg-secondary hover:bg-surface-2 hover:text-fg disabled:opacity-40"
                          >
                            Sync BP
                          </button>
                          <button
                            type="button"
                            onClick={handleExportOpsMaterialsCSV}
                            className="rounded-md px-2 py-1 text-[11px] text-fg-secondary hover:bg-surface-2 hover:text-fg"
                          >
                            CSV
                          </button>
                          <button
                            type="button"
                            onClick={() => { void handleExportOpsMaterialsMultibuy(); }}
                            className="rounded-md bg-eve-accent/15 px-2 py-1 text-[11px] text-eve-accent hover:bg-eve-accent/25"
                          >
                            Multibuy
                          </button>
                        </>
                      }
                    />
                  );
                })()}
              </section>

              <section aria-label={t("industryBatchSectionDone")}>
                <BatchSectionTitle
                  title={t("industryBatchSectionDone")}
                  note={t("industryBatchDoneCount", { count: batchDoneTaskCount })}
                />
                <div className="space-y-2">
                  <OpsTaskListPanel
                    {...batchTaskListProps}
                    show="done"
                    emptyMessage={t("industryBatchNoDoneSteps")}
                  />
                  <OpsSellFloorPanel
                    ledgerSnapshot={ledgerSnapshot}
                    // Price where the batch is built (NPC station or a structure
                    // the character can see); with no station picked, fall back
                    // to the Analyze pricing hub, else Jita 4-4.
                    {...(selectedStationId > 0
                      ? { stationID: selectedStationId, stationName: selectedStationLabel }
                      : sharedPrefs.analyzePricingStationID > 0
                        ? {
                            stationID: sharedPrefs.analyzePricingStationID,
                            stationName: sharedPrefs.analyzePricingSystem || t("industrySellFloorPricingHub"),
                          }
                        : // In-game station name, a proper noun like the SDE names shown elsewhere.
                          { stationID: 60003760, stationName: "Jita IV - Moon 4 - Caldari Navy Assembly Plant" })}
                    brokerFeePercent={brokerFee}
                    salesTaxPercent={salesTaxPercent}
                    onError={(msg) => onError?.(msg)}
                  />
                </div>
              </section>
            </>
          )}

          <IndustryRecalcRemainingModal
            open={opsRecalcOpen}
            onClose={() => setOpsRecalcOpen(false)}
            projectID={selectedLedgerProjectId}
            onWarnings={(ws) => ws.forEach((w) => addToast(w, "warning", 10000))}
          />
        </div>
      )}

      {/* Results */}
      {industryTab === "find" && discoverSource === "search" && result && (
        <Suspense fallback={<div className="m-2 text-xs text-fg-tertiary">Loading analysis view...</div>}>
          <IndustryAnalysisResultsPanel
            result={result}
            viewMode={viewMode}
            setViewMode={setViewMode}
            salesTaxPercent={salesTaxPercent}
            brokerFee={brokerFee}
            onOpenExecutionPlan={setExecPlanMaterial}
            isLoggedIn={isLoggedIn}
            coverage={industryCoverage}
            coverageLoading={industryCoverageLoading}
            coverageMeta={industryCoverageMeta}
            coverageScope={rebalanceInventoryScope}
            onCoverageScopeChange={setRebalanceInventoryScope}
            coverageUseSelectedStation={rebalanceUseSelectedStation}
            onCoverageUseSelectedStationChange={setRebalanceUseSelectedStation}
            coverageStationLabel={selectedStationLabel}
            coverageDefaultBPCRuns={blueprintSyncDefaultBPCRuns}
            onCoverageDefaultBPCRunsChange={setBlueprintSyncDefaultBPCRuns}
            coverageIncludeCorpBlueprints={coverageIncludeCorpBlueprints}
            onCoverageIncludeCorpBlueprintsChange={setCoverageIncludeCorpBlueprints}
            onRefreshCoverage={handleCheckCurrentIndustryCoverage}
            onSeedLedgerDraft={handleSeedCurrentIndustryPlanFromAnalysis}
          />
        </Suspense>
      )}

      {/* Empty State */}
      {industryTab === "find" && discoverSource === "search" && !result && !analyzing && (
        <div className="flex-1 flex items-center justify-center min-h-[200px]">
          <EmptyState reason="no_item_selected" wikiSlug="Industry-Chain-Optimizer" />
        </div>
      )}

      <ExecutionPlannerPopup
        open={execPlanMaterial !== null}
        onClose={() => setExecPlanMaterial(null)}
        typeID={execPlanMaterial?.type_id ?? 0}
        typeName={execPlanMaterial?.type_name ?? ""}
        regionID={result?.region_id ?? 0}
        defaultQuantity={execPlanMaterial?.quantity ?? 100}
        isBuy={true}
        brokerFeePercent={brokerFee}
        salesTaxPercent={salesTaxPercent}
      />
      </div>
    </div>
  );
}

/** Heading for one section of the batch page, with an optional count. */
function BatchSectionTitle({ title, note }: { title: string; note?: string }) {
  return (
    <div className="mb-2 flex items-baseline gap-2 px-1">
      <h3 className="text-[13px] font-semibold text-fg">{title}</h3>
      {note && <span className="text-[12px] text-fg-tertiary">{note}</span>}
    </div>
  );
}
