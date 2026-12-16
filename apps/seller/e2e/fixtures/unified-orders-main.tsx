import { createRoot } from 'react-dom/client';
import { UnifiedOrdersWorkspace } from '../../src/features/orders/unified/UnifiedOrdersWorkspace';
import { unifiedTestPort } from '../../src/features/orders/unified/unified-orders.test-fixtures';
import '../../src/app/styles.css';

const { port, state } = unifiedTestPort();
const testState = new URLSearchParams(location.search).get('testState');
if (testState === 'loading') port.list = () => new Promise(() => {});
if (testState === 'error') state.failed = true;
if (testState === 'permission') state.read = false;
if (testState === 'empty') state.orders = [];
if (testState === 'partial') {
  state.orders[1]!.complete = false;
  state.orders[1]!.reasons = ['SOURCE_LINES_INCOMPLETE'];
}
Object.assign(window, { unifiedTestCalls: state.calls });
const path = location.pathname.split('/').filter(Boolean);
createRoot(document.getElementById('root')!).render(
  <main className="mx-auto min-w-0 max-w-6xl px-4 py-4 sm:px-8">
    <p className="font-body text-caption font-semibold text-error">
      KIỂM THỬ CÔ LẬP · TRANSPORT GIẢ · KHÔNG GỌI API/DB/SÀN
    </p>
    <UnifiedOrdersWorkspace
      kind={path[0] === 'reports' ? 'reports' : 'orders'}
      id={path[0] === 'orders' && path.length === 2 ? decodeURIComponent(path[1]!) : undefined}
      port={testState === 'unavailable' ? null : port}
    />
  </main>,
);
