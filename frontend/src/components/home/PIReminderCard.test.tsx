/* @vitest-environment jsdom */

import "@testing-library/jest-dom/vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { PIPlanetRow } from "@/lib/types";

const api = vi.hoisted(() => ({
  getPIPlanets: vi.fn(),
  getPIAlphaTimer: vi.fn(),
  setPIAlphaTimer: vi.fn(),
}));
vi.mock("@/lib/api", () => api);

const { PIAlphaAlert, PIReminderCard } = await import("./PIReminderCard");
const { piCharacterStatuses, piDuration } = await import("./piReminder");

const HOUR = 3_600_000;
const ago = (ms: number) => new Date(Date.now() - ms).toISOString();

function planet(id: number, name: string, endsInHours: number | null, over: Partial<PIPlanetRow> = {}): PIPlanetRow {
  return {
    character_id: id,
    character_name: name,
    extractor_pins: 1,
    next_expiry: endsInHours === null ? "" : ago(-endsInHours * HOUR),
    status: "running",
    ...over,
  } as PIPlanetRow;
}

beforeEach(() => {
  api.getPIPlanets.mockResolvedValue({ planets: [], count: 0, warnings: [] });
  api.getPIAlphaTimer.mockResolvedValue({ reset_at: "", cycle_days: 7 });
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("piCharacterStatuses", () => {
  it("groups planets per character, stopped characters first", () => {
    const { characters, unread } = piCharacterStatuses(
      [
        planet(1, "Running", 30),
        planet(1, "Running", 20),
        planet(2, "Half", -2),
        planet(2, "Half", 40),
        planet(3, "No program", null),
        planet(4, "Factory only", null, { extractor_pins: 0 }),
        planet(5, "Unreadable", null, { extractor_pins: 0, status: "detail_unavailable" }),
      ],
      Date.now(),
    );
    expect(characters.map((c) => [c.name, c.stopped, c.planets])).toEqual([
      ["No program", 1, 1],
      ["Half", 1, 2],
      ["Running", 0, 2],
    ]);
    expect(piDuration((characters[2].nextEnd ?? 0) - Date.now() + 1000)).toBe("20h");
    expect(unread).toBe(1);
  });
});

describe("PIReminderCard", () => {
  it("resets the alpha timer and can undo it", async () => {
    const before = ago(3 * 24 * HOUR + 4 * HOUR);
    api.getPIAlphaTimer.mockResolvedValue({ reset_at: before, cycle_days: 7 });
    api.setPIAlphaTimer.mockImplementation(async (at?: string) => ({ reset_at: at ?? ago(0), cycle_days: 7 }));
    render(<PIReminderCard refreshKey={0} onOpenPlanets={vi.fn()} />);

    expect(await screen.findByText("3d 4h since extractor reset")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Reset" }));
    expect(await screen.findByText("0m since extractor reset")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "Undo" }));
    expect(api.setPIAlphaTimer).toHaveBeenLastCalledWith(before);
    expect(await screen.findByText("3d 4h since extractor reset")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Undo" })).not.toBeInTheDocument();
  });
});

describe("PIAlphaAlert", () => {
  it("warns only past the cycle length", async () => {
    api.getPIAlphaTimer.mockResolvedValue({ reset_at: ago(6.9 * 24 * HOUR), cycle_days: 7 });
    const { unmount } = render(<PIAlphaAlert />);
    await vi.waitFor(() => expect(api.getPIAlphaTimer).toHaveBeenCalled());
    await Promise.resolve();
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    unmount();

    api.getPIAlphaTimer.mockResolvedValue({ reset_at: ago(8 * 24 * HOUR), cycle_days: 7 });
    render(<PIAlphaAlert />);
    expect(await screen.findByRole("status")).toHaveTextContent("8d since the last extractor reset");
  });
});
