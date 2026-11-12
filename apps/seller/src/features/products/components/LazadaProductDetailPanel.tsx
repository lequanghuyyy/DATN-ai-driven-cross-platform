import { useEffect, useState } from 'react';
import { getLazadaStatus, type LazadaStatus } from '../../../api/lazada';
import { ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { ProductChannelNotice } from './ProductChannelUi';
import { ProductPublicationPanel } from './ProductPublicationPanel';
import { LazadaProductPreflightPanel } from '../../channels/components/LazadaProductPreflightPanel';
import type { ProductApiDetail } from '../product.detail.api';

export function LazadaProductDetailPanel({ product, canWrite }: { product: ProductApiDetail; canWrite: boolean }) {
  const [status, setStatus] = useState<LazadaStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);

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

  return <div className="grid gap-4">
    <ProductPublicationPanel productId={product.id} productVersion={product.productVersion} canWrite={canWrite} channelCodeFilter="lazada" />
    <section className="grid gap-3" aria-label="Thông tin sản phẩm Lazada">
      <h3 className="font-display text-lg font-bold text-on-surface">Thông tin riêng cho Lazada</h3>
      {loading ? <LoadingState label="Đang kiểm tra kết nối Lazada…" /> : null}
      {!loading && error ? <ErrorState error={error} retry={() => setAttempt((value) => value + 1)} /> : null}
      {!loading && !error && status?.enabled && status.configured && status.connection?.status === 'connected' ? <LazadaProductPreflightPanel channelId={status.connection.channel_id} product={product} canWrite={canWrite} /> : null}
      {!loading && !error && status?.connection && (status.connection.status !== 'connected' || !status.enabled || !status.configured) ? <ProductChannelNotice kind="warning">
        {status.connection.status !== 'connected' ? `Gian hàng Lazada cần kết nối lại trước khi đọc ngành hàng và kiểm tra dữ liệu sản phẩm. Trạng thái: ${status.connection.status}.` : 'Gian hàng đã lưu nhưng kết nối Lazada hiện chưa được bật hoặc cấu hình đầy đủ ở API.'}
      </ProductChannelNotice> : null}
      {!loading && !error && !status?.connection ? <ProductChannelNotice kind="info">
        {status?.enabled && status.configured ? 'Chưa có gian hàng Lazada được kết nối. Kết nối gian hàng trong mục Kênh bán để mở form thông tin Lazada.' : 'Lazada chưa được bật hoặc cấu hình ở API; form thông tin riêng chưa thể tải dữ liệu ngành hàng.'}
      </ProductChannelNotice> : null}
      {!loading && !error && status?.enabled && status.configured && status.connection?.status === 'connected' ? <p className="text-caption leading-5 text-graphite">Cấu hình được lưu riêng theo gian hàng và sản phẩm. Chức năng tạo listing Lazada chưa được kích hoạt.</p> : null}
    </section>
  </div>;
}
