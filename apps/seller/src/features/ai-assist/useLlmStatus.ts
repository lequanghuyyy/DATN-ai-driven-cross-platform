import { useCallback, useEffect, useState } from 'react';
import { getLlmSettings, type LlmSettings } from '../../api/llm';

export type LlmStatus =
  | { state: 'loading' }
  | { state: 'ready'; settings: LlmSettings }
  | { state: 'not-ready'; settings: LlmSettings }
  | { state: 'error' };

/** Whether the "Gợi ý bằng AI" buttons can work: the administrator has saved a model and, where needed, a key. */
export function useLlmStatus(): { status: LlmStatus; refresh: () => void } {
  const [status, setStatus] = useState<LlmStatus>({ state: 'loading' });
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    getLlmSettings(controller.signal)
      .then((settings) => setStatus({ state: settings.ready ? 'ready' : 'not-ready', settings }))
      .catch(() => { if (!controller.signal.aborted) setStatus({ state: 'error' }); });
    return () => controller.abort();
  }, [revision]);
  const refresh = useCallback(() => setRevision((value) => value + 1), []);
  return { status, refresh };
}
