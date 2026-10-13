import { useMemo, useState } from 'react';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { getOrder as getOrderFromApi, type Order as ApiOrder } from '../../api/orders';
import { getOrder, type DemoMode } from '../../mocks/mock-api';
import { useApiPage } from '../shared/useApiPage';
import { OrderDetailPanel } from './components/OrderDetailPanel';
import { OrderApiDetailPanel } from './components/OrderApiDetailPanel';
import { OrderApiLifecycleActions } from './components/OrderApiLifecycleActions';
import { toOrderApiRow } from './order.api';
import type { Order } from './order.types';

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

  const isApi = page.source === 'api';
  const row = isApi ? (page.rows[0] as ReturnType<typeof toOrderApiRow> | undefined) : undefined;
  const fixtureOrder = isApi ? undefined : (page.rows[0] as Order | undefined);
  // A rejected lookup and an empty result are different answers. `useApiPage` records the
  // error and leaves the rows empty, so an unknown order id renders the empty state below
  // rather than a screen that looks like a broken connection.
  const [transitionError, setTransitionError] = useState<unknown>(null);
  const [refreshed, setRefreshed] = useState(0);

  return <section className="mx-auto flex w-full max-w-[920px] flex-col gap-6 py-8">
    <Button variant="ghost" onClick={() => navigate('/orders')} className="justify-self-start self-start">← Đơn hàng</Button>
    <div>
      <span className="font-body text-caption font-semibold uppercase tracking-[0.16em] text-graphite">Operations / order detail</span>
      <h1 className="mt-2 font-display text-[clamp(2rem,5vw,3rem)] font-bold tracking-tight text-on-surface">{row?.reference ?? fixtureOrder?.reference ?? 'Chi tiết đơn hàng'}</h1>
      <p className="mt-2 font-body text-body-sm text-graphite">Read-only order dossier dùng chung với preview trong order ledger.</p>
    </div>
    <MockDataNotice
      source={page.source}
      detail={isApi
        ? 'Đơn, dòng hàng và tổng tiền đến từ GET /api/v1/orders/{orderId}. Lịch sử trạng thái chưa có API nên không được vẽ.'
        : 'Order aggregate, lifecycle và audit đang là fixture; không có mutation nào được gửi tới reservation runtime.'}
      className="mb-0"
    />
    {page.loading ? <LoadingState /> : null}
    {!page.loading && page.fixtureError ? <ErrorState error={page.fixtureError} retry={page.refresh} /> : null}
    {!page.loading && !page.fixtureError && !isApi && !fixtureOrder ? <EmptyState title="Không tìm thấy đơn" detail="Dữ liệu mẫu không có đơn được yêu cầu." /> : null}
    {!page.loading && !page.fixtureError && isApi && !row ? <EmptyState title="Không tìm thấy đơn" detail="Go API không có đơn với id này. Kiểm tra lại đường dẫn hoặc id đã nhập." /> : null}
    {row ? (
      <>
        <OrderApiDetailPanel order={row} />
        <OrderApiLifecycleActions
          order={row}
          onApplied={() => { setTransitionError(null); setRefreshed((value) => value + 1); page.refresh(); }}
          onError={setTransitionError}
        />
        {transitionError ? <ErrorState error={transitionError} retry={() => page.refresh()} /> : null}
        {refreshed > 0 ? <p className="font-body text-caption text-graphite">Đã tải lại sau khi chuyển trạng thái ({refreshed} lần).</p> : null}
      </>
    ) : null}
    {fixtureOrder ? <OrderDetailPanel order={fixtureOrder} showAudit /> : null}
  </section>;
}
