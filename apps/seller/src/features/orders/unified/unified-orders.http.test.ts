import { afterEach, describe, expect, it, vi } from 'vitest';
import { activateRuntimeAuth, clearRuntimeAuth } from '../../auth/auth-runtime';
import { createUnifiedOrdersPort } from './unified-orders.http';
import { unifiedWireServer } from './unified-orders.wire-fixtures';
import type { HistoricalLinkInput, UnifiedOrderQuery } from './unified-orders.types';
import { originalAmount } from './unified-orders.logic';
afterEach(() => {
  vi.unstubAllGlobals();
  clearRuntimeAuth();
});
function setup() {
  const server = unifiedWireServer();
  activateRuntimeAuth({ bearer: '', csrf: 'wire-csrf' });
  vi.stubGlobal(
    'fetch',
    vi.fn((request: Request) => server.handle(request)),
  );
  const query: UnifiedOrderQuery = {
    shopId: server.ids.shop,
    sessionId: server.ids.session,
    channelId: '',
    state: '',
    status: '',
    source: 'all',
    from: '2026-12-01T00:00:00Z',
    to: '2026-12-03T00:00:00Z',
    search: '',
    sku: 'OLD-SKU',
    datasetRevision: '',
    unresolvedOnly: false,
  };
  return {
    ...server,
    port: createUnifiedOrdersPort(),
    query,
    signal: new AbortController().signal,
  };
}
async function linkInput(f: ReturnType<typeof setup>): Promise<HistoricalLinkInput> {
  const d = await f.port.detail(f.query, f.ids.logical, f.signal);
  return {
    ...f.query,
    orderId: f.ids.logical,
    registryId: f.ids.registry,
    observationId: d.order.verification!.observationId,
    fingerprint: d.order.verification!.fingerprint,
    historySessionId: d.order.verification!.sessionId,
    historyLinkUrl: d.order.verification!.historyLinkUrl,
    revision: d.order.revision,
    lineKey: 'native:900719925474099501',
    variantId: f.ids.variant,
    reason: 'Reviewed native line',
    confirmed: true,
  };
}
function replyDetail(
  f: ReturnType<typeof setup>,
  wire: ReturnType<ReturnType<typeof setup>['detail']>,
) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) =>
      new URL(request.url).pathname.endsWith(`/${f.ids.logical}`)
        ? Response.json(wire)
        : f.handle(request),
    ),
  );
}
function coreOnly(f: ReturnType<typeof setup>, currency: string, unit: number, total: number) {
  const wire = f.detail();
  wire.commercial = null;
  wire.latest = null;
  wire.order.currency = currency;
  wire.verification.can_verify = false;
  wire.history_link_url = '';
  wire.core!.currency = currency;
  wire.core!.items = [
    {
      variant_id: f.ids.variant,
      reservation_id: f.ids.registry,
      sku: 'PURCHASED-SKU',
      name: 'Purchased name',
      quantity: 2,
      unit_price_minor: unit,
      line_total_minor: total,
    },
  ];
  replyDetail(f, wire);
}

