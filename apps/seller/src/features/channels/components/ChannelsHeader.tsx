import type { ReactNode } from 'react';
import type { WooCommerceStatus } from '../../../api/woocommerce';
import type { LazadaStatus } from '../../../api/lazada';
import { PageTitle } from '../../../components/common/PageTitle';
import { Button } from '../../../components/ui/Button';
import { ChannelConnectionCard } from './ChannelConnectionCard';

export function ChannelsHeader({
  onRefresh,
  refreshing,
  canManage,
  ebayEnabled,
  ebayConnections,
  ebayConnecting,
  onConnectEbay,
  woocommerceStatus,
  woocommerceStatusError,
  woocommerceConnecting,
  onConnectWooCommerce,
  onOpenWooCommerce,
  lazadaStatus,
  lazadaConnecting,
  onConnectLazada,
  onOpenLazada,
  children,
}: {
  onRefresh: () => void;
  refreshing: boolean;
  canManage: boolean;
  ebayEnabled: boolean;
  ebayConnections: number;
  ebayConnecting: boolean;
  onConnectEbay: () => void;
  woocommerceStatus: WooCommerceStatus | null;
  woocommerceStatusError: string | null;
  woocommerceConnecting: boolean;
  onConnectWooCommerce: () => void;
  onOpenWooCommerce: () => void;
  lazadaStatus: LazadaStatus | null;
  lazadaConnecting: boolean;
  onConnectLazada: () => void;
  onOpenLazada: () => void;
  children?: ReactNode;
}) {
  const wooReady = !!woocommerceStatus?.enabled && !!woocommerceStatus.configured;
  const wooLinked = !!woocommerceStatus?.channel_id;
  const wooConnected = !!woocommerceStatus?.connected;
  const lazadaLinked = !!lazadaStatus?.connection?.channel_id;
  const lazadaConnected = lazadaStatus?.connection?.status === 'connected';
  const readonlyMessage = <p className="channel-connection-readonly">Chỉ quản trị viên có thể kết nối kênh.</p>;

  return (
    <>
    <PageTitle title="Kênh bán" description="Kết nối sàn và website, xem gian hàng nào đang bán."
      actions={<Button variant="secondary" loading={refreshing} loadingLabel="Đang làm mới…" onClick={onRefresh} leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">refresh</span>}>Làm mới trạng thái</Button>} />
    <section className="grid min-w-0 gap-3" aria-label="Kết nối nền tảng bán hàng">
      <h2 className="font-body text-sm font-semibold text-on-surface">Kết nối nền tảng</h2>
      <div className="channel-connections-grid">
        <ChannelConnectionCard platform="ebay" status={!ebayEnabled ? 'Chưa bật' : ebayConnections ? `${ebayConnections} gian hàng` : 'Sẵn sàng kết nối'} actions={canManage ?
          <Button size="sm" className="connection-primary" disabled={!ebayEnabled} loading={ebayConnecting} loadingLabel="Đang mở eBay…" onClick={onConnectEbay}>{ebayConnections ? 'Kết nối thêm eBay' : 'Kết nối eBay Sandbox'}</Button> : readonlyMessage} />
        <ChannelConnectionCard platform="woocommerce" status={woocommerceStatusError ? 'Cần kiểm tra' : !woocommerceStatus ? 'Đang kiểm tra…' : wooConnected ? 'Đã kết nối' : wooLinked ? 'Cần kiểm tra' : !woocommerceStatus.enabled ? 'Chưa bật' : wooReady ? 'Sẵn sàng kết nối' : 'Chưa cấu hình'} tone={woocommerceStatusError ? 'warning' : wooConnected ? 'success' : wooLinked ? 'warning' : 'neutral'} actions={
          wooLinked ? <Button size="sm" className="connection-primary" onClick={onOpenWooCommerce}>Mở kênh website</Button> : canManage ? <Button size="sm" className="connection-primary" disabled={!wooReady} loading={woocommerceConnecting} loadingLabel="Đang xác minh…" title={woocommerceStatusError || (!wooReady ? 'Cần hoàn tất cấu hình kết nối WooCommerce tại máy chủ.' : undefined)} onClick={onConnectWooCommerce}>Kết nối WooCommerce</Button> : readonlyMessage
        } />
        <ChannelConnectionCard platform="lazada" status={!lazadaStatus ? 'Đang kiểm tra…' : lazadaConnected ? 'Đã kết nối' : lazadaLinked ? 'Cần cấp quyền lại' : !lazadaStatus.enabled ? 'Chưa bật' : !lazadaStatus.configured ? 'Chưa cấu hình' : 'Sẵn sàng kết nối'} tone={lazadaConnected ? 'success' : lazadaLinked ? 'warning' : 'neutral'} actions={<>
          {lazadaLinked ? <Button size="sm" className="connection-primary" onClick={onOpenLazada}>Mở Lazada</Button> : canManage ? <Button size="sm" className="connection-primary" disabled={!lazadaStatus?.enabled || !lazadaStatus.configured} loading={lazadaConnecting} loadingLabel="Đang mở Lazada…" onClick={onConnectLazada}>Kết nối Lazada VN</Button> : readonlyMessage}
          {lazadaLinked && canManage && lazadaStatus?.enabled ? <Button variant="ghost" size="sm" className="connection-secondary" aria-label="Cấp quyền lại Lazada" loading={lazadaConnecting} loadingLabel="Đang mở Lazada…" onClick={onConnectLazada}>Cấp quyền lại</Button> : null}
        </>} />
        {children}
      </div>
    </section>
    </>
  );
}
