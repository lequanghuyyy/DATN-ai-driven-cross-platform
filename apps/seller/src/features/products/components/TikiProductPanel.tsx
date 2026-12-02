import { useEffect, useState } from 'react';
import { listProductPublications, type ProductChannelPublication } from '../../../api/products';
import { EmptyState, ErrorState, LoadingState } from '../../../components/common/ScreenState';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Tabs, type TabItem } from '../../../components/ui/Tabs';
import { TikiPublicationPanel } from '../../channels/components/TikiPublicationPanel';
import { ProductAllocationPanel } from '../../inventory/components/ProductAllocationPanel';
import { useChannelChanges } from '../../shared/useChannelChanges';
import type { ProductApiDetail } from '../product.detail.api';
import { ChannelPriceManager } from './ChannelPriceManager';
import { ProductPublicationPanel } from './ProductPublicationPanel';
import { TikiInventoryScopePanel } from './TikiInventoryScopePanel';

type Tab = 'publication' | 'price' | 'allocation' | 'history';
const tabs: readonly TabItem<Tab>[] = [
  { value: 'publication', label: 'Đăng sản phẩm' }, { value: 'price', label: 'Giá riêng theo kênh' },
  { value: 'allocation', label: 'Phân bổ tồn đa kênh' }, { value: 'history', label: 'Trạng thái & lịch sử' },
];
const configurationChanged = () => {};

// The product page and channel product drawer use the same operations and Core allocation engine.
export function TikiProductPanel({ product, canWrite, channelId, onRefreshProduct }: {
  product: ProductApiDetail; canWrite: boolean; channelId?: string; onRefreshProduct?: () => void;
}) {
  const [tab, setTab] = useState<Tab>('publication');
  const [channels, setChannels] = useState<ProductChannelPublication[] | null>(null);
  const [error, setError] = useState<unknown>();
  const [revision, setRevision] = useState(0);
  useChannelChanges(channelId, (change) => {
    if (!change.productId || change.productId === product.id) setRevision((value) => value + 1);
  });
  useEffect(() => {
    const controller = new AbortController();
    setError(undefined);
    void listProductPublications(product.id, controller.signal).then((value) => {
      if (!controller.signal.aborted) setChannels(value.channels.filter((item) => item.channel_code === 'tiki' && (!channelId || item.channel_id === channelId)));
    }).catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause); });
    return () => controller.abort();
  }, [product.id, product.productVersion, channelId, revision]);
  if (error) return <ErrorState error={error} retry={() => setRevision((value) => value + 1)} />;
  if (!channels) return <LoadingState label="Đang tải thiết lập sản phẩm Tiki…" />;
  if (!channels.length) return <EmptyState title="Chưa có kênh Tiki" detail="Kết nối Tiki trong Kênh bán để chuẩn bị sản phẩm, thiết lập giá và xem điều kiện phân bổ." />;
  return <section className="grid min-w-0 gap-4" aria-label="Quản lý sản phẩm Tiki">
    {channels.map((channel) => <div key={channel.channel_id} className="grid min-w-0 gap-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div><h3 className="font-display text-lg font-bold text-on-surface">{channel.channel_name} · {product.name}</h3><a href={`/channels/${channel.channel_id}?tab=products`} className="text-sm text-on-surface-variant underline underline-offset-4">Mở workspace Tiki</a></div>
        <StatusBadge tone={channel.connection_state === 'connected' ? 'success' : 'warning'}>{channel.connection_state === 'connected' ? 'Đã kết nối' : 'Cần kiểm tra kết nối'}</StatusBadge>
      </header>
      <Tabs items={tabs} value={tab} onValueChange={setTab} ariaLabel="Tác vụ sản phẩm Tiki" idPrefix={`tiki-product-${channel.channel_id}`} />
      <div role="tabpanel" id={`tiki-product-${channel.channel_id}-panel-${tab}`} aria-labelledby={`tiki-product-${channel.channel_id}-tab-${tab}`} className="min-w-0">
        {tab === 'publication' ? <TikiPublicationPanel productId={product.id} productVersion={product.productVersion} channelId={channel.channel_id} canWrite={canWrite} onConfigurationChange={configurationChanged} showPrices={false} /> : null}
        {tab === 'price' ? <ChannelPriceManager productId={product.id} canWrite={canWrite} channelCodes={['tiki']} /> : null}
        {tab === 'allocation' ? <div className="grid min-w-0 gap-4"><TikiInventoryScopePanel productId={product.id} channelId={channel.channel_id} canWrite={canWrite} onVerified={() => { setRevision((value) => value + 1); onRefreshProduct?.(); }} /><ProductAllocationPanel key={revision} product={product} canExecute={canWrite} onRefreshProduct={onRefreshProduct} /></div> : null}
        {tab === 'history' ? <ProductPublicationPanel productId={product.id} productVersion={product.productVersion} canWrite={canWrite} channelFilter={channel.channel_id} /> : null}
      </div>
    </div>)}
  </section>;
}
