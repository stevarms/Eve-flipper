import { withActiveGroup, type CharacterGroup } from "./characterGroups";
import type {
  AdvisorRunEnvelope,
  AccessToken,
  AlertHistoryEntry,
  AppConfig,
  AppStatus,
  AuthStatus,
  CharacterInfo,
  CharacterRoles,
  ContractDetails,
  ContractResult,
  CorpDashboard,
  CorpIndustryJob,
  CorpJournalEntry,
  CorpMarketOrderDetail,
  CorpMember,
  CorpMiningEntry,
  DemandRegionResponse,
  DemandRegionsResponse,
  ExecutionQuote,
  ExecutionPlanResult,
  EveLedgerDashboard,
  IncomeOnlineCharacter,
  IncomeRateResponse,
  NetWorthResponse,
  IncomeSession,
  FlipBacktestResult,
  FlipResult,
  HotZonesResponse,
  HostedAccessStatus,
  IndustryCoverageBlueprintNeed,
  IndustryCoverageMaterialNeed,
  IndustryCoverageResult,
  IndustryJob,
  IndustryJobStatus,
  IndustryLedger,
  IndustryMaterialDiff,
  IndustryMaterialPlanRecord,
  IndustryPlanPatch,
  IndustryPlanPreview,
  IndustryPlanSummary,
  IndustryPlanSchedulerInput,
  IndustryJobResplitSummary,
  IndustryProject,
  IndustryBlueprintFavorite,
  IndustryProjectSnapshot,
  IndustryProjectStatus,
  IndustryTaskRecord,
  IndustryTaskStatus,
  ItemIntelligence,
  FuzzworkImportResult,
  ItemSearchResult,
  OptimizerDiagnostic,
  OrderBookCleanupPlan,
  OrderBookCoverageResult,
  OrderBookRecordingSettings,
  OrderBookStats,
  OrderDeskOrder,
  OrderDeskResponse,
  DispositionResponse,
  PaperTrade,
  PaperTradeCreatePayload,
  PaperTradePatch,
  PaperTradeReconcileResponse,
  PIAlphaTimer,
  PIPlanetsResponse,
  PLEXDashboard,
  JournalLeaderboardRow,
  PortfolioPnL,
  PortfolioOptimization,
  RegionOpportunities,
  RouteResult,
  ScanParams,
  ScanRecord,
  SecurityVaultStatus,
  SolarSystemInfo,
  StationAIChatRequest,
  StationAIChatResponse,
  StationAIModelsRequest,
  StationAIModelsResponse,
  StationAIStreamMessage,
  StationCacheMeta,
  StationCommandResponse,
  StationInfo,
  StationsResponse,
  StructureRigsResponse,
  StationTrade,
  StationTradeState,
  StationTradeStateMode,
  TradingEdgeSummary,
  UndercutStatus,
  WatchlistItem,
  SystemDanger,
  KillSummary,
  RouteSafetySummary,
  Stockpile,
  StockpileItem,
  StockpileResolveInput,
  StockpileResolveResult,
  StockpileScanResult,
  HistoricalOrder,
  PositionsResponse,
  ManualPositionInput,
  TodayPlan,
  TodayPlanEnvelope,
  TodayActionStatePayload,
  HoldingRule,
  HoldingRulePercentilesResponse,
  AccumulateEnvelope,
  AccumulateResult,
  IndustryProjectTracking,
  IndustryTrackingMode,
} from "./types";
import type { CockpitLoadout, CockpitPreferences } from "./cockpit";
import {
  browserEsiUiDisabled,
  openContractViaBrowser,
  openMarketViaBrowser,
  setWaypointViaBrowser,
} from "./browserEsiUi";

const BASE = import.meta.env.VITE_API_URL || "";

const USER_ID_STORAGE_KEY = "eveflipper_uid_v1";
const USER_ID_HEADER_NAME = "X-EveFlipper-UID";
const DESKTOP_USER_ID = "eveflipper_desktop";

function isDesktopRuntime(): boolean {
  const runtime = window as unknown as {
    runtime?: { BrowserOpenURL?: unknown };
  };
  return typeof runtime.runtime?.BrowserOpenURL === "function";
}

function isValidUserID(value: string): boolean {
  return /^[A-Za-z0-9_-]{1,128}$/.test(value);
}

function generateUserID(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  return `${Date.now()}_${Math.random().toString(36).slice(2, 12)}`;
}

function getClientUserID(): string {
  if (isDesktopRuntime()) {
    return DESKTOP_USER_ID;
  }

  try {
    const existing = (window.localStorage.getItem(USER_ID_STORAGE_KEY) || "").trim();
    if (isValidUserID(existing)) {
      return existing;
    }
  } catch {
    // ignore storage access errors
  }

  const created = generateUserID();
  if (isValidUserID(created)) {
    try {
      window.localStorage.setItem(USER_ID_STORAGE_KEY, created);
    } catch {
      // ignore storage access errors
    }
    return created;
  }
  return "desktop_user";
}

/** Fired when the server answers 401: the sign-in the page believes in is
 *  gone (revoked, or signed out in another tab). useAuth re-reads status. */
export const AUTH_EXPIRED_EVENT = "eve-flipper:auth-expired";

function apiFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  // The active character group narrows every "all characters" request.
  if (typeof input === "string") input = withActiveGroup(input);
  else if (input instanceof URL) input = withActiveGroup(input.toString());
  const headers = new Headers(init?.headers ?? undefined);
  if (isDesktopRuntime()) {
    headers.set(USER_ID_HEADER_NAME, getClientUserID());
  }
  // Never answer from the browser cache. A reverse proxy once served its own
  // default page for /api/status; the browser kept it and reported the server
  // unreachable for weeks. Server headers cannot evict a copy like that.
  return window.fetch(input, { credentials: "include", cache: "no-store", ...init, headers }).then((res) => {
    if (res.status === 401) window.dispatchEvent(new Event(AUTH_EXPIRED_EVENT));
    return res;
  });
}

function hostedAccessErrorMessage(code: string, decision?: Record<string, unknown>): string {
  const feature = typeof decision?.feature === "string" ? decision.feature.replace(/_/g, " ") : "this action";
  const used = typeof decision?.used === "number" ? decision.used : null;
  const limit = typeof decision?.limit === "number" ? decision.limit : null;
  const remaining = typeof decision?.remaining === "number" ? decision.remaining : null;
  const windowName = typeof decision?.window === "string" && decision.window ? decision.window : "current window";
  const usage = limit != null && used != null ? ` (${used}/${limit} used in the ${windowName})` : "";

  switch (code) {
    case "quota_exhausted":
      return `Hosted ${feature} quota is exhausted${usage}. Open the Access tab to renew or upgrade.`;
    case "hosted_identity_required":
      return "Hosted access requires an EVE login. Log in with EVE again, then retry.";
    case "feature_denied":
      return remaining === 0
        ? `Hosted ${feature} is not available on the current plan. Open the Access tab to upgrade.`
        : `Hosted ${feature} is not available on the current plan.`;
    default:
      return "";
  }
}

// Helper to handle HTTP errors consistently
async function handleResponse<T>(res: Response): Promise<T> {
  if (!res.ok) {
    let errorMessage = `HTTP ${res.status}`;
    try {
      const err = await res.json();
      const hostedMessage = typeof err.error === "string" ? hostedAccessErrorMessage(err.error, err.decision) : "";
      if (hostedMessage) {
        errorMessage = hostedMessage;
      } else {
        errorMessage = err.error || err.message || errorMessage;
      }
    } catch {
      // Response body is not JSON
    }
    throw new Error(errorMessage);
  }

  // A 2xx whose body will not parse is a server bug, not a user error, and it
  // used to surface as a bare browser SyntaxError naming no endpoint — which
  // is unactionable when a dozen calls are in flight. Say which route did it.
  try {
    return (await res.json()) as T;
  } catch (e) {
    const detail = e instanceof Error ? e.message : String(e);
    let route = res.url;
    try {
      route = new URL(res.url).pathname;
    } catch {
      // Relative or otherwise unparseable URL; the raw value still identifies it.
    }
    throw new Error(`Malformed response from ${route} (HTTP ${res.status}): ${detail}`);
  }
}

export interface AchievementState {
  user_id: string;
  achievement_id: string;
  progress: number;
  unlocked_at: string;
  seen: boolean;
  created_at: string;
  updated_at: string;
}

export interface AchievementProgressPatch {
  achievement_id: string;
  progress: number;
  unlocked_at: string;
  seen?: boolean;
  mode?: "set" | "increment" | "replace";
}

export interface AchievementStatesResponse {
  states: AchievementState[];
  count: number;
}

export interface AchievementPatchResponse {
  ok: boolean;
  states: AchievementState[];
  unlocked: AchievementState[];
}

// Generic NDJSON message type
type NdjsonGenericMessage<T> =
  | { type: "progress"; message: string }
  | { type: "result"; data: T[]; count?: number; scan_id?: number; cache_meta?: StationCacheMeta }
  | { type: "error"; message: string };

// Generic NDJSON streaming helper to eliminate code duplication
/**
 * Read an NDJSON body line by line. Flushes the decoder and hands over a
 * final line that has no trailing newline, which a hand-rolled loop that
 * stops at `done` drops.
 */
async function readNdjsonLines(body: ReadableStream<Uint8Array>, onLine: (line: string) => void): Promise<void> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split("\n");
      buffer = lines.pop() ?? "";
      for (const line of lines) {
        if (line.trim()) onLine(line);
      }
    }
    buffer += decoder.decode();
    if (buffer.trim()) onLine(buffer);
  } catch (err) {
    // An error line or a bad line ends the read; cancel so the connection
    // is not left open with the body half consumed.
    reader.cancel().catch(() => {});
    throw err;
  }
}

async function streamNdjson<T>(
  url: string,
  body: object,
  onProgress: (msg: string) => void,
  signal?: AbortSignal,
  errorMessage = "Request failed",
  onResult?: (msg: Extract<NdjsonGenericMessage<T>, { type: "result" }>) => void
): Promise<T[]> {
  const res = await apiFetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
  });

  if (!res.ok) {
    let errMsg = errorMessage;
    try {
      const err = await res.json();
      errMsg = err.error || err.message || errMsg;
    } catch {
      // Response body is not JSON
    }
    throw new Error(errMsg);
  }

  if (!res.body) {
    throw new Error("Response body is null");
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let results: T[] = [];

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });

    const lines = buffer.split("\n");
    buffer = lines.pop() ?? "";

    for (const line of lines) {
      if (!line.trim()) continue;
      const msg = JSON.parse(line) as NdjsonGenericMessage<T>;
      if (msg.type === "progress") {
        onProgress(msg.message);
      } else if (msg.type === "result") {
        results = msg.data ?? [];
        onResult?.(msg);
      } else if (msg.type === "error") {
        throw new Error(msg.message);
      }
    }
  }
  buffer += decoder.decode();

  // Handle remaining buffer
  if (buffer.trim()) {
    const msg = JSON.parse(buffer) as NdjsonGenericMessage<T>;
    if (msg.type === "result") {
      results = msg.data ?? [];
      onResult?.(msg);
    }
    else if (msg.type === "error") throw new Error(msg.message);
  }

  return results;
}

/** Ask the server to check CCP for a newer SDE now. Progress shows in /api/status. */
export async function requestSDEUpdate(): Promise<void> {
  const res = await apiFetch(`${BASE}/api/sde/update`, { method: "POST" });
  await handleResponse<{ started: boolean; state: string }>(res);
}

export async function getStatus(signal?: AbortSignal): Promise<AppStatus> {
  const res = await apiFetch(`${BASE}/api/status`, { signal });
  return handleResponse<AppStatus>(res);
}

export interface UpdateCheckStatus {
  current_version: string;
  latest_version?: string;
  has_update: boolean;
  dismissed_for_session?: boolean;
  auto_update_supported: boolean;
  release_url?: string;
  published_at?: string;
  platform: string;
  asset_name?: string;
  check_error?: string;
}

export interface UpdateApplyResponse {
  ok: boolean;
  message?: string;
  from_version?: string;
  to_version?: string;
  asset_name?: string;
}

export async function getUpdateCheckStatus(): Promise<UpdateCheckStatus> {
  const res = await apiFetch(`${BASE}/api/update/check`);
  return handleResponse<UpdateCheckStatus>(res);
}

export async function applyAppUpdate(): Promise<UpdateApplyResponse> {
  const res = await apiFetch(`${BASE}/api/update/apply`, {
    method: "POST",
  });
  return handleResponse<UpdateApplyResponse>(res);
}

export async function skipAppUpdateForSession(version: string): Promise<{ ok: boolean; version: string }> {
  const res = await apiFetch(`${BASE}/api/update/skip`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ version }),
  });
  return handleResponse<{ ok: boolean; version: string }>(res);
}

export async function getConfig(): Promise<AppConfig> {
  const res = await apiFetch(`${BASE}/api/config`);
  return handleResponse<AppConfig>(res);
}

export async function updateConfig(patch: Partial<AppConfig>): Promise<AppConfig> {
  const res = await apiFetch(`${BASE}/api/config`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  return handleResponse<AppConfig>(res);
}

export interface CockpitPreferencesResponse {
  preferences: CockpitPreferences;
  stored: boolean;
  updated_at?: string;
  active_loadout_id?: string;
  loadout?: CockpitLoadout;
  loadouts?: CockpitLoadout[];
}

export interface CockpitLoadoutsResponse {
  loadouts: CockpitLoadout[];
  active_loadout_id: string;
  preferences: CockpitPreferences;
  stored: boolean;
}

export interface CockpitLoadoutRequest {
  name: string;
  preferences?: CockpitPreferences;
  activate?: boolean;
}

export async function getCockpitPreferencesRemote(): Promise<CockpitPreferencesResponse> {
  const res = await apiFetch(`${BASE}/api/cockpit/preferences`);
  return handleResponse<CockpitPreferencesResponse>(res);
}

export async function updateCockpitPreferencesRemote(
  preferences: CockpitPreferences,
): Promise<CockpitPreferencesResponse> {
  const res = await apiFetch(`${BASE}/api/cockpit/preferences`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(preferences),
  });
  return handleResponse<CockpitPreferencesResponse>(res);
}

export async function getCockpitLoadoutsRemote(): Promise<CockpitLoadoutsResponse> {
  const res = await apiFetch(`${BASE}/api/cockpit/loadouts`);
  return handleResponse<CockpitLoadoutsResponse>(res);
}

export async function createCockpitLoadoutRemote(
  payload: CockpitLoadoutRequest,
): Promise<CockpitPreferencesResponse> {
  const res = await apiFetch(`${BASE}/api/cockpit/loadouts`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<CockpitPreferencesResponse>(res);
}

export async function updateCockpitLoadoutRemote(
  loadoutID: string,
  payload: CockpitLoadoutRequest,
): Promise<CockpitPreferencesResponse> {
  const res = await apiFetch(`${BASE}/api/cockpit/loadouts/${encodeURIComponent(loadoutID)}`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<CockpitPreferencesResponse>(res);
}

export async function activateCockpitLoadoutRemote(loadoutID: string): Promise<CockpitPreferencesResponse> {
  const res = await apiFetch(`${BASE}/api/cockpit/loadouts/${encodeURIComponent(loadoutID)}/activate`, {
    method: "POST",
  });
  return handleResponse<CockpitPreferencesResponse>(res);
}

export async function deleteCockpitLoadoutRemote(loadoutID: string): Promise<CockpitLoadoutsResponse> {
  const res = await apiFetch(`${BASE}/api/cockpit/loadouts/${encodeURIComponent(loadoutID)}`, {
    method: "DELETE",
  });
  return handleResponse<CockpitLoadoutsResponse>(res);
}

/* eslint-disable @typescript-eslint/no-explicit-any */
export interface ServerSavedPreset {
  id: string;
  name: string;
  tab: string;
  params: Record<string, any>;
  active: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface CreateSavedPresetRequest {
  tab: string;
  name: string;
  params: Record<string, any>;
  /** Defaults to true server-side -- saving new params applies them immediately. */
  activate?: boolean;
}

export interface UpdateSavedPresetRequest {
  name?: string;
  params?: Record<string, any>;
  activate?: boolean;
}
/* eslint-enable @typescript-eslint/no-explicit-any */

export interface SavedPresetsResponse {
  presets: ServerSavedPreset[];
}

export interface SavedPresetResponse {
  preset: ServerSavedPreset;
  presets: ServerSavedPreset[];
}

export async function getSavedPresets(): Promise<SavedPresetsResponse> {
  const res = await apiFetch(`${BASE}/api/presets`);
  return handleResponse<SavedPresetsResponse>(res);
}

export async function createSavedPreset(payload: CreateSavedPresetRequest): Promise<SavedPresetResponse> {
  const res = await apiFetch(`${BASE}/api/presets`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<SavedPresetResponse>(res);
}

export async function updateSavedPreset(
  presetID: string,
  patch: UpdateSavedPresetRequest,
): Promise<SavedPresetResponse> {
  const res = await apiFetch(`${BASE}/api/presets/${encodeURIComponent(presetID)}`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  return handleResponse<SavedPresetResponse>(res);
}

export async function activateSavedPreset(presetID: string): Promise<SavedPresetResponse> {
  const res = await apiFetch(`${BASE}/api/presets/${encodeURIComponent(presetID)}/activate`, {
    method: "POST",
  });
  return handleResponse<SavedPresetResponse>(res);
}

export async function deleteSavedPreset(presetID: string): Promise<SavedPresetsResponse> {
  const res = await apiFetch(`${BASE}/api/presets/${encodeURIComponent(presetID)}`, {
    method: "DELETE",
  });
  return handleResponse<SavedPresetsResponse>(res);
}

export async function testAlertChannels(message?: string): Promise<{ sent: string[]; failed?: Record<string, string> }> {
  const res = await apiFetch(`${BASE}/api/alerts/test`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ message: message ?? "" }),
  });
  return handleResponse<{ sent: string[]; failed?: Record<string, string> }>(res);
}

export async function autocomplete(query: string): Promise<string[]> {
  const res = await apiFetch(`${BASE}/api/systems/autocomplete?q=${encodeURIComponent(query)}`);
  const data = await handleResponse<{ systems?: string[] }>(res);
  return data.systems ?? [];
}

export async function autocompleteRegion(query: string): Promise<string[]> {
  const res = await apiFetch(`${BASE}/api/regions/autocomplete?q=${encodeURIComponent(query)}`);
  const data = await handleResponse<{ regions?: string[] }>(res);
  return data.regions ?? [];
}

export async function getSystemsList(
  query?: string,
  limit?: number,
  signal?: AbortSignal,
): Promise<SolarSystemInfo[]> {
  const qp = new URLSearchParams();
  if (query && query.trim() !== "") qp.set("q", query.trim());
  if (limit != null && limit > 0) qp.set("limit", String(limit));
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/systems${qs ? `?${qs}` : ""}`, { signal });
  const data = await handleResponse<{ systems?: SolarSystemInfo[] }>(res);
  return data.systems ?? [];
}

export async function scan(
  params: ScanParams,
  onProgress: (msg: string) => void,
  signal?: AbortSignal,
  onMeta?: (meta: StationCacheMeta | undefined) => void
): Promise<FlipResult[]> {
  return streamNdjson<FlipResult>(
    `${BASE}/api/scan`,
    params,
    onProgress,
    signal,
    "Scan failed",
    (msg) => onMeta?.(msg.cache_meta),
  );
}

export async function scanMultiRegion(
  params: ScanParams,
  onProgress: (msg: string) => void,
  signal?: AbortSignal,
  onMeta?: (meta: StationCacheMeta | undefined) => void
): Promise<FlipResult[]> {
  return streamNdjson<FlipResult>(
    `${BASE}/api/scan/multi-region`,
    params,
    onProgress,
    signal,
    "Multi-region scan failed",
    (msg) => onMeta?.(msg.cache_meta),
  );
}

export async function scanRegionalDayTrader(
  params: ScanParams,
  onProgress: (msg: string) => void,
  signal?: AbortSignal,
  onMeta?: (meta: StationCacheMeta | undefined) => void,
  onSummary?: (summary: { count: number; targetRegionName: string; periodDays: number }) => void,
): Promise<FlipResult[]> {
  return streamNdjson<FlipResult>(
    `${BASE}/api/scan/regional-day`,
    params,
    onProgress,
    signal,
    "Regional day trader scan failed",
    (msg) => {
      onMeta?.(msg.cache_meta);
      const raw = msg as {
        count?: number;
        target_region_name?: string;
        period_days?: number;
      };
      onSummary?.({
        count: raw.count ?? 0,
        targetRegionName: raw.target_region_name ?? "",
        periodDays: raw.period_days ?? 14,
      });
    },
  );
}

export async function scanContracts(
  params: ScanParams,
  onProgress: (msg: string) => void,
  signal?: AbortSignal,
  onMeta?: (meta: StationCacheMeta | undefined) => void
): Promise<ContractResult[]> {
  return streamNdjson<ContractResult>(
    `${BASE}/api/scan/contracts`,
    params,
    onProgress,
    signal,
    "Contract scan failed",
    (msg) => onMeta?.(msg.cache_meta),
  );
}

export async function findRoutes(
  params: ScanParams,
  minHops: number,
  maxHops: number,
  onProgress: (msg: string) => void,
  signal?: AbortSignal
): Promise<RouteResult[]> {
  return streamNdjson<RouteResult>(
    `${BASE}/api/route/find`,
    {
      system_name: params.system_name,
      ignored_system_ids: params.ignored_system_ids ?? [],
      target_system_name: params.route_target_system_name,
      cargo_capacity: params.cargo_capacity,
      route_mode: params.route_mode,
      route_cargo_capacity: params.route_cargo_capacity,
      route_ship_profile: params.route_ship_profile,
      route_minutes_per_jump: params.route_minutes_per_jump,
      route_dock_minutes: params.route_dock_minutes,
      route_safety_delay_percent: params.route_safety_delay_percent,
      min_margin: params.min_margin,
      min_isk_per_jump: params.route_min_isk_per_jump,
      sales_tax_percent: params.sales_tax_percent,
      broker_fee_percent: params.broker_fee_percent,
      split_trade_fees: params.split_trade_fees,
      buy_broker_fee_percent: params.buy_broker_fee_percent,
      sell_broker_fee_percent: params.sell_broker_fee_percent,
      buy_sales_tax_percent: params.buy_sales_tax_percent,
      sell_sales_tax_percent: params.sell_sales_tax_percent,
      min_hops: minHops,
      max_hops: maxHops,
      min_route_security: params.min_route_security,
      allow_empty_hops: params.route_allow_empty_hops,
      include_structures: params.include_structures,
    },
    onProgress,
    signal,
    "Route search failed"
  );
}

export async function runFlipBacktest(params: {
  rows: FlipResult[];
  strategy_mode?: "hold" | "instant_flip";
  /**
   * "station_maker" is a separate simulation, not a pricing tweak: one venue,
   * maker on both legs. The server routes it before the taker replay.
   */
  instant_price_mode?: "scan_spread" | "history_pair" | "recorded_orderbook" | "station_maker";
  hold_days?: number;
  window_days?: number;
  max_rows?: number;
  entry_spacing_days?: number;
  travel_cooldown_days?: number;
  non_overlapping?: boolean;
  quantity_mode?: "scan" | "fixed" | "budget";
  fixed_quantity?: number;
  budget_isk?: number;
  buy_price_source?: "history" | "scan";
  volume_fill_fraction?: number;
  skip_unfillable?: boolean;
  buy_price_markup_percent?: number;
  sell_price_haircut_percent?: number;
  min_roi_percent?: number;
  exclude_open_trades?: boolean;
  sales_tax_percent?: number;
  broker_fee_percent?: number;
  split_trade_fees?: boolean;
  buy_broker_fee_percent?: number;
  sell_broker_fee_percent?: number;
  buy_sales_tax_percent?: number;
  sell_sales_tax_percent?: number;
  orderbook_max_age_minutes?: number;
  orderbook_cooldown_minutes?: number;
  cooldown_mode?: "manual" | "route_time";
  cargo_capacity?: number;
  route_minutes_per_jump?: number;
  route_dock_minutes?: number;
  route_safety_multiplier?: number;
  route_safety_mode?: "manual" | "auto";
  route_min_security?: number;
  route_min_cooldown_minutes?: number;
  signal?: AbortSignal;
}): Promise<FlipBacktestResult> {
  const { signal, ...body } = params;
  const res = await apiFetch(`${BASE}/api/backtest/flips`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    signal,
    body: JSON.stringify(body),
  });
  return handleResponse<FlipBacktestResult>(res);
}

export async function checkOrderBookCoverage(params: {
  rows: FlipResult[];
  window_days?: number;
  max_rows?: number;
  orderbook_max_age_minutes?: number;
  orderbook_cooldown_minutes?: number;
  signal?: AbortSignal;
}): Promise<OrderBookCoverageResult> {
  const { signal, ...body } = params;
  const res = await apiFetch(`${BASE}/api/orderbook/coverage`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    signal,
    body: JSON.stringify(body),
  });
  return handleResponse<OrderBookCoverageResult>(res);
}

export async function getOrderBookStats(limit = 10): Promise<OrderBookStats> {
  const qp = new URLSearchParams();
  if (limit > 0) qp.set("limit", String(limit));
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/orderbook/stats${qs ? `?${qs}` : ""}`);
  return handleResponse<OrderBookStats>(res);
}

// Archiving is on, but narrow: scans record only the types the owner deals in,
// at most one snapshot per market every 30 minutes, swept after a week. The
// switch is here for turning it off entirely, which freezes what you have
// rather than aging it out.
export async function getOrderBookRecording(): Promise<OrderBookRecordingSettings> {
  const res = await apiFetch(`${BASE}/api/orderbook/recording`);
  return handleResponse<OrderBookRecordingSettings>(res);
}

export async function setOrderBookRecording(
  enabled: boolean,
): Promise<OrderBookRecordingSettings> {
  const res = await apiFetch(`${BASE}/api/orderbook/recording`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ enabled }),
  });
  return handleResponse<OrderBookRecordingSettings>(res);
}

