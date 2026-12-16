import * as api from '../../../api/unified-orders';
import type { components } from '../../../api/generated/openapi';
import { loadAuthorizedReviewShops } from '../../ai/listing-review/listing-review.http';
import { listProducts, getProduct } from '../../../api/products';
import { ApiRequestError } from '../../../core/api-error';
import {
  UnifiedOrdersError,
  type OrderScope,
  type UnifiedOrderQuery,
  type UnifiedOrder,
  type OrderSummary,
  type OrderCoverage,
  type UnifiedOrdersPort,
} from './unified-orders.types';
import { assertOrder } from './unified-orders.logic';
type WireOrder = components['schemas']['UnifiedOrder'];
const integer = (n: number) => {
  if (!Number.isSafeInteger(n) || n < 0) throw new UnifiedOrdersError('invalid');
  return String(n);
};
const coreAmount = (n: number, currency: string) => {
  if (!Number.isSafeInteger(n)) throw new UnifiedOrdersError('invalid');
  let scale: number;
  try {
    scale =
      new Intl.NumberFormat('en', { style: 'currency', currency }).resolvedOptions()
        .maximumFractionDigits ?? 0;
  } catch {
    throw new UnifiedOrdersError('invalid');
  }
  // Place the decimal in the digits: floating-point division can round safe integer minors.
  const sign = n < 0 ? '-' : '';
  const digits = String(n)
    .replace(/^-/, '')
    .padStart(scale + 1, '0');
  return scale === 0
    ? `${sign}${digits}`
    : `${sign}${digits.slice(0, -scale)}.${digits.slice(-scale)}`;
};
const amount = (currency: string, total: string | null) => ({
  currency,
  total,
  paid: null,
  refund: null,
  tax: null,
  discount: null,
  fee: null,
});
const key = (s: OrderScope, id: string) => JSON.stringify([s.shopId, s.sessionId, id]);
function wireFilter(
  query: UnifiedOrderQuery,
  revision = query.datasetRevision,
): api.UnifiedWireFilter {
  if (query.unresolvedOnly) throw new UnifiedOrdersError('invalid');
  return {
    shop_id: query.shopId,
    ...(query.sessionId ? { session_id: query.sessionId } : {}),
    ...(query.channelId ? { channel_id: query.channelId } : {}),
    ...(query.state ? { state: query.state } : {}),
    ...(query.status ? { status: query.status } : {}),
    ...(query.source !== 'all' ? { kind: query.source } : {}),
    ...(query.search ? { q: query.search } : {}),
    ...(query.sku ? { sku: query.sku } : {}),
    ...(query.from ? { from: query.from } : {}),
    ...(query.to ? { to: query.to } : {}),
    ...(revision ? { dataset_revision: revision } : {}),
  };
}
function summary(value: components['schemas']['UnifiedSummary']): OrderSummary {
  return {
    total: integer(value.total_count),
    history: integer(value.history_count),
    operational: integer(value.core_count),
    open: integer(value.open_count),
    unresolved: 'Chưa có số tổng',
    errors: integer(value.blocked_count),
    amounts: value.money.map((row) => ({
      ...amount(row.currency, row.total_amount),
      knownCount: integer(row.known_count),
      unknownCount: integer(row.unknown_count),
    })),
    definition:
      'Giá trị đơn gốc, không phải doanh thu đã thu hoặc bút toán kế toán. Lịch sử/Core được server khử trùng theo logical ID.',
  };
}
function coverage(value: components['schemas']['UnifiedSummary']): OrderCoverage[] {
  const capabilities = (source: Record<string, unknown>) =>
    Object.entries({
      Orders: 'Đọc đơn',
      OrderDetail: 'Chi tiết đơn',
      VariantDetail: 'Chi tiết biến thể',
      Catalog: 'Đọc danh mục',
      Drafts: 'Bản nháp',
      StableCatalogToken: 'Mốc danh mục ổn định',
      AuthoritativeCatalogTotal: 'Tổng danh mục có xác nhận',
      FamilyCoverage: 'Độ đủ nhóm biến thể',
    }).flatMap(([key, label]) =>
      typeof source[key] === 'boolean' ? [`${label}: ${source[key] ? 'có' : 'không'}`] : [],
    );
  return value.coverage.flatMap((row) =>
    row.observed.length
      ? row.observed.map((observed) => ({
          channelId: row.channel_id,
          account: `Kênh ${row.channel_id} · Phiên ${row.session_id}`,
          from: observed.covered_from,
          to: observed.covered_to,
          complete: observed.source_complete,
          reason: [
            row.reason,
            observed.reason,
            `Yêu cầu ${row.requested_from} → ${row.requested_to}`,
          ]
            .filter(Boolean)
            .join(' · '),
          test: false,
          sourceCapabilities: capabilities(row.source_capabilities),
        }))
      : [
          {
            channelId: row.channel_id,
            account: `Kênh ${row.channel_id}`,
            from: null,
            to: null,
            complete: false,
            reason: row.reason || 'Chưa có chứng cứ cửa sổ nguồn',
            test: false,
            sourceCapabilities: capabilities(row.source_capabilities),
          },
        ],
  );
}
function order(scope: OrderScope, value: WireOrder): UnifiedOrder {
  const row: UnifiedOrder = {
    ...scope,
    id: value.id,
    href: value.href,
    registryId: value.registry_id || null,
    coreOrderId: value.core_order_id || null,
    commandOrderId: value.command_order_id || null,
    canOperate: value.can_operate,
    operational: Boolean(value.core_order_id),
    observationId: '',
    fingerprint: '',
    revision: '',
    number: value.reference || value.external_order_id || value.id,
    channelId: value.channel_id,
    channelName: value.channel_code,
    account: value.channel_id,
    sources:
      value.kind === 'core_with_history'
        ? ['Lịch sử', 'Core/live']
        : [value.kind === 'history' ? 'Lịch sử' : value.kind === 'pos' ? 'POS' : 'Core/live'],
    sourceAt: value.source_date,
    observedAt: null,
    state: value.status,
    payment: value.payment_status,
    fulfillment: value.fulfillment_status,
    cancellation: 'Xem trạng thái nguồn và Core',
    returns: 'Chưa có chứng cứ hoàn hàng trong danh sách',
    classification: value.state,
    operationReason: value.source_reason,
    verification: null,
    test: false,
    redacted: true,
    complete: false,
    reasons: [],
    money: amount(value.currency, value.total_amount),
    lines: [],
    audit: [],
  };
  if (value.shop_id !== scope.shopId) throw new UnifiedOrdersError('permission');
  return assertOrder(scope, row);
}
function detail(scope: OrderScope, value: api.UnifiedWireDetail): UnifiedOrder {
  const row = order(scope, value.order),
    commercial = value.commercial,
    evidence = commercial?.order ?? value.latest,
    verify = value.verification;
  row.verification = {
    canVerify: verify.can_verify,
    reason: verify.reason,
    sessionId: verify.session_id,
    registryId: verify.registry_id,
    observationId: verify.observation_id,
    fingerprint: verify.evidence_fingerprint,
    historyLinkUrl: value.history_link_url,
  };
  row.observationId = verify.observation_id || commercial?.observation_id || '';
  row.fingerprint = verify.evidence_fingerprint || commercial?.fingerprint || '';
  row.revision = value.dataset_revision;
  row.classification = commercial?.classification ?? value.order.state;
  row.reasons = [commercial?.reason, value.order.source_reason].filter((s): s is string =>
    Boolean(s),
  );
  if (evidence) {
    row.revision = value.dataset_revision;
    row.complete = evidence.lines_complete;
    row.state = evidence.external_status;
    row.test = evidence.test === true;
    row.redacted = Boolean(evidence.redaction);
    row.observedAt = evidence.source_at;
    const amounts = evidence.amounts ?? {};
    row.money = {
      ...amount(evidence.currency, evidence.total ?? null),
      paid: amounts.paid ?? amounts.paid_total ?? null,
      refund: amounts.refund ?? amounts.refund_total ?? null,
      tax: amounts.tax ?? amounts.tax_total ?? null,
      discount: amounts.discount ?? amounts.discount_total ?? null,
      fee: amounts.fee ?? amounts.fee_total ?? amounts.extra ?? null,
    };
    row.lines = evidence.lines.map((line, index) => {
      const identified =
        Boolean(line.external_line_id) &&
        evidence.lines.filter((other) => other.external_line_id === line.external_line_id)
          .length === 1;
      const lineKey = identified ? `native:${line.external_line_id}` : `unidentified-row:${index}`;
      const permission = verify.lines.find((p) => p.line_key === lineKey);
      const matches =
        value.latest?.lines.filter((row) => row.external_line_id === line.external_line_id) ?? [];
      const current = identified && matches.length === 1 ? matches[0] : undefined;
      const coreVariant =
        permission?.verified_variant_id || commercial?.verified_lines[lineKey] || null;
      const core = value.core?.items?.find((item) => item.variant_id === coreVariant);
      return {
        key: lineKey,
        nativeLineId: line.external_line_id,
        nativeProductId: line.external_product_id ?? '',
        nativeVariantId: line.external_variant_id ?? '',
        originalSku: line.external_sku ?? '',
        originalName: line.source_metadata?.name ?? line.source_metadata?.title ?? '',
        coreSku: core?.sku ?? null,
        coreVariantId: coreVariant,
        quantity: integer(line.quantity),
        unitPrice: line.unit_price ?? null,
        lineTotal: line.line_total ?? null,
        tax: line.tax_total ?? null,
        discount: line.discount_total ?? null,
        currency: evidence.currency,
        unresolved: commercial?.unresolved_lines.includes(lineKey) ?? !coreVariant,
        reason: identified
          ? (permission?.reason ?? commercial?.reason ?? '')
          : 'Thiếu hoặc trùng mã dòng nguồn; chỉ xem chứng cứ, chưa thể xác minh.',
        canVerify: permission?.can_verify === true && Boolean(current),
        ...(current
          ? {
              currentEvidence: {
                sku: current.external_sku ?? '',
                unitPrice: current.unit_price ?? null,
                currency: value.latest!.currency,
                productId: current.external_product_id ?? '',
                variantId: current.external_variant_id ?? '',
                at: value.latest!.source_at,
              },
            }
          : {}),
      };
    });
  } else if (value.core) {
    row.complete = true;
    row.lines = (value.core.items ?? []).map((item) => ({
      key: item.id ?? item.variant_id,
      nativeLineId: '',
      nativeProductId: '',
      nativeVariantId: '',
      originalSku: item.sku,
      originalName: item.name,
      coreSku: item.sku,
      coreVariantId: item.variant_id,
      quantity: integer(item.quantity),
      unitPrice: coreAmount(item.unit_price_minor, value.core!.currency),
      lineTotal: coreAmount(item.line_total_minor, value.core!.currency),
      tax: null,
      discount: null,
      currency: value.core!.currency,
      unresolved: false,
      reason: 'Snapshot Core tại lúc bán',
      canVerify: false,
    }));
  }
  const latest = value.latest;
  row.auditAvailable = false;
  row.coreState = value.core?.status;
  row.latestState = latest?.external_status;
  row.payment = latest?.payment_status || value.order.payment_status;
  row.fulfillment = value.order.fulfillment_status;
  row.cancellation = 'API chưa có trạng thái hủy riêng; xem trạng thái nguồn/Core';
  row.returns =
    latest?.refunds
      ?.map(
        (refund) =>
          `${refund.external_refund_id}: ${refund.status} · ${refund.amount ?? 'Chưa có'} ${refund.currency}`,
      )
      .join('; ') || 'Chưa có quan sát hoàn tiền; không suy hàng đã nhận';
  return assertOrder(scope, row);
}
function fail(cause: unknown): never {
  if (cause instanceof UnifiedOrdersError) throw cause;
  if (cause instanceof ApiRequestError) {
    if (cause.status === 401 || cause.status === 403) throw new UnifiedOrdersError('permission');
    if (cause.status === 404) throw new UnifiedOrdersError('disabled');
    if (cause.status === 409) throw new UnifiedOrdersError('stale');
    if (cause.status === 400) throw new UnifiedOrdersError('invalid');
  }
  throw new UnifiedOrdersError('unavailable');
}
export function createUnifiedOrdersPort(): UnifiedOrdersPort {
  const proofs = new Map<string, api.UnifiedWireDetail>();
  async function read(scope: OrderScope, id: string, signal: AbortSignal) {
    const wire = await api.readUnifiedOrder(scope.shopId, id, signal);
    const row = detail(scope, wire);
    proofs.set(key(scope, row.id), structuredClone(wire));
    return { ...scope, datasetRevision: wire.dataset_revision, order: row };
  }
  return {
    async directory(signal) {
      try {
        const shops = await loadAuthorizedReviewShops(signal);
        return {
          canFilterUnresolved: false,
          shops: shops.map((shop) => ({
            id: shop.id,
            name: shop.name,
            canRead: shop.canRead,
            channels: [
              ...shop.sources.map((source) => ({
                id: source.channelId,
                name: source.name,
                account: source.seller,
              })),
              { id: '', name: 'Bán tại quầy', account: 'POS' },
            ],
          })),
          states: [
            { value: 'open', label: 'Đang mở' },
            { value: 'closed', label: 'Đã đóng' },
            { value: 'unknown', label: 'Chưa rõ' },
          ],
        };
      } catch (cause) {
        return fail(cause);
      }
    },
    async list(query, cursor, signal) {
      try {
        const page = await api.listUnifiedOrders(
          { ...wireFilter(query), limit: 50, ...(cursor ? { cursor } : {}) },
          signal,
        );
        return {
          query: structuredClone(query),
          datasetRevision: page.summary.dataset_revision,
          summary: summary(page.summary),
          coverage: coverage(page.summary),
          orders: page.orders.map((row) => order(query, row)),
          nextCursor: page.next_cursor ?? null,
        };
      } catch (cause) {
        return fail(cause);
      }
    },
    async detail(scope, id, signal) {
      try {
        return await read(scope, id, signal);
      } catch (cause) {
        return fail(cause);
      }
    },
    async resolve(scope, coreOrderId, registryId, signal) {
      try {
        const row = await api.resolveUnifiedOrder(
          {
            shop_id: scope.shopId,
            ...(coreOrderId ? { core_order_id: coreOrderId } : {}),
            ...(registryId ? { registry_id: registryId } : {}),
          },
          signal,
        );
        return order(scope, row);
      } catch (cause) {
        return fail(cause);
      }
    },
    async report(query, revision, signal) {
      try {
        const report = await api.reportUnifiedOrders(wireFilter(query, revision), signal);
        if (report.dataset_revision !== revision) throw new UnifiedOrdersError('stale');
        return {
          query: structuredClone(query),
          datasetRevision: report.dataset_revision,
          summary: summary(report),
          coverage: coverage(report),
        };
      } catch (cause) {
        return fail(cause);
      }
    },
    async download(query, revision, signal) {
      try {
        const csv = await api.exportUnifiedOrders(wireFilter(query, revision), signal);
        return new Blob([csv], { type: 'text/csv;charset=utf-8' });
      } catch (cause) {
        return fail(cause);
      }
    },
    async searchCore(scope, search, signal) {
      try {
        const shops = await loadAuthorizedReviewShops(signal);
        if (!shops.some((shop) => shop.id === scope.shopId && shop.canRead))
          throw new UnifiedOrdersError('permission');
        const page = await listProducts({ q: search, limit: 5 }, signal);
        const details = await Promise.all(
          page.items.map((product) => getProduct(product.id, signal)),
        );
        return details
          .flatMap((product) =>
            (product.variants ?? [])
              .filter((variant) => variant.sku.toLowerCase().includes(search.toLowerCase()))
              .map((variant) => ({
                id: variant.id,
                sku: variant.sku,
                name: product.name,
              })),
          )
          .slice(0, 5);
      } catch (cause) {
        return fail(cause);
      }
    },
    async linkHistory(input, keyValue, signal) {
      try {
        const cached = proofs.get(key(input, input.orderId));
        if (!cached) throw new UnifiedOrdersError('stale');
        const fresh = await api.readUnifiedOrder(input.shopId, input.orderId, signal);
        const v = fresh.verification;
        const old = cached.verification;
        const line = v.lines.find((row) => row.line_key === input.lineKey);
        if (
          fresh.order.shop_id !== input.shopId ||
          fresh.order.id !== input.orderId ||
          !v.can_verify ||
          !line?.can_verify ||
          v.session_id !== input.historySessionId ||
          v.registry_id !== input.registryId ||
          v.observation_id !== input.observationId ||
          v.evidence_fingerprint !== input.fingerprint ||
          fresh.history_link_url !== input.historyLinkUrl ||
          JSON.stringify(v) !== JSON.stringify(old)
        )
          throw new UnifiedOrdersError('permission');
        const expected = `/api/v1/onboarding/sessions/${encodeURIComponent(v.session_id)}/orders/history/${encodeURIComponent(v.registry_id)}/links`;
        if (fresh.history_link_url !== expected) throw new UnifiedOrdersError('permission');
        const receipt = await api.linkUnifiedHistory(
          v.session_id,
          v.registry_id,
          {
            shop_id: input.shopId,
            observation_id: v.observation_id,
            line_key: input.lineKey,
            variant_id: input.variantId,
            evidence_fingerprint: v.evidence_fingerprint,
            reason: input.reason,
            confirmed: true,
          },
          keyValue,
          signal,
        );
        if (
          receipt.registry_id !== v.registry_id ||
          receipt.observation_id !== v.observation_id ||
          receipt.verified_lines[input.lineKey] !== input.variantId
        )
          throw new UnifiedOrdersError('stale');
        return {
          registryId: receipt.registry_id,
          observationId: receipt.observation_id,
          verifiedLines: receipt.verified_lines,
        };
      } catch (cause) {
        return fail(cause);
      }
    },
  };
}
export const unifiedOrdersPort = createUnifiedOrdersPort();
