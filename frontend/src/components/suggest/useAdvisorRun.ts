import { useCallback, useEffect, useRef, useState } from "react";
import { getAdvisorRun, runAdvisorSweep, type AdvisorRunKind } from "@/lib/api";

/**
 * One suggestion sweep: loads the last stored result on mount, never starts a
 * run by itself, and streams progress when asked for a new one.
 */
export function useAdvisorRun<T extends { generated_at: string }>(kind: AdvisorRunKind, enabled = true) {
  const [result, setResult] = useState<T | null>(null);
  const [stale, setStale] = useState(false);
  const [loading, setLoading] = useState(enabled);
  const [running, setRunning] = useState(false);
  const [progress, setProgress] = useState("");
  const [error, setError] = useState<string | null>(null);
  const abortRef = useRef<AbortController | null>(null);

  useEffect(() => {
    if (!enabled) {
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    getAdvisorRun<T>(kind)
      .then((env) => {
        if (cancelled) return;
        setResult(env.result);
        setStale(env.stale);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [kind, enabled]);

  useEffect(() => () => abortRef.current?.abort(), []);

  const run = useCallback(
    async (params: object) => {
      abortRef.current?.abort();
      const controller = new AbortController();
      abortRef.current = controller;
      setRunning(true);
      setProgress("");
      setError(null);
      try {
        const next = await runAdvisorSweep<T>(kind, params, setProgress, controller.signal);
        if (controller.signal.aborted) return;
        setResult(next);
        setStale(false);
      } catch (err) {
        if (!controller.signal.aborted) setError(err instanceof Error ? err.message : String(err));
      } finally {
        if (abortRef.current === controller) {
          abortRef.current = null;
          setRunning(false);
          setProgress("");
        }
      }
    },
    [kind],
  );

  const cancel = useCallback(() => abortRef.current?.abort(), []);

  return { result, stale, loading, running, progress, error, run, cancel };
}
