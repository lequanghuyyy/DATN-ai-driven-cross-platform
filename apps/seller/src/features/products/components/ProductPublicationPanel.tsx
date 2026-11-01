import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  createProductPublication,
  getProductPublicationHistory,
  listProductPublications,
  previewProductPublication,
  retryProductPublication,
  type ProductChannelPublication,
  type ProductPublicationCollection,
  type ProductPublicationHistory,
  type PublicationPreview,
  type PublicationActionInput,
} from '../../../api/products';
import { listShopifyPublications, type ShopifyPublicationOption } from '../../../api/shopify';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { newIdempotencyKey } from '../product.write';

const publicationLabels: Record<string, string> = {
  not_exported: 'Chưa gửi', draft: 'Bản nháp', preflight_failed: 'Kiểm tra chưa đạt', queued: 'Đang chờ gửi',
  publishing: 'Đang tạo', published: 'Đang bán', unpublished: 'Đã dừng bán', sync_pending: 'Đang đồng bộ',
  sync_failed: 'Đồng bộ thất bại', conflict: 'Có xung đột', verification_pending: 'Chờ xác minh', verified: 'Đã xác minh', blocked: 'Bị chặn',
};
const mappingLabels: Record<string, string> = {
  unmapped: 'Chưa ghép ID', mapped: 'Đã ghép ID', conflict: 'Xung đột ID', verification_pending: 'Chờ xác minh ID', verified: 'Đã xác minh ID',
};
const syncLabels: Record<string, string> = {
  not_synced: 'Chưa gửi', sync_pending: 'Đang chờ', syncing: 'Đang gửi', sync_failed: 'Thất bại',
  conflict: 'Có xung đột', verification_pending: 'Chờ đọc lại', verified: 'Đã đọc lại', blocked: 'Bị chặn',
};
const previewActions: { value: PublicationActionInput['operation']; label: string }[] = [
  { value: 'publish', label: 'Đăng bán' },
  { value: 'unpublish', label: 'Ngừng bán' },
  { value: 'catalog_sync', label: 'Đồng bộ lại catalog' },
  { value: 'price_sync', label: 'Đồng bộ lại giá' },
  { value: 'inventory_sync', label: 'Đồng bộ lại tồn kho' },
  { value: 'inventory_activate', label: 'Bật tracking và location (0 ban đầu)' },
];

function tone(state: string): 'neutral' | 'success' | 'warning' | 'danger' {
  if (['published', 'verified', 'draft', 'mapped'].includes(state)) return 'success';
  if (['sync_failed', 'conflict', 'blocked', 'preflight_failed'].includes(state)) return 'danger';
  if (['queued', 'publishing', 'sync_pending', 'syncing', 'verification_pending'].includes(state)) return 'warning';
  return 'neutral';
}

