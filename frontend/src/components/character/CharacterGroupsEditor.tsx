import { useEffect, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { saveCharacterGroups } from "@/lib/api";
import { newGroupId, setKnownCharacterGroups, type CharacterGroup } from "@/lib/characterGroups";
import { useI18n } from "@/lib/i18n";
import type { AuthCharacter } from "@/lib/types";
import { useCharacterGroups } from "@/components/shell/CharacterGroupPicker";

/** Settings → Characters: create, rename and delete character groups. */
export function CharacterGroupsEditor({ characters }: { characters: AuthCharacter[] }) {
  const { t } = useI18n();
  const { groups } = useCharacterGroups();
  const [draft, setDraft] = useState<CharacterGroup[]>(groups);
  const [status, setStatus] = useState<"idle" | "saving" | "saved" | "error">("idle");
  const [error, setError] = useState("");

  useEffect(() => setDraft(groups), [groups]);

  const dirty = JSON.stringify(draft) !== JSON.stringify(groups);
  const sortedChars = [...characters].sort((a, b) => a.character_name.localeCompare(b.character_name));

  const patch = (id: string, next: Partial<CharacterGroup>) => {
    setStatus("idle");
    setDraft((prev) => prev.map((g) => (g.id === id ? { ...g, ...next } : g)));
  };
  const toggle = (group: CharacterGroup, charId: number) =>
    patch(group.id, {
      character_ids: group.character_ids.includes(charId)
        ? group.character_ids.filter((c) => c !== charId)
        : [...group.character_ids, charId].sort((a, b) => a - b),
    });

  const save = async () => {
    setStatus("saving");
    try {
      setKnownCharacterGroups(await saveCharacterGroups(draft));
      setStatus("saved");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setStatus("error");
    }
  };

  const incomplete = draft.some((g) => !g.name.trim() || g.character_ids.length === 0);

  return (
    <section className="rounded-lg bg-surface-1 p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h3 className="text-sm font-semibold text-fg">{t("grpEditorTitle")}</h3>
          <p className="mt-1 max-w-2xl text-xs leading-relaxed text-fg-tertiary">{t("grpEditorHint")}</p>
        </div>
        <button
          type="button"
          onClick={() => {
            setStatus("idle");
            setDraft((prev) => [...prev, { id: newGroupId(), name: "", character_ids: [] }]);
          }}
          className="inline-flex items-center gap-1.5 rounded-md bg-surface-2 px-2.5 py-1.5 text-xs text-fg-secondary hover:text-fg"
        >
          <Plus className="h-3.5 w-3.5" /> {t("grpNew")}
        </button>
      </div>

      {draft.length === 0 ? (
        <p className="mt-4 text-xs text-fg-tertiary">{t("grpNone")}</p>
      ) : (
        <div className="mt-4 space-y-3">
          {draft.map((group) => (
            <div key={group.id} className="rounded-md bg-surface-2 p-3">
              <div className="flex items-center gap-2">
                <input
                  value={group.name}
                  onChange={(e) => patch(group.id, { name: e.target.value })}
                  placeholder={t("grpName")}
                  maxLength={64}
                  aria-label={t("grpName")}
                  className="h-8 flex-1 rounded-md border border-eve-border bg-surface-0 px-2.5 text-sm text-fg outline-none focus:border-eve-accent"
                />
                <span className="text-xs tabular-nums text-fg-tertiary">{group.character_ids.length}</span>
                <button
                  type="button"
                  onClick={() => {
                    setStatus("idle");
                    setDraft((prev) => prev.filter((g) => g.id !== group.id));
                  }}
                  className="flex h-8 w-8 items-center justify-center rounded-md text-fg-tertiary hover:bg-surface-3 hover:text-loss"
                  aria-label={t("grpDelete")}
                  title={t("grpDelete")}
                >
                  <Trash2 className="h-4 w-4" />
                </button>
              </div>
              <div className="mt-2.5 grid grid-cols-1 gap-x-4 gap-y-1 sm:grid-cols-2 lg:grid-cols-3">
                {sortedChars.map((c) => (
                  <label key={c.character_id} className="flex cursor-pointer items-center gap-2 text-xs text-fg-secondary">
                    <input
                      type="checkbox"
                      checked={group.character_ids.includes(c.character_id)}
                      onChange={() => toggle(group, c.character_id)}
                      className="accent-eve-accent"
                    />
                    <span className="truncate">{c.character_name}</span>
                  </label>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}

      <div className="mt-4 flex items-center gap-3">
        <button
          type="button"
          disabled={!dirty || incomplete || status === "saving"}
          onClick={() => void save()}
          className="rounded-md bg-eve-accent px-3 py-1.5 text-xs font-semibold text-eve-on-accent disabled:cursor-not-allowed disabled:opacity-50"
        >
          {t("grpSave")}
        </button>
        {incomplete && <span className="text-xs text-fg-tertiary">{t("grpIncomplete")}</span>}
        {status === "saved" && !dirty && <span className="text-xs text-profit">{t("grpSaved")}</span>}
        {status === "error" && <span className="text-xs text-loss">{error}</span>}
      </div>
    </section>
  );
}
