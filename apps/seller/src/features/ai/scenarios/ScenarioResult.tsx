import { Button } from '../../../components/ui/Button';
import type { Preview } from './scenarioApi';
import { dateLabel, names, sum } from './scenarioData';

function save(report: Preview) {
  const link = document.createElement('a');
  link.href = URL.createObjectURL(new Blob([JSON.stringify(report, null, 2)], { type: 'application/json' }));
  link.download = `PA3-SIMULATED-${report.variant.sku}-${report.input.target_date}.json`;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

const num = (n?: number | null) => n == null ? '—' : n.toLocaleString('vi-VN', { maximumFractionDigits: 3 });
const pct = (n?: number | null) => n == null ? '—' : `${num(n * 100)}%`;
const reasons: Record<string, string> = {
  insufficient_history: 'Cần ít nhất 7 ngày liên tiếp.',
  no_sales_evidence: 'Không có chiếc nào bán trong kỳ. Chưa thể ước lượng tỷ trọng.',
  single_listing: 'Cần ít nhất 2 kênh để so sánh hai chế độ tồn.',
  no_stock: 'Không còn tồn khả dụng để chia.',
};

export function ScenarioResult({ report }: { report: Preview }) {
  const { variant, forecast: f, detail: d, input, recommendation, reason } = report;
  const before = report.before_receipt;
  const split = recommendation === 'split';
  const decided = reason === 'cost_rule';
  return <section className="min-w-0 rounded-card border border-outline-variant bg-pure-white p-5" aria-label="Kết quả mô phỏng">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="font-display text-xl font-semibold">Kết quả mô phỏng ngày {dateLabel(input.target_date)}</h2>
      <Button variant="secondary" size="sm" onClick={() => save(report)}>Tải báo cáo JSON</Button>
    </div>
    <p className="mt-2 text-graphite [overflow-wrap:anywhere]">{variant.product_name} · {variant.sku} · {variant.channels.length} kênh {variant.virtual ? 'giả lập' : 'đang liên kết'}</p>
    <div className={before ? 'mt-4 grid gap-3 md:grid-cols-3' : 'mt-4 grid gap-4 sm:grid-cols-2'}>
      <div className="rounded-card bg-surface-container-low p-4">
        <p className="text-caption font-bold text-graphite">AI-01 · Dự báo nhu cầu 24 giờ</p>
        <p className="my-1 text-2xl font-semibold">{f ? `${num(f.expected)} chiếc` : 'Chưa đủ dữ liệu'}</p>
        {f?.fallback_reason && <p>Đang dùng dự báo dự phòng. Lý do · {f.fallback_reason}</p>}
      </div>
      {before && <div className="rounded-card bg-surface-container-low p-4">
        <p className="text-caption font-bold text-graphite">Trước nhập · {variant.budget} chiếc</p>
        <p className="my-1 text-2xl font-semibold">{before.reason !== 'cost_rule' ? 'Chưa đủ điều kiện' : before.recommendation === 'split' ? 'Chia riêng' : 'Tồn chung'}</p>
        {before.reason !== 'cost_rule' && <p>{reasons[before.reason]}</p>}
      </div>}
      <div className={before ? 'rounded-card bg-badge-progress-bg p-4 text-badge-progress-text' : 'rounded-card bg-surface-container-low p-4'}>
        <p className="text-caption font-bold">{before ? `Sau nhập giả lập · ${d.stock} chiếc` : 'Chế độ tồn đề xuất'}</p>
        <p className="my-1 text-2xl font-semibold">{reason === 'single_listing' ? 'Chỉ dự báo' : !decided ? (variant.virtual ? 'Chưa đủ điều kiện' : 'Giữ nguyên') : split ? 'Chia riêng' : 'Tồn chung'}</p>
        {!decided && <p>{reasons[reason] ?? 'Chưa đủ điều kiện so sánh hai chế độ.'}</p>}
      </div>
    </div>
    {before && <p className="mt-3 text-graphite">
      {decided && before.reason === 'cost_rule' && before.recommendation === 'split' && !split
        ? 'AI đề xuất chuyển từ chia riêng về tồn chung. Khi hàng dồi dào hơn, dùng chung giúp tránh bỏ lỡ đơn ở kênh hết hạn mức.'
        : 'Cả hai mốc dùng cùng lịch sử bán.'} Tồn thực tế và hạn mức trên kênh vẫn giữ nguyên.
    </p>}
    {(report.sparse || input.days.length < 28 || f?.low_confidence) && <p className="mt-3 rounded-card bg-badge-blocked-bg p-3 text-badge-blocked-text">{report.sparse ? 'Ít ngày có bán. ' : ''}{input.days.length < 28 && 'Chưa đủ 28 ngày. '}Tỷ trọng có thể thay đổi nhiều theo mẫu.</p>}
    {variant.channels.length > 1 && <>
    <h3 className="mt-5 font-display text-lg font-semibold">{decided ? 'AI-02 · Hạn mức nếu chia riêng' : 'Số liệu theo kênh'}{before && ' sau nhập giả lập'}</h3>
    <div className="mt-2 overflow-x-auto">
      <table className="w-full whitespace-nowrap text-right tabular-nums">
        <thead className="text-caption text-graphite"><tr>{['Kênh', `Đã bán thử (${input.days.length} ngày)`, 'Tỷ trọng ước tính', 'Hiện tại', 'Nếu chung', 'Nếu chia'].map(t => <th className="px-2 py-2 first:sticky first:left-0 first:bg-pure-white first:text-left" key={t}>{t}</th>)}</tr></thead>
        <tbody>{variant.channels.map(c => {
          const row = d.channels.find(l => l.listing_id === c.listing_id);
          return <tr className="border-t border-outline-variant" key={c.channel_id}>
            <th className="sticky left-0 bg-pure-white px-2 py-3 text-left">{names[c.code]}</th>
            <td className="px-2">{sum(report.history_by_channel_id[c.channel_id] ?? [])}</td>
            <td className="px-2">{row?.share ? pct(row.share) : '—'}</td>
            <td className="px-2">{variant.virtual ? '—' : c.quota}</td><td className="px-2">{d.stock}</td>
            <td className="px-2 font-semibold">{row?.quota_if_split ?? '—'}</td>
          </tr>;
        })}</tbody>
      </table>
    </div>
    <p className="mt-2 text-graphite">Khi dùng tồn chung, cả {variant.channels.length} kênh cùng bán từ một quỹ {d.stock} chiếc{before && ' giả lập'}.
      {decided && !split && ' Cột “Nếu chia” chỉ để so sánh.'}</p>
    </>}
    <details className="mt-4 border-t border-outline-variant pt-3">
      <summary className="cursor-pointer font-semibold">Cách tính và giả định</summary>
      <p className="mt-2">AI-01 dự báo tổng số chiếc có thể bán trong 24 giờ tới từ lịch sử của SKU. Giá trị trung bình dự báo có thể là số thập phân.</p>
      {variant.channels.length > 1 && <>
        <p>Tỷ trọng ưu tiên các ngày gần đây. Mỗi 7 ngày lùi về trước, trọng số giảm một nửa. Mỗi kênh được cộng 0,5 trước khi tính tỷ lệ.</p>
        <p>AI-02 dùng dự báo của AI-01 và tỷ trọng từng kênh để tính cột “Nếu chia”. {before ? 'Sau nhập, AI giữ nguyên dự báo và xét lại toàn bộ tồn khả dụng. Nếu hai mức rủi ro gần bằng nhau, AI chọn tồn chung.' : 'Kịch bản giả định kỳ trước dùng tồn chung.'}</p>
      </>}
      <p>Độ trễ đơn cấu hình {num(d.order_delay_seconds)} giây. Đẩy tồn P95 {d.push_delay_measured ? `${num(d.push_delay_seconds)} giây` : 'chưa có số đo'}.</p>
      {report.missing_delay.length > 0 && <p>Chưa đủ mẫu đo cho {report.missing_delay.map(c => names[c]).join(', ')}.</p>}
      <p>Bán vượt kỳ vọng {num(d.expected_oversold)} chiếc · Mất bán kỳ vọng {num(d.expected_lost)} chiếc.</p>
      <p>{input.source !== 'manual' && `Mẫu ${input.seed} · `}{report.generator} · Kho đọc lúc {new Date(report.read_at).toLocaleString('vi-VN')}.</p>
    </details>
  </section>;
}
