import type { components, operations } from './generated/openapi';
import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';
import { pageOf, type Page } from './list';

export type Order = components['schemas']['Order'];
export type OrderItem = components['schemas']['OrderItem'];

export interface OrderQuery {
  limit?: number;
  cursor?: string;
  status?: Order['status'];
  channel?: string;
}

export async function listOrders(query: OrderQuery = {}, signal?: AbortSignal): Promise<Page<Order>> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/orders', {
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
  if (!data) throw new Error('Phản hồi danh sách đơn hàng không đúng định dạng.');
  return pageOf<Order>(data as unknown as Record<string, unknown>, 'orders');
}

export async function getOrder(orderId: string, signal?: AbortSignal): Promise<Order> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/orders/{orderId}', {
    params: { path: { orderId } },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error), response.status);
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi chi tiết đơn hàng không đúng định dạng.');
  return data;
}

export type TransitionOrderInput = operations['transitionOrder']['requestBody']['content']['application/json'];

/**
 * Move an order along its lifecycle, or cancel it.
 *
 * Cancelling is the only operation here that puts physical stock back on the shelf, so the
 * idempotency key is not optional bookkeeping: a retry that re-applied the cancellation
 * would invent inventory. Retrying with the SAME key replays the first answer without
 * restocking; reusing a key against a different order or status is a 409.
 *
 * `reason` is required by the API for a cancellation and ignored for a fulfilment step.
 * Pass it whenever you cancel — it is the only record of why the goods went back.
 */
export async function transitionOrder(
  orderId: string,
  input: TransitionOrderInput,
  idempotencyKey: string,
  signal?: AbortSignal,
): Promise<Order> {
  const client = createApiClient();
  const { data, error, response } = await client.PATCH('/api/v1/orders/{orderId}', {
    params: {
      path: { orderId },
      header: { 'Idempotency-Key': idempotencyKey },
    },
    body: input,
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error), response.status);
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi cập nhật đơn hàng không đúng định dạng.');
  return data;
}

export interface CreateOrderInput {
  reference: string;
  external_id?: string;
  channel_code?: string;
  customer_name?: string;
  customer_phone?: string;
  lines: { sku: string; quantity: number }[];
}

/**
 * Sell a cart. `idempotencyKey` MUST be stable per attempt at one basket: retrying the
 * SAME key replays the original order instead of selling a second time, while reusing a
 * key with a different cart is a 409 IDEMPOTENCY_CONFLICT rather than a silent double
 * sale. A key generated per click defeats both guarantees, so callers derive it from
 * the cart, not from the render.
 */
export async function createOrder(input: CreateOrderInput, idempotencyKey: string, signal?: AbortSignal): Promise<Order> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/orders', {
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
  if (!data) throw new Error('Phản hồi tạo đơn hàng không đúng định dạng.');
  return data;
}