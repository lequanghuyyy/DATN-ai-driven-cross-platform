import { Card } from '../../../components/ui/Card';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import type { Channel, ChannelMapping } from '../../../api/channels';

const pushLabels: Record<string, string> = {
  never: 'Chưa gửi lần nào',
  unknown: 'Đã gửi, chưa có phản hồi',
  superseded: 'Core đã đổi, chưa gửi lại',
  current: 'Đã đồng bộ',
};

const pushTone: Record<string, 'neutral' | 'success' | 'warning' | 'danger'> = {
  never: 'neutral',
  unknown: 'warning',
  superseded: 'warning',
  current: 'success',
};

function number(value: number | null | undefined): string {
  return value === null || value === undefined ? '—' : value.toLocaleString('vi-VN');
}

/**
 * The reconciliation ledger.
 *
 * Three numbers per row: what the core holds, what we last pushed, and what the channel says
 * it holds. The whole screen exists to make those three comparable, and `drifted` is computed
 * SERVER-side so every client classifies the same row the same way — re-deriving the rule in
 * the browser is how two screens end up disagreeing about whether a shop is in sync.
 *
 * A NULL core quantity renders as "—" and not as zero. A variant whose balance row is missing
 * is a broken row, and rendering it as sold out would hide the exact thing this screen is
 * built to surface.
 */
export function ChannelApiMappingLedger({ mappings }: { mappings: ChannelMapping[] }) {
  const drifted = mappings.filter((mapping) => mapping.drifted).length;
  return (
    <div className="grid gap-4">
      <Card className="overflow-hidden p-0">
        <header className="flex flex-col justify-between gap-2 border-b border-outline-variant/50 px-5 py-4 sm:flex-row sm:items-center">
          <div>
            <h2 className="font-display text-lg font-bold text-on-surface">Sổ đối soát SKU</h2>
            <p className="mt-1 font-body text-caption text-graphite">
              {mappings.length} dòng · lệch: {drifted} · nguồn GET /api/v1/channels/{'{'}channelId{'}'}/mappings
            </p>
          </div>
        </header>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[980px] border-collapse text-left">
            <caption className="sr-only">Đối soát tồn giữa core và kênh bán</caption>
            <thead>
              <tr className="h-11 bg-surface-container-low font-body text-caption font-semibold uppercase tracking-wider text-graphite">
                <th className="px-5">SKU kênh</th>
                <th className="px-3">Canonical SKU</th>
                <th className="px-3 text-right">Core</th>
                <th className="px-3 text-right">Đã gửi</th>
                <th className="px-3 text-right">Kênh báo</th>
                <th className="px-3">Giao</th>
                <th className="px-5 text-right">Version</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-surface-container">
              {mappings.map((mapping) => (
                <tr key={mapping.id} className="font-body text-body-sm">
                  <td className="px-5 py-3">
                    <code className="font-mono text-on-surface">{mapping.external_sku}</code>
                    {!mapping.listed ? <span className="mt-1 block font-body text-[10px] uppercase text-graphite">chưa list</span> : null}
                  </td>
                  <td className="px-3 py-3">
                    <code className="font-mono text-on-surface-variant">{mapping.canonical_sku}</code>
                    {!mapping.variant_is_active ? <span className="mt-1 block font-body text-[10px] uppercase text-graphite">inactive</span> : null}
                  </td>
                  <td className="px-3 py-3 text-right tabular-nums text-on-surface-variant">{number(mapping.core_on_hand)}</td>
                  <td className="px-3 py-3 text-right tabular-nums text-on-surface-variant">{number(mapping.pushed_on_hand)}</td>
                  <td className="px-3 py-3 text-right tabular-nums">
                    <span className={mapping.drifted ? 'font-semibold text-apricot' : 'text-on-surface-variant'}>{number(mapping.reported_on_hand)}</span>
                  </td>
                  <td className="px-3 py-3">
                    <StatusBadge tone={pushTone[mapping.push_state] ?? 'neutral'}>{pushLabels[mapping.push_state] ?? mapping.push_state}</StatusBadge>
                  </td>
                  <td className="px-5 py-3 text-right font-mono text-caption text-graphite">
                    {mapping.core_version ?? '—'} / {mapping.pushed_version}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
      <Card className="grid gap-2 p-5" variant="muted">
        <h3 className="font-display text-base font-bold text-on-surface">Cách đọc lệch</h3>
        <p className="font-body text-caption leading-5 text-graphite">
          <strong className="text-on-surface">Lệch</strong> nghĩa là kênh đang giữ số khác với core hoặc khác với
          những gì ta đã gửi. <strong className="text-on-surface">Trễ</strong> nghĩa là core đã đổi nhưng chưa gửi
          lại — hai việc khác nhau và sửa bằng hai cách khác nhau: gửi lại không chữa được một kênh đang giữ sai số.
          Đối chiếu không bao giờ sửa tồn core, vì bằng chứng của lệch chính là thứ mà đối chiếu phá hủy.
        </p>
      </Card>
    </div>
  );
}

export function ChannelApiHeader({ channel, onBack }: { channel: Channel; onBack: () => void }) {
  return (
    <Card className="grid gap-3 p-5" variant="muted">
      <div className="flex items-start justify-between gap-3">
        <div>
          <h1 className="font-display text-xl font-bold text-on-surface">{channel.name}</h1>
          <code className="font-mono text-caption text-graphite">{channel.code}</code>
        </div>
        <StatusBadge tone={channel.status === 'connected' ? 'success' : channel.status === 'error' ? 'danger' : 'neutral'}>
          {channel.status}
        </StatusBadge>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button variant="ghost" size="sm" onClick={onBack}>← Kênh bán</Button>
      </div>
      {channel.last_error ? (
        <p className="font-body text-caption text-graphite">Lý do: <strong className="text-on-surface">{channel.last_error}</strong></p>
      ) : null}
    </Card>
  );
}
