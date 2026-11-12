import { useEffect, useState } from 'react';
import { getLazadaStatus, type LazadaStatus } from '../../../api/lazada';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { Button } from '../../../components/ui/Button';
import { ProductChannelNotice } from './ProductChannelUi';
import { LazadaPublicationPanel } from '../../channels/components/LazadaPublicationPanel';
import { LazadaProductPreflightPanel } from '../../channels/components/LazadaProductPreflightPanel';
import type { ProductApiDetail } from '../product.detail.api';

export function LazadaProductDetailPanel({ product, canWrite }: { product: ProductApiDetail; canWrite: boolean }) {
  const [status, setStatus] = useState<LazadaStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const [setupOpen, setSetupOpen] = useState(false);
  const [refreshToken, setRefreshToken] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(null);
    void getLazadaStatus(controller.signal).then(setStatus).catch((cause: unknown) => {
      if (!controller.signal.aborted) setError(cause);
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, [attempt]);

  const channelId = status?.connection?.channel_id;
  const connected = Boolean(status?.enabled && status.configured && status.connection?.status === 'connected' && channelId);
  const mayWrite = canWrite && Boolean(status?.product_write_enabled);

  return <div className="grid gap-4">
    {loading ? <LoadingState label="Đang kiểm tra kết nối Lazada…" /> : null}
    {!loading && error ? <ErrorState error={error} retry={() => setAttempt((value) => value + 1)} /> : null}

    {!loading && !error && connected && channelId ? <>
      <LazadaPublicationPanel
        channelId={channelId}
        productId={product.id}
        currency={product.currency}
        canWrite={mayWrite}
        refreshToken={refreshToken}
        onEditFields={() => setSetupOpen(true)}
        onStartPublish={() => setSetupOpen(true)}
      />
      {!status?.product_write_enabled ? <ProductChannelNotice kind="warning">
        Đăng sản phẩm Lazada đang tắt trên server. Bạn vẫn xem được trạng thái và lịch sử; bật quyền ghi sản phẩm trước khi tạo hoặc cập nhật listing.
      </ProductChannelNotice> : null}

      <section className="grid gap-3" aria-label="Thông tin sản phẩm Lazada">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h3 className="font-display text-lg font-bold text-on-surface">Thông tin riêng cho Lazada</h3>
            <p className="mt-1 text-sm leading-5 text-graphite">Ngành hàng, thương hiệu, thuộc tính, ảnh và kiện hàng được lưu riêng theo gian hàng. Dữ liệu Core không bị thay đổi.</p>
          </div>
          <Button variant="secondary" size="sm" onClick={() => setSetupOpen((value) => !value)} aria-expanded={setupOpen}>{setupOpen ? 'Thu gọn thiết lập' : 'Thiết lập thông tin Lazada'}</Button>
        </div>
        {setupOpen ? <LazadaProductPreflightPanel
          channelId={channelId}
          product={product}
          canWrite={mayWrite}
          onSaved={() => undefined}
          onQueued={() => { setSetupOpen(false); setRefreshToken((value) => value + 1); }}
        /> : null}
        {!setupOpen ? <p className="rounded-lg border border-outline-variant bg-warm-alabaster p-4 text-sm leading-5 text-graphite">Mở thiết lập để chỉnh ngành hàng, thương hiệu và các trường bắt buộc trước khi gửi hoặc cập nhật listing Lazada.</p> : null}
      </section>
    </> : null}

    {!loading && !error && status?.connection && !connected ? <ProductChannelNotice kind="warning">
      {status.connection.status !== 'connected' ? `Gian hàng Lazada cần kết nối lại trước khi đọc ngành hàng và kiểm tra dữ liệu sản phẩm. Tình trạng: ${connectionStatusLabel(status.connection.status)}.` : 'Gian hàng đã lưu nhưng kết nối Lazada hiện chưa được bật hoặc cấu hình đầy đủ ở API.'}
    </ProductChannelNotice> : null}
    {!loading && !error && !status?.connection ? <ProductChannelNotice kind="info">
      {status?.enabled && status.configured ? 'Chưa có gian hàng Lazada được kết nối. Kết nối gian hàng trong mục Kênh bán để mở form thông tin Lazada.' : 'Lazada chưa được bật hoặc cấu hình ở API; form thông tin riêng chưa thể tải dữ liệu ngành hàng.'}
    </ProductChannelNotice> : null}
  </div>;
}

function connectionStatusLabel(status: string): string {
  return ({ connected: 'đã kết nối', disconnected: 'đã ngắt kết nối', reauthorization_required: 'cần ủy quyền lại', error: 'đang gặp lỗi kết nối' } as Record<string, string>)[status] ?? 'chưa được xác minh';
}
