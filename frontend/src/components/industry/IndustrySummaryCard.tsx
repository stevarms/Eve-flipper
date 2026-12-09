interface IndustrySummaryCardProps {
  label: string;
  value: string;
  subtext?: string;
  color?: string;
  /** Multi-line breakdown shown on hover. Rendered via the native title
   *  attribute — newlines are honored. When present, the card grows a
   *  `cursor-help` cue so the tooltip is discoverable. */
  tooltip?: string;
}

export function IndustrySummaryCard({
  label,
  value,
  subtext,
  color = "text-eve-accent",
  tooltip,
}: IndustrySummaryCardProps) {
  return (
    <div
      className={`rounded-[10px] bg-surface-1 p-3 ${tooltip ? "cursor-help" : ""}`}
      title={tooltip}
    >
      <div className="text-[11px] text-fg-tertiary mb-1">{label}</div>
      <div className={`text-lg tabular-nums font-semibold ${color}`}>{value}</div>
      {subtext && <div className="text-xs text-fg-tertiary">{subtext}</div>}
    </div>
  );
}
