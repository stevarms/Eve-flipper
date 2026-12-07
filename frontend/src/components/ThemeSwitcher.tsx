import { useState } from "react";
import type { ReactNode } from "react";
import { Settings as SettingsIcon } from "lucide-react";
import { useI18n, type TranslationKey } from "../lib/i18n";
import { useTheme, FONT_SIZE_PX, type ThemeMode, type FontSize } from "../lib/useTheme";
import { Modal } from "./Modal";
import type { InterfacePage } from "@/lib/cockpitInterfacePages";

/* The settings hub: a gear button in the header that opens one modal with
 * Theme, the interface pages and the tax profile. Since the UI overhaul
 * (phase 1) Theme is only mode and font size: the faction palettes and the
 * custom palette editor were removed. */

const MODES: { id: ThemeMode; nameKey: TranslationKey }[] = [
  { id: "dark", nameKey: "themeDark" },
  { id: "light", nameKey: "themeLight" },
  { id: "auto", nameKey: "themeAuto" },
];

const FONT_SIZES: { id: FontSize; label: string }[] = [
  { id: "xs", label: "XS" },
  { id: "sm", label: "S" },
  { id: "md", label: "M" },
  { id: "lg", label: "L" },
  { id: "xl", label: "XL" },
];

type SettingsTab = "theme" | "settings" | `interface:${InterfacePage}`;

interface ThemeSwitcherProps {
  interfaceContent?: ReactNode;
  interfacePages?: { id: InterfacePage; label: string }[];
  activeInterfacePage?: InterfacePage;
  onInterfacePageChange?: (page: InterfacePage) => void;
  settingsContent?: ReactNode;
}

export function ThemeSwitcher({
  interfaceContent,
  interfacePages = [],
  activeInterfacePage = "overview",
  onInterfacePageChange,
  settingsContent,
}: ThemeSwitcherProps) {
  const { t } = useI18n();
  const { mode, fontSize, setMode, setFontSize } = useTheme();
  const [open, setOpen] = useState(false);
  const [tab, setTab] = useState<SettingsTab>("theme");
  const isSettingsHub = Boolean(interfaceContent || settingsContent);

  const openInterface = (page: InterfacePage) => {
    onInterfacePageChange?.(page);
    setTab(`interface:${page}`);
  };

  const body =
    tab === "theme" ? (
      <ThemePanel mode={mode} fontSize={fontSize} setMode={setMode} setFontSize={setFontSize} />
    ) : tab === "settings" ? (
      settingsContent
    ) : (
      interfaceContent
    );

  return (
    <div className="relative">
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="flex items-center justify-center h-[34px] w-[34px] rounded-md bg-eve-panel border border-eve-border hover:border-eve-accent/50 transition-colors cursor-pointer"
        title={isSettingsHub ? t("settingsHubTitle") : t("themeTitle")}
        aria-label={isSettingsHub ? t("settingsHubTitle") : t("themeTitle")}
      >
        <SettingsIcon className="w-4 h-4 text-eve-dim" aria-hidden="true" />
      </button>

      <Modal open={open} onClose={() => setOpen(false)} title={isSettingsHub ? t("settingsHubTitle") : t("themeTitle")} width="max-w-7xl" allowFullscreen>
        <div className="grid grid-cols-1 md:grid-cols-[220px_minmax(0,1fr)] h-[82vh] md:h-[76vh] min-h-0">
          <aside className="border-b md:border-b-0 md:border-r border-eve-border bg-eve-panel min-h-0 md:overflow-y-auto">
            <div className="p-2 space-y-4">
              <NavGroup label={t("settingsHubDisplay")}>
                <NavButton active={tab === "theme"} label={t("settingsHubTheme")} onClick={() => setTab("theme")} />
              </NavGroup>

              {interfaceContent && (
                <NavGroup label={t("settingsHubInterface")}>
                  {interfacePages.map((item) => (
                    <NavButton
                      key={item.id}
                      active={tab === `interface:${item.id}` && activeInterfacePage === item.id}
                      label={item.label}
                      onClick={() => openInterface(item.id)}
                    />
                  ))}
                </NavGroup>
              )}

              {settingsContent && (
                <NavGroup label={t("settingsHubAccount")}>
                  <NavButton active={tab === "settings"} label={t("settingsHubTaxProfile")} onClick={() => setTab("settings")} />
                </NavGroup>
              )}
            </div>
          </aside>

          <main className="min-w-0 min-h-0 overflow-y-auto bg-eve-dark p-4">{body}</main>
        </div>
      </Modal>
    </div>
  );
}

function NavGroup({ label, children }: { label: string; children: ReactNode }) {
  return (
    <section>
      <div className="px-2 py-1 text-xs text-eve-dim">{label}</div>
      <div className="space-y-0.5">{children}</div>
    </section>
  );
}

function NavButton({ active, label, onClick }: { active: boolean; label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={`w-full text-left px-3 py-1.5 rounded-md text-sm transition-colors ${
        active ? "bg-eve-panel-hover text-eve-text" : "text-eve-dim hover:text-eve-text hover:bg-eve-panel-hover/60"
      }`}
    >
      {label}
    </button>
  );
}

interface ThemePanelProps {
  mode: ThemeMode;
  fontSize: FontSize;
  setMode: (mode: ThemeMode) => void;
  setFontSize: (fontSize: FontSize) => void;
}

function ThemePanel({ mode, fontSize, setMode, setFontSize }: ThemePanelProps) {
  const { t } = useI18n();
  const choice = (active: boolean) =>
    `rounded-md border px-3 py-2 text-sm transition-colors ${
      active
        ? "border-eve-accent/60 bg-eve-accent/10 text-eve-text"
        : "border-eve-border bg-eve-panel text-eve-dim hover:text-eve-text hover:border-eve-border-light"
    }`;

  return (
    <div className="max-w-3xl space-y-4">
      <Panel title={t("themeMode")}>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
          {MODES.map((item) => (
            <button key={item.id} type="button" onClick={() => setMode(item.id)} className={choice(mode === item.id)}>
              {t(item.nameKey)}
            </button>
          ))}
        </div>
      </Panel>

      <Panel title={t("themeFontSize")}>
        <div className="grid grid-cols-5 gap-2 max-w-md">
          {FONT_SIZES.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => setFontSize(item.id)}
              className={`flex flex-col items-center gap-1 ${choice(fontSize === item.id)}`}
            >
              <span style={{ fontSize: `${FONT_SIZE_PX[item.id]}px` }} className="font-semibold leading-none">A</span>
              <span className="text-xs leading-none">{item.label}</span>
            </button>
          ))}
        </div>
      </Panel>
    </div>
  );
}

function Panel({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="rounded-lg bg-eve-panel">
      <div className="px-4 pt-3 text-sm font-semibold text-eve-text">{title}</div>
      <div className="p-4 pt-3 space-y-3">{children}</div>
    </section>
  );
}
