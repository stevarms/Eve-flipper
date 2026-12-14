import { describe, expect, it } from "vitest";
import { csvCell, csvRow } from "./csv";

describe("csvCell", () => {
  it("quotes commas, quotes and line breaks", () => {
    expect(csvCell("a,b")).toBe('"a,b"');
    expect(csvCell('say "hi"')).toBe('"say ""hi"""');
    expect(csvCell("two\nlines")).toBe('"two\nlines"');
  });
  it("leaves plain values and numbers alone", () => {
    expect(csvCell("Tritanium")).toBe("Tritanium");
    expect(csvCell(-1250.5)).toBe("-1250.5");
    expect(csvCell(null)).toBe("");
  });
  it("defuses formulas", () => {
    expect(csvCell("=HYPERLINK(\"x\")")).toBe('"\'=HYPERLINK(""x"")"');
    expect(csvCell("@SUM(A1)")).toBe("'@SUM(A1)");
    expect(csvCell("-cmd")).toBe("'-cmd");
  });
  it("joins a row", () => {
    expect(csvRow(["a", 1, "b,c"])).toBe('a,1,"b,c"');
  });
});
