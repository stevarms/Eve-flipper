import { useMemo, useState } from "react";
import type { ReactNode } from "react";
import {
  buildShareableCockpitCode,
  buildWorkspacePack,
  buildWorkspaceSnapshot,
  COCKPIT_COLUMN_PRESETS,
  COCKPIT_FILTER_PRESETS,
  COCKPIT_QUICK_ACTIONS,
  defaultCockpitPreferences,
  getCockpitTabLayout,
  getVisibleMainTabs,
  MAIN_TAB_IDS,
  MAIN_TAB_META,
  parseWorkspaceText,
  sanitizeCockpitPreferences,
  type CockpitDensity,
  type CockpitColumnPreset,
  type CockpitFilterPreset,
  type CockpitLoadout,
  type CockpitPreferences,
  type CockpitQuickAction,
  type MainTabId,
  type WorkspaceImportResult,
  type WorkspaceThemeSnapshot,
} from "@/lib/cockpit";
import type { ScanParams } from "@/lib/types";
import { useI18n } from "@/lib/i18n";
import { useTheme } from "@/lib/useTheme";
import { cockpitInterfacePages, type InterfacePage } from "@/lib/cockpitInterfacePages";

interface CockpitInterfaceTabProps {
  preferences: CockpitPreferences;
  loadouts: CockpitLoadout[];
  activeLoadoutID: string;
  syncStatus: "local" | "loading" | "saved" | "saving" | "error";
  onChange: (preferences: CockpitPreferences) => void;
  onActivateLoadout: (loadoutID: string) => Promise<void>;
  onCreateLoadout: (name: string, source?: CockpitPreferences, activate?: boolean) => Promise<void>;
  onDuplicateLoadout: (loadoutID: string) => Promise<void>;
  onDeleteLoadout: (loadoutID: string) => Promise<void>;
  scanParams: ScanParams;
  onScanParamsChange: (params: ScanParams) => void;
  page?: InterfacePage;
  onPageChange?: (page: InterfacePage) => void;
  /** Render these pages stacked (a settings section) instead of one page. */
  pages?: InterfacePage[];
  hideSidebar?: boolean;
}

function Panel({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="border border-eve-border/70 bg-eve-panel/70 rounded-sm">
      <div className="px-3 py-2 border-b border-eve-border/60 text-[11px] text-eve-accent font-semibold">
        {title}
      </div>
      <div className="p-3 space-y-3">{children}</div>
    </section>
  );
}

function ToggleRow({
  title,
  description,
  checked,
  onChange,
}: {
  title: string;
  description: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <label className="flex items-center justify-between gap-4 border border-eve-border/60 bg-eve-dark/35 rounded-sm px-3 py-2 cursor-pointer">
      <span>
        <span className="block text-sm text-eve-text">{title}</span>
        <span className="block text-xs text-eve-dim mt-0.5">{description}</span>
      </span>
      <input
        type="checkbox"
        checked={checked}
        onChange={(event) => onChange(event.target.checked)}
        className="accent-eve-accent"
      />
    </label>
  );
}

function FieldGrid({ children }: { children: ReactNode }) {
  return <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">{children}</div>;
}

function NumberField({
  label,
  value,
  onChange,
  min,
  max,
  step = 1,
  hint,
}: {
  label: string;
  value: number | undefined;
  onChange: (value: number) => void;
  min?: number;
  max?: number;
  step?: number;
  hint?: string;
}) {
  return (
    <label className="block border border-eve-border/60 bg-eve-dark/35 rounded-sm p-3">
      <span className="block text-[10px] text-eve-dim">{label}</span>
      <input
        type="number"
        value={Number.isFinite(value) ? value : 0}
        min={min}
        max={max}
        step={step}
        onChange={(event) => onChange(Number(event.target.value))}
        className="mt-2 w-full px-2 py-1.5 bg-eve-input border border-eve-border rounded-sm text-sm text-eve-text"
      />
      {hint && <span className="block mt-1 text-[11px] text-eve-dim">{hint}</span>}
    </label>
  );
}

function TextField({
  label,
  value,
  onChange,
  placeholder,
  hint,
}: {
  label: string;
  value: string | undefined;
  onChange: (value: string) => void;
  placeholder?: string;
  hint?: string;
}) {
  return (
    <label className="block border border-eve-border/60 bg-eve-dark/35 rounded-sm p-3">
      <span className="block text-[10px] text-eve-dim">{label}</span>
      <input
        value={value ?? ""}
        placeholder={placeholder}
        onChange={(event) => onChange(event.target.value)}
        className="mt-2 w-full px-2 py-1.5 bg-eve-input border border-eve-border rounded-sm text-sm text-eve-text"
      />
      {hint && <span className="block mt-1 text-[11px] text-eve-dim">{hint}</span>}
    </label>
  );
}

function SelectField({
  label,
  value,
  options,
  onChange,
  hint,
}: {
  label: string;
  value: string | undefined;
  options: { value: string; label: string }[];
  onChange: (value: string) => void;
  hint?: string;
}) {
  return (
    <label className="block border border-eve-border/60 bg-eve-dark/35 rounded-sm p-3">
      <span className="block text-[10px] text-eve-dim">{label}</span>
      <select
        value={value ?? options[0]?.value ?? ""}
        onChange={(event) => onChange(event.target.value)}
        className="mt-2 w-full px-2 py-1.5 bg-eve-input border border-eve-border rounded-sm text-sm text-eve-text"
      >
        {options.map((option) => (
          <option key={option.value} value={option.value}>{option.label}</option>
        ))}
      </select>
      {hint && <span className="block mt-1 text-[11px] text-eve-dim">{hint}</span>}
    </label>
  );
}

function CompactSelect({
  value,
  options,
  onChange,
  ariaLabel,
}: {
  value: string | undefined;
  options: { value: string; label: string }[];
  onChange: (value: string) => void;
  ariaLabel: string;
}) {
  return (
    <select
      aria-label={ariaLabel}
      value={value ?? options[0]?.value ?? ""}
      onChange={(event) => onChange(event.target.value)}
      className="h-8 w-full min-w-0 rounded-sm border border-eve-border bg-eve-input px-2 text-xs text-eve-text outline-none transition-colors focus:border-eve-accent/60"
    >
      {options.map((option) => (
        <option key={option.value} value={option.value}>{option.label}</option>
      ))}
    </select>
  );
}

function densityLabel(density: CockpitDensity): string {
  if (density === "dense") return "Dense";
  if (density === "compact") return "Compact";
  return "Comfortable";
}