export async function cleanupOrderBook(params: {
  keep_days: number;
  dry_run?: boolean;
  vacuum?: boolean;
}): Promise<OrderBookCleanupPlan> {
  const res = await apiFetch(`${BASE}/api/orderbook/cleanup`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
  });
  return handleResponse<OrderBookCleanupPlan>(res);
}

/**
 * Backfill stored order books from the Fuzzwork archive.
 *
 * ESI never serves historical books, so without this the replay can only reach
 * back to whenever recording was switched on -- which is why the recorded-book
 * backtest so often has nothing to work with.
 *
 * Streams NDJSON because the work is minutes long and per-file: a plan of 130
 * snapshots is several GB, and a progress bar is the difference between waiting
 * and assuming it hung. Hand-rolled rather than built on `streamNdjson` for the
 * same reason `refreshTodayPlan` is -- that helper expects an array of rows and
 * this emits one object.
 *
 * Call it with `dry_run` first: the result states the file count and transfer
 * size without downloading anything.
 */
export async function importFuzzworkOrderbooks(
  params: {
    region_id?: number;
    daily_days?: number;
    weekly_days?: number;
    max_files?: number;
    dry_run?: boolean;
  },
  onProgress: (msg: string) => void,
  signal?: AbortSignal,
): Promise<FuzzworkImportResult> {
  const res = await apiFetch(`${BASE}/api/orderbook/import/fuzzwork`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
    signal,
  });

  if (!res.ok) {
    let message = "Could not import from the archive";
    try {
      const err = await res.json();
      message = err.error || err.message || message;
    } catch {
      // Body was not JSON; the generic message stands.
    }
    throw new Error(message);
  }
  if (!res.body) throw new Error("Response body is null");

  let out: FuzzworkImportResult | null = null;
  await readNdjsonLines(res.body, (line) => {
    const msg = JSON.parse(line) as
      | { type: "progress"; message: string }
      | { type: "result"; data: FuzzworkImportResult }
      | { type: "error"; message: string };
    if (msg.type === "progress") onProgress(msg.message);
    else if (msg.type === "result") out = msg.data;
    else if (msg.type === "error") throw new Error(msg.message);
  });

  if (!out) throw new Error("The import stream ended without a result");
  return out;
}

export interface PaperTradesResponse {
  trades: PaperTrade[];
  count: number;
}

export async function getPaperTrades(params?: {
  status?: "active" | "all" | string;
  limit?: number;
}): Promise<PaperTradesResponse> {
  const qp = new URLSearchParams();
  if (params?.status) qp.set("status", params.status);
  if (params?.limit != null && params.limit > 0) qp.set("limit", String(params.limit));
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/auth/paper-trades${qs ? `?${qs}` : ""}`);
  const data = await handleResponse<PaperTradesResponse>(res);
  return {
    trades: Array.isArray(data.trades) ? data.trades : [],
    count: Number.isFinite(data.count) ? data.count : 0,
  };
}

export async function createPaperTrade(
  payload: PaperTradeCreatePayload,
): Promise<{ ok: boolean; trade: PaperTrade }> {
  const res = await apiFetch(`${BASE}/api/auth/paper-trades`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<{ ok: boolean; trade: PaperTrade }>(res);
}

export async function reconcilePaperTrades(params?: {
  status?: "active" | "all" | string;
  limit?: number;
  scope?: "active" | "all";
  character_id?: number;
}): Promise<PaperTradeReconcileResponse> {
  const qp = new URLSearchParams();
  if (params?.status) qp.set("status", params.status);
  if (params?.limit != null && params.limit > 0) qp.set("limit", String(params.limit));
  if (params?.scope === "all") qp.set("scope", "all");
  if (params?.character_id != null && params.character_id > 0) qp.set("character_id", String(params.character_id));
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/auth/paper-trades/reconcile${qs ? `?${qs}` : ""}`, {
    method: "POST",
  });
  const data = await handleResponse<PaperTradeReconcileResponse>(res);
  return {
    ...data,
    rows: Array.isArray(data.rows) ? data.rows : [],
    warnings: Array.isArray(data.warnings) ? data.warnings : [],
  };
}

export async function updatePaperTrade(
  tradeID: number,
  patch: PaperTradePatch,
): Promise<{ ok: boolean; trade: PaperTrade }> {
  const res = await apiFetch(`${BASE}/api/auth/paper-trades/${tradeID}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  return handleResponse<{ ok: boolean; trade: PaperTrade }>(res);
}

export async function deletePaperTrade(
  tradeID: number,
): Promise<{ ok: boolean; deleted: number }> {
  const res = await apiFetch(`${BASE}/api/auth/paper-trades/${tradeID}`, {
    method: "DELETE",
  });
  return handleResponse<{ ok: boolean; deleted: number }>(res);
}

export async function getTradingEdgeSummary(params?: {
  type_id?: number;
  group_name?: string;
  station?: string;
}): Promise<TradingEdgeSummary> {
  const qp = new URLSearchParams();
  if (params?.type_id != null && params.type_id > 0) qp.set("type_id", String(params.type_id));
  if (params?.group_name) qp.set("group_name", params.group_name);
  if (params?.station) qp.set("station", params.station);
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/auth/trading-edge${qs ? `?${qs}` : ""}`);
  const data = await handleResponse<TradingEdgeSummary>(res);
  return {
    ...data,
    items: Array.isArray(data.items) ? data.items : [],
    categories: Array.isArray(data.categories) ? data.categories : [],
    stations: Array.isArray(data.stations) ? data.stations : [],
    loss_buckets: Array.isArray(data.loss_buckets) ? data.loss_buckets : [],
    presets: Array.isArray(data.presets) ? data.presets : [],
    warnings: Array.isArray(data.warnings) ? data.warnings : [],
  };
}

export async function getAchievementStates(): Promise<AchievementStatesResponse> {
  const res = await apiFetch(`${BASE}/api/auth/achievements`);
  const data = await handleResponse<AchievementStatesResponse>(res);
  return {
    states: Array.isArray(data.states) ? data.states : [],
    count: Number.isFinite(data.count) ? data.count : 0,
  };
}

export async function patchAchievementProgress(
  patches: AchievementProgressPatch[],
): Promise<AchievementPatchResponse> {
  const res = await apiFetch(`${BASE}/api/auth/achievements`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ patches }),
  });
  const data = await handleResponse<AchievementPatchResponse>(res);
  return {
    ok: !!data.ok,
    states: Array.isArray(data.states) ? data.states : [],
    unlocked: Array.isArray(data.unlocked) ? data.unlocked : [],
  };
}

export async function markAchievementsSeen(ids: string[]): Promise<{ ok: boolean; states: AchievementState[] }> {
  const res = await apiFetch(`${BASE}/api/auth/achievements/seen`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ ids }),
  });
  const data = await handleResponse<{ ok: boolean; states: AchievementState[] }>(res);
  return {
    ok: !!data.ok,
    states: Array.isArray(data.states) ? data.states : [],
  };
}

// --- Watchlist ---

export async function getWatchlist(): Promise<WatchlistItem[]> {
  const res = await apiFetch(`${BASE}/api/watchlist`);
  return handleResponse<WatchlistItem[]>(res);
}

export interface AddWatchlistResult {
  items: WatchlistItem[];
  inserted: boolean;
}

export async function addToWatchlist(typeId: number, typeName: string, alertMinMargin: number = 0): Promise<AddWatchlistResult> {
  const res = await apiFetch(`${BASE}/api/watchlist`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      type_id: typeId,
      type_name: typeName,
      alert_min_margin: alertMinMargin,
      alert_enabled: alertMinMargin > 0,
      alert_metric: "margin_percent",
      alert_threshold: alertMinMargin,
    }),
  });
  return handleResponse<AddWatchlistResult>(res);
}

export async function removeFromWatchlist(typeId: number): Promise<WatchlistItem[]> {
  const res = await apiFetch(`${BASE}/api/watchlist/${typeId}`, { method: "DELETE" });
  return handleResponse<WatchlistItem[]>(res);
}

export async function updateWatchlistItem(typeId: number, patch: {
  alert_min_margin?: number;
  alert_enabled?: boolean;
  alert_metric?: "margin_percent" | "total_profit" | "profit_per_unit" | "daily_volume";
  alert_threshold?: number;
}): Promise<WatchlistItem[]> {
  const res = await apiFetch(`${BASE}/api/watchlist/${typeId}`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  return handleResponse<WatchlistItem[]>(res);
}

export async function getAlertHistory(typeId?: number, limit?: number, offset?: number): Promise<AlertHistoryEntry[]> {
  const params = new URLSearchParams();
  if (typeId) params.set("type_id", String(typeId));
  if (limit) params.set("limit", String(limit));
  if (offset && offset > 0) params.set("offset", String(offset));
  const query = params.toString();
  const res = await apiFetch(`${BASE}/api/alerts/history${query ? `?${query}` : ""}`);
  return handleResponse<AlertHistoryEntry[]>(res);
}

// --- Station Trading ---

export async function getStations(systemName: string, signal?: AbortSignal): Promise<StationsResponse> {
  const res = await apiFetch(`${BASE}/api/stations?system=${encodeURIComponent(systemName)}`, { signal });
  return handleResponse<StationsResponse>(res);
}

export async function getStructures(
  systemId: number,
  regionId: number,
  signal?: AbortSignal,
  characterId?: CharacterScope,
): Promise<StationInfo[]> {
  const params = new URLSearchParams();
  params.set("system_id", String(systemId));
  params.set("region_id", String(regionId));
  if (characterId != null && characterId !== "all") {
    params.set("character_id", String(characterId));
  }
  const res = await apiFetch(`${BASE}/api/auth/structures?${params.toString()}`, { signal });
  return handleResponse<StationInfo[]>(res);
}

// Standup rig catalog — served static once per SDE load, cached in-memory
// via a module-level Promise so all rig-picker mounts share one fetch.
let structureRigsCache: Promise<StructureRigsResponse> | null = null;
export function getStructureRigs(): Promise<StructureRigsResponse> {
  if (structureRigsCache == null) {
    structureRigsCache = apiFetch(`${BASE}/api/industry/structure-rigs`)
      .then((res) => handleResponse<StructureRigsResponse>(res))
      .catch((e) => {
        // Cache invalidates on failure so a retry has a chance to succeed.
        structureRigsCache = null;
        throw e;
      });
  }
  return structureRigsCache;
}

export async function getExecutionPlan(params: {
  type_id: number;
  region_id: number;
  system_id?: number;
  location_id?: number;
  quantity: number;
  is_buy: boolean;
  character_id?: CharacterScope;
  /** Days of history for impact calibration (λ, η, n*). From station trading "Period (days)" when present. */
  impact_days?: number;
  signal?: AbortSignal;
}): Promise<ExecutionPlanResult> {
  const query = new URLSearchParams();
  appendCharacterScope(query, params.character_id);
  const res = await apiFetch(`${BASE}/api/execution/plan${query.toString() ? `?${query.toString()}` : ""}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    signal: params.signal,
    body: JSON.stringify({
      type_id: params.type_id,
      region_id: params.region_id,
      system_id: params.system_id ?? 0,
      location_id: params.location_id ?? 0,
      quantity: params.quantity,
      is_buy: params.is_buy,
      impact_days: params.impact_days ?? 0,
    }),
  });
  return handleResponse<ExecutionPlanResult>(res);
}

export async function getExecutionQuote(params: {
  type_id: number;
  quantity: number;
  buy_region_id: number;
  buy_system_id?: number;
  buy_location_id?: number;
  sell_region_id: number;
  sell_system_id?: number;
  sell_location_id?: number;
  packaged_volume_m3?: number;
  shipping_cost_per_m3_jump?: number;
  shipping_jumps?: number;
  broker_fee_percent?: number;
  sales_tax_percent?: number;
  split_trade_fees?: boolean;
  buy_broker_fee_percent?: number;
  sell_broker_fee_percent?: number;
  buy_sales_tax_percent?: number;
  sell_sales_tax_percent?: number;
  character_id?: CharacterScope;
  impact_days?: number;
  signal?: AbortSignal;
}): Promise<ExecutionQuote> {
  const query = new URLSearchParams();
  appendCharacterScope(query, params.character_id);
  const res = await apiFetch(`${BASE}/api/execution/plan${query.toString() ? `?${query.toString()}` : ""}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    signal: params.signal,
    body: JSON.stringify({
      include_quote: true,
      type_id: params.type_id,
      region_id: params.buy_region_id,
      system_id: params.buy_system_id ?? 0,
      location_id: params.buy_location_id ?? 0,
      quantity: params.quantity,
      is_buy: true,
      impact_days: params.impact_days ?? 0,
      buy_region_id: params.buy_region_id,
      buy_system_id: params.buy_system_id ?? 0,
      buy_location_id: params.buy_location_id ?? 0,
      sell_region_id: params.sell_region_id,
      sell_system_id: params.sell_system_id ?? 0,
      sell_location_id: params.sell_location_id ?? 0,
      packaged_volume_m3: params.packaged_volume_m3 ?? 0,
      shipping_cost_per_m3_jump: params.shipping_cost_per_m3_jump ?? 0,
      shipping_jumps: params.shipping_jumps ?? 0,
      broker_fee_percent: params.broker_fee_percent ?? 0,
      sales_tax_percent: params.sales_tax_percent ?? 0,
      split_trade_fees: params.split_trade_fees ?? false,
      buy_broker_fee_percent: params.buy_broker_fee_percent ?? 0,
      sell_broker_fee_percent: params.sell_broker_fee_percent ?? 0,
      buy_sales_tax_percent: params.buy_sales_tax_percent ?? 0,
      sell_sales_tax_percent: params.sell_sales_tax_percent ?? 0,
    }),
  });
  const plan = await handleResponse<ExecutionPlanResult>(res);
  if (!plan.quote) {
    throw new Error("Execution quote unavailable");
  }
  return plan.quote;
}

