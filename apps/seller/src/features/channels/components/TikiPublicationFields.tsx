import { useEffect, useId, useRef, useState } from 'react';
import { getProduct, type ProductDetail } from '../../../api/products';
import { getTikiPublicationOptions, type TikiPublicationAttribute, type TikiPublicationChoice, type TikiPublicationOptions, type TikiPublicationSpec } from '../../../api/tiki';
import { ErrorState } from '../../../components/common/ScreenState';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { ApiRequestError } from '../../../core/api-error';
import { noExpiryAttribute, requiredTikiAttribute, tikiManagedAttributes } from './tiki-publication-defaults';

const coreFields = new Set(['name', 'description', 'sku', 'image', 'price']);
const kgLabel = (kg: number) => kg.toLocaleString('vi-VN', { maximumSignificantDigits: 8 }) + ' kg';
const measurementCodes = new Set(['product_height', 'product_length', 'product_width', 'product_weight_kg']);
const sampleMeasurements: Record<string, string> = { product_length: '30', product_width: '20', product_height: '5', product_weight_kg: '0.3' };
const measurementLabels: Record<string, string> = { product_length: 'Dài (cm)', product_width: 'Rộng (cm)', product_height: 'Cao (cm)', product_weight_kg: 'Trọng lượng (kg)' };
function validMeasurement(value?: string) {
  return Boolean(value && /^\d+(?:\.\d+)?$/.test(value) && Number.isFinite(Number(value)) && Number(value) > 0);
}
function validCertificate(raw: string) {
  try {
    const url = new URL(raw.trim());
    return url.protocol === 'https:' && url.hostname.includes('.') && !url.username && !url.password && !url.search && !url.hash && !url.port;
  } catch { return false; }
}
function validAttribute(field: TikiPublicationAttribute, raw = '') {
  const value = raw.trim();
  if (!value) return !requiredTikiAttribute(field);
  if (!editableInputs.has(field.input_type) || new TextEncoder().encode(raw).length > 2048) return false;
  if (field.input_type === 'boolean') return value === '0' || value === '1';
  if (field.input_type === 'text' && field.data_type === 'int') {
    if (!/^-?(0|[1-9]\d*)$/.test(raw)) return false;
    const n = BigInt(raw);
    return BigInt.asIntN(64, n) === n;
  }
  return true;
}
const measurementsFromCore = (core?: ProductDetail): Record<string, string | undefined> => ({
  product_height: core?.height_mm ? String(core.height_mm / 10) : core?.attributes?.product_height,
  product_length: core?.length_mm ? String(core.length_mm / 10) : core?.attributes?.product_length,
  product_width: core?.width_mm ? String(core.width_mm / 10) : core?.attributes?.product_width,
  product_weight_kg: core?.weight_grams ? String(core.weight_grams / 1000) : core?.attributes?.product_weight_kg,
});
const editableInputs = new Set(['text', 'textarea', 'boolean', 'select', 'multiselect']);
const deliveryModels = [
  { value: 'dropship', label: 'Tiki lấy hàng tại kho người bán (Dropship)' },
  { value: 'seller_backorder', label: 'Người bán tự giao (Seller Delivery)' },
  { value: 'backorder', label: 'Người bán gửi hàng qua kho Tiki (ODF)' },
  { value: 'instock', label: 'Lưu kho và giao bởi Tiki (FBT)' },
  { value: 'cross_border', label: 'Giao hàng xuyên biên giới' },
] as const;
function categorySearch(product: ProductDetail) {
  const category = product.category?.trim() ?? '';
  if (category && !/^(apparel|clothing|garment|accessories|footwear)$/i.test(category)) return category;
  const text = [product.name, product.short_description, product.description].filter(Boolean).join(' ');
  const hints: [RegExp, string][] = [
    [/\bblouses?\b/i, 'Áo kiểu'], [/\bt-shirts?\b/i, 'Áo thun'], [/\bshirts?\b/i, 'Áo sơ mi'],
    [/\bdress(es)?\b/i, 'Đầm'], [/\bskirts?\b/i, 'Chân váy'], [/\bjeans\b/i, 'Quần jeans'],
    [/\bshorts\b/i, 'Quần short'], [/\btrousers\b/i, 'Quần dài'], [/\b(jacket|coat)s?\b/i, 'Áo khoác'],
    [/\b(sweater|jumper)s?\b/i, 'Áo len'], [/\bsneakers?\b/i, 'Giày thể thao'],
  ];
  return hints.find(([pattern]) => pattern.test(text))?.[1] ?? '';
}

