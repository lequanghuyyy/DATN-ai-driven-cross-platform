import { useCallback } from 'react';
import { getOrder, type DemoMode } from '../../mocks/mock-api';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { useMockData } from '../shared/useMockData';

export function OrderDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const loadOrder = useCallback((currentMode: DemoMode) => getOrder(id, currentMode), [id]);
  const { value: order, error, loading, refresh } = useMockData(loadOrder, mode);
  return <section className="page"><button className="text-action back-link" type="button" onClick={() => navigate('/orders')}>← Đơn hàng</button><PageHeader eyebrow="OPERATIONS / ORDER DETAIL" title={order?.reference ?? 'Chi tiết đơn'} description="Thông tin line-item chỉ đọc từ dữ liệu mock." /><MockDataNotice />
    {loading ? <LoadingState /> : error ? <ErrorState error={error} retry={refresh} /> : !order ? <EmptyState title="Không tìm thấy đơn" detail="Dữ liệu mẫu không có đơn được yêu cầu." /> : <article className="detail-card"><div className="record-card-top"><span className="status-tag">{order.status}</span><span>{order.channel}</span></div><h2>{order.total_value}</h2><div className="detail-list">{order.items.map(item => <div className="detail-row static" key={item.sku}><span><strong>{item.sku}</strong><small>Canonical SKU</small></span><span>× {item.quantity}</span></div>)}</div><p className="field-note">Các thao tác confirm/cancel/release chưa được UI thực hiện vì backend chưa công bố command runtime.</p></article>}</section>;
}