export async function scanStation(
  params: {
    station_id?: number;
    region_id?: number;
    system_name?: string;
    radius?: number;
    min_margin: number;
    sales_tax_percent: number;
    broker_fee: number;
    cts_profile?: "balanced" | "aggressive" | "defensive";
    split_trade_fees?: boolean;
    buy_broker_fee_percent?: number;
    sell_broker_fee_percent?: number;
    buy_sales_tax_percent?: number;
    sell_sales_tax_percent?: number;
    min_daily_volume?: number;
    // EVE Guru Profit Filters
    min_item_profit?: number;
    min_daily_profit?: number;
    min_expected_pnl?: number;
    min_demand_per_day?: number;
    min_s2b_per_day?: number;
    min_bfs_per_day?: number;
    // Risk Profile
    avg_price_period?: number;
    min_period_roi?: number;
    bvs_ratio_min?: number;
    bvs_ratio_max?: number;
    max_pvi?: number;
    max_sds?: number;
    limit_buy_to_price_low?: boolean;
    flag_extreme_prices?: boolean;
    // Player structures
    include_structures?: boolean;
    structure_ids?: number[];
    ignored_system_ids?: number[];
    // Filter out SKINs / Apparel before scoring
    exclude_cosmetics?: boolean;
    // Drop types whose SDE CategoryID is in this list (user-defined blacklist)
    ignored_category_ids?: number[];
  },
  onProgress: (msg: string) => void,
  signal?: AbortSignal,
  onMeta?: (meta: StationCacheMeta | undefined) => void
): Promise<StationTrade[]> {
  return streamNdjson<StationTrade>(
    `${BASE}/api/scan/station`,
    params,
    onProgress,
    signal,
    "Station scan failed",
    (msg) => onMeta?.(msg.cache_meta),
  );
}

export interface StationTradeStatesResponse {
  tab: string;
  pruned?: number;
  states: StationTradeState[];
}

export async function getStationTradeStates(params?: {
  tab?: string;
  currentRevision?: number;
}): Promise<StationTradeStatesResponse> {
  const qp = new URLSearchParams();
  if (params?.tab) qp.set("tab", params.tab);
  if (params?.currentRevision != null) {
    qp.set("current_revision", String(params.currentRevision));
  }
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/auth/station/trade-states${qs ? `?${qs}` : ""}`);
  const data = await handleResponse<StationTradeStatesResponse>(res);
  return {
    ...data,
    states: Array.isArray(data.states) ? data.states : [],
  };
}

export async function setStationTradeState(params: {
  tab?: string;
  type_id: number;
  station_id: number;
  region_id?: number;
  mode: StationTradeStateMode;
  until_revision?: number;
}): Promise<{ ok: boolean }> {
  const res = await apiFetch(`${BASE}/api/auth/station/trade-states/set`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
  });
  return handleResponse<{ ok: boolean }>(res);
}

export async function deleteStationTradeStates(params: {
  tab?: string;
  keys: Array<{
    type_id: number;
    station_id: number;
    region_id?: number;
  }>;
}): Promise<{ ok: boolean; deleted: number }> {
  const res = await apiFetch(`${BASE}/api/auth/station/trade-states/delete`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
  });
  return handleResponse<{ ok: boolean; deleted: number }>(res);
}

export async function clearStationTradeStates(params?: {
  tab?: string;
  mode?: StationTradeStateMode;
}): Promise<{ ok: boolean; deleted: number }> {
  const res = await apiFetch(`${BASE}/api/auth/station/trade-states/clear`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params ?? {}),
  });
  return handleResponse<{ ok: boolean; deleted: number }>(res);
}

export async function rebootStationCache(): Promise<{
  ok: boolean;
  cleared: number;
  rebooted_at?: string;
}> {
  const res = await apiFetch(`${BASE}/api/auth/station/cache/reboot`, {
    method: "POST",
  });
  return handleResponse<{ ok: boolean; cleared: number; rebooted_at?: string }>(res);
}

// --- Industry Ledger (auth) ---

export interface IndustryProjectsResponse {
  projects: IndustryProject[];
  count: number;
}

export async function getAuthIndustryProjects(params?: {
  status?: string;
  limit?: number;
}): Promise<IndustryProjectsResponse> {
  const qp = new URLSearchParams();
  if (params?.status) qp.set("status", params.status);
  if (params?.limit != null && params.limit > 0) qp.set("limit", String(params.limit));
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/auth/industry/projects${qs ? `?${qs}` : ""}`);
  const data = await handleResponse<IndustryProjectsResponse>(res);
  return {
    projects: Array.isArray(data.projects) ? data.projects : [],
    count: Number.isFinite(data.count) ? data.count : 0,
  };
}

// ---- Discover scanner favorites -------------------------------------------
// Persisted server-side rather than in localStorage so a proven earner
// survives a cache clear and follows the user between the desktop app and
// the web build. Every call returns the full list, so the caller can just
// replace its state instead of reconciling.

export async function getAuthIndustryFavorites(): Promise<IndustryBlueprintFavorite[]> {
  const res = await apiFetch(`${BASE}/api/auth/industry/favorites`);
  const data = await handleResponse<IndustryBlueprintFavorite[]>(res);
  return Array.isArray(data) ? data : [];
}

export async function addAuthIndustryFavorite(
  fav: Omit<IndustryBlueprintFavorite, "added_at">,
): Promise<IndustryBlueprintFavorite[]> {
  const res = await apiFetch(`${BASE}/api/auth/industry/favorites`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(fav),
  });
  const data = await handleResponse<IndustryBlueprintFavorite[]>(res);
  return Array.isArray(data) ? data : [];
}

export async function deleteAuthIndustryFavorite(key: {
  blueprint_type_id: number;
  product_type_id: number;
  scan_mode: string;
}): Promise<IndustryBlueprintFavorite[]> {
  const qp = new URLSearchParams({
    blueprint_type_id: String(key.blueprint_type_id),
    product_type_id: String(key.product_type_id),
    scan_mode: key.scan_mode,
  });
  const res = await apiFetch(`${BASE}/api/auth/industry/favorites?${qp.toString()}`, {
    method: "DELETE",
  });
  const data = await handleResponse<IndustryBlueprintFavorite[]>(res);
  return Array.isArray(data) ? data : [];
}

export interface IndustryProjectCreatePayload {
  name: string;
  status?: string;
  strategy?: "conservative" | "balanced" | "aggressive";
  notes?: string;
  params?: unknown;
}

export interface IndustryProjectCreateResponse {
  ok: boolean;
  project: IndustryProject;
}

export async function createAuthIndustryProject(
  payload: IndustryProjectCreatePayload
): Promise<IndustryProjectCreateResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<IndustryProjectCreateResponse>(res);
}

export async function deleteAuthIndustryProject(projectID: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects/${projectID}`, {
    method: "DELETE",
  });
  await handleResponse<{ ok: boolean; deleted: boolean }>(res);
}

export async function updateAuthIndustryProjectStatus(
  projectID: number,
  status: IndustryProjectStatus,
): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects/${projectID}/status`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ status }),
  });
  await handleResponse<{ ok: boolean }>(res);
}

export async function getAuthIndustryProjectSnapshot(
  projectID: number
): Promise<IndustryProjectSnapshot> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects/${projectID}/snapshot`);
  const data = await handleResponse<IndustryProjectSnapshot>(res);
  return {
    ...data,
    tasks: Array.isArray(data.tasks) ? data.tasks : [],
    jobs: Array.isArray(data.jobs) ? data.jobs : [],
    materials: Array.isArray(data.materials) ? data.materials : [],
    blueprints: Array.isArray(data.blueprints) ? data.blueprints : [],
    material_diff: Array.isArray(data.material_diff) ? data.material_diff : [],
  };
}

export interface IndustryProjectPlanResponse {
  ok: boolean;
  summary: IndustryPlanSummary;
}

export async function planAuthIndustryProject(
  projectID: number,
  patch: IndustryPlanPatch
): Promise<IndustryProjectPlanResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects/${projectID}/plan`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  return handleResponse<IndustryProjectPlanResponse>(res);
}

/**
 * Re-cut a committed project's outstanding jobs under new scheduler settings.
 *
 * Unlike planAuthIndustryProject (Replace-mode: wipes and reinserts the whole
 * project), this only touches planned/queued job rows. Jobs already active,
 * paused, completed, failed or cancelled keep their ids and their history,
 * and their runs are deducted from what gets re-planned.
 */
export async function resplitAuthIndustryProjectJobs(
  projectID: number,
  scheduler: IndustryPlanSchedulerInput
): Promise<{ ok: boolean; summary: IndustryJobResplitSummary }> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects/${projectID}/jobs/resplit`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(scheduler),
  });
  return handleResponse<{ ok: boolean; summary: IndustryJobResplitSummary }>(res);
}

export async function previewAuthIndustryProjectPlan(
  projectID: number,
  patch: IndustryPlanPatch
): Promise<IndustryPlanPreview> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects/${projectID}/plan/preview`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  const data = await handleResponse<IndustryPlanPreview>(res);
  return {
    ...data,
    tasks: Array.isArray(data.tasks) ? data.tasks : [],
    jobs: Array.isArray(data.jobs) ? data.jobs : [],
    warnings: Array.isArray(data.warnings) ? data.warnings : [],
  };
}

export interface IndustryProjectMaterialRebalancePayload {
  scope?: "single" | "all";
  character_id?: number;
  lookback_days?: number;
  strategy?: "preserve" | "buy" | "build";
  warehouse_scope?: "global" | "location_first" | "strict_location";
  location_ids?: number[];
}

export interface IndustryProjectMaterialRebalanceResponse {
  ok: boolean;
  materials: IndustryMaterialPlanRecord[];
  summary: {
    project_id: number;
    updated: number;
    scope: "single" | "all";
    lookback_days: number;
    strategy: "preserve" | "buy" | "build";
    warehouse_scope: "global" | "location_first" | "strict_location";
    transactions: number;
    positions_total: number;
    positions_used: number;
    stock_types: number;
    stock_units: number;
    allocated_available: number;
    remaining_missing_qty: number;
    location_filter_count: number;
  };
}

export async function rebalanceAuthIndustryProjectMaterials(
  projectID: number,
  payload: IndustryProjectMaterialRebalancePayload
): Promise<IndustryProjectMaterialRebalanceResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects/${projectID}/materials/rebalance`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload ?? {}),
  });
  const data = await handleResponse<IndustryProjectMaterialRebalanceResponse>(res);
  return {
    ...data,
    materials: Array.isArray(data.materials) ? data.materials : [],
  };
}

export interface IndustryProjectRecalcRemainingPayload {
  /** Include corp-hangar assets in availability (adds one corp-scoped
   *  GetCorporationAssets fetch per unique corp represented by an
   *  authenticated character with the right role). Frontend usually
   *  passes true; backend defaults to false when omitted. */
  include_corp_assets?: boolean;
  /** By default `active` and `paused` jobs are excluded — for `active`
   *  materials are already committed inside EVE, and `paused` is rare
   *  enough that it's easier to opt in explicitly. When true, both
   *  statuses contribute their materials to the recalc totals. */
  include_active_jobs?: boolean;
}

export interface IndustryProjectRecalcRemainingResponse {
  ok: boolean;
  materials: IndustryMaterialDiff[];
  summary: {
    unfinished_jobs: number;
    skipped_jobs: number;
    included_statuses: string[];
    assets_scanned: number;
    corp_assets_scanned: number;
  };
  warnings?: string[];
}

export async function recalcRemainingAuthIndustryProjectMaterials(
  projectID: number,
  payload?: IndustryProjectRecalcRemainingPayload,
): Promise<IndustryProjectRecalcRemainingResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects/${projectID}/materials/recalc-remaining`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload ?? {}),
  });
  const data = await handleResponse<IndustryProjectRecalcRemainingResponse>(res);
  return {
    ...data,
    materials: Array.isArray(data.materials) ? data.materials : [],
    warnings: Array.isArray(data.warnings) ? data.warnings : undefined,
  };
}

export interface IndustryProjectBlueprintSyncPayload {
  scope?: "single" | "all";
  character_id?: number;
  location_ids?: number[];
  default_bpc_runs?: number;
}

export interface IndustryProjectBlueprintSyncResponse {
  ok: boolean;
  summary: {
    project_id: number;
    scope: "single" | "all";
    characters: number;
    characters_used: number;
    blueprints_endpoint_characters?: number;
    assets_fallback_characters?: number;
    blueprint_rows_scanned?: number;
    assets_scanned: number;
    blueprints_detected: number;
    blueprints_upserted: number;
    default_bpc_runs: number;
    location_filter_count: number;
    warnings: string[];
  };
}

export async function syncAuthIndustryProjectBlueprintPool(
  projectID: number,
  payload: IndustryProjectBlueprintSyncPayload
): Promise<IndustryProjectBlueprintSyncResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects/${projectID}/blueprints/sync`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload ?? {}),
  });
  return handleResponse<IndustryProjectBlueprintSyncResponse>(res);
}

export interface AuthIndustryCoveragePayload {
  scope?: "single" | "all";
  character_id?: number;
  location_ids?: number[];
  default_bpc_runs?: number;
  materials?: IndustryCoverageMaterialNeed[];
  blueprints?: IndustryCoverageBlueprintNeed[];
  /** When true, the backend also pulls corporation blueprints for any corp
   *  whose logged-in member has the Director role, merging them into the
   *  blueprint stock. Requires esi-corporations.read_blueprints.v1. */
  include_corp_blueprints?: boolean;
  /** When true, the backend also pulls corporation assets for any corp
   *  whose logged-in member has an asset-reading role (Director /
   *  Accountant / Junior_Accountant / Trader / Auditor), aggregating them
   *  into the material availability numbers. Requires
   *  esi-assets.read_corporation_assets.v1. */
  include_corp_assets?: boolean;
}

export interface AuthIndustryCoverageResponse {
  ok: boolean;
  coverage: IndustryCoverageResult;
  summary: {
    scope: "single" | "all";
    characters: number;
    characters_used: number;
    assets_scanned: number;
    blueprint_rows_scanned: number;
    blueprints_endpoint_characters: number;
    assets_fallback_characters: number;
    default_bpc_runs: number;
    location_filter_count: number;
    warnings: string[];
  };
}

export async function getAuthIndustryCoverage(
  payload: AuthIndustryCoveragePayload
): Promise<AuthIndustryCoverageResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/coverage`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload ?? {}),
  });
  const data = await handleResponse<AuthIndustryCoverageResponse>(res);
  return {
    ...data,
    coverage: {
      ...data.coverage,
      materials: Array.isArray(data.coverage?.materials) ? data.coverage.materials : [],
      blueprints: Array.isArray(data.coverage?.blueprints) ? data.coverage.blueprints : [],
      actions: Array.isArray(data.coverage?.actions) ? data.coverage.actions : [],
      warnings: Array.isArray(data.coverage?.warnings) ? data.coverage.warnings : [],
    },
    summary: {
      ...data.summary,
      warnings: Array.isArray(data.summary?.warnings) ? data.summary.warnings : [],
    },
  };
}

export interface IndustryJobStatusUpdatePayload {
  job_id: number;
  status: IndustryJobStatus;
  started_at?: string;
  finished_at?: string;
  notes?: string;
}

export interface IndustryJobStatusUpdateResponse {
  ok: boolean;
  job: IndustryJob;
}

export async function updateAuthIndustryJobStatus(
  payload: IndustryJobStatusUpdatePayload
): Promise<IndustryJobStatusUpdateResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/jobs/status`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<IndustryJobStatusUpdateResponse>(res);
}

export interface IndustryTaskStatusUpdatePayload {
  task_id: number;
  status: IndustryTaskStatus;
  priority?: number;
}

export interface IndustryTaskStatusUpdateResponse {
  ok: boolean;
  task: IndustryTaskRecord;
}

export async function updateAuthIndustryTaskStatus(
  payload: IndustryTaskStatusUpdatePayload
): Promise<IndustryTaskStatusUpdateResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/tasks/status`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<IndustryTaskStatusUpdateResponse>(res);
}

export interface IndustryTaskBulkStatusUpdatePayload {
  task_ids: number[];
  status: IndustryTaskStatus;
  priority?: number;
}

export interface IndustryTaskBulkStatusUpdateResponse {
  ok: boolean;
  updated: number;
  tasks: IndustryTaskRecord[];
}

export async function updateAuthIndustryTaskStatusBulk(
  payload: IndustryTaskBulkStatusUpdatePayload
): Promise<IndustryTaskBulkStatusUpdateResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/tasks/status/bulk`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  const data = await handleResponse<IndustryTaskBulkStatusUpdateResponse>(res);
  return {
    ...data,
    tasks: Array.isArray(data.tasks) ? data.tasks : [],
    updated: Number.isFinite(data.updated) ? data.updated : 0,
  };
}

export interface IndustryTaskPriorityUpdatePayload {
  task_id: number;
  priority: number;
}

export interface IndustryTaskPriorityUpdateResponse {
  ok: boolean;
  task: IndustryTaskRecord;
}

export async function updateAuthIndustryTaskPriority(
  payload: IndustryTaskPriorityUpdatePayload
): Promise<IndustryTaskPriorityUpdateResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/tasks/priority`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<IndustryTaskPriorityUpdateResponse>(res);
}

export interface IndustryTaskBulkPriorityUpdatePayload {
  task_ids: number[];
  priority: number;
}

export interface IndustryTaskBulkPriorityUpdateResponse {
  ok: boolean;
  updated: number;
  tasks: IndustryTaskRecord[];
}

export async function updateAuthIndustryTaskPriorityBulk(
  payload: IndustryTaskBulkPriorityUpdatePayload
): Promise<IndustryTaskBulkPriorityUpdateResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/tasks/priority/bulk`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  const data = await handleResponse<IndustryTaskBulkPriorityUpdateResponse>(res);
  return {
    ...data,
    tasks: Array.isArray(data.tasks) ? data.tasks : [],
    updated: Number.isFinite(data.updated) ? data.updated : 0,
  };
}

export interface IndustryJobBulkStatusUpdatePayload {
  job_ids: number[];
  status: IndustryJobStatus;
  started_at?: string;
  finished_at?: string;
  notes?: string;
}

export interface IndustryJobBulkStatusUpdateResponse {
  ok: boolean;
  updated: number;
  jobs: IndustryJob[];
}

export async function updateAuthIndustryJobStatusBulk(
  payload: IndustryJobBulkStatusUpdatePayload
): Promise<IndustryJobBulkStatusUpdateResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/jobs/status/bulk`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  const data = await handleResponse<IndustryJobBulkStatusUpdateResponse>(res);
  return {
    ...data,
    jobs: Array.isArray(data.jobs) ? data.jobs : [],
    updated: Number.isFinite(data.updated) ? data.updated : 0,
  };
}

export async function getAuthIndustryLedger(params?: {
  project_id?: number;
  status?: IndustryJobStatus;
  limit?: number;
}): Promise<IndustryLedger> {
  const qp = new URLSearchParams();
  if (params?.project_id != null && params.project_id > 0) qp.set("project_id", String(params.project_id));
  if (params?.status) qp.set("status", params.status);
  if (params?.limit != null && params.limit > 0) qp.set("limit", String(params.limit));
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/auth/industry/ledger${qs ? `?${qs}` : ""}`);
  const data = await handleResponse<IndustryLedger>(res);
  return {
    ...data,
    entries: Array.isArray(data.entries) ? data.entries : [],
  };
}

export interface OwnedBlueprintEntry {
  product_type_id: number;
  product_name?: string;
  me: number;
  te: number;
  /** True if the user owns at least one BPO for this product. Sticky across
   *  BPO + BPC merges. When paired with available_runs === 0 this drives
   *  the analyzer's copy-step emitter — invention needs a physical BPC, so
   *  a BPO-only pool means "print copies first, then invent". */
  is_bpo: boolean;
  /** Total BPC runs available across every copy of this product's
   *  blueprint. BPOs contribute 0 (unlimited but not directly consumable
   *  by invention). Zero + is_bpo=true → copy step; zero + is_bpo=false →
   *  no BP at all (currently no analyzer path handles this — user would
   *  need to acquire a BPC via market). */
  available_runs: number;
}

export interface OwnedBlueprintIndexResponse {
  blueprints: OwnedBlueprintEntry[];
  characters_used: number;
  blueprints_scanned: number;
  warnings: string[];
}

/**
 * Fetches the user's owned blueprints collapsed to a product-typeID →
 * best-(ME,TE) list. The Analysis tab threads these into every
 * analyzeIndustry call so the analyzer's sub-tree recursion uses each
 * sub-material's OWN blueprint ME/TE instead of cascading the top-level's.
 * Without this the tab silently disagrees with the Profitable Blueprints
 * scanner (which already uses the same server-side index via
 * buildOwnedBlueprintIndex) on any build whose sub-components the user
 * owns better-researched BPOs for.
 *
 * Cheap to call — one ESI blueprints fetch per authenticated character,
 * then in-memory grouping. Suitable for one-shot-per-session fetch and
 * cache; do NOT call per-analysis.
 */
export async function getAuthIndustryOwnedBlueprints(): Promise<OwnedBlueprintIndexResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/owned-blueprints`);
  const data = await handleResponse<OwnedBlueprintIndexResponse>(res);
  return {
    blueprints: Array.isArray(data.blueprints) ? data.blueprints : [],
    characters_used: data.characters_used ?? 0,
    blueprints_scanned: data.blueprints_scanned ?? 0,
    warnings: Array.isArray(data.warnings) ? data.warnings : [],
  };
}

