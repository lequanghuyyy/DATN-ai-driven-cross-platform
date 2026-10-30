import type { Channel } from '../../../api/channels';
import type { ShopifyStatus } from '../../../api/shopify';
import { Card } from '../../../components/ui/Card';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { ShopifyIntegrationPanel } from './ShopifyIntegrationPanel';
import { ShopifyCapabilityPanel } from './ShopifyCapabilityPanel';
import { EbaySettingsPanel } from './EbaySettingsPanel';
import { WooCommerceSettingsPanel } from './WooCommerceSettingsPanel';

export function ChannelSettingsTab({ channel, canManage, status, statusLoading, onStatusChange, onUpdated }: {
  channel: Channel; canManage: boolean; status: ShopifyStatus | null; statusLoading: boolean;
  onStatusChange: (status: ShopifyStatus) => void; onUpdated: () => void;
}) {
  if (channel.code === 'ebay') return <EbaySettingsPanel channel={channel} canManage={canManage} />;
  if (channel.code === 'woocommerce') return <WooCommerceSettingsPanel channel={channel} canManage={canManage} onUpdated={onUpdated} />;
  if (channel.code !== 'shopify') return <div className="grid min-w-0 gap-4">
    <Card className="grid min-w-0 gap-3 p-5"><header><p className="font-body text-caption font-semibold uppercase tracking-[0.13em] text-graphite">Thông tin kết nối</p><h2 className="mt-1 font-display text-lg font-bold text-on-surface">Cấu hình {channel.name}</h2></header><dl className="grid gap-3 sm:grid-cols-2"><Fact label="Mã kênh" value={channel.code} /><Fact label="Loại" value={channel.type} /><Fact label="Môi trường" value={channel.environment === 'simulated' || channel.type === 'simulator' ? 'Simulator · không kết nối shop thật' : channel.environment} /><Fact label="Trạng thái" value={channel.status} /><Fact label="Lần đồng bộ gần nhất" value={formatTime(channel.last_sync)} /><Fact label="Lỗi gần nhất" value={channel.last_error ?? 'Không có lỗi được ghi nhận'} /></dl></Card>
    <Card className="grid gap-2 p-5"><div className="flex flex-wrap items-center gap-2"><h2 className="font-display text-base font-bold text-on-surface">Quyền API và webhook</h2><StatusBadge tone="neutral">Chưa có API cho nền tảng này</StatusBadge></div><p className="text-sm leading-6 text-graphite">Backend hiện không cung cấp capability report, webhook subscription hay thao tác cấu hình cho {channel.name}. Trạng thái operation không được suy ra từ kết nối.</p></Card>
  </div>;

  return <div className="grid min-w-0 gap-4">
    <ShopifyIntegrationPanel channelId={channel.id} canManage={canManage} onUpdated={onUpdated} statusValue={status} statusLoading={statusLoading} onStatusChange={onStatusChange} showMappingImport={false} />
    <ShopifyCapabilityPanel channelId={channel.id} canManage={canManage} />
  </div>;
}

function Fact({ label, value }: { label: string; value: string }) { return <div className="min-w-0"><dt className="text-caption text-graphite">{label}</dt><dd className="mt-1 break-words text-sm font-medium text-on-surface">{value}</dd></div>; }
function formatTime(value?: string): string { if (!value) return 'Chưa có'; const date = new Date(value); return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'medium', timeStyle: 'short' }); }
