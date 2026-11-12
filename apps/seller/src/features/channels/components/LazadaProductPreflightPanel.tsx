import { useEffect, useId, useMemo, useState } from 'react';
import { getLazadaBrands, getLazadaSpecification, preflightLazadaProduct, saveLazadaSpecification, type LazadaBrand, type LazadaCategoryAttribute, type LazadaProductPreflight, type LazadaProductSpec } from '../../../api/lazada';
import type { ProductApiDetail, ProductApiVariant } from '../../products/product.detail.api';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { LazadaCategoryPanel } from './LazadaCategoryPanel';

const required = (value: LazadaCategoryAttribute['is_mandatory'] | undefined) => value === 1 || value === '1' || value === true;
const derived = new Set(['name', 'description', 'short_description', 'brand', 'brand_id', 'price', 'SellerSku', 'seller_sku', 'quantity', 'package_length', 'package_width', 'package_height', 'package_weight', 'package_content']);
const issueText: Record<string, string> = {
  CORE_PRODUCT_NOT_READY: 'Sản phẩm Core phải đang bán, có tên và dùng VND.', CORE_VARIANT_NOT_READY: 'SKU Core cần mã và giá bán hợp lệ.',
  CATEGORY_REQUIRED: 'Chọn ngành hàng Lazada.', CATEGORY_NOT_LEAF: 'Chỉ được chọn ngành hàng cuối cùng.', BRAND_REQUIRED: 'Cần chọn thương hiệu Lazada hoặc xác minh quyền bán hàng không thương hiệu.',
  LAZADA_IMAGE_REQUIRED: 'Cần ảnh đã tải lên Lazada.', SKU_SPEC_REQUIRED: 'Thiếu thông tin SKU.', SKU_SET_MISMATCH: 'Danh sách SKU đã thay đổi.',
  SALE_PROP_UNAVAILABLE: 'Ngành hàng chưa có thuộc tính biến thể phù hợp.', SALE_PROP_REQUIRED: 'SKU thiếu thuộc tính phân biệt.', SALE_PROP_DUPLICATE: 'Hai SKU có cùng tổ hợp biến thể.',
  PACKAGE_MEASURE_REQUIRED: 'Cần số đo kiện hàng dương, đúng độ chính xác Lazada.', CATEGORY_ATTRIBUTE_REQUIRED: 'Thiếu thuộc tính sản phẩm.', CATEGORY_ATTRIBUTE_INVALID: 'Thuộc tính sản phẩm không hợp lệ.',
  SKU_ATTRIBUTE_REQUIRED: 'Thiếu thuộc tính SKU.', SKU_ATTRIBUTE_INVALID: 'Thuộc tính SKU không hợp lệ.', CATEGORY_ATTRIBUTE_UNKNOWN: 'Thuộc tính không còn thuộc ngành hàng này.', SKU_ATTRIBUTE_UNKNOWN: 'Thuộc tính SKU không còn thuộc ngành hàng này.', CORE_SPEC_STALE: 'Core đã thay đổi; cần xem lại cấu hình.',
};
function emptySpec(product: ProductApiDetail): LazadaProductSpec {
  return { category_id: '', brand_id: '', attributes: {}, images: [], expected_core_version: product.productVersion, metadata_version: 0,
    skus: product.variants.map((variant) => ({ variant_id: variant.id, attributes: {}, package_length: '', package_width: '', package_height: '', package_weight: '', package_content: '' })) };
}
function decimal(value: number | null, divisor: number, places: number): string {
  if (value === null || !Number.isSafeInteger(value) || value <= 0) return '';
  const whole = Math.floor(value / divisor);
  const part = String(value % divisor).padStart(places, '0').replace(/0+$/, '');
  return part ? `${whole}.${part}` : String(whole);
}
function optionValue(attribute: LazadaCategoryAttribute, candidate: string): string {
  if (!candidate) return '';
  const kind = attribute.input_type.toLowerCase();
  if (!['singleselect', 'multiselect', 'enuminput', 'multienuminput'].includes(kind)) return candidate;
  const match = attribute.options?.find((option) => option.en_name?.toLocaleLowerCase('vi') === candidate.toLocaleLowerCase('vi') || option.name?.toLocaleLowerCase('vi') === candidate.toLocaleLowerCase('vi'));
  return match?.en_name ?? (kind.includes('enuminput') ? candidate : '');
}
function inherited(attribute: LazadaCategoryAttribute, product: ProductApiDetail, variant?: ProductApiVariant): string {
  const key = attribute.name.toLocaleLowerCase('en');
  let value = Object.entries(product.attributes).find(([name]) => name.toLocaleLowerCase('en') === key)?.[1] ?? '';
  if (key === 'name') value = product.name;
  if (key === 'description') value = product.description;
  if (key === 'short_description') value = product.shortDescription;
  if (variant && /color|colour/i.test(key)) value = variant.color || value;
  if (variant && /size/i.test(key)) value = variant.size || value;
  return optionValue(attribute, value);
}
function brandRows(data: LazadaBrand[] | { brands?: LazadaBrand[]; brand_list?: LazadaBrand[] }): LazadaBrand[] {
  const rows = Array.isArray(data) ? data : data?.brands ?? data?.brand_list ?? [];
  return rows.filter((brand) => brand && typeof brand.name === 'string' && brand.name.trim() && (typeof brand.brand_id === 'string' || typeof brand.brand_id === 'number'));
}
function brandPageLength(data: LazadaBrand[] | { brands?: LazadaBrand[]; brand_list?: LazadaBrand[] }): number {
  return (Array.isArray(data) ? data : data?.brands ?? data?.brand_list ?? []).length;
}

