import { useCallback, useDeferredValue, useMemo, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { listOrders } from '../../api/orders';
import { getOrders, type DemoMode } from '../../mocks/mock-api';
import { useApiPage } from '../shared/useApiPage';
import { OrderDetailPanel } from './components/OrderDetailPanel';
import { OrderApiDetailPanel } from './components/OrderApiDetailPanel';
import { OrderApiLedger } from './components/OrderApiLedger';
import { OrderApiMetricsGrid } from './components/OrderApiMetricsGrid';
import { OrderFiltersPanel } from './components/OrderFiltersPanel';
import { OrderGuardrails } from './components/OrderGuardrails';
import { OrderMetricsGrid } from './components/OrderMetricsGrid';
import { OrdersHeader } from './components/OrdersHeader';
import { OrdersLedger } from './components/OrdersLedger';
import { OrderStatusTabs, type OrderStatusTab, type OrderStatusTabApi } from './components/OrderStatusTabs';
import { filterOrderApiRows, toOrderApiRow, type OrderApiRow } from './order.api';
import type { Order, OrderFilters } from './order.types';
import { filterOrders, initialOrderFilters } from './order.utils';

export function OrdersPage({ mode }: { mode: DemoMode }) {
  const loadFixture = useMemo(() => getOrders, []);
  // The loader is inline on purpose: useApiPage holds it in a ref, so its identity changing
  // on every render is what keeps it out of the fetch effect's dependency list.
  const page = useApiPage<OrderApiRow, Order>(
    async (cursor, signal) => {
      const response = await listOrders({ limit: 50, ...(cursor === null ? {} : { cursor }) }, signal);
      return { items: response.items.map(toOrderApiRow), nextCursor: response.nextCursor };
    },
    loadFixture,
    mode,
  );

  const [filters, setFilters] = useState<OrderFilters>(initialOrderFilters);
  const [status, setStatus] = useState<OrderStatusTab>('all');
  const [apiStatus, setApiStatus] = useState<OrderStatusTabApi>('all');
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set());
  const [activeId, setActiveId] = useState<string>();
  const deferredQuery = useDeferredValue(filters.query);

  const isApi = page.source === 'api';
  const loading = page.loading;
  // Only the fixture's OWN failure is fatal. When the API failed and the fixture answered,
  // the fallback is on screen and a page-level error block would contradict the numbers
  // below it — and the source of that fallback is never 'api', so gating this on `isApi`
  // would hide the error in exactly the case where there is nothing left to show.
  const error = page.loading ? null : page.fixtureError;
  const refresh = page.refresh;

  const apiRows = isApi ? (page.rows as OrderApiRow[]) : [];
  const fixtureRows = isApi ? [] : (page.rows as Order[]);
  const totalRows = page.rows?.length ?? 0;

  const filteredApi = useMemo(() => filterOrderApiRows(apiRows, { ...filters, query: deferredQuery }, apiStatus), [apiRows, apiStatus, deferredQuery, filters]);
  const filteredFixture = useMemo(() => filterOrders(fixtureRows, { ...filters, query: deferredQuery }, status), [fixtureRows, deferredQuery, filters, status]);
  const filteredCount = isApi ? filteredApi.length : filteredFixture.length;
  const activeApiRow = filteredApi.find((order) => order.id === activeId) ?? filteredApi[0];
  const activeFixture = filteredFixture.find((order) => order.id === activeId) ?? filteredFixture[0];

  const filtersActive = isApi
    ? apiStatus !== 'all' || filters.query.trim() !== '' || filters.channel !== 'all'
    : status !== 'all' || filters.query.trim() !== '' || filters.channel !== 'all' || filters.fulfillment !== 'all' || filters.date !== 'all';

  const apiStatusCounts = useMemo(() => {
    const counts: Record<string, number> = { all: apiRows.length };
    for (const order of apiRows) counts[order.status] = (counts[order.status] ?? 0) + 1;
    return counts;
  }, [apiRows]);

  const apiChannels = useMemo(() => [...new Set(apiRows.map((order) => order.channelCode))].sort(), [apiRows]);

  const toggleOrder = useCallback((id: string) => setSelectedIds((current) => {
    const next = new Set(current);
    if (next.has(id)) next.delete(id); else next.add(id);
    return next;
  }), []);
  const toggleAll = useCallback(() => setSelectedIds((current) => {
    const rows = isApi ? filteredApi : filteredFixture;
    const next = new Set(current);
    const allSelected = rows.length > 0 && rows.every((row) => next.has(row.id));
    for (const row of rows) { if (allSelected) next.delete(row.id); else next.add(row.id); }
    return next;
  }), [filteredApi, filteredFixture, isApi]);

  const resetFilters = () => { setFilters(initialOrderFilters); setStatus('all'); setApiStatus('all'); setSelectedIds(new Set()); };
  const openOrder = (id: string) => navigate(href({ name: 'order-detail', id }));

  return <section className="mx-auto flex w-full max-w-[1280px] flex-col gap-7 py-8">
    <OrdersHeader />
    <MockDataNotice
      source={page.source}
      detail={isApi
        ? 'Order, tổng tiền và trạng thái đến từ GET /api/v1/orders. Lịch sử trạng thái và audit chưa có API nên những khối đó không được vẽ.'
        : 'Chưa kết nối API runtime. Order stream, KPI, lifecycle, payment, customer và fulfillment đều là typed fixture.'}
      className="mb-0"
    />
    {isApi ? <OrderApiMetricsGrid rows={apiRows} totalRows={totalRows} /> : <OrderMetricsGrid />}
    <OrderStatusTabs
      value={status}
      onChange={setStatus}
      isApi={isApi}
      apiValue={apiStatus}
      onApiChange={setApiStatus}
      apiCounts={apiStatusCounts}
    />
    <OrderFiltersPanel filters={filters} onChange={setFilters} isApi={isApi} channels={apiChannels} />
    <div className="flex flex-wrap items-center justify-between gap-3"><p className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{filteredCount}</strong> {isApi ? 'đơn từ API' : 'fixture orders'} phù hợp</p>{filtersActive ? <Button variant="ghost" size="sm" onClick={resetFilters}>Đặt lại bộ lọc</Button> : null}</div>
    {loading ? <LoadingState label={isApi ? 'Đang tải order từ Go API…' : 'Đang tải order fixture…'} /> : null}
    {!loading && error ? <ErrorState error={error} retry={refresh} /> : null}
    {!loading && !error && totalRows === 0 ? <EmptyState title="Chưa có đơn hàng" detail={isApi ? 'Go API không trả đơn nào. Cần bán một đơn ở POS trước.' : 'Không có order fixture trong chế độ hiện tại.'} /> : null}
    {!loading && !error && totalRows > 0 && filteredCount === 0 ? <div className="grid gap-3"><EmptyState title="Không có order phù hợp" detail="Thử đổi tab trạng thái, kênh hoặc từ khóa tìm kiếm." /><Button variant="secondary" onClick={resetFilters} className="justify-self-start">Đặt lại bộ lọc</Button></div> : null}
    {!loading && !error && filteredCount > 0 && isApi ? (
      <div className="grid grid-cols-1 items-start gap-5 xl:grid-cols-12">
        <div className="xl:col-span-8">
          <OrderApiLedger
            orders={filteredApi}
            totalRows={totalRows}
            hasMore={page.hasMore}
            loadingMore={page.loadingMore}
            loadMoreError={page.loadingMore ? null : page.error}
            onLoadMore={page.loadMore}
            selectedIds={selectedIds}
            activeId={activeApiRow?.id}
            onToggle={toggleOrder}
            onToggleAll={toggleAll}
            onPreview={setActiveId}
            onOpen={openOrder}
          />
        </div>
        <div className="xl:sticky xl:top-5 xl:col-span-4">
          {activeApiRow ? <OrderApiDetailPanel order={activeApiRow} onOpenDetail={() => openOrder(activeApiRow.id)} /> : null}
        </div>
      </div>
    ) : null}
    {!loading && !error && filteredCount > 0 && !isApi && activeFixture ? (
      <div className="grid grid-cols-1 items-start gap-5 xl:grid-cols-12">
        <div className="xl:col-span-8"><OrdersLedger orders={filteredFixture} selectedIds={selectedIds} activeId={activeFixture.id} onToggle={toggleOrder} onToggleAll={toggleAll} onPreview={setActiveId} onOpen={openOrder} /></div>
        <div className="xl:sticky xl:top-5 xl:col-span-4"><OrderDetailPanel order={activeFixture} onOpenDetail={() => openOrder(activeFixture.id)} /></div>
      </div>
    ) : null}
    <OrderGuardrails />
  </section>;
}
