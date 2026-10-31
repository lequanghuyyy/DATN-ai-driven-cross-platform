import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  createEbayInventoryLocation,
  getEbayCategoryAspects,
  getEbayCategorySuggestions,
  getEbayCategoryTree,
  getEbayInventoryLocations,
  getEbayPolicies,
  getEbayProductJobs,
  getEbayProductState,
  getEbayStatus,
  queueEbayProductAction,
  setEbayInventoryLocationEnabled,
  type EbayCategoryAspects,
  type EbayCategorySuggestion,
  type EbayInventoryLocation,
  type EbayPolicies,
  type EbayProductAction,
  type EbayProductPublicationState,
  type EbayProductSpec,
  type EbayProductSyncJob,
  type EbayStatus,
} from '../../../api/ebay';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';
import { Input } from '../../../components/ui/Input';
import { Modal } from '../../../components/ui/Modal';
import { Select } from '../../../components/ui/Select';
import type { ProductApiDetail } from '../product.detail.api';
import { newIdempotencyKey } from '../product.write';

type Action = EbayProductAction['operation'] | 'create_location' | 'enable_location' | null;
const stateLabel: Record<string, string> = {
  not_exported: 'Chưa xuất', draft: 'Bản nháp', published: 'Đang bán', unpublished: 'Đã tạm dừng',
  sync_pending: 'Đang đồng bộ', sync_failed: 'Đồng bộ lỗi', conflict: 'Xung đột', blocked: 'Bị chặn',
  unmapped: 'Chưa mapping', verification_pending: 'Chờ xác minh', verified: 'Đã xác minh',
  pending: 'Đang chờ', processing: 'Đang chạy', retrying: 'Đang thử lại', succeeded: 'Hoàn tất', failed: 'Thất bại', superseded: 'Có phiên bản mới',
};

const currencyByMarketplace: Record<string, string> = {
  EBAY_US: 'USD', EBAY_MOTORS_US: 'USD', EBAY_CA: 'CAD', EBAY_GB: 'GBP', EBAY_AU: 'AUD',
  EBAY_DE: 'EUR', EBAY_FR: 'EUR', EBAY_IT: 'EUR', EBAY_ES: 'EUR', EBAY_NL: 'EUR', EBAY_BE: 'EUR',
  EBAY_AT: 'EUR', EBAY_IE: 'EUR', EBAY_CH: 'CHF', EBAY_HK: 'HKD', EBAY_SG: 'SGD', EBAY_MY: 'MYR',
  EBAY_PH: 'PHP', EBAY_PL: 'PLN', EBAY_TW: 'TWD',
};

