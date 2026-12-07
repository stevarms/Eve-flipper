export function StatCard({
  label,
  value,
  subvalue,
  color = "text-fg",
  large = false,
}: {
  label: string;
  value: string;
  subvalue?: string;
  color?: string;
  large?: boolean;
}) {
  return (
    <div className="bg-surface-1 rounded-[10px] p-3">
      <div className="text-xs text-fg-tertiary mb-1">{label}</div>
      <div className={`${large ? "text-xl" : "text-lg"} font-semibold tabular-nums ${color}`}>{value}</div>
      {subvalue && <div className="text-xs text-fg-tertiary">{subvalue}</div>}
    </div>
  );
}

export function FilterBtn({
  active,
  onClick,
  label,
  count,
  color = "text-fg",
}: {
  active: boolean;
  onClick: () => void;
  label: string;
  count: number;
  color?: string;
}) {
  return (
    <button
      onClick={onClick}
      className={`h-7 rounded-md px-2.5 text-xs transition-colors ${
        active ? "bg-surface-2 text-fg" : "text-fg-secondary hover:bg-surface-2/60 hover:text-fg"
      }`}
    >
      <span className={active ? "" : color}>{label}</span>
      <span className="ml-1 tabular-nums text-fg-tertiary">{count}</span>
    </button>
  );
}