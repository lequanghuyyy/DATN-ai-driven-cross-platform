import { useState } from 'react';
import { createRoot } from 'react-dom/client';
import { CatalogImportPanel } from '../../src/features/ai/catalog-import/CatalogImportPanel';
import {
  catalogContext,
  catalogDecisions,
  catalogPlan,
  catalogResult,
} from '../../src/features/ai/catalog-import/catalog-import.test-fixtures';
import {
  CatalogImportError,
  type CatalogImportPort,
} from '../../src/features/ai/catalog-import/catalog-import.types';
import '../../src/app/styles.css';

const state = new URLSearchParams(location.search).get('state');
const calls: { kind: string; key: string; ids: string[] }[] = [];
Object.assign(window, { catalogTestCalls: calls });
const port: CatalogImportPort = {
  history: async scope => ({ ...scope, items: [], nextAfter: null }),
  preview: async (scope, ids, key) => {
    calls.push({ kind: 'preview', key, ids: [...ids] });
    if (state === 'loading') return new Promise(() => {});
    if (state === 'error') throw new CatalogImportError('unavailable');
    const plan = catalogPlan(scope, ids);
    if (state === 'blocked') {
      plan.changes[0]!.blocked = true;
      plan.changes[0]!.reasons = ['MAPPING_SCHEMA_LIMIT'];
    }
    return plan;
  },
  commit: async (_scope, plan, key) => {
    calls.push({ kind: 'commit', key, ids: [...plan.decisionIds] });
    await new Promise((resolve) => setTimeout(resolve, 150));
    return catalogResult(plan);
  },
};
function Fixture() {
  const [context, setContext] = useState(catalogContext);
  return (
    <main className="mx-auto min-w-0 max-w-5xl space-y-5 px-4 py-6 sm:px-8 font-body text-body-sm">
      <p className="text-caption font-semibold text-error">KIỂM THỬ CÔ LẬP · KHÔNG GỌI API / DB / SÀN</p>
      <div className="flex flex-wrap gap-3">
        <button onClick={() => setContext((current) => ({ ...current, canManage: false }))}>
          Thu hồi quyền test
        </button>
        <button
          onClick={() =>
            setContext((current) => ({
              ...current,
              sessionId: 'changed-test-session',
            }))
          }
        >
          Đổi phiên test
        </button>
      </div>
      <CatalogImportPanel
        context={context}
        decisions={state === 'empty' ? [] : catalogDecisions}
        port={state === 'unavailable' ? null : port}
      />
    </main>
  );
}
createRoot(document.getElementById('root')!).render(<Fixture />);
