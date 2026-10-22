import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { Tabs, type TabItem } from '../../components/ui/Tabs';
import { getSyncEvent, getSyncMetrics, listSyncEvents, listSyncJobs, type SyncEvent, type SyncJob, type SyncMetrics } from '../../api/sync';
import { getSyncFixture, type DemoMode } from '../../mocks/mock-api';
import { useRealtime, useRealtimeRefresh } from '../realtime/RealtimeProvider';
import type { SyncFixture } from './sync.types';
import { useApiPage } from '../shared/useApiPage';
import { SyncApiEventLedger, SyncApiJobLedger, SyncApiMetrics } from './components/SyncApiLedger';
import { SyncEventLedger } from './components/SyncEventLedger';
import { SyncFiltersPanel } from './components/SyncFiltersPanel';
import { SyncHeader } from './components/SyncHeader';
import { SyncMetricGrid } from './components/SyncMetricGrid';
import { SyncNodeStrip } from './components/SyncNodeStrip';
import type { SyncFilters, SyncSection } from './sync.types';
import { filterSyncEvents, initialSyncFilters } from './sync.utils';

const sections: readonly TabItem<SyncSection>[] = [
  { value: 'overview', label: 'Tổng quan' },
  { value: 'activity', label: 'Hoạt động · 6' },
  { value: 'errors', label: 'Lỗi · 3' },
  { value: 'reconciliation', label: 'Đối soát · 2' },
];

