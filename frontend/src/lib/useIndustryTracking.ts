import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  getIndustryProjectTracking,
  linkIndustryTrackingJob,
  resetIndustryTrackingJob,
  setIndustryTaskTracking,
  syncIndustryTracking,
} from "@/lib/api";
import { isLocalInstall } from "@/lib/localInstall";
import type { IndustryProjectTracking, IndustryTrackedTask, IndustryTrackingMode } from "@/lib/types";

/** How often an open batch page pulls jobs from EVE on its own. ESI caches
 *  character jobs for 5 minutes, so faster would only re-read the same data. */
const AUTO_SYNC_MS = 5 * 60 * 1000;

export interface IndustryTrackingState {
  tracking: IndustryProjectTracking | null;
  byTask: Map<number, IndustryTrackedTask>;
  syncing: boolean;
  busy: boolean;
  /** Pull jobs from EVE now (force skips the server's 2-minute throttle). */
  syncNow: (force?: boolean) => Promise<void>;
  /** Pin a job to a step; 0 = belongs to no step. */
  link: (jobID: number, taskID: number) => Promise<void>;
  /** Forget the user's correction for a job. */
  reset: (jobID: number) => Promise<void>;
  setMode: (taskID: number, mode: IndustryTrackingMode) => Promise<void>;
}

/**
 * Tracking for one batch: reads which EVE jobs count toward which step, keeps
 * it fresh while the page is open (local installs only — a sync is metered
 * on hosted ones), and runs the user's manual corrections.
 *
 * `onStepsChanged` is called after anything that may have changed a step's
 * status, so the caller can reload the batch snapshot. `refreshKey` should
 * change whenever the snapshot reloads, so a hand-set status (which flips
 * the step to manual on the server) shows up here too.
 */
export function useIndustryTracking(
  projectID: number,
  enabled: boolean,
  refreshKey: unknown,
  onStepsChanged: () => void,
  onError: (msg: string) => void,
): IndustryTrackingState {
  const [tracking, setTracking] = useState<IndustryProjectTracking | null>(null);
  const [syncing, setSyncing] = useState(false);
  const [busy, setBusy] = useState(false);
  const seqRef = useRef(0);
  const changedRef = useRef(onStepsChanged);
  changedRef.current = onStepsChanged;
  const errorRef = useRef(onError);
  errorRef.current = onError;

  const load = useCallback(async () => {
    if (!enabled || projectID <= 0) return;
    const seq = ++seqRef.current;
    try {
      const next = await getIndustryProjectTracking(projectID);
      if (seq === seqRef.current) setTracking(next);
    } catch (err) {
      // Reading is background work; a failure just leaves the last state.
      console.error("Industry tracking load:", err);
    }
  }, [enabled, projectID]);

  const syncNow = useCallback(
    async (force = false) => {
      if (!enabled || projectID <= 0) return;
      setSyncing(true);
      try {
        await syncIndustryTracking(force);
        await load();
        changedRef.current();
      } catch (err) {
        if (force) errorRef.current(err instanceof Error ? err.message : String(err));
        else console.error("Industry tracking sync:", err);
      } finally {
        setSyncing(false);
      }
    },
    [enabled, projectID, load],
  );

  // New batch: drop the old batch's data, then sync.
  useEffect(() => {
    setTracking(null);
    if (!enabled || projectID <= 0) return;
    // The first read comes from the refreshKey effect below (load changes
    // with projectID); this one only starts the syncing.
    let cancelled = false;
    let timer: ReturnType<typeof setInterval> | undefined;
    void isLocalInstall().then((local) => {
      if (!local || cancelled) return;
      void syncNow(false);
      timer = setInterval(() => {
        if (document.visibilityState === "visible") void syncNow(false);
      }, AUTO_SYNC_MS);
    });
    return () => {
      cancelled = true;
      if (timer) clearInterval(timer);
    };
    // syncNow/load change with projectID, which is already a dep.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [enabled, projectID]);

  // The snapshot reloaded (hand edit, plan change): re-read tracking.
  useEffect(() => {
    void load();
  }, [refreshKey, load]);

  const run = useCallback(
    async (action: () => Promise<void>) => {
      setBusy(true);
      try {
        await action();
        await load();
        changedRef.current();
      } catch (err) {
        errorRef.current(err instanceof Error ? err.message : String(err));
      } finally {
        setBusy(false);
      }
    },
    [load],
  );

  const link = useCallback((jobID: number, taskID: number) => run(() => linkIndustryTrackingJob(jobID, taskID)), [run]);
  const reset = useCallback((jobID: number) => run(() => resetIndustryTrackingJob(jobID)), [run]);
  const setMode = useCallback(
    (taskID: number, mode: IndustryTrackingMode) => run(() => setIndustryTaskTracking([taskID], mode)),
    [run],
  );

  const byTask = useMemo(() => {
    const m = new Map<number, IndustryTrackedTask>();
    for (const t of tracking?.tasks ?? []) m.set(t.task_id, t);
    return m;
  }, [tracking]);

  return { tracking, byTask, syncing, busy, syncNow, link, reset, setMode };
}
