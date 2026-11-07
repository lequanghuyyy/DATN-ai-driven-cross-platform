import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { Channel } from '../../../api/channels';
import { listChannelProducts, type ChannelProduct, type ChannelProductState } from '../../../api/channel-operations';
import { getChannelPrices, getProduct, getProductPublicationHistory, listProductMedia, type ChannelVariantPrice, type ProductMedia } from '../../../api/products';
import { getProductMediaContent } from '../../../api/products';
import { getEbayProductJobs, type EbayProductSyncJob } from '../../../api/ebay';
import { getWooCommerceProductJobs, type WooCommerceProductSyncJob } from '../../../api/woocommerce';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Drawer } from '../../../components/ui/Drawer';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { Input } from '../../../components/ui/Input';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { ProductPublicationPanel } from '../../products/components/ProductPublicationPanel';
import { EbayProductPanel } from '../../products/components/EbayProductPanel';
import { WooCommerceProductPanel } from '../../products/components/WooCommerceProductPanel';
import { ChannelProductImage } from './ChannelProductImage';
import { toProductApiDetail, type ProductApiDetail } from '../../products/product.detail.api';
import { productWriteErrorMessage } from '../../products/product.write.messages';
import type { PublicationPreview, PublicationRequestResult } from '../../../api/products';

type Step = 1 | 2 | 3 | 4;
type JobReceipt = { id: string; state: string };
type ConnectorSubmit = () => Promise<void>;

const stepLabels = ['Chọn sản phẩm', 'Kiểm tra', 'Thiết lập bán hàng', 'Xác nhận'];
const filters: Array<{ id: ChannelProductState; label: string }> = [
  { id: 'not_published', label: 'Chưa đăng' },
  { id: 'active', label: 'Đang bán' },
  { id: 'needs_attention', label: 'Cần xử lý' },
];

