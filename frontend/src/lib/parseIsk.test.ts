import { describe, expect, it } from "vitest";
import { parseIsk } from "./parseIsk";

describe("parseIsk", () => {
  it.each([
    ["202500000", 202_500_000],
    ["202,500,000", 202_500_000],
    ["202.5m", 202_500_000],
    [" 1.2 B isk", 1_200_000_000],
    ["0", 0],
  ])("reads %s", (input, want) => expect(parseIsk(input)).toBeCloseTo(want, 2));

  it.each(["", "abc", "-5", "202,5", "200-205m", "1.2.3"])("rejects %s", (input) =>
    expect(parseIsk(input)).toBeNull(),
  );
});
