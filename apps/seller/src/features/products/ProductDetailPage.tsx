import { useCallback, useState } from 'react';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { getProduct, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { ChannelMappingPreview } from './components/ChannelMappingPreview';
import { ProductDetailHeader } from './components/ProductDetailHeader';
import { ProductDetailTabs, type ProductDetailTab } from './components/ProductDetailTabs';
import { ProductSummaryGrid } from './components/ProductSummaryGrid';
import { VariantMatrix } from './components/VariantMatrix';

export function ProductDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const loadProduct = useCallback((currentMode: DemoMode) => getProduct(id, currentMode), [id]);
  const { value: product, error, loading, refresh } = useMockData(loadProduct, mode);
  const [activeTab, setActiveTab] = useState<ProductDetailTab>('variants');

  if (loading) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="CATALOG / PRODUCT DETAIL" title="Chi tiết sản phẩm" description="Đang tải product master và canonical variant…" /><LoadingState /></section>;
  if (error) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><PageHeader eyebrow="CATALOG / PRODUCT DETAIL" title="Chi tiết sản phẩm" description="Không thể đọc product fixture." /><ErrorState error={error} retry={refresh} /></section>;
  if (!product) return <section className="mx-auto grid w-full max-w-[1200px] gap-6 py-8"><Button variant="ghost" onClick={() => navigate('/products')} className="justify-self-start">← Sản phẩm</Button><EmptyState title="Không tìm thấy sản phẩm" detail="Dữ liệu mẫu này không còn tồn tại hoặc đang ở empty state." /></section>;

  return (
    <section className="mx-auto flex w-full max-w-[1200px] flex-col gap-6 py-8">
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
    </section>
  );
}
