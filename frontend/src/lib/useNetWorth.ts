import { useEffect, useState } from "react";
import { getNetWorth } from "./api";
import type { NetWorthResponse } from "./types";

/** A stored figure older than this is refreshed when a screen shows it. */
const STALE_MS = 6 * 60 * 60 * 1000;

export function netWorthIsStale(resp: NetWorthResponse, now = Date.now()): boolean {
  const at = resp.as_of ? Date.parse(resp.as_of) : NaN;
  return !resp.networth || !Number.isFinite(at) || now - at > STALE_MS;
}

/**
 * The included total, or one character's own share of it. Undefined when that
 * character has not been counted yet, so a screen shows a dash, not zero.
 */
export function netWorthTotal(resp: NetWorthResponse | null, characterId?: number): number | undefined {
  const nw = resp?.networth;
  if (!nw) return undefined;
  if (!characterId) return nw.total_isk;
  return nw.holders.find((h) => h.kind === "character" && h.id === characterId)?.total_isk;
}

/**
 * The one net worth figure, for any screen that shows it. It is the same stored
 * snapshot Home reads (internal/api/networth.go), so two screens can't disagree;
 * never add up wallets and orders locally instead.
 */
export function useNetWorth(enabled = true): NetWorthResponse | null {
  const [resp, setResp] = useState<NetWorthResponse | null>(null);
  useEffect(() => {
    if (!enabled) return;
    let cancelled = false;
    void (async () => {
      try {
        const stored = await getNetWorth({ days: 1 });
        if (cancelled) return;
        setResp(stored);
        if (!netWorthIsStale(stored)) return;
        const fresh = await getNetWorth({ refresh: true, days: 1 });
        if (!cancelled) setResp(fresh);
      } catch {
        // Keep the stored figure, or the dash; Home reports refresh errors.
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [enabled]);
  return resp;
}
