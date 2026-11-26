import { useRef, useState } from 'react';
import { createProduct, type CreateProductInput } from '../../../api/products';
import type { LlmProductSuggestion } from '../../../api/llm';
import { AiProductSuggestion } from '../../ai-assist/AiSuggestPanels';
import { AiDescriptionField, type ContentApplied } from '../../ai-assist/AiDescriptionField';
import type { LlmContentRequest, LlmContentSuggestion } from '../../../api/llm';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { newIdempotencyKey } from '../product.write';

const CODE_PATTERN = /^[A-Z0-9][A-Z0-9._-]*$/;

type FormState = {
  name: string; masterSku: string; category: string; brand: string; description: string;
  shortDescription: string; attributesJson: string; weightGrams: string;
  lengthMM: string; widthMM: string; heightMM: string; condition: string;
  variants: VariantForm[];
};

type VariantForm = { sku: string; color: string; size: string; price: string; barcode: string };

const emptyVariant = (): VariantForm => ({ sku: '', color: '', size: '', price: '', barcode: '' });

const emptyForm: FormState = {
  name: '', masterSku: '', category: '', brand: '', description: '', shortDescription: '',
  attributesJson: '{}', weightGrams: '', lengthMM: '', widthMM: '', heightMM: '', condition: '',
  variants: [emptyVariant()],
};

function optionalPositiveInteger(value: string, maximum: number): boolean {
  return value === '' || (/^\d+$/.test(value) && Number.isSafeInteger(Number(value)) && Number(value) > 0 && Number(value) <= maximum);
}

function parseAttributes(value: string): Record<string, string> | null {
  try {
    const parsed: unknown = JSON.parse(value || '{}');
    if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) return null;
    const entries = Object.entries(parsed as Record<string, unknown>);
    if (entries.length > 100 || entries.some(([key, item]) => !key.trim() || key.length > 100 || typeof item !== 'string' || item.length > 1000)) return null;
    return Object.fromEntries(entries.map(([key, item]) => [key.trim(), (item as string).trim()]));
  } catch {
    return null;
  }
}

/** An upper-case code the product API accepts (accents removed), or '' when nothing usable is left. */
function toCode(value: string, max: number): string {
  const code = value.normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/đ/gi, 'd').trim().toUpperCase()
    .replace(/[^A-Z0-9._-]+/g, '-').replace(/-{2,}/g, '-').replace(/^[^A-Z0-9]+|[^A-Z0-9]+$/g, '');
  return code.length > 0 && code.length <= max && CODE_PATTERN.test(code) ? code : '';
}

const positiveWhole = (value: string): number | undefined => (/^\d+$/.test(value.trim()) && Number(value) > 0 ? Number(value) : undefined);

