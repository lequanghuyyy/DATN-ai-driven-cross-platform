import { StatusBadge } from '../../../components/common/StatusBadge';
import type { Channel } from '../../../api/channels';
import type { ShopifyStatus } from '../../../api/shopify';
import { channelWorkspaceTabs, type ChannelWorkspaceTab } from './ChannelWorkspaceTabs';

export function ChannelWorkspaceHeader({ channel, activeTab, shopifyStatus }: {
  channel: Channel;
  activeTab: ChannelWorkspaceTab;
  shopifyStatus: ShopifyStatus | null;
}) {
  const isShopify = channel.code === 'shopify' && shopifyStatus?.channel_id === channel.id;
  const connected = isShopify ? shopifyStatus.connected : channel.status === 'connected';
  const status = connected ? 'Đang hoạt động' : channel.status === 'error' ? 'Cần kiểm tra' : channel.status === 'syncing' ? 'Đang cập nhật' : 'Chưa kết nối';
  const tone = connected ? 'success' : channel.status === 'error' ? 'danger' : channel.status === 'syncing' ? 'warning' : 'neutral';
  const title = isShopify && shopifyStatus.shop_name ? shopifyStatus.shop_name : channel.name;
  const activeLabel = channelWorkspaceTabs.find((tab) => tab.id === activeTab)?.label ?? 'Tổng quan';
  return <header className="flex min-h-[76px] min-w-0 flex-wrap items-center justify-between gap-3 border-b border-outline-variant/50 pb-4">
    <div className="min-w-0"><span id="channel-section-heading" className="sr-only">{activeLabel} · {title}</span><div className="flex flex-wrap items-center gap-3"><h1 className="truncate font-display text-xl font-bold tracking-tight text-on-surface sm:text-2xl">{title}</h1><StatusBadge tone={tone}>{status}</StatusBadge></div><p className="mt-1 text-sm text-graphite">{platformName(channel.code, channel.type)}</p></div>
  </header>;
}

function platformName(code: string, type: string) { const names: Record<string, string> = { shopify: 'Shopify', woocommerce: 'WooCommerce', ebay: 'eBay', shopee: 'Shopee', tiktok: 'TikTok Shop', simulator: 'TikTok Shop' }; return names[code] ?? names[type] ?? type; }
