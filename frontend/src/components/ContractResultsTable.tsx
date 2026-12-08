import { useState, useMemo, useCallback, useRef, useEffect } from "react";
import type { ContractResult, StationCacheMeta } from "@/lib/types";
import { formatISK, formatMargin } from "@/lib/format";
import { useI18n, type TranslationKey } from "@/lib/i18n";
import { useGlobalToast } from "./Toast";
import { EmptyState, type EmptyReason } from "./EmptyState";
import {
  clearStationTradeStates,
  deleteStationTradeStates,
  getContractDetails,
  getStationTradeStates,
  openContractInGame,
  rebootStationCache,
  setStationTradeState,
} from "@/lib/api";
import { handleEveUIError } from "@/lib/handleEveUIError";
import { ContractDetailsPopup } from "./ContractDetailsPopup";

type SortKey = keyof ContractResult;
type SortDir = "asc" | "desc";
type HiddenMode = "done" | "ignored";
type HiddenFilterTab = "all" | "done" | "ignored";

type HiddenContractEntry = {
  key: string;
  mode: HiddenMode;
  updatedAt: string;
  title: string;
  stationName: string;
  stateTypeID: number;
  stateStationID: number;
  stateRegionID: number;
};

type CacheMetaView = {
  currentRevision: number;
  lastRefreshAt: number;
  nextExpiryAt: number;
  scopeLabel: string;
  regionCount: number;
};

const CACHE_TTL_FALLBACK_MS = 20 * 60 * 1000;

interface Props {
  results: ContractResult[];
  scanning: boolean;
  progress: string;
  cacheMeta?: StationCacheMeta | null;
  tradeStateTab?: "contracts";
  excludeRigPriceIfShip?: boolean;
  /** When 0 results, show these filter hints (e.g. "Min price: 10M", "Max margin: 100%") */
  filterHints?: string[];
  isLoggedIn?: boolean;
}

type ContractColumnDef = {
  key: SortKey;
  labelKey: TranslationKey;
  width: string;
  widthPx?: number;
  pinned?: boolean;
  numeric: boolean;
};

/* v1 -> v2 for the UI overhaul: an existing v1 entry would mask the new
   decide-tier default. Not migrated; the column picker restores anything. */
const CONTRACT_COLUMN_PREFS_STORAGE_KEY = "eve-contract-columns:v2";

function contractColumnDefaultWidthPx(width: string): number {
  const exact = width.match(/w-\[(\d+)px\]/)?.[1];
  const min = width.match(/min-w-\[(\d+)px\]/)?.[1];
  const parsed = Number(exact ?? min ?? 110);
  return Number.isFinite(parsed) ? Math.max(44, Math.min(520, parsed)) : 110;
}

function contractColumnWidthStyle(col: ContractColumnDef, left?: number) {
  const widthPx = col.widthPx ?? contractColumnDefaultWidthPx(col.width);
  return {
    width: widthPx,
    minWidth: widthPx,
    ...(typeof left === "number" ? { left } : {}),
  };
}

const baseColumnDefs: ContractColumnDef[] = [
  { key: "Title", labelKey: "colTitle", width: "min-w-[200px]", numeric: false },
  { key: "Price", labelKey: "colContractPrice", width: "min-w-[120px]", numeric: true },
  { key: "MarketValue", labelKey: "colMarketValue", width: "min-w-[120px]", numeric: true },
  { key: "ExpectedProfit", labelKey: "colContractExpectedProfit", width: "min-w-[120px]", numeric: true },
  { key: "Profit", labelKey: "colContractProfit", width: "min-w-[120px]", numeric: true },
  { key: "SellConfidence", labelKey: "colContractConfidence", width: "min-w-[95px]", numeric: true },
  { key: "EstLiquidationDays", labelKey: "colContractLiqDays", width: "min-w-[85px]", numeric: true },
  { key: "MarginPercent", labelKey: "colContractMargin", width: "min-w-[80px]", numeric: true },
  { key: "Volume", labelKey: "colVolume", width: "min-w-[80px]", numeric: true },
  { key: "StationName", labelKey: "colStation", width: "min-w-[180px]", numeric: false },
  { key: "SystemName", labelKey: "colContractSystem", width: "min-w-[120px]", numeric: false },
  { key: "RegionName", labelKey: "colContractRegion", width: "min-w-[120px]", numeric: false },
  { key: "LiquidationSystemName", labelKey: "colContractLiqSystem", width: "min-w-[140px]", numeric: false },
  { key: "ItemCount", labelKey: "colItems", width: "min-w-[70px]", numeric: true },
  { key: "ProfitPerJump", labelKey: "colContractPPJ", width: "min-w-[110px]", numeric: true },
  { key: "Jumps", labelKey: "colContractJumps", width: "min-w-[60px]", numeric: true },
];

/**
 * Decide-tier columns for contract arbitrage, in reading order. See
 * docs/UI_DESIGN_SYSTEM.md. Everything else stays one click away in the
 * column picker.
 *
 * The decision here is: what do I make, what does it cost me, what's the
 * return, can I actually sell it, and how long is my ISK tied up.
 */
const CONTRACT_DECIDE_COLUMNS: readonly SortKey[] = [
  "Title",
  "ExpectedProfit",
  "Price",
  "MarginPercent",
  "SellConfidence",
  "EstLiquidationDays",
];

/** Decide columns first, then everything else. */
const CONTRACT_DECIDE_ORDER: SortKey[] = [
  ...CONTRACT_DECIDE_COLUMNS,
  ...baseColumnDefs.map((col) => col.key).filter((key) => !CONTRACT_DECIDE_COLUMNS.includes(key)),
];

/* Columns whose sign carries the decision — green when they earn, red when
   they don't. Every other numeric stays neutral so these stand out; before
   the overhaul every numeric cell was accent-orange and the colour said
   nothing. */
const CONTRACT_PROFIT_COLUMNS: ReadonlySet<string> = new Set([
  "ExpectedProfit",
  "Profit",
  "ProfitPerJump",
]);
const CONTRACT_RATIO_COLUMNS: ReadonlySet<string> = new Set(["MarginPercent"]);

function contractCellToneClass(col: ContractColumnDef, row: ContractResult): string {
  if (!col.numeric) return "text-fg";
  if (CONTRACT_PROFIT_COLUMNS.has(col.key) || CONTRACT_RATIO_COLUMNS.has(col.key)) {
    const raw = (row as unknown as Record<string, unknown>)[col.key];
    const n = typeof raw === "number" ? raw : Number.NaN;
    if (Number.isFinite(n)) {
      const weight = CONTRACT_PROFIT_COLUMNS.has(col.key) ? "font-semibold " : "";
      return `font-num tnum ${weight}${n > 0 ? "text-profit" : n < 0 ? "text-loss" : "text-fg-secondary"}`;
    }
  }
  return "font-num tnum text-fg-secondary";
}

function rowKey(row: ContractResult) {
  return `contract-${row.ContractID}`;
}

function hash53(input: string): number {
  let h1 = 0xdeadbeef ^ input.length;
  let h2 = 0x41c6ce57 ^ input.length;
  for (let i = 0; i < input.length; i++) {
    const ch = input.charCodeAt(i);
    h1 = Math.imul(h1 ^ ch, 2654435761);
    h2 = Math.imul(h2 ^ ch, 1597334677);
  }
  h1 = Math.imul(h1 ^ (h1 >>> 16), 2246822507) ^ Math.imul(h2 ^ (h2 >>> 13), 3266489909);
  h2 = Math.imul(h2 ^ (h2 >>> 16), 2246822507) ^ Math.imul(h1 ^ (h1 >>> 13), 3266489909);
  return 4294967296 * (2097151 & h2) + (h1 >>> 0);
}