function validate(form: FormState): string | null {
  if (!form.name.trim() || form.name.trim().length > 200) return 'Tên sản phẩm là bắt buộc và tối đa 200 ký tự.';
  if (!CODE_PATTERN.test(form.masterSku.trim()) || form.masterSku.trim().length > 64) return 'Master SKU phải gồm A-Z, 0-9, dấu chấm, gạch dưới hoặc gạch ngang; tối đa 64 ký tự.';
  if (!form.category.trim()) return 'Danh mục là bắt buộc.';
  if (form.shortDescription.trim().length > 500) return 'Mô tả ngắn tối đa 500 ký tự.';
  if (!optionalPositiveInteger(form.weightGrams, 100_000_000) || !optionalPositiveInteger(form.lengthMM, 10_000_000) || !optionalPositiveInteger(form.widthMM, 10_000_000) || !optionalPositiveInteger(form.heightMM, 10_000_000)) return 'Trọng lượng và kích thước vượt giới hạn; dùng số nguyên dương hoặc để trống nếu chưa biết.';
  if (parseAttributes(form.attributesJson) === null) return 'Thuộc tính phải là JSON object gồm tối đa 100 cặp key/value dạng chuỗi.';
  if (form.condition && !['new', 'used', 'refurbished', 'for_parts'].includes(form.condition)) return 'Tình trạng sản phẩm không hợp lệ.';
  if (form.variants.length === 0) return 'Thêm ít nhất một biến thể.';
  const seenSKUs = new Set<string>();
  const seenAttributes = new Set<string>();
  const seenBarcodes = new Set<string>();
  for (let index = 0; index < form.variants.length; index += 1) {
    const variant = form.variants[index]!;
    const row = `Biến thể ${index + 1}: `;
    const sku = variant.sku.trim(); const color = variant.color.trim(); const size = variant.size.trim(); const barcode = variant.barcode.trim();
    if (!CODE_PATTERN.test(sku) || sku.length > 64) return `${row}SKU không đúng định dạng hoặc dài quá 64 ký tự.`;
    if (!CODE_PATTERN.test(color) || color.length > 64) return `${row}màu phải dùng mã A-Z/0-9 và tối đa 64 ký tự.`;
    if (!CODE_PATTERN.test(size) || size.length > 32) return `${row}kích cỡ phải dùng mã A-Z/0-9 và tối đa 32 ký tự.`;
    if (!variant.price.trim()) return `${row}giá bán là bắt buộc.`;
    if (!/^\d+$/.test(variant.price) || !Number.isSafeInteger(Number(variant.price))) return `${row}giá phải là số nguyên không âm.`;
    if (barcode && !/^\d{8,14}$/.test(barcode)) return `${row}barcode phải có từ 8 đến 14 chữ số.`;
    if (seenSKUs.has(sku)) return `${row}SKU bị trùng với một biến thể khác.`;
    if (seenAttributes.has(`${color}\0${size}`)) return `${row}cặp màu và kích cỡ bị trùng.`;
    if (barcode && seenBarcodes.has(barcode)) return `${row}barcode bị trùng với một biến thể khác.`;
    seenSKUs.add(sku); seenAttributes.add(`${color}\0${size}`); if (barcode) seenBarcodes.add(barcode);
  }
  return null;
}

