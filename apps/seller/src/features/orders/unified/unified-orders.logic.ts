import {
  UnifiedOrdersError,
  type OrderScope,
  type OrderSummary,
  type UnifiedOrder,
  type UnifiedOrderPage,
  type UnifiedOrderQuery,
} from './unified-orders.types';

export const queryKey = (query: UnifiedOrderQuery) =>
  JSON.stringify([
    query.shopId,
    query.sessionId,
    query.channelId,
    query.state,
    query.source,
    query.from,
    query.to,
    query.search,
    query.sku,
    query.status,
    query.datasetRevision,
    query.unresolvedOnly,
  ]);
export const scopeKey = (scope: OrderScope) => JSON.stringify([scope.shopId, scope.sessionId]);
export function readUnifiedQuery(search = location.search): UnifiedOrderQuery {
  const p = new URLSearchParams(search);
  const source = p.get('source');
  return {
    shopId: p.get('shop') ?? '',
    sessionId: p.get('session') ?? '',
    channelId: p.get('channel') ?? '',
    state: p.get('state') ?? '',
    source: (source ?? 'all') as UnifiedOrderQuery['source'],
    from: p.get('from') ?? '',
    to: p.get('to') ?? '',
    search: p.get('q') ?? '',
    sku: p.get('sku') ?? '',
    status: p.get('status') ?? '',
    datasetRevision: p.get('dataset_revision') ?? '',
    unresolvedOnly: p.get('unresolved') === '1',
  };
}
export function unifiedHref(
  query: UnifiedOrderQuery,
  kind: 'orders' | 'reports' = 'orders',
  id?: string,
) {
  const p = new URLSearchParams({ view: 'unified' });
  for (const [key, value] of Object.entries({
    shop: query.shopId,
    session: query.sessionId,
    channel: query.channelId,
    state: query.state,
    source: query.source === 'all' ? '' : query.source,
    from: query.from,
    to: query.to,
    q: query.search,
    sku: query.sku,
    status: query.status,
    dataset_revision: query.datasetRevision,
    unresolved: query.unresolvedOnly ? '1' : '',
  }))
    if (value) p.set(key, value);
  return `/${kind}${id ? `/${encodeURIComponent(id)}` : ''}?${p}`;
}
export function unifiedOrderHref(query: UnifiedOrderQuery, order: UnifiedOrder) {
  const canonical = `/orders/${encodeURIComponent(order.id)}`;
  if (order.href !== canonical) throw new UnifiedOrdersError('permission');
  return unifiedHref(query, 'orders', order.id);
}
export function onboardingHref(query: UnifiedOrderQuery) {
  const p = new URLSearchParams({ section: 'listing-review' });
  if (query.shopId) p.set('reviewShop', query.shopId);
  if (query.sessionId) p.set('reviewSession', query.sessionId);
  return `/ai?${p}`;
}
export function validQuery(query: UnifiedOrderQuery) {
  return (
    Boolean(query.shopId) &&
    ['all', 'history', 'core_with_history', 'live', 'pos'].includes(query.source) &&
    (!query.state || ['open', 'closed', 'unknown'].includes(query.state)) &&
    query.search.length <= 128 &&
    query.sku.length <= 128 &&
    query.status.length <= 64 &&
    ((!query.from && !query.to) ||
      (Boolean(query.from && query.to) &&
        Number.isFinite(Date.parse(query.from)) &&
        Number.isFinite(Date.parse(query.to)) &&
        Date.parse(query.from) < Date.parse(query.to)))
  );
}
export function originalAmount(amount: string | null, currency: string) {
  if (amount === null) return 'Chưa có';
  if (!/^-?\d+(\.\d+)?$/.test(amount)) return `${amount} ${currency}`;
  const [whole, fraction] = amount.split('.');
  return `${whole!.replace(/\B(?=(\d{3})+(?!\d))/g, '.')}${fraction === undefined ? '' : `,${fraction}`}\u2009${currency}`;
}
export function assertOrder(scope: OrderScope, order: UnifiedOrder, id?: string) {
  if (
    scopeKey(scope) !== scopeKey(order) ||
    (id && order.id !== id) ||
    !order.id ||
    order.href !== `/orders/${encodeURIComponent(order.id)}` ||
    (order.canOperate && (!order.commandOrderId || order.commandOrderId !== order.coreOrderId)) ||
    new Set(order.lines.map((line) => line.key)).size !== order.lines.length
  )
    throw new UnifiedOrdersError('permission');
  return order;
}
export function assertPage(query: UnifiedOrderQuery, page: UnifiedOrderPage) {
  if (
    queryKey(query) !== queryKey(page.query) ||
    !page.datasetRevision ||
    (Boolean(query.datasetRevision) && page.datasetRevision !== query.datasetRevision) ||
    !/^\d+$/.test(page.summary.total) ||
    new Set(page.orders.map((order) => order.id)).size !== page.orders.length ||
    BigInt(page.summary.total) < BigInt(page.orders.length) ||
    page.summary.amounts.some(
      (amount) => !/^\d+$/.test(amount.knownCount) || !/^\d+$/.test(amount.unknownCount),
    ) ||
    new Set(page.summary.amounts.map((amount) => amount.currency)).size !==
      page.summary.amounts.length
  )
    throw new UnifiedOrdersError('stale');
  for (const order of page.orders) {
    assertOrder(query, order);
    if (query.channelId && order.channelId !== query.channelId)
      throw new UnifiedOrdersError('permission');
  }
  return page;
}
export const sameSummary = (a: OrderSummary, b: OrderSummary) =>
  JSON.stringify(a) === JSON.stringify(b);
