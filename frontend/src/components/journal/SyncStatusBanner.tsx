import type { JournalStaleSync } from "@/lib/api";
import { useI18n, type TranslationKey } from "@/lib/i18n";

/**
 * Says which wallets are behind and what would fix them.
 *
 * Unsynced wallets and unread build jobs are separate lines because they are
 * separate problems: the first loses trade history for good after 30 days, the
 * second only leaves some build costs out. Counting both as "never synced" is
 * how one missing corporation role used to read as seven unsynced wallets.
 */
export function SyncStatusBanner({
  stale,
  characterNames,
}: {
  stale: JournalStaleSync[];
  characterNames: Record<string, string>;
}) {
  const { t } = useI18n();
  const wallets = stale.filter((s) => s.kind !== "industry");
  const jobs = stale.filter((s) => s.kind === "industry");
  const aged = wallets.filter((s) => s.days_ago > 0);

  const nameOf = (key: string) => {
    const [kind, id, div] = key.split(":");
    if (kind === "char") return characterNames[id] ?? `#${id}`;
    if (id === "*") return t("journalSyncAnyCorp");
    return div
      ? t("journalScopeCorpDivLabel", { corp: id, div })
      : t("journalSyncCorp", { corp: id });
  };
  const reasonOf = (s: JournalStaleSync): string | null => {
    if (!s.reason) return null;
    const key: TranslationKey =
      s.reason === "login"
        ? "journalSyncReasonLogin"
        : s.reason === "role"
          ? s.kind === "industry"
            ? "journalSyncReasonJobsRole"
            : "journalSyncReasonWalletRole"
          : "journalSyncReasonOther";
    return t(key);
  };
  const reasons = (rows: JournalStaleSync[]) =>
    rows.map((s) => {
      const why = reasonOf(s);
      return why ? (
        <div key={s.wallet_key} title={s.error} className="mt-1 text-fg-secondary">
          {nameOf(s.wallet_key)}: {why}
        </div>
      ) : null;
    });

  return (
    <>
      {wallets.length > 0 && (
        <div className="rounded-[10px] bg-loss/10 px-3 py-2 text-xs text-loss">
          {/* Aged wallets win when both are present: losing history is the
              more urgent of the two. */}
          {aged.length > 0
            ? t("journalStaleSyncWarning", {
                count: aged.length,
                days: Math.max(...aged.map((s) => s.days_ago)),
              })
            : t("journalNeverSyncedWarning", { count: wallets.length })}
          {reasons(wallets)}
        </div>
      )}
      {jobs.length > 0 && (
        <div className="rounded-[10px] bg-surface-1 px-3 py-2 text-xs text-fg-secondary">
          {t("journalJobsNotSynced", { names: jobs.map((s) => nameOf(s.wallet_key)).join(", ") })}
          {reasons(jobs)}
        </div>
      )}
    </>
  );
}