export function SyncPage({ mode }: { mode: DemoMode }) {
  const [section, setSection] = useState<SyncSection>('overview');
  const [filters, setFilters] = useState<SyncFilters>(initialSyncFilters);
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [inspectedId, setInspectedId] = useState<string | null>(null);
  const [metrics, setMetrics] = useState<SyncMetrics | null>(null);
  const [metricsError, setMetricsError] = useState<unknown>(null);
  const [jobs, setJobs] = useState<SyncJob[]>([]);

  const realtime = useRealtime();
  const loadFixture = useMemo(() => getSyncFixture, []);
  // The fixture loader answers with one SyncFixture object; `useApiPage` is generic over the
  // RENDERED rows, so it is wrapped in a one-element array. The two sources therefore never
  // share an array type, which is what stops a fixture event being rendered by the live
  // ledger and printing a fabricated `before → after`.
  const page = useApiPage<SyncEvent, SyncFixture>(
    async (cursor, signal) => {
      const response = await listSyncEvents({ limit: 50, ...(cursor === null ? {} : { cursor }) }, signal);
      return { items: response.items, nextCursor: response.nextCursor };
    },
    (currentMode) => loadFixture(currentMode).then((fixtureValue) => (fixtureValue ? [fixtureValue] : [])),
    mode,
  );

  const isApi = page.source === 'api';
  const apiEvents = isApi ? (page.rows as SyncEvent[]) : [];
  const fixtureState = isApi ? undefined : (page.rows[0] as SyncFixture | undefined);

  // Metrics and jobs are read separately from the event page. They are separate endpoints for
  // a reason: the latency percentile covers EVERY delivered event, not the fifty on screen, and
  // computing it from the page would report the latency of whatever the reader is looking at.
  const sidecarRequest = useRef<AbortController | null>(null);
  const sidecarGeneration = useRef(0);
  const refreshSidecars = useCallback(() => {
    sidecarRequest.current?.abort();
    const controller = new AbortController();
    sidecarRequest.current = controller;
    const generation = ++sidecarGeneration.current;
    void Promise.allSettled([
      getSyncMetrics(undefined, controller.signal),
      listSyncJobs({ limit: 50 }, controller.signal),
    ]).then(([metricsResult, jobsResult]) => {
      if (controller.signal.aborted || generation !== sidecarGeneration.current) return;
      if (metricsResult.status === 'fulfilled') {
        setMetrics(metricsResult.value);
        setMetricsError(null);
      } else {
        // Keep the last successful metrics visible, but leave an explicit degraded signal.
        setMetricsError(metricsResult.reason);
      }
      if (jobsResult.status === 'fulfilled') setJobs(jobsResult.value.items);
      else setMetricsError(jobsResult.reason);
    });
  }, []);

  useEffect(() => {
    if (isApi) refreshSidecars();
    else sidecarRequest.current?.abort();
  }, [isApi, page.rows, refreshSidecars]);
  useEffect(() => () => sidecarRequest.current?.abort(), []);

  // Live updates arrive through the shared manager, and re-read the same rows already shown —
  // the ledger is never patched from a pushed payload,
  // because a delivery event says "something changed" and not what the row now says.
  const [liveAt, setLiveAt] = useState<string | null>(null);
  useRealtimeRefresh(['sync'], () => {
    if (isApi) {
      setLiveAt(new Date().toISOString());
      page.revalidate();
      refreshSidecars();
    }
  });

  // While the stream is degraded, keep the same read-only snapshot contract on a slow timer.
  // It never writes anything and it stops the moment the live stream recovers, so a reconnect
  // does not leave two refresh loops running.
  useEffect(() => {
    if (!isApi || !realtime.available || realtime.status === 'live' || realtime.status === 'disabled') return;
    const timer = setInterval(() => {
      page.revalidate();
      refreshSidecars();
    }, 15_000);
    return () => clearInterval(timer);
  }, [isApi, page.revalidate, realtime.available, realtime.status, refreshSidecars]);

  // One event, read by id. A 404 is reported as itself rather than swapped for a row from the
  // list: putting a DIFFERENT event on screen under the id the reader clicked is the failure
  // this codebase refuses everywhere else, and the audit ledger is where it would do the most
  // damage.
  const [inspected, setInspected] = useState<SyncEvent | null>(null);
  const [inspectError, setInspectError] = useState<string | null>(null);
  const inspectRequest = useRef<AbortController | null>(null);
  const inspectGeneration = useRef(0);
  const inspect = useCallback(async (eventId: string) => {
    inspectRequest.current?.abort();
    const controller = new AbortController();
    inspectRequest.current = controller;
    const generation = ++inspectGeneration.current;
    setInspectError(null);
    try {
      const event = await getSyncEvent(eventId, controller.signal);
      if (controller.signal.aborted || generation !== inspectGeneration.current) return;
      setInspected(event);
    } catch (cause) {
      if (controller.signal.aborted || generation !== inspectGeneration.current) return;
      setInspected(null);
      setInspectError(cause instanceof Error ? cause.message : 'Không đọc được sự kiện này.');
    }
  }, []);
  useEffect(() => () => inspectRequest.current?.abort(), []);

  const fixture = fixtureState;
  const filteredFixture = fixture ? filterSyncEvents(fixture.events, filters, section) : [];
  const filteredApi = useMemo(() => {
    const query = filters.query.trim().toLocaleLowerCase('vi');
    return apiEvents.filter((event) => {
      const matchesQuery = !query || [event.sku, event.event_id, event.source, event.operation,
        ...(event.channel_code ? [event.channel_code] : []), ...event.delivered_channels]
        .some((value) => value.toLocaleLowerCase('vi').includes(query));
      // The prototype's section tabs describe fixture categories. Two of them map onto a real
      // server concept and one does not, and the one that does not is NOT faked: "errors"
      // means rows in failed or dead, because that is the state the API has, and
      // "reconciliation" is handled below rather than given a fake predicate.
      const matchesSection =
        section === 'overview' || section === 'activity'
          ? true
          : section === 'errors'
            ? event.state === 'failed' || event.state === 'dead'
            : false;
      const matchesStatus = filters.status === 'all' || event.state === filters.status;
      const matchesChannel = filters.channel === 'all' || event.delivered_channels.includes(filters.channel);
      return matchesQuery && matchesSection && matchesStatus && matchesChannel;
    });
  }, [apiEvents, filters, section]);

  // Reconciliation is not derivable from an event row: drift is a property of a CHANNEL
  // LISTING, and the API exposes it on GET /api/v1/channels/{id}/mappings. Inventing a
  // predicate over event fields to fill that tab would produce a plausible-looking answer to a
  // question the event log cannot answer.
  const reconciliationLivesElsewhere = isApi && section === 'reconciliation';
  const filtered = reconciliationLivesElsewhere ? [] : (isApi ? filteredApi : filteredFixture);
  const filtersActive = filters.query.trim() !== '' || filters.channel !== 'all' || filters.status !== 'all' || filters.kind !== 'all' || filters.health !== 'all';
  const toggle = (id: string) => setSelected((current) => { const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next; });
  const toggleAll = () => setSelected((current) => {
    // Selection belongs to the fixture ledger only: the live ledger has no checkbox column,
    // and adding one to track ids nothing acts on would be a control that does nothing.
    if (isApi) return current;
    const rows = filteredFixture;
    return rows.length > 0 && rows.every((event) => current.has(event.id))
      ? new Set<string>()
      : new Set<string>(rows.map((event) => event.id));
  });
  const inspectFixtureRow = (id: string) => setInspectedId((current) => current === id ? null : id);

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <SyncHeader />
      {isApi
        ? (metrics ? <><SyncApiMetrics metrics={metrics} />{metricsError ? <p role="status" className="font-body text-caption text-amber-800">Một số dữ liệu đang dùng snapshot gần nhất; lần xác minh mới nhất thất bại.</p> : null}</> : metricsError ? <ErrorState error={metricsError} retry={() => refreshSidecars()} /> : <LoadingState label="Đang đo độ trễ đồng bộ…" />)
        : (fixture ? <SyncMetricGrid events={fixture.events} /> : null)}
      <Tabs ariaLabel="Các phần của trang Đồng bộ" className="w-fit max-w-full" idPrefix="sync" items={sections} value={section} onValueChange={setSection} />
      <div aria-labelledby={`sync-tab-${section}`} id={`sync-panel-${section}`} role="tabpanel" tabIndex={0} className="grid gap-5">
        {fixture && !isApi && section === 'overview' ? <SyncNodeStrip nodes={fixture.nodes} /> : null}
        <SyncFiltersPanel filters={filters} onChange={setFilters} />
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <p aria-label="Kết quả đồng bộ" className="font-body text-body-sm text-graphite">
            <strong className="text-on-surface">{filtered.length}</strong> sự kiện phù hợp
          </p>
          <div className="flex flex-wrap gap-2">
            {filtersActive ? <Button size="sm" variant="ghost" onClick={() => setFilters(initialSyncFilters)}>Đặt lại bộ lọc</Button> : null}
            {/* Both commands are honest absences, not placeholders: nothing in this API accepts
                a manual retry or a forced push. The dispatcher owns delivery, and offering a
                button that would 404 is worse than not offering it. */}
            <Button size="sm" variant="secondary" disabled title="Hệ thống tự thử lại khi gửi lỗi">Thử lại mục đã chọn</Button>
            <Button size="sm" disabled title="Hệ thống tự gửi số lượng mới lên các kênh">Gửi lại tồn kho</Button>
          </div>
        </div>
        {page.loading ? <LoadingState label={'Đang tải nhật ký đồng bộ…'} /> : null}
        {!page.loading && page.fixtureError ? <ErrorState error={page.fixtureError} retry={page.refresh} /> : null}
        {!page.loading && !page.fixtureError && !isApi && !fixture ? <EmptyState title="Chưa có dữ liệu đồng bộ" detail="Hiện chưa có sự kiện hay kênh nào." /> : null}
        {reconciliationLivesElsewhere ? (
          <EmptyState
            title="Đối soát nằm ở màn Kênh bán"
            detail="Sai lệch được xem theo từng SKU trên kênh bán, không phải theo từng sự kiện. Mở màn Kênh bán để xem bảng đối soát."
          />
        ) : null}
        {!reconciliationLivesElsewhere && !page.loading && !page.fixtureError && filtered.length === 0 ? <EmptyState title="Không có sự kiện phù hợp" detail="Thử đổi tab, từ khoá hoặc bộ lọc." /> : null}
        {!page.loading && !page.fixtureError && filtered.length > 0 && isApi ? (
          <div className="grid gap-5">
            <SyncApiEventLedger
              events={filteredApi}
              totalRows={apiEvents.length}
              hasMore={page.hasMore}
              loadingMore={page.loadingMore}
              onLoadMore={page.loadMore}
              onInspect={(eventId) => void inspect(eventId)}
            />
            {inspected ? (
              <div role="status" className="rounded-card border border-line bg-white p-4 font-body text-body-sm">
                <strong className="text-on-surface">{inspected.sku}</strong> · {inspected.event_id}
                <span className="mt-1 block text-caption text-graphite">
                  Có thể bán {inspected.before.available_to_sell} → {inspected.after.available_to_sell} · phiên bản {inspected.version}
                  {inspected.correlation_id ? ` · liên kết ${inspected.correlation_id}` : ''}
                </span>
              </div>
            ) : null}
            {inspectError ? (
              <p role="alert" className="rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-body-sm text-badge-blocked-text">{inspectError}</p>
            ) : null}
            <SyncApiJobLedger jobs={jobs} />
            <p className="font-body text-caption text-graphite">
              {liveAt
                ? <>Cập nhật trực tiếp lúc {liveAt.slice(11, 19)}.</>
                : 'Đang chờ sự kiện mới…'}
            </p>
          </div>
        ) : null}
        {!page.loading && !page.fixtureError && filtered.length > 0 && !isApi && fixture ? <SyncEventLedger events={filteredFixture} selected={selected} inspectedId={inspectedId} onToggle={toggle} onToggleAll={toggleAll} onInspect={inspectFixtureRow} /> : null}
      </div>
    </section>
  );
}
