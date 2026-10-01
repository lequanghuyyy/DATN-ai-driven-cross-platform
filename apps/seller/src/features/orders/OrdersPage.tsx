import { getOrders, type DemoMode } from '../../mocks/mock-api';
import { href, navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { PageHeader } from '../../components/common/PageHeader';
import { useMockData } from '../shared/useMockData';

export function OrdersPage({ mode }: { mode: DemoMode }) {
  const { value, error, loading, refresh } = useMockData(getOrders, mode);
  return <section className="page"><PageHeader eyebrow="OPERATIONS / ORDERS" title="Đơn hàng" description="Danh sách đơn mẫu ở chế độ chỉ đọc; chưa phải POS hoặc reservation workflow." /><MockDataNotice />
    {loading ? <LoadingState /> : error ? <ErrorState error={error} retry={refresh} /> : !value?.length ? <EmptyState title="Chưa có đơn hàng" detail="Không có order fixture phù hợp trong chế độ hiện tại." /> : <div className="record-grid">{value.map(order => <article className="record-card" key={order.id}><div className="record-card-top"><span className="status-tag">{order.status}</span><span>{order.channel}</span></div><h2>{order.reference}</h2><p>{order.item_count} mặt hàng · {order.total_value}</p><small>Cập nhật {order.updated_at}</small><button className="text-action" type="button" onClick={() => navigate(href({ name: 'order-detail', id: order.id }))}>Xem đơn →</button></article>)}</div>}</section>;
}
