import { useMemo } from "react";
import { ItemRef } from "@/components/ui/ItemRef";
import { type TranslationKey } from "../../lib/i18n";
import type { CharacterIndustryJob } from "../../lib/types";
import { StatCard } from "./shared";

interface IndustryJobsTabProps {
  jobs: CharacterIndustryJob[];
  formatIsk: (v: number) => string;
  formatDate: (d: string) => string;
  t: (key: TranslationKey, params?: Record<string, string | number>) => string;
}

export function IndustryJobsTab({ jobs, formatIsk, formatDate, t }: IndustryJobsTabProps) {
  const summary = useMemo(() => summarizeJobs(jobs), [jobs]);

  if (jobs.length === 0) {
    return (
      <div className="rounded-[10px] bg-surface-1 p-6 text-center">
        <div className="text-sm text-fg">{t("industryJobsNoLive")}</div>
        <div className="mt-1 text-xs text-fg-tertiary">{t("industryJobsNoLiveHint")}</div>
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 lg:grid-cols-5 gap-3">
        <StatCard label={t("industryJobsActive")} value={String(jobs.length)} />
        <StatCard label={t("industryJobsManufacturing")} value={String(summary.manufacturing)} />
        <StatCard label={t("industryJobsResearch")} value={String(summary.research)} />
        <StatCard label={t("industryJobsCost")} value={`${formatIsk(summary.cost)} ISK`} />
        <StatCard label={t("industryJobsNextDone")} value={summary.nextEnd ? formatDate(summary.nextEnd) : "-"} />
      </div>

      <section className="rounded-[10px] bg-surface-1 overflow-hidden">
        <table className="w-full text-xs">
          <thead>
            <tr className="text-fg-tertiary">
              <th className="px-3 py-2 text-left">{t("industryJobsActivity")}</th>
              <th className="px-3 py-2 text-left">{t("colItemName")}</th>
              <th className="px-3 py-2 text-left">{t("industryJobsFacility")}</th>
              <th className="px-3 py-2 text-right">{t("charQty")}</th>
              <th className="px-3 py-2 text-right">{t("industryJobsCost")}</th>
              <th className="px-3 py-2 text-left">{t("industryJobsProgress")}</th>
              <th className="px-3 py-2 text-left">{t("industryJobsEnd")}</th>
            </tr>
          </thead>
          <tbody>
            {jobs.map((job) => {
              const progress = jobProgress(job);
              const itemName = job.product_type_name || job.blueprint_type_name || `Type #${job.product_type_id || job.blueprint_type_id}`;
              return (
                <tr key={job.job_id} className="group border-t border-eve-border/40 hover:bg-surface-2/70">
                  <td className="px-3 py-2">
                    <span className={`inline-flex px-1.5 py-0.5 rounded text-[11px] font-medium ${activityChip(job.activity_id)}`}>
                      {activityLabel(job.activity_id)}
                    </span>
                  </td>
                  <td className="max-w-[260px] px-3 py-2 text-fg">
                    <ItemRef
                      typeId={job.product_type_id || job.blueprint_type_id}
                      name={itemName}
                      iconSize={18}
                      market
                      copyName
                      reveal="hover"
                      marketLabel={t("openMarketHint")}
                    />
                  </td>
                  <td className="px-3 py-2 text-fg-secondary max-w-[220px] truncate" title={job.facility_name}>{job.facility_name || `#${job.facility_id}`}</td>
                  <td className="px-3 py-2 text-right tabular-nums text-fg">{job.runs.toLocaleString()}</td>
                  <td className="px-3 py-2 text-right tabular-nums text-fg">{formatIsk(job.cost)}</td>
                  <td className="px-3 py-2 min-w-[140px]">
                    <div className="h-1.5 bg-surface-2 rounded-full overflow-hidden">
                      <div className="h-full rounded-full bg-eve-accent" style={{ width: `${progress}%` }} />
                    </div>
                    <div className="mt-1 text-[11px] tabular-nums text-fg-tertiary">{progress.toFixed(0)}% / {job.status}</div>
                  </td>
                  <td className="px-3 py-2 text-fg-tertiary text-[11px] tabular-nums">{formatDate(job.end_date)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </section>
    </div>
  );
}

function summarizeJobs(jobs: CharacterIndustryJob[]) {
  let cost = 0;
  let manufacturing = 0;
  let research = 0;
  let nextEnd = "";
  for (const job of jobs) {
    cost += job.cost || 0;
    if (job.activity_id === 1 || job.activity_id === 11) manufacturing += 1;
    else research += 1;
    if (!nextEnd || job.end_date < nextEnd) nextEnd = job.end_date;
  }
  return { cost, manufacturing, research, nextEnd };
}

function jobProgress(job: CharacterIndustryJob): number {
  const start = new Date(job.start_date).getTime();
  const end = new Date(job.end_date).getTime();
  const now = Date.now();
  if (!Number.isFinite(start) || !Number.isFinite(end) || end <= start) return 0;
  return Math.max(0, Math.min(100, ((now - start) / (end - start)) * 100));
}

// Manufacturing and reactions build things, so they wear the manufacturing
// violet the Ledger uses; research jobs stay neutral.
function activityChip(activityID: number): string {
  if (activityID === 1 || activityID === 9 || activityID === 11) return "bg-violet-500/15 text-violet-300";
  return "bg-surface-2 text-fg-secondary";
}

function activityLabel(activityID: number): string {
  switch (activityID) {
    case 1:
      return "Manufacturing";
    case 3:
      return "TE";
    case 4:
      return "ME";
    case 5:
      return "Copy";
    case 8:
      return "Invention";
    case 9:
      return "Reaction";
    case 11:
      return "Reaction";
    default:
      return `#${activityID}`;
  }
}
