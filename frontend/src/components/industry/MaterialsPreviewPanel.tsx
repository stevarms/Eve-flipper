import { Fragment, useCallback, type ReactNode } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { ItemRef } from "@/components/ui/ItemRef";
import { formatISK } from "@/lib/format";
import { useI18n, type TranslationKey } from "@/lib/i18n";
import type { IndustryCoverageMaterialRow } from "@/lib/types";

type MaterialGroup = "buy" | "build" | "have";

// What the user has to do about a row: go buy it, wait for another step in
// the batch to build it, or nothing (already in the hangar).
function groupOf(m: IndustryCoverageMaterialRow): MaterialGroup {
  if ((m.missing_qty ?? 0) > 0) return "buy";
  if (m.status === "build") return "build";
  return "have";
}

const GROUP_ORDER: MaterialGroup[] = ["buy", "build", "have"];
const GROUP_LABEL: Record<MaterialGroup, TranslationKey> = {
  buy: "industryMaterialsGroupBuy",
  build: "industryMaterialsGroupBuild",
  have: "industryMaterialsGroupHave",
};

function buyCost(m: IndustryCoverageMaterialRow): number {
  return Math.max(0, m.missing_qty ?? 0) * Math.max(0, m.unit_cost_isk ?? 0);
}

/**
 * Shared materials-preview drawer used by both:
 *
 *   - Discover (scanner) — the reactive preview of what a committing batch
 *     would require, driven by `previewBatch` output.
 *   - Operations — the committed-plan material_diff, wired through the
 *     `materialDiffToCoverageRows` adapter in `industryHelpers.ts`.
 *
 * The panel is fixed-position at the bottom of the viewport, resizable via
 * a top drag-handle, collapsible via the header chevron, and switches
 * between a "Full" and "Shortfall" view via a tab strip. The parent owns
 * every piece of state (tab, height, collapsed) so both callsites can
 * persist those independently to sessionStorage.
 */
export interface MaterialsPreviewPanelProps {
  /** Full materials list (post-coverage overlay). Presenter picks the tab. */
  materials: IndustryCoverageMaterialRow[];
  /** Filtered to only materials with `missing_qty > 0`. */
  shortfall: IndustryCoverageMaterialRow[];
  /** Optional async state. Operations doesn't need these — the snapshot
   *  arrives with material_diff already populated. */
  loading?: boolean;
  error?: string | null;
  collapsed: boolean;
  onToggleCollapse: () => void;
  activeTab: "full" | "shortfall";
  onTabChange: (t: "full" | "shortfall") => void;
  /** Panel max-height as vh. User-adjustable via the top drag handle.
   *  Clamped 15–80 to keep the panel above the CommitFooter (when present)
   *  and below the top nav. */
  heightVh: number;
  onHeightChange: (vh: number) => void;
  /** Header title. Defaults to "Materials preview" — Discover uses default,
   *  Operations passes "Committed materials" or similar. */
  title?: string;
  /** Right side of the header — action buttons on Operations
   *  (Rebalance / Recalc / Sync BP / Export CSV / Export Multibuy). */
  headerActions?: ReactNode;
  /** Extra bottom offset in pixels. Scanner passes 38 to stack the panel
   *  above its CommitFooter; Operations passes 0 (no footer below). */
  bottomPx?: number;
  /** Presenter-supplied friendly text for the empty state (per tab).
   *  Discover uses "select rows to preview" style; Operations uses
   *  "Nothing missing" / "No materials". Sensible defaults if omitted. */
  emptyFullMessage?: string;
  emptyShortMessage?: string;
  emptyPreloadMessage?: string;
  /** Placeholder for the header note when no data is present yet. */
  emptyHeaderNote?: string;
  /** Render as a card in the page flow instead of the fixed, resizable
   *  bottom drawer. The batch page uses this; Discover keeps the drawer.
   *  Inline ignores collapsed / heightVh / bottomPx. */
  inline?: boolean;
}

