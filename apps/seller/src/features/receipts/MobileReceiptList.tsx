import type { ReceiptSummary } from '../../api/receipts';
import { Button } from '../../components/ui/Button';
import { Input } from '../../components/ui/Input';
import { cn } from '../../lib/cn';

const statuses: Record<string, { label: string; color: string }> = {
  DRAFT: { label: 'Bản nháp', color: 'bg-surface-container text-on-surface-variant' },
  PARTIALLY_RECEIVED: { label: 'Nhận một phần', color: 'bg-badge-blocked-bg/50 text-badge-blocked-text' },
  RECEIVED: { label: 'Hoàn tất', color: 'bg-badge-progress-bg/70 text-badge-progress-text' },
  CLOSED_SHORT: { label: 'Kết thúc sớm', color: 'bg-badge-blocked-bg/50 text-badge-blocked-text' },
  CANCELLED: { label: 'Đã hủy', color: 'bg-error-container/60 text-on-error-container' },
};

const dateFormat = new Intl.DateTimeFormat('vi-VN', {
  day: '2-digit', month: '2-digit', year: '2-digit', hour: '2-digit', minute: '2-digit',
  timeZone: 'Asia/Ho_Chi_Minh',
});
const count = (value: number) => value.toLocaleString('vi-VN');

export function MobileReceiptList({ receipts, hasMore, loadingMore, onLoadMore, onOpen }: {
  receipts: readonly ReceiptSummary[];
  hasMore: boolean;
  loadingMore: boolean;
  onLoadMore: () => void;
  onOpen: (id: string) => void;
}) {
  return <section aria-label="Phiếu nhập hàng" className="grid min-w-0 gap-3">
    <p className="font-body text-caption text-graphite" aria-live="polite">{count(receipts.length)} phiếu nhập{hasMore ? ' đã tải' : ''}</p>
    {receipts.map(receipt => {
      const status = statuses[receipt.status] ?? { label: receipt.status, color: 'bg-surface-container text-on-surface-variant' };
      const accepted = receipt.total_accepted ?? receipt.total_received;
      const remaining = receipt.total_remaining ?? Math.max(0, receipt.total_expected - receipt.total_received);
      const rejected = receipt.total_rejected ?? 0;
      const inspected = receipt.total_inspected ?? accepted + rejected;
      const attention = (receipt.pending_rejection_count ?? 0) > 0;
      return <article key={receipt.id} data-mobile-receipt className="relative min-w-0 rounded-xl border border-outline-variant/70 bg-pure-white p-3">
        <button type="button" aria-label={`Mở phiếu ${receipt.receipt_number}`} onClick={() => onOpen(receipt.id)} className="absolute inset-0 z-10 min-h-11 rounded-xl text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary active:bg-surface-container-low/30" />
        <div className="pointer-events-none relative grid min-w-0 gap-1.5">
          <div className="flex min-w-0 items-start justify-between gap-2">
            <strong className="min-w-0 break-words font-body text-sm font-bold leading-5 text-on-surface [overflow-wrap:anywhere]">{receipt.receipt_number}</strong>
            <span className="flex shrink-0 items-center gap-1"><span className={cn('whitespace-nowrap rounded-full px-2 py-1 font-body text-caption font-semibold leading-4', status.color)}>{status.label}</span><span className="material-symbols-outlined text-base text-graphite" aria-hidden="true">chevron_right</span></span>
          </div>
          <div className="min-w-0">
            <p className="break-words font-body text-sm font-medium leading-5 text-on-surface">{receipt.supplier_name}</p>
            <p className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 font-body text-caption leading-4 text-graphite"><time dateTime={receipt.created_at}>{dateFormat.format(new Date(receipt.created_at))}</time><span aria-hidden="true">·</span><span>{count(receipt.item_count)} SKU</span></p>
          </div>
          <dl className="grid grid-cols-3 divide-x divide-outline-variant/50 rounded-lg bg-surface-container-low py-1.5">
            <div className="px-2"><dt className="font-body text-caption leading-4 text-graphite">Dự kiến</dt><dd className="mt-1 font-display text-lg font-bold tabular-nums leading-6 text-on-surface">{count(receipt.total_expected)}</dd></div>
            <div className="px-2"><dt className="font-body text-caption leading-4 text-graphite">Đạt chuẩn</dt><dd className="mt-1 font-display text-lg font-bold tabular-nums leading-6 text-badge-progress-text">{count(accepted)}</dd></div>
            <div className="px-2"><dt className="font-body text-caption leading-4 text-graphite">{receipt.status === 'CLOSED_SHORT' ? 'Thiếu' : 'Còn lại'}</dt><dd className={cn('mt-1 font-display text-lg font-bold tabular-nums leading-6', remaining > 0 ? 'text-badge-blocked-text' : 'text-on-surface')}>{count(remaining)}</dd></div>
          </dl>
          {rejected > 0 || attention ? <p className="flex items-start gap-1.5 rounded-md bg-error-container/30 px-2 py-1.5 font-body text-caption leading-4 text-on-error-container"><span className="material-symbols-outlined text-base" aria-hidden="true">error</span><span>Đã kiểm {count(inspected)} · Lỗi/từ chối {count(rejected)}{attention ? ` · ${count(receipt.pending_rejection_count)} cần xử lý` : ''}</span></p> : null}
          {receipt.status === 'CLOSED_SHORT' && receipt.closed_short_reason ? <p className="break-words font-body text-caption leading-4 text-graphite">Lý do kết thúc: {receipt.closed_short_reason}</p> : null}
        </div>
      </article>;
    })}
    {hasMore ? <Button variant="secondary" loading={loadingMore} onClick={onLoadMore} className="min-h-11">Tải thêm phiếu</Button> : null}
  </section>;
}

export function MobileReceiptFilters({ query, status, onQueryChange, onStatusChange, onSearch }: {
  query: string;
  status: string;
  onQueryChange: (value: string) => void;
  onStatusChange: (value: string) => void;
  onSearch: () => void;
}) {
  return <div className="grid gap-2">
    <form className="flex min-w-0 items-center gap-2" onSubmit={event => { event.preventDefault(); onSearch(); }}>
      <div className="min-w-0 flex-1"><Input aria-label="Tìm mã phiếu hoặc nhà cung cấp" value={query} onChange={event => onQueryChange(event.target.value)} placeholder="Mã phiếu, nhà cung cấp…" leading={<span className="material-symbols-outlined text-lg" aria-hidden="true">search</span>} /></div>
      <Button type="submit" variant="secondary" className="min-h-11 px-3">Tìm</Button>
    </form>
    <div className="flex items-center justify-between gap-3">
      <label htmlFor="mobile-receipt-status" className="font-body text-caption text-graphite">Trạng thái</label>
      <select id="mobile-receipt-status" value={status} onChange={event => onStatusChange(event.target.value)} className="min-h-11 min-w-0 max-w-[70%] rounded-control border border-outline-variant bg-pure-white px-3 font-body text-body-sm text-on-surface">
        <option value="all">Tất cả trạng thái</option>
        {Object.entries(statuses).map(([value, presentation]) => <option key={value} value={value}>{presentation.label}</option>)}
      </select>
    </div>
  </div>;
}