export function ChannelProductPublishingWizard({
  channel, open, canWrite, initialProduct, onClose, onCompleted,
}: {
  channel: Channel;
  open: boolean;
  canWrite: boolean;
  initialProduct?: ChannelProduct | null;
  onClose: () => void;
  onCompleted: () => void;
}) {
  const [step, setStep] = useState<Step>(initialProduct ? 2 : 1);
  const [filter, setFilter] = useState<ChannelProductState>('not_published');
  const [query, setQuery] = useState('');
  const [products, setProducts] = useState<ChannelProduct[]>([]);
  const [nextCursor, setNextCursor] = useState('');
  const nextCursorRef = useRef('');
  const [total, setTotal] = useState(0);
  const [loadingList, setLoadingList] = useState(false);
  const [listError, setListError] = useState<unknown>();
  const [selected, setSelected] = useState<ChannelProduct | null>(initialProduct ?? null);
  const [detail, setDetail] = useState<ProductApiDetail | null>(null);
  const [media, setMedia] = useState<ProductMedia[]>([]);
  const [channelPrices, setChannelPrices] = useState<ChannelVariantPrice[]>([]);
  const [imageURL, setImageURL] = useState('');
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [detailError, setDetailError] = useState<unknown>();
  const [preview, setPreview] = useState<PublicationPreview | null>(null);
  const [draftReady, setDraftReady] = useState(false);
  const [draftBlocker, setDraftBlocker] = useState('');
  const [receipt, setReceipt] = useState<JobReceipt | null>(null);
  const [progress, setProgress] = useState<{ state: string; detail: string } | null>(null);
  const [progressError, setProgressError] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState('');
  const submitRef = useRef<ConnectorSubmit | null>(null);
  const cachedKey = `octoflow:channel-product-wizard:${channel.id}`;

  useEffect(() => {
    if (!open) return;
    if (initialProduct) {
      setSelected(initialProduct);
      setReceipt(null);
      setStep(2);
      return;
    }
    try {
      const cached = sessionStorage.getItem(cachedKey);
      if (!cached) return;
      const value = JSON.parse(cached) as { product?: ChannelProduct; step?: number; receipt?: JobReceipt | null };
      if (value.product?.product_id) {
        setSelected(value.product);
        setReceipt(value.receipt ?? null);
        setStep(value.receipt ? 4 : ([1, 2, 3, 4].includes(value.step ?? 1) ? value.step : 1) as Step);
      }
    } catch { sessionStorage.removeItem(cachedKey); }
  }, [cachedKey, initialProduct, open]);

  useEffect(() => {
    if (!open || !selected) return;
    sessionStorage.setItem(cachedKey, JSON.stringify({ product: selected, step, receipt }));
  }, [cachedKey, open, receipt, selected, step]);

  const loadProducts = useCallback(async (signal?: AbortSignal, append = false) => {
    setLoadingList(true);
    setListError(undefined);
    if (!append) { nextCursorRef.current = ''; setNextCursor(''); setProducts([]); }
    try {
      const result = await listChannelProducts(channel.id, {
        state: filter,
        q: query.trim() || undefined,
        limit: 25,
        ...(append && nextCursorRef.current ? { cursor: nextCursorRef.current } : {}),
      }, signal);
      if (signal?.aborted) return;
      setProducts((current) => append ? [...current, ...result.products] : result.products);
      nextCursorRef.current = result.next_cursor ?? '';
      setNextCursor(result.next_cursor ?? '');
      setTotal(result.total_count);
    } catch (cause) {
      if (!signal?.aborted) setListError(cause);
    } finally {
      if (!signal?.aborted) setLoadingList(false);
    }
  }, [channel.id, filter, query]);

  useEffect(() => {
    if (!open || step !== 1) return;
    const controller = new AbortController();
    void loadProducts(controller.signal);
    return () => controller.abort();
  }, [loadProducts, open, step]);

  useEffect(() => {
    if (!open || !selected) return;
    const controller = new AbortController();
    let objectURL = '';
    setLoadingDetail(true);
    setDetailError(undefined);
    setDetail(null);
    setMedia([]);
    setChannelPrices([]);
    setImageURL('');
    setPreview(null);
    setDraftReady(false);
    setDraftBlocker('');
    setProgress(null);
    setSubmitError('');
    submitRef.current = null;
    void Promise.all([getProduct(selected.product_id, controller.signal), listProductMedia(selected.product_id, controller.signal),
      channel.code === 'shopify' ? getChannelPrices(selected.product_id, controller.signal) : Promise.resolve(null)])
      .then(async ([raw, mediaResult, priceResult]) => {
        if (controller.signal.aborted) return;
        const nextDetail = toProductApiDetail(raw);
        setDetail(nextDetail);
        setMedia(mediaResult.media);
        setChannelPrices(priceResult?.prices ?? []);
        if (mediaResult.media[0]) {
          const blob = await getProductMediaContent(selected.product_id, mediaResult.media[0].id, controller.signal);
          if (!controller.signal.aborted) {
            objectURL = URL.createObjectURL(blob);
            setImageURL(objectURL);
          }
        }
      })
      .catch((cause: unknown) => { if (!controller.signal.aborted) setDetailError(cause); })
      .finally(() => { if (!controller.signal.aborted) setLoadingDetail(false); });
    return () => {
      controller.abort();
      if (objectURL) URL.revokeObjectURL(objectURL);
    };
  }, [channel.code, open, selected]);

  const checks = useMemo(() => {
    if (!detail) return [];
    const variants = detail.variants.filter((item) => item.isActive && item.variantIsActive);
    const requiredVariants = channel.code === 'shopify' ? detail.variants : variants;
    const withSku = requiredVariants.filter((item) => item.sku.trim()).length;
    const pricesByVariant = new Map(channelPrices.filter((item) => item.channel_id === channel.id).map((item) => [item.variant_id, item]));
    const withPrice = requiredVariants.filter((item) => {
      const channelPrice = pricesByVariant.get(item.id);
      if (channel.code !== 'shopify') return item.priceMinor !== null && item.priceMinor > 0;
      if (channelPrice?.override_amount === undefined) return false;
      const amount = Number(channelPrice.override_amount);
      return channelPrice.currency === detail.currency && Number.isSafeInteger(amount) && amount > 0;
    }).length;
    return [
      { label: 'Sản phẩm đang được kinh doanh', ok: detail.status === 'active', note: detail.status === 'active' ? 'Đã sẵn sàng' : 'Cần mở lại sản phẩm trong OctoFlow' },
      { label: 'Có mẫu mã đang hoạt động', ok: variants.length > 0, note: `${variants.length} mẫu mã` },
      { label: 'Mỗi mẫu mã có mã SKU', ok: withSku === requiredVariants.length && requiredVariants.length > 0, note: `${withSku}/${requiredVariants.length} mẫu mã` },
      { label: channel.code === 'shopify' ? 'Mỗi mẫu mã đã lưu giá Shopify' : 'Mỗi mẫu mã có giá bán', ok: withPrice === requiredVariants.length && requiredVariants.length > 0, note: `${withPrice}/${requiredVariants.length} mẫu mã · ${detail.currency}` },
      { label: 'Có ảnh sản phẩm', ok: media.length > 0, note: media.length ? `${media.length} ảnh trong Core` : 'Chưa thêm ảnh' },
    ];
  }, [channel.code, channel.id, channelPrices, detail, media.length]);
  const checksReady = checks.length > 0 && checks.every((check) => check.ok);

  const close = () => {
    if (receipt) onCompleted();
    onClose();
  };
  const finish = () => {
    sessionStorage.removeItem(cachedKey);
    onCompleted();
    setSelected(null); setReceipt(null); setProgress(null); setProgressError(''); setStep(1); setQuery('');
    onClose();
  };

  const choose = (product: ChannelProduct) => {
    setSelected(product);
    setReceipt(null);
    setStep(2);
  };

  const stepThreeReady = channel.code === 'shopify' ? Boolean(preview?.supported && preview.ready)
    : ['ebay', 'woocommerce'].includes(channel.code) ? draftReady : false;
  const manageMode = Boolean(selected && (selected.listing_count > 0 || selected.state !== 'not_published'));

  const requestConfirm = async () => {
    if (!submitRef.current || !stepThreeReady || !canWrite) return;
    setSubmitting(true);
    setSubmitError('');
    try { await submitRef.current(); }
    catch (cause) { setSubmitError(productWriteErrorMessage(cause, 'Chưa thể gửi yêu cầu tạo bản nháp. Hãy kiểm tra thông tin rồi thử lại.')); }
    finally { setSubmitting(false); }
  };

  const recordQueued = (next: JobReceipt) => {
    setReceipt(next);
    setProgress({ state: next.state || 'queued', detail: 'Đã tiếp nhận yêu cầu. Đang chờ kênh xử lý và xác minh kết quả.' });
    setStep(4);
    onCompleted();
  };

  const title = receipt ? 'Yêu cầu đang được xử lý' : 'Chọn sản phẩm lên kênh bán';

  return <Drawer open={open} onClose={close} title={title} visuallyHiddenTitle className="max-w-5xl p-0">
    <div className="grid gap-5 px-5 pb-6 sm:px-7">
      <ol className="grid grid-cols-4 gap-2" aria-label="Các bước đăng sản phẩm">
        {stepLabels.map((label, index) => {
          const value = (index + 1) as Step;
          const active = step === value;
          const complete = step > value || (receipt && value === 4);
          return <li key={label} aria-current={active ? 'step' : undefined} className={`min-w-0 border-b-2 py-2 text-[11px] font-semibold leading-4 sm:text-sm ${active ? 'border-octo-ember text-on-surface' : complete ? 'border-badge-progress-text text-badge-progress-text' : 'border-outline-variant text-graphite'}`}>
            <span className="mr-1 inline-grid size-5 place-items-center rounded-full border border-current text-[10px]">{complete ? '✓' : value}</span><span className="hidden sm:inline">{label}</span>
          </li>;
        })}
      </ol>

      {!selected && step === 1 ? <section className="grid gap-4" aria-label="Chọn sản phẩm Core">
        <div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-octo-ember">BƯỚC 1</p><h3 className="mt-1 font-display text-xl font-bold text-on-surface">Chọn sản phẩm để đăng lên {channel.name}</h3><p className="mt-1 text-sm leading-5 text-graphite">Chọn một sản phẩm trong danh mục OctoFlow. Thông tin gốc không bị thay đổi khi đăng lên kênh.</p></div>
        <Input label="Tìm sản phẩm" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Tên hoặc mã SKU" leading={<span className="material-symbols-outlined" aria-hidden="true">search</span>} />
        <div className="flex gap-2 overflow-x-auto" role="group" aria-label="Lọc sản phẩm Core">
          {filters.map((item) => <button key={item.id} type="button" aria-pressed={filter === item.id} onClick={() => setFilter(item.id)} className={`min-h-9 shrink-0 rounded-full border px-3 text-xs font-semibold focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-octo-ember ${filter === item.id ? 'border-carbon bg-carbon text-pure-white' : 'border-outline-variant bg-pure-white text-on-surface hover:bg-surface-container-low'}`}>{item.label}</button>)}
        </div>
        {loadingList ? <LoadingState label="Đang tìm sản phẩm trong danh mục…" /> : null}
        {!loadingList && listError ? <ErrorState error={listError} retry={() => void loadProducts()} /> : null}
        {!loadingList && !listError && products.length === 0 ? <EmptyState title="Không tìm thấy sản phẩm" detail={filter === 'not_published' ? 'Thử tìm theo tên hoặc SKU. Nếu sản phẩm đã có trên kênh, hãy mở mục Đang bán để quản lý.' : 'Thử thay đổi bộ lọc hoặc từ khóa tìm kiếm.'} /> : null}
        {products.length ? <div className="grid gap-2">
          {products.map((product) => <button key={product.product_id} type="button" onClick={() => choose(product)} className="grid min-w-0 gap-3 rounded-lg border border-outline-variant/70 bg-pure-white p-4 text-left transition-colors hover:border-carbon hover:bg-warm-alabaster focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-octo-ember sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center">
            <span className="flex min-w-0 items-center gap-3"><ChannelProductImage productId={product.product_id} className="size-12" /><span className="min-w-0"><strong className="block truncate text-sm font-semibold text-on-surface">{product.name}</strong><span className="mt-1 block text-xs text-graphite">{product.master_sku || 'Chưa có SKU'} · {product.variant_count} mẫu mã · {product.currency}</span></span></span>
            <span className="flex items-center justify-between gap-3"><StatusBadge tone={product.state === 'active' ? 'success' : product.state === 'needs_attention' ? 'warning' : 'neutral'}>{productStateLabel(product.state)}</StatusBadge><span className="material-symbols-outlined text-lg" aria-hidden="true">arrow_forward</span></span>
          </button>)}
          {nextCursor ? <Button variant="secondary" size="sm" loading={loadingList} onClick={() => void loadProducts(undefined, true)}>Tải thêm · {products.length}/{total}</Button> : null}
        </div> : null}
      </section> : null}

      {selected && !receipt && step >= 2 ? <>
        {step === 2 ? <section className="grid gap-4" aria-label="Kiểm tra thông tin sản phẩm">
          <div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-octo-ember">BƯỚC 2</p><h3 className="mt-1 font-display text-xl font-bold text-on-surface">Kiểm tra sản phẩm trước khi đăng</h3><p className="mt-1 text-sm leading-5 text-graphite">{channel.name} sẽ nhận thông tin từ sản phẩm gốc trong OctoFlow. Kiểm tra giá, mẫu mã và ảnh trước khi tiếp tục.</p></div>
          {loadingDetail ? <LoadingState label="Đang đọc sản phẩm và ảnh từ OctoFlow…" /> : null}
          {detailError ? <ErrorState error={detailError} retry={() => setSelected({ ...selected })} /> : null}
          {detail ? <>
            <Card className="grid gap-4 border border-carbon bg-cream-paper p-4 shadow-[5px_5px_0_#000] sm:grid-cols-[136px_minmax(0,1fr)] sm:p-5">
              {imageURL ? <img src={imageURL} alt={detail.name} className="aspect-square w-full rounded-lg border border-outline-variant object-cover sm:size-[136px]" /> : <span className="grid aspect-square w-full place-items-center rounded-lg border border-outline-variant bg-warm-alabaster text-graphite sm:size-[136px]"><span className="material-symbols-outlined text-4xl" aria-hidden="true">inventory_2</span></span>}
              <div className="min-w-0"><p className="text-xs font-semibold uppercase tracking-wide text-graphite">{[detail.brand, detail.category].filter(Boolean).join(' · ') || 'Sản phẩm OctoFlow'}</p><h4 className="mt-1 break-words font-display text-xl font-bold tracking-tight text-on-surface">{detail.name}</h4><p className="mt-1 break-all font-mono text-xs text-graphite">SKU {detail.masterSku || 'Chưa thiết lập'}</p><p className="mt-3 line-clamp-3 text-sm leading-5 text-graphite">{detail.shortDescription || detail.description || 'Chưa có mô tả sản phẩm.'}</p><div className="mt-3 flex flex-wrap gap-2"><StatusBadge tone={detail.status === 'active' ? 'success' : 'warning'}>{detail.status === 'active' ? 'Đang kinh doanh' : 'Cần kiểm tra'}</StatusBadge><StatusBadge tone="neutral">{detail.variantCount} mẫu mã</StatusBadge><StatusBadge tone="neutral">Có thể bán trong Core: {detail.availableToSell.toLocaleString('vi-VN')}</StatusBadge></div></div>
            </Card>
            <div className="grid gap-2 sm:grid-cols-2">
              {checks.map((check) => <div key={check.label} className={`flex items-start gap-3 rounded-lg border p-3 ${check.ok ? 'border-badge-progress-text/30 bg-badge-progress-bg/60' : 'border-badge-blocked-text/25 bg-badge-blocked-bg/50'}`}>
                <span className="material-symbols-outlined mt-0.5 text-base" aria-hidden="true">{check.ok ? 'check_circle' : 'warning'}</span><span className="min-w-0"><strong className="block text-sm text-on-surface">{check.label}</strong><span className="mt-0.5 block text-xs text-graphite">{check.note}</span></span>
              </div>)}
            </div>
            {manageMode ? <p role="status" className="rounded-lg border border-badge-info-text/20 bg-badge-info-bg p-3 text-sm leading-5 text-badge-info-text">Sản phẩm này đã có liên kết trên kênh. Dùng phần quản lý để cập nhật trạng thái, tránh tạo listing trùng.</p> : null}
            {selected.state === 'syncing' ? <p role="status" className="rounded-lg border border-badge-info-text/20 bg-badge-info-bg p-3 text-sm leading-5 text-badge-info-text">Sản phẩm đang được cập nhật. Mở phần quản lý để xem tiến trình và lịch sử thao tác.</p> : null}
            {selected.mapping_state === 'conflict' ? <p role="alert" className="rounded-lg border border-badge-blocked-text/25 bg-badge-blocked-bg p-3 text-sm leading-5 text-badge-blocked-text">Sản phẩm trên kênh có liên kết chưa rõ. Hãy kiểm tra liên kết trước khi gửi để tránh ghi đè hoặc tạo bản trùng.</p> : null}
            {!manageMode && checks.length > 0 && !checksReady ? <p role="status" className="text-sm leading-5 text-badge-blocked-text">Hoàn tất các mục đang cảnh báo trước khi tiếp tục. {channel.code === 'shopify' ? <a className="font-semibold underline" href={`/products/${detail.id}`}>Mở sản phẩm để thêm ảnh, chuyển sang Đang bán và lưu giá Shopify</a> : null}</p> : null}
            <WizardFooter onBack={() => { setSelected(null); setReceipt(null); setStep(1); }} onNext={() => setStep(3)} nextLabel={manageMode ? 'Quản lý sản phẩm trên kênh' : 'Tiếp tục'} nextDisabled={loadingDetail || !detail || Boolean(detailError) || (!manageMode && (!checksReady || selected.state === 'syncing' || selected.mapping_state === 'conflict'))} />
          </> : null}
        </section> : null}

        {step === 3 && detail ? <section className="grid gap-4" aria-label="Thiết lập thông tin bán hàng">
          <div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-octo-ember">{manageMode ? 'QUẢN LÝ SẢN PHẨM' : 'BƯỚC 3'}</p><h3 className="mt-1 font-display text-xl font-bold text-on-surface">{manageMode ? `Quản lý trên ${channel.name}` : `Thiết lập bán hàng trên ${channel.name}`}</h3><p className="mt-1 text-sm leading-5 text-graphite">Dùng dữ liệu Core khi có thể. Cấu hình riêng của kênh không thay đổi giá hoặc tồn kho gốc.</p></div>
          <div className="rounded-lg border border-sandstone bg-warm-alabaster p-3 text-sm leading-5 text-on-surface"><strong>Tồn kho Core:</strong> {detail.onHand.toLocaleString('vi-VN')} trong kho · {detail.reserved.toLocaleString('vi-VN')} đang giữ · {detail.availableToSell.toLocaleString('vi-VN')} có thể bán.</div>
          {!canWrite ? <p role="alert" className="rounded-lg border border-badge-blocked-text/30 bg-badge-blocked-bg p-3 text-sm leading-5 text-badge-blocked-text">Tài khoản của bạn không có quyền tạo sản phẩm trên kênh này.</p> : null}
          {channel.code === 'shopify' ? <ProductPublicationPanel productId={detail.id} productVersion={detail.productVersion} canWrite={canWrite} channelFilter={channel.id} draftOnly={!manageMode} wizardMode={!manageMode} readOnlyWhileProcessing={selected.state === 'syncing'} onDraftPreview={setPreview} onDraftSubmitReady={(submit) => { submitRef.current = submit; }} onDraftQueued={(result: Pick<PublicationRequestResult, 'id' | 'state'>) => recordQueued({ id: result.id, state: result.state })} /> : null}
          {channel.code === 'ebay' ? <EbayProductPanel product={detail} canWrite={canWrite} initialChannelId={channel.id} wizardMode={!manageMode} onDraftReadinessChange={(ready, reason) => { setDraftReady(ready); setDraftBlocker(reason ?? ''); }} onDraftSubmitReady={(submit) => { submitRef.current = submit; }} onDraftQueued={(job: EbayProductSyncJob) => recordQueued({ id: job.id, state: job.state })} /> : null}
          {channel.code === 'woocommerce' ? <WooCommerceProductPanel product={detail} canWrite={canWrite} wizardMode={!manageMode} onDraftReadinessChange={(ready, reason) => { setDraftReady(ready); setDraftBlocker(reason ?? ''); }} onDraftSubmitReady={(submit) => { submitRef.current = submit; }} onDraftQueued={(job: WooCommerceProductSyncJob) => recordQueued({ id: job.id, state: job.state })} /> : null}
          {!['shopify', 'ebay', 'woocommerce'].includes(channel.code) ? <p className="rounded-lg border border-sandstone bg-warm-alabaster p-4 text-sm leading-5 text-graphite">Kênh này chưa có luồng tạo bản nháp đã xác minh.</p> : null}
          {channel.code !== 'shopify' && !draftReady && draftBlocker ? <p role="status" className="text-sm leading-5 text-badge-blocked-text">{draftBlocker}</p> : null}
          {!manageMode ? <WizardFooter onBack={() => setStep(2)} onNext={() => setStep(4)} nextLabel="Tiếp tục xác nhận" nextDisabled={!stepThreeReady || !canWrite || !submitRef.current} /> : null}
        </section> : null}

        {step === 4 && !receipt && detail ? <section className="grid gap-4" aria-label="Xác nhận tạo bản nháp">
          <div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-octo-ember">BƯỚC 4</p><h3 className="mt-1 font-display text-xl font-bold text-on-surface">Xác nhận tạo bản nháp trên {channel.name}</h3></div>
          <Card className="grid gap-4 border border-carbon bg-cream-paper p-4 shadow-[5px_5px_0_#000] sm:grid-cols-[72px_minmax(0,1fr)]">
            {imageURL ? <img src={imageURL} alt="" className="size-[72px] rounded-lg border border-outline-variant object-cover" /> : <span className="grid size-[72px] place-items-center rounded-lg border border-outline-variant bg-warm-alabaster"><span className="material-symbols-outlined" aria-hidden="true">inventory_2</span></span>}
            <div className="min-w-0"><h4 className="break-words font-display text-lg font-bold text-on-surface">{detail.name}</h4><p className="mt-1 text-sm text-graphite">{detail.variantCount} mẫu mã · Giá Core {detail.currency} · Trạng thái ban đầu: Bản nháp</p><p className="mt-2 text-xs leading-5 text-graphite">Sản phẩm chưa mở bán cho khách. Tồn vật lý trong OctoFlow không thay đổi; mọi lượng khởi tạo trên kênh tuân theo chính sách riêng của connector.</p></div>
          </Card>
          {channel.code === 'shopify' && preview?.issues.length ? <div className="rounded-lg border border-sandstone bg-warm-alabaster p-3 text-sm leading-5 text-graphite">{preview.issues.map((issue, index) => <p key={`${issue.code}-${index}`}>{shopifyIssueText(issue.code)}</p>)}</div> : null}
          {submitError ? <p role="alert" className="rounded-lg border border-badge-error-text/20 bg-badge-error-bg p-3 text-sm text-badge-error-text">{submitError}</p> : null}
          <div className="flex flex-col-reverse justify-between gap-2 border-t border-outline-variant/60 pt-4 sm:flex-row"><Button variant="secondary" onClick={() => setStep(3)} disabled={submitting}>Quay lại chỉnh sửa</Button><Button loading={submitting} disabled={!canWrite || !stepThreeReady || !submitRef.current} onClick={() => void requestConfirm()}>Tạo bản nháp trên {channel.name}</Button></div>
        </section> : null}
      </> : null}

      {receipt && detail ? <ProgressTracker channel={channel} productId={detail.id} receipt={receipt} setProgress={setProgress} setProgressError={setProgressError}>
        <Card className="grid gap-3 border border-carbon bg-cream-paper p-5 shadow-[5px_5px_0_#000]">
          <StatusBadge tone={isProgressSuccess(progress?.state) ? 'success' : ['failed', 'sync_failed', 'preflight_failed', 'conflict', 'blocked'].includes(progress?.state ?? '') ? 'danger' : 'warning'}>{progress ? progressStateLabel(progress.state) : 'Đang cập nhật'}</StatusBadge>
          <h3 className="font-display text-xl font-bold text-on-surface">{isDraftCreated(progress?.state) ? 'Đã tạo và xác minh bản nháp' : progress?.state === 'published' ? 'Kênh đã xác nhận trạng thái đang bán' : ['failed', 'sync_failed', 'preflight_failed', 'conflict', 'blocked'].includes(progress?.state ?? '') ? 'Chưa thể hoàn tất' : 'Đang tạo sản phẩm trên kênh'}</h3>
          <p className="text-sm leading-5 text-graphite">{progress?.detail ?? 'Đang đọc trạng thái mới nhất từ kênh.'}</p>
          {progressError ? <p role="alert" className="text-sm text-badge-blocked-text">{progressError}</p> : null}
          <p className="border-t border-outline-variant/60 pt-3 text-sm font-semibold text-on-surface">{detail.name} · {detail.variantCount} mẫu mã</p>
          <p className="text-xs leading-5 text-graphite">Kết quả chỉ được xác nhận khi trạng thái từ connector đã được đọc lại. Tồn Core không bị thay đổi.</p>
          <div className="flex flex-wrap gap-2"><Button variant="secondary" size="sm" onClick={finish}>{progress && ['failed', 'sync_failed', 'preflight_failed', 'conflict', 'blocked'].includes(progress.state) ? 'Về danh sách để xử lý' : 'Về danh sách sản phẩm'}</Button></div>
        </Card>
      </ProgressTracker> : null}
    </div>
  </Drawer>;
}

