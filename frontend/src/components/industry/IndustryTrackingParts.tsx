import { useMemo, useState } from "react";
import { useI18n } from "@/lib/i18n";
import type { IndustryTaskRecord, IndustryTrackedJob, IndustryTrackedTask } from "@/lib/types";
import type { IndustryTrackingState } from "@/lib/useIndustryTracking";

// EVE activity ids, matching taskActivityID in internal/api/industry_tracking_match.go.
export function taskActivityID(activity: string): number {
  switch ((activity || "").toLowerCase().trim()) {
    case "":
    case "manufacturing":
    case "manufacture":
      return 1;
    case "research_time":
    case "researching_time_efficiency":
      return 3;
    case "research_material":
    case "researching_material_efficiency":
      return 4;
    case "copy":
    case "copying":
      return 5;
    case "invention":
      return 8;
    case "reaction":
    case "reactions":
      return 9;
  }
  return 0;
}

const jobActivityID = (id: number) => (id === 11 ? 9 : id);

const ACTIVITY_LABEL: Record<number, string> = {
  1: "Build",
  3: "Research TE",
  4: "Research ME",
  5: "Copy",
  8: "Invent",
  9: "React",
};

function jobMatchesTask(job: IndustryTrackedJob, task: IndustryTaskRecord): boolean {
  return jobActivityID(job.activity_id) === taskActivityID(task.activity) && job.product_type_id === task.product_type_id;
}

function shortDate(iso: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}

/** "in 6h 20m" / "in 3d 4h" / "now" until an ISO time. */
export function untilLabel(iso: string, now = Date.now()): string {
  const ms = new Date(iso).getTime() - now;
  if (!Number.isFinite(ms) || ms <= 0) return "now";
  const mins = Math.round(ms / 60000);
  const d = Math.floor(mins / 1440);
  const h = Math.floor((mins % 1440) / 60);
  const m = mins % 60;
  if (d > 0) return `in ${d}d ${h}h`;
  if (h > 0) return `in ${h}h ${m}m`;
  return `in ${m}m`;
}

function agoLabel(iso: string, now = Date.now()): string {
  const ms = now - new Date(iso).getTime();
  if (!Number.isFinite(ms)) return "";
  const mins = Math.max(0, Math.round(ms / 60000));
  if (mins < 1) return "just now";
  if (mins < 60) return `${mins} min ago`;
  const h = Math.round(mins / 60);
  return h < 48 ? `${h} h ago` : `${Math.round(h / 24)} d ago`;
}

function jobStatusLabel(job: IndustryTrackedJob): { label: string; cls: string } {
  switch (job.status) {
    case "active":
      return { label: `running · done ${untilLabel(job.end_date)}`, cls: "text-eve-accent" };
    case "paused":
      return { label: "paused", cls: "text-warn" };
    case "ready":
      return { label: "ready to deliver", cls: "text-profit" };
    case "delivered":
      return { label: "delivered", cls: "text-fg-secondary" };
    case "cancelled":
    case "reverted":
      return { label: job.status, cls: "text-fg-tertiary line-through" };
  }
  return { label: job.status || "—", cls: "text-fg-tertiary" };
}

function jobLabel(job: IndustryTrackedJob): string {
  const act = ACTIVITY_LABEL[jobActivityID(job.activity_id)] ?? `Activity ${job.activity_id}`;
  const who = job.character_name ? ` · ${job.character_name}` : "";
  return `${act} ${job.product_name || `type ${job.product_type_id}`} × ${job.runs} · ${job.status} · started ${shortDate(job.start_date)}${who}`;
}

