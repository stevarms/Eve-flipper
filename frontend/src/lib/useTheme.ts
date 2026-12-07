import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useState } from "react";
import type { ReactNode } from "react";
import { createElement } from "react";

/* Theme: dark/light/auto mode and font size.
 *
 * The UI overhaul (phase 1) settled on one look, defined in index.css under
 * [data-mode]. The six faction palettes and the custom palette editor were
 * removed; a palette stored by an older build is ignored. */

export type ThemeMode = "dark" | "light" | "auto";
export type FontSize = "xs" | "sm" | "md" | "lg" | "xl";

interface ThemeState {
  mode: ThemeMode;
  fontSize: FontSize;
}

interface ThemeContextValue {
  mode: ThemeMode;
  fontSize: FontSize;
  /** Changes whenever the rendered colours change; charts key on it to redraw. */
  themeKey: string;
  setMode: (m: ThemeMode) => void;
  setFontSize: (s: FontSize) => void;
}

export const FONT_SIZE_PX: Record<FontSize, number> = {
  xs: 12, sm: 13, md: 14, lg: 16, xl: 18,
};

const STORAGE_KEY = "eve-flipper-theme";
const MODES: ThemeMode[] = ["dark", "light", "auto"];
const SIZES: FontSize[] = ["xs", "sm", "md", "lg", "xl"];

function getSystemDark(): boolean {
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

function loadState(): ThemeState {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as Partial<ThemeState>;
      return {
        mode: MODES.includes(parsed.mode as ThemeMode) ? (parsed.mode as ThemeMode) : "dark",
        fontSize: SIZES.includes(parsed.fontSize as FontSize) ? (parsed.fontSize as FontSize) : "sm",
      };
    }
  } catch { /* ignore */ }
  return { mode: "dark", fontSize: "sm" };
}

function saveState(state: ThemeState) {
  try { localStorage.setItem(STORAGE_KEY, JSON.stringify(state)); } catch { /* ignore */ }
}

function applyTheme(state: ThemeState) {
  const html = document.documentElement;
  const isDark = state.mode === "auto" ? getSystemDark() : state.mode === "dark";
  html.classList.toggle("dark", isDark);
  html.dataset.mode = isDark ? "dark" : "light";
  delete html.dataset.palette;
  html.style.fontSize = `${FONT_SIZE_PX[state.fontSize] || 14}px`;
}

// Apply immediately on load to prevent a flash of the wrong theme.
applyTheme(loadState());

const ThemeContext = createContext<ThemeContextValue | null>(null);

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<ThemeState>(loadState);
  const [systemDark, setSystemDark] = useState(getSystemDark);

  useLayoutEffect(() => {
    applyTheme(state);
    saveState(state);
  }, [state, systemDark]);

  useEffect(() => {
    if (state.mode !== "auto") return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const handler = () => setSystemDark(mq.matches);
    mq.addEventListener("change", handler);
    return () => mq.removeEventListener("change", handler);
  }, [state.mode]);

  const setMode = useCallback((mode: ThemeMode) => {
    setState(prev => ({ ...prev, mode }));
  }, []);

  const setFontSize = useCallback((fontSize: FontSize) => {
    setState(prev => ({ ...prev, fontSize }));
  }, []);

  const isDark = state.mode === "auto" ? systemDark : state.mode === "dark";
  const themeKey = isDark ? "dark" : "light";

  return createElement(
    ThemeContext.Provider,
    { value: { mode: state.mode, fontSize: state.fontSize, themeKey, setMode, setFontSize } },
    children,
  );
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) throw new Error("useTheme must be used within ThemeProvider");
  return ctx;
}
