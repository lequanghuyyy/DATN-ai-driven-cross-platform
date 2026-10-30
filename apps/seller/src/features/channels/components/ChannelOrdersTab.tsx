import { useCallback, useEffect, useRef, useState } from 'react';
import { navigate } from '../../../app/routes';
import { listOrders, type Order } from '../../../api/orders';
import { getEbayOrderFailures, getEbayOrders, retryEbayOrderFailure, type EbayOrder, type EbayOrderFailure, type EbayOrderIngestionSummary } from '../../../api/ebay';
import type { Channel } from '../../../api/channels';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { ShopifyOrderReceiptsPanel } from './ShopifyOrderReceiptsPanel';
import { WooCommerceOrdersPanel } from './WooCommerceOrdersPanel';

const statusView: Record<string, { label: string; tone: 'neutral' | 'success' | 'warning' | 'danger' }> = {
  placed: { label: 'Mới đặt', tone: 'warning' }, confirmed: { label: 'Đã xác nhận', tone: 'success' },
  packed: { label: 'Đã đóng gói', tone: 'neutral' }, shipped: { label: 'Đang giao', tone: 'neutral' },
  delivered: { label: 'Đã giao', tone: 'success' }, cancelled: { label: 'Đã hủy', tone: 'danger' },
};

export function ChannelOrdersTab({ channel, canManage = false }: { channel: Channel; canManage?: boolean }) {
  if (channel.code === 'ebay') return <EbayOrdersView channel={channel} />;
  if (channel.code === 'shopify') return <ShopifyOrderReceiptsPanel channelId={channel.id} />;
  if (channel.code === 'woocommerce') return <WooCommerceOrdersPanel channelId={channel.id} canManage={canManage} />;
  return <CoreChannelOrders channel={channel} />;
}

