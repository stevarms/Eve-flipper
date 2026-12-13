import { useState } from "react";
import { useAppStatus } from "@/lib/appStatus";
import { requestSDEUpdate } from "@/lib/api";
import { useI18n } from "@/lib/i18n";

function formatTimeAgo(timestamp: number): string {
  const seconds = Math.floor(Date.now() / 1000 - timestamp);
  if (seconds < 60) return `${seconds}s ago`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`;
  return `${Math.floor(seconds / 86400)}d ago`;
}

export function StatusBar() {
  const { t } = useI18n();
  const { status, backendReachable } = useAppStatus();

  // Build ESI label with more info when unavailable
  const getEsiLabel = () => {
    // Our own backend going quiet is a different fault from ESI going quiet,
    // and saying so beats blaming CCP for a dropped LAN connection.
    if (!backendReachable) return t("backendUnreachable");
    if (status === null) return t("esiApi");
    if (status.esi_ok) return t("esiApi");

    // ESI is down - show when it was last working
    if (status.esi_last_ok) {
      return `${t("esiUnavailable")} (${formatTimeAgo(status.esi_last_ok)})`;
    }
    return t("esiUnavailable");
  };

  const sdeOk =
    (status?.sde_loaded ?? false) ||
    ((status?.sde_systems ?? 0) > 0 && (status?.sde_types ?? 0) > 0);

  const [sdeRequested, setSdeRequested] = useState(false);
  const sdeUpdating = status?.sde_update_state === "checking" || status?.sde_update_state === "loading";
  const sdeDetail = (() => {
    if (!status) return undefined;
    const lines: string[] = [];
    if (status.sde_build) {
      const date = status.sde_release_date ? status.sde_release_date.slice(0, 10) : "?";
      lines.push(t("sdeBuildLine", { build: status.sde_build, date }));
    }
    if (status.sde_latest_build && status.sde_build && status.sde_latest_build > status.sde_build) {
      lines.push(t("sdeNewerAvailable", { build: status.sde_latest_build }));
    }
    if (status.sde_last_check) lines.push(t("sdeLastChecked", { ago: formatTimeAgo(status.sde_last_check) }));
    if (status.sde_update_error) lines.push(`${t("sdeUpdateError")}: ${status.sde_update_error}`);
    if (status.sde_update_state) lines.push(t("sdeClickToCheck"));
    return lines.length ? lines.join("\n") : undefined;
  })();
  const checkSde =
    status?.sde_update_state && !sdeUpdating
      ? () => {
          setSdeRequested(true);
          void requestSDEUpdate()
            .catch(() => undefined)
            .finally(() => setTimeout(() => setSdeRequested(false), 4000));
        }
      : undefined;
  const sdeLabel = !sdeOk
    ? t("sdeLoading")
    : sdeUpdating || sdeRequested
      ? `SDE: ${status?.sde_update_state === "loading" ? t("sdeUpdateLoading") : t("sdeUpdateChecking")}`
      : `SDE: ${status?.sde_systems ?? 0} ${t("sdeSystems")}, ${status?.sde_types ?? 0} ${t("sdeTypes")}`;

  const esiOk = backendReachable && (status?.esi_ok ?? false);
  const esiDetail = status?.esi_error ? `${t("esiLastError")}: ${status.esi_error}` : undefined;

  return (
    <div className="eve-header-status flex min-w-0 items-center gap-2 h-[34px] px-2 bg-surface-1 rounded-[10px]">
      <StatusDot
        ok={sdeOk}
        loading={(status === null && backendReachable) || sdeUpdating || sdeRequested}
        label={sdeLabel}
        detail={sdeDetail}
        onClick={checkSde}
      />
      <div className="w-px h-4 bg-eve-border" />
      <StatusDot
        ok={esiOk}
        loading={status === null && backendReachable}
        label={getEsiLabel()}
        warning={!esiOk && (status !== null || !backendReachable)}
        detail={esiDetail}
      />
    </div>
  );
}

function StatusDot({
  ok,
  loading,
  label,
  warning,
  detail,
  onClick,
}: {
  ok: boolean;
  loading: boolean;
  label: string;
  warning?: boolean;
  detail?: string;
  onClick?: () => void;
}) {
  const Tag = onClick ? "button" : "div";
  return (
    <Tag
      type={onClick ? "button" : undefined}
      onClick={onClick}
      className={`flex min-w-0 items-center gap-2 text-xs ${onClick ? "cursor-pointer hover:opacity-80" : ""}`}
      title={detail}
    >
      <div
        className={`w-2 h-2 rounded-full ${
          loading
            ? "bg-eve-accent animate-pulse"
            : ok
              ? "bg-profit"
              : warning
                ? "bg-loss animate-pulse"
                : "bg-loss"
        }`}
      />
      <span className={`${ok ? "text-fg" : warning ? "text-loss" : "text-fg-tertiary"} min-w-0 truncate`}>{label}</span>
    </Tag>
  );
}
