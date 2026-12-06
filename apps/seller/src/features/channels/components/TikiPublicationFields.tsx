import { useEffect, useId, useRef, useState } from 'react';
import { getProduct, type ProductDetail } from '../../../api/products';
import { getTikiPublicationOptions, type TikiPublicationAttribute, type TikiPublicationChoice, type TikiPublicationOptions, type TikiPublicationSpec } from '../../../api/tiki';
import { ErrorState } from '../../../components/common/ScreenState';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { ApiRequestError } from '../../../core/api-error';
import { noExpiryAttribute, tikiManagedAttributes } from './tiki-publication-defaults';

const coreFields = new Set(['name', 'description', 'sku', 'image', 'price']);
const measurementCodes = new Set(['product_height', 'product_length', 'product_width', 'product_weight_kg']);
const measurementsFromCore = (core?: ProductDetail): Record<string, string | undefined> => ({
  product_height: core?.height_mm ? String(core.height_mm / 10) : core?.attributes?.product_height,
  product_length: core?.length_mm ? String(core.length_mm / 10) : core?.attributes?.product_length,
  product_width: core?.width_mm ? String(core.width_mm / 10) : core?.attributes?.product_width,
  product_weight_kg: core?.weight_grams ? String(core.weight_grams / 1000) : core?.attributes?.product_weight_kg,
});
const editableInputs = new Set(['text', 'textarea', 'boolean', 'select', 'multiselect']);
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

  useEffect(() => {
    if (!connected) return;
    const controller = new AbortController();
    setError(undefined);
    void getProduct(productId, controller.signal).then((product) => {
      if (controller.signal.aborted) return;
      setCore(product);
      setQuery((current) => current || product.category || '');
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
      if (noExpiryAttribute(attribute)) {
        if (attrs[attribute.code] !== '0') { attrs[attribute.code] = '0'; changed = true; }
        continue;
      }
      const value = values[attribute.code];
      if (!coreFields.has(attribute.code) && ['text', 'textarea'].includes(attribute.input_type) && (!attrs[attribute.code] || measurementCodes.has(attribute.code)) && value?.trim() && value !== attrs[attribute.code] && new TextEncoder().encode(value).length <= 2048) {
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

  useEffect(() => {
    const brandRequired = documents?.brand_required || metadata?.attributes?.some((attr) => attr.code === 'brand' && attr.is_required);
    const brandReady = spec.brand_id ? Boolean(brandInfo?.is_active && (!brandInfo.is_document_required || spec.certificates.some((cert) => cert.type === 'brand' && cert.url.trim().startsWith('https://')))) : !brandRequired;
    const documentsReady = documents && ['verified', 'permission_denied'].includes(documents.documents_status ?? '') && (documents.documents ?? []).every((doc) => spec.certificates.some((cert) => cert.document_id === doc.id && cert.type === doc.type && cert.url.trim().startsWith('https://')));
    onDocumentsReadyChange?.(connected && Boolean(metadata && spec.category_id && documentsReady && brandReady) && !documentsError && !brandError);
  }, [connected, spec.category_id, spec.brand_id, spec.certificates, brandInfo, metadata, documents, documentsError, brandError, onDocumentsReadyChange]);

  const fields = (metadata?.attributes ?? []).filter((field) => !tikiManagedAttributes.has(field.code) && !noExpiryAttribute(field));
  const measurements = measurementsFromCore(core);
  const brand = fields.find((field) => field.code === 'brand');
  const setAttribute = (field: TikiPublicationAttribute, value: string, choice?: TikiPublicationChoice) => {
    const current = latest.current;
    if (current.disabled) return;
    current.onChange({ ...current.spec, attributes: { ...current.spec.attributes, [field.code]: value }, ...(field.code === 'brand' ? {
      brand_id: choice?.id ?? '', certificates: choice?.id === current.spec.brand_id ? current.spec.certificates : current.spec.certificates.filter((cert) => cert.type !== 'brand'),
    } : {}) });
  };

  return <div className="grid min-w-0 gap-4">
    <p className="text-sm leading-6 text-graphite">Tên, mô tả, SKU, ảnh và kích thước lấy từ sản phẩm. Giá lấy từ Giá riêng theo kênh, dùng giá Core khi chưa có giá riêng. Bạn chỉ cần bổ sung thông tin Tiki còn thiếu.</p>
    {error ? <ErrorState error={error} retry={() => setRevision((value) => value + 1)} /> : null}
    <fieldset disabled={disabled || !connected} className="grid min-w-0 gap-3 sm:grid-cols-2">
      <legend className="sr-only">Thông tin đăng sản phẩm Tiki</legend>
      <Input label="Tìm danh mục Tiki" value={query} maxLength={100} onChange={(event) => setQuery(event.target.value)} placeholder="Nhập tên danh mục" />
      <Select label="Danh mục Tiki" hint="Chỉ hiển thị danh mục đang mở cho nhà bán cá nhân." value={spec.category_id} onChange={(event) => onChange({ ...spec, category_id: event.target.value, attributes: {}, brand_id: '', certificates: [] })}>
        <option value="">{searching ? 'Đang tìm danh mục…' : 'Chọn danh mục phù hợp'}</option>
        {metadata && spec.category_id && !categories.some((choice) => choice.id === spec.category_id) ? <option value={spec.category_id}>{metadata.category_name}</option> : null}
        {categories.map((choice) => <option key={choice.id} value={choice.id}>{choice.name}</option>)}
      </Select>
      {brand ? <TikiAttributeField key={`${spec.category_id}:${brand.id}`} attribute={{ ...brand, is_required: brand.is_required || Boolean(documents?.brand_required) }} channelId={channelId} value={spec.attributes.brand ?? ''} seed={core?.brand ?? ''} onChange={(value, choice) => setAttribute(brand, value, choice)} /> : null}
      {fields.filter((field) => field.code !== 'brand' && field.is_required).map((field) => <TikiAttributeField key={`${spec.category_id}:${field.id}`} channelId={channelId} attribute={field} value={spec.attributes[field.code] ?? ''} coreValue={measurements[field.code]} onChange={(value) => setAttribute(field, value)} />)}
    </fieldset>
    {categoryRejected ? <p role="status" className="text-sm text-error">Danh mục đã lưu chưa mở cho tài khoản cá nhân. Hãy tìm và chọn lại danh mục phù hợp.</p> : null}
    {brand ? <p className="text-sm text-graphite">Chọn thương hiệu đúng với nhãn hoặc bao bì thực tế. Có tên trong danh sách Tiki chưa đồng nghĩa được phép đăng bán. <a className="underline" href="https://hocvien.tiki.vn/faq/quy-chuan-ve-thuong-hieu/" target="_blank" rel="noreferrer">Xem quy chuẩn thương hiệu Tiki</a>.</p> : null}
    {attributesError ? <ErrorState error={attributesError} retry={() => setAttributesRevision((value) => value + 1)} /> : null}
    {connected && spec.category_id && !metadata && !attributesError && !categoryRejected ? <p role="status" className="text-sm text-graphite">Đang tải yêu cầu của danh mục Tiki…</p> : null}
    {documents?.brand_required && !spec.brand_id ? <p role="status" className="text-sm text-error">Danh mục này yêu cầu thương hiệu được Tiki công nhận. Hãy chọn thương hiệu trước khi gửi.</p> : null}
    {brandError ? <ErrorState error={brandError} retry={() => setDocumentsRevision((value) => value + 1)} /> : null}
    {spec.brand_id && !brandInfo && !brandError ? <p role="status" className="text-sm text-graphite">Đang xác minh trạng thái thương hiệu với Tiki…</p> : null}
    {brandInfo && !brandInfo.is_active ? <p role="alert" className="text-sm text-error">Thương hiệu {brandInfo.name} đang ngừng hoạt động trên Tiki. Cần chọn đúng thương hiệu còn hoạt động của sản phẩm.</p> : null}
    {brandInfo?.is_document_required ? <div className="grid gap-2 rounded-control border border-outline-variant p-3 text-sm">
      <p>Tiki yêu cầu chứng từ cho thương hiệu {brandInfo.name}. Cung cấp giấy tờ chứng minh quyền kinh doanh hoặc nguồn gốc hàng hóa để Tiki xét duyệt.</p>
      {!documents?.documents?.some((doc) => doc.type === 'brand') ? <Input label={`Chứng từ thương hiệu ${brandInfo.name} *`} disabled={disabled || !connected} placeholder="URL HTTPS của chứng từ" value={spec.certificates.find((cert) => cert.type === 'brand')?.url ?? ''} onChange={(event) => onChange({ ...spec, certificates: [...spec.certificates.filter((cert) => cert.type !== 'brand'), ...(event.target.value ? [{ type: 'brand' as const, url: event.target.value }] : [])] })} /> : null}
    </div> : null}
    {documentsError ? <div className="grid gap-2"><p className="text-sm text-graphite">Chưa xác minh được yêu cầu chứng từ của Tiki; dữ liệu danh mục và thuộc tính vẫn được giữ.</p><ErrorState error={documentsError} retry={() => setDocumentsRevision((value) => value + 1)} /></div> : null}
    {documents?.documents_status === 'permission_denied' ? <div role="status" className="grid gap-2 rounded-control border border-outline-variant bg-surface-container-low p-3 text-sm text-on-surface"><p>Tiki chưa cho phép tra cứu danh sách chứng từ chi tiết. Cần hoàn tất các chứng từ đã biết trước khi gửi bản nháp; Tiki có thể yêu cầu bổ sung khi xét duyệt.</p><Button variant="secondary" className="justify-self-start" onClick={() => setDocumentsRevision((value) => value + 1)}>Tải lại yêu cầu chứng từ</Button></div> : null}
    {documents && documents.documents_status !== 'permission_denied' ? <fieldset disabled={disabled || !connected} className="grid min-w-0 gap-3">
      <legend className="mb-2 font-semibold text-on-surface">Chứng từ theo yêu cầu Tiki</legend>
      {!documents.documents?.length ? <p className="text-sm text-graphite">Tiki không yêu cầu chứng từ cho lựa chọn hiện tại.</p> : documents.documents.map((document) => <Input key={`${document.type}:${document.id}`} label={document.name} placeholder="Đường dẫn HTTPS công khai của chứng từ" value={spec.certificates.find((cert) => cert.document_id === document.id && cert.type === document.type)?.url ?? ''} onChange={(event) => {
        const remaining = spec.certificates.filter((cert) => cert.document_id !== document.id || cert.type !== document.type);
        onChange({ ...spec, certificates: event.target.value ? [...remaining, { document_id: document.id, type: document.type, url: event.target.value }] : remaining });
      }} />)}
    </fieldset> : null}
  </div>;
}

function TikiAttributeField({ channelId, attribute, value, seed = '', coreValue, onChange }: {
  channelId: string; attribute: TikiPublicationAttribute; value: string; seed?: string;
  coreValue?: string;
  onChange: (value: string, choice?: TikiPublicationChoice) => void;
}) {
  const [query, setQuery] = useState(value || seed);
  const [choices, setChoices] = useState<TikiPublicationChoice[]>([]);
  const [error, setError] = useState(false);
  const [pending, setPending] = useState(false);
  const choiceListId = useId();
  const latest = useRef({ value, onChange });
  latest.current = { value, onChange };
  const selection = ['select', 'multiselect'].includes(attribute.input_type);
  useEffect(() => { if (seed) setQuery((current) => current || seed); }, [seed]);
  useEffect(() => { if (value) setQuery(value); }, [value]);
  useEffect(() => {
    if (!selection) return;
    const controller = new AbortController();
    setPending(true);
    const timer = window.setTimeout(() => {
      setError(false);
      void getTikiPublicationOptions(channelId, { resource: 'values', attribute_id: attribute.id, q: query.trim().slice(0, 100) }, controller.signal).then((options) => {
        if (controller.signal.aborted) return;
        const available = (options.choices ?? []).filter((choice) => choice.code === attribute.code);
        setChoices(available);
        const exact = matchingChoices(available, query);
        if (!options.has_more && query.trim() && !latest.current.value && exact.length === 1) latest.current.onChange(exact[0]!.name, exact[0]);
      }).catch(() => { if (!controller.signal.aborted) setError(true); }).finally(() => { if (!controller.signal.aborted) setPending(false); });
    }, 350);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [channelId, attribute.id, attribute.code, selection, query, seed]);
  const label = `${attribute.code === 'brand' ? 'Thương hiệu Tiki' : attribute.display_name || attribute.code}${attribute.is_required ? ' *' : ''}`;
  if (coreValue) return <Input label={label} value={coreValue} readOnly hint="Lấy từ thuộc tính sản phẩm" />;
  if (!editableInputs.has(attribute.input_type)) return <p role="status" className="text-sm text-error">{label}: loại dữ liệu này chưa được hỗ trợ. Cần hoàn tất yêu cầu của Tiki trước khi gửi.</p>;
  if (attribute.input_type === 'boolean') return <Select label={label} value={value} onChange={(event) => onChange(event.target.value)}><option value="">Chọn giá trị</option><option value="1">Có</option><option value="0">Không</option></Select>;
  if (attribute.input_type === 'textarea') return <label className="grid gap-2 text-sm font-semibold text-on-surface">{label}<textarea className="min-h-28 w-full rounded-control border border-outline-variant bg-pure-white p-3 font-normal focus:border-carbon focus:outline-none focus:ring-2 focus:ring-carbon/20" value={value} maxLength={2048} onChange={(event) => onChange(event.target.value)} /></label>;
  if (!selection) return <Input label={label} value={value} maxLength={2048} onChange={(event) => onChange(event.target.value)} />;
  if (attribute.input_type === 'select') return <div className="grid min-w-0 gap-2">
    <Input label={label} list={choiceListId} value={query} maxLength={2048} autoComplete="off" placeholder="Chọn từ danh sách Tiki" aria-busy={pending} hint={error ? 'Chưa tải được lựa chọn từ Tiki. Thử lại bằng cách nhập tên.' : pending ? 'Đang tải lựa chọn Tiki…' : query && !value ? 'Chọn một giá trị hợp lệ từ danh sách Tiki.' : undefined} onChange={(event) => {
      const next = event.target.value;
      setQuery(next);
      const matches = matchingChoices(choices, next);
      onChange(matches.length === 1 ? matches[0]!.name : '', matches.length === 1 ? matches[0] : undefined);
    }} />
    <datalist id={choiceListId}>{choices.map((choice) => <option key={choice.id} value={choice.name} />)}</datalist>
    {!value && !pending && query.trim() ? <div className="flex flex-wrap gap-2">{matchingChoices(choices, query).map((choice, _index, matches) => <Button key={choice.id} variant="secondary" onClick={() => { setQuery(choice.name); onChange(choice.name, choice); }}>Chọn {choice.name.trim()}{matches.length > 1 ? ` · ${choice.id}` : ''}</Button>)}</div> : null}
  </div>;
  const selected = attribute.input_type === 'multiselect' ? value.split(',').filter(Boolean) : [value].filter(Boolean);
  return <div className="grid min-w-0 gap-2">
    <Input label={`Tìm ${attribute.display_name || attribute.code}`} value={query} maxLength={100} onChange={(event) => setQuery(event.target.value)} />
    <Select label={label} multiple={attribute.input_type === 'multiselect'} value={attribute.input_type === 'multiselect' ? selected : value} onChange={(event) => {
      const values = Array.from(event.target.selectedOptions).map((option) => option.value).filter(Boolean);
      onChange(values.join(','), choices.find((choice) => choice.name === values[0]));
    }}>
      <option value="">Chọn giá trị từ Tiki</option>
      {selected.filter((name) => !choices.some((choice) => choice.name === name)).map((name) => <option key={name} value={name}>{name} · đã lưu</option>)}
      {choices.map((choice) => <option key={choice.id} value={choice.name}>{choice.name}</option>)}
    </Select>
    {error ? <p role="status" className="text-caption text-error">Chưa tải được lựa chọn. Thử tìm lại hoặc dùng thiết lập nâng cao.</p> : null}
  </div>;
}
