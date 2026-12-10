import { useEffect, useMemo, useRef, useState, type Dispatch, type SetStateAction } from "react";
import { Check, ChevronDown, List, Plus, Search } from "lucide-react";
import { useI18n } from "@/lib/i18n";
import type { IndustryProject } from "@/lib/types";

/**
 * Header of the Industry batch page — the screen the user lives on for the
 * weeks a batch takes to build. Left: which batch is open, with a switcher
 * for the (usually one, sometimes two) batches still in flight. Right: start
 * a new batch, or go find blueprints to add to this one.
 */

type Strategy = "conservative" | "balanced" | "aggressive";

interface IndustryBatchHeaderProps {
  projects: IndustryProject[];
  selectedProjectID: number;
  onSelectProject: (projectID: number) => void;
  onOpenAllBatches: () => void;
  onFindBlueprints: () => void;
  newName: string;
  setNewName: Dispatch<SetStateAction<string>>;
  newStrategy: Strategy;
  setNewStrategy: Dispatch<SetStateAction<Strategy>>;
  creating: boolean;
  onCreate: () => Promise<void>;
  loading: boolean;
  /** Batch data is being fetched; shows a quiet "Updating…" note. */
  syncing?: boolean;
}

/** Batches still being worked: not archived and not marked completed. */
export function isOpenBatch(project: IndustryProject): boolean {
  return project.status !== "archived" && project.status !== "completed";
}

/** "4 of 9 steps done", or "" when the list endpoint gave no counts. */
export function batchProgressLabel(project: IndustryProject, t: ReturnType<typeof useI18n>["t"]): string {
  const total = project.tasks_total ?? 0;
  if (total <= 0) return t("industryBatchNoSteps");
  return t("industryBatchStepsProgress", { done: project.tasks_done ?? 0, total });
}

/** Thin done/total bar; nothing when the batch has no steps yet. */
function BatchProgressBar({ project, className = "" }: { project: IndustryProject; className?: string }) {
  const total = project.tasks_total ?? 0;
  if (total <= 0) return null;
  const pct = Math.max(0, Math.min(100, ((project.tasks_done ?? 0) / total) * 100));
  return (
    <span className={`block h-1 overflow-hidden rounded-full bg-surface-2 ${className}`} aria-hidden>
      <span className="block h-full rounded-full bg-eve-accent" style={{ width: `${pct}%` }} />
    </span>
  );
}

function useDismiss(open: boolean, close: () => void) {
  const ref = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) close();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open, close]);
  return ref;
}

