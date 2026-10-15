import { useEffect, useState, useTransition } from 'react';
import { href, navigate } from '../../app/routes';
import { StatusBadge } from '../../components/common/StatusBadge';
import { EmptyState, ErrorState, LoadingState } from '../../components/common/ScreenState';
import { Button } from '../../components/ui/Button';
import { Card } from '../../components/ui/Card';
import { Input } from '../../components/ui/Input';
import { Tabs, type TabItem } from '../../components/ui/Tabs';
import { listReceipts, type ReceiptSummary } from '../../api/receipts';

const statusPresentation: Record<string, { label: string; tone: 'neutral' | 'warning' | 'success' | 'danger' }> = {
  DRAFT: { label: 'Bản nháp', tone: 'neutral' },
  PARTIALLY_RECEIVED: { label: 'Nhận một phần', tone: 'warning' },
  RECEIVED: { label: 'Đã hoàn tất', tone: 'success' },
  CANCELLED: { label: 'Đã hủy', tone: 'danger' },
};

const statusTabs: readonly TabItem<string>[] = [
  { value: 'all', label: 'Tất cả' },
  { value: 'DRAFT', label: 'Bản nháp' },
  { value: 'PARTIALLY_RECEIVED', label: 'Nhận một phần' },
  { value: 'RECEIVED', label: 'Đã hoàn tất' },
  { value: 'CANCELLED', label: 'Đã hủy' },
];

function formatTime(iso: string): string {
  try {
    return new Intl.DateTimeFormat('vi-VN', {
      dateStyle: 'medium',
      timeStyle: 'short',
      timeZone: 'Asia/Singapore',
    }).format(new Date(iso));
  } catch {
    return iso;
  }
}

