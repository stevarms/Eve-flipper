import { useCallback, useState, type ReactNode } from "react";
import {
  BookOpen,
  ChartLine,
  ChevronsLeft,
  ChevronsRight,
  Factory,
  Gauge,
  Gem,
  Globe,
  House,
  ListOrdered,
  Package,
  Radar,
  Search,
  ShieldAlert,
  Sparkles,
  Star,
  Swords,
  type LucideIcon,
} from "lucide-react";
import {
  NAV_SECTION_META,
  WORKSPACE_META,
  type MainTabId,
  type NavIcon,
  type NavSectionId,
  type WorkspaceId,
} from "@/lib/cockpit";
import { useI18n } from "@/lib/i18n";
import { Segmented } from "@/components/ui/stat";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";

/**
 * Labelled sidebar: the primary navigation since the phase 3 overhaul.
 *
 * Every item is a page; pages sit under short section headings. Collapsing
 * it leaves an icon rail with the labels in tooltips, for narrow windows.
 */

const ICONS: Record<NavIcon, LucideIcon> = {
  House,
  Search,
  ListOrdered,
  Star,
  Swords,
  Gem,
  ChartLine,
  BookOpen,
  Gauge,
  ShieldAlert,
  Package,
  Factory,
  Globe,
  Radar,
  Sparkles,
};

const COLLAPSED_KEY = "eve-flipper-sidebar-collapsed";

function readCollapsed(): boolean {
  try {
    const stored = localStorage.getItem(COLLAPSED_KEY);
    if (stored !== null) return stored === "1";
  } catch {
    /* storage unavailable: fall through to the width default */
  }
  return typeof window !== "undefined" && window.innerWidth < 1100;
}

export interface SidebarProps {
  pages: WorkspaceId[];
  active: WorkspaceId;
  onSelect: (page: WorkspaceId) => void;
  /** Rendered at the bottom, above the collapse toggle. */
  footer?: ReactNode;
}

export function Sidebar({ pages, active, onSelect, footer }: SidebarProps) {
  const { t } = useI18n();
  const [collapsed, setCollapsed] = useState(readCollapsed);
  const toggle = useCallback(() => {
    setCollapsed((prev) => {
      const next = !prev;
      try {
        localStorage.setItem(COLLAPSED_KEY, next ? "1" : "0");
      } catch {
        /* ignore */
      }
      return next;
    });
  }, []);

  // Group in the order pages arrive, opening a heading when the section changes.
  const groups: { section: NavSectionId | null; pages: WorkspaceId[] }[] = [];
  for (const id of pages) {
    const section = WORKSPACE_META[id].section;
    const last = groups[groups.length - 1];
    if (last && last.section === section) last.pages.push(id);
    else groups.push({ section, pages: [id] });
  }

  return (
    <nav
      aria-label="Pages"
      className={cn(
        "flex shrink-0 flex-col border-r border-eve-border bg-surface-1 py-2 transition-[width] duration-150",
        collapsed ? "w-12 items-center" : "w-48",
      )}
    >
      <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden scrollbar-thin">
        {groups.map((group, gi) => (
          <div key={group.section ?? "top"} className={cn(gi > 0 && (collapsed ? "mt-2 border-t border-eve-border pt-2" : "mt-3"))}>
            {group.section && !collapsed && (
              <div className="px-4 pb-1 text-[11px] font-medium text-fg-tertiary">
                {t(NAV_SECTION_META[group.section].labelKey) || NAV_SECTION_META[group.section].fallback}
              </div>
            )}
            <ul className={cn("flex flex-col gap-0.5", collapsed ? "items-center" : "px-2")}>
              {group.pages.map((id) => (
                <li key={id} className={collapsed ? undefined : "w-full"}>
                  <SidebarItem id={id} active={id === active} collapsed={collapsed} onSelect={onSelect} />
                </li>
              ))}
            </ul>
          </div>
        ))}
      </div>

      <div className={cn("mt-2 flex flex-col gap-1", collapsed ? "items-center" : "px-2")}>
        {footer}
        <button
          type="button"
          onClick={toggle}
          aria-label={collapsed ? t("navExpand") : t("navCollapse")}
          title={collapsed ? t("navExpand") : t("navCollapse")}
          className={cn(
            "flex h-8 items-center gap-2 rounded-md text-xs text-fg-tertiary transition-colors hover:bg-surface-2 hover:text-fg-secondary",
            collapsed ? "w-8 justify-center" : "px-2",
          )}
        >
          {collapsed ? <ChevronsRight className="h-4 w-4" /> : <ChevronsLeft className="h-4 w-4" />}
          {!collapsed && <span>{t("navCollapse")}</span>}
        </button>
      </div>
    </nav>
  );
}

function SidebarItem({
  id,
  active,
  collapsed,
  onSelect,
}: {
  id: WorkspaceId;
  active: boolean;
  collapsed: boolean;
  onSelect: (page: WorkspaceId) => void;
}) {
  const { t } = useI18n();
  const meta = WORKSPACE_META[id];
  const Icon = ICONS[meta.icon];
  const label = t(meta.labelKey) || meta.fallback;

  const button = (
    <button
      type="button"
      aria-label={collapsed ? label : undefined}
      aria-current={active ? "page" : undefined}
      onClick={() => onSelect(id)}
      className={cn(
        "relative flex h-8 items-center rounded-md text-[13px] transition-colors",
        "focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-eve-accent",
        collapsed ? "w-8 justify-center" : "w-full gap-2.5 px-2",
        active ? "bg-surface-2 text-fg" : "text-fg-secondary hover:bg-surface-2/60 hover:text-fg",
      )}
    >
      {active && (
        <span
          aria-hidden="true"
          className={cn(
            "absolute top-1/2 h-4 w-0.5 -translate-y-1/2 rounded-r bg-eve-accent",
            collapsed ? "-left-2" : "-left-2",
          )}
        />
      )}
      <Icon className={cn("h-4 w-4 shrink-0", active ? "text-eve-accent" : "")} strokeWidth={1.75} />
      {!collapsed && <span className="truncate">{label}</span>}
    </button>
  );

  if (!collapsed) return button;
  return (
    <Tooltip>
      <TooltipTrigger asChild>{button}</TooltipTrigger>
      <TooltipContent side="right">{label}</TooltipContent>
    </Tooltip>
  );
}

/**
 * Page header: the page's name, its modes as one segmented control, and a
 * right-aligned slot for the page's primary action (usually Scan).
 */
export interface PageHeaderProps {
  page: WorkspaceId;
  tabs: MainTabId[];
  active: MainTabId;
  onSelect: (tab: MainTabId) => void;
  label: (tab: MainTabId) => string;
  actions?: ReactNode;
}

export function PageHeader({ page, tabs, active, onSelect, label, actions }: PageHeaderProps) {
  const { t } = useI18n();
  const meta = WORKSPACE_META[page];
  return (
    <div className="flex min-h-11 flex-wrap items-center gap-x-4 gap-y-1.5 border-b border-eve-border px-4 py-1.5">
      <h1 className="text-[15px] font-semibold text-fg">{t(meta.labelKey) || meta.fallback}</h1>
      {tabs.length > 1 && (
        <Segmented
          ariaLabel={t(meta.labelKey) || meta.fallback}
          value={active}
          options={tabs.map((tab) => ({ value: tab, label: label(tab) }))}
          onChange={onSelect}
        />
      )}
      {actions ? <div className="ml-auto flex shrink-0 items-center gap-1.5">{actions}</div> : null}
    </div>
  );
}
