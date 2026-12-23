import { clsx as cn } from 'clsx';
import type { AiStockMode, AiStockModeItem } from '../../../api/ai';
import { channelCodeLabel } from '../../inventory/allocation.presentation';
import { fmt0 } from '../charts/ChartKit';

const tints = ['bg-secondary-fixed', 'bg-surface-container-highest', 'bg-surface-container', 'bg-surface-container-high'];

/** How one product's stock is offered: one bar everyone sells from, or one part per channel. */
function Bar({ item, mode, side, label }: { item: AiStockModeItem; mode: AiStockMode; side: 'now' | 'next'; label: string }) {
  const parts = item.channels.map((channel) => ({
    key: channel.listing_id,
    name: channelCodeLabel(channel.channel),
    units: side === 'now' ? channel.quota_now : channel.quota_if_split ?? channel.quota_now,
  })).sort((a, b) => a.name.localeCompare(b.name, 'vi'));
  return (
    <div className="grid min-w-0 gap-1">
      <p className={cn('font-body text-caption', side === 'next' ? 'font-semibold text-on-surface' : 'text-graphite')}>{label}</p>
      {mode === 'shared' ? (
        <p className="flex min-h-11 items-center gap-2 rounded-control bg-badge-progress-bg px-3 font-body text-body-sm text-badge-progress-text">
          <strong className="font-display text-lg tabular-nums">{fmt0(item.stock)}</strong>
          <span className="min-w-0">cái, cả {parts.length} kênh cùng bán</span>
        </p>
      ) : (
        <ul className="flex min-w-0 gap-1">
          {parts.map((part, index) => (
            <li key={part.key} style={{ flexGrow: Math.max(part.units, 0.01) }}
              className={cn('flex min-h-11 min-w-0 basis-20 items-center gap-2 rounded-control px-3 font-body text-body-sm text-on-surface', tints[index % tints.length])}>
              <strong className={cn('font-display text-lg tabular-nums', part.units === 0 ? 'text-error' : '')}>{fmt0(part.units)}</strong>
              <span className="min-w-0 truncate text-caption">{part.name}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function ChannelSplitBar({ item }: { item: AiStockModeItem }) {
  return (
    <div className="grid min-w-0 gap-3 sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] sm:items-end">
      <Bar item={item} mode={item.current_mode} side="now" label="Đang bán" />
      <span className="material-symbols-outlined hidden pb-2.5 text-xl text-graphite sm:block" aria-hidden="true">arrow_forward</span>
      <Bar item={item} mode={item.recommended_mode} side="next" label="AI gợi ý" />
    </div>
  );
}
