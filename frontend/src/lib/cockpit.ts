import type { ScanParams } from "./types";
import type { TranslationKey } from "./i18n";
import type { FontSize, ThemeMode } from "./useTheme";

export const COCKPIT_STORAGE_KEY = "eve-flipper-cockpit:v1";

export const MAIN_TAB_IDS = [
  "home",
  "today",
  "radius",
  "region",
  "contracts",
  "route",
  "station",
  "accumulate",
  "hauling",
  "news",
  "orders",
  "price_audit",
  "plex",
  "pi_factory",
  "industry",
  "trade_journal",
  "demand",
  "fw",
  "lp",
  // Promoted out of the character modal (see WORKSPACE_META below).
  "positions",
  "stockpiles",
  "jobs",
  "pi_planets",
  "transactions",
  "wallet",
  "risk",
  "optimizer",
  "edge",
  "income",
  "watchlist",
  "advisor",
] as const;

export type MainTabId = (typeof MAIN_TAB_IDS)[number];
export type CockpitDensity = "comfortable" | "compact" | "dense";
export type CockpitDensitySetting = CockpitDensity | "inherit";
export type CockpitStartupTab = MainTabId | "last";
export type CockpitColumnPreset = "auto" | "default" | "compact" | "trader" | "hauling" | "accounting";
export type CockpitFilterPreset = "manual" | "jita" | "low_capital" | "hauling" | "industry";
export type CockpitContextTask = "any" | "station" | "regional" | "route" | "industry" | "ledger" | "mission";
export type CockpitQuickAction =
  | "watchlist"
  | "history"
  | "itemIntel"
  | "missionControl"
  | "ledger"
  | "journal"
  | "dotlan"
  | "commandPalette"
  | "shortcuts";
export type CockpitProfilePresetID =
  | "station_trader"
  | "regional_hauler"
  | "industry_builder"
  | "ledger_accountant"
  | "new_player"
  | "power_user";

export interface CockpitTabLayout {
  density: CockpitDensitySetting;
  columnPreset: CockpitColumnPreset;
  filterPreset: CockpitFilterPreset;
  hiddenPanels: string[];
  columnState: Record<string, CockpitColumnState>;
}

export interface CockpitColumnState {
  order?: number;
  visible?: boolean;
  widthPx?: number;
  pinned?: boolean;
  frozen?: boolean;
}

export interface CockpitRoleContextRule {
  id: string;
  label: string;
  task: CockpitContextTask;
  routeMode: "any" | "fastest" | "safest" | "balanced" | "max_isk_hour";
  loadoutId: string;
  presetId: CockpitProfilePresetID | "";
  priority: number;
}

export interface CockpitPreferences {
  version: 1;
  name: string;
  density: CockpitDensity;
  startupTab: CockpitStartupTab;
  layoutLocked: boolean;
  adaptiveEnabled: boolean;
  contextHintsEnabled: boolean;
  tradingEdgeEnabled: boolean;
  dismissedAdaptiveSuggestions: string[];
  favoriteTemplates: string[];
  roleBindings: Record<string, CockpitRoleBinding>;
  mainTabOrder: MainTabId[];
  hiddenMainTabs: MainTabId[];
  quickActions: CockpitQuickAction[];
  tabLayouts: Record<MainTabId, CockpitTabLayout>;
  hiddenPanels: {
    advancedFilters: boolean;
    stationAiAssistant: boolean;
    helpButtons: boolean;
    quickActions: boolean;
    statusBar: boolean;
    tabActionBars: boolean;
  };
}

export interface CockpitRoleBinding {
  characterId: string;
  label: string;
  presetId: CockpitProfilePresetID | "";
  loadoutId: string;
  contextRules: CockpitRoleContextRule[];
}

