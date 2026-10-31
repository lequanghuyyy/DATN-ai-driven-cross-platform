import { useCallback, useEffect, useState } from 'react';
import {
  getWooCommerceProductJobs,
  getWooCommerceProductState,
  queueWooCommerceProductAction,
  retryWooCommerceProductJob,
  type WooCommerceProductAction,
  type WooCommerceProductPublicationState,
  type WooCommerceProductSyncJob,
} from '../../../api/woocommerce';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Modal } from '../../../components/ui/Modal';
import { newIdempotencyKey } from '../product.write';
import type { ProductApiDetail } from '../product.detail.api';

type Operation = WooCommerceProductAction['operation'];
type PendingAction = Operation | 'retry' | null;

const publicationLabels: Record<string, string> = {
  not_exported: 'Chưa xuất', draft: 'Bản nháp', published: 'Đang bán', private: 'Riêng tư', pending: 'Chờ duyệt', sync_pending: 'Đang đồng bộ',
  sync_failed: 'Đồng bộ lỗi', conflict: 'Xung đột', blocked: 'Bị chặn',
};
const mappingLabels: Record<string, string> = {
  unmapped: 'Chưa ghép ID', mapped: 'Đã ghép ID', verification_pending: 'Chờ xác minh', conflict: 'Xung đột ID',
};
const syncLabels: Record<string, string> = {
  not_synced: 'Chưa đồng bộ', sync_pending: 'Đang chờ', syncing: 'Đang đồng bộ', verified: 'Đã đọc lại',
  sync_failed: 'Thất bại', conflict: 'Xung đột', blocked: 'Bị chặn',
};
const inventoryLabels: Record<string, string> = {
  inactive: 'Chưa bật', activation_pending: 'Đang bật', active: 'Đã bật', activation_failed: 'Bật thất bại', conflict: 'Xung đột',
};

function stateTone(value: string): 'neutral' | 'success' | 'warning' | 'danger' {
  if (['published', 'draft', 'mapped', 'verified', 'active', 'succeeded'].includes(value)) return 'success';
  if (['sync_pending', 'syncing', 'activation_pending', 'pending', 'processing', 'retrying'].includes(value)) return 'warning';
  if (['sync_failed', 'conflict', 'blocked', 'activation_failed', 'failed'].includes(value)) return 'danger';
  return 'neutral';
}