export function IndustryBatchHeader({
  projects,
  selectedProjectID,
  onSelectProject,
  onOpenAllBatches,
  onFindBlueprints,
  newName,
  setNewName,
  newStrategy,
  setNewStrategy,
  creating,
  onCreate,
  loading,
  syncing = false,
}: IndustryBatchHeaderProps) {
  const { t } = useI18n();
  const [switcherOpen, setSwitcherOpen] = useState(false);
  const [newOpen, setNewOpen] = useState(false);
  const switcherRef = useDismiss(switcherOpen, () => setSwitcherOpen(false));
  const newRef = useDismiss(newOpen, () => setNewOpen(false));

  const current = projects.find((p) => p.id === selectedProjectID) ?? null;
  // The switcher lists batches still in flight, newest activity first. The
  // open one always shows even if it was archived, so the list never hides
  // where you are.
  const openBatches = useMemo(() => {
    const list = projects.filter((p) => isOpenBatch(p) || p.id === selectedProjectID);
    return [...list].sort((a, b) => (b.updated_at || "").localeCompare(a.updated_at || ""));
  }, [projects, selectedProjectID]);
  const otherOpenCount = openBatches.filter((p) => p.id !== selectedProjectID).length;

  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className="flex min-w-0 items-center gap-3">
        <div ref={switcherRef} className="relative min-w-0">
          <button
            type="button"
            onClick={() => setSwitcherOpen((v) => !v)}
            aria-haspopup="listbox"
            aria-expanded={switcherOpen}
            className="flex min-w-0 items-center gap-2 rounded-md px-2 py-1 text-left hover:bg-surface-2"
          >
            <span className="truncate text-[15px] font-semibold text-fg">
              {current ? current.name : loading ? t("industryLedgerLoading") : t("industryBatchNone")}
            </span>
            <ChevronDown className="h-4 w-4 shrink-0 text-fg-tertiary" aria-hidden="true" />
          </button>
          {switcherOpen && (
            <div
              role="listbox"
              aria-label={t("industryBatchSwitch")}
              className="absolute left-0 top-full z-30 mt-1 w-80 overflow-hidden rounded-[10px] bg-surface-1 shadow-2xl ring-1 ring-eve-border/60"
            >
              {openBatches.length === 0 ? (
                <div className="px-3 py-3 text-xs text-fg-tertiary">{t("industryBatchNoneOpen")}</div>
              ) : (
                <ul className="max-h-80 overflow-y-auto py-1">
                  {openBatches.map((p) => (
                    <li key={p.id}>
                      <button
                        type="button"
                        role="option"
                        aria-selected={p.id === selectedProjectID}
                        onClick={() => {
                          onSelectProject(p.id);
                          setSwitcherOpen(false);
                        }}
                        className="flex w-full items-center gap-2 px-3 py-2 text-left hover:bg-surface-2"
                      >
                        <span className="w-4 shrink-0">
                          {p.id === selectedProjectID && <Check className="h-4 w-4 text-eve-accent" aria-hidden="true" />}
                        </span>
                        <span className="min-w-0 flex-1">
                          <span className="block truncate text-[13px] text-fg">{p.name}</span>
                          <span className="block text-[11px] text-fg-tertiary">{batchProgressLabel(p, t)}</span>
                          <BatchProgressBar project={p} className="mt-1 w-full" />
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              )}
              <button
                type="button"
                onClick={() => {
                  setSwitcherOpen(false);
                  onOpenAllBatches();
                }}
                className="flex w-full items-center gap-2 border-t border-eve-border/40 px-3 py-2 text-left text-[12px] text-fg-secondary hover:bg-surface-2 hover:text-fg"
              >
                <List className="h-4 w-4" aria-hidden="true" />
                {t("industryBatchAll")}
              </button>
            </div>
          )}
        </div>
        {current && (
          <span className="hidden items-center gap-2 text-[12px] text-fg-tertiary sm:inline-flex">
            {batchProgressLabel(current, t)}
            <BatchProgressBar project={current} className="w-24" />
          </span>
        )}
        {syncing && <span className="text-[11px] text-fg-tertiary">{t("industryBatchUpdating")}</span>}
        {otherOpenCount > 0 && (
          <button
            type="button"
            onClick={() => setSwitcherOpen(true)}
            className="rounded bg-eve-accent/15 px-1.5 py-0.5 text-[11px] text-eve-accent hover:bg-eve-accent/25"
          >
            {t("industryBatchOthersOpen", { count: otherOpenCount })}
          </button>
        )}
      </div>

      <div className="flex items-center gap-2">
        <div ref={newRef} className="relative">
          <button
            type="button"
            onClick={() => setNewOpen((v) => !v)}
            aria-expanded={newOpen}
            className="flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium text-fg-secondary hover:bg-surface-2 hover:text-fg"
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t("industryBatchNew")}
          </button>
          {newOpen && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void onCreate().then(() => setNewOpen(false));
              }}
              className="absolute right-0 top-full z-30 mt-1 w-72 space-y-2 rounded-[10px] bg-surface-1 p-3 shadow-2xl ring-1 ring-eve-border/60"
            >
              <input
                type="text"
                autoFocus
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder={t("industryLedgerNewProjectPlaceholder")}
                className="w-full rounded-md border border-eve-border bg-surface-0 px-2 py-1.5 text-xs text-fg focus:border-eve-accent focus:outline-none"
              />
              <select
                value={newStrategy}
                onChange={(e) => setNewStrategy(e.target.value as Strategy)}
                className="w-full rounded-md border border-eve-border bg-surface-0 px-2 py-1.5 text-xs text-fg focus:border-eve-accent focus:outline-none"
              >
                <option value="conservative">{t("industryLedgerStrategyConservative")}</option>
                <option value="balanced">{t("industryLedgerStrategyBalanced")}</option>
                <option value="aggressive">{t("industryLedgerStrategyAggressive")}</option>
              </select>
              <button
                type="submit"
                disabled={creating || !newName.trim()}
                className="w-full rounded-md bg-eve-accent px-3 py-1.5 text-xs font-semibold text-eve-on-accent hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
              >
                {creating ? t("industryLedgerCreatingProject") : t("industryBatchCreate")}
              </button>
            </form>
          )}
        </div>
        <button
          type="button"
          onClick={onFindBlueprints}
          className="flex items-center gap-1.5 rounded-md bg-eve-accent px-3 py-1.5 text-xs font-semibold text-eve-on-accent hover:opacity-90"
        >
          <Search className="h-4 w-4" aria-hidden="true" />
          {t("industryBatchFind")}
        </button>
      </div>
    </div>
  );
}