const columnPresetLabels: Record<CockpitColumnPreset, string> = {
  auto: "Auto",
  default: "Default table",
  compact: "Compact scan",
  trader: "Trader desk",
  hauling: "Hauling route",
  accounting: "Ledger / accounting",
};

const filterPresetLabels: Record<CockpitFilterPreset, string> = {
  manual: "Manual / current",
  jita: "Jita station",
  low_capital: "Low capital",
  hauling: "Hauling",
  industry: "Industry",
};

const quickActionLabels: Record<CockpitQuickAction, { label: string; description: string }> = {
  watchlist: { label: "Watchlist", description: "Top-bar market alert list." },
  history: { label: "History", description: "Open scan and saved result history." },
  itemIntel: { label: "Item Intel", description: "Open personal item intelligence." },
  missionControl: { label: "Mission Control", description: "Jump to execution planning workflow; rows still open their own trade plan." },
  ledger: { label: "Ledger", description: "Open the character ledger / cashflow dashboard." },
  journal: { label: "Trade Journal", description: "Open saved Mission Control plans and paper/live trade tracking." },
  dotlan: { label: "DOTLAN", description: "Open DOTLAN route tools from the top bar." },
  commandPalette: { label: "Command palette", description: "Expose Ctrl+K as a visible action." },
  shortcuts: { label: "Shortcuts", description: "Open keyboard shortcut reference." },
};

function filterPresetPatch(tab: MainTabId, preset: CockpitFilterPreset): Partial<ScanParams> {
  if (preset === "jita") {
    return {
      system_name: "Jita",
      target_market_system: "Jita",
      min_margin: tab === "station" ? 2 : 5,
      min_daily_volume: 20,
      max_dos: 30,
    };
  }
  if (preset === "low_capital") {
    return {
      max_investment: 1_000_000_000,
      min_item_profit: 500_000,
      min_margin: 8,
      min_daily_volume: 5,
      cargo_capacity: 10_000,
    };
  }
  if (preset === "hauling") {
    return {
      sell_order_mode: true,
      min_margin: 10,
      cargo_capacity: 50_000,
      route_cargo_capacity: 50_000,
      route_mode: "balanced",
      route_min_isk_per_jump: 1_000_000,
      shipping_cost_per_m3_jump: 0,
      regional_diagnostic_mode: false,
    };
  }
  if (preset === "industry") {
    return {
      include_structures: true,
      min_margin: 8,
      min_daily_volume: 3,
      avg_price_period: 30,
      max_dos: 45,
    };
  }
  return {};
}

