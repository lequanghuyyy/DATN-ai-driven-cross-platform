import { useDeferredValue, useState } from 'react';
import { href, navigate } from '../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { Button } from '../../components/ui/Button';
import { getProducts, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { InventoryGuardBanner } from './components/InventoryGuardBanner';
import { ProductFiltersPanel } from './components/ProductFiltersPanel';
import { ProductGrid } from './components/ProductGrid';
import { ProductMetricGrid } from './components/ProductMetricGrid';
import { ProductTable } from './components/ProductTable';
import { ProductToolbar, type ProductViewMode } from './components/ProductToolbar';
import { ProductsHeader } from './components/ProductsHeader';
import type { ProductFilters } from './product.types';
import { filterProducts } from './product.utils';

const initialFilters: ProductFilters = { query: '', category: 'all', status: 'all', channel: 'all', inventory: 'all' };

export function ProductsPage({ mode }: { mode: DemoMode }) {
  const { value, error, loading, refresh } = useMockData(getProducts, mode);
  const [filters, setFilters] = useState<ProductFilters>(initialFilters);
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set());
  const [viewMode, setViewMode] = useState<ProductViewMode>('table');
  const deferredQuery = useDeferredValue(filters.query);
  const products = value ?? [];
  const filtered = filterProducts(products, { ...filters, query: deferredQuery });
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
      const allVisibleSelected = filtered.length > 0 && filtered.every((product) => next.has(product.id));
      for (const product of filtered) {
        if (allVisibleSelected) next.delete(product.id);
        else next.add(product.id);
      }
      return next;
    });
  };

  const resetFilters = () => {
    setFilters(initialFilters);
    setSelectedIds(new Set());
  };

  const openProduct = (id: string) => navigate(href({ name: 'product-detail', id }));

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <ProductsHeader />
      <MockDataNotice />
      <ProductMetricGrid />
      <ProductFiltersPanel filters={filters} onChange={setFilters} />
      <ProductToolbar
        resultCount={filtered.length}
        totalCount={products.length}
        selectedCount={selectedIds.size}
        filtersActive={filtersActive}
        viewMode={viewMode}
        onReset={resetFilters}
        onViewModeChange={setViewMode}
      />
      {loading ? <LoadingState label="Đang tải catalog mẫu…" /> : null}
      {!loading && error ? <ErrorState error={error} retry={refresh} /> : null}
      {!loading && !error && filtered.length === 0 ? (
        <div className="grid gap-3">
          <EmptyState title="Không có sản phẩm phù hợp" detail="Thử đổi từ khóa hoặc đặt lại bộ lọc catalog." />
          <Button variant="secondary" onClick={resetFilters} className="justify-self-start">Đặt lại bộ lọc</Button>
        </div>
      ) : null}
      {!loading && !error && filtered.length > 0 && viewMode === 'table' ? (
        <>
          <div className="hidden lg:block"><ProductTable products={filtered} selectedIds={selectedIds} onToggle={toggleProduct} onToggleAll={toggleAllVisible} onOpen={openProduct} /></div>
          <div className="lg:hidden"><ProductGrid products={filtered} selectedIds={selectedIds} onToggle={toggleProduct} onOpen={openProduct} /></div>
        </>
      ) : null}
      {!loading && !error && filtered.length > 0 && viewMode === 'grid' ? <ProductGrid products={filtered} selectedIds={selectedIds} onToggle={toggleProduct} onOpen={openProduct} /> : null}
      <InventoryGuardBanner />
    </section>
  );
}
