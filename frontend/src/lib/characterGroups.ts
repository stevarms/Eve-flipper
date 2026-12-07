/* Character groups: named sets of characters ("Main trio"), stored on the
 * server, and the group this browser has active.
 *
 * While a group is active, "all characters" means the characters in it. The
 * API layer applies that in one place: every request that asks for all
 * characters gets the group's ids as `character_ids` (see withActiveGroup),
 * and the backend narrows to them. */

export interface CharacterGroup {
  id: string;
  name: string;
  character_ids: number[];
}

const ACTIVE_KEY = "eve-flipper-character-group";

let groups: CharacterGroup[] = [];
let activeId: string | null = readActiveId();
const listeners = new Set<() => void>();

function readActiveId(): string | null {
  try {
    return localStorage.getItem(ACTIVE_KEY) || null;
  } catch {
    return null;
  }
}

function emit() {
  for (const fn of listeners) fn();
}

export function subscribeCharacterGroups(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function getCharacterGroupsSnapshot(): { groups: CharacterGroup[]; activeId: string | null } {
  return snapshot;
}
let snapshot = { groups, activeId };

function update() {
  snapshot = { groups, activeId };
  emit();
}

export function setKnownCharacterGroups(next: CharacterGroup[]) {
  groups = next;
  // A deleted group stops being active.
  if (activeId && !groups.some((g) => g.id === activeId)) setActiveCharacterGroup(null);
  else update();
}

export function setActiveCharacterGroup(id: string | null) {
  activeId = id;
  try {
    if (id) localStorage.setItem(ACTIVE_KEY, id);
    else localStorage.removeItem(ACTIVE_KEY);
  } catch {
    /* ignore */
  }
  update();
}

/** The active group, once groups are loaded. */
export function activeCharacterGroup(): CharacterGroup | null {
  if (!activeId) return null;
  return groups.find((g) => g.id === activeId) ?? null;
}

/** Adds `character_ids` to a URL that asks for all characters, when a group is active. */
export function withActiveGroup(url: string): string {
  const group = activeCharacterGroup();
  if (!group || group.character_ids.length === 0) return url;
  const q = url.indexOf("?");
  if (q < 0) return url;
  const params = new URLSearchParams(url.slice(q + 1));
  const asksAll =
    params.get("scope") === "all" ||
    params.get("character_id") === "all" ||
    params.get("owner") === "characters" ||
    params.get("owner") === "all";
  if (!asksAll || params.has("character_ids")) return url;
  params.set("character_ids", group.character_ids.join(","));
  return `${url.slice(0, q)}?${params.toString()}`;
}

export function newGroupId(): string {
  return `g${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
}