export async function stationAIChat(
  payload: StationAIChatRequest,
): Promise<StationAIChatResponse> {
  const res = await apiFetch(`${BASE}/api/auth/station/ai/chat`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<StationAIChatResponse>(res);
}

export async function listStationAIModels(
  payload: StationAIModelsRequest,
): Promise<StationAIModelsResponse> {
  const res = await apiFetch(`${BASE}/api/auth/station/ai/models`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  const data = await handleResponse<StationAIModelsResponse>(res);
  return {
    provider: data.provider ?? payload.provider,
    base_url: data.base_url ?? "",
    models: Array.isArray(data.models) ? data.models : [],
  };
}

export async function stationAIChatStream(
  payload: StationAIChatRequest,
  handlers: {
    onProgress?: (msg: Extract<StationAIStreamMessage, { type: "progress" }>) => void;
    onDelta?: (msg: Extract<StationAIStreamMessage, { type: "delta" }>) => void;
    onUsage?: (msg: Extract<StationAIStreamMessage, { type: "usage" }>) => void;
    onResult?: (msg: Extract<StationAIStreamMessage, { type: "result" }>) => void;
  },
  signal?: AbortSignal,
): Promise<StationAIChatResponse> {
  const res = await apiFetch(`${BASE}/api/auth/station/ai/chat/stream`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
    signal,
  });

  if (!res.ok) {
    let errMsg = "Station AI stream failed";
    try {
      const err = await res.json();
      errMsg = err.error || err.message || errMsg;
    } catch {
      // ignore non-json error body
    }
    throw new Error(errMsg);
  }
  if (!res.body) {
    throw new Error("Response body is null");
  }

  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let finalResult: StationAIChatResponse | null = null;

  const handleLine = (line: string) => {
    if (!line.trim()) return;
    const msg = JSON.parse(line) as StationAIStreamMessage;
    if (msg.type === "progress") {
      handlers.onProgress?.(msg);
      return;
    }
    if (msg.type === "delta") {
      handlers.onDelta?.(msg);
      return;
    }
    if (msg.type === "usage") {
      handlers.onUsage?.(msg);
      return;
    }
    if (msg.type === "result") {
      handlers.onResult?.(msg);
      finalResult = {
        answer: msg.answer,
        provider: msg.provider,
        model: msg.model,
        assistant: msg.assistant,
        intent: msg.intent,
        pipeline: msg.pipeline,
        warnings: msg.warnings,
        provider_id: msg.provider_id,
        provider_usage: msg.provider_usage,
        usage: msg.usage,
      };
      return;
    }
    if (msg.type === "error") {
      throw new Error(msg.message || "Station AI stream failed");
    }
  };

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });

    const lines = buffer.split("\n");
    buffer = lines.pop() ?? "";
    for (const line of lines) {
      handleLine(line);
    }
  }

  buffer += decoder.decode();
  if (buffer.trim()) {
    handleLine(buffer);
  }
  if (!finalResult) {
    throw new Error("AI stream finished without final result");
  }
  return finalResult;
}

// --- Scan History ---

export async function getScanHistory(limit: number = 50): Promise<ScanRecord[]> {
  const res = await apiFetch(`${BASE}/api/scan/history?limit=${limit}`);
  return handleResponse<ScanRecord[]>(res);
}

export async function getScanHistoryById(id: number): Promise<ScanRecord> {
  const res = await apiFetch(`${BASE}/api/scan/history/${id}`);
  return handleResponse<ScanRecord>(res);
}

export async function getScanHistoryResults(id: number): Promise<{ scan: ScanRecord; results: unknown[] }> {
  const res = await apiFetch(`${BASE}/api/scan/history/${id}/results`);
  return handleResponse<{ scan: ScanRecord; results: unknown[] }>(res);
}

export async function deleteScanHistory(id: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/scan/history/${id}`, { method: "DELETE" });
  if (!res.ok) {
    throw new Error("Delete failed");
  }
}

export async function clearScanHistory(olderThanDays: number = 7): Promise<{ deleted: number }> {
  const res = await apiFetch(`${BASE}/api/scan/history/clear`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ older_than_days: olderThanDays }),
  });
  return handleResponse<{ deleted: number }>(res);
}

// --- Auth ---

export function getLoginUrl(): string {
  return `${BASE}/api/auth/login`;
}

export async function getDesktopLoginUrl(): Promise<string> {
  const res = await apiFetch(`${BASE}/api/auth/login?desktop=1&mode=json`);
  const data = await handleResponse<{ url?: string }>(res);
  const url = typeof data.url === "string" ? data.url.trim() : "";
  if (!url) {
    throw new Error("Desktop login URL is empty");
  }
  return url;
}

// Fetches the EVE SSO login URL through apiFetch so the server can bind the
// OAuth state to the signed local user cookie before navigation begins.
export async function getWebLoginUrl(): Promise<string> {
  const res = await apiFetch(`${BASE}/api/auth/login?mode=json`);
  const data = await handleResponse<{ url?: string }>(res);
  const url = typeof data.url === "string" ? data.url.trim() : "";
  if (!url) {
    throw new Error("Web login URL is empty");
  }
  return url;
}

export type CharacterScope = number | "all";

function appendCharacterScope(params: URLSearchParams, characterId?: CharacterScope): void {
  if (characterId == null) return;
  if (characterId === "all") {
    params.set("scope", "all");
    return;
  }
  params.set("character_id", String(characterId));
}

/**
 * Who a view is showing data for. Deliberately *not* folded into
 * CharacterScope: that type is consumed by eleven tools and a long tail of
 * endpoints (PI planets, risk, optimizer, order desk, ledger…) for which a
 * corporation means nothing. Only surfaces that can genuinely express corp
 * ownership — the Transactions tab, for now — read an OwnerScope; everything
 * else keeps taking the CharacterScope this collapses to.
 */
export type OwnerScope =
  | { kind: "character"; characterId: number }
  | { kind: "all-characters" }
  | { kind: "corporation"; corporationId: number }
  | { kind: "all-corporations" }
  | { kind: "everything" };

/**
 * The CharacterScope an OwnerScope degrades to for consumers that cannot
 * express a corporation. Every corp-bearing form becomes "all", because the
 * honest superset of "some corp wallet" in character terms is "all
 * characters" — a single character would be strictly wrong.
 */
export function characterScopeFromOwner(owner: OwnerScope): CharacterScope {
  return owner.kind === "character" ? owner.characterId : "all";
}

/** Wire form of an OwnerScope, matching parseOwnerScope on the server. */
export function ownerScopeParam(owner: OwnerScope): string {
  switch (owner.kind) {
    case "character":
      return `char:${owner.characterId}`;
    case "all-characters":
      return "characters";
    case "corporation":
      return `corp:${owner.corporationId}`;
    case "all-corporations":
      return "corps";
    case "everything":
      return "all";
  }
}

/**
 * Stable identity for an OwnerScope, used for storage and for comparing the
 * active selection. It differs from the wire form in one place: "everything"
 * is spelled out rather than sent as "all", because a stored bare "all" is a
 * legacy value that meant all *characters* and must keep meaning that.
 */
export function ownerScopeKey(owner: OwnerScope): string {
  return owner.kind === "everything" ? "everything" : ownerScopeParam(owner);
}

export interface OwnerCorporation {
  corporation_id: number;
  corporation_name: string;
  /** Wallet divisions with archived rows. Selecting a corporation takes all
   *  of them — a division partitions a wallet, it is not a separate owner. */
  divisions: number[];
}

export interface OwnersResponse {
  characters: { id: number; name: string }[];
  corporations: OwnerCorporation[];
}

/**
 * The owners the picker may offer. Corporations come from what has actually
 * been archived, which is by construction the set whose wallets some
 * character of yours has the roles to read — so no roles fan-out is needed.
 */
export async function getAuthOwners(): Promise<OwnersResponse> {
  const res = await apiFetch(`${BASE}/api/auth/owners`);
  return handleResponse<OwnersResponse>(res);
}

export async function getAuthStatus(): Promise<AuthStatus> {
  const res = await apiFetch(`${BASE}/api/auth/status`);
  return handleResponse<AuthStatus>(res);
}

export async function getSecurityVaultStatus(): Promise<SecurityVaultStatus> {
  const res = await apiFetch(`${BASE}/api/security/vault/status`);
  return handleResponse<SecurityVaultStatus>(res);
}

export async function getHostedAccess(characterId?: CharacterScope): Promise<HostedAccessStatus> {
  const params = new URLSearchParams();
  appendCharacterScope(params, characterId);
  const query = params.toString();
  const res = await apiFetch(`${BASE}/api/hosted/access${query ? `?${query}` : ""}`);
  return handleResponse<HostedAccessStatus>(res);
}

export async function requestHostedPayment(planId: string, characterId?: CharacterScope): Promise<{ ok: boolean; payment?: HostedAccessStatus["payment"] }> {
  const body: Record<string, string> = { plan_id: planId };
  if (typeof characterId === "number") {
    body.character_id = String(characterId);
  }
  const res = await apiFetch(`${BASE}/api/hosted/payments/request`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return handleResponse<{ ok: boolean; payment?: HostedAccessStatus["payment"] }>(res);
}

export async function cancelHostedPayment(characterId?: CharacterScope): Promise<{ ok: boolean; cancelled?: number }> {
  const body: Record<string, string> = {};
  if (typeof characterId === "number") {
    body.character_id = String(characterId);
  }
  const res = await apiFetch(`${BASE}/api/hosted/payments/cancel`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return handleResponse<{ ok: boolean; cancelled?: number }>(res);
}

export async function markHostedPaymentSent(code: string, characterId?: CharacterScope): Promise<{ ok: boolean; payment?: HostedAccessStatus["payment"] }> {
  const body: Record<string, string> = { code };
  if (typeof characterId === "number") {
    body.character_id = String(characterId);
  }
  const res = await apiFetch(`${BASE}/api/hosted/payments/mark-sent`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return handleResponse<{ ok: boolean; payment?: HostedAccessStatus["payment"] }>(res);
}

export async function setupSecurityVault(mode: "standard" | "private", passphrase?: string): Promise<SecurityVaultStatus> {
  const res = await apiFetch(`${BASE}/api/security/vault/setup`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ mode, passphrase }),
  });
  return handleResponse<SecurityVaultStatus>(res);
}

export interface ClientTelemetryPayload {
  event_type:
    | "active_session"
    | "feature_opened"
    | "scan_started"
    | "scan_finished"
    | "auth_clicked"
    | "vault_setup_clicked"
    | "billing_panel_opened"
    | "plan_selected"
    | "payment_marked_sent"
    | "payment_request_cancelled"
    | "payment_instructions_copied"
    | "upgrade_prompt_shown"
    | "feature_denied"
    | "quota_warning_shown";
  session_id: string;
  module?: string;
  character_id?: number;
  properties?: Record<string, unknown>;
}

export async function postClientTelemetry(payload: ClientTelemetryPayload): Promise<void> {
  try {
    await apiFetch(`${BASE}/api/telemetry/client`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
  } catch {
    // Telemetry is best-effort and must never affect app workflows.
  }
}

export async function unlockSecurityVault(passphrase: string): Promise<SecurityVaultStatus> {
  const res = await apiFetch(`${BASE}/api/security/vault/unlock`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ passphrase }),
  });
  return handleResponse<SecurityVaultStatus>(res);
}

export async function lockSecurityVault(): Promise<SecurityVaultStatus> {
  const res = await apiFetch(`${BASE}/api/security/vault/lock`, { method: "POST" });
  return handleResponse<SecurityVaultStatus>(res);
}

export async function resetSecurityVault(wipePrivateData: boolean): Promise<SecurityVaultStatus> {
  const res = await apiFetch(`${BASE}/api/security/vault/reset`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ confirm: "RESET", wipe_private_data: wipePrivateData }),
  });
  return handleResponse<SecurityVaultStatus>(res);
}

export async function logout(): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/logout`, { method: "POST" });
  if (!res.ok) {
    throw new Error("Logout failed");
  }
}

export async function selectAuthCharacter(characterId: number): Promise<AuthStatus> {
  const res = await apiFetch(`${BASE}/api/auth/character/select`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ character_id: characterId }),
  });
  return handleResponse<AuthStatus>(res);
}

export async function deleteAuthCharacter(characterId: number): Promise<AuthStatus> {
  const res = await apiFetch(`${BASE}/api/auth/characters/${characterId}`, { method: "DELETE" });
  return handleResponse<AuthStatus>(res);
}

/**
 * `owner` is additive: when present the server reads it and ignores the
 * character params, so both are sent and older callers keep working.
 */
export async function getCharacterInfo(characterId?: CharacterScope, owner?: OwnerScope): Promise<CharacterInfo> {
  const params = new URLSearchParams();
  appendCharacterScope(params, characterId);
  if (owner) params.set("owner", ownerScopeParam(owner));
  const query = params.toString();
  const res = await apiFetch(`${BASE}/api/auth/character${query ? `?${query}` : ""}`);
  return handleResponse<CharacterInfo>(res);
}

export interface CharacterLocation {
  solar_system_id: number;
  solar_system_name: string;
  station_id?: number;
  station_name?: string;
}

export async function getCharacterLocation(characterId?: number): Promise<CharacterLocation> {
  const params = new URLSearchParams();
  appendCharacterScope(params, characterId);
  const query = params.toString();
  const res = await apiFetch(`${BASE}/api/auth/location${query ? `?${query}` : ""}`);
  return handleResponse<CharacterLocation>(res);
}

export async function getPIAlphaTimer(): Promise<PIAlphaTimer> {
  return handleResponse<PIAlphaTimer>(await apiFetch(`${BASE}/api/auth/pi/alpha-timer`));
}

/** Restart the alpha extractor timer now, or put back an earlier reset time ("" = never started). */
export async function setPIAlphaTimer(resetAt?: string): Promise<PIAlphaTimer> {
  const url = `${BASE}/api/auth/pi/alpha-timer`;
  if (resetAt === "") return handleResponse<PIAlphaTimer>(await apiFetch(url, { method: "DELETE" }));
  const res = await apiFetch(url, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(resetAt ? { reset_at: resetAt } : {}),
  });
  return handleResponse<PIAlphaTimer>(res);
}

export async function getPIPlanets(characterId?: CharacterScope, signal?: AbortSignal): Promise<PIPlanetsResponse> {
  const params = new URLSearchParams();
  appendCharacterScope(params, characterId);
  const query = params.toString();
  const res = await apiFetch(`${BASE}/api/auth/pi/planets${query ? `?${query}` : ""}`, { signal });
  const data = await handleResponse<PIPlanetsResponse>(res);
  return {
    planets: Array.isArray(data.planets) ? data.planets : [],
    count: Number.isFinite(data.count) ? data.count : 0,
    warnings: Array.isArray(data.warnings) ? data.warnings : [],
  };
}

export async function getUndercuts(characterId?: CharacterScope): Promise<UndercutStatus[]> {
  const params = new URLSearchParams();
  appendCharacterScope(params, characterId);
  const query = params.toString();
  const res = await apiFetch(`${BASE}/api/auth/undercuts${query ? `?${query}` : ""}`);
  return handleResponse<UndercutStatus[]>(res);
}

/**
 * Closed orders for the scope. Dedicated endpoint — the same list used to
 * arrive as one field of the much heavier getCharacterInfo() payload.
 */
export async function getOrderHistory(characterId?: CharacterScope): Promise<HistoricalOrder[]> {
  const params = new URLSearchParams();
  appendCharacterScope(params, characterId);
  const query = params.toString();
  const res = await apiFetch(`${BASE}/api/auth/orders/history${query ? `?${query}` : ""}`);
  const data = await handleResponse<{ orders?: HistoricalOrder[] }>(res);
  return data.orders ?? [];
}

export interface OrderDeskParams {
  salesTax?: number;
  brokerFee?: number;
  targetEtaDays?: number;
  minMarginPct?: number;
  lowballPct?: number;
  repriceJumpPct?: number;
  characterId?: CharacterScope;
  /** Skip the shared cache and refill it. For an explicit user refresh. */
  force?: boolean;
}

// The order desk is the most expensive authenticated endpoint in the app: it
// pulls every character's orders, then fans out an ESI order book AND price
// history per (region, type) pair. Several seconds is normal.
//
// Two independent components want it — the Orders tab and the always-mounted
// OrdersPill in the top bar — and both used to refetch on every window focus.
// Alt-tabbing back from EVE therefore cost two full fetches, repeatedly,
// while the user was in the middle of repricing.
//
// This cache fixes that without either component knowing the other exists:
// identical requests inside the TTL share one response, and concurrent calls
// coalesce onto a single in-flight promise instead of racing. Components
// still apply their own refresh interval on top; this is the floor, not the
// policy.
const ORDER_DESK_CACHE_TTL_MS = 60_000;

interface OrderDeskCacheEntry {
  at: number;
  promise: Promise<OrderDeskResponse>;
}

const orderDeskCache = new Map<string, OrderDeskCacheEntry>();

/** Drop every cached order desk response. Call after anything that changes
 *  which characters are authorized, so a stale roster cannot linger. */
export function invalidateOrderDeskCache(): void {
  orderDeskCache.clear();
}

export async function getOrderDesk(params?: OrderDeskParams): Promise<OrderDeskResponse> {
  const qp = new URLSearchParams();
  if (params?.salesTax != null) qp.set("sales_tax", String(params.salesTax));
  if (params?.brokerFee != null) qp.set("broker_fee", String(params.brokerFee));
  if (params?.targetEtaDays != null) qp.set("target_eta_days", String(params.targetEtaDays));
  if (params?.minMarginPct != null) qp.set("min_margin_pct", String(params.minMarginPct));
  if (params?.lowballPct != null) qp.set("lowball_pct", String(params.lowballPct));
  if (params?.repriceJumpPct != null) {
    qp.set("reprice_jump_pct", String(params.repriceJumpPct));
  }
  appendCharacterScope(qp, params?.characterId);
  const qs = qp.toString();
  // apiFetch narrows an all-characters request to the active group after
  // this point, so the key has to carry the group too: without it, switching
  // groups inside the TTL served the previous group's orders.
  const cacheKey = withActiveGroup(`?${qs}`);

  const cached = orderDeskCache.get(cacheKey);
  if (!params?.force && cached && Date.now() - cached.at < ORDER_DESK_CACHE_TTL_MS) {
    return cached.promise;
  }

  const promise = (async () => {
    const res = await apiFetch(`${BASE}/api/auth/orders/desk${qs ? `?${qs}` : ""}`);
    return handleResponse<OrderDeskResponse>(res);
  })();

  // Cached before it settles so concurrent callers join this request rather
  // than starting their own. A rejection must not be served to the next
  // caller as though it were a result, so failures evict themselves.
  orderDeskCache.set(cacheKey, { at: Date.now(), promise });
  promise.catch(() => {
    if (orderDeskCache.get(cacheKey)?.promise === promise) orderDeskCache.delete(cacheKey);
  });

  return promise;
}

/** Prices cutting, holding and moving one underwater sell order.
 *
 *  Deliberately uncached and never called on the desk load: it costs up to
 *  four extra region fetches plus a full FIFO journal pass server-side, so
 *  it runs only when a row is actually expanded. The caller caches the
 *  result per order id for the life of the view. */
