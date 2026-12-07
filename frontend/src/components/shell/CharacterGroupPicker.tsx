import { useSyncExternalStore } from "react";
import * as Popover from "@radix-ui/react-popover";
import { Check, ChevronDown, Users } from "lucide-react";
import {
  getCharacterGroupsSnapshot,
  setActiveCharacterGroup,
  subscribeCharacterGroups,
} from "@/lib/characterGroups";
import { useI18n } from "@/lib/i18n";
import { cn } from "@/lib/utils";

export function useCharacterGroups() {
  return useSyncExternalStore(subscribeCharacterGroups, getCharacterGroupsSnapshot);
}

/**
 * Top-bar picker for the active character group. A group narrows what
 * "all characters" means on every page, ISK/h auto start/stop included.
 */
export function CharacterGroupPicker({ characterCount }: { characterCount: number }) {
  const { t } = useI18n();
  const { groups, activeId } = useCharacterGroups();
  const active = groups.find((g) => g.id === activeId) ?? null;
  const row =
    "flex w-full items-center gap-2.5 rounded-md px-2.5 py-1.5 text-left text-[13px] transition-colors hover:bg-surface-3";

  return (
    <Popover.Root>
      <Popover.Trigger asChild>
        <button
          type="button"
          className="flex h-[34px] items-center gap-2 rounded-md border border-eve-border bg-eve-panel px-2.5 text-xs text-fg-secondary transition-colors hover:border-eve-accent/50 hover:text-fg"
          title={t("grpPickerTitle")}
          aria-label={t("grpPickerTitle")}
        >
          <Users className="h-3.5 w-3.5" aria-hidden="true" />
          <span className="max-w-[10rem] truncate">{active ? active.name : t("grpAll")}</span>
          <ChevronDown className="h-3 w-3 text-fg-tertiary" aria-hidden="true" />
        </button>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          align="end"
          sideOffset={6}
          className="z-50 min-w-[230px] rounded-lg border border-eve-border-light bg-surface-2 p-1 shadow-[0_8px_24px_rgba(0,0,0,0.5)]"
        >
          <div className="px-2.5 pb-1 pt-1.5 text-[11px] text-fg-tertiary">{t("grpPickerTitle")}</div>
          {[{ id: null as string | null, name: t("grpAll"), count: characterCount }, ...groups.map((g) => ({ id: g.id as string | null, name: g.name, count: g.character_ids.length }))].map(
            (item) => {
              const selected = item.id === (active?.id ?? null);
              return (
                <Popover.Close asChild key={item.id ?? "all"}>
                  <button
                    type="button"
                    className={cn(row, selected ? "text-fg" : "text-fg-secondary")}
                    onClick={() => setActiveCharacterGroup(item.id)}
                  >
                    <Check className={cn("h-3.5 w-3.5", selected ? "text-eve-accent" : "invisible")} />
                    <span className="flex-1 truncate">{item.name}</span>
                    <span className="tabular-nums text-fg-tertiary">{item.count}</span>
                  </button>
                </Popover.Close>
              );
            },
          )}
          <div className="mt-1 border-t border-eve-border px-2.5 pb-1 pt-2 text-[11px] leading-relaxed text-fg-tertiary">
            {t("grpManageHint")}
          </div>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}
