import { useCallback, useEffect, useRef, useState } from 'react';
import type { Page } from '../../api/list';
import type { DemoMode } from '../../mocks/mock-api';
import { ApiRequestError } from '../../core/api-error';

export type DataSource = 'api' | 'fixture';

/**
 * Fetches one page from the API, keyed by cursor.
 *
 * This mirrors `useInventoryDetailSnapshot`, which is the pattern the wired screens already
 * follow: on success the live value wins, on failure it is set back to null so the fixture
 * baseline shows through instead of a stale or half-filled row. The important detail is that
 * a failed page REPLACES the rows rather than appending to them — a screen showing page 1 of
 * live data beside page 2 of fixture data would be mixing two inventories, and every number on
 * it would be a guess.
 */
export type ApiPageLoader<T> = (cursor: string | null, signal: AbortSignal) => Promise<Page<T>>;

/** The existing fixture loaders already have this shape — see `mocks/mock-api.ts`. */
export type FixtureLoader<T> = (mode: DemoMode) => Promise<T[]>;

export interface ApiPage<T> {
  rows: T[];
  /** True only while a page that follows a successful one is in flight. */
  hasMore: boolean;
  loading: boolean;
  loadingMore: boolean;
  error: unknown;
  /** Set only when the fixture fallback ALSO failed; otherwise the screen still has rows. */
  fixtureError: unknown;
  source: DataSource;
  refresh: () => void;
  loadMore: () => void;
}

/**
 * `TFixture` defaults to `TApi` because most screens project their API rows into the very
 * shape the fixture already had, and one type parameter is then enough.
 *
 * It has to be parameterisable at all because a screen whose two sources genuinely disagree —
 * the products catalogue, where the fixture carries variants, prices and channel bindings and
 * `ProductSummary` carries none of them — cannot render both through a single projection. The
 * alternative, casting the fallback into the API shape, would make the fixture screen print
 * empty cells for every field it was actually full of.
 */
export function useApiPage<TApi, TFixture = TApi>(loader: ApiPageLoader<TApi>, loadFixture: FixtureLoader<TFixture>, mode: DemoMode, limit = 50): ApiPage<TApi | TFixture> {
  const [rows, setRows] = useState<(TApi | TFixture)[] | null>(null);
  const [cursor, setCursor] = useState<string | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [fixtureError, setFixtureError] = useState<unknown>(null);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [attempt, setAttempt] = useState(0);
  // Held as state rather than derived from `rows !== null`, because "not loaded yet" and "the
  // API failed" both leave rows null. Deriving it would label the very first render as
  // fixture — putting a "Dữ liệu mẫu" badge over a screen that is still loading, and racing
  // the fixture read so a caller can observe 'fixture' with no fixture rows on it.
  const [source, setSource] = useState<DataSource>('fixture');

  // The loaders are held in refs rather than listed as effect dependencies. Both are inline
  // arrows at the call site (`(cursor, signal) => listInventory(...)`), so their identity
  // changes on every render; depending on them would refetch in a loop, each response
  // re-rendering the page and minting the next arrow. Refetching is therefore EXPLICIT —
  // refresh() for a retry, or a changed `mode`/`limit` — and a caller whose loader needs to
  // react to new input calls refresh() when that input changes.
  const loaderRef = useRef(loader);
  const fixtureRef = useRef(loadFixture);
  loaderRef.current = loader;
  fixtureRef.current = loadFixture;

  // Mirrors the cursor so loadMore can read it without re-subscribing the fetch effect to a
  // value that changes on every page.
  const cursorRef = useRef<string | null>(null);
  const inFlight = useRef<AbortController | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    inFlight.current?.abort();
    inFlight.current = controller;
    setLoading(true);
    setError(null);
    setFixtureError(null);
    cursorRef.current = null;

    void loaderRef.current(null, controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      cursorRef.current = result.nextCursor;
      setCursor(result.nextCursor);
      setRows(result.items);
      setSource('api');
    }).catch((reason: unknown) => {
      if (controller.signal.aborted) return;
      // null, not the previous rows: this is what makes the fixture visible below.
      setRows(null);
      setError(reason);
      if (reason instanceof ApiRequestError && ['UNAUTHENTICATED', 'SESSION_EXPIRED', 'FORBIDDEN'].includes(reason.code)) return;
      void fixtureRef.current(mode).then((fallback) => {
        if (controller.signal.aborted) return;
        setRows(fallback);
        setSource('fixture');
      }).catch((fixtureReason: unknown) => {
        if (controller.signal.aborted) return;
        // Source stays on the fixture it is already showing. If there were never any rows
        // there is nothing to misrepresent, and 'api' would claim a live page that failed.
        setFixtureError(fixtureReason);
      });
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });

    return () => controller.abort();
  }, [attempt, limit, mode]);

  // loadMore installs its own controller, so the effect's cleanup — which only knows about
  // the controller it created — would not abort it. Without this an unmount mid-"load more"
  // leaves a request running and calling setState on a gone component.
  useEffect(() => () => { inFlight.current?.abort(); }, []);

  const refresh = useCallback(() => setAttempt((value) => value + 1), []);

  const loadMore = useCallback(() => {
    const next = cursorRef.current;
    if (!next || loadingMore) return;
    const controller = new AbortController();
    inFlight.current?.abort();
    inFlight.current = controller;
    setLoadingMore(true);
    void loaderRef.current(next, controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      cursorRef.current = result.nextCursor;
      setCursor(result.nextCursor);
      setRows((current) => (current === null ? result.items : [...current, ...result.items]));
    }).catch((reason: unknown) => {
      if (controller.signal.aborted) return;
      // The pages already shown stay. Dropping them would punish the reader for a failed
      // "load more" and throw away rows that are still correct.
      setError(reason);
    }).finally(() => {
      if (!controller.signal.aborted) setLoadingMore(false);
    });
  }, [loader, loadingMore]);

  return {
    rows: rows ?? [],
    hasMore: source === 'api' && cursor !== null,
    loading,
    loadingMore,
    error,
    fixtureError,
    // A page that resolved is live data; anything else is the fixture baseline or nothing yet.
    // The badge and the numbers can never disagree, because both read this one field.
    source,
    refresh,
    loadMore,
  };
}
