import { useMemo, useState } from 'react';
import { getProducts } from '../../mocks/mock-api';
import { href, navigate } from '../../app/routes';
import { MockDataNotice } from '../shared/MockDataNotice';
import { EmptyState, ErrorState, LoadingState, PageHeader } from '../shared/ScreenState';
import { useMockData } from '../shared/useMockData';
import type { DemoMode } from '../../mocks/mock-api';

export function ProductsPage({ mode }: { mode: DemoMode }) {
  const { value, error, loading, refresh } = useMockData(getProducts, mode);
  const [query, setQuery] = useState('');
  const filtered = useMemo(() => (value ?? []).filter(product => `${product.name} ${product.variants.map(variant => variant.sku).join(' ')}`.toLowerCase().includes(query.toLowerCase())), [query, value]);
  return <section className="page"><PageHeader eyebrow="CATALOG / PRODUCTS" title="Sản phẩm" description="Duyệt Product và Variant/SKU; dữ liệu chỉ phục vụ skeleton." /><MockDataNotice />
    <label className="search-field">Tìm theo tên hoặc SKU<input value={query} onChange={event => setQuery(event.target.value)} placeholder="Ví dụ: Urban hoặc JACKET" /></label>
    {loading ? <LoadingState /> : error ? <ErrorState error={error} retry={refresh} /> : filtered.length === 0 ? <EmptyState title="Không có sản phẩm phù hợp" detail="Thử đổi từ khóa hoặc quay lại dữ liệu mẫu mặc định." /> : <div className="record-grid">{filtered.map(product => <article className="record-card" key={product.id}><div className="record-card-top"><span className="status-tag">{product.status === 'active' ? 'Đang bán' : 'Bản nháp'}</span><span>{product.category}</span></div><h2>{product.name}</h2><p>{product.variants.length} variant · {product.variants.map(variant => variant.sku).join(', ') || 'Chưa có SKU'}</p><button className="text-action" type="button" onClick={() => navigate(href({ name: 'product-detail', id: product.id }))}>Xem chi tiết →</button></article>)}</div>}</section>;
}
