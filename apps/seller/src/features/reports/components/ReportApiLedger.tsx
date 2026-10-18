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
    <div className="flex flex-col gap-1 rounded-card border border-line bg-white p-4">
      <span className="font-body text-caption uppercase tracking-[0.1em] text-graphite">{label}</span>
      <strong className={cn('font-display text-2xl tabular-nums', toneClass)}>{value}</strong>
      <span className="font-body text-body-sm text-graphite">{detail}</span>
    </div>
  );
}

export function ReportApiKpis({ summary }: { summary: ReportSummary }) {
  const { metrics, inventory, sync, drift, currency } = summary;
  return (
    <section aria-label="Chỉ số báo cáo đọc từ Go API" className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
      <Tile label="Đơn hàng" value={count(metrics.order_count)} detail={`${count(metrics.cancelled_orders)} đã hủy trong kỳ`} />
      <Tile label="Sản phẩm bán ra" value={count(metrics.units_sold)} detail={`${count(metrics.units_gross)} trước khi trừ đơn hủy`} />
      <Tile label="Giá trị đơn chưa hủy" value={money(metrics.non_cancelled_order_value_minor, currency)} detail={`Tổng ${money(metrics.gross_order_value_minor, currency)} gồm cả đơn hủy`} />
      <Tile label="Giá trị đơn TB" value={money(summary.average_order_value_minor, currency)} detail="Chia cho số đơn không hủy" />
      <Tile label="Hết tồn" value={count(inventory.out_of_stock)} detail={`Trong ${count(inventory.variant_count)} biến thể đang bán`} tone={inventory.out_of_stock > 0 ? 'warning' : 'neutral'} />
      <Tile label="Sắp hết" value={count(inventory.low_stock)} detail="Tồn bán được nằm trong đệm an toàn" tone={inventory.low_stock > 0 ? 'warning' : 'neutral'} />
      <Tile label="Listing lệch" value={count(drift.drifted)} detail={`${count(drift.awaiting_report)} chưa có kênh báo lại`} tone={drift.drifted > 0 ? 'warning' : 'success'} />
      <Tile label="Sự kiện chết" value={count(sync.dead)} detail={`Trong ${count(sync.event_count)} sự kiện trong kỳ`} tone={sync.dead > 0 ? 'warning' : 'neutral'} />
    </section>
  );
}

