import { Card } from '../../../components/ui/Card';
import { StatusBadge } from '../../../components/common/StatusBadge';
import { Button } from '../../../components/ui/Button';
import type { Channel, ChannelMapping } from '../../../api/channels';

const pushLabels: Record<string, string> = {
  never: 'Chưa gửi lần nào',
  unknown: 'Đã gửi, chưa có phản hồi',
  superseded: 'Tồn kho đã đổi, chưa gửi lại',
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
 * The three reconciliation numbers, on the basis the row was written with.
 *
 * An ATS row is compared on what a buyer can actually buy (core on_hand minus reserved minus
 * safety buffer) against the pushed and reported quantity. A legacy row is compared on gross
 * on_hand, exactly as it was before the ATS change — reading its old numbers as sellable would
 * flag every historical row as drift. "Core" stays NULL when the balance is missing, so a
 * broken row renders as "—" rather than a sold-out zero.
 */
function reconciliation(mapping: ChannelMapping): { globalATS: number | null; target: number | null; sent: number | null; reported: number | null } {
  if (mapping.quantity_basis === 'ats') {
    const globalATS = mapping.core_on_hand == null || mapping.core_reserved == null || mapping.core_safety_buffer == null
      ? null
      : Math.max(0, mapping.core_on_hand - mapping.core_reserved - mapping.core_safety_buffer);
    return {
      globalATS,
      target: mapping.target_quantity ?? globalATS,
      sent: mapping.pushed_quantity ?? null,
      reported: mapping.reported_quantity ?? null,
    };
  }
  return { globalATS: mapping.core_on_hand ?? null, target: null, sent: mapping.pushed_on_hand ?? null, reported: mapping.reported_on_hand ?? null };
}

/**
 * The reconciliation ledger.
 *
 * Three numbers per row: what the core holds, what we last pushed, and what the channel says
 * it holds. The whole screen exists to make those three comparable, and `drifted` is computed
 * SERVER-side so every client classifies the same row the same way — re-deriving the rule in
 * the browser is how two screens end up disagreeing about whether a shop is in sync.
 *
 * The basis is shown per row because the numbers mean different things on different bases: a
 * row still on 'legacy' is holding gross on_hand numbers from before the ATS change, and a
 * reader who compared it against an ATS row's figure would be comparing a gross number with a
 * sellable one.
 *
 * A NULL core quantity renders as "—" and not as zero. A variant whose balance row is missing
 * is a broken row, and rendering it as sold out would hide the exact thing this screen is
 * built to surface.
 */
export function ChannelApiMappingLedger({ mappings }: { mappings: ChannelMapping[] }) {
  const drifted = mappings.filter((mapping) => mapping.drifted).length;
  const ats = mappings.filter((mapping) => mapping.quantity_basis === 'ats').length;
  return (
    <div className="grid gap-4">
      <Card className="overflow-hidden p-0">
        <header className="flex flex-col justify-between gap-2 border-b border-outline-variant/50 px-5 py-4 sm:flex-row sm:items-center">
          <div>
            <h2 className="font-display text-lg font-bold text-on-surface">Sổ đối soát SKU</h2>
            <p className="mt-1 font-body text-caption text-graphite">
              {mappings.length} dòng · lệch: {drifted} · tính theo số có thể bán: {ats}
            </p>
          </div>
        </header>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[1080px] border-collapse text-left">
            <caption className="sr-only">Đối soát tồn kho giữa hệ thống và kênh bán</caption>
            <thead>
              <tr className="h-11 bg-surface-container-low font-body text-caption font-semibold uppercase tracking-wider text-graphite">
                <th className="px-5">SKU trên kênh</th>
                <th className="px-3">SKU nội bộ</th>
                <th className="px-3">Cơ sở</th>
                <th className="px-3 text-right">Hệ thống</th>
                <th className="px-3 text-right">Giới hạn listing</th>
                <th className="px-3 text-right">Đã gửi</th>
                <th className="px-3 text-right">Kênh báo</th>
                <th className="px-3">Gửi</th>
                <th className="px-5 text-right">Phiên bản</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-surface-container">
              {mappings.map((mapping) => {
                const { globalATS, target, sent, reported } = reconciliation(mapping);
                const isATS = mapping.quantity_basis === 'ats';
                return (
                  <tr key={mapping.id} className="font-body text-body-sm">
                    <td className="px-5 py-3">
                      <code className="font-mono text-on-surface">{mapping.external_sku}</code>
                      {!mapping.listed ? <span className="mt-1 block font-body text-[10px] uppercase text-graphite">chưa đăng bán</span> : null}
                    </td>
                    <td className="px-3 py-3">
                      <code className="font-mono text-on-surface-variant">{mapping.canonical_sku}</code>
                      {!mapping.variant_is_active ? <span className="mt-1 block font-body text-[10px] uppercase text-graphite">ngừng bán</span> : null}
                    </td>
                    <td className="px-3 py-3">
                      <StatusBadge tone={isATS ? 'success' : 'neutral'}>
                        {isATS ? 'Số có thể bán' : 'Tồn kho gộp (cũ)'}
                      </StatusBadge>
                    </td>
                    <td className="px-3 py-3 text-right tabular-nums text-on-surface-variant">{number(globalATS)}</td>
                    <td className="px-3 py-3 text-right tabular-nums text-on-surface-variant">{number(target)}</td>
                    <td className="px-3 py-3 text-right tabular-nums text-on-surface-variant">{number(sent)}</td>
                    <td className="px-3 py-3 text-right tabular-nums">
                      <span className={mapping.drifted ? 'font-semibold text-apricot' : 'text-on-surface-variant'}>{number(reported)}</span>
                    </td>
                    <td className="px-3 py-3">
                      <StatusBadge tone={pushTone[mapping.push_state] ?? 'neutral'}>{pushLabels[mapping.push_state] ?? mapping.push_state}</StatusBadge>
                    </td>
                    <td className="px-5 py-3 text-right font-mono text-caption text-graphite">
                      {mapping.core_version ?? '—'} / {mapping.pushed_version}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </Card>
      <Card className="grid gap-2 p-5" variant="muted">
        <h3 className="font-display text-base font-bold text-on-surface">Cách đọc bảng đối soát</h3>
        <p className="font-body text-caption leading-5 text-graphite">
          <strong className="text-on-surface">Cơ sở</strong> quyết định đọc cặp số nào.
          <strong className="text-on-surface"> Số có thể bán</strong> là số khách mua được: tồn kho trừ hàng đang giữ
          và tồn đệm an toàn. <strong className="text-on-surface">Giới hạn listing</strong> là quota riêng của sản phẩm
          trên kênh, không phải tồn vật lý. <strong className="text-on-surface">Tồn kho gộp (cũ)</strong> là các dòng
          cũ ghi theo tổng tồn kho. <strong className="text-on-surface">Lệch</strong> nghĩa là kênh đang giữ số khác
          với hệ thống hoặc khác với số đã gửi. <strong className="text-on-surface">Trễ</strong> nghĩa là tồn kho đã
          đổi nhưng chưa gửi lại. Đối soát không bao giờ tự sửa tồn kho.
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
          {{ connected: 'Đang kết nối', disconnected: 'Chưa kết nối', syncing: 'Đang đồng bộ', error: 'Lỗi' }[channel.status] ?? channel.status}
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