function contractStateIDs(row: ContractResult): {
  typeID: number;
  stationID: number;
  regionID: number;
} {
  const base = rowKey(row);
  const h = hash53(base) || 1;
  return {
    typeID: Number((h % 2_147_483_000) + 1),
    stationID: h,
    regionID: 0,
  };
}

function tradeStateIndexKey(typeID: number, stationID: number, regionID: number): string {
  return `${typeID}:${stationID}:${regionID}`;
}

function formatCountdown(totalSec: number): string {
  const sec = Math.max(0, Math.floor(totalSec));
  const mm = Math.floor(sec / 60)
    .toString()
    .padStart(2, "0");
  const ss = (sec % 60).toString().padStart(2, "0");
  return `${mm}:${ss}`;
}

function buildContractTitleFromItems(items: Array<{
  type_id: number;
  type_name: string;
  quantity: number;
  is_included: boolean;
}>): string {
  const includedNames = items
    .filter((item) => item.is_included && item.quantity > 0)
    .map((item) => (item.type_name || `Type ${item.type_id}`).trim())
    .filter((name) => name.length > 0);
  if (includedNames.length === 0) return "";
  if (includedNames.length <= 3) return includedNames.join(", ");
  return `${includedNames.slice(0, 2).join(", ")} + ${includedNames.length - 2} more`;
}

function mapServerCacheMeta(
  meta: StationCacheMeta | null | undefined,
  fallbackScope: string,
  fallbackRegionCount: number,
  fallbackBaseTs: number,
): CacheMetaView {
  if (!meta) {
    return {
      currentRevision: Math.floor(fallbackBaseTs / 1000),
      lastRefreshAt: fallbackBaseTs,
      nextExpiryAt: fallbackBaseTs + CACHE_TTL_FALLBACK_MS,
      scopeLabel: fallbackScope,
      regionCount: fallbackRegionCount,
    };
  }
  const lastRefreshTs = meta.last_refresh_at
    ? Date.parse(meta.last_refresh_at)
    : fallbackBaseTs;
  const nextExpiryTs = meta.next_expiry_at
    ? Date.parse(meta.next_expiry_at)
    : fallbackBaseTs + Math.max(60, meta.min_ttl_sec || 60) * 1000;
  return {
    currentRevision:
      meta.current_revision && Number.isFinite(meta.current_revision)
        ? meta.current_revision
        : Math.floor(nextExpiryTs / 1000),
    lastRefreshAt: Number.isFinite(lastRefreshTs) ? lastRefreshTs : fallbackBaseTs,
    nextExpiryAt: Number.isFinite(nextExpiryTs)
      ? nextExpiryTs
      : fallbackBaseTs + CACHE_TTL_FALLBACK_MS,
    scopeLabel: fallbackScope,
    regionCount: Math.max(1, fallbackRegionCount),
  };
}

function numericCellValue(row: ContractResult, key: SortKey): number {
  if (key === "MarginPercent") return row.ExpectedMarginPercent ?? row.MarginPercent ?? 0;
  if (key === "ExpectedProfit") return row.ExpectedProfit ?? row.Profit ?? 0;
  const val = row[key];
  return typeof val === "number" ? val : 0;
}

