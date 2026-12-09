import { useEffect, useRef, useState } from 'react';
import { createProduct, listProductMedia, uploadProductMedia, type CreateProductInput, type ProductDetail } from '../../../api/products';
import type { LlmProductSuggestion, LlmContentRequest, LlmContentSuggestion } from '../../../api/llm';
import { AiProductSuggestion } from '../../ai-assist/AiSuggestPanels';
import { AiDescriptionField, type ContentApplied } from '../../ai-assist/AiDescriptionField';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { newIdempotencyKey } from '../product.write';
import { ApiRequestError } from '../../../core/api-error';
import { normalizeProductColor, productColorLabel } from '../product.colors';
import { ProductColorSelect } from './ProductColorSelect';
import { ProductImagePicker, type DraftProductImage } from './ProductImagePicker';

type SizeRow = { id: string; sku: string; size: string; weight: string; price: string; barcode: string; length: string; width: string; height: string };
type ColorGroup = { id: string; color: string; price: string; rows: SizeRow[]; images: DraftProductImage[] };
type Form = { name: string; category: string; brand: string; description: string; shortDescription: string; attributes: string; condition: string; length: string; width: string; height: string };
const emptyForm: Form = { name: '', category: '', brand: '', description: '', shortDescription: '', attributes: '{}', condition: '', length: '', width: '', height: '' };
const newRow = (size = ''): SizeRow => ({ id: newIdempotencyKey('size'), size, sku: '', weight: '', price: '', barcode: '', length: '', width: '', height: '' });
const newGroup = (color = ''): ColorGroup => ({ id: newIdempotencyKey('color'), color, price: '', rows: [newRow()], images: [] });
const code = (value: string, limit = 64) => value.normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/đ/gi, 'd').trim().toUpperCase().replace(/[^A-Z0-9._-]+/g, '-').replace(/^[^A-Z0-9]+|[^A-Z0-9]+$/g, '').slice(0, limit);
const presets = ['XS', 'S', 'M', 'L', 'XL', '2XL', '3XL'];
const validMeasure = (value: string) => value === '' || /^\d+(\.\d{1,2})?$/.test(value) && Number(value) > 0 && Number(value) <= 100000;
function attributesOf(value: string): Record<string, string> | null {
  try { const item: unknown = JSON.parse(value || '{}'); if (!item || typeof item !== 'object' || Array.isArray(item)) return null; const pairs = Object.entries(item); if (pairs.length > 100 || pairs.some(([key, entry]) => !key.trim() || key.length > 100 || typeof entry !== 'string' || entry.length > 1000)) return null; return Object.fromEntries(pairs) as Record<string, string>; } catch { return null; }
}