export interface CockpitLoadout {
  id: string;
  name: string;
  preferences: CockpitPreferences;
  active: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface WorkspaceThemeSnapshot {
  mode: ThemeMode;
  fontSize: FontSize;
}

export interface WorkspaceSnapshot {
  kind: "eve-flipper-workspace";
  version: 1;
  exportedAt: string;
  app: "eve-flipper";
  cockpit: CockpitPreferences;
  scanParams: ScanParams;
  theme?: WorkspaceThemeSnapshot;
  privacy: {
    includesPrivateFields: false;
    excluded: string[];
  };
}

export interface WorkspaceLoadoutEntry {
  name: string;
  cockpit: CockpitPreferences;
  active?: boolean;
  sourceId?: string;
}

export interface WorkspaceLoadoutPack {
  kind: "eve-flipper-workspace-pack";
  version: 1;
  exportedAt: string;
  app: "eve-flipper";
  loadouts: WorkspaceLoadoutEntry[];
  scanParams?: ScanParams;
  theme?: WorkspaceThemeSnapshot;
  privacy: {
    includesPrivateFields: false;
    excluded: string[];
  };
}

export interface WorkspaceImportResult {
  kind: "single" | "pack";
  exportedAt: string;
  loadouts: WorkspaceLoadoutEntry[];
  scanParams?: ScanParams;
  theme?: WorkspaceThemeSnapshot;
  warnings: string[];
}


const WORKSPACE_PRIVACY_EXCLUDED = [
  "ESI tokens",
  "session cookies",
  "wallet history",
  "orders/assets",
  "journal trades",
  "private local database",
  "webhook keys",
];

export const COCKPIT_SHARE_PREFIX = "EFC1.";

/** modeLabelKey, when set, is the shorter name used inside a page's mode switch. */
export const MAIN_TAB_META: Record<
  MainTabId,
  { labelKey: TranslationKey; fallback: string; group: "scan" | "tools"; modeLabelKey?: TranslationKey }
> = {
  home: { labelKey: "tabHome", fallback: "Home", group: "tools" },
  today: { labelKey: "tabToday", fallback: "Checklist", group: "tools" },
  radius: { labelKey: "tabRadius", fallback: "Flipper", group: "scan", modeLabelKey: "modeRadius" },
  region: { labelKey: "tabRegion", fallback: "Regional Trade", group: "scan", modeLabelKey: "modeRegion" },
  contracts: { labelKey: "tabContracts", fallback: "Contracts", group: "scan", modeLabelKey: "modeContracts" },
  route: { labelKey: "tabRoute", fallback: "Route", group: "scan", modeLabelKey: "modeRoute" },
  station: { labelKey: "tabStation", fallback: "Station Trade", group: "tools", modeLabelKey: "modeStation" },
  accumulate: { labelKey: "tabAccumulate", fallback: "Accumulate", group: "scan" },
  hauling: { labelKey: "tabHauling", fallback: "Hauling", group: "scan" },
  news: { labelKey: "tabNews", fallback: "News", group: "tools" },
  orders: { labelKey: "tabOrders", fallback: "Orders", group: "tools" },
  price_audit: { labelKey: "tabPriceAudit", fallback: "Price Audit", group: "tools" },
  plex: { labelKey: "tabPlex", fallback: "PLEX", group: "tools" },
  pi_factory: { labelKey: "tabPIFactory", fallback: "PI Factory", group: "tools" },
  industry: { labelKey: "tabIndustry", fallback: "Industry", group: "tools" },
  trade_journal: { labelKey: "tabTradeJournal", fallback: "Trade Journal", group: "tools" },
  demand: { labelKey: "tabDemand", fallback: "War", group: "tools", modeLabelKey: "modeWar" },
  fw: { labelKey: "tabFWSupply", fallback: "FW Supply", group: "tools" },
  lp: { labelKey: "tabLPStore", fallback: "LP Store", group: "tools" },
  positions: { labelKey: "tabPositions", fallback: "Positions", group: "tools" },
  stockpiles: { labelKey: "tabStockpiles", fallback: "Stockpiles", group: "tools" },
  jobs: { labelKey: "tabJobs", fallback: "Jobs", group: "tools" },
  pi_planets: { labelKey: "tabPIPlanets", fallback: "Planets", group: "tools" },
  transactions: { labelKey: "tabTransactions", fallback: "Transactions", group: "tools" },
  wallet: { labelKey: "tabWallet", fallback: "Wallet", group: "tools" },
  risk: { labelKey: "tabRisk", fallback: "Risk", group: "tools" },
  optimizer: { labelKey: "tabOptimizer", fallback: "Optimizer", group: "tools" },
  edge: { labelKey: "tabEdge", fallback: "Edge", group: "tools" },
  income: { labelKey: "tabIncome", fallback: "ISK/h", group: "tools" },
  watchlist: { labelKey: "tabWatchlist", fallback: "Watchlist", group: "tools" },
  advisor: { labelKey: "tabAdvisor", fallback: "Advisor", group: "tools" },
};

/* ------------------------------------------------------------------
   Pages (UI overhaul, phase 3)

   The labelled sidebar lists pages, grouped under section headings. A page
   owns one or more tabs; when it owns several, they appear as one segmented
   control in the page header (never a second tab strip). "Workspace" is the
   historical name for a page and is kept in the identifiers so every
   existing setTab(...) call keeps working: the page is derived from the tab.

   MAIN_TAB_IDS is unchanged; this is a grouping over it.
   ------------------------------------------------------------------ */

export const WORKSPACE_IDS = [
  "home",
  "advisor",
  "find_trades",
  "orders",
  "watchlist",
  "fw_lp",
  "plex",
  "analysis",
  "ledger",
  "income",
  "risk",
  "positions",
  "industry",
  "planets",
  "intel",
] as const;
export type WorkspaceId = (typeof WORKSPACE_IDS)[number];

export type NavSectionId = "trade" | "money" | "assets" | "industry" | "intel";

export const NAV_SECTION_META: Record<NavSectionId, { labelKey: TranslationKey; fallback: string }> = {
  trade: { labelKey: "wsTrade", fallback: "Trade" },
  money: { labelKey: "navSecMoney", fallback: "Money" },
  assets: { labelKey: "wsAssets", fallback: "Assets" },
  industry: { labelKey: "wsIndustry", fallback: "Industry" },
  intel: { labelKey: "wsIntel", fallback: "Intel" },
};

export type NavIcon =
  | "House"
  | "Search"
  | "ListOrdered"
  | "Star"
  | "Swords"
  | "Gem"
  | "ChartLine"
  | "BookOpen"
  | "Gauge"
  | "ShieldAlert"
  | "Package"
  | "Factory"
  | "Globe"
  | "Radar"
  | "Sparkles";

export interface WorkspaceMeta {
  labelKey: TranslationKey;
  fallback: string;
  /** lucide-react icon name, resolved in components/shell/Sidebar.tsx */
  icon: NavIcon;
  /** Heading the page sits under; Home has none. */
  section: NavSectionId | null;
  /** The page's modes, in the order the segmented control shows them. */
  tabs: MainTabId[];
}

export const WORKSPACE_META: Record<WorkspaceId, WorkspaceMeta> = {
  home: { labelKey: "wsHome", fallback: "Home", icon: "House", section: null, tabs: ["home", "today"] },
  find_trades: {
    labelKey: "navFindTrades",
    fallback: "Find trades",
    icon: "Search",
    section: "trade",
    tabs: ["radius", "region", "station", "contracts", "accumulate", "hauling"],
  },
  orders: { labelKey: "tabOrders", fallback: "Orders", icon: "ListOrdered", section: "trade", tabs: ["orders"] },
  watchlist: { labelKey: "tabWatchlist", fallback: "Watchlist", icon: "Star", section: "trade", tabs: ["watchlist"] },
  fw_lp: { labelKey: "navFwLp", fallback: "LP & FW", icon: "Swords", section: "trade", tabs: ["lp", "fw"] },
  plex: { labelKey: "tabPlex", fallback: "PLEX", icon: "Gem", section: "trade", tabs: ["plex"] },
  analysis: { labelKey: "navAnalysis", fallback: "Analysis", icon: "ChartLine", section: "trade", tabs: ["optimizer", "edge"] },
  ledger: {
    labelKey: "navLedger",
    fallback: "Ledger",
    icon: "BookOpen",
    section: "money",
    tabs: ["trade_journal", "transactions", "wallet"],
  },
  income: { labelKey: "tabIncome", fallback: "ISK/h", icon: "Gauge", section: "money", tabs: ["income"] },
  risk: { labelKey: "tabRisk", fallback: "Risk", icon: "ShieldAlert", section: "money", tabs: ["risk"] },
  positions: {
    labelKey: "tabPositions",
    fallback: "Positions",
    icon: "Package",
    section: "assets",
    tabs: ["positions", "stockpiles", "price_audit"],
  },
  industry: { labelKey: "tabIndustry", fallback: "Industry", icon: "Factory", section: "industry", tabs: ["industry", "jobs"] },
  planets: { labelKey: "navPlanets", fallback: "Planets", icon: "Globe", section: "industry", tabs: ["pi_planets", "pi_factory"] },
  intel: { labelKey: "wsIntel", fallback: "Intel", icon: "Radar", section: "intel", tabs: ["route", "demand", "news"] },
  advisor: { labelKey: "tabAdvisor", fallback: "Advisor", icon: "Sparkles", section: "money", tabs: ["advisor"] },
};

/**
 * Tabs that read the shared character scope, and therefore show the scope
 * picker in the workspace tab strip. Orders and Trade Journal are excluded on
 * purpose — both carry their own multi-character filter, and two competing
 * character controls in one band would be worse than one.
 */
export const CHARACTER_SCOPED_TABS = new Set<MainTabId>([
  "positions",
  "advisor",
  "jobs",
  "pi_planets",
  "transactions",
  "wallet",
  "income",
  "risk",
  "optimizer",
]);

/**
 * The subset of the above whose data can also be owned by a corporation, and
 * which therefore offer the corporation entries in the scope picker. A
 * corporation is meaningless to PI planets, risk and the optimizer, so on
 * those tabs a stored corp selection falls back to all characters rather than
 * quietly showing something else than the pill claims.
 */
export const CORP_SCOPED_TABS = new Set<MainTabId>(["transactions"]);

/** Which workspace owns a tab. Every MainTabId appears in exactly one. */
export function workspaceForTab(tab: MainTabId): WorkspaceId {
  for (const ws of WORKSPACE_IDS) {
    if (WORKSPACE_META[ws].tabs.includes(tab)) return ws;
  }
  return "home";
}

/**
 * Tabs of a workspace that the user hasn't hidden, in their preferred order.
 * Returns [] when the whole workspace is hidden, so the rail can skip it.
 */
export function visibleTabsForWorkspace(
  preferences: CockpitPreferences,
  workspace: WorkspaceId,
): MainTabId[] {
  // Every tab, in the page's own order. Hiding and reordering tabs went with
  // the Main navigation settings page, so a stored hiddenMainTabs no longer
  // applies here: nothing in the UI could bring a hidden tab back.
  void preferences;
  return [...WORKSPACE_META[workspace].tabs];
}

/** Workspaces that have at least one visible tab. */
export function visibleWorkspaces(preferences: CockpitPreferences): WorkspaceId[] {
  return WORKSPACE_IDS.filter((ws) => visibleTabsForWorkspace(preferences, ws).length > 0);
}

/**
 * Tabs whose React tree must stay mounted when you navigate away, because
 * they hold unsaved state that lives nowhere else.
 *
 * `industry` is here because IndustryTab's visual plan builder keeps
 * planDraftTasks/Jobs/Materials in local React state and does NOT persist
 * them until "Apply" is pressed — unmounting would silently discard an
 * in-progress plan. Every other tab either lifts its results into App.tsx
 * or restores them from local/sessionStorage.
 *
 * This is a temporary concession: phase 3 moves the Industry drafts into
 * persisted state, after which this set should be emptied.
 */
export const KEEP_ALIVE_TABS: ReadonlySet<MainTabId> = new Set<MainTabId>(["industry"]);

export const COCKPIT_QUICK_ACTIONS: CockpitQuickAction[] = [
  "watchlist",
  "history",
  "itemIntel",
  "missionControl",
  "ledger",
  "journal",
  "dotlan",
  "commandPalette",
  "shortcuts",
];

export const COCKPIT_COLUMN_PRESETS: CockpitColumnPreset[] = [
  "auto",
  "default",
  "compact",
  "trader",
  "hauling",
  "accounting",
];

export const COCKPIT_FILTER_PRESETS: CockpitFilterPreset[] = [
  "manual",
  "jita",
  "low_capital",
  "hauling",
  "industry",
];

export const COCKPIT_PROFILE_PRESET_IDS: CockpitProfilePresetID[] = [
  "station_trader",
  "regional_hauler",
  "industry_builder",
  "ledger_accountant",
  "new_player",
  "power_user",
];

function defaultTabLayout(): CockpitTabLayout {
  return {
    density: "inherit",
    columnPreset: "auto",
    filterPreset: "manual",
    hiddenPanels: [],
    columnState: {},
  };
}

function defaultTabLayouts(): Record<MainTabId, CockpitTabLayout> {
  return MAIN_TAB_IDS.reduce((acc, tab) => {
    acc[tab] = defaultTabLayout();
    return acc;
  }, {} as Record<MainTabId, CockpitTabLayout>);
}

export const defaultCockpitPreferences: CockpitPreferences = {
  version: 1,
  name: "Default cockpit",
  density: "comfortable",
  startupTab: "last",
  layoutLocked: false,
  adaptiveEnabled: true,
  contextHintsEnabled: true,
  tradingEdgeEnabled: true,
  dismissedAdaptiveSuggestions: [],
  favoriteTemplates: [],
  roleBindings: {},
  mainTabOrder: [...MAIN_TAB_IDS],
  hiddenMainTabs: [],
  quickActions: ["watchlist", "history", "itemIntel", "journal"],
  tabLayouts: defaultTabLayouts(),
  hiddenPanels: {
    advancedFilters: false,
    stationAiAssistant: false,
    helpButtons: false,
    quickActions: false,
    statusBar: false,
    tabActionBars: false,
  },
};

export function isMainTabId(value: unknown): value is MainTabId {
  return typeof value === "string" && (MAIN_TAB_IDS as readonly string[]).includes(value);
}

function uniqueKnownTabs(values: unknown): MainTabId[] {
  if (!Array.isArray(values)) return [];
  const result: MainTabId[] = [];
  for (const value of values) {
    if (isMainTabId(value) && !result.includes(value)) result.push(value);
  }
  return result;
}

function isCockpitDensity(value: unknown): value is CockpitDensity {
  return value === "comfortable" || value === "compact" || value === "dense";
}

function sanitizeDensity(value: unknown): CockpitDensity {
  return isCockpitDensity(value) ? value : "comfortable";
}

function sanitizeDensitySetting(value: unknown): CockpitDensitySetting {
  return value === "inherit" || isCockpitDensity(value) ? value : "inherit";
}

function sanitizeStartupTab(value: unknown): CockpitStartupTab {
  return value === "last" || isMainTabId(value) ? value : "last";
}

function sanitizeColumnPreset(value: unknown): CockpitColumnPreset {
  return typeof value === "string" && COCKPIT_COLUMN_PRESETS.includes(value as CockpitColumnPreset)
    ? value as CockpitColumnPreset
    : "auto";
}

function sanitizeFilterPreset(value: unknown): CockpitFilterPreset {
  return typeof value === "string" && COCKPIT_FILTER_PRESETS.includes(value as CockpitFilterPreset)
    ? value as CockpitFilterPreset
    : "manual";
}

function sanitizeQuickActions(value: unknown): CockpitQuickAction[] {
  if (!Array.isArray(value)) return [...defaultCockpitPreferences.quickActions];
  const result: CockpitQuickAction[] = [];
  for (const item of value) {
    if (
      typeof item === "string" &&
      COCKPIT_QUICK_ACTIONS.includes(item as CockpitQuickAction) &&
      !result.includes(item as CockpitQuickAction)
    ) {
      result.push(item as CockpitQuickAction);
    }
  }
  return result;
}

function sanitizeHiddenPanelList(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  const result: string[] = [];
  for (const item of value) {
    if (typeof item !== "string") continue;
    const clean = item.trim().slice(0, 40);
    if (clean && !result.includes(clean)) result.push(clean);
  }
  return result.slice(0, 40);
}

function sanitizeColumnState(value: unknown): Record<string, CockpitColumnState> {
  if (!value || typeof value !== "object" || Array.isArray(value)) return {};
  const out: Record<string, CockpitColumnState> = {};
  for (const [rawKey, rawValue] of Object.entries(value as Record<string, unknown>).slice(0, 160)) {
    const key = rawKey.trim().slice(0, 80);
    if (!key) continue;
    const rec = rawValue && typeof rawValue === "object" && !Array.isArray(rawValue)
      ? rawValue as Record<string, unknown>
      : {};
    const order = typeof rec.order === "number" && Number.isFinite(rec.order)
      ? Math.max(0, Math.min(1000, Math.round(rec.order)))
      : undefined;
    const widthPx = typeof rec.widthPx === "number" && Number.isFinite(rec.widthPx)
      ? Math.max(44, Math.min(520, Math.round(rec.widthPx)))
      : undefined;
    out[key] = {
      ...(order !== undefined ? { order } : {}),
      ...(typeof rec.visible === "boolean" ? { visible: rec.visible } : {}),
      ...(widthPx !== undefined ? { widthPx } : {}),
      ...(typeof rec.pinned === "boolean" ? { pinned: rec.pinned } : {}),
      ...(typeof rec.frozen === "boolean" ? { frozen: rec.frozen } : {}),
    };
  }
  return out;
}

function sanitizeStringList(value: unknown, maxItems = 80, maxLength = 80): string[] {
  if (!Array.isArray(value)) return [];
  const result: string[] = [];
  for (const item of value) {
    if (typeof item !== "string") continue;
    const clean = item.trim().slice(0, maxLength);
    if (clean && !result.includes(clean)) result.push(clean);
    if (result.length >= maxItems) break;
  }
  return result;
}

function sanitizeContextTask(value: unknown): CockpitContextTask {
  return value === "station" ||
    value === "regional" ||
    value === "route" ||
    value === "industry" ||
    value === "ledger" ||
    value === "mission" ||
    value === "any"
    ? value
    : "any";
}

function sanitizeRouteMode(value: unknown): CockpitRoleContextRule["routeMode"] {
  return value === "fastest" ||
    value === "safest" ||
    value === "balanced" ||
    value === "max_isk_hour" ||
    value === "any"
    ? value
    : "any";
}

function sanitizePresetID(value: unknown): CockpitProfilePresetID | "" {
  if (typeof value !== "string") return "";
  return COCKPIT_PROFILE_PRESET_IDS.includes(value as CockpitProfilePresetID)
    ? value as CockpitProfilePresetID
    : "";
}

function sanitizeContextRules(value: unknown): CockpitRoleContextRule[] {
  if (!Array.isArray(value)) return [];
  return value.slice(0, 30).map((item, index) => {
    const rec = item && typeof item === "object" && !Array.isArray(item)
      ? item as Record<string, unknown>
      : {};
    const task = sanitizeContextTask(rec.task);
    const loadoutId = typeof rec.loadoutId === "string" ? rec.loadoutId.trim().slice(0, 80) : "";
    const presetId = sanitizePresetID(rec.presetId);
    return {
      id: typeof rec.id === "string" && rec.id.trim()
        ? rec.id.trim().slice(0, 80)
        : `context-${task}-${index}`,
      label: typeof rec.label === "string" && rec.label.trim()
        ? rec.label.trim().slice(0, 100)
        : `${task} cockpit`,
      task,
      routeMode: sanitizeRouteMode(rec.routeMode),
      loadoutId,
      presetId,
      priority: typeof rec.priority === "number" && Number.isFinite(rec.priority)
        ? Math.max(0, Math.min(100, Math.round(rec.priority)))
        : 50,
    };
  }).filter((rule) => rule.loadoutId || rule.presetId);
}

function sanitizeRoleBindings(value: unknown): Record<string, CockpitRoleBinding> {
  if (!value || typeof value !== "object" || Array.isArray(value)) return {};
  const out: Record<string, CockpitRoleBinding> = {};
  for (const [rawKey, rawValue] of Object.entries(value as Record<string, unknown>).slice(0, 40)) {
    const rec = rawValue && typeof rawValue === "object" && !Array.isArray(rawValue)
      ? rawValue as Record<string, unknown>
      : {};
    const characterId = (typeof rec.characterId === "string" ? rec.characterId : rawKey).trim().slice(0, 32);
    if (!characterId) continue;
    out[characterId] = {
      characterId,
      label: typeof rec.label === "string" ? rec.label.trim().slice(0, 80) : "",
      presetId: sanitizePresetID(rec.presetId),
      loadoutId: typeof rec.loadoutId === "string" ? rec.loadoutId.trim().slice(0, 80) : "",
      contextRules: sanitizeContextRules(rec.contextRules),
    };
  }
  return out;
}

function sanitizeTabLayout(value: unknown): CockpitTabLayout {
  const rec = value && typeof value === "object" ? value as Record<string, unknown> : {};
  return {
    density: sanitizeDensitySetting(rec.density),
    columnPreset: sanitizeColumnPreset(rec.columnPreset),
    filterPreset: sanitizeFilterPreset(rec.filterPreset),
    hiddenPanels: sanitizeHiddenPanelList(rec.hiddenPanels),
    columnState: sanitizeColumnState(rec.columnState),
  };
}

function sanitizeTabLayouts(value: unknown): Record<MainTabId, CockpitTabLayout> {
  const rec = value && typeof value === "object" ? value as Record<string, unknown> : {};
  return MAIN_TAB_IDS.reduce((acc, tab) => {
    acc[tab] = sanitizeTabLayout(rec[tab]);
    return acc;
  }, {} as Record<MainTabId, CockpitTabLayout>);
}

/**
 * Fold the tabs a stored preference doesn't know about into the order it does.
 *
 * Appending them to the end of the flat list is the obvious thing and it is
 * wrong: `visibleTabsForWorkspace` orders a workspace's strip by this list, so
 * a returning user whose stored order predates the IA rewrite would open Assets
 * and find Price Audit first and the new Positions tab shoved in behind it —
 * an order nobody designed.
 *
 * So merge per workspace instead. Walk each workspace's canonical tab list; a
 * tab the user has never seen is emitted at its designed slot, and the slots
 * that belong to tabs they already had are filled from their stored order. New
 * tabs land where the IA puts them, deliberate reordering of the old ones
 * survives, and the flat list comes out grouped by workspace.
 */
function mergeTabOrder(stored: MainTabId[]): MainTabId[] {
  const merged: MainTabId[] = [];
  for (const ws of WORKSPACE_IDS) {
    const canonical = WORKSPACE_META[ws].tabs;
    const known = stored.filter((tab) => canonical.includes(tab));
    let next = 0;
    for (const tab of canonical) {
      merged.push(stored.includes(tab) ? known[next++] : tab);
    }
  }
  return merged;
}

export function sanitizeCockpitPreferences(value: unknown): CockpitPreferences {
  const rec = value && typeof value === "object" ? value as Record<string, unknown> : {};
  const hidden = uniqueKnownTabs(rec.hiddenMainTabs);
  const order = uniqueKnownTabs(rec.mainTabOrder);
  const fullOrder = mergeTabOrder(order);
  const allHidden = MAIN_TAB_IDS.every((tab) => hidden.includes(tab));
  const panels = rec.hiddenPanels && typeof rec.hiddenPanels === "object"
    ? rec.hiddenPanels as Record<string, unknown>
    : {};

  return {
    version: 1,
    name: typeof rec.name === "string" && rec.name.trim() ? rec.name.trim() : defaultCockpitPreferences.name,
    density: sanitizeDensity(rec.density),
    startupTab: sanitizeStartupTab(rec.startupTab),
    layoutLocked: Boolean(rec.layoutLocked),
    adaptiveEnabled: rec.adaptiveEnabled !== false,
    contextHintsEnabled: rec.contextHintsEnabled !== false,
    tradingEdgeEnabled: rec.tradingEdgeEnabled !== false,
    dismissedAdaptiveSuggestions: sanitizeStringList(rec.dismissedAdaptiveSuggestions, 100, 100),
    favoriteTemplates: sanitizeStringList(rec.favoriteTemplates, 100, 80),
    roleBindings: sanitizeRoleBindings(rec.roleBindings),
    mainTabOrder: fullOrder,
    hiddenMainTabs: allHidden ? [] : hidden,
    quickActions: sanitizeQuickActions(rec.quickActions),
    tabLayouts: sanitizeTabLayouts(rec.tabLayouts),
    hiddenPanels: {
      advancedFilters: Boolean(panels.advancedFilters),
      stationAiAssistant: Boolean(panels.stationAiAssistant),
      helpButtons: Boolean(panels.helpButtons),
      quickActions: Boolean(panels.quickActions),
      statusBar: Boolean(panels.statusBar),
      tabActionBars: Boolean(panels.tabActionBars),
    },
  };
}

export function loadCockpitPreferences(): CockpitPreferences {
  try {
    const raw = localStorage.getItem(COCKPIT_STORAGE_KEY);
    return raw ? sanitizeCockpitPreferences(JSON.parse(raw)) : defaultCockpitPreferences;
  } catch {
    return defaultCockpitPreferences;
  }
}

export function saveCockpitPreferences(preferences: CockpitPreferences): void {
  try {
    localStorage.setItem(COCKPIT_STORAGE_KEY, JSON.stringify(sanitizeCockpitPreferences(preferences)));
  } catch {
    // Ignore localStorage quota/access failures.
  }
}

export function getVisibleMainTabs(preferences: CockpitPreferences): MainTabId[] {
  const prefs = sanitizeCockpitPreferences(preferences);
  const tabs = prefs.mainTabOrder.filter((tab) => !prefs.hiddenMainTabs.includes(tab));
  return tabs.length > 0 ? tabs : [...MAIN_TAB_IDS];
}

export function getCockpitTabLayout(preferences: CockpitPreferences, tab: MainTabId): CockpitTabLayout {
  const prefs = sanitizeCockpitPreferences(preferences);
  return prefs.tabLayouts[tab] ?? defaultTabLayout();
}

export function getEffectiveCockpitDensity(preferences: CockpitPreferences, tab: MainTabId): CockpitDensity {
  const prefs = sanitizeCockpitPreferences(preferences);
  const layout = prefs.tabLayouts[tab];
  return layout && layout.density !== "inherit" ? layout.density : prefs.density;
}

export function isCockpitQuickActionVisible(preferences: CockpitPreferences, action: CockpitQuickAction): boolean {
  const prefs = sanitizeCockpitPreferences(preferences);
  return !prefs.hiddenPanels.quickActions && prefs.quickActions.includes(action);
}

export function buildWorkspaceSnapshot(
  cockpit: CockpitPreferences,
  scanParams: ScanParams,
  theme?: WorkspaceThemeSnapshot,
): WorkspaceSnapshot {
  return {
    kind: "eve-flipper-workspace",
    version: 1,
    exportedAt: new Date().toISOString(),
    app: "eve-flipper",
    cockpit: sanitizeCockpitPreferences(cockpit),
    scanParams,
    theme: sanitizeWorkspaceTheme(theme),
    privacy: {
      includesPrivateFields: false,
      excluded: WORKSPACE_PRIVACY_EXCLUDED,
    },
  };
}

export function buildWorkspacePack(
  loadouts: CockpitLoadout[],
  activeLoadoutID: string,
  fallbackCockpit: CockpitPreferences,
  scanParams: ScanParams,
  theme?: WorkspaceThemeSnapshot,
): WorkspaceLoadoutPack {
  const rows = loadouts.length > 0
    ? loadouts
    : [{ id: "default", name: fallbackCockpit.name, preferences: fallbackCockpit, active: true }];
  const resolvedActiveID = activeLoadoutID || rows.find((loadout) => loadout.active)?.id || rows[0]?.id || "default";
  const exportedAt = new Date().toISOString();
  return {
    kind: "eve-flipper-workspace-pack",
    version: 1,
    exportedAt,
    app: "eve-flipper",
    loadouts: rows.map((loadout, index) => {
      const cockpit = sanitizeCockpitPreferences(loadout.preferences);
      return {
        name: loadout.name || cockpit.name || `Loadout ${index + 1}`,
        cockpit,
        active: loadout.id === resolvedActiveID,
      };
    }),
    scanParams,
    theme: sanitizeWorkspaceTheme(theme),
    privacy: {
      includesPrivateFields: false,
      excluded: WORKSPACE_PRIVACY_EXCLUDED,
    },
  };
}

function sanitizeWorkspaceTheme(value: unknown): WorkspaceThemeSnapshot | undefined {
  if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
  const rec = value as Record<string, unknown>;
  const mode = rec.mode === "light" || rec.mode === "dark" || rec.mode === "auto" ? rec.mode : undefined;
  const fontSize = rec.fontSize === "xs" || rec.fontSize === "sm" || rec.fontSize === "md" || rec.fontSize === "lg" || rec.fontSize === "xl"
    ? rec.fontSize
    : undefined;
  // Older exports also carry palette/customPalettes; those are ignored now.
  if (!mode || !fontSize) return undefined;
  return { mode, fontSize };
}

function parseScanParams(value: unknown): ScanParams | undefined {
  if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
  return value as ScanParams;
}

function bytesToBase64Url(bytes: Uint8Array): string {
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

function base64UrlToBytes(input: string): Uint8Array {
  const clean = input.trim().replace(/^EFC1\./, "").replace(/-/g, "+").replace(/_/g, "/");
  const padded = clean.padEnd(clean.length + ((4 - (clean.length % 4)) % 4), "=");
  const binary = atob(padded);
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) {
    bytes[index] = binary.charCodeAt(index);
  }
  return bytes;
}

export function buildShareableCockpitCode(snapshot: WorkspaceSnapshot | WorkspaceLoadoutPack): string {
  const json = JSON.stringify(snapshot);
  const bytes = new TextEncoder().encode(json);
  return `${COCKPIT_SHARE_PREFIX}${bytesToBase64Url(bytes)}`;
}

export function parseShareableCockpitCode(code: string): WorkspaceImportResult {
  const json = new TextDecoder().decode(base64UrlToBytes(code));
  return parseWorkspaceImport(json);
}

export function parseWorkspaceText(raw: string): WorkspaceImportResult {
  const trimmed = raw.trim();
  return trimmed.startsWith(COCKPIT_SHARE_PREFIX)
    ? parseShareableCockpitCode(trimmed)
    : parseWorkspaceImport(trimmed);
}

function importPrivacyWarnings(value: unknown): string[] {
  const warnings: string[] = [];
  const rec = value && typeof value === "object" ? value as Record<string, unknown> : {};
  const privacy = rec.privacy && typeof rec.privacy === "object" ? rec.privacy as Record<string, unknown> : {};
  if (privacy.includesPrivateFields === true) {
    warnings.push("This workspace claims to include private fields. Review the JSON before installing.");
  }
  return warnings;
}

function normalizeImportedLoadouts(values: unknown): WorkspaceLoadoutEntry[] {
  if (!Array.isArray(values) || values.length === 0) {
    throw new Error("Workspace pack has no loadouts");
  }
  if (values.length > 50) {
    throw new Error("Workspace pack has too many loadouts");
  }
  const usedNames = new Map<string, number>();
  return values.map((value, index) => {
    const rec = value && typeof value === "object" ? value as Record<string, unknown> : {};
    const cockpit = sanitizeCockpitPreferences(rec.cockpit);
    const rawName = typeof rec.name === "string" && rec.name.trim()
      ? rec.name.trim()
      : cockpit.name || `Imported loadout ${index + 1}`;
    const seen = usedNames.get(rawName) ?? 0;
    usedNames.set(rawName, seen + 1);
    const name = seen > 0 ? `${rawName} ${seen + 1}` : rawName;
    return {
      name,
      cockpit: sanitizeCockpitPreferences({ ...cockpit, name }),
      active: Boolean(rec.active),
      sourceId: typeof rec.sourceId === "string" ? rec.sourceId : undefined,
    };
  });
}

export function parseWorkspaceImport(raw: string): WorkspaceImportResult {
  const parsed = JSON.parse(raw) as Record<string, unknown>;
  if (parsed.kind === "eve-flipper-workspace" && parsed.version === 1) {
    const scanParams = parseScanParams(parsed.scanParams);
    const warnings = importPrivacyWarnings(parsed);
    if (!scanParams) {
      warnings.push("This workspace has no scan params; only the interface layout will be installed.");
    }
    const cockpit = sanitizeCockpitPreferences(parsed.cockpit);
    return {
      kind: "single",
      exportedAt: typeof parsed.exportedAt === "string" ? parsed.exportedAt : new Date().toISOString(),
      loadouts: [{ name: cockpit.name || "Imported loadout", cockpit, active: true }],
      scanParams,
      theme: sanitizeWorkspaceTheme(parsed.theme),
      warnings,
    };
  }

  if (parsed.kind === "eve-flipper-workspace-pack" && parsed.version === 1) {
    const warnings = importPrivacyWarnings(parsed);
    const scanParams = parseScanParams(parsed.scanParams);
    if (!scanParams) {
      warnings.push("This workspace pack has no scan params; only loadouts will be installed.");
    }
    const loadouts = normalizeImportedLoadouts(parsed.loadouts);
    if (!loadouts.some((loadout) => loadout.active)) {
      loadouts[0] = { ...loadouts[0], active: true };
    }
    return {
      kind: "pack",
      exportedAt: typeof parsed.exportedAt === "string" ? parsed.exportedAt : new Date().toISOString(),
      loadouts,
      scanParams,
      theme: sanitizeWorkspaceTheme(parsed.theme),
      warnings,
    };
  }

  throw new Error("Unsupported workspace loadout or pack");
}

export function parseWorkspaceSnapshot(raw: string): WorkspaceSnapshot {
  const parsed = parseWorkspaceImport(raw);
  const first = parsed.loadouts[0];
  if (!first || !parsed.scanParams) {
    throw new Error("Workspace loadout has no scan params");
  }
  return {
    kind: "eve-flipper-workspace",
    version: 1,
    exportedAt: parsed.exportedAt,
    app: "eve-flipper",
    cockpit: first.cockpit,
    scanParams: parsed.scanParams,
    theme: parsed.theme,
    privacy: {
      includesPrivateFields: false,
      excluded: WORKSPACE_PRIVACY_EXCLUDED,
    },
  };
}
