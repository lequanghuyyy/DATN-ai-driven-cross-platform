import type { ReactNode } from 'react';
import { categoryLabel } from '../../../lib/category';
import { channelName } from '../../orders/order.api';
import type { ReportChannelShare, ReportDayBucket, ReportInventoryHealth, ReportListingDrift, ReportSkuRow, ReportSummary, ReportSyncHealth } from '../../../api/reports';
import { cn } from '../../../lib/cn';
import { formatMinor } from '../../../lib/money';

// Every figure below is read off the rows the API returned. Nothing here is a constant, and
// nothing is derived from a SKU string: `category` arrives from products.category because the
// core is the only thing that knows what a SKU is.
//
// Money goes through formatMinor, which lets Intl decide the fraction digits. VND has none, so
// a `/100` here would have shown every đồng amount a hundred times too small — the money bug
// this screen used to carry.
const money = (minor: number, currency: string): string => formatMinor(minor, currency);

const count = (value: number): string => new Intl.NumberFormat('vi-VN').format(value);

function Tile({ label, value, detail, tone = 'neutral' }: { label: string; value: string; detail: string; tone?: 'neutral' | 'warning' | 'success' }) {
  const toneClass = tone === 'warning' ? 'text-badge-blocked-text' : tone === 'success' ? 'text-badge-progress-text' : 'text-on-surface';
  return (
    <div className="flex min-w-0 flex-col gap-1 rounded-lg border border-metric-ink bg-metric-paper p-3 shadow-metric max-sm:shadow-mobile-metric sm:p-4">
      <span className="font-body text-caption uppercase tracking-[0.06em] text-graphite max-sm:min-h-8">{label}</span>
      <strong className={cn('font-display text-lg sm:text-xl font-bold tabular-nums tracking-tight [overflow-wrap:anywhere] 2xl:text-2xl', toneClass)}>{value}</strong>
      <span className="font-body text-body-sm text-graphite">{detail}</span>
    </div>
  );
}

