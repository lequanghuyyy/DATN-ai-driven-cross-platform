import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiRequestError } from '../../core/api-error';
import type { DemoMode } from '../../mocks/mock-api';

/**
 * The single-resource sibling of `useApiPage`.
 *
 * `useApiPage` is the wrong tool for a screen like Reports: its contract is a cursor and a
 * page, and the only way to express "this is one aggregate, and the reader changed a filter"
 * through it is to invent a cursor the API does not have. So this hook takes a `deps` list
 * instead and refetches when it changes, which is the only thing a filter genuinely needs.
 *
 * With 'by-mode', the live API and explicit demo modes stay separate even on a failed
 * request. Other consumers may opt into the default fallback on transport/server errors.
 */
export type ApiResource<TApi, TFixture = TApi> = {
  value: TApi | TFixture | null;
  loading: boolean;
  error: unknown;
  /** Terminal error when no fallback is available or the fixture itself failed. */
  fixtureError: unknown;
  source: 'api' | 'fixture';
  refresh: () => void;
};

export function useApiResource<TApi, TFixture = TApi>(
  loader: (signal: AbortSignal) => Promise<TApi>,
  loadFixture: (mode: DemoMode) => Promise<TFixture | undefined>,
  mode: DemoMode,
  deps: readonly unknown[] = [],
  sourcePolicy: 'fallback' | 'by-mode' = 'fallback',
): ApiResource<TApi | TFixture> {
  const [value, setValue] = useState<TApi | TFixture | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [fixtureError, setFixtureError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  // Starts as 'fixture' and is promoted to 'api' by a resolved request, for the same reason
  // `useApiPage` does: "not loaded yet" and "the API failed" both leave the value null, and
  // labelling the first render as a loaded baseline would badge a spinner as sample data.
  const [source, setSource] = useState<'api' | 'fixture'>('fixture');

  const loaderRef = useRef(loader);
  const fixtureRef = useRef(loadFixture);
  loaderRef.current = loader;
  fixtureRef.current = loadFixture;
  const inFlight = useRef<AbortController | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    inFlight.current?.abort();
    inFlight.current = controller;
    setLoading(true);
    setError(null);
    setFixtureError(null);

    async function load() {
      if (sourcePolicy === 'fallback' || mode === 'default') {
        try {
          const result = await loaderRef.current(controller.signal);
          if (controller.signal.aborted) return;
          setValue(result);
          setSource('api');
          return;
        } catch (reason) {
          if (controller.signal.aborted) return;
          setValue(null);
          setError(reason);
          if (sourcePolicy === 'by-mode' || (reason instanceof ApiRequestError && reason.isClientError)) {
            setFixtureError(reason);
            return;
          }
        }
      }
      try {
        const fallback = await fixtureRef.current(mode);
        if (controller.signal.aborted) return;
        setValue(fallback ?? null);
        setSource('fixture');
      } catch (reason) {
        if (controller.signal.aborted) return;
        setValue(null);
        setFixtureError(reason);
      }
    }

    void load().finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });

    return () => controller.abort();
    // `deps` is the caller's filter list. The loaders are held in refs, exactly as in
    // `useApiPage`, because they are inline arrows whose identity changes every render.
  }, [attempt, mode, sourcePolicy, ...deps]);

  useEffect(() => () => { inFlight.current?.abort(); }, []);

  const refresh = useCallback(() => setAttempt((current) => current + 1), []);

  return { value, loading, error, fixtureError, source, refresh };
}