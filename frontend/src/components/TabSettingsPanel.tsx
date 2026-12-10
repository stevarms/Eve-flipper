import { useEffect, useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight, SlidersHorizontal } from "lucide-react";
import { TabHelp } from "./TabHelp";

interface TabSettingsPanelProps {
  title: string;
  hint?: string;
  icon?: string;
  defaultExpanded?: boolean;
  /** Optional help: step keys and wiki slug for ? button */
  help?: { stepKeys: string[]; wikiSlug: string };
  /** Optional extra content in the header row (e.g. preset picker) */
  headerExtra?: ReactNode;
  /** If set, persist expanded/collapsed state to localStorage under this key */
  persistKey?: string;
  /** Shown in place of the hint while collapsed — a one-line read-out of the
   *  current settings, so they can stay folded away once set. */
  collapsedSummary?: ReactNode;
  /** Collapse whenever this number changes (e.g. bump it when a scan starts
   *  so the results, not the form, fill the screen). */
  collapseSignal?: number;
  children: ReactNode;
}

const STORAGE_PREFIX = "eve-settings-expanded:";

/**
 * Unified collapsible settings panel for tab-specific parameters.
 * Used to maintain consistent UI across all tabs.
 */
export function TabSettingsPanel({
  title,
  hint,
  icon: _icon,
  defaultExpanded = false,
  help,
  headerExtra,
  persistKey,
  collapsedSummary,
  collapseSignal,
  children,
}: TabSettingsPanelProps) {
  const [expanded, setExpanded] = useState(() => {
    if (persistKey) {
      const stored = localStorage.getItem(STORAGE_PREFIX + persistKey);
      if (stored !== null) return stored === "1";
    }
    return defaultExpanded;
  });

  useEffect(() => {
    if (!collapseSignal) return;
    setExpanded(false);
    if (persistKey) localStorage.setItem(STORAGE_PREFIX + persistKey, "0");
  }, [collapseSignal, persistKey]);

  const toggle = () => {
    setExpanded((prev) => {
      const next = !prev;
      if (persistKey) {
        localStorage.setItem(STORAGE_PREFIX + persistKey, next ? "1" : "0");
      }
      return next;
    });
  };

  return (
    <div className="rounded-[10px] bg-surface-1 overflow-visible">
      <div className="flex items-center justify-between gap-3 px-4 py-2.5">
        <button
          type="button"
          onClick={toggle}
          aria-expanded={expanded}
          className="group flex min-w-0 items-center gap-2 rounded-md text-left"
        >
          {/* Emoji icons from older callers are ignored; one glyph keeps headers consistent. */}
          <SlidersHorizontal className="h-4 w-4 shrink-0 text-fg-tertiary" aria-hidden="true" />
          <span className="text-[13px] font-semibold text-fg">{title}</span>
          {!expanded && collapsedSummary ? (
            <span className="min-w-0 truncate text-xs text-fg-secondary">
              {collapsedSummary}
              <span className="ml-2 text-eve-accent group-hover:underline">Edit</span>
            </span>
          ) : (
            hint && <span className="hidden truncate text-xs text-fg-tertiary sm:inline">{hint}</span>
          )}
          <ChevronDown
            className={`h-3.5 w-3.5 shrink-0 text-fg-tertiary transition-transform group-hover:text-fg-secondary ${expanded ? "rotate-180" : ""}`}
            aria-hidden="true"
          />
        </button>
        <div className="flex items-center gap-2" onClick={(e) => e.stopPropagation()}>
          {headerExtra}
          {help && <TabHelp stepKeys={help.stepKeys} wikiSlug={help.wikiSlug} />}
        </div>
      </div>

      {expanded && (
        <div className="border-t border-eve-border/40 px-4 pb-4">
          <div className="pt-3">{children}</div>
        </div>
      )}
    </div>
  );
}

interface SettingsSubsectionProps {
  title: string;
  /** localStorage key for persisting expanded/collapsed state. Same
   *  STORAGE_PREFIX namespace as TabSettingsPanel so subsections and
   *  outer panels share a consistent keying scheme. */
  persistKey?: string;
  defaultExpanded?: boolean;
  /** When true, suppresses the top divider + spacing. Set on the first
   *  subsection under a TabSettingsPanel so it doesn't draw a second
   *  border immediately below the panel header. */
  first?: boolean;
  children: ReactNode;
}