export function LazadaProductPreflightPanel({ channelId, product, canWrite = false }: { channelId: string; product: ProductApiDetail; canWrite?: boolean }) {
  const [spec, setSpec] = useState<LazadaProductSpec>(() => emptySpec(product));
  const [attributes, setAttributes] = useState<LazadaCategoryAttribute[]>([]);
  const [brands, setBrands] = useState<LazadaBrand[]>([]);
  const [brandQuery, setBrandQuery] = useState(product.brand);
  const [brandHasMore, setBrandHasMore] = useState(false);
  const [nextBrandOffset, setNextBrandOffset] = useState(0);
  const [brandError, setBrandError] = useState('');
  const [stale, setStale] = useState(false);
  const [changedFields, setChangedFields] = useState<string[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [result, setResult] = useState<LazadaProductPreflight | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    let active = true;
    setLoaded(false);
    void getLazadaSpecification(channelId, product.id).then((state) => {
      if (!active) return;
      const byId = new Map(state.spec.skus.map((sku) => [sku.variant_id, sku]));
      setSpec({ ...state.spec, skus: product.variants.map((variant) => byId.get(variant.id) ?? emptySpec(product).skus.find((sku) => sku.variant_id === variant.id)!) });
      setStale(state.stale); setChangedFields(state.changed_fields ?? []); setLoaded(true);
    }).catch(() => { if (active) { setError('Không tải được cấu hình Lazada đã lưu.'); setLoaded(true); } });
    return () => { active = false; };
  }, [channelId, product.id]);
  const loadBrands = async (offset: number) => {
    try {
      const page = (await getLazadaBrands(channelId, offset)).data;
      const rows = brandRows(page);
      setBrands((current) => offset ? [...current, ...rows] : rows);
      setNextBrandOffset(offset + brandPageLength(page));
      setBrandHasMore(brandPageLength(page) === 100); setBrandError(rows.length || offset ? '' : 'Lazada chưa trả về thương hiệu có Brand ID dùng được cho gian hàng này.');
    } catch { setBrandError('Chưa đọc được danh sách thương hiệu Lazada. Kiểm tra quyền Product API trong App Console.'); }
  };
  useEffect(() => { void loadBrands(0); }, [channelId]);
  useEffect(() => { if (loaded && spec.expected_core_version !== product.productVersion) setStale(true); }, [loaded, spec.expected_core_version, product.productVersion]);
  useEffect(() => {
    if (!loaded || !product.brand.trim() || spec.brand_id || brandHasMore || nextBrandOffset > 100) return;
    const exact = brands.filter((brand) => brand.name.trim().toLocaleLowerCase('vi') === product.brand.trim().toLocaleLowerCase('vi'));
    const brand = exact[0];
    if (exact.length === 1 && brand) setSpec((current) => ({ ...current, brand_id: String(brand.brand_id), brand_name: brand.name }));
  }, [loaded, brands, brandHasMore, nextBrandOffset, product.brand, spec.brand_id]);

  const update = (next: LazadaProductSpec) => { setSpec(next); setResult(null); setError(''); setSaved(false); };
  const updateSKU = (variantId: string, changes: Partial<LazadaProductSpec['skus'][number]>) => update({ ...spec, skus: spec.skus.map((sku) => sku.variant_id === variantId ? { ...sku, ...changes } : sku) });
  const normalFields = attributes.filter((attribute) => attribute.attribute_type === 'normal' && !derived.has(attribute.name) && (required(attribute.is_mandatory) || Boolean(inherited(attribute, product)) || spec.attributes[attribute.name] !== undefined));
  const skuFields = attributes.filter((attribute) => attribute.attribute_type === 'sku' && !derived.has(attribute.name) && (required(attribute.is_mandatory) || product.variants.length > 1 && required(attribute.is_sale_prop) || spec.skus.some((sku) => sku.attributes[attribute.name] !== undefined)));
  const effective = useMemo<LazadaProductSpec>(() => ({ ...spec,
    attributes: { name: product.name, description: product.description, short_description: product.shortDescription,
      ...Object.fromEntries(normalFields.map((attribute) => [attribute.name, inherited(attribute, product)])), ...spec.attributes },
    skus: spec.skus.map((sku) => ({ ...sku, attributes: { ...Object.fromEntries(skuFields.map((attribute) => [attribute.name, inherited(attribute, product, product.variants.find((variant) => variant.id === sku.variant_id))])), ...sku.attributes } })),
  }), [spec, attributes, product]);
  const filteredBrands = brands.filter((brand) => brand.name.toLocaleLowerCase('vi').includes(brandQuery.trim().toLocaleLowerCase('vi'))).slice(0, 30);
  const save = async () => {
    setBusy(true); setError(''); setSaved(false);
    try { const state = await saveLazadaSpecification(channelId, product.id, spec); setSpec(state.spec); setStale(false); setSaved(true); }
    catch { setError('Không lưu được cấu hình. Nếu Core đã thay đổi, tải lại sản phẩm và kiểm tra từng trường.'); }
    finally { setBusy(false); }
  };
  const check = async () => {
    setBusy(true); setError(''); setResult(null);
    try { setResult(await preflightLazadaProduct(channelId, product.id, effective)); }
    catch { setError('Không kiểm tra được sản phẩm. Kiểm tra kết nối và quyền Product API.'); }
    finally { setBusy(false); }
  };

  return <div className="grid gap-4">
    {stale ? <p role="alert" className="rounded-control border border-outline-variant bg-badge-blocked-bg p-3 text-sm text-badge-blocked-text">Core đã thay đổi từ phiên bản {spec.expected_core_version} sang {product.productVersion}. {changedFields.length ? `Trường thay đổi: ${changedFields.join(', ')}. ` : ''}Kiểm tra lại các trường này và từng SKU trước khi lưu. <Button size="sm" variant="secondary" onClick={() => { const byId = new Map(spec.skus.map((sku) => [sku.variant_id, sku])); update({ ...spec, expected_core_version: product.productVersion, skus: product.variants.map((variant) => byId.get(variant.id) ?? emptySpec(product).skus.find((sku) => sku.variant_id === variant.id)!) }); setStale(false); }}>Đã kiểm tra với Core mới</Button></p> : null}
    <LazadaCategoryPanel channelId={channelId} productId={product.id} productName={product.name} coreCategory={product.category} selectedCategoryId={spec.category_id} onAttributes={setAttributes} onSelect={(id, path, values) => {
      setAttributes(values);
      update(id === spec.category_id ? { ...spec, category_path: path } : { ...spec, category_id: id, category_path: path, brand_id: '', brand_name: '', attributes: {}, skus: spec.skus.map((sku) => ({ ...sku, attributes: {} })) });
    }} />
    <div className="grid gap-3 rounded-lg border border-outline-variant bg-pure-white p-4">
      <p className="text-sm font-semibold text-on-surface">Thông tin riêng cho Lazada · ngành hàng {spec.category_path || 'chưa chọn'}</p>
      <p className="text-xs text-graphite">Tên, mô tả và thuộc tính phù hợp được gợi ý từ Core. Chỉ giá trị bạn sửa mới được lưu làm override Lazada.</p>
      <Input label="Tìm thương hiệu Lazada" value={brandQuery} onChange={(event) => setBrandQuery(event.target.value)} placeholder={product.brand || 'Tên thương hiệu'} />
      {spec.brand_id ? <p className="text-sm text-on-surface">Đã chọn: <strong>{spec.brand_name || spec.brand_id}</strong> · ID {spec.brand_id} <Button size="sm" variant="ghost" disabled={!canWrite} onClick={() => update({ ...spec, brand_id: '', brand_name: '' })}>Đổi</Button></p> : null}
      {brandError ? <p role="status" className="text-xs text-graphite">{brandError}</p> : null}
      <div className="max-h-36 overflow-y-auto rounded-control border border-outline-variant/60">{filteredBrands.map((brand) => <button key={String(brand.brand_id)} type="button" disabled={!canWrite} className="block w-full border-b border-outline-variant/40 px-3 py-2 text-left text-sm hover:bg-surface-container-low" onClick={() => update({ ...spec, brand_id: String(brand.brand_id), brand_name: brand.name })}>{brand.name} · {brand.brand_id}</button>)}</div>
      {brandHasMore ? <Button size="sm" variant="secondary" onClick={() => void loadBrands(nextBrandOffset)}>Tải thêm thương hiệu</Button> : null}
      <label className="grid gap-1 text-sm text-on-surface">Ảnh đã tải lên Lazada (mỗi URL một dòng)<textarea className="min-h-20 rounded-control border border-outline-variant bg-pure-white p-2 text-sm" value={spec.images.join('\n')} disabled={!canWrite} onChange={(event) => update({ ...spec, images: event.target.value.split('\n').map((value) => value.trim()).filter(Boolean) })} placeholder="https://...slatic.net/..." /></label>
      {normalFields.map((attribute) => <AttributeField key={attribute.name} attribute={attribute} value={effective.attributes[attribute.name] ?? ''} source={spec.attributes[attribute.name] === undefined ? 'Core' : 'Lazada'} disabled={!canWrite} onChange={(value) => update({ ...spec, attributes: { ...spec.attributes, [attribute.name]: value } })} />)}
    </div>
    {product.variants.map((variant) => {
      const sku = spec.skus.find((item) => item.variant_id === variant.id);
      const effectiveSKU = effective.skus.find((item) => item.variant_id === variant.id);
      if (!sku || !effectiveSKU) return null;
      const suggestions = { package_length: decimal(product.lengthMM, 10, 1), package_width: decimal(product.widthMM, 10, 1), package_height: decimal(product.heightMM, 10, 1), package_weight: decimal(product.weightGrams, 1000, 3), package_content: [product.name, variant.color, variant.size].filter(Boolean).join(' · ') };
      const weightNeedsThreeDecimals = /\.\d{3}$/.test(suggestions.package_weight);
      return <div key={variant.id} className="grid gap-3 rounded-lg border border-outline-variant bg-pure-white p-4">
        <div><strong className="font-mono text-sm text-on-surface">{variant.sku}</strong><p className="text-xs text-graphite">Biến thể Core: {[variant.color, variant.size].filter(Boolean).join(' · ') || 'không có màu/cỡ'}</p></div>
        <p className="text-xs text-graphite">Core lưu số đo sản phẩm, chưa xác nhận là số đo kiện. Gợi ý: {suggestions.package_length || '—'} × {suggestions.package_width || '—'} × {suggestions.package_height || '—'} cm · {suggestions.package_weight || '—'} kg. Xác nhận sau đóng gói hoặc nhập số đo riêng.</p>
        {weightNeedsThreeDecimals ? <p className="text-xs text-error">Gợi ý trọng lượng cần 3 chữ số thập phân; giới hạn thận trọng hiện tại là 2. Nhập số đo kiện được Lazada chấp nhận, không làm tròn số đo Core tự động.</p> : null}
        <Button size="sm" variant="secondary" disabled={!canWrite || weightNeedsThreeDecimals || !suggestions.package_length || !suggestions.package_width || !suggestions.package_height || !suggestions.package_weight} onClick={() => updateSKU(variant.id, { ...suggestions, package_source: 'core_confirmed' })}>Xác nhận số đo Core là số đo kiện</Button>
        <div className="grid gap-3 sm:grid-cols-2">{(['package_length', 'package_width', 'package_height', 'package_weight', 'package_content'] as const).map((field) => <Input key={field} label={`${field.replaceAll('_', ' ')}${field === 'package_weight' ? ' (kg)' : field === 'package_content' ? '' : ' (cm)'}`} value={sku[field]} disabled={!canWrite} onChange={(event) => updateSKU(variant.id, { [field]: event.target.value, package_source: 'manual' })} />)}
          {skuFields.map((attribute) => <AttributeField key={attribute.name} attribute={attribute} value={effectiveSKU.attributes[attribute.name] ?? ''} source={sku.attributes[attribute.name] === undefined ? 'Core' : 'Lazada'} disabled={!canWrite} onChange={(value) => updateSKU(variant.id, { attributes: { ...sku.attributes, [attribute.name]: value } })} />)}</div>
        {sku.package_source ? <p className="text-xs text-graphite">Nguồn số đo kiện: {sku.package_source === 'core_confirmed' ? 'Core, đã xác nhận' : 'Nhập riêng cho Lazada'}</p> : null}
      </div>;
    })}
    <div className="flex flex-wrap items-center gap-3"><Button size="sm" disabled={!canWrite || !loaded || stale || busy} loading={busy} onClick={() => void save()}>Lưu cấu hình Lazada</Button><Button variant="secondary" loading={busy} disabled={!loaded || busy} onClick={() => void check()}>Kiểm tra điều kiện đăng</Button><p className="text-xs text-graphite">Không tạo sản phẩm hoặc gửi tồn lên Lazada.</p></div>
    {saved ? <p role="status" className="text-sm text-badge-progress-text">Đã lưu cấu hình Lazada trong OctoFlow.</p> : null}
    {error ? <p role="alert" className="text-sm text-error">{error}</p> : null}
    {result ? <div role="status" className="rounded-lg border border-outline-variant bg-warm-alabaster p-4 text-sm"><strong>{result.data_ready ? 'Đã điền các trường kiểm tra được' : `${result.issues.length} điều kiện cần xử lý`}</strong><p className="mt-1 text-graphite">Core phiên bản {result.product_version}. Quyền tạo sản phẩm và dữ liệu remote vẫn cần xác minh.</p>{result.issues.length ? <ul className="mt-3 list-inside list-disc space-y-1">{result.issues.map((issue, index) => <li key={`${issue.code}:${issue.field}:${issue.variant_id ?? ''}:${index}`}>{issueText[issue.code] ?? issue.code} <span className="font-mono text-xs">{issue.field}{issue.variant_id ? ` · ${product.variants.find((variant) => variant.id === issue.variant_id)?.sku ?? issue.variant_id}` : ''}</span></li>)}</ul> : null}</div> : null}
  </div>;
}

