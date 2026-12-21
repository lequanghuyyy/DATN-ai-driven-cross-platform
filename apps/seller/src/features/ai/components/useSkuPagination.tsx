import { useRef } from 'react';
import { Button } from '../../../components/ui/Button';
import { fmt0 } from '../charts/ChartKit';

export const skuPageSize = 20;

export function useSkuPagination<T>(items: T[], page: number, onPageChange: (next: number) => void) {
  const pagePicker = useRef<HTMLSelectElement>(null);
  const totalPages = Math.max(1, Math.ceil(items.length / skuPageSize));
  const currentPage = Math.min(page, totalPages);
  const offset = (currentPage - 1) * skuPageSize;
  const visible = items.slice(offset, offset + skuPageSize);

  function goToPage(next: number) {
    if (next === currentPage) return;
    onPageChange(next);
    pagePicker.current?.focus({ preventScroll: true });
    pagePicker.current?.scrollIntoView?.({ block: 'start' });
  }

  const picker = totalPages > 1 && (
    <div className="flex flex-wrap items-center justify-between gap-2 text-body-sm tabular-nums">
      <span role="status" className="text-on-surface-variant">
        <strong className="text-on-surface">{fmt0(offset + 1)}–{fmt0(offset + visible.length)}</strong> / {fmt0(items.length)} SKU
      </span>
      <label className="flex items-center gap-2">Trang
        <select ref={pagePicker} aria-label="Chuyển đến trang SKU" value={currentPage}
          className="min-h-10 scroll-mt-20 rounded-control border border-outline-variant bg-pure-white px-2 font-semibold"
          onChange={(event) => goToPage(Number(event.target.value))}>
          {Array.from({ length: totalPages }, (_, i) => <option key={i} value={i + 1}>{i + 1}</option>)}
        </select>
        <span> / {fmt0(totalPages)}</span>
      </label>
    </div>
  );
  const pages = totalPages > 1 && <SkuPages page={currentPage} total={totalPages} onChange={goToPage} />;
  return { visible, picker, pages };
}

function SkuPages({ page, total, onChange }: { page: number; total: number; onChange: (next: number) => void }) {
  // Keep both ends and the current neighbourhood reachable on narrow screens.
  const start = Math.max(2, Math.min(page - 1, total - 3));
  const pages = total <= 6 ? Array.from({ length: total }, (_, i) => i + 1) : [
    1, ...(start > 2 ? ['left'] : []), start, start + 1, start + 2, ...(start + 3 < total ? ['right'] : []), total,
  ];
  return (
    <nav aria-label="Phân trang SKU" className="flex flex-wrap items-center justify-center gap-0.5 border-t sm:gap-1 border-outline-variant pt-4 tabular-nums">
      <Button size="sm" variant="secondary" className="min-w-9 px-2" aria-label="Trang trước"
        disabled={page === 1} onClick={() => onChange(page - 1)}>←</Button>
      {pages.map((n) => typeof n === 'number' ? (
        <Button key={n} size="sm" className="min-w-9 px-2" variant={n === page ? 'primary' : 'ghost'}
          aria-label={'Trang ' + n} aria-current={n === page ? 'page' : undefined}
          onClick={() => onChange(n)}>{n}</Button>
      ) : <span key={n} className="text-graphite" aria-hidden="true">…</span>)}
      <Button size="sm" variant="secondary" className="min-w-9 px-2" aria-label="Trang sau"
        disabled={page === total} onClick={() => onChange(page + 1)}>→</Button>
    </nav>
  );
}