const sameName = (a: string, b: string) => a.trim().toLocaleLowerCase('vi') === b.trim().toLocaleLowerCase('vi');
const matchingChoices = (choices: TikiPublicationChoice[], value: string) => {
  const exact = choices.filter((choice) => choice.name === value);
  return exact.length ? exact : choices.filter((choice) => sameName(choice.name, value));
};

export function TikiPublicationFields({ productId, channelId, spec, onChange, disabled, connected = true, onDocumentsReadyChange }: {
  productId: string; channelId: string; spec: TikiPublicationSpec; onChange: (spec: TikiPublicationSpec) => void; disabled: boolean;
  connected?: boolean;
  onDocumentsReadyChange?: (ready: boolean) => void;
}) {
  const [core, setCore] = useState<ProductDetail>();
  const [setup, setSetup] = useState<{ channelId: string; models: string[] }>();
  const [setupError, setSetupError] = useState<unknown>();
  const [metadata, setMetadata] = useState<TikiPublicationOptions>();
  const [documents, setDocuments] = useState<TikiPublicationOptions>();
  const [brandInfo, setBrandInfo] = useState<TikiPublicationOptions['brand']>();
  const [brandError, setBrandError] = useState<unknown>();
  const [query, setQuery] = useState('');
  const [categories, setCategories] = useState<TikiPublicationChoice[]>([]);
  const [searching, setSearching] = useState(false);
  const [error, setError] = useState<unknown>();
  const [attributesError, setAttributesError] = useState<unknown>();
  const [categoryRejected, setCategoryRejected] = useState(false);
  const [documentsError, setDocumentsError] = useState<unknown>();
  const [revision, setRevision] = useState(0);
  const [attributesRevision, setAttributesRevision] = useState(0);
  const [documentsRevision, setDocumentsRevision] = useState(0);
  const latest = useRef({ spec, onChange, disabled });
  latest.current = { spec, onChange, disabled };
  const models = connected && setup?.channelId === channelId ? setup.models : undefined;
  const deliveryReady = Boolean(models?.includes(spec.operation_model) && spec.operation_model !== 'instock');

  useEffect(() => {
    setSetup(undefined); setSetupError(undefined);
    if (!connected) return;
    const controller = new AbortController();
    void getTikiPublicationOptions(channelId, { resource: 'setup' }, controller.signal).then((options) => {
      if (!controller.signal.aborted) setSetup({ channelId, models: options.models ?? [] });
    }).catch((cause: unknown) => { if (!controller.signal.aborted) setSetupError(cause); });
    return () => controller.abort();
  }, [channelId, revision, connected]);

  useEffect(() => {
    if (!connected) return;
    const controller = new AbortController();
    setError(undefined);
    void getProduct(productId, controller.signal).then((product) => {
      if (controller.signal.aborted) return;
      setCore(product);
      setQuery((current) => current || categorySearch(product));
    }).catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause); });
    return () => controller.abort();
  }, [productId, channelId, revision, connected]);

  useEffect(() => {
    if (!connected || !query.trim()) { setCategories([]); setSearching(false); return; }
    const controller = new AbortController();
    setSearching(true);
    const timer = window.setTimeout(() => {
      void getTikiPublicationOptions(channelId, { resource: 'categories', q: query.trim(), cross_border: String(spec.operation_model === 'cross_border') }, controller.signal).then((options) => {
        if (controller.signal.aborted) return;
        setCategories(options.choices ?? []);
        const matches = options.choices?.filter((choice) => sameName(choice.name, query)) ?? [];
        const current = latest.current;
        if (!options.has_more && matches.length === 1 && !current.spec.category_id && !current.disabled) current.onChange({ ...current.spec, category_id: matches[0]!.id });
      }).catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause); }).finally(() => { if (!controller.signal.aborted) setSearching(false); });
    }, 350);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [channelId, query, spec.operation_model, revision, connected]);

  useEffect(() => {
    setMetadata(undefined);
    setAttributesError(undefined);
    if (!connected || !spec.category_id) return;
    setCategoryRejected(false);
    const controller = new AbortController();
    void getTikiPublicationOptions(channelId, { resource: 'attributes', category_id: spec.category_id }, controller.signal).then((options) => {
      if (controller.signal.aborted) return;
      setMetadata(options);
    }).catch((cause: unknown) => {
      if (controller.signal.aborted) return;
      if (cause instanceof ApiRequestError && cause.code === 'TIKI_CATEGORY_INDIVIDUAL_NOT_ALLOWED') {
        setCategoryRejected(true);
        const current = latest.current;
        if (!current.disabled && current.spec.category_id === spec.category_id) current.onChange({ ...current.spec, category_id: '', attributes: {}, brand_id: '', certificates: [] });
      } else setAttributesError(cause);
    });
    return () => controller.abort();
  }, [channelId, spec.category_id, attributesRevision, connected]);

  useEffect(() => {
    const current = latest.current;
    if (current.disabled || !core || !metadata) return;
    const attrs = { ...current.spec.attributes };
    const values = { ...core.attributes, ...measurementsFromCore(core) };
    let changed = false;
    for (const attribute of metadata.attributes ?? []) {
      if (attribute.code === 'is_warranty_applied' && attribute.input_type === 'boolean' && !(attribute.code in attrs)) {
        attrs[attribute.code] = ''; changed = true;
      }
      if (noExpiryAttribute(attribute)) {
        if (attrs[attribute.code] !== '0') { attrs[attribute.code] = '0'; changed = true; }
        continue;
      }
      const value = values[attribute.code];
      if (attribute.code !== 'brand' && !coreFields.has(attribute.code) && ['text', 'textarea'].includes(attribute.input_type) && (!attrs[attribute.code] || measurementCodes.has(attribute.code)) && value?.trim() && value !== attrs[attribute.code] && new TextEncoder().encode(value).length <= 2048) {
        attrs[attribute.code] = value; changed = true;
      }
    }
    if (changed) current.onChange({ ...current.spec, attributes: attrs });
  }, [core, metadata, disabled]);

  useEffect(() => {
    setDocuments(undefined);
    setDocumentsError(undefined);
    if (!connected || !spec.category_id) return;
    const controller = new AbortController();
    void getTikiPublicationOptions(channelId, { resource: 'documents', category_id: spec.category_id, ...(spec.brand_id ? { brand_id: spec.brand_id } : {}) }, controller.signal).then((options) => {
      if (!controller.signal.aborted) {
        setDocuments(options);
      }
    }).catch((cause: unknown) => { if (!controller.signal.aborted) setDocumentsError(cause); });
    return () => controller.abort();
  }, [channelId, spec.category_id, spec.brand_id, documentsRevision, connected]);

  useEffect(() => {
    setBrandInfo(undefined); setBrandError(undefined);
    if (!connected || !spec.brand_id || !spec.attributes.brand) return;
    const controller = new AbortController();
    void getTikiPublicationOptions(channelId, { resource: 'brand', q: spec.attributes.brand.trim() }, controller.signal)
      .then((options) => { if (!controller.signal.aborted) setBrandInfo(options.brand); })
      .catch((cause: unknown) => { if (!controller.signal.aborted) setBrandError(cause); });
    return () => controller.abort();
  }, [channelId, spec.brand_id, spec.attributes.brand, documentsRevision, connected]);

  const measurements = measurementsFromCore(core);
  const requiredMeasures = (metadata?.attributes ?? []).filter((field) => measurementCodes.has(field.code) && requiredTikiAttribute(field));
  const missing = requiredMeasures.filter(({ code }) => !validMeasurement(measurements[code]?.trim() || spec.attributes[code]));
  const measure = (code: string) => Number(measurements[code]?.trim() || spec.attributes[code]);
  const complete = requiredMeasures.length === measurementCodes.size && !missing.length;
  const volumeKg = measure('product_length') * measure('product_width') * measure('product_height') / 6000;
  const actualKg = measure('product_weight_kg');
  const shippingKg = Math.max(volumeKg, actualKg);
  // This range was returned by Tiki for this category only.
  const limited = spec.category_id === '67159';
  const outsideRange = complete && limited && (shippingKg < 0.001 || shippingKg > 10);
  const measuresReady = !outsideRange && !missing.length && (!requiredMeasures.length || Boolean(core));
  const editable = requiredMeasures.filter(({ code }) => !measurements[code]?.trim());
  const fillSamples = (replace: boolean) => {
    if (disabled || !connected || !core) return;
    if (replace && !window.confirm('Thay số đo nhập tay bằng mẫu thử 30 × 20 × 5 cm, 0,3 kg? Số đo từ sản phẩm OctoFlow được giữ nguyên.')) return;
    const attributes = { ...spec.attributes };
    for (const { code } of editable) {
      if (replace || !attributes[code]?.trim()) attributes[code] = sampleMeasurements[code]!;
    }
    onChange({ ...spec, attributes });
  };

  const fields = (metadata?.attributes ?? []).filter((field) => !tikiManagedAttributes.has(field.code) && !noExpiryAttribute(field));
  const invalidFields = fields.filter((field) => !validAttribute(field, spec.attributes[field.code]));
  const optionalFields = fields.filter((field) => !requiredTikiAttribute(field) && editableInputs.has(field.input_type));
  const attributesReady = invalidFields.length === 0 && spec.certificates.every((cert) => validCertificate(cert.url));
  const [extras, setExtras] = useState(false);
  const [filter, setFilter] = useState('');
  useEffect(() => { setExtras(false); setFilter(''); }, [spec.category_id]);
  const visibleExtras = optionalFields.filter((field) => `${field.display_name} ${field.code}`.toLocaleLowerCase('vi').includes(filter.trim().toLocaleLowerCase('vi')));
  const brandReady = Boolean(brandInfo?.is_active && sameName(brandInfo.name, spec.attributes.brand ?? '') &&
    (!brandInfo.is_document_required || spec.certificates.some((cert) => cert.type === 'brand' && validCertificate(cert.url))));
  useEffect(() => {
    const documentsReady = documents && ['verified', 'permission_denied'].includes(documents.documents_status ?? '') && (documents.documents ?? []).every((doc) => spec.certificates.some((cert) => cert.document_id === doc.id && cert.type === doc.type && validCertificate(cert.url)));
    onDocumentsReadyChange?.(connected && measuresReady && deliveryReady && Boolean(metadata && spec.category_id && documentsReady && brandReady && attributesReady) && !documentsError && !brandError);
  }, [connected, attributesReady, brandReady, measuresReady, deliveryReady, spec.category_id, spec.brand_id, spec.attributes, spec.certificates, brandInfo, metadata, documents, documentsError, brandError, onDocumentsReadyChange]);

  const setAttribute = (field: TikiPublicationAttribute, value: string) => {
    const current = latest.current;
    if (current.disabled) return;
    current.onChange({ ...current.spec, attributes: { ...current.spec.attributes, [field.code]: value } });
  };

  return <div className="grid min-w-0 gap-4">
    {error ? <ErrorState error={error} retry={() => setRevision((value) => value + 1)} /> : null}
    {setupError ? <div className="grid gap-2"><p className="text-sm text-graphite">Chưa xác minh được hình thức giao hàng gian hàng đã đăng ký với Tiki.</p><ErrorState error={setupError} retry={() => setRevision((value) => value + 1)} /></div> : null}
    <fieldset disabled={disabled || !connected} className="grid min-w-0 gap-3 sm:grid-cols-2">
      <legend className="sr-only">Thông tin đăng sản phẩm Tiki</legend>
      <div className="min-w-0 sm:col-span-2">
        <Select label="Hình thức giao hàng Tiki" value={spec.operation_model} disabled={!models} aria-busy={connected && !models && !setupError} onChange={(event) => {
          const model = deliveryModels.find((choice) => choice.value === event.target.value);
          if (model && models?.includes(model.value) && model.value !== 'instock') onChange({ ...spec, operation_model: model.value });
        }}
          hint={!connected ? 'Kết nối gian hàng Tiki để kiểm tra hình thức giao hàng.' : setupError ? 'Hãy thử tải lại quyền giao hàng trước khi gửi sản phẩm.' : !models ? 'Đang kiểm tra hình thức giao hàng của gian hàng…' : !models.includes(spec.operation_model) ? 'Gian hàng chưa đăng ký hình thức này với Tiki. Chọn hình thức khác hoặc đăng ký tại Tiki Seller Center.' : spec.operation_model === 'instock' ? 'OctoFlow chưa hỗ trợ đăng sản phẩm theo mô hình FBT.' : 'Áp dụng cho sản phẩm đăng lên Tiki. Chỉ chọn được hình thức gian hàng đã đăng ký.'}>
          {!deliveryModels.some((model) => model.value === spec.operation_model) ? <option value={spec.operation_model} disabled>{spec.operation_model || 'Chọn hình thức giao hàng'}</option> : null}
          {deliveryModels.map((model) => <option key={model.value} value={model.value} disabled={!models?.includes(model.value) || model.value === 'instock'}>{model.label}{models ? !models.includes(model.value) ? ' — Gian hàng chưa đăng ký' : model.value === 'instock' ? ' — OctoFlow chưa hỗ trợ đăng FBT' : '' : ''}</option>)}
        </Select>
      </div>
      <details className="sm:col-span-2 text-sm text-graphite">
        <summary className="cursor-pointer font-semibold">Ảnh Tiki · {spec.image_urls.length ? `${spec.image_urls.length} liên kết HTTPS` : 'Dùng ảnh OctoFlow'}</summary>
        <label className="mt-3 grid gap-1">Liên kết ảnh HTTPS thay thế
          <textarea className="rounded-control border border-outline-variant p-2" rows={3} value={spec.image_urls.join('\n')}
            onChange={(event) => onChange({ ...spec, image_urls: event.target.value.trim() ? event.target.value.split('\n').map((url) => url.trim()) : [] })} />
        </label>
        <p className="mt-1 text-xs">Nếu cổng ảnh OctoFlow không hoạt động, dán tối đa 12 URL ảnh công khai bạn có quyền sử dụng, mỗi dòng một URL. Ảnh đầu là ảnh chính. Danh sách này thay thế ảnh theo màu. Xóa hết để dùng lại ảnh OctoFlow.</p>
      </details>
      <Input label="Tìm danh mục Tiki" value={query} maxLength={100} onChange={(event) => setQuery(event.target.value)} placeholder="Nhập tên danh mục" />
      <Select label="Danh mục Tiki" value={spec.category_id} onChange={(event) => onChange({ ...spec, category_id: event.target.value, attributes: {}, brand_id: '', certificates: [] })}>
        <option value="">{searching ? 'Đang tìm danh mục…' : 'Chọn danh mục phù hợp'}</option>
        {metadata && spec.category_id && !categories.some((choice) => choice.id === spec.category_id) ? <option value={spec.category_id}>{metadata.category_name}</option> : null}
        {categories.map((choice) => <option key={choice.id} value={choice.id}>{choice.name}</option>)}
      </Select>
      {!spec.category_id && !searching && !error && <p className="sm:col-span-2 text-sm text-graphite">{categories.length ? 'Chọn danh mục phù hợp từ kết quả Tiki để xem thuộc tính bắt buộc.' : 'Nhập tên loại sản phẩm bằng tiếng Việt, ví dụ “Áo kiểu” hoặc “Áo sơ mi”.'}</p>}
      {metadata && <div className="sm:col-span-2 grid gap-1 border-t border-outline-variant pt-3">
        <h4 className="font-semibold text-on-surface">Thông tin theo danh mục Tiki</h4>
        <p className="text-xs text-graphite">Các ô có dấu * là bắt buộc. Tên, mô tả và giá lấy từ sản phẩm OctoFlow.</p>
        <p className="text-xs text-graphite">Thiết lập cửa hàng · {spec.attributes.Organization_name} · {spec.attributes.Organization_address} · Xuất xứ {spec.attributes.origin}</p>
        {invalidFields.length > 0 && <p role="status" className="text-sm text-error">Cần kiểm tra {invalidFields.map((field) => field.display_name || field.code).join(', ')}.</p>}
      </div>}
      {metadata && <p className="sm:col-span-2 text-sm text-on-surface">Thương hiệu Tiki · <strong>OEM</strong>
        {brandInfo?.is_active && brandInfo.is_document_required === false ? ' · Không yêu cầu chứng từ thương hiệu' : !brandInfo && !brandError ? ' · Đang xác minh' : ''}
      </p>}
      {requiredMeasures.length > 0 && <section className="grid min-w-0 gap-3 rounded-lg border border-outline-variant p-3 sm:col-span-2">
        <h4 className="text-sm font-semibold text-on-surface">Số đo sản phẩm Tiki</h4>
        <div className="grid gap-3 sm:grid-cols-2">
          {requiredMeasures.map((field) => {
            const code = field.code;
            const inherited = measurements[code]?.trim();
            return <Input key={code} label={measurementLabels[code] + ' *'} inputMode="decimal" value={inherited || spec.attributes[code] || ''}
              readOnly={Boolean(inherited)} hint={inherited ? 'Từ sản phẩm OctoFlow' : undefined}
              onChange={(event) => setAttribute(field, event.target.value.trim().replace(',', '.'))} />;
          })}
        </div>
        {missing.length > 0 && <p role="status" className="text-sm text-error">Cần số lớn hơn 0 cho {missing.map(({ code }) => measurementLabels[code]).join(', ')}.</p>}
        {missing.some(({ code }) => !measurements[code]?.trim() && !spec.attributes[code]?.trim()) &&
          <Button className="justify-self-start" variant="secondary" disabled={disabled || !core} onClick={() => fillSamples(false)}>Điền số đo mẫu cho ô trống</Button>}
        {complete && <div role="status" className="grid gap-2 rounded-control bg-surface-container-low p-3 text-sm">
          <dl className="grid gap-1 text-graphite">
            <div className="flex justify-between gap-3"><dt>Trọng lượng thực</dt><dd>{kgLabel(actualKg)}</dd></div>
            <div className="flex justify-between gap-3"><dt>Quy đổi theo thể tích</dt><dd>{kgLabel(volumeKg)}</dd></div>
            <div className="flex justify-between gap-3 border-t border-outline-variant pt-2 font-semibold text-on-surface"><dt>Trọng lượng vận chuyển</dt><dd>{kgLabel(shippingKg)}</dd></div>
          </dl>
          <p className="text-xs text-graphite">Tiki lấy số lớn hơn giữa cân nặng thực và dài × rộng × cao / 6.000.{limited ? ' Giới hạn danh mục từ 0,001 đến 10 kg.' : ''}</p>
          {outsideRange && <p role="alert" className="font-semibold text-error">
            {shippingKg > 10 ? 'Vượt giới hạn 10 kg.' : 'Dưới mức tối thiểu 0,001 kg.'} {volumeKg > 10 ? 'Kiểm tra kích thước kiện hàng sau đóng gói. Đơn vị là cm, không phải mm.' : 'Kiểm tra số đo và cân nặng sau đóng gói.'}
            {editable.length < requiredMeasures.length ? ' Sửa số đo chỉ đọc trong thông tin sản phẩm OctoFlow.' : ''}
          </p>}
        </div>}
        {editable.some(({ code }) => spec.attributes[code]?.trim() && spec.attributes[code] !== sampleMeasurements[code]) &&
          <Button className="justify-self-start" variant="secondary" disabled={disabled || !core} onClick={() => fillSamples(true)}>Thay số đo nhập tay bằng mẫu thử</Button>}
        <p className="text-xs text-graphite">Mẫu thử 30 × 20 × 5 cm, 0,3 kg. Kiểm tra số đo thực trước khi gửi. Số nhập ở đây chỉ dùng cho Tiki.</p>
      </section>}
      {fields.filter(requiredTikiAttribute).map((field) => <TikiAttributeField key={`${spec.category_id}:${field.id}`} channelId={channelId} attribute={field} value={spec.attributes[field.code] ?? ''} coreValue={measurements[field.code]} onChange={(value) => setAttribute(field, value)} />)}
      {optionalFields.length > 0 && <div className="sm:col-span-2">
        <Button variant="secondary" size="sm" aria-expanded={extras} onClick={() => setExtras(!extras)}>{extras ? 'Ẩn' : 'Hiện'} thông tin không bắt buộc ({optionalFields.length})</Button>
        {extras && <div className="mt-3 grid gap-3 sm:grid-cols-2">
          <div className="sm:col-span-2"><Input label="Tìm thuộc tính Tiki" value={filter} onChange={(event) => setFilter(event.target.value)} /></div>
          {!visibleExtras.length && <p className="text-sm text-graphite">Không có thuộc tính phù hợp.</p>}
          {visibleExtras.map((field) =>
          <TikiAttributeField key={`${spec.category_id}:${field.id}`} channelId={channelId} attribute={field} value={spec.attributes[field.code] ?? ''} onChange={(value) => setAttribute(field, value)} />
        )}</div>}
      </div>}
    </fieldset>
    {spec.certificates.some((cert) => !validCertificate(cert.url)) && <p role="alert" className="text-sm text-error">Chứng từ cần liên kết HTTPS công khai, không có tham số hoặc phần sau dấu #.</p>}
    {categoryRejected ? <p role="status" className="text-sm text-error">Danh mục đã lưu chưa mở cho tài khoản cá nhân. Hãy tìm và chọn lại danh mục phù hợp.</p> : null}
    {attributesError ? <ErrorState error={attributesError} retry={() => setAttributesRevision((value) => value + 1)} /> : null}
    {connected && spec.category_id && !metadata && !attributesError && !categoryRejected ? <p role="status" className="text-sm text-graphite">Đang tải yêu cầu của danh mục Tiki…</p> : null}
    {brandError ? <ErrorState error={brandError} retry={() => setDocumentsRevision((value) => value + 1)} /> : null}
    {brandInfo && !brandInfo.is_active ? <p role="alert" className="text-sm text-error">Thương hiệu {brandInfo.name} đang ngừng hoạt động trên Tiki. Kiểm tra lại trạng thái OEM trước khi gửi.</p> : null}
    {brandInfo?.is_document_required && !documents?.documents?.some((doc) => doc.type === 'brand') &&
      <Input label={`Chứng từ thương hiệu ${brandInfo.name} *`} disabled={disabled || !connected} placeholder="Liên kết HTTPS chứng từ thương hiệu"
        value={spec.certificates.find((cert) => cert.type === 'brand')?.url ?? ''} onChange={(event) => onChange({ ...spec,
          certificates: [...spec.certificates.filter((cert) => cert.type !== 'brand'), ...(event.target.value ? [{ type: 'brand' as const, url: event.target.value.trim() }] : [])] })} />}
    {brandInfo && (!brandInfo.is_active || brandInfo.is_document_required) ? <Button variant="secondary" className="justify-self-start" disabled={disabled || !connected} onClick={() => setDocumentsRevision((value) => value + 1)}>Kiểm tra lại thương hiệu</Button> : null}
    {documentsError ? <div className="grid gap-2"><p className="text-sm text-graphite">Chưa xác minh được yêu cầu chứng từ của Tiki; dữ liệu danh mục và thuộc tính vẫn được giữ.</p><ErrorState error={documentsError} retry={() => setDocumentsRevision((value) => value + 1)} /></div> : null}
    {documents?.documents_status === 'permission_denied' ? <div role="status" className="grid gap-2 rounded-control border border-outline-variant bg-surface-container-low p-3 text-sm text-on-surface"><p>Tiki chưa cho phép tra cứu danh sách chứng từ chi tiết. Cần hoàn tất các chứng từ đã biết trước khi gửi bản nháp; Tiki có thể yêu cầu bổ sung khi xét duyệt.</p><Button variant="secondary" className="justify-self-start" onClick={() => setDocumentsRevision((value) => value + 1)}>Tải lại yêu cầu chứng từ</Button></div> : null}
    {documents && (documents.documents_status !== 'permission_denied' || documents.documents?.length) ? <fieldset disabled={disabled || !connected} className="grid min-w-0 gap-3">
      <legend className="mb-2 font-semibold text-on-surface">Chứng từ theo yêu cầu Tiki</legend>
      {!documents.documents?.length ? <p className="text-sm text-graphite">Danh sách chứng từ chi tiết hiện không có mục bổ sung.</p> : documents.documents.map((document) => <Input key={`${document.type}:${document.id}`} label={document.name} placeholder="Đường dẫn HTTPS công khai của chứng từ" value={spec.certificates.find((cert) => cert.document_id === document.id && cert.type === document.type)?.url ?? ''} onChange={(event) => {
        const remaining = spec.certificates.filter((cert) => cert.document_id !== document.id || cert.type !== document.type);
        onChange({ ...spec, certificates: event.target.value ? [...remaining, { document_id: document.id, type: document.type, url: event.target.value }] : remaining });
      }} />)}
    </fieldset> : null}
  </div>;
}

