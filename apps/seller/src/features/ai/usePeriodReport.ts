import { useCallback, useEffect, useState } from 'react';
import { ApiRequestError, presentApiError } from '../../core/api-error';

export type SkuContext = { date?: string; variantId?: string; sku?: string };
export type SkuNavigation = {
  initial?: SkuContext;
  onContextChange?: (context: SkuContext) => void;
};

interface Period {
  date: string;
  current: boolean;
  period_end: string;
  summary?: { applying: number };
}

// Only reads retry. Pausing for a write aborts every pending read, including later pages.
export function usePeriodReport<T extends Period>(
  load: (date?: string, signal?: AbortSignal) => Promise<T>, date?: string, paused = false,
) {
  const [data, setData] = useState<T | null>(null);
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState<string>();
  const [attempt, setAttempt] = useState(0);
  const reload = useCallback(() => {
    setData(null);
    setError(undefined);
    setAttempt((n) => n + 1);
  }, []);

  useEffect(() => {
    if (paused) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: number | undefined;
    let failures = 0;
    let reading = false;
    setData(null);
    setError(undefined);

    async function read() {
      if (reading || signal.aborted) return;
      reading = true;
      window.clearTimeout(timer);
      setChecking(true);
      try {
        const result = await load(date, signal);
        if (signal.aborted) return;
        failures = 0;
        setError(undefined);
        // A pending plan may take several polls. Keep a review only if the entire snapshot is unchanged.
        setData((previous) => previous && JSON.stringify(previous) === JSON.stringify(result) ? previous : result);
        const expires = Date.parse(result.period_end) - Date.now();
        if (result.summary?.applying) timer = window.setTimeout(read, 3000);
        else if (result.current && expires > 0) timer = window.setTimeout(reload, Math.min(expires + 50, 86_400_000));
      } catch (failure) {
        if (signal.aborted) return;
        setData(null);
        const retry = !(failure instanceof ApiRequestError && failure.isClientError);
        setError(presentApiError(failure).detail + (retry ? ' Hệ thống sẽ tự thử lại.' : ''));
        if (retry) timer = window.setTimeout(read, Math.min(3000 * 2 ** failures++, 30000));
      } finally {
        reading = false;
        if (!signal.aborted) setChecking(false);
      }
    }

    void read();
    window.addEventListener('online', read);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
      window.removeEventListener('online', read);
    };
  }, [load, date, paused, attempt]);

  return { data, error, checking, loading: !data && !error && !paused, reload };
}
