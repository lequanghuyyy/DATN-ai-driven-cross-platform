import { useCallback, useEffect, useState } from 'react';
import {
  getWooCommerceStatus,
  getWooCommerceProductJobs,
  getWooCommerceProductState,
  queueWooCommerceProductAction,
  retryWooCommerceProductJob,
  type WooCommerceProductAction,
  type WooCommerceProductPublicationState,
  type WooCommerceProductSyncJob,
} from '../../../api/woocommerce';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { ChannelBrandIcon } from '../../../components/common/ChannelBrandIcon';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Modal } from '../../../components/ui/Modal';
import { newIdempotencyKey } from '../product.write';
import { getChannelPrices, type ChannelVariantPrice } from '../../../api/products';
import { productWriteErrorForCode, productWriteErrorMessage } from '../product.write.messages';
import type { ProductApiDetail } from '../product.detail.api';
import { ProductInventorySync } from './ProductInventorySync';

type Operation = WooCommerceProductAction['operation'];
type PendingAction = Operation | 'retry' | null;

const publicationLabels: Record<string, string> = {
  not_exported: 'Chưa tạo', draft: 'Bản nháp', published: 'Đang bán', private: 'Riêng tư', pending: 'Chờ duyệt trên WooCommerce', sync_pending: 'Đang đồng bộ',
  sync_failed: 'Đồng bộ lỗi', conflict: 'Xung đột', blocked: 'Bị chặn',
};
const mappingLabels: Record<string, string> = {
  unmapped: 'Chưa ghép ID', mapped: 'Đã ghép ID', verification_pending: 'Chờ xác minh', conflict: 'Xung đột ID',
};
const syncLabels: Record<string, string> = {
  not_synced: 'Chưa đồng bộ', sync_pending: 'Đang chờ', syncing: 'Đang đồng bộ', verified: 'Đã xác minh',
  sync_failed: 'Thất bại', conflict: 'Xung đột', blocked: 'Bị chặn',
};
const jobLabels: Record<string, string> = {
  pending: 'Đang chờ đồng bộ', processing: 'Đang gửi và xác minh', retrying: 'Đang thử lại', succeeded: 'Đã xác minh',
  failed: 'Chưa hoàn tất', conflict: 'Cần xử lý', blocked: 'Bị chặn', superseded: 'Đã thay bằng phiên bản mới',
};

function stateTone(value: string): 'neutral' | 'success' | 'warning' | 'danger' {
  if (['published', 'draft', 'mapped', 'verified', 'active', 'succeeded'].includes(value)) return 'success';
  if (['sync_pending', 'syncing', 'activation_pending', 'verification_pending', 'pending', 'processing', 'retrying'].includes(value)) return 'warning';
  if (['sync_failed', 'conflict', 'blocked', 'activation_failed', 'failed'].includes(value)) return 'danger';
  return 'neutral';
}