export async function getOrderDisposition(
  orderId: number,
  params?: OrderDeskParams,
): Promise<DispositionResponse> {
  const qp = new URLSearchParams();
  qp.set("order_id", String(orderId));
  if (params?.salesTax != null) qp.set("sales_tax", String(params.salesTax));
  if (params?.brokerFee != null) qp.set("broker_fee", String(params.brokerFee));
  if (params?.targetEtaDays != null) qp.set("target_eta_days", String(params.targetEtaDays));
  if (params?.minMarginPct != null) qp.set("min_margin_pct", String(params.minMarginPct));
  appendCharacterScope(qp, params?.characterId);

  const res = await apiFetch(`${BASE}/api/auth/orders/desk/disposition?${qp.toString()}`);
  return handleResponse<DispositionResponse>(res);
}

export interface StationCommandParams {
  station_id?: number;
  region_id?: number;
  system_name?: string;
  radius?: number;
  min_margin?: number;
  sales_tax_percent?: number;
  broker_fee?: number;
  cts_profile?: string;
  split_trade_fees?: boolean;
  buy_broker_fee_percent?: number;
  sell_broker_fee_percent?: number;
  buy_sales_tax_percent?: number;
  sell_sales_tax_percent?: number;
  min_daily_volume?: number;
  min_item_profit?: number;
  min_demand_per_day?: number;
  min_s2b_per_day?: number;
  min_bfs_per_day?: number;
  avg_price_period?: number;
  min_period_roi?: number;
  bvs_ratio_min?: number;
  bvs_ratio_max?: number;
  max_pvi?: number;
  max_sds?: number;
  limit_buy_to_price_low?: boolean;
  flag_extreme_prices?: boolean;
  include_structures?: boolean;
  structure_ids?: number[];
  target_eta_days?: number;
  lookback_days?: number;
  max_results?: number;
  characterId?: CharacterScope;
}

export async function getStationCommand(params: StationCommandParams, signal?: AbortSignal): Promise<StationCommandResponse> {
  const { characterId, ...body } = params;
  const qp = new URLSearchParams();
  appendCharacterScope(qp, characterId);
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/auth/station/command${qs ? `?${qs}` : ""}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
  });
  return handleResponse<StationCommandResponse>(res);
}

export interface PortfolioPnLParams {
  salesTax?: number;
  brokerFee?: number;
  ledgerLimit?: number;
  characterId?: CharacterScope;
}

export async function getPortfolioPnL(days: number = 30, params?: PortfolioPnLParams): Promise<PortfolioPnL> {
  const qp = new URLSearchParams();
  qp.set("days", String(days));
  if (params?.salesTax != null) qp.set("sales_tax", String(params.salesTax));
  if (params?.brokerFee != null) qp.set("broker_fee", String(params.brokerFee));
  if (params?.ledgerLimit != null) qp.set("ledger_limit", String(params.ledgerLimit));
  appendCharacterScope(qp, params?.characterId);
  const res = await apiFetch(`${BASE}/api/auth/portfolio?${qp.toString()}`);
  return handleResponse<PortfolioPnL>(res);
}

export async function getEveLedgerDashboard(days: number = 90, params?: PortfolioPnLParams): Promise<EveLedgerDashboard> {
  const qp = new URLSearchParams();
  qp.set("days", String(days));
  if (params?.salesTax != null) qp.set("sales_tax", String(params.salesTax));
  if (params?.brokerFee != null) qp.set("broker_fee", String(params.brokerFee));
  appendCharacterScope(qp, params?.characterId);
  const res = await apiFetch(`${BASE}/api/auth/ledger?${qp.toString()}`);
  return handleResponse<EveLedgerDashboard>(res);
}

// ---- Net worth ---------------------------------------------------------------

/** The stored figure answers at once; refresh fetches ESI and stores today's snapshot. */
export async function getNetWorth(opts: { refresh?: boolean; days?: number } = {}): Promise<NetWorthResponse> {
  const qp = new URLSearchParams();
  qp.set("days", String(opts.days ?? 90));
  if (opts.refresh) qp.set("refresh", "1");
  const res = await apiFetch(`${BASE}/api/auth/networth?${qp.toString()}`);
  return handleResponse<NetWorthResponse>(res);
}

export async function setNetWorthExcludedCorps(ids: number[]): Promise<{ excluded_corporation_ids: number[] }> {
  const res = await apiFetch(`${BASE}/api/auth/networth/settings`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ excluded_corporation_ids: ids }),
  });
  return handleResponse<{ excluded_corporation_ids: number[] }>(res);
}

// ---- Character groups ------------------------------------------------------

export async function getCharacterGroups(): Promise<CharacterGroup[]> {
  const res = await apiFetch(`${BASE}/api/auth/character-groups`);
  return (await handleResponse<{ groups: CharacterGroup[] }>(res)).groups ?? [];
}

export async function saveCharacterGroups(groups: CharacterGroup[]): Promise<CharacterGroup[]> {
  const res = await apiFetch(`${BASE}/api/auth/character-groups`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ groups }),
  });
  return (await handleResponse<{ groups: CharacterGroup[] }>(res)).groups ?? [];
}

// ---- ISK/h -----------------------------------------------------------------

export async function getIncomeRate(characterId?: CharacterScope, windowMinutes = 60): Promise<IncomeRateResponse> {
  const qp = new URLSearchParams();
  qp.set("window_minutes", String(windowMinutes));
  appendCharacterScope(qp, characterId);
  const res = await apiFetch(`${BASE}/api/auth/income?${qp.toString()}`);
  return handleResponse<IncomeRateResponse>(res);
}

export async function startIncomeSession(characterId?: CharacterScope): Promise<IncomeRateResponse> {
  const qp = new URLSearchParams();
  appendCharacterScope(qp, characterId);
  const res = await apiFetch(`${BASE}/api/auth/income/start?${qp.toString()}`, { method: "POST" });
  return handleResponse<IncomeRateResponse>(res);
}

/** endedAt times the session to that moment (the logout) instead of now. */
export async function stopIncomeSession(endedAt?: string): Promise<IncomeRateResponse> {
  const qp = new URLSearchParams();
  if (endedAt) qp.set("ended_at", endedAt);
  const res = await apiFetch(`${BASE}/api/auth/income/stop?${qp.toString()}`, { method: "POST" });
  return handleResponse<IncomeRateResponse>(res);
}

export async function getIncomeOnline(characterId?: CharacterScope): Promise<IncomeOnlineCharacter[]> {
  const qp = new URLSearchParams();
  appendCharacterScope(qp, characterId);
  const res = await apiFetch(`${BASE}/api/auth/income/online?${qp.toString()}`);
  return handleResponse<IncomeOnlineCharacter[]>(res);
}

export async function getIncomeHistory(): Promise<IncomeSession[]> {
  const res = await apiFetch(`${BASE}/api/auth/income/history`);
  return handleResponse<IncomeSession[]>(res);
}

export type OptimizerResult =
  | { ok: true; data: PortfolioOptimization }
  | { ok: false; diagnostic: OptimizerDiagnostic | null };

export async function getPortfolioOptimization(days: number = 90, characterId?: CharacterScope): Promise<OptimizerResult> {
  const qp = new URLSearchParams();
  qp.set("days", String(days));
  appendCharacterScope(qp, characterId);
  const res = await apiFetch(`${BASE}/api/auth/portfolio/optimize?${qp.toString()}`);
  if (res.ok) {
    const data: PortfolioOptimization = await res.json();
    return { ok: true, data };
  }
  // Try to extract diagnostic from the 400 response body.
  try {
    const body = await res.json();
    return { ok: false, diagnostic: body.diagnostic ?? null };
  } catch {
    return { ok: false, diagnostic: null };
  }
}

// --- Trade Journal ---

export type WalletScope =
  | { include_all: true }
  | {
      include_all?: false;
      include_characters?: number[];
      include_corp_divisions?: { corporation_id: number; division: number }[];
    };

export type JournalFIFOMode = "strict_date" | "trade_first" | "manufacture_first";

export type JournalLotSource = "trade" | "manufacture" | "orphan";

export interface JournalSyncWalletStat {
  wallet_kind: "character" | "corporation";
  character_id?: number;
  corporation_id?: number;
  division?: number;
  synced_at: string;
  live_txn_rows: number;
  live_journal_rows: number;
  live_industry_rows?: number;
  limit_hit: boolean;
  error?: string;
}

export interface JournalSyncResponse {
  wallets: JournalSyncWalletStat[];
  industry_jobs_auto_linked: number;
  industry_jobs_still_unlinked_ambiguous: number;
}

export interface JournalTotals {
  trading_pnl: number;
  manufacturing_pnl: number;
  combined_pnl: number;
  buy_isk: number;
  sell_isk: number;
  fees_isk: number;
  unattributed_isk: number;
  est_material_cost_isk: number;
  // Fees as the wallet journal recorded them, for the part of the period the
  // journal archive covers (ESI serves ~30 days, so a longer window is only
  // partly reconciled). Broker fee and provider tax are charged when an order
  // is placed, not when it fills, so they belong to the period and to no
  // single row. Absent when the journal had nothing to say about the window.
  actual_sales_tax_isk?: number;
  actual_broker_fee_isk?: number;
  actual_provider_tax_isk?: number;
}

export interface JournalDailyBreakdown {
  date: string;
  trading_pnl: number;
  manufacturing_pnl: number;
  combined_pnl: number;
  buy_isk: number;
  sell_isk: number;
  fees_isk: number;
  transactions: number;
}

export interface JournalStaleSync {
  wallet_key: string;
  last_sync_at: string;
  days_ago: number;
  /**
   * Which kind of data drove the warning. "never" means the wallet has no
   * sync timestamp at all, so days_ago is 0 and meaningless — the banner
   * has to say something different for it. "industry" means the wallet is
   * current and only build jobs are behind; for a corporation it is one entry
   * ("corp:123") covering every division.
   */
  kind?: "wallet" | "industry" | "never";
  /** What would fix the last failed attempt, when there was one. */
  reason?: "role" | "login" | "other";
  /** EVE's own error text for that attempt. */
  error?: string;
  /** It failed within the last few hours, so opening the tab won't retry it. */
  recently_failed?: boolean;
}

export interface JournalSummaryResponse {
  totals: JournalTotals;
  daily_pnl: JournalDailyBreakdown[];
  tracking_since: Record<string, string>;
  stale_syncs: JournalStaleSync[];
  fifo_mode: JournalFIFOMode;
  since: string;
  /** The rates these totals were computed with, and where they came from. */
  fees: JournalFeeProfile;
}

export interface JournalByTypeRow {
  type_id: number;
  type_name?: string;
  buys_qty: number;
  sells_qty: number;
  avg_buy_price: number;
  avg_sell_price: number;
  trading_profit: number;
  manufacturing_profit: number;
  combined_profit: number;
  held_qty_trade: number;
  held_qty_manufacture: number;
  unattributed_sells_qty: number;
}

export interface JournalLot {
  source: JournalLotSource;
  sell_date: string;
  sell_txn_id: number;
  sell_wallet_key: string;
  type_id: number;
  type_name?: string;
  matched_qty: number;
  sell_unit_price: number;
  sell_gross: number;
  sell_fees: number;
  net_profit: number;
  // sell_fees split into its parts. The engine has always sent these; the
  // transactions view shows broker fee and sales tax on separate columns, so
  // re-deriving the split from a rate here would drift from the rate the match
  // was actually charged.
  sell_broker_fee: number;
  sell_tax: number;
  // True when sell_tax is what CCP actually charged, recovered from the wallet
  // journal, rather than what this app's fee model implies. The table marks
  // the modelled ones — inside the archive window they are the exception.
  sell_tax_actual?: boolean;
  sell_location_id?: number;
  sell_location_name?: string;
  buy_location_id?: number;
  buy_location_name?: string;
  // Trade-side
  buy_date?: string;
  buy_txn_id?: number;
  buy_wallet_key?: string;
  // Purchase price on trade rows, build unit cost on manufacture rows — one
  // cost-basis expression covers both. Absent on orphan sells.
  buy_unit_price?: number;
  buy_fees?: number;
  // The buy price was typed in by the user because no purchase was on record.
  manual_cost?: boolean;
  // Manufacture-side
  manufacture_job_id?: number;
  manufacture_me?: number;
  manufacture_me_tag?: string;
  materials_estimated?: boolean;
}

export interface JournalManufacturingLotMaterial {
  type_id: number;
  type_name?: string;
  qty: number;
  unit_cost: number;
  total_cost: number;
  source: "fifo" | "avg";
}

export interface JournalManufacturingLot {
  job_id: number;
  character_id: number;
  product_type_id: number;
  product_name?: string;
  completed_date: string;
  produced_qty: number;
  install_cost: number;
  material_cost: number;
  unit_cost: number;
  me: number;
  me_tag: string;
  materials_estimated: boolean;
  materials?: JournalManufacturingLotMaterial[];
}

export interface JournalLinkCandidate {
  ledger_job_id: number;
  character_id: number;
  product_type_id: number;
  runs: number;
  started_at: string;
}

// serializeWalletScope turns the wire type into a "char:1,corp:2:3" query
// param — the backend accepts either the JSON body form (sync) or this
// compact form (GET query params).
export function serializeWalletScope(scope: WalletScope | null | undefined): string {
  if (!scope || scope.include_all) return "all";
  const parts: string[] = [];
  for (const id of scope.include_characters ?? []) parts.push(`char:${id}`);
  for (const d of scope.include_corp_divisions ?? [])
    parts.push(`corp:${d.corporation_id}:${d.division}`);
  return parts.join(",") || "all";
}

export async function syncTradeJournal(scope?: WalletScope | null): Promise<JournalSyncResponse> {
  const body = scope ? { wallets: scope } : {};
  const res = await apiFetch(`${BASE}/api/auth/journal/sync`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return handleResponse<JournalSyncResponse>(res);
}

export interface JournalReadParams {
  scope?: WalletScope | null;
  days?: number | "all";
  fifoMode?: JournalFIFOMode;
  /**
   * Fee override. Both rates or neither — the backend ignores a half-pair.
   *
   * It belongs on every journal read, not just analytics: the rates are
   * charged inside the FIFO match, so a summary fetched at one pair and a lot
   * drawer fetched at another would show two profits for the same trade.
   */
  salesTax?: number;
  brokerFee?: number;
}

function journalReadQuery(params?: JournalReadParams): URLSearchParams {
  const qp = new URLSearchParams();
  qp.set("scope", serializeWalletScope(params?.scope ?? null));
  qp.set("days", params?.days === "all" ? "all" : String(params?.days ?? 30));
  if (params?.fifoMode) qp.set("fifo_mode", params.fifoMode);
  if (params?.salesTax != null && params?.brokerFee != null) {
    qp.set("sales_tax", String(params.salesTax));
    qp.set("broker_fee", String(params.brokerFee));
  }
  return qp;
}

export async function getJournalSummary(params?: JournalReadParams): Promise<JournalSummaryResponse> {
  const res = await apiFetch(`${BASE}/api/auth/journal/summary?${journalReadQuery(params).toString()}`);
  return handleResponse<JournalSummaryResponse>(res);
}

export async function getJournalByType(params?: JournalReadParams): Promise<{ rows: JournalByTypeRow[] }> {
  const res = await apiFetch(`${BASE}/api/auth/journal/by-type?${journalReadQuery(params).toString()}`);
  return handleResponse<{ rows: JournalByTypeRow[] }>(res);
}

export async function getJournalLots(typeID: number, params?: JournalReadParams): Promise<{
  lots: JournalLot[];
  manufacturing_lots: JournalManufacturingLot[];
}> {
  const qp = journalReadQuery(params);
  qp.set("type_id", String(typeID));
  const res = await apiFetch(`${BASE}/api/auth/journal/lots?${qp.toString()}`);
  return handleResponse<{ lots: JournalLot[]; manufacturing_lots: JournalManufacturingLot[] }>(res);
}

/** Filters for the per-sale transaction list. All applied server-side. */
export interface JournalTransactionParams extends JournalReadParams {
  /** "" is every source. */
  source?: "" | JournalLotSource;
  /** Case-insensitive substring of the item name. */
  q?: string;
  /** Floor on the absolute net profit, so it keeps big losses too. */
  minProfit?: number;
  limit?: number;
}

/**
 * Every matched sell in the window, newest first.
 *
 * Same endpoint and same rows as getJournalLots — it just omits `type_id`, so
 * a figure here cannot disagree with the per-item drawer. `total` is the match
 * count before `limit` was applied, so the view can say what it is not showing.
 */
export async function getJournalTransactions(params?: JournalTransactionParams): Promise<{
  lots: JournalLot[];
  total: number;
}> {
  const qp = journalReadQuery(params);
  if (params?.source) qp.set("source", params.source);
  if (params?.q?.trim()) qp.set("q", params.q.trim());
  if (params?.minProfit != null && params.minProfit > 0) {
    qp.set("min_profit", String(params.minProfit));
  }
  if (params?.limit != null) qp.set("limit", String(params.limit));
  const res = await apiFetch(`${BASE}/api/auth/journal/lots?${qp.toString()}`);
  return handleResponse<{ lots: JournalLot[]; total: number }>(res);
}

/** Which slice of the ledger a figure describes. "" is combined. */
export type JournalAnalyticsSource = "" | "trade" | "manufacture";

/**
 * The rates a realized-profit figure was actually computed with, and where
 * they came from. `source` lets the UI say "3.6% / 1.5% from Accounting V"
 * rather than showing two bare numbers nobody can account for.
 */
export interface JournalFeeProfile {
  sales_tax_percent: number;
  broker_fee_percent: number;
  source: "config" | "skills" | "default" | "override";
  accounting_level?: number;
  broker_relations_level?: number;
}

export interface JournalAnalyticsResponse {
  analytics: PortfolioPnL;
  /**
   * Per-item leaderboard. Deliberately not narrowed by `source` — it reports
   * the trading and manufacturing halves side by side, so filtering it to one
   * would empty the other column.
   */
  leaderboard: JournalLeaderboardRow[];
  source: JournalAnalyticsSource;
  fifo_mode: JournalFIFOMode;
  since: string;
  fees: JournalFeeProfile;
}

export interface JournalAnalyticsParams extends JournalReadParams {
  source?: JournalAnalyticsSource;
  ledgerLimit?: number;
}

/**
 * Portfolio analytics computed over the trade journal's ledger — the same
 * matcher that produces the Summary view, so the two can never disagree.
 */
export async function getJournalAnalytics(
  params?: JournalAnalyticsParams,
): Promise<JournalAnalyticsResponse> {
  const qp = journalReadQuery(params);
  if (params?.source) qp.set("source", params.source);
  if (params?.ledgerLimit != null) qp.set("ledger_limit", String(params.ledgerLimit));
  const res = await apiFetch(`${BASE}/api/auth/journal/analytics?${qp.toString()}`);
  return handleResponse<JournalAnalyticsResponse>(res);
}

/** Sets what each unit of these sales cost, or clears it with null. Only used
 *  for units with no purchase or build on record. */
export async function setJournalSaleCosts(
  typeID: number,
  sellTxnIDs: number[],
  unitCost: number | null,
): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/journal/sale-costs`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ type_id: typeID, sell_txn_ids: sellTxnIDs, unit_cost: unitCost }),
  });
  await handleResponse<{ ok: boolean }>(res);
}

export async function linkJournalJob(esiJobID: number, ledgerJobID: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/journal/link-job`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ esi_job_id: esiJobID, ledger_job_id: ledgerJobID }),
  });
  await handleResponse<{ ok: boolean }>(res);
}

export async function getJournalLinkCandidates(esiJobID: number): Promise<JournalLinkCandidate[]> {
  const res = await apiFetch(`${BASE}/api/auth/journal/link-candidates?esi_job_id=${esiJobID}`);
  const data = await handleResponse<{ candidates: JournalLinkCandidate[] }>(res);
  return data.candidates ?? [];
}

// --- Industry ---

import type {
  IndustryParams,
  IndustryAnalysis,
  BuildableItem,
  IndustrySystem,
  NdjsonIndustryMessage,
  ProfitableScanRequest,
  ProfitableScanResponse,
  NdjsonProfitableScanMessage,
} from "./types";

