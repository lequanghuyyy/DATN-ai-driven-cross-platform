import { Breadcrumbs } from '../../../components/common/Breadcrumbs';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import { navigate } from '../../../app/routes';
import type { Channel } from '../../../api/channels';
import type { ShopifyStatus } from '../../../api/shopify';

const environmentLabels: Record<string, string> = { sandbox: 'Sandbox', production: 'Production', simulated: 'Simulator', development: 'Development Store' };
const platformLabels: Record<string, string> = { marketplace: 'Marketplace', pos: 'Bán tại quầy', website: 'Website', simulator: 'Simulator' };
const connectionText: Record<string, string> = { connected: 'Đã kết nối', disconnected: 'Chưa kết nối', syncing: 'Đang đồng bộ', error: 'Cần xử lý' };

function formatTime(value?: string): string {
  if (!value) return 'Chưa xác minh';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? 'Chưa xác minh' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' });
}

export function ChannelWorkspaceHeader({
  channel, canManage, shopifyStatus, statusLoading, statusError, verifying, onVerify,
}: {
  channel: Channel;
  canManage: boolean;
  shopifyStatus: ShopifyStatus | null;
  statusLoading: boolean;
  statusError: string | null;
  verifying: boolean;
  onVerify: () => void;
}) {
  const isShopify = channel.code === 'shopify';
  const isSimulator = channel.environment === 'simulated' || channel.type === 'simulator';
  const status = isShopify && shopifyStatus?.channel_id === channel.id
    ? shopifyStatus.connected ? 'connected' : shopifyStatus.channel_status
    : channel.status;
  const statusTone = status === 'connected' ? 'success' : status === 'error' ? 'danger' : status === 'syncing' ? 'warning' : 'neutral';

  return <header className="grid gap-4 border-b border-outline-variant/50 pb-5">
    <Breadcrumbs items={[{ label: 'Kênh bán', onSelect: () => navigate('/channels') }, { label: channel.name }]} className="mb-0" />
    <div className="flex min-w-0 flex-col justify-between gap-4 md:flex-row md:items-center">
      <div className="flex min-w-0 items-center gap-4">
        <span className={`grid size-12 shrink-0 place-items-center rounded-card ${isSimulator ? 'bg-secondary-fixed text-secondary' : 'bg-carbon text-pure-white'}`} aria-hidden="true">
          <span className="material-symbols-outlined text-2xl">{isSimulator ? 'science' : 'storefront'}</span>
        </span>
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2"><h1 className="break-words font-display text-xl font-bold tracking-tight text-on-surface sm:text-2xl">{isShopify && shopifyStatus?.shop_name ? shopifyStatus.shop_name : channel.name}</h1><StatusBadge tone={statusTone}>{connectionText[status] ?? status}</StatusBadge></div>
          <p className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 font-body text-caption text-graphite"><span>{platformLabels[channel.type] ?? channel.type}</span><span aria-hidden="true">·</span><StatusBadge tone={isSimulator ? 'warning' : 'neutral'}>{environmentLabels[channel.environment] ?? channel.environment}</StatusBadge>{isSimulator ? <span className="font-semibold text-badge-blocked-text">Không phải kết nối shop thật</span> : null}</p>
          {isShopify ? <p className="mt-1 min-h-4 truncate font-body text-caption text-graphite" aria-live="polite">{statusLoading ? 'Đang đọc trạng thái kết nối…' : statusError ? statusError : `${shopifyStatus?.shop_domain ?? channel.name} · API ${shopifyStatus?.api_version ?? 'chưa xác minh'} · xác minh ${formatTime(shopifyStatus?.last_verified_at)}`}</p> : <p className="mt-1 min-h-4 truncate font-body text-caption text-graphite">Đồng bộ gần nhất: {formatTime(channel.last_sync)}</p>}
        </div>
      </div>
      {isShopify && canManage ? <Button variant="secondary" size="sm" loading={verifying} loadingLabel="Đang kiểm tra…" onClick={onVerify} leadingIcon={<span className="material-symbols-outlined text-base" aria-hidden="true">sync</span>}>Kiểm tra kết nối</Button> : null}
    </div>
  </header>;
}
