import type { components } from './generated/openapi';
import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';

export type InventorySnapshot = components['schemas']['InventorySnapshot'];

async function responseError(response: Response): Promise<never> {
  if (!response.headers.get('content-type')?.includes('application/json')) {
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }

  const body: unknown = await response.json();
  try {
    throw new ApiRequestError(parseApiError(body));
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
      throw new ApiRequestError(parseApiError(error));
    }
    return responseError(response);
  }

  if (!data) throw new Error('Phản hồi tồn kho không đúng định dạng.');
  return data;
}