export function MaterialsPreviewPanel({
  materials,
  shortfall,
  loading = false,
  error = null,
  collapsed,
  onToggleCollapse,
  activeTab,
  onTabChange,
  heightVh,
  onHeightChange,
  title = "Materials preview",
  headerActions,
  bottomPx = 0,
  emptyFullMessage = "No materials to show.",
  emptyShortMessage = "Nothing missing.",
  emptyPreloadMessage = "Nothing to preview yet.",
  emptyHeaderNote = "nothing to preview",
  inline = false,
}: MaterialsPreviewPanelProps) {
  const { t } = useI18n();
  const fullCount = materials.length;
  const shortCount = shortfall.length;
  const hasAnything = fullCount > 0;
  // Short-first: what you have to buy, priciest first, then what the batch
  // builds itself, then what is already on hand.
  const rows = [...(activeTab === "shortfall" ? shortfall : materials)].sort((a, b) => {
    const g = GROUP_ORDER.indexOf(groupOf(a)) - GROUP_ORDER.indexOf(groupOf(b));
    if (g !== 0) return g;
    const c = buyCost(b) - buyCost(a);
    if (c !== 0) return c;
    return (b.missing_qty ?? 0) - (a.missing_qty ?? 0) || (b.required_qty ?? 0) - (a.required_qty ?? 0);
  });
  const hasCosts = materials.some((m) => (m.unit_cost_isk ?? 0) > 0);
  const totalBuyCost = materials.reduce((sum, m) => sum + buyCost(m), 0);
  const groupStats = new Map<MaterialGroup, { count: number; cost: number }>();
  for (const m of rows) {
    const g = groupOf(m);
    const cur = groupStats.get(g) ?? { count: 0, cost: 0 };
    cur.count += 1;
    cur.cost += buyCost(m);
    groupStats.set(g, cur);
  }
  const colCount = hasCosts ? 7 : 6;

  // Haul volume. The m3 column answers one question — "will what I still
  // have to buy fit in the hauler" — so it is always the MISSING quantity,
  // on both tabs. The full required volume rides along in the tooltip
  // rather than making the column mean two different things per tab.
  const haulM3 = materials.reduce((sum, m) => sum + volumeOf(m, m.missing_qty ?? 0), 0);
  const totalM3 = materials.reduce((sum, m) => sum + volumeOf(m, m.required_qty ?? 0), 0);
  const unknownVolumes = materials.filter(
    (m) => !(m.unit_volume && m.unit_volume > 0) && (m.required_qty ?? 0) > 0,
  ).length;

  const headerNote = loading
    ? "computing…"
    : error
      ? `error — ${error}`
      : hasAnything
        ? `${fullCount} materials, ${shortCount} short`
        : emptyHeaderNote;

  const volumeNote = hasAnything && (haulM3 > 0 || totalM3 > 0) ? `${formatM3(haulM3)} m³ to haul` : "";
  const volumeTitle = [
    `${formatM3(haulM3)} m³ still to buy`,
    `${formatM3(totalM3)} m³ for the whole bill, owned stock included`,
    unknownVolumes > 0 ? `${unknownVolumes} material(s) have no SDE volume and are not counted` : "",
  ]
    .filter(Boolean)
    .join("\n");

  const handleResizeStart = useCallback(
    (e: React.MouseEvent) => {
      e.preventDefault();
      const startY = e.clientY;
      const startVh = heightVh;
      const move = (ev: MouseEvent) => {
        // Drag UP → panel gets bigger. Convert pixel delta to vh so the
        // sensitivity is consistent across viewport heights.
        const deltaVh = ((startY - ev.clientY) / window.innerHeight) * 100;
        const nextVh = Math.max(15, Math.min(80, startVh + deltaVh));
        onHeightChange(nextVh);
      };
      const up = () => {
        window.removeEventListener("mousemove", move);
        window.removeEventListener("mouseup", up);
      };
      window.addEventListener("mousemove", move);
      window.addEventListener("mouseup", up);
    },
    [heightVh, onHeightChange],
  );

  const isCollapsed = inline ? false : collapsed;

  return (
    <div
      className={inline
        ? "rounded-[10px] bg-surface-1 overflow-hidden"
        : "fixed left-0 right-0 z-40 border-t border-eve-border/40 bg-surface-1/95 backdrop-blur shadow-[0_-4px_12px_rgba(0,0,0,0.35)]"}
      style={inline ? undefined : { bottom: `${bottomPx}px` }}
    >
      {/* Drag handle — only when expanded (dragging a collapsed panel has
          no visible effect). */}
      {!inline && !collapsed && (
        <div
          onMouseDown={handleResizeStart}
          className="h-1.5 w-full cursor-ns-resize bg-eve-border/40 hover:bg-eve-accent/50 transition-colors"
          title="Drag to resize preview"
        />
      )}
      <div className="flex items-center justify-between px-3 py-1.5 border-b border-eve-border/40">
        <button
          type="button"
          onClick={inline ? undefined : onToggleCollapse}
          className={`flex items-center gap-2 text-xs text-fg-tertiary ${inline ? "cursor-default" : "hover:text-fg"} transition-colors`}
          title={inline ? undefined : collapsed ? `Expand ${title.toLowerCase()}` : `Collapse ${title.toLowerCase()}`}
        >
          {!inline && (collapsed ? <ChevronRight className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />)}
          {!inline && <span className="text-[11px]">{title}</span>}
          {!inline && <span className="text-fg-tertiary">·</span>}
          <span className={loading ? "text-eve-accent" : error ? "text-loss" : "text-fg"}>
            {headerNote}
          </span>
          {volumeNote && (
            <>
              <span className="text-fg-tertiary">·</span>
              <span className="text-fg tabular-nums" title={volumeTitle}>
                {volumeNote}
              </span>
            </>
          )}
          {hasCosts && totalBuyCost > 0 && (
            <>
              <span className="text-fg-tertiary">·</span>
              <span className="text-fg tabular-nums" title={t("industryMaterialsBuyCostTitle")}>
                {t("industryMaterialsBuyCostTotal", { cost: formatISK(totalBuyCost) })}
              </span>
            </>
          )}
        </button>
        <div className="flex items-center gap-2">
          {!isCollapsed && hasAnything && (
            <div className="flex items-center gap-1">
              <button
                type="button"
                onClick={() => onTabChange("full")}
                className={`px-2 py-0.5 text-[10px] rounded-md ${
                  activeTab === "full"
                    ? "bg-eve-accent/15 text-eve-accent"
                    : "text-fg-tertiary hover:bg-surface-2 hover:text-fg"
                }`}
              >
                Full ({fullCount})
              </button>
              <button
                type="button"
                onClick={() => onTabChange("shortfall")}
                className={`px-2 py-0.5 text-[10px] rounded-md ${
                  activeTab === "shortfall"
                    ? "text-loss bg-loss/15"
                    : "text-fg-tertiary hover:bg-surface-2 hover:text-fg"
                }`}
              >
                Short ({shortCount})
              </button>
            </div>
          )}
          {headerActions && <div className="flex items-center gap-1.5">{headerActions}</div>}
        </div>
      </div>
      {!isCollapsed && (
        <div style={inline ? undefined : { maxHeight: `${heightVh}vh` }} className={inline ? "" : "overflow-y-auto"}>
          {rows.length === 0 ? (
            <div className="px-3 py-4 text-xs text-fg-tertiary text-center">
              {loading
                ? "Analyzing…"
                : error
                  ? "Preview unavailable — the underlying flow still works, just no pre-commit view."
                  : !hasAnything
                    ? emptyPreloadMessage
                    : activeTab === "shortfall"
                      ? emptyShortMessage
                      : emptyFullMessage}
            </div>
          ) : (
            <table className="w-full text-xs">
              <thead className="text-fg-tertiary bg-surface-1 sticky top-0">
                <tr>
                  <th className="px-3 py-1 text-left font-normal text-[10px]">Material</th>
                  <th className="px-3 py-1 text-right font-normal text-[10px] w-24">Need</th>
                  <th className="px-3 py-1 text-right font-normal text-[10px] w-24">Have</th>
                  <th className="px-3 py-1 text-right font-normal text-[10px] w-24">Missing</th>
                  <th
                    className="px-3 py-1 text-right font-normal text-[10px] w-24"
                    title="Packaged volume of the quantity you still have to buy — what the hauler has to carry."
                  >
                    m³ to buy
                  </th>
                  {hasCosts && (
                    <th
                      className="px-3 py-1 text-right font-normal text-[10px] w-24"
                      title={t("industryMaterialsColBuyCostTitle")}
                    >
                      {t("industryMaterialsColBuyCost")}
                    </th>
                  )}
                  <th className="px-3 py-1 text-right font-normal text-[10px] w-20">Status</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((m, i) => {
                  const missing = m.missing_qty ?? 0;
                  const group = groupOf(m);
                  const groupStart = i === 0 || groupOf(rows[i - 1]) !== group;
                  const stats = groupStats.get(group);
                  const statusColor =
                    m.status === "covered"
                      ? "text-profit"
                      : m.status === "partial"
                        ? "text-warn"
                        : // Covered by another task in this project: nothing to
                          // procure, so it reads as handled rather than short.
                          m.status === "build"
                          ? "text-eve-accent"
                          : missing > 0
                            ? "text-loss"
                            : "text-fg-tertiary";
                  return (
                    <Fragment key={m.type_id}>
                    {groupStart && (
                      <tr className="bg-surface-2/40">
                        <td colSpan={colCount} className="px-3 py-1 text-[11px] text-fg-secondary">
                          {t(GROUP_LABEL[group])}
                          <span className="ml-1.5 text-fg-tertiary tabular-nums">{stats?.count ?? 0}</span>
                          {group === "buy" && hasCosts && (stats?.cost ?? 0) > 0 && (
                            <span className="ml-2 text-fg-tertiary tabular-nums">≈ {formatISK(stats?.cost ?? 0)}</span>
                          )}
                        </td>
                      </tr>
                    )}
                    <tr className="group border-t border-eve-border/40 hover:bg-eve-accent/5">
                      <td className="max-w-[240px] px-3 py-1">
                        <ItemRef
                          typeId={m.type_id}
                          name={m.type_name}
                          iconSize={16}
                          market
                          copyName
                          reveal="hover"
                        />
                      </td>
                      <td className="px-3 py-1 text-right tabular-nums">{Math.ceil(m.required_qty ?? 0).toLocaleString()}</td>
                      <td className="px-3 py-1 text-right tabular-nums text-fg-tertiary">
                        {Math.floor(m.available_qty ?? 0).toLocaleString()}
                      </td>
                      <td className={`px-3 py-1 text-right tabular-nums ${missing > 0 ? "text-loss" : "text-fg-tertiary"}`}>
                        {missing > 0 ? Math.ceil(missing).toLocaleString() : "—"}
                      </td>
                      <td
                        className="px-3 py-1 text-right tabular-nums text-fg-tertiary"
                        title={
                          m.unit_volume && m.unit_volume > 0
                            ? `${m.unit_volume} m³/unit · ${formatM3(volumeOf(m, m.required_qty ?? 0))} m³ for the full ${Math.ceil(m.required_qty ?? 0).toLocaleString()}`
                            : "No packaged volume in the SDE for this type"
                        }
                      >
                        {m.unit_volume && m.unit_volume > 0
                          ? missing > 0
                            ? formatM3(volumeOf(m, missing))
                            : "—"
                          : "?"}
                      </td>
                      {hasCosts && (
                        <td className="px-3 py-1 text-right tabular-nums text-fg-secondary">
                          {buyCost(m) > 0 ? formatISK(buyCost(m)) : "—"}
                        </td>
                      )}
                      <td className={`px-3 py-1 text-right tabular-nums text-[10px] ${statusColor}`}>
                        {m.status || (missing > 0 ? "missing" : "covered")}
                      </td>
                    </tr>
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          )}
        </div>
      )}
    </div>
  );
}

/** Packaged m³ for `qty` units of a material row. Zero when the SDE has no
 *  volume for the type, so unknowns drop out of a total instead of
 *  silently counting as free to haul. */
function volumeOf(m: IndustryCoverageMaterialRow, qty: number): number {
  const unit = m.unit_volume ?? 0;
  if (unit <= 0 || qty <= 0) return 0;
  return unit * qty;
}

/** m³ reads as a capacity against a hauler's hold, so precision only
 *  matters at the small end — a 62,400 m³ freighter load does not need
 *  two decimals. */
function formatM3(v: number): string {
  if (v <= 0) return "0";
  if (v < 10) return v.toFixed(2);
  if (v < 1000) return v.toFixed(1);
  return Math.round(v).toLocaleString();
}
