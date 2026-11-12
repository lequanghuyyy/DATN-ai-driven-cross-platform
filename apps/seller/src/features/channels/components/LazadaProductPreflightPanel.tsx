import { useState } from 'react';
import { preflightLazadaProduct, type LazadaCategoryAttribute, type LazadaProductPreflight, type LazadaProductSpec } from '../../../api/lazada';
import type { ProductApiDetail } from '../../products/product.detail.api';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { LazadaCategoryPanel } from './LazadaCategoryPanel';

const required = (value: LazadaCategoryAttribute['is_mandatory'] | undefined) => value === 1 || value === '1' || value === true;
const derived = new Set(['name', 'brand', 'brand_id', 'price', 'SellerSku', 'seller_sku', 'quantity', 'package_length', 'package_width', 'package_height', 'package_weight', 'package_content']);
const issueText: Record<string, string> = {
  CORE_PRODUCT_NOT_READY: 'Sản phẩm Core phải đang bán, có tên và dùng VND.',
  CORE_VARIANT_NOT_READY: 'SKU Core phải đang hoạt động, có mã và giá bán.',
  CORE_VARIANTS_REQUIRED: 'Sản phẩm Core cần ít nhất một SKU.',
  CATEGORY_REQUIRED: 'Chọn ngành hàng Lazada.',
  CATEGORY_NOT_LEAF: 'Ngành hàng chưa phải cấp cuối hoặc không còn tồn tại.',
  BRAND_REQUIRED: 'Cần mã thương hiệu Lazada hợp lệ.',
  LAZADA_IMAGE_REQUIRED: 'Cần ảnh đã được Lazada chấp nhận.',
  LAZADA_IMAGE_INVALID: 'URL ảnh phải là HTTPS trên miền ảnh Lazada.',
  SKU_SPEC_REQUIRED: 'Cần thông tin bán hàng cho SKU này.',
  SKU_SPEC_DUPLICATE_OR_INVALID: 'SKU bị lặp hoặc không hợp lệ.',
  SKU_SET_MISMATCH: 'Phải kiểm tra đủ và đúng mọi SKU của sản phẩm Core.',
  SALE_PROP_UNAVAILABLE: 'Ngành hàng này chưa có thuộc tính để phân biệt nhiều SKU.',
  SALE_PROP_REQUIRED: 'Mỗi SKU cần ít nhất một thuộc tính biến thể của Lazada.',
  SALE_PROP_DUPLICATE: 'Hai SKU có cùng bộ thuộc tính biến thể Lazada.',
  PACKAGE_MEASURE_REQUIRED: 'Cần số dương hợp lệ cho kích thước hoặc trọng lượng.',
  CATEGORY_ATTRIBUTE_REQUIRED: 'Thiếu thuộc tính bắt buộc ở cấp sản phẩm.',
  CATEGORY_ATTRIBUTE_INVALID: 'Giá trị thuộc tính sản phẩm không hợp lệ theo ngành hàng.',
  SKU_ATTRIBUTE_REQUIRED: 'Thiếu thuộc tính bắt buộc ở cấp SKU.',
  SKU_ATTRIBUTE_INVALID: 'Giá trị thuộc tính SKU không hợp lệ theo ngành hàng.',
};

