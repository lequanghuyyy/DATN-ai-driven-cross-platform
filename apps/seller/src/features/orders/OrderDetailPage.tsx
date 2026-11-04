import { useMemo, useState } from 'react';
import { navigate } from '../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { getOrder as getOrderFromApi, type Order as ApiOrder } from '../../api/orders';
import { getOrder, type DemoMode } from '../../mocks/mock-api';
import { useRealtimeRefresh } from '../realtime/RealtimeProvider';
import { useApiPage } from '../shared/useApiPage';
import { OrderDetailPanel } from './components/OrderDetailPanel';
import { OrderApiDetailPanel } from './components/OrderApiDetailPanel';
import { OrderApiLifecycleActions } from './components/OrderApiLifecycleActions';
import { OrderApiHistory } from './components/OrderApiHistory';
import { OrderApiPaymentAction } from './components/OrderApiPaymentAction';
import { OrderApiReturns } from './components/OrderApiReturns';
import { ShopifyFulfillmentPanel } from './components/ShopifyFulfillmentPanel';
import { EbayFulfillmentPanel } from './components/EbayFulfillmentPanel';
import { toOrderApiRow } from './order.api';
import type { Order } from './order.types';
import { CopyButton } from './components/CopyButton';

export function OrderDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const loadFixture = useMemo(() => getOrder, []);
  // A single-record page, so it reads through the same hook as every list rather than its own
  // fetch: the source badge then comes from ONE field and cannot disagree with the numbers.
  const page = useApiPage<ReturnType<typeof toOrderApiRow>, Order>(
    async (_cursor, signal) => {
      const order: ApiOrder = await getOrderFromApi(id, signal);
      return { items: [toOrderApiRow(order)], nextCursor: null };
    },
    (currentMode) => loadFixture(id, currentMode).then((order) => (order ? [order] : [])),
    mode,
  );

  useRealtimeRefresh(['orders'], page.revalidate, {
    match: (change) => !change.orderId || change.orderId === id,
    pollWhileDegradedMs: 15_000,
  });

  const isApi = page.source === 'api';
  const row = isApi ? (page.rows[0] as ReturnType<typeof toOrderApiRow> | undefined) : undefined;
  const fixtureOrder = isApi ? undefined : (page.rows[0] as Order | undefined);
  // A rejected lookup and an empty result are different answers. `useApiPage` records the
  // error and leaves the rows empty, so an unknown order id renders the empty state below
  // rather than a screen that looks like a broken connection.
  const [transitionError, setTransitionError] = useState<unknown>(null);
  const [refreshed, setRefreshed] = useState(0);

  return <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-6 py-7 sm:gap-7 sm:py-8">
    <header className="relative rounded-lg border border-metric-ink bg-channel-paper p-5 shadow-metric sm:p-7">
      <span aria-hidden="true" className="absolute inset-y-0 left-0 w-1 rounded-l-lg bg-channel-accent" />
      <Button variant="ghost" onClick={() => navigate('/orders')} className="mb-3 justify-self-start self-start">← Đơn hàng</Button>
      <p className="mb-1 font-body text-caption font-bold uppercase tracking-[0.14em] text-channel-accent">Đơn hàng · Chi tiết</p>
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="break-all font-display text-[clamp(2rem,4vw,3rem)] font-bold leading-[1.05] tracking-[-0.035em] text-on-surface">{row?.reference ?? fixtureOrder?.reference ?? 'Chi tiết đơn hàng'}</h1>
        {row?.reference ? <CopyButton text={row.reference} label="Sao chép mã đơn hàng" className="size-8" /> : null}
      </div>
      <p className="mt-3 font-body text-body-sm leading-6 text-graphite">Thông tin đầy đủ của đơn hàng.</p>
    </header>
    {page.loading ? <LoadingState /> : null}
    {!page.loading && page.fixtureError ? <ErrorState error={page.fixtureError} retry={page.refresh} /> : null}
    {!page.loading && !page.fixtureError && !isApi && !fixtureOrder ? <EmptyState title="Không tìm thấy đơn" detail="Không có đơn này trong dữ liệu mẫu." /> : null}
    {!page.loading && !page.fixtureError && isApi && !row ? <EmptyState title="Không tìm thấy đơn" detail="Không có đơn hàng với mã này. Kiểm tra lại đường dẫn." /> : null}
    {row ? (
      <>
        <OrderApiDetailPanel order={row} />
        <div className="grid items-start gap-5 lg:grid-cols-2" aria-label="Thao tác và lịch sử đơn hàng">
          {row.channelCode === 'shopify' ? <ShopifyFulfillmentPanel orderId={row.id} /> : null}
          {row.channelCode === 'ebay' && row.channelId && row.externalId ? <EbayFulfillmentPanel channelId={row.channelId} externalOrderId={row.externalId} externalLines={row.externalLines ?? []} coreStatus={row.status} /> : null}
          <OrderApiPaymentAction order={row} onApplied={() => { void page.revalidate(); setRefreshed((value) => value + 1); }} onError={setTransitionError} />
          <OrderApiLifecycleActions
            order={row}
            onApplied={() => { setTransitionError(null); setRefreshed((value) => value + 1); page.refresh(); }}
            onError={setTransitionError}
          />
          <OrderApiHistory orderId={row.id} />
          <OrderApiReturns orderId={row.id} orderStatus={row.status} />
        </div>
        {transitionError ? <ErrorState error={transitionError} retry={() => page.refresh()} /> : null}
        {refreshed > 0 ? <p className="font-body text-caption text-graphite">Đã tải lại sau khi chuyển trạng thái ({refreshed} lần).</p> : null}
      </>
    ) : null}
    {fixtureOrder ? <OrderDetailPanel order={fixtureOrder} showAudit /> : null}
  </section>;
}
