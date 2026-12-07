import { useEffect, useState } from "react";
import { getTradingEdgeSummary } from "../../lib/api";
import type { TradingEdgeRow, TradingEdgeSummary } from "../../lib/types";
import { StatCard } from "./shared";
import { useI18n } from "../../lib/i18n";
import { LoadingBlock } from "@/components/ui/LoadingBlock";

interface TradingEdgeTabProps {
  enabled: boolean;
  onToggleEnabled: (enabled: boolean) => void;
  formatIsk: (v: number) => string;
}

const labelTone: Record<string, string> = {
  good_edge: "text-profit",
  needs_bigger_margin: "text-warn",
  do_not_trade: "text-loss",
  watch: "text-eve-accent",
  insufficient_data: "text-fg-tertiary",
};

const labelText: Record<string, string> = {
  good_edge: "Good edge",
  needs_bigger_margin: "Needs margin",
  do_not_trade: "Do not trade",
  watch: "Watch",
  insufficient_data: "No data",
};

export function TradingEdgeTab({ enabled, onToggleEnabled, formatIsk }: TradingEdgeTabProps) {
  const { t } = useI18n();
  const [data, setData] = useState<TradingEdgeSummary | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!enabled) return;
    let cancelled = false;
    setLoading(true);
    setError("");
    getTradingEdgeSummary()
      .then((next) => {
        if (!cancelled) setData(next);
      })
      .catch((e) => {
        if (!cancelled) setError(e instanceof Error ? e.message : "failed to load Trading Edge");
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [enabled]);

  if (!enabled) {
    return (
      <div className="h-full flex items-center justify-center">
        <div className="max-w-xl rounded-[10px] bg-surface-1 p-5 text-center space-y-3">
          <div className="text-xs text-eve-accent">Trading Edge Engine is disabled</div>
          <p className="text-sm text-fg-tertiary leading-relaxed">
            This tool learns from reconciled journal trades and compares expected PnL with real PnL. Enable it if you want personal item/category recommendations.
          </p>
          <button
            type="button"
            onClick={() => onToggleEnabled(true)}
            className="h-7 rounded-md bg-eve-accent px-3 text-xs font-semibold text-eve-on-accent hover:opacity-90"
          >
            Enable Trading Edge
          </button>
        </div>
      </div>
    );
  }

  if (loading && !data) {
    return (
      <LoadingBlock label={t("tradingEdgeLoading")} fill />
    );
  }

  if (error && !data) {
    return (
      <div className="flex flex-col items-center justify-center h-full text-xs gap-3">
        <div className="text-loss">{error}</div>
        <button
          type="button"
          onClick={() => onToggleEnabled(false)}
          className="h-7 rounded-md bg-surface-2 px-3 text-xs text-fg-secondary hover:text-fg"
        >
          Disable tool
        </button>
      </div>
    );
  }

  if (!data) {
    return null;
  }

  const reality = data.reality_ratio ? `${(data.reality_ratio * 100).toFixed(0)}%` : "-";
  const itemRows = data.items ?? [];
  const categoryRows = data.categories ?? [];
  const stationRows = data.stations ?? [];

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="text-sm font-semibold text-fg">Trading Edge Engine</div>
          <div className="mt-1 text-[11px] text-fg-tertiary max-w-3xl leading-relaxed">
            Learns from Mission Control journal trades and ESI reconciliation: expected vs actual PnL, loss buckets, per-item/category/station edge and personal scanner presets.
          </div>
        </div>
        <label className="inline-flex items-center gap-2 text-xs text-fg-tertiary">
          <input
            type="checkbox"
            checked={enabled}
            onChange={(e) => onToggleEnabled(e.target.checked)}
            className="accent-eve-accent"
          />
          Enabled
        </label>
      </div>

      {data.warnings && data.warnings.length > 0 && (
        <div className="rounded-[10px] bg-warn/10 px-3 py-2 text-[11px] text-warn">
          {data.warnings.join(" / ")}
        </div>
      )}

      <div className="grid grid-cols-2 xl:grid-cols-6 gap-3">
        <StatCard label="Journal sample" value={data.sample_size.toLocaleString()} subvalue={`${data.closed_trades} closed`} />
        <StatCard label="Expected" value={`${formatIsk(data.expected_isk)} ISK`} color="text-eve-accent" />
        <StatCard label="Realized" value={`${signed(formatIsk, data.realized_isk)} ISK`} color={data.realized_isk >= 0 ? "text-profit" : "text-loss"} />
        <StatCard label="Reality ratio" value={reality} subvalue="real / expected" color={data.reality_ratio >= 0.8 ? "text-profit" : data.reality_ratio > 0 ? "text-warn" : "text-fg-tertiary"} />
        <StatCard label="Win rate" value={`${data.win_rate.toFixed(0)}%`} color="text-eve-accent" />
        <StatCard label="Gap" value={`${signed(formatIsk, data.delta_isk)} ISK`} color={data.delta_isk >= 0 ? "text-profit" : "text-loss"} />
      </div>

      <div className="grid grid-cols-1 xl:grid-cols-3 gap-3">
        <EdgeTable title="Personal items" rows={itemRows} formatIsk={formatIsk} />
        <EdgeTable title="Categories / groups" rows={categoryRows} formatIsk={formatIsk} />
        <EdgeTable title="Stations / systems" rows={stationRows} formatIsk={formatIsk} />
      </div>

      <div className="grid grid-cols-1 xl:grid-cols-2 gap-3">
        <section className="rounded-[10px] bg-surface-1 p-3">
          <div className="text-xs font-medium text-fg-secondary mb-2">Where ISK leaks</div>
          <div className="space-y-2">
            {data.loss_buckets.length === 0 ? (
              <div className="text-xs text-fg-tertiary">No negative expected-vs-actual buckets yet.</div>
            ) : data.loss_buckets.map((bucket) => (
              <div key={bucket.key} className="space-y-1">
                <div className="flex justify-between gap-3 text-xs">
                  <span className="text-fg">{bucket.label}</span>
                  <span className="tabular-nums text-loss">{formatIsk(bucket.isk)} ISK</span>
                </div>
                <div className="h-1.5 rounded-full bg-surface-2 overflow-hidden">
                  <div className="h-full bg-loss/70" style={{ width: `${Math.max(2, Math.min(100, bucket.share_pct))}%` }} />
                </div>
                <div className="text-[11px] text-fg-tertiary">{bucket.trades} trades · {bucket.share_pct.toFixed(0)}%</div>
              </div>
            ))}
          </div>
        </section>

        <section className="rounded-[10px] bg-surface-1 p-3">
          <div className="text-xs font-medium text-fg-secondary mb-2">Generated personal presets</div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
            {data.presets.map((preset) => (
              <div key={preset.id} className="rounded-md bg-surface-2/60 p-3 space-y-2">
                <div className="text-sm text-fg font-semibold">{preset.name}</div>
                <div className="text-[11px] text-fg-tertiary leading-relaxed">{preset.description}</div>
                <div className="grid grid-cols-3 gap-2 text-[10px]">
                  <Mini label="Min ROI" value={`${preset.min_net_roi_pct.toFixed(1)}%`} />
                  <Mini label="Max qty" value={preset.max_quantity.toLocaleString()} />
                  <Mini label="Exposure" value={formatIsk(preset.max_exposure_isk)} />
                </div>
                {preset.preferred_scopes.length > 0 && (
                  <div className="text-[10px] text-profit">Use: {preset.preferred_scopes.slice(0, 3).join(", ")}</div>
                )}
                {preset.avoid_scopes.length > 0 && (
                  <div className="text-[10px] text-loss">Avoid: {preset.avoid_scopes.slice(0, 3).join(", ")}</div>
                )}
              </div>
            ))}
          </div>
        </section>
      </div>
    </div>
  );
}

