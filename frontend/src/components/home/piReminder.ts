import type { PIAlphaTimer, PIPlanetRow } from "@/lib/types";

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/** "3d 4h", "5h", "12m". */
export function piDuration(ms: number): string {
  const abs = Math.max(0, ms);
  if (abs >= DAY) {
    const hours = Math.floor((abs % DAY) / HOUR);
    return hours > 0 ? `${Math.floor(abs / DAY)}d ${hours}h` : `${Math.floor(abs / DAY)}d`;
  }
  if (abs >= HOUR) return `${Math.floor(abs / HOUR)}h`;
  return `${Math.floor(abs / MINUTE)}m`;
}

export interface PICharacterStatus {
  id: number;
  name: string;
  /** Planets with extractors, and how many of them have at least one stopped. */
  planets: number;
  stopped: number;
  /** When the next running program ends, in epoch ms. */
  nextEnd?: number;
}

/**
 * One line per character from the colony rows. Planets without extractors are
 * left out, and a planet whose details couldn't be read is counted in `unread`
 * rather than shown as running.
 */
export function piCharacterStatuses(rows: PIPlanetRow[], now: number): { characters: PICharacterStatus[]; unread: number } {
  const byId = new Map<number, PICharacterStatus>();
  let unread = 0;
  for (const row of rows) {
    if (row.status === "detail_unavailable") {
      unread++;
      continue;
    }
    if (row.extractor_pins <= 0) continue;
    const c = byId.get(row.character_id) ?? { id: row.character_id, name: row.character_name, planets: 0, stopped: 0 };
    byId.set(row.character_id, c);
    c.planets++;
    const end = Date.parse(row.next_expiry);
    // No end time means the extractor has no program installed. The time is
    // compared here too, so a page left open notices a program running out.
    if (!Number.isFinite(end) || end <= now) c.stopped++;
    else if (c.nextEnd === undefined || end < c.nextEnd) c.nextEnd = end;
  }
  const characters = [...byId.values()].sort(
    (a, b) =>
      Number(b.stopped > 0) - Number(a.stopped > 0) ||
      (a.nextEnd ?? 0) - (b.nextEnd ?? 0) ||
      a.name.localeCompare(b.name),
  );
  return { characters, unread };
}

/** Time since the last reset, and whether it is past the program length. */
export function piAlphaAge(timer: PIAlphaTimer | null, now: number): { ms: number; overdue: boolean } | null {
  const at = timer?.reset_at ? Date.parse(timer.reset_at) : NaN;
  if (!timer || !Number.isFinite(at)) return null;
  const ms = Math.max(0, now - at);
  return { ms, overdue: ms > timer.cycle_days * DAY };
}
