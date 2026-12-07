import { useState } from "react";
import type { ReactNode } from "react";
import { Settings as SettingsIcon } from "lucide-react";
import { useI18n, type TranslationKey } from "../lib/i18n";
import { useTheme, FONT_SIZE_PX, type ThemeMode, type FontSize } from "../lib/useTheme";
import { Modal } from "./Modal";
import { SETTINGS_SECTIONS, type InterfacePage, type SettingsSection } from "@/lib/cockpitInterfacePages";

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

interface ThemeSwitcherProps {
  /** Renders interface pages stacked; each section passes the pages it owns. */
  interfaceFor?: (pages: InterfacePage[]) => ReactNode;
  /** Extra blocks per section, shown before that section's interface pages. */
  sectionContent?: Partial<Record<SettingsSection, ReactNode>>;
}

/* The settings hub: five sections (General, Fees & taxes, Characters,
 * Scanners, Data). General leads with theme mode and font size. */
export function ThemeSwitcher({ interfaceFor, sectionContent = {} }: ThemeSwitcherProps) {
  const { t } = useI18n();
  const { mode, fontSize, setMode, setFontSize } = useTheme();
  const [open, setOpen] = useState(false);
  const [section, setSection] = useState<SettingsSection>("general");
  const current = SETTINGS_SECTIONS.find((s) => s.id === section) ?? SETTINGS_SECTIONS[0];

  return (
    <div className="relative">
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="flex items-center justify-center h-[34px] w-[34px] rounded-md bg-eve-panel border border-eve-border hover:border-eve-accent/50 transition-colors cursor-pointer"
        title={t("settingsHubTitle")}
        aria-label={t("settingsHubTitle")}
      >
        <SettingsIcon className="w-4 h-4 text-eve-dim" aria-hidden="true" />
      </button>

      <Modal open={open} onClose={() => setOpen(false)} title={t("settingsHubTitle")} width="max-w-6xl" allowFullscreen>
        <div className="grid grid-cols-1 md:grid-cols-[200px_minmax(0,1fr)] h-[82vh] md:h-[76vh] min-h-0">
          <aside className="border-b md:border-b-0 md:border-r border-eve-border bg-surface-1 min-h-0 md:overflow-y-auto">
            <nav className="p-2 space-y-0.5" aria-label={t("settingsHubTitle")}>
              {SETTINGS_SECTIONS.map((item) => (
                <NavButton key={item.id} active={item.id === section} label={t(item.labelKey)} onClick={() => setSection(item.id)} />
              ))}
            </nav>
          </aside>

          <main className="min-w-0 min-h-0 overflow-y-auto bg-surface-0 p-5">
            <div className="max-w-4xl space-y-4">
              <h2 className="text-base font-semibold text-fg">{t(current.labelKey)}</h2>
              {section === "general" && (
                <ThemePanel mode={mode} fontSize={fontSize} setMode={setMode} setFontSize={setFontSize} />
              )}
              {sectionContent[section]}
              {current.pages.length > 0 && interfaceFor?.(current.pages)}
            </div>
          </main>
        </div>
      </Modal>
    </div>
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
    <div className="space-y-4">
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