function CoreChannelOrders({ channel }: { channel: Channel }) {
  const [orders, setOrders] = useState<Order[]>([]);
  const [totalCount, setTotalCount] = useState(0);
  const [statusCounts, setStatusCounts] = useState<Record<string, number>>({});
  const [cursor, setCursor] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const activeRequest = useRef(0);
  const nextController = useRef<AbortController | null>(null);

  const refresh = useCallback(() => {
    const generation = ++activeRequest.current;
    nextController.current?.abort();
    const controller = new AbortController();
    nextController.current = controller;
    setLoading(true);
    setLoadingMore(false);
    setError(null);
    setOrders([]);
    setTotalCount(0);
    setStatusCounts({});
    setCursor(null);
    void listOrders({ limit: 25, channel: channel.code }, controller.signal).then((page) => {
      if (!controller.signal.aborted && generation === activeRequest.current) {
        setOrders(page.items);
        setTotalCount(page.totalCount ?? page.items.length);
        setStatusCounts(page.statusCounts ?? {});
        setCursor(page.nextCursor);
      }
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted && generation === activeRequest.current) setError(cause);
    }).finally(() => { if (!controller.signal.aborted && generation === activeRequest.current) setLoading(false); });
  }, [channel.code, channel.id]);

  useEffect(() => {
    refresh();
    return () => { activeRequest.current += 1; nextController.current?.abort(); };
  }, [refresh]);

  const loadMore = () => {
    if (!cursor || loadingMore) return;
    const generation = activeRequest.current;
    const controller = new AbortController();
    nextController.current?.abort();
    nextController.current = controller;
    setLoadingMore(true);
    void listOrders({ limit: 25, channel: channel.code, cursor }, controller.signal).then((page) => {
      if (controller.signal.aborted || generation !== activeRequest.current) return;
      setOrders((current) => [...current, ...page.items.filter((item) => !current.some((existing) => existing.id === item.id))]);
      setCursor(page.nextCursor);
    }).catch((cause: unknown) => { if (!controller.signal.aborted && generation === activeRequest.current) setError(cause); }).finally(() => { if (!controller.signal.aborted && generation === activeRequest.current) setLoadingMore(false); });
  };

  const cards = [
    { label: 'Đơn nhận được', count: totalCount, icon: 'inbox' },
    { label: 'Mới đặt', count: statusCounts.placed ?? 0, icon: 'fiber_new' },
    { label: 'Đang xử lý', count: (statusCounts.confirmed ?? 0) + (statusCounts.packed ?? 0) + (statusCounts.shipped ?? 0), icon: 'pending_actions' },
    { label: 'Đã giao / đã hủy', count: (statusCounts.delivered ?? 0) + (statusCounts.cancelled ?? 0), icon: 'task_alt' },
  ];

  return <div className="grid min-w-0 gap-4">
    <section className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4" aria-label="Tình hình đơn hàng của kênh">{cards.map((card) => <Card key={card.label} className="grid min-h-24 content-between gap-3 p-4"><div className="flex items-center justify-between text-caption font-semibold uppercase tracking-wider text-graphite"><span>{card.label}</span><span className="material-symbols-outlined text-lg" aria-hidden="true">{card.icon}</span></div><strong className="font-display text-2xl tabular-nums text-on-surface">{loading ? '—' : card.count.toLocaleString('vi-VN')}</strong></Card>)}</section>
    <Card className="grid min-w-0 gap-3 p-5"><header className="flex flex-wrap items-end justify-between gap-2"><div><h2 className="font-display text-lg font-bold text-on-surface">Đơn hàng từ {channel.name}</h2><p className="mt-1 text-caption text-graphite">Lọc theo channel code “{channel.code}” qua Order API hiện có · {orders.length} / {totalCount} đơn đã tải</p></div><Button variant="secondary" size="sm" onClick={refresh} loading={loading}>Làm mới</Button></header>
      {loading ? <LoadingState label="Đang tải đơn hàng của kênh…" /> : null}
      {!loading && error ? <ErrorState error={error} retry={refresh} /> : null}
      {!loading && !error && totalCount === 0 ? <EmptyState title="Chưa có đơn hàng từ kênh này" detail="Order API không có đơn nào khớp channel code của kênh." /> : null}
      {!loading && !error && orders.length ? <>
        <ul className="grid gap-2">{orders.map((order) => {
          const status = statusView[order.status] ?? { label: order.status, tone: 'neutral' as const };
          return <li key={order.id} className="grid min-w-0 gap-3 rounded-control border border-outline-variant/50 p-3 sm:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)_auto_auto] sm:items-center"><div className="min-w-0"><strong className="block break-all text-sm text-on-surface">{order.reference}</strong><span className="mt-1 block break-all text-caption text-graphite">{order.external_id || 'Không có mã ngoài'} · {order.item_count} dòng hàng</span></div><div className="flex flex-wrap items-center gap-2"><StatusBadge tone={status.tone}>{status.label}</StatusBadge><span className="text-caption text-graphite">{order.fulfillment_status}</span></div><time className="text-caption text-graphite">{formatTime(order.placed_at)}</time><Button variant="ghost" size="sm" onClick={() => navigate(`/orders/${encodeURIComponent(order.id)}`)} className="justify-self-start">Mở đơn hàng</Button></li>;
        })}</ul>
        {cursor ? <div className="flex justify-center"><Button variant="secondary" loading={loadingMore} onClick={loadMore}>Tải thêm đơn hàng</Button></div> : null}
      </> : null}
      <p className="border-t border-outline-variant/50 pt-3 text-xs leading-5 text-graphite">Bộ đếm trạng thái được trả về bởi Order API. Backend hiện không cung cấp bộ đếm riêng cho đơn quarantine hoặc đơn bị bỏ sót trong phạm vi channel; các trạng thái đó không được suy diễn tại đây.</p>
      <Button variant="ghost" onClick={() => navigate('/orders')} className="justify-self-start">Mở quản lý đơn hàng</Button>
    </Card>
  </div>;
}