export function ReportApiVelocity({ buckets, currency }: { buckets: ReportDayBucket[]; currency: string }) {
  const peak = buckets.reduce((max, bucket) => Math.max(max, bucket.units_sold), 0);
  return (
    <section aria-label="Tốc độ bán theo ngày đọc từ Go API" className="rounded-card border border-line bg-white p-5">
      <h3 className="font-display text-lg font-bold text-on-surface">Tốc độ bán theo ngày</h3>
      <p className="mt-1 font-body text-body-sm text-graphite">
        Một cột cho mỗi ngày trong kỳ, kể cả ngày không có đơn. Thiếu hôm nay sẽ vẽ đường thẳng qua chỗ trống và trông như đang tăng.
      </p>
      <table className="mt-4 w-full text-left font-body text-body-sm">
        <caption className="sr-only">Tốc độ bán theo ngày đọc từ Go API</caption>
        <thead><tr className="text-caption uppercase tracking-[0.1em] text-graphite"><th className="py-2">Ngày</th><th className="py-2">Đơn</th><th className="py-2">Sản phẩm</th><th className="py-2">Giá trị đơn</th></tr></thead>
        <tbody>
          {buckets.map((bucket) => (
            <tr key={bucket.date} className="border-t border-line">
              <td className="py-2">
                <span className="block">{bucket.date}</span>
                {peak > 0 ? (
                  <span className="mt-1 block h-1 w-full max-w-40 rounded-full bg-line">
                    <span className="block h-1 rounded-full bg-brand-primary" style={{ width: `${Math.round((bucket.units_sold / peak) * 100)}%` }} />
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
    </section>
  );
}

export function ReportApiSkuLedger({ skus, currency }: { skus: ReportSkuRow[]; currency: string }) {
  if (skus.length === 0) {
    return <p className="font-body text-body-sm text-graphite">Không có SKU nào bán trong kỳ này.</p>;
  }
  return (
    <table aria-label="Bảng SKU bán chạy đọc từ Go API" className="w-full text-left font-body text-body-sm">
      <caption className="sr-only">Bảng SKU bán chạy đọc từ Go API</caption>
      <thead><tr className="text-caption uppercase tracking-[0.1em] text-graphite"><th className="py-2">SKU</th><th className="py-2">Tên</th><th className="py-2">Nhóm</th><th className="py-2">Đơn</th><th className="py-2">Bán ra</th><th className="py-2">Giá trị đơn</th></tr></thead>
      <tbody>
        {skus.map((row) => (
          <tr key={row.sku} className="border-t border-line">
            <td className="py-2 font-mono text-caption">{row.sku}</td>
            <td className="py-2">{row.name}</td>
            {/* Straight from products.category. Never parsed out of the SKU: "this code looks
                like footwear" is an inference the core refuses to make, and so does this. */}
            <td className="py-2">{row.category === '' ? '—' : row.category}</td>
            <td className="py-2 tabular-nums">{count(row.order_count)}</td>
            <td className="py-2 tabular-nums">{count(row.units_sold)}</td>
            <td className="py-2 tabular-nums">{money(row.non_cancelled_order_value_minor, currency)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function ReportApiChannels({ channels, currency }: { channels: ReportChannelShare[]; currency: string }) {
  return (
    <table aria-label="Giá trị đơn theo kênh đọc từ Go API" className="w-full text-left font-body text-body-sm">
      <caption className="sr-only">Giá trị đơn theo kênh đọc từ Go API</caption>
      <thead><tr className="text-caption uppercase tracking-[0.1em] text-graphite"><th className="py-2">Kênh</th><th className="py-2">Đơn</th><th className="py-2">Bán ra</th><th className="py-2">Giá trị đơn</th><th className="py-2">Tỷ trọng</th></tr></thead>
      <tbody>
        {channels.map((row) => (
          <tr key={row.channel_code} className="border-t border-line">
            <td className="py-2 font-mono text-caption">{row.channel_code}</td>
            <td className="py-2 tabular-nums">{count(row.order_count)}</td>
            <td className="py-2 tabular-nums">{count(row.units_sold)}</td>
            <td className="py-2 tabular-nums">{money(row.non_cancelled_order_value_minor, currency)}</td>
            <td className="py-2 tabular-nums">{count(row.share_pct)}%</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function ReportApiLedger({ inventory, sync, drift }: { inventory: ReportInventoryHealth; sync: ReportSyncHealth; drift: ReportListingDrift }) {
  const rows: [string, number, string][] = [
    ['Tồn thực tế', inventory.on_hand, 'Tổng on_hand trên inventory_balances'],
    ['Đang giữ', inventory.reserved, 'Giữ cho đơn chưa chốt'],
    ['Biến thể có giữ', inventory.with_open_holds, 'Số biến thể đang khoá tồn'],
    ['Sự kiện đã giao', sync.delivered, 'Kênh đã xác nhận nhận'],
    ['Sự kiện đang chờ', sync.pending, 'Trong hàng đợi dispatcher'],
    ['Sự kiện thất bại', sync.failed, 'Đang được thử lại theo backoff'],
    ['Sự kiện chết', sync.dead, 'Đã hết số lần thử, cần người xử lý'],
    ['Chết trước kỳ này', sync.dead_before_period, 'Vẫn chưa được xử lý từ trước'],
    ['Listing đang bán', drift.listing_count, 'Tổng mapping trên kênh hoạt động'],
    ['Listing cơ sở ATS', drift.ats_basis, 'Đối chiếu theo available-to-sell — số kênh được thông báo'],
    ['Listing cơ sở legacy', drift.legacy_basis, 'Dòng cũ đối chiếu theo on_hand gộp, giữ nguyên nghĩa cũ'],
    ['Chưa có listing', drift.unlisted, 'Kênh chưa list biến thể này'],
    ['Kênh chưa báo lại', drift.awaiting_report, 'Đẩy đi nhưng chưa có câu trả lời'],
    ['Sau core', drift.behind_core, 'Listing còn version cũ hơn core'],
  ];
  return (
    <table aria-label="Sức khoẻ tồn kho và đồng bộ đọc từ Go API" className="w-full text-left font-body text-body-sm">
      <caption className="sr-only">Sức khoẻ tồn kho và đồng bộ đọc từ Go API</caption>
      <thead><tr className="text-caption uppercase tracking-[0.1em] text-graphite"><th className="py-2">Chỉ số</th><th className="py-2">Giá trị</th><th className="py-2">Ý nghĩa</th></tr></thead>
      <tbody>
        {rows.map(([label, value, detail]) => (
          <tr key={label} className="border-t border-line">
            <td className="py-2">{label}</td>
            <td className="py-2 tabular-nums">{count(value)}</td>
            <td className="py-2 text-graphite">{detail}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}