export async function analyzeIndustry(
  params: IndustryParams,
  onProgress: (msg: string) => void,
  signal?: AbortSignal
): Promise<IndustryAnalysis> {
  const res = await apiFetch(`${BASE}/api/industry/analyze`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
    signal,
  });

  if (!res.ok) {
    let errMsg = "Analysis failed";
    try {
      const err = await res.json();
      errMsg = err.error || err.message || errMsg;
    } catch {
      // Response body is not JSON
    }
    throw new Error(errMsg);
  }

  if (!res.body) {
    throw new Error("Response body is null");
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let result: IndustryAnalysis | null = null;

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });

    const lines = buffer.split("\n");
    buffer = lines.pop() ?? "";

    for (const line of lines) {
      if (!line.trim()) continue;
      const msg = JSON.parse(line) as NdjsonIndustryMessage;
      if (msg.type === "progress") {
        onProgress(msg.message);
      } else if (msg.type === "result") {
        result = msg.data;
      } else if (msg.type === "error") {
        throw new Error(msg.message);
      }
    }
  }

  buffer += decoder.decode();
  // Handle remaining buffer
  if (buffer.trim()) {
    const msg = JSON.parse(buffer) as NdjsonIndustryMessage;
    if (msg.type === "result") result = msg.data;
    else if (msg.type === "error") throw new Error(msg.message);
  }

  if (!result) {
    throw new Error("No result received");
  }

  return result;
}

export interface CharacterMarketFees {
  character_id: number;
  character_name: string;
  accounting_level: number;
  broker_relations_level: number;
  suggested_sales_tax_percent: number;
  suggested_broker_fee_percent: number;
}

export async function getCharacterMarketFees(): Promise<CharacterMarketFees> {
  const res = await apiFetch(`${BASE}/api/auth/character/market-fees`);
  return handleResponse<CharacterMarketFees>(res);
}

export async function scanProfitableBlueprints(
  params: ProfitableScanRequest,
  onProgress: (msg: string) => void,
  signal?: AbortSignal
): Promise<ProfitableScanResponse> {
  const res = await apiFetch(`${BASE}/api/auth/industry/blueprints/profitable-scan`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
    signal,
  });

  if (!res.ok) {
    let errMsg = "Profitable scan failed";
    try {
      const err = await res.json();
      errMsg = err.error || err.message || errMsg;
    } catch {
      // Response body is not JSON
    }
    throw new Error(errMsg);
  }

  if (!res.body) {
    throw new Error("Response body is null");
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let result: ProfitableScanResponse | null = null;

  const handleLine = (line: string) => {
    if (!line.trim()) return;
    const msg = JSON.parse(line) as NdjsonProfitableScanMessage;
    if (msg.type === "progress") {
      onProgress(msg.message);
    } else if (msg.type === "result") {
      result = msg.data;
    } else if (msg.type === "error") {
      throw new Error(msg.message);
    }
  };

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    const lines = buffer.split("\n");
    buffer = lines.pop() ?? "";
    for (const line of lines) handleLine(line);
  }
  buffer += decoder.decode();
  if (buffer.trim()) handleLine(buffer);

  if (!result) {
    throw new Error("No result received");
  }
  return result;
}

export async function searchBuildableItems(query: string, limit = 20, signal?: AbortSignal): Promise<BuildableItem[]> {
  const res = await apiFetch(`${BASE}/api/industry/search?q=${encodeURIComponent(query)}&limit=${limit}`, { signal });
  return handleResponse<BuildableItem[]>(res);
}

export async function getIndustrySystems(): Promise<IndustrySystem[]> {
  const res = await apiFetch(`${BASE}/api/industry/systems`);
  return handleResponse<IndustrySystem[]>(res);
}

// --- Demand / War Tracker API ---

export async function getDemandRegions(): Promise<DemandRegionsResponse> {
  const res = await apiFetch(`${BASE}/api/demand/regions`);
  return handleResponse<DemandRegionsResponse>(res);
}

export async function getHotZones(limit = 20): Promise<HotZonesResponse> {
  const res = await apiFetch(`${BASE}/api/demand/hotzones?limit=${limit}`);
  return handleResponse<HotZonesResponse>(res);
}

export async function getDemandRegion(regionId: number): Promise<DemandRegionResponse> {
  const res = await apiFetch(`${BASE}/api/demand/region/${regionId}`);
  return handleResponse<DemandRegionResponse>(res);
}

export async function getRegionOpportunities(regionId: number): Promise<RegionOpportunities> {
  const res = await apiFetch(`${BASE}/api/demand/opportunities/${regionId}`);
  return handleResponse<RegionOpportunities>(res);
}

export async function getRegionFittings(regionId: number): Promise<{ region_id: number; items: unknown[]; count: number; from_cache: boolean }> {
  const res = await apiFetch(`${BASE}/api/demand/fittings/${regionId}`);
  return handleResponse<{ region_id: number; items: unknown[]; count: number; from_cache: boolean }>(res);
}

export async function refreshDemandData(onProgress?: (msg: string) => void): Promise<void> {
  const res = await apiFetch(`${BASE}/api/demand/refresh`, { method: "POST" });
  if (!res.ok) {
    let errMsg = "Refresh failed";
    try {
      const err = await res.json();
      errMsg = err.error || err.message || errMsg;
    } catch { /* not JSON */ }
    throw new Error(errMsg);
  }

  if (!res.body) {
    throw new Error("Response body is null");
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });

    const lines = buffer.split("\n");
    buffer = lines.pop() ?? "";

    for (const line of lines) {
      if (!line.trim()) continue;
      const msg = JSON.parse(line) as { type: string; message?: string; status?: string };
      if (msg.type === "progress" && msg.message) {
        onProgress?.(msg.message);
      } else if (msg.type === "error") {
        throw new Error(msg.message || "Refresh failed");
      }
    }
  }

  buffer += decoder.decode();
  if (buffer.trim()) {
    const msg = JSON.parse(buffer) as { type: string; message?: string };
    if (msg.type === "error") throw new Error(msg.message || "Refresh failed");
  }
}

// --- PLEX+ ---

export interface PLEXDashboardParams {
  salesTax?: number;
  brokerFee?: number;
  nesExtractor?: number;
  nesOmega?: number;
  omegaUSD?: number;
}

export async function getPLEXDashboard(p?: PLEXDashboardParams, signal?: AbortSignal): Promise<PLEXDashboard> {
  const params = new URLSearchParams();
  if (p?.salesTax != null) params.set("sales_tax", p.salesTax.toString());
  if (p?.brokerFee != null) params.set("broker_fee", p.brokerFee.toString());
  if (p?.nesExtractor != null && p.nesExtractor > 0) params.set("nes_extractor", p.nesExtractor.toString());
  if (p?.nesOmega != null && p.nesOmega > 0) params.set("nes_omega", p.nesOmega.toString());
  if (p?.omegaUSD != null && p.omegaUSD > 0) params.set("omega_usd", p.omegaUSD.toString());
  const qs = params.toString();
  const res = await apiFetch(`${BASE}/api/plex/dashboard${qs ? "?" + qs : ""}`, { signal });
  return handleResponse<PLEXDashboard>(res);
}

// --- Corporation ---

export async function getCharacterRoles(signal?: AbortSignal, characterId?: number): Promise<CharacterRoles> {
  const qp = new URLSearchParams();
  appendCharacterScope(qp, characterId);
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/auth/roles${qs ? `?${qs}` : ""}`, { signal });
  return handleResponse<CharacterRoles>(res);
}

export async function getCorpDashboard(mode: "demo" | "live" = "demo", signal?: AbortSignal): Promise<CorpDashboard> {
  const res = await apiFetch(`${BASE}/api/corp/dashboard?mode=${mode}`, { signal });
  return handleResponse<CorpDashboard>(res);
}

export async function getCorpJournal(mode: "demo" | "live" = "demo", division = 1, days = 90, signal?: AbortSignal): Promise<CorpJournalEntry[]> {
  const res = await apiFetch(`${BASE}/api/corp/journal?mode=${mode}&division=${division}&days=${days}`, { signal });
  return handleResponse<CorpJournalEntry[]>(res);
}

export async function getCorpMembers(mode: "demo" | "live" = "demo", signal?: AbortSignal): Promise<CorpMember[]> {
  const res = await apiFetch(`${BASE}/api/corp/members?mode=${mode}`, { signal });
  return handleResponse<CorpMember[]>(res);
}

export async function getCorpOrders(mode: "demo" | "live" = "demo", signal?: AbortSignal): Promise<CorpMarketOrderDetail[]> {
  const res = await apiFetch(`${BASE}/api/corp/orders?mode=${mode}`, { signal });
  return handleResponse<CorpMarketOrderDetail[]>(res);
}

export async function getCorpIndustryJobs(mode: "demo" | "live" = "demo", signal?: AbortSignal): Promise<CorpIndustryJob[]> {
  const res = await apiFetch(`${BASE}/api/corp/industry?mode=${mode}`, { signal });
  return handleResponse<CorpIndustryJob[]>(res);
}

export async function getCorpMiningLedger(mode: "demo" | "live" = "demo", signal?: AbortSignal): Promise<CorpMiningEntry[]> {
  const res = await apiFetch(`${BASE}/api/corp/mining?mode=${mode}`, { signal });
  return handleResponse<CorpMiningEntry[]>(res);
}

export async function searchItems(query: string, limit = 25, signal?: AbortSignal): Promise<ItemSearchResult[]> {
  const qp = new URLSearchParams();
  qp.set("q", query);
  qp.set("limit", String(limit));
  const res = await apiFetch(`${BASE}/api/items/search?${qp.toString()}`, { signal });
  return handleResponse<ItemSearchResult[]>(res);
}

export async function getItemIntelligence(typeID: number, regionID = 10000002, signal?: AbortSignal): Promise<ItemIntelligence> {
  const qp = new URLSearchParams();
  qp.set("type_id", String(typeID));
  qp.set("region_id", String(regionID));
  const res = await apiFetch(`${BASE}/api/items/intelligence?${qp.toString()}`, { signal });
  return handleResponse<ItemIntelligence>(res);
}

// --- Price Audit (multisell price helper) ---

export type PriceAuditSource = "station" | "region" | "avg" | "none";

export interface PriceAuditRow {
  name: string;
  qty: number;
  type_id?: number;
  type_name?: string;
  top_buy?: number;
  low_sell?: number;
  suggested_price?: number;
  source: PriceAuditSource;
  unresolved?: boolean;
}

export interface PriceAuditResponse {
  results: PriceAuditRow[];
  region_id: number;
  station_id: number;
  station_name: string;
}

export async function priceAudit(params: {
  station_id: number;
  items: { name?: string; type_id?: number; qty: number }[];
}): Promise<PriceAuditResponse> {
  const res = await apiFetch(`${BASE}/api/market/price-audit`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
  });
  return handleResponse<PriceAuditResponse>(res);
}

export interface HubAllocation {
  station_id: number;
  station_name: string;
  system_name: string;
  qty: number;
  price?: number;
  daily_flow: number;
  /** Raw per-day volume samples the daily_flow metric was computed from,
   *  oldest → newest. Rendered as a hover tooltip so users can sanity-check. */
  daily_volumes?: number[];
  source: PriceAuditSource;
  /** Per-unit packaged m³ from SDE. Frontend uses this × qty to compute
   *  how much of a capped hub's cargo this row consumes. */
  unit_volume?: number;
}

export interface HubAllocateResult {
  name: string;
  qty: number;
  type_id?: number;
  type_name?: string;
  allocations: HubAllocation[];
  unallocated: number;
  unresolved?: boolean;
}

export interface HubStationMeta {
  id: number;
  name: string;
  system_name: string;
  region_id: number;
  volume_cap?: number;
}

export interface HubAllocateResponse {
  results: HubAllocateResult[];
  stations: HubStationMeta[];
}

export type HubAllocateStrategy = "profit" | "balanced" | "volume" | "percent";
export type FlowMetric = "median" | "mean";

export async function hubAllocate(params: {
  station_ids: number[];
  days_of_stock: number;
  items: { name: string; qty: number }[];
  history_days?: number;
  flow_metric?: FlowMetric;
  strategy?: HubAllocateStrategy;
  hub_percents?: Record<string, number>;
  min_daily_flow?: number;
  no_unallocated?: boolean;
  hub_caps?: Record<string, number>;
}): Promise<HubAllocateResponse> {
  const res = await apiFetch(`${BASE}/api/market/hub-allocate`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
  });
  return handleResponse<HubAllocateResponse>(res);
}

// --- PI Factory Planner ---

export interface PISchematicMaterial {
  type_id: number;
  type_name: string;
  qty: number;
  tier?: string;
}

export interface PISchematicSummary {
  id: number;
  name: string;
  cycle_time_sec: number;
  inputs: PISchematicMaterial[];
  output?: PISchematicMaterial;
  output_tier?: string;
}

export interface PIFactoryConfig {
  id: string;
  name: string;
  schematic_id: number;
  factory_count: number;
}

export interface PIMaterialRow {
  type_id: number;
  type_name: string;
  qty_per_day: number;
  buy_price?: number;
  sell_price?: number;
  base_price?: number;
  source?: PriceAuditSource;
  cost_per_day?: number;
  unit_volume?: number;
  volume_per_day?: number;
}

export interface PIFactoryResult {
  id: string;
  name: string;
  schematic_id: number;
  schematic_name: string;
  output_tier?: string;
  factory_count: number;
  cycle_time_sec: number;
  cycles_per_day: number;
  inputs: PIMaterialRow[];
  output: PIMaterialRow;
  output_undercut?: number;
  input_cost_per_day: number;
  poco_tax_per_day: number;
  poco_import_per_day: number;
  poco_export_per_day: number;
  sales_fees_per_day: number;
  gross_rev_per_day: number;
  net_profit_per_day: number;
  buy_output_cost_per_day: number;
  savings_vs_buy_per_day: number;
  input_sale_value_per_day: number;
  output_sale_value_per_day: number;
  input_volume_per_day: number;
  unresolved?: boolean;
  unresolved_reason?: string;
}

export interface PIShoppingRow {
  type_id: number;
  type_name: string;
  qty_per_day: number;
  qty_buffer: number;
  buy_price?: number;
  sell_price?: number;
  cost_buffer?: number;
  source?: PriceAuditSource;
  unit_volume?: number;
  volume_buffer?: number;
}

export interface PIFactoryResponse {
  results: PIFactoryResult[];
  shopping: PIShoppingRow[];
  station_id: number;
  station_name: string;
  buffer_days: number;
}

export async function getPISchematics(): Promise<PISchematicSummary[]> {
  const res = await apiFetch(`${BASE}/api/pi/schematics`);
  const data = await handleResponse<{ schematics: PISchematicSummary[] }>(res);
  return data.schematics ?? [];
}

export async function piFactoryPlan(params: {
  station_id: number;
  poco_tax_percent: number;
  sales_tax_percent: number;
  broker_fee_percent: number;
  buffer_days: number;
  factories: PIFactoryConfig[];
}): Promise<PIFactoryResponse> {
  const res = await apiFetch(`${BASE}/api/pi/factory-plan`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
  });
  return handleResponse<PIFactoryResponse>(res);
}

// The factory list itself (schematic + count per line), server-side so it
// follows your login -- separate from piFactoryPlan above, which is a
// per-request pricing call.
export async function getPIFactoryPortfolio(): Promise<PIFactoryConfig[]> {
  const res = await apiFetch(`${BASE}/api/pi/portfolio`);
  const data = await handleResponse<{ factories: PIFactoryConfig[] }>(res);
  return data.factories ?? [];
}

export async function savePIFactoryPortfolio(factories: PIFactoryConfig[]): Promise<PIFactoryConfig[]> {
  const res = await apiFetch(`${BASE}/api/pi/portfolio`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ factories }),
  });
  const data = await handleResponse<{ factories: PIFactoryConfig[] }>(res);
  return data.factories ?? [];
}

// --- UI Operations (in-game actions) ---
//
// These call CCP's esi-ui.* endpoints. By default we call them from the
// browser (matching the game client's IP), because server-side calls from
// a remote Docker host return 204 but never deliver the window. If the
// browser path fails (network, CORS, missing token) or the user opts out
// via SecurityVaultModal, we fall through to the legacy server-side POST
// which still works for local installs. See lib/browserEsiUi.ts.

async function openMarketServer(typeID: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/ui/open-market`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ type_id: typeID }),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: "Unknown error" }));
    throw new Error(err.error || "Failed to open market window");
  }
}

export async function openMarketInGame(typeID: number): Promise<void> {
  if (browserEsiUiDisabled()) {
    await openMarketServer(typeID);
    return;
  }
  try {
    await openMarketViaBrowser(typeID);
  } catch (err) {
    // Auth-shaped failures aren't recoverable via the server path (same
    // token store, same session) — surface them directly so the user sees
    // the real reason.
    const msg = err instanceof Error ? err.message : String(err);
    if (isBrowserEsiAuthError(msg)) throw err;
    await openMarketServer(typeID);
  }
}

async function setWaypointServer(
  solarSystemID: number,
  clearOther: boolean,
  addToBeginning: boolean,
): Promise<void> {
  const res = await apiFetch(`${BASE}/api/ui/set-waypoint`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      solar_system_id: solarSystemID,
      clear_other_waypoints: clearOther,
      add_to_beginning: addToBeginning,
    }),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: "Unknown error" }));
    throw new Error(err.error || "Failed to set waypoint");
  }
}

export async function setWaypointInGame(
  solarSystemID: number,
  clearOther = true,
  addToBeginning = false,
): Promise<void> {
  if (browserEsiUiDisabled()) {
    await setWaypointServer(solarSystemID, clearOther, addToBeginning);
    return;
  }
  try {
    await setWaypointViaBrowser(solarSystemID, clearOther, addToBeginning);
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    if (isBrowserEsiAuthError(msg)) throw err;
    await setWaypointServer(solarSystemID, clearOther, addToBeginning);
  }
}

async function openContractServer(contractID: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/ui/open-contract`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ contract_id: contractID }),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: "Unknown error" }));
    throw new Error(err.error || "Failed to open contract window");
  }
}

export async function openContractInGame(contractID: number): Promise<void> {
  if (browserEsiUiDisabled()) {
    await openContractServer(contractID);
    return;
  }
  try {
    await openContractViaBrowser(contractID);
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    if (isBrowserEsiAuthError(msg)) throw err;
    await openContractServer(contractID);
  }
}

function isBrowserEsiAuthError(message: string): boolean {
  // Errors that indicate the user genuinely isn't in a state to make ESI
  // calls (not logged in, no valid token). Falling back to the server
  // path would just fail the same way with less useful text.
  return (
    message === "not_logged_in" ||
    message === "character_not_logged_in" ||
    message === "refresh_failed" ||
    message === "token_expired" ||
    message === "esi_401" ||
    message === "esi_403" ||
    message === "token_fetch_failed_401" ||
    message === "token_fetch_failed_403"
  );
}

export async function getContractDetails(contractID: number): Promise<ContractDetails> {
  const res = await apiFetch(`${BASE}/api/contracts/${contractID}/items`);
  if (!res.ok) {
    throw new Error("Failed to fetch contract details");
  }
  return res.json();
}

export async function getGankCheck(from: number, to: number, minSec = 0): Promise<SystemDanger[]> {
  const res = await apiFetch(`${BASE}/api/gankcheck?from=${from}&to=${to}&min_sec=${minSec}`);
  if (!res.ok) throw new Error(`Failed to check route safety: HTTP ${res.status}`);
  return res.json();
}

export async function getGankCheckDetail(systemID: number): Promise<KillSummary[]> {
  const res = await apiFetch(`${BASE}/api/gankcheck/detail?system=${systemID}`);
  if (!res.ok) return [];
  return res.json();
}

export async function getGankCheckBatch(
  pairs: { from: number; to: number }[],
  minSec = 0,
): Promise<RouteSafetySummary[]> {
  if (pairs.length === 0) return [];
  const pairsStr = pairs.map((p) => `${p.from}:${p.to}`).join(",");
  const res = await apiFetch(
    `${BASE}/api/gankcheck/batch?pairs=${encodeURIComponent(pairsStr)}&min_sec=${minSec}`,
  );
  if (!res.ok) throw new Error(`Failed to check route safety batch: HTTP ${res.status}`);
  return res.json();
}

// --- Assets → Positions ---

export async function getPositions(scope: number | "all"): Promise<PositionsResponse> {
  const q = scope === "all" ? "scope=all" : `character_id=${scope}`;
  const res = await apiFetch(`${BASE}/api/auth/positions?${q}`);
  return handleResponse<PositionsResponse>(res);
}

/** The last answer for this scope, at once and without ESI; null when there is none. */
export async function getStoredPositions(scope: number | "all"): Promise<PositionsResponse | null> {
  const q = scope === "all" ? "scope=all" : `character_id=${scope}`;
  const res = await apiFetch(`${BASE}/api/auth/positions?${q}&stored=1`);
  return handleResponse<PositionsResponse | null>(res);
}

export async function saveManualPosition(payload: ManualPositionInput): Promise<ManualPositionInput> {
  const res = await apiFetch(`${BASE}/api/auth/positions`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<ManualPositionInput>(res);
}

export async function deleteManualPosition(id: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/positions/${id}`, { method: "DELETE" });
  await handleResponse<{ ok: boolean }>(res);
}

