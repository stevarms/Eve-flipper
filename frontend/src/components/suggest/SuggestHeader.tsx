import type { ReactNode } from "react";
import { Loader2, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/lib/i18n";
import { todayRelativeAge } from "@/components/home/todayFormat";

/** Title, age of the last run, and the one button that starts a new one. */
export function SuggestHeader({
  title,
  hint,
  runLabel,
  generatedAt,
  stale,
  running,
  progress,
  error,
  disabled,
  onRun,
  onCancel,
  children,
}: {
  title: string;
  hint: string;
  runLabel: string;
  generatedAt?: string;
  stale: boolean;
  running: boolean;
  progress: string;
  error: string | null;
  disabled?: boolean;
  onRun: () => void;
  onCancel: () => void;
  children?: ReactNode;
}) {
  const { t } = useI18n();
  return (
    <header className="mb-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0">
          <h1 className="font-ui text-t-title font-semibold text-fg">{title}</h1>
          <p className="font-ui text-t-caption text-fg-tertiary">{hint}</p>
        </div>
        <div className="ml-auto flex items-center gap-3">
          {generatedAt && (
            <span className={`font-ui text-t-caption ${stale ? "text-warn" : "text-fg-tertiary"}`}>
              {t("suggestAge", { age: todayRelativeAge(generatedAt) })}
            </span>
          )}
          {running ? (
            <Button variant="secondary" onClick={onCancel}>
              <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
              {t("cancel")}
            </Button>
          ) : (
            <Button onClick={onRun} disabled={disabled}>
              <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
              {runLabel}
            </Button>
          )}
        </div>
      </div>
      {children}
      {running && (
        <p className="mt-2 font-ui text-t-caption text-fg-tertiary" role="status">
          {progress || t("loading")}
        </p>
      )}
      {error && (
        <p className="mt-2 font-ui text-t-caption text-loss" role="alert">
          {error}
        </p>
      )}
    </header>
  );
}

/** A labelled number field for a sweep's settings. */
export function SuggestField({
  label,
  hint,
  value,
  onChange,
  min = 0,
  step = 1,
}: {
  label: string;
  hint?: string;
  value: number;
  onChange: (value: number) => void;
  min?: number;
  step?: number;
}) {
  return (
    <label className="flex items-center gap-2 font-ui text-t-caption text-fg-secondary" title={hint}>
      {label}
      <input
        type="number"
        min={min}
        step={step}
        value={Number.isFinite(value) ? value : ""}
        onChange={(e) => {
          const next = Number(e.target.value);
          if (Number.isFinite(next) && next >= min) onChange(next);
        }}
        className="tnum h-7 w-20 rounded-sm border border-eve-border bg-surface-3 px-2 text-right font-num text-t-cell text-fg focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-eve-accent"
      />
    </label>
  );
}

/** Reads and writes a sweep's settings, falling back to defaults per field. */
export function loadSuggestSettings<T extends object>(key: string, defaults: T): T {
  try {
    const raw = localStorage.getItem(key);
    return raw ? { ...defaults, ...(JSON.parse(raw) as Partial<T>) } : defaults;
  } catch {
    return defaults;
  }
}

export function saveSuggestSettings(key: string, value: object) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    /* storage full or blocked: the settings just do not persist */
  }
}