/** One line under a step's status pill: what EVE says about it. */
export function StepTrackingLine({ task, tracked }: { task: IndustryTaskRecord; tracked?: IndustryTrackedTask }) {
  const { t } = useI18n();
  if (!tracked) return null;
  const manual = tracked.tracking === "manual";
  const target = task.target_runs || 0;
  const hasJobs = tracked.jobs.length > 0;
  if (!hasJobs && !manual) return null;
  return (
    <div className="mt-0.5 text-[11px] leading-snug flex flex-wrap items-center gap-x-1.5">
      {hasJobs && (
        <span className="text-eve-accent">
          {t("industryTrackInEve", { runs: tracked.linked_runs.toLocaleString(), target: target.toLocaleString() })}
          {tracked.running > 0 && tracked.next_end
            ? ` · ${t("industryTrackRunning", { n: tracked.running, when: untilLabel(tracked.next_end) })}`
            : tracked.linked_runs >= target && tracked.done_runs >= target
              ? ` · ${t("industryTrackAllFinished")}`
              : ""}
        </span>
      )}
      {manual && (
        <span className="px-1 rounded bg-surface-2 text-fg-tertiary" title={t("industryTrackManualTitle")}>
          {t("industryTrackManual")}
        </span>
      )}
    </div>
  );
}

