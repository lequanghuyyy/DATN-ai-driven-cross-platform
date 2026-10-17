import { useDeferredValue, useMemo, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { Button } from '../../components/ui/Button';
import { listProducts } from '../../api/products';
import { getProducts, type DemoMode } from '../../mocks/mock-api';
import { useApiPage } from '../shared/useApiPage';
import { InventoryGuardBanner } from './components/InventoryGuardBanner';
import { ProductApiTable } from './components/ProductApiTable';
import { ProductFiltersPanel } from './components/ProductFiltersPanel';
import { ProductGrid } from './components/ProductGrid';
import { ProductMetricGrid } from './components/ProductMetricGrid';
import { ProductTable } from './components/ProductTable';
import { ProductToolbar, type ProductViewMode } from './components/ProductToolbar';
import { ProductsHeader } from './components/ProductsHeader';
import { filterProductApiRows, toProductApiRow, type ProductApiRow } from './product.api';
import type { ProductCatalogItem, ProductFilters } from './product.types';
import { filterProducts } from './product.utils';

const initialFilters: ProductFilters = { query: '', category: 'all', status: 'all', channel: 'all', inventory: 'all' };

export function ProductsPage({ mode }: { mode: DemoMode }) {
  // Two row shapes on one screen, and the source decides which is live. `useApiPage` is
  // generic over the RENDERED row so the projection happens inside the loader; the fixture
  // loader returns the prototype's own shape, and the two are never mixed in one array.
  const loadFixture = useMemo(() => getProducts, []);
  const apiPage = useApiPage<ProductApiRow, ProductCatalogItem>(
    async (cursor, signal) => {
      const response = await listProducts({ limit: 50, ...(cursor === null ? {} : { cursor }) }, signal);
      return { items: response.items.map(toProductApiRow), nextCursor: response.nextCursor };
    },
    loadFixture,
    mode,
  );

  const [filters, setFilters] = useState<ProductFilters>(initialFilters);
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set());
  const [viewMode, setViewMode] = useState<ProductViewMode>('table');
  const deferredQuery = useDeferredValue(filters.query);

  const source = apiPage.source;
  const isApi = source === 'api';

  // One filter call for whichever source is on screen. Both take the same ProductFilters, and
  // the API one ignores `channel`/`inventory` because ProductSummary carries neither — so
  // reaching them cannot narrow the live list, and the panel does not offer them.
  //
  // The two casts below are guarded by `isApi`, which is set from the SAME `source` that
  // decided which loader produced these rows, so neither can be reached with rows of the
  // other shape. TypeScript cannot see that link, and a runtime check would cost more than
  // the comment is worth.
  const filteredProducts = useMemo(
    () => (isApi ? [] : filterProducts(apiPage.rows as ProductCatalogItem[], { ...filters, query: deferredQuery })),
    [apiPage.rows, deferredQuery, filters, isApi],
  );
  const filteredApiRows = useMemo(
    () => (isApi ? filterProductApiRows(apiPage.rows as ProductApiRow[], { ...filters, query: deferredQuery }) : []),
    [apiPage.rows, deferredQuery, filters, isApi],
  );
  const rowCount = filteredProducts.length + filteredApiRows.length;
  const filtersActive = Object.entries(filters).some(([key, value]) => key === 'query' ? value.trim() !== '' : value !== 'all');

  const toggleProduct = (id: string) => {
    setSelectedIds((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const toggleAllVisible = () => {
    setSelectedIds((current) => {
      const next = new Set(current);
      const visibleIds = isApi ? filteredApiRows.map((row) => row.id) : filteredProducts.map((product) => product.id);
      const allVisibleSelected = visibleIds.length > 0 && visibleIds.every((id) => next.has(id));
      for (const id of visibleIds) {
        if (allVisibleSelected) next.delete(id);
        else next.add(id);
      }
      return next;
    });
  };

  const resetFilters = () => {
    setFilters(initialFilters);
    setSelectedIds(new Set());
  };

  const openProduct = (id: string) => navigate(href({ name: 'product-detail', id }));

  const noticeDetail = isApi
    ? 'Tên, master SKU, số variant và bốn số tồn kho đến từ GET /api/v1/products — bốn số đó cộng bằng SQL trên toàn bộ variant. Màn chi tiết vẫn đọc fixture.'
    : 'Catalog, metric, bộ lọc và trạng thái kênh bên dưới là fixture. Chỉ Snapshot Inspector ở màn Inventory gọi Go API thật.';

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <ProductsHeader />
      <div className="flex flex-col items-start gap-3 sm:flex-row sm:items-center">
        <MockDataNotice source={source} detail={noticeDetail} className="mb-0 flex-1" />
        {/* Offered only when we KNOW the API failed — see InventoryPage for the reasoning. */}
        {source === 'fixture' && apiPage.error ? <Button variant="secondary" size="sm" onClick={apiPage.refresh} loading={apiPage.loading}>Thử lại API</Button> : null}
      </div>
      <ProductMetricGrid rows={isApi ? filteredApiRows : []} source={source} />
      <ProductFiltersPanel filters={filters} onChange={setFilters} rows={isApi ? filteredApiRows : undefined} source={source} />
      <ProductToolbar
        resultCount={rowCount}
        totalCount={apiPage.rows.length}
        selectedCount={selectedIds.size}
        filtersActive={filtersActive}
        viewMode={viewMode}
        fixtureOnly={source === 'fixture'}
        hideViewToggle={isApi}
        onReset={resetFilters}
        onViewModeChange={setViewMode}
      />
      {apiPage.loading ? <LoadingState label={source === 'api' ? 'Đang tải catalog từ Go API…' : 'Đang tải catalog mẫu…'} /> : null}
      {/* Only the fixture's own failure is fatal: when the API failed and the fixture
          answered, an ErrorState above the fallback would contradict the rows below it. */}
      {!apiPage.loading && apiPage.fixtureError ? <ErrorState error={apiPage.fixtureError} retry={apiPage.refresh} /> : null}
      {!apiPage.loading && !apiPage.fixtureError && apiPage.rows.length === 0 ? (
        <EmptyState title="Chưa có sản phẩm trong catalogue" detail={source === 'api' ? 'Go API không trả sản phẩm nào. Cần chạy `dbtool seed` để nạp catalogue.' : 'Catalog fixture đang ở trạng thái empty.'} />
      ) : null}
      {!apiPage.loading && !apiPage.fixtureError && apiPage.rows.length > 0 && rowCount === 0 ? (
        <div className="grid gap-3">
          <EmptyState title="Không có sản phẩm phù hợp" detail="Thử đổi từ khóa hoặc đặt lại bộ lọc catalog." />
          <Button variant="secondary" onClick={resetFilters} className="justify-self-start">Đặt lại bộ lọc</Button>
        </div>
      ) : null}
      {!apiPage.loading && !apiPage.fixtureError && isApi && filteredApiRows.length > 0 ? (
        <ProductApiTable
          rows={filteredApiRows}
          totalRows={apiPage.rows.length}
          selectedIds={selectedIds}
          onToggle={toggleProduct}
          onToggleAll={toggleAllVisible}
          onOpen={openProduct}
          hasMore={apiPage.hasMore}
          loadingMore={apiPage.loadingMore}
          loadMoreError={apiPage.loadingMore ? null : apiPage.error}
          onLoadMore={apiPage.loadMore}
        />
      ) : null}
      {!apiPage.loading && !apiPage.fixtureError && !isApi && filteredProducts.length > 0 && viewMode === 'table' ? (
        <>
          <div className="hidden lg:block"><ProductTable products={filteredProducts} selectedIds={selectedIds} onToggle={toggleProduct} onToggleAll={toggleAllVisible} onOpen={openProduct} /></div>
          <div className="lg:hidden"><ProductGrid products={filteredProducts} selectedIds={selectedIds} onToggle={toggleProduct} onOpen={openProduct} /></div>
        </>
      ) : null}
      {!apiPage.loading && !apiPage.fixtureError && !isApi && filteredProducts.length > 0 && viewMode === 'grid' ? <ProductGrid products={filteredProducts} selectedIds={selectedIds} onToggle={toggleProduct} onOpen={openProduct} /> : null}
      <InventoryGuardBanner />
    </section>
  );
}