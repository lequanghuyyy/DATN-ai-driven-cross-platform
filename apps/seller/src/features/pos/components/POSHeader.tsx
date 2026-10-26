import { cn } from '../../../lib/cn';

export type POSRuntimeStatus = 'checking' | 'connected' | 'offline' | 'demo';

const statusLabels: Record<POSRuntimeStatus, string> = {
  checking: 'Đang kiểm tra kết nối',
  connected: 'Dữ liệu máy chủ · trực tuyến',
  offline: 'Ngoại tuyến · không thể bán',
  demo: 'Dữ liệu minh họa · không thể bán',
};

export function POSHeader({ status }: { status: POSRuntimeStatus }) {
  const connected = status === 'connected';
  return (
    <header className="grid min-w-0 gap-4 rounded-card border border-outline-variant/60 bg-pure-white p-5 shadow-card sm:p-6">
      <div className="flex min-w-0 flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
        <div className="min-w-0">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <h1 className="font-display text-3xl font-bold tracking-tight text-on-surface sm:text-4xl">Bán tại quầy</h1>
            <span className={cn(
              'inline-flex min-h-8 items-center gap-2 rounded-full px-3 py-1 font-body text-caption font-bold',
              connected ? 'bg-badge-progress-bg text-badge-progress-text' : 'bg-surface-container-low text-graphite',
            )} role="status">
              <span className={cn('size-2 shrink-0 rounded-full', connected ? 'bg-traffic-maximize' : 'bg-graphite')} aria-hidden="true" />
              {statusLabels[status]}
            </span>
            <span className="inline-flex min-h-8 items-center gap-1 rounded-full bg-surface-container-low px-3 py-1 font-body text-caption font-semibold text-graphite">
              <span className="material-symbols-outlined text-sm" aria-hidden="true">lock</span>
              Chống gửi trùng
            </span>
          </div>
          <p className="mt-3 max-w-3xl font-body text-body-sm leading-6 text-graphite">
            Chọn hàng từ tồn khả dụng của máy chủ, xác nhận đã nhận tiền, rồi kiểm tra trạng thái đơn và thanh toán.
          </p>
        </div>
      </div>
    </header>
  );
}
