import { useDeferredValue, useMemo, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { Button } from '../../components/ui/Button';
import { listInventory } from '../../api/inventory';
import { getInventoryManagementRows, type DemoMode } from '../../mocks/mock-api';
import { useApiPage } from '../shared/useApiPage';
import { useInventoryLookup } from './hooks/useInventoryLookup';
import { InventoryAllocationBanner } from './components/InventoryAllocationBanner';
import { InventoryFiltersPanel } from './components/InventoryFiltersPanel';
import { InventoryHeader } from './components/InventoryHeader';
import { InventoryLedger } from './components/InventoryLedger';
import { InventoryMetricGrid } from './components/InventoryMetricGrid';
import { InventorySnapshotInspector } from './components/InventorySnapshotInspector';
import { toInventoryLedgerRow } from './inventory.api';
import type { InventoryFilters, InventoryLedgerRow } from './inventory.types';
import { filterInventoryRows, initialInventoryFilters } from './inventory.utils';

export function InventoryPage({ mode = 'default' }: { mode?: DemoMode }) {
  // The loader is inline on purpose: useApiPage holds it in a ref, so its identity changing
  // on every render is what keeps it out of the fetch effect's dependency list.
  const loadFixture = useMemo(() => getInventoryManagementRows, []);
  // The page is generic over the LEDGER row, not over the API row: the projection from
  // GET /api/v1/inventory to something the table can render happens inside the loader, so
  // `rows` has one type whichever source won and nothing downstream needs a cast to say
  // which shape it is holding.
  const page = useApiPage<InventoryLedgerRow>(
    async (cursor, signal) => {
      const response = await listInventory({ limit: 50, ...(cursor === null ? {} : { cursor }) }, signal);
      return { items: response.items.map((row) => toInventoryLedgerRow(row, 'api')), nextCursor: response.nextCursor };
    },
    loadFixture,
    mode,
  );

  const [filters, setFilters] = useState<InventoryFilters>(initialInventoryFilters);
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set());
  const deferredQuery = useDeferredValue(filters.query);
  const lookup = useInventoryLookup(new URLSearchParams(window.location.search).get('sku') ?? '');

  const source = page.source;
  const rows = page.rows;

  // Filtering is client-side on purpose. The rows are one page of at most 50, and filtering
  // again server-side would need a cursor re-read for every keystroke; the search box is
  // deferred, so the cost is bounded and the behaviour is identical to the fixture's.
  const filteredRows = filterInventoryRows(rows, { ...filters, query: deferredQuery });
  const filtersActive = filters.query.trim() !== '' || filters.product !== 'all' || filters.status !== 'all' || filters.channel !== 'all' || filters.location !== 'all' || filters.quick !== 'all';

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

  const recordLabel = source === 'api' ? 'variant' : 'fixture records';
  // Decided by what the rows actually carry, not by the source label: a price column whose
  // cells all read "Chưa có giá" is worse than no column, and "do we have a price" is a
  // property of the rows rather than of the mode.
  const showPrice = rows.some((row) => row.priceLabel !== undefined);
  const noticeDetail = source === 'api'
    ? 'Bốn số lượng canonical và giá đến từ GET /api/v1/inventory. Barcode, kênh bán và sync state vẫn là fixture — API chưa có những trường đó.'
    : 'Metric, bộ lọc, trạng thái kênh và inventory ledger bên dưới là fixture. Chỉ Snapshot Inspector gọi Go API thật.';

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <InventoryHeader />
      <InventoryAllocationBanner />
      <div className="flex flex-col items-start gap-3 sm:flex-row sm:items-center">
        <MockDataNotice source={source} detail={noticeDetail} className="mb-0 flex-1" />
        {/* Offered only when we KNOW the API failed, not whenever the fixture is on screen:
            a retry button that appears on a screen that never tried the API would invite the
            reader to wait for a live read that was never going to happen. */}
        {source === 'fixture' && page.error ? <Button variant="secondary" size="sm" onClick={page.refresh} loading={page.loading}>Thử lại API</Button> : null}
      </div>
      <InventoryMetricGrid rows={rows} source={source} />
      <InventoryFiltersPanel filters={filters} rows={rows} source={source} onChange={setFilters} />
      <div className="flex flex-wrap items-center justify-between gap-3"><p className="font-body text-body-sm text-graphite"><strong className="text-on-surface">{filteredRows.length}</strong> {recordLabel} phù hợp</p>{filtersActive ? <Button variant="ghost" size="sm" onClick={resetFilters}>Đặt lại bộ lọc</Button> : null}</div>
      {page.loading ? <LoadingState label={source === 'api' ? 'Đang tải inventory từ Go API…' : 'Đang tải inventory ledger mẫu…'} /> : null}
      {/* Only the fixture's own failure is fatal enough for a page-level error block. When the
          API failed and the fixture answered, the fallback is on screen and a full ErrorState
          above it would contradict the numbers below it. And when the API answered, a failed
          retry is not a broken screen — `useApiPage` keeps those two apart for this reason. */}
      {!page.loading && page.fixtureError ? <ErrorState error={page.fixtureError} retry={page.refresh} /> : null}
      {!page.loading && !page.fixtureError && rows.length === 0 ? <EmptyState title="Chưa có SKU trong ledger" detail={source === 'api' ? 'Go API không trả variant nào. Cần chạy `dbtool seed` để nạp catalogue.' : 'Inventory management fixture đang ở trạng thái empty.'} /> : null}
      {!page.loading && !page.fixtureError && rows.length > 0 && filteredRows.length === 0 ? <div className="grid gap-3"><EmptyState title="Không có SKU phù hợp" detail="Thử đổi từ khoá, vị trí hoặc bộ lọc nhanh tồn kho." /><Button variant="secondary" onClick={resetFilters} className="justify-self-start">Đặt lại bộ lọc</Button></div> : null}
      {!page.loading && !page.fixtureError && filteredRows.length > 0 ? (
        <InventoryLedger
          rows={filteredRows}
          totalRows={rows.length}
          source={source}
          hasMore={page.hasMore}
          loadingMore={page.loadingMore}
          loadMoreError={page.loadingMore ? null : page.error}
          onLoadMore={page.loadMore}
          priceLabel={showPrice ? (row) => row.priceLabel ?? '—' : undefined}
          selectedIds={selectedIds}
          onToggle={toggleRow}
          onToggleAll={toggleAll}
          onInspect={inspectSku}
          onOpenDetail={(sku) => navigate(href({ name: 'inventory-detail', id: sku }))}
        />
      ) : null}
      <InventorySnapshotInspector sku={lookup.sku} submittedSku={lookup.submittedSku} state={lookup.state} snapshot={lookup.snapshot} error={lookup.error} onSkuChange={lookup.setSku} onLookup={(sku) => void lookup.lookup(sku)} />
    </section>
  );
}