export function ContractResultsTable({
  results,
  scanning,
  progress,
  cacheMeta,
  tradeStateTab = "contracts",
  excludeRigPriceIfShip = true,
  filterHints,
  isLoggedIn = false,
}: Props) {
  const { t } = useI18n();
  const { addToast } = useGlobalToast();
  const emptyReason: EmptyReason = (results.length === 0 && filterHints && filterHints.length > 0)
    ? "filters_too_strict"
    : "no_scan_yet";

  const [sortKey, setSortKey] = useState<SortKey>("ExpectedProfit");
  const [sortDir, setSortDir] = useState<SortDir>("desc");
  const [filters, setFilters] = useState<Record<string, string>>({});
  const [showFilters, setShowFilters] = useState(false);
  const [showHiddenRows, setShowHiddenRows] = useState(false);
  const [hiddenMap, setHiddenMap] = useState<Record<string, HiddenContractEntry>>({});
  const [ignoredModalOpen, setIgnoredModalOpen] = useState(false);
  const [ignoredSearch, setIgnoredSearch] = useState("");
  const [ignoredTab, setIgnoredTab] = useState<HiddenFilterTab>("all");
  const [ignoredSelectedKeys, setIgnoredSelectedKeys] = useState<Set<string>>(new Set());
  const [cacheNowTs, setCacheNowTs] = useState<number>(Date.now());
  const [lastScanTs, setLastScanTs] = useState<number>(Date.now());
  const [cacheRebooting, setCacheRebooting] = useState(false);
  const [resolvedTitles, setResolvedTitles] = useState<Record<number, string>>({});
  const [showColumnPanel, setShowColumnPanel] = useState(false);
  // Initialised to the decide tier, so the default is correct before any
  // effect runs. The load effect below overrides it only when the user has a
  // saved preference.
  const [columnOrder, setColumnOrder] = useState<SortKey[]>(() => CONTRACT_DECIDE_ORDER);
  const [hiddenColumns, setHiddenColumns] = useState<Set<SortKey>>(
    () => new Set(CONTRACT_DECIDE_ORDER.filter((key) => !CONTRACT_DECIDE_COLUMNS.includes(key))),
  );
  /** Set by any user column action; gates persistence. */
  const columnsUserTouchedRef = useRef(false);
  const [columnWidths, setColumnWidths] = useState<Partial<Record<SortKey, number>>>({});
  const [pinnedColumns, setPinnedColumns] = useState<Set<SortKey>>(new Set());
  const [draggedColumnKey, setDraggedColumnKey] = useState<SortKey | null>(null);

  // Contract details popup
  const [selectedContract, setSelectedContract] = useState<ContractResult | null>(null);

  // Context menu
  const [contextMenu, setContextMenu] = useState<{ x: number; y: number; row: ContractResult } | null>(null);
  const contextMenuRef = useRef<HTMLDivElement>(null);
  const titleFetchInFlightRef = useRef<Set<number>>(new Set());

  const handleContextMenu = useCallback((e: React.MouseEvent, row: ContractResult) => {
    e.preventDefault();
    setContextMenu({ x: e.clientX, y: e.clientY, row });
  }, []);

  const copyText = (text: string) => {
    navigator.clipboard.writeText(text);
    addToast(t("copied"), "success", 2000);
    setContextMenu(null);
  };

  // Adjust context menu position
  useEffect(() => {
    if (contextMenu && contextMenuRef.current) {
      const menu = contextMenuRef.current;
      const rect = menu.getBoundingClientRect();
      const padding = 10;
      let x = contextMenu.x;
      let y = contextMenu.y;
      if (x + rect.width > window.innerWidth - padding) x = window.innerWidth - rect.width - padding;
      if (y + rect.height > window.innerHeight - padding) y = window.innerHeight - rect.height - padding;
      x = Math.max(padding, x);
      y = Math.max(padding, y);
      menu.style.left = `${x}px`;
      menu.style.top = `${y}px`;
    }
  }, [contextMenu]);

  useEffect(() => {
    if (!scanning && results.length > 0) {
      setLastScanTs(Date.now());
    }
  }, [results, scanning]);

  useEffect(() => {
    const timer = window.setInterval(() => {
      setCacheNowTs(Date.now());
    }, 1000);
    return () => window.clearInterval(timer);
  }, []);

  useEffect(() => {
    if (!ignoredModalOpen) {
      setIgnoredSearch("");
      setIgnoredTab("all");
      setIgnoredSelectedKeys(new Set());
    }
  }, [ignoredModalOpen]);

  useEffect(() => {
    try {
      const raw = localStorage.getItem(CONTRACT_COLUMN_PREFS_STORAGE_KEY);
      if (!raw) return;
      const parsed = JSON.parse(raw) as {
        order?: SortKey[];
        hidden?: SortKey[];
        widths?: Partial<Record<SortKey, number>>;
        pinned?: SortKey[];
      };
      const available = new Set(baseColumnDefs.map((col) => col.key));
      const defaultOrder = baseColumnDefs.map((col) => col.key);
      const nextOrder = (parsed.order ?? []).filter((key) => available.has(key));
      for (const key of defaultOrder) {
        if (!nextOrder.includes(key)) nextOrder.push(key);
      }
      const nextHidden = new Set((parsed.hidden ?? []).filter((key) => available.has(key)));
      const nextPinned = new Set((parsed.pinned ?? []).filter((key) => available.has(key)));
      const nextWidths: Partial<Record<SortKey, number>> = {};
      for (const [key, value] of Object.entries(parsed.widths ?? {}) as [SortKey, number][]) {
        if (available.has(key) && Number.isFinite(value)) {
          nextWidths[key] = Math.max(44, Math.min(520, Math.round(value)));
        }
      }
      setColumnOrder(nextOrder);
      setHiddenColumns(nextHidden);
      setPinnedColumns(nextPinned);
      setColumnWidths(nextWidths);
    } catch {
      // ignore broken local preferences
    }
  }, []);

  useEffect(() => {
    // Persist only after a real user change, so `raw === null` reliably means
    // "never configured" and the decide-tier default is not masked by a write
    // this component made on mount.
    if (!columnsUserTouchedRef.current) return;
    try {
      localStorage.setItem(
        CONTRACT_COLUMN_PREFS_STORAGE_KEY,
        JSON.stringify({
          order: columnOrder,
          hidden: [...hiddenColumns],
          widths: columnWidths,
          pinned: [...pinnedColumns],
        }),
      );
    } catch {
      // ignore storage failures
    }
  }, [columnOrder, hiddenColumns, columnWidths, pinnedColumns]);

  useEffect(() => {
    setIgnoredSelectedKeys((prev) => {
      if (prev.size === 0) return prev;
      const next = new Set<string>();
      for (const key of prev) {
        if (hiddenMap[key]) next.add(key);
      }
      return next.size === prev.size ? prev : next;
    });
  }, [hiddenMap]);

  const effectiveTitle = useCallback(
    (row: ContractResult) => resolvedTitles[row.ContractID] ?? row.Title,
    [resolvedTitles],
  );

  const columnDefs = useMemo(() => {
    const byKey = new Map(baseColumnDefs.map((col) => [col.key, col] as const));
    const ordered = columnOrder
      .map((key) => byKey.get(key))
      .filter((col): col is ContractColumnDef => Boolean(col));
    for (const col of baseColumnDefs) {
      if (!ordered.some((existing) => existing.key === col.key)) ordered.push(col);
    }
    return ordered
      .filter((col) => !hiddenColumns.has(col.key))
      .map((col) => ({
        ...col,
        widthPx: columnWidths[col.key] ?? contractColumnDefaultWidthPx(col.width),
        pinned: pinnedColumns.has(col.key),
      }))
      .sort((a, b) => {
        if (a.pinned === b.pinned) return 0;
        return a.pinned ? -1 : 1;
      });
  }, [columnOrder, columnWidths, hiddenColumns, pinnedColumns]);

  const pinnedLeftByKey = useMemo(() => {
    let left = 0;
    const offsets = new Map<SortKey, number>();
    for (const col of columnDefs) {
      if (!col.pinned) continue;
      offsets.set(col.key, left);
      left += col.widthPx ?? contractColumnDefaultWidthPx(col.width);
    }
    return offsets;
  }, [columnDefs]);

  const setColumnWidth = useCallback((key: SortKey, widthPx: number) => {
    columnsUserTouchedRef.current = true;
    setColumnWidths((prev) => ({
      ...prev,
      [key]: Math.max(44, Math.min(520, Math.round(widthPx))),
    }));
  }, []);

  const resetColumns = useCallback(() => {
    columnsUserTouchedRef.current = true;
    // "Reset" restores the decide tier, not every column.
    setColumnOrder(CONTRACT_DECIDE_ORDER);
    setHiddenColumns(
      new Set(CONTRACT_DECIDE_ORDER.filter((key) => !CONTRACT_DECIDE_COLUMNS.includes(key))),
    );
    setColumnWidths({});
    setPinnedColumns(new Set());
  }, []);

  const toggleColumnVisibility = useCallback((key: SortKey, visible: boolean) => {
    columnsUserTouchedRef.current = true;
    setHiddenColumns((prev) => {
      const next = new Set(prev);
      if (visible) next.delete(key);
      else if (columnDefs.length > 1) next.add(key);
      return next;
    });
  }, [columnDefs.length]);

  const toggleColumnPin = useCallback((key: SortKey) => {
    columnsUserTouchedRef.current = true;
    setPinnedColumns((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }, []);

  const moveColumn = useCallback((key: SortKey, delta: -1 | 1) => {
    columnsUserTouchedRef.current = true;
    setColumnOrder((prev) => {
      const next = [...prev];
      const idx = next.indexOf(key);
      if (idx < 0) return prev;
      const target = Math.max(0, Math.min(next.length - 1, idx + delta));
      if (target === idx) return prev;
      next.splice(idx, 1);
      next.splice(target, 0, key);
      return next;
    });
  }, []);

  const dropColumn = useCallback((fromKey: SortKey, toKey: SortKey) => {
    if (fromKey === toKey) return;
    columnsUserTouchedRef.current = true;
    setColumnOrder((prev) => {
      const next = [...prev];
      const from = next.indexOf(fromKey);
      const to = next.indexOf(toKey);
      if (from < 0 || to < 0) return prev;
      next.splice(from, 1);
      next.splice(to, 0, fromKey);
      return next;
    });
  }, []);

  const startColumnResize = useCallback((key: SortKey, event: import("react").MouseEvent) => {
    event.preventDefault();
    event.stopPropagation();
    const startX = event.clientX;
    const startWidth =
      columnWidths[key] ??
      contractColumnDefaultWidthPx(baseColumnDefs.find((col) => col.key === key)?.width ?? "");
    const onMove = (moveEvent: MouseEvent) => setColumnWidth(key, startWidth + moveEvent.clientX - startX);
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }, [columnWidths, setColumnWidth]);

  const filtered = useMemo(() => {
    if (Object.values(filters).every((v) => !v)) return results;
    return results.filter((row) => {
      for (const col of columnDefs) {
        const fval = filters[col.key];
        if (!fval) continue;
        const cellVal = col.key === "Title" ? effectiveTitle(row) : row[col.key];
        if (col.numeric) {
          // Support filters: "100-500" (range), ">100", ">=100", "<500", "<=500", "=100" (exact), or plain number (>= threshold)
          const num = numericCellValue(row, col.key);
          const trimmed = fval.trim();
          if (trimmed.includes("-") && !trimmed.startsWith("-")) {
            // Range: "100-500"
            const [minS, maxS] = trimmed.split("-");
            const min = parseFloat(minS);
            const max = parseFloat(maxS);
            if (!isNaN(min) && !isNaN(max) && (num < min || num > max)) return false;
          } else if (trimmed.startsWith(">=")) {
            const min = parseFloat(trimmed.slice(2));
            if (!isNaN(min) && num < min) return false;
          } else if (trimmed.startsWith(">")) {
            const min = parseFloat(trimmed.slice(1));
            if (!isNaN(min) && num <= min) return false;
          } else if (trimmed.startsWith("<=")) {
            const max = parseFloat(trimmed.slice(2));
            if (!isNaN(max) && num > max) return false;
          } else if (trimmed.startsWith("<")) {
            const max = parseFloat(trimmed.slice(1));
            if (!isNaN(max) && num >= max) return false;
          } else if (trimmed.startsWith("=")) {
            // Exact match
            const target = parseFloat(trimmed.slice(1));
            if (!isNaN(target) && num !== target) return false;
          } else {
            // Plain number: treat as >= (minimum threshold)
            const min = parseFloat(trimmed);
            if (!isNaN(min) && num < min) return false;
          }
        } else {
          if (!String(cellVal).toLowerCase().includes(fval.toLowerCase())) return false;
        }
      }
      return true;
    });
  }, [columnDefs, effectiveTitle, filters, results]);

  const sorted = useMemo(() => {
    const copy = [...filtered];
    const currentCol = columnDefs.find((c) => c.key === sortKey);
    const numericSort = !!currentCol?.numeric;
    copy.sort((a, b) => {
      const av = sortKey === "Title" ? effectiveTitle(a) : a[sortKey];
      const bv = sortKey === "Title" ? effectiveTitle(b) : b[sortKey];
      if (numericSort) {
        const an = numericCellValue(a, sortKey);
        const bn = numericCellValue(b, sortKey);
        return sortDir === "asc" ? an - bn : bn - an;
      }
      return sortDir === "asc"
        ? String(av).localeCompare(String(bv))
        : String(bv).localeCompare(String(av));
    });
    return copy;
  }, [columnDefs, effectiveTitle, filtered, sortDir, sortKey]);

  const displaySorted = useMemo(() => {
    if (showHiddenRows) return sorted;
    return sorted.filter((row) => !hiddenMap[rowKey(row)]);
  }, [hiddenMap, showHiddenRows, sorted]);

  useEffect(() => {
    const aliveIDs = new Set(results.map((row) => row.ContractID));
    setResolvedTitles((prev) => {
      let changed = false;
      const next: Record<number, string> = {};
      for (const [k, v] of Object.entries(prev)) {
        const id = Number(k);
        if (aliveIDs.has(id)) {
          next[id] = v;
        } else {
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, [results]);

  useEffect(() => {
    if (scanning) return;
    const lookAheadRows = displaySorted.slice(0, 25);
    const queue = lookAheadRows
      .map((row) => row.ContractID)
      .filter(
        (id) =>
          !resolvedTitles[id] &&
          !titleFetchInFlightRef.current.has(id),
      );
    if (queue.length === 0) return;

    for (const id of queue) {
      titleFetchInFlightRef.current.add(id);
    }

    let canceled = false;
    let cursor = 0;
    const workerCount = Math.min(3, queue.length);

    const runWorker = async () => {
      while (true) {
        if (canceled) return;
        const idx = cursor++;
        if (idx >= queue.length) return;
        const contractID = queue[idx];
        try {
          const details = await getContractDetails(contractID);
          if (canceled) return;
          const title = buildContractTitleFromItems(details.items ?? []);
          if (title) {
            setResolvedTitles((prev) =>
              prev[contractID] === title
                ? prev
                : { ...prev, [contractID]: title },
            );
          }
        } catch {
          // best effort: keep original scan title if details endpoint fails
        } finally {
          titleFetchInFlightRef.current.delete(contractID);
        }
      }
    };

    for (let i = 0; i < workerCount; i++) {
      void runWorker();
    }

    return () => {
      canceled = true;
    };
  }, [displaySorted, resolvedTitles, scanning]);

  const cacheView = useMemo(
    () => mapServerCacheMeta(cacheMeta, t("hiddenScopeContractScan"), 1, lastScanTs),
    [cacheMeta, lastScanTs, t],
  );
  const cacheSecondsLeft = useMemo(
    () => Math.floor((cacheView.nextExpiryAt - cacheNowTs) / 1000),
    [cacheNowTs, cacheView.nextExpiryAt],
  );
  const cacheBadgeText = useMemo(() => {
    if (cacheSecondsLeft <= 0) return t("cacheStale");
    return t("cacheLabel", { time: formatCountdown(cacheSecondsLeft) });
  }, [cacheSecondsLeft, t]);

  const refreshHiddenStates = useCallback(
    async (currentRevision?: number) => {
      try {
        const resp = await getStationTradeStates({
          tab: tradeStateTab,
          currentRevision,
        });
        const states = Array.isArray(resp.states) ? resp.states : [];
        const byStateKey = new Map<string, ContractResult>();
        for (const row of results) {
          const ids = contractStateIDs(row);
          byStateKey.set(tradeStateIndexKey(ids.typeID, ids.stationID, ids.regionID), row);
        }
        setHiddenMap((prev) => {
          const next: Record<string, HiddenContractEntry> = {};
          for (const s of states) {
            const stateKey = tradeStateIndexKey(s.type_id, s.station_id, s.region_id);
            const row = byStateKey.get(stateKey);
            const key = row ? rowKey(row) : stateKey;
            const prevEntry = prev[key];
            next[key] = {
              key,
              mode: s.mode,
              updatedAt: s.updated_at,
              title: row
                ? effectiveTitle(row)
                : prevEntry?.title ?? t("hiddenContractFallback", { id: s.type_id }),
              stationName: row?.StationName ?? prevEntry?.stationName ?? t("hiddenUnknown"),
              stateTypeID: s.type_id,
              stateStationID: s.station_id,
              stateRegionID: s.region_id,
            };
          }
          return next;
        });
      } catch {
        // best effort
      }
    },
    [effectiveTitle, results, t, tradeStateTab],
  );

  useEffect(() => {
    if (scanning) return;
    void refreshHiddenStates(cacheView.currentRevision);
  }, [cacheView.currentRevision, refreshHiddenStates, scanning, results]);

  const summary = useMemo(() => {
    if (displaySorted.length === 0) return null;
    const totalProfit = displaySorted.reduce((sum, r) => sum + r.Profit, 0);
    const totalExpected = displaySorted.reduce((sum, r) => sum + (r.ExpectedProfit ?? r.Profit), 0);
    const avgMargin =
      displaySorted.reduce((sum, r) => sum + (r.ExpectedMarginPercent ?? r.MarginPercent), 0) /
      displaySorted.length;
    return { totalProfit, totalExpected, avgMargin, count: displaySorted.length };
  }, [displaySorted]);

  const toggleSort = (key: SortKey) => {
    if (sortKey === key) {
      setSortDir((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setSortKey(key);
      setSortDir("desc");
    }
  };

  const hasActiveFilters = Object.values(filters).some((v) => !!v);

  const formatCell = (col: (typeof columnDefs)[number], row: ContractResult): string => {
    const val = col.key === "Title" ? effectiveTitle(row) : row[col.key];
    if (val == null || val === "") return "\u2014";
    if (
      col.key === "Price" ||
      col.key === "MarketValue" ||
      col.key === "Profit" ||
      col.key === "ExpectedProfit" ||
      col.key === "ProfitPerJump"
    ) {
      return formatISK(val as number);
    }
    if (col.key === "MarginPercent") return formatMargin((row.ExpectedMarginPercent ?? row.MarginPercent) as number);
    if (col.key === "SellConfidence") return `${(val as number).toFixed(1)}%`;
    if (col.key === "Volume") return (val as number).toFixed(1);
    if (col.key === "EstLiquidationDays") return (val as number).toFixed(1);
    if (typeof val === "number") return val.toLocaleString("ru-RU");
    return String(val);
  };

  const exportCSV = () => {
    const header = columnDefs.map((c) => t(c.labelKey)).join(",");
    const csvRows = displaySorted.map((row) =>
      columnDefs.map((col) => {
        const val = col.numeric
          ? numericCellValue(row, col.key)
          : col.key === "Title"
            ? effectiveTitle(row)
            : row[col.key];
        const str = String(val);
        return str.includes(",") ? `"${str}"` : str;
      }).join(",")
    );
    const csv = [header, ...csvRows].join("\n");
    const blob = new Blob(["\uFEFF" + csv], { type: "text/csv;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `eve-contracts-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const setRowHiddenState = useCallback(
    async (row: ContractResult, mode: HiddenMode) => {
      const key = rowKey(row);
      const ids = contractStateIDs(row);
      const entry: HiddenContractEntry = {
        key,
        mode,
        updatedAt: new Date().toISOString(),
        title: effectiveTitle(row),
        stationName: row.StationName,
        stateTypeID: ids.typeID,
        stateStationID: ids.stationID,
        stateRegionID: ids.regionID,
      };
      setHiddenMap((prev) => ({ ...prev, [key]: entry }));
      setContextMenu(null);
      try {
        await setStationTradeState({
          tab: tradeStateTab,
          type_id: ids.typeID,
          station_id: ids.stationID,
          region_id: ids.regionID,
          mode,
          until_revision: mode === "done" ? cacheView.currentRevision : 0,
        });
      } catch {
        addToast(t("hiddenStateSaveFailed"), "error", 2600);
        void refreshHiddenStates(cacheView.currentRevision);
      }
    },
    [
      addToast,
      cacheView.currentRevision,
      effectiveTitle,
      refreshHiddenStates,
      t,
      tradeStateTab,
    ],
  );

  const unhideRowsByKeys = useCallback(
    async (keys: string[]) => {
      if (keys.length === 0) return;
      const unique = [...new Set(keys)];
      const payload = unique
        .map((k) => hiddenMap[k])
        .filter(Boolean)
        .map((e) => ({
          type_id: e.stateTypeID,
          station_id: e.stateStationID,
          region_id: e.stateRegionID,
        }));
      setHiddenMap((prev) => {
        const next = { ...prev };
        let changed = false;
        for (const key of unique) {
          if (next[key]) {
            delete next[key];
            changed = true;
          }
        }
        return changed ? next : prev;
      });
      setIgnoredSelectedKeys((prev) => {
        const next = new Set(prev);
        for (const key of unique) next.delete(key);
        return next;
      });
      try {
        if (payload.length > 0) {
          await deleteStationTradeStates({ tab: tradeStateTab, keys: payload });
        }
      } catch {
        addToast(t("hiddenStateUnhideFailed"), "error", 2600);
        void refreshHiddenStates(cacheView.currentRevision);
      }
    },
    [addToast, cacheView.currentRevision, hiddenMap, refreshHiddenStates, t, tradeStateTab],
  );

  const clearDoneHiddenRows = useCallback(async () => {
    const hasDone = Object.values(hiddenMap).some((h) => h.mode === "done");
    if (!hasDone) return;
    setHiddenMap((prev) => {
      const next: Record<string, HiddenContractEntry> = {};
      for (const [key, entry] of Object.entries(prev)) {
        if (entry.mode !== "done") next[key] = entry;
      }
      return next;
    });
    try {
      await clearStationTradeStates({ tab: tradeStateTab, mode: "done" });
    } catch {
      addToast(t("hiddenStateClearDoneFailed"), "error", 2600);
      void refreshHiddenStates(cacheView.currentRevision);
    }
  }, [addToast, cacheView.currentRevision, hiddenMap, refreshHiddenStates, t, tradeStateTab]);

  const clearAllHiddenRows = useCallback(async () => {
    if (Object.keys(hiddenMap).length === 0) return;
    setHiddenMap({});
    setIgnoredSelectedKeys(new Set());
    try {
      await clearStationTradeStates({ tab: tradeStateTab });
    } catch {
      addToast(t("hiddenStateClearAllFailed"), "error", 2600);
      void refreshHiddenStates(cacheView.currentRevision);
    }
  }, [addToast, cacheView.currentRevision, hiddenMap, refreshHiddenStates, t, tradeStateTab]);

  const handleRebootCache = useCallback(async () => {
    if (cacheRebooting) return;
    setCacheRebooting(true);
    try {
      const res = await rebootStationCache();
      setLastScanTs(Date.now());
      addToast(t("cacheRebooted", { count: res.cleared }), "success", 2400);
      addToast(t("cacheRebootRescanHint"), "info", 2600);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : t("cacheRebootFailed");
      addToast(msg, "error", 2800);
    } finally {
      setCacheRebooting(false);
    }
  }, [addToast, cacheRebooting, t]);

  const hiddenEntries = useMemo(
    () =>
      Object.values(hiddenMap).sort((a, b) =>
        b.updatedAt.localeCompare(a.updatedAt),
      ),
    [hiddenMap],
  );
  const hiddenCounts = useMemo(() => {
    let done = 0;
    let ignored = 0;
    for (const row of hiddenEntries) {
      if (row.mode === "done") done++;
      if (row.mode === "ignored") ignored++;
    }
    return { total: hiddenEntries.length, done, ignored };
  }, [hiddenEntries]);
  const filteredHiddenEntries = useMemo(() => {
    const q = ignoredSearch.trim().toLowerCase();
    return hiddenEntries.filter((entry) => {
      if (ignoredTab !== "all" && entry.mode !== ignoredTab) return false;
      if (!q) return true;
      return (
        entry.title.toLowerCase().includes(q) ||
        entry.stationName.toLowerCase().includes(q)
      );
    });
  }, [hiddenEntries, ignoredSearch, ignoredTab]);
  const contextHiddenEntry = contextMenu
    ? hiddenMap[rowKey(contextMenu.row)]
    : undefined;

  return (
    <div className="flex-1 flex flex-col min-h-0">
      {/* Toolbar */}
      <div className="shrink-0 flex items-center gap-1.5 px-2 py-1.5 text-xs">
        <div className="flex items-center gap-2 text-fg-tertiary">
          {scanning ? (
            <span className="flex items-center gap-2">
              <span className="w-2 h-2 rounded-full bg-eve-accent animate-pulse" />
              {progress}
            </span>
          ) : results.length > 0 ? (
            filtered.length !== results.length
              ? t("showing", { shown: filtered.length, total: results.length })
              : t("foundContracts", { count: results.length })
          ) : null}
          {!scanning && results.length > 0 && hiddenCounts.total > 0 && (
            <span className="text-fg-tertiary">
              |{" "}
              {t("hiddenVisibleSummary", {
                visible: displaySorted.length,
                hidden: hiddenCounts.total,
              })}
            </span>
          )}
          {!scanning && results.length > 0 && cacheSecondsLeft <= 0 && (
            <span className="text-loss">| {t("cacheStaleHint")}</span>
          )}
        </div>
        <div className="flex-1" />
        {results.length > 0 && !scanning && (
          <>
            <label className="inline-flex h-7 items-center gap-1.5 px-2 rounded-md text-xs text-fg-secondary hover:bg-surface-2 cursor-pointer">
              <input
                type="checkbox"
                checked={showHiddenRows}
                onChange={(e) => setShowHiddenRows(e.target.checked)}
                className="accent-eve-accent"
              />
              <span>{t("showHidden")}</span>
            </label>
            <button
              type="button"
              onClick={() => setIgnoredModalOpen(true)}
              className="h-7 rounded-md px-2 text-xs text-fg-secondary hover:bg-surface-2 hover:text-fg transition-colors"
              title={t("hiddenOpenManagerTitle")}
            >
              {t("hiddenButton", { count: hiddenCounts.total })}
            </button>
            <button
              type="button"
              onClick={() => {
                void handleRebootCache();
              }}
              disabled={cacheRebooting}
              className={`h-7 rounded-md px-2 text-xs transition-colors disabled:opacity-40 disabled:cursor-not-allowed ${
                cacheSecondsLeft <= 0
                  ? "text-loss hover:bg-loss/10"
                  : "text-fg-secondary hover:bg-surface-2 hover:text-fg"
              }`}
              title={t("cacheHardResetTitle")}
            >
              {cacheRebooting ? t("cacheRebooting") : t("cacheReboot")}
            </button>
            <button
              type="button"
              className={`h-7 rounded-md px-2 text-xs tabular-nums transition-colors ${
                cacheSecondsLeft <= 0
                  ? "bg-loss/10 text-loss"
                  : "bg-surface-2 text-fg-secondary hover:text-fg"
              }`}
              title={`${t("cacheTooltipScope")}: ${cacheView.scopeLabel}\n${t("cacheTooltipRegions")}: ${cacheView.regionCount}\n${t("cacheTooltipLastRefresh")}: ${new Date(cacheView.lastRefreshAt).toLocaleTimeString()}\n${t("cacheTooltipNextExpiry")}: ${new Date(cacheView.nextExpiryAt).toLocaleTimeString()}`}
            >
              {cacheBadgeText}
            </button>
          </>
        )}
        <button
          onClick={() => setShowFilters((v) => !v)}
          className={`h-7 rounded-md px-2 text-xs transition-colors cursor-pointer
            ${showFilters ? "bg-eve-accent/15 text-eve-accent" : "text-fg-secondary hover:bg-surface-2 hover:text-fg"}`}
        >
          ⊞
        </button>
        {hasActiveFilters && (
          <button
            onClick={() => setFilters({})}
            className="h-7 rounded-md px-2 text-xs text-fg-secondary hover:bg-surface-2 hover:text-fg transition-colors cursor-pointer"
          >
            ✕
          </button>
        )}
        {results.length > 0 && (
          <button
            onClick={exportCSV}
            className="h-7 rounded-md px-2 text-xs text-fg-secondary hover:bg-surface-2 hover:text-fg transition-colors cursor-pointer"
          >
            CSV
          </button>
        )}
        <button
          type="button"
          onClick={() => setShowColumnPanel((value) => !value)}
          className={`h-7 rounded-md px-2 text-xs cursor-pointer transition-colors ${
            showColumnPanel
              ? "bg-eve-accent/15 text-eve-accent"
              : "text-fg-secondary hover:bg-surface-2 hover:text-fg"
          }`}
        >
          Columns
        </button>
      </div>

      {showColumnPanel && (
        <div className="mx-2 mb-2 rounded-[10px] bg-surface-1 p-2 text-xs">
          <div className="mb-2 flex items-center gap-2">
            <span className="text-[11px] text-fg-tertiary">Contract columns</span>
            <div className="flex-1" />
            <button
              type="button"
              onClick={() => {
                columnsUserTouchedRef.current = true;
                setHiddenColumns(new Set());
              }}
              className="h-6 rounded-md px-2 text-[11px] text-fg-secondary hover:bg-surface-2 hover:text-fg"
            >
              Show all
            </button>
            <button
              type="button"
              onClick={resetColumns}
              className="h-6 rounded-md px-2 text-[11px] text-fg-secondary hover:bg-surface-2 hover:text-fg"
            >
              Reset
            </button>
          </div>
          <div className="grid gap-1 md:grid-cols-2 xl:grid-cols-3">
            {baseColumnDefs
              .slice()
              .sort((a, b) => columnOrder.indexOf(a.key) - columnOrder.indexOf(b.key))
              .map((col) => {
                const visible = !hiddenColumns.has(col.key);
                const pinned = pinnedColumns.has(col.key);
                return (
                  <div
                    key={col.key}
                    draggable
                    onDragStart={() => setDraggedColumnKey(col.key)}
                    onDragOver={(event) => event.preventDefault()}
                    onDrop={() => {
                      if (draggedColumnKey) dropColumn(draggedColumnKey, col.key);
                      setDraggedColumnKey(null);
                    }}
                    onDragEnd={() => setDraggedColumnKey(null)}
                    className="flex items-center gap-2 rounded-md bg-surface-2/60 px-2 py-1"
                  >
                    <span className="cursor-grab text-fg-tertiary">::</span>
                    <input
                      type="checkbox"
                      checked={visible}
                      onChange={(event) => toggleColumnVisibility(col.key, event.target.checked)}
                      className="accent-eve-accent"
                    />
                    <button type="button" onClick={() => moveColumn(col.key, -1)} className="text-fg-tertiary hover:text-eve-accent">&lt;</button>
                    <button type="button" onClick={() => moveColumn(col.key, 1)} className="text-fg-tertiary hover:text-eve-accent">&gt;</button>
                    <span className="min-w-0 flex-1 truncate text-fg">{t(col.labelKey)}</span>
                    <button
                      type="button"
                      onClick={() => toggleColumnPin(col.key)}
                      className={`rounded px-1.5 py-0.5 text-[10px] ${
                        pinned ? "bg-eve-accent/15 text-eve-accent" : "text-fg-tertiary hover:bg-surface-2 hover:text-fg"
                      }`}
                    >
                      Pin
                    </button>
                    <input
                      type="number"
                      min={44}
                      max={520}
                      value={columnWidths[col.key] ?? contractColumnDefaultWidthPx(col.width)}
                      onChange={(event) => setColumnWidth(col.key, Number(event.target.value))}
                      className="h-6 w-16 rounded-md border border-eve-border bg-surface-0 px-1 text-right tabular-nums text-fg outline-none focus:border-eve-accent"
                    />
                  </div>
                );
              })}
          </div>
        </div>
      )}

      {/* Table */}
      <div className="flex-1 min-h-0 overflow-auto table-scroll-wrapper table-scroll-container">
        <table className="w-full text-sm">
          <thead className="sticky top-0 z-10">
            <tr className="bg-surface-1 border-b border-eve-border">
              {columnDefs.map((col) => (
                <th
                  key={col.key}
                  onClick={() => toggleSort(col.key)}
                  style={contractColumnWidthStyle(col, col.pinned ? pinnedLeftByKey.get(col.key) : undefined)}
                  className={`relative px-3 py-2 ${col.numeric ? "text-right" : "text-left"} text-xs font-medium cursor-pointer select-none
                             hover:text-fg transition-colors ${
                               col.pinned ? "sticky z-20 bg-surface-1 shadow-[1px_0_0_rgba(255,255,255,0.06)]" : ""
                             } ${
                               sortKey === col.key ? "text-fg" : "text-fg-tertiary"
                             }`}
                >
                  {t(col.labelKey)}
                  {sortKey === col.key && (
                    <span className="ml-1 text-eve-accent">{sortDir === "asc" ? "▲" : "▼"}</span>
                  )}
                  <span
                    role="separator"
                    aria-orientation="vertical"
                    onMouseDown={(event) => startColumnResize(col.key, event)}
                    className="absolute right-0 top-1/2 h-5 w-1 -translate-y-1/2 cursor-col-resize hover:bg-eve-accent/50"
                  />
                </th>
              ))}
            </tr>
            {showFilters && (
              <tr className="bg-surface-1 border-b border-eve-border">
                {columnDefs.map((col) => (
                  <th
                    key={col.key}
                    style={contractColumnWidthStyle(col, col.pinned ? pinnedLeftByKey.get(col.key) : undefined)}
                    className={`px-1 py-1 ${col.pinned ? "sticky z-20 bg-surface-2/95 shadow-[4px_0_0_rgba(0,0,0,0.25)]" : ""}`}
                  >
                    <input
                      type="text"
                      value={filters[col.key] ?? ""}
                      onChange={(e) => setFilters((f) => ({ ...f, [col.key]: e.target.value }))}
                      placeholder={col.numeric ? "e.g. >100" : t("filterPlaceholder")}
                      className="w-full px-2 py-0.5 bg-surface-0 border border-eve-border rounded-md
                                 text-fg text-xs tabular-nums placeholder:text-fg-tertiary/50
                                 focus:outline-none focus:border-eve-accent/50 transition-colors"
                    />
                  </th>
                ))}
              </tr>
            )}
          </thead>
          <tbody>
            {displaySorted.map((row) => (
              <tr
                key={rowKey(row)}
                onClick={() => setSelectedContract(row)}
                onContextMenu={(e) => handleContextMenu(e, row)}
                className={`border-b border-eve-border/40 bg-surface-0 hover:bg-surface-2/70 transition-colors cursor-pointer ${
                  hiddenMap[rowKey(row)] ? "opacity-60" : ""
                }`}
              >
                {columnDefs.map((col) => (
                  <td
                    key={col.key}
                    style={contractColumnWidthStyle(col, col.pinned ? pinnedLeftByKey.get(col.key) : undefined)}
                    className={`px-3 py-1.5 truncate ${col.numeric ? "text-right tabular-nums" : ""} ${
                      col.pinned ? "sticky z-10 bg-inherit shadow-[1px_0_0_rgba(255,255,255,0.06)]" : ""
                    } ${
                      contractCellToneClass(col, row)
                    }`}
                  >
                    {col.key === "Title" ? (
                      <div className="flex items-center gap-1.5 min-w-0">
                        <span className="truncate font-ui text-fg">{formatCell(col, row)}</span>
                        {row.HasContraband && (
                          <span
                            title={`Contraband item(s) in contract${row.ContrabandQty ? `: ${row.ContrabandQty.toLocaleString()} units` : ""}. Check hauling route before accepting.`}
                            className="shrink-0 inline-flex items-center px-1 py-0.5 rounded bg-loss/15 text-loss text-[10px] leading-none font-medium"
                          >
                            CONTRA
                          </span>
                        )}
                      </div>
                    ) : (
                      formatCell(col, row)
                    )}
                  </td>
                ))}
              </tr>
            ))}
            {displaySorted.length === 0 && !scanning && (
              <tr>
                <td colSpan={columnDefs.length} className="p-0">
                  {results.length > 0 && hiddenCounts.total > 0 && !showHiddenRows ? (
                    <div className="p-6 text-center text-sm text-fg-tertiary">
                      {t("hiddenAllRowsPrefix")}{" "}
                      <span className="text-eve-accent">{t("showHidden")}</span>{" "}
                      {t("hiddenAllRowsOrOpen")}{" "}
                      <span className="text-eve-accent">
                        {t("hiddenButton", { count: hiddenCounts.total })}
                      </span>
                      .
                    </div>
                  ) : (
                    <EmptyState
                      reason={emptyReason}
                      hints={filterHints}
                      wikiSlug="Contract-Arbitrage"
                    />
                  )}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      {/* Summary footer */}
      {summary && displaySorted.length > 0 && (
        <div className="shrink-0 flex items-center gap-6 px-3 py-1.5 border-t border-eve-border text-xs">
          <span className="text-fg-tertiary">
            {t("totalProfit")}:{" "}
            <span className="text-eve-accent tabular-nums font-semibold">{formatISK(summary.totalProfit)}</span>
          </span>
          <span className="text-fg-tertiary">
            {t("colContractExpectedProfit")}:{" "}
            <span className="text-profit tabular-nums font-semibold">{formatISK(summary.totalExpected)}</span>
          </span>
          <span className="text-fg-tertiary">
            {t("avgMargin")}:{" "}
            <span className="text-eve-accent tabular-nums font-semibold">{formatMargin(summary.avgMargin)}</span>
          </span>
        </div>
      )}

      {/* Context menu */}
      {contextMenu && (
        <>
          <div className="fixed inset-0 z-50" onClick={() => setContextMenu(null)} />
          <div
            ref={contextMenuRef}
            className="fixed z-50 bg-surface-1 rounded-[10px] shadow-xl py-1 min-w-[200px]"
            style={{ left: contextMenu.x, top: contextMenu.y }}
          >
            <ContextItem label={t("copyItem")} onClick={() => copyText(effectiveTitle(contextMenu.row))} />
            <ContextItem label={t("copyStation")} onClick={() => copyText(contextMenu.row.StationName)} />
            <ContextItem label={t("copyContractID")} onClick={() => copyText(String(contextMenu.row.ContractID))} />
            <div className="h-px bg-eve-border my-1" />
            {contextHiddenEntry ? (
              <ContextItem
                label={t("hiddenContextUnhide")}
                onClick={() => {
                  void unhideRowsByKeys([contextHiddenEntry.key]);
                  setContextMenu(null);
                }}
              />
            ) : (
              <>
                <ContextItem
                  label={t("hiddenContextMarkDone")}
                  onClick={() => {
                    void setRowHiddenState(contextMenu.row, "done");
                  }}
                />
                <ContextItem
                  label={t("hiddenContextIgnore")}
                  onClick={() => {
                    void setRowHiddenState(contextMenu.row, "ignored");
                  }}
                />
              </>
            )}
            <div className="h-px bg-eve-border my-1" />
            {/* EVE UI actions */}
            {isLoggedIn && (
              <>
                <ContextItem
                  label={t("openContract")}
                  onClick={async () => {
                    try {
                      await openContractInGame(contextMenu.row.ContractID);
                      addToast(t("actionSuccess"), "success", 2000);
                    } catch (err: any) {
                      const { messageKey, duration } = handleEveUIError(err);
                      addToast(t(messageKey), "error", duration);
                    }
                    setContextMenu(null);
                  }}
                />
                <div className="h-px bg-eve-border my-1" />
              </>
            )}
            <ContextItem
              label={t("openInEveref")}
              onClick={() => { window.open(`https://everef.net/contract/${contextMenu.row.ContractID}`, "_blank", "noopener,noreferrer"); setContextMenu(null); }}
            />
          </div>
        </>
      )}

      {ignoredModalOpen && (
        <>
          <div
            className="fixed inset-0 z-[60] bg-black/60 backdrop-blur-sm"
            onClick={() => setIgnoredModalOpen(false)}
          />
          <div className="fixed z-[61] left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 w-[min(980px,92vw)] h-[min(680px,88vh)] rounded-[10px] bg-surface-1 shadow-xl p-3 flex flex-col">
            <div className="flex items-center justify-between gap-3">
              <div>
                <h3 className="text-sm text-fg font-semibold">
                  {t("hiddenContractsTitle")}
                </h3>
                <p className="text-[11px] text-fg-tertiary mt-0.5">
                  {t("hiddenSummary", {
                    done: hiddenCounts.done,
                    ignored: hiddenCounts.ignored,
                    total: hiddenCounts.total,
                  })}
                </p>
              </div>
              <button
                type="button"
                onClick={() => setIgnoredModalOpen(false)}
                className="h-7 rounded-md px-2 text-xs text-fg-secondary hover:bg-surface-2 hover:text-fg transition-colors"
              >
                {t("close")}
              </button>
            </div>

            <div className="mt-3 flex flex-wrap items-center gap-2">
              <input
                value={ignoredSearch}
                onChange={(e) => setIgnoredSearch(e.target.value)}
                placeholder={t("hiddenSearchTitleOrStation")}
                className="h-7 px-2 min-w-[240px] rounded-md border border-eve-border bg-surface-0 text-fg text-xs outline-none focus:border-eve-accent"
              />
              <div className="flex items-center gap-1">
                {(["all", "done", "ignored"] as HiddenFilterTab[]).map((tab) => (
                  <button
                    key={tab}
                    type="button"
                    onClick={() => setIgnoredTab(tab)}
                    className={`h-7 px-2 rounded-md text-xs transition-colors ${
                      ignoredTab === tab
                        ? "bg-eve-accent/15 text-eve-accent"
                        : "text-fg-secondary hover:bg-surface-2 hover:text-fg"
                    }`}
                  >
                    {tab === "all"
                      ? t("hiddenFilterAll")
                      : tab === "done"
                        ? t("hiddenFilterDone")
                        : t("hiddenFilterIgnored")}
                  </button>
                ))}
              </div>
              <div className="flex-1" />
              <button
                type="button"
                onClick={() => {
                  void unhideRowsByKeys([...ignoredSelectedKeys]);
                }}
                disabled={ignoredSelectedKeys.size === 0}
                className="h-7 rounded-md bg-eve-accent px-3 text-xs font-semibold text-eve-on-accent hover:opacity-90 disabled:opacity-40 disabled:cursor-not-allowed"
              >
                {t("hiddenUnignoreSelected")}
              </button>
              <button
                type="button"
                onClick={() => {
                  void clearDoneHiddenRows();
                }}
                disabled={hiddenCounts.done === 0}
                className="h-7 rounded-md px-2 text-xs text-fg-secondary hover:bg-surface-2 hover:text-fg transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
              >
                {t("hiddenClearDone")}
              </button>
              <button
                type="button"
                onClick={() => {
                  void clearAllHiddenRows();
                }}
                disabled={hiddenCounts.total === 0}
                className="h-7 rounded-md px-2 text-xs text-loss hover:bg-loss/10 transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
              >
                {t("hiddenClearAll")}
              </button>
            </div>

            <div className="mt-3 flex-1 min-h-0 bg-surface-0 rounded-md overflow-auto eve-scrollbar">
              {filteredHiddenEntries.length > 0 ? (
                <table className="w-full text-xs">
                  <thead className="sticky top-0 bg-surface-0 border-b border-eve-border/40 text-fg-tertiary">
                    <tr>
                      <th className="w-8 px-2 py-1 text-center">
                        <input
                          type="checkbox"
                          checked={
                            filteredHiddenEntries.length > 0 &&
                            filteredHiddenEntries.every((entry) =>
                              ignoredSelectedKeys.has(entry.key),
                            )
                          }
                          onChange={(e) => {
                            if (!e.target.checked) {
                              setIgnoredSelectedKeys(new Set());
                              return;
                            }
                            setIgnoredSelectedKeys(
                              new Set(filteredHiddenEntries.map((entry) => entry.key)),
                            );
                          }}
                          className="accent-eve-accent"
                        />
                      </th>
                      <th className="px-2 py-1 text-left text-fg-tertiary">
                        {t("colTitle")}
                      </th>
                      <th className="px-2 py-1 text-left text-fg-tertiary">
                        {t("colStation")}
                      </th>
                      <th className="px-2 py-1 text-left text-fg-tertiary">
                        {t("colType")}
                      </th>
                      <th className="px-2 py-1 text-left text-fg-tertiary">
                        {t("updated")}
                      </th>
                      <th className="px-2 py-1 text-right text-fg-tertiary">
                        {t("orderDeskAction")}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {filteredHiddenEntries.map((entry) => (
                      <tr
                        key={entry.key}
                        className="border-b border-eve-border/40 hover:bg-surface-2/70"
                      >
                        <td className="px-2 py-1 text-center">
                          <input
                            type="checkbox"
                            checked={ignoredSelectedKeys.has(entry.key)}
                            onChange={(e) => {
                              setIgnoredSelectedKeys((prev) => {
                                const next = new Set(prev);
                                if (e.target.checked) next.add(entry.key);
                                else next.delete(entry.key);
                                return next;
                              });
                            }}
                            className="accent-eve-accent"
                          />
                        </td>
                        <td className="px-2 py-1 text-fg truncate">{entry.title}</td>
                        <td className="px-2 py-1 text-fg-tertiary">{entry.stationName}</td>
                        <td className="px-2 py-1">
                          <span
                            className={`inline-flex items-center px-1.5 py-0.5 rounded text-[10px] font-medium ${
                              entry.mode === "ignored"
                                ? "bg-loss/15 text-loss"
                                : "bg-eve-accent/15 text-eve-accent"
                            }`}
                          >
                            {entry.mode === "ignored"
                              ? t("hiddenFilterIgnored")
                              : t("hiddenFilterDone")}
                          </span>
                        </td>
                        <td className="px-2 py-1 text-fg-tertiary tabular-nums">
                          {new Date(entry.updatedAt).toLocaleString()}
                        </td>
                        <td className="px-2 py-1 text-right">
                          <button
                            type="button"
                            onClick={() => {
                              void unhideRowsByKeys([entry.key]);
                            }}
                            className="h-6 rounded-md px-2 text-[11px] text-eve-accent hover:bg-eve-accent/15 transition-colors"
                          >
                            {t("hiddenUnignore")}
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              ) : (
                <div className="h-full flex items-center justify-center text-fg-tertiary text-xs">
                  {t("hiddenNoRowsForFilter")}
                </div>
              )}
            </div>
          </div>
        </>
      )}

      {/* Contract details popup */}
      <ContractDetailsPopup
        open={!!selectedContract}
        contractID={selectedContract?.ContractID ?? 0}
        contractTitle={selectedContract ? effectiveTitle(selectedContract) : ""}
        contractPrice={selectedContract?.Price ?? 0}
        contractMarketValue={selectedContract?.MarketValue}
        contractProfit={selectedContract?.Profit}
        excludedRigValue={selectedContract?.ExcludedRigValue}
        excludedRigQty={selectedContract?.ExcludedRigQty}
        excludedRigRows={selectedContract?.ExcludedRigRows}
        excludeRigPriceIfShip={excludeRigPriceIfShip}
        pickupStationName={selectedContract?.StationName ?? ""}
        pickupSystemName={selectedContract?.SystemName ?? ""}
        pickupRegionName={selectedContract?.RegionName ?? ""}
        liquidationSystemName={selectedContract?.LiquidationSystemName ?? ""}
        liquidationRegionName={selectedContract?.LiquidationRegionName ?? ""}
        liquidationJumps={selectedContract?.LiquidationJumps}
        totalJumps={selectedContract?.Jumps}
        isLoggedIn={isLoggedIn}
        onClose={() => setSelectedContract(null)}
      />
    </div>
  );
}

function ContextItem({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <div
      onClick={onClick}
      className="px-4 py-1.5 text-sm text-fg hover:bg-eve-accent/20 hover:text-eve-accent cursor-pointer transition-colors"
    >
      {label}
    </div>
  );
}