export function ReceiptsPage() {
  const [receipts, setReceipts] = useState<ReceiptSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [nextCursor, setNextCursor] = useState<string | undefined>();
  const [status, setStatus] = useState<string>('all');
  const [query, setQuery] = useState('');
  const [, startTransition] = useTransition();

  const loadData = async (cursorVal?: string) => {
    try {
      if (cursorVal) setLoadingMore(true);
      else {
        setLoading(true);
        setError(null);
      }

      const res = await listReceipts({
        limit: 20,
        cursor: cursorVal,
        status: status === 'all' ? undefined : (status as 'DRAFT' | 'PARTIALLY_RECEIVED' | 'RECEIVED' | 'CANCELLED'),
        query: query.trim() || undefined,
      });

      if (cursorVal) {
        setReceipts((prev) => [...prev, ...res.items]);
      } else {
        setReceipts(res.items);
      }
      setNextCursor(res.nextCursor);
    } catch (err) {
      setError(err);
    } finally {
      setLoading(false);
      setLoadingMore(false);
    }
  };

  useEffect(() => {
    void loadData();
  }, [status]);

  const handleSearchSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    void loadData();
  };

  return (
    <section className="mx-auto flex w-full max-w-[1240px] flex-col gap-7 py-8">
      <header className="flex flex-col justify-between gap-5 md:flex-row md:items-end">
        <div className="min-w-0">
          <div className="mb-2 flex flex-wrap items-center gap-2 font-body text-caption">
            <span className="font-semibold uppercase tracking-[0.16em] text-graphite">Inbound logistics</span>
            <span className="size-1.5 rounded-full bg-traffic-maximize motion-safe:animate-pulse" aria-hidden="true" />
            <span className="font-semibold text-badge-progress-text">PostgreSQL Transaction</span>
          </div>
          <h1 className="whitespace-nowrap font-display text-2xl sm:text-3xl lg:text-headline-md font-bold tracking-tight text-on-surface">
            Quản lý nhập hàng
          </h1>
          <p className="mt-1 max-w-3xl font-body text-body-sm leading-5 text-on-surface-variant">
            Tạo phiếu nhập từ nhà cung cấp, kiểm đếm hàng thực tế và xác nhận tăng tồn kho on-hand chính xác.
          </p>
        </div>
        <div className="flex shrink-0 flex-wrap gap-2">
          <Button
            onClick={() => navigate(href({ name: 'receipt-create' }))}
            leadingIcon={<span className="material-symbols-outlined text-lg" aria-hidden="true">add</span>}
          >
            Tạo phiếu nhập mới
          </Button>
        </div>
      </header>

      <div className="grid gap-4 sm:flex sm:items-center sm:justify-between">
        <Tabs items={statusTabs} value={status} onValueChange={(val) => startTransition(() => setStatus(val))} ariaLabel="Lọc theo trạng thái" />
        <form onSubmit={handleSearchSubmit} className="flex gap-2 sm:w-80">
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Tìm mã phiếu, nhà cung cấp…"
            leading={<span className="material-symbols-outlined text-base">search</span>}
            className="w-full"
          />
          <Button variant="secondary" type="submit" size="sm">
            Tìm
          </Button>
        </form>
      </div>

      {loading ? (
        <LoadingState label="Đang tải danh sách phiếu nhập…" />
      ) : error ? (
        <ErrorState error={error} retry={() => void loadData()} />
      ) : receipts.length === 0 ? (
        <Card className="grid gap-3 p-8 text-center place-items-center">
          <span className="material-symbols-outlined text-4xl text-graphite">inventory_2</span>
          <EmptyState
            title="Chưa có phiếu nhập nào"
            detail={status !== 'all' || query ? 'Không có phiếu nhập nào khớp với bộ lọc hiện tại.' : 'Bắt đầu bằng việc tạo phiếu nhập kho đầu tiên cho cửa hàng.'}
          />
          {status === 'all' && !query ? (
            <Button onClick={() => navigate(href({ name: 'receipt-create' }))} className="mt-2">
              Tạo phiếu nhập ngay
            </Button>
          ) : (
            <Button
              variant="secondary"
              onClick={() => {
                setStatus('all');
                setQuery('');
              }}
              className="mt-2"
            >
              Xóa bộ lọc
            </Button>
          )}
        </Card>
      ) : (
        <Card className="overflow-hidden p-0">
          <div className="hidden w-full overflow-x-auto lg:block">
            <table className="w-full min-w-[960px] border-collapse text-left">
              <caption className="sr-only">Danh sách phiếu nhập hàng từ Go API</caption>
              <thead>
                <tr className="h-11 bg-surface-container-low font-body text-caption font-semibold uppercase tracking-wider text-graphite">
                  <th className="px-5" scope="col">Mã phiếu</th>
                  <th className="px-4" scope="col">Nhà cung cấp</th>
                  <th className="px-4" scope="col">Tham chiếu</th>
                  <th className="px-4 text-right" scope="col">Số dòng SKU</th>
                  <th className="px-4 text-right" scope="col">Tiến độ nhận</th>
                  <th className="px-4" scope="col">Trạng thái</th>
                  <th className="px-4" scope="col">Ngày tạo</th>
                  <th className="px-5 text-right" scope="col">Thao tác</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-surface-container font-body text-body-sm">
                {receipts.map((r) => {
                  const s = statusPresentation[r.status] ?? { label: r.status, tone: 'neutral' };
                  const percent = r.total_expected > 0 ? Math.min(100, Math.round((r.total_received / r.total_expected) * 100)) : 0;
                  return (
                    <tr key={r.id} className="transition-colors hover:bg-surface-container-low/60">
                      <td className="px-5 py-3.5">
                        <code className="font-mono text-body-sm font-bold text-on-surface hover:underline cursor-pointer" onClick={() => navigate(href({ name: 'receipt-detail', id: r.id }))}>
                          {r.receipt_number}
                        </code>
                      </td>
                      <td className="px-4 py-3.5 font-semibold text-on-surface">{r.supplier_name}</td>
                      <td className="px-4 py-3.5 font-mono text-caption text-graphite">{r.reference_number || '—'}</td>
                      <td className="px-4 py-3.5 text-right font-semibold tabular-nums text-on-surface">{r.item_count} SKU</td>
                      <td className="px-4 py-3.5 text-right">
                        <span className="font-semibold tabular-nums text-on-surface">
                          {r.total_received} / {r.total_expected}
                        </span>
                        <div className="mt-1 h-1.5 w-24 ml-auto overflow-hidden rounded-full bg-surface-container">
                          <div
                            className={`h-full rounded-full ${r.status === 'RECEIVED' ? 'bg-traffic-maximize' : r.status === 'PARTIALLY_RECEIVED' ? 'bg-traffic-minimize' : 'bg-outline-variant'}`}
                            style={{ width: `${percent}%` }}
                          />
                        </div>
                      </td>
                      <td className="px-4 py-3.5">
                        <StatusBadge tone={s.tone}>{s.label}</StatusBadge>
                      </td>
                      <td className="px-4 py-3.5 text-caption text-graphite">{formatTime(r.created_at)}</td>
                      <td className="px-5 py-3.5 text-right">
                        <Button variant="ghost" size="sm" onClick={() => navigate(href({ name: 'receipt-detail', id: r.id }))}>
                          Chi tiết <span className="material-symbols-outlined text-base" aria-hidden="true">arrow_forward</span>
                        </Button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          <div className="grid gap-3 p-4 lg:hidden">
            {receipts.map((r) => {
              const s = statusPresentation[r.status] ?? { label: r.status, tone: 'neutral' };
              return (
                <article key={r.id} className="grid gap-3 rounded-card bg-surface-container-low p-4">
                  <div className="flex items-start justify-between gap-3">
                    <div>
                      <code className="font-mono text-caption font-bold text-on-surface">{r.receipt_number}</code>
                      <strong className="mt-1 block font-body text-body-sm text-on-surface">{r.supplier_name}</strong>
                    </div>
                    <StatusBadge tone={s.tone}>{s.label}</StatusBadge>
                  </div>
                  <div className="flex items-center justify-between font-body text-caption text-graphite">
                    <span>Số lượng: {r.total_received}/{r.total_expected} ({r.item_count} SKU)</span>
                    <span>{formatTime(r.created_at)}</span>
                  </div>
                  <div className="flex justify-end pt-2 border-t border-outline-variant/40">
                    <Button size="sm" variant="secondary" onClick={() => navigate(href({ name: 'receipt-detail', id: r.id }))}>
                      Xem chi tiết
                    </Button>
                  </div>
                </article>
              );
            })}
          </div>

          <footer className="flex flex-col justify-between gap-3 border-t border-outline-variant/50 bg-surface-container-low/50 px-5 py-4 sm:flex-row sm:items-center">
            <span className="font-body text-caption text-graphite">Hiển thị {receipts.length} phiếu nhập</span>
            {nextCursor ? (
              <Button variant="secondary" size="sm" loading={loadingMore} onClick={() => void loadData(nextCursor)}>
                Tải thêm
              </Button>
            ) : null}
          </footer>
        </Card>
      )}
    </section>
  );
}
