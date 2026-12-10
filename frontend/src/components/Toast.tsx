import { useCallback, useEffect, useMemo, useRef, useState, createContext, useContext, type ReactNode } from "react";

export type ToastType = "info" | "success" | "error" | "warning";

export interface ToastAction {
  label: string;
  onClick: () => void;
}

export interface ToastMessage {
  id: number;
  text: string;
  type: ToastType;
  action?: ToastAction;
}

let toastId = 0;

// Callers pass short durations (often 2–3 s) that are too quick to read.
// Enforce a per-type floor plus reading time for longer messages; errors and
// warnings stay up longest because they usually need acting on.
const MIN_DURATION_MS: Record<ToastType, number> = {
  info: 5000,
  success: 5000,
  warning: 8000,
  error: 10000,
};

function readableDuration(text: string, type: ToastType, requested: number): number {
  const readingMs = 2000 + text.length * 60;
  return Math.max(requested, MIN_DURATION_MS[type], readingMs);
}

export function useToast() {
  const [toasts, setToasts] = useState<ToastMessage[]>([]);
  const timersRef = useRef<Map<number, ReturnType<typeof setTimeout>>>(new Map());

  // Cleanup all pending timers on unmount
  useEffect(() => {
    const timers = timersRef.current;
    return () => {
      for (const timer of timers.values()) {
        clearTimeout(timer);
      }
      timers.clear();
    };
  }, []);

  const removeToast = useCallback((id: number) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
    const timer = timersRef.current.get(id);
    if (timer) {
      clearTimeout(timer);
      timersRef.current.delete(id);
    }
  }, []);

  // Remaining on-screen time per toast, so hovering can pause and resume it.
  const remainingRef = useRef<Map<number, { ms: number; startedAt: number }>>(new Map());

  const schedule = useCallback((id: number, ms: number) => {
    remainingRef.current.set(id, { ms, startedAt: Date.now() });
    const timer = setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
      timersRef.current.delete(id);
      remainingRef.current.delete(id);
    }, ms);
    timersRef.current.set(id, timer);
  }, []);

  const addToast = useCallback((text: string, type: ToastType = "info", duration = 4000, action?: ToastAction) => {
    const id = ++toastId;
    setToasts((prev) => [...prev, { id, text, type, action }]);
    schedule(id, readableDuration(text, type, duration));
    return id;
  }, [schedule]);

  const pauseToast = useCallback((id: number) => {
    const timer = timersRef.current.get(id);
    const rem = remainingRef.current.get(id);
    if (!timer || !rem) return;
    clearTimeout(timer);
    timersRef.current.delete(id);
    remainingRef.current.set(id, { ms: Math.max(0, rem.ms - (Date.now() - rem.startedAt)), startedAt: 0 });
  }, []);

  const resumeToast = useCallback((id: number) => {
    if (timersRef.current.has(id)) return;
    const rem = remainingRef.current.get(id);
    if (!rem) return;
    // Give the reader a moment after the pointer leaves.
    schedule(id, Math.max(rem.ms, 1500));
  }, [schedule]);

  return { toasts, addToast, removeToast, pauseToast, resumeToast };
}

// Context for global toast access
interface ToastContextType {
  addToast: (text: string, type?: ToastType, duration?: number, action?: ToastAction) => number;
  removeToast: (id: number) => void;
}

const ToastContext = createContext<ToastContextType | null>(null);

export function ToastProvider({ children }: { children: ReactNode }) {
  const { toasts, addToast, removeToast, pauseToast, resumeToast } = useToast();

  // `toasts` lives in this component, so it re-renders on every toast. An
  // object literal here would hand every useGlobalToast() consumer a new
  // context value each time — which used to mean a handful of components and
  // now means every row-action button in every table (see ui/rowAction.ts).
  // Both callbacks are already useCallback-stable, so this identity never
  // changes after mount.
  const value = useMemo(() => ({ addToast, removeToast }), [addToast, removeToast]);

  return (
    <ToastContext.Provider value={value}>
      {children}
      <ToastContainer toasts={toasts} removeToast={removeToast} onPause={pauseToast} onResume={resumeToast} />
    </ToastContext.Provider>
  );
}