/**
 * Lightweight collapsible subsection for use inside a TabSettingsPanel.
 * Renders as a small header row with an expand chevron — no border box, no
 * icon, no padded card — so nested subsections don't visually compete with
 * the parent panel's chrome. Users click the header to hide grouped fields
 * once they're happy with the values inside.
 */
export function SettingsSubsection({
  title,
  persistKey,
  defaultExpanded = true,
  first,
  children,
}: SettingsSubsectionProps) {
  const [expanded, setExpanded] = useState(() => {
    if (persistKey) {
      const stored = localStorage.getItem(STORAGE_PREFIX + persistKey);
      if (stored !== null) return stored === "1";
    }
    return defaultExpanded;
  });

  const toggle = () => {
    setExpanded((prev) => {
      const next = !prev;
      if (persistKey) {
        localStorage.setItem(STORAGE_PREFIX + persistKey, next ? "1" : "0");
      }
      return next;
    });
  };

  return (
    <div className={first ? "" : "mt-4 pt-3 border-t border-eve-border/40"}>
      <button
        type="button"
        onClick={toggle}
        aria-expanded={expanded}
        className="mb-2 flex w-full items-center gap-1.5 text-left text-xs font-medium text-fg-secondary transition-colors hover:text-fg"
      >
        {expanded ? <ChevronDown className="h-3.5 w-3.5" aria-hidden="true" /> : <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />}
        <span>{title}</span>
      </button>
      {expanded && <div>{children}</div>}
    </div>
  );
}

// --- Reusable input components for settings ---

interface FieldProps {
  label: string;
  children: ReactNode;
  /** Optional hover-tooltip explaining the field. Rendered as a small
   *  question-mark badge next to the label; the tooltip appears via the
   *  native title attribute so it works everywhere without extra libs. */
  hint?: string;
  /** Optional caption slot rendered immediately below the input. Used
   *  e.g. by the structure-rig split-field UX to show a "+ rigs: -4.4%"
   *  read-only companion under an auto-filled numeric field. */
  belowChildren?: ReactNode;
}

export function SettingsField({ label, children, hint, belowChildren }: FieldProps) {
  return (
    // min-w-44 = 176px, matching SettingsNumberInput's w-44 so number labels
    // aren't wider than their inputs. w-fit lets fields with wider content
    // (autocompletes, longer selects) expand naturally beyond the floor.
    <div className="flex flex-col gap-1 w-fit min-w-44">
      <label className="inline-flex items-center gap-1 text-xs text-fg-secondary">
        <span>{label}</span>
        {hint && (
          <span
            className="inline-flex h-3.5 w-3.5 cursor-help items-center justify-center rounded-full border border-eve-border/60 text-[10px] leading-none text-fg-tertiary hover:text-eve-accent"
            title={hint}
            aria-label={hint}
          >
            ?
          </span>
        )}
      </label>
      {children}
      {belowChildren && <div className="text-[11px] leading-tight text-fg-tertiary">{belowChildren}</div>}
    </div>
  );
}

interface NumberInputProps {
  value: number;
  onChange: (v: number) => void;
  min?: number;
  max?: number;
  step?: number;
  placeholder?: string;
  /** When true, the input renders read-only (greyed, blocks edits). Value
   *  is still shown so users see the current auto-filled figure. */
  disabled?: boolean;
  /** Hover tooltip, especially useful with disabled to explain the field
   *  is auto-derived from something else. */
  title?: string;
}

export function SettingsNumberInput({
  value,
  onChange,
  min = 0,
  max = 999999999,
  step = 1,
  placeholder,
  disabled,
  title,
}: NumberInputProps) {
  const [draft, setDraft] = useState(String(value));
  const [focused, setFocused] = useState(false);

  useEffect(() => {
    if (!focused) {
      setDraft(String(value));
    }
  }, [focused, value]);

  const commit = (raw: string) => {
    const trimmed = raw.trim();
    if (trimmed === "" || trimmed === "-" || trimmed === "." || trimmed === "-.") {
      setDraft(String(value));
      return;
    }
    const parsed = parseFloat(trimmed);
    if (!Number.isFinite(parsed)) {
      setDraft(String(value));
      return;
    }
    const clamped = Math.min(max, Math.max(min, parsed));
    setDraft(String(clamped));
    onChange(clamped);
  };

  return (
    <input
      type="number"
      value={draft}
      disabled={disabled}
      readOnly={disabled}
      title={title}
      onChange={(e) => {
        if (disabled) return;
        const raw = e.target.value;
        setDraft(raw);
        if (raw.trim() === "" || raw === "-" || raw === "." || raw === "-.") return;
        const v = parseFloat(raw);
        if (Number.isFinite(v) && v >= min && v <= max) onChange(v);
      }}
      onFocus={() => setFocused(true)}
      onBlur={(e) => {
        setFocused(false);
        if (!disabled) commit(e.target.value);
      }}
      min={min}
      max={max}
      step={step}
      placeholder={placeholder}
      className={`w-44 px-2 py-1 bg-surface-0 border border-eve-border rounded-md text-fg text-sm tabular-nums
                 focus:outline-none focus:border-eve-accent focus:ring-1 focus:ring-eve-accent/30
                 transition-colors
                 [appearance:textfield] [&::-webkit-outer-spin-button]:appearance-none [&::-webkit-inner-spin-button]:appearance-none
                 ${disabled ? "opacity-70 cursor-not-allowed text-fg-tertiary" : ""}`}
    />
  );
}