export function WooCommerceProductPanel({ product, canWrite, wizardMode = false, priceRefreshKey, onDraftReadinessChange, onDraftSubmitReady, onDraftQueued }: {
  product: ProductApiDetail;
  canWrite: boolean;
  wizardMode?: boolean;
  priceRefreshKey?: number;
  onDraftReadinessChange?: (ready: boolean, reason?: string) => void;
  onDraftSubmitReady?: (submit: (() => Promise<void>) | null) => void;
  onDraftQueued?: (job: WooCommerceProductSyncJob) => void;
}) {
  const [state, setState] = useState<WooCommerceProductPublicationState | null>(null);
  const [channelId, setChannelId] = useState<string | null>(null);
  const [storeLabel, setStoreLabel] = useState('WooCommerce');
  const [jobs, setJobs] = useState<WooCommerceProductSyncJob[]>([]);
  const [prices, setPrices] = useState<ChannelVariantPrice[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [pending, setPending] = useState<PendingAction>(null);
  const [historyOpen, setHistoryOpen] = useState(false);

  const refresh = useCallback(async (signal?: AbortSignal, silent = false) => {
    if (!silent) { setLoading(true); setError(null); }
    try {
      const [nextState, nextJobs, nextPrices] = await Promise.all([
        getWooCommerceProductState(product.id, signal),
        getWooCommerceProductJobs(product.id, signal),
        getChannelPrices(product.id, signal).then((result) => result.prices),
      ]);
      if (!signal?.aborted) { setState(nextState); setJobs(nextJobs); setPrices(nextPrices); }
    } catch (cause) {
      if (!signal?.aborted) setError(productWriteErrorMessage(cause, 'Không tải được trạng thái WooCommerce.'));
    } finally {
      if (!signal?.aborted && !silent) setLoading(false);
    }
  }, [product.id]);

  useEffect(() => {
    const controller = new AbortController();
    setState(null); setJobs([]); setNotice(null); setPending(null); setHistoryOpen(false);
    void refresh(controller.signal);
    return () => controller.abort();
  }, [refresh, product.productVersion, priceRefreshKey]);

  useEffect(() => {
    if (wizardMode) return;
    const controller = new AbortController();
    void (async () => {
      try {
        const status = await getWooCommerceStatus(controller.signal);
        if (!controller.signal.aborted) {
          setChannelId(status.channel_id ?? null);
          setStoreLabel(status.store_name?.trim() || status.store_origin || status.site_url || 'WooCommerce');
        }
      } catch {
        if (!controller.signal.aborted) setChannelId(null);
      }
    })();
    return () => controller.abort();
  }, [wizardMode]);

  const latest = jobs[0];
  const inProgress = Boolean(latest && ['pending', 'processing', 'retrying'].includes(latest.state));
  useEffect(() => {
    if (!inProgress) return;
    const controller = new AbortController();
    const timer = window.setInterval(() => { void refresh(controller.signal, true); }, 3000);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [inProgress, latest?.id, refresh]);

  const wooPrices = new Map(prices.filter((row) => row.channel_code === 'woocommerce').map((row) => [row.variant_id, row]));
  const ready = product.currency === 'VND' && product.status !== 'archived' && product.variants.length > 0 &&
    product.variants.every((variant) => {
      const channelPrice = wooPrices.get(variant.id);
      const amount = channelPrice?.override_amount == null ? variant.priceMinor : Number(channelPrice.override_amount);
      return variant.isActive && variant.sku.trim().length > 0 && amount !== null && Number.isSafeInteger(amount) && amount > 0 &&
        (channelPrice?.override_amount == null || channelPrice.currency === product.currency);
    });
  const writable = canWrite && Boolean(state?.channel_connected && state.product_write_enabled) && ready && !loading && !busy && !inProgress;
  const mapped = Boolean(state?.remote_product_id && state.mapping_state === 'mapped');
  const needsRecovery = !mapped && (state?.mapping_state === 'conflict' || state?.publication_state === 'conflict');
  const canPublish = writable && mapped && product.status === 'active' && state?.inventory_write_enabled &&
    ['draft', 'private', 'pending'].includes(state?.publication_state ?? '');
  const canCreateDraft = writable && !mapped && state?.publication_state !== 'published';
  const canUpdateCatalog = writable && mapped;
  const canUnpublish = writable && mapped && state?.publication_state === 'published';

  const draftBlocker = !canWrite ? 'Bạn không có quyền quản lý sản phẩm trên kênh này.'
    : !ready ? 'Mỗi SKU cần giá Core hoặc giá riêng WooCommerce lớn hơn 0, đúng tiền VND.'
      : loading ? 'Đang kiểm tra kết nối WooCommerce.'
        : error ? 'Không đọc được trạng thái WooCommerce. Hãy tải lại rồi kiểm tra lại.'
          : !state?.channel_connected ? 'WooCommerce chưa được kết nối hoặc xác minh.'
            : !state.product_write_enabled ? 'Tài khoản hiện chưa cho phép OctoFlow tạo sản phẩm trên WooCommerce.'
              : state.publication_state === 'published' ? 'Sản phẩm đã có trên website. Hãy quản lý sản phẩm hiện tại để tránh tạo trùng.'
                : '';

  useEffect(() => {
    if (wizardMode) {
      onDraftReadinessChange?.(writable, draftBlocker || undefined);
      onDraftSubmitReady?.(writable ? () => execute('sync') : null);
    }
  }, [draftBlocker, onDraftReadinessChange, onDraftSubmitReady, wizardMode, writable]);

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
        setNotice(action === 'publish' ? 'Đã gửi yêu cầu đăng bán. OctoFlow đang bật quản lý tồn kho và xác minh trên WooCommerce.' :
          `Đã xếp tác vụ ${queued.operation} cho phiên bản Core ${queued.product_version}.`);
        if (wizardMode && action === 'sync') onDraftQueued?.(queued);
      }
      setPending(null);
      await refresh();
    } catch (cause) {
      setError(productWriteErrorMessage(cause, 'Không thể xếp tác vụ WooCommerce.'));
      if (wizardMode && action === 'sync') throw cause;
    } finally {
      setBusy(false);
    }
  };
  const submit = () => void execute(pending);

  const blockReason = !canWrite ? 'Tài khoản của bạn chưa có quyền quản lý sản phẩm trên WooCommerce.'
    : !ready ? 'Mỗi SKU cần giá Core hoặc giá riêng WooCommerce lớn hơn 0, đúng tiền VND.'
      : loading ? 'Đang đọc trạng thái WooCommerce.'
        : error ? 'Không xác minh được trạng thái WooCommerce.'
          : !state?.channel_connected ? 'Hãy kết nối và xác minh đúng cửa hàng WooCommerce.'
            : !state.product_write_enabled ? 'Tài khoản hiện chưa cho phép OctoFlow tạo sản phẩm trên WooCommerce.'
              : null;
  const latestTone = latest ? stateTone(latest.state) : 'neutral';
  const retryable = Boolean(latest && latest.state === 'failed' && latest.safe_error_code !== 'MAPPING_CONFLICT');
  const inventoryActivation = state?.inventory_activation_state ?? 'inactive';
  const activatingInventory = inProgress && ['publish', 'inventory_activate'].includes(latest?.operation ?? '');
  const inventoryLabel = inventoryActivation === 'active' ? 'Đã bật theo dõi'
    : inventoryActivation === 'activation_pending' || activatingInventory ? 'Đang bật và xác minh'
      : ['activation_failed', 'conflict'].includes(inventoryActivation) || state?.publication_state === 'published' ? 'Cần kiểm tra'
        : 'Chưa bật theo dõi';
  const inventoryTone = inventoryActivation === 'active' ? 'success'
    : inventoryActivation === 'activation_pending' || activatingInventory ? 'warning'
      : ['activation_failed', 'conflict'].includes(inventoryActivation) || state?.publication_state === 'published' ? 'danger'
        : 'neutral';
  const inventoryJob = jobs.find((job) => ['publish', 'inventory_activate'].includes(job.operation));
  const inventorySyncLabel = inventoryJob ? wooStateLabel(inventoryJob.state)
    : inventoryActivation === 'active' ? 'Chờ xác minh từng SKU'
      : 'Chưa đồng bộ';
  const showInventorySync = !wizardMode && Boolean(channelId) && (
    state?.publication_state === 'published' ||
    ['active', 'activation_pending', 'activation_failed', 'conflict'].includes(inventoryActivation) ||
    jobs.some((job) => job.operation === 'publish' && ['failed', 'conflict', 'blocked'].includes(job.state))
  );

  return <Card className="grid gap-4 p-5" aria-label="Thông tin sản phẩm WooCommerce">
    <header className="flex flex-wrap items-center justify-between gap-3 border-b border-outline-variant/50 pb-4">
      <div className="flex min-w-0 items-center gap-3">
        <span className="grid size-10 shrink-0 place-items-center rounded-lg bg-channel-paper text-carbon"><ChannelBrandIcon code="woocommerce" /></span>
        <div className="min-w-0">
          <h2 className="truncate font-body text-base font-semibold text-on-surface">{storeLabel}</h2>
          <p className="mt-1 font-body text-caption text-graphite">{state?.channel_connected ? 'Đã kết nối' : loading ? 'Đang kiểm tra kết nối' : 'Chưa kết nối'}</p>
        </div>
      </div>
      <StatusBadge tone={state ? stateTone(state.publication_state) : 'neutral'}>{state ? publicationLabels[state.publication_state] ?? 'Đang cập nhật' : 'Đang tải trạng thái'}</StatusBadge>
    </header>

    {error ? <p role="alert" className="rounded-control bg-error-container/40 px-3 py-2 text-sm text-error">{error}</p> : null}
    {notice ? <p role="status" className="rounded-control bg-badge-progress-bg px-3 py-2 text-sm text-badge-progress-text">{notice}</p> : null}

    {state ? <>
      <dl className="grid gap-2 border-b border-outline-variant/50 pb-3 sm:grid-cols-2 xl:grid-cols-4">
        <PublicationStatus label="Ghép mã sản phẩm" value={mappingLabels[state.mapping_state] ?? 'Đang cập nhật'} state={state.mapping_state} />
        <PublicationStatus label="Thông tin và giá" value={syncLabels[state.catalog_sync_state] ?? 'Đang cập nhật'} state={state.catalog_sync_state} />
        <PublicationStatus label="Theo dõi tồn" value={inventoryLabel} state={inventoryTone === 'success' ? 'active' : inventoryTone === 'warning' ? 'activation_pending' : inventoryTone === 'danger' ? 'activation_failed' : 'inactive'} />
        <PublicationStatus label="Đồng bộ tồn theo SKU" value={inventorySyncLabel} state={inventoryJob?.state ?? (inventoryActivation === 'active' ? 'verification_pending' : 'not_synced')} />
      </dl>
      <p className="text-caption leading-5 text-graphite">Ghép mã liên kết SKU Core với WooCommerce; thông tin và giá là kết quả đồng bộ gần nhất. OctoFlow tự bật theo dõi tồn khi đăng bán rồi đọc lại từng SKU; bạn không cần bật thủ công.</p>

      {!wizardMode ? <section className="grid gap-3 rounded-lg bg-channel-paper p-4" aria-label="Thao tác WooCommerce">
        <div className="grid gap-3 lg:grid-cols-3">
          <ActionCard title="Thông tin sản phẩm" description="Tạo bản nháp hoặc cập nhật thông tin và giá trên WooCommerce.">
            <Button className="w-full justify-start" variant={!mapped ? 'primary' : 'secondary'} disabled={!canCreateDraft} loading={busy && !mapped} onClick={() => void execute('sync')}>{needsRecovery ? 'Kiểm tra lại bản nháp' : 'Tạo bản nháp'}</Button>
            <Button className="w-full justify-start" variant="secondary" disabled={!canUpdateCatalog} loading={busy && mapped} onClick={() => void execute('sync')}>Cập nhật thông tin và giá</Button>
          </ActionCard>

          <ActionCard title="Tồn kho" description="Theo dõi số lượng của từng SKU trên WooCommerce.">
            <p className="text-xs leading-5 text-graphite">{inventoryActivation === 'active' ? 'WooCommerce đã bật theo dõi tồn. OctoFlow tiếp tục đọc lại từng SKU để xác minh.' : 'Khi đăng bán, OctoFlow tự bật theo dõi với số lượng an toàn 0, xác minh rồi đồng bộ tồn Core. Không cần thao tác thủ công.'}</p>
            {channelId ? <a className="text-xs font-semibold text-octo-ember underline underline-offset-2 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-octo-ember" href={`/channels/${channelId}?tab=inventory`}>Xem và đồng bộ số lượng theo SKU</a> : null}
          </ActionCard>

          <ActionCard title="Bán hàng" description="Đăng sản phẩm lên WooCommerce hoặc ngừng bán và chuyển lại thành bản nháp.">
            <Button className="w-full justify-start" disabled={!canPublish} onClick={() => setPending('publish')}>Đăng bán</Button>
            <Button className="w-full justify-start" variant="secondary" disabled={!canUnpublish} onClick={() => setPending('draft')}>Ngừng bán</Button>
          </ActionCard>
        </div>
        {blockReason ? <p className="text-xs leading-5 text-graphite">{blockReason}</p> : null}
        {mapped && state.publication_state !== 'published' && !state.inventory_write_enabled ? <p className="text-xs leading-5 text-error">Kết nối WooCommerce cần bật quyền cập nhật tồn kho trước khi đăng bán.</p> : null}
        {!mapped && state.channel_connected ? <p className="text-xs leading-5 text-graphite">{needsRecovery ? 'Bản nháp WooCommerce chưa được liên kết chắc chắn. Dùng “Kiểm tra lại bản nháp” để đối soát.' : 'Tạo bản nháp trước. Sau khi thông tin và giá được xác minh, bạn có thể đăng bán.'}</p> : null}
        {mapped && product.status !== 'active' ? <p className="text-xs leading-5 text-graphite">Sản phẩm Core cần ở trạng thái đang hoạt động trước khi đăng bán.</p> : null}
      </section> : <p className="border-t border-outline-variant/50 pt-3 text-xs leading-5 text-graphite">Sản phẩm mới được tạo dưới dạng bản nháp. Tồn kho Core không thay đổi.</p>}

      {state.publication_state === 'published' && inventoryActivation !== 'active' ? <p role="alert" className="rounded-control border border-badge-blocked-text/25 bg-badge-blocked-bg px-3 py-2 text-xs leading-5 text-badge-blocked-text">Sản phẩm đã đăng nhưng WooCommerce chưa xác minh theo dõi tồn. Kiểm tra quyền cập nhật tồn và thử lại tác vụ tồn kho trước khi coi luồng đăng là hoàn tất.</p> : null}
      {state.publication_state === 'published' ? <p role="status" className="text-xs leading-5 text-graphite">Số lượng trên cửa hàng có thể khác hạn mức phân bổ chung của Core. Phần bên dưới chỉ rõ hạn mức, số WooCommerce đọc lại, chênh lệch và cách đồng bộ lại nếu cần.</p> : null}
      {showInventorySync && channelId ? <ProductInventorySync key={`${product.id}:${state.publication_state}:${state.inventory_activation_state}:${inventoryJob?.state ?? ''}`} channelId={channelId} productId={product.id} channelName="WooCommerce" requireListedForActions canWrite={canWrite && state.inventory_write_enabled && !loading && !busy && !inProgress} /> : null}
    </> : loading ? <p role="status" className="text-sm text-graphite">Đang tải trạng thái WooCommerce…</p> : null}

    {latest && (wizardMode || inProgress || latest.safe_error_code || state?.last_error_code) ? <section aria-label="Tác vụ WooCommerce gần nhất" className="grid gap-2 rounded-control bg-surface-container-low p-3">
      <div className="flex flex-wrap items-center gap-2"><strong className="text-sm text-on-surface">{wooOperationLabel(latest.operation)}</strong><StatusBadge tone={latestTone}>{wooStateLabel(latest.state)}</StatusBadge></div>
      <p className="text-xs text-graphite">{inProgress ? 'Tác vụ đang chạy tự động, không cần ai duyệt.' : `Lần thử ${latest.attempt_count}`} · Cập nhật {formatDate(latest.updated_at)}</p>
      {latest.safe_error_code ? <p className="text-xs leading-5 text-error">{wooJobError(latest.safe_error_code, ready)}</p> : null}
      {latest.safe_error_code && !wizardMode ? <Button size="sm" variant="secondary" className="justify-self-start" onClick={() => setHistoryOpen(true)}>Xem lần xử lý</Button> : null}
    </section> : null}

    {!wizardMode ? <footer className="flex justify-end border-t border-outline-variant/50 pt-3">
      <Button size="sm" variant="ghost" aria-expanded={historyOpen} aria-controls={`woo-product-history-${product.id}`} disabled={busy} onClick={() => setHistoryOpen((open) => !open)}>{historyOpen ? 'Ẩn lịch sử' : 'Xem lịch sử'}</Button>
    </footer> : null}
    {!wizardMode && historyOpen ? <section id={`woo-product-history-${product.id}`} className="grid gap-3" aria-label="Lịch sử đăng WooCommerce">
      <h3 className="font-body text-sm font-semibold text-on-surface">Lịch sử thao tác</h3>
      {jobs.length === 0 ? <p className="rounded-lg bg-surface-container-low p-3 text-body-sm text-graphite">Chưa có thao tác nào.</p> : null}
      {jobs.map((job) => <article key={job.id} className="grid gap-2 rounded-lg border border-outline-variant/50 p-3 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2"><strong className="font-body text-body-sm text-on-surface">{wooOperationLabel(job.operation)}</strong><StatusBadge tone={stateTone(job.state)}>{wooStateLabel(job.state)}</StatusBadge></div>
          <p className="mt-1 text-caption text-graphite">{formatDate(job.created_at)} · {job.attempt_count} lần thử</p>
          {job.safe_error_code ? <p className="mt-1 text-caption leading-5 text-error">{wooJobError(job.safe_error_code, ready)} <code className="break-all font-mono">Mã lỗi: {job.safe_error_code}</code></p> : null}
        </div>
        {job.id === latest?.id && retryable && canWrite ? <Button size="sm" variant="secondary" disabled={busy} onClick={() => setPending('retry')}>Thử lại</Button> : null}
      </article>)}
    </section> : null}

    <Modal open={pending !== null && pending !== 'sync'} onClose={() => { if (!busy) setPending(null); }} title={pending === 'retry' ? 'Thử lại cập nhật sản phẩm?' : pending === 'publish' ? 'Đăng sản phẩm lên WooCommerce?' : pending === 'draft' ? 'Ngừng bán sản phẩm?' : 'Xác nhận thao tác?'} description="OctoFlow sẽ kiểm tra kết quả trực tiếp trên WooCommerce và cập nhật trạng thái tại đây." footer={<><Button variant="ghost" disabled={busy} onClick={() => setPending(null)}>Hủy</Button><Button loading={busy} variant={pending === 'draft' ? 'danger' : 'primary'} onClick={() => void submit()}>Xác nhận</Button></>}>
      <p className="text-sm leading-6 text-graphite">{pending === 'publish' ? 'OctoFlow sẽ cập nhật thông tin, bật quản lý tồn kho và đặt số lượng bán tạm trên WooCommerce về 0 để tránh bán vượt tồn. Sau khi đọc lại và xác minh, sản phẩm được mở bán; số lượng Core sẽ được đồng bộ tiếp theo.' : pending === 'draft' ? 'Sản phẩm sẽ ngừng bán trên WooCommerce và chuyển về bản nháp.' : 'Tác vụ lỗi sẽ được xếp lại bằng một khóa yêu cầu mới.'}</p>
    </Modal>
  </Card>;
}

