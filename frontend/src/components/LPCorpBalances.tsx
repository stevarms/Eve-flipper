import { useEffect, useMemo, useState } from "react";
import { getCorpLPBalances, setCorpLPBalance, type CorpLPBalances, type CorpLPEntry } from "@/lib/api";
import { useI18n } from "@/lib/i18n";

// Corporation LP, typed by hand. ESI has no endpoint for a corporation's LP
// wallet, so this is the only record of it. The Advisor's get_lp_balances
// (and Claude Code over MCP) reports these entries, dated.

const BTN =
  "h-7 px-2.5 rounded-md bg-surface-2 text-fg-secondary hover:text-fg transition-colors text-xs disabled:opacity-40 disabled:cursor-not-allowed";
const INPUT = "h-7 px-2 rounded-md border border-eve-border bg-surface-1 text-fg text-xs tabular-nums outline-none focus:border-eve-accent";

interface Props {
  /** The store picked in the tab; the form starts on it. */
  storeCorporationID: number;
  onError: (msg: string) => void;
}

export function LPCorpBalances({ storeCorporationID, onError }: Props) {
  const { t } = useI18n();
  const [data, setData] = useState<CorpLPBalances | null>(null);
  const [holder, setHolder] = useState(0);
  const [store, setStore] = useState(storeCorporationID);
  const [amount, setAmount] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    getCorpLPBalances()
      .then((d) => {
        setData(d);
        if (d.holders.length > 0) setHolder(d.holders[0].corporation_id);
      })
      .catch((e: unknown) => onError(e instanceof Error ? e.message : String(e)));
  }, [onError]);

  useEffect(() => setStore(storeCorporationID), [storeCorporationID]);

  // Typing a pair that already has a balance edits it in place.
  const existing = useMemo(
    () => data?.entries.find((e) => e.holder_corporation_id === holder && e.corporation_id === store),
    [data, holder, store],
  );
  useEffect(() => setAmount(existing ? String(existing.loyalty_points) : ""), [existing]);

  const save = async (h: number, c: number, lp: number) => {
    setSaving(true);
    try {
      const entries = await setCorpLPBalance(h, c, lp);
      setData((d) => (d ? { ...d, entries } : d));
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  if (!data) return <div className="text-[11px] text-fg-tertiary">{t("lpCorpLPLoading")}</div>;

  const storeOptions = data.lp_corporations.some((c) => c.corporation_id === store)
    ? data.lp_corporations
    : [{ corporation_id: store, name: `Corporation ${store}`, militia: false }, ...data.lp_corporations];
  const lp = Number(amount);
  const valid = amount !== "" && Number.isFinite(lp) && lp >= 0 && holder > 0;

  return (
    <div className="space-y-2 text-xs">
      <div className="text-[11px] text-fg-tertiary">{t("lpCorpLPExplain")}</div>

      {data.entries.length === 0 ? (
        <div className="text-[11px] text-fg-tertiary">{t("lpCorpLPNone")}</div>
      ) : (
        <table className="w-full max-w-2xl">
          <thead className="text-fg-tertiary">
            <tr>
              <th className="px-2 py-1 text-left font-medium">{t("lpCorpLPHolder")}</th>
              <th className="px-2 py-1 text-left font-medium">{t("lpCorpLPStore")}</th>
              <th className="px-2 py-1 text-right font-medium">{t("lpCorpLPAmount")}</th>
              <th className="px-2 py-1 text-left font-medium">{t("lpCorpLPUpdated")}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {data.entries.map((e: CorpLPEntry) => (
              <tr key={`${e.holder_corporation_id}-${e.corporation_id}`} className="border-t border-eve-border/40">
                <td className="px-2 py-1">{e.holder_name}</td>
                <td className="px-2 py-1">{e.corporation_name}</td>
                <td className="px-2 py-1 text-right tabular-nums">{e.loyalty_points.toLocaleString()}</td>
                <td className="px-2 py-1 text-fg-tertiary tabular-nums">{e.updated_at.slice(0, 10)}</td>
                <td className="px-2 py-1 text-right">
                  <button
                    className={BTN}
                    disabled={saving}
                    onClick={() => void save(e.holder_corporation_id, e.corporation_id, 0)}
                  >
                    {t("lpCorpLPRemove")}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      {data.holders.length === 0 ? (
        <div className="text-[11px] text-fg-tertiary">{t("lpCorpLPNoHolders")}</div>
      ) : (
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={(ev) => {
            ev.preventDefault();
            if (valid) void save(holder, store, Math.floor(lp));
          }}
        >
          <label className="flex items-center gap-1.5">
            <span className="text-fg-tertiary">{t("lpCorpLPHolder")}</span>
            <select className={INPUT} value={holder} onChange={(e) => setHolder(Number(e.target.value))}>
              {data.holders.map((h) => (
                <option key={h.corporation_id} value={h.corporation_id}>
                  {h.name}
                </option>
              ))}
            </select>
          </label>
          <label className="flex items-center gap-1.5">
            <span className="text-fg-tertiary">{t("lpCorpLPStore")}</span>
            <select className={`${INPUT} max-w-[16rem]`} value={store} onChange={(e) => setStore(Number(e.target.value))}>
              {storeOptions.map((c) => (
                <option key={c.corporation_id} value={c.corporation_id}>
                  {c.name}
                </option>
              ))}
            </select>
          </label>
          <input
            type="number"
            min={0}
            step={1}
            className={`${INPUT} w-32 text-right`}
            value={amount}
            placeholder={t("lpCorpLPAmount")}
            onChange={(e) => setAmount(e.target.value)}
          />
          <button type="submit" className={BTN} disabled={!valid || saving}>
            {t("lpCorpLPSave")}
          </button>
        </form>
      )}
    </div>
  );
}
