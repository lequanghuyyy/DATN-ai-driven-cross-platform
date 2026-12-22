import { useEffect, useMemo, useRef, useState } from 'react';
import { deleteProductMedia, getProductMediaContent, listProductMedia, reorderProductMedia, uploadProductMedia, type ProductMedia, type ProductMediaCollection } from '../../../api/products';
import { ApiRequestError } from '../../../core/api-error';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import type { ProductApiDetail } from '../product.detail.api';
import { PRODUCT_IMAGE_ACCEPT, prepareProductImage } from '../product.image';
import { newIdempotencyKey } from '../product.write';
import { productColorLabel } from '../product.colors';
import { CatalogImagePicker } from './CatalogImagePicker';

type Preview = { media: ProductMedia; url: string };
type PendingImage = { id: string; file: File; url: string; width: number; height: number; adjusted: boolean; error?: string; expectedVersion?: number };
const fileSize = (bytes: number) => bytes >= 1024 * 1024 ? `${(bytes / (1024 * 1024)).toFixed(1)} MB` : `${Math.max(1, Math.round(bytes / 1024))} KB`;

export function ProductMediaManager({ product, canWrite, disabledReason, onUpdated }: {
  product: ProductApiDetail; canWrite: boolean; disabledReason?: string; onUpdated: () => void;
}) {
  const [collection, setCollection] = useState<ProductMediaCollection | null>(null);
  const [previews, setPreviews] = useState<Preview[]>([]);
  const [selectedScope, setScopeId] = useState<string | null>(null);
  const [pending, setPending] = useState<PendingImage[]>([]);
  const [preparing, setPreparing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [progress, setProgress] = useState<{ current: number; total: number } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [refreshRevision, setRefreshRevision] = useState(0);
  const fileInput = useRef<HTMLInputElement>(null);
  const pendingRef = useRef(pending);
  pendingRef.current = pending;
  const mounted = useRef(true);

  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; pendingRef.current.forEach((item) => URL.revokeObjectURL(item.url)); };
  }, []);

  useEffect(() => {
    let active = true;
    const urls: string[] = [];
    void (async () => {
      try {
        const result = await listProductMedia(product.id);
        const loaded = await Promise.all(result.media.map(async (media) => {
          try {
            const blob = await getProductMediaContent(product.id, media.id);
            const url = URL.createObjectURL(blob);
            if (!active) { URL.revokeObjectURL(url); return { media, url: '' }; }
            urls.push(url);
            return { media, url };
          } catch { return { media, url: '' }; }
        }));
        if (!active) { urls.forEach(URL.revokeObjectURL); return; }
        setCollection(result);
        setPreviews(loaded);
      } catch (cause) {
        if (active) setError(cause instanceof Error ? cause.message : 'Không thể tải ảnh sản phẩm.');
      }
    })();
    return () => { active = false; urls.forEach(URL.revokeObjectURL); };
  }, [product.id, product.productVersion, refreshRevision]);

  const colors = [...new Set([...product.variants.map((variant) => variant.color), ...previews.map(({ media }) => media.color_code ?? '')].filter(Boolean))];
  const hasLegacyImages = previews.some(({ media }) => !media.color_code && !media.variant_id);
  const variantScopes = product.variants.filter((variant) => previews.some(({ media }) => media.variant_id === variant.id && !media.color_code));
  const scopes = [...colors.map((color) => `color:${color}`), ...variantScopes.map((variant) => variant.id)];
  if (hasLegacyImages) scopes.push('');
  const scopeId = selectedScope !== null && scopes.includes(selectedScope) ? selectedScope : scopes[0] ?? '';
  const colorCode = scopeId.startsWith('color:') ? scopeId.slice(6) : '';
  const variantId = colorCode ? '' : scopeId;
  const scopedPreviews = useMemo(() => previews.filter(({ media }) => colorCode ? media.color_code === colorCode : (media.variant_id ?? '') === variantId && !media.color_code).sort((a, b) => a.media.position - b.media.position), [previews, colorCode, variantId]);
  const locked = busy || preparing;
  const scopeName = colorCode ? `màu ${productColorLabel(colorCode)}` : product.variants.find((variant) => variant.id === variantId)?.sku ?? 'sản phẩm';

  const chooseFiles = async (files: File[]) => {
    if (!scopeId || !canWrite || locked || !collection || !files.length) return;
    setScopeId(scopeId);
    setPreparing(true); setError(null); setNotice(null);
    const room = Math.max(0, Math.min(100 - collection.media.length - pending.length, 50 - scopedPreviews.length - pending.length));
    const accepted: PendingImage[] = [];
    const failures: string[] = [];
    let totalBytes = collection.media.reduce((sum, item) => sum + item.byte_size, 0) + pending.reduce((sum, item) => sum + item.file.size, 0);
    try {
      if (files.length > room) failures.push(`Chỉ có thể thêm ${room} ảnh nữa vào nhóm này.`);
      for (const file of files.slice(0, room)) {
        try {
          const prepared = await prepareProductImage(file);
          if (!mounted.current) { accepted.forEach((item) => URL.revokeObjectURL(item.url)); return; }
          if (totalBytes + prepared.file.size > 50 * 1024 * 1024) { failures.push(`${file.name}: tổng ảnh của sản phẩm vượt quá 50 MB.`); continue; }
          totalBytes += prepared.file.size;
          accepted.push({ ...prepared, id: newIdempotencyKey('product-image'), url: URL.createObjectURL(prepared.file) });
        } catch (cause) { failures.push(`${file.name}: ${cause instanceof Error ? cause.message : 'Không đọc được ảnh.'}`); }
      }
      if (!mounted.current) { accepted.forEach((item) => URL.revokeObjectURL(item.url)); return; }
      setPending((current) => [...current, ...accepted]);
      if (failures.length) setError(failures.join(' '));
    } finally { if (mounted.current) setPreparing(false); }
  };

  const discard = (id?: string) => {
    setPending((current) => current.filter((item) => {
      if (!id || item.id === id) { URL.revokeObjectURL(item.url); return false; }
      return true;
    }));
    setError(null);
  };

  const upload = async () => {
    if (!scopeId || selectedScope !== scopeId || !collection || !pending.length || locked || !canWrite) return;
    setBusy(true); setError(null); setNotice(null);
    let next = collection, uploaded = 0;
    try {
      for (const [index, item] of pending.entries()) {
        setProgress({ current: index + 1, total: pending.length });
        const version = item.expectedVersion ?? next.product_version;
        setPending((current) => current.map((entry) => entry.id === item.id ? { ...entry, expectedVersion: version, error: undefined } : entry));
        try {
          next = await uploadProductMedia(product.id, item.file, version, item.id, variantId || undefined, colorCode || undefined);
          setCollection(next);
          uploaded += 1;
          URL.revokeObjectURL(item.url);
          setPending((current) => current.filter((entry) => entry.id !== item.id));
        } catch (cause) {
          const message = cause instanceof Error ? cause.message : 'Không thể tải ảnh lên. Hãy thử lại.';
          setPending((current) => current.map((entry) => entry.id === item.id ? { ...entry, error: message, ...(cause instanceof ApiRequestError && cause.code === 'PRODUCT_REVISION_STALE' ? { expectedVersion: undefined } : {}) } : entry));
          setError(`Chưa tải được ${item.file.name}. ${message} Các ảnh chưa tải được giữ lại để bạn thử lại.`);
          break;
        }
      }
    } finally {
      if (uploaded) { setNotice(`Đã thêm ${uploaded} ảnh cho ${scopeName}.`); onUpdated(); }
      setRefreshRevision((value) => value + 1);
      setProgress(null); setBusy(false);
    }
  };

  const updateOrder = async (media: ProductMedia[], primaryId: string) => {
    if (!collection || locked || !canWrite) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      const next = await reorderProductMedia(product.id, { expected_product_version: collection.product_version, ...(colorCode ? { color_code: colorCode } : variantId ? { variant_id: variantId } : {}), media_ids: media.map((item) => item.id), ...(primaryId ? { primary_media_id: primaryId } : {}) }, newIdempotencyKey('product-media-order'));
      setCollection(next); setNotice('Đã cập nhật thứ tự và ảnh đại diện.');
      setRefreshRevision((value) => value + 1); onUpdated();
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Không thể sắp xếp ảnh sản phẩm.'); }
    finally { setBusy(false); }
  };

  const remove = async (media: ProductMedia) => {
    if (!collection || locked || !canWrite || !globalThis.confirm('Xóa ảnh này khỏi sản phẩm?')) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      const next = await deleteProductMedia(product.id, media.id, collection.product_version, newIdempotencyKey('product-media-delete'));
      setCollection(next); setNotice('Đã xóa ảnh sản phẩm.');
      setRefreshRevision((value) => value + 1); onUpdated();
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Không thể xóa ảnh.'); }
    finally { setBusy(false); }
  };

  const move = (index: number, direction: -1 | 1) => {
    const media = scopedPreviews.map((item) => item.media), target = index + direction;
    if (!media[index] || !media[target]) return;
    [media[index], media[target]] = [media[target]!, media[index]!];
    void updateOrder(media, media.find((item) => item.is_primary)?.id ?? media[0]!.id);
  };

  return <Card role="region" className="grid min-w-0 gap-5" aria-label="Quản lý ảnh sản phẩm">
    <header className="flex flex-wrap items-start justify-between gap-3">
      <div><p className="font-body text-caption font-semibold uppercase tracking-[0.12em] text-octo-ember">HÌNH ẢNH SẢN PHẨM</p><h2 className="mt-1 font-display text-xl font-bold text-on-surface">Thư viện ảnh</h2><p className="mt-1 font-body text-body-sm text-graphite">Thêm ảnh, chọn ảnh đại diện và sắp xếp thứ tự hiển thị.</p></div>
      <Button size="sm" variant="ghost" disabled={locked} onClick={() => { setError(null); setRefreshRevision((value) => value + 1); }}>Làm mới ảnh</Button>
    </header>

    <div className="flex flex-wrap items-end justify-between gap-3">
      <label className="grid min-w-0 gap-1 font-body text-body-sm font-semibold text-on-surface">Nhóm ảnh
        <select aria-label="Nhóm ảnh" value={scopeId} disabled={locked || pending.length > 0} onChange={(event) => { setScopeId(event.target.value); setError(null); setNotice(null); }} className="min-h-11 w-full max-w-full rounded-control border border-outline-variant bg-pure-white px-3 font-normal sm:min-w-64">
          {!scopes.length && <option value="">Chưa có màu sản phẩm</option>}
          {colors.map((color) => <option key={color} value={`color:${color}`}>Màu {productColorLabel(color)} · {product.variants.filter((variant) => variant.color === color).length} size</option>)}
          {variantScopes.map((variant) => <option key={variant.id} value={variant.id}>Ảnh riêng đã có · {variant.sku}</option>)}
          {hasLegacyImages && <option value="">Ảnh cũ chưa phân màu</option>}
        </select>
      </label>
      <span className="font-body text-caption text-graphite">{scopedPreviews.length}/50 ảnh trong nhóm · {collection?.media.length ?? '…'}/100 ảnh sản phẩm</span>
    </div>
    <p className="-mt-2 text-caption text-graphite">{colorCode ? `Ảnh màu ${productColorLabel(colorCode)} dùng chung cho tất cả size cùng màu.` : variantId ? `Ảnh riêng của SKU ${scopeName}.` : hasLegacyImages ? 'Đây là các ảnh đã lưu trước đây. Chọn một màu để thêm ảnh mới.' : 'Thêm màu sản phẩm trước khi tải ảnh.'}</p>
    {canWrite && scopeId && <CatalogImagePicker key={product.id} productId={product.id} disabled={locked || !collection} choose={chooseFiles} />}
    {pending.length ? <p className="-mt-3 text-caption text-graphite">Tải lên hoặc bỏ các ảnh đã chọn trước khi chuyển nhóm ảnh.</p> : null}

    {canWrite && scopeId ? <div onDragOver={(event) => { event.preventDefault(); if (!locked && collection) setDragging(true); }} onDragLeave={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false); }} onDrop={(event) => { event.preventDefault(); setDragging(false); void chooseFiles(Array.from(event.dataTransfer.files)); }} className={`grid justify-items-center gap-2 rounded-card border-2 border-dashed p-5 text-center transition-colors sm:p-7 ${dragging ? 'border-carbon bg-surface-container' : 'border-outline-variant bg-surface-container-low/50'}`}>
      <span aria-hidden="true" className="material-symbols-outlined text-3xl text-graphite">add_photo_alternate</span>
      <p className="font-body text-body-sm font-semibold text-on-surface">Kéo thả ảnh vào đây hoặc chọn từ thiết bị</p>
      <p className="max-w-lg text-caption text-graphite">JPG, PNG, WebP hoặc AVIF. Ảnh lớn được tối ưu về tối đa 5 MB trước khi tải lên.</p>
      <input ref={fileInput} aria-label="Chọn ảnh sản phẩm" type="file" accept={PRODUCT_IMAGE_ACCEPT} multiple disabled={locked || !collection} className="sr-only" onChange={(event) => { const files = Array.from(event.target.files ?? []); event.target.value = ''; void chooseFiles(files); }} />
      <Button variant="secondary" disabled={locked || !collection} loading={preparing} loadingLabel="Đang đọc ảnh…" onClick={() => fileInput.current?.click()}>Chọn ảnh</Button>
    </div> : !canWrite && <p className="text-caption text-graphite">{disabledReason}</p>}

    {error ? <p role="alert" className="rounded-control border border-error/20 bg-error-container/30 p-3 text-body-sm text-error">{error}</p> : null}
    {notice ? <p role="status" className="rounded-control bg-badge-progress-bg p-3 text-body-sm text-badge-progress-text">{notice}</p> : null}
    {pending.length ? <section aria-label="Ảnh đã chọn" className="grid gap-3 rounded-card border border-outline-variant bg-surface-container-low/40 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2"><h3 className="font-body text-body-sm font-semibold">{pending.length} ảnh chờ tải lên cho {scopeName}</h3><Button size="sm" variant="ghost" disabled={locked} onClick={() => discard()}>Bỏ tất cả</Button></div>
      <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
        {pending.map((item) => <li key={item.id} className="relative grid min-w-0 content-start gap-1 rounded-control border border-outline-variant bg-pure-white p-2">
          <img src={item.url} alt={`Xem trước ${item.file.name}`} className="aspect-square w-full rounded-control bg-surface-container-low object-contain" />
          <button type="button" aria-label={`Bỏ ảnh ${item.file.name}`} disabled={locked} onClick={() => discard(item.id)} className="absolute right-3 top-3 flex size-8 items-center justify-center rounded-full border border-outline-variant bg-pure-white/95 text-graphite disabled:opacity-40"><span aria-hidden="true" className="material-symbols-outlined text-lg">close</span></button>
          <p title={item.file.name} className="truncate text-caption font-semibold text-on-surface">{item.file.name}</p>
          <p className="text-caption text-graphite">{item.width} × {item.height} · {fileSize(item.file.size)}</p>
          {item.adjusted ? <span className="text-caption text-badge-progress-text">Đã tối ưu định dạng / dung lượng</span> : null}
          {item.error ? <p className="text-caption text-error">Chưa tải lên · thử lại</p> : null}
        </li>)}
      </ul>
      <div className="flex flex-wrap items-center justify-between gap-3 border-t border-outline-variant/60 pt-3"><p role="status" className="text-caption text-graphite">{progress ? `Đang tải ảnh ${progress.current}/${progress.total}…` : 'Kiểm tra ảnh xem trước rồi bấm tải lên để lưu.'}</p><Button disabled={locked || !collection} loading={busy} loadingLabel={progress ? `Đang tải ${progress.current}/${progress.total}…` : 'Đang lưu…'} onClick={() => void upload()}>Tải lên {pending.length} ảnh</Button></div>
    </section> : null}

    {!collection && !error ? <p role="status" className="text-body-sm text-graphite">Đang tải thư viện ảnh…</p> : null}
    {collection && scopeId && !scopedPreviews.length ? <div className="rounded-card border border-outline-variant/60 p-6 text-center"><p className="font-body text-body-sm font-semibold text-on-surface">Chưa có ảnh cho {scopeName}</p><p className="mt-1 text-caption text-graphite">Thêm ảnh rõ nét để khách dễ nhận biết sản phẩm.</p></div> : null}
    {scopedPreviews.length ? <ol className="grid grid-cols-2 gap-3 lg:grid-cols-4" aria-label="Thứ tự ảnh">
      {scopedPreviews.map(({ media, url }, index) => <li key={media.id} className="grid min-w-0 content-start gap-3 rounded-card border border-outline-variant bg-pure-white p-3">
        <div className="relative">{url ? <img src={url} alt={`Ảnh sản phẩm ${index + 1}`} className="aspect-square w-full rounded-control bg-surface-container-low object-contain" /> : <div className="grid aspect-square place-content-center rounded-control bg-surface-container text-caption text-graphite">Không tải được ảnh</div>}{media.is_primary ? <span className="absolute bottom-2 left-2 rounded-full bg-carbon px-2 py-1 text-caption font-semibold text-pure-white">Ảnh đại diện</span> : null}</div>
        <div className="flex flex-wrap items-center justify-between gap-1 text-caption text-graphite"><span>Ảnh {index + 1}</span><span>{fileSize(media.byte_size)}</span></div>
        {!media.is_primary ? <Button size="sm" variant="secondary" disabled={locked || !canWrite} onClick={() => void updateOrder(scopedPreviews.map((item) => item.media), media.id)}>Đặt làm đại diện</Button> : null}
        <div className="flex flex-wrap items-center gap-1 border-t border-outline-variant/50 pt-2">
          <Button size="sm" variant="ghost" disabled={locked || !canWrite || index === 0} aria-label={`Di chuyển ảnh ${index + 1} lên`} onClick={() => move(index, -1)}><span aria-hidden="true">←</span></Button>
          <Button size="sm" variant="ghost" disabled={locked || !canWrite || index === scopedPreviews.length - 1} aria-label={`Di chuyển ảnh ${index + 1} xuống`} onClick={() => move(index, 1)}><span aria-hidden="true">→</span></Button>
          <Button size="sm" variant="ghost" className="ml-auto text-error" disabled={locked || !canWrite} aria-label={`Xóa ảnh ${index + 1}`} onClick={() => void remove(media)}>Xóa</Button>
        </div>
      </li>)}
    </ol> : null}
  </Card>;
}