export function CockpitInterfaceTab({
  preferences,
  loadouts,
  activeLoadoutID,
  syncStatus,
  onChange,
  onActivateLoadout,
  onCreateLoadout,
  onDuplicateLoadout,
  onDeleteLoadout,
  scanParams,
  onScanParamsChange,
  page,
  onPageChange,
  pages,
  hideSidebar = false,
}: CockpitInterfaceTabProps) {
  const { t } = useI18n();
  const theme = useTheme();
  const [internalPage, setInternalPage] = useState<InterfacePage>("overview");
  const activePage = page ?? internalPage;
  const setActivePage = onPageChange ?? setInternalPage;
  const show = (p: InterfacePage) => (pages ? pages.includes(p) : activePage === p);
  const [exportText, setExportText] = useState("");
  const [importText, setImportText] = useState("");
  const [importPreview, setImportPreview] = useState<WorkspaceImportResult | null>(null);
  const [applyImportedScanParams, setApplyImportedScanParams] = useState(true);
  const [status, setStatus] = useState("");
  const [newLoadoutName, setNewLoadoutName] = useState("");
  const [loadoutBusy, setLoadoutBusy] = useState("");
  const prefs = useMemo(() => sanitizeCockpitPreferences(preferences), [preferences]);
  const visibleTabs = getVisibleMainTabs(prefs);
  const themeSnapshot = useMemo<WorkspaceThemeSnapshot>(() => ({
    mode: theme.mode,
    fontSize: theme.fontSize,
  }), [theme.mode, theme.fontSize]);
  const normalizedLoadouts = useMemo(() => {
    const rows = loadouts.length > 0
      ? loadouts
      : [{ id: "default", name: prefs.name, preferences: prefs, active: true }];
    const resolvedActiveID = activeLoadoutID || rows.find((loadout) => loadout.active)?.id || "default";
    return rows.map((loadout) => ({
      ...loadout,
      preferences: sanitizeCockpitPreferences(loadout.preferences),
      active: loadout.id === resolvedActiveID,
    }));
  }, [activeLoadoutID, loadouts, prefs]);
  const syncLabel = syncStatus === "saving"
    ? "Saving"
    : syncStatus === "loading"
      ? "Loading"
      : syncStatus === "saved"
        ? "Saved to DB"
        : syncStatus === "error"
          ? "Sync error"
          : "Local fallback";

  const update = (patch: Partial<CockpitPreferences>) => {
    if (prefs.layoutLocked && patch.layoutLocked !== false) {
      setStatus("Layout is locked. Unlock this loadout before changing cockpit layout.");
      return;
    }
    onChange(sanitizeCockpitPreferences({ ...prefs, ...patch }));
  };

  const resetCockpitToDefault = () => {
    if (prefs.layoutLocked) {
      setStatus("Layout is locked. Unlock this loadout before resetting cockpit.");
      return;
    }
    onChange(defaultCockpitPreferences);
    setStatus("Default cockpit restored.");
  };

  const setHiddenTab = (tab: MainTabId, hidden: boolean) => {
    const nextHidden = hidden
      ? [...prefs.hiddenMainTabs, tab]
      : prefs.hiddenMainTabs.filter((item) => item !== tab);
    update({ hiddenMainTabs: nextHidden });
  };

  const moveTab = (tab: MainTabId, delta: -1 | 1) => {
    const order = [...prefs.mainTabOrder];
    const index = order.indexOf(tab);
    const nextIndex = index + delta;
    if (index < 0 || nextIndex < 0 || nextIndex >= order.length) return;
    [order[index], order[nextIndex]] = [order[nextIndex], order[index]];
    update({ mainTabOrder: order });
  };

  const setPanelHidden = (key: keyof CockpitPreferences["hiddenPanels"], hidden: boolean) => {
    update({ hiddenPanels: { ...prefs.hiddenPanels, [key]: hidden } });
  };

  const setQuickAction = (action: CockpitQuickAction, visible: boolean) => {
    const next = visible
      ? [...prefs.quickActions, action]
      : prefs.quickActions.filter((item) => item !== action);
    update({ quickActions: COCKPIT_QUICK_ACTIONS.filter((item) => next.includes(item)) });
  };

  const updateTabLayout = (tab: MainTabId, patch: Partial<ReturnType<typeof getCockpitTabLayout>>) => {
    const current = getCockpitTabLayout(prefs, tab);
    update({
      tabLayouts: {
        ...prefs.tabLayouts,
        [tab]: {
          ...current,
          ...patch,
        },
      },
    });
  };

  const resetTabLayout = (tab: MainTabId) => {
    updateTabLayout(tab, defaultCockpitPreferences.tabLayouts[tab]);
  };

  const applyFilterPreset = (tab: MainTabId, preset: CockpitFilterPreset) => {
    updateTabLayout(tab, { filterPreset: preset });
    const patch = filterPresetPatch(tab, preset);
    if (Object.keys(patch).length > 0) {
      onScanParamsChange({ ...scanParams, ...patch });
    }
  };

  const setScanParam = <K extends keyof ScanParams>(key: K, value: ScanParams[K]) => {
    onScanParamsChange({ ...scanParams, [key]: value });
  };

  const runLoadoutAction = async (label: string, action: () => Promise<void>) => {
    setLoadoutBusy(label);
    setStatus("");
    try {
      await action();
      setStatus(`${label} complete.`);
    } catch (error) {
      setStatus(error instanceof Error ? error.message : `${label} failed.`);
    } finally {
      setLoadoutBusy("");
    }
  };

  const createLoadout = async () => {
    const name = newLoadoutName.trim() || `${prefs.name || "Cockpit"} copy`;
    await runLoadoutAction("Create loadout", async () => {
      await onCreateLoadout(name, prefs);
      setNewLoadoutName("");
    });
  };

  const writeExportText = async (text: string, copiedStatus: string, generatedStatus: string) => {
    setExportText(text);
    setStatus(generatedStatus);
    try {
      await navigator.clipboard?.writeText(text);
      setStatus(copiedStatus);
    } catch {
      // Clipboard may be unavailable in desktop/webview contexts.
    }
  };

  const generateActiveExport = async () => {
    const text = JSON.stringify(buildWorkspaceSnapshot(prefs, scanParams, themeSnapshot), null, 2);
    await writeExportText(text, "Active loadout export copied to clipboard.", "Active loadout export generated.");
  };

  const generatePackExport = async () => {
    const text = JSON.stringify(buildWorkspacePack(normalizedLoadouts, activeLoadoutID, prefs, scanParams, themeSnapshot), null, 2);
    await writeExportText(text, "Workspace pack copied to clipboard.", "Workspace pack generated.");
  };

  const generateShareCode = async () => {
    const code = buildShareableCockpitCode(buildWorkspaceSnapshot(prefs, scanParams, themeSnapshot));
    await writeExportText(code, "Share code copied to clipboard.", "Share code generated.");
  };

  const applyImportedTheme = (incomingTheme: WorkspaceImportResult["theme"]) => {
    if (!incomingTheme) return;
    theme.setMode(incomingTheme.mode);
    theme.setFontSize(incomingTheme.fontSize);
  };

  const previewImport = () => {
    try {
      const parsed = parseWorkspaceText(importText);
      setImportPreview(parsed);
      setStatus(`Valid ${parsed.kind === "pack" ? "workspace pack" : "workspace loadout"}: ${parsed.loadouts.length} loadout${parsed.loadouts.length === 1 ? "" : "s"}.`);
    } catch (error) {
      setImportPreview(null);
      setStatus(error instanceof Error ? error.message : "Invalid workspace loadout.");
    }
  };

  const installImport = async () => {
    try {
      const parsed = importPreview ?? parseWorkspaceText(importText);
      await runLoadoutAction("Install workspace pack", async () => {
        const activeIndex = parsed.loadouts.findIndex((loadout) => loadout.active);
        const fallbackActiveIndex = activeIndex >= 0 ? activeIndex : 0;
        for (let index = 0; index < parsed.loadouts.length; index += 1) {
          const loadout = parsed.loadouts[index];
          if (!loadout) continue;
          await onCreateLoadout(loadout.name, loadout.cockpit, index === fallbackActiveIndex);
        }
        if (parsed.scanParams && applyImportedScanParams) {
          onScanParamsChange(parsed.scanParams);
        }
        applyImportedTheme(parsed.theme);
        setImportPreview(parsed);
      });
    } catch (error) {
      setImportPreview(null);
      setStatus(error instanceof Error ? error.message : "Invalid workspace loadout.");
    }
  };

  const labelForTab = (id: MainTabId) => {
    const meta = MAIN_TAB_META[id];
    return t(meta.labelKey) || meta.fallback;
  };


  return (
    <div className={hideSidebar ? "min-h-full" : "grid grid-cols-[220px_minmax(0,1fr)] gap-4 min-h-full"}>
      {!hideSidebar && (
      <aside className="border border-eve-border/70 bg-eve-dark/45 rounded-sm overflow-hidden">
        <div className="px-3 py-2 border-b border-eve-border/60 text-[10px] text-eve-dim">
          Interface
        </div>
        <nav className="p-1.5 space-y-1">
          {cockpitInterfacePages.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => setActivePage(item.id)}
              className={`w-full text-left px-2.5 py-1.5 rounded-sm text-xs transition-colors ${
                activePage === item.id
                  ? "bg-eve-accent/15 text-eve-accent"
                  : "text-eve-dim hover:text-eve-text hover:bg-eve-panel/70"
              }`}
            >
              {item.label}
            </button>
          ))}
        </nav>
      </aside>
      )}

      <main className="min-w-0 space-y-4">
        {status && !show("share") && (
          <div className="border border-eve-border/60 bg-eve-dark/45 rounded-sm px-3 py-2 text-xs text-eve-dim">
            {status}
          </div>
        )}

        {show("overview") && (
          <>
            <Panel title="Cockpit Loadout">
              <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
                <div className="border border-eve-border/60 bg-eve-dark/35 rounded-sm p-3">
                  <div className="text-[10px] text-eve-dim">Loadout</div>
                  <input
                    value={prefs.name}
                    onChange={(event) => update({ name: event.target.value })}
                    className="mt-2 w-full px-2 py-1.5 bg-eve-input border border-eve-border rounded-sm text-sm text-eve-text"
                  />
                </div>
                <div className="border border-eve-border/60 bg-eve-dark/35 rounded-sm p-3">
                  <div className="text-[10px] text-eve-dim">Density</div>
                  <div className="mt-2 text-lg font-mono text-eve-accent">{densityLabel(prefs.density)}</div>
                </div>
                <div className="border border-eve-border/60 bg-eve-dark/35 rounded-sm p-3">
                  <div className="text-[10px] text-eve-dim">Visible main tabs</div>
                  <div className="mt-2 text-lg font-mono text-eve-accent">{visibleTabs.length} / {MAIN_TAB_IDS.length}</div>
                </div>
                <div className="border border-eve-border/60 bg-eve-dark/35 rounded-sm p-3">
                  <div className="text-[10px] text-eve-dim">Layout lock</div>
                  <button
                    type="button"
                    onClick={() => update({ layoutLocked: !prefs.layoutLocked })}
                    className={`mt-2 px-3 py-1.5 rounded-sm border text-xs font-semibold ${
                      prefs.layoutLocked
                        ? "border-amber-400/60 bg-amber-950/25 text-amber-200"
                        : "border-eve-border text-eve-dim hover:text-eve-accent"
                    }`}
                  >
                    {prefs.layoutLocked ? "Unlock layout" : "Lock layout"}
                  </button>
                </div>
              </div>
              {prefs.layoutLocked && (
                <div className="border border-amber-500/40 bg-amber-950/20 rounded-sm px-3 py-2 text-xs text-amber-100">
                  Layout editing is locked for this loadout. Scan parameters still work, but cockpit layout changes are blocked until you unlock it.
                </div>
              )}
              <p className="text-xs text-eve-dim">
                This loadout controls the working cockpit: navigation, density, panel visibility and exported scan parameters.
              </p>
            </Panel>

            <Panel title="Loadout Manager">
              <div className="flex flex-col lg:flex-row lg:items-center gap-3">
                <div className={`px-2.5 py-1 border rounded-sm text-[10px] ${
                  syncStatus === "error"
                    ? "border-red-500/50 text-red-300 bg-red-950/20"
                    : syncStatus === "saved"
                      ? "border-emerald-500/40 text-emerald-300 bg-emerald-950/20"
                      : "border-eve-border text-eve-dim bg-eve-dark/35"
                }`}>
                  {syncLabel}
                </div>
                <div className="flex-1 grid grid-cols-1 sm:grid-cols-[minmax(0,1fr)_auto] gap-2">
                  <input
                    value={newLoadoutName}
                    onChange={(event) => setNewLoadoutName(event.target.value)}
                    placeholder="New loadout name"
                    className="px-2 py-1.5 bg-eve-input border border-eve-border rounded-sm text-sm text-eve-text"
                  />
                  <button
                    type="button"
                    onClick={() => void createLoadout()}
                    disabled={Boolean(loadoutBusy)}
                    className="px-3 py-1.5 bg-eve-accent text-eve-on-accent rounded-sm text-xs font-semibold disabled:opacity-40"
                  >
                    Create
                  </button>
                </div>
              </div>

              <div className="space-y-2">
                {normalizedLoadouts.map((loadout) => {
                  const tabCount = getVisibleMainTabs(loadout.preferences).length;
                  return (
                    <div
                      key={loadout.id}
                      className={`flex flex-col xl:flex-row xl:items-center gap-2 border rounded-sm px-3 py-2 ${
                        loadout.id === activeLoadoutID
                          ? "border-eve-accent/60 bg-eve-accent/10"
                          : "border-eve-border/60 bg-eve-dark/35"
                      }`}
                    >
                      <div className="flex-1 min-w-0">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-sm text-eve-text font-semibold truncate">{loadout.name || loadout.preferences.name}</span>
                          {loadout.id === activeLoadoutID && (
                            <span className="px-1.5 py-0.5 border border-eve-accent/40 text-[9px] text-eve-accent rounded-sm">
                              Active
                            </span>
                          )}
                        </div>
                        <div className="mt-1 text-[11px] text-eve-dim">
                          {densityLabel(loadout.preferences.density)} · {tabCount}/{MAIN_TAB_IDS.length} tabs · {loadout.updated_at ? `updated ${new Date(loadout.updated_at).toLocaleString()}` : "not stored"}
                        </div>
                      </div>
                      <div className="flex flex-wrap items-center gap-2">
                        <button
                          type="button"
                          onClick={() => void runLoadoutAction("Activate loadout", () => onActivateLoadout(loadout.id))}
                          disabled={loadout.id === activeLoadoutID || Boolean(loadoutBusy)}
                          className="px-2.5 py-1 border border-eve-border rounded-sm text-xs text-eve-dim hover:text-eve-accent disabled:opacity-30"
                        >
                          Activate
                        </button>
                        <button
                          type="button"
                          onClick={() => void runLoadoutAction("Duplicate loadout", () => onDuplicateLoadout(loadout.id))}
                          disabled={Boolean(loadoutBusy)}
                          className="px-2.5 py-1 border border-eve-border rounded-sm text-xs text-eve-dim hover:text-eve-accent disabled:opacity-30"
                        >
                          Duplicate
                        </button>
                        <button
                          type="button"
                          onClick={() => void runLoadoutAction("Delete loadout", () => onDeleteLoadout(loadout.id))}
                          disabled={normalizedLoadouts.length <= 1 || Boolean(loadoutBusy)}
                          className="px-2.5 py-1 border border-red-500/40 rounded-sm text-xs text-red-300 hover:bg-red-950/30 disabled:opacity-30"
                        >
                          Delete
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
              {loadoutBusy && <div className="text-xs text-eve-dim">{loadoutBusy}...</div>}
            </Panel>
          </>
        )}

        {show("navigation") && (
          <Panel title="Main Navigation">
            <div className="space-y-2">
              {prefs.mainTabOrder.map((tab, index) => (
                <div key={tab} className="flex items-center gap-2 border border-eve-border/60 bg-eve-dark/35 rounded-sm px-3 py-2">
                  <input
                    type="checkbox"
                    checked={!prefs.hiddenMainTabs.includes(tab)}
                    onChange={(event) => setHiddenTab(tab, !event.target.checked)}
                    className="accent-eve-accent"
                  />
                  <div className="flex-1 min-w-0">
                    <div className="text-sm text-eve-text">{labelForTab(tab)}</div>
                    <div className="text-[10px] text-eve-dim">{MAIN_TAB_META[tab].group}</div>
                  </div>
                  <button type="button" onClick={() => moveTab(tab, -1)} disabled={index === 0} className="px-2 py-1 border border-eve-border rounded-sm text-xs text-eve-dim hover:text-eve-accent disabled:opacity-30">Up</button>
                  <button type="button" onClick={() => moveTab(tab, 1)} disabled={index === prefs.mainTabOrder.length - 1} className="px-2 py-1 border border-eve-border rounded-sm text-xs text-eve-dim hover:text-eve-accent disabled:opacity-30">Down</button>
                </div>
              ))}
            </div>
          </Panel>
        )}

        {show("layout") && (
          <Panel title="Per-tab Layout Settings">
            <div className="overflow-hidden rounded-sm border border-eve-border/60 bg-eve-dark/35">
              <div className="hidden xl:grid grid-cols-[minmax(190px,1fr)_150px_170px_170px_92px] gap-2 border-b border-eve-border/60 bg-eve-panel/60 px-3 py-2 text-[10px] font-semibold text-eve-dim">
                <div>Tab</div>
                <div>Density</div>
                <div>Columns</div>
                <div>Filters</div>
                <div className="text-right">Action</div>
              </div>
              {MAIN_TAB_IDS.map((tabID) => {
                const layout = getCockpitTabLayout(prefs, tabID);
                return (
                  <div
                    key={tabID}
                    className="grid grid-cols-1 gap-2 border-b border-eve-border/45 px-3 py-3 last:border-b-0 xl:grid-cols-[minmax(190px,1fr)_150px_170px_170px_92px] xl:items-center xl:py-2"
                  >
                    <div className="min-w-0">
                      <div className="truncate text-sm font-semibold text-eve-text">{labelForTab(tabID)}</div>
                      <div className="mt-0.5 text-[10px] text-eve-dim">{MAIN_TAB_META[tabID].group}</div>
                    </div>
                    <div>
                      <div className="mb-1 text-[9px] text-eve-dim xl:hidden">Density</div>
                      <CompactSelect
                        ariaLabel={`${labelForTab(tabID)} density`}
                        value={layout.density}
                        onChange={(value) => updateTabLayout(tabID, { density: value as CockpitPreferences["tabLayouts"][MainTabId]["density"] })}
                        options={[
                          { value: "inherit", label: "Inherit" },
                          { value: "comfortable", label: "Comfortable" },
                          { value: "compact", label: "Compact" },
                          { value: "dense", label: "Dense" },
                        ]}
                      />
                    </div>
                    <div>
                      <div className="mb-1 text-[9px] text-eve-dim xl:hidden">Columns</div>
                      <CompactSelect
                        ariaLabel={`${labelForTab(tabID)} columns`}
                        value={layout.columnPreset}
                        onChange={(value) => updateTabLayout(tabID, { columnPreset: value as CockpitColumnPreset })}
                        options={COCKPIT_COLUMN_PRESETS.map((preset) => ({ value: preset, label: columnPresetLabels[preset] }))}
                      />
                    </div>
                    <div>
                      <div className="mb-1 text-[9px] text-eve-dim xl:hidden">Filters</div>
                      <CompactSelect
                        ariaLabel={`${labelForTab(tabID)} filters`}
                        value={layout.filterPreset}
                        onChange={(value) => applyFilterPreset(tabID, value as CockpitFilterPreset)}
                        options={COCKPIT_FILTER_PRESETS.map((preset) => ({ value: preset, label: filterPresetLabels[preset] }))}
                      />
                    </div>
                    <div className="flex justify-end">
                      <button
                        type="button"
                        onClick={() => resetTabLayout(tabID)}
                        className="h-8 rounded-sm border border-eve-border px-2.5 text-[10px] font-semibold text-eve-dim transition-colors hover:border-eve-accent/50 hover:text-eve-accent"
                      >
                        Reset
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
            <p className="text-xs text-eve-dim">Saved in the active cockpit loadout and exported with workspace packs.</p>
          </Panel>
        )}

        {show("density") && (
          <Panel title="Interface Density">
            <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
              {(["comfortable", "compact", "dense"] as CockpitDensity[]).map((density) => (
                <button
                  key={density}
                  type="button"
                  onClick={() => update({ density })}
                  className={`text-left border rounded-sm p-3 transition-colors ${
                    prefs.density === density
                      ? "border-eve-accent bg-eve-accent/10 text-eve-accent"
                      : "border-eve-border bg-eve-dark/35 text-eve-text hover:border-eve-accent/50"
                  }`}
                >
                  <div className="text-sm font-semibold">{densityLabel(density)}</div>
                  <div className="mt-1 text-xs text-eve-dim">
                    {density === "comfortable" ? "Readable spacing for normal use." : density === "compact" ? "More data with restrained padding." : "Maximum information density."}
                  </div>
                </button>
              ))}
            </div>
          </Panel>
        )}

        {show("panels") && (
          <Panel title="Panel Visibility">
            <ToggleRow
              title="Advanced filters"
              description="Hide advanced filter sections in Scanner and Station Trading."
              checked={!prefs.hiddenPanels.advancedFilters}
              onChange={(checked) => setPanelHidden("advancedFilters", !checked)}
            />
            <ToggleRow
              title="Station AI assistant"
              description="Show the Station Trading assistant panel."
              checked={!prefs.hiddenPanels.stationAiAssistant}
              onChange={(checked) => setPanelHidden("stationAiAssistant", !checked)}
            />
            <ToggleRow
              title="Help buttons"
              description="Reserved for the next pass: hide contextual help icons across modules."
              checked={!prefs.hiddenPanels.helpButtons}
              onChange={(checked) => setPanelHidden("helpButtons", !checked)}
            />
            <ToggleRow
              title="Quick actions bar"
              description="Show the configurable top-bar action buttons."
              checked={!prefs.hiddenPanels.quickActions}
              onChange={(checked) => setPanelHidden("quickActions", !checked)}
            />
            <ToggleRow
              title="Status bar"
              description="Show SDE/API status indicators in the header."
              checked={!prefs.hiddenPanels.statusBar}
              onChange={(checked) => setPanelHidden("statusBar", !checked)}
            />
            <ToggleRow
              title="Tab action bars"
              description="Show per-tab helper strips such as auto-refresh and diagnostic banners."
              checked={!prefs.hiddenPanels.tabActionBars}
              onChange={(checked) => setPanelHidden("tabActionBars", !checked)}
            />
          </Panel>
        )}

        {show("columns") && (
          <Panel title="Column Presets">
            <div className="grid grid-cols-1 xl:grid-cols-2 gap-3">
              {MAIN_TAB_IDS.map((tabID) => {
                const layout = getCockpitTabLayout(prefs, tabID);
                return (
                  <div key={tabID} className="border border-eve-border/60 bg-eve-dark/35 rounded-sm p-3">
                    <SelectField
                      label={labelForTab(tabID)}
                      value={layout.columnPreset}
                      onChange={(value) => updateTabLayout(tabID, { columnPreset: value as CockpitColumnPreset })}
                      options={COCKPIT_COLUMN_PRESETS.map((preset) => ({ value: preset, label: columnPresetLabels[preset] }))}
                      hint={
                        tabID === "region"
                          ? "Regional presets can switch between default and hauling-oriented table profiles."
                          : "Saved as cockpit profile metadata; module-level column panels still keep exact column order."
                      }
                    />
                    <button
                      type="button"
                      onClick={() => resetTabLayout(tabID)}
                      className="mt-2 px-2 py-1 border border-eve-border rounded-sm text-[10px] text-eve-dim hover:text-eve-accent"
                    >
                      Reset tab
                    </button>
                  </div>
                );
              })}
            </div>
          </Panel>
        )}

        {show("filters") && (
          <Panel title="Filter Presets Per Tab">
            <div className="grid grid-cols-1 xl:grid-cols-2 gap-3">
              {MAIN_TAB_IDS.map((tabID) => {
                const layout = getCockpitTabLayout(prefs, tabID);
                return (
                  <div key={tabID} className="border border-eve-border/60 bg-eve-dark/35 rounded-sm p-3 space-y-2">
                    <SelectField
                      label={labelForTab(tabID)}
                      value={layout.filterPreset}
                      onChange={(value) => applyFilterPreset(tabID, value as CockpitFilterPreset)}
                      options={COCKPIT_FILTER_PRESETS.map((preset) => ({ value: preset, label: filterPresetLabels[preset] }))}
                    />
                    <div className="text-[11px] text-eve-dim">
                      Selecting a preset applies the relevant shared scan parameters now and stores the preset choice in this cockpit loadout.
                    </div>
                    <button
                      type="button"
                      onClick={() => resetTabLayout(tabID)}
                      className="px-2 py-1 border border-eve-border rounded-sm text-[10px] text-eve-dim hover:text-eve-accent"
                    >
                      Reset tab
                    </button>
                  </div>
                );
              })}
            </div>
          </Panel>
        )}

        {show("startup") && (
          <Panel title="Startup / Quick Actions">
            <FieldGrid>
              <SelectField
                label="Default startup view"
                value={prefs.startupTab}
                onChange={(value) => update({ startupTab: value as CockpitPreferences["startupTab"] })}
                options={[
                  { value: "last", label: "Remember last active tab" },
                  ...MAIN_TAB_IDS.map((tabID) => ({ value: tabID, label: labelForTab(tabID) })),
                ]}
                hint="Used when the app starts or when this loadout is activated."
              />
            </FieldGrid>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-2">
              {COCKPIT_QUICK_ACTIONS.map((action) => (
                <ToggleRow
                  key={action}
                  title={quickActionLabels[action].label}
                  description={quickActionLabels[action].description}
                  checked={prefs.quickActions.includes(action)}
                  onChange={(checked) => setQuickAction(action, checked)}
                />
              ))}
            </div>
          </Panel>
        )}

        {show("scanner") && (
          <Panel title="Scanner / Flipper Defaults">
            <FieldGrid>
              <TextField label="Home system" value={scanParams.system_name} onChange={(value) => setScanParam("system_name", value)} placeholder="Jita" />
              <NumberField label="Buy radius" value={scanParams.buy_radius} min={0} max={50} onChange={(value) => setScanParam("buy_radius", value)} />
              <NumberField label="Sell radius" value={scanParams.sell_radius} min={0} max={50} onChange={(value) => setScanParam("sell_radius", value)} />
              <NumberField label="Minimum margin %" value={scanParams.min_margin} min={0} max={1000} step={0.1} onChange={(value) => setScanParam("min_margin", value)} />
              <NumberField label="Minimum daily volume" value={scanParams.min_daily_volume} min={0} onChange={(value) => setScanParam("min_daily_volume", value)} />
              <NumberField label="Maximum investment" value={scanParams.max_investment} min={0} onChange={(value) => setScanParam("max_investment", value)} />
              <NumberField label="Minimum item profit" value={scanParams.min_item_profit} min={0} onChange={(value) => setScanParam("min_item_profit", value)} />
              <NumberField label="Max DOS" value={scanParams.max_dos} min={0} step={0.1} onChange={(value) => setScanParam("max_dos", value)} hint="Days of supply cap for history-aware filtering." />
              <NumberField label="Average price window" value={scanParams.avg_price_period} min={1} max={365} onChange={(value) => setScanParam("avg_price_period", value)} />
            </FieldGrid>
          </Panel>
        )}

        {show("regional") && (
          <Panel title="Regional Trade Defaults">
            <FieldGrid>
              <TextField label="Target marketplace system" value={scanParams.target_market_system} onChange={(value) => setScanParam("target_market_system", value)} placeholder="Jita / Keepstar system" />
              <TextField label="Target region" value={scanParams.target_region} onChange={(value) => setScanParam("target_region", value)} placeholder="Optional" />
              <NumberField label="Cargo capacity" value={scanParams.cargo_capacity} min={0} onChange={(value) => setScanParam("cargo_capacity", value)} />
              <NumberField label="Minimum margin %" value={scanParams.min_margin} min={0} max={1000} step={0.1} onChange={(value) => setScanParam("min_margin", value)} />
              <NumberField label="Minimum daily volume" value={scanParams.min_daily_volume} min={0} onChange={(value) => setScanParam("min_daily_volume", value)} />
              <NumberField label="Shipping ISK / m3 / jump" value={scanParams.shipping_cost_per_m3_jump} min={0} step={0.01} onChange={(value) => setScanParam("shipping_cost_per_m3_jump", value)} />
            </FieldGrid>
            <div className="space-y-2">
              <ToggleRow
                title="Sell-order revenue mode"
                description="Use destination sell orders for import-and-list analysis instead of instant buy orders."
                checked={Boolean(scanParams.sell_order_mode)}
                onChange={(checked) => setScanParam("sell_order_mode", checked)}
              />
              <ToggleRow
                title="Diagnostic mode"
                description="Show rejected/negative regional rows for private-structure and filter debugging."
                checked={Boolean(scanParams.regional_diagnostic_mode)}
                onChange={(checked) => setScanParam("regional_diagnostic_mode", checked)}
              />
              <ToggleRow
                title="Include accessible player structures"
                description="Use authenticated ESI structure visibility when available."
                checked={Boolean(scanParams.include_structures)}
                onChange={(checked) => setScanParam("include_structures", checked)}
              />
            </div>
          </Panel>
        )}

        {show("station") && (
          <Panel title="Station Trade Cockpit">
            <FieldGrid>
              <NumberField label="Minimum margin %" value={scanParams.min_margin} min={0} max={1000} step={0.1} onChange={(value) => setScanParam("min_margin", value)} />
              <NumberField label="Minimum daily volume" value={scanParams.min_daily_volume} min={0} onChange={(value) => setScanParam("min_daily_volume", value)} />
              <NumberField label="Maximum investment" value={scanParams.max_investment} min={0} onChange={(value) => setScanParam("max_investment", value)} />
              <NumberField label="Minimum item profit" value={scanParams.min_item_profit} min={0} onChange={(value) => setScanParam("min_item_profit", value)} />
              <NumberField label="Minimum period ROI %" value={scanParams.min_period_roi} min={0} max={1000} step={0.1} onChange={(value) => setScanParam("min_period_roi", value)} />
              <NumberField label="Max DOS" value={scanParams.max_dos} min={0} step={0.1} onChange={(value) => setScanParam("max_dos", value)} />
            </FieldGrid>
            <div className="space-y-2">
              <ToggleRow
                title="Station advanced filters"
                description="Show deeper station filters on the working tab."
                checked={!prefs.hiddenPanels.advancedFilters}
                onChange={(checked) => setPanelHidden("advancedFilters", !checked)}
              />
              <ToggleRow
                title="Station AI assistant"
                description="Show the assistant in Station Trading."
                checked={!prefs.hiddenPanels.stationAiAssistant}
                onChange={(checked) => setPanelHidden("stationAiAssistant", !checked)}
              />
            </div>
          </Panel>
        )}

        {show("route") && (
          <Panel title="Route Builder Cockpit">
            <FieldGrid>
              <SelectField
                label="Route mode"
                value={scanParams.route_mode}
                onChange={(value) => setScanParam("route_mode", value)}
                options={[
                  { value: "balanced", label: "Balanced / max ISK/hour" },
                  { value: "fastest", label: "Fastest" },
                  { value: "safest", label: "Safest" },
                ]}
              />
              <SelectField
                label="Ship profile"
                value={scanParams.route_ship_profile}
                onChange={(value) => setScanParam("route_ship_profile", value)}
                options={[
                  { value: "custom", label: "Custom" },
                  { value: "fast_frigate", label: "Fast frigate" },
                  { value: "sunesis", label: "Sunesis" },
                  { value: "blockade_runner", label: "Blockade Runner" },
                  { value: "deep_space_transport", label: "Deep Space Transport" },
                  { value: "freighter", label: "Freighter" },
                ]}
              />
              <NumberField label="Route cargo capacity" value={scanParams.route_cargo_capacity} min={0} onChange={(value) => setScanParam("route_cargo_capacity", value)} />
              <NumberField label="Minimum hops" value={scanParams.route_min_hops} min={0} max={100} onChange={(value) => setScanParam("route_min_hops", value)} />
              <NumberField label="Maximum hops" value={scanParams.route_max_hops} min={0} max={100} onChange={(value) => setScanParam("route_max_hops", value)} />
              <NumberField label="Minimum ISK / jump" value={scanParams.route_min_isk_per_jump} min={0} onChange={(value) => setScanParam("route_min_isk_per_jump", value)} />
              <NumberField label="Minutes per jump" value={scanParams.route_minutes_per_jump} min={0} step={0.1} onChange={(value) => setScanParam("route_minutes_per_jump", value)} />
              <NumberField label="Dock minutes" value={scanParams.route_dock_minutes} min={0} step={0.1} onChange={(value) => setScanParam("route_dock_minutes", value)} />
              <NumberField label="Safety delay %" value={scanParams.route_safety_delay_percent} min={0} max={500} step={0.1} onChange={(value) => setScanParam("route_safety_delay_percent", value)} />
              <NumberField label="Minimum route security" value={scanParams.min_route_security} min={0} max={1} step={0.01} onChange={(value) => setScanParam("min_route_security", value)} />
              <TextField label="Target system" value={scanParams.route_target_system_name} onChange={(value) => setScanParam("route_target_system_name", value)} placeholder="Optional" />
            </FieldGrid>
            <ToggleRow
              title="Allow empty hops"
              description="Permit route rows that include repositioning/empty hauling legs."
              checked={Boolean(scanParams.route_allow_empty_hops)}
              onChange={(checked) => setScanParam("route_allow_empty_hops", checked)}
            />
          </Panel>
        )}

        {show("industry") && (
          <Panel title="Industry Cockpit">
            <div className="space-y-2">
              <ToggleRow
                title="Include accessible structures"
                description="Allow Industry selectors to use private/corp structures visible to the authenticated character."
                checked={Boolean(scanParams.include_structures)}
                onChange={(checked) => setScanParam("include_structures", checked)}
              />
              <ToggleRow
                title="Advanced filters"
                description="Keep dense Industry controls visible when module-specific advanced sections are added."
                checked={!prefs.hiddenPanels.advancedFilters}
                onChange={(checked) => setPanelHidden("advancedFilters", !checked)}
              />
            </div>
            <p className="text-xs text-eve-dim">
              Production-chain and PI controls live inside their module pages; this cockpit page keeps cross-module visibility and structure behavior centralized.
            </p>
          </Panel>
        )}

        {show("ledger") && (
          <Panel title="Ledger Cockpit">
            <FieldGrid>
              <NumberField label="Sales tax %" value={scanParams.sales_tax_percent} min={0} max={100} step={0.01} onChange={(value) => setScanParam("sales_tax_percent", value)} />
              <NumberField label="Broker fee %" value={scanParams.broker_fee_percent} min={0} max={100} step={0.01} onChange={(value) => setScanParam("broker_fee_percent", value)} />
              <NumberField label="Buy broker fee %" value={scanParams.buy_broker_fee_percent} min={0} max={100} step={0.01} onChange={(value) => setScanParam("buy_broker_fee_percent", value)} />
              <NumberField label="Sell broker fee %" value={scanParams.sell_broker_fee_percent} min={0} max={100} step={0.01} onChange={(value) => setScanParam("sell_broker_fee_percent", value)} />
            </FieldGrid>
            <ToggleRow
              title="Split trade fees"
              description="Use separate buy/sell fee inputs across modules that support the shared tax profile."
              checked={Boolean(scanParams.split_trade_fees)}
              onChange={(checked) => setScanParam("split_trade_fees", checked)}
            />
          </Panel>
        )}

        {show("mission") && (
          <Panel title="Mission Control Defaults">
            <FieldGrid>
              <NumberField label="Maximum ISK per trade" value={scanParams.max_investment} min={0} onChange={(value) => setScanParam("max_investment", value)} />
              <NumberField label="Cargo capacity" value={scanParams.cargo_capacity} min={0} onChange={(value) => setScanParam("cargo_capacity", value)} />
              <NumberField label="Route cargo capacity" value={scanParams.route_cargo_capacity} min={0} onChange={(value) => setScanParam("route_cargo_capacity", value)} />
              <NumberField label="Route minutes per jump" value={scanParams.route_minutes_per_jump} min={0} step={0.1} onChange={(value) => setScanParam("route_minutes_per_jump", value)} />
              <NumberField label="Safety delay %" value={scanParams.route_safety_delay_percent} min={0} max={500} step={0.1} onChange={(value) => setScanParam("route_safety_delay_percent", value)} />
              <SelectField
                label="Route decision mode"
                value={scanParams.route_mode}
                onChange={(value) => setScanParam("route_mode", value)}
                options={[
                  { value: "balanced", label: "Balanced / max ISK/hour" },
                  { value: "fastest", label: "Fastest" },
                  { value: "safest", label: "Safest" },
                ]}
              />
            </FieldGrid>
          </Panel>
        )}

        {show("plex") && (
          <Panel title="PLEX Informer">
            <div className="text-sm text-eve-text">PLEX is now a profile-side informer, not a main workspace tab.</div>
            <p className="text-xs text-eve-dim">
              Its market math remains isolated so another developer can continue that module without touching the main cockpit engine.
            </p>
            <FieldGrid>
              <NumberField label="Sales tax %" value={scanParams.sales_tax_percent} min={0} max={100} step={0.01} onChange={(value) => setScanParam("sales_tax_percent", value)} />
              <NumberField label="Broker fee %" value={scanParams.broker_fee_percent} min={0} max={100} step={0.01} onChange={(value) => setScanParam("broker_fee_percent", value)} />
            </FieldGrid>
          </Panel>
        )}

        {show("share") && (
          <Panel title="Import / Export">
            <div className="border border-amber-500/40 bg-amber-950/20 rounded-sm px-3 py-2 text-xs text-amber-100">
              Workspace packs include cockpit loadouts, theme and scan parameters only. They do not export ESI tokens, cookies, wallet history, orders, assets, journal trades or local database rows.
            </div>
            <div className="flex flex-wrap gap-2">
              <button type="button" onClick={() => void generateActiveExport()} className="px-3 py-1.5 bg-eve-accent text-eve-on-accent rounded-sm text-xs font-semibold">
                Export active loadout
              </button>
              <button type="button" onClick={() => void generatePackExport()} className="px-3 py-1.5 border border-eve-accent/70 text-eve-accent hover:bg-eve-accent/10 rounded-sm text-xs font-semibold">
                Export all loadouts pack
              </button>
              <button type="button" onClick={() => void generateShareCode()} className="px-3 py-1.5 border border-eve-accent/70 text-eve-accent hover:bg-eve-accent/10 rounded-sm text-xs font-semibold">
                Copy Discord share code
              </button>
              <button
                type="button"
                onClick={resetCockpitToDefault}
                disabled={prefs.layoutLocked}
                className="px-3 py-1.5 border border-eve-border text-eve-dim hover:text-eve-accent rounded-sm text-xs font-semibold disabled:opacity-40"
              >
                Reset cockpit
              </button>
            </div>
            <textarea
              value={exportText}
              onChange={(event) => setExportText(event.target.value)}
              placeholder="Exported workspace JSON or share code appears here."
              className="w-full min-h-[150px] px-3 py-2 bg-eve-input border border-eve-border rounded-sm text-xs font-mono text-eve-text"
            />
            <textarea
              value={importText}
              onChange={(event) => {
                setImportText(event.target.value);
                setImportPreview(null);
              }}
              placeholder="Paste workspace JSON, workspace pack or EFC1 share code here, then preview and install."
              className="w-full min-h-[150px] px-3 py-2 bg-eve-input border border-eve-border rounded-sm text-xs font-mono text-eve-text"
            />
            <label className="flex items-center gap-2 text-xs text-eve-dim">
              <input
                type="checkbox"
                checked={applyImportedScanParams}
                onChange={(event) => setApplyImportedScanParams(event.target.checked)}
                className="accent-eve-accent"
              />
              Apply imported scan parameters
            </label>
            <div className="flex flex-wrap gap-2">
              <button type="button" onClick={previewImport} className="px-3 py-1.5 border border-eve-border text-eve-dim hover:text-eve-accent rounded-sm text-xs font-semibold">
                Preview import
              </button>
              <button
                type="button"
                onClick={() => void installImport()}
                disabled={!importText.trim() || Boolean(loadoutBusy)}
                className="px-3 py-1.5 border border-eve-accent/60 text-eve-accent hover:bg-eve-accent/10 rounded-sm text-xs font-semibold disabled:opacity-40"
              >
                Install loadout pack
              </button>
            </div>
            {importPreview && (
              <div className="border border-eve-border/60 bg-eve-dark/35 rounded-sm p-3 space-y-2">
                <div className="flex flex-wrap items-center gap-2 text-xs">
                  <span className="text-eve-accent font-semibold">
                    {importPreview.kind === "pack" ? "Workspace pack" : "Single loadout"}
                  </span>
                  <span className="text-eve-dim">{importPreview.loadouts.length} loadout{importPreview.loadouts.length === 1 ? "" : "s"}</span>
                  <span className={importPreview.scanParams ? "text-emerald-300" : "text-amber-200"}>
                    {importPreview.scanParams ? "scan params included" : "no scan params"}
                  </span>
                  <span className={importPreview.theme ? "text-emerald-300" : "text-eve-dim"}>
                    {importPreview.theme ? "theme included" : "no theme"}
                  </span>
                </div>
                <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-2">
                  {importPreview.loadouts.slice(0, 12).map((loadout, index) => (
                    <div key={`${loadout.name}-${index}`} className="border border-eve-border/50 rounded-sm px-2 py-1.5 text-xs text-eve-text bg-eve-panel/35">
                      {loadout.name}
                      {loadout.active && <span className="ml-2 text-eve-accent">active</span>}
                    </div>
                  ))}
                </div>
                {importPreview.loadouts.length > 12 && (
                  <div className="text-xs text-eve-dim">+{importPreview.loadouts.length - 12} more loadouts</div>
                )}
                {importPreview.warnings.map((warning) => (
                  <div key={warning} className="text-xs text-amber-200">{warning}</div>
                ))}
              </div>
            )}
            {status && <div className="text-xs text-eve-dim">{status}</div>}
          </Panel>
        )}
      </main>
    </div>
  );
}
