import { createApiClient } from './client';
import { ApiRequestError, parseApiError } from '../core/api-error';

export interface ReceiptItem {
  id: string;
  receipt_id: string;
  variant_id: string;
  sku: string;
  product_name: string;
  expected_quantity: number;
  received_quantity: number;
  accepted_quantity: number;
  rejected_quantity: number;
  remaining_quantity: number;
  created_at: string;
}

export interface ReceiptEventItem {
  id: string;
  receipt_item_id: string;
  variant_id: string;
  sku: string;
  accepted_quantity: number;
  rejected_quantity: number;
  rejection_reason?: string;
  on_hand_before: number;
  on_hand_after: number;
}

export interface ReceiptEvent {
  id: string;
  receipt_id: string;
  batch_number: number;
  actor_user_id?: string;
  actor_email: string;
  note: string;
  created_at: string;
  items: ReceiptEventItem[];
}

export interface ReceiptSummary {
  id: string;
  receipt_number: string;
  supplier_name: string;
  reference_number?: string;
  status: 'DRAFT' | 'PARTIALLY_RECEIVED' | 'RECEIVED' | 'CANCELLED' | string;
  note?: string;
  created_by_user_id?: string;
  created_by_email: string;
  cancelled_reason?: string;
  created_at: string;
  updated_at: string;
  received_at?: string | null;
  item_count: number;
  total_expected: number;
  total_received: number;
}

export interface Receipt {
  id: string;
  receipt_number: string;
  supplier_name: string;
  reference_number?: string;
  status: 'DRAFT' | 'PARTIALLY_RECEIVED' | 'RECEIVED' | 'CANCELLED' | string;
  note?: string;
  created_by_user_id?: string;
  created_by_email: string;
  cancelled_reason?: string;
  created_at: string;
  updated_at: string;
  received_at?: string | null;
  item_count: number;
  total_expected: number;
  total_received: number;
  items: ReceiptItem[];
  events: ReceiptEvent[];
}

export interface CreateItemInput {
  sku: string;
  expected_quantity: number;
}

export interface CreateReceiptRequest {
  receipt_number?: string;
  supplier_name: string;
  reference_number?: string;
  note?: string;
  items: CreateItemInput[];
}

export interface ReceiveItemInput {
  sku: string;
  accepted_quantity: number;
  rejected_quantity: number;
  rejection_reason?: string;
}

export interface ReceiveRequest {
  note?: string;
  items: ReceiveItemInput[];
}

export interface CancelReceiptRequest {
  reason: string;
}

export interface ReceiptsQuery {
  limit?: number;
  cursor?: string;
  status?: 'DRAFT' | 'PARTIALLY_RECEIVED' | 'RECEIVED' | 'CANCELLED' | 'all';
  query?: string;
}

export async function listReceipts(query: ReceiptsQuery = {}, signal?: AbortSignal): Promise<{ items: ReceiptSummary[]; nextCursor?: string }> {
  const client = createApiClient();
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const { data, error, response } = await (client as any).GET('/api/v1/receipts', {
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
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const { data, error, response } = await (client as any).GET('/api/v1/receipts/{receiptId}', {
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
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const { data, error, response } = await (client as any).POST('/api/v1/receipts', {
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
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const { data, error, response } = await (client as any).POST('/api/v1/receipts/{receiptId}/receive', {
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
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const { data, error, response } = await (client as any).POST('/api/v1/receipts/{receiptId}/cancel', {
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