// --- Stockpile / Warehouse Manager ---

export async function listStockpiles(): Promise<Stockpile[]> {
  const res = await apiFetch(`${BASE}/api/auth/stockpiles`);
  const data = await handleResponse<{ stockpiles?: Stockpile[] }>(res);
  return data.stockpiles ?? [];
}

export async function getStockpile(id: number): Promise<Stockpile> {
  const res = await apiFetch(`${BASE}/api/auth/stockpiles/${id}`);
  return handleResponse<Stockpile>(res);
}

export async function createStockpile(payload: {
  name: string;
  source: "character" | "corporation";
  source_character_id?: number;
  source_corporation_id?: number;
  station_id: number;
}): Promise<Stockpile> {
  const res = await apiFetch(`${BASE}/api/auth/stockpiles`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<Stockpile>(res);
}

export async function updateStockpile(
  id: number,
  patch: Partial<Pick<Stockpile, "name" | "source" | "source_character_id" | "source_corporation_id" | "station_id">>,
): Promise<Stockpile> {
  const res = await apiFetch(`${BASE}/api/auth/stockpiles/${id}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  return handleResponse<Stockpile>(res);
}

export async function deleteStockpile(id: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/stockpiles/${id}`, { method: "DELETE" });
  await handleResponse<{ ok: boolean }>(res);
}

export async function upsertStockpileItems(id: number, items: StockpileItem[]): Promise<Stockpile> {
  const res = await apiFetch(`${BASE}/api/auth/stockpiles/${id}/items`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ items }),
  });
  return handleResponse<Stockpile>(res);
}

export async function replaceStockpileItems(id: number, items: StockpileItem[]): Promise<Stockpile> {
  const res = await apiFetch(`${BASE}/api/auth/stockpiles/${id}/items`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ items }),
  });
  return handleResponse<Stockpile>(res);
}

export async function deleteStockpileItem(id: number, typeId: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/stockpiles/${id}/items/${typeId}`, { method: "DELETE" });
  await handleResponse<{ ok: boolean }>(res);
}

export async function resolveStockpileNames(items: StockpileResolveInput[]): Promise<StockpileResolveResult> {
  const res = await apiFetch(`${BASE}/api/auth/stockpiles/resolve`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ items }),
  });
  return handleResponse<StockpileResolveResult>(res);
}

export async function scanStockpile(id: number): Promise<StockpileScanResult> {
  const res = await apiFetch(`${BASE}/api/auth/stockpiles/${id}/scan`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
  });
  return handleResponse<StockpileScanResult>(res);
}

// --- Today: the ranked work order -------------------------------------
//
// Two calls with deliberately different costs. getTodayPlan reads one row out
// of SQLite, so the landing screen paints before anything touches the network.
// refreshTodayPlan rebuilds it against ESI and streams progress, which is why
// it is a separate, explicit action rather than something a page load does.

/** Read the stored plan. Instant; `plan` is null when there is none yet. */
export async function getTodayPlan(characterId?: CharacterScope): Promise<TodayPlanEnvelope> {
  const qp = new URLSearchParams();
  appendCharacterScope(qp, characterId);
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/auth/today${qs ? `?${qs}` : ""}`);
  return handleResponse<TodayPlanEnvelope>(res);
}

/**
 * Rebuild the plan, reporting each source as it lands.
 *
 * Not built on `streamNdjson`: that helper is shaped for scans, which emit an
 * array of rows, and this emits exactly one object. Flattening a plan into a
 * one-element array to fit would put the awkwardness in the caller instead.
 */
export async function refreshTodayPlan(
  onProgress: (msg: string) => void,
  characterId?: CharacterScope,
  signal?: AbortSignal,
): Promise<TodayPlan> {
  const qp = new URLSearchParams();
  appendCharacterScope(qp, characterId);
  const qs = qp.toString();

  const res = await apiFetch(`${BASE}/api/auth/today/refresh${qs ? `?${qs}` : ""}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: "{}",
    signal,
  });

  if (!res.ok) {
    let message = "Could not build today's plan";
    try {
      const err = await res.json();
      message = err.error || err.message || message;
    } catch {
      // Body was not JSON; the generic message stands.
    }
    throw new Error(message);
  }
  if (!res.body) throw new Error("Response body is null");

  let plan: TodayPlan | null = null;
  await readNdjsonLines(res.body, (line) => {
    const msg = JSON.parse(line) as
      | { type: "progress"; message: string }
      | { type: "result"; data: TodayPlan }
      | { type: "error"; message: string };
    if (msg.type === "progress") onProgress(msg.message);
    else if (msg.type === "result") plan = msg.data;
    else if (msg.type === "error") throw new Error(msg.message);
  });

  if (!plan) throw new Error("The plan stream ended without a plan");
  return plan;
}

/**
 * Mark one action done, skipped, or neither.
 *
 * The projection fields travel with the mark because the plan that produced
 * them is replaced on the next refresh — this is the only moment they can be
 * recorded, and they are what later lets Today be measured against its own
 * promises rather than its own optimism.
 */
export async function setTodayActionState(payload: TodayActionStatePayload): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/today/state`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  await handleResponse<{ ok: boolean }>(res);
}

// --- Holding rules -----------------------------------------------------
//
// "Hold this until it is worth X" and "these ones are not stock". Set on
// Assets -> Positions, which is the tab that already asks whether to sell a
// holding today; Today only reflects the answer.

export async function getHoldingRules(): Promise<HoldingRule[]> {
  const res = await apiFetch(`${BASE}/api/auth/holding-rules`);
  const data = await handleResponse<{ rules?: HoldingRule[] }>(res);
  return data.rules ?? [];
}

/**
 * Store a rule for one type. Returns what was actually stored, which may be
 * empty: a rule that constrains nothing is deleted server-side, so echoing
 * the request back would claim a target exists after it was cleared.
 *
 * Only the fields sent are written. Two editors reach these rules — Positions
 * sets the target and the reserve, the Orders drawer sets the bid ceiling and
 * the patient flag — and neither shows the other's fields, so a full replace
 * would have each save silently wipe the other's work. An explicit zero still
 * clears; it is omission that means "leave this alone".
 */
export async function setHoldingRule(
  typeId: number,
  rule: {
    target_price?: number;
    target_percentile?: number;
    target_basis?: string;
    max_bid_price?: number;
    patient_bid?: boolean;
    reserved_qty?: number;
    note?: string;
  },
): Promise<HoldingRule> {
  const res = await apiFetch(`${BASE}/api/auth/holding-rules/${typeId}`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(rule),
  });
  return handleResponse<HoldingRule>(res);
}

export async function deleteHoldingRule(typeId: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/holding-rules/${typeId}`, { method: "DELETE" });
  await handleResponse<{ ok: boolean }>(res);
}

/**
 * Suggested targets from the item's own trailing year.
 *
 * Five named percentiles rather than a continuous slider: the distribution
 * they come from is not sent (a year of daily prices per item would dwarf the
 * payload), and "typical / strong / rare / peak" is enough to express an
 * intent. `percentiles.basis === "none"` means the item has too little traded
 * history to suggest anything, and the editor must fall back to a typed price
 * rather than offer a number built from nothing.
 */
export async function getHoldingRulePercentiles(
  typeId: number,
  /** Quote against the region an order actually sits in. Omitted falls back to
   *  the hub, which is what Positions wants. */
  regionId?: number,
): Promise<HoldingRulePercentilesResponse> {
  const qs = regionId && regionId > 0 ? `?region_id=${regionId}` : "";
  const res = await apiFetch(`${BASE}/api/auth/holding-rules/${typeId}/percentiles${qs}`);
  return handleResponse<HoldingRulePercentilesResponse>(res);
}

// --- Accumulate sweep --------------------------------------------------
//
// Two costs again. The GET reads the stored sweep (one row) and is what Today's
// roll-up uses. The POST re-runs it: one region-orders fetch plus a year of
// prices per candidate, so the first run of the day is minutes and the rest are
// cache reads. It streams progress for that reason.

/** Read the stored sweep. Omit regionId for the newest one across regions,
 *  which is what Today wants since it has no region of its own. */
export async function getAccumulateResult(regionId?: number): Promise<AccumulateEnvelope> {
  const qp = new URLSearchParams();
  if (regionId != null && regionId > 0) qp.set("region_id", String(regionId));
  const qs = qp.toString();
  const res = await apiFetch(`${BASE}/api/scan/accumulate${qs ? `?${qs}` : ""}`);
  return handleResponse<AccumulateEnvelope>(res);
}

export interface AccumulateScanParams {
  region_id?: number;
  max_types?: number;
  max_percentile?: number;
  min_units_per_day?: number;
  min_isk_per_day?: number;
  min_upside_pct?: number;
  max_capital_per_item?: number;
}

export async function runAccumulateScan(
  params: AccumulateScanParams,
  onProgress: (msg: string) => void,
  signal?: AbortSignal,
): Promise<AccumulateResult> {
  const res = await apiFetch(`${BASE}/api/scan/accumulate`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
    signal,
  });
  if (!res.ok) {
    let message = "Could not run the sweep";
    try {
      const err = await res.json();
      message = err.error || err.message || message;
    } catch {
      // Body was not JSON; the generic message stands.
    }
    throw new Error(message);
  }
  if (!res.body) throw new Error("Response body is null");

  let result: AccumulateResult | null = null;
  await readNdjsonLines(res.body, (line) => {
    const msg = JSON.parse(line) as
      | { type: "progress"; message: string }
      | { type: "result"; data: AccumulateResult }
      | { type: "error"; message: string };
    if (msg.type === "progress") onProgress(msg.message);
    else if (msg.type === "result") result = msg.data;
    else if (msg.type === "error") throw new Error(msg.message);
  });
  if (!result) throw new Error("The sweep ended without a result");
  return result;
}

// --- Suggestion sweeps (builds, routes, news) ---

export type AdvisorRunKind = "builds" | "routes" | "news";

/** The last stored sweep of one kind; result is null when none has run. */
export async function getAdvisorRun<T>(kind: AdvisorRunKind): Promise<AdvisorRunEnvelope<T>> {
  const res = await apiFetch(`${BASE}/api/auth/advisor/${kind}`);
  return handleResponse<AdvisorRunEnvelope<T>>(res);
}

/** Runs a sweep, streaming progress, and returns its result. */
export async function runAdvisorSweep<T>(
  kind: AdvisorRunKind,
  params: object,
  onProgress: (msg: string) => void,
  signal?: AbortSignal,
): Promise<T> {
  const res = await apiFetch(`${BASE}/api/auth/advisor/${kind}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
    signal,
  });
  if (!res.ok) await handleResponse<never>(res);
  if (!res.body) throw new Error("Response body is null");
  const out: { result?: T } = {};
  await readNdjsonLines(res.body, (line) => {
    const msg = JSON.parse(line) as
      | { type: "progress"; message: string }
      | { type: "result"; data: T }
      | { type: "error"; message: string };
    if (msg.type === "progress") onProgress(msg.message);
    else if (msg.type === "result") out.result = msg.data;
    else throw new Error(msg.message);
  });
  if (out.result === undefined) throw new Error("The run ended without a result");
  return out.result;
}

// --- FW Supply (faction warfare campaigns) ---
//
// The campaign is the record and the plan is a cache, which is why there are
// two reads: GET .../plan serves whatever was last generated and says how old
// it is, while POST .../plan rebuilds it from a week of killmails and a sell
// book per region the staging ring touches. The tab must never call the POST
// on mount.

/** One lot of stock: bought somewhere, held by someone, on its way to a
 *  destination. The only source of the budget, which is why every field that
 *  moves ISK lives here rather than on the plan. */
export interface FWLot {
  lot_id: number;
  type_id: number;
  type_name: string;
  /** planned | bought | in_transit | at_dest | listed | sold | pulled */
  state: string;
  qty: number;
  qty_remaining: number;
  unit_cost_isk: number;
  listed_price: number;
  dest_station_id: number;
  acquired_by_character_id: number;
  holder_owner_kind: string;
  holder_owner_id: number;
  holder_name: string;
}

export interface FWOwnerCommitment {
  owner_kind: string;
  owner_id: number;
  owner_name: string;
  committed_isk: number;
  units: number;
  lots: number;
}

export interface FWStateCommitment {
  state: string;
  committed_isk: number;
  units: number;
  lots: number;
}

export interface FWDestCommitment {
  dest_station_id: number;
  committed_isk: number;
  units: number;
  lots: number;
}

/** Capital at cost: everything spent on this campaign that has not come back.
 *  listed_value_isk is shown but does not gate — it is what the stock is asking,
 *  not what it cost. */
export interface FWBudget {
  budget_isk: number;
  committed_isk: number;
  headroom_isk: number;
  listed_value_isk: number;
  lots: number;
  committed_lots: number;
  by_state: FWStateCommitment[];
  by_owner: FWOwnerCommitment[];
  by_dest: FWDestCommitment[];
}

/** One type a campaign has overridden, named the way the row that produced it
 *  did — a settings chip has nowhere else to get the name from once a type
 *  stops appearing as a row. */
export interface FWTypeOverride {
  type_id: number;
  type_name: string;
}

export interface FWCampaign {
  campaign_id: number;
  name: string;
  militia_faction_id: number;
  source_station_id: number;
  dest_station_id: number;
  budget_isk: number;
  target_cover_days: number;
  covered_multiple: number;
  min_margin_pct: number;
  freight_isk_per_m3: number;
  step_over_days_cover: number;
  category_ceilings: Record<string, number>;
  ship_profile: string;
  max_trips: number;
  /** The second demand window in seconds: 0 off, 2592000 (30d) or 7776000
   *  (90d). Seconds rather than a label, so another value is a settings change
   *  and not a migration. */
  long_demand_window_seconds: number;
  /** "short" | "long" — which rate drives cover and quantities. The other is
   *  still measured and still shown. */
  size_against: string;
  max_jumps_from_front: number;
  pinned_systems: number[];
  excluded_systems: number[];
  /** Your judgment overriding the model's, per item. An included type always
   *  gets a price and a quantity when there is a real cover gap, past the
   *  automatic caution that would otherwise drop it; an excluded type never
   *  appears at all. Named, not bare IDs — an excluded type may never appear
   *  as a row again to look its name up from. */
  included_types: FWTypeOverride[];
  excluded_types: FWTypeOverride[];
  buyer_character_id: number;
  seller_owner_kind: string;
  seller_owner_id: number;
  created_at: string;
  updated_at: string;

  source_station_name?: string;
  dest_station_name?: string;
  budget: FWBudget;
  lots: FWLot[];
  /** Empty means never planned, which is the signal to generate one. */
  plan_generated_at?: string;
}

export type FWCampaignPatch = Partial<
  Pick<
    FWCampaign,
    | "name"
    | "militia_faction_id"
    | "source_station_id"
    | "dest_station_id"
    | "budget_isk"
    | "target_cover_days"
    | "covered_multiple"
    | "min_margin_pct"
    | "freight_isk_per_m3"
    | "step_over_days_cover"
    | "category_ceilings"
    | "ship_profile"
    | "max_trips"
    | "long_demand_window_seconds"
    | "size_against"
    | "max_jumps_from_front"
    | "pinned_systems"
    | "excluded_systems"
    | "included_types"
    | "excluded_types"
    | "buyer_character_id"
    | "seller_owner_kind"
    | "seller_owner_id"
  >
>;

/** One station in the staging ring. The tradeoff is shown rather than resolved:
 *  a deep highsec station several jumps out and a thin lowsec one on the
 *  frontline are both legitimate answers, and the columns are what make the
 *  choice legible. */
export interface FWStagingCandidate {
  station_id: number;
  station_name: string;
  system_id: number;
  system_name: string;
  region_id: number;
  security: number;
  is_bulwark: boolean;
  pinned: boolean;
  in_ring: boolean;
  jumps_to_front: number;
  jumps_from_source: number;
  lowsec_jumps_from_source: number;
  highsec_route: boolean;
  player_orders: number;
  player_types: number;
  fw_item_overlap: number;
  score: number;
}

export interface FWMarkupBand {
  max_jita_price: number;
  samples: number;
  median: number;
  p75: number;
}

export interface FWMarkupLadder {
  station_id: number;
  bands: FWMarkupBand[];
}

/** One item, from what the warzone destroys to what to charge for it.
 *  price_rule and price_reason say which rule chose the price, because a bare
 *  number cannot be checked against the market window. */
export interface FWSupplyRow {
  type_id: number;
  type_name: string;
  category: string;
  volume_m3: number;
  daily_destroyed: number;
  kills_with_item: number;
  /** The same two figures over the campaign's long window, both zero when none
   *  is set. Shown beside the short pair rather than instead of it: a rate over
   *  a week against the same rate over a quarter is what separates a spike from
   *  a staple, and one number cannot. */
  daily_destroyed_long: number;
  kills_with_item_long: number;
  /** "short" | "long" — which of the two rates set the cover, the verdict and
   *  the quantity on this row. Usually the campaign's size_against; it differs
   *  exactly when the chosen window measured nothing here and the other did. */
  sized_by: string;
  shippable: boolean;
  /** Your judgment overriding the model's for this row: thin evidence and a
   *  competitor's depth stopped being reasons to withhold it. It does not mean
   *  a rate was invented — a type with nothing measured in either window still
   *  sizes to zero, included or not. */
  included: boolean;
  stocked_qty: number;
  /** null when nothing measurable is being destroyed: cover is unbounded,
   *  which JSON cannot say with a number. Renders as the infinity sign. */
  days_of_cover: number | null;
  local_best_sell: number;
  local_order_count: number;
  jita_best_sell: number;
  landed_cost: number;
  floor_price: number;
  reference_price: number;
  reference_markup: number;
  reference_source: string;
  suggested_price: number;
  suggested_markup: number;
  price_rule: string;
  price_reason: string;
  competing_units_below: number;
  competing_orders_below: number;
  /** gap | thin | covered | unpriceable */
  verdict: string;
  verdict_reason: string;
  suggested_qty: number;
  /** What the cover model alone asked for, before the minimum-lot floor. Equal
   *  to suggested_qty unless the floor raised the lot. */
  cover_sized_qty: number;
  /** Why suggested_qty is not cover_sized_qty — empty when the floor did not
   *  bite. A raised lot is a bet that destruction understates demand, so the
   *  sentence names both quantities and the cover the larger one implies. */
  qty_reason: string;
  cargo_m3: number;
  cost_isk: number;
  /** suggested_price less broker fee and sales tax — what a unit brings in. */
  net_unit_isk: number;
  /** net_unit_isk less landed_cost: freight in, fees out. */
  unit_profit_isk: number;
  /** unit_profit_isk against landed_cost, the capital a unit ties up. Same
   *  basis as an Order Desk sell row, and the basis min_margin_pct is defined
   *  in — a row priced at its floor reports exactly that minimum. */
  margin_pct: number;
  /** unit_profit_isk across suggested_qty. Zero for a row with nothing to
   *  ship, which is not the same as a row that earns nothing. */
  profit_isk: number;
}

/** A shipment line is a supply row trimmed to budget and cargo — the Go type
 *  embeds FWSupplyRow, so every row field is present here too. */
export interface FWShipmentLine extends FWSupplyRow {
  planned_qty: number;
  ship_qty: number;
  ship_cargo_m3: number;
  ship_cost_isk: number;
  /** Earned on ship_qty, not planned_qty: a trimmed line earns less. */
  ship_profit_isk: number;
  trim_reason: string;
}

export interface FWShipment {
  lines: FWShipmentLine[];
  total_cost_isk: number;
  total_cargo_m3: number;
  /** Stock plus the freight to move it — what margin_pct is taken against.
   *  The budget still gates on total_cost_isk: freight buys no stock. */
  total_landed_isk: number;
  total_profit_isk: number;
  margin_pct: number;
  trips: number;
  headroom_isk: number;
  remaining_isk: number;
  fully_funded: number;
  trimmed: number;
  dropped: number;
  notes: string[];
}

