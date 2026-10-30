import { useCallback, useEffect, useState } from 'react';
import { navigate } from '../../../app/routes';
import { getWooCommerceOrders, retryWooCommerceOrder, type WooCommerceOrderReceipt } from '../../../api/woocommerce';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Modal } from '../../../components/ui/Modal';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';

export function WooCommerceOrdersPanel({ channelId, canManage }: { channelId: string; canManage: boolean }) {
  const [items, setItems] = useState<WooCommerceOrderReceipt[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [retrying, setRetrying] = useState<string | null>(null);
  const [selected, setSelected] = useState<WooCommerceOrderReceipt | null>(null);
  const [success, setSuccess] = useState<string | null>(null);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true); setError(null);
    try { const result = await getWooCommerceOrders(channelId, signal); if (!signal?.aborted) setItems(result); }
    catch (cause) { if (!signal?.aborted) setError(messageOf(cause)); }
    finally { if (!signal?.aborted) setLoading(false); }
  }, [channelId]);

  useEffect(() => { const controller = new AbortController(); void load(controller.signal); return () => controller.abort(); }, [load]);

  const retry = async () => {
    if (!selected || !canManage || retrying) return;
    const orderId = selected.external_order_id;
    setRetrying(orderId); setError(null); setSuccess(null);
    try {
      await retryWooCommerceOrder(channelId, orderId);
      setSuccess(`Đã xếp hàng retry cho WooCommerce order ${orderId}. Worker sẽ đọc lại trạng thái mới nhất.`);
      setSelected(null);
      await load();
    } catch (cause) { setError(messageOf(cause)); }
    finally { setRetrying(null); }
  };

  return <div className="grid min-w-0 gap-4">
    <Card className="grid min-w-0 gap-3 p-5"><header className="flex flex-wrap items-end justify-between gap-2"><div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Order ingestion</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">WooCommerce order receipts</h2><p className="mt-1 text-caption text-graphite">Một dòng trên mỗi external order ID; webhook và polling dùng chung identity Core nên không tạo đơn hoặc trừ tồn lặp.</p></div><Button variant="secondary" size="sm" onClick={() => void load()} loading={loading}>Làm mới</Button></header>
      {loading ? <LoadingState label="Đang tải WooCommerce order receipts…" /> : null}
      {!loading && error ? <ErrorState error={error} retry={() => void load()} /> : null}
      {success ? <p role="status" className="rounded-control bg-surface-container-low p-3 text-sm text-on-surface">{success}</p> : null}
      {!loading && !error && items.length === 0 ? <EmptyState title="Chưa có WooCommerce order receipt" detail="Webhook hoặc recovery poller sẽ thêm receipt khi có order." /> : null}
      {items.length ? <ul className="grid gap-2">{items.map((item) => {
        const tone = item.import_result === 'imported' || item.import_result === 'processed' ? 'success' : ['dead', 'failed', 'quarantined'].includes(item.import_result) ? 'danger' : item.import_result === 'observed' ? 'neutral' : 'warning';
        const retryable = ['dead', 'failed', 'quarantined'].includes(item.import_result);
        return <li key={item.external_order_id} className="grid min-w-0 gap-3 rounded-control border border-outline-variant/50 p-3 sm:grid-cols-[minmax(0,1.15fr)_minmax(0,1fr)_auto] sm:items-center">
          <div className="min-w-0"><strong className="block break-all font-mono text-sm text-on-surface">WooCommerce #{item.external_order_id}</strong><span className="mt-1 block break-all text-caption text-graphite">Core {item.core_order_id ? item.core_order_id.slice(0, 12) : 'chưa tạo'} · {item.source}</span><span className="mt-1 block text-caption text-graphite">Cập nhật {formatTime(item.last_modified_at || item.last_seen_at)}</span></div>
          <div className="flex min-w-0 flex-wrap items-center gap-2"><StatusBadge>{item.woocommerce_status || 'Chưa có status'}</StatusBadge>{item.core_status ? <StatusBadge tone="neutral">Core · {item.core_status}</StatusBadge> : null}<StatusBadge tone={tone}>{item.import_result}</StatusBadge></div>
          <div className="flex flex-wrap items-center gap-2 sm:justify-end"><span className="text-caption text-graphite">{item.retry_count} lần thử · {item.manual_retry_count} retry tay</span>{item.core_order_id ? <Button variant="ghost" size="sm" onClick={() => navigate(`/orders/${encodeURIComponent(item.core_order_id!)}`)}>Mở đơn Core</Button> : null}{retryable && canManage ? <Button variant="secondary" size="sm" disabled={retrying !== null} loading={retrying === item.external_order_id} onClick={() => setSelected(item)}>Retry</Button> : null}</div>
          {item.quarantine_reason ? <p className="break-all text-xs text-error sm:col-span-3">Lý do / error code: {item.quarantine_reason}</p> : null}
        </li>;
      })}</ul> : null}
      {!canManage ? <p className="text-xs leading-5 text-graphite">STAFF chỉ xem receipts. ADMIN mới được queue manual retry.</p> : null}
      <Button variant="ghost" onClick={() => navigate('/orders')} className="justify-self-start">Mở quản lý đơn hàng</Button>
    </Card>

    <Modal open={Boolean(selected)} onClose={() => setSelected(null)} title="Queue manual retry?" description={selected ? `WooCommerce order ${selected.external_order_id}` : undefined} footer={<><Button variant="ghost" disabled={Boolean(retrying)} onClick={() => setSelected(null)}>Hủy</Button><Button loading={Boolean(retrying)} onClick={() => void retry()}>Xác nhận retry</Button></>}>
      <p className="text-sm leading-6 text-graphite">Worker sẽ gọi WooCommerce để đọc trạng thái mới nhất rồi xử lý lại receipt. Retry được ghi audit, không tạo payment hoặc hoàn tiền.</p>
    </Modal>
  </div>;
}

function formatTime(value?: string | null): string { if (!value) return '—'; const date = new Date(value); return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' }); }
function messageOf(error: unknown): string { return error instanceof Error ? error.message : 'Không thể tải order recovery receipts.'; }
