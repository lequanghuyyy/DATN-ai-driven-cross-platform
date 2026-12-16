import { createRoot } from 'react-dom/client';
import { OnboardingWizard } from '../../src/features/ai/onboarding-wizard/OnboardingWizard';
import { wizardFixture } from '../../src/features/ai/onboarding-wizard/wizard.test-fixtures';
import '../../src/app/styles.css';
const f = wizardFixture(),
  q = new URLSearchParams(location.search),
  state = q.get('testState');
if (state === 'readonly') f.state.canManage = false;
if (state === 'network') f.state.fail = true;
if (state === 'empty') {
  f.current.scopes = [];
  const load = f.port.load;
  f.port.load = async (...args) => ({ ...(await load(...args)), inventory: [] });
}
if (state === 'stale') {
  const preview = f.port.preview;
  f.port.preview = async (...args) => {
    const p = await preview(...args);
    f.state.stale = true;
    return p;
  };
}
if (state === 'partial') f.state.status = 'PARTIAL';
Object.assign(window, { wizardCalls: f.state.calls });
createRoot(document.getElementById('root')!).render(
  <main className="mx-auto max-w-6xl p-4">
    <p>KIỂM THỬ CÔ LẬP · DỮ LIỆU SYNTHETIC · TRANSPORT GIẢ</p>
    <OnboardingWizard
      shop={f.current.shop_id}
      session={f.current.id}
      revision={f.current.revision}
      enabled={state !== 'readonly'}
      port={f.port}
    />
  </main>,
);
