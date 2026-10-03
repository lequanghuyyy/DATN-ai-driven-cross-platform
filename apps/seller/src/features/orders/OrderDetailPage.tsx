import { useCallback } from 'react';
import { navigate } from '../../app/routes';
import { MockDataNotice } from '../../components/common/MockDataNotice';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { getOrder, type DemoMode } from '../../mocks/mock-api';
import { useMockData } from '../shared/useMockData';
import { OrderDetailPanel } from './components/OrderDetailPanel';

export function OrderDetailPage({ id, mode }: { id: string; mode: DemoMode }) {
  const loadOrder = useCallback((currentMode: DemoMode) => getOrder(id, currentMode), [id]);
  const { value: order, error, loading, refresh } = useMockData(loadOrder, mode);
  return <section className="mx-auto flex w-full max-w-[920px] flex-col gap-6 py-8"><Button variant="ghost" onClick={() => navigate('/orders')} className="justify-self-start self-start">← Đơn hàng</Button><div><span className="font-body text-caption font-semibold uppercase tracking-[0.16em] text-graphite">Operations / order detail</span><h1 className="mt-2 font-display text-[clamp(2rem,5vw,3rem)] font-bold tracking-tight text-on-surface">{order?.reference ?? 'Chi tiết đơn hàng'}</h1><p className="mt-2 font-body text-body-sm text-graphite">Read-only order dossier dùng chung với preview trong order ledger.</p></div><MockDataNotice detail="Order aggregate, lifecycle và audit đang là fixture; không có mutation nào được gửi tới reservation runtime." className="mb-0" />
    {loading ? <LoadingState /> : error ? <ErrorState error={error} retry={refresh} /> : !order ? <EmptyState title="Không tìm thấy đơn" detail="Dữ liệu mẫu không có đơn được yêu cầu." /> : <OrderDetailPanel order={order} showAudit />}
  </section>;
}
