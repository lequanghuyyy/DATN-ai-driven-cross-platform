import { useEffect, useState } from 'react';
import { Pagination } from '../../../components/ui/Pagination';
import { scopeKey } from './catalog-import.guards';
import type { CatalogCheckpoint, CatalogContext, CatalogImportPort } from './catalog-import.types';
import { CatalogImportError } from './catalog-import.types';
import { CatalogChanges } from './CatalogChanges';

export function useCatalogCheckpoints(
  context: CatalogContext,
  port: CatalogImportPort | null | undefined,
  reload: number,
) {
  const key = scopeKey(context);
  const readable = context.ready && !context.stale && !context.loading && !context.error;
  const signature = `${key}:${readable}:${reload}`;
  const [state, setState] = useState({
    signature: '',
    items: [] as CatalogCheckpoint[],
    loading: Boolean(port),
    error: '',
  });
  useEffect(() => {
    const controller = new AbortController();
    if (!port || !readable) {
      setState({ signature, items: [], loading: false, error: '' });
      return () => controller.abort();
    }
    setState({ signature, items: [], loading: true, error: '' });
    void (async () => {
      const rows: CatalogCheckpoint[] = [];
      const cursors = new Set<string>();
      const ids = new Set<string>();
      let after: string | null = null;
      for (let index = 0; index < 100; index += 1) {
        const page = await port.history(context, after, controller.signal);
        if (controller.signal.aborted) return;
        if (scopeKey(page) !== key) throw new Error('STALE_CHECKPOINT');
        for (const row of page.items) {
          if (ids.has(row.previewId)) throw new Error('DUPLICATE_CHECKPOINT');
          ids.add(row.previewId);
          rows.push(row);
        }
        if (!page.nextAfter) {
          setState({ signature, items: rows, loading: false, error: '' });
          return;
        }
        if (cursors.has(page.nextAfter)) throw new Error('REPEATED_CURSOR');
        cursors.add(page.nextAfter);
        after = page.nextAfter;
      }
      throw new Error('CHECKPOINT_PAGE_LIMIT');
    })().catch((cause) => {
      if (!controller.signal.aborted)
        setState({
          signature,
          items: [],
          loading: false,
          error:
            cause instanceof CatalogImportError && cause.code === 'disabled'
              ? 'Chưa thể nhập danh mục trong phiên này. Tải lại lịch sử trước khi tiếp tục.'
              : cause instanceof CatalogImportError && cause.code === 'permission'
                ? 'Bạn không còn quyền xem lịch sử nhập của phiên này.'
                : 'Chưa tải được lịch sử nhập. Hãy tải lại phiên để kiểm tra trước khi nhập thêm.',
        });
    });
    return () => controller.abort();
  }, [port, key, readable, reload]);
  return state.signature === signature
    ? state
    : { signature, items: [], loading: Boolean(port && readable), error: '' };
}
export function CatalogCheckpoints({
  items,
  accounts,
  shopId,
  sessionId,
}: {
  items: CatalogCheckpoint[];
  shopId: string;
  sessionId: string;
  accounts?: Record<string, string>;
}) {
  const [page, setPage] = useState(1);
  const totalPages = Math.max(1, Math.ceil(items.length / 5));
  const current = Math.min(page, totalPages);
  return (
    <section
      aria-label="Các lô danh mục đã nhập"
      className="space-y-3 text-body-sm"
    >
      <h3 className="font-display text-lg font-bold">Lịch sử nhập danh mục · {items.length} lô đã nhập</h3>
      {!items.length ? <p>Chưa có lô nhập danh mục được ghi nhận trong phiên này.</p> : null}
      {items.slice((current - 1) * 5, current * 5).map((row) => (
        <details className="min-w-0 rounded-control border border-outline-variant bg-pure-white px-4" key={row.previewId}>
          <summary className="cursor-pointer break-words py-3 font-semibold">
            {row.changes[0]?.product?.name || row.changes[0]?.existingCore?.['Tên sản phẩm'] || 'Danh mục'}
            {row.decisionIds.length > 1 && ' và ' + (row.decisionIds.length - 1) + ' nhóm khác'}
            <span className="ml-2 text-caption font-normal text-graphite">
              Lô đã nhập · {new Date(row.committedAt).toLocaleString('vi-VN', { timeZone: 'Asia/Ho_Chi_Minh' })} (VN)
            </span>
          </summary>
          <div className="pb-4">
            <CatalogChanges changes={row.changes} receipt accounts={accounts}
              gallery={{shopId,sessionId,previewId:row.previewId}} />
          </div>
        </details>
      ))}
      {items.length > 5 ? <Pagination page={current} totalPages={totalPages} onPageChange={setPage} /> : null}
    </section>
  );
}
