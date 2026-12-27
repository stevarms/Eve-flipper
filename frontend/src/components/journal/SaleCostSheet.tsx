import { useEffect, useMemo, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Sheet, SheetContent } from "@/components/ui/sheet";
import {
  getJournalLots,
  setJournalSaleCosts,
  type JournalFIFOMode,
  type JournalLot,
} from "@/lib/api";
import { formatIsk } from "@/lib/format";
import { useI18n } from "@/lib/i18n";
import { parseIsk } from "@/lib/parseIsk";

/**
 * Buy-price entry for units already sold.
 *
 * Lists the sales of one item that have no purchase on record, across every
 * wallet and the whole history whatever the Ledger is filtered to: a filter can
 * hide the purchase, and a typed price should only stand in for one that truly
 * isn't there.
 */
export function SaleCostSheet({
  item,
  fifoMode,
  onClose,
  onSaved,
}: {
  item: { typeID: number; typeName: string } | null;
  fifoMode: JournalFIFOMode;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { t } = useI18n();
  const [sales, setSales] = useState<JournalLot[] | null>(null);
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [price, setPrice] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const typeID = item?.typeID ?? null;
  useEffect(() => {
    if (typeID == null) return;
    let cancelled = false;
    setSales(null);
    setSelected(new Set());
    setPrice("");
    setError(null);
    getJournalLots(typeID, { scope: { include_all: true }, days: "all", fifoMode })
      .then(({ lots }) => {
        if (cancelled) return;
        const open = (lots ?? [])
          .filter((l) => l.source === "orphan" || l.manual_cost)
          .sort((a, b) => b.sell_date.localeCompare(a.sell_date));
        setSales(open);
        // Sales still missing a price are what the user came for. With none
        // missing they came to change one, so everything starts ticked.
        const missing = open.filter((l) => !l.manual_cost);
        const initial = missing.length > 0 ? missing : open;
        setSelected(new Set(initial.map((l) => l.sell_txn_id)));
        if (missing.length === 0 && open.length > 0) {
          setPrice(String(open[0].buy_unit_price ?? 0));
        }
      })
      .catch((e) => {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      });
    return () => {
      cancelled = true;
    };
  }, [typeID, fifoMode]);

  const chosen = useMemo(
    () => (sales ?? []).filter((l) => selected.has(l.sell_txn_id)),
    [sales, selected],
  );
  const units = chosen.reduce((n, l) => n + l.matched_qty, 0);
  const unitCost = parseIsk(price);
  const profit =
    unitCost == null
      ? null
      : chosen.reduce((n, l) => n + l.sell_gross - l.sell_fees - unitCost * l.matched_qty, 0);

  const save = async (cost: number | null) => {
    if (typeID == null || chosen.length === 0) return;
    setBusy(true);
    setError(null);
    try {
      await setJournalSaleCosts(typeID, chosen.map((l) => l.sell_txn_id), cost);
      onSaved();
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const toggle = (id: number) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  return (
    <Sheet open={item != null} onOpenChange={(o) => !o && onClose()}>
      <SheetContent
        width="w-[460px]"
        title={t("saleCostTitle", { item: item?.typeName ?? "" })}
        description={t("saleCostDesc")}
        footer={
          <>
            {chosen.some((l) => l.manual_cost) && (
              <Button variant="ghost" size="sm" onClick={() => void save(null)} disabled={busy}>
                {t("saleCostRemove")}
              </Button>
            )}
            <Button variant="ghost" size="sm" onClick={onClose} disabled={busy}>
              {t("positionsAddCancel")}
            </Button>
            <Button
              variant="primary"
              size="sm"
              onClick={() => void save(unitCost)}
              disabled={busy || unitCost == null || chosen.length === 0}
            >
              {t("positionsAddSave")}
            </Button>
          </>
        }
      >
        <div className="space-y-3 font-ui text-t-caption">
          {error && <div className="rounded-md bg-loss/10 px-2 py-1.5 text-loss">{error}</div>}
          {sales == null && !error && <div className="text-fg-tertiary">{t("journalLoading")}</div>}
          {sales?.length === 0 && <div className="text-fg-secondary">{t("saleCostNone")}</div>}
          {sales != null && sales.length > 0 && (
            <>
              <label className="block space-y-1">
                <span className="text-fg-secondary">{t("saleCostPrice")}</span>
                <Input
                  autoFocus
                  value={price}
                  onChange={(e) => setPrice(e.target.value)}
                  placeholder="202.5m"
                  aria-invalid={price !== "" && unitCost == null}
                />
              </label>
              {price !== "" && unitCost == null && (
                <div className="text-loss">{t("saleCostInvalid")}</div>
              )}
              {profit != null && chosen.length > 0 && (
                <div className="text-fg-secondary">
                  {t("saleCostPreview", {
                    units: units.toLocaleString(),
                    cost: formatIsk((unitCost ?? 0) * units),
                    profit: formatIsk(profit),
                  })}
                </div>
              )}
              <ul className="divide-y divide-eve-border/40 rounded-md bg-surface-2/50">
                {sales.map((l) => (
                  <li key={l.sell_txn_id}>
                    <label className="flex cursor-pointer items-center gap-2 px-2 py-1.5 tabular-nums">
                      <input
                        type="checkbox"
                        checked={selected.has(l.sell_txn_id)}
                        onChange={() => toggle(l.sell_txn_id)}
                        className="accent-eve-accent"
                      />
                      <span className="text-fg-tertiary">{l.sell_date.slice(0, 10)}</span>
                      <span className="text-fg">
                        {l.matched_qty.toLocaleString()} × {formatIsk(l.sell_unit_price)}
                      </span>
                      {l.manual_cost && (
                        <span className="ml-auto text-fg-tertiary">
                          {t("saleCostCurrent", { price: formatIsk(l.buy_unit_price ?? 0) })}
                        </span>
                      )}
                    </label>
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}
