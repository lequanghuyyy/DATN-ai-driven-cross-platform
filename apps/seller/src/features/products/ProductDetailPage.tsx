import { useCallback } from 'react';
import { getProduct, type DemoMode } from '../../mocks/mock-api';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../shared/MockDataNotice';
import { EmptyState, ErrorState, LoadingState, PageHeader } from '../shared/ScreenState';
import { useMockData } from '../shared/useMockData';

export function ProductDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const loadProduct = useCallback((currentMode: DemoMode) => getProduct(id, currentMode), [id]);
  const { value: product, error, loading, refresh } = useMockData(loadProduct, mode);
  return <section className="page"><button className="text-action back-link" type="button" onClick={() => navigate('/products')}>← Sản phẩm</button><PageHeader eyebrow="CATALOG / PRODUCT DETAIL" title={product?.name ?? 'Chi tiết sản phẩm'} description="Thông tin Product và đường dẫn sang snapshot kho của từng SKU." /><MockDataNotice />
    {loading ? <LoadingState /> : error ? <ErrorState error={error} retry={refresh} /> : !product ? <EmptyState title="Không tìm thấy sản phẩm" detail="Dữ liệu mẫu này không còn tồn tại hoặc đang ở empty state." /> : <article className="detail-card"><div className="record-card-top"><span className="status-tag">{product.status === 'active' ? 'Đang bán' : 'Bản nháp'}</span><span>{product.category}</span></div><h2>Variant và SKU</h2>{product.variants.length === 0 ? <p>Chưa có variant để tra cứu.</p> : <div className="detail-list">{product.variants.map(variant => <button className="detail-row" type="button" key={variant.id} onClick={() => navigate(`/inventory?sku=${encodeURIComponent(variant.sku)}`)}><span><strong>{variant.sku}</strong><small>{variant.color} · Size {variant.size}</small></span><span>Tra cứu kho →</span></button>)}</div>}</article>}</section>;
}
