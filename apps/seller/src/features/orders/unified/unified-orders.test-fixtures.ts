// Authored test-only view projections. No HTTP endpoint or operational data.
import {
  UnifiedOrdersError,
  type OriginalMoney,
  type UnifiedOrder,
  type UnifiedOrderQuery,
  type UnifiedOrdersPort,
} from './unified-orders.types';

export const testQuery: UnifiedOrderQuery = {
  shopId: 'orders-test-shop',
  sessionId: 'orders-test-session',
  channelId: '',
  state: '',
  source: 'all',
  from: '2026-12-01T00:00:00.000Z',
  to: '2026-12-03T00:00:00.000Z',
  search: '',
  sku: '',
  status: '',
  datasetRevision: '',
  unresolvedOnly: false,
};
const money = (currency: string, total: string): OriginalMoney => ({
  currency,
  total,
  paid: '0',
  refund: null,
  tax: '5',
  discount: '0',
  fee: '10',
});
export function testOrder(id = 'logical-merged', account = 'seller-A'): UnifiedOrder {
  return {
    shopId: testQuery.shopId,
    sessionId: testQuery.sessionId,
    id,
    href: `/orders/${id}`,
    registryId: `registry-${id}`,
    coreOrderId: 'core-existing',
    observationId: `observation-${id}`,
    fingerprint: `proof-${id}`,
    revision: '9007199254740993',
    number: '90071992547409939999',
    channelId: 'channel-A',
    channelName: 'Lazada A',
    account,
    sources: ['Lịch sử', 'Core/live'],
    sourceAt: '2026-12-01T12:00:00.000Z',
    observedAt: '2026-12-02T12:00:00.000Z',
    state: 'closed',
    payment: 'paid theo nguồn',
    fulfillment: 'delivered',
    cancellation: 'Không có',
    returns: 'refund quan sát 0; chưa nhận hàng vật lý',
    classification: 'OBSERVE_ONLY',
    operational: true,
    canOperate: true,
    commandOrderId: 'core-existing',
    operationReason: 'Core đã sở hữu đơn; quyền từng lệnh vẫn do backend xác minh.',
    verification: {
      canVerify: true,
      reason: 'Chỉ xác minh lịch sử; không cấp quyền vận hành',
      sessionId: 'authoritative-history-session',
      registryId: `registry-${id}`,
      observationId: `observation-${id}`,
      fingerprint: `proof-${id}`,
      historyLinkUrl: `/api/v1/onboarding/sessions/authoritative-history-session/orders/history/registry-${id}/links`,
    },
    test: true,
    redacted: true,
    complete: true,
    reasons: [],
    money: money('VND', '999'),
    lines: [100, 250].map((value, index) => ({
      key: `native:900719925474099500${index}`,
      nativeLineId: `900719925474099500${index}`,
      nativeProductId: '9007199254740996000',
      nativeVariantId: '9007199254740997000',
      originalSku: 'OLD-SKU',
      originalName: 'Áo navy gốc',
      coreSku: index === 0 ? 'RENAMED-CORE' : null,
      coreVariantId: index === 0 ? 'variant-existing' : null,
      quantity: '1',
      unitPrice: String(value),
      lineTotal: String(value),
      tax: index === 0 ? '0' : null,
      discount: '0',
      currency: 'VND',
      unresolved: index === 1,
      reason: index === 1 ? 'Listing đã xóa; cần xác minh thủ công' : '',
      canVerify: index === 1,
    })),
    audit: [],
  };
}
export function unifiedTestPort() {
  const historyOnly = testOrder('logical-history', 'seller-B');
  historyOnly.channelId = 'channel-B';
  historyOnly.channelName = 'Lazada B';
  historyOnly.sources = ['Lịch sử'];
  historyOnly.coreOrderId = null;
  historyOnly.operational = false;
  historyOnly.canOperate = false;
  historyOnly.commandOrderId = null;
  historyOnly.operationReason = 'Chưa được tiếp quản; quan sát không cấp quyền kho.';
  historyOnly.money = money('USD', '25.75');
  historyOnly.lines.forEach((line) => {
    line.currency = 'USD';
    line.unitPrice = '12.875';
    line.lineTotal = '12.875';
  });
  const pos = testOrder('logical-pos', 'POS');
  pos.channelId = 'channel-pos';
  pos.channelName = 'Bán tại quầy';
  pos.registryId = null;
  pos.sources = ['POS'];
  pos.number = 'POS-EXISTING';
  pos.money = money('VND', '1200');
  pos.lines = [];
  const state = {
    orders: [testOrder(), historyOnly, pos],
    read: true,
    failed: false,
    pageSize: 2,
    version: 'datasetRevision-test-1',
    calls: [] as { kind: string; input: unknown; key?: string }[],
  };
  const directory = {
    canFilterUnresolved: true,
    shops: [
      {
        id: testQuery.shopId,
        name: 'Shop kiểm thử',
        canRead: true,
        channels: [
          { id: 'channel-A', name: 'Lazada A', account: 'seller-A' },
          { id: 'channel-B', name: 'Lazada B', account: 'seller-B' },
          { id: 'channel-pos', name: 'POS', account: 'POS' },
        ],
      },
    ],
    states: [
      { value: 'closed', label: 'Đã đóng' },
      { value: 'open', label: 'Đang mở' },
    ],
  };
  const assert = (scope: { shopId: string; sessionId: string }) => {
    if (!state.read || scope.shopId !== testQuery.shopId || scope.sessionId !== testQuery.sessionId)
      throw new UnifiedOrdersError('permission');
    if (state.failed) throw new UnifiedOrdersError('unavailable');
  };
  const filtered = (query: UnifiedOrderQuery) =>
    state.orders.filter(
      (order) =>
        (!query.channelId || order.channelId === query.channelId) &&
        (!query.state || order.state === query.state) &&
        (query.source !== 'history' || (!order.operational && order.sources.includes('Lịch sử'))) &&
        (query.source !== 'core_with_history' ||
          (order.operational && order.sources.includes('Lịch sử'))) &&
        (query.source !== 'live' || (order.operational && !order.sources.includes('Lịch sử'))) &&
        (query.source !== 'pos' || order.channelId === 'channel-pos') &&
        (!query.unresolvedOnly || order.lines.some((line) => line.unresolved)) &&
        (!query.from || order.sourceAt! >= query.from) &&
        (!query.to || order.sourceAt! < query.to) &&
        (!query.status || order.fulfillment === query.status) &&
        (!query.sku ||
          order.lines.some(
            (line) => line.originalSku.includes(query.sku) || line.coreSku?.includes(query.sku),
          )) &&
        (!query.search || [order.number].some((text) => text.includes(query.search))),
    );
  const summary = (orders: UnifiedOrder[]) => ({
    total: String(orders.length),
    history: String(orders.filter((row) => row.sources.includes('Lịch sử')).length),
    operational: String(orders.filter((row) => row.operational).length),
    open: String(orders.filter((row) => row.state === 'open').length),
    unresolved: String(orders.filter((row) => row.lines.some((line) => line.unresolved)).length),
    errors: '0',
    amounts: [...new Set(orders.map((row) => row.money.currency))].map((currency) => {
      const rows = orders.filter((row) => row.money.currency === currency);
      return {
        ...money(currency, ''),
        knownCount: String(rows.filter((row) => row.money.total !== null).length),
        unknownCount: String(rows.filter((row) => row.money.total === null).length),
        total:
          currency === 'VND'
            ? rows.reduce((total, row) => total + BigInt(row.money.total ?? '0'), 0n).toString()
            : '25.75',
        paid: '0',
        refund: null,
        tax: null,
        fee: null,
        discount: '0',
      };
    }),
    definition:
      'Một identity logic được server tính một lần; số liệu fixture chỉ phục vụ kiểm thử.',
  });
  const result = (query: UnifiedOrderQuery) => {
    if (query.datasetRevision && query.datasetRevision !== state.version)
      throw new UnifiedOrdersError('stale');
    const rows = filtered(query);
    return {
      query: structuredClone(query),
      datasetRevision: state.version,
      summary: summary(rows),
      coverage: [
        {
          channelId: 'channel-A',
          account: 'seller-A',
          from: query.from,
          to: query.to,
          complete: true,
          reason: '',
          test: true,
        },
        {
          channelId: 'channel-B',
          account: 'seller-B',
          from: '2026-12-02T00:00:00.000Z',
          to: query.to,
          complete: false,
          reason: 'Quyền API lịch sử giới hạn; còn khoảng ngày chưa đọc',
          test: true,
        },
      ].filter((row) => !query.channelId || row.channelId === query.channelId),
      orders: structuredClone(rows),
      nextCursor: null as string | null,
    };
  };
  const port: UnifiedOrdersPort = {
    directory: async () => {
      state.calls.push({ kind: 'directory', input: null });
      return {
        ...structuredClone(directory),
        shops: directory.shops.map((shop) => ({ ...shop, canRead: state.read })),
      };
    },
    list: async (query, cursor) => {
      state.calls.push({ kind: 'list', input: { query: structuredClone(query), cursor } });
      assert(query);
      const page = result(query);
      const start = cursor ? Number(cursor) : 0;
      page.orders = page.orders.slice(start, start + state.pageSize);
      page.nextCursor =
        start + state.pageSize < Number(page.summary.total) ? String(start + state.pageSize) : null;
      return page;
    },
    detail: async (scope, id) => {
      state.calls.push({ kind: 'detail', input: { ...scope, id } });
      assert(scope);
      const order = state.orders.find((row) => row.id === id);
      if (!order) throw new UnifiedOrdersError('permission');
      return { ...scope, datasetRevision: state.version, order: structuredClone(order) };
    },
    report: async (query, datasetRevision) => {
      state.calls.push({ kind: 'report', input: { query, datasetRevision } });
      assert(query);
      if (datasetRevision !== state.version) throw new UnifiedOrdersError('stale');
      const { orders: _rows, nextCursor: _cursor, ...report } = result(query);
      return report;
    },
    download: async (query, datasetRevision) => {
      state.calls.push({ kind: 'export', input: { query, datasetRevision } });
      assert(query);
      if (datasetRevision !== state.version) throw new UnifiedOrdersError('stale');
      const page = result(query);
      const header = [
        'logical_id',
        'reference',
        'external_order_id',
        'channel',
        'source_date',
        'kind',
        'state',
        'status',
        'currency',
        'total_amount',
        'amount_source',
        'dataset_revision',
      ];
      const rows = page.orders.map((order) => [
        order.id,
        order.number,
        order.number,
        order.channelName,
        order.sourceAt ?? '',
        order.sources.join('+'),
        order.classification,
        order.state,
        order.money.currency,
        order.money.total ?? '',
        'original',
        datasetRevision,
      ]);
      return new Blob(
        [
          [header, ...rows]
            .map((row) => row.map((value) => `"${value.replaceAll('"', '""')}"`).join(','))
            .join('\r\n'),
        ],
        { type: 'text/csv;charset=utf-8' },
      );
    },
    searchCore: async (scope, search) => {
      state.calls.push({ kind: 'searchCore', input: { ...scope, search } });
      assert(scope);
      return [{ id: 'verified-variant', sku: 'VERIFIED-M', name: 'Áo Core xác minh' }];
    },
    linkHistory: async (input, key) => {
      state.calls.push({ kind: 'linkHistory', input: structuredClone(input), key });
      assert(input);
      const order = state.orders.find((row) => row.id === input.orderId);
      if (
        !order ||
        input.observationId !== order.observationId ||
        input.fingerprint !== order.fingerprint ||
        input.revision !== order.revision
      )
        throw new UnifiedOrdersError('stale');
      const line = order.lines.find((row) => row.key === input.lineKey);
      if (!line?.canVerify) throw new UnifiedOrdersError('permission');
      if (
        !order.verification?.canVerify ||
        input.historyLinkUrl !== order.verification.historyLinkUrl ||
        input.historySessionId !== order.verification.sessionId
      )
        throw new UnifiedOrdersError('permission');
      line.coreVariantId = input.variantId;
      line.coreSku = 'VERIFIED-M';
      line.unresolved = false;
      line.canVerify = false;
      order.audit.push({
        id: 'authored-audit',
        actor: 'Actor kiểm thử',
        at: '2026-12-14T00:00:00Z',
        reason: input.reason,
        lineKey: input.lineKey,
        variantId: input.variantId,
      });
      state.version = 'datasetRevision-after-verification';
      return {
        registryId: order.registryId!,
        observationId: order.observationId,
        verifiedLines: { [input.lineKey]: input.variantId },
      };
    },
  };
  return { port, state };
}