function EbayOrdersView({ channel }: { channel: Channel }) {
  const [orders, setOrders] = useState<EbayOrder[]>([]);
  const [failures, setFailures] = useState<EbayOrderFailure[]>([]);
  const [failureError, setFailureError] = useState<unknown>(null);
  const [retryError, setRetryError] = useState<string | null>(null);
  const [retryingFailure, setRetryingFailure] = useState<string | null>(null);
  const [total, setTotal] = useState(0);
  const [offset, setOffset] = useState(0);
  const [ingestion, setIngestion] = useState<EbayOrderIngestionSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const active = useRef(0);
  const controllerRef = useRef<AbortController | null>(null);

  const refresh = useCallback(() => {
    const epoch = ++active.current;
    controllerRef.current?.abort();
    const controller = new AbortController(); controllerRef.current = controller;
    const end = new Date(); const start = new Date(end.getTime() - 30 * 24 * 60 * 60 * 1000);
    setLoading(true); setLoadingMore(false); setError(null); setOrders([]); setFailures([]); setFailureError(null); setRetryError(null); setOffset(0); setTotal(0); setIngestion(null);
    void getEbayOrderFailures(channel.id, { limit: 100 }, controller.signal)
      .then((page) => { if (!controller.signal.aborted && epoch === active.current) setFailures(page.failures); })
      .catch((cause: unknown) => { if (!controller.signal.aborted && epoch === active.current) setFailureError(cause); });
    void getEbayOrders(channel.id, { modified_from: start.toISOString(), modified_to: end.toISOString(), limit: 25, offset: 0 }, controller.signal)
      .then((page) => { if (!controller.signal.aborted && epoch === active.current) { setOrders(page.orders); setTotal(page.total); setOffset(page.offset + page.orders.length); setIngestion(page.ingestion_summary ?? null); } })
      .catch((cause: unknown) => { if (!controller.signal.aborted && epoch === active.current) setError(cause); })
      .finally(() => { if (!controller.signal.aborted && epoch === active.current) setLoading(false); });
  }, [channel.id]);

  useEffect(() => { refresh(); return () => { active.current += 1; controllerRef.current?.abort(); }; }, [refresh]);

  const loadMore = () => {
    if (loadingMore || offset >= total) return;
    const epoch = active.current; controllerRef.current?.abort();
    const controller = new AbortController(); controllerRef.current = controller; setLoadingMore(true);
    const end = new Date(); const start = new Date(end.getTime() - 30 * 24 * 60 * 60 * 1000);
    void getEbayOrders(channel.id, { modified_from: start.toISOString(), modified_to: end.toISOString(), limit: 25, offset }, controller.signal)
      .then((page) => { if (controller.signal.aborted || epoch !== active.current) return; setOrders((current) => [...current, ...page.orders.filter((item) => !current.some((old) => old.orderId === item.orderId))]); setOffset(page.offset + page.orders.length); setTotal(page.total); setIngestion(page.ingestion_summary ?? null); })
      .catch((cause: unknown) => { if (!controller.signal.aborted && epoch === active.current) setError(cause); })
      .finally(() => { if (!controller.signal.aborted && epoch === active.current) setLoadingMore(false); });
  };

  const retryFailure = async (failureId: string) => {
    setRetryingFailure(failureId); setRetryError(null);
    try {
      await retryEbayOrderFailure(channel.id, failureId);
    } catch (cause) {
      setRetryError(cause instanceof Error ? cause.message : 'Không thể phục hồi đơn eBay. Hãy kiểm tra lại trạng thái trong sổ theo dõi.');
    } finally {
      setRetryingFailure(null);
      try {
        const page = await getEbayOrderFailures(channel.id, { limit: 100 });
        setFailures(page.failures);
        setFailureError(null);
      } catch (cause) {
        setFailureError(cause);
      }
    }
  };

  return <div className="grid min-w-0 gap-4">
    <Card className="grid min-w-0 gap-3 p-4 sm:p-5"><header className="flex flex-wrap items-start justify-between gap-3"><div><h2 className="font-display text-lg font-bold text-on-surface">Đơn hàng trên eBay Sandbox</h2><p className="mt-1 max-w-2xl text-sm leading-5 text-graphite">Đọc qua Fulfillment API trong 30 ngày gần nhất · {orders.length.toLocaleString('vi-VN')} / {total.toLocaleString('vi-VN')} đơn đã tải. Tác vụ polling chỉ nhập đơn có currency và giá khớp Core; trường hợp khác được giữ trong quarantine.</p></div><Button variant="secondary" size="sm" onClick={refresh} loading={loading}>Làm mới</Button></header>
      {ingestion ? <section className="grid gap-3 rounded-control border border-outline-variant/50 bg-surface-container-low p-3 sm:grid-cols-2 xl:grid-cols-5" aria-label="Tình trạng tiếp nhận đơn eBay vào Core">
        <IngestionMetric label="Đã nhập Core" value={ingestion.imported} />
        <IngestionMetric label="Đang xử lý" value={ingestion.processing} />
        <IngestionMetric label="Cần xử lý" value={ingestion.quarantined} />
        <IngestionMetric label="Bỏ qua / lỗi" value={ingestion.skipped + ingestion.failed} />
        <div className="text-xs text-graphite">Polling gần nhất<strong className="mt-1 block text-sm text-on-surface">{formatTime(ingestion.last_successful_poll_at)}</strong>{ingestion.last_error_code ? <span className="mt-1 block">Lỗi: {ingestion.last_error_code}</span> : null}</div>
      </section> : null}
      <section className="grid min-w-0 gap-3 rounded-control border border-outline-variant/50 p-3 sm:p-4" aria-label="Sổ theo dõi đơn eBay lỗi">
        <header><h3 className="font-display font-bold text-on-surface">Đơn lỗi cần phục hồi</h3><p className="mt-1 text-caption text-graphite">Lỗi chỉ được gỡ khỏi hàng chặn sau khi đơn được tải lại và receipt xác nhận đã nhập vào Core.</p></header>
        {failureError ? <p role="alert" className="text-sm text-danger">Không đọc được kết quả phục hồi. Lịch sử lỗi vẫn được giữ; hãy làm mới để kiểm tra trạng thái.</p> : null}
        {retryError ? <p role="alert" className="text-sm text-danger">{retryError}</p> : null}
        {!failureError && failures.length === 0 ? <p className="text-sm text-graphite">Không có malformed order nào trong sổ theo dõi.</p> : null}
        {failures.length ? <ul className="grid gap-2">{failures.map((failure) => {
          const tone = failure.recovery_status === 'resolved' ? 'success' : failure.recovery_status === 'retrying' ? 'warning' : 'danger';
          const label = failure.recovery_status === 'resolved' ? 'Đã phục hồi' : failure.recovery_status === 'retrying' ? 'Đang thử lại' : failure.recovery_status === 'blocked' ? 'Đang chặn' : 'Chưa xử lý';
          return <li key={failure.id} className="grid min-w-0 gap-3 rounded-control bg-surface-container-low p-3 sm:grid-cols-[minmax(0,1fr)_auto_auto] sm:items-center">
            <div className="min-w-0"><strong className="block break-all font-mono text-sm text-on-surface">{failure.external_order_id || 'Không có mã đơn từ eBay'}</strong><span className="mt-1 block break-all text-caption text-danger">{failure.safe_error_code}{failure.latest_result_code ? ` · Kết quả mới nhất: ${failure.latest_result_code}` : ''}</span><span className="mt-1 block text-caption text-graphite">Lần đầu {formatTime(failure.first_seen_at)} · Gặp gần nhất {formatTime(failure.last_seen_at)} · Đã thử {failure.retry_count} lần</span></div>
            <StatusBadge tone={tone}>{label}</StatusBadge>
            {failure.recovery_status !== 'resolved' ? <Button variant="secondary" size="sm" loading={retryingFailure === failure.id} disabled={!failure.external_order_id || retryingFailure !== null} onClick={() => void retryFailure(failure.id)}>Tải lại và thử nhập</Button> : <span className="text-caption text-graphite">Đã lưu bằng chứng phục hồi</span>}
          </li>;
        })}</ul> : null}
      </section>
      {loading ? <LoadingState label="Đang tải đơn hàng eBay…" /> : null}
      {!loading && error ? <ErrorState error={error} retry={refresh} /> : null}
      {!loading && !error && total === 0 ? <EmptyState title="Không có đơn eBay trong khoảng thời gian này" detail="Fulfillment API không trả về đơn nào trong cửa sổ 30 ngày. Đơn pending-payment có thể chưa xuất hiện trong API này." /> : null}
      {!loading && !error && orders.length ? <ul className="grid gap-2">{orders.map((order) => {
        const importTone = order.core_import_status === 'imported' ? 'success' : order.core_import_status === 'quarantined' || order.core_import_status === 'failed' ? 'danger' : order.core_import_status === 'processing' ? 'warning' : 'neutral';
        const importLabel = order.core_import_status === 'imported' ? 'Đã nhập Core' : order.core_import_status === 'quarantined' ? 'Cần xử lý' : order.core_import_status === 'failed' ? 'Nhập lỗi' : order.core_import_status === 'processing' ? 'Đang xử lý' : order.core_import_status === 'skipped' ? 'Đã bỏ qua' : 'Chưa tiếp nhận';
        return <li key={order.orderId} className="grid min-w-0 gap-3 rounded-control border border-outline-variant/50 p-3 xl:grid-cols-[minmax(0,1fr)_auto_auto_auto] xl:items-start"><div className="min-w-0"><strong className="block break-all font-mono text-sm text-on-surface">{order.orderId}</strong><span className="mt-1 block text-caption text-graphite">Cập nhật {formatTime(order.lastModifiedDate || order.creationDate)} · {order.lineItems?.length ?? 0} dòng hàng</span><div className="mt-2 grid gap-1 text-xs text-on-surface-variant">{(order.lineItems ?? []).slice(0, 5).map((line) => <span key={line.lineItemId || `${line.sku}-${line.quantity}`} className="break-all">{line.sku || 'SKU không có'} · SL {line.quantity ?? '—'}</span>)}</div></div><div className="flex flex-wrap gap-2"><StatusBadge tone={order.orderPaymentStatus === 'PAID' ? 'success' : 'warning'}>{order.orderPaymentStatus || 'Chưa có trạng thái thanh toán'}</StatusBadge><StatusBadge>{order.orderFulfillmentStatus || 'Chưa có trạng thái giao hàng'}</StatusBadge>{order.cancelStatus?.cancelState ? <StatusBadge>Hủy: {order.cancelStatus.cancelState}</StatusBadge> : null}</div><div className="grid justify-items-start gap-1 xl:justify-items-end"><StatusBadge tone={importTone}>{importLabel}</StatusBadge>{order.core_import_error ? <span className="text-caption text-danger">{order.core_import_error}</span> : null}{order.core_order_id ? <Button variant="ghost" size="sm" onClick={() => navigate(`/orders/${encodeURIComponent(order.core_order_id!)}`)}>Mở đơn Core</Button> : null}</div><div className="text-left xl:text-right"><strong className="tabular-nums text-sm text-on-surface">{order.pricingSummary?.total?.value ?? '—'} {order.pricingSummary?.total?.currency ?? ''}</strong><span className="mt-1 block text-caption text-graphite">Giữ nguyên currency từ eBay</span></div></li>;
      })}</ul> : null}
      {offset < total && !loading && !error ? <div className="flex justify-center"><Button variant="secondary" loading={loadingMore} onClick={loadMore}>Tải thêm đơn eBay</Button></div> : null}
      <p className="border-t border-outline-variant/50 pt-3 text-xs leading-5 text-graphite">Đơn không phải VND, giá dòng lệch giá Core, thiếu mapping hoặc trạng thái chưa hỗ trợ được giữ trong ledger để xử lý; hệ thống không quy đổi tiền và không thay đổi đơn trên eBay.</p>
    </Card>
  </div>;
}

function IngestionMetric({ label, value }: { label: string; value: number }) {
  return <div className="text-xs text-graphite">{label}<strong className="mt-1 block font-display text-lg tabular-nums text-on-surface">{value.toLocaleString('vi-VN')}</strong></div>;
}

function formatTime(value?: string): string {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' });
}
