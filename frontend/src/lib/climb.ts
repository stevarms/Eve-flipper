import type { ClimbProfile, ClimbRung } from "./types";

/** Past this the hold is called out as tying ISK up. Mirrors
 *  engine.CapitalReviewLongHoldDays. */
export const LONG_HOLD_DAYS = 30;

/** The record for a rise of at least `risePct`. A target between two measured
 *  rises is judged by the bigger one. Mirrors engine.ClimbProfile.For. */
export function climbFor(profile: ClimbProfile | null | undefined, risePct: number): ClimbRung | null {
  const rungs = profile?.basis === "history" ? (profile.rungs ?? []) : [];
  if (rungs.length === 0 || !(risePct > 0)) return null;
  return rungs.find((r) => r.rise_pct >= risePct - 1e-9) ?? rungs[rungs.length - 1];
}

/** Average days the ISK is committed: hits leave when they hit, misses sit out
 *  the whole horizon. */
export function climbWaitDays(profile: ClimbProfile, rung: ClimbRung): number {
  return rung.hit_rate * rung.mean_days + (1 - rung.hit_rate) * profile.horizon_days;
}
