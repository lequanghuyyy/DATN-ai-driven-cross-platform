import { useEffect, useState } from 'react';
import { Card } from '../../../components/ui/Card';
import { Button } from '../../../components/ui/Button';
import { connectShopifyStore, getShopifyStatus, importShopifyMappings, verifyShopifyStore, type ShopifyStatus } from '../../../api/shopify';

export function ShopifyIntegrationPanel({ canManage, onUpdated }: { canManage: boolean; onUpdated?: () => void }) {
  const [status, setStatus] = useState<ShopifyStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState<'connect' | 'verify' | 'import' | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    void getShopifyStatus(controller.signal).then((value) => {
      setStatus(value);
      setError(null);
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'Không đọc được trạng thái Shopify.');
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, [attempt]);

  const run = async (action: 'connect' | 'verify' | 'import') => {
    if (busy) return;
    setBusy(action);
    setError(null);
    setMessage(null);
    try {
      if (action === 'connect') setStatus(await connectShopifyStore());
      if (action === 'verify') setStatus(await verifyShopifyStore());
      if (action === 'import') {
        const result = await importShopifyMappings();
        setMessage(`Đã ánh xạ ${result.mapped} SKU · ${result.unmapped} chưa ghép · ${result.conflicts} xung đột.`);
      }
      setAttempt((value) => value + 1);
      onUpdated?.();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Shopify từ chối thao tác.');
      setAttempt((value) => value + 1);
    } finally {
      setBusy(null);
    }
  };

  const statusLabel = !status?.enabled ? 'Chưa bật cấu hình' : status.connected ? 'Đã xác minh' : status.channel_status === 'error' ? 'Lỗi kết nối' : 'Chưa kết nối';
  const statusTone = status?.connected ? 'text-emerald-800 bg-emerald-50' : status?.channel_status === 'error' ? 'text-red-800 bg-red-50' : 'text-graphite bg-surface-container-low';

  return (
    <Card className="grid gap-4 p-5" aria-label="Shopify Dev Store">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="font-display text-lg font-bold text-on-surface">Shopify Dev Store</h2>
          <p className="mt-1 font-body text-caption text-graphite">Trạng thái lấy từ backend Shopify; không hiển thị dữ liệu mô phỏng.</p>
        </div>
        <span className={`rounded-full px-3 py-1 font-body text-xs font-semibold ${statusTone}`}>{loading ? 'Đang tải…' : statusLabel}</span>
      </div>

      {error ? <p role="alert" className="rounded-control bg-red-50 px-3 py-2 font-body text-caption text-red-800">{error}</p> : null}
      {status?.last_error ? <p className="font-body text-caption text-red-800">Lỗi gần nhất: {status.last_error}</p> : null}
      {message ? <p role="status" className="font-body text-caption text-emerald-800">{message}</p> : null}

      <dl className="grid gap-x-6 gap-y-3 sm:grid-cols-2 lg:grid-cols-4">
        <Field label="Shop domain" value={status?.shop_domain ?? 'Chưa cấu hình'} />
        <Field label="Môi trường" value={status?.environment ?? 'sandbox'} />
        <Field label="Tiền tệ Shopify / Core" value={`${status?.shop_currency ?? '—'} / ${status?.core_currency ?? '—'}`} />
        <Field label="Webhook" value={status?.webhook_status ?? '—'} />
        <Field label="SKU đã ánh xạ / còn thiếu" value={`${status?.mapping_count ?? 0} / ${status?.unmapped_count ?? 0}`} />
        <Field label="Lần đồng bộ thành công" value={formatDate(status?.last_successful_sync)} />
        <Field label="Đã đẩy / Shopify báo" value={`${formatQuantity(status?.pushed_quantity)} / ${formatQuantity(status?.reported_quantity)}`} />
        <Field label="Listing lệch" value={formatQuantity(status?.drift_count)} />
      </dl>

      <div className="flex flex-wrap items-center gap-2 border-t border-outline-variant/50 pt-4">
        {canManage ? <>
          {!status?.connected ? <Button size="sm" loading={busy === 'connect'} disabled={loading || busy !== null || !status?.enabled} onClick={() => void run('connect')}>Kết nối Dev Store</Button> : null}
          {status?.connected ? <Button size="sm" variant="secondary" loading={busy === 'verify'} disabled={busy !== null} onClick={() => void run('verify')}>Kiểm tra kết nối</Button> : null}
          <Button size="sm" variant="secondary" loading={busy === 'import'} disabled={busy !== null || !status?.connected || !status.location_configured} onClick={() => void run('import')}>Đọc và ghép SKU</Button>
        </> : <p className="font-body text-caption text-graphite">Thao tác kết nối và ghép SKU dành cho quản trị viên.</p>}
        <span className="font-body text-caption text-graphite">Ghi tồn kho: {status?.write_enabled ? 'được bật trong cấu hình' : 'đang tắt'}</span>
        <span className="font-body text-caption text-graphite">Xuất sản phẩm: {status?.product_write_enabled ? 'được bật trong cấu hình' : 'đang tắt'}</span>
      </div>
    </Card>
  );
}
function Field({ label, value }: { label: string; value: string }) {
  return <div className="min-w-0"><dt className="font-body text-[11px] font-semibold uppercase tracking-wide text-graphite">{label}</dt><dd className="mt-1 break-words font-body text-sm font-medium text-on-surface">{value}</dd></div>;
}

function formatQuantity(value?: number): string {
  return value === undefined ? '—' : value.toLocaleString('vi-VN');
}

function formatDate(value?: string): string {
  if (!value) return 'Chưa có';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN');
}
