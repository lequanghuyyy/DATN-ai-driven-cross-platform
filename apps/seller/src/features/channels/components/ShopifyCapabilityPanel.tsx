import { useEffect, useRef, useState } from 'react';
import { getChannelAPICapabilities, getChannelAPIVerifications, type ShopifyCapabilityEvidence, type ShopifyCapabilityReport, type ShopifyVerificationRun } from '../../../api/channels';
import { verifyShopifyCapabilities } from '../../../api/shopify';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { Card } from '../../../components/ui/Card';

const labels: Record<string, string> = {
  shop_identity: 'Nhận diện shop và môi trường',
  product_read: 'Đọc sản phẩm và 4 SKU thử',
  product_write: 'Ghi sản phẩm',
  location_read: 'Đọc vị trí tồn kho',
  inventory_read: 'Đọc tồn kho',
  inventory_write: 'Ghi tồn kho',
  orders_read: 'Đọc đơn hàng',
  webhook_subscription_read: 'Đọc danh sách đăng ký webhook',
  webhook_subscription_write: 'Tạo đăng ký webhook',
  webhook_delivery: 'Shopify gửi webhook đến OctoFlow',
  webhook_product_update: 'Webhook cập nhật sản phẩm',
  webhook_inventory_update: 'Webhook cập nhật tồn kho',
  webhook_orders_update: 'Webhook cập nhật đơn hàng',
  webhook_app_uninstalled: 'Webhook gỡ ứng dụng',
};

function statusTone(status: string): 'neutral' | 'success' | 'warning' | 'danger' {
  if (status === 'VERIFIED') return 'success';
  if (status === 'DENIED' || status === 'FAILED' || status === 'NOT_GRANTED') return 'danger';
  if (status === 'GRANTED_UNTESTED' || status === 'NOT_REQUESTED') return 'warning';
  return 'neutral';
}

function statusText(status: string) {
  const text: Record<string, string> = {
    NOT_CONFIGURED: 'Chưa cấu hình',
    NOT_REQUESTED: 'Chưa yêu cầu scope',
    NOT_GRANTED: 'Chưa được cấp',
    GRANTED_UNTESTED: 'Đã cấp — chưa kiểm chứng',
    VERIFIED: 'Đã kiểm chứng',
    DENIED: 'Bị từ chối',
    FAILED: 'Xác minh lỗi',
    NOT_SUPPORTED: 'Không hỗ trợ',
    MISSING: 'Chưa có SKU trên Shopify',
    DUPLICATE: 'SKU bị trùng trên Shopify',
    CONFLICT: 'Dữ liệu cần đối chiếu',
  };
  return text[status] ?? status;
}

function CapabilityRow({ item }: { item: ShopifyCapabilityEvidence }) {
  const rate = item.rate_limit;
  const runtime = rate?.source === 'runtime'
    ? `Chi phí yêu cầu/thực tế ${rate.requested_query_cost ?? '—'}/${rate.actual_query_cost ?? '—'} điểm; còn ${rate.currently_available ?? '—'}/${rate.maximum_available ?? '—'} điểm; hồi ${rate.restore_rate ?? '—'} điểm/giây.`
    : 'Shopify không trả metadata rate limit runtime cho request này.';
  return (
    <li className="grid gap-3 rounded-control bg-surface-container-low p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h3 className="font-body text-body-sm font-semibold text-on-surface">{labels[item.capability_key] ?? item.capability_key}</h3>
          <p className="mt-1 break-all font-mono text-xs text-graphite">{item.operation}</p>
        </div>
        <StatusBadge tone={statusTone(item.verification_status)}>{statusText(item.verification_status)}</StatusBadge>
      </div>
      <dl className="grid gap-x-4 gap-y-2 text-xs sm:grid-cols-2">
        <div><dt className="text-graphite">Shop · môi trường · API</dt><dd className="mt-0.5 font-semibold text-on-surface">{item.shop_domain} · {item.environment} · {item.api_version}</dd></div>
        <div><dt className="text-graphite">Scope cần có</dt><dd className="mt-0.5 break-words font-mono text-on-surface">{item.required_scopes.join(', ') || 'Không yêu cầu'}</dd></div>
        <div><dt className="text-graphite">Scope đã yêu cầu / được cấp</dt><dd className="mt-0.5 break-words font-mono text-on-surface">Yêu cầu: {item.requested_scopes.join(', ') || 'Chưa khai báo'}<br />Được cấp: {item.granted_scopes.join(', ') || 'Không có'}</dd></div>
        <div><dt className="text-graphite">HTTP · request ID</dt><dd className="mt-0.5 break-all font-mono text-on-surface">{item.http_status ?? '—'} · {item.request_id ?? '—'}</dd></div>
      </dl>
      <p className="text-xs leading-5 text-graphite">{runtime}</p>
      {item.graphql_errors?.length ? <p className="text-xs text-error">Mã lỗi GraphQL: {item.graphql_errors.map((error) => error.code).join(', ')}</p> : null}
      {item.reason ? <p className="text-xs leading-5 text-graphite">{item.reason}</p> : null}
      <p className="break-all text-[11px] text-graphite">Bằng chứng: {item.evidence_reference}{item.verified_at ? ` · ${new Date(item.verified_at).toLocaleString('vi-VN')}` : ''}</p>
    </li>
  );
}

