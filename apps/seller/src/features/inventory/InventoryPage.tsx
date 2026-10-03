import { useDeferredValue, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { Button } from '../../components/ui/Button';
import { getInventoryManagementRows, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { InventoryAllocationBanner } from './components/InventoryAllocationBanner';
import { InventoryFiltersPanel } from './components/InventoryFiltersPanel';
import { InventoryHeader } from './components/InventoryHeader';
import { InventoryLedger } from './components/InventoryLedger';
import { InventoryMetricGrid } from './components/InventoryMetricGrid';
import { InventorySnapshotInspector } from './components/InventorySnapshotInspector';
import { useInventoryLookup } from './hooks/useInventoryLookup';
import type { InventoryFilters } from './inventory.types';
import { filterInventoryRows, initialInventoryFilters } from './inventory.utils';

export function InventoryPage({ mode = 'default' }: { mode?: DemoMode }) {
  const { value, error, loading, refresh } = useMockData(getInventoryManagementRows, mode);
  const [filters, setFilters] = useState<InventoryFilters>(initialInventoryFilters);
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set());
  const deferredQuery = useDeferredValue(filters.query);
  const lookup = useInventoryLookup(new URLSearchParams(window.location.search).get('sku') ?? '');
  const rows = value ?? [];
  const filteredRows = filterInventoryRows(rows, { ...filters, query: deferredQuery });
  const filtersActive = filters.query.trim() !== '' || filters.product !== 'all' || filters.status !== 'all' || filters.channel !== 'all' || filters.location !== 'central' || filters.quick !== 'all';

  const toggleRow = (id: string) => setSelectedIds((current) => {
    const next = new Set(current);
    if (next.has(id)) next.delete(id); else next.add(id);
    return next;
  });

  const toggleAll = () => setSelectedIds((current) => {
    const next = new Set(current);
    const allSelected = filteredRows.length > 0 && filteredRows.every((row) => next.has(row.id));
    for (const row of filteredRows) {
      if (allSelected) next.delete(row.id); else next.add(row.id);
    }
    return next;
  });

  const resetFilters = () => {
    setFilters(initialInventoryFilters);
    setSelectedIds(new Set());
  };

  const inspectSku = (sku: string) => {
    void lookup.lookup(sku);
    window.requestAnimationFrame(() => {
      const inspector = document.getElementById('api-snapshot-inspector');
      if (typeof inspector?.scrollIntoView === 'function') inspector.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
  };

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <InventoryHeader />
      <InventoryAllocationBanner />
      <MockDataNotice detail="Metric, bộ lọc, trạng thái kênh và inventory ledger bên dưới là fixture. Chỉ Snapshot Inspector gọi Go API thật." className="mb-0" />
      <InventoryMetricGrid />
      <InventoryFiltersPanel filters={filters} rows={rows} onChange={setFilters} />
      <div className="flex flex-wrap items-center justify-between gap-3"><p className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{filteredRows.length}</strong> fixture records phù hợp</p>{filtersActive ? <Button variant="ghost" size="sm" onClick={resetFilters}>Đặt lại bộ lọc</Button> : null}</div>
      {loading ? <LoadingState label="Đang tải inventory ledger mẫu…" /> : null}
      {!loading && error ? <ErrorState error={error} retry={refresh} /> : null}
      {!loading && !error && rows.length === 0 ? <EmptyState title="Chưa có SKU trong ledger" detail="Inventory management fixture đang ở trạng thái empty." /> : null}
      {!loading && !error && rows.length > 0 && filteredRows.length === 0 ? <div className="grid gap-3"><EmptyState title="Không có SKU phù hợp" detail="Thử đổi từ khóa, vị trí hoặc bộ lọc nhanh tồn kho." /><Button variant="secondary" onClick={resetFilters} className="justify-self-start">Đặt lại bộ lọc</Button></div> : null}
      {!loading && !error && filteredRows.length > 0 ? <InventoryLedger rows={filteredRows} totalFixtureRows={rows.length} selectedIds={selectedIds} onToggle={toggleRow} onToggleAll={toggleAll} onInspect={inspectSku} onOpenDetail={(sku) => navigate(href({ name: 'inventory-detail', id: sku }))} /> : null}
      <InventorySnapshotInspector sku={lookup.sku} submittedSku={lookup.submittedSku} state={lookup.state} snapshot={lookup.snapshot} error={lookup.error} onSkuChange={lookup.setSku} onLookup={(sku) => void lookup.lookup(sku)} />
    </section>
  );
}
