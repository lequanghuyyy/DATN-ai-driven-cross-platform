import { useEffect } from 'react';
import { listChannels, type Channel } from '../../../api/channels';
import { href, navigate } from '../../../app/routes';
import { ChannelBrandIcon } from '../../../components/common/ChannelBrandIcon';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import type { DemoMode } from '../../../mocks/mock-api';
import { useApiPage } from '../../shared/useApiPage';
import { ShopifyIntegrationPanel } from '../../channels/components/ShopifyIntegrationPanel';

const providers = [
  { code: 'shopify', name: 'Shopify', description: 'Cửa hàng trực tuyến' },
  { code: 'woocommerce', name: 'WooCommerce', description: 'Website bán hàng' },
  { code: 'lazada', name: 'Lazada', description: 'Sàn thương mại điện tử' },
  { code: 'tiki', name: 'Tiki', description: 'In-house App · chỉ đọc catalog và liên kết SKU' },
] as const;

const environments: Record<string, string> = { production: 'Thực tế', sandbox: 'Thử nghiệm', development: 'Phát triển' };
const statusLabels: Record<string, string> = { connected: 'Đang kết nối', disconnected: 'Chưa kết nối', syncing: 'Đang đồng bộ', error: 'Cần kiểm tra' };
const statusTones: Record<string, 'neutral' | 'success' | 'warning' | 'danger'> = { connected: 'success', disconnected: 'neutral', syncing: 'warning', error: 'danger' };

function lastSync(value?: string) {
  if (!value || Number.isNaN(Date.parse(value))) return 'Chưa có thông tin';
  return new Intl.DateTimeFormat('vi-VN', { dateStyle: 'short', timeStyle: 'short', timeZone: 'Asia/Ho_Chi_Minh' }).format(new Date(value));
}

export function SyncChannels({ mode, canManage }: { mode: DemoMode; canManage: boolean }) {
  const page = useApiPage<Channel>(
    (cursor, signal) => listChannels({ limit: 100, ...(cursor ? { cursor } : {}) }, signal),
    async () => [], mode, 100,
    { fallbackOnError: false, pendingUntilResolved: true, getRowKey: (channel) => channel.id },
  );
  useEffect(() => {
    if (mode === 'default' && page.hasMore && !page.loadingMore && !page.error) page.loadMore();
  }, [mode, page.hasMore, page.loadingMore, page.error, page.loadMore]);

  const incomplete = page.loading || page.loadingMore || page.hasMore;
  const unavailable = Boolean(page.error || page.fixtureError);
  return <section aria-labelledby="sync-channels-title" className="grid gap-4">
    <div className="flex flex-wrap items-end justify-between gap-3">
      <div><h2 id="sync-channels-title" className="font-display text-xl font-bold text-on-surface">Kênh bán của bạn</h2><p className="mt-1 font-body text-body-sm text-graphite">Kiểm tra kết nối và lần cập nhật gần nhất của từng kênh.</p></div>
      <div className="flex flex-wrap gap-2">{mode === 'default' ? <Button variant="secondary" size="sm" onClick={page.refresh}>Làm mới trạng thái</Button> : null}<Button variant="ghost" size="sm" onClick={() => navigate(href({ name: 'channels' }))}>Quản lý kênh bán <span aria-hidden="true">→</span></Button></div>
    </div>
    {mode !== 'default' ? <p role="status" className="font-body text-caption text-graphite">Đang xem dữ liệu demo; trạng thái kết nối thực tế không được hiển thị.</p> : null}
    {unavailable ? <div role="alert" className="flex flex-wrap items-center gap-3 rounded-control border border-outline-variant bg-pure-white p-3 text-body-sm text-on-surface">Không tải đủ trạng thái kênh. <Button size="sm" variant="secondary" onClick={page.refresh}>Thử tải lại</Button></div> : null}
    <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
      {providers.filter((provider) => mode === 'default' || provider.code !== 'tiki').map((provider) => {
        const channels = page.rows.filter((channel) => channel.code.toLowerCase() === provider.code && channel.environment !== 'simulated' && channel.type !== 'simulator');
        return <article key={provider.code} className="flex min-w-0 flex-col rounded-card border border-outline-variant/60 bg-pure-white p-5 shadow-card">
          <div className="flex items-center gap-3"><span className="grid size-12 shrink-0 place-items-center rounded-control bg-surface-container-low"><ChannelBrandIcon code={provider.code} /></span><div className="min-w-0"><h3 className="font-display text-lg font-bold text-on-surface">{provider.name}</h3><p className="font-body text-caption text-graphite">{provider.description}</p></div></div>
          <div className="mt-5 flex flex-1 flex-col gap-3 border-t border-outline-variant/50 pt-4">
            {mode !== 'default' ? <p className="text-body-sm text-graphite">Trạng thái kết nối không có trong dữ liệu demo.</p> : channels.length ? channels.map((channel) => <div key={channel.id} className="grid gap-2">
              <div className="flex flex-wrap items-center justify-between gap-2"><span className="min-w-0 break-words font-body text-body-sm font-semibold text-on-surface">{channel.name}</span><StatusBadge tone={statusTones[channel.status] ?? 'neutral'}>{statusLabels[channel.status] ?? 'Chưa rõ trạng thái'}</StatusBadge></div>
              <p className="font-body text-caption text-graphite">{environments[channel.environment] ?? 'Môi trường chưa xác định'} · Đồng bộ gần nhất: {lastSync(channel.last_sync)}</p>
              <Button variant="secondary" size="sm" className="justify-self-start" onClick={() => navigate(href({ name: 'channel-detail', id: channel.id }))}>Xem kênh</Button>
            </div>) : <p className="font-body text-body-sm text-graphite">{unavailable ? 'Chưa xác định được trạng thái.' : incomplete ? 'Đang tải trạng thái…' : 'Chưa có cửa hàng kết nối.'}</p>}
            {mode === 'default' && !channels.length && !incomplete && !unavailable ? <Button variant="secondary" size="sm" className="self-start" onClick={() => navigate(href({ name: 'channels' }))}>Kết nối kênh</Button> : null}
          </div>
        </article>;
      })}
    </div>
    {mode === 'default' ? <details className="rounded-card border border-outline-variant/60 bg-pure-white p-4"><summary className="cursor-pointer font-body text-body-sm font-semibold text-on-surface">Công cụ kết nối Shopify</summary><div className="mt-4"><ShopifyIntegrationPanel canManage={canManage} onUpdated={page.refresh} /></div></details> : null}
  </section>;
}