export interface FWPlanDestination {
  station_id: number;
  station_name: string;
  system_id: number;
  system_name: string;
  region_id: number;
  security: number;
  is_bulwark: boolean;
  jumps_to_front: number;
}

export interface FWPlanDemand {
  window_seconds: number;
  fetched_kills: number;
  in_warzone_kills: number;
  truncated: boolean;
  destroyed_types: number;
  sampled_at: string;

  /** The long window, all zero when none is configured. long_window_seconds is
   *  what was asked for and long_covered_seconds what the walk actually
   *  spanned; they differ when a calendar month hit zkillboard's page limit,
   *  and the gap between them is what says how much to trust the column. */
  long_window_seconds: number;
  long_covered_seconds: number;
  long_fetched_kills: number;
  long_in_warzone_kills: number;
  long_destroyed_types: number;
  long_truncated: boolean;
  long_sampled_at?: string;
  /** "short" | "long" — the campaign's setting as the plan actually applied it,
   *  which is not the same thing: asking to size against a window that failed
   *  to fetch sizes against the other one. */
  size_against: string;
}

/** The sell-side rate pair floor prices were actually computed with, and
 *  where it came from — the same profile every other realized-profit surface
 *  in the app reports. */
export interface FWFeeProfile {
  sales_tax_percent: number;
  broker_fee_percent: number;
  /** "config" | "skills" | "default" */
  source: string;
  accounting_level?: number;
  broker_relations_level?: number;
}

export interface FWPlanRoute {
  jumps: number;
  lowsec_jumps: number;
  highsec_route: boolean;
  /** False means the check could not run. An unchecked route and a clean one
   *  must not render the same. */
  checked: boolean;
  verdict?: string;
  hot_systems?: string[];
}

export interface FWOccupancy {
  system_id: number;
  system_name: string;
  occupier_faction_id: number;
  contested: string;
}

export interface FWPlan {
  campaign_id: number;
  generated_at: string;
  militia_faction_id: number;
  militia_name: string;
  ring: FWStagingCandidate[];
  ring_radius: number;
  frontline_systems: number;
  /** Absent on a ring-only plan, which is what a campaign with no destination
   *  gets. Everything below it is empty in that case. */
  destination?: FWPlanDestination;
  demand: FWPlanDemand;
  ladder: FWMarkupLadder;
  rows: FWSupplyRow[];
  shipment: FWShipment;
  budget: FWBudget;
  /** Absent on a ring-only plan, for the same reason destination is. */
  fees?: FWFeeProfile;
  route?: FWPlanRoute;
  occupancy?: FWOccupancy[];
  warnings?: string[];
}

export interface FWPlanResponse {
  has_plan: boolean;
  plan?: FWPlan;
  generated_at?: string;
  age_seconds?: number;
  /** Systems near the destination whose occupier or contested state has moved
   *  since the plan was built — the risk with no market signal. */
  occupancy_drift?: string[];
  warnings?: string[];
}

export interface FWOrderMatch {
  lot_id: number;
  type_id: number;
  type_name: string;
  dest_station_id: number;
  /** resting | partial_fill | sold_out | gone */
  status: string;
  qty_remaining: number;
  suggested_qty_remaining: number;
  filled_qty: number;
  suggested_state?: string;
  order_ids?: number[];
  primary_order_id?: number;
  note?: string;
}

export interface FWOrderReconciliation {
  matches: FWOrderMatch[];
  warnings?: string[];
}

export interface FWOrdersResponse {
  campaign_id: number;
  dest_station_id: number;
  reconciliation: FWOrderReconciliation;
  budget: FWBudget;
  desk_orders?: OrderDeskOrder[];
  counts: Record<string, number>;
  warnings?: string[];
}

export interface FWApplyResult {
  lot_id: number;
  type_id: number;
  type_name?: string;
  from_qty_remaining: number;
  to_qty_remaining: number;
  from_state: string;
  to_state: string;
}

export interface FWApplySkip {
  lot_id: number;
  status: string;
  reason: string;
}

export interface FWApplyResponse {
  applied: FWApplyResult[];
  skipped?: FWApplySkip[];
  budget: FWBudget;
  lots: FWLot[];
  warnings?: string[];
}

export async function listFWCampaigns(): Promise<FWCampaign[]> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns`);
  const data = await handleResponse<{ campaigns?: FWCampaign[] }>(res);
  return data.campaigns ?? [];
}

export async function getFWCampaign(id: number): Promise<FWCampaign> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}`);
  return handleResponse<FWCampaign>(res);
}

export async function createFWCampaign(payload: FWCampaignPatch): Promise<FWCampaign> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return handleResponse<FWCampaign>(res);
}

/** PATCH states only the fields it means to change: the server leaves the rest
 *  alone, so a settings panel must not resend a stale copy of the whole
 *  campaign. */
export async function updateFWCampaign(id: number, patch: FWCampaignPatch): Promise<FWCampaign> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  return handleResponse<FWCampaign>(res);
}

/**
 * Deletes a campaign, its lots and its plan.
 *
 * confirm=1 is not optional: the server refuses an unconfirmed delete because
 * the lots are the only record of what was bought and what it cost. Sending it
 * unconditionally from here would make that guard decorative, so the caller is
 * expected to have asked first -- see the campaign delete dialog in FWSupply.
 */
export async function deleteFWCampaign(id: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}?confirm=1`, { method: "DELETE" });
  await handleResponse<{ ok: boolean }>(res);
}

export async function saveFWLot(id: number, lot: Partial<FWLot>): Promise<FWCampaign> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}/lots`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(lot),
  });
  return handleResponse<FWCampaign>(res);
}

export async function setFWLotState(id: number, lotID: number, state: string): Promise<FWCampaign> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}/lots/${lotID}/state`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ state }),
  });
  return handleResponse<FWCampaign>(res);
}

export async function deleteFWLot(id: number, lotID: number): Promise<FWCampaign> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}/lots/${lotID}`, { method: "DELETE" });
  return handleResponse<FWCampaign>(res);
}

/**
 * Move or delete many lots in one request.
 *
 * Deliberately not a loop over setFWLotState: the budget is derived from the
 * lots, so a loop that failed partway would leave headroom describing a
 * position that never existed. The server applies the whole batch in one
 * transaction and returns the recomputed campaign.
 */
export async function bulkFWLots(
  id: number,
  lotIDs: number[],
  action: "state" | "delete",
  state?: string,
): Promise<FWCampaign> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}/lots/bulk`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ lot_ids: lotIDs, action, state }),
  });
  return handleResponse<FWCampaign>(res);
}

export async function getFWCampaignOrders(id: number): Promise<FWOrdersResponse> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}/orders`);
  return handleResponse<FWOrdersResponse>(res);
}

export async function applyFWCampaignOrders(id: number, lotIDs?: number[]): Promise<FWApplyResponse> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}/orders/apply`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ lot_ids: lotIDs ?? [] }),
  });
  return handleResponse<FWApplyResponse>(res);
}

/** Reads the cache. Cheap, and safe to call on mount. */
export async function getFWPlan(id: number): Promise<FWPlanResponse> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}/plan`);
  return handleResponse<FWPlanResponse>(res);
}

/** Rebuilds the plan. Expensive and metered as a scan — only ever on a click. */
export async function generateFWPlan(id: number): Promise<FWPlanResponse> {
  const res = await apiFetch(`${BASE}/api/auth/fw/campaigns/${id}/plan`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
  });
  return handleResponse<FWPlanResponse>(res);
}

/* ------------------------------------------------------------ LP Store */

export interface LPRequiredItem {
  type_id: number;
  type_name: string;
  quantity: number;
  /** Cheapest sell order in the pricing region; 0 when unpriced. */
  unit_price: number;
  priced: boolean;
}

export interface LPMaterial {
  type_id: number;
  type_name: string;
  quantity: number;
  unit_price: number;
  total_price: number;
}

/** "sell" | "list" | "sell_bpc" | "build_sell" | "build_list" | "" */
export type LPMethod = "sell" | "list" | "sell_bpc" | "build_sell" | "build_list" | "";

/** One LP store offer. Every value is ISK per LP; null means "does not apply or unknown", never zero. */
export interface LPOfferRow {
  offer_id: number;
  type_id: number;
  type_name: string;
  product_type_id: number;
  product_name: string;
  is_blueprint: boolean;
  /** SDE category / group of what gets sold (a blueprint's product). */
  category: string;
  group: string;
  /** Market browser path, root first ("Ammunition & Charges", ...). */
  market_path: string[];
  /** Runs on the one copy the store hands over (blueprints only). */
  runs: number;
  quantity: number;
  lp_cost: number;
  isk_cost: number;
  required_items: LPRequiredItem[];
  /** ISK plus required items at their buy price. */
  cost: number;
  /** A required item has no sell order, so no value can be computed. */
  unpriced: boolean;
  instant: number | null;
  listed: number | null;
  bpc_sale: number | null;
  build_instant: number | null;
  build_listed: number | null;
  best: number | null;
  best_method: LPMethod;
  units_per_redemption: number;
  avg_daily_volume: number;
  /** Best bid / ask for what gets sold: the item, or a blueprint's product. */
  unit_bid: number;
  unit_ask: number;
  bpc_per_run: number;
  bpc_samples: number;
  bpc_override: boolean;
  build_error?: string;
  build_materials?: LPMaterial[];
  /** Materials + job install for all runs (0 until the build phase arrives). */
  build_cost: number;
  build_job_cost: number;
  build_material_cost: number;
  /** Product units the build makes, and its sale before and after fees. */
  build_units: number;
  build_listed_gross: number;
  build_listed_net: number;
  build_instant_gross: number;
  build_instant_net: number;
  /** Fee rates the values were computed with (percent). */
  broker_fee_percent: number;
  sales_tax_percent: number;
}

export type LPStreamMessage =
  | { type: "progress"; message: string }
  | { type: "offers"; corporation_id: number; region_id: number; rows: LPOfferRow[] }
  | { type: "row"; row: LPOfferRow }
  | { type: "warning"; message: string }
  | { type: "error"; message: string }
  | { type: "done" };

export interface LPAnalyzeRequest {
  corporation_id: number;
  build_system_name: string;
  pricing_system_name: string;
  pricing_station_id: number;
  facility_tax: number;
  structure_bonus: number;
  broker_fee: number;
  sales_tax_percent: number;
  structure_rig_type_ids: number[];
  structure_type_id: number;
  structure_job_cost_reduction: number;
  skip_reactions: boolean;
  cost_model: string;
  /** "auto" | "buy_all" | "build_all" -- whether components are built or bought. */
  build_mode: string;
}

export interface LPCorporation {
  corporation_id: number;
  name: string;
  militia: boolean;
}

export interface LPBalance {
  corporation_id: number;
  name: string;
  loyalty_points: number;
}

export type LPBalancesResponse =
  | { available: true; character_name: string; balances: LPBalance[] }
  | { available: false; reason: "not_logged_in" | "token" | "missing_scope" | "esi" };

/**
 * Streams an LP store analysis. Unlike streamNdjson this hands every message
 * to the caller as it arrives: the table fills in phases (offers, then volume,
 * builds and contract prices as row updates), and waiting for a final result
 * would throw that away. Resolves on "done"; rejects on "error".
 */
export async function analyzeLPStore(
  req: LPAnalyzeRequest,
  onMessage: (msg: LPStreamMessage) => void,
  signal?: AbortSignal,
): Promise<void> {
  const res = await apiFetch(`${BASE}/api/lp/analyze`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req),
    signal,
  });
  if (!res.ok) {
    let errMsg = "LP store analysis failed";
    try {
      const err = await res.json();
      errMsg = err.error || err.message || errMsg;
    } catch {
      // not JSON
    }
    throw new Error(errMsg);
  }
  if (!res.body) throw new Error("Response body is null");

  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  const handle = (line: string) => {
    if (!line.trim()) return;
    const msg = JSON.parse(line) as LPStreamMessage;
    if (msg.type === "error") throw new Error(msg.message);
    onMessage(msg);
  };
  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    const lines = buffer.split("\n");
    buffer = lines.pop() ?? "";
    for (const line of lines) handle(line);
  }
  buffer += decoder.decode();
  handle(buffer);
}

export async function getLPCorporations(): Promise<LPCorporation[]> {
  const res = await apiFetch(`${BASE}/api/lp/corporations`);
  return handleResponse<LPCorporation[]>(res);
}

export async function getLPBalances(): Promise<LPBalancesResponse> {
  const res = await apiFetch(`${BASE}/api/auth/lp/balances`);
  return handleResponse<LPBalancesResponse>(res);
}

export async function getLPBPCPrices(): Promise<Record<number, number>> {
  const res = await apiFetch(`${BASE}/api/auth/lp/bpc-prices`);
  const body = await handleResponse<{ prices: Record<number, number> }>(res);
  return body.prices ?? {};
}

/** Sets a blueprint copy's price per run, or clears it with null. Returns all overrides. */
export async function setLPBPCPrice(typeID: number, pricePerRun: number | null): Promise<Record<number, number>> {
  const res = await apiFetch(`${BASE}/api/auth/lp/bpc-prices`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ type_id: typeID, price_per_run: pricePerRun }),
  });
  const body = await handleResponse<{ prices: Record<number, number> }>(res);
  return body.prices ?? {};
}

export interface CorpLPEntry {
  holder_corporation_id: number;
  holder_name: string;
  corporation_id: number;
  corporation_name: string;
  loyalty_points: number;
  updated_at: string;
}

export interface CorpLPBalances {
  entries: CorpLPEntry[];
  /** Player corporations of the user's characters: who can hold corp LP. */
  holders: { corporation_id: number; name: string }[];
  /** Every NPC corporation (LP store owner). */
  lp_corporations: LPCorporation[];
}

/** Corporation LP the user typed in (ESI cannot read corporation LP). */
export async function getCorpLPBalances(): Promise<CorpLPBalances> {
  const res = await apiFetch(`${BASE}/api/auth/lp/corp-balances`);
  return handleResponse<CorpLPBalances>(res);
}

/** Sets one corp LP balance; 0 removes it. Returns every entry. */
export async function setCorpLPBalance(holderCorporationID: number, corporationID: number, loyaltyPoints: number): Promise<CorpLPEntry[]> {
  const res = await apiFetch(`${BASE}/api/auth/lp/corp-balances`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ holder_corporation_id: holderCorporationID, corporation_id: corporationID, loyalty_points: loyaltyPoints }),
  });
  const body = await handleResponse<{ entries: CorpLPEntry[] }>(res);
  return body.entries ?? [];
}

// ── Automatic step tracking from EVE industry jobs ──────────────────────

export async function syncIndustryTracking(force = false): Promise<{ fetched: boolean; synced_at: string; errors: string }> {
  const res = await apiFetch(`${BASE}/api/auth/industry/tracking/sync`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ force }),
  });
  return handleResponse(res);
}

export async function getIndustryProjectTracking(projectID: number): Promise<IndustryProjectTracking> {
  const res = await apiFetch(`${BASE}/api/auth/industry/projects/${projectID}/tracking`);
  const data = await handleResponse<IndustryProjectTracking>(res);
  return {
    ...data,
    tasks: Array.isArray(data.tasks) ? data.tasks.map((t) => ({ ...t, jobs: Array.isArray(t.jobs) ? t.jobs : [] })) : [],
    unmatched: Array.isArray(data.unmatched) ? data.unmatched : [],
  };
}

/** Pin an EVE job to a step; taskID 0 marks it as belonging to no step. */
export async function linkIndustryTrackingJob(jobID: number, taskID: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/industry/tracking/link`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ job_id: jobID, task_id: taskID }),
  });
  await handleResponse(res);
}

/** Drop the user's correction for a job so it is matched automatically again. */
export async function resetIndustryTrackingJob(jobID: number): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/industry/tracking/reset`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ job_id: jobID }),
  });
  await handleResponse(res);
}

export async function setIndustryTaskTracking(taskIDs: number[], mode: IndustryTrackingMode): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/industry/tracking/mode`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ task_ids: taskIDs, mode }),
  });
  await handleResponse(res);
}

// --- Capital review & advisor ---

export async function getCapitalReview(
  scope: number | "all",
  hurdlePctDay?: number,
): Promise<import("./types").CapitalReviewResponse> {
  const params = new URLSearchParams();
  if (scope === "all") params.set("scope", "all");
  else params.set("character_id", String(scope));
  if (hurdlePctDay && hurdlePctDay > 0) params.set("hurdle_pct_day", String(hurdlePctDay));
  const res = await apiFetch(`${BASE}/api/auth/capital/review?${params.toString()}`);
  return handleResponse<import("./types").CapitalReviewResponse>(res);
}

/**
 * Runs one advisor turn. Tool events arrive as the model asks for data; the
 * promise resolves with the final answer.
 */
export async function advisorChat(
  req: import("./types").AdvisorChatRequest,
  onTool: (ev: import("./types").AdvisorToolEvent) => void,
  signal?: AbortSignal,
): Promise<import("./types").AdvisorAnswer> {
  const res = await apiFetch(`${BASE}/api/auth/advisor/chat`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req),
    signal,
  });
  if (!res.ok) {
    let msg = "Advisor request failed";
    try {
      const err = await res.json();
      msg = err.error || err.message || msg;
    } catch {
      // not JSON
    }
    throw new Error(msg);
  }
  if (!res.body) throw new Error("Response body is null");
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let answer: import("./types").AdvisorAnswer | null = null;
  const handle = (line: string) => {
    if (!line.trim()) return;
    const msg = JSON.parse(line) as
      | import("./types").AdvisorToolEvent
      | import("./types").AdvisorAnswer
      | { type: "error"; message: string };
    if (msg.type === "tool") onTool(msg);
    else if (msg.type === "answer") answer = msg;
    else if (msg.type === "error") throw new Error(msg.message);
  };
  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    const lines = buffer.split("\n");
    buffer = lines.pop() ?? "";
    lines.forEach(handle);
  }
  buffer += decoder.decode();
  handle(buffer);
  if (!answer) throw new Error("The advisor ended without an answer");
  return answer;
}

export async function listAccessTokens(): Promise<AccessToken[]> {
  const res = await apiFetch(`${BASE}/api/auth/access-tokens`);
  const data = await handleResponse<{ tokens: AccessToken[] }>(res);
  return Array.isArray(data.tokens) ? data.tokens : [];
}

/** Providers this user has an API key stored for on the server (never the keys). */
export async function listAIProviderKeys(): Promise<string[]> {
  const res = await apiFetch(`${BASE}/api/auth/ai-keys`);
  const data = await handleResponse<{ providers: string[] }>(res);
  return Array.isArray(data.providers) ? data.providers : [];
}

/** Stores an AI provider API key on the server; an empty key removes it. */
export async function saveAIProviderKey(provider: string, apiKey: string): Promise<string[]> {
  const res = await apiFetch(`${BASE}/api/auth/ai-keys`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ provider, api_key: apiKey }),
  });
  const data = await handleResponse<{ providers: string[] }>(res);
  return Array.isArray(data.providers) ? data.providers : [];
}

/** Starts creating an access token. The server makes the token only after an
 *  EVE sign-in at the returned URL confirms it; collect it with
 *  takePendingAccessToken. */
export async function startAccessTokenCreation(name: string, desktop: boolean): Promise<{ confirm_url: string }> {
  const res = await apiFetch(`${BASE}/api/auth/access-tokens`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, desktop }),
  });
  return handleResponse<{ confirm_url: string }>(res);
}

/** Collects a token whose creation was confirmed, once; ready is false until then. */
export async function takePendingAccessToken(): Promise<{ ready: boolean; token?: AccessToken; secret?: string }> {
  const res = await apiFetch(`${BASE}/api/auth/access-tokens/pending`);
  return handleResponse<{ ready: boolean; token?: AccessToken; secret?: string }>(res);
}

export async function deleteAccessToken(id: string): Promise<void> {
  const res = await apiFetch(`${BASE}/api/auth/access-tokens/${encodeURIComponent(id)}`, { method: "DELETE" });
  await handleResponse<{ ok: boolean }>(res);
}
