import { useCallback, useEffect, useRef, useState } from 'react';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { href, navigate } from '../../app/routes';
import { Button } from '../../components/ui/Button';
import { Tabs, type TabItem } from '../../components/ui/Tabs';
import { getSyncEvent, getSyncMetrics, getSyncRetryHistory, listSyncJobs, retrySyncEvent, type SyncEvent, type SyncJob, type SyncMetrics, type SyncRetryHistoryEntry } from '../../api/sync';
import { ApiRequestError } from '../../core/api-error';
import { getSyncFixture, type DemoMode } from '../../mocks/mock-api';
import { useRealtime, useRealtimeRefresh } from '../realtime/RealtimeProvider';
import { useAuth } from '../auth/AuthProvider';
import { Modal } from '../../components/ui/Modal';
import type { SyncFixture } from './sync.types';
import { useApiPage } from '../shared/useApiPage';
import { SyncApiJobLedger, SyncApiMetrics, syncErrorCount } from './components/SyncApiLedger';
import { SyncEventLedger } from './components/SyncEventLedger';
import { SyncLiveLedgers } from './components/SyncLiveLedgers';
import { SyncFiltersPanel } from './components/SyncFiltersPanel';
import { SyncHeader } from './components/SyncHeader';
import { SyncMetricGrid } from './components/SyncMetricGrid';
import { SyncChannels } from './components/SyncChannels';
import type { SyncFilters, SyncSection } from './sync.types';
import { filterSyncEvents, initialSyncFilters } from './sync.utils';