export function WooCommerceProductPanel({ product, canWrite }: { product: ProductApiDetail; canWrite: boolean }) {
  const [state, setState] = useState<WooCommerceProductPublicationState | null>(null);
  const [jobs, setJobs] = useState<WooCommerceProductSyncJob[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [pending, setPending] = useState<PendingAction>(null);

  const refresh = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setError(null);
    try {
      const [nextState, nextJobs] = await Promise.all([
        getWooCommerceProductState(product.id, signal),
        getWooCommerceProductJobs(product.id, signal),
      ]);
      if (!signal?.aborted) { setState(nextState); setJobs(nextJobs); }
    } catch (cause) {
      if (!signal?.aborted) setError(cause instanceof Error ? cause.message : 'Không tải được trạng thái WooCommerce.');
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, [product.id]);

  useEffect(() => {
    const controller = new AbortController();
    setState(null); setJobs([]); setNotice(null); setPending(null);
    void refresh(controller.signal);
    return () => controller.abort();
  }, [refresh, product.productVersion]);

  const ready = product.currency === 'VND' && product.status !== 'archived' && product.variants.length > 0 &&
    product.variants.every((variant) => variant.isActive && variant.priceMinor !== null && variant.sku.trim().length > 0);
  const writable = canWrite && Boolean(state?.channel_connected && state.product_write_enabled) && ready && !loading && !busy;
  const mapped = Boolean(state?.remote_product_id && state.mapping_state === 'mapped');
  const canActivate = writable && mapped && state?.inventory_write_enabled && state.inventory_activation_state !== 'active';
  const canPublish = writable && mapped && product.status === 'active' && state?.inventory_write_enabled && state.inventory_activation_state === 'active';
  const latest = jobs[0];

  const execute = async (action: PendingAction) => {
    if (!action || !state || busy) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      if (action === 'retry') {
        if (!latest) return;
        const queued = await retryWooCommerceProductJob(latest.id, newIdempotencyKey('woo-product-retry'));
        setNotice(`Đã xếp lại tác vụ ${queued.id} (${queued.operation}).`);
      } else {
        const confirm = action !== 'sync';
        const queued = await queueWooCommerceProductAction(product.id, {
          operation: action,
          expected_product_version: product.productVersion,
          ...(confirm ? { confirm: true } : {}),
        }, newIdempotencyKey(`woo-product-${action}`));
        setNotice(`Đã xếp tác vụ ${queued.operation} cho phiên bản Core ${queued.product_version}.`);
      }
      setPending(null);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không thể xếp tác vụ WooCommerce.');
    } finally {
      setBusy(false);
    }
  };
  const submit = () => void execute(pending);

  const blockReason = !canWrite ? 'Chỉ ADMIN có thể ghi sản phẩm lên WooCommerce.'
    : !ready ? 'Sản phẩm cần tiền VND, biến thể đang hoạt động, SKU và giá cho từng biến thể.'
      : loading ? 'Đang đọc trạng thái WooCommerce.'
        : error ? 'Không xác minh được trạng thái WooCommerce.'
          : !state?.channel_connected ? 'Hãy kết nối và xác minh đúng WooCommerce development store.'
            : !state.product_write_enabled ? 'Product write đang tắt trong cấu hình backend.'
              : null;
  const latestTone = latest ? stateTone(latest.state) : 'neutral';
  const retryable = Boolean(latest && latest.state === 'failed' && latest.safe_error_code !== 'MAPPING_CONFLICT');

  return <Card className="grid gap-4 p-5" aria-label="WooCommerce product lifecycle">
    <header className="flex flex-wrap items-start justify-between gap-3">
      <div>
        <p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">WooCommerce · Development</p>
        <h2 className="mt-1 font-display text-lg font-bold text-on-surface">Sản phẩm trên WooCommerce</h2>
        <p className="mt-1 max-w-3xl text-sm leading-6 text-graphite">Listing mới bắt đầu ở Draft; cập nhật catalog giữ nguyên trạng thái WooCommerce hiện tại. Đồng bộ catalog không ghi tồn kho. Bật tracking là thao tác riêng, xác nhận rõ ràng và bắt đầu ở 0.</p>
      </div>
      <Button variant="secondary" size="sm" loading={loading} disabled={busy} onClick={() => void refresh()}>Làm mới trạng thái</Button>
    </header>

    {error ? <p role="alert" className="rounded-control bg-red-50 px-3 py-2 text-sm text-red-800">{error}</p> : null}
    {notice ? <p role="status" className="rounded-control bg-emerald-50 px-3 py-2 text-sm text-emerald-800">{notice}</p> : null}
    {state ? <dl className="grid gap-3 rounded-control border border-outline-variant/50 p-3 sm:grid-cols-2 xl:grid-cols-4">
      <Fact label="WooCommerce" value={state.channel_connected ? 'Đã kết nối' : 'Chưa kết nối'} />
      <Fact label="Publication" value={publicationLabels[state.publication_state] ?? state.publication_state} />
      <Fact label="Mapping" value={mappingLabels[state.mapping_state] ?? state.mapping_state} />
      <Fact label="Catalog sync" value={syncLabels[state.catalog_sync_state] ?? state.catalog_sync_state} />
      <Fact label="Inventory activation" value={inventoryLabels[state.inventory_activation_state] ?? state.inventory_activation_state} />
      <Fact label="Remote product ID" value={state.remote_product_id ? String(state.remote_product_id) : 'Chưa có'} mono />
      <Fact label="Phiên bản Core" value={String(state.product_version)} />
      <Fact label="Cờ ghi" value={`product ${state.product_write_enabled ? 'bật' : 'tắt'} · inventory ${state.inventory_write_enabled ? 'bật' : 'tắt'}`} />
    </dl> : null}
    {state?.last_error_code ? <p className="text-xs text-error">Mã lỗi gần nhất: <code>{state.last_error_code}</code></p> : null}

    {latest ? <section aria-label="Tác vụ WooCommerce gần nhất" className="grid gap-2 rounded-control bg-surface-container-low p-3">
      <div className="flex flex-wrap items-center gap-2"><strong className="text-sm text-on-surface">{latest.operation} · Core v{latest.product_version}</strong><StatusBadge tone={latestTone}>{latest.state}</StatusBadge></div>
      <p className="text-xs text-graphite">Lần thử {latest.attempt_count} · Cập nhật {formatDate(latest.updated_at)}</p>
      {latest.safe_error_code ? <p className="break-all text-xs text-error">Mã lỗi: <code>{latest.safe_error_code}</code></p> : null}
      {retryable && canWrite ? <Button size="sm" variant="secondary" disabled={busy} onClick={() => setPending('retry')}>Retry tác vụ lỗi</Button> : null}
    </section> : null}
    {jobs.length > 1 ? <details className="text-xs text-graphite"><summary className="cursor-pointer font-semibold">Lịch sử tác vụ ({jobs.length})</summary><ul className="mt-2 grid gap-2">{jobs.slice(1).map((job) => <li key={job.id} className="flex flex-wrap items-center gap-2"><code>{job.operation}</code><span>v{job.product_version}</span><StatusBadge tone={stateTone(job.state)}>{job.state}</StatusBadge>{job.safe_error_code ? <code>{job.safe_error_code}</code> : null}</li>)}</ul></details> : null}

    {blockReason ? <p className="text-xs leading-5 text-graphite">{blockReason}</p> : null}
    <div className="flex flex-wrap gap-2">
      <Button size="sm" disabled={!writable} loading={busy} onClick={() => void execute('sync')}>Tạo bản nháp / đồng bộ catalog</Button>
      <Button size="sm" variant="secondary" disabled={!canActivate} onClick={() => setPending('inventory_activate')}>Bật tracking từ 0</Button>
      <Button size="sm" variant="secondary" disabled={!canPublish} onClick={() => setPending('publish')}>Đăng bán</Button>
      {mapped && state?.publication_state === 'published' ? <Button size="sm" variant="ghost" disabled={!writable} onClick={() => setPending('draft')}>Đưa về Draft</Button> : null}
    </div>
    <p className="border-t border-outline-variant/50 pt-3 text-xs leading-5 text-graphite">WooCommerce không nhận shipment tracking từ connector này. Đơn hàng chỉ được đọc về Core; OctoFlow không ghi hoặc sửa WooCommerce orders.</p>

    <Modal open={pending !== null && pending !== 'sync'} onClose={() => { if (!busy) setPending(null); }} title={pending === 'retry' ? 'Retry tác vụ sản phẩm?' : pending === 'publish' ? 'Đăng sản phẩm lên WooCommerce?' : pending === 'draft' ? 'Đưa sản phẩm về Draft?' : 'Bật quản lý tồn kho WooCommerce?'} description="Thao tác được ghi thành tác vụ có phiên bản và chỉ dành cho WooCommerce development store." footer={<><Button variant="ghost" disabled={busy} onClick={() => setPending(null)}>Hủy</Button><Button loading={busy} variant={pending === 'draft' ? 'danger' : 'primary'} onClick={() => void submit()}>Xác nhận</Button></>}>
      <p className="text-sm leading-6 text-graphite">{pending === 'inventory_activate' ? 'OctoFlow sẽ bật manage stock, cấm backorder và chỉ đặt tồn bằng 0 nếu listing chưa có tồn được quản lý. Giá trị tồn đã được quản lý sẽ được giữ nguyên.' : pending === 'publish' ? 'Chỉ có thể đăng khi sản phẩm Core đang hoạt động và inventory tracking đã bật, xác minh.' : pending === 'draft' ? 'Sản phẩm sẽ ngừng bán trên WooCommerce và chuyển về Draft.' : 'Tác vụ lỗi sẽ được xếp lại bằng một idempotency key mới.'}</p>
    </Modal>
  </Card>;
}

function Fact({ label, value, mono = false }: { label: string; value: string; mono?: boolean }) {
  return <div className="min-w-0"><dt className="text-[11px] uppercase tracking-wide text-graphite">{label}</dt><dd className={`mt-1 break-all text-sm font-semibold text-on-surface${mono ? ' font-mono' : ''}`}>{value}</dd></div>;
}

function formatDate(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' });
}
