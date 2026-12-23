import type { components, operations } from './generated/openapi';
import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';

export type UnifiedWireFilter = NonNullable<operations['listUnifiedOrders']['parameters']['query']>;
export type UnifiedWireDetail = components['schemas']['UnifiedOrderDetail'];
export async function unifiedResult<T>(
  request: Promise<{ data?: T; error?: unknown; response: Response }>,
): Promise<T> {
  const { data, error, response } = await request;
  if (!response.ok) {
    let parsed = {
      code: 'UNIFIED_REQUEST_FAILED',
      message: 'Không đọc được sổ đơn thống nhất.',
      request_id: '',
    };
    try {
      parsed = parseApiError(error);
    } catch {}
    throw new ApiRequestError(parsed, response.status);
  }
  if (data === undefined)
    throw new ApiRequestError(
      { code: 'UNIFIED_RESPONSE_INVALID', message: 'Phản hồi sổ đơn chưa hợp lệ.', request_id: '' },
      response.status,
    );
  return data;
}
export function listUnifiedOrders(query: UnifiedWireFilter, signal: AbortSignal) {
  return unifiedResult(
    createApiClient().GET('/api/v1/orders/unified', {
      params: { query },
      signal,
      cache: 'no-store',
    }),
  );
}
export function readUnifiedOrder(shopId: string, logicalID: string, signal: AbortSignal) {
  return unifiedResult(
    createApiClient().GET('/api/v1/orders/unified/{logicalID}', {
      params: { path: { logicalID }, query: { shop_id: shopId } },
      signal,
      cache: 'no-store',
    }),
  );
}
export function resolveUnifiedOrder(
  query: NonNullable<operations['resolveUnifiedOrder']['parameters']['query']>,
  signal: AbortSignal,
) {
  return unifiedResult(
    createApiClient().GET('/api/v1/orders/unified/resolve', {
      params: { query },
      signal,
      cache: 'no-store',
    }),
  );
}
export function reportUnifiedOrders(
  query: NonNullable<operations['reportUnifiedOrders']['parameters']['query']>,
  signal: AbortSignal,
) {
  return unifiedResult(
    createApiClient().GET('/api/v1/reports/orders/unified', {
      params: { query },
      signal,
      cache: 'no-store',
    }),
  );
}
export function exportUnifiedOrders(
  query: NonNullable<operations['exportUnifiedOrders']['parameters']['query']>,
  signal: AbortSignal,
) {
  return unifiedResult(
    createApiClient().GET('/api/v1/orders/unified/export', {
      params: { query },
      signal,
      cache: 'no-store',
      parseAs: 'text',
    }),
  );
}
export function linkUnifiedHistory(
  sessionID: string,
  registryID: string,
  body: components['schemas']['HistoricalLineLinkInput'],
  _key: string,
  signal: AbortSignal,
) {
  return unifiedResult(
    createApiClient().POST(
      '/api/v1/onboarding/sessions/{sessionID}/orders/history/{registryID}/links',
      {
        params: { path: { sessionID, registryID } },
        body,
        signal,
      },
    ),
  );
}
