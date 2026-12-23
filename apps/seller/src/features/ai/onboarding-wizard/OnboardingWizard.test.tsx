import { StrictMode } from 'react';
import { render, screen, fireEvent, cleanup, waitFor } from '@testing-library/react';
import { afterEach, it, expect } from 'vitest';
import { wireId } from '../listing-review/listing-review.wire-fixtures';
import { OnboardingWizard } from './OnboardingWizard';
import { wizardFixture } from './wizard.test-fixtures';
import { quantity, validPlan, samePlan, scopedExecution, handoffWindow } from './wizard.guards';
afterEach(() => {
  cleanup();
  history.replaceState(null, '', '/ai');
});
function mount(f = wizardFixture(), strict = false) {
  const el = (
    <OnboardingWizard
      shop={f.current.shop_id}
      session={f.current.id}
      revision={f.current.revision}
      enabled
      port={f.port}
    />
  );
  render(strict ? <StrictMode>{el}</StrictMode> : el);
  return f;
}
async function preview() {
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Chọn SKU CORE-M' }));
  fireEvent.change(await screen.findByLabelText('Số đếm CORE-M'), { target: { value: '50' } });
  fireEvent.click(screen.getByRole('button', { name: 'Xem trước kiểm kê và quota' }));
  await screen.findByRole('region', { name: 'Kế hoạch trước sau' });
}
async function confirm() {
  fireEvent.click(screen.getByRole('checkbox', { name: /Tôi đã xem phạm vi/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Xem xác nhận chuyển giao riêng' }));
  return screen.getByRole('button', { name: 'Xác nhận tác động đã xem' });
}
it('restores read state under StrictMode without any automatic write', async () => {
  const f = mount(undefined, true);
  await screen.findByLabelText('Số đếm CORE-M');
  expect(f.state.calls.every((c) => c === 'load')).toBe(true);
});
it.each(['empty', 'multi', 'add-channel'])(
  'supports %s shop without inferring completion',
  async (kind) => {
    const f = wizardFixture();
    if (kind === 'empty') f.current.scopes = [];
    if (kind === 'add-channel') f.current.scopes = f.current.scopes.slice(0, 1);
    mount(f);
    await screen.findByText(/Tổng 2/);
    expect(screen.queryByRole('heading', { name: 'ACTIVE' })).toBeNull();
    expect(f.state.calls).toEqual(['load']);
  },
);
it('keeps read-only membership unable to submit commands', async () => {
  const f = wizardFixture();
  f.state.canManage = false;
  mount(f);
  expect(await screen.findByLabelText('Số đếm CORE-M')).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Nhập một trang lịch sử' })).toBeDisabled();
});
it('loads read-only history even when parent disables all management controls', async () => {
  const f = wizardFixture();
  f.state.canManage = false;
  render(
    <OnboardingWizard
      shop={f.current.shop_id}
      session={f.current.id}
      revision={f.current.revision}
      enabled={false}
      port={f.port}
    />,
  );
  await screen.findByRole('region', { name: 'Coverage và số đơn' });
  expect(screen.getByLabelText('Số đếm CORE-M')).toBeDisabled();
  expect(f.state.calls).toEqual(['load']);
});
it('shows 50 → 47 server plan and provider BLOCKED after exactly one explicit command', async () => {
  const f = mount();
  await preview();
  expect(screen.getByRole('region', { name: 'Kế hoạch trước sau' })).toHaveTextContent(
    'Tồn trước 0 → sau 47',
  );
  const button = await confirm();
  fireEvent.click(button);
  fireEvent.click(button);
  await screen.findByRole('heading', { name: 'BLOCKED' });
  expect(f.state.calls.filter((c) => c === 'confirm')).toHaveLength(1);
  expect(screen.getByRole('region', { name: 'Theo dõi chuyển giao' })).toHaveTextContent(
    'CHECKOUT_CONTROL_UNAVAILABLE',
  );
});
it('rejects a stale preview before any confirm', async () => {
  const f = mount();
  await preview();
  const button = await confirm();
  f.state.stale = true;
  fireEvent.click(button);
  await screen.findByRole('alert');
  expect(f.state.calls).not.toContain('confirm');
});
it('revocation after opening dialog sends no confirm', async () => {
  const f = mount();
  await preview();
  const button = await confirm();
  f.state.canManage = false;
  fireEvent.click(button);
  await screen.findByRole('alert');
  expect(f.state.calls).not.toContain('confirm');
});
it('changing count removes old preview and confirmation', async () => {
  mount();
  await preview();
  fireEvent.change(screen.getByLabelText('Số đếm CORE-M'), { target: { value: '49' } });
  expect(screen.queryByRole('region', { name: 'Kế hoạch trước sau' })).toBeNull();
});
it('rejects preview rows for an unselected SKU', async () => {
  const f = mount();
  f.row.variant_id = 'foreign';
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Chọn SKU CORE-M' }));
  fireEvent.change(await screen.findByLabelText('Số đếm CORE-M'), { target: { value: '50' } });
  fireEvent.click(screen.getByRole('button', { name: 'Xem trước kiểm kê và quota' }));
  await screen.findByRole('alert');
  expect(screen.queryByRole('region', { name: 'Kế hoạch trước sau' })).toBeNull();
  expect(f.state.calls).not.toContain('confirm');
});
it('lists server checkpoints without selecting latest or considering RECORDED approved', async () => {
  const f = wizardFixture();
  const base = f.port.load;
  const p = f.plan();
  f.port.load = async (...args) => ({
    ...(await base(...args)),
    checkpoints: [
      {
        id: p.id,
        session_id: p.session_id,
        kind: 'preview',
        status: 'RECORDED',
        revision: '1',
        source_session_revision: '1',
        created_at: p.created_at,
        updated_at: p.created_at,
        expires_at: p.expires_at,
        page_count: 0,
        stale: false,
        detail_url: `/api/v1/onboarding/sessions/${p.session_id}/cutover/previews/${p.id}?shop_id=${p.shop_id}`,
        requires_detail_read: true,
      },
    ],
  });
  mount(f);
  const button = await screen.findByRole('button', { name: `Đọc chi tiết preview ${p.id}` });
  expect(f.state.calls).not.toContain('readPreview');
  expect(screen.queryByRole('region', { name: 'Kế hoạch trước sau' })).toBeNull();
  fireEvent.click(button);
  await screen.findByRole('region', { name: 'Kế hoạch trước sau' });
  expect(screen.getByRole('checkbox', { name: /Tôi đã xem phạm vi/ })).not.toBeChecked();
  expect(f.state.calls).not.toContain('confirm');
});
it('fresh review on an existing partial execution uses reconfirm, not a second confirm', async () => {
  const f = wizardFixture();
  f.state.status = 'PARTIAL';
  history.replaceState(null, '', `/ai?handoffExecution=${wireId(71)}`);
  mount(f);
  await screen.findByRole('heading', { name: 'PARTIAL' });
  await preview();
  fireEvent.click(await confirm());
  await waitFor(() => expect(f.state.calls).toContain('resume'));
  expect(f.state.calls).not.toContain('confirm');
});
it('network loss remains an error without automatic retry or completion', async () => {
  const f = wizardFixture();
  f.state.fail = true;
  mount(f);
  await screen.findByRole('alert');
  expect(f.state.calls).toEqual(['load']);
});
it('reload uses URL execution reference and server state, not local ACTIVE', async () => {
  const f = wizardFixture();
  history.replaceState(null, '', `/ai?handoffExecution=${wireId(71)}`);
  mount(f);
  await screen.findByRole('heading', { name: 'BLOCKED' });
  expect(f.state.calls).toContain('execution');
  expect(f.state.calls).not.toContain('confirm');
});
it('partial execution resumes only after an explicit click and current revision', async () => {
  const f = wizardFixture();
  f.state.status = 'PARTIAL';
  history.replaceState(null, '', `/ai?handoffExecution=${wireId(71)}`);
  mount(f);
  await screen.findByRole('heading', { name: 'PARTIAL' });
  fireEvent.click(screen.getByRole('button', { name: 'Tiếp tục execution hiện hành' }));
  await waitFor(() => expect(f.state.calls).toContain('resume'));
  expect(f.state.calls.filter((c) => c === 'resume')).toHaveLength(1);
});
it.each(['', '-1', '0.5', '2000000001', '9007199254740992'])(
  'rejects invalid physical count %s',
  (v) => expect(() => quantity(v)).toThrow(),
);
it('binds plan scope/revision/TTL/digest/rows and execution scope', () => {
  const f = wizardFixture(),
    p = f.plan();
  expect(validPlan(p, p.shop_id, p.session_id, p.session_revision)).toBe(true);
  expect(validPlan(p, 'foreign', p.session_id, p.session_revision)).toBe(false);
  expect(
    validPlan({ ...p, expires_at: '2000-01-01' }, p.shop_id, p.session_id, p.session_revision),
  ).toBe(false);
  expect(samePlan(p, { ...p, rows: [{ ...p.rows[0]!, projected_on_hand: 999 }] })).toBe(false);
  expect(() => scopedExecution({ shop_id: 'foreign' } as never, p.shop_id, p.session_id)).toThrow();
});

it('24-UI-R1 DONE → new preview confirms once and clears old execution URL', async () => {
  const f = wizardFixture();
  f.state.status = 'VERIFIED';
  const bp = f.port.preview,
    br = f.port.readPreview,
    bc = f.port.confirm;
  f.port.preview = async (...a) => ({ ...(await bp(...a)), id: wireId(72), digest: 'fresh' });
  f.port.readPreview = async (...a) => ({ ...(await br(...a)), id: wireId(72), digest: 'fresh' });
  f.port.confirm = async (...a) => ({
    ...(await bc(...a)),
    id: wireId(73),
    preview_id: wireId(72),
    status: 'BLOCKED',
    phase: 'QUIESCE',
  });
  history.replaceState(null, '', `/ai?handoffExecution=${wireId(71)}`);
  mount(f);
  await screen.findByRole('heading', { name: 'ACTIVE' });
  await preview();
  const button = await confirm();
  fireEvent.click(button);
  fireEvent.click(button);
  await screen.findByRole('heading', { name: 'BLOCKED' });
  expect(f.state.calls.filter((c) => c === 'confirm')).toHaveLength(1);
  expect(f.state.calls).not.toContain('resume');
  expect(new URLSearchParams(location.search).get('handoffExecution')).toBe(wireId(73));
});
it('24-UI-R1 restored new preview ignores old DONE reference for replacement', async () => {
  const f = wizardFixture();
  f.state.status = 'VERIFIED';
  const frozen = f.plan();
  const br = f.port.readPreview,
    bc = f.port.confirm;
  f.port.readPreview = async (...a) => ({
    ...(await br(...a)),
    ...frozen,
    id: wireId(72),
    digest: 'fresh',
  });
  f.port.confirm = async (...a) => ({
    ...(await bc(...a)),
    id: wireId(73),
    preview_id: wireId(72),
    status: 'BLOCKED',
    phase: 'QUIESCE',
  });
  history.replaceState(null, '', `/ai?cutoverPreview=${wireId(72)}&handoffExecution=${wireId(71)}`);
  mount(f);
  await screen.findByRole('heading', { name: 'ACTIVE' });
  fireEvent.change(screen.getByLabelText('Bắt đầu cửa sổ chuyển giao (giờ VN)'), {
    target: { value: new Date(Date.now() + 7 * 3600000).toISOString().slice(0, 19) },
  });
  fireEvent.click(await confirm());
  await screen.findByRole('heading', { name: 'BLOCKED' });
  expect(f.state.calls.filter((c) => c === 'confirm')).toHaveLength(1);
  expect(f.state.calls).not.toContain('resume');
  expect(new URLSearchParams(location.search).get('handoffExecution')).toBe(wireId(73));
});
it('24-UI-R2 reload A→B never becomes ACTIVE or resumes', async () => {
  const f = wizardFixture();
  f.state.status = 'VERIFIED';
  history.replaceState(null, '', `/ai?handoffExecution=${wireId(999)}`);
  mount(f);
  await screen.findByRole('alert');
  expect(screen.queryByRole('heading', { name: 'ACTIVE' })).toBeNull();
  expect(f.state.calls).not.toContain('resume');
});
it('24-UI-R2 reload A→A accepts valid DONE without commands', async () => {
  const f = wizardFixture();
  f.state.status = 'VERIFIED';
  history.replaceState(null, '', `/ai?handoffExecution=${wireId(71)}`);
  mount(f);
  await screen.findByRole('heading', { name: 'ACTIVE' });
  expect(f.state.calls).not.toContain('confirm');
  expect(f.state.calls).not.toContain('resume');
});
it.each(['read', 'resume'] as const)(
  '24-UI-R2 %s preflight A→B sends no resume',
  async (action) => {
    const f = wizardFixture();
    f.state.status = 'PARTIAL';
    const base = f.port.execution;
    let reads = 0;
    f.port.execution = async (...a) => {
      const e = await base(...a);
      return ++reads === 1
        ? e
        : {
            ...e,
            id: wireId(999),
            ...(action === 'read' ? { status: 'VERIFIED' as const, phase: 'DONE' as const } : {}),
          };
    };
    history.replaceState(null, '', `/ai?handoffExecution=${wireId(71)}`);
    mount(f);
    await screen.findByRole('heading', { name: 'PARTIAL' });
    fireEvent.click(
      screen.getByRole('button', {
        name: action === 'read' ? 'Đọc lại execution' : 'Tiếp tục execution hiện hành',
      }),
    );
    await screen.findByRole('alert');
    expect(screen.queryByRole('heading', { name: 'ACTIVE' })).toBeNull();
    expect(f.state.calls).not.toContain('resume');
  },
);
it.each(['resume', 'reconfirm'] as const)(
  '24-UI-R2 %s receipt A→B never becomes ACTIVE',
  async (action) => {
    const f = wizardFixture();
    f.state.status = 'PARTIAL';
    const base = f.port.resume;
    f.port.resume = async (...a) => ({
      ...(await base(...a)),
      id: wireId(999),
      status: 'VERIFIED',
      phase: 'DONE',
    });
    history.replaceState(null, '', `/ai?handoffExecution=${wireId(71)}`);
    mount(f);
    await screen.findByRole('heading', { name: 'PARTIAL' });
    if (action === 'reconfirm') {
      await preview();
      fireEvent.click(await confirm());
    } else fireEvent.click(screen.getByRole('button', { name: 'Tiếp tục execution hiện hành' }));
    await screen.findByRole('alert');
    expect(screen.queryByRole('heading', { name: 'ACTIVE' })).toBeNull();
    expect(f.state.calls.filter((c) => c === 'resume')).toHaveLength(1);
    expect(f.state.calls).not.toContain('confirm');
  },
);

it('26 caps handoff window to ten minutes even when preview expiry has fractional seconds', async () => {
  const f = wizardFixture();
  const bp = f.port.preview,
    br = f.port.readPreview,
    bc = f.port.confirm;
  const expiry = new Date(Math.floor(Date.now() / 1000) * 1000 + 600999).toISOString();
  f.port.preview = async (...a) => ({ ...(await bp(...a)), expires_at: expiry });
  f.port.readPreview = async (...a) => ({ ...(await br(...a)), expires_at: expiry });
  let body: Parameters<typeof f.port.confirm>[1] | undefined;
  f.port.confirm = async (...a) => {
    body = a[1];
    return bc(...a);
  };
  mount(f);
  await preview();
  fireEvent.change(screen.getByLabelText('Bắt đầu cửa sổ chuyển giao (giờ VN)'), {
    target: {
      value: new Date(Date.parse(expiry) - 600999 + 7 * 3600000).toISOString().slice(0, 19),
    },
  });
  fireEvent.click(await confirm());
  await screen.findByRole('heading', { name: 'BLOCKED' });
  expect(body).toBeDefined();
  expect(Date.parse(body!.window_to) - Date.parse(body!.window_from)).toBeLessThanOrEqual(600000);
  expect(Date.parse(body!.window_to)).toBeLessThanOrEqual(Date.parse(expiry));
});

it.each([-60000, 60000])(
  '26 window permits exact %s ms boundary without extending TTL',
  (offset) => {
    const now = Date.parse('2026-12-15T12:00:00.999Z'),
      from = new Date(now + offset).toISOString(),
      expiry = '2026-12-15T12:04:00.555777Z';
    const w = handoffWindow(from, expiry, now);
    expect(w.window_from).toBe(from);
    expect(Date.parse(w.window_to)).toBeLessThanOrEqual(Date.parse(expiry));
    expect(Date.parse(w.window_to) - Date.parse(w.window_from)).toBeLessThanOrEqual(600000);
  },
);
it.each([-60001, 60001])('26 window rejects %s ms instead of moving reviewed start', (offset) => {
  const now = Date.now();
  expect(() =>
    handoffWindow(new Date(now + offset).toISOString(), new Date(now + 300000).toISOString(), now),
  ).toThrow();
});
it('26 window rejects expired TTL and caps same rule used by reconfirm', () => {
  const now = Date.now();
  expect(() =>
    handoffWindow(new Date(now).toISOString(), new Date(now - 1).toISOString(), now),
  ).toThrow();
  const w = handoffWindow(
    '2026-12-15T12:00:00Z',
    '2026-12-15T12:10:00.123456Z',
    Date.parse('2026-12-15T12:00:00Z'),
  );
  expect(w.window_to).toBe('2026-12-15T12:10:00.000Z');
});

it.each(['confirm','reconfirm'] as const)('26 %s fractional TTL payload exactly matches the reviewed dialog window',async action=>{
 const f=wizardFixture();if(action==='reconfirm'){f.state.status='PARTIAL';history.replaceState(null,'',`/ai?handoffExecution=${wireId(71)}`);}
 const from=new Date(Math.floor(Date.now()/1000)*1000).toISOString(),expiry=new Date(Date.parse(from)+600999).toISOString();
 const bp=f.port.preview,br=f.port.readPreview,bc=f.port.confirm,bs=f.port.resume;let submitted:Parameters<typeof f.port.confirm>[1]|undefined;
 f.port.preview=async(...a)=>({...await bp(...a),expires_at:expiry});f.port.readPreview=async(...a)=>({...await br(...a),expires_at:expiry});
 f.port.confirm=async(...a)=>{submitted=a[1];return bc(...a);};f.port.resume=async(...a)=>{submitted=a[2].reconfirm;return bs(...a);};
 mount(f);if(action==='reconfirm')await screen.findByRole('heading',{name:'PARTIAL'});await preview();
 fireEvent.change(screen.getByLabelText('Bắt đầu cửa sổ chuyển giao (giờ VN)'),{target:{value:new Date(Date.parse(from)+7*3600000).toISOString().slice(0,19)}});
 const button=await confirm(),end=new Date(Date.parse(from)+600000).toISOString(),dialog=screen.getByRole('dialog');expect(dialog).toHaveTextContent(`Cửa sổ đã xem ${from} → ${end}`);expect(screen.getByRole('region',{name:'Kế hoạch trước sau'})).toHaveTextContent(`Kết thúc cửa sổ đã chọn: ${end}`);
 fireEvent.click(button);await waitFor(()=>expect(submitted).toBeDefined());expect(submitted).toMatchObject({window_from:from,window_to:end});expect(Date.parse(submitted!.window_to)).toBeLessThanOrEqual(Date.parse(expiry));expect(f.state.calls.filter(c=>c===(action==='confirm'?'confirm':'resume'))).toHaveLength(1);if(action==='reconfirm')expect(f.state.calls).not.toContain('confirm');
});
