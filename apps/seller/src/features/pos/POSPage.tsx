import { useEffect, useMemo, useState } from 'react';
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

export function POSPage({ mode, userId }: { mode: DemoMode; userId: string }) {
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
  const attempt = useSaleAttempt(userId);
  const [cart, setCart] = useState<CartItem[]>(() => attempt.pendingCart ?? []);
  const [sale, setSale] = useState<PosSale | null>(null);
  const [saleError, setSaleError] = useState<unknown>(null);
  const [cartError, setCartError] = useState<string | null>(null);

  // `navigator.onLine` is not proof the API is reachable — it only knows whether the device
  // thinks it has a link. It is used SOLELY to BLOCK: when it says offline the till refuses a
  // new sale up front, and when it says online the sale still only succeeds if the server
  // answers. Never the other way around.
  const [online, setOnline] = useState(() => (typeof navigator === 'undefined' ? true : navigator.onLine !== false));
  useEffect(() => {
    const goOnline = () => setOnline(true);
    const goOffline = () => setOnline(false);
    window.addEventListener('online', goOnline);
    window.addEventListener('offline', goOffline);
    return () => {
      window.removeEventListener('online', goOnline);
      window.removeEventListener('offline', goOffline);
    };
  }, []);

  const source = page.source;
  const products = page.rows;
  // A till may sell only when the shelf it is pricing came from the API (never a fixture) and
  // the device is not reporting itself offline. The definitive guard remains the server
  // confirmation on the order request itself.
  const canSell = source === 'api' && online;
  // The session totals were the prototype's own ("₫ 12.4M" for a shelf of six). With no
  // orders read endpoint feeding them, the cards are withdrawn in API mode rather than left
  // quoting a shift that has not happened.
  const metrics = canSell ? null : { totalSalesDisplay: '—', unitsMoved: '—', inventoryHealth: '—' };

  // The cap comes from the live row, not from the cart entry: between building the cart and
  // pressing F9 another till can sell the same units, and a quantity the backend is about to
  // reject with 409 should never be offered in the first place.
  const cartLocked = ['submitting', 'indeterminate', 'blocked'].includes(attempt.status);
  const cappedCart = useMemo(
    () => (canSell && !cartLocked ? capCartToStock(cart, products) : cart),
    [canSell, cart, cartLocked, products],
  );
  const cartCurrencies = new Set(cappedCart.map((item) => item.currency));
  const mixedCurrency = cartCurrencies.size > 1;
  const cartCurrency = cartCurrencies.size === 1 ? [...cartCurrencies][0]! : '';

  const addProduct = (product: PosProductFixture) => {
    if (cartLocked || product.ats <= 0) return;
    const currency = product.currency ?? 'VND';
    const currentCurrency = cart[0]?.currency;
    if (currentCurrency && currentCurrency !== currency) {
      setCartError(`Không thể thêm ${product.sku}: giỏ đang dùng ${currentCurrency}, sản phẩm này dùng ${currency}. POS không bán một giỏ nhiều loại tiền.`);
      return;
    }
    setCartError(null);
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
        currency,
        qty: 1,
        maxQty: product.ats,
      }];
    });
  };

  const changeQty = (sku: string, qty: number) => {
    if (cartLocked) return;
    setCartError(null);
    setCart((current) => current.map((item) => item.sku === sku ? { ...item, qty: Math.max(1, Math.min(qty, item.maxQty)) } : item));
  };

  const clearCart = () => {
    if (cartLocked || !attempt.reset()) return;
    setCart([]);
    setSale(null);
    setSaleError(null);
    setCartError(null);
  };

  const confirmSale = async () => {
    if (!canSell || cappedCart.length === 0 || attempt.submitting || attempt.status === 'blocked') return;
    if (mixedCurrency) {
      setCartError('Giỏ hàng có nhiều loại tiền. Hãy tách thành các giao dịch riêng trước khi xác nhận.');
      return;
    }
    setCartError(null);
    const outcome = await attempt.submit(cappedCart);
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
    if (cartLocked) return;
    setCart((current) => current.map((item) => item.sku === 'SHOE-001-BLK-42' ? { ...item, qty: Math.min(item.qty, 1), maxQty: 1 } : item));
    setSimMode('normal');
  };

  const noticeDetail = canSell
    ? 'Danh mục, giá và available_to_sell đến từ GET /api/v1/inventory. Giỏ hàng gửi thật qua POST /api/v1/orders — tồn kho chỉ giảm sau khi Go API commit.'
    : online
      ? 'POS terminal đang chạy typed fixtures. Giỏ hàng chỉ là local UI state và KHÔNG bán được — cần Go API ở chế độ development để nút xác nhận hoạt động.'
      : 'Thiết bị đang mất kết nối. POS chỉ bán khi kết nối được tới Go API và server xác nhận giao dịch, nên nút xác nhận bị khóa cho tới khi có mạng trở lại.';

  return (
    <section className="mx-auto flex w-full max-w-[1280px] flex-col gap-6 py-8">
      <POSHeader />
      {!online ? (
        <div role="alert" className="rounded-card border border-outline-variant/60 bg-error-container p-4 font-body text-body-sm text-on-error-container">
          <strong className="block font-display text-base">Mất kết nối mạng.</strong>
          POS chỉ bán khi giao dịch tới được Go API và server xác nhận. Không có đơn nào được tạo khi đang offline; kết nối lại rồi bán tiếp bằng đúng giao dịch đang chờ.
        </div>
      ) : null}
      <MockDataNotice source={source} className="mb-0" detail={noticeDetail} />
      {page.loading ? <LoadingState label="Đang tải danh mục POS từ Go API…" /> : null}
      {!page.loading && page.fixtureError ? <ErrorState error={page.fixtureError} retry={page.refresh} /> : null}
      {!page.loading && !page.fixtureError && products.length === 0 ? <EmptyState title="Chưa có dữ liệu POS" detail={source === 'api' ? 'Go API không trả variant nào. Cần chạy `dbtool seed` để nạp catalogue.' : 'POS fixture đang ở trạng thái empty.'} /> : null}
      {!page.loading && !page.fixtureError && products.length > 0 ? (
        <>
          <SimulatorSwitcher mode={simMode} onModeChange={setSimMode} onResolveConflict={resolveConflict} canSell={canSell} />
          <div className="grid gap-6 lg:grid-cols-12">
            <div className="lg:col-span-7"><ProductCatalogPanel products={products} metrics={metrics} onAdd={addProduct} interactionDisabled={cartLocked} /></div>
            <div className="lg:col-span-5">
              <CurrentSalePanel
                items={cappedCart}
                currency={cartCurrency}
                canSell={canSell}
                submitting={attempt.submitting}
                sale={sale}
                saleError={saleError}
                attemptStatus={attempt.status}
                pendingReference={attempt.reference}
                blockedReason={attempt.blockedReason}
                cartLocked={cartLocked}
                cartError={cartError}
                onQtyChange={changeQty}
                onConfirm={() => void confirmSale()}
                onRemove={(sku) => {
                  if (cartLocked) return;
                  setCartError(null);
                  setCart((current) => current.filter((item) => item.sku !== sku));
                }}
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
