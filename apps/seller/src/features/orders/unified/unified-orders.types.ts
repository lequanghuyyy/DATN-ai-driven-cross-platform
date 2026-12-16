/** UI projections for the generated AI03-20 HTTP adapter. */
export interface OrderScope {
  shopId: string;
  sessionId: string;
}
export interface UnifiedOrderQuery extends OrderScope {
  channelId: string;
  state: string;
  source: 'all' | 'history' | 'core_with_history' | 'live' | 'pos';
  from: string;
  to: string;
  search: string;
  sku: string;
  status: string;
  datasetRevision: string;
  unresolvedOnly: boolean;
}
export interface OrderDirectory {
  canFilterUnresolved?: boolean;
  shops: {
    id: string;
    name: string;
    canRead: boolean;
    channels: { id: string; name: string; account: string }[];
  }[];
  states: { value: string; label: string }[];
}
export interface OriginalMoney {
  currency: string;
  total: string | null;
  paid: string | null;
  refund: string | null;
  tax: string | null;
  discount: string | null;
  fee: string | null;
}
export interface OrderCoverage {
  sourceCapabilities?: string[];
  channelId: string;
  account: string;
  from: string | null;
  to: string | null;
  complete: boolean;
  reason: string;
  test: boolean;
}
export interface OrderSummary {
  total: string;
  history: string;
  operational: string;
  open: string;
  unresolved: string;
  errors: string;
  amounts: (OriginalMoney & { knownCount: string; unknownCount: string })[];
  definition: string;
}
export interface UnifiedOrderLine {
  key: string;
  nativeLineId: string;
  nativeProductId: string;
  nativeVariantId: string;
  originalSku: string;
  originalName: string;
  coreSku: string | null;
  coreVariantId: string | null;
  quantity: string;
  unitPrice: string | null;
  lineTotal: string | null;
  tax: string | null;
  discount: string | null;
  currency: string;
  unresolved: boolean;
  reason: string;
  canVerify: boolean;
  currentEvidence?: {
    sku: string;
    unitPrice: string | null;
    currency: string;
    productId: string;
    variantId: string;
    at: string;
  };
}
export interface UnifiedOrder extends OrderScope {
  /** Server-owned logical identity shared by history and live. Never derive from native order number. */
  id: string;
  href: string;
  registryId: string | null;
  coreOrderId: string | null;
  observationId: string;
  fingerprint: string;
  revision: string;
  number: string;
  channelId: string;
  channelName: string;
  account: string;
  sources: string[];
  sourceAt: string | null;
  observedAt: string | null;
  state: string;
  payment: string;
  fulfillment: string;
  cancellation: string;
  returns: string;
  classification: string;
  operational: boolean;
  canOperate: boolean;
  commandOrderId: string | null;
  operationReason: string;
  verification: null | {
    canVerify: boolean;
    reason: string;
    sessionId: string;
    registryId: string;
    observationId: string;
    fingerprint: string;
    historyLinkUrl: string;
  };
  test: boolean;
  redacted: boolean;
  complete: boolean;
  reasons: string[];
  money: OriginalMoney;
  lines: UnifiedOrderLine[];
  audit: {
    id: string;
    actor: string;
    at: string;
    reason: string;
    lineKey: string;
    variantId: string;
  }[];
  auditAvailable?: boolean;
  coreState?: string;
  latestState?: string;
}
export interface UnifiedOrderPage {
  query: UnifiedOrderQuery;
  datasetRevision: string;
  summary: OrderSummary;
  coverage: OrderCoverage[];
  orders: UnifiedOrder[];
  nextCursor: string | null;
}
export interface UnifiedOrderDetail extends OrderScope {
  datasetRevision: string;
  order: UnifiedOrder;
}
export interface HistoricalLinkInput extends OrderScope {
  historyLinkUrl: string;
  historySessionId: string;
  orderId: string;
  registryId: string;
  observationId: string;
  revision: string;
  fingerprint: string;
  lineKey: string;
  variantId: string;
  reason: string;
  confirmed: true;
}
export interface UnifiedOrdersPort {
  resolve?(
    scope: OrderScope,
    coreOrderId: string,
    registryId: string,
    signal: AbortSignal,
  ): Promise<UnifiedOrder>;
  download(query: UnifiedOrderQuery, datasetRevision: string, signal: AbortSignal): Promise<Blob>;
  directory(signal: AbortSignal): Promise<OrderDirectory>;
  list(
    query: UnifiedOrderQuery,
    cursor: string | null,
    signal: AbortSignal,
  ): Promise<UnifiedOrderPage>;
  detail(scope: OrderScope, logicalId: string, signal: AbortSignal): Promise<UnifiedOrderDetail>;
  report(
    query: UnifiedOrderQuery,
    datasetRevision: string,
    signal: AbortSignal,
  ): Promise<Omit<UnifiedOrderPage, 'orders' | 'nextCursor'>>;
  searchCore(
    scope: OrderScope,
    search: string,
    signal: AbortSignal,
  ): Promise<{ id: string; sku: string; name: string }[]>;
  linkHistory(
    input: HistoricalLinkInput,
    key: string,
    signal: AbortSignal,
  ): Promise<{ registryId: string; observationId: string; verifiedLines: Record<string, string> }>;
}
export class UnifiedOrdersError extends Error {
  constructor(
    public readonly code: 'permission' | 'stale' | 'disabled' | 'unavailable' | 'invalid',
  ) {
    super(code);
  }
}
