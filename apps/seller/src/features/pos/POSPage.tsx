import { useMemo, useState } from 'react';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { Button } from '../../components/ui/Button';
import { listInventory } from '../../api/inventory';
import { getPosFixture, type DemoMode } from '../../mocks/mock-api';
import { useApiPage } from '../shared/useApiPage';
import type { CartItem, PosProductFixture, PosSale, PosSimMode } from './pos.types';
import { capCartToStock, toPosProducts } from './pos.api';
import { useSaleAttempt } from './useSaleAttempt';
import { CurrentSalePanel } from './components/CurrentSalePanel';
import { POSHeader } from './components/POSHeader';
import { ProductCatalogPanel } from './components/ProductCatalogPanel';
import { SimulatorSwitcher } from './components/SimulatorSwitcher';

export function POSPage({ mode }: { mode: DemoMode }) {
  // The till reads the variant list rather than the catalogue: one request returns the
  // canonical SKU the order endpoint takes, the price, the currency and all four stock
  // numbers. GET /api/v1/products would cost one request per product and still have no
  // price.
  const loadFixture = useMemo(() => async (demoMode: DemoMode) => (await getPosFixture(demoMode))?.products ?? [], []);
  const page = useApiPage<PosProductFixture>(
    async (cursor, signal) => {
      const response = await listInventory({ limit: 100, ...(cursor === null ? {} : { cursor }) }, signal);
      // Projected here rather than after the fact so `rows` has one type whichever source
      // won, and so the fixture's rows and the API's rows are genuinely interchangeable to
      // everything downstream.
      return { items: toPosProducts(response.items), nextCursor: response.nextCursor };
    },
    loadFixture,
    mode,
  );

  const [simMode, setSimMode] = useState<PosSimMode>('normal');
  const [cart, setCart] = useState<CartItem[]>([]);
  const [sale, setSale] = useState<PosSale | null>(null);
  const [saleError, setSaleError] = useState<unknown>(null);
  const { submit, submitting, reset } = useSaleAttempt();

  const source = page.source;
  const products = page.rows;
  const canSell = source === 'api';
  // The session totals were the prototype's own ("₫ 12.4M" for a shelf of six). With no
  // orders read endpoint feeding them, the cards are withdrawn in API mode rather than left
  // quoting a shift that has not happened.
  const metrics = canSell ? null : { totalSalesDisplay: '—', unitsMoved: '—', inventoryHealth: '—' };

  // The cap comes from the live row, not from the cart entry: between building the cart and
  // pressing F9 another till can sell the same units, and a quantity the backend is about to
  // reject with 409 should never be offered in the first place.
  const cappedCart = useMemo(() => (canSell ? capCartToStock(cart, products) : cart), [canSell, cart, products]);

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

  const clearCart = () => {
    setCart([]);
    setSale(null);
    setSaleError(null);
    // A new basket is a new sale: the old key must not survive into it, or the first F9 of
    // the next customer would replay the previous customer's order.
    reset();
  };

  const confirmSale = async () => {
    if (!canSell || cappedCart.length === 0 || submitting) return;
    const outcome = await submit(cappedCart);
    if (outcome.kind === 'sold' && outcome.sale) {
      setSale(outcome.sale);
      setSaleError(null);
      setCart([]);
      // The stock the buyer just took is gone. Re-reading is what stops the next customer
      // from being offered units that are already sold.
      page.refresh();
      return;
    }
    setSale(null);
    setSaleError(outcome.error ?? new Error('Không xác định được kết quả giao dịch.'));
  };

  const resolveConflict = () => {
    setCart((current) => current.map((item) => item.sku === 'SHOE-001-BLK-42' ? { ...item, qty: Math.min(item.qty, 1), maxQty: 1 } : item));
    setSimMode('normal');
  };

  const noticeDetail = canSell
    ? 'Danh mục, giá và available_to_sell đến từ GET /api/v1/inventory. Giỏ hàng gửi thật qua POST /api/v1/orders — tồn kho chỉ giảm sau khi Go API commit.'
    : 'POS terminal đang chạy typed fixtures. Giỏ hàng chỉ là local UI state và KHÔNG bán được — cần Go API ở chế độ development để nút xác nhận hoạt động.';

  return (
    <section className="mx-auto flex w-full max-w-[1280px] flex-col gap-6 py-8">
      <POSHeader />
      <MockDataNotice source={source} className="mb-0" detail={noticeDetail} />
      {page.loading ? <LoadingState label="Đang tải danh mục POS từ Go API…" /> : null}
      {!page.loading && page.fixtureError ? <ErrorState error={page.fixtureError} retry={page.refresh} /> : null}
      {!page.loading && !page.fixtureError && products.length === 0 ? <EmptyState title="Chưa có dữ liệu POS" detail={source === 'api' ? 'Go API không trả variant nào. Cần chạy `dbtool seed` để nạp catalogue.' : 'POS fixture đang ở trạng thái empty.'} /> : null}
      {!page.loading && !page.fixtureError && products.length > 0 ? (
        <>
          <SimulatorSwitcher mode={simMode} onModeChange={setSimMode} onResolveConflict={resolveConflict} canSell={canSell} />
          <div className="grid gap-6 lg:grid-cols-12">
            <div className="lg:col-span-7"><ProductCatalogPanel products={products} metrics={metrics} onAdd={addProduct} /></div>
            <div className="lg:col-span-5">
              <CurrentSalePanel
                items={cappedCart}
                currency={products[0]?.currency ?? 'VND'}
                canSell={canSell}
                submitting={submitting}
                sale={sale}
                saleError={saleError}
                onQtyChange={changeQty}
                onConfirm={() => void confirmSale()}
                onRemove={(sku) => setCart((current) => current.filter((item) => item.sku !== sku))}
                onClear={clearCart}
              />
            </div>
          </div>
          <footer className="flex flex-col gap-4 rounded-card bg-carbon p-5 text-pure-white sm:flex-row sm:items-center sm:justify-between">
            <div>
              <p className="font-body text-caption font-bold uppercase tracking-[0.12em] text-pure-white/45">Runtime boundary</p>
              <p className="mt-2 max-w-3xl font-body text-body-sm leading-6 text-pure-white/65">
                {canSell
                  ? 'Đơn hàng đi qua POST /api/v1/orders: giữ chỗ và chốt bán trong một transaction, khoá balance theo variant_id tăng dần. Vẫn chưa có payment gateway, máy in fiscal, SSE hay outbox.'
                  : 'Không có payment gateway, order transaction API hay fiscal printer API được triển khai cho màn này. Cart và simulator chỉ là local UI state.'}
              </p>
            </div>
            <Button disabled variant="secondary">Xem trong Đơn hàng</Button>
          </footer>
        </>
      ) : null}
    </section>
  );
}