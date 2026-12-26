import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { navigate } from '../../app/routes';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { useSuccessToast } from '../../components/ui/SuccessToast';
import { PortalVisibilityProvider } from '../../components/ui/PortalVisibilityContext';
import { getProduct as getProductFromApi, listProductPublications, type ProductDetail } from '../../api/products';
import { getProduct, type DemoMode } from '../../mocks/mock-api';
import { useApiPage } from '../shared/useApiPage';
import { useSystemSnapshot } from '../shared/useSystemSnapshot';
import { useChannelChanges } from '../shared/useChannelChanges';
import { useRealtimeRefresh } from '../realtime/RealtimeProvider';
import { toProductApiDetail, type ProductApiDetail } from './product.detail.api';
import type { ProductCatalogItem } from './product.types';
import { ChannelMappingPreview } from './components/ChannelMappingPreview';
import { ProductApiDetailView } from './components/ProductApiDetailView';
import { ProductDetailHeader } from './components/ProductDetailHeader';
import { ProductDetailTabs, type ProductDetailTab } from './components/ProductDetailTabs';
import { Tabs, type TabItem } from '../../components/ui/Tabs';
import { ProductImportPanel } from './components/ProductImportPanel';
import { AddProductVariantPanel } from './components/AddProductVariantPanel';
import { ProductLifecycle } from './components/ProductLifecycle';
import { VariantEditor } from './components/VariantEditor';
import { ProductSummaryGrid } from './components/ProductSummaryGrid';
import { VariantMatrix } from './components/VariantMatrix';
import { ProductCatalogEditor } from './components/ProductCatalogEditor';
import { ProductPriceEditor } from './components/ProductPriceEditor';
import { ProductSetupPanel } from './components/ProductSetupPanel';
import { ProductMediaManager } from './components/ProductMediaManager';
import { ProductChannelHistory } from './components/ProductChannelHistory';
import { ProductPublicationSettings } from './components/PublicationSettings';
import { PublicationStockNotice } from './components/PublicationStockNotice';
import { ProductPublicationPanel } from './components/ProductPublicationPanel';
import { LazadaProductDetailPanel } from './components/LazadaProductDetailPanel';
import { WooCommerceProductPanel } from './components/WooCommerceProductPanel';
import { EbayProductPanel } from './components/EbayProductPanel';
import { ChannelPriceManager } from './components/ChannelPriceManager';
import { TikiProductPanel } from './components/TikiProductPanel';
import { ProductAllocationPanel } from '../inventory/components/ProductAllocationPanel';

type ApiProductTab = 'product' | 'operations';
const apiProductTabs: readonly TabItem<ApiProductTab>[] = [
  { value: 'product', label: 'Thông tin sản phẩm' },
  { value: 'operations', label: 'Kênh bán & quản lý' },
];

type OperationTab = 'prices' | 'presence' | 'history' | 'allocation' | 'catalog';
const operationTabs: readonly TabItem<OperationTab>[] = [
  { value: 'prices', label: 'Giá' },
  { value: 'presence', label: 'Hiện diện trên kênh' },
  { value: 'history', label: 'Lịch sử' },
  { value: 'allocation', label: 'Phân bổ tồn' },
  { value: 'catalog', label: 'Vòng đời & danh mục' },
];

function readInitialView(): { tab: ApiProductTab; operation: OperationTab; channel: string | null } {
  const params = new URLSearchParams(window.location.search);
  if (params.get('allocation') === '1') return { tab: 'operations', operation: 'allocation', channel: null };
  const channel = params.get('channel');
  if (channel) return { tab: 'operations', operation: 'presence', channel };
  return { tab: params.get('tab') === 'operations' ? 'operations' : 'product', operation: 'prices', channel: null };
}

