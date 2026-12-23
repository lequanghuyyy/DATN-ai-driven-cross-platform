import { afterEach, it, expect, vi } from 'vitest';
import { wizardApi } from './onboarding-wizard';
import { activateRuntimeAuth, clearRuntimeAuth } from '../features/auth/auth-runtime';
afterEach(() => {
  vi.unstubAllGlobals();
  clearRuntimeAuth();
});
it('uses approved typed wizard routes, CSRF and idempotency without operational or native endpoints', async () => {
  activateRuntimeAuth({ bearer: '', csrf: 'test-csrf' });
  const requests: Request[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (r: Request) => {
      requests.push(r);
      return Response.json({});
    }),
  );
  const s = new AbortController().signal;
  await wizardApi.backfill(
    'session',
    {
      shop_id: 'shop',
      scope_id: 'scope',
      expected_revision: '1',
      orders_from: '2026-01-01T00:00:00Z',
      orders_to: '2026-01-02T00:00:00Z',
    },
    'job-key',
    s,
  );
  await wizardApi.history('session', 'job', 'shop', 'cursor', s);
  await wizardApi.resumeHistory('session', 'job', { shop_id: 'shop', expected_revision: '2' }, s);
  await wizardApi.preview(
    'session',
    { shop_id: 'shop', expected_revision: '1', counts: [], targets: [] },
    'preview-key',
    s,
  );
  await wizardApi.readPreview('session', 'preview', 'shop', s);
  await wizardApi.confirm(
    'session',
    {
      shop_id: 'shop',
      expected_revision: '1',
      preview_id: 'preview',
      digest: 'digest',
      variant_ids: ['variant'],
      window_from: '2026-01-01T00:00:00Z',
      window_to: '2026-01-01T00:01:00Z',
      control_all_budget_listings: true,
      confirm_core_effects: true,
      confirm_open_orders: true,
      tiki_zero_listing_ids: [],
    },
    'confirm-key',
    s,
  );
  await wizardApi.execution('session', 'execution', 'shop', s);
  await wizardApi.resume(
    'session',
    'execution',
    { shop_id: 'shop', expected_execution_revision: '3' },
    s,
  );
  expect(
    requests.map((r) =>
      new URL(r.url).pathname.replace('/api/v1/onboarding/sessions/session/', ''),
    ),
  ).toEqual([
    'orders/backfill',
    'orders/backfills/job',
    'orders/backfills/job/resume',
    'cutover/preview',
    'cutover/previews/preview',
    'cutover/confirm',
    'cutover/executions/execution',
    'cutover/executions/execution/resume',
  ]);
  expect(requests[0]!.headers.get('Idempotency-Key')).toBe('job-key');
  expect(requests[3]!.headers.get('Idempotency-Key')).toBe('preview-key');
  expect(requests[5]!.headers.get('Idempotency-Key')).toBe('confirm-key');
  expect(
    requests
      .filter((r) => r.method === 'POST')
      .every((r) => r.headers.get('X-CSRF-Token') === 'test-csrf'),
  ).toBe(true);
  expect(new URL(requests[1]!.url).searchParams.get('after')).toBe('cursor');
});

