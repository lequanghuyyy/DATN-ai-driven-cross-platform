import type { AiStockMode, AiStockModeItem, AiStockModeReport } from '../../../api/ai';
import { Button } from '../../../components/ui/Button';
import { Modal } from '../../../components/ui/Modal';
import { channelCodeLabel } from '../../inventory/allocation.presentation';
import { isResplit } from './StockOverview';
import { fmt0, pct } from '../charts/ChartKit';

export const modeLabel: Record<AiStockMode, string> = { shared: 'Tồn chung', split: 'Chia riêng' };
const day = new Intl.DateTimeFormat('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh', dateStyle: 'short' });

export function periodText(report: AiStockModeReport) {
  return `08:00 ${day.format(new Date(report.period_start))} → 08:00 ${day.format(new Date(report.period_end))} (giờ Việt Nam)`;
}

export function ChannelPreview({ item }: { item: AiStockModeItem }) {
  const scored = item.reason === 'cost_rule';
  const shared = item.recommended_mode === 'shared';
  return (
    <div className="min-w-0">
      <table className="w-full table-fixed text-left font-body text-body-sm">
        <caption className="sr-only">Số lượng của {item.sku} trên từng kênh</caption>
        <thead>
          <tr className="text-caption text-on-surface-variant">
            <th className="w-[44%] py-1.5">Kênh</th>
            <th className="text-right">Trước</th>
            <th className="text-right">Sau</th>
          </tr>
        </thead>
        <tbody>
          {item.channels.map((channel) => {
            const before = channel.quota_now;
            const after = !scored ? before : shared ? item.stock : channel.quota_if_split;
            return (
              <tr key={channel.listing_id} className="border-t border-outline-variant">
                <td className="py-2 [overflow-wrap:anywhere]">
                  {channelCodeLabel(channel.channel)}
                  {scored ? <span className="block text-caption text-graphite">{pct(channel.share)} số bán gần đây</span> : null}
                </td>
                <td className="text-right tabular-nums">{before < 0 ? '—' : fmt0(before)}</td>
                <td className="text-right font-bold tabular-nums">{after == null || after < 0 ? '—' : fmt0(after)}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
      <p className="mt-1 font-body text-caption text-on-surface-variant">
        {!scored ? 'Giữ nguyên số lượng trên từng kênh.' : shared
          ? `Cùng bán từ ${fmt0(item.stock)} sản phẩm. Không cộng số lượng giữa các kênh.`
          : `Tổng số phân bổ là ${fmt0(item.stock)}. Mỗi kênh chỉ bán trong phần của mình.`}
      </p>
    </div>
  );
}

export interface Review {
  report: AiStockModeReport;
  items: AiStockModeItem[];
}

export function StockModeReview({ review, checking, cancel, submit }: {
  review: Review; checking: boolean; cancel: () => void; submit: () => void;
}) {
  const { report, items } = review;
  return (
    <Modal open onClose={cancel} className="min-w-0 overscroll-contain p-4 sm:p-6 [&>footer]:sticky [&>footer]:bottom-0 [&>footer]:bg-pure-white" title={`Duyệt thay đổi cho ${items.length} SKU`}
      description={periodText(report)}
      footer={<>
        <Button variant="secondary" onClick={cancel}>Hủy</Button>
        <Button onClick={submit} disabled={checking}>{checking ? 'Đang kiểm tra…' : `Xác nhận ${items.length} SKU`}</Button>
      </>}>
      <p className="mb-3 font-body text-body-sm">Kiểm tra số lượng trước và sau khi đổi. Xác nhận sẽ gửi yêu cầu cập nhật tồn lên các kênh bán.</p>
      <ol aria-label="SKU đã chọn và số lượng từng kênh" tabIndex={0} className="grid gap-3 rounded-card focus-visible:outline-2 focus-visible:outline-carbon">
        {items.map((item) => (
          <li key={item.variant_id} className="min-w-0 rounded-card border border-outline-variant p-3 [overflow-wrap:anywhere]">
            <p className="font-mono font-bold text-on-surface">{item.sku}</p>
            <p className="font-body text-body-sm">{[item.product_name, item.color, item.size].filter(Boolean).join(' · ')}</p>
            <p className="my-2 font-body text-body-sm font-semibold text-channel-accent-ink">
              {isResplit(item) ? 'Giữ chế độ chia riêng, chia lại phần từng kênh' : `${modeLabel[item.current_mode]} → ${modeLabel[item.recommended_mode]}`}
            </p>
            {item.catch_up ? <p className="text-body-sm">Tính muộn, chỉ áp dụng khi bạn duyệt.</p> : null}
            <p className="mb-2 text-caption text-graphite">Phân bổ {fmt0(item.stock)} online · Chừa {fmt0(item.pos_reserved ?? 0)} cho POS</p>
            <ChannelPreview item={item} />
          </li>
        ))}
      </ol>
    </Modal>
  );
}