function TikiAttributeField({ channelId, attribute, value, coreValue, onChange }: {
  channelId: string; attribute: TikiPublicationAttribute; value: string;
  coreValue?: string;
  onChange: (value: string) => void;
}) {
  const [query, setQuery] = useState(value);
  const [choices, setChoices] = useState<TikiPublicationChoice[]>([]);
  const [error, setError] = useState(false);
  const [pending, setPending] = useState(false);
  const choiceListId = useId();
  const [focused, setFocused] = useState(false);
  const latest = useRef({ value, onChange });
  latest.current = { value, onChange };
  const selection = ['select', 'multiselect'].includes(attribute.input_type);
  useEffect(() => { if (value && attribute.input_type === 'select') setQuery(value); }, [value, attribute.input_type]);
  useEffect(() => {
    // Large categories can contain dozens of optional lists. Only load one when it is used.
    if (!selection || (!requiredTikiAttribute(attribute) && !query.trim() && !focused)) return;
    const controller = new AbortController();
    setChoices([]);
    setError(false);
    setPending(true);
    const timer = window.setTimeout(() => {
      void getTikiPublicationOptions(channelId, { resource: 'values', attribute_id: attribute.id, q: query.trim().slice(0, 100) }, controller.signal).then((options) => {
        if (controller.signal.aborted) return;
        const available = (options.choices ?? []).filter((choice) => choice.code === attribute.code);
        setChoices(available);
        const exact = matchingChoices(available, query);
        if (attribute.input_type === 'select' && !options.has_more && query.trim() && !latest.current.value && exact.length === 1) latest.current.onChange(exact[0]!.name);
      }).catch(() => { if (!controller.signal.aborted) setError(true); }).finally(() => { if (!controller.signal.aborted) setPending(false); });
    }, 350);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [channelId, attribute.id, attribute.code, attribute.input_type, attribute.is_required, selection, query, focused]);
  const exactChoices = matchingChoices(choices, query);
  const suggestions = (exactChoices.length ? exactChoices : choices).slice(0, 10);
  const label = `${attribute.display_name || attribute.code}${requiredTikiAttribute(attribute) ? ' *' : ''}`;
  if (coreValue) return <Input label={label} value={coreValue} readOnly hint="Lấy từ thuộc tính sản phẩm" />;
  if (!editableInputs.has(attribute.input_type)) return <p role="status" className="text-sm text-error">{label}: loại dữ liệu này chưa được hỗ trợ. Cần hoàn tất yêu cầu của Tiki trước khi gửi.</p>;
  if (attribute.input_type === 'boolean') return <Select label={label} value={value} required={requiredTikiAttribute(attribute)} hint={attribute.code === 'is_warranty_applied' ? 'Chọn Có hoặc Không. Nếu sản phẩm không áp dụng bảo hành, chọn Không.' : undefined} onChange={(event) => onChange(event.target.value)}><option value="">Chọn Có hoặc Không</option><option value="1">Có</option><option value="0">Không</option></Select>;
  if (attribute.input_type === 'textarea') return <label className="grid gap-2 text-sm font-semibold text-on-surface">{label}<textarea className="min-h-28 w-full rounded-control border border-outline-variant bg-pure-white p-3 font-normal focus:border-carbon focus:outline-none focus:ring-2 focus:ring-carbon/20" value={value} maxLength={2048} onChange={(event) => onChange(event.target.value)} /></label>;
  if (!selection) return <Input label={label} value={value} inputMode={attribute.data_type === 'int' ? 'numeric' : undefined} hint={attribute.data_type === 'int' ? 'Nhập số nguyên' : undefined} maxLength={2048} onChange={(event) => onChange(event.target.value)} />;
  if (attribute.input_type === 'select') return <div className="grid min-w-0 gap-2">
    <Input label={label} list={choiceListId} onFocus={() => setFocused(true)} value={query} maxLength={2048} autoComplete="off" placeholder="Chọn từ danh sách Tiki" aria-busy={pending} hint={error ? 'Chưa tải được lựa chọn từ Tiki. Thử lại bằng cách nhập tên.' : pending ? 'Đang tải lựa chọn Tiki…' : query && !value ? 'Chọn một giá trị hợp lệ từ danh sách Tiki.' : undefined} onChange={(event) => {
      const next = event.target.value;
      setQuery(next);
      const matches = matchingChoices(choices, next);
      onChange(matches.length === 1 ? matches[0]!.name : '');
    }} />
    <datalist id={choiceListId}>{choices.map((choice) => <option key={choice.id} value={choice.name} />)}</datalist>
    {!value && !pending && !error && query.trim() && suggestions.length ? <div role="group" aria-label={`Gợi ý ${attribute.display_name || attribute.code}`} className="grid max-h-52 gap-1 overflow-y-auto rounded-control border border-outline-variant bg-surface-container-low p-2">
      {suggestions.map((choice) => <Button key={choice.id} variant="ghost" className="justify-start whitespace-normal text-left" onClick={() => { setQuery(choice.name); onChange(choice.name); }}>Chọn {choice.name.trim()}{suggestions.filter((other) => sameName(other.name, choice.name)).length > 1 ? ` · ${choice.id}` : ''}</Button>)}
    </div> : null}
  </div>;
  const selected = attribute.input_type === 'multiselect' ? value.split(',').filter(Boolean) : [value].filter(Boolean);
  return <div className="grid min-w-0 gap-2">
    <Input onFocus={() => setFocused(true)} label={`Tìm ${attribute.display_name || attribute.code}`} value={query} maxLength={100} onChange={(event) => setQuery(event.target.value)} />
    <Select label={label} onFocus={() => setFocused(true)} multiple={attribute.input_type === 'multiselect'} value={attribute.input_type === 'multiselect' ? selected : value} onChange={(event) => {
      const values = Array.from(event.target.selectedOptions).map((option) => option.value).filter(Boolean);
      onChange(values.join(','));
    }}>
      <option value="">Chọn giá trị từ Tiki</option>
      {selected.filter((name) => !choices.some((choice) => choice.name === name)).map((name) => <option key={name} value={name}>{name} · đã lưu</option>)}
      {choices.map((choice) => <option key={choice.id} value={choice.name}>{choice.name}</option>)}
    </Select>
    {error ? <p role="status" className="text-caption text-error">Chưa tải được lựa chọn. Thử tìm lại hoặc dùng thiết lập nâng cao.</p> : null}
  </div>;
}
