import { describe, expect, it } from "vitest";
import { climbFor, climbWaitDays } from "./climb";
import type { ClimbProfile } from "./types";

const profile: ClimbProfile = {
  basis: "history",
  horizon_days: 90,
  starts: 60,
  stretches: 3,
  rungs: [
    { rise_pct: 10, hit_rate: 0.5, median_days: 20, mean_days: 30, miss_return_pct: -2 },
    { rise_pct: 20, hit_rate: 0, median_days: 0, mean_days: 0, miss_return_pct: -1 },
  ],
};

describe("climbFor", () => {
  it("judges a target by the next bigger measured rise", () => {
    expect(climbFor(profile, 10)?.rise_pct).toBe(10);
    expect(climbFor(profile, 11)?.rise_pct).toBe(20);
    expect(climbFor(profile, 500)?.rise_pct).toBe(20);
  });
  it("has no answer without history or for a target already met", () => {
    expect(climbFor({ ...profile, basis: "none" }, 10)).toBeNull();
    expect(climbFor(profile, 0)).toBeNull();
    expect(climbFor(undefined, 10)).toBeNull();
  });
  it("counts misses as the full horizon", () => {
    expect(climbWaitDays(profile, profile.rungs![0])).toBe(60);
    expect(climbWaitDays(profile, profile.rungs![1])).toBe(90);
  });
});