export function ProductDetailPage({ id, mode, canManageCatalog = false }: { id: string; mode: DemoMode; canManageCatalog?: boolean }) {
  const { showSuccess, successToast } = useSuccessToast();
  const loadFixture = useMemo(() => getProduct, []);
  const page = useApiPage<ProductApiDetail, ReturnType<typeof getProduct> extends Promise<infer T> ? NonNullable<T> : never>(
    async (_cursor, signal) => {
      const detail: ProductDetail = await getProductFromApi(id, signal);
      return { items: [toProductApiDetail(detail)], nextCursor: null };
    },
    (currentMode) => loadFixture(id, currentMode).then((product) => (product ? [product] : [])),
    mode,
    50,
     { requestKey: id, fallbackOnError: false, getRowKey: (row) => row.id, pendingUntilResolved: true },
  );
  const [activeTab, setActiveTab] = useState<ProductDetailTab>('variants');
  const [initial] = useState(readInitialView);
  const [activeApiTab, setActiveApiTab] = useState<ApiProductTab>(initial.tab);
  const [visitedApiTabs, setVisitedApiTabs] = useState<ApiProductTab[]>([initial.tab]);
  const selectApiTab = (tab: ApiProductTab) => {
    setActiveApiTab(tab);
    setVisitedApiTabs((current) => current.includes(tab) ? current : [...current, tab]);
  };
  const [operationTab, setOperationTab] = useState<OperationTab>(initial.operation);
  const [visitedOperationTabs, setVisitedOperationTabs] = useState<OperationTab[]>([initial.operation]);
  const selectOperationTab = (tab: OperationTab) => {
    setOperationTab(tab);
    setVisitedOperationTabs((current) => current.includes(tab) ? current : [...current, tab]);
  };
  const [historyChannel, setHistoryChannel] = useState('');
  const openHistory = (channel: string) => {
    setHistoryChannel(channel);
    selectOperationTab('history');
    document.getElementById('product-operations-tab-history')?.focus();
  };
  const [channelRequest, setChannelRequest] = useState(0);
  const [liveChannels, setLiveChannels] = useState<Record<string, number>>({});
  const openChannels = () => {
    selectOperationTab('presence');
    selectApiTab('operations');
    setChannelRequest((value) => value + 1);
  };
  useEffect(() => {
    if (!channelRequest || activeApiTab !== 'operations' || operationTab !== 'presence') return;
    const controller = new AbortController();
    void listProductPublications(id, controller.signal).then(({ channels }) => {
      if (!controller.signal.aborted) setLiveChannels(Object.fromEntries(channels
        .filter((channel) => channel.publication_state === 'published')
        .map((channel) => [channel.channel_code, channelRequest])));
    }).catch(() => { /* Each disclosure can still load its own connector state. */ });
    return () => controller.abort();
  }, [id, channelRequest, activeApiTab, operationTab]);
  const [settingsDirty, setSettingsDirty] = useState(false);
  const [editingVariantId, setEditingVariantId] = useState<string | null>(null);
  const [channelPriceRevision, setChannelPriceRevision] = useState(0);
  useChannelChanges(undefined, (change) => {
    if (mode === 'default' && (change.kind === 'mapping' || change.kind === 'connection')) page.revalidate();
  });
  useRealtimeRefresh(['products', 'channels'], () => { if (mode === 'default') page.revalidate(); }, { pollWhileDegradedMs: 15000 });
  const system = useSystemSnapshot();
  const canWrite = canManageCatalog && system.snapshot?.system.catalog_write_available === true;
  const disabledReason = !canManageCatalog ? 'Chỉ ADMIN được quản lý danh mục.'
    : system.loading ? 'Đang kiểm tra khả năng ghi catalog.'
      : system.error ? 'Không xác minh được khả năng ghi catalog.'
        : 'Backend không mở catalog write trong môi trường này.';

  const isApi = page.source === 'api';
  // Both casts are guarded by `isApi`, which is read from the SAME `source` that decided which
  // loader produced these rows, so neither can be reached with rows of the other shape.
  // TypeScript cannot see that link; a runtime check would cost more than the comment is worth.
  const apiProduct = isApi ? (page.rows[0] as ProductApiDetail | undefined) : undefined;
  const fixtureProduct = isApi ? undefined : (page.rows[0] as ProductCatalogItem | undefined);

  const shell = (body: React.ReactNode) => (
    <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-6 py-8">
      {successToast}
      {body}
    </section>
  );

  if (page.loading) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="SẢN PHẨM / CHI TIẾT" title="Chi tiết sản phẩm" description="Đang tải thông tin sản phẩm…" /><LoadingState /></section>;
  if (page.fixtureError) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="SẢN PHẨM / CHI TIẾT" title="Chi tiết sản phẩm" description="Không thể đọc thông tin sản phẩm." /><ErrorState error={page.fixtureError} retry={page.refresh} /></section>;
  if (!isApi && !fixtureProduct) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><Button variant="ghost" onClick={() => navigate('/products')} className="justify-self-start">← Sản phẩm</Button><EmptyState title="Không tìm thấy sản phẩm" detail="Sản phẩm này không có trong dữ liệu mẫu." /></section>;
  if (isApi && !apiProduct) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><Button variant="ghost" onClick={() => navigate('/products')} className="justify-self-start">← Sản phẩm</Button><EmptyState title="Không tìm thấy sản phẩm" detail="Không có sản phẩm với mã này." /></section>;

  if (isApi && apiProduct) {
    const operationPanels: Record<OperationTab, ReactNode> = {
      prices: <ChannelPriceManager productId={id} canWrite={canManageCatalog} channelCodes={['shopify', 'woocommerce', 'lazada', 'tiki']} onSaved={() => setChannelPriceRevision((revision) => revision + 1)} />,
      history: activeApiTab === 'operations' && operationTab === 'history' ? <>
        <ChannelHeading label="Lịch sử kênh bán" title="Lịch sử đăng và đồng bộ" />
        <ProductChannelHistory key={id} productId={id} canWrite={canManageCatalog}
          selected={historyChannel} onSelect={setHistoryChannel} />
      </> : null,
      presence: <>
        <ChannelHeading label="Hiện diện trên kênh" title="Đăng và đồng bộ" />
        {canManageCatalog && <ProductPublicationSettings key={id} product={apiProduct} onSaved={page.revalidate} onDirty={setSettingsDirty} />}
        {settingsDirty ? <p role="status">Lưu lựa chọn SKU và tồn POS trước khi đăng lên kênh.</p> : <>
        <PublicationStockNotice key={apiProduct.id} variants={apiProduct.variants} />
        <OperationDisclosure title="Shopify" initiallyOpen={initial.channel === 'shopify'} reveal={liveChannels.shopify}>
          <ProductPublicationPanel productId={id} productVersion={apiProduct.productVersion} canWrite={canManageCatalog} channelCodeFilter="shopify" onHistory={openHistory} />
        </OperationDisclosure>
        <OperationDisclosure title="WooCommerce" initiallyOpen={initial.channel === 'woocommerce'} reveal={liveChannels.woocommerce}>
          <WooCommerceProductPanel onHistory={() => openHistory('woocommerce')} product={apiProduct} canWrite={canManageCatalog} priceRefreshKey={channelPriceRevision} />
        </OperationDisclosure>
        <OperationDisclosure title="Lazada" initiallyOpen={initial.channel === 'lazada'} reveal={liveChannels.lazada}>
          <LazadaProductDetailPanel product={apiProduct} canWrite={canManageCatalog} />
        </OperationDisclosure>
        <OperationDisclosure title="Tiki" initiallyOpen={initial.channel === 'tiki'} reveal={liveChannels.tiki}>
          <TikiProductPanel onHistory={openHistory} product={apiProduct} canWrite={canManageCatalog} />
        </OperationDisclosure>
        {initial.channel === 'ebay' && <OperationDisclosure title="eBay" initiallyOpen reveal={liveChannels.ebay}>
          <EbayProductPanel product={apiProduct} canWrite={canManageCatalog} />
        </OperationDisclosure>}
        </>}
      </>,
      allocation: <ProductAllocationPanel product={apiProduct} canExecute={canManageCatalog} onRefreshProduct={page.revalidate} />,
      catalog: <>
        <header className="border-b border-outline-variant/60 pb-4">
          <p className="font-body text-caption font-semibold uppercase tracking-[0.12em] text-octo-ember">VÒNG ĐỜI & DANH MỤC</p>
          <h2 className="mt-1 font-display text-xl font-bold text-on-surface">Quản lý vòng đời sản phẩm</h2>
        </header>
        <AddProductVariantPanel productId={id} canWrite={canWrite} disabledReason={disabledReason} onAdded={() => { showSuccess('Thêm SKU thành công.'); page.revalidate(); }} assist={{ name: apiProduct.name, masterSku: apiProduct.masterSku, category: apiProduct.category, variants: apiProduct.variants.map((variant) => ({ sku: variant.sku, color: variant.color, size: variant.size })) }} />
        <ProductImportPanel canWrite={canWrite} disabledReason={disabledReason} onCommitted={page.refresh} />
      </>,
    };
    return shell(<>
      <ProductLifecycle key={id + apiProduct.status} productId={id} name={apiProduct.name} status={apiProduct.status}
        availableToSell={apiProduct.availableToSell} canWrite={canWrite} disabledReason={disabledReason}
        onChannels={openChannels}
        onTransitioned={() => { showSuccess('Đã cập nhật trạng thái bán.'); page.revalidate(); }} />
      <Tabs items={apiProductTabs} value={activeApiTab} onValueChange={selectApiTab} ariaLabel="Khu vực chi tiết sản phẩm" idPrefix="api-product" />
      {visitedApiTabs.includes('product') ? <PortalVisibilityProvider active={activeApiTab === 'product'}><div id="api-product-panel-product" role="tabpanel" aria-labelledby="api-product-tab-product" hidden={activeApiTab !== 'product'} className={activeApiTab === 'product' ? 'grid gap-5' : undefined}>
        {canManageCatalog && <ProductSetupPanel key={id} product={apiProduct} lifecycle={() => document.getElementById('product-lifecycle')?.scrollIntoView({ block: 'center' })} />}
        <Button variant="secondary" className="justify-self-start" onClick={() => { selectOperationTab('allocation'); selectApiTab('operations'); }}>Điều chỉnh tồn theo kênh</Button>
        <ProductApiDetailView product={apiProduct} onEditVariant={setEditingVariantId} />
        {editingVariantId ? (() => {
          const variant = apiProduct.variants.find((item) => item.id === editingVariantId);
          return variant ? <VariantEditor key={variant.id} productId={id} productVersion={apiProduct.productVersion} currency={apiProduct.currency} variant={variant} canWrite={canWrite} disabledReason={disabledReason} onUpdated={() => { showSuccess('Cập nhật SKU thành công.'); page.revalidate(); }} onClose={() => setEditingVariantId(null)} /> : null;
        })() : null}
        <ProductCatalogEditor product={apiProduct} canWrite={canWrite} disabledReason={disabledReason} onUpdated={() => { showSuccess('Cập nhật sản phẩm thành công.'); page.revalidate(); }} />
        <ProductPriceEditor product={apiProduct} canWrite={canWrite} disabledReason={disabledReason} onUpdated={page.revalidate} />
        <ProductMediaManager key={`media-${apiProduct.id}`} product={apiProduct} canWrite={canWrite} disabledReason={disabledReason} onUpdated={page.revalidate} />
      </div></PortalVisibilityProvider> : null}
      {visitedApiTabs.includes('operations') ? <PortalVisibilityProvider active={activeApiTab === 'operations'}><div id="api-product-panel-operations" role="tabpanel" aria-labelledby="api-product-tab-operations" hidden={activeApiTab !== 'operations'} className={activeApiTab === 'operations' ? 'grid gap-4 max-md:pb-12' : undefined}>
        <Tabs items={operationTabs} value={operationTab} onValueChange={selectOperationTab} ariaLabel="Kênh bán & quản lý" idPrefix="product-operations" className="w-full sm:w-fit flex-wrap max-sm:[&>button]:grow max-sm:[&>button]:px-2" />
        {operationTabs.map(({ value }) => <PortalVisibilityProvider key={value} active={operationTab === value}>
          <div id={`product-operations-panel-${value}`} role="tabpanel" aria-labelledby={`product-operations-tab-${value}`} tabIndex={0} hidden={operationTab !== value} className={operationTab === value ? 'grid min-w-0 gap-5' : undefined}>
            {visitedOperationTabs.includes(value) ? operationPanels[value] : null}
          </div>
        </PortalVisibilityProvider>)}
      </div></PortalVisibilityProvider> : null}
    </>);
  }

  const product = fixtureProduct!;
  return shell(<>
    <ProductDetailHeader product={product} onShowMappings={() => setActiveTab('mappings')} />
    <ProductDetailTabs value={activeTab} variantCount={product.variants.length} onChange={setActiveTab} />
    {activeTab === 'overview' ? (
      <>
        <ProductSummaryGrid product={product} />
        <Card className="grid gap-3" variant="muted"><h2 className="font-display text-xl font-bold text-on-surface">Lưu ý</h2><p className="font-body text-body-sm leading-6 text-on-surface-variant">Thông tin sản phẩm, giá và liên kết kênh bán ở đây chỉ là dữ liệu mẫu để xem. Trang này không thay đổi tồn kho.</p></Card>
      </>
    ) : null}
    {activeTab === 'variants' ? (
      <>
        <ProductSummaryGrid product={product} />
        <VariantMatrix product={product} />
        <ChannelMappingPreview product={product} />
      </>
    ) : null}
    {activeTab === 'mappings' ? <ChannelMappingPreview product={product} /> : null}
  </>);
}