export function LazadaProductPreflightPanel({ channelId, product }: { channelId: string; product: ProductApiDetail }) {
  const [spec, setSpec] = useState<LazadaProductSpec>(() => ({
    category_id: '', brand_id: '', attributes: {}, images: [],
    skus: product.variants.map((variant) => ({ variant_id: variant.id, attributes: {}, package_length: '', package_width: '', package_height: '', package_weight: '', package_content: '' })),
  }));
  const [attributes, setAttributes] = useState<LazadaCategoryAttribute[]>([]);
  const [result, setResult] = useState<LazadaProductPreflight | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const update = (next: LazadaProductSpec) => { setSpec(next); setResult(null); setError(''); };
  const updateSKU = (variantId: string, changes: Partial<LazadaProductSpec['skus'][number]>) => update({ ...spec, skus: spec.skus.map((sku) => sku.variant_id === variantId ? { ...sku, ...changes } : sku) });
  const normalFields = attributes.filter((attribute) => required(attribute.is_mandatory) && attribute.attribute_type === 'normal' && !derived.has(attribute.name));
  const skuFields = attributes.filter((attribute) => attribute.attribute_type === 'sku' && !derived.has(attribute.name) && (required(attribute.is_mandatory) || product.variants.length > 1 && required(attribute.is_sale_prop)));

  const check = async () => {
    setBusy(true); setError(''); setResult(null);
    try { setResult(await preflightLazadaProduct(channelId, product.id, spec)); }
    catch { setError('Không kiểm tra được sản phẩm. Kiểm tra kết nối Lazada, quyền Product API và thử lại.'); }
    finally { setBusy(false); }
  };

  return <div className="grid gap-4">
    <LazadaCategoryPanel channelId={channelId} onSelect={(categoryId, values) => { setAttributes(values); update({ ...spec, category_id: categoryId, attributes: {}, skus: spec.skus.map((sku) => ({ ...sku, attributes: {} })) }); }} />
    <div className="grid gap-3 rounded-lg border border-outline-variant bg-pure-white p-4">
      <p className="text-sm font-semibold text-on-surface">Thông tin riêng cho Lazada · ngành hàng {spec.category_id || 'chưa chọn'}</p>
      <Input label="Brand ID Lazada" value={spec.brand_id} onChange={(event) => update({ ...spec, brand_id: event.target.value })} placeholder="Mã thương hiệu do Lazada cấp" />
      <label className="grid gap-1 text-sm text-on-surface">Ảnh đã tải lên Lazada (mỗi URL một dòng)
        <textarea className="min-h-20 rounded-control border border-outline-variant bg-pure-white p-2 text-sm" value={spec.images.join('\n')} onChange={(event) => update({ ...spec, images: event.target.value.split('\n').map((value) => value.trim()).filter(Boolean) })} placeholder="https://...slatic.net/..." />
      </label>
      {normalFields.map((attribute) => <AttributeField key={attribute.name} attribute={attribute} value={spec.attributes[attribute.name] ?? ''} onChange={(value) => update({ ...spec, attributes: { ...spec.attributes, [attribute.name]: value } })} />)}
    </div>
    {product.variants.map((variant) => {
      const sku = spec.skus.find((item) => item.variant_id === variant.id);
      if (!sku) return null;
      return <div key={variant.id} className="grid gap-3 rounded-lg border border-outline-variant bg-pure-white p-4">
        <div><strong className="font-mono text-sm text-on-surface">{variant.sku}</strong><p className="text-xs text-graphite">Core variant {variant.id}</p></div>
        <div className="grid gap-3 sm:grid-cols-2">
          {(['package_length', 'package_width', 'package_height', 'package_weight', 'package_content'] as const).map((field) => <Input key={field} label={field.replaceAll('_', ' ')} value={sku[field]} onChange={(event) => updateSKU(variant.id, { [field]: event.target.value })} />)}
          {skuFields.map((attribute) => <AttributeField key={attribute.name} attribute={attribute} value={sku.attributes[attribute.name] ?? ''} onChange={(value) => updateSKU(variant.id, { attributes: { ...sku.attributes, [attribute.name]: value } })} />)}
        </div>
      </div>;
    })}
    <div className="flex flex-wrap items-center gap-3"><Button variant="secondary" loading={busy} onClick={() => void check()}>Kiểm tra điều kiện đăng</Button><p className="text-xs text-graphite">Chỉ đọc Lazada và Core. Không lưu cấu hình, tạo sản phẩm hay gửi tồn.</p></div>
    {error ? <p role="alert" className="text-sm text-error">{error}</p> : null}
    {result ? <div role="status" className="rounded-lg border border-outline-variant bg-warm-alabaster p-4 text-sm">
      <strong>{result.data_ready ? 'Đã điền các trường kiểm tra được' : `${result.issues.length} điều kiện cần xử lý`}</strong>
      <p className="mt-1 text-graphite">Phiên bản sản phẩm Core {result.product_version}. Tạo sản phẩm Lazada vẫn chưa được kích hoạt; kết quả này chưa xác nhận brand, ảnh hoặc quyền ghi từ Lazada.</p>
      {result.issues.length ? <ul className="mt-3 list-inside list-disc space-y-1">{result.issues.map((issue, index) => <li key={`${issue.code}:${issue.field}:${issue.variant_id ?? ''}:${index}`}>{issueText[issue.code] ?? issue.code} <span className="font-mono text-xs">{issue.field}{issue.variant_id ? ` · ${product.variants.find((variant) => variant.id === issue.variant_id)?.sku ?? issue.variant_id}` : ''}</span></li>)}</ul> : null}
    </div> : null}
  </div>;
}

function AttributeField({ attribute, value, onChange }: { attribute: LazadaCategoryAttribute; value: string; onChange: (value: string) => void }) {
  const label = `${attribute.label || attribute.name} (${attribute.name})`;
  if (attribute.input_type === 'singleselect' && attribute.options?.some((option) => option.en_name)) return <label className="grid gap-1 text-sm text-on-surface">{label}
    <select className="min-h-11 rounded-control border border-outline-variant bg-pure-white px-3 text-sm" value={value} onChange={(event) => onChange(event.target.value)}>
      <option value="">Chọn giá trị Lazada</option>{attribute.options?.filter((option) => option.en_name).map((option) => <option key={option.en_name} value={option.en_name}>{option.name || option.en_name}</option>)}
    </select>
  </label>;
  return <Input label={label} value={value} onChange={(event) => onChange(event.target.value)} />;
}