function AttributeField({ attribute, value, source, disabled, onChange }: { attribute: LazadaCategoryAttribute; value: string; source: string; disabled: boolean; onChange: (value: string) => void }) {
  const optionsId = useId();
  const label = `${attribute.label || attribute.name} (${attribute.name}) · ${source}`;
  const kind = attribute.input_type.toLowerCase();
  const options = attribute.options?.filter((option) => option.en_name) ?? [];
  if (kind === 'singleselect' && options.length) return <label className="grid gap-1 text-sm text-on-surface">{label}<select className="min-h-11 rounded-control border border-outline-variant bg-pure-white px-3 text-sm" value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)}><option value="">Chọn giá trị Lazada</option>{options.map((option) => <option key={option.en_name} value={option.en_name}>{option.name || option.en_name}</option>)}</select></label>;
  if (kind === 'multiselect' && options.length) return <fieldset className="grid gap-1 text-sm text-on-surface"><legend>{label}</legend><div className="max-h-36 overflow-y-auto rounded-control border border-outline-variant p-2">{options.map((option) => <label key={option.en_name} className="flex items-center gap-2 py-1"><input type="checkbox" disabled={disabled} checked={value.split(',').map((part) => part.trim()).includes(option.en_name!)} onChange={(event) => { const parts = value.split(',').map((part) => part.trim()).filter(Boolean); onChange(event.target.checked ? [...parts, option.en_name!].join(',') : parts.filter((part) => part !== option.en_name).join(',')); }} />{option.name || option.en_name}</label>)}</div></fieldset>;
  if (kind === 'enuminput' && options.length) return <div><Input label={label} list={optionsId} value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)} placeholder="Chọn hoặc nhập giá trị riêng" /><datalist id={optionsId}>{options.map((option) => <option key={option.en_name} value={option.en_name}>{option.name}</option>)}</datalist></div>;
  if (kind === 'multienuminput' && options.length) return <div className="grid gap-2"><Input label={label} value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)} placeholder="Các giá trị cách nhau bằng dấu phẩy" /><div className="flex flex-wrap gap-1">{options.slice(0, 20).map((option) => <button key={option.en_name} type="button" disabled={disabled} className="rounded-control border border-outline-variant px-2 py-1 text-xs hover:bg-surface-container-low" onClick={() => { const parts = value.split(',').map((part) => part.trim()).filter(Boolean); if (!parts.includes(option.en_name!)) onChange([...parts, option.en_name!].join(',')); }}>{option.name || option.en_name}</button>)}</div></div>;
  return <Input label={label} type={kind === 'date' ? 'date' : 'text'} inputMode={kind === 'numeric' ? 'decimal' : undefined} value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)} />;
}
