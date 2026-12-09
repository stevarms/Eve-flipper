import { useState } from "react";
import { useI18n } from "@/lib/i18n";
import { CopyButton } from "@/components/ui/CopyButton";
import { OpenMarketButton } from "@/components/ui/OpenMarketButton";
import { formatISK } from "@/lib/format";
import type { MaterialNode } from "@/lib/types";

interface IndustryMaterialTreeProps {
  node: MaterialNode;
}

export function IndustryMaterialTree({ node }: IndustryMaterialTreeProps) {
  return (
    <div className="p-2">
      <IndustryTreeNode node={node} />
    </div>
  );
}

function IndustryTreeNode({ node, level = 0 }: { node: MaterialNode; level?: number }) {
  const { t } = useI18n();
  const [expanded, setExpanded] = useState(level < 2);
  const hasChildren = node.children && node.children.length > 0;
  const indent = level * 20;
  const isSplit = Boolean(node.should_split);
  const buyUnits = node.buy_units ?? 0;
  const buildUnits = node.build_units ?? 0;
  const splitTotal = (node.buy_portion_cost ?? 0) + (node.build_portion_cost ?? 0);
  const decisionDelta = node.buy_price - node.build_cost;
  const decisionHint = !node.is_base
    ? isSplit
      ? `Mixed strategy wins: buy ${buyUnits.toLocaleString()} at ${formatISK(node.buy_portion_cost ?? 0)} + build ${buildUnits.toLocaleString()} at ${formatISK(node.build_portion_cost ?? 0)} = ${formatISK(splitTotal)}. All-buy walked cost ${formatISK(node.buy_price)}, all-build ${formatISK(node.build_cost)}.`
      : node.should_build
        ? node.buy_price > 0
          ? `Build wins by ${formatISK(Math.max(0, decisionDelta))} (job: ${formatISK(node.job_cost || 0)})`
          : `Build selected (no market buy price, job: ${formatISK(node.job_cost || 0)})`
        : `Buy wins by ${formatISK(Math.max(0, -decisionDelta))}`
    : "";

  return (
    <div>
      <div
        className={`group flex items-center py-1 px-2 hover:bg-eve-accent/5 rounded-md ${
          node.should_build || isSplit ? "" : "opacity-70"
        }`}
        style={{ paddingLeft: Math.min(indent + 8, 120) }}
      >
        {hasChildren ? (
          <button
            onClick={() => setExpanded(!expanded)}
            className="w-4 h-4 flex items-center justify-center text-fg-tertiary hover:text-eve-accent mr-1"
          >
            {expanded ? "▼" : "▶"}
          </button>
        ) : (
          <span className="w-4 h-4 mr-1" />
        )}

        <span className="flex min-w-0 flex-1 items-center gap-1 text-sm text-fg">
          <span className="truncate">{node.type_name}</span>
          <span className="shrink-0 text-fg-tertiary">x{node.quantity.toLocaleString()}</span>
          <OpenMarketButton typeId={node.type_id} reveal="hover" label={t("openMarketHint")} />
          <CopyButton text={node.type_name} label={t("copyItem")} reveal="hover" />
        </span>

        <span className="text-xs text-fg-tertiary mx-2">
          Buy: {formatISK(node.buy_price)}
        </span>
        {!node.is_base && (
          <span className="text-xs text-fg-tertiary mx-2">
            Build: {formatISK(node.build_cost)}
          </span>
        )}

        {isSplit ? (
          <span
            className="text-[10px] px-2 py-0.5 rounded-md bg-warn/20 text-warn"
            title={decisionHint}
          >
            SPLIT · buy {buyUnits.toLocaleString()} + build {buildUnits.toLocaleString()}
          </span>
        ) : !node.is_base ? (
          <span
            className={`text-[10px] px-2 py-0.5 rounded-md ${
              node.should_build
                ? "bg-profit/20 text-profit"
                : "bg-blue-500/20 text-blue-400"
            }`}
            title={decisionHint}
          >
            {node.should_build ? "BUILD" : "BUY"}
          </span>
        ) : (
          <span className="text-[10px] px-2 py-0.5 rounded-md bg-eve-dim/20 text-fg-tertiary">
            BASE
          </span>
        )}
        {decisionHint && (
          <span className="text-[11px] text-fg-tertiary ml-2 hidden xl:inline">
            {decisionHint}
          </span>
        )}
      </div>

      {expanded && hasChildren && (
        <div>
          {node.children!.map((child, index) => (
            <IndustryTreeNode key={`${child.type_id}-${index}`} node={child} level={level + 1} />
          ))}
        </div>
      )}
    </div>
  );
}
