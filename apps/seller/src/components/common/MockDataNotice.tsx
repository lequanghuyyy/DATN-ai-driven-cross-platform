import { cn } from '../../lib/cn';

export type MockDataSource = 'pending' | 'api' | 'fixture' | 'mixed';

export interface MockDataNoticeProps {
  className?: string;
  detail?: string;
  /**
   * Omitted means "this screen is entirely fixture" — the historical behaviour, unchanged.
   * `'api'` turns the badge green, which is the only thing on the page that tells a reader
   * the numbers under it came from the Go backend rather than from a checked-in file.
   */
  source?: MockDataSource;
  /**
   * Accessible name for the landmark. Two notices on one screen with the same name are a real
   * accessibility fault — a screen reader announces two identical regions and the reader cannot
   * tell which panel either is describing — so a screen-level notice may rename itself rather
   * than compete with the per-panel ones it sits above.
   */
  label?: string;
}

const presentation: Record<MockDataSource, { label: string; className: string }> = {
  pending: { label: 'Đang tải', className: 'bg-surface-container text-graphite' },
  // Green, not yellow: the amber "Dữ liệu mẫu" badge on a screen of live numbers would be
  // both wrong and, worse, would train the eye to ignore the badge on screens that ARE fake.
  api: { label: 'Dữ liệu thật', className: 'bg-badge-progress-bg text-badge-progress-text' },
  fixture: { label: 'Dữ liệu mẫu', className: 'bg-badge-blocked-bg text-badge-blocked-text' },
  // Deliberately amber rather than green: mixed is the one state that must never be mistaken
  // for live, because the reader cannot tell which cell came from where.
  mixed: { label: 'Dữ liệu mẫu', className: 'bg-badge-blocked-bg text-badge-blocked-text' },
};

export function MockDataNotice({ className, detail = 'Chưa kết nối API runtime. Không dùng làm bằng chứng marketplace, AI hoặc nghiệp vụ tồn kho.', label, source }: MockDataNoticeProps) {
  const resolved: MockDataSource = source ?? 'fixture';
  const item = presentation[resolved];
  const detailText = resolved === 'api'
    ? detail ?? 'Các số dưới đây đến từ Go API. Kênh bán, sync state và barcode vẫn là fixture.'
    : detail;
  return (
    <aside className={cn('mb-5 flex flex-col gap-1 rounded-card px-5 py-4 font-body text-body-sm sm:flex-row sm:items-baseline sm:gap-3', item.className, className)} aria-label={label ?? 'Trạng thái dữ liệu'}>
      <strong className="shrink-0">{item.label}</strong>
      <span>{detailText}</span>
    </aside>
  );
}