const utcDate = new Intl.DateTimeFormat('vi-VN', { day: '2-digit', month: '2-digit', year: 'numeric', timeZone: 'UTC' });
const localTime = new Intl.DateTimeFormat('vi-VN', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', timeZone: 'Asia/Ho_Chi_Minh' });

export function ReportApiKpis({ summary, categoryFiltered }: { summary: ReportSummary; categoryFiltered: boolean }) {
  const { metrics, inventory, sync, drift, currency } = summary;
  // The API groups orders by UTC day and returns an exclusive upper bound.
  const lastDay = Date.parse(summary.to) - 1;
  return (
    <section aria-label="Chỉ số báo cáo" className="grid grid-cols-1 gap-4 font-body text-body-sm text-graphite">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 className="font-display text-xl font-bold text-on-surface">Bán hàng trong kỳ</h2>
        <p>{utcDate.format(Date.parse(summary.from))} – {utcDate.format(lastDay)} (UTC) · Cập nhật {localTime.format(Date.parse(summary.generated_at))} (giờ Việt Nam)</p>
      </div>
      <div className="grid grid-cols-1 gap-4 min-[360px]:grid-cols-2 xl:grid-cols-4">
        <Tile label="Đơn hàng" value={count(metrics.order_count)} detail={`${count(metrics.cancelled_orders)} đơn đã hủy`} />
        <Tile label="Sản phẩm bán ra" value={count(metrics.units_sold)} detail={`Đã loại ${count(metrics.units_cancelled)} sản phẩm thuộc đơn hủy`} />
        <Tile label="Giá trị đơn chưa hủy" value={money(metrics.non_cancelled_order_value_minor, currency)} detail="Gồm cả đơn chưa thanh toán" />
        <Tile label="Trung bình mỗi đơn" value={metrics.order_count > metrics.cancelled_orders ? money(summary.average_order_value_minor, currency) : '—'} detail="Chỉ tính đơn chưa hủy" />
      </div>
      <div className="grid gap-1 leading-6">
        <p>Tổng tiền hàng trước giảm giá, gồm cả đơn hủy <strong className="text-on-surface">{money(metrics.gross_order_value_minor, currency)}</strong> · {count(metrics.completed_returns)} lượt trả hàng hoàn tất · {count(metrics.returned_sellable_units)} sản phẩm có thể nhập lại kho.</p>
        {categoryFiltered ? <p>Báo cáo tính toàn bộ đơn có sản phẩm thuộc nhóm đã chọn. Bảng SKU chỉ tính sản phẩm trong nhóm.</p> : null}
      </div>
      <div>
        <h2 className="font-display text-xl font-bold text-on-surface">Tồn kho và đồng bộ</h2>
        <p className="mt-1">Tồn kho hiện tại chỉ lọc theo nhóm sản phẩm. Đối soát và đồng bộ tính trên tất cả kênh và nhóm.</p>
      </div>
      <div className="grid grid-cols-1 gap-4 min-[360px]:grid-cols-2 xl:grid-cols-4">
        <Tile label="Biến thể hết hàng" value={count(inventory.out_of_stock)} detail={`Trong ${count(inventory.variant_count)} biến thể đang hoạt động`} tone={inventory.out_of_stock > 0 ? 'warning' : 'neutral'} />
        <Tile label="Biến thể sắp hết" value={count(inventory.low_stock)} detail="Còn hàng nhưng số có thể bán thấp hơn mức tồn đệm" tone={inventory.low_stock > 0 ? 'warning' : 'neutral'} />
        <Tile label="Cần đối soát hiện tại" value={count(drift.drifted)} detail={`Liên kết cần kiểm tra, gồm ${count(drift.awaiting_report)} chưa có phản hồi`} tone={drift.drifted > 0 ? 'warning' : 'success'} />
        <Tile label="Sự kiện cần xử lý" value={count(sync.dead)} detail={`Trong ${count(sync.event_count)} sự kiện phát sinh trong kỳ`} tone={sync.dead > 0 ? 'warning' : 'neutral'} />
      </div>
    </section>
  );
}

function ReportPanel({ title, detail, children }: { title: string; detail: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="min-w-0 rounded-card border border-outline-variant/60 bg-pure-white p-4 sm:p-5">
      <h3 className="font-display text-lg font-bold text-on-surface">{title}</h3>
      <p className="mb-3 mt-1 font-body text-body-sm text-graphite">{detail}</p>
      <div className="overflow-x-auto [&_td:not(:last-child)]:pr-3 [&_th:not(:last-child)]:pr-3 [&_.tabular-nums]:whitespace-nowrap">
        {children}
      </div>
    </section>
  );
}

export function ReportApiVelocity({ buckets, currency }: { buckets: ReportDayBucket[]; currency: string }) {
  const peak = buckets.reduce((max, bucket) => Math.max(max, bucket.units_sold), 0);
  return (
    <ReportPanel title="Bán hàng theo ngày" detail="Ngày tính theo UTC. Sản phẩm và giá trị đơn đã loại đơn hủy.">
      <table className="w-full min-w-[360px] text-left font-body text-body-sm">
        <caption className="sr-only">Tốc độ bán theo ngày</caption>
        <thead><tr className="text-caption uppercase tracking-[0.1em] text-graphite"><th className="py-2">Ngày</th><th className="py-2">Đơn</th><th className="py-2">Sản phẩm</th><th className="py-2">Giá trị đơn</th></tr></thead>
        <tbody>
          {buckets.map((bucket) => (
            <tr key={bucket.date} className="border-t border-outline-variant/60">
              <td className="py-2">
                <span className="block whitespace-nowrap">{utcDate.format(Date.parse(bucket.date))}</span>
                {peak > 0 ? (
                  <span className="mt-1 block h-1 w-full max-w-40 rounded-full bg-line">
                    <span className="block h-1 rounded-full bg-channel-accent-ink" style={{ width: `${Math.round((bucket.units_sold / peak) * 100)}%` }} />
                  </span>
                ) : null}
              </td>
              <td className="py-2 tabular-nums">{count(bucket.order_count)}</td>
              <td className="py-2 tabular-nums">{count(bucket.units_sold)}</td>
              <td className="py-2 tabular-nums">{money(bucket.non_cancelled_order_value_minor, currency)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </ReportPanel>
  );
}

export function ReportApiSkuLedger({ skus, currency }: { skus: ReportSkuRow[]; currency: string }) {
  if (skus.length === 0) {
    return <p className="font-body text-body-sm text-graphite">Không có SKU phù hợp trong kỳ này.</p>;
  }
  return (
    <ReportPanel title="SKU bán chạy" detail="Tối đa 20 SKU theo số lượng bán. Giá trị tính theo từng dòng sản phẩm trên đơn chưa hủy.">
      <table aria-label="Bảng SKU bán chạy" className="w-full min-w-[680px] text-left font-body text-body-sm">
        <caption className="sr-only">Bảng SKU bán chạy</caption>
        <thead><tr className="text-caption uppercase tracking-[0.1em] text-graphite"><th className="py-2">SKU</th><th className="py-2">Tên</th><th className="py-2">Nhóm</th><th className="py-2">Đơn</th><th className="py-2">Bán ra</th><th className="py-2">Giá trị SKU</th></tr></thead>
        <tbody>
          {skus.map((row) => (
            <tr key={row.sku} className="border-t border-outline-variant/60">
              <td className="py-2 font-mono text-caption">{row.sku}</td>
              <td className="py-2">{row.name}</td>
              {/* Straight from products.category. Never parsed out of the SKU: "this code looks
                  like footwear" is an inference the core refuses to make, and so does this. */}
              <td className="py-2">{categoryLabel(row.category)}</td>
              <td className="py-2 tabular-nums">{count(row.order_count)}</td>
              <td className="py-2 tabular-nums">{count(row.units_sold)}</td>
              <td className="py-2 tabular-nums">{money(row.non_cancelled_order_value_minor, currency)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </ReportPanel>
  );
}

export function ReportApiChannels({ channels, currency }: { channels: ReportChannelShare[]; currency: string }) {
  return (
    <ReportPanel title="Giá trị đơn theo kênh" detail="Tỷ trọng dựa trên giá trị đơn chưa hủy trong phạm vi đã chọn.">
      {channels.length === 0 ? <p className="text-body-sm text-graphite">Không có đơn hàng phù hợp trong kỳ này.</p> :
      <table aria-label="Giá trị đơn theo kênh" className="w-full min-w-[400px] text-left font-body text-body-sm">
        <caption className="sr-only">Giá trị đơn theo kênh</caption>
        <thead><tr className="text-caption uppercase tracking-[0.1em] text-graphite"><th className="py-2">Kênh</th><th className="py-2">Đơn</th><th className="py-2">Bán ra</th><th className="py-2">Giá trị đơn</th><th className="py-2">Tỷ trọng</th></tr></thead>
        <tbody>
          {channels.map((row) => (
            <tr key={row.channel_code} className="border-t border-outline-variant/60">
              <td className="py-2">{channelName(row.channel_code)}</td>
              <td className="py-2 tabular-nums">{count(row.order_count)}</td>
              <td className="py-2 tabular-nums">{count(row.units_sold)}</td>
              <td className="py-2 tabular-nums">{money(row.non_cancelled_order_value_minor, currency)}</td>
              <td className="py-2 tabular-nums">{count(row.share_pct)}%</td>
            </tr>
          ))}
        </tbody>
      </table>}
    </ReportPanel>
  );
}

export function ReportApiLedger({ inventory, sync, drift }: { inventory: ReportInventoryHealth; sync: ReportSyncHealth; drift: ReportListingDrift }) {
  const rows: [string, number, string][] = [
    ['Tồn thực tế', inventory.on_hand, 'Tổng số hàng đang có trong kho'],
    ['Đang giữ', inventory.reserved, 'Giữ cho đơn chưa chốt'],
    ['Biến thể có giữ', inventory.with_open_holds, 'Số biến thể đang bị giữ hàng'],
    ['Sự kiện đã xử lý', sync.delivered, 'Có thể gồm sự kiện chưa được kênh nào xác nhận'],
    ['Sự kiện đang chờ', sync.pending, 'Đang chờ xử lý'],
    ['Sự kiện chờ thử lại', sync.failed, 'Gặp lỗi và còn lượt thử tự động'],
    ['Cần xử lý trong kỳ', sync.dead, 'Sự kiện trong kỳ đã dừng thử lại'],
    ['Còn tồn từ trước kỳ', sync.dead_before_period, 'Sự kiện phát sinh trước kỳ vẫn cần xử lý'],
    ['Liên kết SKU', drift.listing_count, 'Tất cả liên kết trên các kênh, kể cả khi đã gỡ bán'],
    ['Theo số có thể bán', drift.ats_basis, 'Liên kết đang đăng bán đối chiếu theo số có thể bán'],
    ['Theo tồn thực tế', drift.legacy_basis, 'Liên kết đang đăng bán đối chiếu theo tồn thực tế'],
    ['Không đăng bán', drift.unlisted, 'Liên kết hiện không đăng bán trên kênh tương ứng'],
    ['Cần đối soát', drift.drifted, 'Số lượng chưa khớp hoặc kênh chưa phản hồi'],
    ['Chưa có phản hồi', drift.awaiting_report, 'Kênh chưa báo số lượng tồn kho'],
    ['Chưa gửi bản mới', drift.behind_core, 'Phiên bản đã gửi cũ hơn phiên bản tồn kho hiện tại'],
  ];
  return (
    <ReportPanel title="Tình trạng tồn kho và đồng bộ" detail="Một sự kiện thay đổi tồn có thể tạo nhiều tác vụ gửi lên kênh. Các sự kiện được tính theo ngày phát sinh.">
      <table aria-label="Tình trạng tồn kho và đồng bộ" className="w-full min-w-[530px] text-left font-body text-body-sm">
        <caption className="sr-only">Tình trạng tồn kho và đồng bộ</caption>
        <thead><tr className="text-caption uppercase tracking-[0.1em] text-graphite"><th className="py-2">Chỉ số</th><th className="py-2">Giá trị</th><th className="py-2">Ý nghĩa</th></tr></thead>
        <tbody>
          {rows.map(([label, value, detail]) => (
            <tr key={label} className="border-t border-outline-variant/60">
              <td className="py-2">{label}</td>
              <td className="py-2 tabular-nums">{count(value)}</td>
              <td className="py-2 text-graphite">{detail}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </ReportPanel>
  );
}
