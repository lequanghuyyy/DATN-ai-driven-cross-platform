import type { components } from './generated/openapi';
import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';
import { pageOf, type Page } from './list';

export type InventorySnapshot = components['schemas']['InventorySnapshot'];
// The list rows are inlined in the contract rather than named, so the type is derived from
// the container. Naming it here would be a copy that can drift from the generated spec
// without anything failing until a row field changed shape at runtime.
export type InventoryRow = components['schemas']['InventoryList']['items'][number];
// Derived from the generated contract rather than hand-written, so a change to a ledger
// row's shape in openapi.json fails typecheck here instead of at runtime.
export type InventoryAdjustmentLedgerEntry = components['schemas']['InventoryAdjustmentLedgerEntry'];

async function responseError(response: Response): Promise<never> {
  if (!response.headers.get('content-type')?.includes('application/json')) {
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }

  const body: unknown = await response.json();
  try {
    throw new ApiRequestError(parseApiError(body), response.status);
  } catch (error) {
    if (error instanceof ApiRequestError) throw error;
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
}

export async function getInventoryBySku(sku: string, signal?: AbortSignal): Promise<InventorySnapshot> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/inventory/{sku}', {
    params: { path: { sku } },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error), response.status);
    }
    return responseError(response);
  }

  if (!data) throw new Error('Phản hồi tồn kho không đúng định dạng.');
  return data;
}

export interface InventoryQuery {
  limit?: number;
  cursor?: string;
  q?: string;
}

/**
 * The variant page POS uses to cap cart quantities. A row missing its balance row fails
 * the WHOLE page with 503 rather than reading as zero stock (contract D9), so a resolved
 * page is always trustworthy for `available_to_sell`.
 */
export async function listInventory(query: InventoryQuery = {}, signal?: AbortSignal): Promise<Page<InventoryRow>> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/inventory', {
    params: { query },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error), response.status);
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi danh sách tồn kho không đúng định dạng.');
  return pageOf<InventoryRow>(data as unknown as Record<string, unknown>, 'items');
}

export interface AdjustInput {
  sku: string;
  delta: number;
  /**
   * Required, and this is not optional for the sake of the type checker: an adjustment is the
   * only write in this API that can remove stock with nothing else explaining it, so the API
   * rejects a missing or blank reason with 400. The text is stored on the audit row — see
   * migration 00012 — which is why it cannot be left to a default.
   */
  reason: string;
}

/**
 * Development-only: the backend does not register this route at APP_ENV=production, so a
 * production build gets a 404 here. It exists so the demo can move stock without SQL.
 */
export async function adjustInventory(input: AdjustInput, idempotencyKey: string, signal?: AbortSignal): Promise<components['schemas']['Adjustment']> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/inventory/adjust', {
    params: { header: { 'Idempotency-Key': idempotencyKey } },
    body: input,
    signal,
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error), response.status);
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi điều chỉnh tồn kho không đúng định dạng.');
  return data;
}

export async function getInventoryAdjustmentLedger(sku: string, signal?: AbortSignal): Promise<InventoryAdjustmentLedgerEntry[]> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/inventory/{sku}/ledger', {
    params: { path: { sku }, query: { limit: 100 } },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    return responseError(response);
  }
  if (!data) throw new Error('Phản hồi nhật ký tồn kho không đúng định dạng.');
  return data.items;
}
