import { useCallback, useEffect, useRef, useState } from 'react';
import { navigate } from '../../../app/routes';
import { listOrders, type Order } from '../../../api/orders';
import type { Channel } from '../../../api/channels';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';

const statusView: Record<string, { label: string; tone: 'neutral' | 'success' | 'warning' | 'danger' }> = {
  placed: { label: 'Mới đặt', tone: 'warning' }, confirmed: { label: 'Đã xác nhận', tone: 'success' },
  packed: { label: 'Đã đóng gói', tone: 'neutral' }, shipped: { label: 'Đang giao', tone: 'neutral' },
  delivered: { label: 'Đã giao', tone: 'success' }, cancelled: { label: 'Đã hủy', tone: 'danger' },
};

export function ChannelOrdersTab({ channel }: { channel: Channel }) {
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

function formatTime(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' });
}
