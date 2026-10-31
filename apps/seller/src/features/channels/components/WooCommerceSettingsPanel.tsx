import { useCallback, useEffect, useState } from 'react';
import type { Channel } from '../../../api/channels';
import { connectWooCommerceStore, disconnectWooCommerceStore, getWooCommerceStatus, getWooCommerceWebhookHealth, verifyWooCommerceStore, type WooCommerceStatus, type WooCommerceWebhookHealth } from '../../../api/woocommerce';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Modal } from '../../../components/ui/Modal';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';

export function WooCommerceSettingsPanel({ channel, canManage, onUpdated }: { channel: Channel; canManage: boolean; onUpdated: () => void }) {
  const [status, setStatus] = useState<WooCommerceStatus | null>(null);
  const [health, setHealth] = useState<WooCommerceWebhookHealth | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [disconnectOpen, setDisconnectOpen] = useState(false);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true); setError(null);
    try {
      const current = await getWooCommerceStatus(signal);
      if (signal?.aborted) return;
      setStatus(current);
      if (current.channel_id === channel.id) {
        try { setHealth(await getWooCommerceWebhookHealth(channel.id, signal)); }
        catch (cause) { if (!signal?.aborted) setHealth(null); }
      } else setHealth(null);
    } catch (cause) {
      if (!signal?.aborted) setError(messageOf(cause));
    } finally { if (!signal?.aborted) setLoading(false); }
  }, [channel.id]);

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);

  const run = async (operation: () => Promise<WooCommerceStatus>) => {
    if (!canManage || busy) return;
    setBusy(true); setError(null);
    try { setStatus(await operation()); await load(); onUpdated(); }
    catch (cause) { setError(messageOf(cause)); }
    finally { setBusy(false); setDisconnectOpen(false); }
  };

  const connected = status?.connected === true && status.channel_id === channel.id;
  const badge = connected ? { label: 'Đã xác minh', tone: 'success' as const }
    : status?.connection_status === 'error' ? { label: 'Có lỗi', tone: 'danger' as const }
      : { label: 'Chưa kết nối', tone: 'neutral' as const };

  return <div className="grid min-w-0 gap-4">
    <Card className="grid min-w-0 gap-4 p-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Website bên thứ ba</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">WooCommerce development store</h2><p className="mt-1 max-w-2xl text-sm leading-6 text-graphite">Cửa hàng WordPress tự quản lý, tách biệt với Shopify, eBay Marketplace và simulator nội bộ.</p></div>
        <StatusBadge tone={badge.tone}>{badge.label}</StatusBadge>
      </header>
      {loading ? <LoadingState label="Đang kiểm tra kết nối WooCommerce…" /> : null}
      {!loading && error ? <ErrorState error={error} retry={() => void load()} /> : null}
      {!loading && !error && !status ? <EmptyState title="Chưa đọc được trạng thái" detail="Hãy tải lại trạng thái từ backend." /> : null}
      {status ? <dl className="grid gap-3 border-t border-outline-variant/50 pt-4 sm:grid-cols-2 xl:grid-cols-3">
        <Fact label="Store" value={status.store_name || status.store_origin || channel.name} />
        <Fact label="Loại kênh" value="Website · WooCommerce" />
        <Fact label="Môi trường" value="Development store tự host" />
        <Fact label="REST API" value={status.connected ? `${status.currency ?? '—'} · WooCommerce ${status.wc_version ?? '—'}` : status.enabled ? 'Đã bật cấu hình · chưa verify' : 'Connector đang tắt'} />
        <Fact label="Xác thực" value={status.auth_mode === 'basic_tls' ? 'HTTP Basic qua TLS' : status.auth_mode === 'oauth1a_header' ? 'OAuth 1.0a Authorization header' : 'Chưa cấu hình'} />
        <Fact label="Kiểm tra thành công gần nhất" value={formatTime(status.last_verified_at)} />
        <Fact label="Inventory write flag" value={status.write_enabled ? 'Bật · vẫn cần mapping đã verify' : 'Tắt'} />
        <Fact label="Order import / polling" value={status.order_import_enabled ? 'Bật · webhook và polling recovery' : 'Tắt'} />
        <Fact label="Product write flag" value={status.product_write_enabled ? 'Bật · chỉ development store' : 'Tắt · cần bật trong cấu hình backend'} />
        <Fact label="Order write flag" value={status.order_write_enabled ? 'Bật' : 'Tắt · chưa hỗ trợ'} />
        <Fact label="API credentials" value={status.configured ? 'Server-side · không hiển thị ở trình duyệt' : 'Thiếu hoặc disabled trong server environment'} />
        <Fact label="Mã lỗi gần nhất" value={status.last_error_code || 'Không có'} />
      </dl> : null}
      {canManage ? <div className="flex flex-wrap gap-2 border-t border-outline-variant/50 pt-4">
        {!connected ? <Button size="sm" loading={busy} disabled={loading} onClick={() => void run(connectWooCommerceStore)}>Connect từ cấu hình server</Button> : null}
        <Button variant="secondary" size="sm" loading={busy} disabled={loading || !status?.enabled} onClick={() => void run(verifyWooCommerceStore)}>Verify connection</Button>
        {connected ? <Button variant="ghost" size="sm" disabled={busy} onClick={() => setDisconnectOpen(true)}>Disconnect</Button> : null}
      </div> : <p className="border-t border-outline-variant/50 pt-4 text-xs leading-5 text-graphite">STAFF có quyền xem trạng thái. Chỉ ADMIN mới được kết nối, verify hoặc ngắt kết nối.</p>}
      {status?.last_error_code ? <p role="status" className="rounded-control bg-error-container/40 p-3 text-sm text-error">Lỗi kết nối gần nhất: {status.last_error_code}</p> : null}
    </Card>

    <Card className="grid min-w-0 gap-3 p-5">
      <header className="flex flex-wrap items-center justify-between gap-2"><div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Webhooks và recovery</p><h3 className="mt-1 font-display text-base font-bold text-on-surface">Tình trạng order notifications</h3></div><StatusBadge tone={health?.active ? 'success' : health?.status === 'partial' ? 'warning' : health?.status === 'unavailable' ? 'danger' : 'neutral'}>{health?.status ?? 'Chưa kiểm tra'}</StatusBadge></header>
      {health ? <dl className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        <Fact label="Webhook topics active" value={health.active_topics.join(', ') || 'Chưa có topic active'} />
        <Fact label="Callback server-side" value={health.callback_configured ? 'Đã cấu hình' : 'Chưa cấu hình'} />
        <Fact label="Nhận receipt thành công gần nhất" value={formatTime(health.last_successful_at)} />
        <Fact label="Receipts cần retry / dead" value={`${health.failed_receipts} cần retry · ${health.dead_receipts} dead-letter`} />
        <Fact label="Polling fallback" value={health.polling_enabled ? `Bật · lần chạy ${formatTime(health.last_poll_at)}` : 'Tắt'} />
        <Fact label="Lỗi poll gần nhất" value={health.poll_error_code || 'Không có'} />
      </dl> : <p className="text-sm leading-6 text-graphite">Chưa có bằng chứng từ WooCommerce. API không trả lịch sử delivery failure từ xa; OctoFlow lưu receipt đã nhận và dùng polling làm recovery fallback.</p>}
      {health && !health.active && health.polling_enabled ? <p className="rounded-control bg-surface-container-low p-3 text-xs leading-5 text-graphite">Webhook đang tắt hoặc chưa đầy đủ. Polling fallback đang bật; đơn mới có thể được phát hiện trễ theo chu kỳ poll.</p> : null}
    </Card>

    <Modal open={disconnectOpen} onClose={() => setDisconnectOpen(false)} title="Ngắt kết nối WooCommerce?" description="OctoFlow sẽ ngừng nhận và đồng bộ đơn/tồn từ store này. Lịch sử receipt và mapping đã lưu vẫn được giữ lại." footer={<><Button variant="ghost" onClick={() => setDisconnectOpen(false)}>Hủy</Button><Button variant="danger" loading={busy} onClick={() => void run(disconnectWooCommerceStore)}>Ngắt kết nối</Button></>}>
      <p className="text-sm leading-6 text-graphite">Việc này không xóa WordPress, WooCommerce hoặc dữ liệu trong store.</p>
    </Modal>
  </div>;
}

function Fact({ label, value }: { label: string; value: string }) { return <div className="min-w-0"><dt className="text-caption text-graphite">{label}</dt><dd className="mt-1 break-words text-sm font-medium text-on-surface">{value}</dd></div>; }
function formatTime(value?: string | null): string { if (!value) return 'Chưa có'; const date = new Date(value); return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' }); }
function messageOf(error: unknown): string { return error instanceof Error ? error.message : 'Không thể tải trạng thái WooCommerce.'; }