function WizardFooter({ onBack, onNext, nextLabel, nextDisabled }: { onBack: () => void; onNext: () => void; nextLabel: string; nextDisabled: boolean }) {
  return <div className="flex flex-col-reverse justify-between gap-2 border-t border-outline-variant/60 pt-4 sm:flex-row"><Button variant="secondary" onClick={onBack}>Quay lại</Button><Button disabled={nextDisabled} onClick={onNext}>{nextLabel}</Button></div>;
}

function ProgressTracker({ channel, productId, receipt, setProgress, setProgressError, children }: {
  channel: Channel; productId: string; receipt: JobReceipt;
  setProgress: (value: { state: string; detail: string }) => void; setProgressError: (value: string) => void;
  children: React.ReactNode;
}) {
  useEffect(() => {
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      let shouldPoll = true;
      try {
      let item: { state: string; error?: string } | undefined;
        if (channel.code === 'shopify') {
          const history = await getProductPublicationHistory(productId, channel.id);
          const request = history.requests.find((entry) => entry.id === receipt.id);
          item = request ? { state: request.state, error: request.last_error_code } : undefined;
        } else if (channel.code === 'ebay') {
          const jobs = await getEbayProductJobs(channel.id, productId);
          const job = jobs.find((entry) => entry.id === receipt.id);
          item = job ? { state: job.state, error: job.safe_error_code } : undefined;
        } else if (channel.code === 'woocommerce') {
          const jobs = await getWooCommerceProductJobs(productId);
          const job = jobs.find((entry) => entry.id === receipt.id);
          item = job ? { state: job.state, error: job.safe_error_code } : undefined;
        }
        if (cancelled) return;
        if (!item) {
          setProgressError('Chưa đọc lại được tiến trình. Yêu cầu vẫn được giữ; hãy thử tải lại trạng thái.');
        } else {
          setProgressError('');
          setProgress({ state: item.state, detail: item.error ? 'Kênh chưa xác minh được sản phẩm. Kiểm tra thông tin rồi thử lại.' : progressDetail(item.state) });
          shouldPoll = !['succeeded', 'verified', 'completed', 'draft', 'published', 'failed', 'sync_failed', 'preflight_failed', 'conflict', 'blocked'].includes(item.state);
        }
      } catch {
        if (!cancelled) setProgressError('Không thể đọc trạng thái mới nhất từ kênh. Yêu cầu chưa được đánh dấu hoàn tất.');
      }
      if (!cancelled && shouldPoll) timer = setTimeout(read, 3000);
    };
    void read();
    return () => { cancelled = true; if (timer) clearTimeout(timer); };
  }, [channel.code, channel.id, productId, receipt.id, setProgress, setProgressError]);
  return <>{children}</>;
}