export function EbayProductPanel({ product, canWrite }: { product: ProductApiDetail; canWrite: boolean }) {
  const [status, setStatus] = useState<EbayStatus | null>(null);
  const [channelId, setChannelId] = useState('');
  const [state, setState] = useState<EbayProductPublicationState | null>(null);
  const [jobs, setJobs] = useState<EbayProductSyncJob[]>([]);
  const [locations, setLocations] = useState<EbayInventoryLocation[]>([]);
  const [policies, setPolicies] = useState<EbayPolicies | null>(null);
  const [treeId, setTreeId] = useState('');
  const [categoryAspects, setCategoryAspects] = useState<EbayCategoryAspects | null>(null);
  const [suggestions, setSuggestions] = useState<EbayCategorySuggestion[]>([]);
  const [categoryQuery, setCategoryQuery] = useState(product.category || product.name);
  const [categoryId, setCategoryId] = useState('');
  const [condition, setCondition] = useState('NEW');
  const [conditionDescription, setConditionDescription] = useState('');
  const [images, setImages] = useState('');
  const [aspects, setAspects] = useState('{}');
  const [variationAspects, setVariationAspects] = useState('{}');
  const [locationKey, setLocationKey] = useState('');
  const [paymentPolicyId, setPaymentPolicyId] = useState('');
  const [fulfillmentPolicyId, setFulfillmentPolicyId] = useState('');
  const [returnPolicyId, setReturnPolicyId] = useState('');
  const [currency, setCurrency] = useState('');
  const [prices, setPrices] = useState<Record<string, string>>({});
  const [newLocation, setNewLocation] = useState({ key: '', name: '', city: '', state: '', postal: '', country: '' });
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [pending, setPending] = useState<Action>(null);

  const activeVariants = useMemo(() => product.variants.filter((variant) => variant.isActive && variant.variantIsActive && variant.sku.trim()), [product.variants]);
  const connection = status?.connections.find((item) => item.channel_id === channelId);
  const marketplace = connection?.marketplace_id ?? status?.marketplace_id ?? '';
  const expectedCurrency = currencyByMarketplace[marketplace] ?? '';

  const refresh = useCallback(async (signal?: AbortSignal) => {
    if (!channelId) return;
    setLoading(true);
    setError(null);
    try {
      const [nextState, nextJobs, nextLocations, nextPolicies, tree] = await Promise.all([
        getEbayProductState(channelId, product.id, signal), getEbayProductJobs(channelId, product.id, signal),
        getEbayInventoryLocations(channelId, signal), getEbayPolicies(channelId, signal), getEbayCategoryTree(channelId, signal),
      ]);
      if (signal?.aborted) return;
      setState(nextState); setJobs(nextJobs); setLocations(nextLocations); setPolicies(nextPolicies); setTreeId(tree.categoryTreeId);
      const saved = nextState.configuration ?? {};
      setCategoryId(saved.category_id ?? nextState.category_id ?? '');
      setCondition(saved.condition ?? 'NEW'); setConditionDescription(saved.condition_description ?? '');
      setImages((saved.image_urls ?? []).join('\n'));
      setAspects(JSON.stringify(saved.aspects ?? {}, null, 2));
      setVariationAspects(JSON.stringify(saved.variation_aspects ?? {}, null, 2));
      setLocationKey(saved.merchant_location_key ?? nextState.merchant_location_key ?? '');
      setPaymentPolicyId(saved.payment_policy_id ?? ''); setFulfillmentPolicyId(saved.fulfillment_policy_id ?? ''); setReturnPolicyId(saved.return_policy_id ?? '');
      setCurrency(saved.price_currency ?? nextState.price_currency ?? currencyByMarketplace[marketplace] ?? '');
      setPrices(saved.prices ?? {});
      setCategoryAspects(null);
    } catch (cause) {
      if (!signal?.aborted) setError(cause instanceof Error ? cause.message : 'Không tải được trạng thái sản phẩm eBay.');
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, [channelId, marketplace, product.id]);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true); setError(null); setState(null); setJobs([]); setNotice(null);
    void getEbayStatus(controller.signal).then((next) => {
      if (controller.signal.aborted) return;
      setStatus(next);
      const available = next.connections.filter((item) => item.connection_status === 'connected');
      setChannelId((current) => current && available.some((item) => item.channel_id === current) ? current : available[0]?.channel_id ?? '');
    }).catch((cause) => {
      if (!controller.signal.aborted) { setError(cause instanceof Error ? cause.message : 'Không đọc được kết nối eBay.'); setLoading(false); }
    });
    return () => controller.abort();
  }, [product.id, product.productVersion]);

  useEffect(() => {
    if (!channelId) { setLoading(false); return; }
    const controller = new AbortController();
    void refresh(controller.signal);
    return () => controller.abort();
  }, [channelId, product.productVersion, refresh]);

  useEffect(() => {
    if (!channelId || !treeId || !categoryId) { setCategoryAspects(null); return; }
    const controller = new AbortController();
    void getEbayCategoryAspects(channelId, treeId, categoryId, controller.signal).then(setCategoryAspects).catch(() => {
      if (!controller.signal.aborted) setCategoryAspects(null);
    });
    return () => controller.abort();
  }, [channelId, treeId, categoryId]);

  const featureReady = canWrite && Boolean(status?.enabled && status.product_publish_enabled && state?.product_publish_enabled && connection?.connection_status === 'connected') && !loading && !busy;
  const mapped = state?.mapping_state === 'verified';
  const location = locations.find((item) => item.merchantLocationKey === locationKey);
  const formSpec = (): EbayProductSpec => {
    const parsedAspects = JSON.parse(aspects) as Record<string, string[]>;
    const parsedVariationAspects = JSON.parse(variationAspects) as Record<string, 'color' | 'size'>;
    return {
      category_id: categoryId.trim(), condition, condition_description: conditionDescription.trim(),
      aspects: parsedAspects, variation_aspects: parsedVariationAspects,
      image_urls: images.split(/\r?\n/).map((line) => line.trim()).filter(Boolean), merchant_location_key: locationKey,
      payment_policy_id: paymentPolicyId, fulfillment_policy_id: fulfillmentPolicyId, return_policy_id: returnPolicyId,
      price_currency: currency, prices: Object.fromEntries(activeVariants.map((variant) => [variant.sku, (prices[variant.sku] ?? '').trim()])),
    };
  };
  const catalogReady = (() => {
    if (!activeVariants.length || !expectedCurrency || currency !== expectedCurrency || !categoryId || !location || location.merchantLocationStatus !== 'ENABLED' ||
      !paymentPolicyId || !fulfillmentPolicyId || !returnPolicyId) return false;
    const imageList = images.split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
    if (!imageList.length || imageList.some((image) => !/^https:\/\//i.test(image))) return false;
    if (activeVariants.some((variant) => !/^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,3})?$/.test((prices[variant.sku] ?? '').trim()) || Number(prices[variant.sku]) <= 0)) return false;
    try {
      const parsed = JSON.parse(aspects) as Record<string, string[]>;
      const variations = JSON.parse(variationAspects) as Record<string, string>;
      if (activeVariants.length > 1 && (!Object.keys(variations).length || Object.values(variations).some((source) => source !== 'color' && source !== 'size'))) return false;
      return Object.values(parsed).every((values) => Array.isArray(values) && values.length > 0);
    } catch { return false; }
  })();
  const canDraft = featureReady && catalogReady && state?.publication_state !== 'published';
  const canSync = featureReady && catalogReady && Boolean(mapped) && ['draft', 'published', 'unpublished'].includes(state?.publication_state ?? '');
  const canPriceSync = featureReady && Boolean(mapped) && ['draft', 'published', 'unpublished'].includes(state?.publication_state ?? '') && expectedCurrency === currency && activeVariants.length > 0 && activeVariants.every((variant) => Number(prices[variant.sku]) > 0);
  const canPublish = featureReady && mapped && product.status === 'active' && ['draft', 'unpublished'].includes(state?.publication_state ?? '');
  const canWithdraw = featureReady && mapped && state?.publication_state === 'published';

  const findCategories = async () => {
    if (!channelId || !treeId || !categoryQuery.trim()) return;
    setError(null);
    try { setSuggestions(await getEbayCategorySuggestions(channelId, treeId, categoryQuery.trim())); }
    catch (cause) { setError(cause instanceof Error ? cause.message : 'Không tìm được category eBay.'); }
  };

  const execute = async () => {
    if (!pending || !channelId || busy) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      if (pending === 'create_location') {
        const created = await createEbayInventoryLocation(channelId, {
          merchant_location_key: newLocation.key, name: newLocation.name, city: newLocation.city, state_or_province: newLocation.state,
          postal_code: newLocation.postal, country: newLocation.country.toUpperCase(), confirm: true,
        });
        setNotice(created.reconciled ? 'Đã đọc lại và xác nhận location đã tồn tại trên eBay.' : 'Đã tạo và đọc lại inventory location trên eBay.');
        setLocationKey(created.location.merchantLocationKey);
        setPending(null); await refresh(); return;
      }
      if (pending === 'enable_location') {
        if (!locationKey) throw new Error('Chọn inventory location cần bật.');
        await setEbayInventoryLocationEnabled(channelId, locationKey, true);
        setNotice('Đã bật và đọc lại inventory location.'); setPending(null); await refresh(); return;
      }
      const spec = pending === 'publish' || pending === 'withdraw' ? undefined
        : pending === 'price_sync' ? { price_currency: currency, prices: formSpec().prices }
          : formSpec();
      const input: EbayProductAction = { operation: pending, expected_product_version: product.productVersion, confirm: true, ...(spec ? { spec } : {}) };
      const queued = await queueEbayProductAction(channelId, product.id, input, newIdempotencyKey(`ebay-product-${pending}`));
      setNotice(`Đã xếp ${queued.operation} cho Core v${queued.product_version}. Worker sẽ đọc lại trạng thái eBay trước khi báo hoàn tất.`);
      setPending(null); await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Không thể xếp thao tác eBay.');
    } finally { setBusy(false); }
  };

  const latest = jobs[0];
  const actionTitle = pending === 'create_location' ? 'Tạo inventory location trên eBay?'
    : pending === 'enable_location' ? 'Bật inventory location?'
      : pending === 'draft' ? 'Tạo hoặc cập nhật bản nháp eBay?'
        : pending === 'sync' ? 'Đồng bộ catalogue eBay?'
          : pending === 'price_sync' ? `Cập nhật giá bằng ${currency}?`
            : pending === 'publish' ? 'Đăng sản phẩm lên eBay?'
              : 'Tạm dừng listing eBay?';

  return <Card className="grid gap-4 p-5" aria-label="eBay product lifecycle">
    <header className="flex flex-wrap items-start justify-between gap-3">
      <div><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">eBay · Sandbox</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Listing và giá theo marketplace</h2><p className="mt-1 max-w-3xl text-sm leading-6 text-graphite">Giá eBay được nhập riêng bằng tiền tệ marketplace. Draft bắt đầu với tồn bằng 0; đồng bộ catalogue và giá không phát sinh nghiệp vụ nhập kho.</p></div>
      <Button variant="secondary" size="sm" loading={loading} disabled={!channelId || busy} onClick={() => void refresh()}>Làm mới</Button>
    </header>
    {status?.connections.length ? <Select label="Tài khoản và marketplace" value={channelId} onChange={(event) => setChannelId(event.target.value)}>
      {status.connections.map((item) => <option key={item.channel_id} value={item.channel_id}>{item.seller_username || item.display_name || item.seller_user_id} · {item.marketplace_id} · {item.connection_status}</option>)}
    </Select> : <p className="rounded-control bg-surface-container-low p-3 text-sm text-graphite">Chưa kết nối eBay Sandbox. Kết nối tài khoản trong trang Kênh bán trước khi tạo listing.</p>}
    {error ? <p role="alert" className="rounded-control border border-error/40 bg-error/5 p-3 text-sm text-error">{error}</p> : null}
    {notice ? <p role="status" className="rounded-control bg-emerald-50 p-3 text-sm text-emerald-800">{notice}</p> : null}
    {state ? <dl className="grid gap-3 rounded-control border border-outline-variant/50 p-3 sm:grid-cols-2 xl:grid-cols-4">
      <Fact label="Marketplace" value={marketplace || '—'} /><Fact label="Publication" value={label(state.publication_state)} /><Fact label="Mapping" value={label(state.mapping_state)} /><Fact label="Catalog sync" value={label(state.catalog_sync_state)} />
      <Fact label="Listing ID" value={state.remote_listing_id || 'Chưa có'} mono /><Fact label="Phiên bản Core" value={String(state.product_version)} /><Fact label="Tiền tệ eBay" value={state.price_currency || currency || 'Chưa chọn'} /><Fact label="Feature flag" value={state.product_publish_enabled ? 'Product write bật' : 'Product write tắt'} />
    </dl> : null}
    {state?.last_error_code ? <p className="text-xs text-error">Mã lỗi gần nhất: <code>{state.last_error_code}</code></p> : null}

    {channelId ? <div className="grid gap-5 border-t border-outline-variant/50 pt-4">
      <section className="grid gap-3">
        <div><h3 className="text-sm font-semibold text-on-surface">Thông tin listing</h3><p className="mt-1 text-xs leading-5 text-graphite">Tên và mô tả lấy từ Core. Chọn category từ Taxonomy eBay và dùng URL ảnh HTTPS công khai.</p></div>
        <div className="grid gap-3 md:grid-cols-[minmax(0,1fr)_auto] md:items-end"><Input label="Tìm category" value={categoryQuery} onChange={(event) => setCategoryQuery(event.target.value)} /><Button size="sm" variant="secondary" disabled={!treeId || !categoryQuery.trim() || busy} onClick={() => void findCategories()}>Tìm trên eBay</Button></div>
        {suggestions.length ? <ul className="grid gap-2 sm:grid-cols-2">{suggestions.slice(0, 8).map((item) => <li key={item.category.categoryId}><button type="button" onClick={() => { setCategoryId(item.category.categoryId); setSuggestions([]); }} className="min-h-11 w-full rounded-control border border-outline-variant/60 px-3 py-2 text-left text-sm hover:border-carbon focus-visible:outline focus-visible:outline-2 focus-visible:outline-focus"><strong>{item.category.categoryName}</strong><span className="ml-2 text-xs text-graphite">{item.category.categoryId}</span></button></li>)}</ul> : null}
        <Input label="Category ID đã chọn" value={categoryId} onChange={(event) => setCategoryId(event.target.value)} hint={categoryAspects ? `${categoryAspects.aspects.filter((item) => item.aspectConstraint?.aspectRequired).length} thuộc tính bắt buộc từ eBay Taxonomy.` : 'Category ID phải thuộc cây Taxonomy của marketplace đã chọn.'} />
        {categoryAspects?.aspects.filter((item) => item.aspectConstraint?.aspectRequired).map((aspect) => <p key={aspect.localizedAspectName} className="text-xs text-graphite">Bắt buộc: <strong>{aspect.localizedAspectName}</strong>{aspect.aspectValues?.length ? ` · ${aspect.aspectValues.slice(0, 8).map((item) => item.localizedValue).join(', ')}` : ''}</p>)}
        <Select label="Tình trạng" value={condition} onChange={(event) => setCondition(event.target.value)}><option value="NEW">Mới</option><option value="LIKE_NEW">Gần như mới</option><option value="USED_EXCELLENT">Đã dùng · rất tốt</option><option value="USED_VERY_GOOD">Đã dùng · tốt</option><option value="USED_GOOD">Đã dùng · khá</option><option value="USED_ACCEPTABLE">Đã dùng · chấp nhận được</option><option value="FOR_PARTS_OR_NOT_WORKING">Hỏng / lấy linh kiện</option></Select>
        {condition !== 'NEW' ? <Input label="Mô tả tình trạng" value={conditionDescription} onChange={(event) => setConditionDescription(event.target.value)} /> : null}
        <label className="grid gap-2 text-sm font-semibold text-on-surface">URL ảnh HTTPS, mỗi dòng một URL<textarea value={images} onChange={(event) => setImages(event.target.value)} rows={3} className="min-h-24 w-full rounded-control border border-outline-variant bg-pure-white p-3 text-sm font-normal focus:border-carbon focus:outline-none focus:ring-2 focus:ring-carbon/20" placeholder="https://…" /></label>
        <div className="grid gap-3 md:grid-cols-2"><JsonField label="Thuộc tính eBay (JSON)" value={aspects} onChange={setAspects} hint='Ví dụ: {"Brand":["OctoFlow"],"Material":["Cotton"]}' /><JsonField label="Thuộc tính biến thể (JSON)" value={variationAspects} onChange={setVariationAspects} hint='Ví dụ: {"Color":"color","Size":"size"}' /></div>
      </section>

      <section className="grid gap-3 border-t border-outline-variant/50 pt-4">
        <div><h3 className="text-sm font-semibold text-on-surface">Địa điểm gửi và business policies</h3><p className="mt-1 text-xs leading-5 text-graphite">OctoFlow đọc policy từ eBay; nếu thiếu policy, hãy tạo policy trên tài khoản eBay rồi tải lại.</p></div>
        <Select label="Inventory location đang bật" value={locationKey} onChange={(event) => setLocationKey(event.target.value)}><option value="">Chọn location</option>{locations.map((item) => <option key={item.merchantLocationKey} value={item.merchantLocationKey} disabled={item.merchantLocationStatus !== 'ENABLED'}>{item.name} · {item.merchantLocationKey} · {item.merchantLocationStatus ?? '—'}</option>)}</Select>
        {location && location.merchantLocationStatus !== 'ENABLED' ? <Button size="sm" variant="secondary" disabled={!featureReady} onClick={() => setPending('enable_location')}>Bật location đã chọn</Button> : null}
        <div className="grid gap-3 md:grid-cols-3">
          <PolicySelect label="Payment policy" items={policies?.payment_policies ?? []} value={paymentPolicyId} onChange={setPaymentPolicyId} id="paymentPolicyId" />
          <PolicySelect label="Fulfillment policy" items={policies?.fulfillment_policies ?? []} value={fulfillmentPolicyId} onChange={setFulfillmentPolicyId} id="fulfillmentPolicyId" />
          <PolicySelect label="Return policy" items={policies?.return_policies ?? []} value={returnPolicyId} onChange={setReturnPolicyId} id="returnPolicyId" />
        </div>
        <details className="rounded-control border border-outline-variant/50 p-3"><summary className="cursor-pointer text-sm font-semibold text-on-surface">Tạo location mới trên eBay</summary><div className="mt-3 grid gap-3 sm:grid-cols-2">
          <Input label="Merchant location key" value={newLocation.key} onChange={(event) => setNewLocation({ ...newLocation, key: event.target.value })} />
          <Input label="Tên location" value={newLocation.name} onChange={(event) => setNewLocation({ ...newLocation, name: event.target.value })} />
          <Input label="Thành phố" value={newLocation.city} onChange={(event) => setNewLocation({ ...newLocation, city: event.target.value })} />
          <Input label="Tỉnh / bang" value={newLocation.state} onChange={(event) => setNewLocation({ ...newLocation, state: event.target.value })} />
          <Input label="Mã bưu chính" value={newLocation.postal} onChange={(event) => setNewLocation({ ...newLocation, postal: event.target.value })} />
          <Input label="Quốc gia ISO-2" value={newLocation.country} onChange={(event) => setNewLocation({ ...newLocation, country: event.target.value })} maxLength={2} />
          <Button size="sm" variant="secondary" disabled={!featureReady || !newLocation.key || !newLocation.name || !newLocation.city || !newLocation.postal || newLocation.country.length !== 2} onClick={() => setPending('create_location')}>Tạo location</Button>
        </div></details>
      </section>

      <section className="grid gap-3 border-t border-outline-variant/50 pt-4">
        <div><h3 className="text-sm font-semibold text-on-surface">Giá theo SKU</h3><p className="mt-1 text-xs leading-5 text-graphite">Giá eBay là dữ liệu riêng. Không chuyển đổi giá VND từ Core; điền trực tiếp bằng {expectedCurrency || 'tiền tệ marketplace'}.</p></div>
        <Select label="Currency marketplace" value={currency} onChange={(event) => setCurrency(event.target.value)}><option value="">Chọn currency</option>{expectedCurrency ? <option value={expectedCurrency}>{expectedCurrency}</option> : null}</Select>
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">{activeVariants.map((variant) => <Input key={variant.id} label={`${variant.sku}${variant.color || variant.size ? ` · ${[variant.color, variant.size].filter(Boolean).join(' / ')}` : ''} · ${currency || '—'}`} type="number" min="0.01" step="0.01" value={prices[variant.sku] ?? ''} onChange={(event) => setPrices((current) => ({ ...current, [variant.sku]: event.target.value }))} />)}</div>
      </section>
    </div> : null}

    {latest ? <section className="grid gap-2 rounded-control bg-surface-container-low p-3"><div className="flex flex-wrap items-center gap-2"><strong className="text-sm text-on-surface">{latest.operation} · Core v{latest.product_version}</strong><StatusBadge tone={tone(latest.state)}>{label(latest.state)}</StatusBadge></div><p className="text-xs text-graphite">Lần thử {latest.attempt_count} · {formatDate(latest.updated_at)}</p>{latest.safe_error_code ? <p className="text-xs text-error">Mã xử lý: <code>{latest.safe_error_code}</code></p> : null}{['conflict', 'blocked'].includes(latest.state) ? <p className="text-xs leading-5 text-graphite">Thao tác không tự retry vì remote write có thể đã xảy ra. Đọc lại listing trên eBay và xử lý xung đột trước khi xếp hành động mới.</p> : null}</section> : null}
    {jobs.length > 1 ? <details className="text-xs text-graphite"><summary className="cursor-pointer font-semibold">Lịch sử tác vụ ({jobs.length})</summary><ul className="mt-2 grid gap-2">{jobs.slice(1).map((job) => <li key={job.id} className="flex flex-wrap items-center gap-2"><code>{job.operation}</code><span>v{job.product_version}</span><StatusBadge tone={tone(job.state)}>{label(job.state)}</StatusBadge>{job.safe_error_code ? <code>{job.safe_error_code}</code> : null}</li>)}</ul></details> : null}
    {!status?.product_publish_enabled ? <p className="text-xs leading-5 text-graphite">Product write đang tắt trong backend. Kết nối Sandbox có thể xem dữ liệu; các nút ghi chỉ bật khi admin cấu hình feature flag.</p> : null}
    <div className="flex flex-wrap gap-2 border-t border-outline-variant/50 pt-4">
      <Button size="sm" disabled={!canDraft} onClick={() => setPending('draft')}>Tạo / cập nhật bản nháp</Button>
      <Button size="sm" variant="secondary" disabled={!canSync} onClick={() => setPending('sync')}>Đồng bộ catalogue</Button>
      <Button size="sm" variant="secondary" disabled={!canPriceSync} onClick={() => setPending('price_sync')}>Đồng bộ giá</Button>
      <Button size="sm" variant="secondary" disabled={!canPublish} onClick={() => setPending('publish')}>Đăng bán</Button>
      {state?.publication_state === 'published' ? <Button size="sm" variant="danger" disabled={!canWithdraw} onClick={() => setPending('withdraw')}>Tạm dừng listing</Button> : null}
    </div>
    {!catalogReady ? <p className="text-xs leading-5 text-graphite">Để tạo draft hoặc cập nhật catalogue, cần category, ảnh HTTPS công khai, location bật, ba policy, currency hợp lệ và giá dương cho mọi SKU hoạt động.</p> : null}

    <Modal open={pending !== null} onClose={() => { if (!busy) setPending(null); }} title={actionTitle} description="Thao tác sẽ được lưu thành job có version và idempotency key. eBay write chỉ chạy trong Sandbox khi cờ backend bật." footer={<><Button variant="ghost" disabled={busy} onClick={() => setPending(null)}>Hủy</Button><Button loading={busy} variant={pending === 'withdraw' ? 'danger' : 'primary'} onClick={() => void execute()}>Xác nhận</Button></>}>
      <div className="grid gap-2 text-sm leading-6 text-graphite">
        {pending === 'draft' ? <p>OctoFlow sẽ ghi Inventory Item, group/Offer nếu cần, rồi xác minh bằng readback. Inventory Item và Offer mới bắt đầu với quantity bằng 0.</p> : null}
        {pending === 'sync' ? <p>Chỉ catalogue, thuộc tính và giá eBay sẽ được cập nhật. Quantity hiện tại trên eBay được giữ nguyên.</p> : null}
        {pending === 'price_sync' ? <p>Giá mới được gửi bằng {currency}; tồn kho và catalogue không thay đổi. Giá chỉ được ghi nhận hoàn tất sau khi đọc lại đúng giá và currency.</p> : null}
        {pending === 'publish' ? <p>Chỉ đăng khi Core product đang hoạt động, mọi variant đã mapping và business policies/location hợp lệ.</p> : null}
        {pending === 'withdraw' ? <p>Listing sẽ bị rút khỏi bán trên eBay. OctoFlow sẽ đọc lại từng Offer trước khi cập nhật trạng thái.</p> : null}
        {pending === 'create_location' ? <p>Địa chỉ xác nhận sẽ được tạo ở tài khoản eBay Sandbox và được đọc lại theo merchant key.</p> : null}
        {pending === 'enable_location' ? <p>Location được bật trong tài khoản eBay Sandbox để có thể dùng cho offer.</p> : null}
        {pending === 'price_sync' ? <div className="grid gap-1 rounded-control bg-surface-container-low p-3"><strong>{activeVariants.length} SKU · {currency}</strong>{activeVariants.map((variant) => <span key={variant.id} className="flex justify-between gap-4"><code>{variant.sku}</code><strong>{prices[variant.sku] || '—'}</strong></span>)}</div> : null}
      </div>
    </Modal>
  </Card>;
}