function PublicationStatus({ label, value, state }: { label: string; value: string; state: string }) {
  return <div className="flex items-center justify-between gap-2 sm:block">
    <dt className="font-body text-caption text-graphite">{label}</dt>
    <dd className="mt-1"><StatusBadge tone={stateTone(state)}>{value}</StatusBadge></dd>
  </div>;
}

function ActionCard({ title, description, children }: { title: string; description: string; children: React.ReactNode }) {
  return <div className="grid content-start gap-3 rounded-lg border border-sandstone bg-pure-white p-3">
    <div><h3 className="text-sm font-semibold text-on-surface">{title}</h3><p className="mt-1 text-xs leading-5 text-graphite">{description}</p></div>
    <div className="grid gap-2">{children}</div>
  </div>;
}

function wooOperationLabel(operation: string) {
  return ({ sync: 'Đồng bộ thông tin sản phẩm', publish: 'Đăng bán', draft: 'Chuyển về bản nháp', inventory_activate: 'Bật quản lý tồn kho' } as Record<string, string>)[operation] ?? 'Cập nhật sản phẩm';
}

function wooStateLabel(state: string) { return jobLabels[state] ?? 'Đang cập nhật'; }

function wooJobError(code: string, priceReady = false): string {
  if (code === 'CORE_PRICE_MISSING') return priceReady
    ? 'Lần thử trước chưa dùng được giá riêng đã lưu. Hãy tạo lại bản nháp để máy chủ kiểm tra và đồng bộ giá.'
    : 'SKU chưa có giá Core hoặc giá riêng WooCommerce. Sau khi lưu giá, hãy tạo lại bản nháp.';
  if (code === 'CORE_PRICE_INVALID') return 'Giá hiệu lực của SKU phải là số nguyên dương. Kiểm tra giá Core hoặc giá riêng WooCommerce.';
  if (code === 'CURRENCY_MISMATCH') return 'Giá riêng WooCommerce cần dùng cùng tiền VND với sản phẩm và cửa hàng.';
  if (code === 'PRODUCT_READBACK_MISMATCH') return 'Thông tin đọc lại từ WooCommerce chưa khớp. Hãy kiểm tra lại bản nháp để xác minh liên kết.';
  if (code === 'UPSTREAM_HTTP_ERROR') return 'WooCommerce chưa hoàn tất yêu cầu. Kiểm tra kết nối cửa hàng rồi thử đồng bộ lại.';
  if (code === 'INVENTORY_READBACK_MISMATCH' || code === 'INVENTORY_TRACKING_DRIFT') return 'WooCommerce chưa xác nhận quản lý tồn kho. Sản phẩm chưa được mở bán; hãy kiểm tra lại trước khi thử lại.';
  return productWriteErrorForCode(code) ?? 'Thao tác chưa được xác minh. Hãy kiểm tra trạng thái kết nối và sản phẩm trên cửa hàng.';
}

function formatDate(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' });
}