function productStateLabel(state: string) {
  return ({ not_published: 'Chưa đăng', draft: 'Bản nháp', syncing: 'Đang xử lý', active: 'Đang bán', needs_attention: 'Cần xử lý', stopped: 'Đã ngừng bán' } as Record<string, string>)[state] ?? 'Đang cập nhật';
}

function progressStateLabel(state: string) {
  return ({ queued: 'Đã tiếp nhận', pending: 'Đang chờ', publishing: 'Đang xử lý', processing: 'Đang xử lý', retrying: 'Đang thử lại', succeeded: 'Đã xác minh', verified: 'Đã xác minh', completed: 'Đã xác minh', draft: 'Đã tạo bản nháp', published: 'Đang bán', failed: 'Thất bại', sync_failed: 'Đồng bộ thất bại', preflight_failed: 'Cần bổ sung thông tin', conflict: 'Cần đối soát', blocked: 'Cần xử lý' } as Record<string, string>)[state] ?? 'Đang cập nhật';
}

function isDraftCreated(state?: string) { return ['succeeded', 'verified', 'completed', 'draft'].includes(state ?? ''); }
function isProgressSuccess(state?: string) { return isDraftCreated(state) || state === 'published'; }

function progressDetail(state: string) {
  if (['succeeded', 'verified', 'draft'].includes(state)) return 'Connector đã đọc lại và xác minh sản phẩm trên kênh.';
  if (['failed', 'sync_failed', 'conflict', 'blocked'].includes(state)) return 'Không thể xác minh sản phẩm. Xem lại thông tin ở bước thiết lập trước khi gửi lại.';
  return 'Yêu cầu đã được tiếp nhận. Connector đang tạo sản phẩm và sẽ đọc lại kết quả trước khi hoàn tất.';
}