export function useGlobalToast() {
  const context = useContext(ToastContext);
  if (!context) {
    throw new Error("useGlobalToast must be used within a ToastProvider");
  }
  return context;
}

const NO_TOASTS: ToastContextType = { addToast: () => 0, removeToast: () => {} };

/**
 * Like useGlobalToast, but silent instead of fatal when there is no provider.
 *
 * For the shared leaf primitives in components/ui, which are rendered bare in
 * unit tests. Feature components should keep using useGlobalToast — a missing
 * provider there is a real wiring bug and should stay loud.
 */
export function useOptionalToast(): ToastContextType {
  return useContext(ToastContext) ?? NO_TOASTS;
}

export function ToastContainer({
  toasts,
  removeToast,
  onPause,
  onResume,
}: {
  toasts: ToastMessage[];
  removeToast: (id: number) => void;
  onPause?: (id: number) => void;
  onResume?: (id: number) => void;
}) {
  if (toasts.length === 0) return null;

  return (
    <div className="fixed top-4 right-4 z-[100] flex max-w-md flex-col gap-2 pointer-events-none">
      {toasts.map((toast) => (
        <ToastItem key={toast.id} toast={toast} onRemove={removeToast} onPause={onPause} onResume={onResume} />
      ))}
    </div>
  );
}

function ToastItem({
  toast,
  onRemove,
  onPause,
  onResume,
}: {
  toast: ToastMessage;
  onRemove: (id: number) => void;
  onPause?: (id: number) => void;
  onResume?: (id: number) => void;
}) {
  const { text, type, action, id } = toast;
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    requestAnimationFrame(() => setVisible(true));
  }, []);

  // The card itself is always the OPAQUE surface colour; the type tint is a
  // separate layer inside it. A translucent card lets the page text behind it
  // bleed through and makes the toast unreadable.
  const accent: Record<ToastType, { border: string; tint: string; bar: string; icon: string }> = {
    info: { border: "border-eve-accent/60", tint: "bg-eve-accent/10", bar: "bg-eve-accent", icon: "text-eve-accent" },
    success: { border: "border-profit/60", tint: "bg-profit/10", bar: "bg-profit", icon: "text-profit" },
    error: { border: "border-loss/70", tint: "bg-loss/15", bar: "bg-loss", icon: "text-loss" },
    warning: { border: "border-warn/70", tint: "bg-warn/15", bar: "bg-warn", icon: "text-warn" },
  };
  const a = accent[type];

  const iconMap: Record<ToastType, string> = {
    info: "i",
    success: "✓",
    error: "✕",
    warning: "!",
  };

  return (
    <div
      role={type === "error" || type === "warning" ? "alert" : "status"}
      onMouseEnter={() => onPause?.(id)}
      onMouseLeave={() => onResume?.(id)}
      className={`relative overflow-hidden rounded-md border bg-surface-1 shadow-2xl pointer-events-auto
        transition-all duration-300 ${a.border} ${visible ? "opacity-100 translate-x-0" : "opacity-0 translate-x-4"}`}
    >
      <div className={`absolute inset-0 ${a.tint}`} aria-hidden />
      <div className={`absolute inset-y-0 left-0 w-1 ${a.bar}`} aria-hidden />
      <div className="relative flex items-start gap-2.5 py-3 pl-4 pr-2 text-sm text-fg">
        <span className={`mt-px w-4 shrink-0 text-center font-bold ${a.icon}`} aria-hidden>
          {iconMap[type]}
        </span>
        <span className="min-w-0 flex-1 break-words leading-snug">{text}</span>
        {action && (
          <button
            className="ml-1 shrink-0 rounded border border-eve-accent/40 px-2 py-0.5 text-xs font-semibold text-eve-accent transition-colors hover:bg-eve-accent/10"
            onClick={() => { action.onClick(); onRemove(id); }}
          >
            {action.label}
          </button>
        )}
        <button
          type="button"
          onClick={() => onRemove(id)}
          aria-label="Dismiss"
          className="-my-0.5 shrink-0 rounded px-1.5 text-fg-tertiary transition-colors hover:bg-surface-2 hover:text-fg"
        >
          ×
        </button>
      </div>
    </div>
  );
}
