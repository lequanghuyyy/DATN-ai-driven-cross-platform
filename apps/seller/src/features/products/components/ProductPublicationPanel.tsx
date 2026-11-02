import { useCallback, useEffect, useMemo, useState } from 'react';
import { ApiRequestError, presentApiError } from '../../../core/api-error';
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
  { value: 'inventory_activate', label: 'Bật theo dõi tồn kho' },
];
const operationLabels: Record<PublicationActionInput['operation'], string> = {
  draft: 'Tạo bản nháp', publish: 'Đăng bán', unpublish: 'Ngừng bán', catalog_sync: 'Đồng bộ danh mục',
  price_sync: 'Đồng bộ giá', inventory_sync: 'Đồng bộ tồn kho', inventory_activate: 'Bật theo dõi tồn kho',
};
const connectionLabels: Record<string, string> = { connected: 'Đã kết nối', disconnected: 'Chưa kết nối', error: 'Cần xử lý', syncing: 'Đang kết nối' };
const requestStateLabels: Record<string, string> = {
  queued: 'Đã tiếp nhận', publishing: 'Đang xử lý', published: 'Đang bán', unpublished: 'Đã ngừng bán',
  verified: 'Đã xác minh', completed: 'Hoàn tất', sync_pending: 'Đang đồng bộ', sync_failed: 'Đồng bộ thất bại',
  preflight_failed: 'Cần bổ sung thông tin', blocked: 'Bị chặn', conflict: 'Có xung đột', failed: 'Thất bại',
};

const publicationIssueMessages: Record<string, string> = {
  CHANNEL_OPERATION_UNSUPPORTED: 'Kênh bán này chưa hỗ trợ thao tác đã chọn.',
  CHANNEL_NOT_CONNECTED: 'Kênh chưa kết nối hoặc chưa được xác minh. Hãy kiểm tra kết nối trước khi gửi sản phẩm.',
  SHOPIFY_CONNECTION_NOT_VERIFIED: 'Chưa xác minh được cửa hàng Shopify. Hãy kiểm tra kết nối và thông tin shop rồi thử lại.',
  SHOPIFY_PRODUCT_WRITE_SCOPE_MISSING: 'Cửa hàng chưa cấp đủ quyền để gửi thông tin sản phẩm. Hãy cập nhật quyền kết nối Shopify.',
  SHOPIFY_PUBLICATION_SCOPE_MISSING: 'Cửa hàng chưa cấp quyền quản lý nơi đăng bán. Hãy cập nhật quyền kết nối Shopify.',
  SHOPIFY_PUBLICATION_REQUIRED: 'Hãy chọn một nơi đăng bán đang có trong cửa hàng Shopify.',
  SHOPIFY_INVENTORY_SCOPE_MISSING: 'Cửa hàng chưa cấp đủ quyền đọc và cập nhật tồn kho. Hãy kiểm tra quyền kết nối và địa điểm quản lý hàng.',
  PRODUCT_NOT_PUBLISHABLE: 'Sản phẩm đang ngừng kinh doanh. Hãy mở lại sản phẩm trong OctoFlow trước khi đăng.',
  CURRENCY_MISMATCH: 'Đơn vị tiền tệ của sản phẩm cần khớp với cửa hàng bán.',
  PRODUCT_VARIANTS_REQUIRED: 'Sản phẩm chưa có mẫu mã kèm SKU hợp lệ. Hãy thêm ít nhất một mẫu mã trước khi đăng.',
  PRODUCT_VARIANTS_INCOMPLETE: 'Một số mẫu mã còn thiếu SKU, màu sắc, kích cỡ hoặc giá hợp lệ. Hãy hoàn thiện thông tin rồi thử lại.',
  MAPPING_CONFLICT: 'Thông tin liên kết sản phẩm trên kênh đang bị trùng hoặc xung đột. Hãy kiểm tra phần ghép SKU.',
  REMOTE_OWNERSHIP_CONFLICT: 'Mã sản phẩm đã lưu trên kênh không khớp với sản phẩm này. Hãy đối soát liên kết trước khi gửi lại.',
  SHOPIFY_CATALOG_NOT_VERIFIED: 'Chưa xác minh được sản phẩm trên Shopify. Hãy gửi thông tin sản phẩm trước, sau đó kiểm tra lại sản phẩm trên cửa hàng.',
  SHOPIFY_MAPPING_NOT_READY: 'Chưa sẵn sàng đăng bán: cần bật theo dõi tồn kho và xác minh địa điểm quản lý hàng cho từng mẫu mã.',
  SHOPIFY_PUBLICATION_NOT_OWNED: 'Hãy chọn nơi đăng bán hiện do OctoFlow quản lý trước khi ngừng bán.',
  SHOPIFY_INVENTORY_MAPPING_REQUIRED: 'Chưa liên kết được mã hàng tồn kho cho từng SKU. Hãy gửi sản phẩm lên Shopify và xác minh các mã hàng trước.',
  PRODUCT_PUBLIC_IMAGE_URL_REQUIRED: 'Ảnh sản phẩm cần có đường dẫn HTTPS công khai trước khi đăng lên eBay.',
  CHANNEL_CONNECTION_ERROR: 'Kết nối kênh đang gặp sự cố. Hãy kiểm tra kết nối rồi thử lại.',
};