interface SelectInputProps {
  value: string | number;
  onChange: (v: string) => void;
  options: { value: string | number; label: string }[];
}

export function SettingsSelect({ value, onChange, options }: SelectInputProps) {
  return (
    <select
      value={value}
      onChange={(e) => onChange(e.target.value)}
      className="w-full px-2 py-1 bg-surface-0 border border-eve-border rounded-md text-fg text-sm
                 focus:outline-none focus:border-eve-accent focus:ring-1 focus:ring-eve-accent/30
                 transition-colors"
    >
      {options.map((opt) => (
        <option key={opt.value} value={opt.value}>
          {opt.label}
        </option>
      ))}
    </select>
  );
}

interface CheckboxInputProps {
  checked: boolean;
  onChange: (v: boolean) => void;
  label?: string;
  /** When true, ignores clicks and grey-styles the control. The underlying
   *  `checked` value is still displayed so a user re-enabling the field
   *  gets their preference back — no state loss. */
  disabled?: boolean;
  /** Hover tooltip for the disabled state (or the whole control). */
  title?: string;
}

export function SettingsCheckbox({ checked, onChange, label, disabled, title }: CheckboxInputProps) {
  return (
    <div
      className={`flex items-center h-[34px] ${disabled ? "opacity-50" : ""}`}
      title={title}
    >
      <label className={`relative inline-flex items-center gap-2 ${disabled ? "cursor-not-allowed" : "cursor-pointer"}`}>
        <input
          type="checkbox"
          checked={checked}
          disabled={disabled}
          onChange={(e) => {
            if (disabled) return;
            onChange(e.target.checked);
          }}
          className="sr-only peer"
        />
        <div className="w-9 h-5 bg-surface-0 border border-eve-border rounded-full peer
                      peer-checked:bg-eve-accent/30 peer-checked:border-eve-accent
                      after:content-[''] after:absolute after:top-[2px] after:left-[2px]
                      after:bg-fg-tertiary after:rounded-full after:h-4 after:w-4
                      after:transition-all peer-checked:after:translate-x-4 peer-checked:after:bg-eve-accent" />
        {label && <span className="text-xs text-fg-secondary">{label}</span>}
      </label>
    </div>
  );
}

// Grid wrapper for settings fields
interface SettingsGridProps {
  children: ReactNode;
  cols?: number;
}

export function SettingsGrid({ children, cols: _cols }: SettingsGridProps) {
  // Historical: this was a CSS grid with a fixed column count. That made
  // narrow number-inputs float in wide cells, wasting horizontal space.
  // Switched to flex-wrap so each field takes its natural width and left-
  // aligns tight; wider inputs (selects, autocompletes) wrap to the next
  // row as needed. cols is accepted for backwards compat but no longer
  // used — layout is driven by each SettingsField's own child width.
  //
  // items-start (not items-end) so fields with an optional `belowChildren`
  // caption line don't push their siblings vertically out of alignment —
  // labels stay level across the row.
  void _cols;
  return (
    <div className="flex flex-wrap gap-x-3 gap-y-3 items-start">
      {children}
    </div>
  );
}

// Hints section at the bottom of settings
interface SettingsHintsProps {
  hints: string[];
}

export function SettingsHints({ hints }: SettingsHintsProps) {
  if (hints.length === 0) return null;
  return (
    <div className="mt-3 space-y-1 border-t border-eve-border/40 pt-2 text-xs text-fg-tertiary">
      {hints.map((hint, i) => (
        <p key={i}>• {hint}</p>
      ))}
    </div>
  );
}