function EdgeTable({ title, rows, formatIsk }: { title: string; rows: TradingEdgeRow[]; formatIsk: (v: number) => string }) {
  return (
    <section className="rounded-[10px] bg-surface-1">
      <div className="px-3 py-2 border-b border-eve-border text-xs font-medium text-fg-secondary">{title}</div>
      <div className="divide-y divide-eve-border/60">
        {rows.length === 0 ? (
          <div className="p-3 text-xs text-fg-tertiary">No history yet.</div>
        ) : rows.slice(0, 8).map((row) => (
          <div key={`${row.scope}-${row.key}`} className="p-3 space-y-1">
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="text-sm text-fg truncate">{row.label}</div>
                <div className="text-[11px] text-fg-tertiary">{row.closed_trades} closed · win {row.win_rate.toFixed(0)}% · reality {(row.reality_ratio * 100).toFixed(0)}%</div>
              </div>
              <div className={`text-[10px] whitespace-nowrap ${labelTone[row.label_code] ?? "text-fg-tertiary"}`}>
                {labelText[row.label_code] ?? row.label_code}
              </div>
            </div>
            <div className="grid grid-cols-3 gap-2 text-[10px]">
              <Mini label="Real" value={`${signed(formatIsk, row.realized_isk)}`} />
              <Mini label="Min ROI" value={`${row.min_net_roi_pct.toFixed(1)}%`} />
              <Mini label="Max qty" value={row.max_recommended_qty.toLocaleString()} />
            </div>
            <div className="text-[11px] text-fg-tertiary leading-relaxed">{row.advice}</div>
          </div>
        ))}
      </div>
    </section>
  );
}

function Mini({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-md bg-surface-2/60 px-2 py-1">
      <div className="text-fg-tertiary">{label}</div>
      <div className="tabular-nums text-fg truncate">{value}</div>
    </div>
  );
}

function signed(formatIsk: (v: number) => string, value: number): string {
  return `${value >= 0 ? "+" : ""}${formatIsk(value)}`;
}
