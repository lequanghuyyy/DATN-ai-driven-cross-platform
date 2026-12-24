import { memo, useCallback, useDeferredValue, useEffect, useMemo, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { listProducts, type ProductQuery, type ProductSummary } from '../../api/products';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { useSuccessToast } from '../../components/ui/SuccessToast';
import { getProducts, type DemoMode } from '../../mocks/mock-api';
import { useApiPage } from '../shared/useApiPage';
import { useSystemSnapshot } from '../shared/useSystemSnapshot';
import { useChannelChanges } from '../shared/useChannelChanges';
import { useRealtimeRefresh } from '../realtime/RealtimeProvider';
import { CreateProductPanel } from './components/CreateProductPanel';
import { InventoryGuardBanner } from './components/InventoryGuardBanner';
import { ProductApiTable } from './components/ProductApiTable';
import { ProductFiltersPanel } from './components/ProductFiltersPanel';
import { ProductGrid } from './components/ProductGrid';
import { ProductImportPanel } from './components/ProductImportPanel';
import { ProductMetricGrid } from './components/ProductMetricGrid';
import { ProductTable } from './components/ProductTable';
import { ProductToolbar, type ProductViewMode } from './components/ProductToolbar';
import { ProductsHeader } from './components/ProductsHeader';
import { downloadProductCsv, walkProductExport, type ProductExportRecord } from './product.export';
import { toProductApiRow, type ProductApiRow } from './product.api';
import type { ProductCatalogItem, ProductFilters } from './product.types';
import { filterProducts } from './product.utils';

const initialFilters: ProductFilters = { query: '', category: 'all', status: 'all', channel: 'all', inventory: 'all' };
const PAGE_SIZE = 20;

function exportRecord(row: ProductApiRow): ProductExportRecord {
  return {
    name: row.name, master_sku: row.masterSku, category: row.category, brand: row.brand, status: row.status,
    variant_count: row.variantCount, on_hand: row.onHand, reserved: row.reserved,
    safety_buffer: row.safetyBuffer, available_to_sell: row.availableToSell,
  };
}

// Connection status changes several times on window focus. Only this listener needs those renders.
function ProductUpdates({ update }: { update: () => void }) {
  useChannelChanges(undefined, update);
  useRealtimeRefresh(['products', 'channels'], update, { pollWhileDegradedMs: 15000 });
  return null;
}

const StableProductTable = memo(ProductApiTable);
const openProduct = (id: string) => navigate(href({ name: 'product-detail', id }));
const emptyFixtures: ProductCatalogItem[] = [];

export const ProductsPage = memo(function ProductsPage({ mode, canManageCatalog = false }: { mode: DemoMode; canManageCatalog?: boolean }) {
  const { showSuccess, successToast } = useSuccessToast();
  const [filters, setFilters] = useState<ProductFilters>(initialFilters);
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set());
  const [viewMode, setViewMode] = useState<ProductViewMode>('table');
  const [showCreate, setShowCreate] = useState(false);
  const [showImport, setShowImport] = useState(false);
  const [showExport, setShowExport] = useState(false);
  const [exporting, setExporting] = useState<'all' | 'filtered' | 'selected' | null>(null);
  const [exportError, setExportError] = useState<string | null>(null);
  const [knownCategories, setKnownCategories] = useState<string[]>([]);
  const [pageNumber, setPageNumber] = useState(1);
  const [pendingPage, setPendingPage] = useState<number | null>(null);
  const deferredQuery = useDeferredValue(filters.query.trim());
  const system = useSystemSnapshot();
  const canWrite = canManageCatalog && system.snapshot?.system.catalog_write_available === true;
  const disabledReason = !canManageCatalog
    ? 'Chỉ ADMIN được quản lý danh mục.'
    : system.loading ? 'Đang kiểm tra khả năng ghi catalog.'
      : system.error ? 'Không xác minh được khả năng ghi catalog.'
        : 'Backend không mở catalog write trong môi trường này.';

  const apiQuery = useMemo<Omit<ProductQuery, 'cursor' | 'limit'>>(() => ({
    ...(deferredQuery ? { q: deferredQuery } : {}),
    ...(filters.status !== 'all' && filters.status !== 'under_review' ? { status: filters.status as ProductQuery['status'] } : {}),
    ...(filters.category !== 'all' ? { category: filters.category } : {}),
  }), [deferredQuery, filters.category, filters.status]);
  const requestKey = JSON.stringify(apiQuery);
  const loadFixture = useMemo(() => getProducts, []);
  const apiPage = useApiPage<ProductApiRow, ProductCatalogItem>(
    async (cursor, signal) => {
      const response = await listProducts({ limit: PAGE_SIZE, ...apiQuery, ...(cursor ? { cursor } : {}) }, signal);
      return { items: response.items.map(toProductApiRow), nextCursor: response.nextCursor };
    },
    loadFixture,
    mode,
    PAGE_SIZE,
    { requestKey, getRowKey: (row) => row.id, pendingUntilResolved: true, fallbackOnError: false,
      revalidateLoadedPages: true, sameRow: (a, b) => {
        if (!('channelCodes' in a) || !('channelCodes' in b)) return a === b;
        return a.channelCodes.length === b.channelCodes.length
          && a.channelCodes.every((code, index) => code === b.channelCodes[index])
          && Object.entries(a).every(([key, value]) => key === 'channelCodes' || Reflect.get(b, key) === value);
      } },
  );
  const isApi = apiPage.source === 'api';
  const updateInBackground = () => {
    if (mode === 'default' && !apiPage.loading && !apiPage.loadingMore && pendingPage === null) {
      apiPage.revalidate();
    }
  };
  const apiRows = isApi ? apiPage.rows as ProductApiRow[] : [];
  const fixtureRows = isApi ? emptyFixtures : filterProducts(apiPage.rows as ProductCatalogItem[], { ...filters, query: deferredQuery });
  const rowCount = isApi ? apiRows.length : fixtureRows.length;
  const totalPages = Math.max(1, Math.ceil(rowCount / PAGE_SIZE));
  const currentPage = Math.min(pageNumber, totalPages);
  const pageStart = (currentPage - 1) * PAGE_SIZE;
  const visibleApiRows = useMemo(() => apiRows.slice(pageStart, pageStart + PAGE_SIZE), [apiRows, pageStart]);
  const visibleFixtureRows = useMemo(() => fixtureRows.slice(pageStart, pageStart + PAGE_SIZE), [fixtureRows, pageStart]);
  const rowsShown = isApi ? visibleApiRows.length : visibleFixtureRows.length;
  const changingPage = apiPage.loadingMore || pendingPage !== null;
  const filtersActive = Object.entries(filters).some(([key, value]) => key === 'query' ? value.trim() !== '' : value !== 'all');

  useEffect(() => {
    if (apiPage.loading) {
      setPageNumber(1);
      setPendingPage(null);
    } else if (pageNumber > totalPages) {
      setPageNumber(totalPages);
    }
  }, [apiPage.loading, pageNumber, totalPages]);

  useEffect(() => {
    if (pendingPage === null || apiPage.loading || apiPage.loadingMore) return;
    if (rowCount > (pendingPage - 1) * PAGE_SIZE) {
      setPageNumber(pendingPage);
      setPendingPage(null);
    } else if (apiPage.hasMore && !apiPage.error) {
      apiPage.loadMore();
    } else {
      setPendingPage(null);
    }
  }, [apiPage.error, apiPage.hasMore, apiPage.loadMore, apiPage.loading, apiPage.loadingMore, pendingPage, rowCount]);

  const changePage = useCallback((target: number) => {
    if (changingPage || target < 1 || target === currentPage) return;
    if (target <= totalPages) setPageNumber(target);
    else if (target === totalPages + 1 && apiPage.hasMore) {
      setPendingPage(target);
      apiPage.loadMore();
    }
  }, [changingPage, currentPage, totalPages, apiPage.hasMore, apiPage.loadMore]);

  useEffect(() => {
    if (!isApi) return;
    setKnownCategories((current) => [...new Set([...current, ...apiRows.map((row) => row.category)])].sort((a, b) => a.localeCompare(b)));
  }, [apiRows, isApi]);

  const changeFilters = (next: ProductFilters) => {
    setFilters(next);
    setSelectedIds(new Set());
    setPageNumber(1);
    setPendingPage(null);
  };
  const refresh = () => { setSelectedIds(new Set()); apiPage.refresh(); };
  const toggleProduct = useCallback((id: string) => setSelectedIds((current) => {
    const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next;
  }), []);
  const toggleAllVisible = useCallback(() => setSelectedIds((current) => {
    const next = new Set(current);
    const ids = isApi ? visibleApiRows.map((row) => row.id) : visibleFixtureRows.map((row) => row.id);
    const remove = ids.length > 0 && ids.every((id) => next.has(id));
    ids.forEach((id) => remove ? next.delete(id) : next.add(id));
    return next;
  }), [isApi, visibleApiRows, visibleFixtureRows]);
  const resetFilters = () => changeFilters(initialFilters);

  const runExport = async (scope: 'all' | 'filtered' | 'selected') => {
    setExporting(scope); setExportError(null);
    try {
      let rows: readonly ProductSummary[] | readonly ProductExportRecord[];
      if (scope === 'selected') rows = apiRows.filter((row) => selectedIds.has(row.id)).map(exportRecord);
      else rows = await walkProductExport(scope === 'filtered' ? apiQuery : {});
      if (rows.length === 0) throw new Error('Không có sản phẩm trong phạm vi xuất.');
      downloadProductCsv(rows, scope);
    } catch (cause) {
      setExportError(cause instanceof Error ? cause.message : 'Không xuất được CSV.');
    } finally {
      setExporting(null);
    }
  };

  const pagination = useMemo(() => <>
    <div className="font-body text-caption text-graphite">
      <p>Đang hiển thị {rowsShown} sản phẩm · {PAGE_SIZE} sản phẩm/trang.</p>
      {apiPage.error && !apiPage.loadingMore ? <p role="alert" className="text-error">Chưa cập nhật được danh sách. Vẫn hiển thị sản phẩm đã tải.</p> : null}
    </div>
    <nav className="flex shrink-0 items-center justify-between gap-3 whitespace-nowrap" aria-label="Phân trang sản phẩm">
      <Button variant="secondary" size="sm" disabled={currentPage <= 1 || changingPage} onClick={() => changePage(currentPage - 1)} aria-label="Trang trước">← Trước</Button>
      <span className="min-w-max font-body text-caption font-semibold text-on-surface" aria-live="polite">Trang {currentPage}{apiPage.hasMore ? ' · còn dữ liệu' : ` / ${totalPages}`}</span>
      <Button variant="secondary" size="sm" disabled={changingPage || (currentPage >= totalPages && !apiPage.hasMore)} loading={changingPage} loadingLabel="Đang tải…" onClick={() => changePage(currentPage + 1)} aria-label="Trang sau">Sau →</Button>
    </nav>
  </>, [rowsShown, apiPage.error, apiPage.loadingMore, apiPage.hasMore, currentPage, totalPages, changingPage, changePage]);

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <ProductUpdates update={updateInBackground} />
      {successToast}
      <ProductsHeader canWrite={canWrite} disabledReason={disabledReason} onAdd={() => setShowCreate(true)} onImport={() => setShowImport(true)} onExport={() => setShowExport((value) => !value)} />
      {!canWrite ? <p className="font-body text-caption text-graphite">{disabledReason}</p> : null}
      {showCreate && canWrite ? <CreateProductPanel onClose={() => setShowCreate(false)} onCreated={() => { showSuccess('Tạo sản phẩm thành công.'); refresh(); }} /> : null}
      {showImport && canWrite ? <ProductImportPanel canWrite={canWrite} disabledReason={disabledReason} onCommitted={refresh} /> : null}
      {showExport ? <section aria-label="Xuất catalog CSV" className="grid gap-3 rounded-card border border-line bg-white p-5"><div><h2 className="font-display font-bold">Phạm vi xuất CSV</h2><p className="font-body text-caption text-graphite">UTF-8 BOM, chỉ gồm các trường public của product summary. “Đang lọc” và “Tất cả” đi hết server pagination.</p></div><div className="flex flex-wrap gap-2"><Button size="sm" variant="secondary" onClick={() => void runExport('filtered')} loading={exporting === 'filtered'}>Xuất đang lọc</Button><Button size="sm" variant="secondary" onClick={() => void runExport('all')} loading={exporting === 'all'}>Xuất tất cả</Button><Button size="sm" variant="secondary" disabled={selectedIds.size === 0 || !isApi} onClick={() => void runExport('selected')} loading={exporting === 'selected'}>Xuất {selectedIds.size} đã chọn</Button></div>{exportError ? <p role="alert" className="text-error">{exportError}</p> : null}</section> : null}
      {apiPage.source === 'fixture' && apiPage.error ? <div className="flex items-center"><Button variant="secondary" size="sm" onClick={apiPage.refresh}>Thử lại</Button></div> : null}
      <ProductMetricGrid rows={apiRows} source={apiPage.source} />
       <ProductFiltersPanel filters={filters} onChange={changeFilters} apiCategories={[...new Set([...knownCategories, ...apiRows.map((row) => row.category)])]} source={apiPage.source} />
      {apiPage.source !== 'pending' ? <ProductToolbar resultCount={rowsShown} totalCount={apiPage.rows.length} selectedCount={selectedIds.size} filtersActive={filtersActive} viewMode={viewMode} fixtureOnly={apiPage.source === 'fixture'} onReset={resetFilters} onViewModeChange={setViewMode} onExportSelected={isApi ? () => void runExport('selected') : undefined} /> : null}
      {apiPage.loading ? <LoadingState label="Đang tải catalog…" /> : null}
      {!apiPage.loading && apiPage.fixtureError ? <ErrorState error={apiPage.fixtureError} retry={apiPage.refresh} /> : null}
      {!apiPage.loading && !apiPage.fixtureError && apiPage.rows.length === 0 ? <EmptyState title="Chưa có sản phẩm trong catalogue" detail={isApi ? 'API không trả sản phẩm nào cho bộ lọc hiện tại.' : 'Catalog fixture đang ở trạng thái empty.'} /> : null}
      {!apiPage.loading && !apiPage.fixtureError && isApi && apiRows.length > 0 ? <StableProductTable rows={visibleApiRows} totalRows={apiRows.length} selectedIds={selectedIds} onToggle={toggleProduct} onToggleAll={toggleAllVisible} onOpen={openProduct} hasMore={apiPage.hasMore} pagination={pagination} viewMode={viewMode} /> : null}
      {!apiPage.loading && !apiPage.fixtureError && !isApi && fixtureRows.length > 0 && viewMode === 'table' ? <><div className="hidden lg:block"><ProductTable products={visibleFixtureRows} selectedIds={selectedIds} onToggle={toggleProduct} onToggleAll={toggleAllVisible} onOpen={(id) => navigate(href({ name: 'product-detail', id }))} /></div><div className="lg:hidden"><ProductGrid products={visibleFixtureRows} selectedIds={selectedIds} onToggle={toggleProduct} onOpen={(id) => navigate(href({ name: 'product-detail', id }))} /></div></> : null}
      {!apiPage.loading && !apiPage.fixtureError && !isApi && fixtureRows.length > 0 && viewMode === 'grid' ? <ProductGrid products={visibleFixtureRows} selectedIds={selectedIds} onToggle={toggleProduct} onOpen={(id) => navigate(href({ name: 'product-detail', id }))} /> : null}
      {!apiPage.loading && !apiPage.fixtureError && !isApi && fixtureRows.length > 0 ? <div className="flex flex-col justify-between gap-3 sm:flex-row sm:items-center">{pagination}</div> : null}
      <InventoryGuardBanner />
    </section>
  );
});