export function ShopifyCapabilityPanel({ channelId, canManage }: { channelId: string; canManage: boolean }) {
  const [report, setReport] = useState<ShopifyCapabilityReport | null>(null);
  const [runs, setRuns] = useState<ShopifyVerificationRun[]>([]);
  const [loading, setLoading] = useState(true);
  const [verifying, setVerifying] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [verifyError, setVerifyError] = useState<string | null>(null);
  const channelIdRef = useRef(channelId);
  const verifyController = useRef<AbortController | null>(null);
  channelIdRef.current = channelId;

  const refresh = (signal?: AbortSignal) => Promise.all([
    getChannelAPICapabilities(channelId, signal),
    getChannelAPIVerifications(channelId, signal),
  ]).then(([latest, history]) => {
    if (signal?.aborted || channelIdRef.current !== channelId) return;
    setReport(latest);
    setRuns(history.verifications);
  });

  useEffect(() => {
    const controller = new AbortController();
    verifyController.current?.abort();
    setLoading(true);
    setVerifying(false);
    setReport(null);
    setRuns([]);
    setError(null);
    setVerifyError(null);
    void refresh(controller.signal).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause);
    }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => {
      controller.abort();
      verifyController.current?.abort();
    };
  }, [channelId]);

  const verify = async () => {
    const requestedChannelId = channelId;
    verifyController.current?.abort();
    const controller = new AbortController();
    verifyController.current = controller;
    setVerifying(true);
    setVerifyError(null);
    try {
      const verified = await verifyShopifyCapabilities(controller.signal);
      if (controller.signal.aborted || channelIdRef.current !== requestedChannelId) return;
      setReport(verified);
      await refresh(controller.signal);
    } catch (cause) {
      if (!controller.signal.aborted && channelIdRef.current === requestedChannelId) setVerifyError(cause instanceof Error ? cause.message : 'Không xác minh được quyền Shopify.');
    } finally {
      if (!controller.signal.aborted && channelIdRef.current === requestedChannelId) setVerifying(false);
    }
  };

  if (loading) return <Card><LoadingState label="Đang tải bằng chứng quyền Shopify…" /></Card>;
  if (error) return <Card><ErrorState error={error} retry={() => { setLoading(true); void refresh().catch(setError).finally(() => setLoading(false)); }} /></Card>;

  const evidence = report?.capabilities ?? [];
  const hasRun = Boolean(report?.run?.id);
  return (
    <section className="grid gap-4" aria-label="Bảng quyền API Shopify">
      <Card className="grid gap-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 className="font-display text-xl font-bold text-on-surface">Bảng quyền API Shopify</h2>
            <p className="mt-1 max-w-3xl font-body text-body-sm leading-6 text-graphite">Chỉ phép gọi API có phản hồi đọc lại thành công mới hiện “Đã kiểm chứng”. Có scope ghi không có nghĩa phép ghi đã được thử.</p>
          </div>
          {canManage ? <Button variant="secondary" loading={verifying} loadingLabel="Đang xác minh…" onClick={() => void verify()}>Xác minh quyền (chỉ đọc)</Button> : null}
        </div>
        {verifyError ? <p role="alert" className="rounded-control bg-error-container p-3 text-sm text-on-error-container">{verifyError}</p> : null}
        {!hasRun ? <div role="status" className="rounded-control bg-surface-container-low p-4"><strong>Chưa được xác minh quyền API.</strong><p className="mt-1 text-sm text-graphite">Kết nối Shopify chưa có bản ghi kiểm tra operation-level. Quản trị viên có thể chạy phép xác minh chỉ đọc.</p></div> : null}
        {hasRun && report?.run ? <dl className="grid gap-3 rounded-control border border-outline-variant/60 p-4 text-sm sm:grid-cols-2 lg:grid-cols-4">
          <div><dt className="text-graphite">Shop đã đọc từ API</dt><dd className="mt-1 font-semibold">{report.run.shop_domain}</dd></div>
          <div><dt className="text-graphite">Môi trường · tiền tệ</dt><dd className="mt-1 font-semibold">{report.run.environment}{report.run.partner_development === true ? ' · Development Store' : report.run.partner_development === false ? ' · không phải Development Store' : ''} · {report.run.shop_currency ?? 'unknown'}</dd></div>
          <div><dt className="text-graphite">API version · trạng thái run</dt><dd className="mt-1 font-semibold">{report.run.api_version} · {report.run.status}</dd></div>
          <div><dt className="text-graphite">Lần xác minh</dt><dd className="mt-1 font-semibold">{new Date(report.run.verified_at).toLocaleString('vi-VN')}</dd></div>
        </dl> : null}
        {evidence.length > 0 ? <ul className="grid gap-3">{evidence.map((item) => <CapabilityRow key={item.capability_key} item={item} />)}</ul> : null}
        <p className="border-t border-outline-variant/50 pt-3 text-xs leading-5 text-graphite">
          Shopify GraphQL tính giới hạn theo chi phí truy vấn và trả throttle metadata trong phản hồi; số liệu runtime ở trên không thay cho giới hạn tài liệu theo gói shop. <a className="font-semibold underline" href="https://shopify.dev/docs/apps/build/apis/graphql-admin/rate-limits" target="_blank" rel="noreferrer">Tài liệu giới hạn chính thức</a>.
        </p>
      </Card>

      <Card className="grid gap-3">
        <div><h2 className="font-display text-lg font-bold text-on-surface">Bốn SKU canonical</h2><p className="mt-1 text-sm text-graphite">VERIFIED chỉ xuất hiện khi Shopify trả đúng SKU cùng Product, Variant và Inventory Item ID.</p></div>
        {report?.sandbox_skus.length ? (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[920px] text-left text-xs">
              <thead><tr className="border-b border-outline-variant text-graphite">
                <th className="py-2 pr-3">Canonical SKU</th>
                <th className="py-2 pr-3">Shopify Product ID</th>
                <th className="py-2 pr-3">Variant ID</th>
                <th className="py-2 pr-3">Inventory Item ID</th>
                <th className="py-2 pr-3">Tình trạng</th>
              </tr></thead>
              <tbody>{report.sandbox_skus.map((sku) => (
                <tr key={sku.canonical_sku} className="border-b border-outline-variant/50">
                  <td className="py-2 pr-3 font-mono">{sku.canonical_sku}</td>
                  <td className="py-2 pr-3 font-mono">{sku.external_product_id ?? '—'}</td>
                  <td className="py-2 pr-3 font-mono">{sku.external_variant_id ?? '—'}</td>
                  <td className="py-2 pr-3 font-mono">{sku.external_inventory_item_id ?? '—'}</td>
                  <td className="py-2 pr-3"><StatusBadge tone={statusTone(sku.verification_status)}>{statusText(sku.verification_status)}</StatusBadge>{sku.reason ? <p className="mt-1 text-graphite">{sku.reason}</p> : null}</td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        ) : <p className="text-sm text-graphite">Chưa có kết quả đọc SKU từ Shopify.</p>}
      </Card>

      {runs.length ? <Card className="grid gap-2"><h2 className="font-display text-lg font-bold text-on-surface">Lịch sử xác minh</h2><ul className="grid gap-2">{runs.slice(0, 5).map((run) => <li key={run.id} className="flex flex-wrap justify-between gap-2 rounded-control bg-surface-container-low p-3 text-xs"><span>{run.shop_domain} · {run.environment} · {run.api_version}</span><span>{run.status} · {new Date(run.verified_at).toLocaleString('vi-VN')}</span></li>)}</ul></Card> : null}
    </section>
  );
}