function publicationIssueMessage(issue: { code: string; message: string }): string {
  return publicationIssueMessages[issue.code] ?? 'Chưa đủ điều kiện để thực hiện thao tác. Hãy kiểm tra thông tin sản phẩm và kết nối kênh rồi thử lại.';
}
function userError(cause: unknown, fallback: string): string {
  return cause instanceof ApiRequestError ? presentApiError(cause).detail : fallback;
}

function formattedTime(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' });
}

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
      if (!controller.signal.aborted) setError(userError(cause, 'Không thể tải trạng thái sản phẩm. Hãy thử lại.'));
    });
    return () => controller.abort();
  }, [refresh, productVersion]);

  const channels = useMemo(() => (collection?.channels ?? []).filter((channel) => !channelFilter || channel.channel_id === channelFilter), [channelFilter, collection]);

  useEffect(() => {
    if (!channels.some((channel) => channel.channel_code === 'shopify')) return;
    const controller = new AbortController();
    void listShopifyPublications(controller.signal).then(setShopifyPublications).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(userError(cause, 'Không thể tải danh sách nơi đăng. Hãy thử lại.'));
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
      setError(userError(cause, 'Không thể kiểm tra điều kiện lúc này. Hãy thử lại.'));
    } finally {
      setBusyChannel(null);
    }
  };

  const createLifecycleAction = async (channel: ProductChannelPublication, operation: PublicationActionInput['operation']) => {
    const preview = previews[`${channel.channel_id}:${operation}`];
    const publicationId = selectedPublicationIDs[channel.channel_id];
    if (!preview?.supported || !preview.ready || !canWrite) return;
    const confirmation = operation === 'publish'
      ? 'Đăng sản phẩm lên nơi bán đã chọn? Hãy kiểm tra lại nội dung trước khi xác nhận.'
      : operation === 'unpublish'
        ? 'Ngừng bán sản phẩm trên kênh này? Dữ liệu sản phẩm và tồn kho trong OctoFlow sẽ được giữ nguyên.'
        : operation === 'catalog_sync'
          ? 'Cập nhật thông tin sản phẩm trên kênh bán?'
          : operation === 'price_sync'
            ? 'Đồng bộ giá bán hiện tại lên kênh?'
            : operation === 'inventory_sync'
              ? 'Cập nhật số lượng có thể bán trên kênh? Số tồn trong OctoFlow sẽ không thay đổi.'
              : 'Bật theo dõi tồn kho cho sản phẩm trên kênh? Số lượng ban đầu sẽ là 0.';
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
      setNotice(result.state === 'preflight_failed' ? 'Yêu cầu đã nhận nhưng còn điều kiện cần xử lý.' : 'Đã gửi yêu cầu lên kênh.');
      setPreviews((current) => { const next = { ...current }; delete next[`${channel.channel_id}:${operation}`]; return next; });
      setHistories((current) => ({ ...current, [channel.channel_id]: undefined }));
      await refresh();
    } catch (cause) {
      setError(userError(cause, 'Không thể gửi thao tác lên kênh. Hãy thử lại.'));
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
      setNotice(result.state === 'preflight_failed' ? 'Yêu cầu đã nhận nhưng còn điều kiện cần xử lý.' : 'Đã gửi yêu cầu tạo bản nháp.');
      await refresh();
    } catch (cause) {
      setError(userError(cause, 'Không thể tạo bản nháp lúc này. Hãy thử lại.'));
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
        setError(userError(cause, 'Không thể tải lịch sử đăng sản phẩm. Hãy thử lại.'));
      }
    }
  };

  const retry = async (channel: ProductChannelPublication, requestId: string) => {
    const confirmed = window.confirm('Gửi lại bản nháp lên kênh này?');
    if (!confirmed) return;
    setBusyChannel(channel.channel_id);
    setError(null);
    setNotice(null);
    try {
      await retryProductPublication(productId, channel.channel_id, requestId, newIdempotencyKey('publication-retry'));
      setNotice('Đã gửi yêu cầu thử lại.');
      setHistories((current) => ({ ...current, [channel.channel_id]: undefined }));
      await refresh();
    } catch (cause) {
      setError(userError(cause, 'Không thể gửi yêu cầu thử lại. Hãy thử lại sau.'));
    } finally {
      setBusyChannel(null);
    }
  };

  return (
    <section role="region" className="grid gap-4" aria-label="Đăng sản phẩm lên kênh">
      <header className="flex flex-wrap items-end justify-between gap-3 border-b border-outline-variant/60 pb-4">
        <div>
          <p className="font-body text-caption font-semibold uppercase tracking-[0.12em] text-octo-ember">HIỆN DIỆN TRÊN KÊNH</p>
          <h2 className="mt-1 font-display text-xl font-bold text-on-surface">Đăng và đồng bộ</h2>
        </div>
        {channels.length ? <StatusBadge tone="neutral">{channels.length} {channels.length === 1 ? 'kênh' : 'kênh'}</StatusBadge> : null}
      </header>

      {error ? <p role="alert" className="rounded-lg border border-error/20 bg-error-container/40 px-4 py-3 font-body text-body-sm text-error">{error}</p> : null}
      {notice ? <p role="status" className="rounded-lg border border-badge-progress-text/15 bg-badge-progress-bg px-4 py-3 font-body text-body-sm text-badge-progress-text">{notice}</p> : null}
      {!collection && !error ? <p className="font-body text-body-sm text-graphite">Đang tải trạng thái đăng bán…</p> : null}
      {collection && channels.length === 0 ? <p className="rounded-lg border border-sandstone bg-channel-paper p-4 font-body text-body-sm text-graphite">Sản phẩm chưa có kênh đăng bán.</p> : null}

      <div className="grid gap-4">
        {channels.map((channel) => {
          const selectedOperation = selectedOperations[channel.channel_id] ?? 'publish';
          const selectedPreview = previews[`${channel.channel_id}:${selectedOperation}`];
          const selectedPublicationID = selectedPublicationIDs[channel.channel_id] ?? '';
          const history = histories[channel.channel_id];
          const isBusy = busyChannel === channel.channel_id;
          const previewTone = selectedPreview?.ready ? 'success' : selectedPreview?.supported ? 'danger' : 'neutral';
          const showPublication = channel.channel_code === 'shopify' && ['publish', 'unpublish'].includes(selectedOperation);
          const canCreateSelectedDraft = selectedOperation !== 'draft' || channel.can_create_draft;
          const canConfirm = Boolean(selectedPreview?.supported && selectedPreview.ready && canWrite && canCreateSelectedDraft && !isBusy);
          return (
            <article key={channel.channel_id} className="grid gap-4 rounded-lg border border-sandstone bg-pure-white p-4 sm:p-5">
              <header className="flex flex-wrap items-start justify-between gap-3">
                <div className="flex min-w-0 items-center gap-3">
                  <span className="grid size-10 shrink-0 place-items-center rounded-lg bg-channel-paper text-carbon"><span className="material-symbols-outlined" aria-hidden="true">storefront</span></span>
                  <div className="min-w-0">
                    <h3 className="break-words font-body text-base font-semibold text-on-surface">{channel.channel_name}</h3>
                    <p className="mt-1 font-body text-caption text-graphite">{connectionLabels[channel.connection_state] ?? 'Trạng thái kết nối chưa rõ'}</p>
                  </div>
                </div>
                <StatusBadge tone={tone(channel.publication_state)}>{publicationLabels[channel.publication_state] ?? 'Đang cập nhật'}</StatusBadge>
              </header>

              <dl className="grid gap-2 border-y border-outline-variant/50 py-3 sm:grid-cols-3">
                <PublicationStatus label="Ghép mã sản phẩm" state={channel.mapping_state} labels={mappingLabels} />
                <PublicationStatus label="Thông tin và giá" state={channel.catalog_sync_state} labels={syncLabels} />
                <PublicationStatus label="Tồn kho trên kênh" state={channel.inventory_sync_state} labels={syncLabels} />
              </dl>

              {channel.last_error_code ? <p className="rounded-control bg-error-container/40 px-3 py-2 font-body text-caption text-error">Một thao tác trước đó chưa hoàn tất. Kiểm tra điều kiện rồi thử lại.</p> : null}

              <section className="grid gap-3 rounded-lg bg-channel-paper p-4" aria-label={`Thao tác với ${channel.channel_name}`}>
                <div className="grid gap-3 md:grid-cols-[minmax(12rem,1fr)_minmax(12rem,1fr)_auto] md:items-end">
                  <label className="grid gap-1.5 font-body text-caption font-semibold text-on-surface">
                    Thao tác
                    <select aria-label={`Chọn thao tác cho ${channel.channel_name}`} className="min-h-11 rounded-control border border-sandstone bg-pure-white px-3 text-body-sm font-normal" value={selectedOperation} onChange={(event) => setSelectedOperations((current) => ({ ...current, [channel.channel_id]: event.target.value as PublicationActionInput['operation'] }))}>
                      {previewActions.map((action) => <option key={action.value} value={action.value}>{action.label}</option>)}
                    </select>
                  </label>
                  {showPublication ? <label className="grid gap-1.5 font-body text-caption font-semibold text-on-surface">
                    Nơi đăng bán
                    <select aria-label={`Chọn nơi đăng bán cho ${channel.channel_name}`} className="min-h-11 rounded-control border border-sandstone bg-pure-white px-3 text-body-sm font-normal" value={selectedPublicationID} onChange={(event) => {
                      const value = event.target.value;
                      setSelectedPublicationIDs((current) => ({ ...current, [channel.channel_id]: value }));
                      setPreviews((current) => { const next = { ...current }; delete next[`${channel.channel_id}:publish`]; delete next[`${channel.channel_id}:unpublish`]; return next; });
                    }}>
                      <option value="">Chọn nơi đăng</option>
                      {shopifyPublications.map((publication) => <option key={publication.id} value={publication.id}>{publication.name}</option>)}
                    </select>
                  </label> : <span />}
                  <Button size="sm" variant="secondary" disabled={isBusy || (showPublication && !selectedPublicationID)} loading={isBusy} onClick={() => void runPreview(channel, selectedOperation)}>
                    Kiểm tra điều kiện
                  </Button>
                </div>

                {showPublication && !selectedPublicationID ? <p className="text-caption text-graphite">Chọn nơi đăng bán để tiếp tục.</p> : null}

                {selectedPreview ? <div role="region" className="grid gap-3 rounded-lg border border-sandstone bg-pure-white p-4" aria-label={`Kết quả kiểm tra ${channel.channel_name}`}>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <p className="font-body text-caption text-graphite">{operationLabels[selectedOperation]}</p>
                      <h4 className="mt-1 font-body text-base font-semibold text-on-surface">{selectedPreview.ready ? 'Có thể tiếp tục' : selectedPreview.supported ? 'Cần xử lý trước khi tiếp tục' : 'Thao tác chưa khả dụng'}</h4>
                    </div>
                    <StatusBadge tone={previewTone}>{selectedPreview.ready ? 'Đã sẵn sàng' : selectedPreview.supported ? 'Cần kiểm tra' : 'Chưa hỗ trợ'}</StatusBadge>
                  </div>
                  {!selectedPreview.supported && selectedPreview.issues.length === 0 ? <p className="text-body-sm text-graphite">Kênh này chưa hỗ trợ thao tác đã chọn.</p> : null}
                  {selectedPreview.issues.map((issue, index) => <p key={`${issue.code}-${index}`} className="text-body-sm leading-5 text-error">{publicationIssueMessage(issue)}</p>)}
                  {selectedPreview.ready ? <div className="flex flex-wrap items-center justify-between gap-3 border-t border-outline-variant/50 pt-3">
                    <p className="text-caption text-graphite">{canWrite ? 'Xác nhận để gửi thao tác lên kênh.' : 'Bạn không có quyền thay đổi sản phẩm trên kênh này.'}</p>
                    {selectedOperation === 'draft' ? <Button size="sm" disabled={!canConfirm} onClick={() => void createDraft(channel)}>Tạo bản nháp</Button> : <Button size="sm" disabled={!canConfirm} onClick={() => void createLifecycleAction(channel, selectedOperation)}>Xác nhận {operationLabels[selectedOperation].toLocaleLowerCase('vi')}</Button>}
                  </div> : null}
                </div> : null}
              </section>

              <footer className="flex justify-end border-t border-outline-variant/50 pt-3">
                <Button size="sm" variant="ghost" aria-expanded={historyOpen[channel.channel_id] ?? false} disabled={isBusy} onClick={() => void toggleHistory(channel)}>
                  {historyOpen[channel.channel_id] ? 'Ẩn lịch sử' : 'Xem lịch sử'}
                </Button>
              </footer>

              {historyOpen[channel.channel_id] ? <section className="grid gap-3" aria-label={`Lịch sử đăng ${channel.channel_name}`}>
                <h4 className="font-body text-sm font-semibold text-on-surface">Lịch sử thao tác</h4>
                {!history ? <p className="text-body-sm text-graphite">Đang tải lịch sử…</p> : history.requests.length === 0 ? <p className="rounded-lg bg-surface-container-low p-3 text-body-sm text-graphite">Chưa có thao tác nào.</p> : null}
                {history?.requests.map((request) => <article key={request.id} className="grid gap-2 rounded-lg border border-outline-variant/50 p-3 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <strong className="font-body text-body-sm text-on-surface">{operationLabels[request.operation as PublicationActionInput['operation']] ?? 'Thao tác sản phẩm'}</strong>
                      <StatusBadge tone={tone(request.state)}>{requestStateLabels[request.state] ?? 'Đang cập nhật'}</StatusBadge>
                    </div>
                    <p className="mt-1 text-caption text-graphite">{formattedTime(request.created_at)} · {request.attempt_count} lần thử</p>
                    {request.issues.map((issue, index) => <p key={`${issue.code}-${index}`} className="mt-1 text-caption leading-5 text-error">{publicationIssueMessage(issue)}</p>)}
                    {request.last_error_code && request.issues.length === 0 ? <p className="mt-1 text-caption text-error">Thao tác chưa hoàn tất. Hãy kiểm tra điều kiện rồi thử lại.</p> : null}
                  </div>
                  {canWrite && request.operation === 'draft' && ['sync_failed', 'blocked'].includes(request.state) ? <Button size="sm" variant="secondary" disabled={isBusy} onClick={() => void retry(channel, request.id)}>Thử lại</Button> : null}
                </article>)}
              </section> : null}
            </article>
          );
        })}
      </div>
    </section>
  );
}

function PublicationStatus({ label, state, labels }: { label: string; state: string; labels: Record<string, string> }) {
  return <div className="flex items-center justify-between gap-2 sm:block">
    <dt className="font-body text-caption text-graphite">{label}</dt>
    <dd className="mt-1"><StatusBadge tone={tone(state)}>{labels[state] ?? 'Đang cập nhật'}</StatusBadge></dd>
  </div>;
}
