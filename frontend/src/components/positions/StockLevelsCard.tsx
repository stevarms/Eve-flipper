import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/stat";
import { ItemRef } from "@/components/ui/ItemRef";
import { useGlobalToast } from "@/components/Toast";
import { formatNumber } from "@/lib/format";
import type { TranslationKey } from "@/lib/i18n";
import { refillLines } from "@/lib/positionTools";
import type { PositionStockLevel } from "@/lib/types";

/**
 * What the stockpiles are running low on, in one line that opens into the list.
 * Setting minimums stays on the Stockpiles page; this only says when to look.
 */
export function StockLevelsCard({
  levels,
  onOpen,
  t,
}: {
  levels: PositionStockLevel[];
  onOpen: () => void;
  t: (key: TranslationKey, params?: Record<string, string | number>) => string;
}) {
  const { addToast } = useGlobalToast();
  const [open, setOpen] = useState(false);
  const short = levels.filter((l) => l.short > 0);
  if (levels.length === 0) return null;

  const copy = () =>
    navigator.clipboard
      .writeText(refillLines(short))
      .then(() => addToast(t("positionsRefillCopied"), "success", 2000))
      .catch(() => addToast(t("positionsRefillCopyFailed"), "error", 3000));

  const Chevron = open ? ChevronDown : ChevronRight;
  return (
    <Card className="p-3">
      <div className="flex flex-wrap items-center justify-between gap-2 text-[13px]">
        {short.length > 0 ? (
          <button
            type="button"
            onClick={() => setOpen((v) => !v)}
            aria-expanded={open}
            className="inline-flex items-center gap-1.5 text-warn hover:text-fg"
          >
            <Chevron className="h-3.5 w-3.5" />
            {t("positionsStockLow", { n: short.length, total: levels.length })}
          </button>
        ) : (
          <span className="text-fg-tertiary">{t("positionsStockFull", { total: levels.length })}</span>
        )}
        <span className="flex items-center gap-2">
          {short.length > 0 && (
            <Button variant="outline" size="sm" onClick={() => void copy()}>
              {t("positionsRefillCopy")}
            </Button>
          )}
          <Button variant="ghost" size="sm" onClick={onOpen}>
            {t("positionsOpenStockpiles")}
          </Button>
        </span>
      </div>
      {open && short.length > 0 && (
        <div className="mt-2 max-h-56 overflow-auto">
          <table className="w-full text-[13px]">
            <tbody>
              {short.map((l) => (
                <tr key={`${l.stockpile_id}-${l.type_id}`} className="border-t border-eve-border/40">
                  <td className="py-1 pr-3">
                    <ItemRef typeId={l.type_id} name={l.type_name} />
                  </td>
                  <td className="px-3 py-1 text-fg-tertiary">{l.stockpile_name}</td>
                  <td className="py-1 pl-3 text-right tabular-nums text-fg-secondary">
                    {t("positionsStockShort", {
                      short: formatNumber(l.short),
                      have: formatNumber(l.current),
                      min: formatNumber(l.minimum),
                    })}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}
