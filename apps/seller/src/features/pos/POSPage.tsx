import { useState } from 'react';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { Button } from '../../components/ui/Button';
import { getPosFixture, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import type { CartItem, PosProductFixture, PosSimMode } from './pos.types';
import { CurrentSalePanel } from './components/CurrentSalePanel';
import { POSHeader } from './components/POSHeader';
import { ProductCatalogPanel } from './components/ProductCatalogPanel';
import { SimulatorSwitcher } from './components/SimulatorSwitcher';

export function POSPage({ mode }: { mode: DemoMode }) {
  const { value: fixture, error, loading, refresh } = useMockData(getPosFixture, mode);
  const [simMode, setSimMode] = useState<PosSimMode>('normal');
  const [cart, setCart] = useState<CartItem[]>([]);

  const addProduct = (product: PosProductFixture) => {
    if (product.ats <= 0) return;
    setCart((current) => {
      const existing = current.find((item) => item.sku === product.sku);
      if (existing) {
        return current.map((item) => item.sku === product.sku ? { ...item, qty: Math.min(item.qty + 1, item.maxQty) } : item);
      }
      return [...current, {
        sku: product.sku,
        name: product.name,
        variant: product.variant,
        unitPrice: product.priceValue,
        qty: 1,
        maxQty: product.ats,
      }];
    });
  };

  const changeQty = (sku: string, qty: number) => {
    setCart((current) => current.map((item) => item.sku === sku ? { ...item, qty: Math.max(1, Math.min(qty, item.maxQty)) } : item));
  };

  const resolveConflict = () => {
    setCart((current) => current.map((item) => item.sku === 'SHOE-001-BLK-42' ? { ...item, qty: Math.min(item.qty, 1), maxQty: 1 } : item));
    setSimMode('normal');
  };

  return (
    <section className="mx-auto flex w-full max-w-[1280px] flex-col gap-6 py-8">
      <POSHeader />
      <MockDataNotice className="mb-0" detail="POS terminal dùng typed fixtures. Không có payment gateway, order transaction API, fiscal printer API, SSE hoặc optimistic inventory update runtime." />
      {loading ? <LoadingState label="Đang tải fixture POS terminal…" /> : null}
      {!loading && error ? <ErrorState error={error} retry={refresh} /> : null}
      {!loading && !error && !fixture ? <EmptyState title="Chưa có dữ liệu POS" detail="Không có POS fixture trong chế độ hiện tại." /> : null}
      {!loading && !error && fixture ? (
        <>
          <SimulatorSwitcher mode={simMode} onModeChange={setSimMode} onResolveConflict={resolveConflict} />
          <div className="grid gap-6 lg:grid-cols-12">
            <div className="lg:col-span-7"><ProductCatalogPanel products={fixture.products} metrics={fixture.sessionMetrics} onAdd={addProduct} /></div>
            <div className="lg:col-span-5">
              <CurrentSalePanel
                items={cart}
                onQtyChange={changeQty}
                onRemove={(sku) => setCart((current) => current.filter((item) => item.sku !== sku))}
                onClear={() => setCart([])}
              />
            </div>
          </div>
          <footer className="flex flex-col gap-4 rounded-card bg-carbon p-5 text-pure-white sm:flex-row sm:items-center sm:justify-between">
            <div>
              <p className="font-body text-caption font-bold uppercase tracking-[0.12em] text-pure-white/45">Runtime boundary</p>
              <p className="mt-2 max-w-3xl font-body text-body-sm leading-6 text-pure-white/65">Không có payment gateway, order transaction API hay fiscal printer API được triển khai cho màn này. Cart và simulator chỉ là local UI state.</p>
            </div>
            <Button disabled variant="secondary">Xem trong Đơn hàng</Button>
          </footer>
        </>
      ) : null}
    </section>
  );
}
