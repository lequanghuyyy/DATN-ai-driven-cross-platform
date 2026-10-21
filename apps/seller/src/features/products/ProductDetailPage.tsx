import { useMemo, useState } from 'react';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { getProduct as getProductFromApi, type ProductDetail } from '../../api/products';
import { getProduct, type DemoMode } from '../../mocks/mock-api';
import { useApiPage } from '../shared/useApiPage';
import { useSystemSnapshot } from '../shared/useSystemSnapshot';
import { toProductApiDetail, type ProductApiDetail } from './product.detail.api';
import type { ProductCatalogItem } from './product.types';
import { ChannelMappingPreview } from './components/ChannelMappingPreview';
import { ProductApiDetailView } from './components/ProductApiDetailView';
import { ProductDetailHeader } from './components/ProductDetailHeader';
import { ProductDetailTabs, type ProductDetailTab } from './components/ProductDetailTabs';
import { ProductImportPanel } from './components/ProductImportPanel';
import { ProductLifecycle } from './components/ProductLifecycle';
import { VariantEditor } from './components/VariantEditor';
import { ProductSummaryGrid } from './components/ProductSummaryGrid';
import { VariantMatrix } from './components/VariantMatrix';

export function ProductDetailPage({ id, mode, canManageCatalog = false }: { id: string; mode: DemoMode; canManageCatalog?: boolean }) {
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
      {body}
    </section>
  );

  if (page.loading) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="CATALOG / PRODUCT DETAIL" title="Chi tiết sản phẩm" description="Đang tải product master và canonical variant…" /><LoadingState /></section>;
  if (page.fixtureError) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="CATALOG / PRODUCT DETAIL" title="Chi tiết sản phẩm" description="Không thể đọc product từ API." /><ErrorState error={page.fixtureError} retry={page.refresh} /></section>;
  if (!isApi && !fixtureProduct) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><Button variant="ghost" onClick={() => navigate('/products')} className="justify-self-start">← Sản phẩm</Button><EmptyState title="Không tìm thấy sản phẩm" detail="Dữ liệu mẫu này không còn tồn tại hoặc đang ở empty state." /></section>;
  if (isApi && !apiProduct) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><Button variant="ghost" onClick={() => navigate('/products')} className="justify-self-start">← Sản phẩm</Button><EmptyState title="Không tìm thấy sản phẩm" detail="Go API không có product với id này." /></section>;

  if (isApi && apiProduct) {
    return shell(<>
      <MockDataNotice source="api" detail="Product, biến thể, giá và bốn số lượng canonical đến từ GET /api/v1/products/{productId}. Ánh xạ kênh bán nằm ở API riêng và được dẫn tới màn Kênh bán." className="mb-0" />
      <ProductApiDetailView product={apiProduct} />
      {/* Only in API mode. The lifecycle route writes products.is_active, and offering it
          beside a fixture row would let someone archive a product the screen never showed. */}
      <ProductLifecycle productId={id} status={apiProduct.status} availableToSell={apiProduct.availableToSell} canWrite={canWrite} disabledReason={disabledReason} onTransitioned={page.refresh} />
      <ProductImportPanel canWrite={canWrite} disabledReason={disabledReason} onCommitted={page.refresh} />
      {/* One editor per variant, and only in API mode. Editing a variant beside a fixture row
          would write a record the screen never showed. */}
      <section aria-label="Biến thể" className="grid gap-4">
        <h2 className="font-display text-lg font-bold text-on-surface">Sửa biến thể</h2>
        {apiProduct.variants.map((variant) => (
          <VariantEditor key={variant.id} productId={id} variant={variant} canWrite={canWrite} disabledReason={disabledReason} onUpdated={page.refresh} />
        ))}
      </section>
    </>);
  }

  const product = fixtureProduct!;
  return shell(<>
    <ProductDetailHeader product={product} onShowMappings={() => setActiveTab('mappings')} />
    <MockDataNotice />
    <ProductDetailTabs value={activeTab} variantCount={product.variants.length} onChange={setActiveTab} />
    {activeTab === 'overview' ? (
      <>
        <ProductSummaryGrid product={product} />
        <Card className="grid gap-3" variant="muted"><h2 className="font-display text-xl font-bold text-on-surface">Ranh giới product master</h2><p className="font-body text-body-sm leading-6 text-on-surface-variant">Metadata, giá và channel mapping đang là fixture chỉ đọc. Inventory quantity được hiển thị nguyên trạng từ fixture; trang này không thực hiện stock mutation hoặc tự tính available-to-sell.</p></Card>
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
