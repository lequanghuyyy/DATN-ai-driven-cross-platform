import { cn } from '../../lib/cn';

export interface MockDataNoticeProps {
  className?: string;
  detail?: string;
}

export function MockDataNotice({ className, detail = 'Chưa kết nối API runtime. Không dùng làm bằng chứng marketplace, AI hoặc nghiệp vụ tồn kho.' }: MockDataNoticeProps) {
  return (
    <aside className={cn('mb-5 flex flex-col gap-1 rounded-card bg-badge-blocked-bg px-5 py-4 font-body text-body-sm text-badge-blocked-text sm:flex-row sm:items-baseline sm:gap-3', className)} aria-label="Trạng thái dữ liệu">
      <strong className="shrink-0">Dữ liệu mẫu</strong>
      <span>{detail}</span>
    </aside>
  );
}