function shopifyIssueText(code: string) {
  const messages: Record<string, string> = {
    CHANNEL_NOT_CONNECTED: 'Shopify chưa được kết nối. Hãy kiểm tra kết nối trước khi đăng.',
    SHOPIFY_CONNECTION_NOT_VERIFIED: 'Chưa xác minh được cửa hàng Shopify.',
    SHOPIFY_PRODUCT_WRITE_SCOPE_MISSING: 'Tài khoản chưa cho phép OctoFlow tạo sản phẩm trên Shopify.',
    SHOPIFY_PUBLICATION_SCOPE_MISSING: 'Shopify chưa cấp quyền write_publications để thay đổi nơi sản phẩm hiển thị. Cập nhật quyền app rồi xác minh lại kết nối.',
    PRODUCT_NOT_PUBLISHABLE: 'Hãy chuyển sản phẩm sang Đang bán trong mục Vòng đời và tác vụ danh mục.',
    CURRENCY_MISMATCH: 'Đơn vị tiền tệ sản phẩm chưa khớp với cửa hàng Shopify.',
    PRODUCT_VARIANTS_REQUIRED: 'Thêm ít nhất một mẫu mã có thể bán trước khi tạo bản nháp.',
    PRODUCT_VARIANTS_INCOMPLETE: 'Một số mẫu mã còn thiếu SKU hoặc giá.',
    PRODUCT_IMAGE_REQUIRED: 'Hãy thêm ít nhất một ảnh sản phẩm trước khi tạo bản nháp Shopify.',
    SHOPIFY_CHANNEL_PRICE_REQUIRED: 'Hãy lưu giá Shopify cho từng SKU trước khi tạo bản nháp.',
    SHOPIFY_DRAFT_REQUIRED: 'Hãy tạo bản nháp Shopify trước khi đồng bộ danh mục.',
  };
  return messages[code] ?? 'Thông tin hoặc quyền của cửa hàng chưa đáp ứng yêu cầu tạo sản phẩm.';
}
