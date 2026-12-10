import type { ReactNode } from 'react';
import { ChannelBrandIcon } from '../../../components/common/ChannelBrandIcon';
import { StatusBadge } from '../../../components/common/StatusBadge';
import './ChannelConnectionCard.css';

const platforms = {
  shopify: { name: 'Shopify', detail: 'Website bán hàng' },
  ebay: { name: 'eBay', detail: 'Marketplace · Sandbox' },
  woocommerce: { name: 'WooCommerce', detail: 'Website bán hàng' },
  lazada: { name: 'Lazada', detail: 'Marketplace · Việt Nam' },
  tiki: { name: 'Tiki', detail: 'Marketplace · Việt Nam' },
} as const;

export function ChannelConnectionCard({ platform, status, tone = 'neutral', children, actions }: {
  platform: keyof typeof platforms;
  status: string;
  tone?: 'neutral' | 'success' | 'warning' | 'danger';
  children?: ReactNode;
  actions: ReactNode;
}) {
  const { name, detail } = platforms[platform];
  return <article className="channel-connection-card" data-platform={platform} aria-label={`Kết nối ${name}`}>
    <div className="channel-connection-content">
      <div className="channel-connection-identity">
        <span className="channel-connection-logo" aria-hidden="true"><ChannelBrandIcon code={platform} /></span>
        <div className="min-w-0">
          <h3 className="font-body text-sm font-semibold text-on-surface">{name}</h3>
          <p className="mt-0.5 font-body text-caption text-graphite">{detail}</p>
        </div>
      </div>
      <div className="channel-connection-status"><StatusBadge tone={tone}>{status}</StatusBadge></div>
      {children ? <div className="channel-connection-copy">{children}</div> : null}
    </div>
    <footer className="channel-connection-actions">{actions}</footer>
  </article>;
}