it.each([false, true])(
  'discovery binds pagination/as_of and preserves historical access when inventory denied=%s',
  async (denied) => {
    const { wireSession } =
      await import('../features/ai/listing-review/listing-review.wire-fixtures');
    const calls: URL[] = [];
    const asOf = '2026-12-15T00:00:00Z';
    vi.stubGlobal(
      'fetch',
      vi.fn(async (request: Request) => {
        const u = new URL(request.url);
        calls.push(u);
        if (u.pathname.endsWith('/shops'))
          return Response.json({
            shops: [
              { shop_id: wireSession.shop_id, name: 'fixture', can_manage: true, channel_ids: [] },
            ],
          });
        if (u.pathname.endsWith('/sessions/' + wireSession.id)) return Response.json(wireSession);
        if (u.pathname.endsWith('/inventory')) {
          if (denied)
            return Response.json(
              { error: { code: 'FORBIDDEN', message: 'denied', request_id: '' } },
              { status: 403 },
            );
          return Response.json({
            session_id: wireSession.id,
            session_revision: wireSession.revision,
            selection_only: true,
            directory_revision: 'dir-1',
            as_of: asOf,
            items: [
              {
                variant_id: u.searchParams.has('after') ? 'second' : 'first',
                product_id: 'p',
                sku: 'same-sku',
                name: 'Test',
                active: true,
                inventory_version: '1',
                issues: [],
                listings: [],
              },
            ],
            next_after: u.searchParams.has('after') ? '' : 'first',
          });
        }
        if (u.pathname.endsWith('/checkpoints'))
          return Response.json({
            session_id: wireSession.id,
            session_revision: wireSession.revision,
            as_of: asOf,
            items: [],
            next_after: '',
          });
        if (u.pathname.endsWith('/orders/unified'))
          return Response.json({
            orders: [],
            summary: {
              dataset_revision: '1',
              total_count: 0,
              history_count: 0,
              core_count: 0,
              open_count: 0,
              blocked_count: 0,
              money: [],
              coverage: [],
            },
          });
        throw new Error('Unexpected test route');
      }),
    );
    const d = await wizardApi.load(
      wireSession.shop_id,
      wireSession.id,
      new AbortController().signal,
    );
    expect(d.canManage).toBe(!denied);
    expect(d.inventory).toHaveLength(denied ? 0 : 2);
    expect(
      calls.some(
        (u) => u.pathname.endsWith('/checkpoints') && u.searchParams.get('kind') === 'backfill',
      ),
    ).toBe(true);
    if (denied)
      expect(
        calls
          .filter((u) => u.pathname.endsWith('/checkpoints'))
          .map((u) => u.searchParams.get('kind')),
      ).toEqual(['backfill']);
    else {
      const second = calls.find(
        (u) => u.pathname.endsWith('/inventory') && u.searchParams.has('after'),
      )!;
      expect(second.searchParams.get('as_of')).toBe(asOf);
      expect(second.searchParams.get('after')).toBe('first');
      expect(second.searchParams.get('directory_revision')).toBe('dir-1');
    }
  },
);

it.each(['409', 'changed-token'])(
  'drops every old inventory page and restarts on %s without commands',
  async (mode) => {
    const { wireSession } =
      await import('../features/ai/listing-review/listing-review.wire-fixtures');
    let n = 0;
    const inventory: URL[] = [];
    const methods: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (r: Request) => {
        methods.push(r.method);
        const u = new URL(r.url);
        if (u.pathname.endsWith('/shops'))
          return Response.json({
            shops: [
              { shop_id: wireSession.shop_id, name: 'fixture', can_manage: true, channel_ids: [] },
            ],
          });
        if (u.pathname.endsWith('/sessions/' + wireSession.id)) return Response.json(wireSession);
        if (u.pathname.endsWith('/inventory')) {
          inventory.push(u);
          n++;
          if (n === 2 && mode === '409') return Response.json({}, { status: 409 });
          const fresh = n >= 3;
          return Response.json({
            session_id: wireSession.id,
            session_revision: wireSession.revision,
            selection_only: true,
            as_of: fresh ? '2026-12-15T00:01:00Z' : '2026-12-15T00:00:00Z',
            directory_revision: fresh || n === 2 ? 'new-token' : 'old-token',
            items: [
              {
                variant_id: n === 1 ? 'old-a' : n === 2 ? 'old-b' : n === 3 ? 'new-a' : 'new-b',
                product_id: 'p',
                sku: 'same-sku',
                name: 'Test',
                active: true,
                inventory_version: '1',
                issues: [],
                listings: [],
              },
            ],
            next_after: n === 1 ? 'old-a' : n === 3 ? 'new-a' : '',
          });
        }
        if (u.pathname.endsWith('/checkpoints'))
          return Response.json({
            session_id: wireSession.id,
            session_revision: wireSession.revision,
            as_of: '2026-12-15T00:01:00Z',
            items: [],
            next_after: '',
          });
        if (u.pathname.endsWith('/orders/unified'))
          return Response.json({
            orders: [],
            summary: {
              dataset_revision: '2',
              total_count: 0,
              history_count: 0,
              core_count: 0,
              open_count: 0,
              blocked_count: 0,
              money: [],
              coverage: [],
            },
          });
        throw new Error('Unexpected request');
      }),
    );
    const data = await wizardApi.load(
      wireSession.shop_id,
      wireSession.id,
      new AbortController().signal,
    );
    expect(data.inventory.map((i) => i.variant_id)).toEqual(['new-a', 'new-b']);
    expect(inventory).toHaveLength(4);
    expect(inventory[1]!.searchParams.get('directory_revision')).toBe('old-token');
    for (const key of ['after', 'as_of', 'directory_revision'])
      expect(inventory[2]!.searchParams.has(key)).toBe(false);
    expect(inventory[3]!.searchParams.get('directory_revision')).toBe('new-token');
    expect(inventory[3]!.searchParams.get('after')).toBe('new-a');
    expect(inventory[3]!.searchParams.get('as_of')).toBe('2026-12-15T00:01:00Z');
    expect(methods.every((m) => m === 'GET')).toBe(true);
  },
);