describe('20-UI-R1 Core minor currency precision', () => {
  it.each([
    ['USD', '0.01', '0.00'],
    ['KWD', '0.001', '0.000'],
    ['VND', '1', '0'],
    ['JPY', '1', '0'],
  ])('retains subunit and zero Core amounts in %s', async (currency, unit, total) => {
    const f = setup();
    coreOnly(f, currency, 1, 0);
    const result = await f.port.detail(f.query, f.ids.logical, f.signal);
    expect(result.order.lines[0]).toMatchObject({ unitPrice: unit, lineTotal: total });
  });
  it.each([
    ['USD', '123.45', '246.90', '123,45', '246,90'],
    ['KWD', '12.345', '24.690', '12,345', '24,690'],
    ['VND', '12345', '24690', '12.345', '24.690'],
    ['JPY', '12345', '24690', '12.345', '24.690'],
  ])(
    'converts both Core-only fields using the %s scale before display',
    async (currency, unit, total, shownUnit, shownTotal) => {
      const f = setup();
      coreOnly(f, currency, 12345, 24690);
      const result = await f.port.detail(f.query, f.ids.logical, f.signal);
      const line = result.order.lines[0]!;
      expect(line.unitPrice).toBe(unit);
      expect(line.lineTotal).toBe(total);
      expect(originalAmount(line.unitPrice, line.currency)).toBe(`${shownUnit}\u2009${currency}`);
      expect(originalAmount(line.lineTotal, line.currency)).toBe(`${shownTotal}\u2009${currency}`);
    },
  );
  it.each([
    ['USD', '90071992547409.91', '90071992547409.90'],
    ['KWD', '9007199254740.991', '9007199254740.990'],
    ['VND', '9007199254740991', '9007199254740990'],
    ['JPY', '9007199254740991', '9007199254740990'],
  ])(
    'preserves every safe minor digit at the %s integer boundary',
    async (currency, unit, total) => {
      const f = setup();
      coreOnly(f, currency, Number.MAX_SAFE_INTEGER, Number.MAX_SAFE_INTEGER - 1);
      const result = await f.port.detail(f.query, f.ids.logical, f.signal);
      expect(result.order.lines[0]).toMatchObject({ unitPrice: unit, lineTotal: total });
    },
  );
  it.each(['unit_price_minor', 'line_total_minor'] as const)(
    'rejects unsafe Core %s before converting it',
    async (field) => {
      const f = setup();
      coreOnly(
        f,
        'USD',
        field === 'unit_price_minor' ? Number.MAX_SAFE_INTEGER + 1 : 100,
        field === 'line_total_minor' ? Number.MAX_SAFE_INTEGER + 1 : 200,
      );
      await expect(f.port.detail(f.query, f.ids.logical, f.signal)).rejects.toMatchObject({
        code: 'invalid',
      });
    },
  );
  it.each(['USD', 'KWD', 'VND', 'JPY'])(
    'keeps historical %s decimal strings unchanged',
    async (currency) => {
      const f = setup();
      const wire = f.detail();
      const evidence = wire.commercial!.order!;
      evidence.currency = currency;
      evidence.total = '9007199254740993.123456';
      evidence.lines[0]!.unit_price = '123.4500';
      evidence.lines[0]!.line_total = '246.9000';
      replyDetail(f, wire);
      const result = await f.port.detail(f.query, f.ids.logical, f.signal);
      expect(result.order.money.total).toBe('9007199254740993.123456');
      expect(result.order.lines[0]).toMatchObject({
        unitPrice: '123.4500',
        lineTotal: '246.9000',
        currency,
      });
    },
  );
});
describe('AI03-20 official generated HTTP adapter', () => {
  it.each(['missing', 'duplicate'] as const)(
    'retains %s native line IDs as read-only evidence, without guessing a verification identity',
    async (kind) => {
      const f = setup();
      vi.stubGlobal(
        'fetch',
        vi.fn(async (request: Request) => {
          if (new URL(request.url).pathname.endsWith(`/${f.ids.logical}`)) {
            const wire = f.detail();
            wire.commercial!.order!.lines[1]!.external_line_id =
              kind === 'missing' ? '' : wire.commercial!.order!.lines[0]!.external_line_id;
            wire.commercial!.order!.total = null;
            wire.order.total_amount = '200';
            return Response.json(wire);
          }
          return f.handle(request);
        }),
      );
      const result = await f.port.detail(f.query, f.ids.logical, f.signal);
      expect(result.order.lines).toHaveLength(2);
      expect(new Set(result.order.lines.map((line) => line.key)).size).toBe(2);
      expect(result.order.lines[1]!.canVerify).toBe(false);
      expect(result.order.money.total).toBeNull();
      expect(result.order.lines.map((line) => line.unitPrice)).toEqual(['100', '250']);
      expect(f.state.calls.some((call) => call.method === 'POST')).toBe(false);
    },
  );
  it('uses all five typed read routes and exact list filters/revision without actor, cursor or limit in export/report', async () => {
    const f = setup();
    const directory = await f.port.directory(f.signal);
    expect(directory.shops[0]!.id).toBe(f.ids.shop);
    const page = await f.port.list(f.query, null, f.signal);
    const next = await f.port.list(f.query, page.nextCursor, f.signal);
    expect(next.orders[0]!.id).not.toBe(page.orders[0]!.id);
    expect(next.orders[0]!.number).toBe('OTHER-ACCOUNT');
    const report = await f.port.report(f.query, page.datasetRevision, f.signal);
    expect(report.summary).toEqual(page.summary);
    expect(page.coverage[0]!.sourceCapabilities).toEqual(['Đọc đơn: có', 'Chi tiết đơn: không']);
    expect(report.summary.amounts[1]).toMatchObject({
      currency: 'USD',
      knownCount: '0',
      unknownCount: '1',
    });
    const csv = await f.port.download(f.query, page.datasetRevision, f.signal);
    expect(await csv.text()).toContain('logical_id,reference,external_order_id');
    const d = await f.port.detail(f.query, f.ids.logical, f.signal);
    expect(d.order.lines.map((line) => line.unitPrice)).toEqual(['100', '250']);
    expect(d.order.money.total).toBe('999');
    expect(d.order.cancellation).toContain('chưa có trạng thái hủy riêng');
    expect(d.order.lines[1]!.currentEvidence?.unitPrice).toBe('777');
    expect(d.order.verification!.observationId).not.toBe(f.ids.oldObservation);
    const resolved = await f.port.resolve!(f.query, f.ids.core, '', f.signal);
    expect(resolved.href).toBe(`/orders/${f.ids.logical}`);
    expect(f.state.calls.every((call) => call.method === 'GET')).toBe(true);
    for (const call of f.state.calls.filter((call) => /export$|reports\/orders/.test(call.path))) {
      expect(call.query).toMatchObject({
        shop_id: f.ids.shop,
        session_id: f.ids.session,
        sku: 'OLD-SKU',
        dataset_revision: page.datasetRevision,
      });
      expect(call.query).not.toHaveProperty('cursor');
      expect(call.query).not.toHaveProperty('limit');
      expect(call.query).not.toHaveProperty('actor_id');
    }
  });
  it('exports one complete order row per logical ID under old SKU search, preserving null and totals by currency', async () => {
    const f = setup();
    const page = await f.port.list(f.query, null, f.signal);
    const report = await f.port.report(f.query, page.datasetRevision, f.signal);
    const csv = await (await f.port.download(f.query, page.datasetRevision, f.signal)).text();
    const rows = csv
      .trim()
      .split(/\r?\n/)
      .map((row) => row.split(','));
    expect(rows).toHaveLength(3);
    expect(rows[0]).toHaveLength(12);
    expect(rows.filter((row) => row[0] === f.ids.logical)).toHaveLength(1);
    expect(rows[1]![9]).toBe(report.summary.amounts.find((row) => row.currency === 'VND')!.total);
    expect(rows[2]![9]).toBe('');
    expect(rows[2]![8]).toBe('USD');
    expect(rows.slice(1).every((row) => row[11] === page.datasetRevision)).toBe(true);
  });
  it('POSTs only current verification context and provided URL, then reloads actual verified_lines; never uses commercial proof', async () => {
    const f = setup();
    const input = await linkInput(f);
    const receipt = await f.port.linkHistory(input, 'local-retry-key', f.signal);
    expect(receipt.verifiedLines[input.lineKey]).toBe(f.ids.variant);
    const command = f.state.calls.find((call) => call.method === 'POST')!;
    expect(command.path).toBe(input.historyLinkUrl);
    expect(command.body).toEqual({
      shop_id: f.ids.shop,
      observation_id: f.ids.observation,
      line_key: input.lineKey,
      variant_id: f.ids.variant,
      evidence_fingerprint: 'current-fingerprint',
      reason: input.reason,
      confirmed: true,
    });
    expect(command.csrf).toBe('wire-csrf');
    const fresh = await f.port.detail(f.query, f.ids.logical, f.signal);
    expect(fresh.datasetRevision).toBe('dataset-wire-2');
    expect(fresh.order.lines[1]!.coreVariantId).toBe(f.ids.variant);
    expect(fresh.order.verification!.canVerify).toBe(false);
  });
  it('keeps Core operation permission independent of historical verification', async () => {
    const f = setup();
    f.state.canOperate = false;
    const d = await f.port.detail(f.query, f.ids.logical, f.signal);
    expect(d.order.canOperate).toBe(false);
    expect(d.order.commandOrderId).toBeNull();
    expect(d.order.verification?.canVerify).toBe(true);
  });
  it('rejects permission revocation before sending any historical POST', async () => {
    const f = setup();
    const input = await linkInput(f);
    f.state.canVerify = false;
    await expect(f.port.linkHistory(input, 'key', f.signal)).rejects.toMatchObject({
      code: 'permission',
    });
    expect(f.state.calls.some((call) => call.method === 'POST')).toBe(false);
  });
  it('rejects an altered history URL instead of constructing or following an untrusted route', async () => {
    const f = setup();
    const input = await linkInput(f);
    input.historyLinkUrl = '/api/v1/orders/unified/other-command';
    await expect(f.port.linkHistory(input, 'key', f.signal)).rejects.toMatchObject({
      code: 'permission',
    });
    expect(f.state.calls.some((call) => call.method === 'POST')).toBe(false);
  });
  it('requires the receipt registry/observation/verified line match before success', async () => {
    const f = setup();
    const input = await linkInput(f);
    f.state.wrongReceipt = true;
    await expect(f.port.linkHistory(input, 'key', f.signal)).rejects.toMatchObject({
      code: 'stale',
    });
  });
  it.each([401, 403, 404, 409, 503])(
    'handles HTTP %s without data substitution or automatic commands',
    async (status) => {
      const f = setup();
      f.state.failStatus = status;
      await expect(f.port.list(f.query, null, f.signal)).rejects.toMatchObject({
        code:
          status === 401 || status === 403
            ? 'permission'
            : status === 404
              ? 'disabled'
              : status === 409
                ? 'stale'
                : 'unavailable',
      });
      expect(f.state.calls).toHaveLength(1);
    },
  );
  it('does not publish unresolved-only as a guessed server filter', async () => {
    const f = setup();
    await expect(
      f.port.list({ ...f.query, unresolvedOnly: true }, null, f.signal),
    ).rejects.toMatchObject({
      code: 'invalid',
    });
    expect(f.state.calls).toHaveLength(0);
  });
});