function ChannelHeading({ label, title }: { label: string; title: string }) {
  return <header className="border-b border-outline-variant/60 pb-4">
    <p className="font-body text-caption font-semibold uppercase tracking-[0.12em] text-channel-accent-ink">{label}</p>
    <h2 className="mt-1 font-display text-xl font-bold text-on-surface">{title}</h2>
  </header>;
}

function OperationDisclosure({ title, initiallyOpen = false, reveal, children }: { title: string; initiallyOpen?: boolean; reveal?: number; children: ReactNode }) {
  const [open, setOpen] = useState(initiallyOpen);
  const [visited, setVisited] = useState(initiallyOpen);
  const summary = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    const heading = summary.current;
    const section = heading?.closest('details');
    if (!initiallyOpen || !heading || !section) return;
    heading.focus({ preventScroll: true });
    heading.scrollIntoView?.({ block: 'start' });
    // The last channel may initially have only a loading message below its heading.
    if (typeof ResizeObserver === 'undefined') return;
    let position = window.scrollY;
    const observer = new ResizeObserver(() => {
      if (!section.open || document.activeElement !== heading || window.scrollY !== position ||
          heading.getBoundingClientRect().top <= 40) {
        observer.disconnect();
        return;
      }
      heading.scrollIntoView({ block: 'start' });
      position = window.scrollY;
    });
    observer.observe(section);
    return () => observer.disconnect();
  }, [initiallyOpen]);
  useEffect(() => {
    if (reveal) { setOpen(true); setVisited(true); }
  }, [reveal]);
  return <details open={open} onToggle={(event) => { const next = event.currentTarget.open; setOpen(next); if (next) setVisited(true); }} className="group/channel min-w-0 rounded-card border border-outline-variant bg-pure-white p-4 open:bg-surface-container-low">
    <summary ref={summary} className="flex scroll-mt-8 cursor-pointer items-center gap-3 rounded-control font-display text-lg font-bold text-on-surface focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-primary">
      <span className="min-w-0 flex-1">{title}</span>
      <svg aria-hidden="true" className="size-5 shrink-0 text-graphite group-open/channel:rotate-180" viewBox="0 0 20 20" fill="none">
        <path d="m5 8 5 5 5-5" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </summary>
    {visited ? <PortalVisibilityProvider active={open}><div className="mt-4">{children}</div></PortalVisibilityProvider> : null}
  </details>;
}
