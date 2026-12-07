import type { TranslationKey } from "./i18n";

export type InterfacePage =
  | "overview"
  | "navigation"
  | "layout"
  | "density"
  | "panels"
  | "columns"
  | "filters"
  | "startup"
  | "scanner"
  | "regional"
  | "station"
  | "route"
  | "industry"
  | "ledger"
  | "mission"
  | "plex"
  | "share";

export const cockpitInterfacePages: { id: InterfacePage; label: string }[] = [
  { id: "overview", label: "Overview" },
  { id: "navigation", label: "Main Navigation" },
  { id: "layout", label: "Per-tab Layout" },
  { id: "density", label: "Density" },
  { id: "panels", label: "Panels" },
  { id: "columns", label: "Column Presets" },
  { id: "filters", label: "Filter Presets" },
  { id: "startup", label: "Startup / Actions" },
  { id: "scanner", label: "Scanner / Flipper" },
  { id: "regional", label: "Regional Trade" },
  { id: "station", label: "Station Trade" },
  { id: "route", label: "Route Builder" },
  { id: "industry", label: "Industry" },
  { id: "ledger", label: "Ledger" },
  { id: "mission", label: "Mission Control" },
  { id: "plex", label: "PLEX" },
  { id: "share", label: "Import / Export" },
];

/* Settings sections (UI overhaul, phase 3): the modal lists five sections and
 * each stacks the interface pages it took over. Main navigation, per-tab
 * layout, column presets and filter presets are retired from the UI; their
 * stored values are left alone. */
export type SettingsSection = "general" | "fees" | "characters" | "scanners" | "data";

export const SETTINGS_SECTIONS: { id: SettingsSection; labelKey: TranslationKey; pages: InterfacePage[] }[] = [
  { id: "general", labelKey: "setSecGeneral", pages: ["density", "startup", "panels"] },
  { id: "fees", labelKey: "setSecFees", pages: ["ledger", "plex"] },
  { id: "characters", labelKey: "setSecCharacters", pages: [] },
  { id: "scanners", labelKey: "setSecScanners", pages: ["scanner", "regional", "station", "route", "industry", "mission"] },
  { id: "data", labelKey: "setSecData", pages: ["share", "overview"] },
];
