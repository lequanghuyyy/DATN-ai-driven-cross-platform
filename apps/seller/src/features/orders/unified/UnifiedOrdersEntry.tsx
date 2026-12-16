import { lazy, Suspense } from 'react';
import { unifiedOrdersPort } from './unified-orders.http';

const Workspace = lazy(async () => {
  const module = await import('./UnifiedOrdersWorkspace');
  return { default: module.UnifiedOrdersWorkspace };
});
export function UnifiedOrdersEntry({ kind, id }: { kind?: 'orders' | 'reports'; id?: string }) {
  return (
    <Suspense fallback={<p role="status">Đang mở sổ đơn thống nhất…</p>}>
      <Workspace kind={kind} id={id} port={unifiedOrdersPort} />
    </Suspense>
  );
}