export function SyncPage({ mode }: { mode: DemoMode }) {
  const [section, setSection] = useState<SyncSection>('overview');
  const [filters, setFilters] = useState<SyncFilters>(initialSyncFilters);
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [inspectedId, setInspectedId] = useState<string | null>(null);
  const [metrics, setMetrics] = useState<SyncMetrics | null>(null);
  const [metricsError, setMetricsError] = useState<unknown>(null);
  const [retryDialogOpen, setRetryDialogOpen] = useState(false);
  const [retryReason, setRetryReason] = useState('');
  const [retrying, setRetrying] = useState(false);
  const [retryResults, setRetryResults] = useState<Record<string, { status: 'queued' | 'running' | 'recovered' | 'dead' | 'conflict' | 'failed'; message: string }>>({});
  const [retryHistory, setRetryHistory] = useState<Record<string, SyncRetryHistoryEntry[]>>({});
  const [retryHistoryError, setRetryHistoryError] = useState<string | null>(null);
  const retryKeys = useRef(new Map<string, string>());

  const auth = useAuth();
  const canRetry = auth.user?.role === 'ADMIN';
  const realtime = useRealtime();
  const isApi = mode === 'default';
  const errorJobStatus = filters.status === 'failed' || filters.status === 'dead' ? filters.status : 'failed,dead';
  const page = useApiPage<SyncJob, SyncFixture>(
    async (cursor, signal) => {
      if (section !== 'errors') return { items: [], nextCursor: null };
      return listSyncJobs({ limit: 50, status: errorJobStatus, ...(cursor ? { cursor } : {}) }, signal);
    },
    async (currentMode) => {
      const sample = await getSyncFixture(currentMode);
      return sample ? [sample] : [];
    },
    mode, 50,
    {
      requestKey: isApi ? `${section}:${errorJobStatus}` : 'fixture',
      fallbackOnError: false,
      revalidateLoadedPages: true,
      getRowKey: (row) => 'id' in row ? row.id : 'fixture',
    },
  );
  const fixture = !isApi && page.rows[0] && 'events' in page.rows[0] ? page.rows[0] : undefined;

  // Metrics cover all deliveries, not just the current page.
  const sidecarRequest = useRef<AbortController | null>(null);
  const sidecarGeneration = useRef(0);
  const refreshSidecars = useCallback(() => {
    sidecarRequest.current?.abort();
    const controller = new AbortController();
    sidecarRequest.current = controller;
    const generation = ++sidecarGeneration.current;
    void getSyncMetrics(undefined, controller.signal).then((value) => {
      if (controller.signal.aborted || generation !== sidecarGeneration.current) return;
      setMetrics(value);
      setMetricsError(null);
    }).catch((error: unknown) => {
      if (!controller.signal.aborted && generation === sidecarGeneration.current) setMetricsError(error);
    });
  }, []);

  useEffect(() => {
    if (isApi) refreshSidecars();
    else sidecarRequest.current?.abort();
  }, [isApi, refreshSidecars]);
  useEffect(() => () => sidecarRequest.current?.abort(), []);
  useEffect(() => setSelected(new Set()), [section, isApi, filters.status, filters.query]);

  useRealtimeRefresh(['sync'], () => {
    if (mode !== 'default') return;
    if (section === 'errors') page.revalidate();
    refreshSidecars();
  });

  useEffect(() => {
    if (mode !== 'default' || !realtime.available || realtime.status === 'live' || realtime.status === 'disabled') return;
    const timer = setInterval(() => {
      if (section === 'errors') page.revalidate();
      refreshSidecars();
    }, 15_000);
    return () => clearInterval(timer);
  }, [mode, page.revalidate, realtime.available, realtime.status, refreshSidecars, section]);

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

  const filteredFixture = fixture ? filterSyncEvents(fixture.events, filters, section) : [];
  const eventCounts = metrics?.events_by_state ?? {};
  const errorCount = isApi
    ? syncErrorCount(metrics)
    : fixture?.events.filter((event) => ['failed', 'conflict', 'retrying'].includes(event.status)).length;
  const activityCount = isApi
    ? metrics ? Object.values(eventCounts).reduce((total, count) => total + count, 0) : undefined
    : fixture?.events.length;
  const activityLabel = isApi ? 'Thay đổi tồn' : 'Hoạt động';
  const sections: readonly TabItem<SyncSection>[] = [
    { value: 'overview', label: isApi ? 'Lịch sử gửi' : 'Tổng quan' },
    { value: 'activity', label: activityCount === undefined ? activityLabel : `${activityLabel} · ${activityCount.toLocaleString('vi-VN')}` },
    { value: 'errors', label: errorCount === undefined ? 'Lỗi' : `Lỗi · ${errorCount.toLocaleString('vi-VN')}` },
    { value: 'reconciliation', label: 'Đối soát' },
  ];
  // Reconciliation is not derivable from an event row: drift is a property of a CHANNEL
  // LISTING, and the API exposes it on GET /api/v1/channels/{id}/mappings. Inventing a
  // predicate over event fields to fill that tab would produce a plausible-looking answer to a
  // question the event log cannot answer.
  const reconciliationLivesElsewhere = isApi && section === 'reconciliation';
  const showLiveLedgers = isApi && (section === 'overview' || section === 'activity');
  const filtered = isApi ? [] : filteredFixture;
  const filtersActive = filters.query.trim() !== '' || (isApi ? filters.status !== 'all' : filters.channel !== 'all' || filters.status !== 'all' || filters.kind !== 'all' || filters.health !== 'all');
  const toggle = (id: string) => setSelected((current) => { const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next; });
  const toggleAll = () => setSelected((current) => {
    // Fixture selection is only local preview state; live retries are selected from actual
    // failed event/job rows and submitted to the backend.
    if (isApi) return current;
    const rows = filteredFixture;
    return rows.length > 0 && rows.every((event) => current.has(event.id))
      ? new Set<string>()
      : new Set<string>(rows.map((event) => event.id));
  });
  const inspectFixtureRow = (id: string) => setInspectedId((current) => current === id ? null : id);
  const errorJobs = page.rows.filter((job): job is SyncJob => {
    if (!('id' in job)) return false;
    const query = filters.query.trim().toLocaleLowerCase('vi');
    return !query || [job.event_id ?? '', job.sku ?? '', job.channel_code, job.operation ?? '', job.last_error ?? ''].some((value) => value.toLocaleLowerCase('vi').includes(query));
  });

  const retrySelected = async () => {
    if (!canRetry || retrying || selected.size === 0 || selected.size > 10 || retryReason.trim().length === 0) return;
    setRetrying(true);
    const ids = [...selected];
    const results: Record<string, { status: 'queued' | 'running' | 'recovered' | 'dead' | 'conflict' | 'failed'; message: string }> = {};
    await Promise.all(ids.map(async (eventId) => {
      const key = retryKeys.current.get(eventId) ?? crypto.randomUUID();
      retryKeys.current.set(eventId, key);
      try {
        const receipt = await retrySyncEvent(eventId, retryReason.trim(), key);
        const receiptMessages = {
          queued: 'Đã xếp hàng, đang chờ kênh xác nhận.',
          running: 'Đang xử lý yêu cầu thử lại.',
          recovered: 'Đã gửi lại thành công.',
          failed: 'Gửi lại thất bại. Hãy kiểm tra nguyên nhân lỗi.',
          dead: 'Tác vụ vẫn cần xử lý.',
        } as const;
        results[eventId] = { status: receipt.status, message: receipt.repeated ? `Yêu cầu trước đã được ghi nhận. ${receiptMessages[receipt.status]}` : receiptMessages[receipt.status] };
        retryKeys.current.delete(eventId);
      } catch (cause) {
        const conflict = cause instanceof ApiRequestError && cause.status === 409;
        results[eventId] = { status: conflict ? 'conflict' : 'failed', message: cause instanceof Error ? cause.message : 'Không xác định được kết quả thử lại.' };
        // The server may have committed before a transport error. Reuse this key on the next
        // click so the user retrieves the same receipt instead of queueing twice.
        if (conflict || (cause instanceof ApiRequestError && cause.isClientError)) retryKeys.current.delete(eventId);
      }
    }));
    setRetryResults((current) => ({ ...current, ...results }));
    const accepted = new Set(Object.entries(results).filter(([, result]) => ['queued', 'running', 'recovered', 'dead'].includes(result.status)).map(([id]) => id));
    if (accepted.size) setSelected((current) => new Set([...current].filter((id) => !accepted.has(id))));
    setRetrying(false);
    setRetryDialogOpen(false);
    setRetryReason('');
    page.revalidate();
    refreshSidecars();
  };
  const inspectRetryHistory = async (eventId: string) => {
    setRetryHistoryError(null);
    try {
      const history = await getSyncRetryHistory(eventId);
      setRetryHistory((current) => ({ ...current, [eventId]: history }));
    } catch (cause) {
      setRetryHistoryError(cause instanceof Error ? cause.message : 'Không đọc được lịch sử thử lại.');
    }
  };

  // A 202 receipt is only an acknowledgement that the retry was queued. Follow the persisted
  // manual-request history while it is queued/running, and replace that receipt with the
  // backend's terminal result. Polling is bounded so an offline history endpoint cannot leave
  // a timer running forever; the queued receipt remains truthful if the deadline expires.
  useEffect(() => {
    const pendingIds = Object.entries(retryResults)
      .filter(([, result]) => result.status === 'queued' || result.status === 'running')
      .map(([eventId]) => eventId);
    if (mode !== 'default' || pendingIds.length === 0) return;

    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let attempts = 0;
    const poll = async () => {
      attempts += 1;
      const stillPending = new Set<string>();
      await Promise.all(pendingIds.map(async (eventId) => {
        try {
          const history = await getSyncRetryHistory(eventId);
          const request = [...history].reverse().find((item) => item.kind === 'manual_request');
          if (!request || ['queued', 'running'].includes(request.status)) {
            stillPending.add(eventId);
            return;
          }
          const terminal = request.status === 'recovered' || request.status === 'dead' || request.status === 'failed'
            ? request.status
            : null;
          if (!terminal) {
            stillPending.add(eventId);
            return;
          }
          const messages = {
            recovered: 'Đã gửi lại thành công.',
            dead: 'Tác vụ vẫn cần xử lý.',
            failed: 'Gửi lại thất bại. Hãy kiểm tra nguyên nhân lỗi.',
          } as const;
          if (!cancelled) setRetryResults((current) => ({
            ...current,
            [eventId]: { status: terminal, message: messages[terminal] },
          }));
        } catch {
          stillPending.add(eventId);
        }
      }));
      if (!cancelled && attempts < 40 && stillPending.size > 0) {
        timer = setTimeout(() => { void poll(); }, 1_500);
      }
    };
    timer = setTimeout(() => { void poll(); }, 1_000);
    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
    };
  }, [mode, retryResults]);
  const selectedEvents = [...selected].map((id) => {
    const job = errorJobs.find((item) => item.event_id === id);
    return job?.sku ?? id;
  });
  const viewErrors = () => {
    setSection('errors');
    setFilters(initialSyncFilters);
    document.getElementById('sync-tab-errors')?.focus();
  };

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <SyncHeader />
      {isApi && metrics ? (
        <>
          <SyncApiMetrics metrics={metrics} onViewErrors={section === 'errors' ? undefined : viewErrors} />
          {metricsError ? (
            <p role="status" className="font-body text-caption text-badge-blocked-text">
              Không thể cập nhật số liệu. Đang hiển thị kết quả lần tải trước.{' '}
              <Button variant="secondary" size="sm" onClick={refreshSidecars}>Thử lại</Button>
            </p>
          ) : null}
        </>
      ) : null}
      {isApi && !metrics ? (
        metricsError ? <ErrorState error={metricsError} retry={refreshSidecars} /> : <LoadingState label="Đang tải số liệu đồng bộ…" />
      ) : null}
      {fixture ? <SyncMetricGrid events={fixture.events} /> : null}
      <SyncChannels mode={mode} />
      <Tabs ariaLabel="Các phần của trang Đồng bộ" className="w-fit max-w-full" idPrefix="sync" items={sections} value={section} onValueChange={setSection} />
      <div aria-labelledby={`sync-tab-${section}`} id={`sync-panel-${section}`} role="tabpanel" tabIndex={0} className="grid min-w-0 grid-cols-1 gap-5 [&_code]:break-words [&_p]:[overflow-wrap:anywhere]">
        {!showLiveLedgers && !reconciliationLivesElsewhere ? <SyncFiltersPanel filters={filters} onChange={setFilters} live={mode === 'default'} errorsOnly={section === 'errors'} /> : null}
        {!showLiveLedgers && !reconciliationLivesElsewhere ? <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <p aria-label="Kết quả đồng bộ" className="font-body text-body-sm text-graphite">
            {isApi ? (!page.loading && !page.error ? <><strong className="text-on-surface">{errorJobs.length}</strong> tác vụ lỗi đang hiển thị</> : null)
              : <><strong className="text-on-surface">{filtered.length}</strong> sự kiện phù hợp</>}
          </p>
          <div className="flex flex-wrap gap-2">
            {filtersActive ? <Button size="sm" variant="ghost" onClick={() => setFilters(initialSyncFilters)}>Đặt lại bộ lọc</Button> : null}
            {isApi && canRetry && section === 'errors' ? <Button size="sm" variant="secondary" disabled={selected.size === 0 || selected.size > 10} onClick={() => setRetryDialogOpen(true)}>Thử lại mục đã chọn{selected.size ? ` · ${selected.size}` : ''}</Button> : null}
          </div>
        </div> : null}
        {!isApi && page.loading ? <LoadingState label={'Đang tải nhật ký đồng bộ…'} /> : null}
        {!isApi && !page.loading && page.fixtureError ? <ErrorState error={page.fixtureError} retry={page.refresh} /> : null}
        {!page.loading && !page.fixtureError && !isApi && !fixture ? <EmptyState title="Chưa có dữ liệu đồng bộ" detail="Hiện chưa có sự kiện hay kênh nào." /> : null}
        {reconciliationLivesElsewhere ? (
          <div className="grid justify-items-start gap-3 rounded-card bg-surface-container-low p-5">
            <h2 className="font-display text-lg font-bold text-on-surface">Đối soát tồn kho theo kênh</h2>
            <p className="font-body text-body-sm text-graphite">Chọn một kênh bán để kiểm tra chênh lệch tồn kho của từng SKU.</p>
            <Button variant="secondary" onClick={() => navigate(href({ name: 'channels' }))}>Mở Kênh bán</Button>
          </div>
        ) : null}
        {isApi && section === 'errors' && page.error ? <ErrorState error={page.error} retry={page.refresh} /> : null}
        {isApi && section === 'errors' && page.loading ? <LoadingState label="Đang tải tác vụ lỗi từ máy chủ…" /> : null}
        {isApi && section === 'errors' && !page.loading && !page.error && errorJobs.length === 0 ? <div className="grid justify-items-start gap-3">
          <p role="status" className="text-body-sm text-graphite">Không có tác vụ lỗi phù hợp trong danh sách đã tải.</p>
          {page.hasMore ? <Button size="sm" variant="secondary" loading={page.loadingMore} onClick={page.loadMore}>Tải thêm</Button> : null}
        </div> : null}
        {!showLiveLedgers && !reconciliationLivesElsewhere && section !== 'errors' && !page.loading && !page.fixtureError && filtered.length === 0 ? <EmptyState title="Không có sự kiện phù hợp" detail="Thử đổi tab, từ khoá hoặc bộ lọc." /> : null}
        {showLiveLedgers ? <>
          {section === 'activity' && metrics ? <p className="font-body text-body-sm text-graphite">
            Toàn bộ sự kiện · {eventCounts.pending ?? 0} đang chờ · {eventCounts.failed ?? 0} chờ thử lại · {eventCounts.dead ?? 0} cần xử lý.
            Mỗi sự kiện có thể tạo nhiều tác vụ hoặc chưa có tác vụ nào.
          </p> : null}
          <SyncLiveLedgers view={section === 'activity' ? 'events' : 'jobs'} onInspect={(eventId) => void inspect(eventId)} />
          {section === 'activity' && inspected ? <div role="status" className="rounded-card border border-line bg-white p-4 font-body text-body-sm"><strong className="text-on-surface">{inspected.sku}</strong> · {inspected.event_id}<span className="mt-1 block text-caption text-graphite">Có thể bán {inspected.before.available_to_sell} → {inspected.after.available_to_sell} · phiên bản {inspected.version}{inspected.correlation_id ? ` · liên kết ${inspected.correlation_id}` : ''}</span></div> : null}
          {section === 'activity' && inspectError ? <p role="alert" className="rounded-card bg-badge-blocked-bg px-4 py-3 font-body text-body-sm text-badge-blocked-text">{inspectError}</p> : null}
        </> : null}
        {isApi && section === 'errors' && !page.loading && !page.error && errorJobs.length > 0 ? <SyncApiJobLedger
          jobs={errorJobs} selected={selected} onToggle={canRetry ? toggle : undefined} canRetry={canRetry}
          onHistory={(eventId) => void inspectRetryHistory(eventId)}
          hasMore={page.hasMore} loadingMore={page.loadingMore} onLoadMore={page.loadMore}
        /> : null}
        {isApi && section === 'errors' && retryHistoryError ? <p role="alert" className="font-body text-body-sm text-badge-blocked-text">{retryHistoryError}</p> : null}
        {isApi && section === 'errors' ? Object.entries(retryHistory).map(([eventId, items]) => <section key={eventId} className="grid gap-2 rounded-card border border-line bg-white p-4" aria-label={`Lịch sử thử lại ${eventId}`}>
          <h2 className="font-display text-base font-bold text-on-surface">Lịch sử thử lại · <code>{eventId}</code></h2>
          {items.length === 0 ? <p className="text-caption text-graphite">Chưa có lần gửi hoặc yêu cầu thử lại được ghi.</p> : items.map((item) => <article key={`${item.kind}-${item.id}`} className="border-t border-line pt-2 font-body text-caption text-graphite">
            <strong>{item.kind === 'manual_request' ? 'Yêu cầu thủ công' : `${item.channel_code || 'Kênh bán'} · lần thử ${item.attempt}`}</strong> · {item.status} · {new Date(item.started_at).toLocaleString('vi-VN')}
            {item.requested_by ? <span className="block">Người yêu cầu: {item.requested_by}</span> : null}
            {item.reason ? <span className="block">Ghi chú: {item.reason}</span> : null}
            {item.error ? <span className="block">Nguyên nhân/kết quả: {item.error}</span> : null}
          </article>)}
        </section>) : null}
        {mode === 'default' && Object.entries(retryResults).length ? <section aria-label="Kết quả thử lại" className="grid gap-2 rounded-card border border-line bg-white p-4">
          <h2 className="font-display text-base font-bold text-on-surface">Kết quả thử lại</h2>
          {Object.entries(retryResults).map(([eventId, result]) => <p key={eventId} role="status" className="font-body text-body-sm text-graphite"><code>{eventId}</code> · {result.message}</p>)}
        </section> : null}
        {!page.loading && !page.fixtureError && filtered.length > 0 && !isApi && fixture ? <SyncEventLedger events={filteredFixture} selected={selected} inspectedId={inspectedId} onToggle={toggle} onToggleAll={toggleAll} onInspect={inspectFixtureRow} /> : null}
      </div>
      <Modal
        open={retryDialogOpen}
        onClose={() => { if (!retrying) setRetryDialogOpen(false); }}
        title={`Xác nhận thử lại ${selectedEvents.length} sự kiện`}
        description="Chỉ gửi lại số tồn đã ghi nhận đến các kênh chưa xác nhận. Không chạy lại lệnh bán, giữ hàng hay điều chỉnh tồn."
        footer={<><Button variant="ghost" disabled={retrying} onClick={() => setRetryDialogOpen(false)}>Huỷ</Button><Button variant="primary" loading={retrying} disabled={!retryReason.trim()} onClick={() => void retrySelected()}>Xác nhận xếp hàng</Button></>}
      >
        <label htmlFor="sync-retry-reason" className="mb-2 block font-body text-body-sm font-semibold text-on-surface">Lý do vận hành</label>
        <textarea id="sync-retry-reason" value={retryReason} onChange={(event) => setRetryReason(event.target.value)} maxLength={500} rows={3} required className="w-full rounded-control border border-outline-variant bg-white p-3 font-body text-body-sm text-on-surface" placeholder="Ví dụ: đã khắc phục lỗi xác thực kênh" />
        <p className="mt-2 font-body text-caption text-graphite">{selectedEvents.join(' · ')}</p>
      </Modal>
    </section>
  );
}
