import { useEffect, useId, useRef, useState } from 'react';
import { getProduct, type ProductDetail } from '../../../api/products';
import { getTikiPublicationOptions, type TikiPublicationAttribute, type TikiPublicationChoice, type TikiPublicationOptions, type TikiPublicationSpec } from '../../../api/tiki';
import { ErrorState } from '../../../components/common/ScreenState';
import { Button } from '../../../components/ui/Button';
import { Input } from '../../../components/ui/Input';
import { Select } from '../../../components/ui/Select';
import { ApiRequestError } from '../../../core/api-error';
import { noExpiryAttribute, requiredTikiAttribute, tikiManagedAttributes, tikiOEMBrand } from './tiki-publication-defaults';

const coreFields = new Set(['name', 'description', 'sku', 'image', 'price']);
const measurementCodes = new Set(['product_height', 'product_length', 'product_width', 'product_weight_kg']);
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
      if (attribute.code === 'is_warranty_applied' && attribute.input_type === 'boolean' && !(attribute.code in attrs)) {
        attrs[attribute.code] = ''; changed = true;
      }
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
    const brandReady = spec.brand_id === tikiOEMBrand.id && spec.attributes.brand === tikiOEMBrand.name && Boolean(brandInfo?.is_active && brandInfo.is_document_required === false && sameName(brandInfo.name, tikiOEMBrand.name));
    const documentsReady = documents && ['verified', 'permission_denied'].includes(documents.documents_status ?? '') && (documents.documents ?? []).every((doc) => spec.certificates.some((cert) => cert.document_id === doc.id && cert.type === doc.type && cert.url.trim().startsWith('https://')));
    const attributesReady = metadata?.attributes?.every((field) => {
      if (!requiredTikiAttribute(field) || tikiManagedAttributes.has(field.code) || noExpiryAttribute(field)) return true;
      const value = spec.attributes[field.code] ?? '';
      return field.input_type === 'boolean' ? value === '0' || value === '1' : Boolean(value.trim());
    }) ?? Boolean(metadata);
    onDocumentsReadyChange?.(connected && deliveryReady && Boolean(metadata && spec.category_id && documentsReady && brandReady && attributesReady) && !documentsError && !brandError);
  }, [connected, deliveryReady, spec.category_id, spec.brand_id, spec.attributes, spec.certificates, brandInfo, metadata, documents, documentsError, brandError, onDocumentsReadyChange]);

  const fields = (metadata?.attributes ?? []).filter((field) => !tikiManagedAttributes.has(field.code) && !noExpiryAttribute(field));
  const measurements = measurementsFromCore(core);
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
      <Input label="Tìm danh mục Tiki" value={query} maxLength={100} onChange={(event) => setQuery(event.target.value)} placeholder="Nhập tên danh mục" />
      <Select label="Danh mục Tiki" value={spec.category_id} onChange={(event) => onChange({ ...spec, category_id: event.target.value, attributes: {}, brand_id: '', certificates: [] })}>
        <option value="">{searching ? 'Đang tìm danh mục…' : 'Chọn danh mục phù hợp'}</option>
        {metadata && spec.category_id && !categories.some((choice) => choice.id === spec.category_id) ? <option value={spec.category_id}>{metadata.category_name}</option> : null}
        {categories.map((choice) => <option key={choice.id} value={choice.id}>{choice.name}</option>)}
      </Select>
      {fields.filter(requiredTikiAttribute).map((field) => <TikiAttributeField key={`${spec.category_id}:${field.id}`} channelId={channelId} attribute={field} value={spec.attributes[field.code] ?? ''} coreValue={measurements[field.code]} onChange={(value) => setAttribute(field, value)} />)}
    </fieldset>
    {categoryRejected ? <p role="status" className="text-sm text-error">Danh mục đã lưu chưa mở cho tài khoản cá nhân. Hãy tìm và chọn lại danh mục phù hợp.</p> : null}
    {attributesError ? <ErrorState error={attributesError} retry={() => setAttributesRevision((value) => value + 1)} /> : null}
    {connected && spec.category_id && !metadata && !attributesError && !categoryRejected ? <p role="status" className="text-sm text-graphite">Đang tải yêu cầu của danh mục Tiki…</p> : null}
    {brandError ? <ErrorState error={brandError} retry={() => setDocumentsRevision((value) => value + 1)} /> : null}
    {brandInfo && !brandInfo.is_active ? <p role="alert" className="text-sm text-error">Thương hiệu OEM đang ngừng hoạt động trên Tiki. Chưa thể gửi sản phẩm.</p> : null}
    {brandInfo?.is_document_required ? <p role="alert" className="text-sm text-error">Tiki hiện yêu cầu chứng từ cho OEM. Chưa thể gửi sản phẩm kiểm thử.</p> : null}
    {brandInfo && (!brandInfo.is_active || brandInfo.is_document_required) ? <Button variant="secondary" className="justify-self-start" disabled={disabled || !connected} onClick={() => setDocumentsRevision((value) => value + 1)}>Kiểm tra lại OEM</Button> : null}
    {documentsError ? <div className="grid gap-2"><p className="text-sm text-graphite">Chưa xác minh được yêu cầu chứng từ của Tiki; dữ liệu danh mục và thuộc tính vẫn được giữ.</p><ErrorState error={documentsError} retry={() => setDocumentsRevision((value) => value + 1)} /></div> : null}
    {documents?.documents_status === 'permission_denied' ? <div role="status" className="grid gap-2 rounded-control border border-outline-variant bg-surface-container-low p-3 text-sm text-on-surface"><p>Tiki chưa cho phép tra cứu danh sách chứng từ chi tiết. Cần hoàn tất các chứng từ đã biết trước khi gửi bản nháp; Tiki có thể yêu cầu bổ sung khi xét duyệt.</p><Button variant="secondary" className="justify-self-start" onClick={() => setDocumentsRevision((value) => value + 1)}>Tải lại yêu cầu chứng từ</Button></div> : null}
    {documents && documents.documents_status !== 'permission_denied' ? <fieldset disabled={disabled || !connected} className="grid min-w-0 gap-3">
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
  const latest = useRef({ value, onChange });
  latest.current = { value, onChange };
  const selection = ['select', 'multiselect'].includes(attribute.input_type);
  useEffect(() => { if (value) setQuery(value); }, [value]);
  useEffect(() => {
    if (!selection) return;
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
        if (!options.has_more && query.trim() && !latest.current.value && exact.length === 1) latest.current.onChange(exact[0]!.name);
      }).catch(() => { if (!controller.signal.aborted) setError(true); }).finally(() => { if (!controller.signal.aborted) setPending(false); });
    }, 350);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [channelId, attribute.id, attribute.code, selection, query]);
  const suggestions = matchingChoices(choices, query);
  const label = `${attribute.display_name || attribute.code}${requiredTikiAttribute(attribute) ? ' *' : ''}`;
  if (coreValue) return <Input label={label} value={coreValue} readOnly hint="Lấy từ thuộc tính sản phẩm" />;
  if (!editableInputs.has(attribute.input_type)) return <p role="status" className="text-sm text-error">{label}: loại dữ liệu này chưa được hỗ trợ. Cần hoàn tất yêu cầu của Tiki trước khi gửi.</p>;
  if (attribute.input_type === 'boolean') return <Select label={label} value={value} required={requiredTikiAttribute(attribute)} hint={attribute.code === 'is_warranty_applied' ? 'Chọn Có hoặc Không. Nếu sản phẩm không áp dụng bảo hành, chọn Không.' : undefined} onChange={(event) => onChange(event.target.value)}><option value="">Chọn Có hoặc Không</option><option value="1">Có</option><option value="0">Không</option></Select>;
  if (attribute.input_type === 'textarea') return <label className="grid gap-2 text-sm font-semibold text-on-surface">{label}<textarea className="min-h-28 w-full rounded-control border border-outline-variant bg-pure-white p-3 font-normal focus:border-carbon focus:outline-none focus:ring-2 focus:ring-carbon/20" value={value} maxLength={2048} onChange={(event) => onChange(event.target.value)} /></label>;
  if (!selection) return <Input label={label} value={value} maxLength={2048} onChange={(event) => onChange(event.target.value)} />;
  if (attribute.input_type === 'select') return <div className="grid min-w-0 gap-2">
    <Input label={label} list={choiceListId} value={query} maxLength={2048} autoComplete="off" placeholder="Chọn từ danh sách Tiki" aria-busy={pending} hint={error ? 'Chưa tải được lựa chọn từ Tiki. Thử lại bằng cách nhập tên.' : pending ? 'Đang tải lựa chọn Tiki…' : query && !value ? 'Chọn một giá trị hợp lệ từ danh sách Tiki.' : undefined} onChange={(event) => {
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
    <Input label={`Tìm ${attribute.display_name || attribute.code}`} value={query} maxLength={100} onChange={(event) => setQuery(event.target.value)} />
    <Select label={label} multiple={attribute.input_type === 'multiselect'} value={attribute.input_type === 'multiselect' ? selected : value} onChange={(event) => {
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
