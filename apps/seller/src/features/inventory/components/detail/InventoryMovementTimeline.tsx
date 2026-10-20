import { Button } from '../../../../components/ui/Button';
import { Card } from '../../../../components/ui/Card';
import { ErrorState, LoadingState } from '../../../../components/common/ScreenState';
import type { InventoryAdjustmentLedgerEntry } from '../../../../api/inventory';

function formatTimestamp(value: string): string {
  return new Intl.DateTimeFormat('vi-VN', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'Asia/Ho_Chi_Minh' }).format(new Date(value));
}

function eventLabel(event: string): string {
  return event === 'adjustment' ? 'Điều chỉnh tồn kho' : event;
}

function deltaLabel(delta: number): string {
  return `${delta > 0 ? '+' : ''}${delta}`;
}

export interface InventoryMovementTimelineProps {
  entries: InventoryAdjustmentLedgerEntry[];
  error: unknown;
  loading: boolean;
  onRetry: () => void;
  sku: string;
}

export function InventoryMovementTimeline({ entries, error, loading, onRetry, sku }: InventoryMovementTimelineProps) {
  return (
    <Card className="overflow-hidden p-0">
      <header className="flex flex-col justify-between gap-3 border-b border-outline-variant/50 p-5 sm:flex-row sm:items-center sm:p-6"><div className="min-w-0"><h2 className="whitespace-nowrap font-display text-xl font-bold text-on-surface">Nhật ký thay đổi tồn kho</h2><p className="mt-1 font-body text-body-sm text-graphite">Các lần thay đổi tồn kho, mới nhất ở trên cùng.</p></div><Button variant="secondary" size="sm" onClick={onRetry} loading={loading} className="shrink-0">Làm mới</Button></header>
      {loading ? <div className="p-5"><LoadingState label="Đang tải nhật ký…" /></div> : null}
      {!loading && error ? <div className="p-5"><ErrorState error={error} retry={onRetry} /></div> : null}
      {!loading && !error && entries.length === 0 ? <p className="p-6 font-body text-body-sm text-graphite">SKU này chưa có biến động tồn kho.</p> : null}
      {!loading && !error && entries.length > 0 ? <><div className="hidden overflow-x-auto md:block"><table className="w-full min-w-[860px] border-collapse text-left"><caption className="sr-only">Nhật ký thay đổi tồn kho của {sku}</caption><thead><tr className="h-10 bg-surface-container-low font-body text-caption font-semibold uppercase tracking-wider text-graphite"><th className="px-6">Thời gian</th><th className="px-4">Loại</th><th className="px-4 text-right">Thay đổi</th><th className="px-4 text-right">Trước → Sau</th><th className="px-4 text-right">Có thể bán sau</th><th className="px-6">Lý do</th></tr></thead><tbody className="divide-y divide-surface-container">{entries.map((entry) => <tr className="font-body text-body-sm hover:bg-surface-container-low/50" key={entry.id}><td className="whitespace-nowrap px-6 py-4 text-caption text-graphite">{formatTimestamp(entry.created_at)}</td><td className="px-4 py-4 font-semibold text-on-surface">{eventLabel(entry.event)}</td><td className={`px-4 py-4 text-right font-mono font-bold ${entry.delta < 0 ? 'text-error' : 'text-badge-progress-text'}`}>{deltaLabel(entry.delta)}</td><td className="px-4 py-4 text-right font-mono text-on-surface">{entry.on_hand_before} → {entry.on_hand_after}</td><td className="px-4 py-4 text-right font-mono text-on-surface">{entry.available_to_sell}</td><td className="max-w-xs px-6 py-4 text-on-surface">{entry.reason}</td></tr>)}</tbody></table></div><div className="grid gap-3 p-4 md:hidden">{entries.map((entry) => <article className="grid gap-3 rounded-card bg-surface-container-low p-4" key={entry.id}><div className="flex items-start justify-between gap-3"><div><strong className="font-body text-body-sm text-on-surface">{eventLabel(entry.event)}</strong><p className="mt-0.5 font-body text-caption text-graphite">{formatTimestamp(entry.created_at)}</p></div><strong className={`font-mono text-body-sm ${entry.delta < 0 ? 'text-error' : 'text-badge-progress-text'}`}>{deltaLabel(entry.delta)}</strong></div><dl className="grid grid-cols-2 gap-3 font-body text-caption"><div><dt className="text-graphite">Tồn kho</dt><dd className="mt-1 font-mono font-semibold text-on-surface">{entry.on_hand_before} → {entry.on_hand_after}</dd></div><div className="text-right"><dt className="text-graphite">Có thể bán sau</dt><dd className="mt-1 font-mono font-semibold text-on-surface">{entry.available_to_sell}</dd></div></dl><p className="font-body text-body-sm text-on-surface-variant">{entry.reason}</p></article>)}</div><footer className="border-t border-outline-variant/50 bg-surface-container-low/50 px-5 py-4 font-body text-caption text-graphite">Hiển thị {entries.length} lần thay đổi.</footer></> : null}
    </Card>
  );
}
