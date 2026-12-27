import { getAiStockModes, type AiStockModeItem, type AiStockModeReport } from '../../../api/ai';
import { Button } from '../../../components/ui/Button';
import { fmt0 } from '../charts/ChartKit';
import { usePeriodReport } from '../usePeriodReport';

export const isResplit = (item: AiStockModeItem) =>
  item.resplit && item.current_mode === 'split' && item.recommended_mode === 'split';

export const needsChange = (item: AiStockModeItem) =>
  !item.simulated && item.reason === 'cost_rule' && (item.current_mode !== item.recommended_mode || isResplit(item)) &&
  (item.status === 'suggested' || item.status === 'failed');

const isCount = (value: number | null | undefined): value is number => value != null && Number.isSafeInteger(value) && value >= 0;

/** The shop counter when the advice also decides its part; a quota someone fixed by hand is not up for division. */
export const dividedCounter = (item: AiStockModeItem) => (item.counter?.managed_by === 'advice' ? item.counter : undefined);

export function hasPreview(item: AiStockModeItem) {
  const counter = dividedCounter(item);
  const parts = [...item.channels, ...(counter ? [counter] : [])].map((seller) => seller.quota_if_split);
  return item.channels.length >= 1 && item.channels.length <= 4 && item.channels.length + (item.counter ? 1 : 0) >= 2 && item.stock > 0 &&
    item.channels.every((channel) => isCount(channel.quota_now)) &&
    (item.recommended_mode === 'shared' || (
      parts.every(isCount) && parts.reduce<number>((sum, part) => sum + (part ?? 0), 0) === item.stock
    ));
}

export const modeSetting = {
  suggest: 'Chỉ gợi ý · Quản trị viên duyệt',
  restock: 'AI tự áp dụng khi nhập hàng',
  auto: 'AI tự áp dụng mỗi sáng và khi nhập hàng',
  off: 'Đang tắt',
};

export function StockOverview({ report, onOpen }: { report: AiStockModeReport; onOpen?: () => void }) {
  const { items, setting, summary } = report;
  const pending = items.filter(needsChange);
  const resplits = pending.filter(isResplit).length;
  const shared = pending.filter((item) => item.recommended_mode === 'shared').length;
  const missing = items.filter((item) => [
    'test_channels', 'unverified_sales', 'insufficient_history', 'no_sales_evidence', 'forecast_unavailable', 'forecast_scope_mismatch', 'quota_unknown',
  ].includes(item.reason)).length;
  const unlisted = items.filter((item) => !item.channels.length).length;
  const sharedNow = items.filter((item) => item.channels.length && item.current_mode === 'shared').length;
  const off = setting.selected === 'off';
  const counts = [
    ['SKU được xét', items.length],
    ['Sang tồn chung', shared],
    ['Sang chia riêng', pending.length - shared - resplits],
    ['Chia lại phần', resplits],
    ['Thiếu dữ liệu · Giữ nguyên', missing],
  ] as const;
  return (
    <section className="grid gap-3 rounded-card border border-outline-variant bg-channel-paper p-4 sm:p-5" role="group" aria-label="Tóm tắt chế độ tồn kho">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="font-display text-lg font-bold text-on-surface">
            {off ? 'Gợi ý tồn kho đang tắt' : !report.current ? 'Gợi ý tồn kho đã lưu' : pending.length ? `${fmt0(pending.length)} SKU cần xem lại` : items.length ? 'Chưa có SKU cần đổi' : 'Chưa có gợi ý tồn kho'}
          </h3>
          <p className="font-body text-caption text-on-surface-variant">
            {onOpen ? `Tồn chung / chia riêng · ${modeSetting[setting.selected]}` :
              `Đang dùng tồn chung ${fmt0(sharedNow)} SKU · Chia riêng ${fmt0(items.length - sharedNow - unlisted)} SKU · Chưa phân bổ ${fmt0(unlisted)} SKU`}
            {summary.applying > 0 ? ` · ${fmt0(summary.applying)} SKU đang cập nhật kênh` : ''}
          </p>
        </div>
        {onOpen ? <Button size="sm" onClick={onOpen}>{off ? 'Xem chế độ tồn' : 'Xem gợi ý tồn kho'} →</Button> : null}
      </div>
      {items.length > 0 ? (
        <dl className="grid grid-cols-2 gap-x-3 gap-y-2 border-t border-outline-variant pt-3 sm:grid-cols-5">
          {counts.map(([label, count]) => (
            <div key={label} className="flex flex-col-reverse justify-end gap-0.5">
              <dt className="font-body text-caption text-on-surface-variant">{label}</dt>
              <dd className="font-display text-xl font-bold tabular-nums text-on-surface">{fmt0(count)}</dd>
            </div>
          ))}
        </dl>
      ) : null}
    </section>
  );
}

export function ForecastStockOverview({ date, onOpen }: { date: string; onOpen: () => void }) {
  const { data, error, reload } = usePeriodReport(getAiStockModes, date);
  if (data) return <StockOverview report={data} onOpen={onOpen} />;
  if (!error) return <p role="status" className="text-body-sm text-graphite">Đang tải gợi ý tồn kho…</p>;
  return (
    <div className="flex flex-wrap items-center gap-2 text-body-sm">
      <p role="alert">Chưa tải được gợi ý tồn kho. {error}</p>
      <Button size="sm" variant="secondary" onClick={reload}>Tải lại gợi ý</Button>
    </div>
  );
}
