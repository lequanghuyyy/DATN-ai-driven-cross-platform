import { useRef, useState } from 'react';
import { createProductVariant, listProductMedia, uploadProductMedia, type CreateProductVariantInput } from '../../../api/products';
import type { LlmVariantSuggestion } from '../../../api/llm';
import { AiVariantSuggestion, type VariantSketch } from '../../ai-assist/AiSuggestPanels';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { newIdempotencyKey } from '../product.write';
import { PRODUCT_IMAGE_ACCEPT, prepareProductImage } from '../product.image';
import { ProductColorSelect } from './ProductColorSelect';
import { productColorLabel } from '../product.colors';
import { ApiRequestError } from '../../../core/api-error';

type Form = { sku: string; color: string; size: string; price: string; barcode: string; length: string; width: string; height: string; weight: string };
const empty: Form = { sku: '', color: '', size: '', price: '', barcode: '', length: '', width: '', height: '', weight: '' };
const CODE = /^[A-Z0-9][A-Z0-9._-]*$/;

/** What the AI needs to propose variants that fit: the product's name and code, and the colours and sizes it already has. */
export type VariantAssistContext = { name: string; masterSku: string; category: string; variants: VariantSketch[] };

export function AddProductVariantPanel({ productId, canWrite, disabledReason, onAdded, assist }: {
  productId: string; canWrite: boolean; disabledReason?: string; onAdded: () => void; assist?: VariantAssistContext;
}) {
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState<Form>(empty);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState<string | null>(null);
  const [file, setFile] = useState<File | null>(null);
  const [created, setCreated] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const attempt = useRef<{ payload: string; key: string } | null>(null);
  const imageAttempt = useRef<{ file: File; key: string; version: number } | null>(null);

  const useSuggestion = (variant: LlmVariantSuggestion) => {
    setForm((current) => ({ ...current, sku: variant.sku, color: variant.color, size: variant.size, price: variant.price_minor != null ? String(variant.price_minor) : current.price }));
    setError(null);
    setSaved(null);
  };

  const submit = async () => {
    const sku = form.sku.trim(); const color = form.color.trim(); const size = form.size.trim(); const barcode = form.barcode.trim();
    if (!CODE.test(sku) || sku.length > 64) { setError('SKU không đúng định dạng hoặc dài quá 64 ký tự.'); return; }
    if (!CODE.test(color) || color.length > 64) { setError('Chọn màu sắc cho SKU.'); return; }
    if (!CODE.test(size) || size.length > 32) { setError('Kích cỡ phải dùng mã A-Z/0-9 và tối đa 32 ký tự.'); return; }
    if (form.price && (!/^\d+$/.test(form.price) || !Number.isSafeInteger(Number(form.price)))) { setError('Giá phải là số nguyên không âm.'); return; }
    if (barcode && !/^\d{8,14}$/.test(barcode)) { setError('Barcode phải có từ 8 đến 14 chữ số.'); return; }
    const dimensions = [form.length, form.width, form.height].map((value) => value.trim());
    if (dimensions.some((value) => value !== '' && (!/^\d+(\.\d{1,2})?$/.test(value) || Number(value) <= 0 || Number(value) > 100000)) || form.weight !== '' && (!/^\d+$/.test(form.weight) || Number(form.weight) <= 0 || Number(form.weight) > 100000000)) {
      setError('Nhập trọng lượng bằng gram; kích thước bằng cm và tối đa 2 chữ số thập phân. Các số đã nhập phải lớn hơn 0.'); return;
    }
    if (created && !file) { setError('Chọn lại ảnh để hoàn tất tạo SKU.'); return; }
    const input: CreateProductVariantInput = {
      sku, color, size, color_description: productColorLabel(color),
      ...(form.price ? { price_minor: Number(form.price) } : {}),
      ...(barcode ? { barcode } : {}),
      ...(dimensions.some(Boolean) || form.weight ? { package: { ...(form.length ? { length_cm: form.length.trim() } : {}), ...(form.width ? { width_cm: form.width.trim() } : {}), ...(form.height ? { height_cm: form.height.trim() } : {}), ...(form.weight ? { weight_kg: String(Number(form.weight) / 1000) } : {}) } } : {}),
      ...((file || created) ? { awaiting_image: true } : {}),
    };
    const payload = JSON.stringify(input);
    if (!attempt.current || attempt.current.payload !== payload) attempt.current = { payload, key: newIdempotencyKey('variant-create') };
    setBusy(true); setError(null); setSaved(null);
    let variantCreated = false;
    try {
      const image = file ? await prepareProductImage(file) : null;
      await createProductVariant(productId, input, attempt.current.key);
      variantCreated = true;
      setCreated(true);
      if (image) {
        const media = await listProductMedia(productId);
        if (!imageAttempt.current || imageAttempt.current.file !== file) imageAttempt.current = { file: file!, key: newIdempotencyKey('product-media-upload'), version: media.product_version };
        try {
          await uploadProductMedia(productId, image.file, imageAttempt.current.version, imageAttempt.current.key, undefined, color);
        } catch (cause) {
          if (cause instanceof ApiRequestError && cause.code === 'PRODUCT_REVISION_STALE') imageAttempt.current = null;
          throw cause;
        }
      }
      attempt.current = null;
      imageAttempt.current = null;
      setForm(empty);
      setFile(null);
      setCreated(false);
      if (fileInput.current) fileInput.current.value = '';
      setSaved(sku);
      onAdded();
    } catch (cause) {
      setError((variantCreated ? 'SKU đã được tạo nhưng ảnh chưa tải xong. Hãy thử lưu lại hoặc tải ảnh cho SKU trong mục Ảnh sản phẩm để tiếp tục đồng bộ. ' : '') + (cause instanceof Error ? cause.message : 'Không thêm được biến thể.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section aria-label="Thêm biến thể cho sản phẩm" className="grid gap-4 rounded-card border border-line bg-white p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div><h2 className="font-display text-lg font-bold">Thêm SKU cho sản phẩm này</h2><p className="font-body text-caption text-graphite">Thông tin sản phẩm gốc được giữ nguyên. SKU mới có tồn kho bằng 0.</p></div>
        <Button size="sm" variant="secondary" disabled={!canWrite || busy} title={!canWrite ? disabledReason : undefined} onClick={() => { setOpen((value) => !value); setError(null); }}>
          {open ? 'Đóng biểu mẫu' : 'Thêm biến thể'}
        </Button>
      </div>
      {!canWrite ? <p className="font-body text-caption text-graphite">{disabledReason}</p> : null}
      {open ? <>
        {assist && canWrite && !created ? <AiVariantSuggestion productName={assist.name} masterSku={assist.masterSku} category={assist.category} existing={assist.variants} onPick={useSuggestion} /> : null}
        <fieldset disabled={created} className="grid gap-3 sm:grid-cols-2">
          <Input label="SKU" maxLength={64} value={form.sku} disabled={busy || !canWrite} onChange={(event) => { setForm((current) => ({ ...current, sku: event.target.value })); setError(null); }} />
          <ProductColorSelect label="Màu sắc" value={form.color} existingColors={assist?.variants.map((variant) => variant.color)} disabled={busy || !canWrite} onChange={(event) => { setForm((current) => ({ ...current, color: event.target.value })); setError(null); }} />
          <Input label="Kích cỡ" maxLength={32} value={form.size} disabled={busy || !canWrite} onChange={(event) => { setForm((current) => ({ ...current, size: event.target.value })); setError(null); }} />
          <Input label="Giá VND (không bắt buộc)" inputMode="numeric" value={form.price} disabled={busy || !canWrite} onChange={(event) => { setForm((current) => ({ ...current, price: event.target.value })); setError(null); }} />
          <Input label="Barcode (không bắt buộc)" inputMode="numeric" maxLength={14} value={form.barcode} disabled={busy || !canWrite} onChange={(event) => { setForm((current) => ({ ...current, barcode: event.target.value })); setError(null); }} />
          <Input label="Dài kiện hàng (cm)" inputMode="decimal" value={form.length} disabled={busy || !canWrite} onChange={(event) => setForm((current) => ({ ...current, length: event.target.value }))} />
          <Input label="Rộng kiện hàng (cm)" inputMode="decimal" value={form.width} disabled={busy || !canWrite} onChange={(event) => setForm((current) => ({ ...current, width: event.target.value }))} />
          <Input label="Cao kiện hàng (cm)" inputMode="decimal" value={form.height} disabled={busy || !canWrite} onChange={(event) => setForm((current) => ({ ...current, height: event.target.value }))} />
          <Input label="Trọng lượng SKU (g)" inputMode="numeric" value={form.weight} disabled={busy || !canWrite} onChange={(event) => setForm((current) => ({ ...current, weight: event.target.value }))} />
        </fieldset>
        <p className="font-body text-caption text-graphite">Trọng lượng theo từng SKU. Kích thước còn trống có thể dùng thông số đóng gói chung khi đăng lên kênh.</p>
        <label className="grid gap-2 rounded-control border border-dashed border-outline-variant bg-surface-container-low p-4 font-body text-body-sm">Ảnh màu áo (không bắt buộc)
          <input ref={fileInput} type="file" accept={PRODUCT_IMAGE_ACCEPT} disabled={busy || !canWrite} onChange={(event) => { setFile(event.target.files?.[0] ?? null); setError(null); }} className="min-h-11 max-w-full text-caption file:mr-3 file:rounded-control file:border-0 file:bg-pure-white file:px-3 file:py-2 file:font-semibold" />
          <span className="text-caption text-graphite">Ảnh dùng chung cho mọi size cùng màu. Để trống để dùng bộ ảnh màu đã có hoặc ảnh chung sản phẩm. JPG, PNG, WebP hoặc AVIF.</span>
        </label>
        {error ? <p role="alert" className="font-body text-body-sm text-error">{error}</p> : null}
        {saved ? <p role="status" className="font-body text-body-sm text-badge-progress-text">Đã thêm {saved}; tồn kho hiện bằng 0.</p> : null}
        <Button disabled={!canWrite || busy} loading={busy} loadingLabel="Đang thêm…" onClick={() => void submit()} className="justify-self-start">Lưu biến thể</Button>
      </> : null}
    </section>
  );
}
