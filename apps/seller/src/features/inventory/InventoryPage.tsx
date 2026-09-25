import { useMemo, useState } from 'react';
import { getInventory, type DemoMode } from '../../mocks/mock-api';
import { MockDataNotice } from '../shared/MockDataNotice';
import { EmptyState, ErrorState, LoadingState, PageHeader } from '../shared/ScreenState';
import { useMockData } from '../shared/useMockData';

export function InventoryPage({ mode }: { mode: DemoMode }) {
  const { value, error, loading, refresh } = useMockData(getInventory, mode);
  const [query, setQuery] = useState(() => new URLSearchParams(window.location.search).get('sku') ?? '');
  const records = useMemo(() => (value ?? []).filter(record => record.sku.toLowerCase().includes(query.toLowerCase())), [query, value]);
  return <section className="page"><PageHeader eyebrow="INVENTORY / READ-ONLY" title="Kho" description="Các số lượng là payload trả từ mock API; React chỉ hiển thị nguyên trạng." /><MockDataNotice />
    <label className="search-field">Tra cứu theo canonical SKU<input value={query} onChange={event => setQuery(event.target.value)} placeholder="JACKET-URBAN-BLK-M" /></label>
    {loading ? <LoadingState label="Đang đọc snapshot tồn mẫu…" /> : error ? <ErrorState error={error} retry={refresh} /> : records.length === 0 ? <EmptyState title="Không tìm thấy SKU" detail="Không suy diễn số tồn bằng 0. Thử SKU khác hoặc quay lại dữ liệu mẫu mặc định." /> : <div className="inventory-grid">{records.map(record => <article className="inventory-card" data-testid={`inventory-${record.sku}`} key={record.variant_id}><div className="record-card-top"><span className="status-tag">Snapshot API mẫu</span><span>v{record.version}</span></div><h2>{record.sku}</h2><p>{record.color} · Size {record.size}</p><dl className="inventory-metrics"><div><dt>on_hand</dt><dd>{record.on_hand}</dd></div><div><dt>reserved</dt><dd>{record.reserved}</dd></div><div><dt>safety_buffer</dt><dd>{record.safety_buffer}</dd></div><div className="available"><dt>available_to_sell</dt><dd>{record.available_to_sell}</dd></div></dl><p className="field-note">Giá trị available_to_sell được trả sẵn trong response; UI không tính lại.</p></article>)}</div>}</section>;
}