function PolicySelect({ label: title, items, value, onChange, id }: { label: string; items: Array<{ name: string; paymentPolicyId?: string; fulfillmentPolicyId?: string; returnPolicyId?: string }>; value: string; onChange: (value: string) => void; id: 'paymentPolicyId' | 'fulfillmentPolicyId' | 'returnPolicyId' }) {
  return <Select label={title} value={value} onChange={(event) => onChange(event.target.value)}><option value="">Chọn policy</option>{items.map((item) => {
    const key = item[id]; return key ? <option key={key} value={key}>{item.name} · {key}</option> : null;
  })}</Select>;
}

function JsonField({ label: title, value, onChange, hint }: { label: string; value: string; onChange: (value: string) => void; hint: string }) {
  return <label className="grid gap-2 text-sm font-semibold text-on-surface">{title}<textarea value={value} onChange={(event) => onChange(event.target.value)} rows={4} aria-label={title} className="min-h-28 w-full rounded-control border border-outline-variant bg-pure-white p-3 font-mono text-xs font-normal focus:border-carbon focus:outline-none focus:ring-2 focus:ring-carbon/20" /><span className="text-xs font-normal leading-5 text-graphite">{hint}</span></label>;
}

function Fact({ label: title, value, mono = false }: { label: string; value: string; mono?: boolean }) {
  return <div className="min-w-0"><dt className="text-[11px] uppercase tracking-wide text-graphite">{title}</dt><dd className={`mt-1 break-all text-sm font-semibold text-on-surface${mono ? ' font-mono' : ''}`}>{value}</dd></div>;
}

function label(value: string): string { return stateLabel[value] ?? value; }
function tone(value: string): 'neutral' | 'success' | 'warning' | 'danger' {
  if (['published', 'draft', 'verified', 'succeeded'].includes(value)) return 'success';
  if (['sync_pending', 'pending', 'processing', 'retrying', 'verification_pending'].includes(value)) return 'warning';
  if (['conflict', 'blocked', 'failed', 'sync_failed'].includes(value)) return 'danger';
  return 'neutral';
}
function formatDate(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' });
}
