// Authored HTTP fixtures against the approved AI03-20 schemas. Test imports only.
import type { components } from '../../../api/generated/openapi';
import { wireId, wireServer, wireShop } from '../../ai/listing-review/listing-review.wire-fixtures';
type Schema = components['schemas'];
export function unifiedWireServer() {
  const base = wireServer();
  const ids = {
    shop: wireShop.id,
    session: wireId(2),
    logical: wireId(901),
    other: wireId(902),
    core: wireId(903),
    registry: wireId(904),
    oldObservation: wireId(905),
    observation: wireId(906),
    variant: wireId(907),
  };
  const state = {
    revision: 'dataset-wire-1',
    canVerify: true,
    canOperate: true,
    failStatus: 0,
    wrongReceipt: false,
    verified: false,
    calls: [] as {
      method: string;
      path: string;
      query: Record<string, string>;
      body?: unknown;
      csrf: string | null;
    }[],
  };
  const evidence: Schema['HistoricalOrderEvidence'] = {
    external_order_id: '90071992547409939999',
    revision: 'native-revision:opaque',
    order_state: 'closed',
    external_status: 'completed',
    currency: 'VND',
    source_at: '2026-12-01T12:00:00Z',
    external_created_at: '2026-12-01T12:00:00Z',
    total: '999',
    test: true,
    redaction: 'redacted',
    payment_status: 'paid',
    amounts: { tax_total: '5', fee_total: '10', paid_total: '999' },
    lines_complete: true,
    expected_line_count: 2,
    lines: [100, 250].map((n, i) => ({
      external_line_id: `90071992547409950${i}`,
      external_product_id: '9007199254740996000',
      external_variant_id: '9007199254740997000',
      external_sku: 'OLD-SKU',
      quantity: 1,
      unit_price: String(n),
      line_total: String(n),
      tax_total: i === 0 ? '0' : null,
      source_metadata: { name: 'Tên gốc lúc mua' },
    })),
  };
  const orders: Schema['UnifiedOrder'][] = [
    {
      id: ids.logical,
      href: `/orders/${ids.logical}`,
      core_order_id: ids.core,
      registry_id: ids.registry,
      command_order_id: ids.core,
      can_operate: true,
      shop_id: ids.shop,
      channel_id: wireId(11),
      channel_code: 'lazada',
      external_order_id: evidence.external_order_id,
      reference: 'AUTHORED-ORIGINAL',
      source_date: evidence.external_created_at!,
      kind: 'core_with_history',
      state: 'closed',
      status: 'delivered',
      payment_status: 'paid',
      fulfillment_status: 'delivered',
      currency: 'VND',
      total_amount: '999',
      amount_source: 'historical',
      source_reason: 'Original source total',
    },
    {
      id: ids.other,
      href: `/orders/${ids.other}`,
      core_order_id: '',
      registry_id: wireId(908),
      command_order_id: '',
      can_operate: false,
      shop_id: ids.shop,
      channel_id: wireId(12),
      channel_code: 'lazada',
      external_order_id: evidence.external_order_id,
      reference: 'OTHER-ACCOUNT',
      source_date: evidence.external_created_at!,
      kind: 'history',
      state: 'closed',
      status: 'completed',
      payment_status: 'unknown',
      fulfillment_status: 'unknown',
      currency: 'USD',
      total_amount: null,
      amount_source: 'unknown',
      source_reason: 'Missing source amount',
    },
  ];
  const summary = (): Schema['UnifiedSummary'] => ({
    dataset_revision: state.revision,
    total_count: 2,
    history_count: 1,
    core_count: 1,
    open_count: 0,
    blocked_count: 1,
    money: [
      { currency: 'VND', total_amount: '999', known_count: 1, unknown_count: 0 },
      { currency: 'USD', total_amount: '0', known_count: 0, unknown_count: 1 },
    ],
    coverage: [
      {
        job_id: wireId(909),
        session_id: ids.session,
        scope_id: wireId(21),
        channel_id: wireId(11),
        status: 'PARTIAL',
        source_capabilities: { version: 'v1', Orders: true, OrderDetail: false },
        reason: 'Source history window limited',
        requested_from: '2026-12-01T00:00:00Z',
        requested_to: '2026-12-03T00:00:00Z',
        observed: [
          {
            covered_from: '2026-12-02T00:00:00Z',
            covered_to: '2026-12-03T00:00:00Z',
            source_complete: false,
            reason: 'Missing earlier page',
            order_count: 2,
          },
        ],
      },
    ],
  });
  const detail = (): Schema['UnifiedOrderDetail'] => ({
    order: {
      ...orders[0]!,
      can_operate: state.canOperate,
      command_order_id: state.canOperate ? ids.core : '',
    },
    dataset_revision: state.revision,
    commercial: {
      takeover_eligible: false,
      registry_id: ids.registry,
      observation_id: ids.oldObservation,
      fingerprint: 'old-commercial-fingerprint',
      core_order_id: ids.core,
      classification: 'OBSERVE_ONLY',
      reason: 'Read-only historical evidence',
      unresolved_lines: state.verified ? [] : ['native:900719925474099501'],
      verified_lines: state.verified ? { 'native:900719925474099501': ids.variant } : {},
      order: structuredClone(evidence),
    },
    latest: {
      ...structuredClone(evidence),
      revision: 'latest:opaque',
      lines: evidence.lines.map((line) => ({
        ...line,
        external_sku: 'LATEST-SKU',
        unit_price: '777',
      })),
    },
    core: {
      id: ids.core,
      reference: 'CORE-REFERENCE',
      channel_code: 'lazada',
      status: 'delivered',
      payment_status: 'paid',
      fulfillment_status: 'delivered',
      currency: 'VND',
      item_count: 1,
      total_minor: 200,
      placed_at: '2026-12-01T12:00:00Z',
      updated_at: '2026-12-01T12:00:00Z',
      items: [],
    },
    history_link_url:
      state.canVerify && !state.verified
        ? `/api/v1/onboarding/sessions/${ids.session}/orders/history/${ids.registry}/links`
        : '',
    history_session_id: ids.session,
    verification: {
      can_verify: state.canVerify && !state.verified,
      reason: state.canVerify ? 'Verified current context' : 'Permission revoked',
      session_id: ids.session,
      registry_id: ids.registry,
      observation_id: ids.observation,
      evidence_fingerprint: 'current-fingerprint',
      lines: [
        {
          line_key: 'native:900719925474099501',
          can_verify: state.canVerify && !state.verified,
          reason: 'History-only label',
          verified_variant_id: state.verified ? ids.variant : '',
        },
      ],
    },
  });
  async function handle(request: Request) {
    const url = new URL(request.url);
    const path = url.pathname;
    if (
      !path.includes('/orders/unified') &&
      !path.includes('/reports/orders/unified') &&
      !path.endsWith(`/orders/history/${ids.registry}/links`)
    )
      return base.handle(request);
    const body = request.method === 'POST' ? await request.json() : undefined;
    state.calls.push({
      method: request.method,
      path,
      query: Object.fromEntries(url.searchParams),
      body,
      csrf: request.headers.get('X-CSRF-Token'),
    });
    const respond = (data: unknown, status = 200) =>
      new Response(JSON.stringify(data), {
        status,
        headers: { 'Content-Type': 'application/json' },
      });
    if (state.failStatus)
      return respond(
        { error: { code: 'TEST_FAILURE', message: 'Authored failure', request_id: '' } },
        state.failStatus,
      );
    if (request.method === 'GET' && url.searchParams.get('shop_id') !== ids.shop)
      return respond({}, 403);
    if (
      url.searchParams.has('dataset_revision') &&
      url.searchParams.get('dataset_revision') !== state.revision
    )
      return respond({}, 409);
    if (path.endsWith('/resolve')) return respond(orders[0]);
    if (path.endsWith('/export'))
      return new Response(
        `logical_id,reference,external_order_id,channel,source_date,kind,state,status,currency,total_amount,amount_source,dataset_revision\r\n${ids.logical},AUTHORED-ORIGINAL,${evidence.external_order_id},lazada,2026-12-01T12:00:00Z,core_with_history,closed,delivered,VND,999,historical,${state.revision}\r\n${ids.other},OTHER-ACCOUNT,${evidence.external_order_id},lazada,2026-12-01T12:00:00Z,history,closed,completed,USD,,unknown,${state.revision}\r\n`,
        { headers: { 'Content-Type': 'text/csv' } },
      );
    if (path === '/api/v1/reports/orders/unified') return respond(summary());
    if (path === `/api/v1/orders/unified/${ids.logical}`) return respond(detail());
    if (path === '/api/v1/orders/unified')
      return respond({
        orders: url.searchParams.get('cursor') ? [orders[1]] : [orders[0]],
        summary: summary(),
        ...(url.searchParams.get('cursor') ? {} : { next_cursor: 'opaque-cursor' }),
      });
    if (request.method === 'POST') {
      if (!state.canVerify || request.headers.get('X-CSRF-Token') !== 'wire-csrf')
        return respond({}, 403);
      const payload = body as Schema['HistoricalLineLinkInput'];
      if (
        payload.observation_id !== ids.observation ||
        payload.evidence_fingerprint !== 'current-fingerprint'
      )
        return respond({}, 409);
      state.verified = true;
      state.revision = 'dataset-wire-2';
      return respond({
        ...detail().commercial,
        registry_id: state.wrongReceipt ? wireId(999) : ids.registry,
        observation_id: ids.observation,
        verified_lines: { [payload.line_key]: payload.variant_id },
      });
    }
    return respond({}, 404);
  }
  return { base, state, ids, orders, summary, detail, handle };
}