export function ProductPublicationPanel({ productId, productVersion, canWrite, channelFilter }: {
  productId: string;
  productVersion: number;
  canWrite: boolean;
  channelFilter?: string;
}) {
  const [collection, setCollection] = useState<ProductPublicationCollection | null>(null);
  const [shopifyPublications, setShopifyPublications] = useState<ShopifyPublicationOption[]>([]);
  const [previews, setPreviews] = useState<Record<string, PublicationPreview>>({});
  const [selectedOperations, setSelectedOperations] = useState<Record<string, PublicationActionInput['operation']>>({});
  const [selectedPublicationIDs, setSelectedPublicationIDs] = useState<Record<string, string>>({});
  const [histories, setHistories] = useState<Record<string, ProductPublicationHistory | undefined>>({});
  const [historyOpen, setHistoryOpen] = useState<Record<string, boolean>>({});
  const [busyChannel, setBusyChannel] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const refresh = useCallback(async (signal?: AbortSignal) => {
    const result = await listProductPublications(productId, signal);
    setCollection(result);
  }, [productId]);

  useEffect(() => {
    const controller = new AbortController();
    setCollection(null);
    setShopifyPublications([]);
    setPreviews({});
    setHistories({});
    setHistoryOpen({});
    setSelectedOperations({});
    setSelectedPublicationIDs({});
    setError(null);
    void refresh(controller.signal).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'Không thể tải trạng thái theo kênh.');
    });
    return () => controller.abort();
  }, [refresh, productVersion]);

  const channels = useMemo(() => (collection?.channels ?? []).filter((channel) => !channelFilter || channel.channel_id === channelFilter), [channelFilter, collection]);

  useEffect(() => {
    if (!channels.some((channel) => channel.channel_code === 'shopify')) return;
    const controller = new AbortController();
    void listShopifyPublications(controller.signal).then(setShopifyPublications).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : 'Không thể đọc các kênh đăng Shopify.');
    });
    return () => controller.abort();
  }, [channels]);

  useEffect(() => {
    if (!collection) return;
    setSelectedPublicationIDs((current) => {
      const next = { ...current };
      for (const channel of collection.channels) {
        if (channel.remote_publication_id && !next[channel.channel_id]) next[channel.channel_id] = channel.remote_publication_id;
      }
      return next;
    });
  }, [collection]);

  const runPreview = async (channel: ProductChannelPublication, operation: PublicationActionInput['operation']) => {
    setBusyChannel(channel.channel_id);
    setError(null);
    setNotice(null);
    try {
      const preview = await previewProductPublication(productId, {
        channel_id: channel.channel_id, operation, expected_product_version: productVersion,
        ...(['publish', 'unpublish'].includes(operation) && selectedPublicationIDs[channel.channel_id]
          ? { publication_id: selectedPublicationIDs[channel.channel_id] }
          : {}),
      });
      setPreviews((current) => ({ ...current, [`${channel.channel_id}:${operation}`]: preview }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không thể kiểm tra điều kiện đăng sản phẩm.');
    } finally {
      setBusyChannel(null);
    }
  };

  const createLifecycleAction = async (channel: ProductChannelPublication, operation: PublicationActionInput['operation']) => {
    const preview = previews[`${channel.channel_id}:${operation}`];
    const publicationId = selectedPublicationIDs[channel.channel_id];
    if (!preview?.supported || !preview.ready || !canWrite) return;
    const confirmation = operation === 'publish'
      ? 'Đăng sản phẩm Core đang chọn lên đúng publication Shopify này? Shopify có thể chuyển sản phẩm sang ACTIVE. Tồn kho ban đầu không lấy từ on_hand.'
      : operation === 'unpublish'
        ? 'Ngừng bán sản phẩm khỏi publication Shopify này? Sản phẩm Shopify vẫn được giữ lại và tồn Core không thay đổi.'
        : 'Bật theo dõi tồn cho các biến thể và kích hoạt location Shopify đã cấu hình với available/on_hand bằng 0? OctoFlow không gửi tồn vật lý trong bước này.';
    if (!window.confirm(confirmation)) return;
    setBusyChannel(channel.channel_id);
    setError(null);
    setNotice(null);
    try {
      const result = await createProductPublication(productId, {
        channel_id: channel.channel_id,
        operation,
        expected_product_version: productVersion,
        confirm: true,
        ...(['publish', 'unpublish'].includes(operation) ? { publication_id: publicationId } : {}),
      }, newIdempotencyKey(`publication-${operation}`));
      setNotice(result.state === 'preflight_failed' ? 'Yêu cầu đã được lưu nhưng bước kiểm tra chưa đạt.' : 'Đã lưu thao tác đã xác nhận. Kênh sẽ được đọc lại trước khi trạng thái được xác nhận.');
      setPreviews((current) => { const next = { ...current }; delete next[`${channel.channel_id}:${operation}`]; return next; });
      setHistories((current) => ({ ...current, [channel.channel_id]: undefined }));
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không thể gửi thao tác Shopify đã xác nhận.');
    } finally {
      setBusyChannel(null);
    }
  };

  const createDraft = async (channel: ProductChannelPublication) => {
    const preview = previews[`${channel.channel_id}:draft`];
    if (!preview?.supported || !preview.ready || !canWrite) return;
    setBusyChannel(channel.channel_id);
    setError(null);
    setNotice(null);
    try {
      const result = await createProductPublication(productId, {
        channel_id: channel.channel_id, operation: 'draft', expected_product_version: productVersion,
      }, newIdempotencyKey('publication-draft'));
      setPreviews((current) => {
        const next = { ...current };
        delete next[`${channel.channel_id}:draft`];
        return next;
      });
      setNotice(result.state === 'preflight_failed' ? 'Yêu cầu đã được lưu nhưng bước kiểm tra chưa đạt.' : 'Đã lưu yêu cầu tạo bản nháp; trạng thái sẽ cập nhật sau khi kênh đọc lại.');
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không thể gửi yêu cầu tạo bản nháp.');
    } finally {
      setBusyChannel(null);
    }
  };

  const toggleHistory = async (channel: ProductChannelPublication) => {
    const open = !historyOpen[channel.channel_id];
    setHistoryOpen((current) => ({ ...current, [channel.channel_id]: open }));
    if (open && !histories[channel.channel_id]) {
      try {
        const history = await getProductPublicationHistory(productId, channel.channel_id);
        setHistories((current) => ({ ...current, [channel.channel_id]: history }));
      } catch (cause) {
        setError(cause instanceof Error ? cause.message : 'Không thể tải lịch sử đăng sản phẩm.');
      }
    }
  };

  const retry = async (channel: ProductChannelPublication, requestId: string) => {
    const confirmed = window.confirm('Thử gửi lại bản nháp lên kênh này? Hệ thống sẽ kiểm tra lại phiên bản sản phẩm trước khi xếp hàng.');
    if (!confirmed) return;
    setBusyChannel(channel.channel_id);
    setError(null);
    setNotice(null);
    try {
      await retryProductPublication(productId, channel.channel_id, requestId, newIdempotencyKey('publication-retry'));
      setNotice('Đã xác nhận và xếp hàng lần thử lại.');
      setHistories((current) => ({ ...current, [channel.channel_id]: undefined }));
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không thể gửi yêu cầu thử lại.');
    } finally {
      setBusyChannel(null);
    }
  };

  return (
    <Card role="region" className="grid gap-5 p-5" aria-label="Quản lý đăng sản phẩm đa kênh">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <p className="font-body text-caption font-bold uppercase tracking-[0.12em] text-primary">ĐIỀU PHỐI KÊNH</p>
          <h2 className="mt-1 font-display text-xl font-bold text-on-surface">Đăng và đồng bộ sản phẩm</h2>
          <p className="mt-1 max-w-3xl font-body text-body-sm leading-6 text-graphite">Trạng thái đăng bán, ánh xạ, dữ liệu catalog và tồn kho được theo dõi riêng. Tạo bản nháp không thay đổi số lượng trong kho.</p>
        </div>
        <StatusBadge tone="neutral">Phiên bản Core {collection?.product_version ?? productVersion}</StatusBadge>
      </div>

      {error ? <p role="alert" className="rounded-control bg-error-container px-3 py-2 font-body text-body-sm text-error">{error}</p> : null}
      {notice ? <p role="status" className="rounded-control bg-badge-progress-bg px-3 py-2 font-body text-body-sm text-badge-progress-text">{notice}</p> : null}
      {!collection && !error ? <p className="font-body text-body-sm text-graphite">Đang tải trạng thái kênh…</p> : null}
      {collection?.channels.length === 0 ? <p className="rounded-control bg-surface-container-low p-3 font-body text-body-sm text-graphite">Chưa có kênh website hoặc marketplace để đăng sản phẩm.</p> : null}

      <div className="grid gap-3">
        {channels.map((channel) => {
          const preview = previews[`${channel.channel_id}:draft`];
          const selectedOperation = selectedOperations[channel.channel_id] ?? 'publish';
          const selectedPreview = previews[`${channel.channel_id}:${selectedOperation}`];
          const selectedPublicationID = selectedPublicationIDs[channel.channel_id] ?? '';
          const history = histories[channel.channel_id];
          const isBusy = busyChannel === channel.channel_id;
          return (
            <article key={channel.channel_id} className="grid gap-4 rounded-card border border-outline-variant/60 bg-surface-container-low p-4">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                  <h3 className="font-body text-body-md font-bold text-on-surface">{channel.channel_name}</h3>
                  <p className="mt-0.5 font-body text-caption text-graphite">{channel.channel_code} · {channel.environment} · kết nối {channel.connection_state}</p>
                </div>
                <StatusBadge tone={tone(channel.publication_state)}>{publicationLabels[channel.publication_state] ?? channel.publication_state}</StatusBadge>
              </div>

              <dl className="grid gap-2 sm:grid-cols-3">
                <div><dt className="font-body text-caption text-graphite">Ánh xạ</dt><dd className="mt-1"><StatusBadge tone={tone(channel.mapping_state)}>{mappingLabels[channel.mapping_state] ?? channel.mapping_state}</StatusBadge></dd></div>
                <div><dt className="font-body text-caption text-graphite">Catalog và giá</dt><dd className="mt-1"><StatusBadge tone={tone(channel.catalog_sync_state)}>{syncLabels[channel.catalog_sync_state] ?? channel.catalog_sync_state}</StatusBadge></dd></div>
                <div><dt className="font-body text-caption text-graphite">Tồn kho kênh</dt><dd className="mt-1"><StatusBadge tone={tone(channel.inventory_sync_state)}>{syncLabels[channel.inventory_sync_state] ?? channel.inventory_sync_state}</StatusBadge></dd></div>
              </dl>

              {channel.last_error_code ? <p className="font-body text-caption text-error">Mã cần xử lý: <code>{channel.last_error_code}</code></p> : null}
              <div className="flex flex-wrap items-center gap-2">
                <Button size="sm" variant="secondary" disabled={!canWrite || !channel.can_create_draft || isBusy} onClick={() => void runPreview(channel, 'draft')}>
                  {isBusy ? 'Đang kiểm tra…' : 'Kiểm tra tạo bản nháp'}
                </Button>
              {preview?.ready && preview.supported && ['not_exported', 'preflight_failed'].includes(channel.publication_state) ? <Button size="sm" disabled={!canWrite || isBusy} onClick={() => void createDraft(channel)}>
                  Tạo bản nháp {channel.channel_code === 'shopify' ? 'Shopify' : 'trên kênh'}
                </Button> : null}
                <label className="flex min-h-9 items-center gap-2 rounded-control border border-outline-variant bg-white px-2 font-body text-caption text-on-surface">
                  <span>Thao tác</span>
                  <select aria-label={`Chọn thao tác xem trước ${channel.channel_name}`} className="min-h-8 max-w-48 bg-transparent text-body-sm" value={selectedOperation} onChange={(event) => setSelectedOperations((current) => ({ ...current, [channel.channel_id]: event.target.value as PublicationActionInput['operation'] }))}>
                    {previewActions.map((action) => <option key={action.value} value={action.value}>{action.label}</option>)}
                  </select>
                </label>
                {channel.channel_code === 'shopify' && ['publish', 'unpublish'].includes(selectedOperation) ? <label className="flex min-h-9 items-center gap-2 rounded-control border border-outline-variant bg-white px-2 font-body text-caption text-on-surface">
                  <span>Publication Shopify</span>
                  <select aria-label={`Chọn publication Shopify ${channel.channel_name}`} className="min-h-8 max-w-56 bg-transparent text-body-sm" value={selectedPublicationID} onChange={(event) => {
                    const value = event.target.value;
                    setSelectedPublicationIDs((current) => ({ ...current, [channel.channel_id]: value }));
                    setPreviews((current) => { const next = { ...current }; delete next[`${channel.channel_id}:publish`]; delete next[`${channel.channel_id}:unpublish`]; return next; });
                  }}>
                    <option value="">Chọn publication</option>
                    {shopifyPublications.map((publication) => <option key={publication.id} value={publication.id}>{publication.name}</option>)}
                  </select>
                </label> : null}
                <Button size="sm" variant="secondary" disabled={isBusy} onClick={() => void runPreview(channel, selectedOperation)}>Xem trước thao tác</Button>
                {selectedPreview?.supported && selectedPreview.ready && ['publish', 'unpublish', 'inventory_activate'].includes(selectedOperation) ? <Button size="sm" disabled={!canWrite || isBusy} onClick={() => void createLifecycleAction(channel, selectedOperation)}>
                  {selectedOperation === 'publish' ? 'Xác nhận đăng bán' : selectedOperation === 'unpublish' ? 'Xác nhận ngừng bán' : 'Xác nhận bật tracking'}
                </Button> : null}
                <Button size="sm" variant="ghost" aria-expanded={historyOpen[channel.channel_id] ?? false} disabled={isBusy} onClick={() => void toggleHistory(channel)}>
                  {historyOpen[channel.channel_id] ? 'Ẩn lịch sử' : 'Lịch sử'}
                </Button>
                {channel.channel_code === 'shopify' ? <span className="font-body text-caption text-graphite">Đăng bán, ngừng bán và bật tracking cần xác nhận riêng; kích hoạt location không gửi số lượng Core.</span> : null}
              </div>

              {preview ? <div role="region" className="grid gap-2 rounded-control border border-outline-variant/50 bg-white p-3" aria-label={`Kết quả kiểm tra ${channel.channel_name}`}>
                <strong className="font-body text-body-sm text-on-surface">{preview.ready ? 'Đủ điều kiện tạo bản nháp' : 'Cần xử lý trước khi tiếp tục'}</strong>
                {!preview.supported && preview.issues.length === 0 ? <p className="font-body text-caption text-graphite">Thao tác này chưa được connector thực hiện.</p> : null}
                {preview.issues.map((issue) => <p key={`${issue.code}-${issue.field ?? ''}`} className="font-body text-caption text-error"><code>{issue.code}</code> · {issue.message}</p>)}
              </div> : null}
              {selectedPreview ? <div role="region" className="grid gap-2 rounded-control border border-outline-variant/50 bg-white p-3" aria-label={`Kết quả xem trước ${channel.channel_name}`}>
                <strong className="font-body text-body-sm text-on-surface">{previewActions.find((action) => action.value === selectedOperation)?.label}: {selectedPreview.supported && selectedPreview.ready ? 'đủ điều kiện' : 'chưa thể thực hiện'}</strong>
                {selectedPreview.issues.map((issue) => <p key={`${issue.code}-${issue.field ?? ''}`} className="font-body text-caption text-error"><code>{issue.code}</code> · {issue.message}</p>)}
              </div> : null}

              {historyOpen[channel.channel_id] ? <div className="grid gap-3 border-t border-outline-variant/50 pt-3" aria-label={`Lịch sử ${channel.channel_name}`}>
                {!history ? <p className="font-body text-caption text-graphite">Đang tải lịch sử…</p> : history.requests.length === 0 ? <p className="font-body text-caption text-graphite">Chưa có yêu cầu đăng sản phẩm.</p> : null}
                {history?.requests.map((request) => <div key={request.id} className="flex flex-wrap items-center justify-between gap-2 rounded-control bg-white p-3">
                  <div className="min-w-0">
                    <p className="font-body text-body-sm font-semibold text-on-surface">{request.operation} · {request.state} · bản Core {request.product_version}</p>
                    <p className="mt-1 break-all font-mono text-caption text-graphite">{request.correlation_id} · {new Date(request.created_at).toLocaleString('vi-VN')}</p>
                    {request.last_error_code ? <p className="mt-1 font-body text-caption text-error">{request.last_error_code}</p> : null}
                  </div>
                  {canWrite && request.operation === 'draft' && ['sync_failed', 'blocked'].includes(request.state) ? <Button size="sm" variant="secondary" disabled={isBusy} onClick={() => void retry(channel, request.id)}>Thử lại</Button> : null}
                </div>)}
                {history && history.attempts.length > 0 ? <div className="grid gap-2" aria-label={`Các lần thử ${channel.channel_name}`}>
                  <strong className="font-body text-caption text-on-surface">Các lần thực hiện</strong>
                  {history.attempts.map((attempt) => <div key={attempt.id} className="flex flex-wrap items-center justify-between gap-2 font-body text-caption text-graphite">
                    <span>Lần {attempt.attempt_number} · {attempt.state}{attempt.safe_error_code ? ` · ${attempt.safe_error_code}` : ''}</span>
                    <time dateTime={attempt.created_at}>{new Date(attempt.created_at).toLocaleString('vi-VN')}</time>
                  </div>)}
                </div> : null}
                {history && history.evidence.length > 0 ? <div className="grid gap-1" aria-label={`Bằng chứng ${channel.channel_name}`}>
                  <strong className="font-body text-caption text-on-surface">Bằng chứng đã lưu</strong>
                  {history.evidence.map((evidence) => <p key={evidence.id} className="font-body text-caption text-graphite"><code>{evidence.evidence_type}</code> · {new Date(evidence.recorded_at).toLocaleString('vi-VN')}</p>)}
                </div> : null}
              </div> : null}
            </article>
          );
        })}
      </div>
    </Card>
  );
}
