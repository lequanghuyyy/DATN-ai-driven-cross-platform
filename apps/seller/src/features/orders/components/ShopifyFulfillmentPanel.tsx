import { useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import { createShopifyFulfillment, getShopifyFulfillmentStatus, getShopifyStatus, reportShopifyOrderProgress, type ShopifyFulfillmentView } from '../../../api/shopify';
import { useAuth } from '../../auth/AuthProvider';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';

function timestamp(value?: string): string {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.valueOf()) ? '—' : date.toLocaleString('vi-VN');
}

export function ShopifyFulfillmentPanel({ orderId }: { orderId: string }) {
  const auth = useAuth();
  const canManage = auth?.user?.role === 'ADMIN';
  const [view, setView] = useState<ShopifyFulfillmentView | null>(null);
  const [shopDomain, setShopDomain] = useState('');
  const [writeEnabled, setWriteEnabled] = useState(false);
  const [company, setCompany] = useState('');
  const [number, setNumber] = useState('');
  const [trackingURL, setTrackingURL] = useState('');
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [progressSubmitting, setProgressSubmitting] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [refresh, setRefresh] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(null);
    void Promise.allSettled([
      getShopifyFulfillmentStatus(orderId, controller.signal),
      getShopifyStatus(controller.signal),
    ]).then(([fulfillment, status]) => {
      if (controller.signal.aborted) return;
      if (fulfillment.status === 'fulfilled') setView(fulfillment.value);
      else setError(fulfillment.reason);
      if (status.status === 'fulfilled') {
        setShopDomain(status.value.shop_domain ?? '');
        setWriteEnabled(status.value.write_enabled);
      }
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, [orderId, refresh]);

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      setView(await createShopifyFulfillment(orderId, {
        tracking_company: company.trim(),
        tracking_number: number.trim(),
        ...(trackingURL.trim() ? { tracking_url: trackingURL.trim() } : {}),
      }));
    } catch (cause) {
      setError(cause);
    } finally {
      setSubmitting(false);
    }
  };

  const reportProgress = async () => {
    setProgressSubmitting(true);
    setError(null);
    try {
      setView(await reportShopifyOrderProgress(orderId));
    } catch (cause) {
      setError(cause);
    } finally {
      setProgressSubmitting(false);
    }
  };

  const numericOrderID = view?.shopify_order_id.split('/').pop();
  const shopifyURL = shopDomain.endsWith('.myshopify.com') && numericOrderID && /^\d+$/.test(numericOrderID)
    ? `https://${shopDomain}/admin/orders/${numericOrderID}` : undefined;

  return <Card className="grid gap-4 p-4 sm:p-5" aria-label="Shopify fulfillment">
    <header>
      <h2 className="font-display text-lg font-bold text-on-surface">Shopify fulfillment</h2>
      <p className="mt-1 text-xs leading-5 text-graphite">Đối chiếu trạng thái Core với Shopify trước khi gửi xác nhận giao hàng.</p>
    </header>
    {loading ? <LoadingState label="Đang đọc Shopify fulfillment…" /> : null}
    {!loading && error && !view ? <ErrorState error={error} retry={() => setRefresh((value) => value + 1)} /> : null}
    {view ? <>
      <dl className="grid gap-3 text-xs sm:grid-cols-3">
        <div><dt className="text-graphite">Core order</dt><dd className="mt-1 font-semibold text-on-surface">{view.core_status} · {view.core_fulfillment_status}</dd></div>
        <div><dt className="text-graphite">Shopify fulfillment</dt><dd className="mt-1 font-semibold text-on-surface">{view.shopify_fulfillment_status || 'UNKNOWN'}</dd></div>
        <div><dt className="text-graphite">Điều kiện gửi</dt><dd className="mt-1"><StatusBadge tone={view.record_state === 'succeeded' || view.eligible ? 'success' : 'warning'}>{view.record_state === 'succeeded' ? 'Đã xác minh' : view.eligible ? 'Sẵn sàng' : view.blocked_reason || 'Chưa đủ điều kiện'}</StatusBadge></dd></div>
        {view.tracking_number ? <div><dt className="text-graphite">Tracking</dt><dd className="mt-1 break-all font-mono text-on-surface">{view.tracking_company} · {view.tracking_number}</dd></div> : null}
        {view.remote_fulfillment_id ? <div><dt className="text-graphite">Shopify Fulfillment GID</dt><dd className="mt-1 break-all font-mono text-on-surface">{view.remote_fulfillment_id}</dd></div> : null}
        {view.verified_at ? <div><dt className="text-graphite">Shopify read-back</dt><dd className="mt-1 text-on-surface">{timestamp(view.verified_at)}</dd></div> : null}
      </dl>
      {view.progress_synchronized ? <p className="rounded-control bg-success/10 p-3 text-xs text-on-surface">Shopify đã xác nhận đơn đang được xử lý. Đây là trạng thái fulfillment; chưa có nghĩa đơn đã giao cho khách.</p> : null}
      {canManage && view.progress_eligible ? <div className="grid gap-2 rounded-control bg-surface-container-low p-3">
        <p className="text-xs leading-5 text-graphite">Đồng bộ bước “Xác nhận đơn” sang trạng thái “Đang thực hiện” của Shopify. Việc này không tạo fulfillment và không đánh dấu đã giao hàng.</p>
        {writeEnabled ? <Button type="button" size="sm" loading={progressSubmitting} onClick={() => void reportProgress()}>Đồng bộ trạng thái xác nhận</Button> : <p className="text-xs text-danger">Bật SHOPIFY_WRITE_ENABLED và cấp quyền fulfillment của Shopify để đồng bộ trạng thái.</p>}
      </div> : null}
      {view.progress_blocked_reason === 'SHOPIFY_ORDER_ON_HOLD' ? <p className="rounded-control bg-warning/10 p-3 text-xs text-on-surface">Đơn đang tạm dừng trên Shopify. Hãy gỡ trạng thái tạm dừng ở Shopify rồi thử đồng bộ lại; OctoFlow không tự gỡ hold.</p> : null}
      {view.record_state === 'succeeded' && shopifyURL ? <a className="text-xs font-semibold text-secondary underline" href={shopifyURL} target="_blank" rel="noreferrer">Mở đơn hàng trên Shopify</a> : null}
      {canManage && view.eligible && view.record_state !== 'succeeded' ? <form className="grid gap-3 rounded-control bg-surface-container-low p-3 sm:grid-cols-2" onSubmit={(event) => void submit(event)}>
        <label className="grid gap-1 text-xs font-semibold text-on-surface">Đơn vị vận chuyển<input required maxLength={128} className="rounded-control border border-outline-variant bg-surface p-2 text-xs" value={company} onChange={(event) => setCompany(event.target.value)} /></label>
        <label className="grid gap-1 text-xs font-semibold text-on-surface">Mã vận đơn<input required maxLength={128} className="rounded-control border border-outline-variant bg-surface p-2 font-mono text-xs" value={number} onChange={(event) => setNumber(event.target.value)} /></label>
        <label className="grid gap-1 text-xs font-semibold text-on-surface sm:col-span-2">Tracking URL (HTTPS, nếu có)<input type="url" maxLength={2048} className="rounded-control border border-outline-variant bg-surface p-2 text-xs" value={trackingURL} onChange={(event) => setTrackingURL(event.target.value)} placeholder="https://…" /></label>
        <p className="text-xs leading-5 text-graphite sm:col-span-2">Chỉ gửi khi Core đã giao hàng và Shopify xác nhận mapping, location cùng số lượng. Quyền <code>fulfill_and_ship_orders</code> được kiểm tra khi gửi; thành công cần read-back độc lập.</p>
        <div className="sm:col-span-2"><Button type="submit" size="sm" loading={submitting}>Tạo fulfillment Shopify</Button></div>
      </form> : null}
      {view.safe_error_code ? <p className="text-xs text-danger">{view.safe_error_code}</p> : null}
    </> : null}
    {error && view ? <p role="alert" className="text-xs text-danger">{error instanceof Error ? error.message : 'Shopify fulfillment failed'}</p> : null}
  </Card>;
}