/** The "EVE jobs" block inside a step's expanded row. */
export function StepTrackingSection({
  task,
  tracked,
  tracking,
}: {
  task: IndustryTaskRecord;
  tracked?: IndustryTrackedTask;
  tracking: IndustryTrackingState;
}) {
  const { t } = useI18n();
  const manual = tracked?.tracking === "manual";
  const jobs = tracked?.jobs ?? [];
  const unmatched = tracking.tracking?.unmatched ?? [];
  // Offer the jobs most likely to be this step's first.
  const [same, other] = useMemo(() => {
    const s: IndustryTrackedJob[] = [];
    const o: IndustryTrackedJob[] = [];
    for (const j of unmatched) (jobMatchesTask(j, task) ? s : o).push(j);
    return [s, o];
  }, [unmatched, task]);
  const disabled = tracking.busy || tracking.syncing;

  return (
    <section>
      <div className="text-[11px] text-fg-tertiary mb-1 flex flex-wrap items-center gap-x-2">
        <span>{t("industryTrackSectionTitle", { n: jobs.length })}</span>
        <span>·</span>
        {manual ? (
          <>
            <span className="text-warn">{t("industryTrackManualLong")}</span>
            <button
              type="button"
              disabled={disabled}
              onClick={() => void tracking.setMode(task.id, "auto")}
              className="text-eve-accent hover:underline disabled:opacity-50"
            >
              {t("industryTrackResume")}
            </button>
          </>
        ) : (
          <span>{t("industryTrackAutoLong")}</span>
        )}
      </div>

      {jobs.length === 0 ? (
        <div className="text-[11px] text-fg-tertiary">{t("industryTrackNoJobs")}</div>
      ) : (
        <table className="w-full text-[11px] table-fixed">
          <thead className="text-fg-tertiary text-[10px]">
            <tr>
              <th className="px-1.5 py-0.5 text-left w-36">{t("industryTrackColWho")}</th>
              <th className="px-1.5 py-0.5 text-left w-14">{t("industryLedgerRuns")}</th>
              <th className="px-1.5 py-0.5 text-left w-44">{t("industryStepColStatus")}</th>
              <th className="px-1.5 py-0.5 text-left w-32">{t("industryTrackColStarted")}</th>
              <th className="px-1.5 py-0.5 text-left w-24">{t("industryTrackColLinked")}</th>
              <th className="px-1.5 py-0.5" />
            </tr>
          </thead>
          <tbody>
            {jobs.map((j) => {
              const st = jobStatusLabel(j);
              return (
                <tr key={j.job_id} className="border-t border-eve-border/40">
                  <td className="px-1.5 py-0.5 truncate" title={`Job ${j.job_id}`}>
                    {j.character_name || `#${j.character_id}`}
                    {j.corporation_id > 0 && <span className="text-fg-tertiary"> · corp</span>}
                  </td>
                  <td className="px-1.5 py-0.5 tabular-nums text-eve-accent">{j.runs}</td>
                  <td className={`px-1.5 py-0.5 ${st.cls}`}>{st.label}</td>
                  <td className="px-1.5 py-0.5 text-fg-tertiary whitespace-nowrap">{shortDate(j.start_date)}</td>
                  <td className="px-1.5 py-0.5 text-fg-tertiary" title={j.source === "manual" ? t("industryTrackByYouTitle") : t("industryTrackAutoTitle")}>
                    {j.source === "manual" ? t("industryTrackByYou") : t("industryTrackAuto")}
                  </td>
                  <td className="px-1.5 py-0.5 text-right whitespace-nowrap">
                    <button
                      type="button"
                      disabled={disabled}
                      onClick={() => void tracking.link(j.job_id, 0)}
                      className="text-fg-tertiary hover:text-loss disabled:opacity-50"
                      title={t("industryTrackNotThisTitle")}
                    >
                      {t("industryTrackNotThis")}
                    </button>
                    {j.source === "manual" && (
                      <button
                        type="button"
                        disabled={disabled}
                        onClick={() => void tracking.reset(j.job_id)}
                        className="ml-2 text-fg-tertiary hover:text-fg disabled:opacity-50"
                        title={t("industryTrackUndoTitle")}
                      >
                        {t("industryTrackUndo")}
                      </button>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}

      {unmatched.length > 0 && (
        <label className="mt-1.5 flex items-center gap-2 text-[11px] text-fg-tertiary">
          {t("industryTrackLinkJob")}
          <select
            value=""
            disabled={disabled}
            onChange={(e) => {
              const id = Number(e.target.value);
              if (id > 0) void tracking.link(id, task.id);
            }}
            className="max-w-[32rem] bg-surface-2 border border-eve-border rounded px-1.5 py-0.5 text-fg"
          >
            <option value="">{t("industryTrackChooseJob")}</option>
            {same.length > 0 && (
              <optgroup label={t("industryTrackSameItem")}>
                {same.map((j) => (
                  <option key={j.job_id} value={j.job_id}>
                    {jobLabel(j)}
                  </option>
                ))}
              </optgroup>
            )}
            {other.length > 0 && (
              <optgroup label={t("industryTrackOtherJobs")}>
                {other.map((j) => (
                  <option key={j.job_id} value={j.job_id}>
                    {jobLabel(j)}
                  </option>
                ))}
              </optgroup>
            )}
          </select>
        </label>
      )}
    </section>
  );
}

/** Batch-level strip: sync state, and EVE jobs this batch didn't count. */
export function IndustryTrackingPanel({
  tracking,
  tasks,
  projectNames,
}: {
  tracking: IndustryTrackingState;
  tasks: IndustryTaskRecord[];
  projectNames: Map<number, string>;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const data = tracking.tracking;
  const unmatched = data?.unmatched ?? [];
  const openTasks = useMemo(
    () => tasks.filter((tk) => tk.status !== "cancelled" && taskActivityID(tk.activity) > 0),
    [tasks],
  );
  const disabled = tracking.busy || tracking.syncing;
  const stepName = (tk: IndustryTaskRecord) =>
    `${ACTIVITY_LABEL[taskActivityID(tk.activity)] ?? ""} ${(tk.name || "").replace(/^\S+\s+/, "")}`.trim();

  return (
    <div className="rounded-[10px] bg-surface-1 text-[11px]">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
        <span className="text-fg-secondary">{t("industryTrackPanelTitle")}</span>
        <span className="text-fg-tertiary">
          {tracking.syncing
            ? t("industryTrackSyncing")
            : data?.synced_at
              ? t("industryTrackSyncedAgo", { when: agoLabel(data.synced_at) })
              : t("industryTrackNeverSynced")}
        </span>
        {data?.errors && (
          <span className="text-warn truncate max-w-[28rem]" title={data.errors}>
            {t("industryTrackSyncProblem")}
          </span>
        )}
        <button
          type="button"
          disabled={disabled}
          onClick={() => void tracking.syncNow(true)}
          className="px-2 py-0.5 rounded-md bg-eve-accent/15 text-eve-accent hover:bg-eve-accent/10 disabled:opacity-50"
        >
          {t("industryTrackSyncNow")}
        </button>
        <div className="flex-1" />
        {unmatched.length > 0 && (
          <button
            type="button"
            onClick={() => setOpen((v) => !v)}
            className="text-fg-tertiary hover:text-fg"
            aria-expanded={open}
          >
            {t("industryTrackUncounted", { n: unmatched.length })} {open ? "▾" : "▸"}
          </button>
        )}
      </div>
      {open && unmatched.length > 0 && (
        <div className="border-t border-eve-border/40 px-3 py-2">
          <div className="text-fg-tertiary mb-1.5">{t("industryTrackUncountedHelp")}</div>
          <table className="w-full table-fixed">
            <thead className="text-fg-tertiary text-[10px]">
              <tr>
                <th className="px-1.5 py-0.5 text-left">{t("industryTrackColJob")}</th>
                <th className="px-1.5 py-0.5 text-left w-40">{t("industryStepColStatus")}</th>
                <th className="px-1.5 py-0.5 text-left w-32">{t("industryTrackColStarted")}</th>
                <th className="px-1.5 py-0.5 text-left w-44">{t("industryTrackColWhere")}</th>
                <th className="px-1.5 py-0.5 text-right w-72" />
              </tr>
            </thead>
            <tbody>
              {unmatched.map((j) => {
                const st = jobStatusLabel(j);
                const elsewhere = (j.task_id ?? 0) > 0;
                const where = j.ignored
                  ? t("industryTrackWhereIgnored")
                  : elsewhere
                    ? t("industryTrackWhereOther", { batch: projectNames.get(j.project_id ?? 0) ?? `#${j.project_id}` })
                    : t("industryTrackWhereNone");
                const matching = openTasks.filter((tk) => jobMatchesTask(j, tk));
                const rest = openTasks.filter((tk) => !jobMatchesTask(j, tk));
                return (
                  <tr key={j.job_id} className="border-t border-eve-border/40 align-top">
                    <td className="px-1.5 py-1 truncate" title={`Job ${j.job_id}`}>
                      <span className="text-fg">
                        {ACTIVITY_LABEL[jobActivityID(j.activity_id)] ?? ""} {j.product_name || `type ${j.product_type_id}`}
                      </span>
                      <span className="text-eve-accent tabular-nums"> × {j.runs}</span>
                      {j.character_name && <span className="text-fg-tertiary"> · {j.character_name}</span>}
                    </td>
                    <td className={`px-1.5 py-1 ${st.cls}`}>{st.label}</td>
                    <td className="px-1.5 py-1 text-fg-tertiary whitespace-nowrap">{shortDate(j.start_date)}</td>
                    <td className="px-1.5 py-1 text-fg-tertiary">{where}</td>
                    <td className="px-1.5 py-1 text-right whitespace-nowrap">
                      <select
                        value=""
                        disabled={disabled}
                        onChange={(e) => {
                          const id = Number(e.target.value);
                          if (id > 0) void tracking.link(j.job_id, id);
                        }}
                        className="max-w-[12rem] bg-surface-2 border border-eve-border rounded px-1 py-0.5 text-fg"
                      >
                        <option value="">{t("industryTrackCountToward")}</option>
                        {matching.length > 0 && (
                          <optgroup label={t("industryTrackSameItem")}>
                            {matching.map((tk) => (
                              <option key={tk.id} value={tk.id}>{stepName(tk)}</option>
                            ))}
                          </optgroup>
                        )}
                        {rest.length > 0 && (
                          <optgroup label={t("industryTrackOtherSteps")}>
                            {rest.map((tk) => (
                              <option key={tk.id} value={tk.id}>{stepName(tk)}</option>
                            ))}
                          </optgroup>
                        )}
                      </select>
                      {j.ignored || j.source === "manual" ? (
                        <button
                          type="button"
                          disabled={disabled}
                          onClick={() => void tracking.reset(j.job_id)}
                          className="ml-2 text-fg-tertiary hover:text-fg disabled:opacity-50"
                          title={t("industryTrackUndoTitle")}
                        >
                          {t("industryTrackUndo")}
                        </button>
                      ) : (
                        !elsewhere && (
                          <button
                            type="button"
                            disabled={disabled}
                            onClick={() => void tracking.link(j.job_id, 0)}
                            className="ml-2 text-fg-tertiary hover:text-loss disabled:opacity-50"
                            title={t("industryTrackIgnoreTitle")}
                          >
                            {t("industryTrackIgnore")}
                          </button>
                        )
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
