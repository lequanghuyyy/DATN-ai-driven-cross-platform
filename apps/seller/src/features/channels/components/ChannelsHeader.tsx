import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';

export function ChannelsHeader() {
  return <header className="flex flex-col justify-between gap-5 lg:flex-row lg:items-end"><div><div className="mb-3 flex flex-wrap gap-2"><StatusBadge tone="neutral">Multi-node routing</StatusBadge><StatusBadge tone="warning">marketplace_connected: false</StatusBadge></div><h1 className="font-display text-[clamp(2rem,5vw,3rem)] font-bold tracking-tight text-on-surface">Kênh bán</h1><p className="mt-3 max-w-3xl font-body text-body-sm leading-6 text-on-surface-variant">Bản đồ endpoint, environment và canonical SKU parity cho marketplace, POS và simulation nodes.</p></div><div className="flex flex-wrap gap-2"><Button variant="secondary" disabled title="Chưa có webhook probe API" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">network_ping</span>}>Probe webhooks</Button><Button disabled title="Chưa có channel connect hoặc OAuth API" leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">add</span>}>Kết nối kênh</Button></div></header>;
}
