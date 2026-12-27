import { describe, expect, it } from "vitest";
import { haulShoppingList } from "./hauling";
import type { HaulLine } from "./types";

const line = (type_name: string, qty: number, sell: HaulLine["sell"]) => ({ type_name, qty, sell }) as HaulLine;

describe("haulShoppingList", () => {
  it("adds up an item sold two ways, since it is bought once", () => {
    expect(haulShoppingList([line("Tritanium", 10, "instant"), line("Drone", 2, "list"), line("Tritanium", 5, "list")])).toBe(
      "Tritanium\t15\nDrone\t2",
    );
  });
});
