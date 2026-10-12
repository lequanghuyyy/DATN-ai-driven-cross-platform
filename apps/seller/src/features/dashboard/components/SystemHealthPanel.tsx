import type { Snapshot } from '../../../core/api';
import { cn } from '../../../lib/cn';
import { Card } from '../../../components/ui/Card';

export interface SystemHealthPanelProps {
  snapshot: Snapshot | null;
  loading: boolean;
  error: string;
  checked: string;
  platform: string;
}

export function SystemHealthPanel({ checked, error, loading, platform, snapshot }: SystemHealthPanelProps) {
  const healthy = snapshot?.live.status === 'ok' && snapshot.ready.database === 'up';
  // A stale expiry sweeper does not make the system unhealthy — API and database are both
  // fine — so it is reported on its own line instead of changing the headline. That is the
  // same distinction /health/ready makes, and repeating it here keeps an operator from
  // restarting the API over a background job.
  const sweeper = snapshot?.ready.sweeper;
  const stats = [
    { id: 'api', label: 'GO API', value: loading ? 'Đang kiểm tra' : snapshot?.live.status === 'ok' ? 'Đang hoạt động' : 'Chưa xác nhận', detail: 'GET /health/live' },
    { id: 'database', label: 'POSTGRESQL', value: loading ? 'Đang kiểm tra' : snapshot?.ready.database === 'up' ? 'Đã kết nối' : 'Chưa sẵn sàng', detail: 'GET /health/ready' },
    { id: 'version', label: 'PHIÊN BẢN', value: snapshot?.system.version ?? 'Chưa đọc được', detail: checked ? `Kiểm tra lúc ${checked}` : 'Đang chờ phản hồi API thật' },
    { id: 'sweeper', label: 'DỌN GIỮ CHỖ HẾT HẠN', value: sweeperValue(sweeper, loading), detail: sweeperDetail(sweeper) },
  ] as const;

  return (
    <Card className={cn('overflow-hidden p-0', healthy ? 'ring-badge-progress-text/20' : 'ring-black/5')}>
      <div className={cn('flex flex-col gap-4 border-b border-outline-variant/50 px-5 py-4 sm:flex-row sm:items-center sm:justify-between', healthy ? 'bg-badge-progress-bg/45' : 'bg-surface-container-low')} aria-live="polite" aria-busy={loading}>
        <div className="flex min-w-0 items-start gap-3">
          <span className={cn('material-symbols-outlined grid size-10 shrink-0 place-items-center rounded-full bg-pure-white text-xl', healthy ? 'text-badge-progress-text' : 'text-graphite')} aria-hidden="true">{healthy ? 'check_circle' : 'sensors'}</span>
          <div className="min-w-0">
            <h2 className="whitespace-nowrap font-display text-base font-bold text-on-surface">{loading ? 'Đang kiểm tra hệ thống' : healthy ? 'Backend và database đã kết nối' : 'Cần kiểm tra kết nối'}</h2>
            <p className="mt-1 max-w-3xl font-body text-caption leading-5 text-on-surface-variant">{error || sweeperWarning(sweeper) || (healthy ? 'Go API trả phản hồi thật và PostgreSQL sẵn sàng nhận kết nối.' : snapshot ? 'API đang chạy, nhưng PostgreSQL chưa sẵn sàng.' : 'Chạy các dịch vụ theo README để bắt đầu.')}</p>
          </div>
        </div>
        <span className="shrink-0 rounded-full border border-current/20 px-3 py-1.5 font-body text-caption font-semibold text-graphite">{platform === 'web' ? 'Web runtime' : `Capacitor · ${platform}`}</span>
      </div>
      <div className="grid gap-px bg-outline-variant/40 sm:grid-cols-2 lg:grid-cols-4">
        {stats.map((stat, index) => (
          <article className="bg-pure-white px-5 py-4" key={stat.id}>
            <div className="flex items-center justify-between font-body text-[10px] font-semibold tracking-[0.12em] text-graphite"><span>{stat.label}</span><span>0{index + 1}</span></div>
            <strong className="mt-4 block font-display text-base font-bold text-on-surface">{stat.value}</strong>
            <p className="mt-1 truncate font-mono text-caption text-graphite" title={stat.detail}>{stat.detail}</p>
          </article>
        ))}
      </div>
    </Card>
  );
}

type SweeperState = 'ok' | 'stale' | 'never_run' | undefined;

function sweeperValue(state: SweeperState, loading: boolean): string {
  if (loading) return 'Đang kiểm tra';
  switch (state) {
    case 'ok': return 'Đang giải phóng';
    case 'stale': return 'Ngừng hoạt động';
    case 'never_run': return 'Chưa chạy lần nào';
    default: return 'Không cấu hình';
  }
}

function sweeperDetail(state: SweeperState): string {
  switch (state) {
    case 'ok': return 'GET /health/ready · sweeper=ok';
    case 'stale': return 'Lượt dọn gần nhất đã quá hạn';
    case 'never_run': return 'Lượt dọn đầu tiên chưa hoàn tất';
    default: return 'API không chạy nền dọn giữ chỗ';
  }
}

/**
 * A sweeper warning outranks the generic "everything is fine" line but not a real error.
 * Without it the panel would say "Backend và database đã kết nối" while abandoned holds
 * silently accumulated — which is exactly the failure this field was added to expose.
 */
function sweeperWarning(state: SweeperState): string {
  switch (state) {
    case 'stale': return 'API và database vẫn hoạt động, nhưng nền dọn giữ chỗ hết hạn đã ngừng. Giữ chỗ bị bỏ quên sẽ làm SKU không bán được cho tới khi dọn lại.';
    case 'never_run': return 'Nền dọn giữ chỗ hết hạn chưa hoàn tất lượt nào. Kiểm tra SWEEP_INTERVAL trong cấu hình API.';
    default: return '';
  }
}
