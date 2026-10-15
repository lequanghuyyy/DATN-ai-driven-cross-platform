import type { components } from './generated/openapi';
import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';

export type Receipt = components['schemas']['Receipt'];
export type ReceiptSummary = components['schemas']['ReceiptSummary'];
export type ReceiptItem = components['schemas']['ReceiptItem'];
export type ReceiptEvent = components['schemas']['ReceiptEvent'];
export type ReceiptEventItem = components['schemas']['ReceiptEventItem'];
export type CreateReceiptRequest = components['schemas']['CreateReceiptRequest'];
export type CreateItemInput = components['schemas']['CreateItemInput'];
export type ReceiveRequest = components['schemas']['ReceiveRequest'];
export type ReceiveItemInput = components['schemas']['ReceiveItemInput'];
export type CancelReceiptRequest = components['schemas']['CancelReceiptRequest'];

export interface ReceiptsQuery {
  limit?: number;
  cursor?: string;
  status?: 'DRAFT' | 'PARTIALLY_RECEIVED' | 'RECEIVED' | 'CANCELLED' | 'all';
  query?: string;
}

export async function listReceipts(query: ReceiptsQuery = {}, signal?: AbortSignal): Promise<{ items: ReceiptSummary[]; nextCursor?: string }> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/receipts', {
    params: { query },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi danh sách phiếu nhập không đúng định dạng.');
  return {
    items: data.items,
    nextCursor: data.next_cursor,
  };
}

export async function getReceipt(receiptId: string, signal?: AbortSignal): Promise<Receipt> {
  const client = createApiClient();
  const { data, error, response } = await client.GET('/api/v1/receipts/{receiptId}', {
    params: { path: { receiptId } },
    signal,
    cache: 'no-store',
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi chi tiết phiếu nhập không đúng định dạng.');
  return data;
}

export async function createReceipt(input: CreateReceiptRequest, idempotencyKey: string, signal?: AbortSignal): Promise<Receipt> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/receipts', {
    params: { header: { 'Idempotency-Key': idempotencyKey } },
    body: input,
    signal,
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi tạo phiếu nhập không đúng định dạng.');
  return data;
}

export async function receiveReceipt(receiptId: string, input: ReceiveRequest, idempotencyKey: string, signal?: AbortSignal): Promise<Receipt> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/receipts/{receiptId}/receive', {
    params: { path: { receiptId }, header: { 'Idempotency-Key': idempotencyKey } },
    body: input,
    signal,
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi nhận hàng không đúng định dạng.');
  return data;
}

export async function cancelReceipt(receiptId: string, input: CancelReceiptRequest, idempotencyKey: string, signal?: AbortSignal): Promise<Receipt> {
  const client = createApiClient();
  const { data, error, response } = await client.POST('/api/v1/receipts/{receiptId}/cancel', {
    params: { path: { receiptId }, header: { 'Idempotency-Key': idempotencyKey } },
    body: input,
    signal,
  });

  if (!response.ok) {
    if (error && typeof error === 'object') {
      throw new ApiRequestError(parseApiError(error));
    }
    throw new Error(`Không kết nối được API (HTTP ${response.status}).`);
  }
  if (!data) throw new Error('Phản hồi hủy phiếu nhập không đúng định dạng.');
  return data;
}
