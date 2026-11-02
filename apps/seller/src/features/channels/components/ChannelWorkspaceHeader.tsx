import { StatusBadge } from '../../../components/common/StatusBadge';
import type { Channel } from '../../../api/channels';
import { channelErrorMessage } from '../channel-messages';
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
  const simulated = channel.environment === 'simulated' || channel.type === 'simulator';
  return <header className="relative flex min-w-0 flex-wrap items-center justify-between gap-4 border-y border-outline-variant/60 bg-channel-paper px-5 py-5 sm:px-7">
    <span aria-hidden="true" className="absolute bottom-0 left-0 top-0 w-1 bg-octo-ember" />
    <div className="min-w-0"><span id="channel-section-heading" className="sr-only">{activeLabel} · {title}</span><p className="font-body text-[10px] font-bold uppercase tracking-[.16em] text-octo-ember">OctoFlow / Kênh bán</p><div className="mt-1 flex flex-wrap items-center gap-3"><h1 className="truncate font-display text-2xl font-extrabold tracking-[-.035em] text-on-surface sm:text-3xl">{title}</h1><StatusBadge tone={tone}>{status}</StatusBadge>{simulated ? <span className="inline-flex min-h-6 items-center border border-octo-ember/30 bg-white px-2 font-mono text-[10px] font-bold uppercase tracking-wide text-octo-ember">Mô phỏng</span> : <span className="inline-flex min-h-6 items-center border border-outline-variant/70 bg-white px-2 text-[11px] font-semibold text-graphite">{environmentName(channel.environment)}</span>}</div><p className="mt-1 text-sm text-graphite">{platformName(channel.code, channel.type)}{simulated ? ' · dữ liệu mô phỏng, không gửi lên marketplace' : ''}</p>{channel.status === 'error' && channel.last_error ? <p className="mt-2 max-w-2xl text-xs text-error">{channelErrorMessage(channel.last_error)}</p> : null}</div>
  </header>;
}

function platformName(code: string, type: string) { const names: Record<string, string> = { shopify: 'Shopify', woocommerce: 'WooCommerce', ebay: 'eBay', shopee: 'Shopee', tiktok: 'TikTok Shop', simulator: 'Simulator nội bộ' }; return names[code] ?? names[type] ?? type; }
function environmentName(environment: string) { return ({ production: 'Production', sandbox: 'Sandbox', simulated: 'Simulated', development: 'Development Store' } as Record<string, string>)[environment] ?? environment; }
