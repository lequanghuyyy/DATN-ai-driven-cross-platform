import { Card } from '../../../components/ui/Card';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import type { Channel } from '../../../api/channels';

const statusLabels: Record<string, string> = { connected: 'Đang kết nối', disconnected: 'Chưa kết nối', syncing: 'Đang đồng bộ', error: 'Cần xử lý' };
const statusTone: Record<string, 'neutral' | 'success' | 'warning' | 'danger'> = { connected: 'success', disconnected: 'neutral', syncing: 'warning', error: 'danger' };
const typeLabels: Record<string, string> = { marketplace: 'Sàn thương mại điện tử', pos: 'Bán tại quầy', website: 'Website', simulator: 'Kênh giả lập' };
const environmentLabels: Record<string, string> = { simulated: 'Simulator', sandbox: 'Sandbox', production: 'Production', development: 'Development Store' };

function channelStatusLabel(channel: Channel): string {
  const label = statusLabels[channel.status] ?? channel.status;
  return channel.type === 'simulator' || channel.environment === 'simulated' ? `Simulator · ${label}` : label;
}

function timeLabel(value?: string): string {
  if (!value) return 'Chưa có lần đồng bộ';
  const parsed = Date.parse(value);
  return Number.isNaN(parsed) ? 'Chưa có lần đồng bộ' : new Intl.DateTimeFormat('vi-VN', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'Asia/Ho_Chi_Minh' }).format(new Date(parsed));
}

function ChannelIdentity({ channel }: { channel: Channel }) {
  const simulated = channel.type === 'simulator' || channel.environment === 'simulated';
  return <div className="flex min-w-0 items-center gap-3">
    <span className="grid size-11 shrink-0 place-items-center rounded-control bg-surface-container-low font-display text-sm font-bold text-on-surface" aria-hidden="true">
      {simulated ? 'SIM' : channel.code.slice(0, 2).toUpperCase()}
    </span>
    <div className="min-w-0"><strong className="block break-words text-on-surface">{channel.name}</strong><code className="block break-all font-mono text-[10px] text-graphite">{channel.code}</code></div>
  </div>;
}

export function ChannelApiGrid({ channels, onOpen }: { channels: Channel[]; onOpen: (id: string) => void }) {
  const needsAction = channels.filter((channel) => channel.type !== 'simulator' && channel.environment !== 'simulated' && (channel.status === 'error' || channel.status === 'disconnected' || Boolean(channel.last_error))).length;
  return <Card className="min-w-0 overflow-hidden p-0">
    <header className="flex flex-wrap items-end justify-between gap-2 border-b border-outline-variant/50 px-5 py-4">
      <div><h2 className="font-display text-lg font-bold text-on-surface">Danh sách kênh</h2><p className="mt-1 text-caption text-graphite">{channels.length.toLocaleString('vi-VN')} kênh · {needsAction.toLocaleString('vi-VN')} cần xử lý</p></div>
      <span className="font-body text-caption text-graphite">Simulator được tách rõ với shop thật</span>
    </header>
    <div className="hidden overflow-x-auto lg:block">
      <table className="w-full min-w-[880px] border-collapse text-left">
        <caption className="sr-only">Danh sách kênh bán và trạng thái kết nối</caption>
        <thead><tr className="h-11 bg-surface-container-low font-body text-caption font-semibold uppercase tracking-wider text-graphite"><th className="px-5">Kênh / shop</th><th className="px-3">Nền tảng</th><th className="px-3">Môi trường</th><th className="px-3">Kết nối</th><th className="px-3 text-right">SKU mapping</th><th className="px-3">Đồng bộ gần nhất</th><th className="px-5 text-right"><span className="sr-only">Thao tác</span></th></tr></thead>
        <tbody className="divide-y divide-surface-container">{channels.map((channel) => <tr key={channel.id} className="font-body text-body-sm">
          <td className="px-5 py-3"><ChannelIdentity channel={channel} /></td>
          <td className="px-3 py-3 text-on-surface-variant">{typeLabels[channel.type] ?? channel.type}</td>
          <td className="px-3 py-3"><StatusBadge tone={channel.environment === 'simulated' || channel.type === 'simulator' ? 'warning' : 'neutral'}>{environmentLabels[channel.environment] ?? channel.environment}</StatusBadge></td>
          <td className="px-3 py-3"><StatusBadge tone={channel.type === 'simulator' || channel.environment === 'simulated' ? 'warning' : statusTone[channel.status] ?? 'neutral'}>{channelStatusLabel(channel)}</StatusBadge>{channel.last_error ? <span className="mt-1 block max-w-56 text-caption text-error">{channel.last_error}</span> : null}</td>
          <td className="px-3 py-3 text-right tabular-nums text-on-surface-variant">{channel.mapping_count.toLocaleString('vi-VN')}</td>
          <td className="px-3 py-3 text-caption text-graphite">{timeLabel(channel.last_sync)}</td>
          <td className="px-5 py-3 text-right"><Button variant="secondary" size="sm" onClick={() => onOpen(channel.id)}>Quản lý kênh</Button></td>
        </tr>)}</tbody>
      </table>
    </div>
    <div className="grid gap-3 p-3 lg:hidden">{channels.map((channel) => <article key={channel.id} className="grid min-w-0 gap-3 rounded-card border border-outline-variant/50 bg-pure-white p-4">
      <div className="flex min-w-0 items-start justify-between gap-3"><ChannelIdentity channel={channel} /><StatusBadge tone={channel.type === 'simulator' || channel.environment === 'simulated' ? 'warning' : statusTone[channel.status] ?? 'neutral'}>{channelStatusLabel(channel)}</StatusBadge></div>
      <div className="grid grid-cols-2 gap-3 border-t border-outline-variant/50 pt-3 text-caption"><div><span className="block text-graphite">Nền tảng</span><strong className="mt-1 block text-on-surface">{typeLabels[channel.type] ?? channel.type}</strong></div><div><span className="block text-graphite">Môi trường</span><strong className="mt-1 block text-on-surface">{environmentLabels[channel.environment] ?? channel.environment}</strong></div><div><span className="block text-graphite">SKU mapping</span><strong className="mt-1 block tabular-nums text-on-surface">{channel.mapping_count.toLocaleString('vi-VN')}</strong></div><div><span className="block text-graphite">Đồng bộ gần nhất</span><strong className="mt-1 block text-on-surface">{timeLabel(channel.last_sync)}</strong></div></div>
      {channel.last_error ? <p className="break-words text-caption text-error">{channel.last_error}</p> : null}<Button variant="secondary" size="sm" onClick={() => onOpen(channel.id)}>Quản lý kênh</Button>
    </article>)}</div>
  </Card>;
}
