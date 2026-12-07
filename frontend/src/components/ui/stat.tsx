import type { ReactNode } from "react";
import { cn } from "@/lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "./tooltip";

/* Card, Stat and Breakdown: the house pattern for numbers since the UI
 * overhaul. A card is a surface step with no outline. A stat is a label over a
 * figure; give it a breakdown and hovering the figure shows how it is made up,
 * row by row, adding up to the total. */

export function Card({
  title,
  action,
  className,
  children,
}: {
  title?: ReactNode;
  action?: ReactNode;
  className?: string;
  children: ReactNode;
}) {
  return (
    <section className={cn("rounded-[10px] bg-surface-1 p-4", className)}>
      {(title || action) && (
        <div className="mb-3 flex items-center justify-between gap-3">
          {title && <h2 className="text-sm font-semibold text-fg">{title}</h2>}
          {action}
        </div>
      )}
      {children}
    </section>
  );
}

export interface BreakdownRow {
  label: ReactNode;
  value: string;
  /** Subtle rows (counts, notes) render dimmer and don't read as addends. */
  muted?: boolean;
}

export function Breakdown({ title, rows, total }: { title?: ReactNode; rows: BreakdownRow[]; total?: { label: ReactNode; value: string } }) {
  return (
    <div className="min-w-[220px] text-xs">
      {title && <div className="mb-1.5 font-semibold text-fg">{title}</div>}
      <dl className="space-y-1">
        {rows.map((row, i) => (
          <div key={i} className={cn("flex justify-between gap-6", row.muted ? "text-fg-tertiary" : "text-fg-secondary")}>
            <dt>{row.label}</dt>
            <dd className="tabular-nums text-right">{row.value}</dd>
          </div>
        ))}
        {total && (
          <div className="mt-1.5 flex justify-between gap-6 border-t border-eve-border pt-1.5 font-semibold text-fg">
            <dt>{total.label}</dt>
            <dd className="tabular-nums text-right">{total.value}</dd>
          </div>
        )}
      </dl>
    </div>
  );
}

export type StatTone = "default" | "profit" | "loss" | "warn";

export function Stat({
  label,
  value,
  sub,
  tone = "default",
  size = "md",
  breakdown,
  onClick,
}: {
  label: ReactNode;
  value: ReactNode;
  sub?: ReactNode;
  tone?: StatTone;
  size?: "md" | "lg" | "xl";
  /** Shown on hover over the figure. */
  breakdown?: ReactNode;
  /** Makes the whole stat a button, e.g. to open the page behind it. */
  onClick?: () => void;
}) {
  const figure = (
    <span
      className={cn(
        "font-semibold tabular-nums leading-tight",
        size === "xl" ? "text-4xl" : size === "lg" ? "text-2xl" : "text-lg",
        tone === "profit" ? "text-profit" : tone === "loss" ? "text-loss" : tone === "warn" ? "text-warn" : "text-fg",
        breakdown && "cursor-help decoration-fg-tertiary/50 decoration-dotted underline-offset-4 hover:underline",
      )}
    >
      {value}
    </span>
  );
  const body = (
    <>
      <div className="text-xs text-fg-secondary">{label}</div>
      <div className="mt-1">
        {breakdown ? (
          <Tooltip delayDuration={150}>
            <TooltipTrigger asChild>{figure}</TooltipTrigger>
            <TooltipContent side="bottom" align="start" className="max-w-sm">
              {breakdown}
            </TooltipContent>
          </Tooltip>
        ) : (
          figure
        )}
      </div>
      {sub && <div className="mt-1 text-xs text-fg-tertiary">{sub}</div>}
    </>
  );
  if (onClick) {
    return (
      <button type="button" onClick={onClick} className="block w-full rounded-md text-left transition-colors hover:bg-surface-2/60 -m-1 p-1">
        {body}
      </button>
    );
  }
  return <div>{body}</div>;
}

/** One segmented control for a small set of modes (periods, views). */
export function Segmented<T extends string | number>({
  value,
  options,
  onChange,
  ariaLabel,
}: {
  value: T;
  options: { value: T; label: ReactNode }[];
  onChange: (value: T) => void;
  ariaLabel?: string;
}) {
  return (
    <div role="radiogroup" aria-label={ariaLabel} className="inline-flex rounded-md bg-surface-2 p-0.5">
      {options.map((opt) => (
        <button
          key={String(opt.value)}
          type="button"
          role="radio"
          aria-checked={opt.value === value}
          onClick={() => onChange(opt.value)}
          className={cn(
            "rounded px-2.5 py-1 text-xs transition-colors",
            opt.value === value ? "bg-surface-0 text-fg shadow-sm" : "text-fg-secondary hover:text-fg",
          )}
        >
          {opt.label}
        </button>
      ))}
    </div>
  );
}

/** "Why?" after a one-line notice: the long explanation, on hover or focus. */
export function Why({ children, label = "Why?" }: { children: ReactNode; label?: ReactNode }) {
  return (
    <Tooltip delayDuration={150}>
      <TooltipTrigger asChild>
        <button
          type="button"
          className="ml-1 cursor-help text-eve-accent decoration-dotted underline-offset-2 hover:underline focus-visible:underline focus-visible:outline-none"
        >
          {label}
        </button>
      </TooltipTrigger>
      <TooltipContent side="bottom" align="start" className="max-w-md">
        {children}
      </TooltipContent>
    </Tooltip>
  );
}
