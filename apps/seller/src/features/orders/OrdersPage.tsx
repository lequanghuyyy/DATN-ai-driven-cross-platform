import { useDeferredValue, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { getOrders, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { OrderDetailPanel } from './components/OrderDetailPanel';
import { OrderFiltersPanel } from './components/OrderFiltersPanel';
import { OrderGuardrails } from './components/OrderGuardrails';
import { OrderMetricsGrid } from './components/OrderMetricsGrid';
import { OrdersHeader } from './components/OrdersHeader';
import { OrdersLedger } from './components/OrdersLedger';
import { OrderStatusTabs, type OrderStatusTab } from './components/OrderStatusTabs';
import type { OrderFilters } from './order.types';
import { filterOrders, initialOrderFilters } from './order.utils';

export function OrdersPage({ mode }: { mode: DemoMode }) {
  const { value, error, loading, refresh } = useMockData(getOrders, mode);
  const [filters, setFilters] = useState<OrderFilters>(initialOrderFilters);
  const [status, setStatus] = useState<OrderStatusTab>('all');
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set());
  const [activeId, setActiveId] = useState<string>();
  const deferredQuery = useDeferredValue(filters.query);
  const orders = value ?? [];
  const filtered = filterOrders(orders, { ...filters, query: deferredQuery }, status);
  const activeOrder = filtered.find((order) => order.id === activeId) ?? filtered[0];
  const filtersActive = status !== 'all' || filters.query.trim() !== '' || filters.channel !== 'all' || filters.fulfillment !== 'all' || filters.date !== 'all';

  const toggleOrder = (id: string) => setSelectedIds((current) => { const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next; });
  const toggleAll = () => setSelectedIds((current) => { const next = new Set(current); const allSelected = filtered.length > 0 && filtered.every((order) => next.has(order.id)); for (const order of filtered) { if (allSelected) next.delete(order.id); else next.add(order.id); } return next; });
  const resetFilters = () => { setFilters(initialOrderFilters); setStatus('all'); setSelectedIds(new Set()); };
  const openOrder = (id: string) => navigate(href({ name: 'order-detail', id }));

  return <section className="mx-auto flex w-full max-w-[1280px] flex-col gap-7 py-8">
    <OrdersHeader />
    <MockDataNotice detail="Chưa kết nối API runtime. Order stream, KPI, lifecycle, payment, customer và fulfillment đều là typed fixture." className="mb-0" />
    <OrderMetricsGrid />
    <OrderStatusTabs value={status} onChange={setStatus} />
    <OrderFiltersPanel filters={filters} onChange={setFilters} />
    <div className="flex flex-wrap items-center justify-between gap-3"><p className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{filtered.length}</strong> fixture orders phù hợp</p>{filtersActive ? <Button variant="ghost" size="sm" onClick={resetFilters}>Đặt lại bộ lọc</Button> : null}</div>
    {loading ? <LoadingState label="Đang tải order fixture…" /> : null}
    {!loading && error ? <ErrorState error={error} retry={refresh} /> : null}
    {!loading && !error && orders.length === 0 ? <EmptyState title="Chưa có đơn hàng" detail="Không có order fixture trong chế độ hiện tại." /> : null}
    {!loading && !error && orders.length > 0 && filtered.length === 0 ? <div className="grid gap-3"><EmptyState title="Không có order phù hợp" detail="Thử đổi tab trạng thái, kênh hoặc từ khóa tìm kiếm." /><Button variant="secondary" onClick={resetFilters} className="justify-self-start">Đặt lại bộ lọc</Button></div> : null}
    {!loading && !error && filtered.length > 0 && activeOrder ? <div className="grid grid-cols-1 items-start gap-5 xl:grid-cols-12"><div className="xl:col-span-8"><OrdersLedger orders={filtered} selectedIds={selectedIds} activeId={activeOrder.id} onToggle={toggleOrder} onToggleAll={toggleAll} onPreview={setActiveId} onOpen={openOrder} /></div><div className="xl:sticky xl:top-5 xl:col-span-4"><OrderDetailPanel order={activeOrder} onOpenDetail={() => openOrder(activeOrder.id)} /></div></div> : null}
    <OrderGuardrails />
  </section>;
}