export function CreateProductPanel({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [form, setForm] = useState<Form>(emptyForm);
  const [groups, setGroups] = useState<ColorGroup[]>(() => [newGroup()]);
  const [commonImages, setCommonImages] = useState<DraftProductImage[]>([]);
  const [preparing, setPreparing] = useState<Set<string>>(() => new Set());
  const [busy, setBusy] = useState(false);
  const [created, setCreated] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [progress, setProgress] = useState('');
  const masterSku = useRef(`SP-${newIdempotencyKey('product').replace(/[^a-z0-9]/gi, '').slice(-16).toUpperCase()}`);
  const attempt = useRef<{ payload: string; key: string } | null>(null);
  const productRef = useRef<ProductDetail | null>(null);
  const uploaded = useRef(new Set<string>());
  const imageVersions = useRef(new Map<string, number>());
  const imagesRef = useRef<DraftProductImage[]>([]);
  imagesRef.current = [...commonImages, ...groups.flatMap((group) => group.images)];
  useEffect(() => () => imagesRef.current.forEach((image) => URL.revokeObjectURL(image.url)), []);
  const formRef = useRef({ form, groups }); formRef.current = { form, groups };
  const locked = busy || created || preparing.size > 0;
  const rowCount = groups.reduce((total, group) => total + group.rows.length, 0);
  const updateGroup = (id: string, change: (group: ColorGroup) => ColorGroup) => { setGroups((current) => current.map((group) => group.id === id ? change(group) : group)); setError(null); };
  const updateRow = (groupId: string, rowId: string, field: keyof SizeRow, value: string) => updateGroup(groupId, (group) => ({ ...group, rows: group.rows.map((row) => row.id === rowId ? { ...row, [field]: value } : row) }));
  const automaticSku = (group: ColorGroup, row: SizeRow) => [code(form.name, 20) || 'SP', group.color, code(row.size, 20)].filter(Boolean).join('-');
  const preparation = (id: string, value: boolean) => setPreparing((current) => { const next = new Set(current); if (value) next.add(id); else next.delete(id); return next; });
  const field = (key: keyof Form) => ({ value: form[key], disabled: locked, onChange: (event: React.ChangeEvent<HTMLInputElement>) => { setForm((current) => ({ ...current, [key]: event.target.value })); setError(null); } });
  const finish = () => { onCreated(); onClose(); };

  const applySuggestion = (suggestion: LlmProductSuggestion) => {
    setForm((current) => ({ ...current, name: suggestion.name || current.name, category: suggestion.category || current.category, brand: suggestion.brand || current.brand, description: suggestion.description || current.description, shortDescription: suggestion.short_description || current.shortDescription, condition: suggestion.condition || current.condition, attributes: Object.keys(suggestion.attributes).length ? JSON.stringify(suggestion.attributes, null, 2) : current.attributes }));
    if (suggestion.variants.length && !groups.some((group) => group.images.length)) {
      const next: ColorGroup[] = [];
      for (const variant of suggestion.variants) { const color = normalizeProductColor(variant.color); let group = next.find((entry) => entry.color === color); if (!group) { group = { ...newGroup(color), rows: [] }; next.push(group); } group.rows.push({ ...newRow(variant.size), sku: variant.sku, price: variant.price_minor == null ? '' : String(variant.price_minor) }); }
      setGroups(next);
    }
    setError(null);
  };
  const buildContentRequest = (): LlmContentRequest | null => {
    const { form: current, groups: currentGroups } = formRef.current;
    if (current.name.trim().length < 2) return null;
    return { name: current.name.trim(), ...(current.category ? { category: current.category } : {}), ...(current.brand ? { brand: current.brand } : {}), ...(current.description ? { description: current.description } : {}), ...(current.shortDescription ? { short_description: current.shortDescription } : {}), ...(attributesOf(current.attributes) ? { attributes: attributesOf(current.attributes)! } : {}), variants: currentGroups.flatMap((group) => group.rows.map((row) => ({ color: productColorLabel(group.color), size: row.size }))) };
  };
  const applyContent = (suggestion: LlmContentSuggestion): ContentApplied => {
    const before = formRef.current.form;
    const patch: Partial<Form> = { description: suggestion.description || before.description };
    const filled = ['mô tả'];
    if (!before.category && suggestion.category) { patch.category = suggestion.category; filled.push('danh mục'); }
    if (!before.brand && suggestion.brand) { patch.brand = suggestion.brand; filled.push('thương hiệu'); }
    if (!before.shortDescription && suggestion.short_description) { patch.shortDescription = suggestion.short_description; filled.push('mô tả ngắn'); }
    if (!before.condition && suggestion.condition) { patch.condition = suggestion.condition; filled.push('tình trạng'); }
    setForm((current) => ({ ...current, ...patch }));
    return { filled, undo: () => setForm((current) => ({ ...current, ...Object.fromEntries(Object.keys(patch).map((key) => [key, before[key as keyof Form]])) })) };
  };

  const submit = async () => {
    if (busy || preparing.size) return;
    setError(null);
    const variants: CreateProductInput['variants'] = [];
    if (!created) {
      if (!form.name.trim() || !form.category.trim()) { setError('Nhập tên sản phẩm và chọn hoặc nhập danh mục.'); return; }
      const attributes = attributesOf(form.attributes);
      if (!attributes) { setError('Thuộc tính bổ sung chưa hợp lệ. Kiểm tra lại trong phần Thông tin nâng cao.'); return; }
      const seenColors = new Set<string>(), seenSkus = new Set<string>(), seenOptions = new Set<string>();
      for (const group of groups) {
        if (!group.color) { setError('Chọn màu sắc cho từng nhóm trước khi tạo sản phẩm.'); return; }
        if (seenColors.has(group.color)) { setError(`Màu ${productColorLabel(group.color)} đã có. Thêm các size vào cùng một nhóm màu.`); return; }
        seenColors.add(group.color);
        for (const row of group.rows) {
          const sku = row.sku.trim() || automaticSku(group, row), size = code(row.size, 32), price = row.price.trim() || group.price.trim();
          if (!size) { setError(`Chọn hoặc nhập size cho màu ${productColorLabel(group.color)}.`); return; }
          if (!/^[A-Z0-9][A-Z0-9._-]{0,63}$/.test(sku)) { setError(`Mã SKU của màu ${productColorLabel(group.color)}, size ${size} chưa hợp lệ. Dùng chữ in hoa, số, dấu chấm, gạch ngang hoặc gạch dưới.`); return; }
          if (seenSkus.has(sku) || seenOptions.has(`${group.color}:${size}`)) { setError(`Trùng SKU hoặc size ${size} trong màu ${productColorLabel(group.color)}. Mỗi màu và size chỉ tạo một SKU.`); return; }
          seenSkus.add(sku); seenOptions.add(`${group.color}:${size}`);
          if (!/^\d+$/.test(price) || !Number.isSafeInteger(Number(price))) { setError(`Nhập giá bán hợp lệ cho ${productColorLabel(group.color)}, size ${size}.`); return; }
          if (!/^\d+$/.test(row.weight) || Number(row.weight) < 1 || Number(row.weight) > 100000000) { setError(`Nhập trọng lượng từ 1 đến 100.000.000 g cho ${productColorLabel(group.color)}, size ${size}.`); return; }
          if (row.barcode && !/^\d{8,14}$/.test(row.barcode)) { setError(`Barcode của ${sku} cần từ 8 đến 14 chữ số.`); return; }
          const length = row.length || form.length, width = row.width || form.width, height = row.height || form.height;
          if (![length, width, height].every(validMeasure)) { setError(`Kích thước đóng gói của ${sku} cần là số dương, tối đa 2 chữ số thập phân.`); return; }
          variants.push({ sku, color: group.color, color_description: productColorLabel(group.color), size, price_minor: Number(price), ...(row.barcode ? { barcode: row.barcode } : {}), package: { weight_kg: String(Number(row.weight) / 1000), ...(length ? { length_cm: length } : {}), ...(width ? { width_cm: width } : {}), ...(height ? { height_cm: height } : {}) }, ...((commonImages.length || group.images.length) ? { awaiting_image: true } : {}) });
        }
      }
      if (imagesRef.current.length > 100 || imagesRef.current.reduce((total, image) => total + image.file.size, 0) > 50 * 1024 * 1024) { setError('Mỗi sản phẩm chọn tối đa 100 ảnh, tổng dung lượng sau tối ưu tối đa 50 MB. Hãy bỏ bớt ảnh.'); return; }
      const input: CreateProductInput = { name: form.name.trim(), master_sku: masterSku.current, category: form.category.trim(), brand: form.brand.trim(), description: form.description.trim(), short_description: form.shortDescription.trim(), attributes, currency: 'VND', variants, ...(form.condition ? { condition: form.condition as CreateProductInput['condition'] } : {}) };
      const payload = JSON.stringify(input);
      if (!attempt.current || attempt.current.payload !== payload) attempt.current = { payload, key: newIdempotencyKey('product-create') };
    }
    setBusy(true);
    try {
      if (!productRef.current) {
        setProgress('Đang tạo sản phẩm và các SKU…');
        productRef.current = await createProduct(JSON.parse(attempt.current!.payload) as CreateProductInput, attempt.current!.key);
        setCreated(true);
      }
      const queue = [...commonImages.map((image) => ({ image, color: undefined as string | undefined })), ...groups.flatMap((group) => group.images.map((image) => ({ image, color: group.color })))];
      if (!queue.length) { finish(); return; }
      let media = await listProductMedia(productRef.current.id);
      for (const [index, item] of queue.entries()) {
        if (uploaded.current.has(item.image.id)) continue;
        setProgress(`Đang tải ảnh ${index + 1}/${queue.length}…`);
        const version = imageVersions.current.get(item.image.id) ?? media.product_version;
        imageVersions.current.set(item.image.id, version);
        try {
          media = await uploadProductMedia(productRef.current.id, item.image.file, version, item.image.id, undefined, item.color);
        } catch (cause) {
          if (cause instanceof ApiRequestError && cause.code === 'PRODUCT_REVISION_STALE') imageVersions.current.delete(item.image.id);
          throw cause;
        }
        uploaded.current.add(item.image.id);
      }
      finish();
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : 'Không lưu được sản phẩm. Hãy thử lại.';
      setError(productRef.current ? `Sản phẩm và SKU đã được tạo. Còn ảnh chưa tải xong; bấm “Tiếp tục tải ảnh” để thử lại. ${message}` : /PRODUCT_CONFLICT|already exists/i.test(message) ? 'Một mã SKU hoặc barcode đã tồn tại. Kiểm tra lại các mã trước khi tạo sản phẩm.' : message);
    } finally { setBusy(false); setProgress(''); }
  };

  return <section aria-label="Tạo sản phẩm" className="grid min-w-0 gap-6 rounded-card border border-outline-variant bg-white p-4 sm:p-6">
    <header className="flex items-start justify-between gap-3"><div><p className="text-caption font-semibold uppercase tracking-[0.12em] text-octo-ember">DANH MỤC SẢN PHẨM</p><h2 className="mt-1 font-display text-xl font-bold">Thêm sản phẩm</h2><p className="mt-1 text-body-sm text-graphite">Nhập thông tin chung, chọn màu và thêm các size. Mỗi màu + size là một SKU có tồn kho riêng.</p></div><Button variant="ghost" size="sm" disabled={busy || preparing.size > 0} onClick={onClose}>Đóng</Button></header>
    {!created ? <AiProductSuggestion category={form.category} masterSku={code(form.name, 24)} onApply={applySuggestion} /> : null}
    <div className="grid gap-4 sm:grid-cols-2">
      <Input label="Tên sản phẩm *" placeholder="VD: Áo thể thao nam" maxLength={200} {...field('name')} />
      <Input label="Danh mục *" placeholder="VD: Áo thun" maxLength={200} {...field('category')} />
      <Input label="Thương hiệu" maxLength={200} {...field('brand')} />
      <label className="grid gap-2 text-body-sm font-semibold">Tình trạng<select disabled={locked} value={form.condition} onChange={(event) => setForm((current) => ({ ...current, condition: event.target.value }))} className="min-h-11 rounded-control border border-outline-variant bg-white px-3 font-normal"><option value="">Chưa xác định</option><option value="new">Mới</option><option value="used">Đã qua sử dụng</option><option value="refurbished">Tân trang</option><option value="for_parts">Linh kiện</option></select></label>
      <Input label="Mô tả ngắn" maxLength={500} {...field('shortDescription')} />
      <div className="sm:col-span-2">{created ? <p className="whitespace-pre-wrap text-body-sm text-graphite">{form.description}</p> : <AiDescriptionField id="product-description" label="Mô tả sản phẩm" value={form.description} onChange={(description) => setForm((current) => ({ ...current, description }))} buildRequest={buildContentRequest} apply={applyContent} />}</div>
    </div>
    <section className="grid gap-3 border-t border-outline-variant/60 pt-5"><div><h3 className="font-display text-lg font-bold">Ảnh chung sản phẩm</h3><p className="mt-1 text-caption text-graphite">Dùng cho ảnh tổng quan, bảng size hoặc hướng dẫn. SKU chưa có ảnh màu sẽ dùng ảnh chung.</p></div><ProductImagePicker label="Bộ ảnh chung" images={commonImages} onChange={setCommonImages} disabled={locked} onPreparingChange={(value) => preparation('common', value)} /></section>
    <details className="rounded-control border border-outline-variant/60 p-4"><summary className="cursor-pointer font-body text-body-sm font-semibold">Thông tin nâng cao và kích thước đóng gói chung</summary><div className="mt-4 grid gap-3 sm:grid-cols-3"><Input label="Dài gói hàng mặc định (cm)" inputMode="decimal" {...field('length')} /><Input label="Rộng gói hàng mặc định (cm)" inputMode="decimal" {...field('width')} /><Input label="Cao gói hàng mặc định (cm)" inputMode="decimal" {...field('height')} /><label className="grid gap-2 text-body-sm sm:col-span-3">Thuộc tính bổ sung (JSON)<textarea disabled={locked} value={form.attributes} onChange={(event) => setForm((current) => ({ ...current, attributes: event.target.value }))} className="rounded-control border border-outline-variant p-3 font-mono text-caption" rows={3} /></label></div><p className="mt-2 text-caption text-graphite">Kích thước dùng cho các SKU chưa nhập kích thước riêng. Trọng lượng được khai báo theo từng size bên dưới.</p></details>
    <section className="grid min-w-0 gap-4 border-t border-outline-variant/60 pt-5" aria-label="Màu sắc và size">
      <header className="flex flex-wrap items-center justify-between gap-3"><div><h3 className="font-display text-lg font-bold">Màu sắc và size</h3><p className="mt-1 text-caption text-graphite">{groups.length} nhóm màu · {rowCount} SKU. Mỗi nhóm dùng chung bộ ảnh màu.</p></div><Button variant="secondary" disabled={locked} onClick={() => setGroups((current) => [...current, newGroup()])}>+ Thêm màu</Button></header>
      {groups.map((group, groupIndex) => <fieldset key={group.id} disabled={locked} className="grid min-w-0 gap-4 rounded-card border border-outline-variant bg-surface-container-low/40 p-3 sm:p-4">
        <legend className="px-2 text-body-sm font-bold">Màu {groupIndex + 1}{group.color ? ` · ${productColorLabel(group.color)}` : ''}</legend>
        <div className="grid items-end gap-3 sm:grid-cols-[1fr_1fr_auto]"><ProductColorSelect label={`Màu sắc ${groupIndex + 1} *`} value={group.color} disabled={locked || group.images.length > 0} onChange={(event) => updateGroup(group.id, (current) => ({ ...current, color: event.target.value }))} hint={group.images.length ? 'Bỏ ảnh đã chọn trước khi đổi màu.' : undefined} /><Input label={`Giá chung màu ${groupIndex + 1} (VND)`} inputMode="numeric" placeholder="Áp dụng cho size chưa có giá riêng" value={group.price} onChange={(event) => updateGroup(group.id, (current) => ({ ...current, price: event.target.value }))} />{groups.length > 1 ? <Button variant="ghost" className="text-error" onClick={() => { group.images.forEach((image) => URL.revokeObjectURL(image.url)); setGroups((current) => current.filter((entry) => entry.id !== group.id)); }}>Bỏ màu này</Button> : null}</div>
        <div className="flex flex-wrap items-center gap-2"><span className="text-caption font-semibold text-graphite">Thêm size nhanh:</span>{presets.map((size) => { const selected = group.rows.some((row) => row.size === size); return <button key={size} type="button" aria-pressed={selected} className={`min-h-9 min-w-10 rounded-control border px-3 text-caption font-semibold ${selected ? 'border-carbon bg-carbon text-white' : 'border-outline-variant bg-white text-on-surface'}`} onClick={() => updateGroup(group.id, (current) => { const rows = selected ? current.rows.filter((row) => row.size !== size) : [...current.rows.filter((row) => row.size || row.weight || row.sku || row.price || row.barcode), newRow(size)]; return { ...current, rows: rows.length ? rows : [newRow()] }; })}>{size}</button>; })}<Button size="sm" variant="ghost" onClick={() => updateGroup(group.id, (current) => ({ ...current, rows: [...current.rows, newRow()] }))}>+ Size khác</Button></div>
        <div className="grid gap-3">{group.rows.map((row, rowIndex) => <div key={row.id} className="grid min-w-0 gap-3 rounded-control border border-outline-variant/60 bg-white p-3">
          <div className="grid items-start gap-3 sm:grid-cols-2 xl:grid-cols-[80px_1fr_140px_150px_auto]"><Input label={`Size ${groupIndex + 1}.${rowIndex + 1} *`} value={row.size} maxLength={32} placeholder="VD: M hoặc 42" onChange={(event) => updateRow(group.id, row.id, 'size', event.target.value.toUpperCase())} /><Input label="Mã SKU" value={row.sku} maxLength={64} placeholder={automaticSku(group, row)} hint="Để trống để tự sinh theo tên, màu và size." onChange={(event) => updateRow(group.id, row.id, 'sku', event.target.value.toUpperCase())} /><Input label="Trọng lượng (g) *" inputMode="numeric" value={row.weight} placeholder="VD: 150" onChange={(event) => updateRow(group.id, row.id, 'weight', event.target.value)} /><Input label="Giá riêng (VND)" inputMode="numeric" value={row.price} placeholder={group.price || 'Nhập giá bán'} onChange={(event) => updateRow(group.id, row.id, 'price', event.target.value)} /><Button size="sm" variant="ghost" className="mt-6 text-error" disabled={group.rows.length === 1} aria-label={`Bỏ size ${row.size || rowIndex + 1} màu ${groupIndex + 1}`} onClick={() => updateGroup(group.id, (current) => ({ ...current, rows: current.rows.filter((entry) => entry.id !== row.id) }))}>Bỏ size</Button></div>
          <details><summary className="cursor-pointer text-caption font-semibold text-graphite">Barcode và kích thước riêng của size này</summary><div className="mt-3 grid gap-3 sm:grid-cols-4"><Input label="Barcode" inputMode="numeric" value={row.barcode} maxLength={14} onChange={(event) => updateRow(group.id, row.id, 'barcode', event.target.value)} /><Input label="Dài (cm)" inputMode="decimal" value={row.length} placeholder={form.length} onChange={(event) => updateRow(group.id, row.id, 'length', event.target.value)} /><Input label="Rộng (cm)" inputMode="decimal" value={row.width} placeholder={form.width} onChange={(event) => updateRow(group.id, row.id, 'width', event.target.value)} /><Input label="Cao (cm)" inputMode="decimal" value={row.height} placeholder={form.height} onChange={(event) => updateRow(group.id, row.id, 'height', event.target.value)} /></div></details>
        </div>)}</div>
        <ProductImagePicker label={`Ảnh màu ${group.color ? productColorLabel(group.color) : groupIndex + 1}`} images={group.images} disabled={locked || !group.color} onChange={(images) => updateGroup(group.id, (current) => ({ ...current, images }))} onPreparingChange={(value) => preparation(group.id, value)} />
        <p className="text-caption text-graphite">Bộ ảnh này dùng chung cho tất cả size của màu {group.color ? productColorLabel(group.color) : 'đã chọn'}.</p>
      </fieldset>)}
    </section>
    {error ? <p role="alert" className="rounded-control border border-error/20 bg-error-container/30 p-3 text-body-sm text-error">{error}</p> : null}
    {progress ? <p role="status" className="text-body-sm text-graphite">{progress}</p> : null}
    <footer className="flex flex-wrap items-center justify-between gap-3 border-t border-outline-variant/60 pt-4"><p className="text-caption text-graphite">Sản phẩm tạo ở trạng thái Nháp, tồn kho ban đầu bằng 0.</p><div className="flex flex-wrap gap-2">{created && !busy ? <Button variant="secondary" onClick={finish}>Hoàn tất, thêm ảnh sau</Button> : null}<Button disabled={busy || preparing.size > 0} loading={busy} loadingLabel={progress || 'Đang lưu…'} onClick={() => void submit()}>{created ? 'Tiếp tục tải ảnh' : `Tạo sản phẩm · ${rowCount} SKU`}</Button></div></footer>
  </section>;
}
