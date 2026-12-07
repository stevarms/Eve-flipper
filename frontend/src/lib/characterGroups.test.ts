import { afterEach, describe, expect, it } from "vitest";
import { setActiveCharacterGroup, setKnownCharacterGroups, withActiveGroup } from "./characterGroups";

describe("withActiveGroup", () => {
  afterEach(() => {
    setKnownCharacterGroups([]);
    setActiveCharacterGroup(null);
  });

  it("leaves URLs alone when no group is active", () => {
    expect(withActiveGroup("/api/auth/income?scope=all")).toBe("/api/auth/income?scope=all");
  });

  it("narrows all-character requests to the active group", () => {
    setKnownCharacterGroups([{ id: "g", name: "Main trio", character_ids: [1, 2, 3] }]);
    setActiveCharacterGroup("g");
    expect(withActiveGroup("/api/auth/income?scope=all&window_minutes=60")).toBe(
      "/api/auth/income?scope=all&window_minutes=60&character_ids=1%2C2%2C3",
    );
    expect(withActiveGroup("/api/auth/character?owner=characters")).toContain("character_ids=");
  });

  it("does not touch single-character or corporation requests", () => {
    setKnownCharacterGroups([{ id: "g", name: "Main trio", character_ids: [1, 2] }]);
    setActiveCharacterGroup("g");
    expect(withActiveGroup("/api/auth/income?character_id=7")).toBe("/api/auth/income?character_id=7");
    expect(withActiveGroup("/api/auth/character?owner=corp:9")).toBe("/api/auth/character?owner=corp:9");
    expect(withActiveGroup("/api/auth/networth")).toBe("/api/auth/networth");
  });

  it("drops a deleted group", () => {
    setKnownCharacterGroups([{ id: "g", name: "Main trio", character_ids: [1] }]);
    setActiveCharacterGroup("g");
    setKnownCharacterGroups([]);
    expect(withActiveGroup("/api/x?scope=all")).toBe("/api/x?scope=all");
  });
});