export function CreateProductPanel({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [form, setForm] = useState(emptyForm);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const attempt = useRef<{ payload: string; key: string } | null>(null);

  const field = (name: Exclude<keyof FormState, 'variants'>) => ({
    value: form[name],
    onChange: (event: React.ChangeEvent<HTMLInputElement>) => {
      setForm((current) => ({ ...current, [name]: event.target.value }));
      setError(null);
    },
  });

  // Fills the form from an AI draft. It is a click the seller made, and nothing is saved until "Tạo sản phẩm".
  // The form as it is now, for the AI description button: it must read what has been typed since the last render.
  const formRef = useRef(form);
  formRef.current = form;

  /** The product as typed so far, for "Gợi ý mô tả". Null until there is a name to write about. */
  const buildContentRequest = (): LlmContentRequest | null => {
    const current = formRef.current;
    if (current.name.trim().length < 2) return null;
    return {
      name: current.name.trim(),
      ...(current.category.trim() ? { category: current.category.trim() } : {}),
      ...(current.brand.trim() ? { brand: current.brand.trim() } : {}),
      ...(current.shortDescription.trim() ? { short_description: current.shortDescription.trim() } : {}),
      ...(current.description.trim() ? { description: current.description.trim() } : {}),
      ...(parseAttributes(current.attributesJson) && Object.keys(parseAttributes(current.attributesJson)!).length > 0 ? { attributes: parseAttributes(current.attributesJson)! } : {}),
      variants: current.variants.filter((variant) => variant.color.trim() || variant.size.trim()).map((variant) => ({ color: variant.color.trim(), size: variant.size.trim() })),
      ...(current.condition ? { condition: current.condition as LlmContentRequest['condition'] } : {}),
      // Sent so the model does not contradict what is already filled in.
      ...(positiveWhole(current.weightGrams) ? { weight_grams: positiveWhole(current.weightGrams)! } : {}),
      ...(positiveWhole(current.lengthMM) ? { length_mm: positiveWhole(current.lengthMM)! } : {}),
      ...(positiveWhole(current.widthMM) ? { width_mm: positiveWhole(current.widthMM)! } : {}),
      ...(positiveWhole(current.heightMM) ? { height_mm: positiveWhole(current.heightMM)! } : {}),
    };
  };

  /**
   * Puts the suggestion into the form: the description is replaced (that is what the button is for), every other field
   * only when it is still empty, so nothing the seller typed is overwritten. Returns what changed and how to undo it.
   */
  const applyContent = (suggestion: LlmContentSuggestion): ContentApplied => {
    const current = formRef.current;
    const patch: Partial<FormState> = {};
    const filled: string[] = [];
    if (suggestion.description) { patch.description = suggestion.description; filled.push('mô tả'); }
    if (!current.category.trim() && suggestion.category) { patch.category = suggestion.category; filled.push('danh mục'); }
    if (!current.brand.trim() && suggestion.brand) { patch.brand = suggestion.brand; filled.push('thương hiệu'); }
    if (!current.shortDescription.trim() && suggestion.short_description) { patch.shortDescription = suggestion.short_description; filled.push('mô tả ngắn'); }
    const noAttributes = Object.keys(parseAttributes(current.attributesJson) ?? { x: 'x' }).length === 0;
    if (noAttributes && Object.keys(suggestion.attributes).length > 0) { patch.attributesJson = JSON.stringify(suggestion.attributes, null, 2); filled.push('thuộc tính'); }
    if (!current.condition && suggestion.condition) { patch.condition = suggestion.condition; filled.push('tình trạng'); }
    // Size and weight go into their own boxes, only where the seller has not typed a number.
    const sized = [
      ['lengthMM', suggestion.length_mm], ['widthMM', suggestion.width_mm], ['heightMM', suggestion.height_mm],
    ] as const;
    let sizeFilled = false;
    for (const [key, value] of sized) {
      if (!current[key].trim() && value) { patch[key] = String(value); sizeFilled = true; }
    }
    if (sizeFilled) filled.push('kích thước');
    if (!current.weightGrams.trim() && suggestion.weight_grams) { patch.weightGrams = String(suggestion.weight_grams); filled.push('trọng lượng'); }
    // The Master SKU, and from it the variant SKUs: the seller typed colour and size, the code follows.
    if (!current.masterSku.trim() && suggestion.master_sku) { patch.masterSku = suggestion.master_sku; filled.push('Master SKU'); }
    const master = toCode(patch.masterSku ?? current.masterSku, 64);
    if (master) {
      const onlyEmptyRow = current.variants.length === 1 && Object.values(current.variants[0]!).every((value) => !value.trim());
      if (onlyEmptyRow) {
        patch.variants = [{ ...current.variants[0]!, sku: toCode(`${master}-DEFAULT-ONESIZE`, 64), color: 'DEFAULT', size: 'ONESIZE' }];
        filled.push('biến thể mặc định');
      } else {
        let changed = false;
        const next = current.variants.map((variant) => {
          if (variant.sku.trim()) return variant;
          const color = toCode(variant.color, 64);
          const size = toCode(variant.size, 32);
          const sku = color && size ? toCode(`${master}-${color}-${size}`, 64) : '';
          if (!sku) return variant;
          changed = true;
          return { ...variant, sku };
        });
        if (changed) { patch.variants = next; filled.push('SKU biến thể'); }
      }
    }
    const previous: Partial<FormState> = Object.fromEntries(Object.keys(patch).map((key) => [key, current[key as keyof FormState]]));
    setForm((state) => ({ ...state, ...patch }));
    setError(null);
    return { filled, undo: () => setForm((state) => ({ ...state, ...previous })) };
  };

  const applySuggestion = (suggestion: LlmProductSuggestion) => {
    setForm((current) => ({
      ...current,
      name: suggestion.name,
      masterSku: suggestion.master_sku || current.masterSku,
      category: suggestion.category || current.category,
      brand: suggestion.brand || current.brand,
      description: suggestion.description || current.description,
      shortDescription: suggestion.short_description || current.shortDescription,
      attributesJson: Object.keys(suggestion.attributes).length > 0 ? JSON.stringify(suggestion.attributes, null, 2) : current.attributesJson,
      variants: suggestion.variants.length > 0
        ? suggestion.variants.map((variant) => ({ sku: variant.sku, color: variant.color, size: variant.size, price: variant.price_minor != null ? String(variant.price_minor) : '', barcode: '' }))
        : current.variants,
      condition: suggestion.condition || current.condition,
      weightGrams: suggestion.weight_grams != null ? String(suggestion.weight_grams) : current.weightGrams,
      lengthMM: suggestion.length_mm != null ? String(suggestion.length_mm) : current.lengthMM,
      widthMM: suggestion.width_mm != null ? String(suggestion.width_mm) : current.widthMM,
      heightMM: suggestion.height_mm != null ? String(suggestion.height_mm) : current.heightMM,
    }));
    setError(null);
  };

  const submit = async () => {
    const validation = validate(form);
    if (validation) { setError(validation); return; }
    const input: CreateProductInput = {
      name: form.name.trim(), master_sku: form.masterSku.trim(), category: form.category.trim(), currency: 'VND', variants: form.variants.map((formVariant) => ({
        sku: formVariant.sku.trim(), color: formVariant.color.trim(), size: formVariant.size.trim(),
        price_minor: Number(formVariant.price),
        ...(formVariant.barcode.trim() ? { barcode: formVariant.barcode.trim() } : {}),
      })),
      ...(form.brand.trim() ? { brand: form.brand.trim() } : {}),
      ...(form.description.trim() ? { description: form.description.trim() } : {}),
      ...(form.shortDescription.trim() ? { short_description: form.shortDescription.trim() } : {}),
      attributes: parseAttributes(form.attributesJson) ?? {},
      ...(form.weightGrams ? { weight_grams: Number(form.weightGrams) } : {}),
      ...(form.lengthMM ? { length_mm: Number(form.lengthMM) } : {}),
      ...(form.widthMM ? { width_mm: Number(form.widthMM) } : {}),
      ...(form.heightMM ? { height_mm: Number(form.heightMM) } : {}),
      ...(form.condition ? { condition: form.condition as CreateProductInput['condition'] } : {}),
    };
    const payload = JSON.stringify(input);
    if (!attempt.current || attempt.current.payload !== payload) attempt.current = { payload, key: newIdempotencyKey('product-create') };
    setBusy(true);
    setError(null);
    try {
      await createProduct(input, attempt.current.key);
      attempt.current = null;
      setForm(emptyForm);
      onCreated();
      onClose();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không tạo được sản phẩm.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <section aria-label="Tạo sản phẩm" className="grid gap-4 rounded-card border border-line bg-white p-5">
      <div className="flex items-start justify-between gap-3"><div><h2 className="font-display text-lg font-bold">Thêm sản phẩm</h2><p className="font-body text-caption text-graphite">Sản phẩm mới được tạo ở trạng thái draft với tồn kho bằng 0.</p></div><Button variant="ghost" size="sm" onClick={onClose}>Đóng</Button></div>
      <AiProductSuggestion category={form.category} masterSku={form.masterSku} onApply={applySuggestion} />
      <div className="grid gap-3 sm:grid-cols-2">
        <Input label="Tên sản phẩm" maxLength={200} {...field('name')} />
        <Input label="Master SKU" maxLength={64} {...field('masterSku')} />
        <Input label="Danh mục" {...field('category')} />
        <Input label="Thương hiệu (không bắt buộc)" {...field('brand')} />
        <AiDescriptionField id="product-description" label="Mô tả (không bắt buộc)" value={form.description}
          onChange={(value) => { setForm((current) => ({ ...current, description: value })); setError(null); }}
          buildRequest={buildContentRequest} apply={applyContent} />
        <Input label="Mô tả ngắn (tối đa 500 ký tự)" maxLength={500} className="sm:col-span-2" {...field('shortDescription')} />
        <Input label="Trọng lượng (g, tùy chọn)" type="number" min={1} max={100000000} step={1} inputMode="numeric" {...field('weightGrams')} />
        <Input label="Chiều dài (mm, tùy chọn)" type="number" min={1} max={10000000} step={1} inputMode="numeric" {...field('lengthMM')} />
        <Input label="Chiều rộng (mm, tùy chọn)" type="number" min={1} max={10000000} step={1} inputMode="numeric" {...field('widthMM')} />
        <Input label="Chiều cao (mm, tùy chọn)" type="number" min={1} max={10000000} step={1} inputMode="numeric" {...field('heightMM')} />
        <label className="grid gap-1 font-body text-caption font-semibold text-on-surface">Tình trạng (tùy chọn)
          <select value={form.condition} onChange={(event) => setForm((current) => ({ ...current, condition: event.target.value }))} className="min-h-11 rounded-control border border-outline-variant bg-pure-white px-3 text-body-sm">
            <option value="">Chưa xác định</option><option value="new">Mới</option><option value="used">Đã qua sử dụng</option><option value="refurbished">Tân trang</option><option value="for_parts">Lấy linh kiện</option>
          </select>
        </label>
        <label className="grid gap-1 font-body text-caption font-semibold text-on-surface sm:col-span-2">Thuộc tính marketplace (JSON object, tùy chọn)
          <textarea value={form.attributesJson} onChange={(event) => setForm((current) => ({ ...current, attributesJson: event.target.value }))} rows={4} className="rounded-control border border-outline-variant bg-pure-white p-3 font-mono text-caption" aria-label="Thuộc tính marketplace" />
        </label>
      </div>
      <div className="grid gap-3 rounded-control border border-line p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div><h3 className="font-display font-bold">Biến thể / SKU</h3><p className="font-body text-caption text-graphite">Khai báo các màu và kích cỡ của sản phẩm này.</p></div>
          <Button type="button" size="sm" variant="secondary" onClick={() => setForm((current) => ({ ...current, variants: [...current.variants, emptyVariant()] }))}>+ Thêm SKU</Button>
        </div>
        {form.variants.map((variant, index) => (
          <fieldset key={index} className="grid gap-3 rounded-control bg-surface-container-low p-3 sm:grid-cols-2">
            <legend className="px-1 font-body text-caption font-semibold text-graphite">Biến thể {index + 1}</legend>
            <Input label="SKU" maxLength={64} value={variant.sku} onChange={(event) => setForm((current) => ({ ...current, variants: current.variants.map((item, itemIndex) => itemIndex === index ? { ...item, sku: event.target.value } : item) }))} />
            <Input label="Màu" maxLength={64} value={variant.color} onChange={(event) => setForm((current) => ({ ...current, variants: current.variants.map((item, itemIndex) => itemIndex === index ? { ...item, color: event.target.value } : item) }))} />
            <Input label="Kích cỡ" maxLength={32} value={variant.size} onChange={(event) => setForm((current) => ({ ...current, variants: current.variants.map((item, itemIndex) => itemIndex === index ? { ...item, size: event.target.value } : item) }))} />
            <Input label="Giá bán (VND)" type="number" min={0} step={1} inputMode="numeric" required value={variant.price} onChange={(event) => setForm((current) => ({ ...current, variants: current.variants.map((item, itemIndex) => itemIndex === index ? { ...item, price: event.target.value } : item) }))} />
            <Input label="Barcode (không bắt buộc)" inputMode="numeric" maxLength={14} value={variant.barcode} onChange={(event) => setForm((current) => ({ ...current, variants: current.variants.map((item, itemIndex) => itemIndex === index ? { ...item, barcode: event.target.value } : item) }))} />
            {form.variants.length > 1 ? <Button type="button" size="sm" variant="ghost" onClick={() => setForm((current) => ({ ...current, variants: current.variants.filter((_, itemIndex) => itemIndex !== index) }))}>Xóa biến thể {index + 1}</Button> : null}
          </fieldset>
        ))}
      </div>
      {error ? <p role="alert" className="font-body text-body-sm text-error">{error}</p> : null}
      <Button onClick={() => void submit()} loading={busy} loadingLabel="Đang tạo…" className="justify-self-start">Tạo sản phẩm</Button>
    </section>
  );
}
